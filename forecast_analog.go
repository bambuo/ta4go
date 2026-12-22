package ta

import (
	"errors"
	"math"
	"slices"

	"github.com/biuware/ta4go/num"
)

type analogCandidate struct {
	index          int
	features       []float64
	realizedReturn num.Num
	distance       float64
}

type analogWeightedReturn struct {
	value           num.Num
	primitiveWeight float64
	rawWeight       num.Num
}

func analogEuclideanDistance(left, right []float64) float64 {
	total := 0.0
	for i := range left {
		difference := left[i] - right[i]
		total += elliottStrictMul(difference, difference)
	}
	return math.Sqrt(total)
}

// AnalogReturnProjectionIndicator 按历史相似收益率状态的经验分布预测未来累计对数收益率。
type AnalogReturnProjectionIndicator struct {
	*ForecastProjection
	stateIndicator        ReturnForecastStateIndicator
	returnIndicator       Indicator
	horizon               int
	lookbackBarCount      int
	neighborCount         int
	minimumNeighborCount  int
	standardizeFeatures   bool
	quantileProbabilities []float64
}

func (a *AnalogReturnProjectionIndicator) SerializationDescriptor() *ComponentDescriptor {
	probabilities := make([]any, len(a.quantileProbabilities))
	for i, probability := range a.quantileProbabilities {
		probabilities[i] = descriptorNumberText(num.Double(probability))
	}
	return NewComponentDescriptorBuilder().WithType("AnalogReturnProjectionIndicator").WithOrderedParameters([]ComponentParameter{
		{"horizon", a.horizon}, {"lookbackBarCount", a.lookbackBarCount}, {"neighborCount", a.neighborCount},
		{"minimumNeighborCount", a.minimumNeighborCount}, {"standardizeFeatures", a.standardizeFeatures},
		{"quantileProbabilities", probabilities},
	}).AddComponent(forecastSourceDescriptor(a.stateIndicator)).AddComponent(a.returnIndicator.serializationChild()).Build()
}

// AnalogReturnProjectionBuilder 保留具体收益率状态类型以校验特征提取器。
type AnalogReturnProjectionBuilder[S ReturnMomentState] struct {
	stateIndicator        TypedReturnForecastStateIndicator[S]
	returnIndicator       Indicator
	horizon               int
	lookbackBarCount      int
	neighborCount         int
	minimumNeighborCount  int
	standardizeFeatures   bool
	featureExtractor      ForecastFeatureExtractor[S]
	quantileProbabilities []float64
}

type analogStateRuntime[S ReturnMomentState] struct {
	state TypedReturnForecastStateIndicator[S]
}

func (a *analogStateRuntime[S]) StateValue(index int) ReturnMomentState { return a.state.Value(index) }
func (a *analogStateRuntime[S]) UnstableBars() int                      { return a.state.UnstableBars() }
func (a *analogStateRuntime[S]) RestartsAfterHeadAdvance() bool {
	return a.state.RestartsAfterHeadAdvance()
}
func (a *analogStateRuntime[S]) ReturnIndicator() Indicator { return a.state.ReturnIndicator() }
func (a *analogStateRuntime[S]) ReturnRepresentation() ReturnRepresentation {
	return a.state.ReturnRepresentation()
}
func (a *analogStateRuntime[S]) Series() *Series { return a.state.Series() }
func (a *analogStateRuntime[S]) SerializationDescriptor() *ComponentDescriptor {
	return forecastSourceDescriptor(a.state)
}

// NewAnalogReturnProjectionBuilder 从状态指标推断收益率来源并使用默认设置。
func NewAnalogReturnProjectionBuilder[S ReturnMomentState](stateIndicator TypedReturnForecastStateIndicator[S]) (*AnalogReturnProjectionBuilder[S], error) {
	if stateIndicator == nil {
		return nil, errors.New("stateIndicator 不能为空")
	}
	returns := stateIndicator.ReturnIndicator()
	if returns.series == nil || returns.series != stateIndicator.Series() {
		return nil, errors.New("状态指标必须暴露同一行情的收益率来源")
	}
	if stateIndicator.ReturnRepresentation() != returnsLogarithmicRepresentation {
		return nil, errors.New("stateIndicator 与 returnIndicator 的收益率表示必须一致")
	}
	return newAnalogReturnProjectionBuilder(stateIndicator, returns)
}

