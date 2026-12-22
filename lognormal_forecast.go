package ta

import (
	"errors"
	"math"
	"slices"

	"github.com/biuware/ta4go/num"
)

const (
	LognormalApproximationSupportAssumption = "lognormal-moment-match"
	forecastMaxExponent                     = 700.0
	forecastExpm1SeriesThreshold            = 1e-5
)

// LognormalApproximationPriceForecastIndicator 将累计对数收益矩拟合为一致的对数正态价格分布。
type LognormalApproximationPriceForecastIndicator struct {
	*ForecastProjection
	priceIndicator        Indicator
	logReturnProjection   ReturnForecastProjectionIndicator
	quantileProbabilities []float64
}

func (l *LognormalApproximationPriceForecastIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("LognormalApproximationPriceForecastIndicator").
		AddComponent(l.priceIndicator.serializationChild()).AddComponent(forecastSourceDescriptor(l.logReturnProjection)).Build()
}

// LognormalApproximationPriceForecastBuilder 配置对数正态近似的可选分位集合。
type LognormalApproximationPriceForecastBuilder struct {
	priceIndicator        Indicator
	logReturnProjection   ReturnForecastProjectionIndicator
	quantileProbabilities []float64
	hasQuantileOverride   bool
}

// NewLognormalApproximationPriceForecastBuilder 创建价格对数正态近似构建器。
func NewLognormalApproximationPriceForecastBuilder(priceIndicator Indicator, logReturnProjection ReturnForecastProjectionIndicator) (*LognormalApproximationPriceForecastBuilder, error) {
	if priceIndicator.series == nil {
		return nil, errors.New("priceIndicator 不能为空")
	}
	if logReturnProjection == nil {
		return nil, errors.New("logReturnForecastProjection 不能为空")
	}
	if logReturnProjection.ReturnRepresentation() != LogarithmicReturn {
		return nil, errors.New("logReturnForecastProjection 必须使用 LOG 收益率表示")
	}
	if priceIndicator.series != logReturnProjection.Series() {
		return nil, errors.New("价格与对数收益预测必须使用同一行情序列")
	}
	return &LognormalApproximationPriceForecastBuilder{priceIndicator: priceIndicator, logReturnProjection: logReturnProjection}, nil
}

// Quantiles 显式指定分位概率；端点概率会被接受但不会写入结果。
func (b *LognormalApproximationPriceForecastBuilder) Quantiles(probabilities ...float64) *LognormalApproximationPriceForecastBuilder {
	values := slices.Clone(probabilities)
	for _, probability := range values {
		if err := forecastValidateProbability(probability); err != nil {
			panic(err)
		}
	}
	slices.SortFunc(values, forecastProbabilityOrder)
	values = slices.CompactFunc(values, func(left, right float64) bool { return forecastProbabilityOrder(left, right) == 0 })
	b.quantileProbabilities = values
	b.hasQuantileOverride = true
	return b
}

// Build 计算完整价格近似序列。
func (b *LognormalApproximationPriceForecastBuilder) Build() (*LognormalApproximationPriceForecastIndicator, error) {
	if b == nil || b.priceIndicator.series == nil || b.logReturnProjection == nil {
		return nil, errors.New("对数正态构建器不完整")
	}
	if b.logReturnProjection.ReturnRepresentation() != LogarithmicReturn || b.priceIndicator.series != b.logReturnProjection.Series() {
		return nil, errors.New("对数正态输入必须为同一行情的 LOG 预测")
	}
	horizon := b.logReturnProjection.GetHorizon()
	if horizon < 1 {
		return nil, errors.New("预测持有期必须为正")
	}
	series := b.priceIndicator.series
	unstable := max(b.priceIndicator.unstable, b.logReturnProjection.UnstableBars())
	forecasts := make([]Forecast, series.Len())
	for index := range forecasts {
		forecasts[index] = unstableForecast(index, horizon)
		if index < unstable {
			continue
		}
		forecasts[index] = lognormalPriceAt(index, horizon, b.priceIndicator, b.logReturnProjection, b.quantileProbabilities, b.hasQuantileOverride)
	}
	values := Values[Forecast]{series: series, values: forecasts, unstable: unstable}
	return &LognormalApproximationPriceForecastIndicator{
		ForecastProjection: newForecastProjection(values, horizon), priceIndicator: b.priceIndicator,
		logReturnProjection: b.logReturnProjection, quantileProbabilities: slices.Clone(b.quantileProbabilities),
	}, nil
}

// NewLognormalApproximationPriceForecastIndicator 使用源预测分位创建价格近似指标。
func NewLognormalApproximationPriceForecastIndicator(priceIndicator Indicator, logReturnProjection ReturnForecastProjectionIndicator) (*LognormalApproximationPriceForecastIndicator, error) {
	builder, err := NewLognormalApproximationPriceForecastBuilder(priceIndicator, logReturnProjection)
	if err != nil {
		return nil, err
	}
	return builder.Build()
}

func lognormalCheckedProduct(left, right num.Num) (num.Num, bool) {
	if !finiteNumber(left) || !finiteNumber(right) {
		return num.NaN(), false
	}
	result := left.Mul(right)
	if !finiteNumber(result) || result.IsZero() && !left.IsZero() && !right.IsZero() {
		return num.NaN(), false
	}
	return result, true
}

func lognormalExpm1(value, prototype num.Num) num.Num {
	if value.Float64() < forecastExpm1SeriesThreshold {
		square := value.Mul(value)
		cube := square.Mul(value)
		two := elliottMonteCarloNumOfInt(prototype, 2)
		six := elliottMonteCarloNumOfInt(prototype, 6)
		return value.Add(square.Div(two)).Add(cube.Div(six))
	}
	return value.Exp().Sub(prototype.FromFloat(1))
}

