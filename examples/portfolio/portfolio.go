// Package portfolio 提供静态投资组合示例。
package portfolio

import (
	"errors"
	"math"
	"slices"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func syntheticSeries(start, dailyDrift, amplitude float64) (*ta.Series, error) {
	firstEnd := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	bars := make([]ta.Bar, 90)
	for day := range bars {
		close := start * (1 + dailyDrift*float64(day) + amplitude*math.Sin(float64(day)/9.0))
		price := num.Double(close)
		bars[day] = ta.Bar{Period: 24 * time.Hour, End: firstEnd.Add(time.Duration(day) * 24 * time.Hour),
			Open: price, High: price, Low: price, Close: price, Volume: num.Double(0)}
	}
	return ta.NewSeries(bars)
}

// BuildStaticPortfolioSeries 创建 60% EQUITY、30% BONDS、10% 现金的合成三资产行情。
func BuildStaticPortfolioSeries() (*ta.PortfolioSeries, error) {
	equity, err := syntheticSeries(100, 0.004, 0.08)
	if err != nil {
		return nil, err
	}
	bonds, err := syntheticSeries(50, 0.0005, 0.01)
	if err != nil {
		return nil, err
	}
	return ta.NewPortfolioSeries([]ta.PortfolioSeriesInput{{Asset: "EQUITY", Series: equity}, {Asset: "BONDS", Series: bonds}})
}

// BuildStaticPortfolioAllocation 返回示例静态目标权重。
func BuildStaticPortfolioAllocation() (*ta.PortfolioAllocation, error) {
	return ta.NewPortfolioAllocation([]ta.PortfolioWeight{{Asset: "EQUITY", Weight: num.Double(0.6)}, {Asset: "BONDS", Weight: num.Double(0.3)}})
}

// StaticPortfolioResults 保存买入持有、每月再平衡和漂移带再平衡的结果。
type StaticPortfolioResults struct {
	BuyAndHold *ta.PortfolioExecutionResult
	Monthly    *ta.PortfolioExecutionResult
	Banded     *ta.PortfolioExecutionResult
}

// RunStaticPortfolioBacktest 运行静态示例的三种投资组合管理方式。
func RunStaticPortfolioBacktest() (StaticPortfolioResults, error) {
	series, err := BuildStaticPortfolioSeries()
	if err != nil {
		return StaticPortfolioResults{}, err
	}
	allocation, err := BuildStaticPortfolioAllocation()
	if err != nil {
		return StaticPortfolioResults{}, err
	}
	manager, err := ta.NewPortfolioSeriesManagerWithCost(series, ta.LinearFee(num.Double(0.001)))
	if err != nil {
		return StaticPortfolioResults{}, err
	}
	initialCash := num.Double(10000)
	buyAndHold, err := manager.Run(allocation, initialCash)
	if err != nil {
		return StaticPortfolioResults{}, err
	}
	monthlyPolicy, err := ta.RebalanceFirstBarOf(ta.PortfolioCalendarMonth, time.UTC)
	if err != nil {
		return StaticPortfolioResults{}, err
	}
	monthly, err := manager.RunWithPolicy(allocation, initialCash, monthlyPolicy)
	if err != nil {
		return StaticPortfolioResults{}, err
	}
	bandPolicy, err := ta.RebalanceWhenDriftExceeds(0.03)
	if err != nil {
		return StaticPortfolioResults{}, err
	}
	banded, err := manager.RunWithPolicy(allocation, initialCash, bandPolicy)
	if err != nil {
		return StaticPortfolioResults{}, err
	}
	return StaticPortfolioResults{BuyAndHold: buyAndHold, Monthly: monthly, Banded: banded}, nil
}

// NormalizeDailySeries 将任意时刻的 K 线归一化为每个 UTC 日期一根午夜结束的日线，重复日期保留最后一条。
func NormalizeDailySeries(ticker string, raw *ta.Series) (*ta.Series, error) {
	if raw == nil {
		return nil, errors.New("日线归一化需要有效行情序列")
	}
	byDate := map[time.Time]ta.Bar{}
	dates := make([]time.Time, 0)
	for i := range raw.Len() {
		bar := raw.Bar(i)
		date := bar.End.UTC().Truncate(24 * time.Hour)
		if _, exists := byDate[date]; !exists {
			dates = append(dates, date)
		}
		byDate[date] = bar
	}
	slices.SortFunc(dates, func(left, right time.Time) int { return left.Compare(right) })
	bars := make([]ta.Bar, len(dates))
	for i, date := range dates {
		source := byDate[date]
		bars[i] = ta.Bar{Period: 24 * time.Hour, End: date, Open: source.Open, High: source.High, Low: source.Low, Close: source.Close, Volume: source.Volume, Amount: source.Amount}
	}
	_ = ticker
	return ta.NewSeries(bars)
}
