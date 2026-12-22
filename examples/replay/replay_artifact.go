package replay

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// RunSchema 与 TraceSchema 是运行目录与追踪流声明的结构版本。
const (
	RunSchema   = "elliott-research-run/1"
	TraceSchema = "elliott-research-trace/1"

	BarsHeader       = "index,beginTime,endTime,open,high,low,close,volume"
	TraceModeReal    = "real"
	TraceModeNull    = "selected-null-member"
	regenerateAdvice = "Use ElliottResearch to regenerate the run (see the Elliott research section of ta4j-core/README.md), such as `run smoke --out <dir> --overwrite` or the original recipe with --trace real."
)

var rateMetrics = map[string]bool{"completeOccupancyRate": true, "ambiguousRate": true, "noMatchRate": true,
	"evidencePassRate": true, "jointPassRate": true}

var topologyMetrics = map[string]bool{"completeOccupancyRate": true, "ambiguousRate": true, "noMatchRate": true,
	"confirmationLagBars": true, "labelStabilityJaccard": true}

var comparisonMetrics = []string{"completeOccupancyRate", "ambiguousRate", "noMatchRate", "confirmationLagBars",
	"labelStabilityJaccard", "evidencePassRate", "jointPassRate"}

var classicalRuleIDs = []string{"wave2-origin", "wave3-not-shortest", "wave4-nonoverlap", "wave5-divergence"}

var nullReferenceColumns = []string{"validNullMembers", "requestedNullMembers", "unavailableNullMembers",
	"nullMedian", "nullLow", "nullHigh", "observedMinusNullMedian", "empiricalReferenceRank"}

// ArtifactError 表示运行目录读取或校验失败。
type ArtifactError struct{ message string }

func (e *ArtifactError) Error() string { return e.message }

func artifactError(format string, arguments ...any) error {
	return &ArtifactError{message: fmt.Sprintf(format, arguments...)}
}

// ComparisonRow 是 comparisons.csv 的一行。
type ComparisonRow struct {
	Key             string
	Dataset         string
	Asset           string
	Section         string
	Mode            string
	Grammar         string
	ActiveRules     []string
	Detector        string
	Partition       string
	Metric          string
	NullBlockLength int
	Observed        float64
	Numerator       *int64
	Denominator     *int64
}

// Family 返回该行对应的记录流家族。
func (r ComparisonRow) Family() Family {
	return Family{Section: r.Section, Mode: r.Mode, Grammar: r.Grammar, Detector: r.Detector, Partition: r.Partition}
}

// DatasetEntry 是 run.json 的数据集条目。
type DatasetEntry struct {
	ID              string
	Asset           string
	CoverageStatus  string
	CoverageMessage string
	Traces          []string
	BarsPath        string
	BarsSha256      string
	BarsRows        int
	SourceSha256    string
	TraceSha256     map[string]string
}

// PriceBar 是一条保留的源 K 线，价格以原始文本保存。
type PriceBar struct {
	Index              int
	Begin, End         time.Time
	Open, High         string
	Low, Close, Volume string
}

// Artifact 是一个运行目录的只读视图。
type Artifact struct {
	directory   string
	run         JSONValue
	comparisons []ComparisonRow
	datasets    map[string]DatasetEntry
	barsCache   map[string][]PriceBar
}

// SHA256Hex 计算字节的十六进制 SHA-256。
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// SHA256File 计算文件的十六进制 SHA-256。
func SHA256File(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return SHA256Hex(data), nil
}

// OpenArtifact 打开并校验一个运行目录。
func OpenArtifact(directory string) (*Artifact, error) {
	dir, err := filepath.Abs(directory)
	if err != nil {
		return nil, err
	}
	dir = filepath.Clean(dir)
	runFile := filepath.Join(dir, "run.json")
	runText, err := os.ReadFile(runFile)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, artifactError("目录 %s 缺少 run.json。%s", dir, regenerateAdvice)
		}
		return nil, artifactError("无法读取 %s：%v", runFile, err)
	}
	run, err := ParseOrderedJSON(string(runText))
	if err != nil || run.Kind() != JSONObject {
		return nil, artifactError("%s 不是 JSON 对象。%s", runFile, regenerateAdvice)
	}
	schema := jsonText(run, "artifactSchemaVersion")
	if schema != RunSchema {
		return nil, artifactError("%s 中不支持的结构版本 %q。%s", runFile, schema, regenerateAdvice)
	}
	if status := jsonText(run, "status"); status != "complete" {
		return nil, artifactError("%s 的状态为 %q；重放仅接受 complete 的运行。%s", dir, status, regenerateAdvice)
	}
	csvPath := filepath.Join(dir, "comparisons.csv")
	if info, err := os.Stat(csvPath); err != nil || info.IsDir() {
		return nil, artifactError("目录 %s 缺少 comparisons.csv。%s", dir, regenerateAdvice)
	}
	comparisons, err := readComparisons(csvPath, run)
	if err != nil {
		return nil, err
	}
	artifact := &Artifact{directory: dir, run: run, comparisons: comparisons,
		datasets: map[string]DatasetEntry{}, barsCache: map[string][]PriceBar{}}
	if _, err := artifact.Fingerprint(); err != nil {
		return nil, err
	}
	datasets := run.Get("datasets")
	if datasets.Kind() != JSONArray {
		return nil, artifactError("%s 的 run.json 缺少 datasets 数组。%s", dir, regenerateAdvice)
	}
	for _, element := range datasets.Items() {
		if element.Kind() != JSONObject {
			return nil, artifactError("run.json datasets 元素必须是对象。%s", regenerateAdvice)
		}
		dataset, err := artifact.parseDataset(element)
		if err != nil {
			return nil, err
		}
		artifact.datasets[dataset.ID] = dataset
	}
	return artifact, nil
}

