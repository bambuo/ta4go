package ta_test

import (
	"encoding/json"
	"testing"

	"github.com/biuware/ta4go"
)

func mustParseDescriptor(t *testing.T, input string) *ta.ComponentDescriptor {
	t.Helper()
	descriptor, err := ta.ComponentSerializationParse(input)
	if err != nil {
		t.Fatal("解析组件描述符失败", err)
	}
	return descriptor
}

func TestComponentSerializationDescriptor(t *testing.T) {
	if descriptor := mustParseDescriptor(t, "Entry"); descriptor == nil || descriptor.GetLabel() != "Entry" || descriptor.HasType() {
		t.Fatal("普通文本未解析为标签")
	}
	if descriptor := mustParseDescriptor(t, "trueStrength"); descriptor.GetLabel() != "trueStrength" {
		t.Fatal("以关键字前缀开头的普通文本标签错误")
	}
	for _, input := range []string{"", "   ", "null"} {
		if descriptor := mustParseDescriptor(t, input); descriptor != nil {
			t.Fatalf("%q 应解析为空描述符", input)
		}
	}
	for _, input := range []string{"{invalid json syntax}", `{"type":"Test"`, `{"rules":[{"type":"Test"}`, "123", "true", `{"rules":[123,true]}`, `{"rules":[{"label":"Entry"},123]}`} {
		if _, err := ta.ComponentSerializationParse(input); err == nil {
			t.Fatalf("无效负载 %s 未被拒绝", input)
		}
	}

	label := "Entry: \"quoted\" & <special> chars"
	descriptor := ta.NewComponentDescriptorBuilder().WithLabel(label).Build()
	jsonText, err := ta.ComponentSerializationToJSON(descriptor)
	if err != nil {
		t.Fatal("序列化标签失败", err)
	}
	wantJSON := `{"label":"Entry: \"quoted\" \u0026 \u003cspecial\u003e chars"}`
	if jsonText != wantJSON {
		t.Fatalf("特殊字符 JSON 为 %s，预期 %s", jsonText, wantJSON)
	}
	if parsed := mustParseDescriptor(t, jsonText); !parsed.Equal(descriptor) {
		t.Fatal("特殊字符标签往返不一致")
	}

	indicator := ta.NewComponentDescriptorBuilder().WithType("SMAIndicator").WithLabel("ignored").
		WithOrderedParameters([]ta.ComponentParameter{{Key: "barCount", Value: 2}}).
		AddComponent(ta.ComponentDescriptorTypeOnly("ClosePriceIndicator")).Build()
	indicatorJSON, _ := ta.ComponentSerializationToJSON(indicator)
	if want := `{"type":"SMAIndicator","parameters":{"barCount":2},"components":[{"type":"ClosePriceIndicator"}]}`; indicatorJSON != want {
		t.Fatalf("指标 JSON 为 %s，预期 %s", indicatorJSON, want)
	}

	strategy := ta.NewComponentDescriptorBuilder().WithType("BaseStrategy").WithLabel("Test").
		WithOrderedParameters([]ta.ComponentParameter{{Key: "unstableBars", Value: 1}}).
		AddComponent(ta.ComponentDescriptorTypeOnly("AndRule")).AddComponent(ta.ComponentDescriptorTypeOnly("FixedRule")).Build()
	strategyJSON, _ := ta.ComponentSerializationToJSON(strategy)
	if want := `{"type":"BaseStrategy","label":"Test","parameters":{"unstableBars":1},"rules":[{"type":"AndRule"},{"type":"FixedRule"}]}`; strategyJSON != want {
		t.Fatalf("策略 JSON 为 %s，预期 %s", strategyJSON, want)
	}

	nestedJSON := `{"type":"AndRule","components":[null,{"type":"OrRule","components":[{"label":"Nested"},null]}]}`
	nested := mustParseDescriptor(t, nestedJSON)
	if len(nested.GetComponents()) != 2 || nested.GetComponents()[0] != nil || len(nested.GetComponents()[1].GetComponents()) != 2 || nested.GetComponents()[1].GetComponents()[1] != nil {
		t.Fatal("嵌套 null 组件未保留")
	}
	round, _ := ta.ComponentSerializationToJSON(nested)
	if round != nestedJSON {
		t.Fatalf("嵌套往返 JSON 为 %s，预期 %s", round, nestedJSON)
	}

	mixed := mustParseDescriptor(t, `{"type":"BaseStrategy","label":"Test","components":[{"label":"wrong"}],"rules":[{"type":"SerializableRule","label":"entry"},{"type":"SerializableRule","label":"exit"}]}`)
	if len(mixed.GetComponents()) != 2 || mixed.GetComponents()[0].GetLabel() != "entry" {
		t.Fatal("策略混合负载未优先选择 rules")
	}
	indicatorMixed := mustParseDescriptor(t, `{"type":"SMAIndicator","rules":[{"label":"wrong"}],"components":[{"type":"ClosePriceIndicator"}]}`)
	if len(indicatorMixed.GetComponents()) != 1 || indicatorMixed.GetComponents()[0].GetType() != "ClosePriceIndicator" {
		t.Fatal("指标混合负载未优先选择 components")
	}
	legacy := mustParseDescriptor(t, `{"type":"AndRule","children":[{"label":"A"}],"baseIndicators":[{"label":"B"}]}`)
	if len(legacy.GetComponents()) != 1 || legacy.GetComponents()[0].GetLabel() != "A" {
		t.Fatal("旧字段优先级错误")
	}

	parameterJSON := `{"type":"X","parameters":{"z":1.20,"a":true,"m":{"b":"<x>","a":null}}}`
	withParameters := mustParseDescriptor(t, parameterJSON)
	if order := withParameters.ParameterOrder(); len(order) != 3 || order[0] != "z" || order[1] != "a" || order[2] != "m" {
		t.Fatalf("参数顺序未保留：%v", order)
	}
	if value, ok := withParameters.ParameterValue("z"); !ok || value != json.Number("1.20") {
		t.Fatalf("数字参数未保留原始词法：%#v", value)
	}
}

func TestISODurationSerialization(t *testing.T) {
	for text, expected := range map[string]string{"PT0S": "PT0S", "PT1H30M": "PT1H30M", "PT1.250S": "PT1.25S", "P2DT3H4M5.001S": "P2DT3H4M5.001S", "-PT2M": "-PT2M"} {
		duration, err := ta.ParseISODuration(text)
		if err != nil {
			t.Fatal("解析时长失败", text, err)
		}
		if got := ta.FormatISODuration(duration); got != expected {
			t.Errorf("时长 %s 输出为 %s，预期 %s", text, got, expected)
		}
	}
}
