package ta

import (
	"errors"
	"math"

	"github.com/biuware/ta4go/num"
)

// KalmanNoiseIndicator 将输入值缩放为卡尔曼滤波的正噪声方差。
type KalmanNoiseIndicator struct{ Indicator }

// NewKalmanNoiseIndicator 使用给定缩放系数创建噪声指标，默认系数为一。
func NewKalmanNoiseIndicator(source Indicator, scaling ...num.Num) (*KalmanNoiseIndicator, error) {
	if source.series == nil {
		return nil, errors.New("噪声输入指标不能为空")
	}
	scale := num.Int(1)
	if len(scaling) > 1 {
		return nil, errors.New("噪声缩放系数只能提供一个")
	}
	if len(scaling) == 1 {
		scale = scaling[0]
	}
	if !num.Int(0).Less(scale) {
		return nil, errors.New("噪声缩放系数必须为正数")
	}
	return &KalmanNoiseIndicator{source.KalmanNoise(scale)}, nil
}

// ConstantKalmanNoiseIndicator 创建固定噪声方差指标。
func ConstantKalmanNoiseIndicator(series *Series, value num.Num) (*KalmanNoiseIndicator, error) {
	if series == nil || series.Len() == 0 {
		return nil, errors.New("固定噪声指标需要非空行情序列")
	}
	if !num.Int(0).Less(value) {
		return nil, errors.New("固定噪声方差必须为正数")
	}
	indicator := series.Constant(value)
	return &KalmanNoiseIndicator{indicator}, nil
}

// KalmanFilterIndicator 是标量卡尔曼滤波值的具名指标。
type KalmanFilterIndicator struct{ Indicator }

// NewKalmanFilterIndicator 使用默认噪声方差创建标量卡尔曼滤波指标。
func NewKalmanFilterIndicator(source Indicator) (*KalmanFilterIndicator, error) {
	if source.series == nil {
		return nil, errors.New("卡尔曼滤波需要有效输入指标")
	}
	return &KalmanFilterIndicator{source.KalmanFilter()}, nil
}

// NewKalmanFilterIndicatorWithVariances 使用给定过程噪声与测量噪声创建滤波指标。
func NewKalmanFilterIndicatorWithVariances(source Indicator, processNoise, measurementNoise float64) (*KalmanFilterIndicator, error) {
	if source.series == nil {
		return nil, errors.New("卡尔曼滤波需要有效输入指标")
	}
	if !(processNoise > 0) || math.IsInf(processNoise, 0) || !(measurementNoise > 0) || math.IsInf(measurementNoise, 0) {
		return nil, errors.New("过程噪声与测量噪声必须为有限正数")
	}
	prototype := num.Int(0)
	if source.series.Len() > 0 {
		prototype = source.series.Bar(0).Close
	}
	return &KalmanFilterIndicator{source.KalmanWith(
		source.series.Constant(barNumFromFloat(prototype, processNoise)),
		source.series.Constant(barNumFromFloat(prototype, measurementNoise)))}, nil
}

// NewKalmanFilterIndicatorWithNoise 使用动态噪声指标创建滤波指标。
func NewKalmanFilterIndicatorWithNoise(source Indicator, process, measurement *KalmanNoiseIndicator) (*KalmanFilterIndicator, error) {
	if source.series == nil || process == nil || measurement == nil || process.series != source.series || measurement.series != source.series {
		return nil, errors.New("观测值、过程噪声与测量噪声必须属于同一行情序列")
	}
	return &KalmanFilterIndicator{source.KalmanWith(process.Indicator, measurement.Indicator)}, nil
}

// KinematicKalmanFilterIndicator 是恒定速度卡尔曼位置滤波指标。
type KinematicKalmanFilterIndicator struct {
	Indicator
	state KinematicForecastStateIndicator
}

