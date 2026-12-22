package ta_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/shopspring/decimal"
)

var correctiveStudyZigzagParent = []extractorRefPoint{
	{0, "200.0", true}, {10, "150.0", false}, {15, "170.0", true}, {30, "120.0", false},
}

var correctiveStudyZigzagChild = []extractorRefPoint{
	{0, "200.0", true}, {2, "185.0", false}, {3, "192.0", true}, {6, "160.0", false},
	{7, "175.0", true}, {10, "150.0", false}, {12, "165.0", true}, {13, "157.0", false},
	{15, "170.0", true}, {17, "155.0", false}, {19, "163.0", true}, {24, "135.0", false},
	{26, "145.0", true}, {30, "120.0", false},
}

var correctiveStudyRegularParent = []extractorRefPoint{
	{0, "200.0", true}, {10, "150.0", false}, {15, "196.0", true}, {30, "148.0", false},
}

var correctiveStudyRegularChild = []extractorRefPoint{
	{0, "200.0", true}, {3, "170.0", false}, {5, "182.0", true}, {10, "150.0", false},
	{12, "190.0", true}, {13, "170.0", false}, {15, "196.0", true}, {17, "178.0", false},
	{19, "188.0", true}, {24, "160.0", false}, {26, "170.0", true}, {30, "148.0", false},
}

var correctiveStudyExpandedParent = []extractorRefPoint{
	{0, "200.0", true}, {10, "150.0", false}, {15, "205.0", true}, {30, "135.0", false},
}

var correctiveStudyExpandedChild = []extractorRefPoint{
	{0, "200.0", true}, {3, "170.0", false}, {5, "182.0", true}, {10, "150.0", false},
	{12, "195.0", true}, {13, "175.0", false}, {15, "205.0", true}, {17, "180.0", false},
	{19, "195.0", true}, {24, "155.0", false}, {26, "170.0", true}, {30, "135.0", false},
}

var correctiveStudyTriangleParent = []extractorRefPoint{
	{0, "100.0", false}, {10, "140.0", true}, {20, "115.0", false}, {30, "132.0", true},
	{40, "120.0", false}, {50, "123.5", true},
}

var correctiveStudyTriangleChild = []extractorRefPoint{
	{0, "100.0", false}, {4, "125.0", true}, {6, "112.0", false}, {10, "140.0", true},
	{13, "120.0", false}, {15, "130.0", true}, {20, "115.0", false}, {23, "128.0", true},
	{25, "122.0", false}, {30, "132.0", true}, {33, "124.0", false}, {35, "129.0", true},
	{40, "120.0", false}, {43, "123.0", true}, {45, "121.0", false}, {50, "123.5", true},
}

func correctiveStudyInputs(t *testing.T, parent []extractorRefPoint, parentLag int, child []extractorRefPoint, childLag int) []ta.ElliottScaleInput {
	t.Helper()
	return []ta.ElliottScaleInput{
		scaleStudyConstantInput(t, "parent", parent, parentLag),
		scaleStudyConstantInput(t, "child", child, childLag),
	}
}

func correctiveStudyBuild(t *testing.T, inputs []ta.ElliottScaleInput, policy ta.ElliottScalePolicy, specs []ta.ElliottCorrectiveSpec) *ta.ElliottCorrectiveFamilyStudy {
	t.Helper()
	study, err := ta.NewElliottCorrectiveFamilyStudy(inputs, policy, []ta.ElliottRelationshipRule{scaleStudyPassRule{id: "synthetic-pass"}}, extractorReferenceIdentity{}, scaleStudyPartitions(t), specs, ta.ElliottCorrectiveDefaultMaxCompositions)
	if err != nil {
		t.Fatal(err)
	}
	return study
}

