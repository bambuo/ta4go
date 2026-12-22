package backtesting_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/backtesting"
	"github.com/biuware/ta4go/num"
)

func nearly(got float64, want float64) bool {
	return got == want || math.Abs(got-want) <= 1e-12*max(1, math.Abs(want))
}

func sameNumber(a, b num.Num) bool {
	if a.IsNaN() || b.IsNaN() {
		return a.IsNaN() && b.IsNaN()
	}
	return a.Equal(b)
}

func finiteNumber(v num.Num) bool {
	return !v.IsNaN() && !math.IsInf(v.Float64(), 0)
}

func checkMetric(t *testing.T, label string, value num.Num, allowNaN bool) {
	t.Helper()
	if value.IsNaN() {
		if !allowNaN {
			t.Errorf("%s 不应为 NaN", label)
		}
		return
	}
	if math.IsInf(value.Float64(), 0) {
		t.Errorf("%s 不应为无穷：%s", label, value)
	}
}

// checkClosedPositions 校验一组已平仓交易的结构一致性。
func checkClosedPositions(t *testing.T, label string, record ta.Record, series *ta.Series) {
	t.Helper()
	if len(record.Closed) != record.PositionCount() {
		t.Errorf("%s 已平仓数量 %d 与 PositionCount %d 不一致", label, len(record.Closed), record.PositionCount())
	}
	for i, position := range record.Closed {
		if position.Entry.Index < 0 || position.Entry.Index >= series.Len() ||
			position.Exit.Index < 0 || position.Exit.Index >= series.Len() {
			t.Errorf("%s 第 %d 笔成交索引越界：%d/%d，行情长度 %d",
				label, i, position.Entry.Index, position.Exit.Index, series.Len())
		} else if position.Entry.Index >= position.Exit.Index {
			t.Errorf("%s 第 %d 笔开仓索引 %d 应早于平仓索引 %d",
				label, i, position.Entry.Index, position.Exit.Index)
		}
		if !finiteNumber(position.Entry.Price) || !finiteNumber(position.Exit.Price) ||
			position.Entry.Price.Float64() <= 0 || position.Exit.Price.Float64() <= 0 {
			t.Errorf("%s 第 %d 笔成交价格无效：%s/%s", label, i, position.Entry.Price, position.Exit.Price)
		}
		if !(position.Entry.Amount.Float64() > 0) || !(position.Exit.Amount.Float64() > 0) {
			t.Errorf("%s 第 %d 笔成交数量必须为正：%s/%s", label, i, position.Entry.Amount, position.Exit.Amount)
		}
		if !finiteNumber(position.GrossProfit()) || !finiteNumber(position.Profit()) {
			t.Errorf("%s 第 %d 笔盈亏无效：毛利润 %s，利润 %s", label, i, position.GrossProfit(), position.Profit())
		}
		expectedProfit := position.GrossProfit().Float64() - position.Entry.Cost.Float64() -
			position.Exit.Cost.Float64() - position.HoldingCost.Float64()
		if !nearly(position.Profit().Float64(), expectedProfit) {
			t.Errorf("%s 第 %d 笔利润 %s 与毛利减成本 %g 不一致", label, i, position.Profit(), expectedProfit)
		}
	}
}

func TestSimpleMovingAverageBacktestBehavior(t *testing.T) {
	series := backtesting.BuildSimpleMovingAverageSeries()
	if series.Len() != 8 {
		t.Fatalf("示例行情长度应为 8，实际为 %d", series.Len())
	}
	first3, first2, err := backtesting.RunSimpleMovingAverageBacktest()
	if err != nil {
		t.Fatal(err)
	}
	second3, second2, err := backtesting.RunSimpleMovingAverageBacktest()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name          string
		first, second ta.Record
	}{
		{"3日", first3, second3},
		{"2日", first2, second2},
	}
	for _, c := range cases {
		if len(c.first.Closed) != 1 {
			t.Fatalf("%s策略应产生一笔已平仓交易，实际 %d 笔", c.name, len(c.first.Closed))
		}
		checkClosedPositions(t, c.name+"策略", c.first, series)
		position := c.first.Closed[0]
		if position.Entry.Side != ta.Buy || position.Exit.Side != ta.Sell {
			t.Errorf("%s策略应由买开卖平组成，实际 %d/%d", c.name, position.Entry.Side, position.Exit.Side)
		}
		entryPrice := series.Bar(position.Entry.Index).Open.Float64()
		exitPrice := series.Bar(position.Exit.Index).Open.Float64()
		if !nearly(position.Entry.Price.Float64(), entryPrice) || !nearly(position.Exit.Price.Float64(), exitPrice) {
			t.Errorf("%s策略成交价格 %s/%s 应等于对应 K 线开盘价 %g/%g",
				c.name, position.Entry.Price, position.Exit.Price, entryPrice, exitPrice)
		}
		wantProfit := (exitPrice - entryPrice) * position.Entry.Amount.Float64()
		if !nearly(position.Profit().Float64(), wantProfit) {
			t.Errorf("%s策略利润 %s 应等于价差乘数量 %g", c.name, position.Profit(), wantProfit)
		}
		if !nearly(c.first.GrossReturn().Float64(), exitPrice/entryPrice) {
			t.Errorf("%s策略毛收益 %s 应等于平仓价与开仓价之比 %g", c.name, c.first.GrossReturn(), exitPrice/entryPrice)
		}
		if c.first.PositionCount() != 1 {
			t.Errorf("%s策略记录应记录一笔持仓", c.name)
		}
		if len(c.second.Closed) != 1 {
			t.Fatalf("%s策略重复运行已平仓数量不同：%d", c.name, len(c.second.Closed))
		}
		again := c.second.Closed[0]
		if position.Entry.Index != again.Entry.Index || position.Exit.Index != again.Exit.Index ||
			!sameNumber(position.Entry.Price, again.Entry.Price) || !sameNumber(position.Exit.Price, again.Exit.Price) ||
			!sameNumber(position.Profit(), again.Profit()) || !sameNumber(c.first.GrossReturn(), c.second.GrossReturn()) {
			t.Errorf("%s策略重复运行结果不一致", c.name)
		}
	}
}

