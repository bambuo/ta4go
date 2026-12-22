package ta

import (
	"errors"

	"github.com/biuware/ta4go/num"
)

func registerVolumeSerializationFactories() {
	serializationFactories.indicators["TypicalPriceIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if err := serializationRequireNoPayload(descriptor); err != nil {
			return Indicator{}, err
		}
		return series.TypicalPrice(), nil
	}
	serializationFactories.indicators["CloseLocationValueIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if err := serializationRequireNoPayload(descriptor); err != nil {
			return Indicator{}, err
		}
		return series.CloseLocationValue(), nil
	}
	serializationFactories.indicators["DifferenceIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if len(descriptor.parameters) != 0 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("DifferenceIndicator 仅需要一个子指标")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.Difference(), nil
	}
	serializationFactories.indicators["AccumulationDistributionIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if err := serializationRequireNoPayload(descriptor); err != nil {
			return Indicator{}, err
		}
		return series.AccumulationDistribution(), nil
	}
	serializationFactories.indicators["OnBalanceVolumeIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if err := serializationRequireNoPayload(descriptor); err != nil {
			return Indicator{}, err
		}
		return series.OBV(), nil
	}

	for _, item := range []struct {
		typeName string
		apply    func(*Series) Indicator
	}{
		{"NVIIndicator", func(series *Series) Indicator { return series.NVI() }},
		{"PVIIndicator", func(series *Series) Indicator { return series.PVI() }},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			if err := serializationRequireNoPayload(descriptor); err != nil {
				return Indicator{}, err
			}
			return item.apply(series), nil
		}
	}

	serializationFactories.indicators["ChaikinOscillatorIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		short, okShort := namedIntParameter(descriptor, "shortBarCount")
		long, okLong := namedIntParameter(descriptor, "longBarCount")
		if !okShort || !okLong || short < 1 || short >= long || serializationExpectComponents(descriptor, 0) != nil {
			return Indicator{}, errors.New("ChaikinOscillatorIndicator 的周期无效")
		}
		return series.ChaikinOscillator(short, long), nil
	}

	serializationFactories.indicators["EaseOfMovementIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 3) != nil {
			return Indicator{}, errors.New("EaseOfMovementIndicator 需要正的 barCount 和三个子指标")
		}
		divisor, err := serializationNumParameter(series, descriptor, "volumeDivisor")
		if err != nil {
			return Indicator{}, err
		}
		for index := range 3 {
			if _, err := serializationIndicatorChild(series, descriptor, index); err != nil {
				return Indicator{}, err
			}
		}
		return series.EaseOfMovement(count, divisor), nil
	}

	serializationFactories.indicators["ForceIndexIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 2) != nil {
			return Indicator{}, errors.New("ForceIndexIndicator 需要正的 barCount 和两个子指标")
		}
		for index := range 2 {
			if _, err := serializationIndicatorChild(series, descriptor, index); err != nil {
				return Indicator{}, err
			}
		}
		return series.ForceIndex(count), nil
	}

	serializationFactories.indicators["KlingerVolumeOscillatorIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		short, okShort := namedIntParameter(descriptor, "shortPeriod")
		long, okLong := namedIntParameter(descriptor, "longPeriod")
		if !okShort || !okLong || short < 1 || short >= long || serializationExpectComponents(descriptor, 4) != nil {
			return Indicator{}, errors.New("KlingerVolumeOscillatorIndicator 的周期或子指标无效")
		}
		scale, err := serializationNumParameter(series, descriptor, "scaleMultiplier")
		if err != nil {
			return Indicator{}, err
		}
		for index := range 4 {
			if _, err := serializationIndicatorChild(series, descriptor, index); err != nil {
				return Indicator{}, err
			}
		}
		return series.KlingerVolumeOscillator(short, long, scale), nil
	}

	serializationFactories.indicators["ROCVIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 0) != nil {
			return Indicator{}, errors.New("ROCVIndicator 需要正的 barCount 且不接受子指标")
		}
		return series.ROCV(count), nil
	}

	for _, typeName := range []string{
		"ChaikinMoneyFlowIndicator", "IIIIndicator", "MoneyFlowIndexIndicator",
		"RelativeVolumeStandardDeviationIndicator", "TimeSegmentedVolumeIndicator",
	} {
		serializationFactories.indicators[typeName] = func(_ *Series, _ *ComponentDescriptor) (Indicator, error) {
			return Indicator{}, indicatorSerializationUnsupportedReconstruction(typeName)
		}
	}

	serializationFactories.indicators["MVWAPIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("MVWAPIndicator 需要正的 barCount 和一个 VWAP 子指标")
		}
		vwap, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		avg := vwap.smaFrom(count, vwap.unstable+count-1)
		result := series.afterWarmup(avg.unstable, avg.Value)
		return indicatorWithOrderedDescriptor(result, "MVWAPIndicator", []ComponentParameter{{"barCount", count}}, vwap.serializationChild()), nil
	}

	serializationFactories.indicators["VWAPIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 2) != nil {
			return Indicator{}, errors.New("VWAPIndicator 需要正的 barCount 以及价格和成交量两个子指标")
		}
		price, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		volume, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		return price.VolumeWeighted(volume, count).Mean, nil
	}

	serializationFactories.indicators["AnchoredVWAPIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		anchor, ok := namedIntParameter(descriptor, "defaultAnchorIndex")
		if !ok || anchor < 0 || serializationExpectComponents(descriptor, 2) != nil {
			return Indicator{}, errors.New("AnchoredVWAPIndicator 需要非负锚点索引和两个子指标")
		}
		price, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		volume, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		return price.AnchoredVWAP(volume, anchor, Values[bool]{}).Mean, nil
	}

	serializationFactories.indicators["VWAPStandardDeviationIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if len(descriptor.parameters) != 0 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("VWAPStandardDeviationIndicator 需要一个 VWAP 子指标")
		}
		weighted, err := serializationDecodeWeightedPrice(series, descriptor.components[0])
		if err != nil {
			return Indicator{}, err
		}
		return weighted.StandardDeviation, nil
	}

	serializationFactories.indicators["VWAPDeviationIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if len(descriptor.parameters) != 0 || serializationExpectComponents(descriptor, 2) != nil {
			return Indicator{}, errors.New("VWAPDeviationIndicator 需要价格和 VWAP 两个子指标")
		}
		price, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		weighted, err := serializationDecodeWeightedPrice(series, descriptor.components[1])
		if err != nil {
			return Indicator{}, err
		}
		return weighted.Deviation(price), nil
	}

	serializationFactories.indicators["VWAPZScoreIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if len(descriptor.parameters) != 0 || serializationExpectComponents(descriptor, 2) != nil {
			return Indicator{}, errors.New("VWAPZScoreIndicator 需要偏差和标准差两个子指标")
		}
		deviation, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		std, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		result := deviation.combine(std, num.Num.Div)
		return indicatorWithOrderedDescriptor(result, "VWAPZScoreIndicator", nil, deviation.serializationChild(), std.serializationChild()), nil
	}

	serializationFactories.indicators["VWAPBandIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if serializationExpectComponents(descriptor, 2) != nil {
			return Indicator{}, errors.New("VWAPBandIndicator 需要 VWAP 和标准差两个子指标")
		}
		multiplier, err := serializationNumParameter(series, descriptor, "multiplier")
		if err != nil {
			return Indicator{}, err
		}
		bandType := valueToString(descriptor.parameters["bandType"])
		if bandType != "UPPER" && bandType != "LOWER" {
			return Indicator{}, errors.New("VWAPBandIndicator 的 bandType 必须为 UPPER 或 LOWER")
		}
		vwap, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		std, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		warm := max(vwap.unstable, std.unstable)
		result := series.afterWarmup(warm, func(i int) num.Num {
			offset := multiplier.Mul(std.Value(i))
			if bandType == "LOWER" {
				return vwap.Value(i).Sub(offset)
			}
			return vwap.Value(i).Add(offset)
		})
		return indicatorWithOrderedDescriptor(result, "VWAPBandIndicator", []ComponentParameter{
			{"multiplier", descriptorNumberText(multiplier)}, {"bandType", bandType},
		}, vwap.serializationChild(), std.serializationChild()), nil
	}
}

