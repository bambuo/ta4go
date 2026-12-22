package portfolio_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/portfolio"
	"github.com/biuware/ta4go/num"
)

func near(got, want float64) bool {
	return got == want || math.Abs(got-want) <= 1e-10*max(1, math.Abs(want))
}

func closeEnough(got, want, tolerance float64) bool {
	return math.Abs(got-want) <= tolerance*max(1, math.Abs(want), math.Abs(got))
}

func TestStaticPortfolioSeriesProperties(t *testing.T) {
	series, err := portfolio.BuildStaticPortfolioSeries()
	if err != nil {
		t.Fatal(err)
	}
	assets := series.Assets()
	if len(assets) != 2 || assets[0] != "EQUITY" || assets[1] != "BONDS" {
		t.Fatalf("资产顺序为 %v，期望 [EQUITY BONDS]", assets)
	}
	barCount := series.BarCount()
	if barCount != 90 {
		t.Fatalf("对齐 K 线数量为 %d，期望 90", barCount)
	}
	endTimes := series.EndTimes()
	for i := 1; i < barCount; i++ {
		if !endTimes[i].After(endTimes[i-1]) {
			t.Fatalf("结束时间未严格递增：%s 后为 %s", endTimes[i-1], endTimes[i])
		}
		if endTimes[i].Sub(endTimes[i-1]) != 24*time.Hour {
			t.Errorf("相邻 K 线间隔为 %s，期望 24h", endTimes[i].Sub(endTimes[i-1]))
		}
	}
	for _, asset := range assets {
		for index := range barCount {
			price, err := series.ClosePrice(asset, index)
			if err != nil {
				t.Fatal(err)
			}
			value := price.Float64()
			if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
				t.Fatalf("%s 在索引 %d 的价格无效：%s", asset, index, price)
			}
		}
	}
	// Assets 与 EndTimes 返回副本，修改它们不应影响序列本身。
	assets[0] = "MUTATED"
	endTimes[0] = time.Time{}
	if series.Assets()[0] != "EQUITY" || !series.EndTimes()[0].Equal(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)) {
		t.Fatal("修改返回副本影响了投资组合序列")
	}
}

func TestStaticPortfolioAllocationProperties(t *testing.T) {
	allocation, err := portfolio.BuildStaticPortfolioAllocation()
	if err != nil {
		t.Fatal(err)
	}
	if !near(allocation.TotalWeight().Float64(), 0.9) {
		t.Errorf("目标权重总和为 %s，期望 0.9", allocation.TotalWeight())
	}
	if !near(allocation.CashWeight().Float64(), 0.1) {
		t.Errorf("现金权重为 %s，期望 0.1", allocation.CashWeight())
	}
	if !near(allocation.GetTargetWeight("EQUITY").Float64(), 0.6) {
		t.Errorf("EQUITY 权重为 %s，期望 0.6", allocation.GetTargetWeight("EQUITY"))
	}
	if !near(allocation.GetTargetWeight("BONDS").Float64(), 0.3) {
		t.Errorf("BONDS 权重为 %s，期望 0.3", allocation.GetTargetWeight("BONDS"))
	}
	if weight := allocation.GetTargetWeight("MISSING").Float64(); weight != 0 {
		t.Errorf("未配置资产权重为 %g，期望 0", weight)
	}
	weights := allocation.TargetWeights()
	if len(weights) != 2 {
		t.Fatalf("目标权重条目数为 %d，期望 2", len(weights))
	}
	weights[0].Value = num.Double(99)
	if !near(allocation.GetTargetWeight("EQUITY").Float64(), 0.6) {
		t.Fatal("修改 TargetWeights 副本影响了配置")
	}
}

func monthFirstIndexes(endTimes []time.Time) []int {
	result := make([]int, 0)
	previousKey := ""
	for index, end := range endTimes {
		// 与 RebalanceFirstBarOf 相同：以 K 线结束前一刻的日历月判断周期切换。
		key := end.Add(-time.Nanosecond).UTC().Format("2006-01")
		if index == 0 || key != previousKey {
			result = append(result, index)
			previousKey = key
		}
	}
	return result
}

