package elliottwave

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
	"github.com/shopspring/decimal"
)

const (
	calibrationMethod           = "centered_shrinkage_renormalized"
	calibrationProfile          = "wf-baseline-minute-f2-h2l2-max25-sw0__k1-200-65-320"
	calibrationBaseShrinkFactor = 0.72
	calibrationStrongBonus      = 0.08
	calibrationDirectionBonus   = 0.06
	calibrationWeakPenalty      = 0.06
	calibrationMinShrinkFactor  = 0.45
	calibrationMaxShrinkFactor  = 0.95
	calibrationEpsilon          = 1.0e-12
)

// SwingSnapshot 是参与当前分析的全部摆动统计快照。
type SwingSnapshot struct {
	Valid  bool
	Swings int
	High   float64
	Low    float64
}

// ChannelData 保存有效 Elliott 通道的上下界与算术中线。
type ChannelData struct {
	Valid  bool
	Upper  float64
	Lower  float64
	Median float64
}

// LatestAnalysis 保存评估索引上的阶段、比率、通道、汇合和失效结果。
type LatestAnalysis struct {
	Phase               ta.ElliottPhase
	ImpulseConfirmed    bool
	CorrectiveConfirmed bool
	RatioType           ta.ElliottRatioType
	RatioValue          float64
	Channel             *ChannelData
	ConfluenceScore     float64
	Confluent           bool
	Invalidation        bool
}

// ScenarioSummary 汇总情景集合的共识与阶段结论。
type ScenarioSummary struct {
	Summary         string
	StrongConsensus bool
	ConsensusPhase  ta.ElliottPhase
}

// ProbabilityCalibration 描述本次报告使用的滚动前推校准配置。
type ProbabilityCalibration struct {
	Profile      string
	Method       string
	ShrinkFactor float64
}

// OutlookGate 保存方向展望是否可发布及对应门限指标。
type OutlookGate struct {
	Eligible                 bool
	OutlookLabel             string
	Reason                   string
	TopScenarioProbability   float64
	CalibratedTopProbability float64
	TopTwoSpread             float64
	TopThreeSpread           float64
	StrongConsensus          bool
	DirectionalConsensus     bool
	TrendStrength            float64
}

// SwingData 是报告 JSON 中用于复原波浪标签的摆动字段。
type SwingData struct {
	FromIndex int
	ToIndex   int
	FromPrice float64
	ToPrice   float64
	IsRising  bool
}

// BaseCaseScenario 保存基础情景的完整信心分解、目标与摆动。
type BaseCaseScenario struct {
	CurrentPhase          ta.ElliottPhase
	Type                  ta.ScenarioType
	OverallConfidence     float64
	ScenarioProbability   float64
	CalibratedProbability float64
	ConfidenceLevel       string
	FibonacciScore        float64
	TimeScore             float64
	AlternationScore      float64
	ChannelScore          float64
	CompletenessScore     float64
	PrimaryReason         string
	WeakestFactor         string
	Direction             string
	InvalidationPrice     float64
	PrimaryTarget         float64
	Swings                []SwingData
}

// AlternativeScenario 保存替代情景的阶段、类型、信心与摆动。
type AlternativeScenario struct {
	CurrentPhase          ta.ElliottPhase
	Type                  ta.ScenarioType
	ConfidencePercent     float64
	ScenarioProbability   float64
	CalibratedProbability float64
	Swings                []SwingData
}

// AnalysisReport 是艾略特波浪分析的结构化报告。
type AnalysisReport struct {
	Degree                 ta.ElliottDegree
	EndIndex               int
	SwingSnapshot          SwingSnapshot
	LatestAnalysis         LatestAnalysis
	ScenarioSummary        ScenarioSummary
	TrendBias              ta.ElliottTrendBias
	ProbabilityCalibration ProbabilityCalibration
	OutlookGate            OutlookGate
	BaseCase               *BaseCaseScenario
	Alternatives           []AlternativeScenario
	BaseCaseChartImage     *string
	AlternativeChartImages []*string
}

