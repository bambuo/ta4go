// Package strategies 提供常用策略构建器。
package strategies

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func checkSeries(series *ta.Series) error {
	if series == nil {
		return errors.New("行情序列不能为空")
	}
	return nil
}

func constant(series *ta.Series, value int64) ta.Indicator {
	return series.Constant(num.Int(value))
}

// BuildADXStrategy 创建 ADXStrategy。
func BuildADXStrategy(series *ta.Series) ta.Strategy {
	if err := checkSeries(series); err != nil {
		panic(err)
	}
	closePrice := series.Close()
	sma := closePrice.SMA(50)
	directional := series.Directional(14, 14)
	adxOver20 := directional.ADX.Over(constant(series, 20))
	entry := adxOver20.And(directional.PlusDI.CrossedUp(directional.MinusDI)).And(closePrice.Over(sma))
	exit := adxOver20.And(directional.PlusDI.CrossedDown(directional.MinusDI)).And(closePrice.Under(sma))
	return ta.Strategy{Name: "ADXStrategy", Entry: entry, Exit: exit, Unstable: 14}
}

// BuildCCICorrectionStrategy 创建 CCICorrectionStrategy。
func BuildCCICorrectionStrategy(series *ta.Series) ta.Strategy {
	if err := checkSeries(series); err != nil {
		panic(err)
	}
	longCCI, shortCCI := series.CCI(200), series.CCI(5)
	plus100, minus100 := constant(series, 100), constant(series, -100)
	entry := longCCI.Over(plus100).And(shortCCI.Under(minus100))
	exit := longCCI.Under(minus100).And(shortCCI.Over(plus100))
	return ta.Strategy{Name: "CCICorrectionStrategy", Entry: entry, Exit: exit, Unstable: 5}
}

// BuildGlobalExtremaStrategy 创建 GlobalExtremaStrategy。
func BuildGlobalExtremaStrategy(series *ta.Series) ta.Strategy {
	if err := checkSeries(series); err != nil {
		panic(err)
	}
	closePrice := series.Close()
	const barsPerWeek = 12 * 24 * 7
	weekHigh := series.High().Highest(barsPerWeek)
	weekLow := series.Low().Lowest(barsPerWeek)
	downWeek := ta.OfNumericIndicator(weekLow).MultipliedBy(1.004).Indicator
	upWeek := ta.OfNumericIndicator(weekHigh).MultipliedBy(0.996).Indicator
	return ta.Strategy{Name: "GlobalExtremaStrategy", Entry: closePrice.Under(downWeek), Exit: closePrice.Over(upWeek)}
}

// BuildMovingMomentumStrategy 创建 MovingMomentumStrategy。
func BuildMovingMomentumStrategy(series *ta.Series) ta.Strategy {
	if err := checkSeries(series); err != nil {
		panic(err)
	}
	closePrice := series.Close()
	shortEMA, longEMA := closePrice.EMA(9), closePrice.EMA(26)
	stochasticK := series.StochasticOscillatorK(14)
	macd := closePrice.MACD(9, 26)
	emaMacd := macd.EMA(18)
	entry := shortEMA.Over(longEMA).And(stochasticK.CrossedDown(constant(series, 20))).And(macd.Over(emaMacd))
	exit := shortEMA.Under(longEMA).And(stochasticK.CrossedUp(constant(series, 80))).And(macd.Under(emaMacd))
	return ta.Strategy{Name: "MovingMomentumStrategy", Entry: entry, Exit: exit}
}

// BuildRSI2Strategy 创建 RSI2Strategy。
func BuildRSI2Strategy(series *ta.Series) ta.Strategy {
	if err := checkSeries(series); err != nil {
		panic(err)
	}
	closePrice := series.Close()
	shortSMA, longSMA := closePrice.SMA(5), closePrice.SMA(200)
	rsi := closePrice.RSI(2)
	entry := shortSMA.Over(longSMA).And(rsi.CrossedDown(constant(series, 5))).And(shortSMA.Over(closePrice))
	exit := shortSMA.Under(longSMA).And(rsi.CrossedUp(constant(series, 95))).And(shortSMA.Under(closePrice))
	return ta.Strategy{Name: "RSI2Strategy", Entry: entry, Exit: exit}
}

