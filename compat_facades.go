package ta

import (
	"strings"
	"sync/atomic"
)

// 以下别名提供抽象基类风格的类型名称。
type AbstractIndicator = Indicator
type RecursiveCachedIndicator = LiveIndicator
type AbstractEMAIndicator = Indicator
type AbstractRule = Rule
type AbstractAnalysisCriterion = Criterion
type AbstractEquityCurveSettingsCriterion = Criterion
type AbstractPnlCriterion = Criterion
type AbstractAveragePnlCriterion = Criterion
type AbstractConsecutivePnlCriterion = Criterion
type AbstractProfitLossPercentageCriterion = Criterion
type AbstractProfitLossRatioCriterion = Criterion
type AbstractReturnCriterion = Criterion
type AbstractPivotPointIndicator = PivotPointIndicator
type IchimokuLineIndicator = Indicator
type AbstractBounceCountIndicator = BounceCountIndicator
type AbstractPriceClusterIndicator = PriceClusterIndicator
type AbstractTrendLineIndicator = TrendLineIndicator
type AbstractVWAPIndicator = VWAPIndicator

var defaultReturnRepresentation atomic.Int32

func init() { defaultReturnRepresentation.Store(int32(MultiplicativeReturn)) }

// ReturnRepresentationPolicy 保存收益率指标默认使用的表示方式。
type ReturnRepresentationPolicy struct{}

func (ReturnRepresentationPolicy) Default() ReturnRepresentation {
	return ReturnRepresentation(defaultReturnRepresentation.Load())
}
func (ReturnRepresentationPolicy) SetDefault(kind ReturnRepresentation) {
	if kind > LogarithmicReturn {
		kind = MultiplicativeReturn
	}
	defaultReturnRepresentation.Store(int32(kind))
}
func (ReturnRepresentationPolicy) Parse(value string) ReturnRepresentation {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "PERCENTAGE", "PERCENT", "%":
		return PercentageReturn
	case "DECIMAL", "RATE":
		return DecimalReturn
	case "LOG", "LOGARITHMIC":
		return LogarithmicReturn
	default:
		return MultiplicativeReturn
	}
}

// ComponentSerialization 提供描述符 JSON 门面。
type ComponentSerialization struct{}

func (ComponentSerialization) ToJSON(descriptor *ComponentDescriptor) (string, error) {
	return ComponentSerializationToJSON(descriptor)
}
func (ComponentSerialization) Parse(jsonText string) (*ComponentDescriptor, error) {
	return ComponentSerializationParse(jsonText)
}

type IndicatorSerialization struct{}

func (IndicatorSerialization) Describe(indicator Indicator) (*ComponentDescriptor, error) {
	return IndicatorSerializationDescribe(indicator)
}
func (IndicatorSerialization) ToJSON(indicator Indicator) (string, error) {
	return IndicatorSerializationToJSON(indicator)
}
func (IndicatorSerialization) FromJSON(series *Series, jsonText string) (Indicator, error) {
	return IndicatorSerializationFromJSON(series, jsonText)
}
func (IndicatorSerialization) FromTrustedJSON(series *Series, jsonText string) (Indicator, error) {
	return IndicatorSerializationFromTrustedJSON(series, jsonText)
}

type RuleSerialization struct{}

func (RuleSerialization) FromJSON(series *Series, jsonText string) (Rule, error) {
	return RuleSerializationFromJSON(series, jsonText)
}
func (RuleSerialization) FromTrustedJSON(series *Series, jsonText string) (Rule, error) {
	return RuleSerializationFromTrustedJSON(series, jsonText)
}
func (RuleSerialization) ToJSON(rule Rule, descriptor *ComponentDescriptor) (string, error) {
	return RuleSerializationToJSONWithDescriptor(rule, descriptor)
}

type StrategySerialization struct{}

func (StrategySerialization) Describe(strategy Strategy) (*ComponentDescriptor, error) {
	return StrategySerializationDescribe(strategy)
}
func (StrategySerialization) ToJSON(strategy Strategy) (string, error) {
	return StrategySerializationToJSON(strategy)
}
func (StrategySerialization) FromJSON(series *Series, jsonText string) (Strategy, error) {
	return StrategySerializationFromJSON(series, jsonText)
}
func (StrategySerialization) FromTrustedJSON(series *Series, jsonText string) (Strategy, error) {
	return StrategySerializationFromTrustedJSON(series, jsonText)
}

type AnalysisCriterionSerialization struct{}

func (AnalysisCriterionSerialization) ToJSON(criterion Criterion, descriptor *ComponentDescriptor) (string, error) {
	return CriterionSerializationToJSONWithDescriptor(criterion, descriptor)
}
func (AnalysisCriterionSerialization) FromJSON(jsonText string) (Criterion, error) {
	return CriterionSerializationFromJSON(jsonText)
}

// DurationTypeAdapter 是兼容 Go 原生 time.Duration 序列化的占位类型。
type DurationTypeAdapter struct{}

type NamedRule struct {
	Name string
	Rule Rule
}

func (r NamedRule) Evaluate(index int) bool { return r.Rule != nil && r.Rule(index) }

type RuleCopies struct{}

func (RuleCopies) Copy(rule Rule) Rule { return rule }

type MyStrategy = Strategy

type TimeConstants struct{}

// WalkForwardHoldoutValidator 校验前推结果的保留集指标。
type WalkForwardHoldoutValidator[P, O any] struct{}

func (WalkForwardHoldoutValidator[P, O]) Validate(result *WalkForwardResult[P, O], limits MetricLimits) HoldoutReport {
	if result == nil {
		return HoldoutReport{}
	}
	return result.ValidateHoldout(limits)
}
