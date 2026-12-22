package ta

import (
	"errors"

	"github.com/biuware/ta4go/num"
)

// AmountIndicator 表示行情中的逐根成交额。
type AmountIndicator struct{ Indicator }

func NewAmountIndicator(series *Series) *AmountIndicator { return &AmountIndicator{series.Amount()} }

// NewNumIndicator 使用逐根 K 线转换函数构造数值指标。
func NewNumIndicator(series *Series, action func(Bar) num.Num) (Indicator, error) {
	if series == nil || action == nil {
		return Indicator{}, errors.New("数值指标需要有效行情序列和转换函数")
	}
	value := series.Map(0, func(_ int, bar Bar) num.Num { return action(bar) })
	value.component = ComponentDescriptorTypeOnly("NumIndicator")
	return value, nil
}

// NewFixedNumIndicator 使用固定数值序列覆盖行情长度；不足的位置返回零值。
func NewFixedNumIndicator(series *Series, values ...num.Num) Indicator {
	if series == nil {
		panic("固定数值指标需要有效行情序列")
	}
	copied := append([]num.Num(nil), values...)
	prototype := num.Int(0)
	if series.Len() > 0 {
		prototype = series.Bar(0).Close
	}
	zero := prototype.FromFloat(0)
	result := series.Map(0, func(i int, _ Bar) num.Num {
		if i < len(copied) {
			return copied[i]
		}
		return zero
	})
	encoded := make([]any, len(copied))
	for i, value := range copied {
		encoded[i] = descriptorNumberText(value)
	}
	result = indicatorWithOrderedDescriptor(result, "FixedNumIndicator", []ComponentParameter{{"values", encoded}})
	return result
}

// NewFixedBooleanIndicator 构造按索引返回固定布尔值的序列。
func NewFixedBooleanIndicator(series *Series, values ...bool) Values[bool] {
	if series == nil {
		panic("固定布尔指标需要有效行情序列")
	}
	copied := append([]bool(nil), values...)
	result := series.MapValues(0, func(i int, _ Bar) bool { return i < len(copied) && copied[i] })
	encoded := make([]any, len(copied))
	for i, value := range copied {
		encoded[i] = value
	}
	result.component = NewComponentDescriptorBuilder().WithType("FixedBooleanIndicator").
		WithOrderedParameters([]ComponentParameter{{"values", encoded}}).Build()
	return result
}

func ClosePriceDifferenceIndicator(series *Series) Indicator {
	if series == nil {
		panic("收盘价差值指标需要有效行情序列")
	}
	closePrice := series.Close()
	return indicatorWithOrderedDescriptor(closePrice.Difference(), "ClosePriceDifferenceIndicator", nil, closePrice.serializationChild())
}

func ClosePriceRatioIndicator(series *Series) Indicator {
	if series == nil {
		panic("收盘价比率指标需要有效行情序列")
	}
	result := series.Map(1, func(i int, _ Bar) num.Num {
		previous := series.Bar(max(0, i-1)).Close
		return series.Bar(i).Close.Div(previous)
	})
	result.component = ComponentDescriptorTypeOnly("ClosePriceRatioIndicator")
	return result
}

// UnstableIndicator 将给定预热范围内的值替换为 NaN。
func UnstableIndicator(indicator Indicator, unstableBars int) Indicator {
	if indicator.series == nil || unstableBars < 0 {
		panic("不稳定包装需要有效指标和非负预热长度")
	}
	warm := max(unstableBars, indicator.unstable)
	result := indicator.series.Map(warm, func(i int, _ Bar) num.Num {
		if i < unstableBars {
			return num.NaN()
		}
		return indicator.Value(i)
	})
	return indicatorWithOrderedDescriptor(result, "UnstableIndicator", []ComponentParameter{{"unstableBars", unstableBars}}, indicator.serializationChild())
}

// BandType 指定带宽指标位于中轨上方还是下方。
type BandType uint8

const (
	UpperBand BandType = iota
	LowerBand
)

