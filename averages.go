package ta

import (
	"github.com/biuware/ta4go/num"
)

func checkPeriod(n int) {
	if n <= 0 {
		panic("周期必须为正数")
	}
}

func larger(x, y num.Num) num.Num {
	if x.Less(y) {
		return y
	}
	return x
}

// SMA 在预热期间使用已有的部分窗口。
func (x Indicator) SMA(n int) Indicator {
	out := x.smaFrom(n, 0)
	out.replay = func(first int) []num.Num { return x.smaFrom(n, first).values }
	return indicatorWithDescriptor(out, x, "SMAIndicator", map[string]any{"barCount": n})
}

func (x Indicator) smaFrom(n, first int) Indicator {
	total := x.runningTotalFrom(n, first)
	return x.series.Map(total.unstable, func(i int, _ Bar) num.Num {
		return total.Value(i).Div(num.Int(int64(min(n, i+1))))
	})
}

var cancellationFactor = num.Int(100_000_000)

// 移除旧值或加入新值时若损失八位以上有效数字，改为重算窗口。
func losesPrecision(sum, outgoing, retained, current, next num.Num) bool {
	return retained.Abs().Less(larger(outgoing.Abs(), sum.Abs()).Div(cancellationFactor)) ||
		next.Abs().Less(larger(current.Abs(), retained.Abs()).Div(cancellationFactor))
}

// RunningTotal 定期重算窗口总和，遇到大数相减导致的精度损失时也会重算，
// 与 RunningTotalIndicator 的顺序读取逻辑保持一致。
func (x Indicator) RunningTotal(n int) Indicator {
	out := x.runningTotalFrom(n, 0)
	out.replay = func(first int) []num.Num { return x.runningTotalFrom(n, first).values }
	return indicatorWithDescriptor(out, x, "RunningTotalIndicator", map[string]any{"barCount": n})
}

// 部分组合指标在预热结束后才首次读取窗口。重算周期必须从首次读取开始。
func (x Indicator) runningTotalFrom(n, first int) Indicator {
	checkPeriod(n)
	unstable := x.unstable + n - 1
	var sum num.Num
	updates := 0

	return x.series.Map(unstable, func(i int, _ Bar) num.Num {
		if i < first {
			return num.NaN()
		}
		current := x.Value(i)
		start := max(0, i-n+1)
		if !rollingSupported(current) && i > first && !sum.IsNaN() {
			sum = sum.Add(current)
			if i >= n {
				sum = sum.Sub(x.Value(i - n))
			}
			return sum
		}
		rebuild := i == first || updates >= n || sum.IsNaN() || n == 1
		if !rebuild && i >= n {
			outgoing := x.Value(i - n)
			retained := sum.Sub(outgoing)
			next := retained.Add(current)
			rebuild = outgoing.IsNaN() || losesPrecision(sum, outgoing, retained, current, next)
			sum = next
		} else if !rebuild {
			sum = sum.Add(current)
		}
		if rebuild {
			sum = num.Num{}
			for _, v := range x.values[start : i+1] {
				sum = sum.Add(v)
			}
			updates = 0
		} else {
			updates++
		}
		return sum
	})
}

// EMA 和 MMA 先将浮点平滑系数按最短可往返的十进制表示转换，再做十进制运算。
func (x Indicator) EMA(n int) Indicator {
	return indicatorWithDescriptor(x.smooth(n, 2/(float64(n)+1)), x, "EMAIndicator", map[string]any{"barCount": n})
}

func (x Indicator) MMA(n int) Indicator {
	return indicatorWithDescriptor(x.smooth(n, 1/float64(n)), x, "MMAIndicator", map[string]any{"barCount": n})
}

// 仅双精度浮点或有效数字不少于 16 位的值支持滚动累加。
func rollingSupported(v num.Num) bool { return v.IsDouble() || v.Precision() >= 16 }

func smoothValue(prev, current, multiplier num.Num) num.Num {
	if prev.IsNaN() {
		return current
	}
	return prev.Add(current.Sub(prev).Mul(multiplier))
}

func (x Indicator) smooth(n int, weight float64) Indicator {
	checkPeriod(n)
	var multiplier num.Num
	prev := num.NaN()
	return x.series.Map(n, func(i int, _ Bar) num.Num {
		if i < n {
			return num.NaN()
		}
		current := x.Value(i)
		if prev.IsNaN() {
			multiplier = current.FromFloat(weight)
		}
		prev = smoothValue(prev, current, multiplier)
		return prev
	})
}

func (x Indicator) MACD(short, long int) Indicator {
	if short > long {
		panic("短周期不能大于长周期")
	}
	a, b := x.EMA(short), x.EMA(long)
	result := x.series.Map(x.unstable+long, func(i int, _ Bar) num.Num { return a.Value(i).Sub(b.Value(i)) })
	return indicatorWithOrderedDescriptor(result, "MACDIndicator", []ComponentParameter{{"shortBarCount", short}, {"longBarCount", long}}, x.serializationChild())
}

// WMA 以每次重算时的首个价格为基准，跟踪加权差值。
func (x Indicator) WMA(n int) Indicator {
	return indicatorWithDescriptor(x.weighted(n, false), x, "WMAIndicator", map[string]any{"barCount": n})
}

// LWMA 与 WMA 使用相同的权重，重算时从窗口最早的值开始累加。
func (x Indicator) LWMA(n int) Indicator {
	return indicatorWithDescriptor(x.weighted(n, true), x, "LWMAIndicator", map[string]any{"barCount": n})
}

func (x Indicator) weighted(n int, ascending bool) Indicator {
	return x.weightedFrom(n, ascending, x.unstable)
}

// weightedFrom 从指定的首次读取位置建立滑动状态，用于延迟读取的组合指标。
func (x Indicator) weightedFrom(n int, ascending bool, first int) Indicator {
	checkPeriod(n)
	unstable := x.unstable + n - 1
	var anchor, offsets, weighted, peak num.Num
	updates := n
	weight := num.Int(int64(n))
	denominator := num.Int(int64(n) * (int64(n) + 1) / 2)
	return x.series.Map(unstable, func(i int, _ Bar) num.Num {
		if i < unstable {
			return num.NaN()
		}
		if i < first {
			return num.NaN()
		}
		current := x.Value(i)
		if rollingSupported(current) && updates < n && n > 1 && (ascending || n <= 46340) {
			added := current.Sub(anchor)
			weighted = weighted.Sub(offsets).Add(added.Mul(weight))
			offsets = offsets.Sub(x.Value(i - n).Sub(anchor)).Add(added)
			peak = larger(peak, current.Abs())
			result := anchor.Add(weighted.Div(denominator))
			if !result.IsNaN() && !result.Abs().Mul(cancellationFactor).Less(peak) {
				updates++
				return result
			}
		}
		anchor = x.Value(i - n + 1)
		offsets, weighted, peak = num.Num{}, num.Num{}, num.Num{}
		var sum num.Num
		for j := range n {
			offset := j
			if ascending {
				offset = n - j - 1
			}
			v := x.Value(i - offset)
			w := num.Int(int64(n - offset))
			sum = sum.Add(w.Mul(v))
			delta := v.Sub(anchor)
			offsets = offsets.Add(delta)
			weighted = weighted.Add(delta.Mul(w))
			peak = larger(peak, v.Abs())
		}
		updates = 0
		return sum.Div(denominator)
	})
}
