package ta

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/biuware/ta4go/num"
)

const (
	DefaultScenarioMinConfidence = 0.15
	DefaultScenarioMaxCount      = 5
	maxDecompositionPivots       = 16
)

// SwingPivotPoint 是分解摆动时使用的价格枢轴。
type SwingPivotPoint struct {
	Index int
	Price num.Num
}

// ElliottScenarioGenerator 从摆动序列生成并修剪多个 Elliott 情景。
type ElliottScenarioGenerator struct {
	prototype        num.Num
	fibValidator     *ElliottFibonacciValidator
	confidenceModel  ConfidenceModel
	patternSet       PatternSet
	minConfidence    float64
	minConfidenceNum num.Num
	maxScenarios     int
	scenarioCounter  atomic.Int64
	lastDiagnostics  ElliottAnalysisDiagnostics
}

type validatorConfidenceModel struct {
	profile   ConfidenceProfile
	validator *ElliottFibonacciValidator
	prototype num.Num
}

func (m *validatorConfidenceModel) Score(swings []ElliottSwing, phase ElliottPhase, channel *ElliottChannel, _ ScenarioType) ElliottConfidenceBreakdown {
	context := ElliottConfidenceContext{
		Swings: cloneElliottSwings(swings), Phase: phase, Channel: channel, Validator: m.validator, Prototype: m.prototype,
	}
	return m.profile.Score(context)
}

func NewElliottScenarioGenerator(prototype num.Num) *ElliottScenarioGenerator {
	return NewElliottScenarioGeneratorWithModel(prototype, DefaultScenarioMinConfidence, DefaultScenarioMaxCount,
		DefaultScenarioTypeConfidenceModel(prototype), AllPatterns())
}

// NewElliottScenarioGeneratorWithValidator 使用指定斐波那契容差及其对应的默认评分配置。
func NewElliottScenarioGeneratorWithValidator(prototype num.Num, validator *ElliottFibonacciValidator) *ElliottScenarioGenerator {
	if validator == nil {
		panic("Elliott 情景生成器需要斐波那契验证器")
	}
	model := &validatorConfidenceModel{profile: DefaultConfidenceProfile(prototype), validator: validator, prototype: prototype}
	return newElliottScenarioGenerator(prototype, DefaultScenarioMinConfidence, DefaultScenarioMaxCount, model, AllPatterns(), validator)
}

func NewElliottScenarioGeneratorWithOptions(prototype num.Num, minConfidence float64, maxScenarios int) *ElliottScenarioGenerator {
	return NewElliottScenarioGeneratorWithModel(prototype, minConfidence, maxScenarios,
		DefaultScenarioTypeConfidenceModel(prototype), AllPatterns())
}

// NewElliottScenarioGeneratorWithModel 使用自定义最小置信度、保留数量和评分模型。
func NewElliottScenarioGeneratorWithModel(prototype num.Num, minConfidence float64, maxScenarios int, model ConfidenceModel, patterns PatternSet) *ElliottScenarioGenerator {
	return newElliottScenarioGenerator(prototype, minConfidence, maxScenarios, model, patterns, NewElliottFibonacciValidator(prototype))
}

func newElliottScenarioGenerator(prototype num.Num, minConfidence float64, maxScenarios int, model ConfidenceModel, patterns PatternSet, validator *ElliottFibonacciValidator) *ElliottScenarioGenerator {
	if model == nil {
		panic("Elliott 情景生成器需要置信度模型")
	}
	if validator == nil {
		panic("Elliott 情景生成器需要斐波那契验证器")
	}
	return &ElliottScenarioGenerator{
		prototype: prototype, fibValidator: validator, confidenceModel: model, patternSet: patterns,
		minConfidence: minConfidence, minConfidenceNum: prototypeNumber(prototype, minConfidence), maxScenarios: maxScenarios,
	}
}

func (g *ElliottScenarioGenerator) Copy() *ElliottScenarioGenerator {
	return newElliottScenarioGenerator(g.prototype, g.minConfidence, g.maxScenarios, g.confidenceModel, g.patternSet, g.fibValidator)
}

func (g *ElliottScenarioGenerator) LastDiagnostics() ElliottAnalysisDiagnostics {
	return g.lastDiagnostics
}

func (g *ElliottScenarioGenerator) Generate(swings []ElliottSwing, degree ElliottDegree, channel *ElliottChannel) ElliottScenarioSet {
	return g.GenerateAt(swings, degree, channel, 0)
}

// GenerateAt 在指定 K 线索引处生成并按置信度返回情景集合。
func (g *ElliottScenarioGenerator) GenerateAt(swings []ElliottSwing, degree ElliottDegree, channel *ElliottChannel, barIndex int) ElliottScenarioSet {
	degree.validate()
	if len(swings) == 0 {
		g.lastDiagnostics = EmptyElliottAnalysisDiagnostics()
		return EmptyElliottScenarioSet(barIndex)
	}
	candidates := make([]ElliottScenario, 0)
	seenSignatures := map[string]struct{}{}
	impulseBranches, correctiveBranches := 0, 0
	impulsePruned, correctivePruned := 0, 0
	for startIndex := range len(swings) {
		segment := swings[startIndex:]
		if len(segment) == 0 {
			continue
		}
		if g.patternSet.Allows(ScenarioImpulse) {
			counts := g.generateImpulseScenarios(segment, degree, channel, startIndex, &candidates, seenSignatures)
			impulseBranches += counts.branches
			impulsePruned += counts.pruned
		}
		if g.patternSet.Allows(ScenarioCorrectiveZigzag) || g.patternSet.Allows(ScenarioCorrectiveFlat) ||
			g.patternSet.Allows(ScenarioCorrectiveTriangle) || g.patternSet.Allows(ScenarioCorrectiveComplex) {
			counts := g.generateCorrectiveScenarios(segment, degree, channel, startIndex, &candidates, seenSignatures)
			correctiveBranches += counts.branches
			correctivePruned += counts.pruned
		}
	}
	pruned := g.Prune(candidates)
	g.lastDiagnostics = ElliottAnalysisDiagnostics{
		CandidateScenarioCountBeforePrune: len(candidates), RetainedScenarioCount: len(pruned),
		ImpulseDecompositionBranchCount: impulseBranches, CorrectiveDecompositionBranchCount: correctiveBranches,
		ImpulseDecompositionPrunedBranchCount: impulsePruned, CorrectiveDecompositionPrunedBranchCount: correctivePruned,
	}
	return NewElliottScenarioSet(pruned, barIndex)
}

type generationBranchCounts struct{ branches, pruned int }

