package elliottwave_test

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/elliottwave"
)

func decodeJSON(t *testing.T, text string) any {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		t.Fatalf("无法解析 JSON：%v", err)
	}
	return value
}

func mustJSONMap(t *testing.T, text string) map[string]any {
	t.Helper()
	value, ok := decodeJSON(t, text).(map[string]any)
	if !ok {
		t.Fatalf("JSON 顶层应为对象：%s", text)
	}
	return value
}

func assertProbabilityMap(t *testing.T, label string, probabilities map[string]float64, scenarioIDs map[string]bool) {
	t.Helper()
	total := 0.0
	for id, value := range probabilities {
		if !scenarioIDs[id] {
			t.Errorf("%s 包含未知情景 %q", label, id)
		}
		if !elliottInRange(value, 0, 1) {
			t.Errorf("%s 情景 %q 概率超出范围：%v", label, id, value)
		}
		total += value
	}
	if len(probabilities) > 0 && math.Abs(total-1) > 1e-9 {
		t.Errorf("%s 概率和为 %v，期望 1", label, total)
	}
}

func maxProbability(probabilities map[string]float64) float64 {
	best := -1.0
	for _, value := range probabilities {
		if value > best {
			best = value
		}
	}
	return best
}

func assertSwingData(t *testing.T, label string, swings []elliottwave.SwingData, endIndex int) {
	t.Helper()
	for i, swing := range swings {
		if swing.FromIndex < 0 || swing.ToIndex < 0 ||
			swing.FromIndex >= swing.ToIndex || swing.ToIndex > endIndex {
			t.Errorf("%s 第 %d 个摆动索引非法：%d -> %d（终点 %d）",
				label, i, swing.FromIndex, swing.ToIndex, endIndex)
		}
		if !elliottFinite(swing.FromPrice) || !elliottFinite(swing.ToPrice) ||
			swing.FromPrice <= 0 || swing.ToPrice <= 0 {
			t.Errorf("%s 第 %d 个摆动价格非法：%v -> %v", label, i, swing.FromPrice, swing.ToPrice)
		}
		if swing.IsRising != (swing.ToPrice >= swing.FromPrice) {
			t.Errorf("%s 第 %d 个摆动方向标志与价格不一致：%+v", label, i, swing)
		}
	}
}

