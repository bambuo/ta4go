package ta

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/biuware/ta4go/num"
)

// ElliottWaveDirection 是拓扑假设的封闭两值方向。
type ElliottWaveDirection uint8

const (
	ElliottWaveBullish ElliottWaveDirection = iota
	ElliottWaveBearish
)

func (d ElliottWaveDirection) Mirror() ElliottWaveDirection {
	if d == ElliottWaveBullish {
		return ElliottWaveBearish
	}
	return ElliottWaveBullish
}

func (d ElliottWaveDirection) String() string {
	if d == ElliottWaveBullish {
		return "BULLISH"
	}
	if d == ElliottWaveBearish {
		return "BEARISH"
	}
	return "UNKNOWN"
}

// ElliottEvidenceState 是关系规则评估的显式结构化状态。
type ElliottEvidenceState uint8

const (
	ElliottEvidencePass ElliottEvidenceState = iota
	ElliottEvidenceFail
	ElliottEvidencePending
	ElliottEvidenceUnavailable
	ElliottEvidenceNotApplicable
)

func (s ElliottEvidenceState) String() string {
	switch s {
	case ElliottEvidencePass:
		return "PASS"
	case ElliottEvidenceFail:
		return "FAIL"
	case ElliottEvidencePending:
		return "PENDING"
	case ElliottEvidenceUnavailable:
		return "UNAVAILABLE"
	case ElliottEvidenceNotApplicable:
		return "NOT_APPLICABLE"
	default:
		return "UNKNOWN"
	}
}

// ElliottConfirmedPivot 是不带级别元数据、具有因果确认来源的枢轴。
type ElliottConfirmedPivot struct {
	PivotIndex, ConfirmationIndex int
	Price                         num.Num
	Type                          PivotType
}

func NewElliottConfirmedPivot(pivotIndex, confirmationIndex int, price num.Num, pivotType PivotType) (ElliottConfirmedPivot, error) {
	if pivotIndex < 0 {
		return ElliottConfirmedPivot{}, errors.New("枢轴索引不能为负")
	}
	if confirmationIndex < pivotIndex {
		return ElliottConfirmedPivot{}, errors.New("确认索引不能早于枢轴索引")
	}
	if !finiteNumber(price) {
		return ElliottConfirmedPivot{}, errors.New("确认枢轴价格必须有限")
	}
	if pivotType > PivotLow {
		return ElliottConfirmedPivot{}, errors.New("确认枢轴类型无效")
	}
	return ElliottConfirmedPivot{pivotIndex, confirmationIndex, price, pivotType}, nil
}

func (p ElliottConfirmedPivot) ConfirmedAt(barIndex int) bool { return p.ConfirmationIndex <= barIndex }

// ElliottPivotHistory 保存按严格递增索引规范化后的已确认枢轴。
type ElliottPivotHistory struct{ pivots []ElliottConfirmedPivot }

func elliottChooseMoreExtremeConfirmed(first, second ElliottConfirmedPivot) ElliottConfirmedPivot {
	secondMoreExtreme := false
	firstMoreExtreme := false
	if second.Type == PivotHigh {
		secondMoreExtreme = first.Price.Less(second.Price)
		firstMoreExtreme = second.Price.Less(first.Price)
	} else {
		secondMoreExtreme = second.Price.Less(first.Price)
		firstMoreExtreme = first.Price.Less(second.Price)
	}
	if secondMoreExtreme {
		return second
	}
	if firstMoreExtreme {
		return first
	}
	// 相等的极值保留后续枢轴。
	return second
}

func NewElliottPivotHistory(raw []ElliottConfirmedPivot) (ElliottPivotHistory, error) {
	normalized := make([]ElliottConfirmedPivot, 0, len(raw))
	for _, pivot := range raw {
		if len(normalized) > 0 {
			previous := normalized[len(normalized)-1]
			if pivot.PivotIndex <= previous.PivotIndex {
				return ElliottPivotHistory{}, errors.New("枢轴索引必须严格递增")
			}
			if pivot.Type == previous.Type {
				normalized[len(normalized)-1] = elliottChooseMoreExtremeConfirmed(previous, pivot)
				continue
			}
		}
		normalized = append(normalized, pivot)
	}
	return ElliottPivotHistory{pivots: slices.Clone(normalized)}, nil
}

func (h ElliottPivotHistory) Pivots() []ElliottConfirmedPivot {
	return slices.Clone(h.pivots)
}
func (h ElliottPivotHistory) Size() int { return len(h.pivots) }

