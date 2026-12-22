package ta

import (
	"errors"
	"math"
	"slices"
	"time"

	"github.com/biuware/ta4go/num"
)

const (
	runnerDefaultFastFractalWindow        = 3
	runnerDefaultSlowFractalWindow        = 8
	runnerDefaultScenarioSwingWindow      = 0
	runnerBroadHistoryBarThreshold        = 250
	runnerDefaultCompressorMinBars        = 2
	runnerBroadCompressorMinBars          = 1
	runnerBroadScenarioMultiplier         = 40
	runnerBroadScenarioCap                = 1000
	runnerWindowSnapMinBars               = 8
	runnerWindowSnapMaxBars               = 60
	runnerWindowSnapFraction              = 0.15
	runnerDefaultBaseConfidenceWeight     = 0.7
	runnerDefaultNeutralCrossDegreeScore  = 0.5
	runnerStructuralSelectionWeight       = 0.20
	runnerDirectionCompatibilityWeight    = 0.55
	runnerStructureCompatibilityWeight    = 0.30
	runnerInvalidationCompatibilityWeight = 0.15
)

// ElliottSeriesSelector 为每个级别选择待分析行情。
type ElliottSeriesSelector func(series *Series, degree ElliottDegree) *Series

// ElliottDegreeAnalysisRunner 对选定序列执行单级别分析。
type ElliottDegreeAnalysisRunner func(series *Series, degree ElliottDegree) *ElliottAnalysisResult

// ElliottConfidenceModelFactory 根据行情数值原型创建置信度模型。
type ElliottConfidenceModelFactory func(prototype num.Num) ConfidenceModel

// ElliottWaveAnalysisRunner 执行单次多级别 Elliott 分析并重排基础情景。
type ElliottWaveAnalysisRunner struct {
	baseDegree                      ElliottDegree
	higherDegrees                   int
	lowerDegrees                    int
	seriesSelector                  ElliottSeriesSelector
	analysisRunner                  ElliottDegreeAnalysisRunner
	baseConfidenceWeight            float64
	usesDefaultAnalysisRunner       bool
	usesDefaultSwingDetector        bool
	logicProfile                    ElliottLogicProfile
	swingDetector                   ElliottSwingDetector
	swingFilter                     ElliottSwingFilter
	confidenceModelFactory          ElliottConfidenceModelFactory
	patternSet                      PatternSet
	minConfidence                   float64
	maxScenarios                    int
	scenarioSwingWindow             int
	includeProvisionalTerminalSwing bool
}

// ElliottWaveAnalysisRunnerBuilder 链式配置分析运行器。
type ElliottWaveAnalysisRunnerBuilder struct {
	baseDegree                      ElliottDegree
	hasBaseDegree                   bool
	higherDegrees, lowerDegrees     int
	higherDegreesExplicit           bool
	lowerDegreesExplicit            bool
	maxScenariosExplicit            bool
	scenarioSwingWindowExplicit     bool
	seriesSelector                  ElliottSeriesSelector
	analysisRunner                  ElliottDegreeAnalysisRunner
	baseConfidenceWeight            float64
	baseConfidenceWeightExplicit    bool
	logicProfile                    ElliottLogicProfile
	swingDetector                   ElliottSwingDetector
	swingFilter                     ElliottSwingFilter
	confidenceModelFactory          ElliottConfidenceModelFactory
	patternSet                      *PatternSet
	minConfidence                   float64
	maxScenarios                    int
	scenarioSwingWindow             int
	includeProvisionalTerminalSwing bool
}

func NewElliottWaveAnalysisRunnerBuilder() *ElliottWaveAnalysisRunnerBuilder {
	return &ElliottWaveAnalysisRunnerBuilder{
		higherDegrees: 1, lowerDegrees: 1, baseConfidenceWeight: runnerDefaultBaseConfidenceWeight,
		logicProfile: ElliottOrthodoxClassical, minConfidence: DefaultScenarioMinConfidence,
		maxScenarios: DefaultScenarioMaxCount, scenarioSwingWindow: runnerDefaultScenarioSwingWindow,
		includeProvisionalTerminalSwing: true,
	}
}

func (b *ElliottWaveAnalysisRunnerBuilder) Degree(degree ElliottDegree) *ElliottWaveAnalysisRunnerBuilder {
	degree.validate()
	b.baseDegree, b.hasBaseDegree = degree, true
	return b
}

func (b *ElliottWaveAnalysisRunnerBuilder) HigherDegrees(count int) *ElliottWaveAnalysisRunnerBuilder {
	if count < 0 {
		panic("较高级别数量不能为负")
	}
	b.higherDegrees, b.higherDegreesExplicit = count, true
	return b
}

func (b *ElliottWaveAnalysisRunnerBuilder) LowerDegrees(count int) *ElliottWaveAnalysisRunnerBuilder {
	if count < 0 {
		panic("较低级别数量不能为负")
	}
	b.lowerDegrees, b.lowerDegreesExplicit = count, true
	return b
}

func (b *ElliottWaveAnalysisRunnerBuilder) SeriesSelector(selector ElliottSeriesSelector) *ElliottWaveAnalysisRunnerBuilder {
	if selector == nil {
		panic("序列选择器不能为空")
	}
	b.seriesSelector = selector
	return b
}

func (b *ElliottWaveAnalysisRunnerBuilder) AnalysisRunner(runner ElliottDegreeAnalysisRunner) *ElliottWaveAnalysisRunnerBuilder {
	if runner == nil {
		panic("分析运行函数不能为空")
	}
	b.analysisRunner = runner
	return b
}

func (b *ElliottWaveAnalysisRunnerBuilder) BaseConfidenceWeight(weight float64) *ElliottWaveAnalysisRunnerBuilder {
	if weight < 0 || weight > 1 {
		panic("基础置信度权重必须位于零至一")
	}
	b.baseConfidenceWeight, b.baseConfidenceWeightExplicit = weight, true
	return b
}

func (b *ElliottWaveAnalysisRunnerBuilder) LogicProfile(profile ElliottLogicProfile) *ElliottWaveAnalysisRunnerBuilder {
	profile.definition()
	b.logicProfile = profile
	return b
}

func (b *ElliottWaveAnalysisRunnerBuilder) SwingDetector(detector ElliottSwingDetector) *ElliottWaveAnalysisRunnerBuilder {
	if detector == nil {
		panic("摆动检测器不能为空")
	}
	b.swingDetector = detector
	return b
}

func (b *ElliottWaveAnalysisRunnerBuilder) SwingFilter(filter ElliottSwingFilter) *ElliottWaveAnalysisRunnerBuilder {
	b.swingFilter = filter
	return b
}

func (b *ElliottWaveAnalysisRunnerBuilder) IncludeProvisionalTerminalSwing(include bool) *ElliottWaveAnalysisRunnerBuilder {
	b.includeProvisionalTerminalSwing = include
	return b
}

func (b *ElliottWaveAnalysisRunnerBuilder) ConfidenceModel(model ConfidenceModel) *ElliottWaveAnalysisRunnerBuilder {
	if model == nil {
		panic("置信度模型不能为空")
	}
	b.confidenceModelFactory = func(num.Num) ConfidenceModel { return model }
	return b
}

