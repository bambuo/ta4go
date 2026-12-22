package ta

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/biuware/ta4go/num"
)

// PriceChannel 描述某一时刻具有上下边界和可选中位数的价格通道。
type PriceChannel interface {
	Upper() num.Num
	Lower() num.Num
	Median() num.Num
	IsValid() bool
	Width() num.Num
	Contains(price, tolerance num.Num) bool
}

type priceChannelValue struct{ upper, lower, median num.Num }

func (c priceChannelValue) Upper() num.Num  { return c.upper }
func (c priceChannelValue) Lower() num.Num  { return c.lower }
func (c priceChannelValue) Median() num.Num { return c.median }
func (c priceChannelValue) IsValid() bool {
	return finiteNumber(c.upper) && finiteNumber(c.lower)
}
func (c priceChannelValue) Width() num.Num {
	if !c.IsValid() {
		return num.NaN()
	}
	return c.upper.Sub(c.lower)
}
func (c priceChannelValue) Contains(price, tolerance num.Num) bool {
	if !c.IsValid() || price.IsNaN() || !finiteNumber(tolerance) {
		return false
	}
	if tolerance.IsNaN() {
		tolerance = c.lower.FromFloat(0)
	}
	return atMost(c.lower.Sub(tolerance), price) && atMost(price, c.upper.Add(tolerance))
}

// At 返回通道在指定索引的数值快照。
func (c Channel) At(index int) PriceChannel {
	return priceChannelValue{upper: c.Upper.Value(index), lower: c.Lower.Value(index), median: c.Middle.Value(index)}
}

// AverageIndicator 返回若干同源指标的算术平均值。
type AverageIndicator struct {
	Indicator
	indicators []Indicator
}

func NewAverageIndicator(indicators ...Indicator) (*AverageIndicator, error) {
	if len(indicators) == 0 || indicators[0].series == nil {
		return nil, errors.New("平均值指标至少需要一个有效指标")
	}
	for _, item := range indicators[1:] {
		if item.series != indicators[0].series {
			return nil, errors.New("平均值指标必须来自同一行情")
		}
	}
	result := meanOf(indicators[0], indicators[1:]...)
	components := make([]*ComponentDescriptor, len(indicators))
	for i, item := range indicators {
		components[i] = item.serializationChild()
	}
	result = indicatorWithOrderedDescriptor(result, "AverageIndicator", []ComponentParameter{{"unstableBars", result.unstable}}, components...)
	return &AverageIndicator{Indicator: result, indicators: append([]Indicator(nil), indicators...)}, nil
}

// FixedIndicator 按索引返回固定值，并允许继续追加。
type FixedIndicator[T any] struct {
	series    *Series
	mu        sync.RWMutex
	values    []T
	component *ComponentDescriptor
}

func NewFixedIndicator[T any](series *Series, values ...T) *FixedIndicator[T] {
	if series == nil {
		panic("固定指标需要有效行情序列")
	}
	x := &FixedIndicator[T]{series: series, values: append([]T(nil), values...)}
	if parameters, ok := fixedIndicatorValuesParameters(values); ok {
		x.component = NewComponentDescriptorBuilder().WithType("FixedIndicator").
			WithOrderedParameters([]ComponentParameter{{"values", parameters}}).Build()
	}
	return x
}
func (x *FixedIndicator[T]) Value(index int) T {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return x.values[index]
}
func (x *FixedIndicator[T]) UnstableBars() int { return 0 }
func (x *FixedIndicator[T]) SerializationDescriptor() *ComponentDescriptor {
	return x.component
}
func (x *FixedIndicator[T]) AddValue(value T) {
	x.mu.Lock()
	x.values = append(x.values, value)
	x.mu.Unlock()
}

func fixedIndicatorValuesParameters[T any](values []T) ([]any, bool) {
	result := make([]any, len(values))
	switch typed := any(values).(type) {
	case []num.Num:
		for i, value := range typed {
			if value.IsNaN() || math.IsInf(value.Float64(), 0) {
				return nil, false
			}
			result[i] = descriptorNumberText(value)
		}
		return result, true
	case []float64:
		for i, value := range typed {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				return nil, false
			}
			result[i] = descriptorNumberText(num.Double(value))
		}
		return result, true
	case []float32:
		for i, value := range typed {
			if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
				return nil, false
			}
			result[i] = descriptorNumberText(num.Double(float64(value)))
		}
		return result, true
	case []int:
		for i, value := range typed {
			result[i] = strconv.FormatInt(int64(value), 10)
		}
		return result, true
	case []int64:
		for i, value := range typed {
			result[i] = strconv.FormatInt(value, 10)
		}
		return result, true
	case []bool:
		for i, value := range typed {
			result[i] = value
		}
		return result, true
	default:
		return nil, false
	}
}

