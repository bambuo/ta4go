package replay

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// 会话默认值。
const (
	DefaultReplayWindow   = 120
	DefaultReplayOverlay  = 8
	TimelineLookbackLimit = 5000
	frameCacheSize        = 32
)

// TimelineEntry 是一个候选者在某记录时刻的版本记录。
type TimelineEntry struct {
	AsOfIndex int
	Version   string
	Present   bool
}

// Session 让光标在某一比较行后面的记录流上移动。
type Session struct {
	artifact           *Artifact
	row                ComparisonRow
	dataset            DatasetEntry
	bars               []PriceBar
	firstBar           int
	trace              *TraceIndex
	traceFile          string
	family             Family
	entries            []TraceEntry
	window             int
	overlayCap         int
	ruleEvidenceHint   string
	comparisonEvidence string
	cache              map[string]*Frame
	cacheOrder         []string
	position           int
	selected           string
}

// OpenSession 在比较行 key 上打开一个会话。
func OpenSession(artifact *Artifact, key, traceMode string, window, overlayCap int) (*Session, error) {
	if window < 1 {
		return nil, artifactError("--window 至少为 1 根 K 线，实际为 %d", window)
	}
	if overlayCap < 1 {
		return nil, artifactError("--overlay-cap 至少为 1，实际为 %d", overlayCap)
	}
	row, err := artifact.Comparison(key)
	if err != nil {
		return nil, err
	}
	dataset, err := artifact.Dataset(row.Dataset)
	if err != nil {
		return nil, err
	}
	traceFile, err := artifact.SelectTrace(dataset, traceMode)
	if err != nil {
		return nil, err
	}
	nullMember := traceMode == TraceModeNull
	family := row.Family()
	if nullMember {
		family, err = nullFamily(row)
		if err != nil {
			return nil, err
		}
	}
	rules, err := rulesByFamily(artifact, row.Dataset, nullMember)
	if err != nil {
		return nil, err
	}
	trace, err := ScanTrace(artifact.ResolveInside(traceFile), traceFile,
		func(candidate Family) bool { return candidate.Key() == family.Key() }, rules, row.Metric)
	if err != nil {
		return nil, err
	}
	if nullMember {
		if err := requireBlockLength(row, trace, traceFile); err != nil {
			return nil, err
		}
	}
	entries := trace.Entries(family)
	if len(entries) == 0 {
		other := TraceModeNull
		if traceMode == TraceModeNull {
			other = TraceModeReal
		}
		return nil, artifactError("追踪流 %s 没有键 %q（%s）的 as-of 记录；该行没有在此追踪模式下记录。尝试 --trace %s",
			traceFile, key, family, other)
	}
	var bars []PriceBar
	firstBar := 0
	if nullMember {
		bars, err = recordedBars(entries, traceFile)
		if err != nil {
			return nil, err
		}
		firstBar = entries[0].AsOfIndex
	} else {
		bars, err = artifact.Bars(dataset)
		if err != nil {
			return nil, err
		}
	}
	if err := artifact.VerifyTraceDigest(dataset, traceFile); err != nil {
		return nil, err
	}
	comparisonEvidence, err := trace.ComparisonEvidence(family, row, nullMember)
	if err != nil {
		return nil, err
	}
	session := &Session{artifact: artifact, row: row, dataset: dataset, bars: bars, firstBar: firstBar,
		trace: trace, traceFile: traceFile, family: family, entries: entries, window: window,
		overlayCap: overlayCap, ruleEvidenceHint: replayHint(artifact, row),
		comparisonEvidence: comparisonEvidence, cache: map[string]*Frame{}}
	session.position = session.defaultPosition()
	return session, nil
}

func rulesByFamily(artifact *Artifact, dataset string, nullMember bool) (map[string][]string, error) {
	rules := map[string][]string{}
	for _, row := range artifact.Comparisons() {
		if row.Dataset != dataset {
			continue
		}
		if !nullMember {
			rules[row.Family().Key()] = row.ActiveRules
			continue
		}
		if (row.Section == "h1" || row.Section == "h2") && row.NullBlockLength > 0 {
			family, err := nullFamily(row)
			if err != nil {
				return nil, err
			}
			rules[family.Key()] = row.ActiveRules
		}
	}
	return rules, nil
}

