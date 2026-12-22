package ta_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/biuware/ta4go"
)

func scaleTestObservation(t *testing.T, slots map[string]string, invalid, omitted map[string]bool, child func(ta.ElliottScaleEdge) bool) ta.ElliottScaleObservation {
	t.Helper()
	if child == nil {
		child = func(ta.ElliottScaleEdge) bool { return true }
	}
	observation, err := ta.NewElliottScaleObservation(slots, invalid, omitted, child)
	if err != nil {
		t.Fatal(err)
	}
	return observation
}

func scaleEventSignature(events []ta.ElliottScaleEvent) string {
	var builder strings.Builder
	for _, event := range events {
		fmt.Fprintf(&builder, "%d/%d/%d/%s/%s;", event.AsOfIndex, event.Lifecycle, event.Reason, event.Edge.Key, event.Edge.Version)
	}
	return builder.String()
}

func TestElliottScaleVocabularyProperties(t *testing.T) {
	states := []ta.ElliottScaleRelationState{
		ta.ElliottScaleContainedOnly, ta.ElliottScalePendingConfirmation,
		ta.ElliottScaleSubdivisionSupported, ta.ElliottScaleConflictingEvidence, ta.ElliottScaleNotNested,
	}
	labels := map[string]bool{}
	for i, state := range states {
		if int(state) != i {
			t.Fatalf("状态 %d 的枚举序号为 %d", i, state)
		}
		label := state.Label()
		if label == "" || label == "unknown" || labels[label] {
			t.Fatalf("状态 %d 标签无效或重复：%q", state, label)
		}
		labels[label] = true
		parsed, err := ta.ElliottScaleRelationStateFromLabel(label)
		if err != nil || parsed != state {
			t.Fatalf("状态标签 %q 解析为 %d，错误为 %v", label, parsed, err)
		}
	}
	for _, bad := range []string{"", "unknown", "unknown relation state: unknown", "contained-only "} {
		if _, err := ta.ElliottScaleRelationStateFromLabel(bad); err == nil {
			t.Fatalf("未知状态标签 %q 应被拒绝", bad)
		}
	}
	if ta.ElliottScaleRelationState(255).Label() != "unknown" {
		t.Fatal("越界状态标签应为 unknown")
	}

	for parent := ta.ElliottMotive5Grammar; parent <= ta.ElliottCycle53Grammar; parent++ {
		for _, leg := range []int{-1, 0, 1, 2, 3, 4, 5, 6, 8} {
			got := ta.ElliottDefaultChildGrammars(parent, leg)
			again := ta.ElliottDefaultChildGrammars(parent, leg)
			if !slices.Equal(got, again) {
				t.Fatalf("子语法不稳定：父 %d 腿 %d 得 %v 与 %v", parent, leg, got, again)
			}
			for _, grammar := range got {
				if grammar > ta.ElliottCycle53Grammar || grammar.LegCount() <= 0 {
					t.Fatalf("子语法越界：父 %d 腿 %d 得 %d", parent, leg, grammar)
				}
			}
			wantLen := 0
			if parent == ta.ElliottMotive5Grammar && leg >= 0 && leg <= 4 {
				wantLen = 1
			}
			if len(got) != wantLen {
				t.Fatalf("子语法数量不符：父 %d 腿 %d 得 %v", parent, leg, got)
			}
			if parent == ta.ElliottMotive5Grammar && leg >= 0 && leg <= 4 {
				want := ta.ElliottMotive5Grammar
				if leg%2 == 1 {
					want = ta.ElliottCorrective3Grammar
				}
				if got[0] != want {
					t.Fatalf("子语法不符：父 %d 腿 %d 得 %d，期望 %d", parent, leg, got[0], want)
				}
			}
		}
	}

	defaults := ta.DefaultElliottScalePolicy()
	if defaults.ParentGrammar != ta.ElliottMotive5Grammar || defaults.Interior != ta.ElliottScaleContiguous ||
		defaults.EdgeCap != ta.ElliottScaleDefaultEdgeCap || defaults.MaxDecompositionsPerLeg != ta.ElliottScaleDefaultMaxDecompositions ||
		defaults.NodeBudgetPerLeg != ta.ElliottScaleDefaultNodeBudget {
		t.Fatalf("默认策略字段不符：%+v", defaults)
	}
	defaultGrammar := defaults.ChildGrammars(ta.ElliottMotive5Grammar, 0)
	changed := defaults.WithInterior(ta.ElliottScaleAllowSkipped).WithEdgeCap(17).WithDecompositionBounds(3, 42)
	if changed.ParentGrammar != defaults.ParentGrammar || changed.Interior != ta.ElliottScaleAllowSkipped ||
		changed.EdgeCap != 17 || changed.MaxDecompositionsPerLeg != 3 || changed.NodeBudgetPerLeg != 42 {
		t.Fatalf("修改后策略字段不符：%+v", changed)
	}
	if defaults.ParentGrammar != ta.ElliottMotive5Grammar || defaults.Interior != ta.ElliottScaleContiguous ||
		defaults.EdgeCap != ta.ElliottScaleDefaultEdgeCap || defaults.MaxDecompositionsPerLeg != ta.ElliottScaleDefaultMaxDecompositions ||
		defaults.NodeBudgetPerLeg != ta.ElliottScaleDefaultNodeBudget {
		t.Fatalf("修改策略不应改变默认策略：%+v", defaults)
	}
	if !slices.Equal(changed.ChildGrammars(ta.ElliottMotive5Grammar, 0), defaultGrammar) {
		t.Fatal("修改策略不应改变默认子语法")
	}
	custom := changed.WithChildGrammars(func(ta.ElliottTopologyGrammar, int) []ta.ElliottTopologyGrammar {
		return []ta.ElliottTopologyGrammar{ta.ElliottCorrective3Grammar}
	})
	if custom.ParentGrammar != changed.ParentGrammar || custom.Interior != changed.Interior ||
		custom.EdgeCap != changed.EdgeCap || custom.MaxDecompositionsPerLeg != changed.MaxDecompositionsPerLeg ||
		custom.NodeBudgetPerLeg != changed.NodeBudgetPerLeg {
		t.Fatalf("替换子语法不应改变其他策略字段：%+v", custom)
	}
	if !slices.Equal(custom.ChildGrammars(ta.ElliottMotive5Grammar, 0), []ta.ElliottTopologyGrammar{ta.ElliottCorrective3Grammar}) {
		t.Fatal("自定义子语法回调未生效")
	}
	for _, invalid := range []func(){
		func() { defaults.WithEdgeCap(0) },
		func() { defaults.WithDecompositionBounds(0, 1) },
		func() { defaults.WithDecompositionBounds(1, 0) },
		func() { defaults.WithChildGrammars(nil) },
		func() { defaults.WithInterior(ta.ElliottScaleInterior(9)) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatal("非法策略修改应触发 panic")
				}
			}()
			invalid()
		}()
	}

	for _, text := range []string{"", "hello", "alpha|beta", "中文量表"} {
		digest := ta.ElliottScaleDigest(text)
		if len(digest) != 32 {
			t.Fatalf("摘要 %q 长度为 %d", text, len(digest))
		}
		if _, err := hex.DecodeString(digest); err != nil {
			t.Fatalf("摘要 %q 不是十六进制：%v", text, err)
		}
		if digest != ta.ElliottScaleDigest(text) {
			t.Fatalf("摘要 %q 不确定", text)
		}
		sum := sha256.Sum256([]byte(text))
		if digest != hex.EncodeToString(sum[:16]) {
			t.Fatalf("摘要 %q 与 SHA-256 前缀不符", text)
		}
	}
	if ta.ElliottScaleDigest("a") == ta.ElliottScaleDigest("b") {
		t.Fatal("不同输入的摘要不应相同")
	}

	scales := []ta.ElliottScale{{Name: "coarse", Rank: 0}, {Name: "medium", Rank: 1}, {Name: "fine", Rank: 2}}
	for _, input := range [][]ta.ElliottScale{scales[:2], scales} {
		got, err := ta.ValidateElliottScales(input)
		if err != nil || len(got) != len(input) {
			t.Fatalf("有效量表校验失败：%v，%v", got, err)
		}
		for i := range got {
			if got[i] != input[i] {
				t.Fatalf("量表返回顺序或内容不符：%v 与 %v", got, input)
			}
		}
		got[0].Name = "mutated"
		if input[0].Name == "mutated" {
			t.Fatal("量表校验结果未隔离输入")
		}
	}
	invalidScales := []struct {
		name   string
		scales []ta.ElliottScale
	}{
		{"empty", nil},
		{"single", scales[:1]},
		{"tooMany", []ta.ElliottScale{{Name: "a", Rank: 0}, {Name: "b", Rank: 1}, {Name: "c", Rank: 2}, {Name: "d", Rank: 3}}},
		{"rankMismatch", []ta.ElliottScale{{Name: "a", Rank: 1}, {Name: "b", Rank: 0}}},
		{"duplicate", []ta.ElliottScale{{Name: "a", Rank: 0}, {Name: "a", Rank: 1}}},
	}
	for _, testCase := range invalidScales {
		if _, err := ta.ValidateElliottScales(testCase.scales); err == nil {
			t.Fatalf("非法量表 %s 应被拒绝", testCase.name)
		}
	}

	adjacent := ta.AdjacentElliottScaleLinks(scales)
	if len(adjacent) != len(scales)-1 {
		t.Fatalf("相邻链接数量为 %d，期望 %d", len(adjacent), len(scales)-1)
	}
	for i, link := range adjacent {
		if link.Parent != scales[i].Name || link.Child != scales[i+1].Name {
			t.Fatalf("相邻链接 %d 不符：%+v", i, link)
		}
		if err := ta.ValidateElliottScaleLinks(scales, []ta.ElliottScaleLink{link}); err != nil {
			t.Fatalf("相邻链接 %d 校验失败：%v", i, err)
		}
	}
	if !slices.Equal(adjacent, ta.AdjacentElliottScaleLinks(scales)) {
		t.Fatal("相邻链接不稳定")
	}
	if err := ta.ValidateElliottScaleLinks(scales, adjacent); err != nil {
		t.Fatalf("完整相邻链校验失败：%v", err)
	}
	if err := ta.ValidateElliottScaleLinks(scales, adjacent[:1]); err != nil {
		t.Fatalf("相邻链子集应仍有效：%v", err)
	}
	if err := ta.ValidateElliottScaleLinks(scales, nil); err != nil {
		t.Fatalf("空链接集应有效：%v", err)
	}
	invalidLinks := []struct {
		name  string
		links []ta.ElliottScaleLink
	}{
		{"self", []ta.ElliottScaleLink{{Parent: "coarse", Child: "coarse"}}},
		{"undeclaredParent", []ta.ElliottScaleLink{{Parent: "other", Child: "medium"}}},
		{"undeclaredChild", []ta.ElliottScaleLink{{Parent: "coarse", Child: "other"}}},
		{"reversed", []ta.ElliottScaleLink{{Parent: "medium", Child: "coarse"}}},
		{"skip", []ta.ElliottScaleLink{{Parent: "coarse", Child: "fine"}}},
		{"cycle", []ta.ElliottScaleLink{{Parent: "coarse", Child: "medium"}, {Parent: "medium", Child: "coarse"}}},
	}
	for _, testCase := range invalidLinks {
		if err := ta.ValidateElliottScaleLinks(scales, testCase.links); err == nil {
			t.Fatalf("非法链接 %s 应被拒绝", testCase.name)
		}
	}
}

