package ta_test

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

const runnerSelectorTailBars = 30

func runnerSeriesSubset(t *testing.T, s *ta.Series, start, endExclusive int) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, endExclusive-start)
	for i := range bars {
		bars[i] = s.Bar(start + i)
	}
	subset, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return subset
}

func runnerNum(t *testing.T, kind string, value float64) num.Num {
	t.Helper()
	if kind == "double" {
		return num.Double(value)
	}
	parsed, err := num.ParsePrecision(strconv.FormatFloat(value, 'f', 10, 64), 16)
	if err != nil {
		t.Fatalf("无法解析合成数值 %v：%v", value, err)
	}
	return parsed
}

// runnerSyntheticSeries 生成确定性的短合成行情，替代原基准 CSV 数据。
func runnerSyntheticSeries(t *testing.T, kind string, count int) *ta.Series {
	t.Helper()
	if kind != "decimal" && kind != "double" {
		t.Fatalf("未知数值类型 %s", kind)
	}
	if count < 0 {
		t.Fatalf("合成行情长度不能为负：%d", count)
	}
	bars := make([]ta.Bar, count)
	previousClose := 100.0
	for i := range count {
		base := 100 + 8*math.Sin(float64(i)/3.4) + 2.5*math.Sin(float64(i)/1.15) + .12*float64(i)
		open := previousClose
		closeValue := base
		high := math.Max(open, closeValue) + .9 + .25*math.Sin(float64(i)*.7)
		low := math.Min(open, closeValue) - .9 - .25*math.Cos(float64(i)*.7)
		volume := 1000 + 80*math.Sin(float64(i)*.5)
		bars[i] = ta.Bar{
			Period: time.Minute, End: time.Unix(int64(i+1)*60, 0),
			Open: runnerNum(t, kind, open), High: runnerNum(t, kind, high),
			Low: runnerNum(t, kind, low), Close: runnerNum(t, kind, closeValue),
			Volume: runnerNum(t, kind, volume),
		}
		previousClose = closeValue
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func runnerPrototype(kind string) num.Num {
	if kind == "double" {
		return num.Double(0)
	}
	return num.Int(0)
}

func buildReferenceRunner(t *testing.T, kind, config string) *ta.ElliottWaveAnalysisRunner {
	t.Helper()
	prototype := runnerPrototype(kind)
	builder := ta.NewElliottWaveAnalysisRunnerBuilder()
	switch config {
	case "default":
		return builder.Degree(ta.ElliottMinor).HigherDegrees(0).LowerDegrees(0).Build()
	case "classical":
		return builder.Degree(ta.ElliottMinor).Build()
	case "custom":
		return builder.Degree(ta.ElliottMinute).HigherDegrees(1).LowerDegrees(1).BaseConfidenceWeight(.6).
			MinConfidence(.05).MaxScenarios(3).ScenarioSwingWindow(4).IncludeProvisionalTerminalSwing(false).Build()
	case "impulse":
		return builder.Degree(ta.ElliottMinute).LogicProfile(ta.ElliottBTCRelaxedImpulse).IncludeProvisionalTerminalSwing(false).
			MinConfidence(.2).MaxScenarios(5).Build()
	case "intraday":
		return builder.Degree(ta.ElliottSubMinuette).HigherDegrees(0).LowerDegrees(0).LogicProfile(ta.ElliottIntradayLive).
			MaxScenarios(5).Build()
	case "detector":
		return builder.Degree(ta.ElliottMinor).HigherDegrees(0).LowerDegrees(0).
			SwingDetector(ta.NewFractalElliottSwingDetectorWithWindow(2, 3, 1)).
			SwingFilter(ta.NewMinMagnitudeElliottSwingFilter(.2)).
			ConfidenceModel(ta.PatternAwareScenarioTypeConfidenceModel(prototype)).MaxScenarios(5).Build()
	case "selector":
		return builder.Degree(ta.ElliottMinor).HigherDegrees(0).LowerDegrees(0).
			SeriesSelector(func(series *ta.Series, _ ta.ElliottDegree) *ta.Series {
				return runnerSeriesSubset(t, series, max(0, series.Len()-runnerSelectorTailBars), series.Len())
			}).MaxScenarios(5).Build()
	default:
		if strings.HasPrefix(config, "window-") {
			return ta.NewElliottWaveAnalysisRunnerBuilder().Degree(ta.ElliottMinor).HigherDegrees(0).LowerDegrees(0).Build()
		}
		t.Fatalf("未知运行器配置 %s", config)
		return nil
	}
}

type runnerReferenceRun struct {
	runner *ta.ElliottWaveAnalysisRunner
	series *ta.Series
	result ta.ElliottWaveAnalysisResult
}

func getRunnerReferenceRun(t *testing.T, cache map[string]runnerReferenceRun, kind, seriesName, config string) runnerReferenceRun {
	t.Helper()
	key := kind + "/" + seriesName + "/" + config
	if run, ok := cache[key]; ok {
		return run
	}
	runner := buildReferenceRunner(t, kind, config)
	count := map[string]int{"reference": 44, "varied": 64}[seriesName]
	series := runnerSyntheticSeries(t, kind, count)
	var result ta.ElliottWaveAnalysisResult
	var err error
	if strings.HasPrefix(config, "window-") {
		fields := strings.Split(config, "-")
		start, _ := strconv.Atoi(fields[1])
		end, _ := strconv.Atoi(fields[2])
		result, err = runner.AnalyzeWindow(series, start, end)
	} else {
		result, err = runner.Analyze(series)
	}
	if err != nil {
		t.Fatal(err)
	}
	run := runnerReferenceRun{runner: runner, series: series, result: result}
	cache[key] = run
	return run
}

func runnerScenarioIDs(set ta.ElliottScenarioSet) string {
	if set.IsEmpty() {
		return "-"
	}
	items := set.All()
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return strings.Join(ids, "|")
}

type runnerCycleCacheEntry struct {
	runner  *ta.ElliottWaveAnalysisRunner
	series  *ta.Series
	current ta.ElliottCurrentCycleAssessment
	history ta.ElliottHistoricalStructureAssessment
}

func getRunnerCycleCache(t *testing.T, cache map[string]*runnerCycleCacheEntry, kind, seriesName string) *runnerCycleCacheEntry {
	t.Helper()
	key := kind + "/" + seriesName
	if entry, ok := cache[key]; ok {
		return entry
	}
	count := map[string]int{"reference": 44, "varied": 64}[seriesName]
	series := runnerSyntheticSeries(t, kind, count)
	runner := ta.NewElliottWaveAnalysisRunnerBuilder().Degree(ta.ElliottMinor).HigherDegrees(0).LowerDegrees(0).MaxScenarios(5).Build()
	current, err := runner.AnalyzeCurrentCycle(series)
	if err != nil {
		t.Fatal(err)
	}
	history, err := runner.AnalyzeHistoricalStructure(series)
	if err != nil {
		t.Fatal(err)
	}
	entry := &runnerCycleCacheEntry{runner: runner, series: series, current: current, history: history}
	cache[key] = entry
	return entry
}

func runnerFloatKey(value float64) string {
	switch {
	case math.IsNaN(value):
		return "NaN"
	case math.IsInf(value, 1):
		return "+Inf"
	case math.IsInf(value, -1):
		return "-Inf"
	default:
		return strconv.FormatFloat(value, 'g', -1, 64)
	}
}

func runnerSwingKey(swing ta.ElliottSwing) string {
	return fmt.Sprintf("%d->%d:%s>%s@%d", swing.FromIndex, swing.ToIndex,
		swing.FromPrice.String(), swing.ToPrice.String(), swing.Degree)
}

func runnerSwingsKey(swings []ta.ElliottSwing) string {
	keys := make([]string, len(swings))
	for i, swing := range swings {
		keys[i] = runnerSwingKey(swing)
	}
	return strings.Join(keys, ";")
}

func runnerConfidenceKey(confidence ta.ElliottConfidence) string {
	return strings.Join([]string{
		confidence.Overall.String(), confidence.FibonacciScore.String(),
		confidence.TimeProportionScore.String(), confidence.AlternationScore.String(),
		confidence.ChannelScore.String(), confidence.CompletenessScore.String(), confidence.PrimaryReason,
	}, "|")
}

func runnerScenarioKey(scenario ta.ElliottScenario) string {
	direction := "-"
	if scenario.BullishDirection != nil {
		direction = strconv.FormatBool(*scenario.BullishDirection)
	}
	targets := make([]string, len(scenario.FibonacciTargets))
	for i, target := range scenario.FibonacciTargets {
		targets[i] = target.String()
	}
	return fmt.Sprintf("%s|%d|%s|%d|%s|%s|%s|%s|%d|%d|%s", scenario.ID, scenario.CurrentPhase,
		runnerSwingsKey(scenario.Swings), scenario.Degree, runnerConfidenceKey(scenario.Confidence),
		scenario.InvalidationPrice.String(), scenario.PrimaryTarget.String(), strings.Join(targets, ","),
		scenario.Type, scenario.StartIndex, direction)
}

func runnerSortedMapKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func runnerBreakdownKey(breakdown ta.ElliottConfidenceBreakdown) string {
	var builder strings.Builder
	builder.WriteString(runnerConfidenceKey(breakdown.Confidence))
	for _, factor := range breakdown.Factors {
		fmt.Fprintf(&builder, "|%s:%d:%s:%s:%s:", factor.Name, factor.Category,
			factor.Score.String(), factor.Weight.String(), factor.Summary)
		for _, key := range runnerSortedMapKeys(factor.Diagnostics) {
			fmt.Fprintf(&builder, "%s=%v;", key, factor.Diagnostics[key])
		}
	}
	return builder.String()
}

func runnerDiagnosticsKey(diagnostics ta.ElliottAnalysisDiagnostics) string {
	return fmt.Sprintf("%d,%d,%d,%d,%d,%d", diagnostics.CandidateScenarioCountBeforePrune,
		diagnostics.RetainedScenarioCount, diagnostics.ImpulseDecompositionBranchCount,
		diagnostics.CorrectiveDecompositionBranchCount, diagnostics.ImpulseDecompositionPrunedBranchCount,
		diagnostics.CorrectiveDecompositionPrunedBranchCount)
}

func runnerAnalysisKey(analysis ta.ElliottAnalysisResult) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "degree=%d;index=%d;raw=%s;proc=%s;waveCount=%d/%d;diagnostics=%s;channel=%s,%s,%s;trend=%d,%s,%d,%d,%d,%t;",
		analysis.Degree, analysis.Index, runnerSwingsKey(analysis.RawSwings), runnerSwingsKey(analysis.ProcessedSwings),
		analysis.WaveCount.Confirmed, analysis.WaveCount.Provisional, runnerDiagnosticsKey(analysis.Diagnostics),
		analysis.Channel.Upper.String(), analysis.Channel.Lower.String(), analysis.Channel.Median.String(),
		analysis.TrendBias.Direction, runnerFloatKey(analysis.TrendBias.Score), analysis.TrendBias.BullishCount,
		analysis.TrendBias.BearishCount, analysis.TrendBias.UnknownCount, analysis.TrendBias.Consensus)
	for _, key := range runnerSortedMapKeys(analysis.ConfidenceBreakdowns) {
		fmt.Fprintf(&builder, "breakdown[%s]=%s;", key, runnerBreakdownKey(analysis.ConfidenceBreakdowns[key]))
	}
	for _, scenario := range analysis.Scenarios.All() {
		fmt.Fprintf(&builder, "scenario=%s;", runnerScenarioKey(scenario))
	}
	return builder.String()
}

