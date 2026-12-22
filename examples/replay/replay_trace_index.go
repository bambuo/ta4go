package replay

import (
	"bufio"
	"fmt"
	"math"
	"os"
	"strings"
)

var topologyStatuses = map[string]bool{"INSUFFICIENT_HISTORY": true, "NO_MATCH": true, "FORMING": true,
	"COMPLETE": true, "AMBIGUOUS": true, "INVALIDATED": true}

var alternativeStatuses = map[string]bool{"insufficient-history": true, "no-match": true, "forming": true,
	"complete": true, "ambiguous": true}

var evidenceStates = map[string]bool{"PASS": true, "FAIL": true, "PENDING": true, "UNAVAILABLE": true,
	"NOT_APPLICABLE": true}

// Family 标识追踪流中记录的家族。
type Family struct {
	Section, Mode, Grammar, Detector, Partition string
}

// Key 实现按值比较的映射键。
func (f Family) Key() string {
	return f.Section + "\x00" + f.Mode + "\x00" + f.Grammar + "\x00" + f.Detector + "\x00" + f.Partition
}

func (f Family) String() string {
	return fmt.Sprintf("Family[section=%s, mode=%s, grammar=%s, detector=%s, partition=%s]",
		f.Section, f.Mode, f.Grammar, f.Detector, f.Partition)
}

func familyOf(record JSONValue) Family {
	return Family{Section: jsonText(record, "section"), Mode: jsonText(record, "mode"),
		Grammar: jsonText(record, "grammar"), Detector: jsonText(record, "detector"),
		Partition: jsonText(record, "partition")}
}

// TraceEntry 是一条已登记记录的位置和摘要。
// Signature 是不含坐标字段的记录内容摘要；连续相同的签名表示两根 as-of K 线之间没有状态变化。
// Digest 是整条记录的摘要，用于检测索引后磁盘上的改动。
type TraceEntry struct {
	AsOfIndex      int
	Offset         int64
	Length         int
	Signature      string
	Digest         string
	Status         string
	CandidateCount int
	Bar            *PriceBar
}

// TraceIndex 是 JSONL 追踪流上的字节偏移索引。
type TraceIndex struct {
	file          string
	display       string
	header        JSONValue
	recordCount   int64
	entries       map[string][]TraceEntry
	familyOrder   []Family
	contributions map[string]*metricContribution
}

// Header 返回解析后的头部。
func (x *TraceIndex) Header() JSONValue { return x.header }

// RecordCount 返回扫描到的记录数。
func (x *TraceIndex) RecordCount() int64 { return x.recordCount }

// Display 返回消息使用的显示名。
func (x *TraceIndex) Display() string { return x.display }

// File 返回追踪文件路径。
func (x *TraceIndex) File() string { return x.file }

// readTraceHeader 只读取追踪文件的标题行。
func readTraceHeader(file, display string) (JSONValue, error) {
	reader, err := os.Open(file)
	if err != nil {
		return JSONValue{}, artifactError("无法读取追踪流 %s：%v", display, err)
	}
	defer reader.Close()
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return JSONValue{}, artifactError("无法读取追踪流 %s：%v", display, err)
		}
		return JSONValue{}, artifactError("追踪流 %s 没有以结构头部行开始", display)
	}
	return parseHeaderLine(scanner.Text(), display)
}

func parseHeaderLine(line, display string) (JSONValue, error) {
	parsed, err := ParseOrderedJSON(line)
	if err != nil || parsed.Kind() != JSONObject || !parsed.Has("schema") {
		return JSONValue{}, artifactError("追踪流 %s 没有以结构头部行开始", display)
	}
	return parsed, nil
}

// ScanTrace 扫描记录并索引 keep 接受的家族。
func ScanTrace(file, display string, keep func(Family) bool, expectedRules map[string][]string,
	metric string) (*TraceIndex, error) {
	scan := &traceScan{display: display, keep: keep, expectedRules: expectedRules, metric: metric,
		entries: map[string][]TraceEntry{}, contributions: map[string]*metricContribution{},
		lastAsOf: map[string]int{}}
	reader, err := os.Open(file)
	if err != nil {
		return nil, artifactError("无法读取追踪流 %s：%v", display, err)
	}
	defer reader.Close()
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 8*1024*1024), 8*1024*1024)
	var lineStart int64
	for scanner.Scan() {
		length := len(scanner.Bytes())
		if err := scan.accept(scanner.Text(), lineStart, length); err != nil {
			return nil, err
		}
		lineStart += int64(length) + 1
	}
	if err := scanner.Err(); err != nil {
		return nil, artifactError("无法读取追踪流 %s：%v", display, err)
	}
	return scan.finish(file)
}

