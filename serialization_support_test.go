package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
)

// 支撑阻力类指标的序列化按往返一致性验证；缺少可绑定构造参数的
// 轴心与 Renko 族仅断言可序列化且无法重建。
func TestSupportSerializationRoundTrip(t *testing.T) {
	_, sourceRows := reference(t, "reference", 41)
	for _, double := range []bool{false, true} {
		mode := "decimal"
		if double {
			mode = "double"
		}
		s := compatSeries(t, double, sourceRows)
		c := s.Close()
		profile := ta.NewVolumeProfileKDE(s.Close(), s.Volume(), 0, parse(t, "2.5"))
		profileCustom := ta.NewVolumeProfileKDE(s.TypicalPrice(), s.Volume(), 10, parse(t, "1.5"))
		indicators := map[string]ta.Indicator{
			"swing-retracement": s.SwingRetracement(parse(t, ".382")),
			"volume-profile":    profile.Indicator(), "volume-profile-custom": profileCustom.Indicator(),
			"bounce-support":       s.BounceCountSupport(parse(t, ".5")).Indicator(),
			"bounce-resistance":    c.BounceCountWindow(10, parse(t, "1.25"), false).Indicator(),
			"cluster-support":      s.PriceClusterSupport(20, parse(t, "0.75")).Indicator(),
			"cluster-resistance":   ta.PriceClusterKDE(c, s.Volume(), 12, parse(t, "1.0"), parse(t, "1.0"), false).Indicator(),
			"trendline-support":    ta.NewSeriesTrendLineSupportIndicator(s, 3, 30, ta.DefaultTrendLineScoringWeights()).Indicator(),
			"trendline-resistance": ta.NewSeriesTrendLineResistanceIndicator(s, 3, 30, ta.DefaultTrendLineScoringWeights()).Indicator(),
		}
		for name, indicator := range indicators {
			serializationCheckRoundTrip(t, s, mode+"-"+name, indicator, false)
		}
		booleans := map[string]ta.Values[bool]{
			"up-trend":   ta.NewUpTrendIndicator(s, 5, 25).Values,
			"down-trend": ta.NewDownTrendIndicator(s, 5, 25).Values,
		}
		for name, indicator := range booleans {
			text, err := ta.BooleanIndicatorSerializationToJSON(indicator)
			if err != nil {
				t.Errorf("%s-%s 序列化失败：%v", mode, name, err)
				continue
			}
			rebuilt, err := ta.BooleanIndicatorSerializationFromJSON(s, text)
			if err != nil {
				t.Errorf("%s-%s 重建失败：%v", mode, name, err)
				continue
			}
			for i := range s.Len() {
				if indicator.Value(i) != rebuilt.Value(i) {
					t.Errorf("%s-%s 第 %d 根重建值不一致", mode, name, i)
					break
				}
			}
		}
		pivot, demark := s.PivotPoints(ta.PivotDay), s.DeMarkPivotPoints(ta.PivotDay)
		jsonOnlyIndicators := map[string]ta.Indicator{
			"pivot":              pivot.Indicator(),
			"demark-pivot":       demark.Indicator(),
			"standard-reversal":  pivot.Standard(ta.Resistance1),
			"demark-reversal":    demark.DeMarkReversal(ta.DeMarkResistance),
			"fibonacci-reversal": pivot.Fibonacci(.382, ta.FibonacciSupport),
		}
		jsonOnlyBooleans := map[string]ta.Values[bool]{
			"renko-up":   ta.NewRenkoUpIndicator(c, 2.5, 1).Values,
			"renko-down": ta.NewRenkoDownIndicator(c, 2.5, 1).Values,
			"renko-x":    ta.NewRenkoXIndicator(c, 2.5, 2).Values,
		}
		for name, indicator := range jsonOnlyIndicators {
			text, err := ta.IndicatorSerializationToJSON(indicator)
			if err != nil {
				t.Errorf("%s-%s 序列化失败：%v", mode, name, err)
			} else if _, err := ta.IndicatorSerializationFromJSON(s, text); err == nil {
				t.Errorf("%s-%s 序列化后应无法重建", mode, name)
			}
		}
		for name, indicator := range jsonOnlyBooleans {
			text, err := ta.BooleanIndicatorSerializationToJSON(indicator)
			if err != nil {
				t.Errorf("%s-%s 序列化失败：%v", mode, name, err)
			} else if _, err := ta.BooleanIndicatorSerializationFromJSON(s, text); err == nil {
				t.Errorf("%s-%s 序列化后应无法重建", mode, name)
			}
		}
	}
}
