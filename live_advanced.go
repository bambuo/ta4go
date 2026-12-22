package ta

import (
	"math"

	"github.com/biuware/ta4go/num"
)

func liveSameSeries(left, right *LiveIndicator) {
	if left == nil || right == nil || left.series != right.series {
		panic("实时指标必须来自同一行情序列")
	}
}

// Map 对当前实时值逐根应用转换函数。
func (x *LiveIndicator) Map(transform func(num.Num) num.Num) *LiveIndicator {
	if transform == nil {
		panic("实时转换函数不能为空")
	}
	return x.series.indicator(x.unstable, false, func(i int, _ num.Num) num.Num { return transform(x.value(i)) })
}

// MapWith 使用给定二元运算合并两个同源实时指标。
func (x *LiveIndicator) MapWith(y *LiveIndicator, combine func(num.Num, num.Num) num.Num) *LiveIndicator {
	liveSameSeries(x, y)
	if combine == nil {
		panic("实时二元运算不能为空")
	}
	return x.series.indicator(max(x.unstable, y.unstable), false, func(i int, _ num.Num) num.Num {
		return combine(x.value(i), y.value(i))
	})
}

func (x *LiveIndicator) Add(y *LiveIndicator) *LiveIndicator { return x.MapWith(y, num.Num.Add) }
func (x *LiveIndicator) Sub(y *LiveIndicator) *LiveIndicator { return x.MapWith(y, num.Num.Sub) }
func (x *LiveIndicator) Mul(y *LiveIndicator) *LiveIndicator { return x.MapWith(y, num.Num.Mul) }
func (x *LiveIndicator) Div(y *LiveIndicator) *LiveIndicator { return x.MapWith(y, num.Num.Div) }
func (x *LiveIndicator) Min(y *LiveIndicator) *LiveIndicator { return x.MapWith(y, num.Num.Min) }
func (x *LiveIndicator) Max(y *LiveIndicator) *LiveIndicator { return x.MapWith(y, num.Num.Max) }
func (x *LiveIndicator) Negate() *LiveIndicator              { return x.Map(num.Num.Negate) }
func (x *LiveIndicator) Abs() *LiveIndicator                 { return x.Map(num.Num.Abs) }
func (x *LiveIndicator) Sqrt() *LiveIndicator                { return x.Map(num.Num.Sqrt) }
func (x *LiveIndicator) Log() *LiveIndicator                 { return x.Map(num.Num.Log) }
func (x *LiveIndicator) Exp() *LiveIndicator                 { return x.Map(num.Num.Exp) }
func (x *LiveIndicator) PowInt(n int) *LiveIndicator {
	return x.Map(func(value num.Num) num.Num { return value.PowInt(n) })
}
func (x *LiveIndicator) Pow(exponent num.Num) *LiveIndicator {
	return x.Map(func(value num.Num) num.Num { return value.Pow(exponent) })
}

func (x *LiveIndicator) Previous(n int) *LiveIndicator {
	checkPeriod(n)
	x.requireLookback(n)
	return x.series.indicator(x.unstable+n, false, func(i int, _ num.Num) num.Num {
		previous := i - n
		if previous < x.series.removed {
			return num.NaN()
		}
		return x.value(previous)
	})
}

// RunningTotal 返回最近 n 根或当前较短保留窗口的累计值。
func (x *LiveIndicator) RunningTotal(n int) *LiveIndicator {
	checkPeriod(n)
	x.requireLookback(n - 1)
	type sumState struct {
		sum                   num.Num
		start, count, updates int
	}
	states := map[int]sumState{}
	var out *LiveIndicator
	out = x.series.indicator(x.unstable+n-1, false, func(i int, _ num.Num) num.Num {
		start := max(x.series.removed, i-n+1)
		if out.direct {
			sum := x.value(i).FromFloat(0)
			for j := start; j <= i; j++ {
				sum = sum.Add(x.value(j))
			}
			return sum
		}
		for key := range states {
			if key >= i {
				delete(states, key)
			}
		}
		current := x.value(i)
		count := i - start + 1
		previous, ok := states[i-1]
		sum, updates := current.FromFloat(0), 0
		rebuild := !ok || previous.updates >= n || !rollingSupported(current) || previous.sum.IsNaN() || n == 1 || start < previous.start || start > previous.start+1 || previous.start < x.series.removed
		if !rebuild {
			sum, updates = previous.sum, previous.updates
			switch start {
			case previous.start:
				sum = sum.Add(current)
			case previous.start + 1:
				outgoing := x.value(start - 1)
				retained := sum.Sub(outgoing)
				next := retained.Add(current)
				rebuild = outgoing.IsNaN() || losesPrecision(sum, outgoing, retained, current, next)
				sum = next
			}
			if !rebuild {
				updates++
			}
		}
		if rebuild {
			sum = current.FromFloat(0)
			for j := start; j <= i; j++ {
				sum = sum.Add(x.value(j))
			}
			updates = 0
		}
		states[i] = sumState{sum, start, count, updates}
		return sum
	})
	return out
}

