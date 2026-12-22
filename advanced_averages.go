package ta

import (
	"math"

	"github.com/biuware/ta4go/num"
)

// 完整窗口类指标在预热结束前不输出部分结果。
func (s *Series) afterWarmup(warm int, f func(int) num.Num) Indicator {
	return s.Map(warm, func(i int, _ Bar) num.Num {
		if i < warm {
			return num.NaN()
		}
		return f(i)
	})
}

func (x Indicator) TMA(n int) Indicator {
	avg := x.SMA(n).SMA(n)
	return indicatorWithDescriptor(x.series.afterWarmup(avg.unstable, avg.Value), x, "TMAIndicator", map[string]any{"barCount": n})
}

func (x Indicator) ATMA(n int) Indicator {
	checkPeriod(n)
	avg := x.SMA(n/2 + 1).SMA((n + 1) / 2)
	return indicatorWithDescriptor(x.series.afterWarmup(avg.unstable, avg.Value), x, "ATMAIndicator", map[string]any{"barCount": n})
}

// DMA 对负位移最多取到倒数第二根的均值。
func (x Indicator) DMA(n, displacement int) Indicator {
	avg := x.SMA(n)
	result := x.series.afterWarmup(max(0, avg.unstable+displacement), func(i int) num.Num {
		return avg.Value(max(0, min(i-displacement, x.series.Len()-2)))
	})
	return indicatorWithOrderedDescriptor(result, "DMAIndicator", []ComponentParameter{{"barCount", n}, {"displacement", displacement}, {"unstableBars", max(0, avg.unstable+displacement)}}, x.serializationChild())
}

func (x Indicator) EDMA(n, displacement int) Indicator {
	avg := x.EMA(n)
	result := x.series.afterWarmup(max(0, x.unstable+n+displacement), func(i int) num.Num {
		j := max(0, i-displacement)
		if j >= x.series.Len() {
			return num.NaN()
		}
		return avg.Value(j)
	})
	return indicatorWithOrderedDescriptor(result, "EDMAIndicator", []ComponentParameter{{"barCount", n}, {"displacement", displacement}}, x.serializationChild())
}

func (x Indicator) DEMA(n int) Indicator {
	a := x.EMA(n)
	b := a.EMA(n)
	result := x.series.afterWarmup(x.unstable+2*n, func(i int) num.Num { return a.Value(i).Mul(num.Int(2)).Sub(b.Value(i)) })
	two := num.Int(2)
	if len(x.values) > 0 {
		two = x.Value(0).FromFloat(2)
	}
	return indicatorWithOrderedDescriptor(result, "DoubleEMAIndicator", []ComponentParameter{{"two", descriptorNumberText(two)}, {"barCount", n}, {"unstableBars", x.unstable + 2*n}}, x.serializationChild())
}

func (x Indicator) TEMA(n int) Indicator {
	a := x.EMA(n)
	b := a.EMA(n)
	c := b.EMA(n)
	result := x.series.afterWarmup(x.unstable+3*n, func(i int) num.Num { return a.Value(i).Sub(b.Value(i)).Mul(num.Int(3)).Add(c.Value(i)) })
	return indicatorWithOrderedDescriptor(result, "TripleEMAIndicator", []ComponentParameter{{"barCount", n}, {"unstableBars", x.unstable + 3*n}}, x.serializationChild())
}

func (x Indicator) HMA(n int) Indicator {
	half, full := x.WMA(n/2), x.WMA(n)
	diff := x.series.Map(full.unstable, func(i int, _ Bar) num.Num { return half.Value(i).Mul(num.Int(2)).Sub(full.Value(i)) })
	return indicatorWithDescriptor(diff.WMA(int(math.Sqrt(float64(n)))), x, "HMAIndicator", map[string]any{"barCount": n})
}

// EWMA 以首个完整窗口的均值初始化，遇到缺失值后重新预热。
func (x Indicator) EWMA(n int, decay float64) Indicator {
	checkPeriod(n)
	if !(decay > 0 && decay < 1) {
		panic("衰减系数必须在零和一之间")
	}
	prev := num.NaN()
	result := x.series.afterWarmup(x.unstable+n-1, func(i int) num.Num {
		v := x.Value(i)
		if prev.IsNaN() {
			var sum num.Num
			for _, y := range x.values[i-n+1 : i+1] {
				sum = sum.Add(y)
			}
			prev = sum.Div(num.Int(int64(n)))
		} else {
			prev = smoothValue(prev, v, v.FromFloat(1-decay))
		}
		return prev
	})
	// EWMA 描述符注册两个相同的指标子组件，且不包含衰减参数。
	return indicatorWithOrderedDescriptor(result, "EWMAIndicator", []ComponentParameter{{"barCount", n}}, x.serializationChild(), x.serializationChild())
}

