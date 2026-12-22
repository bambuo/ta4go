package ta

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	ElliottScaleMaxScales                = 3
	ElliottScaleDefaultEdgeCap           = 256
	ElliottScaleDefaultMaxDecompositions = 8
	ElliottScaleDefaultNodeBudget        = 20000
	ElliottScaleMaxStoredChildPivots     = 64
)

type ElliottScaleRelationState uint8

const (
	ElliottScaleContainedOnly ElliottScaleRelationState = iota
	ElliottScalePendingConfirmation
	ElliottScaleSubdivisionSupported
	ElliottScaleConflictingEvidence
	ElliottScaleNotNested
)

func (s ElliottScaleRelationState) Label() string {
	switch s {
	case ElliottScaleContainedOnly:
		return "contained-only"
	case ElliottScalePendingConfirmation:
		return "pending-confirmation"
	case ElliottScaleSubdivisionSupported:
		return "subdivision-supported"
	case ElliottScaleConflictingEvidence:
		return "conflicting-evidence"
	case ElliottScaleNotNested:
		return "not-nested"
	default:
		return "unknown"
	}
}

func ElliottScaleRelationStateFromLabel(label string) (ElliottScaleRelationState, error) {
	for _, state := range []ElliottScaleRelationState{ElliottScaleContainedOnly, ElliottScalePendingConfirmation, ElliottScaleSubdivisionSupported, ElliottScaleConflictingEvidence, ElliottScaleNotNested} {
		if state.Label() == label {
			return state, nil
		}
	}
	return 0, fmt.Errorf("未知关系状态：%s", label)
}

type ElliottScaleInterior uint8

const (
	ElliottScaleContiguous ElliottScaleInterior = iota
	ElliottScaleAllowSkipped
)

func (i ElliottScaleInterior) String() string {
	if i == ElliottScaleAllowSkipped {
		return "ALLOW_SKIPPED"
	}
	return "CONTIGUOUS"
}

type ElliottScaleLifecycle uint8

const (
	ElliottScaleActive ElliottScaleLifecycle = iota
	ElliottScaleEnded
)

type ElliottScaleReason uint8

const (
	ElliottScaleObserved ElliottScaleReason = iota
	ElliottScaleRevised
	ElliottScaleSuperseded
	ElliottScaleParentRevised
	ElliottScaleParentInvalidated
	ElliottScaleParentRetired
	ElliottScaleChildWithdrawn
	ElliottScaleCapRetired
)

type ElliottScalePredicate struct {
	ID     string
	State  ElliottEvidenceState
	Detail string
}

func NewElliottScalePredicate(id string, state ElliottEvidenceState, detail string) (ElliottScalePredicate, error) {
	if id == "" || state > ElliottEvidenceNotApplicable {
		return ElliottScalePredicate{}, errors.New("量表关系谓词无效")
	}
	return ElliottScalePredicate{ID: id, State: state, Detail: detail}, nil
}

type ElliottScale struct {
	Name string
	Rank int
}

func NewElliottScale(name string, rank int) (ElliottScale, error) {
	if strings.TrimSpace(name) == "" {
		return ElliottScale{}, errors.New("量表名称不能为空")
	}
	if rank < 0 {
		return ElliottScale{}, errors.New("量表排名不能为负")
	}
	return ElliottScale{Name: name, Rank: rank}, nil
}

type ElliottScaleLink struct{ Parent, Child string }

type ElliottChildGrammars func(parent ElliottTopologyGrammar, leg int) []ElliottTopologyGrammar

type ElliottScalePolicy struct {
	ParentGrammar           ElliottTopologyGrammar
	Interior                ElliottScaleInterior
	EdgeCap                 int
	MaxDecompositionsPerLeg int
	NodeBudgetPerLeg        int
	ChildGrammars           ElliottChildGrammars
}

func NewElliottScalePolicy(parentGrammar ElliottTopologyGrammar, interior ElliottScaleInterior, edgeCap, maxDecompositionsPerLeg, nodeBudgetPerLeg int, childGrammars ElliottChildGrammars) ElliottScalePolicy {
	if parentGrammar > ElliottCycle53Grammar || interior > ElliottScaleAllowSkipped {
		panic("量表关系策略语法或内部策略无效")
	}
	if childGrammars == nil {
		panic("量表关系策略需要子语法提供函数")
	}
	if edgeCap < 1 || maxDecompositionsPerLeg < 1 || nodeBudgetPerLeg < 1 {
		panic("量表边缘上限、分解数量与节点预算必须为正")
	}
	return ElliottScalePolicy{parentGrammar, interior, edgeCap, maxDecompositionsPerLeg, nodeBudgetPerLeg, childGrammars}
}

