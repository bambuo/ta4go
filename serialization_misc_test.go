package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 混合类指标的序列化按往返一致性验证；无法匹配构造器签名的两项仅断言可序列化。
func TestMiscSerializationRoundTrip(t *testing.T) {
	_, sourceRows := reference(t, "reference", 41)
	for _, double := range []bool{false, true} {
		mode := "decimal"
		if double {
			mode = "double"
		}
		s := compatSeries(t, double, sourceRows)
		c := s.Close()
		average, err := ta.NewAverageIndicator(c, s.Volume(), c.SMA(3))
		if err != nil {
			t.Fatal(err)
		}
		indicators := map[string]ta.Indicator{
			"alligator": c.Alligator(3, 2), "connors-rsi": c.ConnorsRSI(3, 2, 5),
			"fisher": c.Fisher(5), "net-momentum": c.NetMomentum(5, num.Int(50), num.Int(1)),
			"schaff": c.SchaffTrendCycle(3, 7, 5, 3), "stretch": c.StretchZScore(c.SMA(5), 5),
			"stoch-k": s.StochasticOscillatorK(3), "stoch-d": s.StochasticOscillatorD(3),
			"squeeze-pro": s.SqueezePro(5).Indicator(), "average": average.Indicator,
			"compression":       s.Compression(5, 6).Value,
			"percentage-change": c.PercentageChange(), "streak": c.Streak(), "percent-rank": c.PercentRank(5),
			"median-price": s.MedianPrice(),
		}
		for name, indicator := range indicators {
			serializationCheckRoundTrip(t, s, mode+"-"+name, indicator, name == "net-momentum" || name == "average")
		}
	}
}
