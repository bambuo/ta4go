package ta

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// ElliottCorrectiveFamilyReason 说明判决为何成为或不再成为当前观点。
type ElliottCorrectiveFamilyReason uint8

const (
	ElliottCorrectiveReasonObserved ElliottCorrectiveFamilyReason = iota
	ElliottCorrectiveReasonRevised
	ElliottCorrectiveReasonRetired
	ElliottCorrectiveReasonParentInvalidated
)

func (r ElliottCorrectiveFamilyReason) String() string {
	switch r {
	case ElliottCorrectiveReasonObserved:
		return "OBSERVED"
	case ElliottCorrectiveReasonRevised:
		return "REVISED"
	case ElliottCorrectiveReasonRetired:
		return "RETIRED"
	case ElliottCorrectiveReasonParentInvalidated:
		return "PARENT_INVALIDATED"
	default:
		return "UNKNOWN"
	}
}

// ElliottCorrectiveFamilyEvent 是活跃修正浪族判决集合中的一个不可变变化。
type ElliottCorrectiveFamilyEvent struct {
	AsOfIndex int
	Lifecycle ElliottScaleLifecycle
	Reason    ElliottCorrectiveFamilyReason
	Verdict   ElliottCorrectiveVerdict
}

// ElliottCorrectiveGroupCoverage 记录一个提取组的精确覆盖。
type ElliottCorrectiveGroupCoverage struct {
	Group    string
	Coverage ElliottScaleCoverage
}

// ElliottCorrectiveFamilyFrame 是一次改变判决集或覆盖范围的观测。
type ElliottCorrectiveFamilyFrame struct {
	Partition string
	AsOfIndex int
	AsOfTime  time.Time
	Coverage  []ElliottCorrectiveGroupCoverage
	Events    []ElliottCorrectiveFamilyEvent
}

// ElliottCorrectiveGroup 汇总共享相同父语法与子语法签名的配置。
type ElliottCorrectiveGroup struct {
	ID            string
	ParentGrammar ElliottTopologyGrammar
	ChildGrammars []ElliottTopologyGrammar
	Specs         []ElliottCorrectiveSpec
}

// ElliottCorrectiveInteriorRejection 是拒绝跳过内部锚点策略的说明前缀。
const ElliottCorrectiveInteriorRejection = "修正浪族实验要求连续子细分（contiguous）：内部锚点必须连续，因为族子序列不能跳过枢轴"

// ElliottCorrectiveFamilyStudy 对每个选定的修正浪族配置逐根 K 线构建因果判决。
type ElliottCorrectiveFamilyStudy struct {
	scales          []ElliottScale
	inputs          []ElliottScaleInput
	groups          []ElliottCorrectiveGroup
	childRules      []ElliottRelationshipRule
	policies        []ElliottScalePolicy
	maxCompositions int
	partitions      ElliottStudyPartitions
	identity        ElliottScaleExtractorIdentity
}

// ElliottCorrectiveGroupID 返回配置提取签名的稳定身份。
func ElliottCorrectiveGroupID(profile ElliottCorrectiveProfile) string {
	normalize := func(grammar ElliottTopologyGrammar) string {
		return strings.ToLower(strings.ReplaceAll(grammar.String(), "_", "-"))
	}
	children := profile.ChildGrammars()
	names := make([]string, len(children))
	for i, grammar := range children {
		names[i] = normalize(grammar)
	}
	return normalize(profile.ParentGrammar()) + ">" + strings.Join(names, ",")
}

func elliottCorrectiveGroupSpecs(specs []ElliottCorrectiveSpec) ([]ElliottCorrectiveGroup, error) {
	if len(specs) == 0 {
		return nil, errors.New("至少需要一个修正浪族配置")
	}
	seen := map[ElliottCorrectiveProfile]bool{}
	byID := map[string][]ElliottCorrectiveSpec{}
	exemplar := map[string]ElliottCorrectiveProfile{}
	for _, supplied := range specs {
		normalized, err := NewElliottCorrectiveSpec(supplied.Profile, supplied.MinRetracement, supplied.MaxOvershoot)
		if err != nil {
			return nil, err
		}
		if seen[normalized.Profile] {
			return nil, fmt.Errorf("修正浪族配置重复：%s", normalized.Profile.ID())
		}
		seen[normalized.Profile] = true
		id := ElliottCorrectiveGroupID(normalized.Profile)
		byID[id] = append(byID[id], normalized)
		if _, exists := exemplar[id]; !exists {
			exemplar[id] = normalized.Profile
		}
	}
	ids := sortedStringKeys(byID)
	groups := make([]ElliottCorrectiveGroup, len(ids))
	for i, id := range ids {
		profile := exemplar[id]
		groups[i] = ElliottCorrectiveGroup{
			ID: id, ParentGrammar: profile.ParentGrammar(), ChildGrammars: profile.ChildGrammars(),
			Specs: slices.Clone(byID[id]),
		}
	}
	return groups, nil
}

