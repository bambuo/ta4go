package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 按 ta4j 上游 OnlineChangePointForecastStateIndicatorTest 的方式测试在线变点
// 状态指标：固定收益率构造小场景，断言后验概率、预热和数值稳健性。

// onlineFixture 以递增价格行情承载固定收益率序列；decimalPrecision 为零表示双精度。
func onlineFixture(t *testing.T, values []float64, decimalPrecision int32) ta.Indicator {
	t.Helper()
	convert := func(value float64) num.Num {
		if math.IsNaN(value) {
			return num.NaN()
		}
		if decimalPrecision == 0 {
			return num.Double(value)
		}
		parsed, err := num.ParsePrecision(num.Double(value).String(), decimalPrecision)
		if err != nil {
			t.Fatalf("构造十进制收益率失败：%v", err)
		}
		return parsed
	}
	bars := make([]ta.Bar, len(values))
	for i := range bars {
		price := num.Double(float64(i + 1))
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(0)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatalf("构造行情失败：%v", err)
	}
	return series.Map(0, func(i int, _ ta.Bar) num.Num { return convert(values[i]) })
}

// onlineConfigured 对应上游 configured 辅助的默认参数组合。
func onlineConfigured(t *testing.T, returns ta.Indicator, maximumRunLength, topRunLengthCount,
	minimumObservationCount, recentChangeWindow int) *ta.OnlineChangePointForecastStateIndicator {
	t.Helper()
	indicator, err := ta.NewOnlineChangePointForecastStateBuilder(returns).MaximumRunLength(maximumRunLength).
		TopRunLengthCount(topRunLengthCount).MinimumObservationCount(minimumObservationCount).
		RecentChangeWindow(recentChangeWindow).Build()
	if err != nil {
		t.Fatalf("构造变点状态指标失败：%v", err)
	}
	return indicator
}

// onlineProbSum 返回后验概率之和。
func onlineProbSum(state ta.OnlineChangePointForecastState) float64 {
	total := 0.0
	for _, posterior := range state.TopRunLengths {
		total += posterior.Probability.Float64()
	}
	return total
}

// onlineFindByRunLength 返回指定运行长度的后验分量。
func onlineFindByRunLength(t *testing.T, state ta.OnlineChangePointForecastState, runLength int) ta.RunLengthPosterior {
	t.Helper()
	for _, posterior := range state.TopRunLengths {
		if posterior.RunLength == runLength {
			return posterior
		}
	}
	t.Fatalf("缺少运行长度 %d 的后验分量", runLength)
	return ta.RunLengthPosterior{}
}

// onlineAssertOrdered 断言后验按概率降序排列。
func onlineAssertOrdered(t *testing.T, state ta.OnlineChangePointForecastState) {
	t.Helper()
	for i := 1; i < len(state.TopRunLengths); i++ {
		previous, current := state.TopRunLengths[i-1], state.TopRunLengths[i]
		if previous.Probability.Float64() < current.Probability.Float64() {
			t.Fatalf("后验未按概率降序：%d(%s) 之后出现 %d(%s)",
				previous.RunLength, previous.Probability.String(), current.RunLength, current.Probability.String())
		}
	}
}

func TestOnlineConstantRegimeProducesNormalizedDeterministicPosterior(t *testing.T) {
	values := make([]float64, 30)
	for i := range values {
		values[i] = 0.01
	}
	indicator := onlineConfigured(t, onlineFixture(t, values, 0), 20, 21, 5, 5)

	state := indicator.Value(19)

	if indicator.RecentChangeWindow() != 5 {
		t.Errorf("近期变化窗口为 %d，应为 5", indicator.RecentChangeWindow())
	}
	if indicator.UnstableBars() != 4 {
		t.Errorf("预热长度为 %d，应为 4", indicator.UnstableBars())
	}
	if !state.IsStable() {
		t.Fatal("常值序列的变点状态应稳定")
	}
	if state.Moments.ObservationCount != 20 {
		t.Errorf("观测数为 %d，应为 20", state.Moments.ObservationCount)
	}
	if len(state.TopRunLengths) != 21 {
		t.Fatalf("后验分量数为 %d，应为 21", len(state.TopRunLengths))
	}
	if total := onlineProbSum(state); math.Abs(total-1) > 1e-12 {
		t.Errorf("后验概率之和为 %.17g，应为 1", total)
	}
	zeroRunLength := onlineFindByRunLength(t, state, 0)
	if probability := zeroRunLength.Probability.Float64(); math.Abs(probability-0.01) > 1e-12 {
		t.Errorf("零运行长度概率为 %.17g，应为 0.01", probability)
	}
	if state.RecentChangeProbability.Float64() >= 0.2 {
		t.Errorf("常值序列的近期变化概率 %.17g 应小于 0.2", state.RecentChangeProbability.Float64())
	}
	onlineAssertOrdered(t, state)
}

