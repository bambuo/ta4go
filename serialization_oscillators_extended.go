package ta

import (
	"errors"
	"fmt"
)

func registerOscillatorSerializationFactories() {
	for _, item := range []struct {
		typeName string
		apply    func(Indicator, int, int) Indicator
	}{
		{"AwesomeOscillatorIndicator", func(x Indicator, short, long int) Indicator { return x.AwesomeOscillator(short, long) }},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			short, okShort := namedIntParameter(descriptor, "barCountSma1")
			long, okLong := namedIntParameter(descriptor, "barCountSma2")
			if !okShort || !okLong || short < 1 || long < 1 || serializationExpectComponents(descriptor, 1) != nil {
				return Indicator{}, fmt.Errorf("%s 需要两个正周期和一个子指标", item.typeName)
			}
			base, err := serializationIndicatorChild(series, descriptor, 0)
			if err != nil {
				return Indicator{}, err
			}
			return item.apply(base, short, long), nil
		}
	}

	serializationFactories.indicators["AccelerationDecelerationIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		short, okShort := namedIntParameter(descriptor, "barCountSma1")
		long, okLong := namedIntParameter(descriptor, "barCountSma2")
		if !okShort || !okLong || short < 1 || long < 1 || serializationExpectComponents(descriptor, 0) != nil {
			return Indicator{}, errors.New("AccelerationDecelerationIndicator 需要两个正周期且不接受子指标")
		}
		return series.AccelerationDeceleration(short, long), nil
	}

	for _, item := range []struct {
		typeName string
		pick     func(ChandelierExit) Indicator
	}{
		{"ChandelierExitLongIndicator", func(exit ChandelierExit) Indicator { return exit.Long }},
		{"ChandelierExitShortIndicator", func(exit ChandelierExit) Indicator { return exit.Short }},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			count, ok := namedIntParameter(descriptor, "barCount")
			if !ok || count < 1 || serializationExpectComponents(descriptor, 0) != nil {
				return Indicator{}, fmt.Errorf("%s 需要正的 barCount 且不接受子指标", item.typeName)
			}
			k, err := serializationNumParameter(series, descriptor, "k")
			if err != nil {
				return Indicator{}, err
			}
			return item.pick(series.ChandelierExit(count, k)), nil
		}
	}

	serializationFactories.indicators["CoppockCurveIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		long, okLong := namedIntParameter(descriptor, "longRoCBarCount")
		short, okShort := namedIntParameter(descriptor, "shortRoCBarCount")
		weight, okWeight := namedIntParameter(descriptor, "wmaBarCount")
		if !okLong || !okShort || !okWeight || long < 1 || short < 1 || weight < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("CoppockCurveIndicator 需要三个正周期和一个子指标")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.CoppockCurve(long, short, weight), nil
	}

	serializationFactories.indicators["DPOIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("DPOIndicator 需要正的 barCount 和一个子指标")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.DPO(count), nil
	}

	serializationFactories.indicators["DistanceFromMAIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if len(descriptor.parameters) != 0 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("DistanceFromMAIndicator 仅需要一个移动平均子指标")
		}
		average, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return series.Close().DistanceFromMA(average), nil
	}

	serializationFactories.indicators["KRIIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("KRIIndicator 需要正的 barCount 和一个子指标")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.KRI(count), nil
	}

	serializationFactories.indicators["IntraDayMomentumIndexIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 0) != nil {
			return Indicator{}, errors.New("IntraDayMomentumIndexIndicator 需要正的 barCount 且不接受子指标")
		}
		return series.IntradayMomentumIndex(count), nil
	}

	serializationFactories.indicators["MarketFacilitationIndexIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if len(descriptor.parameters) != 0 || serializationExpectComponents(descriptor, 3) != nil {
			return Indicator{}, errors.New("MarketFacilitationIndexIndicator 需要高、低、成交量三个子指标")
		}
		for index := range 3 {
			if _, err := serializationIndicatorChild(series, descriptor, index); err != nil {
				return Indicator{}, err
			}
		}
		return series.MarketFacilitationIndex(), nil
	}

	serializationFactories.indicators["MassIndexIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		ema, okEMA := namedIntParameter(descriptor, "emaBarCount")
		count, okCount := namedIntParameter(descriptor, "barCount")
		if !okEMA || !okCount || ema < 1 || count < 1 || serializationExpectComponents(descriptor, 0) != nil {
			return Indicator{}, errors.New("MassIndexIndicator 需要两个正周期且不接受子指标")
		}
		return series.MassIndex(ema, count), nil
	}

	serializationFactories.indicators["PPOIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		if len(descriptor.parameters) != 0 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("PPOIndicator 仅需要一个子指标")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		// 序列化描述符不保留自定义周期，反射重建时使用默认的 12 和 26 周期。
		return base.PPO(12, 26), nil
	}

	serializationFactories.indicators["PVOIndicator"] = func(_ *Series, _ *ComponentDescriptor) (Indicator, error) {
		return Indicator{}, errors.New("PVOIndicator 缺少构造函数所需的周期参数，无法按序列化描述符重建")
	}

	serializationFactories.indicators["RAVIIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		short, okShort := namedIntParameter(descriptor, "shortSmaBarCount")
		long, okLong := namedIntParameter(descriptor, "longSmaBarCount")
		if !okShort || !okLong || short < 1 || long < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("RAVIIndicator 需要两个正周期和一个子指标")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.RAVI(short, long), nil
	}

	serializationFactories.indicators["StochasticIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "lookback")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("StochasticIndicator 需要正的 lookback 和一个子指标")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.Stochastic(count), nil
	}

	serializationFactories.indicators["StochasticRSIIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("StochasticRSIIndicator 需要正的 barCount 和一个 RSI 子指标")
		}
		rsi, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return rsi.Stochastic(count), nil
	}

	serializationFactories.indicators["TrueStrengthIndexIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		first, okFirst := namedIntParameter(descriptor, "firstSmoothingPeriod")
		second, okSecond := namedIntParameter(descriptor, "secondSmoothingPeriod")
		if !okFirst || !okSecond || first < 1 || second < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("TrueStrengthIndexIndicator 需要两个正平滑周期和一个子指标")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.TrueStrengthIndex(first, second), nil
	}

	serializationFactories.indicators["UlcerIndexIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("UlcerIndexIndicator 需要正的 barCount 和一个子指标")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.UlcerIndex(count), nil
	}

	serializationFactories.indicators["KSTIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		keys := [...]string{
			"rcma1SMABarCount", "rcma1ROCBarCount",
			"rcma2SMABarCount", "rcma2ROCBarCount",
			"rcma3SMABarCount", "rcma3ROCBarCount",
			"rcma4SMABarCount", "rcma4ROCBarCount",
		}
		var values [8]int
		for index, key := range keys {
			value, ok := namedIntParameter(descriptor, key)
			if !ok || value < 1 {
				return Indicator{}, fmt.Errorf("KSTIndicator 的 %s 必须为正整数", key)
			}
			values[index] = value
		}
		if serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("KSTIndicator 需要一个子指标")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		periods := [4]KSTPeriod{{values[0], values[1]}, {values[2], values[3]}, {values[4], values[5]}, {values[6], values[7]}}
		return base.KSTWith(periods), nil
	}

	serializationFactories.indicators["WilliamsRIndicator"] = func(_ *Series, _ *ComponentDescriptor) (Indicator, error) {
		return Indicator{}, errors.New("WilliamsRIndicator 的描述符与构造函数不匹配，无法按序列化描述符重建")
	}

	serializationFactories.indicators["CCIIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 0) != nil {
			return Indicator{}, errors.New("CCIIndicator 需要正的 barCount 且不接受子指标")
		}
		return series.CCI(count), nil
	}

	serializationFactories.indicators["CMOIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("CMOIndicator 需要正的 barCount 和一个子指标")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.CMO(count), nil
	}

	serializationFactories.indicators["VortexIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 2 || serializationExpectComponents(descriptor, 3) != nil {
			return Indicator{}, errors.New("VortexIndicator 需要大于一的 barCount 和高、低、收盘三个子指标")
		}
		for index := range 3 {
			if _, err := serializationIndicatorChild(series, descriptor, index); err != nil {
				return Indicator{}, err
			}
		}
		return series.Vortex(count).Difference, nil
	}

	serializationFactories.indicators["UltimateOscillatorIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		short, okShort := namedIntParameter(descriptor, "shortPeriod")
		middle, okMiddle := namedIntParameter(descriptor, "middlePeriod")
		long, okLong := namedIntParameter(descriptor, "longPeriod")
		if !okShort || !okMiddle || !okLong || short < 1 || middle <= short || long <= middle || serializationExpectComponents(descriptor, 3) != nil {
			return Indicator{}, errors.New("UltimateOscillatorIndicator 的递增周期或子指标无效")
		}
		for index := range 3 {
			if _, err := serializationIndicatorChild(series, descriptor, index); err != nil {
				return Indicator{}, err
			}
		}
		return series.UltimateOscillator(short, middle, long), nil
	}

	for _, item := range []struct {
		typeName string
		pick     func(RandomWalkIndex) Indicator
	}{
		{"RWIHighIndicator", func(index RandomWalkIndex) Indicator { return index.High }},
		{"RWILowIndicator", func(index RandomWalkIndex) Indicator { return index.Low }},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			count, ok := namedIntParameter(descriptor, "barCount")
			if !ok || count < 1 || serializationExpectComponents(descriptor, 0) != nil {
				return Indicator{}, fmt.Errorf("%s 需要正的 barCount 且不接受子指标", item.typeName)
			}
			return item.pick(series.RandomWalkIndex(count)), nil
		}
	}
}
