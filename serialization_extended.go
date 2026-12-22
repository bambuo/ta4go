package ta

import (
	"errors"
	"fmt"
	"strings"

	"github.com/biuware/ta4go/num"
)

func serializationIndicatorChild(series *Series, descriptor *ComponentDescriptor, index int) (Indicator, error) {
	if index < 0 || index >= len(descriptor.components) || descriptor.components[index] == nil {
		return Indicator{}, fmt.Errorf("%s 缺少第 %d 个子指标", descriptor.typeName, index)
	}
	return IndicatorSerializationFromDescriptor(series, descriptor.components[index])
}

func serializationNumParameter(series *Series, descriptor *ComponentDescriptor, key string) (num.Num, error) {
	value, ok := descriptor.parameters[key]
	if !ok || value == nil {
		return num.NaN(), fmt.Errorf("%s 缺少参数 %s", descriptor.typeName, key)
	}
	prototype := num.Int(0)
	if series != nil && series.Len() > 0 {
		prototype = series.Bar(0).Close
	}
	text := valueToString(value)
	if prototype.IsDouble() {
		var parsed float64
		if _, err := fmt.Sscan(strings.TrimSpace(text), &parsed); err != nil {
			return num.NaN(), fmt.Errorf("%s 的 %s 不是有效数值：%s", descriptor.typeName, key, text)
		}
		return num.Double(parsed), nil
	}
	parsed, err := barNumFromString(prototype, text)
	if err != nil {
		return num.NaN(), fmt.Errorf("%s 的 %s 不是有效数值：%w", descriptor.typeName, key, err)
	}
	return parsed, nil
}

func serializationSampleType(descriptor *ComponentDescriptor) (SampleType, error) {
	if value, ok := descriptor.parameters["sampleType"]; ok {
		switch strings.ToUpper(valueToString(value)) {
		case "POPULATION":
			return Population, nil
		case "SAMPLE":
			return Sample, nil
		default:
			return Population, fmt.Errorf("未知样本类型：%v", value)
		}
	}
	return Population, nil
}

func serializationExpectComponents(descriptor *ComponentDescriptor, count int) error {
	if len(descriptor.components) != count {
		return fmt.Errorf("%s 需要 %d 个子指标", descriptor.typeName, count)
	}
	for _, child := range descriptor.components {
		if child == nil {
			return fmt.Errorf("%s 的子指标不能为空", descriptor.typeName)
		}
	}
	return nil
}