func DefaultElliottScalePolicy() ElliottScalePolicy {
	return NewElliottScalePolicy(ElliottMotive5Grammar, ElliottScaleContiguous, ElliottScaleDefaultEdgeCap, ElliottScaleDefaultMaxDecompositions, ElliottScaleDefaultNodeBudget, ElliottDefaultChildGrammars)
}

func (p ElliottScalePolicy) WithInterior(interior ElliottScaleInterior) ElliottScalePolicy {
	return NewElliottScalePolicy(p.ParentGrammar, interior, p.EdgeCap, p.MaxDecompositionsPerLeg, p.NodeBudgetPerLeg, p.ChildGrammars)
}
func (p ElliottScalePolicy) WithEdgeCap(edgeCap int) ElliottScalePolicy {
	return NewElliottScalePolicy(p.ParentGrammar, p.Interior, edgeCap, p.MaxDecompositionsPerLeg, p.NodeBudgetPerLeg, p.ChildGrammars)
}
func (p ElliottScalePolicy) WithChildGrammars(childGrammars ElliottChildGrammars) ElliottScalePolicy {
	return NewElliottScalePolicy(p.ParentGrammar, p.Interior, p.EdgeCap, p.MaxDecompositionsPerLeg, p.NodeBudgetPerLeg, childGrammars)
}
func (p ElliottScalePolicy) WithDecompositionBounds(maxDecompositions, nodeBudget int) ElliottScalePolicy {
	return NewElliottScalePolicy(p.ParentGrammar, p.Interior, p.EdgeCap, maxDecompositions, nodeBudget, p.ChildGrammars)
}

func ElliottDefaultChildGrammars(parent ElliottTopologyGrammar, leg int) []ElliottTopologyGrammar {
	if parent != ElliottMotive5Grammar {
		return []ElliottTopologyGrammar{}
	}
	switch leg {
	case 0, 2, 4:
		return []ElliottTopologyGrammar{ElliottMotive5Grammar}
	case 1, 3:
		return []ElliottTopologyGrammar{ElliottCorrective3Grammar}
	default:
		return []ElliottTopologyGrammar{}
	}
}

type ElliottScaleEdge struct {
	Key, Version, ParentScale, ChildScale string
	ParentCandidateKey, ParentVersion     string
	ParentGrammar                         ElliottTopologyGrammar
	ParentDirection                       ElliottWaveDirection
	ParentLeg                             int
	ParentStart, ParentEnd                ElliottConfirmedPivot
	State                                 ElliottScaleRelationState
	ChildGrammar                          *ElliottTopologyGrammar
	ChildCandidateKey, ChildVersion       string
	ChildPivots                           []ElliottConfirmedPivot
	ChildPivotCount                       int
	Predicates                            []ElliottScalePredicate
	AvailableAt                           int
}

func NewElliottScaleEdge(edge ElliottScaleEdge) (ElliottScaleEdge, error) {
	if edge.Key == "" || edge.Version == "" || edge.ParentScale == "" || edge.ChildScale == "" || edge.ParentCandidateKey == "" || edge.ParentVersion == "" {
		return ElliottScaleEdge{}, errors.New("量表关系边缺少必要标识")
	}
	if edge.ParentGrammar > ElliottCycle53Grammar || edge.ParentDirection > ElliottWaveBearish || edge.State > ElliottScaleNotNested {
		return ElliottScaleEdge{}, errors.New("量表关系边语法、方向或状态无效")
	}
	if edge.ChildGrammar != nil && *edge.ChildGrammar > ElliottCycle53Grammar {
		return ElliottScaleEdge{}, errors.New("量表关系边子语法无效")
	}
	edge.ChildPivots = slices.Clone(edge.ChildPivots)
	edge.Predicates = slices.Clone(edge.Predicates)
	return edge, nil
}

type ElliottScaleCoverage struct {
	ParentCandidates, LegsChecked, EdgesGenerated, EdgesRetained, EdgesOmitted int
	EdgeCap, DecompositionLegsTruncated                                        int
}

