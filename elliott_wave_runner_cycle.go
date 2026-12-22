package ta

import (
	"cmp"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/biuware/ta4go/num"
)

const (
	runnerCurrentCycleMinWindowBars        = 12
	runnerCurrentCycleMinWindowFraction    = 0.05
	runnerCurrentCycleStartCandidateLimit  = 16
	runnerCurrentCycleMaxAnchorDriftBars   = 3
	runnerCurrentCycleMinPivotDominance    = 0.55
	runnerCurrentCycleMinTerminalDominance = 0.75
	runnerCurrentCycleFitWeight            = 0.75
	runnerCurrentCycleDominanceWeight      = 0.15
	runnerCurrentCycleTerminalWeight       = 0.10
	runnerMacroPivotGraphMaxPivots         = 24
	runnerMacroPivotGraphMinDominance      = 0.55
	runnerCanonicalSearchBeamWidth         = 12
	runnerCanonicalSearchMaxCandidates     = 128
	runnerCanonicalSearchContiguityBonus   = 0.15
	runnerCanonicalSearchAlternationBonus  = 0.10
	runnerCanonicalSearchGapPenalty        = 0.05
	runnerHistoricalCycleMinGapRatio       = 0.20
	runnerHistoricalCycleFallbackFit       = 0.80
	runnerHistoricalBoundaryBottomFit      = 0.78
	runnerHistoricalContinuationBottomFit  = 0.75
	runnerHistoricalCycleSpanBonus         = 0.0001
	runnerHistoricalCycleFamilyTolerance   = 0.10
)

func runnerWeightedTotal(weights, values []float64) float64 {
	total := 0.0
	for i := range weights {
		term := float64(weights[i] * values[i])
		total = float64(total + term)
	}
	return total
}

// AnalyzeCurrentCycle 从序列本身发现并排序当前看涨周期的候选锚点。
func (r *ElliottWaveAnalysisRunner) AnalyzeCurrentCycle(series *Series) (ElliottCurrentCycleAssessment, error) {
	if series == nil || series.Len() == 0 {
		return ElliottCurrentCycleAssessment{}, errors.New("行情不能为空")
	}
	beginIndex, endIndex := 0, series.Len()-1
	totalRange := runnerWindowRange(series, beginIndex, endIndex)
	fullAnalysis, err := r.Analyze(series)
	if err != nil {
		return ElliottCurrentCycleAssessment{}, err
	}
	baseSnapshot, ok := fullAnalysis.AnalysisFor(r.baseDegree)
	if !ok {
		return ElliottCurrentCycleAssessment{}, errors.New("缺少基础级别分析")
	}
	baseAnalysis := baseSnapshot.Analysis
	startCandidates := r.discoverCurrentCycleStartCandidates(series, fullAnalysis)
	candidates := make([]ElliottCurrentCycleCandidate, 0)
	minimumWindowBars := max(runnerCurrentCycleMinWindowBars, int(math.Ceil(float64(series.Len())*runnerCurrentCycleMinWindowFraction)))
	for _, startCandidate := range startCandidates {
		startIndex := startCandidate.BarIndex
		if endIndex-startIndex < minimumWindowBars {
			continue
		}
		spanScore := clampRunner01(float64(endIndex-startIndex) / float64(max(1, series.Len()-1)))
		advanceScore := clampRunner01((runnerHighPrice(series, endIndex) - startCandidate.Price.Float64()) / math.Max(1e-9, totalRange))
		startIntegrity := r.currentCycleStartIntegrityScore(series, startIndex, totalRange)
		if startIntegrity < 0.20 {
			continue
		}
		windowAnalysis, err := r.AnalyzeWindow(series, startIndex, endIndex)
		if err != nil {
			return ElliottCurrentCycleAssessment{}, err
		}
		for phase := 1; phase <= 5; phase++ {
			phaseFit, ok, err := r.fitPartialLegForWindow(series, windowAnalysis, startIndex, endIndex, true, phase)
			if err != nil {
				return ElliottCurrentCycleAssessment{}, err
			}
			if !ok || phaseFit.FitScore < 0.25 {
				continue
			}
			phaseProgress := float64(phase) / 5
			totalScore := clampRunner01(runnerWeightedTotal(
				[]float64{0.54, 0.14, 0.10, 0.10, 0.04, 0.08},
				[]float64{phaseFit.FitScore, startCandidate.NormalizedScore, spanScore, advanceScore, phaseProgress, startIntegrity},
			))
			rationale := "Series-native current-cycle anchor at " + series.Bar(startIndex).End.UTC().Format(time.RFC3339Nano) + " using " + phaseFit.CountLabel
			candidate, err := NewElliottCurrentCycleCandidate(startIndex, startCandidate.Price, phaseFit, startCandidate.NormalizedScore, totalScore, rationale)
			if err != nil {
				panic(err)
			}
			candidates = append(candidates, candidate)
		}
	}
	if len(candidates) == 0 {
		fallbackStart := runnerLowestLowIndex(series, beginIndex, endIndex)
		fallbackAnalysis, err := r.AnalyzeWindow(series, fallbackStart, endIndex)
		if err != nil {
			return ElliottCurrentCycleAssessment{}, err
		}
		for phase := 1; phase <= 5; phase++ {
			phaseFit, ok, err := r.fitPartialLegForWindow(series, fallbackAnalysis, fallbackStart, endIndex, true, phase)
			if err != nil {
				return ElliottCurrentCycleAssessment{}, err
			}
			if ok {
				candidate, err := NewElliottCurrentCycleCandidate(fallbackStart, runnerLowPriceNum(series, fallbackStart), phaseFit, 1, phaseFit.FitScore, "Fallback current-cycle anchor")
				if err != nil {
					panic(err)
				}
				candidates = append(candidates, candidate)
			}
		}
	}
	graph := r.buildMacroPivotGraph(series, baseAnalysis)
	historicalCandidates := r.buildHistoricalCanonicalLegCandidates(series, graph)
	ranked := r.rankCurrentCycleCandidatesWithHistorical(candidates, baseAnalysis.ProcessedSwings, historicalCandidates, endIndex)
	var primary, alternate *ElliottCurrentCycleCandidate
	for i := range ranked {
		candidate := ranked[i]
		if primary == nil || candidate.CompareTo(*primary) < 0 {
			if primary != nil && primary.Fit.CurrentPhase != candidate.Fit.CurrentPhase {
				copyPrimary := *primary
				alternate = &copyPrimary
			}
			copyCandidate := candidate
			primary = &copyCandidate
			continue
		}
		if (alternate == nil || candidate.CompareTo(*alternate) < 0) && candidate.Fit.CurrentPhase != primary.Fit.CurrentPhase {
			copyCandidate := candidate
			alternate = &copyCandidate
		}
	}
	defaultStart := runnerLowestLowIndex(series, beginIndex, endIndex)
	startIndex := defaultStart
	var primaryFit, alternateFit *ElliottCurrentPhaseAssessment
	if primary != nil {
		startIndex = primary.StartIndex
		copyFit := primary.Fit
		primaryFit = &copyFit
	}
	if alternate != nil {
		copyFit := alternate.Fit
		alternateFit = &copyFit
	}
	return ElliottCurrentCycleAssessment{StartIndex: startIndex, Primary: primaryFit, Alternate: alternateFit, Candidates: ranked}, nil
}

// AnalyzeHistoricalStructure 搜索并返回最强的已完成历史宏观结构。
func (r *ElliottWaveAnalysisRunner) AnalyzeHistoricalStructure(series *Series) (ElliottHistoricalStructureAssessment, error) {
	if series == nil || series.Len() == 0 {
		return ElliottHistoricalStructureAssessment{}, errors.New("行情不能为空")
	}
	fullAnalysis, err := r.Analyze(series)
	if err != nil {
		return ElliottHistoricalStructureAssessment{}, err
	}
	base, ok := fullAnalysis.AnalysisFor(r.baseDegree)
	if !ok {
		return ElliottHistoricalStructureAssessment{}, errors.New("缺少基础级别分析")
	}
	graph := r.buildMacroPivotGraph(series, base.Analysis)
	candidates := r.buildHistoricalCanonicalLegCandidates(series, graph)
	paths := r.searchCanonicalStructurePaths(candidates)
	if selected, ok := r.selectHistoricalStructureAssessment(series, paths); ok {
		return selected, nil
	}
	return ElliottHistoricalStructureAssessment{Legs: []ElliottHistoricalLegAssessment{}, Cycles: []ElliottHistoricalCycleAssessment{}}, nil
}

func (r *ElliottWaveAnalysisRunner) fitPartialLegForWindow(series *Series, analysis ElliottWaveAnalysisResult, startIndex, endIndex int, bullish bool, phase int) (ElliottCurrentPhaseAssessment, bool, error) {
	if endIndex <= startIndex {
		return ElliottCurrentPhaseAssessment{}, false, nil
	}
	currentPhase, ok := runnerPhaseForLeg(bullish, phase)
	if !ok {
		return ElliottCurrentPhaseAssessment{}, false, nil
	}
	var scenarioType *ScenarioType
	if bullish {
		impulse := ScenarioImpulse
		scenarioType = &impulse
	}
	direction := bullish
	anchored, ok, err := analysis.RecommendedBaseScenarioForWindow(series, startIndex, endIndex, scenarioType, currentPhase, phase, &direction, runnerCurrentCycleMaxAnchorDriftBars)
	if err != nil {
		return ElliottCurrentPhaseAssessment{}, false, err
	}
	if ok {
		return r.toCurrentPhaseAssessment(series, startIndex, endIndex, currentPhase, anchored.Scenario(), anchored.WindowFitScore, bullish)
	}
	span, ok, err := analysis.RecommendedBaseScenarioForSpan(startIndex, endIndex, scenarioType, currentPhase, phase, &direction, runnerCurrentCycleMaxAnchorDriftBars)
	if err != nil || !ok {
		return ElliottCurrentPhaseAssessment{}, false, err
	}
	return r.toCurrentPhaseAssessment(series, startIndex, endIndex, currentPhase, span.Scenario, span.CompositeScore, bullish)
}

func runnerPhaseForLeg(bullish bool, phase int) (ElliottPhase, bool) {
	if bullish {
		switch phase {
		case 1:
			return ElliottWave1, true
		case 2:
			return ElliottWave2, true
		case 3:
			return ElliottWave3, true
		case 4:
			return ElliottWave4, true
		case 5:
			return ElliottWave5, true
		}
		return ElliottNone, false
	}
	switch phase {
	case 1:
		return ElliottCorrectiveA, true
	case 2:
		return ElliottCorrectiveB, true
	case 3:
		return ElliottCorrectiveC, true
	}
	return ElliottNone, false
}

