package ta

import (
	"math"

	"github.com/biuware/ta4go/num"
)

// ProminenceConfig 控制突显摆动点的确认窗口与最低幅度。
type ProminenceConfig struct {
	LookbackBars, ConfirmationBars, AllowedEqualBars, ATRPeriod int
	MinATRProminence                                            float64
}

func DefaultProminenceConfig() ProminenceConfig {
	return ProminenceConfig{LookbackBars: 20, ConfirmationBars: 3, ATRPeriod: 14, MinATRProminence: 1}
}

func (c ProminenceConfig) validate() {
	if c.LookbackBars < 1 || c.ConfirmationBars < 1 || c.AllowedEqualBars < 0 || c.ATRPeriod < 1 ||
		math.IsNaN(c.MinATRProminence) || math.IsInf(c.MinATRProminence, 0) || c.MinATRProminence < 0 {
		panic("突显配置需要正的窗口和 ATR 周期、非负的相等根数及有限的非负幅度")
	}
}

// SwingPoint 保存已确认拐点，或尚未确认但已经超过上一个拐点的候选极值。
type SwingPoint struct {
	PivotIndex, ConfirmationIndex int
	Price                         num.Num
	High                          bool
	Provisional                   bool
}

// SwingConfirmation 区分已确认拐点与形成中的候选拐点。
type SwingConfirmation uint8

const (
	SwingConfirmed SwingConfirmation = iota
	SwingProvisional
)

func (p SwingPoint) Confirmation() SwingConfirmation {
	if p.Provisional {
		return SwingProvisional
	}
	return SwingConfirmed
}

type swingNode struct {
	pivot, confirmation int
	price               num.Num
	parent              *swingNode
}

// SwingIndicator 保存截至每根 K 线可见的最近确认拐点。形成中的拐点不会写入数值。
type SwingIndicator struct {
	series    *Series
	price     Indicator
	values    []num.Num
	heads     []*swingNode
	unstable  int
	high      bool
	component *ComponentDescriptor
}

func (x *SwingIndicator) Value(i int) num.Num       { return x.values[i] }
func (x *SwingIndicator) UnstableBars() int         { return x.unstable }
func (x *SwingIndicator) PriceIndicator() Indicator { return x.price }
func (x *SwingIndicator) Indicator() Indicator {
	result := Indicator{series: x.series, values: x.values, unstable: x.unstable}
	if x.component != nil {
		result.component = x.component
	}
	return result
}
func (x *SwingIndicator) serializationChild() *ComponentDescriptor {
	if x.component != nil {
		return x.component
	}
	return ComponentDescriptorTypeOnly("UnknownIndicator")
}

func (x *SwingIndicator) latest(i int) *swingNode {
	if i < 0 || i >= len(x.heads) {
		return nil
	}
	return x.heads[i]
}

// LatestSwingIndex 返回截至该索引最近确认的拐点位置，尚未确认时为负一。
func (x *SwingIndicator) LatestSwingIndex(i int) int {
	if n := x.latest(i); n != nil {
		return n.pivot
	}
	return -1
}

func (x *SwingIndicator) LatestSwingConfirmationIndex(i int) int {
	if n := x.latest(i); n != nil {
		return n.confirmation
	}
	return -1
}

func (x *SwingIndicator) LatestSwingHighIndex(i int) int {
	if x.high {
		return x.LatestSwingIndex(i)
	}
	return -1
}

func (x *SwingIndicator) LatestSwingLowIndex(i int) int {
	if !x.high {
		return x.LatestSwingIndex(i)
	}
	return -1
}

func (x *SwingIndicator) latestPrice(node *swingNode) num.Num {
	if node == nil {
		return num.NaN()
	}
	return node.price
}

func (x *SwingIndicator) indexes(node *swingNode, from int, descending bool) []int {
	var out []int
	for n := node; n != nil; n = n.parent {
		if n.pivot >= from {
			out = append(out, n.pivot)
		}
	}
	if !descending {
		for a, b := 0, len(out)-1; a < b; a, b = a+1, b-1 {
			out[a], out[b] = out[b], out[a]
		}
	}
	return out
}

func (x *SwingIndicator) SwingPointIndexesUpTo(i int) []int {
	return x.indexes(x.latest(i), math.MinInt, false)
}

func (x *SwingIndicator) SwingPointIndexesBetween(from, i int) []int {
	if i < 0 || i >= len(x.heads) || from > i {
		return nil
	}
	return x.indexes(x.latest(i), from, false)
}

