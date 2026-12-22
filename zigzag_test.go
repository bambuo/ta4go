package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// ZigZag 指标按结构不变量与确定性验证：预热长度、枢轴与摆动索引位于已
// 观察区间、动态阈值预热随反转阈值指标变化、缺失值不会破坏状态。
func zigzagAssertInvariants(t *testing.T, name string, z *ta.ZigZagIndicator, length int) {
	t.Helper()
	highPivots, lowPivots := z.PivotHighs(), z.PivotLows()
	swings := z.Swings()
	for i := range length {
		state := z.Value(i)
		for label, index := range map[string]int{
			"高索引": state.LastHighIndex, "低索引": state.LastLowIndex, "极值索引": state.LastExtremeIndex,
			"初始高索引": state.InitialHighIndex, "初始低索引": state.InitialLowIndex,
		} {
			if index < -1 || index > i+1 {
				t.Fatalf("%s 第 %d 根的%s %d 越界", name, i, label, index)
			}
		}
		switch state.Trend {
		case ta.ZigZagUp, ta.ZigZagDown, ta.ZigZagUndefined:
		default:
			t.Fatalf("%s 第 %d 根的趋势枚举 %d 无效", name, i, state.Trend)
		}
		for label, value := range map[string]num.Num{
			"高价": state.LastHighPrice, "低价": state.LastLowPrice, "极值价": state.LastExtremePrice,
		} {
			if math.IsInf(value.Float64(), 0) {
				t.Fatalf("%s 第 %d 根的%s为无穷大", name, i, label)
			}
		}
		_ = highPivots.Value(i)
		_ = lowPivots.Value(i)
		_ = swings.Highs.Value(i)
		_ = swings.Lows.Value(i)
		if swings.Highs.LatestSwingIndex(i) < -1 || swings.Highs.LatestSwingIndex(i) > i {
			t.Fatalf("%s 第 %d 根的最近高摆动索引越界", name, i)
		}
		if swings.Lows.LatestSwingIndex(i) < -1 || swings.Lows.LatestSwingIndex(i) > i {
			t.Fatalf("%s 第 %d 根的最近低摆动索引越界", name, i)
		}
	}
}

func TestZigZagDefaultWarmupAndInvariants(t *testing.T) {
	for _, data := range []struct {
		name string
		n    int
	}{{"varied", 128}, {"reference", 41}} {
		s, _ := reference(t, data.name, data.n)
		z := s.ZigZagDefault()
		if z.UnstableBars() != 14 {
			t.Fatalf("%s 默认 ZigZag 预热为 %d，应为 14", data.name, z.UnstableBars())
		}
		pair := z.Swings()
		if z.PivotHighs().UnstableBars() != 0 || z.PivotLows().UnstableBars() != 0 ||
			pair.Highs.UnstableBars() != 14 || pair.Lows.UnstableBars() != 14 {
			t.Fatalf("%s 的确认与最近摆动点预热长度不符", data.name)
		}
		zigzagAssertInvariants(t, data.name, z, s.Len())
		// 同输入重建一致。
		again := s.ZigZagDefault()
		for i := range s.Len() {
			left, right := z.Value(i), again.Value(i)
			if left.Trend != right.Trend || left.LastHighIndex != right.LastHighIndex ||
				left.LastLowIndex != right.LastLowIndex || left.LastExtremeIndex != right.LastExtremeIndex ||
				!sameSwingNum(left.LastHighPrice, right.LastHighPrice) || !sameSwingNum(left.LastLowPrice, right.LastLowPrice) {
				t.Fatalf("%s 第 %d 根的 ZigZag 状态不可复现", data.name, i)
			}
		}
	}
}

func zigZagInput(t *testing.T, idx int, s *ta.Series, raw []string) ta.Indicator {
	t.Helper()
	values := make([]num.Num, len(raw))
	for i, v := range raw {
		values[i] = parse(t, v)
	}
	return s.Map(idx, func(i int, _ ta.Bar) num.Num { return values[i] })
}

func zigZagClone(in []string) []string { return append([]string(nil), in...) }

func TestZigZagDynamicThresholdAndMissingValues(t *testing.T) {
	rawHigh := []string{"10", "12", "11", "15", "14", "13", "10", "9", "12", "13", "12", "16", "15", "11", "10", "14", "14", "15", "14", "13", "12", "11", "13", "14"}
	rawLow := []string{"8", "9", "10", "11", "10", "8", "7", "6", "8", "9", "10", "12", "11", "9", "8", "10", "9", "8", "7", "6", "8", "9", "10", "11"}
	rawClose := []string{"9", "10", "10.5", "12", "11", "9", "8.5", "8", "9", "12", "11", "13", "12", "10", "9", "11", "9.5", "8.5", "8", "7", "9", "10", "11", "12"}
	rawReversal := []string{"NaN", "0", "-1", "2", "NaN", "0.5"}
	for range 18 {
		rawReversal = append(rawReversal, "3")
	}
	missingHigh, missingLow, missingClose := zigZagClone(rawHigh), zigZagClone(rawLow), zigZagClone(rawClose)
	missingHigh[5], missingLow[10], missingClose[14] = "NaN", "NaN", "NaN"
	bars := make([]ta.Bar, 24)
	for i := range bars {
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(i+1)*60, 0)}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	high, low, closePrice := zigZagInput(t, 0, s, rawHigh), zigZagInput(t, 0, s, rawLow), zigZagInput(t, 0, s, rawClose)
	reversal := zigZagInput(t, 2, s, rawReversal)
	missingH, missingL, missingC := zigZagInput(t, 0, s, missingHigh), zigZagInput(t, 0, s, missingLow), zigZagInput(t, 0, s, missingClose)
	indicators := map[string]*ta.ZigZagIndicator{
		"constant": high.ZigZagWith(low, closePrice, s.Constant(num.Int(2))),
		"dynamic":  high.ZigZagWith(low, closePrice, reversal),
		"invalid":  high.ZigZagWith(low, closePrice, s.Constant(num.Int(-1))),
		"zero":     high.ZigZagWith(low, closePrice, s.Constant(num.Int(0))),
		"source":   closePrice.ZigZagFixed(parse(t, "1.5")),
		"missing":  missingH.ZigZagWith(missingL, missingC, s.Constant(num.Int(2))),
	}
	if indicators["dynamic"].UnstableBars() != 2 {
		t.Fatalf("动态阈值预热为 %d，应为 2", indicators["dynamic"].UnstableBars())
	}
	for name, indicator := range indicators {
		zigzagAssertInvariants(t, name, indicator, s.Len())
	}
	// 动态阈值与常量阈值在阈值相等处应产生一致的状态。
	constantTwo := indicators["constant"]
	dynamicThree := high.ZigZagWith(low, closePrice, s.Constant(num.Int(3)))
	directThree := high.ZigZagWith(low, closePrice, zigZagInput(t, 0, s, func() []string {
		values := make([]string, 24)
		for i := range values {
			values[i] = "3"
		}
		return values
	}()))
	for i := 0; i < s.Len(); i++ {
		left, right := dynamicThree.Value(i), directThree.Value(i)
		if left.LastHighIndex != right.LastHighIndex || left.LastLowIndex != right.LastLowIndex || left.Trend != right.Trend {
			t.Fatalf("动态阈值第 %d 根与等价常量阈值状态不一致", i)
		}
	}
	_ = constantTwo
}
