package ta

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/biuware/ta4go/num"
	"github.com/shopspring/decimal"
)

// ElliottShockModel 选择蒙特卡洛路径的冲击来源。
type ElliottShockModel uint8

const (
	ElliottShockHistoricalBootstrap ElliottShockModel = iota
	ElliottShockStandardizedEmpirical
	ElliottShockSmoothedEmpirical
	ElliottShockNormal
)

func (m ElliottShockModel) String() string {
	switch m {
	case ElliottShockHistoricalBootstrap:
		return "HISTORICAL_BOOTSTRAP"
	case ElliottShockStandardizedEmpirical:
		return "STANDARDIZED_EMPIRICAL"
	case ElliottShockSmoothedEmpirical:
		return "SMOOTHED_EMPIRICAL"
	case ElliottShockNormal:
		return "NORMAL"
	default:
		return "UNKNOWN"
	}
}

// ElliottVolatilityUpdateMode 选择模拟路径中的波动率行为。
type ElliottVolatilityUpdateMode uint8

const (
	ElliottVolatilityConstant ElliottVolatilityUpdateMode = iota
	ElliottVolatilityEWMA
)

func (m ElliottVolatilityUpdateMode) String() string {
	if m == ElliottVolatilityEWMA {
		return "EWMA"
	}
	return "CONSTANT"
}

// ElliottMonteCarloContext 为一种蒙特卡洛方法准备输入与确定性随机流。
type ElliottMonteCarloContext struct {
	Index                int
	Horizon              int
	IterationCount       int
	HistoricalLogReturns []num.Num
	Moments              ReturnMoments
	Random               ElliottRandom
	NumPrototype         num.Num
	PerPathRandoms       func(int) ElliottRandom
}

func NewElliottMonteCarloContext(index, horizon, iterationCount int, historicalLogReturns []num.Num, moments ReturnMoments, random ElliottRandom, prototype num.Num, perPathRandoms func(int) ElliottRandom) (ElliottMonteCarloContext, error) {
	if index < 0 {
		return ElliottMonteCarloContext{}, errors.New("index 必须大于等于零")
	}
	if horizon < 1 || iterationCount < 1 {
		return ElliottMonteCarloContext{}, errors.New("horizon 与 iterationCount 必须大于等于一")
	}
	if historicalLogReturns == nil {
		return ElliottMonteCarloContext{}, errors.New("historicalLogReturns 不能为空")
	}
	if random == nil {
		return ElliottMonteCarloContext{}, errors.New("random 不能为空")
	}
	return ElliottMonteCarloContext{index, horizon, iterationCount, slices.Clone(historicalLogReturns), moments, random, prototype, perPathRandoms}, nil
}

func (c ElliottMonteCarloContext) RandomForPath(pathIndex int) ElliottRandom {
	if c.PerPathRandoms != nil {
		return c.PerPathRandoms(pathIndex)
	}
	return c.Random
}

// ElliottMonteCarloMethod 为一次预测生成终端累计对数收益率样本；nil 表示不稳定。
type ElliottMonteCarloMethod interface {
	TerminalReturns(context ElliottMonteCarloContext) []num.Num
}

type ElliottMonteCarloMethodFunc func(ElliottMonteCarloContext) []num.Num

func (f ElliottMonteCarloMethodFunc) TerminalReturns(context ElliottMonteCarloContext) []num.Num {
	return f(context)
}

func elliottMonteCarloNumOfFloat(prototype num.Num, value float64) num.Num {
	if prototype.IsDouble() {
		return num.Double(value)
	}
	if math.IsNaN(value) {
		return num.NaN()
	}
	text := num.Double(value).String()
	converted, err := num.ParsePrecision(text, prototype.Precision())
	if err != nil {
		return num.NaN()
	}
	return converted
}

func elliottMonteCarloNumOfInt(prototype num.Num, value int64) num.Num {
	if prototype.IsDouble() {
		return num.Double(float64(value))
	}
	converted, err := num.ParsePrecision(fmt.Sprintf("%d", value), prototype.Precision())
	if err != nil {
		return num.NaN()
	}
	return converted
}

func elliottMonteCarloNumOfDecimal(prototype num.Num, value decimal.Decimal) num.Num {
	if prototype.IsDouble() {
		return num.Double(value.InexactFloat64())
	}
	converted, err := num.ParsePrecision(value.String(), prototype.Precision())
	if err != nil {
		return num.NaN()
	}
	return converted
}