func runnerWaveResultKey(result ta.ElliottWaveAnalysisResult) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "base=%d;notes=%s;", result.BaseDegree, strings.Join(result.Notes, "||"))
	for _, analysis := range result.Analyses {
		fmt.Fprintf(&builder, "analysis[%d,%d,%d,%s,%s]=%s;", analysis.Degree, analysis.Index,
			analysis.BarCount, analysis.BarDuration, runnerFloatKey(analysis.HistoryFitScore),
			runnerAnalysisKey(analysis.Analysis))
	}
	for _, ranked := range result.RankedBaseScenarios {
		fmt.Fprintf(&builder, "ranked=%s;%s;%s;%s;%s;", runnerScenarioKey(ranked.Scenario),
			runnerFloatKey(ranked.ConfidenceScore), runnerFloatKey(ranked.CrossDegreeScore),
			runnerFloatKey(ranked.CompositeScore), runnerDiagnosticsKey(ranked.Diagnostics))
		for _, match := range ranked.SupportingMatches {
			fmt.Fprintf(&builder, "match=%d:%s:%s:%s:%s:%s;", match.Degree, match.ScenarioID,
				runnerFloatKey(match.ScenarioConfidence), runnerFloatKey(match.CompatibilityScore),
				runnerFloatKey(match.WeightedCompatibility), runnerFloatKey(match.HistoryFitScore))
		}
	}
	return builder.String()
}

func runnerPhaseAssessmentKey(assessment *ta.ElliottCurrentPhaseAssessment) string {
	if assessment == nil {
		return "-"
	}
	return fmt.Sprintf("%s|%d|%s|%s|%s|%s|%s", runnerScenarioKey(assessment.Scenario),
		assessment.CurrentPhase, runnerFloatKey(assessment.FitScore), assessment.StartPrice.String(),
		assessment.CountLabel, assessment.InvalidationPrice.String(), assessment.PhaseInvalidationPrice.String())
}

func runnerCurrentCycleKey(current ta.ElliottCurrentCycleAssessment) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "start=%d;primary=%s;alternate=%s;", current.StartIndex,
		runnerPhaseAssessmentKey(current.Primary), runnerPhaseAssessmentKey(current.Alternate))
	for _, candidate := range current.Candidates {
		fmt.Fprintf(&builder, "candidate=%d:%s:%s:%s:%s:%s;", candidate.StartIndex, candidate.StartPrice.String(),
			runnerFloatKey(candidate.AnchorScore), runnerFloatKey(candidate.TotalScore), candidate.Rationale,
			runnerPhaseAssessmentKey(&candidate.Fit))
	}
	return builder.String()
}

func runnerWindowAssessmentKey(assessment ta.ElliottWindowScenarioAssessment) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "%s|%s,%s,%s,%s|%s,%s,%s,%s,%s;", runnerScenarioKey(assessment.Scenario()),
		runnerFloatKey(assessment.WindowFitScore), runnerFloatKey(assessment.AnchorFitScore),
		runnerFloatKey(assessment.PivotDominanceScore), runnerFloatKey(assessment.ProgressionScore),
		runnerFloatKey(assessment.ConfidenceScore()), runnerFloatKey(assessment.CrossDegreeScore()),
		runnerFloatKey(assessment.CompositeScore()), runnerFloatKey(assessment.StructureScore()),
		runnerFloatKey(assessment.RuleScore()))
	return builder.String()
}

func runnerHistoricalLegKey(leg ta.ElliottHistoricalLegAssessment) string {
	return fmt.Sprintf("%d:%d:%t:%t:%s", leg.StartIndex, leg.EndIndex, leg.Bullish, leg.Accepted,
		runnerWindowAssessmentKey(leg.Assessment))
}

func runnerHistoricalStructureKey(history ta.ElliottHistoricalStructureAssessment) string {
	var builder strings.Builder
	for _, leg := range history.Legs {
		fmt.Fprintf(&builder, "leg=%s;", runnerHistoricalLegKey(leg))
	}
	for _, cycle := range history.Cycles {
		fmt.Fprintf(&builder, "cycle=%s/%s;", runnerHistoricalLegKey(cycle.BullishLeg), runnerHistoricalLegKey(cycle.BearishLeg))
	}
	return builder.String()
}

