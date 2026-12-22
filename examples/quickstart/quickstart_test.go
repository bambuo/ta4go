package quickstart_test

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/datasources"
	"github.com/biuware/ta4go/examples/quickstart"
	"github.com/biuware/ta4go/num"
)

func loadBitstampSeries(t *testing.T) *ta.Series {
	t.Helper()
	resource := filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources", "Bitstamp-BTC-USD-PT5M-20131125_20131201.csv")
	series, err := datasources.LoadBitstampSeries(resource)
	if err != nil || series == nil {
		t.Fatalf("加载 Bitstamp 行情失败：%v", err)
	}
	return series
}

func syntheticSeries(t *testing.T, count int) *ta.Series {
	t.Helper()
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	bars := make([]ta.Bar, count)
	previousClose := num.Double(100)
	for i := range count {
		closeValue := num.Double(100 + 10*math.Sin(float64(i)/7))
		open := previousClose
		high := num.Double(math.Max(open.Float64(), closeValue.Float64()) + 1)
		low := num.Double(math.Min(open.Float64(), closeValue.Float64()) - 1)
		bars[i] = ta.Bar{
			Period: 5 * time.Minute,
			End:    start.Add(time.Duration(i+1) * 5 * time.Minute),
			Open:   open, High: high, Low: low, Close: closeValue,
			Volume: num.Int(1), Amount: num.Int(1),
		}
		previousClose = closeValue
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func approxEqual(a, b num.Num, tolerance float64) bool {
	af, bf := a.Float64(), b.Float64()
	return math.Abs(af-bf) <= tolerance*math.Max(1, math.Max(math.Abs(af), math.Abs(bf)))
}

func TestQuickstartPropertiesOnMarketData(t *testing.T) {
	series := loadBitstampSeries(t)
	result, err := quickstart.Run(series)
	if err != nil {
		t.Fatal(err)
	}
	if result.Series != series {
		t.Fatal("结果应引用输入行情")
	}
	if result.Strategy.Name != "SMA Crossover Strategy" {
		t.Fatalf("策略名称错误：%q", result.Strategy.Name)
	}
	if result.Strategy.Entry == nil || result.Strategy.ExitWhen == nil {
		t.Fatal("策略应同时提供开仓和平仓规则")
	}
	if result.Strategy.Unstable < 0 || result.Strategy.Unstable > series.Len() {
		t.Fatalf("策略预热长度非法：%d", result.Strategy.Unstable)
	}
	if len(result.Record.Closed) == 0 {
		t.Fatal("真实行情应产生已平仓交易")
	}

	prototype := series.Bar(0).Close
	zero := prototype.FromFloat(0)
	one := prototype.FromFloat(1)
	longWarmup := series.Close().SMA(200).UnstableBars()
	product := one
	wins := 0
	for i, position := range result.Record.Closed {
		if position.Entry.Side != ta.Buy || position.Exit.Side != ta.Sell {
			t.Fatalf("第 %d 笔方向错误：%v -> %v", i, position.Entry.Side, position.Exit.Side)
		}
		if position.Entry.Index < 0 || position.Exit.Index >= series.Len() || position.Entry.Index >= position.Exit.Index {
			t.Fatalf("第 %d 笔索引越界或顺序错误：%d -> %d", i, position.Entry.Index, position.Exit.Index)
		}
		if position.Entry.Index <= longWarmup {
			t.Fatalf("第 %d 笔在长均线预热完成前入场：%d <= %d", i, position.Entry.Index, longWarmup)
		}
		if i > 0 && position.Entry.Index <= result.Record.Closed[i-1].Exit.Index {
			t.Fatalf("第 %d 笔与前一笔重叠：%d <= %d", i, position.Entry.Index, result.Record.Closed[i-1].Exit.Index)
		}
		if !position.Entry.Price.Equal(series.Bar(position.Entry.Index).Open) {
			t.Fatalf("第 %d 笔入场价 %s 应为该根开盘价 %s", i, position.Entry.Price, series.Bar(position.Entry.Index).Open)
		}
		if !position.Exit.Price.Equal(series.Bar(position.Exit.Index).Open) {
			t.Fatalf("第 %d 笔离场价 %s 应为该根开盘价 %s", i, position.Exit.Price, series.Bar(position.Exit.Index).Open)
		}
		if !position.Exit.Amount.Equal(position.Entry.Amount) || !zero.Less(position.Entry.Amount) {
			t.Fatalf("第 %d 笔数量非法：%s -> %s", i, position.Entry.Amount, position.Exit.Amount)
		}
		expectedProfit := position.Exit.Price.Sub(position.Entry.Price).Mul(position.Entry.Amount)
		if !position.Profit().Equal(expectedProfit) {
			t.Fatalf("第 %d 笔盈亏 %s 应为 %s", i, position.Profit(), expectedProfit)
		}
		if zero.Less(position.Profit()) {
			wins++
		}
		product = product.Mul(position.NetReturn())
	}

	if !result.NetReturn.Equal(product) && !approxEqual(result.NetReturn, product, 1e-9) {
		t.Fatalf("净收益 %s 应等于各笔复合收益 %s", result.NetReturn, product)
	}
	if result.NetReturn.IsNaN() || !zero.Less(result.NetReturn) {
		t.Fatalf("净收益应为正有限值：%s", result.NetReturn)
	}
	if result.WinRate.IsNaN() {
		t.Fatal("有平仓交易时胜率不应为 NaN")
	}
	expectedWinRate := float64(wins) / float64(len(result.Record.Closed))
	if math.Abs(result.WinRate.Float64()-expectedWinRate) > 1e-12 {
		t.Fatalf("胜率 %s 应为 %d/%d", result.WinRate, wins, len(result.Record.Closed))
	}
	if result.WinRate.Float64() < -1e-12 || result.WinRate.Float64() > 1+1e-12 {
		t.Fatalf("胜率超出 [0,1]：%s", result.WinRate)
	}
	if result.ReturnOverMDD.IsNaN() || math.IsInf(result.ReturnOverMDD.Float64(), 0) {
		t.Fatalf("收益回撤比应为有限值：%s", result.ReturnOverMDD)
	}
	if result.VersusBuyHold.IsNaN() || math.IsInf(result.VersusBuyHold.Float64(), 0) {
		t.Fatalf("相对持有基准应为有限值：%s", result.VersusBuyHold)
	}
	buyHold := series.Bar(series.Len() - 1).Close.Div(series.Bar(0).Close)
	denominator := buyHold.Sub(one).Abs()
	if denominator.IsZero() {
		if !result.VersusBuyHold.Equal(one) {
			t.Fatalf("持有基准收益为零时相对表现应为 1：%s", result.VersusBuyHold)
		}
	} else {
		expectedVersus := result.NetReturn.Sub(buyHold).Div(denominator).Add(one)
		if !approxEqual(result.VersusBuyHold, expectedVersus, 1e-9) {
			t.Fatalf("相对持有基准 %s 应为 %s", result.VersusBuyHold, expectedVersus)
		}
	}

	repeated, err := quickstart.Run(series)
	if err != nil {
		t.Fatal(err)
	}
	if !repeated.NetReturn.Equal(result.NetReturn) || !repeated.WinRate.Equal(result.WinRate) ||
		!repeated.ReturnOverMDD.Equal(result.ReturnOverMDD) || !repeated.VersusBuyHold.Equal(result.VersusBuyHold) {
		t.Fatal("重复运行的绩效指标不一致")
	}
	if repeated.Strategy.Name != result.Strategy.Name || repeated.Strategy.Unstable != result.Strategy.Unstable {
		t.Fatal("重复运行的策略元数据不一致")
	}
	if len(repeated.Record.Closed) != len(result.Record.Closed) {
		t.Fatal("重复运行的平仓数量不一致")
	}
	for i := range result.Record.Closed {
		a, b := result.Record.Closed[i], repeated.Record.Closed[i]
		if a.Entry.Index != b.Entry.Index || a.Exit.Index != b.Exit.Index ||
			!a.Entry.Price.Equal(b.Entry.Price) || !a.Exit.Price.Equal(b.Exit.Price) || !a.Profit().Equal(b.Profit()) {
			t.Fatalf("重复运行第 %d 笔交易不一致：%+v vs %+v", i, a, b)
		}
	}
}

func TestQuickstartWarmupAndInvalidInputs(t *testing.T) {
	if _, err := quickstart.Run(nil); err == nil {
		t.Fatal("空行情应被拒绝")
	}
	empty, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := quickstart.Run(empty); err == nil {
		t.Fatal("空序列应被拒绝")
	}

	short := syntheticSeries(t, 60)
	length := short.Len()
	result, err := quickstart.Run(short)
	if err != nil {
		t.Fatal(err)
	}
	if short.Len() != length || result.Series != short {
		t.Fatal("运行不应修改或替换输入行情")
	}
	if len(result.Record.Closed) != 0 || result.Record.Open != nil || len(result.Record.Lots) != 0 {
		t.Fatalf("未完成长均线预热时不应交易：%+v", result.Record)
	}
	one := short.Bar(0).Close.FromFloat(1)
	if !result.NetReturn.Equal(one) {
		t.Fatalf("无交易时净收益应为 1：%s", result.NetReturn)
	}
	if !result.WinRate.IsNaN() {
		t.Fatalf("无平仓交易时胜率应为 NaN：%s", result.WinRate)
	}
}
