package ta

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/biuware/ta4go/num"
)

// ElliottWaveAnalysisResult 保存多级别分析快照及交叉级别重排后的基础情景。
type ElliottWaveAnalysisResult struct {
	BaseDegree          ElliottDegree
	Analyses            []ElliottDegreeAnalysis
	RankedBaseScenarios []ElliottBaseScenarioAssessment
	Notes               []string
}

func NewElliottWaveAnalysisResult(baseDegree ElliottDegree, analyses []ElliottDegreeAnalysis, ranked []ElliottBaseScenarioAssessment, notes []string) (ElliottWaveAnalysisResult, error) {
	if baseDegree > ElliottSubMinuette {
		return ElliottWaveAnalysisResult{}, errors.New("Elliott 分析结果基础级别无效")
	}
	return ElliottWaveAnalysisResult{
		BaseDegree: baseDegree, Analyses: slices.Clone(analyses), RankedBaseScenarios: slices.Clone(ranked), Notes: slices.Clone(notes),
	}, nil
}

func (r ElliottWaveAnalysisResult) RecommendedScenario() (ElliottBaseScenarioAssessment, bool) {
	if len(r.RankedBaseScenarios) == 0 {
		return ElliottBaseScenarioAssessment{}, false
	}
	return r.RankedBaseScenarios[0], true
}

func (r ElliottWaveAnalysisResult) RecommendedBaseScenario() (ElliottScenario, bool) {
	assessment, ok := r.RecommendedScenario()
	if !ok {
		return ElliottScenario{}, false
	}
	return assessment.Scenario, true
}

func (r ElliottWaveAnalysisResult) AnalysisFor(degree ElliottDegree) (ElliottDegreeAnalysis, bool) {
	if degree > ElliottSubMinuette {
		panic("Elliott 级别无效")
	}
	for _, analysis := range r.Analyses {
		if analysis.Degree == degree {
			return analysis, true
		}
	}
	return ElliottDegreeAnalysis{}, false
}

func (r ElliottWaveAnalysisResult) RankedBaseScenariosForSpan(startIndex, endIndex int) ([]ElliottBaseScenarioAssessment, error) {
	if startIndex < 0 {
		return nil, errors.New("起始索引不能为负")
	}
	if endIndex < startIndex {
		return nil, errors.New("结束索引不能小于起始索引")
	}
	if len(r.RankedBaseScenarios) == 0 {
		return []ElliottBaseScenarioAssessment{}, nil
	}
	ranked := slices.Clone(r.RankedBaseScenarios)
	slices.SortStableFunc(ranked, func(a, b ElliottBaseScenarioAssessment) int {
		aScore, bScore := elliottAnchorSpanScore(a.Scenario, startIndex, endIndex), elliottAnchorSpanScore(b.Scenario, startIndex, endIndex)
		if order := compareDoubleDescending(aScore, bScore); order != 0 {
			return order
		}
		if order := compareDoubleDescending(a.CompositeScore, b.CompositeScore); order != 0 {
			return order
		}
		return strings.Compare(a.Scenario.ID, b.Scenario.ID)
	})
	return ranked, nil
}

func (r ElliottWaveAnalysisResult) RankedBaseScenariosForSpanTemplate(startIndex, endIndex int, scenarioType *ScenarioType, terminalPhase ElliottPhase, waveCount int, bullishDirection *bool, maxAnchorDriftBars int) ([]ElliottBaseScenarioAssessment, error) {
	if startIndex < 0 {
		return nil, errors.New("起始索引不能为负")
	}
	if endIndex < startIndex {
		return nil, errors.New("结束索引不能小于起始索引")
	}
	if terminalPhase > ElliottCorrectiveC {
		return nil, errors.New("终端阶段无效")
	}
	if waveCount <= 0 {
		return nil, errors.New("浪数必须为正")
	}
	if maxAnchorDriftBars < 0 {
		return nil, errors.New("最大锚点漂移不能为负")
	}
	if len(r.RankedBaseScenarios) == 0 {
		return []ElliottBaseScenarioAssessment{}, nil
	}
	filtered := make([]ElliottBaseScenarioAssessment, 0, len(r.RankedBaseScenarios))
	for _, assessment := range r.RankedBaseScenarios {
		if elliottMatchesScenarioTemplate(assessment.Scenario, scenarioType, terminalPhase, waveCount, bullishDirection) {
			filtered = append(filtered, assessment)
		}
	}
	slices.SortStableFunc(filtered, func(a, b ElliottBaseScenarioAssessment) int {
		aScore := elliottAnchorTemplateScore(a.Scenario, startIndex, endIndex, maxAnchorDriftBars)
		bScore := elliottAnchorTemplateScore(b.Scenario, startIndex, endIndex, maxAnchorDriftBars)
		if order := compareDoubleDescending(aScore, bScore); order != 0 {
			return order
		}
		if order := compareDoubleDescending(a.CompositeScore, b.CompositeScore); order != 0 {
			return order
		}
		if order := compareDoubleDescending(a.ConfidenceScore, b.ConfidenceScore); order != 0 {
			return order
		}
		return strings.Compare(a.Scenario.ID, b.Scenario.ID)
	})
	return filtered, nil
}