// BuildAnalysisReport 从指标套件结果生成结构化报告。
// 当前不附带图表 PNG，后续可由图表工作流填入对应字段。
func BuildAnalysisReport(suite IndicatorSuiteAnalysis) AnalysisReport {
	metadata := suite.SwingMetadata
	snapshot := SwingSnapshot{
		Valid: metadata.IsValid(), Swings: metadata.Size(),
		High: safeDoubleValue(metadata.HighestPrice()), Low: safeDoubleValue(metadata.LowestPrice()),
	}
	var channel *ChannelData
	if suite.Channel.IsValid() {
		channel = &ChannelData{
			Valid: true, Upper: safeDoubleValue(suite.Channel.Upper), Lower: safeDoubleValue(suite.Channel.Lower),
			Median: safeDoubleValue(suite.Channel.Median),
		}
	}
	latest := LatestAnalysis{
		Phase: suite.Phase, ImpulseConfirmed: suite.ImpulseConfirmed, CorrectiveConfirmed: suite.CorrectiveConfirmed,
		RatioType: suite.Ratio.Type, RatioValue: safeDoubleValue(suite.Ratio.Value), Channel: channel,
		ConfluenceScore: safeDoubleValue(suite.ConfluenceScore), Confluent: suite.Confluent,
		Invalidation: suite.Invalidation,
	}
	summary := ScenarioSummary{
		Summary: suite.ScenarioSet.Summary(), StrongConsensus: suite.ScenarioSet.HasStrongConsensus(),
		ConsensusPhase: suite.ScenarioSet.Consensus(),
	}
	rawProbabilities := ComputeScenarioProbabilities(suite.ScenarioSet)
	calibrated, calibration := CalibrateScenarioProbabilities(rawProbabilities, summary, suite.TrendBias)
	outlook := EvaluateOutlookGate(rawProbabilities, calibrated, summary, suite.TrendBias)
	var baseCase *BaseCaseScenario
	if base, ok := suite.ScenarioSet.Base(); ok {
		built := baseCaseScenarioFrom(base, rawProbabilities[base.ID], calibrated[base.ID])
		baseCase = &built
	}
	alternatives := make([]AlternativeScenario, 0, suite.ScenarioSet.Size())
	for _, scenario := range suite.ScenarioSet.Alternatives() {
		alternatives = append(alternatives, alternativeScenarioFrom(scenario, rawProbabilities[scenario.ID], calibrated[scenario.ID]))
	}
	return AnalysisReport{
		Degree: suite.Degree, EndIndex: suite.EndIndex, SwingSnapshot: snapshot, LatestAnalysis: latest,
		ScenarioSummary: summary, TrendBias: suite.TrendBias, ProbabilityCalibration: calibration,
		OutlookGate: outlook, BaseCase: baseCase, Alternatives: alternatives, AlternativeChartImages: []*string{},
	}
}

// WithChartImages 返回附带指定图表编码的新报告，不修改原报告。
func (r AnalysisReport) WithChartImages(baseCase *string, alternatives []*string) AnalysisReport {
	r.BaseCaseChartImage = cloneStringPointer(baseCase)
	r.AlternativeChartImages = cloneStringPointers(alternatives)
	return r
}

func cloneStringPointer(value *string) *string {
	if value == nil {
		return nil
	}
	copyValue := *value
	return &copyValue
}

func cloneStringPointers(values []*string) []*string {
	if len(values) == 0 {
		return []*string{}
	}
	result := make([]*string, len(values))
	for i, value := range values {
		result[i] = cloneStringPointer(value)
	}
	return result
}

func safeDoubleValue(value num.Num) float64 {
	if value.IsNaN() {
		return math.NaN()
	}
	return value.Float64()
}

func safeScoreValue(value num.Num) float64 {
	if value.IsNaN() {
		return 0
	}
	return value.Float64()
}

func swingDataFrom(swing ta.ElliottSwing) SwingData {
	return SwingData{
		FromIndex: swing.FromIndex, ToIndex: swing.ToIndex,
		FromPrice: safeDoubleValue(swing.FromPrice), ToPrice: safeDoubleValue(swing.ToPrice),
		IsRising: swing.IsRising(),
	}
}

func swingsDataFrom(swings []ta.ElliottSwing) []SwingData {
	result := make([]SwingData, len(swings))
	for i, swing := range swings {
		result[i] = swingDataFrom(swing)
	}
	return result
}