func NewElliottScaleCoverage(coverage ElliottScaleCoverage) (ElliottScaleCoverage, error) {
	if coverage.EdgesRetained+coverage.EdgesOmitted != coverage.EdgesGenerated {
		return ElliottScaleCoverage{}, errors.New("保留与省略边缘数量之和必须等于生成数量")
	}
	return coverage, nil
}
func (c ElliottScaleCoverage) Truncated() bool { return c.EdgesOmitted > 0 }
func (c ElliottScaleCoverage) Incomplete() bool {
	return c.EdgesOmitted > 0 || c.DecompositionLegsTruncated > 0
}

type ElliottScaleEvent struct {
	AsOfIndex int
	Lifecycle ElliottScaleLifecycle
	Reason    ElliottScaleReason
	Edge      ElliottScaleEdge
}

func NewElliottScaleEvent(asOf int, lifecycle ElliottScaleLifecycle, reason ElliottScaleReason, edge ElliottScaleEdge) (ElliottScaleEvent, error) {
	if lifecycle > ElliottScaleEnded || reason > ElliottScaleCapRetired {
		return ElliottScaleEvent{}, errors.New("量表关系事件生命周期或原因无效")
	}
	return ElliottScaleEvent{asOf, lifecycle, reason, edge}, nil
}

func ValidateElliottScales(scales []ElliottScale) ([]ElliottScale, error) {
	if len(scales) < 2 || len(scales) > ElliottScaleMaxScales {
		return nil, fmt.Errorf("量表层级需要二至 %d 个量表，实际为 %d", ElliottScaleMaxScales, len(scales))
	}
	seen := map[string]bool{}
	for i, scale := range scales {
		if scale.Rank != i {
			return nil, fmt.Errorf("量表 %s 排名 %d 与声明位置 %d 不匹配", scale.Name, scale.Rank, i)
		}
		if seen[scale.Name] {
			return nil, fmt.Errorf("量表名称重复：%s", scale.Name)
		}
		seen[scale.Name] = true
	}
	return slices.Clone(scales), nil
}

func ValidateElliottScaleLinks(scales []ElliottScale, links []ElliottScaleLink) error {
	byName := map[string]ElliottScale{}
	for _, scale := range scales {
		byName[scale.Name] = scale
	}
	for _, link := range links {
		if link.Parent == link.Child {
			return fmt.Errorf("拒绝自链接：%s", link.Parent)
		}
		if _, ok := byName[link.Parent]; !ok {
			return fmt.Errorf("链接引用未声明量表：%s -> %s", link.Parent, link.Child)
		}
		if _, ok := byName[link.Child]; !ok {
			return fmt.Errorf("链接引用未声明量表：%s -> %s", link.Parent, link.Child)
		}
	}
	children := map[string][]string{}
	for _, link := range links {
		children[link.Parent] = append(children[link.Parent], link.Child)
	}
	done := map[string]bool{}
	var detectCycle func(string, map[string]bool) error
	detectCycle = func(node string, path map[string]bool) error {
		if done[node] {
			return nil
		}
		if path[node] {
			return fmt.Errorf("拒绝循环链接：%s", node)
		}
		path[node] = true
		for _, child := range children[node] {
			if err := detectCycle(child, path); err != nil {
				return err
			}
		}
		delete(path, node)
		done[node] = true
		return nil
	}
	for _, scale := range scales {
		if err := detectCycle(scale.Name, map[string]bool{}); err != nil {
			return err
		}
	}
	for _, link := range links {
		parentRank, childRank := byName[link.Parent].Rank, byName[link.Child].Rank
		if childRank < parentRank {
			return fmt.Errorf("拒绝反向链接：%s -> %s", link.Parent, link.Child)
		}
		if childRank != parentRank+1 {
			return fmt.Errorf("仅允许相邻量表链接：%s -> %s", link.Parent, link.Child)
		}
	}
	return nil
}

func AdjacentElliottScaleLinks(scales []ElliottScale) []ElliottScaleLink {
	links := make([]ElliottScaleLink, 0, len(scales)-1)
	for i := range len(scales) - 1 {
		links = append(links, ElliottScaleLink{scales[i].Name, scales[i+1].Name})
	}
	return links
}

