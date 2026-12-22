package ta

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/biuware/ta4go/num"
)

// ElliottStudyPartitionSpec 是锁定分区的报告回显。
type ElliottStudyPartitionSpec struct {
	Name       string
	Start, End time.Time
}

func NewElliottStudyPartitionSpec(name string, start, end time.Time) (ElliottStudyPartitionSpec, error) {
	if strings.TrimSpace(name) == "" {
		return ElliottStudyPartitionSpec{}, errors.New("报告分区名称不能为空")
	}
	if start.IsZero() || end.IsZero() {
		return ElliottStudyPartitionSpec{}, errors.New("报告分区日期不能为空")
	}
	start, end = elliottCivilDate(start), elliottCivilDate(end)
	if start.After(end) {
		return ElliottStudyPartitionSpec{}, errors.New("报告分区起始日期不能晚于结束日期")
	}
	return ElliottStudyPartitionSpec{Name: name, Start: start, End: end}, nil
}

// ElliottStudyHypothesisReport 是一个预注册假设的不可变报告。
type ElliottStudyHypothesisReport struct {
	ID      string
	Grammar string
	Modes   []ElliottStudyModeReport
}

func NewElliottStudyHypothesisReport(id, grammar string, modes []ElliottStudyModeReport) (ElliottStudyHypothesisReport, error) {
	if strings.TrimSpace(id) == "" || strings.TrimSpace(grammar) == "" {
		return ElliottStudyHypothesisReport{}, errors.New("假设编号与语法不能为空")
	}
	return ElliottStudyHypothesisReport{ID: id, Grammar: grammar, Modes: slices.Clone(modes)}, nil
}

// TopologyOnly 返回假设中的仅拓扑模式。
func (h ElliottStudyHypothesisReport) TopologyOnly() (ElliottStudyModeReport, bool) {
	for _, mode := range h.Modes {
		if mode.Mode == "topology-only" {
			return mode, true
		}
	}
	return ElliottStudyModeReport{}, false
}

// ElliottStudyModeReport 是一种研究模式的不可变报告。
type ElliottStudyModeReport struct {
	Mode          string
	Grammar       string
	ActiveRuleIDs []string
	Partitions    []ElliottStudyPartitionMetrics
}

func NewElliottStudyModeReport(mode, grammar string, activeRuleIDs []string, partitions []ElliottStudyPartitionMetrics) (ElliottStudyModeReport, error) {
	if strings.TrimSpace(mode) == "" || strings.TrimSpace(grammar) == "" {
		return ElliottStudyModeReport{}, errors.New("报告模式与语法不能为空")
	}
	return ElliottStudyModeReport{Mode: mode, Grammar: grammar, ActiveRuleIDs: slices.Clone(activeRuleIDs), Partitions: slices.Clone(partitions)}, nil
}

// ElliottStudyAmbiguousCandidateEvidence 保存歧义候选的逐规则证据。
type ElliottStudyAmbiguousCandidateEvidence struct {
	ObservationIndex int
	Candidate        ElliottTopologyCandidate
	RuleEvidence     []ElliottRuleEvidence
}

func NewElliottStudyAmbiguousCandidateEvidence(observationIndex int, candidate ElliottTopologyCandidate, evidence []ElliottRuleEvidence) (ElliottStudyAmbiguousCandidateEvidence, error) {
	if err := ValidateElliottTopologyPivots(candidate.Grammar, candidate.Pivots); err != nil {
		return ElliottStudyAmbiguousCandidateEvidence{}, err
	}
	return ElliottStudyAmbiguousCandidateEvidence{observationIndex, candidate, slices.Clone(evidence)}, nil
}

// ElliottStudyPartitionMetrics 是仅适用于一个协议分区的不可变指标。
type ElliottStudyPartitionMetrics struct {
	Partition                  string
	FromIndex                  int
	ToIndex                    int
	EvaluationCount            int64
	CompleteCount              int64
	FormingCount               int64
	AmbiguousCount             int64
	NoMatchCount               int64
	InvalidatedCount           int64
	InsufficientHistoryCount   int64
	CompleteOccupancyRate      float64
	AmbiguousRate              float64
	NoMatchRate                float64
	ConfirmationLagBars        float64
	LabelStabilityJaccard      float64
	EvidenceEvaluationCount    int64
	EvidencePassCount          int64
	EvidenceFailCount          int64
	EvidencePendingCount       int64
	EvidenceUnavailableCount   int64
	EvidenceNotApplicableCount int64
	EvidencePassRate           float64
	JointEvaluationCount       int64
	JointPassCount             int64
	JointPassRate              float64
	Rules                      []ElliottStudyRuleMetrics
}

func elliottReportRate(numerator, denominator int64) float64 {
	if denominator == 0 {
		return math.NaN()
	}
	return float64(numerator) / float64(denominator)
}

