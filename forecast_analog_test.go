package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 按 ta4j 上游 AnalogReturnProjectionIndicatorTest 的方式测试相似收益率预测：
// 固定收益率与固定状态矩构造小场景，断言行为与数学性质，不依赖外部基准。

// analogFixture 是固定收益率与固定状态均值的最小状态指标夹具。
type analogFixture struct {
	series  *ta.Series
	returns ta.Indicator
	means   []num.Num
}

func (f *analogFixture) Value(index int) ta.ReturnForecastState {
	zero := f.means[index].FromFloat(0)
	moments, err := ta.StableReturnMoments(index, 1, ta.LogarithmicReturn, f.means[index], zero, zero)
	if err != nil {
		panic(err)
	}
	state, err := ta.NewReturnForecastState(moments)
	if err != nil {
		panic(err)
	}
	return state
}

func (f *analogFixture) UnstableBars() int                             { return 0 }
func (f *analogFixture) RestartsAfterHeadAdvance() bool                { return false }
func (f *analogFixture) ReturnIndicator() ta.Indicator                 { return f.returns }
func (f *analogFixture) ReturnRepresentation() ta.ReturnRepresentation { return ta.LogarithmicReturn }
func (f *analogFixture) Series() *ta.Series                            { return f.series }

// newAnalogFixture 构造常价行情，收益率与状态均值取自给定数组；double 为假时
// 用三位小数精度的十进制数（对应上游 DecimalNumFactory.getInstance(3)）。
func newAnalogFixture(t *testing.T, returns, stateMeans []float64, double bool) *analogFixture {
	t.Helper()
	convert := func(value float64) num.Num { return num.Double(value) }
	if !double {
		convert = func(value float64) num.Num {
			parsed, err := num.ParsePrecision(num.Double(value).String(), 3)
			if err != nil {
				t.Fatalf("构造十进制状态失败：%v", err)
			}
			return parsed
		}
	}
	bars := make([]ta.Bar, len(returns))
	for i := range bars {
		price := num.Double(100)
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(0)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatalf("构造行情失败：%v", err)
	}
	means := make([]num.Num, len(stateMeans))
	for i, mean := range stateMeans {
		means[i] = convert(mean)
	}
	return &analogFixture{series: series,
		returns: series.Map(0, func(i int, _ ta.Bar) num.Num { return convert(returns[i]) }),
		means:   means}
}

// analogBuilder 快捷构造相似预测构建器。
func analogBuilder(t *testing.T, states ta.TypedReturnForecastStateIndicator[ta.ReturnForecastState]) *ta.AnalogReturnProjectionBuilder[ta.ReturnForecastState] {
	t.Helper()
	builder, err := ta.NewAnalogReturnProjectionBuilder(states)
	if err != nil {
		t.Fatalf("构造相似预测构建器失败：%v", err)
	}
	return builder
}

// analogNumEquals 在数值域内断言相等：双精度允许相对误差 1e-12。
func analogNumEquals(t *testing.T, name string, got num.Num, want float64) {
	t.Helper()
	left := got.Float64()
	if math.Abs(left-want) > 1e-12*math.Max(math.Abs(want), 1) {
		t.Errorf("%s = %s，应为 %.17g", name, got.String(), want)
	}
}

// analogSupportEmpirical 断言预测来源为指定样本数的经验支持。
func analogSupportEmpirical(t *testing.T, support ta.ForecastSupport, count int) {
	t.Helper()
	if support.Kind() != ta.ForecastSupportEmpirical || support.Count() != count {
		t.Errorf("预测支持应为经验(%d)，实际 %v", count, support)
	}
}

func TestAnalogDefaultsComposeWithEwmaState(t *testing.T) {
	bars := make([]ta.Bar, 300)
	for i := range bars {
		price := num.Double(100)
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(0)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatalf("构造行情失败：%v", err)
	}
	logReturns := series.Close().LogReturn(1)
	states := ta.NewEWMAReturnForecastStateIndicator(logReturns)
	builder, err := ta.NewAnalogReturnProjectionBuilder(states)
	if err != nil {
		t.Fatalf("构造相似预测构建器失败：%v", err)
	}
	projection, err := builder.Build()
	if err != nil {
		t.Fatalf("构造相似预测失败：%v", err)
	}

	forecast := projection.Value(series.Len() - 1)

	if !forecast.Stable {
		t.Fatal("常价序列的默认相似预测应稳定")
	}
	if projection.GetHorizon() != 1 {
		t.Errorf("默认步长为 %d，应为 1", projection.GetHorizon())
	}
	if states.ReturnRepresentation() != ta.LogarithmicReturn {
		t.Error("收益率表示应为对数收益率")
	}
	analogSupportEmpirical(t, forecast.Support(), 30)
	analogNumEquals(t, "mean", forecast.Mean, 0)
	analogNumEquals(t, "standardDeviation", forecast.StandardDeviation, 0)
}

