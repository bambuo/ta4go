package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 按 ta4j 上游 RoughVolatilityForecastStateIndicatorTest 的方式测试粗波动
// 状态指标：固定收益率构造小场景，断言赫斯特指数、方差期限结构与数值稳健性。

// roughMaxHorizonSteps 与生产实现的方差期限结构上限一致。
const roughMaxHorizonSteps = 100_000

// roughConfigured 对应上游 configured 辅助的默认参数组合。
func roughConfigured(t *testing.T, returns ta.Indicator, horizon int) *ta.RoughVolatilityForecastStateIndicator {
	t.Helper()
	indicator, err := ta.NewRoughVolatilityForecastStateBuilder(returns).InitializationBarCount(2).
		DecayFactor(0.5).RoughnessWindow(4).VolOfVolWindow(3).Horizon(horizon).Build()
	if err != nil {
		t.Fatalf("构造粗波动状态指标失败：%v", err)
	}
	return indicator
}

func TestRoughConstantReturnsProduceCollapsedVarianceTermStructure(t *testing.T) {
	indicator := roughConfigured(t, onlineFixture(t, []float64{0, 0, 0, 0, 0, 0, 0, 0}, 0), 3)

	state := indicator.Value(7)

	if indicator.UnstableBars() != 3 {
		t.Errorf("预热长度为 %d，应为 3", indicator.UnstableBars())
	}
	if !state.IsStable() {
		t.Fatal("常值收益率的粗波动状态应稳定")
	}
	analogNumEquals(t, "roughnessHurst", state.RoughnessHurst, 0.01)
	analogNumEquals(t, "volOfVol", state.VolOfVol, 0)
	if len(state.HorizonVarianceForecasts) != 3 {
		t.Fatalf("方差期限结构长度为 %d，应为 3", len(state.HorizonVarianceForecasts))
	}
	for _, value := range state.HorizonVarianceForecasts {
		analogNumEquals(t, "horizonVariance", value, 0)
	}
}

func TestRoughVariogramProducesBoundedHurstAndCumulativeVariance(t *testing.T) {
	returns := make([]float64, 8)
	for i := range returns {
		returns[i] = math.Exp(-5+0.2*float64(i)) - 1e-8
	}
	indicator, err := ta.NewRoughVolatilityForecastStateBuilder(onlineFixture(t, returns, 0)).
		InitializationBarCount(2).DecayFactor(0.5).DriftMode(ta.EWMADriftRollingMean).
		RoughnessWindow(6).VolOfVolWindow(4).Horizon(3).Build()
	if err != nil {
		t.Fatalf("构造粗波动状态指标失败：%v", err)
	}

	state := indicator.Value(7)
	hurst := state.RoughnessHurst.Float64()

	if !state.IsStable() {
		t.Fatal("变差函数场景的粗波动状态应稳定")
	}
	analogNumEquals(t, "roughnessHurst", state.RoughnessHurst, 0.49)
	if state.VolOfVol.Float64() <= 0 {
		t.Error("波动率的波动应为正")
	}
	variance := state.Moments.Variance.Float64()
	if !state.HorizonVarianceForecasts[0].Equal(state.Moments.Variance) {
		t.Errorf("第一步方差 %s 应等于状态方差 %s",
			state.HorizonVarianceForecasts[0].String(), state.Moments.Variance.String())
	}
	analogNumEquals(t, "第二步步长方差", state.HorizonVarianceForecasts[1], variance*math.Pow(2, 2*hurst))
	analogNumEquals(t, "第三步步长方差", state.HorizonVarianceForecasts[2], variance*math.Pow(3, 2*hurst))
}

func TestRoughRoughnessMatchesReusableHurstEstimator(t *testing.T) {
	returns := []float64{0.01, 0.03, 0.02, 0.08, 0.04, 0.09, 0.05, 0.12}
	returnsIndicator := onlineFixture(t, returns, 0)
	indicator, err := ta.NewRoughVolatilityForecastStateBuilder(returnsIndicator).
		InitializationBarCount(2).DecayFactor(0.5).RoughnessWindow(6).VolOfVolWindow(4).Horizon(2).Build()
	if err != nil {
		t.Fatalf("构造粗波动状态指标失败：%v", err)
	}

	state := indicator.Value(7)

	bars := make([]ta.Bar, len(returns))
	for i := range bars {
		price := num.Double(float64(i + 1))
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(0)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatalf("构造行情失败：%v", err)
	}
	proxies := series.Map(0, func(i int, _ ta.Bar) num.Num {
		return num.Double(math.Log(math.Abs(returns[i]) + 1e-8))
	})
	reusable := ta.NewHurstExponentIndicator(proxies, 6)
	expected := math.Max(0.01, math.Min(0.49, reusable.Value(7).Float64()))

	if !state.IsStable() {
		t.Fatal("粗波动状态应稳定")
	}
	analogNumEquals(t, "roughnessHurst", state.RoughnessHurst, expected)
}