func NewKinematicKalmanFilterIndicator(source Indicator, variances ...float64) (*KinematicKalmanFilterIndicator, error) {
	if source.series == nil {
		return nil, errors.New("运动学卡尔曼滤波需要有效输入指标")
	}
	var state KinematicForecastStateIndicator
	var err error
	if len(variances) == 0 {
		state, err = NewDefaultKinematicKalmanForecastStateIndicator(source)
	} else if len(variances) == 2 {
		state, err = NewKinematicKalmanForecastStateIndicator(source, variances[0], variances[1])
	} else {
		return nil, errors.New("运动学卡尔曼滤波需要零个或两个噪声方差")
	}
	if err != nil {
		return nil, err
	}
	return newKinematicKalmanFilterFromState(state)
}

func NewKinematicKalmanFilterIndicatorWithNoise(source Indicator, process, measurement *KalmanNoiseIndicator) (*KinematicKalmanFilterIndicator, error) {
	if source.series == nil || process == nil || measurement == nil || process.series != source.series || measurement.series != source.series {
		return nil, errors.New("观测值、过程噪声与测量噪声必须属于同一行情序列")
	}
	state, err := NewKinematicKalmanForecastStateIndicatorWithNoise(source, process.Indicator, measurement.Indicator)
	if err != nil {
		return nil, err
	}
	return newKinematicKalmanFilterFromState(state)
}

func newKinematicKalmanFilterFromState(state KinematicForecastStateIndicator) (*KinematicKalmanFilterIndicator, error) {
	if state == nil {
		return nil, errors.New("运动学卡尔曼状态不能为空")
	}
	var series *Series
	if provider, ok := state.(interface{ Series() *Series }); ok {
		series = provider.Series()
	}
	if series == nil {
		return nil, errors.New("运动学卡尔曼状态必须公开行情序列")
	}
	values := series.Map(state.UnstableBars(), func(i int, _ Bar) num.Num {
		s := state.KinematicStateValue(i)
		if s.Stable && s.SourceIndex == i {
			return s.Position
		}
		return num.NaN()
	})
	if serializable, ok := state.(interface{ SerializationDescriptor() *ComponentDescriptor }); ok {
		values = indicatorWithOrderedDescriptor(values, "KinematicKalmanFilterIndicator", nil, serializable.SerializationDescriptor())
	}
	return &KinematicKalmanFilterIndicator{Indicator: values, state: state}, nil
}

// Forecast 复用同一状态源生成持有期为 horizon 的价格预测指标。
func (x *KinematicKalmanFilterIndicator) Forecast(horizon ...int) (*KinematicKalmanPriceForecastIndicator, error) {
	distance := 1
	if len(horizon) > 1 {
		return nil, errors.New("预测持有期只能提供一个")
	}
	if len(horizon) == 1 {
		distance = horizon[0]
	}
	return NewKinematicKalmanPriceForecastIndicator(x.state, distance)
}

// CorrentropyKalmanWeightIndicator 表示相关熵卡尔曼滤波的测量侧核权重。
type CorrentropyKalmanWeightIndicator struct{ Indicator }

// CorrentropyKalmanResidualIndicator 表示观测值与相关熵估计值之差。
type CorrentropyKalmanResidualIndicator struct{ Indicator }

// CorrentropyKalmanFilterIndicator 共享估计、残差和测量权重三条视图。
type CorrentropyKalmanFilterIndicator struct {
	Indicator
	result CorrentropyResult
}

// NewCorrentropyKalmanFilterIndicator 使用动态过程噪声、测量噪声和核带宽创建滤波器。
func NewCorrentropyKalmanFilterIndicator(source, process, measurement Indicator, bandwidth num.Num) (*CorrentropyKalmanFilterIndicator, error) {
	if source.series == nil || process.series != source.series || measurement.series != source.series {
		return nil, errors.New("观测值、过程噪声与测量噪声必须属于同一行情序列")
	}
	if !num.Int(0).Less(bandwidth) {
		return nil, errors.New("核带宽必须为正数")
	}
	result := source.CorrentropyKalman(process, measurement, bandwidth)
	filterDescriptor := NewComponentDescriptorBuilder().WithType("CorrentropyKalmanFilterIndicator").
		WithOrderedParameters([]ComponentParameter{{"kernelBandwidth", descriptorNumberText(bandwidth)}}).
		AddComponent(source.serializationChild()).AddComponent(process.serializationChild()).
		AddComponent(measurement.serializationChild()).Build()
	result.Estimate.component = filterDescriptor
	result.Residual.component = NewComponentDescriptorBuilder().WithType("CorrentropyKalmanResidualIndicator").
		AddComponent(filterDescriptor).Build()
	result.Weight.component = NewComponentDescriptorBuilder().WithType("CorrentropyKalmanWeightIndicator").
		AddComponent(filterDescriptor).Build()
	return &CorrentropyKalmanFilterIndicator{Indicator: result.Estimate, result: result}, nil
}

