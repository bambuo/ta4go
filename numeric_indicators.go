package ta

import (
	"errors"
	"fmt"

	"github.com/biuware/ta4go/num"
)

// UnaryOperation 指定一元数值运算类型。
type UnaryOperation uint8

const (
	UnaryOperationAbs UnaryOperation = iota
	UnaryOperationSqrt
	UnaryOperationLog
	UnaryOperationPow
	UnaryOperationSubstitute
)

// BinaryOperation 指定二元数值运算类型。
type BinaryOperation uint8

const (
	BinaryOperationPlus BinaryOperation = iota
	BinaryOperationMinus
	BinaryOperationMultiply
	BinaryOperationDivide
	BinaryOperationMin
	BinaryOperationMax
)

// UnaryOperationIndicator 对单个数值指标逐根应用一元运算。
type UnaryOperationIndicator struct {
	Indicator
	operation       UnaryOperation
	operand         Indicator
	exponent        num.Num
	valueToReplace  num.Num
	replacement     num.Num
	hasSubstitution bool
}

func newUnaryOperation(operation UnaryOperation, operand Indicator, exponent, valueToReplace, replacement num.Num, hasSubstitution bool) (*UnaryOperationIndicator, error) {
	if operand.series == nil {
		return nil, errors.New("一元运算的操作数不能为空")
	}
	switch operation {
	case UnaryOperationAbs, UnaryOperationSqrt, UnaryOperationLog:
		if !exponent.IsNaN() || hasSubstitution {
			return nil, errors.New("该一元运算不接受额外参数")
		}
	case UnaryOperationPow:
		if exponent.IsNaN() || hasSubstitution {
			return nil, errors.New("幂运算需要有效指数")
		}
	case UnaryOperationSubstitute:
		if !hasSubstitution {
			return nil, errors.New("替换运算需要原值与替换值")
		}
	default:
		return nil, fmt.Errorf("未知一元运算：%d", operation)
	}
	values := operand.series.Map(operand.unstable, func(i int, _ Bar) num.Num {
		input := operand.Value(i)
		switch operation {
		case UnaryOperationAbs:
			return input.Abs()
		case UnaryOperationSqrt:
			return input.Sqrt()
		case UnaryOperationLog:
			return input.Log()
		case UnaryOperationPow:
			return input.Pow(exponent)
		case UnaryOperationSubstitute:
			if input.Equal(valueToReplace) {
				return replacement
			}
			return input
		default:
			return num.NaN()
		}
	})
	parameters := []ComponentParameter{{"operation", unaryOperationName(operation)}}
	switch operation {
	case UnaryOperationPow:
		parameters = append(parameters, ComponentParameter{"exponent", descriptorNumberText(exponent)})
	case UnaryOperationSubstitute:
		parameters = append(parameters,
			ComponentParameter{"valueToReplace", descriptorNumberText(valueToReplace)},
			ComponentParameter{"replacementValue", descriptorNumberText(replacement)})
	}
	values = indicatorWithOrderedDescriptor(values, "UnaryOperationIndicator", parameters, operand.serializationChild())
	return &UnaryOperationIndicator{Indicator: values, operation: operation, operand: operand, exponent: exponent, valueToReplace: valueToReplace, replacement: replacement, hasSubstitution: hasSubstitution}, nil
}

func unaryOperationName(operation UnaryOperation) string {
	switch operation {
	case UnaryOperationAbs:
		return "ABS"
	case UnaryOperationSqrt:
		return "SQRT"
	case UnaryOperationLog:
		return "LOG"
	case UnaryOperationPow:
		return "POW"
	default:
		return "SUBSTITUTE"
	}
}

// NewUnaryOperationIndicator 创建仅需操作数的 ABS、SQRT 或 LOG 指标。
func NewUnaryOperationIndicator(operation UnaryOperation, operand Indicator) (*UnaryOperationIndicator, error) {
	return newUnaryOperation(operation, operand, num.NaN(), num.NaN(), num.NaN(), false)
}

// NewUnaryPowIndicator 创建幂运算指标。
func NewUnaryPowIndicator(operand Indicator, exponent num.Num) (*UnaryOperationIndicator, error) {
	return newUnaryOperation(UnaryOperationPow, operand, exponent, num.NaN(), num.NaN(), false)
}

