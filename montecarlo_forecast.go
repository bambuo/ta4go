package ta

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/biuware/ta4go/num"
)

// MonteCarloReturnProjectionIndicator 是将终端累计对数收益率总结为经验分布的指标。
type MonteCarloReturnProjectionIndicator struct {
	*ForecastProjection
	simulation *monteCarloSimulation
}

// MonteCarloReturnProjectionBuilder 配置收益率蒙特卡洛投影。
type MonteCarloReturnProjectionBuilder struct {
	stateIndicator        ReturnForecastStateIndicator
	horizon               int
	iterationCount        int
	lookbackBarCount      int
	seed                  int64
	shockModel            ElliottShockModel
	volatilityUpdateMode  ElliottVolatilityUpdateMode
	volatilityDecayFactor float64
	quantileProbabilities []float64
	method                ElliottMonteCarloMethod
	forecastIndexes       []int
}

// NewMonteCarloReturnProjectionBuilder 使用默认设置创建构建器。
func NewMonteCarloReturnProjectionBuilder(stateIndicator ReturnForecastStateIndicator) *MonteCarloReturnProjectionBuilder {
	if stateIndicator == nil {
		panic("stateIndicator 不能为空")
	}
	return &MonteCarloReturnProjectionBuilder{
		stateIndicator: stateIndicator, horizon: 1, iterationCount: 1000, lookbackBarCount: 252, seed: 42,
		shockModel: ElliottShockStandardizedEmpirical, volatilityUpdateMode: ElliottVolatilityConstant,
		volatilityDecayFactor: .94, quantileProbabilities: slices.Clone(forecastDefaultProbabilities[:]),
	}
}

func (b *MonteCarloReturnProjectionBuilder) Horizon(value int) *MonteCarloReturnProjectionBuilder {
	b.horizon = value
	return b
}

func (b *MonteCarloReturnProjectionBuilder) IterationCount(value int) *MonteCarloReturnProjectionBuilder {
	b.iterationCount = value
	return b
}

func (b *MonteCarloReturnProjectionBuilder) LookbackBarCount(value int) *MonteCarloReturnProjectionBuilder {
	b.lookbackBarCount = value
	return b
}

func (b *MonteCarloReturnProjectionBuilder) Seed(value int64) *MonteCarloReturnProjectionBuilder {
	b.seed = value
	return b
}

func (b *MonteCarloReturnProjectionBuilder) ShockModel(value ElliottShockModel) *MonteCarloReturnProjectionBuilder {
	b.shockModel = value
	return b
}

func (b *MonteCarloReturnProjectionBuilder) VolatilityUpdateMode(value ElliottVolatilityUpdateMode) *MonteCarloReturnProjectionBuilder {
	b.volatilityUpdateMode = value
	return b
}

func (b *MonteCarloReturnProjectionBuilder) VolatilityDecayFactor(value float64) *MonteCarloReturnProjectionBuilder {
	b.volatilityDecayFactor = value
	return b
}

func (b *MonteCarloReturnProjectionBuilder) Quantiles(probabilities ...float64) *MonteCarloReturnProjectionBuilder {
	b.quantileProbabilities = slices.Clone(probabilities)
	return b
}

func (b *MonteCarloReturnProjectionBuilder) MonteCarloMethod(value ElliottMonteCarloMethod) *MonteCarloReturnProjectionBuilder {
	if value == nil {
		panic("monteCarloMethod 不能为空")
	}
	b.method = value
	return b
}

// ForecastIndexes 将计算范围限制到指定决策索引，省略时计算整个序列。
// 该入口供滚动校准等只需部分起点的调用方使用，未选索引保持不稳定预测。
func (b *MonteCarloReturnProjectionBuilder) ForecastIndexes(indexes ...int) *MonteCarloReturnProjectionBuilder {
	b.forecastIndexes = slices.Clone(indexes)
	return b
}

