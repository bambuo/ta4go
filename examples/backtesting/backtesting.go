// Package backtesting 提供基础回测示例。
package backtesting

import (
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// BuildSimpleMovingAverageSeries 创建八根日线示例行情。
func BuildSimpleMovingAverageSeries() *ta.Series {
	values := []float64{100, 110, 140, 119, 100, 110, 120, 130}
	bars := make([]ta.Bar, len(values))
	for i, value := range values {
		end := time.Date(2018, 1, i+1, 12, 0, 0, 0, time.UTC)
		price := num.Double(value)
		bars[i] = ta.Bar{Period: 24 * time.Hour, End: end, Open: price, High: price, Low: price, Close: price, Volume: num.Double(float64(1060 + i*10))}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		panic(err)
	}
	return series
}

// BuildSimpleMovingAverageStrategy 创建收盘价与指定周期 SMA 的趋势策略。
func BuildSimpleMovingAverageStrategy(series *ta.Series, period int) ta.Strategy {
	closePrice := series.Close()
	sma := closePrice.SMA(period)
	return ta.Strategy{Entry: sma.Under(closePrice), Exit: sma.Over(closePrice)}
}

// RunSimpleMovingAverageBacktest 以 50 单位做多并返回两项策略记录。
func RunSimpleMovingAverageBacktest() (ta.Record, ta.Record, error) {
	series := BuildSimpleMovingAverageSeries()
	execution := ta.Execution{Side: ta.Buy, Amount: num.Double(50)}
	threeDay, err := series.Backtest(BuildSimpleMovingAverageStrategy(series, 3), execution)
	if err != nil {
		return ta.Record{}, ta.Record{}, err
	}
	twoDay, err := series.Backtest(BuildSimpleMovingAverageStrategy(series, 2), execution)
	return threeDay, twoDay, err
}

// BuildParitySeries 创建六根执行模型对照日线。
func BuildParitySeries() *ta.Series {
	data := []struct {
		open, close float64
	}{
		{100, 100}, {102, 104}, {109, 111}, {107, 103}, {99, 101}, {105, 107},
	}
	bars := make([]ta.Bar, len(data))
	for i, item := range data {
		open, closePrice := num.Double(item.open), num.Double(item.close)
		high, low := open, open
		if closePrice.Less(open) {
			low = closePrice
		} else {
			high = closePrice
		}
		bars[i] = ta.Bar{Period: 24 * time.Hour, End: time.Date(2025, 1, i+1, 12, 0, 0, 0, time.UTC),
			Open: open, High: high, Low: low, Close: closePrice, Volume: num.Double(float64(1000 + i + 1))}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		panic(err)
	}
	return series
}

// BuildParityStrategy 创建第 1 根开仓、第 3 根平仓的固定规则策略。
func BuildParityStrategy() ta.Strategy {
	return ta.Strategy{Name: "Single-entry timing demo", Entry: ta.Fixed(1), Exit: ta.Fixed(3)}
}

// RunParityExecution 使用给定执行配置运行完整区间。
func RunParityExecution(series *ta.Series, strategy ta.Strategy, execution ta.Execution) (ta.Record, error) {
	if execution.Side > ta.Sell {
		execution.Side = ta.Buy
	}
	return series.BacktestRange(strategy, execution, 0, series.Len()-1)
}
