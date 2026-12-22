package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 趋势线指标按几何一致性与元数据验证：当前片段的斜率和截距决定末端值、
// 片段索引位于窗口内、预热之前无输出、同输入可复现。
func TestTrendLineSupportAndResistance(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	weights := ta.DefaultTrendLineScoringWeights()
	support := ta.NewSeriesTrendLineSupportIndicator(s, 3, 30, weights)
	resistance := ta.NewSeriesTrendLineResistanceIndicator(s, 3, 30, weights)
	for _, tc := range []struct {
		name     string
		value    func(int) num.Num
		unstable int
		segment  *ta.TrendLineSegment
	}{
		{"support", support.Value, support.UnstableBars(), support.CurrentSegment()},
		{"resistance", resistance.Value, resistance.UnstableBars(), resistance.CurrentSegment()},
	} {
		if tc.unstable <= 0 {
			t.Errorf("%s 的预热 %d 应为正", tc.name, tc.unstable)
		}
		for i := range tc.unstable {
			if !tc.value(i).IsNaN() {
				t.Fatalf("%s 预热期内第 %d 根应为 NaN", tc.name, i)
			}
		}
		if tc.segment == nil {
			continue
		}
		seg := tc.segment
		if seg.FirstIndex >= seg.SecondIndex || seg.TouchCount < 2 ||
			seg.WindowStart < 0 || seg.WindowEnd >= s.Len() ||
			seg.FirstIndex < seg.WindowStart || seg.SecondIndex > seg.WindowEnd {
			t.Errorf("%s 的当前片段索引关系不合法：%+v", tc.name, seg)
		}
		if seg.OutsideCount < 0 || math.IsNaN(seg.Score) || math.IsInf(seg.Score, 0) {
			t.Errorf("%s 的片段计数或得分无效：%+v", tc.name, seg)
		}
		// 端点的投影值应与斜率、截距在时间坐标上一致：
		// line(t) = slope * (t - baseMillis) + intercept。
		baseMillis := s.Bar(0).End.UnixMilli()
		last := s.Len() - 1
		coordinate := float64(s.Bar(last).End.UnixMilli() - baseMillis)
		projected := seg.Slope.Float64()*coordinate + seg.Intercept.Float64()
		if got := tc.value(last).Float64(); !math.IsNaN(got) && math.Abs(got-projected) > 1e-9*math.Max(1, math.Abs(projected)) {
			t.Errorf("%s 末端值 %.17g 与片段直线外推 %.17g 不一致", tc.name, got, projected)
		}
	}

	// 复现性：同一输入重新构造的指标逐根值相同。
	again := ta.NewSeriesTrendLineSupportIndicator(s, 3, 30, weights)
	for i := range s.Len() {
		left, right := support.Value(i), again.Value(i)
		if !left.Equal(right) && !(left.IsNaN() && right.IsNaN()) {
			t.Fatalf("第 %d 根的支撑趋势线值不可复现", i)
		}
	}
}

func TestTrendLineCausalVariants(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	support := ta.NewTrendLineSupportIndicator(s.Low().FractalLow(3, 3, 0), ta.TrendLineConfig{BarCount: 30, Causal: true})
	resistance := ta.NewTrendLineResistanceIndicator(s.High().FractalHigh(3, 3, 0), ta.TrendLineConfig{BarCount: 30, Causal: true})
	for _, tc := range []struct {
		name     string
		value    func(int) num.Num
		unstable int
	}{
		{"causal-support", support.Value, support.UnstableBars()},
		{"causal-resistance", resistance.Value, resistance.UnstableBars()},
	} {
		if tc.unstable <= 0 {
			t.Errorf("%s 的预热 %d 应为正", tc.name, tc.unstable)
		}
		seen := false
		for i := range s.Len() {
			if !tc.value(i).IsNaN() {
				seen = true
			}
		}
		if !seen {
			t.Errorf("%s 应给出至少一个有限值", tc.name)
		}
	}

	// 因果模式只依赖过去数据：在截断到索引 i 的前缀行情上重建指标，
	// 其在索引 i 处的值应与完整行情上的值一致。
	buildSupport := func(series *ta.Series) *ta.TrendLineSupportIndicator {
		return ta.NewTrendLineSupportIndicator(series.Low().FractalLow(3, 3, 0), ta.TrendLineConfig{BarCount: 30, Causal: true})
	}
	causalSupport := buildSupport(s)
	for _, index := range []int{40, 70, 100, s.Len() - 1} {
		bars := make([]ta.Bar, index+1)
		for i := range bars {
			bars[i] = s.Bar(i)
		}
		prefix, err := ta.NewSeries(bars)
		if err != nil {
			t.Fatal(err)
		}
		expected := buildSupport(prefix).Value(index)
		actual := causalSupport.Value(index)
		if !actual.Equal(expected) && !(actual.IsNaN() && expected.IsNaN()) {
			t.Fatalf("因果支撑趋势线第 %d 根受未来行情影响：%s vs %s",
				index, actual.String(), expected.String())
		}
	}
}
