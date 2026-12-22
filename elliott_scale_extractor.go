package ta

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const ElliottScaleEvidenceCacheLimit = 4096

// ElliottScaleExtractorIdentity 为提取出的候选提供与观察轨迹共享的稳定身份。
type ElliottScaleExtractorIdentity interface {
	Key(candidate ElliottTopologyCandidate) string
	Version(candidate ElliottTopologyCandidate, evidence []ElliottRuleEvidence) string
}

// ElliottScaleParent 是具有稳定键和版本的父级候选。
type ElliottScaleParent struct {
	Candidate ElliottTopologyCandidate
	Key       string
	Version   string
}

// ElliottScaleExtractorResult 是一次父子量表提取的确定结果。
type ElliottScaleExtractorResult struct {
	Edges                      []ElliottScaleEdge
	LegsChecked                int
	DecompositionLegsTruncated int
}

// ElliottScaleRelationExtractor 在光标位置分类父候选的分支与更细量表已确认枢轴之间的关系。
type ElliottScaleRelationExtractor struct {
	policy       ElliottScalePolicy
	childRules   []ElliottRelationshipRule
	identity     ElliottScaleExtractorIdentity
	analyzer     *ElliottTopologyAnalyzer
	evidence     map[string][]ElliottRuleEvidence
	evidenceFIFO []string
}

// NewElliottScaleRelationExtractor 创建有界、确定性的量表关系提取器。
func NewElliottScaleRelationExtractor(policy ElliottScalePolicy, childRules []ElliottRelationshipRule, identity ElliottScaleExtractorIdentity) (*ElliottScaleRelationExtractor, error) {
	if identity == nil {
		return nil, errors.New("量表关系提取器需要候选身份提供器")
	}
	if policy.ChildGrammars == nil || policy.EdgeCap < 1 || policy.MaxDecompositionsPerLeg < 1 || policy.NodeBudgetPerLeg < 1 {
		return nil, errors.New("量表关系提取器需要有效的策略")
	}
	rules := slices.Clone(childRules)
	for _, rule := range rules {
		if rule == nil {
			return nil, errors.New("子规则列表不能包含空规则")
		}
	}
	return &ElliottScaleRelationExtractor{
		policy:     policy,
		childRules: rules,
		identity:   identity,
		analyzer:   NewElliottTopologyAnalyzer(),
		evidence:   map[string][]ElliottRuleEvidence{},
	}, nil
}

// Extract 提取一对相邻量表之间的全部关系边以及搜索记账。
func (e *ElliottScaleRelationExtractor) Extract(parentScale, childScale ElliottScale, parents []ElliottScaleParent, childTape []ElliottConfirmedPivot, series *Series) (ElliottScaleExtractorResult, error) {
	if parentScale.Name == childScale.Name {
		return ElliottScaleExtractorResult{}, fmt.Errorf("拒绝同量表链接：%s", parentScale.Name)
	}
	if childScale.Rank <= parentScale.Rank {
		return ElliottScaleExtractorResult{}, fmt.Errorf("拒绝反向量表链接：%s -> %s 必须由粗到细", parentScale.Name, childScale.Name)
	}
	edges := []ElliottScaleEdge{}
	legsChecked := 0
	truncatedLegs := 0
	for _, parent := range parents {
		if parent.Candidate.Grammar > ElliottCycle53Grammar || parent.Candidate.Direction > ElliottWaveBearish {
			return ElliottScaleExtractorResult{}, errors.New("父候选语法或方向无效")
		}
		if err := ValidateElliottTopologyPivots(parent.Candidate.Grammar, parent.Candidate.Pivots); err != nil {
			return ElliottScaleExtractorResult{}, fmt.Errorf("父候选枢轴无效：%w", err)
		}
	}
	ordered := slices.Clone(parents)
	slices.SortStableFunc(ordered, func(first, second ElliottScaleParent) int {
		if result := cmp.Compare(first.Candidate.StartBarIndex(), second.Candidate.StartBarIndex()); result != 0 {
			return result
		}
		return cmp.Compare(first.Key, second.Key)
	})
	for _, parent := range ordered {
		if parent.Candidate.Grammar != e.policy.ParentGrammar {
			continue
		}
		for leg := range parent.Candidate.Grammar.LegCount() {
			legsChecked++
			truncated, err := e.relateLeg(parentScale, childScale, parent, leg, childTape, series, &edges)
			if err != nil {
				return ElliottScaleExtractorResult{}, err
			}
			if truncated {
				truncatedLegs++
			}
		}
	}
	return ElliottScaleExtractorResult{Edges: slices.Clone(edges), LegsChecked: legsChecked, DecompositionLegsTruncated: truncatedLegs}, nil
}

