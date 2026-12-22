package ta

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
)

// IndicatorSerializationException 是指标序列化或重建失败。
type IndicatorSerializationException struct {
	Message string
	Cause   error
}

func (e *IndicatorSerializationException) Error() string {
	if e.Cause != nil {
		return e.Message + "：" + e.Cause.Error()
	}
	return e.Message
}
func (e *IndicatorSerializationException) Unwrap() error { return e.Cause }

// RuleSerializationException 是规则序列化或重建失败。
type RuleSerializationException struct {
	Message string
	Cause   error
}

func (e *RuleSerializationException) Error() string {
	if e.Cause != nil {
		return e.Message + "：" + e.Cause.Error()
	}
	return e.Message
}
func (e *RuleSerializationException) Unwrap() error { return e.Cause }

// IndicatorSerializationFactory 从同行情序列和描述符重建指标。
type IndicatorSerializationFactory func(series *Series, descriptor *ComponentDescriptor) (Indicator, error)

// RuleSerializationFactory 从同行情序列和描述符重建规则。
type RuleSerializationFactory func(series *Series, descriptor *ComponentDescriptor) (Rule, error)

// StrategySerializationFactory 从同行情序列和描述符重建策略。
type StrategySerializationFactory func(series *Series, descriptor *ComponentDescriptor) (Strategy, error)

// CriterionSerializationFactory 从描述符重建绩效指标函数。
type CriterionSerializationFactory func(descriptor *ComponentDescriptor) (Criterion, error)

var serializationFactories = struct {
	sync.RWMutex
	indicators map[string]IndicatorSerializationFactory
	rules      map[string]RuleSerializationFactory
	strategies map[string]StrategySerializationFactory
	criteria   map[string]CriterionSerializationFactory
}{indicators: map[string]IndicatorSerializationFactory{}, rules: map[string]RuleSerializationFactory{}, strategies: map[string]StrategySerializationFactory{}, criteria: map[string]CriterionSerializationFactory{}}

func init() {
	registerBuiltInSerializationFactories()
}

// RegisterIndicatorSerializationFactory 注册指标组件类型。
func RegisterIndicatorSerializationFactory(typeName string, factory IndicatorSerializationFactory) error {
	if strings.TrimSpace(typeName) == "" || factory == nil {
		return errors.New("指标序列化类型与工厂不能为空")
	}
	serializationFactories.Lock()
	defer serializationFactories.Unlock()
	if _, exists := serializationFactories.indicators[typeName]; exists {
		return fmt.Errorf("指标序列化类型已注册：%s", typeName)
	}
	serializationFactories.indicators[typeName] = factory
	return nil
}

// RegisterRuleSerializationFactory 注册规则组件类型。
func RegisterRuleSerializationFactory(typeName string, factory RuleSerializationFactory) error {
	if strings.TrimSpace(typeName) == "" || factory == nil {
		return errors.New("规则序列化类型与工厂不能为空")
	}
	serializationFactories.Lock()
	defer serializationFactories.Unlock()
	if _, exists := serializationFactories.rules[typeName]; exists {
		return fmt.Errorf("规则序列化类型已注册：%s", typeName)
	}
	serializationFactories.rules[typeName] = factory
	return nil
}

// RegisterStrategySerializationFactory 注册策略组件类型。
func RegisterStrategySerializationFactory(typeName string, factory StrategySerializationFactory) error {
	if strings.TrimSpace(typeName) == "" || factory == nil {
		return errors.New("策略序列化类型与工厂不能为空")
	}
	serializationFactories.Lock()
	defer serializationFactories.Unlock()
	if _, exists := serializationFactories.strategies[typeName]; exists {
		return fmt.Errorf("策略序列化类型已注册：%s", typeName)
	}
	serializationFactories.strategies[typeName] = factory
	return nil
}

// RegisterCriterionSerializationFactory 注册绩效指标组件类型。
func RegisterCriterionSerializationFactory(typeName string, factory CriterionSerializationFactory) error {
	if strings.TrimSpace(typeName) == "" || factory == nil {
		return errors.New("绩效序列化类型与工厂不能为空")
	}
	serializationFactories.Lock()
	defer serializationFactories.Unlock()
	if _, exists := serializationFactories.criteria[typeName]; exists {
		return fmt.Errorf("绩效序列化类型已注册：%s", typeName)
	}
	serializationFactories.criteria[typeName] = factory
	return nil
}