const returnsLogarithmicRepresentation = LogarithmicReturn

// NewAnalogReturnProjectionBuilderWithReturn 为不暴露收益率来源的自定义状态提供显式收益率指标。
func NewAnalogReturnProjectionBuilderWithReturn[S ReturnMomentState](stateIndicator TypedReturnForecastStateIndicator[S], returnIndicator Indicator) (*AnalogReturnProjectionBuilder[S], error) {
	if stateIndicator == nil || returnIndicator.series == nil || stateIndicator.Series() != returnIndicator.series {
		return nil, errors.New("状态与收益率指标必须使用同一行情序列")
	}
	return newAnalogReturnProjectionBuilder(stateIndicator, returnIndicator)
}

func newAnalogReturnProjectionBuilder[S ReturnMomentState](stateIndicator TypedReturnForecastStateIndicator[S], returnIndicator Indicator) (*AnalogReturnProjectionBuilder[S], error) {
	extractor, err := ForecastMeanVolatilityExtractor[S](LogarithmicReturn)
	if err != nil {
		return nil, err
	}
	return &AnalogReturnProjectionBuilder[S]{
		stateIndicator: stateIndicator, returnIndicator: returnIndicator, horizon: 1, lookbackBarCount: 252,
		neighborCount: 30, minimumNeighborCount: 5, standardizeFeatures: true, featureExtractor: extractor,
		quantileProbabilities: slices.Clone(forecastDefaultProbabilities[:]),
	}, nil
}

func (b *AnalogReturnProjectionBuilder[S]) Horizon(value int) *AnalogReturnProjectionBuilder[S] {
	b.horizon = value
	return b
}
func (b *AnalogReturnProjectionBuilder[S]) LookbackBarCount(value int) *AnalogReturnProjectionBuilder[S] {
	b.lookbackBarCount = value
	return b
}
func (b *AnalogReturnProjectionBuilder[S]) NeighborCount(value int) *AnalogReturnProjectionBuilder[S] {
	b.neighborCount = value
	return b
}
func (b *AnalogReturnProjectionBuilder[S]) MinimumNeighborCount(value int) *AnalogReturnProjectionBuilder[S] {
	b.minimumNeighborCount = value
	return b
}
func (b *AnalogReturnProjectionBuilder[S]) StandardizeFeatures(value bool) *AnalogReturnProjectionBuilder[S] {
	b.standardizeFeatures = value
	return b
}
func (b *AnalogReturnProjectionBuilder[S]) FeatureExtractor(value ForecastFeatureExtractor[S]) *AnalogReturnProjectionBuilder[S] {
	b.featureExtractor = value
	return b
}
func (b *AnalogReturnProjectionBuilder[S]) Quantiles(probabilities ...float64) *AnalogReturnProjectionBuilder[S] {
	b.quantileProbabilities = slices.Clone(probabilities)
	return b
}

