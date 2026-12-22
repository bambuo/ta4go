package analysis_test

import (
	"fmt"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/analysis"
	"github.com/biuware/ta4go/examples/datasources"
)

func loadBitstampSeries(t *testing.T) *ta.Series {
	t.Helper()
	series, err := datasources.LoadBitstampSeries(resource("Bitstamp-BTC-USD-PT5M-20131125_20131201.csv"))
	if err != nil || series == nil || series.Len() == 0 {
		t.Fatalf("加载 Bitstamp 行情失败：%v", err)
	}
	return series
}

func strategySignature(result analysis.StrategyAnalysisResult) string {
	closed := make([]string, len(result.Record.Closed))
	for i, position := range result.Record.Closed {
		closed[i] = fmt.Sprintf("%d:%s->%d:%s=%s",
			position.Entry.Index, position.Entry.Price.String(),
			position.Exit.Index, position.Exit.Price.String(), position.Profit().String())
	}
	return fmt.Sprintf("%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%v",
		result.GrossReturn.String(), result.NetReturn.String(), result.NumberOfBars.String(),
		result.AverageReturnPerBar.String(), result.NumberOfPositions.String(),
		result.WinningPositionsRatio.String(), result.MaximumDrawdown.String(),
		result.ReturnOverMaxDrawdown.String(), result.LinearTransactionCost.String(),
		result.BuyAndHoldReturn.String(), result.VersusEnterAndHold.String(),
		result.Strategy.Name, closed)
}

func TestStrategyAnalysisProperties(t *testing.T) {
	series := loadBitstampSeries(t)
	result, err := analysis.RunStrategyAnalysis(series)
	if err != nil {
		t.Fatal(err)
	}
	if result.Series != series {
		t.Error("分析结果应保留输入行情")
	}
	if result.Strategy.Name == "" || result.Strategy.Entry == nil || result.Strategy.Exit == nil {
		t.Error("策略应包含名称及进出场规则")
	}
	record := result.Record
	performance := record.Performance()
	if len(record.Closed) == 0 {
		t.Fatal("真实行情上应产生已平仓交易")
	}
	if perfPositions := performance.Positions; perfPositions != len(record.Closed) {
		t.Errorf("绩效持仓数 %d 与已平仓记录 %d 不一致", perfPositions, len(record.Closed))
	}
	if got := result.NumberOfBars.Float64(); !finite(got) || got != float64(performance.Bars) || got <= 0 {
		t.Errorf("K 线数指标 %g 与绩效统计 %d 不一致", got, performance.Bars)
	}
	if got := result.NumberOfPositions.Float64(); got != float64(len(record.Closed)) {
		t.Errorf("持仓数指标 %g，期望 %d", got, len(record.Closed))
	}
	if got := result.WinningPositionsRatio.Float64(); !finite(got) || got != float64(performance.Wins)/float64(performance.Positions) {
		t.Errorf("盈利持仓比例 %g，按绩效应为 %d/%d", got, performance.Wins, performance.Positions)
	}
	if result.WinningPositionsRatio.Float64() < 0 || result.WinningPositionsRatio.Float64() > 1 {
		t.Errorf("盈利持仓比例 %s 超出 [0,1]", result.WinningPositionsRatio)
	}
	gross, net := result.GrossReturn.Float64(), result.NetReturn.Float64()
	if !finite(gross) || !finite(net) || gross <= 0 || net <= 0 {
		t.Errorf("毛收益 %g 或净收益 %g 无效", gross, net)
	}
	if gross != net {
		t.Errorf("无交易成本的记录毛收益 %g 与净收益 %g 应一致", gross, net)
	}
	if performance.Gross.Total.String() != performance.Net.Total.String() {
		t.Errorf("无成本绩效毛总额 %s 与净总额 %s 应一致", performance.Gross.Total, performance.Net.Total)
	}
	drawdown := result.MaximumDrawdown.Float64()
	if !finite(drawdown) || drawdown < 0 || drawdown > 1+1e-12 {
		t.Errorf("最大回撤 %g 超出 [0,1]", drawdown)
	}
	if drawdown > 0 && net != 1 {
		checkFloat(t, "收益回撤比", result.ReturnOverMaxDrawdown.Float64(), (net-1)/drawdown, 1e-9)
	}
	if cost := result.LinearTransactionCost.Float64(); !finite(cost) || cost <= 0 {
		t.Errorf("线性交易成本 %g 应为正数", cost)
	}
	if avg := result.AverageReturnPerBar.Float64(); !finite(avg) || avg <= 0 {
		t.Errorf("每根 K 线平均收益 %g 应为正数", avg)
	}
	for label, value := range map[string]float64{
		"买入持有收益": result.BuyAndHoldReturn.Float64(),
		"跑赢买入持有": result.VersusEnterAndHold.Float64(),
	} {
		if !finite(value) || value <= 0 {
			t.Errorf("%s %g 应为有限正数", label, value)
		}
	}
	previousExit := -1
	for i, position := range record.Closed {
		if position.Entry.Index < 0 || position.Exit.Index >= series.Len() {
			t.Errorf("第 %d 笔交易索引越界：%d..%d", i, position.Entry.Index, position.Exit.Index)
		}
		if position.Exit.Index <= position.Entry.Index {
			t.Errorf("第 %d 笔交易出场索引 %d 不晚于入场 %d", i, position.Exit.Index, position.Entry.Index)
		}
		if position.Entry.Index <= previousExit {
			t.Errorf("第 %d 笔交易入场 %d 与上一笔出场 %d 重叠或乱序", i, position.Entry.Index, previousExit)
		}
		previousExit = position.Exit.Index
		expectedProfit := position.Exit.Price.Float64() - position.Entry.Price.Float64()
		if !almostEqual(position.Profit().Float64(), expectedProfit, 1e-9) {
			t.Errorf("第 %d 笔交易无成本利润 %g，价格差为 %g", i, position.Profit().Float64(), expectedProfit)
		}
	}

	repeat, err := analysis.RunStrategyAnalysis(series)
	if err != nil {
		t.Fatal(err)
	}
	if got, baseline := strategySignature(repeat), strategySignature(result); got != baseline {
		t.Errorf("重复运行策略分析结果不一致：\n首次=%s\n再次=%s", baseline, got)
	}
	for label, bad := range map[string]*ta.Series{"nil": nil, "空行情": emptySeries(t)} {
		if _, err := analysis.RunStrategyAnalysis(bad); err == nil {
			t.Errorf("%s 行情应被策略分析拒绝", label)
		}
	}
}