// Build 验证配置并在整个序列上计算预测。
func (b *MonteCarloReturnProjectionBuilder) Build() (*MonteCarloReturnProjectionIndicator, error) {
	settings, err := NewMonteCarloSettings(b.horizon, b.iterationCount, b.lookbackBarCount, b.seed, b.quantileProbabilities)
	if err != nil {
		return nil, err
	}
	method := b.method
	if method == nil {
		method, err = NewElliottShockPathMonteCarloMethod(b.shockModel, b.volatilityUpdateMode, b.volatilityDecayFactor)
		if err != nil {
			return nil, err
		}
	}
	simulation, err := newMonteCarloSimulation(b.stateIndicator, settings, method)
	if err != nil {
		return nil, err
	}
	series := simulation.returnIndicator.series
	forecasts := make([]Forecast, series.Len())
	if len(b.forecastIndexes) == 0 {
		for index := range forecasts {
			forecasts[index] = simulation.project(index, monteCarloIdentityMapper)
		}
	} else {
		for index := range forecasts {
			forecasts[index] = unstableForecast(index, settings.Horizon)
		}
		for _, index := range b.forecastIndexes {
			if index < 0 || index >= series.Len() {
				return nil, fmt.Errorf("预测索引 %d 超出行情范围", index)
			}
			forecasts[index] = simulation.project(index, monteCarloIdentityMapper)
		}
	}
	values := Values[Forecast]{series: series, values: forecasts, unstable: simulation.unstableBars()}
	return &MonteCarloReturnProjectionIndicator{ForecastProjection: newForecastProjection(values, settings.Horizon), simulation: simulation}, nil
}

// NewMonteCarloReturnProjectionIndicator 使用指定持有期和默认设置创建收益率预测。
func NewMonteCarloReturnProjectionIndicator(stateIndicator ReturnForecastStateIndicator, horizon int) (*MonteCarloReturnProjectionIndicator, error) {
	return NewMonteCarloReturnProjectionBuilder(stateIndicator).Horizon(horizon).Build()
}

// ReturnRepresentation 返回累计对数收益表示。
func (m *MonteCarloReturnProjectionIndicator) ReturnRepresentation() ReturnRepresentation {
	return LogarithmicReturn
}

// RestartsAfterHeadAdvance 报告状态在窗口前移后是否需要清空缓存。
func (m *MonteCarloReturnProjectionIndicator) RestartsAfterHeadAdvance() bool {
	return m.simulation.stateRestartsAfterHeadAdvance()
}

func (m *MonteCarloReturnProjectionIndicator) SerializationDescriptor() *ComponentDescriptor {
	return ComponentDescriptorTypeOnly("MonteCarloReturnProjectionIndicator")
}

func monteCarloDoubleValue(value num.Num) float64 {
	if !finiteNumber(value) {
		return math.NaN()
	}
	raw := value.Float64()
	if !finite64(raw) || raw == 0 && !value.IsZero() {
		return math.NaN()
	}
	if raw == 0 {
		return 0
	}
	return raw
}

func monteCarloTerminalPrice(price, cumulativeReturn, exponentLimit num.Num) (num.Num, bool) {
	if !finiteNumber(price) || !price.FromFloat(0).Less(price) || !finiteNumber(cumulativeReturn) {
		return num.NaN(), false
	}
	normalizedReturn, err := forecastCoerce(price, cumulativeReturn, "cumulative return")
	if err != nil || !finiteNumber(normalizedReturn) {
		return num.NaN(), false
	}
	if normalizedReturn.Abs().Less(exponentLimit) {
		// 继续执行指数和保护逻辑。
	} else if normalizedReturn.Abs().Equal(exponentLimit) {
		// 等于限制仍允许。
	} else {
		return num.NaN(), false
	}
	growth := normalizedReturn.Exp()
	if !finiteNumber(growth) {
		return num.NaN(), false
	}
	terminal := price.Mul(growth)
	if terminal.IsZero() && !growth.IsZero() || !finiteNumber(terminal) {
		return num.NaN(), false
	}
	return terminal, true
}

// MonteCarloPriceForecastIndicator 使用 IEEE-754 双精度内核模拟终端价格分布。
type MonteCarloPriceForecastIndicator struct {
	*ForecastProjection
	priceIndicator       Indicator
	stateIndicator       ReturnForecastStateIndicator
	settings             MonteCarloSettings
	kernel               *MonteCarloKernel
	restartsOnAdvance    bool
	approximateTolerance float64
}

// MonteCarloPriceForecastBuilder 配置精确双精度内核价格预测。
type MonteCarloPriceForecastBuilder struct {
	priceIndicator        Indicator
	stateIndicator        ReturnForecastStateIndicator
	horizon               int
	iterationCount        int
	lookbackBarCount      int
	seed                  int64
	shockModel            ElliottShockModel
	volatilityUpdateMode  ElliottVolatilityUpdateMode
	volatilityDecayFactor float64
	quantileProbabilities []float64
}