func baseCaseScenarioFrom(scenario ta.ElliottScenario, rawProbability, calibratedProbability float64) BaseCaseScenario {
	confidence := scenario.Confidence
	level := "MEDIUM"
	if confidence.IsHighConfidence() {
		level = "HIGH"
	} else if confidence.IsLowConfidence() {
		level = "LOW"
	}
	direction := "BEARISH"
	if scenario.IsBullish() {
		direction = "BULLISH"
	}
	return BaseCaseScenario{
		CurrentPhase: scenario.CurrentPhase, Type: scenario.Type,
		OverallConfidence: confidence.AsPercentage(), ScenarioProbability: rawProbability,
		CalibratedProbability: calibratedProbability, ConfidenceLevel: level,
		FibonacciScore:    safeDoubleValue(confidence.FibonacciScore) * 100,
		TimeScore:         safeDoubleValue(confidence.TimeProportionScore) * 100,
		AlternationScore:  safeDoubleValue(confidence.AlternationScore) * 100,
		ChannelScore:      safeDoubleValue(confidence.ChannelScore) * 100,
		CompletenessScore: safeDoubleValue(confidence.CompletenessScore) * 100,
		PrimaryReason:     confidence.PrimaryReason, WeakestFactor: confidence.WeakestFactor(),
		Direction: direction, InvalidationPrice: safeDoubleValue(scenario.InvalidationPrice),
		PrimaryTarget: safeDoubleValue(scenario.PrimaryTarget), Swings: swingsDataFrom(scenario.Swings),
	}
}

func alternativeScenarioFrom(scenario ta.ElliottScenario, rawProbability, calibratedProbability float64) AlternativeScenario {
	return AlternativeScenario{
		CurrentPhase: scenario.CurrentPhase, Type: scenario.Type,
		ConfidencePercent: scenario.Confidence.AsPercentage(), ScenarioProbability: rawProbability,
		CalibratedProbability: calibratedProbability, Swings: swingsDataFrom(scenario.Swings),
	}
}

// ComputeScenarioProbabilities 按置信度对比度与共识重叠算法计算原始情景概率。
func ComputeScenarioProbabilities(scenarioSet ta.ElliottScenarioSet) map[string]float64 {
	scenarios := scenarioSet.All()
	if len(scenarios) == 0 {
		return map[string]float64{}
	}
	phaseCounts := make(map[ta.ElliottPhase]int)
	typeCounts := make(map[ta.ScenarioType]int)
	confidenceScores := make([]float64, len(scenarios))
	minConfidence, maxConfidence := math.Inf(1), math.Inf(-1)
	knownPhaseCount, knownTypeCount := 0, 0
	bullishCount, bearishCount, knownDirectionCount := 0, 0, 0
	for i, scenario := range scenarios {
		if scenario.CurrentPhase != ta.ElliottNone {
			phaseCounts[scenario.CurrentPhase]++
			knownPhaseCount++
		}
		if scenario.Type != ta.ScenarioUnknown {
			typeCounts[scenario.Type]++
			knownTypeCount++
		}
		if scenario.HasKnownDirection() {
			knownDirectionCount++
			if scenario.IsBullish() {
				bullishCount++
			} else {
				bearishCount++
			}
		}
		confidence := safeScoreValue(scenario.ConfidenceScore())
		confidenceScores[i] = confidence
		minConfidence = math.Min(minConfidence, confidence)
		maxConfidence = math.Max(maxConfidence, confidence)
	}

	exponent := confidenceContrastExponent(minConfidence, maxConfidence, len(scenarios))
	baseWeights := make([]float64, len(scenarios))
	totalConfidence := 0.0
	for i, confidence := range confidenceScores {
		contrasted := applyConfidenceContrast(confidence, exponent)
		baseWeights[i] = contrasted
		totalConfidence += contrasted
	}
	if totalConfidence > 0 {
		for i := range baseWeights {
			baseWeights[i] /= totalConfidence
		}
	} else {
		equalWeight := 1.0 / float64(len(scenarios))
		for i := range baseWeights {
			baseWeights[i] = equalWeight
		}
	}

	overlapScores := make([]float64, len(scenarios))
	overlapTotal := 0.0
	overlapCount := 0
	for i, scenario := range scenarios {
		overlapScore := overlapScoreForScenario(scenario, phaseCounts, knownPhaseCount, typeCounts,
			knownTypeCount, bullishCount, bearishCount, knownDirectionCount)
		overlapScores[i] = overlapScore
		if overlapScore > 0 {
			overlapTotal += overlapScore
			overlapCount++
		}
	}
	averageOverlap := 0.0
	if overlapCount > 0 {
		averageOverlap = overlapTotal / float64(overlapCount)
	}
	adjustedWeights := make([]float64, len(scenarios))
	adjustedTotal := 0.0
	for i, overlapScore := range overlapScores {
		multiplier := 1.0
		if overlapScore > 0 {
			multiplier += 0.4 * (overlapScore - averageOverlap)
		}
		adjustedWeights[i] = baseWeights[i] * multiplier
		adjustedTotal += adjustedWeights[i]
	}
	probabilities := make(map[string]float64, len(scenarios))
	if adjustedTotal <= 0 {
		fallback := 1.0 / float64(len(scenarios))
		for _, scenario := range scenarios {
			probabilities[scenario.ID] = fallback
		}
		return probabilities
	}
	for i, scenario := range scenarios {
		probabilities[scenario.ID] = adjustedWeights[i] / adjustedTotal
	}
	return probabilities
}

