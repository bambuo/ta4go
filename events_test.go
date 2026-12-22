package ta_test

import (
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 事件同步按手工可推的小场景验证：精确匹配、容差内匹配、最优对齐、
// 窗口统计量的定义以及预热前的不可用性。
func eventsTestSeries(t *testing.T) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, 12)
	for i := range bars {
		price := num.Double(float64(100 + i))
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(100)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func eventsAt(t *testing.T, s *ta.Series, unstable int, indices ...int) ta.Values[bool] {
	t.Helper()
	set := map[int]bool{}
	for _, index := range indices {
		set[index] = true
	}
	return s.MapValues(unstable, func(i int, _ ta.Bar) bool { return set[i] })
}

func TestEventSynchronizationExactMatches(t *testing.T) {
	s := eventsTestSeries(t)
	p := eventsAt(t, s, 0, 2, 5)
	r := eventsAt(t, s, 0, 2, 5)

	result := ta.SynchronizeEvents(p, r, 0, s.Len()-1, 1, 1)

	if !result.Available {
		t.Fatal("事件同步结果应可用")
	}
	if len(result.Matches) != 2 || result.Matches[0] != (ta.EventMatch{Predicted: 2, Reference: 2}) ||
		result.Matches[1] != (ta.EventMatch{Predicted: 5, Reference: 5}) {
		t.Fatalf("匹配对为 %+v，应为 (2,2) 与 (5,5)", result.Matches)
	}
	if result.Exact != 2 {
		t.Errorf("精确匹配数为 %d，应为 2", result.Exact)
	}
	if result.Precision.Float64() != 1 || result.Recall.Float64() != 1 || result.F1.Float64() != 1 {
		t.Errorf("精确匹配时准确率/召回率/F1 应为 1，实际 %s/%s/%s",
			result.Precision, result.Recall, result.F1)
	}
	if len(result.UnmatchedPredicted) != 0 || len(result.UnmatchedReference) != 0 {
		t.Error("完全匹配时不应有未匹配事件")
	}
	if result.MeanSigned.Float64() != 0 || result.MeanAbsolute.Float64() != 0 ||
		result.MinSigned.Float64() != 0 || result.MaxSigned.Float64() != 0 {
		t.Error("精确匹配时偏移统计量应为零")
	}
}

func TestEventSynchronizationToleranceAndUnmatched(t *testing.T) {
	s := eventsTestSeries(t)
	p := eventsAt(t, s, 0, 2, 7)
	r := eventsAt(t, s, 0, 3)

	withTolerance := ta.SynchronizeEvents(p, r, 0, s.Len()-1, 1, 1)
	if len(withTolerance.Matches) != 1 || withTolerance.Matches[0] != (ta.EventMatch{Predicted: 2, Reference: 3}) {
		t.Fatalf("容差内的匹配应为 (2,3)，实际 %+v", withTolerance.Matches)
	}
	if len(withTolerance.UnmatchedPredicted) != 1 || withTolerance.UnmatchedPredicted[0] != 7 {
		t.Errorf("未匹配的预测事件应为 [7]，实际 %v", withTolerance.UnmatchedPredicted)
	}
	if len(withTolerance.UnmatchedReference) != 0 {
		t.Errorf("参考事件应全部匹配，实际 %v", withTolerance.UnmatchedReference)
	}
	if withTolerance.Exact != 0 {
		t.Errorf("偏移一格的匹配不是精确匹配，Exact 为 %d", withTolerance.Exact)
	}
	// precision = 1/2, recall = 1, F1 = 2 * 0.5 * 1 / 1.5 = 2/3
	if got := withTolerance.Precision.Float64(); got != .5 {
		t.Errorf("准确率为 %.17g，应为 0.5", got)
	}
	if got := withTolerance.Recall.Float64(); got != 1 {
		t.Errorf("召回率为 %.17g，应为 1", got)
	}
	if got := withTolerance.F1.Float64(); got < 2.0/3-1e-12 || got > 2.0/3+1e-12 {
		t.Errorf("F1 为 %.17g，应为 2/3", got)
	}
	if got := withTolerance.MeanSigned.Float64(); got != 1 {
		t.Errorf("平均有符号偏移为 %.17g，应为 1", got)
	}
	if got := withTolerance.MeanAbsolute.Float64(); got != 1 {
		t.Errorf("平均绝对偏移为 %.17g，应为 1", got)
	}
	if got := withTolerance.MinSigned.Float64(); got != 1 {
		t.Errorf("最小有符号偏移为 %.17g，应为 1", got)
	}
	if got := withTolerance.MaxSigned.Float64(); got != 1 {
		t.Errorf("最大有符号偏移为 %.17g，应为 1", got)
	}

	withoutTolerance := ta.SynchronizeEvents(p, r, 0, s.Len()-1, 0, 0)
	if len(withoutTolerance.Matches) != 0 {
		t.Errorf("零容差下不应有匹配，实际 %+v", withoutTolerance.Matches)
	}
	if withoutTolerance.Precision.Float64() != 0 || withoutTolerance.Recall.Float64() != 0 || withoutTolerance.F1.Float64() != 0 {
		t.Error("无匹配时指标应为零")
	}
	if len(withoutTolerance.UnmatchedPredicted) != 2 || len(withoutTolerance.UnmatchedReference) != 1 {
		t.Errorf("无匹配时的未匹配列表应完整：%v / %v",
			withoutTolerance.UnmatchedPredicted, withoutTolerance.UnmatchedReference)
	}
}

func TestEventSynchronizationPrefersClosestAlignment(t *testing.T) {
	s := eventsTestSeries(t)
	p := eventsAt(t, s, 0, 1, 2)
	r := eventsAt(t, s, 0, 2)

	result := ta.SynchronizeEvents(p, r, 0, s.Len()-1, 1, 1)

	// 两对候选 (1,2) 与 (2,2) 都可行，最大匹配数同为 1，应选择偏移更小的 (2,2)。
	if len(result.Matches) != 1 || result.Matches[0] != (ta.EventMatch{Predicted: 2, Reference: 2}) {
		t.Fatalf("最优对齐应为 (2,2)，实际 %+v", result.Matches)
	}
	if result.Exact != 1 {
		t.Errorf("精确匹配数应为 1，实际 %d", result.Exact)
	}
	if len(result.UnmatchedPredicted) != 1 || result.UnmatchedPredicted[0] != 1 {
		t.Errorf("未匹配的预测事件应为 [1]，实际 %v", result.UnmatchedPredicted)
	}
}

func TestEventWindowStatistics(t *testing.T) {
	s := eventsTestSeries(t)
	p := eventsAt(t, s, 0, 2, 7)
	r := eventsAt(t, s, 0, 3)
	window := ta.EventSynchronization(p, r, 4, 1, 1)

	// 窗口长度 4，预热为 size-1=3：索引 3 的窗口 [0,3] 内 p 有 2、r 有 3，应完全匹配。
	if !window.Value(2).IsNaN() {
		t.Error("预热期内窗口 F1 应为 NaN")
	}
	if got := window.Value(3).Float64(); got != 1 {
		t.Errorf("索引 3 的窗口 F1 为 %.17g，应为 1", got)
	}
	// 索引 5 的窗口 [2,5] 内仍只有 p=2、r=3，F1 同样为 1。
	if got := window.Value(5).Float64(); got != 1 {
		t.Errorf("索引 5 的窗口 F1 为 %.17g，应为 1", got)
	}
	// 索引 9 的窗口 [6,9] 内 p 有 7、r 无事件：召回率为零，F1 为零。
	if got := window.Value(9).Float64(); got != 0 {
		t.Errorf("索引 9 的窗口 F1 为 %.17g，应为 0", got)
	}
	result := window.Result(3)
	if result.Start != 0 || result.End != 3 || !result.Available {
		t.Errorf("索引 3 的窗口边界为 [%d,%d]，可用性 %t", result.Start, result.End, result.Available)
	}
}

func TestEventSynchronizationWarmupAndRange(t *testing.T) {
	s := eventsTestSeries(t)
	p := eventsAt(t, s, 3, 3, 5)
	r := eventsAt(t, s, 1, 4)

	// 结束索引早于预热索引时结果不可用。
	if ta.SynchronizeEvents(p, r, -1, 2, 1, 1).Available {
		t.Fatal("预热期间应不可用")
	}
	result := ta.SynchronizeEvents(p, r, -1, s.Len()-1, 1, 1)
	if !result.Available {
		t.Fatal("跳过预热后应可用")
	}
	if result.Start != 3 || result.End != s.Len()-1 {
		t.Errorf("裁剪窗口为 [%d,%d]，应为 [3,%d]", result.Start, result.End, s.Len()-1)
	}
	if len(result.Matches) != 1 || result.Matches[0] != (ta.EventMatch{Predicted: 3, Reference: 4}) {
		t.Errorf("匹配应为 (3,4)，实际 %+v", result.Matches)
	}
	if len(result.UnmatchedPredicted) != 1 || result.UnmatchedPredicted[0] != 5 {
		t.Errorf("未匹配的预测事件应为 [5]，实际 %v", result.UnmatchedPredicted)
	}
}