// Directory 返回运行目录的绝对路径。
func (a *Artifact) Directory() string { return a.directory }

// Fingerprint 返回运行身份指纹。
func (a *Artifact) Fingerprint() (string, error) {
	fingerprint := jsonText(a.run.Get("identity"), "fingerprint")
	if fingerprint == "" {
		return "", artifactError("%s 的 run.json 缺少 identity.fingerprint。%s", a.directory, regenerateAdvice)
	}
	return fingerprint, nil
}

// Revision 返回记录的修订版本。
func (a *Artifact) Revision() string { return jsonText(a.run, "revision") }

// Comparisons 返回全部比较行。
func (a *Artifact) Comparisons() []ComparisonRow { return a.comparisons }

// Comparison 精确解析比较键。
func (a *Artifact) Comparison(key string) (ComparisonRow, error) {
	for _, row := range a.comparisons {
		if row.Key == key {
			return row, nil
		}
	}
	closest := make([]string, 0, 5)
	for _, row := range a.comparisons {
		closest = append(closest, row.Key)
	}
	sort.SliceStable(closest, func(i, j int) bool {
		left, right := commonPrefix(closest[i], key), commonPrefix(closest[j], key)
		if left != right {
			return left > right
		}
		return closest[i] < closest[j]
	})
	if len(closest) > 5 {
		closest = closest[:5]
	}
	return ComparisonRow{}, artifactError("%s 的 comparisons.csv 中没有比较键 %q；最接近的键：\n  %s",
		filepath.Join(a.directory, "comparisons.csv"), key, strings.Join(closest, "\n  "))
}

func commonPrefix(left, right string) int {
	length := 0
	for length < len(left) && length < len(right) && left[length] == right[length] {
		length++
	}
	return length
}

// RuleEvidenceRow 为同一检测器和分区建议记录了规则证据的比较行。
func (a *Artifact) RuleEvidenceRow(row ComparisonRow) (ComparisonRow, bool) {
	for _, candidate := range a.comparisons {
		if candidate.Dataset == row.Dataset && candidate.Detector == row.Detector &&
			candidate.Partition == row.Partition && candidate.Section == "h2" &&
			(candidate.Mode == "all-rules" || candidate.Mode == "classical-all") {
			return candidate, true
		}
	}
	return ComparisonRow{}, false
}

// Dataset 返回指定数据集的元数据。
func (a *Artifact) Dataset(id string) (DatasetEntry, error) {
	dataset, ok := a.datasets[id]
	if !ok {
		ids := make([]string, 0, len(a.datasets))
		for key := range a.datasets {
			ids = append(ids, key)
		}
		slices.Sort(ids)
		return DatasetEntry{}, artifactError("%s 的 run.json 未列出数据集 %q；已列出：%v",
			filepath.Join(a.directory, "run.json"), id, ids)
	}
	return dataset, nil
}

// SelectTrace 选择并验证携带所需模式的追踪流。
func (a *Artifact) SelectTrace(dataset DatasetEntry, mode string) (string, error) {
	if len(dataset.Traces) == 0 {
		return "", artifactError("%s 的运行未保留数据集 %q 的追踪流；重放需要记录的 as-of 流。使用 --trace %s 重新运行。%s",
			a.directory, dataset.ID, mode, regenerateAdvice)
	}
	for _, relative := range dataset.Traces {
		file := a.ResolveInside(relative)
		if info, err := os.Stat(file); err != nil || info.IsDir() {
			return "", artifactError("run.json 列出的追踪流 %s 在 %s 中缺失。%s", relative, a.directory, regenerateAdvice)
		}
		header, err := readTraceHeader(file, relative)
		if err != nil {
			return "", err
		}
		if schema := jsonText(header, "schema"); schema != TraceSchema {
			return "", artifactError("追踪流 %s 的结构版本 %q 不受支持；本重放只读取 %q。%s",
				relative, schema, TraceSchema, regenerateAdvice)
		}
		if mode != jsonText(header, "traceMode") {
			continue
		}
		if mismatch := a.headerMismatch(header, dataset, mode); mismatch != "" {
			return "", artifactError("追踪流 %s 不属于本运行（头部 %s 与 run.json 不同）。%s", relative, mismatch, regenerateAdvice)
		}
		return relative, nil
	}
	return "", artifactError("%s 的运行没有数据集 %q 的 %q 追踪流（已列出：%v）。使用 --trace %s 重新运行。%s",
		a.directory, dataset.ID, mode, dataset.Traces, mode, regenerateAdvice)
}

