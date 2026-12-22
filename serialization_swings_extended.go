package ta

import (
	"errors"
	"math"
)

func serializationDecodeZigZagState(series *Series, descriptor *ComponentDescriptor) (*ZigZagIndicator, error) {
	if descriptor == nil || descriptor.typeName != "ZigZagStateIndicator" || len(descriptor.parameters) != 0 {
		return nil, errors.New("ZigZagStateIndicator 描述符无效")
	}
	if err := serializationExpectComponents(descriptor, 4); err != nil {
		return nil, errors.New("ZigZagStateIndicator 需要高点、低点、确认价格和反转阈值四个子指标")
	}
	high, err := serializationIndicatorChild(series, descriptor, 0)
	if err != nil {
		return nil, err
	}
	low, err := serializationIndicatorChild(series, descriptor, 1)
	if err != nil {
		return nil, err
	}
	confirmation, err := serializationIndicatorChild(series, descriptor, 2)
	if err != nil {
		return nil, err
	}
	reversal, err := serializationIndicatorChild(series, descriptor, 3)
	if err != nil {
		return nil, err
	}
	return high.ZigZagWith(low, confirmation, reversal), nil
}

// ZigZagStateIndicatorSerializationToJSON 输出 ZigZag 状态指标的规范描述符。
func ZigZagStateIndicatorSerializationToJSON(indicator *ZigZagIndicator) (string, error) {
	if indicator == nil {
		return "", errors.New("ZigZag 状态指标不能为空")
	}
	return ComponentSerializationToJSON(indicator.SerializationDescriptor())
}

// ZigZagStateIndicatorSerializationFromJSON 按描述符重建 ZigZag 状态指标。
func ZigZagStateIndicatorSerializationFromJSON(series *Series, jsonText string) (*ZigZagIndicator, error) {
	if series == nil {
		return nil, errors.New("ZigZag 状态指标重建需要有效行情")
	}
	descriptor, err := ComponentSerializationParse(jsonText)
	if err != nil {
		return nil, err
	}
	return serializationDecodeZigZagState(series, descriptor)
}

func registerSwingSerializationFactories() {
	for _, item := range []struct {
		typeName string
		high     bool
	}{
		{"RecentFractalSwingHighIndicator", true},
		{"RecentFractalSwingLowIndicator", false},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			swing, err := serializationDecodeRecentFractal(series, descriptor, item.high)
			if err != nil {
				return Indicator{}, err
			}
			return swing.Indicator(), nil
		}
	}
	for _, item := range []struct {
		typeName string
		high     bool
	}{
		{"RecentProminenceSwingHighIndicator", true},
		{"RecentProminenceSwingLowIndicator", false},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			if serializationExpectComponents(descriptor, 2) != nil {
				return Indicator{}, errors.New("突显摆动指标需要最低幅度与价格两个子指标")
			}
			lookback, okLookback := namedIntParameter(descriptor, "lookbackBars")
			confirmation, okConfirmation := namedIntParameter(descriptor, "confirmationBars")
			allowed, okAllowed := namedIntParameter(descriptor, "allowedEqualBars")
			atrPeriod, okATR := namedIntParameter(descriptor, "atrPeriod")
			minimumProminence, err := serializationFloatParameter(descriptor, "minAtrProminence", 0)
			if !okLookback || !okConfirmation || !okAllowed || !okATR || err != nil || lookback < 1 || confirmation < 1 || allowed < 0 || atrPeriod < 1 || math.IsNaN(minimumProminence) || math.IsInf(minimumProminence, 0) || minimumProminence < 0 {
				return Indicator{}, errors.New("突显摆动指标参数无效")
			}
			minimum, err := serializationIndicatorChild(series, descriptor, 0)
			if err != nil {
				return Indicator{}, err
			}
			price, err := serializationIndicatorChild(series, descriptor, 1)
			if err != nil {
				return Indicator{}, err
			}
			config := ProminenceConfig{LookbackBars: lookback, ConfirmationBars: confirmation, AllowedEqualBars: allowed, ATRPeriod: atrPeriod, MinATRProminence: minimumProminence}
			if item.high {
				return price.ProminenceHigh(minimum, config).Indicator(), nil
			}
			return price.ProminenceLow(minimum, config).Indicator(), nil
		}
	}
	for _, item := range []struct {
		typeName string
		high     bool
	}{
		{"RecentZigZagSwingHighIndicator", true},
		{"RecentZigZagSwingLowIndicator", false},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			if len(descriptor.parameters) != 0 || serializationExpectComponents(descriptor, 2) != nil {
				return Indicator{}, errors.New("最近 ZigZag 摆动指标需要状态与价格两个子指标")
			}
			state, err := serializationDecodeZigZagState(series, descriptor.components[0])
			if err != nil {
				return Indicator{}, err
			}
			price, err := serializationIndicatorChild(series, descriptor, 1)
			if err != nil {
				return Indicator{}, err
			}
			return newRecentZigZagIndicator(state, price, item.high).Indicator(), nil
		}
	}
	serializationFactories.indicators["SwingPointMarkerIndicator"] = func(_ *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		return Indicator{}, indicatorSerializationUnsupportedReconstruction(descriptor.typeName)
	}
}