func (e *ElliottScaleRelationExtractor) relateLeg(parentScale, childScale ElliottScale, parent ElliottScaleParent, leg int, tape []ElliottConfirmedPivot, series *Series, out *[]ElliottScaleEdge) (bool, error) {
	candidate := parent.Candidate
	start := candidate.Pivots[leg]
	end := candidate.Pivots[leg+1]
	context := elliottScaleLegContext{
		parentScale: parentScale,
		childScale:  childScale,
		parent:      parent,
		leg:         leg,
		start:       start,
		end:         end,
		witnesses:   elliottScaleAnchorWitnesses(tape, start, end),
	}
	startPosition := elliottScalePositionOf(tape, start.PivotIndex)
	endPosition := elliottScalePositionOf(tape, end.PivotIndex)
	var atStart, atEnd *ElliottConfirmedPivot
	if startPosition >= 0 {
		value := tape[startPosition]
		atStart = &value
	}
	if endPosition >= 0 {
		value := tape[endPosition]
		atEnd = &value
	}
	startExact := atStart != nil && elliottScaleSameAnchor(*atStart, start)
	endExact := atEnd != nil && elliottScaleSameAnchor(*atEnd, end)
	inside := elliottScaleInterior(tape, start.PivotIndex, end.PivotIndex)

	anchorPredicates := []ElliottScalePredicate{
		elliottScaleAnchorPredicate("start-anchor", start, atStart, startExact),
	}
	tapeReachedEnd := len(tape) > 0 && tape[len(tape)-1].PivotIndex >= end.PivotIndex
	if endExact || atEnd != nil || tapeReachedEnd {
		anchorPredicates = append(anchorPredicates, elliottScaleAnchorPredicate("end-anchor", end, atEnd, endExact))
	} else {
		last := "none"
		if len(tape) > 0 {
			last = strconv.Itoa(tape[len(tape)-1].PivotIndex)
		}
		anchorPredicates = append(anchorPredicates, ElliottScalePredicate{
			ID: "end-anchor", State: ElliottEvidencePending,
			Detail: "child tape ends at bar " + last + " before parent end anchor " + elliottScaleDescribePivot(end),
		})
	}

	if (atStart != nil && !startExact) || (atEnd != nil && !endExact) {
		edge, err := context.edge(ElliottScaleNotNested, nil, inside, anchorPredicates, "", "", nil)
		if err != nil {
			return false, err
		}
		*out = append(*out, edge)
		return false, nil
	}
	grammars := slices.Clone(e.policy.ChildGrammars(candidate.Grammar, leg))
	if len(grammars) == 0 {
		if len(inside) > 0 {
			predicates := slices.Clone(anchorPredicates)
			predicates = append(predicates, ElliottScalePredicate{
				ID: "child-grammar", State: ElliottEvidenceNotApplicable,
				Detail: "no child grammar is declared for parent leg " + strconv.Itoa(leg+1),
			})
			edge, err := context.edge(ElliottScaleContainedOnly, nil, inside, predicates, "", "", nil)
			if err != nil {
				return false, err
			}
			*out = append(*out, edge)
		}
		return false, nil
	}
	for _, grammar := range grammars {
		if grammar > ElliottCycle53Grammar {
			return false, errors.New("子语法声明无效")
		}
	}
	if !startExact {
		if len(inside) > 0 {
			grammar := grammars[0]
			edge, err := context.edge(ElliottScaleContainedOnly, &grammar, inside, anchorPredicates, "", "", nil)
			if err != nil {
				return false, err
			}
			*out = append(*out, edge)
		}
		return false, nil
	}
	if !endExact {
		if tapeReachedEnd {
			grammar := grammars[0]
			edge, err := context.edge(ElliottScaleNotNested, &grammar, inside, anchorPredicates, "", "", nil)
			if err != nil {
				return false, err
			}
			*out = append(*out, edge)
			return false, nil
		}
		for _, grammar := range grammars {
			edge, err := e.pending(context, grammar, start, inside, anchorPredicates)
			if err != nil {
				return false, err
			}
			*out = append(*out, edge)
		}
		return false, nil
	}
	truncated := false
	for _, grammar := range grammars {
		found, wasTruncated := e.decompositions(grammar, *atStart, inside, *atEnd)
		truncated = truncated || wasTruncated
		if len(found) == 0 && wasTruncated {
			predicates := slices.Clone(anchorPredicates)
			predicates = append(predicates, ElliottScalePredicate{
				ID: "interior-shape", State: ElliottEvidenceUnavailable,
				Detail: "bounded " + grammar.String() + " search over " + strconv.Itoa(len(inside)) + " interior pivots stopped at its budget before finding a sequence",
			})
			value := grammar
			edge, err := context.edge(ElliottScaleContainedOnly, &value, inside, predicates, "", "", nil)
			if err != nil {
				return false, err
			}
			*out = append(*out, edge)
			continue
		}
		if len(found) == 0 {
			predicates := slices.Clone(anchorPredicates)
			predicates = append(predicates, ElliottScalePredicate{
				ID: "interior-shape", State: ElliottEvidenceFail,
				Detail: "no " + e.policy.Interior.String() + " ordered " + grammar.String() + " sequence from " + elliottScaleDescribePivot(start) + " to " + elliottScaleDescribePivot(end) + " among " + strconv.Itoa(len(inside)) + " interior pivots",
			})
			state := ElliottScaleConflictingEvidence
			if len(inside) == 0 {
				state = ElliottScaleNotNested
			}
			value := grammar
			edge, err := context.edge(state, &value, inside, predicates, "", "", nil)
			if err != nil {
				return false, err
			}
			*out = append(*out, edge)
			continue
		}
		for _, child := range found {
			edge, err := e.decomposed(context, grammar, child, anchorPredicates, series)
			if err != nil {
				return false, err
			}
			*out = append(*out, edge)
		}
	}
	return truncated, nil
}

