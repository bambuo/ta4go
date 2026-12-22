package elliottwave_test

import (
	"math"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/elliottwave"
)

func elliottNear(left, right float64) bool {
	return math.Abs(left-right) <= 1e-12*max(1, math.Abs(right))
}

func elliottFinite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func elliottInRange(value, lower, upper float64) bool {
	return elliottFinite(value) && value >= lower && value <= upper
}

func sameElliottFloat(left, right float64) bool {
	if math.IsNaN(left) && math.IsNaN(right) {
		return true
	}
	return left == right
}

func sameElliottScenario(left, right *ta.ElliottScenario) bool {
	if left == nil || right == nil {
		return left == right
	}
	if left.ID != right.ID || left.CurrentPhase != right.CurrentPhase ||
		left.Type != right.Type || left.Degree != right.Degree ||
		len(left.Swings) != len(right.Swings) {
		return false
	}
	if !left.Confidence.IsValid() || !right.Confidence.IsValid() {
		return left.Confidence.IsValid() == right.Confidence.IsValid()
	}
	return sameElliottFloat(left.Confidence.AsPercentage(), right.Confidence.AsPercentage())
}

func validElliottPhase(phase ta.ElliottPhase) bool {
	return phase >= ta.ElliottNone && phase <= ta.ElliottCorrectiveC
}

func validScenarioType(typ ta.ScenarioType) bool {
	return typ >= ta.ScenarioImpulse && typ <= ta.ScenarioUnknown
}

func validTrendDirection(direction ta.ElliottTrendDirection) bool {
	return direction >= ta.ElliottBullish && direction <= ta.ElliottTrendUnknown
}

func validElliottDegree(degree ta.ElliottDegree) bool {
	return degree >= ta.ElliottGrandSupercycle && degree <= ta.ElliottSubMinuette
}

func exampleResourcePath(resource string) string {
	return filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources", filepath.FromSlash(resource))
}

func loadExampleSeries(t *testing.T, resource string) *ta.Series {
	t.Helper()
	series, err := elliottwave.LoadOssifiedElliottSeries(exampleResourcePath(resource))
	if err != nil {
		t.Fatalf("加载示例行情 %s 失败：%v", resource, err)
	}
	return series
}

func assertScenarioShape(t *testing.T, label string, scenario ta.ElliottScenario) {
	t.Helper()
	if scenario.ID == "" {
		t.Errorf("%s 情景缺少标识", label)
	}
	if !validElliottPhase(scenario.CurrentPhase) {
		t.Errorf("%s 阶段非法：%s", label, scenario.CurrentPhase)
	}
	if !validScenarioType(scenario.Type) {
		t.Errorf("%s 类型非法：%s", label, scenario.Type)
	}
	if !validElliottDegree(scenario.Degree) {
		t.Errorf("%s 级别非法：%s", label, scenario.Degree)
	}
	if !scenario.Confidence.IsValid() {
		t.Errorf("%s 置信度无效", label)
		return
	}
	percentage := scenario.Confidence.AsPercentage()
	if !elliottInRange(percentage, 0, 100) {
		t.Errorf("%s 置信度百分比超出范围：%v", label, percentage)
	}
	if scenario.HasKnownDirection() && scenario.IsBullish() == scenario.IsBearish() {
		t.Errorf("%s 方向标志矛盾", label)
	}
}

