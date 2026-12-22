package ta_test

import (
	"math"
	"reflect"
	"testing"

	"github.com/biuware/ta4go"
)

// Elliott 系指标的序列化按往返一致性验证：重建指标与原指标逐根等价。
func TestElliottSerializationRoundTrip(t *testing.T) {
	_, sourceRows := reference(t, "varied", 128)
	for _, double := range []bool{false, true} {
		mode := "decimal"
		if double {
			mode = "double"
		}
		s := compatSeries(t, double, sourceRows)
		swing := ta.NewElliottSwingIndicator(s, 1, ta.ElliottMinor)
		phase := ta.NewElliottPhaseIndicator(swing)
		scenario := ta.NewElliottScenarioIndicator(swing)

		forecastCases := map[string]any{
			"swing": swing, "wave-count": ta.NewElliottWaveCountIndicator(swing),
			"channel": ta.NewElliottChannelIndicator(swing), "ratio": ta.NewElliottRatioIndicator(swing),
			"phase": phase, "invalidation": ta.NewElliottInvalidationIndicator(phase),
			"scenario": scenario, "bias": ta.NewElliottTrendBiasIndicator(scenario),
		}
		for name, source := range forecastCases {
			text, err := ta.ForecastIndicatorSerializationToJSON(source)
			if err != nil {
				t.Errorf("%s-%s 序列化失败：%v", mode, name, err)
				continue
			}
			rebuilt, err := ta.ForecastIndicatorSerializationFromJSON(s, text)
			if err != nil {
				t.Errorf("%s-%s 重建失败：%v", mode, name, err)
				continue
			}
			elliottAssertSame(t, mode, name, source, rebuilt, s.Len())
		}
		for name, source := range map[string]ta.Indicator{
			"projection":         ta.NewElliottProjectionIndicator(scenario).Indicator(),
			"invalidation-level": ta.NewElliottInvalidationLevelIndicator(scenario).Indicator(),
		} {
			serializationCheckRoundTrip(t, s, mode+"-"+name, source, false)
		}
	}
}

func elliottAssertSame(t *testing.T, mode, name string, source, rebuilt any, length int) {
	t.Helper()
	sameFloat := func(a, b float64) bool { return a == b || math.IsNaN(a) && math.IsNaN(b) }
	for i := range length {
		switch left := source.(type) {
		case *ta.ElliottSwingIndicator:
			if !reflect.DeepEqual(left.Value(i), rebuilt.(*ta.ElliottSwingIndicator).Value(i)) {
				t.Errorf("%s-swing 第 %d 根不一致", mode, i)
				return
			}
		case *ta.ElliottWaveCountIndicator:
			if left.Value(i) != rebuilt.(*ta.ElliottWaveCountIndicator).Value(i) {
				t.Errorf("%s-wave-count 第 %d 根不一致", mode, i)
				return
			}
		case *ta.ElliottChannelIndicator:
			if !reflect.DeepEqual(left.Value(i), rebuilt.(*ta.ElliottChannelIndicator).Value(i)) {
				t.Errorf("%s-channel 第 %d 根不一致", mode, i)
				return
			}
		case *ta.ElliottRatioIndicator:
			if !reflect.DeepEqual(left.Value(i), rebuilt.(*ta.ElliottRatioIndicator).Value(i)) {
				t.Errorf("%s-ratio 第 %d 根不一致", mode, i)
				return
			}
		case *ta.ElliottPhaseIndicator:
			if !reflect.DeepEqual(left.Value(i), rebuilt.(*ta.ElliottPhaseIndicator).Value(i)) {
				t.Errorf("%s-phase 第 %d 根不一致", mode, i)
				return
			}
		case *ta.ElliottInvalidationIndicator:
			if left.Value(i) != rebuilt.(*ta.ElliottInvalidationIndicator).Value(i) {
				t.Errorf("%s-invalidation 第 %d 根不一致", mode, i)
				return
			}
		case *ta.ElliottScenarioIndicator:
			if !reflect.DeepEqual(left.Value(i), rebuilt.(*ta.ElliottScenarioIndicator).Value(i)) {
				t.Errorf("%s-scenario 第 %d 根不一致", mode, i)
				return
			}
		case *ta.ElliottTrendBiasIndicator:
			got, want := left.Value(i), rebuilt.(*ta.ElliottTrendBiasIndicator).Value(i)
			if got.Direction != want.Direction || !sameFloat(got.Score, want.Score) ||
				!sameFloat(got.BullishWeight, want.BullishWeight) || !sameFloat(got.BearishWeight, want.BearishWeight) ||
				got.BullishCount != want.BullishCount || got.BearishCount != want.BearishCount ||
				got.UnknownCount != want.UnknownCount || got.Consensus != want.Consensus {
				t.Errorf("%s-bias 第 %d 根不一致", mode, i)
				return
			}
		}
	}
}
