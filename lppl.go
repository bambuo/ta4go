package ta

import (
	"errors"
	"math"

	"github.com/biuware/ta4go/num"
)

type LPPLSBubble uint8

const (
	LPPLPositive LPPLSBubble = iota
	LPPLNegative
)

type LPPLSConfidence struct {
	WindowCount, PositiveQualified, NegativeQualified int
	PositiveTcProximity, NegativeTcProximity          float64
}

func NewLPPLSConfidence(windowCount, positiveQualified, negativeQualified int, positiveProximity, negativeProximity float64) (LPPLSConfidence, error) {
	if windowCount < 0 || positiveQualified < 0 || negativeQualified < 0 || int64(positiveQualified)+int64(negativeQualified) > int64(windowCount) {
		return LPPLSConfidence{}, errors.New("LPPLS 合格窗口数必须非负且不超过总窗口数")
	}
	checkProximity := func(qualified int, value float64) error {
		if qualified == 0 {
			if !math.IsNaN(value) {
				return errors.New("没有合格拟合时临界时间接近度必须为 NaN")
			}
			return nil
		}
		if math.IsNaN(value) || value < 0 || value > 1 {
			return errors.New("临界时间接近度必须位于零至一")
		}
		return nil
	}
	if err := checkProximity(positiveQualified, positiveProximity); err != nil {
		return LPPLSConfidence{}, err
	}
	if err := checkProximity(negativeQualified, negativeProximity); err != nil {
		return LPPLSConfidence{}, err
	}
	return LPPLSConfidence{windowCount, positiveQualified, negativeQualified, positiveProximity, negativeProximity}, nil
}

func LPPLSUndefinedConfidence() LPPLSConfidence {
	return LPPLSConfidence{PositiveTcProximity: math.NaN(), NegativeTcProximity: math.NaN()}
}

func (c LPPLSConfidence) Defined() bool { return c.WindowCount > 0 }
func (c LPPLSConfidence) QualifiedCount(bubble LPPLSBubble) int {
	if bubble == LPPLPositive {
		return c.PositiveQualified
	}
	return c.NegativeQualified
}
func (c LPPLSConfidence) ConfidenceFor(bubble LPPLSBubble) float64 {
	if !c.Defined() {
		return math.NaN()
	}
	return float64(c.QualifiedCount(bubble)) / float64(c.WindowCount)
}
func (c LPPLSConfidence) CriticalTimeProximity(bubble LPPLSBubble) float64 {
	if bubble == LPPLPositive {
		return c.PositiveTcProximity
	}
	return c.NegativeTcProximity
}

// PrecomputedLPPLSConfidence 将逐根置信度切片适配为指标数据源。
func PrecomputedLPPLSConfidence(s *Series, unstable int, values []LPPLSConfidence) Values[LPPLSConfidence] {
	if s == nil || unstable < 0 || len(values) != s.Len() {
		panic("LPPLS 置信度序列需要有效行情及等长结果")
	}
	return Values[LPPLSConfidence]{series: s, values: values, unstable: unstable}
}

// LPPLSConfidenceIndicator 将逐根 LPPLS 置信度结果投影为正负泡沫的置信度数值。
type LPPLSConfidenceIndicator struct {
	source Values[LPPLSConfidence]
	bubble LPPLSBubble
	values []num.Num
}

func NewLPPLSConfidenceIndicator(source Values[LPPLSConfidence], bubble LPPLSBubble) *LPPLSConfidenceIndicator {
	if bubble > LPPLNegative || source.series == nil {
		panic("LPPLS 置信度方向或来源无效")
	}
	x := &LPPLSConfidenceIndicator{source: source, bubble: bubble, values: make([]num.Num, source.series.Len())}
	for i := range x.values {
		x.values[i] = num.NaN()
		if i < source.unstable {
			continue
		}
		value := source.Value(i).ConfidenceFor(bubble)
		if !math.IsNaN(value) && !math.IsInf(value, 0) {
			x.values[i] = source.series.Bar(0).Close.FromFloat(value)
		}
	}
	return x
}
func (x *LPPLSConfidenceIndicator) Value(index int) num.Num { return x.values[index] }
func (x *LPPLSConfidenceIndicator) UnstableBars() int       { return x.source.unstable }
func (x *LPPLSConfidenceIndicator) Bubble() LPPLSBubble     { return x.bubble }
func (x *LPPLSConfidenceIndicator) SerializationDescriptor() *ComponentDescriptor {
	bubble := "POSITIVE"
	if x.bubble == LPPLNegative {
		bubble = "NEGATIVE"
	}
	return NewComponentDescriptorBuilder().WithType("LPPLSConfidenceIndicator").
		WithOrderedParameters([]ComponentParameter{{"bubble", bubble}}).AddComponent(x.source.serializationChild()).Build()
}
func (x *LPPLSConfidenceIndicator) Indicator() Indicator {
	result := Indicator{series: x.source.series, values: x.values, unstable: x.source.unstable}
	result.component = x.SerializationDescriptor()
	return result
}

// LPPLSCriticalTimeProximityIndicator 返回指定泡沫方向在合格拟合中的临界时间接近度。
type LPPLSCriticalTimeProximityIndicator struct {
	source Values[LPPLSConfidence]
	bubble LPPLSBubble
	values []num.Num
}

func NewLPPLSCriticalTimeProximityIndicator(source Values[LPPLSConfidence], bubble LPPLSBubble) *LPPLSCriticalTimeProximityIndicator {
	if bubble > LPPLNegative || source.series == nil {
		panic("LPPLS 临界时间接近度方向或来源无效")
	}
	x := &LPPLSCriticalTimeProximityIndicator{source: source, bubble: bubble, values: make([]num.Num, source.series.Len())}
	for i := range x.values {
		x.values[i] = num.NaN()
		if i < source.unstable {
			continue
		}
		value := source.Value(i).CriticalTimeProximity(bubble)
		if !math.IsNaN(value) && !math.IsInf(value, 0) {
			x.values[i] = source.series.Bar(0).Close.FromFloat(value)
		}
	}
	return x
}
func (x *LPPLSCriticalTimeProximityIndicator) Value(index int) num.Num { return x.values[index] }
func (x *LPPLSCriticalTimeProximityIndicator) UnstableBars() int       { return x.source.unstable }
func (x *LPPLSCriticalTimeProximityIndicator) Bubble() LPPLSBubble     { return x.bubble }
func (x *LPPLSCriticalTimeProximityIndicator) SerializationDescriptor() *ComponentDescriptor {
	bubble := "POSITIVE"
	if x.bubble == LPPLNegative {
		bubble = "NEGATIVE"
	}
	return NewComponentDescriptorBuilder().WithType("LPPLSCriticalTimeProximityIndicator").
		WithOrderedParameters([]ComponentParameter{{"bubble", bubble}}).AddComponent(x.source.serializationChild()).Build()
}
func (x *LPPLSCriticalTimeProximityIndicator) Indicator() Indicator {
	result := Indicator{series: x.source.series, values: x.values, unstable: x.source.unstable}
	result.component = x.SerializationDescriptor()
	return result
}
