package ta

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

func serializationIntSlice(value any) ([]int, error) {
	switch typed := value.(type) {
	case []int:
		return append([]int(nil), typed...), nil
	case []any:
		result := make([]int, len(typed))
		for i, item := range typed {
			parsed, err := jsonInt32(item)
			if err != nil {
				return nil, fmt.Errorf("索引数组第 %d 项无效：%w", i, err)
			}
			result[i] = parsed
		}
		return result, nil
	case []json.Number:
		result := make([]int, len(typed))
		for i, item := range typed {
			parsed, err := strconv.Atoi(item.String())
			if err != nil {
				return nil, err
			}
			result[i] = parsed
		}
		return result, nil
	case nil:
		return nil, errors.New("缺少索引数组")
	default:
		return nil, fmt.Errorf("索引参数类型无效：%T", value)
	}
}

func serializationStringSlice(value any) ([]string, error) {
	switch typed := value.(type) {
	case []string:
		return append([]string(nil), typed...), nil
	case []any:
		result := make([]string, len(typed))
		for i, item := range typed {
			result[i] = fmt.Sprint(item)
		}
		return result, nil
	default:
		return nil, fmt.Errorf("字符串数组参数类型无效：%T", value)
	}
}

func serializationBoolSlice(value any) ([]bool, error) {
	switch typed := value.(type) {
	case []bool:
		return append([]bool(nil), typed...), nil
	case []any:
		result := make([]bool, len(typed))
		for i, item := range typed {
			parsed, ok := item.(bool)
			if !ok {
				return nil, fmt.Errorf("布尔数组第 %d 项无效", i)
			}
			result[i] = parsed
		}
		return result, nil
	default:
		return nil, fmt.Errorf("布尔数组参数类型无效：%T", value)
	}
}