func (r *ElliottWaveAnalysisRunner) toCurrentPhaseAssessment(series *Series, startIndex, endIndex int, currentPhase ElliottPhase, scenario ElliottScenario, baseFitScore float64, bullish bool) (ElliottCurrentPhaseAssessment, bool, error) {
	normalized := r.normalizeCurrentCycleScenario(series, scenario)
	if len(normalized.Swings) == 0 {
		return ElliottCurrentPhaseAssessment{}, false, nil
	}
	first, last := normalized.Swings[0], normalized.Swings[len(normalized.Swings)-1]
	if absInt(first.FromIndex-startIndex) > runnerCurrentCycleMaxAnchorDriftBars || absInt(last.ToIndex-endIndex) > runnerCurrentCycleMaxAnchorDriftBars {
		return ElliottCurrentPhaseAssessment{}, false, nil
	}
	dominance, ok := computeRunnerPivotDominanceSummary(series, normalized)
	if !ok || dominance.MinimumPivotDominance < runnerCurrentCycleMinPivotDominance || dominance.TerminalPivotDominance < runnerCurrentCycleMinTerminalDominance {
		return ElliottCurrentPhaseAssessment{}, false, nil
	}
	fitScore := clampRunner01(runnerWeightedTotal(
		[]float64{runnerCurrentCycleFitWeight, runnerCurrentCycleDominanceWeight, runnerCurrentCycleTerminalWeight},
		[]float64{baseFitScore, dominance.AveragePivotDominance, dominance.TerminalPivotDominance},
	))
	structuralInvalidation := normalized.InvalidationPrice
	phaseInvalidation := runnerCurrentPhaseInvalidation(normalized, currentPhase)
	startPrice := runnerHighPriceNum(series, startIndex)
	if bullish {
		startPrice = runnerLowPriceNum(series, startIndex)
	}
	assessment, err := NewElliottCurrentPhaseAssessment(normalized, currentPhase, fitScore, startPrice, runnerCurrentCountLabel(bullish, scenario.WaveCount()), structuralInvalidation, phaseInvalidation)
	if err != nil {
		return ElliottCurrentPhaseAssessment{}, false, err
	}
	return assessment, true, nil
}

func runnerCurrentPhaseInvalidation(scenario ElliottScenario, currentPhase ElliottPhase) num.Num {
	structural := scenario.InvalidationPrice
	if !currentPhase.IsImpulse() || len(scenario.Swings) == 0 {
		return structural
	}
	switch currentPhase {
	case ElliottWave3:
		if len(scenario.Swings) >= 2 {
			return scenario.Swings[1].ToPrice
		}
	case ElliottWave4:
		if len(scenario.Swings) >= 1 {
			return scenario.Swings[0].ToPrice
		}
	case ElliottWave5:
		if len(scenario.Swings) >= 4 {
			return scenario.Swings[3].ToPrice
		}
	}
	return structural
}

func runnerSwingsEqual(first, second []ElliottSwing) bool {
	if len(first) != len(second) {
		return false
	}
	for i := range first {
		a, b := first[i], second[i]
		if a.FromIndex != b.FromIndex || a.ToIndex != b.ToIndex || a.Degree != b.Degree ||
			!(a.FromPrice.Equal(b.FromPrice) || a.FromPrice.IsNaN() && b.FromPrice.IsNaN()) ||
			!(a.ToPrice.Equal(b.ToPrice) || a.ToPrice.IsNaN() && b.ToPrice.IsNaN()) {
			return false
		}
	}
	return true
}

func (r *ElliottWaveAnalysisRunner) normalizeCurrentCycleScenario(series *Series, scenario ElliottScenario) ElliottScenario {
	if len(scenario.Swings) == 0 || !scenario.HasKnownDirection() {
		return scenario
	}
	normalizeBullishImpulse := scenario.IsBullish() && scenario.CurrentPhase.IsImpulse() && scenario.Type == ScenarioImpulse
	normalizeBearishCorrective := !scenario.IsBullish() && scenario.Type.IsCorrective() && scenario.CurrentPhase.IsCorrective()
	if !normalizeBullishImpulse && !normalizeBearishCorrective {
		return scenario
	}
	normalizedSwings := r.normalizeAlternatingWindowSwings(series, scenario.Swings)
	if runnerSwingsEqual(normalizedSwings, scenario.Swings) {
		return scenario
	}
	direction := scenario.IsBullish()
	updated, err := NewElliottScenario(ElliottScenarioConfig{
		ID: scenario.ID, CurrentPhase: scenario.CurrentPhase, Swings: normalizedSwings, Confidence: scenario.Confidence,
		Degree: scenario.Degree, InvalidationPrice: scenario.InvalidationPrice, PrimaryTarget: scenario.PrimaryTarget,
		FibonacciTargets: scenario.FibonacciTargets, Type: scenario.Type, StartIndex: normalizedSwings[0].FromIndex,
		BullishDirection: &direction,
	})
	if err != nil {
		panic(err)
	}
	return updated
}

func (r *ElliottWaveAnalysisRunner) normalizeAlternatingWindowSwings(series *Series, swings []ElliottSwing) []ElliottSwing {
	if len(swings) < 2 {
		return cloneElliottSwings(swings)
	}
	pivotCount := len(swings) + 1
	pivotIndices := make([]int, pivotCount)
	pivotPrices := make([]num.Num, pivotCount)
	highPivots := make([]bool, pivotCount)
	firstSwing := swings[0]
	pivotIndices[0], pivotPrices[0], highPivots[0] = firstSwing.FromIndex, firstSwing.FromPrice, !firstSwing.IsRising()
	for i, swing := range swings {
		pivotIndices[i+1], pivotPrices[i+1], highPivots[i+1] = swing.ToIndex, swing.ToPrice, swing.IsRising()
	}
	changed := false
	for point := 1; point < pivotCount-1; point++ {
		interiorStart, interiorEnd := pivotIndices[point-1]+1, pivotIndices[point+1]-1
		if interiorStart > interiorEnd {
			continue
		}
		snappedIndex := runnerLowestLowIndex(series, interiorStart, interiorEnd)
		if highPivots[point] {
			snappedIndex = runnerHighestHighIndex(series, interiorStart, interiorEnd)
		}
		snappedPrice := runnerLowPriceNum(series, snappedIndex)
		if highPivots[point] {
			snappedPrice = runnerHighPriceNum(series, snappedIndex)
		}
		if snappedIndex != pivotIndices[point] || !snappedPrice.Equal(pivotPrices[point]) {
			pivotIndices[point], pivotPrices[point], changed = snappedIndex, snappedPrice, true
		}
	}
	if !changed {
		return cloneElliottSwings(swings)
	}
	normalized := make([]ElliottSwing, len(swings))
	for i, swing := range swings {
		updated, err := NewElliottSwing(pivotIndices[i], pivotIndices[i+1], pivotPrices[i], pivotPrices[i+1], swing.Degree)
		if err != nil {
			panic(err)
		}
		normalized[i] = updated
	}
	return normalized
}

type runnerPivotDominanceSummary struct {
	AveragePivotDominance, MinimumPivotDominance, TerminalPivotDominance float64
}

func computeRunnerPivotDominanceSummary(series *Series, scenario ElliottScenario) (runnerPivotDominanceSummary, bool) {
	if len(scenario.Swings) == 0 {
		return runnerPivotDominanceSummary{}, false
	}
	swings := scenario.Swings
	pivotIndices := make([]int, 0, len(swings)+1)
	highPivots := make([]bool, 0, len(swings)+1)
	pivotIndices = append(pivotIndices, swings[0].FromIndex)
	highPivots = append(highPivots, !swings[0].IsRising())
	for i := 1; i < len(swings); i++ {
		previous, current := swings[i-1], swings[i]
		if previous.IsRising() == current.IsRising() || previous.ToIndex != current.FromIndex || !previous.ToPrice.Equal(current.FromPrice) {
			return runnerPivotDominanceSummary{}, false
		}
		pivotIndices = append(pivotIndices, previous.ToIndex)
		highPivots = append(highPivots, previous.IsRising())
	}
	pivotIndices = append(pivotIndices, swings[len(swings)-1].ToIndex)
	highPivots = append(highPivots, swings[len(swings)-1].IsRising())
	if len(pivotIndices) < 2 {
		return runnerPivotDominanceSummary{}, false
	}
	total, minimum := 0.0, 1.0
	for point := 1; point < len(pivotIndices); point++ {
		pivotIndex := pivotIndices[point]
		if pivotIndex < 0 || pivotIndex >= series.Len() {
			return runnerPivotDominanceSummary{}, false
		}
		spanStart := pivotIndices[point-1]
		spanEnd := pivotIndices[len(pivotIndices)-1]
		if point < len(pivotIndices)-1 {
			spanEnd = pivotIndices[point+1]
		}
		dominance := runnerPivotDominanceScore(series, pivotIndex, spanStart, spanEnd, highPivots[point])
		total += dominance
		minimum = math.Min(minimum, dominance)
	}
	last := len(pivotIndices) - 1
	terminal := runnerPivotDominanceScore(series, pivotIndices[last], pivotIndices[last-1], pivotIndices[last], highPivots[last])
	return runnerPivotDominanceSummary{
		AveragePivotDominance: total / float64(max(1, len(pivotIndices)-1)),
		MinimumPivotDominance: minimum, TerminalPivotDominance: terminal,
	}, true
}

func runnerPivotDominanceScore(series *Series, pivotIndex, spanStart, spanEnd int, highPivot bool) float64 {
	pivotPrice := runnerLowPrice(series, pivotIndex)
	spanExtreme := runnerLowestLow(series, spanStart, spanEnd)
	if highPivot {
		pivotPrice = runnerHighPrice(series, pivotIndex)
		spanExtreme = runnerHighestHigh(series, spanStart, spanEnd)
	}
	spanRange := math.Max(1e-9, runnerWindowRange(series, spanStart, spanEnd))
	return clampRunner01(1 - math.Abs(spanExtreme-pivotPrice)/spanRange)
}

func runnerBullishCountLabel(phase int) string {
	switch phase {
	case 1:
		return "Bullish 1"
	case 2:
		return "Bullish 1-2"
	case 3:
		return "Bullish 1-2-3"
	case 4:
		return "Bullish 1-2-3-4"
	case 5:
		return "Bullish 1-2-3-4-5"
	default:
		return "Bullish"
	}
}

func runnerBearishCountLabel(phase int) string {
	switch phase {
	case 1:
		return "Bearish A"
	case 2:
		return "Bearish A-B"
	case 3:
		return "Bearish A-B-C"
	default:
		return "Bearish"
	}
}

func runnerCurrentCountLabel(bullish bool, phase int) string {
	if bullish {
		return runnerBullishCountLabel(phase)
	}
	return runnerBearishCountLabel(phase)
}

func runnerLowestLowIndex(series *Series, startIndex, endIndex int) int {
	fromIndex := max(0, min(startIndex, endIndex))
	toIndex := min(series.Len()-1, max(startIndex, endIndex))
	bestIndex, bestPrice := fromIndex, math.Inf(1)
	for index := fromIndex; index <= toIndex; index++ {
		candidate := runnerLowPrice(series, index)
		if candidate < bestPrice {
			bestPrice, bestIndex = candidate, index
		}
	}
	return bestIndex
}

func runnerHighestHighIndex(series *Series, startIndex, endIndex int) int {
	fromIndex := max(0, min(startIndex, endIndex))
	toIndex := min(series.Len()-1, max(startIndex, endIndex))
	bestIndex, bestPrice := fromIndex, math.Inf(-1)
	for index := fromIndex; index <= toIndex; index++ {
		candidate := runnerHighPrice(series, index)
		if candidate > bestPrice {
			bestPrice, bestIndex = candidate, index
		}
	}
	return bestIndex
}

func runnerWindowRange(series *Series, startIndex, endIndex int) float64 {
	return math.Max(1e-9, runnerHighestHigh(series, startIndex, endIndex)-runnerLowestLow(series, startIndex, endIndex))
}

