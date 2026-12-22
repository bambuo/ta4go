package ta

import "github.com/biuware/ta4go/num"

// ZigZagTrend 是 ZigZag 状态机当前追踪的方向。
type ZigZagTrend uint8

const (
	ZigZagUp ZigZagTrend = iota
	ZigZagDown
	ZigZagUndefined
)

// ZigZagState 是不可变的逐根状态。尚未产生的价格和反转阈值为 NaN。
type ZigZagState struct {
	LastHighIndex             int
	LastHighPrice             num.Num
	LastLowIndex              int
	LastLowPrice              num.Num
	Trend                     ZigZagTrend
	LastExtremeIndex          int
	LastExtremePrice          num.Num
	LastExtremeReversalAmount num.Num
	InitialHighIndex          int
	InitialHighPrice          num.Num
	InitialHighReversalAmount num.Num
	InitialLowIndex           int
	InitialLowPrice           num.Num
	InitialLowReversalAmount  num.Num
}

// ZigZagIndicator 逐根计算 ZigZag 状态。高点和低点可独立于确认价格来源。
type ZigZagIndicator struct {
	series                            *Series
	high, low, confirmation, reversal Indicator
	values                            []ZigZagState
	unstable                          int
	swings                            SwingPair
}

func (z *ZigZagIndicator) Value(i int) ZigZagState { return z.values[i] }
func (z *ZigZagIndicator) UnstableBars() int       { return z.unstable }

// SerializationDescriptor 返回 ZigZag 状态指标的规范描述符。
func (z *ZigZagIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("ZigZagStateIndicator").
		AddComponent(z.high.serializationChild()).AddComponent(z.low.serializationChild()).
		AddComponent(z.confirmation.serializationChild()).AddComponent(z.reversal.serializationChild()).Build()
}

func (z *ZigZagIndicator) requireSameSeries(others ...Indicator) {
	for _, other := range others {
		if other.series != z.series || other.series == nil {
			panic("ZigZag 的价格、确认与反转来源必须属于同一行情")
		}
	}
}

// NewZigZag 使用同一种价格来源定位高低点、确认反转并读取动态阈值。
func (x Indicator) NewZigZag(reversal Indicator) *ZigZagIndicator {
	return newZigZag(x, x, x, reversal)
}

// ZigZagWith 分别指定高点、低点、确认价格和反转阈值来源。
func (x Indicator) ZigZagWith(low, confirmation, reversal Indicator) *ZigZagIndicator {
	return newZigZag(x, low, confirmation, reversal)
}

// ZigZag 使用 K 线最高价、最低价、收盘价和给定阈值创建 ZigZag。
func (s *Series) ZigZag(reversal Indicator) *ZigZagIndicator {
	return newZigZag(s.High(), s.Low(), s.Close(), reversal)
}

// ZigZag 使用最高价、最低价、收盘价和十四周期 ATR 创建默认 ZigZag。
func (s *Series) ZigZagDefault() *ZigZagIndicator {
	return s.ZigZag(s.ATR(14))
}

func newZigZag(high, low, confirmation, reversal Indicator) *ZigZagIndicator {
	z := &ZigZagIndicator{series: high.series, high: high, low: low, confirmation: confirmation, reversal: reversal}
	z.requireSameSeries(low, confirmation, reversal)
	z.unstable = max(max(reversal.unstable, confirmation.unstable), max(high.unstable, low.unstable))
	z.values = make([]ZigZagState, z.series.Len())
	for i := range z.values {
		z.values[i] = z.calculate(i)
	}
	z.swings = z.buildSwings()
	return z
}

func missingNumber() num.Num { return num.NaN() }

func finitePositive(v num.Num) bool {
	return finiteNumber(v) && !v.IsZero() && !v.Less(v.FromFloat(0))
}

func (z *ZigZagIndicator) positiveReversal(i int) num.Num {
	if i < 0 || i >= z.series.Len() {
		return missingNumber()
	}
	v := z.reversal.Value(i)
	if finitePositive(v) {
		return v
	}
	return missingNumber()
}

