// Package analysis 提供可独立运行的关系分析与指标冗余示例。
package analysis

import (
	"errors"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func momentumSource(series *ta.Series) (*ta.Indicator, ta.Indicator, error) {
	if series == nil || series.Len() == 0 {
		return nil, ta.Indicator{}, errors.New("关系分析需要有效行情序列")
	}
	closePrice := series.Close()
	change := ta.OfNumericIndicator(closePrice).Minus(ta.OfNumericIndicator(closePrice.Previous(1))).Indicator
	pivot := series.Bar(0).Close.FromFloat(0)
	momentum := ta.NewNetMomentumIndicator(change, 5, pivot)
	return &momentum.Indicator, change, nil
}

func zigZagConfirmation(series *ta.Series, threshold float64) (ta.Values[bool], ta.Values[bool], *ta.ZigZagIndicator, error) {
	closePrice := series.Close()
	state, err := ta.NewZigZagStateIndicator(closePrice, closePrice, series.Constant(series.Bar(0).Close.FromFloat(threshold)), closePrice)
	if err != nil {
		return ta.Values[bool]{}, ta.Values[bool]{}, nil, err
	}
	high, err := ta.NewZigZagPivotHighIndicator(state)
	if err != nil {
		return ta.Values[bool]{}, ta.Values[bool]{}, nil, err
	}
	low, err := ta.NewZigZagPivotLowIndicator(state)
	if err != nil {
		return ta.Values[bool]{}, ta.Values[bool]{}, nil, err
	}
	return high.Values, low.Values, state, nil
}

// EventSynchronizationDemoResult 保存事件同步演示的高低点结果。
type EventSynchronizationDemoResult struct {
	SwingHighs ta.EventSynchronizationResult
	SwingLows  ta.EventSynchronizationResult
}

// RunEventSynchronizationDemo 对比净动量零轴交叉与因果 ZigZag 确认事件。
func RunEventSynchronizationDemo(series *ta.Series) (EventSynchronizationDemoResult, error) {
	momentum, _, err := momentumSource(series)
	if err != nil {
		return EventSynchronizationDemoResult{}, err
	}
	highConfirmation, lowConfirmation, _, err := zigZagConfirmation(series, 60)
	if err != nil {
		return EventSynchronizationDemoResult{}, err
	}
	zero := series.Constant(series.Bar(0).Close.FromFloat(0))
	belowZeroCrosses := ta.CrossIndicator(*momentum, zero)
	aboveZeroCrosses := ta.CrossIndicator(zero, *momentum)
	lastIndex := series.Len() - 1
	stableStart := max(0, max(belowZeroCrosses.UnstableBars(), highConfirmation.UnstableBars()))
	barCount := lastIndex - stableStart + 1
	swingHighs, err := ta.NewEventSynchronizationIndicator(belowZeroCrosses, highConfirmation, barCount, 12, 12)
	if err != nil {
		return EventSynchronizationDemoResult{}, err
	}
	swingLows, err := ta.NewEventSynchronizationIndicator(aboveZeroCrosses, lowConfirmation, barCount, 12, 12)
	if err != nil {
		return EventSynchronizationDemoResult{}, err
	}
	return EventSynchronizationDemoResult{SwingHighs: swingHighs.Result(lastIndex), SwingLows: swingLows.Result(lastIndex)}, nil
}

// LeadLagDtwEventAnalysisResult 保存领先滞后、DTW 与事件互信息三项结果。
type LeadLagDtwEventAnalysisResult struct {
	Profile     ta.LagProfile
	DTWDistance num.Num
	SwingHighMI ta.EventMutualInformationResult
	SwingLowMI  ta.EventMutualInformationResult
}

// RunLeadLagDtwEventAnalysis 运行领先滞后相关、动态时间规整与事件互信息分析。
func RunLeadLagDtwEventAnalysis(series *ta.Series) (LeadLagDtwEventAnalysisResult, error) {
	momentum, _, err := momentumSource(series)
	if err != nil {
		return LeadLagDtwEventAnalysisResult{}, err
	}
	highConfirmation, lowConfirmation, _, err := zigZagConfirmation(series, 60)
	if err != nil {
		return LeadLagDtwEventAnalysisResult{}, err
	}
	lastIndex := series.Len() - 1
	closePrice := series.Close()
	leadLag := ta.NewLeadLagCorrelationIndicator(*momentum, closePrice, 32, -20, 20, ta.MaximumAbsoluteCorrelation)
	profile := leadLag.Profile(lastIndex)
	dtw, err := ta.NewDynamicTimeWarpingDistanceIndicator(*momentum, closePrice, 32, ta.ShapeComparison(5))
	if err != nil {
		return LeadLagDtwEventAnalysisResult{}, err
	}
	config, err := ta.NewEventMutualInformationConfig(0, 3, 8, ta.BinningEqualFrequency)
	if err != nil {
		return LeadLagDtwEventAnalysisResult{}, err
	}
	evaluator := ta.EventMutualInformationEvaluator{}
	highMI, err := evaluator.Evaluate(*momentum, highConfirmation, 0, lastIndex, config)
	if err != nil {
		return LeadLagDtwEventAnalysisResult{}, err
	}
	lowMI, err := evaluator.Evaluate(*momentum, lowConfirmation, 0, lastIndex, config)
	if err != nil {
		return LeadLagDtwEventAnalysisResult{}, err
	}
	return LeadLagDtwEventAnalysisResult{Profile: profile, DTWDistance: dtw.Value(lastIndex), SwingHighMI: highMI, SwingLowMI: lowMI}, nil
}

// IndicatorRedundancyDemoResult 保存冗余分析与 SMA 扫描结果。
type IndicatorRedundancyDemoResult struct {
	Report ta.RedundancyReport
	Sweep  ta.SweepReport[int]
}

// SubSeriesFrom 返回从第一条开始时间不早于 firstBar 的 K 线构造的子序列。
func SubSeriesFrom(series *ta.Series, firstBar time.Time) (*ta.Series, error) {
	if series == nil {
		return nil, errors.New("子序列提取需要有效行情")
	}
	first := 0
	for first < series.Len()-1 {
		bar := series.Bar(first)
		begin := bar.End.Add(-bar.Period)
		if !begin.Before(firstBar) {
			break
		}
		first++
	}
	bars := make([]ta.Bar, series.Len()-first)
	for i := range bars {
		bars[i] = series.Bar(first + i)
	}
	return ta.NewSeries(bars)
}

// RunIndicatorRedundancyDemo 在 BTC 日线样本上分析指标冗余与 SMA 回溯期代表。
func RunIndicatorRedundancyDemo(series *ta.Series) (IndicatorRedundancyDemoResult, error) {
	if series == nil || series.Len() == 0 {
		return IndicatorRedundancyDemoResult{}, errors.New("冗余分析需要有效行情")
	}
	filtered, err := SubSeriesFrom(series, time.Date(2017, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		return IndicatorRedundancyDemoResult{}, err
	}
	closePrice := filtered.Close()
	report := filtered.Redundancy().
		Add("sma20", closePrice.SMA(20)).
		Add("ema12", closePrice.EMA(12)).
		Add("ema26", closePrice.EMA(26)).
		Add("ema20", closePrice.EMA(20)).
		Add("macd", closePrice.MACD(12, 26)).
		Add("rsi14", closePrice.RSI(14)).
		Add("stochK14", filtered.StochasticOscillatorK(14)).
		Add("willR14", filtered.WilliamsR(14)).
		Add("cci20", filtered.CCI(20)).
		Add("pctB20", closePrice.Bollinger(20, num.Int(2)).PercentB).
		Add("roc10", closePrice.ROC(10)).
		Add("atr14", filtered.ATR(14)).
		Analyze()
	values := make([]int, 0, 99)
	for n := 2; n <= 100; n++ {
		values = append(values, n)
	}
	sweep := filtered.Redundancy().
		Sweep(func(n int) ta.Indicator { return closePrice.SMA(n) }, values).
		Analyze()
	return IndicatorRedundancyDemoResult{Report: report, Sweep: sweep}, nil
}
