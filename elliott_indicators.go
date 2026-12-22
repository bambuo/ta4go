package ta

import (
	"slices"

	"github.com/biuware/ta4go/num"
)

func elliottSeriesPrototype(series *Series) num.Num {
	if series == nil || series.Len() == 0 {
		panic("Elliott 指标需要非空行情序列")
	}
	return series.Bar(0).Close
}

func numGreaterThan(first, second num.Num) bool {
	return second.Less(first)
}

// ElliottWaveCountIndicator 统计摆动源在每根 K 线上返回的摆动数量。
type ElliottWaveCountIndicator struct {
	swingIndicator *ElliottSwingIndicator
	compressor     *ElliottSwingCompressor
	values         []int
	unstableBars   int
}

func NewElliottWaveCountIndicator(swingIndicator *ElliottSwingIndicator) *ElliottWaveCountIndicator {
	return NewElliottWaveCountIndicatorWithCompressor(swingIndicator, nil)
}

func NewElliottWaveCountIndicatorWithCompressor(swingIndicator *ElliottSwingIndicator, compressor *ElliottSwingCompressor) *ElliottWaveCountIndicator {
	if swingIndicator == nil || swingIndicator.series == nil {
		panic("Elliott 浪数指标需要摆动来源")
	}
	owned := swingIndicator.Copy()
	x := &ElliottWaveCountIndicator{
		swingIndicator: owned, compressor: compressor, values: make([]int, owned.series.Len()), unstableBars: owned.UnstableBars(),
	}
	for i := range x.values {
		x.values[i] = len(x.Swings(i))
	}
	return x
}

func (x *ElliottWaveCountIndicator) Value(index int) int { return x.values[index] }
func (x *ElliottWaveCountIndicator) UnstableBars() int   { return x.unstableBars }
func (x *ElliottWaveCountIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("ElliottWaveCountIndicator").
		AddComponent(x.swingIndicator.SerializationDescriptor()).Build()
}
func (x *ElliottWaveCountIndicator) SwingIndicator() *ElliottSwingIndicator {
	return x.swingIndicator.Copy()
}

func (x *ElliottWaveCountIndicator) Swings(index int) []ElliottSwing {
	swings := x.swingIndicator.Value(index)
	if len(swings) == 0 || x.compressor == nil {
		return swings
	}
	return x.compressor.Compress(swings)
}

func (x *ElliottWaveCountIndicator) Copy() *ElliottWaveCountIndicator {
	if x == nil {
		return nil
	}
	return NewElliottWaveCountIndicatorWithCompressor(x.swingIndicator, x.compressor)
}

// ElliottChannelIndicator 用最近两次上涨与下跌摆动预测平行价格通道。
type ElliottChannelIndicator struct {
	swingIndicator *ElliottSwingIndicator
	values         []ElliottChannel
	unstableBars   int
}

func NewElliottChannelIndicator(swingIndicator *ElliottSwingIndicator) *ElliottChannelIndicator {
	if swingIndicator == nil || swingIndicator.series == nil {
		panic("Elliott 通道指标需要摆动来源")
	}
	owned := swingIndicator.Copy()
	x := &ElliottChannelIndicator{
		swingIndicator: owned, values: make([]ElliottChannel, owned.series.Len()), unstableBars: owned.UnstableBars(),
	}
	for i := range x.values {
		x.values[i] = x.calculate(i)
	}
	return x
}

func (x *ElliottChannelIndicator) Value(index int) ElliottChannel { return x.values[index] }
func (x *ElliottChannelIndicator) UnstableBars() int              { return x.unstableBars }
func (x *ElliottChannelIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("ElliottChannelIndicator").
		AddComponent(x.swingIndicator.SerializationDescriptor()).Build()
}

func (x *ElliottScenarioIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("ElliottScenarioIndicator").
		AddComponent(x.swingIndicator.SerializationDescriptor()).
		AddComponent(x.channelIndicator.SerializationDescriptor()).Build()
}
func (x *ElliottChannelIndicator) SwingIndicator() *ElliottSwingIndicator {
	return x.swingIndicator.Copy()
}

