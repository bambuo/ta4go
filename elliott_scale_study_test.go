package ta_test

import (
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/biuware/ta4go"
)

type scaleStudyFailRule struct{ id string }

func (r scaleStudyFailRule) ID() string { return r.id }
func (r scaleStudyFailRule) Evaluate(ta.ElliottTopologyCandidate) ta.ElliottRuleEvidence {
	return ta.ElliottRuleEvidenceFail(r.id, []string{"synthetic"}, "synthetic fail")
}
func (r scaleStudyFailRule) EvaluateOnSeries(ta.ElliottTopologyCandidate, *ta.Series) ta.ElliottRuleEvidence {
	return ta.ElliottRuleEvidenceFail(r.id, []string{"synthetic"}, "synthetic fail")
}

type scaleStudyPassRule struct{ id string }

func (r scaleStudyPassRule) ID() string { return r.id }
func (r scaleStudyPassRule) Evaluate(ta.ElliottTopologyCandidate) ta.ElliottRuleEvidence {
	return ta.ElliottRuleEvidencePass(r.id, []string{"synthetic"}, "synthetic pass")
}
func (r scaleStudyPassRule) EvaluateOnSeries(ta.ElliottTopologyCandidate, *ta.Series) ta.ElliottRuleEvidence {
	return ta.ElliottRuleEvidencePass(r.id, []string{"synthetic"}, "synthetic pass")
}