func runnerCheckUnitFloat(t *testing.T, label string, value float64) {
	t.Helper()
	if math.IsNaN(value) || math.IsInf(value, 0) || value < -1e-9 || value > 1+1e-9 {
		t.Fatalf("%s 超出单位区间：%v", label, value)
	}
}

func runnerCheckUnitNum(t *testing.T, label string, value num.Num) {
	t.Helper()
	if value.IsNaN() {
		t.Fatalf("%s 不应为 NaN", label)
	}
	runnerCheckUnitFloat(t, label, value.Float64())
}

func runnerCheckSwing(t *testing.T, label string, swing ta.ElliottSwing, minIndex, maxIndex int) {
	t.Helper()
	if swing.FromIndex < minIndex || swing.ToIndex > maxIndex || swing.FromIndex >= swing.ToIndex {
		t.Fatalf("%s 摆动索引范围无效：[%d,%d]，允许 [%d,%d]", label, swing.FromIndex, swing.ToIndex, minIndex, maxIndex)
	}
	if swing.FromPrice.IsNaN() || swing.ToPrice.IsNaN() {
		t.Fatalf("%s 摆动价格不应为 NaN", label)
	}
	if swing.Degree > ta.ElliottSubMinuette {
		t.Fatalf("%s 摆动级别无效：%d", label, swing.Degree)
	}
}

func runnerCheckSwings(t *testing.T, label string, swings []ta.ElliottSwing, minIndex, maxIndex int) {
	t.Helper()
	for i, swing := range swings {
		runnerCheckSwing(t, fmt.Sprintf("%s[%d]", label, i), swing, minIndex, maxIndex)
		if i > 0 && swing.FromIndex < swings[i-1].ToIndex {
			t.Fatalf("%s 摆动 %d 与前一项重叠", label, i)
		}
	}
}

func runnerCheckScenario(t *testing.T, label string, scenario ta.ElliottScenario, minIndex, maxIndex int) {
	t.Helper()
	if scenario.ID == "" {
		t.Fatalf("%s 情景缺少编号", label)
	}
	if scenario.CurrentPhase > ta.ElliottCorrectiveC || scenario.Type > ta.ScenarioUnknown ||
		scenario.Degree > ta.ElliottSubMinuette {
		t.Fatalf("%s 情景枚举无效：phase=%d type=%d degree=%d", label, scenario.CurrentPhase, scenario.Type, scenario.Degree)
	}
	if len(scenario.Swings) == 0 {
		t.Fatalf("%s 情景应包含摆动", label)
	}
	if scenario.StartIndex != scenario.Swings[0].FromIndex || scenario.StartIndex < minIndex || scenario.StartIndex > maxIndex {
		t.Fatalf("%s 情景起始索引 %d 与首个摆动不一致或越界", label, scenario.StartIndex)
	}
	runnerCheckSwings(t, label+" 摆动", scenario.Swings, minIndex, maxIndex)
	for i, swing := range scenario.Swings {
		if swing.Degree != scenario.Degree {
			t.Fatalf("%s 摆动 %d 级别 %d 与情景级别 %d 不一致", label, i, swing.Degree, scenario.Degree)
		}
	}
	if !scenario.HasKnownDirection() || scenario.IsBullish() != scenario.Swings[0].IsRising() {
		t.Fatalf("%s 情景方向与首个摆动不一致", label)
	}
	runnerCheckUnitNum(t, label+" 总置信度", scenario.Confidence.Overall)
	runnerCheckUnitNum(t, label+" 斐波那契置信度", scenario.Confidence.FibonacciScore)
	runnerCheckUnitNum(t, label+" 时间比例置信度", scenario.Confidence.TimeProportionScore)
	runnerCheckUnitNum(t, label+" 交替置信度", scenario.Confidence.AlternationScore)
	runnerCheckUnitNum(t, label+" 通道置信度", scenario.Confidence.ChannelScore)
	runnerCheckUnitNum(t, label+" 完备性置信度", scenario.Confidence.CompletenessScore)
	if scenario.InvalidationPrice.IsNaN() {
		t.Fatalf("%s 失效价不应为 NaN", label)
	}
}

func runnerCheckBreakdown(t *testing.T, label string, breakdown ta.ElliottConfidenceBreakdown) {
	t.Helper()
	runnerCheckUnitNum(t, label+" 置信度", breakdown.Confidence.Overall)
	for i, factor := range breakdown.Factors {
		if factor.Name == "" || factor.Category > ta.ConfidenceOther {
			t.Fatalf("%s 因素 %d 元数据无效：%+v", label, i, factor)
		}
		runnerCheckUnitNum(t, fmt.Sprintf("%s 因素 %d", label, i), factor.Score)
		if factor.Weight.IsNaN() || factor.Weight.Float64() < 0 || math.IsInf(factor.Weight.Float64(), 0) {
			t.Fatalf("%s 因素 %d 权重无效：%s", label, i, factor.Weight)
		}
	}
}

func runnerCheckDegreeAnalysis(t *testing.T, label string, snapshot ta.ElliottDegreeAnalysis, minIndex, maxIndex, expectedBarCount, maxScenarios int) {
	t.Helper()
	if snapshot.Degree > ta.ElliottSubMinuette {
		t.Fatalf("%s 级别无效：%d", label, snapshot.Degree)
	}
	if snapshot.Index != maxIndex || snapshot.BarCount != expectedBarCount || snapshot.BarDuration <= 0 {
		t.Fatalf("%s 元数据不符：index=%d barCount=%d duration=%v，预期 index=%d barCount=%d",
			label, snapshot.Index, snapshot.BarCount, snapshot.BarDuration, maxIndex, expectedBarCount)
	}
	if snapshot.Analysis.Degree != snapshot.Degree || snapshot.Analysis.Index != snapshot.Index {
		t.Fatalf("%s 内部级别或索引与快照元数据不一致", label)
	}
	runnerCheckUnitFloat(t, label+" 历史拟合", snapshot.HistoryFitScore)
	if expectedHistory := snapshot.Degree.HistoryFitScore(snapshot.BarDuration, snapshot.BarCount); snapshot.HistoryFitScore != expectedHistory {
		t.Fatalf("%s 历史拟合 %v 应为 %v", label, snapshot.HistoryFitScore, expectedHistory)
	}
	runnerCheckSwings(t, label+" 原始摆动", snapshot.Analysis.RawSwings, minIndex, maxIndex)
	runnerCheckSwings(t, label+" 处理摆动", snapshot.Analysis.ProcessedSwings, minIndex, maxIndex)
	for i, swing := range snapshot.Analysis.RawSwings {
		if swing.Degree != snapshot.Degree {
			t.Fatalf("%s 原始摆动 %d 级别 %d 与快照级别 %d 不一致", label, i, swing.Degree, snapshot.Degree)
		}
	}
	for i, swing := range snapshot.Analysis.ProcessedSwings {
		if swing.Degree != snapshot.Degree {
			t.Fatalf("%s 处理摆动 %d 级别 %d 与快照级别 %d 不一致", label, i, swing.Degree, snapshot.Degree)
		}
	}
	waveCount := snapshot.Analysis.WaveCount
	if waveCount.Confirmed < 0 || waveCount.Provisional < 0 || waveCount.Provisional > 1 {
		t.Fatalf("%s 浪数无效：%+v", label, waveCount)
	}
	if len(snapshot.Analysis.ProcessedSwings) > waveCount.Confirmed+waveCount.Provisional {
		t.Fatalf("%s 处理摆动数量 %d 超过浪数计数 %d", label, len(snapshot.Analysis.ProcessedSwings), waveCount.Confirmed+waveCount.Provisional)
	}
	scenarios := snapshot.Analysis.Scenarios
	if scenarios.BarIndex() != snapshot.Index {
		t.Fatalf("%s 情景集合索引 %d 与快照索引 %d 不一致", label, scenarios.BarIndex(), snapshot.Index)
	}
	if scenarios.Size() > maxScenarios {
		t.Fatalf("%s 情景数量 %d 超过上限 %d", label, scenarios.Size(), maxScenarios)
	}
	for _, scenario := range scenarios.All() {
		if scenario.Degree != snapshot.Degree {
			t.Fatalf("%s 情景 %s 级别 %d 与快照级别 %d 不一致", label, scenario.ID, scenario.Degree, snapshot.Degree)
		}
		runnerCheckScenario(t, label+"/"+scenario.ID, scenario, minIndex, maxIndex)
	}
	diagnostics := snapshot.Analysis.Diagnostics
	if diagnostics.RetainedScenarioCount != scenarios.Size() ||
		diagnostics.CandidateScenarioCountBeforePrune < diagnostics.RetainedScenarioCount {
		t.Fatalf("%s 诊断计数不自洽：%s，情景数 %d", label, runnerDiagnosticsKey(diagnostics), scenarios.Size())
	}
	if diagnostics.ImpulseDecompositionBranchCount < 0 || diagnostics.CorrectiveDecompositionBranchCount < 0 ||
		diagnostics.ImpulseDecompositionPrunedBranchCount < 0 || diagnostics.CorrectiveDecompositionPrunedBranchCount < 0 {
		t.Fatalf("%s 诊断分支计数为负：%s", label, runnerDiagnosticsKey(diagnostics))
	}
	if len(snapshot.Analysis.ConfidenceBreakdowns) != scenarios.Size() {
		t.Fatalf("%s 置信度分解数量 %d 与情景数量 %d 不一致", label, len(snapshot.Analysis.ConfidenceBreakdowns), scenarios.Size())
	}
	for _, scenario := range scenarios.All() {
		breakdown, ok := snapshot.Analysis.ConfidenceBreakdowns[scenario.ID]
		if !ok {
			t.Fatalf("%s 缺少情景 %s 的置信度分解", label, scenario.ID)
		}
		runnerCheckBreakdown(t, label+"/"+scenario.ID, breakdown)
	}
	trend := snapshot.Analysis.TrendBias
	if trend.Direction > ta.ElliottTrendUnknown || trend.TotalScenarios() != scenarios.Size() ||
		trend.BullishCount < 0 || trend.BearishCount < 0 || trend.UnknownCount < 0 {
		t.Fatalf("%s 趋势偏差计数不自洽：%+v，情景数 %d", label, trend, scenarios.Size())
	}
	if trend.Direction != ta.ElliottTrendUnknown {
		runnerCheckUnitFloat(t, label+" 趋势分数绝对值", math.Abs(trend.Score))
	}
	if snapshot.Analysis.Channel.IsValid() && snapshot.Analysis.Channel.Width().IsNaN() {
		t.Fatalf("%s 有效通道宽度不应为 NaN", label)
	}
}