func (r ElliottWaveAnalysisResult) RecommendedBaseScenarioForSpan(startIndex, endIndex int, scenarioType *ScenarioType, terminalPhase ElliottPhase, waveCount int, bullishDirection *bool, maxAnchorDriftBars int) (ElliottBaseScenarioAssessment, bool, error) {
	ranked, err := r.RankedBaseScenariosForSpanTemplate(startIndex, endIndex, scenarioType, terminalPhase, waveCount, bullishDirection, maxAnchorDriftBars)
	if err != nil || len(ranked) == 0 {
		return ElliottBaseScenarioAssessment{}, false, err
	}
	return ranked[0], true, nil
}

func (r ElliottWaveAnalysisResult) RankedBaseScenariosForWindow(series *Series, startIndex, endIndex int, scenarioType *ScenarioType, terminalPhase ElliottPhase, waveCount int, bullishDirection *bool, maxAnchorDriftBars int) ([]ElliottWindowScenarioAssessment, error) {
	if series == nil || series.Len() == 0 {
		return nil, errors.New("行情不能为空")
	}
	if startIndex < 0 {
		return nil, errors.New("起始索引不能小于行情起点")
	}
	if endIndex >= series.Len() {
		return nil, errors.New("结束索引不能超过行情终点")
	}
	base, err := r.RankedBaseScenariosForSpanTemplate(startIndex, endIndex, scenarioType, terminalPhase, waveCount, bullishDirection, maxAnchorDriftBars)
	if err != nil {
		return nil, err
	}
	windows := make([]ElliottWindowScenarioAssessment, 0, len(base))
	for _, assessment := range base {
		window := elliottToWindowAssessment(series, assessment, startIndex, endIndex, maxAnchorDriftBars)
		if window.WindowFitScore > 0 {
			windows = append(windows, window)
		}
	}
	slices.SortStableFunc(windows, func(a, b ElliottWindowScenarioAssessment) int {
		if order := compareDoubleDescending(a.WindowFitScore, b.WindowFitScore); order != 0 {
			return order
		}
		if order := compareDoubleDescending(a.CompositeScore(), b.CompositeScore()); order != 0 {
			return order
		}
		if order := compareDoubleDescending(a.ConfidenceScore(), b.ConfidenceScore()); order != 0 {
			return order
		}
		return strings.Compare(a.Scenario().ID, b.Scenario().ID)
	})
	return windows, nil
}

func (r ElliottWaveAnalysisResult) RecommendedBaseScenarioForWindow(series *Series, startIndex, endIndex int, scenarioType *ScenarioType, terminalPhase ElliottPhase, waveCount int, bullishDirection *bool, maxAnchorDriftBars int) (ElliottWindowScenarioAssessment, bool, error) {
	windows, err := r.RankedBaseScenariosForWindow(series, startIndex, endIndex, scenarioType, terminalPhase, waveCount, bullishDirection, maxAnchorDriftBars)
	if err != nil || len(windows) == 0 {
		return ElliottWindowScenarioAssessment{}, false, err
	}
	return windows[0], true, nil
}