func elliottSameDouble(actual, expected float64) bool {
	if math.IsNaN(actual) && math.IsNaN(expected) {
		return true
	}
	return math.Float64bits(actual) == math.Float64bits(expected)
}

func elliottRequireReportRate(name string, actual float64, numerator, denominator int64) error {
	if !elliottSameDouble(actual, elliottReportRate(numerator, denominator)) {
		return fmt.Errorf("%s 必须等于其派生比率", name)
	}
	return nil
}

func elliottRequireNonNegative(values ...int64) error {
	for _, value := range values {
		if value < 0 {
			return errors.New("指标计数不能为负")
		}
	}
	return nil
}

func NewElliottStudyPartitionMetrics(metrics ElliottStudyPartitionMetrics) (ElliottStudyPartitionMetrics, error) {
	if strings.TrimSpace(metrics.Partition) == "" {
		return ElliottStudyPartitionMetrics{}, errors.New("指标分区不能为空")
	}
	if metrics.FromIndex > metrics.ToIndex && metrics.EvaluationCount > 0 {
		return ElliottStudyPartitionMetrics{}, errors.New("起始索引不能晚于结束索引")
	}
	if err := elliottRequireNonNegative(metrics.EvaluationCount, metrics.CompleteCount, metrics.FormingCount,
		metrics.AmbiguousCount, metrics.NoMatchCount, metrics.InvalidatedCount, metrics.InsufficientHistoryCount,
		metrics.EvidenceEvaluationCount, metrics.EvidencePassCount, metrics.EvidenceFailCount,
		metrics.EvidencePendingCount, metrics.EvidenceUnavailableCount, metrics.EvidenceNotApplicableCount,
		metrics.JointEvaluationCount, metrics.JointPassCount); err != nil {
		return ElliottStudyPartitionMetrics{}, err
	}
	statusTotal := metrics.CompleteCount + metrics.FormingCount + metrics.AmbiguousCount + metrics.NoMatchCount + metrics.InvalidatedCount + metrics.InsufficientHistoryCount
	if statusTotal != metrics.EvaluationCount {
		return ElliottStudyPartitionMetrics{}, errors.New("分区状态计数必须等于评估次数")
	}
	evidenceStatusTotal := metrics.EvidencePassCount + metrics.EvidenceFailCount + metrics.EvidencePendingCount + metrics.EvidenceUnavailableCount + metrics.EvidenceNotApplicableCount
	if evidenceStatusTotal != metrics.EvidenceEvaluationCount {
		return ElliottStudyPartitionMetrics{}, errors.New("证据状态计数必须等于证据评估次数")
	}
	if metrics.JointPassCount > metrics.JointEvaluationCount || metrics.JointEvaluationCount > metrics.CompleteCount {
		return ElliottStudyPartitionMetrics{}, errors.New("联合计数必须受完整计数约束")
	}
	metrics.Rules = slices.Clone(metrics.Rules)
	var ruleTotal int64
	for _, rule := range metrics.Rules {
		ruleTotal += rule.EvaluationCount
	}
	if ruleTotal != metrics.EvidenceEvaluationCount {
		return ElliottStudyPartitionMetrics{}, errors.New("规则计数必须等于证据评估次数")
	}
	if err := elliottRequireReportRate("completeOccupancyRate", metrics.CompleteOccupancyRate, metrics.CompleteCount, metrics.EvaluationCount); err != nil {
		return ElliottStudyPartitionMetrics{}, err
	}
	if err := elliottRequireReportRate("ambiguousRate", metrics.AmbiguousRate, metrics.AmbiguousCount, metrics.EvaluationCount); err != nil {
		return ElliottStudyPartitionMetrics{}, err
	}
	if err := elliottRequireReportRate("noMatchRate", metrics.NoMatchRate, metrics.NoMatchCount, metrics.EvaluationCount); err != nil {
		return ElliottStudyPartitionMetrics{}, err
	}
	if err := elliottRequireReportRate("evidencePassRate", metrics.EvidencePassRate, metrics.EvidencePassCount, metrics.EvidenceEvaluationCount); err != nil {
		return ElliottStudyPartitionMetrics{}, err
	}
	if err := elliottRequireReportRate("jointPassRate", metrics.JointPassRate, metrics.JointPassCount, metrics.JointEvaluationCount); err != nil {
		return ElliottStudyPartitionMetrics{}, err
	}
	if !math.IsNaN(metrics.ConfirmationLagBars) && (math.IsInf(metrics.ConfirmationLagBars, 0) || metrics.ConfirmationLagBars < 0) {
		return ElliottStudyPartitionMetrics{}, errors.New("confirmationLagBars 必须有限且非负")
	}
	if !math.IsNaN(metrics.LabelStabilityJaccard) && (math.IsInf(metrics.LabelStabilityJaccard, 0) || metrics.LabelStabilityJaccard < 0 || metrics.LabelStabilityJaccard > 1) {
		return ElliottStudyPartitionMetrics{}, errors.New("labelStabilityJaccard 必须位于 [0,1] 或未定义")
	}
	return metrics, nil
}

