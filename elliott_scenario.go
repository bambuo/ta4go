package ta

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/biuware/ta4go/num"
)

// ScenarioType 对 Elliott 波浪结构模式进行分类。
type ScenarioType uint8

const (
	ScenarioImpulse ScenarioType = iota
	ScenarioCorrectiveZigzag
	ScenarioCorrectiveFlat
	ScenarioCorrectiveTriangle
	ScenarioCorrectiveComplex
	ScenarioUnknown
)

func (t ScenarioType) IsImpulse() bool { return t == ScenarioImpulse }
func (t ScenarioType) IsCorrective() bool {
	return t == ScenarioCorrectiveZigzag || t == ScenarioCorrectiveFlat ||
		t == ScenarioCorrectiveTriangle || t == ScenarioCorrectiveComplex
}
func (t ScenarioType) ExpectedWaveCount() int {
	switch t {
	case ScenarioImpulse, ScenarioCorrectiveTriangle:
		return 5
	case ScenarioCorrectiveZigzag, ScenarioCorrectiveFlat:
		return 3
	default:
		return 0
	}
}

func (t ScenarioType) String() string {
	switch t {
	case ScenarioImpulse:
		return "IMPULSE"
	case ScenarioCorrectiveZigzag:
		return "CORRECTIVE_ZIGZAG"
	case ScenarioCorrectiveFlat:
		return "CORRECTIVE_FLAT"
	case ScenarioCorrectiveTriangle:
		return "CORRECTIVE_TRIANGLE"
	case ScenarioCorrectiveComplex:
		return "CORRECTIVE_COMPLEX"
	case ScenarioUnknown:
		return "UNKNOWN"
	default:
		return "UNKNOWN"
	}
}

// PatternSet 保存一组启用的 Elliott 情景类型。
type PatternSet struct{ mask uint8 }

const allScenarioTypesMask uint8 = 1<<(ScenarioUnknown+1) - 1

// AllPatterns 启用全部情景类型。
func AllPatterns() PatternSet { return PatternSet{mask: allScenarioTypesMask} }

// PatternsOf 仅启用指定情景类型，忽略重复值和越界值。
func PatternsOf(types ...ScenarioType) PatternSet {
	var set PatternSet
	for _, typ := range types {
		if typ <= ScenarioUnknown {
			set.mask |= 1 << typ
		}
	}
	return set
}

// PatternsWithout 启用除指定类型之外的全部模式。
func PatternsWithout(types ...ScenarioType) PatternSet {
	set := AllPatterns()
	for _, typ := range types {
		if typ <= ScenarioUnknown {
			set.mask &^= 1 << typ
		}
	}
	return set
}

func (p PatternSet) Allows(typ ScenarioType) bool {
	return typ <= ScenarioUnknown && p.mask&(1<<typ) != 0
}

// EnabledTypes 按声明顺序返回启用的情景类型副本。
func (p PatternSet) EnabledTypes() []ScenarioType {
	types := make([]ScenarioType, 0, 6)
	for typ := ScenarioImpulse; typ <= ScenarioUnknown; typ++ {
		if p.Allows(typ) {
			types = append(types, typ)
		}
	}
	return types
}

const (
	ElliottHighConfidenceThreshold = 0.7
	ElliottLowConfidenceThreshold  = 0.3
)

// ElliottConfidence 保存 Elliott 情景的综合置信度及五个分项评分。
type ElliottConfidence struct {
	Overall, FibonacciScore, TimeProportionScore, AlternationScore, ChannelScore, CompletenessScore num.Num
	PrimaryReason                                                                                   string
}

// ZeroElliottConfidence 返回全零置信度，用于无效或不可计算的结构。
func ZeroElliottConfidence(prototype num.Num) ElliottConfidence {
	zero := prototype.FromFloat(0)
	return ElliottConfidence{zero, zero, zero, zero, zero, zero, "No valid structure"}
}