func (x *SwingIndicator) SwingPointIndexes() []int {
	if len(x.heads) == 0 {
		return nil
	}
	return x.indexes(x.latest(len(x.heads)-1), math.MinInt, false)
}

func (x *SwingIndicator) SwingPointsUpTo(i int) []SwingPoint {
	var out []SwingPoint
	for n := x.latest(i); n != nil; n = n.parent {
		out = append(out, SwingPoint{PivotIndex: n.pivot, ConfirmationIndex: n.confirmation, Price: x.latestPrice(n), High: x.high})
	}
	for a, b := 0, len(out)-1; a < b; a, b = a+1, b-1 {
		out[a], out[b] = out[b], out[a]
	}
	return out
}

// Marker 按逐根查询语义：只有截至当前根已经确认，且拐点就在当前根的摆动点才显示价格。
// 分形与突显指标需要后续行情确认，因此历史拐点位置通常返回 NaN。
func (x *SwingIndicator) Marker() Indicator {
	if x == nil || x.series == nil {
		panic("摆动点标记缺少指标")
	}
	return x.series.Map(0, func(i int, _ Bar) num.Num {
		if head := x.latest(i); head != nil && head.pivot == i {
			return x.latestPrice(head)
		}
		return num.NaN()
	})
}

func finiteNumber(v num.Num) bool { return finiteScore(v) }

// buildSwing 逐根记录检测结果。检测为空时撤回旧拐点；较新的拐点覆盖旧拐点，同一位置只确认一次。
func buildSwing(price Indicator, high bool, unstable int, purge bool, detect func(int) int) *SwingIndicator {
	x := &SwingIndicator{series: price.series, price: price, values: make([]num.Num, price.series.Len()), heads: make([]*swingNode, price.series.Len()), unstable: unstable, high: high}
	var head *swingNode
	for i := range x.values {
		candidate := detect(i)
		if candidate < 0 {
			if purge {
				head = nil
			}
		} else if candidate <= i && candidate >= 0 {
			for head != nil && head.pivot > candidate {
				head = head.parent
			}
			if head == nil || candidate > head.pivot {
				head = &swingNode{pivot: candidate, confirmation: i, price: price.Value(candidate), parent: head}
			}
		}
		x.heads[i] = head
		x.values[i] = num.NaN()
		if head != nil {
			v := price.Value(head.pivot)
			if finiteNumber(v) {
				x.values[i] = v
			}
		}
	}
	return x
}

func candidatePlateau(price Indicator, candidate, maxAvailable, allowed int) bool {
	value := price.Value(candidate)
	if !finiteNumber(value) {
		return false
	}
	start, equals := candidate, 0
	for start > 0 {
		prev := price.Value(start - 1)
		if !finiteNumber(prev) {
			return false
		}
		if !prev.Equal(value) {
			break
		}
		equals++
		if equals > allowed {
			return false
		}
		start--
	}
	end := candidate
	for end < maxAvailable {
		next := price.Value(end + 1)
		if !finiteNumber(next) {
			return false
		}
		if !next.Equal(value) {
			break
		}
		equals++
		if equals > allowed {
			return false
		}
		end++
	}
	length := end - start + 1
	return candidate == start+(length-1)/2 && length-1 <= allowed
}

// confirmedFractal 检查严格优势。允许相等根数时，平台只能由其中位位置代表。
func confirmedFractal(price Indicator, candidate, preceding, following, maxAvailable, allowed int, high bool) bool {
	if candidate < 0 || candidate > maxAvailable || candidate > price.series.Len()-1 || !candidatePlateau(price, candidate, maxAvailable, allowed) || !finiteNumber(price.Value(candidate)) {
		return false
	}
	candidateValue := price.Value(candidate)
	start, end := candidate, candidate
	// 平台边界已经由 candidatePlateau 检查，只需向外确认严格优势的根。
	for start > 0 && start-1 >= 0 && finiteNumber(price.Value(start-1)) && price.Value(start-1).Equal(candidateValue) {
		start--
	}
	for end < maxAvailable && finiteNumber(price.Value(end+1)) && price.Value(end+1).Equal(candidateValue) {
		end++
	}
	if start-preceding < 0 || maxAvailable-end < following {
		return false
	}
	for i := start - preceding; i < start; i++ {
		v := price.Value(i)
		if !finiteNumber(v) || (high && !v.Less(candidateValue)) || (!high && !candidateValue.Less(v)) {
			return false
		}
	}
	for i := end + 1; i <= end+following; i++ {
		v := price.Value(i)
		if !finiteNumber(v) || (high && !v.Less(candidateValue)) || (!high && !candidateValue.Less(v)) {
			return false
		}
	}
	return true
}

