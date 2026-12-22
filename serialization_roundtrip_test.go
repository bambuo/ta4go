package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func TestIndicatorRuleStrategyCriterionSerializationRoundTrip(t *testing.T) {
	series, _ := reference(t, "reference", 41)
	closePrice := series.Close()
	jsonText, err := ta.IndicatorSerializationToJSON(closePrice)
	if err != nil || jsonText != `{"type":"ClosePriceIndicator"}` {
		t.Fatalf("收盘价 JSON = %s，错误 %v", jsonText, err)
	}
	sma := closePrice.SMA(3)
	smaJSON, err := ta.IndicatorSerializationToJSON(sma)
	if err != nil {
		t.Fatal("序列化 SMA 失败", err)
	}
	wantSMA := `{"type":"SMAIndicator","parameters":{"barCount":3},"components":[{"type":"ClosePriceIndicator"}]}`
	if smaJSON != wantSMA {
		t.Fatalf("SMA JSON 为 %s，预期 %s", smaJSON, wantSMA)
	}
	rebuilt, err := ta.IndicatorSerializationFromJSON(series, smaJSON)
	if err != nil {
		t.Fatal("重建 SMA 失败", err)
	}
	for i := range series.Len() {
		if !sma.Value(i).Equal(rebuilt.Value(i)) {
			t.Fatalf("第 %d 根 SMA 不相等：%s / %s", i, sma.Value(i), rebuilt.Value(i))
		}
	}
	if expression, err := ta.IndicatorSerializationToExpression(rebuilt); err != nil || expression != "SMA(3)" {
		t.Fatalf("SMA 表达式为 %s，错误 %v", expression, err)
	}
	expressionBuilt, err := ta.IndicatorSerializationFromExpression(series, "EMA(RSI(ClosePrice,14),5)")
	if err != nil {
		t.Fatal("从表达式重建嵌套指标失败", err)
	}
	if expressionBuilt.Series() != series {
		t.Fatal("重建指标未绑定目标序列")
	}

	constant := series.Constant(num.Int(42))
	constantJSON, _ := ta.IndicatorSerializationToJSON(constant)
	constantRebuilt, err := ta.IndicatorSerializationFromJSON(series, constantJSON)
	if err != nil || !constantRebuilt.Value(0).Equal(num.Int(42)) {
		t.Fatalf("常量指标往返失败：%s %v", constantJSON, err)
	}

	ruleJSON := `{"type":"CrossedUpIndicatorRule","components":[{"type":"SMAIndicator","parameters":{"barCount":3},"components":[{"type":"ClosePriceIndicator"}]},{"type":"SMAIndicator","parameters":{"barCount":5},"components":[{"type":"ClosePriceIndicator"}]}]}`
	rule, err := ta.RuleSerializationFromJSON(series, ruleJSON)
	if err != nil {
		t.Fatal("重建规则失败", err)
	}
	expectedRule := closePrice.SMA(3).CrossedUp(closePrice.SMA(5))
	for i := range series.Len() {
		if rule(i) != expectedRule(i) {
			t.Fatalf("第 %d 根规则结果不一致", i)
		}
	}
	if expression, err := ta.RuleSerializationToExpressionWithDescriptor(mustParseDescriptor(t, ruleJSON), ta.DefaultNamedAssetRegistry()); err != nil || expression != "SmaCrossUp(3,5)" {
		t.Fatalf("规则表达式为 %s，错误 %v", expression, err)
	}

	strategy, err := ta.StrategySerializationFromExpression(series, "SMA(7,21)")
	if err != nil {
		t.Fatal("从表达式重建策略失败", err)
	}
	canonical, err := ta.StrategySerializationToJSON(strategy)
	if err != nil {
		t.Fatal("序列化策略失败", err)
	}
	wantStrategy := `{"type":"BaseStrategy","label":"SMA(7,21)","parameters":{"unstableBars":21},"rules":[{"type":"CrossedUpIndicatorRule","label":"entry","components":[{"type":"SMAIndicator","parameters":{"barCount":7},"components":[{"type":"ClosePriceIndicator"}]},{"type":"SMAIndicator","parameters":{"barCount":21},"components":[{"type":"ClosePriceIndicator"}]}]},{"type":"CrossedDownIndicatorRule","label":"exit","components":[{"type":"SMAIndicator","parameters":{"barCount":7},"components":[{"type":"ClosePriceIndicator"}]},{"type":"SMAIndicator","parameters":{"barCount":21},"components":[{"type":"ClosePriceIndicator"}]}]}]}`
	if canonical != wantStrategy {
		t.Fatalf("策略 JSON 为 %s，预期 %s", canonical, wantStrategy)
	}
	strategyRebuilt, err := ta.StrategySerializationFromJSON(series, canonical)
	if err != nil {
		t.Fatal("从规范 JSON 重建策略失败", err)
	}
	for i := range series.Len() {
		if strategy.ShouldOperate(i, ta.Record{}) != strategyRebuilt.ShouldOperate(i, ta.Record{}) {
			t.Fatalf("第 %d 根策略信号不一致", i)
		}
	}
	compact, err := ta.StrategySerializationToCompactJSON(strategy)
	if err != nil || compact != `{"version":2,"strategy":"SMA(7,21)"}` {
		t.Fatalf("紧凑策略 JSON = %s，错误 %v", compact, err)
	}
	fromCompact, err := ta.StrategySerializationFromJSON(series, compact)
	if err != nil {
		t.Fatal("从紧凑 JSON 重建策略失败", err)
	}
	for i := range series.Len() {
		if strategy.ShouldOperate(i, ta.Record{}) != fromCompact.ShouldOperate(i, ta.Record{}) {
			t.Fatalf("紧凑 JSON 第 %d 根信号不一致", i)
		}
	}

	criterion, err := ta.CriterionSerializationFromExpression("NetReturn")
	if err != nil {
		t.Fatal("从表达式重建绩效失败", err)
	}
	if criterion == nil {
		t.Fatal("绩效指标为空")
	}
}

func TestSerializationErrorsAndCustomFactories(t *testing.T) {
	series, _ := reference(t, "reference", 41)
	customOpaque := series.Map(0, func(i int, bar ta.Bar) num.Num { return bar.Close.Add(num.Int(int64(i))) })
	if _, err := ta.IndicatorSerializationToJSON(customOpaque); err == nil {
		t.Fatal("缺少描述符的指标未被拒绝")
	}
	if _, err := ta.IndicatorSerializationToJSON(series.Constant(num.NaN())); err == nil {
		t.Fatal("非有限指标参数未被拒绝")
	}
	if _, err := ta.IndicatorSerializationFromJSON(series, "{bad"); err == nil {
		t.Fatal("无效 JSON 未被拒绝")
	}
	if err := ta.RegisterIndicatorSerializationFactory("CustomClose", func(series *ta.Series, descriptor *ta.ComponentDescriptor) (ta.Indicator, error) {
		return series.Close(), nil
	}); err != nil {
		t.Fatal("注册自定义指标工厂失败", err)
	}
	custom, err := ta.IndicatorSerializationFromJSON(series, `{"type":"CustomClose"}`)
	if err != nil || !custom.Value(3).Equal(series.Close().Value(3)) {
		t.Fatal("自定义指标工厂重建失败", err)
	}
	if _, err := ta.CriterionSerializationFromDescriptor(ta.ComponentDescriptorTypeOnly("UnknownCriterion")); err == nil {
		t.Fatal("未知绩效类型未被拒绝")
	}
}