func (c ElliottConfidence) IsHighConfidence() bool {
	return c.IsAboveThreshold(ElliottHighConfidenceThreshold)
}

// IsLowConfidence 在置信度为 NaN 时阈值判断不成立，因此无效置信度也会被视为低置信度。
func (c ElliottConfidence) IsLowConfidence() bool {
	return !c.IsAboveThreshold(ElliottLowConfidenceThreshold)
}

func (c ElliottConfidence) IsAboveThreshold(threshold float64) bool {
	if c.Overall.IsNaN() {
		return false
	}
	limit := c.Overall.FromFloat(threshold)
	return c.Overall.Equal(limit) || limit.Less(c.Overall)
}

func (c ElliottConfidence) IsValid() bool { return !c.Overall.IsNaN() }

func (c ElliottConfidence) AsPercentage() float64 {
	if !c.IsValid() {
		return math.NaN()
	}
	return c.Overall.Mul(c.Overall.FromFloat(100)).Float64()
}

// WeakestFactor 返回最具限制性的最低评分因素名称。
func (c ElliottConfidence) WeakestFactor() string {
	if !c.IsValid() {
		return "Invalid confidence"
	}
	weakest := c.FibonacciScore
	factor := "Fibonacci proximity"
	if safeElliottCompare(c.TimeProportionScore, weakest) < 0 {
		weakest = c.TimeProportionScore
		factor = "Time proportions"
	}
	if safeElliottCompare(c.AlternationScore, weakest) < 0 {
		weakest = c.AlternationScore
		factor = "Wave alternation"
	}
	if safeElliottCompare(c.ChannelScore, weakest) < 0 {
		weakest = c.ChannelScore
		factor = "Channel adherence"
	}
	if safeElliottCompare(c.CompletenessScore, weakest) < 0 {
		factor = "Structure completeness"
	}
	return factor
}

func safeElliottCompare(a, b num.Num) int {
	if a.IsNaN() {
		return -1
	}
	if b.IsNaN() {
		return 1
	}
	if a.Equal(b) {
		return 0
	}
	if a.Less(b) {
		return -1
	}
	return 1
}

// ElliottScenarioConfig 提供构造不可变 Elliott 情景所需的字段。
type ElliottScenarioConfig struct {
	ID                string
	CurrentPhase      ElliottPhase
	Swings            []ElliottSwing
	Confidence        ElliottConfidence
	Degree            ElliottDegree
	InvalidationPrice num.Num
	PrimaryTarget     num.Num
	FibonacciTargets  []num.Num
	Type              ScenarioType
	StartIndex        int
	BullishDirection  *bool
}

// ElliottScenario 表示一种 Elliott 波浪解读及其置信度、失效价和目标。
type ElliottScenario struct {
	ID                string
	CurrentPhase      ElliottPhase
	Swings            []ElliottSwing
	Confidence        ElliottConfidence
	Degree            ElliottDegree
	InvalidationPrice num.Num
	PrimaryTarget     num.Num
	FibonacciTargets  []num.Num
	Type              ScenarioType
	StartIndex        int
	BullishDirection  *bool
}

// NewElliottScenario 校验并复制输入数据。存在摆动时，首个摆动的方向覆盖显式方向。
func NewElliottScenario(config ElliottScenarioConfig) (ElliottScenario, error) {
	if config.ID == "" {
		return ElliottScenario{}, elliottError("Elliott 情景标识不能为空")
	}
	if config.CurrentPhase > ElliottCorrectiveC {
		return ElliottScenario{}, elliottError("Elliott 情景阶段无效")
	}
	if config.Type > ScenarioUnknown {
		return ElliottScenario{}, elliottError("Elliott 情景类型无效")
	}
	if config.Degree > ElliottSubMinuette {
		return ElliottScenario{}, elliottError("Elliott 情景级别无效")
	}
	scenario := ElliottScenario{
		ID: config.ID, CurrentPhase: config.CurrentPhase, Swings: cloneElliottSwings(config.Swings),
		Confidence: config.Confidence, Degree: config.Degree, InvalidationPrice: config.InvalidationPrice,
		PrimaryTarget: config.PrimaryTarget, FibonacciTargets: cloneNums(config.FibonacciTargets),
		Type: config.Type, StartIndex: config.StartIndex,
	}
	if len(scenario.Swings) > 0 {
		direction := scenario.Swings[0].IsRising()
		scenario.BullishDirection = &direction
	} else if config.BullishDirection != nil {
		direction := *config.BullishDirection
		scenario.BullishDirection = &direction
	}
	return scenario, nil
}