// resolveReversal 锁定产生极值时的阈值，只有该位置无效时才尝试后续位置。
func (z *ZigZagIndicator) resolveReversal(extreme, current int) num.Num {
	anchored := z.positiveReversal(extreme)
	if extreme != current {
		if later := z.positiveReversal(current); !finitePositive(anchored) && finitePositive(later) {
			return later
		}
	}
	return anchored
}

func (z *ZigZagIndicator) calculate(index int) ZigZagState {
	high, low, confirmation := z.high.Value(index), z.low.Value(index), z.confirmation.Value(index)
	if index == 0 {
		initial := high
		if !finiteNumber(initial) {
			initial = low
		}
		amount := z.positiveReversal(index)
		return ZigZagState{
			LastHighIndex: -1, LastHighPrice: missingNumber(), LastLowIndex: -1, LastLowPrice: missingNumber(),
			Trend: ZigZagUndefined, LastExtremeIndex: index, LastExtremePrice: initial, LastExtremeReversalAmount: amount,
			InitialHighIndex: index, InitialHighPrice: high, InitialHighReversalAmount: amount,
			InitialLowIndex: index, InitialLowPrice: low, InitialLowReversalAmount: amount,
		}
	}
	prev := z.values[index-1]
	if !finiteNumber(high) || !finiteNumber(low) || !finiteNumber(confirmation) {
		return prev
	}
	state := prev
	switch prev.Trend {
	case ZigZagUndefined:
		initialHighIndex, initialHighPrice := prev.InitialHighIndex, prev.InitialHighPrice
		initialHighAmount := prev.InitialHighReversalAmount
		initialLowIndex, initialLowPrice := prev.InitialLowIndex, prev.InitialLowPrice
		initialLowAmount := prev.InitialLowReversalAmount
		missingHigh, missingLow := !finiteNumber(initialHighPrice), !finiteNumber(initialLowPrice)
		if missingHigh {
			initialHighIndex, initialHighPrice = index, high
		}
		if missingLow {
			initialLowIndex, initialLowPrice = index, low
		}
		extendsHigh, extendsLow := initialHighPrice.Less(high), low.Less(initialLowPrice)
		needsAmount := missingHigh || missingLow || extendsHigh || extendsLow || !finitePositive(initialHighAmount) || !finitePositive(initialLowAmount)
		currentAmount := missingNumber()
		if needsAmount {
			currentAmount = z.positiveReversal(index)
		}
		if missingHigh {
			initialHighAmount = currentAmount
		}
		if missingLow {
			initialLowAmount = currentAmount
		}
		if extendsHigh {
			initialHighIndex, initialHighPrice, initialHighAmount = index, high, currentAmount
		}
		if extendsLow {
			initialLowIndex, initialLowPrice, initialLowAmount = index, low, currentAmount
		}
		if !finitePositive(initialHighAmount) {
			initialHighAmount = currentAmount
		}
		if !finitePositive(initialLowAmount) {
			initialLowAmount = currentAmount
		}
		if extendsHigh && !extendsLow {
			state.LastExtremeIndex, state.LastExtremePrice, state.LastExtremeReversalAmount = initialHighIndex, initialHighPrice, initialHighAmount
		} else if extendsLow && !extendsHigh {
			state.LastExtremeIndex, state.LastExtremePrice, state.LastExtremeReversalAmount = initialLowIndex, initialLowPrice, initialLowAmount
		}
		confirmsUp := !extendsLow && finitePositive(initialLowAmount) && atMost(initialLowAmount, confirmation.Sub(initialLowPrice))
		confirmsDown := !extendsHigh && finitePositive(initialHighAmount) && atMost(initialHighAmount, initialHighPrice.Sub(confirmation))
		if confirmsUp && !confirmsDown {
			state.LastLowIndex, state.LastLowPrice = initialLowIndex, initialLowPrice
			state.Trend = ZigZagUp
			state.LastExtremeIndex, state.LastExtremePrice, state.LastExtremeReversalAmount = initialHighIndex, initialHighPrice, initialHighAmount
		} else if confirmsDown && !confirmsUp {
			state.LastHighIndex, state.LastHighPrice = initialHighIndex, initialHighPrice
			state.Trend = ZigZagDown
			state.LastExtremeIndex, state.LastExtremePrice, state.LastExtremeReversalAmount = initialLowIndex, initialLowPrice, initialLowAmount
		}
		state.InitialHighIndex, state.InitialHighPrice, state.InitialHighReversalAmount = initialHighIndex, initialHighPrice, initialHighAmount
		state.InitialLowIndex, state.InitialLowPrice, state.InitialLowReversalAmount = initialLowIndex, initialLowPrice, initialLowAmount
	case ZigZagUp:
		if state.LastExtremePrice.Less(high) {
			state.LastExtremeIndex, state.LastExtremePrice, state.LastExtremeReversalAmount = index, high, z.positiveReversal(index)
		}
		if !finitePositive(state.LastExtremeReversalAmount) {
			state.LastExtremeReversalAmount = z.resolveReversal(state.LastExtremeIndex, index)
		}
		if finitePositive(state.LastExtremeReversalAmount) && atMost(state.LastExtremeReversalAmount, state.LastExtremePrice.Sub(confirmation)) {
			state.LastHighIndex, state.LastHighPrice = state.LastExtremeIndex, state.LastExtremePrice
			state.Trend = ZigZagDown
			state.LastExtremeIndex, state.LastExtremePrice, state.LastExtremeReversalAmount = index, low, missingNumber()
		}
	case ZigZagDown:
		if low.Less(state.LastExtremePrice) {
			state.LastExtremeIndex, state.LastExtremePrice, state.LastExtremeReversalAmount = index, low, z.positiveReversal(index)
		}
		if !finitePositive(state.LastExtremeReversalAmount) {
			state.LastExtremeReversalAmount = z.resolveReversal(state.LastExtremeIndex, index)
		}
		if finitePositive(state.LastExtremeReversalAmount) && atMost(state.LastExtremeReversalAmount, confirmation.Sub(state.LastExtremePrice)) {
			state.LastLowIndex, state.LastLowPrice = state.LastExtremeIndex, state.LastExtremePrice
			state.Trend = ZigZagUp
			state.LastExtremeIndex, state.LastExtremePrice, state.LastExtremeReversalAmount = index, high, missingNumber()
		}
	default:
		panic("ZigZag 趋势状态无效")
	}
	return state
}