func elliottMonteCarloNormalize(value, prototype num.Num) (num.Num, bool) {
	if !finiteNumber(value) {
		return num.NaN(), false
	}
	if value.IsDouble() == prototype.IsDouble() && (value.IsDouble() || value.Precision() == prototype.Precision()) {
		return value, true
	}
	converted := portfolioConvertNum(prototype, value)
	if !finiteNumber(converted) || converted.IsZero() && !value.IsZero() {
		return num.NaN(), false
	}
	return converted, true
}

func elliottMonteCarloNormalizeSamples(samples []num.Num, context ElliottMonteCarloContext) ([]num.Num, bool) {
	if samples == nil || len(samples) != context.IterationCount {
		return nil, false
	}
	normalized := make([]num.Num, len(samples))
	for i, sample := range samples {
		value, ok := elliottMonteCarloNormalize(sample, context.NumPrototype)
		if !ok {
			return nil, false
		}
		normalized[i] = value
	}
	return normalized, true
}

func elliottMonteCarloAffine(center, sample, scale, prototype num.Num) (num.Num, bool) {
	zero := prototype.FromFloat(0)
	oppositeSigns := center.Less(zero) != sample.Less(zero)
	var result num.Num
	if oppositeSigns {
		result = center.Mul(prototype.FromFloat(1).Sub(scale)).Add(sample.Mul(scale))
	} else if center.IsDouble() && sample.IsDouble() && scale.IsDouble() {
		value := math.FMA(scale.Float64(), sample.Float64()-center.Float64(), center.Float64())
		if !finite64(value) {
			return num.NaN(), false
		}
		return num.Double(value), true
	} else {
		result = center.Add(sample.Sub(center).Mul(scale))
	}
	if !finiteNumber(result) {
		return num.NaN(), false
	}
	return result, true
}

// PoolElliottMonteCarloMethods 将两种方法各取一半样本合并为一个组合方法。
func PoolElliottMonteCarloMethods(first, second ElliottMonteCarloMethod) ElliottMonteCarloMethod {
	if first == nil || second == nil {
		panic("组合蒙特卡洛方法不能为空")
	}
	return ElliottMonteCarloMethodFunc(func(context ElliottMonteCarloContext) []num.Num {
		if context.IterationCount < 2 {
			return nil
		}
		half := context.IterationCount / 2
		subContext := func(count, firstPath int) ElliottMonteCarloContext {
			var perPath func(int) ElliottRandom
			if context.PerPathRandoms != nil {
				perPath = func(path int) ElliottRandom { return context.RandomForPath(firstPath + path) }
			}
			return ElliottMonteCarloContext{context.Index, context.Horizon, count, context.HistoricalLogReturns, context.Moments, NewElliottSplittableRandom(context.Random.NextLong()), context.NumPrototype, perPath}
		}
		firstContext := subContext(half, 0)
		secondContext := subContext(context.IterationCount-half, half)
		firstSamples, ok := elliottMonteCarloNormalizeSamples(first.TerminalReturns(firstContext), firstContext)
		if !ok {
			return nil
		}
		secondSamples, ok := elliottMonteCarloNormalizeSamples(second.TerminalReturns(secondContext), secondContext)
		if !ok {
			return nil
		}
		return append(firstSamples, secondSamples...)
	})
}

type elliottShockPathProjectionState struct {
	mean, drift, variance, volatility num.Num
}

func elliottShockPathState(moments ReturnMoments, prototype num.Num) (elliottShockPathProjectionState, bool) {
	if !moments.Stable || moments.ObservationCount <= 0 {
		return elliottShockPathProjectionState{}, false
	}
	mean, ok := elliottMonteCarloNormalize(moments.Mean, prototype)
	if !ok {
		return elliottShockPathProjectionState{}, false
	}
	drift, ok := elliottMonteCarloNormalize(moments.Drift, prototype)
	if !ok {
		return elliottShockPathProjectionState{}, false
	}
	variance, ok := elliottMonteCarloNormalize(moments.Variance, prototype)
	if !ok || variance.Less(prototype.FromFloat(0)) {
		return elliottShockPathProjectionState{}, false
	}
	volatility := prototype.FromFloat(0)
	if !variance.IsZero() {
		volatility = variance.Sqrt()
	}
	if !finiteNumber(volatility) {
		return elliottShockPathProjectionState{}, false
	}
	return elliottShockPathProjectionState{mean, drift, variance, volatility}, true
}