func correctiveStudyAllSpecs(t *testing.T) []ta.ElliottCorrectiveSpec {
	t.Helper()
	profiles := []ta.ElliottCorrectiveProfile{ta.ElliottCorrectiveZigzagProfile, ta.ElliottCorrectiveRegularFlatProfile, ta.ElliottCorrectiveExpandedFlatProfile, ta.ElliottCorrectiveContractingTriangleProfile}
	specs := make([]ta.ElliottCorrectiveSpec, len(profiles))
	for i, profile := range profiles {
		specs[i] = correctiveDefaultSpec(t, profile)
	}
	return specs
}

func correctiveStudyScenario(t *testing.T, scenario string) (*ta.ElliottCorrectiveFamilyStudy, *ta.Series) {
	t.Helper()
	policy := ta.DefaultElliottScalePolicy()
	zigzag := []ta.ElliottCorrectiveSpec{correctiveDefaultSpec(t, ta.ElliottCorrectiveZigzagProfile)}
	triangle := []ta.ElliottCorrectiveSpec{correctiveDefaultSpec(t, ta.ElliottCorrectiveContractingTriangleProfile)}
	var inputs []ta.ElliottScaleInput
	var specs []ta.ElliottCorrectiveSpec
	switch scenario {
	case "zigzag", "repeat-first", "repeat-second", "cache-first", "cache-second":
		inputs = correctiveStudyInputs(t, correctiveStudyZigzagParent, 1, correctiveStudyZigzagChild, 1)
		specs = zigzag
	case "slow-child":
		inputs = correctiveStudyInputs(t, correctiveStudyZigzagParent, 1, correctiveStudyZigzagChild, 9)
		specs = zigzag
	case "flat-mixed":
		inputs = correctiveStudyInputs(t, correctiveStudyRegularParent, 1, correctiveStudyRegularChild, 1)
		specs = []ta.ElliottCorrectiveSpec{correctiveDefaultSpec(t, ta.ElliottCorrectiveRegularFlatProfile), correctiveDefaultSpec(t, ta.ElliottCorrectiveExpandedFlatProfile), correctiveDefaultSpec(t, ta.ElliottCorrectiveZigzagProfile)}
	case "expanded":
		inputs = correctiveStudyInputs(t, correctiveStudyExpandedParent, 1, correctiveStudyExpandedChild, 1)
		specs = []ta.ElliottCorrectiveSpec{correctiveDefaultSpec(t, ta.ElliottCorrectiveRegularFlatProfile), correctiveDefaultSpec(t, ta.ElliottCorrectiveExpandedFlatProfile)}
	case "regular-strict":
		minimum := decimal.RequireFromString("0.95")
		maximum := decimal.RequireFromString("0.02")
		spec, err := ta.NewElliottCorrectiveSpec(ta.ElliottCorrectiveRegularFlatProfile, &minimum, &maximum)
		if err != nil {
			t.Fatal(err)
		}
		inputs = correctiveStudyInputs(t, correctiveStudyRegularParent, 1, correctiveStudyRegularChild, 1)
		specs = []ta.ElliottCorrectiveSpec{spec}
	case "triangle":
		inputs = correctiveStudyInputs(t, correctiveStudyTriangleParent, 1, correctiveStudyTriangleChild, 1)
		specs = triangle
	case "triangle-expanding":
		parent := []extractorRefPoint{{0, "100.0", false}, {10, "140.0", true}, {20, "115.0", false}, {30, "150.0", true}, {40, "110.0", false}, {50, "160.0", true}}
		inputs = correctiveStudyInputs(t, parent, 1, correctiveStudyTriangleChild, 1)
		specs = triangle
	case "triangle-thrown":
		parent := append([]extractorRefPoint(nil), correctiveStudyTriangleParent...)
		for i := range parent {
			if parent[i].index == 50 {
				parent[i].price = "126.0"
			}
		}
		inputs = correctiveStudyInputs(t, parent, 1, correctiveStudyTriangleChild, 1)
		specs = triangle
	case "absent-child":
		inputs = correctiveStudyInputs(t, correctiveStudyZigzagParent, 1, correctiveStudyZigzagParent, 1)
		specs = zigzag
	case "wrong-subdivision":
		inputs = correctiveStudyInputs(t, correctiveStudyRegularParent, 1, correctiveStudyRegularChild, 1)
		specs = zigzag
	case "edge-cap-one":
		policy = policy.WithEdgeCap(1)
		inputs = correctiveStudyInputs(t, correctiveStudyZigzagParent, 1, correctiveStudyZigzagChild, 1)
		specs = zigzag
	case "retired-parent":
		parent := scaleStudyInputFunc(t, "parent", func(asOf int) []extractorRefPoint {
			points := correctiveStudyZigzagParent
			if asOf >= 40 {
				points = correctiveStudyZigzagParent[:3]
			}
			return scaleStudyVisibleAfter(points, asOf, func(extractorRefPoint) int { return 1 })
		})
		inputs = []ta.ElliottScaleInput{parent, scaleStudyConstantInput(t, "child", correctiveStudyZigzagChild, 1)}
		specs = zigzag
	case "extra-pair":
		child := scaleStudyWithPoints(correctiveStudyZigzagChild, extractorRefPoint{4, "181.0", false}, extractorRefPoint{5, "188.0", true})
		inputs = correctiveStudyInputs(t, correctiveStudyZigzagParent, 1, child, 1)
		specs = zigzag
	case "all-profiles-zigzag":
		inputs = correctiveStudyInputs(t, correctiveStudyZigzagParent, 1, correctiveStudyZigzagChild, 1)
		specs = correctiveStudyAllSpecs(t)
	case "all-profiles-regular":
		inputs = correctiveStudyInputs(t, correctiveStudyRegularParent, 1, correctiveStudyRegularChild, 1)
		specs = correctiveStudyAllSpecs(t)
	default:
		t.Fatalf("未知修正浪族研究基准场景：%s", scenario)
	}
	return correctiveStudyBuild(t, inputs, policy, specs), scaleStudySeries(t, 90)
}