// FixedNumIndicator 是数值型固定指标。
type FixedNumIndicator struct{ Indicator }

// NumIndicator 逐根把 K 线映射为数值。
type NumIndicator struct{ Indicator }

// MedianPriceIndicator 返回逐根中位价。
type MedianPriceIndicator struct{ Indicator }

func NewMedianPriceIndicator(series *Series) *MedianPriceIndicator {
	return &MedianPriceIndicator{series.MedianPrice()}
}

// DateTimeIndicator 逐根返回 K 线时间。
type DateTimeIndicator struct{ DateTime }

func NewDateTimeIndicator(series *Series, action ...func(Bar) time.Time) *DateTimeIndicator {
	if len(action) > 1 {
		panic("时间指标最多提供一个转换函数")
	}
	if len(action) == 1 {
		if action[0] == nil {
			panic("时间转换函数不能为空")
		}
		value := series.MapValues(0, func(_ int, bar Bar) time.Time { return action[0](bar) })
		value.component = ComponentDescriptorTypeOnly("DateTimeIndicator")
		return &DateTimeIndicator{DateTime{value}}
	}
	value := series.DateTime()
	value.component = ComponentDescriptorTypeOnly("DateTimeIndicator")
	return &DateTimeIndicator{value}
}

// TradeCountIndicator 返回每根 K 线的成交笔数。
type TradeCountIndicator struct{ Values[int64] }

func NewTradeCountIndicator(series *Series) *TradeCountIndicator {
	value := series.TradeCount()
	value.component = ComponentDescriptorTypeOnly("TradeCountIndicator")
	return &TradeCountIndicator{value}
}

// PercentageChangeConfig 配置百分比变化的基准、阈值和输出表示。
type PercentageChangeConfig struct {
	Previous  Indicator
	Threshold num.Num
	Kind      ReturnRepresentation
}

// PercentageChangeIndicator 计算当前值与前期基准之间的收益变化。
type PercentageChangeIndicator struct{ Indicator }

func NewPercentageChangeIndicator(source Indicator) *PercentageChangeIndicator {
	return NewPercentageChangeIndicatorWithConfig(source, PercentageChangeConfig{})
}

func NewPercentageChangeIndicatorWithConfig(source Indicator, config PercentageChangeConfig) *PercentageChangeIndicator {
	if source.series == nil || config.Kind > LogarithmicReturn {
		panic("百分比变化指标参数无效")
	}
	previous := source
	if config.Previous.series != nil {
		if config.Previous.series != source.series {
			panic("百分比变化的前期指标必须来自同一行情")
		}
		previous = config.Previous
	}
	threshold := config.Threshold
	if threshold.IsNaN() {
		threshold = source.series.Bar(0).Close.FromFloat(0)
	}
	result := source.ChangeWith(previous, threshold, config.Kind)
	kindName := "PERCENTAGE"
	switch config.Kind {
	case DecimalReturn:
		kindName = "DECIMAL"
	case MultiplicativeReturn:
		kindName = "MULTIPLICATIVE"
	case LogarithmicReturn:
		kindName = "LOGARITHMIC"
	}
	components := []*ComponentDescriptor{source.serializationChild()}
	if config.Previous.series != nil {
		components = append(components, previous.serializationChild())
	}
	result = indicatorWithOrderedDescriptor(result, "PercentageChangeIndicator", []ComponentParameter{
		{"percentageThreshold", descriptorNumberText(threshold)}, {"returnRepresentation", kindName},
	}, components...)
	return &PercentageChangeIndicator{result}
}

// DifferencePercentageIndicator 是 PercentageChangeIndicator 的兼容旧包装。
type DifferencePercentageIndicator struct{ Indicator }