func (g *ElliottScenarioGenerator) generateImpulseScenarios(swings []ElliottSwing, degree ElliottDegree, channel *ElliottChannel, startIndex int, candidates *[]ElliottScenario, seen map[string]struct{}) generationBranchCounts {
	if len(swings) == 0 {
		return generationBranchCounts{}
	}
	for waveCount := 1; waveCount <= min(5, len(swings)); waveCount++ {
		impulse := swings[:waveCount]
		phase := determineElliottImpulsePhase(impulse)
		if phase == ElliottNone {
			continue
		}
		structureScore := g.ScoreImpulseStructure(impulse, phase)
		if structureScore <= 0 {
			continue
		}
		signature := createElliottScenarioSignature(ScenarioImpulse, phase, startIndex, impulse)
		if _, exists := seen[signature]; exists {
			continue
		}
		seen[signature] = struct{}{}
		breakdown := g.confidenceModel.Score(impulse, phase, channel, ScenarioImpulse)
		confidence := g.applyStructurePenalty(breakdown.Confidence, structureScore, "Impulse structure score "+formatScoreTwo(structureScore))
		if g.belowMinimumConfidence(confidence.Overall) {
			continue
		}
		invalidation := g.calculateImpulseInvalidation(impulse, phase)
		targets := g.calculateImpulseTargets(impulse, phase)
		primary := prototypeNumber(g.prototype, 0)
		if len(targets) > 0 {
			primary = targets[0]
		}
		*candidates = append(*candidates, g.scenario("impulse", phase, impulse, confidence, degree, invalidation, primary, targets, ScenarioImpulse))
	}
	return g.generateImpulseDecompositionScenarios(swings, degree, channel, startIndex, candidates, seen)
}

func (g *ElliottScenarioGenerator) generateCorrectiveScenarios(swings []ElliottSwing, degree ElliottDegree, channel *ElliottChannel, startIndex int, candidates *[]ElliottScenario, seen map[string]struct{}) generationBranchCounts {
	if len(swings) == 0 {
		return generationBranchCounts{}
	}
	if g.patternSet.Allows(ScenarioCorrectiveZigzag) && len(swings) >= 1 {
		g.generateZigzagScenario(swings, degree, channel, startIndex, candidates, seen)
	}
	if g.patternSet.Allows(ScenarioCorrectiveFlat) && len(swings) >= 2 {
		g.generateFlatScenario(swings, degree, channel, startIndex, candidates, seen)
	}
	if g.patternSet.Allows(ScenarioCorrectiveTriangle) && len(swings) >= 3 {
		g.generateTriangleScenario(swings, degree, channel, startIndex, candidates, seen)
	}
	if g.patternSet.Allows(ScenarioCorrectiveComplex) && len(swings) >= 3 {
		g.generateComplexScenario(swings, degree, channel, startIndex, candidates, seen)
	}
	if g.patternSet.Allows(ScenarioCorrectiveZigzag) || g.patternSet.Allows(ScenarioCorrectiveFlat) ||
		g.patternSet.Allows(ScenarioCorrectiveTriangle) || g.patternSet.Allows(ScenarioCorrectiveComplex) {
		return g.generateCorrectiveDecompositionScenarios(swings, degree, channel, startIndex, candidates, seen)
	}
	return generationBranchCounts{}
}

func (g *ElliottScenarioGenerator) generateZigzagScenario(swings []ElliottSwing, degree ElliottDegree, channel *ElliottChannel, startIndex int, candidates *[]ElliottScenario, seen map[string]struct{}) {
	for waveCount := 1; waveCount <= min(3, len(swings)); waveCount++ {
		corr := swings[:waveCount]
		phase := determineElliottCorrectivePhase(corr)
		if phase == ElliottNone {
			continue
		}
		signature := createElliottScenarioSignature(ScenarioCorrectiveZigzag, phase, startIndex, corr)
		if _, exists := seen[signature]; exists {
			continue
		}
		seen[signature] = struct{}{}
		breakdown := g.confidenceModel.Score(corr, phase, channel, ScenarioCorrectiveZigzag)
		confidence := breakdown.Confidence
		if g.belowMinimumConfidence(confidence.Overall) {
			continue
		}
		invalidation := g.calculateCorrectiveInvalidation(corr, phase)
		targets := g.calculateCorrectiveTargets(corr, phase)
		primary := prototypeNumber(g.prototype, 0)
		if len(targets) > 0 {
			primary = targets[0]
		}
		*candidates = append(*candidates, g.scenario("zigzag", phase, corr, confidence, degree, invalidation, primary, targets, ScenarioCorrectiveZigzag))
	}
}

func (g *ElliottScenarioGenerator) generateFlatScenario(swings []ElliottSwing, degree ElliottDegree, channel *ElliottChannel, startIndex int, candidates *[]ElliottScenario, seen map[string]struct{}) {
	if len(swings) < 2 || !g.fibValidator.WaveBFlatRetracementValid(swings[0], swings[1]) {
		return
	}
	for waveCount := 2; waveCount <= min(3, len(swings)); waveCount++ {
		corr := swings[:waveCount]
		phase := determineElliottCorrectivePhase(corr)
		if phase == ElliottNone {
			continue
		}
		signature := createElliottScenarioSignature(ScenarioCorrectiveFlat, phase, startIndex, corr)
		if _, exists := seen[signature]; exists {
			continue
		}
		seen[signature] = struct{}{}
		breakdown := g.confidenceModel.Score(corr, phase, channel, ScenarioCorrectiveFlat)
		confidence := breakdown.Confidence
		if g.belowMinimumConfidence(confidence.Overall) {
			continue
		}
		invalidation := g.calculateCorrectiveInvalidation(corr, phase)
		targets := g.calculateCorrectiveTargets(corr, phase)
		primary := prototypeNumber(g.prototype, 0)
		if len(targets) > 0 {
			primary = targets[0]
		}
		*candidates = append(*candidates, g.scenario("flat", phase, corr, confidence, degree, invalidation, primary, targets, ScenarioCorrectiveFlat))
	}
}

func (g *ElliottScenarioGenerator) generateTriangleScenario(swings []ElliottSwing, degree ElliottDegree, channel *ElliottChannel, startIndex int, candidates *[]ElliottScenario, seen map[string]struct{}) {
	for waveCount := 3; waveCount <= min(5, len(swings)); waveCount++ {
		corr := swings[:waveCount]
		phase := determineElliottCorrectivePhase(corr)
		if phase == ElliottNone {
			continue
		}
		structureScore := scoreElliottTriangleStructure(corr)
		if structureScore <= 0 {
			continue
		}
		signature := createElliottScenarioSignature(ScenarioCorrectiveTriangle, phase, startIndex, corr)
		if _, exists := seen[signature]; exists {
			continue
		}
		seen[signature] = struct{}{}
		breakdown := g.confidenceModel.Score(corr, phase, channel, ScenarioCorrectiveTriangle)
		confidence := g.applyStructurePenalty(breakdown.Confidence, structureScore, "Triangle structure score "+formatScoreTwo(structureScore))
		if g.belowMinimumConfidence(confidence.Overall) {
			continue
		}
		invalidation := g.calculateCorrectiveInvalidation(corr, phase)
		targets := g.calculateCorrectiveTargets(corr, phase)
		primary := prototypeNumber(g.prototype, 0)
		if len(targets) > 0 {
			primary = targets[0]
		}
		*candidates = append(*candidates, g.scenario("triangle", phase, corr, confidence, degree, invalidation, primary, targets, ScenarioCorrectiveTriangle))
	}
}

