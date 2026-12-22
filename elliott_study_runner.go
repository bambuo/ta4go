package ta

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/biuware/ta4go/num"
)

// ElliottStudyRunner 是协议无关的因果研究引擎。
type ElliottStudyRunner struct {
	detectorFactory *ElliottSwingDetectorFactory
	grammars        []ElliottTopologyGrammar
	rules           []ElliottRelationshipRule
	ablationModes   []ElliottRuleAblationMode
	configuration   ElliottStudyConfiguration
}

// NewElliottStudyRunner 使用锁定默认配置创建研究运行器。
func NewElliottStudyRunner(detectorFactory *ElliottSwingDetectorFactory, grammars []ElliottTopologyGrammar, rules []ElliottRelationshipRule) (*ElliottStudyRunner, error) {
	return NewElliottStudyRunnerWithConfiguration(detectorFactory, grammars, rules, DefaultElliottStudyConfiguration())
}

// NewElliottStudyRunnerWithConfiguration 验证配置、检测器、语法与规则。
func NewElliottStudyRunnerWithConfiguration(detectorFactory *ElliottSwingDetectorFactory, grammars []ElliottTopologyGrammar, rules []ElliottRelationshipRule, configuration ElliottStudyConfiguration) (*ElliottStudyRunner, error) {
	if detectorFactory == nil {
		return nil, errors.New("研究运行器需要主检测器工厂")
	}
	validatedGrammars, err := elliottValidateGrammars(grammars)
	if err != nil {
		return nil, err
	}
	validatedRules, err := elliottValidateRules(rules)
	if err != nil {
		return nil, err
	}
	if err := configuration.Partitions.Validate(); err != nil {
		return nil, fmt.Errorf("研究配置分区无效：%w", err)
	}
	normalizedConfiguration, err := NewElliottStudyConfiguration(configuration.Partitions, configuration.ProtocolFingerprint, configuration.Seed, configuration.NullBlockLengths, configuration.NullEnsembleSize, configuration.RobustnessDetectors, configuration.PrimaryDetector, configuration.CompetingModes)
	if err != nil {
		return nil, err
	}
	modes, err := ElliottRuleAblationModesForRules(validatedRules, "all-rules")
	if err != nil {
		return nil, err
	}
	return &ElliottStudyRunner{
		detectorFactory: detectorFactory, grammars: validatedGrammars, rules: validatedRules,
		ablationModes: modes, configuration: normalizedConfiguration,
	}, nil
}

// NewElliottFrozenPreregisteredStudyRunner 创建冻结消融协议的预注册运行器。
func NewElliottFrozenPreregisteredStudyRunner(detectorFactory *ElliottSwingDetectorFactory, wave5MomentumFactory ElliottMomentumIndicatorFactory, configuration ElliottStudyConfiguration, declaredAblationSet []string) (*ElliottStudyRunner, error) {
	if detectorFactory == nil {
		return nil, errors.New("冻结研究运行器需要主检测器工厂")
	}
	if err := configuration.Partitions.Validate(); err != nil {
		return nil, fmt.Errorf("冻结研究配置分区无效：%w", err)
	}
	normalizedConfiguration, err := NewElliottStudyConfiguration(configuration.Partitions, configuration.ProtocolFingerprint, configuration.Seed, configuration.NullBlockLengths, configuration.NullEnsembleSize, configuration.RobustnessDetectors, configuration.PrimaryDetector, configuration.CompetingModes)
	if err != nil {
		return nil, err
	}
	if !slices.Equal(declaredAblationSet, elliottFrozenModeNames) {
		return nil, errors.New("declaredAblationSet 必须匹配冻结协议阶梯")
	}
	rules := ClassicalElliottRelationshipRulesWithMomentumFactory(wave5MomentumFactory)
	validatedRules, err := elliottValidateRules(rules)
	if err != nil {
		return nil, err
	}
	grammars := []ElliottTopologyGrammar{ElliottMotive5Grammar, ElliottCycle53Grammar}
	modes, err := ElliottRuleAblationFrozenModes(validatedRules)
	if err != nil {
		return nil, err
	}
	return &ElliottStudyRunner{
		detectorFactory: detectorFactory, grammars: grammars, rules: validatedRules,
		ablationModes: modes, configuration: normalizedConfiguration,
	}, nil
}

func elliottValidateGrammars(supplied []ElliottTopologyGrammar) ([]ElliottTopologyGrammar, error) {
	if len(supplied) == 0 {
		return nil, errors.New("语法列表不能为空")
	}
	hasMotive, hasCycle := false, false
	seen := map[ElliottTopologyGrammar]bool{}
	copyGrammars := slices.Clone(supplied)
	for _, grammar := range copyGrammars {
		if grammar > ElliottCycle53Grammar {
			return nil, errors.New("语法列表包含无效语法")
		}
		if seen[grammar] {
			return nil, errors.New("语法列表不得重复")
		}
		seen[grammar] = true
		hasMotive = hasMotive || grammar == ElliottMotive5Grammar
		hasCycle = hasCycle || grammar == ElliottCycle53Grammar
	}
	if !hasMotive {
		return nil, errors.New("语法列表必须包含预注册 H1 声明的 MOTIVE_5")
	}
	if !hasCycle {
		return nil, errors.New("语法列表必须包含预注册 H2 声明的 CYCLE_5_3")
	}
	return copyGrammars, nil
}