func NewDifferencePercentageIndicator(source Indicator, threshold ...num.Num) *DifferencePercentageIndicator {
	if len(threshold) > 1 {
		panic("差异百分比阈值只能指定一次")
	}
	thresholdValue := num.Int(0)
	if len(threshold) == 1 {
		thresholdValue = threshold[0]
	}
	hundred := num.Int(100)
	unstable := source.unstable + 1
	var notification num.Num
	hasNotification := false
	result := source.series.Map(unstable, func(i int, _ Bar) num.Num {
		value := source.Value(i)
		if value.IsNaN() || value.IsZero() {
			return num.NaN()
		}
		if !hasNotification {
			notification, hasNotification = value, true
			return num.NaN()
		}
		percentage := value.Div(notification).Mul(hundred).Sub(hundred)
		if thresholdValue.Less(percentage.Abs()) || thresholdValue.Equal(percentage.Abs()) {
			notification = value
		}
		return percentage
	})
	result = indicatorWithOrderedDescriptor(result, "DifferencePercentageIndicator", []ComponentParameter{
		{"percentageThreshold", descriptorNumberText(thresholdValue)},
	}, source.serializationChild())
	return &DifferencePercentageIndicator{result}
}

type AlligatorIndicator struct {
	Indicator
	price           Indicator
	BarCount, Shift int
}

func NewAlligatorIndicator(source Indicator, barCount, shift int) *AlligatorIndicator {
	return &AlligatorIndicator{Indicator: source.Alligator(barCount, shift), price: source, BarCount: barCount, Shift: shift}
}
func NewSeriesAlligatorIndicator(series *Series, barCount, shift int) *AlligatorIndicator {
	return NewAlligatorIndicator(series.MedianPrice(), barCount, shift)
}
func NewJawAlligatorIndicator(series *Series) *AlligatorIndicator {
	return NewSeriesAlligatorIndicator(series, 13, 8)
}
func NewTeethAlligatorIndicator(series *Series) *AlligatorIndicator {
	return NewSeriesAlligatorIndicator(series, 8, 5)
}
func NewLipsAlligatorIndicator(series *Series) *AlligatorIndicator {
	return NewSeriesAlligatorIndicator(series, 5, 3)
}
func (x *AlligatorIndicator) PriceIndicator() Indicator { return x.price }

type ConnorsRSIIndicator struct{ Indicator }

func NewConnorsRSIIndicator(source Indicator, periods ...int) *ConnorsRSIIndicator {
	rsi, streak, rank := 3, 2, 100
	if len(periods) == 3 {
		rsi, streak, rank = periods[0], periods[1], periods[2]
	} else if len(periods) != 0 {
		panic("Connors RSI 需要零个或三个周期参数")
	}
	return &ConnorsRSIIndicator{source.ConnorsRSI(rsi, streak, rank)}
}

type FisherIndicator struct{ Indicator }

func NewFisherIndicator(source Indicator, barCount int, config ...FisherConfig) *FisherIndicator {
	if len(config) > 1 {
		panic("Fisher 指标最多提供一个配置")
	}
	cfg := DefaultFisherConfig()
	if len(config) == 1 {
		cfg = config[0]
	}
	return &FisherIndicator{source.FisherWith(barCount, cfg)}
}
func NewSeriesFisherIndicator(series *Series, barCount int) *FisherIndicator {
	return NewFisherIndicator(series.MedianPrice(), barCount)
}

type NetMomentumIndicator struct{ Indicator }

func NewNetMomentumIndicator(source Indicator, timeFrame int, neutralPivot num.Num, decay ...num.Num) *NetMomentumIndicator {
	if len(decay) > 1 {
		panic("净动量衰减系数只能指定一次")
	}
	factor := source.series.Bar(0).Close.FromFloat(1)
	if len(decay) == 1 {
		factor = decay[0]
	}
	return &NetMomentumIndicator{source.NetMomentum(timeFrame, neutralPivot, factor)}
}
func NewRSINetMomentumIndicator(rsi Indicator, timeFrame int, decay ...num.Num) *NetMomentumIndicator {
	return NewNetMomentumIndicator(rsi, timeFrame, rsi.series.Bar(0).Close.FromFloat(50), decay...)
}

type SchaffTrendCycleIndicator struct{ Indicator }

func NewSchaffTrendCycleIndicator(source Indicator, periods ...int) *SchaffTrendCycleIndicator {
	fast, slow, cycle, smoothing := 23, 50, 10, 3
	if len(periods) == 4 {
		fast, slow, cycle, smoothing = periods[0], periods[1], periods[2], periods[3]
	} else if len(periods) != 0 {
		panic("Schaff 趋势周期需要零个或四个周期参数")
	}
	return &SchaffTrendCycleIndicator{source.SchaffTrendCycle(fast, slow, cycle, smoothing)}
}

