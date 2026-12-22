package ta

import "github.com/biuware/ta4go/num"

func (x Indicator) KalmanNoise(scale num.Num) Indicator {
	if !num.Int(0).Less(scale) {
		panic("噪声缩放系数必须为正数")
	}
	result := x.series.Map(x.unstable, func(i int, _ Bar) num.Num {
		v := x.Value(i).Mul(scale)
		if !num.Int(0).Less(v) {
			return num.NaN()
		}
		return v
	})
	return indicatorWithOrderedDescriptor(result, "KalmanNoiseIndicator", []ComponentParameter{{"scalingFactor", descriptorNumberText(scale)}}, x.serializationChild())
}

func (x Indicator) KalmanFilter() Indicator {
	var sample num.Num
	if len(x.values) > 0 {
		sample = x.Value(0)
	}
	process := x.series.Constant(sample.FromFloat(.0001)).KalmanNoise(sample.FromFloat(1))
	measurement := x.series.Constant(sample.FromFloat(.001)).KalmanNoise(sample.FromFloat(1))
	return x.KalmanWith(process, measurement)
}

// KalmanWith 允许过程噪声和测量噪声随时间变化。缺失观测保留内部状态，当前输出为 NaN。
func (x Indicator) KalmanWith(process, measurement Indicator) Indicator {
	warm := noiseWarmup(x, process, measurement)
	estimate, covariance := num.NaN(), num.NaN()
	result := x.series.Map(warm, func(i int, _ Bar) num.Num {
		v, q, r := x.Value(i), process.Value(i), measurement.Value(i)
		zero, one := num.Int(0), num.Int(1)
		if !validObservation(v, q, r) {
			return num.NaN()
		}
		if estimate.IsNaN() {
			estimate, covariance = v, v.FromFloat(1)
		}
		predicted := covariance.Add(q)
		innovation := predicted.Add(r)
		gain := predicted.Div(innovation)
		switch {
		case predicted.IsNaN():
			estimate = num.NaN()
			return estimate
		case innovation.IsNaN():
			// 两个有限数相加溢出时先除以较大者。
			small, large := predicted.Min(r), predicted.Max(r)
			ratio := small.Div(large)
			denom := one.Add(ratio)
			gain = ratio.Div(denom)
			if r.Less(predicted) {
				gain = one.Div(denom)
			}
			covariance = small.Div(denom)
		case r.Less(predicted):
			covariance = r.Mul(gain)
		default:
			covariance = one.Sub(gain).Mul(predicted)
		}
		estimate = estimate.Add(gain.Mul(v.Sub(estimate)))
		if covariance.IsNaN() || covariance.Less(zero) {
			estimate = num.NaN()
		}
		return estimate
	})
	return indicatorWithOrderedDescriptor(result, "KalmanFilterIndicator", nil, x.serializationChild(), process.serializationChild(), measurement.serializationChild())
}

// NetMomentum 对滤波后的偏差进行非线性加权，逐根移除已过期的衰减贡献。
func (x Indicator) NetMomentum(n int, pivot, decay num.Num) Indicator {
	checkPeriod(n)
	if pivot.IsNaN() || decay.IsNaN() || decay.Less(num.Int(0)) || num.Int(1).Less(decay) {
		panic("中性值必须有效，衰减系数必须在零到一之间")
	}
	filtered := x.KalmanFilter()
	scale, expired := pivot.Abs().Max(num.Int(1)), decay.PowInt(n)
	contribution := x.series.afterWarmup(filtered.unstable+n-1, func(i int) num.Num {
		delta := filtered.Value(i).Sub(pivot)
		d := delta.Abs()
		amount := d.Add(d.PowInt(2).Div(scale))
		if delta.Less(num.Int(0)) {
			return amount
		}
		return amount.Negate()
	})
	var prev num.Num
	result := x.series.afterWarmup(contribution.unstable, func(i int) num.Num {
		if prev.IsNaN() {
			prev = num.Int(0)
		}
		prev = prev.Mul(decay).Add(contribution.Value(i))
		if i >= n {
			old := contribution.Value(i - n)
			if !old.IsNaN() {
				prev = prev.Sub(old.Mul(expired))
			}
		}
		return prev
	})
	prototype := num.Int(0)
	if len(x.values) > 0 {
		prototype = x.values[0]
	}
	zero := prototype.FromFloat(0)
	filteredDescriptor := filtered.serializationChild()
	difference := NewComponentDescriptorBuilder().WithType("BinaryOperationIndicator").
		WithOrderedParameters([]ComponentParameter{{"operation", "MINUS"}}).
		AddComponent(filteredDescriptor).AddComponent(x.series.Constant(pivot).serializationChild()).Build()
	return indicatorWithOrderedDescriptor(result, "NetMomentumIndicator", []ComponentParameter{
		{"timeFrame", n}, {"decayFactor", descriptorNumberText(decay)},
		{"decayFactorAtWindowLimit", descriptorNumberText(expired)},
		{"convexityScale", descriptorNumberText(scale)}, {"zero", descriptorNumberText(zero)},
		{"unstableBars", contribution.unstable},
	}, filteredDescriptor, x.serializationChild(), difference)
}
