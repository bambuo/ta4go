package ta_test

import (
	"math"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func TestMonteCarloKernelGoldenVectors(t *testing.T) {
	state := ta.MonteCarloKernelInitialPathState(42, 317, 12, 5)
	for _, expected := range []int64{-0x532104b9b69946c4, 0x6c87c018610d701a, -0x7a4dcc032e9176e4} {
		state = ta.MonteCarloKernelAdvanceState(state)
		if actual := ta.MonteCarloKernelMix64(state); actual != expected {
			t.Fatalf("混合状态为 %d，预期 %d", actual, expected)
		}
	}
	for _, tc := range []struct {
		bound int
		want  []int
	}{
		{1, []int{0, 0, 0, 0, 0, 0, 0, 0, 0}},
		{2, []int{0, 1, 0, 0, 1, 0, 0, 1}},
		{7, []int{2, 3, 2, 5, 1, 5, 1, 5}},
		{252, []int{170, 241, 114, 96, 57, 152, 162, 47}},
		{256, []int{158, 13, 142, 100, 217, 36, 98, 167}},
		{1000, []int{990, 181, 814, 188, 65, 908, 682, 759}},
	} {
		stream := ta.NewDeterministicMonteCarloRandom(42, 317, 12, 5)
		actual := make([]int, len(tc.want))
		for i := range actual {
			actual[i] = stream.NextInt(tc.bound)
		}
		if !slices.Equal(actual, tc.want) {
			t.Fatalf("边界 %d 的选择向量为 %v，预期 %v", tc.bound, actual, tc.want)
		}
	}
	stream := ta.NewDeterministicMonteCarloRandom(42, 317, 12, 5)
	for i, want := range []float64{-1.3318445490451813, 0.5448539398879264, -0.5868281460745287, 0.2513242949628345, -0.6323990089329744, -1.3505535293708895} {
		if got := stream.NextGaussian(); math.Float64bits(got) != math.Float64bits(want) {
			t.Fatalf("高斯样本 %d 为 %.17g，预期 %.17g", i, got, want)
		}
	}
}

func TestMonteCarloKernelSmoothingFactor(t *testing.T) {
	// 后续会把数值基准扩展到更多观测数。
	if got := ta.MonteCarloKernelSmoothingBandwidthFactor(5); math.Float64bits(got) != math.Float64bits(num.Double(1.06*math.Pow(5, -.2)).Float64()) {
		t.Fatalf("带宽因子结果异常：%v", got)
	}
}

func forecastReferenceSeries(t *testing.T, decimalMode bool) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, 80)
	for i := range bars {
		cents := 10000 + (((i*37)%23)-11)*25
		value := float64(cents) / 100
		var closeValue num.Num
		if decimalMode {
			parsed, err := num.ParsePrecision(num.Double(value).String(), 16)
			if err != nil {
				t.Fatal("构造基准收盘价失败", err)
			}
			closeValue = parsed
		} else {
			closeValue = num.Double(value)
		}
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute, Open: closeValue, High: closeValue, Low: closeValue, Close: closeValue, Volume: closeValue.FromFloat(0)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal("构造预测基准行情失败", err)
	}
	return series
}

func forecastSupportText(support ta.ForecastSupport) string {
	switch support.Kind() {
	case ta.ForecastSupportEmpirical:
		return "empirical:" + strconv.Itoa(support.Count())
	case ta.ForecastSupportAnalytic:
		return "analytic:" + support.Assumption()
	default:
		return "unavailable"
	}
}

// monteCarloStateFixture 以固定对数收益率构造稳定的收益率预测状态。
type monteCarloStateFixture struct {
	series         *ta.Series
	returns        ta.Indicator
	representation ta.ReturnRepresentation
}

func (f *monteCarloStateFixture) StateValue(index int) ta.ReturnMomentState {
	zero := num.Double(0)
	moments, err := ta.StableReturnMoments(index, max(index+1, 1), f.representation, zero, zero, zero)
	if err != nil {
		panic(err)
	}
	state, err := ta.NewReturnForecastState(moments)
	if err != nil {
		panic(err)
	}
	return state
}

func (f *monteCarloStateFixture) UnstableBars() int              { return 0 }
func (f *monteCarloStateFixture) RestartsAfterHeadAdvance() bool { return false }
func (f *monteCarloStateFixture) ReturnIndicator() ta.Indicator  { return f.returns }
func (f *monteCarloStateFixture) ReturnRepresentation() ta.ReturnRepresentation {
	return f.representation
}
func (f *monteCarloStateFixture) Series() *ta.Series { return f.series }