// ElliottStudyRuleMetrics 是某分区中单条关系规则的不可变计数。
type ElliottStudyRuleMetrics struct {
	RuleID             string
	EvaluationCount    int64
	PassCount          int64
	FailCount          int64
	PendingCount       int64
	UnavailableCount   int64
	NotApplicableCount int64
	PassRate           float64
	ScoredCount        int64
	ScoreMean          float64
	ScoreMin           float64
	ScoreMax           float64
}

func NewElliottStudyRuleMetrics(metrics ElliottStudyRuleMetrics) (ElliottStudyRuleMetrics, error) {
	if strings.TrimSpace(metrics.RuleID) == "" {
		return ElliottStudyRuleMetrics{}, errors.New("规则指标编号不能为空")
	}
	if err := elliottRequireNonNegative(metrics.EvaluationCount, metrics.PassCount, metrics.FailCount,
		metrics.PendingCount, metrics.UnavailableCount, metrics.NotApplicableCount, metrics.ScoredCount); err != nil {
		return ElliottStudyRuleMetrics{}, err
	}
	statusTotal := metrics.PassCount + metrics.FailCount + metrics.PendingCount + metrics.UnavailableCount + metrics.NotApplicableCount
	if statusTotal != metrics.EvaluationCount {
		return ElliottStudyRuleMetrics{}, errors.New("规则状态计数必须等于评估次数")
	}
	if metrics.ScoredCount > metrics.PassCount {
		return ElliottStudyRuleMetrics{}, errors.New("scoredCount 不能超过 passCount")
	}
	if err := elliottRequireReportRate("passRate", metrics.PassRate, metrics.PassCount, metrics.EvaluationCount); err != nil {
		return ElliottStudyRuleMetrics{}, err
	}
	if metrics.ScoredCount == 0 {
		if !math.IsNaN(metrics.ScoreMean) || !math.IsNaN(metrics.ScoreMin) || !math.IsNaN(metrics.ScoreMax) {
			return ElliottStudyRuleMetrics{}, errors.New("未评分规则指标必须未定义")
		}
	} else if math.IsNaN(metrics.ScoreMean) || math.IsInf(metrics.ScoreMean, 0) || math.IsNaN(metrics.ScoreMin) || math.IsInf(metrics.ScoreMin, 0) || math.IsNaN(metrics.ScoreMax) || math.IsInf(metrics.ScoreMax, 0) || metrics.ScoreMin < 0 || metrics.ScoreMax > 1 || metrics.ScoreMin > metrics.ScoreMean || metrics.ScoreMean > metrics.ScoreMax {
		return ElliottStudyRuleMetrics{}, errors.New("已评分规则指标必须按顺序位于 [0,1]")
	}
	return metrics, nil
}

// ElliottStudyDetectorResult 是一种检测器配置的鲁棒性结果。
type ElliottStudyDetectorResult struct {
	Name string
	Mode ElliottStudyModeReport
}

func NewElliottStudyDetectorResult(name string, mode ElliottStudyModeReport) (ElliottStudyDetectorResult, error) {
	if strings.TrimSpace(name) == "" {
		return ElliottStudyDetectorResult{}, errors.New("检测器结果名称不能为空")
	}
	if strings.TrimSpace(mode.Mode) == "" || strings.TrimSpace(mode.Grammar) == "" {
		return ElliottStudyDetectorResult{}, errors.New("检测器结果缺少模式或语法")
	}
	return ElliottStudyDetectorResult{Name: name, Mode: mode}, nil
}

// ElliottStudyRobustnessReport 是不可变的检测器矩阵报告。
type ElliottStudyRobustnessReport struct {
	Detectors []ElliottStudyDetectorResult
}

func NewElliottStudyRobustnessReport(detectors []ElliottStudyDetectorResult) ElliottStudyRobustnessReport {
	return ElliottStudyRobustnessReport{Detectors: slices.Clone(detectors)}
}

// ElliottStudyNullModeReport 是空集合语法下的一种消融结果。
type ElliottStudyNullModeReport struct {
	Mode          string
	ActiveRuleIDs []string
	Partitions    []ElliottStudyPartitionMetrics
	Members       []ElliottStudyNullMemberMetrics
}

func elliottReportPartitionIndex(partitions []ElliottStudyPartitionMetrics, name string) int {
	for i, partition := range partitions {
		if partition.Partition == name {
			return i
		}
	}
	return -1
}