func latestFractal(price Indicator, maxAvailable, preceding, following, allowed int, high bool) int {
	if preceding < 0 || following < 0 || allowed < 0 || maxAvailable < preceding || maxAvailable >= price.series.Len() {
		return -1
	}
	for candidate := maxAvailable; candidate >= preceding; candidate-- {
		if confirmedFractal(price, candidate, preceding, following, maxAvailable, allowed, high) {
			return candidate
		}
	}
	return -1
}

func (x Indicator) fractalSwing(preceding, following, allowed int, high bool) *SwingIndicator {
	if preceding < 1 || following < 0 || allowed < 0 {
		panic("分形窗口需要正的前置根数，以及非负的后置和相等根数")
	}
	follow := max(1, following)
	return buildSwing(x, high, x.unstable+preceding+follow, true, func(i int) int {
		return latestFractal(x, i, preceding, follow, allowed, high)
	})
}

// FractalHigh 返回最近确认的摆动高点。前置根数必须为正，后置与允许相等根数不能为负。
// 后置根数为零时仍至少观察一根后续行情。
func (x Indicator) FractalHigh(preceding, following, allowedEqual int) *SwingIndicator {
	result := x.fractalSwing(preceding, following, allowedEqual, true)
	result.component = NewComponentDescriptorBuilder().WithType("RecentFractalSwingHighIndicator").WithOrderedParameters([]ComponentParameter{
		{"precedingLowerBars", preceding}, {"followingLowerBars", following}, {"allowedEqualBars", allowedEqual},
	}).AddComponent(x.serializationChild()).Build()
	return result
}

func (x Indicator) FractalLow(preceding, following, allowedEqual int) *SwingIndicator {
	result := x.fractalSwing(preceding, following, allowedEqual, false)
	result.component = NewComponentDescriptorBuilder().WithType("RecentFractalSwingLowIndicator").WithOrderedParameters([]ComponentParameter{
		{"precedingHigherBars", preceding}, {"followingHigherBars", following}, {"allowedEqualBars", allowedEqual},
	}).AddComponent(x.serializationChild()).Build()
	return result
}

func (s *Series) FractalSwings(preceding, following, allowedEqual int) SwingPair {
	return SwingPair{Highs: s.High().FractalHigh(preceding, following, allowedEqual), Lows: s.Low().FractalLow(preceding, following, allowedEqual), Kind: SwingMethodFractal}
}

// FractalHighConfirmation 在每个确认位置报告严格分形高点。平台由允许相等根数的摆动指标处理。
func (x Indicator) FractalHighConfirmation(preceding, following int) Values[bool] {
	if preceding < 1 || following < 1 {
		panic("分形确认窗口的前后根数必须为正")
	}
	values := x.series.MapValues(x.unstable+preceding+following, func(i int, _ Bar) bool {
		candidate := i - following
		if candidate < preceding {
			return false
		}
		candidateValue := x.Value(candidate)
		if !finiteNumber(candidateValue) {
			return false
		}
		for j := candidate - preceding; j < candidate; j++ {
			v := x.Value(j)
			if !finiteNumber(v) || !v.Less(candidateValue) {
				return false
			}
		}
		for j := candidate + 1; j <= i; j++ {
			v := x.Value(j)
			if !finiteNumber(v) || !v.Less(candidateValue) {
				return false
			}
		}
		return true
	})
	values.component = NewComponentDescriptorBuilder().WithType("FractalHighIndicator").WithOrderedParameters([]ComponentParameter{
		{"precedingBars", preceding}, {"followingBars", following},
	}).AddComponent(x.serializationChild()).Build()
	return values
}

