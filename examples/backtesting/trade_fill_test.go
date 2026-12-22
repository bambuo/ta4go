package backtesting_test

import (
	"strconv"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/backtesting"
)

func TestTradeFillRecordingExampleBehavior(t *testing.T) {
	streaming, err := backtesting.BuildStreamingRecord()
	if err != nil {
		t.Fatal(err)
	}
	streamingAgain, err := backtesting.BuildStreamingRecord()
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := backtesting.BuildGroupedTradeRecord()
	if err != nil {
		t.Fatal(err)
	}
	if len(streaming.Closed) != 2 || streaming.Open != nil || len(streaming.Lots) != 0 {
		t.Fatalf("逐笔记录状态不正确：已平仓 %d，未平仓 %v，批次 %d",
			len(streaming.Closed), streaming.Open, len(streaming.Lots))
	}
	if !streaming.IsClosed() || streaming.PositionCount() != 2 {
		t.Error("逐笔记录应完成两笔平仓")
	}
	if len(grouped.Closed) != len(streaming.Closed) || grouped.Open != nil || len(grouped.Lots) != 0 {
		t.Fatalf("分组记录状态不正确：已平仓 %d，未平仓 %v，批次 %d",
			len(grouped.Closed), grouped.Open, len(grouped.Lots))
	}
	if len(streamingAgain.Closed) != len(streaming.Closed) {
		t.Error("重复构建的逐笔记录已平仓数量不同")
	}

	entries := backtesting.EntryFills()
	exits := backtesting.ExitFills()
	if len(entries) != len(streaming.Closed) || len(exits) != len(streaming.Closed) {
		t.Fatalf("成交明细数量 %d/%d 与已平仓数量 %d 不一致",
			len(entries), len(exits), len(streaming.Closed))
	}
	profitSum := 0.0
	for i := range streaming.Closed {
		left, right := streaming.Closed[i], grouped.Closed[i]
		if left.Entry.Index != right.Entry.Index || left.Exit.Index != right.Exit.Index ||
			!sameNumber(left.Entry.Price, right.Entry.Price) || !sameNumber(left.Exit.Price, right.Exit.Price) ||
			!sameNumber(left.Entry.Amount, right.Entry.Amount) || !sameNumber(left.Exit.Amount, right.Exit.Amount) ||
			!sameNumber(left.Entry.Cost, right.Entry.Cost) || !sameNumber(left.Exit.Cost, right.Exit.Cost) ||
			!sameNumber(left.Profit(), right.Profit()) {
			t.Errorf("第 %d 笔逐笔与分组记录不一致", i)
		}
		repeated := streamingAgain.Closed[i]
		if left.Entry.Index != repeated.Entry.Index || left.Exit.Index != repeated.Exit.Index ||
			!sameNumber(left.Entry.Price, repeated.Entry.Price) || !sameNumber(left.Exit.Price, repeated.Exit.Price) ||
			!sameNumber(left.Profit(), repeated.Profit()) {
			t.Errorf("第 %d 笔逐笔记录重复构建不一致", i)
		}

		entry, exit := entries[i], exits[i]
		if left.Entry.Index != entry.Index || left.Exit.Index != exit.Index ||
			!sameNumber(left.Entry.Price, entry.Price) || !sameNumber(left.Exit.Price, exit.Price) ||
			!sameNumber(left.Entry.Amount, entry.Amount) || !sameNumber(left.Exit.Amount, exit.Amount) {
			t.Errorf("第 %d 笔平仓批次未按 FIFO 配对成交明细", i)
		}
		if left.Entry.Index >= left.Exit.Index || left.Entry.Side != ta.Buy || left.Exit.Side != ta.Sell {
			t.Errorf("第 %d 笔成交索引或方向无效：%d→%d，方向 %d/%d",
				i, left.Entry.Index, left.Exit.Index, left.Entry.Side, left.Exit.Side)
		}
		wantProfit := exit.Price.Float64()*exit.Amount.Float64() -
			entry.Price.Float64()*entry.Amount.Float64() -
			entry.Cost.Float64() - exit.Cost.Float64()
		if !nearly(left.Profit().Float64(), wantProfit) {
			t.Errorf("第 %d 笔利润 %s 应等于价差减费用 %g", i, left.Profit(), wantProfit)
		}
		if !(left.GrossProfit().Float64() > 0) || !(left.Profit().Float64() > 0) {
			t.Errorf("第 %d 笔盈利交易应产生正毛利与正利润", i)
		}
		profitSum += left.Profit().Float64()
	}
	if streaming.Closed[0].Entry.Index >= streaming.Closed[1].Entry.Index {
		t.Error("已平仓交易应按入场顺序排列")
	}

	expectedFees := 0.0
	for _, fill := range append(append([]ta.Trade{}, entries...), exits...) {
		expectedFees += fill.Cost.Float64()
	}
	if !nearly(streaming.RecordedTotalFees().Float64(), expectedFees) {
		t.Errorf("记录费用 %s 应等于成交费用之和 %g", streaming.RecordedTotalFees(), expectedFees)
	}
	if !sameNumber(streaming.RecordedTotalFees(), grouped.RecordedTotalFees()) {
		t.Error("逐笔与分组记录的总费用应一致")
	}
	if !nearly(backtesting.ClosedNetProfit(streaming).Float64(), profitSum) {
		t.Errorf("已平仓净利润 %s 应等于持仓利润之和 %g", backtesting.ClosedNetProfit(streaming), profitSum)
	}
	if !sameNumber(backtesting.ClosedNetProfit(streaming), backtesting.ClosedNetProfit(grouped)) {
		t.Error("逐笔与分组记录的已平仓净利润应一致")
	}
}

