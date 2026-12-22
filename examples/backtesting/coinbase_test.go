package backtesting_test

import (
	"path/filepath"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/backtesting"
	"github.com/biuware/ta4go/examples/datasources"
)

func TestCoinbaseBacktestBehavior(t *testing.T) {
	resource := filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources", "Coinbase-ETH-USD-PT5M-20260721_20260723.json")
	series, err := datasources.LoadJSONSeriesFromFile(resource)
	if err != nil || series == nil {
		t.Fatalf("加载 Coinbase 行情失败：%v", err)
	}
	if series.Len() == 0 {
		t.Fatal("Coinbase 行情为空")
	}
	result, err := backtesting.RunCoinbaseBacktest(series)
	if err != nil {
		t.Fatal(err)
	}
	again, err := backtesting.RunCoinbaseBacktest(series)
	if err != nil {
		t.Fatal(err)
	}

	if result.Series != series {
		t.Error("回测结果应保留输入行情")
	}
	if result.RiskManagedStrategy.Name == "" || result.SimpleStrategy.Name == "" {
		t.Error("回测结果缺少策略名称")
	}
	if result.RiskManagedStrategy.Name == result.SimpleStrategy.Name {
		t.Errorf("风险管理与简化策略名称不应相同：%s", result.RiskManagedStrategy.Name)
	}
	checkClosedPositions(t, "风险策略", result.RiskManagedRecord, series)
	checkClosedPositions(t, "简化策略", result.SimpleRecord, series)
	if result.RiskManagedRecord.Open != nil || result.SimpleRecord.Open != nil {
		t.Error("行情结束时应没有未平仓记录")
	}

	checkMetric(t, "grossReturn", result.GrossReturn, false)
	checkMetric(t, "grossProfitLoss", result.GrossProfitLoss, false)
	checkMetric(t, "netReturn", result.NetReturn, false)
	checkMetric(t, "netProfitLoss", result.NetProfitLoss, false)
	checkMetric(t, "transactionCosts", result.TransactionCosts, false)
	checkMetric(t, "averageProfit", result.AverageProfit, false)
	checkMetric(t, "averageLoss", result.AverageLoss, false)
	checkMetric(t, "maxConsecutiveProfit", result.MaxConsecutiveProfit, false)
	checkMetric(t, "maxConsecutiveLoss", result.MaxConsecutiveLoss, false)
	checkMetric(t, "var95", result.ValueAtRisk95, false)
	checkMetric(t, "simpleNetReturn", result.SimpleNetReturn, false)
	checkMetric(t, "strategyNetReturn", result.StrategyNetReturn, false)
	checkMetric(t, "netReturnDifference", result.NetReturnDifference, false)

	if !result.NetReturnDifference.Equal(result.StrategyNetReturn.Sub(result.SimpleNetReturn)) {
		t.Errorf("净收益差异 %s 应等于策略净收益与简化净收益之差", result.NetReturnDifference)
	}
	if !result.NetReturn.Equal(result.StrategyNetReturn) {
		t.Errorf("结果 NetReturn %s 应等于策略净收益 %s", result.NetReturn, result.StrategyNetReturn)
	}
	if result.TransactionCosts.Float64() < 0 {
		t.Errorf("线性交易成本不应为负：%s", result.TransactionCosts)
	}
	if len(result.RiskManagedRecord.Closed) == 0 && len(result.SimpleRecord.Closed) == 0 {
		if !nearly(result.GrossReturn.Float64(), 1) || !nearly(result.NetReturn.Float64(), 1) ||
			!nearly(result.SimpleNetReturn.Float64(), 1) || !nearly(result.StrategyNetReturn.Float64(), 1) ||
			!result.GrossProfitLoss.IsZero() || !result.NetProfitLoss.IsZero() || !result.TransactionCosts.IsZero() {
			t.Errorf("无已平仓交易时应保持中性指标：毛收益 %s，净收益 %s，费用 %s",
				result.GrossReturn, result.NetReturn, result.TransactionCosts)
		}
	}

	if !sameNumber(result.GrossReturn, again.GrossReturn) ||
		!sameNumber(result.GrossProfitLoss, again.GrossProfitLoss) ||
		!sameNumber(result.NetReturn, again.NetReturn) ||
		!sameNumber(result.NetProfitLoss, again.NetProfitLoss) ||
		!sameNumber(result.TransactionCosts, again.TransactionCosts) ||
		!sameNumber(result.AverageProfit, again.AverageProfit) ||
		!sameNumber(result.AverageLoss, again.AverageLoss) ||
		!sameNumber(result.MaxConsecutiveProfit, again.MaxConsecutiveProfit) ||
		!sameNumber(result.MaxConsecutiveLoss, again.MaxConsecutiveLoss) ||
		!sameNumber(result.ValueAtRisk95, again.ValueAtRisk95) ||
		!sameNumber(result.SimpleNetReturn, again.SimpleNetReturn) ||
		!sameNumber(result.StrategyNetReturn, again.StrategyNetReturn) ||
		!sameNumber(result.NetReturnDifference, again.NetReturnDifference) {
		t.Error("Coinbase 回测重复运行指标不一致")
	}
	if len(again.RiskManagedRecord.Closed) != len(result.RiskManagedRecord.Closed) ||
		len(again.SimpleRecord.Closed) != len(result.SimpleRecord.Closed) {
		t.Error("Coinbase 回测重复运行成交数量不一致")
	}

	if _, err := backtesting.RunCoinbaseBacktest(nil); err == nil {
		t.Error("nil 行情应返回错误")
	}
	empty, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backtesting.RunCoinbaseBacktest(empty); err == nil {
		t.Error("空行情应返回错误")
	}
}
