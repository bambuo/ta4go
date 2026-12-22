package ta

import "github.com/biuware/ta4go/num"

// combine 保留两个输入中较长的预热期，计算时仍允许读取部分窗口。
func (x Indicator) combine(y Indicator, f func(num.Num, num.Num) num.Num) Indicator {
	if x.series != y.series {
		panic("组合指标必须来自同一行情序列")
	}
	return x.series.Map(max(x.unstable, y.unstable), func(i int, _ Bar) num.Num { return f(x.Value(i), y.Value(i)) })
}

func (x Indicator) AwesomeOscillator(short, long int) Indicator {
	result := x.SMA(short).combine(x.SMA(long), num.Num.Sub)
	return indicatorWithOrderedDescriptor(result, "AwesomeOscillatorIndicator",
		[]ComponentParameter{{"barCountSma1", short}, {"barCountSma2", long}}, x.serializationChild())
}

func (s *Series) AccelerationDeceleration(short, long int) Indicator {
	ao := s.MedianPrice().AwesomeOscillator(short, long)
	result := ao.combine(ao.SMA(short), num.Num.Sub)
	return indicatorWithOrderedDescriptor(result, "AccelerationDecelerationIndicator",
		[]ComponentParameter{{"barCountSma1", short}, {"barCountSma2", long}})
}

func (x Indicator) Alligator(n, shift int) Indicator {
	if shift < 0 {
		panic("鳄鱼线位移不能为负数")
	}
	avg := x.SMMA(n)
	result := x.series.afterWarmup(avg.unstable+shift, func(i int) num.Num { return avg.Value(i - shift) })
	return indicatorWithOrderedDescriptor(result, "AlligatorIndicator", []ComponentParameter{{"barCount", n}, {"shift", shift}}, x.serializationChild())
}

type Gator struct{ Jaw, Teeth, Lips, Upper, Lower Indicator }

func (s *Series) Gator() Gator {
	median := s.MedianPrice()
	return NewGator(median.Alligator(13, 8), median.Alligator(8, 5), median.Alligator(5, 3))
}

func NewGator(jaw, teeth, lips Indicator) Gator {
	if jaw.series != teeth.series || teeth.series != lips.series {
		panic("鳄鱼线必须来自同一行情序列")
	}
	spread := func(a, b Indicator, upper bool) Indicator {
		return a.series.afterWarmup(max(a.unstable, b.unstable), func(i int) num.Num {
			d := a.Value(i).Sub(b.Value(i)).Abs()
			if upper || d.IsZero() {
				return d
			}
			return d.Negate()
		})
	}
	return Gator{jaw, teeth, lips, spread(jaw, teeth, true), spread(teeth, lips, false)}
}

type ChandelierExit struct{ Long, Short Indicator }

func (s *Series) ChandelierExit(n int, k num.Num) ChandelierExit {
	atr := s.ATR(n)
	upper, lower := s.High().Highest(n), s.Low().Lowest(n)
	parameters := []ComponentParameter{{"barCount", n}, {"k", descriptorNumberText(k)}}
	long := s.afterWarmup(atr.unstable, func(i int) num.Num { return upper.Value(i).Sub(atr.Value(i).Mul(k)) })
	short := s.afterWarmup(atr.unstable, func(i int) num.Num { return lower.Value(i).Add(atr.Value(i).Mul(k)) })
	return ChandelierExit{
		indicatorWithOrderedDescriptor(long, "ChandelierExitLongIndicator", parameters),
		indicatorWithOrderedDescriptor(short, "ChandelierExitShortIndicator", parameters),
	}
}

func (x Indicator) CoppockCurve(long, short, weight int) Indicator {
	result := x.ROC(long).combine(x.ROC(short), num.Num.Add).WMA(weight)
	return indicatorWithOrderedDescriptor(result, "CoppockCurveIndicator",
		[]ComponentParameter{{"longRoCBarCount", long}, {"shortRoCBarCount", short}, {"wmaBarCount", weight}},
		x.serializationChild())
}