func (x *ElliottChannelIndicator) Copy() *ElliottChannelIndicator {
	if x == nil {
		return nil
	}
	return NewElliottChannelIndicator(x.swingIndicator)
}

func latestElliottSwingsByDirection(swings []ElliottSwing, rising bool) []ElliottSwing {
	filtered := make([]ElliottSwing, 0, 2)
	for i := len(swings) - 1; i >= 0 && len(filtered) < 2; i-- {
		if swings[i].IsRising() == rising {
			filtered = append(filtered, swings[i])
		}
	}
	slices.Reverse(filtered)
	return filtered
}

func projectElliottPivotLine(older, newer ElliottSwing, index int, prototype num.Num) num.Num {
	span := newer.ToIndex - older.ToIndex
	if span == 0 {
		return num.NaN()
	}
	spanNum := prototypeNumber(prototype, float64(span))
	if spanNum.IsZero() {
		return num.NaN()
	}
	slope := newer.ToPrice.Sub(older.ToPrice).Div(spanNum)
	distance := index - newer.ToIndex
	projected := newer.ToPrice.Add(slope.Mul(prototypeNumber(prototype, float64(distance))))
	if projected.IsNaN() {
		return num.NaN()
	}
	return projected
}

func (x *ElliottChannelIndicator) calculate(index int) ElliottChannel {
	swings := x.swingIndicator.snapshots[index]
	if len(swings) < 4 {
		return ElliottChannel{Upper: num.NaN(), Lower: num.NaN(), Median: num.NaN()}
	}
	rising := latestElliottSwingsByDirection(swings, true)
	falling := latestElliottSwingsByDirection(swings, false)
	if len(rising) < 2 || len(falling) < 2 {
		return ElliottChannel{Upper: num.NaN(), Lower: num.NaN(), Median: num.NaN()}
	}
	prototype := elliottSeriesPrototype(x.swingIndicator.series)
	upper := projectElliottPivotLine(rising[len(rising)-2], rising[len(rising)-1], index, prototype)
	lower := projectElliottPivotLine(falling[len(falling)-2], falling[len(falling)-1], index, prototype)
	if upper.IsNaN() || lower.IsNaN() {
		return ElliottChannel{Upper: num.NaN(), Lower: num.NaN(), Median: num.NaN()}
	}
	median := upper.Add(lower).Div(prototypeNumber(prototype, 2))
	return ElliottChannel{Upper: upper, Lower: lower, Median: median}
}

// ElliottScenarioIndicator 为每根 K 线生成置信度排序的 Elliott 情景集合。
type ElliottScenarioIndicator struct {
	series           *Series
	swingIndicator   *ElliottSwingIndicator
	channelIndicator *ElliottChannelIndicator
	generator        *ElliottScenarioGenerator
	degree           ElliottDegree
	values           []ElliottScenarioSet
	unstableBars     int
}

const elliottScenarioSwingWindow = 5

func NewElliottScenarioIndicator(swingIndicator *ElliottSwingIndicator) *ElliottScenarioIndicator {
	owned := swingIndicator.Copy()
	return NewElliottScenarioIndicatorWithChannel(owned, NewElliottChannelIndicator(owned))
}

func NewElliottScenarioIndicatorWithChannel(swingIndicator *ElliottSwingIndicator, channelIndicator *ElliottChannelIndicator) *ElliottScenarioIndicator {
	if swingIndicator == nil || swingIndicator.series == nil {
		panic("Elliott 情景指标需要摆动来源")
	}
	prototype := elliottSeriesPrototype(swingIndicator.series)
	return NewElliottScenarioIndicatorWithGenerator(swingIndicator, channelIndicator, NewElliottScenarioGenerator(prototype))
}

