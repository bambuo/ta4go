package ta

import (
	"math"

	"github.com/biuware/ta4go/num"
)

// Retracement 返回最近确认摆动高低点之间的回撤价位。
func (p SwingPair) Retracement(ratio num.Num) Indicator {
	if p.Highs == nil || p.Lows == nil || p.Highs.series != p.Lows.series {
		panic("回撤价位需要同一行情的高低点")
	}
	if !finiteNumber(ratio) || ratio.Less(ratio.FromFloat(0)) || ratio.FromFloat(1).Less(ratio) {
		panic("回撤比例必须是零至一之间的有限数")
	}
	unstable := max(p.Highs.unstable, p.Lows.unstable)
	return p.Highs.series.Map(unstable, func(i int, _ Bar) num.Num {
		high, low := p.Highs.Value(i), p.Lows.Value(i)
		if !finiteNumber(high) || !finiteNumber(low) {
			return num.NaN()
		}
		return low.Add(ratio.Mul(high.Sub(low)))
	})
}

// SwingRetracement 使用默认 ZigZag 摆动高低点计算回撤价位。
func (s *Series) SwingRetracement(ratio num.Num) Indicator {
	result := s.ZigZagDefault().Swings().Retracement(ratio)
	result.component = swingRetracementDefaultDescriptor(s, ratio)
	return result
}

func swingRetracementDefaultDescriptor(s *Series, ratio num.Num) *ComponentDescriptor {
	zigzag := NewComponentDescriptorBuilder().WithType("ZigZagStateIndicator").
		AddComponent(ComponentDescriptorTypeOnly("HighPriceIndicator")).
		AddComponent(ComponentDescriptorTypeOnly("LowPriceIndicator")).
		AddComponent(ComponentDescriptorTypeOnly("ClosePriceIndicator")).
		AddComponent(s.ATR(14).serializationChild()).Build()
	high := NewComponentDescriptorBuilder().WithType("RecentZigZagSwingHighIndicator").
		AddComponent(zigzag).AddComponent(ComponentDescriptorTypeOnly("HighPriceIndicator")).Build()
	low := NewComponentDescriptorBuilder().WithType("RecentZigZagSwingLowIndicator").
		AddComponent(zigzag).AddComponent(ComponentDescriptorTypeOnly("LowPriceIndicator")).Build()
	return NewComponentDescriptorBuilder().WithType("SwingRetracementLevelIndicator").
		WithOrderedParameters([]ComponentParameter{{"ratio", descriptorNumberText(ratio)}}).
		AddComponent(high).AddComponent(low).Build()
}

// VolumeProfileKDE 在滚动窗口内按成交量加权估计价格密度。
type VolumeProfileKDE struct {
	series                                                       *Series
	price, volume                                                Indicator
	lookback, unstable                                           int
	bandwidth                                                    num.Num
	zero                                                         num.Num
	gaussianBandwidth, gaussianCoefficient, gaussianNegativeHalf num.Num
}

func NewVolumeProfileKDE(price, volume Indicator, lookback int, bandwidth num.Num) *VolumeProfileKDE {
	if volume.series != price.series || price.series == nil {
		panic("成交量分布的价格与成交量必须来自同一行情")
	}
	zero := bandwidth.FromFloat(0)
	if !finiteNumber(bandwidth) || bandwidth.Less(zero) {
		panic("成交量分布的带宽必须是非负有限数")
	}
	component := max(price.unstable, volume.unstable)
	x := &VolumeProfileKDE{series: price.series, price: price, volume: volume, lookback: lookback, unstable: component + max(0, lookback-1), bandwidth: bandwidth}
	if price.series.Len() > 0 {
		x.zero = price.series.Bar(0).Close.FromFloat(0)
	}
	if price.series.Len() > 0 && !bandwidth.IsZero() {
		prototype := price.series.Bar(0).Close.FromFloat(0)
		gaussianText := "3.1415926535897932384626433832795028841971"
		pi := num.NaN()
		if prototype.IsDouble() {
			pi = num.Double(math.Pi)
		} else {
			var err error
			pi, err = num.ParsePrecision(gaussianText, prototype.Precision())
			if err != nil {
				panic(err)
			}
		}
		two, one := prototypeNumber(prototype, 2), prototypeNumber(prototype, 1)
		twoPi := roundedMul(two, pi)
		x.gaussianBandwidth = bandwidth
		x.gaussianCoefficient = roundedDiv(one, roundedMul(bandwidth, twoPi.Sqrt()))
		negativeHalf, err := num.ParsePrecision("-0.5", prototype.Precision())
		if prototype.IsDouble() {
			negativeHalf = num.Double(-.5)
		} else if err != nil {
			panic(err)
		}
		x.gaussianNegativeHalf = negativeHalf
	}
	return x
}

