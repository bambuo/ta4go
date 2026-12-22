package ta

import "github.com/biuware/ta4go/num"

// UltimateOscillator 按四比二比一加权三个周期的买入压力占比。
func (s *Series) UltimateOscillator(short, middle, long int) Indicator {
	if short <= 0 || middle <= short || long <= middle {
		panic("买入压力周期必须为递增正整数")
	}
	pressure := s.afterWarmup(1, func(i int) num.Num {
		b := s.Bar(i)
		return b.Close.Sub(b.Low.Min(s.Bar(i - 1).Close))
	})
	tr := s.TrueRange()
	ratio := func(n int) Indicator {
		return pressure.runningTotalFrom(n, long).combine(tr.runningTotalFrom(n, long), num.Num.Div)
	}
	a, b, c := ratio(short), ratio(middle), ratio(long)
	result := s.afterWarmup(long, func(i int) num.Num {
		return a.Value(i).Mul(num.Int(4)).Add(b.Value(i).Mul(num.Int(2))).Add(c.Value(i)).Div(num.Int(7)).Mul(hundred)
	})
	return indicatorWithOrderedDescriptor(result, "UltimateOscillatorIndicator", []ComponentParameter{
		{"shortPeriod", short}, {"middlePeriod", middle}, {"longPeriod", long},
	}, s.High().serializationChild(), s.Low().serializationChild(), s.Close().serializationChild())
}

type Vortex struct{ Positive, Negative, Difference Indicator }

func (s *Series) Vortex(n int) Vortex {
	tr := s.TrueRange().runningTotalFrom(n, n)
	line := func(positive bool) Indicator {
		movement := s.afterWarmup(1, func(i int) num.Num {
			a, b := s.Bar(i), s.Bar(i-1)
			if !positive {
				a, b = b, a
			}
			return a.High.Sub(b.Low).Abs()
		})
		return movement.runningTotalFrom(n, n).combine(tr, num.Num.Div)
	}
	a, b := line(true), line(false)
	difference := a.combine(b, num.Num.Sub)
	descriptor := func(result Indicator) Indicator {
		return indicatorWithOrderedDescriptor(result, "VortexIndicator", []ComponentParameter{{"barCount", n}},
			s.High().serializationChild(), s.Low().serializationChild(), s.Close().serializationChild())
	}
	return Vortex{descriptor(a), descriptor(b), descriptor(difference)}
}

type RandomWalkIndex struct{ High, Low Indicator }

// RandomWalkIndex 每个周期只保留一组 ATR，逐期更新两个方向的最大有效值。
func (s *Series) RandomWalkIndex(n int) RandomWalkIndex {
	checkPeriod(n)
	empty := func() Indicator { return s.Map(n, func(int, Bar) num.Num { return num.NaN() }) }
	high, low := empty(), empty()
	if n >= s.Len() {
		return RandomWalkIndex{
			indicatorWithOrderedDescriptor(high, "RWIHighIndicator", []ComponentParameter{{"barCount", n}}),
			indicatorWithOrderedDescriptor(low, "RWILowIndicator", []ComponentParameter{{"barCount", n}}),
		}
	}
	tr := s.TrueRange()
	update := func(line Indicator, i int, v num.Num) {
		if !v.IsNaN() && (line.Value(i).IsNaN() || line.Value(i).Less(v)) {
			line.values[i] = v
		}
	}
	for period := 2; period <= n; period++ {
		atr := tr.MMA(period)
		root := s.Bar(n).Close.FromFloat(float64(period)).Sqrt()
		for i := n; i < s.Len(); i++ {
			a, b := s.Bar(i), s.Bar(i+1-period)
			divisor := atr.Value(i).Mul(root)
			update(high, i, a.High.Sub(b.Low).Div(divisor))
			update(low, i, b.High.Sub(a.Low).Div(divisor))
		}
	}
	return RandomWalkIndex{
		indicatorWithOrderedDescriptor(high, "RWIHighIndicator", []ComponentParameter{{"barCount", n}}),
		indicatorWithOrderedDescriptor(low, "RWILowIndicator", []ComponentParameter{{"barCount", n}}),
	}
}
