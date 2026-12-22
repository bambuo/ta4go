package elliottwave

import (
	"errors"
	"math"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/datasources"
)

const (
	DefaultTrendLookaheadBars = 20
	DefaultTrendMinStrength   = 0.20
	DefaultTrendWindow        = 180
	DefaultTrendStep          = 60
)

// TrendAccuracy 聚合趋势偏差方向预测的命中与跳过统计。
type TrendAccuracy struct {
	TotalPredictions   int
	CorrectPredictions int
	BullishPredictions int
	BullishCorrect     int
	BearishPredictions int
	BearishCorrect     int
	SkippedPredictions int
}

func trendRatio(numerator, denominator int) float64 {
	if denominator <= 0 {
		return math.NaN()
	}
	return float64(numerator) / float64(denominator)
}

func (a TrendAccuracy) Accuracy() float64 {
	return trendRatio(a.CorrectPredictions, a.TotalPredictions)
}
func (a TrendAccuracy) BullishAccuracy() float64 {
	return trendRatio(a.BullishCorrect, a.BullishPredictions)
}
func (a TrendAccuracy) BearishAccuracy() float64 {
	return trendRatio(a.BearishCorrect, a.BearishPredictions)
}

// TrendWalkWindow 保存滚动前推一个窗口的评估范围与命中统计。
type TrendWalkWindow struct {
	StartIndex int
	EndIndex   int
	Accuracy   TrendAccuracy
}

// TrendBacktestResult 保存整段回测和所有滚动前推窗口。
type TrendBacktestResult struct {
	Degree        ta.ElliottDegree
	UnstableBars  int
	LookaheadBars int
	MinStrength   float64
	Backtest      TrendAccuracy
	WalkWidth     int
	WalkStep      int
	WalkForward   []TrendWalkWindow
}

// EvaluateTrendBiasWindow 在连续窗口中评估趋势偏差方向对远期收盘价的预测准确率。
func EvaluateTrendBiasWindow(series *ta.Series, indicator *ta.ElliottTrendBiasIndicator,
	startIndex, endIndex, lookaheadBars int, minStrength float64) TrendAccuracy {
	effectiveStart := max(startIndex, 0)
	effectiveEnd := min(endIndex, series.Len()-1)
	effectiveStart = max(effectiveStart, indicator.UnstableBars())
	lastEvaluationIndex := effectiveEnd - max(1, lookaheadBars)
	if lastEvaluationIndex < effectiveStart {
		return TrendAccuracy{}
	}
	var accuracy TrendAccuracy
	for i := effectiveStart; i <= lastEvaluationIndex; i++ {
		bias := indicator.Value(i)
		if bias.IsUnknown() || bias.IsNeutral() {
			accuracy.SkippedPredictions++
			continue
		}
		strength := bias.Strength()
		if math.IsNaN(strength) || strength < minStrength {
			accuracy.SkippedPredictions++
			continue
		}
		currentClose := series.Bar(i).Close
		futureClose := series.Bar(i + lookaheadBars).Close
		if currentClose.IsNaN() || futureClose.IsNaN() {
			accuracy.SkippedPredictions++
			continue
		}
		bullish := bias.IsBullish()
		correct := futureClose.Less(currentClose)
		if bullish {
			correct = currentClose.Less(futureClose)
			accuracy.BullishPredictions++
			if correct {
				accuracy.BullishCorrect++
			}
		} else {
			accuracy.BearishPredictions++
			if correct {
				accuracy.BearishCorrect++
			}
		}
		accuracy.TotalPredictions++
		if correct {
			accuracy.CorrectPredictions++
		}
	}
	return accuracy
}

// RunTrendBacktest 使用默认压缩器和容差构建门面并运行全历史及滚动前推评估。
func RunTrendBacktest(series *ta.Series, degree ta.ElliottDegree) (TrendBacktestResult, error) {
	return RunTrendBacktestWith(series, degree, DefaultTrendLookaheadBars, DefaultTrendMinStrength,
		DefaultTrendWindow, DefaultTrendStep)
}