// NewElliottCorrectiveFamilyStudy 验证量表、连续细分策略、配置、规则、身份与分区。
func NewElliottCorrectiveFamilyStudy(inputs []ElliottScaleInput, basePolicy ElliottScalePolicy, childRules []ElliottRelationshipRule, identity ElliottScaleExtractorIdentity, partitions ElliottStudyPartitions, specs []ElliottCorrectiveSpec, maxCompositions int) (*ElliottCorrectiveFamilyStudy, error) {
	if identity == nil {
		return nil, errors.New("修正浪族研究需要候选身份提供器")
	}
	if basePolicy.ChildGrammars == nil || basePolicy.EdgeCap < 1 || basePolicy.MaxDecompositionsPerLeg < 1 || basePolicy.NodeBudgetPerLeg < 1 {
		return nil, errors.New("修正浪族研究需要有效策略")
	}
	if basePolicy.Interior != ElliottScaleContiguous {
		return nil, errors.New(ElliottCorrectiveInteriorRejection)
	}
	if maxCompositions < 1 {
		return nil, errors.New("maxCompositions 必须为正数")
	}
	if err := partitions.Validate(); err != nil {
		return nil, fmt.Errorf("修正浪族研究分区无效：%w", err)
	}
	storedInputs := slices.Clone(inputs)
	declared := make([]ElliottScale, len(storedInputs))
	for i, input := range storedInputs {
		if strings.TrimSpace(input.Name) == "" {
			return nil, errors.New("修正浪族研究量表名称不能为空")
		}
		if input.Detector == nil {
			return nil, fmt.Errorf("修正浪族研究量表 %s 缺少检测器工厂", input.Name)
		}
		declared[i] = ElliottScale{Name: input.Name, Rank: i}
	}
	scales, err := ValidateElliottScales(declared)
	if err != nil {
		return nil, err
	}
	if err := ValidateElliottScaleLinks(scales, AdjacentElliottScaleLinks(scales)); err != nil {
		return nil, err
	}
	groups, err := elliottCorrectiveGroupSpecs(specs)
	if err != nil {
		return nil, err
	}
	storedRules := slices.Clone(childRules)
	for _, rule := range storedRules {
		if rule == nil {
			return nil, errors.New("修正浪族子规则列表不能包含空规则")
		}
	}
	normalizedPartitions, err := NewElliottStudyPartitions(partitions.Entries, partitions.ForbiddenCalibrationStart)
	if err != nil {
		return nil, err
	}
	policies := make([]ElliottScalePolicy, len(groups))
	for g, group := range groups {
		signature := slices.Clone(group.ChildGrammars)
		parentGrammar := group.ParentGrammar
		policies[g] = NewElliottScalePolicy(parentGrammar, basePolicy.Interior, basePolicy.EdgeCap, basePolicy.MaxDecompositionsPerLeg, basePolicy.NodeBudgetPerLeg, func(parent ElliottTopologyGrammar, leg int) []ElliottTopologyGrammar {
			if parent == parentGrammar && leg < len(signature) {
				return []ElliottTopologyGrammar{signature[leg]}
			}
			return []ElliottTopologyGrammar{}
		})
	}
	return &ElliottCorrectiveFamilyStudy{
		scales: scales, inputs: storedInputs, groups: groups, childRules: storedRules, policies: policies,
		maxCompositions: maxCompositions, partitions: normalizedPartitions, identity: identity,
	}, nil
}

// Groups 返回按报告顺序排列的提取组。
func (s *ElliottCorrectiveFamilyStudy) Groups() []ElliottCorrectiveGroup {
	if s == nil {
		return nil
	}
	result := make([]ElliottCorrectiveGroup, len(s.groups))
	for i, group := range s.groups {
		result[i] = ElliottCorrectiveGroup{
			ID: group.ID, ParentGrammar: group.ParentGrammar,
			ChildGrammars: slices.Clone(group.ChildGrammars), Specs: slices.Clone(group.Specs),
		}
	}
	return result
}

