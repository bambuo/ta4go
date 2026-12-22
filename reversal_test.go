package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func reversalSameNum(left, right num.Num) bool {
	return left.IsNaN() && right.IsNaN() || left.Equal(right)
}

func reversalFinite(value num.Num) bool {
	number := value.Float64()
	return !value.IsNaN() && !math.IsNaN(number) && !math.IsInf(number, 0)
}

func reversalApprox(got, want float64) bool {
	if math.IsNaN(got) || math.IsNaN(want) {
		return math.IsNaN(got) && math.IsNaN(want)
	}
	if math.IsInf(got, 0) || math.IsInf(want, 0) {
		return got == want
	}
	scale := math.Max(1, math.Max(math.Abs(got), math.Abs(want)))
	return math.Abs(got-want) <= 1e-9*scale
}

func reversalExpectWarmup(t *testing.T, name string, indicator ta.Indicator, warm int) {
	t.Helper()
	if got := indicator.UnstableBars(); got != warm {
		t.Fatalf("%s 的预热长度为 %d，预期 %d", name, got, warm)
	}
}

func reversalExpectNaNBefore(t *testing.T, name string, indicator ta.Indicator, warm int) {
	t.Helper()
	for i := 0; i < warm; i++ {
		if !indicator.Value(i).IsNaN() {
			t.Fatalf("%s 第 %d 根处于预热期，得到 %s，应为 NaN", name, i, indicator.Value(i))
		}
	}
}

type reversalNamedIndicator struct {
	name      string
	indicator ta.Indicator
}

func buildReversalIndicators(t *testing.T, s *ta.Series) []reversalNamedIndicator {
	t.Helper()
	c := s.Close()
	st := s.SuperTrend(5, parse(t, "1.5"))
	flags := s.Map(0, func(i int, _ ta.Bar) num.Num {
		var mask int64
		if st.IsUpTrend(i) {
			mask |= 1
		}
		if st.IsDownTrend(i) {
			mask |= 2
		}
		if st.TrendChanged(i) {
			mask |= 4
		}
		return num.Int(mask)
	})
	rsi := c.RSI(5)
	cfg := ta.DefaultFisherConfig()
	cfg.PriceRange, cfg.Density = false, 1.5
	items := []struct {
		name      string
		indicator ta.Indicator
	}{
		{"SuperTrendLine", st.Line},
		{"SuperTrendUpper", st.Upper},
		{"SuperTrendLower", st.Lower},
		{"SuperTrendFlags", flags},
		{"SuperTrend10", s.SuperTrend(10, num.Int(3)).Line},
		{"ParabolicSAR", s.ParabolicSAR()},
		{"ParabolicSARCustom", s.ParabolicSARWith(parse(t, ".03"), parse(t, ".12"), parse(t, ".04"))},
		{"Streak", c.Streak()},
		{"PercentRank", c.PercentRank(5)},
		{"PercentageChange", c.PercentageChange()},
		{"ConnorsRSI", c.ConnorsRSI(3, 2, 7)},
		{"SchaffTrendCycle", c.SchaffTrendCycle(3, 7, 5, 3)},
		{"KalmanFilter", c.KalmanFilter()},
		{"KalmanCustom", c.KalmanWith(s.Constant(parse(t, ".03")), s.Constant(parse(t, ".1")))},
		{"KalmanRSI", rsi.KalmanFilter()},
		{"KalmanNoise", c.KalmanWith(s.Volume().KalmanNoise(parse(t, ".001")), s.ATR(3).KalmanNoise(parse(t, ".1")))},
		{"NetMomentum5", rsi.NetMomentum(5, num.Int(50), num.Int(1))},
		{"NetMomentum7", rsi.NetMomentum(7, num.Int(50), parse(t, ".85"))},
		{"Fisher", c.Fisher(5)},
		{"FisherCustom", c.FisherWith(4, cfg)},
	}
	result := make([]reversalNamedIndicator, len(items))
	for i, item := range items {
		result[i] = reversalNamedIndicator{item.name, item.indicator}
	}
	return result
}