func TestAnalogExplicitReturnBuilderComposesWithCustomState(t *testing.T) {
	fixture := newAnalogFixture(t, []float64{0, 5, 7, 0}, []float64{100, 0, 1, 0}, true)
	projection, err := analogBuilder(t, fixture).LookbackBarCount(3).NeighborCount(1).MinimumNeighborCount(1).
		StandardizeFeatures(false).Build()
	if err != nil {
		t.Fatalf("构造相似预测失败：%v", err)
	}

	forecast := projection.Value(3)

	if !forecast.Stable {
		t.Fatal("相似预测应稳定")
	}
	analogNumEquals(t, "mean", forecast.Mean, 7)
}

func TestAnalogWeightedSummaryUsesNormalizedExponentialDistanceWeights(t *testing.T) {
	fixture := newAnalogFixture(t, []float64{0, 0, 0, 0, 10, 20}, []float64{100, 100, 100, 0, 1, 0}, true)
	projection, err := analogBuilder(t, fixture).LookbackBarCount(5).NeighborCount(2).MinimumNeighborCount(2).
		StandardizeFeatures(false).Quantiles(.05, .5, .95).Build()
	if err != nil {
		t.Fatalf("构造相似预测失败：%v", err)
	}

	forecast := projection.Value(5)

	distantWeight := math.Exp(-1)
	expectedMean := (10 + 20*distantWeight) / (1 + distantWeight)
	nearWeight := 1 / (1 + distantWeight)
	farWeight := 1 - nearWeight
	expectedVariance := nearWeight*math.Pow(10-expectedMean, 2) + farWeight*math.Pow(20-expectedMean, 2)
	if !forecast.Stable {
		t.Fatal("相似预测应稳定")
	}
	analogNumEquals(t, "mean", forecast.Mean, expectedMean)
	analogNumEquals(t, "standardDeviation", forecast.StandardDeviation, math.Sqrt(expectedVariance))
	analogNumEquals(t, "median", forecast.Median, 10)
	analogNumEquals(t, "quantile(0.05)", forecast.Quantile(.05), 10)
	analogNumEquals(t, "quantile(0.95)", forecast.Quantile(.95), 20)
}

func TestAnalogDispersionAvailableWhenFiniteReturnSquaresOverflow(t *testing.T) {
	extreme := newAnalogFixture(t, []float64{0, 1e308, -1e308, 0}, []float64{0, 0, 100, 0}, true)
	extremeProjection, err := analogBuilder(t, extreme).LookbackBarCount(3).NeighborCount(2).MinimumNeighborCount(2).
		StandardizeFeatures(false).Build()
	if err != nil {
		t.Fatalf("构造极端相似预测失败：%v", err)
	}
	control := newAnalogFixture(t, []float64{0, 10, -10, 0}, []float64{0, 0, 100, 0}, true)
	controlProjection, err := analogBuilder(t, control).LookbackBarCount(3).NeighborCount(2).MinimumNeighborCount(2).
		StandardizeFeatures(false).Build()
	if err != nil {
		t.Fatalf("构造对照相似预测失败：%v", err)
	}

	extremeForecast := extremeProjection.Value(3)
	controlForecast := controlProjection.Value(3)

	if !extremeForecast.Stable || !controlForecast.Stable {
		t.Fatal("两个相似预测都应稳定")
	}
	analogNumEquals(t, "extreme.mean", extremeForecast.Mean, 0)
	analogNumEquals(t, "extreme.standardDeviation", extremeForecast.StandardDeviation, 1e308)
	analogNumEquals(t, "control.standardDeviation", controlForecast.StandardDeviation, 10)
}