func correctiveStudyCoverageText(groups []ta.ElliottCorrectiveGroupCoverage) string {
	parts := make([]string, len(groups))
	for i, group := range groups {
		c := group.Coverage
		parts[i] = fmt.Sprintf("%s~%d/%d/%d/%d/%d/%d/%d", group.Group, c.ParentCandidates, c.LegsChecked, c.EdgesGenerated, c.EdgesRetained, c.EdgesOmitted, c.EdgeCap, c.DecompositionLegsTruncated)
	}
	return strings.Join(parts, "|")
}

type correctiveStudyFixtureCase struct {
	summary []string
	frames  [][][]string
}

func checkCorrectiveStudyFrame(t *testing.T, rows [][]string, frame ta.ElliottCorrectiveFamilyFrame) {
	t.Helper()
	row := rows[0]
	label := row[0] + "/" + row[4]
	if frame.Partition != row[3] || frame.AsOfIndex != walkInt(t, row[4]) || frame.AsOfTime.UTC().Format(time.RFC3339Nano) != row[5] || correctiveStudyCoverageText(frame.Coverage) != row[6] || len(frame.Events) != walkInt(t, row[7]) {
		t.Fatalf("%s 帧为 %+v，覆盖文本 %s，预期 %v", label, frame, correctiveStudyCoverageText(frame.Coverage), row[3:8])
	}
	if len(frame.Events) == 0 {
		if len(rows) != 1 || row[8] != "-1" {
			t.Fatalf("%s 空事件帧编码不符：%v", label, row)
		}
		return
	}
	if len(rows) != len(frame.Events) {
		t.Fatalf("%s 事件行数为 %d，实际为 %d", label, len(rows), len(frame.Events))
	}
	for i, event := range frame.Events {
		eventRow := rows[i]
		verdict := event.Verdict
		if walkInt(t, eventRow[8]) != i || event.AsOfIndex != walkInt(t, eventRow[9]) || int(event.Lifecycle) != walkInt(t, eventRow[10]) || int(event.Reason) != walkInt(t, eventRow[11]) || verdict.Key != eventRow[12] || verdict.Version != eventRow[13] || verdict.Spec.Version() != eventRow[14] || verdict.Spec.Profile.ID() != eventRow[15] || int(verdict.Status) != walkInt(t, eventRow[16]) || verdict.Reason != eventRow[17] || verdict.ParentScale != eventRow[18] || verdict.ParentCandidateKey != eventRow[19] || int(verdict.ParentDirection) != walkInt(t, eventRow[20]) || verdict.AvailableAt != walkInt(t, eventRow[21]) {
			t.Fatalf("%s 事件 %d 为 %+v，预期 %v", label, i, event, eventRow[8:22])
		}
		if verdict.AvailableAt > frame.AsOfIndex {
			t.Fatalf("%s 判决使用了未来确认证据：%d > %d", label, verdict.AvailableAt, frame.AsOfIndex)
		}
		for _, leg := range verdict.Legs {
			for _, edge := range leg.Edges {
				if edge.AvailableAt > frame.AsOfIndex || len(edge.Predicates) == 0 {
					t.Fatalf("%s 子边证据时序或谓词无效：%+v", label, edge)
				}
			}
		}
	}
}