// PivotHighs 在首次确认每根波段高点时返回真。
func (z *ZigZagIndicator) PivotHighs() Values[bool] {
	return z.series.MapValues(0, func(i int, _ Bar) bool {
		return i > 0 && z.values[i].LastHighIndex != z.values[i-1].LastHighIndex
	})
}

func (z *ZigZagIndicator) PivotLows() Values[bool] {
	return z.series.MapValues(0, func(i int, _ Bar) bool {
		return i > 0 && z.values[i].LastLowIndex != z.values[i-1].LastLowIndex
	})
}

// Swings 返回最近确认的高点和低点，价格分别来自 ZigZag 的高价和低价来源。
func (z *ZigZagIndicator) Swings() SwingPair {
	return z.swings
}

func (z *ZigZagIndicator) buildSwings() SwingPair {
	high := buildSwing(z.high, true, z.unstable, false, func(i int) int {
		if i == 0 {
			return -1
		}
		return z.values[i].LastHighIndex
	})
	low := buildSwing(z.low, false, z.unstable, false, func(i int) int {
		if i == 0 {
			return -1
		}
		return z.values[i].LastLowIndex
	})
	high.component = NewComponentDescriptorBuilder().WithType("RecentZigZagSwingHighIndicator").
		AddComponent(z.SerializationDescriptor()).AddComponent(z.high.serializationChild()).Build()
	low.component = NewComponentDescriptorBuilder().WithType("RecentZigZagSwingLowIndicator").
		AddComponent(z.SerializationDescriptor()).AddComponent(z.low.serializationChild()).Build()
	return SwingPair{Highs: high, Lows: low, Kind: SwingMethodZigZag}
}

// ZigZagFixed 使用固定反转阈值创建同源 ZigZag。
func (x Indicator) ZigZagFixed(reversal num.Num) *ZigZagIndicator {
	return x.NewZigZag(x.series.Constant(reversal))
}

// ZigZagATR 使用十四周期 ATR 动态阈值创建同源 ZigZag。
func (x Indicator) ZigZagATR() *ZigZagIndicator {
	return x.NewZigZag(x.series.ATR(14))
}
