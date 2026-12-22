package backtesting_test

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/backtesting"
	"github.com/biuware/ta4go/num"
)

func swingSeries(size int, scale float64) *ta.Series {
	bars := make([]ta.Bar, size)
	for i := range bars {
		price := scale * (100 + float64(i)*0.15 + math.Sin(float64(i)/4.0)*6 + math.Cos(float64(i)/11.0)*2)
		value := num.Double(price)
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(60*(i+1)), 0).UTC(), Open: value, High: value, Low: value, Close: value, Volume: num.Double(1)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		panic(err)
	}
	return series
}

func TestSMARangeResearchProperties(t *testing.T) {
	series := swingSeries(80, 1)
	report, err := backtesting.RunSMARangeResearch(series, 20)
	if err != nil {
		t.Fatal(err)
	}

	fastValues := []int{5, 15, 25, 35}
	slowValues := []int{10, 20, 30, 40, 50}
	stopValues := []int{3, 6, 9}
	validPairs := 0
	for _, fast := range fastValues {
		for _, slow := range slowValues {
			if fast < slow {
				validPairs++
			}
		}
	}
	proposed := len(fastValues) * len(slowValues) * len(stopValues)
	valid := validPairs * len(stopValues)
	rejected := proposed - valid
	if report.Counts.Proposed != proposed || report.Counts.Rejected != rejected ||
		report.Counts.Attempted != valid || report.Counts.Successful != valid || report.Counts.Failed != 0 {
		t.Errorf("候选计数为 %+v，期望 proposed=%d rejected=%d attempted/successful=%d failed=0",
			report.Counts, proposed, rejected, valid)
	}
	if report.Termination != "SEARCH_SPACE_EXHAUSTED" {
		t.Errorf("终止原因为 %q", report.Termination)
	}
	holdoutBars := 20
	cut := series.Len() - holdoutBars
	if report.Training.Start != 0 || report.Training.End != cut-1 || report.Training.Holdout ||
		report.Training.Series == nil || report.Training.Series.Len() != cut {
		t.Errorf("训练窗口为 %d..%d，长度应为 %d", report.Training.Start, report.Training.End, cut)
	}
	if report.Holdout == nil {
		t.Fatal("缺少保留集窗口")
	}
	if report.Holdout.Start != cut || report.Holdout.End != series.Len()-1 || !report.Holdout.Holdout ||
		report.Holdout.Series == nil || report.Holdout.Series.Len() != holdoutBars {
		t.Errorf("保留窗口为 %d..%d，长度应为 %d", report.Holdout.Start, report.Holdout.End, holdoutBars)
	}

	checkLeaderboard := func(label string, board []ta.ResearchCandidate, holdout bool) {
		t.Helper()
		if len(board) == 0 || len(board) > 3 {
			t.Errorf("%s排行榜大小为 %d，应在 1..3 之间", label, len(board))
		}
		for i, candidate := range board {
			fast := candidate.Parameters.Int("fastBarCount")
			slow := candidate.Parameters.Int("slowBarCount")
			stop := candidate.Parameters.Int("stopLossPercentage")
			if fast <= 0 || slow <= 0 || fast >= slow {
				t.Errorf("%s第 %d 名参数不满足快线小于慢线：%d/%d", label, i, fast, slow)
			}
			if stop < 3 || stop > 9 || (stop-3)%3 != 0 {
				t.Errorf("%s第 %d 名止损百分比 %d 不在参数域内", label, i, stop)
			}
			if candidate.Parameters.StableID() == "" || candidate.ID == "" {
				t.Errorf("%s第 %d 名缺少稳定标识", label, i)
			}
			for _, key := range []string{"Net Profit", "Return Over Max Drawdown"} {
				if _, ok := candidate.TrainingMetrics[key]; !ok {
					t.Errorf("%s第 %d 名缺少训练指标 %q", label, i, key)
				}
				if _, ok := candidate.HoldoutMetrics[key]; !ok {
					t.Errorf("%s第 %d 名缺少保留集指标 %q", label, i, key)
				}
			}
			if !finiteNumber(candidate.TrainingScore) || !finiteNumber(candidate.HoldoutScore) ||
				!finiteNumber(candidate.ScoreDelta) {
				t.Errorf("%s第 %d 名评分无效：%s/%s/%s", label, i,
					candidate.TrainingScore, candidate.HoldoutScore, candidate.ScoreDelta)
			}
			if holdout {
				if candidate.HoldoutRank != i+1 {
					t.Errorf("%s第 %d 名保留集排名为 %d", label, i, candidate.HoldoutRank)
				}
			} else if candidate.TrainingRank != i+1 {
				t.Errorf("%s第 %d 名训练排名为 %d", label, i, candidate.TrainingRank)
			}
			if i > 0 {
				previous := board[i-1]
				if holdout && previous.HoldoutScore.Less(candidate.HoldoutScore) {
					t.Errorf("%s第 %d 名保留集得分应按降序排列", label, i)
				}
				if !holdout && previous.TrainingScore.Less(candidate.TrainingScore) {
					t.Errorf("%s第 %d 名训练得分应按降序排列", label, i)
				}
			}
			wantDelta := candidate.HoldoutScore.Float64() - candidate.TrainingScore.Float64()
			if !nearly(candidate.ScoreDelta.Float64(), wantDelta) {
				t.Errorf("%s第 %d 名分差 %s 应等于保留集与训练得分之差 %g",
					label, i, candidate.ScoreDelta, wantDelta)
			}
		}
	}
	checkLeaderboard("训练", report.TrainingLeaderboard, false)
	checkLeaderboard("保留集", report.HoldoutLeaderboard, true)

	narrative := backtesting.FormatSMAResearchNarrative(report, 2)
	tokens := []string{
		"SMA trend parameter research",
		fmt.Sprintf("Candidate space: %d proposals, %d rejected, %d evaluated",
			report.Counts.Proposed, report.Counts.Rejected, report.Counts.Attempted),
		"Training top candidates:",
		"Validation top candidates:",
		"Takeaway:",
		"Net Profit=",
		"Return Over Max Drawdown=",
		"#1 ",
		"#2 ",
	}
	for _, token := range tokens {
		if !strings.Contains(narrative, token) {
			t.Errorf("报告缺少 %q", token)
		}
	}

	repeated, err := backtesting.RunSMARangeResearch(series, 20)
	if err != nil {
		t.Fatal(err)
	}
	if repeated.Counts != report.Counts || repeated.Termination != report.Termination ||
		len(repeated.TrainingLeaderboard) != len(report.TrainingLeaderboard) ||
		len(repeated.HoldoutLeaderboard) != len(report.HoldoutLeaderboard) {
		t.Errorf("重复运行研究报告摘要不一致")
	}
	for i := range report.TrainingLeaderboard {
		if report.TrainingLeaderboard[i].Parameters.StableID() != repeated.TrainingLeaderboard[i].Parameters.StableID() ||
			!sameNumber(report.TrainingLeaderboard[i].TrainingScore, repeated.TrainingLeaderboard[i].TrainingScore) ||
			!sameNumber(report.TrainingLeaderboard[i].HoldoutScore, repeated.TrainingLeaderboard[i].HoldoutScore) {
			t.Errorf("第 %d 名训练候选重复运行不一致", i)
		}
	}
	for i := range report.HoldoutLeaderboard {
		if report.HoldoutLeaderboard[i].Parameters.StableID() != repeated.HoldoutLeaderboard[i].Parameters.StableID() ||
			!sameNumber(report.HoldoutLeaderboard[i].HoldoutScore, repeated.HoldoutLeaderboard[i].HoldoutScore) {
			t.Errorf("第 %d 名保留候选重复运行不一致", i)
		}
	}

	scaled, err := backtesting.RunSMARangeResearch(swingSeries(80, 0.01), 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.TrainingLeaderboard) != len(scaled.TrainingLeaderboard) ||
		len(report.HoldoutLeaderboard) != len(scaled.HoldoutLeaderboard) {
		t.Fatalf("缩放后排行榜大小变化：%d/%d 对 %d/%d",
			len(report.TrainingLeaderboard), len(report.HoldoutLeaderboard),
			len(scaled.TrainingLeaderboard), len(scaled.HoldoutLeaderboard))
	}
	for i := range report.TrainingLeaderboard {
		if report.TrainingLeaderboard[i].Parameters.StableID() != scaled.TrainingLeaderboard[i].Parameters.StableID() {
			t.Errorf("第 %d 名参数对价格缩放不不变：%s 对 %s", i,
				report.TrainingLeaderboard[i].Parameters.StableID(), scaled.TrainingLeaderboard[i].Parameters.StableID())
		}
	}

	emptyNarrative := backtesting.FormatSMAResearchNarrative(ta.ResearchReport{}, 2)
	if !strings.Contains(emptyNarrative, "(none)") || !strings.Contains(emptyNarrative, "没有有效的训练候选") {
		t.Errorf("空报告叙述应说明没有候选，实际 %q", emptyNarrative)
	}
	if _, err := backtesting.RunSMARangeResearch(nil, 20); err == nil {
		t.Error("nil 行情应返回错误")
	}
	emptySeries, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backtesting.RunSMARangeResearch(emptySeries, 20); err == nil {
		t.Error("空行情应返回错误")
	}
}