func NewElliottStudyNullModeReport(mode string, activeRuleIDs []string, partitions []ElliottStudyPartitionMetrics, members []ElliottStudyNullMemberMetrics) (ElliottStudyNullModeReport, error) {
	if strings.TrimSpace(mode) == "" {
		return ElliottStudyNullModeReport{}, errors.New("空模式报告名称不能为空")
	}
	for _, member := range members {
		if len(member.Partitions) != 1 || elliottReportPartitionIndex(partitions, member.Partition) < 0 {
			return ElliottStudyNullModeReport{}, errors.New("空模式成员指标必须标识单个受范围约束的分区")
		}
	}
	return ElliottStudyNullModeReport{Mode: mode, ActiveRuleIDs: slices.Clone(activeRuleIDs), Partitions: slices.Clone(partitions), Members: slices.Clone(members)}, nil
}

// ElliottStudyNullMemberMetrics 是单个空集合成员的小规模结果。
type ElliottStudyNullMemberMetrics struct {
	MemberIndex int
	Partition   string
	Partitions  []ElliottStudyPartitionMetrics
}

func NewElliottStudyNullMemberMetrics(memberIndex int, partition string, partitions []ElliottStudyPartitionMetrics) (ElliottStudyNullMemberMetrics, error) {
	if memberIndex < 0 {
		return ElliottStudyNullMemberMetrics{}, errors.New("空成员索引不能为负")
	}
	if strings.TrimSpace(partition) == "" {
		return ElliottStudyNullMemberMetrics{}, errors.New("空成员分区不能为空")
	}
	if len(partitions) != 1 || partitions[0].Partition != partition {
		return ElliottStudyNullMemberMetrics{}, errors.New("空成员指标必须恰含其范围分区")
	}
	return ElliottStudyNullMemberMetrics{memberIndex, partition, slices.Clone(partitions)}, nil
}

// ElliottStudyNullReport 是固定块长度的不可变空集合报告。
type ElliottStudyNullReport struct {
	Grammar      string
	BlockLength  int
	EnsembleSize int
	Seed         int64
	Partitions   []ElliottStudyPartitionMetrics
	Members      []ElliottStudyNullMemberMetrics
	Modes        []ElliottStudyNullModeReport
}

func NewElliottStudyNullReport(grammar string, blockLength, ensembleSize int, seed int64, partitions []ElliottStudyPartitionMetrics, members []ElliottStudyNullMemberMetrics, modes []ElliottStudyNullModeReport) (ElliottStudyNullReport, error) {
	if strings.TrimSpace(grammar) == "" {
		return ElliottStudyNullReport{}, errors.New("空报告语法不能为空")
	}
	if blockLength <= 0 || ensembleSize <= 0 {
		return ElliottStudyNullReport{}, errors.New("空集合参数必须为正")
	}
	if len(partitions) == 0 {
		return ElliottStudyNullReport{}, errors.New("空报告至少需要一个分区")
	}
	maxInt := int(^uint(0) >> 1)
	if ensembleSize > maxInt/len(partitions) {
		return ElliottStudyNullReport{}, errors.New("空集合成员数量溢出")
	}
	expectedMembers := ensembleSize * len(partitions)
	if len(members) != expectedMembers {
		return ElliottStudyNullReport{}, errors.New("空成员指标必须为每个集合成员和每个分区提供范围")
	}
	seen := make([][]bool, ensembleSize)
	for i := range seen {
		seen[i] = make([]bool, len(partitions))
	}
	for _, member := range members {
		partitionIndex := elliottReportPartitionIndex(partitions, member.Partition)
		if member.MemberIndex >= ensembleSize || partitionIndex < 0 || seen[member.MemberIndex][partitionIndex] {
			return ElliottStudyNullReport{}, errors.New("空成员指标必须保持有范围约束的集合顺序")
		}
		seen[member.MemberIndex][partitionIndex] = true
	}
	for _, mode := range modes {
		if len(mode.Members) != expectedMembers || len(mode.Partitions) != len(partitions) {
			return ElliottStudyNullReport{}, errors.New("空模式指标必须匹配集合规模与分区")
		}
	}
	return ElliottStudyNullReport{Grammar: grammar, BlockLength: blockLength, EnsembleSize: ensembleSize, Seed: seed, Partitions: slices.Clone(partitions), Members: slices.Clone(members), Modes: slices.Clone(modes)}, nil
}

