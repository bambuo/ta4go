package ta

import (
	"maps"
	"math"
	"slices"

	"github.com/biuware/ta4go/num"
	"github.com/shopspring/decimal"
)

var forecastDefaultProbabilities = [...]float64{.05, .25, .5, .75, .95}

// ForecastDefaultProbabilities 返回默认分位概率的独立副本。
func ForecastDefaultProbabilities() []float64 {
	return slices.Clone(forecastDefaultProbabilities[:])
}

// ForecastOfSamples 过滤非有限样本、按首个有限样本的数值域归一化，然后求总体矩和插值分位数。
func ForecastOfSamples(index, horizon int, samples []num.Num, probabilities ...float64) Forecast {
	if err := forecastValidateMetadata(index, horizon); err != nil {
		panic(err)
	}
	var prototype num.Num
	hasPrototype := false
	normalized := make([]num.Num, 0, len(samples))
	for _, sample := range samples {
		if !finiteNumber(sample) {
			continue
		}
		if !hasPrototype {
			prototype = sample
			hasPrototype = true
		}
		value, err := forecastCoerce(prototype, sample, "sample")
		if err != nil {
			continue
		}
		normalized = append(normalized, value)
	}
	if len(normalized) == 0 {
		return unstableForecast(index, horizon)
	}
	sorted := slices.Clone(normalized)
	slices.SortFunc(sorted, func(left, right num.Num) int {
		if left.Less(right) {
			return -1
		}
		if right.Less(left) {
			return 1
		}
		if left.IsDouble() && right.IsDouble() {
			leftBits, rightBits := math.Float64bits(left.Float64()), math.Float64bits(right.Float64())
			if leftBits == rightBits {
				return 0
			}
			if leftBits < rightBits {
				return -1
			}
			return 1
		}
		return 0
	})
	mean, deviation, ok := forecastSampleMoments(normalized, prototype)
	if !ok {
		return unstableForecast(index, horizon)
	}
	inputProbabilities := probabilities
	if probabilities == nil {
		inputProbabilities = forecastDefaultProbabilities[:]
	}
	if len(inputProbabilities) == 0 {
		panic("分位概率列表不能为空")
	}
	validated := make([]float64, 0, len(inputProbabilities))
	for _, probability := range inputProbabilities {
		if err := forecastValidateProbability(probability); err != nil {
			panic(err)
		}
		validated = append(validated, probability)
	}
	slices.SortFunc(validated, forecastProbabilityOrder)
	validated = slices.CompactFunc(validated, func(left, right float64) bool {
		return forecastProbabilityOrder(left, right) == 0
	})
	quantiles := make(map[float64]num.Num, len(validated))
	for _, probability := range validated {
		quantiles[probability] = forecastPercentile(prototype, sorted, probability)
	}
	median := forecastPercentile(prototype, sorted, .5)
	support, _ := NewEmpiricalForecastSupport(len(normalized))
	builder, err := NewForecastBuilder(index, horizon, prototype, support)
	if err != nil {
		return unstableForecast(index, horizon)
	}
	result, err := builder.Mean(mean).Median(median).StandardDeviation(deviation).Quantiles(quantiles).Build()
	if err != nil {
		return unstableForecast(index, horizon)
	}
	return result
}

func forecastPercentile(prototype num.Num, sorted []num.Num, probability float64) num.Num {
	if len(sorted) == 1 {
		return sorted[0]
	}
	// 显式转换形成 binary64 舍入边界，避免 Go 将乘法收缩到后续减法。
	position := float64(probability * float64(len(sorted)-1))
	lowerIndex := int(math.Floor(position))
	upperIndex := int(math.Ceil(position))
	if lowerIndex == upperIndex {
		return sorted[lowerIndex]
	}
	lower, upper := sorted[lowerIndex], sorted[upperIndex]
	weight := elliottMonteCarloNumOfFloat(prototype, position-float64(lowerIndex))
	return lower.Add(upper.Sub(lower).Mul(weight))
}