func (x Indicator) FractalLowConfirmation(preceding, following int) Values[bool] {
	if preceding < 1 || following < 1 {
		panic("分形确认窗口的前后根数必须为正")
	}
	values := x.series.MapValues(x.unstable+preceding+following, func(i int, _ Bar) bool {
		candidate := i - following
		if candidate < preceding {
			return false
		}
		candidateValue := x.Value(candidate)
		if !finiteNumber(candidateValue) {
			return false
		}
		for j := candidate - preceding; j < candidate; j++ {
			v := x.Value(j)
			if !finiteNumber(v) || !candidateValue.Less(v) {
				return false
			}
		}
		for j := candidate + 1; j <= i; j++ {
			v := x.Value(j)
			if !finiteNumber(v) || !candidateValue.Less(v) {
				return false
			}
		}
		return true
	})
	values.component = NewComponentDescriptorBuilder().WithType("FractalLowIndicator").WithOrderedParameters([]ComponentParameter{
		{"precedingBars", preceding}, {"followingBars", following},
	}).AddComponent(x.serializationChild()).Build()
	return values
}

func prominenceBase(price Indicator, candidate, boundary, step int, high bool) (num.Num, bool) {
	candidateValue := price.Value(candidate)
	var base num.Num
	has := false
	for i := candidate + step; step < 0 && i >= boundary || step > 0 && i <= boundary; i += step {
		v := price.Value(i)
		if !finiteNumber(v) {
			return num.NaN(), false
		}
		if high && candidateValue.Less(v) || !high && v.Less(candidateValue) {
			break
		}
		if !has || high && v.Less(base) || !high && base.Less(v) {
			base, has = v, true
		}
	}
	return base, has
}

func requiredProminence(price, minimum Indicator, config ProminenceConfig, high bool, candidate, index int) bool {
	begin := 0
	leftStart := max(begin, candidate-config.LookbackBars)
	rightEnd := min(index, candidate+config.LookbackBars)
	if leftStart >= candidate || rightEnd <= candidate {
		return false
	}
	candidateValue := price.Value(candidate)
	threshold := minimum.Value(candidate)
	if !finiteNumber(candidateValue) || !finiteNumber(threshold) || threshold.Less(threshold.FromFloat(0)) {
		return false
	}
	left, okLeft := prominenceBase(price, candidate, leftStart, -1, high)
	right, okRight := prominenceBase(price, candidate, rightEnd, 1, high)
	if !okLeft || !okRight || !finiteNumber(left) || !finiteNumber(right) {
		return false
	}
	contour := left
	if high && contour.Less(right) || !high && right.Less(contour) {
		contour = right
	}
	prominence := candidateValue.Sub(contour)
	if !high {
		prominence = contour.Sub(candidateValue)
	}
	return finiteNumber(prominence) && atMost(threshold, prominence)
}

func (x Indicator) prominenceSwing(minimum Indicator, config ProminenceConfig, high bool) *SwingIndicator {
	config.validate()
	if minimum.series != x.series {
		panic("突显阈值必须来自相同行情")
	}
	unstable := max(x.unstable+1, minimum.unstable) + config.ConfirmationBars
	return buildSwing(x, high, unstable, true, func(i int) int {
		for candidate := i - config.ConfirmationBars; candidate > 0; candidate-- {
			if confirmedFractal(x, candidate, 1, config.ConfirmationBars, i, config.AllowedEqualBars, high) &&
				requiredProminence(x, minimum, config, high, candidate, i) {
				return candidate
			}
		}
		return -1
	})
}

// ProminenceHigh 返回最近确认的突显高点。minimum 为候选位置上的价格幅度阈值。
func (x Indicator) ProminenceHigh(minimum Indicator, config ProminenceConfig) *SwingIndicator {
	result := x.prominenceSwing(minimum, config, true)
	result.component = prominenceSwingDescriptor("RecentProminenceSwingHighIndicator", minimum, x, config)
	return result
}

func (x Indicator) ProminenceLow(minimum Indicator, config ProminenceConfig) *SwingIndicator {
	result := x.prominenceSwing(minimum, config, false)
	result.component = prominenceSwingDescriptor("RecentProminenceSwingLowIndicator", minimum, x, config)
	return result
}

func prominenceSwingDescriptor(typeName string, minimum, price Indicator, config ProminenceConfig) *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType(typeName).WithOrderedParameters([]ComponentParameter{
		{"lookbackBars", config.LookbackBars}, {"confirmationBars", config.ConfirmationBars},
		{"allowedEqualBars", config.AllowedEqualBars}, {"atrPeriod", config.ATRPeriod},
		{"minAtrProminence", descriptorNumberText(price.series.Bar(0).Close.FromFloat(config.MinATRProminence))},
	}).AddComponent(minimum.serializationChild()).AddComponent(price.serializationChild()).Build()
}

