package ta_test

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func parseConfirmedPivots(t *testing.T, kind, encoded string) []ta.ElliottConfirmedPivot {
	t.Helper()
	if encoded == "-" || encoded == "" {
		return []ta.ElliottConfirmedPivot{}
	}
	parts := strings.Split(encoded, "|")
	pivots := make([]ta.ElliottConfirmedPivot, len(parts))
	for i, part := range parts {
		fields := strings.Split(part, ":")
		pivot, err := ta.NewElliottConfirmedPivot(walkInt(t, fields[0]), walkInt(t, fields[1]), indicatorNumber(t, kind, fields[2]), ta.PivotType(walkInt(t, fields[3])))
		if err != nil {
			t.Fatal(err)
		}
		pivots[i] = pivot
	}
	return pivots
}

func checkConfirmedPivots(t *testing.T, kind, label, encoded string, got []ta.ElliottConfirmedPivot) {
	t.Helper()
	want := parseConfirmedPivots(t, kind, encoded)
	if len(got) != len(want) {
		t.Fatalf("%s 枢轴数量为 %d，预期为 %d", label, len(got), len(want))
	}
	for i := range got {
		if got[i].PivotIndex != want[i].PivotIndex || got[i].ConfirmationIndex != want[i].ConfirmationIndex || got[i].Type != want[i].Type || !sameSwingNum(got[i].Price, want[i].Price) {
			t.Fatalf("%s 枢轴 %d 为 %+v，预期为 %+v", label, i, got[i], want[i])
		}
	}
}

// 枢轴历史按规范化排序、AsOf 单调与确定性验证。
func TestElliottPivotHistoryProperties(t *testing.T) {
	newPivot := func(index, confirmation int, price string, kind ta.PivotType) ta.ElliottConfirmedPivot {
		pivot, err := ta.NewElliottConfirmedPivot(index, confirmation, parse(t, price), kind)
		if err != nil {
			t.Fatal(err)
		}
		return pivot
	}
	pivots := []ta.ElliottConfirmedPivot{
		newPivot(1, 3, "101", ta.PivotHigh),
		newPivot(3, 5, "99", ta.PivotLow),
		newPivot(5, 7, "105", ta.PivotHigh),
		newPivot(7, 9, "102", ta.PivotLow),
	}
	history, err := ta.NewElliottPivotHistory(pivots)
	if err != nil {
		t.Fatal(err)
	}
	final := history.Pivots()
	if len(final) == 0 || len(final) > len(pivots) {
		t.Fatalf("规范化枢轴数量 %d 不合理", len(final))
	}
	previousSize := 0
	for asOf := range 12 {
		asOfPivots := history.AsOf(asOf)
		if len(asOfPivots) < previousSize {
			t.Fatalf("截至第 %d 根的枢轴数回退：%d < %d", asOf, len(asOfPivots), previousSize)
		}
		previousSize = len(asOfPivots)
		for _, pivot := range asOfPivots {
			if pivot.PivotIndex > asOf || pivot.ConfirmationIndex > asOf {
				t.Fatalf("截至第 %d 根出现未确认枢轴：%+v", asOf, pivot)
			}
		}
	}
	if len(history.AsOf(11)) != len(final) {
		t.Fatalf("截至末端的枢轴数应与最终历史一致：%d vs %d", len(history.AsOf(11)), len(final))
	}
	// 复现性。
	again, err := ta.NewElliottPivotHistory(pivots)
	if err != nil || len(again.Pivots()) != len(final) || len(again.AsOf(5)) != len(history.AsOf(5)) {
		t.Fatal("枢轴历史不可复现")
	}
	if _, err := ta.NewElliottConfirmedPivot(-1, 1, parse(t, "100"), ta.PivotHigh); err == nil {
		t.Fatal("负索引枢轴应被拒绝")
	}
}