func (g *ElliottScenarioGenerator) generateComplexScenario(swings []ElliottSwing, degree ElliottDegree, channel *ElliottChannel, startIndex int, candidates *[]ElliottScenario, seen map[string]struct{}) {
	for waveCount := 3; waveCount <= min(5, len(swings)); waveCount++ {
		corr := swings[:waveCount]
		phase := determineElliottCorrectivePhase(corr)
		if phase == ElliottNone {
			continue
		}
		structureScore := scoreElliottComplexCorrectiveStructure(corr)
		if structureScore <= 0 {
			continue
		}
		signature := createElliottScenarioSignature(ScenarioCorrectiveComplex, phase, startIndex, corr)
		if _, exists := seen[signature]; exists {
			continue
		}
		seen[signature] = struct{}{}
		breakdown := g.confidenceModel.Score(corr, phase, channel, ScenarioCorrectiveComplex)
		confidence := g.applyStructurePenalty(breakdown.Confidence, structureScore, "Complex corrective score "+formatScoreTwo(structureScore))
		if g.belowMinimumConfidence(confidence.Overall) {
			continue
		}
		invalidation := g.calculateCorrectiveInvalidation(corr, phase)
		targets := g.calculateCorrectiveTargets(corr, phase)
		primary := prototypeNumber(g.prototype, 0)
		if len(targets) > 0 {
			primary = targets[0]
		}
		*candidates = append(*candidates, g.scenario("complex", phase, corr, confidence, degree, invalidation, primary, targets, ScenarioCorrectiveComplex))
	}
}

func (g *ElliottScenarioGenerator) scenario(prefix string, phase ElliottPhase, swings []ElliottSwing, confidence ElliottConfidence, degree ElliottDegree, invalidation, primary num.Num, targets []num.Num, typ ScenarioType) ElliottScenario {
	scenario, err := NewElliottScenario(ElliottScenarioConfig{
		ID: g.generateID(prefix), CurrentPhase: phase, Swings: swings, Confidence: confidence, Degree: degree,
		InvalidationPrice: invalidation, PrimaryTarget: primary, FibonacciTargets: targets, Type: typ, StartIndex: scenarioStartIndex(swings),
	})
	if err != nil {
		panic(err)
	}
	return scenario
}

func formatScoreTwo(value float64) string {
	return strconv.FormatFloat(value, 'f', 2, 64)
}

type decompositionSearchResult struct {
	swings         []ElliottSwing
	branches       int
	prunedBranches int
}

func emptyDecompositionSearchResult() decompositionSearchResult {
	return decompositionSearchResult{swings: []ElliottSwing{}}
}

func (g *ElliottScenarioGenerator) findBestImpulseDecomposition(swings []ElliottSwing, waveCount int, channel *ElliottChannel) decompositionSearchResult {
	if len(swings) <= waveCount {
		return emptyDecompositionSearchResult()
	}
	pivots := g.DecompositionPivots(swings)
	bestSwings := []ElliottSwing{}
	bestScore := math.Inf(-1)
	branches, pruned := 0, 0
	g.searchDecompositionCuts(pivots, waveCount-1, 1, []int{}, func(cutPoints []int) {
		branches++
		candidate := buildElliottDecomposition(swings[0].Degree, pivots, cutPoints)
		phase := determineElliottImpulsePhase(candidate)
		structureScore := g.ScoreImpulseStructure(candidate, phase)
		if structureScore <= 0 {
			return
		}
		breakdown := g.confidenceModel.Score(candidate, phase, channel, ScenarioImpulse)
		confidence := g.applyStructurePenalty(breakdown.Confidence, structureScore, "Anchor-first impulse decomposition score "+formatScoreTwo(structureScore))
		if score := confidence.Overall.Float64(); score > bestScore {
			bestSwings, bestScore = slices.Clone(candidate), score
		}
	}, func(cutPoints []int) bool {
		return g.PartialImpulseDecompositionRemainsViable(pivots, cutPoints)
	}, &pruned)
	return decompositionSearchResult{swings: bestSwings, branches: branches, prunedBranches: pruned}
}

func (g *ElliottScenarioGenerator) findBestCorrectiveDecomposition(swings []ElliottSwing, waveCount int, channel *ElliottChannel) decompositionSearchResult {
	if len(swings) <= waveCount {
		return emptyDecompositionSearchResult()
	}
	pivots := g.DecompositionPivots(swings)
	bestSwings := []ElliottSwing{}
	bestScore := math.Inf(-1)
	branches, pruned := 0, 0
	g.searchDecompositionCuts(pivots, waveCount-1, 1, []int{}, func(cutPoints []int) {
		branches++
		candidate := buildElliottDecomposition(swings[0].Degree, pivots, cutPoints)
		phase := determineElliottCorrectivePhase(candidate)
		typ := g.classifyDecomposedCorrectiveType(candidate)
		structureScore := scoreSimpleElliottCorrectiveStructure(candidate, typ)
		if structureScore <= 0 {
			return
		}
		breakdown := g.confidenceModel.Score(candidate, phase, channel, typ)
		confidence := g.applyStructurePenalty(breakdown.Confidence, structureScore, "Anchor-first corrective decomposition score "+formatScoreTwo(structureScore))
		if score := confidence.Overall.Float64(); score > bestScore {
			bestSwings, bestScore = slices.Clone(candidate), score
		}
	}, func(cutPoints []int) bool {
		return g.PartialCorrectiveDecompositionRemainsViable(swings[0].Degree, pivots, cutPoints)
	}, &pruned)
	return decompositionSearchResult{swings: bestSwings, branches: branches, prunedBranches: pruned}
}

func (g *ElliottScenarioGenerator) searchDecompositionCuts(pivots []SwingPivotPoint, cutsNeeded, nextPivot int, chosenCuts []int, consumer func([]int), partialValidator func([]int) bool, pruned *int) {
	pivotCount := len(pivots)
	if cutsNeeded == 0 {
		if decompositionAlternatesDirection(pivots, chosenCuts, true) {
			consumer(slices.Clone(chosenCuts))
		} else {
			*pruned++
		}
		return
	}
	lastInternalPivot := (pivotCount - 2) - (cutsNeeded - 1)
	for pivotIndex := nextPivot; pivotIndex <= lastInternalPivot; pivotIndex++ {
		chosenCuts = append(chosenCuts, pivotIndex)
		if decompositionAlternatesDirection(pivots, chosenCuts, false) && partialValidator(chosenCuts) {
			g.searchDecompositionCuts(pivots, cutsNeeded-1, pivotIndex+1, chosenCuts, consumer, partialValidator, pruned)
		} else {
			*pruned += countRemainingElliottCutCombinations(pivotCount, cutsNeeded-1, pivotIndex+1)
		}
		chosenCuts = chosenCuts[:len(chosenCuts)-1]
	}
}