func cloneNums(values []num.Num) []num.Num {
	if len(values) == 0 {
		return []num.Num{}
	}
	return slices.Clone(values)
}

func (s ElliottScenario) IsHighConfidence() bool   { return s.Confidence.IsHighConfidence() }
func (s ElliottScenario) IsLowConfidence() bool    { return s.Confidence.IsLowConfidence() }
func (s ElliottScenario) ConfidenceScore() num.Num { return s.Confidence.Overall }
func (s ElliottScenario) WaveCount() int           { return len(s.Swings) }
func (s ElliottScenario) ExpectsCompletion() bool {
	return s.CurrentPhase == ElliottWave5 || s.CurrentPhase == ElliottCorrectiveC
}

func (s ElliottScenario) direction() (bool, bool) {
	if len(s.Swings) > 0 {
		return s.Swings[0].IsRising(), true
	}
	if s.BullishDirection != nil {
		return *s.BullishDirection, true
	}
	return false, false
}

func (s ElliottScenario) HasKnownDirection() bool {
	_, known := s.direction()
	return known
}

// IsBullish 返回情景是否为看涨结构；方向未知时 panic。
func (s ElliottScenario) IsBullish() bool {
	direction, known := s.direction()
	if !known {
		panic("无法确定方向：情景不含摆动且未设置显式方向")
	}
	return direction
}

func (s ElliottScenario) IsBearish() bool { return !s.IsBullish() }

// IsInvalidatedBy 判断价格是否穿过情景的失效价。
func (s ElliottScenario) IsInvalidatedBy(price num.Num) bool {
	if s.InvalidationPrice.IsNaN() || price.IsNaN() {
		return false
	}
	direction, known := s.direction()
	if !known {
		panic("无法评估失效：情景不含摆动且未设置显式方向")
	}
	if direction {
		return price.Less(s.InvalidationPrice)
	}
	return s.InvalidationPrice.Less(price)
}

// ElliottTrendDirection 表示情景集合的综合趋势方向。
type ElliottTrendDirection uint8

const (
	ElliottBullish ElliottTrendDirection = iota
	ElliottBearish
	ElliottNeutral
	ElliottTrendUnknown
)

func (d ElliottTrendDirection) String() string {
	switch d {
	case ElliottBullish:
		return "BULLISH"
	case ElliottBearish:
		return "BEARISH"
	case ElliottNeutral:
		return "NEUTRAL"
	case ElliottTrendUnknown:
		return "UNKNOWN"
	default:
		return "UNKNOWN"
	}
}

const ElliottDefaultNeutralThreshold = 0.15

// ElliottTrendBias 保存看涨与看跌情景的置信度加权方向偏好。
type ElliottTrendBias struct {
	Direction                                ElliottTrendDirection
	Score, BullishWeight, BearishWeight      float64
	BullishCount, BearishCount, UnknownCount int
	Consensus                                bool
}

func (b ElliottTrendBias) IsBullish() bool { return b.Direction == ElliottBullish }
func (b ElliottTrendBias) IsBearish() bool { return b.Direction == ElliottBearish }
func (b ElliottTrendBias) IsNeutral() bool { return b.Direction == ElliottNeutral }
func (b ElliottTrendBias) IsUnknown() bool { return b.Direction == ElliottTrendUnknown }
func (b ElliottTrendBias) Strength() float64 {
	if math.IsNaN(b.Score) {
		return math.NaN()
	}
	return math.Abs(b.Score)
}
func (b ElliottTrendBias) TotalScenarios() int {
	return b.BullishCount + b.BearishCount + b.UnknownCount
}
func (b ElliottTrendBias) KnownDirectionCount() int { return b.BullishCount + b.BearishCount }