func elliottScaleAnchorWitnesses(tape []ElliottConfirmedPivot, start, end ElliottConfirmedPivot) []ElliottConfirmedPivot {
	witnesses := make([]ElliottConfirmedPivot, 0, 3)
	if position := elliottScalePositionOf(tape, start.PivotIndex); position >= 0 {
		witnesses = append(witnesses, tape[position])
	}
	if position := elliottScalePositionOf(tape, end.PivotIndex); position >= 0 {
		witnesses = append(witnesses, tape[position])
	} else {
		for _, pivot := range tape {
			if pivot.PivotIndex > end.PivotIndex {
				witnesses = append(witnesses, pivot)
				break
			}
		}
	}
	return witnesses
}

func (e *ElliottScaleRelationExtractor) pending(context elliottScaleLegContext, grammar ElliottTopologyGrammar, start ElliottConfirmedPivot, inside []ElliottConfirmedPivot, anchorPredicates []ElliottScalePredicate) (ElliottScaleEdge, error) {
	predicates := slices.Clone(anchorPredicates)
	prefixBroken := false
	if e.policy.Interior == ElliottScaleContiguous && len(inside) > 0 {
		prefix := make([]ElliottConfirmedPivot, 0, len(inside)+1)
		prefix = append(prefix, start)
		prefix = append(prefix, inside...)
		prefixBroken = !e.anyDirectionMatchesPrefix(grammar, prefix)
	}
	if prefixBroken {
		predicates = append(predicates, ElliottScalePredicate{
			ID: "interior-shape", State: ElliottEvidenceFail,
			Detail: "interior pivots already contradict an ordered " + grammar.String() + " prefix",
		})
		value := grammar
		return context.edge(ElliottScaleConflictingEvidence, &value, inside, predicates, "", "", nil)
	}
	predicates = append(predicates, ElliottScalePredicate{
		ID: "interior-shape", State: ElliottEvidencePending,
		Detail: strconv.Itoa(len(inside)) + " interior pivots confirmed; " + grammar.String() + " is not yet decidable",
	})
	value := grammar
	return context.edge(ElliottScalePendingConfirmation, &value, inside, predicates, "", "", nil)
}

