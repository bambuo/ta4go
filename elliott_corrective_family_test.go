package ta_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
	"github.com/shopspring/decimal"
)

func correctiveFloatText(value float64) string {
	text := strconv.FormatFloat(value, 'f', 1, 64)
	if strings.HasSuffix(text, ".0") {
		return text
	}
	return strings.TrimRight(strings.TrimRight(text, "0"), ".")
}

func correctiveCaseDoubleText(value float64) string {
	text := strconv.FormatFloat(value, 'f', -1, 64)
	if !strings.Contains(text, ".") {
		text += ".0"
	}
	return text
}

func correctiveRefPivot(t *testing.T, doubleMode bool, index int, price float64, high bool) ta.ElliottConfirmedPivot {
	t.Helper()
	pivotType := ta.PivotLow
	if high {
		pivotType = ta.PivotHigh
	}
	priceText := strconv.FormatFloat(price, 'f', -1, 64)
	if !strings.Contains(priceText, ".") {
		priceText += ".0"
	}
	value := parse(t, priceText)
	if doubleMode {
		value = num.Double(price)
	}
	pivot, err := ta.NewElliottConfirmedPivot(index, index+1, value, pivotType)
	if err != nil {
		t.Fatal(err)
	}
	return pivot
}

func correctiveABCParent(t *testing.T, doubleMode bool, a0, a1, b, c float64, direction ta.ElliottWaveDirection) ta.ElliottScaleParent {
	t.Helper()
	var pivots []ta.ElliottConfirmedPivot
	if direction == ta.ElliottWaveBearish {
		pivots = []ta.ElliottConfirmedPivot{
			correctiveRefPivot(t, doubleMode, 0, a0, true), correctiveRefPivot(t, doubleMode, 10, a1, false),
			correctiveRefPivot(t, doubleMode, 15, b, true), correctiveRefPivot(t, doubleMode, 30, c, false),
		}
	} else {
		pivots = []ta.ElliottConfirmedPivot{
			correctiveRefPivot(t, doubleMode, 0, 400-a0, false), correctiveRefPivot(t, doubleMode, 10, 400-a1, true),
			correctiveRefPivot(t, doubleMode, 15, 400-b, false), correctiveRefPivot(t, doubleMode, 30, 400-c, true),
		}
	}
	candidate, err := ta.NewElliottTopologyCandidate(ta.ElliottCorrective3Grammar, direction, pivots)
	if err != nil {
		t.Fatal(err)
	}
	return ta.ElliottScaleParent{Candidate: candidate, Key: "parent-key", Version: "parent-version"}
}

func correctiveTriangleParent(t *testing.T, doubleMode bool, values ...float64) ta.ElliottScaleParent {
	t.Helper()
	types := "LHLHLH"
	pivots := make([]ta.ElliottConfirmedPivot, len(values))
	for i, value := range values {
		pivots[i] = correctiveRefPivot(t, doubleMode, i*10, value, types[i] == 'H')
	}
	candidate, err := ta.NewElliottTopologyCandidate(ta.ElliottMotive5Grammar, ta.ElliottWaveBullish, pivots)
	if err != nil {
		t.Fatal(err)
	}
	return ta.ElliottScaleParent{Candidate: candidate, Key: "triangle-key", Version: "triangle-version"}
}