// UnknownElliottTrendBias 返回无法计算方向时的未知偏差。
func UnknownElliottTrendBias() ElliottTrendBias {
	return ElliottTrendBias{Direction: ElliottTrendUnknown, Score: math.NaN()}
}

// ElliottTrendBiasFromScenarios 使用默认中性阈值聚合情景。
func ElliottTrendBiasFromScenarios(scenarios []ElliottScenario) ElliottTrendBias {
	return ElliottTrendBiasFromScenariosWithThreshold(scenarios, ElliottDefaultNeutralThreshold)
}

// ElliottTrendBiasFromScenariosWithThreshold 使用自定义中性阈值聚合情景。
func ElliottTrendBiasFromScenariosWithThreshold(scenarios []ElliottScenario, neutralThreshold float64) ElliottTrendBias {
	if len(scenarios) == 0 {
		return UnknownElliottTrendBias()
	}
	var bullishWeight, bearishWeight float64
	bullishCount, bearishCount, unknownCount := 0, 0, 0
	hasConsensusDirection, consensusDirection, consensusBroken := false, false, false
	for _, scenario := range scenarios {
		direction, known := scenario.direction()
		if scenario.IsHighConfidence() && known && !consensusBroken {
			if !hasConsensusDirection {
				hasConsensusDirection, consensusDirection = true, direction
			} else if consensusDirection != direction {
				consensusBroken, hasConsensusDirection = true, false
			}
		}
		if !known {
			unknownCount++
			continue
		}
		confidence := scenario.ConfidenceScore()
		if confidence.IsNaN() {
			unknownCount++
			continue
		}
		weight := confidence.Float64()
		if math.IsNaN(weight) || math.IsInf(weight, 0) {
			unknownCount++
			continue
		}
		if direction {
			bullishWeight += weight
			bullishCount++
		} else {
			bearishWeight += weight
			bearishCount++
		}
	}
	totalWeight := bullishWeight + bearishWeight
	if totalWeight <= 0 {
		return UnknownElliottTrendBias()
	}
	score := (bullishWeight - bearishWeight) / totalWeight
	direction := ElliottTrendUnknown
	switch {
	case math.IsNaN(score) || math.IsInf(score, 0):
	case math.Abs(score) < neutralThreshold:
		direction = ElliottNeutral
	case score > 0:
		direction = ElliottBullish
	default:
		direction = ElliottBearish
	}
	consensus := hasConsensusDirection && !consensusBroken
	return ElliottTrendBias{
		Direction: direction, Score: score, BullishWeight: bullishWeight, BearishWeight: bearishWeight,
		BullishCount: bullishCount, BearishCount: bearishCount, UnknownCount: unknownCount, Consensus: consensus,
	}
}

// ElliottScenarioSet 保存按置信度降序排列的不可变情景集合。
type ElliottScenarioSet struct {
	scenarios []ElliottScenario
	barIndex  int
}

func EmptyElliottScenarioSet(barIndex int) ElliottScenarioSet {
	return ElliottScenarioSet{scenarios: []ElliottScenario{}, barIndex: barIndex}
}

func elliottScenarioConfidenceCompare(a, b ElliottScenario) int {
	aScore, bScore := a.ConfidenceScore(), b.ConfidenceScore()
	aMissing, bMissing := aScore.IsNaN(), bScore.IsNaN()
	if aMissing || bMissing {
		if aMissing == bMissing {
			return 0
		}
		if aMissing {
			return 1
		}
		return -1
	}
	if aScore.Equal(bScore) {
		return 0
	}
	if aScore.Less(bScore) {
		return 1
	}
	return -1
}

