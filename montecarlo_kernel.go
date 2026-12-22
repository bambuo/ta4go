package ta

import (
	"errors"
	"math"
)

const (
	MonteCarloKernelInputPrices    = 0
	MonteCarloKernelInputMeans     = 1
	MonteCarloKernelInputDrifts    = 2
	MonteCarloKernelInputVariances = 3
	MonteCarloKernelInputReturns   = 4
	MonteCarloKernelInputCount     = 5

	MonteCarloKernelShockHistoricalBootstrap   = 0
	MonteCarloKernelShockStandardizedEmpirical = 1
	MonteCarloKernelShockSmoothedEmpirical     = 2
	MonteCarloKernelShockNormal                = 3
	MonteCarloKernelVolatilityConstant         = 0
	MonteCarloKernelVolatilityEWMA             = 1

	MonteCarloKernelParamShockModel     = 0
	MonteCarloKernelParamVolatilityMode = 1
	MonteCarloKernelParamHorizon        = 2
	MonteCarloKernelParamIterations     = 3
	MonteCarloKernelParamLookback       = 4
	MonteCarloKernelParamDecay          = 5
	MonteCarloKernelParamSmoothing      = 6
	MonteCarloKernelParamCount          = 7

	MonteCarloKernelMaxExponent = 700.0
	monteCarloGoldenGamma       = uint64(0x9E3779B97F4A7C15)
	monteCarloDoubleUnit        = 0x1.0p-53
)

// MonteCarloKernelSmoothingBandwidthFactor 返回 Silverman 参考带宽因子。
func MonteCarloKernelSmoothingBandwidthFactor(observationCount int) float64 {
	return 1.06 * math.Pow(float64(observationCount), -0.2)
}

// MonteCarloKernelMix64 应用 SplitMix64 雪崩混合而不推进流状态。
func MonteCarloKernelMix64(value int64) int64 {
	u := uint64(value)
	u = (u ^ (u >> 30)) * 0xBF58476D1CE4E5B9
	u = (u ^ (u >> 27)) * 0x94D049BB133111EB
	return int64(u ^ (u >> 31))
}

// MonteCarloKernelAdvanceState 将路径流状态推进一个黄金比例增量。
func MonteCarloKernelAdvanceState(state int64) int64 {
	return int64(uint64(state) + monteCarloGoldenGamma)
}

// MonteCarloKernelToUnitDouble 将混合位映射到 [0, 1) 的双精度均匀数。
func MonteCarloKernelToUnitDouble(mixed int64) float64 {
	return float64(uint64(mixed)>>11) * monteCarloDoubleUnit
}

// MonteCarloKernelGaussian 使用 Box-Muller 变换的余弦分支生成标准正态随机数。
func MonteCarloKernelGaussian(first, second float64) float64 {
	radius := math.Sqrt(elliottStrictMul(-2, monteCarloStrictLog(1-first)))
	angle := elliottStrictMul(elliottStrictMul(2, math.Pi), second)
	return elliottStrictMul(radius, monteCarloStrictCos(angle))
}

// MonteCarloKernelInitialPathState 为指定决策、持有期和路径序号派生独立随机流初态。
func MonteCarloKernelInitialPathState(seed int64, decisionIndex, horizon, pathIndex int) int64 {
	if decisionIndex < 0 {
		panic("decisionIndex 必须大于等于零")
	}
	if horizon < 1 {
		panic("horizon 必须大于等于一")
	}
	if pathIndex < 0 {
		panic("pathIndex 必须大于等于零")
	}
	value := uint64(seed)
	value = uint64(MonteCarloKernelMix64(int64(value ^ (uint64(uint32(decisionIndex)) * 0xD1B54A32D192ED03))))
	value = uint64(MonteCarloKernelMix64(int64(value ^ (uint64(uint32(horizon)) * 0x94D049BB133111EB))))
	value = uint64(MonteCarloKernelMix64(int64(value ^ (uint64(uint32(pathIndex)) * 0xDB4F0B9175AE2165))))
	return int64(value)
}

