package doc

import (
	"encoding/json"

	"github.com/biuware/ta4go"
)

// SerializationExamples 保存生成的指标、组合规则和策略序列化 JSON。
type SerializationExamples struct {
	Indicator string
	Rule      string
	Strategy  string
}

// GenerateSerializationExamples 在给定行情上生成三段序列化示例。
// 组合规则在 Go 中没有可枚举的闭包描述符，这里手工构建等价的结构化描述符。
func GenerateSerializationExamples(series *ta.Series) (SerializationExamples, error) {
	closePrice := series.Close()
	rsi := closePrice.RSI(14)
	indicatorJSON, err := ta.IndicatorSerializationToJSON(rsi)
	if err != nil {
		return SerializationExamples{}, err
	}

	constant := func(value string) *ta.ComponentDescriptor {
		return ta.NewComponentDescriptorBuilder().WithType("ConstantIndicator").
			WithOrderedParameters([]ta.ComponentParameter{{Key: "value", Value: value}}).Build()
	}
	over := ta.NewComponentDescriptorBuilder().WithType("OverIndicatorRule").WithLabel("rule1").
		AddComponent(rsi.SerializationDescriptor()).AddComponent(constant("50")).Build()
	under := ta.NewComponentDescriptorBuilder().WithType("UnderIndicatorRule").WithLabel("rule2").
		AddComponent(rsi.SerializationDescriptor()).AddComponent(constant("80")).Build()
	andLabel := "AndRule(OverIndicatorRule,UnderIndicatorRule)"
	andRule := ta.NewComponentDescriptorBuilder().WithType("AndRule").WithLabel(andLabel).
		WithOrderedParameters([]ta.ComponentParameter{{Key: "__customName", Value: andLabel}}).
		AddComponent(over).AddComponent(under).Build()
	ruleJSON, err := ta.RuleSerializationToJSONWithDescriptor(nil, andRule)
	if err != nil {
		return SerializationExamples{}, err
	}

	fast := closePrice.EMA(12)
	slow := closePrice.EMA(26)
	entry := ta.NewComponentDescriptorBuilder().WithType("CrossedUpIndicatorRule").WithLabel("entry").
		AddComponent(fast.SerializationDescriptor()).AddComponent(slow.SerializationDescriptor()).Build()
	exit := ta.NewComponentDescriptorBuilder().WithType("CrossedDownIndicatorRule").WithLabel("exit").
		AddComponent(fast.SerializationDescriptor()).AddComponent(slow.SerializationDescriptor()).Build()
	strategyDescriptor := ta.NewComponentDescriptorBuilder().WithType("BaseStrategy").WithLabel("EMA Crossover").
		WithOrderedParameters([]ta.ComponentParameter{{Key: "unstableBars", Value: json.Number("0")}}).
		AddComponent(entry).AddComponent(exit).Build()
	strategy, err := ta.StrategySerializationFromDescriptor(series, strategyDescriptor)
	if err != nil {
		return SerializationExamples{}, err
	}
	strategyJSON, err := ta.StrategySerializationToJSON(strategy)
	if err != nil {
		return SerializationExamples{}, err
	}
	return SerializationExamples{Indicator: indicatorJSON, Rule: ruleJSON, Strategy: strategyJSON}, nil
}
