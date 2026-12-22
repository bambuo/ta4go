package rules

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// OrderBookSource 是盘口观测来源，nil 表示该根 K 线没有捕获到快照。
// ta.OrderBooks 自动满足此接口。
type OrderBookSource interface {
	Value(index int) *ta.OrderBook
	UnstableBars() int
	Series() *ta.Series
}

// LiquidityEvaluation 保存盘口流动性规则的不可变评估快照。
type LiquidityEvaluation struct {
	Index            int
	Book             *ta.OrderBook
	Usable           bool
	Spread           num.Num
	Imbalance        num.Num
	MaximumSpread    num.Num
	MinimumImbalance num.Num
}

func finiteBookNumber(value num.Num) bool {
	return !value.IsNaN() && !(value.IsDouble() && math.IsInf(value.Float64(), 0))
}

// OrderBookLiquidityRule 在盘口可用、价差不超过上限且失衡不低于下限时满足。
type OrderBookLiquidityRule struct {
	ta.EvaluatedRule[LiquidityEvaluation]
	Source           OrderBookSource
	Levels           int
	MaximumSpread    num.Num
	MinimumImbalance num.Num
}

// NewOrderBookLiquidityRule 创建盘口流动性规则并校验档数及数值阈值。
func NewOrderBookLiquidityRule(source OrderBookSource, levels int, maximumSpread, minimumImbalance num.Num) (*OrderBookLiquidityRule, error) {
	if source == nil {
		return nil, errors.New("盘口流动性规则必须提供观测来源")
	}
	series := source.Series()
	if series == nil || series.Len() == 0 {
		return nil, errors.New("盘口流动性规则需要有效行情序列")
	}
	prototype := series.Bar(0).Close
	if !finiteBookNumber(maximumSpread) || !finiteBookNumber(minimumImbalance) {
		return nil, errors.New("盘口流动性阈值必须是有限数值")
	}
	if prototype.IsDouble() != maximumSpread.IsDouble() || prototype.IsDouble() != minimumImbalance.IsDouble() {
		return nil, errors.New("盘口流动性阈值必须与行情数值类型一致")
	}
	zero, one := prototype.FromFloat(0), prototype.FromFloat(1)
	if levels <= 0 || maximumSpread.Less(zero) || minimumImbalance.Less(one.Negate()) || one.Less(minimumImbalance) {
		return nil, errors.New("盘口深度必须为正，最大价差不得为负，最小失衡必须位于 [-1,1]")
	}
	evaluate := func(index int, _ *ta.Record) LiquidityEvaluation {
		warmingUp := index >= 0 && index < series.Len() && index < source.UnstableBars()
		var book *ta.OrderBook
		if !warmingUp {
			book = source.Value(index)
		}
		spread, imbalance := num.NaN(), num.NaN()
		if book != nil {
			spread = book.Spread()
			imbalance = book.Imbalance(levels)
		}
		return LiquidityEvaluation{
			Index: index, Book: book, Usable: finiteBookNumber(spread) && finiteBookNumber(imbalance),
			Spread: spread, Imbalance: imbalance, MaximumSpread: maximumSpread, MinimumImbalance: minimumImbalance,
		}
	}
	rule := &OrderBookLiquidityRule{Source: source, Levels: levels, MaximumSpread: maximumSpread, MinimumImbalance: minimumImbalance}
	rule.EvaluatedRule = ta.NewEvaluatedRule(evaluate, func(result LiquidityEvaluation) bool {
		return result.Usable &&
			(result.Spread.Equal(result.MaximumSpread) || result.Spread.Less(result.MaximumSpread)) &&
			(result.Imbalance.Equal(result.MinimumImbalance) || result.MinimumImbalance.Less(result.Imbalance))
	}).WithName("OrderBookLiquidityRule")
	return rule, nil
}