func runnerCheckRankedAssessments(t *testing.T, label string, result ta.ElliottWaveAnalysisResult, base ta.ElliottDegreeAnalysis, maxScenarios int, minIndex, maxIndex int) {
	t.Helper()
	baseScenarios := map[string]ta.ElliottScenario{}
	for _, scenario := range base.Analysis.Scenarios.All() {
		baseScenarios[scenario.ID] = scenario
	}
	if len(result.RankedBaseScenarios) != len(baseScenarios) {
		t.Fatalf("%s 排名数量 %d 与基础情景数量 %d 不一致", label, len(result.RankedBaseScenarios), len(baseScenarios))
	}
	degreeAnalyses := map[ta.ElliottDegree]ta.ElliottDegreeAnalysis{}
	expectedSupporting := map[ta.ElliottDegree]map[string]ta.ElliottScenario{}
	for _, snapshot := range result.Analyses {
		degreeAnalyses[snapshot.Degree] = snapshot
		if snapshot.Degree == base.Degree || snapshot.Analysis.Scenarios.IsEmpty() {
			continue
		}
		scenarioSet := map[string]ta.ElliottScenario{}
		for _, scenario := range snapshot.Analysis.Scenarios.All() {
			scenarioSet[scenario.ID] = scenario
		}
		expectedSupporting[snapshot.Degree] = scenarioSet
	}
	seenScenarioIDs := map[string]bool{}
	for i, ranked := range result.RankedBaseScenarios {
		itemLabel := fmt.Sprintf("%s/rank%d", label, i)
		baseScenario, ok := baseScenarios[ranked.Scenario.ID]
		if !ok || seenScenarioIDs[ranked.Scenario.ID] {
			t.Fatalf("%s 排名情景 %s 未知或重复", itemLabel, ranked.Scenario.ID)
		}
		seenScenarioIDs[ranked.Scenario.ID] = true
		if runnerScenarioKey(ranked.Scenario) != runnerScenarioKey(baseScenario) {
			t.Fatalf("%s 排名情景 %s 与基础情景内容不一致", itemLabel, ranked.Scenario.ID)
		}
		runnerCheckUnitFloat(t, itemLabel+" 置信度", ranked.ConfidenceScore)
		runnerCheckUnitFloat(t, itemLabel+" 跨级评分", ranked.CrossDegreeScore)
		runnerCheckUnitFloat(t, itemLabel+" 综合评分", ranked.CompositeScore)
		if ranked.Diagnostics != base.Analysis.Diagnostics {
			t.Fatalf("%s 诊断快照应与基础分析一致", itemLabel)
		}
		if i > 0 {
			previous := result.RankedBaseScenarios[i-1]
			if previous.CompositeScore < ranked.CompositeScore-1e-12 ||
				(previous.CompositeScore == ranked.CompositeScore && previous.ConfidenceScore < ranked.ConfidenceScore-1e-12) {
				t.Fatalf("%s 排名未按综合分与置信度降序排列", itemLabel)
			}
		}
		seenMatches := map[ta.ElliottDegree]bool{}
		historyWeightSum, weightedScoreSum := 0.0, 0.0
		for j, match := range ranked.SupportingMatches {
			matchLabel := fmt.Sprintf("%s 支撑%d", itemLabel, j)
			if match.Degree == base.Degree || seenMatches[match.Degree] {
				t.Fatalf("%s 支撑级别 %d 非法或重复", matchLabel, match.Degree)
			}
			supportingScenarios, ok := expectedSupporting[match.Degree]
			if !ok {
				t.Fatalf("%s 支撑级别 %d 没有可用分析", matchLabel, match.Degree)
			}
			if _, ok := supportingScenarios[match.ScenarioID]; !ok {
				t.Fatalf("%s 支撑情景 %s 不在对应级别分析中", matchLabel, match.ScenarioID)
			}
			seenMatches[match.Degree] = true
			runnerCheckUnitFloat(t, matchLabel+" 情景置信度", match.ScenarioConfidence)
			runnerCheckUnitFloat(t, matchLabel+" 兼容度", match.CompatibilityScore)
			runnerCheckUnitFloat(t, matchLabel+" 加权兼容度", match.WeightedCompatibility)
			runnerCheckUnitFloat(t, matchLabel+" 历史拟合", match.HistoryFitScore)
			if math.Abs(match.WeightedCompatibility-match.CompatibilityScore*match.ScenarioConfidence) > 1e-9 {
				t.Fatalf("%s 加权兼容度应为兼容度与置信度乘积", matchLabel)
			}
			if match.HistoryFitScore != degreeAnalyses[match.Degree].HistoryFitScore {
				t.Fatalf("%s 历史拟合与对应级别分析不一致", matchLabel)
			}
			historyWeightSum += match.HistoryFitScore
			weightedScoreSum += match.HistoryFitScore * match.CompatibilityScore
		}
		if len(seenMatches) != len(expectedSupporting) {
			t.Fatalf("%s 支撑级别数量 %d，预期 %d", itemLabel, len(seenMatches), len(expectedSupporting))
		}
		expectedCross := 0.5
		if historyWeightSum > 0 {
			expectedCross = math.Max(0, math.Min(1, weightedScoreSum/historyWeightSum))
		}
		if math.Abs(ranked.CrossDegreeScore-expectedCross) > 1e-9 {
			t.Fatalf("%s 跨级评分 %v 应为 %v", itemLabel, ranked.CrossDegreeScore, expectedCross)
		}
	}
}

