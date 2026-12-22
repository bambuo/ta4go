package ta

import (
	"errors"
	"slices"

	"github.com/biuware/ta4go/num"
)

// RecentSwingIndicator 是保持截至当前根最近确认摆动点的一组公共指标能力。
type RecentSwingIndicator interface {
	Value(index int) num.Num
	UnstableBars() int
	Indicator() Indicator
	PriceIndicator() Indicator
	LatestSwingIndex(index int) int
	LatestSwingConfirmationIndex(index int) int
	SwingPointIndexesUpTo(index int) []int
	SwingPointIndexesBetween(from, index int) []int
	SwingPointIndexes() []int
}

var _ RecentSwingIndicator = (*SwingIndicator)(nil)

// RecentSwingIndicators 提供摆动点对的工厂方法。
type RecentSwingIndicators struct{}

// RecentSwings 是可调用的默认工厂实例。
var RecentSwings RecentSwingIndicators

func (RecentSwingIndicators) Default(series *Series) SwingPair {
	return RecentSwings.ZigZag(series)
}

func (RecentSwingIndicators) Fractal(series *Series, preceding, following, allowedEqual int) SwingPair {
	if series == nil {
		panic("分形摆动工厂需要有效行情序列")
	}
	return series.FractalSwings(preceding, following, allowedEqual)
}

func (RecentSwingIndicators) DefaultFractal(series *Series) SwingPair {
	return RecentSwings.Fractal(series, 3, 3, 0)
}

func (RecentSwingIndicators) ZigZag(series *Series) SwingPair {
	if series == nil {
		panic("ZigZag 摆动工厂需要有效行情序列")
	}
	return series.ZigZagDefault().Swings()
}

func (RecentSwingIndicators) AdaptiveZigZag(series *Series, config ...AdaptiveZigZagConfig) SwingPair {
	if series == nil {
		panic("自适应 ZigZag 摆动工厂需要有效行情序列")
	}
	selected := DefaultAdaptiveZigZagConfig()
	if len(config) > 1 {
		panic("自适应 ZigZag 配置只能提供一个")
	}
	if len(config) == 1 {
		selected = config[0]
	}
	indicator := series.AdaptiveZigZag(selected)
	detector := SwingDetectorFunc(func(_ *Series, index int) []SwingPivot { return indicator.Pivots(index) })
	return RecentSwings.fromDetector(series.High(), series.Low(), detector, SwingMethodAdaptiveZigZag)
}

func (RecentSwingIndicators) SlopeChange(series *Series, config ...SlopeChangeConfig) SwingPair {
	if series == nil {
		panic("斜率变化摆动工厂需要有效行情序列")
	}
	selected := DefaultSlopeChangeConfig(5)
	if len(config) > 1 {
		panic("斜率变化配置只能提供一个")
	}
	if len(config) == 1 {
		selected = config[0]
	}
	return RecentSwings.fromDetector(series.High(), series.Low(), SlopeChangeDetector{Config: selected}, SwingMethodSlopeChange)
}

func (RecentSwingIndicators) Prominence(series *Series, config ...ProminenceConfig) SwingPair {
	if series == nil {
		panic("突显摆动工厂需要有效行情序列")
	}
	selected := DefaultProminenceConfig()
	if len(config) > 1 {
		panic("突显配置只能提供一个")
	}
	if len(config) == 1 {
		selected = config[0]
	}
	return series.ProminenceSwings(selected)
}

func (RecentSwingIndicators) Consensus(series *Series) SwingPair {
	if series == nil {
		panic("共识摆动工厂需要有效行情序列")
	}
	fractal := NewFractalPivotDetector(3)
	adaptiveIndicator := series.AdaptiveZigZag(DefaultAdaptiveZigZagConfig())
	adaptive := SwingDetectorFunc(func(_ *Series, index int) []SwingPivot { return adaptiveIndicator.Pivots(index) })
	slope := SlopeChangeDetector{Config: DefaultSlopeChangeConfig(5)}
	detector := NewConsensusDetector(2, 2, fractal, adaptive, slope)
	return RecentSwings.fromDetector(series.High(), series.Low(), detector, SwingMethodConsensus)
}

func (x Indicator) WithSwingDetector(detector SwingDetector, high bool) (*SwingIndicator, error) {
	if x.series == nil || detector == nil {
		return nil, errors.New("自定义摆动指标需要有效价格与检测器")
	}
	return buildDetectorSwing(x, detector, high), nil
}

func (RecentSwingIndicators) FromDetector(high, low Indicator, detector SwingDetector) (SwingPair, error) {
	if high.series == nil || low.series != high.series || detector == nil {
		return SwingPair{}, errors.New("摆动点对需要同一行情的最高价、最低价和检测器")
	}
	return RecentSwings.fromDetector(high, low, detector, SwingMethodCustom), nil
}

func (RecentSwingIndicators) fromDetector(high, low Indicator, detector SwingDetector, method SwingMethod) SwingPair {
	detections := make([][]SwingPivot, high.series.Len())
	for i := range detections {
		detections[i] = detector.Detect(high.series, i)
	}
	cached := SwingDetectorFunc(func(_ *Series, index int) []SwingPivot {
		if index < 0 || index >= len(detections) {
			return nil
		}
		return detections[index]
	})
	return SwingPair{Highs: buildDetectorSwing(high, cached, true), Lows: buildDetectorSwing(low, cached, false), Kind: method}
}