func nullFamily(row ComparisonRow) (Family, error) {
	if row.Section != "h1" && row.Section != "h2" {
		return Family{}, artifactError("键 %q 是 %q 行；选中的零假设成员只记录 h1 和 h2 行。请用 --trace real 重放",
			row.Key, row.Section)
	}
	if row.NullBlockLength < 1 {
		return Family{}, artifactError("键 %q 不携带零假设块长度，因此没有对应的零假设成员流；请用 --trace real 重放",
			row.Key)
	}
	mode := row.Grammar
	if row.Section == "h2" {
		mode = row.Mode
	}
	return Family{Section: "null", Mode: mode, Grammar: row.Grammar, Detector: row.Detector,
		Partition: row.Partition}, nil
}

func requireBlockLength(row ComparisonRow, trace *TraceIndex, traceFile string) error {
	recorded, err := trace.Header().Get("nullBlockLength").Int()
	if err != nil || recorded != row.NullBlockLength {
		return artifactError("键 %q 以零假设块长度 %d 度量，但 %s 记录的块长度为 %d；请用 --trace selected-null-member --block %d 重新生成零假设追踪流",
			row.Key, row.NullBlockLength, traceFile, recorded, row.NullBlockLength)
	}
	return nil
}

func recordedBars(entries []TraceEntry, traceFile string) ([]PriceBar, error) {
	recorded := make([]PriceBar, 0, len(entries))
	first := entries[0].AsOfIndex
	for _, entry := range entries {
		if entry.Bar == nil || entry.AsOfIndex != first+len(recorded) {
			return nil, artifactError("零假设成员追踪流 %s 没有为每个连续 as-of 记录价格 K 线（bar %d 处有问题）；它早于 K 线记录或不完整。请用 --trace selected-null-member 重新生成",
				traceFile, entry.AsOfIndex)
		}
		recorded = append(recorded, *entry.Bar)
	}
	return recorded, nil
}

func replayHint(artifact *Artifact, row ComparisonRow) string {
	if len(row.ActiveRules) > 0 {
		return ""
	}
	// 提示文本进入帧摘要，文本必须逐字保持不变。
	base := "mode '" + row.Mode + "' evaluates no rules, so candidates carry no rule evidence (not evaluated)"
	if rules, ok := artifact.RuleEvidenceRow(row); ok {
		return base + "; recorded rule evidence for the same detector and partition is in key " + rules.Key
	}
	return base + "; the run holds no all-rules ablation for this detector and partition"
}

func isAmbiguousStatus(status string) bool {
	return status == "AMBIGUOUS" || status == "ambiguous"
}

// defaultPosition 首个模糊记录，否则首个候选数不少于 2 的记录，否则第一条。
func (s *Session) defaultPosition() int {
	for i := range s.entries {
		if isAmbiguousStatus(s.entries[i].Status) {
			return i
		}
	}
	for i := range s.entries {
		if s.entries[i].CandidateCount >= 2 {
			return i
		}
	}
	return 0
}

// Row 返回会话对应的比较行。
func (s *Session) Row() ComparisonRow { return s.row }

// ComparisonEvidence 返回追踪流指标贡献证据。
func (s *Session) ComparisonEvidence() string { return s.comparisonEvidence }

// Dataset 返回会话数据集。
func (s *Session) Dataset() DatasetEntry { return s.dataset }

// FamilyValue 返回会话家族。
func (s *Session) FamilyValue() Family { return s.family }

// TraceFile 返回追踪流相对路径。
func (s *Session) TraceFile() string { return s.traceFile }

// Trace 返回追踪索引。
func (s *Session) Trace() *TraceIndex { return s.trace }

// Bars 返回可见 K 线集合。
func (s *Session) Bars() []PriceBar { return s.bars }

// Window 返回窗口大小。
func (s *Session) Window() int { return s.window }

// OverlayCap 返回叠加上限。
func (s *Session) OverlayCap() int { return s.overlayCap }

// RecordCount 返回记录数。
func (s *Session) RecordCount() int { return len(s.entries) }

