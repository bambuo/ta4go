package backtesting

import (
	"fmt"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// OrderBookBacktestResult 保存盘口回测的行情、对齐指标、信号、成交记录和首快照。
// 成交采用下一根 K 线开盘价，且不模拟手续费。
type OrderBookBacktestResult struct {
	Series    *ta.Series
	History   []*ta.OrderBook
	Books     ta.OrderBooks
	Spread    ta.Indicator
	Imbalance ta.Indicator
	Ready     ta.Rule
	Entry     ta.Rule
	Record    ta.Record
}

// BuildOrderBookBacktest 用六根合成行情构造盘口时间线并运行策略。
func BuildOrderBookBacktest() (OrderBookBacktestResult, error) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	closes := []int{100, 102, 104, 103, 99, 98}
	prototype, err := num.Parse("100")
	if err != nil {
		return OrderBookBacktestResult{}, fmt.Errorf("构造盘口数值类型失败：%w", err)
	}
	bars := make([]ta.Bar, len(closes))
	history := make([]*ta.OrderBook, 0, len(closes))
	for index, price := range closes {
		closeTime := start.Add(time.Duration(index+1) * time.Minute)
		priceNum := prototype.FromFloat(float64(price))
		one := prototype.FromFloat(1)
		two := prototype.FromFloat(2)
		bars[index] = ta.Bar{
			Period: time.Minute,
			End:    closeTime,
			Open:   priceNum.Sub(one),
			High:   priceNum.Add(one),
			Low:    priceNum.Sub(two),
			Close:  priceNum,
			Volume: prototype.FromFloat(100),
		}
		metadata := ta.BookMetadata{
			Venue:         "synthetic",
			Instrument:    "ASSET/QUOTE",
			QuantityUnit:  "base units",
			EventTime:     closeTime.Add(-2 * time.Second),
			AvailableTime: closeTime.Add(-time.Second),
			Synchronized:  index != 3,
			CompleteBids:  true,
			CompleteAsks:  true,
		}
		bids := []ta.BookLevel{
			{Price: priceNum.Sub(one), Amount: prototype.FromFloat(8)},
			{Price: priceNum.Sub(two), Amount: prototype.FromFloat(4)},
		}
		asks := []ta.BookLevel{
			{Price: priceNum.Add(one), Amount: two},
			{Price: priceNum.Add(two), Amount: two},
		}
		book, err := ta.NewOrderBook(prototype, metadata, bids, asks)
		if err != nil {
			return OrderBookBacktestResult{}, fmt.Errorf("第 %d 个盘口快照构造失败：%w", index, err)
		}
		history = append(history, book)
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		return OrderBookBacktestResult{}, fmt.Errorf("构造盘口示例行情失败：%w", err)
	}
	feed, err := ta.NewBookFeed(prototype, 5*time.Second, ta.BookAtEnd, history...)
	if err != nil {
		return OrderBookBacktestResult{}, fmt.Errorf("构造盘口时间线失败：%w", err)
	}
	books := feed.Align(series)
	spread := books.Spread()
	imbalance := books.Imbalance(2)
	ready := books.Ready(2)
	closePrice := series.Close()
	three := prototype.FromFloat(3)
	quarter, err := num.Parse("0.25")
	if err != nil {
		return OrderBookBacktestResult{}, fmt.Errorf("解析失衡阈值失败：%w", err)
	}
	entry := ready.
		And(spread.Under(series.Constant(three))).
		And(imbalance.Over(series.Constant(quarter))).
		And(closePrice.Over(series.Constant(prototype.FromFloat(101))))
	exit := closePrice.Under(series.Constant(prototype.FromFloat(101)))
	record, err := series.Backtest(ta.Strategy{Entry: entry, Exit: exit}, ta.Execution{})
	if err != nil {
		return OrderBookBacktestResult{}, fmt.Errorf("运行盘口回测失败：%w", err)
	}
	return OrderBookBacktestResult{
		Series: series, History: history, Books: books, Spread: spread,
		Imbalance: imbalance, Ready: ready, Entry: entry, Record: record,
	}, nil
}

// RunOrderBookBacktest 返回盘口回测产生的交易记录，成交按下一根开盘价执行。
func RunOrderBookBacktest() (ta.Record, error) {
	result, err := BuildOrderBookBacktest()
	return result.Record, err
}
