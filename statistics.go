package ta

import "github.com/biuware/ta4go/num"

// SampleType 决定方差的分母。样本方差使用观测数减一。
type SampleType uint8

const (
	Population SampleType = iota
	Sample
)

// moments 在窗口首值附近累计均值和离差平方和，降低较大价格带来的舍入误差。
type moments struct{ anchor, mean, squared num.Num }

func (m *moments) add(v num.Num, count int) {
	offset := v.Sub(m.anchor)
	delta := offset.Sub(m.mean)
	m.mean = m.mean.Add(delta.Div(num.Int(int64(count))))
	m.squared = m.squared.Add(delta.Mul(offset.Sub(m.mean)))
}

func (x Indicator) Variance(n int, kind SampleType) Indicator {
	return indicatorWithOrderedDescriptor(x.varianceFrom(n, kind, 0), "VarianceIndicator", []ComponentParameter{
		{"barCount", n}, {"sampleType", sampleTypeName(kind)},
	}, x.serializationChild())
}

func (x Indicator) varianceFrom(n int, kind SampleType, first int) Indicator {
	checkPeriod(n)
	if kind > Sample {
		panic("未知的方差类型")
	}
	var m moments
	updates := n
	return x.series.Map(x.unstable+n-1, func(i int, _ Bar) num.Num {
		if i < first {
			return num.NaN()
		}
		count := min(i+1, n)
		current := x.Value(i)
		rebuild := updates >= n || !rollingSupported(current) || m.squared.IsNaN() || n == 1
		if !rebuild {
			previous := m.squared
			if i < n {
				m.add(current, count)
			} else {
				added, removed := current.Sub(m.anchor), x.Value(i-n).Sub(m.anchor)
				delta := added.Sub(removed)
				mean := m.mean.Add(delta.Div(num.Int(int64(n))))
				m.squared = m.squared.Add(delta.Mul(added.Sub(mean).Add(removed.Sub(m.mean))))
				m.mean = mean
			}
			updates++
			rebuild = m.squared.IsNaN() || m.squared.Less(previous.Abs().Div(cancellationFactor))
		}
		if rebuild {
			start := i - count + 1
			zero := x.Value(start).FromFloat(0)
			m = moments{anchor: x.Value(start), mean: zero, squared: zero}
			for j := start + 1; j <= i; j++ {
				m.add(x.Value(j), j-start+1)
			}
			updates = 0
		}
		if kind == Sample {
			count--
		}
		if count <= 0 {
			return current.FromFloat(0)
		}
		return m.squared.Div(num.Int(int64(count)))
	})
}

func (x Indicator) StandardDeviation(n int, kind SampleType) Indicator {
	variance := x.Variance(n, kind)
	result := x.series.Map(variance.unstable, func(i int, _ Bar) num.Num { return variance.Value(i).Sqrt() })
	return indicatorWithOrderedDescriptor(result, "StandardDeviationIndicator", []ComponentParameter{
		{"barCount", n}, {"sampleType", sampleTypeName(kind)},
	}, x.serializationChild())
}

func (x Indicator) StandardError(n int, kind SampleType) Indicator {
	sd := x.StandardDeviation(n, kind)
	result := x.series.Map(sd.unstable, func(i int, _ Bar) num.Num {
		count := x.Value(i).FromFloat(float64(min(i+1, n)))
		return sd.Value(i).Div(count.Sqrt())
	})
	parameters := []ComponentParameter{{"barCount", n}, {"sampleType", sampleTypeName(kind)}}
	return indicatorWithOrderedDescriptor(result, "StandardErrorIndicator", parameters, x.serializationChild())
}

func (x Indicator) Sigma(n int, kind SampleType) Indicator {
	mean, sd := x.SMA(n), x.StandardDeviation(n, kind)
	result := x.series.Map(sd.unstable, func(i int, _ Bar) num.Num { return x.Value(i).Sub(mean.Value(i)).Div(sd.Value(i)) })
	return indicatorWithOrderedDescriptor(result, "SigmaIndicator", []ComponentParameter{{"barCount", n}}, x.serializationChild(), mean.serializationChild(), sd.serializationChild())
}

