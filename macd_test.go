package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func macdFinite(value num.Num) bool {
	number := value.Float64()
	return !value.IsNaN() && !math.IsNaN(number) && !math.IsInf(number, 0)
}

func macdApprox(got, want float64) bool {
	if math.IsNaN(got) || math.IsNaN(want) {
		return math.IsNaN(got) && math.IsNaN(want)
	}
	if math.IsInf(got, 0) || math.IsInf(want, 0) {
		return got == want
	}
	scale := math.Max(1, math.Max(math.Abs(got), math.Abs(want)))
	return math.Abs(got-want) <= 1e-9*scale
}

func macdSameNum(left, right num.Num) bool {
	return left.IsNaN() && right.IsNaN() || left.Equal(right)
}

func macdExpectWarmup(t *testing.T, name string, indicator ta.Indicator, warm int) {
	t.Helper()
	if got := indicator.UnstableBars(); got != warm {
		t.Fatalf("%s 的预热长度为 %d，预期 %d", name, got, warm)
	}
}

func macdExpectNaNBefore(t *testing.T, name string, indicator ta.Indicator, warm int) {
	t.Helper()
	for i := 0; i < warm; i++ {
		if !indicator.Value(i).IsNaN() {
			t.Fatalf("%s 第 %d 根处于预热期，得到 %s，应为 NaN", name, i, indicator.Value(i))
		}
	}
}

type macdNamedIndicator struct {
	name      string
	indicator ta.Indicator
}

func buildMACDIndicators(t *testing.T, s *ta.Series) []macdNamedIndicator {
	t.Helper()
	c := s.Close()
	basic := c.MACD(3, 7).MACDSignal(4)
	weighted := c.MACDV(3, 7, 4)
	norm := c.VolatilityNormalizedMACD(3, 7, 5, 4, num.Int(100))
	other := c.SMA(4).VolatilityNormalizedMACD(3, 6, 8, 4, num.Int(200))
	defaults := norm.Line.MomentumStates(ta.DefaultMACDVMomentumProfile())
	custom := norm.Line.MomentumStates(ta.MACDVMomentumProfile{PositiveRange: num.Int(10), PositiveRisk: num.Int(30), NegativeRange: num.Int(-10), NegativeRisk: num.Int(-30)})
	state := s.Map(custom.UnstableBars(), func(i int, _ ta.Bar) num.Num {
		return num.Int(int64(defaults.Value(i))*10 + int64(custom.Value(i)))
	})
	score := s.TrendScore(3, 7, 4, 5, 6)
	compression := s.Compression(5, 6)
	conclusion := s.TrendConclusion(5, 3, 7, 4, 5, 5, 6)
	items := []struct {
		name      string
		indicator ta.Indicator
	}{
		{"basic-line", basic.Line},
		{"basic-signal", basic.Signal},
		{"basic-histogram", basic.Histogram},
		{"weighted-fast", weighted.Fast},
		{"weighted-slow", weighted.Slow},
		{"weighted-line", weighted.Line},
		{"weighted-signal", weighted.Signal},
		{"weighted-histogram", weighted.Histogram},
		{"weighted-reverse-histogram", weighted.Line.MACDSignalWith(4, ta.Indicator.EMA, true).Histogram},
		{"weighted-sma-signal", weighted.Line.MACDSignalWith(4, ta.Indicator.SMA, false).Signal},
		{"normalized-line", norm.Line},
		{"normalized-signal", norm.Signal},
		{"normalized-histogram", norm.Histogram},
		{"other-normalized-line", other.Line},
		{"momentum-state", state},
		{"score-alignment", score.Alignment},
		{"score-histogram", score.Histogram},
		{"score-adx-strength", score.ADXStrength},
		{"score-adx-change", score.ADXChange},
		{"score-value", score.Value},
		{"compression-atr", compression.ATR},
		{"compression-bollinger", compression.Bollinger},
		{"compression-donchian", compression.Donchian},
		{"compression-value", compression.Value},
		{"stretch-sma", c.StretchZScore(c.SMA(5), 5)},
		{"stretch-ema", c.StretchZScore(c.EMA(5), 5)},
		{"conclusion-adx-fade", conclusion.ADXFade},
		{"conclusion-histogram-reversion", conclusion.HistogramReversion},
		{"conclusion-price-recenter", conclusion.PriceRecenter},
		{"conclusion-compression", conclusion.Compression},
		{"conclusion-value", conclusion.Value},
	}
	result := make([]macdNamedIndicator, len(items))
	for i, item := range items {
		result[i] = macdNamedIndicator{item.name, item.indicator}
	}
	return result
}

