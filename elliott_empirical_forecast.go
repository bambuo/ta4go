package ta

import (
	"cmp"
	"errors"
	"maps"
	"math"
	"slices"

	"github.com/biuware/ta4go/num"
)

const (
	empiricalATRBarCount     = 14
	empiricalFeatureLookback = 20
	empiricalForecastHorizon = 1
)

// ElliottScenarioSetSource 是逐根 Elliott 情景集合数据源。
type ElliottScenarioSetSource interface {
	Value(index int) ElliottScenarioSet
	UnstableBars() int
	Series() *Series
}

// ElliottPhaseSource 是逐根 Elliott 阶段数据源。
type ElliottPhaseSource interface {
	Value(index int) ElliottPhase
	UnstableBars() int
	Series() *Series
}

// EmpiricalForecastSettings 配置因果经验阶段匹配。
type EmpiricalForecastSettings struct {
	Degree                    ElliottDegree
	TrainingLookbackBars      int
	NeighborCount             int
	MinimumSamples            int
	MaximumAnalogDistance     float64
	MinimumScenarioConfidence float64
}

func DefaultEmpiricalForecastSettings() EmpiricalForecastSettings {
	return EmpiricalForecastSettings{
		Degree: ElliottSubMinuette, TrainingLookbackBars: 2880, NeighborCount: 48, MinimumSamples: 12,
		MaximumAnalogDistance: 5.0, MinimumScenarioConfidence: 0.20,
	}
}

func (s EmpiricalForecastSettings) validate() error {
	if s.Degree > ElliottSubMinuette {
		return errors.New("经验预测级别无效")
	}
	if s.TrainingLookbackBars <= 0 {
		return errors.New("经验预测训练窗口必须为正")
	}
	if s.NeighborCount <= 0 {
		return errors.New("经验预测邻居数量必须为正")
	}
	if s.MinimumSamples <= 0 || s.MinimumSamples > s.NeighborCount {
		return errors.New("经验预测最小样本数必须位于一与邻居数量之间")
	}
	if s.TrainingLookbackBars < s.MinimumSamples {
		return errors.New("经验预测训练窗口不能小于最小样本数")
	}
	if math.IsNaN(s.MaximumAnalogDistance) || math.IsInf(s.MaximumAnalogDistance, 0) || s.MaximumAnalogDistance <= 0 {
		return errors.New("经验预测最大距离必须有限且为正")
	}
	if math.IsNaN(s.MinimumScenarioConfidence) || math.IsInf(s.MinimumScenarioConfidence, 0) || s.MinimumScenarioConfidence < 0 || s.MinimumScenarioConfidence > 1 {
		return errors.New("经验预测最小情景置信度必须位于零至一")
	}
	return nil
}

// ElliottWaveForecast 保存单个决策索引的上涨阶段经验分布。
type ElliottWaveForecast struct {
	WaveNumberForecast Forecast
	PhaseProbabilities map[ElliottPhase]num.Num
	MostLikelyPhase    ElliottPhase
	Probability        num.Num
}

func unstableElliottWaveForecast(index int) ElliottWaveForecast {
	return ElliottWaveForecast{
		WaveNumberForecast: unstableForecast(index, empiricalForecastHorizon), PhaseProbabilities: map[ElliottPhase]num.Num{},
		MostLikelyPhase: ElliottNone, Probability: num.NaN(),
	}
}

func numberMatchesPrototype(prototype, value num.Num) bool {
	if prototype.IsDouble() {
		return value.IsDouble()
	}
	return !value.IsDouble() && value.Precision() == prototype.Precision()
}