// ProminenceSwings 使用默认 ATR 幅度阈值创建高点和低点。
func (s *Series) ProminenceSwings(config ProminenceConfig) SwingPair {
	config.validate()
	atr := s.ATR(config.ATRPeriod)
	threshold := OfNumericIndicator(atr).MultipliedBy(config.MinATRProminence).Indicator
	return SwingPair{Highs: s.High().ProminenceHigh(threshold, config), Lows: s.Low().ProminenceLow(threshold, config), Kind: SwingMethodProminence}
}

// SwingPair 同时持有高低点，形成中的候选点按严格超过最后一个已确认拐点判定。
type SwingPair struct {
	Highs, Lows *SwingIndicator
	Kind        SwingMethod
}

// SwingMethod 标识近期摆动点对的检测方法。
type SwingMethod uint8

const (
	SwingMethodCustom SwingMethod = iota
	SwingMethodFractal
	SwingMethodZigZag
	SwingMethodAdaptiveZigZag
	SwingMethodSlopeChange
	SwingMethodProminence
	SwingMethodConsensus
)

func (p SwingPair) Method() SwingMethod { return p.Kind }

func (p SwingPair) confirmedPoint(indicator *SwingIndicator, high bool, index int) (SwingPoint, bool) {
	pivot := indicator.LatestSwingIndex(index)
	if pivot < 0 {
		return SwingPoint{}, false
	}
	price := indicator.latestPrice(indicator.latest(index))
	if !finiteNumber(price) {
		return SwingPoint{}, false
	}
	confirmation := indicator.LatestSwingConfirmationIndex(index)
	if confirmation < pivot {
		confirmation = index
	}
	return SwingPoint{PivotIndex: pivot, ConfirmationIndex: confirmation, Price: price, High: high}, true
}

func laterSwingPoint(a SwingPoint, aOK bool, b SwingPoint, bOK bool) (SwingPoint, bool) {
	if !aOK {
		return b, bOK
	}
	if !bOK {
		return a, true
	}
	if a.PivotIndex != b.PivotIndex {
		if a.PivotIndex > b.PivotIndex {
			return a, true
		}
		return b, true
	}
	if a.ConfirmationIndex != b.ConfirmationIndex {
		if a.ConfirmationIndex > b.ConfirmationIndex {
			return a, true
		}
		return b, true
	}
	return SwingPoint{}, false
}

// FormingPoint 返回从上个确认拐点之后开始、严格越过它的候选极值。
func (p SwingPair) FormingPoint(index int) (SwingPoint, bool) {
	if p.Highs == nil || p.Lows == nil || p.Highs.series != p.Lows.series {
		panic("摆动点对需要来自同一行情的确认高点与低点")
	}
	if index < 0 || index >= p.Highs.series.Len() {
		return SwingPoint{}, false
	}
	high, okHigh := p.confirmedPoint(p.Highs, true, index)
	low, okLow := p.confirmedPoint(p.Lows, false, index)
	last, ok := laterSwingPoint(high, okHigh, low, okLow)
	if !ok || last.PivotIndex >= index {
		return SwingPoint{}, false
	}
	formingHigh := !last.High
	price := p.Lows.price
	if formingHigh {
		price = p.Highs.price
	}
	extremeIndex, has := -1, false
	var extreme num.Num
	for current := last.PivotIndex + 1; current <= index; current++ {
		v := price.Value(current)
		if !finiteNumber(v) {
			continue
		}
		if !has || formingHigh && extreme.Less(v) || !formingHigh && v.Less(extreme) {
			extremeIndex, extreme, has = current, v, true
		}
	}
	if extremeIndex < 0 || formingHigh && !last.Price.Less(extreme) || !formingHigh && !extreme.Less(last.Price) {
		return SwingPoint{}, false
	}
	return SwingPoint{PivotIndex: extremeIndex, ConfirmationIndex: -1, Price: extreme, High: formingHigh, Provisional: true}, true
}

func (p SwingPair) LatestHigh(index int) (SwingPoint, bool) {
	if point, ok := p.FormingPoint(index); ok && point.High {
		return point, true
	}
	return p.confirmedPoint(p.Highs, true, index)
}

func (p SwingPair) LatestLow(index int) (SwingPoint, bool) {
	if point, ok := p.FormingPoint(index); ok && !point.High {
		return point, true
	}
	return p.confirmedPoint(p.Lows, false, index)
}
