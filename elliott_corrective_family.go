package ta

import (
	"errors"
	"fmt"
	"math"
	"math/bits"
	"slices"
	"strconv"
	"strings"

	"github.com/biuware/ta4go/num"
	"github.com/shopspring/decimal"
)

const (
	ElliottCorrectiveProfileRevision        = 1
	ElliottCorrectiveDefaultMaxCompositions = 8
)

// ElliottCorrectiveProfile 是受限且可独立选择的修正浪族配置。
type ElliottCorrectiveProfile uint8

const (
	ElliottCorrectiveZigzagProfile ElliottCorrectiveProfile = iota
	ElliottCorrectiveRegularFlatProfile
	ElliottCorrectiveExpandedFlatProfile
	ElliottCorrectiveContractingTriangleProfile
)

func (p ElliottCorrectiveProfile) ID() string {
	switch p {
	case ElliottCorrectiveZigzagProfile:
		return "zigzag"
	case ElliottCorrectiveRegularFlatProfile:
		return "regular-flat"
	case ElliottCorrectiveExpandedFlatProfile:
		return "expanded-flat"
	case ElliottCorrectiveContractingTriangleProfile:
		return "contracting-triangle"
	default:
		return "unknown"
	}
}

func ElliottCorrectiveProfileFromID(id string) (ElliottCorrectiveProfile, error) {
	for _, profile := range []ElliottCorrectiveProfile{ElliottCorrectiveZigzagProfile, ElliottCorrectiveRegularFlatProfile, ElliottCorrectiveExpandedFlatProfile, ElliottCorrectiveContractingTriangleProfile} {
		if profile.ID() == id {
			return profile, nil
		}
	}
	return 0, fmt.Errorf("未知修正浪族配置 %q；可选值为 [zigzag regular-flat expanded-flat contracting-triangle]", id)
}

func (p ElliottCorrectiveProfile) ScenarioType() ScenarioType {
	switch p {
	case ElliottCorrectiveZigzagProfile:
		return ScenarioCorrectiveZigzag
	case ElliottCorrectiveRegularFlatProfile, ElliottCorrectiveExpandedFlatProfile:
		return ScenarioCorrectiveFlat
	case ElliottCorrectiveContractingTriangleProfile:
		return ScenarioCorrectiveTriangle
	default:
		return ScenarioUnknown
	}
}

func (p ElliottCorrectiveProfile) ParentGrammar() ElliottTopologyGrammar {
	if p == ElliottCorrectiveContractingTriangleProfile {
		return ElliottMotive5Grammar
	}
	return ElliottCorrective3Grammar
}

func (p ElliottCorrectiveProfile) ChildGrammars() []ElliottTopologyGrammar {
	switch p {
	case ElliottCorrectiveZigzagProfile:
		return []ElliottTopologyGrammar{ElliottMotive5Grammar, ElliottCorrective3Grammar, ElliottMotive5Grammar}
	case ElliottCorrectiveRegularFlatProfile, ElliottCorrectiveExpandedFlatProfile:
		return []ElliottTopologyGrammar{ElliottCorrective3Grammar, ElliottCorrective3Grammar, ElliottMotive5Grammar}
	case ElliottCorrectiveContractingTriangleProfile:
		return []ElliottTopologyGrammar{ElliottCorrective3Grammar, ElliottCorrective3Grammar, ElliottCorrective3Grammar, ElliottCorrective3Grammar, ElliottCorrective3Grammar}
	default:
		return nil
	}
}

func (p ElliottCorrectiveProfile) Subdivision() string {
	grammars := p.ChildGrammars()
	counts := make([]string, len(grammars))
	for i, grammar := range grammars {
		counts[i] = strconv.Itoa(grammar.LegCount())
	}
	return strings.Join(counts, "-")
}

func (p ElliottCorrectiveProfile) HasTolerances() bool {
	return p == ElliottCorrectiveRegularFlatProfile
}

// ElliottCorrectiveSpec 是带实验性容差区间的选定修正浪族配置。
type ElliottCorrectiveSpec struct {
	Profile        ElliottCorrectiveProfile
	MinRetracement *decimal.Decimal
	MaxOvershoot   *decimal.Decimal
}

func normalizeElliottCorrectiveDecimal(value decimal.Decimal) decimal.Decimal {
	normalized, err := decimal.NewFromString(value.String())
	if err != nil {
		return value
	}
	return normalized
}