func (r ElliottWaveAnalysisResult) RecommendedAcceptedOrFallbackBaseScenarioForWindow(series *Series, startIndex, endIndex int, scenarioType *ScenarioType, terminalPhase ElliottPhase, waveCount int, bullishDirection *bool, maxAnchorDriftBars int, minimumFitScore, minimumRuleScore, minimumStartAlignment, minimumEndAlignment float64) (ElliottWindowScenarioAssessment, bool, error) {
	windows, err := r.RankedBaseScenariosForWindow(series, startIndex, endIndex, scenarioType, terminalPhase, waveCount, bullishDirection, maxAnchorDriftBars)
	if err != nil {
		return ElliottWindowScenarioAssessment{}, false, err
	}
	var bestFallback ElliottWindowScenarioAssessment
	hasFallback := false
	for _, assessment := range windows {
		if assessment.PassesAnchoredWindowAcceptance(startIndex, endIndex, minimumFitScore, minimumRuleScore, minimumStartAlignment, minimumEndAlignment, maxAnchorDriftBars) {
			return assessment, true, nil
		}
		if !hasFallback || elliottPrefersFallbackAssessment(assessment, bestFallback) {
			bestFallback, hasFallback = assessment, true
		}
	}
	return bestFallback, hasFallback, nil
}

func compareDoubleDescending(a, b float64) int {
	if math.IsNaN(a) && math.IsNaN(b) {
		return 0
	}
	if math.IsNaN(a) {
		return 1
	}
	if math.IsNaN(b) {
		return -1
	}
	return cmp.Compare(b, a)
}

func elliottAnchorSpanScore(scenario ElliottScenario, startIndex, endIndex int) float64 {
	if len(scenario.Swings) == 0 {
		return 0
	}
	actualStart, actualEnd := scenario.Swings[0].FromIndex, scenario.Swings[len(scenario.Swings)-1].ToIndex
	span := math.Max(1, float64(endIndex-startIndex))
	startAlignment := 1 - math.Min(1, math.Abs(float64(actualStart-startIndex))/span)
	endAlignment := 1 - math.Min(1, math.Abs(float64(actualEnd-endIndex))/span)
	return float64(startAlignment+endAlignment) / 2
}

func elliottMatchesScenarioTemplate(scenario ElliottScenario, scenarioType *ScenarioType, terminalPhase ElliottPhase, waveCount int, bullishDirection *bool) bool {
	if scenarioType != nil && scenario.Type != *scenarioType {
		return false
	}
	if scenario.CurrentPhase != terminalPhase || scenario.WaveCount() != waveCount {
		return false
	}
	if bullishDirection == nil {
		return true
	}
	return scenario.HasKnownDirection() && scenario.IsBullish() == *bullishDirection
}

func elliottAnchorTemplateScore(scenario ElliottScenario, startIndex, endIndex, maxAnchorDriftBars int) float64 {
	if len(scenario.Swings) == 0 {
		return 0
	}
	actualStart, actualEnd := scenario.Swings[0].FromIndex, scenario.Swings[len(scenario.Swings)-1].ToIndex
	spanAlignment := elliottAnchorSpanScore(scenario, startIndex, endIndex)
	driftScale := math.Max(1, float64(maxAnchorDriftBars))
	startDrift := 1 - math.Min(1, math.Abs(float64(actualStart-startIndex))/driftScale)
	endDrift := 1 - math.Min(1, math.Abs(float64(actualEnd-endIndex))/driftScale)
	completion := 0.5
	if scenario.ExpectsCompletion() {
		completion = 1
	}
	return float64(float64(float64(spanAlignment+startDrift)+endDrift)+completion) / 4
}

func elliottToWindowAssessment(series *Series, assessment ElliottBaseScenarioAssessment, startIndex, endIndex, maxAnchorDriftBars int) ElliottWindowScenarioAssessment {
	scenario := assessment.Scenario
	anchorFit := elliottAnchorTemplateScore(scenario, startIndex, endIndex, maxAnchorDriftBars)
	progression := elliottAlternatingProgressionScore(scenario)
	dominance := elliottPivotDominanceScore(series, scenario)
	anchorWeighted := float64(.45 * anchorFit)
	dominanceWeighted := float64(.35 * dominance)
	progressionWeighted := float64(.20 * progression)
	windowFit := math.Max(0, math.Min(1, float64(float64(anchorWeighted+dominanceWeighted)+progressionWeighted)))
	return ElliottWindowScenarioAssessment{
		BaseAssessment: assessment, WindowFitScore: windowFit, AnchorFitScore: anchorFit,
		PivotDominanceScore: dominance, ProgressionScore: progression,
	}
}

