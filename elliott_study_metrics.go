package ta

import (
	"fmt"
	"maps"
	"math"
	"strconv"
)

func elliottEvaluateRuleEvidence(candidate ElliottTopologyCandidate, rules []ElliottRelationshipRule, series *Series) ([]ElliottRuleEvidence, error) {
	evidence := make([]ElliottRuleEvidence, len(rules))
	for i, rule := range rules {
		result := rule.EvaluateOnSeries(candidate, series)
		if rule.ID() != result.RuleID {
			return nil, fmt.Errorf("规则证据编号不匹配：规则 %s 返回了 %s", rule.ID(), result.RuleID)
		}
		evidence[i] = result
	}
	return evidence, nil
}

// ElliottAlternativeGrammar 是竞争性结构基线的固定分段语法。
type ElliottAlternativeGrammar struct {
	Name        string
	SegmentLegs []int
}

// NewElliottAlternativeGrammar 仅接受预注册的 3+3 与 5+5 替代语法。
func NewElliottAlternativeGrammar(name string) (ElliottAlternativeGrammar, error) {
	switch name {
	case "3+3":
		return ElliottAlternativeGrammar{Name: name, SegmentLegs: []int{3, 3}}, nil
	case "5+5":
		return ElliottAlternativeGrammar{Name: name, SegmentLegs: []int{5, 5}}, nil
	default:
		return ElliottAlternativeGrammar{}, fmt.Errorf("未知替代语法：%s", name)
	}
}

// Matches 返回有限保留范围内的完整匹配标签。
func (g ElliottAlternativeGrammar) Matches(pivots []ElliottConfirmedPivot) []string {
	legCount := g.SegmentLegs[0] + g.SegmentLegs[1]
	required := legCount + 1
	if len(pivots) < required {
		return []string{}
	}
	matches := make([]string, 0)
	horizonPosition := max(0, len(pivots)-required)
	for start := range len(pivots) - required + 1 {
		window := pivots[start : start+required]
		if g.matchesWindow(window) && start+required-1 >= horizonPosition {
			matches = append(matches, strconv.Itoa(window[0].PivotIndex)+"-"+strconv.Itoa(window[len(window)-1].PivotIndex))
		}
	}
	return matches
}

// PartialMatches 返回可明确声称的形成中后缀标签。
func (g ElliottAlternativeGrammar) PartialMatches(pivots []ElliottConfirmedPivot) map[string]bool {
	maxSuffix := min(len(pivots), g.SegmentLegs[0]+g.SegmentLegs[1])
	minSuffix := g.SegmentLegs[0] + 1
	if maxSuffix < minSuffix {
		return map[string]bool{}
	}
	matches := map[string]bool{}
	for suffix := maxSuffix; suffix >= minSuffix; suffix-- {
		window := pivots[len(pivots)-suffix:]
		for _, direction := range []ElliottWaveDirection{ElliottWaveBullish, ElliottWaveBearish} {
			if g.matchesLegSequence(window, direction, false) {
				matches[direction.String()+":"+strconv.Itoa(window[0].PivotIndex)+"-"+strconv.Itoa(window[len(window)-1].PivotIndex)] = true
			}
		}
	}
	return matches
}

func (g ElliottAlternativeGrammar) matchesWindow(window []ElliottConfirmedPivot) bool {
	for _, direction := range []ElliottWaveDirection{ElliottWaveBullish, ElliottWaveBearish} {
		if g.matchesLegSequence(window, direction, true) {
			return true
		}
	}
	return false
}

func (g ElliottAlternativeGrammar) matchesLegSequence(window []ElliottConfirmedPivot, direction ElliottWaveDirection, complete bool) bool {
	expectedOrigin := PivotHigh
	if direction == ElliottWaveBullish {
		expectedOrigin = PivotLow
	}
	if len(window) == 0 || window[0].Type != expectedOrigin {
		return false
	}
	zero := window[0].Price.FromFloat(0)
	for leg := range len(window) - 1 {
		if window[leg].Type == window[leg+1].Type {
			return false
		}
		delta := window[leg+1].Price.Sub(window[leg].Price)
		signed := delta
		if direction == ElliottWaveBearish {
			signed = delta.Negate()
		}
		positive := leg%2 == 0
		if leg >= g.SegmentLegs[0] {
			positive = (leg-g.SegmentLegs[0])%2 != 0
		}
		if signed.IsZero() {
			if complete || leg < len(window)-2 {
				return false
			}
		} else if positive {
			if !zero.Less(signed) {
				return false
			}
		} else if !signed.Less(zero) {
			return false
		}
	}
	return len(window) <= g.SegmentLegs[0] || g.matchesSegmentJunction(window)
}

