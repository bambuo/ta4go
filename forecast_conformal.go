package ta

import (
	"errors"
	"math"
	"slices"

	"github.com/biuware/ta4go/num"
)

// RollingConformalForecastProjectionIndicator 使用已到期预测的绝对中位误差进行有限样本共形校准。
type RollingConformalForecastProjectionIndicator struct {
	*ForecastProjection
	baseForecast              ForecastProjectionIndicator
	realizedValue             func(int) num.Num
	calibrationWindow         int
	minimumFiniteSampleCount  int
	targetCoverage            float64
	realizationDecisionWarmup int
}

func (r *RollingConformalForecastProjectionIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("RollingConformalForecastProjectionIndicator").WithOrderedParameters([]ComponentParameter{
		{"horizon", r.Horizon}, {"calibrationWindow", r.calibrationWindow},
		{"minimumFiniteSampleCount", r.minimumFiniteSampleCount},
		{"targetCoverage", descriptorNumberText(num.Double(r.targetCoverage))},
		{"realizationDecisionWarmup", r.realizationDecisionWarmup},
	}).AddComponent(forecastSourceDescriptor(r.baseForecast)).Build()
}

type rollingConformalBuilderState struct {
	baseForecast      ForecastProjectionIndicator
	seriesAnchor      *Series
	realizationWarmup int
	realizedValue     func(int) num.Num
	targetCoverage    float64
	calibrationWindow int
	minimumCount      int
}

func rollingConformalSupportsCoverage(scoreCount int, coverage float64) bool {
	return math.Ceil((float64(scoreCount)+1)*coverage) <= float64(scoreCount)
}

func rollingConformalMinimumCount(configured, calibrationWindow int, coverage float64) (int, error) {
	if !rollingConformalSupportsCoverage(calibrationWindow, coverage) {
		return 0, errors.New("calibrationWindow 对 targetCoverage 过小")
	}
	low, high := configured, calibrationWindow
	for low < high {
		middle := low + (high-low)/2
		if rollingConformalSupportsCoverage(middle, coverage) {
			high = middle
		} else {
			low = middle + 1
		}
	}
	return low, nil
}

func (b *rollingConformalBuilderState) validate() error {
	if b.baseForecast.GetHorizon() < 1 {
		return errors.New("baseForecast horizon 必须大于等于一")
	}
	if !finite64(b.targetCoverage) || b.targetCoverage <= 0 || b.targetCoverage >= 1 {
		return errors.New("targetCoverage 必须位于 (0, 1)")
	}
	if b.calibrationWindow < 1 || b.minimumCount < 1 || b.minimumCount > b.calibrationWindow {
		return errors.New("calibrationWindow 必须不小于 minimumCalibrationCount 且两者都大于等于一")
	}
	if !rollingConformalSupportsCoverage(b.calibrationWindow, b.targetCoverage) {
		return errors.New("calibrationWindow 对 targetCoverage 过小")
	}
	return nil
}

// RollingConformalForecastProjectionBuilder 配置通用价值预测的滚动共形校准。
type RollingConformalForecastProjectionBuilder struct {
	state *rollingConformalBuilderState
}

// NewRollingConformalForecastProjectionBuilder 创建通用滚动共形构建器。
func NewRollingConformalForecastProjectionBuilder(baseForecast ForecastProjectionIndicator, realizedValueIndicator Indicator) (*RollingConformalForecastProjectionBuilder, error) {
	if baseForecast == nil {
		return nil, errors.New("baseForecast 不能为空")
	}
	if realizedValueIndicator.series == nil {
		return nil, errors.New("realizedValueIndicator 不能为空")
	}
	if baseForecast.Series() != realizedValueIndicator.series {
		return nil, errors.New("baseForecast 与 realizedValueIndicator 必须使用同一行情序列")
	}
	horizon := baseForecast.GetHorizon()
	decisionWarmup := max(0, realizedValueIndicator.unstable-horizon)
	return &RollingConformalForecastProjectionBuilder{state: &rollingConformalBuilderState{
		baseForecast: baseForecast, seriesAnchor: realizedValueIndicator.series, realizationWarmup: decisionWarmup,
		realizedValue:  func(decision int) num.Num { return realizedValueIndicator.Value(decision + horizon) },
		targetCoverage: .90, calibrationWindow: 252, minimumCount: 30,
	}}, nil
}

