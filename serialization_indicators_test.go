package ta_test

import (
	"strconv"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 基础与统计类指标的序列化按往返一致性验证。
func TestIndicatorSerializationRoundTrip(t *testing.T) {
	_, sourceRows := reference(t, "reference", 41)
	for _, double := range []bool{false, true} {
		mode := "decimal"
		if double {
			mode = "double"
		}
		s := compatSeries(t, double, sourceRows)
		value := func(text string) num.Num {
			if double {
				parsed, _ := strconv.ParseFloat(text, 64)
				return num.Double(parsed)
			}
			return parse(t, text)
		}
		closePrice, volume := s.Close(), s.Volume()
		bands := closePrice.Bollinger(3, value("2"))
		macdv := closePrice.MACDV(3, 5, 3)
		process, _ := ta.NewKalmanNoiseIndicator(closePrice.SMA(3), value("0.0001"))
		measurement, _ := ta.NewKalmanNoiseIndicator(volume, value("0.00001"))
		sum, _ := ta.SumIndicator(closePrice, volume, s.Amount())
		indicators := map[string]ta.Indicator{
			"open": s.Open(), "high": s.High(), "low": s.Low(), "close": closePrice, "volume": volume,
			"amount": s.Amount(), "constant": s.Constant(value("42")), "sma": closePrice.SMA(3),
			"ema": closePrice.EMA(3), "rsi": closePrice.RSI(3), "macd": closePrice.MACD(3, 5),
			"roc": closePrice.ROC(3), "atr": s.ATR(3), "gain": closePrice.Gain(), "loss": closePrice.Loss(),
			"highest": closePrice.Highest(3), "lowest": closePrice.Lowest(3),
			"std-pop":    closePrice.StandardDeviation(3, ta.Population),
			"std-sample": closePrice.StandardDeviation(3, ta.Sample),
			"variance":   closePrice.Variance(3, ta.Sample), "stderr": closePrice.StandardError(3, ta.Population),
			"sigma": closePrice.Sigma(3, ta.Population), "zscore": closePrice.ZScore(3),
			"bb-middle": bands.Middle, "bb-upper": bands.Upper, "bb-lower": bands.Lower, "bb-width": bands.Width,
			"percent-b": bands.PercentB, "parabolic": s.ParabolicSAR(),
			"chop": s.ChopScaled(14, value("100")), "macdv": macdv.Line, "kalman": closePrice.KalmanFilter(),
			"kalman-dynamic": closePrice.KalmanWith(process.Indicator, measurement.Indicator),
			"running-total":  closePrice.RunningTotal(3), "previous": closePrice.Previous(2), "sum": sum,
		}
		for name, indicator := range indicators {
			serializationCheckRoundTrip(t, s, mode+"-"+name, indicator, false)
		}
	}
}