func correctiveRefEdge(t *testing.T, parent ta.ElliottScaleParent, leg int, key string, state ta.ElliottScaleRelationState, grammar ta.ElliottTopologyGrammar, scale, parentKey string, availableAt int) ta.ElliottScaleEdge {
	t.Helper()
	pivots := parent.Candidate.Pivots
	endIndex := min(leg+1, len(pivots)-1)
	edge, err := ta.NewElliottScaleEdge(ta.ElliottScaleEdge{
		Key: key, Version: key + "@v", ParentScale: scale, ChildScale: "child",
		ParentCandidateKey: parentKey, ParentVersion: parent.Version,
		ParentGrammar: parent.Candidate.Grammar, ParentDirection: parent.Candidate.Direction,
		ParentLeg: leg, ParentStart: pivots[leg], ParentEnd: pivots[endIndex], State: state,
		ChildGrammar: &grammar, ChildCandidateKey: "child-" + key, ChildVersion: "child-version-" + key,
		ChildPivots: []ta.ElliottConfirmedPivot{}, ChildPivotCount: grammar.RequiredPivots(),
		Predicates:  []ta.ElliottScalePredicate{{ID: "anchor", State: ta.ElliottEvidencePass, Detail: "exact"}},
		AvailableAt: availableAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	return edge
}

func correctiveSupportedEdges(t *testing.T, parent ta.ElliottScaleParent, scale, parentKey string, counts ...int) []ta.ElliottScaleEdge {
	t.Helper()
	grammars := []ta.ElliottTopologyGrammar{ta.ElliottMotive5Grammar, ta.ElliottCorrective3Grammar, ta.ElliottMotive5Grammar}
	edges := []ta.ElliottScaleEdge{}
	for leg, count := range counts {
		for n := range count {
			key := fmt.Sprintf("e%d-%d", leg, n)
			edges = append(edges, correctiveRefEdge(t, parent, leg, key, ta.ElliottScaleSubdivisionSupported, grammars[leg], scale, parentKey, 20+leg))
		}
	}
	return edges
}

func correctiveAllSupported(t *testing.T, parent ta.ElliottScaleParent, legs int) []ta.ElliottScaleEdge {
	t.Helper()
	grammars := []ta.ElliottTopologyGrammar{ta.ElliottCorrective3Grammar, ta.ElliottCorrective3Grammar, ta.ElliottCorrective3Grammar, ta.ElliottCorrective3Grammar, ta.ElliottCorrective3Grammar}
	if parent.Candidate.Grammar != ta.ElliottMotive5Grammar {
		grammars = []ta.ElliottTopologyGrammar{ta.ElliottMotive5Grammar, ta.ElliottCorrective3Grammar, ta.ElliottMotive5Grammar}
	}
	edges := make([]ta.ElliottScaleEdge, legs)
	for leg := range legs {
		edges[leg] = correctiveRefEdge(t, parent, leg, fmt.Sprintf("s%d", leg), ta.ElliottScaleSubdivisionSupported, grammars[leg], "parent", parent.Key, 20+leg)
	}
	return edges
}

func correctiveDefaultSpec(t *testing.T, profile ta.ElliottCorrectiveProfile) ta.ElliottCorrectiveSpec {
	t.Helper()
	spec, err := ta.NewDefaultElliottCorrectiveSpec(profile)
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func correctiveRefCase(t *testing.T, caseID string) (ta.ElliottCorrectiveSpec, string, ta.ElliottScaleParent, []ta.ElliottScaleEdge, bool, int) {
	t.Helper()
	zigzag := correctiveDefaultSpec(t, ta.ElliottCorrectiveZigzagProfile)
	regular := correctiveDefaultSpec(t, ta.ElliottCorrectiveRegularFlatProfile)
	expanded := correctiveDefaultSpec(t, ta.ElliottCorrectiveExpandedFlatProfile)
	triangleSpec := correctiveDefaultSpec(t, ta.ElliottCorrectiveContractingTriangleProfile)
	switch caseID {
	case "zigzag-verified":
		parent := correctiveABCParent(t, false, 200, 150, 170, 120, ta.ElliottWaveBearish)
		return zigzag, "parent", parent, correctiveSupportedEdges(t, parent, "parent", parent.Key, 1, 1, 1), true, 8
	case "zigzag-no-evidence", "zigzag-incomplete":
		parent := correctiveABCParent(t, false, 200, 150, 170, 120, ta.ElliottWaveBearish)
		return zigzag, "parent", parent, []ta.ElliottScaleEdge{}, caseID != "zigzag-incomplete", 8
	case "zigzag-incomplete-conflict":
		parent := correctiveABCParent(t, false, 200, 150, 170, 120, ta.ElliottWaveBearish)
		edge := correctiveRefEdge(t, parent, 0, "c", ta.ElliottScaleConflictingEvidence, ta.ElliottMotive5Grammar, "parent", parent.Key, 15)
		return zigzag, "parent", parent, []ta.ElliottScaleEdge{edge}, false, 8
	case "zigzag-pending":
		parent := correctiveABCParent(t, false, 200, 150, 170, 120, ta.ElliottWaveBearish)
		edge := correctiveRefEdge(t, parent, 0, "p", ta.ElliottScalePendingConfirmation, ta.ElliottMotive5Grammar, "parent", parent.Key, 15)
		return zigzag, "parent", parent, []ta.ElliottScaleEdge{edge}, true, 8
	case "zigzag-conflicting":
		parent := correctiveABCParent(t, false, 200, 150, 170, 120, ta.ElliottWaveBearish)
		edge := correctiveRefEdge(t, parent, 0, "c", ta.ElliottScaleConflictingEvidence, ta.ElliottMotive5Grammar, "parent", parent.Key, 15)
		return zigzag, "parent", parent, []ta.ElliottScaleEdge{edge}, true, 8
	case "zigzag-supported-over-conflict":
		parent := correctiveABCParent(t, false, 200, 150, 170, 120, ta.ElliottWaveBearish)
		conflict := correctiveRefEdge(t, parent, 0, "z", ta.ElliottScaleConflictingEvidence, ta.ElliottMotive5Grammar, "parent", parent.Key, 15)
		supported := correctiveRefEdge(t, parent, 0, "a", ta.ElliottScaleSubdivisionSupported, ta.ElliottMotive5Grammar, "parent", parent.Key, 16)
		return zigzag, "parent", parent, []ta.ElliottScaleEdge{conflict, supported}, true, 8
	case "regular-strict":
		minimum := decimal.RequireFromString("0.95")
		maximum := decimal.RequireFromString("0.02")
		spec, err := ta.NewElliottCorrectiveSpec(ta.ElliottCorrectiveRegularFlatProfile, &minimum, &maximum)
		if err != nil {
			t.Fatal(err)
		}
		parent := correctiveABCParent(t, false, 200, 150, 196, 148, ta.ElliottWaveBearish)
		return spec, "parent", parent, correctiveSupportedEdges(t, parent, "parent", parent.Key, 1, 1, 1), true, 8
	case "regular-trailing-zero-spec":
		minimum := decimal.RequireFromString("0.90")
		maximum := decimal.RequireFromString("0.100")
		spec, err := ta.NewElliottCorrectiveSpec(ta.ElliottCorrectiveRegularFlatProfile, &minimum, &maximum)
		if err != nil {
			t.Fatal(err)
		}
		return spec, "parent", correctiveABCParent(t, false, 200, 150, 196, 148, ta.ElliottWaveBearish), []ta.ElliottScaleEdge{}, true, 8
	case "triangle-verified", "triangle-no-children":
		parent := correctiveTriangleParent(t, false, 100, 140, 115, 132, 120, 123.5)
		edges := []ta.ElliottScaleEdge{}
		if caseID == "triangle-verified" {
			edges = correctiveAllSupported(t, parent, 5)
		}
		return triangleSpec, "parent", parent, edges, true, 8
	case "triangle-expanding":
		return triangleSpec, "parent", correctiveTriangleParent(t, false, 100, 140, 115, 150, 110, 160), []ta.ElliottScaleEdge{}, true, 8
	case "triangle-thrown-over":
		return triangleSpec, "parent", correctiveTriangleParent(t, false, 100, 140, 115, 132, 120, 126), []ta.ElliottScaleEdge{}, true, 8
	case "triangle-b-outside":
		return triangleSpec, "parent", correctiveTriangleParent(t, false, 100, 140, 95, 132, 120, 123.5), []ta.ElliottScaleEdge{}, true, 8
	case "triangle-zero-amplitude":
		return triangleSpec, "parent", correctiveTriangleParent(t, false, 100, 100, 95, 98, 96, 97), []ta.ElliottScaleEdge{}, true, 8
	case "compositions-max3", "compositions-max4", "compositions-reversed":
		parent := correctiveABCParent(t, false, 200, 150, 170, 120, ta.ElliottWaveBearish)
		edges := correctiveSupportedEdges(t, parent, "parent", parent.Key, 2, 2, 1)
		maxCompositions := 8
		if caseID == "compositions-max3" {
			maxCompositions = 3
		} else if caseID == "compositions-max4" {
			maxCompositions = 4
		} else {
			for i, j := 0, len(edges)-1; i < j; i, j = i+1, j-1 {
				edges[i], edges[j] = edges[j], edges[i]
			}
		}
		return zigzag, "parent", parent, edges, true, maxCompositions
	case "edges-filtered":
		parent := correctiveABCParent(t, false, 200, 150, 170, 120, ta.ElliottWaveBearish)
		edges := []ta.ElliottScaleEdge{
			correctiveRefEdge(t, parent, 0, "a", ta.ElliottScaleSubdivisionSupported, ta.ElliottMotive5Grammar, "parent", parent.Key, 22),
			correctiveRefEdge(t, parent, 0, "wrong-grammar", ta.ElliottScaleConflictingEvidence, ta.ElliottCorrective3Grammar, "parent", parent.Key, 99),
			correctiveRefEdge(t, parent, 0, "wrong-scale", ta.ElliottScaleConflictingEvidence, ta.ElliottMotive5Grammar, "other", parent.Key, 99),
			correctiveRefEdge(t, parent, 0, "wrong-parent", ta.ElliottScaleConflictingEvidence, ta.ElliottMotive5Grammar, "parent", "other-key", 99),
		}
		return zigzag, "parent", parent, edges, true, 8
	case "other-scale":
		parent := correctiveABCParent(t, false, 200, 150, 170, 120, ta.ElliottWaveBearish)
		return zigzag, "other", parent, correctiveSupportedEdges(t, parent, "parent", parent.Key, 1, 1, 1), true, 8
	case "zero-amplitude":
		return zigzag, "parent", correctiveABCParent(t, false, 200, 200, 170, 120, ta.ElliottWaveBearish), []ta.ElliottScaleEdge{}, true, 8
	}
	if strings.HasPrefix(caseID, "regular-") {
		parts := strings.Split(caseID, "-")
		b, _ := strconv.ParseFloat(parts[1], 64)
		c, _ := strconv.ParseFloat(parts[2], 64)
		direction := ta.ElliottWaveDirection(walkInt(t, parts[3]))
		parent := correctiveABCParent(t, false, 200, 150, b, c, direction)
		return regular, "parent", parent, correctiveSupportedEdges(t, parent, "parent", parent.Key, 1, 1, 1), true, 8
	}
	if strings.HasPrefix(caseID, "expanded-") {
		parts := strings.Split(caseID, "-")
		b, _ := strconv.ParseFloat(parts[1], 64)
		c, _ := strconv.ParseFloat(parts[2], 64)
		return expanded, "parent", correctiveABCParent(t, false, 200, 150, b, c, ta.ElliottWaveBearish), []ta.ElliottScaleEdge{}, true, 8
	}
	if strings.HasPrefix(caseID, "zigzag-boundary-") {
		parts := strings.Split(caseID, "-")
		b, _ := strconv.ParseFloat(parts[2], 64)
		c, _ := strconv.ParseFloat(parts[3], 64)
		return zigzag, "parent", correctiveABCParent(t, false, 200, 150, b, c, ta.ElliottWaveBearish), []ta.ElliottScaleEdge{}, true, 8
	}
	if after, ok := strings.CutPrefix(caseID, "double-"); ok {
		profile, err := ta.ElliottCorrectiveProfileFromID(after)
		if err != nil {
			t.Fatal(err)
		}
		spec := correctiveDefaultSpec(t, profile)
		var parent ta.ElliottScaleParent
		if profile.ParentGrammar() == ta.ElliottCorrective3Grammar {
			b, c := 170.0, 120.0
			if profile == ta.ElliottCorrectiveRegularFlatProfile {
				b, c = 195, 145
			}
			parent = correctiveABCParent(t, true, 200, 150, b, c, ta.ElliottWaveBearish)
			return spec, "parent", parent, correctiveSupportedEdges(t, parent, "parent", parent.Key, 1, 1, 1), true, 8
		}
		parent = correctiveTriangleParent(t, true, 100, 140, 115, 132, 120, 123.5)
		return spec, "parent", parent, correctiveAllSupported(t, parent, 5), true, 8
	}
	t.Fatalf("未知修正浪族基准用例：%s", caseID)
	return ta.ElliottCorrectiveSpec{}, "", ta.ElliottScaleParent{}, nil, false, 0
}

func correctiveParsePivots(t *testing.T, encoded string) []ta.ElliottConfirmedPivot {
	t.Helper()
	if encoded == "-" || encoded == "" {
		return []ta.ElliottConfirmedPivot{}
	}
	parts := strings.Split(encoded, "|")
	pivots := make([]ta.ElliottConfirmedPivot, len(parts))
	for i, part := range parts {
		pivots[i] = extractorRefExpectedPivot(t, part)
	}
	return pivots
}

func correctiveParsePredicates(t *testing.T, encoded string) []ta.ElliottScalePredicate {
	t.Helper()
	if encoded == "-" || encoded == "" {
		return []ta.ElliottScalePredicate{}
	}
	parts := strings.Split(encoded, "|")
	result := make([]ta.ElliottScalePredicate, len(parts))
	for i, part := range parts {
		fields := strings.SplitN(part, "~", 3)
		if len(fields) != 3 {
			t.Fatalf("修正浪族谓词编码无效：%s", part)
		}
		result[i] = ta.ElliottScalePredicate{ID: fields[0], State: ta.ElliottEvidenceState(walkInt(t, fields[1])), Detail: fields[2]}
	}
	return result
}

func correctiveCheckPivots(t *testing.T, label string, got, want []ta.ElliottConfirmedPivot) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s 枢轴数量为 %d，预期 %d", label, len(got), len(want))
	}
	for i := range got {
		checkExtractorRefPivot(t, fmt.Sprintf("%s 枢轴 %d", label, i), got[i], want[i])
	}
}

func correctiveCheckPredicates(t *testing.T, label string, got, want []ta.ElliottScalePredicate) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s 谓词数量为 %d，预期 %d", label, len(got), len(want))
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%s 谓词 %d 为 %+v，预期 %+v", label, i, got[i], want[i])
		}
	}
}