// 修正浪族研究按合成场景验证：事件帧时序因果、覆盖率计数自洽、重复与缓存运行一致。
func checkCorrectiveStudyFrameProperties(t *testing.T, scenario string, series *ta.Series, frame ta.ElliottCorrectiveFamilyFrame) {
	t.Helper()
	if frame.Partition == "" {
		t.Fatalf("%s 的事件帧缺少分区", scenario)
	}
	if frame.AsOfIndex < 0 || frame.AsOfIndex >= series.Len() {
		t.Fatalf("%s 的事件帧索引 %d 越界", scenario, frame.AsOfIndex)
	}
	previousAsOf := -1
	for _, group := range frame.Coverage {
		c := group.Coverage
		if c.ParentCandidates < 0 || c.LegsChecked < 0 || c.EdgesGenerated < 0 ||
			c.EdgesRetained < 0 || c.EdgesOmitted < 0 || c.EdgeCap < 0 || c.DecompositionLegsTruncated < 0 {
			t.Fatalf("%s 的覆盖率存在负计数：%+v", scenario, c)
		}
		if c.EdgesRetained+c.EdgesOmitted != c.EdgesGenerated {
			t.Fatalf("%s 的边生成计数 %d 与保留 %d + 省略 %d 不符", scenario,
				c.EdgesGenerated, c.EdgesRetained, c.EdgesOmitted)
		}
	}
	for i, event := range frame.Events {
		if event.AsOfIndex < 0 || event.AsOfIndex > frame.AsOfIndex {
			t.Fatalf("%s 事件 %d 的索引 %d 晚于帧索引 %d", scenario, i, event.AsOfIndex, frame.AsOfIndex)
		}
		if event.Lifecycle > ta.ElliottScaleEnded {
			t.Fatalf("%s 事件 %d 的生命周期枚举非法：%d", scenario, i, event.Lifecycle)
		}
		if event.Reason > ta.ElliottCorrectiveReasonParentInvalidated && event.Reason > ta.ElliottCorrectiveReasonRetired {
			t.Fatalf("%s 事件 %d 的原因枚举非法：%d", scenario, i, event.Reason)
		}
		verdict := event.Verdict
		if verdict.AvailableAt > frame.AsOfIndex {
			t.Fatalf("%s 判决使用了未来确认证据：%d > %d", scenario, verdict.AvailableAt, frame.AsOfIndex)
		}
		for _, leg := range verdict.Legs {
			for _, edge := range leg.Edges {
				if edge.AvailableAt > frame.AsOfIndex || len(edge.Predicates) == 0 {
					t.Fatalf("%s 子边证据时序或谓词无效：%+v", scenario, edge)
				}
			}
		}
		_ = previousAsOf
		previousAsOf = event.AsOfIndex
	}
}