func runnerHighestHigh(series *Series, startIndex, endIndex int) float64 {
	fromIndex := max(0, min(startIndex, endIndex))
	toIndex := min(series.Len()-1, max(startIndex, endIndex))
	highest := math.Inf(-1)
	for index := fromIndex; index <= toIndex; index++ {
		highest = math.Max(highest, runnerHighPrice(series, index))
	}
	return highest
}

func runnerLowestLow(series *Series, startIndex, endIndex int) float64 {
	fromIndex := max(0, min(startIndex, endIndex))
	toIndex := min(series.Len()-1, max(startIndex, endIndex))
	lowest := math.Inf(1)
	for index := fromIndex; index <= toIndex; index++ {
		lowest = math.Min(lowest, runnerLowPrice(series, index))
	}
	return lowest
}

func runnerHighPrice(series *Series, index int) float64    { return series.Bar(index).High.Float64() }
func runnerLowPrice(series *Series, index int) float64     { return series.Bar(index).Low.Float64() }
func runnerHighPriceNum(series *Series, index int) num.Num { return series.Bar(index).High }
func runnerLowPriceNum(series *Series, index int) num.Num  { return series.Bar(index).Low }

type runnerCurrentCycleStartCandidate struct {
	BarIndex                  int
	Price                     num.Num
	RawScore, NormalizedScore float64
}

type runnerCurrentCycleStartAccumulator struct {
	barIndex int
	price    num.Num
	rawScore float64
}

func (a *runnerCurrentCycleStartAccumulator) add(score float64) { a.rawScore += score }

func (a *runnerCurrentCycleStartAccumulator) toCandidate(startIndex, endIndex int) runnerCurrentCycleStartCandidate {
	segmentLength := math.Max(1, float64(endIndex-startIndex))
	normalized := clampRunner01(a.rawScore / math.Max(1, segmentLength/25))
	return runnerCurrentCycleStartCandidate{BarIndex: a.barIndex, Price: a.price, RawScore: a.rawScore, NormalizedScore: normalized}
}

func (r *ElliottWaveAnalysisRunner) discoverCurrentCycleStartCandidates(series *Series, analysis ElliottWaveAnalysisResult) []runnerCurrentCycleStartCandidate {
	beginIndex, endIndex := 0, series.Len()-1
	totalRange := runnerWindowRange(series, beginIndex, endIndex)
	absoluteLow := runnerLowestLow(series, beginIndex, endIndex)
	accumulators := map[int]*runnerCurrentCycleStartAccumulator{}
	processedLowPivots := []int{}
	if base, ok := analysis.AnalysisFor(r.baseDegree); ok {
		processedLowPivots = runnerLowPivotIndices(base.Analysis.ProcessedSwings)
	}
	for _, pivotIndex := range processedLowPivots {
		r.seedCurrentCycleStartCandidate(series, accumulators, pivotIndex, r.currentCycleProcessedPivotScore(series, pivotIndex, absoluteLow, totalRange))
	}
	r.seedCurrentCycleStartCandidate(series, accumulators, runnerLowestLowIndex(series, beginIndex, endIndex), 12)
	trailingHalfStart := beginIndex + (endIndex-beginIndex)/2
	r.seedCurrentCycleStartCandidate(series, accumulators, runnerLowestLowIndex(series, trailingHalfStart, endIndex), 14)
	trailingThirdStart := beginIndex + ((endIndex-beginIndex)*2)/3
	r.seedCurrentCycleStartCandidate(series, accumulators, runnerLowestLowIndex(series, trailingThirdStart, endIndex), 16)
	ranked := make([]runnerCurrentCycleStartCandidate, 0, len(accumulators))
	for _, accumulator := range accumulators {
		ranked = append(ranked, accumulator.toCandidate(beginIndex, endIndex))
	}
	slices.SortStableFunc(ranked, func(a, b runnerCurrentCycleStartCandidate) int {
		if order := compareDoubleDescending(a.RawScore, b.RawScore); order != 0 {
			return order
		}
		return cmp.Compare(a.BarIndex, b.BarIndex)
	})
	preservedIndex := -1
	for _, pivotIndex := range processedLowPivots {
		if _, ok := accumulators[pivotIndex]; ok && (preservedIndex < 0 || pivotIndex < preservedIndex) {
			preservedIndex = pivotIndex
		}
	}
	var preserved *runnerCurrentCycleStartCandidate
	if preservedIndex >= 0 {
		candidate := accumulators[preservedIndex].toCandidate(beginIndex, endIndex)
		preserved = &candidate
	}
	selected := make([]runnerCurrentCycleStartCandidate, 0, runnerCurrentCycleStartCandidateLimit)
	if preserved != nil {
		selected = append(selected, *preserved)
	}
	for _, candidate := range ranked {
		if len(selected) >= runnerCurrentCycleStartCandidateLimit {
			break
		}
		if preserved != nil && candidate.BarIndex == preserved.BarIndex {
			continue
		}
		selected = append(selected, candidate)
	}
	slices.SortStableFunc(selected, func(a, b runnerCurrentCycleStartCandidate) int { return cmp.Compare(a.BarIndex, b.BarIndex) })
	if len(selected) > 0 {
		return selected
	}
	lowestIndex := runnerLowestLowIndex(series, beginIndex, endIndex)
	return []runnerCurrentCycleStartCandidate{{BarIndex: lowestIndex, Price: runnerLowPriceNum(series, lowestIndex), RawScore: 1, NormalizedScore: 1}}
}

func (r *ElliottWaveAnalysisRunner) seedCurrentCycleStartCandidate(series *Series, accumulators map[int]*runnerCurrentCycleStartAccumulator, barIndex int, score float64) {
	if barIndex < 0 || barIndex >= series.Len() {
		return
	}
	accumulator := accumulators[barIndex]
	if accumulator == nil {
		accumulator = &runnerCurrentCycleStartAccumulator{barIndex: barIndex, price: runnerLowPriceNum(series, barIndex)}
		accumulators[barIndex] = accumulator
	}
	accumulator.add(score)
}

func runnerLowPivotIndices(swings []ElliottSwing) []int {
	if len(swings) == 0 {
		return []int{}
	}
	seen := map[int]bool{}
	result := make([]int, 0, len(swings))
	for _, swing := range swings {
		index := swing.ToIndex
		if swing.IsRising() {
			index = swing.FromIndex
		}
		if !seen[index] {
			seen[index] = true
			result = append(result, index)
		}
	}
	return result
}

func (r *ElliottWaveAnalysisRunner) currentCycleProcessedPivotScore(series *Series, pivotIndex int, absoluteLow, totalRange float64) float64 {
	beginIndex, endIndex := 0, series.Len()-1
	recency := clampRunner01(float64(pivotIndex-beginIndex) / float64(max(1, endIndex-beginIndex)))
	extremity := clampRunner01(1 - (runnerLowPrice(series, pivotIndex)-absoluteLow)/math.Max(1e-9, totalRange))
	advance := clampRunner01((runnerHighestHigh(series, pivotIndex, endIndex) - runnerLowPrice(series, pivotIndex)) / math.Max(1e-9, totalRange))
	total := 1.5
	total = float64(total + float64(2.0*recency))
	total = float64(total + float64(3.0*extremity))
	total = float64(total + float64(2.0*advance))
	return total
}

func (r *ElliottWaveAnalysisRunner) currentCycleStartIntegrityScore(series *Series, startIndex int, totalRange float64) float64 {
	startPrice := runnerLowPrice(series, startIndex)
	lowestAfterStart := startPrice
	for index := startIndex; index < series.Len(); index++ {
		lowestAfterStart = math.Min(lowestAfterStart, runnerLowPrice(series, index))
	}
	if lowestAfterStart >= startPrice {
		return 1
	}
	breach := (startPrice - lowestAfterStart) / math.Max(1e-9, totalRange)
	return clampRunner01(1 - breach/0.08)
}

type runnerMacroPivotGraph struct {
	Pivots                      []runnerMacroPivot
	HigherDegrees, LowerDegrees int
}

func emptyRunnerMacroPivotGraph(higher, lower int) runnerMacroPivotGraph {
	return runnerMacroPivotGraph{Pivots: []runnerMacroPivot{}, HigherDegrees: higher, LowerDegrees: lower}
}

type runnerMacroPivot struct {
	HighPivot bool
	BarIndex  int
	Time      time.Time
	Price     num.Num
	Degree    ElliottDegree
}

type runnerMacroPivotRank struct {
	Index     int
	Dominance float64
}

func (r *ElliottWaveAnalysisRunner) buildMacroPivotGraph(series *Series, analysis ElliottAnalysisResult) runnerMacroPivotGraph {
	if len(analysis.RawSwings) == 0 && len(analysis.ProcessedSwings) == 0 {
		return emptyRunnerMacroPivotGraph(r.higherDegrees, r.lowerDegrees)
	}
	byIndex := map[int]int{}
	pivots := make([]runnerMacroPivot, 0)
	r.mergeMacroPivots(series, analysis.RawSwings, byIndex, &pivots)
	r.mergeMacroPivots(series, analysis.ProcessedSwings, byIndex, &pivots)
	return runnerMacroPivotGraph{Pivots: r.pruneMacroPivots(series, pivots), HigherDegrees: r.higherDegrees, LowerDegrees: r.lowerDegrees}
}

func (r *ElliottWaveAnalysisRunner) mergeMacroPivots(series *Series, swings []ElliottSwing, byIndex map[int]int, pivots *[]runnerMacroPivot) {
	for _, swing := range swings {
		r.mergeMacroPivotEndpoint(series, swings, byIndex, pivots, swing.FromIndex, swing.FromPrice, !swing.IsRising())
		r.mergeMacroPivotEndpoint(series, swings, byIndex, pivots, swing.ToIndex, swing.ToPrice, swing.IsRising())
	}
}

func (r *ElliottWaveAnalysisRunner) mergeMacroPivotEndpoint(series *Series, swings []ElliottSwing, byIndex map[int]int, pivots *[]runnerMacroPivot, barIndex int, price num.Num, highPivot bool) {
	if barIndex < 0 || barIndex >= series.Len() {
		return
	}
	degree := r.baseDegree
	for _, swing := range swings {
		if swing.FromIndex == barIndex || swing.ToIndex == barIndex {
			degree = swing.Degree
			break
		}
	}
	candidate := runnerMacroPivot{HighPivot: highPivot, BarIndex: barIndex, Time: series.Bar(barIndex).End, Price: price, Degree: degree}
	position, exists := byIndex[barIndex]
	if !exists {
		byIndex[barIndex] = len(*pivots)
		*pivots = append(*pivots, candidate)
		return
	}
	(*pivots)[position] = r.chooseMacroPivot((*pivots)[position], candidate)
}

func (r *ElliottWaveAnalysisRunner) chooseMacroPivot(existing, candidate runnerMacroPivot) runnerMacroPivot {
	if existing.HighPivot == candidate.HighPivot {
		if existing.HighPivot {
			if existing.Price.Less(candidate.Price) {
				return candidate
			}
			return existing
		}
		if candidate.Price.Less(existing.Price) {
			return candidate
		}
		return existing
	}
	if candidate.Degree > existing.Degree {
		return candidate
	}
	return existing
}