func elliottAlternatingProgressionScore(scenario ElliottScenario) float64 {
	if len(scenario.Swings) == 0 {
		return 0
	}
	for i := 1; i < len(scenario.Swings); i++ {
		previous, current := scenario.Swings[i-1], scenario.Swings[i]
		if previous.ToIndex != current.FromIndex || !previous.ToPrice.Equal(current.FromPrice) || previous.IsRising() == current.IsRising() {
			return 0
		}
	}
	return 1
}

func elliottPivotDominanceScore(series *Series, scenario ElliottScenario) float64 {
	if series == nil || len(scenario.Swings) == 0 {
		return 0
	}
	pivotIndices := make([]int, 0, len(scenario.Swings)+1)
	highPivots := make([]bool, 0, len(scenario.Swings)+1)
	pivotIndices = append(pivotIndices, scenario.Swings[0].FromIndex)
	highPivots = append(highPivots, !scenario.Swings[0].IsRising())
	for i := 1; i < len(scenario.Swings); i++ {
		previous, current := scenario.Swings[i-1], scenario.Swings[i]
		if previous.IsRising() == current.IsRising() || previous.ToIndex != current.FromIndex {
			return 0
		}
		pivotIndices = append(pivotIndices, previous.ToIndex)
		highPivots = append(highPivots, previous.IsRising())
	}
	pivotIndices = append(pivotIndices, scenario.Swings[len(scenario.Swings)-1].ToIndex)
	highPivots = append(highPivots, scenario.Swings[len(scenario.Swings)-1].IsRising())
	total := 0.0
	for pointIndex, pivotIndex := range pivotIndices {
		if pivotIndex < 0 || pivotIndex >= series.Len() {
			return 0
		}
		spanStart, spanEnd := pivotIndices[0], pivotIndices[len(pivotIndices)-1]
		if pointIndex > 0 {
			spanStart = pivotIndices[pointIndex-1]
		}
		if pointIndex < len(pivotIndices)-1 {
			spanEnd = pivotIndices[pointIndex+1]
		}
		pivotPrice, spanExtreme := 0.0, 0.0
		if highPivots[pointIndex] {
			pivotPrice = series.Bar(pivotIndex).High.Float64()
			spanExtreme = elliottHighestHigh(series, spanStart, spanEnd)
		} else {
			pivotPrice = series.Bar(pivotIndex).Low.Float64()
			spanExtreme = elliottLowestLow(series, spanStart, spanEnd)
		}
		spanRange := math.Max(1e-9, elliottSegmentRange(series, spanStart, spanEnd))
		total += math.Max(0, math.Min(1, 1-math.Abs(spanExtreme-pivotPrice)/spanRange))
	}
	return total / float64(len(pivotIndices))
}

func elliottSegmentRange(series *Series, startIndex, endIndex int) float64 {
	return math.Max(1e-9, elliottHighestHigh(series, startIndex, endIndex)-elliottLowestLow(series, startIndex, endIndex))
}

func elliottHighestHigh(series *Series, startIndex, endIndex int) float64 {
	fromIndex := max(0, min(startIndex, endIndex))
	toIndex := min(series.Len()-1, max(startIndex, endIndex))
	highest := math.Inf(-1)
	for i := fromIndex; i <= toIndex; i++ {
		highest = math.Max(highest, series.Bar(i).High.Float64())
	}
	return highest
}

func elliottLowestLow(series *Series, startIndex, endIndex int) float64 {
	fromIndex := max(0, min(startIndex, endIndex))
	toIndex := min(series.Len()-1, max(startIndex, endIndex))
	lowest := math.Inf(1)
	for i := fromIndex; i <= toIndex; i++ {
		lowest = math.Min(lowest, series.Bar(i).Low.Float64())
	}
	return lowest
}

func elliottAverage(values ...float64) float64 {
	if len(values) == 0 {
		return 0
	}
	total := 0.0
	for _, value := range values {
		total += value
	}
	return float64(total) / float64(len(values))
}

func elliottPrefersFallbackAssessment(candidate, currentBest ElliottWindowScenarioAssessment) bool {
	candidateFit, currentFit := candidate.FitScore(), currentBest.FitScore()
	if candidateFit != currentFit {
		return candidateFit > currentFit
	}
	return strings.Compare(candidate.Scenario().ID, currentBest.Scenario().ID) < 0
}