func (b *ElliottWaveAnalysisRunnerBuilder) ConfidenceModelFactory(factory ElliottConfidenceModelFactory) *ElliottWaveAnalysisRunnerBuilder {
	if factory == nil {
		panic("置信度模型工厂不能为空")
	}
	b.confidenceModelFactory = factory
	return b
}

func (b *ElliottWaveAnalysisRunnerBuilder) PatternSet(patterns PatternSet) *ElliottWaveAnalysisRunnerBuilder {
	p := patterns
	b.patternSet = &p
	return b
}

func (b *ElliottWaveAnalysisRunnerBuilder) MinConfidence(minimum float64) *ElliottWaveAnalysisRunnerBuilder {
	if minimum < 0 || minimum > 1 {
		panic("最小置信度必须位于零至一")
	}
	b.minConfidence = minimum
	return b
}

func (b *ElliottWaveAnalysisRunnerBuilder) MaxScenarios(maximum int) *ElliottWaveAnalysisRunnerBuilder {
	if maximum <= 0 {
		panic("最大情景数必须为正")
	}
	b.maxScenarios, b.maxScenariosExplicit = maximum, true
	return b
}

func (b *ElliottWaveAnalysisRunnerBuilder) ScenarioSwingWindow(window int) *ElliottWaveAnalysisRunnerBuilder {
	if window < 0 {
		panic("情景摆动窗口不能为负")
	}
	b.scenarioSwingWindow, b.scenarioSwingWindowExplicit = window, true
	return b
}

func (b *ElliottWaveAnalysisRunnerBuilder) Build() *ElliottWaveAnalysisRunner {
	if !b.hasBaseDegree {
		panic("必须配置基础 Elliott 级别")
	}
	profile := b.logicProfile
	higher, lower := b.higherDegrees, b.lowerDegrees
	if !b.higherDegreesExplicit {
		higher = profile.HigherDegrees()
	}
	if !b.lowerDegreesExplicit {
		lower = profile.LowerDegrees()
	}
	maxScenarios := b.maxScenarios
	if !b.maxScenariosExplicit {
		maxScenarios = profile.MaxScenarios()
	}
	scenarioWindow := b.scenarioSwingWindow
	if !b.scenarioSwingWindowExplicit {
		scenarioWindow = profile.ScenarioSwingWindow()
	}
	seriesSelector := b.seriesSelector
	if seriesSelector == nil {
		seriesSelector = defaultElliottSeriesSelector
	}
	usesDefaultDetector := b.swingDetector == nil
	detector := b.swingDetector
	if usesDefaultDetector {
		if profile.VolatilityScaledSwingProcessing() {
			detector = NewAdaptiveZigZagElliottSwingDetector(DefaultAdaptiveZigZagConfig())
		} else {
			detector = defaultHierarchicalElliottSwingDetector(b.baseDegree, profile.BaseFractalWindow())
		}
	}
	modelFactory := b.confidenceModelFactory
	if modelFactory == nil {
		if profile.PatternAwareConfidence() {
			modelFactory = func(prototype num.Num) ConfidenceModel { return PatternAwareScenarioTypeConfidenceModel(prototype) }
		} else {
			modelFactory = func(prototype num.Num) ConfidenceModel { return DefaultScenarioTypeConfidenceModel(prototype) }
		}
	}
	patterns := profile.PatternSet()
	if b.patternSet != nil {
		patterns = *b.patternSet
	}
	supporting := max(0, higher) + max(0, lower)
	baseWeight := 1.0
	if supporting != 0 {
		if b.baseConfidenceWeightExplicit {
			baseWeight = b.baseConfidenceWeight
		} else {
			baseWeight = profile.BaseConfidenceWeight()
		}
	}
	usesDefaultAnalysis := b.analysisRunner == nil
	r := &ElliottWaveAnalysisRunner{
		baseDegree: b.baseDegree, higherDegrees: higher, lowerDegrees: lower, seriesSelector: seriesSelector,
		baseConfidenceWeight: baseWeight, usesDefaultAnalysisRunner: usesDefaultAnalysis,
		usesDefaultSwingDetector: usesDefaultDetector, logicProfile: profile, swingDetector: detector,
		swingFilter: b.swingFilter, confidenceModelFactory: modelFactory, patternSet: patterns,
		minConfidence: b.minConfidence, maxScenarios: maxScenarios, scenarioSwingWindow: scenarioWindow,
		includeProvisionalTerminalSwing: b.includeProvisionalTerminalSwing,
	}
	if usesDefaultAnalysis {
		r.analysisRunner = r.runDefaultAnalysis
	} else {
		r.analysisRunner = b.analysisRunner
	}
	return r
}

func (r *ElliottWaveAnalysisRunner) Copy() *ElliottWaveAnalysisRunner {
	b := NewElliottWaveAnalysisRunnerBuilder()
	b.Degree(r.baseDegree)
	b.HigherDegrees(r.higherDegrees)
	b.LowerDegrees(r.lowerDegrees)
	b.MaxScenarios(r.maxScenarios)
	b.ScenarioSwingWindow(r.scenarioSwingWindow)
	b.SeriesSelector(r.seriesSelector)
	if !r.usesDefaultAnalysisRunner {
		b.AnalysisRunner(r.analysisRunner)
	}
	b.BaseConfidenceWeight(r.baseConfidenceWeight)
	b.LogicProfile(r.logicProfile)
	if !r.usesDefaultSwingDetector {
		b.SwingDetector(r.swingDetector)
	}
	b.swingFilter = r.swingFilter
	b.confidenceModelFactory = r.confidenceModelFactory
	patterns := r.patternSet
	b.patternSet = &patterns
	b.minConfidence = r.minConfidence
	b.includeProvisionalTerminalSwing = r.includeProvisionalTerminalSwing
	return b.Build()
}

// Analyze 对行情运行多级别分析并返回交叉级别重排结果。
func (r *ElliottWaveAnalysisRunner) Analyze(series *Series) (ElliottWaveAnalysisResult, error) {
	if series == nil || series.Len() == 0 {
		return ElliottWaveAnalysisResult{}, errors.New("行情不能为空")
	}
	notes := []string{}
	degrees := runnerDegreesToAnalyze(r.baseDegree, r.higherDegrees, r.lowerDegrees)
	analyses := make([]ElliottDegreeAnalysis, 0, len(degrees))
	var baseResult *ElliottAnalysisResult
	baseAnalysisIndex := -1
	for _, degree := range degrees {
		selected := r.seriesSelector(series, degree)
		if selected == nil || selected.Len() == 0 {
			notes = append(notes, "Skipped "+degree.String()+" analysis: selected series was empty")
			continue
		}
		barDuration := selected.Bar(0).Period
		barCount := selected.Len()
		historyFit := r.safeHistoryFitScore(degree, barDuration, barCount, &notes)
		result := r.analysisRunner(selected, degree)
		if result == nil {
			notes = append(notes, "Skipped "+degree.String()+" analysis: runner returned null result")
			continue
		}
		snapshot, err := NewElliottDegreeAnalysis(degree, result.Index, barCount, barDuration, historyFit, *result)
		if err != nil {
			return ElliottWaveAnalysisResult{}, err
		}
		analyses = append(analyses, snapshot)
		if degree == r.baseDegree {
			copyResult := *result
			baseResult = &copyResult
			baseAnalysisIndex = len(analyses) - 1
		}
	}
	if baseResult == nil {
		return ElliottWaveAnalysisResult{}, errors.New("基础级别 " + r.baseDegree.String() + " 分析不可用")
	}
	ranked := r.scoreBaseScenarios(*baseResult, analyses)
	if baseAnalysisIndex >= 0 && (baseResult.Scenarios.Size() > r.maxScenarios || len(ranked) > r.maxScenarios) {
		clippedRanked := ranked[:min(r.maxScenarios, len(ranked))]
		clippedBase := r.clipAnalysisResult(*baseResult, clippedRanked)
		snapshot := analyses[baseAnalysisIndex]
		snapshot.Analysis = clippedBase
		analyses[baseAnalysisIndex] = snapshot
	}
	return NewElliottWaveAnalysisResult(r.baseDegree, analyses, ranked, notes)
}