// ElliottStudyReport 是一次锁定实证艾略特研究评估的不可变结果。
type ElliottStudyReport struct {
	AssetID                    string
	ProtocolFingerprint        string
	Seed                       int64
	PrimaryDetector            string
	Partitions                 []ElliottStudyPartitionSpec
	ForbiddenCalibrationStart  time.Time
	H1                         ElliottStudyHypothesisReport
	H2                         ElliottStudyHypothesisReport
	CompetingGrammars          []ElliottStudyModeReport
	Ablations                  []ElliottStudyModeReport
	Robustness                 ElliottStudyRobustnessReport
	Nulls                      []ElliottStudyNullReport
	AmbiguousCandidateEvidence []ElliottStudyAmbiguousCandidateEvidence
}

func NewElliottStudyReport(assetID, protocolFingerprint string, seed int64, primaryDetector string, partitions []ElliottStudyPartitionSpec, forbiddenCalibrationStart time.Time, h1, h2 ElliottStudyHypothesisReport, competingGrammars, ablations []ElliottStudyModeReport, robustness ElliottStudyRobustnessReport, nulls []ElliottStudyNullReport, ambiguous []ElliottStudyAmbiguousCandidateEvidence) (ElliottStudyReport, error) {
	if strings.TrimSpace(assetID) == "" {
		return ElliottStudyReport{}, errors.New("assetId 不能为空")
	}
	if strings.TrimSpace(protocolFingerprint) == "" {
		return ElliottStudyReport{}, errors.New("protocolFingerprint 不能为空")
	}
	if strings.TrimSpace(primaryDetector) == "" {
		return ElliottStudyReport{}, errors.New("primaryDetector 不能为空")
	}
	if forbiddenCalibrationStart.IsZero() {
		return ElliottStudyReport{}, errors.New("禁止校准日期不能为空")
	}
	if strings.TrimSpace(h1.ID) == "" || strings.TrimSpace(h2.ID) == "" {
		return ElliottStudyReport{}, errors.New("假设报告不能为空")
	}
	return ElliottStudyReport{
		AssetID: assetID, ProtocolFingerprint: protocolFingerprint, Seed: seed, PrimaryDetector: primaryDetector,
		Partitions: slices.Clone(partitions), ForbiddenCalibrationStart: elliottCivilDate(forbiddenCalibrationStart),
		H1: h1, H2: h2, CompetingGrammars: slices.Clone(competingGrammars), Ablations: slices.Clone(ablations),
		Robustness: robustness, Nulls: slices.Clone(nulls), AmbiguousCandidateEvidence: slices.Clone(ambiguous),
	}, nil
}

// ToJSON 以固定插入顺序和无地区敏感性的格式确定性序列化报告。
func (r ElliottStudyReport) ToJSON() string {
	var out strings.Builder
	out.WriteByte('{')
	elliottJSONField(&out, "assetId", true)
	elliottJSONStringWrite(&out, r.AssetID)
	elliottJSONField(&out, "protocolFingerprint", false)
	elliottJSONStringWrite(&out, r.ProtocolFingerprint)
	elliottJSONField(&out, "seed", false)
	out.WriteString(strconv.FormatInt(r.Seed, 10))
	elliottJSONField(&out, "primaryDetector", false)
	elliottJSONStringWrite(&out, r.PrimaryDetector)
	elliottJSONField(&out, "partitions", false)
	elliottJSONPartitionSpecs(&out, r.Partitions)
	elliottJSONField(&out, "forbiddenCalibrationStart", false)
	elliottJSONStringWrite(&out, elliottCivilDate(r.ForbiddenCalibrationStart).Format("2006-01-02"))
	elliottJSONField(&out, "H1", false)
	elliottJSONHypothesis(&out, r.H1)
	elliottJSONField(&out, "H2", false)
	elliottJSONHypothesis(&out, r.H2)
	elliottJSONField(&out, "competingGrammars", false)
	elliottJSONModes(&out, r.CompetingGrammars)
	elliottJSONField(&out, "ablations", false)
	elliottJSONModes(&out, r.Ablations)
	elliottJSONField(&out, "robustness", false)
	elliottJSONRobustness(&out, r.Robustness)
	elliottJSONField(&out, "nulls", false)
	elliottJSONNulls(&out, r.Nulls)
	elliottJSONField(&out, "ambiguousCandidateEvidence", false)
	elliottJSONAmbiguous(&out, r.AmbiguousCandidateEvidence)
	out.WriteByte('}')
	return out.String()
}

func (r ElliottStudyReport) String() string { return r.ToJSON() }

// Write 将报告写入指定路径，并自动创建父目录。
func (r ElliottStudyReport) Write(path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("报告路径不能为空")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if parent := filepath.Dir(absolute); parent != "" {
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return fmt.Errorf("无法创建报告目录 %s：%w", parent, err)
		}
	}
	if err := os.WriteFile(path, []byte(r.ToJSON()), 0o644); err != nil {
		return fmt.Errorf("无法写入研究报告 %s：%w", path, err)
	}
	return nil
}

