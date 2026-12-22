package ta_test

import (
	"strings"
	"testing"

	"github.com/biuware/ta4go"
)

func TestNamedAssetRegistryExpansion(t *testing.T) {
	registry := ta.DefaultNamedAssetRegistry()
	descriptor, err := registry.NamedToDescriptor(ta.NamedAssetRule, "CrossedUp(SMA(7),EMA(RSI(14),5))")
	if err != nil {
		t.Fatal("展开嵌套规则失败", err)
	}
	if descriptor.GetType() != "CrossedUpIndicatorRule" || len(descriptor.GetComponents()) != 2 || descriptor.GetComponents()[0].GetType() != "SMAIndicator" || descriptor.GetComponents()[1].GetType() != "EMAIndicator" || descriptor.GetComponents()[1].GetComponents()[0].GetType() != "RSIIndicator" {
		t.Fatal("嵌套规则结构不符")
	}

	strategy, err := registry.NamedToDescriptor(ta.NamedAssetStrategy, "SMA(7,21)")
	if err != nil || strategy.GetType() != "BaseStrategy" || len(strategy.GetComponents()) != 2 {
		t.Fatal("策略宏展开失败", err)
	}
	if _, err := registry.NamedToDescriptor(ta.NamedAssetIndicator, "SMA(7,21)"); err == nil || !strings.Contains(err.Error(), "indicator.args[0]") {
		t.Fatalf("指标位置错误信息不符：%v", err)
	}
	crossDown, err := registry.NamedToDescriptor(ta.NamedAssetRule, "SmaCrossDown(7,21)")
	if err != nil || crossDown.GetComponents()[0].GetParameters()["barCount"] != 7 {
		t.Fatal("SmaCrossDown 顺序错误", err)
	}
	if expression, ok := registry.NamedToExpression(ta.NamedAssetRule, crossDown); !ok || expression != "SmaCrossDown(7,21)" {
		t.Fatalf("SmaCrossDown 压缩表达式为 %s", expression)
	}

	builder := ta.NewNamedAssetRegistryBuilder()
	if err := builder.RegisterIndicator("FastCloseSma", []string{"barCount"}, func(args *ta.NamedArguments) *ta.ComponentDescriptor {
		args.RequireCount(1)
		return ta.NewComponentDescriptorBuilder().WithType("SMAIndicator").WithParameters(map[string]any{"barCount": args.PositiveInt(0)}).AddComponent(ta.ComponentDescriptorTypeOnly("ClosePriceIndicator")).Build()
	}); err != nil {
		t.Fatal("注册自定义指标失败", err)
	}
	custom := builder.Build()
	customDescriptor, err := custom.NamedToDescriptor(ta.NamedAssetIndicator, "FastCloseSma(5)")
	if err != nil || customDescriptor.GetParameters()["barCount"] != 5 {
		t.Fatal("自定义别名展开失败", err)
	}

	stringBuilder := ta.NewNamedAssetRegistryBuilder()
	if err := stringBuilder.RegisterAnalysisCriterion("WindowedScore", []string{"label", "mode"}, func(args *ta.NamedArguments) *ta.ComponentDescriptor {
		args.RequireCount(2)
		return ta.NewComponentDescriptorBuilder().WithType("WindowedScoreCriterion").WithParameters(map[string]any{"mode": args.StringValue(1), "label": args.StringValue(0)}).Build()
	}); err != nil {
		t.Fatal("注册自定义绩效失败", err)
	}
	stringsRegistry := stringBuilder.Build()
	stringDescriptor, err := stringsRegistry.NamedToDescriptor(ta.NamedAssetAnalysisCriterion, `WindowedScore("a,b",LONG)`)
	if err != nil {
		t.Fatal("解析带引号别名参数失败", err)
	}
	params := stringDescriptor.GetParameters()
	if params["label"] != "a,b" || params["mode"] != "LONG" {
		t.Fatalf("自定义字符串参数错误：%v", params)
	}

	drawdown, _ := registry.NamedToDescriptor(ta.NamedAssetAnalysisCriterion, "MaximumDrawdown")
	if drawdown.GetType() != "org.ta4j.core.criteria.drawdown.MaximumDrawdownCriterion" {
		t.Fatal("回撤指标类型错误")
	}
	for _, input := range []string{"SMA(+7)", "SMA(07)", "SMA(2147483648)"} {
		if _, err := registry.NamedToDescriptor(ta.NamedAssetIndicator, input); err == nil || !strings.Contains(err.Error(), "indicator.args[0]") {
			t.Fatalf("%s 的错误不符合预期：%v", input, err)
		}
	}
	invalid := ta.NewComponentDescriptorBuilder().WithType("SMAIndicator").WithParameters(map[string]any{"barCount": "invalid"}).AddComponent(ta.ComponentDescriptorTypeOnly("ClosePriceIndicator")).Build()
	if _, ok := registry.NamedToExpression(ta.NamedAssetIndicator, invalid); ok {
		t.Fatal("不可解析的 barCount 被错误压缩")
	}
	for input, want := range map[string]string{"Over(ClosePrice,1e309)": "", "StopLoss(1e309%)": "", "Over(ClosePrice,1e1025)": "1E+1025", "StopLoss(1e-1025%)": "1E-1025"} {
		d, err := registry.NamedToDescriptor(ta.NamedAssetRule, input)
		if err != nil {
			t.Fatalf("%s 展开失败：%v", input, err)
		}
		var actual any
		if strings.HasPrefix(input, "Over") {
			actual = d.GetComponents()[1].GetParameters()["value"]
		} else {
			actual = d.GetParameters()["lossPercentage"]
		}
		if want != "" && actual != want {
			t.Fatalf("%s 数字规范化为 %v，预期 %s", input, actual, want)
		}
		if want == "" && (actual == nil || actual == "") {
			t.Fatalf("%s 未保留大数", input)
		}
	}
	if _, err := registry.NamedToDescriptor(ta.NamedAssetRule, "StopLoss(1e9223372036854775807)"); err == nil || !strings.Contains(err.Error(), "rule.args[0]") {
		t.Fatalf("指数溢出错误不符：%v", err)
	}
	entries, err := registry.SplitTopLevel(`NetProfit,ReturnOverMaxDrawdown(MaximumDrawdown),Custom("a,b",SMA(7,21))`)
	if err != nil || len(entries) != 3 || entries[2] != `Custom("a,b",SMA(7,21))` {
		t.Fatalf("顶层切分错误：%v %v", entries, err)
	}
	duplicate := ta.NewNamedAssetRegistryBuilder()
	_ = duplicate.RegisterAnalysisCriterion("Score", nil, func(*ta.NamedArguments) *ta.ComponentDescriptor { return ta.ComponentDescriptorTypeOnly("First") })
	if err := duplicate.RegisterAnalysisCriterion("Score", nil, func(*ta.NamedArguments) *ta.ComponentDescriptor { return ta.ComponentDescriptorTypeOnly("Second") }); err == nil || !strings.Contains(err.Error(), "Score") {
		t.Fatalf("重复别名未拒绝：%v", err)
	}
}