// NewElliottScenarioSet 复制并按置信度降序稳定排序情景，NaN 分数排在最后。
func NewElliottScenarioSet(scenarios []ElliottScenario, barIndex int) ElliottScenarioSet {
	if len(scenarios) == 0 {
		return EmptyElliottScenarioSet(barIndex)
	}
	sorted := slices.Clone(scenarios)
	slices.SortStableFunc(sorted, elliottScenarioConfidenceCompare)
	return ElliottScenarioSet{scenarios: sorted, barIndex: barIndex}
}

func (s ElliottScenarioSet) BarIndex() int { return s.barIndex }
func (s ElliottScenarioSet) Size() int     { return len(s.scenarios) }
func (s ElliottScenarioSet) IsEmpty() bool { return len(s.scenarios) == 0 }

func (s ElliottScenarioSet) Base() (ElliottScenario, bool) {
	if len(s.scenarios) == 0 {
		return ElliottScenario{}, false
	}
	return s.scenarios[0], true
}

func (s ElliottScenarioSet) Alternatives() []ElliottScenario {
	if len(s.scenarios) <= 1 {
		return []ElliottScenario{}
	}
	return slices.Clone(s.scenarios[1:])
}

func (s ElliottScenarioSet) All() []ElliottScenario {
	if len(s.scenarios) == 0 {
		return []ElliottScenario{}
	}
	return slices.Clone(s.scenarios)
}

func (s ElliottScenarioSet) ByPhase(phase ElliottPhase) ElliottScenarioSet {
	filtered := make([]ElliottScenario, 0, len(s.scenarios))
	for _, scenario := range s.scenarios {
		if scenario.CurrentPhase == phase {
			filtered = append(filtered, scenario)
		}
	}
	return ElliottScenarioSet{scenarios: filtered, barIndex: s.barIndex}
}

func (s ElliottScenarioSet) ByType(typ ScenarioType) ElliottScenarioSet {
	filtered := make([]ElliottScenario, 0, len(s.scenarios))
	for _, scenario := range s.scenarios {
		if scenario.Type == typ {
			filtered = append(filtered, scenario)
		}
	}
	return ElliottScenarioSet{scenarios: filtered, barIndex: s.barIndex}
}

func (s ElliottScenarioSet) HighConfidenceCount() int {
	count := 0
	for _, scenario := range s.scenarios {
		if scenario.IsHighConfidence() {
			count++
		}
	}
	return count
}

func (s ElliottScenarioSet) LowConfidenceCount() int {
	count := 0
	for _, scenario := range s.scenarios {
		if scenario.IsLowConfidence() {
			count++
		}
	}
	return count
}

func (s ElliottScenarioSet) Consensus() ElliottPhase {
	consensus := ElliottNone
	found := false
	for _, scenario := range s.scenarios {
		if !scenario.IsHighConfidence() {
			continue
		}
		if !found {
			consensus, found = scenario.CurrentPhase, true
		} else if consensus != scenario.CurrentPhase {
			return ElliottNone
		}
	}
	if !found {
		return ElliottNone
	}
	return consensus
}

func (s ElliottScenarioSet) TrendBias() ElliottTrendBias {
	return ElliottTrendBiasFromScenarios(s.scenarios)
}

func (s ElliottScenarioSet) TrendBiasWithThreshold(neutralThreshold float64) ElliottTrendBias {
	return ElliottTrendBiasFromScenariosWithThreshold(s.scenarios, neutralThreshold)
}

func (s ElliottScenarioSet) ConfidenceSpread() float64 {
	if len(s.scenarios) < 2 {
		return 0
	}
	base, secondary := s.scenarios[0].ConfidenceScore(), s.scenarios[1].ConfidenceScore()
	if base.IsNaN() || secondary.IsNaN() {
		return 0
	}
	return base.Sub(secondary).Abs().Float64()
}

