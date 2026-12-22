package ta

import "github.com/biuware/ta4go/num"

// CorrentropyResult 共享同一次滤波得到的估计值、残差和测量权重。
type CorrentropyResult struct{ Estimate, Residual, Weight Indicator }

func noiseWarmup(x, q, r Indicator) int {
	if x.series != q.series || x.series != r.series {
		panic("滤波的输入和噪声必须来自同一行情序列")
	}
	return max(x.unstable, q.unstable, r.unstable)
}

func validObservation(v, q, r num.Num) bool {
	return !v.IsNaN() && num.Int(0).Less(q) && num.Int(0).Less(r)
}

func correctedVariance(prediction, gain, noise num.Num) num.Num {
	err := num.Int(1).Sub(gain)
	return err.Mul(err).Mul(prediction).Add(gain.Mul(gain).Mul(noise))
}

type gaussianKernel struct{ bandwidth, bound, sqrtTwo, tolerance num.Num }

func (k gaussianKernel) weight(left, right, variance num.Num) num.Num {
	scale := variance.Sqrt()
	large, small := scale.Max(k.bandwidth), scale.Min(k.bandwidth)
	diff := left.Sub(right)
	norm := diff.Abs().Div(large).Div(small)
	if diff.IsNaN() && !left.IsNaN() && !right.IsNaN() {
		norm = left.Div(large).Div(small).Sub(right.Div(large).Div(small)).Abs()
	}
	if norm.IsNaN() {
		return norm
	}
	norm = norm.Div(k.sqrtTwo)
	if norm.IsNaN() || k.bound.Less(norm) {
		return variance.FromFloat(0)
	}
	return norm.Mul(norm).Negate().Exp()
}

func (k gaussianKernel) correct(predicted, variance, v, r num.Num) (num.Num, num.Num, bool) {
	candidate := predicted
	innovation := v.Sub(predicted)
	one := num.Int(1)
	for range 20 {
		last := candidate
		cx, cy := k.weight(predicted, last, variance), k.weight(v, last, r)
		a := variance.Mul(cy)
		denominator := a.Add(r.Mul(cx))
		if !num.Int(0).Less(denominator) {
			break
		}
		gain := a.Div(denominator)
		if innovation.IsNaN() {
			candidate = predicted.Mul(one.Sub(gain)).Add(v.Mul(gain))
		} else {
			candidate = predicted.Add(gain.Mul(innovation))
		}
		delta := candidate.Sub(last).Abs()
		tolerance := k.tolerance.Mul(one.Max(candidate.Abs()))
		if delta.Less(tolerance) || delta.Equal(tolerance) {
			return candidate, gain, true
		}
	}
	return num.NaN(), num.NaN(), false
}

// CorrentropyKalman 在缺失观测或迭代未收敛时保留前一有效状态。
func (x Indicator) CorrentropyKalman(process, measurement Indicator, bandwidth num.Num) CorrentropyResult {
	if !num.Int(0).Less(bandwidth) {
		panic("核带宽必须为正数")
	}
	warm := noiseWarmup(x, process, measurement)
	type point struct{ estimate, weight num.Num }
	missing := point{num.NaN(), num.NaN()}
	var kernel gaussianKernel
	estimate, cov := num.NaN(), num.NaN()
	result := x.series.MapValues(warm, func(i int, _ Bar) point {
		v, q, r := x.Value(i), process.Value(i), measurement.Value(i)
		if i < warm || !validObservation(v, q, r) {
			return missing
		}
		var next, gain, weight num.Num
		variance := cov.Add(q)
		if estimate.IsNaN() {
			kernel = gaussianKernel{bandwidth, v.FromFloat(15).Sqrt(), v.FromFloat(2).Sqrt(), v.FromFloat(.000001)}
			variance = num.Int(1).Add(q)
			gain = variance.Div(variance.Add(r))
			next, weight = v, v.FromFloat(1)
		} else {
			var converged bool
			next, gain, converged = kernel.correct(estimate, variance, v, r)
			if !converged {
				return missing
			}
			weight = kernel.weight(v, next, r)
		}
		cov = correctedVariance(variance, gain, r)
		if next.IsNaN() || cov.IsNaN() || weight.IsNaN() || cov.Less(num.Int(0)) {
			estimate = num.NaN()
			return missing
		}
		estimate = next
		return point{estimate, weight}
	})
	estimateLine := x.series.Map(warm, func(i int, _ Bar) num.Num { return result.Value(i).estimate })
	weights := x.series.Map(warm, func(i int, _ Bar) num.Num { return result.Value(i).weight })
	return CorrentropyResult{estimateLine, x.combine(estimateLine, num.Num.Sub), weights}
}