func (e *ElliottScaleRelationExtractor) decomposed(context elliottScaleLegContext, grammar ElliottTopologyGrammar, child ElliottTopologyCandidate, anchorPredicates []ElliottScalePredicate, series *Series) (ElliottScaleEdge, error) {
	predicates := slices.Clone(anchorPredicates)
	predicates = append(predicates, ElliottScalePredicate{
		ID: "interior-shape", State: ElliottEvidencePass,
		Detail: grammar.String() + " " + child.Direction.String() + " over child bars " + strconv.Itoa(child.StartBarIndex()) + "-" + strconv.Itoa(child.EndBarIndex()) + " with " + strconv.Itoa(len(child.Pivots)-2) + " interior pivots (" + e.policy.Interior.String() + ")",
	})
	childKey := e.identity.Key(child)
	evidence, cached := e.evidence[childKey]
	evaluated := evidence
	if !cached {
		var err error
		evaluated, err = e.evaluateRules(child, series)
		if err != nil {
			return ElliottScaleEdge{}, err
		}
		e.cacheEvidence(childKey, evaluated)
	}
	failed, pending, unavailable := false, false, false
	for _, result := range evaluated {
		predicates = append(predicates, ElliottScalePredicate{ID: "rule:" + result.RuleID, State: result.State, Detail: result.Explanation})
		failed = failed || result.State == ElliottEvidenceFail
		pending = pending || result.State == ElliottEvidencePending
		unavailable = unavailable || result.State == ElliottEvidenceUnavailable
	}
	state := ElliottScaleSubdivisionSupported
	if failed {
		state = ElliottScaleConflictingEvidence
	} else if pending {
		state = ElliottScalePendingConfirmation
	} else if unavailable {
		state = ElliottScaleContainedOnly
	}
	value := grammar
	return context.edge(state, &value, child.Pivots[1:len(child.Pivots)-1], predicates, childKey, e.identity.Version(child, evaluated), child.Pivots)
}

func (e *ElliottScaleRelationExtractor) evaluateRules(child ElliottTopologyCandidate, series *Series) ([]ElliottRuleEvidence, error) {
	evidence := make([]ElliottRuleEvidence, len(e.childRules))
	for i, rule := range e.childRules {
		result := rule.EvaluateOnSeries(child, series)
		if rule.ID() != result.RuleID {
			return nil, fmt.Errorf("规则证据编号不匹配：规则 %s 返回了 %s", rule.ID(), result.RuleID)
		}
		evidence[i] = result
	}
	return slices.Clone(evidence), nil
}

func (e *ElliottScaleRelationExtractor) cacheEvidence(key string, evidence []ElliottRuleEvidence) {
	if len(e.evidenceFIFO) >= ElliottScaleEvidenceCacheLimit {
		delete(e.evidence, e.evidenceFIFO[0])
		e.evidenceFIFO = e.evidenceFIFO[1:]
	}
	e.evidence[key] = slices.Clone(evidence)
	e.evidenceFIFO = append(e.evidenceFIFO, key)
}

func (e *ElliottScaleRelationExtractor) decompositions(grammar ElliottTopologyGrammar, start ElliottConfirmedPivot, inside []ElliottConfirmedPivot, end ElliottConfirmedPivot) ([]ElliottTopologyCandidate, bool) {
	interiorCount := grammar.RequiredPivots() - 2
	found := []ElliottTopologyCandidate{}
	if e.policy.Interior == ElliottScaleContiguous {
		if len(inside) == interiorCount {
			sequence := make([]ElliottConfirmedPivot, 0, grammar.RequiredPivots())
			sequence = append(sequence, start)
			sequence = append(sequence, inside...)
			sequence = append(sequence, end)
			if candidate, ok := e.shaped(grammar, sequence); ok {
				found = append(found, candidate)
			}
		}
		return found, false
	}
	if len(inside) < interiorCount {
		return found, false
	}
	search := elliottScaleDecompositionSearch{
		policy:        e.policy,
		analyzer:      e.analyzer,
		grammar:       grammar,
		start:         start,
		end:           end,
		inside:        inside,
		interiorCount: interiorCount,
		found:         found,
	}
	search.run(0, make([]ElliottConfirmedPivot, 0, interiorCount))
	return search.found, search.truncated
}