// NewUnarySubstituteIndicator 创建精确相等替换指标。
func NewUnarySubstituteIndicator(operand Indicator, valueToReplace, replacement num.Num) (*UnaryOperationIndicator, error) {
	return newUnaryOperation(UnaryOperationSubstitute, operand, num.NaN(), valueToReplace, replacement, true)
}

func mustUnaryIndicator(indicator *UnaryOperationIndicator, err error) *UnaryOperationIndicator {
	if err != nil {
		panic(err)
	}
	return indicator
}

func UnaryAbsIndicator(operand Indicator) *UnaryOperationIndicator {
	return mustUnaryIndicator(NewUnaryOperationIndicator(UnaryOperationAbs, operand))
}
func UnarySqrtIndicator(operand Indicator) *UnaryOperationIndicator {
	return mustUnaryIndicator(NewUnaryOperationIndicator(UnaryOperationSqrt, operand))
}
func UnaryLogIndicator(operand Indicator) *UnaryOperationIndicator {
	return mustUnaryIndicator(NewUnaryOperationIndicator(UnaryOperationLog, operand))
}
func UnaryPowIndicator(operand Indicator, exponent num.Num) *UnaryOperationIndicator {
	return mustUnaryIndicator(NewUnaryPowIndicator(operand, exponent))
}
func UnarySubstituteIndicator(operand Indicator, valueToReplace, replacement num.Num) *UnaryOperationIndicator {
	return mustUnaryIndicator(NewUnarySubstituteIndicator(operand, valueToReplace, replacement))
}

func (x *UnaryOperationIndicator) Operation() UnaryOperation { return x.operation }
func (x *UnaryOperationIndicator) Operand() Indicator        { return x.operand }
func (x *UnaryOperationIndicator) Exponent() num.Num         { return x.exponent }
func (x *UnaryOperationIndicator) ValueToReplace() num.Num   { return x.valueToReplace }
func (x *UnaryOperationIndicator) ReplacementValue() num.Num { return x.replacement }
func (x *UnaryOperationIndicator) AsIndicator() Indicator    { return x.Indicator }

// BinaryOperationIndicator 对同一行情的两个数值指标逐根应用二元运算。
type BinaryOperationIndicator struct {
	Indicator
	operation   BinaryOperation
	left, right Indicator
}

// NewBinaryOperationIndicator 创建二元运算指标。
func NewBinaryOperationIndicator(operation BinaryOperation, left, right Indicator) (*BinaryOperationIndicator, error) {
	if left.series == nil || right.series == nil || left.series != right.series {
		return nil, errors.New("二元运算的两个指标必须来自同一行情序列")
	}
	var apply func(num.Num, num.Num) num.Num
	switch operation {
	case BinaryOperationPlus:
		apply = num.Num.Add
	case BinaryOperationMinus:
		apply = num.Num.Sub
	case BinaryOperationMultiply:
		apply = num.Num.Mul
	case BinaryOperationDivide:
		apply = num.Num.Div
	case BinaryOperationMin:
		apply = num.Num.Min
	case BinaryOperationMax:
		apply = num.Num.Max
	default:
		return nil, fmt.Errorf("未知二元运算：%d", operation)
	}
	values := left.combine(right, apply)
	values = indicatorWithOrderedDescriptor(values, "BinaryOperationIndicator", []ComponentParameter{{"operation", binaryOperationName(operation)}}, left.serializationChild(), right.serializationChild())
	return &BinaryOperationIndicator{Indicator: values, operation: operation, left: left, right: right}, nil
}

func binaryOperationName(operation BinaryOperation) string {
	switch operation {
	case BinaryOperationPlus:
		return "PLUS"
	case BinaryOperationMinus:
		return "MINUS"
	case BinaryOperationMultiply:
		return "MULTIPLY"
	case BinaryOperationDivide:
		return "DIVIDE"
	case BinaryOperationMin:
		return "MIN"
	default:
		return "MAX"
	}
}