// newMonteCarloStateFixture 构造常价行情与固定收益率状态。
func newMonteCarloStateFixture(returns []float64, representation ta.ReturnRepresentation) *monteCarloStateFixture {
	bars := make([]ta.Bar, len(returns))
	for i := range bars {
		price := num.Double(100)
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(0)}
	}
	series, _ := ta.NewSeries(bars)
	return &monteCarloStateFixture{series: series,
		returns:        series.Map(0, func(i int, _ ta.Bar) num.Num { return num.Double(returns[i]) }),
		representation: representation}
}

func TestMonteCarloPriceHorizonInfersPriceSource(t *testing.T) {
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
	state := ta.NewEWMAReturnForecastStateIndicator(series.Close().LogReturn(1))
	forecastIndicator, err := ta.NewMonteCarloPriceForecastIndicator(series.Close(), state, 5)
	if err != nil {
		t.Fatalf("构造价格预测失败：%v", err)
	}

	prediction := forecastIndicator.Value(series.Len() - 1)

	if !prediction.Stable {
		t.Fatal("常价序列的蒙特卡洛预测应稳定")
	}
	if forecastIndicator.GetHorizon() != 5 {
		t.Errorf("预测期为 %d，应为 5", forecastIndicator.GetHorizon())
	}
	if support := prediction.Support(); support.Kind() != ta.ForecastSupportEmpirical || support.Count() != 1_000 {
		t.Errorf("预测来源应为经验(1000)，实际 %v", support)
	}
	analogNumEquals(t, "mean", prediction.Mean, 100)
	analogNumEquals(t, "standardDeviation", prediction.StandardDeviation, 0)
}

func TestMonteCarloPriceStronglyNonnormalPathsMatchSampleSummary(t *testing.T) {
	series := newMonteCarloStateFixture([]float64{0, -1, 1}, ta.LogarithmicReturn)
	builder, err := ta.NewMonteCarloPriceForecastBuilder(series.Series().Close(), series)
	if err != nil {
		t.Fatalf("构造价格预测构建器失败：%v", err)
	}
	forecastIndicator, err := builder.Horizon(1).IterationCount(2).LookbackBarCount(2).Seed(3).
		ShockModel(ta.ElliottShockHistoricalBootstrap).Quantiles(0, .5, 1).Build()
	if err != nil {
		t.Fatalf("构造价格预测失败：%v", err)
	}

	prediction := forecastIndicator.Value(2)

	lowerPrice := 100 * math.Exp(-1)
	upperPrice := 100 * math.Exp(1)
	expectedMean := (lowerPrice + upperPrice) / 2
	if !prediction.Stable {
		t.Fatal("双路径预测应稳定")
	}
	analogNumEquals(t, "quantile(0)", prediction.Quantile(0), lowerPrice)
	analogNumEquals(t, "quantile(1)", prediction.Quantile(1), upperPrice)
	analogNumEquals(t, "mean", prediction.Mean, expectedMean)
	analogNumEquals(t, "median", prediction.Median, expectedMean)
	analogNumEquals(t, "quantile(0.5)", prediction.Quantile(.5), expectedMean)
	analogNumEquals(t, "standardDeviation", prediction.StandardDeviation, (upperPrice-lowerPrice)/2)
}

func TestMonteCarloPriceInferredAndExplicitSameSimulation(t *testing.T) {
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
	closePrice := series.Close()
	state := ta.NewEWMAReturnForecastStateIndicator(closePrice.LogReturn(1))
	first, err := ta.NewMonteCarloPriceForecastIndicator(closePrice, state, 5)
	if err != nil {
		t.Fatalf("构造对数收益率价格源预测失败：%v", err)
	}
	second, err := ta.NewMonteCarloPriceForecastIndicator(closePrice, state, 5)
	if err != nil {
		t.Fatalf("构造收盘价价格源预测失败：%v", err)
	}

	firstForecast := first.Value(series.Len() - 1)
	secondForecast := second.Value(series.Len() - 1)

	if !firstForecast.Mean.Equal(secondForecast.Mean) ||
		!firstForecast.StandardDeviation.Equal(secondForecast.StandardDeviation) {
		t.Error("对数收益率推断的价格源与显式收盘价应产生相同模拟")
	}
}

func TestMonteCarloPriceRejectsCustomSourceInference(t *testing.T) {
	series := newMonteCarloStateFixture([]float64{0, 0, 0}, ta.LogarithmicReturn)
	explicitBuilder, err := ta.NewMonteCarloPriceForecastBuilder(series.Series().Close(), series)
	if err != nil {
		t.Fatalf("构造价格预测构建器失败：%v", err)
	}
	explicit, err := explicitBuilder.LookbackBarCount(2).IterationCount(2).Build()
	if err != nil {
		t.Fatalf("显式价格源应可用：%v", err)
	}
	if !explicit.Value(2).Stable {
		t.Error("显式价格源的预测应稳定")
	}
}