// NewElliottCorrectiveSpec 验证仅普通平盘可携带的容差带并去除尾随零。
func NewElliottCorrectiveSpec(profile ElliottCorrectiveProfile, minRetracement, maxOvershoot *decimal.Decimal) (ElliottCorrectiveSpec, error) {
	if profile > ElliottCorrectiveContractingTriangleProfile {
		return ElliottCorrectiveSpec{}, errors.New("修正浪族配置无效")
	}
	if profile.HasTolerances() {
		if minRetracement == nil || maxOvershoot == nil {
			return ElliottCorrectiveSpec{}, errors.New("regular-flat 必须提供回调下界与超调上界")
		}
		if minRetracement.Sign() <= 0 || minRetracement.GreaterThan(decimal.NewFromInt(1)) {
			return ElliottCorrectiveSpec{}, fmt.Errorf("minRetracement 必须位于 (0, 1]，实际为 %s", minRetracement.String())
		}
		if maxOvershoot.Sign() <= 0 {
			return ElliottCorrectiveSpec{}, fmt.Errorf("maxOvershoot 必须为正数，实际为 %s", maxOvershoot.String())
		}
		minimum := normalizeElliottCorrectiveDecimal(*minRetracement)
		maximum := normalizeElliottCorrectiveDecimal(*maxOvershoot)
		return ElliottCorrectiveSpec{Profile: profile, MinRetracement: &minimum, MaxOvershoot: &maximum}, nil
	}
	if minRetracement != nil || maxOvershoot != nil {
		return ElliottCorrectiveSpec{}, fmt.Errorf("配置 %s 没有容差带，必须移除 minRetracement 与 maxOvershoot", profile.ID())
	}
	return ElliottCorrectiveSpec{Profile: profile}, nil
}

// NewDefaultElliottCorrectiveSpec 使用声明好的默认容差构造配置。
func NewDefaultElliottCorrectiveSpec(profile ElliottCorrectiveProfile) (ElliottCorrectiveSpec, error) {
	if profile.HasTolerances() {
		minimum := decimal.RequireFromString("0.9")
		maximum := decimal.RequireFromString("0.1")
		return NewElliottCorrectiveSpec(profile, &minimum, &maximum)
	}
	return NewElliottCorrectiveSpec(profile, nil, nil)
}

// Version 返回包含有效容差带的配置版本文本。
func (s ElliottCorrectiveSpec) Version() string {
	text := s.Profile.ID() + "/" + strconv.Itoa(ElliottCorrectiveProfileRevision)
	if s.Profile.HasTolerances() && s.MinRetracement != nil && s.MaxOvershoot != nil {
		text += "{minRetracement=" + s.MinRetracement.String() + ",maxOvershoot=" + s.MaxOvershoot.String() + "}"
	}
	return text
}

// ElliottCorrectiveStatus 是一个父候选对某配置的整体结论。
type ElliottCorrectiveStatus uint8

const (
	ElliottCorrectiveVerified ElliottCorrectiveStatus = iota
	ElliottCorrectiveShapeCompatible
	ElliottCorrectiveOutsideProfile
	ElliottCorrectiveUnavailable
)

func (s ElliottCorrectiveStatus) String() string {
	switch s {
	case ElliottCorrectiveVerified:
		return "VERIFIED"
	case ElliottCorrectiveShapeCompatible:
		return "SHAPE_COMPATIBLE"
	case ElliottCorrectiveOutsideProfile:
		return "OUTSIDE_PROFILE"
	case ElliottCorrectiveUnavailable:
		return "UNAVAILABLE"
	default:
		return "UNKNOWN"
	}
}

func (s ElliottCorrectiveStatus) Label() string {
	return strings.ToLower(strings.ReplaceAll(s.String(), "_", "-"))
}

// ElliottCorrectiveLegState 表示单个父腿的细分证据状态。
type ElliottCorrectiveLegState uint8

const (
	ElliottCorrectiveLegSupported ElliottCorrectiveLegState = iota
	ElliottCorrectiveLegConflicting
	ElliottCorrectiveLegPending
	ElliottCorrectiveLegNoEvidence
)

func (s ElliottCorrectiveLegState) String() string {
	switch s {
	case ElliottCorrectiveLegSupported:
		return "SUPPORTED"
	case ElliottCorrectiveLegConflicting:
		return "CONFLICTING"
	case ElliottCorrectiveLegPending:
		return "PENDING"
	case ElliottCorrectiveLegNoEvidence:
		return "NO_EVIDENCE"
	default:
		return "UNKNOWN"
	}
}