func (g ElliottAlternativeGrammar) matchesSegmentJunction(window []ElliottConfirmedPivot) bool {
	junction := g.SegmentLegs[0]
	junctionType := window[junction].Type
	junctionPrice := window[junction].Price
	for pivot := range junction {
		previous := window[pivot]
		if previous.Type != junctionType {
			continue
		}
		moreExtreme := junctionPrice.Less(previous.Price)
		if junctionType == PivotHigh {
			moreExtreme = previous.Price.Less(junctionPrice)
		}
		if !moreExtreme {
			return false
		}
	}
	return true
}

func elliottTopologyStabilityLabels(analysis ElliottTopologyAnalysis) (map[string]bool, error) {
	labels := map[string]bool{}
	switch analysis.Status {
	case ElliottTopologyComplete:
		candidate := analysis.Candidates[0]
		labels[candidate.Direction.String()+":"+strconv.Itoa(candidate.StartBarIndex())+"-"+strconv.Itoa(candidate.EndBarIndex())] = true
	case ElliottTopologyAmbiguous:
		for _, candidate := range analysis.Candidates {
			labels[candidate.Direction.String()+":"+strconv.Itoa(candidate.StartBarIndex())+"-"+strconv.Itoa(candidate.EndBarIndex())] = true
		}
	case ElliottTopologyForming:
		direction := "UNKNOWN"
		if analysis.Direction != nil {
			direction = analysis.Direction.String()
		}
		labels["forming:"+direction+":"+strconv.Itoa(analysis.FormingStartBarIndex)+"-"+strconv.Itoa(analysis.FormingEndBarIndex)] = true
	case ElliottTopologyInvalidated:
		labels["invalidated:"+analysis.Explanation] = true
	case ElliottTopologyInsufficientHistory:
		labels["insufficient-history"] = true
	case ElliottTopologyNoMatch:
	default:
		return nil, fmt.Errorf("未处理的拓扑状态：%d", analysis.Status)
	}
	return labels, nil
}

type elliottRuleCounter struct {
	id                 string
	evaluationCount    int64
	passCount          int64
	failCount          int64
	pendingCount       int64
	unavailableCount   int64
	notApplicableCount int64
	scoredCount        int64
	scoreSum           float64
	scoreMin           float64
	scoreMax           float64
}

func newElliottRuleCounter(id string) *elliottRuleCounter {
	return &elliottRuleCounter{id: id, scoreMin: math.Inf(1), scoreMax: math.Inf(-1)}
}

func (c *elliottRuleCounter) scoreMean() float64 {
	if c.scoredCount == 0 {
		return math.NaN()
	}
	return math.Max(c.scoreMin, math.Min(c.scoreMax, c.scoreSum/float64(c.scoredCount)))
}

func (c *elliottRuleCounter) mergeFrom(other *elliottRuleCounter) {
	c.evaluationCount += other.evaluationCount
	c.passCount += other.passCount
	c.failCount += other.failCount
	c.pendingCount += other.pendingCount
	c.unavailableCount += other.unavailableCount
	c.notApplicableCount += other.notApplicableCount
	c.scoredCount += other.scoredCount
	c.scoreSum += other.scoreSum
	c.scoreMin = math.Min(c.scoreMin, other.scoreMin)
	c.scoreMax = math.Max(c.scoreMax, other.scoreMax)
}

func (c *elliottRuleCounter) toMetrics() (ElliottStudyRuleMetrics, error) {
	passRate := math.NaN()
	if c.evaluationCount != 0 {
		passRate = float64(c.passCount) / float64(c.evaluationCount)
	}
	scoreMean := c.scoreMean()
	scoreMin, scoreMax := math.NaN(), math.NaN()
	if c.scoredCount != 0 {
		scoreMin, scoreMax = c.scoreMin, c.scoreMax
	}
	return NewElliottStudyRuleMetrics(ElliottStudyRuleMetrics{
		RuleID: c.id, EvaluationCount: c.evaluationCount, PassCount: c.passCount, FailCount: c.failCount,
		PendingCount: c.pendingCount, UnavailableCount: c.unavailableCount, NotApplicableCount: c.notApplicableCount,
		PassRate: passRate, ScoredCount: c.scoredCount, ScoreMean: scoreMean, ScoreMin: scoreMin, ScoreMax: scoreMax,
	})
}

