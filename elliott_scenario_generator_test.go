package ta_test

import (
	"math"
	"strings"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func scenarioGeneratorChannel(t *testing.T, kind, code string) *ta.ElliottChannel {
	t.Helper()
	if code == "-" {
		return nil
	}
	value := func(s string) num.Num {
		if s == "NaN" {
			return num.NaN()
		}
		if kind == "double" {
			return num.Double(mustFloat(s))
		}
		return parse(t, s)
	}
	parts := strings.Split(code, ":")
	if len(parts) != 3 {
		t.Fatalf("无效通道文本 %q", code)
	}
	return &ta.ElliottChannel{Upper: value(parts[0]), Lower: value(parts[1]), Median: value(parts[2])}
}

func buildScenarioGenerator(t *testing.T, kind, config string) *ta.ElliottScenarioGenerator {
	t.Helper()
	prototype := confidencePrototype(kind)
	switch config {
	case "default":
		return ta.NewElliottScenarioGenerator(prototype)
	case "lowThreshold":
		return ta.NewElliottScenarioGeneratorWithOptions(prototype, .01, 10)
	case "highThreshold":
		return ta.NewElliottScenarioGeneratorWithOptions(prototype, .60, 5)
	case "impulseOnly":
		return ta.NewElliottScenarioGeneratorWithModel(prototype, .05, 5, ta.DefaultScenarioTypeConfidenceModel(prototype), ta.PatternsOf(ta.ScenarioImpulse))
	case "correctiveOnly":
		return ta.NewElliottScenarioGeneratorWithModel(prototype, .05, 5, ta.DefaultScenarioTypeConfidenceModel(prototype), ta.PatternsWithout(ta.ScenarioImpulse))
	case "patternAware":
		return ta.NewElliottScenarioGeneratorWithModel(prototype, .05, 5, ta.PatternAwareScenarioTypeConfidenceModel(prototype), ta.AllPatterns())
	case "maxOne":
		return ta.NewElliottScenarioGeneratorWithOptions(prototype, .01, 1)
	case "maxZero":
		return ta.NewElliottScenarioGeneratorWithOptions(prototype, 0, 0)
	case "negativeMin":
		return ta.NewElliottScenarioGeneratorWithOptions(prototype, -1, 5)
	default:
		t.Fatalf("未知生成器配置 %s", config)
		return nil
	}
}

func checkScenarioTargets(t *testing.T, kind, label, encoded string, got []num.Num) {
	t.Helper()
	if encoded == "-" {
		if len(got) != 0 {
			t.Fatalf("%s 目标应为空，实际为 %v", label, got)
		}
		return
	}
	tokens := strings.Split(encoded, "|")
	if len(tokens) != len(got) {
		t.Fatalf("%s 目标数量为 %d，预期 %d", label, len(got), len(tokens))
	}
	for i, token := range tokens {
		checkConfidenceNumber(t, kind, label+" 目标", token, got[i])
	}
}

// 情景生成器按合成摆动验证：配置过滤、情景结构自洽、诊断计数关系与确定性。
func TestElliottScenarioGeneratorProperties(t *testing.T) {
	sequence := func(kind string) []ta.ElliottSwing {
		makeSwing := func(from, to int, fromPrice, toPrice string) ta.ElliottSwing {
			value := func(text string) num.Num {
				if kind == "double" {
					return num.Double(mustFloat(text))
				}
				return parse(t, text)
			}
			return ta.ElliottSwing{FromIndex: from, ToIndex: to, FromPrice: value(fromPrice), ToPrice: value(toPrice), Degree: ta.ElliottMinor}
		}
		return []ta.ElliottSwing{
			makeSwing(0, 2, "100", "120"), makeSwing(2, 4, "120", "110"),
			makeSwing(4, 7, "110", "140"), makeSwing(7, 8, "140", "130"), makeSwing(8, 10, "130", "160"),
			makeSwing(10, 12, "160", "145"), makeSwing(12, 14, "145", "170"), makeSwing(14, 16, "170", "150"),
			makeSwing(16, 19, "150", "190"),
		}
	}
	channel := &ta.ElliottChannel{Upper: parse(t, "180"), Lower: parse(t, "100"), Median: parse(t, "140")}
	configs := []string{"default", "lowThreshold", "highThreshold", "impulseOnly", "correctiveOnly", "patternAware", "maxOne", "maxZero"}
	for _, kind := range []string{"decimal", "double"} {
		swings := sequence(kind)
		for _, config := range configs {
			label := kind + "/" + config
			generator := buildScenarioGenerator(t, kind, config)
			set := generator.GenerateAt(swings, ta.ElliottMinor, channel, 7)
			d := generator.LastDiagnostics()
			if set.BarIndex() != 7 {
				t.Fatalf("%s 集合索引为 %d", label, set.BarIndex())
			}
			if d.RetainedScenarioCount != set.Size() || d.CandidateScenarioCountBeforePrune < set.Size() ||
				d.ImpulseDecompositionBranchCount < 0 || d.CorrectiveDecompositionBranchCount < 0 ||
				d.ImpulseDecompositionPrunedBranchCount < 0 || d.CorrectiveDecompositionPrunedBranchCount < 0 {
				t.Fatalf("%s 诊断计数不自洽：%+v，集合大小 %d", label, d, set.Size())
			}
			if config == "maxZero" && !set.IsEmpty() {
				t.Fatalf("%s 最大情景数为零应返回空集合", label)
			}
			if config == "maxOne" && set.Size() > 1 {
				t.Fatalf("%s 最大情景数为一却返回 %d 个", label, set.Size())
			}
			ids := map[string]bool{}
			for _, scenario := range set.All() {
				if scenario.ID == "" || ids[scenario.ID] {
					t.Fatalf("%s 情景编号缺失或重复：%q", label, scenario.ID)
				}
				ids[scenario.ID] = true
				if config == "impulseOnly" && scenario.Type != ta.ScenarioImpulse {
					t.Fatalf("%s 仅冲量配置生成了 %s", label, scenario.Type)
				}
				if config == "correctiveOnly" && scenario.Type == ta.ScenarioImpulse {
					t.Fatalf("%s 仅修正配置生成了冲量情景", label)
				}
				if scenario.CurrentPhase > ta.ElliottCorrectiveC || scenario.Type > ta.ScenarioUnknown ||
					scenario.Degree > ta.ElliottDegree(99) {
					t.Fatalf("%s 情景枚举越界：%+v", label, scenario)
				}
				if scenario.StartIndex < 0 {
					t.Fatalf("%s 情景起始索引为负", label)
				}
				for _, target := range scenario.FibonacciTargets {
					if !target.IsNaN() && target.Float64() <= 0 {
						t.Fatalf("%s 情景目标 %s 非正", label, target.String())
					}
				}
				for name, v := range map[string]num.Num{
					"总分": scenario.Confidence.Overall, "斐波那契": scenario.Confidence.FibonacciScore,
					"时间比例": scenario.Confidence.TimeProportionScore, "交替": scenario.Confidence.AlternationScore,
					"通道": scenario.Confidence.ChannelScore, "完整性": scenario.Confidence.CompletenessScore,
				} {
					if !v.IsNaN() {
						f := v.Float64()
						if math.IsInf(f, 0) || f < 0 {
							t.Fatalf("%s 置信度%s %g 非法", label, name, f)
						}
					}
				}
				if scenario.Confidence.PrimaryReason == "" {
					t.Fatalf("%s 情景缺少主因", label)
				}
			}
			again := buildScenarioGenerator(t, kind, config).GenerateAt(swings, ta.ElliottMinor, channel, 7)
			if again.Size() != set.Size() || scenarioIDs(set.All()) != scenarioIDs(again.All()) {
				t.Fatalf("%s 生成结果不可复现：%s vs %s", label, scenarioIDs(set.All()), scenarioIDs(again.All()))
			}
		}
		// 空输入返回空集与空诊断；无通道也应可生成。
		generator := buildScenarioGenerator(t, kind, "default")
		if empty := generator.GenerateAt(nil, ta.ElliottMinor, nil, 3); !empty.IsEmpty() || empty.BarIndex() != 3 {
			t.Fatalf("%s 空摆动应返回空集合", kind)
		}
		if noChannel := buildScenarioGenerator(t, kind, "default").GenerateAt(swings, ta.ElliottMinor, nil, 7); noChannel.BarIndex() != 7 {
			t.Fatalf("%s 无通道生成索引错误", kind)
		}
	}
}

// 情景生成器工具按合成输入验证：分解枢轴有序、评分有界、部分分解判定确定。
func TestElliottScenarioGeneratorUtilityProperties(t *testing.T) {
	generator := ta.NewElliottScenarioGenerator(num.Int(0))
	swings := []ta.ElliottSwing{
		{FromIndex: 0, ToIndex: 3, FromPrice: num.Int(100), ToPrice: num.Int(120), Degree: ta.ElliottMinor},
		{FromIndex: 3, ToIndex: 5, FromPrice: num.Int(120), ToPrice: num.Int(110), Degree: ta.ElliottMinor},
		{FromIndex: 5, ToIndex: 8, FromPrice: num.Int(110), ToPrice: num.Int(140), Degree: ta.ElliottMinor},
		{FromIndex: 8, ToIndex: 10, FromPrice: num.Int(140), ToPrice: num.Int(130), Degree: ta.ElliottMinor},
		{FromIndex: 10, ToIndex: 13, FromPrice: num.Int(130), ToPrice: num.Int(160), Degree: ta.ElliottMinor},
		{FromIndex: 13, ToIndex: 15, FromPrice: num.Int(160), ToPrice: num.Int(150), Degree: ta.ElliottMinor},
		{FromIndex: 15, ToIndex: 18, FromPrice: num.Int(150), ToPrice: num.Int(180), Degree: ta.ElliottMinor},
	}
	pivots := generator.DecompositionPivots(swings)
	if len(pivots) < 2 {
		t.Fatalf("分解枢轴数量过少：%d", len(pivots))
	}
	for i := range pivots {
		if i > 0 && pivots[i].Index <= pivots[i-1].Index {
			t.Fatalf("分解枢轴索引未递增：%d <= %d", pivots[i].Index, pivots[i-1].Index)
		}
		if pivots[i].Price.IsNaN() || pivots[i].Price.Float64() <= 0 {
			t.Fatalf("分解枢轴 %d 价格非法", i)
		}
		if i > 0 && pivots[i].Price.Equal(pivots[i-1].Price) {
			t.Fatalf("分解枢轴 %d 与前一枢轴同价", i)
		}
	}
	for _, phase := range []ta.ElliottPhase{ta.ElliottWave1, ta.ElliottWave3, ta.ElliottWave5} {
		score := generator.ScoreImpulseStructure(swings, phase)
		if math.IsNaN(score) || math.IsInf(score, 0) || score < 0 || score > 1 {
			t.Fatalf("阶段 %d 冲量结构分 %g 越界", phase, score)
		}
		if again := generator.ScoreImpulseStructure(swings, phase); again != score {
			t.Fatalf("阶段 %d 冲量结构分不可复现", phase)
		}
	}
	extracted := ta.ExtractElliottPivots(swings)
	for cuts := 1; cuts < len(extracted); cuts++ {
		cutList := make([]int, cuts)
		for i := range cuts {
			cutList[i] = i + 1
		}
		impulse := generator.PartialImpulseDecompositionRemainsViable(extracted, cutList)
		corrective := generator.PartialCorrectiveDecompositionRemainsViable(ta.ElliottMinor, extracted, cutList)
		if impulse != generator.PartialImpulseDecompositionRemainsViable(extracted, cutList) ||
			corrective != generator.PartialCorrectiveDecompositionRemainsViable(ta.ElliottMinor, extracted, cutList) {
			t.Fatalf("部分分解判定不可复现：cuts=%d", cuts)
		}
	}
	emptyCuts := generator.PartialImpulseDecompositionRemainsViable(extracted, nil)
	if emptyCuts != generator.PartialImpulseDecompositionRemainsViable(extracted, nil) {
		t.Fatal("空切分判定不可复现")
	}
}

// 情景修剪按合成候选验证：结果为首批非冗余子集、有序且确定，空输入返回空。
func TestElliottScenarioPruneProperties(t *testing.T) {
	generator := ta.NewElliottScenarioGenerator(num.Int(0))
	if pruned := generator.Prune(nil); len(pruned) != 0 {
		t.Fatalf("空候选修剪应返回空，实际 %d 项", len(pruned))
	}
	makeCandidate := func(id string, phase ta.ElliottPhase, typ ta.ScenarioType, overall string, start int, swingCount int) ta.ElliottScenario {
		swings := make([]ta.ElliottSwing, swingCount)
		price := 100.0
		for i := range swings {
			next := price + 5
			if i%2 == 1 {
				next = price - 5
			}
			swings[i] = ta.ElliottSwing{FromIndex: i, ToIndex: i + 1,
				FromPrice: num.Double(price), ToPrice: num.Double(next), Degree: ta.ElliottMinor}
			price = next
		}
		confidence := scenarioFlatConfidence(t, overall)
		scenario, err := ta.NewElliottScenario(ta.ElliottScenarioConfig{
			ID: id, CurrentPhase: phase, Swings: swings, Confidence: confidence,
			Degree: ta.ElliottMinor, InvalidationPrice: num.Int(5), PrimaryTarget: num.Int(20),
			Type: typ, StartIndex: start,
		})
		if err != nil {
			t.Fatal(err)
		}
		return scenario
	}
	candidates := []ta.ElliottScenario{
		makeCandidate("high-zigzag", ta.ElliottWave3, ta.ScenarioImpulse, "0.95", 0, 5),
		makeCandidate("low-zigzag", ta.ElliottWave3, ta.ScenarioImpulse, "0.30", 0, 5),
		makeCandidate("dup-phase", ta.ElliottWave3, ta.ScenarioImpulse, "0.80", 0, 3),
		makeCandidate("flat", ta.ElliottCorrectiveA, ta.ScenarioCorrectiveFlat, "0.55", 1, 3),
		makeCandidate("triangle", ta.ElliottCorrectiveB, ta.ScenarioCorrectiveTriangle, "0.40", 2, 4),
	}
	selected := generator.Prune(candidates)
	if len(selected) == 0 || len(selected) > len(candidates) {
		t.Fatalf("修剪结果数量非法：%d", len(selected))
	}
	seen := map[string]bool{}
	for i, scenario := range selected {
		if seen[scenario.ID] {
			t.Fatalf("修剪结果包含重复情景 %s", scenario.ID)
		}
		seen[scenario.ID] = true
		if i > 0 && scenario.ConfidenceScore().Float64() > selected[i-1].ConfidenceScore().Float64() {
			t.Fatalf("修剪结果未按置信度降序：%d", i)
		}
	}
	again := generator.Prune(candidates)
	if len(again) != len(selected) || scenarioIDs(selected) != scenarioIDs(again) {
		t.Fatal("修剪结果不可复现")
	}
}

func TestElliottScenarioGeneratorBehavior(t *testing.T) {
	up, _ := ta.NewElliottSwing(0, 1, num.Int(10), num.Int(12), ta.ElliottMinor)
	generator := ta.NewElliottScenarioGenerator(num.Int(0))
	first := generator.Generate([]ta.ElliottSwing{up}, ta.ElliottMinor, nil)
	base, ok := first.Base()
	if !ok || base.ID != "zigzag-2" || generator.LastDiagnostics().CandidateScenarioCountBeforePrune < 1 {
		t.Fatalf("首轮生成结果不符：%+v", base)
	}
	copyGenerator := generator.Copy()
	second := copyGenerator.Generate([]ta.ElliottSwing{up}, ta.ElliottMinor, nil)
	secondBase, _ := second.Base()
	if secondBase.ID != "zigzag-2" || generator.Copy() == generator {
		t.Fatal("生成器副本应重置场景计数")
	}
	if empty := generator.Generate(nil, ta.ElliottMinor, nil); !empty.IsEmpty() || generator.LastDiagnostics() != ta.EmptyElliottAnalysisDiagnostics() {
		t.Fatal("空输入应清空诊断并返回空集合")
	}
	if zero := ta.NewElliottScenarioGeneratorWithOptions(num.Int(0), 0, 0).Generate([]ta.ElliottSwing{up}, ta.ElliottMinor, nil); !zero.IsEmpty() {
		t.Fatal("最大场景数为零时应返回空集合")
	}
	custom := ta.NewElliottScenarioGeneratorWithValidator(num.Int(0), ta.NewElliottFibonacciValidatorWithTolerance(num.Int(0), parse(t, "0.1")))
	if result := custom.Generate([]ta.ElliottSwing{up}, ta.ElliottMinor, nil); result.IsEmpty() {
		t.Fatal("自定义验证器应生成情景")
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
	mustPanic("空模型", func() { ta.NewElliottScenarioGeneratorWithModel(num.Int(0), 0, 5, nil, ta.AllPatterns()) })
	mustPanic("空验证器", func() { ta.NewElliottScenarioGeneratorWithValidator(num.Int(0), nil) })
	mustPanic("无效级别", func() { generator.Generate([]ta.ElliottSwing{up}, ta.ElliottDegree(99), nil) })
}

func TestElliottAnalysisResultBoundaries(t *testing.T) {
	swing, _ := ta.NewElliottSwing(0, 1, num.Int(10), num.Int(12), ta.ElliottMinor)
	defaults, err := ta.NewElliottAnalysisResult(ta.ElliottAnalysisResultConfig{Degree: ta.ElliottMinor, Index: 4})
	if err != nil {
		t.Fatal(err)
	}
	if !defaults.Scenarios.IsEmpty() || defaults.Scenarios.BarIndex() != 4 || !defaults.Channel.Upper.IsNaN() || !defaults.TrendBias.IsUnknown() || defaults.WaveCount != ta.ElliottConfirmedWaveCount(0) {
		t.Fatalf("默认分析结果不符：%+v", defaults)
	}
	provisional := ta.ElliottWaveCount{Confirmed: 2, Provisional: 1}
	channel := ta.ElliottChannel{Upper: num.Int(20), Lower: num.Int(10), Median: num.Int(15)}
	bias := ta.UnknownElliottTrendBias()
	diagnostics := ta.ElliottAnalysisDiagnostics{ImpulseDecompositionBranchCount: 1, ImpulseDecompositionPrunedBranchCount: 3, CorrectiveDecompositionBranchCount: 2}
	scenario, _ := ta.NewElliottScenario(ta.ElliottScenarioConfig{ID: "s", CurrentPhase: ta.ElliottWave5, Swings: []ta.ElliottSwing{swing}, Confidence: ta.ElliottConfidence{Overall: num.Int(1), FibonacciScore: num.Int(1), TimeProportionScore: num.Int(1), AlternationScore: num.Int(1), ChannelScore: num.Int(1), CompletenessScore: num.Int(1)}, Degree: ta.ElliottMinor, Type: ta.ScenarioImpulse})
	result, err := ta.NewElliottAnalysisResult(ta.ElliottAnalysisResultConfig{
		Degree: ta.ElliottMinor, Index: 4, RawSwings: []ta.ElliottSwing{swing}, ProcessedSwings: []ta.ElliottSwing{swing},
		Channel: &channel, TrendBias: &bias, WaveCount: &provisional, Diagnostics: &diagnostics,
		ConfidenceBreakdowns: map[string]ta.ElliottConfidenceBreakdown{"s": {Factors: []ta.ConfidenceFactorResult{{Name: "x"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	terminal, ok := result.ProvisionalTerminalSwing()
	if !ok || terminal.ToIndex != 1 || !result.UsesProvisionalTerminal(scenario) || result.WaveCount.IncludingProvisional() != 3 {
		t.Fatal("临时终端浪查询不符")
	}
	if breakdown, ok := result.BreakdownFor(scenario); !ok || len(breakdown.Factors) != 1 {
		t.Fatal("置信度分解查询不符")
	}
	if _, ok := result.BreakdownFor(ta.ElliottScenario{ID: "missing"}); ok {
		t.Fatal("不存在的分解不应命中")
	}
	if diagnostics.ImpulsePruningHitRate() != .75 || diagnostics.CorrectivePruningHitRate() != 0 || ta.EmptyElliottAnalysisDiagnostics().ImpulsePruningHitRate() != 0 {
		t.Fatal("诊断剪枝率不符")
	}
	for _, run := range []func() (ta.ElliottWaveCount, error){
		func() (ta.ElliottWaveCount, error) { return ta.NewElliottWaveCount(-1, 0) },
		func() (ta.ElliottWaveCount, error) { return ta.NewElliottWaveCount(0, 2) },
	} {
		if _, err := run(); err == nil {
			t.Fatal("无效浪数应返回错误")
		}
	}
	if _, err := ta.NewElliottAnalysisDiagnostics(-1, 0, 0, 0, 0, 0); err == nil {
		t.Fatal("负诊断计数应返回错误")
	}
	if _, err := ta.NewElliottAnalysisResult(ta.ElliottAnalysisResultConfig{Degree: ta.ElliottMinor, WaveCount: &provisional}); err == nil {
		t.Fatal("无处理摆动时不应允许临时浪")
	}
	if _, err := ta.NewElliottAnalysisResult(ta.ElliottAnalysisResultConfig{Degree: ta.ElliottDegree(99)}); err == nil {
		t.Fatal("无效分析级别应返回错误")
	}
}