func (s ElliottCorrectiveLegState) Label() string {
	return strings.ToLower(strings.ReplaceAll(s.String(), "_", "-"))
}

// ElliottCorrectiveChildEdge 是某父腿查询到的子关系证据。
type ElliottCorrectiveChildEdge struct {
	Key               string
	Version           string
	State             ElliottScaleRelationState
	ChildCandidateKey string
	ChildPivots       []ElliottConfirmedPivot
	ChildPivotCount   int
	AvailableAt       int
	Predicates        []ElliottScalePredicate
}

// ElliottCorrectiveLeg 汇总某条父腿的期望语法与全部查询边。
type ElliottCorrectiveLeg struct {
	Leg      int
	Expected ElliottTopologyGrammar
	State    ElliottCorrectiveLegState
	Edges    []ElliottCorrectiveChildEdge
}

// ElliottCorrectiveComposition 是通过各腿已支持边组合得到的一个细分身份。
type ElliottCorrectiveComposition struct {
	Key      string
	EdgeKeys []string
}

// ElliottCorrectiveVerdict 是对单个父候选的不可变判断。
type ElliottCorrectiveVerdict struct {
	Key                   string
	Version               string
	Spec                  ElliottCorrectiveSpec
	ParentScale           string
	ParentCandidateKey    string
	ParentVersion         string
	ParentDirection       ElliottWaveDirection
	ParentPivots          []ElliottConfirmedPivot
	Status                ElliottCorrectiveStatus
	Reason                string
	Envelope              []ElliottScalePredicate
	Legs                  []ElliottCorrectiveLeg
	Compositions          []ElliottCorrectiveComposition
	CompositionCount      int64
	CompositionsTruncated bool
	EvidenceComplete      bool
	AvailableAt           int
}