type elliottMetricAccumulator struct {
	ruleCounters               []*elliottRuleCounter
	ambiguousEvidence          *[]ElliottStudyAmbiguousCandidateEvidence
	evaluationCount            int64
	completeCount              int64
	formingCount               int64
	ambiguousCount             int64
	noMatchCount               int64
	invalidatedCount           int64
	insufficientHistoryCount   int64
	evidenceEvaluationCount    int64
	evidencePassCount          int64
	evidenceFailCount          int64
	evidencePendingCount       int64
	evidenceUnavailableCount   int64
	evidenceNotApplicableCount int64
	jointEvaluationCount       int64
	jointPassCount             int64
	confirmationLagSum         float64
	confirmationLagCount       int64
	stabilitySum               float64
	stabilityCount             int64
	previousLabels             map[string]bool
	hasPreviousLabels          bool
	firstIndex                 int
	lastIndex                  int
}

func newElliottMetricAccumulator(activeRules []ElliottRelationshipRule, ambiguousEvidence *[]ElliottStudyAmbiguousCandidateEvidence) *elliottMetricAccumulator {
	counters := make([]*elliottRuleCounter, len(activeRules))
	for i, rule := range activeRules {
		counters[i] = newElliottRuleCounter(rule.ID())
	}
	return &elliottMetricAccumulator{
		ruleCounters: counters, ambiguousEvidence: ambiguousEvidence,
		firstIndex: math.MaxInt32, lastIndex: math.MinInt32,
	}
}

func newElliottMetricAccumulators(activeRules []ElliottRelationshipRule, partitions ElliottStudyPartitions, ambiguousEvidence *[]ElliottStudyAmbiguousCandidateEvidence) []*elliottMetricAccumulator {
	accumulators := make([]*elliottMetricAccumulator, len(partitions.Entries))
	for i := range accumulators {
		accumulators[i] = newElliottMetricAccumulator(activeRules, ambiguousEvidence)
	}
	return accumulators
}

func (a *elliottMetricAccumulator) record(analysis ElliottTopologyAnalysis, index int, activeRules []ElliottRelationshipRule, series *Series, candidateEvidence [][]ElliottRuleEvidence) error {
	a.evaluationCount++
	a.firstIndex = min(a.firstIndex, index)
	a.lastIndex = max(a.lastIndex, index)
	labels, err := elliottTopologyStabilityLabels(analysis)
	if err != nil {
		return err
	}
	a.updateStability(labels)
	switch analysis.Status {
	case ElliottTopologyComplete:
		a.completeCount++
		candidate := analysis.Candidates[0]
		lag := 0.0
		for _, pivot := range candidate.Pivots {
			lag += float64(max(0, pivot.ConfirmationIndex-pivot.PivotIndex))
		}
		a.confirmationLagSum += lag / float64(len(candidate.Pivots))
		a.confirmationLagCount++
		var evidence []ElliottRuleEvidence
		if candidateEvidence == nil {
			evidence, err = elliottEvaluateRuleEvidence(candidate, activeRules, series)
			if err != nil {
				return err
			}
		} else {
			evidence = candidateEvidence[0]
		}
		a.recordRules(evidence)
	case ElliottTopologyForming:
		a.formingCount++
	case ElliottTopologyAmbiguous:
		a.ambiguousCount++
		if a.ambiguousEvidence != nil {
			for candidateIndex, candidate := range analysis.Candidates {
				var evidence []ElliottRuleEvidence
				if candidateEvidence == nil {
					evidence, err = elliottEvaluateRuleEvidence(candidate, activeRules, series)
					if err != nil {
						return err
					}
				} else {
					evidence = candidateEvidence[candidateIndex]
				}
				entry, err := NewElliottStudyAmbiguousCandidateEvidence(index, candidate, evidence)
				if err != nil {
					return err
				}
				*a.ambiguousEvidence = append(*a.ambiguousEvidence, entry)
			}
		}
	case ElliottTopologyNoMatch:
		a.noMatchCount++
	case ElliottTopologyInvalidated:
		a.invalidatedCount++
	case ElliottTopologyInsufficientHistory:
		a.insufficientHistoryCount++
	default:
		return fmt.Errorf("未处理的拓扑状态：%d", analysis.Status)
	}
	return nil
}