func sampleTypeName(kind SampleType) string {
	if kind == Sample {
		return "SAMPLE"
	}
	return "POPULATION"
}

// ZScore 与总体 Sigma 采用相同的公式，但在预热期返回 NaN。
func (x Indicator) ZScore(n int) Indicator {
	if n < 2 {
		panic("Z 分数窗口至少包含两根 K 线")
	}
	score := x.Sigma(n, Population)
	for i := range min(score.unstable, len(score.values)) {
		score.values[i] = num.NaN()
	}
	mean := x.SMA(n)
	deviation := x.combine(mean, num.Num.Sub)
	deviation.component = indicatorWithOrderedDescriptor(Indicator{}, "BinaryOperationIndicator", []ComponentParameter{{"operation", "MINUS"}}, x.serializationChild(), mean.serializationChild()).component
	std := x.StandardDeviation(n, Population)
	score.component = indicatorWithOrderedDescriptor(Indicator{}, "ZScoreIndicator", nil, deviation.serializationChild(), std.serializationChild()).component
	return score
}

// BollingerBands 共享中轨和标准差，带宽使用百分数，PercentB 使用比值。
type BollingerBands struct{ Middle, Upper, Lower, Width, PercentB Indicator }

func (x Indicator) Bollinger(n int, k num.Num) BollingerBands {
	midRaw := x.SMA(n)
	mid := indicatorWithOrderedDescriptor(midRaw, "BollingerBandsMiddleIndicator", nil, midRaw.serializationChild())
	sd := x.StandardDeviation(n, Population)
	middleDescriptor := mid.serializationChild()
	deviationDescriptor := sd.serializationChild()
	upper := x.series.Map(mid.unstable, func(i int, _ Bar) num.Num { return mid.Value(i).Add(sd.Value(i).Mul(k)) })
	upper = indicatorWithOrderedDescriptor(upper, "BollingerBandsUpperIndicator", []ComponentParameter{{"k", descriptorNumberText(k)}}, middleDescriptor, deviationDescriptor)
	lower := x.series.Map(mid.unstable, func(i int, _ Bar) num.Num { return mid.Value(i).Sub(sd.Value(i).Mul(k)) })
	lower = indicatorWithOrderedDescriptor(lower, "BollingerBandsLowerIndicator", []ComponentParameter{{"k", descriptorNumberText(k)}}, middleDescriptor, deviationDescriptor)
	width := x.series.Map(mid.unstable, func(i int, _ Bar) num.Num { return upper.Value(i).Sub(lower.Value(i)).Div(mid.Value(i)).Mul(hundred) })
	width = indicatorWithOrderedDescriptor(width, "BollingerBandWidthIndicator", nil, upper.serializationChild(), middleDescriptor, lower.serializationChild())
	percent := x.series.Map(mid.unstable, func(i int, _ Bar) num.Num {
		return x.Value(i).Sub(lower.Value(i)).Div(upper.Value(i).Sub(lower.Value(i)))
	})
	percent = indicatorWithOrderedDescriptor(percent, "PercentBIndicator", nil, x.serializationChild(), upper.serializationChild(), lower.serializationChild())
	return BollingerBands{mid, upper, lower, width, percent}
}

// Regression 返回滚动线性回归在当前点的拟合值、斜率和基于绝对索引的截距。
type Regression struct{ Line, Slope, Intercept Indicator }
type coefficients struct{ slope, intercept num.Num }