func confidenceContrastExponent(minConfidence, maxConfidence float64, scenarioCount int) float64 {
	if scenarioCount <= 1 {
		return 1
	}
	spread := maxConfidence - minConfidence
	if spread <= 0 {
		return 6
	}
	normalizedSpread := math.Min(1, spread/0.25)
	return 1.5 + (6-1.5)*(1-normalizedSpread)
}

func applyConfidenceContrast(confidence, exponent float64) float64 {
	if confidence <= 0 {
		return 0
	}
	if exponent <= 1 {
		return confidence
	}
	return math.Pow(confidence, exponent)
}

func overlapScoreForScenario(scenario ta.ElliottScenario, phaseCounts map[ta.ElliottPhase]int,
	knownPhaseCount int, typeCounts map[ta.ScenarioType]int, knownTypeCount int, bullishCount,
	bearishCount, knownDirectionCount int) float64 {
	weightedSum, weightTotal := 0.0, 0.0
	if scenario.CurrentPhase != ta.ElliottNone && knownPhaseCount > 0 {
		weightedSum += 0.5 * (float64(phaseCounts[scenario.CurrentPhase]) / float64(knownPhaseCount))
		weightTotal += 0.5
	}
	if scenario.Type != ta.ScenarioUnknown && knownTypeCount > 0 {
		weightedSum += 0.3 * (float64(typeCounts[scenario.Type]) / float64(knownTypeCount))
		weightTotal += 0.3
	}
	if scenario.HasKnownDirection() && knownDirectionCount > 0 {
		directionOverlap := float64(bearishCount) / float64(knownDirectionCount)
		if scenario.IsBullish() {
			directionOverlap = float64(bullishCount) / float64(knownDirectionCount)
		}
		weightedSum += 0.2 * directionOverlap
		weightTotal += 0.2
	}
	if weightTotal <= 0 {
		return 0
	}
	return weightedSum / weightTotal
}

