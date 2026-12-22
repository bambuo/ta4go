package ta

import (
	"math"

	"github.com/biuware/ta4go/num"
)

// ConvergenceDivergenceType 指定非严格收敛或发散方向。
type ConvergenceDivergenceType uint8

const (
	PositiveConvergent ConvergenceDivergenceType = iota
	NegativeConvergent
	PositiveDivergent
	NegativeDivergent
)

// ConvergenceDivergenceStrictType 指定要求窗口内连续上涨或下跌的严格方向。
type ConvergenceDivergenceStrictType uint8

const (
	PositiveConvergentStrict ConvergenceDivergenceStrictType = iota
	NegativeConvergentStrict
	PositiveDivergentStrict
	NegativeDivergentStrict
)

// ConvergenceDivergenceIndicator 比较两个指标的相关系数和参考指标的相对斜率。
type ConvergenceDivergenceIndicator struct{ Values[bool] }

// NewConvergenceDivergenceIndicator 创建非严格收敛或发散指标。
// limits 依次为 minStrength 与 minSlope，省略时采用默认值 0.8 与 0.3。
func NewConvergenceDivergenceIndicator(ref, other Indicator, barCount int, kind ConvergenceDivergenceType, limits ...float64) *ConvergenceDivergenceIndicator {
	checkPeriod(barCount)
	if ref.series == nil || other.series != ref.series || kind > NegativeDivergent || len(limits) > 2 {
		panic("收敛发散指标参数无效")
	}
	minStrength, minSlope := .8, .3
	if len(limits) > 0 {
		minStrength = limits[0]
	}
	if len(limits) > 1 {
		minSlope = limits[1]
	}
	prototype := ref.series.Bar(0).Close
	strength := prototypeNumber(prototype, min(1, math.Abs(minStrength)))
	slopeLimit := prototypeNumber(prototype, minSlope)
	correlation := ref.CorrelationCoefficient(other, barCount, Population)
	line := ref.Regression(barCount).Line
	unstable := max(ref.unstable, other.unstable) + barCount - 1
	values := ref.series.MapValues(unstable, func(index int, _ Bar) bool {
		if strength.IsZero() {
			return false
		}
		coefficient := correlation.Value(index)
		first := max(0, index-barCount+1)
		current, initial := line.Value(index), line.Value(first)
		relativeSlope := current.Sub(initial).Div(current)
		absSlope := slopeLimit.Abs()
		switch kind {
		case PositiveConvergent:
			return atMost(strength, coefficient) && atMost(absSlope, relativeSlope)
		case NegativeConvergent:
			return atMost(strength, coefficient) && atMost(relativeSlope, absSlope.Negate())
		case PositiveDivergent:
			return atMost(coefficient, strength.Negate()) && atMost(absSlope, relativeSlope)
		default:
			return atMost(coefficient, strength.Negate()) && atMost(relativeSlope, absSlope.Negate())
		}
	})
	values.component = NewComponentDescriptorBuilder().WithType("ConvergenceDivergenceIndicator").
		WithOrderedParameters([]ComponentParameter{
			{"barCount", barCount},
			{"type", convergenceDivergenceTypeName(kind)},
			{"minStrength", descriptorNumberText(strength)},
			{"minSlope", descriptorNumberText(slopeLimit)},
			{"unstableBars", unstable},
		}).
		AddComponent(ref.serializationChild()).
		AddComponent(other.serializationChild()).Build()
	return &ConvergenceDivergenceIndicator{values}
}

// NewStrictConvergenceDivergenceIndicator 创建要求连续上涨或下跌的严格指标。
func NewStrictConvergenceDivergenceIndicator(ref, other Indicator, barCount int, kind ConvergenceDivergenceStrictType) *ConvergenceDivergenceIndicator {
	checkPeriod(barCount)
	if ref.series == nil || other.series != ref.series || kind > NegativeDivergentStrict {
		panic("严格收敛发散指标参数无效")
	}
	refRising, refFalling := ref.Rising(barCount, 1), ref.Falling(barCount, 1)
	otherRising, otherFalling := other.Rising(barCount, 1), other.Falling(barCount, 1)
	unstable := max(ref.unstable, other.unstable) + barCount - 1
	values := ref.series.MapValues(unstable, func(index int, _ Bar) bool {
		switch kind {
		case PositiveConvergentStrict:
			return refRising(index) && otherRising(index)
		case NegativeConvergentStrict:
			return refFalling(index) && otherFalling(index)
		case PositiveDivergentStrict:
			return refRising(index) && otherFalling(index)
		default:
			return refFalling(index) && otherRising(index)
		}
	})
	values.component = NewComponentDescriptorBuilder().WithType("ConvergenceDivergenceIndicator").
		WithOrderedParameters([]ComponentParameter{
			{"barCount", barCount},
			{"strictType", convergenceDivergenceStrictTypeName(kind)},
			{"unstableBars", unstable},
		}).
		AddComponent(ref.serializationChild()).
		AddComponent(other.serializationChild()).Build()
	return &ConvergenceDivergenceIndicator{values}
}

func convergenceDivergenceTypeName(kind ConvergenceDivergenceType) string {
	switch kind {
	case PositiveConvergent:
		return "positiveConvergent"
	case NegativeConvergent:
		return "negativeConvergent"
	case PositiveDivergent:
		return "positiveDivergent"
	default:
		return "negativeDivergent"
	}
}

func convergenceDivergenceStrictTypeName(kind ConvergenceDivergenceStrictType) string {
	switch kind {
	case PositiveConvergentStrict:
		return "positiveConvergentStrict"
	case NegativeConvergentStrict:
		return "negativeConvergentStrict"
	case PositiveDivergentStrict:
		return "positiveDivergentStrict"
	default:
		return "negativeDivergentStrict"
	}
}

// Value 返回指定索引的布尔结果。
func (x *ConvergenceDivergenceIndicator) Value(index int) bool { return x.Values.Value(index) }

// UnstableBars 返回两个输入、相关性和回归共同决定的不稳定根数。
func (x *ConvergenceDivergenceIndicator) UnstableBars() int { return x.Values.unstable }

// Indicator 将布尔结果转换为通用指标。
func (x *ConvergenceDivergenceIndicator) Indicator() Indicator {
	values := make([]num.Num, len(x.Values.values))
	for i, value := range x.Values.values {
		if value {
			values[i] = num.Int(1)
		} else {
			values[i] = num.Int(0)
		}
	}
	result := Indicator{series: x.Values.series, values: values, unstable: x.Values.unstable}
	result.component = x.Values.component
	return result
}