func (h ElliottPivotHistory) AsOf(barIndex int) []ElliottConfirmedPivot {
	visible := make([]ElliottConfirmedPivot, 0, len(h.pivots))
	for _, pivot := range h.pivots {
		if pivot.ConfirmedAt(barIndex) {
			visible = append(visible, pivot)
		}
	}
	if len(visible) == 0 {
		return []ElliottConfirmedPivot{}
	}
	normalized, err := NewElliottPivotHistory(visible)
	if err != nil {
		panic(err)
	}
	return normalized.Pivots()
}

// ElliottTopologyGrammar 是由连续交替枢轴描述的结构语法。
type ElliottTopologyGrammar uint8

const (
	ElliottMotive5Grammar ElliottTopologyGrammar = iota
	ElliottCorrective3Grammar
	ElliottCycle53Grammar
)

func (g ElliottTopologyGrammar) LegCount() int {
	switch g {
	case ElliottMotive5Grammar:
		return 5
	case ElliottCorrective3Grammar:
		return 3
	case ElliottCycle53Grammar:
		return 8
	default:
		return 0
	}
}

func (g ElliottTopologyGrammar) RequiredPivots() int { return g.LegCount() + 1 }

func (g ElliottTopologyGrammar) String() string {
	switch g {
	case ElliottMotive5Grammar:
		return "MOTIVE_5"
	case ElliottCorrective3Grammar:
		return "CORRECTIVE_3"
	case ElliottCycle53Grammar:
		return "CYCLE_5_3"
	default:
		return "UNKNOWN"
	}
}

// ElliottTopologyCandidate 是连续确认枢轴的有限、确定语法候选。
type ElliottTopologyCandidate struct {
	Grammar   ElliottTopologyGrammar
	Direction ElliottWaveDirection
	Pivots    []ElliottConfirmedPivot
}

func ValidateElliottTopologyPivots(grammar ElliottTopologyGrammar, pivots []ElliottConfirmedPivot) error {
	if len(pivots) != grammar.RequiredPivots() {
		return fmt.Errorf("%s 需要 %d 个枢轴，实际为 %d", grammar, grammar.RequiredPivots(), len(pivots))
	}
	for i := 1; i < len(pivots); i++ {
		if pivots[i].PivotIndex <= pivots[i-1].PivotIndex {
			return errors.New("候选枢轴索引必须严格递增")
		}
		if pivots[i].Type == pivots[i-1].Type {
			return errors.New("候选枢轴类型必须交替")
		}
	}
	return nil
}

func NewElliottTopologyCandidate(grammar ElliottTopologyGrammar, direction ElliottWaveDirection, pivots []ElliottConfirmedPivot) (ElliottTopologyCandidate, error) {
	if grammar > ElliottCycle53Grammar || direction > ElliottWaveBearish {
		return ElliottTopologyCandidate{}, errors.New("拓扑候选语法或方向无效")
	}
	if err := ValidateElliottTopologyPivots(grammar, pivots); err != nil {
		return ElliottTopologyCandidate{}, err
	}
	return ElliottTopologyCandidate{grammar, direction, slices.Clone(pivots)}, nil
}

func (c ElliottTopologyCandidate) LegStartPrice(legIndex int) num.Num {
	return c.Pivots[legIndex].Price
}
func (c ElliottTopologyCandidate) LegEndPrice(legIndex int) num.Num {
	return c.Pivots[legIndex+1].Price
}
func (c ElliottTopologyCandidate) LegSize(legIndex int) num.Num {
	size := c.LegEndPrice(legIndex).Sub(c.LegStartPrice(legIndex))
	if c.Direction == ElliottWaveBullish {
		return size
	}
	return size.Negate()
}
func (c ElliottTopologyCandidate) StartBarIndex() int { return c.Pivots[0].PivotIndex }
func (c ElliottTopologyCandidate) EndBarIndex() int   { return c.Pivots[len(c.Pivots)-1].PivotIndex }

// ElliottTopologyStatus 是拓扑识别的显式结果。
type ElliottTopologyStatus uint8

const (
	ElliottTopologyInsufficientHistory ElliottTopologyStatus = iota
	ElliottTopologyNoMatch
	ElliottTopologyForming
	ElliottTopologyComplete
	ElliottTopologyAmbiguous
	ElliottTopologyInvalidated
)