func (a *Artifact) headerMismatch(header JSONValue, dataset DatasetEntry, mode string) string {
	if dataset.ID != jsonText(header, "dataset") {
		return "dataset"
	}
	if a.Revision() != jsonText(header, "revision") {
		return "revision"
	}
	fingerprint, err := a.Fingerprint()
	if err != nil {
		return "fingerprint"
	}
	if fingerprint != jsonText(header, "fingerprint") {
		return "fingerprint"
	}
	recordedSource := header.Get("sourceSha256")
	source := ""
	if !recordedSource.IsNull() && recordedSource.Kind() == JSONString {
		source = recordedSource.String()
	} else if !recordedSource.IsNull() && recordedSource.Kind() != JSONNull {
		source = jsonText(header, "sourceSha256")
	}
	if dataset.SourceSha256 != source {
		return "sourceSha256"
	}
	block := jsonIntOr(header, "nullBlockLength", math.MinInt)
	member := jsonIntOr(header, "nullMemberIndex", math.MinInt)
	real := mode == TraceModeReal
	if block == math.MinInt || member == math.MinInt {
		return "nullBlockLength/nullMemberIndex"
	}
	if block != expectCoordinate(real, a.runTraceCoordinate("block")) ||
		member != expectCoordinate(real, a.runTraceCoordinate("member")) ||
		!real && (block < 1 || member < 0) {
		return "nullBlockLength/nullMemberIndex"
	}
	return ""
}

func expectCoordinate(real bool, value int) int {
	if real {
		return -1
	}
	return value
}

func (a *Artifact) runTraceCoordinate(name string) int {
	trace := a.run.Get("trace")
	value := trace.Get(name)
	if trace.Kind() != JSONObject || value.IsNull() {
		return -1
	}
	number, err := value.Int()
	if err != nil {
		return -1
	}
	return number
}

// ResolveInside 把相对路径限制在运行目录内。
func (a *Artifact) ResolveInside(relative string) string {
	resolved := filepath.Clean(filepath.Join(a.directory, relative))
	if filepath.IsAbs(relative) || !strings.HasPrefix(resolved, a.directory+string(filepath.Separator)) && resolved != a.directory {
		panic(artifactError("run.json 引用的 %q 位于运行目录之外；工件链接必须保持相对于 %s", relative, a.directory))
	}
	return resolved
}

// Bars 加载数据集的保留 K 线并校验摘要。
func (a *Artifact) Bars(dataset DatasetEntry) ([]PriceBar, error) {
	if cached, ok := a.barsCache[dataset.ID]; ok {
		return cached, nil
	}
	if dataset.BarsPath == "" {
		return nil, artifactError("%s 的 run.json 没有数据集 %q 的 priceBars 条目：该运行早于价格 K 线附件且重放绝不替代实时数据。%s",
			a.directory, dataset.ID, regenerateAdvice)
	}
	file := a.ResolveInside(dataset.BarsPath)
	if info, err := os.Stat(file); err != nil || info.IsDir() {
		return nil, artifactError("价格 K 线附件 %s 在 %s 中缺失；重放绝不替代实时数据。%s",
			dataset.BarsPath, a.directory, regenerateAdvice)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, artifactError("无法读取 %s：%v", file, err)
	}
	if sum := SHA256Hex(data); sum != dataset.BarsSha256 {
		return nil, artifactError("价格 K 线附件 %s 的 sha256 %s 与 run.json 的 %s 不同；数据包被修改过。%s",
			dataset.BarsPath, sum, dataset.BarsSha256, regenerateAdvice)
	}
	bars, err := parseBars(string(data), dataset)
	if err != nil {
		return nil, err
	}
	a.barsCache[dataset.ID] = bars
	return bars, nil
}

func parseBars(text string, dataset DatasetEntry) ([]PriceBar, error) {
	rows := ParseCSV(text)
	if len(rows) == 0 || strings.Join(rows[0], ",") != BarsHeader {
		return nil, artifactError("价格 K 线附件 %s 必须以 %q 开头。%s", dataset.BarsPath, BarsHeader, regenerateAdvice)
	}
	bars := make([]PriceBar, 0, len(rows)-1)
	for i := 1; i < len(rows); i++ {
		row := rows[i]
		if len(row) < 8 {
			return nil, artifactError("价格 K 线附件 %s 第 %d 行不完整。%s", dataset.BarsPath, i+1, regenerateAdvice)
		}
		index, err := strconv.Atoi(row[0])
		if err != nil {
			return nil, artifactError("价格 K 线附件 %s 第 %d 行索引无效。%s", dataset.BarsPath, i+1, regenerateAdvice)
		}
		begin, err := time.Parse(time.RFC3339Nano, row[1])
		if err != nil {
			return nil, artifactError("价格 K 线附件 %s 第 %d 行起始时间无效。%s", dataset.BarsPath, i+1, regenerateAdvice)
		}
		end, err := time.Parse(time.RFC3339Nano, row[2])
		if err != nil {
			return nil, artifactError("价格 K 线附件 %s 第 %d 行结束时间无效。%s", dataset.BarsPath, i+1, regenerateAdvice)
		}
		if index != i-1 {
			return nil, artifactError("价格 K 线附件 %s 第 %d 行索引为 %d，应为 %d。%s",
				dataset.BarsPath, i+1, index, i-1, regenerateAdvice)
		}
		bars = append(bars, PriceBar{Index: index, Begin: begin, End: end,
			Open: row[3], High: row[4], Low: row[5], Close: row[6], Volume: row[7]})
	}
	if dataset.BarsRows >= 0 && dataset.BarsRows != len(bars) {
		return nil, artifactError("价格 K 线附件 %s 有 %d 行而 run.json 记录 %d 行。%s",
			dataset.BarsPath, len(bars), dataset.BarsRows, regenerateAdvice)
	}
	return bars, nil
}