type StretchZScoreIndicator struct {
	Indicator
	source, reference Indicator
	BarCount          int
}

func NewStretchZScoreIndicator(source, reference Indicator, barCount int) *StretchZScoreIndicator {
	if reference.series == nil {
		reference = source.SMA(barCount)
	}
	return &StretchZScoreIndicator{Indicator: source.StretchZScore(reference, barCount), source: source, reference: reference, BarCount: barCount}
}
func NewSeriesStretchZScoreIndicator(series *Series, barCount int) *StretchZScoreIndicator {
	return NewStretchZScoreIndicator(series.Close(), Indicator{}, barCount)
}
func (x *StretchZScoreIndicator) SourceIndicator() Indicator    { return x.source }
func (x *StretchZScoreIndicator) ReferenceIndicator() Indicator { return x.reference }

type StochasticOscillatorKIndicator struct{ Indicator }

func NewStochasticOscillatorKIndicator(series *Series, barCount int) *StochasticOscillatorKIndicator {
	return &StochasticOscillatorKIndicator{series.StochasticOscillatorK(barCount)}
}
func NewStochasticOscillatorKWith(source, high, low Indicator, barCount int) *StochasticOscillatorKIndicator {
	return &StochasticOscillatorKIndicator{StochasticOscillatorKWith(source, high, low, barCount)}
}

type StochasticOscillatorDIndicator struct{ Indicator }

func NewStochasticOscillatorDIndicator(indicator Indicator) *StochasticOscillatorDIndicator {
	return &StochasticOscillatorDIndicator{StochasticOscillatorDWith(indicator)}
}
func NewSeriesStochasticOscillatorDIndicator(series *Series, barCount int) *StochasticOscillatorDIndicator {
	return &StochasticOscillatorDIndicator{series.StochasticOscillatorD(barCount)}
}

type EntryEdgeIndicator struct {
	Indicator
	series            *Series
	Signal            Values[bool]
	Side              Side
	Horizon, Lookback int
}

func NewEntryEdgeIndicator(signals Values[bool], price Indicator, side Side, horizon, lookback int) *EntryEdgeIndicator {
	return &EntryEdgeIndicator{Indicator: price.EntryEdge(signals, side, horizon, lookback), series: price.series, Signal: signals, Side: side, Horizon: horizon, Lookback: lookback}
}

type EdgeDecaySlopeIndicator struct {
	Indicator
	Edge     Indicator
	BarCount int
}

func NewEdgeDecaySlopeIndicator(edge Indicator, barCount int) *EdgeDecaySlopeIndicator {
	return &EdgeDecaySlopeIndicator{Indicator: edge.EdgeDecaySlope(barCount), Edge: edge, BarCount: barCount}
}

type CompressionIndicator struct{ Compression }

func NewCompressionIndicator(series *Series, period, rank int) *CompressionIndicator {
	return &CompressionIndicator{series.Compression(period, rank)}
}
func NewCompressionIndicatorWith(atrPercent, bollingerWidth, donchianWidth Indicator, rank int) *CompressionIndicator {
	return &CompressionIndicator{NewCompression(atrPercent, bollingerWidth, donchianWidth, rank)}
}

type TrendScoreIndicator struct{ TrendScore }

func NewSeriesTrendScoreIndicator(series *Series, fast, slow, signal, adx, rank int) *TrendScoreIndicator {
	return &TrendScoreIndicator{series.TrendScore(fast, slow, signal, adx, rank)}
}
func NewTrendScoreIndicatorWith(alignment, histogram, adx Indicator, rank int) *TrendScoreIndicator {
	return &TrendScoreIndicator{NewTrendScore(alignment, histogram, adx, rank)}
}

type TrendConclusionIndicator struct{ TrendConclusion }

func NewSeriesTrendConclusionIndicator(series *Series, medium, fast, slow, signal, adx, compression, rank int) *TrendConclusionIndicator {
	return &TrendConclusionIndicator{series.TrendConclusion(medium, fast, slow, signal, adx, compression, rank)}
}
func NewTrendConclusionIndicatorWith(fade, reversion, recenter, compression Indicator, rank int) *TrendConclusionIndicator {
	return &TrendConclusionIndicator{NewTrendConclusion(fade, reversion, recenter, compression, rank)}
}