type runnerResultExpectation struct {
	baseDegree    ta.ElliottDegree
	analysisCount int
	maxScenarios  int
	minIndex      int
	expectedIndex int
	expectedBars  int
	requireItems  bool
}

func runnerCheckWaveResult(t *testing.T, label string, result ta.ElliottWaveAnalysisResult, expect runnerResultExpectation) {
	t.Helper()
	if result.BaseDegree != expect.baseDegree {
		t.Fatalf("%s 基础级别为 %d，预期 %d", label, result.BaseDegree, expect.baseDegree)
	}
	if len(result.Analyses) != expect.analysisCount {
		t.Fatalf("%s 分析数量为 %d，预期 %d", label, len(result.Analyses), expect.analysisCount)
	}
	notes := strings.Join(result.Notes, "||")
	for i, snapshot := range result.Analyses {
		if i > 0 {
			previous := result.Analyses[i-1]
			if snapshot.Degree <= previous.Degree || snapshot.Degree != previous.Degree.LowerDegree() {
				t.Fatalf("%s 级别序列无序或跳级：%d -> %d", label, previous.Degree, snapshot.Degree)
			}
		}
		snapshotLabel := fmt.Sprintf("%s/%s", label, snapshot.Degree)
		runnerCheckDegreeAnalysis(t, snapshotLabel, snapshot, expect.minIndex, expect.expectedIndex, expect.expectedBars, expect.maxScenarios)
		if snapshot.HistoryFitScore < 1 && !strings.Contains(notes, "Degree "+snapshot.Degree.String()+" has limited history fit") {
			t.Fatalf("%s 缺少有限历史拟合提示", snapshotLabel)
		}
	}
	base, ok := result.AnalysisFor(expect.baseDegree)
	if !ok {
		t.Fatalf("%s 缺少基础级别分析 %d", label, expect.baseDegree)
	}
	if expect.requireItems && (base.Analysis.Scenarios.IsEmpty() || len(result.RankedBaseScenarios) == 0) {
		t.Fatalf("%s 应生成非空情景与排名", label)
	}
	runnerCheckRankedAssessments(t, label, result, base, expect.maxScenarios, expect.minIndex, expect.expectedIndex)
}

type runnerConfigExpectation struct {
	baseDegree    ta.ElliottDegree
	analysisCount int
	maxScenarios  int
	selector      bool
}

var runnerConfigExpectations = map[string]runnerConfigExpectation{
	"default":   {ta.ElliottMinor, 1, 25, false},
	"classical": {ta.ElliottMinor, 3, 25, false},
	"custom":    {ta.ElliottMinute, 3, 3, false},
	"impulse":   {ta.ElliottMinute, 3, 5, false},
	"intraday":  {ta.ElliottSubMinuette, 1, 5, false},
	"detector":  {ta.ElliottMinor, 1, 5, false},
	"selector":  {ta.ElliottMinor, 1, 5, true},
}

// 分析运行器按合成行情验证：重建一致、副本一致、级别有序、元数据自洽、诊断计数与排名不变量。
func TestElliottWaveAnalysisRunnerAnalyzeProperties(t *testing.T) {
	configs := []string{"default", "classical", "custom", "impulse", "intraday", "detector", "selector"}
	for _, kind := range []string{"decimal", "double"} {
		series := runnerSyntheticSeries(t, kind, 44)
		for _, config := range configs {
			label := kind + "/" + config
			expectation, ok := runnerConfigExpectations[config]
			if !ok {
				t.Fatalf("缺少配置预期 %s", config)
			}
			runner := buildReferenceRunner(t, kind, config)
			first, err := runner.Analyze(series)
			if err != nil {
				t.Fatalf("%s 分析失败：%v", label, err)
			}
			second, err := runner.Analyze(series)
			if err != nil {
				t.Fatalf("%s 重新分析失败：%v", label, err)
			}
			if runnerWaveResultKey(first) != runnerWaveResultKey(second) {
				t.Fatalf("%s 重复分析结果不确定", label)
			}
			copied, err := runner.Copy().Analyze(series)
			if err != nil {
				t.Fatalf("%s 副本分析失败：%v", label, err)
			}
			if runnerWaveResultKey(first) != runnerWaveResultKey(copied) {
				t.Fatalf("%s 副本分析结果与原运行器不一致", label)
			}
			selectedBars := series.Len()
			if expectation.selector {
				selectedBars = min(series.Len(), runnerSelectorTailBars)
				if selectedBars >= series.Len() {
					t.Fatalf("%s 合成行情过短，无法验证序列选择器", label)
				}
			}
			if strings.Contains(strings.Join(first.Notes, "||"), "Skipped") {
				t.Fatalf("%s 完整分析不应跳过级别：%v", label, first.Notes)
			}
			runnerCheckWaveResult(t, label, first, runnerResultExpectation{
				baseDegree: expectation.baseDegree, analysisCount: expectation.analysisCount,
				maxScenarios: expectation.maxScenarios, expectedIndex: selectedBars - 1,
				expectedBars: selectedBars, requireItems: true,
			})
		}
	}
}

func runnerSelectionKey(selection ta.ElliottAnchoredWindowSelection) string {
	return fmt.Sprintf("%t|%s", selection.Accepted, runnerWindowAssessmentKey(selection.Assessment))
}