func NewElliottScenarioIndicatorWithGenerator(swingIndicator *ElliottSwingIndicator, channelIndicator *ElliottChannelIndicator, generator *ElliottScenarioGenerator) *ElliottScenarioIndicator {
	if swingIndicator == nil || swingIndicator.series == nil {
		panic("Elliott 情景指标需要摆动来源")
	}
	if channelIndicator == nil || generator == nil {
		panic("Elliott 情景指标需要通道指标和生成器")
	}
	ownedSwing := swingIndicator.Copy()
	ownedChannel := channelIndicator.Copy()
	ownedGenerator := generator.Copy()
	x := &ElliottScenarioIndicator{
		series: ownedSwing.series, swingIndicator: ownedSwing, channelIndicator: ownedChannel, generator: ownedGenerator,
		degree: ownedSwing.Degree(), values: make([]ElliottScenarioSet, ownedSwing.series.Len()), unstableBars: ownedSwing.UnstableBars(),
	}
	for i := range x.values {
		x.values[i] = x.calculate(i)
	}
	return x
}

// NewPrecomputedElliottScenarioIndicator 将外部或测试生成的逐根情景集合适配为指标。
func NewPrecomputedElliottScenarioIndicator(series *Series, unstable int, sets []ElliottScenarioSet) *ElliottScenarioIndicator {
	if series == nil || unstable < 0 || len(sets) != series.Len() {
		panic("预计算 Elliott 情景指标需要有效行情、非负预热长度及等长集合")
	}
	values := make([]ElliottScenarioSet, len(sets))
	for i, set := range sets {
		values[i] = NewElliottScenarioSet(set.scenarios, set.barIndex)
	}
	return &ElliottScenarioIndicator{series: series, values: values, unstableBars: unstable}
}

func (x *ElliottScenarioIndicator) Value(index int) ElliottScenarioSet { return x.values[index] }
func (x *ElliottScenarioIndicator) UnstableBars() int                  { return x.unstableBars }

func (x *ElliottScenarioIndicator) Series() *Series {
	if x == nil {
		return nil
	}
	return x.series
}

func recentElliottSwings(swings []ElliottSwing) []ElliottSwing {
	if len(swings) <= elliottScenarioSwingWindow {
		return swings
	}
	return slices.Clone(swings[len(swings)-elliottScenarioSwingWindow:])
}

func (x *ElliottScenarioIndicator) calculate(index int) ElliottScenarioSet {
	swings := x.swingIndicator.snapshots[index]
	if len(swings) == 0 {
		return EmptyElliottScenarioSet(index)
	}
	recent := recentElliottSwings(swings)
	if len(recent) == 0 {
		return EmptyElliottScenarioSet(index)
	}
	channel := x.channelIndicator.values[index]
	return x.generator.GenerateAt(recent, x.degree, &channel, index)
}

func (x *ElliottScenarioIndicator) PrimaryScenario(index int) (ElliottScenario, bool) {
	return x.values[index].Base()
}

func (x *ElliottScenarioIndicator) Alternatives(index int) []ElliottScenario {
	return x.values[index].Alternatives()
}

func (x *ElliottScenarioIndicator) Consensus(index int) ElliottPhase {
	return x.values[index].Consensus()
}

func (x *ElliottScenarioIndicator) HasStrongConsensus(index int) bool {
	return x.values[index].HasStrongConsensus()
}

func (x *ElliottScenarioIndicator) PrimaryConfidence(index int) num.Num {
	if scenario, ok := x.PrimaryScenario(index); ok {
		return scenario.ConfidenceScore()
	}
	return prototypeNumber(elliottSeriesPrototype(x.series), 0)
}

func (x *ElliottScenarioIndicator) ConfidenceSpread(index int) float64 {
	return x.values[index].ConfidenceSpread()
}

func (x *ElliottScenarioIndicator) SwingIndicator() *ElliottSwingIndicator {
	if x.swingIndicator == nil {
		return nil
	}
	return x.swingIndicator.Copy()
}

func (x *ElliottScenarioIndicator) ChannelIndicator() *ElliottChannelIndicator {
	if x.channelIndicator == nil {
		return nil
	}
	return x.channelIndicator.Copy()
}