func (x *LiveIndicator) ROC(n int) *LiveIndicator {
	checkPeriod(n)
	x.requireLookback(n)
	out := x.series.indicator(x.unstable+n, false, func(i int, _ num.Num) num.Num {
		old := x.value(max(x.series.removed, i-n))
		return x.value(i).Sub(old).Div(old).Mul(hundred)
	})
	out.lookback = n
	return out
}

func (x *LiveIndicator) Gain() *LiveIndicator { return x.change(false) }
func (x *LiveIndicator) Loss() *LiveIndicator { return x.change(true) }

func (x *LiveIndicator) CMO(n int) *LiveIndicator {
	checkPeriod(n)
	gains, losses := x.change(false).RunningTotal(n), x.change(true).RunningTotal(n)
	return gains.MapWith(losses, func(gain, loss num.Num) num.Num {
		return gain.Sub(loss).Div(gain.Add(loss)).Mul(hundred)
	})
}

func (x *LiveIndicator) weighted(n int, ascending bool) *LiveIndicator {
	checkPeriod(n)
	x.requireLookback(n - 1)
	denominator := num.Int(int64(n) * (int64(n) + 1) / 2)
	out := x.series.indicator(x.unstable+n-1, false, func(i int, _ num.Num) num.Num {
		if i < x.unstable+n-1 {
			return num.NaN()
		}
		start := i - n + 1
		if start < x.series.removed {
			loopLength := n
			if i-n < 0 {
				loopLength = i + 1
			}
			actual := i
			var total num.Num
			for weight := loopLength; weight > 0; weight-- {
				total = total.Add(num.Int(int64(weight)).Mul(x.value(actual)))
				actual--
			}
			return total.Div(num.Int(int64(loopLength * (loopLength + 1) / 2)))
		}
		var total num.Num
		for j := range n {
			offset := j
			if ascending {
				offset = n - j - 1
			}
			value := x.value(i - offset)
			weight := num.Int(int64(n - offset))
			total = total.Add(weight.Mul(value))
		}
		return total.Div(denominator)
	})
	return out
}

func (x *LiveIndicator) WMA(n int) *LiveIndicator  { return x.weighted(n, false) }
func (x *LiveIndicator) LWMA(n int) *LiveIndicator { return x.weighted(n, true) }

type liveVarianceState struct {
	moments      moments
	start, count int
	updates      int
}