// ElliottTopologyAnalysis 是一次有界拓扑评估的不可变结果。
type ElliottTopologyAnalysis struct {
	Status               ElliottTopologyStatus
	Direction            *ElliottWaveDirection
	Candidates           []ElliottTopologyCandidate
	Explanation          string
	FormingStartBarIndex int
	FormingEndBarIndex   int
}

const elliottTopologyMaxCandidates = 64

func NewElliottTopologyAnalysis(status ElliottTopologyStatus, direction *ElliottWaveDirection, candidates []ElliottTopologyCandidate, explanation string, formingStart, formingEnd int) (ElliottTopologyAnalysis, error) {
	if status > ElliottTopologyInvalidated {
		return ElliottTopologyAnalysis{}, errors.New("拓扑状态无效")
	}
	if err := validateElliottTopologyCandidateCount(status, len(candidates)); err != nil {
		return ElliottTopologyAnalysis{}, err
	}
	var candidateDirection *ElliottWaveDirection
	if status == ElliottTopologyComplete && len(candidates) == 1 {
		value := candidates[0].Direction
		candidateDirection = &value
	}
	if err := validateElliottTopologyDirection(status, direction, candidateDirection); err != nil {
		return ElliottTopologyAnalysis{}, err
	}
	if status == ElliottTopologyForming {
		if formingStart < 0 || formingEnd < formingStart {
			return ElliottTopologyAnalysis{}, errors.New("FORMING 需要有序的枢轴范围")
		}
	} else if formingStart != -1 || formingEnd != -1 {
		return ElliottTopologyAnalysis{}, errors.New("只有 FORMING 可以携带枢轴范围")
	}
	var directionCopy *ElliottWaveDirection
	if direction != nil {
		value := *direction
		directionCopy = &value
	}
	return ElliottTopologyAnalysis{status, directionCopy, slices.Clone(candidates), explanation, formingStart, formingEnd}, nil
}

func validateElliottTopologyCandidateCount(status ElliottTopologyStatus, count int) error {
	if count > elliottTopologyMaxCandidates {
		return fmt.Errorf("候选数量超过上限：%d", count)
	}
	if status == ElliottTopologyComplete && count != 1 {
		return errors.New("COMPLETE 必须恰有一个候选")
	}
	if status == ElliottTopologyAmbiguous && count < 2 {
		return errors.New("AMBIGUOUS 至少需要两个并列候选")
	}
	if status != ElliottTopologyComplete && status != ElliottTopologyAmbiguous && count != 0 {
		return errors.New("当前状态不能携带候选")
	}
	return nil
}

func validateElliottTopologyDirection(status ElliottTopologyStatus, direction, candidateDirection *ElliottWaveDirection) error {
	if status == ElliottTopologyComplete {
		if direction == nil || candidateDirection == nil || *direction != *candidateDirection {
			return errors.New("COMPLETE 方向必须与唯一候选一致")
		}
	} else if status == ElliottTopologyForming {
		if direction == nil {
			return errors.New("FORMING 需要方向")
		}
	} else if direction != nil {
		return errors.New("当前状态不能携带方向")
	}
	return nil
}

func elliottTopologySimple(status ElliottTopologyStatus, explanation string) ElliottTopologyAnalysis {
	return ElliottTopologyAnalysis{Status: status, Candidates: []ElliottTopologyCandidate{}, Explanation: explanation, FormingStartBarIndex: -1, FormingEndBarIndex: -1}
}
func ElliottTopologyInsufficientHistoryResult(explanation string) ElliottTopologyAnalysis {
	return elliottTopologySimple(ElliottTopologyInsufficientHistory, explanation)
}
func ElliottTopologyNoMatchResult(explanation string) ElliottTopologyAnalysis {
	return elliottTopologySimple(ElliottTopologyNoMatch, explanation)
}
func ElliottTopologyInvalidatedResult(explanation string) ElliottTopologyAnalysis {
	return elliottTopologySimple(ElliottTopologyInvalidated, explanation)
}
func ElliottTopologyFormingResult(direction ElliottWaveDirection, startBar, endBar int, explanation string) ElliottTopologyAnalysis {
	d := direction
	return ElliottTopologyAnalysis{Status: ElliottTopologyForming, Direction: &d, Candidates: []ElliottTopologyCandidate{}, Explanation: explanation, FormingStartBarIndex: startBar, FormingEndBarIndex: endBar}
}

// ElliottTopologyAnalyzer 在连续确认枢轴上执行有界确定性语法匹配。
type ElliottTopologyAnalyzer struct{ maxHistoryPivots int }

func NewElliottTopologyAnalyzer() *ElliottTopologyAnalyzer {
	return &ElliottTopologyAnalyzer{maxHistoryPivots: 200}
}