func (a *Artifact) parseDataset(object JSONValue) (DatasetEntry, error) {
	traces := make([]string, 0, 4)
	recordedTraces := object.Get("traces")
	if recordedTraces.Kind() == JSONArray {
		for _, trace := range recordedTraces.Items() {
			if trace.Kind() != JSONString {
				return DatasetEntry{}, artifactError("工件字段 traces 必须只包含字符串。%s", regenerateAdvice)
			}
			traces = append(traces, trace.String())
		}
	} else if !recordedTraces.IsNull() && recordedTraces.Kind() != JSONNull {
		return DatasetEntry{}, artifactError("工件字段 traces 必须是字符串数组。%s", regenerateAdvice)
	}
	coverage := object.Get("coverage")
	bars := object.Get("priceBars")
	source := object.Get("source")
	traceSha256 := map[string]string{}
	digests := object.Get("traceSha256")
	if digests.Kind() == JSONObject {
		for _, relative := range digests.Keys() {
			traceSha256[relative] = jsonText(digests, relative)
		}
	}
	barsRows := -1
	if bars.Kind() == JSONObject && bars.Has("rows") && !bars.Get("rows").IsNull() {
		rows, err := bars.Get("rows").Int()
		if err != nil {
			return DatasetEntry{}, artifactError("工件字段 priceBars.rows 必须是精确的 32 位整数。%s", regenerateAdvice)
		}
		barsRows = rows
	}
	sourceSha256 := ""
	if source.Kind() == JSONObject && source.Has("sha256") && source.Get("sha256").Kind() == JSONString {
		sourceSha256 = jsonText(source, "sha256")
	}
	return DatasetEntry{
		ID: jsonText(object, "id"), Asset: jsonText(object, "asset"),
		CoverageStatus: jsonText(coverage, "status"), CoverageMessage: jsonText(coverage, "message"),
		Traces:   traces,
		BarsPath: barsStringValue(bars, "path"), BarsSha256: barsStringValue(bars, "sha256"),
		BarsRows: barsRows, SourceSha256: sourceSha256, TraceSha256: traceSha256,
	}, nil
}

func barsStringValue(bars JSONValue, field string) string {
	if bars.Kind() != JSONObject {
		return ""
	}
	return jsonText(bars, field)
}

// VerifyTraceDigest 校验追踪流文件与 run.json 记录的摘要一致。
func (a *Artifact) VerifyTraceDigest(dataset DatasetEntry, relative string) error {
	expected, ok := dataset.TraceSha256[relative]
	if !ok || !isHex64(expected) {
		return artifactError("追踪流 %s 在 run.json 中没有有效的 SHA-256 记录。%s", relative, regenerateAdvice)
	}
	sum, err := SHA256File(a.ResolveInside(relative))
	if err != nil {
		return artifactError("无法读取追踪流 %s：%v。%s", relative, err, regenerateAdvice)
	}
	if sum != expected {
		return artifactError("追踪流 %s 的 SHA-256 与 run.json 不同；数据包被修改或混用。%s", relative, regenerateAdvice)
	}
	return nil
}

func isHex64(text string) bool {
	if len(text) != 64 {
		return false
	}
	for _, symbol := range text {
		if !strings.ContainsRune("0123456789abcdef", symbol) {
			return false
		}
	}
	return true
}

type comparisonFamily struct {
	asset              string
	grammar            string
	activeRules        []string
	policy             string
	requestedNullCount int
}