func (b *RollingConformalForecastProjectionBuilder) TargetCoverage(value float64) *RollingConformalForecastProjectionBuilder {
	b.state.targetCoverage = value
	return b
}
func (b *RollingConformalForecastProjectionBuilder) CalibrationWindow(value int) *RollingConformalForecastProjectionBuilder {
	b.state.calibrationWindow = value
	return b
}
func (b *RollingConformalForecastProjectionBuilder) MinimumCalibrationCount(value int) *RollingConformalForecastProjectionBuilder {
	b.state.minimumCount = value
	return b
}

// Build 校验配置并计算共形校准预测。
func (b *RollingConformalForecastProjectionBuilder) Build() (*RollingConformalForecastProjectionIndicator, error) {
	return buildRollingConformal(b.state)
}

// RollingConformalReturnBuilder 配置累计对数收益预测的滚动共形校准。
type RollingConformalReturnBuilder struct {
	state *rollingConformalBuilderState
}

// NewRollingConformalCumulativeLogReturnBuilder 创建累计对数收益语义的校准构建器。
func NewRollingConformalCumulativeLogReturnBuilder(baseForecast ReturnForecastProjectionIndicator, logReturns Indicator) (*RollingConformalReturnBuilder, error) {
	if baseForecast == nil {
		return nil, errors.New("baseForecast 不能为空")
	}
	if logReturns.series == nil {
		return nil, errors.New("logReturns 不能为空")
	}
	if baseForecast.ReturnRepresentation() != LogarithmicReturn {
		return nil, errors.New("baseForecast 与 logReturns 必须使用 LOG 收益率表示")
	}
	if baseForecast.Series() != logReturns.series {
		return nil, errors.New("baseForecast 与 logReturns 必须使用同一行情序列")
	}
	horizon := baseForecast.GetHorizon()
	decisionWarmup := max(0, logReturns.unstable-1)
	prototype := logReturns.series.Bar(0).Close
	return &RollingConformalReturnBuilder{state: &rollingConformalBuilderState{
		baseForecast: baseForecast, seriesAnchor: logReturns.series, realizationWarmup: decisionWarmup,
		realizedValue: func(decision int) num.Num {
			result := prototype.FromFloat(0)
			for offset := 1; offset <= horizon; offset++ {
				value, err := forecastCoerce(prototype, logReturns.Value(decision+offset), "log return")
				if err != nil {
					return num.NaN()
				}
				result = result.Add(value)
				if !finiteNumber(result) {
					return num.NaN()
				}
			}
			return result
		},
		targetCoverage: .90, calibrationWindow: 252, minimumCount: 30,
	}}, nil
}

func (b *RollingConformalReturnBuilder) TargetCoverage(value float64) *RollingConformalReturnBuilder {
	b.state.targetCoverage = value
	return b
}
func (b *RollingConformalReturnBuilder) CalibrationWindow(value int) *RollingConformalReturnBuilder {
	b.state.calibrationWindow = value
	return b
}
func (b *RollingConformalReturnBuilder) MinimumCalibrationCount(value int) *RollingConformalReturnBuilder {
	b.state.minimumCount = value
	return b
}

// Build 返回保留 LOG 收益率语义的滚动共形预测指标。
func (b *RollingConformalReturnBuilder) Build() (ReturnForecastProjectionIndicator, error) {
	delegate, err := buildRollingConformal(b.state)
	if err != nil {
		return nil, err
	}
	return &rollingConformalReturnProjection{delegate}, nil
}

type rollingConformalReturnProjection struct {
	delegate *RollingConformalForecastProjectionIndicator
}

func (r *rollingConformalReturnProjection) Value(index int) Forecast { return r.delegate.Value(index) }
func (r *rollingConformalReturnProjection) UnstableBars() int        { return r.delegate.UnstableBars() }
func (r *rollingConformalReturnProjection) GetHorizon() int          { return r.delegate.GetHorizon() }
func (r *rollingConformalReturnProjection) Series() *Series          { return r.delegate.Series() }
func (r *rollingConformalReturnProjection) ReturnRepresentation() ReturnRepresentation {
	return LogarithmicReturn
}