type traceScan struct {
	display       string
	keep          func(Family) bool
	expectedRules map[string][]string
	metric        string
	contributions map[string]*metricContribution
	lastAsOf      map[string]int
	entries       map[string][]TraceEntry
	familyOrder   []Family
	header        JSONValue
	footer        JSONValue
	hasFooter     bool
	records       int64
	lineNumber    int64
}

func (s *traceScan) accept(text string, offset int64, length int) error {
	s.lineNumber++
	if s.header.Kind() == JSONNull {
		header, err := parseHeaderLine(text, s.display)
		if err != nil {
			return err
		}
		s.header = header
		return nil
	}
	if strings.TrimSpace(text) == "" {
		return nil
	}
	if s.hasFooter {
		return artifactError("追踪流 %s 在完成脚注后仍有内容；请重新生成运行", s.display)
	}
	record, err := ParseOrderedJSON(text)
	if err != nil || record.Kind() != JSONObject {
		return artifactError("追踪流 %s 包含无法解析的记录", s.display)
	}
	if record.Has("complete") && !record.Has("kind") {
		s.footer = record
		s.hasFooter = true
		return nil
	}
	if err := validateRecord(s.display, s.lineNumber, record); err != nil {
		return err
	}
	if err := requireHeaderCoordinates(s.display, s.lineNumber, s.header, record); err != nil {
		return err
	}
	family := familyOf(record)
	if rules, ok := s.expectedRules[family.Key()]; ok {
		active := record.Get("activeRules")
		if active.Kind() != JSONArray || len(active.Items()) != len(rules) {
			return corrupt(s.display, s.lineNumber, fmt.Sprintf(
				"activeRules 与 comparisons.csv 模式 %s 不匹配；期望 %v", family.Mode, rules))
		}
		for index, element := range active.Items() {
			if index >= len(rules) || element.String() != rules[index] {
				return corrupt(s.display, s.lineNumber, fmt.Sprintf(
					"activeRules 与 comparisons.csv 模式 %s 不匹配；期望 %v", family.Mode, rules))
			}
		}
	}
	asOf, err := record.Get("asOfIndex").Int()
	if err != nil {
		return corrupt(s.display, s.lineNumber, "asOfIndex 不是精确整数")
	}
	if previous, ok := s.lastAsOf[family.Key()]; ok && asOf <= previous {
		return corrupt(s.display, s.lineNumber, fmt.Sprintf(
			"asOfIndex %d 在 %s 的顺序错误；观测必须在 %d 之后严格递增", asOf, family, previous))
	}
	s.lastAsOf[family.Key()] = asOf
	s.records++
	if s.keep(family) {
		key := family.Key()
		contribution, ok := s.contributions[key]
		if !ok {
			contribution = newMetricContribution(s.metric)
			s.contributions[key] = contribution
			s.familyOrder = append(s.familyOrder, family)
		}
		if err := contribution.observe(record); err != nil {
			return err
		}
		s.indexEntry(key, family, record, offset, length)
	}
	return nil
}

func (s *traceScan) indexEntry(key string, family Family, record JSONValue, offset int64, length int) {
	asOf, _ := record.Get("asOfIndex").Int()
	candidates := record.Get("candidates")
	count := 0
	if candidates.Kind() == JSONArray {
		count = len(candidates.Items())
	}
	entry := TraceEntry{AsOfIndex: asOf, Offset: offset, Length: length,
		Signature: recordSignature(record), Digest: SHA256Hex([]byte(record.GsonCompact())),
		Status: jsonText(record, "status"), CandidateCount: count}
	if bar, ok := recordBar(record); ok {
		entry.Bar = &bar
	}
	s.entries[key] = append(s.entries[key], entry)
}

func (s *traceScan) finish(file string) (*TraceIndex, error) {
	if s.header.Kind() == JSONNull {
		return nil, artifactError("追踪流 %s 为空；使用 --trace real 重新生成", s.display)
	}
	if !s.hasFooter {
		return nil, artifactError("追踪流 %s 被截断：没有完成脚注。请用原始配方和 --trace real 重新生成", s.display)
	}
	complete := s.footer.Get("complete")
	if complete.Kind() != JSONBool || !complete.Bool() {
		return nil, artifactError("追踪流 %s 被截断：没有完成脚注。请用原始配方和 --trace real 重新生成", s.display)
	}
	declared := s.footer.Get("records")
	declaredCount, err := declared.Int()
	if declared.Kind() != JSONNumber || err != nil || int64(declaredCount) != s.records {
		return nil, artifactError("追踪流 %s 的脚注声明 %s 条记录但实际读取 %d 条；请重新生成运行",
			s.display, declared.NumberText(), s.records)
	}
	return &TraceIndex{file: file, display: s.display, header: s.header, recordCount: s.records,
		entries: s.entries, familyOrder: s.familyOrder, contributions: s.contributions}, nil
}

