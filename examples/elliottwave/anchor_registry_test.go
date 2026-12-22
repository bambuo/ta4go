package elliottwave_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/elliottwave"
	"github.com/biuware/ta4go/num"
)

func TestAnchorRegistryDocumentAndResolutionProperties(t *testing.T) {
	document, err := elliottwave.LoadAnchorRegistry(exampleResourcePath(elliottwave.DefaultAnchorRegistryResource))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(document.RegistryID) == "" ||
		strings.TrimSpace(document.DatasetResource) == "" ||
		strings.TrimSpace(document.Provenance) == "" {
		t.Fatalf("注册表元数据不完整：%+v", document)
	}
	if len(document.Anchors) == 0 {
		t.Fatal("注册表不应为空")
	}
	specByID := map[string]elliottwave.AnchorSpec{}
	for i, spec := range document.Anchors {
		if spec.ID == "" || spec.Label == "" || spec.Source == "" {
			t.Errorf("第 %d 个锚点缺少标识、标签或来源：%+v", i, spec)
		}
		if _, exists := specByID[spec.ID]; exists {
			t.Errorf("锚点标识 %q 重复", spec.ID)
		}
		specByID[spec.ID] = spec
		if spec.Kind != elliottwave.ElliottAnchorTop && spec.Kind != elliottwave.ElliottAnchorBottom {
			t.Errorf("锚点 %q 类型非法：%v", spec.ID, spec.Kind)
		}
		if spec.WindowStart.IsZero() || spec.WindowEnd.IsZero() || spec.WindowEnd.Before(spec.WindowStart) {
			t.Errorf("锚点 %q 窗口非法：%s -> %s", spec.ID, spec.WindowStart, spec.WindowEnd)
		}
		if len(spec.ExpectedPhases) == 0 {
			t.Errorf("锚点 %q 缺少预期阶段", spec.ID)
		}
		for j, phase := range spec.ExpectedPhases {
			if !validElliottPhase(phase) {
				t.Errorf("锚点 %q 阶段非法：%s", spec.ID, phase)
			}
			if j > 0 && spec.ExpectedPhases[j-1] >= phase {
				t.Errorf("锚点 %q 的预期阶段应严格升序且不重复：%v", spec.ID, spec.ExpectedPhases)
			}
		}
		if i > 0 && spec.WindowStart.Before(document.Anchors[i-1].WindowStart) {
			t.Errorf("第 %d 个锚点未按窗口起始时间排序", i)
		}
	}
	if strings.TrimSpace(document.Anchors[0].Notes) != document.Anchors[0].Notes {
		t.Error("锚点备注应去除首尾空白")
	}

	series := loadExampleSeries(t, document.DatasetResource)
	if series.Len() == 0 {
		t.Fatal("锚点行情不应为空")
	}
	const holdoutCount = 2
	resolved, err := document.Resolve(series, holdoutCount)
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved) != len(document.Anchors) {
		t.Fatalf("解析锚点数量为 %d，期望 %d", len(resolved), len(document.Anchors))
	}
	expectedHoldout := min(holdoutCount, len(resolved))
	seenResolved := map[string]bool{}
	for i, item := range resolved {
		spec, ok := specByID[item.Spec.ID]
		if !ok || seenResolved[item.Spec.ID] {
			t.Errorf("第 %d 个解析锚点标识 %q 未知或重复", i, item.Spec.ID)
		}
		seenResolved[item.Spec.ID] = true
		if item.DecisionIndex < 0 || item.DecisionIndex >= series.Len() {
			t.Errorf("锚点 %q 决策索引越界：%d", item.Spec.ID, item.DecisionIndex)
			continue
		}
		bar := series.Bar(item.DecisionIndex)
		if !item.ResolvedTime.Equal(bar.End.UTC()) {
			t.Errorf("锚点 %q 解析时间 %s 与 K 线时间 %s 不一致", item.Spec.ID, item.ResolvedTime, bar.End.UTC())
		}
		if item.ResolvedTime.Before(spec.WindowStart) || item.ResolvedTime.After(spec.WindowEnd) {
			t.Errorf("锚点 %q 解析时间 %s 超出窗口 %s -> %s",
				item.Spec.ID, item.ResolvedTime, spec.WindowStart, spec.WindowEnd)
		}
		expectedPrice := bar.High.Float64()
		if spec.Kind == elliottwave.ElliottAnchorBottom {
			expectedPrice = bar.Low.Float64()
		}
		if !elliottFinite(expectedPrice) {
			expectedPrice = bar.Close.Float64()
		}
		if !elliottFinite(item.ResolvedPrice) || !elliottNear(item.ResolvedPrice, expectedPrice) {
			t.Errorf("锚点 %q 解析价格 %v，期望 %v", item.Spec.ID, item.ResolvedPrice, expectedPrice)
		}
		if i > 0 && item.ResolvedTime.Before(resolved[i-1].ResolvedTime) {
			t.Errorf("第 %d 个解析锚点未按时间排序", i)
		}
		wantPartition := elliottwave.ElliottAnchorValidation
		if i >= len(resolved)-expectedHoldout {
			wantPartition = elliottwave.ElliottAnchorHoldout
		}
		if item.Partition != wantPartition {
			t.Errorf("锚点 %q 分区为 %s，期望 %s", item.Spec.ID, item.Partition, wantPartition)
		}
	}
	repeatResolved, err := document.Resolve(series, holdoutCount)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(resolved, repeatResolved) {
		t.Error("重复解析锚点结果不一致")
	}

	validationOnly, err := document.Resolve(series, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range validationOnly {
		if item.Partition != elliottwave.ElliottAnchorValidation {
			t.Errorf("holdoutCount=0 时锚点 %q 分区为 %s", item.Spec.ID, item.Partition)
		}
	}
	holdoutOnly, err := document.Resolve(series, len(document.Anchors))
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range holdoutOnly {
		if item.Partition != elliottwave.ElliottAnchorHoldout {
			t.Errorf("holdoutCount=all 时锚点 %q 分区为 %s", item.Spec.ID, item.Partition)
		}
	}

	registry, err := elliottwave.DefaultBitcoinAnchorRegistry(series)
	if err != nil {
		t.Fatal(err)
	}
	if registry.Version != document.RegistryID ||
		registry.DatasetResource != document.DatasetResource ||
		registry.Provenance != document.Provenance {
		t.Errorf("默认注册表元数据不一致：%+v", registry)
	}
	if len(registry.Anchors) != len(document.Anchors) {
		t.Fatalf("默认注册表锚点数量为 %d，期望 %d", len(registry.Anchors), len(document.Anchors))
	}
	seenAnchors := map[string]bool{}
	seenHoldout := false
	holdoutAnchors := 0
	for i, anchor := range registry.Anchors {
		if anchor.ID == "" || seenAnchors[anchor.ID] {
			t.Errorf("第 %d 个运行时锚点标识为空或重复：%q", i, anchor.ID)
		}
		seenAnchors[anchor.ID] = true
		spec, ok := specByID[anchor.ID]
		if !ok {
			t.Errorf("运行时锚点 %q 在文档中不存在", anchor.ID)
			continue
		}
		if anchor.Type != spec.Kind {
			t.Errorf("运行时锚点 %q 类型为 %s，期望 %s", anchor.ID, anchor.Type, spec.Kind)
		}
		if anchor.At.Before(spec.WindowStart) || anchor.At.After(spec.WindowEnd) {
			t.Errorf("运行时锚点 %q 时间 %s 超出窗口", anchor.ID, anchor.At)
		}
		if anchor.ToleranceBefore < 0 || anchor.ToleranceAfter < 0 {
			t.Errorf("运行时锚点 %q 容差为负：%s / %s", anchor.ID, anchor.ToleranceBefore, anchor.ToleranceAfter)
		}
		if span := spec.WindowEnd.Sub(spec.WindowStart); anchor.ToleranceBefore+anchor.ToleranceAfter != span {
			t.Errorf("运行时锚点 %q 容差和 %s 与窗口跨度 %s 不一致",
				anchor.ID, anchor.ToleranceBefore+anchor.ToleranceAfter, span)
		}
		if !reflect.DeepEqual(anchor.ExpectedPhases, spec.ExpectedPhases) {
			t.Errorf("运行时锚点 %q 预期阶段为 %v，期望 %v", anchor.ID, anchor.ExpectedPhases, spec.ExpectedPhases)
		}
		if strings.TrimSpace(anchor.Provenance) == "" || !strings.Contains(anchor.Provenance, spec.Source) {
			t.Errorf("运行时锚点 %q 来源说明不完整：%q", anchor.ID, anchor.Provenance)
		}
		if i > 0 && anchor.At.Before(registry.Anchors[i-1].At) {
			t.Errorf("运行时锚点 %q 未按时间排序", anchor.ID)
		}
		if anchor.Partition == elliottwave.ElliottAnchorHoldout {
			seenHoldout = true
			holdoutAnchors++
		} else if seenHoldout {
			t.Errorf("运行时锚点 %q 在保留集之后仍为验证集", anchor.ID)
		}
	}
	if wantHoldout := min(2, len(registry.Anchors)); holdoutAnchors != wantHoldout {
		t.Errorf("默认注册表保留锚点数量为 %d，期望 %d", holdoutAnchors, wantHoldout)
	}
	repeatRegistry, err := elliottwave.DefaultBitcoinAnchorRegistry(series)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(registry, repeatRegistry) {
		t.Error("重复构建默认锚点注册表结果不一致")
	}
}