func serializationRequireSeries(series *Series) error {
	if series == nil || series.Len() == 0 {
		return errors.New("序列化重建需要非空行情序列")
	}
	return nil
}

func serializationRequireNoPayload(descriptor *ComponentDescriptor) error {
	if len(descriptor.components) != 0 || len(descriptor.parameters) != 0 {
		return fmt.Errorf("%s 不接受参数或子组件", descriptor.typeName)
	}
	return nil
}

func registerBuiltInSerializationFactories() {
	noPayload := func(typeName string) IndicatorSerializationFactory {
		return func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			if err := serializationRequireNoPayload(descriptor); err != nil {
				return Indicator{}, err
			}
			switch typeName {
			case "ClosePriceIndicator":
				return series.Close(), nil
			case "OpenPriceIndicator":
				return series.Open(), nil
			case "HighPriceIndicator":
				return series.High(), nil
			case "LowPriceIndicator":
				return series.Low(), nil
			case "VolumeIndicator":
				return series.Volume(), nil
			case "AmountIndicator":
				return series.Amount(), nil
			}
			return Indicator{}, errors.New("未知价格指标")
		}
	}
	for _, typeName := range []string{"ClosePriceIndicator", "OpenPriceIndicator", "HighPriceIndicator", "LowPriceIndicator", "AmountIndicator"} {
		serializationFactories.indicators[typeName] = noPayload(typeName)
	}
	serializationFactories.indicators["VolumeIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if len(descriptor.components) != 0 {
			return Indicator{}, errors.New("VolumeIndicator 不接受子组件")
		}
		if len(descriptor.parameters) == 0 {
			return series.Volume(), nil
		}
		barCount, ok := namedIntParameter(descriptor, "barCount")
		if !ok || barCount < 1 {
			return Indicator{}, errors.New("VolumeIndicator 的 barCount 必须为正整数")
		}
		return series.VolumeTotal(barCount), nil
	}
	serializationFactories.indicators["ConstantIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if len(descriptor.components) != 0 || len(descriptor.parameters) != 1 {
			return Indicator{}, errors.New("ConstantIndicator 需要且仅需要 value 参数")
		}
		value, ok := descriptor.parameters["value"]
		if !ok || value == nil {
			return Indicator{}, errors.New("ConstantIndicator 缺少 value")
		}
		prototype := series.Bar(0).Close
		parsed, err := barNumFromString(prototype, valueToString(value))
		if err != nil {
			return Indicator{}, err
		}
		return series.Constant(parsed), nil
	}
	serializationFactories.indicators["LogReturnIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		barCount, ok := namedIntParameter(descriptor, "barCount")
		if !ok || barCount < 1 || len(descriptor.components) != 1 {
			return Indicator{}, errors.New("LogReturnIndicator 需要正的 barCount 与一个基础指标")
		}
		base, err := IndicatorSerializationFromDescriptor(series, descriptor.components[0])
		if err != nil {
			return Indicator{}, err
		}
		return base.LogReturn(barCount), nil
	}
	for _, item := range []struct {
		typeName string
		apply    func(Indicator, int) Indicator
	}{
		{"SMAIndicator", func(indicator Indicator, count int) Indicator { return indicator.SMA(count) }},
		{"EMAIndicator", func(indicator Indicator, count int) Indicator { return indicator.EMA(count) }},
		{"RSIIndicator", func(indicator Indicator, count int) Indicator { return indicator.RSI(count) }},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			barCount, ok := namedIntParameter(descriptor, "barCount")
			if !ok || barCount < 1 || len(descriptor.components) != 1 {
				return Indicator{}, fmt.Errorf("%s 需要正的 barCount 与一个基础指标", item.typeName)
			}
			base, err := IndicatorSerializationFromDescriptor(series, descriptor.components[0])
			if err != nil {
				return Indicator{}, err
			}
			return item.apply(base, barCount), nil
		}
	}
	serializationFactories.rules["AndRule"] = serializationCompositeRule(func(left, right Rule) Rule { return left.And(right) })
	serializationFactories.rules["OrRule"] = serializationCompositeRule(func(left, right Rule) Rule { return left.Or(right) })
	serializationFactories.rules["NotRule"] = func(series *Series, descriptor *ComponentDescriptor) (Rule, error) {
		if len(descriptor.components) != 1 {
			return nil, errors.New("NotRule 需要一个子规则")
		}
		r, err := RuleSerializationFromDescriptor(series, descriptor.components[0])
		if err != nil {
			return nil, err
		}
		return r.Not(), nil
	}
	crossed := func(up bool) RuleSerializationFactory {
		return func(series *Series, descriptor *ComponentDescriptor) (Rule, error) {
			if len(descriptor.components) != 2 {
				return nil, errors.New("交叉规则需要两个指标")
			}
			left, err := IndicatorSerializationFromDescriptor(series, descriptor.components[0])
			if err != nil {
				return nil, err
			}
			right, err := IndicatorSerializationFromDescriptor(series, descriptor.components[1])
			if err != nil {
				return nil, err
			}
			if up {
				return left.CrossedUp(right), nil
			}
			return left.CrossedDown(right), nil
		}
	}
	serializationFactories.rules["CrossedUpIndicatorRule"] = crossed(true)
	serializationFactories.rules["CrossedDownIndicatorRule"] = crossed(false)
	comparison := func(operator func(Indicator, Indicator) Rule) RuleSerializationFactory {
		return func(series *Series, descriptor *ComponentDescriptor) (Rule, error) {
			if len(descriptor.components) != 2 {
				return nil, errors.New("比较规则需要两个指标")
			}
			left, err := IndicatorSerializationFromDescriptor(series, descriptor.components[0])
			if err != nil {
				return nil, err
			}
			right, err := IndicatorSerializationFromDescriptor(series, descriptor.components[1])
			if err != nil {
				return nil, err
			}
			return operator(left, right), nil
		}
	}
	serializationFactories.rules["OverIndicatorRule"] = comparison(func(a, b Indicator) Rule { return a.Over(b) })
	serializationFactories.rules["UnderIndicatorRule"] = comparison(func(a, b Indicator) Rule { return a.Under(b) })
	serializationFactories.rules["OverOrEqualIndicatorRule"] = comparison(func(a, b Indicator) Rule { return a.OverOrEqual(b) })
	serializationFactories.rules["UnderOrEqualIndicatorRule"] = comparison(func(a, b Indicator) Rule { return a.UnderOrEqual(b) })
	serializationFactories.rules["EqualIndicatorRule"] = comparison(func(a, b Indicator) Rule { return a.Equal(b) })
	serializationFactories.strategies["BaseStrategy"] = func(series *Series, descriptor *ComponentDescriptor) (Strategy, error) {
		var entry, exit Rule
		var entryWhen, exitWhen PositionRule
		for _, component := range descriptor.components {
			if component == nil {
				continue
			}
			if isPositionRuleType(component.typeName) {
				condition, err := PositionRuleSerializationFromDescriptor(series, component)
				if err != nil {
					return Strategy{}, err
				}
				if component.label == "exit" {
					exitWhen = condition
				} else {
					entryWhen = condition
				}
			} else {
				rule, err := RuleSerializationFromDescriptor(series, component)
				if err != nil {
					return Strategy{}, err
				}
				if component.label == "exit" {
					exit = rule
				} else if component.label == "entry" || entry == nil {
					entry = rule
				}
			}
		}
		unstable, _ := namedIntParameter(descriptor, "unstableBars")
		startingType := Buy
		if starting, ok := descriptor.parameters["startingType"]; ok && strings.TrimSpace(valueToString(starting)) != "" {
			switch strings.ToUpper(valueToString(starting)) {
			case "BUY":
				startingType = Buy
			case "SELL":
				startingType = Sell
			default:
				return Strategy{}, fmt.Errorf("未知策略起始方向：%v", starting)
			}
		}
		return Strategy{Name: descriptor.label, Entry: entry, Exit: exit, EntryWhen: entryWhen, ExitWhen: exitWhen, Unstable: unstable, StartingType: startingType, component: descriptor}, nil
	}
	for _, pair := range []struct {
		typeName string
		kind     ReturnRepresentation
	}{{"org.ta4j.core.criteria.pnl.NetReturnCriterion", DecimalReturn}, {"org.ta4j.core.criteria.pnl.GrossReturnCriterion", DecimalReturn}} {
		typeName, kind := pair.typeName, pair.kind
		serializationFactories.criteria[typeName] = func(descriptor *ComponentDescriptor) (Criterion, error) {
			if len(descriptor.components) != 0 {
				return nil, errors.New("该绩效指标不接受子组件")
			}
			if typeName == "org.ta4j.core.criteria.pnl.NetReturnCriterion" {
				c := NetReturnCriterion(kind)
				return c.Calculate, nil
			}
			c := GrossReturnCriterion(kind)
			return c.Calculate, nil
		}
	}
	registerExtendedSerializationFactories()
}