// Run 使用给定重放缓存运行修正浪族研究，并按 K 线顺序发送变化帧。
func (s *ElliottCorrectiveFamilyStudy) Run(series *Series, start, end int, replays *ElliottDetectorReplays, sink func(ElliottCorrectiveFamilyFrame)) (int, error) {
	if s == nil {
		return 0, errors.New("修正浪族研究不能为空")
	}
	if series == nil {
		return 0, errors.New("修正浪族研究需要行情")
	}
	if replays == nil {
		return 0, errors.New("修正浪族研究需要重放缓存")
	}
	if sink == nil {
		return 0, errors.New("修正浪族研究需要帧接收函数")
	}
	if start > end {
		return 0, nil
	}
	replayList := make([]ElliottConfirmationReplay, len(s.inputs))
	for i, input := range s.inputs {
		replay, err := replays.Replay(series, input.Detector, end)
		if err != nil {
			return 0, fmt.Errorf("修正浪族研究量表 %s 重放失败：%w", input.Name, err)
		}
		replayList[i] = replay
	}
	analyzer := NewElliottTopologyAnalyzer()
	extractors := make([]*ElliottScaleRelationExtractor, len(s.policies))
	for i, policy := range s.policies {
		extractor, err := NewElliottScaleRelationExtractor(policy, s.childRules, s.identity)
		if err != nil {
			return 0, err
		}
		extractors[i] = extractor
	}
	active := map[string]ElliottCorrectiveVerdict{}
	lastCoverage := make([]ElliottCorrectiveGroupCoverage, len(s.groups))
	for g, group := range s.groups {
		lastCoverage[g] = ElliottCorrectiveGroupCoverage{Group: group.ID, Coverage: ElliottScaleCoverage{EdgeCap: s.policies[g].EdgeCap}}
	}
	emitted := 0
	for index := start; ; index++ {
		partitionIndex := elliottStudyPartitionIndex(series, index, s.partitions)
		if partitionIndex >= 0 {
			date := elliottBarDate(series, index)
			if err := s.partitions.AssertCalibrationDateAllowed(date); err != nil {
				return emitted, err
			}
			tapes := make([][]ElliottConfirmedPivot, len(replayList))
			for i, replay := range replayList {
				tapes[i] = replay.At(index)
			}
			invalidated := map[string]bool{}
			current := map[string]ElliottCorrectiveVerdict{}
			coverage := make([]ElliottCorrectiveGroupCoverage, len(s.groups))
			for g := range s.groups {
				observed, err := s.observeGroup(g, extractors[g], analyzer, series, index, tapes, invalidated, current)
				if err != nil {
					return emitted, err
				}
				coverage[g] = observed
			}
			events := AdvanceElliottCorrectiveFamilyVerdicts(index, active, current, invalidated)
			if len(events) > 0 || !slices.Equal(coverage, lastCoverage) {
				frame := ElliottCorrectiveFamilyFrame{
					Partition: s.partitions.Entries[partitionIndex].Name, AsOfIndex: index,
					AsOfTime: series.Bar(index).End, Coverage: slices.Clone(coverage), Events: slices.Clone(events),
				}
				sink(frame)
				emitted++
				lastCoverage = coverage
			}
		}
		if index == end {
			break
		}
	}
	return emitted, nil
}

type elliottCorrectiveParentsByScale struct {
	scale   ElliottScale
	parents []ElliottScaleParent
}