func (x *ElliottScenarioIndicator) Copy() *ElliottScenarioIndicator {
	if x == nil {
		return nil
	}
	if x.swingIndicator == nil || x.channelIndicator == nil || x.generator == nil {
		return NewPrecomputedElliottScenarioIndicator(x.series, x.unstableBars, x.values)
	}
	return NewElliottScenarioIndicatorWithGenerator(x.swingIndicator, x.channelIndicator, x.generator)
}

// ElliottTrendBiasIndicator 将逐根情景集合聚合为方向偏好。
type ElliottTrendBiasIndicator struct {
	scenarioIndicator *ElliottScenarioIndicator
	neutralThreshold  float64
	values            []ElliottTrendBias
	unstableBars      int
}

func NewElliottTrendBiasIndicator(scenarioIndicator *ElliottScenarioIndicator) *ElliottTrendBiasIndicator {
	return NewElliottTrendBiasIndicatorWithThreshold(scenarioIndicator, ElliottDefaultNeutralThreshold)
}

func NewElliottTrendBiasIndicatorWithThreshold(scenarioIndicator *ElliottScenarioIndicator, neutralThreshold float64) *ElliottTrendBiasIndicator {
	if scenarioIndicator == nil || scenarioIndicator.series == nil {
		panic("Elliott 趋势偏差指标需要情景来源")
	}
	owned := scenarioIndicator.Copy()
	x := &ElliottTrendBiasIndicator{
		scenarioIndicator: owned, neutralThreshold: neutralThreshold,
		values: make([]ElliottTrendBias, owned.series.Len()), unstableBars: owned.UnstableBars(),
	}
	for i := range x.values {
		x.values[i] = ElliottTrendBiasFromScenariosWithThreshold(owned.values[i].scenarios, neutralThreshold)
	}
	return x
}

func (x *ElliottTrendBiasIndicator) Value(index int) ElliottTrendBias { return x.values[index] }
func (x *ElliottTrendBiasIndicator) UnstableBars() int                { return x.unstableBars }
func (x *ElliottTrendBiasIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("ElliottTrendBiasIndicator").
		WithOrderedParameters([]ComponentParameter{{"neutralThreshold", descriptorNumberText(num.Double(x.neutralThreshold))}}).
		AddComponent(x.scenarioIndicator.SerializationDescriptor()).Build()
}
func (x *ElliottTrendBiasIndicator) ScenarioIndicator() *ElliottScenarioIndicator {
	return x.scenarioIndicator.Copy()
}
func (x *ElliottTrendBiasIndicator) NeutralThreshold() float64 { return x.neutralThreshold }
func (x *ElliottTrendBiasIndicator) Copy() *ElliottTrendBiasIndicator {
	if x == nil {
		return nil
	}
	return NewElliottTrendBiasIndicatorWithThreshold(x.scenarioIndicator, x.neutralThreshold)
}

// ElliottProjectionIndicator 返回主要情景的价格目标，并可单独计算阶段目标列表。
type ElliottProjectionIndicator struct {
	scenarioIndicator *ElliottScenarioIndicator
	values            []num.Num
	unstableBars      int
}

func NewElliottProjectionIndicator(scenarioIndicator *ElliottScenarioIndicator) *ElliottProjectionIndicator {
	if scenarioIndicator == nil || scenarioIndicator.series == nil {
		panic("Elliott 投影指标需要情景来源")
	}
	owned := scenarioIndicator.Copy()
	x := &ElliottProjectionIndicator{
		scenarioIndicator: owned, values: make([]num.Num, owned.series.Len()), unstableBars: owned.UnstableBars(),
	}
	for i := range x.values {
		x.values[i] = num.NaN()
		if scenario, ok := owned.values[i].Base(); ok && !scenario.PrimaryTarget.IsNaN() {
			x.values[i] = scenario.PrimaryTarget
		}
	}
	return x
}

