package ta

import "errors"

func registerStatisticsSerializationFactories() {
	pairedInt := func(typeName string, apply func(Indicator, Indicator, int) Indicator) {
		serializationFactories.indicators[typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			count, ok := namedIntParameter(descriptor, "barCount")
			if !ok || count < 1 || serializationExpectComponents(descriptor, 2) != nil {
				return Indicator{}, errors.New("双指标统计量需要正的 barCount 和两个子指标")
			}
			first, err := serializationIndicatorChild(series, descriptor, 0)
			if err != nil {
				return Indicator{}, err
			}
			second, err := serializationIndicatorChild(series, descriptor, 1)
			if err != nil {
				return Indicator{}, err
			}
			return apply(first, second, count), nil
		}
	}
	pairedInt("CovarianceIndicator", func(x, y Indicator, n int) Indicator { return x.Covariance(y, n) })
	pairedInt("PearsonCorrelationIndicator", func(x, y Indicator, n int) Indicator { return x.PearsonCorrelation(y, n) })
	pairedInt("SpearmanRankCorrelationIndicator", func(x, y Indicator, n int) Indicator { return x.SpearmanRankCorrelation(y, n) })
	pairedInt("KendallTauIndicator", func(x, y Indicator, n int) Indicator { return x.KendallTau(y, n) })
	pairedInt("DistanceCorrelationIndicator", func(x, y Indicator, n int) Indicator { return x.DistanceCorrelation(y, n) })

	serializationFactories.indicators["CorrelationCoefficientIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 2) != nil {
			return Indicator{}, errors.New("CorrelationCoefficientIndicator 需要正的 barCount 和两个子指标")
		}
		kind, err := serializationSampleType(descriptor)
		if err != nil {
			return Indicator{}, err
		}
		first, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		second, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		return first.CorrelationCoefficient(second, count, kind), nil
	}

	serializationFactories.indicators["MutualInformationIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, okCount := namedIntParameter(descriptor, "barCount")
		bins, okBins := namedIntParameter(descriptor, "binCount")
		if !okCount || !okBins || count < 1 || bins < 2 || serializationExpectComponents(descriptor, 2) != nil {
			return Indicator{}, errors.New("MutualInformationIndicator 参数无效")
		}
		first, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		second, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		return first.MutualInformation(second, count, bins), nil
	}

	serializationFactories.indicators["LaggedCorrelationIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, okCount := namedIntParameter(descriptor, "barCount")
		lag, okLag := namedIntParameter(descriptor, "lag")
		if !okCount || !okLag || count < 1 || serializationExpectComponents(descriptor, 2) != nil {
			return Indicator{}, errors.New("LaggedCorrelationIndicator 参数无效")
		}
		first, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		second, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		return first.LaggedCorrelation(second, count, lag), nil
	}

	serializationFactories.indicators["LeadLagCorrelationIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, okCount := namedIntParameter(descriptor, "barCount")
		minimum, okMinimum := namedIntParameter(descriptor, "minimumLag")
		maximum, okMaximum := namedIntParameter(descriptor, "maximumLag")
		if !okCount || !okMinimum || !okMaximum || count < 1 || minimum > maximum || serializationExpectComponents(descriptor, 2) != nil {
			return Indicator{}, errors.New("LeadLagCorrelationIndicator 参数无效")
		}
		policy := MaximumCorrelation
		switch valueToString(descriptor.parameters["selectionPolicy"]) {
		case "MAXIMUM_CORRELATION":
		case "MAXIMUM_ABSOLUTE_CORRELATION":
			policy = MaximumAbsoluteCorrelation
		default:
			return Indicator{}, errors.New("LeadLagCorrelationIndicator 的滞后选择策略无效")
		}
		first, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		second, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		return first.LeadLagCorrelation(second, count, minimum, maximum, policy).Indicator, nil
	}

	serializationFactories.indicators["HurstExponentIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, okCount := namedIntParameter(descriptor, "barCount")
		maximumLag, okLag := namedIntParameter(descriptor, "maximumLag")
		if !okCount || !okLag || count < 3 || maximumLag < 2 || maximumLag >= count || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("HurstExponentIndicator 参数无效")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.HurstWithLag(count, maximumLag), nil
	}

	serializationFactories.indicators["CusumIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("CusumIndicator 需要一个子指标")
		}
		target, err := serializationNumParameter(series, descriptor, "targetMean")
		if err != nil {
			return Indicator{}, err
		}
		allowance, err := serializationNumParameter(series, descriptor, "allowance")
		if err != nil {
			return Indicator{}, err
		}
		clip, err := serializationNumParameter(series, descriptor, "outlierClipFactor")
		if err != nil {
			return Indicator{}, err
		}
		decay, err := serializationNumParameter(series, descriptor, "scaleDecay")
		if err != nil {
			return Indicator{}, err
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.CUSUMWith(target, allowance, clip, decay), nil
	}

	serializationFactories.indicators["EwmaVarianceIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("EwmaVarianceIndicator 参数无效")
		}
		decay, err := serializationFloatParameter(descriptor, "decayFactor", 0)
		if err != nil || !(decay > 0 && decay < 1) {
			return Indicator{}, errors.New("EwmaVarianceIndicator 的 decayFactor 无效")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.EWMAVariance(count, decay).Variance, nil
	}

	serializationFactories.indicators["SimpleLinearRegressionIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("SimpleLinearRegressionIndicator 参数无效")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		regression := base.Regression(count)
		typeName := valueToString(descriptor.parameters["type"])
		var result Indicator
		switch typeName {
		case "Y":
			result = regression.Line
		case "SLOPE":
			result = regression.Slope
		case "INTERCEPT":
			result = regression.Intercept
		default:
			return Indicator{}, errors.New("SimpleLinearRegressionIndicator 的输出类型无效")
		}
		return indicatorWithOrderedDescriptor(result, "SimpleLinearRegressionIndicator", []ComponentParameter{{"barCount", count}, {"type", typeName}}, base.serializationChild()), nil
	}

	for _, typeName := range []string{"MeanDeviationIndicator", "PeriodicalGrowthRateIndicator"} {
		serializationFactories.indicators[typeName] = func(_ *Series, _ *ComponentDescriptor) (Indicator, error) {
			return Indicator{}, indicatorSerializationUnsupportedReconstruction(typeName)
		}
	}
}