func (x *CorrentropyKalmanFilterIndicator) Residual() *CorrentropyKalmanResidualIndicator {
	return &CorrentropyKalmanResidualIndicator{x.result.Residual}
}

func (x *CorrentropyKalmanFilterIndicator) MeasurementWeight() *CorrentropyKalmanWeightIndicator {
	return &CorrentropyKalmanWeightIndicator{x.result.Weight}
}

// GatorOscillatorIndicator 表示鳄鱼振荡器的上、下直方图分支。
type GatorOscillatorIndicator struct {
	Indicator
	jaw, teeth, lips Indicator
	upperHistogram   bool
}

func NewGatorOscillatorIndicator(jaw, teeth, lips Indicator, upper bool) (*GatorOscillatorIndicator, error) {
	if jaw.series == nil || teeth.series != jaw.series || lips.series != jaw.series {
		return nil, errors.New("鳄鱼振荡器的颌、齿、唇指标必须来自同一行情序列")
	}
	gator := NewGator(jaw, teeth, lips)
	line := gator.Lower
	if upper {
		line = gator.Upper
	}
	line = indicatorWithOrderedDescriptor(line, "GatorOscillatorIndicator",
		[]ComponentParameter{{"upperHistogram", upper}},
		jaw.serializationChild(), teeth.serializationChild(), lips.serializationChild())
	return &GatorOscillatorIndicator{Indicator: line, jaw: jaw, teeth: teeth, lips: lips, upperHistogram: upper}, nil
}

func GatorUpperIndicator(jaw, teeth, lips Indicator) (*GatorOscillatorIndicator, error) {
	return NewGatorOscillatorIndicator(jaw, teeth, lips, true)
}
func GatorLowerIndicator(jaw, teeth, lips Indicator) (*GatorOscillatorIndicator, error) {
	return NewGatorOscillatorIndicator(jaw, teeth, lips, false)
}
func NewSeriesGatorOscillator(series *Series, upper bool) *GatorOscillatorIndicator {
	gator := series.Gator()
	indicator, err := NewGatorOscillatorIndicator(gator.Jaw, gator.Teeth, gator.Lips, upper)
	if err != nil {
		panic(err)
	}
	return indicator
}

func (x *GatorOscillatorIndicator) IsUpperHistogram() bool    { return x.upperHistogram }
func (x *GatorOscillatorIndicator) JawIndicator() Indicator   { return x.jaw }
func (x *GatorOscillatorIndicator) TeethIndicator() Indicator { return x.teeth }
func (x *GatorOscillatorIndicator) LipsIndicator() Indicator  { return x.lips }

// SimpleLinearRegressionType 指定线性回归输出分量。
type SimpleLinearRegressionType uint8

const (
	RegressionY SimpleLinearRegressionType = iota
	RegressionSlope
	RegressionIntercept
)

// SimpleLinearRegressionIndicator 返回滚动线性回归的拟合值、斜率或截距。
type SimpleLinearRegressionIndicator struct {
	Indicator
	source   Indicator
	barCount int
	kind     SimpleLinearRegressionType
}