func tradeCostSignature(result analysis.TradeCostResult) string {
	tokens := make([]string, len(result.Positions))
	for i, position := range result.Positions {
		tokens[i] = fmt.Sprintf("%d-%d:%d:%s:%s:%s:%s",
			position.EntryIndex, position.ExitIndex, position.Periods,
			position.HoldingCost.String(), position.EntryCost.String(),
			position.ExitCost.String(), position.Profit.String())
	}
	return fmt.Sprintf("%s|%v", result.Strategy.Name, tokens)
}

func TestTradeCostProperties(t *testing.T) {
	series := loadBitstampSeries(t)
	result, err := analysis.RunTradeCost(series)
	if err != nil {
		t.Fatal(err)
	}
	if result.Series != series {
		t.Error("交易成本结果应保留输入行情")
	}
	if result.Strategy.Name == "" || result.Strategy.Entry == nil || result.Strategy.Exit == nil {
		t.Error("交易成本策略应包含名称及进出场规则")
	}
	if len(result.Positions) == 0 {
		t.Fatal("真实行情上应产生交易成本持仓")
	}
	if len(result.Positions) != len(result.Record.Closed) {
		t.Fatalf("逐仓成本 %d 笔与平仓记录 %d 笔不一致", len(result.Positions), len(result.Record.Closed))
	}
	const (
		feeRate       = 0.0005
		borrowingRate = 0.00001
	)
	previousExit := -1
	for i, position := range result.Positions {
		closed := result.Record.Closed[i]
		if position.EntryIndex != closed.Entry.Index || position.ExitIndex != closed.Exit.Index {
			t.Errorf("第 %d 笔持仓索引 %d..%d 与平仓记录 %d..%d 不一致", i,
				position.EntryIndex, position.ExitIndex, closed.Entry.Index, closed.Exit.Index)
		}
		if position.EntryIndex < 0 || position.ExitIndex >= series.Len() {
			t.Errorf("第 %d 笔持仓索引越界：%d..%d", i, position.EntryIndex, position.ExitIndex)
		}
		if position.ExitIndex <= position.EntryIndex {
			t.Errorf("第 %d 笔持仓出场 %d 不晚于入场 %d", i, position.ExitIndex, position.EntryIndex)
		}
		if position.EntryIndex <= previousExit {
			t.Errorf("第 %d 笔持仓入场 %d 与上一笔出场 %d 重叠或乱序", i, position.EntryIndex, previousExit)
		}
		previousExit = position.ExitIndex
		if position.Periods != position.ExitIndex-position.EntryIndex || position.Periods <= 0 {
			t.Errorf("第 %d 笔持仓期数 %d，索引差为 %d", i, position.Periods, position.ExitIndex-position.EntryIndex)
		}
		holding, entryCost, exitCost, profit := position.HoldingCost.Float64(), position.EntryCost.Float64(), position.ExitCost.Float64(), position.Profit.Float64()
		for field, value := range map[string]float64{"借贷成本": holding, "入场费用": entryCost, "出场费用": exitCost} {
			if !finite(value) || value <= 0 {
				t.Errorf("第 %d 笔持仓%s %g 应为有限正数", i, field, value)
			}
		}
		if !finite(profit) {
			t.Errorf("第 %d 笔持仓利润 %g 无效", i, profit)
		}
		if position.Profit.String() != closed.Profit().String() {
			t.Errorf("第 %d 笔持仓利润 %s 与平仓记录 %s 不一致", i, position.Profit, closed.Profit())
		}
		entryPrice, exitPrice := closed.Entry.Price.Float64(), closed.Exit.Price.Float64()
		checkFloat(t, fmt.Sprintf("第 %d 笔入场费用", i), entryCost, entryPrice*feeRate, 1e-9)
		checkFloat(t, fmt.Sprintf("第 %d 笔出场费用", i), exitCost, exitPrice*feeRate, 1e-9)
		checkFloat(t, fmt.Sprintf("第 %d 笔借贷成本", i), holding, entryPrice*borrowingRate*float64(position.Periods), 1e-9)
		// 做空一单位：利润等于价差扣除三项成本。
		expectedProfit := entryPrice - exitPrice - entryCost - exitCost - holding
		checkFloat(t, fmt.Sprintf("第 %d 笔做空净利润", i), profit, expectedProfit, 1e-9)
	}

	repeat, err := analysis.RunTradeCost(series)
	if err != nil {
		t.Fatal(err)
	}
	if got, baseline := tradeCostSignature(repeat), tradeCostSignature(result); got != baseline {
		t.Errorf("重复运行交易成本结果不一致：\n首次=%s\n再次=%s", baseline, got)
	}
	for label, bad := range map[string]*ta.Series{"nil": nil, "空行情": emptySeries(t)} {
		if _, err := analysis.RunTradeCost(bad); err == nil {
			t.Errorf("%s 行情应被交易成本示例拒绝", label)
		}
	}
}