func (x Indicator) SMMA(n int) Indicator {
	checkPeriod(n)
	var prev num.Num
	result := x.series.Map(x.unstable+n, func(i int, _ Bar) num.Num {
		if i == 0 {
			prev = x.Value(i)
		} else {
			prev = prev.Mul(num.Int(int64(n - 1))).Add(x.Value(i)).Div(num.Int(int64(n)))
		}
		return prev
	})
	return indicatorWithDescriptor(result, x, "SMMAIndicator", map[string]any{"barCount": n})
}

// WildersMA 用首价补足初始窗口。
func (x Indicator) WildersMA(n int) Indicator {
	total := x.RunningTotal(n)
	var prev num.Num
	result := x.series.Map(x.unstable+2*n, func(i int, _ Bar) num.Num {
		v := x.Value(i)
		if i == 0 {
			prev = v
		} else if i < n {
			prev = total.Value(i).Add(x.Value(0).Mul(num.Int(int64(n - i - 1)))).Div(num.Int(int64(n)))
		} else {
			k := v.FromFloat(1).Div(num.Int(int64(n)))
			prev = v.Mul(k).Add(prev.Mul(num.Int(1).Sub(k)))
		}
		return prev
	})
	return indicatorWithDescriptor(result, x, "WildersMAIndicator", map[string]any{"barCount": n})
}

func (x Indicator) ZLEMA(n int) Indicator {
	avg := x.SMA(n)
	var prev num.Num
	result := x.series.Map(x.unstable+n, func(i int, _ Bar) num.Num {
		v := x.Value(i)
		if i == 0 {
			prev = v
		} else if i+1 < n {
			prev = avg.Value(i)
		} else {
			k := v.FromFloat(2).Div(num.Int(int64(n + 1)))
			prev = k.Mul(v.Mul(num.Int(2)).Sub(x.Value(i - (n-1)/2))).Add(num.Int(1).Sub(k).Mul(prev))
		}
		return prev
	})
	k, two, lag := num.Int(0), num.Int(2), (n-1)/2
	if len(x.values) > 0 {
		v := x.Value(0)
		k = v.FromFloat(2).Div(num.Int(int64(n + 1)))
		two = v.FromFloat(2)
	}
	return indicatorWithOrderedDescriptor(result, "ZLEMAIndicator", []ComponentParameter{{"barCount", n}, {"two", descriptorNumberText(two)}, {"k", descriptorNumberText(k)}, {"lag", lag}}, x.serializationChild())
}

func (x Indicator) KAMA(n, fast, slow int) Indicator {
	checkPeriod(fast)
	checkPeriod(slow)
	delta := x.series.Map(x.unstable+1, func(i int, _ Bar) num.Num {
		if i == 0 {
			return num.Int(0)
		}
		return x.Value(i).Sub(x.Value(i - 1)).Abs()
	})
	volatility := delta.RunningTotal(n)
	var prev num.Num
	result := x.series.Map(x.unstable+n, func(i int, _ Bar) num.Num {
		v := x.Value(i)
		if i < n {
			prev = v
			return v
		}
		total := volatility.Value(i)
		if !rollingSupported(v) || n == 1 {
			total = num.Int(0)
			for _, d := range delta.values[i-n+1 : i+1] {
				total = total.Add(d)
			}
		}
		er := v.Sub(x.Value(i - n)).Abs().Div(total)
		a, b := v.FromFloat(2).Div(num.Int(int64(fast+1))), v.FromFloat(2).Div(num.Int(int64(slow+1)))
		rate := er.Mul(a.Sub(b)).Add(b).PowInt(2)
		prev = prev.Add(rate.Mul(v.Sub(prev)))
		return prev
	})
	fastest, slowest := num.Int(0), num.Int(0)
	if len(x.values) > 0 {
		v := x.Value(0)
		fastest = v.FromFloat(2).Div(num.Int(int64(fast + 1)))
		slowest = v.FromFloat(2).Div(num.Int(int64(slow + 1)))
	}
	return indicatorWithOrderedDescriptor(result, "KAMAIndicator", []ComponentParameter{
		{"barCountEffectiveRatio", n}, {"fastest", descriptorNumberText(fastest)}, {"slowest", descriptorNumberText(slowest)}, {"unstableBars", x.unstable + n},
	}, x.serializationChild())
}

