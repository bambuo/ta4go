package backtesting_test

import (
	"strings"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/backtesting"
)

func TestKalmanSMACrossRangeStrategies(t *testing.T) {
	series := swingSeries(120, 1)
	strategies, err := backtesting.BuildKalmanSMAStrategies(series)
	if err != nil {
		t.Fatal(err)
	}
	periods := 0
	for short := 3; short <= 200; short += 3 {
		periods++
	}
	wantCount := periods * (periods - 1) / 2
	if len(strategies) != wantCount {
		t.Fatalf("策略数量为 %d，应由 %d 个周期组合得到 %d", len(strategies), periods, wantCount)
	}
	names := make(map[string]struct{}, len(strategies))
	for i, strategy := range strategies {
		if strategy.Name == "" || !strings.HasPrefix(strategy.Name, "Sma(") ||
			!strings.Contains(strategy.Name, ") CrossOver Sma(") || !strings.HasSuffix(strategy.Name, ")") {
			t.Errorf("第 %d 个策略名称格式无效：%q", i, strategy.Name)
		}
		if _, exists := names[strategy.Name]; exists {
			t.Errorf("策略名称重复：%s", strategy.Name)
		}
		names[strategy.Name] = struct{}{}
		if strategy.Entry == nil || strategy.Exit == nil {
			t.Errorf("第 %d 个策略缺少入场或出场规则", i)
		}
	}
	if strategies[0].Name != "Sma(3) CrossOver Sma(6)" ||
		strategies[len(strategies)-1].Name != "Sma(195) CrossOver Sma(198)" {
		t.Errorf("首尾策略名称为 %s 与 %s", strategies[0].Name, strategies[len(strategies)-1].Name)
	}

	result, err := backtesting.ExecuteKalmanSMAStrategies(series, strategies[:2])
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Statements) != 2 || len(result.Failures) != 0 {
		t.Fatalf("批量执行结果为 %d 条报表和 %d 个失败", len(result.Statements), len(result.Failures))
	}
	if result.Series != series {
		t.Error("批量执行结果应保留输入行情")
	}
	for i, statement := range result.Statements {
		if statement.Strategy.Name != strategies[i].Name {
			t.Errorf("第 %d 条报表策略名称 %q 应为 %q", i, statement.Strategy.Name, strategies[i].Name)
		}
		if len(statement.Record.Closed) != statement.Record.PositionCount() {
			t.Errorf("第 %d 条报表持仓计数不一致", i)
		}
		checkClosedPositions(t, "Kalman 策略", statement.Record, series)
	}

	empty, err := backtesting.ExecuteKalmanSMAStrategies(series, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty.Statements) != 0 || len(empty.Failures) != 0 || empty.Series != series {
		t.Errorf("空策略集合应返回空报表，实际 %d 条报表", len(empty.Statements))
	}
	if _, err := backtesting.BuildKalmanSMAStrategies(nil); err == nil {
		t.Error("nil 行情应返回错误")
	}
	emptySeries, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backtesting.BuildKalmanSMAStrategies(emptySeries); err == nil {
		t.Error("空行情应返回错误")
	}
	if _, err := backtesting.ExecuteKalmanSMAStrategies(nil, strategies[:1]); err == nil {
		t.Error("nil 行情执行应返回错误")
	}
	if _, err := backtesting.ExecuteKalmanSMAStrategies(emptySeries, strategies[:1]); err == nil {
		t.Error("空行情执行应返回错误")
	}
}