type SqueezeProIndicator = SqueezeIndicator
type RecentFractalSwingHighIndicator = SwingIndicator
type RecentFractalSwingLowIndicator = SwingIndicator
type RecentProminenceSwingHighIndicator = SwingIndicator
type RecentProminenceSwingLowIndicator = SwingIndicator
type RecentZigZagSwingHighIndicator = SwingIndicator
type RecentZigZagSwingLowIndicator = SwingIndicator
type ZigZagStateIndicator = ZigZagIndicator
type VolumeProfileKDEIndicator = VolumeProfileKDE
type EwmaReturnForecastStateIndicator = EWMAReturnForecastStateIndicator

// LPPLFitIndicator 暴露逐根因果 LPPL 拟合诊断。
type LPPLFitIndicator struct {
	*LPPLFitSeries
	price Indicator
}

func NewLPPLFitIndicator(price Indicator, profiles ...LPPLCalibrationProfile) *LPPLFitIndicator {
	if len(profiles) > 1 {
		panic("LPPL 拟合最多提供一个配置")
	}
	profile := DefaultLPPLCalibrationProfile()
	if len(profiles) == 1 {
		profile = profiles[0]
	}
	return &LPPLFitIndicator{LPPLFitSeries: NewLPPLFitSeries(price, profile), price: price}
}
func NewSeriesLPPLFitIndicator(series *Series, profiles ...LPPLCalibrationProfile) *LPPLFitIndicator {
	return NewLPPLFitIndicator(series.Close(), profiles...)
}
func (x *LPPLFitIndicator) PriceIndicator() Indicator       { return x.price }
func (x *LPPLFitIndicator) UnstableBars() int               { return x.LPPLFitSeries.UnstableBars() }
func (x *LPPLFitIndicator) ResidualIndicator() Indicator    { return x.LPPLFitSeries.Residual() }
func (x *LPPLFitIndicator) Profile() LPPLCalibrationProfile { return x.LPPLFitSeries.Profile() }
func (x *LPPLFitIndicator) Value(index int) LPPLFit         { return x.LPPLFitSeries.Value(index) }
func (x *LPPLFitIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("LPPLFitIndicator").WithOrderedParameters(lpplProfileParameters(x.Profile())).
		AddComponent(x.price.serializationChild()).Build()
}

func lpplProfileParameters(profile LPPLCalibrationProfile) []ComponentParameter {
	return []ComponentParameter{
		{"window", profile.Window}, {"minM", descriptorNumberText(num.Double(profile.MinM))}, {"maxM", descriptorNumberText(num.Double(profile.MaxM))},
		{"mSteps", profile.MSteps}, {"minOmega", descriptorNumberText(num.Double(profile.MinOmega))}, {"maxOmega", descriptorNumberText(num.Double(profile.MaxOmega))},
		{"omegaSteps", profile.OmegaSteps}, {"minCriticalOffset", profile.MinCriticalOffset}, {"maxCriticalOffset", profile.MaxCriticalOffset},
		{"criticalOffsetStep", profile.CriticalOffsetStep}, {"maxEvaluations", profile.MaxEvaluations},
		{"minRSquared", descriptorNumberText(num.Double(profile.MinRSquared))},
	}
}

// LPPLResidualIndicator 是 LPPL 归一化预测残差的具名数值指标。
type LPPLResidualIndicator struct {
	Indicator
	fit *LPPLFitIndicator
}

func NewLPPLResidualIndicator(price Indicator, profiles ...LPPLCalibrationProfile) *LPPLResidualIndicator {
	fit := NewLPPLFitIndicator(price, profiles...)
	result := &LPPLResidualIndicator{Indicator: fit.ResidualIndicator(), fit: fit}
	result.Indicator.component = result.SerializationDescriptor()
	return result
}
func NewSeriesLPPLResidualIndicator(series *Series, profiles ...LPPLCalibrationProfile) *LPPLResidualIndicator {
	return NewLPPLResidualIndicator(series.Close(), profiles...)
}
func (x *LPPLResidualIndicator) FitIndicator() *LPPLFitIndicator { return x.fit }
func (x *LPPLResidualIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("LPPLResidualIndicator").WithOrderedParameters(lpplProfileParameters(x.fit.Profile())).
		AddComponent(x.fit.PriceIndicator().serializationChild()).Build()
}

type FractalHighIndicator struct{ Values[bool] }
type FractalLowIndicator struct{ Values[bool] }

// NewFractalHighIndicator 创建严格分形高点确认指标。
func NewFractalHighIndicator(source Indicator, preceding, following int) *FractalHighIndicator {
	return &FractalHighIndicator{source.FractalHighConfirmation(preceding, following)}
}