func TestNamedStrategyLabelAndSerialization(t *testing.T) {
	series, _ := reference(t, "reference", 41)
	label, err := ta.BuildNamedStrategyLabel("ThresholdStrategy", "14", "0.5")
	if err != nil || label != "ThresholdStrategy_14_0.5" {
		t.Fatalf("构造标签为 %s，错误 %v", label, err)
	}
	if _, err := ta.BuildNamedStrategyLabel("Bad_Name"); err == nil {
		t.Fatal("带下划线的类名未被拒绝")
	}
	if tokens, err := ta.SplitNamedStrategyLabel(label); err != nil || len(tokens) != 3 || tokens[1] != "14" {
		t.Fatal("标签切分错误", tokens, err)
	}
	var received []string
	if err := ta.RegisterNamedStrategyImplementation("ThresholdStrategy", func(series *ta.Series, parameters []string) (ta.Strategy, error) {
		received = append([]string(nil), parameters...)
		return ta.Strategy{Name: label, Unstable: 14}, nil
	}); err != nil {
		t.Fatal("注册命名策略失败", err)
	}
	defer ta.UnregisterNamedStrategyImplementation("ThresholdStrategy")
	strategy, err := ta.NamedStrategyFromLabel(series, label)
	if err != nil || strategy.Name != label || len(received) != 2 {
		t.Fatal("从标签重建命名策略失败", err, received)
	}
	descriptor := ta.NamedStrategyDescriptor(strategy)
	jsonText, _ := ta.ComponentSerializationToJSON(descriptor)
	if jsonText != `{"type":"NamedStrategy","label":"ThresholdStrategy_14_0.5"}` {
		t.Fatalf("命名策略描述符为 %s", jsonText)
	}
	// 让描述符工厂路径完整运行一次。
	rebuilt, err := ta.StrategySerializationFromDescriptor(series, descriptor)
	if err != nil || rebuilt.Name != label {
		t.Fatal("从描述符重建命名策略失败", err)
	}
}