func (s *ElliottCorrectiveFamilyStudy) observeGroup(groupIndex int, extractor *ElliottScaleRelationExtractor, analyzer *ElliottTopologyAnalyzer, series *Series, index int, tapes [][]ElliottConfirmedPivot, invalidated map[string]bool, sink map[string]ElliottCorrectiveVerdict) (ElliottCorrectiveGroupCoverage, error) {
	group := s.groups[groupIndex]
	policy := s.policies[groupIndex]
	generated := make([]ElliottScaleEdge, 0)
	parentsByScale := make([]elliottCorrectiveParentsByScale, 0, len(s.scales)-1)
	parentCandidates, legs, truncatedLegs := 0, 0, 0
	for i := range len(s.scales) - 1 {
		parentScale := s.scales[i]
		analysis := analyzer.AnalyzeConfirmedAt(group.ParentGrammar, tapes[i], &index)
		if analysis.Status == ElliottTopologyInvalidated {
			invalidated[ElliottCorrectiveInvalidationKey(group.ParentGrammar, parentScale.Name)] = true
		}
		parents := make([]ElliottScaleParent, 0, len(analysis.Candidates))
		for _, candidate := range analysis.Candidates {
			parents = append(parents, ElliottScaleParent{Candidate: candidate, Key: s.identity.Key(candidate), Version: s.identity.Version(candidate, []ElliottRuleEvidence{})})
		}
		parentCandidates += len(parents)
		parentsByScale = append(parentsByScale, elliottCorrectiveParentsByScale{scale: parentScale, parents: parents})
		result, err := extractor.Extract(parentScale, s.scales[i+1], parents, tapes[i+1], series)
		if err != nil {
			return ElliottCorrectiveGroupCoverage{}, err
		}
		generated = append(generated, result.Edges...)
		legs += result.LegsChecked
		truncatedLegs += result.DecompositionLegsTruncated
	}
	ordered := slices.Clone(generated)
	slices.SortStableFunc(ordered, func(first, second ElliottScaleEdge) int {
		if result := cmp.Compare(second.AvailableAt, first.AvailableAt); result != 0 {
			return result
		}
		if result := cmp.Compare(first.ParentScale, second.ParentScale); result != 0 {
			return result
		}
		return cmp.Compare(first.Key, second.Key)
	})
	retainedCount := min(policy.EdgeCap, len(ordered))
	retained := slices.Clone(ordered[:retainedCount])
	coverage, err := NewElliottScaleCoverage(ElliottScaleCoverage{
		ParentCandidates: parentCandidates, LegsChecked: legs, EdgesGenerated: len(ordered),
		EdgesRetained: retainedCount, EdgesOmitted: len(ordered) - retainedCount,
		EdgeCap: policy.EdgeCap, DecompositionLegsTruncated: truncatedLegs,
	})
	if err != nil {
		return ElliottCorrectiveGroupCoverage{}, err
	}
	complete := !coverage.Incomplete()
	for _, entry := range parentsByScale {
		for _, parent := range entry.parents {
			own := make([]ElliottScaleEdge, 0)
			for _, edge := range retained {
				if edge.ParentScale == entry.scale.Name && edge.ParentCandidateKey == parent.Key {
					own = append(own, edge)
				}
			}
			for _, spec := range group.Specs {
				verdict, err := EvaluateElliottCorrectiveFamily(spec, entry.scale.Name, parent, own, complete, s.maxCompositions)
				if err != nil {
					return ElliottCorrectiveGroupCoverage{}, err
				}
				sink[verdict.Key] = verdict
			}
		}
	}
	return ElliottCorrectiveGroupCoverage{Group: group.ID, Coverage: coverage}, nil
}

// AdvanceElliottCorrectiveFamilyVerdicts 按确定顺序结束、观察或修订判决，并更新活跃集合。
func AdvanceElliottCorrectiveFamilyVerdicts(index int, active, current map[string]ElliottCorrectiveVerdict, invalidated map[string]bool) []ElliottCorrectiveFamilyEvent {
	events := make([]ElliottCorrectiveFamilyEvent, 0)
	for _, key := range sortedStringKeys(active) {
		if _, exists := current[key]; exists {
			continue
		}
		verdict := active[key]
		reason := ElliottCorrectiveReasonRetired
		if invalidated[ElliottCorrectiveInvalidationKey(verdict.Spec.Profile.ParentGrammar(), verdict.ParentScale)] {
			reason = ElliottCorrectiveReasonParentInvalidated
		}
		events = append(events, ElliottCorrectiveFamilyEvent{AsOfIndex: index, Lifecycle: ElliottScaleEnded, Reason: reason, Verdict: verdict})
	}
	for _, key := range sortedStringKeys(current) {
		verdict := current[key]
		before, exists := active[key]
		if !exists {
			events = append(events, ElliottCorrectiveFamilyEvent{AsOfIndex: index, Lifecycle: ElliottScaleActive, Reason: ElliottCorrectiveReasonObserved, Verdict: verdict})
		} else if before.Version != verdict.Version {
			events = append(events, ElliottCorrectiveFamilyEvent{AsOfIndex: index, Lifecycle: ElliottScaleActive, Reason: ElliottCorrectiveReasonRevised, Verdict: verdict})
		}
	}
	clear(active)
	maps.Copy(active, current)
	return events
}

// ElliottCorrectiveInvalidationKey 返回父语法与父量表组合的失效键。
func ElliottCorrectiveInvalidationKey(parentGrammar ElliottTopologyGrammar, parentScale string) string {
	return parentGrammar.String() + "@" + parentScale
}