func countRemainingElliottCutCombinations(pivotCount, cutsNeeded, nextPivot int) int {
	if cutsNeeded == 0 {
		return 1
	}
	return elliottCombinationCount(pivotCount-1-nextPivot, cutsNeeded)
}

func elliottCombinationCount(n, k int) int {
	if k < 0 || k > n {
		return 0
	}
	if k == 0 || k == n {
		return 1
	}
	numerator, denominator := int64(1), int64(1)
	effectiveK := min(k, n-k)
	for i := 1; i <= effectiveK; i++ {
		numerator *= int64(n - effectiveK + i)
		denominator *= int64(i)
	}
	return int(numerator / denominator)
}

func decompositionAlternatesDirection(pivots []SwingPivotPoint, cutPoints []int, includeTerminal bool) bool {
	if len(cutPoints) == 0 {
		return true
	}
	previousDirection, previousPivot := 0, 0
	for _, cut := range cutPoints {
		current := elliottSegmentDirection(pivots, previousPivot, cut)
		if current == 0 || current == previousDirection {
			return false
		}
		previousDirection, previousPivot = current, cut
	}
	if !includeTerminal {
		return true
	}
	terminal := elliottSegmentDirection(pivots, previousPivot, len(pivots)-1)
	return terminal != 0 && terminal != previousDirection
}

func elliottSegmentDirection(pivots []SwingPivotPoint, start, end int) int {
	delta := pivots[end].Price.Sub(pivots[start].Price).Float64()
	if math.IsNaN(delta) {
		return 1
	}
	if delta > 0 {
		return 1
	}
	if delta < 0 || math.Signbit(delta) {
		return -1
	}
	return 0
}

// PartialImpulseDecompositionRemainsViable 检查当前切点前缀是否仍满足推动浪约束。
func (g *ElliottScenarioGenerator) PartialImpulseDecompositionRemainsViable(pivots []SwingPivotPoint, cutPoints []int) bool {
	if len(cutPoints) < 2 {
		return true
	}
	degree := ElliottMinor
	wave1 := elliottSwingBetween(degree, pivots, 0, cutPoints[0])
	wave2 := elliottSwingBetween(degree, pivots, cutPoints[0], cutPoints[1])
	wave1Start := pivots[0].Price.Float64()
	wave1End := pivots[cutPoints[0]].Price.Float64()
	wave2End := pivots[cutPoints[1]].Price.Float64()
	wave1Direction := compareDouble(wave1End, wave1Start)
	if wave1Direction == 0 {
		return false
	}
	if wave1Direction > 0 && wave2End < wave1Start || wave1Direction < 0 && wave2End > wave1Start {
		return false
	}
	if !g.fibValidator.WaveTwoRetracementValid(wave1, wave2) {
		return false
	}
	if len(cutPoints) < 3 {
		return true
	}
	wave3 := elliottSwingBetween(degree, pivots, cutPoints[1], cutPoints[2])
	if !g.fibValidator.WaveThreeExtensionValid(wave1, wave3) {
		return false
	}
	if len(cutPoints) < 4 {
		return true
	}
	wave4 := elliottSwingBetween(degree, pivots, cutPoints[2], cutPoints[3])
	wave4End := pivots[cutPoints[3]].Price.Float64()
	return (wave1Direction > 0 && wave4End >= wave1End || wave1Direction < 0 && wave4End <= wave1End) &&
		g.fibValidator.WaveFourRetracementValid(wave3, wave4)
}

// PartialCorrectiveDecompositionRemainsViable 检查 A-B 前缀是否仍满足调整浪约束。
func (g *ElliottScenarioGenerator) PartialCorrectiveDecompositionRemainsViable(degree ElliottDegree, pivots []SwingPivotPoint, cutPoints []int) bool {
	if len(cutPoints) < 2 {
		return true
	}
	waveA := elliottSwingBetween(degree, pivots, 0, cutPoints[0])
	waveB := elliottSwingBetween(degree, pivots, cutPoints[0], cutPoints[1])
	return g.fibValidator.WaveBRetracementValid(waveA, waveB)
}

func compareDouble(left, right float64) int {
	if math.IsNaN(left) {
		if math.IsNaN(right) {
			return 0
		}
		return 1
	}
	if math.IsNaN(right) {
		return -1
	}
	if left == 0 && right == 0 {
		leftNegative, rightNegative := math.Signbit(left), math.Signbit(right)
		if leftNegative == rightNegative {
			return 0
		}
		if leftNegative {
			return -1
		}
		return 1
	}
	if left < right {
		return -1
	}
	if left > right {
		return 1
	}
	return 0
}

// ExtractPivots 从连续摆动中提取起始枢轴及每个摆动终点。
func ExtractElliottPivots(swings []ElliottSwing) []SwingPivotPoint {
	if len(swings) == 0 {
		return []SwingPivotPoint{}
	}
	pivots := make([]SwingPivotPoint, 0, len(swings)+1)
	pivots = append(pivots, SwingPivotPoint{Index: swings[0].FromIndex, Price: swings[0].FromPrice})
	for _, swing := range swings {
		pivots = append(pivots, SwingPivotPoint{Index: swing.ToIndex, Price: swing.ToPrice})
	}
	return pivots
}

func elliottPivotAt(swings []ElliottSwing, pivotIndex int) SwingPivotPoint {
	if pivotIndex == 0 {
		return SwingPivotPoint{Index: swings[0].FromIndex, Price: swings[0].FromPrice}
	}
	swing := swings[pivotIndex-1]
	return SwingPivotPoint{Index: swing.ToIndex, Price: swing.ToPrice}
}

// DecompositionPivots 返回不超过十六个的锚点优先分解枢轴。
func (g *ElliottScenarioGenerator) DecompositionPivots(swings []ElliottSwing) []SwingPivotPoint {
	pivotCount := len(swings) + 1
	if pivotCount <= maxDecompositionPivots {
		return ExtractElliottPivots(swings)
	}
	internalTarget, internalSourceCount := maxDecompositionPivots-2, pivotCount-2
	selected := map[int]bool{}
	for slot := range internalTarget {
		fraction := float64(slot+1) / float64(internalTarget+1)
		sourceIndex := 1 + int(math.Floor(fraction*float64(internalSourceCount-1)+0.5))
		sourceIndex = max(1, min(pivotCount-2, sourceIndex))
		for selected[sourceIndex] && sourceIndex < pivotCount-2 {
			sourceIndex++
		}
		for selected[sourceIndex] && sourceIndex > 1 {
			sourceIndex--
		}
		if !selected[sourceIndex] {
			selected[sourceIndex] = true
		}
	}
	limited := make([]SwingPivotPoint, 0, maxDecompositionPivots)
	limited = append(limited, elliottPivotAt(swings, 0))
	for index := 1; index < pivotCount-1; index++ {
		if selected[index] {
			if len(limited) >= maxDecompositionPivots-1 {
				break
			}
			limited = append(limited, elliottPivotAt(swings, index))
		}
	}
	for index := 1; index < pivotCount-1 && len(limited) < maxDecompositionPivots-1; index++ {
		if !selected[index] {
			limited = append(limited, elliottPivotAt(swings, index))
		}
	}
	slices.SortStableFunc(limited, func(a, b SwingPivotPoint) int { return cmp.Compare(a.Index, b.Index) })
	limited = append(limited, elliottPivotAt(swings, pivotCount-1))
	return limited
}

