package ta

import (
	"errors"
	"math"
	"slices"

	"github.com/biuware/ta4go/num"
)

const (
	forecastRoughProxyEpsilon    = 1e-8
	forecastRoughMinimumHurst    = .01
	forecastRoughMaximumHurst    = .49
	forecastRoughMaxHorizonSteps = 100_000
)

// RoughVolatilityForecastStateIndicator 估计 EWMA 矩、粗糙度 Hurst 指数、对数波动率离散度与累计视野方差。
type RoughVolatilityForecastStateIndicator struct {
	returnIndicator    Indicator
	initializationBars int
	decayFactor        float64
	driftMode          EWMADriftMode
	roughnessWindow    int
	volOfVolWindow     int
	horizon            int
	states             Values[RoughVolatilityForecastState]
}

// RoughVolatilityForecastStateBuilder 配置粗波动状态模型。
type RoughVolatilityForecastStateBuilder struct {
	returnIndicator    Indicator
	initializationBars int
	decayFactor        float64
	driftMode          EWMADriftMode
	roughnessWindow    int
	volOfVolWindow     int
	horizon            int
}

// NewRoughVolatilityForecastStateBuilder 使用默认参数启动构建器。
func NewRoughVolatilityForecastStateBuilder(returnIndicator Indicator) *RoughVolatilityForecastStateBuilder {
	if returnIndicator.series == nil {
		panic("returnIndicator 不能为空")
	}
	return &RoughVolatilityForecastStateBuilder{
		returnIndicator: returnIndicator, initializationBars: 60, decayFactor: .94, driftMode: EWMADriftZero,
		roughnessWindow: 120, volOfVolWindow: 60, horizon: 5,
	}
}

func (b *RoughVolatilityForecastStateBuilder) InitializationBarCount(value int) *RoughVolatilityForecastStateBuilder {
	b.initializationBars = value
	return b
}
func (b *RoughVolatilityForecastStateBuilder) DecayFactor(value float64) *RoughVolatilityForecastStateBuilder {
	b.decayFactor = value
	return b
}
func (b *RoughVolatilityForecastStateBuilder) DriftMode(value EWMADriftMode) *RoughVolatilityForecastStateBuilder {
	b.driftMode = value
	return b
}
func (b *RoughVolatilityForecastStateBuilder) RoughnessWindow(value int) *RoughVolatilityForecastStateBuilder {
	b.roughnessWindow = value
	return b
}
func (b *RoughVolatilityForecastStateBuilder) VolOfVolWindow(value int) *RoughVolatilityForecastStateBuilder {
	b.volOfVolWindow = value
	return b
}
func (b *RoughVolatilityForecastStateBuilder) Horizon(value int) *RoughVolatilityForecastStateBuilder {
	b.horizon = value
	return b
}

func (b *RoughVolatilityForecastStateBuilder) validate() error {
	if b.returnIndicator.series == nil {
		return errors.New("returnIndicator 不能为空")
	}
	if b.initializationBars < 1 {
		return errors.New("initializationBarCount 必须大于等于一")
	}
	if !finite64(b.decayFactor) || b.decayFactor <= 0 || b.decayFactor >= 1 {
		return errors.New("decayFactor 必须位于 (0, 1)")
	}
	if b.driftMode > EWMADriftRollingMean {
		return errors.New("driftMode 无效")
	}
	if b.roughnessWindow < 3 {
		return errors.New("roughnessWindow 必须大于等于三")
	}
	if b.volOfVolWindow < 2 {
		return errors.New("volOfVolWindow 必须大于等于二")
	}
	if b.horizon < 1 || b.horizon > forecastRoughMaxHorizonSteps {
		return errors.New("horizon 必须位于 [1, 100000]")
	}
	return nil
}

func roughVolatilityNormalizedHurst(hurst float64, prototype num.Num) (num.Num, bool) {
	for decrement := range 49 {
		candidate := max(forecastRoughMinimumHurst, hurst-elliottStrictMul(float64(decrement), forecastRoughMinimumHurst))
		normalized := elliottMonteCarloNumOfFloat(prototype, candidate)
		if finiteNumber(normalized) && prototype.FromFloat(0).Less(normalized) && normalized.Less(elliottMonteCarloNumOfFloat(prototype, .5)) {
			return normalized, true
		}
	}
	return num.NaN(), false
}

