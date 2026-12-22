package ta_test

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

var portfolioTestStart = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func portfolioTestNum(t *testing.T, doubleMode bool, value float64) num.Num {
	t.Helper()
	if doubleMode {
		return num.Double(value)
	}
	result, err := num.Parse(num.Double(value).String())
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func portfolioTestSeries(t *testing.T, doubleMode bool, firstDay int, closes ...float64) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, len(closes))
	for i, closePrice := range closes {
		value := portfolioTestNum(t, doubleMode, closePrice)
		zero := value.FromFloat(0)
		bars[i] = ta.Bar{
			Period: 24 * time.Hour, End: portfolioTestStart.AddDate(0, 0, firstDay+i),
			Open: value, High: value, Low: value, Close: value, Volume: zero, Amount: zero,
		}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func portfolioTestAllocation(t *testing.T, entries ...ta.PortfolioWeight) *ta.PortfolioAllocation {
	t.Helper()
	allocation, err := ta.NewPortfolioAllocation(entries)
	if err != nil {
		t.Fatal(err)
	}
	return allocation
}

func portfolioTestWeight(t *testing.T, asset string, weight float64) ta.PortfolioWeight {
	t.Helper()
	value, err := num.Parse(num.Double(weight).String())
	if err != nil {
		t.Fatal(err)
	}
	return ta.PortfolioWeight{Asset: asset, Weight: value}
}

func portfolioTestParseValue(t *testing.T, doubleMode bool, text string) num.Num {
	t.Helper()
	if doubleMode {
		value, err := strconv.ParseFloat(text, 64)
		if err != nil {
			t.Fatal(err)
		}
		return num.Double(value)
	}
	value, err := parsePrecisionText(text, 16)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func parsePrecisionText(text string, digits int32) (num.Num, error) {
	return num.ParsePrecision(text, digits)
}

func portfolioTestParseAssets(t *testing.T, doubleMode bool, encoded string) []ta.PortfolioAssetValue {
	t.Helper()
	if encoded == "" {
		return []ta.PortfolioAssetValue{}
	}
	parts := strings.Split(encoded, "|")
	result := make([]ta.PortfolioAssetValue, len(parts))
	for i, part := range parts {
		asset, value, ok := strings.Cut(part, "=")
		if !ok {
			t.Fatalf("资产数值编码无效：%s", part)
		}
		result[i] = ta.PortfolioAssetValue{Asset: asset, Value: portfolioTestParseValue(t, doubleMode, value)}
	}
	return result
}

func portfolioTestCheckAssets(t *testing.T, label string, got, want []ta.PortfolioAssetValue) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s 条目数为 %d，预期 %d", label, len(got), len(want))
	}
	for i := range got {
		if got[i].Asset != want[i].Asset || !sameSwingNum(got[i].Value, want[i].Value) || got[i].Value.String() != want[i].Value.String() {
			t.Fatalf("%s 第 %d 项为 %s=%s，预期 %s=%s", label, i, got[i].Asset, got[i].Value.String(), want[i].Asset, want[i].Value.String())
		}
	}
}

func portfolioTestCheckNum(t *testing.T, label string, got num.Num, wantText string, doubleMode bool) {
	t.Helper()
	want := portfolioTestParseValue(t, doubleMode, wantText)
	if !sameSwingNum(got, want) || got.String() != wantText {
		t.Fatalf("%s 为 %s，预期 %s", label, got.String(), wantText)
	}
}