func elliottSwingBetween(degree ElliottDegree, pivots []SwingPivotPoint, startPivot, endPivot int) ElliottSwing {
	swing, err := NewElliottSwing(pivots[startPivot].Index, pivots[endPivot].Index, pivots[startPivot].Price, pivots[endPivot].Price, degree)
	if err != nil {
		panic(err)
	}
	return swing
}

func buildElliottDecomposition(degree ElliottDegree, pivots []SwingPivotPoint, cutPoints []int) []ElliottSwing {
	decomposition := make([]ElliottSwing, 0, len(cutPoints)+1)
	previous := 0
	for _, cut := range cutPoints {
		decomposition = append(decomposition, elliottSwingBetween(degree, pivots, previous, cut))
		previous = cut
	}
	decomposition = append(decomposition, elliottSwingBetween(degree, pivots, previous, len(pivots)-1))
	return decomposition
}

func matchesRawElliottPrefix(raw, candidate []ElliottSwing) bool {
	if len(candidate) > len(raw) {
		return false
	}
	for i, swing := range candidate {
		other := raw[i]
		if swing.FromIndex != other.FromIndex || swing.ToIndex != other.ToIndex || swing.Degree != other.Degree ||
			!swing.FromPrice.Equal(other.FromPrice) || !swing.ToPrice.Equal(other.ToPrice) {
			return false
		}
	}
	return true
}

func (g *ElliottScenarioGenerator) classifyDecomposedCorrectiveType(swings []ElliottSwing) ScenarioType {
	if len(swings) < 2 {
		return ScenarioCorrectiveZigzag
	}
	waveA, waveB := swings[0], swings[1]
	if len(swings) >= 5 && scoreElliottTriangleStructure(swings) >= .55 {
		return ScenarioCorrectiveTriangle
	}
	if g.fibValidator.WaveBFlatRetracementValid(waveA, waveB) {
		return ScenarioCorrectiveFlat
	}
	if len(swings) >= 3 {
		waveC := swings[2]
		if numGreaterOrEqual(waveC.Amplitude(), waveA.Amplitude()) {
			return ScenarioCorrectiveZigzag
		}
		return ScenarioCorrectiveComplex
	}
	return ScenarioCorrectiveZigzag
}

func scoreSimpleElliottCorrectiveStructure(swings []ElliottSwing, typ ScenarioType) float64 {
	if len(swings) == 0 {
		return 0
	}
	for i := 1; i < len(swings); i++ {
		if swings[i].IsRising() == swings[i-1].IsRising() {
			return 0
		}
	}
	if len(swings) == 1 {
		return 1
	}
	waveA, waveB := swings[0], swings[1]
	waveAAmplitude := math.Max(1e-9, waveA.Amplitude().Float64())
	bRatio := waveB.Amplitude().Float64() / waveAAmplitude
	scores := make([]float64, 0, 2)
	switch typ {
	case ScenarioCorrectiveFlat:
		scores = append(scores, boundedElliottScore(bRatio, .75, 1.25, .45))
	case ScenarioCorrectiveZigzag:
		scores = append(scores, boundedElliottScore(bRatio, .25, .85, .45))
	case ScenarioCorrectiveTriangle:
		return scoreElliottTriangleStructure(swings)
	default:
		scores = append(scores, boundedElliottScore(bRatio, .50, 1.80, .80))
	}
	if len(swings) >= 3 {
		waveC := swings[2]
		cRatio := waveC.Amplitude().Float64() / waveAAmplitude
		switch typ {
		case ScenarioCorrectiveFlat:
			scores = append(scores, boundedElliottScore(cRatio, .50, 1.80, .75))
		case ScenarioCorrectiveZigzag:
			scores = append(scores, boundedElliottScore(cRatio, .80, 2.40, .90))
		default:
			scores = append(scores, scoreElliottComplexCorrectiveStructure(swings))
		}
	}
	return averageElliottScores(scores)
}

func (g *ElliottScenarioGenerator) generateImpulseDecompositionScenarios(swings []ElliottSwing, degree ElliottDegree, channel *ElliottChannel, startIndex int, candidates *[]ElliottScenario, seen map[string]struct{}) generationBranchCounts {
	if len(swings) < 3 {
		return generationBranchCounts{}
	}
	branches, pruned := 0, 0
	for waveCount := 2; waveCount <= min(5, len(swings)); waveCount++ {
		search := g.findBestImpulseDecomposition(swings, waveCount, channel)
		branches += search.branches
		pruned += search.prunedBranches
		decomposition := search.swings
		if len(decomposition) == 0 || matchesRawElliottPrefix(swings, decomposition) {
			continue
		}
		phase := determineElliottImpulsePhase(decomposition)
		structureScore := g.ScoreImpulseStructure(decomposition, phase)
		if structureScore <= 0 {
			continue
		}
		signature := createElliottScenarioSignature(ScenarioImpulse, phase, startIndex, decomposition)
		if _, exists := seen[signature]; exists {
			continue
		}
		seen[signature] = struct{}{}
		breakdown := g.confidenceModel.Score(decomposition, phase, channel, ScenarioImpulse)
		confidence := g.applyStructurePenalty(breakdown.Confidence, structureScore, "Anchor-first impulse decomposition score "+formatScoreTwo(structureScore))
		if g.belowMinimumConfidence(confidence.Overall) {
			continue
		}
		invalidation := g.calculateImpulseInvalidation(decomposition, phase)
		targets := g.calculateImpulseTargets(decomposition, phase)
		primary := prototypeNumber(g.prototype, 0)
		if len(targets) > 0 {
			primary = targets[0]
		}
		*candidates = append(*candidates, g.scenario("impulse-decomp", phase, decomposition, confidence, degree, invalidation, primary, targets, ScenarioImpulse))
	}
	return generationBranchCounts{branches: branches, pruned: pruned}
}

