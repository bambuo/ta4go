package backtesting_test

import (
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/backtesting"
	"github.com/biuware/ta4go/num"
)

func TestFillRecordingSummaryConservation(t *testing.T) {
	book, err := backtesting.BuildFillRecordingRecord()
	if err != nil {
		t.Fatal(err)
	}
	summary := backtesting.SummarizeFillRecording(book)
	if len(summary.Position) != 3 {
		t.Fatalf("记录式持仓数量应为 3，实际为 %d", len(summary.Position))
	}

	zero := num.Double(0)
	grossSum, costSum, holdingSum, profitSum := zero, zero, zero, zero
	for i, position := range summary.Position {
		if position.Entry.Index < 0 || position.Entry.Index >= position.Exit.Index {
			t.Errorf("第 %d 笔持仓索引无效：%d→%d", i, position.Entry.Index, position.Exit.Index)
		}
		if position.Entry.Side != ta.Buy || position.Exit.Side != ta.Sell {
			t.Errorf("第 %d 笔持仓应为买开卖平，实际 %d/%d", i, position.Entry.Side, position.Exit.Side)
		}
		if !(position.Entry.Amount.Float64() > 0) || !(position.Exit.Amount.Float64() > 0) {
			t.Errorf("第 %d 笔持仓成交数量必须为正：%s/%s", i, position.Entry.Amount, position.Exit.Amount)
		}
		if !finiteNumber(position.Entry.Price) || !finiteNumber(position.Exit.Price) ||
			position.Entry.Price.Float64() <= 0 || position.Exit.Price.Float64() <= 0 {
			t.Errorf("第 %d 笔持仓价格无效：%s/%s", i, position.Entry.Price, position.Exit.Price)
		}
		grossSum = grossSum.Add(position.GrossProfit())
		holdingSum = holdingSum.Add(position.HoldingCost)
		costSum = costSum.Add(position.Entry.Cost).Add(position.Exit.Cost)
		profitSum = profitSum.Add(position.Profit())
		wantProfit := position.GrossProfit().Float64() - position.Entry.Cost.Float64() -
			position.Exit.Cost.Float64() - position.HoldingCost.Float64()
		if !nearly(position.Profit().Float64(), wantProfit) {
			t.Errorf("第 %d 笔利润 %s 与毛利减成本 %g 不一致", i, position.Profit(), wantProfit)
		}
		if !position.Profit().Less(position.GrossProfit()) {
			t.Errorf("第 %d 笔扣除正成本后的利润应小于毛利润", i)
		}
	}

	if !summary.Gross.Equal(grossSum) {
		t.Errorf("汇总毛利 %s 应等于各笔毛利之和 %s", summary.Gross, grossSum)
	}
	if !summary.Fees.Equal(costSum) {
		t.Errorf("汇总费用 %s 应等于各笔交易费用之和 %s", summary.Fees, costSum)
	}
	if !summary.Holding.Equal(holdingSum) {
		t.Errorf("汇总持仓成本 %s 应等于各笔持仓成本之和 %s", summary.Holding, holdingSum)
	}
	if !summary.Net.Equal(profitSum) {
		t.Errorf("汇总净利润 %s 应等于各笔利润之和 %s", summary.Net, profitSum)
	}
	if !summary.Net.Equal(summary.Gross.Sub(summary.Fees).Sub(summary.Holding)) {
		t.Errorf("净利润 %s 应等于毛利减费用与持仓成本", summary.Net)
	}

	secondBook, err := backtesting.BuildFillRecordingRecord()
	if err != nil {
		t.Fatal(err)
	}
	second := backtesting.SummarizeFillRecording(secondBook)
	if len(second.Position) != len(summary.Position) ||
		!sameNumber(second.Gross, summary.Gross) || !sameNumber(second.Fees, summary.Fees) ||
		!sameNumber(second.Holding, summary.Holding) || !sameNumber(second.Net, summary.Net) {
		t.Errorf("记录式汇总重复构建不一致")
	}
	for i := range summary.Position {
		left, right := summary.Position[i], second.Position[i]
		if left.Entry.Index != right.Entry.Index || left.Exit.Index != right.Exit.Index ||
			!sameNumber(left.Entry.Price, right.Entry.Price) || !sameNumber(left.Exit.Price, right.Exit.Price) ||
			!sameNumber(left.HoldingCost, right.HoldingCost) || !sameNumber(left.Profit(), right.Profit()) {
			t.Errorf("第 %d 笔记录式持仓重复构建不一致", i)
		}
	}

	empty := ta.Book{}
	emptySummary := backtesting.SummarizeFillRecording(&empty)
	if len(emptySummary.Position) != 0 || !emptySummary.Gross.IsZero() || !emptySummary.Fees.IsZero() ||
		!emptySummary.Holding.IsZero() || !emptySummary.Net.IsZero() {
		t.Errorf("空成交簿汇总应全为零：%+v", emptySummary)
	}
}

