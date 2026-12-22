package ta

import (
	"errors"
	"strings"
)

func registerSupportSerializationFactories() {
	for _, typeName := range []string{
		"PivotPointIndicator", "DeMarkPivotPointIndicator", "StandardReversalIndicator",
		"DeMarkReversalIndicator", "FibonacciReversalIndicator",
	} {
		serializationFactories.indicators[typeName] = func(_ *Series, _ *ComponentDescriptor) (Indicator, error) {
			return Indicator{}, indicatorSerializationUnsupportedReconstruction(typeName)
		}
	}
	serializationFactories.indicators["SwingRetracementLevelIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if serializationExpectComponents(descriptor, 2) != nil {
			return Indicator{}, errors.New("SwingRetracementLevelIndicator 需要高低摆动两个子指标")
		}
		ratio, err := serializationNumParameter(series, descriptor, "ratio")
		if err != nil {
			return Indicator{}, err
		}
		return series.SwingRetracement(ratio), nil
	}
	serializationFactories.indicators["VolumeProfileKDEIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		lookback, ok := namedIntParameter(descriptor, "lookbackLength")
		if !ok || lookback < 0 || serializationExpectComponents(descriptor, 2) != nil {
			return Indicator{}, errors.New("VolumeProfileKDEIndicator 参数无效")
		}
		bandwidth, err := serializationNumParameter(series, descriptor, "bandwidth")
		if err != nil {
			return Indicator{}, err
		}
		price, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		volume, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		return NewVolumeProfileKDE(price, volume, lookback, bandwidth).Indicator(), nil
	}

	for _, item := range []struct {
		typeName string
		prefer   bool
	}{
		{"BounceCountSupportIndicator", true},
		{"BounceCountResistanceIndicator", false},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			lookback, ok := namedIntParameter(descriptor, "lookbackCount")
			if !ok || lookback < 0 || serializationExpectComponents(descriptor, 1) != nil {
				return Indicator{}, errors.New("反弹计数指标参数无效")
			}
			bucket, err := serializationNumParameter(series, descriptor, "bucketSize")
			if err != nil {
				return Indicator{}, err
			}
			base, err := serializationIndicatorChild(series, descriptor, 0)
			if err != nil {
				return Indicator{}, err
			}
			return base.BounceCountWindow(lookback, bucket, item.prefer).Indicator(), nil
		}
	}

	for _, item := range []struct {
		typeName string
		prefer   bool
	}{
		{"PriceClusterSupportIndicator", true},
		{"PriceClusterResistanceIndicator", false},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			lookback, ok := namedIntParameter(descriptor, "lookbackCount")
			if !ok || lookback < 0 || serializationExpectComponents(descriptor, 2) != nil {
				return Indicator{}, errors.New("价格集群指标参数无效")
			}
			bandwidth, err := serializationNumParameter(series, descriptor, "bandwidth")
			if err != nil {
				return Indicator{}, err
			}
			tolerance, err := serializationNumParameter(series, descriptor, "tolerance")
			if err != nil {
				return Indicator{}, err
			}
			price, err := serializationIndicatorChild(series, descriptor, 0)
			if err != nil {
				return Indicator{}, err
			}
			volume, err := serializationIndicatorChild(series, descriptor, 1)
			if err != nil {
				return Indicator{}, err
			}
			return PriceClusterKDE(price, volume, lookback, tolerance, bandwidth, item.prefer).Indicator(), nil
		}
	}

	for _, item := range []struct {
		typeName string
		side     TrendLineSide
	}{
		{"TrendLineSupportIndicator", TrendLineSupport},
		{"TrendLineResistanceIndicator", TrendLineResistance},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			if serializationExpectComponents(descriptor, 1) != nil {
				return Indicator{}, errors.New("趋势线需要一个近期摆动子指标")
			}
			swing, err := serializationDecodeTrendLineSwing(series, descriptor.components[0], item.side == TrendLineResistance)
			if err != nil {
				return Indicator{}, err
			}
			barCount, ok := namedIntParameter(descriptor, "barCount")
			if !ok || barCount < 2 {
				return Indicator{}, errors.New("趋势线 barCount 无效")
			}
			weights := TrendLineScoringWeights{}
			for key, target := range map[string]*float64{
				"touchCountWeight": &weights.TouchCount, "touchesExtremeWeight": &weights.TouchesExtreme,
				"outsideCountWeight": &weights.OutsideCount, "averageDeviationWeight": &weights.AverageDeviation,
				"anchorRecencyWeight": &weights.AnchorRecency,
			} {
				value, err := serializationFloatParameter(descriptor, key, *target)
				if err != nil {
					return Indicator{}, err
				}
				*target = value
			}
			if err := weights.validate(); err != nil {
				return Indicator{}, err
			}
			mode := PercentageTolerance
			switch valueToString(descriptor.parameters["toleranceMode"]) {
			case "PERCENTAGE":
			case "ABSOLUTE":
				mode = AbsoluteTolerance
			case "TICK_SIZE":
				mode = TickSizeTolerance
			default:
				return Indicator{}, errors.New("趋势线容差模式无效")
			}
			value, err := serializationFloatParameter(descriptor, "toleranceValue", 0)
			if err != nil {
				return Indicator{}, err
			}
			minimum, err := serializationFloatParameter(descriptor, "toleranceMinimum", 0)
			if err != nil {
				return Indicator{}, err
			}
			tolerance := TrendLineToleranceSettings{Mode: mode, Value: value, MinimumAbsolute: max(0, minimum)}
			tolerance.validate()
			config := TrendLineConfig{BarCount: barCount, Weights: weights, Tolerance: &tolerance, Causal: false}
			for key, target := range map[string]*int{"maxSwingPointsForTrendline": &config.MaxSwingPointsForTrendline, "maxCandidatePairs": &config.MaxCandidatePairs} {
				parsed, ok := namedIntParameter(descriptor, key)
				if !ok {
					return Indicator{}, errors.New("趋势线搜索上限无效")
				}
				*target = parsed
			}
			if raw, ok := descriptor.parameters["causal"]; ok {
				switch strings.ToLower(valueToString(raw)) {
				case "true":
					config.Causal = true
				case "false":
				default:
					return Indicator{}, errors.New("趋势线 causal 参数无效")
				}
			}
			if item.side == TrendLineSupport {
				return NewTrendLineSupportIndicator(swing, config).Indicator(), nil
			}
			return NewTrendLineResistanceIndicator(swing, config).Indicator(), nil
		}
	}
}

func serializationDecodeTrendLineSwing(series *Series, descriptor *ComponentDescriptor, resistance bool) (*SwingIndicator, error) {
	if descriptor == nil || serializationExpectComponents(descriptor, 1) != nil {
		return nil, errors.New("趋势线摆动描述符无效")
	}
	base, err := serializationIndicatorChild(series, descriptor, 0)
	if err != nil {
		return nil, err
	}
	prefix := "precedingHigherBars"
	if resistance {
		prefix = "precedingLowerBars"
	}
	preceding, okPreceding := namedIntParameter(descriptor, prefix)
	followingKey := strings.Replace(prefix, "preceding", "following", 1)
	following, okFollowing := namedIntParameter(descriptor, followingKey)
	allowed, _ := namedIntParameter(descriptor, "allowedEqualBars")
	if !okPreceding || !okFollowing || preceding < 1 || following < 0 || allowed < 0 {
		return nil, errors.New("近期摆动窗口参数无效")
	}
	if resistance {
		return base.FractalHigh(preceding, following, allowed), nil
	}
	return base.FractalLow(preceding, following, allowed), nil
}