func (x Indicator) Regression(n int) Regression {
	checkPeriod(n)
	total, weighted := x.RunningTotal(n), x.LWMA(n)
	unstable := x.unstable + max(1, n-1)
	var prefix num.Num
	lines := x.series.MapValues(unstable, func(i int, _ Bar) coefficients {
		count := min(n, i+1)
		start := i - count + 1
		if count < n {
			prefix = prefix.Add(x.Value(i).Mul(num.Int(int64(i + 1))))
		}
		if count < 2 {
			return coefficients{num.NaN(), num.NaN()}
		}
		size := int64(count)
		length := num.Int(size)
		meanX := num.Int(int64(start)).Add(num.Int(size - 1).Div(num.Int(2)))
		if n <= 10000 && i <= 1000000 && rollingSupported(x.Value(i)) {
			sumX := num.Int(size * (size + 1) / 2)
			sumX2 := num.Int(size * (size + 1) * (2*size + 1) / 6)
			sumY, sumXY := total.Value(i), prefix
			if count == n {
				sumXY = weighted.Value(i).Mul(sumX)
			}
			a, b := length.Mul(sumXY), sumX.Mul(sumY)
			numerator := a.Sub(b)
			if larger(a.Abs(), b.Abs()).Div(cancellationFactor).Less(numerator.Abs()) {
				slope := numerator.Div(length.Mul(sumX2).Sub(sumX.Mul(sumX)))
				return coefficients{slope, sumY.Div(length).Sub(slope.Mul(meanX))}
			}
		}
		// 近水平直线需要直接计算中心化的乘积，避免两个相近的大数相减。
		var sum, xx, xy num.Num
		for _, v := range x.values[start : i+1] {
			sum = sum.Add(v)
		}
		meanY := sum.Div(length)
		for j := start; j <= i; j++ {
			dx := num.Int(int64(j)).Sub(meanX)
			xx = xx.Add(dx.Mul(dx))
			xy = xy.Add(dx.Mul(x.Value(j).Sub(meanY)))
		}
		slope := xy.Div(xx)
		return coefficients{slope, meanY.Sub(slope.Mul(meanX))}
	})
	return Regression{
		Line: x.series.Map(unstable, func(i int, _ Bar) num.Num {
			c := lines.Value(i)
			return c.slope.Mul(num.Int(int64(i))).Add(c.intercept)
		}),
		Slope:     x.series.Map(unstable, func(i int, _ Bar) num.Num { return lines.Value(i).slope }),
		Intercept: x.series.Map(unstable, func(i int, _ Bar) num.Num { return lines.Value(i).intercept }),
	}
}

// regressionFrom 在指定位置才启动滑动累加器，供预热结束后才首次读取的指标使用。
func (x Indicator) regressionFrom(n, first int) Regression {
	checkPeriod(n)
	unstable := x.unstable + max(1, n-1)
	first = max(first, unstable)
	total, weighted := x.runningTotalFrom(n, first), x.weightedFrom(n, true, first)
	lines := x.series.MapValues(unstable, func(i int, _ Bar) coefficients {
		if i < first {
			return coefficients{num.NaN(), num.NaN()}
		}
		count := min(n, i+1)
		start := i - count + 1
		size := int64(count)
		length := num.Int(size)
		meanX := num.Int(int64(start)).Add(num.Int(size - 1).Div(num.Int(2)))
		if n <= 10000 && i <= 1000000 && rollingSupported(x.Value(i)) && count >= 2 {
			sumX := num.Int(size * (size + 1) / 2)
			sumX2 := num.Int(size * (size + 1) * (2*size + 1) / 6)
			sumY, sumXY := total.Value(i), weighted.Value(i).Mul(sumX)
			a, b := length.Mul(sumXY), sumX.Mul(sumY)
			numerator := a.Sub(b)
			if larger(a.Abs(), b.Abs()).Div(cancellationFactor).Less(numerator.Abs()) {
				slope := numerator.Div(length.Mul(sumX2).Sub(sumX.Mul(sumX)))
				return coefficients{slope, sumY.Div(length).Sub(slope.Mul(meanX))}
			}
		}
		return coefficients{num.NaN(), num.NaN()}
	})
	return Regression{
		Line: x.series.Map(unstable, func(i int, _ Bar) num.Num {
			c := lines.Value(i)
			return c.slope.Mul(num.Int(int64(i))).Add(c.intercept)
		}),
		Slope:     x.series.Map(unstable, func(i int, _ Bar) num.Num { return lines.Value(i).slope }),
		Intercept: x.series.Map(unstable, func(i int, _ Bar) num.Num { return lines.Value(i).intercept }),
	}
}
