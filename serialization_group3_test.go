package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
)

func fixedBoolValues(s *ta.Series, mod, rem int) []bool {
	values := make([]bool, s.Len())
	for i := range values {
		values[i] = i%mod == rem
	}
	return values
}

// 第三组扩展指标的序列化按往返一致性验证；edge-decay
// 只可序列化不可重建，entry-edge 无法序列化。
func TestGroup3SerializationRoundTrip(t *testing.T) {
	for _, double := range []bool{false, true} {
		s := compatSeries(t, double, referenceRows(t))
		close, volume := s.Close(), s.Volume()
		active := ta.NewFixedBooleanIndicator(s, fixedBoolValues(s, 3, 0)...)
		predicted := ta.NewFixedBooleanIndicator(s, fixedBoolValues(s, 7, 0)...)
		reference := ta.NewFixedBooleanIndicator(s, fixedBoolValues(s, 5, 1)...)
		dtwDefault, err := ta.NewDynamicTimeWarpingDistanceIndicator(close, volume, 8, ta.DTWConfig{Radius: 2})
		if err != nil {
			t.Fatal(err)
		}
		dtwShape, err := ta.NewDynamicTimeWarpingDistanceIndicator(close, volume, 8, ta.ShapeComparison(3))
		if err != nil {
			t.Fatal(err)
		}
		dtwUnrestricted, err := ta.NewDynamicTimeWarpingDistanceIndicator(close, volume, 6,
			ta.DTWConfig{Radius: 0, Unrestricted: true, Squared: true, ByPathLength: true})
		if err != nil {
			t.Fatal(err)
		}
		regime, err := ta.NewRegimeSegmentedCorrelationIndicator(close, volume, active, 8)
		if err != nil {
			t.Fatal(err)
		}
		eventSync, err := ta.NewEventSynchronizationIndicator(predicted, reference, 16, 3, 1)
		if err != nil {
			t.Fatal(err)
		}
		numeric := map[string]ta.Indicator{
			"dtw-default": dtwDefault.Indicator, "dtw-shape": dtwShape.Indicator, "dtw-unrestricted": dtwUnrestricted.Indicator,
			"regime-corr": regime.Indicator, "event-sync": eventSync.Indicator,
		}
		for name, indicator := range numeric {
			serializationCheckRoundTrip(t, s, name, indicator, false)
		}

		edgeDecay := ta.NewEdgeDecaySlopeIndicator(close, 5)
		text, err := ta.IndicatorSerializationToJSON(edgeDecay.Indicator)
		if err != nil {
			t.Errorf("edge-decay 序列化失败：%v", err)
		} else if _, err := ta.IndicatorSerializationFromJSON(s, text); err == nil {
			t.Error("edge-decay 应无法重建")
		}

		entryEdge := ta.NewEntryEdgeIndicator(predicted, close, ta.Buy, 5, 20)
		if _, err := ta.IndicatorSerializationToJSON(entryEdge.Indicator); err == nil {
			t.Error("entry-edge 应无法序列化")
		}

		activeJSON, err := ta.BooleanIndicatorSerializationToJSON(active)
		if err != nil {
			t.Errorf("固定布尔指标序列化失败：%v", err)
			continue
		}
		rebuilt, err := ta.BooleanIndicatorSerializationFromJSON(s, activeJSON)
		if err != nil {
			t.Errorf("固定布尔指标重建失败：%v", err)
			continue
		}
		for i := range s.Len() {
			if active.Value(i) != rebuilt.Value(i) {
				t.Errorf("固定布尔指标第 %d 根重建值不一致", i)
				break
			}
		}
	}
}