// NewFractalLowIndicator 创建严格分形低点确认指标。
func NewFractalLowIndicator(source Indicator, preceding, following int) *FractalLowIndicator {
	return &FractalLowIndicator{source.FractalLowConfirmation(preceding, following)}
}

// NewSeriesFractalHighIndicator 使用行情最高价创建严格分形高点确认指标。
func NewSeriesFractalHighIndicator(series *Series, preceding, following int) *FractalHighIndicator {
	return NewFractalHighIndicator(series.High(), preceding, following)
}

// NewSeriesFractalLowIndicator 使用行情最低价创建严格分形低点确认指标。
func NewSeriesFractalLowIndicator(series *Series, preceding, following int) *FractalLowIndicator {
	return NewFractalLowIndicator(series.Low(), preceding, following)
}

type RoofingFilterIndicator struct{ Indicator }
type SuperSmootherIndicator struct{ Indicator }

func NewRoofingFilterIndicator(source Indicator, highPassPeriod, lowPassPeriod int) *RoofingFilterIndicator {
	return &RoofingFilterIndicator{source.RoofingFilter(highPassPeriod, lowPassPeriod)}
}
func NewSeriesRoofingFilterIndicator(series *Series) *RoofingFilterIndicator {
	return &RoofingFilterIndicator{series.RoofingFilter()}
}
func NewSuperSmootherIndicator(source Indicator, period int) *SuperSmootherIndicator {
	return &SuperSmootherIndicator{source.SuperSmoother(period)}
}

// SwingPointMarkerIndicator 仅在已确认摆动点所在索引返回对应价格。
type SwingPointMarkerIndicator struct {
	Indicator
	Swing RecentSwingIndicator
}

func NewSwingPointMarkerIndicator(series *Series, swing RecentSwingIndicator) (*SwingPointMarkerIndicator, error) {
	if series == nil || swing == nil || swing.Indicator().series != series {
		return nil, errors.New("摆动点标记需要同一行情的有效摆动指标")
	}
	price := swing.PriceIndicator()
	marker := series.Map(swing.UnstableBars(), func(index int, _ Bar) num.Num {
		if index < swing.UnstableBars() || !slices.Contains(swing.SwingPointIndexesBetween(index, index), index) {
			return num.NaN()
		}
		return price.Value(index)
	})
	marker = indicatorWithOrderedDescriptor(marker, "SwingPointMarkerIndicator",
		[]ComponentParameter{{"unstableBars", swing.UnstableBars()}},
		swing.Indicator().serializationChild(), price.serializationChild())
	return &SwingPointMarkerIndicator{marker, swing}, nil
}

type SwingRetracementLevelIndicator struct {
	Indicator
	High, Low RecentSwingIndicator
	Ratio     num.Num
}

func NewSwingRetracementLevelIndicator(series *Series, ratio num.Num) *SwingRetracementLevelIndicator {
	if !finiteNumber(ratio) || ratio.Less(ratio.FromFloat(0)) || ratio.FromFloat(1).Less(ratio) {
		panic("回撤比例必须是零至一之间的有限数")
	}
	return &SwingRetracementLevelIndicator{Indicator: series.SwingRetracement(ratio), Ratio: ratio}
}
func NewSwingPairRetracementLevelIndicator(high, low RecentSwingIndicator, ratio num.Num) *SwingRetracementLevelIndicator {
	if high == nil || low == nil || !finiteNumber(ratio) || ratio.Less(ratio.FromFloat(0)) || ratio.FromFloat(1).Less(ratio) {
		panic("回撤级别需要高低摆动指标")
	}
	series := high.Indicator().series
	if low.Indicator().series != series {
		panic("回撤级别的高低摆动指标必须来自同一行情")
	}
	values := series.afterWarmup(max(high.UnstableBars(), low.UnstableBars()), func(index int) num.Num {
		highValue, lowValue := high.Value(index), low.Value(index)
		if !finiteNumber(highValue) || !finiteNumber(lowValue) {
			return num.NaN()
		}
		return lowValue.Add(ratio.Mul(highValue.Sub(lowValue)))
	})
	return &SwingRetracementLevelIndicator{Indicator: values, High: high, Low: low, Ratio: ratio}
}

type ADXIndicator struct{ Indicator }
type DXIndicator struct{ Indicator }
type PlusDIIndicator struct{ Indicator }
type MinusDIIndicator struct{ Indicator }
type PlusDMIndicator struct{ Indicator }
type MinusDMIndicator struct{ Indicator }