type elliottScaleDecompositionSearch struct {
	policy        ElliottScalePolicy
	analyzer      *ElliottTopologyAnalyzer
	grammar       ElliottTopologyGrammar
	start         ElliottConfirmedPivot
	end           ElliottConfirmedPivot
	inside        []ElliottConfirmedPivot
	interiorCount int
	found         []ElliottTopologyCandidate
	nodes         int
	truncated     bool
}

func (s *elliottScaleDecompositionSearch) run(from int, chosen []ElliottConfirmedPivot) {
	if s.truncated {
		return
	}
	s.nodes++
	if s.nodes > s.policy.NodeBudgetPerLeg {
		s.truncated = true
		return
	}
	if len(chosen) == s.interiorCount {
		if chosen[len(chosen)-1].Type == s.end.Type {
			return
		}
		sequence := make([]ElliottConfirmedPivot, 0, s.grammar.RequiredPivots())
		sequence = append(sequence, s.start)
		sequence = append(sequence, chosen...)
		sequence = append(sequence, s.end)
		if candidate, ok := s.analyzer.ShapedCandidate(s.grammar, ElliottWaveBullish, sequence); ok {
			if len(s.found) == s.policy.MaxDecompositionsPerLeg {
				s.truncated = true
				return
			}
			s.found = append(s.found, candidate)
		} else if candidate, ok := s.analyzer.ShapedCandidate(s.grammar, ElliottWaveBearish, sequence); ok {
			if len(s.found) == s.policy.MaxDecompositionsPerLeg {
				s.truncated = true
				return
			}
			s.found = append(s.found, candidate)
		}
		return
	}
	previous := s.start
	if len(chosen) > 0 {
		previous = chosen[len(chosen)-1]
	}
	remaining := s.interiorCount - len(chosen)
	for i := from; i+remaining <= len(s.inside); i++ {
		next := s.inside[i]
		if next.Type == previous.Type {
			continue
		}
		chosen = append(chosen, next)
		s.run(i+1, chosen)
		chosen = chosen[:len(chosen)-1]
		if s.truncated {
			return
		}
	}
}

func (e *ElliottScaleRelationExtractor) shaped(grammar ElliottTopologyGrammar, sequence []ElliottConfirmedPivot) (ElliottTopologyCandidate, bool) {
	for _, direction := range []ElliottWaveDirection{ElliottWaveBullish, ElliottWaveBearish} {
		if candidate, ok := e.analyzer.ShapedCandidate(grammar, direction, sequence); ok {
			return candidate, true
		}
	}
	return ElliottTopologyCandidate{}, false
}

func (e *ElliottScaleRelationExtractor) anyDirectionMatchesPrefix(grammar ElliottTopologyGrammar, prefix []ElliottConfirmedPivot) bool {
	for _, direction := range []ElliottWaveDirection{ElliottWaveBullish, ElliottWaveBearish} {
		if e.analyzer.MatchesPartialShape(grammar, direction, prefix) {
			return true
		}
	}
	return false
}

func elliottScaleSameAnchor(child, parent ElliottConfirmedPivot) bool {
	return child.PivotIndex == parent.PivotIndex && child.Type == parent.Type && child.Price.Equal(parent.Price)
}

func elliottScaleAnchorPredicate(id string, parentAnchor ElliottConfirmedPivot, childPivot *ElliottConfirmedPivot, exact bool) ElliottScalePredicate {
	if exact {
		return ElliottScalePredicate{ID: id, State: ElliottEvidencePass, Detail: "child pivot matches parent anchor " + elliottScaleDescribePivot(parentAnchor)}
	}
	if childPivot == nil {
		return ElliottScalePredicate{ID: id, State: ElliottEvidenceFail, Detail: "child tape has no pivot at parent anchor " + elliottScaleDescribePivot(parentAnchor)}
	}
	return ElliottScalePredicate{ID: id, State: ElliottEvidenceFail, Detail: "child pivot " + elliottScaleDescribePivot(*childPivot) + " differs from parent anchor " + elliottScaleDescribePivot(parentAnchor)}
}

func elliottScalePivotTypeName(pivotType PivotType) string {
	if pivotType == PivotHigh {
		return "HIGH"
	}
	if pivotType == PivotLow {
		return "LOW"
	}
	return "UNKNOWN"
}

func elliottScaleDescribePivot(pivot ElliottConfirmedPivot) string {
	return strconv.Itoa(pivot.PivotIndex) + ":" + elliottScalePivotTypeName(pivot.Type) + ":" + pivot.Price.String()
}