// DPO 使用向后偏移半个周期加一根的简单移动平均线。
func (x Indicator) DPO(n int) Indicator {
	avg := x.SMA(n)
	shift := n/2 + 1
	result := x.series.Map(avg.unstable+shift, func(i int, _ Bar) num.Num {
		if i < shift {
			return num.NaN()
		}
		return x.Value(i).Sub(avg.Value(i - shift))
	})
	return indicatorWithOrderedDescriptor(result, "DPOIndicator", []ComponentParameter{{"barCount", n}}, x.serializationChild())
}

func (x Indicator) DistanceFromMA(avg Indicator) Indicator {
	result := x.combine(avg, func(v, m num.Num) num.Num { return v.Sub(m).Div(m) })
	return indicatorWithOrderedDescriptor(result, "DistanceFromMAIndicator", nil, avg.serializationChild())
}

func percentDifference(a, b num.Num) num.Num { return a.Sub(b).Div(b).Mul(hundred) }

func (x Indicator) KRI(n int) Indicator {
	result := x.combine(x.SMA(n), percentDifference)
	return indicatorWithOrderedDescriptor(result, "KRIIndicator", []ComponentParameter{{"barCount", n}}, x.serializationChild())
}

func (s *Series) IntradayMomentumIndex(n int) Indicator {
	component := func(positive bool) Indicator {
		return s.Map(0, func(_ int, b Bar) num.Num {
			d := b.Close.Sub(b.Open)
			if !positive {
				d = d.Negate()
			}
			return d.Max(num.Int(0))
		}).smaFrom(n, n-1)
	}
	up, down := component(true), component(false)
	result := up.combine(down, func(a, b num.Num) num.Num { return a.Div(a.Add(b)).Mul(hundred) })
	return indicatorWithOrderedDescriptor(result, "IntraDayMomentumIndexIndicator", []ComponentParameter{{"barCount", n}})
}

func (s *Series) MarketFacilitationIndex() Indicator {
	result := s.Map(0, func(_ int, b Bar) num.Num { return b.High.Sub(b.Low).Div(b.Volume) })
	return indicatorWithOrderedDescriptor(result, "MarketFacilitationIndexIndicator", nil,
		s.High().serializationChild(), s.Low().serializationChild(), s.Volume().serializationChild())
}

// MassIndex 累加振幅的一次和二次指数平滑之比。
func (s *Series) MassIndex(period, n int) Indicator {
	first := s.High().combine(s.Low(), num.Num.Sub).EMA(period)
	ratio := first.combine(first.EMA(period), num.Num.Div)
	ratio.unstable = 2 * period
	result := ratio.RunningTotal(n)
	return indicatorWithOrderedDescriptor(result, "MassIndexIndicator",
		[]ComponentParameter{{"emaBarCount", period}, {"barCount", n}})
}

func (x Indicator) PPO(short, long int) Indicator {
	if short > long {
		panic("短周期不能大于长周期")
	}
	result := x.EMA(short).combine(x.EMA(long), percentDifference)
	result.unstable += x.unstable
	return indicatorWithOrderedDescriptor(result, "PPOIndicator", nil, x.serializationChild())
}

func (s *Series) PVO(volumePeriod, short, long int) Indicator {
	volume := s.VolumeTotal(volumePeriod)
	result := volume.PPO(short, long)
	return indicatorWithOrderedDescriptor(result, "PVOIndicator", nil, volume.serializationChild())
}

func (x Indicator) RAVI(short, long int) Indicator {
	result := x.SMA(short).combine(x.SMA(long), percentDifference)
	return indicatorWithOrderedDescriptor(result, "RAVIIndicator",
		[]ComponentParameter{{"shortSmaBarCount", short}, {"longSmaBarCount", long}}, x.serializationChild())
}

