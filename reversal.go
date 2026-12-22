package ta

import (
	"github.com/biuware/ta4go/num"
)

type SuperTrend struct{ Line, Upper, Lower Indicator }

func (s *Series) SuperTrend(n int, multiplier num.Num) SuperTrend {
	return superTrendFromATR(s, s.ATR(n), multiplier, n)
}

func superTrendFromATR(s *Series, atr Indicator, multiplier num.Num, barCount int) SuperTrend {
	median := s.MedianPrice()
	band := func(upper bool) Indicator {
		previous := num.NaN()
		return s.Map(atr.unstable, func(i int, _ Bar) num.Num {
			width := multiplier.Mul(atr.Value(i))
			if !upper {
				width = width.Negate()
			}
			basic := median.Value(i).Add(width)
			if basic.IsNaN() || previous.IsNaN() {
				previous = basic
				return previous
			}
			close := s.Bar(i - 1).Close
			if upper && (basic.Less(previous) || previous.Less(close)) || !upper && (previous.Less(basic) || close.Less(previous)) {
				previous = basic
			}
			return previous
		})
	}
	high, low := band(true), band(false)
	prev := num.NaN()
	line := s.Map(atr.unstable, func(i int, b Bar) num.Num {
		h, l := high.Value(i), low.Value(i)
		switch {
		case h.IsNaN() || l.IsNaN():
			prev = num.NaN()
		case prev.IsNaN():
			prev = l
		case prev.Equal(high.Value(i - 1)):
			prev = l
			if b.Close.Less(h) || b.Close.Equal(h) {
				prev = h
			}
		case prev.Equal(low.Value(i - 1)):
			prev = h
			if l.Less(b.Close) || l.Equal(b.Close) {
				prev = l
			}
		default:
			prev = l
		}
		return prev
	})
	atrDescriptor := atr.serializationChild()
	parameters := []ComponentParameter{{"multiplier", descriptorNumberText(multiplier)}}
	high = indicatorWithOrderedDescriptor(high, "SuperTrendUpperBandIndicator", parameters, atrDescriptor)
	low = indicatorWithOrderedDescriptor(low, "SuperTrendLowerBandIndicator", parameters, atrDescriptor)
	line = indicatorWithOrderedDescriptor(line, "SuperTrendIndicator", []ComponentParameter{{"barCount", barCount}, {"multiplier", descriptorNumberText(multiplier)}})
	return SuperTrend{line, high, low}
}

func (st SuperTrend) IsUpTrend(i int) bool   { return st.Line.Value(i).Equal(st.Lower.Value(i)) }
func (st SuperTrend) IsDownTrend(i int) bool { return st.Line.Value(i).Equal(st.Upper.Value(i)) }
func (st SuperTrend) TrendChanged(i int) bool {
	return i > 0 && (st.IsUpTrend(i) && st.IsDownTrend(i-1) || st.IsDownTrend(i) && st.IsUpTrend(i-1))
}

func (s *Series) ParabolicSAR() Indicator {
	var sample num.Num
	if s.Len() > 0 {
		sample = s.Bar(0).Close
	}
	return s.ParabolicSARWith(sample.FromFloat(.02), sample.FromFloat(.2), sample.FromFloat(.02))
}

// ParabolicSARWith 用前两根的极值限制止损点。下跌转上涨允许触及止损点，上涨转下跌要求跌破。
func (s *Series) ParabolicSARWith(start, limit, step num.Num) Indicator {
	low, high := s.Low().Lowest(2), s.High().Highest(2)
	up := false
	var sar, extreme num.Num
	acceleration := start
	result := s.afterWarmup(1, func(i int) num.Num {
		if i == 1 {
			up = s.Bar(0).Close.Less(s.Bar(1).Close)
			sar, extreme = low.Value(0), high.Value(0)
			if !up {
				sar, extreme = extreme, sar
			}
			return sar
		}
		b := s.Bar(i)
		sar = sar.Add(acceleration.Mul(extreme.Sub(sar)))
		switch {
		case up && b.Low.Less(sar):
			sar, extreme, acceleration, up = extreme, b.Low, start, false
		case !up && (sar.Less(b.High) || sar.Equal(b.High)):
			sar, extreme, acceleration, up = extreme, b.High, start, true
		case up && extreme.Less(b.High):
			extreme, acceleration = b.High, acceleration.Add(step).Min(limit)
		case !up && b.Low.Less(extreme):
			extreme, acceleration = b.Low, acceleration.Add(step).Min(limit)
		}
		if up && low.Value(i-1).Less(sar) {
			sar = low.Value(i - 1)
		}
		if !up && sar.Less(high.Value(i-1)) {
			sar = high.Value(i - 1)
		}
		return sar
	})
	return indicatorWithOrderedDescriptor(result, "ParabolicSarIndicator", []ComponentParameter{
		{"maxAcceleration", descriptorNumberText(limit)}, {"accelerationStart", descriptorNumberText(start)}, {"accelerationIncrement", descriptorNumberText(step)},
	})
}

func (x Indicator) Streak() Indicator {
	count := 0
	result := x.series.afterWarmup(x.unstable+1, func(i int) num.Num {
		v := x.Value(i)
		d := v.Sub(x.Value(i - 1))
		switch {
		case d.IsNaN():
			count = 0
			return num.NaN()
		case d.IsZero():
			count = 0
		case d.Less(num.Int(0)):
			count = min(0, count) - 1
		default:
			count = max(0, count) + 1
		}
		return v.FromFloat(float64(count))
	})
	return indicatorWithOrderedDescriptor(result, "StreakIndicator", nil, x.serializationChild())
}