func portfolioTestPolicy(t *testing.T, caseID string) ta.RebalancePolicy {
	t.Helper()
	policy, err := func() (ta.RebalancePolicy, error) {
		switch caseID {
		case "decimal-buyhold", "double-buyhold", "decimal-single-asset", "decimal-proportional", "decimal-proportional-cash", "decimal-unaffordable":
			return ta.RebalanceAtStart(), nil
		case "decimal-every-bar", "decimal-fixed-fee-every", "decimal-flat-fixed", "double-flat-fixed", "double-beta-first":
			return ta.RebalanceEveryBar(), nil
		case "decimal-drift-band":
			return ta.RebalanceWhenDriftExceeds(.02)
		case "decimal-fixed-fee-banded":
			band, err := ta.RebalanceWhenDriftExceeds(.05)
			if err != nil {
				return nil, err
			}
			return ta.RebalanceEveryBar().And(band), nil
		case "decimal-delayed":
			return ta.RebalanceOnIndexes(2)
		case "decimal-at-start-or-index2":
			onTwo, err := ta.RebalanceOnIndexes(2)
			if err != nil {
				return nil, err
			}
			return ta.RebalanceAtStart().Or(onTwo), nil
		case "decimal-complex-linear":
			return ta.RebalanceEveryNthBar(1)
		case "double-complex-fixed":
			return ta.RebalanceEveryNthBar(2)
		case "double-monthly":
			return ta.RebalanceFirstBarOf(ta.PortfolioCalendarMonth, time.UTC)
		default:
			t.Fatalf("未知投资组合策略用例：%s", caseID)
			return nil, nil
		}
	}()
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

func portfolioTestExecutionCase(t *testing.T, caseID string) (*ta.PortfolioExecutionResult, error) {
	t.Helper()
	doubleMode := strings.HasPrefix(caseID, "double-")
	costKind := "zero"
	costValue := 0.0
	var alpha, beta []float64
	allocation := func(alphaWeight, betaWeight float64) *ta.PortfolioAllocation {
		return portfolioTestAllocation(t, portfolioTestWeight(t, "ALPHA", alphaWeight), portfolioTestWeight(t, "BETA", betaWeight))
	}
	initialCash := 1000.0
	firstDay := 0
	var alloc *ta.PortfolioAllocation
	switch caseID {
	case "decimal-buyhold", "double-buyhold":
		alpha, beta = []float64{100, 110, 120}, []float64{50, 40, 60}
		alloc = allocation(.6, .4)
	case "decimal-every-bar":
		alpha, beta = []float64{100, 200}, []float64{100, 50}
		alloc = allocation(.5, .5)
	case "decimal-drift-band":
		alpha, beta = []float64{100, 101, 110, 111}, []float64{100, 100, 100, 100}
		alloc = allocation(.5, .5)
	case "decimal-fixed-fee-every", "decimal-fixed-fee-banded":
		alpha, beta = []float64{100, 101}, []float64{100, 100}
		alloc = allocation(.01, .99)
		costKind, costValue = "fixed", 50
	case "decimal-single-asset":
		alpha = []float64{100, 110}
		alloc = portfolioTestAllocation(t, portfolioTestWeight(t, "ALPHA", .6))
	case "decimal-proportional", "decimal-proportional-cash":
		alpha, beta = []float64{100, 100}, []float64{50, 50}
		alloc = allocation(.6, .4)
		if strings.HasSuffix(caseID, "-cash") {
			alloc = allocation(.6, .3)
		}
		costKind, costValue = "linear", .01
	case "double-flat-fixed", "decimal-flat-fixed":
		alpha, beta = []float64{100, 100, 100, 100}, []float64{100, 100, 100, 100}
		alloc = allocation(.6, .3)
		costKind, costValue = "fixed", 5
	case "decimal-unaffordable":
		alpha, beta = []float64{100, 100}, []float64{50, 50}
		alloc = allocation(.5, .5)
		initialCash = 100
		costKind, costValue = "fixed", 60
	case "decimal-delayed", "decimal-at-start-or-index2":
		alpha, beta = []float64{100, 100, 100, 110}, []float64{50, 50, 50, 50}
		alloc = allocation(.5, .5)
	case "decimal-complex-linear":
		alpha, beta = []float64{100, 120, 90, 150, 80, 130, 100, 160}, []float64{50, 40, 60, 35, 70, 45, 55, 65}
		alloc = allocation(.35, .45)
		initialCash = 10000
		costKind, costValue = "linear", .007
	case "double-complex-fixed":
		alpha, beta = []float64{100, 120, 90, 150, 80, 130, 100, 160}, []float64{50, 40, 60, 35, 70, 45, 55, 65}
		alloc = allocation(.35, .45)
		initialCash = 10000
		costKind, costValue = "fixed", 3.5
	case "double-monthly":
		firstDay = 28
		alpha, beta = []float64{100, 102, 101, 105, 104}, []float64{50, 51, 49, 52, 53}
		alloc = allocation(.5, .5)
	case "double-beta-first":
		alpha, beta = []float64{100, 101}, []float64{100, 100}
		alloc = allocation(.01, .99)
		costKind, costValue = "fixed", 50
	default:
		t.Fatalf("未知投资组合执行用例：%s", caseID)
	}
	var inputs []ta.PortfolioSeriesInput
	if caseID == "double-beta-first" {
		inputs = []ta.PortfolioSeriesInput{{Asset: "BETA", Series: portfolioTestSeries(t, doubleMode, firstDay, beta...)}, {Asset: "ALPHA", Series: portfolioTestSeries(t, doubleMode, firstDay, alpha...)}}
	} else {
		inputs = append(inputs, ta.PortfolioSeriesInput{Asset: "ALPHA", Series: portfolioTestSeries(t, doubleMode, firstDay, alpha...)})
		if beta != nil {
			inputs = append(inputs, ta.PortfolioSeriesInput{Asset: "BETA", Series: portfolioTestSeries(t, doubleMode, firstDay, beta...)})
		}
	}
	series, err := ta.NewPortfolioSeries(inputs)
	if err != nil {
		return nil, err
	}
	var cost ta.TransactionCost
	switch costKind {
	case "fixed":
		cost = ta.FixedFee(portfolioTestNum(t, doubleMode, costValue))
	case "linear":
		cost = ta.LinearFee(portfolioTestNum(t, doubleMode, costValue))
	}
	manager, err := ta.NewPortfolioSeriesManagerWithCost(series, cost)
	if err != nil {
		return nil, err
	}
	var cash num.Num
	if doubleMode {
		cash = num.Double(initialCash)
	} else {
		cash = portfolioTestNum(t, false, initialCash)
		if initialCash == 1000 || initialCash == 100 || initialCash == 10000 {
			cash = parse(t, strconv.FormatFloat(initialCash, 'f', 0, 64))
		}
	}
	return manager.RunWithPolicy(alloc, cash, portfolioTestPolicy(t, caseID))
}

func TestPortfolioExecutionProperties(t *testing.T) {
	caseIDs := []string{
		"decimal-buyhold", "double-buyhold", "decimal-every-bar", "decimal-drift-band",
		"decimal-fixed-fee-every", "decimal-fixed-fee-banded", "decimal-single-asset",
		"decimal-proportional", "decimal-proportional-cash", "double-flat-fixed", "decimal-flat-fixed",
		"decimal-unaffordable", "decimal-delayed", "decimal-at-start-or-index2",
		"decimal-complex-linear", "double-complex-fixed", "double-monthly", "double-beta-first",
	}
	for _, caseID := range caseIDs {
		result, err := portfolioTestExecutionCase(t, caseID)
		if err != nil {
			t.Fatalf("%s 执行失败：%v", caseID, err)
		}
		if len(result.Snapshots) == 0 {
			t.Fatalf("%s 应产生至少一个快照", caseID)
		}
		for i, snapshot := range result.Snapshots {
			if snapshot.PortfolioValue.Float64() < 0 || math.IsNaN(snapshot.PortfolioValue.Float64()) {
				t.Fatalf("%s 第 %d 个快照的组合价值无效：%s", caseID, i, snapshot.PortfolioValue.String())
			}
			if snapshot.TransactionCost.Float64() < 0 || snapshot.TradedNotional.Float64() < 0 || snapshot.Turnover.Float64() < 0 {
				t.Fatalf("%s 第 %d 个快照的成本、交易额或周转率为负", caseID, i)
			}
			for _, holding := range snapshot.Holdings {
				if holding.Value.Float64() < -1e-9 {
					t.Fatalf("%s 第 %d 个快照的持仓 %s 为负：%s", caseID, i, holding.Asset, holding.Value.String())
				}
			}
			for _, price := range snapshot.Prices {
				if price.Value.Float64() <= 0 {
					t.Fatalf("%s 第 %d 个快照的价格 %s 应为正：%s", caseID, i, price.Asset, price.Value.String())
				}
			}
		}
		last := result.Snapshots[len(result.Snapshots)-1]
		if !result.FinalValue().Equal(last.PortfolioValue) {
			t.Fatalf("%s 的最终价值 %s 应等于末快照组合价值 %s",
				caseID, result.FinalValue().String(), last.PortfolioValue.String())
		}
		if result.TotalTransactionCost.Float64() < 0 || result.TotalTradedNotional.Float64() < 0 || result.TotalTurnover.Float64() < 0 {
			t.Fatalf("%s 的汇总成本、交易额或周转率为负", caseID)
		}
		valueSeries, err := result.ToPortfolioValueSeries()
		if err != nil || valueSeries.Len() == 0 {
			t.Fatalf("%s 的价值序列不应为空：%v", caseID, err)
		}
		counts := result.RebalanceCount(ta.PortfolioRebalanceCompleted) + result.RebalanceCount(ta.PortfolioRebalancePartial) + result.RebalanceCount(ta.PortfolioRebalanceSkipped)
		if counts > len(result.Snapshots) {
			t.Fatalf("%s 的再平衡次数 %d 超出快照数 %d", caseID, counts, len(result.Snapshots))
		}
		// 复现性。
		again, err := portfolioTestExecutionCase(t, caseID)
		if err != nil || len(again.Snapshots) != len(result.Snapshots) || !again.FinalValue().Equal(result.FinalValue()) ||
			!again.TotalTransactionCost.Equal(result.TotalTransactionCost) ||
			!again.TotalTradedNotional.Equal(result.TotalTradedNotional) {
			t.Fatalf("%s 的执行结果不可复现", caseID)
		}
	}
}

func portfolioTestParseByKind(t *testing.T, kind, text string) num.Num {
	t.Helper()
	if kind == "double" {
		value, err := strconv.ParseFloat(text, 64)
		if err != nil {
			t.Fatal(err)
		}
		return num.Double(value)
	}
	precision := int32(16)
	if kind == "precision34" {
		precision = 34
	}
	value, err := num.ParsePrecision(text, precision)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func portfolioTestSeriesKind(t *testing.T, kind string, days []int, closes []float64) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, len(closes))
	for i, closeValue := range closes {
		text := num.Double(closeValue).String()
		value := portfolioTestParseByKind(t, kind, text)
		zero := value.FromFloat(0)
		bars[i] = ta.Bar{Period: 24 * time.Hour, End: portfolioTestStart.AddDate(0, 0, days[i]), Open: value, High: value, Low: value, Close: value, Volume: zero, Amount: zero}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func TestPortfolioAllocationProperties(t *testing.T) {
	direct := portfolioTestAllocation(t, portfolioTestWeight(t, "SPY", .6), portfolioTestWeight(t, "TLT", .3))
	if got := direct.GetTargetWeight("SPY").Float64(); math.Abs(got-.6) > 1e-12 {
		t.Fatalf("SPY 目标权重 %.17g 应为 0.6", got)
	}
	if got := direct.GetTargetWeight("TLT").Float64(); math.Abs(got-.3) > 1e-12 {
		t.Fatalf("TLT 目标权重 %.17g 应为 0.3", got)
	}
	if math.Abs(direct.TotalWeight().Float64()-.9) > 1e-12 || math.Abs(direct.CashWeight().Float64()-.1) > 1e-12 {
		t.Fatalf("总权重 %.17g 与现金权重 %.17g 应为 0.9/0.1", direct.TotalWeight().Float64(), direct.CashWeight().Float64())
	}
	if zero := direct.GetTargetWeight("UNALLOCATED"); !zero.IsZero() {
		t.Fatal("未配置资产权重应为零")
	}
	if direct.String() == "" {
		t.Fatal("配置文本不应为空")
	}

	one, two := num.Int(1), num.Int(2)
	normalized, err := ta.NewNormalizedPortfolioAllocation([]ta.WeightedValue[string]{
		{Value: "ALPHA", Weight: two}, {Value: "ALPHA", Weight: one}, {Value: "BETA", Weight: one},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := normalized.GetTargetWeight("ALPHA").Float64(); math.Abs(got-.75) > 1e-12 {
		t.Fatalf("重复项合并后的 ALPHA 权重 %.17g 应为 0.75", got)
	}
	if got := normalized.GetTargetWeight("BETA").Float64(); math.Abs(got-.25) > 1e-12 {
		t.Fatalf("BETA 权重 %.17g 应为 0.25", got)
	}
	if math.Abs(normalized.TotalWeight().Float64()-1) > 1e-12 || math.Abs(normalized.CashWeight().Float64()) > 1e-12 {
		t.Fatalf("归一化后总权重 %.17g 应为 1，现金应为 0", normalized.TotalWeight().Float64())
	}

	tinyAlpha, _ := num.Parse("0.5")
	tinyBeta, _ := num.Parse("0.5000000000005")
	tiny := portfolioTestAllocation(t, ta.PortfolioWeight{Asset: "ALPHA", Weight: tinyAlpha}, ta.PortfolioWeight{Asset: "BETA", Weight: tinyBeta})
	if tiny.GetTargetWeight("ALPHA").Float64() <= 0 || tiny.GetTargetWeight("BETA").Float64() <= 0 {
		t.Fatal("极小超限权重应被接受且为正")
	}
	if math.Abs(tiny.TotalWeight().Float64()-1) > 1e-9 {
		t.Fatalf("极小超限权重的总权重 %.17g 应接近 1", tiny.TotalWeight().Float64())
	}

	if _, err := ta.NewPortfolioAllocation([]ta.PortfolioWeight{portfolioTestWeight(t, "ALPHA", .8), portfolioTestWeight(t, "BETA", .4)}); err == nil {
		t.Fatal("权重和超过一应被拒绝")
	}
	negative := portfolioTestWeight(t, "ALPHA", -.1)
	if _, err := ta.NewPortfolioAllocation([]ta.PortfolioWeight{negative}); err == nil {
		t.Fatal("负权重应被拒绝")
	}
	if _, err := ta.NewPortfolioAllocation([]ta.PortfolioWeight{{Asset: " ", Weight: tinyAlpha}}); err == nil {
		t.Fatal("空白资产应被拒绝")
	}
	if _, err := ta.NewPortfolioAllocation(nil); err == nil {
		t.Fatal("空权重集合应被拒绝")
	}
	if _, err := ta.NewPortfolioAllocation([]ta.PortfolioWeight{{Asset: "ALPHA", Weight: num.NaN()}}); err == nil {
		t.Fatal("NaN 权重应被拒绝")
	}
	huge, _ := num.Parse("1E400")
	if _, err := ta.NewPortfolioAllocation([]ta.PortfolioWeight{{Asset: "ALPHA", Weight: huge}}); err == nil || !strings.Contains(err.Error(), "目标权重之和") {
		t.Fatal("高精度超限权重应触发杠杆校验")
	}
}

func TestPortfolioSeriesAlignmentAndValidation(t *testing.T) {
	kind := "double"
	alpha := portfolioTestSeriesKind(t, kind, []int{0, 1, 2}, []float64{100, 110, 120})
	beta := portfolioTestSeriesKind(t, kind, []int{0, 2}, []float64{50, 60})
	portfolio, err := ta.NewPortfolioSeries([]ta.PortfolioSeriesInput{{Asset: "ALPHA", Series: alpha}, {Asset: "BETA", Series: beta}})
	if err != nil {
		t.Fatal(err)
	}
	if !slicesEqualString(portfolio.Assets(), []string{"ALPHA", "BETA"}) || portfolio.BarCount() != 2 || portfolio.BeginIndex() != 0 || portfolio.EndIndex() != 1 {
		t.Fatalf("对齐元数据不符：%v/%d", portfolio.Assets(), portfolio.BarCount())
	}
	wantTimes := []time.Time{portfolioTestStart, portfolioTestStart.AddDate(0, 0, 2)}
	if gotTimes := portfolio.EndTimes(); len(gotTimes) != 2 || !gotTimes[0].Equal(wantTimes[0]) || !gotTimes[1].Equal(wantTimes[1]) {
		t.Fatalf("对齐时间不符：%v", gotTimes)
	}
	if index, err := portfolio.SourceIndex("ALPHA", 1); err != nil || index != 2 {
		t.Fatalf("ALPHA 源索引为 %d/%v", index, err)
	}
	if index, err := portfolio.SourceIndex("BETA", 1); err != nil || index != 1 {
		t.Fatalf("BETA 源索引为 %d/%v", index, err)
	}
	price, _ := portfolio.ClosePrice("ALPHA", 1)
	if !price.Equal(num.Double(120)) {
		t.Fatalf("ALPHA 对齐收盘价为 %s", price.String())
	}
	bar, _ := portfolio.Bar("BETA", 0)
	if !bar.Close.Equal(num.Double(50)) {
		t.Fatal("BETA 对齐 K 线错误")
	}
	copied, _ := portfolio.BarSeries("ALPHA")
	if copied.Len() != 3 {
		t.Fatal("源历史副本长度错误")
	}
	if _, err := portfolio.ClosePrice("MISSING", 0); err == nil {
		t.Fatal("未知资产应被拒绝")
	}
	if _, err := portfolio.ClosePrice("ALPHA", 2); err == nil {
		t.Fatal("越界索引应被拒绝")
	}
	if _, err := portfolio.SourceIndex("ALPHA", -1); err == nil {
		t.Fatal("负索引应被拒绝")
	}
	if _, err := ta.NewPortfolioSeries([]ta.PortfolioSeriesInput{{Asset: "ALPHA", Series: alpha}, {Asset: "ALPHA", Series: beta}}); err == nil {
		t.Fatal("重复资产应被拒绝")
	}
	if _, err := ta.NewPortfolioSeries(nil); err == nil {
		t.Fatal("空投资组合应被拒绝")
	}
	if _, err := ta.NewPortfolioSeries([]ta.PortfolioSeriesInput{{Asset: "A", Series: portfolioTestSeriesKind(t, kind, []int{0}, []float64{1})}, {Asset: "B", Series: portfolioTestSeriesKind(t, kind, []int{1}, []float64{2})}}); err == nil {
		t.Fatal("无共同结束时间应被拒绝")
	}
	if _, err := ta.NewPortfolioSeries([]ta.PortfolioSeriesInput{{Asset: "A", Series: &ta.Series{}}}); err == nil {
		t.Fatal("空资产行情应被拒绝")
	}
	// 目标数值域精度归一化，同时保留源 K 线原始精度。
	alpha3, _ := num.ParsePrecision("1.00", 3)
	beta40, _ := num.ParsePrecision("1.234567", 40)
	preciseSourceA := portfolioTestSeriesWithNums(t, alpha3, alpha3)
	preciseSourceB := portfolioTestSeriesWithNums(t, beta40, beta40)
	portfolio3, err := ta.NewPortfolioSeries([]ta.PortfolioSeriesInput{{Asset: "ALPHA", Series: preciseSourceA}, {Asset: "BETA", Series: preciseSourceB}})
	if err != nil {
		t.Fatal(err)
	}
	if portfolio3.NumPrototype().Precision() != 3 {
		t.Fatalf("目标数值域精度为 %d", portfolio3.NumPrototype().Precision())
	}
	betaPrice, _ := portfolio3.ClosePrice("BETA", 0)
	betaBar, _ := portfolio3.Bar("BETA", 0)
	if betaPrice.String() != "1.23" || betaBar.Close.String() != "1.234567" {
		t.Fatalf("精度转换不符：%s/%s", betaPrice.String(), betaBar.Close.String())
	}
}

func portfolioTestSeriesWithNums(t *testing.T, first, second num.Num) *ta.Series {
	t.Helper()
	bars := []ta.Bar{
		{Period: 24 * time.Hour, End: portfolioTestStart, Open: first, High: first, Low: first, Close: first, Volume: first.FromFloat(0), Amount: first.FromFloat(0)},
		{Period: 24 * time.Hour, End: portfolioTestStart.AddDate(0, 0, 1), Open: second, High: second, Low: second, Close: second, Volume: second.FromFloat(0), Amount: second.FromFloat(0)},
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func slicesEqualString(first, second []string) bool {
	if len(first) != len(second) {
		return false
	}
	for i := range first {
		if first[i] != second[i] {
			return false
		}
	}
	return true
}

func portfolioClosesFromSimple(initial float64, returns ...float64) []float64 {
	closes := make([]float64, len(returns)+1)
	closes[0] = initial
	for i, value := range returns {
		closes[i+1] = closes[i] * (1 + value)
	}
	return closes
}

func portfolioClosesFromLog(initial float64, returns ...float64) []float64 {
	closes := make([]float64, len(returns)+1)
	closes[0] = initial
	for i, value := range returns {
		closes[i+1] = closes[i] * math.Exp(value)
	}
	return closes
}

func portfolioCorrelationCase(t *testing.T, caseID string) (*ta.PortfolioCorrelations, string) {
	t.Helper()
	if caseID == "log-unstable-double" {
		inputs := []ta.PortfolioSeriesInput{
			{Asset: "ALPHA", Series: portfolioTestSeriesKind(t, "double", []int{0, 1, 2, 3, 4}, []float64{100, 110, 99, 125, 115})},
			{Asset: "BETA", Series: portfolioTestSeriesKind(t, "double", []int{0, 1, 2, 3, 4}, []float64{50, 45, 47, 43, 51})},
		}
		series, _ := ta.NewPortfolioSeries(inputs)
		correlations, err := ta.NewPortfolioCorrelations(series)
		if err != nil {
			t.Fatal(err)
		}
		return correlations, "log"
	}
	if caseID == "log-aligned-double" {
		inputs := []ta.PortfolioSeriesInput{
			{Asset: "ALPHA", Series: portfolioTestSeriesKind(t, "double", []int{0, 1, 2, 3, 4}, []float64{100, 110, 500, 121, 108.9})},
			{Asset: "BETA", Series: portfolioTestSeriesKind(t, "double", []int{0, 1, 3, 4}, []float64{50, 55, 60.5, 54.45})},
		}
		series, _ := ta.NewPortfolioSeries(inputs)
		correlations, _ := ta.NewPortfolioCorrelations(series)
		return correlations, "log"
	}
	parts := strings.SplitN(caseID, "-", 2)
	transformation, kind := parts[0], parts[1]
	kind = map[string]string{"decimal16": "decimal16", "double": "double", "precision34": "precision34"}[kind]
	if kind == "" {
		t.Fatalf("未知相关性用例：%s", caseID)
	}
	days3 := []int{0, 1, 2, 3, 4}
	var closes [3][]float64
	switch transformation {
	case "price":
		closes[0], closes[1], closes[2] = []float64{10, 11, 12, 11, 13}, []float64{20, 21, 19, 22, 24}, []float64{8, 7, 7.5, 6, 6.5}
	case "simple":
		closes[0] = portfolioClosesFromSimple(100, .10, -.05, .20, .03)
		closes[1] = portfolioClosesFromSimple(200, .20, -.10, .40, .06)
		closes[2] = portfolioClosesFromSimple(300, -.10, .05, -.20, -.03)
	case "log":
		closes[0] = portfolioClosesFromLog(100, .10, -.05, .20, .03)
		closes[1] = portfolioClosesFromLog(200, .20, -.10, .40, .06)
		closes[2] = portfolioClosesFromLog(300, -.10, .05, -.20, -.03)
	default:
		t.Fatalf("未知相关性变换：%s", caseID)
	}
	inputs := []ta.PortfolioSeriesInput{
		{Asset: "ALPHA", Series: portfolioTestSeriesKind(t, kind, days3, closes[0])},
		{Asset: "BETA", Series: portfolioTestSeriesKind(t, kind, days3, closes[1])},
		{Asset: "GAMMA", Series: portfolioTestSeriesKind(t, kind, days3, closes[2])},
	}
	series, err := ta.NewPortfolioSeries(inputs)
	if err != nil {
		t.Fatal(err)
	}
	correlations, err := ta.NewPortfolioCorrelations(series)
	if err != nil {
		t.Fatal(err)
	}
	return correlations, transformation
}

func TestPortfolioCorrelationsProperties(t *testing.T) {
	caseIDs := []string{
		"price-double", "simple-double", "log-double", "price-decimal16", "simple-decimal16",
		"log-decimal16", "price-precision34", "simple-precision34", "log-precision34",
		"log-unstable-double", "log-aligned-double",
	}
	for _, caseID := range caseIDs {
		correlations, transformation := portfolioCorrelationCase(t, caseID)
		var matrix *ta.PortfolioCorrelationMatrix
		var err error
		switch transformation {
		case "price":
			matrix, err = correlations.GetPriceMatrixAt(4, 5, ta.Population)
		case "simple":
			matrix, err = correlations.GetSimpleReturnMatrixAt(4, 5, ta.Population)
		case "log":
			matrix, err = correlations.GetLogReturnMatrixAt(4, 5, ta.Population)
		}
		if err != nil {
			// 稳定或对齐不足的用例允许返回错误。
			if caseID == "log-unstable-double" || caseID == "log-aligned-double" {
				continue
			}
			t.Fatalf("%s 构建矩阵失败：%v", caseID, err)
		}
		if len(matrix.Assets) < 2 {
			t.Fatalf("%s 的矩阵资产数 %d 过少", caseID, len(matrix.Assets))
		}
		if matrix.IsStable() {
			for _, asset := range matrix.Assets {
				if diag, err := matrix.GetCoefficient(asset, asset); err != nil || math.Abs(diag.Float64()-1) > 1e-9 {
					t.Fatalf("%s 的对角线系数 %s/%s 应为 1", caseID, asset, asset)
				}
				for _, other := range matrix.Assets {
					value, err := matrix.GetCoefficient(asset, other)
					if err != nil {
						t.Fatalf("%s 缺少系数 %s/%s：%v", caseID, asset, other, err)
					}
					if value.Float64() < -1-1e-9 || value.Float64() > 1+1e-9 {
						t.Fatalf("%s 的系数 %s/%s=%.17g 超出 [-1,1]", caseID, asset, other, value.Float64())
					}
					reverse, _ := matrix.GetCoefficient(other, asset)
					if math.Abs(value.Float64()-reverse.Float64()) > 1e-9 {
						t.Fatalf("%s 的系数 %s/%s 不对称", caseID, asset, other)
					}
				}
			}
			hierarchy, err := matrix.CompleteLinkage()
			if err != nil {
				t.Fatalf("%s 完全链接失败：%v", caseID, err)
			}
			if len(hierarchy.Merges) != len(matrix.Assets)-1 || len(hierarchy.LeafOrder) != len(matrix.Assets) {
				t.Fatalf("%s 的层次结构合并数或叶子数不符", caseID)
			}
			for _, merge := range hierarchy.Merges {
				if merge.Distance.Float64() < 0 || math.IsNaN(merge.Distance.Float64()) {
					t.Fatalf("%s 的合并距离无效：%s", caseID, merge.Distance.String())
				}
			}
		}
	}
	correlations, _ := portfolioCorrelationCase(t, "price-double")
	matrix, _ := correlations.GetPriceMatrixAt(4, 5, ta.Population)
	values1, values2 := matrix.Values(), matrix.Values()
	if len(values1) == 0 {
		t.Fatal("矩阵值副本不应为空")
	}
	if _, err := matrix.GetCoefficient("ALPHA", "MISSING"); err == nil {
		t.Fatal("缺失资产系数应报错")
	}
	if _, err := correlations.GetPriceMatrixAt(-1, 5, ta.Population); err == nil {
		t.Fatal("非法索引应报错")
	}
	if _, err := correlations.GetPriceMatrixAt(4, 1, ta.Population); err == nil {
		t.Fatal("过小窗口应报错")
	}
	values1["ALPHA"]["BETA"] = num.Double(999)
	if values2["ALPHA"]["BETA"].Equal(num.Double(999)) {
		t.Fatal("矩阵 Values 必须返回防御性副本")
	}
	// 复现性。
	again, _ := portfolioCorrelationCase(t, "price-double")
	againMatrix, _ := again.GetPriceMatrixAt(4, 5, ta.Population)
	if !sameSwingNum(matrix.Values()["ALPHA"]["BETA"], againMatrix.Values()["ALPHA"]["BETA"]) {
		t.Fatal("相关性矩阵不可复现")
	}
}

func portfolioShortWindowSeries(t *testing.T, kind string) *ta.PortfolioSeries {
	t.Helper()
	values := [][]float64{
		{100, 101, 99.5, 102, 103, 101.5, 104}, {50, 50.8, 49.6, 51.5, 52.3, 51.0, 53.1},
		{80, 79.2, 80.5, 78.9, 80.1, 81.0, 79.6}, {20, 20.6, 19.7, 20.9, 21.4, 20.5, 21.8},
		{120, 120.4, 119.9, 120.8, 121.1, 120.6, 121.5},
	}
	assets := []string{"A", "B", "C", "D", "E"}
	days := []int{0, 1, 2, 3, 4, 5, 6}
	inputs := make([]ta.PortfolioSeriesInput, len(assets))
	for i, asset := range assets {
		inputs[i] = ta.PortfolioSeriesInput{Asset: asset, Series: portfolioTestSeriesKind(t, kind, days, values[i])}
	}
	series, err := ta.NewPortfolioSeries(inputs)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func portfolioOrthogonalSeries(t *testing.T, kind string, changed bool) *ta.PortfolioSeries {
	t.Helper()
	lowFuture, highFuture := .1, .2
	if changed {
		lowFuture, highFuture = 2.0, -.9
	}
	lowReturns := []float64{.1, -.1, .1, -.1, lowFuture}
	highReturns := []float64{.2, .2, -.2, -.2, highFuture}
	closes := func(returns []float64) []float64 {
		values := make([]float64, len(returns)+1)
		values[0] = 100
		for i, value := range returns {
			values[i+1] = values[i] * (1 + value)
		}
		return values
	}
	days := []int{0, 1, 2, 3, 4, 5}
	series, err := ta.NewPortfolioSeries([]ta.PortfolioSeriesInput{
		{Asset: "LOW", Series: portfolioTestSeriesKind(t, kind, days, closes(lowReturns))},
		{Asset: "HIGH", Series: portfolioTestSeriesKind(t, kind, days, closes(highReturns))},
	})
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func portfolioOptimizerCase(t *testing.T, caseID string) (*ta.MinimumVarianceOptimizer, string) {
	t.Helper()
	kind := "decimal16"
	if strings.Contains(caseID, "-double-") || strings.HasSuffix(caseID, "-double") || caseID == "flat-double" {
		kind = "double"
	}
	var optimizer *ta.MinimumVarianceOptimizer
	var err error
	switch caseID {
	case "orthogonal-decimal-sample-window", "orthogonal-double-sample-window":
		optimizer, err = ta.NewMinimumVarianceOptimizerWindow(portfolioOrthogonalSeries(t, kind, false), 4, 4)
		if err == nil {
			*optimizer, err = optimizer.WithCovarianceEstimator(ta.PortfolioCovarianceSample)
		}
	case "orthogonal-double-cap":
		optimizer, err = ta.NewMinimumVarianceOptimizerWithCap(portfolioOrthogonalSeries(t, kind, false), num.Double(.6))
	case "short-decimal-lw":
		optimizer, err = ta.NewMinimumVarianceOptimizer(portfolioShortWindowSeries(t, kind))
	case "short-double-lw":
		optimizer, err = ta.NewMinimumVarianceOptimizer(portfolioShortWindowSeries(t, kind))
	case "short-decimal-cap35":
		optimizer, err = ta.NewMinimumVarianceOptimizerWithCap(portfolioShortWindowSeries(t, kind), portfolioTestParseByKind(t, kind, "0.35"))
	case "short-decimal-sample":
		optimizer, err = ta.NewMinimumVarianceOptimizer(portfolioShortWindowSeries(t, kind))
		if err == nil {
			*optimizer, err = optimizer.WithCovarianceEstimator(ta.PortfolioCovarianceSample)
		}
	case "flat-double":
		series, _ := ta.NewPortfolioSeries([]ta.PortfolioSeriesInput{
			{Asset: "FLAT_A", Series: portfolioTestSeriesKind(t, kind, []int{0, 1, 2}, []float64{100, 100, 100})},
			{Asset: "FLAT_B", Series: portfolioTestSeriesKind(t, kind, []int{0, 1, 2}, []float64{50, 50, 50})},
		})
		optimizer, err = ta.NewMinimumVarianceOptimizer(series)
	default:
		t.Fatalf("未知优化器用例：%s", caseID)
	}
	if kind == "decimal16" {
		// 短窗口优化器采用 Decimal 默认工厂，double 用例另行识别。
	}
	if err != nil {
		t.Fatalf("%s 优化器构建失败：%v", caseID, err)
	}
	return optimizer, kind
}

func TestPortfolioOptimizerProperties(t *testing.T) {
	caseIDs := []string{
		"orthogonal-decimal-sample-window", "orthogonal-double-sample-window", "orthogonal-double-cap",
		"short-decimal-lw", "short-double-lw", "short-decimal-cap35", "short-decimal-sample", "flat-double",
	}
	for _, caseID := range caseIDs {
		optimizer, _ := portfolioOptimizerCase(t, caseID)
		allocation, err := optimizer.Optimize()
		if err != nil {
			t.Fatalf("%s 优化失败：%v", caseID, err)
		}
		weights := allocation.TargetWeights()
		if len(weights) == 0 {
			t.Fatalf("%s 应返回资产权重", caseID)
		}
		total := 0.0
		for _, item := range weights {
			if item.Value.Float64() < -1e-9 || math.IsNaN(item.Value.Float64()) {
				t.Fatalf("%s 的权重 %s 为负或 NaN：%s", caseID, item.Asset, item.Value.String())
			}
			total += item.Value.Float64()
		}
		if math.Abs(total-1) > 1e-6 {
			t.Fatalf("%s 的权重之和 %.17g 应为 1", caseID, total)
		}
		if strings.Contains(caseID, "cap") {
			capValue := 0.6
			if strings.Contains(caseID, "cap35") {
				capValue = 0.35
			}
			for _, item := range weights {
				if item.Value.Float64() > capValue+1e-9 {
					t.Fatalf("%s 的权重 %s=%.17g 超出上限 %.2f", caseID, item.Asset, item.Value.Float64(), capValue)
				}
			}
		}
		covariance, err := optimizer.CovarianceMatrix()
		if err != nil {
			t.Fatalf("%s 协方差计算失败：%v", caseID, err)
		}
		n := len(covariance)
		if n != len(weights) {
			t.Fatalf("%s 的协方差维度 %d 与资产数 %d 不一致", caseID, n, len(weights))
		}
		for i := range n {
			if covariance[i][i].Float64() < -1e-12 {
				t.Fatalf("%s 的协方差对角元 %d 为负", caseID, i)
			}
			for j := range n {
				if math.Abs(covariance[i][j].Float64()-covariance[j][i].Float64()) > 1e-12*math.Max(1, math.Abs(covariance[i][j].Float64())) {
					t.Fatalf("%s 的协方差不对称 %d/%d", caseID, i, j)
				}
			}
		}
		// 复现性。
		again, err := optimizer.Optimize()
		if err != nil || len(again.TargetWeights()) != len(weights) {
			t.Fatalf("%s 的优化不可复现", caseID)
		}
		for i := range weights {
			if again.TargetWeights()[i].Asset != weights[i].Asset ||
				math.Abs(again.TargetWeights()[i].Value.Float64()-weights[i].Value.Float64()) > 1e-12 {
				t.Fatalf("%s 的权重不可复现", caseID)
			}
		}
	}
	changed := portfolioOrthogonalSeries(t, "double", true)
	stableOptimizer, _ := ta.NewMinimumVarianceOptimizerWindow(portfolioOrthogonalSeries(t, "double", false), 4, 4)
	changedOptimizer, _ := ta.NewMinimumVarianceOptimizerWindow(changed, 4, 4)
	stableWeights, _ := stableOptimizer.Optimize()
	changedWeights, _ := changedOptimizer.Optimize()
	if fmt.Sprintf("%s/%s", stableWeights.GetTargetWeight("LOW").String(), stableWeights.GetTargetWeight("HIGH").String()) !=
		fmt.Sprintf("%s/%s", changedWeights.GetTargetWeight("LOW").String(), changedWeights.GetTargetWeight("HIGH").String()) {
		t.Fatal("显式窗口优化不应读取未来 K 线")
	}
	fullOptimizer, _ := ta.NewMinimumVarianceOptimizer(changed)
	fullWeights, _ := fullOptimizer.Optimize()
	if math.Abs(fullWeights.GetTargetWeight("LOW").Float64()-changedWeights.GetTargetWeight("LOW").Float64()) <= .01 {
		t.Fatal("完整历史优化应与截断窗口不同")
	}
	if _, err := ta.NewMinimumVarianceOptimizerWithCap(portfolioOrthogonalSeries(t, "double", false), num.Double(.49)); err == nil {
		t.Fatal("不可行上限应被拒绝")
	}
	if _, err := ta.NewMinimumVarianceOptimizerWindow(portfolioOrthogonalSeries(t, "double", false), 4, 1); err == nil {
		t.Fatal("不足观测窗口应被拒绝")
	}
}

func TestPortfolioExecutionValidationAndContext(t *testing.T) {
	if _, err := ta.NewPortfolioSeriesManager(nil); err == nil {
		t.Fatal("空投资组合应被管理器拒绝")
	}
	series, _ := ta.NewPortfolioSeries([]ta.PortfolioSeriesInput{
		{Asset: "ALPHA", Series: portfolioTestSeriesKind(t, "double", []int{0, 1, 2}, []float64{100, 200, 50})},
		{Asset: "BETA", Series: portfolioTestSeriesKind(t, "double", []int{0, 1, 2}, []float64{100, 50, 150})},
	})
	manager, _ := ta.NewPortfolioSeriesManager(series)
	allocation := portfolioTestAllocation(t, portfolioTestWeight(t, "ALPHA", .5), portfolioTestWeight(t, "BETA", .25))
	if _, err := manager.RunWithPolicy(portfolioTestAllocation(t, portfolioTestWeight(t, "MISSING", .5)), num.Double(1000), ta.RebalanceAtStart()); err == nil {
		t.Fatal("配置中的未知资产应被拒绝")
	}
	if _, err := manager.Run(allocation, num.Double(0)); err == nil {
		t.Fatal("非正初始资金应被拒绝")
	}
	badSeries, _ := ta.NewPortfolioSeries([]ta.PortfolioSeriesInput{
		{Asset: "ALPHA", Series: portfolioTestSeriesKind(t, "double", []int{0, 1}, []float64{100, 0})},
		{Asset: "BETA", Series: portfolioTestSeriesKind(t, "double", []int{0, 1}, []float64{50, 50})},
	})
	badManager, _ := ta.NewPortfolioSeriesManager(badSeries)
	if _, err := badManager.Run(allocation, num.Double(1000)); err == nil || !strings.Contains(err.Error(), "ALPHA") || !strings.Contains(err.Error(), "2026-01-02") {
		t.Fatalf("非正价格错误应包含资产与时间：%v", err)
	}
	costManager, _ := ta.NewPortfolioSeriesManagerWithCost(series, ta.FixedFee(num.Double(-1)))
	if _, err := costManager.Run(allocation, num.Double(1000)); err == nil {
		t.Fatal("负交易成本应被拒绝")
	}

	var contexts []ta.PortfolioRebalanceContext
	result, err := manager.RunWithPolicy(allocation, num.Double(1000), func(context ta.PortfolioRebalanceContext) bool {
		contexts = append(contexts, context)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	expected := [][]float64{
		{1000, 0, 0, 1, .75},
		{1375, 8.0 / 11, 1.0 / 11, 2.0 / 11, 5.0 / 22},
		{1546.875, 1.0 / 9, 2.0 / 3, 2.0 / 9, 5.0 / 12},
	}
	for index, context := range contexts {
		assetWeight, _ := context.AssetWeight("ALPHA")
		betaWeight, _ := context.AssetWeight("BETA")
		values := []float64{context.PortfolioValue().Float64(), assetWeight.Float64(), betaWeight.Float64(), context.CashWeight().Float64(), context.MaxDrift().Float64()}
		for j, value := range values {
			if math.Abs(value-expected[index][j]) > 1e-9 {
				t.Fatalf("上下文 %d 指标 %d 为 %v，预期 %v", index, j, value, expected[index][j])
			}
		}
		if context.Index != index || !context.EndTime().Equal(series.EndTimes()[index]) {
			t.Fatal("上下文索引或时间不符")
		}
	}
	if result.FinalValue().Float64() <= 0 {
		t.Fatal("持续再平衡结果应为正")
	}

	if _, err := ta.RebalanceEveryNthBar(0); err == nil {
		t.Fatal("零间隔应被拒绝")
	}
	if _, err := ta.RebalanceOnIndexes(-1); err == nil {
		t.Fatal("负再平衡索引应被拒绝")
	}
	for _, band := range []float64{0, 1, math.NaN()} {
		if _, err := ta.RebalanceWhenDriftExceeds(band); err == nil {
			t.Fatalf("非法漂移带 %v 应被拒绝", band)
		}
	}
	if _, err := ta.RebalanceFirstBarOf(ta.PortfolioCalendarUnit(99), time.UTC); err == nil {
		t.Fatal("不支持的日历单位应被拒绝")
	}
}

func TestPortfolioCorrelationsAndOptimizerValidation(t *testing.T) {
	singleSeries, _ := ta.NewPortfolioSeries([]ta.PortfolioSeriesInput{{Asset: "ONLY", Series: portfolioTestSeriesKind(t, "double", []int{0, 1, 2}, []float64{100, 101, 99})}})
	if _, err := ta.NewPortfolioCorrelations(singleSeries); err == nil {
		t.Fatal("单资产相关性分析应被拒绝")
	}
	optimizer, err := ta.NewMinimumVarianceOptimizer(singleSeries)
	if err != nil {
		t.Fatal(err)
	}
	allocation, err := optimizer.Optimize()
	if err != nil || allocation.GetTargetWeight("ONLY").Float64() != 1 {
		t.Fatalf("单资产最小方差配置应为 1：%v/%v", allocation, err)
	}
	if _, err := optimizer.WithCovarianceEstimator(ta.PortfolioCovarianceEstimator(99)); err == nil {
		t.Fatal("未知协方差估计器应被拒绝")
	}
	if _, err := ta.NewMinimumVarianceOptimizerWithCap(portfolioOrthogonalSeries(t, "double", false), num.Double(1.01)); err == nil {
		t.Fatal("超过一的上限应被拒绝")
	}
	if _, err := ta.NewMinimumVarianceOptimizerWithCap(portfolioOrthogonalSeries(t, "decimal16", false), num.NaN()); err == nil {
		t.Fatal("NaN 上限应被拒绝")
	}
	overflow, _ := ta.NewPortfolioSeries([]ta.PortfolioSeriesInput{
		{Asset: "ALPHA", Series: portfolioTestSeriesKind(t, "double", []int{0, 1, 2}, []float64{1e-308, 1, 1e-308})},
		{Asset: "BETA", Series: portfolioTestSeriesKind(t, "double", []int{0, 1, 2}, []float64{1e-308, .5, 1e-308})},
	})
	overflowOptimizer, _ := ta.NewMinimumVarianceOptimizer(overflow)
	if _, err := overflowOptimizer.Optimize(); err == nil || !strings.Contains(err.Error(), "协方差矩阵") {
		t.Fatalf("协方差溢出应被拒绝：%v", err)
	}
}