// FirstAsOf 返回首条记录的 as-of。
func (s *Session) FirstAsOf() int { return s.entries[0].AsOfIndex }

// LastAsOf 返回末条记录的 as-of。
func (s *Session) LastAsOf() int { return s.entries[len(s.entries)-1].AsOfIndex }

// Cursor 返回当前 as-of。
func (s *Session) Cursor() int { return s.entries[s.position].AsOfIndex }

// SelectedCandidate 返回选中的候选键。
func (s *Session) SelectedCandidate() string { return s.selected }

// Artifact 返回运行包。
func (s *Session) Artifact() *Artifact { return s.artifact }

// Frame 返回当前光标的帧。
func (s *Session) Frame() (*Frame, error) {
	cacheKey := fmt.Sprintf("%d|%s", s.position, s.selected)
	if cached, ok := s.cache[cacheKey]; ok {
		return cached, nil
	}
	record, err := s.trace.Read(s.entries[s.position])
	if err != nil {
		return nil, err
	}
	initial := s.position == 0
	transition := !initial && s.entries[s.position].Signature != s.entries[s.position-1].Signature
	frame, err := ProjectFrame(s.row.Key, s.family, s.row.ActiveRules, record, s.bars, initial,
		transition, s.selected, s.window, s.overlayCap, s.ruleEvidenceHint, s.firstBar)
	if err != nil {
		return nil, err
	}
	s.cache[cacheKey] = frame
	s.cacheOrder = append(s.cacheOrder, cacheKey)
	if len(s.cacheOrder) > frameCacheSize {
		oldest := s.cacheOrder[0]
		s.cacheOrder = s.cacheOrder[1:]
		delete(s.cache, oldest)
	}
	return frame, nil
}

// SeekIndex 移动到不晚于 asOfIndex 的最新记录。
func (s *Session) SeekIndex(asOfIndex int) (*Frame, error) {
	if asOfIndex < s.FirstAsOf() {
		return nil, artifactError("没有不晚于 bar %d 的记录；首个记录的 as-of 是 %d（最后为 %d）",
			asOfIndex, s.FirstAsOf(), s.LastAsOf())
	}
	low, high := 0, len(s.entries)-1
	for low < high {
		mid := (low + high + 1) / 2
		if s.entries[mid].AsOfIndex <= asOfIndex {
			low = mid
		} else {
			high = mid - 1
		}
	}
	s.position = low
	return s.Frame()
}

// SeekTime 移动到 instant 之前最后一根结束 K 线对应的记录。
func (s *Session) SeekTime(instant time.Time) (*Frame, error) {
	found := -1
	low, high := s.firstBar, len(s.bars)-1
	for low <= high {
		mid := (low + high) / 2
		if s.bars[mid].End.After(instant) {
			high = mid - 1
		} else {
			found = mid
			low = mid + 1
		}
	}
	if found < 0 {
		return nil, artifactError("时刻 %s 早于首根保留 K 线的结束 %s", instant, s.bars[s.firstBar].End)
	}
	return s.SeekIndex(found)
}

// StepBar 在相邻记录间移动，两端保持不变。
func (s *Session) StepBar(delta int) (*Frame, error) {
	s.position = max(0, min(len(s.entries)-1, s.position+delta))
	return s.Frame()
}

// StepTransition 移动到状态与前一记录不同的下一条或上一条记录。
func (s *Session) StepTransition(direction int) (*Frame, error) {
	if direction > 0 {
		for i := s.position + 1; i < len(s.entries); i++ {
			if s.entries[i].Signature != s.entries[i-1].Signature {
				s.position = i
				break
			}
		}
	} else {
		for i := s.position - 1; i > 0; i-- {
			if s.entries[i].Signature != s.entries[i-1].Signature {
				s.position = i
				break
			}
		}
	}
	return s.Frame()
}

var ordinalPattern = regexp.MustCompile(`^\d{1,3}$`)