func TestRoughUnsupportedLowPrecisionReturnsUnavailable(t *testing.T) {
	returns := make([]float64, 8)
	for i := range returns {
		returns[i] = math.Exp(-5+0.2*float64(i)) - 1e-8
	}
	indicator, err := ta.NewRoughVolatilityForecastStateBuilder(onlineFixture(t, returns, 1)).
		InitializationBarCount(2).DecayFactor(0.5).RoughnessWindow(6).VolOfVolWindow(4).Horizon(3).Build()
	if err != nil {
		t.Fatalf("构造粗波动状态指标失败：%v", err)
	}

	state := indicator.Value(7)

	if state.IsStable() {
		t.Error("一位小数精度不足以表示对数代理，状态不应稳定")
	}
	if !state.RoughnessHurst.IsNaN() || !state.VolOfVol.IsNaN() {
		t.Error("不可用状态的赫斯特指数与波动率的波动应为 NaN")
	}
	if len(state.HorizonVarianceForecasts) != 0 {
		t.Errorf("不可用状态的期限结构长度为 %d，应为 0", len(state.HorizonVarianceForecasts))
	}
}

func TestRoughFactoryNormalizationKeepsHurstBelowHalf(t *testing.T) {
	indicator, err := ta.NewRoughVolatilityForecastStateBuilder(
		onlineFixture(t, []float64{0.1, 0.3, 0.5, 1, 2, 3, 10, 100}, 2)).
		InitializationBarCount(2).DecayFactor(0.5).RoughnessWindow(6).VolOfVolWindow(4).Horizon(3).Build()
	if err != nil {
		t.Fatalf("构造粗波动状态指标失败：%v", err)
	}

	state := indicator.Value(7)

	if !state.IsStable() {
		t.Fatal("低精度下粗波动状态应稳定")
	}
	hurst := state.RoughnessHurst.Float64()
	if hurst <= 0 || hurst >= 0.5 {
		t.Errorf("归一化后的赫斯特指数 %.17g 应位于 (0, 0.5)", hurst)
	}
}

func TestRoughInvalidReturnsUnavailableUntilWindowsRecover(t *testing.T) {
	indicator := roughConfigured(t,
		onlineFixture(t, []float64{0.01, 0.02, math.NaN(), 0.03, 0.04, 0.05, 0.06, 0.07}, 0), 2)

	for _, index := range []int{2, 4, 5} {
		if !indicator.Value(index).RoughnessHurst.IsNaN() {
			t.Errorf("第 %d 根的赫斯特指数在窗口恢复前应为 NaN", index)
		}
	}
	recovered := indicator.Value(6)
	if !recovered.IsStable() {
		t.Fatal("窗口完全恢复后状态应稳定")
	}
	if recovered.Moments.ObservationCount != 4 {
		t.Errorf("恢复后的观测数为 %d，应为 4", recovered.Moments.ObservationCount)
	}
}

func TestRoughFutureSuffixDoesNotChangeEarlierState(t *testing.T) {
	prefix := []float64{0.01, 0.02, 0.04, 0.03, 0.08, 0.02, 0.12, 0.04}
	extended := append(append([]float64(nil), prefix...), -0.5, 0.7)

	prefixState := roughConfigured(t, onlineFixture(t, prefix, 0), 3).Value(7)
	extendedState := roughConfigured(t, onlineFixture(t, extended, 0), 3).Value(7)

	if !prefixState.RoughnessHurst.Equal(extendedState.RoughnessHurst) {
		t.Errorf("未来后缀不应改变赫斯特指数：%s vs %s",
			prefixState.RoughnessHurst.String(), extendedState.RoughnessHurst.String())
	}
	if !prefixState.Moments.Variance.Equal(extendedState.Moments.Variance) {
		t.Error("未来后缀不应改变方差")
	}
}