func TestIndicatorSuiteAndReportProperties(t *testing.T) {
	series := loadExampleSeries(t, elliottwave.ElliottSP500Resource)
	suite, err := elliottwave.AnalyzeIndicatorSuite(series, ta.ElliottPrimary, 0.25)
	if err != nil {
		t.Fatal(err)
	}
	if suite.Degree != ta.ElliottPrimary || suite.EndIndex != series.Len()-1 {
		t.Errorf("套件元数据不一致：级别=%s 终点=%d（行情长度 %d）",
			suite.Degree, suite.EndIndex, series.Len())
	}
	if !validElliottPhase(suite.Phase) {
		t.Errorf("最新阶段非法：%s", suite.Phase)
	}
	if suite.ImpulseConfirmed && suite.CorrectiveConfirmed {
		t.Error("推动与调整确认不应同时为真")
	}
	if suite.RawSwingCount < 0 || suite.FilteredSwingCount < 0 ||
		suite.FilteredSwingCount > suite.RawSwingCount {
		t.Errorf("摆动计数关系非法：原始 %d，过滤后 %d", suite.RawSwingCount, suite.FilteredSwingCount)
	}
	if !suite.SwingMetadata.IsValid() {
		t.Error("真实行情应产生有效的摆动元数据")
	}
	if suite.SwingMetadata.Size() > 0 {
		high := suite.SwingMetadata.HighestPrice().Float64()
		low := suite.SwingMetadata.LowestPrice().Float64()
		if !elliottFinite(high) || !elliottFinite(low) || high < low {
			t.Errorf("摆动价格区间非法：高 %v，低 %v", high, low)
		}
	}
	if suite.Ratio.Type > ta.ElliottRatioNone {
		t.Errorf("比率类型非法：%v", suite.Ratio.Type)
	}
	if suite.Ratio.Type != ta.ElliottRatioNone && !suite.Ratio.IsValid() {
		t.Errorf("非空比率应有效：%+v", suite.Ratio)
	}
	if suite.Channel.IsValid() {
		upper := suite.Channel.Upper.Float64()
		lower := suite.Channel.Lower.Float64()
		median := suite.Channel.Median.Float64()
		if !elliottFinite(upper) || !elliottFinite(lower) || upper < lower {
			t.Errorf("通道上下界非法：上 %v，下 %v", upper, lower)
		}
		if !elliottFinite(median) || median < lower || median > upper {
			t.Errorf("通道中线 %v 超出 [%v,%v]", median, lower, upper)
		}
	}
	if !suite.ConfluenceScore.IsNaN() && !elliottInRange(suite.ConfluenceScore.Float64(), 0, 1) {
		t.Errorf("汇合分数超出范围：%v", suite.ConfluenceScore)
	}
	if suite.Confluent && suite.ConfluenceScore.IsNaN() {
		t.Error("汇合标志为真时分数不应为 NaN")
	}
	if suite.ScenarioSet.Size() == 0 {
		t.Fatal("真实行情应生成至少一个情景")
	}
	bias := suite.TrendBias
	if !validTrendDirection(bias.Direction) {
		t.Errorf("趋势方向非法：%s", bias.Direction)
	}
	if bias.TotalScenarios() != suite.ScenarioSet.Size() {
		t.Errorf("趋势偏差情景数 %d 与情景集大小 %d 不一致", bias.TotalScenarios(), suite.ScenarioSet.Size())
	}
	if bias.KnownDirectionCount() != bias.BullishCount+bias.BearishCount {
		t.Errorf("趋势偏差方向计数不一致：%+v", bias)
	}
	if bias.BullishWeight < 0 || bias.BearishWeight < 0 ||
		!elliottFinite(bias.BullishWeight) || !elliottFinite(bias.BearishWeight) {
		t.Errorf("趋势偏差权重非法：%+v", bias)
	}
	if totalWeight := bias.BullishWeight + bias.BearishWeight; totalWeight > 0 {
		expectedScore := (bias.BullishWeight - bias.BearishWeight) / totalWeight
		if !elliottNear(bias.Score, expectedScore) {
			t.Errorf("趋势偏差分数 %v 与权重 %v/%v 不一致，期望 %v",
				bias.Score, bias.BullishWeight, bias.BearishWeight, expectedScore)
		}
	}
	if bias.IsBullish() && !(bias.Score > 0) {
		t.Errorf("看涨方向的分值应为正：%v", bias.Score)
	}
	if bias.IsBearish() && !(bias.Score < 0) {
		t.Errorf("看跌方向的分值应为负：%v", bias.Score)
	}

	report := elliottwave.BuildAnalysisReport(suite)
	if report.Degree != suite.Degree || report.EndIndex != suite.EndIndex {
		t.Errorf("报告元数据不一致：%s/%d 与 %s/%d",
			report.Degree, report.EndIndex, suite.Degree, suite.EndIndex)
	}
	if report.SwingSnapshot.Valid != suite.SwingMetadata.IsValid() ||
		report.SwingSnapshot.Swings != suite.SwingMetadata.Size() {
		t.Errorf("报告摆动快照与套件不一致：%+v 与 %+v", report.SwingSnapshot, suite.SwingMetadata)
	}
	if report.LatestAnalysis.Phase != suite.Phase ||
		report.LatestAnalysis.ImpulseConfirmed != suite.ImpulseConfirmed ||
		report.LatestAnalysis.CorrectiveConfirmed != suite.CorrectiveConfirmed ||
		report.LatestAnalysis.RatioType != suite.Ratio.Type ||
		report.LatestAnalysis.Confluent != suite.Confluent ||
		report.LatestAnalysis.Invalidation != suite.Invalidation {
		t.Errorf("报告最新分析与套件不一致：%+v", report.LatestAnalysis)
	}
	if report.ScenarioSummary.Summary != suite.ScenarioSet.Summary() ||
		report.ScenarioSummary.StrongConsensus != suite.ScenarioSet.HasStrongConsensus() ||
		report.ScenarioSummary.ConsensusPhase != suite.ScenarioSet.Consensus() {
		t.Errorf("报告情景摘要与套件不一致：%+v", report.ScenarioSummary)
	}
	if report.TrendBias != suite.TrendBias {
		t.Errorf("报告趋势偏差与套件不一致：%+v 与 %+v", report.TrendBias, suite.TrendBias)
	}

	scenarioIDs := map[string]bool{}
	for _, scenario := range suite.ScenarioSet.All() {
		scenarioIDs[scenario.ID] = true
	}
	rawProbabilities := elliottwave.ComputeScenarioProbabilities(suite.ScenarioSet)
	assertProbabilityMap(t, "原始概率", rawProbabilities, scenarioIDs)
	if len(rawProbabilities) == 0 {
		t.Fatal("真实情景集应产生概率")
	}
	calibrated, calibration := elliottwave.CalibrateScenarioProbabilities(rawProbabilities, report.ScenarioSummary, report.TrendBias)
	assertProbabilityMap(t, "校准概率", calibrated, scenarioIDs)
	if calibration != report.ProbabilityCalibration {
		t.Errorf("报告校准配置与重算结果不一致：%+v 与 %+v", report.ProbabilityCalibration, calibration)
	}
	if calibration.Profile == "" || calibration.Method == "" {
		t.Errorf("校准配置缺少文本元数据：%+v", calibration)
	}
	if !elliottInRange(calibration.ShrinkFactor, 0.45, 0.95) {
		t.Errorf("收缩因子超出范围：%v", calibration.ShrinkFactor)
	}

	gate := report.OutlookGate
	if gate.OutlookLabel != "BULLISH" && gate.OutlookLabel != "BEARISH" && gate.OutlookLabel != "NEUTRAL" {
		t.Errorf("展望标签非法：%q", gate.OutlookLabel)
	}
	if gate.Eligible && gate.OutlookLabel != report.TrendBias.Direction.String() {
		t.Errorf("可发布展望标签 %q 与趋势方向 %s 不一致", gate.OutlookLabel, report.TrendBias.Direction)
	}
	if !gate.Eligible && gate.OutlookLabel != "NEUTRAL" {
		t.Errorf("不可发布展望标签应为 NEUTRAL，实际 %q", gate.OutlookLabel)
	}
	if gate.Reason == "" {
		t.Error("展望门控缺少原因说明")
	}
	if !elliottInRange(gate.TopScenarioProbability, 0, 1) ||
		!elliottInRange(gate.CalibratedTopProbability, 0, 1) {
		t.Errorf("门控概率超出范围：%+v", gate)
	}
	if !elliottNear(gate.TopScenarioProbability, maxProbability(rawProbabilities)) {
		t.Errorf("门控最高原始概率 %v 与计算值 %v 不一致",
			gate.TopScenarioProbability, maxProbability(rawProbabilities))
	}
	if !elliottNear(gate.CalibratedTopProbability, maxProbability(calibrated)) {
		t.Errorf("门控最高校准概率 %v 与计算值 %v 不一致",
			gate.CalibratedTopProbability, maxProbability(calibrated))
	}
	if !elliottFinite(gate.TopTwoSpread) || gate.TopTwoSpread < 0 ||
		!elliottFinite(gate.TopThreeSpread) || gate.TopThreeSpread < gate.TopTwoSpread-1e-12 {
		t.Errorf("门控价差非法：二名 %v，三名 %v", gate.TopTwoSpread, gate.TopThreeSpread)
	}
	if !elliottNear(gate.TrendStrength, math.Abs(report.TrendBias.Score)) {
		t.Errorf("门控趋势强度 %v 与趋势偏差分值 %v 不一致", gate.TrendStrength, report.TrendBias.Score)
	}

	baseScenario, hasBase := suite.ScenarioSet.Base()
	if hasBase != (report.BaseCase != nil) {
		t.Errorf("基础情景存在性不一致：套件 %v，报告 %v", hasBase, report.BaseCase != nil)
	}
	alternatives := suite.ScenarioSet.Alternatives()
	if len(report.Alternatives) != len(alternatives) {
		t.Errorf("替代情景数量为 %d，期望 %d", len(report.Alternatives), len(alternatives))
	}
	rawSum, calibratedSum := 0.0, 0.0
	if report.BaseCase != nil {
		base := report.BaseCase
		if base.CurrentPhase != baseScenario.CurrentPhase || base.Type != baseScenario.Type {
			t.Errorf("基础情景元数据不一致：%s/%s 与 %s/%s",
				base.CurrentPhase, base.Type, baseScenario.CurrentPhase, baseScenario.Type)
		}
		if !elliottNear(base.ScenarioProbability, rawProbabilities[baseScenario.ID]) ||
			!elliottNear(base.CalibratedProbability, calibrated[baseScenario.ID]) {
			t.Errorf("基础情景概率与计算值不一致：%v/%v 与 %v/%v",
				base.ScenarioProbability, base.CalibratedProbability,
				rawProbabilities[baseScenario.ID], calibrated[baseScenario.ID])
		}
		if !elliottInRange(base.OverallConfidence, 0, 100) ||
			!elliottNear(base.OverallConfidence, baseScenario.Confidence.AsPercentage()) {
			t.Errorf("基础情景置信度 %v 与情景 %v 不一致", base.OverallConfidence, baseScenario.Confidence.AsPercentage())
		}
		if base.ConfidenceLevel != "HIGH" && base.ConfidenceLevel != "MEDIUM" && base.ConfidenceLevel != "LOW" {
			t.Errorf("基础情景置信度等级非法：%q", base.ConfidenceLevel)
		}
		if base.Direction != "BULLISH" && base.Direction != "BEARISH" {
			t.Errorf("基础情景方向非法：%q", base.Direction)
		}
		if base.PrimaryReason == "" || base.WeakestFactor == "" {
			t.Errorf("基础情景缺少原因或最弱因素：%+v", base)
		}
		if !elliottFinite(base.InvalidationPrice) || !elliottFinite(base.PrimaryTarget) ||
			base.InvalidationPrice <= 0 || base.PrimaryTarget <= 0 {
			t.Errorf("基础情景目标或失效价非法：%v / %v", base.InvalidationPrice, base.PrimaryTarget)
		}
		if !elliottInRange(base.FibonacciScore, 0, 100) ||
			!elliottInRange(base.TimeScore, 0, 100) ||
			!elliottInRange(base.AlternationScore, 0, 100) ||
			!elliottInRange(base.ChannelScore, 0, 100) ||
			!elliottInRange(base.CompletenessScore, 0, 100) {
			t.Errorf("基础情景分项评分超出范围：%+v", base)
		}
		assertSwingData(t, "基础情景", base.Swings, report.EndIndex)
		rawSum += base.ScenarioProbability
		calibratedSum += base.CalibratedProbability
	}
	for i, alternative := range report.Alternatives {
		scenario := alternatives[i]
		if alternative.CurrentPhase != scenario.CurrentPhase || alternative.Type != scenario.Type {
			t.Errorf("第 %d 个替代情景元数据不一致", i)
		}
		if !elliottNear(alternative.ScenarioProbability, rawProbabilities[scenario.ID]) ||
			!elliottNear(alternative.CalibratedProbability, calibrated[scenario.ID]) {
			t.Errorf("第 %d 个替代情景概率与计算值不一致", i)
		}
		if !elliottInRange(alternative.ConfidencePercent, 0, 100) ||
			!elliottNear(alternative.ConfidencePercent, scenario.Confidence.AsPercentage()) {
			t.Errorf("第 %d 个替代情景置信度 %v 与情景 %v 不一致",
				i, alternative.ConfidencePercent, scenario.Confidence.AsPercentage())
		}
		assertSwingData(t, "替代情景", alternative.Swings, report.EndIndex)
		rawSum += alternative.ScenarioProbability
		calibratedSum += alternative.CalibratedProbability
	}
	if hasBase {
		if math.Abs(rawSum-1) > 1e-9 {
			t.Errorf("报告原始概率和为 %v，期望 1", rawSum)
		}
		if math.Abs(calibratedSum-1) > 1e-9 {
			t.Errorf("报告校准概率和为 %v，期望 1", calibratedSum)
		}
	}

	coreJSON, err := report.ToJSON(false)
	if err != nil {
		t.Fatal(err)
	}
	core := mustJSONMap(t, coreJSON)
	coreKeys := []string{
		"degree", "endIndex", "swingSnapshot", "latestAnalysis", "scenarioSummary",
		"trendBias", "probabilityCalibration", "outlookGate", "baseCase", "alternatives",
	}
	if len(core) != len(coreKeys) {
		t.Errorf("核心 JSON 字段数量为 %d，期望 %d", len(core), len(coreKeys))
	}
	for _, key := range coreKeys {
		if _, exists := core[key]; !exists {
			t.Errorf("核心 JSON 缺少字段 %s", key)
		}
	}
	if _, exists := core["baseCaseChartImage"]; exists {
		t.Error("非图表 JSON 不应包含 baseCaseChartImage")
	}
	if _, exists := core["alternativeChartImages"]; exists {
		t.Error("非图表 JSON 不应包含 alternativeChartImages")
	}
	if core["degree"] != suite.Degree.String() {
		t.Errorf("JSON 级别为 %v，期望 %s", core["degree"], suite.Degree)
	}
	latestJSON, ok := core["latestAnalysis"].(map[string]any)
	if !ok {
		t.Fatalf("JSON latestAnalysis 类型错误：%T", core["latestAnalysis"])
	}
	ratioTypeName := map[ta.ElliottRatioType]string{
		ta.ElliottRetracement: "RETRACEMENT",
		ta.ElliottExtension:   "EXTENSION",
		ta.ElliottRatioNone:   "NONE",
	}[suite.Ratio.Type]
	if latestJSON["phase"] != suite.Phase.String() || latestJSON["ratioType"] != ratioTypeName {
		t.Errorf("JSON 最新分析枚举不一致：%v / %v", latestJSON["phase"], latestJSON["ratioType"])
	}
	trendJSON, ok := core["trendBias"].(map[string]any)
	if !ok {
		t.Fatalf("JSON trendBias 类型错误：%T", core["trendBias"])
	}
	if trendJSON["direction"] != suite.TrendBias.Direction.String() {
		t.Errorf("JSON 趋势方向为 %v，期望 %s", trendJSON["direction"], suite.TrendBias.Direction)
	}
	summaryJSON, ok := core["scenarioSummary"].(map[string]any)
	if !ok {
		t.Fatalf("JSON scenarioSummary 类型错误：%T", core["scenarioSummary"])
	}
	if summaryJSON["consensusPhase"] != suite.ScenarioSet.Consensus().String() {
		t.Errorf("JSON 共识阶段为 %v，期望 %s", summaryJSON["consensusPhase"], suite.ScenarioSet.Consensus())
	}
	gateJSON, ok := core["outlookGate"].(map[string]any)
	if !ok {
		t.Fatalf("JSON outlookGate 类型错误：%T", core["outlookGate"])
	}
	if gateJSON["outlookLabel"] != report.OutlookGate.OutlookLabel {
		t.Errorf("JSON 展望标签为 %v，期望 %q", gateJSON["outlookLabel"], report.OutlookGate.OutlookLabel)
	}
	repeatJSON, err := report.ToJSON(false)
	if err != nil {
		t.Fatal(err)
	}
	if repeatJSON != coreJSON {
		t.Error("重复生成核心 JSON 不一致")
	}
	marshaled, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(mustJSONMap(t, string(marshaled)), core) {
		t.Error("MarshalJSON 与 ToJSON(false) 结构不一致")
	}

	withChartsJSON, err := report.WithChartImages(nil, nil).ToJSON(true)
	if err != nil {
		t.Fatal(err)
	}
	withCharts := mustJSONMap(t, withChartsJSON)
	if len(withCharts) != len(coreKeys)+2 {
		t.Errorf("图表 JSON 字段数量为 %d，期望 %d", len(withCharts), len(coreKeys)+2)
	}
	if value, exists := withCharts["baseCaseChartImage"]; !exists || value != nil {
		t.Errorf("带图表 JSON 应以 null 保留基础情景图像字段：%#v", value)
	}
	if value, exists := withCharts["alternativeChartImages"]; !exists || !reflect.DeepEqual(value, []any{}) {
		t.Errorf("带图表 JSON 的替代情景图像列表应为空数组：%#v", value)
	}

	baseImage, altImage := "base-image", "alt-image"
	withImages := report.WithChartImages(&baseImage, []*string{&altImage})
	baseImage, altImage = "mutated-base", "mutated-alt"
	withImagesJSON, err := withImages.ToJSON(true)
	if err != nil {
		t.Fatal(err)
	}
	images := mustJSONMap(t, withImagesJSON)
	if images["baseCaseChartImage"] != "base-image" {
		t.Errorf("基础图表编码未与输入隔离：%v", images["baseCaseChartImage"])
	}
	alternativesList, ok := images["alternativeChartImages"].([]any)
	if !ok || len(alternativesList) != 1 || alternativesList[0] != "alt-image" {
		t.Errorf("替代图表编码未与输入隔离：%#v", images["alternativeChartImages"])
	}
	if report.BaseCaseChartImage != nil || len(report.AlternativeChartImages) != 0 {
		t.Errorf("WithChartImages 修改了原报告：%+v", report)
	}

	if _, err := elliottwave.AnalyzeIndicatorSuite(nil, ta.ElliottPrimary, 0.25); err == nil {
		t.Error("nil 行情分析应报错")
	}
	emptySeries, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := elliottwave.AnalyzeIndicatorSuite(emptySeries, ta.ElliottPrimary, 0.25); err == nil {
		t.Error("空行情分析应报错")
	}
	for _, tolerance := range []float64{-0.01, 1.01, math.NaN()} {
		if _, err := elliottwave.AnalyzeIndicatorSuite(series, ta.ElliottPrimary, tolerance); err == nil {
			t.Errorf("无效容差 %v 应被拒绝", tolerance)
		}
	}
	if probabilities := elliottwave.ComputeScenarioProbabilities(ta.EmptyElliottScenarioSet(0)); len(probabilities) != 0 {
		t.Errorf("空情景集概率应为空，实际 %v", probabilities)
	}
}