// MACD 家族按结构性质验证：主线/信号/柱状图的线性关系、反向信号、归一化缩放、
// 动量状态映射、趋势评分与结论的有界性、压缩分位以及预热边界。
func TestMACDIndicatorsBehavior(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	c := s.Close()

	basic := c.MACD(3, 7).MACDSignal(4)
	macdExpectWarmup(t, "basic-line", basic.Line, 7)
	macdExpectWarmup(t, "basic-signal", basic.Signal, 4)
	macdExpectWarmup(t, "basic-histogram", basic.Histogram, 7)
	macdExpectNaNBefore(t, "basic-line", basic.Line, 7)
	macdExpectNaNBefore(t, "basic-histogram", basic.Histogram, 7)
	for i := 0; i < 7; i++ {
		if !basic.Signal.Value(i).IsNaN() {
			t.Fatalf("basic-signal 第 %d 根在主线预热结束前应为 NaN，得到 %s", i, basic.Signal.Value(i))
		}
	}
	for i := 7; i < s.Len(); i++ {
		if !macdFinite(basic.Line.Value(i)) || !macdFinite(basic.Signal.Value(i)) || !macdFinite(basic.Histogram.Value(i)) {
			t.Fatalf("basic MACD 第 %d 根应为有限值：%s/%s/%s", i, basic.Line.Value(i), basic.Signal.Value(i), basic.Histogram.Value(i))
		}
		want := basic.Line.Value(i).Sub(basic.Signal.Value(i))
		if !basic.Histogram.Value(i).Equal(want) {
			t.Fatalf("basic 柱状图第 %d 根为 %s，应为 %s", i, basic.Histogram.Value(i), want)
		}
	}

	weighted := c.MACDV(3, 7, 4)
	for _, tc := range []struct {
		name      string
		indicator ta.Indicator
		warm      int
	}{
		{"weighted-fast", weighted.Fast, 3},
		{"weighted-slow", weighted.Slow, 7},
		{"weighted-line", weighted.Line, 7},
		{"weighted-signal", weighted.Signal, 4},
		{"weighted-histogram", weighted.Histogram, 7},
	} {
		macdExpectWarmup(t, tc.name, tc.indicator, tc.warm)
	}
	for i := 0; i < 3; i++ {
		if !weighted.Fast.Value(i).IsNaN() {
			t.Fatalf("weighted-fast 第 %d 根应为 NaN，得到 %s", i, weighted.Fast.Value(i))
		}
	}
	for i := 7; i < s.Len(); i++ {
		wantLine := weighted.Fast.Value(i).Sub(weighted.Slow.Value(i))
		if !weighted.Line.Value(i).Equal(wantLine) {
			t.Fatalf("weighted-line 第 %d 根为 %s，应为 %s", i, weighted.Line.Value(i), wantLine)
		}
		wantHistogram := weighted.Line.Value(i).Sub(weighted.Signal.Value(i))
		if !weighted.Histogram.Value(i).Equal(wantHistogram) {
			t.Fatalf("weighted-histogram 第 %d 根为 %s，应为 %s", i, weighted.Histogram.Value(i), wantHistogram)
		}
	}
	reverse := weighted.Line.MACDSignalWith(4, ta.Indicator.EMA, true).Histogram
	macdExpectWarmup(t, "weighted-reverse-histogram", reverse, 7)
	for i := 7; i < s.Len(); i++ {
		want := weighted.Signal.Value(i).Sub(weighted.Line.Value(i))
		if !reverse.Value(i).Equal(want) {
			t.Fatalf("反向加权柱状图第 %d 根为 %s，应为 %s", i, reverse.Value(i), want)
		}
	}
	smaSignal := weighted.Line.MACDSignalWith(4, ta.Indicator.SMA, false).Signal
	macdExpectWarmup(t, "weighted-sma-signal", smaSignal, 10)
	macdExpectNaNBefore(t, "weighted-sma-signal", smaSignal, 10)
	for i := 10; i < s.Len(); i++ {
		if !macdFinite(smaSignal.Value(i)) {
			t.Fatalf("SMA 信号线第 %d 根应为有限值，得到 %s", i, smaSignal.Value(i))
		}
	}

	norm := c.VolatilityNormalizedMACD(3, 7, 5, 4, num.Int(100))
	macdExpectWarmup(t, "normalized-line", norm.Line, 7)
	macdExpectWarmup(t, "normalized-signal", norm.Signal, 4)
	macdExpectWarmup(t, "normalized-histogram", norm.Histogram, 7)
	macdExpectNaNBefore(t, "normalized-line", norm.Line, 7)
	macdExpectNaNBefore(t, "normalized-histogram", norm.Histogram, 7)
	spread, atr := c.MACD(3, 7), s.ATR(5)
	scale := num.Int(100)
	for i := 7; i < s.Len(); i++ {
		if !macdFinite(norm.Line.Value(i)) || !macdFinite(norm.Signal.Value(i)) || !macdFinite(norm.Histogram.Value(i)) {
			t.Fatalf("归一化 MACD 第 %d 根应为有限值：%s/%s/%s", i, norm.Line.Value(i), norm.Signal.Value(i), norm.Histogram.Value(i))
		}
		spreadValue, atrValue := spread.Value(i), atr.Value(i)
		var want num.Num
		if atrValue.IsZero() && spreadValue.IsZero() {
			want = atrValue
		} else {
			want = spreadValue.Div(atrValue).Mul(scale)
		}
		if !macdApprox(norm.Line.Value(i).Float64(), want.Float64()) {
			t.Fatalf("归一化主线第 %d 根为 %s，应为 %s", i, norm.Line.Value(i), want)
		}
		if want := norm.Line.Value(i).Sub(norm.Signal.Value(i)); !norm.Histogram.Value(i).Equal(want) {
			t.Fatalf("归一化柱状图第 %d 根为 %s，应为 %s", i, norm.Histogram.Value(i), want)
		}
	}
	norm200 := c.VolatilityNormalizedMACD(3, 7, 5, 4, num.Int(200))
	for i := 7; i < s.Len(); i++ {
		if !macdApprox(norm200.Line.Value(i).Float64(), norm.Line.Value(i).Float64()*2) {
			t.Fatalf("双倍缩放的归一化主线第 %d 根应成比例：%s vs %s", i, norm200.Line.Value(i), norm.Line.Value(i))
		}
		if !macdApprox(norm200.Signal.Value(i).Float64(), norm.Signal.Value(i).Float64()*2) {
			t.Fatalf("双倍缩放的归一化信号线第 %d 根应成比例：%s vs %s", i, norm200.Signal.Value(i), norm.Signal.Value(i))
		}
		if !macdApprox(norm200.Histogram.Value(i).Float64(), norm.Histogram.Value(i).Float64()*2) {
			t.Fatalf("双倍缩放的归一化柱状图第 %d 根应成比例：%s vs %s", i, norm200.Histogram.Value(i), norm.Histogram.Value(i))
		}
	}
	other := c.SMA(4).VolatilityNormalizedMACD(3, 6, 8, 4, num.Int(200))
	macdExpectWarmup(t, "other-normalized-line", other.Line, 9)
	macdExpectNaNBefore(t, "other-normalized-line", other.Line, 9)
	for i := 9; i < s.Len(); i++ {
		if !macdFinite(other.Line.Value(i)) || !macdFinite(other.Histogram.Value(i)) {
			t.Fatalf("other 归一化 MACD 第 %d 根应为有限值：%s/%s", i, other.Line.Value(i), other.Histogram.Value(i))
		}
	}

	defaultsProfile := ta.DefaultMACDVMomentumProfile()
	defaults := norm.Line.MomentumStates(defaultsProfile)
	if got := defaults.UnstableBars(); got != 7 {
		t.Fatalf("默认动量状态预热长度为 %d，预期 7", got)
	}
	for i := 0; i < 7; i++ {
		if defaults.Value(i) != ta.MomentumUndefined {
			t.Fatalf("默认动量状态第 %d 根预热期应为未定义，得到 %v", i, defaults.Value(i))
		}
	}
	for i := 7; i < s.Len(); i++ {
		if got, want := defaults.Value(i), defaultsProfile.Classify(norm.Line.Value(i)); got != want {
			t.Fatalf("默认动量状态第 %d 根为 %v，应为 %v", i, got, want)
		}
	}
	customProfile := ta.MACDVMomentumProfile{PositiveRange: num.Int(10), PositiveRisk: num.Int(30), NegativeRange: num.Int(-10), NegativeRisk: num.Int(-30)}
	custom := norm.Line.MomentumStates(customProfile)
	if got := custom.UnstableBars(); got != 7 {
		t.Fatalf("自定义动量状态预热长度为 %d，预期 7", got)
	}
	for i := 0; i < 7; i++ {
		if custom.Value(i) != ta.MomentumUndefined {
			t.Fatalf("自定义动量状态第 %d 根预热期应为未定义，得到 %v", i, custom.Value(i))
		}
	}
	for i := 7; i < s.Len(); i++ {
		if got, want := custom.Value(i), customProfile.Classify(norm.Line.Value(i)); got != want {
			t.Fatalf("自定义动量状态第 %d 根为 %v，应为 %v", i, got, want)
		}
	}

	score := s.TrendScore(3, 7, 4, 5, 6)
	for _, tc := range []struct {
		name      string
		indicator ta.Indicator
		warm      int
		bounded   bool
		allowNaN  bool
	}{
		{"score-alignment", score.Alignment, 12, false, false},
		{"score-histogram", score.Histogram, 12, false, false},
		{"score-adx-strength", score.ADXStrength, 16, false, true},
		{"score-adx-change", score.ADXChange, 17, false, true},
		{"score-value", score.Value, 17, true, true},
	} {
		macdExpectWarmup(t, tc.name, tc.indicator, tc.warm)
		macdExpectNaNBefore(t, tc.name, tc.indicator, tc.warm)
		finiteCount := 0
		for i := tc.warm; i < s.Len(); i++ {
			value := tc.indicator.Value(i)
			if value.IsNaN() {
				if !tc.allowNaN {
					t.Fatalf("%s 第 %d 根不应为 NaN", tc.name, i)
				}
				continue
			}
			if !macdFinite(value) {
				t.Fatalf("%s 第 %d 根应为有限值，得到 %s", tc.name, i, value)
			}
			finiteCount++
			number := value.Float64()
			if !tc.bounded && (number < -1-1e-9 || number > 1+1e-9) {
				t.Fatalf("%s 第 %d 根为 %g，应位于 [-1, 1]", tc.name, i, number)
			}
			if tc.bounded && (number < -100-1e-9 || number > 100+1e-9) {
				t.Fatalf("%s 第 %d 根为 %g，应位于 [-100, 100]", tc.name, i, number)
			}
		}
		if tc.allowNaN && finiteCount == 0 {
			t.Fatalf("%s 在预热后未产生任何有限结果", tc.name)
		}
	}

	compression := s.Compression(5, 6)
	for _, tc := range []struct {
		name      string
		indicator ta.Indicator
		warm      int
	}{
		{"compression-atr", compression.ATR, 10},
		{"compression-bollinger", compression.Bollinger, 9},
		{"compression-donchian", compression.Donchian, 9},
		{"compression-value", compression.Value, 10},
	} {
		macdExpectWarmup(t, tc.name, tc.indicator, tc.warm)
		macdExpectNaNBefore(t, tc.name, tc.indicator, tc.warm)
		for i := tc.warm; i < s.Len(); i++ {
			value := tc.indicator.Value(i)
			if !macdFinite(value) {
				t.Fatalf("%s 第 %d 根应为有限值，得到 %s", tc.name, i, value)
			}
			if number := value.Float64(); number < 0 || number > 100 {
				t.Fatalf("%s 第 %d 根为 %g，应位于 [0, 100]", tc.name, i, number)
			}
		}
	}
	for i := 10; i < s.Len(); i++ {
		want := compression.ATR.Value(i).Add(compression.Bollinger.Value(i)).Add(compression.Donchian.Value(i)).Div(num.Int(3))
		if !macdApprox(compression.Value.Value(i).Float64(), want.Float64()) {
			t.Fatalf("压缩综合值第 %d 根为 %s，应为三项均值 %s", i, compression.Value.Value(i), want)
		}
	}

	for _, tc := range []struct {
		name      string
		reference ta.Indicator
		warm      int
	}{
		{"stretch-sma", c.SMA(5), 8},
		{"stretch-ema", c.EMA(5), 9},
	} {
		name := tc.name
		zscore := c.StretchZScore(tc.reference, 5)
		macdExpectWarmup(t, name, zscore, tc.warm)
		macdExpectNaNBefore(t, name, zscore, tc.warm)
		for i := tc.warm; i < s.Len(); i++ {
			value := zscore.Value(i)
			if !macdFinite(value) {
				t.Fatalf("%s 第 %d 根应为有限值，得到 %s", name, i, value)
			}
			diff := c.Value(i).Sub(tc.reference.Value(i))
			number := value.Float64()
			switch {
			case diff.IsZero():
				if math.Abs(number) > 1e-9 {
					t.Fatalf("%s 第 %d 根在价格等于参考线时应为零，得到 %s", name, i, value)
				}
			case diff.Less(num.Int(0)):
				if number > 0 {
					t.Fatalf("%s 第 %d 根在价格低于参考线时应非正，得到 %s", name, i, value)
				}
			default:
				if number < 0 {
					t.Fatalf("%s 第 %d 根在价格高于参考线时应非负，得到 %s", name, i, value)
				}
			}
		}
	}

	conclusion := s.TrendConclusion(5, 3, 7, 4, 5, 5, 6)
	for _, tc := range []struct {
		name      string
		indicator ta.Indicator
		warm      int
	}{
		{"conclusion-adx-fade", conclusion.ADXFade, 17},
		{"conclusion-histogram-reversion", conclusion.HistogramReversion, 12},
		{"conclusion-price-recenter", conclusion.PriceRecenter, 14},
		{"conclusion-value", conclusion.Value, 17},
	} {
		macdExpectWarmup(t, tc.name, tc.indicator, tc.warm)
		macdExpectNaNBefore(t, tc.name, tc.indicator, tc.warm)
		for i := tc.warm; i < s.Len(); i++ {
			value := tc.indicator.Value(i)
			if !macdFinite(value) {
				t.Fatalf("%s 第 %d 根应为有限值，得到 %s", tc.name, i, value)
			}
			if number := value.Float64(); number < 0 || number > 100 {
				t.Fatalf("%s 第 %d 根为 %g，应位于 [0, 100]", tc.name, i, number)
			}
		}
	}
	for i := 17; i < s.Len(); i++ {
		if !macdApprox(conclusion.Compression.Value(i).Float64(), compression.Value.Value(i).Float64()) {
			t.Fatalf("趋势结论内压缩值第 %d 根为 %s，应等于独立压缩值 %s", i, conclusion.Compression.Value(i), compression.Value.Value(i))
		}
		want := conclusion.ADXFade.Value(i).Add(conclusion.HistogramReversion.Value(i)).Add(conclusion.PriceRecenter.Value(i)).Add(conclusion.Compression.Value(i)).Div(num.Int(4))
		if !macdApprox(conclusion.Value.Value(i).Float64(), want.Float64()) {
			t.Fatalf("趋势结论第 %d 根为 %s，应为四项均值 %s", i, conclusion.Value.Value(i), want)
		}
	}
}

