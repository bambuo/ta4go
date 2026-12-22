package backtesting_test

import (
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/backtesting"
	"github.com/biuware/ta4go/num"
)

func TestPerpetualFuturesBacktestFundingAndLeverage(t *testing.T) {
	series, err := backtesting.CreateFuturesSeries(100, 104, 98, 110, 107, 115)
	if err != nil {
		t.Fatal(err)
	}
	funded, err := backtesting.RunPerpetualFutures(series, 3, backtesting.PerpetualFundingRate)
	if err != nil {
		t.Fatal(err)
	}
	fundedAgain, err := backtesting.RunPerpetualFutures(series, 3, backtesting.PerpetualFundingRate)
	if err != nil {
		t.Fatal(err)
	}
	unfunded, err := backtesting.RunPerpetualFutures(series, 3, 0)
	if err != nil {
		t.Fatal(err)
	}
	unlevered, err := backtesting.RunPerpetualFutures(series, 1, backtesting.PerpetualFundingRate)
	if err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		name   string
		record ta.Record
	}{
		{"有资金费", funded},
		{"无资金费", unfunded},
		{"无杠杆", unlevered},
	} {
		if len(c.record.Closed) != 1 || c.record.Open != nil {
			t.Fatalf("%s 应产生一笔已平仓交易，实际已平仓 %d 笔", c.name, len(c.record.Closed))
		}
		checkClosedPositions(t, c.name, c.record, series)
	}

	position := funded.Closed[0]
	if position.Entry.Side != ta.Buy || position.Exit.Side != ta.Sell {
		t.Errorf("线性永续做多应由买开卖平组成，实际 %d/%d", position.Entry.Side, position.Exit.Side)
	}
	if position.Entry.Index != 0 || position.Exit.Index != series.Len()-1 {
		t.Errorf("成交索引为 %d/%d，应为 0/%d", position.Entry.Index, position.Exit.Index, series.Len()-1)
	}
	if !nearly(position.Entry.Price.Float64(), series.Bar(0).Close.Float64()) ||
		!nearly(position.Exit.Price.Float64(), series.Bar(series.Len()-1).Close.Float64()) {
		t.Errorf("成交价格 %s/%s 应等于对应 K 线收盘价", position.Entry.Price, position.Exit.Price)
	}

	amount := position.Entry.Amount.Float64()
	if !(amount > 0) {
		t.Fatalf("开仓数量必须为正，实际 %g", amount)
	}
	wantEntryCost := amount * position.Entry.Price.Float64() * backtesting.PerpetualFeeRate
	wantExitCost := amount * position.Exit.Price.Float64() * backtesting.PerpetualFeeRate
	if !nearly(position.Entry.Cost.Float64(), wantEntryCost) || !nearly(position.Exit.Cost.Float64(), wantExitCost) {
		t.Errorf("交易费用 %s/%s 应按费率 %g 计算", position.Entry.Cost, position.Exit.Cost, backtesting.PerpetualFeeRate)
	}
	if !finiteNumber(position.HoldingCost) || !(position.HoldingCost.Float64() > 0) {
		t.Errorf("正资金费率下做多的持仓成本应为正有限值，实际 %s", position.HoldingCost)
	}
	profit := ta.NetProfitLossCriterion()(series, funded)
	if !sameNumber(profit, position.Profit()) {
		t.Errorf("净利润指标 %s 应等于已平仓利润 %s", profit, position.Profit())
	}
	formulaProfit := amount*(position.Exit.Price.Float64()-position.Entry.Price.Float64()) -
		position.Entry.Cost.Float64() - position.Exit.Cost.Float64() - position.HoldingCost.Float64()
	if !nearly(profit.Float64(), formulaProfit) {
		t.Errorf("净利润 %s 与数量、价差、费用、资金费计算值 %g 不一致", profit, formulaProfit)
	}

	unfundedPosition := unfunded.Closed[0]
	if !unfundedPosition.HoldingCost.IsZero() {
		t.Errorf("无资金费运行不应记录持仓成本，实际 %s", unfundedPosition.HoldingCost)
	}
	unfundedProfit := ta.NetProfitLossCriterion()(series, unfunded)
	if !nearly(unfundedProfit.Sub(profit).Float64(), position.HoldingCost.Float64()) {
		t.Errorf("无资金费与有资金费的利润差 %s 应等于持仓成本 %s",
			unfundedProfit.Sub(profit), position.HoldingCost)
	}

	unleveredPosition := unlevered.Closed[0]
	if !(amount > unleveredPosition.Entry.Amount.Float64()) {
		t.Errorf("杠杆数量 %g 应大于无杠杆数量 %s", amount, unleveredPosition.Entry.Amount)
	}
	if !nearly(amount, unleveredPosition.Entry.Amount.Float64()*3) {
		t.Errorf("三倍杠杆数量 %g 应为无杠杆数量 %s 的三倍", amount, unleveredPosition.Entry.Amount)
	}
	if !unleveredPosition.Profit().Less(profit) {
		t.Error("杠杆后的利润应大于无杠杆利润")
	}

	capitalReturn := ta.ReturnOnCapitalCriterionWith(ta.PercentageReturn, num.Double(backtesting.PerpetualCapital))(series, funded)
	wantCapitalReturn := profit.Float64() / backtesting.PerpetualCapital * 100
	if !nearly(capitalReturn.Float64(), wantCapitalReturn) {
		t.Errorf("资本回报率 %s 应为净利润占资本百分比 %g", capitalReturn, wantCapitalReturn)
	}
	drawdown := ta.MaximumAbsoluteDrawdownCriterion()(series, funded)
	if !finiteNumber(drawdown) || drawdown.Float64() < 0 {
		t.Errorf("最大绝对回撤应为非负有限值，实际 %s", drawdown)
	}

	if len(fundedAgain.Closed) != 1 || !sameNumber(fundedAgain.Closed[0].Profit(), position.Profit()) ||
		!sameNumber(fundedAgain.Closed[0].HoldingCost, position.HoldingCost) {
		t.Error("永续合约回测重复运行结果不一致")
	}

	stopSeries, err := backtesting.CreateFuturesSeries(100, 90, 67, 110)
	if err != nil {
		t.Fatal(err)
	}
	stopped, err := backtesting.RunPerpetualFutures(stopSeries, 3, backtesting.PerpetualFundingRate)
	if err != nil {
		t.Fatal(err)
	}
	if len(stopped.Closed) != 1 || stopped.Open != nil {
		t.Fatalf("维持保证金止损应产生一笔已平仓交易，实际 %d 笔", len(stopped.Closed))
	}
	checkClosedPositions(t, "维持保证金止损", stopped, stopSeries)
	stopPosition := stopped.Closed[0]
	if stopPosition.Exit.Index != 2 || stopPosition.Exit.Index >= stopSeries.Len()-1 {
		t.Errorf("止损应在最后一根之前触发，实际离场索引 %d", stopPosition.Exit.Index)
	}
	if !nearly(stopPosition.Exit.Price.Float64(), stopSeries.Bar(2).Close.Float64()) {
		t.Errorf("止损离场价格 %s 应等于触发 K 线收盘价 %s", stopPosition.Exit.Price, stopSeries.Bar(2).Close)
	}
	if !stopPosition.Profit().Less(num.Double(0)) || !ta.NetProfitLossCriterion()(stopSeries, stopped).Less(num.Double(0)) {
		t.Errorf("止损交易应亏损，实际利润 %s", stopPosition.Profit())
	}

	if _, err := backtesting.RunPerpetualFutures(nil, 3, backtesting.PerpetualFundingRate); err == nil {
		t.Error("nil 行情应返回错误")
	}
	empty, err := backtesting.CreateFuturesSeries()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backtesting.RunPerpetualFutures(empty, 3, backtesting.PerpetualFundingRate); err == nil {
		t.Error("空行情应返回错误")
	}
}