func serializationCompositeRule(combine func(Rule, Rule) Rule) RuleSerializationFactory {
	return func(series *Series, descriptor *ComponentDescriptor) (Rule, error) {
		if len(descriptor.components) != 2 {
			return nil, errors.New("复合规则需要两个子规则")
		}
		left, err := RuleSerializationFromDescriptor(series, descriptor.components[0])
		if err != nil {
			return nil, err
		}
		right, err := RuleSerializationFromDescriptor(series, descriptor.components[1])
		if err != nil {
			return nil, err
		}
		return combine(left, right), nil
	}
}

// IndicatorSerializationDescribe 返回指标绑定的规范描述符。
func IndicatorSerializationDescribe(indicator Indicator) (*ComponentDescriptor, error) {
	if indicator.series == nil {
		return nil, &IndicatorSerializationException{Message: "指标不能为空"}
	}
	if indicator.component == nil {
		return nil, &IndicatorSerializationException{Message: fmt.Sprintf("指标 %T 缺少可解析的序列化描述符", indicator)}
	}
	return indicator.component, nil
}

// IndicatorSerializationToJSON 序列化带描述符元数据的指标。
func IndicatorSerializationToJSON(indicator Indicator) (string, error) {
	descriptor, err := IndicatorSerializationDescribe(indicator)
	if err != nil {
		return "", err
	}
	if err := validateSerializationDescriptor(descriptor); err != nil {
		return "", &IndicatorSerializationException{Message: "指标 JSON 包含非有限数值参数", Cause: err}
	}
	text, err := ComponentSerializationToJSON(descriptor)
	if err != nil {
		return "", &IndicatorSerializationException{Message: "指标 JSON 序列化失败", Cause: err}
	}
	return text, nil
}

