package ta

import "github.com/biuware/ta4go/num"

type Aroon struct{ Up, Down, Oscillator Indicator }

func (s *Series) Aroon(n int) Aroon {
	up, down := s.High().AroonUp(n), s.Low().AroonDown(n)
	oscillator := indicatorWithOrderedDescriptor(s.Map(n, func(i int, _ Bar) num.Num { return up.Value(i).Sub(down.Value(i)) }),
		"AroonOscillatorIndicator", []ComponentParameter{{"barCount", n}})
	return Aroon{up, down, oscillator}
}

func (x Indicator) AroonUp(n int) Indicator   { return x.aroon(n, true) }
func (x Indicator) AroonDown(n int) Indicator { return x.aroon(n, false) }

// 阿隆回溯包含当前点在内的 n+1 根，极值相同时取最近的一根。
func (x Indicator) aroon(n int, high bool) Indicator {
	checkPeriod(n)
	result := x.extremeWith(n+1, high, func(i, best int) num.Num {
		bar := x.series.Bar(i)
		if high && bar.High.IsNaN() || !high && bar.Low.IsNaN() {
			return num.NaN()
		}
		age := min(i-max(0, best), n)
		return x.Value(i).FromFloat(float64(n - age)).Div(num.Int(int64(n))).Mul(hundred)
	})
	typeName := "AroonDownIndicator"
	if high {
		typeName = "AroonUpIndicator"
	}
	return indicatorWithOrderedDescriptor(result, typeName, []ComponentParameter{{"barCount", n}}, x.serializationChild())
}

type Channel struct{ Lower, Middle, Upper Indicator }

func midpoint(a, b Indicator) Indicator {
	return a.series.Map(max(a.unstable, b.unstable), func(i int, _ Bar) num.Num { return a.Value(i).Add(b.Value(i)).Div(num.Int(2)) })
}

func (s *Series) Donchian(n int) Channel {
	low, high := s.Low().Lowest(n), s.High().Highest(n)
	low = indicatorWithOrderedDescriptor(low, "DonchianChannelLowerIndicator", []ComponentParameter{{"barCount", n}})
	high = indicatorWithOrderedDescriptor(high, "DonchianChannelUpperIndicator", []ComponentParameter{{"barCount", n}})
	middle := indicatorWithOrderedDescriptor(midpoint(low, high), "DonchianChannelMiddleIndicator", []ComponentParameter{{"barCount", n}})
	return Channel{low, middle, high}
}

// Keltner 默认以典型价格的指数均线为中轨。
func (s *Series) Keltner(n, atrPeriod int, ratio num.Num) Channel {
	return s.TypicalPrice().Keltner(n, atrPeriod, ratio)
}

func (x Indicator) Keltner(n, atrPeriod int, ratio num.Num) Channel {
	ema, atr := x.EMA(n), x.series.ATR(atrPeriod)
	mid := x.series.afterWarmup(x.unstable+n, ema.Value)
	mid = indicatorWithOrderedDescriptor(mid, "KeltnerChannelMiddleIndicator", []ComponentParameter{{"barCount", n}}, x.serializationChild())
	channel := mid.channel(atr, ratio)
	parameters := []ComponentParameter{{"atrBarCount", atrPeriod}, {"ratio", descriptorNumberText(ratio)}}
	channel.Upper = indicatorWithOrderedDescriptor(channel.Upper, "KeltnerChannelUpperIndicator", parameters, mid.serializationChild())
	channel.Lower = indicatorWithOrderedDescriptor(channel.Lower, "KeltnerChannelLowerIndicator", parameters, mid.serializationChild())
	return channel
}

func (mid Indicator) channel(width Indicator, ratio num.Num) Channel {
	warm := max(mid.unstable, width.unstable)
	band := func(scale num.Num) Indicator {
		return mid.series.afterWarmup(warm, func(i int) num.Num { return mid.Value(i).Add(scale.Mul(width.Value(i))) })
	}
	return Channel{band(ratio.Negate()), mid, band(ratio)}
}

// Ichimoku 保存转换线、基准线、两条先行线和迟行线。
// Chikou 在索引 i 使用 i+延迟 的收盘价，仅供历史绘图，不能直接作为当时的交易信号。
type Ichimoku struct{ Tenkan, Kijun, SenkouA, SenkouB, Chikou Indicator }

func (s *Series) Ichimoku() Ichimoku { return s.IchimokuWith(9, 26, 52, 26, 26) }

// NewIchimokuLineIndicator 创建指定周期的一目均衡线中点指标。
func NewIchimokuLineIndicator(series *Series, barCount ...int) IchimokuLineIndicator {
	count := 9
	if len(barCount) > 1 {
		panic("一目均衡线周期最多指定一次")
	}
	if len(barCount) == 1 {
		count = barCount[0]
	}
	checkPeriod(count)
	return indicatorWithOrderedDescriptor(series.Donchian(count).Middle, "IchimokuLineIndicator", []ComponentParameter{{"barCount", count}})
}

func (s *Series) IchimokuWith(conversion, base, span, offset, delay int) Ichimoku {
	checkPeriod(offset)
	if delay < 0 {
		panic("迟行线延迟不能为负")
	}
	ten, kij := s.Donchian(conversion).Middle, s.Donchian(base).Middle
	forward := func(x Indicator) Indicator {
		return s.Map(x.unstable+offset-1, func(i int, _ Bar) num.Num {
			j := i - offset + 1
			if j < 0 {
				return num.NaN()
			}
			return x.Value(j)
		})
	}
	chikou := s.Map(0, func(i int, _ Bar) num.Num {
		if delay >= s.Len()-i {
			return num.NaN()
		}
		return s.Bar(i + delay).Close
	})
	ten = indicatorWithOrderedDescriptor(ten, "IchimokuTenkanSenIndicator", []ComponentParameter{{"barCount", conversion}})
	kij = indicatorWithOrderedDescriptor(kij, "IchimokuKijunSenIndicator", []ComponentParameter{{"barCount", base}})
	senkouA := indicatorWithOrderedDescriptor(forward(midpoint(ten, kij)), "IchimokuSenkouSpanAIndicator",
		[]ComponentParameter{{"offset", offset}}, ten.serializationChild(), kij.serializationChild())
	senkouB := indicatorWithOrderedDescriptor(forward(s.Donchian(span).Middle), "IchimokuSenkouSpanBIndicator",
		[]ComponentParameter{{"barCount", span}, {"offset", offset}})
	chikou = indicatorWithOrderedDescriptor(chikou, "IchimokuChikouSpanIndicator", []ComponentParameter{{"timeDelay", delay}})
	return Ichimoku{ten, kij, senkouA, senkouB, chikou}
}