func (s ElliottScenarioSet) HasStrongConsensus() bool {
	highCount := s.HighConfidenceCount()
	if highCount == 0 {
		return false
	}
	if highCount == 1 {
		return true
	}
	return s.ConfidenceSpread() >= 0.3
}

func (s ElliottScenarioSet) InvalidatedBy(price num.Num) []ElliottScenario {
	if price.IsNaN() {
		return []ElliottScenario{}
	}
	invalidated := make([]ElliottScenario, 0)
	for _, scenario := range s.scenarios {
		if scenario.HasKnownDirection() && scenario.IsInvalidatedBy(price) {
			invalidated = append(invalidated, scenario)
		}
	}
	return invalidated
}

func (s ElliottScenarioSet) ValidAt(price num.Num) ElliottScenarioSet {
	if price.IsNaN() {
		return s
	}
	valid := make([]ElliottScenario, 0, len(s.scenarios))
	for _, scenario := range s.scenarios {
		if !scenario.HasKnownDirection() || !scenario.IsInvalidatedBy(price) {
			valid = append(valid, scenario)
		}
	}
	return ElliottScenarioSet{scenarios: valid, barIndex: s.barIndex}
}

func (s ElliottScenarioSet) Summary() string {
	if len(s.scenarios) == 0 {
		return "No scenarios"
	}
	var out strings.Builder
	fmt.Fprintf(&out, "%d scenario(s): ", len(s.scenarios))
	base := s.scenarios[0]
	fmt.Fprintf(&out, "Base case=%s (%.1f%%)", base.CurrentPhase, base.Confidence.AsPercentage())
	if len(s.scenarios) > 1 {
		fmt.Fprintf(&out, ", %d alternative(s)", len(s.scenarios)-1)
	}
	if phase := s.Consensus(); phase != ElliottNone {
		fmt.Fprintf(&out, ", consensus=%s", phase)
	}
	return out.String()
}

// ElliottScenarioComparator 提供情景差异、共同失效价及共识指标。
type ElliottScenarioComparator struct{ prototype num.Num }

func NewElliottScenarioComparator(prototype num.Num) *ElliottScenarioComparator {
	return &ElliottScenarioComparator{prototype: prototype}
}

func (c *ElliottScenarioComparator) DivergenceScore(first, second *ElliottScenario) num.Num {
	if first == nil || second == nil {
		return c.prototype.FromFloat(1)
	}
	score := 0.0
	if first.CurrentPhase != second.CurrentPhase {
		score += 0.2
		if first.CurrentPhase.IsImpulse() != second.CurrentPhase.IsImpulse() {
			score += 0.2
		}
	}
	if first.HasKnownDirection() && second.HasKnownDirection() {
		if first.IsBullish() != second.IsBullish() {
			score += 0.3
		}
	} else {
		score += 0.15
	}
	if first.Type != second.Type {
		score += 0.15
		if first.Type.IsImpulse() != second.Type.IsImpulse() {
			score += 0.15
		}
	}
	return c.prototype.FromFloat(min(1.0, score))
}

func (c *ElliottScenarioComparator) SharedInvalidation(scenarios []*ElliottScenario) num.Num {
	if len(scenarios) == 0 {
		return num.NaN()
	}
	hasShared, sharedDirection := false, false
	var shared num.Num
	for _, scenario := range scenarios {
		if scenario == nil || scenario.InvalidationPrice.IsNaN() || !scenario.HasKnownDirection() {
			continue
		}
		bullish := scenario.IsBullish()
		if !hasShared {
			hasShared, sharedDirection, shared = true, bullish, scenario.InvalidationPrice
		} else if sharedDirection != bullish {
			return num.NaN()
		} else if bullish {
			shared = shared.Min(scenario.InvalidationPrice)
		} else {
			shared = shared.Max(scenario.InvalidationPrice)
		}
	}
	if !hasShared {
		return num.NaN()
	}
	return shared
}

