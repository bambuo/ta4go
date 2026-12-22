package ta_test

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/biuware/ta4go"
)

type extractorReferenceIdentity struct{}

func (extractorReferenceIdentity) Key(candidate ta.ElliottTopologyCandidate) string {
	var out strings.Builder
	fmt.Fprintf(&out, "%d.%d.", candidate.Grammar, candidate.Direction)
	for i, pivot := range candidate.Pivots {
		if i > 0 {
			out.WriteByte(';')
		}
		fmt.Fprintf(&out, "%d:%d:%s", pivot.PivotIndex, pivot.Type, pivot.Price.String())
	}
	return out.String()
}

func (identity extractorReferenceIdentity) Version(candidate ta.ElliottTopologyCandidate, evidence []ta.ElliottRuleEvidence) string {
	parts := make([]string, len(evidence))
	for i, item := range evidence {
		score := "-"
		if item.Score != nil {
			score = strconv.FormatFloat(*item.Score, 'g', -1, 64)
		}
		parts[i] = fmt.Sprintf("%s:%d:%s:%d:%s", item.RuleID, item.State, score, len(item.Observations), item.Explanation)
	}
	return identity.Key(candidate) + "_" + strings.Join(parts, ";")
}

type extractorSyntheticRule struct {
	id    string
	state ta.ElliottEvidenceState
	score *float64
}

func (r extractorSyntheticRule) ID() string { return r.id }

func (r extractorSyntheticRule) Evaluate(ta.ElliottTopologyCandidate) ta.ElliottRuleEvidence {
	observations := []string{"obs-" + r.id}
	switch r.state {
	case ta.ElliottEvidencePass:
		if r.score != nil {
			return ta.ElliottRuleEvidenceScored(r.id, *r.score, observations, "synthetic scored "+r.id)
		}
		return ta.ElliottRuleEvidencePass(r.id, observations, "synthetic pass "+r.id)
	case ta.ElliottEvidenceFail:
		return ta.ElliottRuleEvidenceFail(r.id, observations, "synthetic fail "+r.id)
	case ta.ElliottEvidencePending:
		return ta.ElliottRuleEvidencePending(r.id, observations, "synthetic pending "+r.id)
	case ta.ElliottEvidenceUnavailable:
		return ta.ElliottRuleEvidenceUnavailable(r.id, "synthetic unavailable "+r.id)
	case ta.ElliottEvidenceNotApplicable:
		return ta.ElliottRuleEvidenceNotApplicable(r.id, "synthetic not-applicable "+r.id)
	default:
		panic("测试规则状态无效")
	}
}

func (r extractorSyntheticRule) EvaluateOnSeries(candidate ta.ElliottTopologyCandidate, _ *ta.Series) ta.ElliottRuleEvidence {
	return r.Evaluate(candidate)
}

func extractorRule(id string, state ta.ElliottEvidenceState) ta.ElliottRelationshipRule {
	return extractorSyntheticRule{id: id, state: state}
}

func extractorScoredRule(id string, score float64) ta.ElliottRelationshipRule {
	return extractorSyntheticRule{id: id, state: ta.ElliottEvidencePass, score: &score}
}

type extractorRefPoint struct {
	index int
	price string
	high  bool
}

var extractorRefParentPoints = []extractorRefPoint{
	{0, "100.0", false}, {10, "120.0", true}, {15, "110.0", false},
	{30, "150.0", true}, {36, "135.0", false}, {50, "170.0", true},
}

var extractorRefChildPoints = []extractorRefPoint{
	{0, "100.0", false}, {2, "108.0", true}, {3, "104.0", false}, {7, "116.0", true},
	{8, "112.0", false}, {10, "120.0", true}, {11, "114.0", false}, {13, "118.0", true},
	{15, "110.0", false}, {18, "120.0", true}, {20, "114.0", false}, {26, "140.0", true},
	{28, "130.0", false}, {30, "150.0", true}, {32, "140.0", false}, {33, "145.0", true},
	{36, "135.0", false}, {40, "150.0", true}, {42, "142.0", false}, {47, "165.0", true},
	{48, "158.0", false}, {50, "170.0", true},
}

func extractorRefCP(t *testing.T, index, confirmation int, price string, high bool) ta.ElliottConfirmedPivot {
	t.Helper()
	pivotType := ta.PivotLow
	if high {
		pivotType = ta.PivotHigh
	}
	pivot, err := ta.NewElliottConfirmedPivot(index, confirmation, parse(t, price), pivotType)
	if err != nil {
		t.Fatal(err)
	}
	return pivot
}

func extractorRefTape(t *testing.T, points []extractorRefPoint, lag int) []ta.ElliottConfirmedPivot {
	t.Helper()
	out := make([]ta.ElliottConfirmedPivot, len(points))
	for i, point := range points {
		out[i] = extractorRefCP(t, point.index, point.index+lag, point.price, point.high)
	}
	return out
}

func extractorRefCandidate(t *testing.T, grammar ta.ElliottTopologyGrammar, direction ta.ElliottWaveDirection, all []ta.ElliottConfirmedPivot, offset int) ta.ElliottTopologyCandidate {
	t.Helper()
	candidate, err := ta.NewElliottTopologyCandidate(grammar, direction, all[offset:offset+grammar.RequiredPivots()])
	if err != nil {
		t.Fatal(err)
	}
	return candidate
}

func extractorRefStandardParents(t *testing.T) []ta.ElliottScaleParent {
	t.Helper()
	tape := extractorRefTape(t, extractorRefParentPoints, 2)
	return []ta.ElliottScaleParent{{Candidate: extractorRefCandidate(t, ta.ElliottMotive5Grammar, ta.ElliottWaveBullish, tape, 0), Key: "c1", Version: "pv1"}}
}

func extractorRefStandardChild(t *testing.T) []ta.ElliottConfirmedPivot {
	t.Helper()
	return extractorRefTape(t, extractorRefChildPoints, 1)
}

func extractorRefReplacePoint(points []extractorRefPoint, index int, replacement extractorRefPoint) []extractorRefPoint {
	copyPoints := slices.Clone(points)
	for i, point := range copyPoints {
		if point.index == index {
			copyPoints[i] = replacement
		}
	}
	return copyPoints
}

