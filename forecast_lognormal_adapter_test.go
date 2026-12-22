package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 按 ta4j 上游 LognormalApproximationPriceForecastIndicatorTest 的方式测试
// 对数正态价格近似：固定收益预测构造小场景，断言分布矩与分位数的解析关系。

// lognormalConstantSeries 构造常价行情。
func lognormalConstantSeries(t *testing.T, barCount int, price float64) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, barCount)
	for i := range bars {
		value := num.Double(price)
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: value, High: value, Low: value, Close: value, Volume: value.FromFloat(0)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatalf("构造行情失败：%v", err)
	}
	return series
}

// lognormalFixedProjection 按索引返回固定预测，其余索引返回不稳定预测。
type lognormalFixedProjection struct {
	series         *ta.Series
	representation ta.ReturnRepresentation
	values         map[int]ta.Forecast
}

func (p *lognormalFixedProjection) Value(index int) ta.Forecast {
	if forecast, ok := p.values[index]; ok {
		return forecast
	}
	return ta.Forecast{DecisionIndex: index, Horizon: 1, Mean: num.NaN(), Median: num.NaN(), StandardDeviation: num.NaN()}
}

func (p *lognormalFixedProjection) UnstableBars() int  { return 0 }
func (p *lognormalFixedProjection) GetHorizon() int    { return 1 }
func (p *lognormalFixedProjection) Series() *ta.Series { return p.series }
func (p *lognormalFixedProjection) ReturnRepresentation() ta.ReturnRepresentation {
	return p.representation
}

// lognormalSummary 构造解析来源的收益预测摘要。
func lognormalSummary(t *testing.T, index int, mean, standardDeviation num.Num,
	quantiles map[float64]num.Num) ta.Forecast {
	t.Helper()
	support, err := ta.NewAnalyticForecastSupport("normal-log-return")
	if err != nil {
		t.Fatalf("构造解析来源失败：%v", err)
	}
	zero := mean.FromFloat(0)
	builder, err := ta.NewForecastBuilder(index, 1, zero, support)
	if err != nil {
		t.Fatalf("构造预测构建器失败：%v", err)
	}
	forecast, err := builder.Mean(mean).Median(mean).
		StandardDeviation(standardDeviation).Quantiles(quantiles).Build()
	if err != nil {
		t.Fatalf("构造预测摘要失败：%v", err)
	}
	return forecast
}

func lognormalAdapter(t *testing.T, series *ta.Series, projection ta.ReturnForecastProjectionIndicator) *ta.LognormalApproximationPriceForecastIndicator {
	t.Helper()
	indicator, err := ta.NewLognormalApproximationPriceForecastIndicator(series.Close(), projection)
	if err != nil {
		t.Fatalf("构造对数正态近似失败：%v", err)
	}
	return indicator
}

func TestLognormalDerivesOneCoherentDistribution(t *testing.T) {
	series := lognormalConstantSeries(t, 2, 100)
	source := lognormalSummary(t, 1, num.Double(-0.2), num.Double(0.4), map[float64]num.Num{})
	projection := &lognormalFixedProjection{series: series, representation: ta.LogarithmicReturn,
		values: map[int]ta.Forecast{1: source}}
	indicator := lognormalAdapter(t, series, projection)

	forecast := indicator.Value(1)

	mu := source.Mean.Float64()
	sigma := source.StandardDeviation.Float64()
	expectedMean := 100 * math.Exp(mu+sigma*sigma/2)
	expectedStandardDeviation := expectedMean * math.Sqrt(math.Expm1(sigma*sigma))
	z95 := 1.6448536269514729
	support, err := ta.NewAnalyticForecastSupport(ta.LognormalApproximationSupportAssumption)
	if err != nil {
		t.Fatal(err)
	}
	if forecast.Support().Kind() != support.Kind() || forecast.Support().Assumption() != support.Assumption() {
		t.Errorf("预测来源应为 %v，实际 %v", support, forecast.Support())
	}
	analogNumEquals(t, "mean", forecast.Mean, expectedMean)
	analogNumEquals(t, "median", forecast.Median, 100*math.Exp(mu))
	analogNumEquals(t, "standardDeviation", forecast.StandardDeviation, expectedStandardDeviation)
	analogNumEquals(t, "quantile(0.95)", forecast.Quantile(.95), 100*math.Exp(mu+sigma*z95))
}

func TestLognormalTinyNonzeroDispersionDoesNotCollapseToZero(t *testing.T) {
	series := lognormalConstantSeries(t, 2, 100)
	tiny, err := num.ParsePrecision("1E-9", 16)
	if err != nil {
		t.Fatal(err)
	}
	projection := &lognormalFixedProjection{series: series, representation: ta.LogarithmicReturn,
		values: map[int]ta.Forecast{1: lognormalSummary(t, 1, num.Double(0), tiny, nil)}}
	indicator := lognormalAdapter(t, series, projection)

	forecast := indicator.Value(1)

	if forecast.StandardDeviation.Float64() <= 0 {
		t.Fatal("微小离散度不应塌缩为零")
	}
	analogNumEquals(t, "standardDeviation", forecast.StandardDeviation, 1e-7)
}