func NewElliottWaveForecast(waveNumberForecast Forecast, phaseProbabilities map[ElliottPhase]num.Num, mostLikelyPhase ElliottPhase, probability num.Num) (ElliottWaveForecast, error) {
	copied := maps.Clone(phaseProbabilities)
	if copied == nil {
		copied = map[ElliottPhase]num.Num{}
	}
	result := ElliottWaveForecast{
		WaveNumberForecast: waveNumberForecast, PhaseProbabilities: copied, MostLikelyPhase: mostLikelyPhase, Probability: probability,
	}
	if !waveNumberForecast.Stable {
		if len(copied) != 0 || mostLikelyPhase != ElliottNone || !probability.IsNaN() {
			return ElliottWaveForecast{}, errors.New("不稳定波数预测不能包含阶段概率或最可能阶段")
		}
		return result, nil
	}
	if !mostLikelyPhase.IsImpulse() {
		return ElliottWaveForecast{}, errors.New("稳定预测的最可能阶段必须是推动浪阶段")
	}
	modalProbability, exists := copied[mostLikelyPhase]
	if !exists || !finiteNumber(modalProbability) {
		return ElliottWaveForecast{}, errors.New("最可能阶段必须具有有限的概率")
	}
	prototype := waveNumberForecast.Mean
	zero, one := prototypeNumber(prototype, 0), prototypeNumber(prototype, 1)
	probabilityMass, expectedWaveNumber := zero, zero
	for phase, candidate := range copied {
		if !phase.IsImpulse() {
			return ElliottWaveForecast{}, errors.New("阶段概率只能包含推动浪阶段")
		}
		if !finiteNumber(candidate) || candidate.Less(zero) || numGreaterThan(candidate, one) {
			return ElliottWaveForecast{}, errors.New("阶段概率必须有限且位于零至一")
		}
		if !numberMatchesPrototype(prototype, candidate) {
			return ElliottWaveForecast{}, errors.New("阶段概率必须使用与预测一致的数值类型和精度")
		}
		probabilityMass = probabilityMass.Add(candidate)
		expectedWaveNumber = expectedWaveNumber.Add(candidate.Mul(prototypeNumber(prototype, float64(phase.ImpulseIndex()))))
		if numGreaterThan(candidate, modalProbability) {
			return ElliottWaveForecast{}, errors.New("最可能阶段必须对应最大概率")
		}
	}
	if !finiteNumber(probability) || !probability.Equal(modalProbability) {
		return ElliottWaveForecast{}, errors.New("给出的概率必须等于最可能阶段的概率")
	}
	tolerance := prototypeNumber(prototype, 1e-9)
	if numGreaterThan(probabilityMass.Sub(one).Abs(), tolerance) {
		return ElliottWaveForecast{}, errors.New("阶段概率之和必须为一")
	}
	if numGreaterThan(expectedWaveNumber.Sub(waveNumberForecast.Mean).Abs(), tolerance) {
		return ElliottWaveForecast{}, errors.New("阶段概率必须与波数预测均值一致")
	}
	return result, nil
}

func (f ElliottWaveForecast) ProbabilityFor(phase ElliottPhase) num.Num {
	if phase > ElliottCorrectiveC {
		panic("Elliott 阶段无效")
	}
	if value, ok := f.PhaseProbabilities[phase]; ok || !f.WaveNumberForecast.Stable {
		if !ok {
			return num.NaN()
		}
		return value
	}
	return prototypeNumber(f.WaveNumberForecast.Mean, 0)
}

func (f ElliottWaveForecast) IsStable() bool { return f.WaveNumberForecast.Stable }

// EmpiricalElliottWaveForecastIndicator 根据因果历史相似样本预测下一根 K 线的推动阶段分布。
type EmpiricalElliottWaveForecastIndicator struct {
	series            *Series
	scenarioIndicator ElliottScenarioSetSource
	phaseIndicator    ElliottPhaseSource
	atr               Indicator
	settings          EmpiricalForecastSettings
	minimumConfidence num.Num
	values            []ElliottWaveForecast
	unstableBars      int
}

func NewEmpiricalElliottWaveForecastIndicator(series *Series) *EmpiricalElliottWaveForecastIndicator {
	indicator, err := NewEmpiricalElliottWaveForecastIndicatorWithSettings(series, DefaultEmpiricalForecastSettings())
	if err != nil {
		panic(err)
	}
	return indicator
}

func NewEmpiricalElliottWaveForecastIndicatorWithSettings(series *Series, settings EmpiricalForecastSettings) (*EmpiricalElliottWaveForecastIndicator, error) {
	if series == nil {
		return nil, errors.New("经验 Elliott 预测需要行情序列")
	}
	if err := settings.validate(); err != nil {
		return nil, err
	}
	swing := NewZigZagElliottSwingIndicator(series.ZigZagDefault(), settings.Degree)
	return newEmpiricalElliottWaveForecast(series, NewElliottScenarioIndicator(swing), NewElliottPhaseIndicator(swing), settings)
}

func NewEmpiricalElliottWaveForecastIndicatorFromScenarios(series *Series, scenarioIndicator ElliottScenarioSetSource, settings EmpiricalForecastSettings) (*EmpiricalElliottWaveForecastIndicator, error) {
	return newEmpiricalElliottWaveForecast(series, scenarioIndicator, nil, settings)
}

func NewEmpiricalElliottWaveForecastIndicatorFromSources(series *Series, scenarioIndicator ElliottScenarioSetSource, phaseIndicator ElliottPhaseSource, settings EmpiricalForecastSettings) (*EmpiricalElliottWaveForecastIndicator, error) {
	return newEmpiricalElliottWaveForecast(series, scenarioIndicator, phaseIndicator, settings)
}