// NewMonteCarloPriceForecastBuilder 使用显式价格来源创建构建器。
func NewMonteCarloPriceForecastBuilder(priceIndicator Indicator, stateIndicator ReturnForecastStateIndicator) (*MonteCarloPriceForecastBuilder, error) {
	if priceIndicator.series == nil {
		return nil, errors.New("价格指标需要有效行情")
	}
	if _, err := monteCarloValidatedReturnIndicator(stateIndicator); err != nil {
		return nil, err
	}
	if priceIndicator.series != stateIndicator.Series() {
		return nil, errors.New("价格指标与状态指标必须使用同一行情序列")
	}
	return &MonteCarloPriceForecastBuilder{
		priceIndicator: priceIndicator, stateIndicator: stateIndicator, horizon: 1, iterationCount: 1000,
		lookbackBarCount: 252, seed: 42, shockModel: ElliottShockStandardizedEmpirical,
		volatilityUpdateMode: ElliottVolatilityConstant, volatilityDecayFactor: .94,
		quantileProbabilities: slices.Clone(forecastDefaultProbabilities[:]),
	}, nil
}

func monteCarloInferredPriceSource(stateIndicator ReturnForecastStateIndicator) (Indicator, error) {
	returns, err := monteCarloValidatedReturnIndicator(stateIndicator)
	if err != nil {
		return Indicator{}, err
	}
	if returns.source == nil {
		return Indicator{}, errors.New("stateIndicator 必须使用 LogReturnIndicator 才能推断价格来源")
	}
	return *returns.source, nil
}

// NewInferredMonteCarloPriceForecastBuilder 从状态的对数收益指标推断价格来源。
func NewInferredMonteCarloPriceForecastBuilder(stateIndicator ReturnForecastStateIndicator) (*MonteCarloPriceForecastBuilder, error) {
	price, err := monteCarloInferredPriceSource(stateIndicator)
	if err != nil {
		return nil, err
	}
	return NewMonteCarloPriceForecastBuilder(price, stateIndicator)
}

func (b *MonteCarloPriceForecastBuilder) Horizon(value int) *MonteCarloPriceForecastBuilder {
	b.horizon = value
	return b
}
func (b *MonteCarloPriceForecastBuilder) IterationCount(value int) *MonteCarloPriceForecastBuilder {
	b.iterationCount = value
	return b
}
func (b *MonteCarloPriceForecastBuilder) LookbackBarCount(value int) *MonteCarloPriceForecastBuilder {
	b.lookbackBarCount = value
	return b
}
func (b *MonteCarloPriceForecastBuilder) Seed(value int64) *MonteCarloPriceForecastBuilder {
	b.seed = value
	return b
}
func (b *MonteCarloPriceForecastBuilder) ShockModel(value ElliottShockModel) *MonteCarloPriceForecastBuilder {
	b.shockModel = value
	return b
}
func (b *MonteCarloPriceForecastBuilder) VolatilityUpdateMode(value ElliottVolatilityUpdateMode) *MonteCarloPriceForecastBuilder {
	b.volatilityUpdateMode = value
	return b
}
func (b *MonteCarloPriceForecastBuilder) VolatilityDecayFactor(value float64) *MonteCarloPriceForecastBuilder {
	b.volatilityDecayFactor = value
	return b
}
func (b *MonteCarloPriceForecastBuilder) Quantiles(probabilities ...float64) *MonteCarloPriceForecastBuilder {
	b.quantileProbabilities = slices.Clone(probabilities)
	return b
}

// MonteCarloMethod 切换到自定义方法的价格预测构建器，并保留当前预算设置。
func (b *MonteCarloPriceForecastBuilder) MonteCarloMethod(method ElliottMonteCarloMethod) *CustomMonteCarloPriceForecastBuilder {
	return newCustomMonteCarloPriceForecastBuilder(b.priceIndicator, b.stateIndicator, method,
		b.horizon, b.iterationCount, b.lookbackBarCount, b.seed, b.quantileProbabilities)
}

