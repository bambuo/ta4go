package ta

import (
	"slices"
)

// ElliottSwingIndicator 将已确认的高点和低点合并为交替的 Elliott 摆动快照。
// 每个索引只读取当时已经确认的拐点，返回的切片均为独立副本。
type ElliottSwingIndicator struct {
	series       *Series
	swingHigh    *SwingIndicator
	swingLow     *SwingIndicator
	degree       ElliottDegree
	snapshots    [][]ElliottSwing
	unstableBars int
}

// NewElliottSwingIndicator 使用相同的前置、后置和允许相等根数构建分形摆动。
func NewElliottSwingIndicator(s *Series, window int, degree ElliottDegree) *ElliottSwingIndicator {
	return NewElliottSwingIndicatorWindow(s, window, window, degree)
}

// NewElliottSwingIndicatorWindow 使用指定的前后分形窗口构建摆动。
func NewElliottSwingIndicatorWindow(s *Series, lookback, lookforward int, degree ElliottDegree) *ElliottSwingIndicator {
	if lookback < 1 || lookforward < 1 {
		panic("Elliott 摆动窗口长度必须为正")
	}
	return NewElliottSwingIndicatorWithAllowedEqual(s, lookback, lookforward, min(lookback, lookforward), degree)
}

// NewElliottSwingIndicatorWithAllowedEqual 使用指定的前后分形窗口和平台上允许的相等根数构建摆动。
func NewElliottSwingIndicatorWithAllowedEqual(s *Series, lookback, lookforward, allowedEqual int, degree ElliottDegree) *ElliottSwingIndicator {
	if s == nil {
		panic("Elliott 摆动需要行情序列")
	}
	if lookback < 1 || lookforward < 1 {
		panic("Elliott 摆动窗口长度必须为正")
	}
	if allowedEqual < 0 {
		panic("Elliott 摆动允许相等根数不能为负")
	}
	return newElliottSwingIndicator(s,
		s.High().FractalHigh(lookback, lookforward, allowedEqual),
		s.Low().FractalLow(lookback, lookforward, allowedEqual), degree)
}

// NewElliottSwingIndicatorFromIndicator 使用单一数值来源同时识别高点和低点。
func NewElliottSwingIndicatorFromIndicator(price Indicator, window int, degree ElliottDegree) *ElliottSwingIndicator {
	return NewElliottSwingIndicatorFromIndicatorWindow(price, window, window, degree)
}

// NewElliottSwingIndicatorFromIndicatorWindow 使用指定的前后分形窗口识别单一来源上的摆动。
func NewElliottSwingIndicatorFromIndicatorWindow(price Indicator, lookback, lookforward int, degree ElliottDegree) *ElliottSwingIndicator {
	if lookback < 1 || lookforward < 1 {
		panic("Elliott 摆动窗口长度必须为正")
	}
	return NewElliottSwingIndicatorFromIndicatorWithAllowedEqual(price, lookback, lookforward, min(lookback, lookforward), degree)
}

// NewElliottSwingIndicatorFromIndicatorWithAllowedEqual 在单一数值来源上按平台规则识别摆动。
func NewElliottSwingIndicatorFromIndicatorWithAllowedEqual(price Indicator, lookback, lookforward, allowedEqual int, degree ElliottDegree) *ElliottSwingIndicator {
	if price.series == nil {
		panic("Elliott 摆动需要有效的数值来源")
	}
	if lookback < 1 || lookforward < 1 {
		panic("Elliott 摆动窗口长度必须为正")
	}
	if allowedEqual < 0 {
		panic("Elliott 摆动允许相等根数不能为负")
	}
	return newElliottSwingIndicator(price.series,
		price.FractalHigh(lookback, lookforward, allowedEqual),
		price.FractalLow(lookback, lookforward, allowedEqual), degree)
}

// NewElliottSwingIndicatorFromPair 将既有高低点摆动对适配为 Elliott 摆动。
func NewElliottSwingIndicatorFromPair(pair SwingPair, degree ElliottDegree) *ElliottSwingIndicator {
	if pair.Highs == nil || pair.Lows == nil {
		panic("Elliott 摆动需要完整的高点和低点来源")
	}
	if pair.Highs.series == nil || pair.Lows.series != pair.Highs.series {
		panic("Elliott 摆动的高点和低点必须来自同一行情")
	}
	return newElliottSwingIndicator(pair.Highs.series, pair.Highs, pair.Lows, degree)
}

// NewZigZagElliottSwingIndicator 将 ZigZag 已确认的高低点转换为 Elliott 摆动。
func NewZigZagElliottSwingIndicator(z *ZigZagIndicator, degree ElliottDegree) *ElliottSwingIndicator {
	if z == nil {
		panic("Elliott 摆动需要 ZigZag 指标")
	}
	return NewElliottSwingIndicatorFromPair(z.Swings(), degree)
}