func (g *ElliottScenarioGenerator) generateCorrectiveDecompositionScenarios(swings []ElliottSwing, degree ElliottDegree, channel *ElliottChannel, startIndex int, candidates *[]ElliottScenario, seen map[string]struct{}) generationBranchCounts {
	if len(swings) < 3 {
		return generationBranchCounts{}
	}
	branches, pruned := 0, 0
	for waveCount := 2; waveCount <= min(3, len(swings)); waveCount++ {
		search := g.findBestCorrectiveDecomposition(swings, waveCount, channel)
		branches += search.branches
		pruned += search.prunedBranches
		decomposition := search.swings
		if len(decomposition) == 0 || matchesRawElliottPrefix(swings, decomposition) {
			continue
		}
		phase := determineElliottCorrectivePhase(decomposition)
		typ := g.classifyDecomposedCorrectiveType(decomposition)
		structureScore := scoreSimpleElliottCorrectiveStructure(decomposition, typ)
		if structureScore <= 0 {
			continue
		}
		signature := createElliottScenarioSignature(typ, phase, startIndex, decomposition)
		if _, exists := seen[signature]; exists {
			continue
		}
		seen[signature] = struct{}{}
		breakdown := g.confidenceModel.Score(decomposition, phase, channel, typ)
		confidence := g.applyStructurePenalty(breakdown.Confidence, structureScore, "Anchor-first corrective decomposition score "+formatScoreTwo(structureScore))
		if g.belowMinimumConfidence(confidence.Overall) {
			continue
		}
		invalidation := g.calculateCorrectiveInvalidation(decomposition, phase)
		targets := g.calculateCorrectiveTargets(decomposition, phase)
		primary := prototypeNumber(g.prototype, 0)
		if len(targets) > 0 {
			primary = targets[0]
		}
		*candidates = append(*candidates, g.scenario("corrective-decomp", phase, decomposition, confidence, degree, invalidation, primary, targets, typ))
	}
	return generationBranchCounts{branches: branches, pruned: pruned}
}

func determineElliottImpulsePhase(swings []ElliottSwing) ElliottPhase {
	if len(swings) == 0 {
		return ElliottNone
	}
	switch len(swings) {
	case 1:
		return ElliottWave1
	case 2:
		return ElliottWave2
	case 3:
		return ElliottWave3
	case 4:
		return ElliottWave4
	default:
		return ElliottWave5
	}
}

func determineElliottCorrectivePhase(swings []ElliottSwing) ElliottPhase {
	if len(swings) == 0 {
		return ElliottNone
	}
	switch len(swings) {
	case 1:
		return ElliottCorrectiveA
	case 2:
		return ElliottCorrectiveB
	default:
		return ElliottCorrectiveC
	}
}

// ScoreImpulseStructure 评估推动浪内部方向、第二浪回撤、第四浪重叠和第三浪长度约束。
func (g *ElliottScenarioGenerator) ScoreImpulseStructure(swings []ElliottSwing, phase ElliottPhase) float64 {
	if len(swings) == 0 || !phase.IsImpulse() {
		return 0
	}
	for i := 1; i < len(swings); i++ {
		if swings[i].IsRising() == swings[i-1].IsRising() {
			return 0
		}
	}
	scores := make([]float64, 0, 3)
	if len(swings) >= 2 {
		scores = append(scores, wave2InvalidationScore(swings[0], swings[1]))
	}
	if len(swings) >= 4 {
		scores = append(scores, wave4OverlapScore(swings[0], swings[3]))
	}
	if len(swings) >= 5 {
		scores = append(scores, wave3ShortestScore(swings[0], swings[2], swings[4]))
	}
	if len(scores) == 0 {
		return 1
	}
	total := 0.0
	for _, score := range scores {
		total += score
	}
	return clampElliott01(total / float64(len(scores)))
}

func (g *ElliottScenarioGenerator) applyStructurePenalty(confidence ElliottConfidence, structureScore float64, reason string) ElliottConfidence {
	// 显式转换固定中间乘法结果，避免 FMA 合并乘法与加法而偏离分步舍入结果。
	scaled := float64(0.65 * clampElliott01(structureScore))
	penalty := float64(0.35 + scaled)
	penaltyNum := prototypeNumber(g.prototype, penalty)
	overall := confidence.Overall.Mul(penaltyNum)
	completeness := confidence.CompletenessScore.Mul(penaltyNum)
	primaryReason := confidence.PrimaryReason
	if strings.TrimSpace(primaryReason) == "" {
		primaryReason = reason
	} else if structureScore < .999 {
		primaryReason += "; " + reason
	}
	return ElliottConfidence{
		Overall: overall, FibonacciScore: confidence.FibonacciScore, TimeProportionScore: confidence.TimeProportionScore,
		AlternationScore: confidence.AlternationScore, ChannelScore: confidence.ChannelScore,
		CompletenessScore: completeness, PrimaryReason: primaryReason,
	}
}

func wave2InvalidationScore(wave1, wave2 ElliottSwing) float64 {
	denominator := math.Max(1e-9, wave1.Amplitude().Float64())
	if wave1.IsRising() {
		if numGreaterOrEqual(wave2.ToPrice, wave1.FromPrice) {
			return 1
		}
		breach := wave1.FromPrice.Sub(wave2.ToPrice).Float64()
		return clampElliott01(1 - breach/denominator)
	}
	if numLessOrEqual(wave2.ToPrice, wave1.FromPrice) {
		return 1
	}
	breach := wave2.ToPrice.Sub(wave1.FromPrice).Float64()
	return clampElliott01(1 - breach/denominator)
}

func wave4OverlapScore(wave1, wave4 ElliottSwing) float64 {
	denominator := math.Max(1e-9, wave1.Amplitude().Float64())
	if wave1.IsRising() {
		if numGreaterOrEqual(wave4.ToPrice, wave1.ToPrice) {
			return 1
		}
		overlap := wave1.ToPrice.Sub(wave4.ToPrice).Float64()
		return clampElliott01(1 - overlap/(denominator*1.5))
	}
	if numLessOrEqual(wave4.ToPrice, wave1.ToPrice) {
		return 1
	}
	overlap := wave4.ToPrice.Sub(wave1.ToPrice).Float64()
	return clampElliott01(1 - overlap/(denominator*1.5))
}

func wave3ShortestScore(wave1, wave3, wave5 ElliottSwing) float64 {
	wave1Amplitude, wave3Amplitude, wave5Amplitude := wave1.Amplitude().Float64(), wave3.Amplitude().Float64(), wave5.Amplitude().Float64()
	minimumPeer := math.Min(wave1Amplitude, wave5Amplitude)
	if wave3Amplitude >= minimumPeer {
		return 1
	}
	return clampElliott01(wave3Amplitude / math.Max(1e-9, minimumPeer))
}

func numGreaterOrEqual(a, b num.Num) bool { return b.Less(a) || a.Equal(b) }
func numLessOrEqual(a, b num.Num) bool    { return a.Less(b) || a.Equal(b) }