func elliottSafeConfidenceScore(value float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	return math.Max(0, math.Min(1, value))
}

func elliottSafeConfidenceNum(value num.Num) float64 {
	if value.IsNaN() {
		return 0
	}
	return elliottSafeConfidenceScore(value.Float64())
}

func elliottAlignmentScore(actualIndex, expectedIndex int, totalSpan float64) float64 {
	return 1 - math.Min(1, math.Abs(float64(actualIndex-expectedIndex))/math.Max(1, totalSpan))
}

func elliottScenarioSpacingScore(scenario ElliottScenario) float64 {
	if len(scenario.Swings) == 0 {
		return 0
	}
	pivotIndices := make([]int, 0, len(scenario.Swings)+1)
	pivotIndices = append(pivotIndices, scenario.Swings[0].FromIndex)
	for _, swing := range scenario.Swings {
		pivotIndices = append(pivotIndices, swing.ToIndex)
	}
	shortestSpacing, totalSpacing := math.Inf(1), 0.0
	for i := 1; i < len(pivotIndices); i++ {
		spacing := pivotIndices[i] - pivotIndices[i-1]
		if spacing <= 0 {
			return 0
		}
		shortestSpacing = math.Min(shortestSpacing, float64(spacing))
		totalSpacing += float64(spacing)
	}
	averageSpacing := totalSpacing / float64(max(1, len(pivotIndices)-1))
	return math.Max(0, math.Min(1, shortestSpacing/math.Max(1, averageSpacing)))
}

func validateElliottUnitScore(field string, score float64) error {
	if math.IsNaN(score) || math.IsInf(score, 0) || score < 0 || score > 1 {
		return fmt.Errorf("%s 必须位于 [0.0, 1.0]", field)
	}
	return nil
}

func mustElliottUnitScore(field string, score float64) {
	if err := validateElliottUnitScore(field, score); err != nil {
		panic(err)
	}
}

// ElliottDegreeAnalysis 保存单级别分析及其行情元数据。
type ElliottDegreeAnalysis struct {
	Degree          ElliottDegree
	Index           int
	BarCount        int
	BarDuration     time.Duration
	HistoryFitScore float64
	Analysis        ElliottAnalysisResult
}

func NewElliottDegreeAnalysis(degree ElliottDegree, index, barCount int, barDuration time.Duration, historyFitScore float64, analysis ElliottAnalysisResult) (ElliottDegreeAnalysis, error) {
	if degree > ElliottSubMinuette {
		return ElliottDegreeAnalysis{}, errors.New("单级别分析级别无效")
	}
	if barCount < 0 {
		return ElliottDegreeAnalysis{}, errors.New("K 线数量不能为负")
	}
	if err := validateElliottUnitScore("historyFitScore", historyFitScore); err != nil {
		return ElliottDegreeAnalysis{}, err
	}
	return ElliottDegreeAnalysis{Degree: degree, Index: index, BarCount: barCount, BarDuration: barDuration, HistoryFitScore: historyFitScore, Analysis: analysis}, nil
}

// ElliottBaseScenarioAssessment 保存基础级别情景的跨级别排名评分。
type ElliottBaseScenarioAssessment struct {
	Scenario          ElliottScenario
	ConfidenceScore   float64
	CrossDegreeScore  float64
	CompositeScore    float64
	SupportingMatches []ElliottSupportingScenarioMatch
	Diagnostics       ElliottAnalysisDiagnostics
}

func NewElliottBaseScenarioAssessment(scenario ElliottScenario, confidenceScore, crossDegreeScore, compositeScore float64, matches []ElliottSupportingScenarioMatch) (ElliottBaseScenarioAssessment, error) {
	return NewElliottBaseScenarioAssessmentWithDiagnostics(scenario, confidenceScore, crossDegreeScore, compositeScore, matches, EmptyElliottAnalysisDiagnostics())
}