func NewSimpleLinearRegressionIndicator(source Indicator, barCount int, kind ...SimpleLinearRegressionType) (*SimpleLinearRegressionIndicator, error) {
	if source.series == nil {
		return nil, errors.New("线性回归需要有效输入指标")
	}
	if barCount < 1 {
		return nil, errors.New("线性回归窗口必须为正数")
	}
	selected := RegressionY
	if len(kind) > 1 {
		return nil, errors.New("线性回归输出类型只能指定一次")
	}
	if len(kind) == 1 {
		selected = kind[0]
	}
	if selected > RegressionIntercept {
		return nil, errors.New("线性回归输出类型无效")
	}
	regression := source.Regression(barCount)
	line := regression.Line
	switch selected {
	case RegressionSlope:
		line = regression.Slope
	case RegressionIntercept:
		line = regression.Intercept
	}
	typeName := "Y"
	if selected == RegressionSlope {
		typeName = "SLOPE"
	} else if selected == RegressionIntercept {
		typeName = "INTERCEPT"
	}
	line = indicatorWithOrderedDescriptor(line, "SimpleLinearRegressionIndicator",
		[]ComponentParameter{{"barCount", barCount}, {"type", typeName}}, source.serializationChild())
	return &SimpleLinearRegressionIndicator{Indicator: line, source: source, barCount: barCount, kind: selected}, nil
}

func (x *SimpleLinearRegressionIndicator) BarCount() int { return x.barCount }
func (x *SimpleLinearRegressionIndicator) Type() SimpleLinearRegressionType {
	return x.kind
}

// RegimeSegmentedCorrelationIndicator 按布尔状态筛选样本后计算滚动皮尔逊相关。
type RegimeSegmentedCorrelationIndicator struct{ Indicator }

func NewRegimeSegmentedCorrelationIndicator(first, second Indicator, regime Values[bool], barCount int) (*RegimeSegmentedCorrelationIndicator, error) {
	if first.series == nil || second.series != first.series || regime.series != first.series {
		return nil, errors.New("分段相关指标必须来自同一行情序列")
	}
	if barCount < 2 {
		return nil, errors.New("分段相关窗口必须至少为二")
	}
	return &RegimeSegmentedCorrelationIndicator{first.RegimeCorrelation(second, regime, barCount)}, nil
}

// DynamicTimeWarpingDistanceIndicator 是动态时间规整距离的具名包装。
type DynamicTimeWarpingDistanceIndicator struct{ Indicator }

func NewDynamicTimeWarpingDistanceIndicator(first, second Indicator, barCount int, config ...DTWConfig) (*DynamicTimeWarpingDistanceIndicator, error) {
	if first.series == nil || second.series != first.series {
		return nil, errors.New("动态时间规整的两个指标必须来自同一行情序列")
	}
	if barCount < 1 {
		return nil, errors.New("动态时间规整窗口必须为正数")
	}
	selected := DTWConfig{}
	if len(config) > 1 {
		return nil, errors.New("动态时间规整配置只能提供一个")
	}
	if len(config) == 1 {
		selected = config[0]
	}
	return &DynamicTimeWarpingDistanceIndicator{first.DynamicTimeWarping(second, barCount, selected)}, nil
}

// EventSynchronizationIndicator 是事件同步 F1 指标的具名别名。
type EventSynchronizationIndicator = EventWindow

func NewEventSynchronizationIndicator(predicted, reference Values[bool], barCount int, tolerances ...int) (*EventSynchronizationIndicator, error) {
	if predicted.series == nil || reference.series != predicted.series {
		return nil, errors.New("事件同步的预测与参考指标必须来自同一行情序列")
	}
	if barCount < 1 {
		return nil, errors.New("事件同步窗口必须为正数")
	}
	lead, lag := 0, 0
	switch len(tolerances) {
	case 0:
	case 1:
		lead, lag = tolerances[0], tolerances[0]
	case 2:
		lead, lag = tolerances[0], tolerances[1]
	default:
		return nil, errors.New("事件同步容差需要一个或两个值")
	}
	if lead < 0 || lag < 0 {
		return nil, errors.New("事件同步容差不能为负")
	}
	window := EventSynchronization(predicted, reference, barCount, lead, lag)
	return &window, nil
}