// 反转与滤波指标按结构性质验证：预热边界、趋势状态互斥、振荡范围、
// 区间与强弱关系，以及重建后逐位一致。
func TestReversalIndicatorsBehavior(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	c := s.Close()

	st := s.SuperTrend(5, parse(t, "1.5"))
	for _, tc := range []struct {
		name      string
		indicator ta.Indicator
	}{
		{"SuperTrendLine", st.Line},
		{"SuperTrendUpper", st.Upper},
		{"SuperTrendLower", st.Lower},
	} {
		reversalExpectWarmup(t, tc.name, tc.indicator, 5)
		reversalExpectNaNBefore(t, tc.name, tc.indicator, 5)
		for i := 5; i < s.Len(); i++ {
			if !reversalFinite(tc.indicator.Value(i)) {
				t.Fatalf("%s 第 %d 根应为有限值，得到 %s", tc.name, i, tc.indicator.Value(i))
			}
		}
	}
	for i := 5; i < s.Len(); i++ {
		up, down := st.IsUpTrend(i), st.IsDownTrend(i)
		if !up && !down {
			t.Fatalf("SuperTrend 第 %d 根既非上涨趋势也非下跌趋势：line=%s upper=%s lower=%s",
				i, st.Line.Value(i), st.Upper.Value(i), st.Lower.Value(i))
		}
		if up && down {
			t.Fatalf("SuperTrend 第 %d 根同时处于双向趋势：upper=%s lower=%s", i, st.Upper.Value(i), st.Lower.Value(i))
		}
	}

	st10 := s.SuperTrend(10, num.Int(3)).Line
	reversalExpectWarmup(t, "SuperTrend10", st10, 10)
	reversalExpectNaNBefore(t, "SuperTrend10", st10, 10)
	for i := 10; i < s.Len(); i++ {
		if !reversalFinite(st10.Value(i)) {
			t.Fatalf("SuperTrend10 第 %d 根应为有限值，得到 %s", i, st10.Value(i))
		}
	}

	flags := s.Map(0, func(i int, _ ta.Bar) num.Num {
		var mask int64
		if st.IsUpTrend(i) {
			mask |= 1
		}
		if st.IsDownTrend(i) {
			mask |= 2
		}
		if st.TrendChanged(i) {
			mask |= 4
		}
		return num.Int(mask)
	})
	if flags.UnstableBars() != 0 {
		t.Fatalf("趋势标志的预热长度为 %d，应为 0", flags.UnstableBars())
	}
	for i := 0; i < s.Len(); i++ {
		var want int64
		if st.IsUpTrend(i) {
			want |= 1
		}
		if st.IsDownTrend(i) {
			want |= 2
		}
		if st.TrendChanged(i) {
			want |= 4
		}
		if !flags.Value(i).Equal(num.Int(want)) {
			t.Fatalf("趋势标志第 %d 根为 %s，应为 %d", i, flags.Value(i), want)
		}
		if i == 0 && st.TrendChanged(i) {
			t.Fatal("首根行情不应发生趋势反转")
		}
	}

	low2, high2 := s.Low().Lowest(2), s.High().Highest(2)
	psar := s.ParabolicSAR()
	reversalExpectWarmup(t, "ParabolicSAR", psar, 1)
	if !psar.Value(0).IsNaN() {
		t.Fatalf("ParabolicSAR 第 0 根应为 NaN，得到 %s", psar.Value(0))
	}
	if close1 := s.Bar(1).Close; s.Bar(0).Close.Less(close1) {
		if !psar.Value(1).Equal(low2.Value(0)) {
			t.Fatalf("上涨起点 SAR 第 1 根应为第 0 根最低价 %s，得到 %s", low2.Value(0), psar.Value(1))
		}
	} else if !psar.Value(1).Equal(high2.Value(0)) {
		t.Fatalf("下跌起点 SAR 第 1 根应为第 0 根最高价 %s，得到 %s", high2.Value(0), psar.Value(1))
	}
	for i := 1; i < s.Len(); i++ {
		if !reversalFinite(psar.Value(i)) {
			t.Fatalf("ParabolicSAR 第 %d 根应为有限值，得到 %s", i, psar.Value(i))
		}
	}
	psarCustom := s.ParabolicSARWith(parse(t, ".03"), parse(t, ".12"), parse(t, ".04"))
	reversalExpectWarmup(t, "ParabolicSARCustom", psarCustom, 1)
	reversalExpectNaNBefore(t, "ParabolicSARCustom", psarCustom, 1)
	for i := 1; i < s.Len(); i++ {
		if !reversalFinite(psarCustom.Value(i)) {
			t.Fatalf("ParabolicSARCustom 第 %d 根应为有限值，得到 %s", i, psarCustom.Value(i))
		}
	}

	streak := c.Streak()
	reversalExpectWarmup(t, "Streak", streak, 1)
	reversalExpectNaNBefore(t, "Streak", streak, 1)
	for i := 1; i < s.Len(); i++ {
		delta := c.Value(i).Sub(c.Value(i - 1))
		value := streak.Value(i)
		number := value.Float64()
		if math.IsInf(number, 0) || math.IsNaN(number) || math.Trunc(number) != number {
			t.Fatalf("Streak 第 %d 根应为整数，得到 %s", i, value)
		}
		switch {
		case delta.IsZero():
			if number != 0 {
				t.Fatalf("Streak 第 %d 根价格不变时应为 0，得到 %s", i, value)
			}
		case delta.Less(num.Int(0)):
			if number >= 0 {
				t.Fatalf("Streak 第 %d 根价格下跌时应为负，得到 %s", i, value)
			}
		default:
			if number <= 0 {
				t.Fatalf("Streak 第 %d 根价格上涨时应为正，得到 %s", i, value)
			}
		}
	}

	rank := c.PercentRank(5)
	reversalExpectWarmup(t, "PercentRank", rank, 4)
	reversalExpectNaNBefore(t, "PercentRank", rank, 4)
	for i := 4; i < s.Len(); i++ {
		value := rank.Value(i)
		if value.IsNaN() {
			continue
		}
		number := value.Float64()
		if math.IsInf(number, 0) || number < 0 || number > 100 {
			t.Fatalf("PercentRank 第 %d 根为 %g，应位于 [0, 100]", i, number)
		}
	}

	change := c.PercentageChange()
	reversalExpectWarmup(t, "PercentageChange", change, 1)
	reversalExpectNaNBefore(t, "PercentageChange", change, 1)
	for i := 1; i < s.Len(); i++ {
		previous, current := c.Value(i-1), c.Value(i)
		want := current.Sub(previous).Div(previous).Mul(num.Int(100))
		if !reversalApprox(change.Value(i).Float64(), want.Float64()) {
			t.Fatalf("PercentageChange 第 %d 根为 %s，应为 %s", i, change.Value(i), want)
		}
	}

	connors := c.ConnorsRSI(3, 2, 7)
	reversalExpectWarmup(t, "ConnorsRSI", connors, 7)
	reversalExpectNaNBefore(t, "ConnorsRSI", connors, 7)
	for i := 7; i < s.Len(); i++ {
		value := connors.Value(i).Float64()
		if math.IsNaN(value) {
			continue
		}
		if math.IsInf(value, 0) || value < 0 || value > 100 {
			t.Fatalf("ConnorsRSI 第 %d 根为 %g，应位于 [0, 100]", i, value)
		}
	}

	schaff := c.SchaffTrendCycle(3, 7, 5, 3)
	reversalExpectWarmup(t, "SchaffTrendCycle", schaff, 23)
	reversalExpectNaNBefore(t, "SchaffTrendCycle", schaff, 23)
	for i := 23; i < s.Len(); i++ {
		value := schaff.Value(i).Float64()
		if math.IsNaN(value) {
			continue
		}
		if math.IsInf(value, 0) || value < 0 || value > 100 {
			t.Fatalf("SchaffTrendCycle 第 %d 根为 %g，应位于 [0, 100]", i, value)
		}
	}

	rsi := c.RSI(5)
	reversalExpectWarmup(t, "RSI", rsi, 5)
	reversalExpectNaNBefore(t, "RSI", rsi, 5)
	for i := 5; i < s.Len(); i++ {
		value := rsi.Value(i).Float64()
		if math.IsNaN(value) {
			continue
		}
		if math.IsInf(value, 0) || value < 0 || value > 100 {
			t.Fatalf("RSI 第 %d 根为 %g，应位于 [0, 100]", i, value)
		}
	}

	kalman := c.KalmanFilter()
	reversalExpectWarmup(t, "KalmanFilter", kalman, 0)
	for i := 0; i < s.Len(); i++ {
		if !reversalFinite(kalman.Value(i)) {
			t.Fatalf("KalmanFilter 第 %d 根应为有限值，得到 %s", i, kalman.Value(i))
		}
	}
	kalmanCustom := c.KalmanWith(s.Constant(parse(t, ".03")), s.Constant(parse(t, ".1")))
	reversalExpectWarmup(t, "KalmanCustom", kalmanCustom, 0)
	for i := 0; i < s.Len(); i++ {
		if !reversalFinite(kalmanCustom.Value(i)) {
			t.Fatalf("KalmanCustom 第 %d 根应为有限值，得到 %s", i, kalmanCustom.Value(i))
		}
	}
	rsiKalman := rsi.KalmanFilter()
	reversalExpectWarmup(t, "KalmanRSI", rsiKalman, 5)
	reversalExpectNaNBefore(t, "KalmanRSI", rsiKalman, 5)
	for i := 5; i < s.Len(); i++ {
		if !reversalFinite(rsiKalman.Value(i)) {
			t.Fatalf("KalmanRSI 第 %d 根应为有限值，得到 %s", i, rsiKalman.Value(i))
		}
	}
	noiseKalman := c.KalmanWith(s.Volume().KalmanNoise(parse(t, ".001")), s.ATR(3).KalmanNoise(parse(t, ".1")))
	reversalExpectWarmup(t, "KalmanNoise", noiseKalman, 3)
	reversalExpectNaNBefore(t, "KalmanNoise", noiseKalman, 3)
	for i := 3; i < s.Len(); i++ {
		if !reversalFinite(noiseKalman.Value(i)) {
			t.Fatalf("KalmanNoise 第 %d 根应为有限值，得到 %s", i, noiseKalman.Value(i))
		}
	}

	for _, tc := range []struct {
		name      string
		indicator ta.Indicator
		warm      int
	}{
		{"NetMomentum5", rsi.NetMomentum(5, num.Int(50), num.Int(1)), 9},
		{"NetMomentum7", rsi.NetMomentum(7, num.Int(50), parse(t, ".85")), 11},
	} {
		reversalExpectWarmup(t, tc.name, tc.indicator, tc.warm)
		reversalExpectNaNBefore(t, tc.name, tc.indicator, tc.warm)
		for i := tc.warm; i < s.Len(); i++ {
			if !reversalFinite(tc.indicator.Value(i)) {
				t.Fatalf("%s 第 %d 根应为有限值，得到 %s", tc.name, i, tc.indicator.Value(i))
			}
		}
	}

	fisher := c.Fisher(5)
	reversalExpectWarmup(t, "Fisher", fisher, 4)
	for i := 0; i < s.Len(); i++ {
		if !reversalFinite(fisher.Value(i)) {
			t.Fatalf("Fisher 第 %d 根应为有限值，得到 %s", i, fisher.Value(i))
		}
	}
	cfg := ta.DefaultFisherConfig()
	cfg.PriceRange, cfg.Density = false, 1.5
	fisherCustom := c.FisherWith(4, cfg)
	reversalExpectWarmup(t, "FisherCustom", fisherCustom, 3)
	fisherCustomFinite := 0
	for i := 3; i < s.Len(); i++ {
		value := fisherCustom.Value(i)
		if value.IsNaN() {
			continue
		}
		if !reversalFinite(value) {
			t.Fatalf("FisherCustom 第 %d 根应为有限值，得到 %s", i, value)
		}
		fisherCustomFinite++
	}
	if fisherCustomFinite == 0 {
		t.Fatal("FisherCustom 在预热后未产生任何有限结果")
	}
}

