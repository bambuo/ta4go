package ta

import (
	"math"
	"slices"

	"github.com/biuware/ta4go/num"
)

const (
	LPPLSShortMinWindow, LPPLSShortMaxWindow, LPPLSShortWindowStep = 40, 120, 4
	LPPLSLongMinWindow, LPPLSLongMaxWindow, LPPLSLongWindowStep    = 125, 750, 5
)

type LPPLSConfidenceScanIndicator struct {
	series                           *Series
	price                            Indicator
	minWindow, maxWindow, windowStep int
	values                           []LPPLSConfidence
	unstable                         int
}

func NewLPPLSConfidenceScanIndicator(price Indicator, minWindow, maxWindow, windowStep int) *LPPLSConfidenceScanIndicator {
	if price.series == nil {
		panic("LPPLS 置信度扫描需要行情来源")
	}
	if minWindow < 10 || maxWindow < minWindow || maxWindow > 5000 {
		panic("LPPLS 窗口范围必须满足 10 <= min <= max <= 5000")
	}
	if windowStep < 1 {
		panic("LPPLS 窗口步长必须为正")
	}
	if (maxWindow-minWindow)/windowStep+1 > 1000 {
		panic("LPPLS 扫描最多覆盖一千个窗口")
	}
	x := &LPPLSConfidenceScanIndicator{series: price.series, price: price, minWindow: minWindow, maxWindow: maxWindow, windowStep: windowStep, values: make([]LPPLSConfidence, price.series.Len()), unstable: price.unstable + maxWindow - 1}
	for i := range x.values {
		x.values[i] = x.calculate(i)
	}
	return x
}
func NewSeriesLPPLSShortScan(s *Series) *LPPLSConfidenceScanIndicator {
	return NewLPPLSConfidenceScanIndicator(s.Close(), LPPLSShortMinWindow, LPPLSShortMaxWindow, LPPLSShortWindowStep)
}
func NewSeriesLPPLSLongScan(s *Series) *LPPLSConfidenceScanIndicator {
	return NewLPPLSConfidenceScanIndicator(s.Close(), LPPLSLongMinWindow, LPPLSLongMaxWindow, LPPLSLongWindowStep)
}

func (x *LPPLSConfidenceScanIndicator) readLogPrices(start, end int) ([]float64, bool) {
	ref := x.price.Value(end)
	zero := ref.FromFloat(0)
	if !finiteNumber(ref) || !zero.Less(ref) {
		return nil, false
	}
	logs := make([]float64, end-start+1)
	for i := start; i <= end; i++ {
		value := x.price.Value(i)
		if !finiteNumber(value) || !zero.Less(value) {
			return nil, false
		}
		ratio := value.Div(ref)
		var centered num.Num
		if finiteNumber(ratio) && zero.Less(ratio) {
			centered = ratio.Log()
		} else {
			lv := value.Log()
			if !finiteNumber(lv) {
				return nil, false
			}
			centered = lv.Sub(ref.Log())
		}
		result := centered.Float64()
		if !finite64(result) {
			return nil, false
		}
		logs[i-start] = result
	}
	return logs, true
}
func lpplsProximity(offsets []float64) float64 {
	if len(offsets) == 0 {
		return math.NaN()
	}
	slices.Sort(offsets)
	n := len(offsets)
	median := offsets[n/2]
	if n%2 == 0 {
		median = (offsets[n/2-1] + offsets[n/2]) * .5
	}
	return 1 - math.Max(0, math.Min(1, median))
}
func (x *LPPLSConfidenceScanIndicator) calculate(index int) LPPLSConfidence {
	start := index - x.maxWindow + 1
	if start < x.price.unstable {
		return LPPLSUndefinedConfidence()
	}
	logs, ok := x.readLogPrices(start, index)
	if !ok {
		return LPPLSUndefinedConfidence()
	}
	count := x.WindowCount()
	var pos, neg []float64
	for ordinal := range count {
		window := x.minWindow + ordinal*x.windowStep
		fit, ok := FitLPPLSShort(logs[len(logs)-window:])
		if !ok {
			continue
		}
		bubble, qualified := fit.Qualify()
		if !qualified {
			continue
		}
		switch bubble {
		case LPPLPositive:
			pos = append(pos, fit.CriticalTimeOffset())
		case LPPLNegative:
			neg = append(neg, fit.CriticalTimeOffset())
		}
	}
	result, _ := NewLPPLSConfidence(count, len(pos), len(neg), lpplsProximity(pos), lpplsProximity(neg))
	return result
}
func (x *LPPLSConfidenceScanIndicator) Value(index int) LPPLSConfidence { return x.values[index] }
func (x *LPPLSConfidenceScanIndicator) UnstableBars() int               { return x.unstable }
func (x *LPPLSConfidenceScanIndicator) WindowCount() int {
	return (x.maxWindow-x.minWindow)/x.windowStep + 1
}
func (x *LPPLSConfidenceScanIndicator) PriceIndicator() Indicator { return x.price }
func (x *LPPLSConfidenceScanIndicator) MinWindow() int            { return x.minWindow }
func (x *LPPLSConfidenceScanIndicator) MaxWindow() int            { return x.maxWindow }
func (x *LPPLSConfidenceScanIndicator) WindowStep() int           { return x.windowStep }
func (x *LPPLSConfidenceScanIndicator) Results() Values[LPPLSConfidence] {
	return Values[LPPLSConfidence]{series: x.series, values: x.values, unstable: x.unstable}.
		withSerializationDescriptor(x.SerializationDescriptor())
}
func (x *LPPLSConfidenceScanIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("LPPLSConfidenceScanIndicator").WithOrderedParameters([]ComponentParameter{
		{"minWindow", x.minWindow}, {"maxWindow", x.maxWindow}, {"windowStep", x.windowStep},
	}).AddComponent(x.price.serializationChild()).Build()
}
