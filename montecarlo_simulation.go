package ta

import (
	"errors"
	"math/bits"
	"slices"

	"github.com/biuware/ta4go/num"
)

const (
	MonteCarloMaxHorizon        = 10_000
	MonteCarloMaxIterationCount = 1_000_000
	MonteCarloMaxPathSteps      = int64(1_000_000_000)
)

// MonteCarloSettings 是技术无关的蒙特卡洛模拟预算与分位设置。
type MonteCarloSettings struct {
	Horizon, IterationCount, LookbackBarCount int
	Seed                                      int64
	QuantileProbabilities                     []float64
}

// NewMonteCarloSettings 校验并规范化蒙特卡洛设置。
func NewMonteCarloSettings(horizon, iterationCount, lookbackBarCount int, seed int64, quantileProbabilities []float64) (MonteCarloSettings, error) {
	if horizon < 1 || iterationCount < 1 || lookbackBarCount < 1 {
		return MonteCarloSettings{}, errors.New("horizon、iterationCount 与 lookbackBarCount 必须大于等于一")
	}
	if horizon > MonteCarloMaxHorizon {
		return MonteCarloSettings{}, errors.New("horizon 不能超过 10000")
	}
	if iterationCount > MonteCarloMaxIterationCount {
		return MonteCarloSettings{}, errors.New("iterationCount 不能超过 1000000")
	}
	if int64(horizon)*int64(iterationCount) > MonteCarloMaxPathSteps {
		return MonteCarloSettings{}, errors.New("horizon 与 iterationCount 的乘积不能超过 1000000000")
	}
	if quantileProbabilities == nil || len(quantileProbabilities) == 0 {
		return MonteCarloSettings{}, errors.New("quantileProbabilities 不能为空")
	}
	probabilities := slices.Clone(quantileProbabilities)
	for _, probability := range probabilities {
		if err := forecastValidateProbability(probability); err != nil {
			return MonteCarloSettings{}, err
		}
	}
	slices.SortFunc(probabilities, forecastProbabilityOrder)
	probabilities = slices.CompactFunc(probabilities, func(left, right float64) bool {
		return forecastProbabilityOrder(left, right) == 0
	})
	return MonteCarloSettings{Horizon: horizon, IterationCount: iterationCount, LookbackBarCount: lookbackBarCount, Seed: seed, QuantileProbabilities: probabilities}, nil
}

func defaultMonteCarloSettings() MonteCarloSettings {
	return MonteCarloSettings{Horizon: 1, IterationCount: 1000, LookbackBarCount: 252, Seed: 42, QuantileProbabilities: slices.Clone(forecastDefaultProbabilities[:])}
}

type elliottTerminalValueMapper func(num.Num) (num.Num, bool)

type monteCarloSimulation struct {
	stateIndicator  ReturnForecastStateIndicator
	returnIndicator Indicator
	settings        MonteCarloSettings
	method          ElliottMonteCarloMethod
}

func monteCarloValidatedReturnIndicator(stateIndicator ReturnForecastStateIndicator) (Indicator, error) {
	if stateIndicator == nil {
		return Indicator{}, errors.New("stateIndicator 不能为空")
	}
	source := stateIndicator.ReturnIndicator()
	if stateIndicator.ReturnRepresentation() != LogarithmicReturn {
		return Indicator{}, errors.New("状态指标必须使用 LOG 收益率表示")
	}
	if source.series == nil || stateIndicator.Series() == nil || source.series != stateIndicator.Series() {
		return Indicator{}, errors.New("状态指标与收益率指标必须使用同一行情序列")
	}
	return source, nil
}

func newMonteCarloSimulation(stateIndicator ReturnForecastStateIndicator, settings MonteCarloSettings, method ElliottMonteCarloMethod) (*monteCarloSimulation, error) {
	returnIndicator, err := monteCarloValidatedReturnIndicator(stateIndicator)
	if err != nil {
		return nil, err
	}
	if method == nil {
		return nil, errors.New("蒙特卡洛方法不能为空")
	}
	validated, err := NewMonteCarloSettings(settings.Horizon, settings.IterationCount, settings.LookbackBarCount, settings.Seed, settings.QuantileProbabilities)
	if err != nil {
		return nil, err
	}
	return &monteCarloSimulation{stateIndicator: stateIndicator, returnIndicator: returnIndicator, settings: validated, method: method}, nil
}