func elliottShockPathSilvermanBandwidth(shocks []num.Num, prototype num.Num) num.Num {
	zero := prototype.FromFloat(0)
	count := len(shocks)
	if count < 2 {
		return zero
	}
	sum := zero
	for _, shock := range shocks {
		sum = sum.Add(shock)
	}
	mean := sum.Div(elliottMonteCarloNumOfInt(prototype, int64(count)))
	squaredSum := zero
	for _, shock := range shocks {
		deviation := shock.Sub(mean)
		squaredSum = squaredSum.Add(deviation.Mul(deviation))
	}
	variance := squaredSum.Div(elliottMonteCarloNumOfInt(prototype, int64(count-1)))
	if !finiteNumber(variance) || variance.IsZero() || variance.Less(zero) {
		return zero
	}
	sd := variance.Sqrt()
	if !finiteNumber(sd) {
		return zero
	}
	return sd.Mul(elliottMonteCarloNumOfFloat(prototype, 1.06*math.Pow(float64(count), -0.2)))
}

type elliottShockSampler func(ElliottRandom) num.Num

func elliottCreateShockSampler(model ElliottShockModel, historical []num.Num, state elliottShockPathProjectionState, prototype num.Num) elliottShockSampler {
	zero := prototype.FromFloat(0)
	standardize := func() []num.Num {
		if state.volatility.IsZero() {
			return nil
		}
		shocks := make([]num.Num, len(historical))
		for i, value := range historical {
			shocks[i] = value.Sub(state.mean).Div(state.volatility)
		}
		return shocks
	}
	switch model {
	case ElliottShockHistoricalBootstrap:
		samples := slices.Clone(historical)
		return func(random ElliottRandom) num.Num { return samples[random.NextInt(len(samples))] }
	case ElliottShockStandardizedEmpirical:
		shocks := standardize()
		return func(random ElliottRandom) num.Num {
			if shocks == nil {
				return zero
			}
			return shocks[random.NextInt(len(shocks))]
		}
	case ElliottShockSmoothedEmpirical:
		shocks := standardize()
		return func(random ElliottRandom) num.Num {
			if shocks == nil {
				return zero
			}
			bandwidth := elliottShockPathSilvermanBandwidth(shocks, prototype)
			sample := shocks[random.NextInt(len(shocks))]
			if bandwidth.IsZero() {
				return sample
			}
			return sample.Add(elliottMonteCarloNumOfFloat(prototype, random.NextGaussian()).Mul(bandwidth))
		}
	case ElliottShockNormal:
		return func(random ElliottRandom) num.Num {
			return elliottMonteCarloNumOfFloat(prototype, random.NextGaussian())
		}
	default:
		panic("未知冲击模型")
	}
}

// ElliottShockPathMonteCarloMethod 执行时刻驱动的递归路径模拟。
type ElliottShockPathMonteCarloMethod struct {
	ShockModel            ElliottShockModel
	VolatilityUpdateMode  ElliottVolatilityUpdateMode
	VolatilityDecayFactor float64
}

func NewElliottShockPathMonteCarloMethod(shockModel ElliottShockModel, mode ElliottVolatilityUpdateMode, decay float64) (*ElliottShockPathMonteCarloMethod, error) {
	if shockModel > ElliottShockNormal || mode > ElliottVolatilityEWMA {
		return nil, errors.New("冲击模型或波动率更新模式无效")
	}
	if math.IsNaN(decay) || decay <= 0 || decay >= 1 {
		return nil, errors.New("volatilityDecayFactor 必须位于 (0, 1)")
	}
	return &ElliottShockPathMonteCarloMethod{shockModel, mode, decay}, nil
}