// AroonFacade 集中暴露阿隆上升线、下降线与振荡器。
type AroonFacade struct{ Up, Down, Oscillator NumericIndicator }

func NewAroonFacade(series *Series, barCount int) (*AroonFacade, error) {
	if series == nil {
		return nil, errors.New("阿隆门面需要有效行情序列")
	}
	if barCount < 1 {
		return nil, errors.New("阿隆周期必须为正数")
	}
	a := series.Aroon(barCount)
	return &AroonFacade{OfNumericIndicator(a.Up), OfNumericIndicator(a.Down), OfNumericIndicator(a.Oscillator)}, nil
}

// AroonOscillatorIndicator 表示阿隆上升线与下降线之差。
type AroonOscillatorIndicator struct {
	Indicator
	barCount int
	up, down Indicator
}

func NewAroonOscillatorIndicator(series *Series, barCount int) (*AroonOscillatorIndicator, error) {
	if series == nil || barCount < 1 {
		return nil, errors.New("阿隆振荡器需要有效行情序列和正周期")
	}
	a := series.Aroon(barCount)
	return &AroonOscillatorIndicator{a.Oscillator, barCount, a.Up, a.Down}, nil
}

func (x *AroonOscillatorIndicator) UpIndicator() Indicator   { return x.up }
func (x *AroonOscillatorIndicator) DownIndicator() Indicator { return x.down }
func (x *AroonOscillatorIndicator) BarCount() int            { return x.barCount }

// 常见独立指标包装；计算直接委托给已验证的核心方法。
type ATRIndicator struct{ Indicator }

func NewATRIndicator(series *Series, barCount int) *ATRIndicator {
	return &ATRIndicator{series.ATR(barCount)}
}

type BollingerBandsMiddleIndicator struct{ Indicator }
type BollingerBandsUpperIndicator struct{ Indicator }
type BollingerBandsLowerIndicator struct{ Indicator }
type BollingerBandWidthIndicator struct{ Indicator }
type PercentBIndicator struct{ Indicator }

type BollingerBandFacade struct {
	Middle, Upper, Lower, Width, PercentB Indicator
}

func NewBollingerBandFacade(source Indicator, barCount int, multiplier num.Num) (*BollingerBandFacade, error) {
	if source.series == nil || barCount < 1 || !num.Int(0).Less(multiplier) {
		return nil, errors.New("布林带需要有效行情、正窗口和正倍数")
	}
	bands := source.Bollinger(barCount, multiplier)
	return &BollingerBandFacade{bands.Middle, bands.Upper, bands.Lower, bands.Width, bands.PercentB}, nil
}

type DonchianChannelUpperIndicator struct{ Indicator }
type DonchianChannelMiddleIndicator struct{ Indicator }
type DonchianChannelLowerIndicator struct{ Indicator }
type DonchianChannelFacade struct{ Lower, Middle, Upper Indicator }

func NewDonchianChannelFacade(series *Series, barCount int) (*DonchianChannelFacade, error) {
	if series == nil || barCount < 1 {
		return nil, errors.New("唐奇安通道需要有效行情和正窗口")
	}
	channel := series.Donchian(barCount)
	return &DonchianChannelFacade{channel.Lower, channel.Middle, channel.Upper}, nil
}

type KeltnerChannelUpperIndicator struct{ Indicator }
type KeltnerChannelMiddleIndicator struct{ Indicator }
type KeltnerChannelLowerIndicator struct{ Indicator }
type KeltnerChannelFacade struct{ Lower, Middle, Upper Indicator }

func NewKeltnerChannelFacade(series *Series, barCount, atrPeriod int, multiplier num.Num) (*KeltnerChannelFacade, error) {
	if series == nil || barCount < 1 || atrPeriod < 1 || !num.Int(0).Less(multiplier) {
		return nil, errors.New("肯特纳通道需要有效行情、正窗口、正 ATR 周期和正倍数")
	}
	channel := series.Keltner(barCount, atrPeriod, multiplier)
	return &KeltnerChannelFacade{channel.Lower, channel.Middle, channel.Upper}, nil
}

