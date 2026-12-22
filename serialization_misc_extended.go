package ta

import (
	"errors"
	"strings"
)

func registerMiscSerializationFactories() {
	serializationFactories.indicators["AlligatorIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, okCount := namedIntParameter(descriptor, "barCount")
		shift, okShift := namedIntParameter(descriptor, "shift")
		if !okCount || !okShift || count < 1 || shift < 0 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("AlligatorIndicator 参数无效")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.Alligator(count, shift), nil
	}
	serializationFactories.indicators["ConnorsRSIIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		rsi, okRSI := namedIntParameter(descriptor, "rsiPeriod")
		streak, okStreak := namedIntParameter(descriptor, "streakRsiPeriod")
		rank, okRank := namedIntParameter(descriptor, "percentRankPeriod")
		if !okRSI || !okStreak || !okRank || rsi < 1 || streak < 1 || rank < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("ConnorsRSIIndicator 参数无效")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.ConnorsRSI(rsi, streak, rank), nil
	}
	serializationFactories.indicators["FisherIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("FisherIndicator 参数无效")
		}
		config := DefaultFisherConfig()
		for key, target := range map[string]*float64{"alpha": &config.Alpha, "beta": &config.Beta, "gamma": &config.Gamma, "delta": &config.Delta, "densityFactor": &config.Density} {
			value, err := serializationFloatParameter(descriptor, key, *target)
			if err != nil {
				return Indicator{}, err
			}
			*target = value
		}
		if raw, ok := descriptor.parameters["isPriceIndicator"]; ok {
			switch strings.ToLower(valueToString(raw)) {
			case "true":
				config.PriceRange = true
			case "false":
				config.PriceRange = false
			default:
				return Indicator{}, errors.New("FisherIndicator 的 isPriceIndicator 无效")
			}
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.FisherWith(count, config), nil
	}
	serializationFactories.indicators["NetMomentumIndicator"] = func(_ *Series, _ *ComponentDescriptor) (Indicator, error) {
		return Indicator{}, indicatorSerializationUnsupportedReconstruction("NetMomentumIndicator")
	}
	serializationFactories.indicators["SchaffTrendCycleIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		fast, okFast := namedIntParameter(descriptor, "fastPeriod")
		slow, okSlow := namedIntParameter(descriptor, "slowPeriod")
		cycle, okCycle := namedIntParameter(descriptor, "cycleLength")
		smoothing, okSmoothing := namedIntParameter(descriptor, "smoothingPeriod")
		if !okFast || !okSlow || !okCycle || !okSmoothing || fast < 1 || slow <= fast || cycle < 1 || smoothing < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("SchaffTrendCycleIndicator 参数无效")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.SchaffTrendCycle(fast, slow, cycle, smoothing), nil
	}
	serializationFactories.indicators["StretchZScoreIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 2) != nil {
			return Indicator{}, errors.New("StretchZScoreIndicator 参数无效")
		}
		source, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		reference, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		return source.StretchZScore(reference, count), nil
	}
	serializationFactories.indicators["StochasticOscillatorKIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 3) != nil {
			return Indicator{}, errors.New("StochasticOscillatorKIndicator 参数无效")
		}
		source, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		high, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		low, err := serializationIndicatorChild(series, descriptor, 2)
		if err != nil {
			return Indicator{}, err
		}
		return StochasticOscillatorKWith(source, high, low, count), nil
	}
	serializationFactories.indicators["StochasticOscillatorDIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if len(descriptor.parameters) != 0 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("StochasticOscillatorDIndicator 需要一个子指标")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return indicatorWithOrderedDescriptor(base, "StochasticOscillatorDIndicator", nil, base.serializationChild()), nil
	}
	serializationFactories.indicators["SqueezeProIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 0) != nil {
			return Indicator{}, errors.New("SqueezeProIndicator 需要正的 barCount")
		}
		bandK, err := serializationFloatParameter(descriptor, "bollingerBandK", 2)
		if err != nil {
			return Indicator{}, err
		}
		high, err := serializationFloatParameter(descriptor, "keltnerShiftFactorHigh", 1)
		if err != nil {
			return Indicator{}, err
		}
		middle, err := serializationFloatParameter(descriptor, "keltnerShiftFactorMid", 1.5)
		if err != nil {
			return Indicator{}, err
		}
		low, err := serializationFloatParameter(descriptor, "keltnerShiftFactorLow", 2)
		if err != nil {
			return Indicator{}, err
		}
		return series.SqueezeProWith(count, bandK, high, middle, low).Indicator(), nil
	}
	serializationFactories.indicators["CompressionIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		period, okPeriod := namedIntParameter(descriptor, "barCount")
		percentile, okPercentile := namedIntParameter(descriptor, "percentileBarCount")
		if !okPeriod || !okPercentile || period < 1 || percentile < 1 || len(descriptor.components) != 3 {
			return Indicator{}, errors.New("CompressionIndicator 参数无效")
		}
		return series.Compression(period, percentile).Value, nil
	}
	serializationFactories.indicators["AverageIndicator"] = func(_ *Series, _ *ComponentDescriptor) (Indicator, error) {
		return Indicator{}, indicatorSerializationUnsupportedReconstruction("AverageIndicator")
	}
	serializationFactories.indicators["PercentageChangeIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if len(descriptor.components) < 1 || len(descriptor.components) > 2 {
			return Indicator{}, errors.New("PercentageChangeIndicator 需要一个或两个子指标")
		}
		threshold, err := serializationNumParameter(series, descriptor, "percentageThreshold")
		if err != nil {
			return Indicator{}, err
		}
		kind := PercentageReturn
		switch valueToString(descriptor.parameters["returnRepresentation"]) {
		case "PERCENTAGE":
		case "DECIMAL":
			kind = DecimalReturn
		case "MULTIPLICATIVE":
			kind = MultiplicativeReturn
		case "LOGARITHMIC":
			kind = LogarithmicReturn
		default:
			return Indicator{}, errors.New("PercentageChangeIndicator 的收益表示无效")
		}
		source, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		config := PercentageChangeConfig{Threshold: threshold, Kind: kind}
		if len(descriptor.components) == 2 {
			config.Previous, err = serializationIndicatorChild(series, descriptor, 1)
			if err != nil {
				return Indicator{}, err
			}
		}
		return NewPercentageChangeIndicatorWithConfig(source, config).Indicator, nil
	}
	serializationFactories.indicators["StreakIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if len(descriptor.parameters) != 0 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("StreakIndicator 需要一个子指标")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.Streak(), nil
	}
	serializationFactories.indicators["PercentRankIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "period")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("PercentRankIndicator 参数无效")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.PercentRank(count), nil
	}
	serializationFactories.indicators["MedianPriceIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if err := serializationRequireNoPayload(descriptor); err != nil {
			return Indicator{}, err
		}
		return series.MedianPrice(), nil
	}
}