func (b *AnalogReturnProjectionBuilder[S]) validate() (ForecastFeatureSchema, []float64, error) {
	if b.horizon < 1 || b.lookbackBarCount < 1 || b.neighborCount < 1 || b.minimumNeighborCount < 1 {
		return ForecastFeatureSchema{}, nil, errors.New("horizon、lookbackBarCount、neighborCount 与 minimumNeighborCount 必须大于等于一")
	}
	if b.minimumNeighborCount > b.neighborCount || b.neighborCount > b.lookbackBarCount {
		return ForecastFeatureSchema{}, nil, errors.New("minimumNeighborCount 不得大于 neighborCount，neighborCount 不得大于 lookbackBarCount")
	}
	if b.returnIndicator.series == nil || b.returnIndicator.series != b.stateIndicator.Series() {
		return ForecastFeatureSchema{}, nil, errors.New("状态与收益率指标必须使用同一行情序列")
	}
	if b.returnIndicator.series != nil && b.returnIndicator.series != b.stateIndicator.Series() {
		return ForecastFeatureSchema{}, nil, errors.New("收益率序列不一致")
	}
	if b.stateIndicator.ReturnRepresentation() != LogarithmicReturn {
		return ForecastFeatureSchema{}, nil, errors.New("returnIndicator 必须使用 LOG 收益率表示")
	}
	if b.featureExtractor == nil {
		return ForecastFeatureSchema{}, nil, errors.New("featureExtractor 不能为空")
	}
	schema := b.featureExtractor.Schema()
	if schema.Representation != LogarithmicReturn || schema.Dimension() < 1 {
		return ForecastFeatureSchema{}, nil, errors.New("featureExtractor 模式必须包含对数收益率特征")
	}
	if len(b.quantileProbabilities) == 0 {
		return ForecastFeatureSchema{}, nil, errors.New("quantileProbabilities 不能为空")
	}
	probabilities := slices.Clone(b.quantileProbabilities)
	for _, probability := range probabilities {
		if err := forecastValidateProbability(probability); err != nil {
			return ForecastFeatureSchema{}, nil, err
		}
	}
	slices.SortFunc(probabilities, forecastProbabilityOrder)
	probabilities = slices.CompactFunc(probabilities, func(left, right float64) bool {
		return forecastProbabilityOrder(left, right) == 0
	})
	return schema, probabilities, nil
}

// Build 校验设置并计算所有模拟预测。
func (b *AnalogReturnProjectionBuilder[S]) Build() (*AnalogReturnProjectionIndicator, error) {
	schema, probabilities, err := b.validate()
	if err != nil {
		return nil, err
	}
	series := b.stateIndicator.Series()
	prototype := num.Double(0)
	if series.Len() > 0 {
		prototype = series.Bar(0).Close
	}
	extractor := b.featureExtractor
	extractRuntime := func(state ReturnMomentState) ([]float64, error) {
		typed, ok := state.(S)
		if !ok {
			return nil, errors.New("状态类型不匹配")
		}
		features := make([]float64, schema.Dimension())
		if err := extractor.ExtractInto(typed, features, 0); err != nil {
			return nil, err
		}
		return features, nil
	}
	firstReturnCandidate := 0
	if b.returnIndicator.unstable > 1 {
		firstReturnCandidate = b.returnIndicator.unstable - 1
	}
	unstable := max(b.stateIndicator.UnstableBars(), firstReturnCandidate) + b.minimumNeighborCount - 1 + b.horizon
	forecasts := make([]Forecast, series.Len())
	for index := range forecasts {
		forecasts[index] = unstableForecast(index, b.horizon)
		if index < unstable {
			continue
		}
		usableFeatures := func(state ReturnMomentState, expectedIndex int) []float64 {
			if state == nil {
				return nil
			}
			moments := state.MomentValues()
			if !moments.Stable || moments.SourceIndex != expectedIndex || moments.Representation != LogarithmicReturn || schema.Representation != moments.Representation {
				return nil
			}
			features, err := extractRuntime(state)
			if err != nil || len(features) != schema.Dimension() {
				return nil
			}
			for _, feature := range features {
				if !finite64(feature) {
					return nil
				}
			}
			return features
		}
		currentFeatures := usableFeatures(b.stateIndicator.Value(index), index)
		if currentFeatures == nil {
			continue
		}
		cumulativeReturn := func(candidateIndex int) (num.Num, bool) {
			if candidateIndex+1 < b.returnIndicator.unstable {
				return num.NaN(), false
			}
			cumulative := prototype.FromFloat(0)
			for offset := 1; offset <= b.horizon; offset++ {
				value, err := forecastCoerce(prototype, b.returnIndicator.Value(candidateIndex+offset), "log return")
				if err != nil {
					return num.NaN(), false
				}
				cumulative = cumulative.Add(value)
				if !finiteNumber(cumulative) {
					return num.NaN(), false
				}
			}
			return cumulative, true
		}
		lastCandidate := index - b.horizon
		firstCandidate := max(0, lastCandidate-b.lookbackBarCount+1)
		candidates := make([]analogCandidate, 0, b.lookbackBarCount)
		for candidateIndex := firstCandidate; candidateIndex <= lastCandidate; candidateIndex++ {
			candidateFeatures := usableFeatures(b.stateIndicator.Value(candidateIndex), candidateIndex)
			if candidateFeatures == nil {
				continue
			}
			realized, ok := cumulativeReturn(candidateIndex)
			if !ok {
				continue
			}
			candidates = append(candidates, analogCandidate{index: candidateIndex, features: candidateFeatures, realizedReturn: realized})
		}
		if len(candidates) < b.minimumNeighborCount {
			continue
		}
		if !analogAssignDistances(candidates, currentFeatures, schema.Dimension(), b.standardizeFeatures) {
			continue
		}
		slices.SortFunc(candidates, func(left, right analogCandidate) int {
			if left.distance < right.distance {
				return -1
			}
			if left.distance > right.distance {
				return 1
			}
			return left.index - right.index
		})
		selectedCount := min(b.neighborCount, len(candidates))
		if selectedCount < b.minimumNeighborCount {
			continue
		}
		forecasts[index] = analogSummarize(index, b.horizon, prototype, candidates[:selectedCount], probabilities)
	}
	values := Values[Forecast]{series: series, values: forecasts, unstable: unstable}
	return &AnalogReturnProjectionIndicator{
		ForecastProjection: newForecastProjection(values, b.horizon), stateIndicator: &analogStateRuntime[S]{state: b.stateIndicator},
		returnIndicator: b.returnIndicator, horizon: b.horizon, lookbackBarCount: b.lookbackBarCount,
		neighborCount: b.neighborCount, minimumNeighborCount: b.minimumNeighborCount,
		standardizeFeatures: b.standardizeFeatures, quantileProbabilities: probabilities,
	}, nil
}