func mustBinaryIndicator(indicator *BinaryOperationIndicator, err error) *BinaryOperationIndicator {
	if err != nil {
		panic(err)
	}
	return indicator
}

func BinarySum(left, right Indicator) *BinaryOperationIndicator {
	return mustBinaryIndicator(NewBinaryOperationIndicator(BinaryOperationPlus, left, right))
}
func BinaryDifference(left, right Indicator) *BinaryOperationIndicator {
	return mustBinaryIndicator(NewBinaryOperationIndicator(BinaryOperationMinus, left, right))
}
func BinaryProduct(left, right Indicator) *BinaryOperationIndicator {
	return mustBinaryIndicator(NewBinaryOperationIndicator(BinaryOperationMultiply, left, right))
}
func BinaryQuotient(left, right Indicator) *BinaryOperationIndicator {
	return mustBinaryIndicator(NewBinaryOperationIndicator(BinaryOperationDivide, left, right))
}
func BinaryMin(left, right Indicator) *BinaryOperationIndicator {
	return mustBinaryIndicator(NewBinaryOperationIndicator(BinaryOperationMin, left, right))
}
func BinaryMax(left, right Indicator) *BinaryOperationIndicator {
	return mustBinaryIndicator(NewBinaryOperationIndicator(BinaryOperationMax, left, right))
}

func (x *BinaryOperationIndicator) Operation() BinaryOperation { return x.operation }
func (x *BinaryOperationIndicator) Left() Indicator            { return x.left }
func (x *BinaryOperationIndicator) Right() Indicator           { return x.right }
func (x *BinaryOperationIndicator) AsIndicator() Indicator     { return x.Indicator }

// NumericIndicator 提供链式数值运算接口。
type NumericIndicator struct{ Indicator }

func wrapNumericIndicator(delegate Indicator) NumericIndicator {
	wrapped := delegate
	wrapped.component = NewComponentDescriptorBuilder().WithType("NumericIndicator").
		AddComponent(delegate.serializationChild()).Build()
	return NumericIndicator{wrapped}
}

func OfNumericIndicator(delegate Indicator) NumericIndicator { return wrapNumericIndicator(delegate) }

func NumericClosePrice(series *Series) NumericIndicator { return wrapNumericIndicator(series.Close()) }
func NumericVolume(series *Series) NumericIndicator     { return wrapNumericIndicator(series.Volume()) }

func (x NumericIndicator) Delegate() Indicator { return x.Indicator }

func numericConstant(series *Series, value any) num.Num {
	prototype := num.Int(0)
	if series != nil && series.Len() > 0 {
		prototype = series.Bar(0).Close
	}
	switch v := value.(type) {
	case num.Num:
		return v
	case int:
		return elliottMonteCarloNumOfInt(prototype, int64(v))
	case int8:
		return elliottMonteCarloNumOfInt(prototype, int64(v))
	case int16:
		return elliottMonteCarloNumOfInt(prototype, int64(v))
	case int32:
		return elliottMonteCarloNumOfInt(prototype, int64(v))
	case int64:
		return elliottMonteCarloNumOfInt(prototype, v)
	case uint:
		return elliottMonteCarloNumOfFloat(prototype, float64(v))
	case uint8:
		return elliottMonteCarloNumOfInt(prototype, int64(v))
	case uint16:
		return elliottMonteCarloNumOfInt(prototype, int64(v))
	case uint32:
		return elliottMonteCarloNumOfInt(prototype, int64(v))
	case uint64:
		return elliottMonteCarloNumOfFloat(prototype, float64(v))
	case float32:
		return barNumFromFloat(prototype, float64(v))
	case float64:
		return barNumFromFloat(prototype, v)
	default:
		panic(fmt.Sprintf("不支持的数值常量类型 %T", value))
	}
}

func numericOperand(x NumericIndicator, value any) Indicator {
	switch v := value.(type) {
	case Indicator:
		if v.series != x.series {
			panic("两个指标来自不同的行情序列")
		}
		return v
	case NumericIndicator:
		if v.series != x.series {
			panic("两个指标来自不同的行情序列")
		}
		return v.Indicator
	case *NumericIndicator:
		if v == nil || v.series != x.series {
			panic("两个指标来自不同的行情序列")
		}
		return v.Indicator
	case *UnaryOperationIndicator:
		if v == nil || v.series != x.series {
			panic("两个指标来自不同的行情序列")
		}
		return v.Indicator
	case *BinaryOperationIndicator:
		if v == nil || v.series != x.series {
			panic("两个指标来自不同的行情序列")
		}
		return v.Indicator
	default:
		return x.series.Constant(numericConstant(x.series, value))
	}
}