func readComparisons(csvPath string, run JSONValue) ([]ComparisonRow, error) {
	digest := run.Get("comparisonsSha256")
	if digest.Kind() != JSONString {
		return nil, artifactError("comparisons.csv 在 run.json 中没有记录的 SHA-256。%s", regenerateAdvice)
	}
	data, err := os.ReadFile(csvPath)
	if err != nil {
		return nil, artifactError("无法读取 %s：%v", csvPath, err)
	}
	if SHA256Hex(data) != digest.String() {
		return nil, artifactError("comparisons.csv 的 SHA-256 与 run.json 不同；工件包被修改或混用。%s", regenerateAdvice)
	}
	rows := ParseCSV(string(data))
	if len(rows) == 0 {
		return nil, artifactError("%s 为空。%s", csvPath, regenerateAdvice)
	}
	column := map[string]int{}
	for index, name := range rows[0] {
		if _, duplicate := column[name]; duplicate {
			return nil, artifactError("%s 表头有重复列 %q。%s", csvPath, name, regenerateAdvice)
		}
		column[name] = index
	}
	for _, required := range []string{"key", "dataset", "asset", "section", "mode", "grammar", "activeRules",
		"detector", "policy", "partition", "metric", "nullBlockLength", "observed", "numerator", "denominator",
		"validNullMembers", "requestedNullMembers", "unavailableNullMembers", "nullMedian", "nullLow",
		"nullHigh", "observedMinusNullMedian", "empiricalReferenceRank", "availability"} {
		if _, ok := column[required]; !ok {
			return nil, artifactError("%s 缺少列 %q。%s", csvPath, required, regenerateAdvice)
		}
	}
	expected, err := expectedComparisons(run)
	if err != nil {
		return nil, err
	}
	result := make([]ComparisonRow, 0, len(rows)-1)
	keys := map[string]bool{}
	for i := 1; i < len(rows); i++ {
		row := rows[i]
		if len(row) != len(rows[0]) {
			return nil, artifactError("%s 第 %d 行有 %d 个单元格，应为 %d 个。%s",
				csvPath, i+1, len(row), len(rows[0]), regenerateAdvice)
		}
		cell := func(field string) string { return row[column[field]] }
		rules := cell("activeRules")
		observed := cell("observed")
		numerator := cell("numerator")
		denominator := cell("denominator")
		block, err := nullBlockCell(csvPath, i+1, cell("nullBlockLength"))
		if err != nil {
			return nil, err
		}
		observedValue := math.NaN()
		if observed != "" {
			observedValue, err = strconv.ParseFloat(observed, 64)
			if err != nil {
				return nil, artifactError("%s 第 %d 行的数值比较字段无效。%s", csvPath, i+1, regenerateAdvice)
			}
		}
		var numeratorValue, denominatorValue *int64
		if numerator != "" {
			parsed, parseErr := strconv.ParseInt(numerator, 10, 64)
			if parseErr != nil {
				return nil, artifactError("%s 第 %d 行的数值比较字段无效。%s", csvPath, i+1, regenerateAdvice)
			}
			numeratorValue = &parsed
		}
		if denominator != "" {
			parsed, parseErr := strconv.ParseInt(denominator, 10, 64)
			if parseErr != nil {
				return nil, artifactError("%s 第 %d 行的数值比较字段无效。%s", csvPath, i+1, regenerateAdvice)
			}
			denominatorValue = &parsed
		}
		activeRules := []string{}
		if rules != "" {
			activeRules = strings.Split(rules, ";")
		}
		comparison := ComparisonRow{
			Key: cell("key"), Dataset: cell("dataset"), Asset: cell("asset"), Section: cell("section"),
			Mode: cell("mode"), Grammar: cell("grammar"), ActiveRules: activeRules, Detector: cell("detector"),
			Partition: cell("partition"), Metric: cell("metric"), NullBlockLength: block,
			Observed: observedValue, Numerator: numeratorValue, Denominator: denominatorValue,
		}
		blockToken := "b-"
		if block > 0 {
			blockToken = "b" + strconv.Itoa(block)
		}
		key := strings.Join([]string{comparison.Dataset, comparison.Section, comparison.Mode,
			comparison.Detector, comparison.Partition, comparison.Metric, blockToken}, "|")
		if key != comparison.Key {
			return nil, artifactError("%s 第 %d 行键列 %q 与行字段不符。%s", csvPath, i+1, comparison.Key, regenerateAdvice)
		}
		if keys[key] {
			return nil, artifactError("%s 第 %d 行有重复比较键 %q。%s", csvPath, i+1, key, regenerateAdvice)
		}
		keys[key] = true
		if err := validateMetricSupport(csvPath, i+1, comparison); err != nil {
			return nil, err
		}
		requested, err := validateNullComparison(csvPath, i+1, row, column, comparison)
		if err != nil {
			return nil, err
		}
		if family, ok := expected[key]; ok {
			policy := cell("policy")
			mismatch := ""
			switch {
			case family.asset != comparison.Asset:
				mismatch = "asset"
			case family.grammar != comparison.Grammar:
				mismatch = "grammar"
			case !stringSlicesEqual(family.activeRules, comparison.ActiveRules):
				mismatch = "activeRules"
			case family.policy != policy:
				mismatch = "policy"
			case family.requestedNullCount != requested:
				mismatch = "requestedNullMembers"
			}
			if mismatch != "" {
				return nil, artifactError("%s 第 %d 行家族元数据 %s 与 run.json 记录的配置不同。%s",
					csvPath, i+1, mismatch, regenerateAdvice)
			}
		}
		result = append(result, comparison)
	}
	missing := make([]string, 0)
	for key := range expected {
		if !keys[key] {
			missing = append(missing, key)
		}
	}
	unexpected := make([]string, 0)
	for key := range keys {
		if _, ok := expected[key]; !ok {
			unexpected = append(unexpected, key)
		}
	}
	if len(missing) > 0 || len(unexpected) > 0 {
		slices.Sort(missing)
		slices.Sort(unexpected)
		limit := func(values []string, count int) []string {
			if len(values) > count {
				return values[:count]
			}
			return values
		}
		return nil, artifactError("%s 的行键清单与 run.json 记录的配置不同：缺失 %d 个键 %v；多出 %d 个键 %v。%s",
			csvPath, len(missing), limit(missing, 5), len(unexpected), limit(unexpected, 5), regenerateAdvice)
	}
	return result, nil
}

func stringSlicesEqual(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func nullBlockCell(csvPath string, line int, value string) (int, error) {
	if value == "" {
		return 0, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, artifactError("%s 第 %d 行的数值比较字段无效：nullBlockLength %q 不是整数。%s",
			csvPath, line, value, regenerateAdvice)
	}
	return parsed, nil
}

func integerCell(csvPath string, line int, field, value string) (int, error) {
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, artifactError("%s 第 %d 行的数值比较字段无效：%s %q 不是整数。%s",
			csvPath, line, field, value, regenerateAdvice)
	}
	return parsed, nil
}

func optionalNumber(csvPath string, line int, field, value string) (float64, error) {
	if value == "" {
		return math.NaN(), nil
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, artifactError("%s 第 %d 行的数值比较字段无效：%s %q 不是数字。%s",
			csvPath, line, field, value, regenerateAdvice)
	}
	return parsed, nil
}