// BuildUnstableIndicatorStrategy 创建 UnstableIndicatorStrategy。
func BuildUnstableIndicatorStrategy(series *ta.Series) ta.Strategy {
	if err := checkSeries(series); err != nil {
		panic(err)
	}
	closePrice := series.Close()
	sma := ta.UnstableIndicator(closePrice.SMA(3), 2)
	return ta.Strategy{Entry: closePrice.CrossedUp(sma), Exit: closePrice.CrossedDown(sma), Unstable: 3}
}

// BuildNetMomentumStrategy 创建 NetMomentumStrategy。
func BuildNetMomentumStrategy(series *ta.Series) ta.Strategy {
	if err := checkSeries(series); err != nil {
		panic(err)
	}
	closePrice := series.Close()
	rsi := closePrice.RSI(14)
	rsiMomentum := ta.NewRSINetMomentumIndicator(rsi, 200)
	entry := rsiMomentum.Indicator.CrossedUp(constant(series, 0))
	exit := rsiMomentum.Indicator.CrossedDown(constant(series, 0))
	return ta.Strategy{Name: "NetMomentumStrategy", Entry: entry, Exit: exit}
}

// BuildMACDVMomentumStateStrategy 创建 MACDVMomentumStateStrategy。
func BuildMACDVMomentumStateStrategy(series *ta.Series) ta.Strategy {
	if err := checkSeries(series); err != nil {
		panic(err)
	}
	const fastEMA, slowEMA, atrPeriod, signalPeriod = 12, 26, 26, 9
	profile := ta.MACDVMomentumProfile{PositiveRange: num.Int(25), PositiveRisk: num.Int(80), NegativeRange: num.Int(-25), NegativeRisk: num.Int(-80)}
	closePrice := series.Close()
	macDV := ta.NewVolatilityNormalizedMACDIndicator(closePrice, fastEMA, slowEMA, atrPeriod, signalPeriod, num.Int(100))
	signalLine := macDV.Line.SMA(signalPeriod)
	histogram := ta.OfNumericIndicator(macDV.Line).Minus(ta.OfNumericIndicator(signalLine)).Indicator
	states := macDV.Line.MomentumStates(profile)
	bullish := ta.MomentumStateRule(states, ta.MomentumRallyingOrRetracing).Or(ta.MomentumStateRule(states, ta.MomentumHighRisk))
	bearish := ta.MomentumStateRule(states, ta.MomentumReboundingOrReversing).Or(ta.MomentumStateRule(states, ta.MomentumLowRisk))
	entry := macDV.Line.CrossedUp(signalLine).And(histogram.Over(constant(series, 0))).And(bullish)
	exit := macDV.Line.CrossedDown(signalLine).Or(histogram.Under(constant(series, 0))).Or(bearish)
	return ta.Strategy{Name: "MACDVMomentumStateStrategy", Entry: entry, Exit: exit, Unstable: macDV.Line.UnstableBars()}
}

// BuildHighRewardElliottSettings 保存 HighRewardElliottWaveStrategy 的阈值与风险设置。
type HighRewardElliottSettings struct {
	ForecastSettings        ta.EmpiricalForecastSettings
	MinimumPhaseProbability float64
	FixedStopLossPercentage float64
	ProfitTargetPercentage  float64
	TrailingStopPercentage  float64
	TrailingLookbackBars    int
	ATRBarCount             int
	ATRMultiplier           float64
	MaximumHoldingBars      int
}

