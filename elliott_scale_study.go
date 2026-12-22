package ta

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ElliottScaleInput 声明一个量表名称及其摆动检测器工厂。
type ElliottScaleInput struct {
	Name     string
	Detector *ElliottSwingDetectorFactory
}

// ElliottScaleFrame 表示一次改变关系集或覆盖范围的研究观测。
type ElliottScaleFrame struct {
	Partition string
	AsOfIndex int
	AsOfTime  time.Time
	Coverage  ElliottScaleCoverage
	Events    []ElliottScaleEvent
}

// ElliottScaleStudy 在两个或三个有序量表上报告相邻尺度之间的因果关系。
type ElliottScaleStudy struct {
	scales     []ElliottScale
	inputs     []ElliottScaleInput
	policy     ElliottScalePolicy
	childRules []ElliottRelationshipRule
	identity   ElliottScaleExtractorIdentity
	partitions ElliottStudyPartitions
}

// NewElliottScaleStudy 验证量表声明、策略、规则、身份与锁定分区。
func NewElliottScaleStudy(inputs []ElliottScaleInput, policy ElliottScalePolicy, childRules []ElliottRelationshipRule, identity ElliottScaleExtractorIdentity, partitions ElliottStudyPartitions) (*ElliottScaleStudy, error) {
	if identity == nil {
		return nil, errors.New("量表研究需要候选身份提供器")
	}
	if policy.ChildGrammars == nil || policy.EdgeCap < 1 || policy.MaxDecompositionsPerLeg < 1 || policy.NodeBudgetPerLeg < 1 {
		return nil, errors.New("量表研究需要有效策略")
	}
	if err := partitions.Validate(); err != nil {
		return nil, fmt.Errorf("量表研究分区无效：%w", err)
	}
	storedInputs := slices.Clone(inputs)
	declared := make([]ElliottScale, len(storedInputs))
	for i, input := range storedInputs {
		if strings.TrimSpace(input.Name) == "" {
			return nil, errors.New("量表名称不能为空")
		}
		if input.Detector == nil {
			return nil, fmt.Errorf("量表 %s 缺少检测器工厂", input.Name)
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
	storedRules := slices.Clone(childRules)
	for _, rule := range storedRules {
		if rule == nil {
			return nil, errors.New("子规则列表不能包含空规则")
		}
	}
	normalizedPartitions, err := NewElliottStudyPartitions(partitions.Entries, partitions.ForbiddenCalibrationStart)
	if err != nil {
		return nil, err
	}
	return &ElliottScaleStudy{
		scales: scales, inputs: storedInputs, policy: policy, childRules: storedRules,
		identity: identity, partitions: normalizedPartitions,
	}, nil
}

// Run 在新的无缓存重放上运行研究，并以 K 线顺序发送每个变化帧。
func (s *ElliottScaleStudy) Run(series *Series, start, end int, sink func(ElliottScaleFrame)) (int, error) {
	return s.RunWithReplays(series, start, end, ElliottUncachedDetectorReplays(), sink)
}

// RunWithReplays 使用共享或绑定缓存重放运行研究。
func (s *ElliottScaleStudy) RunWithReplays(series *Series, start, end int, replays *ElliottDetectorReplays, sink func(ElliottScaleFrame)) (int, error) {
	if s == nil {
		return 0, errors.New("量表研究不能为空")
	}
	if series == nil {
		return 0, errors.New("量表研究需要行情")
	}
	if replays == nil {
		return 0, errors.New("量表研究需要重放缓存")
	}
	if sink == nil {
		return 0, errors.New("量表研究需要帧接收函数")
	}
	if start > end {
		return 0, nil
	}
	replayList := make([]ElliottConfirmationReplay, len(s.inputs))
	for i, input := range s.inputs {
		replay, err := replays.Replay(series, input.Detector, end)
		if err != nil {
			return 0, fmt.Errorf("量表 %s 重放失败：%w", input.Name, err)
		}
		replayList[i] = replay
	}
	analyzer := NewElliottTopologyAnalyzer()
	extractor, err := NewElliottScaleRelationExtractor(s.policy, s.childRules, s.identity)
	if err != nil {
		return 0, err
	}
	lineage := NewElliottScaleRelationLineage()
	lastCoverage := ElliottScaleCoverage{EdgeCap: s.policy.EdgeCap}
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
			observed, err := s.observe(analyzer, extractor, series, index, tapes)
			if err != nil {
				return emitted, err
			}
			observation, err := NewElliottScaleObservation(observed.parentSlots, observed.invalidatedScales, observed.omittedKeys, func(edge ElliottScaleEdge) bool {
				return s.childEvidencePresent(edge, tapes)
			})
			if err != nil {
				return emitted, err
			}
			events := lineage.Advance(index, observed.retained, observation)
			if len(events) > 0 || observed.coverage != lastCoverage {
				frame := ElliottScaleFrame{
					Partition: s.partitions.Entries[partitionIndex].Name,
					AsOfIndex: index, AsOfTime: series.Bar(index).End,
					Coverage: observed.coverage, Events: slices.Clone(events),
				}
				sink(frame)
				emitted++
				lastCoverage = observed.coverage
			}
		}
		if index == end {
			break
		}
	}
	return emitted, nil
}

