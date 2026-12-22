package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
)

// 趋势与通道类指标的序列化按往返一致性验证。
func TestTrendSerializationRoundTrip(t *testing.T) {
	_, sourceRows := reference(t, "reference", 41)
	for _, double := range []bool{false, true} {
		mode := "decimal"
		if double {
			mode = "double"
		}
		s := compatSeries(t, double, sourceRows)
		c := s.Close()
		keltner := c.Keltner(3, 3, parse(t, "2"))
		ichimoku := s.IchimokuWith(3, 4, 52, 26, 26)
		supertrend := s.SuperTrend(3, parse(t, "2"))
		indicators := map[string]ta.Indicator{
			"adx": s.Directional(3, 6).ADX, "dx": s.Directional(3, 3).DX,
			"plus-dm": s.Directional(1, 1).PlusDM, "minus-dm": s.Directional(1, 1).MinusDM,
			"plus-di": s.Directional(3, 3).PlusDI, "minus-di": s.Directional(3, 3).MinusDI,
			"aroon-up": s.High().AroonUp(3), "aroon-down": s.Low().AroonDown(3), "aroon-osc": s.Aroon(3).Oscillator,
			"donchian-upper": s.Donchian(3).Upper, "donchian-middle": s.Donchian(3).Middle, "donchian-lower": s.Donchian(3).Lower,
			"keltner-middle": keltner.Middle, "keltner-upper": keltner.Upper, "keltner-lower": keltner.Lower,
			"ichimoku-tenkan": ichimoku.Tenkan, "ichimoku-kijun": ichimoku.Kijun, "ichimoku-senkou-a": ichimoku.SenkouA,
			"ichimoku-senkou-b": s.IchimokuWith(3, 4, 5, 2, 2).SenkouB,
			"ichimoku-chikou":   s.IchimokuWith(9, 26, 52, 26, 2).Chikou,
			"supertrend":        supertrend.Line, "supertrend-upper": supertrend.Upper, "supertrend-lower": supertrend.Lower,
			"realized-vol": c.RealizedVolatility(5), "standardized-return": c.StandardizedReturn(5),
			"trend-deceleration": c.TrendDeceleration(5), "volatility-expansion": c.VolatilityExpansion(3, 7),
			"volatility-of-volatility": c.VolatilityOfVolatility(5, 4),
			"momentum-disagreement":    c.MomentumDisagreement(7, 3).Indicator(),
			"efficiency-decay":         c.EfficiencyDecay(5).Indicator(),
		}
		for name, indicator := range indicators {
			serializationCheckRoundTrip(t, s, mode+"-"+name, indicator, false)
		}
	}
}
