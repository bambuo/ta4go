package ta

import (
	"errors"
	"fmt"
	"math"
	"strconv"
)

func registerAverageSerializationFactories() {
	for _, item := range []struct {
		typeName string
		apply    func(Indicator, int) Indicator
	}{
		{"MMAIndicator", func(x Indicator, n int) Indicator { return x.MMA(n) }},
		{"WMAIndicator", func(x Indicator, n int) Indicator { return x.WMA(n) }},
		{"LWMAIndicator", func(x Indicator, n int) Indicator { return x.LWMA(n) }},
		{"DoubleEMAIndicator", func(x Indicator, n int) Indicator { return x.DEMA(n) }},
		{"TripleEMAIndicator", func(x Indicator, n int) Indicator { return x.TEMA(n) }},
		{"HMAIndicator", func(x Indicator, n int) Indicator { return x.HMA(n) }},
		{"SMMAIndicator", func(x Indicator, n int) Indicator { return x.SMMA(n) }},
		{"WildersMAIndicator", func(x Indicator, n int) Indicator { return x.WildersMA(n) }},
		{"ZLEMAIndicator", func(x Indicator, n int) Indicator { return x.ZLEMA(n) }},
		{"MCGinleyMAIndicator", func(x Indicator, n int) Indicator { return x.McGinleyMA(n) }},
		{"TMAIndicator", func(x Indicator, n int) Indicator { return x.TMA(n) }},
		{"ATMAIndicator", func(x Indicator, n int) Indicator { return x.ATMA(n) }},
		{"LSMAIndicator", func(x Indicator, n int) Indicator { return x.LSMA(n) }},
	} {
		serializationFactories.indicators[item.typeName] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			count, ok := namedIntParameter(descriptor, "barCount")
			if !ok || count < 1 || serializationExpectComponents(descriptor, 1) != nil {
				return Indicator{}, fmt.Errorf("%s 需要正的 barCount 和一个子指标", item.typeName)
			}
			base, err := serializationIndicatorChild(series, descriptor, 0)
			if err != nil {
				return Indicator{}, err
			}
			return item.apply(base, count), nil
		}
	}

	serializationFactories.indicators["VIDYAIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		cmo, ok1 := namedIntParameter(descriptor, "cmoPeriod")
		period, ok2 := namedIntParameter(descriptor, "vidyaPeriod")
		if !ok1 || !ok2 || cmo < 1 || period < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("VIDYAIndicator 参数或子指标无效")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.VIDYA(cmo, period), nil
	}
	serializationFactories.indicators["KAMAIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		period, ok := namedIntParameter(descriptor, "barCountEffectiveRatio")
		if !ok || period < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("KAMAIndicator 的 barCountEffectiveRatio 无效")
		}
		fastest, err := serializationNumParameter(series, descriptor, "fastest")
		if err != nil {
			return Indicator{}, err
		}
		slowest, err := serializationNumParameter(series, descriptor, "slowest")
		if err != nil {
			return Indicator{}, err
		}
		fast := int(math.Round(2/fastest.Float64() - 1))
		slow := int(math.Round(2/slowest.Float64() - 1))
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.KAMA(period, fast, slow), nil
	}
	serializationFactories.indicators["JMAIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		period, ok := namedIntParameter(descriptor, "barCount")
		if !ok || period < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("JMAIndicator 的 barCount 无效")
		}
		phase, err := serializationFloatParameter(descriptor, "phase", 0)
		if err != nil {
			return Indicator{}, err
		}
		power, err := serializationFloatParameter(descriptor, "power", 2)
		if err != nil {
			return Indicator{}, err
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.JMA(period, phase, power), nil
	}
	serializationFactories.indicators["DMAIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		period, ok1 := namedIntParameter(descriptor, "barCount")
		displacement, ok2 := namedIntParameter(descriptor, "displacement")
		if !ok1 || !ok2 || period < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("DMAIndicator 参数或子指标无效")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.DMA(period, displacement), nil
	}
	serializationFactories.indicators["EDMAIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		period, ok1 := namedIntParameter(descriptor, "barCount")
		displacement, ok2 := namedIntParameter(descriptor, "displacement")
		if !ok1 || !ok2 || period < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("EDMAIndicator 参数或子指标无效")
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.EDMA(period, displacement), nil
	}
	serializationFactories.indicators["VWMAIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		period, ok := namedIntParameter(descriptor, "barCount")
		if !ok || period < 1 || serializationExpectComponents(descriptor, 2) != nil {
			return Indicator{}, errors.New("VWMAIndicator 需要正的 barCount 和价格、成交量两个子指标")
		}
		price, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		volume, err := serializationIndicatorChild(series, descriptor, 1)
		if err != nil {
			return Indicator{}, err
		}
		return price.VWMAWith(volume, period, Indicator.SMA), nil
	}
	serializationFactories.indicators["SGMAIndicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		period, ok := namedIntParameter(descriptor, "barCount")
		if !ok || period < 1 || serializationExpectComponents(descriptor, 1) != nil {
			return Indicator{}, errors.New("SGMAIndicator 参数或子指标无效")
		}
		orderText, ok := descriptor.parameters["polynomialOrder"]
		if !ok {
			return Indicator{}, errors.New("SGMAIndicator 缺少 polynomialOrder")
		}
		order, err := strconv.Atoi(valueToString(orderText))
		if err != nil {
			return Indicator{}, err
		}
		base, err := serializationIndicatorChild(series, descriptor, 0)
		if err != nil {
			return Indicator{}, err
		}
		return base.SGMA(period, order), nil
	}
	serializationFactories.indicators["KiJunV2Indicator"] = func(series *Series, descriptor *ComponentDescriptor) (Indicator, error) {
		period, ok := namedIntParameter(descriptor, "barCount")
		if !ok || period < 1 || serializationExpectComponents(descriptor, 2) != nil {
			return Indicator{}, errors.New("KiJunV2Indicator 需要正的 barCount 和高、低价格子指标")
		}
		return series.KiJunV2(period), nil
	}
}