// IndicatorSerializationFromJSON 解析并重建指标。
func IndicatorSerializationFromJSON(series *Series, jsonText string) (Indicator, error) {
	descriptor, err := ComponentSerializationParse(jsonText)
	if err != nil {
		return Indicator{}, &IndicatorSerializationException{Message: "指标 JSON 解析失败", Cause: err}
	}
	return IndicatorSerializationFromDescriptor(series, descriptor)
}

// IndicatorSerializationFromTrustedJSON 与外部 JSON 使用相同的显式工厂注册表。
func IndicatorSerializationFromTrustedJSON(series *Series, jsonText string) (Indicator, error) {
	return IndicatorSerializationFromJSON(series, jsonText)
}

// IndicatorSerializationFromDescriptor 根据注册工厂重建指标。
func IndicatorSerializationFromDescriptor(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
	if err := serializationRequireSeries(series); err != nil {
		return Indicator{}, &IndicatorSerializationException{Message: err.Error()}
	}
	if descriptor == nil || !descriptor.hasType {
		return Indicator{}, &IndicatorSerializationException{Message: "指标描述符缺少 type"}
	}
	serializationFactories.RLock()
	factory := serializationFactories.indicators[descriptor.typeName]
	serializationFactories.RUnlock()
	if factory == nil {
		return Indicator{}, &IndicatorSerializationException{Message: "无法解析指标类型：" + descriptor.typeName}
	}
	indicator, err := factory(series, descriptor)
	if err != nil {
		return Indicator{}, &IndicatorSerializationException{Message: "指标重建失败：" + descriptor.typeName, Cause: err}
	}
	if indicator.component == nil {
		indicator.component = descriptor
	}
	return indicator, nil
}

// IndicatorSerializationToExpression 使用默认命名资产注册表输出简写。
func IndicatorSerializationToExpression(indicator Indicator) (string, error) {
	return IndicatorSerializationToExpressionWithRegistry(indicator, DefaultNamedAssetRegistry())
}

func IndicatorSerializationToExpressionWithRegistry(indicator Indicator, registry *NamedAssetRegistry) (string, error) {
	descriptor, err := IndicatorSerializationDescribe(indicator)
	if err != nil {
		return "", err
	}
	if expression, ok := registry.NamedToExpression(NamedAssetIndicator, descriptor); ok {
		return expression, nil
	}
	return "", fmt.Errorf("指标描述符没有已注册的命名简写：%s", descriptor.typeName)
}

func IndicatorSerializationFromExpression(series *Series, expression string) (Indicator, error) {
	return IndicatorSerializationFromExpressionWithRegistry(series, expression, DefaultNamedAssetRegistry())
}