// buildDetectorSwing 将逐根枢轴列表转换为确认历史。
func buildDetectorSwing(price Indicator, detector SwingDetector, high bool) *SwingIndicator {
	x := &SwingIndicator{series: price.series, price: price, values: make([]num.Num, price.series.Len()), heads: make([]*swingNode, price.series.Len()), high: high}
	var head *swingNode
	for i := range x.values {
		pivots := detector.Detect(price.series, i)
		candidate := -1
		var candidatePrice num.Num
		for _, p := range slices.Backward(pivots) {

			if (high && p.Type == PivotHigh || !high && p.Type == PivotLow) && p.Index >= 0 && p.Index <= i {
				candidate = p.Index
				candidatePrice = p.Price
				break
			}
		}
		if candidate >= 0 {
			for head != nil && head.pivot > candidate {
				head = head.parent
			}
			if head == nil || candidate > head.pivot {
				head = &swingNode{pivot: candidate, confirmation: i, price: candidatePrice, parent: head}
			}
		}
		x.heads[i] = head
		x.values[i] = num.NaN()
		if head != nil {
			value := x.latestPrice(head)
			if finiteNumber(value) {
				x.values[i] = value
			}
		}
	}
	return x
}

// NewRecentFractalSwingHighIndicator 使用给定最高价指标与窗口创建最近分形高点。
func NewRecentFractalSwingHighIndicator(price Indicator, preceding, following, allowedEqual int) (*SwingIndicator, error) {
	if price.series == nil || preceding < 1 || following < 0 || allowedEqual < 0 {
		return nil, errors.New("最近分形高点窗口配置无效")
	}
	return price.FractalHigh(preceding, following, allowedEqual), nil
}

func NewRecentFractalSwingLowIndicator(price Indicator, preceding, following, allowedEqual int) (*SwingIndicator, error) {
	if price.series == nil || preceding < 1 || following < 0 || allowedEqual < 0 {
		return nil, errors.New("最近分形低点窗口配置无效")
	}
	return price.FractalLow(preceding, following, allowedEqual), nil
}

func NewSeriesRecentFractalHigh(series *Series, surrounding int) (*SwingIndicator, error) {
	if series == nil {
		return nil, errors.New("最近分形高点需要有效行情序列")
	}
	return NewRecentFractalSwingHighIndicator(series.High(), surrounding, surrounding, 0)
}

func NewSeriesRecentFractalLow(series *Series, surrounding int) (*SwingIndicator, error) {
	if series == nil {
		return nil, errors.New("最近分形低点需要有效行情序列")
	}
	return NewRecentFractalSwingLowIndicator(series.Low(), surrounding, surrounding, 0)
}

func NewRecentProminenceSwingHighIndicator(series *Series, config ...ProminenceConfig) (*SwingIndicator, error) {
	if series == nil {
		return nil, errors.New("最近突显高点需要有效行情序列")
	}
	return RecentSwings.Prominence(series, config...).Highs, nil
}

func NewRecentProminenceSwingLowIndicator(series *Series, config ...ProminenceConfig) (*SwingIndicator, error) {
	if series == nil {
		return nil, errors.New("最近突显低点需要有效行情序列")
	}
	return RecentSwings.Prominence(series, config...).Lows, nil
}

func NewRecentZigZagSwingHighIndicator(series *Series) (*SwingIndicator, error) {
	if series == nil {
		return nil, errors.New("最近 ZigZag 高点需要有效行情序列")
	}
	state := series.ZigZagDefault()
	return newRecentZigZagIndicator(state, state.high, true), nil
}

func NewRecentZigZagSwingLowIndicator(series *Series) (*SwingIndicator, error) {
	if series == nil {
		return nil, errors.New("最近 ZigZag 低点需要有效行情序列")
	}
	state := series.ZigZagDefault()
	return newRecentZigZagIndicator(state, state.low, false), nil
}

func NewRecentZigZagSwingHighIndicatorFromState(state *ZigZagIndicator) (*SwingIndicator, error) {
	if state == nil || state.series == nil {
		return nil, errors.New("最近 ZigZag 高点需要有效状态指标")
	}
	return newRecentZigZagIndicator(state, state.high, true), nil

}

func NewRecentZigZagSwingLowIndicatorFromState(state *ZigZagIndicator) (*SwingIndicator, error) {
	if state == nil || state.series == nil {
		return nil, errors.New("最近 ZigZag 低点需要有效状态指标")
	}
	return newRecentZigZagIndicator(state, state.low, false), nil
}

func newRecentZigZagIndicator(state *ZigZagIndicator, price Indicator, high bool) *SwingIndicator {
	typeName := "RecentZigZagSwingLowIndicator"
	if high {
		typeName = "RecentZigZagSwingHighIndicator"
	}
	result := buildSwing(price, high, state.unstable, false, func(i int) int {
		if i == 0 {
			return -1
		}
		if high {
			return state.values[i].LastHighIndex
		}
		return state.values[i].LastLowIndex
	})
	result.component = NewComponentDescriptorBuilder().WithType(typeName).
		AddComponent(state.SerializationDescriptor()).AddComponent(price.serializationChild()).Build()
	return result
}

// NewZigZagStateIndicator 使用独立最高价、最低价和反转阈值创建 ZigZag 状态指标。
func NewZigZagStateIndicator(high, low, reversal Indicator, confirmation ...Indicator) (*ZigZagIndicator, error) {
	if high.series == nil || low.series != high.series || reversal.series != high.series {
		return nil, errors.New("ZigZag 状态指标的价格与阈值必须来自同一行情")
	}
	confirm := high.series.Close()
	if len(confirmation) > 1 {
		return nil, errors.New("ZigZag 确认价格只能提供一个")
	}
	if len(confirmation) == 1 {
		if confirmation[0].series != high.series {
			return nil, errors.New("ZigZag 确认价格必须来自同一行情")
		}
		confirm = confirmation[0]
	}
	return high.ZigZagWith(low, confirm, reversal), nil
}