func TestAnalogTiesUseEarlierCandidateIndex(t *testing.T) {
	fixture := newAnalogFixture(t, []float64{0, 0, 5, 9}, []float64{100, -1, 1, 0}, true)
	projection, err := analogBuilder(t, fixture).LookbackBarCount(2).NeighborCount(1).MinimumNeighborCount(1).
		StandardizeFeatures(false).Build()
	if err != nil {
		t.Fatalf("构造相似预测失败：%v", err)
	}

	forecast := projection.Value(3)

	if !forecast.Stable {
		t.Fatal("相似预测应稳定")
	}
	analogNumEquals(t, "mean", forecast.Mean, 5)
	if forecast.SampleCount != 1 {
		t.Errorf("样本数为 %d，应为 1", forecast.SampleCount)
	}
}

func TestAnalogStandardizationFitOnHistoricalCandidatesOnly(t *testing.T) {
	fixture := newAnalogFixture(t, []float64{0, 0, 0, 10}, []float64{100, 0, 10, 100}, true)
	projection, err := analogBuilder(t, fixture).LookbackBarCount(2).NeighborCount(2).MinimumNeighborCount(2).Build()
	if err != nil {
		t.Fatalf("构造相似预测失败：%v", err)
	}

	forecast := projection.Value(3)

	if !forecast.Stable {
		t.Fatal("相似预测应稳定")
	}
	analogNumEquals(t, "mean", forecast.Mean, 10/(1+math.Exp(-2)))
}

func TestAnalogDisablingStandardizationSkipsTrainingMomentOverflow(t *testing.T) {
	fixture := newAnalogFixture(t, []float64{0, 1, 2}, []float64{-1e154, 1e154, 0}, true)
	projection, err := analogBuilder(t, fixture).LookbackBarCount(2).NeighborCount(2).MinimumNeighborCount(2).
		StandardizeFeatures(false).Build()
	if err != nil {
		t.Fatalf("构造相似预测失败：%v", err)
	}

	forecast := projection.Value(2)

	if !forecast.Stable {
		t.Fatal("相似预测应稳定")
	}
	analogNumEquals(t, "mean", forecast.Mean, 1.5)
}

func TestAnalogExcludesCandidatesWhoseFullHorizonHasNotMatured(t *testing.T) {
	fixture := newAnalogFixture(t, []float64{0, 0, 0, 3, 4, 92}, []float64{100, 10, 1, 0, 0, 0}, true)
	projection, err := analogBuilder(t, fixture).Horizon(2).LookbackBarCount(3).NeighborCount(1).MinimumNeighborCount(1).
		StandardizeFeatures(false).Build()
	if err != nil {
		t.Fatalf("构造相似预测失败：%v", err)
	}

	forecast := projection.Value(4)

	if !forecast.Stable {
		t.Fatal("相似预测应稳定")
	}
	analogNumEquals(t, "mean", forecast.Mean, 7)
}

func TestAnalogDecisionForecastInvariantToFutureSuffix(t *testing.T) {
	prefix := newAnalogFixture(t, []float64{0, 1, 2, 3, 4}, []float64{4, 3, 2, 1, 0}, true)
	extended := newAnalogFixture(t, []float64{0, 1, 2, 3, 4, 500, -500}, []float64{4, 3, 2, 1, 0, -100, 100}, true)
	prefixProjection, err := analogBuilder(t, prefix).LookbackBarCount(4).NeighborCount(2).MinimumNeighborCount(2).Build()
	if err != nil {
		t.Fatalf("构造前缀相似预测失败：%v", err)
	}
	extendedProjection, err := analogBuilder(t, extended).LookbackBarCount(4).NeighborCount(2).MinimumNeighborCount(2).Build()
	if err != nil {
		t.Fatalf("构造扩展相似预测失败：%v", err)
	}

	expected := prefixProjection.Value(4)
	actual := extendedProjection.Value(4)

	if expected.Support().Kind() != actual.Support().Kind() || expected.Support().Count() != actual.Support().Count() {
		t.Errorf("未来后缀不应改变预测支持：%v vs %v", expected.Support(), actual.Support())
	}
	if !expected.Mean.Equal(actual.Mean) {
		t.Errorf("未来后缀不应改变均值：%s vs %s", expected.Mean.String(), actual.Mean.String())
	}
	if !expected.Quantile(.05).Equal(actual.Quantile(.05)) || !expected.Quantile(.95).Equal(actual.Quantile(.95)) {
		t.Error("未来后缀不应改变分位数")
	}
}

