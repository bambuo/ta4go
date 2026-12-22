package forecast

import (
	"errors"
	"fmt"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

const (
	AdaptiveATRBarCount          = 14
	AdaptiveVolumeBarCount       = 20
	AdaptiveWalkForwardDecisions = 520
	AdaptiveLastCloseName        = "Last close"
)

// AdaptiveNoiseInputs 保存自适应噪声公式的中间指标与最终过程/测量噪声。
type AdaptiveNoiseInputs struct {
	PriceVariance    ta.Indicator
	RelativeVolume   ta.Indicator
	ProcessNoise     *ta.KalmanNoiseIndicator
	MeasurementNoise *ta.KalmanNoiseIndicator
}

// AdaptiveKalmanModel 是一种噪声配置及其状态和一步预测。
type AdaptiveKalmanModel struct {
	Name     string
	State    *ta.KinematicKalmanForecastStateIndicator
	Forecast *ta.KinematicKalmanPriceForecastIndicator
}

// AdaptiveScore 保存模型的一步误差及相对最后收盘价基准的 MAE 比值。
type AdaptiveScore struct {
	Name                   string
	MeanAbsoluteError      num.Num
	RootMeanSquaredError   num.Num
	RelativeMAEToLastClose float64
}

// AdaptiveEvaluation 保存共同样本、跳过起点及全部评分。
type AdaptiveEvaluation struct {
	SampleCount  int
	SkippedCount int
	Scores       []AdaptiveScore
}

// AdaptiveKalmanNoiseExampleResult 保存完成周序列、模型和末端状态。
type AdaptiveKalmanNoiseExampleResult struct {
	CompletedWeeks *ta.Series
	LagNoise       bool
	Models         []AdaptiveKalmanModel
	Evaluation     AdaptiveEvaluation
	FinalStates    []ta.KinematicKalmanForecastState
}

func relativeVolumeIndicator(volume ta.Indicator, window int) (ta.Indicator, error) {
	if window < 1 {
		return ta.Indicator{}, errors.New("volumeWindow 必须为正数")
	}
	average, lowest := volume.SMA(window), volume.Lowest(window)
	series := volume.Series()
	one := series.Bar(0).Close.FromFloat(1)
	return series.Map(0, func(index int, _ ta.Bar) num.Num {
		current := volume.Value(index)
		if forecastFinite(current) && current.Less(series.Bar(0).Close.FromFloat(0)) {
			return num.NaN()
		}
		if !forecastFinite(current) || index < average.UnstableBars() {
			return one
		}
		averageValue := average.Value(index)
		if !forecastFinite(averageValue) || !averageValue.IsZero() && averageValue.Less(series.Bar(0).Close.FromFloat(0)) || averageValue.IsZero() || lowest.Value(index).Less(series.Bar(0).Close.FromFloat(0)) {
			return one
		}
		return current.Div(averageValue)
	}), nil
}

// CreateAdaptiveNoiseInputs 创建相对成交量指标的 ATR 方差和成交量调整。
func CreateAdaptiveNoiseInputs(atr, volume ta.Indicator, volumeWindow int) (AdaptiveNoiseInputs, error) {
	if atr.Series() == nil || volume.Series() != atr.Series() {
		return AdaptiveNoiseInputs{}, errors.New("ATR 与成交量必须来自同一行情序列")
	}
	prototype := atr.Series().Bar(0).Close
	variance := ta.OfNumericIndicator(atr).Squared().Max(1e-8)
	relative, err := relativeVolumeIndicator(volume, volumeWindow)
	if err != nil {
		return AdaptiveNoiseInputs{}, err
	}
	relativeVolume := ta.OfNumericIndicator(relative).Max(0.25).Min(4)
	processNoise, err := ta.NewKalmanNoiseIndicator(variance.Indicator, forecastNumber(prototype, 0.01))
	if err != nil {
		return AdaptiveNoiseInputs{}, err
	}
	adjusted := variance.DividedBy(relativeVolume.Pow(0.5))
	measurementNoise, err := ta.NewKalmanNoiseIndicator(adjusted.Indicator, forecastNumber(prototype, 1))
	if err != nil {
		return AdaptiveNoiseInputs{}, err
	}
	return AdaptiveNoiseInputs{PriceVariance: variance.Indicator, RelativeVolume: relativeVolume.Indicator, ProcessNoise: processNoise, MeasurementNoise: measurementNoise}, nil
}

func adaptiveAtDecisionTime(noise *ta.KalmanNoiseIndicator, lagNoise bool) (*ta.KalmanNoiseIndicator, error) {
	if !lagNoise {
		return noise, nil
	}
	return ta.NewKalmanNoiseIndicator(noise.Indicator.Previous(1))
}

func adaptiveModel(name string, closePrice ta.Indicator, processNoise, measurementNoise *ta.KalmanNoiseIndicator) (AdaptiveKalmanModel, error) {
	state, err := ta.NewKinematicKalmanForecastStateIndicatorWithNoise(closePrice, processNoise.Indicator, measurementNoise.Indicator)
	if err != nil {
		return AdaptiveKalmanModel{}, err
	}
	filter, err := ta.NewKinematicKalmanFilterIndicatorWithNoise(closePrice, processNoise, measurementNoise)
	if err != nil {
		return AdaptiveKalmanModel{}, err
	}
	forecastIndicator, err := filter.Forecast(1)
	if err != nil {
		return AdaptiveKalmanModel{}, err
	}
	return AdaptiveKalmanModel{Name: name, State: state, Forecast: forecastIndicator}, nil
}

// CreateAdaptiveKalmanModels 创建固定噪声、ATR 过程噪声和 ATR/成交量噪声三种模型。
func CreateAdaptiveKalmanModels(series *ta.Series, atrWindow, volumeWindow int, lagNoise bool) ([]AdaptiveKalmanModel, error) {
	if series == nil || series.Len() == 0 {
		return nil, errors.New("自适应卡尔曼示例需要有效行情")
	}
	prototype := series.Bar(0).Close
	closePrice := series.Close()
	noise, err := CreateAdaptiveNoiseInputs(series.ATR(atrWindow), series.Volume(), volumeWindow)
	if err != nil {
		return nil, err
	}
	fixedQ, err := ta.ConstantKalmanNoiseIndicator(series, forecastNumber(prototype, 0.01))
	if err != nil {
		return nil, err
	}
	fixedR, err := ta.ConstantKalmanNoiseIndicator(series, forecastNumber(prototype, 1))
	if err != nil {
		return nil, err
	}
	dynamicQ, err := adaptiveAtDecisionTime(noise.ProcessNoise, lagNoise)
	if err != nil {
		return nil, err
	}
	dynamicR, err := adaptiveAtDecisionTime(noise.MeasurementNoise, lagNoise)
	if err != nil {
		return nil, err
	}
	specs := []struct {
		name             string
		process, measure *ta.KalmanNoiseIndicator
	}{
		{"Fixed Q/R", fixedQ, fixedR},
		{"ATR squared Q / fixed R", dynamicQ, fixedR},
		{"ATR squared Q / volume-adjusted R", dynamicQ, dynamicR},
	}
	models := make([]AdaptiveKalmanModel, len(specs))
	for i, spec := range specs {
		model, err := adaptiveModel(spec.name, closePrice, spec.process, spec.measure)
		if err != nil {
			return nil, fmt.Errorf("构造 %s 模型失败：%w", spec.name, err)
		}
		models[i] = model
	}
	return models, nil
}

// EvaluateAdaptiveKalmanModels 在所有模型都可用的一步共同样本上比较 MAE 与 RMSE。
func EvaluateAdaptiveKalmanModels(models []AdaptiveKalmanModel, closePrice ta.Indicator, decisionCount int) (AdaptiveEvaluation, error) {
	if decisionCount < 1 {
		return AdaptiveEvaluation{}, errors.New("decisionCount 必须为正数")
	}
	if closePrice.Series() == nil {
		return AdaptiveEvaluation{}, errors.New("评估需要收盘价序列")
	}
	series := closePrice.Series()
	prototype := series.Bar(0).Close
	zero := prototype.FromFloat(0)
	baseline := len(models)
	absoluteErrors := make([]num.Num, baseline+1)
	squaredErrors := make([]num.Num, baseline+1)
	for i := range absoluteErrors {
		absoluteErrors[i], squaredErrors[i] = zero, zero
	}
	sampleCount, skippedCount := 0, 0
	firstOrigin := max(0, series.Len()-1-decisionCount)
	for origin := firstOrigin; origin < series.Len()-1; origin++ {
		predictions := make([]num.Num, baseline+1)
		predictions[baseline] = closePrice.Value(origin)
		realized := closePrice.Value(origin + 1)
		available := forecastFinite(realized) && forecastFinite(predictions[baseline])
		for modelIndex := 0; available && modelIndex < baseline; modelIndex++ {
			forecastValue := models[modelIndex].Forecast.Value(origin)
			predictions[modelIndex] = forecastValue.Mean
			available = forecastValue.Stable && forecastFinite(predictions[modelIndex])
		}
		if !available {
			skippedCount++
			continue
		}
		for modelIndex := range predictions {
			errorValue := realized.Sub(predictions[modelIndex])
			absoluteErrors[modelIndex] = absoluteErrors[modelIndex].Add(errorValue.Abs())
			squaredErrors[modelIndex] = squaredErrors[modelIndex].Add(errorValue.Mul(errorValue))
		}
		sampleCount++
	}
	scores := make([]AdaptiveScore, baseline+1)
	for modelIndex := range scores {
		name := AdaptiveLastCloseName
		if modelIndex < baseline {
			name = models[modelIndex].Name
		}
		mae, rmse := num.NaN(), num.NaN()
		if sampleCount > 0 {
			count := prototype.FromFloat(float64(sampleCount))
			mae = absoluteErrors[modelIndex].Div(count)
			rmse = squaredErrors[modelIndex].Div(count).Sqrt()
		}
		scores[modelIndex] = AdaptiveScore{Name: name, MeanAbsoluteError: mae, RootMeanSquaredError: rmse}
	}
	lastMAE := scores[len(scores)-1].MeanAbsoluteError.Float64()
	for i := range scores {
		scores[i].RelativeMAEToLastClose = scores[i].MeanAbsoluteError.Float64() / lastMAE
	}
	return AdaptiveEvaluation{SampleCount: sampleCount, SkippedCount: skippedCount, Scores: scores}, nil
}

// RunAdaptiveKalmanNoiseExample 去掉快照最后一根未完成周并执行三种模型比较。
func RunAdaptiveKalmanNoiseExample(snapshot *ta.Series, lagNoise bool) (AdaptiveKalmanNoiseExampleResult, error) {
	if snapshot == nil || snapshot.Len() < 2 {
		return AdaptiveKalmanNoiseExampleResult{}, errors.New("自适应卡尔曼示例需要至少两根快照行情")
	}
	bars := make([]ta.Bar, snapshot.Len()-1)
	for i := range bars {
		bars[i] = snapshot.Bar(i)
	}
	completed, err := ta.NewSeries(bars)
	if err != nil {
		return AdaptiveKalmanNoiseExampleResult{}, err
	}
	models, err := CreateAdaptiveKalmanModels(completed, AdaptiveATRBarCount, AdaptiveVolumeBarCount, lagNoise)
	if err != nil {
		return AdaptiveKalmanNoiseExampleResult{}, err
	}
	evaluation, err := EvaluateAdaptiveKalmanModels(models, completed.Close(), AdaptiveWalkForwardDecisions)
	if err != nil {
		return AdaptiveKalmanNoiseExampleResult{}, err
	}
	states := make([]ta.KinematicKalmanForecastState, len(models))
	for i, model := range models {
		states[i] = model.State.Value(completed.Len() - 1)
	}
	return AdaptiveKalmanNoiseExampleResult{CompletedWeeks: completed, LagNoise: lagNoise, Models: models, Evaluation: evaluation, FinalStates: states}, nil
}