func scaleReferenceEdge(t *testing.T, key, version string) ta.ElliottScaleEdge {
	t.Helper()
	start, err := ta.NewElliottConfirmedPivot(0, 1, parse(t, "10"), ta.PivotLow)
	if err != nil {
		t.Fatal(err)
	}
	end, err := ta.NewElliottConfirmedPivot(5, 6, parse(t, "20"), ta.PivotHigh)
	if err != nil {
		t.Fatal(err)
	}
	parentScale := "coarse"
	if key == "e3" {
		parentScale = "fine"
	}
	candidate := "c3"
	if key == "e1" {
		candidate = "c1"
	} else if key == "e2" {
		candidate = "c2"
	}
	edge, err := ta.NewElliottScaleEdge(ta.ElliottScaleEdge{
		Key: key, Version: version, ParentScale: parentScale, ChildScale: "finer",
		ParentCandidateKey: candidate, ParentVersion: "pv1", ParentGrammar: ta.ElliottMotive5Grammar,
		ParentDirection: ta.ElliottWaveBullish, ParentLeg: 0, ParentStart: start, ParentEnd: end,
		State: ta.ElliottScaleContainedOnly, ChildPivots: []ta.ElliottConfirmedPivot{start},
		ChildPivotCount: 1, Predicates: []ta.ElliottScalePredicate{}, AvailableAt: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	return edge
}

func TestElliottScaleLineageProperties(t *testing.T) {
	slots := func() map[string]string {
		return map[string]string{"coarse|c1": "s1", "coarse|c2": "s2", "fine|c3": "s3"}
	}
	allPresent := func(ta.ElliottScaleEdge) bool { return true }
	e1 := scaleReferenceEdge(t, "e1", "v1")
	e2 := scaleReferenceEdge(t, "e2", "v1")
	e3 := scaleReferenceEdge(t, "e3", "v1")
	e1v2 := scaleReferenceEdge(t, "e1", "v2")

	lineage := ta.NewElliottScaleRelationLineage()
	if events := lineage.Advance(0, nil, scaleTestObservation(t, nil, nil, nil, allPresent)); len(events) != 0 || lineage.ActiveCount() != 0 {
		t.Fatalf("空输入不应产生事件：%v，活跃数 %d", events, lineage.ActiveCount())
	}

	activated := lineage.Advance(0, []ta.ElliottScaleEdge{e3, e1, e2}, scaleTestObservation(t, slots(), nil, nil, allPresent))
	if len(activated) != 3 || lineage.ActiveCount() != 3 {
		t.Fatalf("首次观察事件为 %v，活跃数 %d", activated, lineage.ActiveCount())
	}
	for i, event := range activated {
		if event.Lifecycle != ta.ElliottScaleActive || event.Reason != ta.ElliottScaleObserved ||
			event.AsOfIndex != 0 || event.Edge.Key != []string{"e1", "e2", "e3"}[i] {
			t.Fatalf("首次观察事件 %d 不符：%+v", i, event)
		}
	}
	if repeat := lineage.Advance(1, []ta.ElliottScaleEdge{e1, e2, e3}, scaleTestObservation(t, slots(), nil, nil, allPresent)); len(repeat) != 0 || lineage.ActiveCount() != 3 {
		t.Fatalf("未变化边应保持静默：%v，活跃数 %d", repeat, lineage.ActiveCount())
	}

	revised := lineage.Advance(2, []ta.ElliottScaleEdge{e1v2, e2, e3}, scaleTestObservation(t, slots(), nil, nil, allPresent))
	if len(revised) != 1 || revised[0].Lifecycle != ta.ElliottScaleActive || revised[0].Reason != ta.ElliottScaleRevised ||
		revised[0].Edge.Key != "e1" || revised[0].Edge.Version != "v2" || lineage.ActiveCount() != 3 {
		t.Fatalf("版本修订事件不符：%v，活跃数 %d", revised, lineage.ActiveCount())
	}
	superseded := lineage.Advance(3, []ta.ElliottScaleEdge{e1v2}, scaleTestObservation(t, slots(), nil, nil, allPresent))
	if len(superseded) != 2 || lineage.ActiveCount() != 1 {
		t.Fatalf("被替换边事件为 %v，活跃数 %d", superseded, lineage.ActiveCount())
	}
	for i, event := range superseded {
		if event.Lifecycle != ta.ElliottScaleEnded || event.Reason != ta.ElliottScaleSuperseded ||
			event.AsOfIndex != 3 || event.Edge.Key != []string{"e2", "e3"}[i] {
			t.Fatalf("被替换边事件 %d 不符：%+v", i, event)
		}
	}

	// 确定性：同一输入序列在全新谱系上产生完全相同的事件流与活跃计数。
	steps := []struct {
		asOf     int
		retained []ta.ElliottScaleEdge
	}{
		{0, []ta.ElliottScaleEdge{e3, e1, e2}},
		{1, []ta.ElliottScaleEdge{e1, e2, e3}},
		{2, []ta.ElliottScaleEdge{e1v2, e2, e3}},
		{3, []ta.ElliottScaleEdge{e1v2}},
	}
	first := ta.NewElliottScaleRelationLineage()
	replay := ta.NewElliottScaleRelationLineage()
	for i, step := range steps {
		firstEvents := first.Advance(step.asOf, step.retained, scaleTestObservation(t, slots(), nil, nil, allPresent))
		replayEvents := replay.Advance(step.asOf, step.retained, scaleTestObservation(t, slots(), nil, nil, allPresent))
		if scaleEventSignature(firstEvents) != scaleEventSignature(replayEvents) || first.ActiveCount() != replay.ActiveCount() {
			t.Fatalf("步骤 %d 重放结果不一致：%v 与 %v", i, firstEvents, replayEvents)
		}
	}

	reasonCases := []struct {
		name    string
		slots   map[string]string
		invalid map[string]bool
		omitted map[string]bool
		child   bool
		want    ta.ElliottScaleReason
	}{
		{"superseded", slots(), nil, nil, true, ta.ElliottScaleSuperseded},
		{"withdrawn", slots(), nil, nil, false, ta.ElliottScaleChildWithdrawn},
		{"capRetired", slots(), nil, map[string]bool{"e1": true}, true, ta.ElliottScaleCapRetired},
		{"parentInvalidated", map[string]string{}, map[string]bool{"coarse": true}, nil, true, ta.ElliottScaleParentInvalidated},
		{"parentRevised", map[string]string{"fine|c9": "s1"}, nil, nil, true, ta.ElliottScaleParentRevised},
		{"parentRetired", map[string]string{}, nil, nil, true, ta.ElliottScaleParentRetired},
	}
	for _, testCase := range reasonCases {
		runLineage := ta.NewElliottScaleRelationLineage()
		runLineage.Advance(0, []ta.ElliottScaleEdge{e1}, scaleTestObservation(t, slots(), nil, nil, allPresent))
		ended := runLineage.Advance(1, nil, scaleTestObservation(t, testCase.slots, testCase.invalid, testCase.omitted, func(ta.ElliottScaleEdge) bool { return testCase.child }))
		if len(ended) != 1 || ended[0].Lifecycle != ta.ElliottScaleEnded || ended[0].Reason != testCase.want ||
			ended[0].AsOfIndex != 1 || ended[0].Edge.Key != "e1" || runLineage.ActiveCount() != 0 {
			t.Fatalf("%s 终止事件不符：%v，活跃数 %d", testCase.name, ended, runLineage.ActiveCount())
		}
	}

	// 观察输入与返回事件均与谱系内部状态隔离。
	sharedSlots := map[string]string{"coarse|c1": "s1"}
	observation := scaleTestObservation(t, sharedSlots, nil, nil, allPresent)
	sharedSlots["coarse|c1"] = "mutated"
	isolated := ta.NewElliottScaleRelationLineage()
	activatedEvents := isolated.Advance(0, []ta.ElliottScaleEdge{e1}, observation)
	if len(activatedEvents) != 1 {
		t.Fatalf("隔离激活事件数量为 %d", len(activatedEvents))
	}
	activatedEvents[0].Edge.Key = "tampered"
	activatedEvents[0].Edge.Version = "tampered"
	moved := isolated.Advance(2, nil, scaleTestObservation(t, map[string]string{"fine|c9": "s1"}, nil, nil, allPresent))
	if len(moved) != 1 || moved[0].Reason != ta.ElliottScaleParentRevised ||
		moved[0].Edge.Key != "e1" || moved[0].Edge.Version != "v1" {
		t.Fatalf("观察槽位或返回事件未隔离：%v", moved)
	}
	tamperLineage := ta.NewElliottScaleRelationLineage()
	tampered := tamperLineage.Advance(0, []ta.ElliottScaleEdge{e1}, scaleTestObservation(t, slots(), nil, nil, allPresent))
	if len(tampered) != 1 {
		t.Fatalf("篡改测试激活事件数量为 %d", len(tampered))
	}
	tampered[0].Edge.Key = "tampered"
	tampered[0].Edge.Version = "tampered"
	if repeat := tamperLineage.Advance(1, []ta.ElliottScaleEdge{e1}, scaleTestObservation(t, slots(), nil, nil, allPresent)); len(repeat) != 0 || tamperLineage.ActiveCount() != 1 {
		t.Fatalf("篡改返回事件不应影响谱系：%v", repeat)
	}
}

func TestElliottScaleLineageUnitBehavior(t *testing.T) {
	lineage := ta.NewElliottScaleRelationLineage()
	edge := scaleReferenceEdge(t, "k1", "k1@a")
	observed := scaleReferenceEdge(t, "k1", "k1@a")
	firstObs, err := ta.NewElliottScaleObservation(map[string]string{"coarse|c3": "slot"}, map[string]bool{}, map[string]bool{}, func(ta.ElliottScaleEdge) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	events := lineage.Advance(10, []ta.ElliottScaleEdge{edge}, firstObs)
	if len(events) != 1 || events[0].Lifecycle != ta.ElliottScaleActive || events[0].Reason != ta.ElliottScaleObserved {
		t.Fatalf("首次观察事件不符：%+v", events)
	}
	if second := lineage.Advance(11, []ta.ElliottScaleEdge{observed}, firstObs); len(second) != 0 || lineage.ActiveCount() != 1 {
		t.Fatalf("未变化边应保持静默：%+v", second)
	}
	retiredObs, err := ta.NewElliottScaleObservation(map[string]string{"coarse|c3": "slot"}, map[string]bool{}, map[string]bool{"k1": true}, func(ta.ElliottScaleEdge) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	retired := lineage.Advance(12, []ta.ElliottScaleEdge{}, retiredObs)
	if len(retired) != 1 || retired[0].Lifecycle != ta.ElliottScaleEnded || retired[0].Reason != ta.ElliottScaleCapRetired || lineage.ActiveCount() != 0 {
		t.Fatalf("上限退役事件不符：%+v", retired)
	}
	withdrawalLineage := ta.NewElliottScaleRelationLineage()
	withdrawalLineage.Advance(10, []ta.ElliottScaleEdge{scaleReferenceEdge(t, "k1", "k1@a")}, firstObs)
	withdrawnObs, _ := ta.NewElliottScaleObservation(map[string]string{"coarse|c3": "slot"}, map[string]bool{}, map[string]bool{}, func(ta.ElliottScaleEdge) bool { return false })
	withdrawn := withdrawalLineage.Advance(11, nil, withdrawnObs)
	if len(withdrawn) != 1 || withdrawn[0].Reason != ta.ElliottScaleChildWithdrawn {
		t.Fatalf("子证据撤回事件不符：%+v", withdrawn)
	}
	lineage2 := ta.NewElliottScaleRelationLineage()
	lineage2.Advance(10, []ta.ElliottScaleEdge{scaleReferenceEdge(t, "c1", "c1@1")}, firstObs)
	invalidatedObs, _ := ta.NewElliottScaleObservation(map[string]string{}, map[string]bool{"coarse": true}, map[string]bool{}, func(ta.ElliottScaleEdge) bool { return true })
	invalidated := lineage2.Advance(11, nil, invalidatedObs)
	if len(invalidated) != 1 || invalidated[0].Reason != ta.ElliottScaleParentInvalidated {
		t.Fatalf("父级失效事件不符：%+v", invalidated)
	}
}

func TestElliottScaleConstructorsRejectInvalidValues(t *testing.T) {
	if _, err := ta.NewElliottScalePredicate("", ta.ElliottEvidencePass, ""); err == nil {
		t.Fatal("空谓词编号应被拒绝")
	}
	if _, err := ta.NewElliottScale(" ", 0); err == nil {
		t.Fatal("空白量表名应被拒绝")
	}
	if _, err := ta.NewElliottScale("a", -1); err == nil {
		t.Fatal("负排名应被拒绝")
	}
	if _, err := ta.NewElliottScaleEdge(ta.ElliottScaleEdge{}); err == nil {
		t.Fatal("缺字段量表边应被拒绝")
	}
	if _, err := ta.NewElliottScaleCoverage(ta.ElliottScaleCoverage{EdgesGenerated: 2, EdgesRetained: 1}); err == nil {
		t.Fatal("覆盖数量不平衡应被拒绝")
	}
	if _, err := ta.NewElliottScaleEvent(0, 9, 0, ta.ElliottScaleEdge{}); err == nil {
		t.Fatal("非法生命周期事件应被拒绝")
	}
	if _, err := ta.NewElliottScaleObservation(nil, nil, nil, nil); err == nil {
		t.Fatal("缺少子证据回调的观察应被拒绝")
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("零值策略上限应触发 panic")
			}
		}()
		ta.NewElliottScalePolicy(ta.ElliottMotive5Grammar, ta.ElliottScaleContiguous, 0, 1, 1, ta.ElliottDefaultChildGrammars)
	}()
}