func (x Indicator) VIDYA(cmoPeriod, n int) Indicator {
	checkPeriod(n)
	cmo := x.CMO(cmoPeriod)
	prev := num.NaN()
	result := x.series.Map(cmo.unstable, func(i int, _ Bar) num.Num {
		v := x.Value(i)
		k := v.FromFloat(2).Div(num.Int(int64(n + 1)))
		prev = smoothValue(prev, v, cmo.Value(i).Abs().Div(hundred).Mul(k))
		return prev
	})
	return indicatorWithOrderedDescriptor(result, "VIDYAIndicator", []ComponentParameter{{"cmoPeriod", cmoPeriod}, {"vidyaPeriod", n}}, x.serializationChild())
}

func (x Indicator) McGinleyMA(n int) Indicator {
	checkPeriod(n)
	var prev num.Num
	result := x.series.Map(x.unstable+n, func(i int, _ Bar) num.Num {
		v := x.Value(i)
		if i == 0 {
			prev = v
		} else {
			speed := v.Div(prev).PowInt(4).Mul(num.Int(int64(n)))
			prev = prev.Add(v.Sub(prev).Div(speed))
		}
		return prev
	})
	return indicatorWithDescriptor(result, x, "MCGinleyMAIndicator", map[string]any{"barCount": n})
}

// JMA 将相位限制在正负一百之间，并按时间顺序更新三层滤波状态。
func (x Indicator) JMA(n int, phase, power float64) Indicator {
	checkPeriod(n)
	var prev, e0, e1, e2, alpha, beta, ratio num.Num
	one := num.Int(1)
	result := x.series.Map(x.unstable+n, func(i int, _ Bar) num.Num {
		v := x.Value(i)
		if i == 0 {
			scaled := v.FromFloat(.45).Mul(num.Int(int64(n - 1)))
			beta = scaled.Div(scaled.Add(num.Int(2)))
			ratio = v.FromFloat(min(100, max(-100, phase))).Div(hundred).Add(v.FromFloat(1.5))
			alpha = beta.Pow(v.FromFloat(max(1, power)))
			prev, e0 = v, v
			return prev
		}
		e0 = v.Mul(one.Sub(alpha)).Add(e0.Mul(alpha))
		e1 = v.Sub(e0).Mul(one.Sub(beta)).Add(e1.Mul(beta))
		e2 = e0.Add(ratio.Mul(e1)).Sub(prev).Mul(one.Sub(alpha).PowInt(2)).Add(e2.Mul(alpha.PowInt(2)))
		prev = prev.Add(e2)
		return prev
	})
	prototype := num.Int(0)
	if len(x.values) > 0 {
		prototype = x.Value(0)
	}
	return indicatorWithOrderedDescriptor(result, "JMAIndicator", []ComponentParameter{
		{"barCount", n}, {"phase", descriptorNumberText(prototype.FromFloat(phase))}, {"power", descriptorNumberText(prototype.FromFloat(power))},
	}, x.serializationChild())
}

func (s *Series) KiJunV2(n int) Indicator {
	h, l := s.High().Highest(n), s.Low().Lowest(n)
	result := s.afterWarmup(max(h.unstable, l.unstable), func(i int) num.Num { return h.Value(i).Add(l.Value(i)).Div(num.Int(2)) })
	return indicatorWithOrderedDescriptor(result, "KiJunV2Indicator", []ComponentParameter{{"barCount", n}}, ComponentDescriptorTypeOnly("HighPriceIndicator"), ComponentDescriptorTypeOnly("LowPriceIndicator"))
}

func (x Indicator) VWMA(n int) Indicator {
	volume := x.series.Volume()
	return indicatorWithOrderedDescriptor(x.VWMAWith(volume, n, Indicator.SMA), "VWMAIndicator", []ComponentParameter{{"barCount", n}}, x.serializationChild(), volume.serializationChild())
}

// VWMAWith 对价量积和成交量使用同一种均线。
func (x Indicator) VWMAWith(volume Indicator, n int, average func(Indicator, int) Indicator) Indicator {
	checkPeriod(n)
	if x.series != volume.series || average == nil {
		panic("价量必须来自同一序列且均线函数不能为空")
	}
	warm := max(x.unstable, volume.unstable)
	product := x.series.Map(warm, func(i int, _ Bar) num.Num { return x.Value(i).Mul(volume.Value(i)) })
	a, b := average(product, n), average(volume, n)
	if a.series != x.series || b.series != x.series {
		panic("均线结果必须与价格来自同一序列")
	}
	return x.series.afterWarmup(max(warm, a.unstable, b.unstable), func(i int) num.Num { return a.Value(i).Div(b.Value(i)) })
}