func validateMetricSupport(csvPath string, line int, comparison ComparisonRow) error {
	metric := comparison.Metric
	context := fmt.Sprintf("%s 第 %d 行指标 %s：", csvPath, line, metric)
	if rateMetrics[metric] {
		if comparison.Numerator == nil || comparison.Denominator == nil || *comparison.Numerator < 0 ||
			*comparison.Denominator < 0 || *comparison.Numerator > *comparison.Denominator {
			return artifactError("%s比率指标要求非负分子分母且分子不超过分母。%s", context, regenerateAdvice)
		}
		expected := math.NaN()
		if *comparison.Denominator != 0 {
			expected = float64(*comparison.Numerator) / float64(*comparison.Denominator)
		}
		if !sameFloat(expected, comparison.Observed) {
			return artifactError("%sobserved 必须等于 numerator / denominator（分母为零时恰好不可用）。%s",
				context, regenerateAdvice)
		}
	} else if topologyMetrics[metric] {
		if comparison.Numerator != nil || comparison.Denominator != nil {
			return artifactError("%s非比率指标不能携带分子或分母。%s", context, regenerateAdvice)
		}
	} else {
		return artifactError("%s未知的比较指标。%s", context, regenerateAdvice)
	}
	return nil
}

// sameFloat 按数值比较两个浮点数，NaN 一律视为相等（不区分 ±0 与 NaN 的位模式）。
func sameFloat(left, right float64) bool {
	return left == right || (math.IsNaN(left) && math.IsNaN(right))
}

func validateNullComparison(csvPath string, line int, row []string, column map[string]int,
	comparison ComparisonRow) (int, error) {
	cell := func(field string) string { return row[column[field]] }
	block := comparison.NullBlockLength
	if block == 0 {
		for _, field := range nullReferenceColumns {
			if cell(field) != "" {
				return 0, nullReferenceError(csvPath, line, "没有自举零假设的行必须把 "+field+" 留空")
			}
		}
	}
	valid, requested, unavailable := 0, 0, 0
	if block != 0 {
		var err error
		if valid, err = integerCell(csvPath, line, "validNullMembers", cell("validNullMembers")); err != nil {
			return 0, err
		}
		if requested, err = integerCell(csvPath, line, "requestedNullMembers", cell("requestedNullMembers")); err != nil {
			return 0, err
		}
		if unavailable, err = integerCell(csvPath, line, "unavailableNullMembers", cell("unavailableNullMembers")); err != nil {
			return 0, err
		}
	}
	median, err := optionalNumber(csvPath, line, "nullMedian", cell("nullMedian"))
	if err != nil {
		return 0, err
	}
	low, err := optionalNumber(csvPath, line, "nullLow", cell("nullLow"))
	if err != nil {
		return 0, err
	}
	high, err := optionalNumber(csvPath, line, "nullHigh", cell("nullHigh"))
	if err != nil {
		return 0, err
	}
	difference, err := optionalNumber(csvPath, line, "observedMinusNullMedian", cell("observedMinusNullMedian"))
	if err != nil {
		return 0, err
	}
	rank, err := optionalNumber(csvPath, line, "empiricalReferenceRank", cell("empiricalReferenceRank"))
	if err != nil {
		return 0, err
	}
	if requested < 0 || valid < 0 || unavailable < 0 || int64(valid)+int64(unavailable) != int64(requested) {
		return 0, nullReferenceError(csvPath, line, "成员计数必须非负且 valid + unavailable 必须等于 requested")
	}
	if valid == 0 {
		if !math.IsNaN(median) || !math.IsNaN(low) || !math.IsNaN(high) {
			return 0, nullReferenceError(csvPath, line, "没有有效成员时分位数必须不可用")
		}
	} else {
		if math.IsInf(low, 0) || math.IsNaN(low) || math.IsInf(median, 0) || math.IsNaN(median) ||
			math.IsInf(high, 0) || math.IsNaN(high) || low > median || median > high {
			return 0, nullReferenceError(csvPath, line, "有效成员要求有限的有序 nullLow <= nullMedian <= nullHigh")
		}
		if (nearestRankPosition(valid, 0.025) == nearestRankPosition(valid, 0.5) && !sameFloat(low, median)) ||
			(nearestRankPosition(valid, 0.5) == nearestRankPosition(valid, 0.975) && !sameFloat(median, high)) {
			return 0, nullReferenceError(csvPath, line, "同一最近秩位置上的分位数必须一致")
		}
	}
	observed := comparison.Observed
	if math.IsInf(observed, 0) {
		return 0, nullReferenceError(csvPath, line, "observed 必须有限或不可用")
	}
	if block < 0 || (block == 0 && cell("nullBlockLength") != "") || (block == 0) != (requested == 0) {
		return 0, nullReferenceError(csvPath, line, "零假设块长度与请求成员数不一致")
	}
	comparable := block > 0 && valid > 0 && !math.IsInf(observed, 0) && !math.IsNaN(observed)
	expected := "unavailable"
	switch {
	case comparable:
		expected = "available"
	case block == 0 && !math.IsInf(observed, 0) && !math.IsNaN(observed):
		expected = "not-comparable"
	}
	if expected != cell("availability") {
		return 0, nullReferenceError(csvPath, line, "availability 必须为 "+expected)
	}
	if !comparable {
		if !math.IsNaN(difference) || !math.IsNaN(rank) {
			return 0, nullReferenceError(csvPath, line, "不可用的比较不能携带差值或秩")
		}
		return requested, nil
	}
	if math.IsInf(difference, 0) || math.IsNaN(difference) || !sameFloat(difference, observed-median) {
		return 0, nullReferenceError(csvPath, line, "observedMinusNullMedian 必须等于 observed - nullMedian")
	}
	denominator := float64(valid) + 1.0
	if math.IsInf(rank, 0) || math.IsNaN(rank) || rank <= 0 || rank > 1 ||
		!sameFloat(rank, math.RoundToEven(rank*denominator)/denominator) {
		return 0, nullReferenceError(csvPath, line,
			"empiricalReferenceRank 必须为 k / (validNullMembers + 1)，且 1 <= k <= validNullMembers + 1")
	}
	atLeast := int64(math.Round(rank*denominator)) - 1
	if !matchesQuantileRank(observed, low, nearestRankPosition(valid, 0.025), valid, atLeast) ||
		!matchesQuantileRank(observed, median, nearestRankPosition(valid, 0.5), valid, atLeast) ||
		!matchesQuantileRank(observed, high, nearestRankPosition(valid, 0.975), valid, atLeast) {
		return 0, nullReferenceError(csvPath, line, "empiricalReferenceRank 与零假设最近秩分位数矛盾")
	}
	return requested, nil
}