// Entries 返回该家族按 as-of 索引排序的条目。
func (x *TraceIndex) Entries(family Family) []TraceEntry {
	return x.entries[family.Key()]
}

// ComparisonEvidence 输出该家族相对比较行的指标贡献证据。
func (x *TraceIndex) ComparisonEvidence(family Family, row ComparisonRow, nullMember bool) (string, error) {
	contribution, ok := x.contributions[family.Key()]
	if !ok {
		return "", artifactError("追踪流 %s 没有为该家族记录 %s 的贡献；请用 ElliottResearch 重新生成运行",
			x.display, x.display)
	}
	return contribution.evidence(row, nullMember, x.display)
}

// Read 从磁盘重新读取一条记录并校验摘要。
func (x *TraceIndex) Read(entry TraceEntry) (JSONValue, error) {
	reader, err := os.Open(x.file)
	if err != nil {
		return JSONValue{}, artifactError("无法读取追踪流 %s：%v", x.display, err)
	}
	defer reader.Close()
	if _, err := reader.Seek(entry.Offset, 0); err != nil {
		return JSONValue{}, artifactError("无法读取追踪流 %s：%v", x.display, err)
	}
	buffer := make([]byte, entry.Length)
	if _, err := readFull(reader, buffer); err != nil {
		return JSONValue{}, artifactError("无法读取追踪流 %s：%v", x.display, err)
	}
	record, err := ParseOrderedJSON(string(buffer))
	if err != nil || record.Kind() != JSONObject {
		return JSONValue{}, artifactError("追踪流 %s 包含无法解析的记录", x.display)
	}
	if digest := SHA256Hex([]byte(record.GsonCompact())); digest != entry.Digest {
		return JSONValue{}, artifactError("追踪流 %s 在索引后于磁盘上发生了变化（as-of %d 的记录与扫描时不同）；请重新打开重放",
			x.display, entry.AsOfIndex)
	}
	return record, nil
}