func assertPortfolioResultInvariants(t *testing.T, name string, result *ta.PortfolioExecutionResult, feeRate float64) {
	t.Helper()
	if result == nil || result.Series == nil {
		t.Fatalf("%s 结果为空", name)
	}
	series := result.Series
	endTimes := series.EndTimes()
	if len(result.Snapshots) != series.BarCount() {
		t.Fatalf("%s 快照数为 %d，期望 %d", name, len(result.Snapshots), series.BarCount())
	}
	initial := result.InitialCash.Float64()
	if initial <= 0 {
		t.Fatalf("%s 初始资金无效：%g", name, initial)
	}
	previous := initial
	var totalCost, totalTraded, totalTurnover float64
	for i, snapshot := range result.Snapshots {
		if snapshot.Index != i {
			t.Errorf("%s 第 %d 个快照索引为 %d", name, i, snapshot.Index)
		}
		if !snapshot.EndTime.Equal(endTimes[i]) {
			t.Errorf("%s 第 %d 个快照结束时间为 %s，期望 %s", name, i, snapshot.EndTime, endTimes[i])
		}
		if snapshot.RebalanceStatus > ta.PortfolioRebalanceSkipped {
			t.Errorf("%s 第 %d 个快照再平衡状态无效：%d", name, i, snapshot.RebalanceStatus)
		}
		value := snapshot.PortfolioValue.Float64()
		if value <= 0 {
			t.Errorf("%s 第 %d 个快照组合价值无效：%g", name, i, value)
		}
		balance := snapshot.Cash.Float64()
		if balance < -1e-9 {
			t.Errorf("%s 第 %d 个快照现金为负：%g", name, i, balance)
		}
		for _, holding := range snapshot.Holdings {
			if holding.Value.Float64() < 0 {
				t.Errorf("%s 第 %d 个快照 %s 持仓为负：%s", name, i, holding.Asset, holding.Value)
			}
			price, err := snapshot.Price(holding.Asset)
			if err != nil {
				t.Fatal(err)
			}
			balance += price.Float64() * holding.Value.Float64()
		}
		if !closeEnough(balance, value, 1e-8) {
			t.Errorf("%s 第 %d 个快照资产市值加现金为 %g，组合价值为 %g", name, i, balance, value)
		}
		weightsSum := snapshot.CashWeight().Float64()
		for _, entry := range snapshot.AssetWeights() {
			if entry.Value.Float64() < -1e-9 {
				t.Errorf("%s 第 %d 个快照 %s 权重为负：%s", name, i, entry.Asset, entry.Value)
			}
			weightsSum += entry.Value.Float64()
		}
		if !closeEnough(weightsSum, 1, 1e-8) {
			t.Errorf("%s 第 %d 个快照权重总和为 %g", name, i, weightsSum)
		}
		expectedReturn := (value - previous) / previous
		if !closeEnough(snapshot.PeriodReturn.Float64(), expectedReturn, 1e-8) {
			t.Errorf("%s 第 %d 个快照期间收益为 %s，按价值计算为 %g", name, i, snapshot.PeriodReturn, expectedReturn)
		}
		cost := snapshot.TransactionCost.Float64()
		traded := snapshot.TradedNotional.Float64()
		turnover := snapshot.Turnover.Float64()
		if cost < 0 || traded < 0 || turnover < 0 {
			t.Errorf("%s 第 %d 个快照出现负成本/成交额/换手：%g/%g/%g", name, i, cost, traded, turnover)
		}
		if feeRate > 0 && !closeEnough(cost, feeRate*traded, 1e-7) {
			t.Errorf("%s 第 %d 个快照手续费 %g 与成交额 %g 的线性费率关系不符", name, i, cost, traded)
		}
		totalCost += cost
		totalTraded += traded
		totalTurnover += turnover
		previous = value
	}
	if !closeEnough(result.TotalTransactionCost.Float64(), totalCost, 1e-8) {
		t.Errorf("%s 总手续费 %s 与快照之和 %g 不一致", name, result.TotalTransactionCost, totalCost)
	}
	if !closeEnough(result.TotalTradedNotional.Float64(), totalTraded, 1e-8) {
		t.Errorf("%s 总成交额 %s 与快照之和 %g 不一致", name, result.TotalTradedNotional, totalTraded)
	}
	if !closeEnough(result.TotalTurnover.Float64(), totalTurnover, 1e-8) {
		t.Errorf("%s 总换手 %s 与快照之和 %g 不一致", name, result.TotalTurnover, totalTurnover)
	}
	if feeRate > 0 && !closeEnough(result.TotalTransactionCost.Float64(), feeRate*result.TotalTradedNotional.Float64(), 1e-7) {
		t.Errorf("%s 总手续费 %s 与总成交额 %s 的线性费率关系不符", name, result.TotalTransactionCost, result.TotalTradedNotional)
	}
	finalValue := result.FinalValue().Float64()
	if !near(finalValue, result.FinalSnapshot().PortfolioValue.Float64()) {
		t.Errorf("%s 期末价值 %g 与最后快照价值 %g 不一致", name, finalValue, result.FinalSnapshot().PortfolioValue.Float64())
	}
	if expected := (finalValue - initial) / initial; !closeEnough(result.TotalReturn().Float64(), expected, 1e-8) {
		t.Errorf("%s 总收益 %s 与期末价值计算值 %g 不一致", name, result.TotalReturn(), expected)
	}
	finalWeights := result.FinalWeights()
	weightSum := result.FinalSnapshot().CashWeight().Float64()
	for _, entry := range finalWeights {
		if entry.Value.Float64() < -1e-9 {
			t.Errorf("%s 期末 %s 权重为负：%s", name, entry.Asset, entry.Value)
		}
		weightSum += entry.Value.Float64()
	}
	if !closeEnough(weightSum, 1, 1e-8) {
		t.Errorf("%s 期末权重总和为 %g", name, weightSum)
	}
	valueSeries, err := result.ToPortfolioValueSeries()
	if err != nil {
		t.Fatalf("%s 生成组合价值序列失败：%v", name, err)
	}
	if valueSeries.Len() != len(result.Snapshots)+1 {
		t.Errorf("%s 组合价值序列长度为 %d，期望 %d", name, valueSeries.Len(), len(result.Snapshots)+1)
	}
	first := valueSeries.Bar(0)
	last := valueSeries.Bar(valueSeries.Len() - 1)
	if !near(first.Close.Float64(), initial) {
		t.Errorf("%s 组合价值序列首根收盘为 %s，期望初始资金 %g", name, first.Close, initial)
	}
	if !closeEnough(last.Close.Float64(), finalValue, 1e-8) {
		t.Errorf("%s 组合价值序列末根收盘为 %s，期望期末价值 %g", name, last.Close, finalValue)
	}
}

