package ta

import (
	"math"

	"github.com/biuware/ta4go/num"
	"github.com/shopspring/decimal"
)

// PeriodicalGrowth 只对序列中的完整周期计算增长率。
type PeriodicalGrowth struct {
	Indicator
	TotalReturn num.Num
}

func (x Indicator) PeriodicalGrowthRate(n int) PeriodicalGrowth {
	checkPeriod(n)
	periods := len(x.values) / n
	rate := x.series.Map(x.unstable+n, func(i int, _ Bar) num.Num {
		if i < n || i/n >= periods {
			return num.NaN()
		}
		old, v := x.Value(i-n), x.Value(i)
		exponent := v.FromFloat(1)
		if offset := i % n; offset != 0 {
			exponent = v.FromFloat(float64(n)).Div(num.Int(int64(offset)))
		}
		return v.Sub(old).Div(old).Add(num.Int(1)).Pow(exponent).Sub(num.Int(1))
	})
	rate = indicatorWithOrderedDescriptor(rate, "PeriodicalGrowthRateIndicator",
		[]ComponentParameter{{"barCount", n}, {"one", "1"}}, x.serializationChild())
	if periods == 0 {
		return PeriodicalGrowth{rate, num.NaN()}
	}
	product := x.Value(0).FromFloat(1)
	for i := 1; i < periods; i++ {
		factor := rate.Value(i * n).Add(num.Int(1))
		next := product.Mul(factor)
		if next.IsZero() && !product.IsZero() && !factor.IsZero() {
			next = num.NaN()
		}
		product = next
	}
	return PeriodicalGrowth{rate, product.Pow(product.FromFloat(1).Div(num.Int(int64(periods))))}
}

func (x Indicator) HurstExponent(n int) Indicator { return x.HurstWithLag(n, min(10, n-1)) }

// HurstWithLag 对滞后和变差函数的对数在线回归，按固定浮点顺序更新斜率。
func (x Indicator) HurstWithLag(n, maximumLag int) Indicator {
	if n < 3 || maximumLag < 2 || maximumLag >= n {
		panic("赫斯特指数要求窗口至少为三，最大滞后至少为二且小于窗口")
	}
	result := x.series.afterWarmup(x.unstable+n-1, func(i int) num.Num {
		window := x.values[i-n+1 : i+1]
		var meanX, meanY, xx, xy float64
		for lag := 1; lag <= maximumLag; lag++ {
			var total num.Num
			for j := lag; j < n; j++ {
				d := window[j].Sub(window[j-lag])
				total = total.Add(d.Mul(d))
			}
			variogram := total.Div(num.Int(int64(n - lag))).Max(window[0].FromFloat(1e-12))
			a, b := num.Double(float64(lag)).Log().Float64(), num.Double(variogram.Float64()).Log().Float64()
			if math.IsNaN(b) {
				return num.NaN()
			}
			count := float64(lag)
			factor := (count - 1) / count
			dx, dy := a-meanX, b-meanY
			xx += float64(dx * dx * factor)
			xy += float64(dx * dy * factor)
			meanX += dx / count
			meanY += dy / count
		}
		return window[0].FromFloat(min(1, max(0, (xy/xx)*.5)))
	})
	return indicatorWithOrderedDescriptor(result, "HurstExponentIndicator",
		[]ComponentParameter{{"barCount", n}, {"maximumLag", maximumLag}}, x.serializationChild())
}

// CUSUM 跟踪向下偏离目标的单边累积和。
func (x Indicator) CUSUM(target, allowance num.Num) Indicator {
	return x.CUSUMWith(target, allowance, num.Int(3), num.Int(94).Div(hundred))
}