func readFull(reader *os.File, buffer []byte) (int, error) {
	total := 0
	for total < len(buffer) {
		count, err := reader.Read(buffer[total:])
		total += count
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// metricContribution 只重构选定的指标，不保留已解析的记录。
type metricContribution struct {
	metric         string
	numerator      int64
	denominator    int64
	sum            float64
	previousLabels map[string]bool
	hasPrevious    bool
}

func newMetricContribution(metric string) *metricContribution {
	return &metricContribution{metric: metric}
}

func (m *metricContribution) observe(record JSONValue) error {
	status := jsonText(record, "status")
	complete := status == "COMPLETE" || status == "complete"
	switch m.metric {
	case "completeOccupancyRate":
		m.count(complete)
	case "ambiguousRate":
		m.count(status == "AMBIGUOUS" || status == "ambiguous")
	case "noMatchRate":
		m.count(status == "NO_MATCH" || status == "no-match")
	case "evidencePassRate", "jointPassRate":
		if complete {
			for _, element := range record.Get("candidates").Items() {
				rules := element.Get("rules")
				passes := int64(0)
				for _, rule := range rules.Items() {
					if jsonText(rule, "state") == "PASS" {
						passes++
					}
				}
				if m.metric == "evidencePassRate" {
					m.numerator += passes
					m.denominator += int64(len(rules.Items()))
				} else if len(rules.Items()) > 0 {
					m.count(passes == int64(len(rules.Items())))
				}
			}
		}
	case "confirmationLagBars":
		if complete && jsonText(record, "kind") == "topology" {
			visible := record.Get("pivots")
			for _, element := range record.Get("candidates").Items() {
				placement := element.Get("placement")
				lag := 0.0
				visibleIndex := 0
				for _, point := range placement.Items() {
					index, _ := point.Get("index").Int()
					for visibleIndex < len(visible.Items()) {
						pivotIndex, _ := visible.Items()[visibleIndex].Get("index").Int()
						if pivotIndex >= index {
							break
						}
						visibleIndex++
					}
					confirmation, _ := visible.Items()[visibleIndex].Get("confirmationIndex").Int()
					lag += math.Max(0, float64(confirmation-index))
				}
				m.sum += lag / float64(len(placement.Items()))
				m.denominator++
			}
		}
	case "labelStabilityJaccard":
		labels := record.Get("labels")
		current := map[string]bool{}
		for _, label := range labels.Items() {
			current[label.String()] = true
		}
		if m.hasPrevious {
			intersection := 0
			for label := range current {
				if m.previousLabels[label] {
					intersection++
				}
			}
			union := len(m.previousLabels) + len(current) - intersection
			if union == 0 {
				m.sum += 1.0
			} else {
				m.sum += float64(intersection) / float64(union)
			}
			m.denominator++
		}
		m.previousLabels = current
		m.hasPrevious = true
	default:
		return artifactError("不支持的比较指标 %q；请用 ElliottResearch 重新生成运行", m.metric)
	}
	return nil
}

func (m *metricContribution) count(contributes bool) {
	if contributes {
		m.numerator++
	}
	m.denominator++
}

func (m *metricContribution) evidence(row ComparisonRow, nullMember bool, display string) (string, error) {
	ratio := m.metric != "confirmationLagBars" && m.metric != "labelStabilityJaccard"
	var value float64
	if m.denominator != 0 {
		if ratio {
			value = float64(m.numerator) / float64(m.denominator)
		} else {
			value = m.sum / float64(m.denominator)
		}
	} else {
		value = math.NaN()
	}
	mismatch := !nullMember && (!sameFloat(value, row.Observed) ||
		(ratio && (row.Numerator == nil || *row.Numerator != m.numerator ||
			row.Denominator == nil || *row.Denominator != m.denominator)))
	if mismatch {
		return "", artifactError("追踪流 %s 的 %s 贡献与所选比较行 %q 不匹配；请用 ElliottResearch 重新生成运行",
			display, m.metric, row.Key)
	}
	var support string
	if ratio {
		support = fmt.Sprintf("%d/%d = %v", m.numerator, m.denominator, formatDoubleText(value))
	} else {
		unit := "相邻标签集转移"
		if m.metric == "confirmationLagBars" {
			unit = "完整候选观测（候选-枢轴均值）"
		}
		support = fmt.Sprintf("%s 来自 %d %s", formatDoubleText(value), m.denominator, unit)
	}
	scope := "Captured real comparison scope "
	if nullMember {
		scope = "Selected null member "
	}
	trailer := " -> match"
	if nullMember {
		trailer = " (not compared with the real comparison row)"
	} else if m.denominator == 0 {
		trailer = " -> unavailable (no contributions)"
	}
	return scope + m.metric + ": " + support + trailer, nil
}

// formatDoubleText 以十进制文本输出浮点数，整数补写 ".0" 后缀。
func formatDoubleText(value float64) string {
	if math.IsNaN(value) {
		return "NaN"
	}
	if math.IsInf(value, 1) {
		return "Infinity"
	}
	if math.IsInf(value, -1) {
		return "-Infinity"
	}
	text := fmt.Sprintf("%.17g", value)
	// 不含小数点或指数字面时至少保留一位小数。
	if !strings.ContainsAny(text, ".eE") {
		text += ".0"
	}
	return text
}

func corrupt(display string, line int64, message string) error {
	return artifactError("追踪流 %s 第 %d 行：%s；追踪流已损坏或来自其他运行，请重新生成运行",
		display, line, message)
}

func recordBar(record JSONValue) (PriceBar, bool) {
	bar := record.Get("bar")
	if bar.Kind() != JSONObject {
		return PriceBar{}, false
	}
	asOf, _ := record.Get("asOfIndex").Int()
	begin, beginErr := parseInstant(jsonText(bar, "begin"))
	end, endErr := parseInstant(jsonText(bar, "end"))
	if beginErr != nil || endErr != nil {
		return PriceBar{}, false
	}
	return PriceBar{Index: asOf, Begin: begin, End: end,
		Open: jsonText(bar, "open"), High: jsonText(bar, "high"), Low: jsonText(bar, "low"),
		Close: jsonText(bar, "close"), Volume: jsonText(bar, "volume")}, true
}

// recordSignature 计算去掉坐标字段后的记录摘要。
func recordSignature(record JSONValue) string {
	filtered := JSONValue{kind: JSONObject, fields: map[string]JSONValue{}}
	for _, key := range record.Keys() {
		switch key {
		case "asOfIndex", "asOfTime", "bar":
			continue
		}
		filtered.Set(key, record.Get(key))
	}
	return SHA256Hex([]byte(filtered.GsonCompact()))
}

func requireHeaderCoordinates(display string, line int64, header, record JSONValue) error {
	for _, field := range []string{"dataset", "nullBlockLength", "nullMemberIndex"} {
		if !JSONEquals(record.Get(field), header.Get(field)) {
			return corrupt(display, line, fmt.Sprintf("记录坐标 dataset=%s, nullBlockLength=%s, nullMemberIndex=%s 与头部 dataset=%s, nullBlockLength=%s, nullMemberIndex=%s 不匹配",
				record.Get(field).GsonCompact(), record.Get("nullBlockLength").GsonCompact(),
				record.Get("nullMemberIndex").GsonCompact(), header.Get("dataset").GsonCompact(),
				header.Get("nullBlockLength").GsonCompact(), header.Get("nullMemberIndex").GsonCompact()))
		}
	}
	return nil
}