func TestInversePerpetualFuturesBacktestProperties(t *testing.T) {
	prices, err := backtesting.CreateFuturesSeries(20000, 25000)
	if err != nil {
		t.Fatal(err)
	}
	reciprocal, err := backtesting.ReciprocalSeries(prices)
	if err != nil {
		t.Fatal(err)
	}
	oneContract, err := backtesting.RunInversePerpetualFutures(reciprocal, ta.FixedSize(num.Double(100)), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(oneContract.Closed) != 1 || oneContract.Open != nil {
		t.Fatalf("反向单合约应产生一笔已平仓交易，实际 %d 笔", len(oneContract.Closed))
	}
	checkClosedPositions(t, "反向单合约", oneContract, reciprocal)
	position := oneContract.Closed[0]
	if position.Entry.Side != ta.Sell || position.Exit.Side != ta.Buy {
		t.Errorf("反向合约做多应由卖开买平组成，实际 %d/%d", position.Entry.Side, position.Exit.Side)
	}
	if position.Entry.Index != 0 || position.Exit.Index != reciprocal.Len()-1 {
		t.Errorf("成交索引为 %d/%d，应为 0/%d", position.Entry.Index, position.Exit.Index, reciprocal.Len()-1)
	}
	if !nearly(position.Entry.Amount.Float64(), 100) {
		t.Errorf("固定合约数量应为 100，实际 %s", position.Entry.Amount)
	}
	entryPrice := reciprocal.Bar(0).Close.Float64()
	exitPrice := reciprocal.Bar(1).Close.Float64()
	if !nearly(position.Entry.Price.Float64(), entryPrice) || !nearly(position.Exit.Price.Float64(), exitPrice) {
		t.Errorf("成交价格 %s/%s 应等于倒数行情收盘价 %g/%g",
			position.Entry.Price, position.Exit.Price, entryPrice, exitPrice)
	}
	gross := 100 * (entryPrice - exitPrice)
	fees := 100 * backtesting.InverseFeeRate * (entryPrice + exitPrice)
	profit := ta.NetProfitLossCriterion()(reciprocal, oneContract)
	if !nearly(profit.Float64(), gross-fees) {
		t.Errorf("反向单合约净利润 %s 应等于毛利减费用 %g", profit, gross-fees)
	}

	fullPrices, err := backtesting.CreateFuturesSeries(20000, 21000, 18000, 22000, 24000, 25000)
	if err != nil {
		t.Fatal(err)
	}
	fullReciprocal, err := backtesting.ReciprocalSeries(fullPrices)
	if err != nil {
		t.Fatal(err)
	}
	sizing := ta.BalanceSize(num.Double(0.5)).Leveraged(num.Double(3)).RoundedDown(num.Double(1))
	funded, err := backtesting.RunInversePerpetualFutures(fullReciprocal, sizing, backtesting.InverseFundingRate)
	if err != nil {
		t.Fatal(err)
	}
	fundedAgain, err := backtesting.RunInversePerpetualFutures(fullReciprocal, sizing, backtesting.InverseFundingRate)
	if err != nil {
		t.Fatal(err)
	}
	unfunded, err := backtesting.RunInversePerpetualFutures(fullReciprocal, sizing, 0)
	if err != nil {
		t.Fatal(err)
	}
	credited, err := backtesting.RunInversePerpetualFutures(fullReciprocal, sizing, -backtesting.InverseFundingRate)
	if err != nil {
		t.Fatal(err)
	}
	unlevered, err := backtesting.RunInversePerpetualFutures(fullReciprocal,
		ta.BalanceSize(num.Double(0.5)).RoundedDown(num.Double(1)), backtesting.InverseFundingRate)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name   string
		record ta.Record
	}{
		{"有资金费", funded},
		{"无资金费", unfunded},
		{"负资金费", credited},
		{"无杠杆", unlevered},
	} {
		if len(c.record.Closed) != 1 || c.record.Open != nil {
			t.Fatalf("%s 应产生一笔已平仓交易，实际 %d 笔", c.name, len(c.record.Closed))
		}
		checkClosedPositions(t, c.name, c.record, fullReciprocal)
	}

	fundedPosition := funded.Closed[0]
	if fundedPosition.Entry.Side != ta.Sell || fundedPosition.Exit.Side != ta.Buy {
		t.Errorf("反向合约应由卖开买平组成，实际 %d/%d", fundedPosition.Entry.Side, fundedPosition.Exit.Side)
	}
	amount := fundedPosition.Entry.Amount.Float64()
	if !(amount > 0) || !(amount > unlevered.Closed[0].Entry.Amount.Float64()) {
		t.Errorf("杠杆后合约数量 %g 应大于无杠杆数量 %s", amount, unlevered.Closed[0].Entry.Amount)
	}
	if len(fundedAgain.Closed) != 1 ||
		!sameNumber(fundedAgain.Closed[0].Profit(), fundedPosition.Profit()) ||
		!sameNumber(fundedAgain.Closed[0].HoldingCost, fundedPosition.HoldingCost) {
		t.Error("反向永续回测重复运行结果不一致")
	}
	funding := fundedPosition.HoldingCost.Float64()
	if !finiteNumber(fundedPosition.HoldingCost) || !(funding > 0) {
		t.Errorf("正资金费率下反向持仓成本应为正有限值，实际 %s", fundedPosition.HoldingCost)
	}
	if !unfunded.Closed[0].HoldingCost.IsZero() {
		t.Errorf("无资金费运行不应记录持仓成本，实际 %s", unfunded.Closed[0].HoldingCost)
	}
	fullEntryPrice := fullReciprocal.Bar(0).Close.Float64()
	fullExitPrice := fullReciprocal.Bar(fullReciprocal.Len() - 1).Close.Float64()
	fees = amount * backtesting.InverseFeeRate * (fullEntryPrice + fullExitPrice)
	fundedProfit := ta.NetProfitLossCriterion()(fullReciprocal, funded)
	expectedProfit := amount*(fullEntryPrice-fullExitPrice) - fees - funding
	if !nearly(fundedProfit.Float64(), expectedProfit) {
		t.Errorf("反向永续净利润 %s 应等于数量乘价差减费用与资金费 %g", fundedProfit, expectedProfit)
	}
	unfundedProfit := ta.NetProfitLossCriterion()(fullReciprocal, unfunded)
	creditedProfit := ta.NetProfitLossCriterion()(fullReciprocal, credited)
	if !nearly(unfundedProfit.Sub(fundedProfit).Float64(), funding) {
		t.Error("无资金费与正资金费的反向利润差应等于资金费")
	}
	if !nearly(creditedProfit.Sub(fundedProfit).Float64(), 2*funding) {
		t.Error("负资金费与正资金费的利润差应为两倍资金费")
	}
	unleveredProfit := ta.NetProfitLossCriterion()(fullReciprocal, unlevered)
	if !unleveredProfit.Less(fundedProfit) {
		t.Error("杠杆后的反向利润应大于无杠杆")
	}
	capitalReturn := ta.ReturnOnCapitalCriterionWith(ta.PercentageReturn, num.Double(0.5))(fullReciprocal, funded)
	if !nearly(capitalReturn.Float64(), fundedProfit.Float64()/0.5*100) {
		t.Errorf("反向资本回报率 %s 应为利润占资本的百分比", capitalReturn)
	}
	drawdown := ta.MaximumAbsoluteDrawdownCriterion()(fullReciprocal, funded)
	if !finiteNumber(drawdown) || !(drawdown.Float64() > 0) {
		t.Errorf("反向价格波动应产生正有限回撤，实际 %s", drawdown)
	}

	oneSeries, err := ta.NewSeries([]ta.Bar{{
		Period: 4 * time.Hour,
		End:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Open:   num.Double(100), High: num.Double(120), Low: num.Double(80),
		Close: num.Double(110), Volume: num.Double(1000),
	}})
	if err != nil {
		t.Fatal(err)
	}
	converted, err := backtesting.ReciprocalSeries(oneSeries)
	if err != nil {
		t.Fatal(err)
	}
	original, transformed := oneSeries.Bar(0), converted.Bar(0)
	if !nearly(transformed.Open.Float64(), 1/original.Open.Float64()) ||
		!nearly(transformed.High.Float64(), 1/original.Low.Float64()) ||
		!nearly(transformed.Low.Float64(), 1/original.High.Float64()) ||
		!nearly(transformed.Close.Float64(), 1/original.Close.Float64()) {
		t.Errorf("倒数行情 OHLC 为 %s/%s/%s/%s", transformed.Open, transformed.High, transformed.Low, transformed.Close)
	}
	if transformed.High.Float64() < transformed.Low.Float64() {
		t.Errorf("倒数变换后最高价 %s 不应低于最低价 %s", transformed.High, transformed.Low)
	}
	if transformed.End != original.End || transformed.Period != original.Period ||
		!nearly(transformed.Volume.Float64(), original.Volume.Float64()) {
		t.Error("倒数变换应保留时间与成交量")
	}
	roundTrip, err := backtesting.ReciprocalSeries(converted)
	if err != nil {
		t.Fatal(err)
	}
	restored := roundTrip.Bar(0)
	if !nearly(restored.Open.Float64(), original.Open.Float64()) ||
		!nearly(restored.High.Float64(), original.High.Float64()) ||
		!nearly(restored.Low.Float64(), original.Low.Float64()) ||
		!nearly(restored.Close.Float64(), original.Close.Float64()) {
		t.Error("倒数变换两次应还原原始价格")
	}

	if _, err := backtesting.ReciprocalSeries(nil); err == nil {
		t.Error("nil 行情倒数变换应返回错误")
	}
	emptySeries, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backtesting.ReciprocalSeries(emptySeries); err == nil {
		t.Error("空行情倒数变换应返回错误")
	}
	if _, err := backtesting.RunInversePerpetualFutures(nil, ta.FixedSize(num.Double(1)), 0); err == nil {
		t.Error("nil 行情反向回测应返回错误")
	}
	if _, err := backtesting.RunInversePerpetualFutures(emptySeries, ta.FixedSize(num.Double(1)), 0); err == nil {
		t.Error("空行情反向回测应返回错误")
	}
}
