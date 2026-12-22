package backtesting

import (
	"errors"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// YahooFinanceBacktestResult 保存多指标均值回归策略示例的全部绩效。
type YahooFinanceBacktestResult struct {
	Series                *ta.Series
	Strategy              ta.Strategy
	Record                ta.Record
	NetReturn             num.Num
	WinRate               num.Num
	ReturnOverMaxDrawdown num.Num
	MaximumDrawdown       num.Num
	Expectancy            num.Num
	SQN                   num.Num
	VersusBuyHold         num.Num
}

// RunYahooFinanceBacktest 在给定 OHLCV 序列上复刻布林带均值回归示例。
func RunYahooFinanceBacktest(series *ta.Series) (YahooFinanceBacktestResult, error) {
	if series == nil || series.Len() == 0 {
		return YahooFinanceBacktestResult{}, errors.New("Yahoo Finance 回测需要有效行情")
	}
	prototype := series.Bar(0).Close
	closePrice := series.Close()
	bollinger := closePrice.Bollinger(20, prototype.FromFloat(2.0))
	rsi := closePrice.RSI(14)
	obv := series.OBV()
	vortex := series.Vortex(14).Difference
	ultimate := series.UltimateOscillator(7, 14, 28)
	priceAtLower := closePrice.Under(bollinger.Lower).Or(closePrice.CrossedDown(bollinger.Lower))
	rsiOversold := rsi.Under(series.Constant(prototype.FromFloat(45)))
	obvRising := obv.Over(obv.Previous(1))
	vortexBullish := vortex.Over(series.Constant(prototype.FromFloat(0)))
	ultimateBullish := ultimate.Over(series.Constant(prototype.FromFloat(50)))
	priceBelowMiddle := closePrice.Under(bollinger.Middle)
	buying := priceAtLower.And(rsiOversold).And(obvRising.Or(priceBelowMiddle)).And(vortexBullish).And(ultimateBullish)
	exitBand := closePrice.CrossedUp(bollinger.Upper).Or(closePrice.Over(bollinger.Upper))
	exitRSI := rsi.Over(series.Constant(prototype.FromFloat(65)))
	atrStop := ta.AverageTrueRangeStopLossRule(closePrice, 14, prototype.FromFloat(2.5))
	vortexBearish := vortex.Under(series.Constant(prototype.FromFloat(0)))
	strategy := ta.Strategy{Name: "Bollinger Bands Mean Reversion (Trend-Confirmed)", Entry: buying, ExitWhen: func(index int, record ta.Record) bool {
		return exitBand(index) || exitRSI(index) || atrStop(index, record) || vortexBearish(index)
	}}
	record, err := series.Backtest(strategy, ta.Execution{})
	if err != nil {
		return YahooFinanceBacktestResult{}, err
	}
	netReturn := ta.NetReturnCriterion(ta.MultiplicativeReturn)
	return YahooFinanceBacktestResult{
		Series: series, Strategy: strategy, Record: record,
		NetReturn:             netReturn.Calculate(series, record),
		WinRate:               ta.PositionsRatioCriterion(true, ta.DecimalReturn)(series, record),
		ReturnOverMaxDrawdown: ta.ReturnOverMaxDrawdownCriterion(ta.DecimalReturn)(series, record),
		MaximumDrawdown:       ta.MaximumDrawdownCriterion()(series, record),
		Expectancy:            ta.ExpectancyCriterion()(series, record), SQN: ta.SqnCriterion()(series, record),
		VersusBuyHold: ta.VersusEnterAndHoldReturnCriterion(netReturn, ta.HoldBenchmark{Side: ta.Buy, Amount: prototype.FromFloat(1)}, ta.MultiplicativeReturn)(series, record),
	}, nil
}
