package ta

import (
	"errors"
	"fmt"
	"strconv"
)

func serializationBoolParameter(descriptor *ComponentDescriptor, key string) (bool, error) {
	value, ok := descriptor.parameters[key]
	if !ok {
		return false, fmt.Errorf("%s 缺少参数 %s", descriptor.typeName, key)
	}
	switch typed := value.(type) {
	case bool:
		return typed, nil
	case string:
		parsed, err := strconv.ParseBool(typed)
		if err != nil {
			return false, fmt.Errorf("%s 的 %s 不是布尔值：%s", descriptor.typeName, key, typed)
		}
		return parsed, nil
	default:
		return false, fmt.Errorf("%s 的 %s 不是布尔值", descriptor.typeName, key)
	}
}

func buildCorrentropyFilter(series *Series, descriptor *ComponentDescriptor) (*CorrentropyKalmanFilterIndicator, error) {
	if descriptor == nil || descriptor.typeName != "CorrentropyKalmanFilterIndicator" || serializationExpectComponents(descriptor, 3) != nil {
		return nil, errors.New("CorrentropyKalmanFilterIndicator 需要观测值、过程噪声和测量噪声三个子指标")
	}
	bandwidth, err := serializationNumParameter(series, descriptor, "kernelBandwidth")
	if err != nil {
		return nil, err
	}
	source, err := serializationIndicatorChild(series, descriptor, 0)
	if err != nil {
		return nil, err
	}
	process, err := serializationIndicatorChild(series, descriptor, 1)
	if err != nil {
		return nil, err
	}
	measurement, err := serializationIndicatorChild(series, descriptor, 2)
	if err != nil {
		return nil, err
	}
	return NewCorrentropyKalmanFilterIndicator(source, process, measurement, bandwidth)
}

func registerGroup2SerializationFactories() {
	serializationFactories.indicators["GatorOscillatorIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if serializationExpectComponents(descriptor, 3) != nil {
			return Indicator{}, errors.New("GatorOscillatorIndicator 需要颌、齿、唇三个子指标")
		}
		upper, err := serializationBoolParameter(descriptor, "upperHistogram")
		if err != nil {
			return Indicator{}, err
		}
		jaw, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		teeth, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		lips, err := serializationIndicatorChild(series, descriptor, 2)
		if err != nil {
			return Indicator{}, err
		}
		result, err := NewGatorOscillatorIndicator(jaw, teeth, lips, upper)
		if err != nil {
			return Indicator{}, err
		}
		return result.Indicator, nil
	}
	serializationFactories.indicators["CorrentropyKalmanFilterIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		result, err := buildCorrentropyFilter(series, descriptor)
		if err != nil {
			return Indicator{}, err
		}
		return result.Indicator, nil
	}
	for _, item := range []struct {
		typeName string
		view     func(*CorrentropyKalmanFilterIndicator) Indicator
	}{
		{"CorrentropyKalmanResidualIndicator", func(x *CorrentropyKalmanFilterIndicator) Indicator { return x.Residual().Indicator }},
		{"CorrentropyKalmanWeightIndicator", func(x *CorrentropyKalmanFilterIndicator) Indicator { return x.MeasurementWeight().Indicator }},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			if serializationExpectComponents(descriptor, 1) != nil {
				return Indicator{}, fmt.Errorf("%s 需要一个滤波器子指标", descriptor.typeName)
			}
			child, err := ComponentSerializationParse(ComponentSerializationToJSONNoError(descriptor.components[0]))
			if err != nil {
				return Indicator{}, err
			}
			filter, err := buildCorrentropyFilter(series, child)
			if err != nil {
				return Indicator{}, err
			}
			return item.view(filter), nil
		}
	}
	serializationFactories.indicators["KinematicKalmanFilterIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if len(descriptor.parameters) != 0 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("KinematicKalmanFilterIndicator 需要一个状态子指标")
		}
		rebuilt, err := ForecastIndicatorSerializationFromJSON(series, ComponentSerializationToJSONNoError(descriptor.components[0]))
		if err != nil {
			return Indicator{}, err
		}
		state, ok := rebuilt.(KinematicForecastStateIndicator)
		if !ok {
			return Indicator{}, errors.New("KinematicKalmanFilterIndicator 的状态子指标类型无效")
		}
		result, err := newKinematicKalmanFilterFromState(state)
		if err != nil {
			return Indicator{}, err
		}
		return result.Indicator, nil
	}
	for _, item := range []struct {
		typeName string
		build    func(Indicator, *ComponentDescriptor) (Indicator, error)
	}{
		{"RoofingFilterIndicator", func(source Indicator, descriptor *ComponentDescriptor) (Indicator, error) {
			highPass, okHigh := namedIntParameter(descriptor, "highPassPeriod")
			lowPass, okLow := namedIntParameter(descriptor, "lowPassPeriod")
			if !okHigh || !okLow || highPass < 3 || lowPass < 2 || lowPass >= highPass {
				return Indicator{}, errors.New("RoofingFilterIndicator 周期参数无效")
			}
			return NewRoofingFilterIndicator(source, highPass, lowPass).Indicator, nil
		}},
		{"SuperSmootherIndicator", func(source Indicator, descriptor *ComponentDescriptor) (Indicator, error) {
			period, ok := namedIntParameter(descriptor, "period")
			if !ok || period < 2 {
				return Indicator{}, errors.New("SuperSmootherIndicator 的 period 无效")
			}
			return NewSuperSmootherIndicator(source, period).Indicator, nil
		}},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			if serializationExpectComponents(descriptor, 1) != nil {
				return Indicator{}, fmt.Errorf("%s 需要一个子指标", descriptor.typeName)
			}
			source, err := serializationIndicatorChild(series, descriptor, 0)
			if err != nil {
				return Indicator{}, err
			}
			return item.build(source, descriptor)
		}
	}
	serializationFactories.indicators["IchimokuLineIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		barCount, ok := namedIntParameter(descriptor, "barCount")
		if !ok || barCount < 1 || len(descriptor.components) != 0 {
			return Indicator{}, errors.New("IchimokuLineIndicator 的 barCount 无效")
		}
		return NewIchimokuLineIndicator(series, barCount), nil
	}
	serializationFactories.indicators["VolatilityNormalizedMACDIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("VolatilityNormalizedMACDIndicator 需要一个价格子指标")
		}
		fast, okFast := namedIntParameter(descriptor, "fastBarCount")
		slow, okSlow := namedIntParameter(descriptor, "slowBarCount")
		atr, okATR := namedIntParameter(descriptor, "atrBarCount")
		signal, okSignal := namedIntParameter(descriptor, "defaultSignalBarCount")
		if !okFast || !okSlow || !okATR || !okSignal || fast < 1 || slow < fast || atr < 1 || signal < 1 {
			return Indicator{}, errors.New("VolatilityNormalizedMACDIndicator 周期参数无效")
		}
		scale, err := serializationNumParameter(series, descriptor, "scaleFactor")
		if err != nil {
			return Indicator{}, err
		}
		source, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return NewVolatilityNormalizedMACDIndicator(source, fast, slow, atr, signal, scale).Line, nil
	}
}

