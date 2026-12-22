package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
)

// 威科夫相位指标的序列化按往返一致性验证：重建后的预热、相位、
// 相位转换索引与交易区间逐根一致。
func TestWyckoffSerializationRoundTrip(t *testing.T) {
	for _, double := range []bool{false, true} {
		s := compatSeries(t, double, referenceRows(t))
		def := ta.NewWyckoffPhaseIndicator(s)
		custom := ta.NewWyckoffPhaseIndicatorWith(s, ta.WyckoffConfig{
			PrecedingSwingBars: 2, FollowingSwingBars: 2, AllowedEqualSwingBars: 0,
			VolumeShortWindow: 3, VolumeLongWindow: 10,
			BreakoutTolerance: parse(t, ".01"), RetestTolerance: parse(t, ".04"),
			ClimaxThreshold: parse(t, "1.3"), DryUpThreshold: parse(t, ".75"),
		})
		for name, source := range map[string]*ta.WyckoffPhaseIndicator{"default": def, "custom": custom} {
			text, err := ta.WyckoffPhaseIndicatorSerializationToJSON(source)
			if err != nil {
				t.Fatalf("%s 序列化失败：%v", name, err)
			}
			rebuilt, err := ta.WyckoffPhaseIndicatorSerializationFromJSON(s, text)
			if err != nil {
				t.Fatalf("%s 重建失败：%v", name, err)
			}
			if source.UnstableBars() != rebuilt.UnstableBars() {
				t.Errorf("%s 预热为 %d，重建为 %d", name, source.UnstableBars(), rebuilt.UnstableBars())
			}
			for i := range s.Len() {
				if source.Value(i) != rebuilt.Value(i) ||
					source.LastPhaseTransitionIndex(i) != rebuilt.LastPhaseTransitionIndex(i) {
					t.Fatalf("%s 第 %d 根阶段不一致", name, i)
				}
				lowLeft, lowRight := source.TradingRangeLow(i), rebuilt.TradingRangeLow(i)
				highLeft, highRight := source.TradingRangeHigh(i), rebuilt.TradingRangeHigh(i)
				if !(lowLeft.Equal(lowRight) || lowLeft.IsNaN() && lowRight.IsNaN()) ||
					!(highLeft.Equal(highRight) || highLeft.IsNaN() && highRight.IsNaN()) {
					t.Fatalf("%s 第 %d 根交易区间不一致", name, i)
				}
			}
		}
	}
}