// DefaultHighRewardElliottSettings 返回一分钟或五分钟行情的默认设置。
func DefaultHighRewardElliottSettings() HighRewardElliottSettings {
	return HighRewardElliottSettings{
		ForecastSettings: ta.DefaultEmpiricalForecastSettings(), MinimumPhaseProbability: 0.55,
		FixedStopLossPercentage: 1.5, ProfitTargetPercentage: 4.0, TrailingStopPercentage: 1.25,
		TrailingLookbackBars: 120, ATRBarCount: 14, ATRMultiplier: 3.0, MaximumHoldingBars: 360,
	}
}

// ValidateHighRewardElliottSettings 检查策略参数约束。
func ValidateHighRewardElliottSettings(settings HighRewardElliottSettings) error {
	if settings.ForecastSettings.Degree > ta.ElliottSubMinuette {
		return errors.New("经验预测级别无效")
	}
	if math.IsNaN(settings.MinimumPhaseProbability) || math.IsInf(settings.MinimumPhaseProbability, 0) || settings.MinimumPhaseProbability <= 0 || settings.MinimumPhaseProbability > 1 {
		return errors.New("最小阶段概率必须位于零到一之间")
	}
	for _, value := range []float64{settings.FixedStopLossPercentage, settings.ProfitTargetPercentage, settings.TrailingStopPercentage} {
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			return errors.New("止损和止盈百分比必须是非负有限数")
		}
	}
	if settings.TrailingLookbackBars <= 0 || settings.ATRBarCount <= 0 || settings.MaximumHoldingBars <= 0 {
		return errors.New("窗口周期必须为正数")
	}
	if math.IsNaN(settings.ATRMultiplier) || math.IsInf(settings.ATRMultiplier, 0) || settings.ATRMultiplier <= 0 {
		return errors.New("ATR 乘数必须是正的有限数")
	}
	return nil
}

// ElliottWaveForecastSource 是 HighRewardElliottWaveStrategy 使用的预测来源。
type ElliottWaveForecastSource interface {
	Value(index int) ta.ElliottWaveForecast
	UnstableBars() int
	Series() *ta.Series
}

// BuildHighRewardElliottWaveStrategy 使用默认设置和经验 Elliott 预测构建策略。
func BuildHighRewardElliottWaveStrategy(series *ta.Series) (ta.Strategy, error) {
	settings := DefaultHighRewardElliottSettings()
	forecast, err := ta.NewEmpiricalElliottWaveForecastIndicatorWithSettings(series, settings.ForecastSettings)
	if err != nil {
		return ta.Strategy{}, err
	}
	return NewHighRewardElliottWaveStrategy(series, settings, forecast)
}