// Stochastic 在窗口极差为零时延用上一个有效结果，前值无效时返回零。
func (x Indicator) Stochastic(n int) Indicator {
	hi, lo := x.Highest(n), x.Lowest(n)
	previous := num.NaN()
	result := x.series.afterWarmup(hi.unstable, func(i int) num.Num {
		v, low := x.Value(i), lo.Value(i)
		span := hi.Value(i).Sub(low)
		switch {
		case v.IsNaN() || span.IsNaN():
			previous = num.NaN()
		case span.IsZero():
			if previous.IsNaN() {
				previous = v.FromFloat(0)
			}
		default:
			previous = v.Sub(low).Div(span).Mul(hundred)
		}
		return previous
	})
	return indicatorWithOrderedDescriptor(result, "StochasticIndicator", []ComponentParameter{{"lookback", n}}, x.serializationChild())
}

func (s *Series) StochasticD(n int) Indicator { return s.StochasticK(n).SMA(3) }
func (x Indicator) StochasticRSI(n int) Indicator {
	rsi := x.RSI(n)
	result := rsi.Stochastic(n)
	return indicatorWithOrderedDescriptor(result, "StochasticRSIIndicator",
		[]ComponentParameter{{"barCount", n}}, rsi.serializationChild())
}

func (x Indicator) TrueStrengthIndex(first, second int) Indicator {
	delta := x.series.afterWarmup(x.unstable+1, func(i int) num.Num { return x.Value(i).Sub(x.Value(i - 1)) })
	absolute := x.series.Map(delta.unstable, func(i int, _ Bar) num.Num { return delta.Value(i).Abs() })
	a, b := delta.EMA(first).EMA(second), absolute.EMA(first).EMA(second)
	result := x.series.afterWarmup(first+second, func(i int) num.Num { return a.Value(i).Div(b.Value(i)).Mul(hundred) })
	return indicatorWithOrderedDescriptor(result, "TrueStrengthIndexIndicator",
		[]ComponentParameter{{"firstSmoothingPeriod", first}, {"secondSmoothingPeriod", second}}, x.serializationChild())
}

// UlcerIndex 在每个窗口内从头跟踪峰值，窗口外的峰值不计入回撤。
func (x Indicator) UlcerIndex(n int) Indicator {
	checkPeriod(n)
	result := x.series.Map(x.unstable+n-1, func(i int, _ Bar) num.Num {
		window := x.values[max(0, i-n+1) : i+1]
		peak := window[0]
		var sum num.Num
		for _, v := range window {
			peak = larger(peak, v)
			sum = sum.Add(percentDifference(v, peak).PowInt(2))
		}
		return sum.Div(num.Int(int64(len(window)))).Sqrt()
	})
	return indicatorWithOrderedDescriptor(result, "UlcerIndexIndicator", []ComponentParameter{{"barCount", n}}, x.serializationChild())
}

// KSTPeriod 分别指定变化率的平滑周期和回看周期。
type KSTPeriod struct{ SMA, ROC int }

func (x Indicator) KST() Indicator {
	return x.KSTWith([4]KSTPeriod{{10, 10}, {10, 15}, {10, 20}, {15, 30}})
}
func (x Indicator) KSTWith(periods [4]KSTPeriod) Indicator {
	var lines [4]Indicator
	warm := 0
	for i, p := range periods {
		lines[i] = x.ROC(p.ROC).SMA(p.SMA)
		warm = max(warm, lines[i].unstable)
	}
	result := x.series.Map(warm, func(i int, _ Bar) num.Num {
		var sum num.Num
		for j, line := range lines {
			sum = sum.Add(line.Value(i).Mul(num.Int(int64(j + 1))))
		}
		return sum
	})
	return indicatorWithOrderedDescriptor(result, "KSTIndicator", []ComponentParameter{
		{"rcma1SMABarCount", periods[0].SMA}, {"rcma1ROCBarCount", periods[0].ROC},
		{"rcma2SMABarCount", periods[1].SMA}, {"rcma2ROCBarCount", periods[1].ROC},
		{"rcma3SMABarCount", periods[2].SMA}, {"rcma3ROCBarCount", periods[2].ROC},
		{"rcma4SMABarCount", periods[3].SMA}, {"rcma4ROCBarCount", periods[3].ROC},
	}, x.serializationChild())
}
