package forecast

import (
	"errors"
	"math"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

const (
	CorrentropyATRBarCount     = 14
	CorrentropySustainedWindow = 20
	CorrentropyWalkBars        = 520
)

// CorrentropyObservation 保存单个 K 线的稳健估计、核权重与残差。
type CorrentropyObservation struct {
	Index            int
	Close, Estimate  num.Num
	Weight, Residual num.Num
}

// CorrentropyKalmanExampleResult 保存完整滤波指标及示例定位的异常窗口。
type CorrentropyKalmanExampleResult struct {
	Series                    *ta.Series
	Filter                    *ta.CorrentropyKalmanFilterIndicator
	Weight                    *ta.CorrentropyKalmanWeightIndicator
	Residual                  *ta.CorrentropyKalmanResidualIndicator
	RejectionWeightedResidual ta.Indicator
	SmoothedResidualMagnitude ta.Indicator
	FirstIndex, EndIndex      int
	Latest                    CorrentropyObservation
	WickIndex                 int
	WickMove                  float64
	WickWindow                []CorrentropyObservation
	SustainedStart            int
	SustainedMove             float64
	SustainedWindow           []CorrentropyObservation
	RejectionWeightedAtEnd    num.Num
	SmoothedResidualAtEnd     num.Num
	CloseAtEnd                num.Num
}

// CorrentropyRecentSeries 截取完整周线末尾最多 520 根作为近期样本。
func CorrentropyRecentSeries(full *ta.Series) (*ta.Series, error) {
	if full == nil || full.Len() == 0 {
		return nil, errors.New("相关熵卡尔曼示例需要有效完整行情")
	}
	start := max(0, full.Len()-CorrentropyWalkBars)
	bars := make([]ta.Bar, full.Len()-start)
	for i := range bars {
		bars[i] = full.Bar(start + i)
	}
	return ta.NewSeries(bars)
}

// CorrentropyRejectionWeightedResidual 返回 residual × (1 - measurementWeight)。
func CorrentropyRejectionWeightedResidual(residual, measurementWeight ta.Indicator) ta.Indicator {
	rejectionFactor := ta.OfNumericIndicator(measurementWeight).MultipliedBy(-1).Plus(1)
	return ta.OfNumericIndicator(residual).MultipliedBy(rejectionFactor.Indicator).Indicator
}

// CorrentropyCloseMove 返回用于异常定位的 double 收盘价变化。
func CorrentropyCloseMove(closePrice ta.Indicator, start, end int) float64 {
	return closePrice.Value(end).Float64() - closePrice.Value(start).Float64()
}

// RunCorrentropyKalmanExample 在最近 520 根周线上计算稳健滤波残差证据。
func RunCorrentropyKalmanExample(full *ta.Series) (CorrentropyKalmanExampleResult, error) {
	series, err := CorrentropyRecentSeries(full)
	if err != nil {
		return CorrentropyKalmanExampleResult{}, err
	}
	prototype := series.Bar(0).Close
	closePrice := series.Close()
	atr := series.ATR(CorrentropyATRBarCount)
	atrVariance := ta.OfNumericIndicator(atr).Squared()
	processSource := atrVariance.MultipliedBy(0.0625).Max(1e-8)
	measurementSource := atrVariance.MultipliedBy(0.25).Max(1e-8)
	processNoise, err := ta.NewKalmanNoiseIndicator(processSource.Indicator)
	if err != nil {
		return CorrentropyKalmanExampleResult{}, err
	}
	measurementNoise, err := ta.NewKalmanNoiseIndicator(measurementSource.Indicator)
	if err != nil {
		return CorrentropyKalmanExampleResult{}, err
	}
	filter, err := ta.NewCorrentropyKalmanFilterIndicator(closePrice, processNoise.Indicator, measurementNoise.Indicator, forecastNumber(prototype, 2.0))
	if err != nil {
		return CorrentropyKalmanExampleResult{}, err
	}
	weight, residual := filter.MeasurementWeight(), filter.Residual()
	rejectionWeighted := CorrentropyRejectionWeightedResidual(residual.Indicator, weight.Indicator)
	smoothed := ta.OfNumericIndicator(residual.Indicator).Abs().SMA(CorrentropySustainedWindow).Indicator
	endIndex := series.Len() - 1
	firstIndex := max(filter.UnstableBars(), atr.UnstableBars())
	observe := func(index int) CorrentropyObservation {
		return CorrentropyObservation{Index: index, Close: closePrice.Value(index), Estimate: filter.Value(index), Weight: weight.Value(index), Residual: residual.Value(index)}
	}
	wickIndex := firstIndex
	bestSingle := math.Abs(CorrentropyCloseMove(closePrice, firstIndex-1, firstIndex))
	for i := firstIndex + 1; i <= endIndex; i++ {
		move := math.Abs(CorrentropyCloseMove(closePrice, i-1, i))
		if move > bestSingle {
			bestSingle, wickIndex = move, i
		}
	}
	wickWindow := make([]CorrentropyObservation, 0, 3)
	for i := max(firstIndex, wickIndex-1); i <= min(endIndex, wickIndex+1); i++ {
		wickWindow = append(wickWindow, observe(i))
	}
	sustainedStart := firstIndex
	bestSustainedMove := math.Abs(CorrentropyCloseMove(closePrice, firstIndex, firstIndex+CorrentropySustainedWindow-1))
	lastStart := endIndex - CorrentropySustainedWindow + 1
	for i := firstIndex + 1; i <= lastStart; i++ {
		move := math.Abs(CorrentropyCloseMove(closePrice, i, i+CorrentropySustainedWindow-1))
		if move > bestSustainedMove {
			bestSustainedMove, sustainedStart = move, i
		}
	}
	sustainedWindow := make([]CorrentropyObservation, 0, CorrentropySustainedWindow)
	for i := sustainedStart; i <= min(endIndex, sustainedStart+CorrentropySustainedWindow-1); i++ {
		sustainedWindow = append(sustainedWindow, observe(i))
	}
	return CorrentropyKalmanExampleResult{
		Series: series, Filter: filter, Weight: weight, Residual: residual,
		RejectionWeightedResidual: rejectionWeighted, SmoothedResidualMagnitude: smoothed,
		FirstIndex: firstIndex, EndIndex: endIndex, Latest: observe(endIndex),
		WickIndex: wickIndex, WickMove: CorrentropyCloseMove(closePrice, wickIndex-1, wickIndex), WickWindow: wickWindow,
		SustainedStart: sustainedStart, SustainedMove: CorrentropyCloseMove(closePrice, sustainedStart, sustainedStart+CorrentropySustainedWindow-1), SustainedWindow: sustainedWindow,
		RejectionWeightedAtEnd: rejectionWeighted.Value(endIndex), SmoothedResidualAtEnd: smoothed.Value(endIndex), CloseAtEnd: closePrice.Value(endIndex),
	}, nil
}