// Build 构建并计算精确价格预测。
func (b *MonteCarloPriceForecastBuilder) Build() (*MonteCarloPriceForecastIndicator, error) {
	settings, err := NewMonteCarloSettings(b.horizon, b.iterationCount, b.lookbackBarCount, b.seed, b.quantileProbabilities)
	if err != nil {
		return nil, err
	}
	returnIndicator, err := monteCarloValidatedReturnIndicator(b.stateIndicator)
	if err != nil {
		return nil, err
	}
	internalKernel, err := newMonteCarloKernel(settings, b.shockModel, b.volatilityUpdateMode, b.volatilityDecayFactor)
	if err != nil {
		return nil, err
	}
	kernel := &MonteCarloKernel{kernel: internalKernel}
	series := b.priceIndicator.series
	unstable := max(b.priceIndicator.UnstableBars(), max(b.stateIndicator.UnstableBars(), returnIndicator.UnstableBars()+settings.LookbackBarCount-1))
	forecasts := make([]Forecast, series.Len())
	projection := newForecastProjection(Values[Forecast]{series: series, values: forecasts, unstable: unstable}, settings.Horizon)
	indicator := &MonteCarloPriceForecastIndicator{
		ForecastProjection: projection, priceIndicator: b.priceIndicator, stateIndicator: b.stateIndicator,
		settings: settings, kernel: kernel, restartsOnAdvance: b.stateIndicator.RestartsAfterHeadAdvance(),
		approximateTolerance: AccelerationApproximateTolerance(),
	}
	for index := range forecasts {
		if accelerated, ok := accelerationBatchValue(indicator, index); ok {
			forecasts[index] = accelerated.(Forecast)
		} else {
			forecasts[index] = indicator.cpuForecast(index)
		}
	}
	return indicator, nil
}

// NewMonteCarloPriceForecastIndicator 使用显式价格和默认设置创建固定持有期价格预测。
func NewMonteCarloPriceForecastIndicator(priceIndicator Indicator, stateIndicator ReturnForecastStateIndicator, horizon int) (*MonteCarloPriceForecastIndicator, error) {
	builder, err := NewMonteCarloPriceForecastBuilder(priceIndicator, stateIndicator)
	if err != nil {
		return nil, err
	}
	return builder.Horizon(horizon).Build()
}

// NewInferredMonteCarloPriceForecastIndicator 从对数收益来源推断价格并创建价格预测。
func NewInferredMonteCarloPriceForecastIndicator(stateIndicator ReturnForecastStateIndicator, horizon int) (*MonteCarloPriceForecastIndicator, error) {
	builder, err := NewInferredMonteCarloPriceForecastBuilder(stateIndicator)
	if err != nil {
		return nil, err
	}
	return builder.Horizon(horizon).Build()
}

func (m *MonteCarloPriceForecastIndicator) RestartsAfterHeadAdvance() bool {
	return m.restartsOnAdvance
}

// Kernel 返回供加速运行时和标量 CPU 通道共享的计算内核。
func (m *MonteCarloPriceForecastIndicator) Kernel() AccelerationKernel { return m.kernel }

// ApproximateTolerance 返回创建指标时捕获的确定性容差合约。
func (m *MonteCarloPriceForecastIndicator) ApproximateTolerance() float64 {
	return m.approximateTolerance
}

// Series 返回价格预测绑定的行情序列。
func (m *MonteCarloPriceForecastIndicator) Series() *Series { return m.priceIndicator.series }
func (m *MonteCarloPriceForecastIndicator) SerializationDescriptor() *ComponentDescriptor {
	stateDescriptor := forecastSourceDescriptor(m.stateIndicator)
	return NewComponentDescriptorBuilder().WithType("MonteCarloPriceForecastIndicator").WithOrderedParameters([]ComponentParameter{
		{"simulationUnstableBars", m.ForecastProjection.UnstableBars()},
	}).AddComponent(m.priceIndicator.serializationChild()).AddComponent(stateDescriptor).
		AddComponent(m.stateIndicator.ReturnIndicator().serializationChild()).Build()
}

func forecastSourceDescriptor(source any) *ComponentDescriptor {
	if serializable, ok := source.(interface{ SerializationDescriptor() *ComponentDescriptor }); ok && serializable.SerializationDescriptor() != nil {
		return serializable.SerializationDescriptor()
	}
	return ComponentDescriptorTypeOnly("UnknownIndicator")
}