func (m *ElliottShockPathMonteCarloMethod) TerminalReturns(context ElliottMonteCarloContext) []num.Num {
	state, ok := elliottShockPathState(context.Moments, context.NumPrototype)
	if !ok {
		return nil
	}
	sampler := elliottCreateShockSampler(m.ShockModel, context.HistoricalLogReturns, state, context.NumPrototype)
	ewma := m.VolatilityUpdateMode == ElliottVolatilityEWMA
	prototype := context.NumPrototype
	zero := prototype.FromFloat(0)
	var decay, oneMinusDecay num.Num
	if ewma {
		decay = elliottMonteCarloNumOfFloat(prototype, m.VolatilityDecayFactor)
		oneMinusDecay = prototype.FromFloat(1).Sub(decay)
	}
	results := make([]num.Num, 0, context.IterationCount)
	for iteration := range context.IterationCount {
		random := context.RandomForPath(iteration)
		cumulative := zero
		drift, mean, variance, volatility := state.drift, state.mean, state.variance, state.volatility
		for range context.Horizon {
			shock := sampler(random)
			stepReturn := shock
			if m.ShockModel != ElliottShockHistoricalBootstrap {
				stepReturn = drift.Add(volatility.Mul(shock))
			}
			cumulative = cumulative.Add(stepReturn)
			if ewma {
				deviation := stepReturn.Sub(mean)
				mean = mean.Mul(decay).Add(stepReturn.Mul(oneMinusDecay))
				variance = variance.Mul(decay).Add(deviation.Mul(deviation).Mul(oneMinusDecay))
				volatility = zero
				if !variance.IsZero() {
					volatility = variance.Sqrt()
				}
			}
		}
		if !finiteNumber(cumulative) {
			return nil
		}
		results = append(results, cumulative)
	}
	return results
}

// ElliottNormalInverseGammaMethod 在正态逆伽马共轭后验下生成预测样本。
type ElliottNormalInverseGammaMethod struct {
	priorMean       float64
	priorStrength   float64
	priorShape      float64
	priorScale      float64
	empiricalPriors bool
}

func NewElliottNormalInverseGammaMethod(priorMean, priorStrength, priorShape, priorScale float64) (*ElliottNormalInverseGammaMethod, error) {
	for _, value := range []float64{priorMean, priorStrength, priorShape, priorScale} {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return nil, errors.New("先验超参数必须有限")
		}
	}
	if priorStrength <= 0 {
		return nil, errors.New("priorStrength 必须大于零")
	}
	if priorShape <= 0 {
		return nil, errors.New("priorShape 必须大于零")
	}
	if priorScale < 0 {
		return nil, errors.New("priorScale 必须大于等于零")
	}
	return &ElliottNormalInverseGammaMethod{priorMean, priorStrength, priorShape, priorScale, false}, nil
}

func NewElliottNormalInverseGammaEmpiricalMethod() *ElliottNormalInverseGammaMethod {
	return &ElliottNormalInverseGammaMethod{empiricalPriors: true}
}

// ElliottNormalInverseGammaPosterior 保存活动域与原始采样视图的后验超参数。
type ElliottNormalInverseGammaPosterior struct {
	Mean                        num.Num
	Strength, Shape             float64
	Scale                       num.Num
	SamplingMean, SamplingScale float64
}

func elliottSamplingDouble(value num.Num) float64 {
	primitive := value.Float64()
	if finite64(primitive) && (primitive != 0 || value.IsZero()) {
		return primitive
	}
	return math.NaN()
}