func normalizeProbabilityMap(probabilities map[string]float64) map[string]float64 {
	if len(probabilities) == 0 {
		return map[string]float64{}
	}
	keys := make([]string, 0, len(probabilities))
	for key := range probabilities {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	finitePositive := make(map[string]float64, len(probabilities))
	order := make([]string, 0, len(probabilities))
	total := 0.0
	for _, key := range keys {
		raw := probabilities[key]
		if math.IsNaN(raw) || math.IsInf(raw, 0) {
			continue
		}
		sanitized := math.Max(0, raw)
		if sanitized <= 0 {
			continue
		}
		finitePositive[key] = sanitized
		order = append(order, key)
		total += sanitized
	}
	if len(finitePositive) == 0 || total <= calibrationEpsilon {
		return map[string]float64{}
	}
	normalized := make(map[string]float64, len(order))
	for _, key := range order {
		normalized[key] = finitePositive[key] / total
	}
	return normalized
}

// CalibrateScenarioProbabilities 对原始概率执行居中收缩并重新归一化。
func CalibrateScenarioProbabilities(rawProbabilities map[string]float64, summary ScenarioSummary,
	trendBias ta.ElliottTrendBias) (map[string]float64, ProbabilityCalibration) {
	calibration := func(shrink float64) ProbabilityCalibration {
		return ProbabilityCalibration{
			Profile: calibrationProfile + "|cfg=" + ta.ElliottWalkForwardBaselineConfig().ConfigHash(),
			Method:  calibrationMethod, ShrinkFactor: shrink,
		}
	}
	if len(rawProbabilities) == 0 {
		return map[string]float64{}, calibration(calibrationBaseShrinkFactor)
	}
	normalizedRaw := normalizeProbabilityMap(rawProbabilities)
	if len(normalizedRaw) == 0 {
		return map[string]float64{}, calibration(calibrationBaseShrinkFactor)
	}
	shrinkFactor := calibrationBaseShrinkFactor
	if summary.StrongConsensus {
		shrinkFactor += calibrationStrongBonus
	}
	if trendBias.Consensus {
		shrinkFactor += calibrationDirectionBonus
	}
	strength := trendBias.Strength()
	if trendBias.IsUnknown() || trendBias.IsNeutral() || math.IsNaN(strength) || math.IsInf(strength, 0) || strength < 0.15 {
		shrinkFactor -= calibrationWeakPenalty
	}
	shrinkFactor = math.Max(calibrationMinShrinkFactor, math.Min(calibrationMaxShrinkFactor, shrinkFactor))
	uniformPrior := 1.0 / float64(len(normalizedRaw))
	centered := make(map[string]float64, len(normalizedRaw))
	for key, raw := range normalizedRaw {
		calibrated := uniformPrior + shrinkFactor*(raw-uniformPrior)
		centered[key] = math.Max(calibrationEpsilon, calibrated)
	}
	return normalizeProbabilityMap(centered), calibration(shrinkFactor)
}

func finiteDescending(values []float64) []float64 {
	filtered := make([]float64, 0, len(values))
	for _, value := range values {
		if !math.IsNaN(value) && !math.IsInf(value, 0) {
			filtered = append(filtered, value)
		}
	}
	slices.Sort(filtered)
	slices.Reverse(filtered)
	return filtered
}

// EvaluateOutlookGate 按共识、概率、价差和趋势强度门限判断方向展望能否发布。
func EvaluateOutlookGate(rawProbabilities, calibratedProbabilities map[string]float64,
	summary ScenarioSummary, trendBias ta.ElliottTrendBias) OutlookGate {
	if len(rawProbabilities) == 0 {
		return OutlookGate{
			Eligible: false, OutlookLabel: "NEUTRAL", Reason: "No scenarios available",
			TopScenarioProbability: math.NaN(), CalibratedTopProbability: math.NaN(),
			TopTwoSpread: math.NaN(), TopThreeSpread: math.NaN(), TrendStrength: math.NaN(),
		}
	}
	rawValues := make([]float64, 0, len(rawProbabilities))
	for _, value := range rawProbabilities {
		rawValues = append(rawValues, value)
	}
	calibratedValues := make([]float64, 0, len(calibratedProbabilities))
	for _, value := range calibratedProbabilities {
		calibratedValues = append(calibratedValues, value)
	}
	rawSorted := finiteDescending(rawValues)
	calibratedSorted := finiteDescending(calibratedValues)
	if len(rawSorted) == 0 {
		return OutlookGate{
			Eligible: false, OutlookLabel: "NEUTRAL", Reason: "Scenario probabilities were not finite",
			TopScenarioProbability: math.NaN(), CalibratedTopProbability: math.NaN(),
			TopTwoSpread: math.NaN(), TopThreeSpread: math.NaN(), TrendStrength: math.NaN(),
		}
	}
	top := rawSorted[0]
	topTwoSpread := top
	if len(rawSorted) > 1 {
		topTwoSpread = top - rawSorted[1]
	}
	topThreeSpread := topTwoSpread
	if len(rawSorted) > 2 {
		topThreeSpread = top - rawSorted[2]
	}
	calibratedTop := math.NaN()
	if len(calibratedSorted) > 0 {
		calibratedTop = calibratedSorted[0]
	}
	strongConsensus := summary.StrongConsensus
	directionalConsensus := trendBias.Consensus
	knownTrend := !trendBias.IsUnknown() && !trendBias.IsNeutral()
	trendStrength := trendBias.Strength()
	strongTrend := !math.IsNaN(trendStrength) && !math.IsInf(trendStrength, 0) && trendStrength >= 0.15
	topProbabilityPass := top >= 0.30
	spreadPass := topTwoSpread >= 0.03 && topThreeSpread >= 0.08
	eligible := strongConsensus && directionalConsensus && knownTrend && strongTrend && topProbabilityPass && spreadPass
	label := "NEUTRAL"
	if eligible {
		label = trendBias.Direction.String()
	}
	reason := "Top scenarios are too close; low-conviction outlook"
	switch {
	case eligible:
		reason = "Directional outlook passed consensus and spread gates"
	case !strongConsensus:
		reason = "Strong scenario consensus not established"
	case !directionalConsensus || !knownTrend:
		reason = "Directional consensus is weak or trend is neutral"
	case !strongTrend:
		reason = "Trend strength is below baseline threshold"
	case !topProbabilityPass:
		reason = "Top scenario probability is below publication threshold"
	}
	return OutlookGate{
		Eligible: eligible, OutlookLabel: label, Reason: reason, TopScenarioProbability: top,
		CalibratedTopProbability: calibratedTop, TopTwoSpread: topTwoSpread, TopThreeSpread: topThreeSpread,
		StrongConsensus: strongConsensus, DirectionalConsensus: directionalConsensus, TrendStrength: trendStrength,
	}
}

func ratioTypeName(value ta.ElliottRatioType) string {
	switch value {
	case ta.ElliottRetracement:
		return "RETRACEMENT"
	case ta.ElliottExtension:
		return "EXTENSION"
	default:
		return "NONE"
	}
}

func roundProbability(value float64) *float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return nil
	}
	rounded := decimal.NewFromFloat(value).Round(3).InexactFloat64()
	return &rounded
}

