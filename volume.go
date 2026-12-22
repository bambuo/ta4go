package ta

import "github.com/biuware/ta4go/num"

// VolumeTotal 沿用成交量指标的滚动顺序，仅在精度不足或发生消减时重算。
func (s *Series) VolumeTotal(n int) Indicator {
	checkPeriod(n)
	var sum num.Num
	result := s.Map(n-1, func(i int, b Bar) num.Num {
		if i == 0 || n == 1 {
			sum = b.Volume
			return sum
		}
		if !sum.IsNaN() {
			if i < n {
				sum = sum.Add(b.Volume)
				return sum
			}
			if rollingSupported(b.Volume) {
				old := s.Bar(i - n).Volume
				retained := sum.Sub(old)
				next := retained.Add(b.Volume)
				if !next.IsNaN() && !losesPrecision(sum, old, retained, b.Volume, next) {
					sum = next
					return sum
				}
			}
		}
		sum = num.Int(0)
		for _, bar := range s.bars[max(0, i-n+1) : i+1] {
			sum = sum.Add(bar.Volume)
		}
		return sum
	})
	return indicatorWithOrderedDescriptor(result, "VolumeIndicator", []ComponentParameter{{"barCount", n}})
}

func (s *Series) ChaikinMoneyFlow(n int) Indicator {
	clv, volume := s.CloseLocationValue(), s.VolumeTotal(n)
	flow := s.Map(clv.unstable, func(i int, b Bar) num.Num { return clv.Value(i).Mul(b.Volume) }).RunningTotal(n)
	result := s.Map(flow.unstable, func(i int, _ Bar) num.Num { return flow.Value(i).Div(volume.Value(i)) })
	return indicatorWithOrderedDescriptor(result, "ChaikinMoneyFlowIndicator", []ComponentParameter{{"barCount", n}},
		clv.serializationChild(), volume.serializationChild())
}

func (s *Series) ChaikinOscillator(short, long int) Indicator {
	result := s.AccumulationDistribution().MACD(short, long)
	return indicatorWithOrderedDescriptor(result, "ChaikinOscillatorIndicator",
		[]ComponentParameter{{"shortBarCount", short}, {"longBarCount", long}})
}

// EaseOfMovement 按价格中点的移动距离和单位振幅成交量计算简易波动指标。
func (s *Series) EaseOfMovement(n int, divisor num.Num) Indicator {
	if !num.Int(0).Less(divisor) {
		panic("成交量除数必须为正数")
	}
	mid := s.MedianPrice()
	raw := s.Map(1, func(i int, b Bar) num.Num {
		if i == 0 {
			return b.Close.FromFloat(0)
		}
		box := b.Volume.Div(divisor).Div(b.High.Sub(b.Low))
		return mid.Value(i).Sub(mid.Value(i - 1)).Div(box)
	})
	average := raw.smaFrom(n, n)
	result := s.afterWarmup(average.unstable, average.Value)
	return indicatorWithOrderedDescriptor(result, "EaseOfMovementIndicator",
		[]ComponentParameter{{"barCount", n}, {"volumeDivisor", descriptorNumberText(divisor)}},
		s.High().serializationChild(), s.Low().serializationChild(), s.Volume().serializationChild())
}

func (s *Series) rawForce() Indicator {
	return s.afterWarmup(1, func(i int) num.Num {
		b := s.Bar(i)
		return b.Close.Sub(s.Bar(i - 1).Close).Mul(b.Volume)
	})
}

func (s *Series) ForceIndex(n int) Indicator {
	avg := s.rawForce().EMA(n)
	result := s.afterWarmup(1+n, avg.Value)
	return indicatorWithOrderedDescriptor(result, "ForceIndexIndicator", []ComponentParameter{{"barCount", n}},
		s.Close().serializationChild(), s.Volume().serializationChild())
}

func (s *Series) TimeSegmentedVolume(n int) Indicator {
	total := s.rawForce().runningTotalFrom(n, n)
	result := s.afterWarmup(total.unstable, total.Value)
	return indicatorWithOrderedDescriptor(result, "TimeSegmentedVolumeIndicator", []ComponentParameter{{"barCount", n}},
		s.Close().Difference().serializationChild())
}

// IntradayIntensity 按 IIIIndicator 的原式把成交量放在分母中。
func (s *Series) IntradayIntensity() Indicator {
	result := s.Map(0, func(i int, b Bar) num.Num {
		if i == 0 {
			return b.Close.FromFloat(0)
		}
		return b.Close.Mul(num.Int(2)).Sub(b.High.Add(b.Low)).Div(b.High.Sub(b.Low).Mul(b.Volume))
	})
	return indicatorWithOrderedDescriptor(result, "IIIIndicator", nil,
		s.Close().serializationChild(), s.High().serializationChild(), s.Low().serializationChild(), s.Volume().serializationChild())
}

