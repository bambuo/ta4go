package ta_test

import (
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// empiricalSyntheticSeries 生成确定性的合成行情：平盘与周期波动两类，
// 仅作为测试的固定输入数据使用。
func empiricalSyntheticSeries(t *testing.T, kind, caseName string, count int) *ta.Series {
	t.Helper()
	if caseName == "varied" {
		return indicatorReferenceSeries(t, "varied", kind, count)
	}
	bars := make([]ta.Bar, count)
	for i := range count {
		var open, high, low, closeValue, volume float64
		switch caseName {
		case ".flat":
			base := 100 + .01*math.Sin(float64(i)*.7)
			open, closeValue = base, base+.002*math.Cos(float64(i))
			high, low = math.Max(open, closeValue)+.001, math.Min(open, closeValue)-.001
			volume = 1000 + 5*math.Sin(float64(i))
		case ".patterned":
			base := 100 + 6*math.Sin(float64(i)/4.5) + 2.5*math.Sin(float64(i)/1.8) + .05*float64(i)
			open = base + .4*math.Cos(float64(i)*1.3)
			closeValue = base + .4*math.Sin(float64(i)*1.3)
			high = math.Max(open, closeValue) + .8 + .3*math.Sin(float64(i)*.9)
			low = math.Min(open, closeValue) - .8 - .3*math.Cos(float64(i)*.9)
			volume = 1000 + 120*math.Sin(float64(i)*.5)
		default:
			t.Fatalf("未知合成行情 %s", caseName)
		}
		value := func(x float64) num.Num {
			text := strconv.FormatFloat(x, 'f', 8, 64)
			if kind == "double" {
				return num.Double(x)
			}
			return parse(t, text)
		}
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(i+1)*60, 0),
			Open: value(open), High: value(high), Low: value(low), Close: value(closeValue), Volume: value(volume)}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func empiricalFixedScenarioSource(t *testing.T, s *ta.Series, kind, mode string) ta.Values[ta.ElliottScenarioSet] {
	t.Helper()
	prototype := confidencePrototype(kind)
	return s.MapValues(0, func(index int, _ ta.Bar) ta.ElliottScenarioSet {
		phase := ta.ElliottNone
		switch mode {
		case "wave1":
			phase = ta.ElliottWave1
		case "wave2":
			phase = ta.ElliottWave2
		case "cycle":
			phase = ta.ElliottPhase(1 + index%5)
		}
		if phase == ta.ElliottNone {
			return ta.EmptyElliottScenarioSet(index)
		}
		direction := true
		scenario, err := ta.NewElliottScenario(ta.ElliottScenarioConfig{
			ID: "historical-" + strconv.Itoa(index), CurrentPhase: phase, Confidence: ta.ZeroElliottConfidence(prototype),
			Degree: ta.ElliottSubMinuette, Type: ta.ScenarioImpulse, StartIndex: index, BullishDirection: &direction,
		})
		if err != nil {
			t.Fatal(err)
		}
		return ta.NewElliottScenarioSet([]ta.ElliottScenario{scenario}, index)
	})
}

// 经验波浪预测按合成行情验证：预热行为、预测结构有界、概率归一与确定性。
func TestEmpiricalElliottWaveForecastProperties(t *testing.T) {
	cases := map[string][]string{
		".flat":      {"builtinDefault", "flatCycle"},
		".patterned": {"builtinDefault", "builtinSmall", "fixedCycle", "fixedNone", "fixedWave1", "fixedWave2"},
		"varied":     {"builtinDefault", "builtinSmall"},
	}
	sameNum := func(left, right num.Num) bool {
		if left.IsNaN() || right.IsNaN() {
			return left.IsNaN() && right.IsNaN()
		}
		return left.Equal(right)
	}
	build := func(t *testing.T, kind, caseName, config string, s *ta.Series) (*ta.EmpiricalElliottWaveForecastIndicator, ta.EmpiricalForecastSettings) {
		t.Helper()
		settings := ta.EmpiricalForecastSettings{Degree: ta.ElliottSubMinuette, TrainingLookbackBars: 80, NeighborCount: 16, MinimumSamples: 8, MaximumAnalogDistance: 100, MinimumScenarioConfidence: 0}
		builtin := true
		fixedMode := ""
		switch config {
		case "builtinDefault":
			settings = ta.DefaultEmpiricalForecastSettings()
		case "builtinSmall":
		case "fixedWave2":
			builtin, fixedMode = false, "wave2"
		case "fixedCycle":
			builtin, fixedMode = false, "cycle"
			settings.NeighborCount, settings.MinimumSamples = 20, 10
		case "fixedNone":
			builtin, fixedMode = false, "none"
		case "fixedWave1":
			builtin, fixedMode = false, "wave1"
		case "flatCycle":
			builtin, fixedMode = false, "cycle"
			settings.TrainingLookbackBars, settings.NeighborCount, settings.MinimumSamples = 80, 80, 8
		default:
			t.Fatalf("未知经验预测配置 %s", config)
		}
		var indicator *ta.EmpiricalElliottWaveForecastIndicator
		var err error
		if builtin {
			indicator, err = ta.NewEmpiricalElliottWaveForecastIndicatorWithSettings(s, settings)
		} else {
			indicator, err = ta.NewEmpiricalElliottWaveForecastIndicatorFromScenarios(s, empiricalFixedScenarioSource(t, s, kind, fixedMode), settings)
		}
		if err != nil {
			t.Fatal(err)
		}
		return indicator, settings
	}
	for _, kind := range []string{"decimal", "double"} {
		for caseName, configs := range cases {
			for _, config := range configs {
				label := kind + "/" + caseName + "/" + config
				s := empiricalSyntheticSeries(t, kind, caseName, 128)
				indicator, settings := build(t, kind, caseName, config, s)
				unstable := indicator.UnstableBars()
				if unstable < 0 {
					t.Fatalf("%s 预热期为负：%d", label, unstable)
				}
				again, _ := build(t, kind, caseName, config, s)
				for index := range s.Len() {
					got := indicator.Value(index)
					if index < unstable && got.IsStable() {
						t.Fatalf("%s 第 %d 根处于预热期却判为稳定", label, index)
					}
					summary := got.WaveNumberForecast
					if got.IsStable() {
						if !summary.Stable || summary.DecisionIndex != index || summary.Horizon <= 0 {
							t.Fatalf("%s 第 %d 根预测元数据不符：%+v", label, index, summary)
						}
						if summary.SampleCount < settings.MinimumSamples || summary.SampleCount > settings.NeighborCount {
							t.Fatalf("%s 第 %d 根样本数 %d 超出 [%d,%d]", label, index,
								summary.SampleCount, settings.MinimumSamples, settings.NeighborCount)
						}
						for name, value := range map[string]float64{
							"均值": summary.Mean.Float64(), "中位数": summary.Median.Float64(), "标准差": summary.StandardDeviation.Float64(),
							"分位05": summary.Quantile(.05).Float64(), "分位95": summary.Quantile(.95).Float64(),
						} {
							if math.IsNaN(value) || math.IsInf(value, 0) {
								t.Fatalf("%s 第 %d 根的%s %.17g 应有限", label, index, name, value)
							}
						}
						previous := math.Inf(-1)
						for _, probability := range []float64{.05, .25, .5, .75, .95} {
							current := summary.Quantile(probability).Float64()
							if current < previous {
								t.Fatalf("%s 第 %d 根分位数不单调：%g < %g", label, index, current, previous)
							}
							previous = current
						}
						sum := 0.0
						for _, phase := range []ta.ElliottPhase{ta.ElliottWave1, ta.ElliottWave2, ta.ElliottWave3, ta.ElliottWave4, ta.ElliottWave5} {
							p := got.ProbabilityFor(phase).Float64()
							if p < 0 || p > 1 || math.IsNaN(p) {
								t.Fatalf("%s 第 %d 根阶段 %d 概率 %g 越界", label, index, phase, p)
							}
							sum += p
						}
						if sum > 1+1e-9 {
							t.Fatalf("%s 第 %d 根阶段概率和 %g 超过 1", label, index, sum)
						}
						if got.MostLikelyPhase < ta.ElliottWave1 || got.MostLikelyPhase > ta.ElliottWave5 {
							t.Fatalf("%s 第 %d 根最可能阶段 %d 非推动阶段", label, index, got.MostLikelyPhase)
						}
						if !sameNum(got.Probability, got.ProbabilityFor(got.MostLikelyPhase)) {
							t.Fatalf("%s 第 %d 根概率与最可能阶段概率不一致", label, index)
						}
					} else if got.MostLikelyPhase != ta.ElliottNone || !got.Probability.IsNaN() {
						t.Fatalf("%s 第 %d 根不稳定预测应返回空阶段与 NaN 概率", label, index)
					}
					repeated := again.Value(index)
					if repeated.IsStable() != got.IsStable() || repeated.MostLikelyPhase != got.MostLikelyPhase ||
						!sameNum(repeated.Probability, got.Probability) ||
						!sameNum(repeated.WaveNumberForecast.Mean, summary.Mean) ||
						!sameNum(repeated.WaveNumberForecast.Median, summary.Median) ||
						!sameNum(repeated.WaveNumberForecast.StandardDeviation, summary.StandardDeviation) {
						t.Fatalf("%s 第 %d 根预测不可复现", label, index)
					}
				}
			}
		}
	}
}

func TestEmpiricalForecastSettingsAndValidation(t *testing.T) {
	defaults := ta.DefaultEmpiricalForecastSettings()
	if defaults.Degree != ta.ElliottSubMinuette || defaults.TrainingLookbackBars != 2880 || defaults.NeighborCount != 48 || defaults.MinimumSamples != 12 || defaults.MaximumAnalogDistance != 5 || defaults.MinimumScenarioConfidence != .2 {
		t.Fatalf("默认经验设置不符：%+v", defaults)
	}
	invalid := []ta.EmpiricalForecastSettings{
		{Degree: ta.ElliottDegree(99), TrainingLookbackBars: 10, NeighborCount: 5, MinimumSamples: 2, MaximumAnalogDistance: 1, MinimumScenarioConfidence: .2},
		{Degree: ta.ElliottSubMinuette, TrainingLookbackBars: 0, NeighborCount: 5, MinimumSamples: 2, MaximumAnalogDistance: 1, MinimumScenarioConfidence: .2},
		{Degree: ta.ElliottSubMinuette, TrainingLookbackBars: 10, NeighborCount: 0, MinimumSamples: 2, MaximumAnalogDistance: 1, MinimumScenarioConfidence: .2},
		{Degree: ta.ElliottSubMinuette, TrainingLookbackBars: 10, NeighborCount: 5, MinimumSamples: 0, MaximumAnalogDistance: 1, MinimumScenarioConfidence: .2},
		{Degree: ta.ElliottSubMinuette, TrainingLookbackBars: 10, NeighborCount: 5, MinimumSamples: 6, MaximumAnalogDistance: 1, MinimumScenarioConfidence: .2},
		{Degree: ta.ElliottSubMinuette, TrainingLookbackBars: 3, NeighborCount: 5, MinimumSamples: 4, MaximumAnalogDistance: 1, MinimumScenarioConfidence: .2},
		{Degree: ta.ElliottSubMinuette, TrainingLookbackBars: 10, NeighborCount: 5, MinimumSamples: 2, MaximumAnalogDistance: math.NaN(), MinimumScenarioConfidence: .2},
		{Degree: ta.ElliottSubMinuette, TrainingLookbackBars: 10, NeighborCount: 5, MinimumSamples: 2, MaximumAnalogDistance: math.Inf(1), MinimumScenarioConfidence: .2},
		{Degree: ta.ElliottSubMinuette, TrainingLookbackBars: 10, NeighborCount: 5, MinimumSamples: 2, MaximumAnalogDistance: 0, MinimumScenarioConfidence: .2},
		{Degree: ta.ElliottSubMinuette, TrainingLookbackBars: 10, NeighborCount: 5, MinimumSamples: 2, MaximumAnalogDistance: 1, MinimumScenarioConfidence: -.1},
		{Degree: ta.ElliottSubMinuette, TrainingLookbackBars: 10, NeighborCount: 5, MinimumSamples: 2, MaximumAnalogDistance: 1, MinimumScenarioConfidence: 1.1},
		{Degree: ta.ElliottSubMinuette, TrainingLookbackBars: 10, NeighborCount: 5, MinimumSamples: 2, MaximumAnalogDistance: 1, MinimumScenarioConfidence: math.NaN()},
	}
	s := indicatorReferenceSeries(t, "reference", "decimal", 41)
	for i, settings := range invalid {
		if _, err := ta.NewEmpiricalElliottWaveForecastIndicatorWithSettings(s, settings); err == nil {
			t.Fatalf("无效经验设置 %d 应返回错误", i)
		}
	}
	if _, err := ta.NewEmpiricalElliottWaveForecastIndicatorWithSettings(nil, defaults); err == nil {
		t.Fatal("空行情应返回错误")
	}
	other := indicatorReferenceSeries(t, "varied", "decimal", 128)
	scenarios := other.MapValues(0, func(index int, _ ta.Bar) ta.ElliottScenarioSet { return ta.EmptyElliottScenarioSet(index) })
	if _, err := ta.NewEmpiricalElliottWaveForecastIndicatorFromScenarios(s, scenarios, defaults); err == nil {
		t.Fatal("跨行情情景来源应返回错误")
	}
	phases := other.MapValues(0, func(int, ta.Bar) ta.ElliottPhase { return ta.ElliottNone })
	sameSeriesScenarios := s.MapValues(0, func(index int, _ ta.Bar) ta.ElliottScenarioSet { return ta.EmptyElliottScenarioSet(index) })
	if _, err := ta.NewEmpiricalElliottWaveForecastIndicatorFromSources(s, sameSeriesScenarios, phases, defaults); err == nil {
		t.Fatal("跨行情阶段来源应返回错误")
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
	mustPanic("默认构造空行情", func() { ta.NewEmpiricalElliottWaveForecastIndicator(nil) })

	summary := ta.ForecastOfSamples(9, 1, []num.Num{num.Int(1), num.Int(2), num.Int(2), num.Int(2)})
	probabilities := map[ta.ElliottPhase]num.Num{ta.ElliottWave1: parse(t, "0.25"), ta.ElliottWave2: parse(t, "0.75")}
	if _, err := ta.NewElliottWaveForecast(summary, probabilities, ta.ElliottWave1, probabilities[ta.ElliottWave1]); err == nil {
		t.Fatal("非最大概率阶段应被拒绝")
	}
	if _, err := ta.NewElliottWaveForecast(summary, probabilities, ta.ElliottWave2, parse(t, "0.8")); err == nil {
		t.Fatal("概率与最大概率不一致应被拒绝")
	}
	excessive := map[ta.ElliottPhase]num.Num{ta.ElliottWave1: parse(t, "0.75"), ta.ElliottWave2: parse(t, "0.75")}
	if _, err := ta.NewElliottWaveForecast(summary, excessive, ta.ElliottWave1, excessive[ta.ElliottWave1]); err == nil {
		t.Fatal("概率和超过一应被拒绝")
	}
	mismatched := ta.ForecastOfSamples(9, 1, []num.Num{num.Int(1)})
	if _, err := ta.NewElliottWaveForecast(mismatched, probabilities, ta.ElliottWave2, probabilities[ta.ElliottWave2]); err == nil {
		t.Fatal("均值不匹配应被拒绝")
	}
	valid, err := ta.NewElliottWaveForecast(summary, probabilities, ta.ElliottWave2, probabilities[ta.ElliottWave2])
	if err != nil || valid.MostLikelyPhase != ta.ElliottWave2 || !valid.Probability.Equal(probabilities[ta.ElliottWave2]) {
		t.Fatalf("有效波数预测被拒绝：%v", err)
	}
	if !valid.ProbabilityFor(ta.ElliottWave3).IsZero() {
		t.Fatal("稳定预测中缺失阶段概率应返回零")
	}
	if _, err := ta.NewElliottWaveForecast(summary, map[ta.ElliottPhase]num.Num{ta.ElliottWave2: num.Double(.75), ta.ElliottWave1: parse(t, ".25")}, ta.ElliottWave2, num.Double(.75)); err == nil {
		t.Fatal("混合数值类型应被拒绝")
	}
	if _, err := ta.NewElliottWaveForecast(summary, probabilities, ta.ElliottCorrectiveA, num.Int(1)); err == nil {
		t.Fatal("非推动阶段作为最可能阶段应被拒绝")
	}
	unstable := ta.Forecast{DecisionIndex: 9, Horizon: 1, Stable: false, Mean: num.NaN(), Median: num.NaN(), StandardDeviation: num.NaN()}
	if _, err := ta.NewElliottWaveForecast(unstable, probabilities, ta.ElliottNone, num.NaN()); err == nil {
		t.Fatal("不稳定预测带概率应被拒绝")
	}
	unstableValid, err := ta.NewElliottWaveForecast(unstable, nil, ta.ElliottNone, num.NaN())
	if err != nil || unstableValid.IsStable() || !unstableValid.ProbabilityFor(ta.ElliottWave1).IsNaN() {
		t.Fatal("有效不稳定波数预测构造失败")
	}
	mustPanic("无效阶段概率查询", func() { valid.ProbabilityFor(ta.ElliottPhase(99)) })
}