func (x *ElliottProjectionIndicator) Value(index int) num.Num { return x.values[index] }
func (x *ElliottProjectionIndicator) UnstableBars() int       { return x.unstableBars }
func (x *ElliottProjectionIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("ElliottProjectionIndicator").
		AddComponent(x.scenarioIndicator.SerializationDescriptor()).Build()
}
func (x *ElliottProjectionIndicator) Indicator() Indicator {
	result := Indicator{series: x.scenarioIndicator.series, values: x.values, unstable: x.unstableBars}
	result.component = x.SerializationDescriptor()
	return result
}

func (x *ElliottProjectionIndicator) AllTargets(index int) []num.Num {
	if scenario, ok := x.scenarioIndicator.values[index].Base(); ok {
		return cloneNums(scenario.FibonacciTargets)
	}
	return []num.Num{}
}

func projectElliottTarget(base, amplitude, multiplier num.Num, additive bool) num.Num {
	projection := amplitude.Mul(multiplier)
	if additive {
		return base.Add(projection)
	}
	return base.Sub(projection)
}

func (x *ElliottProjectionIndicator) CalculateTargets(swings []ElliottSwing, phase ElliottPhase) []num.Num {
	targets := make([]num.Num, 0, 3)
	if len(swings) == 0 || phase > ElliottCorrectiveC {
		return targets
	}
	prototype := elliottSeriesPrototype(x.scenarioIndicator.series)
	if phase.IsImpulse() {
		wave1 := swings[0]
		wave1Amplitude := wave1.Amplitude()
		bullish := wave1.IsRising()
		if phase == ElliottWave2 && len(swings) >= 2 {
			base := swings[1].ToPrice
			for _, multiplier := range []float64{1.618, 2.618, 1.0} {
				targets = append(targets, projectElliottTarget(base, wave1Amplitude, prototypeNumber(prototype, multiplier), bullish))
			}
		}
		if phase == ElliottWave4 && len(swings) >= 4 {
			base := swings[3].ToPrice
			for _, multiplier := range []float64{1.0, 0.618, 1.618} {
				targets = append(targets, projectElliottTarget(base, wave1Amplitude, prototypeNumber(prototype, multiplier), bullish))
			}
		}
		return targets
	}
	if phase.IsCorrective() && phase == ElliottCorrectiveB && len(swings) >= 2 {
		waveA := swings[0]
		base := swings[1].ToPrice
		for _, multiplier := range []float64{1.0, 1.618, 0.618} {
			targets = append(targets, projectElliottTarget(base, waveA.Amplitude(), prototypeNumber(prototype, multiplier), !waveA.IsRising()))
		}
	}
	return targets
}

func (x *ElliottProjectionIndicator) Copy() *ElliottProjectionIndicator {
	if x == nil {
		return nil
	}
	return NewElliottProjectionIndicator(x.scenarioIndicator)
}

// ElliottConfluenceIndicator 汇总斐波那契比率命中与通道包含情况。
type ElliottConfluenceIndicator struct {
	priceIndicator                                 Indicator
	ratioIndicator                                 *ElliottRatioIndicator
	channelIndicator                               *ElliottChannelIndicator
	retracementLevels, extensionLevels             []num.Num
	ratioTolerance, channelTolerance, minimumScore num.Num
	values                                         []num.Num
	unstableBars                                   int
}

func NewElliottConfluenceIndicator(priceIndicator Indicator, ratioIndicator *ElliottRatioIndicator, channelIndicator *ElliottChannelIndicator) *ElliottConfluenceIndicator {
	prototype := elliottSeriesPrototype(priceIndicator.series)
	toLevels := func(values ...float64) []num.Num {
		result := make([]num.Num, len(values))
		for i, value := range values {
			result[i] = prototypeNumber(prototype, value)
		}
		return result
	}
	return NewElliottConfluenceIndicatorWithLevels(priceIndicator, ratioIndicator, channelIndicator,
		toLevels(.236, .382, .5, .618, .786, 1.0), toLevels(1.272, 1.414, 1.618, 2.0),
		prototypeNumber(prototype, .05), prototypeNumber(prototype, .5), prototypeNumber(prototype, 2))
}

