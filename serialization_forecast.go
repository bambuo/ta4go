package ta

import (
	"errors"
	"strings"
)

func forecastDriftModeName(mode EWMADriftMode) string {
	if mode == EWMADriftRollingMean {
		return "ROLLING_MEAN"
	}
	return "ZERO"
}

// ForecastIndicatorSerializationToJSON 输出预测状态或分布指标的规范描述符。
func ForecastIndicatorSerializationToJSON(source any) (string, error) {
	serializable, ok := source.(interface{ SerializationDescriptor() *ComponentDescriptor })
	if !ok || serializable == nil || serializable.SerializationDescriptor() == nil {
		return "", errors.New("预测指标缺少可序列化描述符")
	}
	return ComponentSerializationToJSON(serializable.SerializationDescriptor())
}

// ForecastIndicatorSerializationFromJSON 重建预测状态、分布或概率指标。
func ForecastIndicatorSerializationFromJSON(series *Series, jsonText string) (any, error) {
	if series == nil {
		return nil, errors.New("预测指标重建需要有效行情")
	}
	descriptor, err := ComponentSerializationParse(jsonText)
	if err != nil {
		return nil, err
	}
	if descriptor == nil || !descriptor.hasType {
		return nil, errors.New("预测指标描述符缺少类型")
	}
	switch descriptor.typeName {
	case "ChangePointProbabilityIndicator":
		return IndicatorSerializationFromJSON(series, jsonText)
	case "EwmaReturnForecastStateIndicator":
		initialization, ok := namedIntParameter(descriptor, "initializationBarCount")
		if !ok || initialization < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return nil, errors.New("EwmaReturnForecastStateIndicator 参数无效")
		}
		decay, err := serializationFloatParameter(descriptor, "decayFactor", 0)
		if err != nil || !(decay > 0 && decay < 1) {
			return nil, errors.New("EwmaReturnForecastStateIndicator 的 decayFactor 无效")
		}
		mode, err := parseForecastDriftMode(descriptor.parameters["driftMode"])
		if err != nil {
			return nil, err
		}
		returns, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return nil, err
		}
		return NewEWMAReturnForecastStateIndicatorWith(returns, initialization, decay, mode), nil
	case "KinematicKalmanForecastStateIndicator":
		if len(descriptor.parameters) != 0 || serializationExpectComponents(descriptor, 3) != nil {
			return nil, errors.New("KinematicKalmanForecastStateIndicator 参数无效")
		}
		value, err := serializationIndicatorChild(series, descriptor, 0)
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
		return NewKinematicKalmanForecastStateIndicatorWithNoise(value, process, measurement)
	case "RoughVolatilityForecastStateIndicator":
		if serializationExpectComponents(descriptor, 1) != nil {
			return nil, errors.New("RoughVolatilityForecastStateIndicator 需要一个子指标")
		}
		returns, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return nil, err
		}
		builder := NewRoughVolatilityForecastStateBuilder(returns)
		initialization, ok := namedIntParameter(descriptor, "initializationBarCount")
		if !ok {
			return nil, errors.New("粗波动状态缺少 initializationBarCount")
		}
		decay, err := serializationFloatParameter(descriptor, "decayFactor", 0)
		if err != nil {
			return nil, err
		}
		mode, err := parseForecastDriftMode(descriptor.parameters["driftMode"])
		if err != nil {
			return nil, err
		}
		roughness, okRoughness := namedIntParameter(descriptor, "roughnessWindow")
		volOfVol, okVol := namedIntParameter(descriptor, "volOfVolWindow")
		horizon, okHorizon := namedIntParameter(descriptor, "horizon")
		if !okRoughness || !okVol || !okHorizon {
			return nil, errors.New("粗波动状态窗口或期限缺失")
		}
		return builder.InitializationBarCount(initialization).DecayFactor(decay).DriftMode(mode).
			RoughnessWindow(roughness).VolOfVolWindow(volOfVol).Horizon(horizon).Build()
	case "OnlineChangePointForecastStateIndicator":
		if serializationExpectComponents(descriptor, 1) != nil {
			return nil, errors.New("OnlineChangePointForecastStateIndicator 需要一个子指标")
		}
		returns, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return nil, err
		}
		builder := NewOnlineChangePointForecastStateBuilder(returns)
		expected, err := serializationFloatParameter(descriptor, "expectedRunLength", 0)
		if err != nil {
			return nil, err
		}
		maximum, okMax := namedIntParameter(descriptor, "maximumRunLength")
		top, okTop := namedIntParameter(descriptor, "topRunLengthCount")
		minimum, okMin := namedIntParameter(descriptor, "minimumObservationCount")
		recent, okRecent := namedIntParameter(descriptor, "recentChangeWindow")
		if !okMax || !okTop || !okMin || !okRecent {
			return nil, errors.New("在线变点状态整型参数缺失")
		}
		priorKeys := []string{"priorMean", "priorMeanPrecision", "priorShape", "priorScale"}
		priors := make([]float64, len(priorKeys))
		for i, key := range priorKeys {
			priors[i], err = serializationFloatParameter(descriptor, key, 0)
			if err != nil {
				return nil, err
			}
		}
		return builder.ExpectedRunLength(expected).MaximumRunLength(maximum).TopRunLengthCount(top).
			MinimumObservationCount(minimum).RecentChangeWindow(recent).PriorMean(priors[0]).
			PriorMeanPrecision(priors[1]).PriorShape(priors[2]).PriorScale(priors[3]).Build()
	case "KinematicKalmanPriceForecastIndicator":
		horizon, ok := namedIntParameter(descriptor, "horizon")
		if !ok || horizon < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return nil, errors.New("KinematicKalmanPriceForecastIndicator 参数无效")
		}
		rebuilt, err := ForecastIndicatorSerializationFromJSON(series, ComponentSerializationToJSONNoError(descriptor.components[0]))
		if err != nil {
			return nil, err
		}
		state, ok := rebuilt.(KinematicForecastStateIndicator)
		if !ok {
			return nil, errors.New("KinematicKalmanPriceForecastIndicator 的状态子指标类型无效")
		}
		return NewKinematicKalmanPriceForecastIndicator(state, horizon)
	case "EmpiricalElliottWaveForecastIndicator":
		return nil, indicatorSerializationUnsupportedReconstruction(descriptor.typeName)
	case "ElliottSwingIndicator":
		degree, err := parseElliottDegree(valueToString(descriptor.parameters["degree"]))
		if err != nil || serializationExpectComponents(descriptor, 2) != nil {
			return nil, errors.New("ElliottSwingIndicator 参数无效")
		}
		high, err := serializationDecodeRecentFractal(series, descriptor.components[0], true)
		if err != nil {
			return nil, err
		}
		low, err := serializationDecodeRecentFractal(series, descriptor.components[1], false)
		if err != nil {
			return nil, err
		}
		return NewElliottSwingIndicatorFromPair(SwingPair{Highs: high, Lows: low}, degree), nil
	case "ElliottWaveCountIndicator", "ElliottChannelIndicator", "ElliottRatioIndicator", "ElliottPhaseIndicator":
		if len(descriptor.parameters) != 0 || serializationExpectComponents(descriptor, 1) != nil {
			return nil, errors.New("Elliott 指标需要一个摆动子指标")
		}
		rebuilt, err := ForecastIndicatorSerializationFromJSON(series, ComponentSerializationToJSONNoError(descriptor.components[0]))
		if err != nil {
			return nil, err
		}
		swing, ok := rebuilt.(*ElliottSwingIndicator)
		if !ok {
			return nil, errors.New("Elliott 摆动子指标类型无效")
		}
		switch descriptor.typeName {
		case "ElliottWaveCountIndicator":
			return NewElliottWaveCountIndicator(swing), nil
		case "ElliottChannelIndicator":
			return NewElliottChannelIndicator(swing), nil
		case "ElliottRatioIndicator":
			return NewElliottRatioIndicator(swing), nil
		default:
			return NewElliottPhaseIndicator(swing), nil
		}
	case "ElliottInvalidationIndicator":
		if len(descriptor.parameters) != 0 || serializationExpectComponents(descriptor, 1) != nil {
			return nil, errors.New("ElliottInvalidationIndicator 需要一个阶段子指标")
		}
		rebuilt, err := ForecastIndicatorSerializationFromJSON(series, ComponentSerializationToJSONNoError(descriptor.components[0]))
		if err != nil {
			return nil, err
		}
		phase, ok := rebuilt.(*ElliottPhaseIndicator)
		if !ok {
			return nil, errors.New("Elliott 阶段子指标类型无效")
		}
		return NewElliottInvalidationIndicator(phase), nil
	case "ElliottScenarioIndicator":
		if len(descriptor.parameters) != 0 || serializationExpectComponents(descriptor, 2) != nil {
			return nil, errors.New("ElliottScenarioIndicator 需要摆动和通道两个子指标")
		}
		swingRebuilt, err := ForecastIndicatorSerializationFromJSON(series, ComponentSerializationToJSONNoError(descriptor.components[0]))
		if err != nil {
			return nil, err
		}
		swing, ok := swingRebuilt.(*ElliottSwingIndicator)
		if !ok {
			return nil, errors.New("Elliott 情景的摆动子指标类型无效")
		}
		channelRebuilt, err := ForecastIndicatorSerializationFromJSON(series, ComponentSerializationToJSONNoError(descriptor.components[1]))
		if err != nil {
			return nil, err
		}
		channel, ok := channelRebuilt.(*ElliottChannelIndicator)
		if !ok {
			return nil, errors.New("Elliott 情景的通道子指标类型无效")
		}
		return NewElliottScenarioIndicatorWithChannel(swing, channel), nil
	case "ElliottTrendBiasIndicator":
		if serializationExpectComponents(descriptor, 1) != nil {
			return nil, errors.New("ElliottTrendBiasIndicator 需要一个情景子指标")
		}
		threshold, err := serializationFloatParameter(descriptor, "neutralThreshold", ElliottDefaultNeutralThreshold)
		if err != nil {
			return nil, err
		}
		scenarioRebuilt, err := ForecastIndicatorSerializationFromJSON(series, ComponentSerializationToJSONNoError(descriptor.components[0]))
		if err != nil {
			return nil, err
		}
		scenarios, ok := scenarioRebuilt.(*ElliottScenarioIndicator)
		if !ok {
			return nil, errors.New("Elliott 趋势偏差的情景子指标类型无效")
		}
		return NewElliottTrendBiasIndicatorWithThreshold(scenarios, threshold), nil
	case "LPPLFitIndicator":
		if serializationExpectComponents(descriptor, 1) != nil {
			return nil, errors.New("LPPLFitIndicator 需要一个价格子指标")
		}
		profile, err := serializationDecodeLPPLProfile(descriptor)
		if err != nil {
			return nil, err
		}
		price, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return nil, err
		}
		return NewLPPLFitIndicator(price, profile), nil
	case "LPPLSConfidenceScanIndicator":
		minWindow, okMin := namedIntParameter(descriptor, "minWindow")
		maxWindow, okMax := namedIntParameter(descriptor, "maxWindow")
		step, okStep := namedIntParameter(descriptor, "windowStep")
		if !okMin || !okMax || !okStep || serializationExpectComponents(descriptor, 1) != nil {
			return nil, errors.New("LPPLSConfidenceScanIndicator 参数无效")
		}
		price, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return nil, err
		}
		return NewLPPLSConfidenceScanIndicator(price, minWindow, maxWindow, step), nil
	case "MonteCarloReturnProjectionIndicator", "MonteCarloPriceForecastIndicator", "LognormalApproximationPriceForecastIndicator",
		"AnalogReturnProjectionIndicator", "RollingConformalForecastProjectionIndicator", "CustomMonteCarloPriceForecastIndicator":
		return nil, indicatorSerializationUnsupportedReconstruction(descriptor.typeName)
	default:
		return nil, errors.New("未知预测指标类型：" + descriptor.typeName)
	}
}

