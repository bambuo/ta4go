package ta

import "github.com/biuware/ta4go/num"

func (x Indicator) transform(f func(num.Num) num.Num) Indicator {
	return x.series.Map(x.unstable, func(i int, _ Bar) num.Num { return f(x.Value(i)) })
}

func (x Indicator) Difference() Indicator {
	result := x.series.afterWarmup(x.unstable+1, func(i int) num.Num { return x.Value(i).Sub(x.Value(i - 1)) })
	return indicatorWithOrderedDescriptor(result, "DifferenceIndicator", nil, x.serializationChild())
}

func (x Indicator) invertedRank(n int) Indicator {
	return x.PercentRank(n).transform(func(v num.Num) num.Num { return hundred.Sub(v) })
}

func meanOf(first Indicator, rest ...Indicator) Indicator {
	warm := first.unstable
	for _, line := range rest {
		if line.series != first.series {
			panic("求均值的指标必须来自相同行情")
		}
		warm = max(warm, line.unstable)
	}
	count := num.Int(int64(1 + len(rest)))
	return first.series.Map(warm, func(i int, _ Bar) num.Num {
		sum := first.Value(i)
		for _, line := range rest {
			sum = sum.Add(line.Value(i))
		}
		return sum.Div(count)
	})
}

// StretchZScore 用价格相对参考线的偏差除以偏差的总体标准差。
func (x Indicator) StretchZScore(reference Indicator, n int) Indicator {
	diff := x.combine(reference, num.Num.Sub)
	warm := diff.unstable + n - 1
	variance := diff.varianceFrom(n, Population, warm)
	result := x.series.afterWarmup(warm, func(i int) num.Num { return diff.Value(i).Div(variance.Value(i).Sqrt()) })
	return indicatorWithOrderedDescriptor(result, "StretchZScoreIndicator", []ComponentParameter{{"barCount", n}}, x.serializationChild(), reference.serializationChild())
}

type Compression struct{ ATR, Bollinger, Donchian, Value Indicator }

func (s *Series) Compression(period, rank int) Compression {
	c := s.Close()
	atr := s.ATR(period).combine(c, func(a, v num.Num) num.Num { return a.Div(v).Mul(hundred) })
	width := c.Bollinger(period, num.Int(2)).Width
	d := s.Donchian(period)
	donchian := s.Map(d.Middle.unstable, func(i int, _ Bar) num.Num {
		return d.Upper.Value(i).Sub(d.Lower.Value(i)).Div(d.Middle.Value(i)).Mul(hundred)
	})
	compression := NewCompression(atr, width, donchian, rank)
	compression.Value.component = compressionDescriptor(s, period, rank)
	return compression
}

func NewCompression(atrPercent, bollingerWidth, donchianWidth Indicator, rank int) Compression {
	a, b, c := atrPercent.invertedRank(rank), bollingerWidth.invertedRank(rank), donchianWidth.invertedRank(rank)
	return Compression{a, b, c, meanOf(a, b, c)}
}

type TrendScore struct{ Alignment, Histogram, ADXStrength, ADXChange, Value Indicator }

func (s *Series) TrendScore(fast, slow, signal, adx, rank int) TrendScore {
	closeNumeric := NumericClosePrice(s)
	alignment := closeNumeric.EMA(fast).Minus(closeNumeric.EMA(slow)).DividedBy(closeNumeric).MultipliedBy(100).Indicator
	closePrice := s.Close()
	macdLine := closePrice.MACD(fast, slow)
	signalLine := OfNumericIndicator(macdLine).EMA(signal)
	histogram := OfNumericIndicator(macdLine).Minus(signalLine).Indicator
	return NewTrendScore(alignment, histogram, s.Directional(adx, adx).ADX, rank)
}

// NewTrendScore 用均线与柱状图的平均方向为两项 ADX 分量赋予符号。
func NewTrendScore(alignment, histogram, adx Indicator, rank int) TrendScore {
	centered := func(x Indicator) Indicator {
		return x.PercentRank(rank).transform(func(v num.Num) num.Num { return v.Sub(num.Int(50)).Div(num.Int(50)) })
	}
	a, b := centered(alignment), centered(histogram)
	direction := meanOf(a, b)
	signed := func(x Indicator) Indicator {
		return centered(x).combine(direction, func(v, d num.Num) num.Num {
			if d.IsNaN() || d.IsZero() {
				return num.NaN()
			}
			if d.Less(num.Int(0)) {
				return v.Abs().Negate()
			}
			return v.Abs()
		})
	}
	strength, change := signed(adx), signed(adx.Difference())
	score := meanOf(a, b, strength, change).transform(func(v num.Num) num.Num { return v.Mul(hundred) })
	score = indicatorWithOrderedDescriptor(score, "TrendScoreIndicator", []ComponentParameter{{"normalizationBarCount", rank}},
		alignment.serializationChild(), histogram.serializationChild(), adx.serializationChild())
	return TrendScore{a, b, strength, change, score}
}

type TrendConclusion struct{ ADXFade, HistogramReversion, PriceRecenter, Compression, Value Indicator }

func (s *Series) TrendConclusion(medium, fast, slow, signal, adx, compression, rank int) TrendConclusion {
	adxIndicator := s.Directional(adx, adx).ADX
	fade := OfNumericIndicator(adxIndicator.Difference()).MultipliedBy(-1).Indicator
	closePrice := s.Close()
	macdLine := closePrice.MACD(fast, slow)
	signalLine := OfNumericIndicator(macdLine).EMA(signal)
	histogram := OfNumericIndicator(macdLine).Minus(signalLine).Abs()
	histogramRank := OfNumericIndicator(histogram.Indicator.PercentRank(rank)).MultipliedBy(-1).Plus(100).Indicator
	closeNumeric := NumericClosePrice(s)
	mediumEma := closeNumeric.EMA(medium)
	stretch := OfNumericIndicator(closeNumeric.Indicator.StretchZScore(mediumEma.Indicator, medium)).Abs()
	stretchRank := OfNumericIndicator(stretch.Indicator.PercentRank(rank)).MultipliedBy(-1).Plus(100).Indicator
	return NewTrendConclusion(fade, histogramRank, stretchRank, s.Compression(compression, rank).Value, rank)
}

func NewTrendConclusion(fade, reversion, recenter, compression Indicator, rank int) TrendConclusion {
	a := fade.PercentRank(rank)
	value := meanOf(a, reversion, recenter, compression)
	value = indicatorWithOrderedDescriptor(value, "TrendConclusionIndicator", []ComponentParameter{{"normalizationBarCount", rank}},
		fade.serializationChild(), reversion.serializationChild(), recenter.serializationChild(), compression.serializationChild())
	return TrendConclusion{a, reversion, recenter, compression, value}
}