func elliottJSONField(out *strings.Builder, name string, first bool) {
	if !first {
		out.WriteByte(',')
	}
	elliottJSONStringWrite(out, name)
	out.WriteByte(':')
}

func elliottJSONStringWrite(out *strings.Builder, value string) {
	out.WriteByte('"')
	const hex = "0123456789abcdef"
	for len(value) > 0 {
		r, size := utf8.DecodeRuneInString(value)
		chunk := value[:size]
		value = value[size:]
		switch r {
		case '"':
			out.WriteString(`\"`)
		case '\\':
			out.WriteString(`\\`)
		case '\b':
			out.WriteString(`\b`)
		case '\f':
			out.WriteString(`\f`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		case '\u2028':
			out.WriteString(`\u2028`)
		case '\u2029':
			out.WriteString(`\u2029`)
		default:
			if r < 0x20 {
				out.WriteString(`\u00`)
				out.WriteByte(hex[byte(r)>>4])
				out.WriteByte(hex[byte(r)&0x0f])
			} else {
				out.WriteString(chunk)
			}
		}
	}
	out.WriteByte('"')
}

func elliottJSONDoubleWrite(out *strings.Builder, value float64) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		out.WriteString("null")
		return
	}
	out.WriteString(num.Double(value).String())
}

func elliottJSONDateWrite(out *strings.Builder, date time.Time) {
	elliottJSONStringWrite(out, elliottCivilDate(date).Format("2006-01-02"))
}

func elliottJSONPartitionSpecs(out *strings.Builder, partitions []ElliottStudyPartitionSpec) {
	out.WriteByte('[')
	for i, partition := range partitions {
		if i > 0 {
			out.WriteByte(',')
		}
		out.WriteString(`{"name":`)
		elliottJSONStringWrite(out, partition.Name)
		out.WriteString(`,"start":`)
		elliottJSONDateWrite(out, partition.Start)
		out.WriteString(`,"end":`)
		elliottJSONDateWrite(out, partition.End)
		out.WriteByte('}')
	}
	out.WriteByte(']')
}

func elliottJSONHypothesis(out *strings.Builder, hypothesis ElliottStudyHypothesisReport) {
	out.WriteString(`{"id":`)
	elliottJSONStringWrite(out, hypothesis.ID)
	out.WriteString(`,"grammar":`)
	elliottJSONStringWrite(out, hypothesis.Grammar)
	out.WriteString(`,"modes":`)
	elliottJSONModes(out, hypothesis.Modes)
	out.WriteByte('}')
}

func elliottJSONModes(out *strings.Builder, modes []ElliottStudyModeReport) {
	out.WriteByte('[')
	for i, mode := range modes {
		if i > 0 {
			out.WriteByte(',')
		}
		out.WriteString(`{"mode":`)
		elliottJSONStringWrite(out, mode.Mode)
		out.WriteString(`,"grammar":`)
		elliottJSONStringWrite(out, mode.Grammar)
		out.WriteString(`,"activeRules":[`)
		for j, rule := range mode.ActiveRuleIDs {
			if j > 0 {
				out.WriteByte(',')
			}
			elliottJSONStringWrite(out, rule)
		}
		out.WriteString(`],"partitions":[`)
		for j, metrics := range mode.Partitions {
			if j > 0 {
				out.WriteByte(',')
			}
			elliottJSONPartitionMetrics(out, metrics)
		}
		out.WriteString(`]}`)
	}
	out.WriteByte(']')
}

func elliottJSONStatistic(out *strings.Builder, name string, value float64) {
	elliottJSONField(out, name, false)
	elliottJSONDoubleWrite(out, value)
}