func (r *ElliottWaveAnalysisRunner) pruneMacroPivots(series *Series, pivots []runnerMacroPivot) []runnerMacroPivot {
	if len(pivots) <= runnerMacroPivotGraphMaxPivots {
		return slices.Clone(pivots)
	}
	keep := make([]bool, len(pivots))
	required := make([]bool, len(pivots))
	keep[0], keep[len(pivots)-1] = true, true
	required[0], required[len(pivots)-1] = true, true
	strongestHigh, strongestLow := -1, -1
	for i, pivot := range pivots {
		if pivot.HighPivot {
			if strongestHigh < 0 || pivots[strongestHigh].Price.Less(pivot.Price) {
				strongestHigh = i
			}
		} else if strongestLow < 0 || pivot.Price.Less(pivots[strongestLow].Price) {
			strongestLow = i
		}
	}
	if strongestHigh >= 0 {
		keep[strongestHigh], required[strongestHigh] = true, true
	}
	if strongestLow >= 0 {
		keep[strongestLow], required[strongestLow] = true, true
	}
	ranked := make([]runnerMacroPivotRank, 0, max(0, len(pivots)-2))
	dominanceScores := make([]float64, len(pivots))
	for i := 1; i < len(pivots)-1; i++ {
		pivot := pivots[i]
		dominance := runnerPivotDominanceScore(series, pivot.BarIndex, pivots[i-1].BarIndex, pivots[i+1].BarIndex, pivot.HighPivot)
		dominanceScores[i] = dominance
		ranked = append(ranked, runnerMacroPivotRank{Index: i, Dominance: dominance})
	}
	r.preserveBucketedMacroPivots(pivots, dominanceScores, keep, required)
	byDominanceDesc := slices.Clone(ranked)
	slices.SortStableFunc(byDominanceDesc, func(a, b runnerMacroPivotRank) int {
		if order := compareDoubleDescending(a.Dominance, b.Dominance); order != 0 {
			return order
		}
		return cmp.Compare(a.Index, b.Index)
	})
	for _, rank := range byDominanceDesc {
		if rank.Dominance >= runnerMacroPivotGraphMinDominance {
			keep[rank.Index] = true
		}
	}
	retained := 0
	for _, value := range keep {
		if value {
			retained++
		}
	}
	if retained < runnerMacroPivotGraphMaxPivots {
		for _, rank := range byDominanceDesc {
			if retained >= runnerMacroPivotGraphMaxPivots {
				break
			}
			if !keep[rank.Index] {
				keep[rank.Index] = true
				retained++
			}
		}
	}
	if retained > runnerMacroPivotGraphMaxPivots {
		byDominanceAsc := slices.Clone(ranked)
		slices.SortStableFunc(byDominanceAsc, func(a, b runnerMacroPivotRank) int {
			if order := cmp.Compare(a.Dominance, b.Dominance); order != 0 {
				return order
			}
			return cmp.Compare(a.Index, b.Index)
		})
		for _, rank := range byDominanceAsc {
			if retained <= runnerMacroPivotGraphMaxPivots {
				break
			}
			if keep[rank.Index] && !required[rank.Index] {
				keep[rank.Index] = false
				retained--
			}
		}
	}
	pruned := make([]runnerMacroPivot, 0, min(runnerMacroPivotGraphMaxPivots, len(pivots)))
	for i, pivot := range pivots {
		if keep[i] {
			pruned = append(pruned, pivot)
		}
	}
	return pruned
}

func (r *ElliottWaveAnalysisRunner) preserveBucketedMacroPivots(pivots []runnerMacroPivot, dominanceScores []float64, keep, required []bool) {
	firstBarIndex, lastBarIndex := pivots[0].BarIndex, pivots[len(pivots)-1].BarIndex
	bucketCount := min(8, max(1, runnerMacroPivotGraphMaxPivots/2))
	barSpan := max(1, lastBarIndex-firstBarIndex+1)
	bucketWidth := max(1, int(math.Ceil(float64(barSpan)/float64(bucketCount))))
	for bucket := range bucketCount {
		bucketStart := firstBarIndex + bucket*bucketWidth
		bucketEnd := min(lastBarIndex, bucketStart+bucketWidth-1)
		if bucket == bucketCount-1 {
			bucketEnd = lastBarIndex
		}
		bestHigh, bestLow := -1, -1
		bestHighDominance, bestLowDominance := math.Inf(-1), math.Inf(-1)
		for i := 1; i < len(pivots)-1; i++ {
			pivot := pivots[i]
			if pivot.BarIndex < bucketStart || pivot.BarIndex > bucketEnd {
				continue
			}
			dominance := dominanceScores[i]
			if pivot.HighPivot {
				if bestHigh < 0 || pivots[bestHigh].Price.Less(pivot.Price) || pivots[bestHigh].Price.Equal(pivot.Price) && dominance > bestHighDominance {
					bestHighDominance, bestHigh = dominance, i
				}
			} else if bestLow < 0 || pivot.Price.Less(pivots[bestLow].Price) || pivots[bestLow].Price.Equal(pivot.Price) && dominance > bestLowDominance {
				bestLowDominance, bestLow = dominance, i
			}
		}
		if bestHigh >= 0 {
			keep[bestHigh], required[bestHigh] = true, true
		}
		if bestLow >= 0 {
			keep[bestLow], required[bestLow] = true, true
		}
		runnerPreservePostExtremeBucketPivot(pivots, dominanceScores, keep, required, bestHigh, bucketEnd, false)
		runnerPreservePostExtremeBucketPivot(pivots, dominanceScores, keep, required, bestLow, bucketEnd, true)
	}
}

func runnerPreservePostExtremeBucketPivot(pivots []runnerMacroPivot, dominanceScores []float64, keep, required []bool, anchorIndex, bucketEnd int, targetHigh bool) {
	if anchorIndex < 0 {
		return
	}
	selectedIndex, selectedDominance := -1, math.Inf(-1)
	for i := anchorIndex + 1; i < len(pivots)-1; i++ {
		pivot := pivots[i]
		if pivot.BarIndex > bucketEnd {
			break
		}
		if pivot.HighPivot != targetHigh {
			continue
		}
		dominance := dominanceScores[i]
		if selectedIndex < 0 {
			selectedIndex, selectedDominance = i, dominance
			continue
		}
		selected := pivots[selectedIndex]
		if targetHigh {
			if selected.Price.Less(pivot.Price) || selected.Price.Equal(pivot.Price) && dominance > selectedDominance {
				selectedIndex, selectedDominance = i, dominance
			}
		} else if pivot.Price.Less(selected.Price) || selected.Price.Equal(pivot.Price) && dominance > selectedDominance {
			selectedIndex, selectedDominance = i, dominance
		}
	}
	if selectedIndex >= 0 {
		keep[selectedIndex], required[selectedIndex] = true, true
	}
}

type runnerCanonicalLegCandidate struct {
	ID                             string
	StartPivotIndex, EndPivotIndex int
	Bullish                        bool
	FitScore                       float64
	Selection                      *ElliottAnchoredWindowSelection
}

func newRunnerCanonicalLegCandidate(id string, startPivot, endPivot int, bullish bool, fitScore float64, selection *ElliottAnchoredWindowSelection) runnerCanonicalLegCandidate {
	if endPivot <= startPivot {
		panic("规范腿结束枢轴必须大于起始枢轴")
	}
	return runnerCanonicalLegCandidate{ID: id, StartPivotIndex: startPivot, EndPivotIndex: endPivot, Bullish: bullish, FitScore: fitScore, Selection: selection}
}

type runnerHistoricalCycleCandidate struct {
	BullishLeg, BearishLeg runnerCanonicalLegCandidate
	Score                  float64
}

func newRunnerHistoricalCycleCandidate(bullish, bearish runnerCanonicalLegCandidate, score float64) runnerHistoricalCycleCandidate {
	return runnerHistoricalCycleCandidate{BullishLeg: bullish, BearishLeg: bearish, Score: score}
}

func (c runnerHistoricalCycleCandidate) startIndex() int { return c.BullishLeg.StartPivotIndex }
func (c runnerHistoricalCycleCandidate) endIndex() int   { return c.BearishLeg.EndPivotIndex }
func (c runnerHistoricalCycleCandidate) peakIndex() int  { return c.BullishLeg.EndPivotIndex }
func (c runnerHistoricalCycleCandidate) toAssessment(mapper func(runnerCanonicalLegCandidate) ElliottHistoricalLegAssessment) ElliottHistoricalCycleAssessment {
	assessment, err := NewElliottHistoricalCycleAssessment(mapper(c.BullishLeg), mapper(c.BearishLeg))
	if err != nil {
		panic(err)
	}
	return assessment
}

type runnerCanonicalStructurePath struct {
	Legs  []runnerCanonicalLegCandidate
	Score float64
}

func emptyRunnerCanonicalStructurePath() runnerCanonicalStructurePath {
	return runnerCanonicalStructurePath{Legs: []runnerCanonicalLegCandidate{}, Score: 0}
}

func (p runnerCanonicalStructurePath) canAppend(candidate runnerCanonicalLegCandidate) bool {
	if len(p.Legs) == 0 {
		return true
	}
	last := p.Legs[len(p.Legs)-1]
	return last.Bullish != candidate.Bullish && candidate.StartPivotIndex >= last.EndPivotIndex
}

func (p runnerCanonicalStructurePath) incrementalScore(candidate runnerCanonicalLegCandidate) float64 {
	if len(p.Legs) == 0 {
		return candidate.FitScore
	}
	last := p.Legs[len(p.Legs)-1]
	gap := max(0, candidate.StartPivotIndex-last.EndPivotIndex)
	gapPenalty := float64(float64(gap) * runnerCanonicalSearchGapPenalty)
	continuity := runnerCanonicalSearchContiguityBonus
	if gap != 0 {
		continuity = math.Max(0, float64(runnerCanonicalSearchContiguityBonus-gapPenalty))
	}
	return float64(float64(candidate.FitScore+runnerCanonicalSearchAlternationBonus) + continuity)
}

func (p runnerCanonicalStructurePath) append(candidate runnerCanonicalLegCandidate) runnerCanonicalStructurePath {
	nextLegs := make([]runnerCanonicalLegCandidate, 0, len(p.Legs)+1)
	nextLegs = append(nextLegs, p.Legs...)
	nextLegs = append(nextLegs, candidate)
	return runnerCanonicalStructurePath{Legs: nextLegs, Score: float64(p.Score + p.incrementalScore(candidate))}
}

func (p runnerCanonicalStructurePath) terminalPivotIndex() int {
	if len(p.Legs) == 0 {
		return math.MaxInt
	}
	return p.Legs[len(p.Legs)-1].EndPivotIndex
}

func compareRunnerCanonicalPaths(a, b runnerCanonicalStructurePath) int {
	if order := compareDoubleDescending(a.Score, b.Score); order != 0 {
		return order
	}
	if len(a.Legs) != len(b.Legs) {
		return cmp.Compare(len(b.Legs), len(a.Legs))
	}
	return cmp.Compare(a.terminalPivotIndex(), b.terminalPivotIndex())
}

