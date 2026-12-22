package ta

import (
	"errors"

	"github.com/biuware/ta4go/num"
)

// KinematicKalmanPriceForecastIndicator 将恒定速度卡尔曼状态投影为高斯观测分布。
type KinematicKalmanPriceForecastIndicator struct {
	*ForecastProjection
	stateIndicator KinematicForecastStateIndicator
}

// NewKinematicKalmanPriceForecastIndicator 创建固定持有期的解析高斯价格预测。
func NewKinematicKalmanPriceForecastIndicator(stateIndicator KinematicForecastStateIndicator, horizon int) (*KinematicKalmanPriceForecastIndicator, error) {
	if stateIndicator == nil {
		return nil, errors.New("stateIndicator 不能为空")
	}
	if horizon < 1 {
		return nil, errors.New("horizon 必须大于零")
	}
	var series *Series
	if s, ok := stateIndicator.(interface{ Series() *Series }); ok {
		series = s.Series()
	}
	if series == nil {
		return nil, errors.New("状态指标必须公开行情序列")
	}
	forecasts := make([]Forecast, series.Len())
	for index := range forecasts {
		state := stateIndicator.KinematicStateValue(index)
		forecasts[index] = kinematicPriceForecast(state, index, horizon)
	}
	values := Values[Forecast]{series: series, values: forecasts, unstable: stateIndicator.UnstableBars()}
	result := &KinematicKalmanPriceForecastIndicator{ForecastProjection: newForecastProjection(values, horizon), stateIndicator: stateIndicator}
	result.Forecasts.component = result.SerializationDescriptor()
	return result, nil
}

func (k *KinematicKalmanPriceForecastIndicator) SerializationDescriptor() *ComponentDescriptor {
	descriptor := ComponentDescriptorTypeOnly("UnknownIndicator")
	if source, ok := k.stateIndicator.(interface{ SerializationDescriptor() *ComponentDescriptor }); ok && source.SerializationDescriptor() != nil {
		descriptor = source.SerializationDescriptor()
	}
	return NewComponentDescriptorBuilder().WithType("KinematicKalmanPriceForecastIndicator").
		WithOrderedParameters([]ComponentParameter{{"horizon", k.Horizon}}).AddComponent(descriptor).Build()
}

func kinematicPriceForecast(state KinematicKalmanForecastState, index, horizon int) Forecast {
	if !state.Stable || state.SourceIndex != index {
		return unstableForecast(index, horizon)
	}
	prototype := state.Position
	horizonValue := elliottMonteCarloNumOfInt(prototype, int64(horizon))
	mean := state.Position.Add(state.Velocity.Mul(horizonValue))
	twoHorizon := horizonValue.Mul(prototype.FromFloat(2))
	propagated := state.PositionVariance.Add(state.PositionVelocityCovariance.Mul(twoHorizon)).
		Add(state.VelocityVariance.Mul(horizonValue.Mul(horizonValue)))
	horizonMinusOne := horizonValue.Sub(prototype.FromFloat(1))
	twoHorizonMinusOne := twoHorizon.Sub(prototype.FromFloat(1))
	squareSum := horizonMinusOne.Mul(horizonValue).Mul(twoHorizonMinusOne).Div(elliottMonteCarloNumOfInt(prototype, 6))
	processMultiplier := horizonValue.Add(squareSum)
	variance := propagated.Add(state.ProcessNoise.Mul(processMultiplier)).Add(state.MeasurementNoise)
	if !finiteNumber(mean) || !finiteNumber(variance) || variance.Less(prototype.FromFloat(0)) {
		return unstableForecast(index, horizon)
	}
	deviation := prototype.FromFloat(0)
	if !variance.IsZero() {
		deviation = variance.Sqrt()
	}
	if !finiteNumber(deviation) {
		return unstableForecast(index, horizon)
	}
	quantiles := make(map[float64]num.Num, len(normalQuantiles))
	for _, entry := range normalQuantiles {
		zScore := elliottMonteCarloNumOfFloat(prototype, entry.z)
		quantile := mean.Add(deviation.Mul(zScore))
		if finiteNumber(quantile) {
			quantiles[entry.p] = quantile
		}
	}
	support, _ := NewAnalyticForecastSupport("linear-gaussian-kalman-observation")
	builder, err := NewForecastBuilder(index, horizon, prototype, support)
	if err != nil {
		return unstableForecast(index, horizon)
	}
	result, err := builder.Mean(mean).Median(mean).StandardDeviation(deviation).Quantiles(quantiles).Build()
	if err != nil {
		return unstableForecast(index, horizon)
	}
	return result
}
