package ta

import "github.com/biuware/ta4go/num"

var hundred = num.Int(100)

func (x Indicator) Highest(n int) Indicator {
	return indicatorWithDescriptor(x.extreme(n, true), x, "HighestValueIndicator", map[string]any{"barCount": n})
}

func (x Indicator) Lowest(n int) Indicator {
	return indicatorWithDescriptor(x.extreme(n, false), x, "LowestValueIndicator", map[string]any{"barCount": n})
}

func (x Indicator) extreme(n int, high bool) Indicator {
	return x.extremeWith(n, high, func(_, best int) num.Num {
		if best < 0 {
			return num.NaN()
		}
		return x.Value(best)
	})
}

func (x Indicator) extremeWith(n int, high bool, value func(int, int) num.Num) Indicator {
	checkPeriod(n)
	// 单调队列首项是窗口内的最优有效值。
	var queue []int
	return x.series.Map(x.unstable+n-1, func(i int, _ Bar) num.Num {
		if len(queue) > 0 && queue[0] <= i-n {
			queue = queue[1:]
		}
		v := x.Value(i)
		if !v.IsNaN() {
			for len(queue) > 0 {
				last := x.Value(queue[len(queue)-1])
				if (high && v.Less(last)) || (!high && last.Less(v)) {
					break
				}
				queue = queue[:len(queue)-1]
			}
			queue = append(queue, i)
		}
		if len(queue) == 0 {
			return value(i, -1)
		}
		return value(i, queue[0])
	})
}

func (x Indicator) ROC(n int) Indicator {
	checkPeriod(n)
	result := x.series.Map(x.unstable+n, func(i int, _ Bar) num.Num {
		old := x.Value(max(0, i-n))
		return x.Value(i).Sub(old).Div(old).Mul(hundred)
	})
	return indicatorWithDescriptor(result, x, "ROCIndicator", map[string]any{"barCount": n})
}

func (x Indicator) Gain() Indicator {
	return indicatorWithDescriptor(x.change(false), x, "GainIndicator", nil)
}

func (x Indicator) Loss() Indicator {
	return indicatorWithDescriptor(x.change(true), x, "LossIndicator", nil)
}

func (x Indicator) change(loss bool) Indicator {
	return x.series.Map(x.unstable+1, func(i int, _ Bar) num.Num {
		if i > 0 {
			a, b := x.Value(i-1), x.Value(i)
			if loss {
				a, b = b, a
			}
			if a.Less(b) {
				return b.Sub(a)
			}
		}
		return x.Value(i).FromFloat(0)
	})
}

func (x Indicator) RSI(n int) Indicator {
	gain, loss := x.Gain().MMA(n), x.Loss().MMA(n)
	unstable := n + x.unstable
	return indicatorWithDescriptor(x.series.Map(unstable, func(i int, _ Bar) num.Num {
		g, l := gain.Value(i), loss.Value(i)
		if i < unstable {
			return num.NaN()
		}
		return relativeStrength(g, l)
	}), x, "RSIIndicator", map[string]any{"barCount": n})
}

func relativeStrength(g, l num.Num) num.Num {
	if g.IsNaN() || l.IsNaN() {
		return num.NaN()
	}
	if l.IsZero() {
		if g.IsZero() {
			return num.Num{}
		}
		return hundred
	}
	return hundred.Sub(hundred.Div(num.Int(1).Add(g.Div(l))))
}

func (s *Series) TrueRange() Indicator {
	result := s.Map(0, func(i int, b Bar) num.Num {
		if i == 0 {
			return b.High.Sub(b.Low).Abs()
		}
		return trueRange(b, s.Bar(i-1).Close)
	})
	return indicatorWithOrderedDescriptor(result, "TRIndicator", nil,
		ComponentDescriptorTypeOnly("HighPriceIndicator"), ComponentDescriptorTypeOnly("LowPriceIndicator"), ComponentDescriptorTypeOnly("ClosePriceIndicator"))
}

func trueRange(b Bar, c num.Num) num.Num {
	hl := b.High.Sub(b.Low).Abs()
	if c.IsNaN() {
		return num.NaN()
	}
	return larger(hl, larger(b.High.Sub(c).Abs(), b.Low.Sub(c).Abs()))
}

func (s *Series) ATR(n int) Indicator {
	tr := s.TrueRange()
	result := tr.MMA(n)
	return indicatorWithOrderedDescriptor(result, "ATRIndicator", []ComponentParameter{{"barCount", n}}, tr.serializationChild())
}