func runnerDegreesToAnalyze(base ElliottDegree, higher, lower int) []ElliottDegree {
	higherDegrees := make([]ElliottDegree, 0, max(0, higher))
	cursor := base
	for range higher {
		next := cursor.HigherDegree()
		if next == cursor {
			break
		}
		higherDegrees = append(higherDegrees, next)
		cursor = next
	}
	slices.Reverse(higherDegrees)
	degrees := make([]ElliottDegree, 0, len(higherDegrees)+1+max(0, lower))
	degrees = append(degrees, higherDegrees...)
	degrees = append(degrees, base)
	cursor = base
	for range lower {
		next := cursor.LowerDegree()
		if next == cursor {
			break
		}
		degrees = append(degrees, next)
		cursor = next
	}
	return degrees
}

func defaultElliottSeriesSelector(series *Series, degree ElliottDegree) *Series {
	if series == nil {
		panic("序列选择器需要行情")
	}
	degree.validate()
	if series.Len() == 0 {
		return series
	}
	barDuration := series.Bar(0).Period
	if barDuration <= 0 {
		return series
	}
	history := degree.RecommendedHistory()
	if !history.HasMax() {
		return series
	}
	daysPerBar := float64(barDuration.Milliseconds()) / float64((24 * time.Hour).Milliseconds())
	if daysPerBar <= 0 {
		return series
	}
	availableBars := series.Len()
	maxBars := max(1, int(math.Floor(history.MaxDays/daysPerBar)))
	targetBars := min(availableBars, maxBars)
	if targetBars >= availableBars {
		return series
	}
	startIndex := max(0, availableBars-targetBars)
	return newSubSeries(series, startIndex, availableBars)
}

func newSubSeries(series *Series, start, endExclusive int) *Series {
	if series == nil {
		panic("无法从空行情创建子序列")
	}
	if start < 0 || endExclusive < start || endExclusive > series.Len() {
		panic("子序列范围无效")
	}
	return &Series{bars: slices.Clone(series.bars[start:endExclusive])}
}

func (r *ElliottWaveAnalysisRunner) safeHistoryFitScore(degree ElliottDegree, duration time.Duration, barCount int, notes *[]string) float64 {
	if duration <= 0 || barCount <= 0 {
		return 0
	}
	score := degree.HistoryFitScore(duration, barCount)
	if score < 1 {
		*notes = append(*notes, "Degree "+degree.String()+" has limited history fit: "+formatScoreTwo(score))
	}
	return score
}

func (r *ElliottWaveAnalysisRunner) internalScenarioBudget(series *Series) int {
	if !r.usesDefaultAnalysisRunner || r.usesVolatilityScaledSwingProcessing() || r.scenarioSwingWindow != 0 || series.Len() < runnerBroadHistoryBarThreshold {
		return r.maxScenarios
	}
	return max(r.maxScenarios, min(runnerBroadScenarioCap, r.maxScenarios*runnerBroadScenarioMultiplier))
}

func (r *ElliottWaveAnalysisRunner) usesVolatilityScaledSwingProcessing() bool {
	return r.logicProfile.VolatilityScaledSwingProcessing()
}

func (r *ElliottWaveAnalysisRunner) runDefaultAnalysis(series *Series, degree ElliottDegree) *ElliottAnalysisResult {
	return r.runDefaultAnalysisWithBudget(series, degree, r.internalScenarioBudget(series))
}

func (r *ElliottWaveAnalysisRunner) runDefaultAnalysisWithBudget(series *Series, degree ElliottDegree, budget int) *ElliottAnalysisResult {
	if series == nil || degree > ElliottSubMinuette {
		panic("默认 Elliott 分析参数无效")
	}
	filter := r.swingFilter
	if filter == nil && !r.usesVolatilityScaledSwingProcessing() {
		filter = NewMinMagnitudeElliottSwingFilter(r.defaultMinRelativeMagnitude(series, degree))
	}
	var compressor *ElliottSwingCompressor
	if !r.usesVolatilityScaledSwingProcessing() {
		compressor = r.defaultSwingCompressor(series, degree)
	}
	result := r.runSingleDegreePipeline(series, degree, r.swingDetector, filter, compressor, budget)
	return &result
}

func (r *ElliottWaveAnalysisRunner) defaultMinRelativeMagnitude(series *Series, degree ElliottDegree) float64 {
	standard := runnerScale(r.baseDegree, degree, 0.20, 1.5, 0.05, 0.60)
	if r.scenarioSwingWindow != 0 || series.Len() < runnerBroadHistoryBarThreshold {
		return standard
	}
	broad := runnerScale(r.baseDegree, degree, 0.005, 1.35, 0.001, 0.10)
	return math.Min(standard, broad)
}

func (r *ElliottWaveAnalysisRunner) defaultSwingCompressor(series *Series, degree ElliottDegree) *ElliottSwingCompressor {
	if r.scenarioSwingWindow != 0 || series.Len() < runnerBroadHistoryBarThreshold {
		percentage := runnerScale(r.baseDegree, degree, 0.01, 1.5, 0.0025, 0.05)
		minimumBars := max(1, runnerDefaultCompressorMinBars+int(r.baseDegree)-int(degree))
		compressor, err := NewElliottSwingCompressorPercentage(series.Close(), percentage, minimumBars)
		if err != nil {
			panic(err)
		}
		return compressor
	}
	percentage := runnerScale(r.baseDegree, degree, 0.002, 1.15, 0.0005, 0.01)
	compressor, err := NewElliottSwingCompressorPercentage(series.Close(), percentage, runnerBroadCompressorMinBars)
	if err != nil {
		panic(err)
	}
	return compressor
}

func runnerScale(base, target ElliottDegree, baseValue, factorPerDegree, minValue, maxValue float64) float64 {
	delta := int(base) - int(target)
	value := baseValue * math.Pow(factorPerDegree, float64(delta))
	if value < minValue {
		return minValue
	}
	if value > maxValue {
		return maxValue
	}
	return value
}

