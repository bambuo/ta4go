// Package research 提供不依赖图形界面的研究示例。
package research

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// BuildResearchSeries 创建蜡烛形态和命名形态共享的合成日线。
func BuildResearchSeries() (*ta.Series, error) {
	const contextPeriod = 20
	firstEnd := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	bars := make([]ta.Bar, 0, contextPeriod+2)
	add := func(end time.Time, open, closePrice, high, low float64) {
		bars = append(bars, ta.Bar{Period: 24 * time.Hour, End: end,
			Open: num.Double(open), High: num.Double(high), Low: num.Double(low), Close: num.Double(closePrice), Volume: num.Double(0)})
	}
	for index := range contextPeriod {
		open := 120.0 - float64(index)
		add(firstEnd.Add(time.Duration(index)*24*time.Hour), open, open-1, open+0.5, open-1.5)
	}
	add(firstEnd.Add(contextPeriod*24*time.Hour), 99, 93, 99.5, 92.5)
	add(firstEnd.Add((contextPeriod+1)*24*time.Hour), 92, 97, 97.5, 91.5)
	return ta.NewSeries(bars)
}

// CustomMorphologyRule 构造实体超过一半区间且上下影线都小于 10% 区间的组合规则。
func CustomMorphologyRule(series *ta.Series) ta.Rule {
	body := ta.NewCandleBodyIndicator(series).Indicator
	rangeIndicator := ta.NewCandleRangeIndicator(series).Indicator
	upperShadow := ta.NewUpperShadowIndicator(series).Indicator
	lowerShadow := ta.NewLowerShadowIndicator(series).Indicator
	halfRange := ta.OfNumericIndicator(rangeIndicator).MultipliedBy(0.5).Indicator
	tenthRange := ta.OfNumericIndicator(rangeIndicator).MultipliedBy(0.1).Indicator
	return body.Over(halfRange).And(upperShadow.Under(tenthRange)).And(lowerShadow.Under(tenthRange))
}

// PatternRule 返回刺透形态的布尔规则。
func PatternRule(series *ta.Series) ta.Rule {
	return ta.BooleanIndicatorRule(ta.NewPiercingLineIndicator(series).Values)
}

// PriorDowntrendRule 判断形态出现前的收盘价低于前移的 20 日简单移动平均。
func PriorDowntrendRule(series *ta.Series) ta.Rule {
	closePrice := series.Close()
	closeBeforePattern := closePrice.Previous(2)
	averageBeforePattern := closePrice.SMA(20).Previous(2)
	return closeBeforePattern.Under(averageBeforePattern)
}

// FirstReliableIndex 返回组合规则首个覆盖完整上下文窗口的索引。
func FirstReliableIndex(series *ta.Series) int {
	closePrice := series.Close()
	piercing := ta.NewPiercingLineIndicator(series).Values.UnstableBars()
	averageBeforePattern := closePrice.SMA(20).Previous(2).UnstableBars()
	return max(piercing, averageBeforePattern)
}

// MomentumCrossUpEvents 在动量由非正转正的 K 线返回 true。
func MomentumCrossUpEvents(series *ta.Series, lookback int) ta.Values[bool] {
	closePrice := series.Close()
	return series.MapValues(0, func(localIndex int, _ ta.Bar) bool {
		if localIndex-lookback-1 < 0 {
			return false
		}
		momentum := closePrice.Value(localIndex).Sub(closePrice.Value(localIndex - lookback))
		previous := closePrice.Value(localIndex - 1).Sub(closePrice.Value(localIndex - lookback - 1))
		return num.Int(0).Less(momentum) && !num.Int(0).Less(previous)
	})
}

const (
	ForecastBars            = 5
	SyncWindowBars          = 120
	ToleranceBars           = 2
	riseThresholdPercentage = 1.5
)

// RallyAheadEvents 在当前收盘价之后五根 K 线涨幅超过 1.5% 时标记事件。
func RallyAheadEvents(series *ta.Series) ta.Values[bool] {
	closePrice := series.Close()
	barCount := series.Len()
	threshold := riseThresholdPercentage / 100.0
	return series.MapValues(0, func(index int, _ ta.Bar) bool {
		if index+ForecastBars > barCount-1 {
			return false
		}
		ratio := closePrice.Value(index + ForecastBars).Sub(closePrice.Value(index)).Div(closePrice.Value(index))
		return ratio.Float64() > threshold
	})
}