func NewADXIndicator(series *Series, periods ...int) *ADXIndicator {
	di, adx := 14, 14
	if len(periods) == 2 {
		di, adx = periods[0], periods[1]
	} else if len(periods) == 1 {
		di, adx = periods[0], periods[0]
	} else if len(periods) != 0 {
		panic("ADX 周期参数无效")
	}
	return &ADXIndicator{series.Directional(di, adx).ADX}
}
func NewDXIndicator(series *Series, barCount int) *DXIndicator {
	return &DXIndicator{series.Directional(barCount, barCount).DX}
}
func NewPlusDIIndicator(series *Series, barCount int) *PlusDIIndicator {
	return &PlusDIIndicator{series.Directional(barCount, barCount).PlusDI}
}
func NewMinusDIIndicator(series *Series, barCount int) *MinusDIIndicator {
	return &MinusDIIndicator{series.Directional(barCount, barCount).MinusDI}
}
func NewPlusDMIndicator(series *Series) *PlusDMIndicator {
	return &PlusDMIndicator{series.Directional(1, 1).PlusDM}
}
func NewMinusDMIndicator(series *Series) *MinusDMIndicator {
	return &MinusDMIndicator{series.Directional(1, 1).MinusDM}
}

type AroonUpIndicator struct{ Indicator }
type AroonDownIndicator struct{ Indicator }

func NewAroonUpIndicator(source Indicator, barCount int) *AroonUpIndicator {
	return &AroonUpIndicator{source.AroonUp(barCount)}
}
func NewSeriesAroonUpIndicator(series *Series, barCount int) *AroonUpIndicator {
	return &AroonUpIndicator{series.High().AroonUp(barCount)}
}
func NewAroonDownIndicator(source Indicator, barCount int) *AroonDownIndicator {
	return &AroonDownIndicator{source.AroonDown(barCount)}
}
func NewSeriesAroonDownIndicator(series *Series, barCount int) *AroonDownIndicator {
	return &AroonDownIndicator{series.Low().AroonDown(barCount)}
}

type UpTrendIndicator struct{ Values[bool] }
type DownTrendIndicator struct{ Values[bool] }

func NewUpTrendIndicator(series *Series, unstableBars int, strength ...float64) *UpTrendIndicator {
	if unstableBars < 1 || len(strength) > 1 {
		panic("上涨趋势参数无效")
	}
	threshold := 25.0
	if len(strength) == 1 {
		threshold = strength[0]
	}
	values := series.Directional(unstableBars, unstableBars).Trend(true, prototypeNumber(series.Bar(0).Close, threshold))
	values = values.withSerializationDescriptor(NewComponentDescriptorBuilder().WithType("UpTrendIndicator").WithOrderedParameters([]ComponentParameter{
		{"unstableBars", unstableBars}, {"strengthThreshold", descriptorNumberText(prototypeNumber(series.Bar(0).Close, threshold))},
	}).Build())
	return &UpTrendIndicator{values}
}
func NewDownTrendIndicator(series *Series, unstableBars int, strength ...float64) *DownTrendIndicator {
	if unstableBars < 1 || len(strength) > 1 {
		panic("下跌趋势参数无效")
	}
	threshold := 25.0
	if len(strength) == 1 {
		threshold = strength[0]
	}
	values := series.Directional(unstableBars, unstableBars).Trend(false, prototypeNumber(series.Bar(0).Close, threshold))
	values = values.withSerializationDescriptor(NewComponentDescriptorBuilder().WithType("DownTrendIndicator").WithOrderedParameters([]ComponentParameter{
		{"unstableBars", unstableBars}, {"strengthThreshold", descriptorNumberText(prototypeNumber(series.Bar(0).Close, threshold))},
	}).Build())
	return &DownTrendIndicator{values}
}

// MACDHistogramMode 指定 MACD 直方图的计算极性。
type MACDHistogramMode uint8

const (
	MACDMinusSignal MACDHistogramMode = iota
	SignalMinusMACD
)

func (m MACDHistogramMode) Compute(macdValue, signalValue num.Num) num.Num {
	if m == SignalMinusMACD {
		return signalValue.Sub(macdValue)
	}
	return macdValue.Sub(signalValue)
}

type MACDVMomentumStateIndicator struct{ Values[MACDVMomentumState] }

