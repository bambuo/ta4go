package analysis

import (
	"errors"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/strategies"
	"github.com/biuware/ta4go/num"
)

// StrategyAnalysisResult 保存 MovingMomentum 策略在给定行情上的完整分析指标。
type StrategyAnalysisResult struct {
	Series                *ta.Series
	Strategy              ta.Strategy
	Record                ta.Record
	GrossReturn           num.Num
	NetReturn             num.Num
	NumberOfBars          num.Num
	AverageReturnPerBar   num.Num
	NumberOfPositions     num.Num
	WinningPositionsRatio num.Num
	MaximumDrawdown       num.Num
	ReturnOverMaxDrawdown num.Num
	LinearTransactionCost num.Num
	BuyAndHoldReturn      num.Num
	VersusEnterAndHold    num.Num
}

// RunStrategyAnalysis 运行默认的 MovingMomentum 策略分析示例。
func RunStrategyAnalysis(series *ta.Series) (StrategyAnalysisResult, error) {
	if series == nil || series.Len() == 0 {
		return StrategyAnalysisResult{}, errors.New("策略分析示例需要有效行情")
	}
	strategy := strategies.BuildMovingMomentumStrategy(series)
	record, err := series.Backtest(strategy, ta.Execution{})
	if err != nil {
		return StrategyAnalysisResult{}, err
	}
	prototype := series.Bar(0).Close
	gross := ta.GrossReturnCriterion(ta.MultiplicativeReturn)
	netReturn := ta.NetReturnCriterion(ta.MultiplicativeReturn)
	net := netReturn.Calculate(series, record)
	costRate, err := num.Parse("0.005")
	if err != nil {
		return StrategyAnalysisResult{}, err
	}
	capital, err := num.Parse("1000")
	if err != nil {
		return StrategyAnalysisResult{}, err
	}
	return StrategyAnalysisResult{
		Series: series, Strategy: strategy, Record: record,
		GrossReturn: gross.Calculate(series, record), NetReturn: net,
		NumberOfBars:          ta.NumberOfBarsCriterion()(series, record),
		AverageReturnPerBar:   ta.AverageReturnPerBarCriterion(ta.MultiplicativeReturn)(series, record),
		NumberOfPositions:     ta.NumberOfPositionsCriterion()(series, record),
		WinningPositionsRatio: ta.PositionsRatioCriterion(true, ta.DecimalReturn)(series, record),
		MaximumDrawdown:       ta.MaximumDrawdownCriterion()(series, record),
		ReturnOverMaxDrawdown: ta.ReturnOverMaxDrawdownCriterion(ta.DecimalReturn)(series, record),
		LinearTransactionCost: ta.LinearTransactionCostCriterion(capital, costRate, prototype.FromFloat(0))(series, record),
		BuyAndHoldReturn:      ta.EnterAndHoldCriterion(ta.Buy, prototype.FromFloat(1), netReturn.Calculate)(series, record),
		VersusEnterAndHold:    ta.VersusEnterAndHoldReturnCriterion(netReturn, ta.HoldBenchmark{Side: ta.Buy, Amount: prototype.FromFloat(1)}, ta.MultiplicativeReturn)(series, record),
	}, nil
}

// TradeCostPosition 保存单笔卖空持仓的借贷和交易费用。
type TradeCostPosition struct {
	EntryIndex  int
	ExitIndex   int
	Periods     int
	HoldingCost num.Num
	EntryCost   num.Num
	ExitCost    num.Num
	Profit      num.Num
}

// TradeCostResult 保存短仓动量策略及逐仓费用。
type TradeCostResult struct {
	Series    *ta.Series
	Strategy  ta.Strategy
	Record    ta.Record
	Positions []TradeCostPosition
}

// BuildShortSellingMomentumStrategy 创建交易成本示例中的短仓动量策略。
func BuildShortSellingMomentumStrategy(series *ta.Series) ta.Strategy {
	closePrice := series.Close()
	shortSMA, longSMA := closePrice.SMA(10), closePrice.SMA(50)
	return ta.Strategy{Name: "Momentum short-selling strategy", Entry: shortSMA.Over(longSMA), Exit: shortSMA.Under(longSMA)}
}

// RunTradeCost 运行交易成本示例，按开仓方向做空并收取线性借贷与交易费用。
func RunTradeCost(series *ta.Series) (TradeCostResult, error) {
	if series == nil || series.Len() == 0 {
		return TradeCostResult{}, errors.New("交易成本示例需要有效行情")
	}
	transactionModel, err := ta.NewLinearTransactionCostModel(0.0005)
	if err != nil {
		return TradeCostResult{}, err
	}
	borrowingModel, err := ta.NewLinearBorrowingCostModel(0.00001, ta.ShortOnly)
	if err != nil {
		return TradeCostResult{}, err
	}
	strategy := BuildShortSellingMomentumStrategy(series)
	execution := ta.Execution{
		Side: ta.Sell, Fee: transactionModel.CalculateTrade,
		Holding: func(entry, exit ta.Trade) num.Num {
			return borrowingModel.CalculatePositionAt(ta.Position{Entry: entry, Exit: exit}, exit.Index)
		},
	}
	record, err := series.Backtest(strategy, execution)
	if err != nil {
		return TradeCostResult{}, err
	}
	positions := make([]TradeCostPosition, len(record.Closed))
	for i, position := range record.Closed {
		positions[i] = TradeCostPosition{
			EntryIndex: position.Entry.Index, ExitIndex: position.Exit.Index,
			Periods: position.Exit.Index - position.Entry.Index, HoldingCost: position.HoldingCost,
			EntryCost: position.Entry.Cost, ExitCost: position.Exit.Cost, Profit: position.Profit(),
		}
	}
	return TradeCostResult{Series: series, Strategy: strategy, Record: record, Positions: positions}, nil
}