func (m *ElliottNormalInverseGammaMethod) Posterior(context ElliottMonteCarloContext) (ElliottNormalInverseGammaPosterior, bool) {
	window := context.HistoricalLogReturns
	count := len(window)
	if count == 0 {
		return ElliottNormalInverseGammaPosterior{}, false
	}
	prototype := context.NumPrototype
	zero, two := prototype.FromFloat(0), prototype.FromFloat(2)
	countValue := elliottMonteCarloNumOfInt(prototype, int64(count))
	sum := zero
	for _, value := range window {
		if !finiteNumber(value) {
			return ElliottNormalInverseGammaPosterior{}, false
		}
		sum = sum.Add(value)
	}
	meanValue := sum.Div(countValue)
	squaredDeviations := zero
	for _, value := range window {
		deviation := value.Sub(meanValue)
		squaredDeviations = squaredDeviations.Add(deviation.Mul(deviation))
	}
	sampleVariance := zero
	if count > 1 {
		sampleVariance = squaredDeviations.Div(elliottMonteCarloNumOfInt(prototype, int64(count-1)))
	}
	strength, shape := m.priorStrength, m.priorShape
	if m.empiricalPriors {
		strength, shape = 1, 2
	}
	posteriorStrength := strength + float64(count)
	posteriorShape := shape + float64(count)/2
	if !finite64(posteriorStrength) || !finite64(posteriorShape) {
		return ElliottNormalInverseGammaPosterior{}, false
	}
	meanPrior := meanValue
	if !m.empiricalPriors {
		meanPrior = elliottMonteCarloNumOfFloat(prototype, m.priorMean)
	}
	scale := sampleVariance
	if !m.empiricalPriors {
		scale = elliottMonteCarloNumOfFloat(prototype, m.priorScale)
	}
	strengthValue := elliottMonteCarloNumOfFloat(prototype, strength)
	posteriorStrengthValue := elliottMonteCarloNumOfFloat(prototype, posteriorStrength)
	posteriorMean := strengthValue.Mul(meanPrior).Add(countValue.Mul(meanValue)).Div(posteriorStrengthValue)
	meanDifference := meanValue.Sub(meanPrior)
	posteriorScale := scale.Add(squaredDeviations.Div(two)).Add(strengthValue.Mul(countValue).Mul(meanDifference).Mul(meanDifference).Div(two.Mul(posteriorStrengthValue)))
	if !finiteNumber(posteriorMean) || !finiteNumber(posteriorScale) || posteriorScale.Less(zero) {
		return ElliottNormalInverseGammaPosterior{}, false
	}
	samplingMean := elliottSamplingDouble(posteriorMean)
	samplingScale := elliottSamplingDouble(posteriorScale)
	if !posteriorScale.IsZero() && (!finite64(samplingMean) || !finite64(samplingScale)) {
		return ElliottNormalInverseGammaPosterior{}, false
	}
	return ElliottNormalInverseGammaPosterior{posteriorMean, posteriorStrength, posteriorShape, posteriorScale, samplingMean, samplingScale}, true
}

func elliottNormalInverseGammaDeterministic(mean num.Num, context ElliottMonteCarloContext) []num.Num {
	prototype := context.NumPrototype
	normalized, ok := elliottMonteCarloNormalize(mean, prototype)
	if !ok {
		return nil
	}
	cumulative := normalized.Mul(elliottMonteCarloNumOfInt(prototype, int64(context.Horizon)))
	if !finiteNumber(cumulative) {
		return nil
	}
	result := make([]num.Num, context.IterationCount)
	for i := range result {
		result[i] = cumulative
	}
	return result
}

func (m *ElliottNormalInverseGammaMethod) TerminalReturns(context ElliottMonteCarloContext) []num.Num {
	posterior, ok := m.Posterior(context)
	if !ok {
		return nil
	}
	if posterior.Scale.IsZero() {
		return elliottNormalInverseGammaDeterministic(posterior.Mean, context)
	}
	random := context.Random
	results := make([]num.Num, 0, context.IterationCount)
	for range context.IterationCount {
		draw, ok := elliottDrawNormalInverseGammaParameters(posterior, random)
		if !ok {
			return nil
		}
		sigma := math.Sqrt(draw.SigmaSquared)
		cumulative := 0.0
		for range context.Horizon {
			cumulative += draw.Mu + elliottStrictMul(sigma, random.NextGaussian())
		}
		if !finite64(cumulative) {
			return nil
		}
		converted := elliottMonteCarloNumOfFloat(context.NumPrototype, cumulative)
		if !finiteNumber(converted) {
			return nil
		}
		results = append(results, converted)
	}
	return results
}

type elliottNormalInverseGammaDraw struct {
	SigmaSquared float64
	Mu           float64
}

// elliottStrictMul 保证乘法先按 binary64 单独舍入，避免 Go 自动融合为乘加。
// 正态逆伽马与伽马采样要求乘加各自独立舍入，逐位一致时需要同样的舍入边界。
//
//go:noinline
func elliottStrictMul(left, right float64) float64 {
	return left * right
}

func elliottDrawNormalInverseGammaParameters(posterior ElliottNormalInverseGammaPosterior, random ElliottRandom) (elliottNormalInverseGammaDraw, bool) {
	mean, scale := posterior.SamplingMean, posterior.SamplingScale
	if !finite64(mean) || !finite64(scale) {
		return elliottNormalInverseGammaDraw{}, false
	}
	sigmaSquared := 0.0
	if scale != 0 {
		sigmaSquared = scale / elliottNextGamma(random, posterior.Shape)
	}
	if !finite64(sigmaSquared) {
		return elliottNormalInverseGammaDraw{}, false
	}
	muDraw := mean + elliottStrictMul(math.Sqrt(sigmaSquared/posterior.Strength), random.NextGaussian())
	if !finite64(muDraw) {
		return elliottNormalInverseGammaDraw{}, false
	}
	return elliottNormalInverseGammaDraw{sigmaSquared, muDraw}, true
}

