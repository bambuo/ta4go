package ta

import (
	"errors"
	"fmt"
	"strings"

	"github.com/biuware/ta4go/num"
)

func serializationNumArrayParameter(series *Series, descriptor *ComponentDescriptor, key string) ([]num.Num, error) {
	value, ok := descriptor.parameters[key]
	if !ok || value == nil {
		return nil, fmt.Errorf("%s 缺少参数 %s", descriptor.typeName, key)
	}
	texts, err := serializationStringSlice(value)
	if err != nil {
		return nil, fmt.Errorf("%s 的 %s 不是有效数值数组：%w", descriptor.typeName, key, err)
	}
	prototype := num.Int(0)
	if series != nil && series.Len() > 0 {
		prototype = series.Bar(0).Close
	}
	result := make([]num.Num, len(texts))
	for i, text := range texts {
		if prototype.IsDouble() {
			var parsed float64
			if _, err := fmt.Sscan(strings.TrimSpace(text), &parsed); err != nil {
				return nil, fmt.Errorf("%s 的 %s 第 %d 项不是有效数值：%s", descriptor.typeName, key, i, text)
			}
			result[i] = num.Double(parsed)
			continue
		}
		parsed, err := barNumFromString(prototype, text)
		if err != nil {
			return nil, fmt.Errorf("%s 的 %s 第 %d 项不是有效数值：%w", descriptor.typeName, key, i, err)
		}
		result[i] = parsed
	}
	return result, nil
}

func registerHelperSerializationFactories() {
	serializationFactories.indicators["BandIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if serializationExpectComponents(descriptor, 2) != nil {
			return Indicator{}, errors.New("BandIndicator 需要中轨和宽度两个子指标")
		}
		multiplier, err := serializationNumParameter(series, descriptor, "multiplier")
		if err != nil {
			return Indicator{}, err
		}
		kind := UpperBand
		switch strings.ToUpper(valueToString(descriptor.parameters["bandType"])) {
		case "UPPER":
		case "LOWER":
			kind = LowerBand
		default:
			return Indicator{}, errors.New("BandIndicator 的 bandType 无效")
		}
		middle, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		width, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		return BandIndicator(middle, width, multiplier, kind)
	}
	for _, typeName := range []string{"BooleanTransformIndicator", "ClosePriceDifferenceIndicator", "CombineIndicator", "NumIndicator"} {
		if typeName == "BooleanTransformIndicator" {
			continue
		}
		serializationFactories.indicators[typeName] = func(_ *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			return Indicator{}, indicatorSerializationUnsupportedReconstruction(descriptor.typeName)
		}
	}
	serializationFactories.indicators["ClosePriceRatioIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if err := serializationRequireNoPayload(descriptor); err != nil {
			return Indicator{}, err
		}
		return ClosePriceRatioIndicator(series), nil
	}
	serializationFactories.indicators["DifferencePercentageIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("DifferencePercentageIndicator 需要一个子指标")
		}
		threshold, err := serializationNumParameter(series, descriptor, "percentageThreshold")
		if err != nil {
			return Indicator{}, err
		}
		source, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return NewDifferencePercentageIndicator(source, threshold).Indicator, nil
	}
	serializationFactories.indicators["FixedNumIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if err := serializationExpectComponents(descriptor, 0); err != nil {
			return Indicator{}, err
		}
		values, err := serializationNumArrayParameter(series, descriptor, "values")
		if err != nil {
			return Indicator{}, err
		}
		return NewFixedNumIndicator(series, values...), nil
	}
	serializationFactories.indicators["FixedIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if err := serializationExpectComponents(descriptor, 0); err != nil {
			return Indicator{}, err
		}
		values, err := serializationNumArrayParameter(series, descriptor, "values")
		if err != nil {
			return Indicator{}, err
		}
		result := NewFixedNumIndicator(series, values...)
		result.component = descriptor
		return result, nil
	}
	serializationFactories.indicators["UnstableIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("UnstableIndicator 需要一个子指标")
		}
		unstable, ok := namedIntParameter(descriptor, "unstableBars")
		if !ok || unstable < 0 {
			return Indicator{}, errors.New("UnstableIndicator 的 unstableBars 无效")
		}
		source, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return UnstableIndicator(source, unstable), nil
	}
	serializationFactories.indicators["UnaryOperationIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("UnaryOperationIndicator 需要一个操作数子指标")
		}
		operand, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		switch strings.ToUpper(valueToString(descriptor.parameters["operation"])) {
		case "ABS":
			result, err := NewUnaryOperationIndicator(UnaryOperationAbs, operand)
			if err != nil {
				return Indicator{}, err
			}
			return result.Indicator, nil
		case "SQRT":
			result, err := NewUnaryOperationIndicator(UnaryOperationSqrt, operand)
			if err != nil {
				return Indicator{}, err
			}
			return result.Indicator, nil
		case "LOG":
			result, err := NewUnaryOperationIndicator(UnaryOperationLog, operand)
			if err != nil {
				return Indicator{}, err
			}
			return result.Indicator, nil
		case "POW":
			exponent, err := serializationNumParameter(series, descriptor, "exponent")
			if err != nil {
				return Indicator{}, err
			}
			result, err := NewUnaryPowIndicator(operand, exponent)
			if err != nil {
				return Indicator{}, err
			}
			return result.Indicator, nil
		case "SUBSTITUTE":
			valueToReplace, err := serializationNumParameter(series, descriptor, "valueToReplace")
			if err != nil {
				return Indicator{}, err
			}
			replacement, err := serializationNumParameter(series, descriptor, "replacementValue")
			if err != nil {
				return Indicator{}, err
			}
			result, err := NewUnarySubstituteIndicator(operand, valueToReplace, replacement)
			if err != nil {
				return Indicator{}, err
			}
			return result.Indicator, nil
		default:
			return Indicator{}, errors.New("UnaryOperationIndicator 的 operation 无效")
		}
	}
	serializationFactories.indicators["NumericIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("NumericIndicator 需要一个子指标")
		}
		child, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		child.component = descriptor
		return child, nil
	}
}

