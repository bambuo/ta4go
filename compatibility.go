package ta

import "github.com/biuware/ta4go/num"

// RWIHigh 返回随机游走指数的上涨方向分量。
func (s *Series) RWIHigh(n int) Indicator { return s.RandomWalkIndex(n).High }

// RWILow 返回随机游走指数的下跌方向分量。
func (s *Series) RWILow(n int) Indicator { return s.RandomWalkIndex(n).Low }

// StochasticOscillatorK 返回收盘价在最近 n 根高低区间中的位置，范围零至一百。
func (s *Series) StochasticOscillatorK(n int) Indicator {
	return StochasticOscillatorKWith(s.Close(), s.High(), s.Low(), n)
}

// StochasticOscillatorD 返回随机指标 K 的三周期简单移动平均。
func (s *Series) StochasticOscillatorD(n int) Indicator {
	return StochasticOscillatorDWith(s.StochasticOscillatorK(n))
}

// StochasticOscillatorKWith 使用任意价格、最高价、最低价来源计算随机指标 K。
func StochasticOscillatorKWith(source, high, low Indicator, n int) Indicator {
	checkPeriod(n)
	if source.series == nil || source.series != high.series || source.series != low.series {
		panic("随机指标的价格、最高价和最低价必须来自同一行情")
	}
	highest, lowest := high.Highest(n), low.Lowest(n)
	unstable := max(max(source.unstable, high.unstable), max(low.unstable, n-1))
	result := source.series.Map(unstable, func(i int, _ Bar) num.Num {
		h, l, value := highest.Value(i), lowest.Value(i), source.Value(i)
		return value.Sub(l).Div(h.Sub(l)).Mul(num.Int(100))
	})
	return indicatorWithOrderedDescriptor(result, "StochasticOscillatorKIndicator", []ComponentParameter{{"barCount", n}},
		source.serializationChild(), high.serializationChild(), low.serializationChild())
}

// StochasticOscillatorDWith 返回任意随机指标的三周期简单移动平均。
func StochasticOscillatorDWith(indicator Indicator) Indicator {
	average := indicator.SMA(3)
	return indicatorWithOrderedDescriptor(average, "StochasticOscillatorDIndicator", nil, average.serializationChild())
}
