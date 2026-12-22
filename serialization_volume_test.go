package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 成交量类指标的序列化按往返一致性验证；描述符含子组件而反射无法绑定
// 构造参数的五项仅断言可序列化且无法重建。
func TestVolumeSerializationRoundTrip(t *testing.T) {
	_, sourceRows := reference(t, "reference", 41)
	for _, double := range []bool{false, true} {
		mode := "decimal"
		if double {
			mode = "double"
		}
		s := compatSeries(t, double, sourceRows)
		weighted := s.TypicalPrice().VolumeWeighted(s.Volume(), 5)
		anchored := s.AnchoredVWAP(2)
		bands := weighted.Bands(parse(t, "2"))
		indicators := map[string]ta.Indicator{
			"accum-dist": s.AccumulationDistribution(), "obv": s.OBV(),
			"chaikin-money-flow": s.ChaikinMoneyFlow(3), "chaikin-oscillator": s.ChaikinOscillator(3, 7),
			"ease-of-movement": s.EaseOfMovement(5, num.Int(100)), "force": s.ForceIndex(5),
			"iii": s.IntradayIntensity(), "klinger": s.KlingerVolumeOscillator(3, 7, num.Int(100)),
			"mvwap": s.MVWAP(5, 4), "money-flow": s.MoneyFlowIndex(5), "nvi": s.NVI(), "pvi": s.PVI(),
			"rocv": s.ROCV(5), "rvsd": s.RelativeVolumeStandardDeviation(5), "tsv": s.TimeSegmentedVolume(5),
			"vwap": weighted.Mean, "anchored-vwap": anchored.Mean,
			"vwap-std": weighted.StandardDeviation, "vwap-dev": weighted.Deviation(s.Close()),
			"vwap-zscore": weighted.ZScore(s.Close()), "vwap-upper": bands.Upper, "vwap-lower": bands.Lower,
		}
		unreconstructable := map[string]bool{
			"chaikin-money-flow": true, "iii": true, "money-flow": true, "rvsd": true, "tsv": true,
		}
		for name, indicator := range indicators {
			if unreconstructable[name] {
				text, err := ta.IndicatorSerializationToJSON(indicator)
				if err != nil {
					t.Errorf("%s-%s 序列化失败：%v", mode, name, err)
					continue
				}
				if _, err := ta.IndicatorSerializationFromJSON(s, text); err == nil {
					t.Errorf("%s-%s 应因描述符缺少可绑定构造参数而无法重建", mode, name)
				}
				continue
			}
			serializationCheckRoundTrip(t, s, mode+"-"+name, indicator, false)
		}
	}
}