func runnerScaleWindow(base, target ElliottDegree, baseWindow, minWindow, maxWindow int) int {
	scaled := runnerScale(base, target, float64(baseWindow), 1.45, float64(minWindow), float64(maxWindow))
	return max(minWindow, min(maxWindow, int(math.Round(scaled))))
}

func defaultHierarchicalElliottSwingDetector(baseDegree ElliottDegree, baseFractalWindow int) ElliottSwingDetector {
	baseDegree.validate()
	clampedBaseWindow := max(2, baseFractalWindow)
	return ElliottSwingDetectorFunc(func(series *Series, index int, degree ElliottDegree) ElliottSwingDetectorResult {
		fastWindow := runnerScaleWindow(baseDegree, degree, clampedBaseWindow, 2, 21)
		slowBaseWindow := max(fastWindow+1, clampedBaseWindow*2+1)
		slowWindow := runnerScaleWindow(baseDegree, degree, slowBaseWindow, fastWindow+1, 55)
		zigzagConfig := AdaptiveZigZagConfig{
			ATRPeriod: max(8, fastWindow*4), ATRMultiplier: 1 + float64(clampedBaseWindow)*.08,
			SmoothingPeriod: max(2, clampedBaseWindow),
		}
		detector := NewCompositeElliottSwingDetector(PivotUnion,
			NewAdaptiveZigZagElliottSwingDetector(zigzagConfig),
			NewFractalElliottSwingDetector(fastWindow), NewFractalElliottSwingDetector(slowWindow))
		return detector.Detect(series, index, degree)
	})
}

func (r *ElliottWaveAnalysisRunner) runSingleDegreePipeline(series *Series, degree ElliottDegree, detector ElliottSwingDetector, filter ElliottSwingFilter, compressor *ElliottSwingCompressor, scenarioBudget int) ElliottAnalysisResult {
	if series == nil {
		panic("Elliott 单级别分析需要行情")
	}
	degree.validate()
	if detector == nil {
		panic("Elliott 单级别分析需要检测器")
	}
	endIndex := series.Len() - 1
	detection := detector.Detect(series, endIndex, degree)
	rawSwings := cloneElliottSwings(detection.Swings)
	processed := rawSwings
	if filter != nil {
		processed = filter.Filter(processed)
		if processed == nil {
			processed = []ElliottSwing{}
		} else {
			processed = cloneElliottSwings(processed)
		}
	}
	if compressor != nil {
		processed = compressor.Compress(processed)
		if processed == nil {
			processed = []ElliottSwing{}
		}
	}
	scenarioInput := cloneElliottSwings(processed)
	if r.includeProvisionalTerminalSwing {
		scenarioInput = appendTerminalExtensionIfNeeded(processed, series, endIndex, degree)
	}
	waveCount := ElliottWaveCount{Confirmed: len(processed), Provisional: len(scenarioInput) - len(processed)}
	if _, err := NewElliottWaveCount(waveCount.Confirmed, waveCount.Provisional); err != nil {
		panic(err)
	}
	scenarioSwings := runnerRecentSwings(scenarioInput, r.scenarioSwingWindow)
	prototype := elliottSeriesPrototype(series)
	channel := runnerComputeChannel(prototype, scenarioSwings, endIndex)
	model := r.confidenceModelFactory(prototype)
	if model == nil {
		panic("置信度模型工厂返回了空模型")
	}
	generator := NewElliottScenarioGeneratorWithModel(prototype, r.minConfidence, scenarioBudget, model, r.patternSet)
	scenarios := generator.GenerateAt(scenarioSwings, degree, &channel, endIndex)
	trendBias := scenarios.TrendBias()
	breakdowns := map[string]ElliottConfidenceBreakdown{}
	for _, scenario := range scenarios.All() {
		breakdowns[scenario.ID] = model.Score(scenario.Swings, scenario.CurrentPhase, &channel, scenario.Type)
	}
	diagnostics := generator.LastDiagnostics()
	result, err := NewElliottAnalysisResult(ElliottAnalysisResultConfig{
		Degree: degree, Index: endIndex, RawSwings: rawSwings, ProcessedSwings: scenarioSwings,
		Scenarios: &scenarios, ConfidenceBreakdowns: breakdowns, Channel: &channel, TrendBias: &trendBias,
		WaveCount: &waveCount, Diagnostics: &diagnostics,
	})
	if err != nil {
		panic(err)
	}
	return result
}

func appendTerminalExtensionIfNeeded(swings []ElliottSwing, series *Series, endIndex int, degree ElliottDegree) []ElliottSwing {
	if len(swings) == 0 {
		return []ElliottSwing{}
	}
	last := swings[len(swings)-1]
	if last.ToIndex >= endIndex {
		return cloneElliottSwings(swings)
	}
	terminal := findTerminalProjection(series, last, endIndex)
	if terminal.Index <= last.ToIndex {
		return cloneElliottSwings(swings)
	}
	nextRising := !last.IsRising()
	if nextRising && (terminal.Price.Equal(last.ToPrice) || terminal.Price.Less(last.ToPrice)) ||
		!nextRising && (terminal.Price.Equal(last.ToPrice) || last.ToPrice.Less(terminal.Price)) {
		return cloneElliottSwings(swings)
	}
	extended := append(cloneElliottSwings(swings), ElliottSwing{last.ToIndex, terminal.Index, last.ToPrice, terminal.Price, degree})
	return extended
}

type provisionalTerminal struct {
	Index int
	Price num.Num
}

func findTerminalProjection(series *Series, last ElliottSwing, endIndex int) provisionalTerminal {
	scanStart := min(endIndex, last.ToIndex+1)
	bestIndex, bestPrice := last.ToIndex, last.ToPrice
	for index := scanStart; index <= endIndex; index++ {
		bar := series.Bar(index)
		nextRising := !last.IsRising()
		candidate := bar.Low
		if nextRising {
			candidate = bar.High
		}
		if nextRising && bestPrice.Less(candidate) || !nextRising && candidate.Less(bestPrice) {
			bestIndex, bestPrice = index, candidate
		}
	}
	return provisionalTerminal{bestIndex, bestPrice}
}

func runnerRecentSwings(swings []ElliottSwing, window int) []ElliottSwing {
	if len(swings) == 0 {
		return []ElliottSwing{}
	}
	if window <= 0 || len(swings) <= window {
		return cloneElliottSwings(swings)
	}
	return cloneElliottSwings(swings[len(swings)-window:])
}

func runnerComputeChannel(prototype num.Num, swings []ElliottSwing, index int) ElliottChannel {
	invalid := ElliottChannel{Upper: num.NaN(), Lower: num.NaN(), Median: num.NaN()}
	if len(swings) < 4 {
		return invalid
	}
	rising := latestElliottSwingsByDirection(swings, true)
	falling := latestElliottSwingsByDirection(swings, false)
	if len(rising) < 2 || len(falling) < 2 {
		return invalid
	}
	upper := projectElliottPivotLine(rising[len(rising)-2], rising[len(rising)-1], index, prototype)
	lower := projectElliottPivotLine(falling[len(falling)-2], falling[len(falling)-1], index, prototype)
	if upper.IsNaN() || lower.IsNaN() {
		return invalid
	}
	return ElliottChannel{Upper: upper, Lower: lower, Median: upper.Add(lower).Div(prototypeNumber(prototype, 2))}
}

