package ta_test

import (
	"math"
	"strconv"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func buildWaveResultAssessments(t *testing.T) []ta.ElliottBaseScenarioAssessment {
	t.Helper()
	swing := func(from, to int, fromPrice, toPrice string) ta.ElliottSwing {
		return ta.ElliottSwing{FromIndex: from, ToIndex: to, FromPrice: parse(t, fromPrice), ToPrice: parse(t, toPrice), Degree: ta.ElliottMinor}
	}
	swings := []ta.ElliottSwing{swing(0, 1, "100", "120"), swing(1, 2, "120", "110"),
		swing(2, 4, "110", "140"), swing(4, 5, "140", "130"), swing(5, 6, "130", "160")}
	ids := []string{"alpha", "beta", "gamma", "delta", "epsilon", "zeta", "eta", "theta", "iota", "kappa", "lambda"}
	assessments := make([]ta.ElliottBaseScenarioAssessment, 0, len(ids))
	for i, id := range ids {
		overall := .9 - float64(i)*.05
		confidence := ta.ElliottConfidence{Overall: parse(t, strconv.FormatFloat(overall, 'f', 4, 64)),
			FibonacciScore: parse(t, "0.8"), TimeProportionScore: parse(t, "0.7"),
			AlternationScore: parse(t, "0.6"), ChannelScore: parse(t, "0.5"), CompletenessScore: parse(t, "0.8"), PrimaryReason: "测试"}
		var direction *bool
		if i%3 == 0 {
			value := true
			direction = &value
		} else if i%3 == 1 {
			value := false
			direction = &value
		}
		phase := []ta.ElliottPhase{ta.ElliottWave1, ta.ElliottWave2, ta.ElliottWave3, ta.ElliottWave4, ta.ElliottWave5, ta.ElliottCorrectiveA}[i%6]
		scenarioType := ta.ScenarioImpulse
		if i%2 == 1 {
			scenarioType = ta.ScenarioCorrectiveZigzag
		}
		scenario, err := ta.NewElliottScenario(ta.ElliottScenarioConfig{
			ID: id, CurrentPhase: phase, Swings: swings, Confidence: confidence, Degree: ta.ElliottMinor,
			InvalidationPrice: parse(t, "90"), PrimaryTarget: parse(t, "120"), Type: scenarioType, StartIndex: i % 3, BullishDirection: direction,
		})
		if err != nil {
			t.Fatal(err)
		}
		fit := .8 - float64(i)*.03
		assessment, err := ta.NewElliottBaseScenarioAssessment(scenario, fit, 0.7, 0.6, nil)
		if err != nil {
			t.Fatal(err)
		}
		assessments = append(assessments, assessment)
	}
	return assessments
}

func resultTemplatePointers(typeText, directionText string) (*ta.ScenarioType, *bool) {
	var scenarioType *ta.ScenarioType
	if typeText != "-1" && typeText != "" {
		value := ta.ScenarioType(atoiOrFail(typeText))
		scenarioType = &value
	}
	var direction *bool
	if directionText == "1" {
		value := true
		direction = &value
	} else if directionText == "0" {
		value := false
		direction = &value
	}
	return scenarioType, direction
}

func atoiOrFail(text string) int {
	value, err := strconv.Atoi(text)
	if err != nil {
		panic(err)
	}
	return value
}

// 分析结果排序按返回完备、过滤子集、验收单调性与确定性验证。
func TestElliottWaveAnalysisResultRankingProperties(t *testing.T) {
	series, _ := reference(t, "reference", 41)
	assessments := buildWaveResultAssessments(t)
	result, err := ta.NewElliottWaveAnalysisResult(ta.ElliottMinor, nil, assessments, []string{"测试"})
	if err != nil {
		t.Fatal(err)
	}
	if recommended, ok := result.RecommendedScenario(); !ok || recommended.Scenario.ID != assessments[0].Scenario.ID {
		t.Fatal("推荐情景应为排序首项")
	}
	ranked, err := result.RankedBaseScenariosForSpan(0, 20)
	if err != nil || len(ranked) != len(assessments) {
		t.Fatalf("跨度重排应返回全部评估：len=%d err=%v", len(ranked), err)
	}
	seen := map[string]bool{}
	for _, item := range ranked {
		if seen[item.Scenario.ID] {
			t.Fatalf("跨度重排中出现重复情景 %s", item.Scenario.ID)
		}
		seen[item.Scenario.ID] = true
	}
	// 模板过滤是全体评估的子集，且结果确定。
	for _, template := range []struct {
		name string
		run  func() ([]ta.ElliottBaseScenarioAssessment, error)
	}{
		{"空模板", func() ([]ta.ElliottBaseScenarioAssessment, error) {
			return result.RankedBaseScenariosForSpanTemplate(0, 20, nil, ta.ElliottWave1, 1, nil, 0)
		}},
		{"冲量模板", func() ([]ta.ElliottBaseScenarioAssessment, error) {
			scenarioType := ta.ScenarioImpulse
			return result.RankedBaseScenariosForSpanTemplate(0, 20, &scenarioType, ta.ElliottWave3, 1, nil, 1)
		}},
	} {
		filtered, err := template.run()
		if err != nil {
			t.Fatalf("%s 失败：%v", template.name, err)
		}
		for _, item := range filtered {
			if !seen[item.Scenario.ID] {
				t.Fatalf("%s 返回了未知情景 %s", template.name, item.Scenario.ID)
			}
		}
		again, err := template.run()
		if err != nil || len(again) != len(filtered) {
			t.Fatalf("%s 的排序不可复现", template.name)
		}
		for i := range filtered {
			if again[i].Scenario.ID != filtered[i].Scenario.ID {
				t.Fatalf("%s 的排序顺序不可复现", template.name)
			}
		}
	}
	// 窗口排序：评分有界，宽松验收至少覆盖严格验收。
	scenarioType := ta.ScenarioImpulse
	windowRanked, err := result.RankedBaseScenariosForWindow(series, 0, 40, &scenarioType, ta.ElliottWave5, 1, nil, 0)
	if err != nil {
		t.Fatalf("窗口排序失败：%v", err)
	}
	for _, item := range windowRanked {
		for name, score := range map[string]float64{
			"窗口拟合": item.WindowFitScore, "锚点拟合": item.AnchorFitScore, "枢轴优势": item.PivotDominanceScore,
			"进展": item.ProgressionScore, "结构": item.StructureScore(), "规则": item.RuleScore(),
			"间距": item.SpacingScore(), "强度": item.StrengthScore(), "综合拟合": item.FitScore(),
		} {
			if score < 0 || score > 1+1e-9 || math.IsNaN(score) {
				t.Fatalf("窗口情景 %s 的%s %g 超出 [0,1]", item.Scenario().ID, name, score)
			}
		}
		lenient := item.PassesAnchoredWindowAcceptance(0, 40, .2, .2, .2, .2, 12)
		strict := item.PassesAnchoredWindowAcceptance(0, 40, .98, .95, .9, .9, 1)
		if strict && !lenient {
			t.Fatalf("窗口情景 %s 通过严格验收却未通过宽松验收", item.Scenario().ID)
		}
	}
	// 推荐（含回退）结果确定且属于评估集合。
	direction := true
	selected, ok, err := result.RecommendedAcceptedOrFallbackBaseScenarioForWindow(series, 0, 40, &scenarioType, ta.ElliottWave5, 1, &direction, 0, .2, .2, .2, .2)
	if err != nil {
		t.Fatalf("推荐窗口情景失败：%v", err)
	}
	if ok && !seen[selected.Scenario().ID] {
		t.Fatalf("推荐返回未知情景 %s", selected.Scenario().ID)
	}
	again, okAgain, err := result.RecommendedAcceptedOrFallbackBaseScenarioForWindow(series, 0, 40, &scenarioType, ta.ElliottWave5, 1, &direction, 0, .2, .2, .2, .2)
	if err != nil || ok != okAgain || (ok && selected.Scenario().ID != again.Scenario().ID) {
		t.Fatal("推荐窗口情景不可复现")
	}
}

func simpleResultScenario(t *testing.T, id string, fit float64) ta.ElliottCurrentPhaseAssessment {
	t.Helper()
	zero := num.Int(0)
	confidence := ta.ElliottConfidence{Overall: zero, FibonacciScore: zero, TimeProportionScore: zero, AlternationScore: zero, ChannelScore: zero, CompletenessScore: zero}
	scenario, err := ta.NewElliottScenario(ta.ElliottScenarioConfig{ID: id, CurrentPhase: ta.ElliottWave1, Confidence: confidence, Degree: ta.ElliottMinor, Type: ta.ScenarioImpulse})
	if err != nil {
		t.Fatal(err)
	}
	assessment, err := ta.NewElliottCurrentPhaseAssessment(scenario, ta.ElliottWave1, fit, zero, "1", zero, zero)
	if err != nil {
		t.Fatal(err)
	}
	return assessment
}

func TestElliottWaveAnalysisResultModelsAndValidation(t *testing.T) {
	series, _ := reference(t, "reference", 41)
	assessments := buildWaveResultAssessments(t)
	result, _ := ta.NewElliottWaveAnalysisResult(ta.ElliottMinor, []ta.ElliottDegreeAnalysis{{Degree: ta.ElliottMinor}}, assessments, nil)
	if analysis, ok := result.AnalysisFor(ta.ElliottMinor); !ok || analysis.Degree != ta.ElliottMinor {
		t.Fatal("单级别查询失败")
	}
	if _, ok := result.AnalysisFor(ta.ElliottCycle); ok {
		t.Fatal("不存在的级别不应命中")
	}
	if ranked, _ := result.RankedBaseScenariosForSpan(0, 20); len(ranked) != len(assessments) {
		t.Fatal("跨度重排应返回全部评估")
	}
	if _, _, err := result.RecommendedBaseScenarioForSpan(-1, 2, nil, ta.ElliottWave1, 1, nil, 0); err == nil {
		t.Fatal("负起点应返回错误")
	}
	if _, err := result.RankedBaseScenariosForSpan(2, 1); err == nil {
		t.Fatal("逆序跨度应返回错误")
	}
	if _, err := result.RankedBaseScenariosForSpanTemplate(0, 20, nil, ta.ElliottPhase(99), 1, nil, 0); err == nil {
		t.Fatal("无效终端阶段应返回错误")
	}
	if _, err := result.RankedBaseScenariosForSpanTemplate(0, 20, nil, ta.ElliottWave1, 0, nil, 0); err == nil {
		t.Fatal("零浪数应返回错误")
	}
	if _, err := result.RankedBaseScenariosForSpanTemplate(0, 20, nil, ta.ElliottWave1, 1, nil, -1); err == nil {
		t.Fatal("负漂移应返回错误")
	}
	empty, _ := ta.NewSeries(nil)
	if _, err := result.RankedBaseScenariosForWindow(empty, 0, 0, nil, ta.ElliottWave1, 1, nil, 0); err == nil {
		t.Fatal("空行情窗口应返回错误")
	}
	if _, err := result.RankedBaseScenariosForWindow(series, 41, 41, nil, ta.ElliottWave1, 1, nil, 0); err == nil {
		t.Fatal("越界窗口应返回错误")
	}
	if _, err := ta.NewElliottWaveAnalysisResult(ta.ElliottDegree(99), nil, nil, nil); err == nil {
		t.Fatal("无效结果基础级别应返回错误")
	}
	if _, err := ta.NewElliottDegreeAnalysis(ta.ElliottMinor, 0, -1, 0, .5, ta.ElliottAnalysisResult{}); err == nil {
		t.Fatal("负 K 线数应返回错误")
	}
	if _, err := ta.NewElliottDegreeAnalysis(ta.ElliottMinor, 0, 1, 0, math.NaN(), ta.ElliottAnalysisResult{}); err == nil {
		t.Fatal("NaN 历史拟合应返回错误")
	}
	if analysis, err := ta.NewElliottDegreeAnalysis(ta.ElliottMinor, 0, 1, 0, 1, ta.ElliottAnalysisResult{}); err != nil || analysis.HistoryFitScore != 1 {
		t.Fatal("有效单级别分析构造失败")
	}
	for _, invalid := range []float64{math.NaN(), math.Inf(1), -.1, 1.1} {
		if _, err := ta.NewElliottBaseScenarioAssessment(assessments[0].Scenario, invalid, .5, .5, nil); err == nil {
			t.Fatal("无效基础评分应被拒绝")
		}
		if _, err := ta.NewElliottWindowScenarioAssessment(assessments[0], invalid, .5, .5, .5); err == nil {
			t.Fatal("无效窗口评分应被拒绝")
		}
		if _, err := ta.NewElliottSupportingScenarioMatch(ta.ElliottMinor, "s", invalid, .5, .5, .5); err == nil {
			t.Fatal("无效支持评分应被拒绝")
		}
	}
	window, _ := ta.NewElliottWindowScenarioAssessment(assessments[0], .8, .7, .6, .5)
	if _, err := ta.NewElliottHistoricalLegAssessment(2, 2, true, window, true); err == nil {
		t.Fatal("历史段结束不大于起始应被拒绝")
	}
	bullLeg, _ := ta.NewElliottHistoricalLegAssessment(0, 10, true, window, true)
	bearLeg, _ := ta.NewElliottHistoricalLegAssessment(10, 20, false, window, false)
	if _, err := ta.NewElliottHistoricalCycleAssessment(bearLeg, bullLeg); err == nil {
		t.Fatal("方向错误的历史周期应被拒绝")
	}
	if cycle, err := ta.NewElliottHistoricalCycleAssessment(bullLeg, bearLeg); err != nil || cycle.BullishLeg.Scenario().ID != "alpha" {
		t.Fatal("有效历史周期构造失败")
	}
	first := simpleResultScenario(t, "A", .8)
	second := simpleResultScenario(t, "B", .7)
	if first.CompareTo(second) >= 0 {
		t.Fatal("当前阶段评估应按拟合分降序比较")
	}
	candidateA1, _ := ta.NewElliottCurrentCycleCandidate(2, num.Int(1), first, .9, .8, "甲")
	candidateA2, _ := ta.NewElliottCurrentCycleCandidate(1, num.Int(1), first, .8, .8, "乙")
	candidateB, _ := ta.NewElliottCurrentCycleCandidate(0, num.Int(1), second, .7, .7, "丙")
	if candidateA1.CompareTo(candidateA2) <= 0 || candidateA2.CompareTo(candidateA1) >= 0 {
		t.Fatal("同分候选应按起点升序比较")
	}
	cycle := ta.ElliottCurrentCycleAssessment{Candidates: []ta.ElliottCurrentCycleCandidate{candidateA1, candidateB, candidateA2}}
	distinct := cycle.DistinctCandidates(2)
	if len(distinct) != 2 || distinct[0].Fit.Scenario.ID != "A" || distinct[1].Fit.Scenario.ID != "B" || len(cycle.DistinctCandidates(0)) != 0 {
		t.Fatal("当前周期候选去重不符")
	}
	mustPanic := func(name string, run func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Fatalf("%s 应 panic", name)
			}
		}()
		run()
	}
	mustPanic("无效查询级别", func() { result.AnalysisFor(ta.ElliottDegree(99)) })
	mustPanic("无效验收阈值", func() { window.PassesAnchoredWindowAcceptance(0, 10, 1.1, .5, .5, .5, 1) })
}