// forecastDeterministicRandom 提供仅由种子与路径参数决定的确定性随机数流。
type forecastDeterministicRandom struct {
	state uint64
}

// MonteCarloDeterministicRandom 是可由公开构造器恢复的路径独立随机流。
type MonteCarloDeterministicRandom = forecastDeterministicRandom

// NewDeterministicMonteCarloRandom 创建仅依赖种子、决策索引、持有期与路径序号的随机流。
func NewDeterministicMonteCarloRandom(seed int64, decisionIndex, horizon, pathIndex int) *MonteCarloDeterministicRandom {
	return newForecastDeterministicRandom(seed, decisionIndex, horizon, pathIndex)
}

func newForecastDeterministicRandom(seed int64, decisionIndex, horizon, pathIndex int) *forecastDeterministicRandom {
	return &forecastDeterministicRandom{state: uint64(MonteCarloKernelInitialPathState(seed, decisionIndex, horizon, pathIndex))}
}

func (r *forecastDeterministicRandom) reset(seed int64, decisionIndex, horizon, pathIndex int) {
	r.state = uint64(MonteCarloKernelInitialPathState(seed, decisionIndex, horizon, pathIndex))
}

func (r *forecastDeterministicRandom) NextLong() int64 {
	r.state += monteCarloGoldenGamma
	return MonteCarloKernelMix64(int64(r.state))
}

func (r *forecastDeterministicRandom) NextInt(bound int) int {
	if bound <= 0 {
		panic("随机整数边界必须为正")
	}
	candidate := uint64(r.NextLong()) >> 1
	for {
		remainder := candidate % uint64(bound)
		if int64(candidate-remainder+uint64(bound)-1) >= 0 {
			return int(remainder)
		}
		candidate = uint64(r.NextLong()) >> 1
	}
}

func (r *forecastDeterministicRandom) NextDouble() float64 {
	return MonteCarloKernelToUnitDouble(r.NextLong())
}

func (r *forecastDeterministicRandom) NextGaussian() float64 {
	first := r.NextDouble()
	second := r.NextDouble()
	return MonteCarloKernelGaussian(first, second)
}

type monteCarloKernel struct {
	settings                         MonteCarloSettings
	shockModel, volatilityUpdateMode int
	volatilityDecayFactor            float64
}

func newMonteCarloKernel(settings MonteCarloSettings, shockModel ElliottShockModel, volatilityMode ElliottVolatilityUpdateMode, decay float64) (*monteCarloKernel, error) {
	if shockModel > ElliottShockNormal || volatilityMode > ElliottVolatilityEWMA {
		return nil, errors.New("冲击模型或波动率更新模式无效")
	}
	if math.IsNaN(decay) || decay <= 0 || decay >= 1 {
		return nil, errors.New("volatilityDecayFactor 必须位于 (0, 1)")
	}
	return &monteCarloKernel{
		settings: settings, shockModel: int(shockModel), volatilityUpdateMode: int(volatilityMode), volatilityDecayFactor: decay,
	}, nil
}

func (k *monteCarloKernel) params() []float64 {
	params := make([]float64, MonteCarloKernelParamCount)
	params[MonteCarloKernelParamShockModel] = float64(k.shockModel)
	params[MonteCarloKernelParamVolatilityMode] = float64(k.volatilityUpdateMode)
	params[MonteCarloKernelParamHorizon] = float64(k.settings.Horizon)
	params[MonteCarloKernelParamIterations] = float64(k.settings.IterationCount)
	params[MonteCarloKernelParamLookback] = float64(k.settings.LookbackBarCount)
	params[MonteCarloKernelParamDecay] = k.volatilityDecayFactor
	params[MonteCarloKernelParamSmoothing] = MonteCarloKernelSmoothingBandwidthFactor(k.settings.LookbackBarCount)
	return params
}