func clampRunner01(value float64) float64 {
	if math.IsNaN(value) || value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

func safeRunnerScore(score num.Num) float64 {
	if score.IsNaN() {
		return 0
	}
	value := score.Float64()
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	return clampRunner01(value)
}

func runnerBlend(primary, secondary, secondaryWeight float64) float64 {
	primaryWeighted := float64(primary * (1 - secondaryWeight))
	secondaryWeighted := float64(secondary * secondaryWeight)
	return clampRunner01(float64(primaryWeighted + secondaryWeighted))
}

func runnerAlignmentScore(actualIndex, expectedIndex int, totalSpan float64) float64 {
	return clampRunner01(1 - math.Abs(float64(actualIndex-expectedIndex))/math.Max(1, totalSpan))
}

func runnerTerminalCompletionScore(scenario ElliottScenario, scenarioEndIndex, targetEndIndex int) float64 {
	endAlignment := runnerAlignmentScore(scenarioEndIndex, targetEndIndex, math.Max(1, math.Abs(float64(targetEndIndex))))
	if scenario.ExpectsCompletion() {
		return endAlignment
	}
	weightedAlignment := float64(endAlignment * .55)
	weightedProgress := float64(runnerPhaseProgressScore(scenario.CurrentPhase) * .45)
	return clampRunner01(float64(weightedAlignment + weightedProgress))
}

func runnerSwingSpacingScore(swings []ElliottSwing) float64 {
	if len(swings) == 0 {
		return 0
	}
	if len(swings) == 1 {
		return 1
	}
	indices := make([]int, 0, len(swings)+1)
	indices = append(indices, swings[0].FromIndex)
	for _, swing := range swings {
		indices = append(indices, swing.ToIndex)
	}
	return runnerSpacingBalanceScore(indices)
}

func runnerSpacingBalanceScore(indices []int) float64 {
	if len(indices) < 2 {
		return 0
	}
	minDuration, maxDuration, totalDuration := math.Inf(1), math.Inf(-1), 0.0
	for i := 1; i < len(indices); i++ {
		duration := math.Max(1, float64(indices[i]-indices[i-1]))
		minDuration = math.Min(minDuration, duration)
		maxDuration = math.Max(maxDuration, duration)
		totalDuration += duration
	}
	averageDuration := totalDuration / float64(len(indices)-1)
	minBalance := clampRunner01(minDuration / math.Max(1, averageDuration))
	maxBalance := clampRunner01(averageDuration / math.Max(1, maxDuration))
	return clampRunner01(float64(minBalance+maxBalance) / 2)
}

func runnerScenarioPatternAlignmentScore(scenario ElliottScenario) float64 {
	if scenario.Type == ScenarioUnknown {
		return 0.35
	}
	if scenario.CurrentPhase.IsImpulse() && scenario.Type.IsImpulse() {
		return 1
	}
	if scenario.CurrentPhase.IsCorrective() && scenario.Type.IsCorrective() {
		return 1
	}
	if scenario.CurrentPhase == ElliottNone {
		return 0.5
	}
	return 0.55
}

func runnerPhaseProgressScore(phase ElliottPhase) float64 {
	if phase == ElliottNone || phase > ElliottCorrectiveC {
		return 0
	}
	if phase.IsImpulse() {
		progress := float64(phase.ImpulseIndex()) * .16
		return clampRunner01(float64(.20 + progress))
	}
	if phase.IsCorrective() {
		progress := float64(phase.CorrectiveIndex()) * .25
		return clampRunner01(float64(.30 + progress))
	}
	return 0
}

func (r *ElliottWaveAnalysisRunner) rankedConfidenceScore(scenario ElliottScenario, processedSwings []ElliottSwing, rawConfidence float64) float64 {
	structuralPriority := r.scenarioStructuralPriority(scenario, processedSwings)
	return runnerBlend(rawConfidence, structuralPriority, runnerStructuralSelectionWeight)
}

func (r *ElliottWaveAnalysisRunner) scenarioStructuralPriority(scenario ElliottScenario, processedSwings []ElliottSwing) float64 {
	if len(scenario.Swings) == 0 {
		return 0
	}
	if len(processedSwings) == 0 {
		return runnerPhaseProgressScore(scenario.CurrentPhase)
	}
	firstProcessed, lastProcessed := processedSwings[0], processedSwings[len(processedSwings)-1]
	firstScenario, lastScenario := scenario.Swings[0], scenario.Swings[len(scenario.Swings)-1]
	totalSpan := math.Max(1, float64(lastProcessed.ToIndex-firstProcessed.FromIndex))
	scenarioSpan := math.Max(1, float64(lastScenario.ToIndex-firstScenario.FromIndex))
	coverageScore := clampRunner01(scenarioSpan / totalSpan)
	startAlignment := runnerAlignmentScore(firstScenario.FromIndex, firstProcessed.FromIndex, totalSpan)
	endAlignment := runnerAlignmentScore(lastScenario.ToIndex, lastProcessed.ToIndex, totalSpan)
	anchorSum := float64(float64(coverageScore+startAlignment) + endAlignment)
	anchorSpanScore := clampRunner01(anchorSum / 3)
	completionScore := runnerPhaseProgressScore(scenario.CurrentPhase)
	terminalCompletion := runnerTerminalCompletionScore(scenario, lastScenario.ToIndex, lastProcessed.ToIndex)
	waveRichness := clampRunner01(float64(scenario.WaveCount()) / 5)
	if scenario.CurrentPhase.IsCorrective() {
		waveRichness = clampRunner01(float64(scenario.WaveCount()) / 3)
	}
	confidenceCompleteness := safeRunnerScore(scenario.Confidence.CompletenessScore)
	patternAlignment := runnerScenarioPatternAlignmentScore(scenario)
	spacing := runnerSwingSpacingScore(scenario.Swings)
	total := anchorSpanScore
	total += completionScore
	total += terminalCompletion
	total += waveRichness
	total += confidenceCompleteness
	total += patternAlignment
	total += spacing
	return clampRunner01(total / 7)
}

func (r *ElliottWaveAnalysisRunner) scoreBaseScenarios(baseResult ElliottAnalysisResult, analyses []ElliottDegreeAnalysis) []ElliottBaseScenarioAssessment {
	baseScenarios := baseResult.Scenarios.All()
	if len(baseScenarios) == 0 {
		return []ElliottBaseScenarioAssessment{}
	}
	assessments := make([]ElliottBaseScenarioAssessment, 0, len(baseScenarios))
	for _, baseScenario := range baseScenarios {
		confidence := safeRunnerScore(baseScenario.ConfidenceScore())
		rankedConfidence := r.rankedConfidenceScore(baseScenario, baseResult.ProcessedSwings, confidence)
		matches := make([]ElliottSupportingScenarioMatch, 0)
		crossDegree := r.crossDegreeScore(baseScenario, analyses, &matches)
		basePart := float64(r.baseConfidenceWeight * rankedConfidence)
		crossPart := float64((1 - r.baseConfidenceWeight) * crossDegree)
		composite := basePart + crossPart
		assessment, err := NewElliottBaseScenarioAssessmentWithDiagnostics(baseScenario, confidence, crossDegree, composite, matches, baseResult.Diagnostics)
		if err != nil {
			panic(err)
		}
		assessments = append(assessments, assessment)
	}
	slices.SortStableFunc(assessments, func(a, b ElliottBaseScenarioAssessment) int {
		if order := compareDoubleDescending(a.CompositeScore, b.CompositeScore); order != 0 {
			return order
		}
		return compareDoubleDescending(a.ConfidenceScore, b.ConfidenceScore)
	})
	return assessments
}

type runnerDegreeRelation uint8

const (
	runnerDegreeHigher runnerDegreeRelation = iota
	runnerDegreeLower
)

type runnerMatch struct {
	supportingScenarioID                 string
	supportingConfidence                 float64
	compatibility, weightedCompatibility float64
}

func (r *ElliottWaveAnalysisRunner) crossDegreeScore(baseScenario ElliottScenario, analyses []ElliottDegreeAnalysis, matchesOut *[]ElliottSupportingScenarioMatch) float64 {
	totalWeightedScore, totalWeight := 0.0, 0.0
	for _, analysis := range analyses {
		if analysis.Degree == r.baseDegree {
			continue
		}
		candidates := analysis.Analysis.Scenarios.All()
		if len(candidates) == 0 {
			continue
		}
		best, ok := r.bestCandidateMatch(baseScenario, candidates, r.baseDegree, analysis.Degree)
		if !ok {
			continue
		}
		match, err := NewElliottSupportingScenarioMatch(analysis.Degree, best.supportingScenarioID, best.supportingConfidence, best.compatibility, best.weightedCompatibility, analysis.HistoryFitScore)
		if err != nil {
			panic(err)
		}
		*matchesOut = append(*matchesOut, match)
		layerWeight := analysis.HistoryFitScore
		totalWeightedScore += float64(layerWeight * best.compatibility)
		totalWeight += layerWeight
	}
	if totalWeight <= 0 {
		return runnerDefaultNeutralCrossDegreeScore
	}
	return clampRunner01(totalWeightedScore / totalWeight)
}

func (r *ElliottWaveAnalysisRunner) bestCandidateMatch(baseScenario ElliottScenario, candidates []ElliottScenario, baseDegree, supportingDegree ElliottDegree) (runnerMatch, bool) {
	hasBest := false
	var best runnerMatch
	for _, supporting := range candidates {
		compatibility := r.compatibilityScore(baseScenario, supporting, baseDegree, supportingDegree)
		supportingConfidence := safeRunnerScore(supporting.ConfidenceScore())
		weighted := compatibility * supportingConfidence
		if !hasBest || weighted > best.weightedCompatibility {
			best = runnerMatch{supporting.ID, supportingConfidence, compatibility, weighted}
			hasBest = true
		}
	}
	return best, hasBest
}

func (r *ElliottWaveAnalysisRunner) compatibilityScore(baseScenario, supportingScenario ElliottScenario, base, supporting ElliottDegree) float64 {
	if base > ElliottSubMinuette || supporting > ElliottSubMinuette || base == supporting {
		return 0
	}
	relation := runnerDegreeLower
	if supporting.IsHigherOrEqual(base) {
		relation = runnerDegreeHigher
	}
	direction := runnerDirectionCompatibility(baseScenario, supportingScenario)
	structure := runnerStructureCompatibility(baseScenario, supportingScenario)
	invalidation := runnerInvalidationCompatibility(baseScenario, supportingScenario, relation)
	directionWeighted := float64(runnerDirectionCompatibilityWeight * direction)
	structureWeighted := float64(runnerStructureCompatibilityWeight * structure)
	invalidationWeighted := float64(runnerInvalidationCompatibilityWeight * invalidation)
	return clampRunner01(float64(float64(directionWeighted+structureWeighted) + invalidationWeighted))
}

func runnerDirectionCompatibility(baseScenario, supportingScenario ElliottScenario) float64 {
	if !baseScenario.HasKnownDirection() || !supportingScenario.HasKnownDirection() {
		return 0.5
	}
	if baseScenario.IsBullish() == supportingScenario.IsBullish() {
		return 1
	}
	if baseScenario.Type.IsCorrective() || supportingScenario.Type.IsCorrective() {
		return 0.6
	}
	return 0
}

func runnerStructureCompatibility(baseScenario, supportingScenario ElliottScenario) float64 {
	baseType, supportingType := baseScenario.Type, supportingScenario.Type
	if baseType == ScenarioUnknown || supportingType == ScenarioUnknown {
		return 0.5
	}
	if baseType.IsImpulse() && supportingType.IsImpulse() {
		return 1
	}
	if baseType.IsCorrective() && supportingType.IsCorrective() {
		return 0.9
	}
	if baseType.IsImpulse() && supportingType.IsCorrective() || baseType.IsCorrective() && supportingType.IsImpulse() {
		return 0.7
	}
	return 0.5
}

func runnerInvalidationCompatibility(baseScenario, supportingScenario ElliottScenario, relation runnerDegreeRelation) float64 {
	if !baseScenario.HasKnownDirection() || !supportingScenario.HasKnownDirection() || baseScenario.IsBullish() != supportingScenario.IsBullish() {
		return 0.5
	}
	baseInvalidation, supportingInvalidation := baseScenario.InvalidationPrice, supportingScenario.InvalidationPrice
	if baseInvalidation.IsNaN() || supportingInvalidation.IsNaN() {
		return 0.5
	}
	bullish := baseScenario.IsBullish()
	supportingLooser := false
	if bullish {
		supportingLooser = !baseInvalidation.Less(supportingInvalidation)
	} else {
		supportingLooser = !supportingInvalidation.Less(baseInvalidation)
	}
	ok := false
	if relation == runnerDegreeHigher {
		ok = supportingLooser
	} else if bullish {
		ok = !supportingInvalidation.Less(baseInvalidation)
	} else {
		ok = !baseInvalidation.Less(supportingInvalidation)
	}
	if ok {
		return 1
	}
	return 0
}

func (r *ElliottWaveAnalysisRunner) clipAnalysisResult(result ElliottAnalysisResult, ranked []ElliottBaseScenarioAssessment) ElliottAnalysisResult {
	if result.Scenarios.Size() <= r.maxScenarios {
		return result
	}
	limit := min(r.maxScenarios, len(ranked))
	clippedSwings := make([]ElliottScenario, limit)
	for i := range limit {
		clippedSwings[i] = ranked[i].Scenario
	}
	slices.SortStableFunc(clippedSwings, elliottScenarioConfidenceCompare)
	clippedBreakdowns := make(map[string]ElliottConfidenceBreakdown)
	for _, scenario := range clippedSwings {
		if breakdown, ok := result.ConfidenceBreakdowns[scenario.ID]; ok {
			clippedBreakdowns[scenario.ID] = breakdown
		}
	}
	set := NewElliottScenarioSet(clippedSwings, result.Index)
	trend := set.TrendBias()
	clipped, err := NewElliottAnalysisResult(ElliottAnalysisResultConfig{
		Degree: result.Degree, Index: result.Index, RawSwings: result.RawSwings, ProcessedSwings: result.ProcessedSwings,
		Scenarios: &set, ConfidenceBreakdowns: clippedBreakdowns, Channel: &result.Channel, TrendBias: &trend,
		WaveCount: &result.WaveCount, Diagnostics: &result.Diagnostics,
	})
	if err != nil {
		panic(err)
	}
	return clipped
}

// AnalyzeWindow 在闭区间窗口上运行分析并把索引重新定位到根行情。
func (r *ElliottWaveAnalysisRunner) AnalyzeWindow(series *Series, startIndex, endIndex int) (ElliottWaveAnalysisResult, error) {
	if series == nil || series.Len() == 0 {
		return ElliottWaveAnalysisResult{}, errors.New("行情不能为空")
	}
	if startIndex < 0 || endIndex >= series.Len() || endIndex < startIndex {
		return ElliottWaveAnalysisResult{}, errors.New("分析窗口范围无效")
	}
	if startIndex == 0 && endIndex == series.Len()-1 {
		return r.Analyze(series)
	}
	window := newSubSeries(series, startIndex, endIndex+1)
	windowed, err := r.Analyze(window)
	if err != nil {
		return ElliottWaveAnalysisResult{}, err
	}
	rebased := r.rebaseAnalysisResult(windowed, startIndex)
	return r.anchorWindowResult(series, rebased, startIndex, endIndex), nil
}

// ElliottAnchoredWindowSelection 保存窗口选择结果及是否通过验收。
type ElliottAnchoredWindowSelection struct {
	Assessment ElliottWindowScenarioAssessment
	Accepted   bool
}

func (r *ElliottWaveAnalysisRunner) SelectAcceptedOrFallbackBaseScenarioForWindow(series *Series, startIndex, endIndex int, scenarioType *ScenarioType, terminalPhase ElliottPhase, waveCount int, bullishDirection *bool, maxAnchorDriftBars int, minimumFitScore, minimumRuleScore, minimumStartAlignment, minimumEndAlignment float64) (ElliottAnchoredWindowSelection, bool, error) {
	analysis, err := r.AnalyzeWindow(series, startIndex, endIndex)
	if err != nil {
		return ElliottAnchoredWindowSelection{}, false, err
	}
	assessment, ok, err := analysis.RecommendedAcceptedOrFallbackBaseScenarioForWindow(series, startIndex, endIndex, scenarioType, terminalPhase, waveCount, bullishDirection, maxAnchorDriftBars, minimumFitScore, minimumRuleScore, minimumStartAlignment, minimumEndAlignment)
	if err != nil || !ok {
		return ElliottAnchoredWindowSelection{}, false, err
	}
	accepted := assessment.PassesAnchoredWindowAcceptance(startIndex, endIndex, minimumFitScore, minimumRuleScore, minimumStartAlignment, minimumEndAlignment, maxAnchorDriftBars)
	return ElliottAnchoredWindowSelection{Assessment: assessment, Accepted: accepted}, true, nil
}

func (r *ElliottWaveAnalysisRunner) SelectAcceptedOrFallbackTerminalLegForWindow(series *Series, startIndex, endIndex int, bullish bool, maxAnchorDriftBars int, minimumFitScore, minimumRuleScore, minimumStartAlignment, minimumEndAlignment float64) (ElliottAnchoredWindowSelection, bool, error) {
	var expectedType *ScenarioType
	expectedPhase := ElliottCorrectiveC
	expectedWaveCount := 3
	expectedDirection := false
	if bullish {
		impulse := ScenarioImpulse
		expectedType = &impulse
		expectedPhase = ElliottWave5
		expectedWaveCount = 5
		expectedDirection = true
	}
	return r.SelectAcceptedOrFallbackBaseScenarioForWindow(series, startIndex, endIndex, expectedType, expectedPhase, expectedWaveCount, &expectedDirection, maxAnchorDriftBars, minimumFitScore, minimumRuleScore, minimumStartAlignment, minimumEndAlignment)
}

func (r *ElliottWaveAnalysisRunner) rebaseAnalysisResult(result ElliottWaveAnalysisResult, offset int) ElliottWaveAnalysisResult {
	analyses := make([]ElliottDegreeAnalysis, len(result.Analyses))
	for i, analysis := range result.Analyses {
		analyses[i] = ElliottDegreeAnalysis{
			Degree: analysis.Degree, Index: analysis.Index + offset, BarCount: analysis.BarCount,
			BarDuration: analysis.BarDuration, HistoryFitScore: analysis.HistoryFitScore,
			Analysis: r.rebaseAnalysisSnapshot(analysis.Analysis, offset),
		}
	}
	ranked := make([]ElliottBaseScenarioAssessment, len(result.RankedBaseScenarios))
	for i, assessment := range result.RankedBaseScenarios {
		ranked[i] = ElliottBaseScenarioAssessment{
			Scenario: r.rebaseScenario(assessment.Scenario, offset), ConfidenceScore: assessment.ConfidenceScore,
			CrossDegreeScore: assessment.CrossDegreeScore, CompositeScore: assessment.CompositeScore,
			SupportingMatches: slices.Clone(assessment.SupportingMatches), Diagnostics: assessment.Diagnostics,
		}
	}
	return ElliottWaveAnalysisResult{BaseDegree: result.BaseDegree, Analyses: analyses, RankedBaseScenarios: ranked, Notes: slices.Clone(result.Notes)}
}

func rebaseRunnerSwings(swings []ElliottSwing, offset int) []ElliottSwing {
	if len(swings) == 0 {
		return []ElliottSwing{}
	}
	result := make([]ElliottSwing, len(swings))
	for i, swing := range swings {
		result[i] = ElliottSwing{swing.FromIndex + offset, swing.ToIndex + offset, swing.FromPrice, swing.ToPrice, swing.Degree}
	}
	return result
}

func (r *ElliottWaveAnalysisRunner) rebaseScenario(scenario ElliottScenario, offset int) ElliottScenario {
	rebasedSwings := rebaseRunnerSwings(scenario.Swings, offset)
	var direction *bool
	if scenario.HasKnownDirection() {
		value := scenario.IsBullish()
		direction = &value
	}
	updated, err := NewElliottScenario(ElliottScenarioConfig{
		ID: scenario.ID, CurrentPhase: scenario.CurrentPhase, Swings: rebasedSwings, Confidence: scenario.Confidence,
		Degree: scenario.Degree, InvalidationPrice: scenario.InvalidationPrice, PrimaryTarget: scenario.PrimaryTarget,
		FibonacciTargets: scenario.FibonacciTargets, Type: scenario.Type, StartIndex: scenario.StartIndex + offset,
		BullishDirection: direction,
	})
	if err != nil {
		panic(err)
	}
	return updated
}

func (r *ElliottWaveAnalysisRunner) rebaseAnalysisSnapshot(analysis ElliottAnalysisResult, offset int) ElliottAnalysisResult {
	rebasedRaw := rebaseRunnerSwings(analysis.RawSwings, offset)
	rebasedProcessed := rebaseRunnerSwings(analysis.ProcessedSwings, offset)
	rebasedScenarios := make([]ElliottScenario, 0, analysis.Scenarios.Size())
	for _, scenario := range analysis.Scenarios.All() {
		rebasedScenarios = append(rebasedScenarios, r.rebaseScenario(scenario, offset))
	}
	set := NewElliottScenarioSet(rebasedScenarios, analysis.Index+offset)
	trend := set.TrendBias()
	result, err := NewElliottAnalysisResult(ElliottAnalysisResultConfig{
		Degree: analysis.Degree, Index: analysis.Index + offset, RawSwings: rebasedRaw, ProcessedSwings: rebasedProcessed,
		Scenarios: &set, ConfidenceBreakdowns: analysis.ConfidenceBreakdowns, Channel: &analysis.Channel,
		TrendBias: &trend, WaveCount: &analysis.WaveCount, Diagnostics: &analysis.Diagnostics,
	})
	if err != nil {
		panic(err)
	}
	return result
}

func (r *ElliottWaveAnalysisRunner) anchorWindowResult(rootSeries *Series, result ElliottWaveAnalysisResult, startIndex, endIndex int) ElliottWaveAnalysisResult {
	baseSnapshot, ok := result.AnalysisFor(r.baseDegree)
	if !ok {
		return result
	}
	anchoredBase := r.anchorWindowAnalysisSnapshot(rootSeries, baseSnapshot.Analysis, startIndex, endIndex)
	analyses := slices.Clone(result.Analyses)
	for i := range analyses {
		if analyses[i].Degree == r.baseDegree {
			analyses[i].Analysis = anchoredBase
		}
	}
	ranked := make([]ElliottBaseScenarioAssessment, len(result.RankedBaseScenarios))
	for i, assessment := range result.RankedBaseScenarios {
		ranked[i] = assessment
		ranked[i].Scenario = r.anchorWindowScenario(rootSeries, assessment.Scenario, startIndex, endIndex)
	}
	return ElliottWaveAnalysisResult{BaseDegree: result.BaseDegree, Analyses: analyses, RankedBaseScenarios: ranked, Notes: slices.Clone(result.Notes)}
}

func anchorWindowSnapBars(startIndex, endIndex int) int {
	span := max(1, endIndex-startIndex)
	return max(runnerWindowSnapMinBars, min(runnerWindowSnapMaxBars, int(math.Floor(float64(span)*runnerWindowSnapFraction+0.5))))
}

func boundaryRunnerPrice(series *Series, index int, highPivot bool) num.Num {
	bar := series.Bar(index)
	if highPivot {
		return bar.High
	}
	return bar.Low
}

func (r *ElliottWaveAnalysisRunner) anchorWindowScenario(rootSeries *Series, scenario ElliottScenario, startIndex, endIndex int) ElliottScenario {
	if len(scenario.Swings) == 0 {
		return scenario
	}
	first, last := scenario.Swings[0], scenario.Swings[len(scenario.Swings)-1]
	snapBars := anchorWindowSnapBars(startIndex, endIndex)
	snapStart := absInt(first.FromIndex-startIndex) <= snapBars
	snapEnd := absInt(last.ToIndex-endIndex) <= snapBars
	if !snapStart && !snapEnd {
		return scenario
	}
	anchored := make([]ElliottSwing, len(scenario.Swings))
	for i, swing := range scenario.Swings {
		firstSwing, lastSwing := i == 0, i == len(scenario.Swings)-1
		fromIndex, toIndex := swing.FromIndex, swing.ToIndex
		fromPrice, toPrice := swing.FromPrice, swing.ToPrice
		if firstSwing && snapStart {
			fromIndex = startIndex
			fromPrice = boundaryRunnerPrice(rootSeries, startIndex, !swing.IsRising())
		}
		if lastSwing && snapEnd {
			toIndex = endIndex
			toPrice = boundaryRunnerPrice(rootSeries, endIndex, swing.IsRising())
		}
		updated, err := NewElliottSwing(fromIndex, toIndex, fromPrice, toPrice, swing.Degree)
		if err != nil {
			panic(err)
		}
		anchored[i] = updated
	}
	var direction *bool
	if scenario.HasKnownDirection() {
		value := scenario.IsBullish()
		direction = &value
	}
	updated, err := NewElliottScenario(ElliottScenarioConfig{
		ID: scenario.ID, CurrentPhase: scenario.CurrentPhase, Swings: anchored, Confidence: scenario.Confidence,
		Degree: scenario.Degree, InvalidationPrice: scenario.InvalidationPrice, PrimaryTarget: scenario.PrimaryTarget,
		FibonacciTargets: scenario.FibonacciTargets, Type: scenario.Type, StartIndex: anchored[0].FromIndex,
		BullishDirection: direction,
	})
	if err != nil {
		panic(err)
	}
	return updated
}

func (r *ElliottWaveAnalysisRunner) anchorWindowAnalysisSnapshot(rootSeries *Series, analysis ElliottAnalysisResult, startIndex, endIndex int) ElliottAnalysisResult {
	anchoredProcessed := cloneElliottSwings(analysis.ProcessedSwings)
	if analysis.WaveCount.HasProvisional() && len(anchoredProcessed) > 0 {
		terminal := anchoredProcessed[len(anchoredProcessed)-1]
		snapBars := anchorWindowSnapBars(startIndex, endIndex)
		snapStart := len(anchoredProcessed) == 1 && absInt(terminal.FromIndex-startIndex) <= snapBars
		snapEnd := absInt(terminal.ToIndex-endIndex) <= snapBars
		if snapStart || snapEnd {
			fromIndex, toIndex := terminal.FromIndex, terminal.ToIndex
			fromPrice, toPrice := terminal.FromPrice, terminal.ToPrice
			if snapStart {
				fromIndex = startIndex
				fromPrice = boundaryRunnerPrice(rootSeries, startIndex, !terminal.IsRising())
			}
			if snapEnd {
				toIndex = endIndex
				toPrice = boundaryRunnerPrice(rootSeries, endIndex, terminal.IsRising())
			}
			updated, err := NewElliottSwing(fromIndex, toIndex, fromPrice, toPrice, terminal.Degree)
			if err != nil {
				panic(err)
			}
			anchoredProcessed[len(anchoredProcessed)-1] = updated
		}
	}
	anchoredScenarios := make([]ElliottScenario, 0, analysis.Scenarios.Size())
	for _, scenario := range analysis.Scenarios.All() {
		anchoredScenarios = append(anchoredScenarios, r.anchorWindowScenario(rootSeries, scenario, startIndex, endIndex))
	}
	set := NewElliottScenarioSet(anchoredScenarios, analysis.Index)
	trend := set.TrendBias()
	result, err := NewElliottAnalysisResult(ElliottAnalysisResultConfig{
		Degree: analysis.Degree, Index: analysis.Index, RawSwings: analysis.RawSwings, ProcessedSwings: anchoredProcessed,
		Scenarios: &set, ConfidenceBreakdowns: analysis.ConfidenceBreakdowns, Channel: &analysis.Channel,
		TrendBias: &trend, WaveCount: &analysis.WaveCount, Diagnostics: &analysis.Diagnostics,
	})
	if err != nil {
		panic(err)
	}
	return result
}
