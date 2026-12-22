package ta

import "github.com/biuware/ta4go/num"

// ElliottWaveFacadeOptions 为门面提供可选的斐波那契容差与摆动压缩器。
type ElliottWaveFacadeOptions struct {
	FibonacciTolerance *num.Num
	Compressor         *ElliottSwingCompressor
}

// ElliottWaveFacade 从同一摆动源延迟创建并协调完整的 Elliott 指标组。
type ElliottWaveFacade struct {
	series          *Series
	swingIndicator  *ElliottSwingIndicator
	priceIndicator  Indicator
	hasFibTolerance bool
	fibTolerance    num.Num
	compressor      *ElliottSwingCompressor

	phaseIndicator             *ElliottPhaseIndicator
	ratioIndicator             *ElliottRatioIndicator
	channelIndicator           *ElliottChannelIndicator
	waveCountIndicator         *ElliottWaveCountIndicator
	filteredWaveCountIndicator *ElliottWaveCountIndicator
	confluenceIndicator        *ElliottConfluenceIndicator
	invalidationIndicator      *ElliottInvalidationIndicator
	scenarioIndicator          *ElliottScenarioIndicator
	projectionIndicator        *ElliottProjectionIndicator
	invalidationLevelIndicator *ElliottInvalidationLevelIndicator
	trendBiasIndicator         *ElliottTrendBiasIndicator
}

func newElliottWaveFacade(series *Series, swingIndicator *ElliottSwingIndicator, priceIndicator Indicator, options ElliottWaveFacadeOptions) *ElliottWaveFacade {
	if series == nil || swingIndicator == nil || priceIndicator.series == nil {
		panic("Elliott 门面需要行情、摆动来源和价格指标")
	}
	x := &ElliottWaveFacade{
		series: series, swingIndicator: swingIndicator.Copy(), priceIndicator: priceIndicator, compressor: options.Compressor,
	}
	if options.FibonacciTolerance != nil {
		x.hasFibTolerance, x.fibTolerance = true, *options.FibonacciTolerance
	}
	return x
}

func NewElliottWaveFacadeFractal(series *Series, window int, degree ElliottDegree) *ElliottWaveFacade {
	return NewElliottWaveFacadeFractalWithOptions(series, window, degree, ElliottWaveFacadeOptions{})
}

func NewElliottWaveFacadeFractalWithOptions(series *Series, window int, degree ElliottDegree, options ElliottWaveFacadeOptions) *ElliottWaveFacade {
	if series == nil {
		panic("Elliott 门面需要行情")
	}
	swing := NewElliottSwingIndicator(series, window, degree)
	return newElliottWaveFacade(series, swing, series.Close(), options)
}

func NewElliottWaveFacadeFractalWindow(series *Series, lookback, lookforward int, degree ElliottDegree) *ElliottWaveFacade {
	return NewElliottWaveFacadeFractalWindowWithOptions(series, lookback, lookforward, degree, ElliottWaveFacadeOptions{})
}

func NewElliottWaveFacadeFractalWindowWithOptions(series *Series, lookback, lookforward int, degree ElliottDegree, options ElliottWaveFacadeOptions) *ElliottWaveFacade {
	if series == nil {
		panic("Elliott 门面需要行情")
	}
	swing := NewElliottSwingIndicatorWindow(series, lookback, lookforward, degree)
	return newElliottWaveFacade(series, swing, series.Close(), options)
}

func NewElliottWaveFacadeZigZag(series *Series, degree ElliottDegree) *ElliottWaveFacade {
	return NewElliottWaveFacadeZigZagWithOptions(series, degree, ElliottWaveFacadeOptions{})
}

func NewElliottWaveFacadeZigZagWithOptions(series *Series, degree ElliottDegree, options ElliottWaveFacadeOptions) *ElliottWaveFacade {
	if series == nil {
		panic("Elliott 门面需要行情")
	}
	swing := NewZigZagElliottSwingIndicator(series.ZigZagDefault(), degree)
	return newElliottWaveFacade(series, swing, series.Close(), options)
}