func checkCorrectiveFamilyVerdict(t *testing.T, row []string, got ta.ElliottCorrectiveVerdict) {
	t.Helper()
	label := row[0]
	profile, err := ta.ElliottCorrectiveProfileFromID(row[4])
	if err != nil {
		t.Fatal(err)
	}
	if got.Key != row[1] || got.Version != row[2] || got.Spec.Version() != row[3] || got.Spec.Profile != profile || got.Spec.Profile.ScenarioType() != ta.ScenarioType(walkInt(t, row[5])) || got.Spec.Profile.ParentGrammar() != ta.ElliottTopologyGrammar(walkInt(t, row[6])) || got.Spec.Profile.Subdivision() != row[7] || int(got.Status) != walkInt(t, row[8]) || got.Reason != row[9] || got.ParentScale != row[10] || got.ParentCandidateKey != row[11] || got.ParentVersion != row[12] || int(got.ParentDirection) != walkInt(t, row[13]) || got.CompositionCount != mustInt64(t, row[18]) || got.CompositionsTruncated != (row[19] == "true") || got.EvidenceComplete != (row[20] == "true") || got.AvailableAt != walkInt(t, row[21]) {
		t.Fatalf("%s 判决头为 %+v，预期 %v", label, got, row[1:14])
	}
	correctiveCheckPivots(t, label+" 父枢轴", got.ParentPivots, correctiveParsePivots(t, row[14]))
	correctiveCheckPredicates(t, label+" 包络", got.Envelope, correctiveParsePredicates(t, row[15]))
	legParts := strings.Split(row[16], "|")
	if len(got.Legs) != len(legParts) {
		t.Fatalf("%s 腿数量为 %d，预期 %d", label, len(got.Legs), len(legParts))
	}
	for i, part := range legParts {
		fields := strings.SplitN(part, "~", 4)
		leg := got.Legs[i]
		if len(fields) != 4 || leg.Leg != walkInt(t, fields[0]) || leg.Expected != ta.ElliottTopologyGrammar(walkInt(t, fields[1])) || int(leg.State) != walkInt(t, fields[2]) {
			t.Fatalf("%s 腿 %d 为 %+v，预期 %s", label, i, leg, part)
		}
		if fields[3] == "-" {
			if len(leg.Edges) != 0 {
				t.Fatalf("%s 腿 %d 不应有边", label, i)
			}
			continue
		}
		edgeParts := strings.Split(fields[3], ";")
		if len(leg.Edges) != len(edgeParts) {
			t.Fatalf("%s 腿 %d 边数量为 %d，预期 %d", label, i, len(leg.Edges), len(edgeParts))
		}
		for j, edgePart := range edgeParts {
			edgeFields := strings.SplitN(edgePart, "~", 8)
			if len(edgeFields) != 8 {
				t.Fatalf("%s 边编码无效：%s", label, edgePart)
			}
			edge := leg.Edges[j]
			wantChildKey := edgeFields[3]
			if wantChildKey == "-" {
				wantChildKey = ""
			}
			if edge.Key != edgeFields[0] || edge.Version != edgeFields[1] || int(edge.State) != walkInt(t, edgeFields[2]) || edge.ChildCandidateKey != wantChildKey || edge.ChildPivotCount != walkInt(t, edgeFields[4]) || edge.AvailableAt != walkInt(t, edgeFields[5]) {
				t.Fatalf("%s 腿 %d 边 %d 为 %+v，预期 %s", label, i, j, edge, edgePart)
			}
			wantPivots := []ta.ElliottConfirmedPivot{}
			if edgeFields[6] != "-" {
				for encoded := range strings.SplitSeq(edgeFields[6], ",") {
					wantPivots = append(wantPivots, extractorRefExpectedPivot(t, encoded))
				}
			}
			correctiveCheckPivots(t, fmt.Sprintf("%s 腿 %d 边 %d 子枢轴", label, i, j), edge.ChildPivots, wantPivots)
			wantPredicates := []ta.ElliottScalePredicate{}
			if edgeFields[7] != "-" {
				for encoded := range strings.SplitSeq(edgeFields[7], ",") {
					parts := strings.SplitN(encoded, ":", 3)
					wantPredicates = append(wantPredicates, ta.ElliottScalePredicate{ID: parts[0], State: ta.ElliottEvidenceState(walkInt(t, parts[1])), Detail: parts[2]})
				}
			}
			correctiveCheckPredicates(t, fmt.Sprintf("%s 腿 %d 边 %d 谓词", label, i, j), edge.Predicates, wantPredicates)
		}
	}
	wantCompositions := []ta.ElliottCorrectiveComposition{}
	if row[17] != "-" {
		for part := range strings.SplitSeq(row[17], "|") {
			fields := strings.SplitN(part, "~", 2)
			wantCompositions = append(wantCompositions, ta.ElliottCorrectiveComposition{Key: fields[0], EdgeKeys: strings.Split(fields[1], ",")})
		}
	}
	if len(got.Compositions) != len(wantCompositions) {
		t.Fatalf("%s 组合数量为 %d，预期 %d", label, len(got.Compositions), len(wantCompositions))
	}
	for i := range wantCompositions {
		if got.Compositions[i].Key != wantCompositions[i].Key || !slicesEqual(got.Compositions[i].EdgeKeys, wantCompositions[i].EdgeKeys) {
			t.Fatalf("%s 组合 %d 为 %+v，预期 %+v", label, i, got.Compositions[i], wantCompositions[i])
		}
	}
}

