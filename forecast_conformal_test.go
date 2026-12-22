package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 滚动共形预测按与基础预测的关系验证：均值保持不变、校准区间不窄于
// 基础区间、分位数有序、样本数受校准窗口约束、结果可复现。
func TestRollingConformalForecastProperties(t *testing.T) {
	for _, decimalMode := range []bool{true, false} {
		series := forecastRoughSeries(t, decimalMode)
		closePrice := series.Close()
		kinematic, err := ta.NewDefaultKinematicKalmanForecastStateIndicator(closePrice)
		if err != nil {
			t.Fatal(err)
		}
		basePrice, err := ta.NewKinematicKalmanPriceForecastIndicator(kinematic, 2)
		if err != nil {
			t.Fatal(err)
		}
		priceBuilder, err := ta.NewRollingConformalForecastProjectionBuilder(basePrice, closePrice)
		if err != nil {
			t.Fatal(err)
		}
		conformal, err := priceBuilder.TargetCoverage(.8).CalibrationWindow(20).MinimumCalibrationCount(5).Build()
		if err != nil {
			t.Fatal(err)
		}
		if conformal.GetHorizon() != 2 {
			t.Errorf("共形预测的预测期为 %d，应为 2", conformal.GetHorizon())
		}
		if conformal.UnstableBars() < basePrice.UnstableBars() {
			t.Errorf("共形预测预热 %d 不应小于基础预测预热 %d", conformal.UnstableBars(), basePrice.UnstableBars())
		}
		stableCount := 0
		for i := range series.Len() {
			forecast := conformal.Value(i)
			if !forecast.Stable {
				continue
			}
			stableCount++
			base := basePrice.Value(i)
			if !forecast.Mean.Equal(base.Mean) {
				t.Fatalf("第 %d 根的共形均值 %s 应等于基础均值 %s",
					i, forecast.Mean.String(), base.Mean.String())
			}
			probabilities := []float64{.05, .25, .5, .75, .95}
			for j := 1; j < len(probabilities); j++ {
				previous := forecast.Quantile(probabilities[j-1]).Float64()
				current := forecast.Quantile(probabilities[j]).Float64()
				if previous > current {
					t.Fatalf("第 %d 根的分位数未按顺序排列", i)
				}
			}
			if low := forecast.Quantile(.05).Float64(); low > base.Quantile(.05).Float64() {
				t.Fatalf("第 %d 根的下分位 %.17g 应不大于基础 %.17g", i, low, base.Quantile(.05).Float64())
			}
			if high := forecast.Quantile(.95).Float64(); high < base.Quantile(.95).Float64() {
				t.Fatalf("第 %d 根的上分位 %.17g 应不小于基础 %.17g", i, high, base.Quantile(.95).Float64())
			}
			if forecast.SampleCount < 0 || forecast.SampleCount > 20 {
				t.Fatalf("第 %d 根的校准样本数 %d 超出校准窗口", i, forecast.SampleCount)
			}
		}
		if stableCount == 0 {
			t.Fatal("价格共形预测在参照行情上应至少稳定一次")
		}

		logReturns := closePrice.LogReturn(1)
		state := ta.NewEWMAReturnForecastStateIndicatorWith(logReturns, 10, .9, ta.EWMADriftZero)
		baseReturn, err := ta.NewMonteCarloReturnProjectionBuilder(state).Horizon(2).IterationCount(13).
			LookbackBarCount(10).Seed(77).Quantiles(.05, .5, .95).Build()
		if err != nil {
			t.Fatal(err)
		}
		returnBuilder, err := ta.NewRollingConformalCumulativeLogReturnBuilder(baseReturn, logReturns)
		if err != nil {
			t.Fatal(err)
		}
		conformalReturn, err := returnBuilder.TargetCoverage(.75).CalibrationWindow(18).MinimumCalibrationCount(4).Build()
		if err != nil {
			t.Fatal(err)
		}
		if conformalReturn.GetHorizon() != 2 {
			t.Errorf("收益共形预测的预测期为 %d，应为 2", conformalReturn.GetHorizon())
		}
		returnStable := 0
		for i := range series.Len() {
			forecast := conformalReturn.Value(i)
			if !forecast.Stable {
				continue
			}
			returnStable++
			if math.IsNaN(forecast.Mean.Float64()) || math.IsNaN(forecast.Quantile(.5).Float64()) {
				t.Fatalf("第 %d 根的收益共形预测不应含 NaN", i)
			}
			if forecast.Quantile(.05).Float64() > forecast.Quantile(.95).Float64() {
				t.Fatalf("第 %d 根的收益共形分位数顺序错误", i)
			}
			if forecast.SampleCount < 0 || forecast.SampleCount > 18 {
				t.Fatalf("第 %d 根的收益校准样本数 %d 超出窗口", i, forecast.SampleCount)
			}
		}
		if returnStable == 0 {
			t.Fatal("收益共形预测在参照行情上应至少稳定一次")
		}

		// 复现性：同配置重建的共形预测一致。
		againBuilder, _ := ta.NewRollingConformalForecastProjectionBuilder(basePrice, closePrice)
		again, err := againBuilder.TargetCoverage(.8).CalibrationWindow(20).MinimumCalibrationCount(5).Build()
		if err != nil {
			t.Fatal(err)
		}
		for i := range series.Len() {
			left, right := conformal.Value(i), again.Value(i)
			if left.Stable != right.Stable || left.SampleCount != right.SampleCount ||
				!sameSerializedNum(left.Mean, right.Mean) || !sameSerializedNum(left.Quantile(.05), right.Quantile(.05)) ||
				!sameSerializedNum(left.Quantile(.95), right.Quantile(.95)) {
				t.Fatalf("第 %d 根的共形预测不可复现", i)
			}
		}
	}
}

var _ = num.Int
