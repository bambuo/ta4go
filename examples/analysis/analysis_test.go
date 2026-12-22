package analysis_test

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/analysis"
	"github.com/biuware/ta4go/examples/datasources"
)

func resource(name string) string {
	return filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources", name)
}

func load(t *testing.T, name string) *ta.Series {
	t.Helper()
	series, err := datasources.LoadJSONSeriesFromFile(resource(name))
	if err != nil || series == nil {
		t.Fatalf("加载 %s 失败：%v", name, err)
	}
	return series
}

// tailSeries 取真实行情的最后 n 根 K 线，既保留真实价格形态又控制测试耗时。
func tailSeries(t *testing.T, series *ta.Series, n int) *ta.Series {
	t.Helper()
	if n <= 0 || series == nil || series.Len() == 0 {
		t.Fatalf("无法从空行情截取尾部")
	}
	if n > series.Len() {
		n = series.Len()
	}
	bars := make([]ta.Bar, n)
	for i := range bars {
		bars[i] = series.Bar(series.Len() - n + i)
	}
	result, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func emptySeries(t *testing.T) *ta.Series {
	t.Helper()
	series, err := ta.NewSeries(nil)
	if err != nil || series == nil || series.Len() != 0 {
		t.Fatalf("构造空行情失败：%v", err)
	}
	return series
}

func almostEqual(got, want, tolerance float64) bool {
	return math.Abs(got-want) <= tolerance
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func checkFloat(t *testing.T, label string, got, want, tolerance float64) {
	t.Helper()
	if !finite(got) || !almostEqual(got, want, tolerance) {
		t.Errorf("%s 为 %g，期望 %g（容差 %g）", label, got, want, tolerance)
	}
}

func checkSynchronization(t *testing.T, label string, result ta.EventSynchronizationResult, tolerance int) {
	t.Helper()
	if !result.Available {
		t.Fatalf("%s 同步结果不可用", label)
	}
	if result.Start < 0 || result.End < result.Start {
		t.Fatalf("%s 同步区间无效：%d..%d", label, result.Start, result.End)
	}
	checkAscending := func(field string, indexes []int) {
		t.Helper()
		previous := -1
		for _, index := range indexes {
			if index < result.Start || index > result.End {
				t.Errorf("%s %s 索引 %d 超出 [%d,%d]", label, field, index, result.Start, result.End)
			}
			if index <= previous {
				t.Errorf("%s %s 未严格递增：%d 后出现 %d", label, field, previous, index)
			}
			previous = index
		}
	}
	checkAscending("未匹配预测", result.UnmatchedPredicted)
	checkAscending("未匹配参考", result.UnmatchedReference)
	matchedPredicted := make(map[int]bool, len(result.Matches))
	matchedReference := make(map[int]bool, len(result.Matches))
	offsets := make([]int, 0, len(result.Matches))
	signedSum, absoluteSum := 0.0, 0.0
	exact := 0
	for _, match := range result.Matches {
		if match.Predicted < result.Start || match.Predicted > result.End || match.Reference < result.Start || match.Reference > result.End {
			t.Errorf("%s 匹配 %+v 超出 [%d,%d]", label, match, result.Start, result.End)
		}
		if matchedPredicted[match.Predicted] {
			t.Errorf("%s 预测索引 %d 重复匹配", label, match.Predicted)
		}
		if matchedReference[match.Reference] {
			t.Errorf("%s 参考索引 %d 重复匹配", label, match.Reference)
		}
		matchedPredicted[match.Predicted] = true
		matchedReference[match.Reference] = true
		offset := match.Reference - match.Predicted
		if offset < -tolerance || offset > tolerance {
			t.Errorf("%s 匹配偏移 %d 超出 ±%d", label, offset, tolerance)
		}
		if offset == 0 {
			exact++
		}
		offsets = append(offsets, offset)
		signedSum += float64(offset)
		absoluteSum += math.Abs(float64(offset))
	}
	for _, index := range result.UnmatchedPredicted {
		if matchedPredicted[index] {
			t.Errorf("%s 预测索引 %d 同时属于匹配与未匹配", label, index)
		}
	}
	for _, index := range result.UnmatchedReference {
		if matchedReference[index] {
			t.Errorf("%s 参考索引 %d 同时属于匹配与未匹配", label, index)
		}
	}
	if result.Exact != exact {
		t.Errorf("%s 精确匹配计数 %d，实际偏移为零的匹配为 %d", label, result.Exact, exact)
	}
	predicted := len(result.Matches) + len(result.UnmatchedPredicted)
	reference := len(result.Matches) + len(result.UnmatchedReference)
	if predicted == 0 || reference == 0 {
		t.Fatalf("%s 应有非空事件集合，实际预测=%d 参考=%d", label, predicted, reference)
	}
	precision := float64(len(result.Matches)) / float64(predicted)
	recall := float64(len(result.Matches)) / float64(reference)
	f1 := 0.0
	if precision+recall > 0 {
		f1 = 2 * precision * recall / (precision + recall)
	}
	checkFloat(t, label+" 精确率", result.Precision.Float64(), precision, 1e-9)
	checkFloat(t, label+" 召回率", result.Recall.Float64(), recall, 1e-9)
	checkFloat(t, label+" F1", result.F1.Float64(), f1, 1e-9)
	if len(offsets) == 0 {
		return
	}
	count := float64(len(offsets))
	slices.Sort(offsets)
	median := float64(offsets[(len(offsets)-1)/2]+offsets[len(offsets)/2]) / 2
	checkFloat(t, label+" 平均有符号偏移", result.MeanSigned.Float64(), signedSum/count, 1e-9)
	checkFloat(t, label+" 平均绝对偏移", result.MeanAbsolute.Float64(), absoluteSum/count, 1e-9)
	checkFloat(t, label+" 中位有符号偏移", result.MedianSigned.Float64(), median, 1e-9)
	checkFloat(t, label+" 最小偏移", result.MinSigned.Float64(), float64(offsets[0]), 1e-9)
	checkFloat(t, label+" 最大偏移", result.MaxSigned.Float64(), float64(offsets[len(offsets)-1]), 1e-9)
}

func synchronizationSignature(result analysis.EventSynchronizationDemoResult) string {
	return fmt.Sprintf("high=%+v|low=%+v", result.SwingHighs, result.SwingLows)
}

func TestEventSynchronizationDemoProperties(t *testing.T) {
	series := load(t, "Coinbase-BTC-USD-PT1D-20230616_20231011.json")
	result, err := analysis.RunEventSynchronizationDemo(series)
	if err != nil {
		t.Fatal(err)
	}
	checkSynchronization(t, "波段高点", result.SwingHighs, 12)
	checkSynchronization(t, "波段低点", result.SwingLows, 12)

	// 修改首次返回结果中的切片不得污染后续调用，且重复运行结果一致。
	baseline := synchronizationSignature(result)
	corrupt := func(r *ta.EventSynchronizationResult) {
		for i := range r.Matches {
			r.Matches[i] = ta.EventMatch{Predicted: -1, Reference: -1}
		}
		for i := range r.UnmatchedPredicted {
			r.UnmatchedPredicted[i] = -1
		}
		for i := range r.UnmatchedReference {
			r.UnmatchedReference[i] = -1
		}
	}
	corrupt(&result.SwingHighs)
	corrupt(&result.SwingLows)
	repeat, err := analysis.RunEventSynchronizationDemo(series)
	if err != nil {
		t.Fatal(err)
	}
	if got := synchronizationSignature(repeat); got != baseline {
		t.Errorf("重复运行或修改返回切片影响了结果：\n首次=%s\n再次=%s", baseline, got)
	}

	for label, bad := range map[string]*ta.Series{"nil": nil, "空行情": emptySeries(t)} {
		if _, err := analysis.RunEventSynchronizationDemo(bad); err == nil {
			t.Errorf("%s 行情应被事件同步拒绝", label)
		}
	}
}

func leadLagSignature(result analysis.LeadLagDtwEventAnalysisResult) string {
	pointTokens := make([]string, len(result.Profile.Points))
	for i, point := range result.Profile.Points {
		pointTokens[i] = fmt.Sprintf("%d:%d:%s", point.Lag, point.SampleCount, point.Correlation.String())
	}
	mi := func(value ta.EventMutualInformationResult) string {
		return fmt.Sprintf("%d/%d/%s/%s/%s/%s/%d/%d",
			value.SampleCount, value.PositiveTargetCount,
			value.MutualInformationNats.String(), value.TargetEntropyNats.String(),
			value.NormalizedMutualInformation.String(), value.PositiveTargetRate.String(),
			value.RequestedBinCount, value.EffectiveBinCount)
	}
	return fmt.Sprintf("profile=%d/%d/%d/%d/%v/%d/%s/%v|dtw=%s|high=%s|low=%s",
		result.Profile.Index, result.Profile.Period, result.Profile.MinimumLag, result.Profile.MaximumLag,
		pointTokens, result.Profile.Selected.Lag, result.Profile.Selected.Correlation.String(),
		result.Profile.BestLags, result.DTWDistance.String(), mi(result.SwingHighMI), mi(result.SwingLowMI))
}

func checkMutualInformation(t *testing.T, label string, value ta.EventMutualInformationResult) {
	t.Helper()
	if value.SampleCount <= 0 {
		t.Fatalf("%s 样本数为 %d", label, value.SampleCount)
	}
	if value.PositiveTargetCount < 0 || value.PositiveTargetCount > value.SampleCount {
		t.Errorf("%s 正类计数 %d 超出样本数 %d", label, value.PositiveTargetCount, value.SampleCount)
	}
	if value.RequestedBinCount != value.Config.PredictorBinCount || value.RequestedBinCount < 2 {
		t.Errorf("%s 请求分箱数异常：%d（配置 %d）", label, value.RequestedBinCount, value.Config.PredictorBinCount)
	}
	if value.EffectiveBinCount < 1 || value.EffectiveBinCount > value.RequestedBinCount {
		t.Errorf("%s 实际分箱数 %d 超出 [1,%d]", label, value.EffectiveBinCount, value.RequestedBinCount)
	}
	rate := float64(value.PositiveTargetCount) / float64(value.SampleCount)
	checkFloat(t, label+" 正类比例", value.PositiveTargetRate.Float64(), rate, 1e-12)
	information := value.MutualInformationNats.Float64()
	entropy := value.TargetEntropyNats.Float64()
	normalized := value.NormalizedMutualInformation.Float64()
	for field, metric := range map[string]float64{
		"互信息": information, "目标熵": entropy, "归一化互信息": normalized,
	} {
		if !finite(metric) || metric < 0 {
			t.Errorf("%s %s 无效：%g", label, field, metric)
		}
	}
	if normalized > 1+1e-12 {
		t.Errorf("%s 归一化互信息 %g 大于一", label, normalized)
	}
	if finite(information) && finite(entropy) && information > entropy+1e-9 {
		t.Errorf("%s 互信息 %g 超过目标熵 %g", label, information, entropy)
	}
}

func TestLeadLagDtwEventAnalysisProperties(t *testing.T) {
	btc := load(t, "Coinbase-BTC-USD-PT1D-20230616_20231011.json")
	series := tailSeries(t, btc, 60)
	result, err := analysis.RunLeadLagDtwEventAnalysis(series)
	if err != nil {
		t.Fatal(err)
	}
	profile := result.Profile
	if profile.Index != series.Len()-1 {
		t.Errorf("滞后轮廓索引 %d，期望最后一根 %d", profile.Index, series.Len()-1)
	}
	if profile.MinimumLag >= 0 || profile.MaximumLag <= 0 || profile.MinimumLag > profile.MaximumLag {
		t.Errorf("滞后区间无效：%d..%d", profile.MinimumLag, profile.MaximumLag)
	}
	if profile.Period <= 0 {
		t.Errorf("滞后窗口周期为 %d", profile.Period)
	}
	expectedPoints := profile.MaximumLag - profile.MinimumLag + 1
	if len(profile.Points) != expectedPoints {
		t.Fatalf("滞后轮廓点数 %d，期望 %d", len(profile.Points), expectedPoints)
	}
	maxAbsolute := -1.0
	correlations := make(map[int]float64, len(profile.Points))
	for i, point := range profile.Points {
		wantLag := profile.MinimumLag + i
		if point.Lag != wantLag {
			t.Errorf("第 %d 个滞后点为 %d，期望 %d", i, point.Lag, wantLag)
		}
		correlation := point.Correlation.Float64()
		if math.IsNaN(correlation) {
			if point.SampleCount != 0 {
				t.Errorf("滞后 %d 相关系数为 NaN 但样本数为 %d", point.Lag, point.SampleCount)
			}
			continue
		}
		if point.SampleCount != profile.Period {
			t.Errorf("滞后 %d 样本数 %d，期望周期 %d", point.Lag, point.SampleCount, profile.Period)
		}
		if math.Abs(correlation) > 1+1e-9 {
			t.Errorf("滞后 %d 相关系数 %g 超出 [-1,1]", point.Lag, correlation)
		}
		correlations[point.Lag] = correlation
		maxAbsolute = math.Max(maxAbsolute, math.Abs(correlation))
	}
	if maxAbsolute < 0 {
		t.Fatalf("滞后轮廓没有任何已定义相关项")
	}
	var expectedBest []int
	for lag, correlation := range correlations {
		if math.Abs(math.Abs(correlation)-maxAbsolute) <= 1e-9 {
			expectedBest = append(expectedBest, lag)
		}
	}
	slices.Sort(expectedBest)
	if !slices.Equal(profile.BestLags, expectedBest) {
		t.Errorf("最佳滞后 %v，按最大绝对相关应为 %v", profile.BestLags, expectedBest)
	}
	if profile.Selected.Correlation.IsNaN() {
		t.Errorf("存在已定义相关项时选中相关不应为 NaN")
	}
	if !slices.Contains(profile.BestLags, profile.Selected.Lag) {
		t.Errorf("选中滞后 %d 不在最佳滞后 %v 中", profile.Selected.Lag, profile.BestLags)
	}
	if selectedCorrelation, ok := correlations[profile.Selected.Lag]; !ok || !almostEqual(profile.Selected.Correlation.Float64(), selectedCorrelation, 1e-12) {
		t.Errorf("选中相关 %s 与轮廓点不一致", profile.Selected.Correlation)
	}
	if !finite(result.DTWDistance.Float64()) || result.DTWDistance.Float64() < 0 {
		t.Errorf("DTW 距离无效：%s", result.DTWDistance)
	}
	checkMutualInformation(t, "波段高点互信息", result.SwingHighMI)
	checkMutualInformation(t, "波段低点互信息", result.SwingLowMI)
	if result.SwingHighMI.SampleCount != result.SwingLowMI.SampleCount {
		t.Errorf("高低点互信息样本数不一致：%d / %d", result.SwingHighMI.SampleCount, result.SwingLowMI.SampleCount)
	}
	if result.SwingHighMI.Config != result.SwingLowMI.Config {
		t.Errorf("高低点互信息配置不一致：%+v / %+v", result.SwingHighMI.Config, result.SwingLowMI.Config)
	}

	repeat, err := analysis.RunLeadLagDtwEventAnalysis(series)
	if err != nil {
		t.Fatal(err)
	}
	if got, baseline := leadLagSignature(repeat), leadLagSignature(result); got != baseline {
		t.Errorf("重复运行结果不一致：\n首次=%s\n再次=%s", baseline, got)
	}
	for label, bad := range map[string]*ta.Series{"nil": nil, "空行情": emptySeries(t)} {
		if _, err := analysis.RunLeadLagDtwEventAnalysis(bad); err == nil {
			t.Errorf("%s 行情应被领先滞后分析拒绝", label)
		}
	}
}

func redundancySignature(result analysis.IndicatorRedundancyDemoResult) string {
	var verdicts []string
	for _, verdict := range result.Report.Verdicts {
		verdicts = append(verdicts, fmt.Sprintf("%s:%v:%.12g:%.12g:%v:%.12g",
			verdict.Name, verdict.Redundant, verdict.SharedVariance, verdict.WorstPeriodSharedVariance,
			verdict.ExplainedBy, verdict.UniqueShare))
	}
	var reps []string
	for _, rep := range result.Sweep.Representatives() {
		reps = append(reps, fmt.Sprintf("%d", rep))
	}
	return fmt.Sprintf("report=%d/%d/%d/%.12g|verdicts=%v|sweep=%d/%d/%d/%.12g/curve=%v/reps=%v",
		result.Report.StartIndex, result.Report.EndIndex, result.Report.SampleCount, result.Report.Threshold,
		verdicts,
		result.Sweep.StartIndex, result.Sweep.EndIndex, result.Sweep.SampleCount, result.Sweep.Coverage,
		result.Sweep.CoverageCurve, reps)
}

func TestIndicatorRedundancyDemoProperties(t *testing.T) {
	full := load(t, "TradingView-INDEX_BTCUSD-PT1D-20091005_20260306.json")
	cutoff := time.Date(2017, 1, 1, 0, 0, 0, 0, time.UTC)

	// 子序列提取：切点准确、保持原始顺序，且所有保留 K 线开始时间不早于阈值。
	sub, err := analysis.SubSeriesFrom(full, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	firstIndex := -1
	for i := 0; i < full.Len(); i++ {
		bar := full.Bar(i)
		if !bar.End.Add(-bar.Period).Before(cutoff) {
			firstIndex = i
			break
		}
	}
	if firstIndex < 0 {
		t.Fatalf("真实数据中未找到不早于 %s 的 K 线", cutoff)
	}
	if sub.Len() != full.Len()-firstIndex {
		t.Fatalf("子序列长度 %d，期望 %d", sub.Len(), full.Len()-firstIndex)
	}
	if firstIndex > 0 {
		previous := full.Bar(firstIndex - 1)
		if !previous.End.Add(-previous.Period).Before(cutoff) {
			t.Errorf("切点前一根 K 线开始时间 %s 不应早于阈值", previous.End.Add(-previous.Period))
		}
	}
	for j := 0; j < sub.Len(); j++ {
		got := sub.Bar(j)
		want := full.Bar(firstIndex + j)
		if !got.End.Equal(want.End) || got.Close.String() != want.Close.String() {
			t.Fatalf("子序列第 %d 根与原始第 %d 根不一致", j, firstIndex+j)
		}
		if got.End.Add(-got.Period).Before(cutoff) {
			t.Errorf("子序列第 %d 根开始时间 %s 早于阈值 %s", j, got.End.Add(-got.Period), cutoff)
		}
	}
	if _, err := analysis.SubSeriesFrom(nil, cutoff); err == nil {
		t.Error("nil 行情应被子序列提取拒绝")
	}

	// 截取真实行情尾部，保持真实市场结构同时避免整段回溯扫描耗时过大。
	part := tailSeries(t, full, 300)
	before, err := analysis.SubSeriesFrom(part, part.Bar(0).End.Add(-part.Bar(0).Period))
	if err != nil {
		t.Fatal(err)
	}
	if before.Len() != part.Len() {
		t.Errorf("阈值早于全部 K 线时应全部保留，得到 %d/%d", before.Len(), part.Len())
	}
	lastBar := part.Bar(part.Len() - 1)
	after, err := analysis.SubSeriesFrom(part, lastBar.End.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if after.Len() != 1 || !after.Bar(0).End.Equal(lastBar.End) {
		t.Errorf("阈值晚于全部 K 线时仅保留最后一根，得到长度 %d", after.Len())
	}

	result, err := analysis.RunIndicatorRedundancyDemo(part)
	if err != nil {
		t.Fatal(err)
	}
	expectedNames := []string{
		"sma20", "ema12", "ema26", "ema20", "macd", "rsi14",
		"stochK14", "willR14", "cci20", "pctB20", "roc10", "atr14",
	}
	report := result.Report
	if len(report.Verdicts) != len(expectedNames) {
		t.Fatalf("分析指标数 %d，期望 %d", len(report.Verdicts), len(expectedNames))
	}
	if report.Threshold <= 0 || report.Threshold >= 1 {
		t.Errorf("冗余阈值 %g 不在 (0,1)", report.Threshold)
	}
	if report.Blocks <= 1 {
		t.Errorf("分段数 %d 应大于一", report.Blocks)
	}
	if report.StartIndex < 0 || report.EndIndex < report.StartIndex || report.SampleCount <= 0 {
		t.Errorf("报告区间无效：%d..%d 样本 %d", report.StartIndex, report.EndIndex, report.SampleCount)
	}
	keptSoFar := make(map[string]bool)
	for _, verdict := range report.Verdicts {
		if finite(verdict.SharedVariance) && (verdict.SharedVariance < -1e-12 || verdict.SharedVariance > 1+1e-12) {
			t.Errorf("%s 共享方差 %g 超出 [0,1]", verdict.Name, verdict.SharedVariance)
		}
		if finite(verdict.WorstPeriodSharedVariance) && (verdict.WorstPeriodSharedVariance < -1e-12 || verdict.WorstPeriodSharedVariance > 1+1e-12) {
			t.Errorf("%s 最弱分段共享方差 %g 超出 [0,1]", verdict.Name, verdict.WorstPeriodSharedVariance)
		}
		if verdict.UniqueShare < -1e-12 || verdict.UniqueShare > 1+1e-12 {
			t.Errorf("%s 独占份额 %g 超出 [0,1]", verdict.Name, verdict.UniqueShare)
		}
		for _, explainer := range verdict.ExplainedBy {
			if !keptSoFar[explainer] {
				t.Errorf("%s 的解释指标 %s 不是此前保留的指标", verdict.Name, explainer)
			}
			if explainer == verdict.Name {
				t.Errorf("%s 不能自我解释", verdict.Name)
			}
		}
		if verdict.Redundant {
			if len(keptSoFar) == 0 {
				t.Errorf("%s 在无保留指标时被判冗余", verdict.Name)
			}
			if len(verdict.ExplainedBy) == 0 {
				t.Errorf("%s 被判冗余但没有解释指标", verdict.Name)
			}
			if finite(verdict.WorstPeriodSharedVariance) && verdict.WorstPeriodSharedVariance < report.Threshold-1e-12 {
				t.Errorf("%s 最弱分段共享方差 %g 低于阈值 %g 却被判冗余", verdict.Name, verdict.WorstPeriodSharedVariance, report.Threshold)
			}
		} else {
			keptSoFar[verdict.Name] = true
		}
	}
	union := append(append([]string(nil), report.Dropped()...), report.Kept()...)
	slices.Sort(union)
	slices.Sort(expectedNames)
	if !slices.Equal(union, expectedNames) {
		t.Errorf("冗余与保留集合 %v 未完整划分全部指标 %v", union, expectedNames)
	}
	expectedPairs := len(expectedNames) * (len(expectedNames) - 1) / 2
	if len(report.Pairs) != expectedPairs {
		t.Errorf("指标对数量 %d，期望 %d", len(report.Pairs), expectedPairs)
	}
	for _, pair := range report.Pairs {
		if finite(pair.SharedVariance) && finite(pair.Correlation) && !almostEqual(pair.SharedVariance, pair.Correlation*pair.Correlation, 1e-9) {
			t.Errorf("指标对 %s/%s 共享方差 %g 与相关系数 %g 平方不符", pair.First, pair.Second, pair.SharedVariance, pair.Correlation)
		}
		if finite(pair.WorstPeriodSharedVariance) && (pair.WorstPeriodSharedVariance < -1e-12 || pair.WorstPeriodSharedVariance > 1+1e-12) {
			t.Errorf("指标对 %s/%s 最弱分段共享方差 %g 超出 [0,1]", pair.First, pair.Second, pair.WorstPeriodSharedVariance)
		}
	}

	sweep := result.Sweep
	if len(sweep.Values) != 99 {
		t.Fatalf("扫描参数数量 %d，期望 99", len(sweep.Values))
	}
	for i, value := range sweep.Values {
		if value != i+2 {
			t.Errorf("扫描第 %d 个参数为 %d，期望 %d", i, value, i+2)
		}
	}
	if sweep.StartIndex < 0 || sweep.EndIndex < sweep.StartIndex || sweep.EndIndex >= part.Len() || sweep.SampleCount <= 0 {
		t.Errorf("扫描区间无效：%d..%d（序列长度 %d，样本 %d）", sweep.StartIndex, sweep.EndIndex, part.Len(), sweep.SampleCount)
	}
	if len(sweep.CoverageCurve) != len(sweep.Values) {
		t.Errorf("覆盖率曲线长度 %d，期望 %d", len(sweep.CoverageCurve), len(sweep.Values))
	}
	previousCoverage := -1.0
	for i, coverage := range sweep.CoverageCurve {
		if !finite(coverage) || coverage < 0 || coverage > 1+1e-12 {
			t.Errorf("第 %d 个覆盖率为 %g，超出 [0,1]", i, coverage)
		}
		if coverage+1e-12 < previousCoverage {
			t.Errorf("覆盖率曲线下降：第 %d 个 %g 小于前值 %g", i, coverage, previousCoverage)
		}
		previousCoverage = coverage
	}
	if sweep.Coverage <= 0 || sweep.Coverage > 1+1e-12 {
		t.Errorf("扫描覆盖率 %g 不在 (0,1]", sweep.Coverage)
	}
	if len(sweep.Groups) == 0 || len(sweep.Groups) > len(sweep.Values) {
		t.Fatalf("扫描分组数 %d 超出 [1,%d]", len(sweep.Groups), len(sweep.Values))
	}
	seenMembers := make(map[int]bool, len(sweep.Values))
	seenReps := make(map[int]bool, len(sweep.Groups))
	for _, group := range sweep.Groups {
		if !slices.Contains(sweep.Values, group.Representative) {
			t.Errorf("分组代表 %d 不在扫描参数中", group.Representative)
		}
		if seenReps[group.Representative] {
			t.Errorf("分组代表 %d 重复", group.Representative)
		}
		seenReps[group.Representative] = true
		if len(group.Members) == 0 || !slices.Contains(group.Members, group.Representative) {
			t.Errorf("分组代表 %d 的成员集合 %v 无效", group.Representative, group.Members)
		}
		if !finite(group.MinimumShare) || group.MinimumShare < 0 || group.MinimumShare > 1+1e-12 {
			t.Errorf("分组代表 %d 的最低共享份额 %g 超出 [0,1]", group.Representative, group.MinimumShare)
		}
		for _, member := range group.Members {
			if !slices.Contains(sweep.Values, member) {
				t.Errorf("分组成员 %d 不在扫描参数中", member)
			}
			if seenMembers[member] {
				t.Errorf("分组成员 %d 重复出现", member)
			}
			seenMembers[member] = true
		}
	}
	if len(seenMembers) != len(sweep.Values) {
		t.Errorf("分组成员覆盖 %d 个参数，期望 %d", len(seenMembers), len(sweep.Values))
	}
	for _, value := range sweep.Values {
		representative := sweep.RepresentativeOf(value)
		if !slices.Contains(sweep.Representatives(), representative) {
			t.Errorf("参数 %d 的代表 %d 不在代表列表中", value, representative)
		}
	}

	repeat, err := analysis.RunIndicatorRedundancyDemo(part)
	if err != nil {
		t.Fatal(err)
	}
	if got, baseline := redundancySignature(repeat), redundancySignature(result); got != baseline {
		t.Errorf("重复运行结果不一致：\n首次=%s\n再次=%s", baseline, got)
	}
	for label, bad := range map[string]*ta.Series{"nil": nil, "空行情": emptySeries(t)} {
		if _, err := analysis.RunIndicatorRedundancyDemo(bad); err == nil {
			t.Errorf("%s 行情应被冗余分析拒绝", label)
		}
	}
}