func (r *ElliottWaveAnalysisRunner) boundCanonicalCandidates(candidates []runnerCanonicalLegCandidate) []runnerCanonicalLegCandidate {
	ordered := slices.Clone(candidates)
	slices.SortStableFunc(ordered, func(a, b runnerCanonicalLegCandidate) int {
		if order := compareDoubleDescending(a.FitScore, b.FitScore); order != 0 {
			return order
		}
		if a.StartPivotIndex != b.StartPivotIndex {
			return cmp.Compare(a.StartPivotIndex, b.StartPivotIndex)
		}
		return cmp.Compare(a.EndPivotIndex, b.EndPivotIndex)
	})
	if len(ordered) > runnerCanonicalSearchMaxCandidates {
		ordered = ordered[:runnerCanonicalSearchMaxCandidates]
	}
	slices.SortStableFunc(ordered, func(a, b runnerCanonicalLegCandidate) int {
		if a.StartPivotIndex != b.StartPivotIndex {
			return cmp.Compare(a.StartPivotIndex, b.StartPivotIndex)
		}
		if a.EndPivotIndex != b.EndPivotIndex {
			return cmp.Compare(a.EndPivotIndex, b.EndPivotIndex)
		}
		return compareDoubleDescending(a.FitScore, b.FitScore)
	})
	return ordered
}

func (r *ElliottWaveAnalysisRunner) searchCanonicalStructurePaths(candidates []runnerCanonicalLegCandidate) []runnerCanonicalStructurePath {
	if len(candidates) == 0 {
		return []runnerCanonicalStructurePath{}
	}
	ordered := r.boundCanonicalCandidates(candidates)
	beam := []runnerCanonicalStructurePath{emptyRunnerCanonicalStructurePath()}
	for _, candidate := range ordered {
		frontier := make([]runnerCanonicalStructurePath, 0, len(beam)*2)
		frontier = append(frontier, beam...)
		for _, path := range beam {
			if path.canAppend(candidate) {
				frontier = append(frontier, path.append(candidate))
			}
		}
		slices.SortStableFunc(frontier, compareRunnerCanonicalPaths)
		if len(frontier) > runnerCanonicalSearchBeamWidth {
			frontier = frontier[:runnerCanonicalSearchBeamWidth]
		}
		beam = frontier
	}
	result := make([]runnerCanonicalStructurePath, 0, len(beam))
	for _, path := range beam {
		if len(path.Legs) > 0 {
			result = append(result, path)
		}
	}
	slices.SortStableFunc(result, compareRunnerCanonicalPaths)
	return result
}

func (r *ElliottWaveAnalysisRunner) searchCanonicalStructure(candidates []runnerCanonicalLegCandidate) (runnerCanonicalStructurePath, bool) {
	paths := r.searchCanonicalStructurePaths(candidates)
	if len(paths) == 0 {
		return runnerCanonicalStructurePath{}, false
	}
	return paths[0], true
}

func (r *ElliottWaveAnalysisRunner) currentCycleCanonicalCandidateID(candidate ElliottCurrentCycleCandidate, ordinal int) string {
	return "current-" + strconv.Itoa(ordinal) + "-" + strconv.Itoa(candidate.StartIndex) + "-" + candidate.Fit.CurrentPhase.String() + "-" + candidate.Fit.Scenario.ID
}

func runnerPredecessorHighPivotIndex(swings []ElliottSwing, startIndex int) int {
	fallback := -1
	for _, swing := range swings {
		if !swing.IsRising() && swing.ToIndex == startIndex {
			return swing.FromIndex
		}
		if swing.IsRising() && swing.ToIndex < startIndex {
			fallback = swing.ToIndex
		} else if !swing.IsRising() && swing.FromIndex < startIndex {
			fallback = swing.FromIndex
		}
	}
	return fallback
}

func runnerCanonicalPrecursorScore(candidate ElliottCurrentCycleCandidate, precursorStartIndex, endIndex int) float64 {
	spanScore := clampRunner01(float64(candidate.StartIndex-precursorStartIndex) / float64(max(1, endIndex-precursorStartIndex)))
	anchorWeighted := float64(0.65 * candidate.AnchorScore)
	spanWeighted := float64(0.35 * spanScore)
	return clampRunner01(float64(anchorWeighted + spanWeighted))
}

func runnerCanonicalHistoricalLegScore(selection ElliottAnchoredWindowSelection) float64 {
	acceptedBonus := 0.0
	if selection.Accepted {
		acceptedBonus = 0.05
	}
	windowWeighted := float64(0.70 * selection.Assessment.WindowFitScore)
	compositeWeighted := float64(0.30 * selection.Assessment.CompositeScore())
	return clampRunner01(float64(float64(windowWeighted+compositeWeighted) + acceptedBonus))
}

func runnerCanonicalCurrentCycleScore(path runnerCanonicalStructurePath) float64 {
	terminal := path.Legs[len(path.Legs)-1]
	if len(path.Legs) == 1 {
		return clampRunner01(terminal.FitScore)
	}
	supportingContext := math.Max(0, path.Score-terminal.FitScore) / float64(max(1, len(path.Legs)-1))
	contextWeighted := float64(0.25 * supportingContext)
	return clampRunner01(float64(terminal.FitScore + contextWeighted))
}

func (r *ElliottWaveAnalysisRunner) rankCurrentCycleCandidatesWithCanonicalSearch(candidates []ElliottCurrentCycleCandidate, processedSwings []ElliottSwing, endIndex int) []ElliottCurrentCycleCandidate {
	return r.rankCurrentCycleCandidatesWithHistorical(candidates, processedSwings, []runnerCanonicalLegCandidate{}, endIndex)
}

func (r *ElliottWaveAnalysisRunner) rankCurrentCycleCandidatesWithHistorical(candidates []ElliottCurrentCycleCandidate, processedSwings []ElliottSwing, historicalCandidates []runnerCanonicalLegCandidate, endIndex int) []ElliottCurrentCycleCandidate {
	if len(candidates) == 0 {
		return []ElliottCurrentCycleCandidate{}
	}
	byID := map[string]ElliottCurrentCycleCandidate{}
	canonicalCandidates := make([]runnerCanonicalLegCandidate, 0, len(historicalCandidates)+len(candidates)*2)
	canonicalCandidates = append(canonicalCandidates, historicalCandidates...)
	for index, candidate := range candidates {
		id := r.currentCycleCanonicalCandidateID(candidate, index)
		byID[id] = candidate
		canonicalCandidates = append(canonicalCandidates, newRunnerCanonicalLegCandidate(id, candidate.StartIndex, endIndex, true, candidate.TotalScore, nil))
		precursorStart := runnerPredecessorHighPivotIndex(processedSwings, candidate.StartIndex)
		if precursorStart >= 0 && precursorStart < candidate.StartIndex {
			canonicalCandidates = append(canonicalCandidates, newRunnerCanonicalLegCandidate("precursor-"+id, precursorStart, candidate.StartIndex, false, runnerCanonicalPrecursorScore(candidate, precursorStart, endIndex), nil))
		}
	}
	ranked := map[string]ElliottCurrentCycleCandidate{}
	orderedKeys := make([]string, 0)
	for _, path := range r.searchCanonicalStructurePaths(canonicalCandidates) {
		terminal := path.Legs[len(path.Legs)-1]
		if !terminal.Bullish {
			continue
		}
		candidate, ok := byID[terminal.ID]
		if !ok {
			continue
		}
		key := candidate.Fit.Scenario.ID + "|" + candidate.Fit.CurrentPhase.String() + "|" + strconv.Itoa(candidate.StartIndex)
		if _, exists := ranked[key]; exists {
			continue
		}
		updated := candidate
		updated.TotalScore = runnerCanonicalCurrentCycleScore(path)
		updated.Rationale += " via canonical path"
		ranked[key] = updated
		orderedKeys = append(orderedKeys, key)
	}
	ordered := make([]ElliottCurrentCycleCandidate, 0, len(ranked)+len(candidates))
	for _, key := range orderedKeys {
		ordered = append(ordered, ranked[key])
	}
	asSorted := slices.Clone(candidates)
	slices.SortStableFunc(asSorted, func(a, b ElliottCurrentCycleCandidate) int { return a.CompareTo(b) })
	for _, candidate := range asSorted {
		key := candidate.Fit.Scenario.ID + "|" + candidate.Fit.CurrentPhase.String() + "|" + strconv.Itoa(candidate.StartIndex)
		if _, exists := ranked[key]; !exists {
			ordered = append(ordered, candidate)
		}
	}
	slices.SortStableFunc(ordered, func(a, b ElliottCurrentCycleCandidate) int { return a.CompareTo(b) })
	return slices.Clone(ordered)
}

func (r *ElliottWaveAnalysisRunner) buildHistoricalCanonicalLegCandidates(series *Series, graph runnerMacroPivotGraph) []runnerCanonicalLegCandidate {
	if len(graph.Pivots) < 2 {
		return []runnerCanonicalLegCandidate{}
	}
	lookaheadLimit := min(16, max(4, len(graph.Pivots)/2))
	maxCandidatesPerStart := 5
	candidates := make([]runnerCanonicalLegCandidate, 0, len(graph.Pivots)*2)
	for startIndex := range len(graph.Pivots) - 1 {
		start := graph.Pivots[startIndex]
		perStart := make([]runnerCanonicalLegCandidate, 0, lookaheadLimit)
		lastEnd := min(len(graph.Pivots)-1, startIndex+lookaheadLimit)
		for endIndex := startIndex + 1; endIndex <= lastEnd; endIndex++ {
			end := graph.Pivots[endIndex]
			if start.HighPivot == end.HighPivot || end.BarIndex <= start.BarIndex {
				continue
			}
			bullish := !start.HighPivot && end.HighPivot
			selection, ok, err := r.SelectAcceptedOrFallbackTerminalLegForWindow(series, start.BarIndex, end.BarIndex, bullish, runnerCurrentCycleMaxAnchorDriftBars, 0, 0, 0, 0)
			if err != nil {
				panic(err)
			}
			if !ok {
				continue
			}
			fitScore := runnerCanonicalHistoricalLegScore(selection)
			if fitScore <= 0 {
				continue
			}
			direction := "bear"
			if bullish {
				direction = "bull"
			}
			id := "history-" + strconv.Itoa(startIndex) + "-" + strconv.Itoa(endIndex) + "-" + strconv.Itoa(start.BarIndex) + "-" + strconv.Itoa(end.BarIndex) + "-" + direction
			selectionCopy := selection
			perStart = append(perStart, newRunnerCanonicalLegCandidate(id, start.BarIndex, end.BarIndex, bullish, fitScore, &selectionCopy))
		}
		slices.SortStableFunc(perStart, func(a, b runnerCanonicalLegCandidate) int {
			if order := compareDoubleDescending(a.FitScore, b.FitScore); order != 0 {
				return order
			}
			spanA, spanB := a.EndPivotIndex-a.StartPivotIndex, b.EndPivotIndex-b.StartPivotIndex
			if spanA != spanB {
				return cmp.Compare(spanB, spanA)
			}
			return strings.Compare(a.ID, b.ID)
		})
		candidates = append(candidates, r.retainHistoricalCanonicalLegCandidates(perStart, maxCandidatesPerStart)...)
	}
	return slices.Clone(candidates)
}

func (r *ElliottWaveAnalysisRunner) historicalLegSpan(candidate runnerCanonicalLegCandidate) int {
	return candidate.EndPivotIndex - candidate.StartPivotIndex
}

func (r *ElliottWaveAnalysisRunner) historicalCandidateAccepted(candidate runnerCanonicalLegCandidate) bool {
	return candidate.Selection != nil && candidate.Selection.Accepted
}