func IndicatorSerializationFromExpressionWithRegistry(series *Series, expression string, registry *NamedAssetRegistry) (Indicator, error) {
	descriptor, err := registry.NamedToDescriptor(NamedAssetIndicator, expression)
	if err != nil {
		return Indicator{}, &IndicatorSerializationException{Message: "指标表达式解析失败", Cause: err}
	}
	return IndicatorSerializationFromDescriptor(series, descriptor)
}

// RuleSerializationFromJSON 解析规则描述符并通过注册工厂重建规则。
func RuleSerializationFromJSON(series *Series, jsonText string) (Rule, error) {
	descriptor, err := ComponentSerializationParse(jsonText)
	if err != nil {
		return nil, &RuleSerializationException{Message: "规则 JSON 解析失败", Cause: err}
	}
	return RuleSerializationFromDescriptor(series, descriptor)
}
func RuleSerializationFromTrustedJSON(series *Series, jsonText string) (Rule, error) {
	return RuleSerializationFromJSON(series, jsonText)
}
func RuleSerializationFromDescriptor(series *Series, descriptor *ComponentDescriptor) (Rule, error) {
	if err := serializationRequireSeries(series); err != nil {
		return nil, &RuleSerializationException{Message: err.Error()}
	}
	if descriptor == nil || !descriptor.hasType {
		return nil, &RuleSerializationException{Message: "规则描述符缺少 type"}
	}
	serializationFactories.RLock()
	factory := serializationFactories.rules[descriptor.typeName]
	serializationFactories.RUnlock()
	if factory == nil {
		return nil, &RuleSerializationException{Message: "无法解析规则类型：" + descriptor.typeName}
	}
	rule, err := factory(series, descriptor)
	if err != nil {
		return nil, &RuleSerializationException{Message: "规则重建失败：" + descriptor.typeName, Cause: err}
	}
	return rule, nil
}
func RuleSerializationFromExpression(series *Series, expression string) (Rule, error) {
	return RuleSerializationFromExpressionWithRegistry(series, expression, DefaultNamedAssetRegistry())
}
func RuleSerializationFromExpressionWithRegistry(series *Series, expression string, registry *NamedAssetRegistry) (Rule, error) {
	descriptor, err := registry.NamedToDescriptor(NamedAssetRule, expression)
	if err != nil {
		return nil, &RuleSerializationException{Message: "规则表达式解析失败", Cause: err}
	}
	return RuleSerializationFromDescriptor(series, descriptor)
}

func RuleSerializationToJSONWithDescriptor(_ Rule, descriptor *ComponentDescriptor) (string, error) {
	if descriptor == nil {
		return "", &RuleSerializationException{Message: "规则描述符不能为空"}
	}
	if err := validateSerializationDescriptor(descriptor); err != nil {
		return "", &RuleSerializationException{Message: "规则 JSON 包含非有限数值参数", Cause: err}
	}
	return ComponentSerializationToJSON(descriptor)
}
func RuleSerializationToExpressionWithDescriptor(descriptor *ComponentDescriptor, registry *NamedAssetRegistry) (string, error) {
	if descriptor == nil {
		return "", &RuleSerializationException{Message: "规则描述符不能为空"}
	}
	if expression, ok := registry.NamedToExpression(NamedAssetRule, descriptor); ok {
		return expression, nil
	}
	return "", fmt.Errorf("规则描述符没有已注册的命名简写：%s", descriptor.typeName)
}

// StrategySerializationDescribe 返回策略绑定的规范描述符。
func StrategySerializationDescribe(strategy Strategy) (*ComponentDescriptor, error) {
	if strategy.component == nil {
		return nil, errors.New("策略缺少可解析的序列化描述符")
	}
	return strategy.component, nil
}
func StrategySerializationToJSON(strategy Strategy) (string, error) {
	descriptor, err := StrategySerializationDescribe(strategy)
	if err != nil {
		return "", err
	}
	if err := validateSerializationDescriptor(descriptor); err != nil {
		return "", err
	}
	return ComponentSerializationToJSON(descriptor)
}
func StrategySerializationFromJSON(series *Series, jsonText string) (Strategy, error) {
	return StrategySerializationFromJSONWithRegistry(series, jsonText, DefaultNamedAssetRegistry())
}
func StrategySerializationFromTrustedJSON(series *Series, jsonText string) (Strategy, error) {
	return StrategySerializationFromJSON(series, jsonText)
}