func newEmpiricalElliottWaveForecast(series *Series, scenarioIndicator ElliottScenarioSetSource, phaseIndicator ElliottPhaseSource, settings EmpiricalForecastSettings) (*EmpiricalElliottWaveForecastIndicator, error) {
	if series == nil {
		return nil, errors.New("经验 Elliott 预测需要行情序列")
	}
	if err := settings.validate(); err != nil {
		return nil, err
	}
	if scenarioIndicator == nil || scenarioIndicator.Series() != series {
		return nil, errors.New("情景来源必须与预测使用同一行情")
	}
	if phaseIndicator != nil && phaseIndicator.Series() != series {
		return nil, errors.New("阶段来源必须与预测使用同一行情")
	}
	atr := series.ATR(empiricalATRBarCount)
	structuralUnstable := scenarioIndicator.UnstableBars()
	if phaseIndicator != nil {
		structuralUnstable = max(structuralUnstable, phaseIndicator.UnstableBars())
	}
	x := &EmpiricalElliottWaveForecastIndicator{
		series: series, scenarioIndicator: scenarioIndicator, phaseIndicator: phaseIndicator, atr: atr, settings: settings,
		minimumConfidence: prototypeNumber(elliottSeriesPrototype(series), settings.MinimumScenarioConfidence),
		values:            make([]ElliottWaveForecast, series.Len()),
		unstableBars:      max(atr.UnstableBars(), structuralUnstable) + empiricalFeatureLookback + settings.MinimumSamples,
	}
	for i := range x.values {
		x.values[i] = x.calculate(i)
	}
	return x, nil
}

func (x *EmpiricalElliottWaveForecastIndicator) Value(index int) ElliottWaveForecast {
	return x.values[index]
}

// SerializationDescriptor 返回经验 Elliott 预测指标的规范描述符。
func (x *EmpiricalElliottWaveForecastIndicator) SerializationDescriptor() *ComponentDescriptor {
	builder := NewComponentDescriptorBuilder().WithType("EmpiricalElliottWaveForecastIndicator")
	for _, source := range []any{x.scenarioIndicator, x.phaseIndicator, x.atr} {
		if source == nil {
			continue
		}
		if serializable, ok := source.(interface{ SerializationDescriptor() *ComponentDescriptor }); ok {
			if descriptor := serializable.SerializationDescriptor(); descriptor != nil {
				builder.AddComponent(descriptor)
			}
		}
	}
	return builder.Build()
}

func (x *EmpiricalElliottWaveForecastIndicator) UnstableBars() int { return x.unstableBars }
func (x *EmpiricalElliottWaveForecastIndicator) Settings() EmpiricalForecastSettings {
	return x.settings
}

func (x *EmpiricalElliottWaveForecastIndicator) Series() *Series { return x.series }

type empiricalAnalog struct {
	distance float64
	phase    ElliottPhase
}

type empiricalFeatures struct {
	oneBarReturn, threeBarReturn, fiveBarReturn, barRange, volumeRatio float64
}

func (f empiricalFeatures) distance(other empiricalFeatures) float64 {
	one := f.oneBarReturn - other.oneBarReturn
	three := f.threeBarReturn - other.threeBarReturn
	five := f.fiveBarReturn - other.fiveBarReturn
	rangeValue := f.barRange - other.barRange
	volume := f.volumeRatio - other.volumeRatio
	oneSquare := float64(one * one)
	threeSquare := float64(three * three)
	fiveSquare := float64(five * five)
	rangeSquare := float64(rangeValue * rangeValue)
	volumeSquare := float64(volume * volume)
	sum := float64(float64(float64(float64(oneSquare+threeSquare)+fiveSquare)+rangeSquare) + volumeSquare)
	return math.Sqrt(sum)
}