func (r *ElliottWaveAnalysisRunner) eligibleHistoricalSupport(candidate runnerCanonicalLegCandidate) bool {
	return r.historicalCandidateAccepted(candidate) || candidate.FitScore >= runnerHistoricalCycleFallbackFit
}

func (r *ElliottWaveAnalysisRunner) historicalRetentionMilestoneSpanFloor(ranked []runnerCanonicalLegCandidate) int {
	longest := 0
	for _, candidate := range ranked {
		longest = max(longest, r.historicalLegSpan(candidate))
	}
	return max(runnerCurrentCycleMinWindowBars, int(math.Ceil(float64(longest)*runnerHistoricalCycleMinGapRatio)))
}

func (r *ElliottWaveAnalysisRunner) retainHistoricalCanonicalLegCandidates(ranked []runnerCanonicalLegCandidate, maxCandidates int) []runnerCanonicalLegCandidate {
	if len(ranked) == 0 {
		return []runnerCanonicalLegCandidate{}
	}
	if len(ranked) <= maxCandidates {
		return slices.Clone(ranked)
	}
	retained := map[string]runnerCanonicalLegCandidate{}
	order := make([]string, 0, maxCandidates)
	retain := func(candidate runnerCanonicalLegCandidate) {
		if _, exists := retained[candidate.ID]; !exists {
			retained[candidate.ID] = candidate
			order = append(order, candidate.ID)
		}
	}
	retain(ranked[0])
	var longest *runnerCanonicalLegCandidate
	for i := range ranked {
		candidate := ranked[i]
		if longest == nil {
			copyCandidate := candidate
			longest = &copyCandidate
			continue
		}
		compare := cmp.Compare(r.historicalLegSpan(candidate), r.historicalLegSpan(*longest))
		if compare == 0 {
			compare = cmp.Compare(candidate.FitScore, longest.FitScore)
		}
		if compare == 0 {
			compare = strings.Compare(candidate.ID, longest.ID)
		}
		if compare > 0 {
			copyCandidate := candidate
			longest = &copyCandidate
		}
	}
	if longest != nil {
		retain(*longest)
	}
	milestoneSpanFloor := r.historicalRetentionMilestoneSpanFloor(ranked)
	var earliest *runnerCanonicalLegCandidate
	for i := range ranked {
		candidate := ranked[i]
		if !r.eligibleHistoricalSupport(candidate) || r.historicalLegSpan(candidate) < milestoneSpanFloor {
			continue
		}
		if earliest == nil {
			copyCandidate := candidate
			earliest = &copyCandidate
			continue
		}
		compare := cmp.Compare(candidate.EndPivotIndex, earliest.EndPivotIndex)
		if compare == 0 {
			compare = compareDoubleDescending(candidate.FitScore, earliest.FitScore)
		}
		if compare == 0 {
			compare = strings.Compare(candidate.ID, earliest.ID)
		}
		if compare < 0 {
			copyCandidate := candidate
			earliest = &copyCandidate
		}
	}
	if earliest != nil {
		retain(*earliest)
	}
	var best *runnerCanonicalLegCandidate
	for i := range ranked {
		candidate := ranked[i]
		if !r.eligibleHistoricalSupport(candidate) {
			continue
		}
		if best == nil {
			copyCandidate := candidate
			best = &copyCandidate
			continue
		}
		compare := cmp.Compare(candidate.FitScore, best.FitScore)
		if compare == 0 {
			compare = cmp.Compare(r.historicalLegSpan(candidate), r.historicalLegSpan(*best))
		}
		if compare == 0 {
			compare = strings.Compare(candidate.ID, best.ID)
		}
		if compare > 0 {
			copyCandidate := candidate
			best = &copyCandidate
		}
	}
	if best != nil {
		retain(*best)
	}
	for _, candidate := range ranked {
		if len(retained) >= maxCandidates {
			break
		}
		retain(candidate)
	}
	result := make([]runnerCanonicalLegCandidate, 0, len(order))
	for _, id := range order {
		result = append(result, retained[id])
	}
	return result
}

type runnerHistoricalStructureCandidate struct {
	Path       runnerCanonicalStructurePath
	Assessment ElliottHistoricalStructureAssessment
}

func (c runnerHistoricalStructureCandidate) cycleCount() int         { return len(c.Assessment.Cycles) }
func (c runnerHistoricalStructureCandidate) hasMultipleCycles() bool { return c.cycleCount() > 1 }
func (c runnerHistoricalStructureCandidate) earliestCycleStartIndex() int {
	if len(c.Assessment.Cycles) == 0 {
		return math.MaxInt
	}
	return c.Assessment.Cycles[0].BullishLeg.StartIndex
}
func (c runnerHistoricalStructureCandidate) terminalCycleEndIndex() int {
	if len(c.Assessment.Cycles) == 0 {
		return -1
	}
	return c.Assessment.Cycles[len(c.Assessment.Cycles)-1].BearishLeg.EndIndex
}
func (c runnerHistoricalStructureCandidate) totalCycleSpan() int {
	total := 0
	for _, cycle := range c.Assessment.Cycles {
		total += cycle.BearishLeg.EndIndex - cycle.BullishLeg.StartIndex
	}
	return total
}
func (c runnerHistoricalStructureCandidate) averageCycleSpan() float64 {
	if c.cycleCount() == 0 {
		return 0
	}
	return float64(c.totalCycleSpan()) / float64(c.cycleCount())
}
func (c runnerHistoricalStructureCandidate) totalCycleFitScore() float64 {
	total := 0.0
	for _, cycle := range c.Assessment.Cycles {
		total += cycle.BullishLeg.FitScore()
		total += cycle.BearishLeg.FitScore()
	}
	return total
}
func (c runnerHistoricalStructureCandidate) terminalLegEndIndex() int {
	if len(c.Assessment.Legs) == 0 {
		return -1
	}
	return c.Assessment.Legs[len(c.Assessment.Legs)-1].EndIndex
}

func compareRunnerHistoricalStructureCandidates(a, b runnerHistoricalStructureCandidate) int {
	if a.hasMultipleCycles() != b.hasMultipleCycles() {
		if a.hasMultipleCycles() {
			return 1
		}
		return -1
	}
	if order := cmp.Compare(b.earliestCycleStartIndex(), a.earliestCycleStartIndex()); order != 0 {
		return order
	}
	if order := cmp.Compare(a.terminalCycleEndIndex(), b.terminalCycleEndIndex()); order != 0 {
		return order
	}
	if order := cmp.Compare(a.cycleCount(), b.cycleCount()); order != 0 {
		return order
	}
	if order := cmp.Compare(a.totalCycleSpan(), b.totalCycleSpan()); order != 0 {
		return order
	}
	if order := cmp.Compare(a.averageCycleSpan(), b.averageCycleSpan()); order != 0 {
		return order
	}
	if order := cmp.Compare(a.totalCycleFitScore(), b.totalCycleFitScore()); order != 0 {
		return order
	}
	if order := cmp.Compare(a.Path.Score, b.Path.Score); order != 0 {
		return order
	}
	return cmp.Compare(a.terminalLegEndIndex(), b.terminalLegEndIndex())
}

type runnerHistoricalCycleBundle struct {
	Cycles []ElliottHistoricalCycleAssessment
}

func (b runnerHistoricalCycleBundle) cycleCount() int         { return len(b.Cycles) }
func (b runnerHistoricalCycleBundle) hasMultipleCycles() bool { return len(b.Cycles) > 1 }
func (b runnerHistoricalCycleBundle) earliestCycleStartIndex() int {
	if len(b.Cycles) == 0 {
		return math.MaxInt
	}
	return b.Cycles[0].BullishLeg.StartIndex
}
func (b runnerHistoricalCycleBundle) terminalCycleEndIndex() int {
	if len(b.Cycles) == 0 {
		return -1
	}
	return b.Cycles[len(b.Cycles)-1].BearishLeg.EndIndex
}
func (b runnerHistoricalCycleBundle) totalCycleSpan() int {
	total := 0
	for _, cycle := range b.Cycles {
		total += cycle.BearishLeg.EndIndex - cycle.BullishLeg.StartIndex
	}
	return total
}
func (b runnerHistoricalCycleBundle) averageCycleSpan() float64 {
	if len(b.Cycles) == 0 {
		return 0
	}
	return float64(b.totalCycleSpan()) / float64(len(b.Cycles))
}
func (b runnerHistoricalCycleBundle) totalCycleFitScore() float64 {
	total := 0.0
	for _, cycle := range b.Cycles {
		total += cycle.BullishLeg.FitScore()
		total += cycle.BearishLeg.FitScore()
	}
	return total
}

func compareRunnerHistoricalCycleBundles(a, b runnerHistoricalCycleBundle) int {
	if a.hasMultipleCycles() != b.hasMultipleCycles() {
		if a.hasMultipleCycles() {
			return 1
		}
		return -1
	}
	if order := cmp.Compare(b.earliestCycleStartIndex(), a.earliestCycleStartIndex()); order != 0 {
		return order
	}
	if order := cmp.Compare(a.terminalCycleEndIndex(), b.terminalCycleEndIndex()); order != 0 {
		return order
	}
	if order := cmp.Compare(a.cycleCount(), b.cycleCount()); order != 0 {
		return order
	}
	if order := cmp.Compare(a.totalCycleSpan(), b.totalCycleSpan()); order != 0 {
		return order
	}
	if order := cmp.Compare(a.averageCycleSpan(), b.averageCycleSpan()); order != 0 {
		return order
	}
	return cmp.Compare(a.totalCycleFitScore(), b.totalCycleFitScore())
}

func (r *ElliottWaveAnalysisRunner) selectHistoricalStructureAssessment(series *Series, paths []runnerCanonicalStructurePath) (ElliottHistoricalStructureAssessment, bool) {
	var best runnerHistoricalStructureCandidate
	hasBest := false
	for _, path := range paths {
		assessment := r.historicalStructureAssessmentForSeries(series, path)
		if len(assessment.Legs) == 0 {
			continue
		}
		candidate := runnerHistoricalStructureCandidate{Path: path, Assessment: assessment}
		if !hasBest || compareRunnerHistoricalStructureCandidates(candidate, best) > 0 {
			best, hasBest = candidate, true
		}
	}
	return best.Assessment, hasBest
}

func (r *ElliottWaveAnalysisRunner) historicalLegAssessment(candidate runnerCanonicalLegCandidate) ElliottHistoricalLegAssessment {
	if candidate.Selection == nil {
		panic("历史规范腿缺少窗口选择")
	}
	leg, err := NewElliottHistoricalLegAssessment(candidate.StartPivotIndex, candidate.EndPivotIndex, candidate.Bullish, candidate.Selection.Assessment, candidate.Selection.Accepted)
	if err != nil {
		panic(err)
	}
	return leg
}

func (r *ElliottWaveAnalysisRunner) historicalStructureAssessmentForSeries(series *Series, path runnerCanonicalStructurePath) ElliottHistoricalStructureAssessment {
	legs := make([]ElliottHistoricalLegAssessment, 0, len(path.Legs))
	for _, candidate := range path.Legs {
		legs = append(legs, r.historicalLegAssessment(candidate))
	}
	promoted := r.promoteHistoricalMacroCycles(path.Legs)
	fallback := r.promoteHistoricalMacroCyclesFromLegs(series, legs)
	preferred := runnerPreferredHistoricalCycles(promoted, fallback)
	if len(preferred) > 0 {
		return ElliottHistoricalStructureAssessment{Legs: legs, Cycles: preferred}
	}
	if len(path.Legs) > 0 && path.Legs[len(path.Legs)-1].Bullish {
		return ElliottHistoricalStructureAssessment{Legs: legs, Cycles: []ElliottHistoricalCycleAssessment{}}
	}
	return r.historicalStructureAssessmentFromPath(path)
}