// EvaluateElliottCorrectiveFamily 将单个父候选与配置进行比较，不搜索或替换枢轴。
func EvaluateElliottCorrectiveFamily(spec ElliottCorrectiveSpec, parentScale string, parent ElliottScaleParent, edges []ElliottScaleEdge, evidenceComplete bool, maxCompositions int) (ElliottCorrectiveVerdict, error) {
	if maxCompositions < 1 {
		return ElliottCorrectiveVerdict{}, errors.New("maxCompositions 必须为正数")
	}
	normalizedSpec, err := NewElliottCorrectiveSpec(spec.Profile, spec.MinRetracement, spec.MaxOvershoot)
	if err != nil {
		return ElliottCorrectiveVerdict{}, err
	}
	spec = normalizedSpec
	profile := spec.Profile
	candidate := parent.Candidate
	if candidate.Grammar != profile.ParentGrammar() {
		return ElliottCorrectiveVerdict{}, fmt.Errorf("配置 %s 判断 %s 父级，而不是 %s", profile.ID(), profile.ParentGrammar(), candidate.Grammar)
	}
	if candidate.Direction > ElliottWaveBearish {
		return ElliottCorrectiveVerdict{}, errors.New("父候选方向无效")
	}
	if err := ValidateElliottTopologyPivots(candidate.Grammar, candidate.Pivots); err != nil {
		return ElliottCorrectiveVerdict{}, fmt.Errorf("父候选枢轴无效：%w", err)
	}
	pivots := slices.Clone(candidate.Pivots)
	var envelope []ElliottScalePredicate
	if profile == ElliottCorrectiveContractingTriangleProfile {
		envelope = elliottTriangleEnvelope(pivots)
	} else {
		envelope, err = elliottABCEnvelope(spec, pivots)
		if err != nil {
			return ElliottCorrectiveVerdict{}, err
		}
	}
	legs := elliottCorrectiveLegs(profile, parentScale, parent, edges)
	availableAt := 0
	for _, pivot := range pivots {
		availableAt = max(availableAt, pivot.ConfirmationIndex)
	}
	for _, leg := range legs {
		for _, edge := range leg.Edges {
			availableAt = max(availableAt, edge.AvailableAt)
		}
	}
	envelopeUnavailable, envelopeFailed := false, false
	for _, predicate := range envelope {
		envelopeUnavailable = envelopeUnavailable || predicate.State == ElliottEvidenceUnavailable
		envelopeFailed = envelopeFailed || predicate.State == ElliottEvidenceFail
	}
	allSupported, anyConflict := true, false
	for _, leg := range legs {
		allSupported = allSupported && leg.State == ElliottCorrectiveLegSupported
		anyConflict = anyConflict || leg.State == ElliottCorrectiveLegConflicting
	}
	status := ElliottCorrectiveShapeCompatible
	reason := "child-subdivision-unproven"
	switch {
	case envelopeUnavailable:
		status, reason = ElliottCorrectiveUnavailable, "envelope-unavailable"
	case envelopeFailed:
		status, reason = ElliottCorrectiveOutsideProfile, "envelope"
	case allSupported:
		status, reason = ElliottCorrectiveVerified, "subdivision-verified"
	case !evidenceComplete:
		status, reason = ElliottCorrectiveUnavailable, "search-bound-hit"
	case anyConflict:
		status, reason = ElliottCorrectiveOutsideProfile, "child-subdivision"
	}
	key := ElliottScaleDigest("family|" + spec.Version() + "|" + parentScale + "|" + parent.Key)
	compositions := make([]ElliottCorrectiveComposition, 0)
	var total int64
	truncated := false
	if status == ElliottCorrectiveVerified {
		supported := make([][]ElliottCorrectiveChildEdge, len(legs))
		for i, leg := range legs {
			for _, edge := range leg.Edges {
				if edge.State == ElliottScaleSubdivisionSupported {
					supported[i] = append(supported[i], edge)
				}
			}
		}
		total = 1
		for _, perLeg := range supported {
			total = elliottCorrectiveSaturatingMultiply(total, int64(len(perLeg)))
		}
		cursor := make([]int, len(supported))
		listed := min(total, int64(maxCompositions))
		for range listed {
			edgeKeys := make([]string, len(cursor))
			for leg := range cursor {
				edgeKeys[leg] = supported[leg][cursor[leg]].Key
			}
			compositions = append(compositions, ElliottCorrectiveComposition{
				Key: ElliottScaleDigest(key + "|" + strings.Join(edgeKeys, ",")), EdgeKeys: edgeKeys,
			})
			for leg := len(cursor) - 1; leg >= 0; leg-- {
				cursor[leg]++
				if cursor[leg] < len(supported[leg]) {
					break
				}
				cursor[leg] = 0
			}
		}
		truncated = total > listed
	}
	var identity strings.Builder
	identity.WriteString(spec.Version() + "|" + parent.Version + "|" + status.Label() + "|" + reason + "|" + strconv.FormatBool(evidenceComplete) + "|" + strconv.Itoa(availableAt))
	for _, predicate := range envelope {
		identity.WriteString("|" + predicate.ID + ":" + predicate.State.String() + ":" + predicate.Detail)
	}
	for _, leg := range legs {
		identity.WriteString("|leg" + strconv.Itoa(leg.Leg) + ":" + leg.State.String())
		for _, edge := range leg.Edges {
			identity.WriteString("," + edge.Version)
		}
	}
	for _, composition := range compositions {
		identity.WriteString("|" + composition.Key)
	}
	identity.WriteString("|" + strconv.FormatInt(total, 10) + strconv.FormatBool(truncated))
	return ElliottCorrectiveVerdict{
		Key: key, Version: key + "@" + ElliottScaleDigest(identity.String()), Spec: spec,
		ParentScale: parentScale, ParentCandidateKey: parent.Key, ParentVersion: parent.Version,
		ParentDirection: candidate.Direction, ParentPivots: pivots, Status: status, Reason: reason,
		Envelope: envelope, Legs: legs, Compositions: compositions, CompositionCount: total,
		CompositionsTruncated: truncated, EvidenceComplete: evidenceComplete, AvailableAt: availableAt,
	}, nil
}

func elliottCorrectiveSaturatingMultiply(left, right int64) int64 {
	high, low := bits.Mul64(uint64(left), uint64(right))
	if high != 0 || low > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(low)
}

