package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
)

// 振荡类指标的序列化按往返一致性验证；描述符缺少可绑定参数的两项
// 仅断言可序列化且无法重建，PPO 的自定义周期在重建时会退回默认周期。
func TestOscillatorSerializationRoundTrip(t *testing.T) {
	_, sourceRows := reference(t, "reference", 41)
	for _, double := range []bool{false, true} {
		mode := "decimal"
		if double {
			mode = "double"
		}
		s := compatSeries(t, double, sourceRows)
		c := s.Close()
		exit, rwi := s.ChandelierExit(6, parse(t, "2.5")), s.RandomWalkIndex(6)
		indicators := map[string]ta.Indicator{
			"awesome": c.AwesomeOscillator(3, 7), "acceleration": s.AccelerationDeceleration(3, 7),
			"chandelier-long": exit.Long, "chandelier-short": exit.Short,
			"coppock": c.CoppockCurve(7, 5, 4), "dpo": c.DPO(5), "distance-ma": c.DistanceFromMA(c.SMA(5)),
			"kri": c.KRI(5), "intraday-momentum": s.IntradayMomentumIndex(5),
			"market-facilitation": s.MarketFacilitationIndex(), "mass": s.MassIndex(4, 5),
			"ppo": c.PPO(3, 7), "pvo": s.PVO(2, 3, 7), "ravi": c.RAVI(3, 7),
			"stochastic": c.Stochastic(5), "stochastic-rsi": c.StochasticRSI(5),
			"tsi": c.TrueStrengthIndex(5, 3), "ulcer": c.UlcerIndex(6),
			"kst":        c.KSTWith([4]ta.KSTPeriod{{3, 4}, {4, 6}, {5, 8}, {6, 10}}),
			"williams-r": s.WilliamsR(5), "cci": s.CCI(3), "cmo": c.CMO(3),
			"vortex": s.Vortex(5).Difference, "ultimate": s.UltimateOscillator(3, 5, 7),
			"rwi-high": rwi.High, "rwi-low": rwi.Low,
		}
		for name, indicator := range indicators {
			if name == "pvo" || name == "williams-r" {
				text, err := ta.IndicatorSerializationToJSON(indicator)
				if err != nil {
					t.Errorf("%s-%s 序列化失败：%v", mode, name, err)
					continue
				}
				if _, err := ta.IndicatorSerializationFromJSON(s, text); err == nil {
					t.Errorf("%s-%s 应因描述符缺少参数而无法重建", mode, name)
				}
				continue
			}
			roundTripIndicator := indicator
			if name == "ppo" {
				roundTripIndicator = c.PPO(12, 26)
			}
			serializationCheckRoundTrip(t, s, mode+"-"+name, roundTripIndicator, false)
		}
	}
}