func sameFuturesReport(a, b backtesting.FuturesRecipeReport) bool {
	return a.EntryIndex == b.EntryIndex && a.ExitIndex == b.ExitIndex &&
		sameNumber(a.EntryAmount, b.EntryAmount) && sameNumber(a.Fees, b.Fees) &&
		sameNumber(a.Funding, b.Funding) && sameNumber(a.NetProfit, b.NetProfit) &&
		sameNumber(a.ReturnOnCapital, b.ReturnOnCapital) && sameNumber(a.DrawdownShare, b.DrawdownShare) &&
		sameNumber(a.GrossProfitLoss, b.GrossProfitLoss) &&
		sameNumber(a.EntryPrice, b.EntryPrice) && sameNumber(a.ExitPrice, b.ExitPrice)
}

func TestFuturesRecipesSpotPerpetualProperties(t *testing.T) {
	series, err := backtesting.CreateFuturesSeries(100, 110, 120, 130, 140)
	if err != nil {
		t.Fatal(err)
	}
	spot, perpetual, err := backtesting.RunFuturesRecipes(series)
	if err != nil {
		t.Fatal(err)
	}
	spotAgain, perpetualAgain, err := backtesting.RunFuturesRecipes(series)
	if err != nil {
		t.Fatal(err)
	}
	if !sameFuturesReport(spot, spotAgain) || !sameFuturesReport(perpetual, perpetualAgain) {
		t.Error("永续合约对照重复运行报告不一致")
	}

	lastIndex := series.Len() - 1
	checkReport := func(label string, report backtesting.FuturesRecipeReport) {
		t.Helper()
		if report.EntryIndex != 0 || report.ExitIndex != lastIndex || report.EntryIndex >= report.ExitIndex {
			t.Errorf("%s 成交索引为 %d/%d，应为 0/%d", label, report.EntryIndex, report.ExitIndex, lastIndex)
		}
		if !nearly(report.EntryPrice.Float64(), series.Bar(report.EntryIndex).Close.Float64()) ||
			!nearly(report.ExitPrice.Float64(), series.Bar(report.ExitIndex).Close.Float64()) {
			t.Errorf("%s 成交价格 %s/%s 应等于对应 K 线收盘价", label, report.EntryPrice, report.ExitPrice)
		}
		if !(report.EntryAmount.Float64() > 0) || !(report.Fees.Float64() > 0) {
			t.Errorf("%s 入场数量与费用应为正：%s/%s", label, report.EntryAmount, report.Fees)
		}
		checkMetric(t, label+" NetProfit", report.NetProfit, false)
		checkMetric(t, label+" ReturnOnCapital", report.ReturnOnCapital, false)
		checkMetric(t, label+" DrawdownShare", report.DrawdownShare, false)
		checkMetric(t, label+" GrossProfitLoss", report.GrossProfitLoss, false)
		if report.DrawdownShare.Float64() < 0 {
			t.Errorf("%s 回撤占比不应为负：%s", label, report.DrawdownShare)
		}
		wantNet := report.GrossProfitLoss.Float64() - report.Fees.Float64() - report.Funding.Float64()
		if !nearly(report.NetProfit.Float64(), wantNet) {
			t.Errorf("%s 净利润 %s 应等于毛利润减费用与资金费 %g", label, report.NetProfit, wantNet)
		}
		wantReturn := report.NetProfit.Float64() / backtesting.FuturesRecipeCapital * 100
		if !nearly(report.ReturnOnCapital.Float64(), wantReturn) {
			t.Errorf("%s 资本回报率 %s 应为净利润占资本百分比 %g", label, report.ReturnOnCapital, wantReturn)
		}
		wantGross := report.EntryAmount.Float64() * (report.ExitPrice.Float64() - report.EntryPrice.Float64())
		if !nearly(report.GrossProfitLoss.Float64(), wantGross) {
			t.Errorf("%s 毛利润 %s 应等于数量乘价差 %g", label, report.GrossProfitLoss, wantGross)
		}
	}
	checkReport("现货", spot)
	checkReport("永续", perpetual)

	if !spot.Funding.IsZero() {
		t.Errorf("现货一侧不应产生资金费，实际 %s", spot.Funding)
	}
	if perpetual.Funding.IsZero() {
		t.Error("永续一侧应计入历史资金结算")
	}
	if !nearly(perpetual.EntryAmount.Float64(), spot.EntryAmount.Float64()*3) {
		t.Errorf("永续杠杆应为现货数量的三倍：%s 对 %s", perpetual.EntryAmount, spot.EntryAmount)
	}
	if spot.GrossProfitLoss.Float64() <= 0 || perpetual.GrossProfitLoss.Float64() <= 0 {
		t.Errorf("上涨行情做多应产生正毛利润：%s/%s", spot.GrossProfitLoss, perpetual.GrossProfitLoss)
	}
	if !spot.NetProfit.Less(perpetual.NetProfit) {
		t.Errorf("永续净利 %s 应高于现货净利 %s", perpetual.NetProfit, spot.NetProfit)
	}

	if _, _, err := backtesting.RunFuturesRecipes(nil); err == nil {
		t.Error("nil 行情应返回错误")
	}
	empty, err := backtesting.CreateFuturesSeries()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := backtesting.RunFuturesRecipes(empty); err == nil {
		t.Error("空行情应返回错误")
	}
}