// Select 通过键或基于 1 的序号选择候选者。
func (s *Session) Select(keyOrOrdinal string) (*Frame, error) {
	current, err := s.Frame()
	if err != nil {
		return nil, err
	}
	key := keyOrOrdinal
	if ordinalPattern.MatchString(keyOrOrdinal) {
		ordinal := 0
		for _, digit := range keyOrOrdinal {
			ordinal = ordinal*10 + int(digit-'0')
		}
		if ordinal < 1 || ordinal > len(current.Candidates) {
			return nil, artifactError("bar %d 处没有候选 #%d；保留了 %d 个", current.Cursor, ordinal,
				len(current.Candidates))
		}
		key = current.Candidates[ordinal-1].CandidateKey
	} else if _, ok := current.Candidate(key); !ok {
		retained := make([]string, 0, len(current.Candidates))
		for _, candidate := range current.Candidates {
			retained = append(retained, candidate.CandidateKey)
		}
		return nil, artifactError("候选 %q 在 bar %d 处未被保留；已保留：%v", key, current.Cursor, retained)
	}
	s.selected = key
	return s.Frame()
}

// Follow 选择一个键并返回当前帧，即使该键不在当前光标处。
func (s *Session) Follow(key string) (*Frame, error) {
	s.selected = key
	return s.Frame()
}

// ClearSelection 清除选择。
func (s *Session) ClearSelection() (*Frame, error) {
	s.selected = ""
	return s.Frame()
}

// CandidateTimeline 列出候选者直到光标位置的已记录版本，最早的在前。
func (s *Session) CandidateTimeline(candidateKey string, lookback int) ([]TimelineEntry, error) {
	timeline := make([]TimelineEntry, 0, 8)
	from := max(0, s.position-lookback+1)
	var lastVersion *string
	if from > 0 {
		if version, ok := s.versionAt(s.entries[from-1], candidateKey); ok {
			lastVersion = &version
		}
	}
	for i := from; i <= s.position; i++ {
		version, present := s.versionAt(s.entries[i], candidateKey)
		var current *string
		if present {
			current = &version
		}
		changed := (current == nil) != (lastVersion == nil) ||
			(current != nil && lastVersion != nil && *current != *lastVersion)
		if changed {
			text := ""
			if current != nil {
				text = *current
			}
			timeline = append(timeline, TimelineEntry{AsOfIndex: s.entries[i].AsOfIndex, Version: text,
				Present: current != nil})
			lastVersion = current
		}
	}
	return timeline, nil
}

// TimelineStartAsOf 返回时间线最早记录的 as-of，完整覆盖时为 -1。
func (s *Session) TimelineStartAsOf(lookback int) int {
	from := max(0, s.position-lookback+1)
	if from == 0 {
		return -1
	}
	return s.entries[from].AsOfIndex
}

func (s *Session) versionAt(entry TraceEntry, candidateKey string) (string, bool) {
	if entry.CandidateCount == 0 {
		return "", false
	}
	record, err := s.trace.Read(entry)
	if err != nil {
		return "", false
	}
	candidates := record.Get("candidates")
	if candidates.Kind() == JSONArray {
		for _, element := range candidates.Items() {
			if jsonText(element, "candidateKey") == candidateKey {
				return jsonText(element, "version"), true
			}
		}
	}
	return "", false
}

// RenderEvidenceText 渲染帧的文本视图。
func RenderEvidenceText(frame *Frame) string {
	var out strings.Builder
	out.WriteString("Replay " + frame.ComparisonKey + "\n")
	out.WriteString("  family:    " + strings.Join([]string{frame.Family.Section, frame.Family.Mode,
		frame.Family.Grammar, frame.Family.Detector, frame.Family.Partition}, " / ") + "\n")
	out.WriteString("  as-of:     bar " + plainInt(frame.Cursor) + " @ " + frame.AsOfTime + "\n")
	out.WriteString("  state:     " + frame.Kind + " " + frame.Status)
	if frame.Direction != "" {
		out.WriteString(" " + frame.Direction)
	}
	switch {
	case frame.Initial:
		out.WriteString("  (initial recorded state; no earlier record to compare with)")
	case frame.Transition:
		out.WriteString("  (state changed at this bar)")
	default:
		out.WriteString("  (unchanged since the previous recorded bar)")
	}
	out.WriteString("\n")
	if len(frame.Labels) > 0 {
		out.WriteString("  labels:    " + strings.Join(frame.Labels, ", ") + "\n")
	}
	out.WriteString("  window:    bars " + plainInt(frame.WindowStart) + ".." + plainInt(frame.Cursor) +
		"  price " + frame.Axis.Low + ".." + frame.Axis.High + "\n")
	rulesText := "none active"
	if len(frame.ActiveRules) > 0 {
		rulesText = strings.Join(frame.ActiveRules, ", ")
	}
	out.WriteString("  rules:     " + rulesText + "\n")
	appendEvidencePivots(&out, frame)
	appendEvidenceCandidates(&out, frame)
	if frame.SuppressedFuture > 0 {
		out.WriteString("  causality guard removed " + plainInt(frame.SuppressedFuture) +
			" point(s) that were not yet confirmed at this bar; the artifact is inconsistent\n")
	}
	if frame.RuleEvidenceHint != "" {
		out.WriteString("  note: " + frame.RuleEvidenceHint + "\n")
	}
	out.WriteString("  frame digest: " + frame.Digest() + "\n")
	return out.String()
}