func StrategySerializationFromJSONWithRegistry(series *Series, jsonText string, registry *NamedAssetRegistry) (Strategy, error) {
	trimmed := trimASCIISpace(jsonText)
	decoder := json.NewDecoder(strings.NewReader(trimmed))
	decoder.UseNumber()
	value, err := serializationDecodeJSONValue(decoder)
	if err != nil {
		return Strategy{}, err
	}
	object, ok := value.(*serializationObject)
	if !ok {
		return Strategy{}, errors.New("策略 JSON 必须是对象")
	}
	version, _ := object.value("version")
	if version != nil && fmt.Sprint(version) == "2" {
		descriptor, err := strategyDescriptorFromV2(object, registry)
		if err != nil {
			return Strategy{}, err
		}
		return StrategySerializationFromDescriptor(series, descriptor)
	}
	descriptor, err := serializationDecodeDescriptor(object)
	if err != nil {
		return Strategy{}, err
	}
	return StrategySerializationFromDescriptor(series, descriptor)
}

func strategyDescriptorFromV2(object *serializationObject, registry *NamedAssetRegistry) (*ComponentDescriptor, error) {
	var descriptor *ComponentDescriptor
	if raw, ok := object.value("strategy"); ok && raw != nil {
		text, ok := raw.(string)
		if !ok {
			return nil, errors.New("strategy 字段必须为字符串")
		}
		var err error
		descriptor, err = registry.NamedToDescriptor(NamedAssetStrategy, text)
		if err != nil {
			return nil, err
		}
		builder := NewComponentDescriptorBuilder().WithType(descriptor.typeName)
		if rawName, exists := object.value("name"); exists {
			if rawName == nil {
				// 显式 null 表示保持原描述符标签。
			} else if name, ok := rawName.(string); ok {
				if name != descriptor.label {
					builder.WithLabel(name)
				}
			} else {
				return nil, errors.New("name 必须为字符串或 null")
			}
		} else if descriptor.hasLabel {
			builder.WithLabel(descriptor.label)
		}
		params := descriptor.GetParameters()
		if rawUnstable, exists := object.value("unstableBars"); exists && rawUnstable != nil {
			value, err := jsonInt32(rawUnstable)
			if err != nil || value < 0 {
				return nil, errors.New("unstableBars 必须为非负整数")
			}
			params["unstableBars"] = value
		}
		builder.WithParameters(params)
		for _, c := range descriptor.components {
			builder.AddComponent(c)
		}
		return builder.Build(), nil
	}
	params := map[string]any{}
	if raw, ok := object.value("unstableBars"); ok && raw != nil {
		value, err := jsonInt32(raw)
		if err != nil || value < 0 {
			return nil, errors.New("unstableBars 非法")
		}
		params["unstableBars"] = value
	}
	if raw, ok := object.value("startingType"); ok && raw != nil {
		params["startingType"] = fmt.Sprint(raw)
	}
	builder := NewComponentDescriptorBuilder().WithType("BaseStrategy")
	if raw, ok := object.value("name"); ok && raw != nil {
		if label, ok := raw.(string); ok && label != "" {
			builder.WithLabel(label)
		}
	}
	if len(params) > 0 {
		builder.WithParameters(params)
	}
	for _, item := range []struct{ key, label string }{{"entryRule", "entry"}, {"exitRule", "exit"}} {
		raw, ok := object.value(item.key)
		if !ok || raw == nil {
			continue
		}
		var child *ComponentDescriptor
		switch typed := raw.(type) {
		case string:
			parsed, err := registry.NamedToDescriptor(NamedAssetRule, typed)
			if err != nil {
				return nil, err
			}
			child = parsed
		case *serializationObject:
			parsed, err := serializationDecodeDescriptor(typed)
			if err != nil {
				return nil, err
			}
			child = parsed
		default:
			return nil, fmt.Errorf("%s 必须是规则表达式或对象", item.key)
		}
		builder.AddComponent(NewComponentDescriptorBuilder().WithType(child.typeName).WithLabel(item.label).Build())
		// 保留完整子描述符，标签仅用于入口/出口识别。
		builder.descriptor.components[len(builder.descriptor.components)-1] = cloneDescriptorWithLabel(child, item.label)
	}
	return builder.Build(), nil
}