func scaleStudyPartitions(t *testing.T) ta.ElliottStudyPartitions {
	t.Helper()
	partitions, err := ta.NewElliottStudyPartitions([]ta.ElliottStudyPartition{{
		Name: "calibration", Start: time.Date(2018, 1, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2018, 12, 31, 0, 0, 0, 0, time.UTC),
	}}, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	return partitions
}

func scaleStudySeriesFrom(t *testing.T, start time.Time, count int) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, count)
	for i := range bars {
		bars[i] = ta.Bar{
			Period: 24 * time.Hour, End: start.AddDate(0, 0, i+1),
			Open: parse(t, "100.0"), High: parse(t, "101.0"), Low: parse(t, "99.0"),
			Close: parse(t, "100.0"), Volume: parse(t, "1.0"), Amount: parse(t, "100.0"), Trades: 1,
		}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func scaleStudySeries(t *testing.T, count int) *ta.Series {
	t.Helper()
	return scaleStudySeriesFrom(t, time.Date(2018, 1, 1, 0, 0, 0, 0, time.UTC), count)
}

func scaleStudyVisibleAfter(points []extractorRefPoint, asOf int, lag func(extractorRefPoint) int) []extractorRefPoint {
	visible := []extractorRefPoint{}
	for _, point := range points {
		if point.index+lag(point) <= asOf {
			visible = append(visible, point)
		}
	}
	return visible
}

func scaleStudyFactory(t *testing.T, visible func(asOf int) []extractorRefPoint) *ta.ElliottSwingDetectorFactory {
	t.Helper()
	create := func() ta.ElliottSwingDetector {
		return ta.ElliottSwingDetectorFunc(func(series *ta.Series, asOf int, _ ta.ElliottDegree) ta.ElliottSwingDetectorResult {
			pivots := []ta.SwingPivot{}
			for _, point := range visible(asOf) {
				if point.index <= series.Len()-1 {
					pivotType := ta.PivotLow
					if point.high {
						pivotType = ta.PivotHigh
					}
					pivots = append(pivots, ta.SwingPivot{Index: point.index, Price: parse(t, point.price), Type: pivotType})
				}
			}
			return ta.ElliottSwingDetectorResult{Pivots: pivots, Swings: []ta.ElliottSwing{}}
		})
	}
	factory, err := ta.NewElliottSwingDetectorFactory(create)
	if err != nil {
		t.Fatal(err)
	}
	return factory
}

func scaleStudyConstantInput(t *testing.T, name string, points []extractorRefPoint, lag int) ta.ElliottScaleInput {
	t.Helper()
	return ta.ElliottScaleInput{Name: name, Detector: scaleStudyFactory(t, func(asOf int) []extractorRefPoint {
		return scaleStudyVisibleAfter(points, asOf, func(extractorRefPoint) int { return lag })
	})}
}

func scaleStudyInputFunc(t *testing.T, name string, visible func(asOf int) []extractorRefPoint) ta.ElliottScaleInput {
	t.Helper()
	return ta.ElliottScaleInput{Name: name, Detector: scaleStudyFactory(t, visible)}
}

func scaleStudyWithPoints(points []extractorRefPoint, extras ...extractorRefPoint) []extractorRefPoint {
	result := append(cloneScaleStudyPoints(points), extras...)
	sort.Slice(result, func(i, j int) bool { return result[i].index < result[j].index })
	return result
}

func cloneScaleStudyPoints[T any](values []T) []T {
	return append([]T(nil), values...)
}

func scaleStudyScenario(t *testing.T, scenario string) (*ta.ElliottScaleStudy, *ta.Series, int, int) {
	t.Helper()
	policy := ta.DefaultElliottScalePolicy()
	rules := []ta.ElliottRelationshipRule{scaleStudyPassRule{id: "synthetic-pass"}}
	var inputs []ta.ElliottScaleInput
	bars, end := 60, 59
	coarse := scaleStudyConstantInput(t, "coarse", extractorRefParentPoints, 2)
	fine := scaleStudyConstantInput(t, "fine", extractorRefChildPoints, 1)
	switch scenario {
	case "nested", "replay-cache-first":
	case "nested-end55":
		end = 55
	case "nested-series56":
		bars, end = 56, 55
	case "slow-child":
		fine = scaleStudyInputFunc(t, "fine", func(asOf int) []extractorRefPoint {
			return scaleStudyVisibleAfter(extractorRefChildPoints, asOf, func(point extractorRefPoint) int {
				if point.index == 50 {
					return 6
				}
				return 1
			})
		})
	case "shifted-child":
		points := extractorRefReplacePoint(extractorRefChildPoints, 10, extractorRefPoint{9, "119.0", true})
		fine = scaleStudyConstantInput(t, "fine", points, 1)
	case "wrong-price":
		points := extractorRefReplacePoint(extractorRefChildPoints, 30, extractorRefPoint{30, "149.0", true})
		fine = scaleStudyConstantInput(t, "fine", points, 1)
	case "crowded-contiguous", "crowded-skipped", "bounded-one", "starved":
		points := scaleStudyWithPoints(extractorRefChildPoints, extractorRefPoint{4, "110.0", true}, extractorRefPoint{5, "105.0", false})
		fine = scaleStudyConstantInput(t, "fine", points, 1)
		if scenario != "crowded-contiguous" {
			policy = policy.WithInterior(ta.ElliottScaleAllowSkipped)
		}
		if scenario == "bounded-one" {
			policy = policy.WithDecompositionBounds(1, 20000)
		} else if scenario == "starved" {
			policy = policy.WithDecompositionBounds(8, 1)
		}
	case "delayed-witness":
		points := extractorRefReplacePoint(extractorRefChildPoints, 30, extractorRefPoint{30, "149.0", true})
		fine = scaleStudyInputFunc(t, "fine", func(asOf int) []extractorRefPoint {
			return scaleStudyVisibleAfter(points, asOf, func(point extractorRefPoint) int {
				if point.index == 30 {
					return 25
				}
				return 1
			})
		})
	case "failing-rule":
		rules = []ta.ElliottRelationshipRule{scaleStudyFailRule{id: "synthetic-fail"}}
	case "absent-parent":
		absent := extractorRefWithoutPoint(extractorRefParentPoints, 50)
		coarse = scaleStudyInputFunc(t, "coarse", func(asOf int) []extractorRefPoint {
			points := extractorRefParentPoints
			if asOf >= 56 {
				points = absent
			}
			return scaleStudyVisibleAfter(points, asOf, func(extractorRefPoint) int { return 2 })
		})
	case "revised-parent":
		revised := extractorRefReplacePoint(extractorRefParentPoints, 50, extractorRefPoint{53, "175.0", true})
		coarse = scaleStudyInputFunc(t, "coarse", func(asOf int) []extractorRefPoint {
			points := extractorRefParentPoints
			if asOf >= 56 {
				points = revised
			}
			return scaleStudyVisibleAfter(points, asOf, func(extractorRefPoint) int { return 2 })
		})
	case "withdrawn-child":
		repriced := extractorRefReplacePoint(extractorRefChildPoints, 50, extractorRefPoint{50, "168.0", true})
		fine = scaleStudyInputFunc(t, "fine", func(asOf int) []extractorRefPoint {
			points := extractorRefChildPoints
			if asOf >= 58 {
				points = repriced
			}
			return scaleStudyVisibleAfter(points, asOf, func(extractorRefPoint) int { return 1 })
		})
	case "edge-cap-three":
		policy = policy.WithEdgeCap(3)
	case "three-scales":
		middle := scaleStudyWithPoints(extractorRefParentPoints,
			extractorRefPoint{2, "108.0", true}, extractorRefPoint{3, "104.0", false},
			extractorRefPoint{7, "116.0", true}, extractorRefPoint{8, "112.0", false})
		inputs = []ta.ElliottScaleInput{coarse, scaleStudyConstantInput(t, "middle", middle, 1), fine}
		policy = policy.WithEdgeCap(4)
	case "empty-parent":
		coarse = scaleStudyConstantInput(t, "coarse", []extractorRefPoint{}, 2)
	default:
		t.Fatalf("未知量表研究基准场景：%s", scenario)
	}
	if inputs == nil {
		inputs = []ta.ElliottScaleInput{coarse, fine}
	}
	study, err := ta.NewElliottScaleStudy(inputs, policy, rules, extractorReferenceIdentity{}, scaleStudyPartitions(t))
	if err != nil {
		t.Fatal(err)
	}
	return study, scaleStudySeries(t, bars), 0, end
}

func scaleStudyCheckEdge(t *testing.T, scenario string, asOf int, edge ta.ElliottScaleEdge, expectedPairs map[string]bool) {
	t.Helper()
	if edge.Key == "" || edge.Version == "" || edge.ParentScale == "" || edge.ChildScale == "" || edge.ParentCandidateKey == "" || edge.ParentVersion == "" {
		t.Fatalf("%s 边缺少必要标识：%+v", scenario, edge)
	}
	if edge.ParentScale == edge.ChildScale || !expectedPairs[edge.ParentScale+"|"+edge.ChildScale] {
		t.Fatalf("%s 边跨越了非相邻量表：%s -> %s", scenario, edge.ParentScale, edge.ChildScale)
	}
	if edge.ParentGrammar > ta.ElliottCycle53Grammar || edge.ParentDirection > ta.ElliottWaveBearish || edge.State > ta.ElliottScaleNotNested {
		t.Fatalf("%s 边的枚举越界：语法 %d 方向 %d 状态 %d", scenario, edge.ParentGrammar, edge.ParentDirection, edge.State)
	}
	if edge.ParentLeg < 0 || edge.ParentLeg >= edge.ParentGrammar.LegCount() {
		t.Fatalf("%s 边父级腿索引越界：%d（语法 %d）", scenario, edge.ParentLeg, edge.ParentGrammar)
	}
	if edge.ChildGrammar != nil && *edge.ChildGrammar > ta.ElliottCycle53Grammar {
		t.Fatalf("%s 边子语法越界：%d", scenario, *edge.ChildGrammar)
	}
	if edge.AvailableAt < 0 || edge.AvailableAt > asOf {
		t.Fatalf("%s 边使用了未来确认证据：%d > %d", scenario, edge.AvailableAt, asOf)
	}
	if edge.ParentStart.PivotIndex < 0 || edge.ParentStart.PivotIndex > edge.ParentEnd.PivotIndex || edge.ParentEnd.PivotIndex > asOf {
		t.Fatalf("%s 边父端点索引无效：%d..%d（asOf %d）", scenario, edge.ParentStart.PivotIndex, edge.ParentEnd.PivotIndex, asOf)
	}
	if edge.ParentStart.ConfirmationIndex > asOf || edge.ParentEnd.ConfirmationIndex > asOf {
		t.Fatalf("%s 边父端点尚未确认：%d/%d > %d", scenario, edge.ParentStart.ConfirmationIndex, edge.ParentEnd.ConfirmationIndex, asOf)
	}
	if len(edge.Predicates) == 0 {
		t.Fatalf("%s 边缺少谓词证据", scenario)
	}
	hasStartAnchor, hasEndAnchor := false, false
	for _, predicate := range edge.Predicates {
		if predicate.ID == "" || predicate.State > ta.ElliottEvidenceNotApplicable {
			t.Fatalf("%s 边谓词枚举无效：%+v", scenario, predicate)
		}
		hasStartAnchor = hasStartAnchor || predicate.ID == "start-anchor"
		hasEndAnchor = hasEndAnchor || predicate.ID == "end-anchor"
	}
	if !hasStartAnchor || !hasEndAnchor {
		t.Fatalf("%s 边缺少端点锚谓词：%+v", scenario, edge.Predicates)
	}
	if edge.ChildPivotCount < 0 || len(edge.ChildPivots) != min(edge.ChildPivotCount, ta.ElliottScaleMaxStoredChildPivots) {
		t.Fatalf("%s 边子枢轴计数 %d 与存储 %d 不符", scenario, edge.ChildPivotCount, len(edge.ChildPivots))
	}
	previousIndex := -1
	for _, pivot := range edge.ChildPivots {
		if pivot.PivotIndex <= previousIndex || pivot.PivotIndex < 0 || pivot.PivotIndex > asOf {
			t.Fatalf("%s 边子枢轴索引未严格递增或越界：%d（前一 %d，asOf %d）", scenario, pivot.PivotIndex, previousIndex, asOf)
		}
		if pivot.Type != ta.PivotHigh && pivot.Type != ta.PivotLow {
			t.Fatalf("%s 边子枢轴类型无效：%d", scenario, pivot.Type)
		}
		previousIndex = pivot.PivotIndex
	}
}

func scaleStudyRunAndCheck(t *testing.T, scenario string, study *ta.ElliottScaleStudy, series *ta.Series, start, end int, replays *ta.ElliottDetectorReplays) (int, []ta.ElliottScaleFrame) {
	t.Helper()
	frames := []ta.ElliottScaleFrame{}
	emitted, err := study.RunWithReplays(series, start, end, replays, func(frame ta.ElliottScaleFrame) {
		frames = append(frames, frame)
	})
	if err != nil {
		t.Fatalf("%s 运行失败：%v", scenario, err)
	}
	if emitted != len(frames) {
		t.Fatalf("%s 发出计数 %d 与回调帧数 %d 不符", scenario, emitted, len(frames))
	}
	if len(frames) > end-start+1 {
		t.Fatalf("%s 帧数 %d 超过索引范围 %d..%d", scenario, len(frames), start, end)
	}
	expectedPairs := map[string]bool{"coarse|fine": true}
	if scenario == "three-scales" {
		expectedPairs = map[string]bool{"coarse|middle": true, "middle|fine": true}
	}
	active := map[string]ta.ElliottScaleEdge{}
	previousIndex := start - 1
	var previousCoverage *ta.ElliottScaleCoverage
	conflictingChildEdges := 0
	for _, frame := range frames {
		if frame.Partition != "calibration" {
			t.Fatalf("%s 帧分区为 %q，预期为校准分区", scenario, frame.Partition)
		}
		if frame.AsOfIndex < start || frame.AsOfIndex > end || frame.AsOfIndex >= series.Len() {
			t.Fatalf("%s 帧索引 %d 越界（%d..%d，行情 %d）", scenario, frame.AsOfIndex, start, end, series.Len())
		}
		if frame.AsOfIndex <= previousIndex {
			t.Fatalf("%s 帧索引未严格递增：%d <= %d", scenario, frame.AsOfIndex, previousIndex)
		}
		previousIndex = frame.AsOfIndex
		if !frame.AsOfTime.Equal(series.Bar(frame.AsOfIndex).End) {
			t.Fatalf("%s 帧时间 %s 与行情 K 线 %s 不符", scenario, frame.AsOfTime, series.Bar(frame.AsOfIndex).End)
		}
		coverage := frame.Coverage
		if coverage.ParentCandidates < 0 || coverage.LegsChecked < 0 || coverage.EdgesGenerated < 0 ||
			coverage.EdgesRetained < 0 || coverage.EdgesOmitted < 0 || coverage.EdgeCap < 1 ||
			coverage.DecompositionLegsTruncated < 0 {
			t.Fatalf("%s 帧 %d 覆盖率存在越界计数：%+v", scenario, frame.AsOfIndex, coverage)
		}
		if coverage.EdgesRetained+coverage.EdgesOmitted != coverage.EdgesGenerated {
			t.Fatalf("%s 帧 %d 边计数不守恒：保留 %d + 省略 %d != 生成 %d", scenario, frame.AsOfIndex,
				coverage.EdgesRetained, coverage.EdgesOmitted, coverage.EdgesGenerated)
		}
		if coverage.EdgesRetained > coverage.EdgeCap || coverage.EdgesRetained > coverage.EdgesGenerated {
			t.Fatalf("%s 帧 %d 保留边 %d 超过上限 %d 或生成数 %d", scenario, frame.AsOfIndex,
				coverage.EdgesRetained, coverage.EdgeCap, coverage.EdgesGenerated)
		}
		if coverage.DecompositionLegsTruncated > coverage.LegsChecked {
			t.Fatalf("%s 帧 %d 截断腿 %d 超过检查腿 %d", scenario, frame.AsOfIndex,
				coverage.DecompositionLegsTruncated, coverage.LegsChecked)
		}
		if scenario == "edge-cap-three" && coverage.EdgeCap != 3 {
			t.Fatalf("%s 帧 %d 边上限为 %d，预期 3", scenario, frame.AsOfIndex, coverage.EdgeCap)
		}
		if len(frame.Events) == 0 && previousCoverage != nil && coverage == *previousCoverage {
			t.Fatalf("%s 帧 %d 无事件且覆盖未变化，不应发出", scenario, frame.AsOfIndex)
		}
		seenKeys := map[string]bool{}
		seenActive := false
		lastEndedKey, lastActiveKey := "", ""
		for _, event := range frame.Events {
			if event.AsOfIndex != frame.AsOfIndex {
				t.Fatalf("%s 事件索引 %d 与帧索引 %d 不符", scenario, event.AsOfIndex, frame.AsOfIndex)
			}
			if event.Lifecycle > ta.ElliottScaleEnded || event.Reason > ta.ElliottScaleCapRetired {
				t.Fatalf("%s 事件枚举越界：生命周期 %d 原因 %d", scenario, event.Lifecycle, event.Reason)
			}
			if seenKeys[event.Edge.Key] {
				t.Fatalf("%s 帧 %d 重复事件键 %s", scenario, frame.AsOfIndex, event.Edge.Key)
			}
			seenKeys[event.Edge.Key] = true
			scaleStudyCheckEdge(t, scenario, frame.AsOfIndex, event.Edge, expectedPairs)
			switch event.Lifecycle {
			case ta.ElliottScaleEnded:
				if event.Reason == ta.ElliottScaleObserved || event.Reason == ta.ElliottScaleRevised {
					t.Fatalf("%s 结束事件原因无效：%d", scenario, event.Reason)
				}
				if seenActive {
					t.Fatalf("%s 帧 %d 结束事件排在活跃事件之后", scenario, frame.AsOfIndex)
				}
				if lastEndedKey != "" && event.Edge.Key <= lastEndedKey {
					t.Fatalf("%s 帧 %d 结束事件未按键排序", scenario, frame.AsOfIndex)
				}
				lastEndedKey = event.Edge.Key
				previous, exists := active[event.Edge.Key]
				if !exists {
					t.Fatalf("%s 帧 %d 结束了未活跃的边 %s", scenario, frame.AsOfIndex, event.Edge.Key)
				}
				if previous.Version != event.Edge.Version {
					t.Fatalf("%s 帧 %d 结束事件版本与活跃边不符", scenario, frame.AsOfIndex)
				}
				delete(active, event.Edge.Key)
			case ta.ElliottScaleActive:
				if event.Reason != ta.ElliottScaleObserved && event.Reason != ta.ElliottScaleRevised {
					t.Fatalf("%s 活跃事件原因无效：%d", scenario, event.Reason)
				}
				seenActive = true
				if lastActiveKey != "" && event.Edge.Key <= lastActiveKey {
					t.Fatalf("%s 帧 %d 活跃事件未按键排序", scenario, frame.AsOfIndex)
				}
				lastActiveKey = event.Edge.Key
				previous, exists := active[event.Edge.Key]
				if event.Reason == ta.ElliottScaleObserved {
					if exists {
						t.Fatalf("%s 帧 %d 重复观察已活跃边 %s", scenario, frame.AsOfIndex, event.Edge.Key)
					}
				} else if !exists || previous.Version == event.Edge.Version {
					t.Fatalf("%s 帧 %d 修订事件与活跃边不符", scenario, frame.AsOfIndex)
				}
				active[event.Edge.Key] = event.Edge
			default:
				t.Fatalf("%s 事件生命周期未知：%d", scenario, event.Lifecycle)
			}
			if scenario == "failing-rule" && event.Edge.ChildCandidateKey != "" {
				conflictingChildEdges++
				if event.Edge.State != ta.ElliottScaleConflictingEvidence {
					t.Fatalf("%s 失败规则应使细分边冲突，实际状态 %d", scenario, event.Edge.State)
				}
			}
		}
		copied := coverage
		previousCoverage = &copied
	}
	if scenario == "failing-rule" && conflictingChildEdges == 0 {
		t.Fatal("failing-rule 场景未产生带子候选的关系边")
	}
	return emitted, frames
}

// 量表研究按合成行情验证：重复与重建结果一致、帧与事件有序、计数守恒且有界、错误路径可控。
func TestElliottScaleStudyProperties(t *testing.T) {
	scenarios := []string{
		"nested", "nested-end55", "nested-series56", "slow-child", "shifted-child",
		"wrong-price", "crowded-contiguous", "crowded-skipped", "bounded-one", "starved",
		"delayed-witness", "failing-rule", "absent-parent", "revised-parent", "withdrawn-child",
		"edge-cap-three", "three-scales", "empty-parent",
	}
	for _, scenario := range scenarios {
		study, series, start, end := scaleStudyScenario(t, scenario)
		emitted, frames := scaleStudyRunAndCheck(t, scenario, study, series, start, end, ta.ElliottUncachedDetectorReplays())
		if scenario == "empty-parent" {
			if emitted != 0 || len(frames) != 0 {
				t.Fatalf("空父级场景应发出零帧，实际 %d/%d", emitted, len(frames))
			}
		} else if emitted == 0 {
			t.Fatalf("%s 应至少发出一个观测帧", scenario)
		}
		_, repeated := scaleStudyRunAndCheck(t, scenario, study, series, start, end, ta.ElliottUncachedDetectorReplays())
		if !reflect.DeepEqual(frames, repeated) {
			t.Fatalf("%s 同一研究重复运行结果不一致", scenario)
		}
		rebuilt, rebuiltSeries, rebuiltStart, rebuiltEnd := scaleStudyScenario(t, scenario)
		rebuiltEmitted, rebuiltFrames := scaleStudyRunAndCheck(t, scenario, rebuilt, rebuiltSeries, rebuiltStart, rebuiltEnd, ta.ElliottUncachedDetectorReplays())
		if rebuiltEmitted != emitted || !reflect.DeepEqual(frames, rebuiltFrames) {
			t.Fatalf("%s 重建研究运行结果不一致：%d/%d 帧 %d/%d", scenario, emitted, rebuiltEmitted, len(frames), len(rebuiltFrames))
		}
	}

	study, series, start, end := scaleStudyScenario(t, "replay-cache-first")
	cache, err := ta.NewElliottDetectorReplaysForSeries(series, end)
	if err != nil {
		t.Fatal(err)
	}
	firstEmitted, firstFrames := scaleStudyRunAndCheck(t, "replay-cache-first", study, series, start, end, cache)
	if firstEmitted == 0 {
		t.Fatal("缓存场景应至少发出一个观测帧")
	}
	if cache.ComputedCount() != 2 {
		t.Fatalf("首次缓存运行应计算 2 个检测器重放，实际 %d", cache.ComputedCount())
	}
	secondEmitted, secondFrames := scaleStudyRunAndCheck(t, "replay-cache-first", study, series, start, end, cache)
	if cache.ComputedCount() != 2 {
		t.Fatalf("复用缓存不应增加计算次数，实际 %d", cache.ComputedCount())
	}
	if secondEmitted != firstEmitted || !reflect.DeepEqual(firstFrames, secondFrames) {
		t.Fatal("共享缓存的两次运行结果不一致")
	}
	uncachedStudy, uncachedSeries, uncachedStart, uncachedEnd := scaleStudyScenario(t, "replay-cache-first")
	uncachedEmitted, uncachedFrames := scaleStudyRunAndCheck(t, "replay-cache-first", uncachedStudy, uncachedSeries, uncachedStart, uncachedEnd, ta.ElliottUncachedDetectorReplays())
	if uncachedEmitted != firstEmitted || !reflect.DeepEqual(firstFrames, uncachedFrames) {
		t.Fatal("缓存运行与非缓存运行结果不一致")
	}
	if _, err := cache.Replay(series, nil, end); err == nil {
		t.Fatal("空工厂应被缓存重放拒绝")
	}
	if _, err := ta.NewElliottSwingDetectorFactory(nil); err == nil {
		t.Fatal("空创建函数应被拒绝")
	}
	if _, err := ta.NewElliottDetectorReplaysForSeries(nil, end); err == nil {
		t.Fatal("空行情应被重放缓存拒绝")
	}

	coarse := scaleStudyConstantInput(t, "coarse", extractorRefParentPoints, 2)
	fine := scaleStudyConstantInput(t, "fine", extractorRefChildPoints, 1)
	policy := ta.DefaultElliottScalePolicy()
	validRules := []ta.ElliottRelationshipRule{scaleStudyPassRule{id: "synthetic-pass"}}
	partitions := scaleStudyPartitions(t)
	inputs := []ta.ElliottScaleInput{coarse, fine}
	rules := []ta.ElliottRelationshipRule{scaleStudyPassRule{id: "synthetic-pass"}}
	isolated, err := ta.NewElliottScaleStudy(inputs, policy, rules, extractorReferenceIdentity{}, partitions)
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := ta.NewElliottScaleStudy([]ta.ElliottScaleInput{coarse, fine}, policy, validRules, extractorReferenceIdentity{}, scaleStudyPartitions(t))
	if err != nil {
		t.Fatal(err)
	}
	isolationSeries := scaleStudySeries(t, 60)
	inputs[0] = ta.ElliottScaleInput{}
	rules[0] = nil
	partitions.Entries[0].Name = "mutated"
	isolatedEmitted, isolatedFrames := scaleStudyRunAndCheck(t, "isolated", isolated, isolationSeries, 0, 59, ta.ElliottUncachedDetectorReplays())
	baselineEmitted, baselineFrames := scaleStudyRunAndCheck(t, "baseline", baseline, isolationSeries, 0, 59, ta.ElliottUncachedDetectorReplays())
	if isolatedEmitted != baselineEmitted || !reflect.DeepEqual(isolatedFrames, baselineFrames) {
		t.Fatal("构造后修改调用方切片仍影响了研究结果")
	}

	if emitted, err := baseline.Run(isolationSeries, 5, 4, func(ta.ElliottScaleFrame) {}); err != nil || emitted != 0 {
		t.Fatalf("反向范围应返回零帧：%d/%v", emitted, err)
	}
	if _, err := baseline.Run(nil, 0, 1, func(ta.ElliottScaleFrame) {}); err == nil {
		t.Fatal("空行情应报错")
	}
	if _, err := baseline.Run(isolationSeries, 0, 1, nil); err == nil {
		t.Fatal("空接收函数应报错")
	}
	if _, err := baseline.RunWithReplays(isolationSeries, 0, 1, nil, func(ta.ElliottScaleFrame) {}); err == nil {
		t.Fatal("空重放缓存应报错")
	}

	invalidInputs := [][]ta.ElliottScaleInput{
		{coarse},
		{coarse, {Name: "fine"}},
		{coarse, {Name: "  ", Detector: fine.Detector}},
		{coarse, {Name: "coarse", Detector: fine.Detector}},
	}
	for i, invalid := range invalidInputs {
		if _, err := ta.NewElliottScaleStudy(invalid, policy, validRules, extractorReferenceIdentity{}, scaleStudyPartitions(t)); err == nil {
			t.Fatalf("非法量表声明 %d 应被拒绝", i)
		}
	}
	if _, err := ta.NewElliottScaleStudy([]ta.ElliottScaleInput{coarse, fine}, policy, validRules, nil, scaleStudyPartitions(t)); err == nil {
		t.Fatal("缺少候选身份提供器应被拒绝")
	}
	if _, err := ta.NewElliottScaleStudy([]ta.ElliottScaleInput{coarse, fine}, policy, []ta.ElliottRelationshipRule{nil}, extractorReferenceIdentity{}, scaleStudyPartitions(t)); err == nil {
		t.Fatal("空子规则应被拒绝")
	}
	if _, err := ta.NewElliottScaleStudy([]ta.ElliottScaleInput{coarse, fine}, ta.ElliottScalePolicy{}, validRules, extractorReferenceIdentity{}, scaleStudyPartitions(t)); err == nil {
		t.Fatal("无效策略应被拒绝")
	}
}

func TestElliottStudyPartitions(t *testing.T) {
	defaults := ta.DefaultElliottStudyPartitions()
	if err := defaults.AssertCalibrationConfiguration(); err != nil {
		t.Fatal(err)
	}
	calibration, err := defaults.Calibration()
	if err != nil || !calibration.Contains(time.Date(2019, 12, 31, 15, 30, 0, 0, time.UTC)) || calibration.Contains(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("默认校准分区边界错误：%+v/%v", calibration, err)
	}
	if _, err := defaults.Validation(); err != nil {
		t.Fatal(err)
	}
	if _, err := defaults.Holdout(); err != nil {
		t.Fatal(err)
	}
	forbidden := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := defaults.AssertCalibrationDateAllowed(forbidden.AddDate(0, 0, -1)); err != nil {
		t.Fatal(err)
	}
	if err := defaults.AssertCalibrationDateAllowed(forbidden); err != nil {
		t.Fatal("非校准分区日期不应被校准保护拒绝", err)
	}
	if _, err := ta.NewElliottStudyPartitions(nil, forbidden); err == nil {
		t.Fatal("空分区集合应被拒绝")
	}
	if _, err := ta.NewElliottStudyPartitions([]ta.ElliottStudyPartition{{Name: "a", Start: forbidden, End: forbidden}}, time.Time{}); err == nil {
		t.Fatal("空禁止日期应被拒绝")
	}
	if _, err := ta.NewElliottStudyPartitions([]ta.ElliottStudyPartition{{Name: "a", Start: forbidden, End: forbidden}, {Name: "a", Start: forbidden.AddDate(0, 0, 1), End: forbidden.AddDate(0, 0, 1)}}, forbidden); err == nil {
		t.Fatal("重复分区名应被拒绝")
	}
	if _, err := ta.NewElliottStudyPartitions([]ta.ElliottStudyPartition{{Name: "a", Start: forbidden, End: forbidden.AddDate(0, 0, 2)}, {Name: "b", Start: forbidden.AddDate(0, 0, 2), End: forbidden.AddDate(0, 0, 3)}}, forbidden); err == nil {
		t.Fatal("重叠分区应被拒绝")
	}
	if _, err := ta.NewElliottStudyPartitions([]ta.ElliottStudyPartition{{Name: "a", Start: forbidden.AddDate(0, 0, 2), End: forbidden}}, forbidden); err == nil {
		t.Fatal("倒置分区应被拒绝")
	}
	if _, err := ta.NewElliottScaleStudy([]ta.ElliottScaleInput{{Name: "coarse", Detector: scaleStudyFactory(t, func(int) []extractorRefPoint { return nil })}}, ta.DefaultElliottScalePolicy(), nil, extractorReferenceIdentity{}, defaults); err == nil {
		t.Fatal("单量表研究应被拒绝")
	}
	badPartitions, err := ta.NewElliottStudyPartitions([]ta.ElliottStudyPartition{{Name: "calibration", Start: time.Date(2018, 1, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}}, forbidden)
	if err != nil {
		t.Fatal(err)
	}
	if err := badPartitions.AssertCalibrationDateAllowed(forbidden); err == nil {
		t.Fatal("位于禁止边界的校准观测应被拒绝")
	}
	if err := badPartitions.AssertCalibrationConfiguration(); err == nil {
		t.Fatal("触及禁止边界的校准配置应被拒绝")
	}
	study, series, _, _ := scaleStudyScenario(t, "nested")
	guard, err := ta.NewElliottScaleStudy([]ta.ElliottScaleInput{scaleStudyConstantInput(t, "coarse", extractorRefParentPoints, 2), scaleStudyConstantInput(t, "fine", extractorRefChildPoints, 1)}, ta.DefaultElliottScalePolicy(), nil, extractorReferenceIdentity{}, badPartitions)
	if err != nil {
		t.Fatal(err)
	}
	lateSeries := scaleStudySeriesFrom(t, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), 60)
	if _, err := guard.Run(lateSeries, 0, 59, func(ta.ElliottScaleFrame) {}); err == nil {
		t.Fatal("校准观测越过禁止日期应报错")
	}
	if emitted, err := study.Run(series, 5, 4, func(ta.ElliottScaleFrame) {}); err != nil || emitted != 0 {
		t.Fatalf("反向范围应返回零帧：%d/%v", emitted, err)
	}
	if _, err := study.Run(nil, 0, 1, func(ta.ElliottScaleFrame) {}); err == nil {
		t.Fatal("空行情应报错")
	}
	if _, err := study.Run(series, 0, 1, nil); err == nil {
		t.Fatal("空接收函数应报错")
	}
}