func (s *Series) KlingerVolumeOscillator(short, long int, scale num.Num) Indicator {
	checkPeriod(short)
	if short >= long || !num.Int(0).Less(scale) {
		panic("长周期必须大于短周期且缩放倍数必须为正数")
	}
	var previousBasis, previousRange, cumulative, trend num.Num
	force := s.Map(1, func(i int, b Bar) num.Num {
		basis := b.High.Add(b.Low).Add(b.Close)
		spread := b.High.Sub(b.Low)
		if i == 0 {
			trend = b.Close.FromFloat(1)
			cumulative, previousRange, previousBasis = spread, spread, basis
			return num.NaN()
		}
		oldTrend := trend
		switch {
		case basis.IsNaN() || previousBasis.IsNaN():
			trend = num.NaN()
		case previousBasis.Less(basis):
			trend = num.Int(1)
		case basis.Less(previousBasis):
			trend = num.Int(-1)
		}
		// 趋势反转时只保留上一根的振幅。
		switch {
		case trend.IsNaN() || oldTrend.IsNaN() || previousRange.IsNaN():
			cumulative = num.NaN()
		case trend.Equal(oldTrend):
			cumulative = cumulative.Add(spread)
		default:
			cumulative = previousRange.Add(spread)
		}
		previousBasis, previousRange = basis, spread
		if b.Volume.IsZero() {
			return num.NaN()
		}
		magnitude := spread.Div(cumulative).Sub(num.Int(1)).Mul(num.Int(2)).Abs()
		return b.Volume.Mul(trend).Mul(magnitude).Mul(scale)
	})
	osc := force.MACD(short, long)
	result := s.afterWarmup(osc.unstable, osc.Value)
	return indicatorWithOrderedDescriptor(result, "KlingerVolumeOscillatorIndicator", []ComponentParameter{
		{"shortPeriod", short}, {"longPeriod", long}, {"scaleMultiplier", descriptorNumberText(scale)},
	}, s.High().serializationChild(), s.Low().serializationChild(), s.Close().serializationChild(), s.Volume().serializationChild())
}

func (s *Series) MVWAP(vwapPeriod, n int) Indicator {
	vwap := s.VWAP(vwapPeriod)
	avg := vwap.smaFrom(n, vwapPeriod+n-2)
	result := s.afterWarmup(avg.unstable, avg.Value)
	return indicatorWithOrderedDescriptor(result, "MVWAPIndicator", []ComponentParameter{{"barCount", n}}, vwap.serializationChild())
}

func (s *Series) MoneyFlowIndex(n int) Indicator {
	price := s.TypicalPrice()
	flow := func(positive bool) Indicator {
		return s.Map(1, func(i int, b Bar) num.Num {
			current, prev := price.Value(i), price.Value(max(i-1, 0))
			if (positive && prev.Less(current)) || (!positive && current.Less(prev)) {
				return current.Mul(b.Volume)
			}
			return current.FromFloat(0)
		}).runningTotalFrom(n, n)
	}
	pos, neg := flow(true), flow(false)
	result := s.afterWarmup(n, func(i int) num.Num {
		one := price.Value(i).FromFloat(1)
		return relativeStrength(pos.Value(i).Max(one), neg.Value(i).Max(one))
	})
	return indicatorWithOrderedDescriptor(result, "MoneyFlowIndexIndicator", []ComponentParameter{{"barCount", n}},
		price.Previous(1).serializationChild(), price.serializationChild(), s.Volume().serializationChild())
}

func (s *Series) PVI() Indicator { return s.volumeIndex(true) }
func (s *Series) NVI() Indicator { return s.volumeIndex(false) }

func (s *Series) volumeIndex(positive bool) Indicator {
	var index num.Num
	result := s.Map(0, func(i int, b Bar) num.Num {
		if i == 0 {
			index = b.Close.FromFloat(1000)
			return index
		}
		prev := s.Bar(i - 1)
		if positive && prev.Volume.Less(b.Volume) || !positive && b.Volume.Less(prev.Volume) {
			index = index.Add(b.Close.Sub(prev.Close).Div(prev.Close).Mul(index))
		}
		return index
	})
	typeName := "NVIIndicator"
	if positive {
		typeName = "PVIIndicator"
	}
	return indicatorWithOrderedDescriptor(result, typeName, nil)
}

func (s *Series) ROCV(n int) Indicator {
	return indicatorWithOrderedDescriptor(s.Volume().ROC(n), "ROCVIndicator", []ComponentParameter{{"barCount", n}})
}

func (s *Series) RelativeVolumeStandardDeviation(n int) Indicator {
	v := s.Volume()
	mean, variance := v.smaFrom(n, n-1), v.varianceFrom(n, Population, n-1)
	result := s.afterWarmup(mean.unstable, func(i int) num.Num { return v.Value(i).Sub(mean.Value(i)).Div(variance.Value(i).Sqrt()) })
	return indicatorWithOrderedDescriptor(result, "RelativeVolumeStandardDeviationIndicator", []ComponentParameter{{"barCount", n}},
		v.StandardDeviation(n, Population).serializationChild(), v.SMA(n).serializationChild(), v.serializationChild())
}
