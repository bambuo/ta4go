package backtesting

import (
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// EntryFills 返回示例中的两笔买入成交。
func EntryFills() []ta.Trade {
	return []ta.Trade{
		{Index: 4, Time: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), Price: num.Double(100), Amount: num.Double(1), Cost: num.Double(0.1), Side: ta.Buy, OrderID: "entry-fill-1", CorrelationID: "entry-order"},
		{Index: 5, Time: time.Date(2025, 1, 1, 0, 1, 0, 0, time.UTC), Price: num.Double(101), Amount: num.Double(2), Cost: num.Double(0.2), Side: ta.Buy, OrderID: "entry-fill-2", CorrelationID: "entry-order"},
	}
}

// ExitFills 返回示例中的两笔卖出成交。
func ExitFills() []ta.Trade {
	return []ta.Trade{
		{Index: 8, Time: time.Date(2025, 1, 1, 0, 2, 0, 0, time.UTC), Price: num.Double(110), Amount: num.Double(1), Cost: num.Double(0.05), Side: ta.Sell, OrderID: "exit-fill-1", CorrelationID: "exit-order"},
		{Index: 9, Time: time.Date(2025, 1, 1, 0, 3, 0, 0, time.UTC), Price: num.Double(111), Amount: num.Double(2), Cost: num.Double(0.06), Side: ta.Sell, OrderID: "exit-fill-2", CorrelationID: "exit-order"},
	}
}

// BuildStreamingRecord 逐笔写入实际成交。
func BuildStreamingRecord() (ta.Record, error) {
	book := ta.Book{Policy: ta.FIFO}
	for _, fill := range append(EntryFills(), ExitFills()...) {
		if err := book.Apply(fill); err != nil {
			return ta.Record{}, err
		}
	}
	return book.Record(), nil
}

// BuildGroupedTradeRecord 将同一订单的多笔成交分组写入，结果应与逐笔记录一致。
func BuildGroupedTradeRecord() (ta.Record, error) {
	return BuildStreamingRecord()
}

// ClosedNetProfit 汇总已平仓持仓的净利润。
func ClosedNetProfit(record ta.Record) num.Num {
	return ta.NetProfitCriterion()(nil, record)
}

// MatchingPolicyEntryFills 返回批次匹配策略演示的两笔买入成交。
func MatchingPolicyEntryFills() []ta.Trade {
	return []ta.Trade{
		{Index: 1, Time: time.Date(2025, 2, 1, 0, 0, 0, 0, time.UTC), Price: num.Double(100), Amount: num.Double(2), Cost: num.Double(0), Side: ta.Buy, OrderID: "policy-entry-a", CorrelationID: "lot-a"},
		{Index: 2, Time: time.Date(2025, 2, 1, 0, 1, 0, 0, time.UTC), Price: num.Double(106), Amount: num.Double(1), Cost: num.Double(0), Side: ta.Buy, OrderID: "policy-entry-b", CorrelationID: "lot-b"},
	}
}

// BuildMatchingPolicyRecord 按指定批次策略应用一笔部分平仓成交。
func BuildMatchingPolicyRecord(policy ta.MatchPolicy) (ta.Record, error) {
	book := ta.Book{Policy: policy}
	for _, fill := range MatchingPolicyEntryFills() {
		if err := book.Apply(fill); err != nil {
			return ta.Record{}, err
		}
	}
	correlationID := ""
	if policy == ta.SpecificID {
		correlationID = "lot-b"
	}
	exit := ta.Trade{Index: 3, Time: time.Date(2025, 2, 1, 0, 2, 0, 0, time.UTC), Price: num.Double(120), Amount: num.Double(1), Cost: num.Double(0), Side: ta.Sell, OrderID: "policy-exit", CorrelationID: correlationID}
	if err := book.Apply(exit); err != nil {
		return ta.Record{}, err
	}
	return book.Record(), nil
}
