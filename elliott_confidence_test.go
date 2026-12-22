package ta_test

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func confidencePrototype(kind string) num.Num {
	if kind == "double" {
		return num.Double(0)
	}
	return num.Int(0)
}

func decodeConfidenceSwings(t *testing.T, encoded, kind string) []ta.ElliottSwing {
	t.Helper()
	if encoded == "-" || encoded == "" {
		return []ta.ElliottSwing{}
	}
	parseValue := func(text string) num.Num {
		if text == "NaN" {
			return num.NaN()
		}
		if kind == "double" {
			return num.Double(mustFloat(text))
		}
		return parse(t, text)
	}
	parts := strings.Split(encoded, "|")
	swings := make([]ta.ElliottSwing, len(parts))
	for i, part := range parts {
		fields := strings.Split(part, ":")
		if len(fields) != 5 {
			t.Fatalf("摆动字段数不符：%s", part)
		}
		swings[i] = ta.ElliottSwing{
			FromIndex: walkInt(t, fields[0]), ToIndex: walkInt(t, fields[1]),
			FromPrice: parseValue(fields[2]), ToPrice: parseValue(fields[3]), Degree: ta.ElliottDegree(walkInt(t, fields[4])),
		}
	}
	return swings
}

func confidenceChannel(t *testing.T, kind, code string) *ta.ElliottChannel {
	t.Helper()
	value := func(s string) num.Num {
		if kind == "double" {
			return num.Double(mustFloat(s))
		}
		return parse(t, s)
	}
	switch walkInt(t, code) {
	case -1:
		return nil
	case 0:
		return &ta.ElliottChannel{Upper: value("20"), Lower: value("10"), Median: value("15")}
	case 1:
		return &ta.ElliottChannel{Upper: value("13.5"), Lower: value("11.5"), Median: value("12.5")}
	case 2:
		return &ta.ElliottChannel{Upper: num.NaN(), Lower: value("10"), Median: value("15")}
	default:
		t.Fatalf("未知通道编号 %s", code)
		return nil
	}
}

func sameConfidenceNum(kind string, got, want num.Num) bool {
	if got.IsNaN() && want.IsNaN() {
		return true
	}
	if kind == "double" {
		return math.Float64bits(got.Float64()) == math.Float64bits(want.Float64())
	}
	return got.Equal(want)
}

func checkConfidenceNumber(t *testing.T, kind, label, encoded string, got num.Num) {
	t.Helper()
	var want num.Num
	if encoded == "NaN" {
		want = num.NaN()
	} else if kind == "double" {
		want = num.Double(mustFloat(encoded))
	} else {
		want = parse(t, encoded)
	}
	if !sameConfidenceNum(kind, got, want) {
		t.Fatalf("%s（%s）为 %s，预期 %s", label, kind, got, encoded)
	}
}

func checkConfidenceDiagnostics(t *testing.T, encoded string, got map[string]any) {
	t.Helper()
	if encoded == "" {
		if len(got) != 0 {
			t.Fatalf("诊断应为空，实际为 %v", got)
		}
		return
	}
	parts := strings.Split(encoded, "|")
	if len(parts) != len(got) {
		t.Fatalf("诊断数量为 %d，预期 %d：%v", len(got), len(parts), got)
	}
	for _, part := range parts {
		fields := strings.SplitN(part, "=", 2)
		actual, ok := got[fields[0]]
		if !ok {
			t.Fatalf("缺少诊断 %s，实际为 %v", fields[0], got)
		}
		want := fields[1]
		switch value := actual.(type) {
		case int:
			if strconv.Itoa(value) != want {
				t.Fatalf("诊断 %s 为 %d，预期 %s", fields[0], value, want)
			}
		case float64:
			if want == "NaN" {
				if !math.IsNaN(value) {
					t.Fatalf("诊断 %s 应为 NaN，实际为 %v", fields[0], value)
				}
			} else if other, err := strconv.ParseFloat(want, 64); err != nil || math.Float64bits(value) != math.Float64bits(other) {
				t.Fatalf("诊断 %s 为 %.17g，预期 %s", fields[0], value, want)
			}
		default:
			t.Fatalf("诊断 %s 类型无效：%T", fields[0], actual)
		}
	}
}