type elliottScaleObserved struct {
	retained          []ElliottScaleEdge
	omittedKeys       map[string]bool
	parentSlots       map[string]string
	invalidatedScales map[string]bool
	coverage          ElliottScaleCoverage
}

func (s *ElliottScaleStudy) observe(analyzer *ElliottTopologyAnalyzer, extractor *ElliottScaleRelationExtractor, series *Series, index int, tapes [][]ElliottConfirmedPivot) (elliottScaleObserved, error) {
	generated := make([]ElliottScaleEdge, 0)
	parentSlots := map[string]string{}
	invalidated := map[string]bool{}
	parentCandidates, legs, truncatedLegs := 0, 0, 0
	for i := range len(s.scales) - 1 {
		parentScale, childScale := s.scales[i], s.scales[i+1]
		analysis := analyzer.AnalyzeConfirmedAt(s.policy.ParentGrammar, tapes[i], &index)
		if analysis.Status == ElliottTopologyInvalidated {
			invalidated[parentScale.Name] = true
		}
		parents := make([]ElliottScaleParent, 0, len(analysis.Candidates))
		for _, candidate := range analysis.Candidates {
			key := s.identity.Key(candidate)
			parents = append(parents, ElliottScaleParent{Candidate: candidate, Key: key, Version: s.identity.Version(candidate, []ElliottRuleEvidence{})})
			parentSlots[ElliottScaleParentRef(parentScale.Name, key)] = parentScale.Name + "|" + strconv.Itoa(candidate.StartBarIndex()) + "|" + candidate.Direction.String() + "|" + candidate.Grammar.String()
		}
		parentCandidates += len(parents)
		result, err := extractor.Extract(parentScale, childScale, parents, tapes[i+1], series)
		if err != nil {
			return elliottScaleObserved{}, err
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
	retainedCount := min(s.policy.EdgeCap, len(ordered))
	retained := slices.Clone(ordered[:retainedCount])
	omitted := map[string]bool{}
	for _, edge := range ordered[retainedCount:] {
		omitted[edge.Key] = true
	}
	coverage, err := NewElliottScaleCoverage(ElliottScaleCoverage{
		ParentCandidates: parentCandidates, LegsChecked: legs, EdgesGenerated: len(ordered),
		EdgesRetained: retainedCount, EdgesOmitted: len(ordered) - retainedCount,
		EdgeCap: s.policy.EdgeCap, DecompositionLegsTruncated: truncatedLegs,
	})
	if err != nil {
		return elliottScaleObserved{}, err
	}
	return elliottScaleObserved{retained: retained, omittedKeys: omitted, parentSlots: parentSlots, invalidatedScales: invalidated, coverage: coverage}, nil
}

func (s *ElliottScaleStudy) childEvidencePresent(edge ElliottScaleEdge, tapes [][]ElliottConfirmedPivot) bool {
	childRank := -1
	for _, scale := range s.scales {
		if scale.Name == edge.ChildScale {
			childRank = scale.Rank
		}
	}
	if childRank < 0 || childRank >= len(tapes) {
		return false
	}
	tape := tapes[childRank]
	for _, pivot := range edge.ChildPivots {
		found := false
		for _, candidate := range tape {
			if candidate.PivotIndex == pivot.PivotIndex {
				found = candidate.Type == pivot.Type && candidate.Price.Equal(pivot.Price)
				break
			}
			if candidate.PivotIndex > pivot.PivotIndex {
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