// VolumeProfileKDE 使用收盘价和成交量创建覆盖全部历史的成交量密度指标。
func (s *Series) VolumeProfileKDE(bandwidth num.Num) *VolumeProfileKDE {
	return NewVolumeProfileKDE(s.Close(), s.Volume(), 0, bandwidth)
}

func (x *VolumeProfileKDE) UnstableBars() int { return x.unstable }
func (x *VolumeProfileKDE) Indicator() Indicator {
	result := Indicator{series: x.series, values: x.valuesForIndicator(), unstable: x.unstable}
	return indicatorWithOrderedDescriptor(result, "VolumeProfileKDEIndicator", []ComponentParameter{
		{"lookbackLength", x.lookback}, {"bandwidth", descriptorNumberText(x.bandwidth)},
	}, x.price.serializationChild(), x.volume.serializationChild())
}

func (x *VolumeProfileKDE) valuesForIndicator() []num.Num {
	values := make([]num.Num, x.series.Len())
	for i := range values {
		values[i] = x.Value(i)
	}
	return values
}

type volumeSample struct{ price, weight num.Num }

func (x *VolumeProfileKDE) samples(index int) []volumeSample {
	start := 0
	if x.lookback > 0 {
		start = max(0, index-x.lookback+1)
	}
	var samples []volumeSample
	for i := start; i <= index && i < x.series.Len(); i++ {
		price, volume := x.price.Value(i), x.volume.Value(i)
		if !finiteNumber(price) || !finiteNumber(volume) {
			continue
		}
		weight := volume.Abs()
		if weight.IsZero() {
			continue
		}
		samples = append(samples, volumeSample{price: price, weight: weight})
	}
	return samples
}

func (x *VolumeProfileKDE) density(samples []volumeSample, price num.Num) num.Num {
	density := x.zero
	if x.bandwidth.IsZero() {
		for _, sample := range samples {
			if price.Sub(sample.price).IsZero() {
				density = density.Add(sample.weight)
			}
		}
		return density
	}
	for _, sample := range samples {
		diff := roundedSub(price, sample.price)
		scaled := roundedDiv(diff, x.gaussianBandwidth)
		exponent := roundedMul(scaled.PowInt(2), x.gaussianNegativeHalf)
		exponential := exponent.Exp()
		kernel := roundedMul(x.gaussianCoefficient, exponential)
		density = roundedAdd(density, roundedMul(sample.weight, kernel))
	}
	return density
}

//go:noinline
func roundedAdd(a, b num.Num) num.Num { return a.Add(b) }

//go:noinline
func roundedSub(a, b num.Num) num.Num { return a.Sub(b) }

//go:noinline
func roundedMul(a, b num.Num) num.Num { return a.Mul(b) }

//go:noinline
func roundedDiv(a, b num.Num) num.Num { return a.Div(b) }

// DensityAtPrice 返回截至 index 的滚动样本在指定价格上的成交量加权密度。
func (x *VolumeProfileKDE) DensityAtPrice(index int, price num.Num) num.Num {
	if index < x.unstable || index < 0 || index >= x.series.Len() || !finiteNumber(price) {
		return num.NaN()
	}
	samples := x.samples(index)
	if len(samples) == 0 {
		return num.NaN()
	}
	return x.density(samples, price)
}

func (x *VolumeProfileKDE) Value(index int) num.Num {
	if index < x.unstable || index < 0 || index >= x.series.Len() {
		return num.NaN()
	}
	price := x.price.Value(index)
	if !finiteNumber(price) {
		return num.NaN()
	}
	samples := x.samples(index)
	if len(samples) == 0 {
		return num.NaN()
	}
	return x.density(samples, price)
}

// ModePrice 返回样本价格中密度最高的价格，相同密度选用较低价格。
func (x *VolumeProfileKDE) ModePrice(index int) num.Num {
	if index < x.unstable || index < 0 || index >= x.series.Len() {
		return num.NaN()
	}
	samples := x.samples(index)
	if len(samples) == 0 {
		return num.NaN()
	}
	var bestPrice, bestDensity num.Num
	has := false
	for _, sample := range samples {
		density := x.density(samples, sample.price)
		if !has || bestDensity.Less(density) || density.Equal(bestDensity) && sample.price.Less(bestPrice) {
			bestPrice, bestDensity, has = sample.price, density, true
		}
	}
	if !has {
		return num.NaN()
	}
	return bestPrice
}