// PercentRank 仅统计严格小于当前值的历史观测，跳过缺失值和输入预热区间。
func (x Indicator) PercentRank(n int) Indicator {
	checkPeriod(n)
	result := x.series.afterWarmup(x.unstable+n-1, func(i int) num.Num {
		v := x.Value(i)
		if v.IsNaN() {
			return num.NaN()
		}
		valid, less := 0, 0
		for _, candidate := range x.values[max(i-n, x.unstable):i] {
			if candidate.IsNaN() {
				continue
			}
			valid++
			if candidate.Less(v) {
				less++
			}
		}
		return v.FromFloat(float64(less)).Div(num.Int(int64(valid))).Mul(hundred)
	})
	return indicatorWithOrderedDescriptor(result, "PercentRankIndicator", []ComponentParameter{{"period", n}}, x.serializationChild())
}

func (x Indicator) PercentageChange() Indicator {
	result := x.ChangeWith(x, num.Int(0), PercentageReturn)
	return indicatorWithOrderedDescriptor(result, "PercentageChangeIndicator", []ComponentParameter{
		{"percentageThreshold", "0"}, {"returnRepresentation", "PERCENTAGE"},
	}, x.serializationChild())
}

func (x Indicator) ConnorsRSI(pricePeriod, streakPeriod, rankPeriod int) Indicator {
	price, streak, rank := x.RSI(pricePeriod), x.Streak().RSI(streakPeriod), x.PercentageChange().PercentRank(rankPeriod)
	result := x.series.afterWarmup(max(price.unstable, streak.unstable, rank.unstable), func(i int) num.Num {
		return price.Value(i).Add(streak.Value(i)).Add(rank.Value(i)).Div(num.Int(3))
	})
	return indicatorWithOrderedDescriptor(result, "ConnorsRSIIndicator", []ComponentParameter{
		{"rsiPeriod", pricePeriod}, {"streakRsiPeriod", streakPeriod}, {"percentRankPeriod", rankPeriod},
	}, x.serializationChild())
}

func (x Indicator) SchaffTrendCycle(fast, slow, cycle, smoothing int) Indicator {
	if fast >= slow {
		panic("快速周期必须小于慢速周期")
	}
	stc := x.MACD(fast, slow)
	for range 2 {
		stc = stc.Stochastic(cycle).EMA(smoothing)
	}
	result := x.series.afterWarmup(slow+2*(cycle+smoothing), stc.Value)
	return indicatorWithOrderedDescriptor(result, "SchaffTrendCycleIndicator", []ComponentParameter{
		{"fastPeriod", fast}, {"slowPeriod", slow}, {"cycleLength", cycle}, {"smoothingPeriod", smoothing},
	}, x.serializationChild())
}

type FisherConfig struct {
	Alpha, Beta, Gamma, Delta, Density float64
	PriceRange                         bool
}

func DefaultFisherConfig() FisherConfig { return FisherConfig{.33, .67, .5, .5, 1, true} }

func (x Indicator) Fisher(n int) Indicator { return x.FisherWith(n, DefaultFisherConfig()) }

// FisherWith 只限制对数变换的输入，下一步递推仍使用未经截断的中间值。
func (x Indicator) FisherWith(n int, cfg FisherConfig) Indicator {
	h, l := x, x
	if cfg.PriceRange {
		h, l = x.series.High(), x.series.Low()
	}
	high, low := h.Highest(n), l.Lowest(n)
	var state, prev num.Num
	result := x.series.Map(high.unstable, func(i int, _ Bar) num.Num {
		v := x.Value(i)
		if i == 0 {
			return v.FromFloat(0)
		}
		if state.IsNaN() {
			state = v.FromFloat(0)
		}
		if prev.IsNaN() {
			prev = v.FromFloat(0)
		}
		ratio := v.Sub(low.Value(i)).Div(high.Value(i).Sub(low.Value(i))).Sub(v.FromFloat(.5))
		state = v.FromFloat(cfg.Alpha).Mul(num.Int(2)).Mul(ratio).Add(v.FromFloat(cfg.Beta).Mul(state)).Div(v.FromFloat(cfg.Density))
		bounded := state.Max(v.FromFloat(-.999)).Min(v.FromFloat(.999))
		arg := num.Int(1).Add(bounded).Div(num.Int(1).Sub(bounded))
		prev = v.FromFloat(cfg.Gamma).Mul(arg.BinaryLogValue()).Add(v.FromFloat(cfg.Delta).Mul(prev))
		return prev
	})
	prototype := x.series.Bar(0).Close
	return indicatorWithOrderedDescriptor(result, "FisherIndicator", []ComponentParameter{
		{"barCount", n}, {"alpha", descriptorNumberText(prototypeNumber(prototype, cfg.Alpha))},
		{"beta", descriptorNumberText(prototypeNumber(prototype, cfg.Beta))}, {"gamma", descriptorNumberText(prototypeNumber(prototype, cfg.Gamma))},
		{"delta", descriptorNumberText(prototypeNumber(prototype, cfg.Delta))}, {"densityFactor", descriptorNumberText(prototypeNumber(prototype, cfg.Density))},
		{"isPriceIndicator", cfg.PriceRange},
	}, x.serializationChild())
}