// Snapshot 捕获单个决策索引的四个标量输入。
func (m *MonteCarloPriceForecastIndicator) Snapshot(index int, rowInputs []float64) bool {
	if len(rowInputs) < 4 {
		return false
	}
	price := m.priceIndicator.Value(index)
	priceDouble := monteCarloDoubleValue(price)
	if math.IsNaN(priceDouble) || priceDouble <= 0 {
		return false
	}
	raw := m.stateIndicator.StateValue(index)
	if raw == nil {
		return false
	}
	moments := raw.MomentValues()
	if moments.SourceIndex != index || !moments.Stable || moments.Representation != LogarithmicReturn || moments.ObservationCount <= 0 {
		return false
	}
	mean, drift, variance := monteCarloDoubleValue(moments.Mean), monteCarloDoubleValue(moments.Drift), monteCarloDoubleValue(moments.Variance)
	if math.IsNaN(mean) || math.IsNaN(drift) || math.IsNaN(variance) {
		return false
	}
	rowInputs[MonteCarloKernelInputPrices] = priceDouble
	rowInputs[MonteCarloKernelInputMeans] = mean
	rowInputs[MonteCarloKernelInputDrifts] = drift
	rowInputs[MonteCarloKernelInputVariances] = variance
	return true
}

// WindowValue 返回指定 K 线转换至双精度后的历史对数收益。
func (m *MonteCarloPriceForecastIndicator) WindowValue(barIndex int) float64 {
	return monteCarloDoubleValue(m.stateIndicator.ReturnIndicator().Value(barIndex))
}

// Decode 将终端累计对数收益率映射为价格分布。
func (m *MonteCarloPriceForecastIndicator) Decode(index int, outputs []float64) any {
	if len(outputs) != m.settings.IterationCount {
		return m.Unavailable(index)
	}
	price := m.priceIndicator.Value(index)
	exponentLimit := elliottMonteCarloNumOfFloat(price, MonteCarloKernelMaxExponent)
	samples := make([]num.Num, 0, len(outputs))
	for _, raw := range outputs {
		if !finite64(raw) {
			return m.Unavailable(index)
		}
		terminal, ok := monteCarloTerminalPrice(price, num.Double(raw), exponentLimit)
		if !ok {
			return m.Unavailable(index)
		}
		samples = append(samples, terminal)
	}
	return forecastOfSamplesSafe(index, m.settings.Horizon, samples, m.settings.QuantileProbabilities)
}

// Unavailable 返回请求索引处的不稳定预测。
func (m *MonteCarloPriceForecastIndicator) Unavailable(index int) any {
	return unstableForecast(index, m.settings.Horizon)
}

func (m *MonteCarloPriceForecastIndicator) cpuForecast(index int) Forecast {
	windowLength := m.kernel.WindowLength()
	if int64(index)-int64(windowLength)+1 < 0 || index < 0 || index >= m.priceIndicator.series.Len() {
		return unstableForecast(index, m.settings.Horizon)
	}
	row := make([]float64, m.kernel.InputsPerRow())
	if !m.Snapshot(index, row) {
		return unstableForecast(index, m.settings.Horizon)
	}
	window := make([]float64, windowLength)
	for offset := range window {
		value := m.WindowValue(index - windowLength + 1 + offset)
		if math.IsNaN(value) {
			return unstableForecast(index, m.settings.Horizon)
		}
		window[offset] = value
	}
	columns := make([][]float64, len(row))
	for i, value := range row {
		columns[i] = []float64{value}
	}
	request := newAccelerationRequest(m.kernel, index, 1, columns, window, m.approximateTolerance)
	outputs := make([]float64, m.kernel.OutputsPerRow())
	m.kernel.Run(*request, 0, outputs)
	return m.Decode(index, outputs).(Forecast)
}

func forecastOfSamplesSafe(index, horizon int, samples []num.Num, probabilities []float64) (result Forecast) {
	defer func() {
		if recover() != nil {
			result = unstableForecast(index, horizon)
		}
	}()
	return ForecastOfSamples(index, horizon, samples, probabilities...)
}

// CustomMonteCarloPriceForecastIndicator 使用任意蒙特卡洛方法生成终端价格分布。
type CustomMonteCarloPriceForecastIndicator struct {
	*ForecastProjection
	priceIndicator Indicator
	simulation     *monteCarloSimulation
}

// CustomMonteCarloPriceForecastBuilder 配置自定义方法价格预测。
type CustomMonteCarloPriceForecastBuilder struct {
	priceIndicator        Indicator
	stateIndicator        ReturnForecastStateIndicator
	method                ElliottMonteCarloMethod
	horizon               int
	iterationCount        int
	lookbackBarCount      int
	seed                  int64
	quantileProbabilities []float64
}

