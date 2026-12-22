package backtesting

import (
	"errors"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// CoinbaseBacktestResult 保存风险管理和简化策略的成交记录及示例展示的全部指标。
type CoinbaseBacktestResult struct {
	Series               *ta.Series
	RiskManagedStrategy  ta.Strategy
	SimpleStrategy       ta.Strategy
	RiskManagedRecord    ta.Record
	SimpleRecord         ta.Record
	GrossReturn          num.Num
	GrossProfitLoss      num.Num
	NetReturn            num.Num
	NetProfitLoss        num.Num
	TransactionCosts     num.Num
	AverageProfit        num.Num
	AverageLoss          num.Num
	MaxConsecutiveProfit num.Num
	MaxConsecutiveLoss   num.Num
	ValueAtRisk95        num.Num
	SimpleNetReturn      num.Num
	StrategyNetReturn    num.Num
	NetReturnDifference  num.Num
}

// RunCoinbaseBacktest 在给定日线或任意 Coinbase 行情上复刻高级风险管理回测。
func RunCoinbaseBacktest(series *ta.Series) (CoinbaseBacktestResult, error) {
	if series == nil || series.Len() == 0 {
		return CoinbaseBacktestResult{}, errors.New("Coinbase 回测需要有效行情")
	}
	prototype := series.Bar(0).Close
	closePrice := series.Close()
	macd := closePrice.MACD(12, 26)
	macdLines := macd.MACDSignal(9)
	keltnerMultiplier := prototype.FromFloat(2.0)
	keltner, err := ta.NewKeltnerChannelFacade(series, 20, 10, keltnerMultiplier)
	if err != nil {
		return CoinbaseBacktestResult{}, err
	}
	vwap := series.VWAP(series.Len())
	mfi := series.MoneyFlowIndex(14)
	macdBullish := macd.CrossedUp(macdLines.Signal)
	macdBearish := macd.CrossedDown(macdLines.Signal)
	priceAboveVWAP := closePrice.Over(vwap)
	priceAboveMiddle := closePrice.Over(keltner.Middle)
	mfiNotOverbought := mfi.Under(series.Constant(prototype.FromFloat(80)))
	buying := macdBullish.And(priceAboveVWAP).And(priceAboveMiddle).And(mfiNotOverbought)
	trailingStop := ta.TrailingStopLossRule(closePrice, prototype.FromFloat(5.0))
	stopGain := ta.StopGainRule(closePrice, prototype.FromFloat(15.0))
	priceBelowLower := closePrice.Under(keltner.Lower)
	riskStrategy := ta.Strategy{Name: "MACD Trend Following (Risk Managed)", Entry: buying, ExitWhen: func(index int, record ta.Record) bool {
		return macdBearish(index) || trailingStop(index, record) || stopGain(index, record) || priceBelowLower(index)
	}}
	simpleBuying := macdBullish.And(priceAboveVWAP)
	simpleStrategy := ta.Strategy{Name: "MACD Simple (No Trailing Stop)", Entry: simpleBuying, ExitWhen: func(index int, record ta.Record) bool {
		return macdBearish(index) || stopGain(index, record) || priceBelowLower(index)
	}}
	riskRecord, err := series.Backtest(riskStrategy, ta.Execution{})
	if err != nil {
		return CoinbaseBacktestResult{}, err
	}
	simpleRecord, err := series.Backtest(simpleStrategy, ta.Execution{})
	if err != nil {
		return CoinbaseBacktestResult{}, err
	}
	netReturn := ta.NetReturnCriterion(ta.MultiplicativeReturn)
	costRate, _ := num.Parse("0.005")
	initial, _ := num.Parse("10000")
	zero, _ := num.Parse("0")
	strategyNet := netReturn.Calculate(series, riskRecord)
	simpleNet := netReturn.Calculate(series, simpleRecord)
	return CoinbaseBacktestResult{
		Series: series, RiskManagedStrategy: riskStrategy, SimpleStrategy: simpleStrategy,
		RiskManagedRecord: riskRecord, SimpleRecord: simpleRecord,
		GrossReturn:     ta.GrossReturnCriterion(ta.MultiplicativeReturn).Calculate(series, riskRecord),
		GrossProfitLoss: ta.GrossProfitLossCriterion()(series, riskRecord),
		NetReturn:       strategyNet, NetProfitLoss: ta.NetProfitLossCriterion()(series, riskRecord),
		TransactionCosts: ta.LinearTransactionCostCriterion(initial, costRate, zero)(series, riskRecord),
		AverageProfit:    ta.NetAverageProfitCriterion()(series, riskRecord), AverageLoss: ta.NetAverageLossCriterion()(series, riskRecord),
		MaxConsecutiveProfit: ta.MaxConsecutiveProfitCriterion()(series, riskRecord), MaxConsecutiveLoss: ta.MaxConsecutiveLossCriterion()(series, riskRecord),
		ValueAtRisk95:   ta.ValueAtRiskCriterion(0.95, ta.MultiplicativeReturn)(series, riskRecord),
		SimpleNetReturn: simpleNet, StrategyNetReturn: strategyNet, NetReturnDifference: strategyNet.Sub(simpleNet),
	}, nil
}
