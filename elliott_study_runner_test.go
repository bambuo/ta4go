package ta_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"math"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func studyRefSyntheticClose(index int) float64 {
	switch index {
	case 1:
		return 100
	case 3:
		return 120
	case 5:
		return 110
	case 7:
		return 140
	case 9:
		return 130
	case 11:
		return 160
	case 13:
		return 150
	case 15:
		return 180
	case 17:
		return 170
	default:
		return float64(100 + index)
	}
}

func studyRefDoubleText(value float64) string {
	return num.Double(value).String()
}

func studyRefSeries(t *testing.T, count int) *ta.Series {
	t.Helper()
	start := time.Date(2018, 1, 1, 0, 0, 0, 0, time.UTC)
	bars := make([]ta.Bar, count)
	for i := range bars {
		closePrice := studyRefSyntheticClose(i)
		bars[i] = ta.Bar{
			Period: 24 * time.Hour, End: start.AddDate(0, 0, i+1),
			Open:   parse(t, studyRefDoubleText(closePrice)),
			High:   parse(t, studyRefDoubleText(closePrice+1)),
			Low:    parse(t, studyRefDoubleText(closePrice-1)),
			Close:  parse(t, studyRefDoubleText(closePrice)),
			Volume: parse(t, "1"), Amount: parse(t, studyRefDoubleText(closePrice)), Trades: 1,
		}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func studyRefDetectorFactory(t *testing.T) *ta.ElliottSwingDetectorFactory {
	t.Helper()
	factory, err := ta.NewElliottSwingDetectorFactory(func() ta.ElliottSwingDetector {
		return ta.ElliottSwingDetectorFunc(func(series *ta.Series, index int, _ ta.ElliottDegree) ta.ElliottSwingDetectorResult {
			pivots := []ta.SwingPivot{}
			for _, pivotIndex := range []int{1, 3, 5, 7, 9, 11, 13, 15, 17} {
				if pivotIndex >= 0 && pivotIndex <= index && pivotIndex < series.Len() {
					pivotType := ta.PivotHigh
					if pivotIndex%4 == 1 {
						pivotType = ta.PivotLow
					}
					pivots = append(pivots, ta.SwingPivot{Index: pivotIndex, Price: series.Bar(pivotIndex).Close, Type: pivotType})
				}
			}
			return ta.ElliottSwingDetectorResult{Pivots: pivots, Swings: []ta.ElliottSwing{}}
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	return factory
}

type studyRefRule struct {
	id       string
	evidence func() ta.ElliottRuleEvidence
}

func (r studyRefRule) ID() string { return r.id }
func (r studyRefRule) Evaluate(ta.ElliottTopologyCandidate) ta.ElliottRuleEvidence {
	return r.evidence()
}
func (r studyRefRule) EvaluateOnSeries(ta.ElliottTopologyCandidate, *ta.Series) ta.ElliottRuleEvidence {
	return r.evidence()
}

func studyRefRules() []ta.ElliottRelationshipRule {
	return []ta.ElliottRelationshipRule{
		studyRefRule{"first", func() ta.ElliottRuleEvidence {
			return ta.ElliottRuleEvidencePass("first", []string{"synthetic"}, "synthetic pass")
		}},
		studyRefRule{"second", func() ta.ElliottRuleEvidence {
			return ta.ElliottRuleEvidencePass("second", []string{"synthetic"}, "synthetic pass")
		}},
		studyRefRule{"failing", func() ta.ElliottRuleEvidence {
			return ta.ElliottRuleEvidenceFail("failing", []string{"synthetic-fail"}, "synthetic fail")
		}},
		studyRefRule{"scored", func() ta.ElliottRuleEvidence {
			return ta.ElliottRuleEvidenceScored("scored", 0.1, []string{"score-obs"}, "scored pass")
		}},
		studyRefRule{"pending", func() ta.ElliottRuleEvidence {
			return ta.ElliottRuleEvidencePending("pending", []string{"wait"}, "synthetic pending")
		}},
		studyRefRule{"unavailable", func() ta.ElliottRuleEvidence {
			return ta.ElliottRuleEvidenceUnavailable("unavailable", "synthetic unavailable")
		}},
		studyRefRule{"na", func() ta.ElliottRuleEvidence {
			return ta.ElliottRuleEvidenceNotApplicable("na", "synthetic not applicable")
		}},
	}
}

func studyRefConfiguration(t *testing.T, ensembleSize int) ta.ElliottStudyConfiguration {
	t.Helper()
	partitions, err := ta.NewElliottStudyPartitions([]ta.ElliottStudyPartition{
		{Name: "calibration", Start: time.Date(2018, 1, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2018, 1, 12, 0, 0, 0, 0, time.UTC)},
		{Name: "validation", Start: time.Date(2018, 1, 13, 0, 0, 0, 0, time.UTC), End: time.Date(2018, 1, 20, 0, 0, 0, 0, time.UTC)},
		{Name: "holdout", Start: time.Date(2018, 1, 21, 0, 0, 0, 0, time.UTC), End: time.Date(2018, 1, 31, 0, 0, 0, 0, time.UTC)},
	}, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	detectors := []ta.ElliottDetectorSpec{
		{Name: "synthetic", Factory: studyRefDetectorFactory(t)},
		{Name: "fractal-w3", Factory: mustStudyFactory(t, func() ta.ElliottSwingDetector { return ta.NewFractalElliottSwingDetector(3) })},
	}
	config, err := ta.NewElliottStudyConfiguration(partitions, "fixture-fingerprint", 5252026, []int{2}, ensembleSize,
		detectors, "synthetic-primary", []string{"MOTIVE_5", "CORRECTIVE_3", "CYCLE_5_3", "3+3", "5+5", "change-point-baseline"})
	if err != nil {
		t.Fatal(err)
	}
	return config
}

func mustStudyFactory(t *testing.T, create func() ta.ElliottSwingDetector) *ta.ElliottSwingDetectorFactory {
	t.Helper()
	factory, err := ta.NewElliottSwingDetectorFactory(create)
	if err != nil {
		t.Fatal(err)
	}
	return factory
}

func studyRefRunner(t *testing.T) *ta.ElliottStudyRunner {
	t.Helper()
	runner, err := ta.NewElliottStudyRunnerWithConfiguration(studyRefDetectorFactory(t),
		[]ta.ElliottTopologyGrammar{ta.ElliottMotive5Grammar, ta.ElliottCorrective3Grammar, ta.ElliottCycle53Grammar},
		studyRefRules(), studyRefConfiguration(t, 2))
	if err != nil {
		t.Fatal(err)
	}
	return runner
}

func studyRefPivots(pivots []ta.ElliottConfirmedPivot) string {
	if len(pivots) == 0 {
		return "-"
	}
	parts := make([]string, len(pivots))
	for i, pivot := range pivots {
		parts[i] = fmt.Sprintf("%d:%d:%d:%s", pivot.PivotIndex, pivot.ConfirmationIndex, int(pivot.Type), pivot.Price.String())
	}
	return strings.Join(parts, "|")
}

func studyRefEvidence(items []ta.ElliottRuleEvidence) string {
	if len(items) == 0 {
		return "-"
	}
	parts := make([]string, len(items))
	for i, item := range items {
		score := "-"
		if item.Score != nil {
			score = num.Double(*item.Score).String()
		}
		observations := strings.Join(item.Observations, "/")
		if observations == "" {
			observations = "-"
		}
		parts[i] = fmt.Sprintf("%s~%d~%s~%s~%s", item.RuleID, int(item.State), score, observations, item.Explanation)
	}
	return strings.Join(parts, ",")
}

func studyRefCandidates(analysis ta.ElliottTopologyAnalysis) string {
	if len(analysis.Candidates) == 0 {
		return "-"
	}
	parts := make([]string, len(analysis.Candidates))
	for i, candidate := range analysis.Candidates {
		parts[i] = fmt.Sprintf("%d:%d:%s", int(candidate.Grammar), int(candidate.Direction), studyRefPivots(candidate.Pivots))
	}
	return strings.Join(parts, ";")
}

func studyRefCandidateEvidence(items [][]ta.ElliottRuleEvidence) string {
	if len(items) == 0 {
		return "-"
	}
	parts := make([]string, len(items))
	for i, item := range items {
		parts[i] = "(" + studyRefEvidence(item) + ")"
	}
	return strings.Join(parts, ";")
}

func studyRefBar(bar ta.Bar) string {
	return fmt.Sprintf("%d:%s:%s:%s:%s:%s:%s:%s:%d", bar.Period.Nanoseconds(), bar.End.UTC().Format(time.RFC3339Nano),
		bar.Open.String(), bar.High.String(), bar.Low.String(), bar.Close.String(),
		bar.Volume.String(), bar.Amount.String(), bar.Trades)
}

type studyRefDigestObserver struct {
	digests map[string]hash.Hash
	counts  map[string]int64
}

func newStudyRefDigestObserver() *studyRefDigestObserver {
	observer := &studyRefDigestObserver{digests: map[string]hash.Hash{}, counts: map[string]int64{}}
	for _, kind := range []string{"alternative", "nullBar", "nullTape", "topology"} {
		observer.digests[kind] = sha256.New()
	}
	return observer
}

func (o *studyRefDigestObserver) scope(scope ta.ElliottStudyScope) string {
	return fmt.Sprintf("%s~%s~%s~%s~%s~%d~%d", scope.Section, scope.Mode, scope.Grammar, strings.Join(scope.ActiveRules, ","), scope.Detector, scope.NullBlockLength, scope.NullMemberIndex)
}

func (o *studyRefDigestObserver) record(kind, line string) {
	_, _ = o.digests[kind].Write([]byte(line + "\n"))
	o.counts[kind]++
}

func (o *studyRefDigestObserver) Topology(scope ta.ElliottStudyScope, partition string, recordedIndex int, asOfEnd time.Time, visiblePivots []ta.ElliottConfirmedPivot, analysis ta.ElliottTopologyAnalysis, candidateEvidence [][]ta.ElliottRuleEvidence) {
	direction := "-"
	if analysis.Direction != nil {
		direction = strconv.Itoa(int(*analysis.Direction))
	}
	o.record("topology", fmt.Sprintf("topology|%s|%s|%d|%s|%s|%d|%s|%s|%s|%s", o.scope(scope), partition, recordedIndex, asOfEnd.UTC().Format(time.RFC3339Nano), studyRefPivots(visiblePivots), int(analysis.Status), direction, studyRefCandidates(analysis), analysis.Explanation, studyRefCandidateEvidence(candidateEvidence)))
}

func (o *studyRefDigestObserver) Alternative(scope ta.ElliottStudyScope, partition string, recordedIndex int, asOfEnd time.Time, visiblePivots []ta.ElliottConfirmedPivot, outcome string, labels map[string]bool) {
	values := make([]string, 0, len(labels))
	for label := range labels {
		values = append(values, label)
	}
	sort.Strings(values)
	o.record("alternative", fmt.Sprintf("alternative|%s|%s|%d|%s|%s|%s|%s", o.scope(scope), partition, recordedIndex, asOfEnd.UTC().Format(time.RFC3339Nano), studyRefPivots(visiblePivots), outcome, strings.Join(values, ",")))
}

func (o *studyRefDigestObserver) NullTape(nullBlockLength, nullMemberIndex int, partition string, sourceOffset int, member *ta.Series) {
	bars := make([]string, member.Len())
	for i := range member.Len() {
		bars[i] = studyRefBar(member.Bar(i))
	}
	o.record("nullTape", fmt.Sprintf("nullTape|%d|%d|%s|%d|%d|%s", nullBlockLength, nullMemberIndex, partition, sourceOffset, member.Len(), strings.Join(bars, "|")))
}

func (o *studyRefDigestObserver) NullBar(scope ta.ElliottStudyScope, partition string, recordedIndex int, bar ta.Bar) {
	o.record("nullBar", fmt.Sprintf("nullBar|%s|%s|%d|%s", o.scope(scope), partition, recordedIndex, studyRefBar(bar)))
}

func studyRefValidatePartitionMetrics(t *testing.T, metrics ta.ElliottStudyPartitionMetrics) {
	t.Helper()
	counts := []int64{metrics.EvaluationCount, metrics.CompleteCount, metrics.FormingCount, metrics.AmbiguousCount,
		metrics.NoMatchCount, metrics.InvalidatedCount, metrics.InsufficientHistoryCount, metrics.EvidenceEvaluationCount,
		metrics.EvidencePassCount, metrics.EvidenceFailCount, metrics.EvidencePendingCount, metrics.EvidenceUnavailableCount,
		metrics.EvidenceNotApplicableCount, metrics.JointEvaluationCount, metrics.JointPassCount}
	for _, count := range counts {
		if count < 0 {
			t.Fatalf("分区 %s 计数不应为负：%+v", metrics.Partition, metrics)
		}
	}
	statusTotal := metrics.CompleteCount + metrics.FormingCount + metrics.AmbiguousCount + metrics.NoMatchCount +
		metrics.InvalidatedCount + metrics.InsufficientHistoryCount
	if statusTotal != metrics.EvaluationCount {
		t.Fatalf("分区 %s 状态计数之和 %d 与评估数 %d 不守恒", metrics.Partition, statusTotal, metrics.EvaluationCount)
	}
	evidenceTotal := metrics.EvidencePassCount + metrics.EvidenceFailCount + metrics.EvidencePendingCount +
		metrics.EvidenceUnavailableCount + metrics.EvidenceNotApplicableCount
	if evidenceTotal != metrics.EvidenceEvaluationCount {
		t.Fatalf("分区 %s 证据状态计数之和 %d 与证据评估数 %d 不守恒", metrics.Partition, evidenceTotal, metrics.EvidenceEvaluationCount)
	}
	if metrics.JointPassCount > metrics.JointEvaluationCount {
		t.Fatalf("分区 %s 联合通过数超过联合评估数：%+v", metrics.Partition, metrics)
	}
	for name, rate := range map[string]float64{
		"completeOccupancyRate": metrics.CompleteOccupancyRate,
		"ambiguousRate":         metrics.AmbiguousRate,
		"noMatchRate":           metrics.NoMatchRate,
		"evidencePassRate":      metrics.EvidencePassRate,
		"jointPassRate":         metrics.JointPassRate,
		"labelStabilityJaccard": metrics.LabelStabilityJaccard,
	} {
		if math.IsInf(rate, 0) || (!math.IsNaN(rate) && (rate < 0 || rate > 1)) {
			t.Fatalf("分区 %s 比率 %s=%v 越界", metrics.Partition, name, rate)
		}
	}
	if !math.IsNaN(metrics.ConfirmationLagBars) && metrics.ConfirmationLagBars < 0 {
		t.Fatalf("分区 %s 确认滞后 %v 不应为负", metrics.Partition, metrics.ConfirmationLagBars)
	}
	for _, rule := range metrics.Rules {
		ruleStatus := rule.PassCount + rule.FailCount + rule.PendingCount + rule.UnavailableCount + rule.NotApplicableCount
		if rule.EvaluationCount < 0 || rule.PassCount < 0 || rule.FailCount < 0 || rule.PendingCount < 0 ||
			rule.UnavailableCount < 0 || rule.NotApplicableCount < 0 || rule.ScoredCount < 0 {
			t.Fatalf("规则 %s 计数不应为负：%+v", rule.RuleID, rule)
		}
		if ruleStatus != rule.EvaluationCount {
			t.Fatalf("规则 %s 状态计数之和 %d 与评估数 %d 不守恒", rule.RuleID, ruleStatus, rule.EvaluationCount)
		}
		if rule.ScoredCount > rule.PassCount {
			t.Fatalf("规则 %s 评分样本 %d 超过通过数 %d", rule.RuleID, rule.ScoredCount, rule.PassCount)
		}
		if math.IsInf(rule.PassRate, 0) || (!math.IsNaN(rule.PassRate) && (rule.PassRate < 0 || rule.PassRate > 1)) {
			t.Fatalf("规则 %s 通过率 %v 越界", rule.RuleID, rule.PassRate)
		}
	}
}

func studyRefValidateMode(t *testing.T, mode ta.ElliottStudyModeReport, partitionNames []string) {
	t.Helper()
	if strings.TrimSpace(mode.Mode) == "" || strings.TrimSpace(mode.Grammar) == "" {
		t.Fatalf("模式缺少名称或语法：%+v", mode)
	}
	if len(mode.Partitions) != len(partitionNames) {
		t.Fatalf("模式 %s 分区数为 %d，预期 %d", mode.Mode, len(mode.Partitions), len(partitionNames))
	}
	for i, metrics := range mode.Partitions {
		if metrics.Partition != partitionNames[i] {
			t.Fatalf("模式 %s 分区顺序不符：%s != %s", mode.Mode, metrics.Partition, partitionNames[i])
		}
		if len(metrics.Rules) != len(mode.ActiveRuleIDs) {
			t.Fatalf("模式 %s 规则指标数为 %d，预期 %d", mode.Mode, len(metrics.Rules), len(mode.ActiveRuleIDs))
		}
		for j, rule := range metrics.Rules {
			if rule.RuleID != mode.ActiveRuleIDs[j] {
				t.Fatalf("模式 %s 规则顺序不符：%s != %s", mode.Mode, rule.RuleID, mode.ActiveRuleIDs[j])
			}
		}
		studyRefValidatePartitionMetrics(t, metrics)
	}
}

func TestElliottStudyRunnerReportProperties(t *testing.T) {
	config := studyRefConfiguration(t, 2)
	runner, err := ta.NewElliottStudyRunnerWithConfiguration(studyRefDetectorFactory(t),
		[]ta.ElliottTopologyGrammar{ta.ElliottMotive5Grammar, ta.ElliottCorrective3Grammar, ta.ElliottCycle53Grammar},
		studyRefRules(), config)
	if err != nil {
		t.Fatal(err)
	}
	report, err := runner.EvaluateNamed("BTC", studyRefSeries(t, 24), 0, 23)
	if err != nil {
		t.Fatal(err)
	}
	repeated, err := studyRefRunner(t).EvaluateNamed("BTC", studyRefSeries(t, 24), 0, 23)
	if err != nil {
		t.Fatal(err)
	}
	got := report.ToJSON()
	if got != repeated.ToJSON() || got != report.String() {
		t.Fatal("相同配置与合成行情应确定性地生成相同报告")
	}
	if !json.Valid([]byte(got)) {
		t.Fatal("报告 JSON 必须符合标准 JSON 语法")
	}
	if strings.Contains(got, "NaN") || strings.Contains(got, "Infinity") {
		t.Fatal("报告 JSON 不应输出非有限数值标记")
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(got), &raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"assetId", "protocolFingerprint", "seed", "primaryDetector", "partitions", "forbiddenCalibrationStart",
		"H1", "H2", "competingGrammars", "ablations", "robustness", "nulls", "ambiguousCandidateEvidence"} {
		if _, ok := raw[key]; !ok {
			t.Fatalf("报告 JSON 缺少顶层字段 %s", key)
		}
	}
	if report.AssetID != "BTC" || report.PrimaryDetector != config.PrimaryDetector || report.Seed != config.Seed || report.ProtocolFingerprint != config.ProtocolFingerprint {
		t.Fatalf("报告元数据未回显配置：%+v", report)
	}
	if len(report.Partitions) != 3 {
		t.Fatalf("报告分区数应为 3，实际 %d", len(report.Partitions))
	}
	partitionNames := make([]string, len(report.Partitions))
	for i, partition := range report.Partitions {
		partitionNames[i] = partition.Name
	}
	if report.H1.ID != "H1" || report.H1.Grammar != "MOTIVE_5" || report.H2.ID != "H2" || report.H2.Grammar != "CYCLE_5_3" {
		t.Fatalf("假设编号或语法不符：%+v / %+v", report.H1, report.H2)
	}
	if len(report.H1.Modes) != 1 || len(report.H2.Modes) != len(studyRefRules())+2 || len(report.Ablations) != len(report.H2.Modes) {
		t.Fatalf("消融模式数量与规则数量不守恒：H1=%d H2=%d ablations=%d", len(report.H1.Modes), len(report.H2.Modes), len(report.Ablations))
	}
	if len(report.CompetingGrammars) != len(config.CompetingModes) || len(report.Robustness.Detectors) != len(config.RobustnessDetectors) {
		t.Fatalf("竞争模式或鲁棒性检测器数量与配置不符：%d / %d", len(report.CompetingGrammars), len(report.Robustness.Detectors))
	}
	if len(report.Nulls) != len(config.NullBlockLengths)*2 {
		t.Fatalf("空报告数量与块长数量不吻合：%d", len(report.Nulls))
	}
	for _, hypothesis := range []ta.ElliottStudyHypothesisReport{report.H1, report.H2} {
		seenModes := map[string]bool{}
		for _, mode := range hypothesis.Modes {
			if seenModes[mode.Mode] {
				t.Fatalf("假设 %s 模式名称重复：%s", hypothesis.ID, mode.Mode)
			}
			seenModes[mode.Mode] = true
			studyRefValidateMode(t, mode, partitionNames)
		}
	}
	for i, mode := range report.H2.Modes {
		if report.Ablations[i].Mode != mode.Mode || !slices.Equal(report.Ablations[i].ActiveRuleIDs, mode.ActiveRuleIDs) {
			t.Fatalf("H2 模式与消融报告不一致：%+v / %+v", mode, report.Ablations[i])
		}
	}
	for _, mode := range report.CompetingGrammars {
		studyRefValidateMode(t, mode, partitionNames)
	}
	for _, detector := range report.Robustness.Detectors {
		studyRefValidateMode(t, detector.Mode, partitionNames)
	}
	for _, nullReport := range report.Nulls {
		if nullReport.BlockLength != config.NullBlockLengths[0] || nullReport.EnsembleSize != config.NullEnsembleSize || nullReport.Seed != config.Seed {
			t.Fatalf("空报告参数与配置不符：%+v", nullReport)
		}
		if len(nullReport.Partitions) != len(partitionNames) || len(nullReport.Members) != nullReport.EnsembleSize*len(partitionNames) {
			t.Fatalf("空报告分区或成员覆盖数量不符：%+v", nullReport)
		}
		for _, metrics := range nullReport.Partitions {
			studyRefValidatePartitionMetrics(t, metrics)
		}
		for i, member := range nullReport.Members {
			if member.MemberIndex != i/len(partitionNames) || member.Partition != partitionNames[i%len(partitionNames)] {
				t.Fatalf("空成员顺序不符：%+v", member)
			}
			if len(member.Partitions) != 1 {
				t.Fatalf("空成员应仅含单个作用域分区：%+v", member)
			}
			studyRefValidatePartitionMetrics(t, member.Partitions[0])
		}
		for _, mode := range nullReport.Modes {
			if len(mode.Partitions) != len(partitionNames) || len(mode.Members) != len(nullReport.Members) {
				t.Fatalf("空模式覆盖数量不符：%+v", mode)
			}
			for _, metrics := range mode.Partitions {
				studyRefValidatePartitionMetrics(t, metrics)
			}
			for _, member := range mode.Members {
				if len(member.Partitions) != 1 {
					t.Fatalf("空模式成员应仅含单个作用域分区：%+v", member)
				}
				studyRefValidatePartitionMetrics(t, member.Partitions[0])
			}
		}
	}
}

func TestElliottStudyObserverProperties(t *testing.T) {
	runner := studyRefRunner(t)
	series := studyRefSeries(t, 24)
	baseline, err := runner.EvaluateNamed("BTC", series, 0, 23)
	if err != nil {
		t.Fatal(err)
	}
	real := newStudyRefDigestObserver()
	observed, err := runner.EvaluateWithObserver("BTC", series, 0, 23, real)
	if err != nil {
		t.Fatal(err)
	}
	if observed.ToJSON() != baseline.ToJSON() {
		t.Fatal("观察者不应改变研究报告")
	}
	repeat := newStudyRefDigestObserver()
	if _, err := studyRefRunner(t).EvaluateWithObserver("BTC", studyRefSeries(t, 24), 0, 23, repeat); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"alternative", "nullBar", "nullTape", "topology"} {
		if real.counts[kind] != repeat.counts[kind] {
			t.Fatalf("观察者 %s 计数不确定：%d != %d", kind, real.counts[kind], repeat.counts[kind])
		}
		if hex.EncodeToString(real.digests[kind].Sum(nil)) != hex.EncodeToString(repeat.digests[kind].Sum(nil)) {
			t.Fatalf("观察者 %s 摘要不确定", kind)
		}
	}
	if real.counts["topology"] <= 0 || real.counts["alternative"] <= 0 {
		t.Fatalf("完整评估应收到拓扑与替代观测，实际=%v", real.counts)
	}
	if real.counts["nullTape"] != 0 || real.counts["nullBar"] != 0 {
		t.Fatalf("完整评估不应触发空集合重放观测，实际=%v", real.counts)
	}
	for kind, count := range real.counts {
		if count%int64(series.Len()) != 0 {
			t.Fatalf("完整评估 %s 观测数 %d 应为评估 K 线数 %d 的整数倍", kind, count, series.Len())
		}
	}
	restricted := newStudyRefDigestObserver()
	if _, err := runner.EvaluateWithObserver("BTC", series, 6, 11, restricted); err != nil {
		t.Fatal(err)
	}
	for kind, count := range real.counts {
		expected := count * 6 / int64(series.Len())
		if restricted.counts[kind] != expected {
			t.Fatalf("限定范围 %s 观测数应随 K 线数量线性缩放：%d != %d", kind, restricted.counts[kind], expected)
		}
	}

	replay := newStudyRefDigestObserver()
	if _, err := runner.ReplayNullMember(series, 0, 23, 2, 0, replay); err != nil {
		t.Fatal(err)
	}
	replayAgain := newStudyRefDigestObserver()
	if _, err := studyRefRunner(t).ReplayNullMember(studyRefSeries(t, 24), 0, 23, 2, 0, replayAgain); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"alternative", "nullBar", "nullTape", "topology"} {
		if replay.counts[kind] != replayAgain.counts[kind] {
			t.Fatalf("空成员重放 %s 计数不确定：%d != %d", kind, replay.counts[kind], replayAgain.counts[kind])
		}
		if hex.EncodeToString(replay.digests[kind].Sum(nil)) != hex.EncodeToString(replayAgain.digests[kind].Sum(nil)) {
			t.Fatalf("空成员重放 %s 摘要不确定", kind)
		}
	}
	if replay.counts["nullTape"] != int64(len(baseline.Partitions)) {
		t.Fatalf("空成员重放应在每个有数据分区通知一次磁带：%d != %d", replay.counts["nullTape"], len(baseline.Partitions))
	}
	if replay.counts["nullBar"] == 0 || replay.counts["nullBar"] != replay.counts["topology"] {
		t.Fatalf("空成员重放时每条拓扑观测应伴随一条 K 线观测，实际=%v", replay.counts)
	}
	if replay.counts["alternative"] != 0 {
		t.Fatalf("空成员重放不应产生竞争语法替代观测，实际=%v", replay.counts)
	}
	memberOne := newStudyRefDigestObserver()
	if _, err := runner.ReplayNullMember(series, 0, 23, 2, 1, memberOne); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"alternative", "nullBar", "nullTape", "topology"} {
		if memberOne.counts[kind] != replay.counts[kind] {
			t.Fatalf("不同空成员 %s 观测数应一致：%d != %d", kind, memberOne.counts[kind], replay.counts[kind])
		}
	}
}

func TestElliottStudyNullMemberReplayMatchesEnsemble(t *testing.T) {
	runner := studyRefRunner(t)
	series := studyRefSeries(t, 24)
	report, err := runner.EvaluateNamed("BTC", series, 0, 23)
	if err != nil {
		t.Fatal(err)
	}
	for memberIndex := range 2 {
		replays, err := runner.ReplayNullMember(series, 0, 23, 2, memberIndex, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(replays) != 2+len(report.Ablations) {
			t.Fatalf("成员 %d 重放条目为 %d，预期 %d", memberIndex, len(replays), 2+len(report.Ablations))
		}
		for _, replay := range replays {
			var expected []ta.ElliottStudyNullMemberMetrics
			for _, nullReport := range report.Nulls {
				if nullReport.Grammar != replay.Grammar || nullReport.BlockLength != 2 {
					continue
				}
				pool := nullReport.Members
				if replay.Mode != "" {
					for _, mode := range nullReport.Modes {
						if mode.Mode == replay.Mode {
							pool = mode.Members
							break
						}
					}
				}
				for _, item := range pool {
					if item.MemberIndex == memberIndex {
						expected = append(expected, item)
					}
				}
			}
			if fmt.Sprintf("%#v", replay.Partitions) != fmt.Sprintf("%#v", expected) {
				t.Fatalf("重放 %s/%s 成员 %d 与完整集合不符：\n实际=%+v\n预期=%+v", replay.Grammar, replay.Mode, memberIndex, replay.Partitions, expected)
			}
		}
	}
	if _, err := runner.ReplayNullMember(series, 0, 23, 3, 0, nil); err == nil {
		t.Fatal("未配置块长应被拒绝")
	}
	if _, err := runner.ReplayNullMember(series, 0, 23, 2, 2, nil); err == nil {
		t.Fatal("越界成员索引应被拒绝")
	}
}

func studyRefAlternatingPivots(prices ...float64) []ta.ElliottConfirmedPivot {
	pivots := make([]ta.ElliottConfirmedPivot, len(prices))
	for i, price := range prices {
		pivotType := ta.PivotLow
		if i%2 == 1 {
			pivotType = ta.PivotHigh
		}
		pivots[i] = ta.ElliottConfirmedPivot{PivotIndex: i, ConfirmationIndex: i + 1, Price: num.Double(price), Type: pivotType}
	}
	return pivots
}

func TestElliottAlternativeGrammarAndRuleAblation(t *testing.T) {
	if _, err := ta.NewElliottAlternativeGrammar("7+3"); err == nil {
		t.Fatal("未知替代语法应被拒绝")
	}
	fivePlusFive, _ := ta.NewElliottAlternativeGrammar("5+5")
	if matches := fivePlusFive.Matches(studyRefAlternatingPivots(10, 12, 11, 14, 12, 13, 11, 15, 13, 16, 14)); len(matches) != 0 {
		t.Fatalf("后期延伸不应匹配 5+5：%v", matches)
	}
	if partial := fivePlusFive.PartialMatches(studyRefAlternatingPivots(10, 12, 11, 14, 12, 13)); len(partial) != 0 {
		t.Fatalf("不可能的 5+5 前缀不应形成：%v", partial)
	}
	threePlusThree, _ := ta.NewElliottAlternativeGrammar("3+3")
	matches := threePlusThree.Matches(studyRefAlternatingPivots(0, 10, 5, 20, 8, 15, 10, 18, 12, 25, 14, 22, 16))
	if !slices.Contains(matches, "0-6") || !slices.Contains(matches, "6-12") {
		t.Fatalf("3+3 精确视野匹配缺失：%v", matches)
	}
	partial := threePlusThree.PartialMatches(studyRefAlternatingPivots(0, 10, 5, 20, 8, 20))
	if len(partial) != 1 || !partial["BULLISH:0-5"] {
		t.Fatalf("3+3 部分匹配为 %v，预期仅 BULLISH:0-5", partial)
	}
	bearish := studyRefAlternatingPivots(14, 12, 13, 10, 12, 8, 11, 9, 10, 8.5, 9)
	bearish[0].Type = ta.PivotLow
	if len(fivePlusFive.Matches(bearish)) != 0 {
		t.Fatal("错误起点枢轴类型不应匹配")
	}

	rules := []ta.ElliottRelationshipRule{studyRefRule{"a", func() ta.ElliottRuleEvidence { return ta.ElliottRuleEvidencePass("a", nil, "a") }}, studyRefRule{"b", func() ta.ElliottRuleEvidence { return ta.ElliottRuleEvidencePass("b", nil, "b") }}}
	modes, err := ta.ElliottRuleAblationModesForRules(rules, "all-rules")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, mode := range modes {
		names = append(names, mode.Name)
	}
	if !slices.Equal(names, []string{"topology-only", "+a", "+b", "all-rules"}) {
		t.Fatalf("消融模式顺序为 %v", names)
	}
	if !slices.Equal(modes[1].RuleIDs(), []string{"a"}) || !slices.Equal(modes[3].RuleIDs(), []string{"a", "b"}) {
		t.Fatal("消融模式规则隔离错误")
	}
	if _, err := ta.ElliottRuleAblationFrozenModes(rules); err == nil {
		t.Fatal("缺少冻结规则时应报错")
	}
	if !slices.Equal(ta.ElliottRuleAblationFrozenModeNames(), []string{"topology-only", "+wave2-origin", "+wave3-not-shortest", "+wave4-nonoverlap", "+wave5-divergence", "classical-all"}) {
		t.Fatal("冻结消融标签不符")
	}
	specs, err := ta.DefaultElliottDetectorSpecs()
	if err != nil {
		t.Fatal(err)
	}
	names = names[:0]
	for _, spec := range specs {
		names = append(names, spec.Name)
	}
	if !slices.Equal(names, []string{"fractal-w3", "fractal-w5", "prominence-default", "slope-change-w5"}) {
		t.Fatalf("默认鲁棒性检测器为 %v", names)
	}
}

func studyRefSeriesWithCloses(t *testing.T, closes []num.Num) *ta.Series {
	t.Helper()
	start := time.Date(2018, 1, 1, 0, 0, 0, 0, time.UTC)
	bars := make([]ta.Bar, len(closes))
	for i, closePrice := range closes {
		finite := finiteTestNum(closePrice)
		high, low := closePrice, closePrice
		if finite {
			high = closePrice.Add(parse(t, "1.0"))
			low = closePrice.Sub(parse(t, "1.0"))
		}
		bars[i] = ta.Bar{
			Period: 24 * time.Hour, End: start.AddDate(0, 0, i+1), Open: closePrice, High: high, Low: low,
			Close: closePrice, Volume: parse(t, "1"), Amount: closePrice, Trades: 1,
		}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func studyRefAlternatingChangeSeries(t *testing.T, count int) *ta.Series {
	t.Helper()
	closes := make([]num.Num, count)
	for i := range closes {
		value := 100.0
		if i%2 == 1 {
			value = 101.0
		}
		closes[i] = parse(t, studyRefDoubleText(value))
	}
	return studyRefSeriesWithCloses(t, closes)
}

func studyRefRunnerWithPartitions(t *testing.T, partitions ta.ElliottStudyPartitions, ensembleSize int) *ta.ElliottStudyRunner {
	t.Helper()
	config, err := ta.NewElliottStudyConfiguration(partitions, "fixture", 5252026, []int{2}, ensembleSize, []ta.ElliottDetectorSpec{}, "synthetic-primary", []string{})
	if err != nil {
		t.Fatal(err)
	}
	runner, err := ta.NewElliottStudyRunnerWithConfiguration(studyRefDetectorFactory(t), []ta.ElliottTopologyGrammar{ta.ElliottMotive5Grammar, ta.ElliottCycle53Grammar}, studyRefRules(), config)
	if err != nil {
		t.Fatal(err)
	}
	return runner
}

func TestElliottStudyRunnerCausalityAndValidation(t *testing.T) {
	runner := studyRefRunner(t)
	first, err := runner.EvaluateNamed("BTC", studyRefSeries(t, 24), 0, 23)
	if err != nil {
		t.Fatal(err)
	}
	second, err := runner.EvaluateNamed("BTC", studyRefSeries(t, 24), 0, 23)
	if err != nil || first.ToJSON() != second.ToJSON() {
		t.Fatal("同种子重复评估应得到完全一致的报告")
	}
	prefix, err := runner.EvaluateNamed("BTC", studyRefSeries(t, 24), 0, 19)
	if err != nil {
		t.Fatal(err)
	}
	appended, err := runner.EvaluateNamed("BTC", studyRefSeries(t, 40), 0, 19)
	if err != nil || prefix.ToJSON() != appended.ToJSON() {
		t.Fatal("追加未来 K 线不应改变已请求前缀的报告")
	}
	if ta.DefaultElliottStudyConfiguration().ProtocolFingerprint != "in-kernel-default-unpinned" {
		t.Fatal("默认协议指纹不应伪装为内容哈希")
	}
	if _, err := runner.EvaluateNamed(" ", studyRefSeries(t, 24), 0, 23); err == nil {
		t.Fatal("空白资产标识应被拒绝")
	}
	if _, err := runner.EvaluateNamed("BTC", studyRefSeries(t, 24), 3, 2); err == nil {
		t.Fatal("反向评估范围应被拒绝")
	}
	empty, _ := ta.NewSeries([]ta.Bar{})
	if _, err := runner.EvaluateNamed("BTC", empty, 0, 0); err == nil {
		t.Fatal("空行情应被拒绝")
	}
	if _, err := ta.NewElliottStudyConfiguration(studyRefConfiguration(t, 2).Partitions, "x", 1, []int{2, 2}, 1, []ta.ElliottDetectorSpec{}, "p", nil); err == nil {
		t.Fatal("重复空块长度应被拒绝")
	}
	duplicateDetector := studyRefDetectorFactory(t)
	if _, err := ta.NewElliottStudyConfiguration(studyRefConfiguration(t, 2).Partitions, "x", 1, []int{2}, 1, []ta.ElliottDetectorSpec{{Name: "d", Factory: duplicateDetector}, {Name: "d", Factory: duplicateDetector}}, "p", nil); err == nil {
		t.Fatal("重复鲁棒性检测器名应被拒绝")
	}
	if _, err := ta.NewElliottStudyConfiguration(studyRefConfiguration(t, 2).Partitions, "x", 1, []int{2}, 1, nil, "p", []string{"undeclared-mode"}); err == nil {
		t.Fatal("未知竞争模式应被拒绝")
	}
	if _, err := ta.NewElliottStudyConfiguration(studyRefConfiguration(t, 2).Partitions, "x", 1, []int{2}, 1, nil, "p", []string{"3+3", "3+3"}); err == nil {
		t.Fatal("重复竞争模式应被拒绝")
	}
	grammars := []ta.ElliottTopologyGrammar{ta.ElliottMotive5Grammar, ta.ElliottCycle53Grammar}
	if _, err := ta.NewElliottStudyRunner(studyRefDetectorFactory(t), []ta.ElliottTopologyGrammar{ta.ElliottCorrective3Grammar}, studyRefRules()); err == nil {
		t.Fatal("缺少声明的 H1 语法应被拒绝")
	}
	if _, err := ta.NewElliottStudyRunner(studyRefDetectorFactory(t), []ta.ElliottTopologyGrammar{ta.ElliottMotive5Grammar}, studyRefRules()); err == nil {
		t.Fatal("缺少声明的 H2 语法应被拒绝")
	}
	if _, err := ta.NewElliottStudyRunner(studyRefDetectorFactory(t), []ta.ElliottTopologyGrammar{ta.ElliottMotive5Grammar, ta.ElliottCycle53Grammar, ta.ElliottMotive5Grammar}, studyRefRules()); err == nil {
		t.Fatal("重复语法应被拒绝")
	}
	blankRule := studyRefRule{" ", func() ta.ElliottRuleEvidence { return ta.ElliottRuleEvidencePass(" ", nil, "x") }}
	if _, err := ta.NewElliottStudyRunner(studyRefDetectorFactory(t), grammars, []ta.ElliottRelationshipRule{blankRule}); err == nil {
		t.Fatal("空白规则编号应被拒绝")
	}
	r1 := studyRefRule{"dup", func() ta.ElliottRuleEvidence { return ta.ElliottRuleEvidencePass("dup", nil, "x") }}
	if _, err := ta.NewElliottStudyRunner(studyRefDetectorFactory(t), grammars, []ta.ElliottRelationshipRule{r1, r1}); err == nil {
		t.Fatal("重复规则编号应被拒绝")
	}
	mismatch := studyRefRule{"foo", func() ta.ElliottRuleEvidence {
		return ta.ElliottRuleEvidencePass("bar", []string{"synthetic"}, "mislabeled")
	}}
	mismatchRunner, err := ta.NewElliottStudyRunner(studyRefDetectorFactory(t), grammars, []ta.ElliottRelationshipRule{mismatch})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mismatchRunner.EvaluateNamed("BTC", studyRefSeries(t, 24), 0, 23); err == nil {
		t.Fatal("规则证据编号不匹配应中止评估")
	}
	invalidPartitions, err := ta.NewElliottStudyPartitions([]ta.ElliottStudyPartition{{
		Name: "calibration", Start: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC),
	}}, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	invalidRunner := studyRefRunnerWithPartitions(t, invalidPartitions, 1)
	if _, err := invalidRunner.EvaluateNamed("BTC", studyRefSeries(t, 20), 0, 19); err == nil {
		t.Fatal("校准配置触及禁止日期应报错")
	}
}

func TestElliottStudyRunnerBaselinesAndRanges(t *testing.T) {
	runner := studyRefRunner(t)
	alternating, err := runner.EvaluateNamed("BTC", studyRefAlternatingChangeSeries(t, 24), 0, 23)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range alternating.CompetingGrammars {
		if mode.Mode == "competing-change-point-baseline" && mode.Partitions[0].LabelStabilityJaccard >= 0.1 {
			t.Fatalf("交替变化点稳定性为 %v，预期小于 0.1", mode.Partitions[0].LabelStabilityJaccard)
		}
	}
	for _, nonFinite := range []num.Num{num.ExtendedDouble(math.Inf(1)), num.NaN()} {
		closes := []num.Num{parse(t, "1"), parse(t, "2"), parse(t, "1"), parse(t, "2"), parse(t, "1"), parse(t, "1"), nonFinite, parse(t, "1")}
		if _, err := runner.EvaluateNamed("BTC", studyRefSeriesWithCloses(t, closes), 0, 7); err == nil || !strings.Contains(err.Error(), "有限") {
			t.Fatalf("非有限收盘价应终止变化点分类：%v", err)
		}
	}

	runnerSingle, err := ta.NewElliottStudyRunnerWithConfiguration(studyRefDetectorFactory(t),
		[]ta.ElliottTopologyGrammar{ta.ElliottMotive5Grammar, ta.ElliottCorrective3Grammar, ta.ElliottCycle53Grammar}, studyRefRules(), studyRefConfiguration(t, 1))
	if err != nil {
		t.Fatal(err)
	}
	restricted, err := runnerSingle.EvaluateNamed("BTC", studyRefSeries(t, 24), 6, 11)
	if err != nil {
		t.Fatal(err)
	}
	for _, nullReport := range restricted.Nulls {
		if nullReport.Grammar == "MOTIVE_5" && nullReport.BlockLength == 2 {
			var evaluations int64
			for _, metric := range nullReport.Partitions {
				evaluations += metric.EvaluationCount
			}
			if evaluations != 6 {
				t.Fatalf("限定 6..11 范围的空基线评估数为 %d", evaluations)
			}
		}
	}
	preceding, err := runner.EvaluateNamed("BTC", studyRefSeries(t, 24), -4, -1)
	if err != nil {
		t.Fatal(err)
	}
	for _, nullReport := range preceding.Nulls {
		for _, metric := range nullReport.Partitions {
			if metric.EvaluationCount != 0 {
				t.Fatal("评估窗口位于行情之前时，空分区应保持为空")
			}
		}
	}

	singlePartitions, err := ta.NewElliottStudyPartitions([]ta.ElliottStudyPartition{
		{Name: "calibration", Start: time.Date(2018, 1, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2018, 1, 1, 0, 0, 0, 0, time.UTC)},
		{Name: "validation", Start: time.Date(2018, 1, 2, 0, 0, 0, 0, time.UTC), End: time.Date(2018, 1, 12, 0, 0, 0, 0, time.UTC)},
		{Name: "holdout", Start: time.Date(2018, 2, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2018, 2, 28, 0, 0, 0, 0, time.UTC)},
	}, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	singleRunner := studyRefRunnerWithPartitions(t, singlePartitions, 2)
	singleReport, err := singleRunner.EvaluateNamed("BTC", studyRefSeries(t, 24), 0, 23)
	if err != nil {
		t.Fatal(err)
	}
	realCalibration := singleReport.H1.Modes[0].Partitions[0]
	if realCalibration.EvaluationCount != 1 || realCalibration.InsufficientHistoryCount != 1 {
		t.Fatalf("单根校准分区真实评估为 %+v", realCalibration)
	}
	for _, nullReport := range singleReport.Nulls {
		calibration := nullReport.Partitions[0]
		if calibration.EvaluationCount != 2 || calibration.InsufficientHistoryCount != 2 {
			t.Fatalf("单根校准分区空成员评估为 %+v", calibration)
		}
		if nullReport.Partitions[1].EvaluationCount == 0 || nullReport.Partitions[2].EvaluationCount != 0 {
			t.Fatalf("空成员分区计数不符：%+v", nullReport.Partitions)
		}
		if !math.IsNaN(calibration.LabelStabilityJaccard) {
			t.Fatal("单观测空成员不应产生跨成员稳定性")
		}
		if nullReport.Grammar == "CYCLE_5_3" {
			for _, mode := range nullReport.Modes {
				count := 0
				for _, member := range mode.Members {
					if member.Partition == "calibration" {
						count++
						if member.Partitions[0].EvaluationCount != 1 || member.Partitions[0].InsufficientHistoryCount != 1 {
							t.Fatalf("单根校准空模式成员指标不符：%+v", member)
						}
					}
				}
				if count != 2 {
					t.Fatalf("单根校准空模式应有 2 个成员，实际 %d", count)
				}
			}
		}
	}
}

func TestElliottFrozenStudyRunner(t *testing.T) {
	runner, err := ta.NewElliottFrozenPreregisteredStudyRunner(studyRefDetectorFactory(t), func(series *ta.Series) ta.Indicator {
		return series.Close()
	}, studyRefConfiguration(t, 1), ta.ElliottRuleAblationFrozenModeNames())
	if err != nil {
		t.Fatal(err)
	}
	report, err := runner.EvaluateNamed("BTC", studyRefSeries(t, 24), 0, 23)
	if err != nil {
		t.Fatal(err)
	}
	var modeNames []string
	for _, mode := range report.H2.Modes {
		modeNames = append(modeNames, mode.Mode)
	}
	if !slices.Equal(modeNames, ta.ElliottRuleAblationFrozenModeNames()) {
		t.Fatalf("冻结 H2 模式为 %v", modeNames)
	}
	if _, err := ta.NewElliottFrozenPreregisteredStudyRunner(studyRefDetectorFactory(t), func(series *ta.Series) ta.Indicator { return series.Close() }, studyRefConfiguration(t, 1), []string{"topology-only"}); err == nil {
		t.Fatal("错误声明集合应被冻结运行器拒绝")
	}
}

func TestElliottStudyReportValidationAndWrite(t *testing.T) {
	runner := studyRefRunner(t)
	report, err := runner.EvaluateNamed("BTC", studyRefSeries(t, 24), 0, 23)
	if err != nil {
		t.Fatal(err)
	}
	path := t.TempDir() + "/nested/report.json"
	if err := report.Write(path); err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(path)
	if err != nil || string(written) != report.ToJSON() {
		t.Fatal("写入文件内容应与 ToJSON 一致")
	}
	if _, err := ta.NewElliottStudyRuleMetrics(ta.ElliottStudyRuleMetrics{RuleID: "r", EvaluationCount: 1, PassCount: 2, PassRate: 2}); err == nil {
		t.Fatal("规则计数和不一致应被拒绝")
	}
	if _, err := ta.NewElliottStudyRuleMetrics(ta.ElliottStudyRuleMetrics{RuleID: "r", EvaluationCount: 2, PassCount: 1, PassRate: 1, ScoredCount: 1, ScoreMean: math.NaN(), ScoreMin: math.NaN(), ScoreMax: math.NaN()}); err == nil {
		t.Fatal("已评分规则缺少有限统计应被拒绝")
	}
	invalidRate := ta.ElliottStudyPartitionMetrics{Partition: "p", FromIndex: -1, ToIndex: -1, EvaluationCount: 0, CompleteOccupancyRate: 0.5}
	if _, err := ta.NewElliottStudyPartitionMetrics(invalidRate); err == nil {
		t.Fatal("空分区的派生比率错误应被拒绝")
	}
	invalidLag := ta.ElliottStudyPartitionMetrics{Partition: "p", FromIndex: -1, ToIndex: -1, CompleteOccupancyRate: math.NaN(), AmbiguousRate: math.NaN(), NoMatchRate: math.NaN(), EvidencePassRate: math.NaN(), JointPassRate: math.NaN(), ConfirmationLagBars: -1, LabelStabilityJaccard: math.NaN()}
	if _, err := ta.NewElliottStudyPartitionMetrics(invalidLag); err == nil {
		t.Fatal("负确认滞后应被拒绝")
	}
	if _, err := ta.NewElliottStudyNullMemberMetrics(0, "a", []ta.ElliottStudyPartitionMetrics{{Partition: "b"}}); err == nil {
		t.Fatal("空成员作用域分区不一致应被拒绝")
	}
	partitions := report.Nulls[0].Partitions
	if _, err := ta.NewElliottStudyNullReport("MOTIVE_5", 2, 2, 1, partitions, report.Nulls[0].Members[:1], nil); err == nil {
		t.Fatal("空报告成员覆盖不完整应被拒绝")
	}
	if _, err := ta.NewElliottStudyPartitionSpec("p", time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC), time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("倒置报告分区应被拒绝")
	}
	if _, err := ta.NewElliottStudyHypothesisReport("", "MOTIVE_5", nil); err == nil {
		t.Fatal("空白假设编号应被拒绝")
	}
}