func extractorRefWithoutPoint(points []extractorRefPoint, index int) []extractorRefPoint {
	return slices.DeleteFunc(slices.Clone(points), func(point extractorRefPoint) bool { return point.index == index })
}

func extractorRefCrowded(t *testing.T) []ta.ElliottConfirmedPivot {
	t.Helper()
	points := slices.Clone(extractorRefChildPoints)
	points = append(points, extractorRefPoint{4, "110.0", true}, extractorRefPoint{5, "105.0", false})
	sort.Slice(points, func(i, j int) bool { return points[i].index < points[j].index })
	return extractorRefTape(t, points, 1)
}

func extractorRefCase(t *testing.T, caseID string) (ta.ElliottScalePolicy, []ta.ElliottRelationshipRule, []ta.ElliottScaleParent, []ta.ElliottConfirmedPivot) {
	t.Helper()
	policy := ta.DefaultElliottScalePolicy()
	var rules []ta.ElliottRelationshipRule
	parents := extractorRefStandardParents(t)
	child := extractorRefStandardChild(t)
	switch caseID {
	case "nested-pass":
		rules = []ta.ElliottRelationshipRule{extractorRule("pass", ta.ElliottEvidencePass)}
	case "nested-no-rules":
	case "rule-fail-priority":
		rules = []ta.ElliottRelationshipRule{extractorRule("pass", ta.ElliottEvidencePass), extractorRule("fail", ta.ElliottEvidenceFail), extractorRule("pending", ta.ElliottEvidencePending)}
	case "rule-pending-priority":
		rules = []ta.ElliottRelationshipRule{extractorRule("pass", ta.ElliottEvidencePass), extractorRule("pending", ta.ElliottEvidencePending), extractorRule("unavailable", ta.ElliottEvidenceUnavailable)}
	case "rule-unavailable-priority":
		rules = []ta.ElliottRelationshipRule{extractorRule("pass", ta.ElliottEvidencePass), extractorRule("unavailable", ta.ElliottEvidenceUnavailable), extractorRule("na", ta.ElliottEvidenceNotApplicable)}
	case "rule-not-applicable":
		rules = []ta.ElliottRelationshipRule{extractorRule("na", ta.ElliottEvidenceNotApplicable)}
	case "rule-scored":
		rules = []ta.ElliottRelationshipRule{extractorScoredRule("score", 0.75)}
	case "classical-rules":
		rules = ta.ClassicalElliottRelationshipRules()
	case "no-child-grammar":
		policy = policy.WithChildGrammars(func(ta.ElliottTopologyGrammar, int) []ta.ElliottTopologyGrammar { return []ta.ElliottTopologyGrammar{} })
	case "shifted-anchor":
		points := extractorRefReplacePoint(extractorRefChildPoints, 10, extractorRefPoint{9, "119.0", true})
		child = extractorRefTape(t, points, 1)
	case "missing-end-before-tape-end":
		child = extractorRefTape(t, extractorRefWithoutPoint(extractorRefChildPoints, 50), 1)
	case "only-middle-anchor":
		child = []ta.ElliottConfirmedPivot{extractorRefCP(t, 15, 16, "110.0", false)}
	case "anchor-wrong-price":
		child = extractorRefTape(t, extractorRefReplacePoint(extractorRefChildPoints, 30, extractorRefPoint{30, "149.0", true}), 1)
	case "anchor-wrong-type":
		child = extractorRefTape(t, extractorRefReplacePoint(extractorRefChildPoints, 30, extractorRefPoint{30, "150.0", false}), 1)
	case "delayed-witness-confirmation":
		repriced := extractorRefTape(t, extractorRefReplacePoint(extractorRefChildPoints, 30, extractorRefPoint{30, "149.0", true}), 1)
		for i, pivot := range repriced {
			if pivot.PivotIndex == 30 {
				repriced[i] = extractorRefCP(t, 30, 55, "149.0", true)
			}
		}
		child = repriced
	case "crowded-contiguous", "crowded-skipped", "crowded-max-one", "crowded-starved":
		child = extractorRefCrowded(t)
		if caseID != "crowded-contiguous" {
			policy = policy.WithInterior(ta.ElliottScaleAllowSkipped)
		}
		if caseID == "crowded-max-one" {
			policy = policy.WithDecompositionBounds(1, 20000)
		} else if caseID == "crowded-starved" {
			policy = policy.WithDecompositionBounds(8, 1)
		}
	case "skipped-insufficient-interior":
		policy = policy.WithInterior(ta.ElliottScaleAllowSkipped)
		child = []ta.ElliottConfirmedPivot{extractorRefCP(t, 0, 2, "100.0", false), extractorRefCP(t, 3, 4, "110.0", true), extractorRefCP(t, 10, 11, "120.0", true)}
	case "empty-inside-exact-anchors":
		child = []ta.ElliottConfirmedPivot{extractorRefCP(t, 0, 2, "100.0", false), extractorRefCP(t, 10, 11, "120.0", true)}
	case "no-grammar-empty-inside":
		policy = policy.WithChildGrammars(func(ta.ElliottTopologyGrammar, int) []ta.ElliottTopologyGrammar { return nil })
		child = []ta.ElliottConfirmedPivot{extractorRefCP(t, 0, 2, "100.0", false), extractorRefCP(t, 10, 11, "120.0", true)}
	case "multiple-child-grammars":
		policy = ta.NewElliottScalePolicy(ta.ElliottMotive5Grammar, ta.ElliottScaleContiguous, 256, 8, 20000, func(parent ta.ElliottTopologyGrammar, leg int) []ta.ElliottTopologyGrammar {
			if leg == 0 {
				return []ta.ElliottTopologyGrammar{ta.ElliottMotive5Grammar, ta.ElliottCorrective3Grammar}
			}
			return ta.ElliottDefaultChildGrammars(parent, leg)
		})
	case "corrective-parent-skipped-grammar":
		policy = ta.NewElliottScalePolicy(ta.ElliottCorrective3Grammar, ta.ElliottScaleContiguous, 256, 8, 20000, ta.ElliottDefaultChildGrammars)
		parentTape := extractorRefTape(t, extractorRefParentPoints, 1)
		parents = []ta.ElliottScaleParent{{Candidate: extractorRefCandidate(t, ta.ElliottCorrective3Grammar, ta.ElliottWaveBullish, parentTape, 0), Key: "corr", Version: "cv1"}}
	case "corrective-parent-supported":
		policy = ta.NewElliottScalePolicy(ta.ElliottCorrective3Grammar, ta.ElliottScaleContiguous, 256, 8, 20000, func(ta.ElliottTopologyGrammar, int) []ta.ElliottTopologyGrammar {
			return []ta.ElliottTopologyGrammar{ta.ElliottCorrective3Grammar}
		})
		parentTape := extractorRefTape(t, extractorRefParentPoints, 1)
		parents = []ta.ElliottScaleParent{{Candidate: extractorRefCandidate(t, ta.ElliottCorrective3Grammar, ta.ElliottWaveBullish, parentTape, 0), Key: "corr", Version: "cv1"}}
		child = []ta.ElliottConfirmedPivot{
			extractorRefCP(t, 0, 1, "100.0", false), extractorRefCP(t, 10, 11, "120.0", true),
			extractorRefCP(t, 15, 16, "110.0", false), extractorRefCP(t, 30, 31, "150.0", true),
			extractorRefCP(t, 36, 37, "135.0", false), extractorRefCP(t, 50, 51, "170.0", true),
		}
	case "cycle-parent-eight-legs":
		policy = ta.NewElliottScalePolicy(ta.ElliottCycle53Grammar, ta.ElliottScaleContiguous, 256, 8, 20000, func(_ ta.ElliottTopologyGrammar, leg int) []ta.ElliottTopologyGrammar {
			if leg%2 == 0 {
				return []ta.ElliottTopologyGrammar{ta.ElliottMotive5Grammar}
			}
			return []ta.ElliottTopologyGrammar{ta.ElliottCorrective3Grammar}
		})
		prices := []string{"100.0", "110.0", "105.0", "120.0", "112.0", "130.0", "120.0", "140.0", "125.0"}
		anchors := make([]ta.ElliottConfirmedPivot, len(prices))
		for i, price := range prices {
			anchors[i] = extractorRefCP(t, i*10, i*10+2, price, i%2 == 1)
		}
		parents = []ta.ElliottScaleParent{{Candidate: extractorRefCandidate(t, ta.ElliottCycle53Grammar, ta.ElliottWaveBullish, anchors, 0), Key: "cyc", Version: "yv1"}}
		child = anchors
	case "ordered-parents":
		parentTape := extractorRefTape(t, extractorRefParentPoints, 2)
		parentB := ta.ElliottScaleParent{Candidate: extractorRefCandidate(t, ta.ElliottMotive5Grammar, ta.ElliottWaveBullish, parentTape, 0), Key: "z", Version: "pv2"}
		parentA := ta.ElliottScaleParent{Candidate: extractorRefCandidate(t, ta.ElliottMotive5Grammar, ta.ElliottWaveBullish, parentTape, 0), Key: "a", Version: "pv3"}
		shiftedTape := make([]ta.ElliottConfirmedPivot, len(parentTape))
		for i, pivot := range parentTape {
			shiftedTape[i] = extractorRefCP(t, pivot.PivotIndex+1, pivot.ConfirmationIndex+1, pivot.Price.String(), pivot.Type == ta.PivotHigh)
		}
		later := ta.ElliottScaleParent{Candidate: extractorRefCandidate(t, ta.ElliottMotive5Grammar, ta.ElliottWaveBullish, shiftedTape, 0), Key: "m", Version: "pv4"}
		parents = []ta.ElliottScaleParent{parentB, later, parentA}
	case "max-stored-pivots":
		longParent := []ta.ElliottConfirmedPivot{
			extractorRefCP(t, 0, 1, "100.0", false), extractorRefCP(t, 100, 101, "200.0", true),
			extractorRefCP(t, 101, 102, "190.0", false), extractorRefCP(t, 102, 103, "210.0", true),
			extractorRefCP(t, 103, 104, "195.0", false), extractorRefCP(t, 104, 105, "220.0", true),
		}
		parents = []ta.ElliottScaleParent{{Candidate: extractorRefCandidate(t, ta.ElliottMotive5Grammar, ta.ElliottWaveBullish, longParent, 0), Key: "long", Version: "lv1"}}
		longChild := []ta.ElliottConfirmedPivot{extractorRefCP(t, 0, 5, "100.0", false)}
		for index := 1; index <= 70; index++ {
			longChild = append(longChild, extractorRefCP(t, index, index+5, fmt.Sprintf("%d.0", 100+index), index%2 == 1))
		}
		longChild = append(longChild, extractorRefCP(t, 101, 106, "201.0", true))
		child = longChild
	default:
		t.Fatalf("未知提取器基准用例：%s", caseID)
	}
	return policy, rules, parents, child
}

