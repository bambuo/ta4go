package ta_test

import (
	"strconv"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 第二组扩展指标的序列化按往返一致性验证：MACD 动量状态按专用序列化
// 重建后逐根一致，其余数值指标走通用往返。
func TestGroup2SerializationRoundTrip(t *testing.T) {
	for _, double := range []bool{false, true} {
		s := compatSeries(t, double, referenceRows(t))
		close := s.Close()
		macdvDefault := ta.NewMACDVMomentumStateIndicator(close)
		macdvCustom := ta.NewMACDVMomentumStateIndicator(close, ta.MACDVMomentumProfile{
			PositiveRange: parse(t, "40"), PositiveRisk: parse(t, "130"),
			NegativeRange: parse(t, "-40"), NegativeRisk: parse(t, "-130"),
		})
		for name, indicator := range map[string]*ta.MACDVMomentumStateIndicator{
			"macdv-default": macdvDefault, "macdv-custom": macdvCustom,
		} {
			text, err := ta.MACDVMomentumStateIndicatorSerializationToJSON(indicator)
			if err != nil {
				t.Errorf("%s-%s 序列化失败：%v", "", name, err)
				continue
			}
			rebuilt, err := ta.MACDVMomentumStateIndicatorSerializationFromJSON(s, text)
			if err != nil {
				t.Errorf("%s 重建失败：%v", name, err)
				continue
			}
			if rebuilt.UnstableBars() != indicator.UnstableBars() {
				t.Errorf("%s 预热为 %d，重建为 %d", name, indicator.UnstableBars(), rebuilt.UnstableBars())
			}
			for i := range s.Len() {
				if indicator.Value(i).String() != rebuilt.Value(i).String() {
					t.Errorf("%s 第 %d 根重建值不一致", name, i)
					break
				}
			}
		}

		value := func(text string) num.Num {
			if double {
				parsed, _ := strconv.ParseFloat(text, 64)
				return num.Double(parsed)
			}
			return parse(t, text)
		}
		gatorCustom, err := ta.NewGatorOscillatorIndicator(close.SMA(13), close.SMA(8), close.SMA(5), true)
		if err != nil {
			t.Fatal(err)
		}
		correntropy, err := ta.NewCorrentropyKalmanFilterIndicator(close, s.Constant(value("0.0003")), s.Constant(value("0.002")), value("2.5"))
		if err != nil {
			t.Fatal(err)
		}
		kinematicCustom, err := ta.NewKinematicKalmanFilterIndicator(close, 0.0003, 0.002)
		if err != nil {
			t.Fatal(err)
		}
		numeric := map[string]ta.Indicator{
			"gator-upper":          ta.NewSeriesGatorOscillator(s, true).Indicator,
			"gator-lower":          ta.NewSeriesGatorOscillator(s, false).Indicator,
			"gator-custom":         gatorCustom.Indicator,
			"correntropy":          correntropy.Indicator,
			"correntropy-residual": correntropy.Residual().Indicator,
			"correntropy-weight":   correntropy.MeasurementWeight().Indicator,
			"kinematic-default":    func() ta.Indicator { k, _ := ta.NewKinematicKalmanFilterIndicator(close); return k.Indicator }(),
			"kinematic-custom":     kinematicCustom.Indicator,
			"roofing-default":      ta.NewSeriesRoofingFilterIndicator(s).Indicator,
			"roofing-custom":       ta.NewRoofingFilterIndicator(close, 24, 8).Indicator,
			"super-smoother":       ta.NewSuperSmootherIndicator(close, 10).Indicator,
			"ichimoku-line":        ta.NewIchimokuLineIndicator(s, 9),
			"volnorm-default":      ta.NewVolatilityNormalizedMACDIndicator(close, 12, 26, 26, 9, num.Int(100)).Line,
			"volnorm-custom":       ta.NewVolatilityNormalizedMACDIndicator(close, 5, 10, 7, 3, value("50")).Line,
		}
		for name, indicator := range numeric {
			serializationCheckRoundTrip(t, s, name, indicator, false)
		}
	}
}