func TestAnchorRegistryValidationAndResolveErrors(t *testing.T) {
	if _, err := elliottwave.LoadAnchorRegistry(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Error("缺失注册表应报错")
	}
	validDocument := `{"registryId":"r","datasetResource":"d","provenance":"p","anchors":[{"id":"a","label":"l","kind":"TOP","windowStart":"2024-01-01T00:00:00Z","windowEnd":"2024-01-02T00:00:00Z","expectedPhases":["WAVE5"],"source":"s","notes":""}]}`
	invalidDocuments := map[string]string{
		"malformed":        `{`,
		"missingMetadata":  `{"datasetResource":"d","provenance":"p","anchors":[]}`,
		"missingAnchors":   `{"registryId":"r","datasetResource":"d","provenance":"p"}`,
		"emptyAnchors":     `{"registryId":"r","datasetResource":"d","provenance":"p","anchors":[]}`,
		"unknownKind":      strings.Replace(validDocument, `"TOP"`, `"SIDE"`, 1),
		"unknownPhase":     strings.Replace(validDocument, `"WAVE5"`, `"WAVE9"`, 1),
		"reversedWindow":   strings.Replace(validDocument, `"windowEnd":"2024-01-02T00:00:00Z"`, `"windowEnd":"2023-12-31T00:00:00Z"`, 1),
		"emptySource":      strings.Replace(validDocument, `"source":"s"`, `"source":""`, 1),
		"missingLabel":     strings.Replace(validDocument, `"label":"l"`, `"label":""`, 1),
		"invalidTimestamp": strings.Replace(validDocument, `"windowStart":"2024-01-01T00:00:00Z"`, `"windowStart":"bad"`, 1),
	}
	for name, content := range invalidDocuments {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "registry.json")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := elliottwave.LoadAnchorRegistry(path); err == nil {
				t.Errorf("无效注册表 %s 应被拒绝", name)
			}
		})
	}

	validPath := filepath.Join(t.TempDir(), "valid.json")
	if err := os.WriteFile(validPath, []byte(validDocument), 0o600); err != nil {
		t.Fatal(err)
	}
	document, err := elliottwave.LoadAnchorRegistry(validPath)
	if err != nil {
		t.Fatal(err)
	}
	emptySeries, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal(err)
	}
	windowStart := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	insideBar := ta.Bar{
		End: windowStart.Add(12 * time.Hour), Period: 24 * time.Hour,
		Open: num.Double(100), High: num.Double(110), Low: num.Double(90), Close: num.Double(105),
		Volume: num.Double(1), Amount: num.Double(105),
	}
	insideSeries, err := ta.NewSeries([]ta.Bar{insideBar})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := document.Resolve(nil, 0); err == nil {
		t.Error("nil 行情解析锚点应报错")
	}
	if _, err := document.Resolve(emptySeries, 0); err == nil {
		t.Error("空行情解析锚点应报错")
	}
	if _, err := document.Resolve(insideSeries, -1); err == nil {
		t.Error("负 holdoutCount 应报错")
	}
	if _, err := document.Resolve(insideSeries, 2); err == nil {
		t.Error("超出锚点数量的 holdoutCount 应报错")
	}
	resolved, err := document.Resolve(insideSeries, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved) != 1 || resolved[0].DecisionIndex != 0 ||
		!elliottNear(resolved[0].ResolvedPrice, 110) ||
		resolved[0].Partition != elliottwave.ElliottAnchorValidation {
		t.Errorf("单根行情锚点解析不符合预期：%+v", resolved)
	}

	outsideBar := insideBar
	outsideBar.End = time.Date(2023, 12, 31, 0, 0, 0, 0, time.UTC)
	outsideSeries, err := ta.NewSeries([]ta.Bar{outsideBar})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := document.Resolve(outsideSeries, 0); err == nil {
		t.Error("窗口外行情解析锚点应报错")
	}
	nanBar := insideBar
	nanBar.High, nanBar.Low, nanBar.Close = num.NaN(), num.NaN(), num.NaN()
	nanSeries, err := ta.NewSeries([]ta.Bar{nanBar})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := document.Resolve(nanSeries, 0); err == nil {
		t.Error("窗口内非有限价格解析锚点应报错")
	}
}