func NewElliottTopologyAnalyzerWithMaxHistory(maxHistoryPivots int) (*ElliottTopologyAnalyzer, error) {
	if maxHistoryPivots < 2 {
		return nil, errors.New("最大历史枢轴数至少为二")
	}
	return &ElliottTopologyAnalyzer{maxHistoryPivots: maxHistoryPivots}, nil
}

func (a *ElliottTopologyAnalyzer) Analyze(grammar ElliottTopologyGrammar, history ElliottPivotHistory, asOfIndex int) ElliottTopologyAnalysis {
	confirmed := history.AsOf(asOfIndex)
	return a.AnalyzeConfirmedAt(grammar, confirmed, &asOfIndex)
}

func (a *ElliottTopologyAnalyzer) AnalyzeConfirmed(grammar ElliottTopologyGrammar, confirmed []ElliottConfirmedPivot) ElliottTopologyAnalysis {
	return a.AnalyzeConfirmedAt(grammar, confirmed, nil)
}

func (a *ElliottTopologyAnalyzer) AnalyzeConfirmedAt(grammar ElliottTopologyGrammar, confirmed []ElliottConfirmedPivot, observationIndex *int) ElliottTopologyAnalysis {
	if grammar > ElliottCycle53Grammar {
		panic("拓扑语法无效")
	}
	windowStart := max(0, len(confirmed)-a.maxHistoryPivots)
	window := slices.Clone(confirmed[windowStart:])
	if len(window) < 2 {
		return ElliottTopologyInsufficientHistoryResult(fmt.Sprintf("need at least two confirmed pivots, got %d", len(window)))
	}
	live := make([]ElliottTopologyCandidate, 0)
	breached := make([]ElliottTopologyCandidate, 0)
	for _, direction := range []ElliottWaveDirection{ElliottWaveBullish, ElliottWaveBearish} {
		for start := range len(window) - grammar.RequiredPivots() + 1 {
			candidate, ok := a.buildCandidate(grammar, direction, window, start)
			if !ok || !ElliottTopologyMatchesShape(grammar, direction, candidate.Pivots) {
				continue
			}
			if a.isBreachedByAnyLaterPivot(candidate, window) {
				breached = append(breached, candidate)
			} else {
				live = append(live, candidate)
			}
		}
	}
	slices.SortStableFunc(live, elliottTopologyChronological)
	slices.SortStableFunc(breached, elliottTopologyChronological)
	var breachedByObservation *ElliottTopologyCandidate
	for i := range breached {
		candidate := breached[i]
		breachedNow := false
		if observationIndex == nil {
			newest := window[len(window)-1]
			breachedNow = candidate.EndBarIndex() < newest.PivotIndex && elliottTopologyOriginBreach(candidate, newest)
		} else {
			for _, pivot := range window {
				if pivot.ConfirmationIndex == *observationIndex && pivot.PivotIndex > candidate.EndBarIndex() && elliottTopologyOriginBreach(candidate, pivot) {
					breachedNow = true
					break
				}
			}
		}
		if breachedNow && (breachedByObservation == nil || candidate.EndBarIndex() > breachedByObservation.EndBarIndex()) {
			copyCandidate := candidate
			breachedByObservation = &copyCandidate
		}
	}
	if breachedByObservation != nil && !elliottTopologyHasNewerLive(live, *breachedByObservation) {
		subject := "newest confirmed pivot"
		if observationIndex != nil {
			subject = fmt.Sprintf("newly confirmed pivot at bar %d", *observationIndex)
		}
		explanation := fmt.Sprintf("%s breached the origin of the most recent %s %s candidate spanning bars %d-%d", subject, breachedByObservation.Direction, grammar, breachedByObservation.StartBarIndex(), breachedByObservation.EndBarIndex())
		return ElliottTopologyInvalidatedResult(explanation)
	}
	if len(live) == 1 {
		explanation := fmt.Sprintf("single %s candidate spans bars %d-%d", grammar, live[0].StartBarIndex(), live[0].EndBarIndex())
		return a.loneCompletion(grammar, window, live, live[0], explanation)
	}
	if len(live) > 1 {
		newestLive := live[len(live)-1]
		current := make([]ElliottTopologyCandidate, 0)
		for _, candidate := range live {
			if candidate.EndBarIndex() > newestLive.StartBarIndex() {
				current = append(current, candidate)
			}
		}
		if len(current) == 1 {
			explanation := fmt.Sprintf("newest %s candidate spans bars %d-%d", grammar, current[0].StartBarIndex(), current[0].EndBarIndex())
			return a.loneCompletion(grammar, window, current, current[0], explanation)
		}
		if len(current) > 1 {
			if forming, ok := a.disjointFormingSuffix(grammar, window, current); ok {
				return forming
			}
			bounded := boundedMostRecentElliottCandidates(current)
			result, err := NewElliottTopologyAnalysis(ElliottTopologyAmbiguous, nil, bounded, fmt.Sprintf("%d of %d tied %s candidates remain", len(bounded), len(current), grammar), -1, -1)
			if err != nil {
				panic(err)
			}
			return result
		}
	}
	if forming, ok := a.DetectForming(grammar, window, math.MinInt); ok {
		return forming
	}
	if len(window) < grammar.RequiredPivots() {
		return ElliottTopologyNoMatchResult(fmt.Sprintf("no %s prefix or complete candidate in %d pivots", grammar, len(window)))
	}
	return ElliottTopologyNoMatchResult(fmt.Sprintf("no %s candidate in %d confirmed pivots", grammar, len(window)))
}