func (a *elliottMetricAccumulator) recordAlternative(index int, complete, ambiguous, forming bool, label string, labels map[string]bool) {
	a.evaluationCount++
	a.firstIndex = min(a.firstIndex, index)
	a.lastIndex = max(a.lastIndex, index)
	switch {
	case complete:
		a.completeCount++
	case ambiguous:
		a.ambiguousCount++
	case forming:
		a.formingCount++
	case label == "insufficient-history":
		a.insufficientHistoryCount++
	default:
		a.noMatchCount++
	}
	a.updateStability(labels)
}

func (a *elliottMetricAccumulator) recordInsufficientHistory(index int) {
	a.evaluationCount++
	a.firstIndex = min(a.firstIndex, index)
	a.lastIndex = max(a.lastIndex, index)
	a.insufficientHistoryCount++
	a.updateStability(map[string]bool{"insufficient-history": true})
}

func (a *elliottMetricAccumulator) recordRules(evidence []ElliottRuleEvidence) {
	if len(evidence) == 0 {
		return
	}
	allRulesPass := true
	for i, item := range evidence {
		a.evidenceEvaluationCount++
		if item.State != ElliottEvidencePass {
			allRulesPass = false
		}
		counter := a.ruleCounters[i]
		switch item.State {
		case ElliottEvidencePass:
			a.evidencePassCount++
			counter.passCount++
			if item.Score != nil {
				score := *item.Score
				counter.scoredCount++
				counter.scoreSum += score
				counter.scoreMin = math.Min(counter.scoreMin, score)
				counter.scoreMax = math.Max(counter.scoreMax, score)
			}
		case ElliottEvidenceFail:
			a.evidenceFailCount++
			counter.failCount++
		case ElliottEvidencePending:
			a.evidencePendingCount++
			counter.pendingCount++
		case ElliottEvidenceUnavailable:
			a.evidenceUnavailableCount++
			counter.unavailableCount++
		case ElliottEvidenceNotApplicable:
			a.evidenceNotApplicableCount++
			counter.notApplicableCount++
		}
		counter.evaluationCount++
	}
	a.jointEvaluationCount++
	if allRulesPass {
		a.jointPassCount++
	}
}

func (a *elliottMetricAccumulator) updateStability(labels map[string]bool) {
	current := maps.Clone(labels)
	if a.hasPreviousLabels {
		union := maps.Clone(a.previousLabels)
		intersection := 0
		for label := range current {
			if a.previousLabels[label] {
				intersection++
			} else {
				union[label] = true
			}
		}
		if len(union) == 0 {
			a.stabilitySum += 1
		} else {
			a.stabilitySum += float64(intersection) / float64(len(union))
		}
		a.stabilityCount++
	}
	a.previousLabels = current
	a.hasPreviousLabels = true
}

func (a *elliottMetricAccumulator) mergeFrom(other *elliottMetricAccumulator) {
	a.evaluationCount += other.evaluationCount
	a.firstIndex = min(a.firstIndex, other.firstIndex)
	a.lastIndex = max(a.lastIndex, other.lastIndex)
	a.completeCount += other.completeCount
	a.ambiguousCount += other.ambiguousCount
	a.formingCount += other.formingCount
	a.noMatchCount += other.noMatchCount
	a.invalidatedCount += other.invalidatedCount
	a.insufficientHistoryCount += other.insufficientHistoryCount
	a.confirmationLagSum += other.confirmationLagSum
	a.confirmationLagCount += other.confirmationLagCount
	a.stabilitySum += other.stabilitySum
	a.stabilityCount += other.stabilityCount
	a.evidenceEvaluationCount += other.evidenceEvaluationCount
	a.evidencePassCount += other.evidencePassCount
	a.evidenceFailCount += other.evidenceFailCount
	a.evidencePendingCount += other.evidencePendingCount
	a.evidenceUnavailableCount += other.evidenceUnavailableCount
	a.evidenceNotApplicableCount += other.evidenceNotApplicableCount
	a.jointEvaluationCount += other.jointEvaluationCount
	a.jointPassCount += other.jointPassCount
	for i := range min(len(a.ruleCounters), len(other.ruleCounters)) {
		a.ruleCounters[i].mergeFrom(other.ruleCounters[i])
	}
}

