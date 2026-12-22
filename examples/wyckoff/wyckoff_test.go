package wyckoff_test

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/datasources"
	"github.com/biuware/ta4go/examples/wyckoff"
	"github.com/biuware/ta4go/num"
)

func loadDefaultSeries(t *testing.T) *ta.Series {
	t.Helper()
	resource := filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources", "AAPL-PT1D-20130102_20131231.csv")
	series, err := datasources.LoadCSVSeries(resource)
	if err != nil || series == nil || series.Len() == 0 {
		t.Fatalf("加载默认 CSV 失败：%v", err)
	}
	return series
}

func finiteNum(value num.Num) bool {
	if value.IsNaN() {
		return false
	}
	number := value.Float64()
	return !math.IsNaN(number) && !math.IsInf(number, 0)
}

func validPhase(phase ta.WyckoffPhase) bool {
	if phase.CycleType > ta.WyckoffUnknown || phase.PhaseType > ta.WyckoffPhaseE {
		return false
	}
	return !math.IsNaN(phase.Confidence) && !math.IsInf(phase.Confidence, 0) && phase.Confidence >= 0 && phase.Confidence <= 1
}

func validRange(low, high num.Num) bool {
	if finiteNum(low) != finiteNum(high) {
		return false
	}
	return !finiteNum(low) || !high.Less(low)
}

func assertSameDemoResult(t *testing.T, want, got wyckoff.CycleDemoResult) {
	t.Helper()
	if len(want.Transitions) != len(got.Transitions) {
		t.Fatalf("重复运行的转换数量为 %d 与 %d", len(want.Transitions), len(got.Transitions))
	}
	if want.OneShotTransitionCount != got.OneShotTransitionCount {
		t.Errorf("重复运行的一次性转换数量为 %d 与 %d", want.OneShotTransitionCount, got.OneShotTransitionCount)
	}
	if want.Facade.UnstableBars() != got.Facade.UnstableBars() {
		t.Errorf("重复运行的预热根数为 %d 与 %d", want.Facade.UnstableBars(), got.Facade.UnstableBars())
	}
	for i := range want.Transitions {
		left, right := want.Transitions[i], got.Transitions[i]
		if left.Index != right.Index || !left.EndTime.Equal(right.EndTime) || left.Phase != right.Phase ||
			!left.RangeLow.Equal(right.RangeLow) || !left.RangeHigh.Equal(right.RangeHigh) {
			t.Errorf("重复运行第 %d 次转换不一致：%+v 与 %+v", i, left, right)
		}
	}
	wantBase, wantOK := want.Analysis.BaseAnalysis()
	gotBase, gotOK := got.Analysis.BaseAnalysis()
	if wantOK != gotOK {
		t.Fatal("重复运行基准分析可用性不一致")
	}
	if !wantOK {
		return
	}
	wantTransitions, gotTransitions := wantBase.CycleSnapshot.Transitions, gotBase.CycleSnapshot.Transitions
	if len(wantTransitions) != len(gotTransitions) {
		t.Fatalf("重复运行基准转换数量为 %d 与 %d", len(wantTransitions), len(gotTransitions))
	}
	for i := range wantTransitions {
		left, right := wantTransitions[i], gotTransitions[i]
		if left.Index != right.Index || left.Phase != right.Phase ||
			!left.TradingRangeLow.Equal(right.TradingRangeLow) || !left.TradingRangeHigh.Equal(right.TradingRangeHigh) {
			t.Errorf("重复运行基准第 %d 次转换不一致：%+v 与 %+v", i, left, right)
		}
	}
}

