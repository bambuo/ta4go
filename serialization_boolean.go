package ta

import "errors"

func registerCandleSerializationFactories() {
	for _, item := range []struct {
		typeName string
		build    func(*Series) Indicator
	}{
		{"CandleBodyIndicator", func(s *Series) Indicator { return NewCandleBodyIndicator(s).Indicator }},
		{"RealBodyIndicator", func(s *Series) Indicator { return NewRealBodyIndicator(s).Indicator }},
		{"CandleRangeIndicator", func(s *Series) Indicator { return NewCandleRangeIndicator(s).Indicator }},
		{"UpperShadowIndicator", func(s *Series) Indicator { return NewUpperShadowIndicator(s).Indicator }},
		{"LowerShadowIndicator", func(s *Series) Indicator { return NewLowerShadowIndicator(s).Indicator }},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			if err := serializationRequireNoPayload(descriptor); err != nil {
				return Indicator{}, err
			}
			return item.build(series), nil
		}
	}
}

// BooleanIndicatorSerializationToJSON 输出布尔指标保存的规范组件描述符。
func BooleanIndicatorSerializationToJSON(indicator Values[bool]) (string, error) {
	if indicator.component == nil {
		return "", errors.New("布尔指标缺少可序列化描述符")
	}
	return ComponentSerializationToJSON(indicator.component)
}

// BooleanIndicatorSerializationFromJSON 按序列化描述符重建 K 线布尔形态。
func BooleanIndicatorSerializationFromJSON(series *Series, jsonText string) (Values[bool], error) {
	if series == nil {
		return Values[bool]{}, errors.New("布尔指标重建需要有效行情")
	}
	descriptor, err := ComponentSerializationParse(jsonText)
	if err != nil {
		return Values[bool]{}, err
	}
	if descriptor == nil || !descriptor.hasType {
		return Values[bool]{}, errors.New("布尔指标描述符缺少类型")
	}
	if descriptor.typeName == "UpTrendIndicator" || descriptor.typeName == "DownTrendIndicator" {
		if len(descriptor.components) != 0 {
			return Values[bool]{}, errors.New("趋势方向指标不接受子组件")
		}
		unstable, ok := namedIntParameter(descriptor, "unstableBars")
		if !ok || unstable < 1 {
			return Values[bool]{}, errors.New("趋势方向指标的 unstableBars 无效")
		}
		strength, err := serializationFloatParameter(descriptor, "strengthThreshold", 25)
		if err != nil {
			return Values[bool]{}, err
		}
		if descriptor.typeName == "UpTrendIndicator" {
			return NewUpTrendIndicator(series, unstable, strength).Values, nil
		}
		return NewDownTrendIndicator(series, unstable, strength).Values, nil
	}
	if descriptor.typeName == "RenkoUpIndicator" || descriptor.typeName == "RenkoDownIndicator" || descriptor.typeName == "RenkoXIndicator" {
		return Values[bool]{}, indicatorSerializationUnsupportedReconstruction(descriptor.typeName)
	}
	switch descriptor.typeName {
	case "CrossIndicator":
		if serializationExpectComponents(descriptor, 2) != nil {
			return Values[bool]{}, errors.New("CrossIndicator 需要上下两个子指标")
		}
		up, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Values[bool]{}, err
		}
		low, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Values[bool]{}, err
		}
		return CrossIndicator(up, low), nil
	case "BooleanTransformIndicator", "ConvergenceDivergenceIndicator":
		return Values[bool]{}, indicatorSerializationUnsupportedReconstruction(descriptor.typeName)
	case "FractalHighIndicator", "FractalLowIndicator":
		if serializationExpectComponents(descriptor, 1) != nil {
			return Values[bool]{}, errors.New("分形确认指标需要一个子指标")
		}
		preceding, okPreceding := namedIntParameter(descriptor, "precedingBars")
		following, okFollowing := namedIntParameter(descriptor, "followingBars")
		if !okPreceding || !okFollowing || preceding < 1 || following < 1 {
			return Values[bool]{}, errors.New("分形确认指标的窗口参数无效")
		}
		source, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Values[bool]{}, err
		}
		if descriptor.typeName == "FractalHighIndicator" {
			return source.FractalHighConfirmation(preceding, following), nil
		}
		return source.FractalLowConfirmation(preceding, following), nil
	case "ZigZagPivotHighIndicator", "ZigZagPivotLowIndicator":
		if serializationExpectComponents(descriptor, 1) != nil {
			return Values[bool]{}, errors.New("ZigZag 枢轴指标需要一个状态子指标")
		}
		state, err := serializationDecodeZigZagState(series, descriptor.components[0])
		if err != nil {
			return Values[bool]{}, err
		}
		if descriptor.typeName == "ZigZagPivotHighIndicator" {
			result, err := NewZigZagPivotHighIndicator(state)
			if err != nil {
				return Values[bool]{}, err
			}
			return result.Values, nil
		}
		result, err := NewZigZagPivotLowIndicator(state)
		if err != nil {
			return Values[bool]{}, err
		}
		return result.Values, nil
	case "FixedBooleanIndicator":
		if len(descriptor.components) != 0 {
			return Values[bool]{}, errors.New("FixedBooleanIndicator 不接受子组件")
		}
		values, err := serializationBoolSlice(descriptor.parameters["values"])
		if err != nil {
			return Values[bool]{}, err
		}
		return NewFixedBooleanIndicator(series, values...), nil
	}
	pattern, ok := candlePatternFromTypeName(descriptor.typeName)
	if !ok {
		return Values[bool]{}, errors.New("未知布尔指标类型：" + descriptor.typeName)
	}
	if pattern == DarkCloud || pattern == Piercing {
		return Values[bool]{}, indicatorSerializationUnsupportedReconstruction(descriptor.typeName)
	}
	if len(descriptor.components) != 0 {
		return Values[bool]{}, errors.New("K 线形态不接受子组件")
	}
	config := DefaultCandleConfig()
	if period, ok := namedIntParameter(descriptor, "averagePeriod"); ok {
		config.Period = period
	}
	switch pattern {
	case Doji:
		value, err := serializationFloatParameter(descriptor, "rangeFactor", config.DojiFactor)
		if err != nil {
			return Values[bool]{}, err
		}
		config.DojiFactor = value
	case DarkCloudCover, PiercingLine:
		value, err := serializationFloatParameter(descriptor, "penetration", config.LinePenetration)
		if err != nil {
			return Values[bool]{}, err
		}
		config.LinePenetration = value
	case EveningStar, MorningStar:
		value, err := serializationFloatParameter(descriptor, "penetration", config.StarPenetration)
		if err != nil {
			return Values[bool]{}, err
		}
		config.StarPenetration = value
	}
	return candlePatternIndicator(series, pattern, config), nil
}

func candlePatternFromTypeName(typeName string) (CandlePattern, bool) {
	for pattern := BullishEngulfing; pattern <= ThreeWhiteSoldiers; pattern++ {
		if candlePatternTypeName(pattern) == typeName {
			return pattern, true
		}
	}
	return 0, false
}
