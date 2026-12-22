package forecast

import (
	"errors"
	"math"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

const (
	KinematicATRBarCount          = 14
	KinematicChopBarCount         = 14
	KinematicWalkForwardDecisions = 520
)

var kinematicHorizons = [...]int{1, 4, 13}

// ForecastEvaluation 保存单一期限的样本外误差、解析覆盖率和共形覆盖情况。
type ForecastEvaluation struct {
	Horizon                    int
	SampleCount                int
	KalmanMeanAbsoluteError    float64
	LastCloseMeanAbsoluteError float64
	AnalyticCoverage           float64
	AnalyticNormalizedWidth    float64
	ConformalCoverage          float64
	ConformalNormalizedWidth   float64
}

// KinematicForecastModel 汇合示例使用的指标、滤波状态、预测和共形投影。
type KinematicForecastModel struct {
	Series            *ta.Series
	Close             ta.Indicator
	ATR               ta.Indicator
	Chop              ta.Indicator
	ProcessNoise      *ta.KalmanNoiseIndicator
	MeasurementNoise  *ta.KalmanNoiseIndicator
	State             *ta.KinematicKalmanForecastStateIndicator
	Forecasts         []*ta.KinematicKalmanPriceForecastIndicator
	ConformalFourWeek ta.ForecastProjectionIndicator
}

// KinematicForecastExampleResult 保存末端状态、预测、共形区间和十年滚动评估。
type KinematicForecastExampleResult struct {
	Model       KinematicForecastModel
	Index       int
	LatestState ta.KinematicKalmanForecastState
	Evaluations []ForecastEvaluation
}

func forecastNumber(prototype num.Num, value float64) num.Num {
	if prototype.IsDouble() {
		return num.Double(value)
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return num.NaN()
	}
	parsed, err := num.Parse(num.Double(value).String())
	if err != nil {
		return num.NaN()
	}
	return parsed.WithPrecision(prototype.Precision())
}

// CreateKinematicForecastModel 按固定的 ATR 和 CHOP 噪声配方构建预测模型。
func CreateKinematicForecastModel(series *ta.Series) (KinematicForecastModel, error) {
	if series == nil || series.Len() == 0 {
		return KinematicForecastModel{}, errors.New("运动学卡尔曼预测模型需要有效行情")
	}
	prototype := series.Bar(0).Close
	one := prototype.FromFloat(1)
	closePrice := series.Close()
	atr := series.ATR(KinematicATRBarCount)
	chop := series.ChopScaled(KinematicChopBarCount, one)
	atrVariance := ta.OfNumericIndicator(atr).Squared()
	processVariance := atrVariance.MultipliedBy(0.0625).Max(1e-8)
	trendStrength := ta.OfNumericIndicator(chop).MultipliedBy(-1).Plus(1).Max(0).Min(1)
	measurementMultiplier := trendStrength.Squared().MultipliedBy(1.75).Plus(0.25)
	measurementVariance := atrVariance.MultipliedBy(measurementMultiplier).Max(1e-8)
	processNoise, err := ta.NewKalmanNoiseIndicator(processVariance.Indicator)
	if err != nil {
		return KinematicForecastModel{}, err
	}
	measurementNoise, err := ta.NewKalmanNoiseIndicator(measurementVariance.Indicator)
	if err != nil {
		return KinematicForecastModel{}, err
	}
	state, err := ta.NewKinematicKalmanForecastStateIndicatorWithNoise(closePrice, processNoise.Indicator, measurementNoise.Indicator)
	if err != nil {
		return KinematicForecastModel{}, err
	}
	filter, err := ta.NewKinematicKalmanFilterIndicatorWithNoise(closePrice, processNoise, measurementNoise)
	if err != nil {
		return KinematicForecastModel{}, err
	}
	forecasts := make([]*ta.KinematicKalmanPriceForecastIndicator, len(kinematicHorizons))
	for i, horizon := range kinematicHorizons {
		forecastIndicator, err := filter.Forecast(horizon)
		if err != nil {
			return KinematicForecastModel{}, err
		}
		forecasts[i] = forecastIndicator
	}
	conformalBuilder, err := ta.NewRollingConformalForecastProjectionBuilder(forecasts[1], closePrice)
	if err != nil {
		return KinematicForecastModel{}, err
	}
	conformal, err := conformalBuilder.TargetCoverage(0.90).CalibrationWindow(104).MinimumCalibrationCount(52).Build()
	if err != nil {
		return KinematicForecastModel{}, err
	}
	return KinematicForecastModel{
		Series: series, Close: closePrice, ATR: atr, Chop: chop, ProcessNoise: processNoise,
		MeasurementNoise: measurementNoise, State: state, Forecasts: forecasts, ConformalFourWeek: conformal,
	}, nil
}

func forecastFinite(value num.Num) bool {
	return !value.IsNaN() && !(value.IsDouble() && math.IsInf(value.Float64(), 0))
}

func forecastContains(forecast ta.Forecast, realized float64) bool {
	return forecast.Quantile(0.05).Float64() <= realized && realized <= forecast.Quantile(0.95).Float64()
}

func forecastNormalizedWidth(forecast ta.Forecast, decisionClose float64) float64 {
	return (forecast.Quantile(0.95).Float64() - forecast.Quantile(0.05).Float64()) / decisionClose
}

// EvaluateKinematicForecasts 对每个预测期限执行十年滚动比较。
func EvaluateKinematicForecasts(model KinematicForecastModel, decisionCount int) ([]ForecastEvaluation, error) {
	if decisionCount < 1 {
		return nil, errors.New("decisionCount 必须大于零")
	}
	results := make([]ForecastEvaluation, 0, len(model.Forecasts))
	for _, forecastIndicator := range model.Forecasts {
		horizon := forecastIndicator.Horizon
		endIndex := model.Series.Len() - 1
		lastDecision := endIndex - horizon
		firstDecision := max(forecastIndicator.UnstableBars(), lastDecision-decisionCount+1)
		kalmanError, lastCloseError := 0.0, 0.0
		analyticHits, analyticWidth := 0.0, 0.0
		conformalHits, conformalWidth := 0.0, 0.0
		samples, conformalSamples := 0, 0
		for decision := firstDecision; decision <= lastDecision; decision++ {
			forecastValue := forecastIndicator.Value(decision)
			decisionClose := model.Close.Value(decision)
			realized := model.Close.Value(decision + horizon)
			if !forecastValue.Stable || !forecastFinite(decisionClose) || !forecastFinite(realized) {
				continue
			}
			realizedValue, closeValue := realized.Float64(), decisionClose.Float64()
			kalmanError += math.Abs(realizedValue - forecastValue.Mean.Float64())
			lastCloseError += math.Abs(realizedValue - closeValue)
			if forecastContains(forecastValue, realizedValue) {
				analyticHits++
			}
			analyticWidth += forecastNormalizedWidth(forecastValue, closeValue)
			samples++
			if horizon == 4 {
				conformal := model.ConformalFourWeek.Value(decision)
				if conformal.Stable {
					if forecastContains(conformal, realizedValue) {
						conformalHits++
					}
					conformalWidth += forecastNormalizedWidth(conformal, closeValue)
					conformalSamples++
				}
			}
		}
		if samples == 0 {
			nan := math.NaN()
			results = append(results, ForecastEvaluation{horizon, 0, nan, nan, nan, nan, nan, nan})
			continue
		}
		conformalCoverage, conformalMeanWidth := math.NaN(), math.NaN()
		if conformalSamples > 0 {
			conformalCoverage = conformalHits / float64(conformalSamples)
			conformalMeanWidth = conformalWidth / float64(conformalSamples)
		}
		results = append(results, ForecastEvaluation{
			Horizon: horizon, SampleCount: samples,
			KalmanMeanAbsoluteError: kalmanError / float64(samples), LastCloseMeanAbsoluteError: lastCloseError / float64(samples),
			AnalyticCoverage: analyticHits / float64(samples), AnalyticNormalizedWidth: analyticWidth / float64(samples),
			ConformalCoverage: conformalCoverage, ConformalNormalizedWidth: conformalMeanWidth,
		})
	}
	return results, nil
}

// RunKinematicKalmanForecastExample 在给定周线上完成模型构建、末端预测和滚动评估。
func RunKinematicKalmanForecastExample(series *ta.Series) (KinematicForecastExampleResult, error) {
	model, err := CreateKinematicForecastModel(series)
	if err != nil {
		return KinematicForecastExampleResult{}, err
	}
	evaluations, err := EvaluateKinematicForecasts(model, KinematicWalkForwardDecisions)
	if err != nil {
		return KinematicForecastExampleResult{}, err
	}
	index := series.Len() - 1
	return KinematicForecastExampleResult{Model: model, Index: index, LatestState: model.State.Value(index), Evaluations: evaluations}, nil
}