func BandIndicator(middle, width Indicator, multiplier num.Num, kind BandType) (Indicator, error) {
	if middle.series == nil || middle.series != width.series || kind > LowerBand || multiplier.IsNaN() {
		return Indicator{}, errors.New("带宽指标需要同一行情的有效指标和合法倍数")
	}
	warm := max(middle.unstable, width.unstable)
	value := middle.series.afterWarmup(warm, func(i int) num.Num {
		m, w := middle.Value(i), width.Value(i)
		if m.IsNaN() || w.IsNaN() {
			return num.NaN()
		}
		offset := w.Mul(multiplier)
		if kind == UpperBand {
			return m.Add(offset)
		}
		return m.Sub(offset)
	})
	kindName := "UPPER"
	if kind == LowerBand {
		kindName = "LOWER"
	}
	value = indicatorWithOrderedDescriptor(value, "BandIndicator", []ComponentParameter{
		{"multiplier", descriptorNumberText(multiplier)}, {"bandType", kindName},
	}, middle.serializationChild(), width.serializationChild())
	return value, nil
}

// BooleanTransformIndicator 按判定函数逐根转换数值指标。
func BooleanTransformIndicator(source Indicator, predicate func(num.Num) bool) Values[bool] {
	if source.series == nil || predicate == nil {
		panic("布尔转换需要有效指标和判定函数")
	}
	result := source.series.MapValues(source.unstable, func(i int, _ Bar) bool { return predicate(source.Value(i)) })
	result.component = NewComponentDescriptorBuilder().WithType("BooleanTransformIndicator").
		AddComponent(source.serializationChild()).Build()
	return result
}

// BooleanTransformValues 按判定函数转换任意类型的指标值。
func BooleanTransformValues[T any](source Values[T], predicate func(T) bool) Values[bool] {
	if source.series == nil || predicate == nil {
		panic("布尔转换需要有效指标和判定函数")
	}
	result := source.series.MapValues(source.unstable, func(i int, _ Bar) bool { return predicate(source.Value(i)) })
	result.component = NewComponentDescriptorBuilder().WithType("BooleanTransformIndicator").
		AddComponent(source.serializationChild()).Build()
	return result
}

// CombineIndicator 使用给定二元运算逐根合并两个同源指标。
func CombineIndicator(left, right Indicator, combine func(num.Num, num.Num) num.Num) (Indicator, error) {
	if left.series == nil || left.series != right.series || combine == nil {
		return Indicator{}, errors.New("组合指标需要同一行情的指标和二元运算")
	}
	value := left.combine(right, combine)
	value = indicatorWithOrderedDescriptor(value, "CombineIndicator", nil, left.serializationChild(), right.serializationChild())
	return value, nil
}

// CrossIndicator 检测上轨指标从高于下轨转为低于下轨的交叉。
func CrossIndicator(up, low Indicator) Values[bool] {
	if up.series == nil || low.series == nil {
		panic("交叉指标需要有效指标")
	}
	boundary := max(up.unstable, low.unstable)
	values := up.series.MapValues(boundary+1, func(index int, _ Bar) bool {
		if index <= boundary || !up.Value(index).Less(low.Value(index)) {
			return false
		}
		i := index
		for {
			i--
			if i <= boundary || !up.Value(i).Equal(low.Value(i)) {
				break
			}
		}
		return low.Value(i).Less(up.Value(i))
	})
	values.component = NewComponentDescriptorBuilder().WithType("CrossIndicator").
		AddComponent(up.serializationChild()).AddComponent(low.serializationChild()).Build()
	return values
}

// SumIndicator 对同源指标逐根求和。
func SumIndicator(first Indicator, rest ...Indicator) (Indicator, error) {
	if first.series == nil {
		return Indicator{}, errors.New("求和指标需要有效指标")
	}
	warm := first.unstable
	for _, item := range rest {
		if item.series != first.series {
			return Indicator{}, errors.New("求和指标必须来自同一行情")
		}
		warm = max(warm, item.unstable)
	}
	value := first.series.Map(warm, func(i int, _ Bar) num.Num {
		sum := first.Value(i)
		for _, item := range rest {
			sum = sum.Add(item.Value(i))
		}
		return sum
	})
	components := make([]*ComponentDescriptor, 0, 1+len(rest))
	components = append(components, first.serializationChild())
	for _, item := range rest {
		components = append(components, item.serializationChild())
	}
	return indicatorWithOrderedDescriptor(value, "SumIndicator", nil, components...), nil
}
