// Package forecast 提供确定性的预测状态与共形预测示例。
package forecast

import (
	"errors"

	"github.com/biuware/ta4go"
)

// StateComparisonResult 保存 BTC 日线末端三种预测状态。
type StateComparisonResult struct {
	Series      *ta.Series
	Index       int
	EWMA        ta.ReturnForecastState
	Rough       ta.RoughVolatilityForecastState
	ChangePoint ta.OnlineChangePointForecastState
}

// RunStateComparisonExample 在给定 BTC 日线上比较 EWMA、粗波动与在线变点状态。
func RunStateComparisonExample(series *ta.Series) (StateComparisonResult, error) {
	if series == nil || series.Len() == 0 {
		return StateComparisonResult{}, errors.New("预测状态比较示例需要有效行情")
	}
	returns := series.Close().LogReturn(1)
	ewma := ta.NewEWMAReturnForecastStateIndicator(returns)
	rough, err := ta.NewRoughVolatilityForecastStateIndicator(returns)
	if err != nil {
		return StateComparisonResult{}, err
	}
	changePoint, err := ta.NewOnlineChangePointForecastStateIndicator(returns)
	if err != nil {
		return StateComparisonResult{}, err
	}
	index := series.Len() - 1
	return StateComparisonResult{
		Series: series, Index: index, EWMA: ewma.Value(index),
		Rough: rough.Value(index), ChangePoint: changePoint.Value(index),
	}, nil
}

// RollingConformalResult 保存五日前瞻模拟预测及共形校准后的末端结果。
type RollingConformalResult struct {
	Series       *ta.Series
	Index        int
	Analog       *ta.AnalogReturnProjectionIndicator
	Calibrated   ta.ReturnForecastProjectionIndicator
	BaseForecast ta.Forecast
	Conformal    ta.Forecast
}

// RunRollingConformalForecastExample 在给定 BTC 日线上运行模拟预测与滚动共形校准。
func RunRollingConformalForecastExample(series *ta.Series) (RollingConformalResult, error) {
	if series == nil || series.Len() == 0 {
		return RollingConformalResult{}, errors.New("滚动共形预测示例需要有效行情")
	}
	logReturns := series.Close().LogReturn(1)
	states := ta.NewEWMAReturnForecastStateIndicator(logReturns)
	analogBuilder, err := ta.NewAnalogReturnProjectionBuilder(states)
	if err != nil {
		return RollingConformalResult{}, err
	}
	analog, err := analogBuilder.Horizon(5).LookbackBarCount(90).NeighborCount(20).MinimumNeighborCount(10).Build()
	if err != nil {
		return RollingConformalResult{}, err
	}
	calibrationBuilder, err := ta.NewRollingConformalCumulativeLogReturnBuilder(analog, logReturns)
	if err != nil {
		return RollingConformalResult{}, err
	}
	calibrated, err := calibrationBuilder.TargetCoverage(0.90).CalibrationWindow(60).MinimumCalibrationCount(30).Build()
	if err != nil {
		return RollingConformalResult{}, err
	}
	index := series.Len() - 1
	return RollingConformalResult{
		Series: series, Index: index, Analog: analog, Calibrated: calibrated,
		BaseForecast: analog.Value(index), Conformal: calibrated.Value(index),
	}, nil
}