func TestAnalogCollapsedNeighborReturnsProduceZeroDispersion(t *testing.T) {
	fixture := newAnalogFixture(t, []float64{0, 0, 0, 0, 0}, []float64{4, 3, 2, 1, 0}, true)
	projection, err := analogBuilder(t, fixture).LookbackBarCount(4).NeighborCount(2).MinimumNeighborCount(2).Build()
	if err != nil {
		t.Fatalf("构造相似预测失败：%v", err)
	}

	forecast := projection.Value(4)

	if !forecast.Stable {
		t.Fatal("相似预测应稳定")
	}
	analogNumEquals(t, "mean", forecast.Mean, 0)
	analogNumEquals(t, "median", forecast.Median, 0)
	analogNumEquals(t, "standardDeviation", forecast.StandardDeviation, 0)
}

func TestAnalogCollapsedNonzeroReturnsCoherentAtLowDecimalPrecision(t *testing.T) {
	fixture := newAnalogFixture(t, []float64{0.123, 0.123, 0.123, 0.123, 0.123}, []float64{4, 3, 2, 1, 0}, false)
	projection, err := analogBuilder(t, fixture).LookbackBarCount(4).NeighborCount(2).MinimumNeighborCount(2).Build()
	if err != nil {
		t.Fatalf("构造相似预测失败：%v", err)
	}

	forecast := projection.Value(4)

	if !forecast.Stable {
		t.Fatal("相似预测应稳定")
	}
	analogNumEquals(t, "mean", forecast.Mean, 0.123)
	analogNumEquals(t, "median", forecast.Median, 0.123)
	analogNumEquals(t, "standardDeviation", forecast.StandardDeviation, 0)
}

func TestAnalogCollapsedThreeNeighborReturnsExactlyCoherent(t *testing.T) {
	fixture := newAnalogFixture(t, []float64{0, 5, 5, 5, 0}, []float64{0, 0, 0, 100, 0}, true)
	projection, err := analogBuilder(t, fixture).LookbackBarCount(4).NeighborCount(3).MinimumNeighborCount(3).
		StandardizeFeatures(false).Build()
	if err != nil {
		t.Fatalf("构造相似预测失败：%v", err)
	}

	forecast := projection.Value(4)

	if !forecast.Stable {
		t.Fatal("相似预测应稳定")
	}
	analogSupportEmpirical(t, forecast.Support(), 3)
	analogNumEquals(t, "mean", forecast.Mean, 5)
	analogNumEquals(t, "median", forecast.Median, 5)
	analogNumEquals(t, "standardDeviation", forecast.StandardDeviation, 0)
	analogNumEquals(t, "quantile(0.05)", forecast.Quantile(.05), 5)
	analogNumEquals(t, "quantile(0.95)", forecast.Quantile(.95), 5)
}

func TestAnalogLookbackCountsMaturedCandidateRowsForLongHorizons(t *testing.T) {
	fixture := newAnalogFixture(t, []float64{0, 1, 1, 1, 1, 1}, []float64{0, 0, 0, 0, 0, 0}, true)
	projection, err := analogBuilder(t, fixture).Horizon(5).LookbackBarCount(3).NeighborCount(1).MinimumNeighborCount(1).
		StandardizeFeatures(false).Build()
	if err != nil {
		t.Fatalf("构造相似预测失败：%v", err)
	}

	if projection.Value(4).Stable {
		t.Error("第 4 根的五年步相似预测尚不成熟，不应稳定")
	}
	forecast := projection.Value(5)
	if !forecast.Stable {
		t.Fatal("第 5 根的相似预测应稳定")
	}
	analogSupportEmpirical(t, forecast.Support(), 1)
	analogNumEquals(t, "mean", forecast.Mean, 5)
}

// schemaOnlyExtractor 只声明特征模式，不提供合法提取。
type schemaOnlyExtractor struct {
	schema ta.ForecastFeatureSchema
}

func (e schemaOnlyExtractor) Schema() ta.ForecastFeatureSchema { return e.schema }