func extractorRefExpectedPivot(t *testing.T, encoded string) ta.ElliottConfirmedPivot {
	t.Helper()
	fields := strings.Split(encoded, ":")
	if len(fields) != 4 {
		t.Fatalf("枢轴基准格式无效：%s", encoded)
	}
	pivot, err := ta.NewElliottConfirmedPivot(walkInt(t, fields[0]), walkInt(t, fields[1]), parse(t, fields[3]), ta.PivotType(walkInt(t, fields[2])))
	if err != nil {
		t.Fatal(err)
	}
	return pivot
}

func checkExtractorRefPivot(t *testing.T, label string, got, want ta.ElliottConfirmedPivot) {
	t.Helper()
	if got.PivotIndex != want.PivotIndex || got.ConfirmationIndex != want.ConfirmationIndex || got.Type != want.Type || !sameSwingNum(got.Price, want.Price) || got.Price.String() != want.Price.String() {
		t.Fatalf("%s 为 %+v（价格文本 %s），预期 %+v（价格文本 %s）", label, got, got.Price.String(), want, want.Price.String())
	}
}

func extractorPivotText(pivot ta.ElliottConfirmedPivot) string {
	return fmt.Sprintf("%d:%d:%d:%s", pivot.PivotIndex, pivot.ConfirmationIndex, pivot.Type, pivot.Price.String())
}