func registerExtendedRuleSerializationFactories() {
	serializationFactories.rules["XorRule"] = serializationCompositeRule(func(left, right Rule) Rule { return left.Xor(right) })
	serializationFactories.rules["FixedRule"] = func(_ *Series, descriptor *ComponentDescriptor) (Rule, error) {
		if len(descriptor.components) != 0 {
			return nil, errors.New("FixedRule 不接受子组件")
		}
		indexes, err := serializationIntSlice(descriptor.parameters["indexes"])
		if err != nil {
			return nil, err
		}
		return Fixed(indexes...), nil
	}
	serializationFactories.rules["VoteRule"] = func(series *Series, descriptor *ComponentDescriptor) (Rule, error) {
		required, ok := namedIntParameter(descriptor, "requiredVotes")
		if !ok || required < 1 || len(descriptor.components) == 0 {
			return nil, errors.New("VoteRule 需要正的 requiredVotes 和至少一个子规则")
		}
		rules := make([]Rule, len(descriptor.components))
		for i, component := range descriptor.components {
			if component == nil {
				return nil, errors.New("VoteRule 的子规则不能为空")
			}
			rule, err := RuleSerializationFromDescriptor(series, component)
			if err != nil {
				return nil, err
			}
			rules[i] = rule
		}
		return Vote(required, rules...), nil
	}
	serializationFactories.rules["InPipeRule"] = func(series *Series, descriptor *ComponentDescriptor) (Rule, error) {
		if err := serializationExpectComponents(descriptor, 3); err != nil {
			return nil, err
		}
		// 描述符 JSON 按 upper、lower、ref 的字段顺序输出，而反序列化构造器参数顺序为 ref、upper、lower。
		ref, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return nil, err
		}
		upper, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return nil, err
		}
		lower, err := serializationIndicatorChild(series, descriptor, 2)
		if err != nil {
			return nil, err
		}
		return ref.InPipe(upper, lower), nil
	}
	serializationFactories.rules["InSlopeRule"] = func(series *Series, descriptor *ComponentDescriptor) (Rule, error) {
		if err := serializationExpectComponents(descriptor, 1); err != nil {
			return nil, err
		}
		indicator, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return nil, err
		}
		nth, ok := namedIntParameter(descriptor, "nthPrevious")
		if !ok || nth < 1 {
			return nil, errors.New("InSlopeRule 的 nthPrevious 必须为正")
		}
		minimum, err := serializationNumParameter(series, descriptor, "minSlope")
		if err != nil {
			return nil, err
		}
		maximum, err := serializationNumParameter(series, descriptor, "maxSlope")
		if err != nil {
			return nil, err
		}
		return indicator.InSlope(nth, minimum, maximum), nil
	}
	serializationFactories.rules["IsEqualRule"] = func(series *Series, descriptor *ComponentDescriptor) (Rule, error) {
		if err := serializationExpectComponents(descriptor, 2); err != nil {
			return nil, err
		}
		left, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return nil, err
		}
		right, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return nil, err
		}
		return left.Equal(right), nil
	}
	serializationFactories.rules["DayOfWeekRule"] = func(series *Series, descriptor *ComponentDescriptor) (Rule, error) {
		if err := serializationExpectComponents(descriptor, 1); err != nil {
			return nil, err
		}
		dayValues, err := serializationStringSlice(descriptor.parameters["daysOfWeek"])
		if err != nil {
			return nil, err
		}
		weekdays := make([]int, len(dayValues))
		for i, text := range dayValues {
			switch strings.ToUpper(text) {
			case "MONDAY":
				weekdays[i] = int(time.Monday)
			case "TUESDAY":
				weekdays[i] = int(time.Tuesday)
			case "WEDNESDAY":
				weekdays[i] = int(time.Wednesday)
			case "THURSDAY":
				weekdays[i] = int(time.Thursday)
			case "FRIDAY":
				weekdays[i] = int(time.Friday)
			case "SATURDAY":
				weekdays[i] = int(time.Saturday)
			case "SUNDAY":
				weekdays[i] = 7
			default:
				return nil, fmt.Errorf("未知星期：%s", text)
			}
		}
		return DayOfWeekRule(series.DateTime(), weekdays...), nil
	}
	serializationFactories.rules["BooleanRule"] = func(_ *Series, descriptor *ComponentDescriptor) (Rule, error) {
		value, ok := descriptor.parameters["satisfied"]
		if !ok {
			return nil, errors.New("BooleanRule 缺少 satisfied")
		}
		switch strings.ToLower(valueToString(value)) {
		case "true":
			return Boolean(true), nil
		case "false":
			return Boolean(false), nil
		default:
			return nil, fmt.Errorf("BooleanRule 的 satisfied 无效：%v", value)
		}
	}
	serializationFactories.rules["BooleanIndicatorRule"] = func(series *Series, descriptor *ComponentDescriptor) (Rule, error) {
		if err := serializationExpectComponents(descriptor, 1); err != nil {
			return nil, err
		}
		child := descriptor.components[0]
		if child.typeName != "FixedBooleanIndicator" {
			return nil, fmt.Errorf("BooleanIndicatorRule 暂不支持子指标类型 %s", child.typeName)
		}
		values, err := serializationBoolSlice(child.parameters["values"])
		if err != nil {
			return nil, err
		}
		return BooleanIndicatorRule(NewFixedBooleanIndicator(series, values...)), nil
	}
	for _, item := range []struct {
		typeName string
		combine  func(Rule, Rule, int) Rule
	}{
		{"AndWithThresholdRule", AndWithThreshold},
		{"OrWithThresholdRule", OrWithThreshold},
	} {
		serializationFactories.rules[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Rule, error) {
			if err := serializationExpectComponents(descriptor, 2); err != nil {
				return nil, err
			}
			threshold, ok := namedIntParameter(descriptor, "threshold")
			if !ok || threshold < 1 {
				return nil, fmt.Errorf("%s 的 threshold 无效", item.typeName)
			}
			left, err := RuleSerializationFromDescriptor(series, descriptor.components[0])
			if err != nil {
				return nil, err
			}
			right, err := RuleSerializationFromDescriptor(series, descriptor.components[1])
			if err != nil {
				return nil, err
			}
			return item.combine(left, right, threshold), nil
		}
	}
	for _, item := range []struct {
		typeName string
		high     bool
	}{{"IsHighestRule", true}, {"IsLowestRule", false}} {
		serializationFactories.rules[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Rule, error) {
			if err := serializationExpectComponents(descriptor, 1); err != nil {
				return nil, err
			}
			count, ok := namedIntParameter(descriptor, "barCount")
			if !ok || count < 1 {
				return nil, fmt.Errorf("%s 的 barCount 无效", item.typeName)
			}
			indicator, err := serializationIndicatorChild(series, descriptor, 0)
			if err != nil {
				return nil, err
			}
			if item.high {
				return indicator.IsHighest(count), nil
			}
			return indicator.IsLowest(count), nil
		}
	}
	serializationFactories.rules["HourOfDayRule"] = func(series *Series, descriptor *ComponentDescriptor) (Rule, error) {
		if err := serializationExpectComponents(descriptor, 1); err != nil {
			return nil, err
		}
		hours, err := serializationIntSlice(descriptor.parameters["hoursOfDay"])
		if err != nil {
			return nil, err
		}
		return HourOfDayRule(series.DateTime(), hours...), nil
	}
	serializationFactories.rules["MinuteOfHourRule"] = func(series *Series, descriptor *ComponentDescriptor) (Rule, error) {
		if err := serializationExpectComponents(descriptor, 1); err != nil {
			return nil, err
		}
		minutes, err := serializationIntSlice(descriptor.parameters["minutesOfHour"])
		if err != nil {
			return nil, err
		}
		return MinuteOfHourRule(series.DateTime(), minutes...), nil
	}
	serializationFactories.rules["TimeRangeRule"] = func(series *Series, descriptor *ComponentDescriptor) (Rule, error) {
		if err := serializationExpectComponents(descriptor, 1); err != nil {
			return nil, err
		}
		from, err := serializationIntSlice(descriptor.parameters["fromSecondOfDay"])
		if err != nil {
			return nil, err
		}
		to, err := serializationIntSlice(descriptor.parameters["toSecondOfDay"])
		if err != nil || len(from) != len(to) || len(from) == 0 {
			return nil, errors.New("TimeRangeRule 的起止数组无效")
		}
		ranges := make([]TimeRange, len(from))
		for i := range from {
			ranges[i] = TimeRange{From: from[i], To: to[i]}
		}
		return TimeRangeRule(series.DateTime(), ranges...), nil
	}
}