func finitePointer(value float64) *float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return nil
	}
	copyValue := value
	return &copyValue
}

type swingSnapshotJSON struct {
	Valid  bool     `json:"valid"`
	Swings int      `json:"swings"`
	High   *float64 `json:"high"`
	Low    *float64 `json:"low"`
}

type channelDataJSON struct {
	Valid  bool     `json:"valid"`
	Upper  *float64 `json:"upper"`
	Lower  *float64 `json:"lower"`
	Median *float64 `json:"median"`
}

type latestAnalysisJSON struct {
	Phase               string           `json:"phase"`
	ImpulseConfirmed    bool             `json:"impulseConfirmed"`
	CorrectiveConfirmed bool             `json:"correctiveConfirmed"`
	RatioType           string           `json:"ratioType"`
	RatioValue          *float64         `json:"ratioValue"`
	Channel             *channelDataJSON `json:"channel"`
	ConfluenceScore     *float64         `json:"confluenceScore"`
	Confluent           bool             `json:"confluent"`
	Invalidation        bool             `json:"invalidation"`
}

type scenarioSummaryJSON struct {
	Summary         string `json:"summary"`
	StrongConsensus bool   `json:"strongConsensus"`
	ConsensusPhase  string `json:"consensusPhase"`
}

type trendBiasJSON struct {
	Direction     string   `json:"direction"`
	Score         *float64 `json:"score"`
	BullishWeight *float64 `json:"bullishWeight"`
	BearishWeight *float64 `json:"bearishWeight"`
	BullishCount  int      `json:"bullishCount"`
	BearishCount  int      `json:"bearishCount"`
	UnknownCount  int      `json:"unknownCount"`
	Consensus     bool     `json:"consensus"`
}

type probabilityCalibrationJSON struct {
	Profile      string   `json:"profile"`
	Method       string   `json:"method"`
	ShrinkFactor *float64 `json:"shrinkFactor"`
}

type outlookGateJSON struct {
	Eligible                 bool     `json:"eligible"`
	OutlookLabel             string   `json:"outlookLabel"`
	Reason                   string   `json:"reason"`
	TopScenarioProbability   *float64 `json:"topScenarioProbability"`
	CalibratedTopProbability *float64 `json:"calibratedTopProbability"`
	TopTwoSpread             *float64 `json:"topTwoSpread"`
	TopThreeSpread           *float64 `json:"topThreeSpread"`
	StrongConsensus          bool     `json:"strongConsensus"`
	DirectionalConsensus     bool     `json:"directionalConsensus"`
	TrendStrength            *float64 `json:"trendStrength"`
}

type swingDataJSON struct {
	FromIndex int      `json:"fromIndex"`
	ToIndex   int      `json:"toIndex"`
	FromPrice *float64 `json:"fromPrice"`
	ToPrice   *float64 `json:"toPrice"`
	IsRising  bool     `json:"isRising"`
}

