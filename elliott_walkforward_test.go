package ta_test

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func walkForwardOutcomeSeries(t *testing.T, kind string, nanHigh, nanClose bool) *ta.Series {
	t.Helper()
	closeValues := []string{"100", "102", "98", "106", "95", "110", "104", "104", "107", "103"}
	highValues := []string{"101", "103", "99", "107", "96", "112", "105", "105", "108", "104"}
	lowValues := []string{"99", "101", "97", "105", "94", "109", "103", "103", "106", "102"}
	bars := make([]ta.Bar, len(closeValues))
	for i := range bars {
		closeText, highText := closeValues[i], highValues[i]
		if nanClose && i == 1 {
			closeText = "NaN"
		}
		if nanHigh && i == 1 {
			highText = "NaN"
		}
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(i+1)*60, 0), Open: indicatorNumber(t, kind, closeText), High: indicatorNumber(t, kind, highText), Low: indicatorNumber(t, kind, lowValues[i]), Close: indicatorNumber(t, kind, closeText), Volume: indicatorNumber(t, kind, "1")}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// 结局标注器按有界收益、可复现与错误校验验证。
func TestElliottWaveOutcomeLabelerProperties(t *testing.T) {
	labeler := ta.ElliottWaveOutcomeLabeler{}
	for _, kind := range []string{"decimal", "double"} {
		for _, directionValue := range []*bool{nil, boolPtr(true), boolPtr(false)} {
			s := walkForwardOutcomeSeries(t, kind, false, false)
			confidence := ta.ZeroElliottConfidence(confidencePrototype(kind))
			scenario, err := ta.NewElliottScenario(ta.ElliottScenarioConfig{
				ID: "wf", CurrentPhase: ta.ElliottWave1, Confidence: confidence, Degree: ta.ElliottMinor,
				InvalidationPrice: indicatorNumber(t, kind, "95"), PrimaryTarget: indicatorNumber(t, kind, "110"),
				Type: ta.ScenarioImpulse, BullishDirection: directionValue,
			})
			if err != nil {
				t.Fatal(err)
			}
			assessment, _ := ta.NewElliottBaseScenarioAssessment(scenario, 0, 0, 0, nil)
			proto := confidencePrototype(kind)
			prediction := ta.RankedPrediction[ta.ElliottBaseScenarioAssessment]{
				ID: "wf", Rank: 1, Probability: proto.FromFloat(.5), Confidence: proto.FromFloat(.5), Payload: assessment,
			}
			for _, decision := range []int{0, 3, 7} {
				got, err := labeler.Label(s, decision, 2, prediction)
				if err != nil {
					t.Fatalf("%s 决策 %d 标注失败：%v", kind, decision, err)
				}
				if math.IsInf(got.RealizedReturn.Float64(), 0) {
					t.Fatalf("%s 决策 %d 的实现收益为无穷大", kind, decision)
				}
				again, err := labeler.Label(s, decision, 2, prediction)
				if err != nil || got.EventOutcome != again.EventOutcome || got.PhaseProgression != again.PhaseProgression ||
					got.ReachedPrimaryTarget != again.ReachedPrimaryTarget || got.BreachedInvalidation != again.BreachedInvalidation ||
					!sameSwingNum(got.RealizedReturn, again.RealizedReturn) {
					t.Fatalf("%s 决策 %d 的结局标注不可复现", kind, decision)
				}
			}
		}
	}
	s := walkForwardOutcomeSeries(t, "decimal", false, false)
	prediction := ta.RankedPrediction[ta.ElliottBaseScenarioAssessment]{ID: "wf", Rank: 1, Probability: num.Int(0), Confidence: num.Int(0)}
	for name, run := range map[string]func() error{
		"零持有期": func() error { _, err := labeler.Label(s, 0, 0, prediction); return err },
		"负决策":  func() error { _, err := labeler.Label(s, -1, 1, prediction); return err },
		"越界决策": func() error { _, err := labeler.Label(s, 10, 1, prediction); return err },
		"空行情":  func() error { _, err := labeler.Label(nil, 0, 1, prediction); return err },
	} {
		if run() == nil {
			t.Fatalf("%s 应返回错误", name)
		}
	}
}

func boolPtr(value bool) *bool { return &value }