// 窗口与选择按合成行情验证：错误路径、全窗口等价、索引重定位、验收一致与阈值单调性。
func TestElliottWaveAnalysisRunnerWindowAndSelectionProperties(t *testing.T) {
	for _, kind := range []string{"decimal", "double"} {
		series := runnerSyntheticSeries(t, kind, 44)
		runner := buildReferenceRunner(t, kind, "default")
		empty, err := ta.NewSeries(nil)
		if err != nil {
			t.Fatal(err)
		}
		for name, run := range map[string]func() (ta.ElliottWaveAnalysisResult, error){
			"空行情":  func() (ta.ElliottWaveAnalysisResult, error) { return runner.AnalyzeWindow(nil, 0, 1) },
			"空序列":  func() (ta.ElliottWaveAnalysisResult, error) { return runner.AnalyzeWindow(empty, 0, 0) },
			"负起点":  func() (ta.ElliottWaveAnalysisResult, error) { return runner.AnalyzeWindow(series, -1, 5) },
			"逆序窗口": func() (ta.ElliottWaveAnalysisResult, error) { return runner.AnalyzeWindow(series, 5, 4) },
			"终点越界": func() (ta.ElliottWaveAnalysisResult, error) { return runner.AnalyzeWindow(series, 0, series.Len()) },
			"起点超过长度": func() (ta.ElliottWaveAnalysisResult, error) {
				return runner.AnalyzeWindow(series, series.Len(), series.Len()-1)
			},
		} {
			if _, err := run(); err == nil {
				t.Fatalf("%s/%s 应返回错误", kind, name)
			}
		}
		fullAnalysis, err := runner.Analyze(series)
		if err != nil {
			t.Fatal(err)
		}
		fullWindow, err := runner.AnalyzeWindow(series, 0, series.Len()-1)
		if err != nil {
			t.Fatalf("%s 全窗口分析失败：%v", kind, err)
		}
		if runnerWaveResultKey(fullAnalysis) != runnerWaveResultKey(fullWindow) {
			t.Fatalf("%s 全窗口分析应与直接分析一致", kind)
		}
		single, err := runner.AnalyzeWindow(series, 10, 10)
		if err != nil {
			t.Fatalf("%s 单根窗口分析失败：%v", kind, err)
		}
		runnerCheckWaveResult(t, kind+"/window-single", single, runnerResultExpectation{
			baseDegree: ta.ElliottMinor, analysisCount: 1, maxScenarios: 25,
			minIndex: 10, expectedIndex: 10, expectedBars: 1,
		})
		windows := [][2]int{{4, 40}, {4, 30}, {10, 40}}
		windowResults := make(map[[2]int]ta.ElliottWaveAnalysisResult, len(windows))
		for _, bounds := range windows {
			startIndex, endIndex := bounds[0], bounds[1]
			label := fmt.Sprintf("%s/window-%d-%d", kind, startIndex, endIndex)
			first, err := runner.AnalyzeWindow(series, startIndex, endIndex)
			if err != nil {
				t.Fatalf("%s 窗口分析失败：%v", label, err)
			}
			again, err := runner.AnalyzeWindow(series, startIndex, endIndex)
			if err != nil {
				t.Fatalf("%s 重复窗口分析失败：%v", label, err)
			}
			if runnerWaveResultKey(first) != runnerWaveResultKey(again) {
				t.Fatalf("%s 窗口分析不可复现", label)
			}
			runnerCheckWaveResult(t, label, first, runnerResultExpectation{
				baseDegree: ta.ElliottMinor, analysisCount: 1, maxScenarios: 25,
				minIndex: startIndex, expectedIndex: endIndex, expectedBars: endIndex - startIndex + 1,
			})
			windowResults[bounds] = first
			if startIndex > 0 && endIndex >= series.Len() {
				t.Fatalf("%s 窗口边界测试设置错误", label)
			}
		}
		narrow := windowResults[[2]int{4, 30}]
		wide := windowResults[[2]int{4, 40}]
		narrowSnapshot, _ := narrow.AnalysisFor(ta.ElliottMinor)
		wideSnapshot, _ := wide.AnalysisFor(ta.ElliottMinor)
		if narrowSnapshot.BarCount >= wideSnapshot.BarCount {
			t.Fatalf("%s 较窄窗口 K 线数量 %d 应小于较宽窗口 %d", kind, narrowSnapshot.BarCount, wideSnapshot.BarCount)
		}

		startIndex, endIndex := 4, 40
		selection, ok, err := runner.SelectAcceptedOrFallbackBaseScenarioForWindow(series, startIndex, endIndex,
			nil, ta.ElliottWave3, 3, nil, 5, .2, .2, .2, .2)
		if err != nil {
			t.Fatalf("%s 基础窗口选择失败：%v", kind, err)
		}
		if !ok || selection.Assessment.Scenario().ID == "" {
			t.Fatalf("%s 基础窗口选择应返回情景", kind)
		}
		if selection.Accepted != selection.Assessment.PassesAnchoredWindowAcceptance(startIndex, endIndex,
			.2, .2, .2, .2, 5) {
			t.Fatalf("%s 基础窗口选择验收标记与验收判定不一致", kind)
		}
		directWindow, err := runner.AnalyzeWindow(series, startIndex, endIndex)
		if err != nil {
			t.Fatal(err)
		}
		direct, directOK, err := directWindow.RecommendedAcceptedOrFallbackBaseScenarioForWindow(series,
			startIndex, endIndex, nil, ta.ElliottWave3, 3, nil, 5, .2, .2, .2, .2)
		if err != nil || directOK != ok || runnerSelectionKey(selection) != fmt.Sprintf("%t|%s", selection.Accepted, runnerWindowAssessmentKey(direct)) {
			t.Fatalf("%s 运行器窗口选择应与直接窗口推荐一致", kind)
		}
		repeated, repeatedOK, err := runner.SelectAcceptedOrFallbackBaseScenarioForWindow(series, startIndex, endIndex,
			nil, ta.ElliottWave3, 3, nil, 5, .2, .2, .2, .2)
		if err != nil || repeatedOK != ok || runnerSelectionKey(repeated) != runnerSelectionKey(selection) {
			t.Fatalf("%s 基础窗口选择不可复现", kind)
		}
		for _, invalidCase := range []struct {
			name  string
			start int
			end   int
			drift int
			ok    bool
		}{
			{"负起点", -1, 10, 5, true},
			{"逆序", 10, 5, 5, true},
			{"终点越界", 0, series.Len(), 5, true},
			{"负漂移", 4, 40, -1, false},
		} {
			got, gotOK, gotErr := runner.SelectAcceptedOrFallbackBaseScenarioForWindow(series, invalidCase.start, invalidCase.end,
				nil, ta.ElliottWave3, 3, nil, invalidCase.drift, .2, .2, .2, .2)
			if gotErr == nil {
				t.Fatalf("%s/%s 应返回错误", kind, invalidCase.name)
			}
			if gotOK || got.Accepted || got.Assessment.Scenario().ID != "" {
				t.Fatalf("%s/%s 出错时应返回空选择", kind, invalidCase.name)
			}
		}
		missing, missingOK, err := runner.SelectAcceptedOrFallbackBaseScenarioForWindow(series, startIndex, endIndex,
			nil, ta.ElliottWave5, 99, nil, 5, .2, .2, .2, .2)
		if err != nil || missingOK || missing.Accepted || missing.Assessment.Scenario().ID != "" {
			t.Fatalf("%s 不存在的模板应返回空选择且不报错", kind)
		}
		strict, strictOK, strictErr := runner.SelectAcceptedOrFallbackBaseScenarioForWindow(series, startIndex, endIndex,
			nil, ta.ElliottWave3, 3, nil, 0, .95, .95, .9, .9)
		loose, looseOK, looseErr := runner.SelectAcceptedOrFallbackBaseScenarioForWindow(series, startIndex, endIndex,
			nil, ta.ElliottWave3, 3, nil, 20, 0, 0, 0, 0)
		if strictErr != nil || looseErr != nil || !looseOK {
			t.Fatalf("%s 严格或宽松窗口选择失败：strict=%v loose=%v err=%v/%v", kind, strictOK, looseOK, strictErr, looseErr)
		}
		if strict.Accepted && !loose.Accepted {
			t.Fatalf("%s 严格阈值已验收但宽松阈值未验收", kind)
		}
		if !loose.Accepted {
			t.Fatalf("%s 零阈值零漂移约束下宽松窗口选择应验收", kind)
		}
		for _, bullish := range []bool{true, false} {
			terminal, terminalOK, err := runner.SelectAcceptedOrFallbackTerminalLegForWindow(series, startIndex, endIndex,
				bullish, 6, .3, .2, .2, .2)
			if err != nil || !terminalOK {
				t.Fatalf("%s 终端腿选择（bullish=%v）失败：ok=%v err=%v", kind, bullish, terminalOK, err)
			}
			scenario := terminal.Assessment.Scenario()
			if terminal.Accepted != terminal.Assessment.PassesAnchoredWindowAcceptance(startIndex, endIndex,
				.3, .2, .2, .2, 6) {
				t.Fatalf("%s 终端腿验收标记与判定不一致（bullish=%v）", kind, bullish)
			}
			if bullish {
				if scenario.Type != ta.ScenarioImpulse || scenario.CurrentPhase != ta.ElliottWave5 ||
					scenario.WaveCount() != 5 || !scenario.HasKnownDirection() || !scenario.IsBullish() {
					t.Fatalf("%s 看涨终端腿情景模板不符：%+v", kind, scenario)
				}
			} else if scenario.CurrentPhase != ta.ElliottCorrectiveC || scenario.WaveCount() != 3 ||
				!scenario.HasKnownDirection() || !scenario.IsBearish() {
				t.Fatalf("%s 看跌终端腿情景模板不符：%+v", kind, scenario)
			}
		}
	}
}