func correctiveStudyRunFrames(t *testing.T, scenario string, study *ta.ElliottCorrectiveFamilyStudy,
	series *ta.Series, replays *ta.ElliottDetectorReplays) (int, []ta.ElliottCorrectiveFamilyFrame) {
	t.Helper()
	frames := []ta.ElliottCorrectiveFamilyFrame{}
	emitted, err := study.Run(series, 0, 89, replays, func(frame ta.ElliottCorrectiveFamilyFrame) {
		frames = append(frames, frame)
	})
	if err != nil {
		t.Fatalf("%s 运行失败：%v", scenario, err)
	}
	if emitted != len(frames) {
		t.Fatalf("%s 发出计数 %d 与回调帧数 %d 不符", scenario, emitted, len(frames))
	}
	for _, frame := range frames {
		checkCorrectiveStudyFrameProperties(t, scenario, series, frame)
	}
	return emitted, frames
}

func TestElliottCorrectiveFamilyStudyProperties(t *testing.T) {
	scenarios := []string{
		"zigzag", "slow-child", "flat-mixed", "expanded", "regular-strict",
		"triangle", "triangle-expanding", "triangle-thrown", "absent-child",
		"wrong-subdivision", "edge-cap-one", "retired-parent", "extra-pair",
		"all-profiles-zigzag", "all-profiles-regular",
	}
	for _, scenario := range scenarios {
		study, series := correctiveStudyScenario(t, scenario)
		emitted, frames := correctiveStudyRunFrames(t, scenario, study, series, ta.ElliottUncachedDetectorReplays())
		if scenario == "edge-cap-one" && emitted == 0 {
			t.Fatalf("%s 应至少产生一帧", scenario)
		}
		_, again := correctiveStudyRunFrames(t, scenario, study, series, ta.ElliottUncachedDetectorReplays())
		if len(again) != len(frames) {
			t.Fatalf("%s 重复运行的帧数不一致", scenario)
		}
		for i := range frames {
			if frames[i].AsOfIndex != again[i].AsOfIndex || len(frames[i].Events) != len(again[i].Events) {
				t.Fatalf("%s 第 %d 帧不可复现", scenario, i)
			}
			for j := range frames[i].Events {
				if frames[i].Events[j].Verdict.Key != again[i].Events[j].Verdict.Key ||
					frames[i].Events[j].Verdict.Status != again[i].Events[j].Verdict.Status ||
					frames[i].Events[j].Lifecycle != again[i].Events[j].Lifecycle {
					t.Fatalf("%s 第 %d 帧事件 %d 不可复现", scenario, i, j)
				}
			}
		}
	}

	// 同一研究的连续两次重复运行应产生相同结果，且重放计数不因复用而丢失。
	repeatStudy, repeatSeries := correctiveStudyScenario(t, "repeat-first")
	firstEmitted, firstFrames := correctiveStudyRunFrames(t, "repeat-first", repeatStudy, repeatSeries, ta.ElliottUncachedDetectorReplays())
	secondEmitted, secondFrames := correctiveStudyRunFrames(t, "repeat-second", repeatStudy, repeatSeries, ta.ElliottUncachedDetectorReplays())
	if firstEmitted != secondEmitted || len(firstFrames) != len(secondFrames) {
		t.Fatalf("重复运行不一致：%d/%d 帧数 %d/%d", firstEmitted, secondEmitted, len(firstFrames), len(secondFrames))
	}

	// 共享重放缓存时第二次运行无需重新计算，且结果与首次一致。
	cacheStudy, cacheSeries := correctiveStudyScenario(t, "cache-first")
	cache, err := ta.NewElliottDetectorReplaysForSeries(cacheSeries, 89)
	if err != nil {
		t.Fatal(err)
	}
	cacheFirstEmitted, cacheFirstFrames := correctiveStudyRunFrames(t, "cache-first", cacheStudy, cacheSeries, cache)
	computedAfterFirst := cache.ComputedCount()
	cacheSecondEmitted, cacheSecondFrames := correctiveStudyRunFrames(t, "cache-second", cacheStudy, cacheSeries, cache)
	if computedAfterFirst <= 0 || cache.ComputedCount() != computedAfterFirst {
		t.Fatalf("缓存运行的计算计数异常：%d -> %d", computedAfterFirst, cache.ComputedCount())
	}
	if cacheFirstEmitted != cacheSecondEmitted || len(cacheFirstFrames) != len(cacheSecondFrames) {
		t.Fatalf("缓存重复运行不一致：%d/%d 帧数 %d/%d", cacheFirstEmitted, cacheSecondEmitted, len(cacheFirstFrames), len(cacheSecondFrames))
	}
	for i := range cacheFirstFrames {
		if cacheFirstFrames[i].AsOfIndex != cacheSecondFrames[i].AsOfIndex || len(cacheFirstFrames[i].Events) != len(cacheSecondFrames[i].Events) {
			t.Fatalf("缓存运行第 %d 帧不一致", i)
		}
	}
}