// NewAnalogReturnProjectionIndicator 使用默认设置和指定持有期创建模拟预测指标。
func NewAnalogReturnProjectionIndicator[S ReturnMomentState](stateIndicator TypedReturnForecastStateIndicator[S], horizon int) (*AnalogReturnProjectionIndicator, error) {
	builder, err := NewAnalogReturnProjectionBuilder(stateIndicator)
	if err != nil {
		return nil, err
	}
	return builder.Horizon(horizon).Build()
}

func analogAssignDistances(candidates []analogCandidate, current []float64, dimension int, standardize bool) bool {
	if !standardize {
		for i := range candidates {
			distance := analogEuclideanDistance(candidates[i].features, current)
			if !finite64(distance) {
				return false
			}
			candidates[i].distance = distance
		}
		return true
	}
	means := make([]float64, dimension)
	sumSquaredDifferences := make([]float64, dimension)
	count := 0
	for i := range candidates {
		count++
		for featureIndex := range dimension {
			value := candidates[i].features[featureIndex]
			difference := value - means[featureIndex]
			means[featureIndex] += difference / float64(count)
			sumSquaredDifferences[featureIndex] += elliottStrictMul(difference, value-means[featureIndex])
			if !finite64(means[featureIndex]) || !finite64(sumSquaredDifferences[featureIndex]) {
				return false
			}
		}
	}
	scales := make([]float64, dimension)
	for featureIndex := range dimension {
		scales[featureIndex] = math.Sqrt(sumSquaredDifferences[featureIndex] / float64(len(candidates)))
		if !finite64(scales[featureIndex]) {
			return false
		}
	}
	for i := range candidates {
		candidateVector := make([]float64, dimension)
		currentVector := make([]float64, dimension)
		for featureIndex := range dimension {
			scale := scales[featureIndex]
			if scale == 0 {
				candidateVector[featureIndex] = 0
				currentVector[featureIndex] = 0
			} else {
				candidateVector[featureIndex] = (candidates[i].features[featureIndex] - means[featureIndex]) / scale
				currentVector[featureIndex] = (current[featureIndex] - means[featureIndex]) / scale
			}
		}
		distance := analogEuclideanDistance(candidateVector, currentVector)
		if !finite64(distance) {
			return false
		}
		candidates[i].distance = distance
	}
	return true
}

func analogWeightedQuantile(sortedValues []analogWeightedReturn, probability float64) num.Num {
	cumulative := 0.0
	for _, value := range sortedValues {
		cumulative += value.primitiveWeight
		if cumulative >= probability {
			return value.value
		}
	}
	return sortedValues[len(sortedValues)-1].value
}