func extractorPivotsText(pivots []ta.ElliottConfirmedPivot) string {
	parts := make([]string, len(pivots))
	for i, pivot := range pivots {
		parts[i] = extractorPivotText(pivot)
	}
	return strings.Join(parts, "|")
}

func extractorParentsText(parents []ta.ElliottScaleParent) string {
	var out strings.Builder
	for _, parent := range parents {
		fmt.Fprintf(&out, "%s;%s;%d;%d;%s\n", parent.Key, parent.Version, parent.Candidate.Grammar, parent.Candidate.Direction, extractorPivotsText(parent.Candidate.Pivots))
	}
	return out.String()
}

func extractorDump(result ta.ElliottScaleExtractorResult) string {
	var out strings.Builder
	fmt.Fprintf(&out, "legs=%d;truncated=%d\n", result.LegsChecked, result.DecompositionLegsTruncated)
	for _, edge := range result.Edges {
		fmt.Fprintf(&out, "%s|%s|%s|%s|%s|%s|%d|%d|%d|%d|%s|%s|",
			edge.Key, edge.Version, edge.ParentScale, edge.ChildScale, edge.ParentCandidateKey, edge.ParentVersion,
			edge.ParentGrammar, edge.ParentDirection, edge.ParentLeg, edge.State,
			extractorPivotText(edge.ParentStart), extractorPivotText(edge.ParentEnd))
		if edge.ChildGrammar == nil {
			out.WriteByte('-')
		} else {
			fmt.Fprintf(&out, "%d", *edge.ChildGrammar)
		}
		fmt.Fprintf(&out, "|%s|%s|%d|%d|%d|", edge.ChildCandidateKey, edge.ChildVersion, edge.ChildPivotCount, len(edge.ChildPivots), edge.AvailableAt)
		for _, pivot := range edge.ChildPivots {
			out.WriteString(extractorPivotText(pivot))
			out.WriteByte(';')
		}
		out.WriteByte('|')
		for _, predicate := range edge.Predicates {
			fmt.Fprintf(&out, "%s~%d~%s;", predicate.ID, predicate.State, predicate.Detail)
		}
		out.WriteByte('\n')
	}
	return out.String()
}