func (r *ElliottWaveAnalysisRunner) historicalStructureAssessmentFromPath(path runnerCanonicalStructurePath) ElliottHistoricalStructureAssessment {
	legs := make([]ElliottHistoricalLegAssessment, 0, len(path.Legs))
	for _, candidate := range path.Legs {
		legs = append(legs, r.historicalLegAssessment(candidate))
	}
	rawCycles := make([]ElliottHistoricalCycleAssessment, 0)
	for i := range len(legs) - 1 {
		bull, bear := legs[i], legs[i+1]
		if !bull.Bullish || bear.Bullish || !eligibleForHistoricalCyclePromotionLegs(bull, bear) {
			continue
		}
		cycle, err := NewElliottHistoricalCycleAssessment(bull, bear)
		if err != nil {
			panic(err)
		}
		rawCycles = append(rawCycles, cycle)
	}
	return ElliottHistoricalStructureAssessment{Legs: legs, Cycles: r.promotePathHistoricalMacroCycles(rawCycles)}
}

func eligibleForHistoricalCyclePromotionLegs(bull, bear ElliottHistoricalLegAssessment) bool {
	bullEligible := bull.Accepted || bull.FitScore() >= runnerHistoricalCycleFallbackFit
	bearEligible := bear.Accepted || bear.FitScore() >= runnerHistoricalCycleFallbackFit
	return bullEligible && bearEligible && (bull.Accepted || bear.Accepted)
}

func (r *ElliottWaveAnalysisRunner) promotePathHistoricalMacroCycles(raw []ElliottHistoricalCycleAssessment) []ElliottHistoricalCycleAssessment {
	if len(raw) == 0 {
		return []ElliottHistoricalCycleAssessment{}
	}
	if len(raw) == 1 {
		return slices.Clone(raw)
	}
	spans := make([]int, len(raw))
	for i, cycle := range raw {
		spans[i] = cycle.BearishLeg.EndIndex - cycle.BullishLeg.StartIndex
	}
	slices.Sort(spans)
	threshold := runnerHistoricalCyclePromotionThreshold(spans)
	result := make([]ElliottHistoricalCycleAssessment, 0, len(raw))
	for _, cycle := range raw {
		if cycle.BearishLeg.EndIndex-cycle.BullishLeg.StartIndex >= threshold {
			result = append(result, cycle)
		}
	}
	return result
}

func runnerHistoricalCyclePromotionThreshold(orderedSpans []int) int {
	if len(orderedSpans) <= 1 {
		return orderedSpans[0]
	}
	maxSpan := orderedSpans[len(orderedSpans)-1]
	largestGap, threshold := 0, orderedSpans[0]
	for i := 1; i < len(orderedSpans); i++ {
		gap := orderedSpans[i] - orderedSpans[i-1]
		if gap > largestGap {
			largestGap, threshold = gap, orderedSpans[i]
		}
	}
	if largestGap <= 0 {
		return orderedSpans[0]
	}
	gapRatio := float64(largestGap) / float64(max(1, maxSpan))
	if gapRatio >= runnerHistoricalCycleMinGapRatio {
		return threshold
	}
	return orderedSpans[0]
}

func runnerPreferredHistoricalCycles(primary, fallback []ElliottHistoricalCycleAssessment) []ElliottHistoricalCycleAssessment {
	candidates := make([]runnerHistoricalCycleBundle, 0, 2)
	if len(primary) > 0 {
		candidates = append(candidates, runnerHistoricalCycleBundle{Cycles: slices.Clone(primary)})
	}
	if len(fallback) > 0 {
		candidates = append(candidates, runnerHistoricalCycleBundle{Cycles: slices.Clone(fallback)})
	}
	if len(candidates) == 0 {
		return []ElliottHistoricalCycleAssessment{}
	}
	best := candidates[0]
	for _, candidate := range candidates[1:] {
		if compareRunnerHistoricalCycleBundles(candidate, best) > 0 {
			best = candidate
		}
	}
	return slices.Clone(best.Cycles)
}

func (r *ElliottWaveAnalysisRunner) eligibleForHistoricalCyclePromotionCandidates(bull, bear runnerCanonicalLegCandidate) bool {
	bullAccepted, bearAccepted := r.historicalCandidateAccepted(bull), r.historicalCandidateAccepted(bear)
	bullEligible := bullAccepted || bull.FitScore >= runnerHistoricalCycleFallbackFit
	bearEligible := bearAccepted || bear.FitScore >= runnerHistoricalCycleFallbackFit
	return bullEligible && bearEligible && (bullAccepted || bearAccepted)
}

func (r *ElliottWaveAnalysisRunner) promoteHistoricalMacroCyclesFromLegs(series *Series, legs []ElliottHistoricalLegAssessment) []ElliottHistoricalCycleAssessment {
	if len(legs) == 0 {
		return []ElliottHistoricalCycleAssessment{}
	}
	bearishLegs := make([]ElliottHistoricalLegAssessment, 0)
	for _, leg := range legs {
		if !leg.Bullish {
			bearishLegs = append(bearishLegs, leg)
		}
	}
	if len(bearishLegs) < 2 {
		return []ElliottHistoricalCycleAssessment{}
	}
	macroBottoms := runnerSelectHistoricalMacroBottoms(series, bearishLegs)
	if len(macroBottoms) < 2 {
		return []ElliottHistoricalCycleAssessment{}
	}
	cycles := make([]ElliottHistoricalCycleAssessment, 0, len(macroBottoms)-1)
	for i := range len(macroBottoms) - 1 {
		startIndex, endIndex := macroBottoms[i].EndIndex, macroBottoms[i+1].EndIndex
		if endIndex-startIndex < runnerCurrentCycleMinWindowBars {
			continue
		}
		peakIndex := runnerHighestHighIndex(series, startIndex, endIndex)
		if peakIndex <= startIndex || peakIndex >= endIndex {
			continue
		}
		bullSel, bullOK, err := r.SelectAcceptedOrFallbackTerminalLegForWindow(series, startIndex, peakIndex, true, runnerCurrentCycleMaxAnchorDriftBars, 0, 0, 0, 0)
		if err != nil {
			panic(err)
		}
		bearSel, bearOK, err := r.SelectAcceptedOrFallbackTerminalLegForWindow(series, peakIndex, endIndex, false, runnerCurrentCycleMaxAnchorDriftBars, 0, 0, 0, 0)
		if err != nil {
			panic(err)
		}
		if !bullOK || !bearOK {
			continue
		}
		bullLeg, err := NewElliottHistoricalLegAssessment(startIndex, peakIndex, true, bullSel.Assessment, bullSel.Accepted)
		if err != nil {
			panic(err)
		}
		bearLeg, err := NewElliottHistoricalLegAssessment(peakIndex, endIndex, false, bearSel.Assessment, bearSel.Accepted)
		if err != nil {
			panic(err)
		}
		if !eligibleForHistoricalCyclePromotionLegs(bullLeg, bearLeg) {
			continue
		}
		cycle, err := NewElliottHistoricalCycleAssessment(bullLeg, bearLeg)
		if err != nil {
			panic(err)
		}
		cycles = append(cycles, cycle)
	}
	return cycles
}

func runnerSelectHistoricalMacroBottoms(series *Series, bearishLegs []ElliottHistoricalLegAssessment) []ElliottHistoricalLegAssessment {
	if len(bearishLegs) < 2 {
		return []ElliottHistoricalLegAssessment{}
	}
	seedIndex := -1
	for i, leg := range bearishLegs {
		if runnerEligibleHistoricalMacroBottom(leg) {
			seedIndex = i
			break
		}
	}
	if seedIndex < 0 {
		return []ElliottHistoricalLegAssessment{}
	}
	macroBottoms := make([]ElliottHistoricalLegAssessment, 0)
	pending := bearishLegs[seedIndex]
	lastCommittedPeakPrice := math.Inf(-1)
	for i := seedIndex + 1; i < len(bearishLegs); i++ {
		next := bearishLegs[i]
		if !runnerEligibleHistoricalMacroBottom(next) && !runnerEligibleHistoricalContinuationBottom(next) {
			continue
		}
		if runnerLowPrice(series, runnerBoundedHistoricalIndex(series, next.EndIndex)) <= runnerLowPrice(series, runnerBoundedHistoricalIndex(series, pending.EndIndex)) {
			pending = next
			continue
		}
		if !runnerHistoricalMacroBottomConfirmed(series, pending, next.StartIndex) {
			if runnerEligibleHistoricalContinuationBottom(next) {
				pending = next
			}
			continue
		}
		recoveryPeakPrice := runnerHighPrice(series, runnerBoundedHistoricalIndex(series, next.StartIndex))
		if recoveryPeakPrice > lastCommittedPeakPrice && runnerMeaningfulHistoricalBottomConfirmation(pending, next) && runnerHistoricalMacroBottomConfirmed(series, pending, next.StartIndex) {
			macroBottoms = append(macroBottoms, pending)
			lastCommittedPeakPrice = recoveryPeakPrice
			pending = next
			continue
		}
	}
	if runnerHistoricalMacroBottomConfirmed(series, pending, series.Len()-1) || runnerBoundaryHistoricalMacroBottom(series, pending) {
		macroBottoms = append(macroBottoms, pending)
	}
	boundaryCandidate := bearishLegs[len(bearishLegs)-1]
	if !runnerSameHistoricalLeg(boundaryCandidate, pending) && runnerBoundaryHistoricalMacroBottom(series, boundaryCandidate) {
		macroBottoms = append(macroBottoms, boundaryCandidate)
	}
	return slices.Clone(macroBottoms)
}

func runnerSameHistoricalLeg(a, b ElliottHistoricalLegAssessment) bool {
	return a.StartIndex == b.StartIndex && a.EndIndex == b.EndIndex && a.Bullish == b.Bullish && a.Accepted == b.Accepted && a.FitScore() == b.FitScore()
}

func runnerHistoricalMacroBottomConfirmed(series *Series, candidate ElliottHistoricalLegAssessment, recoveryEnd int) bool {
	candidateEnd := runnerBoundedHistoricalIndex(series, candidate.EndIndex)
	if recoveryEnd <= candidateEnd {
		return false
	}
	boundedRecovery := min(series.Len()-1, recoveryEnd)
	return runnerHighestHigh(series, candidateEnd, boundedRecovery) > runnerHighPrice(series, runnerBoundedHistoricalIndex(series, candidate.StartIndex))
}

func runnerBoundaryHistoricalMacroBottom(series *Series, candidate ElliottHistoricalLegAssessment) bool {
	return candidate.EndIndex == series.Len()-1 && (runnerEligibleHistoricalMacroBottom(candidate) || runnerEligibleHistoricalContinuationBottom(candidate))
}