func TestReversalIndicatorsDeterministic(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	first, second := buildReversalIndicators(t, s), buildReversalIndicators(t, s)
	if len(first) != len(second) {
		t.Fatalf("两次构建数量不一致：%d/%d", len(first), len(second))
	}
	for index := range first {
		left, right := first[index], second[index]
		if left.name != right.name {
			t.Fatalf("第 %d 项名称不一致：%s/%s", index, left.name, right.name)
		}
		if left.indicator.UnstableBars() != right.indicator.UnstableBars() {
			t.Fatalf("%s 两次预热长度不一致：%d/%d", left.name, left.indicator.UnstableBars(), right.indicator.UnstableBars())
		}
		for i := 0; i < s.Len(); i++ {
			if !reversalSameNum(left.indicator.Value(i), right.indicator.Value(i)) {
				t.Fatalf("%s 第 %d 根重复计算结果不一致：%s/%s", left.name, i, left.indicator.Value(i), right.indicator.Value(i))
			}
		}
	}
}

func TestReversalIndicatorValidationAndEmpty(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	c := s.Close()
	for name, run := range map[string]func(){
		"快速周期不小于慢速周期": func() { c.SchaffTrendCycle(5, 5, 4, 2) },
		"噪声系数为零":      func() { c.KalmanNoise(num.Int(0)) },
		"净动量衰减超界":     func() { c.NetMomentum(5, num.Int(50), num.Int(2)) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("无效参数应触发异常")
				}
			}()
			run()
		})
	}

	empty, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal("构造空行情失败", err)
	}
	for name, indicator := range map[string]ta.Indicator{
		"空Streak":           empty.Close().Streak(),
		"空PercentageChange": empty.Close().PercentageChange(),
		"空Kalman":           empty.Close().KalmanFilter(),
	} {
		if indicator.Series().Len() != 0 {
			t.Fatalf("%s 应保留空序列长度，得到 %d", name, indicator.Series().Len())
		}
	}
}