func extractorIsDigest(text string) bool {
	if len(text) != 32 {
		return false
	}
	for _, r := range text {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

func extractorNew(t *testing.T, policy ta.ElliottScalePolicy, rules []ta.ElliottRelationshipRule) *ta.ElliottScaleRelationExtractor {
	t.Helper()
	extractor, err := ta.NewElliottScaleRelationExtractor(policy, rules, extractorReferenceIdentity{})
	if err != nil {
		t.Fatal(err)
	}
	return extractor
}

func extractorExtract(t *testing.T, extractor *ta.ElliottScaleRelationExtractor, parents []ta.ElliottScaleParent, child []ta.ElliottConfirmedPivot, series *ta.Series) ta.ElliottScaleExtractorResult {
	t.Helper()
	result, err := extractor.Extract(ta.ElliottScale{Name: "coarse", Rank: 0}, ta.ElliottScale{Name: "fine", Rank: 1}, parents, child, series)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

var extractorInvariantCases = []string{
	"nested-pass", "nested-no-rules", "rule-fail-priority", "rule-pending-priority",
	"rule-unavailable-priority", "rule-not-applicable", "rule-scored", "classical-rules",
	"no-child-grammar", "shifted-anchor", "missing-end-before-tape-end", "only-middle-anchor",
	"anchor-wrong-price", "anchor-wrong-type", "delayed-witness-confirmation",
	"crowded-contiguous", "crowded-skipped", "crowded-max-one", "crowded-starved",
	"skipped-insufficient-interior", "empty-inside-exact-anchors", "no-grammar-empty-inside",
	"multiple-child-grammars", "corrective-parent-skipped-grammar", "corrective-parent-supported",
	"cycle-parent-eight-legs", "ordered-parents", "max-stored-pivots",
}

// 提取结果应满足确定性、计数守恒、范围有界、键唯一与枢轴存储一致。
func TestElliottScaleExtractorInvariants(t *testing.T) {
	for _, caseID := range extractorInvariantCases {
		t.Run(caseID, func(t *testing.T) {
			policy, rules, parents, child := extractorRefCase(t, caseID)
			series := confirmationTestSeries(160)
			extractor := extractorNew(t, policy, rules)
			first := extractorExtract(t, extractor, parents, child, series)
			repeated := extractorExtract(t, extractor, parents, child, series)
			fresh := extractorExtract(t, extractorNew(t, policy, rules), parents, child, series)
			firstDump := extractorDump(first)
			if repeatedDump := extractorDump(repeated); repeatedDump != firstDump {
				t.Fatalf("同一提取器重复提取不一致：\n%s\n---\n%s", firstDump, repeatedDump)
			}
			if freshDump := extractorDump(fresh); freshDump != firstDump {
				t.Fatalf("重建提取器结果不一致：\n%s\n---\n%s", firstDump, freshDump)
			}

			expectedLegs := 0
			parentByKey := map[string]ta.ElliottScaleParent{}
			parentMaxConfirmation := map[string]int{}
			for _, parent := range parents {
				parentByKey[parent.Key] = parent
				if parent.Candidate.Grammar != policy.ParentGrammar {
					continue
				}
				expectedLegs += parent.Candidate.Grammar.LegCount()
				maxConfirmation := 0
				for _, pivot := range parent.Candidate.Pivots {
					maxConfirmation = max(maxConfirmation, pivot.ConfirmationIndex)
				}
				parentMaxConfirmation[parent.Key] = maxConfirmation
			}
			if first.LegsChecked != expectedLegs {
				t.Fatalf("检查腿数为 %d，应为 %d", first.LegsChecked, expectedLegs)
			}
			if first.DecompositionLegsTruncated < 0 || first.DecompositionLegsTruncated > first.LegsChecked {
				t.Fatalf("截断腿数 %d 超出 [0,%d]", first.DecompositionLegsTruncated, first.LegsChecked)
			}
			if policy.Interior == ta.ElliottScaleContiguous && first.DecompositionLegsTruncated != 0 {
				t.Fatalf("连续内部策略不应截断，实际为 %d", first.DecompositionLegsTruncated)
			}
			tapeMaxConfirmation := 0
			for _, pivot := range child {
				tapeMaxConfirmation = max(tapeMaxConfirmation, pivot.ConfirmationIndex)
			}

			seenKeys := map[string]bool{}
			for i, edge := range first.Edges {
				label := fmt.Sprintf("%s 边 %d", caseID, i)
				if !extractorIsDigest(edge.Key) {
					t.Fatalf("%s 边键不是 32 位十六进制：%q", label, edge.Key)
				}
				if seenKeys[edge.Key] {
					t.Fatalf("%s 边键重复：%s", label, edge.Key)
				}
				seenKeys[edge.Key] = true
				versionParts := strings.Split(edge.Version, "@")
				if len(versionParts) != 2 || versionParts[0] != edge.Key || !extractorIsDigest(versionParts[1]) {
					t.Fatalf("%s 版本格式无效：%q", label, edge.Version)
				}
				if edge.ParentScale != "coarse" || edge.ChildScale != "fine" {
					t.Fatalf("%s 量表标识为 %s/%s", label, edge.ParentScale, edge.ChildScale)
				}
				parent, ok := parentByKey[edge.ParentCandidateKey]
				if !ok {
					t.Fatalf("%s 引用了未知父键 %q", label, edge.ParentCandidateKey)
				}
				if edge.ParentVersion != parent.Version || edge.ParentGrammar != parent.Candidate.Grammar || edge.ParentDirection != parent.Candidate.Direction {
					t.Fatalf("%s 父候选元数据不匹配：%+v", label, edge)
				}
				if edge.ParentLeg < 0 || edge.ParentLeg >= parent.Candidate.Grammar.LegCount() {
					t.Fatalf("%s 父腿 %d 超出语法范围", label, edge.ParentLeg)
				}
				checkExtractorRefPivot(t, label+" 父起点", edge.ParentStart, parent.Candidate.Pivots[edge.ParentLeg])
				checkExtractorRefPivot(t, label+" 父终点", edge.ParentEnd, parent.Candidate.Pivots[edge.ParentLeg+1])
				if edge.State > ta.ElliottScaleNotNested {
					t.Fatalf("%s 状态无效：%d", label, edge.State)
				}
				if edge.ChildGrammar != nil && *edge.ChildGrammar > ta.ElliottCycle53Grammar {
					t.Fatalf("%s 子语法无效：%d", label, *edge.ChildGrammar)
				}
				wantStored := min(edge.ChildPivotCount, ta.ElliottScaleMaxStoredChildPivots)
				if len(edge.ChildPivots) != wantStored {
					t.Fatalf("%s 存储子枢轴数 %d，应为 min(%d,%d)=%d", label, len(edge.ChildPivots), edge.ChildPivotCount, ta.ElliottScaleMaxStoredChildPivots, wantStored)
				}
				previousIndex := -1
				storedMaxConfirmation := 0
				for _, pivot := range edge.ChildPivots {
					if pivot.PivotIndex <= previousIndex {
						t.Fatalf("%s 存储子枢轴索引未严格递增：%s", label, extractorPivotsText(edge.ChildPivots))
					}
					previousIndex = pivot.PivotIndex
					storedMaxConfirmation = max(storedMaxConfirmation, pivot.ConfirmationIndex)
				}
				minAvailable := max(storedMaxConfirmation, parentMaxConfirmation[edge.ParentCandidateKey])
				maxAvailable := max(parentMaxConfirmation[edge.ParentCandidateKey], tapeMaxConfirmation)
				if edge.AvailableAt < minAvailable || edge.AvailableAt > maxAvailable {
					t.Fatalf("%s 可用索引 %d 超出 [%d,%d]", label, edge.AvailableAt, minAvailable, maxAvailable)
				}
				if len(edge.Predicates) < 2 {
					t.Fatalf("%s 谓词过少：%+v", label, edge.Predicates)
				}
				for _, predicate := range edge.Predicates {
					if predicate.ID == "" || predicate.State > ta.ElliottEvidenceNotApplicable {
						t.Fatalf("%s 谓词无效：%+v", label, predicate)
					}
				}
			}
		})
	}
}

// 规则证据应按失败、待定、不可用、通过的优先级归并状态。
func TestElliottScaleExtractorRuleStatePriority(t *testing.T) {
	policy := ta.DefaultElliottScalePolicy()
	parents := extractorRefStandardParents(t)
	child := extractorRefStandardChild(t)
	series := confirmationTestSeries(160)
	cases := []struct {
		name  string
		rules []ta.ElliottRelationshipRule
		want  ta.ElliottScaleRelationState
	}{
		{"无规则", nil, ta.ElliottScaleSubdivisionSupported},
		{"通过", []ta.ElliottRelationshipRule{extractorRule("pass", ta.ElliottEvidencePass)}, ta.ElliottScaleSubdivisionSupported},
		{"评分", []ta.ElliottRelationshipRule{extractorScoredRule("score", 0.75)}, ta.ElliottScaleSubdivisionSupported},
		{"失败优先", []ta.ElliottRelationshipRule{
			extractorRule("pass", ta.ElliottEvidencePass),
			extractorRule("fail", ta.ElliottEvidenceFail),
			extractorRule("pending", ta.ElliottEvidencePending),
		}, ta.ElliottScaleConflictingEvidence},
		{"待定优先于不可用", []ta.ElliottRelationshipRule{
			extractorRule("pass", ta.ElliottEvidencePass),
			extractorRule("pending", ta.ElliottEvidencePending),
			extractorRule("unavailable", ta.ElliottEvidenceUnavailable),
		}, ta.ElliottScalePendingConfirmation},
		{"不可用", []ta.ElliottRelationshipRule{
			extractorRule("pass", ta.ElliottEvidencePass),
			extractorRule("unavailable", ta.ElliottEvidenceUnavailable),
			extractorRule("na", ta.ElliottEvidenceNotApplicable),
		}, ta.ElliottScaleContainedOnly},
		{"不适用不影响通过", []ta.ElliottRelationshipRule{extractorRule("na", ta.ElliottEvidenceNotApplicable)}, ta.ElliottScaleSubdivisionSupported},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := extractorExtract(t, extractorNew(t, policy, tc.rules), parents, child, series)
			if result.LegsChecked != ta.ElliottMotive5Grammar.LegCount() || len(result.Edges) != ta.ElliottMotive5Grammar.LegCount() {
				t.Fatalf("腿数为 %d、边数为 %d，应为 %d", result.LegsChecked, len(result.Edges), ta.ElliottMotive5Grammar.LegCount())
			}
			for i, edge := range result.Edges {
				if edge.State != tc.want {
					t.Fatalf("边 %d 状态为 %s，应为 %s", i, edge.State.Label(), tc.want.Label())
				}
				if edge.ChildGrammar == nil {
					t.Fatalf("边 %d 缺少子语法", i)
				}
				if len(edge.Predicates) != 3+len(tc.rules) {
					t.Fatalf("边 %d 谓词数为 %d，应为 %d", i, len(edge.Predicates), 3+len(tc.rules))
				}
				if edge.Predicates[0].ID != "start-anchor" || edge.Predicates[1].ID != "end-anchor" || edge.Predicates[2].ID != "interior-shape" {
					t.Fatalf("边 %d 基础谓词异常：%+v", i, edge.Predicates[:3])
				}
				for j, rule := range tc.rules {
					predicate := edge.Predicates[3+j]
					evidence := rule.EvaluateOnSeries(ta.ElliottTopologyCandidate{}, nil)
					if predicate.ID != "rule:"+rule.ID() || predicate.State != evidence.State || predicate.Detail != evidence.Explanation {
						t.Fatalf("边 %d 规则谓词 %d 为 %+v，应为 %+v", i, j, predicate, evidence)
					}
				}
			}
		})
	}
	original := []ta.ElliottRelationshipRule{extractorRule("pass", ta.ElliottEvidencePass)}
	extractor := extractorNew(t, policy, original)
	original[0] = extractorRule("fail", ta.ElliottEvidenceFail)
	result := extractorExtract(t, extractor, parents, child, series)
	for i, edge := range result.Edges {
		if edge.State != ta.ElliottScaleSubdivisionSupported {
			t.Fatalf("构造后修改规则切片不应影响提取器，边 %d 状态为 %s", i, edge.State.Label())
		}
	}
}

// 父候选排序应确定且与输入顺序无关，不匹配父语法的候选应被跳过。
func TestElliottScaleExtractorParentOrderingAndSubset(t *testing.T) {
	policy := ta.DefaultElliottScalePolicy()
	tape := extractorRefTape(t, extractorRefParentPoints, 2)
	shiftedTape := make([]ta.ElliottConfirmedPivot, len(tape))
	for i, pivot := range tape {
		shiftedTape[i] = extractorRefCP(t, pivot.PivotIndex+1, pivot.ConfirmationIndex+1, pivot.Price.String(), pivot.Type == ta.PivotHigh)
	}
	base := ta.ElliottScaleParent{Candidate: extractorRefCandidate(t, ta.ElliottMotive5Grammar, ta.ElliottWaveBullish, tape, 0), Key: "base", Version: "v1"}
	alpha := ta.ElliottScaleParent{Candidate: extractorRefCandidate(t, ta.ElliottMotive5Grammar, ta.ElliottWaveBullish, tape, 0), Key: "alpha", Version: "v2"}
	shift := ta.ElliottScaleParent{Candidate: extractorRefCandidate(t, ta.ElliottMotive5Grammar, ta.ElliottWaveBullish, shiftedTape, 0), Key: "shift", Version: "v3"}
	other := ta.ElliottScaleParent{Candidate: extractorRefCandidate(t, ta.ElliottCorrective3Grammar, ta.ElliottWaveBullish, tape, 0), Key: "corr", Version: "v4"}
	child := extractorRefStandardChild(t)
	series := confirmationTestSeries(160)
	extractor := extractorNew(t, policy, nil)

	ordered := extractorExtract(t, extractor, []ta.ElliottScaleParent{base, alpha, shift}, child, series)
	reversed := extractorExtract(t, extractor, []ta.ElliottScaleParent{shift, alpha, base}, child, series)
	if extractorDump(ordered) != extractorDump(reversed) {
		t.Fatalf("父候选输入顺序不应影响结果：\n%s\n---\n%s", extractorDump(ordered), extractorDump(reversed))
	}
	if ordered.LegsChecked != 3*ta.ElliottMotive5Grammar.LegCount() {
		t.Fatalf("检查腿数为 %d，应为 %d", ordered.LegsChecked, 3*ta.ElliottMotive5Grammar.LegCount())
	}
	withOther := extractorExtract(t, extractor, []ta.ElliottScaleParent{other, shift, base, alpha}, child, series)
	if extractorDump(withOther) != extractorDump(ordered) {
		t.Fatalf("不匹配父语法的候选不应影响结果：\n%s\n---\n%s", extractorDump(withOther), extractorDump(ordered))
	}
	single := extractorExtract(t, extractor, []ta.ElliottScaleParent{base}, child, series)
	if single.LegsChecked != ta.ElliottMotive5Grammar.LegCount() || len(single.Edges) == 0 {
		t.Fatalf("单父候选检查腿数为 %d、边数为 %d", single.LegsChecked, len(single.Edges))
	}
	versionByKey := map[string]string{}
	for _, edge := range ordered.Edges {
		versionByKey[edge.Key] = edge.Version
	}
	for _, edge := range single.Edges {
		version, ok := versionByKey[edge.Key]
		if !ok || version != edge.Version {
			t.Fatalf("子集边 %s 未按相同版本出现在超集中", edge.Key)
		}
	}
	none := extractorExtract(t, extractor, nil, child, series)
	if none.LegsChecked != 0 || len(none.Edges) != 0 || none.DecompositionLegsTruncated != 0 {
		t.Fatalf("空父集应无检查与边：%+v", none)
	}
}

// 提取过程不应修改输入，输入或返回结果的修改也不应污染缓存与后续结果。
func TestElliottScaleExtractorCopyIsolation(t *testing.T) {
	policy := ta.DefaultElliottScalePolicy()
	rules := []ta.ElliottRelationshipRule{extractorRule("pass", ta.ElliottEvidencePass)}
	series := confirmationTestSeries(160)
	t.Run("提取不修改输入", func(t *testing.T) {
		parents := extractorRefStandardParents(t)
		child := extractorRefStandardChild(t)
		parentsSnapshot := extractorParentsText(parents)
		childSnapshot := extractorPivotsText(child)
		extractorExtract(t, extractorNew(t, policy, rules), parents, child, series)
		if extractorParentsText(parents) != parentsSnapshot {
			t.Fatal("提取后父候选发生了变化")
		}
		if extractorPivotsText(child) != childSnapshot {
			t.Fatal("提取后子枢轴序列发生了变化")
		}
	})
	t.Run("修改输入不追溯既有结果", func(t *testing.T) {
		parents := extractorRefStandardParents(t)
		child := extractorRefStandardChild(t)
		result := extractorExtract(t, extractorNew(t, policy, rules), parents, child, series)
		snapshot := extractorDump(result)
		parents[0].Candidate.Pivots[0] = extractorRefCP(t, 0, 2, "777.0", false)
		child[0] = extractorRefCP(t, 0, 1, "555.0", false)
		if extractorDump(result) != snapshot {
			t.Fatal("修改输入后既有结果发生了变化")
		}
	})
	t.Run("修改结果不污染缓存", func(t *testing.T) {
		parents := extractorRefStandardParents(t)
		child := extractorRefStandardChild(t)
		extractor := extractorNew(t, policy, rules)
		baseline := extractorExtract(t, extractor, parents, child, series)
		snapshot := extractorDump(baseline)
		if len(baseline.Edges) == 0 || len(baseline.Edges[0].ChildPivots) == 0 || len(baseline.Edges[0].Predicates) == 0 {
			t.Fatal("基准结果应包含子枢轴与谓词")
		}
		baseline.Edges[0].ChildPivots[0].Price = parse(t, "999.0")
		baseline.Edges[0].Predicates[0].Detail = "mutated"
		baseline.Edges[0].State = ta.ElliottScaleNotNested
		again := extractorExtract(t, extractor, parents, child, series)
		if extractorDump(again) != snapshot {
			t.Fatalf("修改返回结果影响了后续提取：\n%s\n---\n%s", snapshot, extractorDump(again))
		}
	})
}

// 存储枢轴应受上限约束，扩大的跳过式枚举与分解预算截断应保持有界。
func TestElliottScaleExtractorStorageAndTruncationBounds(t *testing.T) {
	policy, rules, parents, child := extractorRefCase(t, "max-stored-pivots")
	capped := extractorExtract(t, extractorNew(t, policy, rules), parents, child, confirmationTestSeries(160))
	foundCapped := false
	for _, edge := range capped.Edges {
		if edge.ChildPivotCount <= ta.ElliottScaleMaxStoredChildPivots {
			continue
		}
		foundCapped = true
		if len(edge.ChildPivots) != ta.ElliottScaleMaxStoredChildPivots {
			t.Fatalf("超过上限的子枢轴存储数为 %d，应为 %d", len(edge.ChildPivots), ta.ElliottScaleMaxStoredChildPivots)
		}
	}
	if !foundCapped {
		t.Fatal("未找到超过存储上限的边")
	}
	for _, caseID := range []string{"crowded-max-one", "crowded-starved"} {
		policy, rules, parents, child := extractorRefCase(t, caseID)
		result := extractorExtract(t, extractorNew(t, policy, rules), parents, child, confirmationTestSeries(160))
		if result.DecompositionLegsTruncated <= 0 || result.DecompositionLegsTruncated > result.LegsChecked {
			t.Fatalf("%s 截断腿数 %d 超出 (0,%d]", caseID, result.DecompositionLegsTruncated, result.LegsChecked)
		}
		if len(result.Edges) < result.DecompositionLegsTruncated {
			t.Fatalf("%s 边数 %d 少于截断腿数 %d", caseID, len(result.Edges), result.DecompositionLegsTruncated)
		}
	}
	contiguousPolicy, contiguousRules, contiguousParents, contiguousChild := extractorRefCase(t, "crowded-contiguous")
	contiguous := extractorExtract(t, extractorNew(t, contiguousPolicy, contiguousRules), contiguousParents, contiguousChild, confirmationTestSeries(160))
	skippedPolicy, skippedRules, skippedParents, skippedChild := extractorRefCase(t, "crowded-skipped")
	skipped := extractorExtract(t, extractorNew(t, skippedPolicy, skippedRules), skippedParents, skippedChild, confirmationTestSeries(160))
	if contiguous.LegsChecked != skipped.LegsChecked {
		t.Fatalf("连续与跳过策略检查腿数不同：%d/%d", contiguous.LegsChecked, skipped.LegsChecked)
	}
	if contiguous.DecompositionLegsTruncated != 0 || skipped.DecompositionLegsTruncated != 0 {
		t.Fatalf("未设置紧预算时不应截断：%d/%d", contiguous.DecompositionLegsTruncated, skipped.DecompositionLegsTruncated)
	}
	if len(skipped.Edges) < len(contiguous.Edges) {
		t.Fatalf("跳过式枚举边数 %d 不应少于连续枚举 %d", len(skipped.Edges), len(contiguous.Edges))
	}
}

// 空输入、单枢轴与锚点失配应走确定的空结果、包含或非嵌套分支。
func TestElliottScaleExtractorEmptyAndSmallInputs(t *testing.T) {
	policy := ta.DefaultElliottScalePolicy()
	extractor := extractorNew(t, policy, nil)
	empty := extractorExtract(t, extractor, nil, nil, nil)
	if empty.LegsChecked != 0 || len(empty.Edges) != 0 || empty.DecompositionLegsTruncated != 0 {
		t.Fatalf("空输入应返回零结果：%+v", empty)
	}
	emptySlices := extractorExtract(t, extractor, []ta.ElliottScaleParent{}, []ta.ElliottConfirmedPivot{}, nil)
	if extractorDump(emptySlices) != extractorDump(empty) {
		t.Fatal("nil 与空切片输入结果应一致")
	}
	parents := extractorRefStandardParents(t)
	noChild := extractorExtract(t, extractor, parents, nil, nil)
	if noChild.LegsChecked != ta.ElliottMotive5Grammar.LegCount() || len(noChild.Edges) != 0 || noChild.DecompositionLegsTruncated != 0 {
		t.Fatalf("空子枢轴应检查全部腿但不产生边：%+v", noChild)
	}
	singleChild := []ta.ElliottConfirmedPivot{extractorRefCP(t, 5, 6, "105.0", false)}
	single := extractorExtract(t, extractor, parents, singleChild, nil)
	if single.LegsChecked != ta.ElliottMotive5Grammar.LegCount() || len(single.Edges) != 1 {
		t.Fatalf("单枢轴子行情应仅产生一条包含边，实际腿数 %d、边数 %d", single.LegsChecked, len(single.Edges))
	}
	only := single.Edges[0]
	if only.ParentLeg != 0 || only.State != ta.ElliottScaleContainedOnly || only.ChildGrammar == nil || *only.ChildGrammar != ta.ElliottMotive5Grammar {
		t.Fatalf("单枢轴包含边异常：%+v", only)
	}
	if only.ChildPivotCount != 1 || len(only.ChildPivots) != 1 || only.ChildPivots[0].PivotIndex != 5 {
		t.Fatalf("单枢轴包含边证据异常：%+v", only)
	}

	wrongPrice := extractorRefStandardChild(t)
	for i := range wrongPrice {
		if wrongPrice[i].PivotIndex == 30 {
			wrongPrice[i] = extractorRefCP(t, 30, 31, "149.0", true)
		}
	}
	mismatch := extractorExtract(t, extractor, parents, wrongPrice, nil)
	var legTwo []ta.ElliottScaleEdge
	for _, edge := range mismatch.Edges {
		if edge.ParentLeg == 2 {
			legTwo = append(legTwo, edge)
		}
	}
	if len(legTwo) != 1 {
		t.Fatalf("锚点价格失配腿应产生一条边，实际为 %d", len(legTwo))
	}
	edge := legTwo[0]
	if edge.State != ta.ElliottScaleNotNested || edge.ChildGrammar != nil {
		t.Fatalf("锚点价格失配边应为无子语法的非嵌套边：%+v", edge)
	}
	if len(edge.Predicates) != 2 || edge.Predicates[0].ID != "start-anchor" || edge.Predicates[0].State != ta.ElliottEvidencePass || edge.Predicates[1].ID != "end-anchor" || edge.Predicates[1].State != ta.ElliottEvidenceFail {
		t.Fatalf("锚点价格失配谓词异常：%+v", edge.Predicates)
	}
}

type extractorMismatchedRule struct{}

func (extractorMismatchedRule) ID() string { return "expected" }
func (extractorMismatchedRule) Evaluate(ta.ElliottTopologyCandidate) ta.ElliottRuleEvidence {
	return ta.ElliottRuleEvidencePass("returned", nil, "错误编号")
}
func (r extractorMismatchedRule) EvaluateOnSeries(ta.ElliottTopologyCandidate, *ta.Series) ta.ElliottRuleEvidence {
	return r.Evaluate(ta.ElliottTopologyCandidate{})
}

func TestElliottScaleExtractorValidation(t *testing.T) {
	policy := ta.DefaultElliottScalePolicy()
	if _, err := ta.NewElliottScaleRelationExtractor(policy, nil, nil); err == nil {
		t.Fatal("缺少身份提供器应被拒绝")
	}
	if _, err := ta.NewElliottScaleRelationExtractor(policy, []ta.ElliottRelationshipRule{nil}, extractorReferenceIdentity{}); err == nil {
		t.Fatal("空规则应被拒绝")
	}
	extractor, err := ta.NewElliottScaleRelationExtractor(policy, nil, extractorReferenceIdentity{})
	if err != nil {
		t.Fatal(err)
	}
	coarse := ta.ElliottScale{Name: "coarse", Rank: 0}
	fine := ta.ElliottScale{Name: "fine", Rank: 1}
	if _, err := extractor.Extract(coarse, coarse, nil, nil, nil); err == nil {
		t.Fatal("同量表链接应被拒绝")
	}
	if _, err := extractor.Extract(fine, coarse, nil, nil, nil); err == nil {
		t.Fatal("反向量表链接应被拒绝")
	}
	badGrammarPolicy := policy.WithChildGrammars(func(ta.ElliottTopologyGrammar, int) []ta.ElliottTopologyGrammar {
		return []ta.ElliottTopologyGrammar{ta.ElliottTopologyGrammar(99)}
	})
	badExtractor, _ := ta.NewElliottScaleRelationExtractor(badGrammarPolicy, nil, extractorReferenceIdentity{})
	if _, err := badExtractor.Extract(coarse, fine, extractorRefStandardParents(t), extractorRefStandardChild(t), confirmationTestSeries(160)); err == nil {
		t.Fatal("非法子语法应被拒绝")
	}
	mismatch, _ := ta.NewElliottScaleRelationExtractor(policy, []ta.ElliottRelationshipRule{extractorMismatchedRule{}}, extractorReferenceIdentity{})
	if _, err := mismatch.Extract(coarse, fine, extractorRefStandardParents(t), extractorRefStandardChild(t), confirmationTestSeries(160)); err == nil {
		t.Fatal("规则证据编号不匹配应报错")
	}
	badParent := ta.ElliottScaleParent{Candidate: ta.ElliottTopologyCandidate{Grammar: ta.ElliottMotive5Grammar, Direction: ta.ElliottWaveBullish, Pivots: nil}, Key: "bad", Version: "v"}
	if _, err := extractor.Extract(coarse, fine, []ta.ElliottScaleParent{badParent}, nil, nil); err == nil {
		t.Fatal("父候选枢轴无效应被拒绝")
	}
}