func TestAdaptiveSwingDemoProperties(t *testing.T) {
	series := loadExampleSeries(t, elliottwave.ElliottBTCResource)
	result, err := elliottwave.RunAdaptiveSwingDemo(series)
	if err != nil {
		t.Fatal(err)
	}
	baseDegree := elliottwave.AutoSelectDegree(series)
	if result.BaseDegree != baseDegree {
		t.Errorf("基础级别为 %s，期望自动选择 %s", result.BaseDegree, baseDegree)
	}
	if result.Analysis.BaseDegree != baseDegree {
		t.Errorf("分析基础级别为 %s，期望 %s", result.Analysis.BaseDegree, baseDegree)
	}
	if result.TrendBias != result.BaseResult.TrendBias {
		t.Errorf("趋势偏差副本不一致：%+v 与 %+v", result.TrendBias, result.BaseResult.TrendBias)
	}
	if !validTrendDirection(result.TrendBias.Direction) {
		t.Errorf("趋势方向非法：%s", result.TrendBias.Direction)
	}
	if len(result.Scenarios) == 0 || len(result.Scenarios) > 3 {
		t.Fatalf("自适应情景观测数量应在 1 到 3 之间，实际 %d", len(result.Scenarios))
	}
	baseScenario, hasBase := result.BaseResult.Scenarios.Base()
	if hasBase && result.Scenarios[0].Label != "BASE" {
		t.Errorf("首个观测应为 BASE，实际 %q", result.Scenarios[0].Label)
	}

	labels := map[string]bool{}
	for i, observation := range result.Scenarios {
		if observation.Label == "" || labels[observation.Label] {
			t.Errorf("第 %d 个观测标签为空或重复：%q", i, observation.Label)
		}
		labels[observation.Label] = true
		assertScenarioShape(t, "自适应情景 "+observation.Label, observation.Scenario)
		if hasBase && i == 0 && observation.Scenario.ID != baseScenario.ID {
			t.Errorf("BASE 观测对应 %s，期望 %s", observation.Scenario.ID, baseScenario.ID)
		}
		if !elliottInRange(observation.ConfidencePercentage, 0, 100) {
			t.Errorf("观测 %q 置信度百分比超出范围：%v", observation.Label, observation.ConfidencePercentage)
		}
		if observation.Scenario.Confidence.IsValid() &&
			!elliottNear(observation.ConfidencePercentage, observation.Scenario.Confidence.AsPercentage()) {
			t.Errorf("观测 %q 置信度百分比 %v 与情景 %v 不一致",
				observation.Label, observation.ConfidencePercentage, observation.Scenario.Confidence.AsPercentage())
		}
		breakdown, hasBreakdown := result.BaseResult.BreakdownFor(observation.Scenario)
		if hasBreakdown && len(observation.Factors) != len(breakdown.Factors) {
			t.Errorf("观测 %q 因素数量为 %d，期望 %d", observation.Label, len(observation.Factors), len(breakdown.Factors))
		}
		if !hasBreakdown && len(observation.Factors) != 0 {
			t.Errorf("观测 %q 缺少分解却包含 %d 个因素", observation.Label, len(observation.Factors))
		}
		weightSum := 0.0
		for f, factor := range observation.Factors {
			if factor.Name == "" {
				t.Errorf("观测 %q 第 %d 个因素缺少名称", observation.Label, f)
			}
			if !elliottInRange(factor.Score, 0, 1) {
				t.Errorf("观测 %q 因素 %q 得分超出范围：%v", observation.Label, factor.Name, factor.Score)
			}
			if !elliottInRange(factor.Weight, 0, 1) {
				t.Errorf("观测 %q 因素 %q 权重超出范围：%v", observation.Label, factor.Name, factor.Weight)
			}
			weightSum += factor.Weight
		}
		if len(observation.Factors) > 0 && !elliottNear(weightSum, 1) {
			t.Errorf("观测 %q 因素权重和为 %v，期望 1", observation.Label, weightSum)
		}
	}

	repeat, err := elliottwave.RunAdaptiveSwingDemo(series)
	if err != nil {
		t.Fatal(err)
	}
	if result.BaseDegree != repeat.BaseDegree || result.TrendBias != repeat.TrendBias ||
		len(result.Scenarios) != len(repeat.Scenarios) {
		t.Fatal("重复运行自适应摆动演示结果不一致")
	}
	for i := range result.Scenarios {
		left, right := result.Scenarios[i], repeat.Scenarios[i]
		if left.Label != right.Label || left.Scenario.ID != right.Scenario.ID ||
			left.Scenario.CurrentPhase != right.Scenario.CurrentPhase ||
			left.Scenario.Type != right.Scenario.Type ||
			!sameElliottFloat(left.ConfidencePercentage, right.ConfidencePercentage) ||
			len(left.Factors) != len(right.Factors) {
			t.Errorf("第 %d 个自适应情景观测重复运行不一致", i)
			continue
		}
		for f := range left.Factors {
			leftFactor, rightFactor := left.Factors[f], right.Factors[f]
			if leftFactor.Name != rightFactor.Name ||
				!sameElliottFloat(leftFactor.Score, rightFactor.Score) ||
				!sameElliottFloat(leftFactor.Weight, rightFactor.Weight) {
				t.Errorf("第 %d 个观测第 %d 个因素重复运行不一致", i, f)
			}
		}
	}
}

