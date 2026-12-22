package ta

import "github.com/biuware/ta4go/num"

// SqueezeLevel 表示布林带位于哪个 Keltner 通道收缩层级之内。
type SqueezeLevel uint8

const (
	SqueezeNone SqueezeLevel = iota
	SqueezeLow
	SqueezeMid
	SqueezeHigh
)

// SqueezeIndicator 保存 Squeeze Pro 动量及逐根收缩层级。
type SqueezeIndicator struct {
	series                               *Series
	values                               []num.Num
	levels                               []SqueezeLevel
	unstable                             int
	barCount                             int
	bandK, highShift, midShift, lowShift float64
}

func (x *SqueezeIndicator) Value(i int) num.Num             { return x.values[i] }
func (x *SqueezeIndicator) UnstableBars() int               { return x.unstable }
func (x *SqueezeIndicator) SqueezeLevel(i int) SqueezeLevel { return x.levels[i] }
func (x *SqueezeIndicator) IsInSqueeze(i int) bool          { return x.levels[i] != SqueezeNone }

// Indicator 将 Squeeze 动量适配为通用数值指标。
func (x *SqueezeIndicator) Indicator() Indicator {
	result := Indicator{series: x.series, values: x.values, unstable: x.unstable}
	prototype := num.Int(0)
	if x.series.Len() > 0 {
		prototype = x.series.Bar(0).Close
	}
	return indicatorWithOrderedDescriptor(result, "SqueezeProIndicator", []ComponentParameter{
		{"bollingerBandK", descriptorNumberText(prototypeNumber(prototype, x.bandK))},
		{"keltnerShiftFactorHigh", descriptorNumberText(prototypeNumber(prototype, x.highShift))},
		{"keltnerShiftFactorMid", descriptorNumberText(prototypeNumber(prototype, x.midShift))},
		{"keltnerShiftFactorLow", descriptorNumberText(prototypeNumber(prototype, x.lowShift))},
		{"barCount", x.barCount},
	})
}

// SqueezePro 使用默认布林带系数二、Keltner 层级二、一点五和一计算 Squeeze Pro。
func (s *Series) SqueezePro(barCount int) *SqueezeIndicator {
	return s.SqueezeProWith(barCount, 2, 1, 1.5, 2)
}

// SqueezeProWith 使用自定义带宽和三个 Keltner 位移系数。
func (s *Series) SqueezeProWith(barCount int, bandK, highShift, midShift, lowShift float64) *SqueezeIndicator {
	checkPeriod(barCount)
	if s.Len() == 0 {
		return &SqueezeIndicator{series: s, unstable: barCount - 1 + max(1, barCount-1), barCount: barCount,
			bandK: bandK, highShift: highShift, midShift: midShift, lowShift: lowShift}
	}
	closePrice := s.Close()
	// 延迟读取顺序使均价从窗口起点开始累加，而标准差和真实波幅在首次检查收缩时才开始。
	priceSma := closePrice.smaFrom(barCount, barCount-1)
	momentumUnstable := barCount - 1 + max(1, barCount-1)
	variance := closePrice.varianceFrom(barCount, Population, momentumUnstable)
	priceStdDev := s.Map(variance.unstable, func(i int, _ Bar) num.Num { return variance.Value(i).Sqrt() })
	trueRangeSma := s.TrueRange().smaFrom(barCount, momentumUnstable)
	highestHigh, lowestLow := s.High().Highest(barCount), s.Low().Lowest(barCount)
	averageHighLow := s.Map(max(highestHigh.unstable, lowestLow.unstable), func(i int, _ Bar) num.Num {
		return highestHigh.Value(i).Add(lowestLow.Value(i)).Div(num.Int(2))
	})
	averageHighLowAndSma := s.Map(max(averageHighLow.unstable, priceSma.unstable), func(i int, _ Bar) num.Num {
		return averageHighLow.Value(i).Add(priceSma.Value(i)).Div(num.Int(2))
	})
	detrended := s.Map(max(closePrice.unstable, averageHighLowAndSma.unstable), func(i int, b Bar) num.Num {
		return b.Close.Sub(averageHighLowAndSma.Value(i))
	})
	unstable := max(max(priceSma.unstable, priceStdDev.unstable), max(trueRangeSma.unstable, momentumUnstable))
	momentum := detrended.regressionFrom(barCount, unstable).Line
	prototype := s.Close().Value(0)
	zero := prototype.FromFloat(0)
	k := prototypeNumber(zero, bandK)
	factors := [3]num.Num{prototypeNumber(zero, highShift), prototypeNumber(zero, midShift), prototypeNumber(zero, lowShift)}
	levelsOrder := [3]SqueezeLevel{SqueezeHigh, SqueezeMid, SqueezeLow}
	x := &SqueezeIndicator{series: s, values: make([]num.Num, s.Len()), levels: make([]SqueezeLevel, s.Len()), unstable: unstable,
		barCount: barCount, bandK: bandK, highShift: highShift, midShift: midShift, lowShift: lowShift}
	for i := range s.Len() {
		x.values[i] = num.NaN()
		x.levels[i] = SqueezeNone
		if i < unstable {
			continue
		}
		value := momentum.Value(i)
		upper, lower := squeezeBands(i, priceSma, priceStdDev, k)
		if finiteNumber(value) && finiteNumber(upper) && finiteNumber(lower) {
			x.values[i] = value
		}
		for level, factor := range factors {
			basis, atrWidth := priceSma.Value(i), trueRangeSma.Value(i)
			if basis.IsNaN() || atrWidth.IsNaN() {
				continue
			}
			shift := atrWidth.Mul(factor)
			lowerBound := basis.Sub(shift)
			if lowerBound.Less(lower) && upper.Less(basis.Add(shift)) {
				x.levels[i] = levelsOrder[level]
				break
			}
		}
	}
	return x
}

func squeezeBands(index int, sma, stdDev Indicator, k num.Num) (num.Num, num.Num) {
	basis, deviation := sma.Value(index), stdDev.Value(index)
	if basis.IsNaN() || deviation.IsNaN() {
		return num.NaN(), num.NaN()
	}
	width := deviation.Mul(k)
	return basis.Add(width), basis.Sub(width)
}