func elliottCorrectiveLegs(profile ElliottCorrectiveProfile, parentScale string, parent ElliottScaleParent, edges []ElliottScaleEdge) []ElliottCorrectiveLeg {
	expected := profile.ChildGrammars()
	legs := make([]ElliottCorrectiveLeg, len(expected))
	for leg := range expected {
		forLeg := make([]ElliottCorrectiveChildEdge, 0)
		for _, edge := range edges {
			if edge.ParentLeg != leg || edge.ParentScale != parentScale || edge.ParentCandidateKey != parent.Key || edge.ChildGrammar == nil || *edge.ChildGrammar != expected[leg] {
				continue
			}
			forLeg = append(forLeg, ElliottCorrectiveChildEdge{
				Key: edge.Key, Version: edge.Version, State: edge.State,
				ChildCandidateKey: edge.ChildCandidateKey, ChildPivots: slices.Clone(edge.ChildPivots),
				ChildPivotCount: edge.ChildPivotCount, AvailableAt: edge.AvailableAt,
				Predicates: slices.Clone(edge.Predicates),
			})
		}
		slices.SortStableFunc(forLeg, func(first, second ElliottCorrectiveChildEdge) int {
			return strings.Compare(first.Key, second.Key)
		})
		state := ElliottCorrectiveLegNoEvidence
		hasSupported, hasConflict, hasPending := false, false, false
		for _, edge := range forLeg {
			hasSupported = hasSupported || edge.State == ElliottScaleSubdivisionSupported
			hasConflict = hasConflict || edge.State == ElliottScaleConflictingEvidence
			hasPending = hasPending || edge.State == ElliottScalePendingConfirmation
		}
		if hasSupported {
			state = ElliottCorrectiveLegSupported
		} else if hasConflict {
			state = ElliottCorrectiveLegConflicting
		} else if hasPending {
			state = ElliottCorrectiveLegPending
		}
		legs[leg] = ElliottCorrectiveLeg{Leg: leg, Expected: expected[leg], State: state, Edges: forLeg}
	}
	return legs
}

func elliottCorrectiveNumOf(origin num.Num, text string) (num.Num, error) {
	if origin.IsDouble() {
		value, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return num.NaN(), err
		}
		return num.Double(value), nil
	}
	return num.ParsePrecision(text, origin.Precision())
}

func elliottABCEnvelope(spec ElliottCorrectiveSpec, pivots []ElliottConfirmedPivot) ([]ElliottScalePredicate, error) {
	origin := pivots[0].Price
	zero := origin.FromFloat(0)
	one := origin.FromFloat(1)
	first := pivots[1].Price.Sub(origin)
	if first.IsZero() {
		return []ElliottScalePredicate{{ID: "amplitude", State: ElliottEvidenceUnavailable, Detail: "A amplitude is zero; normalized ratios are undefined"}}, nil
	}
	sign := one
	if first.Less(zero) {
		sign = one.Negate()
	}
	u1 := sign.Mul(first)
	u2 := sign.Mul(pivots[2].Price.Sub(origin))
	u3 := sign.Mul(pivots[3].Price.Sub(origin))
	predicates := []ElliottScalePredicate{
		{ID: "amplitude", State: ElliottEvidencePass, Detail: "a=" + u1.String()},
		elliottCorrectiveStatePredicate("b-below-a-end", u2.Less(u1), "u2="+u2.String()+" u1="+u1.String()),
		elliottCorrectiveStatePredicate("c-above-b-end", u2.Less(u3), "u3="+u3.String()+" u2="+u2.String()),
	}
	retracement := u1.Sub(u2)
	overshoot := u3.Sub(u1)
	ratios := "rB=" + retracement.Div(u1).String() + " oC=" + overshoot.Div(u1).String()
	switch spec.Profile {
	case ElliottCorrectiveZigzagProfile:
		predicates = append(predicates,
			elliottCorrectiveStatePredicate("b-retracement", zero.Less(retracement) && zero.Less(u2), ratios+" required 0<rB<1"),
			elliottCorrectiveStatePredicate("c-overshoot", zero.Less(overshoot), ratios+" required oC>0"),
		)
	case ElliottCorrectiveRegularFlatProfile:
		minimum, err := elliottCorrectiveNumOf(origin, spec.MinRetracement.String())
		if err != nil {
			return nil, err
		}
		maximum, err := elliottCorrectiveNumOf(origin, spec.MaxOvershoot.String())
		if err != nil {
			return nil, err
		}
		minimumText := spec.MinRetracement.String()
		maximumText := spec.MaxOvershoot.String()
		predicates = append(predicates,
			elliottCorrectiveStatePredicate("b-retracement", !retracement.Less(minimum.Mul(u1)) && !u2.Less(zero), ratios+" required "+minimumText+"<=rB<=1"),
			elliottCorrectiveStatePredicate("c-overshoot", zero.Less(overshoot) && !maximum.Mul(u1).Less(overshoot), ratios+" required 0<oC<="+maximumText),
		)
	case ElliottCorrectiveExpandedFlatProfile:
		predicates = append(predicates,
			elliottCorrectiveStatePredicate("b-retracement", u2.Less(zero), ratios+" required rB>1"),
			elliottCorrectiveStatePredicate("c-overshoot", zero.Less(overshoot), ratios+" required oC>0"),
		)
	default:
		return nil, fmt.Errorf("%s 不是 A/B/C 配置", spec.Profile.ID())
	}
	return predicates, nil
}