func (a *ElliottTopologyAnalyzer) isBreachedByAnyLaterPivot(candidate ElliottTopologyCandidate, window []ElliottConfirmedPivot) bool {
	for _, pivot := range window {
		if pivot.PivotIndex > candidate.EndBarIndex() && elliottTopologyOriginBreach(candidate, pivot) {
			return true
		}
	}
	return false
}

func (a *ElliottTopologyAnalyzer) loneCompletion(grammar ElliottTopologyGrammar, window []ElliottConfirmedPivot, candidates []ElliottTopologyCandidate, completion ElliottTopologyCandidate, explanation string) ElliottTopologyAnalysis {
	if forming, ok := a.disjointFormingSuffix(grammar, window, candidates); ok {
		return forming
	}
	direction := completion.Direction
	result, err := NewElliottTopologyAnalysis(ElliottTopologyComplete, &direction, candidates, explanation, -1, -1)
	if err != nil {
		panic(err)
	}
	return result
}

func (a *ElliottTopologyAnalyzer) disjointFormingSuffix(grammar ElliottTopologyGrammar, window []ElliottConfirmedPivot, candidates []ElliottTopologyCandidate) (ElliottTopologyAnalysis, bool) {
	latestCompletionEnd := candidates[len(candidates)-1].EndBarIndex()
	return a.DetectForming(grammar, window, latestCompletionEnd)
}

func elliottTopologyOriginBreach(candidate ElliottTopologyCandidate, pivot ElliottConfirmedPivot) bool {
	origin := candidate.LegStartPrice(0)
	firstLegPositive := elliottTopologyExpectedLegPositive(candidate.Grammar, 0)
	breachBelow := (candidate.Direction == ElliottWaveBullish) == firstLegPositive
	if breachBelow {
		return pivot.Price.Less(origin)
	}
	return origin.Less(pivot.Price)
}

func elliottTopologyChronological(first, second ElliottTopologyCandidate) int {
	if first.EndBarIndex() != second.EndBarIndex() {
		return first.EndBarIndex() - second.EndBarIndex()
	}
	if first.StartBarIndex() != second.StartBarIndex() {
		return first.StartBarIndex() - second.StartBarIndex()
	}
	return int(first.Direction) - int(second.Direction)
}

func elliottTopologyHasNewerLive(live []ElliottTopologyCandidate, invalidated ElliottTopologyCandidate) bool {
	for _, candidate := range live {
		if elliottTopologyChronological(candidate, invalidated) > 0 {
			return true
		}
	}
	return false
}

func (a *ElliottTopologyAnalyzer) DetectForming(grammar ElliottTopologyGrammar, window []ElliottConfirmedPivot, latestCompletionEnd int) (ElliottTopologyAnalysis, bool) {
	maxSuffix := min(len(window), grammar.RequiredPivots()-1)
	minSuffix := min(3, grammar.RequiredPivots())
	if minSuffix > maxSuffix {
		return ElliottTopologyAnalysis{}, false
	}
	for suffix := maxSuffix; suffix >= minSuffix; suffix-- {
		suffixPivots := window[len(window)-suffix:]
		if suffixPivots[0].PivotIndex <= latestCompletionEnd {
			continue
		}
		matching := make([]ElliottWaveDirection, 0, 2)
		for _, direction := range []ElliottWaveDirection{ElliottWaveBullish, ElliottWaveBearish} {
			if a.MatchesPartialShape(grammar, direction, suffixPivots) {
				matching = append(matching, direction)
			}
		}
		if len(matching) == 1 {
			direction := matching[0]
			explanation := fmt.Sprintf("partial %s prefix present in %s orientation over the %d newest pivots", grammar, direction, suffix)
			return ElliottTopologyFormingResult(direction, suffixPivots[0].PivotIndex, suffixPivots[len(suffixPivots)-1].PivotIndex, explanation), true
		}
	}
	return ElliottTopologyAnalysis{}, false
}

