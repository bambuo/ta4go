package forecast_test

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/datasources"
	"github.com/biuware/ta4go/examples/forecast"
	"github.com/biuware/ta4go/num"
)

// 按 ta4j 上游 CorrentropyKalmanFilterIndicatorTest 的方式验证相关熵卡尔曼
// 滤波：合成价格序列断言估计值、核权重与残差的精确行为。

func correntropySeries(t *testing.T, prices ...float64) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, len(prices))
	for i := range bars {
		price := num.Double(prices[i])
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(0)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatalf("构造行情失败：%v", err)
	}
	return series
}

func correntropyAssertValues(t *testing.T, name string, indicator ta.Indicator, expected []float64, tolerance float64) {
	t.Helper()
	for i, want := range expected {
		got := indicator.Value(i).Float64()
		if math.Abs(got-want) > tolerance {
			t.Errorf("%s 第 %d 根为 %.12g，应为 %.12g", name, i, got, want)
		}
	}
}

func TestCorrentropyFirstObservationInitializesWithUnitWeight(t *testing.T) {
	series := correntropySeries(t, 10, 10, 10, 10)
	result := series.Close().CorrentropyKalman(series.Constant(series.Close().Value(0).FromFloat(1e-3)),
		series.Constant(series.Close().Value(0).FromFloat(1e-2)), num.Int(2))

	correntropyAssertValues(t, "估计", result.Estimate, []float64{10, 10, 10, 10}, 0)
	correntropyAssertValues(t, "权重", result.Weight, []float64{1, 1, 1, 1}, 0)
	correntropyAssertValues(t, "残差", result.Residual, []float64{0, 0, 0, 0}, 0)
}

func TestCorrentropyStepResponseMatchesReference(t *testing.T) {
	series := correntropySeries(t, 10, 10.2, 10.1, 10.3)
	result := series.Close().CorrentropyKalman(series.Constant(series.Close().Value(0).FromFloat(1e-3)),
		series.Constant(series.Close().Value(0).FromFloat(1e-2)), num.Int(2))

	correntropyAssertValues(t, "估计", result.Estimate,
		[]float64{10, 10.104985931110, 10.103074789595, 10.160638902480}, 1e-9)
	correntropyAssertValues(t, "权重", result.Weight,
		[]float64{1, 0.893288290866, 0.999881827845, 0.784452745524}, 1e-9)
	correntropyAssertValues(t, "残差", result.Residual,
		[]float64{0, 0.095014, -0.003075, 0.139361}, 1e-5)
}

func TestCorrentropyIsolatedOutlierRejectedByZeroWeight(t *testing.T) {
	series := correntropySeries(t, 10, 10.2, 50, 10.4)
	result := series.Close().CorrentropyKalman(series.Constant(series.Close().Value(0).FromFloat(1e-3)),
		series.Constant(series.Close().Value(0).FromFloat(.2)), num.Int(2))

	correntropyAssertValues(t, "估计", result.Estimate,
		[]float64{10, 10.091153928197, 10.091153928197, 10.188312327114}, 1e-9)
	correntropyAssertValues(t, "权重", result.Weight,
		[]float64{1, 0.992622679915, 0, 0.972381273952}, 1e-9)
}

func TestCorrentropyNegativeImpulseRejectedSymmetrically(t *testing.T) {
	series := correntropySeries(t, 10, 10.2, -50, 10.4)
	result := series.Close().CorrentropyKalman(series.Constant(series.Close().Value(0).FromFloat(1e-3)),
		series.Constant(series.Close().Value(0).FromFloat(.2)), num.Int(2))

	correntropyAssertValues(t, "估计", result.Estimate,
		[]float64{10, 10.091153928197, 10.091153928197, 10.188312327114}, 1e-9)
	correntropyAssertValues(t, "权重", result.Weight,
		[]float64{1, 0.992622679915, 0, 0.972381273952}, 1e-9)
}

func TestCorrentropyTightNoiseDownWeightsSmallInnovations(t *testing.T) {
	series := correntropySeries(t, 10, 10.2, 10.1, 10.3)
	result := series.Close().CorrentropyKalman(series.Constant(series.Close().Value(0).FromFloat(1e-3)),
		series.Constant(series.Close().Value(0).FromFloat(1e-4)), num.Int(2))

	correntropyAssertValues(t, "估计", result.Estimate,
		[]float64{10, 10, 10.000007825322, 10.000007825322}, 1e-9)
	correntropyAssertValues(t, "权重", result.Weight,
		[]float64{1, 0, 0.000003733951, 0}, 1e-9)
}

func TestCorrentropyLongOutlierRunDoesNotDragEstimate(t *testing.T) {
	series := correntropySeries(t, 10, 10.05, 10.05, 50)
	result := series.Close().CorrentropyKalman(series.Constant(series.Close().Value(0).FromFloat(1e-4)),
		series.Constant(series.Close().Value(0).FromFloat(.2)), num.Int(2))

	correntropyAssertValues(t, "估计", result.Estimate,
		[]float64{10, 10.022733957334, 10.031262304100, 10.031262304100}, 1e-9)
	correntropyAssertValues(t, "权重", result.Weight,
		[]float64{1, 0.999535459756, 0.999780585795, 0}, 1e-9)
	correntropyAssertValues(t, "残差", result.Residual,
		[]float64{0, 0.027266, 0.018738, 39.968738}, 1e-5)
}

func TestCorrentropyKalmanExampleRunsOnRealData(t *testing.T) {
	resource := filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources",
		"YahooFinance-SP500-PT7D-19500103_20260730.json")
	full, err := datasources.LoadJSONSeriesFromFile(resource)
	if err != nil || full == nil {
		t.Fatalf("加载完整 S&P 500 周线失败：%v", err)
	}
	result, err := forecast.RunCorrentropyKalmanExample(full)
	if err != nil {
		t.Fatalf("运行相关熵示例失败：%v", err)
	}

	series := result.Series
	if result.EndIndex != series.Len()-1 {
		t.Errorf("末端索引为 %d，期望 %d", result.EndIndex, series.Len()-1)
	}
	if result.Filter.UnstableBars() >= series.Len() {
		t.Errorf("预热长度 %d 不应覆盖全部行情", result.Filter.UnstableBars())
	}
	// 核权重保持在 [0, 1]，非缺失的滤波估计有限（早期周线有缺失值传播为 NaN）。
	for i := result.Filter.UnstableBars(); i < series.Len(); i++ {
		if close := series.Close().Value(i); close.IsNaN() {
			continue
		}
		weight := result.Weight.Value(i).Float64()
		if !math.IsNaN(weight) && (weight < 0 || weight > 1) {
			t.Fatalf("第 %d 根的核权重 %.17g 超出 [0, 1]", i, weight)
		}
		estimate := result.Filter.Value(i).Float64()
		if math.IsInf(estimate, 0) {
			t.Fatalf("第 %d 根的滤波估计 %.17g 应有限", i, estimate)
		}
	}
}