func TestTradingRecordParityExecutionModels(t *testing.T) {
	series := backtesting.BuildParitySeries()
	strategy := backtesting.BuildParityStrategy()
	run := func(execution ta.Execution) ta.Record {
		t.Helper()
		first, err := backtesting.RunParityExecution(series, strategy, execution)
		if err != nil {
			t.Fatal(err)
		}
		second, err := backtesting.RunParityExecution(series, strategy, execution)
		if err != nil {
			t.Fatal(err)
		}
		if len(first.Closed) != 1 || first.Open != nil {
			t.Fatalf("执行配置 %+v 应产生一笔已平仓交易", execution)
		}
		checkClosedPositions(t, "执行模型", first, series)
		if len(second.Closed) != 1 || second.Open != nil {
			t.Fatalf("执行配置 %+v 重复运行成交数量不一致", execution)
		}
		firstPosition, secondPosition := first.Closed[0], second.Closed[0]
		if firstPosition.Entry.Index != secondPosition.Entry.Index || firstPosition.Exit.Index != secondPosition.Exit.Index ||
			!sameNumber(firstPosition.Entry.Price, secondPosition.Entry.Price) ||
			!sameNumber(firstPosition.Exit.Price, secondPosition.Exit.Price) ||
			!sameNumber(first.GrossReturn(), second.GrossReturn()) {
			t.Errorf("执行配置 %+v 重复运行结果不一致", execution)
		}
		return first
	}

	nextOpen := run(ta.Execution{Side: ta.Buy, Source: ta.NextOpen})
	currentClose := run(ta.Execution{Side: ta.Buy, Source: ta.CurrentClose})
	slippage := run(ta.Execution{Side: ta.Buy, Source: ta.CurrentClose, Slippage: num.Double(0.01)})

	entrySignal, exitSignal := -1, -1
	for i := 0; i < series.Len(); i++ {
		if entrySignal < 0 && strategy.Entry(i) {
			entrySignal = i
		}
		if exitSignal < 0 && strategy.Exit(i) {
			exitSignal = i
		}
	}
	if entrySignal < 0 || exitSignal <= entrySignal {
		t.Fatalf("策略信号异常：入场 %d 离场 %d", entrySignal, exitSignal)
	}
	nextPosition, closePosition := nextOpen.Closed[0], currentClose.Closed[0]
	slipPosition := slippage.Closed[0]

	if closePosition.Entry.Index != entrySignal || closePosition.Exit.Index != exitSignal {
		t.Errorf("当前收盘模型成交索引 %d/%d 应等于信号索引 %d/%d",
			closePosition.Entry.Index, closePosition.Exit.Index, entrySignal, exitSignal)
	}
	if !nearly(closePosition.Entry.Price.Float64(), series.Bar(entrySignal).Close.Float64()) ||
		!nearly(closePosition.Exit.Price.Float64(), series.Bar(exitSignal).Close.Float64()) {
		t.Errorf("当前收盘模型成交价格应等于信号 K 线收盘价")
	}

	if nextPosition.Entry.Index != entrySignal+1 || nextPosition.Exit.Index != exitSignal+1 {
		t.Errorf("次日开盘模型成交索引 %d/%d 应比信号滞后一根", nextPosition.Entry.Index, nextPosition.Exit.Index)
	}
	if !nearly(nextPosition.Entry.Price.Float64(), series.Bar(nextPosition.Entry.Index).Open.Float64()) ||
		!nearly(nextPosition.Exit.Price.Float64(), series.Bar(nextPosition.Exit.Index).Open.Float64()) {
		t.Errorf("次日开盘模型成交价格应等于成交 K 线开盘价")
	}

	if slipPosition.Entry.Index != closePosition.Entry.Index || slipPosition.Exit.Index != closePosition.Exit.Index {
		t.Errorf("滑点模型成交索引 %d/%d 应与当前收盘模型 %d/%d 一致",
			slipPosition.Entry.Index, slipPosition.Exit.Index, closePosition.Entry.Index, closePosition.Exit.Index)
	}
	if !nearly(slipPosition.Entry.Price.Float64(), closePosition.Entry.Price.Float64()*1.01) ||
		!nearly(slipPosition.Exit.Price.Float64(), closePosition.Exit.Price.Float64()*0.99) {
		t.Errorf("滑点模型价格 %s/%s 应按 1.01 与 0.99 调整", slipPosition.Entry.Price, slipPosition.Exit.Price)
	}
	if !nextPosition.GrossProfit().Less(closePosition.GrossProfit()) {
		t.Error("收盘成交的毛利润应高于次日开盘成交")
	}
	if !slipPosition.GrossProfit().Less(closePosition.GrossProfit()) {
		t.Error("滑点后的毛利润应低于无滑点的收盘成交")
	}
}
