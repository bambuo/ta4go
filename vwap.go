package ta

import "github.com/biuware/ta4go/num"

// volumeSums 保存 VWAP 窗口的加权一阶矩和二阶矩。
type volumeSums struct{ weighted, squared, volume num.Num }

func (v *volumeSums) add(price, volume num.Num) {
	v.weighted = v.weighted.Add(price.Mul(volume))
	v.squared = v.squared.Add(price.Mul(price).Mul(volume))
	v.volume = v.volume.Add(volume)
}

func (v volumeSums) stable(previous volumeSums) bool {
	if v.volume.IsZero() || v.volume.Less(num.Num{}) || v.squared.Less(num.Num{}) ||
		v.weighted.Abs().Less(previous.weighted.Abs().Div(cancellationFactor)) ||
		v.volume.Less(previous.volume.Div(cancellationFactor)) ||
		v.squared.Less(previous.squared.Div(cancellationFactor)) {
		return false
	}
	mean := v.weighted.Div(v.volume)
	second := v.squared.Div(v.volume)
	variance := second.Sub(mean.Mul(mean))
	return second.Div(cancellationFactor).Less(variance.Abs())
}

// VWAP 需要完整窗口且总成交量为正。
func (s *Series) VWAP(n int) Indicator {
	return s.TypicalPrice().VolumeWeighted(s.Volume(), n).Mean
}

// WeightedPrice 保存每根对应的窗口起点、加权均价和加权标准差。
type WeightedPrice struct {
	Start                   Values[int]
	Mean, StandardDeviation Indicator
}

func (price Indicator) VolumeWeighted(volume Indicator, n int) WeightedPrice {
	checkPeriod(n)
	warm := max(price.unstable, volume.unstable) + n - 1
	start := price.series.MapValues(warm, func(i int, _ Bar) int { return max(0, i-n+1) })
	w := price.weightedPrice(volume, start)
	w.Mean = indicatorWithOrderedDescriptor(w.Mean, "VWAPIndicator", []ComponentParameter{{"barCount", n}}, price.serializationChild(), volume.serializationChild())
	w.StandardDeviation = indicatorWithOrderedDescriptor(w.StandardDeviation, "VWAPStandardDeviationIndicator", nil, w.Mean.serializationChild())
	return w
}

func (s *Series) AnchoredVWAP(anchor int) WeightedPrice {
	return s.TypicalPrice().AnchoredVWAP(s.Volume(), anchor, Values[bool]{})
}

// AnchoredVWAP 从指定索引累积，每次信号为真时重置到当前索引。零值信号表示固定锚点。
func (price Indicator) AnchoredVWAP(volume Indicator, anchor int, signal Values[bool]) WeightedPrice {
	if signal.series != nil && signal.series != price.series {
		panic("锚点信号与价格必须来自同一序列")
	}
	anchor = max(0, anchor)
	start := price.series.MapValues(max(price.unstable, volume.unstable, signal.unstable), func(i int, _ Bar) int {
		if signal.series != nil && signal.Value(i) {
			anchor = max(anchor, i)
		}
		return anchor
	})
	w := price.weightedPrice(volume, start)
	if signal.series == nil {
		w.Mean = indicatorWithOrderedDescriptor(w.Mean, "AnchoredVWAPIndicator",
			[]ComponentParameter{{"defaultAnchorIndex", anchor}}, price.serializationChild(), volume.serializationChild())
		w.StandardDeviation = indicatorWithOrderedDescriptor(w.StandardDeviation, "VWAPStandardDeviationIndicator", nil, w.Mean.serializationChild())
	}
	return w
}

func (price Indicator) weightedPrice(volume Indicator, start Values[int]) WeightedPrice {
	if price.series != volume.series {
		panic("价格和成交量必须来自同一序列")
	}
	var sums volumeSums
	updates, previousStart := 0, -1
	series := price.series
	deviation := make([]num.Num, series.Len())
	mean := series.Map(start.unstable, func(i int, _ Bar) num.Num {
		deviation[i] = num.NaN()
		left := start.Value(i)
		if i < start.unstable || left > i {
			return num.NaN()
		}
		p, v := price.Value(i), volume.Value(i)
		valid := func(p, v num.Num) bool { return !p.IsNaN() && !v.IsNaN() && !v.Less(num.Int(0)) }
		advanced := false
		if previousStart >= 0 && left <= previousStart+1 && rollingSupported(p) && updates < i-left+1 && valid(p, v) {
			previous := sums
			if left > previousStart {
				sums.add(price.Value(previousStart), volume.Value(previousStart).Negate())
			} else {
				// 锚点未变时只追加，不发生移出旧数据产生的消减。
				previous = volumeSums{}
			}
			if !v.IsZero() {
				sums.add(p, v)
			}
			if sums.stable(previous) {
				updates++
				advanced = true
			}
		}
		if !advanced {
			previousStart = -1
			updates = 0
			sums = volumeSums{}
			for j := left; j <= i; j++ {
				p, v := price.Value(j), volume.Value(j)
				if !valid(p, v) {
					return num.NaN()
				}
				if !v.IsZero() {
					sums.add(p, v)
				}
			}
			if sums.volume.IsZero() {
				return num.NaN()
			}
		}
		previousStart = left
		value := sums.weighted.Div(sums.volume)
		variance := sums.squared.Div(sums.volume).Sub(value.Mul(value))
		if variance.Less(num.Int(0)) {
			variance = value.FromFloat(0)
		}
		deviation[i] = variance.Sqrt()
		return value
	})
	return WeightedPrice{start, mean, Indicator{series: series, values: deviation, unstable: start.unstable}}
}

func (w WeightedPrice) Deviation(price Indicator) Indicator {
	if price.series != w.Mean.series {
		panic("偏差价格和均价必须来自同一序列")
	}
	result := price.series.afterWarmup(max(price.unstable, w.Mean.unstable), func(i int) num.Num { return price.Value(i).Sub(w.Mean.Value(i)) })
	return indicatorWithOrderedDescriptor(result, "VWAPDeviationIndicator", nil, price.serializationChild(), w.Mean.serializationChild())
}

func (w WeightedPrice) ZScore(price Indicator) Indicator {
	dev := w.Deviation(price)
	result := price.series.afterWarmup(dev.unstable, func(i int) num.Num { return dev.Value(i).Div(w.StandardDeviation.Value(i)) })
	return indicatorWithOrderedDescriptor(result, "VWAPZScoreIndicator", nil, dev.serializationChild(), w.StandardDeviation.serializationChild())
}

func (w WeightedPrice) Bands(multiplier num.Num) Channel {
	channel := w.Mean.channel(w.StandardDeviation, multiplier)
	parameters := []ComponentParameter{{"multiplier", descriptorNumberText(multiplier)}, {"bandType", "LOWER"}}
	channel.Lower = indicatorWithOrderedDescriptor(channel.Lower, "VWAPBandIndicator", parameters, w.Mean.serializationChild(), w.StandardDeviation.serializationChild())
	parameters[1].Value = "UPPER"
	channel.Upper = indicatorWithOrderedDescriptor(channel.Upper, "VWAPBandIndicator", parameters, w.Mean.serializationChild(), w.StandardDeviation.serializationChild())
	return channel
}