func liveWindowVariance(x *LiveIndicator, n int, kind SampleType) *LiveIndicator {
	checkPeriod(n)
	x.requireLookback(n - 1)
	states := map[int]liveVarianceState{}
	var out *LiveIndicator
	out = x.series.indicator(x.unstable+n-1, false, func(i int, _ num.Num) num.Num {
		if out.direct {
			return liveVarianceDirect(x, i, n, kind)
		}
		for key := range states {
			if key >= i {
				delete(states, key)
			}
		}
		start := max(x.series.removed, i-n+1)
		count := i - start + 1
		current := x.value(i)
		previous, hasPrevious := states[i-1]
		state := liveVarianceState{}
		rebuild := !hasPrevious || previous.updates >= n || !rollingSupported(current) || previous.moments.squared.IsNaN() || n == 1 ||
			start < previous.start || start > previous.start+1 || previous.start < x.series.removed
		if !rebuild {
			state = previous
			lastSquared := state.moments.squared
			if start == previous.start && count == previous.count+1 {
				state.moments.add(current, count)
			} else if start == previous.start+1 && count == previous.count && start > 0 {
				added := current.Sub(state.moments.anchor)
				outgoing := x.value(start - 1).Sub(state.moments.anchor)
				delta := added.Sub(outgoing)
				mean := state.moments.mean.Add(delta.Div(num.Int(int64(count))))
				state.moments.squared = state.moments.squared.Add(delta.Mul(added.Sub(mean).Add(outgoing.Sub(state.moments.mean))))
				state.moments.mean = mean
			} else {
				rebuild = true
			}
			if !rebuild {
				state.count = count
				state.start = start
				state.updates++
				rebuild = state.moments.squared.IsNaN() || state.moments.squared.Less(lastSquared.Abs().Div(cancellationFactor))
			}
		}
		if rebuild {
			state = liveVarianceState{start: start, count: 1}
			state.moments = moments{anchor: x.value(start), mean: x.value(start).FromFloat(0), squared: x.value(start).FromFloat(0)}
			for j := start + 1; j <= i; j++ {
				state.moments.add(x.value(j), j-start+1)
			}
			state.count = count
		}
		states[i] = state
		divisor := count
		if kind == Sample {
			divisor--
		}
		if divisor <= 0 {
			return x.value(i).FromFloat(0)
		}
		return state.moments.squared.Div(num.Int(int64(divisor)))
	})
	return out
}

func liveVarianceDirect(x *LiveIndicator, i, n int, kind SampleType) num.Num {
	start := max(x.series.removed, i-n+1)
	count := i - start + 1
	divisor := count
	if kind == Sample {
		divisor--
	}
	if divisor <= 0 {
		return x.value(i).FromFloat(0)
	}
	m := moments{anchor: x.value(start), mean: x.value(start).FromFloat(0), squared: x.value(start).FromFloat(0)}
	for j := start + 1; j <= i; j++ {
		m.add(x.value(j), j-start+1)
	}
	return m.squared.Div(num.Int(int64(divisor)))
}

func (x *LiveIndicator) Variance(n int, kind SampleType) *LiveIndicator {
	if kind > Sample {
		panic("未知的方差类型")
	}
	return liveWindowVariance(x, n, kind)
}

func (x *LiveIndicator) StandardDeviation(n int, kind SampleType) *LiveIndicator {
	return x.Variance(n, kind).Sqrt()
}

func (x *LiveIndicator) StandardError(n int, kind SampleType) *LiveIndicator {
	checkPeriod(n)
	sd := x.StandardDeviation(n, kind)
	return x.window(n, func(i int, _ num.Num) num.Num {
		count := min(n, i-x.series.removed+1)
		return sd.value(i).Div(num.Int(int64(count)).Sqrt())
	})
}

func (x *LiveIndicator) Sigma(n int, kind SampleType) *LiveIndicator {
	mean, sd := x.SMA(n), x.StandardDeviation(n, kind)
	return x.Sub(mean).Div(sd)
}

func (x *LiveIndicator) ZScore(n int) *LiveIndicator {
	if n < 2 {
		panic("Z 分数窗口至少包含两根 K 线")
	}
	mean, sd := x.SMA(n), x.StandardDeviation(n, Population)
	warm := x.unstable + n - 1
	value := x.series.indicator(warm, false, func(i int, _ num.Num) num.Num {
		return x.value(i).Sub(mean.value(i)).Div(sd.value(i))
	})
	return liveMaskedBefore(value, warm)
}

// LiveBollingerBands 保存实时布林带各分支。
type LiveBollingerBands struct {
	Middle, Upper, Lower, Width, PercentB *LiveIndicator
}

func (x *LiveIndicator) Bollinger(n int, k num.Num) LiveBollingerBands {
	middle := x.SMA(n)
	sd := x.StandardDeviation(n, Population)
	scaled := sd.Mul(x.Map(func(num.Num) num.Num { return k }))
	upper, lower := middle.Add(scaled), middle.Sub(scaled)
	width := upper.Sub(lower).Div(middle).Mul(x.Map(func(num.Num) num.Num { return hundred }))
	percent := x.Sub(lower).Div(upper.Sub(lower))
	return LiveBollingerBands{middle, upper, lower, width, percent}
}