func monteCarloKernelBandwidth(shocks []float64, factor float64) float64 {
	if len(shocks) < 2 {
		return 0
	}
	sum := 0.0
	for _, shock := range shocks {
		sum = sum + shock
	}
	mean := sum / float64(len(shocks))
	squared := 0.0
	for _, shock := range shocks {
		deviation := shock - mean
		squared = squared + elliottStrictMul(deviation, deviation)
	}
	variance := squared / float64(len(shocks)-1)
	if !finite64(variance) || variance <= 0 {
		return 0
	}
	return elliottStrictMul(math.Sqrt(variance), factor)
}

func (k *monteCarloKernel) runDecision(decisionIndex int, startMean, drift, startVariance float64, history []float64, outputs []float64) {
	params := k.params()
	model := int(params[MonteCarloKernelParamShockModel])
	ewma := int(params[MonteCarloKernelParamVolatilityMode]) == MonteCarloKernelVolatilityEWMA
	horizon := int(params[MonteCarloKernelParamHorizon])
	iterations := int(params[MonteCarloKernelParamIterations])
	lookback := int(params[MonteCarloKernelParamLookback])
	decay := params[MonteCarloKernelParamDecay]
	oneMinusDecay := 1 - decay
	bootstrap := model == MonteCarloKernelShockHistoricalBootstrap
	normal := model == MonteCarloKernelShockNormal
	startVolatility := 0.0
	if startVariance != 0 {
		startVolatility = math.Sqrt(startVariance)
	}
	zeroShocks := !bootstrap && !normal && startVolatility == 0
	var table []float64
	bandwidth := 0.0
	if !normal && !zeroShocks {
		table = make([]float64, lookback)
		for offset := range lookback {
			value := history[offset]
			if bootstrap {
				table[offset] = value
			} else {
				table[offset] = (value - startMean) / startVolatility
			}
		}
		if model == MonteCarloKernelShockSmoothedEmpirical {
			bandwidth = monteCarloKernelBandwidth(table, params[MonteCarloKernelParamSmoothing])
		}
	}
	random := newForecastDeterministicRandom(k.settings.Seed, decisionIndex, horizon, 0)
	for path := range iterations {
		random.reset(k.settings.Seed, decisionIndex, horizon, path)
		cumulative := 0.0
		mean := startMean
		variance := startVariance
		volatility := startVolatility
		for range horizon {
			var shock float64
			if normal {
				shock = random.NextGaussian()
			} else if zeroShocks {
				shock = 0
			} else {
				shock = table[random.NextInt(lookback)]
				if bandwidth != 0 {
					shock = shock + elliottStrictMul(random.NextGaussian(), bandwidth)
				}
			}
			stepReturn := shock
			if !bootstrap {
				stepReturn = drift + elliottStrictMul(volatility, shock)
			}
			cumulative = cumulative + stepReturn
			if ewma {
				deviation := stepReturn - mean
				mean = elliottStrictMul(mean, decay) + elliottStrictMul(stepReturn, oneMinusDecay)
				varianceProduct := elliottStrictMul(variance, decay)
				deviationSquare := elliottStrictMul(deviation, deviation)
				variance = varianceProduct + elliottStrictMul(deviationSquare, oneMinusDecay)
				volatility = 0
				if variance != 0 {
					volatility = math.Sqrt(variance)
				}
			}
		}
		outputs[path] = cumulative
	}
}

// MonteCarloKernel 保存设置并提供与 CPU 参考内核一致的路径模拟。
type MonteCarloKernel struct {
	kernel *monteCarloKernel
}

// NewMonteCarloKernel 创建用于同一设置下重复模拟的内核。
func NewMonteCarloKernel(settings MonteCarloSettings, shockModel ElliottShockModel, volatilityMode ElliottVolatilityUpdateMode, decay float64) (*MonteCarloKernel, error) {
	kernel, err := newMonteCarloKernel(settings, shockModel, volatilityMode, decay)
	if err != nil {
		return nil, err
	}
	return &MonteCarloKernel{kernel}, nil
}