// 拓扑分析按状态枚举、候选边界、确定性与历史一致性验证。
func TestElliottTopologyAnalysisProperties(t *testing.T) {
	analyzer := ta.NewElliottTopologyAnalyzer()
	tri := func(direction bool) []ta.ElliottConfirmedPivot {
		prices := []string{"100", "120", "110", "140", "130", "160"}
		types := []ta.PivotType{ta.PivotLow, ta.PivotHigh, ta.PivotLow, ta.PivotHigh, ta.PivotLow, ta.PivotHigh}
		if !direction {
			prices = []string{"160", "140", "150", "120", "130", "100"}
			types = []ta.PivotType{ta.PivotHigh, ta.PivotLow, ta.PivotHigh, ta.PivotLow, ta.PivotHigh, ta.PivotLow}
		}
		pivots := make([]ta.ElliottConfirmedPivot, len(prices))
		for i, price := range prices {
			pivot, err := ta.NewElliottConfirmedPivot(i*2+1, i*2+2, parse(t, price), types[i])
			if err != nil {
				t.Fatal(err)
			}
			pivots[i] = pivot
		}
		return pivots
	}
	for _, grammar := range []ta.ElliottTopologyGrammar{ta.ElliottMotive5Grammar, ta.ElliottCorrective3Grammar, ta.ElliottCycle53Grammar} {
		for _, bullish := range []bool{true, false} {
			pivots := tri(bullish)
			analysis := analyzer.AnalyzeConfirmed(grammar, pivots)
			for _, candidate := range analysis.Candidates {
				if candidate.StartBarIndex() > candidate.EndBarIndex() {
					t.Fatalf("语法 %d 的候选区间颠倒", grammar)
				}
				if candidate.Direction != ta.ElliottWaveBullish && candidate.Direction != ta.ElliottWaveBearish {
					t.Fatalf("语法 %d 的候选方向无效：%v", grammar, candidate.Direction)
				}
			}
			// 同一输入重建结果一致。
			again := analyzer.AnalyzeConfirmed(grammar, pivots)
			if again.Status != analysis.Status || len(again.Candidates) != len(analysis.Candidates) ||
				again.Explanation != analysis.Explanation {
				t.Fatalf("语法 %d 的拓扑分析不可复现", grammar)
			}
			// 通过历史对象分析应与静态分析一致。
			history, err := ta.NewElliottPivotHistory(pivots)
			if err != nil {
				t.Fatal(err)
			}
			viaHistory := analyzer.Analyze(grammar, history, 100)
			if viaHistory.Status != analysis.Status || len(viaHistory.Candidates) != len(analysis.Candidates) {
				t.Fatalf("语法 %d 的历史分析与静态分析不一致", grammar)
			}
			// 因果分析：以观察索引为界。
			observation := 4
			causal := analyzer.AnalyzeConfirmedAt(grammar, pivots, &observation)
			if causal.Status != analyzer.AnalyzeConfirmedAt(grammar, pivots, &observation).Status {
				t.Fatalf("语法 %d 的因果分析不可复现", grammar)
			}
		}
	}
}

// 经典关系规则按证据标识、状态稳定性与确定性验证。
func TestElliottRelationshipRulesProperties(t *testing.T) {
	series, _ := ta.NewSeries(func() []ta.Bar {
		bars := make([]ta.Bar, 30)
		for i := range bars {
			bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(i+1)*60, 0), Open: num.Int(0), High: num.Int(0), Low: num.Int(0), Close: num.Int(0), Volume: num.Int(0)}
		}
		return bars
	}())
	momentum := series.MapValues(0, func(index int, _ ta.Bar) num.Num {
		if index == 15 {
			return num.Int(2)
		}
		if index == 25 {
			return num.Int(5)
		}
		return num.Int(0)
	})
	rules := ta.ClassicalElliottRelationshipRulesWithMomentum(ta.Indicator{Values: momentum})
	if len(rules) == 0 {
		t.Fatal("应至少提供一个经典关系规则")
	}
	pivots := make([]ta.ElliottConfirmedPivot, 6)
	prices := []string{"100", "120", "110", "140", "130", "160"}
	types := []ta.PivotType{ta.PivotLow, ta.PivotHigh, ta.PivotLow, ta.PivotHigh, ta.PivotLow, ta.PivotHigh}
	for i, price := range prices {
		pivot, err := ta.NewElliottConfirmedPivot(i*2+1, i*2+2, parse(t, price), types[i])
		if err != nil {
			t.Fatal(err)
		}
		pivots[i] = pivot
	}
	for _, grammar := range []ta.ElliottTopologyGrammar{ta.ElliottMotive5Grammar, ta.ElliottCorrective3Grammar, ta.ElliottCycle53Grammar} {
		var candidate ta.ElliottTopologyCandidate
		built := false
		for size := 4; size <= len(pivots) && !built; size++ {
			value, err := ta.NewElliottTopologyCandidate(grammar, ta.ElliottWaveBullish, pivots[:size])
			if err == nil {
				candidate, built = value, true
			}
		}
		if !built {
			continue
		}
		for _, rule := range rules {
			evidence := rule.Evaluate(candidate)
			if evidence.RuleID != rule.ID() {
				t.Fatalf("证据标识 %s 应为规则标识 %s", evidence.RuleID, rule.ID())
			}
			again := rule.Evaluate(candidate)
			if again.State != evidence.State || again.Explanation != evidence.Explanation ||
				len(again.Observations) != len(evidence.Observations) {
				t.Fatalf("规则 %s 的证据不可复现", rule.ID())
			}
			seriesEvidence := rule.EvaluateOnSeries(candidate, series)
			if seriesEvidence.RuleID != rule.ID() {
				t.Fatalf("序列证据标识 %s 应为 %s", seriesEvidence.RuleID, rule.ID())
			}
		}
	}
}