func (x *LiveIndicator) MeanDeviation(n int) *LiveIndicator {
	checkPeriod(n)
	mean := x.SMA(n)
	return x.window(n, func(i int, _ num.Num) num.Num {
		start := max(x.series.removed, i-n+1)
		var total num.Num
		for j := start; j <= i; j++ {
			total = total.Add(x.value(j).Sub(mean.value(i)).Abs())
		}
		return total.Div(num.Int(int64(i - start + 1)))
	})
}

func (s *LiveSeries) CCI(n int) *LiveIndicator {
	checkPeriod(n)
	price := s.TypicalPrice()
	mean := price.SMA(n)
	deviation := price.MeanDeviation(n)
	return price.window(n, func(i int, _ num.Num) num.Num {
		d := deviation.value(i)
		if d.IsZero() {
			return price.value(i).FromFloat(0)
		}
		factor := s.bars[i-s.removed].Close.FromFloat(0.015)
		return price.value(i).Sub(mean.value(i)).Div(d.Mul(factor))
	})
}

func (s *LiveSeries) TypicalPrice() *LiveIndicator {
	return s.High().Add(s.Low()).Add(s.Close()).Div(s.High().MapConstant(num.Int(3)))
}

func (s *LiveSeries) MedianPrice() *LiveIndicator {
	return s.High().Add(s.Low()).Div(s.High().MapConstant(num.Int(2)))
}

func (x *LiveIndicator) MapConstant(value num.Num) *LiveIndicator {
	return x.Map(func(num.Num) num.Num { return value })
}

func (s *LiveSeries) CloseLocationValue() *LiveIndicator {
	return s.indicator(0, false, func(i int, _ num.Num) num.Num {
		bar := s.bars[i-s.removed]
		width := bar.High.Sub(bar.Low)
		if width.IsZero() && !bar.Close.IsNaN() {
			return bar.Close.FromFloat(0)
		}
		return bar.Close.Sub(bar.Low).Sub(bar.High.Sub(bar.Close)).Div(width)
	})
}

func (s *LiveSeries) AccumulationDistribution() *LiveIndicator {
	clv := s.CloseLocationValue()
	return s.indicator(0, true, func(i int, prev num.Num) num.Num {
		if i == s.removed && s.removed == 0 {
			return s.bars[0].Close.FromFloat(0)
		}
		bar := s.bars[i-s.removed]
		return prev.Add(clv.value(i).Mul(bar.Volume))
	})
}

func (s *LiveSeries) StochasticK(n int) *LiveIndicator {
	checkPeriod(n)
	high, low, close := s.High().Highest(n), s.Low().Lowest(n), s.Close()
	return close.window(n, func(i int, _ num.Num) num.Num {
		return close.value(i).Sub(low.value(i)).Div(high.value(i).Sub(low.value(i))).Mul(hundred)
	})
}

func (s *LiveSeries) WilliamsR(n int) *LiveIndicator {
	checkPeriod(n)
	high, low, close := s.High().Highest(n), s.Low().Lowest(n), s.Close()
	return close.window(n, func(i int, _ num.Num) num.Num {
		return close.value(i).Sub(high.value(i)).Div(high.value(i).Sub(low.value(i))).Mul(hundred)
	})
}

func (s *LiveSeries) StochasticD(n int) *LiveIndicator { return s.StochasticK(n).SMA(3) }

func (s *LiveSeries) VolumeTotal(n int) *LiveIndicator { return s.Volume().RunningTotal(n) }

func (s *LiveSeries) ChaikinMoneyFlow(n int) *LiveIndicator {
	flow := s.CloseLocationValue().Mul(s.Volume()).RunningTotal(n)
	return flow.Div(s.VolumeTotal(n))
}

func (s *LiveSeries) ChaikinOscillator(short, long int) *LiveIndicator {
	return s.AccumulationDistribution().MACD(short, long)
}

func (s *LiveSeries) ForceIndex(n int) *LiveIndicator {
	checkPeriod(n)
	closePrice := s.Close()
	closePrice.requireLookback(1)
	raw := s.indicator(1, false, func(i int, _ num.Num) num.Num {
		if i <= s.removed {
			return closePrice.value(i).FromFloat(0)
		}
		return closePrice.value(i).Sub(closePrice.value(i - 1)).Mul(s.bars[i-s.removed].Volume)
	})
	filtered := raw.EMA(n)
	warm := 1 + n
	return liveMaskedBefore(filtered, warm)
}

