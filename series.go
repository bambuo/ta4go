// ta4go 包提供基于十进制数的技术指标和策略回测。
package ta

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/biuware/ta4go/num"
)

// Bar 保存一个周期的开高低收、成交量、成交额和成交笔数。
type Bar struct {
	End                            time.Time
	Period                         time.Duration
	Open, High, Low, Close, Volume num.Num
	Amount                         num.Num
	Trades                         int64
	// Realtime 表示该 K 线来自实时构建器，对应实时行情柱类型。
	Realtime bool
	// 实时 K 线的可选成交侧与流动性分解。
	HasSideData, HasLiquidityData bool
	BuyVolume, SellVolume         num.Num
	BuyAmount, SellAmount         num.Num
	BuyTrades, SellTrades         int64
	MakerVolume, TakerVolume      num.Num
	MakerAmount, TakerAmount      num.Num
	MakerTrades, TakerTrades      int64
}

// IsRealtime 返回该 K 线是否为实时 K 线类型。
func (b Bar) IsRealtime() bool { return b.Realtime }

// Series 持有按结束时间递增排列的不可变快照。
type Series struct{ bars []Bar }

func NewSeries(bars []Bar) (*Series, error) {
	for i := 1; i < len(bars); i++ {
		if !bars[i].End.After(bars[i-1].End) {
			return nil, fmt.Errorf("第 %d 根 K 线的结束时间必须晚于前一根", i)
		}
	}
	return &Series{bars: slices.Clone(bars)}, nil
}

func (s *Series) Len() int { return len(s.bars) }

func (s *Series) Bar(i int) Bar { return s.bars[i] }

// Values 保存与行情索引对应的强类型结果，包括预热期内的值。
type Values[T any] struct {
	series   *Series
	values   []T
	unstable int
	// 部分滚动指标按首次读取位置重新建立累加器，用于从中途开始的独立分析。
	replay func(first int) []T
	// component 保存可用于往返的组件描述符。
	component *ComponentDescriptor
}

func (x Values[T]) Value(i int) T     { return x.values[i] }
func (x Values[T]) UnstableBars() int { return x.unstable }
func (x Values[T]) Series() *Series   { return x.series }
func (x Values[T]) SerializationDescriptor() *ComponentDescriptor {
	return x.component
}
func (x Values[T]) withSerializationDescriptor(descriptor *ComponentDescriptor) Values[T] {
	x.component = descriptor
	return x
}
func (x Values[T]) serializationChild() *ComponentDescriptor {
	if x.component != nil {
		return x.component
	}
	return ComponentDescriptorTypeOnly("UnknownIndicator")
}

// MapValues 按时间顺序计算任意类型的指标，每根 K 线只调用一次计算函数。
func (s *Series) MapValues[T any](unstable int, f func(int, Bar) T) Values[T] {
	if unstable < 0 {
		panic("预热长度不能为负")
	}
	values := make([]T, s.Len())
	for i, b := range s.bars {
		values[i] = f(i, b)
	}
	return Values[T]{series: s, values: values, unstable: unstable}
}

// Indicator 为十进制结果提供数值运算和交易规则。
type Indicator struct {
	Values[num.Num]
	// source 记录对数收益率直接派生的价格指标，供预测指标推断价格来源。
	source    *Indicator
	component *ComponentDescriptor
}

// WithSerializationDescriptor 为指标附加可往返的描述符元数据。
func (x Indicator) WithSerializationDescriptor(descriptor *ComponentDescriptor) Indicator {
	x.component = descriptor
	return x
}

// SerializationDescriptor 返回指标的描述符副本，无法识别时返回 nil。
func (x Indicator) SerializationDescriptor() *ComponentDescriptor { return x.component }

func (x Indicator) serializationChild() *ComponentDescriptor {
	if x.component != nil {
		return x.component
	}
	return ComponentDescriptorTypeOnly("UnknownIndicator")
}

func indicatorWithDescriptor(result, source Indicator, typeName string, parameters map[string]any) Indicator {
	builder := NewComponentDescriptorBuilder().WithType(typeName).WithParameters(parameters)
	builder.AddComponent(source.serializationChild())
	result.component = builder.Build()
	return result
}

func indicatorWithOrderedDescriptor(result Indicator, typeName string, parameters []ComponentParameter, components ...*ComponentDescriptor) Indicator {
	builder := NewComponentDescriptorBuilder().WithType(typeName)
	if len(parameters) > 0 {
		builder.WithOrderedParameters(parameters)
	}
	for _, component := range components {
		builder.AddComponent(component)
	}
	result.component = builder.Build()
	return result
}

func descriptorNumberText(value num.Num) string {
	if value.IsNaN() || math.IsInf(value.Float64(), 0) {
		return value.String()
	}
	return namedNormalizeFiniteNumber(value.String(), "数值参数")
}

func (s *Series) Map(unstable int, f func(int, Bar) num.Num) Indicator {
	return Indicator{Values: s.MapValues(unstable, f)}
}

func (s *Series) Constant(v num.Num) Indicator {
	return s.Map(0, func(int, Bar) num.Num { return v }).WithSerializationDescriptor(
		NewComponentDescriptorBuilder().WithType("ConstantIndicator").WithOrderedParameters([]ComponentParameter{{"value", descriptorNumberText(v)}}).Build())
}

func (s *Series) Open() Indicator {
	return s.Map(0, func(_ int, b Bar) num.Num { return b.Open }).WithSerializationDescriptor(ComponentDescriptorTypeOnly("OpenPriceIndicator"))
}

func (s *Series) High() Indicator {
	return s.Map(0, func(_ int, b Bar) num.Num { return b.High }).WithSerializationDescriptor(ComponentDescriptorTypeOnly("HighPriceIndicator"))
}

func (s *Series) Low() Indicator {
	return s.Map(0, func(_ int, b Bar) num.Num { return b.Low }).WithSerializationDescriptor(ComponentDescriptorTypeOnly("LowPriceIndicator"))
}

func (s *Series) Close() Indicator {
	return s.Map(0, func(_ int, b Bar) num.Num { return b.Close }).WithSerializationDescriptor(ComponentDescriptorTypeOnly("ClosePriceIndicator"))
}

func (s *Series) Volume() Indicator {
	return s.Map(0, func(_ int, b Bar) num.Num { return b.Volume }).WithSerializationDescriptor(
		NewComponentDescriptorBuilder().WithType("VolumeIndicator").WithOrderedParameters([]ComponentParameter{{"barCount", 1}}).Build())
}

// Amount 返回逐根成交额指标。
func (s *Series) Amount() Indicator {
	return s.Map(0, func(_ int, b Bar) num.Num { return b.Amount }).WithSerializationDescriptor(ComponentDescriptorTypeOnly("AmountIndicator"))
}

// TradeCount 返回逐根成交笔数指标。
func (s *Series) TradeCount() Values[int64] {
	return s.MapValues(0, func(_ int, b Bar) int64 { return b.Trades })
}

func (s *Series) TypicalPrice() Indicator {
	result := s.Map(0, func(_ int, b Bar) num.Num { return b.High.Add(b.Low).Add(b.Close).Div(num.Int(3)) })
	return indicatorWithOrderedDescriptor(result, "TypicalPriceIndicator", nil)
}