func cloneDescriptorWithLabel(source *ComponentDescriptor, label string) *ComponentDescriptor {
	builder := NewComponentDescriptorBuilder().WithType(source.typeName).WithLabel(label)
	if len(source.parameterOrder) > 0 {
		ordered := make([]ComponentParameter, 0, len(source.parameterOrder))
		for _, key := range source.parameterOrder {
			ordered = append(ordered, ComponentParameter{key, source.parameters[key]})
		}
		builder.WithOrderedParameters(ordered)
	} else if len(source.parameters) > 0 {
		builder.WithParameters(source.parameters)
	}
	for _, child := range source.components {
		builder.AddComponent(child)
	}
	return builder.Build()
}

func jsonInt32(value any) (int, error) {
	switch typed := value.(type) {
	case json.Number:
		parsed, err := strconv.ParseInt(typed.String(), 10, 32)
		return int(parsed), err
	case int:
		return typed, nil
	case int64:
		if typed < math.MinInt32 || typed > math.MaxInt32 {
			return 0, errors.New("整数溢出")
		}
		return int(typed), nil
	case string:
		parsed, err := strconv.ParseInt(typed, 10, 32)
		return int(parsed), err
	default:
		return 0, errors.New("需要整数")
	}
}

func StrategySerializationFromDescriptor(series *Series, descriptor *ComponentDescriptor) (Strategy, error) {
	if err := serializationRequireSeries(series); err != nil {
		return Strategy{}, err
	}
	if descriptor == nil || !descriptor.hasType {
		return Strategy{}, errors.New("策略描述符缺少 type")
	}
	serializationFactories.RLock()
	factory := serializationFactories.strategies[descriptor.typeName]
	serializationFactories.RUnlock()
	if factory == nil {
		return Strategy{}, errors.New("无法解析策略类型：" + descriptor.typeName)
	}
	strategy, err := factory(series, descriptor)
	if err != nil {
		return Strategy{}, err
	}
	strategy.component = descriptor
	return strategy, nil
}
func StrategySerializationFromTrustedDescriptor(series *Series, descriptor *ComponentDescriptor) (Strategy, error) {
	return StrategySerializationFromDescriptor(series, descriptor)
}
func StrategySerializationFromExpression(series *Series, expression string) (Strategy, error) {
	return StrategySerializationFromExpressionWithRegistry(series, expression, DefaultNamedAssetRegistry())
}
func StrategySerializationFromExpressionWithRegistry(series *Series, expression string, registry *NamedAssetRegistry) (Strategy, error) {
	descriptor, err := registry.NamedToDescriptor(NamedAssetStrategy, expression)
	if err != nil {
		return Strategy{}, err
	}
	return StrategySerializationFromDescriptor(series, descriptor)
}
func StrategySerializationToExpression(strategy Strategy) (string, error) {
	return StrategySerializationToExpressionWithRegistry(strategy, DefaultNamedAssetRegistry())
}
func StrategySerializationToExpressionWithRegistry(strategy Strategy, registry *NamedAssetRegistry) (string, error) {
	descriptor, err := StrategySerializationDescribe(strategy)
	if err != nil {
		return "", err
	}
	if expression, ok := registry.NamedToExpression(NamedAssetStrategy, descriptor); ok {
		return expression, nil
	}
	return "", fmt.Errorf("策略描述符没有已注册的命名简写：%s", descriptor.typeName)
}

// StrategySerializationToCompactJSON 输出版本 2 紧凑策略 JSON。
func StrategySerializationToCompactJSON(strategy Strategy) (string, error) {
	return StrategySerializationToCompactJSONWithRegistry(strategy, DefaultNamedAssetRegistry())
}
func StrategySerializationToCompactJSONWithRegistry(strategy Strategy, registry *NamedAssetRegistry) (string, error) {
	descriptor, err := StrategySerializationDescribe(strategy)
	if err != nil {
		return "", err
	}
	var builder strings.Builder
	builder.WriteString(`{"version":2`)
	if expression, ok := registry.NamedToExpression(NamedAssetStrategy, descriptor); ok {
		builder.WriteString(`,"strategy":`)
		serializationWriteJSONString(&builder, expression)
		defaults, _ := registry.NamedToDescriptor(NamedAssetStrategy, expression)
		if descriptor.hasLabel && descriptor.label != defaults.label {
			builder.WriteString(`,"name":`)
			serializationWriteJSONString(&builder, descriptor.label)
		}
		if value, ok := namedIntParameter(descriptor, "unstableBars"); ok {
			if dv, _ := namedIntParameter(defaults, "unstableBars"); value != dv {
				fmt.Fprintf(&builder, `,"unstableBars":%d`, value)
			}
		}
		builder.WriteByte('}')
		return builder.String(), nil
	}
	if descriptor.label != "" {
		builder.WriteString(`,"name":`)
		serializationWriteJSONString(&builder, descriptor.label)
	}
	if value, ok := namedIntParameter(descriptor, "unstableBars"); ok && value != 0 {
		fmt.Fprintf(&builder, `,"unstableBars":%d`, value)
	}
	if starting, ok := descriptor.parameters["startingType"]; ok {
		builder.WriteString(`,"startingType":`)
		serializationWriteJSONString(&builder, valueToString(starting))
	}
	for _, pair := range []struct{ key, label string }{{"entryRule", "entry"}, {"exitRule", "exit"}} {
		var child *ComponentDescriptor
		for _, candidate := range descriptor.components {
			if candidate != nil && candidate.label == pair.label {
				child = candidate
				break
			}
		}
		if child == nil {
			continue
		}
		builder.WriteByte(',')
		serializationWriteJSONString(&builder, pair.key)
		builder.WriteByte(':')
		if expr, ok := registry.NamedToExpression(NamedAssetRule, child); ok {
			serializationWriteJSONString(&builder, expr)
		} else if err := serializationWriteDescriptor(&builder, child); err != nil {
			return "", err
		}
	}
	builder.WriteByte('}')
	return builder.String(), nil
}