func TestMatchingPolicyRecording(t *testing.T) {
	type expectation struct {
		policy        ta.MatchPolicy
		correlationID string
		entryPrice    float64
		entryAmount   float64
		profit        float64
		openAmount    float64
		openAverage   float64
		openLots      int
	}
	cases := []expectation{
		{ta.FIFO, "lot-a", 100, 1, 20, 2, 103, 2},
		{ta.LIFO, "lot-b", 106, 1, 14, 2, 100, 1},
		{ta.AverageCost, "", 102, 1, 18, 2, 102, 1},
		{ta.SpecificID, "lot-b", 106, 1, 14, 2, 100, 1},
	}
	totalEntryValue := 0.0
	for _, fill := range backtesting.MatchingPolicyEntryFills() {
		totalEntryValue += fill.Value().Float64()
	}
	for _, item := range cases {
		t.Run(strconv.Itoa(int(item.policy)), func(t *testing.T) {
			record, err := backtesting.BuildMatchingPolicyRecord(item.policy)
			if err != nil {
				t.Fatal(err)
			}
			again, err := backtesting.BuildMatchingPolicyRecord(item.policy)
			if err != nil {
				t.Fatal(err)
			}
			if len(record.Closed) != 1 {
				t.Fatalf("已平仓数量为 %d，应为 1", len(record.Closed))
			}
			position := record.Closed[0]
			if position.Entry.CorrelationID != item.correlationID ||
				!nearly(position.Entry.Price.Float64(), item.entryPrice) ||
				!nearly(position.Entry.Amount.Float64(), item.entryAmount) ||
				!nearly(position.Profit().Float64(), item.profit) {
				t.Errorf("平仓批次为 %+v，期望 %+v", position, item)
			}
			if record.Open == nil || !nearly(record.Open.Amount.Float64(), item.openAmount) ||
				!nearly(record.Open.Price.Float64(), item.openAverage) {
				t.Errorf("未平仓敞口为 %+v，期望数量 %g 均价 %g", record.Open, item.openAmount, item.openAverage)
			}
			if len(record.Lots) != item.openLots {
				t.Errorf("未平仓批次数量为 %d，期望 %d", len(record.Lots), item.openLots)
			}
			if len(again.Closed) != 1 || again.Open == nil ||
				again.Closed[0].Entry.CorrelationID != position.Entry.CorrelationID ||
				!sameNumber(again.Closed[0].Profit(), position.Profit()) ||
				!sameNumber(again.Open.Amount, record.Open.Amount) ||
				!sameNumber(again.Open.Price, record.Open.Price) ||
				len(again.Lots) != len(record.Lots) {
				t.Error("批次匹配记录重复构建不一致")
			}
			wantProfit := position.Exit.Value().Float64() - position.Entry.Value().Float64() -
				position.Entry.Cost.Float64() - position.Exit.Cost.Float64() - position.HoldingCost.Float64()
			if !nearly(position.Profit().Float64(), wantProfit) {
				t.Errorf("利润 %s 应等于平仓价值减开仓价值与费用 %g", position.Profit(), wantProfit)
			}
			closedValue := position.Entry.Value().Float64()
			if !nearly(closedValue+record.Open.Value().Float64(), totalEntryValue) {
				t.Errorf("已平仓与未平仓成本基础之和 %g 应保持总入场价值 %g",
					closedValue+record.Open.Value().Float64(), totalEntryValue)
			}
		})
	}
	if _, err := backtesting.BuildMatchingPolicyRecord(ta.MatchPolicy(99)); err == nil {
		t.Error("未知批次匹配策略应返回错误")
	}
}