func TestOnlineRunLengthZeroRetainsPriorWhileGrowthIncludesObservation(t *testing.T) {
	indicator, err := ta.NewOnlineChangePointForecastStateBuilder(onlineFixture(t, []float64{0.25}, 0)).
		MinimumObservationCount(1).MaximumRunLength(4).TopRunLengthCount(2).RecentChangeWindow(1).Build()
	if err != nil {
		t.Fatalf("构造变点状态指标失败：%v", err)
	}

	state := indicator.Value(0)

	if !state.IsStable() {
		t.Fatal("变点状态应稳定")
	}
	resetComponent := onlineFindByRunLength(t, state, 0)
	growthComponent := onlineFindByRunLength(t, state, 1)
	expectedGrowthMean := 0.25 / 1.0001
	expectedGrowthScale := 1e-4 + 1e-4/(2*1.0001)*0.25*0.25
	if mean := resetComponent.Mean.Float64(); math.Abs(mean) > 1e-12 {
		t.Errorf("重置分量均值为 %.17g，应为 0", mean)
	}
	if variance := resetComponent.Variance.Float64(); math.Abs(variance-1e-4) > 1e-12 {
		t.Errorf("重置分量方差为 %.17g，应为 1e-4", variance)
	}
	if mean := growthComponent.Mean.Float64(); math.Abs(mean-expectedGrowthMean) > 1e-12 {
		t.Errorf("增长分量均值为 %.17g，应为 %.17g", mean, expectedGrowthMean)
	}
	if variance := growthComponent.Variance.Float64(); math.Abs(variance-expectedGrowthScale/1.5) > 1e-12 {
		t.Errorf("增长分量方差为 %.17g，应为 %.17g", variance, expectedGrowthScale/1.5)
	}
	if resetComponent.Mean.Equal(growthComponent.Mean) {
		t.Error("重置与增长分量的均值应不同")
	}
}

func TestOnlineSharpMeanShiftRaisesRecentChangeProbability(t *testing.T) {
	values := make([]float64, 80)
	for i := range values {
		if i >= 40 {
			values[i] = 0.08
		}
	}
	indicator, err := ta.NewOnlineChangePointForecastStateBuilder(onlineFixture(t, values, 0)).
		ExpectedRunLength(100).MaximumRunLength(60).TopRunLengthCount(8).MinimumObservationCount(10).
		RecentChangeWindow(5).PriorMeanPrecision(1).PriorShape(2).PriorScale(0.001).Build()
	if err != nil {
		t.Fatalf("构造变点状态指标失败：%v", err)
	}

	beforeShift := indicator.Value(39).RecentChangeProbability.Float64()
	afterShift := indicator.Value(42).RecentChangeProbability.Float64()

	if afterShift <= beforeShift*2 {
		t.Errorf("均值突变后近期变化概率 %.17g 应大于突变前 %.17g 的两倍", afterShift, beforeShift)
	}
	if indicator.Value(42).MostLikelyRunLength > 5 {
		t.Errorf("突变后最可能运行长度为 %d，应不超过 5", indicator.Value(42).MostLikelyRunLength)
	}
}

func TestOnlineHardTruncationRenormalizesRetainedPosterior(t *testing.T) {
	values := make([]float64, 30)
	for i := range values {
		values[i] = 0.02 * math.Sin(float64(i))
	}
	indicator := onlineConfigured(t, onlineFixture(t, values, 0), 5, 6, 3, 3)

	state := indicator.Value(29)

	if !state.IsStable() {
		t.Fatal("变点状态应稳定")
	}
	if len(state.TopRunLengths) != 6 {
		t.Fatalf("后验分量数为 %d，应为 6", len(state.TopRunLengths))
	}
	for _, posterior := range state.TopRunLengths {
		if posterior.RunLength > 5 {
			t.Errorf("截断后仍出现运行长度 %d", posterior.RunLength)
		}
	}
	if total := onlineProbSum(state); math.Abs(total-1) > 1e-12 {
		t.Errorf("截断后后验概率之和为 %.17g，应为 1", total)
	}
	onlineAssertOrdered(t, state)
}

func TestOnlineLogSpaceFilterSurvivesHighDynamicRangeObservations(t *testing.T) {
	values := make([]float64, 30)
	for i := range values {
		if i%2 == 0 {
			values[i] = 1e140
		} else {
			values[i] = -1e140
		}
	}
	indicator := onlineConfigured(t, onlineFixture(t, values, 0), 20, 5, 5, 3)

	state := indicator.Value(29)

	if !state.IsStable() {
		t.Fatal("高动态范围观测下变点状态应稳定")
	}
	if state.Moments.Variance.Float64() <= 0 {
		t.Errorf("方差 %.17g 应为正", state.Moments.Variance.Float64())
	}
	probability := state.RecentChangeProbability.Float64()
	if math.IsNaN(probability) || math.IsInf(probability, 0) {
		t.Errorf("近期变化概率 %.17g 应有限", probability)
	}
}