func NewElliottBaseScenarioAssessmentWithDiagnostics(scenario ElliottScenario, confidenceScore, crossDegreeScore, compositeScore float64, matches []ElliottSupportingScenarioMatch, diagnostics ElliottAnalysisDiagnostics) (ElliottBaseScenarioAssessment, error) {
	for name, score := range map[string]float64{"confidenceScore": confidenceScore, "crossDegreeScore": crossDegreeScore, "compositeScore": compositeScore} {
		if err := validateElliottUnitScore(name, score); err != nil {
			return ElliottBaseScenarioAssessment{}, err
		}
	}
	return ElliottBaseScenarioAssessment{
		Scenario: scenario, ConfidenceScore: confidenceScore, CrossDegreeScore: crossDegreeScore, CompositeScore: compositeScore,
		SupportingMatches: slices.Clone(matches), Diagnostics: diagnostics,
	}, nil
}

// ElliottWindowScenarioAssessment 在基础评估上附加锚定窗口拟合明细。
type ElliottWindowScenarioAssessment struct {
	BaseAssessment      ElliottBaseScenarioAssessment
	WindowFitScore      float64
	AnchorFitScore      float64
	PivotDominanceScore float64
	ProgressionScore    float64
}

func NewElliottWindowScenarioAssessment(base ElliottBaseScenarioAssessment, windowFit, anchorFit, pivotDominance, progression float64) (ElliottWindowScenarioAssessment, error) {
	for name, score := range map[string]float64{"windowFitScore": windowFit, "anchorFitScore": anchorFit, "pivotDominanceScore": pivotDominance, "progressionScore": progression} {
		if err := validateElliottUnitScore(name, score); err != nil {
			return ElliottWindowScenarioAssessment{}, err
		}
	}
	return ElliottWindowScenarioAssessment{BaseAssessment: base, WindowFitScore: windowFit, AnchorFitScore: anchorFit, PivotDominanceScore: pivotDominance, ProgressionScore: progression}, nil
}

func (w ElliottWindowScenarioAssessment) Scenario() ElliottScenario { return w.BaseAssessment.Scenario }
func (w ElliottWindowScenarioAssessment) ConfidenceScore() float64 {
	return w.BaseAssessment.ConfidenceScore
}
func (w ElliottWindowScenarioAssessment) CrossDegreeScore() float64 {
	return w.BaseAssessment.CrossDegreeScore
}
func (w ElliottWindowScenarioAssessment) CompositeScore() float64 {
	return w.BaseAssessment.CompositeScore
}

func (w ElliottWindowScenarioAssessment) StructureScore() float64 {
	confidence := w.Scenario().Confidence
	return elliottAverage(
		elliottSafeConfidenceNum(confidence.FibonacciScore), elliottSafeConfidenceNum(confidence.TimeProportionScore),
		elliottSafeConfidenceNum(confidence.CompletenessScore), w.AnchorFitScore, w.PivotDominanceScore,
	)
}

func (w ElliottWindowScenarioAssessment) RuleScore() float64 {
	confidence := w.Scenario().Confidence
	return elliottAverage(elliottSafeConfidenceNum(confidence.AlternationScore), elliottSafeConfidenceNum(confidence.ChannelScore), w.ProgressionScore)
}

func (w ElliottWindowScenarioAssessment) SpacingScore() float64 {
	return elliottAverage(elliottScenarioSpacingScore(w.Scenario()), w.AnchorFitScore, w.PivotDominanceScore)
}

func (w ElliottWindowScenarioAssessment) StrengthScore() float64 {
	return elliottAverage(w.ConfidenceScore(), w.CrossDegreeScore(), w.CompositeScore(), elliottSafeConfidenceNum(w.Scenario().Confidence.CompletenessScore))
}

func (w ElliottWindowScenarioAssessment) FitScore() float64 {
	return elliottAverage(w.CompositeScore(), w.StrengthScore(), w.WindowFitScore)
}

func (w ElliottWindowScenarioAssessment) StartAlignmentScore(startIndex, endIndex int) float64 {
	if len(w.Scenario().Swings) == 0 {
		return 0
	}
	span := math.Max(1, float64(endIndex-startIndex))
	return elliottAlignmentScore(w.Scenario().Swings[0].FromIndex, startIndex, span)
}

func (w ElliottWindowScenarioAssessment) EndAlignmentScore(startIndex, endIndex int) float64 {
	if len(w.Scenario().Swings) == 0 {
		return 0
	}
	span := math.Max(1, float64(endIndex-startIndex))
	return elliottAlignmentScore(w.Scenario().Swings[len(w.Scenario().Swings)-1].ToIndex, endIndex, span)
}