func TestMultiDegreeDemoProperties(t *testing.T) {
	series := loadExampleSeries(t, elliottwave.ElliottBTC20Resource)
	result, err := elliottwave.RunMultiDegreeDemo(series)
	if err != nil {
		t.Fatal(err)
	}
	baseDegree := elliottwave.AutoSelectDegree(series)
	if result.BaseDegree != baseDegree {
		t.Errorf("基础级别为 %s，期望自动选择 %s", result.BaseDegree, baseDegree)
	}
	if result.Analysis.BaseDegree != baseDegree {
		t.Errorf("分析基础级别为 %s，期望 %s", result.Analysis.BaseDegree, baseDegree)
	}
	if len(result.Analysis.Analyses) == 0 || len(result.Analysis.Analyses) > 3 {
		t.Fatalf("多级别分析数量应在 1 到 3 之间，实际 %d", len(result.Analysis.Analyses))
	}
	seenDegrees := map[ta.ElliottDegree]bool{}
	hasBaseAnalysis := false
	for _, analysis := range result.Analysis.Analyses {
		if !validElliottDegree(analysis.Degree) {
			t.Errorf("级别非法：%s", analysis.Degree)
		}
		if seenDegrees[analysis.Degree] {
			t.Errorf("级别 %s 重复出现", analysis.Degree)
		}
		seenDegrees[analysis.Degree] = true
		if analysis.Degree == baseDegree {
			hasBaseAnalysis = true
		}
		if analysis.BarCount <= 0 || analysis.BarCount > series.Len() {
			t.Errorf("级别 %s 的 K 线数量 %d 超出范围 [1,%d]", analysis.Degree, analysis.BarCount, series.Len())
		}
		if analysis.BarDuration <= 0 {
			t.Errorf("级别 %s 的 K 线周期应为正，实际 %s", analysis.Degree, analysis.BarDuration)
		}
		if !elliottInRange(analysis.HistoryFitScore, 0, 1) {
			t.Errorf("级别 %s 的历史拟合分数超出范围：%v", analysis.Degree, analysis.HistoryFitScore)
		}
		if analysis.Analysis.Degree != analysis.Degree {
			t.Errorf("级别 %s 的分析结果级别为 %s", analysis.Degree, analysis.Analysis.Degree)
		}
		bias := analysis.Analysis.TrendBias
		if !validTrendDirection(bias.Direction) {
			t.Errorf("级别 %s 的趋势方向非法：%s", analysis.Degree, bias.Direction)
		}
		if bias.TotalScenarios() != analysis.Analysis.Scenarios.Size() {
			t.Errorf("级别 %s 趋势偏差情景数 %d 与情景集大小 %d 不一致",
				analysis.Degree, bias.TotalScenarios(), analysis.Analysis.Scenarios.Size())
		}
		if bias.KnownDirectionCount() != bias.BullishCount+bias.BearishCount {
			t.Errorf("级别 %s 已知方向计数不一致：%+v", analysis.Degree, bias)
		}
		if bias.BullishWeight < 0 || bias.BearishWeight < 0 ||
			!elliottFinite(bias.BullishWeight) || !elliottFinite(bias.BearishWeight) {
			t.Errorf("级别 %s 方向权重非法：%+v", analysis.Degree, bias)
		}
		if base, ok := analysis.Analysis.Scenarios.Base(); ok {
			assertScenarioShape(t, "多级别基础情景 "+analysis.Degree.String(), base)
		}
	}
	if !hasBaseAnalysis {
		t.Errorf("多级别分析缺少基础级别 %s", baseDegree)
	}

	recommended, hasRecommended := result.Analysis.RecommendedScenario()
	if result.HasRecommended != hasRecommended {
		t.Errorf("推荐标志为 %v，但分析推荐结果为 %v", result.HasRecommended, hasRecommended)
	}
	if result.HasRecommended {
		if result.Recommended.Scenario.ID != recommended.Scenario.ID {
			t.Errorf("推荐情景标识为 %s，期望 %s", result.Recommended.Scenario.ID, recommended.Scenario.ID)
		}
		assertScenarioShape(t, "推荐情景", result.Recommended.Scenario)
		if !elliottInRange(result.Recommended.ConfidenceScore, 0, 1) {
			t.Errorf("推荐置信度分数超出范围：%v", result.Recommended.ConfidenceScore)
		}
		if !elliottInRange(result.Recommended.CrossDegreeScore, 0, 1) {
			t.Errorf("跨级别分数超出范围：%v", result.Recommended.CrossDegreeScore)
		}
		if !elliottInRange(result.Recommended.CompositeScore, 0, 1) {
			t.Errorf("综合分数超出范围：%v", result.Recommended.CompositeScore)
		}
		for i, match := range result.Recommended.SupportingMatches {
			if !validElliottDegree(match.Degree) {
				t.Errorf("第 %d 个支持匹配级别非法：%s", i, match.Degree)
			}
			if match.ScenarioID == "" {
				t.Errorf("第 %d 个支持匹配缺少情景标识", i)
			}
			if !elliottInRange(match.CompatibilityScore, 0, 1) ||
				!elliottInRange(match.WeightedCompatibility, 0, 1) ||
				!elliottInRange(match.HistoryFitScore, 0, 1) {
				t.Errorf("第 %d 个支持匹配评分超出范围：%+v", i, match)
			}
		}
	}
	if !reflect.DeepEqual(result.Notes, result.Analysis.Notes) {
		t.Errorf("演示说明副本不一致：%v 与 %v", result.Notes, result.Analysis.Notes)
	}
	repeat, err := elliottwave.RunMultiDegreeDemo(series)
	if err != nil {
		t.Fatal(err)
	}
	deterministic := result.BaseDegree == repeat.BaseDegree &&
		result.HasRecommended == repeat.HasRecommended &&
		len(result.Analysis.Analyses) == len(repeat.Analysis.Analyses) &&
		reflect.DeepEqual(result.Notes, repeat.Notes) &&
		reflect.DeepEqual(result.Recommended, repeat.Recommended)
	if deterministic {
		for i := range result.Analysis.Analyses {
			left := result.Analysis.Analyses[i]
			right := repeat.Analysis.Analyses[i]
			if left.Degree != right.Degree || left.Index != right.Index ||
				left.BarCount != right.BarCount || left.BarDuration != right.BarDuration ||
				!sameElliottFloat(left.HistoryFitScore, right.HistoryFitScore) {
				deterministic = false
			}
		}
	}
	if !deterministic {
		t.Error("重复运行多级别演示结果不一致")
	}
	if len(result.Notes) > 0 {
		original := result.Analysis.Notes[0]
		result.Notes[0] = "mutated"
		if result.Analysis.Notes[0] != original {
			t.Error("修改演示说明副本影响了分析结果中的说明")
		}
	}
}