type IchimokuTenkanSenIndicator struct{ Indicator }
type IchimokuKijunSenIndicator struct{ Indicator }
type IchimokuSenkouSpanAIndicator struct{ Indicator }
type IchimokuSenkouSpanBIndicator struct{ Indicator }
type IchimokuChikouSpanIndicator struct{ Indicator }
type IchimokuFacade struct{ Tenkan, Kijun, SenkouA, SenkouB, Chikou Indicator }

func NewIchimokuFacade(series *Series) *IchimokuFacade {
	value := series.Ichimoku()
	return &IchimokuFacade{value.Tenkan, value.Kijun, value.SenkouA, value.SenkouB, value.Chikou}
}

type SuperTrendUpperBandIndicator struct{ Indicator }
type SuperTrendLowerBandIndicator struct{ Indicator }
type SuperTrendIndicator struct {
	Indicator
	UpperBand, LowerBand Indicator
}

func NewSuperTrendIndicator(series *Series, atrPeriod int, multiplier num.Num) (*SuperTrendIndicator, error) {
	if series == nil || atrPeriod < 1 || !num.Int(0).Less(multiplier) {
		return nil, errors.New("超级趋势需要有效行情、正 ATR 周期和正倍数")
	}
	value := series.SuperTrend(atrPeriod, multiplier)
	return &SuperTrendIndicator{Indicator: value.Line, UpperBand: value.Upper, LowerBand: value.Lower}, nil
}

type ZigZagPivotHighIndicator struct{ Values[bool] }
type ZigZagPivotLowIndicator struct{ Values[bool] }

func NewZigZagPivotHighIndicator(state *ZigZagIndicator) (*ZigZagPivotHighIndicator, error) {
	if state == nil || state.series == nil {
		return nil, errors.New("ZigZag 枢轴指标需要有效状态")
	}
	values := state.PivotHighs()
	values = values.withSerializationDescriptor(NewComponentDescriptorBuilder().WithType("ZigZagPivotHighIndicator").
		AddComponent(state.SerializationDescriptor()).Build())
	return &ZigZagPivotHighIndicator{values}, nil
}
func NewZigZagPivotLowIndicator(state *ZigZagIndicator) (*ZigZagPivotLowIndicator, error) {
	if state == nil || state.series == nil {
		return nil, errors.New("ZigZag 枢轴指标需要有效状态")
	}
	values := state.PivotLows()
	values = values.withSerializationDescriptor(NewComponentDescriptorBuilder().WithType("ZigZagPivotLowIndicator").
		AddComponent(state.SerializationDescriptor()).Build())
	return &ZigZagPivotLowIndicator{values}, nil
}

type RenkoUpIndicator struct{ Values[bool] }
type RenkoDownIndicator struct{ Values[bool] }
type RenkoXIndicator struct{ Values[bool] }

func NewRenkoUpIndicator(source Indicator, pointSize float64, brickCount int) *RenkoUpIndicator {
	values := source.RenkoUp(pointSize, brickCount)
	values.component = NewComponentDescriptorBuilder().WithType("RenkoUpIndicator").WithOrderedParameters([]ComponentParameter{{"brickCount", brickCount}}).Build()
	return &RenkoUpIndicator{values}
}
func NewRenkoDownIndicator(source Indicator, pointSize float64, brickCount int) *RenkoDownIndicator {
	values := source.RenkoDown(pointSize, brickCount)
	values.component = NewComponentDescriptorBuilder().WithType("RenkoDownIndicator").WithOrderedParameters([]ComponentParameter{{"brickCount", brickCount}}).Build()
	return &RenkoDownIndicator{values}
}
func NewRenkoXIndicator(source Indicator, pointSize float64, brickCount int) *RenkoXIndicator {
	values := source.RenkoX(pointSize, brickCount)
	values.component = NewComponentDescriptorBuilder().WithType("RenkoXIndicator").WithOrderedParameters([]ComponentParameter{{"brickCount", brickCount}}).Build()
	return &RenkoXIndicator{values}
}