func NewMACDVMomentumStateIndicator(source Indicator, profile ...MACDVMomentumProfile) *MACDVMomentumStateIndicator {
	if len(profile) > 1 {
		panic("MACD-V 动量状态最多提供一个配置")
	}
	selected := DefaultMACDVMomentumProfile()
	if len(profile) == 1 {
		selected = profile[0]
	}
	values := source.MomentumStates(selected)
	values = values.withSerializationDescriptor(NewComponentDescriptorBuilder().WithType("MACDVMomentumStateIndicator").
		WithOrderedParameters([]ComponentParameter{
			{"positiveRangeThreshold", descriptorNumberText(selected.PositiveRange)},
			{"positiveRiskThreshold", descriptorNumberText(selected.PositiveRisk)},
			{"negativeRangeThreshold", descriptorNumberText(selected.NegativeRange)},
			{"negativeRiskThreshold", descriptorNumberText(selected.NegativeRisk)},
		}).AddComponent(source.serializationChild()).Build())
	return &MACDVMomentumStateIndicator{values}
}

type VolatilityNormalizedMACDIndicator struct{ MACDLines }

func NewVolatilityNormalizedMACDIndicator(source Indicator, fast, slow, period, signal int, scale num.Num) *VolatilityNormalizedMACDIndicator {
	return &VolatilityNormalizedMACDIndicator{source.VolatilityNormalizedMACD(fast, slow, period, signal, scale)}
}

type DeMarkPivotPointIndicator struct{ *PivotPointIndicator }
type FibonacciReversalIndicator struct{ Indicator }
type StandardReversalIndicator struct{ Indicator }

func NewDeMarkPivotPointIndicator(series *Series, level PivotTimeLevel) *DeMarkPivotPointIndicator {
	return &DeMarkPivotPointIndicator{series.DeMarkPivotPoints(level)}
}
func NewFibonacciReversalIndicator(pivot *PivotPointIndicator, factor float64, direction FibonacciDirection) *FibonacciReversalIndicator {
	return &FibonacciReversalIndicator{pivot.Fibonacci(factor, direction)}
}
func NewStandardReversalIndicator(pivot *PivotPointIndicator, level PivotLevel) *StandardReversalIndicator {
	return &StandardReversalIndicator{pivot.Standard(level)}
}

// NewChainRule 构造以 initial 为起点串联各链节的规则。
func NewChainRule(initial Rule, links ...ChainLink) Rule { return initial.Chain(links...) }

// IsRisingRule 判断指标窗口内的上涨比例是否达到强度要求。
func IsRisingRule(indicator Indicator, barCount int, strength ...float64) Rule {
	return indicatorTrendRule(indicator, barCount, strength, true)
}

// IsFallingRule 判断指标窗口内的下跌比例是否达到强度要求。
func IsFallingRule(indicator Indicator, barCount int, strength ...float64) Rule {
	return indicatorTrendRule(indicator, barCount, strength, false)
}

func indicatorTrendRule(indicator Indicator, barCount int, strength []float64, rising bool) Rule {
	if indicator.series == nil || len(strength) > 1 {
		panic("趋势规则需要有效指标和最多一个强度参数")
	}
	selected := 1.0
	if len(strength) == 1 {
		selected = strength[0]
	}
	if rising {
		return indicator.Rising(barCount, selected)
	}
	return indicator.Falling(barCount, selected)
}

// RiskRewardRatioRule 检查价格、止损与目标是否满足最低盈亏比。
func RiskRewardRatioRule(price, stop, target Indicator, bullish bool, minimum num.Num) Rule {
	side := Buy
	if !bullish {
		side = Sell
	}
	return price.RiskReward(stop, target, side, minimum)
}

// JustOnceRule 只在首次满足规则时返回真。
func JustOnceRule(rule Rule) Rule { return rule.JustOnce() }

// EdgeHealthyRule 检查优势及其衰减斜率是否健康。
func EdgeHealthyRule(edge Indicator, arguments ...Indicator) Rule {
	if len(arguments) == 0 {
		return edge.EdgeHealthy(edge)
	}
	return edge.EdgeHealthy(arguments[0], arguments[1:]...)
}

// StopLossPriceModel 根据持仓计算初始止损价。
type StopLossPriceModel interface {
	StopPrice(series *Series, position Position) (num.Num, bool)
}

// StopGainPriceModel 根据持仓计算初始止盈价。
type StopGainPriceModel interface {
	StopPrice(series *Series, position Position) (num.Num, bool)
}
