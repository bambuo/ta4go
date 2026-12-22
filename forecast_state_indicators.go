package ta

import (
	"errors"
	"math"
	"slices"

	"github.com/biuware/ta4go/num"
)

// ForecastStateIndicator 是预测指标所消费的状态序列公共能力。
type ForecastStateIndicator interface {
	UnstableBars() int
	RestartsAfterHeadAdvance() bool
}

// ReturnForecastStateIndicator 提供与收益率预测投影对接的强类型状态。
type ReturnForecastStateIndicator interface {
	ForecastStateIndicator
	StateValue(index int) ReturnMomentState
	ReturnIndicator() Indicator
	ReturnRepresentation() ReturnRepresentation
	Series() *Series
}

// TypedReturnForecastStateIndicator 供泛型算法保留具体收益率状态类型。
type TypedReturnForecastStateIndicator[S ReturnMomentState] interface {
	ForecastStateIndicator
	Value(index int) S
	ReturnIndicator() Indicator
	ReturnRepresentation() ReturnRepresentation
	Series() *Series
}

// KinematicForecastStateIndicator 提供恒定速度卡尔曼预测状态。
type KinematicForecastStateIndicator interface {
	ForecastStateIndicator
	KinematicStateValue(index int) KinematicKalmanForecastState
}

// EWMAReturnForecastStateIndicator 包装指数加权收益预测状态。
type EWMAReturnForecastStateIndicator struct {
	states             Values[ReturnForecastState]
	returnIndicator    Indicator
	initializationBars int
	decayFactor        float64
	driftMode          EWMADriftMode
}

// NewEWMAReturnForecastStateIndicator 使用默认三十根初始化 K 线、衰减 0.94 和零漂移创建状态指标。
func NewEWMAReturnForecastStateIndicator(logReturns Indicator) *EWMAReturnForecastStateIndicator {
	return NewEWMAReturnForecastStateIndicatorWith(logReturns, 30, .94, EWMADriftZero)
}

// NewEWMAReturnForecastStateIndicatorWith 创建指数加权对数收益率状态指标。
func NewEWMAReturnForecastStateIndicatorWith(logReturns Indicator, initializationBars int, decay float64, mode EWMADriftMode) *EWMAReturnForecastStateIndicator {
	if logReturns.series == nil {
		panic("收益率状态指标需要有效行情")
	}
	if mode > EWMADriftRollingMean {
		panic("指数加权收益预测的漂移模式无效")
	}
	if initializationBars < 1 {
		panic("initializationBarCount 必须大于等于一")
	}
	if math.IsNaN(decay) || decay <= 0 || decay >= 1 {
		panic("decayFactor 必须位于 (0, 1)")
	}
	states := EWMAReturnForecastState(logReturns, initializationBars, decay, mode)
	return &EWMAReturnForecastStateIndicator{states: states, returnIndicator: logReturns,
		initializationBars: initializationBars, decayFactor: decay, driftMode: mode}
}

func (e *EWMAReturnForecastStateIndicator) Value(index int) ReturnForecastState {
	return e.states.Value(index)
}

func (e *EWMAReturnForecastStateIndicator) StateValue(index int) ReturnMomentState {
	return e.states.Value(index)
}

func (e *EWMAReturnForecastStateIndicator) UnstableBars() int { return e.states.UnstableBars() }

func (e *EWMAReturnForecastStateIndicator) RestartsAfterHeadAdvance() bool { return false }

func (e *EWMAReturnForecastStateIndicator) ReturnIndicator() Indicator { return e.returnIndicator }

func (e *EWMAReturnForecastStateIndicator) ReturnRepresentation() ReturnRepresentation {
	return LogarithmicReturn
}

func (e *EWMAReturnForecastStateIndicator) Series() *Series { return e.states.Series() }
func (e *EWMAReturnForecastStateIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("EwmaReturnForecastStateIndicator").WithOrderedParameters([]ComponentParameter{
		{"initializationBarCount", e.initializationBars}, {"decayFactor", descriptorNumberText(num.Double(e.decayFactor))},
		{"driftMode", forecastDriftModeName(e.driftMode)},
	}).AddComponent(e.returnIndicator.serializationChild()).Build()
}

// KinematicKalmanForecastStateIndicator 暴露不可变的恒定速度卡尔曼状态序列。
type KinematicKalmanForecastStateIndicator struct {
	states               Values[KinematicKalmanForecastState]
	value                Indicator
	process, measurement Indicator
}