// NewHighRewardElliottWaveStrategy 使用给定设置和预测来源构建策略。
func NewHighRewardElliottWaveStrategy(series *ta.Series, settings HighRewardElliottSettings, forecast ElliottWaveForecastSource) (ta.Strategy, error) {
	if err := checkSeries(series); err != nil {
		return ta.Strategy{}, err
	}
	if err := ValidateHighRewardElliottSettings(settings); err != nil {
		return ta.Strategy{}, err
	}
	if forecast == nil || forecast.Series() != series {
		return ta.Strategy{}, errors.New("预测来源必须属于同一行情序列")
	}
	closePrice := series.Close()
	prototype := series.Bar(0).Close
	minimumProbability := prototype.FromFloat(settings.MinimumPhaseProbability)
	entry := func(index int) bool {
		if index <= 1 {
			return false
		}
		current := forecast.Value(index)
		if !current.WaveNumberForecast.Stable || !elliottEntryPhase(current.MostLikelyPhase) {
			return false
		}
		if !meetsWaveProbability(current, minimumProbability) {
			return false
		}
		return closePrice.Value(index-1).Less(closePrice.Value(index)) && atMostNum(closePrice.Value(index-1), closePrice.Value(index-2))
	}
	wavePeak := func(index int) bool {
		if index <= 1 {
			return false
		}
		current := forecast.Value(index)
		previous := forecast.Value(index - 1)
		currentPrice, previousPrice, beforePreviousPrice := closePrice.Value(index), closePrice.Value(index-1), closePrice.Value(index-2)
		downwardTurn := currentPrice.Less(previousPrice) && atMostNum(beforePreviousPrice, previousPrice)
		currentPeakReversal := current.WaveNumberForecast.Stable && elliottPeakPhase(current.MostLikelyPhase) && meetsWaveProbability(current, minimumProbability) && downwardTurn
		transitionedFromPeak := previous.WaveNumberForecast.Stable && elliottPeakPhase(previous.MostLikelyPhase) && meetsWaveProbability(previous, minimumProbability) && current.WaveNumberForecast.Stable && current.MostLikelyPhase != previous.MostLikelyPhase
		return currentPeakReversal || transitionedFromPeak
	}
	composite := func(index int, record ta.Record) bool {
		if ta.StopLossRule(closePrice, prototype.FromFloat(settings.FixedStopLossPercentage))(index, record) {
			return true
		}
		if ta.StopGainRule(closePrice, prototype.FromFloat(settings.ProfitTargetPercentage))(index, record) {
			return true
		}
		if ta.TrailingStopGainRule(closePrice, prototype.FromFloat(settings.TrailingStopPercentage), settings.TrailingLookbackBars)(index, record) {
			return true
		}
		if ta.AverageTrueRangeTrailingStopLossRule(closePrice, settings.ATRBarCount, prototype.FromFloat(settings.ATRMultiplier), settings.TrailingLookbackBars)(index, record) {
			return true
		}
		return ta.WaitFor(ta.Buy, settings.MaximumHoldingBars)(index, record)
	}
	return ta.Strategy{
		Name: "HighRewardElliottWaveStrategy", Entry: entry, ExitWhen: func(index int, record ta.Record) bool {
			return wavePeak(index) || composite(index, record)
		}, Unstable: forecast.UnstableBars(),
	}, nil
}

func elliottEntryPhase(phase ta.ElliottPhase) bool {
	return phase == ta.ElliottWave1 || phase == ta.ElliottWave2 || phase == ta.ElliottWave4
}

func elliottPeakPhase(phase ta.ElliottPhase) bool {
	return phase == ta.ElliottWave1 || phase == ta.ElliottWave3 || phase == ta.ElliottWave5
}

func meetsWaveProbability(forecast ta.ElliottWaveForecast, threshold num.Num) bool {
	probability := forecast.Probability
	return !probability.IsNaN() && (probability.Equal(threshold) || threshold.Less(probability))
}

func atMostNum(left, right num.Num) bool { return left.Less(right) || left.Equal(right) }

// ParseWeekday 将大写英文星期名称转换为 time.Weekday。
func ParseWeekday(text string) (time.Weekday, error) {
	switch text {
	case "MONDAY":
		return time.Monday, nil
	case "TUESDAY":
		return time.Tuesday, nil
	case "WEDNESDAY":
		return time.Wednesday, nil
	case "THURSDAY":
		return time.Thursday, nil
	case "FRIDAY":
		return time.Friday, nil
	case "SATURDAY":
		return time.Saturday, nil
	case "SUNDAY":
		return time.Sunday, nil
	default:
		return 0, fmt.Errorf("无效的星期值：%s", text)
	}
}

func weekdayName(day time.Weekday) string { return strings.ToUpper(day.String()) }

func namedStrategy(label string, entry, exit ta.Rule) ta.Strategy {
	strategy := ta.Strategy{Name: label, Entry: entry, Exit: exit}
	return strategy.WithSerializationDescriptor(ta.NamedStrategyDescriptor(strategy))
}

