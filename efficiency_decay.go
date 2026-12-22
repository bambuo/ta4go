package ta

import "github.com/biuware/ta4go/num"

// EfficiencyDecayIndicator 跟踪当前同向趋势中 Kaufman 效率比率自峰值的衰减。
type EfficiencyDecayIndicator struct {
	price      Indicator
	barCount   int
	pathLength Indicator
	ratios     []num.Num
	peaks      []num.Num
	values     []num.Num
	unstable   int
}

func NewEfficiencyDecayIndicator(price Indicator, barCount int) *EfficiencyDecayIndicator {
	if price.series == nil || barCount < 1 {
		panic("效率衰减指标需要有效价格和正窗口")
	}
	difference := price.Difference()
	absolute := price.series.Map(difference.unstable, func(i int, _ Bar) num.Num { return difference.Value(i).Abs() })
	x := &EfficiencyDecayIndicator{price: price, barCount: barCount, pathLength: absolute.RunningTotal(barCount), unstable: price.unstable + barCount}
	n := price.series.Len()
	x.ratios = make([]num.Num, n)
	x.peaks = make([]num.Num, n)
	x.values = make([]num.Num, n)
	for i := range n {
		x.ratios[i], x.peaks[i], x.values[i] = num.NaN(), num.NaN(), num.NaN()
	}
	for i := range n {
		signed := x.signedRatio(i)
		if i < x.unstable || !finiteNumber(signed) || signed.IsZero() {
			continue
		}
		x.ratios[i] = signed.Abs()
		peak := signed
		if i > 0 && finiteNumber(x.peaks[i-1]) && x.peaks[i-1].Less(num.Int(0)) == signed.Less(num.Int(0)) {
			if signed.Less(num.Int(0)) {
				peak = x.peaks[i-1].Min(signed)
			} else {
				peak = x.peaks[i-1].Max(signed)
			}
		}
		x.peaks[i] = peak
		absolutePeak := peak.Abs()
		if finiteNumber(x.ratios[i]) && finiteNumber(absolutePeak) && num.Int(0).Less(absolutePeak) {
			x.values[i] = num.Int(1).Sub(x.ratios[i].Div(absolutePeak))
		}
	}
	return x
}

func (x *EfficiencyDecayIndicator) signedRatio(index int) num.Num {
	if index < x.unstable || index < 0 || index >= len(x.values) {
		return num.NaN()
	}
	current, previous := x.price.Value(index), x.price.Value(index-x.barCount)
	path := x.pathLength.Value(index)
	if !finiteNumber(current) || !finiteNumber(previous) || !finiteNumber(path) || !num.Int(0).Less(path) {
		return num.NaN()
	}
	ratio := current.Sub(previous).Div(path)
	if !finiteNumber(ratio) {
		return num.NaN()
	}
	return ratio
}

func (x *EfficiencyDecayIndicator) Value(index int) num.Num           { return x.values[index] }
func (x *EfficiencyDecayIndicator) UnstableBars() int                 { return x.unstable }
func (x *EfficiencyDecayIndicator) EfficiencyRatio(index int) num.Num { return x.ratios[index] }
func (x *EfficiencyDecayIndicator) PeakEfficiencyRatio(index int) num.Num {
	return x.peaks[index].Abs()
}
func (x *EfficiencyDecayIndicator) PriceIndicator() Indicator { return x.price }
func (x *EfficiencyDecayIndicator) BarCount() int             { return x.barCount }
func (x *EfficiencyDecayIndicator) Indicator() Indicator {
	result := Indicator{series: x.price.series, values: x.values, unstable: x.unstable}
	return indicatorWithOrderedDescriptor(result, "EfficiencyDecayIndicator", []ComponentParameter{{"barCount", x.barCount}}, x.price.serializationChild())
}

func (x Indicator) EfficiencyDecay(barCount int) *EfficiencyDecayIndicator {
	return NewEfficiencyDecayIndicator(x, barCount)
}