func (s *monteCarloSimulation) stateRestartsAfterHeadAdvance() bool {
	return s.stateIndicator.RestartsAfterHeadAdvance()
}

func (s *monteCarloSimulation) unstableBars() int {
	return max(s.stateIndicator.UnstableBars(), s.returnIndicator.UnstableBars()+s.settings.LookbackBarCount-1)
}

func monteCarloMixSeed(seed int64, index, horizon int) int64 {
	value := uint64(seed)
	index64 := uint64(int64(index))
	value ^= uint64(0x9E3779B97F4A7C15) + (index64 << 32) + index64
	value = bits.RotateLeft64(value, 27) * 0x3C79AC492BA7B653
	value ^= uint64(0x1C69B3F74AC4AE35) + uint64(int64(horizon))
	value = bits.RotateLeft64(value, 31) * 0x1C69B3F74AC4AE35
	return int64(value ^ (value >> 33))
}

func (s *monteCarloSimulation) historicalReturns(index int, prototype num.Num) ([]num.Num, bool) {
	history := make([]num.Num, s.settings.LookbackBarCount)
	for offset := range history {
		barIndex := index - s.settings.LookbackBarCount + 1 + offset
		value, err := forecastCoerce(prototype, s.returnIndicator.Value(barIndex), "historical return")
		if err != nil {
			return nil, false
		}
		history[offset] = value
	}
	return history, true
}

func (s *monteCarloSimulation) project(index int, mapper elliottTerminalValueMapper) Forecast {
	horizon := s.settings.Horizon
	if index < s.unstableBars() {
		return unstableForecast(index, horizon)
	}
	raw := s.stateIndicator.StateValue(index)
	if raw == nil {
		return unstableForecast(index, horizon)
	}
	moments := raw.MomentValues()
	if moments.SourceIndex != index || !moments.Stable || moments.Representation != LogarithmicReturn {
		return unstableForecast(index, horizon)
	}
	series := s.returnIndicator.series
	if series == nil || series.Len() == 0 {
		return unstableForecast(index, horizon)
	}
	prototype := series.Bar(0).Close
	history, ok := s.historicalReturns(index, prototype)
	if !ok || len(history) != s.settings.LookbackBarCount {
		return unstableForecast(index, horizon)
	}
	seed := s.settings.Seed
	random := NewElliottSplittableRandom(monteCarloMixSeed(seed, index, horizon))
	perPath := func(path int) ElliottRandom {
		return newForecastDeterministicRandom(seed, index, horizon, path)
	}
	context, err := NewElliottMonteCarloContext(index, horizon, s.settings.IterationCount, history, moments, random, prototype, perPath)
	if err != nil {
		return unstableForecast(index, horizon)
	}
	samples := s.method.TerminalReturns(context)
	if samples == nil || len(samples) != s.settings.IterationCount {
		return unstableForecast(index, horizon)
	}
	terminalValues := make([]num.Num, 0, len(samples))
	for _, cumulative := range samples {
		if !finiteNumber(cumulative) {
			return unstableForecast(index, horizon)
		}
		normalized, err := forecastCoerce(prototype, cumulative, "cumulative return")
		if err != nil {
			return unstableForecast(index, horizon)
		}
		terminal, valid := mapper(normalized)
		if !valid || !finiteNumber(terminal) {
			return unstableForecast(index, horizon)
		}
		terminalValues = append(terminalValues, terminal)
	}
	var result Forecast
	func() {
		defer func() {
			if recover() != nil {
				result = unstableForecast(index, horizon)
			}
		}()
		result = ForecastOfSamples(index, horizon, terminalValues, s.settings.QuantileProbabilities...)
	}()
	if !result.Stable {
		return unstableForecast(index, horizon)
	}
	return result
}

func monteCarloIdentityMapper(value num.Num) (num.Num, bool) { return value, true }