func newCustomMonteCarloPriceForecastBuilder(price Indicator, state ReturnForecastStateIndicator, method ElliottMonteCarloMethod,
	horizon, iterations, lookback int, seed int64, probabilities []float64) *CustomMonteCarloPriceForecastBuilder {
	if method == nil {
		panic("monteCarloMethod 不能为空")
	}
	return &CustomMonteCarloPriceForecastBuilder{priceIndicator: price, stateIndicator: state, method: method,
		horizon: horizon, iterationCount: iterations, lookbackBarCount: lookback, seed: seed, quantileProbabilities: slices.Clone(probabilities)}
}

// NewCustomMonteCarloPriceForecastBuilder 直接创建自定义价格预测构建器，调用方需设置所有预算。
func NewCustomMonteCarloPriceForecastBuilder(price Indicator, state ReturnForecastStateIndicator, method ElliottMonteCarloMethod) *CustomMonteCarloPriceForecastBuilder {
	return newCustomMonteCarloPriceForecastBuilder(price, state, method, 0, 0, 0, 0, nil)
}

func (b *CustomMonteCarloPriceForecastBuilder) Horizon(value int) *CustomMonteCarloPriceForecastBuilder {
	b.horizon = value
	return b
}
func (b *CustomMonteCarloPriceForecastBuilder) IterationCount(value int) *CustomMonteCarloPriceForecastBuilder {
	b.iterationCount = value
	return b
}
func (b *CustomMonteCarloPriceForecastBuilder) LookbackBarCount(value int) *CustomMonteCarloPriceForecastBuilder {
	b.lookbackBarCount = value
	return b
}
func (b *CustomMonteCarloPriceForecastBuilder) Seed(value int64) *CustomMonteCarloPriceForecastBuilder {
	b.seed = value
	return b
}
func (b *CustomMonteCarloPriceForecastBuilder) Quantiles(probabilities ...float64) *CustomMonteCarloPriceForecastBuilder {
	b.quantileProbabilities = slices.Clone(probabilities)
	return b
}

// Build 校验配置并使用自定义方法计算价格预测。
func (b *CustomMonteCarloPriceForecastBuilder) Build() (*CustomMonteCarloPriceForecastIndicator, error) {
	settings, err := NewMonteCarloSettings(b.horizon, b.iterationCount, b.lookbackBarCount, b.seed, b.quantileProbabilities)
	if err != nil {
		return nil, err
	}
	if _, err := monteCarloValidatedReturnIndicator(b.stateIndicator); err != nil {
		return nil, err
	}
	if b.priceIndicator.series == nil || b.priceIndicator.series != b.stateIndicator.Series() {
		return nil, errors.New("价格指标与状态指标必须使用同一行情序列")
	}
	simulation, err := newMonteCarloSimulation(b.stateIndicator, settings, b.method)
	if err != nil {
		return nil, err
	}
	series := b.priceIndicator.series
	unstable := max(b.priceIndicator.UnstableBars(), simulation.unstableBars())
	forecasts := make([]Forecast, series.Len())
	for index := range forecasts {
		forecasts[index] = unstableForecast(index, settings.Horizon)
		price := b.priceIndicator.Value(index)
		if !finiteNumber(price) || !price.FromFloat(0).Less(price) {
			continue
		}
		exponentLimit := elliottMonteCarloNumOfFloat(price, MonteCarloKernelMaxExponent)
		candidate := simulation.project(index, func(cumulative num.Num) (num.Num, bool) {
			return monteCarloTerminalPrice(price, cumulative, exponentLimit)
		})
		if candidate.Stable {
			forecasts[index] = candidate
		}
	}
	values := Values[Forecast]{series: series, values: forecasts, unstable: unstable}
	return &CustomMonteCarloPriceForecastIndicator{
		ForecastProjection: newForecastProjection(values, settings.Horizon), priceIndicator: b.priceIndicator, simulation: simulation,
	}, nil
}

func (c *CustomMonteCarloPriceForecastIndicator) RestartsAfterHeadAdvance() bool {
	return c.simulation.stateRestartsAfterHeadAdvance()
}

// SerializationDescriptor 返回自定义蒙特卡洛价格预测的规范描述符。
// 描述符只记录价格来源，方法、状态与预算无法通过描述符重建。
func (c *CustomMonteCarloPriceForecastIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("CustomMonteCarloPriceForecastIndicator").
		AddComponent(c.priceIndicator.serializationChild()).Build()
}