func parseForecastDriftMode(raw any) (EWMADriftMode, error) {
	switch strings.ToUpper(valueToString(raw)) {
	case "ZERO":
		return EWMADriftZero, nil
	case "ROLLING_MEAN":
		return EWMADriftRollingMean, nil
	default:
		return 0, errors.New("预测漂移模式无效")
	}
}

func parseElliottDegree(raw string) (ElliottDegree, error) {
	target := strings.ToUpper(strings.TrimSpace(raw))
	for degree := ElliottGrandSupercycle; degree <= ElliottSubMinuette; degree++ {
		if degree.String() == target {
			return degree, nil
		}
	}
	return 0, errors.New("Elliott 级别无效")
}

func serializationDecodeRecentFractal(series *Series, descriptor *ComponentDescriptor, high bool) (*SwingIndicator, error) {
	expectedType := "RecentFractalSwingLowIndicator"
	precedingKey, followingKey := "precedingHigherBars", "followingHigherBars"
	if high {
		expectedType = "RecentFractalSwingHighIndicator"
		precedingKey, followingKey = "precedingLowerBars", "followingLowerBars"
	}
	if descriptor == nil || descriptor.typeName != expectedType || serializationExpectComponents(descriptor, 1) != nil {
		return nil, errors.New("近期分形摆动描述符类型无效")
	}
	preceding, okPreceding := namedIntParameter(descriptor, precedingKey)
	following, okFollowing := namedIntParameter(descriptor, followingKey)
	allowed, _ := namedIntParameter(descriptor, "allowedEqualBars")
	if !okPreceding || !okFollowing || preceding < 1 || following < 0 || allowed < 0 {
		return nil, errors.New("近期分形摆动窗口无效")
	}
	price, err := serializationIndicatorChild(series, descriptor, 0)
	if err != nil {
		return nil, err
	}
	if high {
		return price.FractalHigh(preceding, following, allowed), nil
	}
	return price.FractalLow(preceding, following, allowed), nil
}