// MACDVMomentumStateIndicatorSerializationToJSON 输出 MACD-V 动量状态指标的规范描述符。
func MACDVMomentumStateIndicatorSerializationToJSON(indicator *MACDVMomentumStateIndicator) (string, error) {
	if indicator == nil || indicator.Values.component == nil {
		return "", errors.New("MACD-V 动量状态指标缺少可序列化描述符")
	}
	return ComponentSerializationToJSON(indicator.Values.component)
}

// MACDVMomentumStateIndicatorSerializationFromJSON 重建 MACD-V 动量状态指标。
func MACDVMomentumStateIndicatorSerializationFromJSON(series *Series, jsonText string) (*MACDVMomentumStateIndicator, error) {
	if series == nil {
		return nil, errors.New("MACD-V 动量状态指标重建需要有效行情")
	}
	descriptor, err := ComponentSerializationParse(jsonText)
	if err != nil {
		return nil, err
	}
	if descriptor == nil || descriptor.typeName != "MACDVMomentumStateIndicator" || serializationExpectComponents(descriptor, 1) != nil {
		return nil, errors.New("MACD-V 动量状态指标描述符无效")
	}
	positiveRange, err := serializationNumParameter(series, descriptor, "positiveRangeThreshold")
	if err != nil {
		return nil, err
	}
	positiveRisk, err := serializationNumParameter(series, descriptor, "positiveRiskThreshold")
	if err != nil {
		return nil, err
	}
	negativeRange, err := serializationNumParameter(series, descriptor, "negativeRangeThreshold")
	if err != nil {
		return nil, err
	}
	negativeRisk, err := serializationNumParameter(series, descriptor, "negativeRiskThreshold")
	if err != nil {
		return nil, err
	}
	source, err := serializationIndicatorChild(series, descriptor, 0)
	if err != nil {
		return nil, err
	}
	profile := MACDVMomentumProfile{PositiveRange: positiveRange, PositiveRisk: positiveRisk, NegativeRange: negativeRange, NegativeRisk: negativeRisk}
	profile.validate()
	return NewMACDVMomentumStateIndicator(source, profile), nil
}