type baseCaseScenarioJSON struct {
	CurrentPhase          string          `json:"currentPhase"`
	Type                  string          `json:"type"`
	OverallConfidence     *float64        `json:"overallConfidence"`
	ScenarioProbability   *float64        `json:"scenarioProbability"`
	CalibratedProbability *float64        `json:"calibratedProbability"`
	ConfidenceLevel       string          `json:"confidenceLevel"`
	FibonacciScore        *float64        `json:"fibonacciScore"`
	TimeScore             *float64        `json:"timeScore"`
	AlternationScore      *float64        `json:"alternationScore"`
	ChannelScore          *float64        `json:"channelScore"`
	CompletenessScore     *float64        `json:"completenessScore"`
	PrimaryReason         string          `json:"primaryReason"`
	WeakestFactor         string          `json:"weakestFactor"`
	Direction             string          `json:"direction"`
	InvalidationPrice     *float64        `json:"invalidationPrice"`
	PrimaryTarget         *float64        `json:"primaryTarget"`
	Swings                []swingDataJSON `json:"swings"`
}

type alternativeScenarioJSON struct {
	CurrentPhase          string          `json:"currentPhase"`
	Type                  string          `json:"type"`
	ConfidencePercent     *float64        `json:"confidencePercent"`
	ScenarioProbability   *float64        `json:"scenarioProbability"`
	CalibratedProbability *float64        `json:"calibratedProbability"`
	Swings                []swingDataJSON `json:"swings"`
}

type analysisReportCoreJSON struct {
	Degree                 string                     `json:"degree"`
	EndIndex               int                        `json:"endIndex"`
	SwingSnapshot          swingSnapshotJSON          `json:"swingSnapshot"`
	LatestAnalysis         latestAnalysisJSON         `json:"latestAnalysis"`
	ScenarioSummary        scenarioSummaryJSON        `json:"scenarioSummary"`
	TrendBias              trendBiasJSON              `json:"trendBias"`
	ProbabilityCalibration probabilityCalibrationJSON `json:"probabilityCalibration"`
	OutlookGate            outlookGateJSON            `json:"outlookGate"`
	BaseCase               *baseCaseScenarioJSON      `json:"baseCase"`
	Alternatives           []alternativeScenarioJSON  `json:"alternatives"`
}

type analysisReportWithChartsJSON struct {
	analysisReportCoreJSON
	BaseCaseChartImage     *string   `json:"baseCaseChartImage"`
	AlternativeChartImages []*string `json:"alternativeChartImages"`
}

func swingDataJSONFrom(values []SwingData) []swingDataJSON {
	result := make([]swingDataJSON, len(values))
	for i, value := range values {
		result[i] = swingDataJSON{
			FromIndex: value.FromIndex, ToIndex: value.ToIndex,
			FromPrice: finitePointer(value.FromPrice), ToPrice: finitePointer(value.ToPrice), IsRising: value.IsRising,
		}
	}
	return result
}