func ComponentSerializationToJSONNoError(descriptor *ComponentDescriptor) string {
	text, err := ComponentSerializationToJSON(descriptor)
	if err != nil {
		panic(err)
	}
	return text
}

func registerForecastSerializationFactories() {
	registerLPPLSerializationFactories()
	for _, item := range []struct {
		typeName string
		build    func(*Series, *ElliottScenarioIndicator, *ComponentDescriptor) (Indicator, error)
	}{
		{"ElliottProjectionIndicator", func(_ *Series, scenarios *ElliottScenarioIndicator, _ *ComponentDescriptor) (Indicator, error) {
			return NewElliottProjectionIndicator(scenarios).Indicator(), nil
		}},
		{"ElliottInvalidationLevelIndicator", func(_ *Series, scenarios *ElliottScenarioIndicator, descriptor *ComponentDescriptor) (Indicator, error) {
			mode := InvalidationPrimary
			switch valueToString(descriptor.parameters["mode"]) {
			case "PRIMARY":
			case "CONSERVATIVE":
				mode = InvalidationConservative
			case "AGGRESSIVE":
				mode = InvalidationAggressive
			default:
				return Indicator{}, errors.New("ElliottInvalidationLevelIndicator 的 mode 无效")
			}
			return NewElliottInvalidationLevelIndicatorWithMode(scenarios, mode).Indicator(), nil
		}},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			if serializationExpectComponents(descriptor, 1) != nil {
				return Indicator{}, errors.New("Elliott 指标需要一个情景子指标")
			}
			rebuilt, err := ForecastIndicatorSerializationFromJSON(series, ComponentSerializationToJSONNoError(descriptor.components[0]))
			if err != nil {
				return Indicator{}, err
			}
			scenarios, ok := rebuilt.(*ElliottScenarioIndicator)
			if !ok {
				return Indicator{}, errors.New("Elliott 情景子指标类型无效")
			}
			return item.build(series, scenarios, descriptor)
		}
	}
	serializationFactories.indicators["ChangePointProbabilityIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("ChangePointProbabilityIndicator 需要一个观测子指标")
		}
		expected, err := serializationFloatParameter(descriptor, "expectedRunLength", 0)
		if err != nil {
			return Indicator{}, err
		}
		maximum, okMax := namedIntParameter(descriptor, "maximumRunLength")
		recent, okRecent := namedIntParameter(descriptor, "recentRunLength")
		if !okMax || !okRecent {
			return Indicator{}, errors.New("ChangePointProbabilityIndicator 参数缺失")
		}
		observation, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		indicator, err := NewChangePointProbabilityIndicator(observation, expected, maximum, recent)
		if err != nil {
			return Indicator{}, err
		}
		return indicator.Indicator(), nil
	}
}