func TestElliottTopologyAndEvidenceValidation(t *testing.T) {
	mustPanic := func(name string, run func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Fatalf("%s 应 panic", name)
			}
		}()
		run()
	}
	if _, err := ta.NewElliottTopologyAnalyzerWithMaxHistory(1); err == nil {
		t.Fatal("最大历史枢轴数小于二应返回错误")
	}
	if _, err := ta.NewElliottConfirmedPivot(-1, 0, num.Int(1), ta.PivotHigh); err == nil {
		t.Fatal("负枢轴索引应返回错误")
	}
	if _, err := ta.NewElliottConfirmedPivot(2, 1, num.Int(1), ta.PivotHigh); err == nil {
		t.Fatal("早于枢轴的确认索引应返回错误")
	}
	if _, err := ta.NewElliottConfirmedPivot(0, 1, num.NaN(), ta.PivotHigh); err == nil {
		t.Fatal("NaN 枢轴价格应返回错误")
	}
	if _, err := ta.NewElliottConfirmedPivot(0, 1, num.ExtendedDouble(math.Inf(1)), ta.PivotHigh); err == nil {
		t.Fatal("无限枢轴价格应返回错误")
	}
	p0, _ := ta.NewElliottConfirmedPivot(0, 1, num.Int(10), ta.PivotLow)
	p1, _ := ta.NewElliottConfirmedPivot(2, 3, num.Int(20), ta.PivotHigh)
	if _, err := ta.NewElliottPivotHistory([]ta.ElliottConfirmedPivot{p1, p0}); err == nil {
		t.Fatal("递减枢轴索引应返回错误")
	}
	if _, err := ta.NewElliottTopologyCandidate(ta.ElliottMotive5Grammar, ta.ElliottWaveBullish, []ta.ElliottConfirmedPivot{p0}); err == nil {
		t.Fatal("错误枢轴数量应返回错误")
	}
	lowScore := .5
	if _, err := ta.NewElliottRuleEvidence("x", ta.ElliottEvidenceFail, &lowScore, nil, "x"); err == nil {
		t.Fatal("非 PASS 证据不得携带得分")
	}
	badScore := 1.1
	if _, err := ta.NewElliottRuleEvidence("x", ta.ElliottEvidencePass, &badScore, nil, "x"); err == nil {
		t.Fatal("越界证据得分应返回错误")
	}
	nearZero := -5e-10
	e, err := ta.NewElliottRuleEvidence("x", ta.ElliottEvidencePass, &nearZero, []string{"a"}, "说明")
	if err != nil || e.Score == nil || *e.Score != 0 {
		t.Fatal("epsilon 范围内的得分应被限制到零")
	}
	if len(ta.ClassicalElliottRelationshipRules()) != 3 {
		t.Fatal("经典硬规则数量应为三")
	}
	series, _ := ta.NewSeries([]ta.Bar{{Period: time.Minute, End: time.Unix(60, 0), Open: num.Int(0), High: num.Int(0), Low: num.Int(0), Close: num.Int(0), Volume: num.Int(0)}})
	other, _ := ta.NewSeries([]ta.Bar{{Period: time.Minute, End: time.Unix(120, 0), Open: num.Int(0), High: num.Int(0), Low: num.Int(0), Close: num.Int(0), Volume: num.Int(0)}})
	fixed := ta.NewElliottWave5MomentumDivergenceRule(series.Close())
	candidatePivots := func() []ta.ElliottConfirmedPivot {
		values := []struct {
			idx, price int
			typ        ta.PivotType
		}{
			{0, 10, ta.PivotLow}, {5, 15, ta.PivotHigh}, {10, 12, ta.PivotLow}, {15, 20, ta.PivotHigh}, {20, 18, ta.PivotLow}, {25, 25, ta.PivotHigh},
		}
		out := make([]ta.ElliottConfirmedPivot, len(values))
		for i, v := range values {
			out[i], _ = ta.NewElliottConfirmedPivot(v.idx, v.idx+1, num.Int(int64(v.price)), v.typ)
		}
		return out
	}()
	candidate, _ := ta.NewElliottTopologyCandidate(ta.ElliottMotive5Grammar, ta.ElliottWaveBullish, candidatePivots)
	mustPanic("固定动量跨行情", func() { fixed.EvaluateOnSeries(candidate, other) })
	mustPanic("空动量指标", func() { ta.NewElliottWave5MomentumDivergenceRule(ta.Indicator{}) })
	mustPanic("空动量工厂", func() { ta.NewElliottWave5MomentumDivergenceRuleWithFactory(nil) })
	badFactory := ta.NewElliottWave5MomentumDivergenceRuleWithFactory(func(*ta.Series) ta.Indicator { return other.Close() })
	mustPanic("工厂返回跨行情指标", func() { badFactory.EvaluateOnSeries(candidate, series) })
}
