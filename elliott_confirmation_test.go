package ta_test

import (
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

type scriptedConfirmationDetector struct{ reports [][]ta.SwingPivot }

func (d scriptedConfirmationDetector) Detect(_ *ta.Series, index int, _ ta.ElliottDegree) ta.ElliottSwingDetectorResult {
	if index < 0 || index >= len(d.reports) {
		return ta.ElliottSwingDetectorResult{Pivots: []ta.SwingPivot{}, Swings: []ta.ElliottSwing{}}
	}
	return ta.ElliottSwingDetectorResult{Pivots: d.reports[index], Swings: []ta.ElliottSwing{}}
}

func parseReportedSwingPivots(t *testing.T, kind, encoded string) []ta.SwingPivot {
	t.Helper()
	if encoded == "-" || encoded == "" {
		return []ta.SwingPivot{}
	}
	parts := strings.Split(encoded, "|")
	result := make([]ta.SwingPivot, len(parts))
	for i, part := range parts {
		fields := strings.Split(part, ":")
		result[i] = ta.SwingPivot{Index: walkInt(t, fields[0]), Price: indicatorNumber(t, kind, fields[1]), Type: ta.PivotType(walkInt(t, fields[2]))}
	}
	return result
}

func confirmationTestSeries(length int) *ta.Series {
	bars := make([]ta.Bar, length)
	for i := range bars {
		price := num.Int(int64(100 + i))
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(i+1)*60, 0), Open: price, High: price.Add(num.Int(1)), Low: price.Sub(num.Int(1)), Close: price, Volume: num.Int(1)}
	}
	s, _ := ta.NewSeries(bars)
	return s
}

func confirmationScenario() [][]ta.SwingPivot {
	high := func(index int, price string) ta.SwingPivot {
		return ta.SwingPivot{Index: index, Price: parseHoldingPrice(price), Type: ta.PivotHigh}
	}
	low := func(index int, price string) ta.SwingPivot {
		return ta.SwingPivot{Index: index, Price: parseHoldingPrice(price), Type: ta.PivotLow}
	}
	reports := make([][]ta.SwingPivot, 8)
	reports[2] = []ta.SwingPivot{high(1, "101")}
	reports[3] = []ta.SwingPivot{high(1, "101")}
	reports[4] = []ta.SwingPivot{high(1, "101"), low(3, "103")}
	reports[5] = []ta.SwingPivot{high(1, "101"), low(3, "103")}
	reports[6] = []ta.SwingPivot{high(1, "101"), low(3, "103"), high(5, "105")}
	reports[7] = []ta.SwingPivot{high(1, "101"), low(3, "103"), high(5, "105")}
	return reports
}

func parseHoldingPrice(text string) num.Num {
	value, err := num.Parse(text)
	if err != nil {
		panic(err)
	}
	return value
}

// 确认跟踪器按历史单调、版本索引、重放一致与防御性副本验证。
func TestElliottConfirmationReplayProperties(t *testing.T) {
	reports := confirmationScenario()
	series := confirmationTestSeries(len(reports))
	tracker := ta.NewElliottConfirmationTracker(scriptedConfirmationDetector{reports: reports})
	replay := tracker.ObserveReplay(series)

	history := replay.History().Pivots()
	if len(history) != 3 {
		t.Fatalf("最终历史枢轴数为 %d，应为 3", len(history))
	}
	versions := replay.VersionAsOf()
	if len(versions) != replay.VersionCount() || len(versions) == 0 {
		t.Fatalf("版本索引长度 %d 与版本数 %d 不一致", len(versions), replay.VersionCount())
	}
	previousVersion := -1
	previousSize := 0
	for i, version := range versions {
		if version < 0 || version >= series.Len() || version <= previousVersion {
			t.Fatalf("第 %d 个版本索引 %d 无效或未严格递增", i, version)
		}
		previousVersion = version
	}
	for index := range series.Len() {
		pivots := replay.At(index)
		if index > 0 && len(pivots) < previousSize {
			t.Fatalf("第 %d 根的已确认枢轴数回退：%d < %d", index, len(pivots), previousSize)
		}
		previousSize = len(pivots)
		for _, pivot := range pivots {
			if pivot.PivotIndex > index || pivot.PivotIndex < 0 {
				t.Fatalf("第 %d 根出现晚于当前的枢轴 %d", index, pivot.PivotIndex)
			}
		}
	}
	if len(replay.At(series.Len()-1)) != len(history) {
		t.Fatalf("末端的可见历史应有 %d 个枢轴，实际 %d", len(history), len(replay.At(series.Len()-1)))
	}
	// Observe 与 ObserveReplay 的历史一致。
	if observed := tracker.Observe(series); observed.Size() != replay.History().Size() {
		t.Fatalf("Observe 与 ObserveReplay 不一致：%d vs %d", observed.Size(), replay.History().Size())
	}
	// 版本索引返回副本。
	if len(versions) > 0 {
		original := versions[0]
		versions[0] = -999
		if replay.VersionAsOf()[0] != original {
			t.Fatal("版本索引访问器未返回副本")
		}
	}
	// 复现性。
	again := ta.NewElliottConfirmationTracker(scriptedConfirmationDetector{reports: reports}).ObserveReplay(series)
	if again.History().Size() != replay.History().Size() || len(again.VersionAsOf()) != len(replay.VersionAsOf()) {
		t.Fatal("确认重放不可复现")
	}
	for i := range series.Len() {
		if len(again.At(i)) != len(replay.At(i)) {
			t.Fatalf("第 %d 根的确认重放不可复现", i)
		}
	}

	empty := confirmationTestSeries(0)
	emptyTracker := ta.NewElliottConfirmationTracker(scriptedConfirmationDetector{})
	if emptyReplay := emptyTracker.ObserveReplay(empty); emptyReplay.History().Size() != 0 || len(emptyReplay.At(0)) != 0 || emptyReplay.VersionCount() != 0 {
		t.Fatal("空行情确认重放应为空")
	}
}

func TestElliottConfirmationTrackerErrors(t *testing.T) {
	series := confirmationTestSeries(3)
	// 检测器报告晚于当前根的枢轴属于矛盾报告。
	future := make([][]ta.SwingPivot, 3)
	future[1] = []ta.SwingPivot{{Index: 2, Price: num.Int(101), Type: ta.PivotHigh}}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("应拒绝晚于当前根报告的矛盾枢轴")
			}
		}()
		ta.NewElliottConfirmationTracker(scriptedConfirmationDetector{reports: future}).ObserveReplay(series)
	}()

}