func NewElliottConfluenceIndicatorWithLevels(priceIndicator Indicator, ratioIndicator *ElliottRatioIndicator, channelIndicator *ElliottChannelIndicator, retracementLevels, extensionLevels []num.Num, ratioTolerance, channelTolerance, minimumScore num.Num) *ElliottConfluenceIndicator {
	if priceIndicator.series == nil || ratioIndicator == nil || channelIndicator == nil {
		panic("Elliott 汇合指标需要价格、比率及通道来源")
	}
	x := &ElliottConfluenceIndicator{
		priceIndicator: priceIndicator, ratioIndicator: ratioIndicator.Copy(), channelIndicator: channelIndicator.Copy(),
		retracementLevels: slices.Clone(retracementLevels), extensionLevels: slices.Clone(extensionLevels),
		ratioTolerance: ratioTolerance, channelTolerance: channelTolerance, minimumScore: minimumScore,
		values:       make([]num.Num, priceIndicator.series.Len()),
		unstableBars: max(max(priceIndicator.unstable, ratioIndicator.UnstableBars()), channelIndicator.UnstableBars()),
	}
	for i := range x.values {
		score := 0
		if x.matchesRatioLevel(x.ratioIndicator.Value(i)) {
			score++
		}
		channel := x.channelIndicator.Value(i)
		price := priceIndicator.Value(i)
		if channel.IsValid() && channel.Contains(price, channelTolerance) {
			score++
		}
		x.values[i] = prototypeNumber(elliottSeriesPrototype(priceIndicator.series), float64(score))
	}
	return x
}

func (x *ElliottConfluenceIndicator) matchesRatioLevel(ratio ElliottRatio) bool {
	if ratio.Type == ElliottRatioNone || ratio.Value.IsNaN() {
		return false
	}
	levels := x.extensionLevels
	if ratio.Type == ElliottRetracement {
		levels = x.retracementLevels
	}
	for _, level := range levels {
		if level.IsNaN() {
			continue
		}
		distance := ratio.Value.Sub(level).Abs()
		if !numGreaterThan(distance, x.ratioTolerance) {
			return true
		}
	}
	return false
}

func (x *ElliottConfluenceIndicator) Value(index int) num.Num { return x.values[index] }
func (x *ElliottConfluenceIndicator) UnstableBars() int       { return x.unstableBars }

func (x *ElliottConfluenceIndicator) IsConfluent(index int) bool {
	score := x.values[index]
	if score.IsNaN() {
		return false
	}
	return numGreaterOrEqual(score, x.minimumScore)
}

// SerializationDescriptor 返回 Elliott 汇合指标的规范描述符。
func (x *ElliottConfluenceIndicator) SerializationDescriptor() *ComponentDescriptor {
	encode := func(levels []num.Num) []any {
		encoded := make([]any, len(levels))
		for i, level := range levels {
			encoded[i] = descriptorNumberText(level)
		}
		return encoded
	}
	return NewComponentDescriptorBuilder().WithType("ElliottConfluenceIndicator").WithOrderedParameters([]ComponentParameter{
		{"retracementLevels", encode(x.retracementLevels)}, {"extensionLevels", encode(x.extensionLevels)},
		{"ratioTolerance", descriptorNumberText(x.ratioTolerance)}, {"channelTolerance", descriptorNumberText(x.channelTolerance)},
		{"minimumScore", descriptorNumberText(x.minimumScore)},
	}).AddComponent(x.priceIndicator.serializationChild()).
		AddComponent(x.ratioIndicator.SerializationDescriptor()).
		AddComponent(x.channelIndicator.SerializationDescriptor()).Build()
}

func (x *ElliottConfluenceIndicator) Indicator() Indicator {
	result := Indicator{series: x.priceIndicator.series, values: x.values, unstable: x.unstableBars}
	result.component = x.SerializationDescriptor()
	return result
}

func (x *ElliottConfluenceIndicator) Copy() *ElliottConfluenceIndicator {
	if x == nil {
		return nil
	}
	return NewElliottConfluenceIndicatorWithLevels(x.priceIndicator, x.ratioIndicator, x.channelIndicator,
		x.retracementLevels, x.extensionLevels, x.ratioTolerance, x.channelTolerance, x.minimumScore)
}