// NewDayOfWeekStrategy 按入场与出场星期的名称构造策略。
func NewDayOfWeekStrategy(series *ta.Series, entryDay, exitDay time.Weekday) (ta.Strategy, error) {
	if err := checkSeries(series); err != nil {
		return ta.Strategy{}, err
	}
	label, err := ta.BuildNamedStrategyLabel("DayOfWeekStrategy", weekdayName(entryDay), weekdayName(exitDay))
	if err != nil {
		return ta.Strategy{}, err
	}
	dateTime := series.DateTime()
	return namedStrategy(label, dateTime.Weekday(entryDay), dateTime.Weekday(exitDay)), nil
}

// ParseDayOfWeekStrategy 按两个字符串参数解析星期策略。
func ParseDayOfWeekStrategy(series *ta.Series, params ...string) (ta.Strategy, error) {
	if len(params) < 1 {
		return ta.Strategy{}, errors.New("至少需要两个参数：入场星期、离场星期")
	}
	entry, err := ParseWeekday(params[0])
	if err != nil {
		return ta.Strategy{}, fmt.Errorf("无效的入场星期：%w", err)
	}
	if len(params) < 2 {
		return ta.Strategy{}, errors.New("至少需要两个参数：入场星期、离场星期")
	}
	exit, err := ParseWeekday(params[1])
	if err != nil {
		return ta.Strategy{}, fmt.Errorf("无效的离场星期：%w", err)
	}
	return NewDayOfWeekStrategy(series, entry, exit)
}

// BuildAllDayOfWeekStrategies 返回 42 个星期组合策略。
func BuildAllDayOfWeekStrategies(series *ta.Series) ([]ta.Strategy, error) {
	result := make([]ta.Strategy, 0, 42)
	weekdays := []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday, time.Sunday}
	for _, entry := range weekdays {
		for _, exit := range weekdays {
			if entry == exit {
				continue
			}
			strategy, err := NewDayOfWeekStrategy(series, entry, exit)
			if err != nil {
				return nil, err
			}
			result = append(result, strategy)
		}
	}
	return result, nil
}

// NewHourOfDayStrategy 按入场和离场小时创建策略。
func NewHourOfDayStrategy(series *ta.Series, entryHour, exitHour int) (ta.Strategy, error) {
	if err := checkSeries(series); err != nil {
		return ta.Strategy{}, err
	}
	if entryHour < 0 || entryHour > 23 {
		return ta.Strategy{}, fmt.Errorf("无效的入场小时：%d", entryHour)
	}
	if exitHour < 0 || exitHour > 23 {
		return ta.Strategy{}, fmt.Errorf("无效的离场小时：%d", exitHour)
	}
	if entryHour == exitHour {
		return ta.Strategy{}, fmt.Errorf("入场小时和离场小时不能相同：%d", entryHour)
	}
	label, err := ta.BuildNamedStrategyLabel("HourOfDayStrategy", strconv.Itoa(entryHour), strconv.Itoa(exitHour))
	if err != nil {
		return ta.Strategy{}, err
	}
	dateTime := series.DateTime()
	return namedStrategy(label, dateTime.Hour(entryHour), dateTime.Hour(exitHour)), nil
}

// ParseHourOfDayStrategy 按字符串参数解析小时策略。
func ParseHourOfDayStrategy(series *ta.Series, params ...string) (ta.Strategy, error) {
	if len(params) < 1 {
		return ta.Strategy{}, errors.New("至少需要入场小时和离场小时两个参数")
	}
	entry, err := strconv.Atoi(params[0])
	if err != nil {
		return ta.Strategy{}, fmt.Errorf("无效的入场小时：%s", params[0])
	}
	if len(params) < 2 {
		return ta.Strategy{}, errors.New("至少需要入场小时和离场小时两个参数")
	}
	exit, err := strconv.Atoi(params[1])
	if err != nil {
		return ta.Strategy{}, fmt.Errorf("无效的离场小时：%s", params[1])
	}
	return NewHourOfDayStrategy(series, entry, exit)
}