func buildRollingConformal(state *rollingConformalBuilderState) (*RollingConformalForecastProjectionIndicator, error) {
	if state == nil {
		return nil, errors.New("滚动共形构建器不能为空")
	}
	if err := state.validate(); err != nil {
		return nil, err
	}
	minimum, err := rollingConformalMinimumCount(state.minimumCount, state.calibrationWindow, state.targetCoverage)
	if err != nil {
		return nil, err
	}
	horizon := state.baseForecast.GetHorizon()
	series := state.seriesAnchor
	unstable := max(state.baseForecast.UnstableBars(), state.realizationWarmup) + horizon + minimum - 1
	forecasts := make([]Forecast, series.Len())
	for index := range forecasts {
		forecasts[index] = unstableForecast(index, horizon)
		if index < unstable {
			continue
		}
		current := state.baseForecast.Value(index)
		if current.DecisionIndex != index || current.Horizon != horizon || !current.Stable {
			continue
		}
		hasNonMedian := false
		for probability := range current.quantiles {
			if probability != .5 {
				hasNonMedian = true
				break
			}
		}
		if !hasNonMedian {
			continue
		}
		prototype := current.Mean
		lastMatured := index - horizon
		firstUsable := max(state.baseForecast.UnstableBars(), state.realizationWarmup)
		firstDecision := max(max(firstUsable, lastMatured-state.calibrationWindow+1), 0)
		scores := make([]num.Num, 0, state.calibrationWindow)
		for decision := firstDecision; decision <= lastMatured; decision++ {
			historical := state.baseForecast.Value(decision)
			if historical.DecisionIndex != decision || historical.Horizon != horizon || !historical.Stable {
				continue
			}
			median, err := forecastCoerce(prototype, historical.Median, "median")
			if err != nil {
				continue
			}
			realized, err := forecastCoerce(prototype, state.realizedValue(decision), "realized value")
			if err != nil {
				continue
			}
			score := realized.Sub(median).Abs()
			if finiteNumber(score) {
				scores = append(scores, score)
			}
		}
		if len(scores) < minimum {
			continue
		}
		slices.SortFunc(scores, func(left, right num.Num) int {
			if left.Less(right) {
				return -1
			}
			if right.Less(left) {
				return 1
			}
			return 0
		})
		rank := int(math.Ceil((float64(len(scores)) + 1) * state.targetCoverage))
		if rank < 1 || rank > len(scores) {
			continue
		}
		adjustment := scores[rank-1]
		if adjustment.FromFloat(0).Less(adjustment) && current.StandardDeviation.IsZero() {
			continue
		}
		forecasts[index] = rollingConformalWiden(current, adjustment, prototype, horizon)
	}
	values := Values[Forecast]{series: series, values: forecasts, unstable: unstable}
	return &RollingConformalForecastProjectionIndicator{
		ForecastProjection: newForecastProjection(values, horizon), baseForecast: state.baseForecast,
		realizedValue: state.realizedValue, calibrationWindow: state.calibrationWindow,
		minimumFiniteSampleCount: minimum, targetCoverage: state.targetCoverage, realizationDecisionWarmup: state.realizationWarmup,
	}, nil
}

func rollingConformalWiden(base Forecast, adjustment, prototype num.Num, horizon int) Forecast {
	widened := make(map[float64]num.Num, len(base.quantiles))
	for probability, raw := range base.quantiles {
		value, err := forecastCoerce(prototype, raw, "quantile value")
		if err != nil {
			return unstableForecast(base.DecisionIndex, horizon)
		}
		if probability < .5 {
			value = value.Sub(adjustment)
		} else if probability > .5 {
			value = value.Add(adjustment)
		}
		if !finiteNumber(value) {
			return unstableForecast(base.DecisionIndex, horizon)
		}
		widened[probability] = value
	}
	builder, err := NewForecastBuilder(base.DecisionIndex, horizon, prototype, base.Support())
	if err != nil {
		return unstableForecast(base.DecisionIndex, horizon)
	}
	result, err := builder.Mean(base.Mean).Median(base.Median).StandardDeviation(base.StandardDeviation).Quantiles(widened).Build()
	if err != nil {
		return unstableForecast(base.DecisionIndex, horizon)
	}
	return result
}