func serializationDecodeWeightedPrice(series *Series, descriptor *ComponentDescriptor) (WeightedPrice, error) {
	if descriptor == nil {
		return WeightedPrice{}, errors.New("缺少 VWAP 子指标描述符")
	}
	switch descriptor.typeName {
	case "VWAPIndicator":
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 2) != nil {
			return WeightedPrice{}, errors.New("VWAPIndicator 描述符无效")
		}
		price, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return WeightedPrice{}, err
		}
		volume, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return WeightedPrice{}, err
		}
		return price.VolumeWeighted(volume, count), nil
	case "AnchoredVWAPIndicator":
		anchor, ok := namedIntParameter(descriptor, "defaultAnchorIndex")
		if !ok || anchor < 0 || serializationExpectComponents(descriptor, 2) != nil {
			return WeightedPrice{}, errors.New("AnchoredVWAPIndicator 描述符无效")
		}
		price, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return WeightedPrice{}, err
		}
		volume, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return WeightedPrice{}, err
		}
		return price.AnchoredVWAP(volume, anchor, Values[bool]{}), nil
	default:
		return WeightedPrice{}, errors.New("不支持的 VWAP 子指标类型")
	}
}

func indicatorSerializationUnsupportedReconstruction(typeName string) error {
	return &IndicatorSerializationException{Message: "序列化描述符缺少可绑定构造参数，无法重建 " + typeName}
}