// ScoreSynchronization 用同步窗口的 F1 对预测事件流评分，只发布有限诊断指标。
func ScoreSynchronization(predicted ta.Values[bool], window ta.ResearchWindow) (ta.ResearchEvaluation, error) {
	series := window.Series
	reference := RallyAheadEvents(series)
	evaluableEnd := series.Len() - 1 - ForecastBars
	evaluableBarCount := evaluableEnd + 1
	if evaluableBarCount <= 0 {
		return ta.ResearchEvaluation{}, errors.New("窗口过短，无法评估事件同步")
	}
	syncWindowBars := min(SyncWindowBars, evaluableBarCount)
	sync, err := ta.NewEventSynchronizationIndicator(predicted, reference, syncWindowBars, ToleranceBars)
	if err != nil {
		return ta.ResearchEvaluation{}, err
	}
	result := sync.Result(evaluableEnd)
	if !finite(result.F1) {
		return ta.ResearchEvaluation{}, errors.New("评估窗口内没有事件")
	}
	metrics := ta.MetricValues{}
	if finite(result.Precision) {
		metrics["Precision"] = result.Precision
	}
	if finite(result.Recall) {
		metrics["Recall"] = result.Recall
	}
	return ta.ResearchEvaluation{Score: result.F1, Metrics: metrics}, nil
}

func finite(value num.Num) bool {
	return !value.IsNaN() && (!value.IsDouble() || !math.IsInf(value.Float64(), 0))
}

// RunRelationshipResearch 搜索动量零轴交叉的最佳回顾窗口，并在保留区间复评。
func RunRelationshipResearch(series *ta.Series, plan ta.SearchPlan, maxEvaluations, validationBars int) (ta.ResearchReport, error) {
	if series == nil {
		return ta.ResearchReport{}, errors.New("参数研究需要有效行情序列")
	}
	search := ta.ParameterResearch[ta.Values[bool]]{
		Plan: plan, MaxEvaluations: maxEvaluations, TopK: 3, HoldoutBars: validationBars,
		Domains: []ta.ParameterDomain{ta.IntegerDomain("lookback", 2, 30, 1)},
		Build: func(window ta.ResearchWindow, parameters ta.ParameterSet) (ta.Values[bool], error) {
			return MomentumCrossUpEvents(window.Series, parameters.Int("lookback")), nil
		},
		Evaluate: ScoreSynchronization,
	}
	return search.Run(context.Background(), series)
}

// FormatResearchNarrative 将搜索结果格式化为结构化文本。
func FormatResearchNarrative(report ta.ResearchReport, maxRows int) string {
	builder := &strings.Builder{}
	fmt.Fprintln(builder, "Momentum/rally synchronization parameter research")
	fmt.Fprintf(builder, "Candidate space: %d proposals, %d rejected, %d evaluated (%s)\n",
		report.Counts.Proposed, report.Counts.Rejected, report.Counts.Attempted, report.Termination)
	fmt.Fprintln(builder, "Training top candidates:")
	appendResearchRows(builder, report.TrainingLeaderboard, true, maxRows)
	fmt.Fprintln(builder, "Validation top candidates:")
	appendResearchRows(builder, report.HoldoutLeaderboard, false, maxRows)
	fmt.Fprintf(builder, "Takeaway: %s\n", researchTakeaway(report))
	return builder.String()
}

func appendResearchRows(builder *strings.Builder, leaderboard []ta.ResearchCandidate, training bool, maxRows int) {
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
		precision, okPrecision := metrics["Precision"]
		recall, okRecall := metrics["Recall"]
		precisionText, recallText := "undefined", "undefined"
		if okPrecision {
			precisionText = precision.String()
		}
		if okRecall {
			recallText = recall.String()
		}
		fmt.Fprintf(builder, "  #%d %s F1=%s Precision=%s Recall=%s\n", i+1, candidate.ID, score.String(), precisionText, recallText)
	}
}

func researchTakeaway(report ta.ResearchReport) string {
	if len(report.TrainingLeaderboard) == 0 {
		return "没有有效的训练候选，请先检查失败评估"
	}
	if len(report.HoldoutLeaderboard) == 0 {
		return "没有保留集评分，请增加验证 K 线数量"
	}
	selected := report.TrainingLeaderboard[0]
	holdoutWinner := report.HoldoutLeaderboard[0]
	var selectedOnHoldout *ta.ResearchCandidate
	for i := range report.HoldoutLeaderboard {
		if report.HoldoutLeaderboard[i].ID == selected.ID {
			selectedOnHoldout = &report.HoldoutLeaderboard[i]
			break
		}
	}
	if selectedOnHoldout == nil {
		return "训练选中候选未进入保留集排名，请检查失败评估"
	}
	if holdoutWinner.ID == selected.ID {
		return fmt.Sprintf("训练选中的回顾窗口在保留集同样领先（%s）", selected.ID)
	}
	return fmt.Sprintf("训练选中的回顾窗口在保留集排名第 %d，保留集领先者为 %s", selectedOnHoldout.HoldoutRank, holdoutWinner.ID)
}