func (w ElliottWindowScenarioAssessment) PassesAnchoredWindowAcceptance(startIndex, endIndex int, minimumFitScore, minimumRuleScore, minimumStartAlignment, minimumEndAlignment float64, maxAnchorDriftBars int) bool {
	mustElliottUnitScore("minimumFitScore", minimumFitScore)
	mustElliottUnitScore("minimumRuleScore", minimumRuleScore)
	mustElliottUnitScore("minimumStartAlignment", minimumStartAlignment)
	mustElliottUnitScore("minimumEndAlignment", minimumEndAlignment)
	if maxAnchorDriftBars < 0 || len(w.Scenario().Swings) == 0 {
		return false
	}
	startGap := absInt(w.Scenario().Swings[0].FromIndex - startIndex)
	endGap := absInt(w.Scenario().Swings[len(w.Scenario().Swings)-1].ToIndex - endIndex)
	return w.FitScore() >= minimumFitScore && w.RuleScore() >= minimumRuleScore &&
		w.StartAlignmentScore(startIndex, endIndex) >= minimumStartAlignment &&
		w.EndAlignmentScore(startIndex, endIndex) >= minimumEndAlignment && startGap <= maxAnchorDriftBars && endGap <= maxAnchorDriftBars
}

// ElliottHistoricalLegAssessment 是规范结构搜索选定的已完成历史交易段。
type ElliottHistoricalLegAssessment struct {
	StartIndex, EndIndex int
	Bullish              bool
	Assessment           ElliottWindowScenarioAssessment
	Accepted             bool
}

func NewElliottHistoricalLegAssessment(startIndex, endIndex int, bullish bool, assessment ElliottWindowScenarioAssessment, accepted bool) (ElliottHistoricalLegAssessment, error) {
	if endIndex <= startIndex {
		return ElliottHistoricalLegAssessment{}, errors.New("历史段结束索引必须大于起始索引")
	}
	return ElliottHistoricalLegAssessment{StartIndex: startIndex, EndIndex: endIndex, Bullish: bullish, Assessment: assessment, Accepted: accepted}, nil
}

func (l ElliottHistoricalLegAssessment) Scenario() ElliottScenario { return l.Assessment.Scenario() }
func (l ElliottHistoricalLegAssessment) FitScore() float64         { return l.Assessment.FitScore() }

// ElliottHistoricalCycleAssessment 是一个看涨加看跌的已完成宏观周期。
type ElliottHistoricalCycleAssessment struct {
	BullishLeg, BearishLeg ElliottHistoricalLegAssessment
}

func NewElliottHistoricalCycleAssessment(bullishLeg, bearishLeg ElliottHistoricalLegAssessment) (ElliottHistoricalCycleAssessment, error) {
	if !bullishLeg.Bullish {
		return ElliottHistoricalCycleAssessment{}, errors.New("看涨周期段必须为看涨")
	}
	if bearishLeg.Bullish {
		return ElliottHistoricalCycleAssessment{}, errors.New("看跌周期段必须为看跌")
	}
	return ElliottHistoricalCycleAssessment{BullishLeg: bullishLeg, BearishLeg: bearishLeg}, nil
}

// ElliottHistoricalStructureAssessment 汇集历史腿与宏观周期。
type ElliottHistoricalStructureAssessment struct {
	Legs   []ElliottHistoricalLegAssessment
	Cycles []ElliottHistoricalCycleAssessment
}

// ElliottCurrentPhaseAssessment 是开放窗口下当前阶段的核心拟合结果。
type ElliottCurrentPhaseAssessment struct {
	Scenario               ElliottScenario
	CurrentPhase           ElliottPhase
	FitScore               float64
	StartPrice             num.Num
	CountLabel             string
	InvalidationPrice      num.Num
	PhaseInvalidationPrice num.Num
}

func NewElliottCurrentPhaseAssessment(scenario ElliottScenario, currentPhase ElliottPhase, fitScore float64, startPrice num.Num, countLabel string, invalidationPrice, phaseInvalidationPrice num.Num) (ElliottCurrentPhaseAssessment, error) {
	if currentPhase > ElliottCorrectiveC {
		return ElliottCurrentPhaseAssessment{}, errors.New("当前阶段无效")
	}
	if err := validateElliottUnitScore("fitScore", fitScore); err != nil {
		return ElliottCurrentPhaseAssessment{}, err
	}
	return ElliottCurrentPhaseAssessment{
		Scenario: scenario, CurrentPhase: currentPhase, FitScore: fitScore, StartPrice: startPrice,
		CountLabel: countLabel, InvalidationPrice: invalidationPrice, PhaseInvalidationPrice: phaseInvalidationPrice,
	}, nil
}