func elliottJSONPartitionMetrics(out *strings.Builder, metrics ElliottStudyPartitionMetrics) {
	out.WriteString(`{"partition":`)
	elliottJSONStringWrite(out, metrics.Partition)
	out.WriteString(`,"fromIndex":`)
	out.WriteString(strconv.Itoa(metrics.FromIndex))
	out.WriteString(`,"toIndex":`)
	out.WriteString(strconv.Itoa(metrics.ToIndex))
	out.WriteString(`,"evaluationCount":`)
	out.WriteString(strconv.FormatInt(metrics.EvaluationCount, 10))
	out.WriteString(`,"completeCount":`)
	out.WriteString(strconv.FormatInt(metrics.CompleteCount, 10))
	out.WriteString(`,"formingCount":`)
	out.WriteString(strconv.FormatInt(metrics.FormingCount, 10))
	out.WriteString(`,"ambiguousCount":`)
	out.WriteString(strconv.FormatInt(metrics.AmbiguousCount, 10))
	out.WriteString(`,"noMatchCount":`)
	out.WriteString(strconv.FormatInt(metrics.NoMatchCount, 10))
	out.WriteString(`,"invalidatedCount":`)
	out.WriteString(strconv.FormatInt(metrics.InvalidatedCount, 10))
	out.WriteString(`,"insufficientHistoryCount":`)
	out.WriteString(strconv.FormatInt(metrics.InsufficientHistoryCount, 10))
	elliottJSONStatistic(out, "completeOccupancyRate", metrics.CompleteOccupancyRate)
	elliottJSONStatistic(out, "ambiguousRate", metrics.AmbiguousRate)
	elliottJSONStatistic(out, "noMatchRate", metrics.NoMatchRate)
	elliottJSONStatistic(out, "confirmationLagBars", metrics.ConfirmationLagBars)
	elliottJSONStatistic(out, "labelStabilityJaccard", metrics.LabelStabilityJaccard)
	out.WriteString(`,"relationshipEvidenceScope":"unique-topology-only"`)
	out.WriteString(`,"evidenceEvaluationCount":`)
	out.WriteString(strconv.FormatInt(metrics.EvidenceEvaluationCount, 10))
	out.WriteString(`,"evidencePassCount":`)
	out.WriteString(strconv.FormatInt(metrics.EvidencePassCount, 10))
	out.WriteString(`,"evidenceFailCount":`)
	out.WriteString(strconv.FormatInt(metrics.EvidenceFailCount, 10))
	out.WriteString(`,"evidencePendingCount":`)
	out.WriteString(strconv.FormatInt(metrics.EvidencePendingCount, 10))
	out.WriteString(`,"evidenceUnavailableCount":`)
	out.WriteString(strconv.FormatInt(metrics.EvidenceUnavailableCount, 10))
	out.WriteString(`,"evidenceNotApplicableCount":`)
	out.WriteString(strconv.FormatInt(metrics.EvidenceNotApplicableCount, 10))
	elliottJSONStatistic(out, "evidencePassRate", metrics.EvidencePassRate)
	out.WriteString(`,"jointEvaluationCount":`)
	out.WriteString(strconv.FormatInt(metrics.JointEvaluationCount, 10))
	out.WriteString(`,"jointPassCount":`)
	out.WriteString(strconv.FormatInt(metrics.JointPassCount, 10))
	elliottJSONStatistic(out, "jointPassRate", metrics.JointPassRate)
	out.WriteString(`,"rules":[`)
	for i, rule := range metrics.Rules {
		if i > 0 {
			out.WriteByte(',')
		}
		elliottJSONRuleMetrics(out, rule)
	}
	out.WriteString(`]}`)
}

func elliottJSONRuleMetrics(out *strings.Builder, rule ElliottStudyRuleMetrics) {
	out.WriteString(`{"ruleId":`)
	elliottJSONStringWrite(out, rule.RuleID)
	out.WriteString(`,"evaluationCount":`)
	out.WriteString(strconv.FormatInt(rule.EvaluationCount, 10))
	out.WriteString(`,"passCount":`)
	out.WriteString(strconv.FormatInt(rule.PassCount, 10))
	out.WriteString(`,"failCount":`)
	out.WriteString(strconv.FormatInt(rule.FailCount, 10))
	out.WriteString(`,"pendingCount":`)
	out.WriteString(strconv.FormatInt(rule.PendingCount, 10))
	out.WriteString(`,"unavailableCount":`)
	out.WriteString(strconv.FormatInt(rule.UnavailableCount, 10))
	out.WriteString(`,"notApplicableCount":`)
	out.WriteString(strconv.FormatInt(rule.NotApplicableCount, 10))
	elliottJSONStatistic(out, "passRate", rule.PassRate)
	out.WriteString(`,"scoredCount":`)
	out.WriteString(strconv.FormatInt(rule.ScoredCount, 10))
	elliottJSONStatistic(out, "scoreMean", rule.ScoreMean)
	elliottJSONStatistic(out, "scoreMin", rule.ScoreMin)
	elliottJSONStatistic(out, "scoreMax", rule.ScoreMax)
	out.WriteByte('}')
}

func elliottJSONRobustness(out *strings.Builder, robustness ElliottStudyRobustnessReport) {
	out.WriteString(`{"detectors":[`)
	for i, detector := range robustness.Detectors {
		if i > 0 {
			out.WriteByte(',')
		}
		out.WriteString(`{"name":`)
		elliottJSONStringWrite(out, detector.Name)
		out.WriteString(`,"mode":`)
		elliottJSONStringWrite(out, detector.Mode.Mode)
		out.WriteString(`,"grammar":`)
		elliottJSONStringWrite(out, detector.Mode.Grammar)
		out.WriteString(`,"partitions":[`)
		for j, metrics := range detector.Mode.Partitions {
			if j > 0 {
				out.WriteByte(',')
			}
			elliottJSONPartitionMetrics(out, metrics)
		}
		out.WriteString(`]}`)
	}
	out.WriteString(`]}`)
}