func assertSameResults(t *testing.T, name string, left, right *ta.PortfolioExecutionResult) {
	t.Helper()
	if left == nil || right == nil {
		t.Fatalf("%s 结果缺失", name)
	}
	if len(left.Snapshots) != len(right.Snapshots) {
		t.Fatalf("%s 两次运行快照数不同：%d vs %d", name, len(left.Snapshots), len(right.Snapshots))
	}
	if left.FinalValue().String() != right.FinalValue().String() {
		t.Errorf("%s 两次运行期末价值不同：%s vs %s", name, left.FinalValue(), right.FinalValue())
	}
	if left.TotalReturn().String() != right.TotalReturn().String() {
		t.Errorf("%s 两次运行总收益不同：%s vs %s", name, left.TotalReturn(), right.TotalReturn())
	}
	if left.TotalTransactionCost.String() != right.TotalTransactionCost.String() {
		t.Errorf("%s 两次运行总手续费不同：%s vs %s", name, left.TotalTransactionCost, right.TotalTransactionCost)
	}
	for _, status := range []ta.PortfolioRebalanceStatus{
		ta.PortfolioNotScheduled, ta.PortfolioRebalanceCompleted, ta.PortfolioRebalancePartial, ta.PortfolioRebalanceSkipped,
	} {
		if left.RebalanceCount(status) != right.RebalanceCount(status) {
			t.Errorf("%s 两次运行 %s 状态次数不同：%d vs %d", name, status, left.RebalanceCount(status), right.RebalanceCount(status))
		}
	}
	for i := range left.Snapshots {
		l, r := left.Snapshots[i], right.Snapshots[i]
		if !l.EndTime.Equal(r.EndTime) || l.Index != r.Index || l.RebalanceStatus != r.RebalanceStatus {
			t.Fatalf("%s 第 %d 个快照元数据不一致", name, i)
		}
		if l.PortfolioValue.String() != r.PortfolioValue.String() ||
			l.Cash.String() != r.Cash.String() ||
			l.TransactionCost.String() != r.TransactionCost.String() ||
			l.TradedNotional.String() != r.TradedNotional.String() ||
			l.Turnover.String() != r.Turnover.String() {
			t.Errorf("%s 第 %d 个快照数值不一致", name, i)
		}
	}
}