func TestPatternProfileDemoProperties(t *testing.T) {
	series := loadExampleSeries(t, elliottwave.ElliottBTCResource)
	result, err := elliottwave.RunPatternProfileDemo(series)
	if err != nil {
		t.Fatal(err)
	}
	baseDegree := elliottwave.AutoSelectDegree(series)
	if result.BaseDegree != baseDegree {
		t.Errorf("基础级别为 %s，期望自动选择 %s", result.BaseDegree, baseDegree)
	}
	cases := []struct {
		name     string
		snapshot ta.ElliottWaveAnalysisResult
		base     *ta.ElliottScenario
	}{
		{"default", result.DefaultSnapshot, result.DefaultBase},
		{"pattern", result.PatternSnapshot, result.PatternBase},
	}
	for _, tc := range cases {
		if tc.snapshot.BaseDegree != baseDegree {
			t.Errorf("%s 快照基础级别为 %s，期望 %s", tc.name, tc.snapshot.BaseDegree, baseDegree)
		}
		analysis, ok := tc.snapshot.AnalysisFor(baseDegree)
		if !ok {
			t.Errorf("%s 快照缺少基础级别 %s", tc.name, baseDegree)
			continue
		}
		if analysis.Analysis.Degree != baseDegree {
			t.Errorf("%s 快照基础级别分析为 %s", tc.name, analysis.Analysis.Degree)
		}
		base, hasBase := analysis.Analysis.Scenarios.Base()
		if hasBase != (tc.base != nil) {
			t.Errorf("%s 基础情景存在性不一致：快照 %v，结果 %v", tc.name, hasBase, tc.base != nil)
		}
		if tc.base != nil {
			assertScenarioShape(t, tc.name+" 基础情景", *tc.base)
			if tc.base.ID != base.ID || tc.base.CurrentPhase != base.CurrentPhase || tc.base.Type != base.Type {
				t.Errorf("%s 基础情景与快照不一致：%+v 与 %+v", tc.name, *tc.base, base)
			}
		}
	}
	if len(result.DefaultSnapshot.Analyses) != len(result.PatternSnapshot.Analyses) {
		t.Fatalf("默认与模式感知快照分析数量不一致：%d 与 %d",
			len(result.DefaultSnapshot.Analyses), len(result.PatternSnapshot.Analyses))
	}
	for i := range result.DefaultSnapshot.Analyses {
		left := result.DefaultSnapshot.Analyses[i]
		right := result.PatternSnapshot.Analyses[i]
		if left.Degree != right.Degree || left.Index != right.Index ||
			left.BarCount != right.BarCount || left.BarDuration != right.BarDuration {
			t.Errorf("第 %d 个级别分析元数据不一致：%+v 与 %+v", i, left, right)
		}
	}
	repeat, err := elliottwave.RunPatternProfileDemo(series)
	if err != nil {
		t.Fatal(err)
	}
	deterministic := result.BaseDegree == repeat.BaseDegree &&
		sameElliottScenario(result.DefaultBase, repeat.DefaultBase) &&
		sameElliottScenario(result.PatternBase, repeat.PatternBase) &&
		len(result.DefaultSnapshot.Analyses) == len(repeat.DefaultSnapshot.Analyses) &&
		len(result.PatternSnapshot.Analyses) == len(repeat.PatternSnapshot.Analyses)
	if deterministic {
		for i := range result.DefaultSnapshot.Analyses {
			left := result.DefaultSnapshot.Analyses[i]
			right := repeat.DefaultSnapshot.Analyses[i]
			if left.Degree != right.Degree || left.Index != right.Index ||
				left.BarCount != right.BarCount || left.BarDuration != right.BarDuration ||
				!sameElliottFloat(left.HistoryFitScore, right.HistoryFitScore) {
				deterministic = false
			}
			leftPattern := result.PatternSnapshot.Analyses[i]
			rightPattern := repeat.PatternSnapshot.Analyses[i]
			if leftPattern.Degree != rightPattern.Degree || leftPattern.Index != rightPattern.Index ||
				leftPattern.BarCount != rightPattern.BarCount || leftPattern.BarDuration != rightPattern.BarDuration ||
				!sameElliottFloat(leftPattern.HistoryFitScore, rightPattern.HistoryFitScore) {
				deterministic = false
			}
		}
	}
	if !deterministic {
		t.Error("重复运行模式轮廓演示结果不一致")
	}
}