func TestElliottCorrectiveFamilyStudyDeclarationsAndAdvance(t *testing.T) {
	if got := ta.ElliottCorrectiveGroupID(ta.ElliottCorrectiveZigzagProfile); got != "corrective-3>motive-5,corrective-3,motive-5" {
		t.Fatalf("zigzag 组身份为 %s", got)
	}
	if got := ta.ElliottCorrectiveGroupID(ta.ElliottCorrectiveRegularFlatProfile); got != "corrective-3>corrective-3,corrective-3,motive-5" {
		t.Fatalf("普通平盘组身份为 %s", got)
	}
	if got := ta.ElliottCorrectiveGroupID(ta.ElliottCorrectiveContractingTriangleProfile); got != "motive-5>corrective-3,corrective-3,corrective-3,corrective-3,corrective-3" {
		t.Fatalf("收敛三角组身份为 %s", got)
	}
	allStudy, _ := correctiveStudyScenario(t, "all-profiles-zigzag")
	groups := allStudy.Groups()
	wantIDs := []string{"corrective-3>corrective-3,corrective-3,motive-5", "corrective-3>motive-5,corrective-3,motive-5", "motive-5>corrective-3,corrective-3,corrective-3,corrective-3,corrective-3"}
	if len(groups) != len(wantIDs) {
		t.Fatalf("提取组数量为 %d，预期 %d", len(groups), len(wantIDs))
	}
	for i, id := range wantIDs {
		if groups[i].ID != id {
			t.Fatalf("提取组 %d 为 %s，预期 %s", i, groups[i].ID, id)
		}
	}
	if len(groups[0].Specs) != 2 || groups[0].Specs[0].Profile != ta.ElliottCorrectiveRegularFlatProfile || groups[0].Specs[1].Profile != ta.ElliottCorrectiveExpandedFlatProfile {
		t.Fatal("同签名配置未按声明顺序归组")
	}

	inputs := correctiveStudyInputs(t, correctiveStudyZigzagParent, 1, correctiveStudyZigzagChild, 1)
	policy := ta.DefaultElliottScalePolicy()
	rules := []ta.ElliottRelationshipRule{scaleStudyPassRule{id: "synthetic-pass"}}
	specs := []ta.ElliottCorrectiveSpec{correctiveDefaultSpec(t, ta.ElliottCorrectiveZigzagProfile)}
	partitions := scaleStudyPartitions(t)
	if _, err := ta.NewElliottCorrectiveFamilyStudy(inputs, policy.WithInterior(ta.ElliottScaleAllowSkipped), rules, extractorReferenceIdentity{}, partitions, specs, 8); err == nil || !strings.Contains(err.Error(), "contiguous") {
		t.Fatal("允许跳过的策略应被连续细分约束拒绝")
	}
	if _, err := ta.NewElliottCorrectiveFamilyStudy(inputs, policy, rules, extractorReferenceIdentity{}, partitions, nil, 8); err == nil {
		t.Fatal("空配置集合应被拒绝")
	}
	if _, err := ta.NewElliottCorrectiveFamilyStudy(inputs, policy, rules, extractorReferenceIdentity{}, partitions, []ta.ElliottCorrectiveSpec{specs[0], specs[0]}, 8); err == nil {
		t.Fatal("重复配置应被拒绝")
	}
	if _, err := ta.NewElliottCorrectiveFamilyStudy(inputs, policy, rules, extractorReferenceIdentity{}, partitions, specs, 0); err == nil {
		t.Fatal("非正组合上限应被拒绝")
	}
	if _, err := ta.NewElliottCorrectiveFamilyStudy(inputs, policy, []ta.ElliottRelationshipRule{nil}, extractorReferenceIdentity{}, partitions, specs, 8); err == nil {
		t.Fatal("空规则应被拒绝")
	}
	if _, err := ta.NewElliottCorrectiveFamilyStudy(inputs, policy, rules, nil, partitions, specs, 8); err == nil {
		t.Fatal("缺少身份提供器应被拒绝")
	}

	study := correctiveStudyBuild(t, inputs, policy, specs)
	series := scaleStudySeries(t, 90)
	if emitted, err := study.Run(series, 5, 4, ta.ElliottUncachedDetectorReplays(), func(ta.ElliottCorrectiveFamilyFrame) {}); err != nil || emitted != 0 {
		t.Fatalf("反向范围应返回零帧：%d/%v", emitted, err)
	}
	if _, err := study.Run(nil, 0, 1, ta.ElliottUncachedDetectorReplays(), func(ta.ElliottCorrectiveFamilyFrame) {}); err == nil {
		t.Fatal("空行情应报错")
	}
	if _, err := study.Run(series, 0, 1, nil, func(ta.ElliottCorrectiveFamilyFrame) {}); err == nil {
		t.Fatal("空重放缓存应报错")
	}
	if _, err := study.Run(series, 0, 1, ta.ElliottUncachedDetectorReplays(), nil); err == nil {
		t.Fatal("空帧接收函数应报错")
	}

	parent := correctiveABCParent(t, false, 200, 150, 170, 120, ta.ElliottWaveBearish)
	verdict, err := ta.EvaluateElliottCorrectiveFamily(specs[0], "parent", parent, correctiveSupportedEdges(t, parent, "parent", parent.Key, 1, 1, 1), true, 8)
	if err != nil {
		t.Fatal(err)
	}
	otherGrammar := ta.AdvanceElliottCorrectiveFamilyVerdicts(40, map[string]ta.ElliottCorrectiveVerdict{verdict.Key: verdict}, map[string]ta.ElliottCorrectiveVerdict{}, map[string]bool{ta.ElliottCorrectiveInvalidationKey(ta.ElliottMotive5Grammar, "parent"): true})
	if len(otherGrammar) != 1 || otherGrammar[0].Reason != ta.ElliottCorrectiveReasonRetired || otherGrammar[0].Lifecycle != ta.ElliottScaleEnded {
		t.Fatalf("其他父语法失效不应改变退役原因：%+v", otherGrammar)
	}
	ownGrammar := ta.AdvanceElliottCorrectiveFamilyVerdicts(40, map[string]ta.ElliottCorrectiveVerdict{verdict.Key: verdict}, map[string]ta.ElliottCorrectiveVerdict{}, map[string]bool{ta.ElliottCorrectiveInvalidationKey(ta.ElliottCorrective3Grammar, "parent"): true})
	if len(ownGrammar) != 1 || ownGrammar[0].Reason != ta.ElliottCorrectiveReasonParentInvalidated {
		t.Fatalf("同父语法失效应标记为父级无效：%+v", ownGrammar)
	}
}