func elliottNextGamma(random ElliottRandom, shape float64) float64 {
	if shape < 1 {
		return elliottNextGamma(random, shape+1) * math.Pow(1-random.NextDouble(), 1/shape)
	}
	delta := shape - 1.0/3.0
	c := 1 / math.Sqrt(9*delta)
	for {
		var x, v float64
		for {
			x = random.NextGaussian()
			v = 1 + elliottStrictMul(c, x)
			if v > 0 {
				break
			}
		}
		v = v * v * v
		u := random.NextDouble()
		power := elliottStrictMul(0.0331, x)
		power = elliottStrictMul(power, x)
		power = elliottStrictMul(power, x)
		power = elliottStrictMul(power, x)
		if u < 1-power {
			return delta * v
		}
		squared := elliottStrictMul(0.5, x)
		squared = elliottStrictMul(squared, x)
		remainder := 1 - v
		remainder += math.Log(v)
		if math.Log(u) < squared+elliottStrictMul(delta, remainder) {
			return delta * v
		}
	}
}

func elliottNextChiSquared(random ElliottRandom, degreesOfFreedom int) float64 {
	return 2 * elliottNextGamma(random, float64(degreesOfFreedom)/2)
}

// OverSmoothedResiduals 将后验参数不确定性与平滑经验残差形状组合。
func (m *ElliottNormalInverseGammaMethod) OverSmoothedResiduals() ElliottMonteCarloMethod {
	shock, _ := NewElliottShockPathMonteCarloMethod(ElliottShockSmoothedEmpirical, ElliottVolatilityConstant, .5)
	return m.OverResiduals(shock)
}

// OverResiduals 将后验参数不确定性与另一种残差方法组合。
func (m *ElliottNormalInverseGammaMethod) OverResiduals(residual ElliottMonteCarloMethod) ElliottMonteCarloMethod {
	if residual == nil {
		panic("残差方法不能为空")
	}
	return ElliottMonteCarloMethodFunc(func(context ElliottMonteCarloContext) []num.Num {
		posterior, ok := m.Posterior(context)
		if !ok || !context.Moments.Stable || context.Moments.ObservationCount <= 0 {
			return nil
		}
		prototype := context.NumPrototype
		zero := prototype.FromFloat(0)
		drift, ok := elliottMonteCarloNormalize(context.Moments.Drift, prototype)
		if !ok {
			return nil
		}
		variance, ok := elliottMonteCarloNormalize(context.Moments.Variance, prototype)
		if !ok || variance.Less(zero) {
			return nil
		}
		volatility := zero
		if !variance.IsZero() {
			volatility = variance.Sqrt()
		}
		if !finiteNumber(volatility) {
			return nil
		}
		residualSamples, ok := elliottMonteCarloNormalizeSamples(residual.TerminalReturns(context), context)
		if !ok {
			return nil
		}
		if posterior.Scale.IsZero() {
			return elliottNormalInverseGammaDeterministic(posterior.Mean, context)
		}
		if volatility.IsZero() {
			return nil
		}
		random := context.Random
		horizon := elliottMonteCarloNumOfInt(prototype, int64(context.Horizon))
		driftPath := drift.Mul(horizon)
		results := make([]num.Num, 0, len(residualSamples))
		for _, residualSample := range residualSamples {
			draw, ok := elliottDrawNormalInverseGammaParameters(posterior, random)
			if !ok {
				return nil
			}
			sigma := math.Sqrt(draw.SigmaSquared)
			if !finite64(draw.Mu) || !finite64(sigma) {
				return nil
			}
			posteriorDrift := elliottMonteCarloNumOfFloat(prototype, draw.Mu)
			posteriorScale := elliottMonteCarloNumOfFloat(prototype, sigma)
			if !finiteNumber(posteriorDrift) || !finiteNumber(posteriorScale) {
				return nil
			}
			residualPath := residualSample.Sub(driftPath).Div(volatility)
			if !finiteNumber(residualPath) {
				resDec, err1 := decimal.NewFromString(residualSample.String())
				driftDec, err2 := decimal.NewFromString(drift.String())
				volDec, err3 := decimal.NewFromString(volatility.String())
				if err1 != nil || err2 != nil || err3 != nil || volDec.IsZero() {
					return nil
				}
				horizonDec := decimal.NewFromInt(int64(context.Horizon))
				difference := resDec.Sub(driftDec.Mul(horizonDec))
				residualPath = elliottMonteCarloNumOfDecimal(prototype, difference.DivRound(volDec, 34))
			}
			cumulative := posteriorDrift.Mul(horizon).Add(posteriorScale.Mul(residualPath))
			if !finiteNumber(cumulative) {
				return nil
			}
			results = append(results, cumulative)
		}
		return results
	})
}

