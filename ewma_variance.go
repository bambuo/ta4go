package ta

import (
	"math"
	"math/big"

	"github.com/biuware/ta4go/num"
	"github.com/shopspring/decimal"
)

type EWMAMoments struct{ Mean, Variance Indicator }

func compensatedSum(window []num.Num) num.Num {
	var sum, compensation num.Num
	for _, v := range window {
		next := sum.Add(v)
		a, b := sum, v
		if a.Abs().Less(b.Abs()) {
			a, b = b, a
		}
		compensation = compensation.Add(a.Sub(next).Add(b))
		sum = next
	}
	return sum.Add(compensation)
}

func compensatedMean(window []num.Num) num.Num {
	return compensatedSum(window).Div(num.Int(int64(len(window))))
}

func numExactDecimal(value num.Num) decimal.Decimal { return value.ExactDecimal() }

func exactConvexSum(prototype num.Num, first, second decimal.Decimal, secondWeight decimal.Decimal) num.Num {
	firstWeight := decimal.NewFromInt(1).Sub(secondWeight)
	return prototype.FromDecimal(first.Mul(firstWeight).Add(second.Mul(secondWeight)))
}

func subnormalMagnitude(value num.Num) bool {
	if value.IsNaN() {
		return false
	}
	limit := math.Float64frombits(0x0010000000000001)
	return math.Abs(value.Float64()) <= limit
}

func exactRecoveryRequired(result, intermediate num.Num) bool {
	return subnormalMagnitude(result) || subnormalMagnitude(intermediate)
}

func rawDecimalFactor(decayFactor float64) decimal.Decimal {
	return decimal.NewFromFloat(decayFactor)
}

// windowMeanExact 保留补偿求和在极端抵消下无法表示的残差。
func windowMeanExact(window []num.Num, prototype num.Num) num.Num {
	mean := compensatedSum(window).Div(prototype.FromFloat(float64(len(window))))
	if finiteNumber(mean) {
		return mean
	}
	exact := decimal.Zero
	for _, value := range window {
		exact = exact.Add(numExactDecimal(value))
	}
	if prototype.IsDouble() {
		ratio := exact.Rat()
		ratio.Quo(ratio, new(big.Rat).SetInt64(int64(len(window))))
		value, _ := ratio.Float64()
		return num.Double(value)
	}
	return prototype.FromDecimal(exact.DivRound(decimal.NewFromInt(int64(len(window))), 34))
}

// 以当前最大偏差为尺度累计平方和，避免直接对大数平方。
func scaledVariance(window []num.Num, center num.Num) num.Num {
	scale, sum := center.FromFloat(0), center.FromFloat(0)
	for _, v := range window {
		d := v.Sub(center).Abs()
		if d.IsZero() {
			continue
		}
		if scale.Less(d) {
			ratio := scale.Div(d)
			sum = num.Int(1).Add(sum.Mul(ratio.Mul(ratio)))
			scale = d
		} else {
			ratio := d.Div(scale)
			sum = sum.Add(ratio.Mul(ratio))
		}
	}
	return scale.Mul(sum.Div(num.Int(int64(len(window))))).Mul(scale)
}

