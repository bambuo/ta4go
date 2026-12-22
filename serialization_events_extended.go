package ta

import (
	"errors"
	"fmt"
	"strings"
)

func serializationBooleanChild(series *Series, descriptor *ComponentDescriptor, index int) (Values[bool], error) {
	if descriptor == nil || index < 0 || index >= len(descriptor.components) || descriptor.components[index] == nil {
		return Values[bool]{}, fmt.Errorf("缺少第 %d 个布尔子指标", index)
	}
	return BooleanIndicatorSerializationFromJSON(series, ComponentSerializationToJSONNoError(descriptor.components[index]))
}

func registerEventSerializationFactories() {
	serializationFactories.indicators["DynamicTimeWarpingDistanceIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if serializationExpectComponents(descriptor, 2) != nil {
			return Indicator{}, errors.New("DynamicTimeWarpingDistanceIndicator 需要两个数值子指标")
		}
		barCount, ok := namedIntParameter(descriptor, "barCount")
		radius, okRadius := namedIntParameter(descriptor, "radius")
		unconstrained, err := serializationBoolParameter(descriptor, "unconstrained")
		if !ok || !okRadius || err != nil || barCount < 1 || radius < 0 || unconstrained && radius != 0 {
			return Indicator{}, errors.New("DynamicTimeWarpingDistanceIndicator 参数无效")
		}
		cfg := DTWConfig{Radius: radius, Unrestricted: unconstrained}
		switch strings.ToUpper(valueToString(descriptor.parameters["normalization"])) {
		case "NONE":
		case "Z_SCORE":
			cfg.Standardize = true
		default:
			return Indicator{}, errors.New("DynamicTimeWarpingDistanceIndicator 的 normalization 无效")
		}
		switch strings.ToUpper(valueToString(descriptor.parameters["localDistance"])) {
		case "ABSOLUTE":
		case "SQUARED":
			cfg.Squared = true
		default:
			return Indicator{}, errors.New("DynamicTimeWarpingDistanceIndicator 的 localDistance 无效")
		}
		switch strings.ToUpper(valueToString(descriptor.parameters["pathCostNormalization"])) {
		case "NONE":
		case "BY_PATH_LENGTH":
			cfg.ByPathLength = true
		default:
			return Indicator{}, errors.New("DynamicTimeWarpingDistanceIndicator 的 pathCostNormalization 无效")
		}
		first, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		second, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		return first.DynamicTimeWarping(second, barCount, cfg), nil
	}
	serializationFactories.indicators["RegimeSegmentedCorrelationIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		barCount, ok := namedIntParameter(descriptor, "barCount")
		if !ok || barCount < 2 || serializationExpectComponents(descriptor, 3) != nil {
			return Indicator{}, errors.New("RegimeSegmentedCorrelationIndicator 参数无效")
		}
		first, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		second, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		regime, err := serializationBooleanChild(series, descriptor, 2)
		if err != nil {
			return Indicator{}, err
		}
		return first.RegimeCorrelation(second, regime, barCount), nil
	}
	serializationFactories.indicators["EventSynchronizationIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		barCount, okCount := namedIntParameter(descriptor, "barCount")
		lead, okLead := namedIntParameter(descriptor, "maxLeadBars")
		lag, okLag := namedIntParameter(descriptor, "maxLagBars")
		if !okCount || !okLead || !okLag || barCount < 1 || lead < 0 || lag < 0 || serializationExpectComponents(descriptor, 2) != nil {
			return Indicator{}, errors.New("EventSynchronizationIndicator 参数无效")
		}
		predicted, err := serializationBooleanChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		reference, err := serializationBooleanChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		result, err := NewEventSynchronizationIndicator(predicted, reference, barCount, lead, lag)
		if err != nil {
			return Indicator{}, err
		}
		return result.Indicator, nil
	}
	serializationFactories.indicators["EdgeDecaySlopeIndicator"] = func(_ *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		return Indicator{}, indicatorSerializationUnsupportedReconstruction(descriptor.typeName)
	}
}
