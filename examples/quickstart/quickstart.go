// Package quickstart 提供 SMA 交叉快速入门策略示例。
package quickstart

import (
	"errors"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// Result 保存快速入门策略、成交记录和演示计算的四项绩效。
type Result struct {
	Series        *ta.Series
	Strategy      ta.Strategy
	Record        ta.Record
	NetReturn     num.Num
	WinRate       num.Num
	ReturnOverMDD num.Num
	VersusBuyHold num.Num
}

// BuildStrategy 创建 50/200 SMA 金叉入场，以及死叉、5% 止损或 6% 止盈离场策略。
func BuildStrategy(series *ta.Series) ta.Strategy {
	closePrice := series.Close()
	shortSMA, longSMA := closePrice.SMA(50), closePrice.SMA(200)
	prototype := series.Bar(0).Close
	buyingRule := shortSMA.CrossedUp(longSMA)
	crossDown := shortSMA.CrossedDown(longSMA)
	stopLoss := ta.StopLossRule(closePrice, prototype.FromFloat(5))
	stopGain := ta.StopGainRule(closePrice, prototype.FromFloat(6))
	return ta.Strategy{
		Name: "SMA Crossover Strategy", Entry: buyingRule,
		ExitWhen: func(index int, record ta.Record) bool {
			return crossDown(index) || stopLoss(index, record) || stopGain(index, record)
		},
	}
}

// Run 使用默认的下一根开盘价、一单位、零费用执行并计算快速入门指标。
func Run(series *ta.Series) (Result, error) {
	if series == nil || series.Len() == 0 {
		return Result{}, errors.New("快速入门策略需要有效行情")
	}
	strategy := BuildStrategy(series)
	record, err := series.Backtest(strategy, ta.Execution{})
	if err != nil {
		return Result{}, err
	}
	prototype := series.Bar(0).Close
	netReturn := ta.NetReturnCriterion(ta.MultiplicativeReturn)
	return Result{
		Series: series, Strategy: strategy, Record: record,
		NetReturn:     netReturn.Calculate(series, record),
		WinRate:       ta.PositionsRatioCriterion(true, ta.DecimalReturn)(series, record),
		ReturnOverMDD: ta.ReturnOverMaxDrawdownCriterion(ta.DecimalReturn)(series, record),
		VersusBuyHold: ta.VersusEnterAndHoldReturnCriterion(netReturn, ta.HoldBenchmark{Side: ta.Buy, Amount: prototype.FromFloat(1)}, ta.MultiplicativeReturn)(series, record),
	}, nil
}