func runnerMeaningfulHistoricalBottomConfirmation(pending, next ElliottHistoricalLegAssessment) bool {
	recoverySpan := max(1, next.StartIndex-pending.EndIndex)
	correctionSpan := max(0, next.EndIndex-next.StartIndex)
	minimumCorrectionSpan := max(runnerCurrentCycleMinWindowBars, int(math.Ceil(float64(recoverySpan)*runnerHistoricalCycleMinGapRatio)))
	return correctionSpan >= minimumCorrectionSpan && (next.Accepted || next.FitScore() >= runnerHistoricalBoundaryBottomFit)
}

func runnerEligibleHistoricalMacroBottom(leg ElliottHistoricalLegAssessment) bool {
	return leg.Accepted || leg.FitScore() >= runnerHistoricalBoundaryBottomFit
}

func runnerEligibleHistoricalContinuationBottom(leg ElliottHistoricalLegAssessment) bool {
	return leg.Accepted || leg.FitScore() >= runnerHistoricalContinuationBottomFit
}

func runnerBoundedHistoricalIndex(series *Series, index int) int {
	return max(0, min(series.Len()-1, index))
}

func (r *ElliottWaveAnalysisRunner) promoteHistoricalMacroCycles(historicalCandidates []runnerCanonicalLegCandidate) []ElliottHistoricalCycleAssessment {
	cycleCandidates := r.buildHistoricalCycleCandidates(historicalCandidates)
	if len(cycleCandidates) == 0 {
		return []ElliottHistoricalCycleAssessment{}
	}
	pruned := r.pruneSubordinateHistoricalCycleCandidates(cycleCandidates)
	if len(pruned) == 1 {
		return []ElliottHistoricalCycleAssessment{pruned[0].toAssessment(r.historicalLegAssessment)}
	}
	selected := r.selectHistoricalCycleCandidates(pruned)
	result := make([]ElliottHistoricalCycleAssessment, len(selected))
	for i, candidate := range selected {
		result[i] = candidate.toAssessment(r.historicalLegAssessment)
	}
	return result
}

func (r *ElliottWaveAnalysisRunner) buildHistoricalCycleCandidates(historicalCandidates []runnerCanonicalLegCandidate) []runnerHistoricalCycleCandidate {
	if len(historicalCandidates) == 0 {
		return []runnerHistoricalCycleCandidate{}
	}
	bullishCandidates := make([]runnerCanonicalLegCandidate, 0)
	bearishCandidates := make([]runnerCanonicalLegCandidate, 0)
	latestHistoricalEndIndex := -1
	for _, candidate := range historicalCandidates {
		if candidate.Bullish {
			bullishCandidates = append(bullishCandidates, candidate)
		} else {
			bearishCandidates = append(bearishCandidates, candidate)
		}
		latestHistoricalEndIndex = max(latestHistoricalEndIndex, candidate.EndPivotIndex)
	}
	raw := make([]runnerHistoricalCycleCandidate, 0)
	for _, bullish := range bullishCandidates {
		if !r.hasHistoricalCycleStartSupport(bullish, bearishCandidates) {
			continue
		}
		for _, bearish := range bearishCandidates {
			if bearish.StartPivotIndex != bullish.EndPivotIndex || !r.eligibleForHistoricalCyclePromotionCandidates(bullish, bearish) ||
				!r.hasMeaningfulHistoricalCorrection(bullish, bearish) ||
				!r.hasHistoricalCycleRecoverySupport(bearish, bullish, bullishCandidates, latestHistoricalEndIndex) {
				continue
			}
			raw = append(raw, newRunnerHistoricalCycleCandidate(bullish, bearish, r.historicalCycleScore(bullish, bearish)))
		}
	}
	cycleCandidates := r.collapseHistoricalCycleFamilies(raw)
	slices.SortStableFunc(cycleCandidates, func(a, b runnerHistoricalCycleCandidate) int {
		if a.endIndex() != b.endIndex() {
			return cmp.Compare(a.endIndex(), b.endIndex())
		}
		if a.startIndex() != b.startIndex() {
			return cmp.Compare(a.startIndex(), b.startIndex())
		}
		return compareDoubleDescending(a.Score, b.Score)
	})
	return cycleCandidates
}

func (r *ElliottWaveAnalysisRunner) collapseHistoricalCycleFamilies(raw []runnerHistoricalCycleCandidate) []runnerHistoricalCycleCandidate {
	if len(raw) == 0 {
		return []runnerHistoricalCycleCandidate{}
	}
	families := map[string][]runnerHistoricalCycleCandidate{}
	keys := make([]string, 0)
	for _, candidate := range raw {
		key := strconv.Itoa(candidate.peakIndex()) + ":" + strconv.Itoa(candidate.endIndex())
		if _, exists := families[key]; !exists {
			keys = append(keys, key)
		}
		families[key] = append(families[key], candidate)
	}
	collapsed := make([]runnerHistoricalCycleCandidate, 0, len(keys))
	for _, key := range keys {
		family := families[key]
		bestScore := math.Inf(-1)
		for _, candidate := range family {
			bestScore = math.Max(bestScore, candidate.Score)
		}
		var best runnerHistoricalCycleCandidate
		hasBest := false
		if len(family) > 0 {
			best = family[0]
			hasBest = true
		}
		for _, candidate := range family {
			if candidate.Score < bestScore-runnerHistoricalCycleFamilyTolerance {
				continue
			}
			if compareRunnerHistoricalCycleCandidates(candidate, best, r) > 0 {
				best = candidate
			}
		}
		if hasBest {
			collapsed = append(collapsed, best)
		}
	}
	return collapsed
}

func compareRunnerHistoricalCycleCandidates(a, b runnerHistoricalCycleCandidate, r *ElliottWaveAnalysisRunner) int {
	if order := cmp.Compare(r.historicalCycleStructuralScore(a), r.historicalCycleStructuralScore(b)); order != 0 {
		return order
	}
	if order := cmp.Compare(a.Score, b.Score); order != 0 {
		return order
	}
	return cmp.Compare(a.startIndex(), b.startIndex())
}

func (r *ElliottWaveAnalysisRunner) pruneSubordinateHistoricalCycleCandidates(cycleCandidates []runnerHistoricalCycleCandidate) []runnerHistoricalCycleCandidate {
	if len(cycleCandidates) <= 1 {
		return slices.Clone(cycleCandidates)
	}
	retained := make([]runnerHistoricalCycleCandidate, 0, len(cycleCandidates))
	for i, candidate := range cycleCandidates {
		dominated := false
		for j, other := range cycleCandidates {
			if i == j {
				continue
			}
			if r.historicalCycleSpan(other) > r.historicalCycleSpan(candidate) &&
				other.Score >= candidate.Score-runnerHistoricalCycleFamilyTolerance &&
				(other.startIndex() == candidate.startIndex() || other.peakIndex() == candidate.peakIndex()) &&
				other.startIndex() <= candidate.startIndex() && other.endIndex() >= candidate.endIndex() {
				dominated = true
				break
			}
		}
		if !dominated {
			retained = append(retained, candidate)
		}
	}
	return slices.Clone(retained)
}

func (r *ElliottWaveAnalysisRunner) selectHistoricalCycleCandidates(cycleCandidates []runnerHistoricalCycleCandidate) []runnerHistoricalCycleCandidate {
	if len(cycleCandidates) == 0 {
		return []runnerHistoricalCycleCandidate{}
	}
	bestScores := make([]float64, len(cycleCandidates))
	take := make([]bool, len(cycleCandidates))
	previousCompatible := make([]int, len(cycleCandidates))
	for i := range previousCompatible {
		previousCompatible[i] = -1
	}
	for i := range cycleCandidates {
		for previous := i - 1; previous >= 0; previous-- {
			if cycleCandidates[previous].endIndex() <= cycleCandidates[i].startIndex() {
				previousCompatible[i] = previous
				break
			}
		}
	}
	for i := range cycleCandidates {
		include := cycleCandidates[i].Score
		if previousCompatible[i] >= 0 {
			include += bestScores[previousCompatible[i]]
		}
		exclude := math.Inf(-1)
		if i > 0 {
			exclude = bestScores[i-1]
		}
		if include >= exclude {
			bestScores[i], take[i] = include, true
		} else {
			bestScores[i] = exclude
		}
	}
	selected := make([]runnerHistoricalCycleCandidate, 0)
	for index := len(cycleCandidates) - 1; index >= 0; {
		if take[index] {
			selected = append(selected, cycleCandidates[index])
			index = previousCompatible[index]
		} else {
			index--
		}
	}
	slices.Reverse(selected)
	return slices.Clone(selected)
}

func (r *ElliottWaveAnalysisRunner) hasHistoricalCycleStartSupport(bullish runnerCanonicalLegCandidate, bearishCandidates []runnerCanonicalLegCandidate) bool {
	supportFloor := r.historicalCycleSupportFloor(bullish)
	for _, candidate := range bearishCandidates {
		if candidate.EndPivotIndex == bullish.StartPivotIndex && r.eligibleHistoricalSupport(candidate) && r.historicalLegSpan(candidate) >= supportFloor {
			return true
		}
	}
	return false
}

func (r *ElliottWaveAnalysisRunner) hasMeaningfulHistoricalCorrection(bullish, bearish runnerCanonicalLegCandidate) bool {
	return r.historicalLegSpan(bearish) >= r.historicalCycleSupportFloor(bullish)
}

func (r *ElliottWaveAnalysisRunner) hasHistoricalCycleRecoverySupport(bearish, bullish runnerCanonicalLegCandidate, bullishCandidates []runnerCanonicalLegCandidate, latestEnd int) bool {
	supportFloor := r.historicalCycleSupportFloor(bullish)
	explicitSupport := false
	for _, candidate := range bullishCandidates {
		if candidate.StartPivotIndex == bearish.EndPivotIndex && r.eligibleHistoricalSupport(candidate) && r.historicalLegSpan(candidate) >= supportFloor {
			explicitSupport = true
			break
		}
	}
	return explicitSupport || runtimeBoundaryHistoricalCycleEnd(bearish, latestEnd) && r.eligibleHistoricalSupport(bearish)
}

func runtimeBoundaryHistoricalCycleEnd(bearish runnerCanonicalLegCandidate, latestEnd int) bool {
	return bearish.EndPivotIndex == latestEnd
}

func (r *ElliottWaveAnalysisRunner) historicalCycleStructuralScore(candidate runnerHistoricalCycleCandidate) float64 {
	return candidate.BullishLeg.FitScore + candidate.BearishLeg.FitScore
}

func (r *ElliottWaveAnalysisRunner) historicalCycleSupportFloor(bullish runnerCanonicalLegCandidate) int {
	return int(math.Ceil(float64(r.historicalLegSpan(bullish)) * runnerHistoricalCycleMinGapRatio))
}

func (r *ElliottWaveAnalysisRunner) historicalCycleScore(bullish, bearish runnerCanonicalLegCandidate) float64 {
	spanBonus := float64(float64(r.historicalCanonicalCycleSpan(bullish, bearish)) * runnerHistoricalCycleSpanBonus)
	return float64(float64(bullish.FitScore+bearish.FitScore) + spanBonus)
}

func (r *ElliottWaveAnalysisRunner) historicalCycleSpan(candidate runnerHistoricalCycleCandidate) int {
	return candidate.endIndex() - candidate.startIndex()
}

func (r *ElliottWaveAnalysisRunner) historicalCanonicalCycleSpan(bullish, bearish runnerCanonicalLegCandidate) int {
	return bearish.EndPivotIndex - bullish.StartPivotIndex
}