func TestCycleIndicatorSuiteDemoProperties(t *testing.T) {
	series := loadDefaultSeries(t)
	result, err := wyckoff.RunCycleIndicatorSuiteDemo(series)
	if err != nil {
		t.Fatal(err)
	}
	if result.Series != series || result.Facade == nil {
		t.Fatal("演示结果未绑定输入行情或缺少门面")
	}
	facade := result.Facade
	if facade.Series() != series {
		t.Fatal("门面绑定了不同的行情序列")
	}
	unstable := facade.UnstableBars()
	if unstable <= 0 || unstable >= series.Len() {
		t.Fatalf("预热根数 %d 超出 (0, %d) 范围", unstable, series.Len())
	}

	// 预热期内阶段保持未知，且没有转换记录。
	for i := 0; i < unstable; i++ {
		if phase := facade.Phase(i); phase != ta.WyckoffUnknownPhase {
			t.Errorf("预热期第 %d 根阶段为 %+v，应为未知阶段", i, phase)
		}
		if transition := facade.LastPhaseTransitionIndex(i); transition != -1 {
			t.Errorf("预热期第 %d 根最近转换索引为 %d，应为 -1", i, transition)
		}
	}

	lowest, highest := series.Bar(0).Low, series.Bar(0).High
	for i := 1; i < series.Len(); i++ {
		if series.Bar(i).Low.Less(lowest) {
			lowest = series.Bar(i).Low
		}
		if highest.Less(series.Bar(i).High) {
			highest = series.Bar(i).High
		}
	}

	lastTransition := -1
	for i := unstable; i < series.Len(); i++ {
		phase := facade.Phase(i)
		if !validPhase(phase) {
			t.Errorf("第 %d 根阶段元数据非法：%+v", i, phase)
		}
		transition := facade.LastPhaseTransitionIndex(i)
		if transition < -1 || transition > i || (transition != -1 && transition < unstable) {
			t.Errorf("第 %d 根最近转换索引 %d 越界", i, transition)
		}
		if transition < lastTransition {
			t.Errorf("第 %d 根最近转换索引 %d 回退到 %d", i, transition, lastTransition)
		}
		lastTransition = transition

		low, high := facade.TradingRangeLow(i), facade.TradingRangeHigh(i)
		if !validRange(low, high) {
			t.Errorf("第 %d 根交易区间非法：%s/%s", i, low, high)
		} else if finiteNum(low) && (low.Less(lowest) || highest.Less(high)) {
			t.Errorf("第 %d 根交易区间 %s/%s 超出行情高低价范围 %s/%s", i, low, high, lowest, highest)
		}
	}

	if len(result.Transitions) == 0 {
		t.Fatal("演示行情未观察到任何阶段转换")
	}
	if len(result.Transitions) > series.Len()-unstable {
		t.Errorf("阶段转换数量 %d 超过预热后的根数 %d", len(result.Transitions), series.Len()-unstable)
	}
	previousIndex := -1
	for i, observed := range result.Transitions {
		if observed.Index < unstable || observed.Index >= series.Len() {
			t.Errorf("第 %d 次转换索引 %d 越界", i, observed.Index)
			continue
		}
		if observed.Index <= previousIndex {
			t.Errorf("第 %d 次转换索引 %d 未严格递增（上一索引 %d）", i, observed.Index, previousIndex)
		}
		previousIndex = observed.Index
		if !observed.EndTime.Equal(series.Bar(observed.Index).End) {
			t.Errorf("第 %d 根转换时间为 %s，应为行情时间 %s", observed.Index, observed.EndTime, series.Bar(observed.Index).End)
		}
		if !validPhase(observed.Phase) {
			t.Errorf("第 %d 根转换阶段元数据非法：%+v", observed.Index, observed.Phase)
		}
		if observed.Phase.CycleType != ta.WyckoffAccumulation && observed.Phase.CycleType != ta.WyckoffDistribution {
			t.Errorf("第 %d 根转换周期为 %s", observed.Index, observed.Phase.CycleType)
		}
		if observed.Phase.PhaseType > ta.WyckoffPhaseE {
			t.Errorf("第 %d 根转换阶段为 %s", observed.Index, observed.Phase.PhaseType)
		}
		if observed.Phase != facade.Phase(observed.Index) {
			t.Errorf("第 %d 根转换阶段与门面不一致：%+v/%+v", observed.Index, observed.Phase, facade.Phase(observed.Index))
		}
		if facade.LastPhaseTransitionIndex(observed.Index) != observed.Index {
			t.Errorf("第 %d 根不是门面最近转换位置", observed.Index)
		}
		if observed.Index > 0 {
			previous := facade.Phase(observed.Index - 1)
			if previous.CycleType == observed.Phase.CycleType && previous.PhaseType == observed.Phase.PhaseType {
				t.Errorf("第 %d 根转换前后阶段相同：%+v", observed.Index, observed.Phase)
			}
		}
		if !validRange(observed.RangeLow, observed.RangeHigh) {
			t.Errorf("第 %d 根转换区间非法：%s/%s", observed.Index, observed.RangeLow, observed.RangeHigh)
		} else if !finiteNum(observed.RangeLow) || !finiteNum(observed.RangeHigh) {
			t.Errorf("第 %d 根转换区间应有限：%s/%s", observed.Index, observed.RangeLow, observed.RangeHigh)
		} else if observed.RangeLow.Less(lowest) || highest.Less(observed.RangeHigh) {
			t.Errorf("第 %d 根转换区间 %s/%s 超出行情高低价范围", observed.Index, observed.RangeLow, observed.RangeHigh)
		}
		if !observed.RangeLow.Equal(facade.TradingRangeLow(observed.Index)) || !observed.RangeHigh.Equal(facade.TradingRangeHigh(observed.Index)) {
			t.Errorf("第 %d 根转换区间与门面不一致", observed.Index)
		}
	}

	base, ok := result.Analysis.BaseAnalysis()
	if !ok {
		t.Fatal("一次性分析缺少基准级别结果")
	}
	snapshot := base.CycleSnapshot
	if base.DegreeOffset != 0 || base.BarCount != series.Len() {
		t.Errorf("基准分析元数据为 offset=%d barCount=%d", base.DegreeOffset, base.BarCount)
	}
	if snapshot.UnstableBars != unstable || snapshot.StartIndex != unstable || snapshot.EndIndex != series.Len()-1 {
		t.Errorf("基准快照范围为 [%d,%d]，预热 %d，与门面预热 %d 不一致", snapshot.StartIndex, snapshot.EndIndex, snapshot.UnstableBars, unstable)
	}
	if result.OneShotTransitionCount != len(snapshot.Transitions) || len(snapshot.Transitions) != len(result.Transitions) {
		t.Fatalf("转换数量不一致：门面 %d，一次性 %d/%d", len(result.Transitions), result.OneShotTransitionCount, len(snapshot.Transitions))
	}
	for i, transition := range snapshot.Transitions {
		observed := result.Transitions[i]
		if transition.Index != observed.Index || transition.Phase != observed.Phase ||
			!transition.TradingRangeLow.Equal(observed.RangeLow) || !transition.TradingRangeHigh.Equal(observed.RangeHigh) {
			t.Errorf("第 %d 次转换的一次性结果 %+v 与门面观察 %+v 不一致", i, transition, observed)
		}
	}
	if snapshot.FinalPhase != facade.Phase(series.Len()-1) || snapshot.LastTransitionIndex != facade.LastPhaseTransitionIndex(series.Len()-1) {
		t.Error("基准快照末尾阶段或最近转换与门面不一致")
	}
	if !snapshot.TradingRangeLow.Equal(facade.TradingRangeLow(series.Len()-1)) || !snapshot.TradingRangeHigh.Equal(facade.TradingRangeHigh(series.Len()-1)) {
		t.Error("基准快照末尾交易区间与门面不一致")
	}

	repeat, err := wyckoff.RunCycleIndicatorSuiteDemo(series)
	if err != nil {
		t.Fatal(err)
	}
	assertSameDemoResult(t, result, repeat)

	rebuiltBars := make([]ta.Bar, series.Len())
	for i := range rebuiltBars {
		rebuiltBars[i] = series.Bar(i)
	}
	rebuiltSeries, err := ta.NewSeries(rebuiltBars)
	if err != nil {
		t.Fatal(err)
	}
	rebuilt, err := wyckoff.RunCycleIndicatorSuiteDemo(rebuiltSeries)
	if err != nil {
		t.Fatal(err)
	}
	assertSameDemoResult(t, result, rebuilt)
}

func TestCycleIndicatorSuiteDemoRejectsEmptyInput(t *testing.T) {
	if _, err := wyckoff.RunCycleIndicatorSuiteDemo(nil); err == nil {
		t.Error("空行情指针应被拒绝")
	}
	empty, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wyckoff.RunCycleIndicatorSuiteDemo(empty); err == nil {
		t.Error("零根行情应被拒绝")
	}
}