func TestHistoricalSettlementRatesAndFundingAwareEntry(t *testing.T) {
	series, err := backtesting.CreateFuturesSeries(100, 110, 120, 130, 140)
	if err != nil {
		t.Fatal(err)
	}
	rates := backtesting.HistoricalSettlementRates(series)
	signal := backtesting.LatestObservedRates(series, rates)
	if !rates.Value(2).IsNaN() || !rates.Value(4).IsNaN() {
		t.Error("历史结算费率在无结算的 K 线上应为 NaN")
	}
	for i := 0; i < series.Len(); i++ {
		var want num.Num
		found := false
		for j := i; j >= 0; j-- {
			if !rates.Value(j).IsNaN() {
				want, found = rates.Value(j), true
				break
			}
		}
		got := signal.Value(i)
		if found && !sameNumber(got, want) {
			t.Errorf("第 %d 根信号 %s 应前向填充最近观测费率 %s", i, got, want)
		}
		if !found && !got.IsNaN() {
			t.Errorf("第 %d 根在首次观测前信号应为 NaN，实际 %s", i, got)
		}
	}

	sparse, err := backtesting.CreateFuturesSeries(100, 110, 120, 130)
	if err != nil {
		t.Fatal(err)
	}
	custom := sparse.Map(0, func(i int, _ ta.Bar) num.Num {
		switch i {
		case 0:
			return num.NaN()
		case 1:
			return num.Double(0.0004)
		case 2:
			return num.NaN()
		default:
			return num.Double(0.002)
		}
	})
	filled := backtesting.LatestObservedRates(sparse, custom)
	if !filled.Value(0).IsNaN() {
		t.Errorf("首次观测前的信号应保持 NaN，实际 %s", filled.Value(0))
	}
	if !sameNumber(filled.Value(1), num.Double(0.0004)) ||
		!sameNumber(filled.Value(2), num.Double(0.0004)) ||
		!sameNumber(filled.Value(3), num.Double(0.002)) {
		t.Error("信号应前向填充最近一次观测到的有限费率")
	}
	strategy := backtesting.FundingAwareStrategy(sparse, filled, num.Double(0.001))
	wantEntries := []bool{false, true, true, false}
	for i, want := range wantEntries {
		if got := strategy.Entry(i); got != want {
			t.Errorf("第 %d 根入场判断为 %t，期望 %t", i, got, want)
		}
	}

	boundary := sparse.Map(0, func(i int, _ ta.Bar) num.Num {
		switch i {
		case 1:
			return num.Double(0.001)
		case 2:
			return num.Double(0.000999)
		default:
			return num.Double(0.0004)
		}
	})
	boundarySignal := backtesting.LatestObservedRates(sparse, boundary)
	boundaryStrategy := backtesting.FundingAwareStrategy(sparse, boundarySignal, num.Double(0.001))
	if boundaryStrategy.Entry(1) {
		t.Error("费率等于阈值时不应入场")
	}
	if !boundaryStrategy.Entry(2) {
		t.Error("费率低于阈值时应入场")
	}
}

func TestMinimumCommissionProperties(t *testing.T) {
	fee := backtesting.MinimumCommission(num.Double(0.001), num.Double(0.25))
	if got := fee(num.Double(100), num.Double(0)); !got.IsZero() {
		t.Errorf("零数量不应收取最低佣金，实际 %s", got)
	}
	small := fee(num.Double(100), num.Double(1))
	if !nearly(small.Float64(), 0.25) {
		t.Errorf("低于最低佣金的成交应收 0.25，实际 %s", small)
	}
	exact := fee(num.Double(100), num.Double(2.5))
	if !nearly(exact.Float64(), 0.25) {
		t.Errorf("恰好等于最低佣金的成交应收 0.25，实际 %s", exact)
	}
	large := fee(num.Double(100), num.Double(10))
	if !nearly(large.Float64(), 1) {
		t.Errorf("高于最低佣金的成交应触发比例佣金 1，实际 %s", large)
	}
	if !finiteNumber(small) || !finiteNumber(large) {
		t.Error("佣金结果应为有限数值")
	}
	if large.Float64() <= small.Float64() {
		t.Error("佣金应随成交数量单调不减")
	}
}