// Settings 返回内核持有的不可变设置。
func (k *MonteCarloKernel) Settings() MonteCarloSettings {
	result := k.kernel.settings
	result.QuantileProbabilities = append([]float64(nil), result.QuantileProbabilities...)
	return result
}

// Params 返回按 PARAM_* 索引排列的版本化参数。
func (k *MonteCarloKernel) Params() []float64 { return k.kernel.params() }

// ShockModelCode 返回内核版本化冲击模型代码。
func (k *MonteCarloKernel) ShockModelCode() int { return k.kernel.shockModel }

// VolatilityModeCode 返回内核版本化波动率模式代码。
func (k *MonteCarloKernel) VolatilityModeCode() int { return k.kernel.volatilityUpdateMode }

// Operation 返回版本化加速操作。
func (k *MonteCarloKernel) Operation() AccelerationOperation {
	return AccelerationOperationMonteCarloShockPathsV1
}

// Seed 返回内核设置的基础种子。
func (k *MonteCarloKernel) Seed() int64 { return k.kernel.settings.Seed }

// InputsPerRow 返回每行标量输入数量（价格、均值、漂移与方差）。
func (k *MonteCarloKernel) InputsPerRow() int { return 4 }

// WindowLength 返回共享连续历史窗口长度。
func (k *MonteCarloKernel) WindowLength() int { return k.kernel.settings.LookbackBarCount }

// OutputsPerRow 返回每条决策生成的终端路径数量。
func (k *MonteCarloKernel) OutputsPerRow() int { return k.kernel.settings.IterationCount }

// DeviceBytesPerRow 返回单决策行的设备内存估计。
func (k *MonteCarloKernel) DeviceBytesPerRow() int64 {
	outputBytes := accelerationSatMul(int64(k.kernel.settings.IterationCount), 8)
	if outputBytes == math.MaxInt64 {
		return math.MaxInt64
	}
	workspace := accelerationSatMul(outputBytes, int64(k.kernel.settings.Horizon))
	return accelerationSatAdd(5*8, accelerationSatAdd(outputBytes, workspace))
}

// ScalarNanosPerRow 返回每决策行的标量成本估计。
func (k *MonteCarloKernel) ScalarNanosPerRow() int64 {
	steps := accelerationSatMul(int64(k.kernel.settings.IterationCount), int64(k.kernel.settings.Horizon))
	return accelerationSatMul(steps, 50)
}

// Run 在请求指定的决策行上执行与 CPU 标量通道一致的路径模拟。
func (k *MonteCarloKernel) Run(request AccelerationKernelRequest, row int, outputs []float64) {
	if row < 0 || row >= request.Size() || len(outputs) < k.OutputsPerRow() {
		panic("内核请求行或输出容量无效")
	}
	lookback := k.WindowLength()
	startMean := request.Input(MonteCarloKernelInputMeans, row)
	drift := request.Input(MonteCarloKernelInputDrifts, row)
	variance := request.Input(MonteCarloKernelInputVariances, row)
	if len(request.Inputs) <= MonteCarloKernelInputReturns {
		panic("内核请求缺少历史收益率窗口")
	}
	history := request.Inputs[MonteCarloKernelInputReturns][row : row+lookback]
	k.kernel.runDecision(request.FromInclusive+row, startMean, drift, variance, history, outputs[:k.OutputsPerRow()])
}

// RunDecision 模拟单个决策索引的终端累计对数收益率。
func (k *MonteCarloKernel) RunDecision(decisionIndex int, startMean, drift, startVariance float64, history, outputs []float64) {
	if len(history) != k.kernel.settings.LookbackBarCount || len(outputs) != k.kernel.settings.IterationCount {
		panic("内核历史窗口或输出长度与设置不符")
	}
	k.kernel.runDecision(decisionIndex, startMean, drift, startVariance, history, outputs)
}

// 保证内核实现与随机适配器共享同一个 double 常量类型。
var _ ElliottRandom = (*forecastDeterministicRandom)(nil)