func registerExtendedSerializationFactories() {
	oneInt := func(typeName string, apply func(Indicator, int) Indicator) {
		serializationFactories.indicators[typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			count, ok := namedIntParameter(descriptor, "barCount")
			if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
				return Indicator{}, fmt.Errorf("%s 需要正的 barCount 和一个子指标", typeName)
			}
			base, err := serializationIndicatorChild(series, descriptor, 0)
			if err != nil {
				return Indicator{}, err
			}
			return apply(base, count), nil
		}
	}
	oneInt("ROCIndicator", func(x Indicator, n int) Indicator { return x.ROC(n) })
	oneInt("HighestValueIndicator", func(x Indicator, n int) Indicator { return x.Highest(n) })
	oneInt("LowestValueIndicator", func(x Indicator, n int) Indicator { return x.Lowest(n) })
	oneInt("RunningTotalIndicator", func(x Indicator, n int) Indicator { return x.RunningTotal(n) })
	serializationFactories.indicators["PreviousValueIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "n")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("PreviousValueIndicator 需要正的 n 和一个子指标")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.Previous(count), nil
	}

	oneSource := func(typeName string, apply func(Indicator) Indicator) {
		serializationFactories.indicators[typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			if err := serializationExpectComponents(descriptor, 1); err != nil {
				return Indicator{}, err
			}
			base, err := serializationIndicatorChild(series, descriptor, 0)
			if err != nil {
				return Indicator{}, err
			}
			return apply(base), nil
		}
	}
	oneSource("GainIndicator", func(x Indicator) Indicator { return x.Gain() })
	oneSource("LossIndicator", func(x Indicator) Indicator { return x.Loss() })

	serializationFactories.indicators["MACDIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		short, ok1 := namedIntParameter(descriptor, "shortBarCount")
		long, ok2 := namedIntParameter(descriptor, "longBarCount")
		if !ok1 || !ok2 || short < 1 || long < short || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("MACDIndicator 参数或子指标无效")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.MACD(short, long), nil
	}

	serializationFactories.indicators["TRIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if err := serializationExpectComponents(descriptor, 3); err != nil {
			return Indicator{}, err
		}
		return series.TrueRange(), nil
	}
	serializationFactories.indicators["ATRIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("ATRIndicator 需要正的 barCount 和一个子指标")
		}
		return series.ATR(count), nil
	}

	statFactory := func(typeName string, apply func(Indicator, int, SampleType) Indicator) {
		serializationFactories.indicators[typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			count, ok := namedIntParameter(descriptor, "barCount")
			if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
				return Indicator{}, fmt.Errorf("%s 需要正的 barCount 和一个子指标", typeName)
			}
			kind, err := serializationSampleType(descriptor)
			if err != nil {
				return Indicator{}, err
			}
			base, err := serializationIndicatorChild(series, descriptor, 0)
			if err != nil {
				return Indicator{}, err
			}
			return apply(base, count, kind), nil
		}
	}
	statFactory("VarianceIndicator", func(x Indicator, n int, s SampleType) Indicator { return x.Variance(n, s) })
	statFactory("StandardDeviationIndicator", func(x Indicator, n int, s SampleType) Indicator { return x.StandardDeviation(n, s) })
	statFactory("StandardErrorIndicator", func(x Indicator, n int, s SampleType) Indicator { return x.StandardError(n, s) })
	serializationFactories.indicators["SigmaIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if err := serializationExpectComponents(descriptor, 3); err != nil {
			return Indicator{}, err
		}
		source, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		mean, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		sd, err := serializationIndicatorChild(series, descriptor, 2)
		if err != nil {
			return Indicator{}, err
		}
		return source.combine(mean, num.Num.Sub).combine(sd, func(deviation, width num.Num) num.Num {
			return deviation.Div(width)
		}), nil
	}
	serializationFactories.indicators["BinaryOperationIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if err := serializationExpectComponents(descriptor, 2); err != nil {
			return Indicator{}, err
		}
		operation, _ := descriptor.parameters["operation"]
		var apply func(num.Num, num.Num) num.Num
		switch strings.ToUpper(valueToString(operation)) {
		case "PLUS":
			apply = num.Num.Add
		case "MINUS":
			apply = num.Num.Sub
		case "MULTIPLY":
			apply = num.Num.Mul
		case "DIVIDE":
			apply = num.Num.Div
		case "MIN":
			apply = num.Num.Min
		case "MAX":
			apply = num.Num.Max
		default:
			return Indicator{}, fmt.Errorf("未知二元运算类型：%v", operation)
		}
		left, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		right, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		return left.combine(right, apply), nil
	}
	serializationFactories.indicators["ZScoreIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if err := serializationExpectComponents(descriptor, 2); err != nil {
			return Indicator{}, err
		}
		deviation, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		standardDeviation, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		warm := max(deviation.unstable, standardDeviation.unstable)
		return series.Map(warm, func(i int, _ Bar) num.Num {
			if i < warm {
				return num.NaN()
			}
			d, sd := deviation.Value(i), standardDeviation.Value(i)
			if d.IsNaN() || sd.IsNaN() || sd.IsZero() {
				return num.NaN()
			}
			return d.Div(sd)
		}), nil
	}

	serializationFactories.indicators["BollingerBandsMiddleIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if err := serializationExpectComponents(descriptor, 1); err != nil {
			return Indicator{}, err
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base, nil
	}
	for _, item := range []struct {
		typeName string
		upper    bool
	}{{"BollingerBandsUpperIndicator", true}, {"BollingerBandsLowerIndicator", false}} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			if err := serializationExpectComponents(descriptor, 2); err != nil {
				return Indicator{}, err
			}
			middle, err := serializationIndicatorChild(series, descriptor, 0)
			if err != nil {
				return Indicator{}, err
			}
			deviation, err := serializationIndicatorChild(series, descriptor, 1)
			if err != nil {
				return Indicator{}, err
			}
			k := num.Int(2)
			if _, exists := descriptor.parameters["k"]; exists {
				k, err = serializationNumParameter(series, descriptor, "k")
				if err != nil {
					return Indicator{}, err
				}
			}
			return middle.combine(deviation, func(center, width num.Num) num.Num {
				if item.upper {
					return center.Add(width.Mul(k))
				}
				return center.Sub(width.Mul(k))
			}), nil
		}
	}
	serializationFactories.indicators["BollingerBandWidthIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if err := serializationExpectComponents(descriptor, 3); err != nil {
			return Indicator{}, err
		}
		upper, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		middle, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		lower, err := serializationIndicatorChild(series, descriptor, 2)
		if err != nil {
			return Indicator{}, err
		}
		span := upper.combine(lower, num.Num.Sub)
		return span.combine(middle, func(width, center num.Num) num.Num { return width.Div(center).Mul(hundred) }), nil
	}
	serializationFactories.indicators["PercentBIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if err := serializationExpectComponents(descriptor, 3); err != nil {
			return Indicator{}, err
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		upper, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		lower, err := serializationIndicatorChild(series, descriptor, 2)
		if err != nil {
			return Indicator{}, err
		}
		warm := max(base.unstable, max(upper.unstable, lower.unstable))
		return series.Map(warm, func(i int, _ Bar) num.Num {
			p, h, l := base.Value(i), upper.Value(i), lower.Value(i)
			return p.Sub(l).Div(h.Sub(l))
		}), nil
	}

	serializationFactories.indicators["ParabolicSarIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if len(descriptor.components) != 0 {
			return Indicator{}, errors.New("ParabolicSarIndicator 不接受子组件")
		}
		start, err := serializationNumParameter(series, descriptor, "accelerationStart")
		if err != nil {
			return Indicator{}, err
		}
		limit, err := serializationNumParameter(series, descriptor, "maxAcceleration")
		if err != nil {
			return Indicator{}, err
		}
		increment, err := serializationNumParameter(series, descriptor, "accelerationIncrement")
		if err != nil {
			return Indicator{}, err
		}
		return series.ParabolicSARWith(start, limit, increment), nil
	}
	serializationFactories.indicators["ChopIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if len(descriptor.components) != 0 {
			return Indicator{}, errors.New("ChopIndicator 不接受子组件")
		}
		count, ok := namedIntParameter(descriptor, "ciTimeFrame")
		if !ok || count < 2 {
			return Indicator{}, errors.New("ChopIndicator 的 ciTimeFrame 必须至少为二")
		}
		scale := hundred
		if _, exists := descriptor.parameters["scaleTo"]; exists {
			var err error
			scale, err = serializationNumParameter(series, descriptor, "scaleTo")
			if err != nil {
				return Indicator{}, err
			}
		}
		return series.ChopScaled(count, scale), nil
	}
	serializationFactories.indicators["MACDVIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		short, ok1 := namedIntParameter(descriptor, "shortBarCount")
		long, ok2 := namedIntParameter(descriptor, "longBarCount")
		signal, ok3 := namedIntParameter(descriptor, "defaultSignalBarCount")
		if !ok1 || !ok2 || !ok3 || short < 1 || long < short || signal < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("MACDVIndicator 参数或子指标无效")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.MACDV(short, long, signal).Line, nil
	}

	serializationFactories.indicators["KalmanNoiseIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if err := serializationExpectComponents(descriptor, 1); err != nil {
			return Indicator{}, err
		}
		scale := num.Int(1)
		var err error
		if _, exists := descriptor.parameters["scalingFactor"]; exists {
			scale, err = serializationNumParameter(series, descriptor, "scalingFactor")
			if err != nil {
				return Indicator{}, err
			}
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.KalmanNoise(scale), nil
	}
	serializationFactories.indicators["KalmanFilterIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if len(descriptor.components) != 1 && len(descriptor.components) != 3 {
			return Indicator{}, errors.New("KalmanFilterIndicator 需要一个或三个子指标")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		if len(descriptor.components) == 1 {
			return base.KalmanFilter(), nil
		}
		process, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		measurement, err := serializationIndicatorChild(series, descriptor, 2)
		if err != nil {
			return Indicator{}, err
		}
		return base.KalmanWith(process, measurement), nil
	}

	serializationFactories.indicators["SumIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if len(descriptor.components) == 0 {
			return Indicator{}, errors.New("SumIndicator 至少需要一个子指标")
		}
		first, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		rest := make([]Indicator, 0, len(descriptor.components)-1)
		for i := 1; i < len(descriptor.components); i++ {
			item, err := serializationIndicatorChild(series, descriptor, i)
			if err != nil {
				return Indicator{}, err
			}
			rest = append(rest, item)
		}
		return SumIndicator(first, rest...)
	}
	registerExtendedCriterionSerializationFactories()
	registerExtendedRuleSerializationFactories()
	registerAverageSerializationFactories()
	registerOscillatorSerializationFactories()
	registerVolumeSerializationFactories()
	registerTrendSerializationFactories()
	registerStatisticsSerializationFactories()
	registerMiscSerializationFactories()
	registerCandleSerializationFactories()
	registerSupportSerializationFactories()
	registerHelperSerializationFactories()
	registerGroup2SerializationFactories()
	registerSwingSerializationFactories()
	registerEventSerializationFactories()
	registerGroup4SerializationFactories()
	registerForecastSerializationFactories()
}
