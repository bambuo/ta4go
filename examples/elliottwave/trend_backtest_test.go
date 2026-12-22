package elliottwave_test

import (
	"math"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/elliottwave"
	"github.com/biuware/ta4go/num"
)

func syntheticTrendSeries(t *testing.T, length int) *ta.Series {
	t.Helper()
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	bars := make([]ta.Bar, length)
	for i := range bars {
		wave := math.Sin(float64(i)*0.35)*2.5 + math.Sin(float64(i)*0.13)*1.5 + float64(i)*0.05
		closePrice := 100 + wave
		openPrice := closePrice - wave*0.3
		high := math.Max(openPrice, closePrice) + 0.8
		low := math.Min(openPrice, closePrice) - 0.8
		bars[i] = ta.Bar{
			End: start.Add(time.Duration(i+1) * 24 * time.Hour), Period: 24 * time.Hour,
			Open: num.Double(openPrice), High: num.Double(high), Low: num.Double(low), Close: num.Double(closePrice),
			Volume: num.Double(1000), Amount: num.Double(closePrice * 1000),
		}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func expectedTrendEvaluations(startIndex, endIndex, seriesLength, unstableBars, lookaheadBars int) int {
	effectiveStart := max(max(startIndex, 0), unstableBars)
	effectiveEnd := min(endIndex, seriesLength-1)
	lastEvaluationIndex := effectiveEnd - max(1, lookaheadBars)
	if lastEvaluationIndex < effectiveStart {
		return 0
	}
	return lastEvaluationIndex - effectiveStart + 1
}

func assertTrendRatio(t *testing.T, label string, got float64, numerator, denominator int) {
	t.Helper()
	if denominator == 0 {
		if !math.IsNaN(got) {
			t.Errorf("%s 在零分母时应为 NaN，实际 %v", label, got)
		}
		return
	}
	want := float64(numerator) / float64(denominator)
	if !elliottNear(got, want) {
		t.Errorf("%s 为 %v，期望 %d/%d = %v", label, got, numerator, denominator, want)
	}
}

func assertTrendAccuracy(t *testing.T, label string, accuracy elliottwave.TrendAccuracy, expectedEvaluations int) {
	t.Helper()
	if accuracy.TotalPredictions < 0 || accuracy.CorrectPredictions < 0 ||
		accuracy.BullishPredictions < 0 || accuracy.BullishCorrect < 0 ||
		accuracy.BearishPredictions < 0 || accuracy.BearishCorrect < 0 ||
		accuracy.SkippedPredictions < 0 {
		t.Errorf("%s 存在负计数：%+v", label, accuracy)
	}
	if accuracy.TotalPredictions != accuracy.BullishPredictions+accuracy.BearishPredictions {
		t.Errorf("%s 总预测数 %d 不等于看涨加看跌 %d",
			label, accuracy.TotalPredictions, accuracy.BullishPredictions+accuracy.BearishPredictions)
	}
	if accuracy.CorrectPredictions != accuracy.BullishCorrect+accuracy.BearishCorrect {
		t.Errorf("%s 正确数 %d 不等于分方向正确数之和 %d",
			label, accuracy.CorrectPredictions, accuracy.BullishCorrect+accuracy.BearishCorrect)
	}
	if accuracy.CorrectPredictions > accuracy.TotalPredictions ||
		accuracy.BullishCorrect > accuracy.BullishPredictions ||
		accuracy.BearishCorrect > accuracy.BearishPredictions {
		t.Errorf("%s 正确数超出对应总数：%+v", label, accuracy)
	}
	if accuracy.TotalPredictions+accuracy.SkippedPredictions != expectedEvaluations {
		t.Errorf("%s 预测加跳过数 %d 不等于评估点数 %d",
			label, accuracy.TotalPredictions+accuracy.SkippedPredictions, expectedEvaluations)
	}
	assertTrendRatio(t, label+".Accuracy", accuracy.Accuracy(), accuracy.CorrectPredictions, accuracy.TotalPredictions)
	assertTrendRatio(t, label+".BullishAccuracy", accuracy.BullishAccuracy(), accuracy.BullishCorrect, accuracy.BullishPredictions)
	assertTrendRatio(t, label+".BearishAccuracy", accuracy.BearishAccuracy(), accuracy.BearishCorrect, accuracy.BearishPredictions)
}

func assertTrendResultProperties(t *testing.T, label string, series *ta.Series,
	result elliottwave.TrendBacktestResult, degree ta.ElliottDegree,
	lookaheadBars int, minStrength float64, windowSize, stepSize int) {
	t.Helper()
	if result.Degree != degree {
		t.Errorf("%s 级别为 %s，期望 %s", label, result.Degree, degree)
	}
	if result.LookaheadBars != lookaheadBars {
		t.Errorf("%s 远望周期为 %d，期望 %d", label, result.LookaheadBars, lookaheadBars)
	}
	if result.MinStrength != minStrength {
		t.Errorf("%s 最小强度为 %v，期望 %v", label, result.MinStrength, minStrength)
	}
	if result.UnstableBars < 0 {
		t.Errorf("%s 不稳定 K 线数为负：%d", label, result.UnstableBars)
	}
	if result.WalkStep != max(1, stepSize) {
		t.Errorf("%s 滚动步长为 %d，期望 %d", label, result.WalkStep, max(1, stepSize))
	}
	available := series.Len() - result.UnstableBars
	if available <= 0 {
		if result.WalkWidth != windowSize {
			t.Errorf("%s 无可用窗口时宽度为 %d，期望 %d", label, result.WalkWidth, windowSize)
		}
		if len(result.WalkForward) != 0 {
			t.Errorf("%s 无可用窗口时应返回空列表，实际 %d", label, len(result.WalkForward))
		}
	} else {
		effectiveWindow := min(windowSize, available)
		if result.WalkWidth != effectiveWindow {
			t.Errorf("%s 宽度为 %d，期望 %d", label, result.WalkWidth, effectiveWindow)
		}
		expectedWindows := 0
		if available >= effectiveWindow {
			expectedWindows = (available-effectiveWindow)/max(1, stepSize) + 1
		}
		if len(result.WalkForward) != expectedWindows {
			t.Errorf("%s 滚动窗口数量为 %d，期望 %d", label, len(result.WalkForward), expectedWindows)
		}
		start := max(0, result.UnstableBars)
		for i, window := range result.WalkForward {
			wantStart := start + i*max(1, stepSize)
			if window.StartIndex != wantStart {
				t.Errorf("%s 第 %d 个窗口起点为 %d，期望 %d", label, i, window.StartIndex, wantStart)
			}
			if window.EndIndex != window.StartIndex+result.WalkWidth-1 {
				t.Errorf("%s 第 %d 个窗口终点为 %d，期望 %d",
					label, i, window.EndIndex, window.StartIndex+result.WalkWidth-1)
			}
			if window.StartIndex < result.UnstableBars || window.EndIndex >= series.Len() {
				t.Errorf("%s 第 %d 个窗口越界：%d -> %d", label, i, window.StartIndex, window.EndIndex)
			}
			if i > 0 && window.StartIndex <= result.WalkForward[i-1].StartIndex {
				t.Errorf("%s 第 %d 个窗口未向前推进", label, i)
			}
			expected := expectedTrendEvaluations(window.StartIndex, window.EndIndex, series.Len(), result.UnstableBars, lookaheadBars)
			assertTrendAccuracy(t, label+" 窗口 "+strconv.Itoa(i), window.Accuracy, expected)
			if window.Accuracy.TotalPredictions > result.Backtest.TotalPredictions ||
				window.Accuracy.SkippedPredictions > result.Backtest.SkippedPredictions {
				t.Errorf("%s 第 %d 个窗口计数超过全区间回测：%+v 与 %+v", label, i, window.Accuracy, result.Backtest)
			}
		}
	}
	expected := expectedTrendEvaluations(0, series.Len()-1, series.Len(), result.UnstableBars, lookaheadBars)
	assertTrendAccuracy(t, label+" 全区间", result.Backtest, expected)
}

func TestTrendBacktestProperties(t *testing.T) {
	series := syntheticTrendSeries(t, 80)
	result, err := elliottwave.RunTrendBacktestWith(series, ta.ElliottMinor, 5, 0.2, 30, 15)
	if err != nil {
		t.Fatal(err)
	}
	assertTrendResultProperties(t, "自定义参数", series, result, ta.ElliottMinor, 5, 0.2, 30, 15)
	if len(result.WalkForward) == 0 {
		t.Fatal("80 根 K 线应产生滚动窗口")
	}
	repeat, err := elliottwave.RunTrendBacktestWith(series, ta.ElliottMinor, 5, 0.2, 30, 15)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result, repeat) {
		t.Error("重复运行趋势回测结果不一致")
	}

	defaults, err := elliottwave.RunTrendBacktest(series, ta.ElliottMinor)
	if err != nil {
		t.Fatal(err)
	}
	assertTrendResultProperties(t, "默认参数", series, defaults, ta.ElliottMinor,
		elliottwave.DefaultTrendLookaheadBars, elliottwave.DefaultTrendMinStrength,
		elliottwave.DefaultTrendWindow, elliottwave.DefaultTrendStep)
}

func TestTrendBacktestBoundariesAndValidation(t *testing.T) {
	short := syntheticTrendSeries(t, 5)
	result, err := elliottwave.RunTrendBacktestWith(short, ta.ElliottMinor, 5, 0.2, 30, 0)
	if err != nil {
		t.Fatal(err)
	}
	assertTrendResultProperties(t, "短行情", short, result, ta.ElliottMinor, 5, 0.2, 30, 0)
	if result.WalkStep != 1 {
		t.Errorf("非正步长应归一为 1，实际 %d", result.WalkStep)
	}
	if len(result.WalkForward) != 0 || result.Backtest.TotalPredictions != 0 || result.Backtest.SkippedPredictions != 0 {
		t.Errorf("预热期不足时应无预测：%+v / %+v", result.WalkForward, result.Backtest)
	}
	if _, err := elliottwave.RunTrendBacktest(nil, ta.ElliottPrimary); err == nil {
		t.Error("nil 行情应被拒绝")
	}
	emptySeries, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := elliottwave.RunTrendBacktest(emptySeries, ta.ElliottPrimary); err == nil {
		t.Error("空行情应被拒绝")
	}
	if _, err := elliottwave.RunTrendBacktestWith(short, ta.ElliottMinor, 0, 0.2, 30, 10); err == nil {
		t.Error("非正远望周期应被拒绝")
	}
	if _, err := elliottwave.RunTrendBacktestWith(short, ta.ElliottMinor, 5, 0.2, 0, 10); err == nil {
		t.Error("非正窗口周期应被拒绝")
	}
	if _, err := elliottwave.RunTrendBacktestWith(short, ta.ElliottMinor, -1, 0.2, -5, 10); err == nil {
		t.Error("负远望与窗口周期应被拒绝")
	}

	zero := elliottwave.TrendAccuracy{}
	if !math.IsNaN(zero.Accuracy()) || !math.IsNaN(zero.BullishAccuracy()) || !math.IsNaN(zero.BearishAccuracy()) {
		t.Error("零分母准确率应为 NaN")
	}
	metrics := elliottwave.TrendAccuracy{
		TotalPredictions: 4, CorrectPredictions: 3,
		BullishPredictions: 2, BullishCorrect: 2,
		BearishPredictions: 2, BearishCorrect: 1,
	}
	assertTrendRatio(t, "Accuracy", metrics.Accuracy(), 3, 4)
	assertTrendRatio(t, "BullishAccuracy", metrics.BullishAccuracy(), 2, 2)
	assertTrendRatio(t, "BearishAccuracy", metrics.BearishAccuracy(), 1, 2)

	dated := syntheticTrendSeries(t, 3)
	if got := elliottwave.DescribeTrendRange(dated, 0, 2); got != "2024-01-02 -> 2024-01-04" {
		t.Errorf("日期范围描述为 %q", got)
	}
}