func runnerCheckCurrentPhaseAssessment(t *testing.T, label string, assessment ta.ElliottCurrentPhaseAssessment, maxIndex int) {
	t.Helper()
	if !assessment.CurrentPhase.IsImpulse() {
		t.Fatalf("%s 当前周期阶段应为推动浪，实际为 %d", label, assessment.CurrentPhase)
	}
	runnerCheckUnitFloat(t, label+" 拟合", assessment.FitScore)
	runnerCheckScenario(t, label, assessment.Scenario, 0, maxIndex)
	if assessment.StartPrice.IsNaN() || assessment.StartPrice.Float64() <= 0 {
		t.Fatalf("%s 起始价无效：%s", label, assessment.StartPrice)
	}
	if assessment.CountLabel == "" {
		t.Fatalf("%s 缺少计数标签", label)
	}
	if assessment.InvalidationPrice.IsNaN() || assessment.PhaseInvalidationPrice.IsNaN() ||
		assessment.InvalidationPrice.Float64() <= 0 || assessment.PhaseInvalidationPrice.Float64() <= 0 {
		t.Fatalf("%s 失效价无效：%s/%s", label, assessment.InvalidationPrice, assessment.PhaseInvalidationPrice)
	}
}

func runnerCheckHistoricalLeg(t *testing.T, label string, leg ta.ElliottHistoricalLegAssessment, seriesLen int) {
	t.Helper()
	if leg.StartIndex < 0 || leg.EndIndex >= seriesLen || leg.StartIndex >= leg.EndIndex {
		t.Fatalf("%s 历史腿索引范围无效：%d-%d", label, leg.StartIndex, leg.EndIndex)
	}
	runnerCheckUnitFloat(t, label+" 拟合", leg.FitScore())
	if leg.FitScore() != leg.Assessment.FitScore() {
		t.Fatalf("%s 腿拟合与窗口评估拟合不一致", label)
	}
	runnerCheckUnitFloat(t, label+" 窗口拟合", leg.Assessment.WindowFitScore)
	runnerCheckUnitFloat(t, label+" 锚点拟合", leg.Assessment.AnchorFitScore)
	runnerCheckUnitFloat(t, label+" 枢轴优势", leg.Assessment.PivotDominanceScore)
	runnerCheckUnitFloat(t, label+" 进展", leg.Assessment.ProgressionScore)
	runnerCheckScenario(t, label, leg.Scenario(), 0, seriesLen-1)
}