func TestElliottDemoValidationAndPresetAliases(t *testing.T) {
	if _, err := elliottwave.LoadOssifiedElliottSeries(""); err == nil {
		t.Fatal("空资源路径应被拒绝")
	}
	if _, err := elliottwave.LoadOssifiedElliottSeries(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("缺失的固化资源应被拒绝")
	}
	if _, ok := elliottwave.ParseOssifiedPreset("unknown"); ok {
		t.Fatal("未知预设不应解析成功")
	}
	aliasIDs := map[string]string{"btc": "BTC", "ETH": "ETH", "s&p500": "SP500", "^GSPC": "SP500", " gspc ": "SP500"}
	for token, wantID := range aliasIDs {
		preset, ok := elliottwave.ParseOssifiedPreset(token)
		if !ok {
			t.Errorf("预设别名 %q 应可解析", token)
			continue
		}
		if preset.ID != wantID || preset.Resource == "" || preset.SeriesName == "" {
			t.Errorf("预设别名 %q 解析结果不完整：%+v", token, preset)
		}
	}

	emptySeries, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal(err)
	}
	if elliottwave.AutoSelectDegree(nil) != ta.ElliottPrimary ||
		elliottwave.AutoSelectDegree(emptySeries) != ta.ElliottPrimary {
		t.Error("空行情应回退到 PRIMARY 级别")
	}
	demos := map[string]func(*ta.Series) error{
		"自适应摆动": func(series *ta.Series) error {
			_, err := elliottwave.RunAdaptiveSwingDemo(series)
			return err
		},
		"多级别": func(series *ta.Series) error {
			_, err := elliottwave.RunMultiDegreeDemo(series)
			return err
		},
		"模式轮廓": func(series *ta.Series) error {
			_, err := elliottwave.RunPatternProfileDemo(series)
			return err
		},
	}
	for name, run := range demos {
		if err := run(nil); err == nil {
			t.Errorf("%s演示应拒绝 nil 行情", name)
		}
		if err := run(emptySeries); err == nil {
			t.Errorf("%s演示应拒绝空行情", name)
		}
	}
}
