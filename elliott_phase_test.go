package ta_test

import (
	"testing"
	"time"

	"github.com/biuware/ta4go"
)

func oneBarIndicatorSeries(t *testing.T, kind string) *ta.Series {
	t.Helper()
	price := indicatorNumber(t, kind, "100")
	s, err := ta.NewSeries([]ta.Bar{{End: time.Unix(60, 0), Open: price, High: price, Low: price, Close: price, Volume: indicatorNumber(t, kind, "1")}})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func checkPhaseSequences(t *testing.T, kind, label, swingsEncoded, impulseEncoded, correctiveEncoded string, phase *ta.ElliottPhaseIndicator, invalidation *ta.ElliottInvalidationIndicator, index int, expectedPhase int, expectedImpulse, expectedCorrective, expectedInvalid bool, expectedPhaseUnstable, expectedInvalidUnstable int) {
	t.Helper()
	if int(phase.Value(index)) != expectedPhase || phase.IsImpulseConfirmed(index) != expectedImpulse ||
		phase.IsCorrectiveConfirmed(index) != expectedCorrective || invalidation.Value(index) != expectedInvalid ||
		phase.UnstableBars() != expectedPhaseUnstable || invalidation.UnstableBars() != expectedInvalidUnstable {
		t.Fatalf("%s 阶段评估不符", label)
	}
	checkElliottSwings(t, label+" 脉冲段", phase.ImpulseSwings(index), decodeConfidenceSwings(t, impulseEncoded, kind))
	checkElliottSwings(t, label+" 修正段", phase.CorrectiveSwings(index), decodeConfidenceSwings(t, correctiveEncoded, kind))
	if input := decodeConfidenceSwings(t, swingsEncoded, kind); len(input) == 0 && len(phase.ImpulseSwings(index)) != 0 {
		t.Fatalf("%s 空摆动不应产生脉冲段", label)
	}
}

func TestElliottPhaseSeriesProperties(t *testing.T) {
	for _, seriesName := range []string{"reference", "varied"} {
		count := map[string]int{"reference": 41, "varied": 128}[seriesName]
		for _, kind := range []string{"decimal", "double"} {
			s := indicatorReferenceSeries(t, seriesName, kind, count)
			configs := map[string]*ta.ElliottSwingIndicator{
				"window1": ta.NewElliottSwingIndicator(s, 1, ta.ElliottMinor),
				"window2": ta.NewElliottSwingIndicator(s, 2, ta.ElliottCycle),
				"plateau": ta.NewElliottSwingIndicatorWithAllowedEqual(s, 3, 2, 1, ta.ElliottMinute),
			}
			for configName, swing := range configs {
				phase := ta.NewElliottPhaseIndicator(swing)
				invalidation := ta.NewElliottInvalidationIndicator(phase)
				if phase.UnstableBars() < 0 || invalidation.UnstableBars() < 0 {
					t.Fatalf("%s/%s/%s 的预热为负", seriesName, kind, configName)
				}
				for index := range s.Len() {
					value := phase.Value(index)
					impulse := phase.IsImpulseConfirmed(index)
					corrective := phase.IsCorrectiveConfirmed(index)
					if impulse && corrective {
						t.Fatalf("%s/%s/%s 第 %d 根同时确认脉冲与修正", seriesName, kind, configName, index)
					}
					if impulse && !value.IsImpulse() {
						t.Fatalf("%s/%s/%s 第 %d 根确认脉冲但阶段 %v 不是脉冲", seriesName, kind, configName, index, value)
					}
					if corrective && !value.IsCorrective() {
						t.Fatalf("%s/%s/%s 第 %d 根确认修正但阶段 %v 不是修正", seriesName, kind, configName, index, value)
					}
					_ = invalidation.Value(index)
				}
				// 复现性。
				again := ta.NewElliottPhaseIndicator(ta.NewElliottSwingIndicator(s, 1, ta.ElliottMinor))
				if configName == "window1" {
					for index := range s.Len() {
						if again.Value(index) != phase.Value(index) ||
							again.IsImpulseConfirmed(index) != phase.IsImpulseConfirmed(index) ||
							again.IsCorrectiveConfirmed(index) != phase.IsCorrectiveConfirmed(index) {
							t.Fatalf("%s/%s 第 %d 根阶段结果不可复现", seriesName, kind, index)
						}
					}
				}
			}
		}
	}
}

func TestElliottPhaseSequenceProperties(t *testing.T) {
	for _, kind := range []string{"decimal", "double"} {
		s := oneBarIndicatorSeries(t, kind)
		swing := func(from, to int, fromPrice, toPrice string) ta.ElliottSwing {
			return ta.ElliottSwing{FromIndex: from, ToIndex: to,
				FromPrice: indicatorNumber(t, kind, fromPrice), ToPrice: indicatorNumber(t, kind, toPrice), Degree: ta.ElliottMinor}
		}
		impulse := []ta.ElliottSwing{swing(0, 1, "100", "120"), swing(1, 2, "120", "110"),
			swing(2, 4, "110", "140"), swing(4, 5, "140", "130"), swing(5, 6, "130", "160")}
		holding := ta.NewPrecomputedElliottSwingIndicator(s, 0, ta.ElliottMinor, [][]ta.ElliottSwing{impulse})
		phase := ta.NewElliottPhaseIndicator(holding)
		invalidation := ta.NewElliottInvalidationIndicator(phase)
		if phase.UnstableBars() != 0 || invalidation.UnstableBars() != 0 {
			t.Fatalf("%s 预计算摆动阶段预热应为 0", kind)
		}
		value := phase.Value(0)
		if value > ta.ElliottCorrectiveC && value != ta.ElliottNone {
			t.Fatalf("%s 的阶段取值 %v 无效", kind, value)
		}
		_ = phase.ImpulseSwings(0)
		_ = phase.CorrectiveSwings(0)
		_ = invalidation.Value(0)
		// 空摆动不产生脉冲或修正段。
		emptySwing := ta.NewPrecomputedElliottSwingIndicator(s, 2, ta.ElliottMinor, [][]ta.ElliottSwing{{}})
		emptyPhase := ta.NewElliottPhaseIndicator(emptySwing)
		if len(emptyPhase.ImpulseSwings(0)) != 0 || len(emptyPhase.CorrectiveSwings(0)) != 0 {
			t.Fatalf("%s 空摆动不应产生脉冲或修正段", kind)
		}
		// 复现性。
		again := ta.NewElliottPhaseIndicator(ta.NewPrecomputedElliottSwingIndicator(s, 0, ta.ElliottMinor, [][]ta.ElliottSwing{impulse}))
		if again.Value(0) != value || again.IsImpulseConfirmed(0) != phase.IsImpulseConfirmed(0) ||
			again.IsCorrectiveConfirmed(0) != phase.IsCorrectiveConfirmed(0) {
			t.Fatalf("%s 的阶段序列不可复现", kind)
		}
	}
}

func TestElliottPhaseValidatorProperties(t *testing.T) {
	for _, kind := range []string{"decimal", "double"} {
		s := oneBarIndicatorSeries(t, kind)
		swing := ta.NewPrecomputedElliottSwingIndicator(s, 2, ta.ElliottMinor, [][]ta.ElliottSwing{{}})
		validator := ta.NewElliottFibonacciValidatorWithTolerance(confidencePrototype(kind), indicatorNumber(t, kind, "0.05"))
		phase := ta.NewElliottPhaseIndicatorWithValidator(swing, validator)
		makeSwing := func(from, to int, fromPrice, toPrice string) ta.ElliottSwing {
			return ta.ElliottSwing{FromIndex: from, ToIndex: to,
				FromPrice: indicatorNumber(t, kind, fromPrice), ToPrice: indicatorNumber(t, kind, toPrice), Degree: ta.ElliottMinor}
		}
		first := makeSwing(0, 1, "100", "200")
		second := makeSwing(1, 2, "200", "150")
		third := makeSwing(2, 3, "150", "110")
		// 0.5 回撤位于二浪区间内，波浪二验证应为真；反向摆动标志下应按镜像判定。
		if !phase.IsWaveTwoValid(first, second, true) {
			t.Fatalf("%s 的 0.5 二浪回撤应有效", kind)
		}
		// 二浪回撤超出区间应无效。
		deep := makeSwing(1, 2, "200", "90")
		if phase.IsWaveTwoValid(first, deep, true) {
			t.Fatalf("%s 超过全回撤的二浪应无效", kind)
		}
		// 各验证方法都应为确定性布尔函数。
		for name, result := range map[string]bool{
			"waveThree": phase.IsWaveThreeValid(first, second, true),
			"waveFour":  phase.IsWaveFourValid(first, second, third, true),
			"waveFive":  phase.IsWaveFiveValid(first, second, third, true),
			"waveB":     phase.IsWaveBValid(first, second, true),
			"waveC":     phase.IsWaveCValid(first, second, true),
		} {
			again := map[string]bool{
				"waveThree": phase.IsWaveThreeValid(first, second, true),
				"waveFour":  phase.IsWaveFourValid(first, second, third, true),
				"waveFive":  phase.IsWaveFiveValid(first, second, third, true),
				"waveB":     phase.IsWaveBValid(first, second, true),
				"waveC":     phase.IsWaveCValid(first, second, true),
			}[name]
			if result != again {
				t.Fatalf("%s 的 %s 验证结果不稳定", kind, name)
			}
		}
	}
}

func TestElliottPhaseBehaviorAndValidation(t *testing.T) {
	s := oneBarIndicatorSeries(t, "decimal")
	swing := ta.NewPrecomputedElliottSwingIndicator(s, 2, ta.ElliottMinor, [][]ta.ElliottSwing{{}})
	phase := ta.NewElliottPhaseIndicator(swing)
	if phase.Value(0) != ta.ElliottNone || len(phase.ImpulseSwings(0)) != 0 || len(phase.CorrectiveSwings(0)) != 0 || phase.IsImpulseConfirmed(0) || phase.IsCorrectiveConfirmed(0) {
		t.Fatal("空摆动阶段行为不符")
	}
	if phase.EvaluateImpulse(nil) != ta.ElliottNone || phase.EvaluateCorrective(nil, true) != ta.ElliottNone {
		t.Fatal("空序列评估应返回 NONE")
	}
	if phase.Copy() == phase || phase.Copy().UnstableBars() != phase.UnstableBars() {
		t.Fatal("阶段指标副本异常")
	}
	invalidation := ta.NewElliottInvalidationIndicator(phase)
	if invalidation.PhaseIndicator() == phase || invalidation.Copy() == invalidation || invalidation.Value(0) {
		t.Fatal("无效指标副本或空输入行为异常")
	}
	if phase.Metadata(0).IsValid() == false || !phase.Metadata(0).IsEmpty() {
		t.Fatal("空摆动元数据应有效且为空")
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
	mustPanic("空阶段摆动来源", func() { ta.NewElliottPhaseIndicator(nil) })
	mustPanic("空阶段验证器", func() { ta.NewElliottPhaseIndicatorWithValidator(swing, nil) })
	mustPanic("空无效阶段来源", func() { ta.NewElliottInvalidationIndicator(nil) })
	var nilPhase *ta.ElliottPhaseIndicator
	if nilPhase.Copy() != nil {
		t.Fatal("空阶段指标副本应保持空")
	}
	var nilInvalidation *ta.ElliottInvalidationIndicator
	if nilInvalidation.Copy() != nil {
		t.Fatal("空无效指标副本应保持空")
	}
}