func analogSummarize(index, horizon int, prototype num.Num, neighbors []analogCandidate, probabilities []float64) Forecast {
	nearest := neighbors[0].distance
	weightTotal := 0.0
	weights := make([]float64, len(neighbors))
	for i := range neighbors {
		weights[i] = math.Exp(-(neighbors[i].distance - nearest))
		weightTotal += weights[i]
	}
	if !finite64(weightTotal) || weightTotal <= 0 {
		return unstableForecast(index, horizon)
	}
	weightedReturns := make([]analogWeightedReturn, 0, len(neighbors))
	numericWeightTotal := prototype.FromFloat(0)
	valueScale := prototype.FromFloat(0)
	for i := range neighbors {
		primitiveWeight := weights[i] / weightTotal
		rawWeight := elliottMonteCarloNumOfFloat(prototype, weights[i])
		if primitiveWeight <= 0 || !finiteNumber(rawWeight) || rawWeight.IsZero() {
			return unstableForecast(index, horizon)
		}
		value, err := forecastCoerce(prototype, neighbors[i].realizedReturn, "realized return")
		if err != nil {
			return unstableForecast(index, horizon)
		}
		weightedReturns = append(weightedReturns, analogWeightedReturn{value, primitiveWeight, rawWeight})
		numericWeightTotal = numericWeightTotal.Add(rawWeight)
		magnitude := value.Abs()
		if valueScale.Less(magnitude) {
			valueScale = magnitude
		}
	}
	if !finiteNumber(numericWeightTotal) || !prototype.FromFloat(0).Less(numericWeightTotal) {
		return unstableForecast(index, horizon)
	}
	mean, standardDeviation := prototype.FromFloat(0), prototype.FromFloat(0)
	if !valueScale.IsZero() {
		scaledValueTotal := prototype.FromFloat(0)
		for _, weighted := range weightedReturns {
			scaledValueTotal = scaledValueTotal.Add(weighted.value.Div(valueScale).Mul(weighted.rawWeight))
		}
		scaledMean := scaledValueTotal.Div(numericWeightTotal)
		mean = scaledMean.Mul(valueScale)
		if !finiteNumber(mean) || mean.IsZero() && !scaledMean.IsZero() {
			return unstableForecast(index, horizon)
		}
		scaledSquares := prototype.FromFloat(0)
		for _, weighted := range weightedReturns {
			scaledDeviation := weighted.value.Div(valueScale).Sub(scaledMean)
			scaledSquares = scaledSquares.Add(scaledDeviation.Mul(scaledDeviation).Mul(weighted.rawWeight))
		}
		scaledVariance := scaledSquares.Div(numericWeightTotal)
		if !finiteNumber(scaledVariance) || scaledVariance.Less(prototype.FromFloat(0)) {
			return unstableForecast(index, horizon)
		}
		scaledSD := prototype.FromFloat(0)
		if !scaledVariance.IsZero() {
			scaledSD = scaledVariance.Sqrt()
		}
		standardDeviation = valueScale.Mul(scaledSD)
		if !finiteNumber(standardDeviation) || standardDeviation.IsZero() && !scaledSD.IsZero() {
			return unstableForecast(index, horizon)
		}
	}
	slices.SortFunc(weightedReturns, func(left, right analogWeightedReturn) int {
		if left.value.Less(right.value) {
			return -1
		}
		if right.value.Less(left.value) {
			return 1
		}
		return 0
	})
	median := analogWeightedQuantile(weightedReturns, .5)
	quantiles := make(map[float64]num.Num, len(probabilities))
	for _, probability := range probabilities {
		if probability == .5 {
			quantiles[probability] = median
		} else {
			quantiles[probability] = analogWeightedQuantile(weightedReturns, probability)
		}
	}
	support, _ := NewEmpiricalForecastSupport(len(neighbors))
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

func (a *AnalogReturnProjectionIndicator) ReturnRepresentation() ReturnRepresentation {
	return LogarithmicReturn
}
func (a *AnalogReturnProjectionIndicator) RestartsAfterHeadAdvance() bool {
	return a.stateIndicator.RestartsAfterHeadAdvance()
}
