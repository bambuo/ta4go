package backtesting

import (
	"fmt"

	"github.com/biuware/ta4go"
)

// BuildKalmanSMAStrategies 生成短周期 3 到 200、步长 3 的 Kalman 均线交叉策略集合。
func BuildKalmanSMAStrategies(series *ta.Series) ([]ta.Strategy, error) {
	if series == nil || series.Len() == 0 {
		return nil, fmt.Errorf("行情不能为空")
	}
	strategies := make([]ta.Strategy, 0, 2145)
	for short := 3; short <= 200; short += 3 {
		for long := short + 3; long <= 200; long += 3 {
			name := fmt.Sprintf("Sma(%d) CrossOver Sma(%d)", short, long)
			entryFiltered, err := ta.NewKalmanFilterIndicator(series.Close())
			if err != nil {
				return nil, err
			}
			exitFiltered, err := ta.NewKalmanFilterIndicator(series.Close())
			if err != nil {
				return nil, err
			}
			entryShort, entryLong := entryFiltered.Indicator.SMA(short), entryFiltered.Indicator.SMA(long)
			exitShort, exitLong := exitFiltered.Indicator.SMA(short), exitFiltered.Indicator.SMA(long)
			strategies = append(strategies, ta.Strategy{
				Name: name, Entry: entryShort.CrossedUp(entryLong), Exit: exitShort.CrossedDown(exitLong),
			})
		}
	}
	return strategies, nil
}

// ExecuteKalmanSMAStrategies 使用 50 单位做多批量回测给定策略集合。
func ExecuteKalmanSMAStrategies(series *ta.Series, strategies []ta.Strategy) (ta.BacktestResult, error) {
	if series == nil || series.Len() == 0 {
		return ta.BacktestResult{}, fmt.Errorf("行情不能为空")
	}
	executor := ta.BacktestExecutor{Execution: ta.Execution{Side: ta.Buy, Amount: series.Bar(0).Close.FromFloat(startingCapital)}}
	return executor.Execute(series, strategies)
}