func TestOnlineFinitePosteriorArithmeticAvoidsIntermediateOverflow(t *testing.T) {
	largeScale, err := ta.NewOnlineChangePointForecastStateBuilder(onlineFixture(t, []float64{0.1}, 0)).
		MinimumObservationCount(1).PriorMeanPrecision(1).PriorShape(100).PriorScale(1e308).Build()
	if err != nil {
		t.Fatalf("构造大尺度变点指标失败：%v", err)
	}
	largeMean, err := ta.NewOnlineChangePointForecastStateBuilder(onlineFixture(t, []float64{1e308}, 0)).
		MinimumObservationCount(1).PriorMean(1e308).PriorMeanPrecision(2).PriorScale(1).Build()
	if err != nil {
		t.Fatalf("构造大均值变点指标失败：%v", err)
	}
	scaledDifference, err := ta.NewOnlineChangePointForecastStateBuilder(onlineFixture(t, []float64{1e160}, 0)).
		MinimumObservationCount(1).PriorMean(-1e160).PriorMeanPrecision(1e-20).PriorScale(1).Build()
	if err != nil {
		t.Fatalf("构造大差值变点指标失败：%v", err)
	}

	largeScaleState := largeScale.Value(0)
	largeMeanState := largeMean.Value(0)
	scaledDifferenceState := scaledDifference.Value(0)

	for name, state := range map[string]ta.OnlineChangePointForecastState{
		"大尺度": largeScaleState, "大均值": largeMeanState, "尺度差": scaledDifferenceState,
	} {
		if !state.IsStable() {
			t.Errorf("%s 场景的变点状态应稳定", name)
		}
	}
	for name, value := range map[string]float64{
		"大尺度方差": largeScaleState.Moments.Variance.Float64(),
		"大均值":   largeMeanState.Mean().Float64(),
		"尺度差方差": scaledDifferenceState.Moments.Variance.Float64(),
	} {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			t.Errorf("%s = %.17g 应有限", name, value)
		}
	}
}

func TestOnlinePosteriorVarianceUnderflowReturnsUnavailable(t *testing.T) {
	indicator, err := ta.NewOnlineChangePointForecastStateBuilder(onlineFixture(t, []float64{0, 0, 0, 0}, 0)).
		MaximumRunLength(4).TopRunLengthCount(5).MinimumObservationCount(1).RecentChangeWindow(1).
		PriorShape(1.1).PriorScale(math.SmallestNonzeroFloat64).Build()
	if err != nil {
		t.Fatalf("构造变点状态指标失败：%v", err)
	}

	if !indicator.Value(0).IsStable() {
		t.Error("首个观测的变点状态应稳定")
	}
	if indicator.Value(3).IsStable() {
		t.Error("方差下溢后状态不应稳定")
	}
	if variance := indicator.Value(3).Moments.Variance.Float64(); !math.IsNaN(variance) {
		t.Errorf("下溢后方差 %.17g 应为 NaN", variance)
	}
}

func TestOnlineUnderflowedPublishedProbabilityTopOnlyRemainsUsable(t *testing.T) {
	values := make([]float64, 80)
	for i := range values {
		if i >= 40 {
			values[i] = 1e140
		} else {
			values[i] = -1e140
		}
	}
	returns := onlineFixture(t, values, 0)
	topOnly := onlineConfigured(t, returns, 60, 5, 5, 3)
	complete := onlineConfigured(t, returns, 60, 61, 5, 3)

	if !topOnly.Value(79).IsStable() {
		t.Error("仅保留前五后验时状态应稳定")
	}
	if complete.Value(79).IsStable() {
		t.Error("发布概率下溢的完整后验状态不应稳定")
	}
}

