package ta

import "errors"

func serializationDecodeLPPLProfile(descriptor *ComponentDescriptor) (LPPLCalibrationProfile, error) {
	profile := LPPLCalibrationProfile{}
	keys := []string{"window", "minM", "maxM", "mSteps", "minOmega", "maxOmega", "omegaSteps", "minCriticalOffset", "maxCriticalOffset", "criticalOffsetStep", "maxEvaluations", "minRSquared"}
	for _, key := range keys {
		if _, ok := descriptor.parameters[key]; !ok {
			return LPPLCalibrationProfile{}, errors.New("LPPL 配置缺少参数：" + key)
		}
	}
	var err error
	profile.Window, _ = namedIntParameter(descriptor, "window")
	profile.MinM, err = serializationFloatParameter(descriptor, "minM", 0)
	if err != nil {
		return LPPLCalibrationProfile{}, err
	}
	profile.MaxM, err = serializationFloatParameter(descriptor, "maxM", 0)
	if err != nil {
		return LPPLCalibrationProfile{}, err
	}
	profile.MSteps, _ = namedIntParameter(descriptor, "mSteps")
	profile.MinOmega, err = serializationFloatParameter(descriptor, "minOmega", 0)
	if err != nil {
		return LPPLCalibrationProfile{}, err
	}
	profile.MaxOmega, err = serializationFloatParameter(descriptor, "maxOmega", 0)
	if err != nil {
		return LPPLCalibrationProfile{}, err
	}
	profile.OmegaSteps, _ = namedIntParameter(descriptor, "omegaSteps")
	profile.MinCriticalOffset, _ = namedIntParameter(descriptor, "minCriticalOffset")
	profile.MaxCriticalOffset, _ = namedIntParameter(descriptor, "maxCriticalOffset")
	profile.CriticalOffsetStep, _ = namedIntParameter(descriptor, "criticalOffsetStep")
	profile.MaxEvaluations, _ = namedIntParameter(descriptor, "maxEvaluations")
	profile.MinRSquared, err = serializationFloatParameter(descriptor, "minRSquared", 0)
	if err != nil {
		return LPPLCalibrationProfile{}, err
	}
	return NewLPPLCalibrationProfile(profile.Window, profile.MinM, profile.MaxM, profile.MSteps, profile.MinOmega, profile.MaxOmega,
		profile.OmegaSteps, profile.MinCriticalOffset, profile.MaxCriticalOffset, profile.CriticalOffsetStep, profile.MaxEvaluations, profile.MinRSquared)
}

func serializationDecodeLPPLBubble(raw any) (LPPLSBubble, error) {
	switch valueToString(raw) {
	case "POSITIVE":
		return LPPLPositive, nil
	case "NEGATIVE":
		return LPPLNegative, nil
	default:
		return 0, errors.New("LPPL 泡沫方向无效")
	}
}

func registerLPPLSerializationFactories() {
	serializationFactories.indicators["LPPLResidualIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("LPPLResidualIndicator 需要一个价格子指标")
		}
		profile, err := serializationDecodeLPPLProfile(descriptor)
		if err != nil {
			return Indicator{}, err
		}
		price, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return NewLPPLResidualIndicator(price, profile).Indicator, nil
	}
	for _, item := range []struct {
		typeName string
		build    func(Values[LPPLSConfidence], LPPLSBubble) Indicator
	}{
		{"LPPLSConfidenceIndicator", func(source Values[LPPLSConfidence], bubble LPPLSBubble) Indicator {
			return NewLPPLSConfidenceIndicator(source, bubble).Indicator()
		}},
		{"LPPLSCriticalTimeProximityIndicator", func(source Values[LPPLSConfidence], bubble LPPLSBubble) Indicator {
			return NewLPPLSCriticalTimeProximityIndicator(source, bubble).Indicator()
		}},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			if serializationExpectComponents(descriptor, 1) != nil {
				return Indicator{}, errors.New("LPPL 置信度指标需要一个扫描子指标")
			}
			bubble, err := serializationDecodeLPPLBubble(descriptor.parameters["bubble"])
			if err != nil {
				return Indicator{}, err
			}
			childText := ComponentSerializationToJSONNoError(descriptor.components[0])
			rebuilt, err := ForecastIndicatorSerializationFromJSON(series, childText)
			if err != nil {
				return Indicator{}, err
			}
			scan, ok := rebuilt.(*LPPLSConfidenceScanIndicator)
			if !ok {
				return Indicator{}, errors.New("LPPL 置信度子指标类型无效")
			}
			return item.build(scan.Results(), bubble), nil
		}
	}
}
