package backtesting_test

import (
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/backtesting"
)

func TestOrderBookBacktestProperties(t *testing.T) {
	result, err := backtesting.BuildOrderBookBacktest()
	if err != nil {
		t.Fatal(err)
	}
	again, err := backtesting.BuildOrderBookBacktest()
	if err != nil {
		t.Fatal(err)
	}
	if result.Series == nil || result.Series.Len() != 6 {
		t.Fatal("盘口示例行情长度应为 6")
	}
	if len(result.History) != result.Series.Len() {
		t.Fatalf("盘口快照数量 %d 与行情长度 %d 不一致", len(result.History), result.Series.Len())
	}

	entrySignals := 0
	for index := 0; index < result.Series.Len(); index++ {
		book := result.History[index]
		if book == nil {
			t.Fatalf("第 %d 个盘口快照为空", index)
		}
		metadata := book.Metadata()
		if metadata.Venue == "" || metadata.Instrument == "" || metadata.QuantityUnit == "" {
			t.Errorf("第 %d 个快照缺少市场元数据：%+v", index, metadata)
		}
		if !metadata.EventTime.Before(metadata.AvailableTime) {
			t.Errorf("第 %d 个快照事件时间应早于可用时间", index)
		}
		if metadata.Synchronized && (!metadata.CompleteBids || !metadata.CompleteAsks) {
			t.Errorf("第 %d 个快照已同步但深度不完整", index)
		}

		ready := result.Ready(index)
		spread := result.Spread.Value(index)
		imbalance := result.Imbalance.Value(index)
		entry := result.Entry(index)
		if ready != book.Ready(2) {
			t.Errorf("第 %d 根就绪状态 %t 应与对齐盘口一致", index, ready)
		}
		if ready {
			if !finiteNumber(spread) || spread.Float64() < 0 {
				t.Errorf("第 %d 根就绪时价差应为非负有限值，实际 %s", index, spread)
			}
			if !finiteNumber(imbalance) || imbalance.Float64() < -1 || imbalance.Float64() > 1 {
				t.Errorf("第 %d 根就绪时失衡应在 [-1,1] 内，实际 %s", index, imbalance)
			}
		} else {
			if !spread.IsNaN() || !imbalance.IsNaN() {
				t.Errorf("第 %d 根未就绪时价差与失衡应为 NaN，实际 %s/%s", index, spread, imbalance)
			}
			if entry {
				t.Errorf("第 %d 根未就绪时不应入场", index)
			}
		}
		if entry {
			entrySignals++
			if !ready || spread.Float64() >= 3 || imbalance.Float64() <= 0.25 ||
				result.Series.Bar(index).Close.Float64() <= 101 {
				t.Errorf("第 %d 根入场信号不满足就绪、价差、失衡与价格条件", index)
			}
		}
		if again.Ready(index) != ready || again.Entry(index) != entry ||
			!sameNumber(again.Spread.Value(index), spread) || !sameNumber(again.Imbalance.Value(index), imbalance) {
			t.Errorf("第 %d 根盘口指标重复构建不一致", index)
		}
	}
	if entrySignals == 0 {
		t.Error("盘口策略应至少产生一次入场信号")
	}
	if result.Ready(3) {
		t.Error("未同步快照对应的 K 线不应就绪")
	}

	first := result.History[0]
	bid, okBid := first.Best(ta.Bid)
	ask, okAsk := first.Best(ta.Ask)
	if !okBid || !okAsk || !bid.Price.Less(ask.Price) {
		t.Fatalf("首个快照买卖最优价无效：%+v/%+v", bid, ask)
	}
	mid := first.MidPrice()
	if !finiteNumber(mid) || mid.Float64() <= bid.Price.Float64() || mid.Float64() >= ask.Price.Float64() {
		t.Errorf("首快照中间价 %s 应位于最优买价与卖价之间", mid)
	}
	bidDepth1, bidDepth2 := first.Depth(ta.Bid, 1), first.Depth(ta.Bid, 2)
	askDepth1, askDepth2 := first.Depth(ta.Ask, 1), first.Depth(ta.Ask, 2)
	if !finiteNumber(bidDepth1) || !finiteNumber(bidDepth2) || !finiteNumber(askDepth1) || !finiteNumber(askDepth2) {
		t.Errorf("首快照深度无效：%s/%s/%s/%s", bidDepth1, bidDepth2, askDepth1, askDepth2)
	}
	if !(bidDepth1.Float64() > 0) || !(askDepth1.Float64() > 0) ||
		bidDepth2.Less(bidDepth1) || askDepth2.Less(askDepth1) {
		t.Errorf("首快照深度应随档数单调不减：买 %s/%s，卖 %s/%s", bidDepth1, bidDepth2, askDepth1, askDepth2)
	}

	if !result.Record.IsClosed() || result.Record.Open != nil {
		t.Error("盘口回测结束后不应保留未平仓交易")
	}
	checkClosedPositions(t, "盘口回测", result.Record, result.Series)
	if len(result.Record.Closed) != 1 {
		t.Fatalf("盘口回测应产生一笔完整往返，实际已平仓 %d 笔", len(result.Record.Closed))
	}
	position := result.Record.Closed[0]
	if position.Entry.Side != ta.Buy || position.Exit.Side != ta.Sell {
		t.Errorf("盘口回测应由买开卖平组成，实际 %d/%d", position.Entry.Side, position.Exit.Side)
	}
	if !position.Entry.Price.Equal(result.Series.Bar(position.Entry.Index).Open) ||
		!position.Exit.Price.Equal(result.Series.Bar(position.Exit.Index).Open) {
		t.Error("盘口回测成交价格应取自对应 K 线开盘价")
	}
	if !result.Record.RecordedTotalFees().IsZero() {
		t.Errorf("零成本盘口回测不应记录费用，实际 %s", result.Record.RecordedTotalFees())
	}
	wantGross := position.Exit.Price.Float64()*position.Exit.Amount.Float64() -
		position.Entry.Price.Float64()*position.Entry.Amount.Float64()
	if !nearly(position.GrossProfit().Float64(), wantGross) {
		t.Errorf("盘口回测毛利润 %s 应等于平仓价值减开仓价值 %g", position.GrossProfit(), wantGross)
	}
	if !position.Profit().Equal(position.GrossProfit()) {
		t.Errorf("零成本回测利润 %s 应等于毛利润 %s", position.Profit(), position.GrossProfit())
	}
	if !nearly(result.Record.GrossReturn().Float64(), position.Exit.Price.Float64()/position.Entry.Price.Float64()) {
		t.Errorf("单笔盘口回测毛收益 %s 应等于价格比", result.Record.GrossReturn())
	}
	if !sameNumber(result.Record.GrossReturn(), result.Record.NetReturn()) {
		t.Error("零成本盘口回测的毛收益应等于净收益")
	}
	if len(again.Record.Closed) != len(result.Record.Closed) ||
		!sameNumber(again.Record.GrossReturn(), result.Record.GrossReturn()) {
		t.Error("盘口回测记录重复构建不一致")
	}

	record, err := backtesting.RunOrderBookBacktest()
	if err != nil {
		t.Fatal(err)
	}
	if len(record.Closed) != len(result.Record.Closed) ||
		!sameNumber(record.GrossReturn(), result.Record.GrossReturn()) {
		t.Error("RunOrderBookBacktest 应与构建结果一致")
	}
}