func appendEvidencePivots(out *strings.Builder, frame *Frame) {
	out.WriteString("  pivots confirmed by bar " + plainInt(frame.Cursor) + ": " +
		plainInt(len(frame.Pivots)) + "\n")
	shown := min(len(frame.Pivots), 12)
	if shown < len(frame.Pivots) {
		out.WriteString("    ... " + plainInt(len(frame.Pivots)-shown) + " earlier pivot(s) omitted\n")
	}
	for i := len(frame.Pivots) - shown; i < len(frame.Pivots); i++ {
		pivot := frame.Pivots[i]
		out.WriteString("    " + pivot.Type + " bar " + plainInt(pivot.Index) + " @ " + pivot.Price +
			"  confirmed at bar " + plainInt(pivot.ConfirmationIndex))
		if pivot.NewlyConfirmed {
			out.WriteString("  NEW")
		}
		if !pivot.InWindow {
			out.WriteString("  (left of window)")
		}
		out.WriteString("\n")
	}
}

func appendEvidenceCandidates(out *strings.Builder, frame *Frame) {
	out.WriteString("  candidates retained: " + plainInt(len(frame.Candidates)) + "  drawn: " +
		plainInt(frame.Overlayed) + " (cap " + plainInt(frame.OverlayCap) + ")")
	if frame.Truncated > 0 {
		out.WriteString("  NOT DRAWN: " + plainInt(frame.Truncated) + " (raise --overlay-cap or select one)")
	}
	out.WriteString("\n")
	if frame.ClippedPoints > 0 {
		out.WriteString("  " + plainInt(frame.ClippedPoints) + " overlay point(s) lie left of the window\n")
	}
	for _, candidate := range frame.Candidates {
		separator := "   "
		if candidate.Selected {
			separator = " * "
		}
		notDrawn := ""
		if !candidate.Overlayed {
			notDrawn = " [not drawn]"
		}
		out.WriteString("  #" + plainInt(candidate.Ordinal+1) + separator + candidate.CandidateKey + " " +
			candidate.Direction + notDrawn + "\n      version " + candidate.Version + "\n      placement ")
		for i, point := range candidate.Placement {
			if i > 0 {
				out.WriteString(" -> ")
			}
			out.WriteString(point.Type + "@" + plainInt(point.Index) + "=" + point.Price)
		}
		out.WriteString("\n")
		if len(candidate.Rules) == 0 {
			out.WriteString("      rules: not evaluated in this mode\n")
			continue
		}
		for _, rule := range candidate.Rules {
			out.WriteString("      " + rule.ID + " " + rule.State)
			if rule.Score != "" {
				out.WriteString(" score " + rule.Score)
			}
			out.WriteString(" - " + rule.Explanation + "\n")
			for _, observation := range rule.Observations {
				out.WriteString("          " + observation + "\n")
			}
		}
	}
}

// SortedComparisonKeys 按键序返回全部比较键。
func SortedComparisonKeys(artifact *Artifact) []string {
	keys := make([]string, 0, len(artifact.Comparisons()))
	for _, row := range artifact.Comparisons() {
		keys = append(keys, row.Key)
	}
	slices.Sort(keys)
	return keys
}