func lognormalNormalZ(probability float64) float64 {
	for _, entry := range normalQuantiles {
		if entry.p == probability {
			return entry.z
		}
	}
	return normalInverse(probability)
}

func lognormalPriceAt(index, horizon int, priceIndicator Indicator, projection ReturnForecastProjectionIndicator, quantileProbabilities []float64, override bool) Forecast {
	source := projection.Value(index)
	if source.DecisionIndex != index || source.Horizon != horizon || !source.Stable {
		return unstableForecast(index, horizon)
	}
	price := priceIndicator.Value(index)
	if !finiteNumber(price) || !price.FromFloat(0).Less(price) {
		return unstableForecast(index, horizon)
	}
	prototype := price
	meanLog, err := forecastCoerce(prototype, source.Mean, "mean")
	if err != nil {
		return unstableForecast(index, horizon)
	}
	sdLog, err := forecastCoerce(prototype, source.StandardDeviation, "standardDeviation")
	if err != nil || sdLog.Less(prototype.FromFloat(0)) {
		return unstableForecast(index, horizon)
	}
	zero, two := prototype.FromFloat(0), elliottMonteCarloNumOfInt(prototype, 2)
	variance := sdLog.Mul(sdLog)
	varianceUnderflow := variance.IsZero() && !sdLog.IsZero()
	meanExponent := meanLog.Add(variance.Div(two))
	exponentLimit := elliottMonteCarloNumOfFloat(prototype, forecastMaxExponent)
	safeExponent := func(value num.Num) bool {
		return finiteNumber(value) && !exponentLimit.Less(value.Abs())
	}
	if !safeExponent(meanExponent) || !safeExponent(meanLog) || !safeExponent(variance) {
		return unstableForecast(index, horizon)
	}
	mean, ok := lognormalCheckedProduct(price, meanExponent.Exp())
	if !ok {
		return unstableForecast(index, horizon)
	}
	median, ok := lognormalCheckedProduct(price, meanLog.Exp())
	if !ok {
		return unstableForecast(index, horizon)
	}
	standardDeviation := zero
	if sdLog.IsZero() {
		standardDeviation = zero
	} else if varianceUnderflow {
		standardDeviation, ok = lognormalCheckedProduct(mean, sdLog)
		if !ok {
			return unstableForecast(index, horizon)
		}
	} else {
		root := lognormalExpm1(variance, prototype).Sqrt()
		standardDeviation, ok = lognormalCheckedProduct(mean, root)
		if !ok {
			return unstableForecast(index, horizon)
		}
	}
	if !finiteNumber(mean) || !finiteNumber(median) || !finiteNumber(standardDeviation) {
		return unstableForecast(index, horizon)
	}
	probabilities := quantileProbabilities
	if !override {
		probabilities = make([]float64, 0, len(source.quantiles))
		for probability := range source.quantiles {
			probabilities = append(probabilities, probability)
		}
		slices.SortFunc(probabilities, forecastProbabilityOrder)
	}
	quantiles := make(map[float64]num.Num)
	for _, probability := range probabilities {
		if probability <= 0 || probability >= 1 {
			continue
		}
		zScore := elliottMonteCarloNumOfFloat(prototype, lognormalNormalZ(probability))
		exponent := meanLog.Add(sdLog.Mul(zScore))
		if !safeExponent(exponent) {
			continue
		}
		quantile, ok := lognormalCheckedProduct(price, exponent.Exp())
		if ok && finiteNumber(quantile) {
			quantiles[probability] = quantile
		}
	}
	support, _ := NewAnalyticForecastSupport(LognormalApproximationSupportAssumption)
	builder, err := NewForecastBuilder(index, horizon, prototype, support)
	if err != nil {
		return unstableForecast(index, horizon)
	}
	result, err := builder.Mean(mean).Median(median).StandardDeviation(standardDeviation).Quantiles(quantiles).Build()
	if err != nil {
		return unstableForecast(index, horizon)
	}
	return result
}

type legacyLognormalProjection struct {
	forecasts Values[Forecast]
	horizon   int
}

func (l legacyLognormalProjection) Value(index int) Forecast { return l.forecasts.Value(index) }
func (l legacyLognormalProjection) UnstableBars() int        { return l.forecasts.UnstableBars() }
func (l legacyLognormalProjection) GetHorizon() int          { return l.horizon }
func (l legacyLognormalProjection) Series() *Series          { return l.forecasts.Series() }
func (l legacyLognormalProjection) ReturnRepresentation() ReturnRepresentation {
	return LogarithmicReturn
}

// LognormalPriceForecast 保留既有序列函数接口，并委托给完整对数正态近似指标。
func LognormalPriceForecast(price Indicator, logReturns Values[Forecast], horizon int, probabilities ...float64) Values[Forecast] {
	checkPeriod(horizon)
	if price.series == nil || price.series != logReturns.series {
		panic("对数正态价格预测需要相同行情的价格与收益预测")
	}
	projection := legacyLognormalProjection{forecasts: logReturns, horizon: horizon}
	builder, err := NewLognormalApproximationPriceForecastBuilder(price, projection)
	if err != nil {
		panic(err)
	}
	if len(probabilities) > 0 {
		builder.Quantiles(probabilities...)
	}
	indicator, err := builder.Build()
	if err != nil {
		panic(err)
	}
	return indicator.Forecasts
}

func normalInverse(probability float64) float64 {
	if probability <= 0 {
		return math.Inf(-1)
	}
	if probability >= 1 {
		return math.Inf(1)
	}
	return elliottStrictMul(math.Sqrt2, forecastCommonsErfInv(2*probability-1))
}