func nearestRankPosition(count int, quantile float64) int {
	rank := int(math.Ceil(quantile*float64(count) - 1.0e-9))
	return min(count, max(1, rank))
}

func matchesQuantileRank(observed, quantile float64, position, valid int, atLeast int64) bool {
	if observed <= quantile {
		return atLeast >= int64(valid)-int64(position)+1
	}
	return atLeast <= int64(valid)-int64(position)
}

func nullReferenceError(csvPath string, line int, detail string) error {
	return artifactError("%s 第 %d 行的零假设参照不一致：%s。%s", csvPath, line, detail, regenerateAdvice)
}

func expectedComparisons(run JSONValue) (map[string]*comparisonFamily, error) {
	recipe := jsonText(run.Get("recipe"), "name")
	if !slices.Contains([]string{"smoke", "explore", "frozen-cf525"}, recipe) {
		return nil, artifactError("run.json 记录的配方 %q 未知。%s", recipe, regenerateAdvice)
	}
	configuration := run.Get("configuration")
	if configuration.Kind() != JSONObject {
		return nil, artifactError("run.json 需要 configuration 对象。%s", regenerateAdvice)
	}
	partitions := make([]string, 0, 4)
	for _, entry := range configuration.Get("partitions").Items() {
		if entry.Kind() != JSONObject {
			return nil, artifactError("run.json.configuration.partitions 元素必须是对象。%s", regenerateAdvice)
		}
		partitions = append(partitions, jsonText(entry, "name"))
	}
	if len(partitions) == 0 {
		return nil, artifactError("run.json.configuration.partitions 不能为空。%s", regenerateAdvice)
	}
	primary := jsonText(configuration.Get("detector"), "name")
	robustness := make([]string, 0, 2)
	for _, entry := range configuration.Get("robustnessDetectors").Items() {
		if entry.Kind() != JSONObject {
			return nil, artifactError("run.json.configuration.robustnessDetectors 元素必须是对象。%s", regenerateAdvice)
		}
		robustness = append(robustness, jsonText(entry, "name"))
	}
	activeRules, err := configuredStrings(configuration, "activeRules", classicalRuleIDs)
	if err != nil {
		return nil, err
	}
	if len(activeRules) == 0 {
		return nil, artifactError("run.json.configuration.activeRules 不能为空。%s", regenerateAdvice)
	}
	frozen := recipe == "frozen-cf525"
	if frozen {
		for _, rule := range classicalRuleIDs {
			if !slices.Contains(activeRules, rule) {
				return nil, artifactError("run.json 冻结配方要求全部经典规则。%s", regenerateAdvice)
			}
		}
		activeRules = classicalRuleIDs
	}
	competing, err := configuredStrings(configuration, "competingModes", []string{"3+3", "5+5", "change-point-baseline"})
	if err != nil {
		return nil, err
	}
	nulls := configuration.Get("null")
	blocks := make([]int, 0, 2)
	for _, entry := range nulls.Get("blockLengths").Items() {
		block, err := entry.Int()
		if err != nil {
			return nil, artifactError("run.json.configuration.null.blockLengths 必须包含互不相同的正值。%s", regenerateAdvice)
		}
		if block <= 0 || slices.Contains(blocks, block) {
			return nil, artifactError("run.json.configuration.null.blockLengths 必须包含互不相同的正值。%s", regenerateAdvice)
		}
		blocks = append(blocks, block)
	}
	ensembleSize, err := nulls.Get("ensembleSize").Int()
	if err != nil {
		return nil, artifactError("run.json 的工件字段必须是精确整数。%s", regenerateAdvice)
	}
	if len(blocks) == 0 || ensembleSize <= 0 {
		return nil, artifactError("run.json.configuration.null 需要块长度和正的 ensembleSize。%s", regenerateAdvice)
	}
	expected := map[string]*comparisonFamily{}
	datasetIDs := map[string]bool{}
	for _, entry := range run.Get("datasets").Items() {
		if entry.Kind() != JSONObject {
			return nil, artifactError("run.json.datasets 元素必须是对象。%s", regenerateAdvice)
		}
		id := jsonText(entry, "id")
		if datasetIDs[id] {
			return nil, artifactError("run.json 有重复数据集 %q。%s", id, regenerateAdvice)
		}
		datasetIDs[id] = true
		if jsonText(entry, "status") != "complete" {
			continue
		}
		asset := jsonText(entry, "asset")
		addExpected(expected, id, "h1", "topology-only", primary, partitions, blocks,
			&comparisonFamily{asset: asset, grammar: "MOTIVE_5", activeRules: []string{},
				policy: "kernel-topology", requestedNullCount: ensembleSize})
		addExpected(expected, id, "h2", "topology-only", primary, partitions, blocks,
			&comparisonFamily{asset: asset, grammar: "CYCLE_5_3", activeRules: []string{},
				policy: "kernel-topology", requestedNullCount: ensembleSize})
		for _, rule := range activeRules {
			addExpected(expected, id, "h2", "+"+rule, primary, partitions, blocks,
				&comparisonFamily{asset: asset, grammar: "CYCLE_5_3", activeRules: []string{rule},
					policy: "kernel-topology+evidence", requestedNullCount: ensembleSize})
		}
		allRulesMode := "all-rules"
		if frozen {
			allRulesMode = "classical-all"
		}
		addExpected(expected, id, "h2", allRulesMode, primary, partitions, blocks,
			&comparisonFamily{asset: asset, grammar: "CYCLE_5_3", activeRules: activeRules,
				policy: "kernel-topology+evidence", requestedNullCount: ensembleSize})
		for _, mode := range competing {
			addExpected(expected, id, "competing", "competing-"+mode, primary, partitions, []int{0},
				&comparisonFamily{asset: asset, grammar: mode, activeRules: []string{},
					policy: "unmatched-recognizer", requestedNullCount: 0})
		}
		for _, detector := range robustness {
			addExpected(expected, id, "robustness", "topology-only", detector, partitions, []int{0},
				&comparisonFamily{asset: asset, grammar: "MOTIVE_5", activeRules: []string{},
					policy: "robustness-detector", requestedNullCount: 0})
		}
	}
	return expected, nil
}

