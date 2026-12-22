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

// 验证运动学卡尔曼滤波器的滤波值、预测 API、动态噪声与异常恢复行为。

const (
	kinematicProcessNoise     = 1e-4
	kinematicMeasurementNoise = 1e-3
)

func kinematicSeries(t *testing.T, prices ...float64) *ta.Series {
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

func TestKinematicFilterExposesPositionAndForecastApi(t *testing.T) {
	series := kinematicSeries(t, 10, 11, 13, 16)
	stateIndicator, err := ta.NewKinematicKalmanForecastStateIndicator(series.Close(),
		kinematicProcessNoise, kinematicMeasurementNoise)
	if err != nil {
		t.Fatalf("构造状态指标失败：%v", err)
	}
	filter, err := ta.NewKinematicKalmanFilterIndicator(series.Close(), kinematicProcessNoise, kinematicMeasurementNoise)
	if err != nil {
		t.Fatalf("构造滤波器失败：%v", err)
	}
	oneBar, err := filter.Forecast()
	if err != nil {
		t.Fatalf("构造单步预测失败：%v", err)
	}
	threeBars, err := filter.Forecast(3)
	if err != nil {
		t.Fatalf("构造三步预测失败：%v", err)
	}

	lastState := stateIndicator.Value(3)

	if !filter.Indicator.Value(3).Equal(lastState.Position) {
		t.Errorf("滤波值 %s 应等于状态位置 %s", filter.Indicator.Value(3).String(), lastState.Position.String())
	}
	if filter.UnstableBars() != stateIndicator.UnstableBars() {
		t.Error("滤波器与状态指标的预热长度应一致")
	}
	if oneBar.GetHorizon() != 1 || threeBars.GetHorizon() != 3 {
		t.Errorf("预测期为 %d/%d，应为 1/3", oneBar.GetHorizon(), threeBars.GetHorizon())
	}
	expectedOneBar := lastState.Position.Add(lastState.Velocity)
	if !oneBar.Value(3).Mean.Equal(expectedOneBar) {
		t.Errorf("单步均值 %s 应为 %s", oneBar.Value(3).Mean.String(), expectedOneBar.String())
	}
	expectedThreeBars := lastState.Position.Add(lastState.Velocity.Mul(lastState.Velocity.FromFloat(3)))
	if !threeBars.Value(3).Mean.Equal(expectedThreeBars) {
		t.Errorf("三步均值 %s 应为 %s", threeBars.Value(3).Mean.String(), expectedThreeBars.String())
	}
}

func TestKinematicDynamicInvalidNoiseSameBarUnavailable(t *testing.T) {
	series := kinematicSeries(t, 10, 11, 12)
	process := series.Map(0, func(i int, _ ta.Bar) num.Num {
		return []num.Num{num.Double(1e-4), num.Double(0), num.Double(1e-4)}[i]
	})
	processNoise, err := ta.NewKalmanNoiseIndicator(process)
	if err != nil {
		t.Fatalf("构造过程噪声失败：%v", err)
	}
	measurementNoise, err := ta.ConstantKalmanNoiseIndicator(series, series.Close().Value(0).FromFloat(1e-3))
	if err != nil {
		t.Fatalf("构造测量噪声失败：%v", err)
	}
	filter, err := ta.NewKinematicKalmanFilterIndicatorWithNoise(series.Close(), processNoise, measurementNoise)
	if err != nil {
		t.Fatalf("构造滤波器失败：%v", err)
	}
	forecastIndicator, err := filter.Forecast(2)
	if err != nil {
		t.Fatalf("构造预测失败：%v", err)
	}

	if !filter.Indicator.Value(1).IsNaN() {
		t.Error("无效噪声当根的滤波值应为 NaN")
	}
	if forecastIndicator.Value(1).Stable {
		t.Error("无效噪声当根的预测不应稳定")
	}
	if !forecastIndicator.Value(2).Stable {
		t.Error("噪声恢复后的预测应稳定")
	}
}

func TestKinematicForecastRequiresPositiveHorizon(t *testing.T) {
	series := kinematicSeries(t, 10)
	filter, err := ta.NewKinematicKalmanFilterIndicator(series.Close())
	if err != nil {
		t.Fatalf("构造滤波器失败：%v", err)
	}
	if _, err := filter.Forecast(0); err == nil {
		t.Error("零预测期应被拒绝")
	}
}

func TestKinematicDynamicNoiseUsesDecisionIndexValues(t *testing.T) {
	series := kinematicSeries(t, 10, 20, 30)
	process := series.Map(0, func(i int, _ ta.Bar) num.Num {
		return []num.Num{num.Double(kinematicProcessNoise), num.Double(100), num.Double(kinematicProcessNoise)}[i]
	})
	measurement := series.Constant(series.Close().Value(0).FromFloat(kinematicMeasurementNoise))
	dynamic, err := ta.NewKinematicKalmanForecastStateIndicatorWithNoise(series.Close(), process, measurement)
	if err != nil {
		t.Fatalf("构造动态噪声状态失败：%v", err)
	}
	baseline, err := ta.NewKinematicKalmanForecastStateIndicator(series.Close(),
		kinematicProcessNoise, kinematicMeasurementNoise)
	if err != nil {
		t.Fatalf("构造基线状态失败：%v", err)
	}

	dynamicState := dynamic.Value(1)
	baselineState := baseline.Value(1)
	dynamicDeviation := math.Abs(dynamicState.Position.Float64() - 20)
	baselineDeviation := math.Abs(baselineState.Position.Float64() - 20)

	if dynamicDeviation >= baselineDeviation {
		t.Errorf("动态过程噪声应使位置更贴近观测：%.17g vs %.17g", dynamicDeviation, baselineDeviation)
	}
	if dynamicState.ProcessNoise.Float64() != 100 {
		t.Errorf("动态过程噪声为 %s，应为 100", dynamicState.ProcessNoise.String())
	}
}

func TestKinematicInvalidInputRecovers(t *testing.T) {
	series := kinematicSeries(t, 10, 20, 30)
	process := series.Map(0, func(i int, _ ta.Bar) num.Num {
		return []num.Num{num.Double(kinematicProcessNoise), num.Double(0), num.Double(kinematicProcessNoise)}[i]
	})
	measurement := series.Constant(series.Close().Value(0).FromFloat(kinematicMeasurementNoise))
	state, err := ta.NewKinematicKalmanForecastStateIndicatorWithNoise(series.Close(), process, measurement)
	if err != nil {
		t.Fatalf("构造状态指标失败：%v", err)
	}

	unavailable := state.Value(1)
	recovered := state.Value(2)

	if unavailable.Stable {
		t.Error("无效噪声当根的状态不应稳定")
	}
	if unavailable.ObservationCount != 1 {
		t.Errorf("不可用状态的观测数为 %d，应为 1", unavailable.ObservationCount)
	}
	if !recovered.Stable {
		t.Error("恢复后的状态应稳定")
	}
	if recovered.ObservationCount != 2 {
		t.Errorf("恢复后的观测数为 %d，应为 2", recovered.ObservationCount)
	}

	comparison := kinematicSeries(t, 10, 30)
	expected, err := ta.NewKinematicKalmanForecastStateIndicator(comparison.Close(),
		kinematicProcessNoise, kinematicMeasurementNoise)
	if err != nil {
		t.Fatalf("构造对照状态失败：%v", err)
	}
	expectedState := expected.Value(1)
	if math.Abs(recovered.Position.Float64()-expectedState.Position.Float64()) > 1e-12 {
		t.Errorf("恢复后的位置 %.17g 应等于对照 %.17g",
			recovered.Position.Float64(), expectedState.Position.Float64())
	}
	if math.Abs(recovered.Velocity.Float64()-expectedState.Velocity.Float64()) > 1e-12 {
		t.Errorf("恢复后的速度 %.17g 应等于对照 %.17g",
			recovered.Velocity.Float64(), expectedState.Velocity.Float64())
	}
}

func TestKinematicVelocityConvergesOnConstantSpeed(t *testing.T) {
	prices := make([]float64, 60)
	for i := range prices {
		prices[i] = 100 + float64(i)
	}
	series := kinematicSeries(t, prices...)
	stateIndicator, err := ta.NewKinematicKalmanForecastStateIndicator(series.Close(),
		kinematicProcessNoise, kinematicMeasurementNoise)
	if err != nil {
		t.Fatalf("构造状态指标失败：%v", err)
	}

	final := stateIndicator.Value(series.Len() - 1)

	if math.Abs(final.Velocity.Float64()-1) > 1e-3 {
		t.Errorf("匀速序列的速度 %.17g 应收敛到 1", final.Velocity.Float64())
	}
	if math.Abs(final.Position.Float64()-prices[len(prices)-1]) > 1e-2 {
		t.Errorf("匀速序列的位置 %.17g 应贴近末端价格 %.17g",
			final.Position.Float64(), prices[len(prices)-1])
	}
}

func TestKinematicKalmanForecastExampleRunsOnRealData(t *testing.T) {
	resource := filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources",
		"YahooFinance-SP500-PT7D-19500103_20260730.json")
	series, err := datasources.LoadJSONSeriesFromFile(resource)
	if err != nil || series == nil {
		t.Fatalf("加载 S&P 500 周线失败：%v", err)
	}
	result, err := forecast.RunKinematicKalmanForecastExample(series)
	if err != nil {
		t.Fatalf("运行运动学卡尔曼示例失败：%v", err)
	}

	if result.Index != series.Len()-1 {
		t.Errorf("末端索引为 %d，期望 %d", result.Index, series.Len()-1)
	}
	if !result.LatestState.Stable {
		t.Error("末端状态应稳定")
	}
}