func (c *ElliottScenarioComparator) ConsensusPhase(scenarios []*ElliottScenario) ElliottPhase {
	consensus, found := ElliottNone, false
	for _, scenario := range scenarios {
		if scenario == nil || !scenario.IsHighConfidence() {
			continue
		}
		if !found {
			consensus, found = scenario.CurrentPhase, true
		} else if consensus != scenario.CurrentPhase {
			return ElliottNone
		}
	}
	if !found {
		return ElliottNone
	}
	return consensus
}

func (c *ElliottScenarioComparator) AverageConfidence(scenarios []*ElliottScenario) num.Num {
	total := c.prototype.FromFloat(0)
	count := 0
	for _, scenario := range scenarios {
		if scenario == nil {
			continue
		}
		confidence := scenario.ConfidenceScore()
		if !confidence.IsNaN() {
			total = total.Add(confidence)
			count++
		}
	}
	if count == 0 {
		return c.prototype.FromFloat(0)
	}
	return total.Div(c.prototype.FromFloat(float64(count)))
}

func (c *ElliottScenarioComparator) HasDirectionalConsensus(scenarios []*ElliottScenario) bool {
	hasConsensus, consensus := false, false
	for _, scenario := range scenarios {
		if scenario == nil || !scenario.IsHighConfidence() || !scenario.HasKnownDirection() {
			continue
		}
		bullish := scenario.IsBullish()
		if !hasConsensus {
			hasConsensus, consensus = true, bullish
		} else if consensus != bullish {
			return false
		}
	}
	return hasConsensus
}

func (c *ElliottScenarioComparator) CommonTargetRange(scenarios []*ElliottScenario) []num.Num {
	hasTarget := false
	var minTarget, maxTarget num.Num
	for _, scenario := range scenarios {
		if scenario == nil || scenario.PrimaryTarget.IsNaN() {
			continue
		}
		if !hasTarget {
			minTarget, maxTarget, hasTarget = scenario.PrimaryTarget, scenario.PrimaryTarget, true
		} else {
			minTarget = minTarget.Min(scenario.PrimaryTarget)
			maxTarget = maxTarget.Max(scenario.PrimaryTarget)
		}
	}
	if !hasTarget {
		return []num.Num{}
	}
	return []num.Num{minTarget, maxTarget}
}

func (c *ElliottScenarioComparator) CompareSummary(first, second *ElliottScenario) string {
	if first == nil || second == nil {
		return "Cannot compare null scenarios"
	}
	var out strings.Builder
	out.WriteString("Scenario comparison:\n")
	fmt.Fprintf(&out, "  %s: %s (%.1f%%)\n", first.ID, first.CurrentPhase, first.Confidence.AsPercentage())
	fmt.Fprintf(&out, "  %s: %s (%.1f%%)\n", second.ID, second.CurrentPhase, second.Confidence.AsPercentage())
	fmt.Fprintf(&out, "  Divergence: %.1f%%\n", c.DivergenceScore(first, second).Float64()*100)
	if first.CurrentPhase == second.CurrentPhase {
		out.WriteString("  Phase: AGREE\n")
	} else {
		out.WriteString("  Phase: DIFFER\n")
	}
	if first.HasKnownDirection() && second.HasKnownDirection() {
		if first.IsBullish() == second.IsBullish() {
			out.WriteString("  Direction: AGREE (")
			if first.IsBullish() {
				out.WriteString("bullish")
			} else {
				out.WriteString("bearish")
			}
			out.WriteString(")\n")
		} else {
			out.WriteString("  Direction: DIFFER\n")
		}
	} else {
		out.WriteString("  Direction: UNKNOWN (one or both scenarios lack direction info)\n")
	}
	return out.String()
}

// ElliottChannel 保存当前 K 线的 Elliott 预测通道上下界与算术中线。
type ElliottChannel struct{ Upper, Lower, Median num.Num }

func (c ElliottChannel) IsValid() bool { return !c.Upper.IsNaN() && !c.Lower.IsNaN() }