func (s *Series) StochasticK(n int) Indicator { return s.oscillator(n, false) }

func (s *Series) WilliamsR(n int) Indicator {
	result := s.oscillator(n, true)
	return indicatorWithOrderedDescriptor(result, "WilliamsRIndicator",
		[]ComponentParameter{{"barCount", n}, {"multiplier", descriptorNumberText(num.Int(-100))}},
		s.Close().serializationChild(), s.High().serializationChild(), s.Low().serializationChild())
}

func (s *Series) oscillator(n int, williams bool) Indicator {
	high, low := s.High().Highest(n), s.Low().Lowest(n)
	return s.Map(n-1, func(i int, b Bar) num.Num {
		h, l := high.Value(i), low.Value(i)
		if williams {
			return b.Close.Sub(h).Div(h.Sub(l)).Mul(hundred)
		}
		return b.Close.Sub(l).Div(h.Sub(l)).Mul(hundred)
	})
}

func (s *Series) OBV() Indicator {
	var total num.Num
	result := s.Map(0, func(i int, b Bar) num.Num {
		if i > 0 {
			prev := s.Bar(i - 1).Close
			if b.Close.Less(prev) {
				total = total.Sub(b.Volume)
			} else if prev.Less(b.Close) {
				total = total.Add(b.Volume)
			}
		}
		return total
	})
	return indicatorWithOrderedDescriptor(result, "OnBalanceVolumeIndicator", nil)
}

func (x Indicator) CMO(n int) Indicator {
	gains, losses := x.Gain().RunningTotal(n), x.Loss().RunningTotal(n)
	result := x.series.Map(gains.unstable, func(i int, _ Bar) num.Num {
		g, l := gains.Value(i), losses.Value(i)
		return g.Sub(l).Div(g.Add(l)).Mul(hundred)
	})
	return indicatorWithOrderedDescriptor(result, "CMOIndicator", []ComponentParameter{{"barCount", n}}, x.serializationChild())
}

func (s *Series) MedianPrice() Indicator {
	return indicatorWithOrderedDescriptor(s.Map(0, func(_ int, b Bar) num.Num { return b.High.Add(b.Low).Div(num.Int(2)) }), "MedianPriceIndicator", nil)
}

func (s *Series) CloseLocationValue() Indicator {
	result := s.Map(0, func(_ int, b Bar) num.Num {
		width := b.High.Sub(b.Low)
		if width.IsZero() && !b.Close.IsNaN() {
			return num.Num{}
		}
		return b.Close.Sub(b.Low).Sub(b.High.Sub(b.Close)).Div(width)
	})
	return indicatorWithOrderedDescriptor(result, "CloseLocationValueIndicator", nil)
}

func (s *Series) AccumulationDistribution() Indicator {
	clv := s.CloseLocationValue()
	var total num.Num
	result := s.Map(0, func(i int, b Bar) num.Num {
		if i > 0 {
			total = total.Add(clv.Value(i).Mul(b.Volume))
		}
		return total
	})
	return indicatorWithOrderedDescriptor(result, "AccumulationDistributionIndicator", nil)
}

func (x Indicator) MeanDeviation(n int) Indicator {
	average := x.SMA(n)
	result := x.deviation(n, average)
	return indicatorWithOrderedDescriptor(result, "MeanDeviationIndicator", []ComponentParameter{{"barCount", n}}, x.serializationChild(), average.serializationChild())
}

func (x Indicator) deviation(n int, avg Indicator) Indicator {
	return x.series.Map(avg.unstable, func(i int, _ Bar) num.Num {
		window := x.values[max(0, i-n+1) : i+1]
		var sum num.Num
		for _, v := range window {
			sum = sum.Add(v.Sub(avg.Value(i)).Abs())
		}
		return sum.Div(num.Int(int64(len(window))))
	})
}

func (s *Series) CCI(n int) Indicator {
	price := s.TypicalPrice()
	avg := price.SMA(n)
	dev := price.deviation(n, avg)
	var factor num.Num
	if s.Len() > 0 {
		factor = s.Bar(0).Close.FromFloat(0.015)
	}
	result := s.Map(avg.unstable, func(i int, _ Bar) num.Num {
		d := dev.Value(i)
		if d.IsZero() {
			return num.Num{}
		}
		return price.Value(i).Sub(avg.Value(i)).Div(d.Mul(factor))
	})
	return indicatorWithOrderedDescriptor(result, "CCIIndicator", []ComponentParameter{{"barCount", n}})
}