// Build 校验设置并计算完整粗波动状态序列。
func (b *RoughVolatilityForecastStateBuilder) Build() (*RoughVolatilityForecastStateIndicator, error) {
	if err := b.validate(); err != nil {
		return nil, err
	}
	series := b.returnIndicator.series
	prototype := num.Double(0)
	if series.Len() > 0 {
		prototype = series.Bar(0).Close
	}
	epsilon := elliottMonteCarloNumOfFloat(prototype, forecastRoughProxyEpsilon)
	proxyValues := make([]num.Num, series.Len())
	for i := range proxyValues {
		proxyValues[i] = num.NaN()
		if i < b.returnIndicator.unstable {
			continue
		}
		value := b.returnIndicator.Value(i)
		if !finiteNumber(value) {
			continue
		}
		proxy := value.Abs().Add(epsilon).Log()
		if finiteNumber(proxy) {
			proxyValues[i] = proxy
		}
	}
	proxy := Indicator{series: series, values: proxyValues, unstable: b.returnIndicator.unstable}
	moments := NewEWMAReturnForecastStateIndicatorWith(b.returnIndicator, b.initializationBars, b.decayFactor, b.driftMode)
	hurst := proxy.HurstExponent(b.roughnessWindow)
	unstable := max(moments.UnstableBars(), max(hurst.UnstableBars(), proxy.unstable+b.volOfVolWindow-1))
	// 滚动方差只在整体状态通过预热后才首次读取，因此这里从中途开始建立累加器。
	proxyVariance := proxy.varianceFrom(b.volOfVolWindow, Population, unstable)
	prototype = proxyValuesPrototype(proxy, prototype)
	states := make([]RoughVolatilityForecastState, series.Len())
	for i := range states {
		base := moments.Value(i)
		observationCount := base.Observations
		if i < unstable || !base.Stable {
			states[i] = UnstableRoughVolatilityForecastState(i, observationCount)
			continue
		}
		hurstValue := monteCarloDoubleValue(hurst.Value(i))
		if !finite64(hurstValue) {
			states[i] = UnstableRoughVolatilityForecastState(i, observationCount)
			continue
		}
		hurstValue = max(forecastRoughMinimumHurst, min(forecastRoughMaximumHurst, hurstValue))
		variance := proxyVariance.Value(i)
		if !finiteNumber(variance) || variance.Less(variance.FromFloat(0)) {
			states[i] = UnstableRoughVolatilityForecastState(i, observationCount)
			continue
		}
		roughness, ok := roughVolatilityNormalizedHurst(hurstValue, prototype)
		if !ok {
			states[i] = UnstableRoughVolatilityForecastState(i, observationCount)
			continue
		}
		volOfVol := prototype.FromFloat(0)
		if !variance.IsZero() {
			volOfVol = variance.Sqrt()
		}
		normalizedHurst := monteCarloDoubleValue(roughness)
		forecasts := make([]num.Num, 0, b.horizon)
		if finiteNumber(base.Variance) && !base.Variance.Less(prototype.FromFloat(0)) && finite64(normalizedHurst) {
			forecasts = append(forecasts, base.Variance)
			for step := 2; step <= b.horizon; step++ {
				factor := math.Pow(float64(step), elliottStrictMul(2, normalizedHurst))
				if !finite64(factor) {
					forecasts = nil
					break
				}
				projected := base.Variance.Mul(elliottMonteCarloNumOfFloat(prototype, factor))
				if !finiteNumber(projected) || projected.Less(prototype.FromFloat(0)) || projected.IsZero() && !base.Variance.IsZero() {
					forecasts = nil
					break
				}
				forecasts = append(forecasts, projected)
			}
		}
		if !finiteNumber(roughness) || !finite64(normalizedHurst) || !finiteNumber(volOfVol) || len(forecasts) == 0 {
			states[i] = UnstableRoughVolatilityForecastState(i, observationCount)
			continue
		}
		returnMoments, err := StableReturnMoments(i, observationCount, LogarithmicReturn, base.Mean, base.Drift, base.Variance)
		if err != nil {
			states[i] = UnstableRoughVolatilityForecastState(i, observationCount)
			continue
		}
		state, err := StableRoughVolatilityForecastState(returnMoments, roughness, volOfVol, forecasts)
		if err != nil {
			states[i] = UnstableRoughVolatilityForecastState(i, observationCount)
			continue
		}
		states[i] = state
	}
	indicator := &RoughVolatilityForecastStateIndicator{
		returnIndicator: b.returnIndicator, initializationBars: b.initializationBars, decayFactor: b.decayFactor,
		driftMode: b.driftMode, roughnessWindow: b.roughnessWindow, volOfVolWindow: b.volOfVolWindow, horizon: b.horizon,
	}
	indicator.states = Values[RoughVolatilityForecastState]{series: series, values: states, unstable: unstable}
	return indicator, nil
}

func proxyValuesPrototype(proxy Indicator, fallback num.Num) num.Num {
	if proxy.series != nil && proxy.series.Len() > 0 {
		return proxy.series.Bar(0).Close
	}
	return fallback
}

// NewRoughVolatilityForecastStateIndicator 使用默认参数创建粗波动状态指标。
func NewRoughVolatilityForecastStateIndicator(logReturns Indicator) (*RoughVolatilityForecastStateIndicator, error) {
	return NewRoughVolatilityForecastStateBuilder(logReturns).Build()
}

func (r *RoughVolatilityForecastStateIndicator) Value(index int) RoughVolatilityForecastState {
	return r.states.Value(index)
}
func (r *RoughVolatilityForecastStateIndicator) StateValue(index int) ReturnMomentState {
	return r.states.Value(index)
}
func (r *RoughVolatilityForecastStateIndicator) UnstableBars() int              { return r.states.UnstableBars() }
func (r *RoughVolatilityForecastStateIndicator) RestartsAfterHeadAdvance() bool { return false }
func (r *RoughVolatilityForecastStateIndicator) ReturnIndicator() Indicator     { return r.returnIndicator }
func (r *RoughVolatilityForecastStateIndicator) ReturnRepresentation() ReturnRepresentation {
	return LogarithmicReturn
}
func (r *RoughVolatilityForecastStateIndicator) Series() *Series { return r.states.Series() }
func (r *RoughVolatilityForecastStateIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("RoughVolatilityForecastStateIndicator").WithOrderedParameters([]ComponentParameter{
		{"initializationBarCount", r.initializationBars}, {"decayFactor", descriptorNumberText(num.Double(r.decayFactor))},
		{"driftMode", forecastDriftModeName(r.driftMode)}, {"roughnessWindow", r.roughnessWindow},
		{"volOfVolWindow", r.volOfVolWindow}, {"horizon", r.horizon},
	}).AddComponent(r.returnIndicator.serializationChild()).Build()
}
func (r *RoughVolatilityForecastStateIndicator) States() []RoughVolatilityForecastState {
	return slices.Clone(r.states.values)
}