// 当前周期与历史结构按合成行情验证：错误路径、确定性、候选排序与主备约束、历史腿与周期结构。
func TestElliottWaveAnalysisRunnerCurrentAndHistoryProperties(t *testing.T) {
	for _, kind := range []string{"decimal", "double"} {
		series := runnerSyntheticSeries(t, kind, 64)
		runner := ta.NewElliottWaveAnalysisRunnerBuilder().Degree(ta.ElliottMinor).
			HigherDegrees(0).LowerDegrees(0).MaxScenarios(5).Build()
		empty, err := ta.NewSeries(nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := runner.AnalyzeCurrentCycle(nil); err == nil {
			t.Fatalf("%s 空行情当前周期应返回错误", kind)
		}
		if _, err := runner.AnalyzeCurrentCycle(empty); err == nil {
			t.Fatalf("%s 空序列当前周期应返回错误", kind)
		}
		if _, err := runner.AnalyzeHistoricalStructure(nil); err == nil {
			t.Fatalf("%s 空行情历史结构应返回错误", kind)
		}
		if _, err := runner.AnalyzeHistoricalStructure(empty); err == nil {
			t.Fatalf("%s 空序列历史结构应返回错误", kind)
		}

		current, err := runner.AnalyzeCurrentCycle(series)
		if err != nil {
			t.Fatalf("%s 当前周期分析失败：%v", kind, err)
		}
		currentAgain, err := runner.AnalyzeCurrentCycle(series)
		if err != nil {
			t.Fatalf("%s 重复当前周期分析失败：%v", kind, err)
		}
		if runnerCurrentCycleKey(current) != runnerCurrentCycleKey(currentAgain) {
			t.Fatalf("%s 当前周期分析不可复现", kind)
		}
		if current.StartIndex < 0 || current.StartIndex >= series.Len() {
			t.Fatalf("%s 当前周期起始索引越界：%d", kind, current.StartIndex)
		}
		if len(current.Candidates) == 0 {
			t.Fatalf("%s 当前周期应产生候选", kind)
		}
		uniqueScenarioIDs := map[string]bool{}
		for i, candidate := range current.Candidates {
			label := fmt.Sprintf("%s/current/candidate%d", kind, i)
			if candidate.StartIndex < 0 || candidate.StartIndex >= series.Len() {
				t.Fatalf("%s 起始索引越界：%d", label, candidate.StartIndex)
			}
			if candidate.StartPrice.IsNaN() || candidate.StartPrice.Float64() <= 0 {
				t.Fatalf("%s 起始价无效：%s", label, candidate.StartPrice)
			}
			runnerCheckUnitFloat(t, label+" 锚点评分", candidate.AnchorScore)
			runnerCheckUnitFloat(t, label+" 总评分", candidate.TotalScore)
			if candidate.Rationale == "" {
				t.Fatalf("%s 缺少理由", label)
			}
			runnerCheckCurrentPhaseAssessment(t, label, candidate.Fit, series.Len()-1)
			if candidate.Fit.Scenario.StartIndex < candidate.StartIndex {
				t.Fatalf("%s 情景起点早于候选起点", label)
			}
			uniqueScenarioIDs[candidate.Fit.Scenario.ID] = true
			if i > 0 && current.Candidates[i-1].CompareTo(candidate) > 0 {
				t.Fatalf("%s 候选未按比较器排序", label)
			}
		}
		if current.Primary == nil || current.StartIndex != current.Candidates[0].StartIndex ||
			runnerPhaseAssessmentKey(current.Primary) != runnerPhaseAssessmentKey(&current.Candidates[0].Fit) {
			t.Fatalf("%s 主拟合应匹配首个候选", kind)
		}
		if current.Alternate != nil {
			if current.Alternate.CurrentPhase == current.Primary.CurrentPhase ||
				current.Alternate.Scenario.ID == current.Primary.Scenario.ID {
				t.Fatalf("%s 备用拟合应与主拟合同阶段或同情景冲突", kind)
			}
			runnerCheckCurrentPhaseAssessment(t, kind+"/current/alternate", *current.Alternate, series.Len()-1)
			matched := false
			for _, candidate := range current.Candidates {
				if runnerPhaseAssessmentKey(&candidate.Fit) == runnerPhaseAssessmentKey(current.Alternate) {
					matched = true
					break
				}
			}
			if !matched {
				t.Fatalf("%s 备用拟合应来自候选集合", kind)
			}
		}
		if got := current.DistinctCandidates(0); len(got) != 0 {
			t.Fatalf("%s DistinctCandidates(0) 应为空", kind)
		}
		if got := current.DistinctCandidates(-1); len(got) != 0 {
			t.Fatalf("%s DistinctCandidates(负数) 应为空", kind)
		}
		distinct := current.DistinctCandidates(len(current.Candidates) + 5)
		if len(distinct) != len(uniqueScenarioIDs) || len(distinct) > len(current.Candidates) {
			t.Fatalf("%s DistinctCandidates 去重数量 %d 与唯一情景数 %d 不符", kind, len(distinct), len(uniqueScenarioIDs))
		}
		seenDistinct := map[string]bool{}
		for _, candidate := range distinct {
			if seenDistinct[candidate.Fit.Scenario.ID] {
				t.Fatalf("%s DistinctCandidates 返回重复情景 %s", kind, candidate.Fit.Scenario.ID)
			}
			seenDistinct[candidate.Fit.Scenario.ID] = true
			if !uniqueScenarioIDs[candidate.Fit.Scenario.ID] {
				t.Fatalf("%s DistinctCandidates 返回未知情景 %s", kind, candidate.Fit.Scenario.ID)
			}
		}
		limited := current.DistinctCandidates(1)
		if len(limited) != 1 || limited[0].Fit.Scenario.ID != current.Candidates[0].Fit.Scenario.ID {
			t.Fatalf("%s DistinctCandidates(1) 应保留首个候选", kind)
		}

		history, err := runner.AnalyzeHistoricalStructure(series)
		if err != nil {
			t.Fatalf("%s 历史结构分析失败：%v", kind, err)
		}
		historyAgain, err := runner.AnalyzeHistoricalStructure(series)
		if err != nil {
			t.Fatalf("%s 重复历史结构分析失败：%v", kind, err)
		}
		if runnerHistoricalStructureKey(history) != runnerHistoricalStructureKey(historyAgain) {
			t.Fatalf("%s 历史结构分析不可复现", kind)
		}
		if len(history.Legs) == 0 || len(history.Cycles) == 0 {
			t.Fatalf("%s 合成行情应产生历史腿与周期：legs=%d cycles=%d", kind, len(history.Legs), len(history.Cycles))
		}
		if len(history.Cycles) > len(history.Legs) {
			t.Fatalf("%s 历史周期数量 %d 不应超过历史腿数量 %d", kind, len(history.Cycles), len(history.Legs))
		}
		for i, leg := range history.Legs {
			runnerCheckHistoricalLeg(t, fmt.Sprintf("%s/history/leg%d", kind, i), leg, series.Len())
		}
		for i, cycle := range history.Cycles {
			label := fmt.Sprintf("%s/history/cycle%d", kind, i)
			if !cycle.BullishLeg.Bullish || cycle.BearishLeg.Bullish {
				t.Fatalf("%s 周期腿方向错误", label)
			}
			runnerCheckHistoricalLeg(t, label+"/bull", cycle.BullishLeg, series.Len())
			runnerCheckHistoricalLeg(t, label+"/bear", cycle.BearishLeg, series.Len())
			if cycle.BullishLeg.EndIndex > cycle.BearishLeg.StartIndex {
				t.Fatalf("%s 看涨腿与看跌腿范围重叠：%d > %d", label, cycle.BullishLeg.EndIndex, cycle.BearishLeg.StartIndex)
			}
		}
	}
}

func TestElliottWaveAnalysisRunnerBuilderCopyAndErrors(t *testing.T) {
	series := runnerSyntheticSeries(t, "decimal", 44)
	empty, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal(err)
	}
	mustPanic := func(name string, run func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Fatalf("%s 应 panic", name)
			}
		}()
		run()
	}
	mustPanic("缺少基础级别", func() { ta.NewElliottWaveAnalysisRunnerBuilder().Build() })
	mustPanic("负高级别", func() { ta.NewElliottWaveAnalysisRunnerBuilder().HigherDegrees(-1) })
	mustPanic("负低级别", func() { ta.NewElliottWaveAnalysisRunnerBuilder().LowerDegrees(-1) })
	mustPanic("越界基础权重", func() { ta.NewElliottWaveAnalysisRunnerBuilder().BaseConfidenceWeight(1.1) })
	mustPanic("越界最小置信度", func() { ta.NewElliottWaveAnalysisRunnerBuilder().MinConfidence(-.1) })
	mustPanic("零最大情景", func() { ta.NewElliottWaveAnalysisRunnerBuilder().MaxScenarios(0) })
	mustPanic("负情景窗口", func() { ta.NewElliottWaveAnalysisRunnerBuilder().ScenarioSwingWindow(-1) })
	mustPanic("空选择器", func() { ta.NewElliottWaveAnalysisRunnerBuilder().SeriesSelector(nil) })
	mustPanic("空分析函数", func() { ta.NewElliottWaveAnalysisRunnerBuilder().AnalysisRunner(nil) })
	mustPanic("空检测器", func() { ta.NewElliottWaveAnalysisRunnerBuilder().SwingDetector(nil) })
	mustPanic("空置信模型", func() { ta.NewElliottWaveAnalysisRunnerBuilder().ConfidenceModel(nil) })
	mustPanic("空模型工厂", func() { ta.NewElliottWaveAnalysisRunnerBuilder().ConfidenceModelFactory(nil) })
	mustPanic("无效逻辑画像", func() { ta.NewElliottWaveAnalysisRunnerBuilder().LogicProfile(ta.ElliottLogicProfile(99)) })

	runner := buildReferenceRunner(t, "decimal", "custom")
	first, err := runner.Analyze(series)
	if err != nil {
		t.Fatal(err)
	}
	copyRunner := runner.Copy()
	second, err := copyRunner.Analyze(series)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Analyses) != len(second.Analyses) || len(first.RankedBaseScenarios) != len(second.RankedBaseScenarios) {
		t.Fatal("运行器副本分析数量不一致")
	}
	for i := range first.Analyses {
		if first.Analyses[i].Degree != second.Analyses[i].Degree || first.Analyses[i].Analysis.Index != second.Analyses[i].Analysis.Index ||
			runnerScenarioIDs(first.Analyses[i].Analysis.Scenarios) != runnerScenarioIDs(second.Analyses[i].Analysis.Scenarios) {
			t.Fatal("运行器副本分析结果不一致")
		}
	}
	if runnerWaveResultKey(first) != runnerWaveResultKey(second) {
		t.Fatal("运行器副本完整分析结果不一致")
	}
	if third, err := copyRunner.Copy().Analyze(series); err != nil || runnerWaveResultKey(first) != runnerWaveResultKey(third) {
		t.Fatal("运行器副本的再次副本分析不一致")
	}
	if _, err := runner.Analyze(nil); err == nil {
		t.Fatal("空行情应返回错误")
	}
	if _, err := runner.Analyze(empty); err == nil {
		t.Fatal("空序列应返回错误")
	}
	if _, err := runner.AnalyzeWindow(series, -1, 5); err == nil {
		t.Fatal("负窗口起点应返回错误")
	}
	if _, err := runner.AnalyzeWindow(series, 5, 4); err == nil {
		t.Fatal("逆序窗口应返回错误")
	}
	if _, err := runner.AnalyzeWindow(series, 0, series.Len()); err == nil {
		t.Fatal("越界窗口终点应返回错误")
	}
	if _, err := runner.AnalyzeCurrentCycle(nil); err == nil {
		t.Fatal("当前周期空行情应返回错误")
	}
	if _, err := runner.AnalyzeHistoricalStructure(empty); err == nil {
		t.Fatal("历史结构空行情应返回错误")
	}
	full, err := runner.AnalyzeWindow(series, 0, series.Len()-1)
	if err != nil || len(full.Analyses) != len(first.Analyses) || runnerWaveResultKey(full) != runnerWaveResultKey(first) {
		t.Fatal("完整窗口应与直接分析一致")
	}

	customRunner := ta.NewElliottWaveAnalysisRunnerBuilder().Degree(ta.ElliottMinor).HigherDegrees(1).LowerDegrees(0).
		AnalysisRunner(func(selected *ta.Series, degree ta.ElliottDegree) *ta.ElliottAnalysisResult {
			if degree == ta.ElliottIntermediate {
				return nil
			}
			result, e := ta.NewElliottAnalysisResult(ta.ElliottAnalysisResultConfig{Degree: degree, Index: selected.Len() - 1})
			if e != nil {
				panic(e)
			}
			return &result
		}).Build()
	skipped, err := customRunner.Analyze(series)
	if err != nil {
		t.Fatal(err)
	}
	if len(skipped.Analyses) != 1 || skipped.Analyses[0].Degree != ta.ElliottMinor || len(skipped.RankedBaseScenarios) != 0 {
		t.Fatal("空结果跳过或基础快照行为不符")
	}
	foundSkip := false
	for _, note := range skipped.Notes {
		if strings.Contains(note, "runner returned null result") {
			foundSkip = true
		}
	}
	if !foundSkip {
		t.Fatal("缺少空结果提示注释")
	}
	selectorRunner := ta.NewElliottWaveAnalysisRunnerBuilder().Degree(ta.ElliottMinor).HigherDegrees(1).LowerDegrees(0).
		SeriesSelector(func(selected *ta.Series, degree ta.ElliottDegree) *ta.Series {
			if degree == ta.ElliottIntermediate {
				return nil
			}
			return selected
		}).Build()
	if result, err := selectorRunner.Analyze(series); err != nil || len(result.Analyses) != 1 || !strings.Contains(strings.Join(result.Notes, "||"), "selected series was empty") {
		t.Fatal("空选择器结果注释不符")
	}
}
