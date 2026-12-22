package backtesting

import (
	"fmt"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// FuturesRecipeCapital 是现货与永续合约对比使用的承诺资本。
const FuturesRecipeCapital = 1_000

// FuturesRecipeThreshold 是资金费感知策略的入场费率上限。
const FuturesRecipeThreshold = 0.001

// HistoricalSettlementRates 返回逐根的历史结算费率，NaN 表示该根没有结算。
func HistoricalSettlementRates(series *ta.Series) ta.Indicator {
	prototype := series.Bar(0).Close
	return ta.NewFixedNumIndicator(series,
		prototype.FromFloat(0.0005), prototype.FromFloat(0.001), num.NaN(),
		prototype.FromFloat(-0.002), num.NaN())
}

// LatestObservedRates 前向填充最近一次观测到的有限结算费率。
func LatestObservedRates(series *ta.Series, settlementRates ta.Indicator) ta.Indicator {
	latest := num.NaN()
	return series.Map(0, func(index int, _ ta.Bar) num.Num {
		observed := settlementRates.Value(index)
		if !observed.IsNaN() {
			latest = observed
		}
		return latest
	})
}

// MinimumCommission 按比例收取佣金，不足最低佣金时按最低值收取。
func MinimumCommission(rate, minimum num.Num) ta.TransactionCost {
	return func(price, amount num.Num) num.Num {
		if amount.IsZero() {
			return amount.FromFloat(0)
		}
		proportional := price.Mul(amount).Mul(rate)
		if proportional.Less(minimum) {
			return minimum
		}
		return proportional
	}
}

// FundingAwareStrategy 在观测费率有限且低于阈值时入场，并在最后一根平仓。
func FundingAwareStrategy(series *ta.Series, rateSignal ta.Indicator, threshold num.Num) ta.Strategy {
	observedRate := ta.Rule(func(index int) bool { return !rateSignal.Value(index).IsNaN() })
	entry := func(index int) bool {
		return observedRate(index) && rateSignal.Value(index).Less(threshold)
	}
	return ta.Strategy{Entry: entry, Exit: ta.Fixed(series.Len() - 1)}
}

// FuturesRecipeReport 汇总一份现货或永续合约执行结果。
type FuturesRecipeReport struct {
	EntryAmount     num.Num
	Fees            num.Num
	Funding         num.Num
	NetProfit       num.Num
	ReturnOnCapital num.Num
	DrawdownShare   num.Num
	GrossProfitLoss num.Num
	EntryIndex      int
	ExitIndex       int
	EntryPrice      num.Num
	ExitPrice       num.Num
}

// RunFuturesRecipes 使用合成行情比较现货与线性永续合约：
// 两者共用最小佣金、资金费感知策略和数量步长，永续一侧额外计入历史资金结算。
func RunFuturesRecipes(series *ta.Series) (FuturesRecipeReport, FuturesRecipeReport, error) {
	if series == nil || series.Len() == 0 {
		return FuturesRecipeReport{}, FuturesRecipeReport{}, fmt.Errorf("永续合约对照需要有效行情")
	}
	prototype := series.Bar(0).Close
	settlementRates := HistoricalSettlementRates(series)
	rateSignal := LatestObservedRates(series, settlementRates)
	strategy := FundingAwareStrategy(series, rateSignal, prototype.FromFloat(FuturesRecipeThreshold))
	fees := MinimumCommission(prototype.FromFloat(0.001), prototype.FromFloat(0.25))
	step := prototype.FromFloat(0.001)
	capital := prototype.FromFloat(FuturesRecipeCapital)
	spot, err := runFuturesRecipe(series, strategy, fees, nil, 2, 1, step, capital)
	if err != nil {
		return FuturesRecipeReport{}, FuturesRecipeReport{}, err
	}
	perpetual, err := runFuturesRecipe(series, strategy, fees, ta.NewFundingCost(settlementRates, series.Close()).HoldingCost(), 2, 3, step, capital)
	if err != nil {
		return FuturesRecipeReport{}, FuturesRecipeReport{}, err
	}
	return spot, perpetual, nil
}

func runFuturesRecipe(series *ta.Series, strategy ta.Strategy, fees ta.TransactionCost,
	holding ta.HoldingCost, baseAmount, leverage float64, step, capital num.Num) (FuturesRecipeReport, error) {
	prototype := series.Bar(0).Close
	sizing := ta.FixedSize(prototype.FromFloat(baseAmount)).
		Leveraged(prototype.FromFloat(leverage)).RoundedDown(step)
	record, err := series.Backtest(strategy, ta.Execution{
		Source:       ta.CurrentClose,
		PositionSize: sizing,
		Fee:          fees,
		Holding:      holding,
	})
	if err != nil {
		return FuturesRecipeReport{}, err
	}
	if len(record.Closed) == 0 {
		return FuturesRecipeReport{}, fmt.Errorf("对照执行没有产生已平仓交易")
	}
	position := record.Closed[0]
	return FuturesRecipeReport{
		EntryAmount:     position.Entry.Amount,
		Fees:            position.Entry.Cost.Add(position.Exit.Cost),
		Funding:         position.HoldingCost,
		NetProfit:       ta.NetProfitLossCriterion()(series, record),
		ReturnOnCapital: ta.ReturnOnCapitalCriterionWith(ta.PercentageReturn, capital)(series, record),
		DrawdownShare:   ta.MaximumAbsoluteDrawdownCriterion()(series, record).Div(capital),
		GrossProfitLoss: ta.GrossProfitLossCriterion()(series, record),
		EntryIndex:      position.Entry.Index,
		ExitIndex:       position.Exit.Index,
		EntryPrice:      position.Entry.Price,
		ExitPrice:       position.Exit.Price,
	}, nil
}

// FillRecordingSummary 汇总记录式交易记录的毛利、费用、持仓成本与净利。
type FillRecordingSummary struct {
	Gross    num.Num
	Fees     num.Num
	Holding  num.Num
	Net      num.Num
	Position []ta.Position
}

// BuildFillRecordingRecord 构建已确认成交与资金结算的记录式交易记录：
// 两笔买入开仓、索引 3 支付 6 的资金费、部分平仓、索引 5 收到 2 的资金费，最后全部平仓。
func BuildFillRecordingRecord() (*ta.Book, error) {
	two := num.Double(2)
	one := num.Double(1)
	book := ta.Book{}
	if err := book.Apply(ta.Trade{Index: 0, Price: num.Double(100), Side: ta.Buy,
		Amount: two, Cost: two, OrderID: "entry-1", CorrelationID: "lot-1"}); err != nil {
		return nil, err
	}
	if err := book.Apply(ta.Trade{Index: 1, Price: num.Double(105), Side: ta.Buy,
		Amount: one, Cost: one, OrderID: "entry-2", CorrelationID: "lot-2"}); err != nil {
		return nil, err
	}
	if err := book.RecordHoldingCost(3, num.Double(6)); err != nil {
		return nil, err
	}
	if err := book.Apply(ta.Trade{Index: 4, Price: num.Double(110), Side: ta.Sell,
		Amount: one, Cost: one, OrderID: "exit-1"}); err != nil {
		return nil, err
	}
	if err := book.RecordHoldingCost(5, num.Double(-2)); err != nil {
		return nil, err
	}
	if err := book.Apply(ta.Trade{Index: 6, Price: num.Double(110), Side: ta.Sell,
		Amount: two, Cost: two, OrderID: "exit-2"}); err != nil {
		return nil, err
	}
	return &book, nil
}

// SummarizeFillRecording 返回记录式交易记录的汇总与逐笔持仓。
func SummarizeFillRecording(book *ta.Book) FillRecordingSummary {
	record := book.Record()
	summary := FillRecordingSummary{Position: record.Closed}
	summary.Gross = num.Double(0)
	summary.Holding = num.Double(0)
	for _, position := range record.Closed {
		summary.Gross = summary.Gross.Add(position.GrossProfit())
		summary.Holding = summary.Holding.Add(position.HoldingCost)
	}
	summary.Fees = record.RecordedTotalFees()
	summary.Net = summary.Gross.Sub(summary.Fees).Sub(summary.Holding)
	return summary
}