// RunTrendBacktestWith 使用显式参数运行趋势偏差评估。
func RunTrendBacktestWith(series *ta.Series, degree ta.ElliottDegree, lookaheadBars int,
	minStrength float64, windowSize, stepSize int) (TrendBacktestResult, error) {
	if series == nil || series.Len() == 0 {
		return TrendBacktestResult{}, errors.New("趋势偏差回测需要有效行情")
	}
	if lookaheadBars <= 0 || windowSize <= 0 {
		return TrendBacktestResult{}, errors.New("回测远望与窗口周期必须为正")
	}
	compressor, err := ta.NewSeriesElliottSwingCompressor(series)
	if err != nil {
		return TrendBacktestResult{}, err
	}
	tolerance := series.Bar(0).Close.FromFloat(0.25)
	facade := ta.NewElliottWaveFacadeZigZagWithOptions(series, degree, ta.ElliottWaveFacadeOptions{
		FibonacciTolerance: &tolerance, Compressor: compressor,
	})
	indicator := facade.TrendBias()
	result := TrendBacktestResult{
		Degree: degree, UnstableBars: indicator.UnstableBars(), LookaheadBars: lookaheadBars,
		MinStrength: minStrength,
		Backtest:    EvaluateTrendBiasWindow(series, indicator, 0, series.Len()-1, lookaheadBars, minStrength),
	}
	startIndex := max(0, indicator.UnstableBars())
	endIndex := series.Len() - 1
	available := endIndex - startIndex + 1
	if available > 0 {
		effectiveWindow := min(windowSize, available)
		effectiveStep := max(1, stepSize)
		result.WalkWidth = effectiveWindow
		result.WalkStep = effectiveStep
		for windowStart := startIndex; windowStart+effectiveWindow-1 <= endIndex; windowStart += effectiveStep {
			windowEnd := windowStart + effectiveWindow - 1
			result.WalkForward = append(result.WalkForward, TrendWalkWindow{
				StartIndex: windowStart, EndIndex: windowEnd,
				Accuracy: EvaluateTrendBiasWindow(series, indicator, windowStart, windowEnd, lookaheadBars, minStrength),
			})
		}
	} else {
		result.WalkWidth = windowSize
		result.WalkStep = max(1, stepSize)
	}
	return result, nil
}

func elliottDateFormat(end time.Time) string { return end.UTC().Format("2006-01-02") }

// DescribeTrendRange 返回 UTC 日期范围文本。
func DescribeTrendRange(series *ta.Series, startIndex, endIndex int) string {
	return elliottDateFormat(series.Bar(startIndex).End) + " -> " + elliottDateFormat(series.Bar(endIndex).End)
}

// RunDefaultTrendBacktest 在两个固化数据集上执行演示评估。
func RunDefaultTrendBacktest() (map[string]TrendBacktestResult, error) {
	results := make(map[string]TrendBacktestResult, 2)
	ethPath, err := resolveExampleResource("Coinbase-ETH-USD-PT1D-20160517_20251028.json")
	if err != nil {
		return nil, err
	}
	eth, err := LoadOssifiedElliottSeries(ethPath)
	if err != nil {
		return nil, err
	}
	ethResult, err := RunTrendBacktest(eth, ta.ElliottPrimary)
	if err != nil {
		return nil, err
	}
	results["ETH-USD PT1D (Coinbase)"] = ethResult
	aaplPath, err := resolveExampleResource("AAPL-PT1D-20130102_20131231.csv")
	if err != nil {
		return nil, err
	}
	aapl, err := datasources.LoadCSVSeries(aaplPath)
	if err != nil || aapl == nil {
		return nil, errors.New("无法加载 AAPL 日线基准")
	}
	aaplResult, err := RunTrendBacktest(aapl, ta.ElliottMinor)
	if err != nil {
		return nil, err
	}
	results["AAPL PT1D (Yahoo)"] = aaplResult
	return results, nil
}