func (x Indicator) CUSUMWith(target, allowance, clip, decay num.Num) Indicator {
	if target.IsNaN() || allowance.IsNaN() || clip.IsNaN() || decay.IsNaN() || allowance.Less(num.Int(0)) || !num.Int(0).Less(clip) || !num.Int(0).Less(decay) || !decay.Less(num.Int(1)) {
		panic("累积和检测的目标、容差、截断倍数或衰减系数无效")
	}
	prototype := num.Int(0)
	if len(x.values) > 0 {
		prototype = x.Value(0)
	}
	zero := prototype.FromFloat(0)
	one := prototype.FromFloat(1)
	rawDecay := cusumRawDecimal(decay)
	rawComplement := decimal.NewFromInt(1).Sub(rawDecay)
	oneMinusDecay := prototype.FromDecimal(rawComplement)
	appliedWeight := numExactDecimal(oneMinusDecay)
	if (oneMinusDecay.IsZero() && !rawComplement.IsZero()) || (oneMinusDecay.Equal(one) && rawComplement.LessThan(decimal.NewFromInt(1))) {
		appliedWeight = rawComplement
	}
	type scaleState struct {
		value          num.Num
		exactUnderflow decimal.Decimal
		hasUnderflow   bool
	}
	scale := scaleState{value: num.NaN()}
	sum := zero
	clipRaw := cusumRawDecimal(clip)
	saturation := func() num.Num {
		if prototype.IsDouble() {
			return num.Double(math.MaxFloat64)
		}
		return prototype.FromDecimal(decimal.RequireFromString("1.7976931348623157E+308"))
	}
	clippingBound := func(previous scaleState) num.Num {
		if !previous.hasUnderflow {
			bound := previous.value.Mul(clip)
			if finiteNumber(bound) {
				return bound
			}
		}
		exactScale := previous.exactUnderflow
		if !previous.hasUnderflow {
			exactScale = numExactDecimal(previous.value)
		}
		exactBound := exactScale.Mul(clipRaw)
		narrowed := prototype.FromDecimal(exactBound)
		if finiteNumber(narrowed) {
			return narrowed
		}
		magnitude := saturation()
		if exactBound.Sign() < 0 {
			return magnitude.Negate()
		}
		return magnitude
	}
	result := x.series.afterWarmup(x.unstable, func(i int) num.Num {
		v := x.Value(i)
		if !finiteNumber(v) {
			if !finiteNumber(scale.value) {
				scale = scaleState{value: zero}
			}
			return sum
		}
		delta := v.Deviation(target, allowance)
		increment := delta.Abs()
		if finiteNumber(scale.value) {
			bound := clippingBound(scale)
			delta = delta.Max(bound.Negate()).Min(bound)
		}
		if !finiteNumber(sum) {
			sum = zero
		}
		updated := sum.Add(delta)
		if !finiteNumber(updated) {
			sign := sum.ExactDecimal().Add(delta.ExactDecimal()).Sign()
			updated = saturation()
			if sign < 0 {
				updated = updated.Negate()
			}
		}
		sum = updated.Max(zero)
		// 当前根使用上一根的比例形成裁剪边界，再用未裁剪增量更新下一根的尺度。
		if !finiteNumber(scale.value) {
			scale = scaleState{value: increment}
		} else {
			deltaScale := increment.Sub(scale.value)
			weightedDelta := deltaScale.Mul(oneMinusDecay)
			updatedScale := scale.value.Add(weightedDelta)
			if scale.hasUnderflow || exactRecoveryRequired(updatedScale, weightedDelta) {
				exactPrevious := scale.exactUnderflow
				if !scale.hasUnderflow {
					exactPrevious = numExactDecimal(scale.value)
				}
				exactUpdate := exactPrevious.Mul(decimal.NewFromInt(1).Sub(appliedWeight)).
					Add(numExactDecimal(increment).Mul(appliedWeight))
				narrowed := prototype.FromDecimal(exactUpdate)
				scale = scaleState{value: narrowed, exactUnderflow: exactUpdate, hasUnderflow: narrowed.IsZero() && !exactUpdate.IsZero()}
			} else {
				scale = scaleState{value: updatedScale}
			}
		}
		return sum
	})
	return indicatorWithOrderedDescriptor(result, "CusumIndicator", []ComponentParameter{
		{"targetMean", descriptorNumberText(target)}, {"allowance", descriptorNumberText(allowance)},
		{"outlierClipFactor", descriptorNumberText(clip)}, {"scaleDecay", descriptorNumberText(decay)},
	}, x.serializationChild())
}

func cusumRawDecimal(value num.Num) decimal.Decimal {
	if value.IsDouble() {
		return decimal.NewFromFloat(value.Float64())
	}
	return value.ExactDecimal()
}
