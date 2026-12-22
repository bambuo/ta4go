package analysis_test

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/analysis"
	"github.com/biuware/ta4go/examples/datasources"
	"github.com/biuware/ta4go/num"
)

func loadAAPL(t *testing.T) *ta.Series {
	t.Helper()
	series, err := datasources.LoadCSVSeries(resource("AAPL-PT1D-20130102_20131231.csv"))
	if err != nil || series == nil || series.Len() == 0 {
		t.Fatalf("加载 AAPL 行情失败：%v", err)
	}
	return series
}

func syntheticDailySeries(t *testing.T, count int) *ta.Series {
	t.Helper()
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	bars := make([]ta.Bar, count)
	for i := range bars {
		closePrice := 100 + 6*math.Sin(float64(i)*0.8) + 0.05*float64(i)
		openPrice := 100 + 6*math.Sin(float64(i-1)*0.8) + 0.05*float64(i-1)
		if i == 0 {
			openPrice = closePrice
		}
		high := math.Max(openPrice, closePrice) + 1
		low := math.Min(openPrice, closePrice) - 1
		bars[i] = ta.Bar{
			Period: 24 * time.Hour,
			End:    start.Add(time.Duration(i+1) * 24 * time.Hour),
			Open:   num.Double(openPrice),
			High:   num.Double(high),
			Low:    num.Double(low),
			Close:  num.Double(closePrice),
			Volume: num.Double(1000),
		}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func expectedSwingMethods() []string {
	return []string{"ZIGZAG", "FRACTAL", "ADAPTIVE_ZIGZAG", "SLOPE_CHANGE", "PROMINENCE", "CONSENSUS"}
}

func checkHeadroomObservations(t *testing.T, datasetName string, seriesLen int, observations []analysis.TrendLineHeadroomObservation) {
	t.Helper()
	if len(observations) != 4 {
		t.Fatalf("%s 应产生 4 条余量观察，得到 %d", datasetName, len(observations))
	}
	wantLookback := min(seriesLen, analysis.TrendLineDefaultLookback)
	seen := make(map[string]bool)
	for _, observation := range observations {
		if observation.DatasetName != datasetName {
			t.Errorf("观察数据集名为 %q，期望 %q", observation.DatasetName, datasetName)
		}
		if observation.Lookback != wantLookback || observation.Lookback <= 0 {
			t.Errorf("%s 回溯长度 %d，期望 %d", datasetName, observation.Lookback, wantLookback)
		}
		if observation.Method != "FRACTAL" && observation.Method != "ZIGZAG" {
			t.Errorf("未知摆动方法 %q", observation.Method)
		}
		if observation.Side != "SUPPORT" && observation.Side != "RESISTANCE" {
			t.Errorf("未知价格侧 %q", observation.Side)
		}
		key := observation.Method + "/" + observation.Side
		if seen[key] {
			t.Errorf("观察组合 %s 重复出现", key)
		}
		seen[key] = true
		stats := observation.Stats
		if stats.MaxSwings < 0 || stats.MaxPairs < 0 {
			t.Errorf("%s 摆动统计为负：%+v", key, stats)
		}
		if expected := stats.MaxSwings * (stats.MaxSwings - 1) / 2; stats.MaxPairs != expected {
			t.Errorf("%s 最大候选对数 %d，期望 %d", key, stats.MaxPairs, expected)
		}
		if stats.MaxSwings > ta.DefaultMaxTrendLineSwingPoints || stats.MaxSwings > analysis.TrendLineHeadroomSwingLimit {
			t.Errorf("%s 最大摆动点数 %d 超出容量限制", key, stats.MaxSwings)
		}
		if stats.MaxPairs > ta.DefaultMaxTrendLineCandidatePairs || stats.MaxPairs > analysis.TrendLineHeadroomPairLimit {
			t.Errorf("%s 最大候选对数 %d 超出容量限制", key, stats.MaxPairs)
		}
	}
	for _, want := range []string{"FRACTAL/SUPPORT", "FRACTAL/RESISTANCE", "ZIGZAG/SUPPORT", "ZIGZAG/RESISTANCE"} {
		if !seen[want] {
			t.Errorf("缺少观察组合 %s", want)
		}
	}
}

func TestLoadRecentEthSeriesProperties(t *testing.T) {
	eth, err := analysis.LoadRecentEthSeries(resource(""))
	if err != nil {
		t.Fatal(err)
	}
	wantDurations := []time.Duration{5 * time.Minute, 15 * time.Minute, time.Hour, 4 * time.Hour, 24 * time.Hour}
	if len(eth) != len(wantDurations) {
		t.Fatalf("ETH 周期数量 %d，期望 %d", len(eth), len(wantDurations))
	}
	for i, item := range eth {
		if item.Duration != wantDurations[i] {
			t.Errorf("第 %d 个周期为 %s，期望 %s", i, item.Duration, wantDurations[i])
		}
		series := item.Series
		if series == nil || series.Len() == 0 {
			t.Fatalf("%s 行情为空", item.Duration)
		}
		var previousEnd time.Time
		for j := 0; j < series.Len(); j++ {
			bar := series.Bar(j)
			if bar.Period != item.Duration {
				t.Errorf("%s 第 %d 根周期为 %s", item.Duration, j, bar.Period)
			}
			high, low, open, closePrice := bar.High.Float64(), bar.Low.Float64(), bar.Open.Float64(), bar.Close.Float64()
			if low > high || open < low || open > high || closePrice < low || closePrice > high {
				t.Errorf("%s 第 %d 根 OHLC 关系无效：O=%g H=%g L=%g C=%g", item.Duration, j, open, high, low, closePrice)
			}
			if !finite(bar.Volume.Float64()) || bar.Volume.Float64() < 0 {
				t.Errorf("%s 第 %d 根成交量为 %s", item.Duration, j, bar.Volume)
			}
			if j > 0 && !bar.End.After(previousEnd) {
				t.Errorf("%s 第 %d 根结束时间 %s 未晚于前一根 %s", item.Duration, j, bar.End, previousEnd)
			}
			previousEnd = bar.End
		}
	}
	if eth[1].Series.Len() >= eth[0].Series.Len() {
		t.Errorf("15 分钟聚合长度 %d 应小于 5 分钟长度 %d", eth[1].Series.Len(), eth[0].Series.Len())
	}
	again, err := analysis.LoadRecentEthSeries(resource(""))
	if err != nil {
		t.Fatal(err)
	}
	for i := range eth {
		if again[i].Duration != eth[i].Duration || again[i].Series.Len() != eth[i].Series.Len() {
			t.Errorf("重复加载第 %d 个周期结果不一致", i)
		}
	}
	if _, err := analysis.LoadRecentEthSeries("missing-resources"); err == nil {
		t.Error("缺失资源目录应报错")
	}
}

func TestAnalyzeTrendLineHeadroomProperties(t *testing.T) {
	aapl := loadAAPL(t)
	observations, err := analysis.AnalyzeTrendLineHeadroom(analysis.TrendLineDataset{Name: "AAPL", Series: aapl})
	if err != nil {
		t.Fatal(err)
	}
	checkHeadroomObservations(t, "AAPL", aapl.Len(), observations)
	sawSwings := false
	for _, observation := range observations {
		if observation.Stats.MaxSwings > 0 {
			sawSwings = true
		}
	}
	if !sawSwings {
		t.Error("真实 AAPL 行情应至少识别出一处摆动点")
	}
	repeat, err := analysis.AnalyzeTrendLineHeadroom(analysis.TrendLineDataset{Name: "AAPL", Series: aapl})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%+v", repeat) != fmt.Sprintf("%+v", observations) {
		t.Error("重复计算趋势线容量余量结果不一致")
	}

	short := syntheticDailySeries(t, 12)
	shortObservations, err := analysis.AnalyzeTrendLineHeadroom(analysis.TrendLineDataset{Name: "short", Series: short})
	if err != nil {
		t.Fatal(err)
	}
	checkHeadroomObservations(t, "short", short.Len(), shortObservations)
	if shortObservations[0].Lookback != short.Len() {
		t.Errorf("短序列回溯长度 %d 应等于序列长度 %d", shortObservations[0].Lookback, short.Len())
	}

	if _, err := analysis.AnalyzeTrendLineHeadroom(analysis.TrendLineDataset{Name: "nil", Series: nil}); err == nil {
		t.Error("nil 行情应被容量余量分析拒绝")
	}
	if _, err := analysis.AnalyzeTrendLineHeadroom(analysis.TrendLineDataset{Name: "empty", Series: emptySeries(t)}); err == nil {
		t.Error("空行情应被容量余量分析拒绝")
	}
}

func segmentSignature(segments map[string]*ta.TrendLineSegment) string {
	keys := make([]string, 0, len(segments))
	for key := range segments {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	var builder strings.Builder
	for _, key := range keys {
		segment := segments[key]
		if segment == nil {
			fmt.Fprintf(&builder, "%s=nil;", key)
			continue
		}
		fmt.Fprintf(&builder, "%s=%d-%d,%d-%d,%s,%s,%d,%d,%v,%.12g;",
			key, segment.FirstIndex, segment.SecondIndex, segment.WindowStart, segment.WindowEnd,
			segment.Slope.String(), segment.Intercept.String(),
			segment.TouchCount, segment.OutsideCount, segment.TouchesExtreme, segment.Score)
	}
	return builder.String()
}

func checkSegments(t *testing.T, seriesLen int, segments map[string]*ta.TrendLineSegment) {
	t.Helper()
	if len(segments) != 6 {
		t.Fatalf("趋势线片段数量 %d，期望 6", len(segments))
	}
	for _, key := range []string{
		"Support (default)", "Support (touchCountBiasPreset)", "Support (extremeSwingBiasPreset)",
		"Resistance (default)", "Resistance (touchCountBiasPreset)", "Resistance (extremeSwingBiasPreset)",
	} {
		if _, ok := segments[key]; !ok {
			t.Errorf("缺少趋势线片段 %q", key)
		}
	}
	for key, segment := range segments {
		if segment == nil {
			continue
		}
		if segment.FirstIndex < 0 || segment.SecondIndex >= seriesLen || segment.FirstIndex >= segment.SecondIndex {
			t.Errorf("%s 端点索引无效：%d..%d（序列长度 %d）", key, segment.FirstIndex, segment.SecondIndex, seriesLen)
		}
		if segment.WindowStart < 0 || segment.WindowEnd >= seriesLen || segment.WindowStart > segment.FirstIndex || segment.WindowEnd < segment.SecondIndex {
			t.Errorf("%s 窗口 [%d,%d] 未包含端点 %d..%d", key, segment.WindowStart, segment.WindowEnd, segment.FirstIndex, segment.SecondIndex)
		}
		if !finite(segment.Slope.Float64()) || !finite(segment.Intercept.Float64()) || !finite(segment.Score) {
			t.Errorf("%s 几何或评分非有限：slope=%s intercept=%s score=%g", key, segment.Slope, segment.Intercept, segment.Score)
		}
		if segment.TouchCount < 0 || segment.OutsideCount < 0 {
			t.Errorf("%s 触碰/越界计数为负：%d/%d", key, segment.TouchCount, segment.OutsideCount)
		}
	}
}

func TestBuildTrendLineSwingArtifactsProperties(t *testing.T) {
	aapl := loadAAPL(t)
	artifacts, err := analysis.BuildTrendLineSwingArtifacts(aapl, 20, 3)
	if err != nil {
		t.Fatal(err)
	}
	if artifacts.Series != aapl {
		t.Error("图表分析产物应保留输入行情")
	}
	if artifacts.TrendLines.Support == nil || artifacts.TrendLines.SupportTouchBiased == nil || artifacts.TrendLines.SupportExtremeBiased == nil ||
		artifacts.TrendLines.Resistance == nil || artifacts.TrendLines.ResistanceTouchBiased == nil || artifacts.TrendLines.ResistanceExtremeBiased == nil {
		t.Error("趋势线变体不应为空")
	}
	if artifacts.Swings.FractalLows == nil || artifacts.Swings.FractalHighs == nil ||
		artifacts.Swings.ZigZagLows == nil || artifacts.Swings.ZigZagHighs == nil {
		t.Error("摆动标记变体不应为空")
	}
	segments := analysis.WarmTrendLineSegments(artifacts)
	checkSegments(t, aapl.Len(), segments)
	nonNil := 0
	for _, segment := range segments {
		if segment != nil {
			nonNil++
		}
	}
	if nonNil == 0 {
		t.Error("真实 AAPL 行情命中至少应生成一条活动趋势线片段")
	}

	again, err := analysis.BuildTrendLineSwingArtifacts(aapl, 20, 3)
	if err != nil {
		t.Fatal(err)
	}
	if got := segmentSignature(analysis.WarmTrendLineSegments(again)); got != segmentSignature(segments) {
		t.Errorf("重复构建趋势线产物不一致：\n首次=%s\n再次=%s", segmentSignature(segments), got)
	}

	short := syntheticDailySeries(t, 12)
	shortArtifacts, err := analysis.BuildTrendLineSwingArtifacts(short, 5, 2)
	if err != nil {
		t.Fatal(err)
	}
	checkSegments(t, short.Len(), analysis.WarmTrendLineSegments(shortArtifacts))

	for label, bad := range map[string]*ta.Series{"nil": nil, "空行情": emptySeries(t)} {
		if _, err := analysis.BuildTrendLineSwingArtifacts(bad, 20, 2); err == nil {
			t.Errorf("%s 行情应被趋势线产物构建拒绝", label)
		}
	}
	if _, err := analysis.BuildTrendLineSwingArtifacts(aapl, 1, 2); err == nil {
		t.Error("回溯长度小于二应被拒绝")
	}
	if _, err := analysis.BuildTrendLineSwingArtifacts(aapl, 20, 1); err == nil {
		t.Error("周围 K 线数量小于二应被拒绝")
	}
}

func TestAnalyzeRecentEthSwingsProperties(t *testing.T) {
	eth, err := analysis.LoadRecentEthSeries(resource(""))
	if err != nil {
		t.Fatal(err)
	}
	input := []analysis.RecentEthSeries{
		{Duration: eth[0].Duration, Series: tailSeries(t, eth[0].Series, 48)},
		{Duration: eth[2].Duration, Series: tailSeries(t, eth[2].Series, 48)},
	}
	observations, err := analysis.AnalyzeRecentEthSwings(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(observations) != len(input)*6 {
		t.Fatalf("摆动观察数量 %d，期望 %d", len(observations), len(input)*6)
	}
	expectedMethods := expectedSwingMethods()
	byDuration := make(map[time.Duration]map[string]int)
	for _, observation := range observations {
		seriesLen := 0
		for _, item := range input {
			if item.Duration == observation.Duration {
				seriesLen = item.Series.Len()
				break
			}
		}
		if seriesLen == 0 {
			t.Errorf("观察周期 %s 不在输入中", observation.Duration)
			continue
		}
		if !slices.Contains(expectedMethods, observation.Method) {
			t.Errorf("未知摆动方法 %q", observation.Method)
		}
		if byDuration[observation.Duration] == nil {
			byDuration[observation.Duration] = make(map[string]int)
		}
		byDuration[observation.Duration][observation.Method]++
		if observation.HighCount < 0 || observation.LowCount < 0 {
			t.Errorf("%s/%s 摆动计数为负：%d/%d", observation.Duration, observation.Method, observation.HighCount, observation.LowCount)
		}
		checkSide := func(side string, count, latest, confirmation int) {
			t.Helper()
			if count == 0 {
				if latest != -1 || confirmation != -1 {
					t.Errorf("%s/%s %s 计数为零但索引为 %d/%d", observation.Duration, observation.Method, side, latest, confirmation)
				}
				return
			}
			if latest < 0 || latest >= seriesLen {
				t.Errorf("%s/%s %s 最新索引 %d 超出 [0,%d]", observation.Duration, observation.Method, side, latest, seriesLen-1)
				return
			}
			if confirmation < latest || confirmation >= seriesLen {
				t.Errorf("%s/%s %s 确认索引 %d 无效（最新 %d，序列长度 %d）",
					observation.Duration, observation.Method, side, confirmation, latest, seriesLen)
			}
		}
		checkSide("高点", observation.HighCount, observation.LatestHighIndex, observation.LatestHighConfirmationIndex)
		checkSide("低点", observation.LowCount, observation.LatestLowIndex, observation.LatestLowConfirmationIndex)
	}
	for _, item := range input {
		methods := byDuration[item.Duration]
		if len(methods) != len(expectedMethods) {
			t.Errorf("%s 周期方法种类 %d，期望 %d：%v", item.Duration, len(methods), len(expectedMethods), methods)
		}
		for _, method := range expectedMethods {
			if methods[method] != 1 {
				t.Errorf("%s/%s 出现 %d 次，期望 1 次", item.Duration, method, methods[method])
			}
		}
	}

	repeat, err := analysis.AnalyzeRecentEthSwings(input)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%+v", repeat) != fmt.Sprintf("%+v", observations) {
		t.Error("重复运行近期 ETH 摆动分析结果不一致")
	}

	emptyInput, err := analysis.AnalyzeRecentEthSwings(nil)
	if err != nil || len(emptyInput) != 0 {
		t.Errorf("空输入应返回空观察且无错误，得到 len=%d err=%v", len(emptyInput), err)
	}
	if _, err := analysis.AnalyzeRecentEthSwings([]analysis.RecentEthSeries{{Duration: time.Hour, Series: nil}}); err == nil {
		t.Error("nil 行情应被摆动分析拒绝")
	}
	if _, err := analysis.AnalyzeRecentEthSwings([]analysis.RecentEthSeries{{Duration: time.Hour, Series: emptySeries(t)}}); err == nil {
		t.Error("空行情应被摆动分析拒绝")
	}
}

func writeSyntheticOHLCV(t *testing.T, path string, count int, start time.Time, step time.Duration) {
	t.Helper()
	var builder strings.Builder
	builder.WriteString("date,open,high,low,close,volume\n")
	for i := 0; i < count; i++ {
		closePrice := 100 + 8*math.Sin(float64(i)*0.7) + 0.05*float64(i)
		openPrice := 100 + 8*math.Sin(float64(i-1)*0.7) + 0.05*float64(i-1)
		if i == 0 {
			openPrice = closePrice
		}
		high := math.Max(openPrice, closePrice) + 1
		low := math.Min(openPrice, closePrice) - 1
		date := start.Add(time.Duration(i) * step).Format("2006-01-02")
		fmt.Fprintf(&builder, "%s,%.2f,%.2f,%.2f,%.2f,%.2f\n", date, openPrice, high, low, closePrice, 1000+float64(i))
	}
	if err := os.WriteFile(path, []byte(builder.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeSyntheticBitstamp(t *testing.T, path string, count int, start time.Time, step time.Duration) {
	t.Helper()
	var builder strings.Builder
	builder.WriteString("timestamp,price,amount\n")
	for i := 0; i < count; i++ {
		price := 100 + 8*math.Sin(float64(i)*0.2) + 0.01*float64(i)
		at := start.Add(time.Duration(i) * step)
		fmt.Fprintf(&builder, "%d,%.2f,%.2f\n", at.Unix(), price, 1.5+float64(i%3))
	}
	if err := os.WriteFile(path, []byte(builder.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeSyntheticCandles(t *testing.T, path string, count int, start time.Time, step time.Duration) {
	t.Helper()
	type candle struct {
		Start  string `json:"start"`
		Open   string `json:"open"`
		High   string `json:"high"`
		Low    string `json:"low"`
		Close  string `json:"close"`
		Volume string `json:"volume"`
	}
	candles := make([]candle, count)
	for i := range candles {
		closePrice := 100 + 8*math.Sin(float64(i)*0.7) + 0.05*float64(i)
		openPrice := 100 + 8*math.Sin(float64(i-1)*0.7) + 0.05*float64(i-1)
		if i == 0 {
			openPrice = closePrice
		}
		high := math.Max(openPrice, closePrice) + 1
		low := math.Min(openPrice, closePrice) - 1
		candles[i] = candle{
			Start:  fmt.Sprintf("%d", start.Add(time.Duration(i)*step).Unix()),
			Open:   fmt.Sprintf("%.2f", openPrice),
			High:   fmt.Sprintf("%.2f", high),
			Low:    fmt.Sprintf("%.2f", low),
			Close:  fmt.Sprintf("%.2f", closePrice),
			Volume: fmt.Sprintf("%.2f", 1000+float64(i)),
		}
	}
	data, err := json.Marshal(map[string]any{"candles": candles})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeSyntheticResources(t *testing.T, dir string) {
	t.Helper()
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	// 容量余量验证使用的五个数据集。
	writeSyntheticOHLCV(t, filepath.Join(dir, "AAPL-PT1D-20130102_20131231.csv"), 50, start, 24*time.Hour)
	writeSyntheticBitstamp(t, filepath.Join(dir, "Bitstamp-BTC-USD-PT5M-20131125_20131201.csv"), 180, start, 30*time.Second)
	writeSyntheticCandles(t, filepath.Join(dir, "Binance-ETH-USD-PT5M-20230313_20230315.json"), 50, start, 5*time.Minute)
	writeSyntheticCandles(t, filepath.Join(dir, "Coinbase-ETH-USD-PT1D-20241105_20251020.json"), 50, start, 24*time.Hour)
	writeSyntheticCandles(t, filepath.Join(dir, "Coinbase-ETH-USD-PT1D-20160517_20251028.json"), 50, start, 24*time.Hour)
	// 近期 ETH 摆动验证使用的四个独立周期，15 分钟由 5 分钟聚合得到。
	writeSyntheticCandles(t, filepath.Join(dir, "Coinbase-ETH-USD-PT5M-20260721_20260723.json"), 60, start, 5*time.Minute)
	writeSyntheticCandles(t, filepath.Join(dir, "Coinbase-ETH-USD-PT1H-20260718_20260723.json"), 30, start, time.Hour)
	writeSyntheticCandles(t, filepath.Join(dir, "Coinbase-ETH-USD-PT4H-20260401_20260723.json"), 24, start, 4*time.Hour)
	writeSyntheticCandles(t, filepath.Join(dir, "Coinbase-ETH-USD-PT1D-20260101_20260723.json"), 16, start, 24*time.Hour)
}

func swingReportSignature(result analysis.TrendLineSwingResult) string {
	return fmt.Sprintf("headroom=%+v|summary=%+v|swing=%+v|recent=%d", result.Headroom, result.Summary, result.SwingReport, len(result.RecentEth))
}

func TestRunTrendLineSwingAnalysisProperties(t *testing.T) {
	dir := t.TempDir()
	writeSyntheticResources(t, dir)
	result, err := analysis.RunTrendLineSwingAnalysis(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.RecentEth) != 5 {
		t.Fatalf("近期 ETH 周期数量 %d，期望 5", len(result.RecentEth))
	}
	wantDurations := []time.Duration{5 * time.Minute, 15 * time.Minute, time.Hour, 4 * time.Hour, 24 * time.Hour}
	lengthByDuration := make(map[time.Duration]int, len(result.RecentEth))
	for i, item := range result.RecentEth {
		if item.Duration != wantDurations[i] {
			t.Errorf("第 %d 个近期周期为 %s，期望 %s", i, item.Duration, wantDurations[i])
		}
		if item.Series == nil || item.Series.Len() == 0 {
			t.Fatalf("%s 近期 ETH 行情为空", item.Duration)
		}
		lengthByDuration[item.Duration] = item.Series.Len()
	}

	if len(result.Headroom) != 20 {
		t.Fatalf("容量余量观察数量 %d，期望 20", len(result.Headroom))
	}
	datasetNames := []string{
		"AAPL-PT1D-20130102_20131231.csv", "Bitstamp-BTC-USD-PT5M-20131125_20131201.csv",
		"Binance-ETH-USD-PT5M-20230313_20230315.json", "Coinbase-ETH-USD-PT1D-20241105_20251020.json",
		"Coinbase-ETH-USD-PT1D-20160517_20251028.json",
	}
	byDataset := make(map[string][]analysis.TrendLineHeadroomObservation)
	maxSwings, maxPairs := 0, 0
	for _, observation := range result.Headroom {
		byDataset[observation.DatasetName] = append(byDataset[observation.DatasetName], observation)
		maxSwings = max(maxSwings, observation.Stats.MaxSwings)
		maxPairs = max(maxPairs, observation.Stats.MaxPairs)
		if observation.Lookback <= 0 || observation.Lookback > analysis.TrendLineDefaultLookback {
			t.Errorf("%s 回溯长度 %d 无效", observation.DatasetName, observation.Lookback)
		}
		if expected := observation.Stats.MaxSwings * (observation.Stats.MaxSwings - 1) / 2; observation.Stats.MaxPairs != expected {
			t.Errorf("%s 最大候选对数 %d，期望 %d", observation.DatasetName, observation.Stats.MaxPairs, expected)
		}
		if observation.Stats.MaxSwings > analysis.TrendLineHeadroomSwingLimit || observation.Stats.MaxPairs > analysis.TrendLineHeadroomPairLimit {
			t.Errorf("%s 统计 %+v 超出容量限制", observation.DatasetName, observation.Stats)
		}
	}
	for _, name := range datasetNames {
		observations := byDataset[name]
		if len(observations) != 4 {
			t.Errorf("数据集 %s 产生 %d 条观察，期望 4", name, len(observations))
		}
		for _, observation := range observations {
			if observation.Method != "FRACTAL" && observation.Method != "ZIGZAG" {
				t.Errorf("%s 未知方法 %q", name, observation.Method)
			}
			if observation.Side != "SUPPORT" && observation.Side != "RESISTANCE" {
				t.Errorf("%s 未知价格侧 %q", name, observation.Side)
			}
		}
	}
	if len(byDataset) != len(datasetNames) {
		t.Errorf("观察数据集数量 %d，期望 %d", len(byDataset), len(datasetNames))
	}

	summary := result.Summary
	if summary.Datasets != len(datasetNames) {
		t.Errorf("汇总数据集数量 %d，期望 %d", summary.Datasets, len(datasetNames))
	}
	if summary.SwingCap != ta.DefaultMaxTrendLineSwingPoints || summary.PairCap != ta.DefaultMaxTrendLineCandidatePairs {
		t.Errorf("汇总容量 %d/%d 与默认常量不一致", summary.SwingCap, summary.PairCap)
	}
	if summary.SwingLimit != analysis.TrendLineHeadroomSwingLimit || summary.PairLimit != analysis.TrendLineHeadroomPairLimit {
		t.Errorf("汇总容量限制 %d/%d 与常量不一致", summary.SwingLimit, summary.PairLimit)
	}
	if summary.SwingLimit > summary.SwingCap || summary.PairLimit > summary.PairCap {
		t.Errorf("汇总容量限制超过总容量：%+v", summary)
	}
	if summary.MaxSwings != maxSwings || summary.MaxPairs != maxPairs {
		t.Errorf("汇总峰值 %d/%d 与观察最大值 %d/%d 不一致", summary.MaxSwings, summary.MaxPairs, maxSwings, maxPairs)
	}
	if summary.MaxSwings > summary.SwingLimit || summary.MaxPairs > summary.PairLimit {
		t.Errorf("汇总峰值超出容量限制：%+v", summary)
	}

	if len(result.SwingReport) != 30 {
		t.Fatalf("ETH 摆动报告数量 %d，期望 30", len(result.SwingReport))
	}
	expectedMethods := expectedSwingMethods()
	reportByDuration := make(map[time.Duration]map[string]int)
	for _, observation := range result.SwingReport {
		seriesLen, ok := lengthByDuration[observation.Duration]
		if !ok {
			t.Errorf("摆动报告周期 %s 不在近期 ETH 列表中", observation.Duration)
			continue
		}
		if !slices.Contains(expectedMethods, observation.Method) {
			t.Errorf("摆动报告出现未知方法 %q", observation.Method)
		}
		if reportByDuration[observation.Duration] == nil {
			reportByDuration[observation.Duration] = make(map[string]int)
		}
		reportByDuration[observation.Duration][observation.Method]++
		checkSide := func(side string, count, latest, confirmation int) {
			t.Helper()
			if count < 0 {
				t.Errorf("%s/%s %s 计数为负：%d", observation.Duration, observation.Method, side, count)
			}
			if count == 0 {
				if latest != -1 || confirmation != -1 {
					t.Errorf("%s/%s %s 计数为零但索引为 %d/%d", observation.Duration, observation.Method, side, latest, confirmation)
				}
				return
			}
			if latest < 0 || latest >= seriesLen {
				t.Errorf("%s/%s %s 最新索引 %d 超出 [0,%d]", observation.Duration, observation.Method, side, latest, seriesLen-1)
				return
			}
			if confirmation < latest || confirmation >= seriesLen {
				t.Errorf("%s/%s %s 确认索引 %d 无效（最新 %d，序列长度 %d）",
					observation.Duration, observation.Method, side, confirmation, latest, seriesLen)
			}
		}
		checkSide("高点", observation.HighCount, observation.LatestHighIndex, observation.LatestHighConfirmationIndex)
		checkSide("低点", observation.LowCount, observation.LatestLowIndex, observation.LatestLowConfirmationIndex)
	}
	for _, duration := range wantDurations {
		methods := reportByDuration[duration]
		if len(methods) != len(expectedMethods) {
			t.Errorf("%s 周期摆动方法种类 %d，期望 %d：%v", duration, len(methods), len(expectedMethods), methods)
		}
		for _, method := range expectedMethods {
			if methods[method] != 1 {
				t.Errorf("%s/%s 出现 %d 次，期望 1 次", duration, method, methods[method])
			}
		}
	}

	repeat, err := analysis.RunTrendLineSwingAnalysis(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, baseline := swingReportSignature(repeat), swingReportSignature(result); got != baseline {
		t.Errorf("重复运行趋势线与摆动分析不一致：\n首次=%s\n再次=%s", baseline, got)
	}
	if _, err := analysis.RunTrendLineSwingAnalysis(t.TempDir()); err == nil {
		t.Error("缺少数据集资源应报错")
	}
	if _, err := analysis.RunTrendLineSwingAnalysis("missing-resources"); err == nil {
		t.Error("缺失资源目录应报错")
	}
}
