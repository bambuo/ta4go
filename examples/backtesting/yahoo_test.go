package backtesting_test

import (
	"path/filepath"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/backtesting"
	"github.com/biuware/ta4go/examples/datasources"
)

func TestYahooFinanceBacktestBehavior(t *testing.T) {
	resource := filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources", "Coinbase-ETH-USD-PT1D-20160517_20251028.json")
	series, err := datasources.LoadJSONSeriesFromFile(resource)
	if err != nil || series == nil {
		t.Fatalf("加载 ETH 日线失败：%v", err)
	}
	if series.Len() == 0 {
		t.Fatal("ETH 日线行情为空")
	}
	result, err := backtesting.RunYahooFinanceBacktest(series)
	if err != nil {
		t.Fatal(err)
	}
	again, err := backtesting.RunYahooFinanceBacktest(series)
	if err != nil {
		t.Fatal(err)
	}

	if result.Series != series {
		t.Error("回测结果应保留输入行情")
	}
	if result.Strategy.Name == "" {
		t.Error("回测策略缺少名称")
	}
	checkClosedPositions(t, "Yahoo 回测", result.Record, series)
	if result.Record.Open != nil {
		t.Error("行情结束时应没有未平仓记录")
	}
	minPrice, maxPrice := series.Bar(0).Low.Float64(), series.Bar(0).High.Float64()
	for i := 1; i < series.Len(); i++ {
		minPrice = min(minPrice, series.Bar(i).Low.Float64())
		maxPrice = max(maxPrice, series.Bar(i).High.Float64())
	}
	for i, position := range result.Record.Closed {
		if position.Entry.Side != ta.Buy || position.Exit.Side != ta.Sell {
			t.Errorf("第 %d 笔持仓应由买开卖平组成，实际 %d/%d", i, position.Entry.Side, position.Exit.Side)
		}
		if position.Entry.Price.Float64() < minPrice || position.Entry.Price.Float64() > maxPrice ||
			position.Exit.Price.Float64() < minPrice || position.Exit.Price.Float64() > maxPrice {
			t.Errorf("第 %d 笔成交价格超出行情价格范围 [%g, %g]", i, minPrice, maxPrice)
		}
	}

	checkMetric(t, "netReturn", result.NetReturn, false)
	checkMetric(t, "winRate", result.WinRate, true)
	checkMetric(t, "returnOverMaxDrawdown", result.ReturnOverMaxDrawdown, false)
	checkMetric(t, "maximumDrawdown", result.MaximumDrawdown, false)
	checkMetric(t, "expectancy", result.Expectancy, false)
	checkMetric(t, "sqn", result.SQN, false)
	checkMetric(t, "versusBuyHold", result.VersusBuyHold, false)
	if result.MaximumDrawdown.Float64() < 0 {
		t.Errorf("最大回撤不应为负：%s", result.MaximumDrawdown)
	}
	if !result.WinRate.IsNaN() && (result.WinRate.Float64() < 0 || result.WinRate.Float64() > 1) {
		t.Errorf("胜率应在 [0,1] 内或为 NaN，实际 %s", result.WinRate)
	}
	if len(result.Record.Closed) == 0 {
		if !nearly(result.NetReturn.Float64(), 1) || !result.MaximumDrawdown.IsZero() {
			t.Errorf("无已平仓交易时应保持中性收益与零回撤，实际 %s/%s",
				result.NetReturn, result.MaximumDrawdown)
		}
	}

	if !sameNumber(result.NetReturn, again.NetReturn) ||
		!sameNumber(result.WinRate, again.WinRate) ||
		!sameNumber(result.ReturnOverMaxDrawdown, again.ReturnOverMaxDrawdown) ||
		!sameNumber(result.MaximumDrawdown, again.MaximumDrawdown) ||
		!sameNumber(result.Expectancy, again.Expectancy) ||
		!sameNumber(result.SQN, again.SQN) ||
		!sameNumber(result.VersusBuyHold, again.VersusBuyHold) {
		t.Error("Yahoo 回测重复运行指标不一致")
	}
	if len(again.Record.Closed) != len(result.Record.Closed) {
		t.Error("Yahoo 回测重复运行成交数量不一致")
	}
	for i := range result.Record.Closed {
		left, right := result.Record.Closed[i], again.Record.Closed[i]
		if left.Entry.Index != right.Entry.Index || left.Exit.Index != right.Exit.Index ||
			!sameNumber(left.Entry.Price, right.Entry.Price) || !sameNumber(left.Exit.Price, right.Exit.Price) ||
			!sameNumber(left.Profit(), right.Profit()) {
			t.Errorf("第 %d 笔 Yahoo 回测成交重复运行不一致", i)
		}
	}

	if _, err := backtesting.RunYahooFinanceBacktest(nil); err == nil {
		t.Error("nil 行情应返回错误")
	}
	empty, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backtesting.RunYahooFinanceBacktest(empty); err == nil {
		t.Error("空行情应返回错误")
	}
}