// WidenElliottMonteCarloRecentVolatility 返回按最近实现波动率扩张样本的方法。
func WidenElliottMonteCarloRecentVolatility(inner ElliottMonteCarloMethod) ElliottMonteCarloMethod {
	return WidenElliottMonteCarloRecentVolatilityWith(inner, 10, 4)
}

func WidenElliottMonteCarloRecentVolatilityWith(inner ElliottMonteCarloMethod, recentBarCount int, maxWiden float64) ElliottMonteCarloMethod {
	if inner == nil {
		panic("内部蒙特卡洛方法不能为空")
	}
	if recentBarCount < 2 || maxWiden < 1 || math.IsNaN(maxWiden) || math.IsInf(maxWiden, 0) {
		panic("近期波动窗口或最大扩张参数无效")
	}
	return ElliottMonteCarloMethodFunc(func(context ElliottMonteCarloContext) []num.Num {
		samples, ok := elliottMonteCarloNormalizeSamples(inner.TerminalReturns(context), context)
		if !ok || !context.Moments.Stable {
			return nil
		}
		prototype := context.NumPrototype
		zero, one := prototype.FromFloat(0), prototype.FromFloat(1)
		stateVolatility, ok := elliottMonteCarloNormalize(context.Moments.Volatility(), prototype)
		if !ok || stateVolatility.Less(zero) || stateVolatility.IsZero() {
			return nil
		}
		recent, ok := elliottRecentVolatilityRms(context.HistoricalLogReturns, recentBarCount, prototype)
		if !ok || !finiteNumber(recent) {
			return nil
		}
		ratio := recent.Div(stateVolatility)
		cap := elliottMonteCarloNumOfFloat(prototype, maxWiden)
		factor := one
		if ratio.Less(one) {
			factor = one
		} else if cap.Less(ratio) {
			factor = cap
		} else {
			factor = ratio
		}
		if factor.Equal(one) {
			return samples
		}
		center := zero
		count := 0
		for _, sample := range samples {
			count++
			divisor := elliottMonteCarloNumOfInt(prototype, int64(count))
			if sample.Less(zero) == center.Less(zero) {
				center = center.Add(sample.Sub(center).Div(divisor))
			} else {
				center = center.Sub(center.Div(divisor)).Add(sample.Div(divisor))
			}
		}
		if !finiteNumber(center) {
			return nil
		}
		widened := make([]num.Num, 0, len(samples))
		for _, sample := range samples {
			scaled, ok := elliottMonteCarloAffine(center, sample, factor, prototype)
			if !ok {
				return nil
			}
			widened = append(widened, scaled)
		}
		return widened
	})
}

func elliottRecentVolatilityRms(window []num.Num, recentBarCount int, prototype num.Num) (num.Num, bool) {
	zero := prototype.FromFloat(0)
	from := max(0, len(window)-recentBarCount)
	count := 0
	maximum := zero
	for _, value := range window[from:] {
		if !finiteNumber(value) {
			return num.NaN(), false
		}
		magnitude := value.Abs()
		if maximum.Less(magnitude) {
			maximum = magnitude
		}
		count++
	}
	if count < 2 {
		return num.NaN(), false
	}
	if maximum.IsZero() {
		return maximum, true
	}
	sumSquares := zero
	for _, value := range window[from:] {
		normalized := value.Div(maximum)
		sumSquares = sumSquares.Add(normalized.Mul(normalized))
	}
	normalizedRms := sumSquares.Div(elliottMonteCarloNumOfInt(prototype, int64(count))).Sqrt()
	return maximum.Mul(normalizedRms), true
}