func TestStaticPortfolioBacktestProperties(t *testing.T) {
	results, err := portfolio.RunStaticPortfolioBacktest()
	if err != nil {
		t.Fatal(err)
	}
	const feeRate = 0.001
	assertPortfolioResultInvariants(t, "买入持有", results.BuyAndHold, feeRate)
	assertPortfolioResultInvariants(t, "每月再平衡", results.Monthly, feeRate)
	assertPortfolioResultInvariants(t, "漂移带再平衡", results.Banded, feeRate)

	series := results.BuyAndHold.Series
	if results.Monthly.Series.BarCount() != series.BarCount() || results.Banded.Series.BarCount() != series.BarCount() {
		t.Fatal("三种策略的对齐行情长度不同")
	}

	buyHoldCompleted := results.BuyAndHold.SnapshotsFor(ta.PortfolioRebalanceCompleted)
	if len(buyHoldCompleted) != 1 || buyHoldCompleted[0].Index != 0 {
		t.Fatalf("买入持有完成再平衡次数为 %d，首个索引不应晚于 0", len(buyHoldCompleted))
	}
	if results.BuyAndHold.RebalanceCount(ta.PortfolioRebalanceCompleted) != 1 {
		t.Errorf("买入持有完成计数为 %d，期望 1", results.BuyAndHold.RebalanceCount(ta.PortfolioRebalanceCompleted))
	}
	if buyHoldCompleted[0].TradedNotional.Float64() <= 0 {
		t.Error("买入持有初始建仓应有正成交额")
	}
	for index, snapshot := range results.BuyAndHold.Snapshots {
		if index == 0 {
			continue
		}
		if snapshot.RebalanceStatus != ta.PortfolioNotScheduled ||
			snapshot.TransactionCost.Float64() != 0 ||
			snapshot.TradedNotional.Float64() != 0 ||
			snapshot.Turnover.Float64() != 0 {
			t.Fatalf("买入持有第 %d 根 K 线不应触发交易：%+v", index, snapshot.RebalanceStatus)
		}
	}

	expectedMonthly := monthFirstIndexes(series.EndTimes())
	monthlyCompleted := results.Monthly.SnapshotsFor(ta.PortfolioRebalanceCompleted)
	if len(monthlyCompleted) != len(expectedMonthly) {
		t.Fatalf("每月再平衡完成次数为 %d，期望每个自然月首个交易日一次共 %d", len(monthlyCompleted), len(expectedMonthly))
	}
	for i, snapshot := range monthlyCompleted {
		if snapshot.Index != expectedMonthly[i] {
			t.Errorf("第 %d 次每月再平衡索引为 %d，期望 %d", i, snapshot.Index, expectedMonthly[i])
		}
		if snapshot.TradedNotional.Float64() <= 0 && snapshot.Turnover.Float64() <= 0 {
			t.Errorf("第 %d 次每月再平衡无交易", i)
		}
	}

	bandedCompleted := results.Banded.SnapshotsFor(ta.PortfolioRebalanceCompleted)
	if len(bandedCompleted) == 0 {
		t.Fatal("漂移带再平衡至少应完成一次初始建仓")
	}
	if bandedCompleted[0].Index != 0 {
		t.Errorf("漂移带再平衡首次触发索引为 %d，期望 0", bandedCompleted[0].Index)
	}
	for i := 1; i < len(bandedCompleted); i++ {
		if bandedCompleted[i].Index <= bandedCompleted[i-1].Index {
			t.Errorf("漂移带再平衡触发索引未递增：%d 后为 %d", bandedCompleted[i-1].Index, bandedCompleted[i].Index)
		}
	}
	for i, snapshot := range results.Banded.Snapshots {
		if snapshot.RebalanceStatus == ta.PortfolioRebalanceCompleted && snapshot.TradedNotional.Float64() <= 0 {
			t.Errorf("漂移带再平衡第 %d 个快照状态为完成但无成交额", i)
		}
	}

	// 重复运行应得到逐快照完全一致的结果。
	repeated, err := portfolio.RunStaticPortfolioBacktest()
	if err != nil {
		t.Fatal(err)
	}
	assertSameResults(t, "买入持有", results.BuyAndHold, repeated.BuyAndHold)
	assertSameResults(t, "每月再平衡", results.Monthly, repeated.Monthly)
	assertSameResults(t, "漂移带再平衡", results.Banded, repeated.Banded)
}