func (x NumericIndicator) binary(operation BinaryOperation, value any) NumericIndicator {
	other := numericOperand(x, value)
	result, err := NewBinaryOperationIndicator(operation, x.Indicator, other)
	if err != nil {
		panic(err)
	}
	return wrapNumericIndicator(result.Indicator)
}

func binaryOperator(operation BinaryOperation) func(num.Num, num.Num) num.Num {
	switch operation {
	case BinaryOperationPlus:
		return num.Num.Add
	case BinaryOperationMinus:
		return num.Num.Sub
	case BinaryOperationMultiply:
		return num.Num.Mul
	case BinaryOperationDivide:
		return num.Num.Div
	case BinaryOperationMin:
		return num.Num.Min
	case BinaryOperationMax:
		return num.Num.Max
	default:
		panic("未知二元运算")
	}
}

func (x NumericIndicator) Plus(value any) NumericIndicator {
	return x.binary(BinaryOperationPlus, value)
}
func (x NumericIndicator) Minus(value any) NumericIndicator {
	return x.binary(BinaryOperationMinus, value)
}
func (x NumericIndicator) MultipliedBy(value any) NumericIndicator {
	return x.binary(BinaryOperationMultiply, value)
}
func (x NumericIndicator) DividedBy(value any) NumericIndicator {
	return x.binary(BinaryOperationDivide, value)
}
func (x NumericIndicator) Min(value any) NumericIndicator { return x.binary(BinaryOperationMin, value) }
func (x NumericIndicator) Max(value any) NumericIndicator { return x.binary(BinaryOperationMax, value) }

func (x NumericIndicator) Abs() NumericIndicator {
	return wrapNumericIndicator(UnaryAbsIndicator(x.Indicator).Indicator)
}
func (x NumericIndicator) Sqrt() NumericIndicator {
	return wrapNumericIndicator(UnarySqrtIndicator(x.Indicator).Indicator)
}
func (x NumericIndicator) Squared() NumericIndicator { return x.MultipliedBy(x) }
func (x NumericIndicator) Pow(exponent any) NumericIndicator {
	value := numericConstant(x.series, exponent)
	return wrapNumericIndicator(UnaryPowIndicator(x.Indicator, value).Indicator)
}
func (x NumericIndicator) SMA(n int) NumericIndicator {
	return wrapNumericIndicator(x.Indicator.SMA(n))
}
func (x NumericIndicator) EMA(n int) NumericIndicator {
	return wrapNumericIndicator(x.Indicator.EMA(n))
}
func (x NumericIndicator) StdDev(n int) NumericIndicator {
	return wrapNumericIndicator(x.Indicator.StandardDeviation(n, Population))
}
func (x NumericIndicator) Highest(n int) NumericIndicator {
	return wrapNumericIndicator(x.Indicator.Highest(n))
}
func (x NumericIndicator) Lowest(n int) NumericIndicator {
	return wrapNumericIndicator(x.Indicator.Lowest(n))
}
func (x NumericIndicator) Previous(n ...int) NumericIndicator {
	distance := 1
	if len(n) > 0 {
		distance = n[0]
	}
	return wrapNumericIndicator(x.Indicator.Previous(distance))
}
func (x NumericIndicator) CrossedOver(value any) Rule {
	return x.Indicator.CrossedUp(numericOperand(x, value))
}
func (x NumericIndicator) CrossedUnder(value any) Rule {
	return x.Indicator.CrossedDown(numericOperand(x, value))
}
func (x NumericIndicator) IsGreaterThan(value any) Rule {
	return x.Indicator.Over(numericOperand(x, value))
}
func (x NumericIndicator) IsLessThan(value any) Rule {
	return x.Indicator.Under(numericOperand(x, value))
}