func TestMACDIndicatorsDeterministic(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	first, second := buildMACDIndicators(t, s), buildMACDIndicators(t, s)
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
			if !macdSameNum(left.indicator.Value(i), right.indicator.Value(i)) {
				t.Fatalf("%s 第 %d 根重复计算结果不一致：%s/%s", left.name, i, left.indicator.Value(i), right.indicator.Value(i))
			}
		}
	}
}

func TestMACDIndicatorValidation(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	c := s.Close()
	for name, run := range map[string]func(){
		"加权均线周期倒置":  func() { c.MACDV(6, 3, 2) },
		"归一化缩放系数非正": func() { c.VolatilityNormalizedMACD(3, 7, 5, 4, num.Int(0)) },
		"信号均线函数为空":  func() { c.MACDSignalWith(3, nil, false) },
		"动量分类阈值顺序错误": func() {
			ta.MACDVMomentumProfile{PositiveRange: num.Int(10), PositiveRisk: num.Int(5)}.Classify(num.Int(2))
		},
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
}

func TestMACDStateBoundaries(t *testing.T) {
	p := ta.DefaultMACDVMomentumProfile()
	for _, tc := range []struct {
		x     int64
		state ta.MACDVMomentumState
	}{
		{-151, ta.MomentumLowRisk}, {-150, ta.MomentumReboundingOrReversing}, {-50, ta.MomentumRanging}, {50, ta.MomentumRallyingOrRetracing}, {150, ta.MomentumRallyingOrRetracing}, {151, ta.MomentumHighRisk},
	} {
		if got := p.Classify(num.Int(tc.x)); got != tc.state {
			t.Errorf("边界 %d 分类得到 %d，预期 %d", tc.x, got, tc.state)
		}
	}
	if p.Classify(num.NaN()) != ta.MomentumUndefined {
		t.Error("缺失值应分类为未定义")
	}
	s, _ := reference(t, "reference", 41)
	lines := s.Close().MACDV(5, 5, 3)
	v := lines.Value(s.Len() - 1)
	if !v.Line.IsZero() || !v.Signal.IsZero() || !v.Histogram.IsZero() {
		t.Error("相同周期的均线差应为零")
	}
}