// 置信度评分、因素与模型按有界性、非空主因与确定性验证。
func confidenceTestSwings(t *testing.T) []ta.ElliottSwing {
	t.Helper()
	swing := func(from, to int, fromPrice, toPrice string) ta.ElliottSwing {
		return ta.ElliottSwing{FromIndex: from, ToIndex: to, FromPrice: parse(t, fromPrice), ToPrice: parse(t, toPrice), Degree: ta.ElliottMinor}
	}
	return []ta.ElliottSwing{
		swing(0, 1, "100", "120"), swing(1, 2, "120", "110"), swing(2, 4, "110", "140"),
		swing(4, 5, "140", "130"), swing(5, 6, "130", "160"), swing(6, 7, "160", "150"),
	}
}

func TestElliottConfidenceScorerProperties(t *testing.T) {
	for _, prototype := range []num.Num{num.Int(0), num.Double(0)} {
		scorer := ta.NewElliottConfidenceScorer(prototype)
		swings := confidenceTestSwings(t)
		channel := &ta.ElliottChannel{Upper: prototype.FromFloat(200), Lower: prototype.FromFloat(90), Median: prototype.FromFloat(140)}
		got := scorer.Score(swings, ta.ElliottWave3, channel)
		for name, value := range map[string]num.Num{
			"总体": got.Overall, "斐波那契": got.FibonacciScore, "时间比例": got.TimeProportionScore,
			"交替": got.AlternationScore, "通道": got.ChannelScore, "完整性": got.CompletenessScore,
		} {
			if math.IsNaN(value.Float64()) || value.Float64() < 0 || value.Float64() > 1+1e-9 {
				t.Fatalf("%s 得分 %s 超出 [0,1]", name, value.String())
			}
		}
		if got.PrimaryReason == "" {
			t.Fatal("置信度主因不应为空")
		}
		diag := scorer.AlternationDiagnostics(swings, ta.ElliottWave3)
		if diag.BarsWave2 < 0 || diag.BarsWave4 < 0 {
			t.Fatalf("交替根数为负：%d/%d", diag.BarsWave2, diag.BarsWave4)
		}
		for name, value := range map[string]float64{
			"持续比": diag.DurationRatio, "深度差": diag.DepthDifference, "时间差": diag.TimeDifference, "交替分": diag.Score,
		} {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				t.Fatalf("交替诊断的%s为非有限值", name)
			}
		}
		// 复现性。
		again := scorer.Score(swings, ta.ElliottWave3, channel)
		if !again.Overall.Equal(got.Overall) || again.PrimaryReason != got.PrimaryReason {
			t.Fatal("置信度评分不可复现")
		}
	}
}

func TestElliottConfidenceFactorProperties(t *testing.T) {
	for _, prototype := range []num.Num{num.Int(0), num.Double(0)} {
		scorer := ta.NewElliottConfidenceScorer(prototype)
		swings := confidenceTestSwings(t)
		channel := &ta.ElliottChannel{Upper: prototype.FromFloat(200), Lower: prototype.FromFloat(90), Median: prototype.FromFloat(140)}
		context := ta.NewElliottConfidenceContext(swings, ta.ElliottWave3, channel, ta.NewElliottFibonacciValidator(prototype), prototype)
		factors := []ta.ConfidenceFactor{
			ta.FibonacciRelationshipFactor{}, ta.NewTimeProportionFactor(scorer),
			ta.NewTimeAlternationFactor(scorer), ta.NewChannelAdherenceFactor(scorer), ta.NewStructureCompletenessFactor(scorer),
		}
		for index, factor := range factors {
			got := factor.Score(context)
			if got.Name == "" || got.Name != factor.Name() || got.Category != factor.Category() || got.Summary == "" {
				t.Fatalf("第 %d 个因素的元数据不完整：%+v", index, got)
			}
			if !got.Weight.IsZero() {
				t.Fatalf("第 %d 个因素的原始权重应为零，实际为 %s", index, got.Weight.String())
			}
			if math.IsNaN(got.Score.Float64()) || got.Score.Float64() < 0 || got.Score.Float64() > 1+1e-9 {
				t.Fatalf("第 %d 个因素的得分 %s 超出 [0,1]", index, got.Score.String())
			}
			again := factor.Score(context)
			if !again.Score.Equal(got.Score) || again.Summary != got.Summary {
				t.Fatalf("第 %d 个因素的评分不可复现", index)
			}
		}
	}
}