func NewElliottWaveFacadeFrom(swingIndicator *ElliottSwingIndicator, priceIndicator Indicator) *ElliottWaveFacade {
	return NewElliottWaveFacadeFromWithOptions(swingIndicator, priceIndicator, ElliottWaveFacadeOptions{})
}

func NewElliottWaveFacadeFromWithOptions(swingIndicator *ElliottSwingIndicator, priceIndicator Indicator, options ElliottWaveFacadeOptions) *ElliottWaveFacade {
	if swingIndicator == nil || swingIndicator.series == nil {
		panic("Elliott 门面需要有效摆动指标")
	}
	if priceIndicator.series == nil {
		panic("Elliott 门面需要价格指标")
	}
	return newElliottWaveFacade(swingIndicator.series, swingIndicator, priceIndicator, options)
}

func (x *ElliottWaveFacade) Series() *Series { return x.series }
func (x *ElliottWaveFacade) Swing() *ElliottSwingIndicator {
	return x.swingIndicator.Copy()
}

func (x *ElliottWaveFacade) customFibValidator() *ElliottFibonacciValidator {
	return NewElliottFibonacciValidatorWithTolerance(elliottSeriesPrototype(x.series), x.fibTolerance)
}

func (x *ElliottWaveFacade) phaseInternal() *ElliottPhaseIndicator {
	if x.phaseIndicator == nil {
		if x.hasFibTolerance {
			x.phaseIndicator = NewElliottPhaseIndicatorWithValidator(x.swingIndicator, x.customFibValidator())
		} else {
			x.phaseIndicator = NewElliottPhaseIndicator(x.swingIndicator)
		}
	}
	return x.phaseIndicator
}

func (x *ElliottWaveFacade) Phase() *ElliottPhaseIndicator { return x.phaseInternal().Copy() }

func (x *ElliottWaveFacade) ratioInternal() *ElliottRatioIndicator {
	if x.ratioIndicator == nil {
		x.ratioIndicator = NewElliottRatioIndicator(x.swingIndicator)
	}
	return x.ratioIndicator
}

func (x *ElliottWaveFacade) Ratio() *ElliottRatioIndicator { return x.ratioInternal().Copy() }

func (x *ElliottWaveFacade) channelInternal() *ElliottChannelIndicator {
	if x.channelIndicator == nil {
		x.channelIndicator = NewElliottChannelIndicator(x.swingIndicator)
	}
	return x.channelIndicator
}

func (x *ElliottWaveFacade) Channel() *ElliottChannelIndicator { return x.channelInternal().Copy() }

func (x *ElliottWaveFacade) waveCountInternal() *ElliottWaveCountIndicator {
	if x.waveCountIndicator == nil {
		x.waveCountIndicator = NewElliottWaveCountIndicator(x.swingIndicator)
	}
	return x.waveCountIndicator
}

func (x *ElliottWaveFacade) WaveCount() *ElliottWaveCountIndicator {
	return x.waveCountInternal().Copy()
}

func (x *ElliottWaveFacade) filteredWaveCountInternal() *ElliottWaveCountIndicator {
	if x.filteredWaveCountIndicator == nil {
		if x.compressor != nil {
			x.filteredWaveCountIndicator = NewElliottWaveCountIndicatorWithCompressor(x.swingIndicator, x.compressor)
		} else {
			x.filteredWaveCountIndicator = x.waveCountInternal()
		}
	}
	return x.filteredWaveCountIndicator
}

func (x *ElliottWaveFacade) FilteredWaveCount() *ElliottWaveCountIndicator {
	return x.filteredWaveCountInternal().Copy()
}

func (x *ElliottWaveFacade) confluenceInternal() *ElliottConfluenceIndicator {
	if x.confluenceIndicator == nil {
		x.confluenceIndicator = NewElliottConfluenceIndicator(x.priceIndicator, x.ratioInternal(), x.channelInternal())
	}
	return x.confluenceIndicator
}