func mustInt64(t *testing.T, text string) int64 {
	t.Helper()
	value, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func slicesEqual(first, second []string) bool {
	if len(first) != len(second) {
		return false
	}
	for i := range first {
		if first[i] != second[i] {
			return false
		}
	}
	return true
}

// 修正浪族评估按合成用例验证确定性、父候选透传、组合上限与证据完备性约束。
func TestElliottCorrectiveFamilyProperties(t *testing.T) {
	caseIDs := []string{
		"zigzag-verified", "zigzag-no-evidence", "zigzag-incomplete", "zigzag-incomplete-conflict",
		"zigzag-pending", "zigzag-conflicting", "zigzag-supported-over-conflict",
		"regular-195.0-145.0-0", "regular-195.0-145.0-1", "regular-194.5-145.0-0", "regular-194.5-145.0-1",
		"regular-200.0-145.0-0", "regular-200.0-145.0-1", "regular-200.5-145.0-0", "regular-200.5-145.0-1",
		"regular-196.0-145.0-0", "regular-196.0-145.0-1", "regular-196.0-144.5-0", "regular-196.0-144.5-1",
		"regular-196.0-149.5-0", "regular-196.0-149.5-1", "regular-196.0-150.0-0", "regular-196.0-150.0-1",
		"regular-strict", "regular-trailing-zero-spec",
		"expanded-200.5-149.5", "zigzag-boundary-200.5-149.5",
		"expanded-200.0-145.0", "zigzag-boundary-200.0-145.0",
		"expanded-200.5-150.0", "zigzag-boundary-200.5-150.0",
		"expanded-199.5-149.5", "zigzag-boundary-199.5-149.5",
		"expanded-170.0-150.0", "zigzag-boundary-170.0-150.0",
		"expanded-170.0-149.5", "zigzag-boundary-170.0-149.5",
		"triangle-verified", "triangle-no-children", "triangle-expanding", "triangle-thrown-over",
		"triangle-b-outside", "triangle-zero-amplitude",
		"compositions-max3", "compositions-max4", "compositions-reversed",
		"edges-filtered", "other-scale", "zero-amplitude",
		"double-zigzag", "double-regular-flat", "double-expanded-flat", "double-contracting-triangle",
	}
	for _, caseID := range caseIDs {
		spec, scale, parent, edges, complete, maxCompositions := correctiveRefCase(t, caseID)
		got, err := ta.EvaluateElliottCorrectiveFamily(spec, scale, parent, edges, complete, maxCompositions)
		if err != nil {
			t.Fatalf("%s 评估失败：%v", caseID, err)
		}
		if got.Spec.Profile != spec.Profile || got.Spec.Version() != spec.Version() ||
			got.ParentScale != scale || got.ParentCandidateKey != parent.Key ||
			got.ParentVersion != parent.Version || got.ParentDirection != parent.Candidate.Direction ||
			len(got.ParentPivots) != len(parent.Candidate.Pivots) {
			t.Fatalf("%s 未透传父候选与配置信息：%+v", caseID, got)
		}
		if got.Status > ta.ElliottCorrectiveUnavailable {
			t.Fatalf("%s 状态枚举非法：%d", caseID, got.Status)
		}
		if !complete && got.Status == ta.ElliottCorrectiveVerified {
			t.Fatalf("%s 证据不完备却判为已确认", caseID)
		}
		if len(got.Compositions) > maxCompositions {
			t.Fatalf("%s 组合数 %d 超过上限 %d", caseID, len(got.Compositions), maxCompositions)
		}
		if got.CompositionsTruncated && len(got.Compositions) != maxCompositions {
			t.Fatalf("%s 截断时组合数应为上限 %d，实际 %d", caseID, maxCompositions, len(got.Compositions))
		}
		if got.CompositionCount < int64(len(got.Compositions)) {
			t.Fatalf("%s 组合总数 %d 小于返回组合数 %d", caseID, got.CompositionCount, len(got.Compositions))
		}
		if len(got.Legs) != parent.Candidate.Grammar.RequiredPivots()-1 {
			t.Fatalf("%s 腿数量 %d 与父语法不符", caseID, len(got.Legs))
		}
		for _, leg := range got.Legs {
			if leg.State > ta.ElliottCorrectiveLegNoEvidence {
				t.Fatalf("%s 腿状态枚举非法：%d", caseID, leg.State)
			}
		}
		again, err := ta.EvaluateElliottCorrectiveFamily(spec, scale, parent, edges, complete, maxCompositions)
		if err != nil || again.Status != got.Status || again.Reason != got.Reason ||
			again.CompositionCount != got.CompositionCount || len(again.Compositions) != len(got.Compositions) ||
			len(again.Legs) != len(got.Legs) {
			t.Fatalf("%s 重复评估结果不一致", caseID)
		}
	}
}

func TestElliottCorrectiveFamilyDeclarationsAndMirror(t *testing.T) {
	if profile, err := ta.ElliottCorrectiveProfileFromID("zigzag"); err != nil || profile != ta.ElliottCorrectiveZigzagProfile {
		t.Fatal("zigzag 配置解析失败")
	}
	if profile, err := ta.ElliottCorrectiveProfileFromID("contracting-triangle"); err != nil || profile != ta.ElliottCorrectiveContractingTriangleProfile {
		t.Fatal("contracting-triangle 配置解析失败")
	}
	for _, unsupported := range []string{"running-flat", "double-zigzag", "expanding-triangle", "diagonal", "Zigzag", ""} {
		if _, err := ta.ElliottCorrectiveProfileFromID(unsupported); err == nil {
			t.Fatalf("不受支持的配置 %q 应被拒绝", unsupported)
		}
	}
	for _, profile := range []ta.ElliottCorrectiveProfile{ta.ElliottCorrectiveZigzagProfile, ta.ElliottCorrectiveExpandedFlatProfile, ta.ElliottCorrectiveContractingTriangleProfile} {
		if spec := correctiveDefaultSpec(t, profile); spec.MinRetracement != nil || spec.MaxOvershoot != nil {
			t.Fatalf("%s 不应有容差带", profile.ID())
		}
	}
	one := decimal.RequireFromString("0.5")
	pointOne := decimal.RequireFromString("0.1")
	if _, err := ta.NewElliottCorrectiveSpec(ta.ElliottCorrectiveZigzagProfile, &one, nil); err == nil {
		t.Fatal("无容差配置携带下界应被拒绝")
	}
	if _, err := ta.NewElliottCorrectiveSpec(ta.ElliottCorrectiveExpandedFlatProfile, nil, &pointOne); err == nil {
		t.Fatal("无容差配置携带上界应被拒绝")
	}
	for _, bad := range []string{"0", "1.01", "-0.1"} {
		value := decimal.RequireFromString(bad)
		if _, err := ta.NewElliottCorrectiveSpec(ta.ElliottCorrectiveRegularFlatProfile, &value, &pointOne); err == nil {
			t.Fatalf("非法回调下界 %s 应被拒绝", bad)
		}
	}
	zero := decimal.Zero
	if _, err := ta.NewElliottCorrectiveSpec(ta.ElliottCorrectiveRegularFlatProfile, &one, &zero); err == nil {
		t.Fatal("零超调上界应被拒绝")
	}
	zigzag := correctiveDefaultSpec(t, ta.ElliottCorrectiveZigzagProfile)
	zigzagParent := correctiveABCParent(t, false, 200, 150, 170, 120, ta.ElliottWaveBearish)
	if _, err := ta.EvaluateElliottCorrectiveFamily(zigzag, "parent", zigzagParent, nil, true, 0); err == nil {
		t.Fatal("非正组合上限应被拒绝")
	}
	motive := correctiveTriangleParent(t, false, 100, 140, 115, 132, 120, 123.5)
	if _, err := ta.EvaluateElliottCorrectiveFamily(zigzag, "parent", motive, nil, true, 8); err == nil {
		t.Fatal("配置与父语法不匹配应被拒绝")
	}
	if _, err := ta.EvaluateElliottCorrectiveFamily(ta.ElliottCorrectiveSpec{Profile: ta.ElliottCorrectiveRegularFlatProfile}, "parent", zigzagParent, nil, true, 8); err == nil {
		t.Fatal("字面量缺失容差带应被拒绝")
	}
	badParent := ta.ElliottScaleParent{Candidate: ta.ElliottTopologyCandidate{Grammar: ta.ElliottCorrective3Grammar, Direction: ta.ElliottWaveBearish}, Key: "bad", Version: "v"}
	if _, err := ta.EvaluateElliottCorrectiveFamily(zigzag, "parent", badParent, nil, true, 8); err == nil {
		t.Fatal("无效父枢轴应被拒绝")
	}

	cases := []struct {
		profile       ta.ElliottCorrectiveProfile
		parent, child ta.ElliottScaleParent
	}{
		{ta.ElliottCorrectiveZigzagProfile, correctiveABCParent(t, false, 200, 150, 170, 120, ta.ElliottWaveBearish), correctiveABCParent(t, false, 200, 150, 170, 120, ta.ElliottWaveBullish)},
		{ta.ElliottCorrectiveRegularFlatProfile, correctiveABCParent(t, false, 200, 150, 195, 145, ta.ElliottWaveBearish), correctiveABCParent(t, false, 200, 150, 195, 145, ta.ElliottWaveBullish)},
		{ta.ElliottCorrectiveExpandedFlatProfile, correctiveABCParent(t, false, 200, 150, 200.5, 149.5, ta.ElliottWaveBearish), correctiveABCParent(t, false, 200, 150, 200.5, 149.5, ta.ElliottWaveBullish)},
	}
	for _, item := range cases {
		spec := correctiveDefaultSpec(t, item.profile)
		original, err := ta.EvaluateElliottCorrectiveFamily(spec, "parent", item.parent, correctiveSupportedEdges(t, item.parent, "parent", item.parent.Key, 1, 1, 1), true, 8)
		if err != nil {
			t.Fatal(err)
		}
		mirroredParent := correctiveABCParent(t, false, 200, 150, 170, 120, ta.ElliottWaveBullish)
		if item.profile != ta.ElliottCorrectiveZigzagProfile {
			mirroredParent = item.child
		}
		mirrored, err := ta.EvaluateElliottCorrectiveFamily(spec, "parent", mirroredParent, correctiveSupportedEdges(t, mirroredParent, "parent", mirroredParent.Key, 1, 1, 1), true, 8)
		if err != nil {
			t.Fatal(err)
		}
		if original.Status != mirrored.Status || original.Reason != mirrored.Reason || original.CompositionCount != mirrored.CompositionCount || original.ParentDirection == mirrored.ParentDirection {
			t.Fatalf("%s 镜像判决不一致：%+v / %+v", item.profile.ID(), original, mirrored)
		}
		if len(original.Envelope) != len(mirrored.Envelope) || len(original.Legs) != len(mirrored.Legs) {
			t.Fatalf("%s 镜像证据数量不一致", item.profile.ID())
		}
		for i := range original.Envelope {
			if original.Envelope[i].ID != mirrored.Envelope[i].ID || original.Envelope[i].State != mirrored.Envelope[i].State {
				t.Fatalf("%s 镜像包络谓词 %d 不一致", item.profile.ID(), i)
			}
		}
		for i := range original.Legs {
			if original.Legs[i].State != mirrored.Legs[i].State {
				t.Fatalf("%s 镜像腿 %d 状态不一致", item.profile.ID(), i)
			}
		}
	}
}
