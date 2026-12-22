package backtesting

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

const startingCapital = 50.0

func finite(value num.Num) bool {
	return !value.IsNaN() && (!value.IsDouble() || !math.IsInf(value.Float64(), 0))
}

// BuildSMAStrategy 创建带止损的双均线趋势策略。
func BuildSMAStrategy(series *ta.Series, fastBarCount, slowBarCount, stopLossPercentage int) (ta.Strategy, error) {
	if series == nil {
		return ta.Strategy{}, fmt.Errorf("行情不能为空")
	}
	if fastBarCount <= 0 || slowBarCount <= 0 {
		return ta.Strategy{}, fmt.Errorf("SMA 周期必须为正数")
	}
	if fastBarCount >= slowBarCount {
		return ta.Strategy{}, fmt.Errorf("快速周期必须小于慢速周期")
	}
	if stopLossPercentage < 0 {
		return ta.Strategy{}, fmt.Errorf("止损百分比不能为负数")
	}
	closePrice := series.Close()
	fastSMA, slowSMA := closePrice.SMA(fastBarCount), closePrice.SMA(slowBarCount)
	entry := fastSMA.CrossedUp(slowSMA)
	crossedDown := fastSMA.CrossedDown(slowSMA)
	stopLoss := ta.StopLossRule(closePrice, series.Bar(0).Close.FromFloat(float64(stopLossPercentage)))
	unstable := max(fastSMA.UnstableBars(), slowSMA.UnstableBars())
	name := fmt.Sprintf("SmaTrend(fast=%d,slow=%d,stop=%d%%)", fastBarCount, slowBarCount, stopLossPercentage)
	return ta.Strategy{Name: name, Entry: entry, ExitWhen: func(index int, record ta.Record) bool {
		return crossedDown(index) || stopLoss(index, record)
	}, Unstable: unstable}, nil
}

// SMAResearchScore 按净收益与最大回撤比率的 7:3 加权计算目标值。
func SMAResearchScore(strategy ta.Strategy, window ta.ResearchWindow) (ta.ResearchEvaluation, error) {
	series := window.Series
	prototype := series.Bar(0).Close
	record, err := series.Backtest(strategy, ta.Execution{Side: ta.Buy, Amount: prototype.FromFloat(startingCapital)})
	if err != nil {
		return ta.ResearchEvaluation{}, err
	}
	netProfit := ta.NetProfitCriterion()(series, record)
	returnOverDrawdown := ta.ReturnOverMaxDrawdownCriterion(ta.DecimalReturn)(series, record)
	if !finite(returnOverDrawdown) {
		returnOverDrawdown = prototype.FromFloat(0)
	}
	netReturn := ta.NetReturnCriterion(ta.DecimalReturn).Calculate(series, record)
	if !finite(netReturn) {
		netReturn = prototype.FromFloat(0)
	}
	seven, three := prototype.FromFloat(7), prototype.FromFloat(3)
	score := netReturn.Mul(seven).Add(returnOverDrawdown.Mul(three))
	return ta.ResearchEvaluation{Score: score, Metrics: ta.MetricValues{
		"Net Profit": netProfit, "Return Over Max Drawdown": returnOverDrawdown,
	}}, nil
}

// RunSMARangeResearch 搜索快速/慢速 SMA 周期与止损百分比的组合。
func RunSMARangeResearch(series *ta.Series, validationBars int) (ta.ResearchReport, error) {
	if series == nil {
		return ta.ResearchReport{}, fmt.Errorf("行情不能为空")
	}
	search := ta.ParameterResearch[ta.Strategy]{
		MaxEvaluations: 200, TopK: 3, HoldoutBars: validationBars,
		Domains: []ta.ParameterDomain{
			ta.IntegerDomain("fastBarCount", 5, 35, 10),
			ta.IntegerDomain("slowBarCount", 10, 50, 10),
			ta.IntegerDomain("stopLossPercentage", 3, 9, 3),
		},
		Validate: func(parameters ta.ParameterSet) error {
			if parameters.Int("fastBarCount") >= parameters.Int("slowBarCount") {
				return fmt.Errorf("fastBarCount 必须小于 slowBarCount")
			}
			return nil
		},
		Build: func(window ta.ResearchWindow, parameters ta.ParameterSet) (ta.Strategy, error) {
			return BuildSMAStrategy(window.Series, parameters.Int("fastBarCount"), parameters.Int("slowBarCount"), parameters.Int("stopLossPercentage"))
		},
		Evaluate: SMAResearchScore,
	}
	return search.Run(context.Background(), series)
}

// FormatSMAResearchNarrative 格式化参数研究报告。
func FormatSMAResearchNarrative(report ta.ResearchReport, maxRows int) string {
	builder := &strings.Builder{}
	fmt.Fprintln(builder, "SMA trend parameter research")
	fmt.Fprintf(builder, "Candidate space: %d proposals, %d rejected, %d evaluated\n", report.Counts.Proposed, report.Counts.Rejected, report.Counts.Attempted)
	fmt.Fprintln(builder, "Training top candidates:")
	appendSMARows(builder, report.TrainingLeaderboard, true, maxRows)
	fmt.Fprintln(builder, "Validation top candidates:")
	appendSMARows(builder, report.HoldoutLeaderboard, false, maxRows)
	fmt.Fprintf(builder, "Takeaway: %s\n", smaTakeaway(report))
	return builder.String()
}

func appendSMARows(builder *strings.Builder, leaderboard []ta.ResearchCandidate, training bool, maxRows int) {
	if len(leaderboard) == 0 {
		fmt.Fprintln(builder, "  (none)")
		return
	}
	for i := range min(maxRows, len(leaderboard)) {
		candidate := leaderboard[i]
		score, metrics := candidate.TrainingScore, candidate.TrainingMetrics
		if !training {
			score, metrics = candidate.HoldoutScore, candidate.HoldoutMetrics
		}
		netProfit, okNet := metrics["Net Profit"]
		romad, okROMAD := metrics["Return Over Max Drawdown"]
		netText, romadText := "n/a", "n/a"
		if okNet {
			netText = netProfit.String()
		}
		if okROMAD {
			romadText = romad.String()
		}
		fmt.Fprintf(builder, "  #%d %s score=%s Net Profit=%s Return Over Max Drawdown=%s\n", i+1, candidate.ID, score.String(), netText, romadText)
	}
}

func smaTakeaway(report ta.ResearchReport) string {
	if len(report.TrainingLeaderboard) == 0 {
		return "没有有效的训练候选"
	}
	if len(report.HoldoutLeaderboard) == 0 {
		return "没有保留集评分"
	}
	return "训练与保留集排名请结合报告评估"
}