func scoreElliottTriangleStructure(swings []ElliottSwing) float64 {
	if len(swings) < 3 {
		return 0
	}
	scores := make([]float64, 0, 7)
	waveA, waveB := swings[0], swings[1]
	waveAAmplitude := math.Max(1e-9, waveA.Amplitude().Float64())
	scores = append(scores, boundedElliottScore(waveB.Amplitude().Float64()/waveAAmplitude, .35, 1.30, .80))
	if len(swings) >= 3 {
		waveC := swings[2]
		scores = append(scores, boundedElliottScore(waveC.Amplitude().Float64()/waveAAmplitude, .20, 1.05, .60))
		scores = append(scores, insidePreviousRangeScore(waveA, waveC))
	}
	if len(swings) >= 4 {
		waveBLocal, waveD := swings[1], swings[3]
		waveBLocalAmplitude := math.Max(1e-9, waveBLocal.Amplitude().Float64())
		scores = append(scores, boundedElliottScore(waveD.Amplitude().Float64()/waveBLocalAmplitude, .20, 1.00, .60))
		scores = append(scores, insidePreviousRangeScore(waveBLocal, waveD))
	}
	if len(swings) >= 5 {
		waveC, waveE := swings[2], swings[4]
		waveCAmplitude := math.Max(1e-9, waveC.Amplitude().Float64())
		scores = append(scores, boundedElliottScore(waveE.Amplitude().Float64()/waveCAmplitude, .20, 1.00, .60))
		scores = append(scores, insidePreviousRangeScore(waveC, waveE))
	}
	return averageElliottScores(scores)
}

func scoreElliottComplexCorrectiveStructure(swings []ElliottSwing) float64 {
	if len(swings) < 3 {
		return 0
	}
	waveA, waveB, waveC := swings[0], swings[1], swings[2]
	waveAAmplitude := math.Max(1e-9, waveA.Amplitude().Float64())
	bRatio := waveB.Amplitude().Float64() / waveAAmplitude
	cRatio := waveC.Amplitude().Float64() / waveAAmplitude
	expandedB := boundedElliottScore(bRatio, .85, 2.40, .80)
	divergentC := math.Max(boundedElliottScore(cRatio, .15, .75, .60), boundedElliottScore(cRatio, 1.35, 3.00, .90))
	extensionScore, terminationScore := .55, .55
	if len(swings) >= 4 {
		extensionScore = boundedElliottScore(swings[3].Amplitude().Float64()/math.Max(1e-9, waveB.Amplitude().Float64()), .20, 2.00, .90)
	}
	if len(swings) >= 5 {
		terminationScore = boundedElliottScore(swings[4].Amplitude().Float64()/math.Max(1e-9, waveC.Amplitude().Float64()), .15, 2.20, .90)
	}
	return averageElliottScores([]float64{expandedB, divergentC, extensionScore, terminationScore})
}

func insidePreviousRangeScore(previous, current ElliottSwing) float64 {
	previousFrom, previousTo := previous.FromPrice.Float64(), previous.ToPrice.Float64()
	lower, upper := math.Min(previousFrom, previousTo), math.Max(previousFrom, previousTo)
	currentEnd := current.ToPrice.Float64()
	if currentEnd >= lower && currentEnd <= upper {
		return 1
	}
	distance := 0.0
	if currentEnd < lower {
		distance = lower - currentEnd
	} else {
		distance = currentEnd - upper
	}
	amplitude := math.Max(1e-9, previous.Amplitude().Float64())
	return clampElliott01(1 - distance/amplitude)
}

func boundedElliottScore(value, targetMin, targetMax, tolerance float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	if value >= targetMin && value <= targetMax {
		return 1
	}
	if value < targetMin {
		return clampElliott01(1 - (targetMin-value)/math.Max(1e-9, tolerance))
	}
	return clampElliott01(1 - (value-targetMax)/math.Max(1e-9, tolerance))
}

func averageElliottScores(scores []float64) float64 {
	if len(scores) == 0 {
		return 0
	}
	total := 0.0
	for _, score := range scores {
		total += score
	}
	return clampElliott01(total / float64(len(scores)))
}

