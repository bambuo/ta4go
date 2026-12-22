package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func reportSeries(t *testing.T, doubleMode bool) *ta.Series {
	t.Helper()
	opens := []float64{100, 101, 100, 105, 120, 110, 100, 130, 90, 95, 90, 95}
	start := time.Date(2018, 1, 1, 0, 0, 0, 0, time.UTC)
	makeNum := func(value float64) num.Num {
		if doubleMode {
			return num.Double(value)
		}
		return parse(t, num.Double(value).String())
	}
	bars := make([]ta.Bar, len(opens))
	for i, open := range opens {
		closePrice := open + 1
		bars[i] = ta.Bar{
			Period: 24 * time.Hour, End: start.AddDate(0, 0, i+1), Open: makeNum(open),
			High: makeNum(closePrice + 1), Low: makeNum(open - 1), Close: makeNum(closePrice),
			Volume: makeNum(1), Amount: makeNum(closePrice), Trades: 1,
		}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

// 绩效与持仓报告按与 Performance 的一致性、计数完备与交易报表组合验证。
func TestPerformanceReportsConsistency(t *testing.T) {
	for _, doubleMode := range []bool{false, true} {
		series := reportSeries(t, doubleMode)
		strategy := ta.Strategy{
			Entry: func(index int) bool { return index == 1 || index == 5 || index == 8 },
			Exit:  func(index int) bool { return index == 3 || index == 7 || index == 10 },
		}
		record := series.Run(strategy)
		performance, err := (ta.PerformanceReportGenerator{}).Generate(strategy, record, series)
		if err != nil {
			t.Fatal(err)
		}
		stats, err := (ta.PositionStatsReportGenerator{}).Generate(strategy, record, series)
		if err != nil {
			t.Fatal(err)
		}
		net := record.Performance().Net
		if !performance.TotalProfitLoss.Equal(net.Total) || !performance.TotalProfitLossPercentage.Equal(net.Factor) ||
			!performance.TotalProfit.Equal(net.Profit) || !performance.TotalLoss.Equal(net.Loss) {
			t.Fatalf("绩效报告字段应与交易记录的 Performance 一致")
		}
		totalCounts := int(stats.ProfitCount.Float64()) + int(stats.LossCount.Float64()) + int(stats.BreakEvenCount.Float64())
		if totalCounts != len(record.Closed) {
			t.Fatalf("持仓统计之和 %d 应等于平仓数 %d", totalCounts, len(record.Closed))
		}
		profits, losses, flat := 0, 0, 0
		for _, p := range record.Closed {
			switch profit := p.Profit(); {
			case profit.Float64() > 0:
				profits++
			case profit.Float64() < 0:
				losses++
			default:
				flat++
			}
		}
		if int(stats.ProfitCount.Float64()) != profits || int(stats.LossCount.Float64()) != losses || int(stats.BreakEvenCount.Float64()) != flat {
			t.Fatalf("持仓统计 %v/%v/%v 与收益符号分类 %d/%d/%d 不符",
				stats.ProfitCount, stats.LossCount, stats.BreakEvenCount, profits, losses, flat)
		}

		statement, err := ta.NewTradingStatementGenerator().Generate(strategy, record, series)
		if err != nil {
			t.Fatal(err)
		}
		if statement.PerformanceReport.CompareTo(performance) != 0 ||
			!statement.PositionStats.ProfitCount.Equal(stats.ProfitCount) ||
			!statement.PositionStats.LossCount.Equal(stats.LossCount) ||
			!statement.PositionStats.BreakEvenCount.Equal(stats.BreakEvenCount) {
			t.Fatal("交易报表未组合绩效与持仓统计")
		}
		if len(statement.Record.Closed) != len(record.Closed) {
			t.Fatal("交易报表应保留完整交易记录")
		}
		p := statement.Performance
		if p.Wins+p.Losses+p.BreakEven != p.Positions {
			t.Fatal("交易报告自身的胜负统计不一致")
		}
		for _, value := range []num.Num{performance.TotalProfitLoss, performance.TotalProfitLossPercentage, performance.TotalProfit, performance.TotalLoss} {
			if math.IsInf(value.Float64(), 0) {
				t.Fatal("绩效报告不应含无穷大")
			}
		}
	}
}

func TestBasePerformanceReportComparisonAndValidation(t *testing.T) {
	report := func(total, percentage, profit, loss float64) ta.BasePerformanceReport {
		return ta.NewBasePerformanceReport(num.Double(total), num.Double(percentage), num.Double(profit), num.Double(loss))
	}
	var _ ta.PerformanceReport = report(10, 5, 12, -2)
	lower := report(10, 5, 12, -2)
	higher := report(10, 6, 12, -2)
	if lower.CompareTo(higher) >= 0 || lower.CompareTo(report(10, 5, 12, -2)) != 0 {
		t.Fatal("绩效报告比较未按剩余指标依次裁决")
	}
	if report(11, 0, 0, 0).CompareTo(report(10, 999, 999, 999)) <= 0 {
		t.Fatal("总盈亏应为首要比较指标")
	}
	if report(10, 5, 13, -9).CompareTo(lower) <= 0 || report(10, 5, 12, -1).CompareTo(lower) <= 0 {
		t.Fatal("总利润与总损失应作为后续裁决指标")
	}
	deferred := false
	func() {
		defer func() { deferred = recover() != nil }()
		_ = lower.CompareTo(nil)
	}()
	if !deferred {
		t.Fatal("与空绩效报告比较应失败")
	}
	series := reportSeries(t, false)
	strategy := ta.Strategy{}
	if _, err := (ta.PerformanceReportGenerator{}).Generate(strategy, ta.Record{}, nil); err == nil {
		t.Fatal("空行情绩效报告应失败")
	}
	if _, err := (ta.PositionStatsReportGenerator{}).Generate(strategy, ta.Record{}, nil); err == nil {
		t.Fatal("空行情持仓报告应失败")
	}
	if _, err := (ta.TradingStatementGenerator{}).Generate(strategy, ta.Record{}, nil); err == nil {
		t.Fatal("空行情交易报表应失败")
	}
	if _, err := (ta.TradingStatementGenerator{}).Generate(strategy, ta.Record{}, series); err != nil {
		t.Fatal(err)
	}
}