func (e schemaOnlyExtractor) ExtractInto(_ ta.ReturnForecastState, _ []float64, _ int) error {
	return nil
}

func TestAnalogInvalidSchemaAndSeriesCompositionRejected(t *testing.T) {
	fixture := newAnalogFixture(t, []float64{0, 1, 2}, []float64{0, 1, 2}, true)

	decimalSchema, err := ta.NewForecastFeatureSchema("test/mean", 1, ta.DecimalReturn,
		[]ta.ForecastFeature{{Name: "mean", Unit: "return"}})
	if err != nil {
		t.Fatalf("构造特征模式失败：%v", err)
	}
	if _, err := analogBuilder(t, fixture).FeatureExtractor(schemaOnlyExtractor{decimalSchema}).Build(); err == nil {
		t.Error("对数收益率状态搭配十进制特征模式应被拒绝")
	}

	otherBars := make([]ta.Bar, 3)
	for i := range otherBars {
		price := num.Double(float64(i + 1))
		otherBars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(0)}
	}
	otherSeries, err := ta.NewSeries(otherBars)
	if err != nil {
		t.Fatalf("构造其他行情失败：%v", err)
	}
	otherReturns := otherSeries.Map(0, func(i int, _ ta.Bar) num.Num { return num.Double(float64(i)) })
	if _, err := ta.NewAnalogReturnProjectionBuilderWithReturn(fixture, otherReturns); err == nil {
		t.Error("收益率指标属于其他行情应被拒绝")
	}
	if _, err := analogBuilder(t, fixture).Horizon(0).Build(); err == nil {
		t.Error("步长为零应被拒绝")
	}
}

func TestAnalogInsufficientUsableNeighborsRemainUnavailable(t *testing.T) {
	fixture := newAnalogFixture(t, []float64{0, 1, math.NaN(), 3}, []float64{0, 1, 2, 3}, true)
	projection, err := analogBuilder(t, fixture).LookbackBarCount(3).NeighborCount(3).MinimumNeighborCount(3).Build()
	if err != nil {
		t.Fatalf("构造相似预测失败：%v", err)
	}

	forecast := projection.Value(3)

	if forecast.Stable {
		t.Error("含 NaN 收益率且邻居不足时预测不应稳定")
	}
	if forecast.SampleCount != 0 {
		t.Errorf("样本数为 %d，应为 0", forecast.SampleCount)
	}
}

func TestAnalogReturnWarmupIncludesEveryRequiredMatureNeighbor(t *testing.T) {
	bars := make([]ta.Bar, 16)
	for i := range bars {
		price := num.Double(100)
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(0)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatalf("构造行情失败：%v", err)
	}
	fixed := &warmupFixture{series: series}
	projection, err := analogBuilder(t, fixed).LookbackBarCount(15).NeighborCount(5).MinimumNeighborCount(5).Build()
	if err != nil {
		t.Fatalf("构造相似预测失败：%v", err)
	}

	if projection.UnstableBars() != 14 {
		t.Errorf("预热长度为 %d，应为 14", projection.UnstableBars())
	}
	if projection.Value(13).Stable {
		t.Error("第 13 根不应稳定")
	}
	if !projection.Value(14).Stable {
		t.Error("第 14 根应稳定")
	}
}

// warmupFixture 提供带十根收益率预热的全零状态，验证预热长度推断。
type warmupFixture struct {
	series *ta.Series
}

func (f *warmupFixture) Value(index int) ta.ReturnForecastState {
	zero := num.Double(0)
	moments, err := ta.StableReturnMoments(index, 1, ta.LogarithmicReturn, zero, zero, zero)
	if err != nil {
		panic(err)
	}
	state, err := ta.NewReturnForecastState(moments)
	if err != nil {
		panic(err)
	}
	return state
}

func (f *warmupFixture) UnstableBars() int                             { return 0 }
func (f *warmupFixture) RestartsAfterHeadAdvance() bool                { return false }
func (f *warmupFixture) ReturnIndicator() ta.Indicator                 { return f.series.Map(10, zeroBarValue) }
func (f *warmupFixture) ReturnRepresentation() ta.ReturnRepresentation { return ta.LogarithmicReturn }
func (f *warmupFixture) Series() *ta.Series                            { return f.series }

func zeroBarValue(_ int, _ ta.Bar) num.Num { return num.Double(0) }