func (s *LiveSeries) MoneyFlowIndex(n int) *LiveIndicator {
	checkPeriod(n)
	price := s.TypicalPrice()
	price.requireLookback(1)
	return s.indicator(n, false, func(i int, _ num.Num) num.Num {
		if i < n {
			return num.NaN()
		}
		zero := price.value(i).FromFloat(0)
		positive, negative := zero, zero
		for j := max(s.removed+1, i-n+1); j <= i; j++ {
			current, previous := price.value(j), price.value(j-1)
			flow := current.Mul(s.bars[j-s.removed].Volume)
			if previous.Less(current) {
				positive = positive.Add(flow)
			} else if current.Less(previous) {
				negative = negative.Add(flow)
			}
		}
		one := price.value(i).FromFloat(1)
		return relativeStrength(positive.Max(one), negative.Max(one))
	})
}

func (s *LiveSeries) IntradayIntensity() *LiveIndicator {
	return s.indicator(0, false, func(i int, _ num.Num) num.Num {
		j := i - s.removed
		bar := s.bars[j]
		if j == 0 {
			return bar.Close.FromFloat(0)
		}
		return bar.Close.Mul(num.Int(2)).Sub(bar.High.Add(bar.Low)).Div(bar.High.Sub(bar.Low).Mul(bar.Volume))
	})
}

func (s *LiveSeries) ROCV(n int) *LiveIndicator { return s.Volume().ROC(n) }

func (s *LiveSeries) RelativeVolumeStandardDeviation(n int) *LiveIndicator {
	v := s.Volume()
	value := v.Sub(v.SMA(n)).Div(v.StandardDeviation(n, Population))
	warm := v.unstable + n - 1
	return s.indicator(warm, false, func(i int, _ num.Num) num.Num {
		if i < warm {
			return num.NaN()
		}
		return value.value(i)
	})
}

func liveMaskedBefore(x *LiveIndicator, warm int) *LiveIndicator {
	return x.series.indicator(warm, false, func(i int, _ num.Num) num.Num {
		value := x.value(i)
		if i < warm {
			return num.NaN()
		}
		return value
	})
}

func (x *LiveIndicator) TMA(n int) *LiveIndicator {
	value := x.SMA(n).SMA(n)
	return liveMaskedBefore(value, value.unstable)
}
func (x *LiveIndicator) ATMA(n int) *LiveIndicator {
	value := x.SMA(n/2 + 1).SMA((n + 1) / 2)
	return liveMaskedBefore(value, value.unstable)
}
func (x *LiveIndicator) DEMA(n int) *LiveIndicator {
	a := x.EMA(n)
	value := a.Mul(x.MapConstant(num.Int(2))).Sub(a.EMA(n))
	warm := x.unstable + 2*n
	return liveMaskedBefore(value, warm)
}
func (x *LiveIndicator) TEMA(n int) *LiveIndicator {
	a := x.EMA(n)
	b := a.EMA(n)
	value := a.Sub(b).Mul(x.MapConstant(num.Int(3))).Add(b.EMA(n))
	warm := x.unstable + 3*n
	return liveMaskedBefore(value, warm)
}
func (x *LiveIndicator) HMA(n int) *LiveIndicator {
	half, full := x.WMA(n/2), x.WMA(n)
	diff := half.Mul(x.MapConstant(num.Int(2))).Sub(full)
	return diff.WMA(int(math.Sqrt(float64(n))))
}

func (x *LiveIndicator) EWMA(n int, decay float64) *LiveIndicator {
	checkPeriod(n)
	if !(decay > 0 && decay < 1) {
		panic("衰减系数必须在零和一之间")
	}
	x.requireLookback(n - 1)
	return x.series.indicator(x.unstable+n-1, true, func(i int, previous num.Num) num.Num {
		current := x.value(i)
		if previous.IsNaN() {
			start := max(x.series.removed, i-n+1)
			var sum num.Num
			for j := start; j <= i; j++ {
				sum = sum.Add(x.value(j))
			}
			return sum.Div(num.Int(int64(i - start + 1)))
		} else {
			return smoothValue(previous, current, current.FromFloat(1-decay))
		}
	})
}
