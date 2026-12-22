package ta

import (
	"errors"

	"github.com/biuware/ta4go/num"
)

func registerTrendSerializationFactories() {
	serializationFactories.indicators["ADXIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		di, okDI := namedIntParameter(descriptor, "diBarCount")
		adx, okADX := namedIntParameter(descriptor, "adxBarCount")
		if !okDI || !okADX || di < 1 || adx < 1 || serializationExpectComponents(descriptor, 0) != nil {
			return Indicator{}, errors.New("ADXIndicator 周期无效")
		}
		return series.Directional(di, adx).ADX, nil
	}
	serializationFactories.indicators["DXIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 0) != nil {
			return Indicator{}, errors.New("DXIndicator 需要正的 barCount")
		}
		return series.Directional(count, count).DX, nil
	}
	for _, item := range []struct {
		typeName string
		pick     func(DirectionalMovement) Indicator
	}{
		{"PlusDIIndicator", func(d DirectionalMovement) Indicator { return d.PlusDI }},
		{"MinusDIIndicator", func(d DirectionalMovement) Indicator { return d.MinusDI }},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			count, ok := namedIntParameter(descriptor, "barCount")
			if !ok || count < 1 || serializationExpectComponents(descriptor, 0) != nil {
				return Indicator{}, errors.New("方向指标需要正的 barCount")
			}
			return item.pick(series.Directional(count, count)), nil
		}
	}
	for _, item := range []struct {
		typeName string
		pick     func(DirectionalMovement) Indicator
	}{
		{"PlusDMIndicator", func(d DirectionalMovement) Indicator { return d.PlusDM }},
		{"MinusDMIndicator", func(d DirectionalMovement) Indicator { return d.MinusDM }},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			if err := serializationRequireNoPayload(descriptor); err != nil {
				return Indicator{}, err
			}
			return item.pick(series.Directional(1, 1)), nil
		}
	}

	for _, item := range []struct {
		typeName string
		apply    func(Indicator, int) Indicator
	}{
		{"AroonUpIndicator", func(x Indicator, n int) Indicator { return x.AroonUp(n) }},
		{"AroonDownIndicator", func(x Indicator, n int) Indicator { return x.AroonDown(n) }},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			count, ok := namedIntParameter(descriptor, "barCount")
			if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
				return Indicator{}, errors.New("Aroon 指标需要正的 barCount 和一个价格子指标")
			}
			base, err := serializationIndicatorChild(series, descriptor, 0)
			if err != nil {
				return Indicator{}, err
			}
			return item.apply(base, count), nil
		}
	}
	serializationFactories.indicators["AroonOscillatorIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 0) != nil {
			return Indicator{}, errors.New("AroonOscillatorIndicator 需要正的 barCount")
		}
		return series.Aroon(count).Oscillator, nil
	}

	for _, item := range []struct {
		typeName string
		pick     func(Channel) Indicator
	}{
		{"DonchianChannelUpperIndicator", func(c Channel) Indicator { return c.Upper }},
		{"DonchianChannelMiddleIndicator", func(c Channel) Indicator { return c.Middle }},
		{"DonchianChannelLowerIndicator", func(c Channel) Indicator { return c.Lower }},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			count, ok := namedIntParameter(descriptor, "barCount")
			if !ok || count < 1 || serializationExpectComponents(descriptor, 0) != nil {
				return Indicator{}, errors.New("唐奇安通道需要正的 barCount")
			}
			return item.pick(series.Donchian(count)), nil
		}
	}

	serializationFactories.indicators["KeltnerChannelMiddleIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("KeltnerChannelMiddleIndicator 需要正的 barCount 和一个子指标")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return indicatorWithOrderedDescriptor(base.EMA(count), "KeltnerChannelMiddleIndicator", []ComponentParameter{{"barCount", count}}, base.serializationChild()), nil
	}
	for _, item := range []struct {
		typeName string
		pick     func(Channel) Indicator
	}{
		{"KeltnerChannelUpperIndicator", func(c Channel) Indicator { return c.Upper }},
		{"KeltnerChannelLowerIndicator", func(c Channel) Indicator { return c.Lower }},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			atrCount, ok := namedIntParameter(descriptor, "atrBarCount")
			if !ok || atrCount < 1 || serializationExpectComponents(descriptor, 1) != nil {
				return Indicator{}, errors.New("Keltner 通道需要正的 ATR 周期和一个中轨子指标")
			}
			ratio, err := serializationNumParameter(series, descriptor, "ratio")
			if err != nil {
				return Indicator{}, err
			}
			middle, err := serializationIndicatorChild(series, descriptor, 0)
			if err != nil {
				return Indicator{}, err
			}
			result := item.pick(middle.channel(series.ATR(atrCount), ratio))
			return indicatorWithOrderedDescriptor(result, item.typeName,
				[]ComponentParameter{{"atrBarCount", atrCount}, {"ratio", descriptorNumberText(ratio)}}, middle.serializationChild()), nil
		}
	}

	serializationFactories.indicators["IchimokuTenkanSenIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 0) != nil {
			return Indicator{}, errors.New("IchimokuTenkanSenIndicator 需要正的 barCount")
		}
		return indicatorWithOrderedDescriptor(series.Donchian(count).Middle, "IchimokuTenkanSenIndicator", []ComponentParameter{{"barCount", count}}), nil
	}
	serializationFactories.indicators["IchimokuKijunSenIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 0) != nil {
			return Indicator{}, errors.New("IchimokuKijunSenIndicator 需要正的 barCount")
		}
		return indicatorWithOrderedDescriptor(series.Donchian(count).Middle, "IchimokuKijunSenIndicator", []ComponentParameter{{"barCount", count}}), nil
	}
	serializationFactories.indicators["IchimokuSenkouSpanAIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		offset, ok := namedIntParameter(descriptor, "offset")
		if !ok || offset < 1 || serializationExpectComponents(descriptor, 2) != nil {
			return Indicator{}, errors.New("IchimokuSenkouSpanAIndicator 需要正位移和转换、基准两个子指标")
		}
		tenkan, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		kijun, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		middle := midpoint(tenkan, kijun)
		result := series.Map(middle.unstable+offset-1, func(i int, _ Bar) num.Num {
			index := i - offset + 1
			if index < 0 {
				return num.NaN()
			}
			return middle.Value(index)
		})
		return indicatorWithOrderedDescriptor(result, "IchimokuSenkouSpanAIndicator", []ComponentParameter{{"offset", offset}}, tenkan.serializationChild(), kijun.serializationChild()), nil
	}
	serializationFactories.indicators["IchimokuSenkouSpanBIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, okCount := namedIntParameter(descriptor, "barCount")
		offset, okOffset := namedIntParameter(descriptor, "offset")
		if !okCount || !okOffset || count < 1 || offset < 1 || serializationExpectComponents(descriptor, 0) != nil {
			return Indicator{}, errors.New("IchimokuSenkouSpanBIndicator 参数无效")
		}
		middle := series.Donchian(count).Middle
		result := series.Map(middle.unstable+offset-1, func(i int, _ Bar) num.Num {
			index := i - offset + 1
			if index < 0 {
				return num.NaN()
			}
			return middle.Value(index)
		})
		return indicatorWithOrderedDescriptor(result, "IchimokuSenkouSpanBIndicator", []ComponentParameter{{"barCount", count}, {"offset", offset}}), nil
	}
	serializationFactories.indicators["IchimokuChikouSpanIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		delay, ok := namedIntParameter(descriptor, "timeDelay")
		if !ok || delay < 0 || serializationExpectComponents(descriptor, 0) != nil {
			return Indicator{}, errors.New("IchimokuChikouSpanIndicator 的 timeDelay 无效")
		}
		result := series.Map(0, func(i int, _ Bar) num.Num {
			if delay >= series.Len()-i {
				return num.NaN()
			}
			return series.Bar(i + delay).Close
		})
		return indicatorWithOrderedDescriptor(result, "IchimokuChikouSpanIndicator", []ComponentParameter{{"timeDelay", delay}}), nil
	}

	serializationFactories.indicators["SuperTrendIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 0) != nil {
			return Indicator{}, errors.New("SuperTrendIndicator 需要正的 barCount")
		}
		multiplier, err := serializationNumParameter(series, descriptor, "multiplier")
		if err != nil {
			return Indicator{}, err
		}
		return series.SuperTrend(count, multiplier).Line, nil
	}
	for _, item := range []struct {
		typeName string
		pick     func(SuperTrend) Indicator
	}{
		{"SuperTrendUpperBandIndicator", func(st SuperTrend) Indicator { return st.Upper }},
		{"SuperTrendLowerBandIndicator", func(st SuperTrend) Indicator { return st.Lower }},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			if serializationExpectComponents(descriptor, 1) != nil {
				return Indicator{}, errors.New("SuperTrend 带指标需要一个 ATR 子指标")
			}
			multiplier, err := serializationNumParameter(series, descriptor, "multiplier")
			if err != nil {
				return Indicator{}, err
			}
			atr, err := serializationIndicatorChild(series, descriptor, 0)
			if err != nil {
				return Indicator{}, err
			}
			barCount := 1
			if atr.component != nil {
				if value, ok := namedIntParameter(atr.component, "barCount"); ok {
					barCount = value
				}
			}
			return item.pick(superTrendFromATR(series, atr, multiplier, barCount)), nil
		}
	}

	serializationFactories.indicators["RealizedVolatilityIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("RealizedVolatilityIndicator 参数无效")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.RealizedVolatility(count), nil
	}
	serializationFactories.indicators["StandardizedReturnIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "volatilityBarCount")
		if !ok || count < 2 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("StandardizedReturnIndicator 参数无效")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.StandardizedReturn(count), nil
	}
	serializationFactories.indicators["TrendDecelerationIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 2 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("TrendDecelerationIndicator 参数无效")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.TrendDeceleration(count), nil
	}
	serializationFactories.indicators["VolatilityExpansionIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		short, okShort := namedIntParameter(descriptor, "shortBarCount")
		long, okLong := namedIntParameter(descriptor, "longBarCount")
		if !okShort || !okLong || short < 1 || long <= short || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("VolatilityExpansionIndicator 参数无效")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.VolatilityExpansion(short, long), nil
	}
	serializationFactories.indicators["VolatilityOfVolatilityIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		volatility, okVolatility := namedIntParameter(descriptor, "volatilityBarCount")
		count, okCount := namedIntParameter(descriptor, "barCount")
		if !okVolatility || !okCount || volatility < 1 || count < 2 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("VolatilityOfVolatilityIndicator 参数无效")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.VolatilityOfVolatility(volatility, count), nil
	}
	serializationFactories.indicators["MomentumDisagreementIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		slow, okSlow := namedIntParameter(descriptor, "slowBarCount")
		fast, okFast := namedIntParameter(descriptor, "fastBarCount")
		if !okSlow || !okFast || fast < 2 || slow <= fast || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("MomentumDisagreementIndicator 参数无效")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.MomentumDisagreement(slow, fast).Indicator(), nil
	}
	serializationFactories.indicators["EfficiencyDecayIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		count, ok := namedIntParameter(descriptor, "barCount")
		if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("EfficiencyDecayIndicator 需要正的 barCount 和一个价格子指标")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.EfficiencyDecay(count).Indicator(), nil
	}
}