func elliottScalePositionOf(tape []ElliottConfirmedPivot, pivotIndex int) int {
	low, high := 0, len(tape)-1
	for low <= high {
		mid := low + (high-low)/2
		value := tape[mid].PivotIndex
		if value == pivotIndex {
			return mid
		}
		if value < pivotIndex {
			low = mid + 1
		} else {
			high = mid - 1
		}
	}
	return -1
}

func elliottScaleInterior(tape []ElliottConfirmedPivot, fromIndex, toIndex int) []ElliottConfirmedPivot {
	start := sort.Search(len(tape), func(i int) bool { return tape[i].PivotIndex > fromIndex })
	end := start
	for end < len(tape) && tape[end].PivotIndex < toIndex {
		end++
	}
	return tape[start:end]
}

type elliottScaleLegContext struct {
	parentScale ElliottScale
	childScale  ElliottScale
	parent      ElliottScaleParent
	leg         int
	start       ElliottConfirmedPivot
	end         ElliottConfirmedPivot
	witnesses   []ElliottConfirmedPivot
}

func (c elliottScaleLegContext) edge(state ElliottScaleRelationState, grammar *ElliottTopologyGrammar, used []ElliottConfirmedPivot, predicates []ElliottScalePredicate, childKey, childVersion string, fullSequence []ElliottConfirmedPivot) (ElliottScaleEdge, error) {
	var evidence []ElliottConfirmedPivot
	if len(fullSequence) == 0 {
		byIndex := map[int]ElliottConfirmedPivot{}
		for _, pivot := range used {
			byIndex[pivot.PivotIndex] = pivot
		}
		for _, pivot := range c.witnesses {
			if _, exists := byIndex[pivot.PivotIndex]; !exists {
				byIndex[pivot.PivotIndex] = pivot
			}
		}
		indexes := make([]int, 0, len(byIndex))
		for index := range maps.Keys(byIndex) {
			indexes = append(indexes, index)
		}
		slices.Sort(indexes)
		evidence = make([]ElliottConfirmedPivot, len(indexes))
		for i, index := range indexes {
			evidence[i] = byIndex[index]
		}
	} else {
		evidence = slices.Clone(fullSequence)
	}
	count := len(evidence)
	storedCount := min(count, ElliottScaleMaxStoredChildPivots)
	stored := slices.Clone(evidence[:storedCount])
	availableAt := 0
	for _, pivot := range c.parent.Candidate.Pivots {
		availableAt = max(availableAt, pivot.ConfirmationIndex)
	}
	for _, pivot := range evidence {
		availableAt = max(availableAt, pivot.ConfirmationIndex)
	}
	var identityText strings.Builder
	identityText.WriteString(c.parent.Key + "|" + strconv.Itoa(c.leg) + "|" + c.parentScale.Name + ">" + c.childScale.Name + "|")
	if grammar == nil {
		identityText.WriteString("-")
	} else {
		identityText.WriteString(grammar.String())
	}
	for _, pivot := range fullSequence {
		identityText.WriteString("|" + elliottScaleDescribePivot(pivot))
	}
	key := ElliottScaleDigest(identityText.String())
	var versionText strings.Builder
	versionText.WriteString(state.Label() + "|" + c.parent.Version + "|" + strconv.Itoa(availableAt))
	for _, predicate := range predicates {
		versionText.WriteString("|" + predicate.ID + ":" + predicate.State.String() + ":" + predicate.Detail)
	}
	version := key + "@" + ElliottScaleDigest(versionText.String())
	return NewElliottScaleEdge(ElliottScaleEdge{
		Key: key, Version: version, ParentScale: c.parentScale.Name, ChildScale: c.childScale.Name,
		ParentCandidateKey: c.parent.Key, ParentVersion: c.parent.Version,
		ParentGrammar: c.parent.Candidate.Grammar, ParentDirection: c.parent.Candidate.Direction,
		ParentLeg: c.leg, ParentStart: c.start, ParentEnd: c.end, State: state,
		ChildGrammar: grammar, ChildCandidateKey: childKey, ChildVersion: childVersion,
		ChildPivots: stored, ChildPivotCount: count, Predicates: predicates, AvailableAt: availableAt,
	})
}