func TestElliottConfidenceProfileProperties(t *testing.T) {
	for _, prototype := range []num.Num{num.Int(0), num.Double(0)} {
		swings := confidenceTestSwings(t)
		channel := &ta.ElliottChannel{Upper: prototype.FromFloat(200), Lower: prototype.FromFloat(90), Median: prototype.FromFloat(140)}
		models := []ta.ConfidenceModel{
			ta.DefaultScenarioTypeConfidenceModel(prototype),
			ta.PatternAwareScenarioTypeConfidenceModel(prototype),
		}
		for modelIndex, model := range models {
			for _, scenarioType := range []ta.ScenarioType{ta.ScenarioImpulse, ta.ScenarioCorrectiveZigzag, ta.ScenarioCorrectiveFlat, ta.ScenarioCorrectiveTriangle, ta.ScenarioCorrectiveComplex, ta.ScenarioUnknown} {
				breakdown := model.Score(swings, ta.ElliottWave3, channel, scenarioType)
				value := breakdown.Confidence
				for name, score := range map[string]num.Num{
					"总体": value.Overall, "斐波那契": value.FibonacciScore, "时间比例": value.TimeProportionScore,
					"交替": value.AlternationScore, "通道": value.ChannelScore, "完整性": value.CompletenessScore,
				} {
					if math.IsNaN(score.Float64()) || score.Float64() < 0 || score.Float64() > 1+1e-9 {
						t.Fatalf("模型 %d 类型 %d 的%s得分 %s 超出 [0,1]", modelIndex, scenarioType, name, score.String())
					}
				}
				if value.PrimaryReason == "" {
					t.Fatal("模型置信度主因不应为空")
				}
				if len(breakdown.Factors) == 0 {
					t.Fatal("模型应返回因素明细")
				}
				weightSum := 0.0
				for _, factor := range breakdown.Factors {
					if factor.Name == "" || factor.Summary == "" {
						t.Fatalf("模型因素元数据不完整：%+v", factor)
					}
					if factor.Score.Float64() < 0 || factor.Score.Float64() > 1+1e-9 {
						t.Fatalf("模型因素 %s 得分 %s 超出 [0,1]", factor.Name, factor.Score.String())
					}
					if factor.Weight.Float64() < 0 || factor.Weight.Float64() > 1+1e-9 {
						t.Fatalf("模型因素 %s 权重 %s 超出 [0,1]", factor.Name, factor.Weight.String())
					}
					weightSum += factor.Weight.Float64()
				}
				if math.Abs(weightSum-1) > 1e-6 {
					t.Fatalf("模型 %d 类型 %d 的因素权重之和 %.17g 应为 1", modelIndex, scenarioType, weightSum)
				}
				again := model.Score(swings, ta.ElliottWave3, channel, scenarioType)
				if !again.Confidence.Overall.Equal(value.Overall) || len(again.Factors) != len(breakdown.Factors) {
					t.Fatal("模型置信度评分不可复现")
				}
			}
		}
	}
}

type fixedConfidenceFactor struct {
	name, summary string
	category      ta.ConfidenceFactorCategory
	score         num.Num
}

func (f fixedConfidenceFactor) Name() string                          { return f.name }
func (f fixedConfidenceFactor) Category() ta.ConfidenceFactorCategory { return f.category }
func (f fixedConfidenceFactor) Score(ta.ElliottConfidenceContext) ta.ConfidenceFactorResult {
	return ta.ConfidenceFactorResultOf(f.name, f.category, f.score, nil, f.summary)
}