func elliottJSONNullMember(out *strings.Builder, member ElliottStudyNullMemberMetrics) {
	out.WriteString(`{"memberIndex":`)
	out.WriteString(strconv.Itoa(member.MemberIndex))
	out.WriteString(`,"partition":`)
	elliottJSONStringWrite(out, member.Partition)
	out.WriteString(`,"partitions":[`)
	for i, metrics := range member.Partitions {
		if i > 0 {
			out.WriteByte(',')
		}
		elliottJSONPartitionMetrics(out, metrics)
	}
	out.WriteString(`]}`)
}

func elliottJSONNullMode(out *strings.Builder, mode ElliottStudyNullModeReport) {
	out.WriteString(`{"mode":`)
	elliottJSONStringWrite(out, mode.Mode)
	out.WriteString(`,"activeRules":[`)
	for i, rule := range mode.ActiveRuleIDs {
		if i > 0 {
			out.WriteByte(',')
		}
		elliottJSONStringWrite(out, rule)
	}
	out.WriteString(`],"partitions":[`)
	for i, metrics := range mode.Partitions {
		if i > 0 {
			out.WriteByte(',')
		}
		elliottJSONPartitionMetrics(out, metrics)
	}
	out.WriteString(`],"members":[`)
	for i, member := range mode.Members {
		if i > 0 {
			out.WriteByte(',')
		}
		elliottJSONNullMember(out, member)
	}
	out.WriteString(`]}`)
}

func elliottJSONNulls(out *strings.Builder, reports []ElliottStudyNullReport) {
	out.WriteByte('[')
	for i, report := range reports {
		if i > 0 {
			out.WriteByte(',')
		}
		out.WriteString(`{"grammar":`)
		elliottJSONStringWrite(out, report.Grammar)
		out.WriteString(`,"blockLength":`)
		out.WriteString(strconv.Itoa(report.BlockLength))
		out.WriteString(`,"ensembleSize":`)
		out.WriteString(strconv.Itoa(report.EnsembleSize))
		out.WriteString(`,"seed":`)
		out.WriteString(strconv.FormatInt(report.Seed, 10))
		out.WriteString(`,"partitions":[`)
		for j, metrics := range report.Partitions {
			if j > 0 {
				out.WriteByte(',')
			}
			elliottJSONPartitionMetrics(out, metrics)
		}
		out.WriteString(`],"members":[`)
		for j, member := range report.Members {
			if j > 0 {
				out.WriteByte(',')
			}
			elliottJSONNullMember(out, member)
		}
		out.WriteString(`],"modes":[`)
		for j, mode := range report.Modes {
			if j > 0 {
				out.WriteByte(',')
			}
			elliottJSONNullMode(out, mode)
		}
		out.WriteString(`]}`)
	}
	out.WriteByte(']')
}

func elliottJSONAmbiguous(out *strings.Builder, candidates []ElliottStudyAmbiguousCandidateEvidence) {
	out.WriteByte('[')
	for i, candidate := range candidates {
		if i > 0 {
			out.WriteByte(',')
		}
		out.WriteString(`{"observationIndex":`)
		out.WriteString(strconv.Itoa(candidate.ObservationIndex))
		out.WriteString(`,"direction":`)
		elliottJSONStringWrite(out, candidate.Candidate.Direction.String())
		out.WriteString(`,"startBarIndex":`)
		out.WriteString(strconv.Itoa(candidate.Candidate.StartBarIndex()))
		out.WriteString(`,"endBarIndex":`)
		out.WriteString(strconv.Itoa(candidate.Candidate.EndBarIndex()))
		out.WriteString(`,"ruleEvidence":[`)
		for j, evidence := range candidate.RuleEvidence {
			if j > 0 {
				out.WriteByte(',')
			}
			out.WriteString(`{"ruleId":`)
			elliottJSONStringWrite(out, evidence.RuleID)
			out.WriteString(`,"state":`)
			elliottJSONStringWrite(out, evidence.State.String())
			if evidence.Score != nil {
				elliottJSONField(out, "score", false)
				elliottJSONDoubleWrite(out, *evidence.Score)
			}
			out.WriteString(`,"observations":[`)
			for k, observation := range evidence.Observations {
				if k > 0 {
					out.WriteByte(',')
				}
				elliottJSONStringWrite(out, observation)
			}
			elliottJSONField(out, "explanation", false)
			elliottJSONStringWrite(out, evidence.Explanation)
			out.WriteByte('}')
		}
		out.WriteString(`]}`)
	}
	out.WriteByte(']')
}