func TestNormalizeDailySeries(t *testing.T) {
	bars := []ta.Bar{
		{Period: time.Hour, End: time.Date(2026, 3, 2, 14, 30, 0, 0, time.UTC), Open: num.Int(10), High: num.Int(10), Low: num.Int(10), Close: num.Int(10), Volume: num.Int(0)},
		{Period: time.Hour, End: time.Date(2026, 3, 2, 21, 0, 0, 0, time.UTC), Open: num.Int(11), High: num.Int(11), Low: num.Int(11), Close: num.Int(11), Volume: num.Int(0)},
		{Period: time.Hour, End: time.Date(2026, 3, 3, 21, 0, 0, 0, time.UTC), Open: num.Int(12), High: num.Int(12), Low: num.Int(12), Close: num.Int(12), Volume: num.Int(0)},
	}
	source, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	normalized, err := portfolio.NormalizeDailySeries("SPY", source)
	if err != nil {
		t.Fatal(err)
	}
	if normalized.Len() != 2 {
		t.Fatalf("归一化日线数量为 %d，期望 2", normalized.Len())
	}
	first, second := normalized.Bar(0), normalized.Bar(1)
	if !first.End.Equal(time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)) || first.Period != 24*time.Hour || first.Close.Float64() != 11 {
		t.Errorf("首根归一化结果为 %+v", first)
	}
	if !second.End.Equal(time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC)) || second.Period != 24*time.Hour || second.Close.Float64() != 12 {
		t.Errorf("第二根归一化结果为 %+v", second)
	}
	// 已归一化序列再次归一化应保持不变。
	again, err := portfolio.NormalizeDailySeries("SPY", normalized)
	if err != nil {
		t.Fatal(err)
	}
	if again.Len() != normalized.Len() {
		t.Fatalf("重复归一化长度为 %d，期望 %d", again.Len(), normalized.Len())
	}
	for i := range normalized.Len() {
		if !again.Bar(i).End.Equal(normalized.Bar(i).End) || again.Bar(i).Close.Float64() != normalized.Bar(i).Close.Float64() {
			t.Errorf("第 %d 根重复归一化结果变化：%+v vs %+v", i, again.Bar(i), normalized.Bar(i))
		}
	}
	if _, err := portfolio.NormalizeDailySeries("SPY", nil); err == nil {
		t.Fatal("空行情序列应报错")
	}
}