func reportCoreJSON(report AnalysisReport) analysisReportCoreJSON {
	var channel *channelDataJSON
	if report.LatestAnalysis.Channel != nil {
		value := report.LatestAnalysis.Channel
		channel = &channelDataJSON{
			Valid: value.Valid, Upper: finitePointer(value.Upper), Lower: finitePointer(value.Lower),
			Median: finitePointer(value.Median),
		}
	}
	var baseCase *baseCaseScenarioJSON
	if report.BaseCase != nil {
		value := report.BaseCase
		baseCase = &baseCaseScenarioJSON{
			CurrentPhase: value.CurrentPhase.String(), Type: value.Type.String(),
			OverallConfidence:     finitePointer(value.OverallConfidence),
			ScenarioProbability:   roundProbability(value.ScenarioProbability),
			CalibratedProbability: roundProbability(value.CalibratedProbability),
			ConfidenceLevel:       value.ConfidenceLevel, FibonacciScore: finitePointer(value.FibonacciScore),
			TimeScore: finitePointer(value.TimeScore), AlternationScore: finitePointer(value.AlternationScore),
			ChannelScore: finitePointer(value.ChannelScore), CompletenessScore: finitePointer(value.CompletenessScore),
			PrimaryReason: value.PrimaryReason, WeakestFactor: value.WeakestFactor, Direction: value.Direction,
			InvalidationPrice: finitePointer(value.InvalidationPrice), PrimaryTarget: finitePointer(value.PrimaryTarget),
			Swings: swingDataJSONFrom(value.Swings),
		}
	}
	alternatives := make([]alternativeScenarioJSON, len(report.Alternatives))
	for i, value := range report.Alternatives {
		alternatives[i] = alternativeScenarioJSON{
			CurrentPhase: value.CurrentPhase.String(), Type: value.Type.String(),
			ConfidencePercent:     finitePointer(value.ConfidencePercent),
			ScenarioProbability:   roundProbability(value.ScenarioProbability),
			CalibratedProbability: roundProbability(value.CalibratedProbability),
			Swings:                swingDataJSONFrom(value.Swings),
		}
	}
	trend := report.TrendBias
	return analysisReportCoreJSON{
		Degree: report.Degree.String(), EndIndex: report.EndIndex,
		SwingSnapshot: swingSnapshotJSON{
			Valid: report.SwingSnapshot.Valid, Swings: report.SwingSnapshot.Swings,
			High: finitePointer(report.SwingSnapshot.High), Low: finitePointer(report.SwingSnapshot.Low),
		},
		LatestAnalysis: latestAnalysisJSON{
			Phase: report.LatestAnalysis.Phase.String(), ImpulseConfirmed: report.LatestAnalysis.ImpulseConfirmed,
			CorrectiveConfirmed: report.LatestAnalysis.CorrectiveConfirmed,
			RatioType:           ratioTypeName(report.LatestAnalysis.RatioType),
			RatioValue:          finitePointer(report.LatestAnalysis.RatioValue), Channel: channel,
			ConfluenceScore: finitePointer(report.LatestAnalysis.ConfluenceScore),
			Confluent:       report.LatestAnalysis.Confluent, Invalidation: report.LatestAnalysis.Invalidation,
		},
		ScenarioSummary: scenarioSummaryJSON{
			Summary: report.ScenarioSummary.Summary, StrongConsensus: report.ScenarioSummary.StrongConsensus,
			ConsensusPhase: report.ScenarioSummary.ConsensusPhase.String(),
		},
		TrendBias: trendBiasJSON{
			Direction: trend.Direction.String(), Score: finitePointer(trend.Score),
			BullishWeight: finitePointer(trend.BullishWeight), BearishWeight: finitePointer(trend.BearishWeight),
			BullishCount: trend.BullishCount, BearishCount: trend.BearishCount, UnknownCount: trend.UnknownCount,
			Consensus: trend.Consensus,
		},
		ProbabilityCalibration: probabilityCalibrationJSON{
			Profile: report.ProbabilityCalibration.Profile, Method: report.ProbabilityCalibration.Method,
			ShrinkFactor: finitePointer(report.ProbabilityCalibration.ShrinkFactor),
		},
		OutlookGate: outlookGateJSON{
			Eligible: report.OutlookGate.Eligible, OutlookLabel: report.OutlookGate.OutlookLabel,
			Reason: report.OutlookGate.Reason, TopScenarioProbability: finitePointer(report.OutlookGate.TopScenarioProbability),
			CalibratedTopProbability: finitePointer(report.OutlookGate.CalibratedTopProbability),
			TopTwoSpread:             finitePointer(report.OutlookGate.TopTwoSpread),
			TopThreeSpread:           finitePointer(report.OutlookGate.TopThreeSpread),
			StrongConsensus:          report.OutlookGate.StrongConsensus,
			DirectionalConsensus:     report.OutlookGate.DirectionalConsensus,
			TrendStrength:            finitePointer(report.OutlookGate.TrendStrength),
		},
		BaseCase: baseCase, Alternatives: alternatives,
	}
}

// MarshalJSON 默认输出除图表外的全部报告字段。
func (r AnalysisReport) MarshalJSON() ([]byte, error) {
	return json.Marshal(reportCoreJSON(r))
}

// ToJSON 输出可选附带图表数据的格式化 JSON；图形为空时对应 null。
func (r AnalysisReport) ToJSON(includeChartData bool) (string, error) {
	var data []byte
	var err error
	if includeChartData {
		data, err = json.Marshal(analysisReportWithChartsJSON{
			analysisReportCoreJSON: reportCoreJSON(r),
			BaseCaseChartImage:     r.BaseCaseChartImage,
			AlternativeChartImages: nonNilStringPointers(r.AlternativeChartImages),
		})
	} else {
		data, err = json.Marshal(reportCoreJSON(r))
	}
	if err != nil {
		return "", err
	}
	var buffer bytes.Buffer
	if err := json.Indent(&buffer, data, "", "  "); err != nil {
		return "", err
	}
	return buffer.String(), nil
}

func nonNilStringPointers(values []*string) []*string {
	if len(values) == 0 {
		return []*string{}
	}
	return cloneStringPointers(values)
}