// OrderBookEvaluatedExampleResult 保存主示例的盘口、规则、组合决策和回测记录。
type OrderBookEvaluatedExampleResult struct {
	Series         *ta.Series
	History        []*ta.OrderBook
	Books          ta.OrderBooks
	Liquidity      *OrderBookLiquidityRule
	Captured       LiquidityEvaluation
	RichFirst      ta.Rule
	LegacyFirst    ta.Rule
	RichDecision   bool
	LegacyDecision bool
	Gap            LiquidityEvaluation
	Record         ta.Record
}

// RunOrderBookEvaluatedExample 使用四根合成行情运行离线盘口规则示例。
func RunOrderBookEvaluatedExample() (OrderBookEvaluatedExampleResult, error) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	closes := []int{100, 102, 98, 97}
	prototype, err := num.Parse("100")
	if err != nil {
		return OrderBookEvaluatedExampleResult{}, fmt.Errorf("构造盘口示例数值类型失败：%w", err)
	}
	bars := make([]ta.Bar, len(closes))
	history := make([]*ta.OrderBook, 0, len(closes))
	for index, price := range closes {
		end := start.Add(time.Duration(index+1) * time.Minute)
		priceNum := prototype.FromFloat(float64(price))
		one, two := prototype.FromFloat(1), prototype.FromFloat(2)
		bars[index] = ta.Bar{Period: time.Minute, End: end,
			Open: priceNum.Sub(one), High: priceNum.Add(one), Low: priceNum.Sub(two),
			Close: priceNum, Volume: prototype.FromFloat(100)}
		metadata := ta.BookMetadata{
			Venue: "synthetic", Instrument: "ASSET/QUOTE", QuantityUnit: "base units",
			EventTime: end.Add(-2 * time.Second), AvailableTime: end.Add(-time.Second),
			Synchronized: index != 2, CompleteBids: true, CompleteAsks: true,
		}
		book, err := ta.NewOrderBook(prototype, metadata,
			[]ta.BookLevel{{Price: priceNum.Sub(one), Amount: prototype.FromFloat(8)}},
			[]ta.BookLevel{{Price: priceNum.Add(one), Amount: two}})
		if err != nil {
			return OrderBookEvaluatedExampleResult{}, fmt.Errorf("构造第 %d 个盘口快照失败：%w", index, err)
		}
		history = append(history, book)
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		return OrderBookEvaluatedExampleResult{}, fmt.Errorf("构造盘口评估示例行情失败：%w", err)
	}
	feed, err := ta.NewBookFeed(prototype, 5*time.Second, ta.BookAtEnd, history...)
	if err != nil {
		return OrderBookEvaluatedExampleResult{}, fmt.Errorf("构造盘口评估示例时间线失败：%w", err)
	}
	books := feed.Align(series)
	liquidity, err := NewOrderBookLiquidityRule(books, 1, prototype.FromFloat(3), prototype.FromFloat(0.25))
	if err != nil {
		return OrderBookEvaluatedExampleResult{}, fmt.Errorf("构造盘口流动性规则失败：%w", err)
	}
	liquidity.SetName("Captured spread and imbalance")
	captured := liquidity.Evaluate(1, nil)
	ordinary := liquidity.Rule()
	price := series.Close().Over(series.Constant(prototype.FromFloat(101)))
	richFirst := ordinary.And(price)
	legacyFirst := price.And(ordinary)
	result := OrderBookEvaluatedExampleResult{
		Series: series, History: history, Books: books, Liquidity: liquidity, Captured: captured,
		RichFirst: richFirst, LegacyFirst: legacyFirst, RichDecision: richFirst(1), LegacyDecision: legacyFirst(1),
	}
	exit := series.Close().Under(series.Constant(prototype.FromFloat(101)))
	result.Record, err = series.Backtest(ta.Strategy{Entry: richFirst, Exit: exit}, ta.Execution{})
	if err != nil {
		return OrderBookEvaluatedExampleResult{}, fmt.Errorf("运行盘口评估示例回测失败：%w", err)
	}
	result.Gap = liquidity.Evaluate(2, nil)
	return result, nil
}