func boundedMostRecentElliottCandidates(complete []ElliottTopologyCandidate) []ElliottTopologyCandidate {
	if len(complete) <= elliottTopologyMaxCandidates {
		return slices.Clone(complete)
	}
	return slices.Clone(complete[len(complete)-elliottTopologyMaxCandidates:])
}

func (a *ElliottTopologyAnalyzer) buildCandidate(grammar ElliottTopologyGrammar, direction ElliottWaveDirection, window []ElliottConfirmedPivot, start int) (ElliottTopologyCandidate, bool) {
	pivots := window[start : start+grammar.RequiredPivots()]
	if !ElliottTopologyStartsInExpectedDirection(grammar, direction, pivots) {
		return ElliottTopologyCandidate{}, false
	}
	candidate, err := NewElliottTopologyCandidate(grammar, direction, pivots)
	if err != nil {
		return ElliottTopologyCandidate{}, false
	}
	return candidate, true
}

func (a *ElliottTopologyAnalyzer) ShapedCandidate(grammar ElliottTopologyGrammar, direction ElliottWaveDirection, pivots []ElliottConfirmedPivot) (ElliottTopologyCandidate, bool) {
	if len(pivots) != grammar.RequiredPivots() {
		return ElliottTopologyCandidate{}, false
	}
	candidate, ok := a.buildCandidate(grammar, direction, pivots, 0)
	if !ok || !ElliottTopologyMatchesShape(grammar, direction, candidate.Pivots) {
		return ElliottTopologyCandidate{}, false
	}
	return candidate, true
}

func ElliottTopologyStartsInExpectedDirection(grammar ElliottTopologyGrammar, direction ElliottWaveDirection, pivots []ElliottConfirmedPivot) bool {
	if len(pivots) == 0 {
		return false
	}
	firstLegPositive := elliottTopologyExpectedLegPositive(grammar, 0)
	expectedOrigin := PivotHigh
	if direction == ElliottWaveBullish {
		if firstLegPositive {
			expectedOrigin = PivotLow
		}
	} else if firstLegPositive {
		expectedOrigin = PivotHigh
	} else {
		expectedOrigin = PivotLow
	}
	return pivots[0].Type == expectedOrigin
}

func elliottTopologyCompareNumbers(first, second num.Num) int {
	if first.Equal(second) {
		return 0
	}
	if first.Less(second) {
		return -1
	}
	return 1
}

func ElliottTopologyMatchesShape(grammar ElliottTopologyGrammar, direction ElliottWaveDirection, pivots []ElliottConfirmedPivot) bool {
	for leg := range len(pivots) - 1 {
		start, end := pivots[leg].Price, pivots[leg+1].Price
		signed := elliottTopologyCompareNumbers(end, start)
		if direction == ElliottWaveBearish {
			signed = elliottTopologyCompareNumbers(start, end)
		}
		if elliottTopologyExpectedLegPositive(grammar, leg) {
			if signed <= 0 {
				return false
			}
		} else if signed >= 0 {
			return false
		}
	}
	return true
}

func (a *ElliottTopologyAnalyzer) MatchesPartialShape(grammar ElliottTopologyGrammar, direction ElliottWaveDirection, segment []ElliottConfirmedPivot) bool {
	legs := len(segment) - 1
	if legs < 1 || legs >= grammar.LegCount() || !ElliottTopologyStartsInExpectedDirection(grammar, direction, segment) {
		return false
	}
	for leg := range legs {
		if segment[leg].Type == segment[leg+1].Type {
			return false
		}
	}
	return ElliottTopologyMatchesShape(grammar, direction, segment)
}

func elliottTopologyExpectedLegPositive(grammar ElliottTopologyGrammar, leg int) bool {
	switch grammar {
	case ElliottMotive5Grammar, ElliottCycle53Grammar:
		return leg%2 == 0
	case ElliottCorrective3Grammar:
		return leg == 1
	default:
		return false
	}
}