func TestElliottConfidenceBoundariesAndValidation(t *testing.T) {
	zero := num.Int(0)
	one := num.Int(1)
	profile := ta.NewConfidenceProfile([]ta.WeightedConfidenceFactor{
		{Factor: fixedConfidenceFactor{name: "甲", category: ta.ConfidenceOther, score: num.Int(1)}, Weight: num.Int(1)},
		{Factor: fixedConfidenceFactor{name: "乙", category: ta.ConfidenceTime, score: zero, summary: "  "}, Weight: zero},
	})
	context := ta.NewElliottConfidenceContext(nil, ta.ElliottNone, nil, ta.NewElliottFibonacciValidator(one), one)
	breakdown := profile.Score(context)
	if breakdown.Confidence.Overall.Equal(zero) || breakdown.Confidence.PrimaryReason != "甲" || len(breakdown.Factors) != 2 || breakdown.Confidence.FibonacciScore.Equal(one) {
		t.Fatalf("自定义因素汇总不符：%+v", breakdown.Confidence)
	}
	if got := ta.NewConfidenceProfile(nil).Score(context); !got.Confidence.Overall.IsZero() || len(got.Factors) != 0 || got.Confidence.PrimaryReason != "No valid structure" {
		t.Fatal("空置信度配置应返回全零")
	}
	factor := fixedConfidenceFactor{name: "测试", category: ta.ConfidenceOther, score: num.Int(1)}
	if result := ta.ConfidenceFactorResultOf("测试", ta.ConfidenceOther, one, nil, "摘要"); !result.Weight.IsZero() || result.Name != "测试" {
		t.Fatal("零权重因素结果不符")
	}
	weighted := ta.ConfidenceFactorResultOf("测试", ta.ConfidenceOther, one, nil, "摘要").WithWeightFloat(2)
	if !weighted.Weight.IsDouble() || !weighted.Weight.Equal(num.Double(2)) {
		t.Fatal("浮点权重应为双精度数")
	}
	for _, weight := range []num.Num{num.Int(-1), num.NaN(), num.ExtendedDouble(math.Inf(1))} {
		if _, err := ta.NewConfidenceFactorResult("测试", ta.ConfidenceOther, one, weight, nil, ""); err == nil {
			t.Fatalf("无效权重 %s 应被拒绝", weight)
		}
		if _, err := ta.NewWeightedConfidenceFactor(factor, weight); err == nil {
			t.Fatalf("加权因素无效权重 %s 应被拒绝", weight)
		}
	}
	if _, err := ta.NewConfidenceFactorResult("", ta.ConfidenceOther, one, zero, nil, ""); err == nil {
		t.Fatal("空因素名称应被拒绝")
	}
	if _, err := ta.NewConfidenceFactorResult("测试", ta.ConfidenceFactorCategory(99), one, zero, nil, ""); err == nil {
		t.Fatal("无效因素类别应被拒绝")
	}
	if _, err := ta.NewWeightedConfidenceFactor(nil, zero); err == nil {
		t.Fatal("空加权因素应被拒绝")
	}
	if _, err := ta.NewScenarioTypeConfidenceModelBuilder(one).Build(); err == nil {
		t.Fatal("缺少默认配置应返回错误")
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
	mustPanic("负权重副本", func() { weighted.WithWeight(num.Int(-1)) })
	mustPanic("NaN 权重副本", func() { weighted.WithWeight(num.NaN()) })
	mustPanic("空时间评分器", func() { ta.NewTimeProportionFactor(nil) })
	mustPanic("空交替评分器", func() { ta.NewTimeAlternationFactor(nil) })
	mustPanic("空通道评分器", func() { ta.NewChannelAdherenceFactor(nil) })
	mustPanic("空完整性评分器", func() { ta.NewStructureCompletenessFactor(nil) })
	mustPanic("无效上下文阶段", func() {
		ta.NewElliottConfidenceContext(nil, ta.ElliottPhase(99), nil, ta.NewElliottFibonacciValidator(one), one)
	})
	mustPanic("空验证器", func() { ta.NewElliottConfidenceContext(nil, ta.ElliottNone, nil, nil, one) })
	mustPanic("无效覆盖类型", func() {
		ta.NewScenarioTypeConfidenceModelBuilder(one).OverrideProfile(ta.ScenarioType(99), ta.ConfidenceProfile{})
	})
}