func (x Indicator) EWMAVariance(n int, decay float64) EWMAMoments {
	checkPeriod(n)
	if !(decay > 0 && decay < 1) {
		panic("衰减系数必须在零与一之间")
	}
	warm := x.unstable + n - 1
	prototype := num.Int(0)
	if len(x.values) > 0 {
		prototype = x.Value(0)
	}
	rawDecay := rawDecimalFactor(decay)
	rawComplement := decimal.NewFromInt(1).Sub(rawDecay)
	oneMinusDecay := prototype.FromDecimal(rawComplement)
	var exactOneMinusDecay decimal.Decimal
	decayNum := prototype.FromFloat(0)
	if oneMinusDecay.Equal(prototype.FromFloat(1)) {
		decayNum = prototype.FromDecimal(rawDecay)
		exactDecay := rawDecay
		if !decayNum.IsZero() {
			exactDecay = numExactDecimal(decayNum)
		}
		exactOneMinusDecay = decimal.NewFromInt(1).Sub(exactDecay)
	} else {
		decayNum = prototype.FromFloat(1).Sub(oneMinusDecay)
		exactOneMinusDecay = numExactDecimal(oneMinusDecay)
	}
	means := make([]num.Num, len(x.values))
	variances := make([]num.Num, len(x.values))
	previousMean, previousVariance := num.NaN(), num.NaN()
	for i := range x.values {
		current := x.Value(i)
		if i < warm || current.IsNaN() {
			previousMean, previousVariance = num.NaN(), num.NaN()
			means[i], variances[i] = num.NaN(), num.NaN()
			continue
		}
		window := x.values[i-n+1 : i+1]
		priorMean, priorVariance := previousMean, previousVariance
		nextMean := num.NaN()
		if priorMean.IsNaN() {
			nextMean = windowMeanExact(window, prototype)
		} else {
			delta := current.Sub(priorMean)
			if !finiteNumber(delta) {
				nextMean = exactConvexSum(prototype, numExactDecimal(priorMean), numExactDecimal(current), exactOneMinusDecay)
			} else {
				weightedDelta := delta.Mul(oneMinusDecay)
				updated := priorMean.Add(weightedDelta)
				if exactRecoveryRequired(updated, weightedDelta) {
					nextMean = exactConvexSum(prototype, numExactDecimal(priorMean), numExactDecimal(current), exactOneMinusDecay)
				} else {
					nextMean = updated
				}
			}
		}
		nextVariance := num.NaN()
		if priorVariance.IsNaN() {
			center := priorMean
			if center.IsNaN() {
				center = nextMean
			}
			if finiteNumber(center) {
				candidate := scaledVariance(window, center)
				if finiteNumber(candidate) {
					nextVariance = candidate
				}
			}
		} else if finiteNumber(priorMean) {
			deviation := current.Sub(priorMean)
			weightedSquared := deviation.Mul(deviation.Mul(oneMinusDecay))
			decayedPrevious := priorVariance.Mul(decayNum)
			updated := decayedPrevious.Add(weightedSquared)
			if (exactRecoveryRequired(updated, weightedSquared) || !priorVariance.IsZero() && subnormalMagnitude(decayedPrevious)) && finiteNumber(deviation) {
				exactDeviation := numExactDecimal(deviation)
				updated = exactConvexSum(prototype, numExactDecimal(priorVariance), exactDeviation.Mul(exactDeviation), exactOneMinusDecay)
			}
			if finiteNumber(deviation) && finiteNumber(updated) {
				nextVariance = updated
			}
		}
		previousMean, previousVariance = nextMean, nextVariance
		means[i], variances[i] = nextMean, nextVariance
	}
	moments := EWMAMoments{
		Mean:     Indicator{Values: Values[num.Num]{series: x.series, unstable: warm, values: means}},
		Variance: Indicator{Values: Values[num.Num]{series: x.series, unstable: warm, values: variances}},
	}
	moments.Variance = indicatorWithOrderedDescriptor(moments.Variance, "EwmaVarianceIndicator",
		[]ComponentParameter{{"barCount", n}, {"decayFactor", descriptorNumberText(prototype.FromFloat(decay))}}, x.serializationChild())
	return moments
}

type ReturnForecastState struct {
	Index, Observations               int
	Stable                            bool
	Mean, Drift, Variance, Volatility num.Num
}

// EWMAReturnForecast 的输入是对数收益序列。无效观测会重置连续样本数和预热窗口。
func (logReturns Indicator) EWMAReturnForecast(n int, decay float64, rollingDrift bool) Values[ReturnForecastState] {
	moments := logReturns.EWMAVariance(n, decay)
	count := 0
	return logReturns.series.MapValues(moments.Mean.unstable, func(i int, _ Bar) ReturnForecastState {
		if i < logReturns.unstable || logReturns.Value(i).IsNaN() {
			count = 0
		} else {
			count++
		}
		mean, variance := moments.Mean.Value(i), moments.Variance.Value(i)
		if count == 0 || mean.IsNaN() || variance.IsNaN() {
			nan := num.NaN()
			return ReturnForecastState{i, count, false, nan, nan, nan, nan}
		}
		drift := mean.FromFloat(0)
		if rollingDrift {
			drift = mean
		}
		return ReturnForecastState{i, count, true, mean, drift, variance, variance.Sqrt()}
	})
}