func addExpected(expected map[string]*comparisonFamily, dataset, section, mode, detector string,
	partitions []string, blocks []int, family *comparisonFamily) {
	for _, partition := range partitions {
		for _, metric := range comparisonMetrics {
			if len(family.activeRules) == 0 && (metric == "evidencePassRate" || metric == "jointPassRate") {
				continue
			}
			for _, block := range blocks {
				blockToken := "b-"
				if block != 0 {
					blockToken = "b" + strconv.Itoa(block)
				}
				key := strings.Join([]string{dataset, section, mode, detector, partition, metric, blockToken}, "|")
				if _, duplicate := expected[key]; duplicate {
					panic(artifactError("run.json 配置产生了重复键 %q。%s", key, regenerateAdvice))
				}
				expected[key] = family
			}
		}
	}
}

func configuredStrings(owner JSONValue, name string, allowed []string) ([]string, error) {
	result := make([]string, 0, len(allowed))
	array := owner.Get(name)
	if array.Kind() != JSONArray {
		return nil, artifactError("run.json.configuration.%s 需要数组。%s", name, regenerateAdvice)
	}
	for _, entry := range array.Items() {
		if entry.Kind() != JSONString || !slices.Contains(allowed, entry.String()) || slices.Contains(result, entry.String()) {
			return nil, artifactError("run.json.configuration.%s 需要互不相同的受支持字符串。%s", name, regenerateAdvice)
		}
		result = append(result, entry.String())
	}
	return result, nil
}

func jsonText(object JSONValue, name string) string {
	value := object.Get(name)
	if object.Kind() != JSONObject || value.IsNull() || value.Kind() == JSONNull {
		return ""
	}
	if value.Kind() != JSONString {
		panic(artifactError("工件字段 %s 必须是字符串。%s", name, regenerateAdvice))
	}
	return value.String()
}

func jsonIntOr(object JSONValue, name string, fallback int) int {
	value := object.Get(name)
	if object.Kind() != JSONObject || value.Kind() != JSONNumber {
		return fallback
	}
	parsed, err := value.Int()
	if err != nil {
		return fallback
	}
	return parsed
}

// ParseCSV 解析 RFC 4180 CSV（带引号字段，不含嵌入换行）。
func ParseCSV(text string) [][]string {
	rows := make([][]string, 0, 16)
	row := make([]string, 0, 16)
	var field strings.Builder
	quoted := false
	pending := false
	flushField := func() {
		row = append(row, field.String())
		field.Reset()
	}
	flushRow := func() {
		rows = append(rows, row)
		row = make([]string, 0, 16)
	}
	runes := []rune(text)
	for i := range len(runes) {
		c := runes[i]
		if quoted {
			if c == '"' && i+1 < len(runes) && runes[i+1] == '"' {
				field.WriteRune('"')
				i++
			} else if c == '"' {
				quoted = false
			} else {
				field.WriteRune(c)
			}
		} else if c == '"' {
			quoted = true
			pending = true
		} else if c == ',' {
			flushField()
			pending = true
		} else if c == '\n' || c == '\r' {
			if c == '\r' && i+1 < len(runes) && runes[i+1] == '\n' {
				i++
			}
			if pending || field.Len() > 0 || len(row) > 0 {
				flushField()
				flushRow()
			}
			pending = false
		} else {
			field.WriteRune(c)
			pending = true
		}
	}
	if pending || field.Len() > 0 || len(row) > 0 {
		flushField()
		flushRow()
	}
	return rows
}

// PlainDecimalString 把十进制数输出为无科学计数法的文本，对应 BigDecimal.toPlainString。
func PlainDecimalString(value decimal.Decimal) string {
	return value.String()
}