func positionRuleStopPrice(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
	if err := serializationExpectComponents(descriptor, 1); err != nil {
		return Indicator{}, err
	}
	return serializationIndicatorChild(series, descriptor, 0)
}

// PositionRuleSerializationFromDescriptor 重建依赖交易记录的条件规则。
func PositionRuleSerializationFromDescriptor(series *Series, descriptor *ComponentDescriptor) (PositionRule, error) {
	if series == nil || descriptor == nil || !descriptor.hasType {
		return nil, errors.New("持仓规则重建需要有效序列和描述符")
	}
	switch descriptor.typeName {
	case "OpenedPositionMinimumBarCountRule":
		barCount, ok := namedIntParameter(descriptor, "barCount")
		if !ok || barCount < 1 {
			return nil, errors.New("OpenedPositionMinimumBarCountRule 的 barCount 无效")
		}
		return OpenedPositionMinimumBarCountRule(barCount), nil
	case "OpenPositionDurationRule":
		if err := serializationExpectComponents(descriptor, 1); err != nil {
			return nil, err
		}
		minimum, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return nil, err
		}
		return OpenPositionDurationRule(minimum), nil
	case "LossTriggeredCooldownRule":
		if len(descriptor.components) < 1 || len(descriptor.components) > 2 {
			return nil, errors.New("LossTriggeredCooldownRule 需要一个或两个子组件")
		}
		cooldown, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return nil, err
		}
		var reset Rule
		if len(descriptor.components) == 2 {
			reset, err = RuleSerializationFromDescriptor(series, descriptor.components[1])
			if err != nil {
				return nil, err
			}
		}
		var side *Side
		if value, ok := descriptor.parameters["tradeType"]; ok {
			switch strings.ToUpper(valueToString(value)) {
			case "BUY":
				item := Buy
				side = &item
			case "SELL":
				item := Sell
				side = &item
			default:
				return nil, fmt.Errorf("未知交易方向：%v", value)
			}
		}
		return LossTriggeredCooldownRule(cooldown, reset, side), nil
	case "WaitForRule":
		barCount, ok := namedIntParameter(descriptor, "numberOfBars")
		if !ok || barCount < 0 {
			return nil, errors.New("WaitForRule 的 numberOfBars 无效")
		}
		side := Buy
		if value, ok := descriptor.parameters["tradeType"]; ok {
			switch strings.ToUpper(valueToString(value)) {
			case "BUY":
				side = Buy
			case "SELL":
				side = Sell
			default:
				return nil, fmt.Errorf("未知交易方向：%v", value)
			}
		}
		return WaitFor(side, barCount), nil
	case "StopLossRule":
		price, err := positionRuleStopPrice(series, descriptor)
		if err != nil {
			return nil, err
		}
		percentage, err := serializationNumParameter(series, descriptor, "lossPercentage")
		if err != nil {
			return nil, err
		}
		return StopLossRule(price, percentage), nil
	case "StopGainRule":
		price, err := positionRuleStopPrice(series, descriptor)
		if err != nil {
			return nil, err
		}
		percentage, err := serializationNumParameter(series, descriptor, "gainPercentage")
		if err != nil {
			return nil, err
		}
		return StopGainRule(price, percentage), nil
	case "FixedAmountStopLossRule":
		price, err := positionRuleStopPrice(series, descriptor)
		if err != nil {
			return nil, err
		}
		amount, err := serializationNumParameter(series, descriptor, "lossAmount")
		if err != nil {
			return nil, err
		}
		return FixedAmountStopLossRule(price, amount), nil
	case "FixedAmountStopGainRule":
		price, err := positionRuleStopPrice(series, descriptor)
		if err != nil {
			return nil, err
		}
		amount, err := serializationNumParameter(series, descriptor, "gainAmount")
		if err != nil {
			return nil, err
		}
		return FixedAmountStopGainRule(price, amount), nil
	case "TrailingFixedAmountStopLossRule", "TrailingFixedAmountStopGainRule", "TrailingStopLossRule", "TrailingStopGainRule":
		price, err := positionRuleStopPrice(series, descriptor)
		if err != nil {
			return nil, err
		}
		barCount := int(^uint(0) >> 1)
		if value, ok := namedIntParameter(descriptor, "barCount"); ok {
			barCount = value
		}
		switch descriptor.typeName {
		case "TrailingFixedAmountStopLossRule":
			amount, err := serializationNumParameter(series, descriptor, "lossAmount")
			if err != nil {
				return nil, err
			}
			return TrailingFixedAmountStopLossRule(price, amount, barCount), nil
		case "TrailingFixedAmountStopGainRule":
			amount, err := serializationNumParameter(series, descriptor, "gainAmount")
			if err != nil {
				return nil, err
			}
			return TrailingFixedAmountStopGainRule(price, amount, barCount), nil
		case "TrailingStopLossRule":
			percentage, err := serializationNumParameter(series, descriptor, "lossPercentage")
			if err != nil {
				return nil, err
			}
			return TrailingStopLossRule(price, percentage, barCount), nil
		default:
			percentage, err := serializationNumParameter(series, descriptor, "gainPercentage")
			if err != nil {
				return nil, err
			}
			return TrailingStopGainRule(price, percentage, barCount), nil
		}
	case "AverageTrueRangeStopLossRule", "AverageTrueRangeStopGainRule", "AverageTrueRangeTrailingStopLossRule", "AverageTrueRangeTrailingStopGainRule":
		if err := serializationExpectComponents(descriptor, 2); err != nil {
			return nil, err
		}
		price, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return nil, err
		}
		atr, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return nil, err
		}
		coefficient, err := serializationNumParameter(series, descriptor, "atrCoefficient")
		if err != nil {
			return nil, err
		}
		switch descriptor.typeName {
		case "AverageTrueRangeStopLossRule":
			return VolatilityStopLossRule(price, atr, coefficient), nil
		case "AverageTrueRangeStopGainRule":
			return VolatilityStopGainRule(price, atr, coefficient), nil
		case "AverageTrueRangeTrailingStopLossRule":
			barCount, _ := namedIntParameter(descriptor, "barCount")
			return VolatilityTrailingStopLossRule(price, atr, coefficient, barCount), nil
		default:
			barCount, _ := namedIntParameter(descriptor, "barCount")
			return VolatilityTrailingStopGainRule(price, atr, coefficient, barCount), nil
		}
	case "VolatilityTrailingStopLossRule", "VolatilityTrailingStopGainRule":
		if err := serializationExpectComponents(descriptor, 2); err != nil {
			return nil, err
		}
		price, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return nil, err
		}
		volatility, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return nil, err
		}
		coefficient, err := serializationNumParameter(series, descriptor, "coefficient")
		if err != nil {
			return nil, err
		}
		barCount, _ := namedIntParameter(descriptor, "barCount")
		if descriptor.typeName == "VolatilityTrailingStopLossRule" {
			return VolatilityTrailingStopLossRule(price, volatility, coefficient, barCount), nil
		}
		return VolatilityTrailingStopGainRule(price, volatility, coefficient, barCount), nil
	case "VolatilityStopLossRule", "VolatilityStopGainRule":
		if err := serializationExpectComponents(descriptor, 1); err != nil {
			return nil, err
		}
		price, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return nil, err
		}
		coefficient, err := serializationNumParameter(series, descriptor, "coefficient")
		if err != nil {
			return nil, err
		}
		// 反序列化重建在缺少第二个指标组件时复用参考价指标作为波动率来源。
		if descriptor.typeName == "VolatilityStopLossRule" {
			return VolatilityStopLossRule(price, price, coefficient), nil
		}
		return VolatilityStopGainRule(price, price, coefficient), nil
	}
	return nil, fmt.Errorf("无法解析持仓规则类型：%s", descriptor.typeName)
}

func isPositionRuleType(typeName string) bool {
	switch typeName {
	case "StopLossRule", "StopGainRule", "FixedAmountStopLossRule", "FixedAmountStopGainRule",
		"TrailingFixedAmountStopLossRule", "TrailingFixedAmountStopGainRule", "TrailingStopLossRule", "TrailingStopGainRule",
		"AverageTrueRangeStopLossRule", "AverageTrueRangeStopGainRule", "AverageTrueRangeTrailingStopLossRule", "AverageTrueRangeTrailingStopGainRule",
		"VolatilityStopLossRule", "VolatilityStopGainRule", "VolatilityTrailingStopLossRule", "VolatilityTrailingStopGainRule", "OpenedPositionMinimumBarCountRule", "OpenPositionDurationRule",
		"LossTriggeredCooldownRule", "WaitForRule":
		return true
	}
	return false
}