func (x *EmpiricalElliottWaveForecastIndicator) calculate(index int) ElliottWaveForecast {
	if index < x.unstableBars {
		return unstableElliottWaveForecast(index)
	}
	current, ok := x.features(index)
	if !ok {
		return unstableElliottWaveForecast(index)
	}
	firstCandidate := max(empiricalFeatureLookback, index-x.settings.TrainingLookbackBars)
	analogs := make([]empiricalAnalog, 0)
	for candidateIndex := firstCandidate; candidateIndex < index-empiricalForecastHorizon; candidateIndex++ {
		labelIndex := candidateIndex + empiricalForecastHorizon
		scenarioSet := x.scenarioIndicator.Value(labelIndex)
		phase := ElliottNone
		scenario := ElliottScenario{}
		hasScenario := false
		if x.phaseIndicator == nil {
			if base, exists := scenarioSet.Base(); exists {
				phase, scenario, hasScenario = base.CurrentPhase, base, true
			}
		} else {
			phase = x.phaseIndicator.Value(labelIndex)
			if base, exists := scenarioSet.ByPhase(phase).Base(); exists {
				scenario, hasScenario = base, true
			}
		}
		if !x.qualifies(scenario, hasScenario) || !phase.IsImpulse() {
			continue
		}
		candidate, exists := x.features(candidateIndex)
		if !exists {
			continue
		}
		distance := current.distance(candidate)
		if distance <= x.settings.MaximumAnalogDistance {
			analogs = append(analogs, empiricalAnalog{distance: distance, phase: phase})
		}
	}
	slices.SortStableFunc(analogs, func(a, b empiricalAnalog) int {
		if math.IsNaN(a.distance) && math.IsNaN(b.distance) {
			return 0
		}
		if math.IsNaN(a.distance) {
			return 1
		}
		if math.IsNaN(b.distance) {
			return -1
		}
		return cmp.Compare(a.distance, b.distance)
	})
	if len(analogs) > x.settings.NeighborCount {
		analogs = analogs[:x.settings.NeighborCount]
	}
	if len(analogs) < x.settings.MinimumSamples {
		return unstableElliottWaveForecast(index)
	}
	return x.summarize(index, analogs)
}

func (x *EmpiricalElliottWaveForecastIndicator) qualifies(scenario ElliottScenario, hasScenario bool) bool {
	return hasScenario && scenario.Type.IsImpulse() && scenario.HasKnownDirection() && scenario.IsBullish() &&
		scenario.CurrentPhase.IsImpulse() && numGreaterOrEqual(scenario.ConfidenceScore(), x.minimumConfidence)
}

func (x *EmpiricalElliottWaveForecastIndicator) summarize(index int, analogs []empiricalAnalog) ElliottWaveForecast {
	prototype := elliottSeriesPrototype(x.series)
	counts := map[ElliottPhase]int{}
	waveNumbers := make([]num.Num, len(analogs))
	for i, analog := range analogs {
		counts[analog.phase]++
		waveNumbers[i] = prototypeNumber(prototype, float64(analog.phase.ImpulseIndex()))
	}
	probabilities := make(map[ElliottPhase]num.Num, 5)
	mostLikely, highestCount := ElliottNone, 0
	for _, phase := range []ElliottPhase{ElliottWave1, ElliottWave2, ElliottWave3, ElliottWave4, ElliottWave5} {
		count := counts[phase]
		probabilities[phase] = prototypeNumber(prototype, float64(count)).Div(prototypeNumber(prototype, float64(len(analogs))))
		if count > highestCount {
			mostLikely, highestCount = phase, count
		}
	}
	waveNumberForecast := ForecastOfSamples(index, empiricalForecastHorizon, waveNumbers)
	probability := prototypeNumber(prototype, 0)
	if modal, ok := probabilities[mostLikely]; ok {
		probability = modal
	}
	forecast, err := NewElliottWaveForecast(waveNumberForecast, probabilities, mostLikely, probability)
	if err != nil {
		panic(err)
	}
	return forecast
}

func (x *EmpiricalElliottWaveForecastIndicator) features(index int) (empiricalFeatures, bool) {
	if index-5 < 0 || index < x.atr.UnstableBars() {
		return empiricalFeatures{}, false
	}
	atrValue := x.atr.Value(index)
	if atrValue.IsNaN() || atrValue.IsZero() {
		return empiricalFeatures{}, false
	}
	bar := x.series.Bar(index)
	atrAmount := atrValue.Float64()
	barRange := bar.High.Sub(bar.Low).Float64() / atrAmount
	volumeTotal, volumeCount := 0.0, 0
	for i := max(0, index-empiricalFeatureLookback); i < index; i++ {
		volumeTotal += x.series.Bar(i).Volume.Float64()
		volumeCount++
	}
	averageVolume := 0.0
	if volumeCount != 0 {
		averageVolume = volumeTotal / float64(volumeCount)
	}
	volumeRatio := 1.0
	if averageVolume > 0 {
		volumeRatio = bar.Volume.Float64() / averageVolume
	}
	return empiricalFeatures{
		oneBarReturn: x.returnInATR(index, 1, atrAmount), threeBarReturn: x.returnInATR(index, 3, atrAmount),
		fiveBarReturn: x.returnInATR(index, 5, atrAmount), barRange: barRange, volumeRatio: volumeRatio,
	}, true
}

func (x *EmpiricalElliottWaveForecastIndicator) returnInATR(index, bars int, atrAmount float64) float64 {
	current := x.series.Bar(index).Close
	previous := x.series.Bar(index - bars).Close
	return current.Sub(previous).Float64() / atrAmount
}