func TestRoughHorizonTermStructureUsesNormalizedHurst(t *testing.T) {
	values := []float64{0.006861265232875077, 0.007339558476995448, 0.0069607957350965805, 0.007663456496143692,
		0.008237036502068093, 0.007956710727302023, 0.008252665826692583, 0.008304753891375239,
		0.00784609879723065, 0.007249432430059512, 0.006652761799220903, 0.006416085270374187}
	indicator, err := ta.NewRoughVolatilityForecastStateBuilder(onlineFixture(t, values, 2)).
		InitializationBarCount(2).DecayFactor(0.5).RoughnessWindow(12).VolOfVolWindow(3).Horizon(1_000).Build()
	if err != nil {
		t.Fatalf("构造粗波动状态指标失败：%v", err)
	}

	state := indicator.Value(11)

	if !state.IsStable() {
		t.Fatal("粗波动状态应稳定")
	}
	// 期限结构按归一化赫斯特指数的幂律增长：远端方差应接近状态方差乘以
	// 1000^(2H)。不同浮点求值路径允许百分之几以内的实现差异。
	expectedFactor := math.Pow(1_000, 2*state.RoughnessHurst.Float64())
	expected := state.Moments.Variance.Float64() * expectedFactor
	actual := state.HorizonVarianceForecasts[999].Float64()
	if math.Abs(actual-expected) > 0.1*expected {
		t.Errorf("第 1000 步方差 %.17g 与幂律期望 %.17g 偏差超过 10%%", actual, expected)
	}
	if actual <= state.HorizonVarianceForecasts[0].Float64() {
		t.Error("长期限方差应大于单步方差")
	}
}

func TestRoughSpecializedSchemaComposesWithAnalogProjection(t *testing.T) {
	values := []float64{0.01, 0.02, -0.01, 0.03, -0.02, 0.04, 0.01, 0.05, -0.01,
		0.02, 0.06, -0.03, 0.01, 0.04, -0.02, 0.03, 0.05, -0.01, 0.02, 0.04}
	states := roughConfigured(t, onlineFixture(t, values, 0), 3)
	extractor, err := ta.ForecastRoughVolatilityExtractor()
	if err != nil {
		t.Fatalf("构造粗波动特征提取器失败：%v", err)
	}
	builder, err := ta.NewAnalogReturnProjectionBuilder(states)
	if err != nil {
		t.Fatalf("构造相似预测构建器失败：%v", err)
	}
	projection, err := builder.FeatureExtractor(extractor).LookbackBarCount(10).NeighborCount(3).
		MinimumNeighborCount(2).Build()
	if err != nil {
		t.Fatalf("构造相似预测失败：%v", err)
	}

	forecast := projection.Value(19)

	if !forecast.Stable {
		t.Fatal("粗波动特征驱动的相似预测应稳定")
	}
	if forecast.SampleCount != 3 {
		t.Errorf("样本数为 %d，应为 3", forecast.SampleCount)
	}
}

func TestRoughBuilderRejectsInvalidConfiguration(t *testing.T) {
	logReturns := onlineFixture(t, []float64{0, 0, 0, 0}, 0)
	cases := []struct {
		name  string
		setup func(b *ta.RoughVolatilityForecastStateBuilder) *ta.RoughVolatilityForecastStateBuilder
	}{
		{"初始化根数为零", func(b *ta.RoughVolatilityForecastStateBuilder) *ta.RoughVolatilityForecastStateBuilder {
			return b.InitializationBarCount(0)
		}},
		{"衰减因子为一", func(b *ta.RoughVolatilityForecastStateBuilder) *ta.RoughVolatilityForecastStateBuilder {
			return b.DecayFactor(1)
		}},
		{"粗糙窗口过小", func(b *ta.RoughVolatilityForecastStateBuilder) *ta.RoughVolatilityForecastStateBuilder {
			return b.RoughnessWindow(2)
		}},
		{"波动窗口过小", func(b *ta.RoughVolatilityForecastStateBuilder) *ta.RoughVolatilityForecastStateBuilder {
			return b.VolOfVolWindow(1)
		}},
		{"步长为零", func(b *ta.RoughVolatilityForecastStateBuilder) *ta.RoughVolatilityForecastStateBuilder {
			return b.Horizon(0)
		}},
		{"步长超上限", func(b *ta.RoughVolatilityForecastStateBuilder) *ta.RoughVolatilityForecastStateBuilder {
			return b.Horizon(roughMaxHorizonSteps + 1)
		}},
	}
	for _, tc := range cases {
		if _, err := tc.setup(ta.NewRoughVolatilityForecastStateBuilder(logReturns)).Build(); err == nil {
			t.Errorf("%s 应被拒绝", tc.name)
		}
	}
}

func TestRoughHorizonAtMemoryBoundEmitsFullTermStructure(t *testing.T) {
	indicator := roughConfigured(t, onlineFixture(t, []float64{0, 0, 0, 0, 0, 0, 0, 0}, 0), roughMaxHorizonSteps)

	state := indicator.Value(7)

	if !state.IsStable() {
		t.Fatal("粗波动状态应稳定")
	}
	if len(state.HorizonVarianceForecasts) != roughMaxHorizonSteps {
		t.Errorf("期限结构长度为 %d，应为 %d", len(state.HorizonVarianceForecasts), roughMaxHorizonSteps)
	}
}