func TestOnlineCompletePosteriorAvailableAtLowDecimalPrecision(t *testing.T) {
	values := make([]float64, 30)
	for i := range values {
		values[i] = 0.01
	}
	returns := onlineFixture(t, values, 3)
	complete, err := ta.NewOnlineChangePointForecastStateBuilder(returns).MaximumRunLength(20).
		TopRunLengthCount(21).MinimumObservationCount(5).RecentChangeWindow(5).Build()
	if err != nil {
		t.Fatalf("构造完整后验变点指标失败：%v", err)
	}
	partial, err := ta.NewOnlineChangePointForecastStateBuilder(returns).MaximumRunLength(20).
		TopRunLengthCount(5).MinimumObservationCount(5).RecentChangeWindow(5).Build()
	if err != nil {
		t.Fatalf("构造部分后验变点指标失败：%v", err)
	}

	state := complete.Value(19)
	partialState := partial.Value(19)

	if !state.IsStable() {
		t.Fatal("低精度下完整后验状态应稳定")
	}
	if len(state.TopRunLengths) != 21 {
		t.Errorf("完整后验分量数为 %d，应为 21", len(state.TopRunLengths))
	}
	if total := onlineProbSum(state); math.Abs(total-1) > 0.01 {
		t.Errorf("完整后验概率之和为 %.17g，应接近 1", total)
	}
	if !partialState.IsStable() {
		t.Fatal("低精度下部分后验状态应稳定")
	}
	if len(partialState.TopRunLengths) != 5 {
		t.Errorf("部分后验分量数为 %d，应为 5", len(partialState.TopRunLengths))
	}
}

func TestOnlineInvalidInputResetsAndRequiresCompleteWarmupAgain(t *testing.T) {
	values := []float64{0.01, 0.02, 0.03, 0.04, 0.05, math.NaN(), 0.06, 0.07, 0.08, 0.09, 0.10}
	indicator := onlineConfigured(t, onlineFixture(t, values, 0), 10, 5, 4, 2)

	if !indicator.Value(4).IsStable() {
		t.Error("NaN 之前的状态应稳定")
	}
	if indicator.Value(5).IsStable() {
		t.Error("NaN 输入应使状态不稳定")
	}
	if count := indicator.Value(5).Moments.ObservationCount; count != 0 {
		t.Errorf("NaN 之后的观测数为 %d，应为 0", count)
	}
	if indicator.Value(8).IsStable() {
		t.Error("重新预热期间不应稳定")
	}
	if count := indicator.Value(8).Moments.ObservationCount; count != 3 {
		t.Errorf("第 8 根的观测数为 %d，应为 3", count)
	}
	if !indicator.Value(9).IsStable() {
		t.Error("重新满足最小观测数后应稳定")
	}
	if count := indicator.Value(9).Moments.ObservationCount; count != 4 {
		t.Errorf("第 9 根的观测数为 %d，应为 4", count)
	}
}

func TestOnlinePrimitiveUnderflowResetsTheValidRun(t *testing.T) {
	underflow, err := num.ParsePrecision("1E-10000", 40)
	if err != nil {
		t.Fatalf("构造下溢收益率失败：%v", err)
	}
	bars := make([]ta.Bar, 5)
	for i := range bars {
		price := num.Double(float64(i + 1))
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(0)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatalf("构造行情失败：%v", err)
	}
	returns := series.Map(0, func(i int, _ ta.Bar) num.Num {
		if i == 3 {
			return underflow
		}
		zero, _ := num.ParsePrecision("0.01", 40)
		return zero
	})
	indicator := onlineConfigured(t, returns, 10, 5, 3, 2)

	if count := indicator.Value(3).Moments.ObservationCount; count != 0 {
		t.Errorf("下溢观测的计数为 %d，应为 0", count)
	}
	if indicator.Value(4).IsStable() {
		t.Error("下溢重置后的首根不应稳定")
	}
	if count := indicator.Value(4).Moments.ObservationCount; count != 1 {
		t.Errorf("下溢后首根的观测数为 %d，应为 1", count)
	}
}

func TestOnlineFutureSuffixDoesNotChangeEarlierState(t *testing.T) {
	prefix := make([]float64, 30)
	for i := range prefix {
		prefix[i] = 0.01 * math.Cos(float64(i)*0.3)
	}
	extended := append(append([]float64(nil), prefix...), 0.5, 0.5, 0.5, 0.5)

	prefixState := onlineConfigured(t, onlineFixture(t, prefix, 0), 20, 5, 5, 3).Value(29)
	extendedState := onlineConfigured(t, onlineFixture(t, extended, 0), 20, 5, 5, 3).Value(29)

	if prefixState.MostLikelyRunLength != extendedState.MostLikelyRunLength {
		t.Errorf("未来后缀不应改变最可能运行长度：%d vs %d",
			prefixState.MostLikelyRunLength, extendedState.MostLikelyRunLength)
	}
	if !prefixState.RecentChangeProbability.Equal(extendedState.RecentChangeProbability) {
		t.Errorf("未来后缀不应改变近期变化概率：%s vs %s",
			prefixState.RecentChangeProbability.String(), extendedState.RecentChangeProbability.String())
	}
	if !prefixState.Mean().Equal(extendedState.Mean()) || !prefixState.Variance().Equal(extendedState.Variance()) {
		t.Error("未来后缀不应改变均值或方差")
	}
}