func elliottValidateRules(supplied []ElliottRelationshipRule) ([]ElliottRelationshipRule, error) {
	copyRules := make([]ElliottRelationshipRule, len(supplied))
	copy(copyRules, supplied)
	seen := map[string]bool{}
	for _, rule := range copyRules {
		if rule == nil {
			return nil, errors.New("规则列表不能包含空规则")
		}
		identifier := rule.ID()
		if strings.TrimSpace(identifier) == "" {
			return nil, errors.New("规则编号不能为空")
		}
		if seen[identifier] {
			return nil, fmt.Errorf("关系规则编号重复：%s", identifier)
		}
		seen[identifier] = true
	}
	return copyRules, nil
}

func elliottValidateStudyRange(series *Series, fromIndex, toIndex int) error {
	if fromIndex > toIndex {
		return errors.New("fromIndex 不能超过 toIndex")
	}
	if series == nil || series.Len() == 0 {
		return errors.New("行情必须至少包含一根 K 线")
	}
	return nil
}

// Evaluate 使用默认资产名“series”评估指定范围。
func (r *ElliottStudyRunner) Evaluate(series *Series, fromIndex, toIndex int) (ElliottStudyReport, error) {
	return r.EvaluateWithObserver("series", series, fromIndex, toIndex, nil)
}

// EvaluateNamed 使用指定资产名评估指定范围。
func (r *ElliottStudyRunner) EvaluateNamed(assetID string, series *Series, fromIndex, toIndex int) (ElliottStudyReport, error) {
	return r.EvaluateWithObserver(assetID, series, fromIndex, toIndex, nil)
}

// EvaluateWithObserver 评估并允许观察者接收逐 K 线只读观测。
func (r *ElliottStudyRunner) EvaluateWithObserver(assetID string, series *Series, fromIndex, toIndex int, observer ElliottStudyObserver) (ElliottStudyReport, error) {
	return r.EvaluateWithReplays(assetID, series, fromIndex, toIndex, observer, ElliottUncachedDetectorReplays())
}

// EvaluateAndWrite 评估报告并写入调用者指定的路径。
func (r *ElliottStudyRunner) EvaluateAndWrite(assetID string, series *Series, fromIndex, toIndex int, path string) (ElliottStudyReport, error) {
	report, err := r.EvaluateNamed(assetID, series, fromIndex, toIndex)
	if err != nil {
		return ElliottStudyReport{}, err
	}
	if err := report.Write(path); err != nil {
		return ElliottStudyReport{}, err
	}
	return report, nil
}

// EvaluateWithReplays 使用指定重放缓存执行完整锁定研究。
func (r *ElliottStudyRunner) EvaluateWithReplays(assetID string, series *Series, fromIndex, toIndex int, observer ElliottStudyObserver, replays *ElliottDetectorReplays) (ElliottStudyReport, error) {
	if r == nil {
		return ElliottStudyReport{}, errors.New("研究运行器不能为空")
	}
	if strings.TrimSpace(assetID) == "" {
		return ElliottStudyReport{}, errors.New("assetId 不能为空")
	}
	if err := elliottValidateStudyRange(series, fromIndex, toIndex); err != nil {
		return ElliottStudyReport{}, err
	}
	if replays == nil {
		return ElliottStudyReport{}, errors.New("研究运行器需要重放缓存")
	}
	if err := r.configuration.Partitions.AssertCalibrationConfiguration(); err != nil {
		return ElliottStudyReport{}, err
	}
	start := max(fromIndex, 0)
	end := min(toIndex, series.Len()-1)
	partitions := r.configuration.Partitions
	h1Modes := make([]ElliottStudyModeReport, 0, 1)
	h1Mode, err := EvaluateElliottStudyTopologyMode(series, start, end, partitions, r.detectorFactory, ElliottMotive5Grammar, "topology-only", observer, ElliottStudyRealScope("h1", "topology-only", "MOTIVE_5", []string{}, r.configuration.PrimaryDetector), replays)
	if err != nil {
		return ElliottStudyReport{}, err
	}
	h1Modes = append(h1Modes, h1Mode)
	ablations := make([]ElliottStudyModeReport, 0, len(r.ablationModes))
	ambiguousEvidence := []ElliottStudyAmbiguousCandidateEvidence{}
	for _, mode := range r.ablationModes {
		var target *[]ElliottStudyAmbiguousCandidateEvidence
		if mode.Name == "classical-all" {
			target = &ambiguousEvidence
		}
		report, err := r.evaluateMode(series, start, end, r.detectorFactory, ElliottCycle53Grammar, mode.Name, mode.Rules, target, observer, ElliottStudyRealScope("h2", mode.Name, "CYCLE_5_3", mode.RuleIDs(), r.configuration.PrimaryDetector), replays)
		if err != nil {
			return ElliottStudyReport{}, err
		}
		ablations = append(ablations, report)
	}
	competingNames := r.competingModeNames()
	competing := make([]ElliottStudyModeReport, 0, len(competingNames))
	for _, name := range competingNames {
		var modeReport ElliottStudyModeReport
		var err error
		if name == "change-point-baseline" {
			modeReport, err = r.evaluateChangePointBaseline(series, start, end, observer, ElliottStudyRealScope("competing", "competing-change-point-baseline", "change-point-baseline", []string{}, r.configuration.PrimaryDetector))
		} else if grammar, ok := elliottParseKernelGrammar(name); ok {
			modeReport, err = EvaluateElliottStudyTopologyMode(series, start, end, partitions, r.detectorFactory, grammar, "competing-"+name, observer, ElliottStudyRealScope("competing", "competing-"+name, name, []string{}, r.configuration.PrimaryDetector), replays)
		} else {
			modeReport, err = r.evaluateAlternativeGrammar(series, start, end, name, observer, ElliottStudyRealScope("competing", "competing-"+name, name, []string{}, r.configuration.PrimaryDetector), replays)
		}
		if err != nil {
			return ElliottStudyReport{}, err
		}
		competing = append(competing, modeReport)
	}
	robustness, err := EvaluateElliottDetectorRobustnessMatrix(series, start, end, partitions, r.configuration.RobustnessDetectors, observer, replays)
	if err != nil {
		return ElliottStudyReport{}, err
	}
	nulls, err := r.evaluateNulls(series, start, end)
	if err != nil {
		return ElliottStudyReport{}, err
	}
	h1, err := NewElliottStudyHypothesisReport("H1", "MOTIVE_5", h1Modes)
	if err != nil {
		return ElliottStudyReport{}, err
	}
	h2, err := NewElliottStudyHypothesisReport("H2", "CYCLE_5_3", ablations)
	if err != nil {
		return ElliottStudyReport{}, err
	}
	partitionSpecs := make([]ElliottStudyPartitionSpec, len(partitions.Entries))
	for i, entry := range partitions.Entries {
		spec, err := NewElliottStudyPartitionSpec(entry.Name, entry.Start, entry.End)
		if err != nil {
			return ElliottStudyReport{}, err
		}
		partitionSpecs[i] = spec
	}
	return NewElliottStudyReport(assetID, r.configuration.ProtocolFingerprint, r.configuration.Seed,
		r.configuration.PrimaryDetector, partitionSpecs, partitions.ForbiddenCalibrationStart, h1, h2,
		competing, ablations, robustness, nulls, ambiguousEvidence)
}