func TestLognormalDispersionRepresentableWhenLogVarianceUnderflows(t *testing.T) {
	series := lognormalConstantSeries(t, 2, 100)
	projection := &lognormalFixedProjection{series: series, representation: ta.LogarithmicReturn,
		values: map[int]ta.Forecast{1: lognormalSummary(t, 1, num.Double(0), num.Double(1e-200), nil)}}
	indicator := lognormalAdapter(t, series, projection)

	forecast := indicator.Value(1)

	if !forecast.Stable {
		t.Fatal("对数方差下溢时近似仍应可用")
	}
	analogNumEquals(t, "standardDeviation", forecast.StandardDeviation, 1e-198)
}

func TestLognormalCentralPriceUnderflowMakesUnavailable(t *testing.T) {
	series := lognormalConstantSeries(t, 2, 1e-300)
	projection := &lognormalFixedProjection{series: series, representation: ta.LogarithmicReturn,
		values: map[int]ta.Forecast{1: lognormalSummary(t, 1, num.Double(-100), num.Double(0), nil)}}
	indicator := lognormalAdapter(t, series, projection)

	if indicator.Value(1).Stable {
		t.Error("中心价格下溢时近似不应可用")
	}
}

func TestLognormalExponentGuardFailsPromptlyAndRecovers(t *testing.T) {
	series := lognormalConstantSeries(t, 3, 100)
	thousand, err := num.ParsePrecision("1000", 40)
	if err != nil {
		t.Fatal(err)
	}
	zero, err := num.ParsePrecision("0", 40)
	if err != nil {
		t.Fatal(err)
	}
	projection := &lognormalFixedProjection{series: series, representation: ta.LogarithmicReturn,
		values: map[int]ta.Forecast{
			1: lognormalSummary(t, 1, thousand, zero, nil),
			2: lognormalSummary(t, 2, zero, zero, nil),
		}}
	indicator := lognormalAdapter(t, series, projection)

	if indicator.Value(1).Stable {
		t.Error("指数守卫应使极端均值的近似不可用")
	}
	recovered := indicator.Value(2)
	if !recovered.Stable {
		t.Fatal("后续索引的近似应恢复")
	}
	analogNumEquals(t, "mean", recovered.Mean, 100)
}

func TestLognormalUnavailableEndpointTailOmitted(t *testing.T) {
	series := lognormalConstantSeries(t, 2, 100)
	quantiles := map[float64]num.Num{0.5: num.Double(0), 1.0: num.Double(10)}
	projection := &lognormalFixedProjection{series: series, representation: ta.LogarithmicReturn,
		values: map[int]ta.Forecast{1: lognormalSummary(t, 1, num.Double(0), num.Double(1), quantiles)}}
	indicator := lognormalAdapter(t, series, projection)

	forecast := indicator.Value(1)

	if !forecast.Stable {
		t.Fatal("近似应可用")
	}
	if !forecast.HasQuantile(0.5) {
		t.Error("中心分位数应保留")
	}
	if forecast.HasQuantile(1.0) {
		t.Error("不可用的端点尾部分位数应被省略")
	}
}

func TestLognormalNormalizesDecimalPrecisionToPriceFactory(t *testing.T) {
	bars := make([]ta.Bar, 2)
	for i := range bars {
		price, err := num.ParsePrecision("100", 3)
		if err != nil {
			t.Fatal(err)
		}
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(0)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatalf("构造行情失败：%v", err)
	}
	sourceMean, err := num.ParsePrecision("0.1", 40)
	if err != nil {
		t.Fatal(err)
	}
	projection := &lognormalFixedProjection{series: series, representation: ta.LogarithmicReturn,
		values: map[int]ta.Forecast{1: lognormalSummary(t, 1, sourceMean, sourceMean.FromFloat(0), nil)}}
	indicator := lognormalAdapter(t, series, projection)

	forecast := indicator.Value(1)

	if !forecast.Stable {
		t.Fatal("近似应可用")
	}
	// 价格工厂为三位有效数字的十进制：100*exp(0.1) = 110.517... 舍入到 111。
	analogNumEquals(t, "mean", forecast.Mean, 111)
	if forecast.SampleCount != 0 {
		t.Errorf("解析近似的样本数为 %d，应为 0", forecast.SampleCount)
	}
}

func TestLognormalRejectsMismatchedMetadataAndNonLogProjection(t *testing.T) {
	series := lognormalConstantSeries(t, 2, 100)
	stale := &lognormalFixedProjection{series: series, representation: ta.LogarithmicReturn,
		values: map[int]ta.Forecast{1: lognormalSummary(t, 0, num.Double(0), num.Double(0), nil)}}
	staleAdapter := lognormalAdapter(t, series, stale)
	if staleAdapter.Value(1).Stable {
		t.Error("陈旧决策索引的近似不应可用")
	}

	decimalProjection := &lognormalFixedProjection{series: series, representation: ta.DecimalReturn,
		values: map[int]ta.Forecast{1: lognormalSummary(t, 1, num.Double(0), num.Double(0), nil)}}
	if _, err := ta.NewLognormalApproximationPriceForecastIndicator(series.Close(), decimalProjection); err == nil {
		t.Error("十进制收益率投影应被拒绝")
	}
}
