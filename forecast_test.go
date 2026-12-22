package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 按 ta4j 上游 KinematicKalmanPriceForecastIndicatorTest 与 Kalman/
// Correntropy 滤波测试的方式验证预测指标：小场景断言分布矩与滤波性质。

// forecastPrices 构造给定收盘价的行情。
func forecastPrices(t *testing.T, prices ...float64) *ta.Series {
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

func TestKinematicPriceForecastProjectsMeanAndVariance(t *testing.T) {
	series := forecastPrices(t, 10, 11, 13, 16)
	stateIndicator, err := ta.NewKinematicKalmanForecastStateIndicator(series.Close(), 0.1, 0.2)
	if err != nil {
		t.Fatalf("构造运动学状态指标失败：%v", err)
	}
	forecastIndicator, err := ta.NewKinematicKalmanPriceForecastIndicator(stateIndicator, 3)
	if err != nil {
		t.Fatalf("构造价格预测失败：%v", err)
	}

	state := stateIndicator.Value(3)
	forecast := forecastIndicator.Value(3)

	three := state.Position.FromFloat(3)
	six := state.Position.FromFloat(6)
	nine := state.Position.FromFloat(9)
	eight := state.Position.FromFloat(8)
	expectedMean := state.Position.Add(state.Velocity.Mul(three))
	expectedVariance := state.PositionVariance.
		Add(state.PositionVelocityCovariance.Mul(six)).
		Add(state.VelocityVariance.Mul(nine)).
		Add(state.ProcessNoise.Mul(eight)).
		Add(state.MeasurementNoise)
	if !forecast.Stable {
		t.Fatal("价格预测应稳定")
	}
	if forecast.DecisionIndex != 3 || forecast.Horizon != 3 {
		t.Errorf("决策索引与预测期为 %d/%d，应为 3/3", forecast.DecisionIndex, forecast.Horizon)
	}
	if mean := forecast.Mean.Float64(); math.Abs(mean-expectedMean.Float64()) > 1e-12*math.Abs(expectedMean.Float64()) {
		t.Errorf("均值 %.17g 与状态外推 %.17g 偏差超过 1e-12", mean, expectedMean.Float64())
	}
	if sd := forecast.StandardDeviation.Float64(); math.Abs(sd*sd-expectedVariance.Float64()) > 1e-12*math.Max(expectedVariance.Float64(), 1) {
		t.Errorf("标准差 %.17g 与状态方差 %.17g 不一致", sd, math.Sqrt(expectedVariance.Float64()))
	}
	if assumption := forecast.Support().Assumption(); assumption != "linear-gaussian-kalman-observation" {
		t.Errorf("预测来源假设为 %q，应为解析高斯观测", assumption)
	}
	zValues := map[float64]float64{.05: -1.6448536269514729, .25: -0.6744897501960817, .5: 0,
		.75: 0.6744897501960817, .95: 1.6448536269514729}
	for probability, z := range zValues {
		if !forecast.HasQuantile(probability) {
			t.Errorf("缺少默认分位数 %g", probability)
			continue
		}
		expectedQuantile := forecast.Mean.Float64() + forecast.StandardDeviation.Float64()*z
		if got := forecast.Quantile(probability).Float64(); math.Abs(got-expectedQuantile) > 1e-10 {
			t.Errorf("分位数 %g 为 %.17g，应为 %.17g", probability, got, expectedQuantile)
		}
	}
}

func TestKinematicForecastAtDecisionIndexDoesNotReadFutureBars(t *testing.T) {
	prefix := forecastPrices(t, 10, 11, 13, 16)
	extended := forecastPrices(t, 10, 11, 13, 16, 1_000, -1_000)
	prefixFilter, err := ta.NewKinematicKalmanFilterIndicator(prefix.Close())
	if err != nil {
		t.Fatalf("构造前缀滤波器失败：%v", err)
	}
	extendedFilter, err := ta.NewKinematicKalmanFilterIndicator(extended.Close())
	if err != nil {
		t.Fatalf("构造扩展滤波器失败：%v", err)
	}
	prefixForecastIndicator, err := prefixFilter.Forecast(2)
	if err != nil {
		t.Fatalf("构造前缀预测失败：%v", err)
	}
	extendedForecastIndicator, err := extendedFilter.Forecast(2)
	if err != nil {
		t.Fatalf("构造扩展预测失败：%v", err)
	}

	prefixForecast := prefixForecastIndicator.Value(3)
	extendedForecast := extendedForecastIndicator.Value(3)

	if math.Abs(prefixForecast.Mean.Float64()-extendedForecast.Mean.Float64()) > 1e-12 {
		t.Errorf("未来 K 线不应改变均值：%s vs %s",
			prefixForecast.Mean.String(), extendedForecast.Mean.String())
	}
	if math.Abs(prefixForecast.StandardDeviation.Float64()-extendedForecast.StandardDeviation.Float64()) > 1e-12 {
		t.Error("未来 K 线不应改变标准差")
	}
}

func TestKinematicForecastComposesWithConformalCalibration(t *testing.T) {
	prices := make([]float64, 45)
	for i := range prices {
		prices[i] = 100 + float64(i)
	}
	series := forecastPrices(t, prices...)
	closePrice := series.Close()
	filter, err := ta.NewKinematicKalmanFilterIndicator(closePrice)
	if err != nil {
		t.Fatalf("构造滤波器失败：%v", err)
	}
	base, err := filter.Forecast(2)
	if err != nil {
		t.Fatalf("构造基础预测失败：%v", err)
	}
	builder, err := ta.NewRollingConformalForecastProjectionBuilder(base, closePrice)
	if err != nil {
		t.Fatalf("构造保形校准构建器失败：%v", err)
	}
	calibrated, err := builder.TargetCoverage(0.5).CalibrationWindow(10).MinimumCalibrationCount(5).Build()
	if err != nil {
		t.Fatalf("构造保形校准失败：%v", err)
	}

	baseForecast := base.Value(40)
	calibratedForecast := calibrated.Value(40)

	if !calibratedForecast.Stable {
		t.Fatal("保形校准预测应稳定")
	}
	if !calibratedForecast.Mean.Equal(baseForecast.Mean) {
		t.Errorf("保形校准不应改变均值：%s vs %s",
			calibratedForecast.Mean.String(), baseForecast.Mean.String())
	}
	if calibratedForecast.Quantile(.05).Float64() > baseForecast.Quantile(.05).Float64() {
		t.Error("校准后的下分位数应不大于基础预测")
	}
	if calibratedForecast.Quantile(.95).Float64() < baseForecast.Quantile(.95).Float64() {
		t.Error("校准后的上分位数应不小于基础预测")
	}
}

func TestKinematicUnavailableStateProducesUnavailableForecast(t *testing.T) {
	series := forecastPrices(t, 0, 11)
	source := series.Map(0, func(i int, _ ta.Bar) num.Num {
		if i == 0 {
			return num.NaN()
		}
		return num.Double(11)
	})
	filter, err := ta.NewKinematicKalmanFilterIndicator(source)
	if err != nil {
		t.Fatalf("构造滤波器失败：%v", err)
	}
	forecastIndicator, err := filter.Forecast(2)
	if err != nil {
		t.Fatalf("构造预测失败：%v", err)
	}

	if forecastIndicator.Value(0).Stable {
		t.Error("NaN 输入的状态不应产生稳定预测")
	}
	if !forecastIndicator.Value(0).Mean.IsNaN() {
		t.Error("不可用预测的均值应为 NaN")
	}
	if !forecastIndicator.Value(1).Stable {
		t.Error("恢复输入后的预测应稳定")
	}
}

func TestKalmanFilterConvergesToConstantSignal(t *testing.T) {
	prices := make([]float64, 60)
	for i := range prices {
		prices[i] = 50
	}
	series := forecastPrices(t, prices...)
	filter, err := ta.NewKalmanFilterIndicator(series.Close())
	if err != nil {
		t.Fatalf("构造卡尔曼滤波器失败：%v", err)
	}

	final := filter.Indicator.Value(series.Len() - 1)
	if math.Abs(final.Float64()-50) > 1e-6 {
		t.Errorf("常值信号下滤波估计 %.17g 应收敛到 50", final.Float64())
	}
}

func TestCorrentropyKalmanWeightStaysBounded(t *testing.T) {
	series := forecastPrices(t, 10, 11, 13, 16, 12, 15, 14, 16, 18, 17)
	closePrice := series.Close()
	bandwidth := closePrice.Value(0).FromFloat(1.2)
	filter := closePrice.CorrentropyKalman(series.Constant(bandwidth), series.Constant(bandwidth), num.Int(2))

	for i := range series.Len() {
		weight := filter.Weight.Value(i)
		if weight.IsNaN() {
			continue
		}
		if w := weight.Float64(); w < 0 || w > 1 {
			t.Fatalf("第 %d 根的相关熵权重 %.17g 超出 [0, 1]", i, w)
		}
	}
	if value := filter.Estimate.Value(series.Len() - 1).Float64(); math.IsNaN(value) || math.IsInf(value, 0) {
		t.Error("滤波估计应为有限值")
	}
}