func forecastSampleMoments(samples []num.Num, prototype num.Num) (num.Num, num.Num, bool) {
	zero := prototype.FromFloat(0)
	mean := zero
	m2 := zero
	for i, sample := range samples {
		if i == 0 {
			mean = sample
			continue
		}
		delta := sample.Sub(mean)
		deltaN := delta.Div(elliottMonteCarloNumOfInt(prototype, int64(i+1)))
		m2 = m2.Add(delta.Mul(deltaN).Mul(elliottMonteCarloNumOfInt(prototype, int64(i))))
		mean = mean.Add(deltaN)
	}
	if !finiteNumber(mean) {
		return num.NaN(), num.NaN(), false
	}
	count := elliottMonteCarloNumOfInt(prototype, int64(len(samples)))
	variance := m2.Div(count)
	if finiteNumber(variance) && zero.Less(variance) {
		deviation := variance.Sqrt()
		if finiteNumber(deviation) && !deviation.IsZero() {
			return mean, deviation, true
		}
		return num.NaN(), num.NaN(), false
	}
	allEqual := true
	for _, sample := range samples {
		if !sample.Equal(mean) {
			allEqual = false
			break
		}
	}
	if allEqual {
		return mean, zero, true
	}
	scale := zero
	for _, sample := range samples {
		magnitude := sample.Abs()
		if scale.Less(magnitude) {
			scale = magnitude
		}
	}
	if scale.IsZero() {
		return zero, zero, true
	}
	scaledSquares := zero
	for _, sample := range samples {
		deviation := sample.Sub(mean).Div(scale)
		scaledSquares = scaledSquares.Add(deviation.Mul(deviation))
	}
	scaledVariance := scaledSquares.Div(count)
	scaledDeviation := zero
	if !scaledVariance.IsZero() {
		scaledDeviation = scaledVariance.Sqrt()
	}
	deviation := scale.Mul(scaledDeviation)
	if !finiteNumber(deviation) || deviation.IsZero() && !scaledDeviation.IsZero() {
		return num.NaN(), num.NaN(), false
	}
	return mean, deviation, true
}

// Quantiles 返回分位映射的独立副本。
func (f Forecast) Quantiles() map[float64]num.Num { return maps.Clone(f.quantiles) }

// HasQuantile 判断请求概率是否存在。
func (f Forecast) HasQuantile(probability float64) bool {
	if err := forecastValidateProbability(probability); err != nil {
		panic(err)
	}
	_, ok := f.quantiles[probability]
	return ok
}

// Scale 以原点为基准缩放预测分布。
func (f Forecast) Scale(factor num.Num) Forecast { return f.Affine(factor, f.Mean.FromFloat(0)) }

// Affine 对预测应用 scale*value+offset；负倍率翻转分位顺序。
func (f Forecast) Affine(scale, offset num.Num) Forecast {
	if !f.Stable {
		return unstableForecast(f.DecisionIndex, f.Horizon)
	}
	prototype := f.Mean
	normalizedScale, err := forecastCoerce(prototype, scale, "scale")
	if err != nil {
		panic(err)
	}
	normalizedOffset, err := forecastCoerce(prototype, offset, "offset")
	if err != nil {
		panic(err)
	}
	transformed := make(map[float64]num.Num, len(f.quantiles))
	for probability, value := range f.quantiles {
		key := probability
		if normalizedScale.Less(prototype.FromFloat(0)) {
			key = forecastComplementProbability(probability)
		}
		transformed[key] = value.Mul(normalizedScale).Add(normalizedOffset)
	}
	builder, err := NewForecastBuilder(f.DecisionIndex, f.Horizon, prototype, f.Support())
	if err != nil {
		panic(err)
	}
	result, err := builder.
		Mean(f.Mean.Mul(normalizedScale).Add(normalizedOffset)).
		Median(f.Median.Mul(normalizedScale).Add(normalizedOffset)).
		StandardDeviation(f.StandardDeviation.Mul(normalizedScale.Abs())).
		Quantiles(transformed).Build()
	if err != nil {
		panic(err)
	}
	return result
}

func forecastComplementProbability(probability float64) float64 {
	// 以十进制计算 1-概率后再转为双精度值。
	return decimal.NewFromInt(1).Sub(decimal.NewFromFloat(probability)).InexactFloat64()
}