func clampElliott01(value float64) float64 {
	if math.IsNaN(value) || value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

func (g *ElliottScenarioGenerator) calculateImpulseInvalidation(swings []ElliottSwing, phase ElliottPhase) num.Num {
	if len(swings) == 0 || !phase.IsImpulse() {
		return prototypeNumber(g.prototype, 0)
	}
	return swings[0].FromPrice
}

func (g *ElliottScenarioGenerator) calculateCorrectiveInvalidation(swings []ElliottSwing, phase ElliottPhase) num.Num {
	if len(swings) == 0 || !phase.IsCorrective() {
		return prototypeNumber(g.prototype, 0)
	}
	return swings[0].FromPrice
}

func (g *ElliottScenarioGenerator) calculateImpulseTargets(swings []ElliottSwing, phase ElliottPhase) []num.Num {
	targets := make([]num.Num, 0, 3)
	if len(swings) == 0 || !phase.IsImpulse() {
		return targets
	}
	wave1 := swings[0]
	wave1Amplitude := wave1.Amplitude()
	bullish := wave1.IsRising()
	if phase.ImpulseIndex() >= 2 && len(swings) >= 2 {
		wave2End := swings[1].ToPrice
		extension := wave1Amplitude.Mul(prototypeNumber(g.prototype, 1.618))
		if bullish {
			targets = append(targets, wave2End.Add(extension))
		} else {
			targets = append(targets, wave2End.Sub(extension))
		}
	}
	if phase.ImpulseIndex() >= 4 && len(swings) >= 4 {
		wave4End := swings[3].ToPrice
		if bullish {
			targets = append(targets, wave4End.Add(wave1Amplitude))
		} else {
			targets = append(targets, wave4End.Sub(wave1Amplitude))
		}
		extension := wave1Amplitude.Mul(prototypeNumber(g.prototype, .618))
		if bullish {
			targets = append(targets, wave4End.Add(extension))
		} else {
			targets = append(targets, wave4End.Sub(extension))
		}
	}
	return targets
}

func (g *ElliottScenarioGenerator) calculateCorrectiveTargets(swings []ElliottSwing, phase ElliottPhase) []num.Num {
	targets := make([]num.Num, 0, 2)
	if len(swings) == 0 || !phase.IsCorrective() {
		return targets
	}
	waveA := swings[0]
	waveAAmplitude := waveA.Amplitude()
	waveAFalling := !waveA.IsRising()
	if phase.CorrectiveIndex() >= 2 && len(swings) >= 2 {
		waveBEnd := swings[1].ToPrice
		if waveAFalling {
			targets = append(targets, waveBEnd.Sub(waveAAmplitude))
			targets = append(targets, waveBEnd.Sub(waveAAmplitude.Mul(prototypeNumber(g.prototype, 1.618))))
		} else {
			targets = append(targets, waveBEnd.Add(waveAAmplitude))
			targets = append(targets, waveBEnd.Add(waveAAmplitude.Mul(prototypeNumber(g.prototype, 1.618))))
		}
	}
	return targets
}

func (g *ElliottScenarioGenerator) belowMinimumConfidence(score num.Num) bool {
	return score.IsNaN() || score.Less(g.minConfidenceNum)
}

func (g *ElliottScenarioGenerator) pruningPriorityCompare(first, second ElliottScenario) int {
	if order := elliottScenarioConfidenceCompare(first, second); order != 0 {
		return order
	}
	if first.ExpectsCompletion() != second.ExpectsCompletion() {
		if first.ExpectsCompletion() {
			return -1
		}
		return 1
	}
	if first.WaveCount() != second.WaveCount() {
		return cmp.Compare(second.WaveCount(), first.WaveCount())
	}
	if firstSpan, secondSpan := g.scenarioSpan(first), g.scenarioSpan(second); firstSpan != secondSpan {
		return cmp.Compare(secondSpan, firstSpan)
	}
	return strings.Compare(first.ID, second.ID)
}

func (g *ElliottScenarioGenerator) startDiversityCompare(first, second ElliottScenario) int {
	if first.ExpectsCompletion() != second.ExpectsCompletion() {
		if first.ExpectsCompletion() {
			return -1
		}
		return 1
	}
	if first.WaveCount() != second.WaveCount() {
		return cmp.Compare(second.WaveCount(), first.WaveCount())
	}
	if firstSpan, secondSpan := g.scenarioSpan(first), g.scenarioSpan(second); firstSpan != secondSpan {
		return cmp.Compare(secondSpan, firstSpan)
	}
	if order := elliottScenarioConfidenceCompare(first, second); order != 0 {
		return order
	}
	return strings.Compare(first.ID, second.ID)
}

func (g *ElliottScenarioGenerator) scenarioSpan(scenario ElliottScenario) int {
	if len(scenario.Swings) == 0 {
		return 0
	}
	return scenario.Swings[len(scenario.Swings)-1].ToIndex - scenario.Swings[0].FromIndex
}

func scenarioStartIndex(swings []ElliottSwing) int {
	if len(swings) == 0 {
		return 0
	}
	return swings[0].FromIndex
}

// Prune 按最小置信度过滤并按规则保留至多指定数量的多样化情景。
func (g *ElliottScenarioGenerator) Prune(candidates []ElliottScenario) []ElliottScenario {
	if g.maxScenarios <= 0 {
		return []ElliottScenario{}
	}
	sorted := make([]ElliottScenario, 0, len(candidates))
	for _, scenario := range candidates {
		if !g.belowMinimumConfidence(scenario.ConfidenceScore()) {
			sorted = append(sorted, scenario)
		}
	}
	slices.SortStableFunc(sorted, g.pruningPriorityCompare)
	if len(sorted) <= g.maxScenarios {
		return sorted
	}
	selected := make([]ElliottScenario, 0, g.maxScenarios)
	selectedIDs := map[string]bool{}
	selected = append(selected, sorted[0])
	selectedIDs[sorted[0].ID] = true
	earliestQuota := min(g.maxScenarios, max(2, min(20, g.maxScenarios/5)))
	g.selectEarliestStartScenarios(sorted, &selected, selectedIDs, earliestQuota)
	startDiversityQuota := min(g.maxScenarios, max(3, g.maxScenarios/2))
	g.selectStartDiverseScenarios(sorted, &selected, selectedIDs, startDiversityQuota)
	for _, scenario := range sorted {
		if len(selected) >= g.maxScenarios {
			break
		}
		if !selectedIDs[scenario.ID] {
			selectedIDs[scenario.ID] = true
			selected = append(selected, scenario)
		}
	}
	slices.SortStableFunc(selected, elliottScenarioConfidenceCompare)
	return slices.Clone(selected)
}

func (g *ElliottScenarioGenerator) selectEarliestStartScenarios(sorted []ElliottScenario, selected *[]ElliottScenario, selectedIDs map[string]bool, quota int) {
	if len(sorted) == 0 || quota <= 0 {
		return
	}
	startSet := map[int]bool{}
	for _, scenario := range sorted {
		startSet[scenario.StartIndex] = true
	}
	earliest := slices.Sorted(maps.Keys(startSet))
	if len(earliest) > quota {
		earliest = earliest[:quota]
	}
	for _, startIndex := range earliest {
		if len(*selected) >= quota || len(*selected) >= g.maxScenarios {
			return
		}
		hasCandidate := false
		var candidate ElliottScenario
		for _, scenario := range sorted {
			if scenario.StartIndex != startIndex {
				continue
			}
			if !hasCandidate || g.startDiversityCompare(scenario, candidate) < 0 {
				candidate, hasCandidate = scenario, true
			}
		}
		if hasCandidate && !selectedIDs[candidate.ID] {
			selectedIDs[candidate.ID] = true
			*selected = append(*selected, candidate)
		}
	}
}

func (g *ElliottScenarioGenerator) minimumStartSpacing(scenarios []ElliottScenario, quota int) int {
	if len(scenarios) == 0 {
		return 0
	}
	minStart, maxStart := scenarios[0].StartIndex, scenarios[0].StartIndex
	for _, scenario := range scenarios[1:] {
		minStart = min(minStart, scenario.StartIndex)
		maxStart = max(maxStart, scenario.StartIndex)
	}
	if maxStart <= minStart || quota <= 1 {
		return 0
	}
	return max(1, (maxStart-minStart)/max(1, quota*2))
}

func (g *ElliottScenarioGenerator) isStartSeparated(candidate ElliottScenario, selected []ElliottScenario, spacing int) bool {
	for _, existing := range selected {
		if absInt(candidate.StartIndex-existing.StartIndex) < spacing {
			return false
		}
	}
	return true
}

func (g *ElliottScenarioGenerator) selectStartDiverseScenarios(sorted []ElliottScenario, selected *[]ElliottScenario, selectedIDs map[string]bool, quota int) {
	if len(sorted) == 0 || quota <= 0 {
		return
	}
	coveragePriority := slices.Clone(sorted)
	slices.SortStableFunc(coveragePriority, g.startDiversityCompare)
	minimumSpacing := g.minimumStartSpacing(sorted, quota)
	for len(*selected) < quota && len(coveragePriority) > 0 {
		addedAny := false
		for _, scenario := range coveragePriority {
			if len(*selected) >= quota {
				return
			}
			if selectedIDs[scenario.ID] {
				continue
			}
			if minimumSpacing > 0 && !g.isStartSeparated(scenario, *selected, minimumSpacing) {
				continue
			}
			*selected = append(*selected, scenario)
			selectedIDs[scenario.ID] = true
			addedAny = true
		}
		if minimumSpacing == 0 {
			return
		}
		if !addedAny || len(*selected) < quota {
			minimumSpacing = max(0, minimumSpacing/2)
		}
	}
}

func (g *ElliottScenarioGenerator) generateID(prefix string) string {
	return prefix + "-" + strconv.FormatInt(g.scenarioCounter.Add(1), 10)
}

func createElliottScenarioSignature(typ ScenarioType, phase ElliottPhase, startIndex int, swings []ElliottSwing) string {
	var out strings.Builder
	out.WriteString(typ.String())
	out.WriteByte(':')
	out.WriteString(phase.String())
	out.WriteByte(':')
	out.WriteString(strconv.Itoa(startIndex))
	out.WriteByte(':')
	for _, swing := range swings {
		out.WriteString(strconv.Itoa(swing.FromIndex))
		out.WriteString("->")
		out.WriteString(strconv.Itoa(swing.ToIndex))
		out.WriteByte('|')
	}
	return out.String()
}