func (a ElliottCurrentPhaseAssessment) CompareTo(other ElliottCurrentPhaseAssessment) int {
	return compareDoubleDescending(a.FitScore, other.FitScore)
}

// ElliottCurrentCycleCandidate 是按起始锚点评分的当前周期候选。
type ElliottCurrentCycleCandidate struct {
	StartIndex              int
	StartPrice              num.Num
	Fit                     ElliottCurrentPhaseAssessment
	AnchorScore, TotalScore float64
	Rationale               string
}

func NewElliottCurrentCycleCandidate(startIndex int, startPrice num.Num, fit ElliottCurrentPhaseAssessment, anchorScore, totalScore float64, rationale string) (ElliottCurrentCycleCandidate, error) {
	if err := validateElliottUnitScore("anchorScore", anchorScore); err != nil {
		return ElliottCurrentCycleCandidate{}, err
	}
	if err := validateElliottUnitScore("totalScore", totalScore); err != nil {
		return ElliottCurrentCycleCandidate{}, err
	}
	return ElliottCurrentCycleCandidate{StartIndex: startIndex, StartPrice: startPrice, Fit: fit, AnchorScore: anchorScore, TotalScore: totalScore, Rationale: rationale}, nil
}

func (c ElliottCurrentCycleCandidate) CompareTo(other ElliottCurrentCycleCandidate) int {
	if order := compareDoubleDescending(c.TotalScore, other.TotalScore); order != 0 {
		return order
	}
	if order := c.Fit.CompareTo(other.Fit); order != 0 {
		return order
	}
	return cmp.Compare(c.StartIndex, other.StartIndex)
}

// ElliottCurrentCycleAssessment 保存开放窗口当前周期候选及主备拟合。
type ElliottCurrentCycleAssessment struct {
	StartIndex int
	Primary    *ElliottCurrentPhaseAssessment
	Alternate  *ElliottCurrentPhaseAssessment
	Candidates []ElliottCurrentCycleCandidate
}

func (a ElliottCurrentCycleAssessment) DistinctCandidates(maxCandidates int) []ElliottCurrentCycleCandidate {
	if len(a.Candidates) == 0 || maxCandidates <= 0 {
		return []ElliottCurrentCycleCandidate{}
	}
	selected := make([]ElliottCurrentCycleCandidate, 0, min(maxCandidates, len(a.Candidates)))
	seen := map[string]bool{}
	for _, candidate := range a.Candidates {
		id := candidate.Fit.Scenario.ID
		if seen[id] {
			continue
		}
		seen[id] = true
		selected = append(selected, candidate)
		if len(selected) == maxCandidates {
			break
		}
	}
	return selected
}

// ElliottSupportingScenarioMatch 保存交叉级别最佳支持快照。
type ElliottSupportingScenarioMatch struct {
	Degree                                 ElliottDegree
	ScenarioID                             string
	ScenarioConfidence, CompatibilityScore float64
	WeightedCompatibility, HistoryFitScore float64
}

func NewElliottSupportingScenarioMatch(degree ElliottDegree, scenarioID string, scenarioConfidence, compatibilityScore, weightedCompatibility, historyFitScore float64) (ElliottSupportingScenarioMatch, error) {
	if degree > ElliottSubMinuette {
		return ElliottSupportingScenarioMatch{}, errors.New("支持情景级别无效")
	}
	for name, score := range map[string]float64{
		"scenarioConfidence": scenarioConfidence, "compatibilityScore": compatibilityScore,
		"weightedCompatibility": weightedCompatibility, "historyFitScore": historyFitScore,
	} {
		if err := validateElliottUnitScore(name, score); err != nil {
			return ElliottSupportingScenarioMatch{}, err
		}
	}
	return ElliottSupportingScenarioMatch{
		Degree: degree, ScenarioID: scenarioID, ScenarioConfidence: scenarioConfidence,
		CompatibilityScore: compatibilityScore, WeightedCompatibility: weightedCompatibility, HistoryFitScore: historyFitScore,
	}, nil
}
