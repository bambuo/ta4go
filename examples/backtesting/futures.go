package backtesting

import (
	"fmt"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

const (
	PerpetualCapital      = 10_000.0
	PerpetualLeverage     = 3.0
	MaintenanceMarginRate = 0.005
	PerpetualFeeRate      = 0.0005
	PerpetualFundingRate  = 0.0001
	InverseCapital        = 0.5
	InverseLeverage       = 3.0
	InverseFeeRate        = 0.0005
	InverseFundingRate    = 0.0001
)

// CreateFuturesSeries 创建四小时周期的合成永续合约行情，每根 K 线的开高低收均等于给定价格。
func CreateFuturesSeries(prices ...float64) (*ta.Series, error) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	bars := make([]ta.Bar, len(prices))
	for index, price := range prices {
		value := num.Double(price)
		bars[index] = ta.Bar{Period: 4 * time.Hour, End: start.Add(time.Duration(index) * 4 * time.Hour),
			Open: value, High: value, Low: value, Close: value, Volume: num.Double(1000)}
	}
	return ta.NewSeries(bars)
}

// ReciprocalSeries 将报价货币价格转换为倒数价格，并交换高低价。
func ReciprocalSeries(source *ta.Series) (*ta.Series, error) {
	if source == nil || source.Len() == 0 {
		return nil, fmt.Errorf("倒数行情需要有效源序列")
	}
	one := source.Bar(0).Close.FromFloat(1)
	bars := make([]ta.Bar, source.Len())
	for index := range source.Len() {
		bar := source.Bar(index)
		bars[index] = ta.Bar{Period: bar.Period, End: bar.End,
			Open: one.Div(bar.Open), High: one.Div(bar.Low), Low: one.Div(bar.High), Close: one.Div(bar.Close), Volume: bar.Volume}
	}
	return ta.NewSeries(bars)
}

// RunPerpetualFutures 运行线性永续合约回测，结果以报价货币计价。
func RunPerpetualFutures(series *ta.Series, leverage, fundingRate float64) (ta.Record, error) {
	if series == nil || series.Len() == 0 {
		return ta.Record{}, fmt.Errorf("永续合约回测需要有效行情")
	}
	prototype := series.Bar(0).Close
	price := series.Close()
	liquidationLoss := 100 * (1/leverage - MaintenanceMarginRate)
	liquidationStop := ta.StopLossRule(price, prototype.FromFloat(liquidationLoss))
	lastIndex := series.Len() - 1
	strategy := ta.Strategy{
		Entry: ta.Fixed(0),
		ExitWhen: func(index int, record ta.Record) bool {
			return index == lastIndex || liquidationStop(index, record)
		},
	}
	funding := series.FixedFundingRate(prototype.FromFloat(fundingRate), 8*time.Hour)
	fees := ta.LinearFee(prototype.FromFloat(PerpetualFeeRate))
	sizing := ta.BalanceSize(prototype.FromFloat(PerpetualCapital)).Leveraged(prototype.FromFloat(leverage)).RoundedDown(prototype.FromFloat(0.001))
	return series.Backtest(strategy, ta.Execution{Source: ta.CurrentClose, PositionSize: sizing, Fee: fees, Holding: funding.HoldingCost()})
}

// RunInversePerpetualFutures 运行反向永续合约回测，结果以基础代币计价。
func RunInversePerpetualFutures(reciprocal *ta.Series, sizing ta.Sizer, venueFundingRate float64) (ta.Record, error) {
	if reciprocal == nil || reciprocal.Len() == 0 {
		return ta.Record{}, fmt.Errorf("反向永续合约回测需要有效行情")
	}
	prototype := reciprocal.Bar(0).Close
	strategy := ta.Strategy{Entry: ta.Fixed(0), Exit: ta.Fixed(reciprocal.Len() - 1)}
	fees := ta.LinearFee(prototype.FromFloat(InverseFeeRate))
	funding := reciprocal.FixedFundingRate(prototype.FromFloat(-venueFundingRate), 8*time.Hour)
	return reciprocal.Backtest(strategy, ta.Execution{Side: ta.Sell, Source: ta.CurrentClose, PositionSize: sizing, Fee: fees, Holding: funding.HoldingCost()})
}