func forecastSeriesPrototype(series *Series) (num.Num, error) {
	if series == nil || series.Len() == 0 {
		return num.NaN(), errors.New("行情序列不能为空")
	}
	return series.Bar(0).Close, nil
}

// NewKinematicKalmanForecastStateIndicator 使用指定正噪声方差创建状态指标。
func NewKinematicKalmanForecastStateIndicator(value Indicator, processNoise, measurementNoise float64) (*KinematicKalmanForecastStateIndicator, error) {
	prototype, err := forecastSeriesPrototype(value.series)
	if err != nil {
		return nil, err
	}
	if math.IsNaN(processNoise) || math.IsInf(processNoise, 0) || processNoise <= 0 {
		return nil, errors.New("processNoise 必须为有限正数")
	}
	if math.IsNaN(measurementNoise) || math.IsInf(measurementNoise, 0) || measurementNoise <= 0 {
		return nil, errors.New("measurementNoise 必须为有限正数")
	}
	process := value.series.Constant(elliottMonteCarloNumOfFloat(prototype, processNoise))
	measurement := value.series.Constant(elliottMonteCarloNumOfFloat(prototype, measurementNoise))
	return NewKinematicKalmanForecastStateIndicatorWithNoise(value, process, measurement)
}

// NewKinematicKalmanForecastStateIndicatorWithNoise 使用动态噪声指标创建状态指标。
func NewKinematicKalmanForecastStateIndicatorWithNoise(value, processNoise, measurementNoise Indicator) (*KinematicKalmanForecastStateIndicator, error) {
	if value.series == nil || processNoise.series != value.series || measurementNoise.series != value.series {
		return nil, errors.New("观测值与噪声指标必须来自同一行情序列")
	}
	filter := value.KinematicKalmanWith(processNoise, measurementNoise)
	states := make([]KinematicKalmanForecastState, value.series.Len())
	for i := range states {
		state := filter.States.Value(i)
		if state.Stable {
			converted, err := StableKinematicKalmanForecastState(state.Index, state.Observations,
				state.Position, state.Velocity, state.PositionVariance, state.Covariance,
				state.VelocityVariance, state.ProcessNoise, state.MeasurementNoise)
			if err == nil {
				states[i] = converted
				continue
			}
		}
		states[i] = UnstableKinematicKalmanForecastState(state.Index, state.Observations)
	}
	return &KinematicKalmanForecastStateIndicator{states: Values[KinematicKalmanForecastState]{
		series: value.series, values: states, unstable: filter.States.UnstableBars(),
	}, value: value, process: processNoise, measurement: measurementNoise}, nil
}

// NewDefaultKinematicKalmanForecastStateIndicator 使用默认噪声方差创建状态指标。
func NewDefaultKinematicKalmanForecastStateIndicator(value Indicator) (*KinematicKalmanForecastStateIndicator, error) {
	return NewKinematicKalmanForecastStateIndicator(value, 1e-4, 1e-3)
}

func (k *KinematicKalmanForecastStateIndicator) Value(index int) KinematicKalmanForecastState {
	return k.states.Value(index)
}

func (k *KinematicKalmanForecastStateIndicator) KinematicStateValue(index int) KinematicKalmanForecastState {
	return k.states.Value(index)
}

func (k *KinematicKalmanForecastStateIndicator) UnstableBars() int { return k.states.UnstableBars() }

func (k *KinematicKalmanForecastStateIndicator) RestartsAfterHeadAdvance() bool { return false }

func (k *KinematicKalmanForecastStateIndicator) Series() *Series { return k.states.Series() }
func (k *KinematicKalmanForecastStateIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("KinematicKalmanForecastStateIndicator").
		AddComponent(k.value.serializationChild()).AddComponent(forecastNoiseDescriptor(k.process)).
		AddComponent(forecastNoiseDescriptor(k.measurement)).Build()
}

func forecastNoiseDescriptor(indicator Indicator) *ComponentDescriptor {
	child := indicator.serializationChild()
	if child != nil && child.GetType() == "KalmanNoiseIndicator" {
		return child
	}
	return NewComponentDescriptorBuilder().WithType("KalmanNoiseIndicator").
		WithOrderedParameters([]ComponentParameter{{"scalingFactor", "1"}}).AddComponent(child).Build()
}

// States 返回状态切片的独立副本，供报告和兼容测试读取。
func (k *KinematicKalmanForecastStateIndicator) States() []KinematicKalmanForecastState {
	return slices.Clone(k.states.values)
}