// DateTimeIndicatorSerializationToJSON 输出时间指标的规范描述符。
func DateTimeIndicatorSerializationToJSON(indicator *DateTimeIndicator) (string, error) {
	if indicator == nil || indicator.Values.component == nil {
		return "", errors.New("时间指标缺少可序列化描述符")
	}
	return ComponentSerializationToJSON(indicator.Values.component)
}

// DateTimeIndicatorSerializationFromJSON 重建默认时间指标。
func DateTimeIndicatorSerializationFromJSON(series *Series, jsonText string) (*DateTimeIndicator, error) {
	if series == nil {
		return nil, errors.New("时间指标重建需要有效行情")
	}
	descriptor, err := ComponentSerializationParse(jsonText)
	if err != nil {
		return nil, err
	}
	if descriptor == nil || descriptor.typeName != "DateTimeIndicator" || len(descriptor.parameters) != 0 || len(descriptor.components) != 0 {
		return nil, errors.New("时间指标描述符无效")
	}
	return NewDateTimeIndicator(series), nil
}

// TradeCountIndicatorSerializationToJSON 输出成交笔数指标的规范描述符。
func TradeCountIndicatorSerializationToJSON(indicator *TradeCountIndicator) (string, error) {
	if indicator == nil || indicator.Values.component == nil {
		return "", errors.New("成交笔数指标缺少可序列化描述符")
	}
	return ComponentSerializationToJSON(indicator.Values.component)
}

// TradeCountIndicatorSerializationFromJSON 重建成交笔数指标。
func TradeCountIndicatorSerializationFromJSON(series *Series, jsonText string) (*TradeCountIndicator, error) {
	if series == nil {
		return nil, errors.New("成交笔数指标重建需要有效行情")
	}
	descriptor, err := ComponentSerializationParse(jsonText)
	if err != nil {
		return nil, err
	}
	if descriptor == nil || descriptor.typeName != "TradeCountIndicator" || len(descriptor.parameters) != 0 || len(descriptor.components) != 0 {
		return nil, errors.New("成交笔数指标描述符无效")
	}
	return NewTradeCountIndicator(series), nil
}

// FixedIndicatorSerializationToJSON 输出固定值指标的规范描述符。
func FixedIndicatorSerializationToJSON[T any](indicator *FixedIndicator[T]) (string, error) {
	if indicator == nil || indicator.component == nil {
		return "", errors.New("固定值指标缺少可序列化描述符")
	}
	return ComponentSerializationToJSON(indicator.component)
}

// FixedIndicatorSerializationFromJSON 按描述符重建数值型固定值指标。
func FixedIndicatorSerializationFromJSON(series *Series, jsonText string) (*FixedIndicator[num.Num], error) {
	if series == nil {
		return nil, errors.New("固定值指标重建需要有效行情")
	}
	descriptor, err := ComponentSerializationParse(jsonText)
	if err != nil {
		return nil, err
	}
	if descriptor == nil || descriptor.typeName != "FixedIndicator" || len(descriptor.components) != 0 {
		return nil, errors.New("固定值指标描述符无效")
	}
	values, err := serializationNumArrayParameter(series, descriptor, "values")
	if err != nil {
		return nil, err
	}
	return NewFixedIndicator(series, values...), nil
}