func elliottTriangleEnvelope(pivots []ElliottConfirmedPivot) []ElliottScalePredicate {
	origin := pivots[0].Price
	zero := origin.FromFloat(0)
	one := origin.FromFloat(1)
	first := pivots[1].Price.Sub(origin)
	if first.IsZero() {
		return []ElliottScalePredicate{{ID: "amplitude", State: ElliottEvidenceUnavailable, Detail: "A amplitude is zero; the envelope is undefined"}}
	}
	sign := one
	if first.Less(zero) {
		sign = one.Negate()
	}
	u := make([]num.Num, 6)
	for i := range u {
		u[i] = sign.Mul(pivots[i].Price.Sub(origin))
	}
	i1, i2, i3, i4, i5 := pivots[1].PivotIndex, pivots[2].PivotIndex, pivots[3].PivotIndex, pivots[4].PivotIndex, pivots[5].PivotIndex
	predicates := []ElliottScalePredicate{
		{ID: "amplitude", State: ElliottEvidencePass, Detail: "a=" + u[1].String()},
		elliottCorrectiveStatePredicate("upper-extrema-inward", u[3].Less(u[1]) && u[5].Less(u[3]), "A="+u[1].String()+" C="+u[3].String()+" E="+u[5].String()+" required A>C>E"),
		elliottCorrectiveStatePredicate("lower-extrema-inward", u[2].Less(u[4]), "B="+u[2].String()+" D="+u[4].String()+" required B<D"),
		elliottCorrectiveStatePredicate("b-inside-start-envelope", zero.Less(u[2]) && u[2].Less(u[1]), "B="+u[2].String()+" required 0<B<A="+u[1].String()),
	}
	upperAtStart := u[1]
	upperAtEnd := elliottCorrectiveLine(origin, i1, u[1], i3, u[3], i5)
	lowerAtStart := elliottCorrectiveLine(origin, i2, u[2], i4, u[4], i1)
	lowerAtEnd := elliottCorrectiveLine(origin, i2, u[2], i4, u[4], i5)
	widthStart := upperAtStart.Sub(lowerAtStart)
	widthEnd := upperAtEnd.Sub(lowerAtEnd)
	widthPrefix := "width@" + strconv.Itoa(i1) + "=" + widthStart.String() + " width@" + strconv.Itoa(i5) + "=" + widthEnd.String()
	predicates = append(predicates,
		elliottCorrectiveStatePredicate("boundaries-not-crossed", zero.Less(widthStart) && zero.Less(widthEnd), widthPrefix+" required both >0"),
		elliottCorrectiveStatePredicate("envelope-contracting", widthEnd.Less(widthStart), widthPrefix+" required start>end"),
		elliottCorrectiveStatePredicate("e-inside-envelope", !upperAtEnd.Less(u[5]) && !u[5].Less(lowerAtEnd), "E="+u[5].String()+" upper@"+strconv.Itoa(i5)+"="+upperAtEnd.String()+" lower@"+strconv.Itoa(i5)+"="+lowerAtEnd.String()+" required lower<=E<=upper (no throw-over)"),
	)
	return predicates
}

func elliottCorrectiveLine(origin num.Num, indexA int, valueA num.Num, indexB int, valueB num.Num, at int) num.Num {
	run := origin.FromFloat(float64(indexB - indexA))
	delta := origin.FromFloat(float64(at - indexA))
	return valueA.Add(valueB.Sub(valueA).Mul(delta).Div(run))
}

func elliottCorrectiveStatePredicate(id string, pass bool, detail string) ElliottScalePredicate {
	state := ElliottEvidenceFail
	if pass {
		state = ElliottEvidencePass
	}
	return ElliottScalePredicate{ID: id, State: state, Detail: detail}
}