// NewPrecomputedElliottSwingIndicator 为外部模型或测试提供逐根 Elliott 摆动快照。
func NewPrecomputedElliottSwingIndicator(s *Series, unstable int, degree ElliottDegree, snapshots [][]ElliottSwing) *ElliottSwingIndicator {
	if s == nil || unstable < 0 || len(snapshots) != s.Len() {
		panic("预计算 Elliott 摆动需要有效行情、非负预热长度及等长快照")
	}
	degree.validate()
	x := &ElliottSwingIndicator{series: s, degree: degree, snapshots: make([][]ElliottSwing, len(snapshots)), unstableBars: unstable}
	for i, snapshot := range snapshots {
		x.snapshots[i] = cloneElliottSwings(snapshot)
	}
	return x
}

func newElliottSwingIndicator(s *Series, swingHigh, swingLow *SwingIndicator, degree ElliottDegree) *ElliottSwingIndicator {
	if s == nil {
		panic("Elliott 摆动需要行情序列")
	}
	if swingHigh == nil || swingLow == nil || swingHigh.series != s || swingLow.series != s {
		panic("Elliott 摆动的高点和低点必须属于同一行情")
	}
	degree.validate()
	x := &ElliottSwingIndicator{
		series: s, swingHigh: swingHigh, swingLow: swingLow, degree: degree,
		snapshots: make([][]ElliottSwing, s.Len()), unstableBars: max(swingHigh.unstable, swingLow.unstable),
	}
	for i := range s.Len() {
		pivots := mergeSwingPivots(swingHigh, swingLow, i)
		if len(pivots) < 2 {
			x.snapshots[i] = []ElliottSwing{}
			continue
		}
		x.snapshots[i] = make([]ElliottSwing, len(pivots)-1)
		for j := range len(pivots) - 1 {
			from, to := pivots[j], pivots[j+1]
			x.snapshots[i][j] = ElliottSwing{
				FromIndex: from.Index, ToIndex: to.Index,
				FromPrice: from.Price, ToPrice: to.Price, Degree: degree,
			}
		}
	}
	return x
}

func cloneElliottSwings(swings []ElliottSwing) []ElliottSwing {
	if len(swings) == 0 {
		return []ElliottSwing{}
	}
	return slices.Clone(swings)
}

// Value 返回截至 index 的完整 Elliott 摆动快照。越界索引返回空切片。
func (x *ElliottSwingIndicator) Value(index int) []ElliottSwing {
	if x == nil || index < 0 || index >= len(x.snapshots) {
		return []ElliottSwing{}
	}
	return cloneElliottSwings(x.snapshots[index])
}

// UnstableBars 返回构成摆动前必须等待的最小预热根数。
func (x *ElliottSwingIndicator) UnstableBars() int {
	if x == nil {
		return 0
	}
	return x.unstableBars
}

func (x *ElliottSwingIndicator) SerializationDescriptor() *ComponentDescriptor {
	builder := NewComponentDescriptorBuilder().WithType("ElliottSwingIndicator").
		WithOrderedParameters([]ComponentParameter{{"degree", x.degree.String()}})
	if x.swingHigh != nil {
		builder.AddComponent(x.swingHigh.serializationChild())
	}
	if x.swingLow != nil {
		builder.AddComponent(x.swingLow.serializationChild())
	}
	return builder.Build()
}

// PivotIndexes 返回截至 index 的交替枢轴索引。
func (x *ElliottSwingIndicator) PivotIndexes(index int) []int {
	if x == nil || x.series == nil || index < 0 || index >= x.series.Len() {
		return []int{}
	}
	if x.swingHigh != nil && x.swingLow != nil {
		pivots := mergeSwingPivots(x.swingHigh, x.swingLow, index)
		indexes := make([]int, len(pivots))
		for i, pivot := range pivots {
			indexes[i] = pivot.Index
		}
		return indexes
	}
	snapshot := x.snapshots[index]
	if len(snapshot) == 0 {
		return []int{}
	}
	indexes := make([]int, 0, len(snapshot)+1)
	for i, swing := range snapshot {
		if i == 0 {
			indexes = append(indexes, swing.FromIndex)
		}
		if len(indexes) == 0 || indexes[len(indexes)-1] != swing.ToIndex {
			indexes = append(indexes, swing.ToIndex)
		}
	}
	return indexes
}

// Degree 返回摆动使用的 Elliott 级别元数据。
func (x *ElliottSwingIndicator) Degree() ElliottDegree { return x.degree }

// SwingHighIndicator 返回高点的底层确认指标。
func (x *ElliottSwingIndicator) SwingHighIndicator() *SwingIndicator { return x.swingHigh }

// SwingLowIndicator 返回低点的底层确认指标。
func (x *ElliottSwingIndicator) SwingLowIndicator() *SwingIndicator { return x.swingLow }

// Copy 返回独立的指标副本，二者共享不可变的行情与底层摆动数据。
func (x *ElliottSwingIndicator) Copy() *ElliottSwingIndicator {
	if x == nil {
		return nil
	}
	copyIndicator := &ElliottSwingIndicator{
		series: x.series, swingHigh: x.swingHigh, swingLow: x.swingLow, degree: x.degree,
		snapshots: make([][]ElliottSwing, len(x.snapshots)), unstableBars: x.unstableBars,
	}
	for i, snapshot := range x.snapshots {
		copyIndicator.snapshots[i] = cloneElliottSwings(snapshot)
	}
	return copyIndicator
}