// CriterionSerializationToJSONWithDescriptor 将绩效函数及其显式描述符序列化。
func CriterionSerializationToJSONWithDescriptor(_ Criterion, descriptor *ComponentDescriptor) (string, error) {
	if descriptor == nil {
		return "", errors.New("绩效描述符不能为空")
	}
	if err := validateSerializationDescriptor(descriptor); err != nil {
		return "", err
	}
	return ComponentSerializationToJSON(descriptor)
}

func validateSerializationDescriptor(descriptor *ComponentDescriptor) error {
	if descriptor == nil {
		return nil
	}
	for key, value := range descriptor.parameters {
		switch typed := value.(type) {
		case float64:
			if math.IsNaN(typed) || math.IsInf(typed, 0) {
				return fmt.Errorf("参数 %s 不是有限数值", key)
			}
		case float32:
			if math.IsNaN(float64(typed)) || math.IsInf(float64(typed), 0) {
				return fmt.Errorf("参数 %s 不是有限数值", key)
			}
		case string:
			switch strings.ToLower(strings.TrimSpace(typed)) {
			case "nan", "infinity", "+infinity", "-infinity":
				return fmt.Errorf("参数 %s 不是有限数值：%s", key, typed)
			}
		}
	}
	for _, child := range descriptor.components {
		if err := validateSerializationDescriptor(child); err != nil {
			return err
		}
	}
	return nil
}
func CriterionSerializationFromJSON(jsonText string) (Criterion, error) {
	descriptor, err := ComponentSerializationParse(jsonText)
	if err != nil {
		return nil, err
	}
	return CriterionSerializationFromDescriptor(descriptor)
}
func CriterionSerializationFromDescriptor(descriptor *ComponentDescriptor) (Criterion, error) {
	if descriptor == nil || !descriptor.hasType {
		return nil, errors.New("绩效描述符缺少 type")
	}
	serializationFactories.RLock()
	factory := serializationFactories.criteria[descriptor.typeName]
	serializationFactories.RUnlock()
	if factory == nil {
		return nil, errors.New("无法解析绩效类型：" + descriptor.typeName)
	}
	return factory(descriptor)
}
func CriterionSerializationToExpressionWithDescriptor(descriptor *ComponentDescriptor, registry *NamedAssetRegistry) (string, error) {
	if descriptor == nil {
		return "", errors.New("绩效描述符不能为空")
	}
	if expression, ok := registry.NamedToExpression(NamedAssetAnalysisCriterion, descriptor); ok {
		return expression, nil
	}
	return "", fmt.Errorf("绩效描述符没有已注册的命名简写：%s", descriptor.typeName)
}
func CriterionSerializationFromExpression(expression string) (Criterion, error) {
	return CriterionSerializationFromExpressionWithRegistry(expression, DefaultNamedAssetRegistry())
}
func CriterionSerializationFromExpressionWithRegistry(expression string, registry *NamedAssetRegistry) (Criterion, error) {
	descriptor, err := registry.NamedToDescriptor(NamedAssetAnalysisCriterion, expression)
	if err != nil {
		return nil, err
	}
	return CriterionSerializationFromDescriptor(descriptor)
}