func (r *ElliottStudyRunner) competingModeNames() []string {
	if r.configuration.CompetingModes != nil {
		return slices.Clone(r.configuration.CompetingModes)
	}
	seen := map[string]bool{}
	names := make([]string, 0)
	appendName := func(name string) {
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	for _, grammar := range []ElliottTopologyGrammar{ElliottMotive5Grammar, ElliottCorrective3Grammar, ElliottCycle53Grammar} {
		appendName(grammar.String())
	}
	for _, grammar := range r.grammars {
		appendName(grammar.String())
	}
	for _, name := range elliottStructuralCompetingModes {
		appendName(name)
	}
	return names
}

type elliottTopologyRecording struct {
	activeRules  []ElliottRelationshipRule
	accumulators []*elliottMetricAccumulator
	scope        ElliottStudyScope
}

const elliottAllPartitions = -1

// EvaluateElliottStudyTopologyMode 在给定语法上运行仅拓扑研究模式。
func EvaluateElliottStudyTopologyMode(series *Series, start, end int, partitions ElliottStudyPartitions, factory *ElliottSwingDetectorFactory, grammar ElliottTopologyGrammar, mode string, observer ElliottStudyObserver, scope ElliottStudyScope, replays *ElliottDetectorReplays) (ElliottStudyModeReport, error) {
	if series == nil {
		return ElliottStudyModeReport{}, errors.New("拓扑模式需要行情")
	}
	if err := partitions.Validate(); err != nil {
		return ElliottStudyModeReport{}, err
	}
	if factory == nil {
		return ElliottStudyModeReport{}, errors.New("拓扑模式需要检测器工厂")
	}
	if grammar > ElliottCycle53Grammar {
		return ElliottStudyModeReport{}, errors.New("拓扑模式语法无效")
	}
	replay, err := replays.Replay(series, factory, end)
	if err != nil {
		return ElliottStudyModeReport{}, err
	}
	accumulators := newElliottMetricAccumulators([]ElliottRelationshipRule{}, partitions, nil)
	recordings := []elliottTopologyRecording{{activeRules: []ElliottRelationshipRule{}, accumulators: accumulators, scope: scope}}
	if err := elliottRecordTopologyWithRecordings(series, start, end, partitions, replay, grammar, recordings, 0, observer, elliottAllPartitions); err != nil {
		return ElliottStudyModeReport{}, err
	}
	metrics, err := elliottStudyMetrics(accumulators, partitions)
	if err != nil {
		return ElliottStudyModeReport{}, err
	}
	return NewElliottStudyModeReport(mode, grammar.String(), []string{}, metrics)
}

func (r *ElliottStudyRunner) evaluateMode(series *Series, start, end int, factory *ElliottSwingDetectorFactory, grammar ElliottTopologyGrammar, mode string, activeRules []ElliottRelationshipRule, ambiguous *[]ElliottStudyAmbiguousCandidateEvidence, observer ElliottStudyObserver, scope ElliottStudyScope, replays *ElliottDetectorReplays) (ElliottStudyModeReport, error) {
	accumulators := newElliottMetricAccumulators(activeRules, r.configuration.Partitions, ambiguous)
	replay, err := replays.Replay(series, factory, end)
	if err != nil {
		return ElliottStudyModeReport{}, err
	}
	recordings := []elliottTopologyRecording{{activeRules: activeRules, accumulators: accumulators, scope: scope}}
	if err := elliottRecordTopologyWithRecordings(series, start, end, r.configuration.Partitions, replay, grammar, recordings, 0, observer, elliottAllPartitions); err != nil {
		return ElliottStudyModeReport{}, err
	}
	metrics, err := elliottStudyMetrics(accumulators, r.configuration.Partitions)
	if err != nil {
		return ElliottStudyModeReport{}, err
	}
	return NewElliottStudyModeReport(mode, grammar.String(), elliottActiveRuleIDs(activeRules), metrics)
}

func elliottActiveRuleIDs(rules []ElliottRelationshipRule) []string {
	ids := make([]string, len(rules))
	for i, rule := range rules {
		ids[i] = rule.ID()
	}
	return ids
}

func elliottRecordTopologyWithRecordings(series *Series, start, end int, partitions ElliottStudyPartitions, replay ElliottConfirmationReplay, grammar ElliottTopologyGrammar, recordings []elliottTopologyRecording, recordedIndexOffset int, observer ElliottStudyObserver, observedPartition int) error {
	if start > end {
		return nil
	}
	analyzer := NewElliottTopologyAnalyzer()
	for index := start; ; index++ {
		partitionIndex := elliottStudyPartitionIndex(series, index, partitions)
		if partitionIndex >= 0 {
			date := elliottBarDate(series, index)
			if err := partitions.AssertCalibrationDateAllowed(date); err != nil {
				return err
			}
			visible := replay.At(index)
			observationIndex := index
			analysis := analyzer.AnalyzeConfirmedAt(grammar, visible, &observationIndex)
			recordedIndex := index + recordedIndexOffset
			observed := observer != nil && (observedPartition == elliottAllPartitions || observedPartition == partitionIndex)
			var observedVisible []ElliottConfirmedPivot
			var observedAnalysis ElliottTopologyAnalysis
			if observed {
				var err error
				observedVisible, err = elliottTranslatePivots(visible, recordedIndexOffset)
				if err != nil {
					return err
				}
				observedAnalysis, err = elliottTranslateAnalysis(analysis, recordedIndexOffset)
				if err != nil {
					return err
				}
			}
			for _, recording := range recordings {
				var evidence [][]ElliottRuleEvidence
				if observed {
					var err error
					evidence, err = elliottCandidateEvidence(analysis, recording.activeRules, series)
					if err != nil {
						return err
					}
					partitionName := partitions.Entries[partitionIndex].Name
					if recording.scope.NullMemberIndex >= 0 {
						if nullBarObserver, ok := observer.(ElliottNullBarObserver); ok {
							nullBarObserver.NullBar(recording.scope, partitionName, recordedIndex, series.Bar(index))
						}
					}
					observer.Topology(recording.scope, partitionName, recordedIndex, series.Bar(index).End, observedVisible, observedAnalysis, evidence)
				}
				if err := recording.accumulators[partitionIndex].record(analysis, recordedIndex, recording.activeRules, series, evidence); err != nil {
					return err
				}
			}
		}
		if index == end {
			break
		}
	}
	return nil
}

func elliottTranslatePivots(pivots []ElliottConfirmedPivot, offset int) ([]ElliottConfirmedPivot, error) {
	if offset == 0 {
		return pivots, nil
	}
	translated := make([]ElliottConfirmedPivot, len(pivots))
	for i, pivot := range pivots {
		value, err := NewElliottConfirmedPivot(pivot.PivotIndex+offset, pivot.ConfirmationIndex+offset, pivot.Price, pivot.Type)
		if err != nil {
			return nil, err
		}
		translated[i] = value
	}
	return translated, nil
}

func elliottTranslateAnalysis(analysis ElliottTopologyAnalysis, offset int) (ElliottTopologyAnalysis, error) {
	if offset == 0 {
		return analysis, nil
	}
	candidates := make([]ElliottTopologyCandidate, len(analysis.Candidates))
	for i, candidate := range analysis.Candidates {
		pivots, err := elliottTranslatePivots(candidate.Pivots, offset)
		if err != nil {
			return ElliottTopologyAnalysis{}, err
		}
		value, err := NewElliottTopologyCandidate(candidate.Grammar, candidate.Direction, pivots)
		if err != nil {
			return ElliottTopologyAnalysis{}, err
		}
		candidates[i] = value
	}
	forming := analysis.Status == ElliottTopologyForming
	start, end := -1, -1
	if forming {
		start = analysis.FormingStartBarIndex + offset
		end = analysis.FormingEndBarIndex + offset
	}
	return NewElliottTopologyAnalysis(analysis.Status, analysis.Direction, candidates, analysis.Explanation, start, end)
}

func elliottCandidateEvidence(analysis ElliottTopologyAnalysis, activeRules []ElliottRelationshipRule, series *Series) ([][]ElliottRuleEvidence, error) {
	if len(analysis.Candidates) == 0 {
		return [][]ElliottRuleEvidence{}, nil
	}
	evidence := make([][]ElliottRuleEvidence, len(analysis.Candidates))
	for i, candidate := range analysis.Candidates {
		if len(activeRules) == 0 {
			evidence[i] = []ElliottRuleEvidence{}
			continue
		}
		value, err := elliottEvaluateRuleEvidence(candidate, activeRules, series)
		if err != nil {
			return nil, err
		}
		evidence[i] = value
	}
	return evidence, nil
}

func (r *ElliottStudyRunner) evaluateAlternativeGrammar(series *Series, start, end int, name string, observer ElliottStudyObserver, scope ElliottStudyScope, replays *ElliottDetectorReplays) (ElliottStudyModeReport, error) {
	grammar, err := NewElliottAlternativeGrammar(name)
	if err != nil {
		return ElliottStudyModeReport{}, err
	}
	accumulators := newElliottMetricAccumulators([]ElliottRelationshipRule{}, r.configuration.Partitions, nil)
	replay, err := replays.Replay(series, r.detectorFactory, end)
	if err != nil {
		return ElliottStudyModeReport{}, err
	}
	if start <= end {
		for index := start; ; index++ {
			partitionIndex := elliottStudyPartitionIndex(series, index, r.configuration.Partitions)
			if partitionIndex >= 0 {
				date := elliottBarDate(series, index)
				if err := r.configuration.Partitions.AssertCalibrationDateAllowed(date); err != nil {
					return ElliottStudyModeReport{}, err
				}
				visible := replay.At(index)
				matches := grammar.Matches(visible)
				var outcome string
				var labels map[string]bool
				if len(visible) < 2 {
					outcome = "insufficient-history"
					labels = map[string]bool{"insufficient-history": true}
				} else if len(matches) == 1 {
					outcome = "complete"
					labels = map[string]bool{matches[0]: true}
				} else if len(matches) > 1 {
					outcome = "ambiguous"
					labels = map[string]bool{}
					for _, match := range matches {
						labels[match] = true
					}
				} else {
					partial := grammar.PartialMatches(visible)
					if len(partial) > 1 {
						outcome = "ambiguous"
						labels = partial
					} else if len(partial) > 0 {
						outcome = "forming"
						labels = partial
					} else {
						outcome = "no-match"
						labels = map[string]bool{"no-match": true}
					}
				}
				if observer != nil {
					observer.Alternative(scope, r.configuration.Partitions.Entries[partitionIndex].Name, index, series.Bar(index).End, visible, outcome, maps.Clone(labels))
				}
				complete := outcome == "complete"
				label := outcome
				if complete {
					label = matches[0]
				}
				accumulators[partitionIndex].recordAlternative(index, complete, outcome == "ambiguous", outcome == "forming", label, labels)
			}
			if index == end {
				break
			}
		}
	}
	metrics, err := elliottStudyMetrics(accumulators, r.configuration.Partitions)
	if err != nil {
		return ElliottStudyModeReport{}, err
	}
	return NewElliottStudyModeReport("competing-"+name, name, []string{}, metrics)
}

func (r *ElliottStudyRunner) evaluateChangePointBaseline(series *Series, start, end int, observer ElliottStudyObserver, scope ElliottStudyScope) (ElliottStudyModeReport, error) {
	accumulators := newElliottMetricAccumulators([]ElliottRelationshipRule{}, r.configuration.Partitions, nil)
	if start <= end {
		for index := start; ; index++ {
			partitionIndex := elliottStudyPartitionIndex(series, index, r.configuration.Partitions)
			if partitionIndex >= 0 {
				date := elliottBarDate(series, index)
				if err := r.configuration.Partitions.AssertCalibrationDateAllowed(date); err != nil {
					return ElliottStudyModeReport{}, err
				}
				outcome, label := "", ""
				change := false
				if index-2 < 0 {
					outcome = "insufficient-history"
					label = outcome
				} else {
					previousPreviousClose := series.Bar(index - 2).Close
					previousClose := series.Bar(index - 1).Close
					currentClose := series.Bar(index).Close
					first := previousClose.Sub(previousPreviousClose)
					second := currentClose.Sub(previousClose)
					if err := elliottRequireFiniteChangePointInputs(index, previousPreviousClose, previousClose, currentClose, first, second); err != nil {
						return ElliottStudyModeReport{}, err
					}
					zero := first.FromFloat(0)
					change = !first.IsZero() && !second.IsZero() && zero.Less(first) != zero.Less(second)
					if change {
						label = "change@" + strconv.Itoa(index)
						outcome = "complete"
					} else {
						label = "stable"
						outcome = "no-match"
					}
				}
				if observer != nil {
					observer.Alternative(scope, r.configuration.Partitions.Entries[partitionIndex].Name, index, series.Bar(index).End, []ElliottConfirmedPivot{}, outcome, map[string]bool{label: true})
				}
				accumulators[partitionIndex].recordAlternative(index, change, false, false, label, map[string]bool{label: true})
			}
			if index == end {
				break
			}
		}
	}
	metrics, err := elliottStudyMetrics(accumulators, r.configuration.Partitions)
	if err != nil {
		return ElliottStudyModeReport{}, err
	}
	return NewElliottStudyModeReport("competing-change-point-baseline", "change-point-baseline", []string{}, metrics)
}

func elliottRequireFiniteChangePointInputs(index int, previousPreviousClose, previousClose, currentClose, firstDelta, secondDelta num.Num) error {
	if !finiteNumber(previousPreviousClose) || !finiteNumber(previousClose) || !finiteNumber(currentClose) || !finiteNumber(firstDelta) || !finiteNumber(secondDelta) {
		return fmt.Errorf("change-point-baseline 需要有限收盘价；第 %d 根持有 [%s, %s, %s]", index, previousPreviousClose.String(), previousClose.String(), currentClose.String())
	}
	return nil
}

// ElliottNullMemberReplay 是单个重采样空成员的语法级或消融级指标。
type ElliottNullMemberReplay struct {
	Grammar       string
	Mode          string
	ActiveRuleIDs []string
	Partitions    []ElliottStudyNullMemberMetrics
}

// ReplayNullMember 仅重新生成一个配置好的空集合成员并返回其作用域指标。
func (r *ElliottStudyRunner) ReplayNullMember(series *Series, fromIndex, toIndex, blockLength, memberIndex int, observer ElliottStudyObserver) ([]ElliottNullMemberReplay, error) {
	if r == nil {
		return nil, errors.New("研究运行器不能为空")
	}
	if series == nil {
		return nil, errors.New("空成员重放需要行情")
	}
	if err := elliottValidateStudyRange(series, fromIndex, toIndex); err != nil {
		return nil, err
	}
	if err := r.configuration.Partitions.AssertCalibrationConfiguration(); err != nil {
		return nil, err
	}
	if !slices.Contains(r.configuration.NullBlockLengths, blockLength) {
		return nil, fmt.Errorf("blockLength %d 不在配置中：%v", blockLength, r.configuration.NullBlockLengths)
	}
	if memberIndex < 0 || memberIndex >= r.configuration.NullEnsembleSize {
		return nil, fmt.Errorf("memberIndex 必须位于 [0, %d)，实际为 %d", r.configuration.NullEnsembleSize, memberIndex)
	}
	partitions := r.configuration.Partitions
	topology := map[ElliottTopologyGrammar][]*elliottMetricAccumulator{}
	for _, grammar := range elliottNullGrammars {
		topology[grammar] = newElliottMetricAccumulators([]ElliottRelationshipRule{}, partitions, nil)
	}
	modes := make([][]*elliottMetricAccumulator, len(r.ablationModes))
	for i, mode := range r.ablationModes {
		modes[i] = newElliottMetricAccumulators(mode.Rules, partitions, nil)
	}
	start, end := max(fromIndex, 0), min(toIndex, series.Len()-1)
	if err := r.replayNullOutcomes(series, start, end, blockLength, memberIndex, observer, func(partition, _ int, grammar ElliottTopologyGrammar, topologyMetrics *elliottMetricAccumulator, modeMetrics []*elliottMetricAccumulator) error {
		topology[grammar][partition].mergeFrom(topologyMetrics)
		for i, value := range modeMetrics {
			modes[i][partition].mergeFrom(value)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	replays := make([]ElliottNullMemberReplay, 0, len(elliottNullGrammars)+len(r.ablationModes))
	for _, grammar := range elliottNullGrammars {
		memberMetrics, err := elliottStudyMemberMetrics([][]*elliottMetricAccumulator{topology[grammar]}, partitions, memberIndex)
		if err != nil {
			return nil, err
		}
		replays = append(replays, ElliottNullMemberReplay{Grammar: grammar.String(), Mode: "", ActiveRuleIDs: []string{}, Partitions: memberMetrics})
	}
	for i, mode := range r.ablationModes {
		memberMetrics, err := elliottStudyMemberMetrics([][]*elliottMetricAccumulator{modes[i]}, partitions, memberIndex)
		if err != nil {
			return nil, err
		}
		replays = append(replays, ElliottNullMemberReplay{Grammar: "CYCLE_5_3", Mode: mode.Name, ActiveRuleIDs: mode.RuleIDs(), Partitions: memberMetrics})
	}
	return replays, nil
}

type elliottNullOutcomeSink func(partitionIndex, memberIndex int, grammar ElliottTopologyGrammar, topologyMetrics *elliottMetricAccumulator, modeMetrics []*elliottMetricAccumulator) error

func (r *ElliottStudyRunner) evaluateNulls(source *Series, start, end int) ([]ElliottStudyNullReport, error) {
	reports := make([]ElliottStudyNullReport, 0, len(r.configuration.NullBlockLengths)*len(elliottNullGrammars))
	partitions := r.configuration.Partitions
	for _, blockLength := range r.configuration.NullBlockLengths {
		totalsByGrammar := map[ElliottTopologyGrammar][]*elliottMetricAccumulator{}
		memberTotalsByGrammar := map[ElliottTopologyGrammar][][]*elliottMetricAccumulator{}
		for _, grammar := range elliottNullGrammars {
			totalsByGrammar[grammar] = newElliottMetricAccumulators([]ElliottRelationshipRule{}, partitions, nil)
			memberTotals := make([][]*elliottMetricAccumulator, r.configuration.NullEnsembleSize)
			for i := range memberTotals {
				memberTotals[i] = newElliottMetricAccumulators([]ElliottRelationshipRule{}, partitions, nil)
			}
			memberTotalsByGrammar[grammar] = memberTotals
		}
		h2Totals := make([][]*elliottMetricAccumulator, len(r.ablationModes))
		h2MemberTotals := make([][][]*elliottMetricAccumulator, len(r.ablationModes))
		for i, mode := range r.ablationModes {
			h2Totals[i] = newElliottMetricAccumulators(mode.Rules, partitions, nil)
			h2MemberTotals[i] = make([][]*elliottMetricAccumulator, r.configuration.NullEnsembleSize)
			for j := range h2MemberTotals[i] {
				h2MemberTotals[i][j] = newElliottMetricAccumulators(mode.Rules, partitions, nil)
			}
		}
		if err := r.replayNullOutcomes(source, start, end, blockLength, -1, nil, func(partition, memberIndex int, grammar ElliottTopologyGrammar, topologyMetrics *elliottMetricAccumulator, modeMetrics []*elliottMetricAccumulator) error {
			totalsByGrammar[grammar][partition].mergeFrom(topologyMetrics)
			memberTotalsByGrammar[grammar][memberIndex][partition].mergeFrom(topologyMetrics)
			for modeIndex, value := range modeMetrics {
				h2Totals[modeIndex][partition].mergeFrom(value)
				h2MemberTotals[modeIndex][memberIndex][partition].mergeFrom(value)
			}
			return nil
		}); err != nil {
			return nil, err
		}
		for _, grammar := range elliottNullGrammars {
			modeReports := []ElliottStudyNullModeReport{}
			if grammar == ElliottCycle53Grammar {
				for modeIndex, mode := range r.ablationModes {
					modePartitions, err := elliottStudyMetrics(h2Totals[modeIndex], partitions)
					if err != nil {
						return nil, err
					}
					modeMembers, err := elliottStudyMemberMetrics(h2MemberTotals[modeIndex], partitions, 0)
					if err != nil {
						return nil, err
					}
					value, err := NewElliottStudyNullModeReport(mode.Name, mode.RuleIDs(), modePartitions, modeMembers)
					if err != nil {
						return nil, err
					}
					modeReports = append(modeReports, value)
				}
			}
			totalMetrics, err := elliottStudyMetrics(totalsByGrammar[grammar], partitions)
			if err != nil {
				return nil, err
			}
			memberMetrics, err := elliottStudyMemberMetrics(memberTotalsByGrammar[grammar], partitions, 0)
			if err != nil {
				return nil, err
			}
			value, err := NewElliottStudyNullReport(grammar.String(), blockLength, r.configuration.NullEnsembleSize, r.configuration.Seed, totalMetrics, memberMetrics, modeReports)
			if err != nil {
				return nil, err
			}
			reports = append(reports, value)
		}
	}
	return reports, nil
}

func (r *ElliottStudyRunner) replayNullOutcomes(source *Series, start, end, blockLength, selectedMember int, observer ElliottStudyObserver, sink elliottNullOutcomeSink) error {
	if start > end {
		return nil
	}
	partitions := r.configuration.Partitions
	sourceBegin := 0
	causalSource := elliottSubSeriesThrough(source, sourceBegin, end)
	for partitionIndex := range partitions.Entries {
		partitionLastBar := elliottLastBarInPartition(causalSource, partitions, partitionIndex)
		if partitionLastBar < 0 {
			continue
		}
		if partitionLastBar == 0 {
			if err := r.recordSingleBarNullPartition(causalSource, sourceBegin, partitionIndex, partitionLastBar, start, blockLength, selectedMember, observer, sink); err != nil {
				return err
			}
			continue
		}
		truncated := elliottSubSeriesThrough(causalSource, 0, partitionLastBar)
		if selectedMember < 0 {
			if err := ElliottBootstrapForEachMember(truncated, blockLength, r.configuration.NullEnsembleSize, r.configuration.Seed, func(memberIndex int, member *Series) error {
				return r.recordNullMember(member, memberIndex, partitionIndex, blockLength, start, sourceBegin, observer, sink)
			}); err != nil {
				return err
			}
		} else {
			member, err := ElliottBootstrapMember(truncated, blockLength, r.configuration.Seed, selectedMember)
			if err != nil {
				return err
			}
			if err := r.recordNullMember(member, selectedMember, partitionIndex, blockLength, start, sourceBegin, observer, sink); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *ElliottStudyRunner) recordNullMember(member *Series, memberIndex, partition, blockLength, start, sourceBegin int, observer ElliottStudyObserver, sink elliottNullOutcomeSink) error {
	partitions := r.configuration.Partitions
	if observer != nil {
		if nullTapeObserver, ok := observer.(ElliottNullTapeObserver); ok {
			nullTapeObserver.NullTape(blockLength, memberIndex, partitions.Entries[partition].Name, sourceBegin, member)
		}
	}
	replay, err := r.observeReplay(member)
	if err != nil {
		return err
	}
	for _, grammar := range elliottNullGrammars {
		memberAccumulators := newElliottMetricAccumulators([]ElliottRelationshipRule{}, partitions, nil)
		modeAccumulators := make([][]*elliottMetricAccumulator, 0, len(r.ablationModes))
		recordings := make([]elliottTopologyRecording, 0, 1+len(r.ablationModes))
		recordings = append(recordings, elliottTopologyRecording{activeRules: []ElliottRelationshipRule{}, accumulators: memberAccumulators, scope: r.nullScope(grammar.String(), grammar.String(), []string{}, blockLength, memberIndex)})
		if grammar == ElliottCycle53Grammar {
			for _, mode := range r.ablationModes {
				modeMetrics := newElliottMetricAccumulators(mode.Rules, partitions, nil)
				modeAccumulators = append(modeAccumulators, modeMetrics)
				recordings = append(recordings, elliottTopologyRecording{activeRules: mode.Rules, accumulators: modeMetrics, scope: r.nullScope(mode.Name, grammar.String(), mode.RuleIDs(), blockLength, memberIndex)})
			}
		}
		if err := elliottRecordTopologyWithRecordings(member, max(0, start-sourceBegin), member.Len()-1, partitions, replay, grammar, recordings, sourceBegin, observer, partition); err != nil {
			return err
		}
		modeMetrics := make([]*elliottMetricAccumulator, len(modeAccumulators))
		for i, accumulators := range modeAccumulators {
			modeMetrics[i] = accumulators[partition]
		}
		if err := sink(partition, memberIndex, grammar, memberAccumulators[partition], modeMetrics); err != nil {
			return err
		}
	}
	return nil
}

func (r *ElliottStudyRunner) recordSingleBarNullPartition(causalSource *Series, sourceBegin, partitionIndex, partitionLastBar, requestedStart, blockLength, selectedMember int, observer ElliottStudyObserver, sink elliottNullOutcomeSink) error {
	recordedIndex := sourceBegin + partitionLastBar
	if recordedIndex < requestedStart {
		return nil
	}
	partitions := r.configuration.Partitions
	if err := partitions.AssertCalibrationDateAllowed(elliottBarDate(causalSource, partitionLastBar)); err != nil {
		return err
	}
	firstMember, lastMember := 0, r.configuration.NullEnsembleSize-1
	if selectedMember >= 0 {
		firstMember, lastMember = selectedMember, selectedMember
	}
	for memberIndex := firstMember; memberIndex <= lastMember; memberIndex++ {
		for _, grammar := range elliottNullGrammars {
			memberMetrics := newElliottMetricAccumulator([]ElliottRelationshipRule{}, nil)
			memberMetrics.recordInsufficientHistory(recordedIndex)
			modeMetrics := make([]*elliottMetricAccumulator, 0, len(r.ablationModes))
			if observer != nil {
				r.observeSingleBar(observer, causalSource, partitionIndex, partitionLastBar, recordedIndex, r.nullScope(grammar.String(), grammar.String(), []string{}, blockLength, memberIndex))
			}
			if grammar == ElliottCycle53Grammar {
				for _, mode := range r.ablationModes {
					metrics := newElliottMetricAccumulator(mode.Rules, nil)
					metrics.recordInsufficientHistory(recordedIndex)
					modeMetrics = append(modeMetrics, metrics)
					if observer != nil {
						r.observeSingleBar(observer, causalSource, partitionIndex, partitionLastBar, recordedIndex, r.nullScope(mode.Name, grammar.String(), mode.RuleIDs(), blockLength, memberIndex))
					}
				}
			}
			if err := sink(partitionIndex, memberIndex, grammar, memberMetrics, modeMetrics); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *ElliottStudyRunner) observeSingleBar(observer ElliottStudyObserver, causalSource *Series, partitionIndex, partitionLastBar, recordedIndex int, scope ElliottStudyScope) {
	bar := causalSource.Bar(partitionLastBar)
	partitionName := r.configuration.Partitions.Entries[partitionIndex].Name
	if nullBarObserver, ok := observer.(ElliottNullBarObserver); ok {
		nullBarObserver.NullBar(scope, partitionName, recordedIndex, bar)
	}
	observer.Topology(scope, partitionName, recordedIndex, bar.End, []ElliottConfirmedPivot{}, ElliottTopologyInsufficientHistoryResult("single-bar causal prefix cannot seed a bootstrap member"), [][]ElliottRuleEvidence{})
}

func (r *ElliottStudyRunner) nullScope(mode, grammar string, activeRules []string, blockLength, memberIndex int) ElliottStudyScope {
	scope, err := NewElliottStudyScope("null", mode, grammar, activeRules, r.configuration.PrimaryDetector, blockLength, memberIndex)
	if err != nil {
		panic(err)
	}
	return scope
}

func (r *ElliottStudyRunner) observeReplay(series *Series) (ElliottConfirmationReplay, error) {
	return ElliottUncachedDetectorReplays().Replay(series, r.detectorFactory, series.Len()-1)
}

func elliottSubSeriesThrough(series *Series, start, inclusiveEnd int) *Series {
	if inclusiveEnd == series.Len()-1 && start == 0 {
		return series
	}
	return &Series{bars: slices.Clone(series.bars[start : inclusiveEnd+1])}
}

func elliottLastBarInPartition(series *Series, partitions ElliottStudyPartitions, partitionIndex int) int {
	last := -1
	for index := range series.Len() {
		if elliottStudyPartitionIndex(series, index, partitions) == partitionIndex {
			last = index
		}
	}
	return last
}