// 预测提供器按排名顺序、概率范围、编号唯一与确定性验证。
func TestElliottWavePredictionProviderProperties(t *testing.T) {
	provider := ta.ElliottWavePredictionProvider{}
	for _, kind := range []string{"decimal", "double"} {
		series := indicatorReferenceSeries(t, "varied", kind, 128)
		runner := ta.NewElliottWaveAnalysisRunnerBuilder().Degree(ta.ElliottMinor).HigherDegrees(0).LowerDegrees(0).MaxScenarios(5).Build()
		context, err := ta.ElliottWaveWalkForwardContextOf(runner, 3)
		if err != nil {
			t.Fatal(err)
		}
		for _, decision := range []int{60, 100} {
			predictions, err := provider.Predict(series, decision, context)
			if err != nil {
				t.Fatalf("%s 决策 %d 预测失败：%v", kind, decision, err)
			}
			if len(predictions) == 0 {
				t.Fatalf("%s 决策 %d 应给出至少一个预测", kind, decision)
			}
			seen := map[string]bool{}
			for i, prediction := range predictions {
				if prediction.ID == "" || seen[prediction.ID] {
					t.Fatalf("%s 决策 %d 的预测编号缺失或重复", kind, decision)
				}
				seen[prediction.ID] = true
				if prediction.Rank != i+1 {
					t.Fatalf("%s 决策 %d 第 %d 个预测的排名为 %d", kind, decision, i, prediction.Rank)
				}
				if probability := prediction.Probability.Float64(); math.IsNaN(probability) || probability < 0 || probability > 1+1e-9 {
					t.Fatalf("%s 决策 %d 的概率 %.17g 超出 [0,1]", kind, decision, probability)
				}
				if confidence := prediction.Confidence.Float64(); confidence < 0 || confidence > 1+1e-9 {
					t.Fatalf("%s 决策 %d 的置信度 %.17g 超出 [0,1]", kind, decision, confidence)
				}
			}
			again, err := provider.Predict(series, decision, context)
			if err != nil || len(again) != len(predictions) {
				t.Fatalf("%s 决策 %d 的预测不可复现", kind, decision)
			}
			for i := range predictions {
				if again[i].ID != predictions[i].ID || !again[i].Probability.Equal(predictions[i].Probability) {
					t.Fatalf("%s 决策 %d 第 %d 个预测不可复现", kind, decision, i)
				}
			}
		}
	}
}

func TestElliottWalkForwardProfilesAndContextValidation(t *testing.T) {
	config := ta.ElliottWalkForwardBaselineConfig()
	if config.MinTrainBars <= 0 || config.TestBars <= 0 || config.StepBars <= 0 ||
		config.PurgeBars < 0 || config.EmbargoBars < 0 || config.HoldoutBars < 0 ||
		config.PrimaryHorizon <= 0 || config.OptimizationTopK <= 0 || config.ConfigHash() == "" ||
		len(config.ReportingHorizons) != 2 || len(config.ReportingTopKs) != 2 {
		t.Fatalf("基线配置字段无效：%+v", config)
	}
	for _, degree := range []ta.ElliottDegree{ta.ElliottMinor, ta.ElliottIntermediate, ta.ElliottPrimary} {
		context, err := ta.NewElliottWalkForwardBaselineContext(degree)
		if err != nil {
			t.Fatal(err)
		}
		metadata := context.Metadata()
		if context.MaxPredictions() <= 0 || metadata["profile"] == "" || metadata["degree"] == "" {
			t.Fatalf("基线上下文元数据无效：%+v", metadata)
		}
	}
	series := indicatorReferenceSeries(t, "reference", "decimal", 41)
	if _, err := ta.NewElliottWalkForwardBaselineContext(ta.ElliottDegree(99)); err == nil {
		t.Fatal("无效基线级别应返回错误")
	}
	runner := ta.NewElliottWaveAnalysisRunnerBuilder().Degree(ta.ElliottMinor).HigherDegrees(0).LowerDegrees(0).Build()
	if _, err := ta.NewElliottWaveWalkForwardContext(nil, nil, 1, nil); err == nil {
		t.Fatal("空运行器上下文应返回错误")
	}
	if _, err := ta.ElliottWaveWalkForwardContextOf(runner, 0); err == nil {
		t.Fatal("零预测数上下文应返回错误")
	}
	metadata := map[string]string{"k": "v"}
	context, err := ta.NewElliottWaveWalkForwardContext(runner, nil, 2, metadata)
	if err != nil {
		t.Fatal(err)
	}
	metadata["k"] = "changed"
	gotMeta := context.Metadata()
	if gotMeta["k"] != "v" {
		t.Fatal("上下文未隔离元数据输入")
	}
	gotMeta["k"] = "mutated"
	if context.Metadata()["k"] != "v" {
		t.Fatal("上下文元数据访问器未返回副本")
	}
	selected, err := context.SelectSeries(series, 9)
	if err != nil || selected.Len() != 10 {
		t.Fatal("默认前缀选择器应返回包含决策根的十根行情")
	}
	if _, err := context.SelectSeries(series, -1); err == nil {
		t.Fatal("负决策索引应返回错误")
	}
	if _, err := context.SelectSeries(series, 41); err == nil {
		t.Fatal("越界决策索引应返回错误")
	}
	if context.Runner() == context.Runner() {
		t.Fatal("上下文运行器访问器应返回副本")
	}
	baseline, _ := ta.DefaultElliottWalkForwardBaselineContext()
	result, err := baseline.Runner().Analyze(series)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Analyses) != 5 {
		t.Fatalf("基线运行器应分析五个级别，实际为 %d", len(result.Analyses))
	}
	if _, ok := result.AnalysisFor(ta.ElliottMinute); !ok {
		t.Fatal("基线结果缺少 MINUTE 级别")
	}
	emptySelector := func(*ta.Series, int) (*ta.Series, error) { return nil, nil }
	emptyContext, _ := ta.NewElliottWaveWalkForwardContext(runner, emptySelector, 2, nil)
	provider := ta.ElliottWavePredictionProvider{}
	if predictions, err := provider.Predict(series, 10, emptyContext); err != nil || len(predictions) != 0 {
		t.Fatal("空选择结果应返回空预测")
	}
	errorSelector := func(*ta.Series, int) (*ta.Series, error) { return nil, errors.New("选择失败") }
	errorContext, _ := ta.NewElliottWaveWalkForwardContext(runner, errorSelector, 2, nil)
	if _, err := provider.Predict(series, 10, errorContext); err == nil {
		t.Fatal("选择器错误应向外传递")
	}
}