func (c ElliottChannel) Width() num.Num {
	if !c.IsValid() {
		return num.NaN()
	}
	return c.Upper.Sub(c.Lower)
}

func (c ElliottChannel) Contains(price, tolerance num.Num) bool {
	if !c.IsValid() || price.IsNaN() || tolerance.IsNaN() {
		return false
	}
	minimum, maximum := c.Lower.Sub(tolerance), c.Upper.Add(tolerance)
	return (price.Equal(minimum) || minimum.Less(price)) && (price.Equal(maximum) || price.Less(maximum))
}

// ElliottLogicProfile 是 Elliott 分析运行器的预设逻辑配置。
type ElliottLogicProfile uint8

const (
	ElliottOrthodoxClassical ElliottLogicProfile = iota
	ElliottHierarchicalSwing
	ElliottBTCRelaxedImpulse
	ElliottBTCRelaxedCorrective
	ElliottAnchorFirstHybrid
	ElliottIntradayLive
)

type elliottLogicProfileDefinition struct {
	id, title                               string
	baseWindow, higherDegrees, lowerDegrees int
	patterns                                PatternSet
	patternAware                            bool
	baseConfidenceWeight                    float64
	maxScenarios, scenarioSwingWindow       int
	acceptanceThreshold                     float64
	volatilityScaled                        bool
}

var elliottLogicProfiles = [...]elliottLogicProfileDefinition{
	{"orthodox-classical", "Classical Elliott constraints", 2, 1, 1, AllPatterns(), false, 0.70, 25, 0, 0.74, false},
	{"h1-hierarchical-swing", "Hierarchical swing extraction", 4, 1, 1, AllPatterns(), false, 0.78, 25, 0, 0.72, false},
	{"h2-pattern-aware-impulse", "Pattern-aware impulse emphasis", 4, 1, 1, PatternsOf(ScenarioImpulse, ScenarioCorrectiveZigzag, ScenarioCorrectiveFlat), true, 0.82, 35, 0, 0.70, false},
	{"h3-pattern-aware-corrective", "Pattern-aware corrective breadth", 5, 1, 1, AllPatterns(), true, 0.64, 35, 0, 0.68, false},
	{"h4-span-aware-hybrid", "Span-aware hybrid scoring", 5, 2, 2, AllPatterns(), true, 0.58, 40, 0, 0.66, false},
	{"intraday-live", "Causal volatility-scaled intraday analysis", 2, 0, 0, AllPatterns(), false, 1.0, 25, 0, 0.70, true},
}

func (p ElliottLogicProfile) definition() elliottLogicProfileDefinition {
	if p > ElliottIntradayLive {
		panic("Elliott 逻辑配置无效")
	}
	return elliottLogicProfiles[p]
}

func (p ElliottLogicProfile) ID() string                   { return p.definition().id }
func (p ElliottLogicProfile) Title() string                { return p.definition().title }
func (p ElliottLogicProfile) BaseFractalWindow() int       { return p.definition().baseWindow }
func (p ElliottLogicProfile) HigherDegrees() int           { return p.definition().higherDegrees }
func (p ElliottLogicProfile) LowerDegrees() int            { return p.definition().lowerDegrees }
func (p ElliottLogicProfile) PatternSet() PatternSet       { return p.definition().patterns }
func (p ElliottLogicProfile) PatternAwareConfidence() bool { return p.definition().patternAware }
func (p ElliottLogicProfile) BaseConfidenceWeight() float64 {
	return p.definition().baseConfidenceWeight
}
func (p ElliottLogicProfile) MaxScenarios() int            { return p.definition().maxScenarios }
func (p ElliottLogicProfile) ScenarioSwingWindow() int     { return p.definition().scenarioSwingWindow }
func (p ElliottLogicProfile) AcceptanceThreshold() float64 { return p.definition().acceptanceThreshold }
func (p ElliottLogicProfile) VolatilityScaledSwingProcessing() bool {
	return p.definition().volatilityScaled
}