func (x *ElliottWaveFacade) Confluence() *ElliottConfluenceIndicator {
	return x.confluenceInternal().Copy()
}

func (x *ElliottWaveFacade) invalidationInternal() *ElliottInvalidationIndicator {
	if x.invalidationIndicator == nil {
		x.invalidationIndicator = NewElliottInvalidationIndicator(x.phaseInternal())
	}
	return x.invalidationIndicator
}

func (x *ElliottWaveFacade) Invalidation() *ElliottInvalidationIndicator {
	return x.invalidationInternal().Copy()
}

func (x *ElliottWaveFacade) scenariosInternal() *ElliottScenarioIndicator {
	if x.scenarioIndicator == nil {
		if x.hasFibTolerance {
			validator := x.customFibValidator()
			generator := NewElliottScenarioGeneratorWithValidator(elliottSeriesPrototype(x.series), validator)
			x.scenarioIndicator = NewElliottScenarioIndicatorWithGenerator(x.swingIndicator, x.channelInternal(), generator)
		} else {
			x.scenarioIndicator = NewElliottScenarioIndicatorWithChannel(x.swingIndicator, x.channelInternal())
		}
	}
	return x.scenarioIndicator
}

func (x *ElliottWaveFacade) Scenarios() *ElliottScenarioIndicator {
	return x.scenariosInternal().Copy()
}

func (x *ElliottWaveFacade) projectionInternal() *ElliottProjectionIndicator {
	if x.projectionIndicator == nil {
		x.projectionIndicator = NewElliottProjectionIndicator(x.scenariosInternal())
	}
	return x.projectionIndicator
}

func (x *ElliottWaveFacade) Projection() *ElliottProjectionIndicator {
	return x.projectionInternal().Copy()
}

func (x *ElliottWaveFacade) invalidationLevelInternal() *ElliottInvalidationLevelIndicator {
	if x.invalidationLevelIndicator == nil {
		x.invalidationLevelIndicator = NewElliottInvalidationLevelIndicator(x.scenariosInternal())
	}
	return x.invalidationLevelIndicator
}

func (x *ElliottWaveFacade) InvalidationLevel() *ElliottInvalidationLevelIndicator {
	return x.invalidationLevelInternal().Copy()
}

func (x *ElliottWaveFacade) trendBiasInternal() *ElliottTrendBiasIndicator {
	if x.trendBiasIndicator == nil {
		x.trendBiasIndicator = NewElliottTrendBiasIndicator(x.scenariosInternal())
	}
	return x.trendBiasIndicator
}

func (x *ElliottWaveFacade) TrendBias() *ElliottTrendBiasIndicator {
	return x.trendBiasInternal().Copy()
}

func (x *ElliottWaveFacade) PrimaryScenario(index int) (ElliottScenario, bool) {
	return x.scenariosInternal().PrimaryScenario(index)
}

func (x *ElliottWaveFacade) AlternativeScenarios(index int) []ElliottScenario {
	return x.scenariosInternal().Alternatives(index)
}

func (x *ElliottWaveFacade) ConfidenceForPhase(index int, phase ElliottPhase) num.Num {
	if phase > ElliottCorrectiveC {
		panic("Elliott 阶段无效")
	}
	if base, ok := x.scenariosInternal().Value(index).ByPhase(phase).Base(); ok {
		return base.ConfidenceScore()
	}
	return prototypeNumber(elliottSeriesPrototype(x.series), 0)
}

func (x *ElliottWaveFacade) HasScenarioConsensus(index int) bool {
	return x.scenariosInternal().HasStrongConsensus(index)
}

func (x *ElliottWaveFacade) ScenarioConsensus(index int) ElliottPhase {
	return x.scenariosInternal().Consensus(index)
}

func (x *ElliottWaveFacade) ScenarioSummary(index int) string {
	return x.scenariosInternal().Value(index).Summary()
}