func ElliottScaleDigest(text string) string {
	hash := sha256.Sum256([]byte(text))
	return fmt.Sprintf("%x", hash[:16])
}

// ElliottScaleRelationLineage 跟踪观察之间活跃关系边的版本与终止原因。
type ElliottScaleRelationLineage struct {
	active              map[string]ElliottScaleEdge
	parentSlotByEdgeKey map[string]string
}

func NewElliottScaleRelationLineage() *ElliottScaleRelationLineage {
	return &ElliottScaleRelationLineage{active: map[string]ElliottScaleEdge{}, parentSlotByEdgeKey: map[string]string{}}
}

func ElliottScaleParentRef(scale, candidateKey string) string { return scale + "|" + candidateKey }

type ElliottScaleObservation struct {
	CurrentParentSlots   map[string]string
	InvalidatedScales    map[string]bool
	OmittedEdgeKeys      map[string]bool
	ChildEvidencePresent func(ElliottScaleEdge) bool
}

func NewElliottScaleObservation(parentSlots map[string]string, invalidated, omitted map[string]bool, childEvidencePresent func(ElliottScaleEdge) bool) (ElliottScaleObservation, error) {
	if childEvidencePresent == nil {
		return ElliottScaleObservation{}, errors.New("量表观察需要子证据回调")
	}
	return ElliottScaleObservation{maps.Clone(parentSlots), maps.Clone(invalidated), maps.Clone(omitted), childEvidencePresent}, nil
}

func (l *ElliottScaleRelationLineage) Advance(asOfIndex int, retained []ElliottScaleEdge, observation ElliottScaleObservation) []ElliottScaleEvent {
	next := map[string]ElliottScaleEdge{}
	for _, edge := range retained {
		next[edge.Key] = edge
	}
	events := make([]ElliottScaleEvent, 0)
	activeKeys := sortedStringKeys(l.active)
	for _, key := range activeKeys {
		if _, exists := next[key]; !exists {
			ended := l.active[key]
			event, err := NewElliottScaleEvent(asOfIndex, ElliottScaleEnded, l.endReason(ended, observation), ended)
			if err != nil {
				panic(err)
			}
			events = append(events, event)
		}
	}
	nextKeys := sortedStringKeys(next)
	for _, key := range nextKeys {
		previous, existed := l.active[key]
		edge := next[key]
		if !existed {
			event, err := NewElliottScaleEvent(asOfIndex, ElliottScaleActive, ElliottScaleObserved, edge)
			if err != nil {
				panic(err)
			}
			events = append(events, event)
		} else if previous.Version != edge.Version {
			event, err := NewElliottScaleEvent(asOfIndex, ElliottScaleActive, ElliottScaleRevised, edge)
			if err != nil {
				panic(err)
			}
			events = append(events, event)
		}
	}
	for _, event := range events {
		if event.Lifecycle == ElliottScaleEnded {
			delete(l.parentSlotByEdgeKey, event.Edge.Key)
		}
	}
	for _, key := range nextKeys {
		edge := next[key]
		if slot, ok := observation.CurrentParentSlots[ElliottScaleParentRef(edge.ParentScale, edge.ParentCandidateKey)]; ok {
			l.parentSlotByEdgeKey[edge.Key] = slot
		}
	}
	l.active = maps.Clone(next)
	return slices.Clone(events)
}

func (l *ElliottScaleRelationLineage) ActiveCount() int { return len(l.active) }

func (l *ElliottScaleRelationLineage) endReason(ended ElliottScaleEdge, observation ElliottScaleObservation) ElliottScaleReason {
	if _, exists := observation.CurrentParentSlots[ElliottScaleParentRef(ended.ParentScale, ended.ParentCandidateKey)]; exists {
		if observation.OmittedEdgeKeys[ended.Key] {
			return ElliottScaleCapRetired
		}
		if observation.ChildEvidencePresent(ended) {
			return ElliottScaleSuperseded
		}
		return ElliottScaleChildWithdrawn
	}
	if observation.InvalidatedScales[ended.ParentScale] {
		return ElliottScaleParentInvalidated
	}
	if slot, ok := l.parentSlotByEdgeKey[ended.Key]; ok {
		for _, current := range observation.CurrentParentSlots {
			if current == slot {
				return ElliottScaleParentRevised
			}
		}
	}
	return ElliottScaleParentRetired
}

func sortedStringKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