func TestMacroCycleDetectorHelpers(t *testing.T) {
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	closes := []float64{100, 150, 80, 180}
	bars := make([]ta.Bar, len(closes))
	for i, closeValue := range closes {
		price := num.Double(closeValue)
		bars[i] = ta.Bar{End: start.Add(time.Duration(i) * 24 * time.Hour), Period: 24 * time.Hour,
			Open: price, High: price, Low: price, Close: price, Volume: num.Double(1), Amount: price}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	swing := func(from, to int, fromPrice, toPrice float64) ta.ElliottSwing {
		item, err := ta.NewElliottSwing(from, to, num.Double(fromPrice), num.Double(toPrice), ta.ElliottMinor)
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	swings := []ta.ElliottSwing{swing(0, 1, 100, 150), swing(1, 2, 150, 80), swing(2, 3, 80, 180)}
	pivots := elliottwave.ToMacroPivots(series, swings)
	if len(pivots) != 4 {
		t.Fatalf("枢轴数量为 %d", len(pivots))
	}
	wantHigh := []bool{false, true, false, true}
	for i, pivot := range pivots {
		if pivot.Index != i || !pivot.At.Equal(start.Add(time.Duration(i)*24*time.Hour)) ||
			!elliottNear(pivot.Price, closes[i]) || pivot.High != wantHigh[i] {
			t.Errorf("第 %d 个枢轴不一致：%+v", i, pivot)
		}
	}
	if empty := elliottwave.ToMacroPivots(series, nil); len(empty) != 0 {
		t.Errorf("空摆动应返回空枢轴，实际 %d", len(empty))
	}

	makePivot := func(index int, dayOffset int64, price float64, high bool) elliottwave.MacroPivot {
		return elliottwave.MacroPivot{Index: index, At: start.Add(time.Duration(dayOffset) * 24 * time.Hour), Price: price, High: high}
	}
	drawdowns := elliottwave.DetectMacroDrawdowns([]elliottwave.MacroPivot{
		makePivot(0, 0, 90, false), makePivot(1, 10, 200, true), makePivot(2, 160, 130, false),
		makePivot(3, 220, 250, true), makePivot(4, 370, 80, false), makePivot(5, 560, 300, true),
		makePivot(6, 620, 120, false),
	})
	if len(drawdowns) != 1 || drawdowns[0].Top.Index != 3 || drawdowns[0].Trough.Index != 4 ||
		!elliottNear(drawdowns[0].DrawdownFraction, 0.68) {
		t.Fatalf("成熟回撤检测不一致：%+v", drawdowns)
	}
	drawdowns = elliottwave.DetectMacroDrawdowns([]elliottwave.MacroPivot{
		makePivot(0, 0, 100, false), makePivot(1, 10, 200, true), makePivot(2, 20, 250, true), makePivot(3, 200, 50, false),
	})
	if len(drawdowns) != 1 || drawdowns[0].Top.Index != 2 || drawdowns[0].Trough.Index != 3 {
		t.Fatalf("下一次更高高点之后的低点不应计入：%+v", drawdowns)
	}

	anchors := elliottwave.MacroAnchorsFromDrawdowns([]elliottwave.MacroDrawdown{
		{Top: makePivot(0, 10, 200, true), Trough: makePivot(1, 160, 80, false), DrawdownFraction: 0.6},
		{Top: makePivot(2, 220, 300, true), Trough: makePivot(3, 370, 90, false), DrawdownFraction: 0.7},
	})
	if len(anchors) != 4 {
		t.Fatalf("锚点数量为 %d", len(anchors))
	}
	wantIDs := []string{"inferred-top-1", "inferred-bottom-1", "inferred-top-2", "inferred-bottom-2"}
	wantPartitions := []elliottwave.ElliottAnchorPartition{
		elliottwave.ElliottAnchorValidation, elliottwave.ElliottAnchorValidation,
		elliottwave.ElliottAnchorHoldout, elliottwave.ElliottAnchorHoldout,
	}
	for i, anchor := range anchors {
		if anchor.ID != wantIDs[i] || anchor.Partition != wantPartitions[i] ||
			anchor.ToleranceBefore != 45*24*time.Hour || anchor.ToleranceAfter != 45*24*time.Hour ||
			strings.TrimSpace(anchor.Provenance) == "" {
			t.Errorf("第 %d 个推断锚点不一致：%+v", i, anchor)
		}
		if i%2 == 0 && (anchor.Type != elliottwave.ElliottAnchorTop || len(anchor.ExpectedPhases) != 1 || anchor.ExpectedPhases[0] != ta.ElliottWave5) {
			t.Errorf("高点锚点阶段错误：%+v", anchor)
		}
		if i%2 == 1 && (anchor.Type != elliottwave.ElliottAnchorBottom || len(anchor.ExpectedPhases) != 1 || anchor.ExpectedPhases[0] != ta.ElliottCorrectiveC) {
			t.Errorf("低点锚点阶段错误：%+v", anchor)
		}
	}
}