// InvalidationMode 控制 Elliott 失效价的聚合方式。
type InvalidationMode uint8

const (
	InvalidationPrimary InvalidationMode = iota
	InvalidationConservative
	InvalidationAggressive
)

// ElliottDirectionalSelection 保存选定的方向失效价及来源方向。
type ElliottDirectionalSelection struct {
	Level   num.Num
	Bullish bool
}

// FoldElliottDirectionalInvalidations 按方向折叠失效价。看涨与保守模式取最高，反向或激进模式取最低。
func FoldElliottDirectionalInvalidations(scenarios []ElliottScenario, bullishDirection, conservative bool) (num.Num, bool) {
	hasFolded := false
	var folded num.Num
	for _, scenario := range scenarios {
		if conservative && !scenario.IsHighConfidence() {
			continue
		}
		if !scenario.HasKnownDirection() || scenario.IsBullish() != bullishDirection {
			continue
		}
		invalidation := scenario.InvalidationPrice
		if invalidation.IsNaN() {
			continue
		}
		takeMaximum := bullishDirection == conservative
		if !hasFolded {
			folded, hasFolded = invalidation, true
		} else if takeMaximum {
			folded = folded.Max(invalidation)
		} else {
			folded = folded.Min(invalidation)
		}
	}
	return folded, hasFolded
}

// SelectElliottInvalidationAcrossDirections 根据与参考价的距离选择方向失效价，等距时选择看涨一侧。
func SelectElliottInvalidationAcrossDirections(bullish, bearish num.Num, hasBullish, hasBearish bool, reference num.Num, preferWidest bool) ElliottDirectionalSelection {
	if !hasBullish && !hasBearish {
		return ElliottDirectionalSelection{Level: num.NaN(), Bullish: true}
	}
	if !hasBullish {
		return ElliottDirectionalSelection{Level: bearish, Bullish: false}
	}
	if !hasBearish {
		return ElliottDirectionalSelection{Level: bullish, Bullish: true}
	}
	if reference.IsNaN() {
		return ElliottDirectionalSelection{Level: bullish, Bullish: true}
	}
	bullishDistance := bullish.Sub(reference).Abs()
	bearishDistance := bearish.Sub(reference).Abs()
	takeBearish := false
	if preferWidest {
		takeBearish = numGreaterThan(bearishDistance, bullishDistance)
	} else {
		takeBearish = numGreaterThan(bullishDistance, bearishDistance)
	}
	if takeBearish {
		return ElliottDirectionalSelection{Level: bearish, Bullish: false}
	}
	return ElliottDirectionalSelection{Level: bullish, Bullish: true}
}

// ElliottInvalidationLevelIndicator 返回主要、保守或激进模式下的失效价位。
type ElliottInvalidationLevelIndicator struct {
	scenarioIndicator *ElliottScenarioIndicator
	mode              InvalidationMode
	values            []num.Num
	unstableBars      int
}

func NewElliottInvalidationLevelIndicator(scenarioIndicator *ElliottScenarioIndicator) *ElliottInvalidationLevelIndicator {
	return NewElliottInvalidationLevelIndicatorWithMode(scenarioIndicator, InvalidationPrimary)
}

func NewElliottInvalidationLevelIndicatorWithMode(scenarioIndicator *ElliottScenarioIndicator, mode InvalidationMode) *ElliottInvalidationLevelIndicator {
	if scenarioIndicator == nil || scenarioIndicator.series == nil {
		panic("Elliott 失效价指标需要情景来源")
	}
	if mode > InvalidationAggressive {
		panic("Elliott 失效价模式无效")
	}
	owned := scenarioIndicator.Copy()
	x := &ElliottInvalidationLevelIndicator{
		scenarioIndicator: owned, mode: mode, values: make([]num.Num, owned.series.Len()), unstableBars: owned.UnstableBars(),
	}
	for i := range x.values {
		x.values[i] = x.calculate(i)
	}
	return x
}