// BuildAllHourOfDayStrategies 返回 552 个小时组合策略。
func BuildAllHourOfDayStrategies(series *ta.Series) ([]ta.Strategy, error) {
	result := make([]ta.Strategy, 0, 552)
	for entry := range 24 {
		for exit := range 24 {
			if entry == exit {
				continue
			}
			strategy, err := NewHourOfDayStrategy(series, entry, exit)
			if err != nil {
				return nil, err
			}
			result = append(result, strategy)
		}
	}
	return result, nil
}

// NewMinuteOfHourStrategy 按入场和离场分钟创建策略。
func NewMinuteOfHourStrategy(series *ta.Series, entryMinute, exitMinute int) (ta.Strategy, error) {
	if err := checkSeries(series); err != nil {
		return ta.Strategy{}, err
	}
	if entryMinute < 0 || entryMinute > 59 {
		return ta.Strategy{}, fmt.Errorf("无效的入场分钟：%d", entryMinute)
	}
	if exitMinute < 0 || exitMinute > 59 {
		return ta.Strategy{}, fmt.Errorf("无效的离场分钟：%d", exitMinute)
	}
	if entryMinute == exitMinute {
		return ta.Strategy{}, fmt.Errorf("入场分钟和离场分钟不能相同：%d", entryMinute)
	}
	label, err := ta.BuildNamedStrategyLabel("MinuteOfHourStrategy", strconv.Itoa(entryMinute), strconv.Itoa(exitMinute))
	if err != nil {
		return ta.Strategy{}, err
	}
	dateTime := series.DateTime()
	return namedStrategy(label, dateTime.Minute(entryMinute), dateTime.Minute(exitMinute)), nil
}

// ParseMinuteOfHourStrategy 按字符串参数解析分钟策略。
func ParseMinuteOfHourStrategy(series *ta.Series, params ...string) (ta.Strategy, error) {
	if len(params) < 1 {
		return ta.Strategy{}, errors.New("至少需要入场分钟和离场分钟两个参数")
	}
	entry, err := strconv.Atoi(params[0])
	if err != nil {
		return ta.Strategy{}, fmt.Errorf("无效的入场分钟：%s", params[0])
	}
	if len(params) < 2 {
		return ta.Strategy{}, errors.New("至少需要入场分钟和离场分钟两个参数")
	}
	exit, err := strconv.Atoi(params[1])
	if err != nil {
		return ta.Strategy{}, fmt.Errorf("无效的离场分钟：%s", params[1])
	}
	return NewMinuteOfHourStrategy(series, entry, exit)
}

// BuildAllMinuteOfHourStrategies 返回 3540 个分钟组合策略。
func BuildAllMinuteOfHourStrategies(series *ta.Series) ([]ta.Strategy, error) {
	result := make([]ta.Strategy, 0, 3540)
	for entry := range 60 {
		for exit := range 60 {
			if entry == exit {
				continue
			}
			strategy, err := NewMinuteOfHourStrategy(series, entry, exit)
			if err != nil {
				return nil, err
			}
			result = append(result, strategy)
		}
	}
	return result, nil
}

func init() {
	for name, factory := range map[string]ta.NamedStrategyFactory{
		"DayOfWeekStrategy": func(series *ta.Series, parameters []string) (ta.Strategy, error) {
			return ParseDayOfWeekStrategy(series, parameters...)
		},
		"HourOfDayStrategy": func(series *ta.Series, parameters []string) (ta.Strategy, error) {
			return ParseHourOfDayStrategy(series, parameters...)
		},
		"MinuteOfHourStrategy": func(series *ta.Series, parameters []string) (ta.Strategy, error) {
			return ParseMinuteOfHourStrategy(series, parameters...)
		},
	} {
		if err := ta.RegisterNamedStrategyImplementation(name, factory); err != nil {
			panic(err)
		}
	}
}