// MixElliottMonteCarloStudentT 返回使用默认自由度五的 Student-t 比例混合方法。
func MixElliottMonteCarloStudentT(inner ElliottMonteCarloMethod) ElliottMonteCarloMethod {
	return MixElliottMonteCarloStudentTWith(inner, 5)
}

func MixElliottMonteCarloStudentTWith(inner ElliottMonteCarloMethod, degreesOfFreedom int) ElliottMonteCarloMethod {
	if inner == nil {
		panic("内部蒙特卡洛方法不能为空")
	}
	if degreesOfFreedom < 2 {
		panic("degreesOfFreedom 必须大于等于二")
	}
	scaleMean := math.Sqrt(float64(degreesOfFreedom)/2) * math.Exp(elliottLogGamma((float64(degreesOfFreedom)-1)/2)-elliottLogGamma(float64(degreesOfFreedom)/2))
	return ElliottMonteCarloMethodFunc(func(context ElliottMonteCarloContext) []num.Num {
		samples, ok := elliottMonteCarloNormalizeSamples(inner.TerminalReturns(context), context)
		if !ok || !context.Moments.Stable {
			return nil
		}
		prototype := context.NumPrototype
		drift, ok := elliottMonteCarloNormalize(context.Moments.Drift, prototype)
		if !ok {
			return nil
		}
		horizon := elliottMonteCarloNumOfInt(prototype, int64(context.Horizon))
		driftPath := drift.Mul(horizon)
		var extendedDriftPath *decimal.Decimal
		if !finiteNumber(driftPath) {
			d, err := decimal.NewFromString(drift.String())
			if err != nil {
				return nil
			}
			extended := d.Mul(decimal.NewFromInt(int64(context.Horizon)))
			extendedDriftPath = &extended
		}
		random := context.Random
		mixed := make([]num.Num, 0, len(samples))
		for _, sample := range samples {
			scale := elliottMonteCarloNumOfFloat(prototype, math.Sqrt(float64(degreesOfFreedom)/elliottNextChiSquared(random, degreesOfFreedom))/scaleMean)
			if !finiteNumber(scale) {
				return nil
			}
			var scaled num.Num
			if extendedDriftPath == nil {
				var ok bool
				scaled, ok = elliottMonteCarloAffine(driftPath, sample, scale, prototype)
				if !ok {
					return nil
				}
			} else {
				weight, _ := decimal.NewFromString(scale.String())
				sampleDec, _ := decimal.NewFromString(sample.String())
				value := extendedDriftPath.Mul(decimal.NewFromInt(1).Sub(weight)).Add(sampleDec.Mul(weight))
				scaled = elliottMonteCarloNumOfDecimal(prototype, value)
			}
			if !finiteNumber(scaled) {
				return nil
			}
			mixed = append(mixed, scaled)
		}
		return mixed
	})
}

func elliottLogGamma(x float64) float64 {
	coefficients := [...]float64{0.99999999999980993, 676.5203681218851, -1259.1392167224028, 771.32342877765313, -176.61502916214059, 12.507343278686905, -0.13857109526572012, 9.9843695780195716e-6, 1.5056327351493116e-7}
	if x < 0.5 {
		return math.Log(math.Pi) - math.Log(math.Sin(math.Pi*x)) - elliottLogGamma(1-x)
	}
	x -= 1
	a := coefficients[0]
	t := x + 7.5
	for i := 1; i < len(coefficients); i++ {
		a += coefficients[i] / (x + float64(i))
	}
	halfLog := elliottStrictMul(0.5, math.Log(2*math.Pi))
	gammaLog := elliottStrictMul(x+0.5, math.Log(t))
	result := halfLog + gammaLog
	result -= t
	return result + math.Log(a)
}

// ElliottMonteCarloMethodString 生成默认字符串形式的说明文本。
func ElliottMonteCarloMethodString(shockModel ElliottShockModel, mode ElliottVolatilityUpdateMode, decay float64) string {
	return fmt.Sprintf("ShockPathMonteCarloMethod[shockModel=%s, volatilityUpdateMode=%s, volatilityDecayFactor=%s]", shockModel, mode, num.Double(decay).String())
}