func (x *ElliottInvalidationLevelIndicator) calculate(index int) num.Num {
	set := x.scenarioIndicator.values[index]
	switch x.mode {
	case InvalidationPrimary:
		if base, ok := set.Base(); ok {
			return base.InvalidationPrice
		}
		return num.NaN()
	default:
		if set.IsEmpty() {
			return num.NaN()
		}
		reference := x.scenarioIndicator.series.Bar(index).Close
		conservative := x.mode == InvalidationConservative
		bullish, hasBullish := FoldElliottDirectionalInvalidations(set.scenarios, true, conservative)
		bearish, hasBearish := FoldElliottDirectionalInvalidations(set.scenarios, false, conservative)
		return SelectElliottInvalidationAcrossDirections(bullish, bearish, hasBullish, hasBearish, reference, !conservative).Level
	}
}

func (x *ElliottInvalidationLevelIndicator) Value(index int) num.Num { return x.values[index] }
func (x *ElliottInvalidationLevelIndicator) UnstableBars() int       { return x.unstableBars }
func (x *ElliottInvalidationLevelIndicator) SerializationDescriptor() *ComponentDescriptor {
	mode := "PRIMARY"
	if x.mode == InvalidationConservative {
		mode = "CONSERVATIVE"
	} else if x.mode == InvalidationAggressive {
		mode = "AGGRESSIVE"
	}
	return NewComponentDescriptorBuilder().WithType("ElliottInvalidationLevelIndicator").
		WithOrderedParameters([]ComponentParameter{{"mode", mode}}).
		AddComponent(x.scenarioIndicator.SerializationDescriptor()).Build()
}
func (x *ElliottInvalidationLevelIndicator) Indicator() Indicator {
	result := Indicator{series: x.scenarioIndicator.series, values: x.values, unstable: x.unstableBars}
	result.component = x.SerializationDescriptor()
	return result
}
func (x *ElliottInvalidationLevelIndicator) Mode() InvalidationMode { return x.mode }
func (x *ElliottInvalidationLevelIndicator) ScenarioIndicator() *ElliottScenarioIndicator {
	return x.scenarioIndicator.Copy()
}

func (x *ElliottInvalidationLevelIndicator) IsInvalidated(index int, price num.Num) bool {
	primary, ok := x.scenarioIndicator.values[index].Base()
	return ok && primary.HasKnownDirection() && primary.IsInvalidatedBy(price)
}

func (x *ElliottInvalidationLevelIndicator) DistanceToInvalidation(index int, currentPrice num.Num) num.Num {
	invalidation := x.values[index]
	if invalidation.IsNaN() || currentPrice.IsNaN() {
		return num.NaN()
	}
	primary, ok := x.scenarioIndicator.values[index].Base()
	if !ok || !primary.HasKnownDirection() {
		return num.NaN()
	}
	bullish := primary.IsBullish()
	if x.mode != InvalidationPrimary {
		bullish = x.selectedSideBullish(index)
	}
	if bullish {
		return currentPrice.Sub(invalidation)
	}
	return invalidation.Sub(currentPrice)
}

func (x *ElliottInvalidationLevelIndicator) selectedSideBullish(index int) bool {
	scenarios := x.scenarioIndicator.values[index].scenarios
	conservative := x.mode == InvalidationConservative
	reference := x.scenarioIndicator.series.Bar(index).Close
	bullish, hasBullish := FoldElliottDirectionalInvalidations(scenarios, true, conservative)
	bearish, hasBearish := FoldElliottDirectionalInvalidations(scenarios, false, conservative)
	return SelectElliottInvalidationAcrossDirections(bullish, bearish, hasBullish, hasBearish, reference, !conservative).Bullish
}

func (x *ElliottInvalidationLevelIndicator) Copy() *ElliottInvalidationLevelIndicator {
	if x == nil {
		return nil
	}
	return NewElliottInvalidationLevelIndicatorWithMode(x.scenarioIndicator, x.mode)
}