func elliottMetricRatioLong(numerator, denominator int64) float64 {
	if denominator == 0 {
		return math.NaN()
	}
	return float64(numerator) / float64(denominator)
}

func elliottMetricRatioFloat(numerator float64, denominator int64) float64 {
	if denominator == 0 {
		return math.NaN()
	}
	return numerator / float64(denominator)
}

func (a *elliottMetricAccumulator) toMetrics(partition string) (ElliottStudyPartitionMetrics, error) {
	rules := make([]ElliottStudyRuleMetrics, len(a.ruleCounters))
	for i, counter := range a.ruleCounters {
		metrics, err := counter.toMetrics()
		if err != nil {
			return ElliottStudyPartitionMetrics{}, err
		}
		rules[i] = metrics
	}
	firstIndex, lastIndex := -1, -1
	if a.firstIndex != math.MaxInt32 {
		firstIndex = a.firstIndex
	}
	if a.lastIndex != math.MinInt32 {
		lastIndex = a.lastIndex
	}
	return NewElliottStudyPartitionMetrics(ElliottStudyPartitionMetrics{
		Partition: partition, FromIndex: firstIndex, ToIndex: lastIndex,
		EvaluationCount: a.evaluationCount, CompleteCount: a.completeCount, FormingCount: a.formingCount,
		AmbiguousCount: a.ambiguousCount, NoMatchCount: a.noMatchCount, InvalidatedCount: a.invalidatedCount,
		InsufficientHistoryCount: a.insufficientHistoryCount,
		CompleteOccupancyRate:    elliottMetricRatioLong(a.completeCount, a.evaluationCount),
		AmbiguousRate:            elliottMetricRatioLong(a.ambiguousCount, a.evaluationCount),
		NoMatchRate:              elliottMetricRatioLong(a.noMatchCount, a.evaluationCount),
		ConfirmationLagBars:      elliottMetricRatioFloat(a.confirmationLagSum, a.confirmationLagCount),
		LabelStabilityJaccard:    elliottMetricRatioFloat(a.stabilitySum, a.stabilityCount),
		EvidenceEvaluationCount:  a.evidenceEvaluationCount, EvidencePassCount: a.evidencePassCount,
		EvidenceFailCount: a.evidenceFailCount, EvidencePendingCount: a.evidencePendingCount,
		EvidenceUnavailableCount: a.evidenceUnavailableCount, EvidenceNotApplicableCount: a.evidenceNotApplicableCount,
		EvidencePassRate:     elliottMetricRatioLong(a.evidencePassCount, a.evidenceEvaluationCount),
		JointEvaluationCount: a.jointEvaluationCount, JointPassCount: a.jointPassCount,
		JointPassRate: elliottMetricRatioLong(a.jointPassCount, a.jointEvaluationCount), Rules: rules,
	})
}

func elliottStudyMetrics(accumulators []*elliottMetricAccumulator, partitions ElliottStudyPartitions) ([]ElliottStudyPartitionMetrics, error) {
	metrics := make([]ElliottStudyPartitionMetrics, len(accumulators))
	for i, accumulator := range accumulators {
		value, err := accumulator.toMetrics(partitions.Entries[i].Name)
		if err != nil {
			return nil, err
		}
		metrics[i] = value
	}
	return metrics, nil
}

func elliottStudyMemberMetrics(memberAccumulators [][]*elliottMetricAccumulator, partitions ElliottStudyPartitions, memberIndexOffset int) ([]ElliottStudyNullMemberMetrics, error) {
	metrics := make([]ElliottStudyNullMemberMetrics, 0, len(memberAccumulators)*len(partitions.Entries))
	for memberIndex, perPartition := range memberAccumulators {
		for partitionIndex, accumulator := range perPartition {
			partitionName := partitions.Entries[partitionIndex].Name
			value, err := accumulator.toMetrics(partitionName)
			if err != nil {
				return nil, err
			}
			entry, err := NewElliottStudyNullMemberMetrics(memberIndex+memberIndexOffset, partitionName, []ElliottStudyPartitionMetrics{value})
			if err != nil {
				return nil, err
			}
			metrics = append(metrics, entry)
		}
	}
	return metrics, nil
}