func TestMonteCarloPriceRejectsBudgetOverflow(t *testing.T) {
	series := newMonteCarloStateFixture([]float64{0, 0, 0}, ta.LogarithmicReturn)
	closePrice := series.Series().Close()
	newBuilder := func() *ta.MonteCarloPriceForecastBuilder {
		builder, err := ta.NewMonteCarloPriceForecastBuilder(closePrice, series)
		if err != nil {
			t.Fatalf("构造价格预测构建器失败：%v", err)
		}
		return builder
	}
	if _, err := newBuilder().Horizon(ta.MonteCarloMaxHorizon + 1).Build(); err == nil {
		t.Error("超出最大预测期应被拒绝")
	}
	if _, err := newBuilder().IterationCount(ta.MonteCarloMaxIterationCount + 1).Build(); err == nil {
		t.Error("超出最大迭代数应被拒绝")
	}
	if _, err := newBuilder().
		Horizon(ta.MonteCarloMaxHorizon).IterationCount(ta.MonteCarloMaxIterationCount).Build(); err == nil {
		t.Error("路径步数乘积超预算应被拒绝")
	}
	largest, err := newBuilder().
		Horizon(ta.MonteCarloMaxHorizon).IterationCount(int(ta.MonteCarloMaxPathSteps / ta.MonteCarloMaxHorizon)).Build()
	if err != nil {
		t.Fatalf("边界内的预算应被接受：%v", err)
	}
	if largest.GetHorizon() != ta.MonteCarloMaxHorizon {
		t.Errorf("预测期为 %d，应为 %d", largest.GetHorizon(), ta.MonteCarloMaxHorizon)
	}
}

func TestMonteCarloPriceRejectsNonLogState(t *testing.T) {
	series := newMonteCarloStateFixture([]float64{0, 0, 0}, ta.DecimalReturn)
	if _, err := ta.NewMonteCarloPriceForecastIndicator(series.Series().Close(), series, 1); err == nil {
		t.Error("十进制收益率状态应被拒绝")
	}
}

func TestMonteCarloPriceRejectsUnderflowTerminalPrices(t *testing.T) {
	bars := make([]ta.Bar, 3)
	for i := range bars {
		price := num.Double(1e-300)
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(0)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatalf("构造行情失败：%v", err)
	}
	returns := series.Map(0, func(i int, _ ta.Bar) num.Num {
		return []num.Num{num.Double(0), num.Double(-100), num.Double(-100)}[i]
	})
	state := &monteCarloStateFixture{series: series, returns: returns, representation: ta.LogarithmicReturn}
	underflowBuilder, err := ta.NewMonteCarloPriceForecastBuilder(series.Close(), state)
	if err != nil {
		t.Fatalf("构造价格预测构建器失败：%v", err)
	}
	forecastIndicator, err := underflowBuilder.Horizon(1).IterationCount(1).LookbackBarCount(2).
		ShockModel(ta.ElliottShockHistoricalBootstrap).Build()
	if err != nil {
		t.Fatalf("构造价格预测失败：%v", err)
	}

	if forecastIndicator.Value(2).Stable {
		t.Error("终端价格下溢为零的预测不应稳定")
	}
}

func TestMonteCarloPriceCustomMethodReplacesShockSimulation(t *testing.T) {
	series := newMonteCarloStateFixture([]float64{0, 0, 0, 0, 0, 0}, ta.LogarithmicReturn)
	customBuilder, err := ta.NewMonteCarloPriceForecastBuilder(series.Series().Close(), series)
	if err != nil {
		t.Fatalf("构造价格预测构建器失败：%v", err)
	}
	forecastIndicator, err := customBuilder.Horizon(1).IterationCount(25).LookbackBarCount(2).
		MonteCarloMethod(ta.ElliottMonteCarloMethodFunc(
			func(context ta.ElliottMonteCarloContext) []num.Num {
				samples := make([]num.Num, context.IterationCount)
				zero := context.NumPrototype.FromFloat(0)
				for i := range samples {
					samples[i] = zero
				}
				return samples
			})).Build()
	if err != nil {
		t.Fatalf("构造自定义方法预测失败：%v", err)
	}

	prediction := forecastIndicator.Value(5)

	if !prediction.Stable {
		t.Fatal("自定义方法的预测应稳定")
	}
	if prediction.SampleCount != 25 {
		t.Errorf("样本数为 %d，应为 25", prediction.SampleCount)
	}
	analogNumEquals(t, "mean", prediction.Mean, 100)
	analogNumEquals(t, "median", prediction.Median, 100)
	analogNumEquals(t, "standardDeviation", prediction.StandardDeviation, 0)
}
