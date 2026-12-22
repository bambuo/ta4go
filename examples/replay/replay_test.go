package replay_test

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go/examples/charting"
	"github.com/biuware/ta4go/examples/replay"
	"github.com/shopspring/decimal"
)

var replaySections = map[string]bool{"h1": true, "h2": true, "robustness": true, "competing": true}

var replayPartitions = map[string]bool{"calibration": true, "validation": true, "holdout": true}

var replayTopologyStatuses = map[string]bool{
	"INSUFFICIENT_HISTORY": true, "NO_MATCH": true, "FORMING": true,
	"COMPLETE": true, "AMBIGUOUS": true, "INVALIDATED": true,
}

var replayAlternativeStatuses = map[string]bool{
	"insufficient-history": true, "no-match": true, "forming": true,
	"complete": true, "ambiguous": true,
}

var replayEvidenceStates = map[string]bool{
	"PASS": true, "FAIL": true, "PENDING": true, "UNAVAILABLE": true, "NOT_APPLICABLE": true,
}

func openSmoke(t *testing.T) *replay.Artifact {
	t.Helper()
	artifact, err := replay.OpenArtifact("testdata/smoke")
	if err != nil {
		t.Fatalf("打开 smoke 工件失败：%v", err)
	}
	return artifact
}

func pickComparison(t *testing.T, artifact *replay.Artifact, match func(replay.ComparisonRow) bool) replay.ComparisonRow {
	t.Helper()
	for _, row := range artifact.Comparisons() {
		if match(row) {
			return row
		}
	}
	t.Fatal("未找到满足条件的比较行")
	return replay.ComparisonRow{}
}

func defaultReplayRow(t *testing.T, artifact *replay.Artifact) replay.ComparisonRow {
	t.Helper()
	return pickComparison(t, artifact, func(row replay.ComparisonRow) bool {
		return row.Section == "h1" && row.Mode == "topology-only" &&
			row.Metric == "completeOccupancyRate" && row.Partition == "calibration"
	})
}

func openRealSession(t *testing.T, artifact *replay.Artifact, row replay.ComparisonRow, window, overlayCap int) *replay.Session {
	t.Helper()
	session, err := replay.OpenSession(artifact, row.Key, replay.TraceModeReal, window, overlayCap)
	if err != nil {
		t.Fatalf("打开重放会话 %s 失败：%v", row.Key, err)
	}
	return session
}

func comparisonRowsEqual(left, right replay.ComparisonRow) bool {
	sameObserved := left.Observed == right.Observed || math.IsNaN(left.Observed) && math.IsNaN(right.Observed)
	sameValue := func(a, b *int64) bool {
		if a == nil || b == nil {
			return a == b
		}
		return *a == *b
	}
	return left.Key == right.Key && left.Dataset == right.Dataset && left.Asset == right.Asset &&
		left.Section == right.Section && left.Mode == right.Mode && left.Grammar == right.Grammar &&
		reflect.DeepEqual(left.ActiveRules, right.ActiveRules) && left.Detector == right.Detector &&
		left.Partition == right.Partition && left.Metric == right.Metric &&
		left.NullBlockLength == right.NullBlockLength && sameObserved &&
		sameValue(left.Numerator, right.Numerator) && sameValue(left.Denominator, right.Denominator)
}

func TestReplayArtifactInvariants(t *testing.T) {
	if _, err := replay.OpenArtifact(t.TempDir()); err == nil {
		t.Error("空目录缺少 run.json，应当无法打开")
	}
	artifact := openSmoke(t)
	fingerprint, err := artifact.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if len(fingerprint) != 64 {
		t.Errorf("指纹长度应为 64，实际为 %d", len(fingerprint))
	}
	if _, err := hex.DecodeString(fingerprint); err != nil {
		t.Errorf("指纹不是十六进制：%v", err)
	}
	repeated, err := artifact.Fingerprint()
	if err != nil || repeated != fingerprint {
		t.Errorf("重复读取指纹不一致：%q 对 %q（%v）", repeated, fingerprint, err)
	}
	if strings.TrimSpace(artifact.Revision()) == "" {
		t.Error("工件修订版本不应为空")
	}
	if !filepath.IsAbs(artifact.Directory()) {
		t.Errorf("工件目录应为绝对路径：%q", artifact.Directory())
	}
	comparisons := artifact.Comparisons()
	if len(comparisons) == 0 {
		t.Fatal("比较行不应为空")
	}
	seenKeys := map[string]bool{}
	for _, row := range comparisons {
		for field, value := range map[string]string{
			"key": row.Key, "dataset": row.Dataset, "asset": row.Asset, "section": row.Section,
			"mode": row.Mode, "grammar": row.Grammar, "detector": row.Detector,
			"partition": row.Partition, "metric": row.Metric,
		} {
			if strings.TrimSpace(value) == "" {
				t.Errorf("比较行 %s 的 %s 为空", row.Key, field)
			}
		}
		if !replaySections[row.Section] {
			t.Errorf("比较行 %s 的 section 无效：%q", row.Key, row.Section)
		}
		if !replayPartitions[row.Partition] {
			t.Errorf("比较行 %s 的 partition 无效：%q", row.Key, row.Partition)
		}
		if row.NullBlockLength < 0 {
			t.Errorf("比较行 %s 的块长度为负：%d", row.Key, row.NullBlockLength)
		}
		blockToken := "b-"
		if row.NullBlockLength > 0 {
			blockToken = "b" + strconv.Itoa(row.NullBlockLength)
		}
		wantKey := strings.Join([]string{row.Dataset, row.Section, row.Mode, row.Detector,
			row.Partition, row.Metric, blockToken}, "|")
		if row.Key != wantKey {
			t.Errorf("比较键 %q 与行字段构造出的 %q 不一致", row.Key, wantKey)
		}
		if seenKeys[row.Key] {
			t.Errorf("比较键重复：%s", row.Key)
		}
		seenKeys[row.Key] = true
		dataset, err := artifact.Dataset(row.Dataset)
		if err != nil {
			t.Errorf("比较行 %s 引用了未知数据集：%v", row.Key, err)
			continue
		}
		if row.Asset != dataset.Asset {
			t.Errorf("比较行 %s 资产为 %q，数据集资产为 %q", row.Key, row.Asset, dataset.Asset)
		}
		found, err := artifact.Comparison(row.Key)
		if err != nil || !comparisonRowsEqual(found, row) {
			t.Errorf("按比较键查找 %s 未返回同一行：%+v（%v）", row.Key, found, err)
		}
	}
	if _, err := artifact.Comparison("missing|h1|topology-only|fractal-w5|calibration|completeOccupancyRate|b20"); err == nil {
		t.Error("未知比较键应报错")
	}
	if _, err := artifact.Dataset("missing-dataset"); err == nil {
		t.Error("未知数据集应报错")
	}
	row := defaultReplayRow(t, artifact)
	dataset, err := artifact.Dataset(row.Dataset)
	if err != nil {
		t.Fatal(err)
	}
	if dataset.BarsPath == "" || dataset.BarsSha256 == "" {
		t.Errorf("数据集缺少价格 K 线附件元数据：%+v", dataset)
	}
	bars, err := artifact.Bars(dataset)
	if err != nil {
		t.Fatal(err)
	}
	if len(bars) == 0 {
		t.Fatal("价格 K 线不应为空")
	}
	if dataset.BarsRows >= 0 && len(bars) != dataset.BarsRows {
		t.Errorf("K 线数为 %d，run.json 记录 %d 行", len(bars), dataset.BarsRows)
	}
	var previousEnd time.Time
	for i, bar := range bars {
		if bar.Index != i {
			t.Fatalf("第 %d 根 K 线索引为 %d，应连续编号", i, bar.Index)
		}
		if bar.End.Before(bar.Begin) {
			t.Errorf("第 %d 根 K 线结束时间早于开始时间", i)
		}
		if i > 0 && bar.End.Before(previousEnd) {
			t.Errorf("第 %d 根 K 线结束时间倒退", i)
		}
		previousEnd = bar.End
		open, errOpen := strconv.ParseFloat(bar.Open, 64)
		high, errHigh := strconv.ParseFloat(bar.High, 64)
		low, errLow := strconv.ParseFloat(bar.Low, 64)
		closePrice, errClose := strconv.ParseFloat(bar.Close, 64)
		volume, errVolume := strconv.ParseFloat(bar.Volume, 64)
		if errOpen != nil || errHigh != nil || errLow != nil || errClose != nil || errVolume != nil {
			t.Fatalf("第 %d 根 K 线包含无法解析的数值", i)
		}
		for _, value := range []float64{open, high, low, closePrice, volume} {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				t.Errorf("第 %d 根 K 线包含非有限数值", i)
			}
		}
		if high < low || high < open || high < closePrice || low > open || low > closePrice {
			t.Errorf("第 %d 根 K 线 OHLC 不满足高低包络：O=%v H=%v L=%v C=%v", i, open, high, low, closePrice)
		}
		if volume < 0 {
			t.Errorf("第 %d 根 K 线成交量为负：%v", i, volume)
		}
	}
	again, err := artifact.Bars(dataset)
	if err != nil || len(again) != len(bars) || again[0] != bars[0] || again[len(again)-1] != bars[len(bars)-1] {
		t.Errorf("重复读取 K 线结果不一致：%v", err)
	}
	trace, err := artifact.SelectTrace(dataset, replay.TraceModeReal)
	if err != nil || trace == "" {
		t.Errorf("应能选择已记录的 real 追踪流：%q（%v）", trace, err)
	}
	if _, err := artifact.SelectTrace(dataset, "missing-trace-mode"); err == nil {
		t.Error("未记录的追踪模式应报错")
	}
}

func assertFrameInvariants(t *testing.T, session *replay.Session, row replay.ComparisonRow, frame *replay.Frame) {
	t.Helper()
	if frame.ComparisonKey != row.Key {
		t.Errorf("帧比较键为 %q，应为 %q", frame.ComparisonKey, row.Key)
	}
	if frame.Family != row.Family() {
		t.Errorf("帧家族为 %+v，应为 %+v", frame.Family, row.Family())
	}
	if !reflect.DeepEqual(frame.ActiveRules, row.ActiveRules) {
		t.Errorf("帧活动规则为 %v，应为 %v", frame.ActiveRules, row.ActiveRules)
	}
	if frame.Cursor != session.Cursor() {
		t.Errorf("帧光标为 %d，会话光标为 %d", frame.Cursor, session.Cursor())
	}
	if frame.Cursor < session.FirstAsOf() || frame.Cursor > session.LastAsOf() {
		t.Errorf("光标 %d 越出记录范围 %d..%d", frame.Cursor, session.FirstAsOf(), session.LastAsOf())
	}
	if frame.Initial != (frame.Cursor == session.FirstAsOf()) {
		t.Errorf("初始标记为 %t，但光标 %d 的首条 as-of 为 %d", frame.Initial, frame.Cursor, session.FirstAsOf())
	}
	if frame.Initial && frame.Transition {
		t.Error("初始帧不应同时是状态迁移帧")
	}
	windowStart := max(0, frame.Cursor-session.Window()+1)
	if frame.WindowStart != windowStart || frame.WindowStart > frame.Cursor {
		t.Errorf("窗口起点为 %d，按光标 %d 和窗口 %d 应为 %d",
			frame.WindowStart, frame.Cursor, session.Window(), windowStart)
	}
	if frame.OverlayCap != session.OverlayCap() {
		t.Errorf("帧叠加上限为 %d，会话为 %d", frame.OverlayCap, session.OverlayCap())
	}
	if frame.Kind != "topology" && frame.Kind != "alternative" {
		t.Errorf("帧 kind 无效：%q", frame.Kind)
	}
	statuses := replayTopologyStatuses
	if frame.Kind == "alternative" {
		statuses = replayAlternativeStatuses
	}
	if !statuses[frame.Status] {
		t.Errorf("帧 kind=%s 的 status 无效：%q", frame.Kind, frame.Status)
	}
	if frame.Direction != "" && frame.Direction != "BULLISH" && frame.Direction != "BEARISH" {
		t.Errorf("帧方向无效：%q", frame.Direction)
	}
	if frame.Kind == "alternative" && frame.Direction != "" {
		t.Errorf("alternative 帧方向应为空，实际为 %q", frame.Direction)
	}
	if frame.SuppressedFuture < 0 || frame.ClippedPoints < 0 {
		t.Errorf("因果抑制或裁剪计数为负：%d/%d", frame.SuppressedFuture, frame.ClippedPoints)
	}
	if strings.TrimSpace(frame.AsOfTime) == "" {
		t.Error("帧 as-of 时间不应为空")
	}

	seenLabels := map[string]bool{}
	for _, label := range frame.Labels {
		if seenLabels[label] {
			t.Errorf("帧标签重复：%q", label)
		}
		seenLabels[label] = true
	}

	pivotIndices := map[int]bool{}
	for _, pivot := range frame.Pivots {
		if pivot.Index > frame.Cursor || pivot.ConfirmationIndex > frame.Cursor {
			t.Errorf("枢轴 %d 或确认点 %d 位于当前光标 %d 之后",
				pivot.Index, pivot.ConfirmationIndex, frame.Cursor)
		}
		if pivot.ConfirmationIndex < 0 {
			t.Errorf("枢轴 %d 的确认索引为负：%d", pivot.Index, pivot.ConfirmationIndex)
		}
		if pivot.NewlyConfirmed != (pivot.ConfirmationIndex == frame.Cursor) {
			t.Errorf("枢轴 %d 的 newlyConfirmed 与确认索引 %d 不一致", pivot.Index, pivot.ConfirmationIndex)
		}
		if pivot.InWindow != (pivot.Index >= frame.WindowStart) {
			t.Errorf("枢轴 %d 的窗口标记与窗口起点 %d 不一致", pivot.Index, frame.WindowStart)
		}
		if pivot.Type != "HIGH" && pivot.Type != "LOW" {
			t.Errorf("枢轴 %d 类型无效：%q", pivot.Index, pivot.Type)
		}
		if _, err := decimal.NewFromString(pivot.Price); err != nil {
			t.Errorf("枢轴 %d 价格无效：%q", pivot.Index, pivot.Price)
		}
		if pivotIndices[pivot.Index] {
			t.Errorf("同一帧出现重复枢轴索引 %d", pivot.Index)
		}
		pivotIndices[pivot.Index] = true
	}

	seenCandidates := map[string]bool{}
	overlayedCount := 0
	selectedCount := 0
	for i, candidate := range frame.Candidates {
		if candidate.Ordinal != i {
			t.Errorf("候选序数 %d 应为 %d", candidate.Ordinal, i)
		}
		if candidate.CandidateKey == "" || candidate.Version == "" {
			t.Errorf("候选 %d 缺少键或版本", i)
		}
		if seenCandidates[candidate.CandidateKey] {
			t.Errorf("候选键重复：%q", candidate.CandidateKey)
		}
		seenCandidates[candidate.CandidateKey] = true
		if !strings.HasPrefix(candidate.Version, candidate.CandidateKey+"@") {
			t.Errorf("候选版本 %q 未绑定候选键 %q", candidate.Version, candidate.CandidateKey)
		}
		if candidate.Direction != "BULLISH" && candidate.Direction != "BEARISH" {
			t.Errorf("候选 %d 方向无效：%q", i, candidate.Direction)
		}
		if candidate.Overlayed {
			overlayedCount++
		}
		if candidate.Selected {
			selectedCount++
			if candidate.CandidateKey != frame.SelectedCandidate {
				t.Errorf("候选 %s 标记为选中，但选中键为 %q", candidate.CandidateKey, frame.SelectedCandidate)
			}
			if !candidate.Overlayed {
				t.Errorf("选中的候选 %s 未被叠加绘制", candidate.CandidateKey)
			}
		}
		if candidate.CandidateKey == frame.SelectedCandidate && !candidate.Selected {
			t.Errorf("选中键 %s 未标记到对应候选", candidate.CandidateKey)
		}
		if len(candidate.Rules) != len(frame.ActiveRules) {
			t.Errorf("候选 %s 规则数为 %d，活动规则为 %d", candidate.CandidateKey, len(candidate.Rules), len(frame.ActiveRules))
		}
		for r, rule := range candidate.Rules {
			if r < len(frame.ActiveRules) && rule.ID != frame.ActiveRules[r] {
				t.Errorf("候选 %s 第 %d 条规则为 %q，应为 %q", candidate.CandidateKey, r, rule.ID, frame.ActiveRules[r])
			}
			if !replayEvidenceStates[rule.State] {
				t.Errorf("候选 %s 规则 %s 状态无效：%q", candidate.CandidateKey, rule.ID, rule.State)
			}
			if rule.Score != "" {
				score, err := decimal.NewFromString(rule.Score)
				if err != nil || score.IsNegative() || score.Cmp(decimal.NewFromInt(1)) > 0 || rule.State != "PASS" {
					t.Errorf("候选 %s 规则 %s 分数无效：%q（状态 %s）", candidate.CandidateKey, rule.ID, rule.Score, rule.State)
				}
			}
		}
		previousIndex := -1
		previousType := ""
		for p, point := range candidate.Placement {
			if point.Index > frame.Cursor {
				t.Errorf("候选 %s 的放置点 %d 位于光标 %d 之后", candidate.CandidateKey, point.Index, frame.Cursor)
			}
			if p > 0 && point.Index <= previousIndex {
				t.Errorf("候选 %s 的放置点索引未严格递增：%d 后为 %d", candidate.CandidateKey, previousIndex, point.Index)
			}
			if p > 0 && point.Type == previousType {
				t.Errorf("候选 %s 的放置点类型未交替：%q 连续出现", candidate.CandidateKey, point.Type)
			}
			if point.Type != "HIGH" && point.Type != "LOW" {
				t.Errorf("候选 %s 放置点类型无效：%q", candidate.CandidateKey, point.Type)
			}
			if point.InWindow != (point.Index >= frame.WindowStart) {
				t.Errorf("候选 %s 放置点 %d 的窗口标记与窗口起点 %d 不一致",
					candidate.CandidateKey, point.Index, frame.WindowStart)
			}
			if _, err := decimal.NewFromString(point.Price); err != nil {
				t.Errorf("候选 %s 放置点价格无效：%q", candidate.CandidateKey, point.Price)
			}
			previousIndex = point.Index
			previousType = point.Type
		}
		if _, ok := frame.Candidate(candidate.CandidateKey); !ok {
			t.Errorf("Frame.Candidate 未返回候选 %s", candidate.CandidateKey)
		}
	}
	if selectedCount > 1 {
		t.Errorf("同一帧有 %d 个选中候选", selectedCount)
	}
	if frame.SelectedCandidate != "" && selectedCount == 0 {
		if _, ok := frame.Candidate(frame.SelectedCandidate); ok {
			t.Errorf("当前帧存在选中键 %s 的候选，但没有选中标记", frame.SelectedCandidate)
		}
	}
	if frame.Overlayed != overlayedCount {
		t.Errorf("帧叠加计数为 %d，标记为叠加的候选有 %d 个", frame.Overlayed, overlayedCount)
	}
	wantOverlayed := min(frame.OverlayCap, len(frame.Candidates))
	if frame.Overlayed != wantOverlayed || frame.Truncated != len(frame.Candidates)-wantOverlayed {
		t.Errorf("叠加守恒失败：drawn=%d truncated=%d cap=%d total=%d",
			frame.Overlayed, frame.Truncated, frame.OverlayCap, len(frame.Candidates))
	}
	if frame.SelectedCandidate != "" {
		if selected, ok := frame.Candidate(frame.SelectedCandidate); ok && !selected.Overlayed {
			t.Errorf("选中的候选 %s 应优先占用叠加槽位", frame.SelectedCandidate)
		}
	}
	if frame.Overlayed > frame.OverlayCap {
		t.Errorf("叠加数 %d 超过上限 %d", frame.Overlayed, frame.OverlayCap)
	}
	clipped := 0
	for _, candidate := range frame.Candidates {
		if !candidate.Overlayed {
			continue
		}
		for _, point := range candidate.Placement {
			if !point.InWindow {
				clipped++
			}
		}
	}
	if frame.ClippedPoints != clipped {
		t.Errorf("裁剪点计数为 %d，叠加候选窗口外点为 %d", frame.ClippedPoints, clipped)
	}

	wantLow, wantHigh := expectedFrameAxis(t, session, frame)
	gotLow, errLow := decimal.NewFromString(frame.Axis.Low)
	gotHigh, errHigh := decimal.NewFromString(frame.Axis.High)
	if errLow != nil || errHigh != nil {
		t.Errorf("轴范围无法解析：%q..%q", frame.Axis.Low, frame.Axis.High)
	} else if gotLow.Cmp(wantLow) != 0 || gotHigh.Cmp(wantHigh) != 0 {
		t.Errorf("轴范围为 %s..%s，按窗口 K 线、枢轴与叠加点应为 %s..%s",
			frame.Axis.Low, frame.Axis.High, wantLow, wantHigh)
	}

	semantic := frame.ToSemanticJSON()
	if semantic != frame.ToSemanticJSON() {
		t.Error("帧语义 JSON 重复序列化不一致")
	}
	if frame.Digest() != replay.SHA256Hex([]byte(semantic)) {
		t.Errorf("帧摘要 %s 与语义 JSON 的 SHA-256 不一致", frame.Digest())
	}
	if frame.Digest() != frame.Digest() {
		t.Error("帧摘要重复计算不一致")
	}
	evidence := replay.RenderEvidenceText(frame)
	if evidence != replay.RenderEvidenceText(frame) {
		t.Error("证据文本渲染不可重复")
	}
	familyLine := strings.Join([]string{frame.Family.Section, frame.Family.Mode, frame.Family.Grammar,
		frame.Family.Detector, frame.Family.Partition}, " / ")
	for _, fragment := range []string{
		"Replay " + frame.ComparisonKey,
		"family:    " + familyLine,
		"as-of:     bar " + strconv.Itoa(frame.Cursor) + " @ " + frame.AsOfTime,
		"state:     " + frame.Kind + " " + frame.Status,
		"frame digest: " + frame.Digest(),
	} {
		if !strings.Contains(evidence, fragment) {
			t.Errorf("证据文本缺少片段 %q", fragment)
		}
	}
}

func expectedFrameAxis(t *testing.T, session *replay.Session, frame *replay.Frame) (decimal.Decimal, decimal.Decimal) {
	t.Helper()
	bars := session.Bars()
	if frame.WindowStart < 0 || frame.Cursor >= len(bars) || frame.WindowStart > frame.Cursor {
		t.Fatalf("帧窗口 %d..%d 超出 K 线范围 %d", frame.WindowStart, frame.Cursor, len(bars))
	}
	first := true
	low, high := decimal.Zero, decimal.Zero
	consider := func(value decimal.Decimal) {
		if first {
			low, high, first = value, value, false
			return
		}
		if value.Cmp(low) < 0 {
			low = value
		}
		if value.Cmp(high) > 0 {
			high = value
		}
	}
	parse := func(text, label string) decimal.Decimal {
		value, err := decimal.NewFromString(text)
		if err != nil {
			t.Fatalf("%s 价格无法解析：%q", label, text)
		}
		return value
	}
	for i := frame.WindowStart; i <= frame.Cursor; i++ {
		consider(parse(bars[i].Low, "K 线最低价"))
		consider(parse(bars[i].High, "K 线最高价"))
	}
	for _, pivot := range frame.Pivots {
		if pivot.InWindow {
			consider(parse(pivot.Price, "枢轴"))
		}
	}
	for _, candidate := range frame.Candidates {
		if !candidate.Overlayed {
			continue
		}
		for _, point := range candidate.Placement {
			if point.InWindow {
				consider(parse(point.Price, "叠加点"))
			}
		}
	}
	if first {
		t.Fatal("窗口内没有任何可用于轴范围的价格")
	}
	return low, high
}

func TestReplayFrameInvariantsAndDeterminism(t *testing.T) {
	artifact := openSmoke(t)
	row := defaultReplayRow(t, artifact)
	session := openRealSession(t, artifact, row, 120, 8)
	if session.Row().Key != row.Key || session.Dataset().ID != row.Dataset {
		t.Errorf("会话元数据与比较行不一致：%+v/%+v", session.Row(), session.Dataset())
	}
	if session.FamilyValue() != row.Family() {
		t.Errorf("会话家族为 %+v，应为 %+v", session.FamilyValue(), row.Family())
	}
	if session.Trace() == nil || session.TraceFile() == "" || session.Trace().RecordCount() == 0 {
		t.Error("会话追踪索引缺失或为空")
	}
	if session.RecordCount() == 0 || session.FirstAsOf() > session.LastAsOf() {
		t.Errorf("会话记录范围无效：%d 条，%d..%d", session.RecordCount(), session.FirstAsOf(), session.LastAsOf())
	}
	if session.Window() != 120 || session.OverlayCap() != 8 {
		t.Errorf("会话窗口参数为 %d/%d", session.Window(), session.OverlayCap())
	}
	if len(session.Bars()) == 0 {
		t.Fatal("会话 K 线不应为空")
	}
	if strings.TrimSpace(session.ComparisonEvidence()) == "" ||
		session.ComparisonEvidence() != session.ComparisonEvidence() {
		t.Error("比较证据为空或不稳定")
	}

	first, last := session.FirstAsOf(), session.LastAsOf()
	targets := []int{first, first + (last-first)/2, last, session.Cursor()}
	seenTargets := map[int]bool{}
	for _, target := range targets {
		if target < first || target > last || seenTargets[target] {
			continue
		}
		seenTargets[target] = true
		frame, err := session.SeekIndex(target)
		if err != nil {
			t.Fatalf("SeekIndex(%d) 失败：%v", target, err)
		}
		if frame.Cursor > target {
			t.Errorf("SeekIndex(%d) 返回的光标 %d 晚于目标", target, frame.Cursor)
		}
		assertFrameInvariants(t, session, row, frame)
		snapshot := frame.ToSemanticJSON()
		repeated, err := session.Frame()
		if err != nil {
			t.Fatal(err)
		}
		if repeated.ToSemanticJSON() != snapshot {
			t.Errorf("同一光标重复读取帧不一致：%d", target)
		}
	}

	// 重建会话后同一位置应得到逐字节一致的帧与证据文本。
	rebuilt := openRealSession(t, artifact, row, 120, 8)
	for _, target := range []int{first, last} {
		original, err := session.SeekIndex(target)
		if err != nil {
			t.Fatal(err)
		}
		replayed, err := rebuilt.SeekIndex(target)
		if err != nil {
			t.Fatal(err)
		}
		if original.ToSemanticJSON() != replayed.ToSemanticJSON() ||
			original.Digest() != replayed.Digest() ||
			replay.RenderEvidenceText(original) != replay.RenderEvidenceText(replayed) {
			t.Errorf("重建会话在 as-of %d 的帧不一致", target)
		}
		assertFrameInvariants(t, rebuilt, row, replayed)
	}
}

func TestReplayNavigationAndTimeline(t *testing.T) {
	artifact := openSmoke(t)
	row := defaultReplayRow(t, artifact)
	session := openRealSession(t, artifact, row, 120, 8)
	first, last := session.FirstAsOf(), session.LastAsOf()
	if _, err := session.SeekIndex(first - 1); err == nil {
		t.Error("早于首条记录的 SeekIndex 应报错")
	}
	bars := session.Bars()
	if _, err := session.SeekTime(bars[0].End.Add(-time.Second)); err == nil {
		t.Error("早于首根 K 线的 SeekTime 应报错")
	}
	start, err := session.SeekIndex(first)
	if err != nil {
		t.Fatal(err)
	}
	if start.Cursor != first || !start.Initial || start.Transition {
		t.Errorf("首条记录应初始且无迁移：cursor=%d initial=%t transition=%t",
			start.Cursor, start.Initial, start.Transition)
	}
	end, err := session.SeekIndex(last)
	if err != nil {
		t.Fatal(err)
	}
	if end.Cursor != last || end.Initial {
		t.Errorf("末条记录光标为 %d，initial=%t", end.Cursor, end.Initial)
	}
	if clamped, err := session.SeekIndex(last + 1000); err != nil || clamped.Cursor != last {
		t.Errorf("超范围 SeekIndex 应钳制到末条记录：%+v（%v）", clamped, err)
	}
	if byTime, err := session.SeekTime(bars[len(bars)-1].End.Add(time.Hour)); err != nil || byTime.Cursor != last {
		t.Errorf("晚于全部 K 线的 SeekTime 应到末条记录：%+v（%v）", byTime, err)
	}
	targetIndex := first + (last-first)/2
	if targetIndex >= 0 && targetIndex < len(bars) {
		byTime, err := session.SeekTime(bars[targetIndex].End)
		if err != nil {
			t.Fatal(err)
		}
		if byTime.Cursor > targetIndex || byTime.Cursor < first {
			t.Errorf("SeekTime 返回光标 %d，超出 %d..%d", byTime.Cursor, first, targetIndex)
		}
		assertFrameInvariants(t, session, row, byTime)
	}

	if frame, err := session.StepBar(-1_000_000); err != nil || frame.Cursor != first {
		t.Errorf("StepBar 负向越界应停在首条：%+v（%v）", frame, err)
	}
	if frame, err := session.StepBar(1); err != nil {
		t.Fatal(err)
	} else if session.RecordCount() > 1 && frame.Cursor <= first {
		t.Errorf("StepBar 向前一步后光标仍为 %d", frame.Cursor)
	}
	if frame, err := session.StepBar(1_000_000); err != nil || frame.Cursor != last {
		t.Errorf("StepBar 正向越界应停在末条：%+v（%v）", frame, err)
	}

	if _, err := session.SeekIndex(first); err != nil {
		t.Fatal(err)
	}
	forward, err := session.StepTransition(1)
	if err != nil {
		t.Fatal(err)
	}
	if forward.Cursor > first && !forward.Transition {
		t.Errorf("StepTransition 正向移动到 %d 后应标记迁移", forward.Cursor)
	}
	if forward.Cursor != first {
		back, err := session.StepTransition(-1)
		if err != nil {
			t.Fatal(err)
		}
		if back.Cursor > forward.Cursor {
			t.Errorf("StepTransition 反向移动后光标增大：%d -> %d", forward.Cursor, back.Cursor)
		}
		if back.Cursor != forward.Cursor && !back.Transition {
			t.Errorf("StepTransition 反向移动到 %d 后应标记迁移", back.Cursor)
		}
	}

	frame := frameWithCandidates(t, session)
	if frame.Cursor != session.Cursor() {
		t.Fatalf("辅助查找改变了会话状态：%d 对 %d", frame.Cursor, session.Cursor())
	}
	selectedCandidate := frame.Candidates[0]
	timeline, err := session.CandidateTimeline(selectedCandidate.CandidateKey, replay.TimelineLookbackLimit)
	if err != nil {
		t.Fatal(err)
	}
	if len(timeline) == 0 {
		t.Fatal("当前存在的候选应有时间线")
	}
	for i, entry := range timeline {
		if entry.AsOfIndex > frame.Cursor || entry.AsOfIndex < first {
			t.Errorf("时间线条目 %d 的 as-of %d 越界", i, entry.AsOfIndex)
		}
		if i > 0 && entry.AsOfIndex <= timeline[i-1].AsOfIndex {
			t.Errorf("时间线 as-of 未严格递增：%d 后为 %d", timeline[i-1].AsOfIndex, entry.AsOfIndex)
		}
		if entry.Present && entry.Version == "" {
			t.Errorf("时间线条目 %d 标记存在但版本为空", i)
		}
		if !entry.Present && entry.Version != "" {
			t.Errorf("时间线条目 %d 标记缺失却有版本 %q", i, entry.Version)
		}
	}
	lastEntry := timeline[len(timeline)-1]
	if !lastEntry.Present || lastEntry.AsOfIndex != frame.Cursor ||
		lastEntry.Version != selectedCandidate.Version {
		t.Errorf("时间线末项 (%d, %q, %t) 与当前候选版本 %q 不匹配",
			lastEntry.AsOfIndex, lastEntry.Version, lastEntry.Present, selectedCandidate.Version)
	}
	if session.RecordCount() <= replay.TimelineLookbackLimit &&
		session.TimelineStartAsOf(replay.TimelineLookbackLimit) != -1 {
		t.Error("完整覆盖的时间线起点应为 -1")
	}
	if session.Cursor() > first && session.TimelineStartAsOf(1) != session.Cursor() {
		t.Errorf("单条回看的时间线起点应为当前光标 %d，实际为 %d",
			session.Cursor(), session.TimelineStartAsOf(1))
	}
	shortTimeline, err := session.CandidateTimeline(selectedCandidate.CandidateKey, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(shortTimeline) != 1 || shortTimeline[0].AsOfIndex != frame.Cursor {
		t.Errorf("单条回看时间线应只含当前光标：%v", shortTimeline)
	}
}

func frameWithCandidates(t *testing.T, session *replay.Session) *replay.Frame {
	t.Helper()
	frame, err := session.Frame()
	if err != nil {
		t.Fatal(err)
	}
	if len(frame.Candidates) > 0 {
		return frame
	}
	if _, err := session.SeekIndex(session.FirstAsOf()); err != nil {
		t.Fatal(err)
	}
	for step := 0; step < session.RecordCount(); step++ {
		frame, err = session.StepBar(1)
		if err != nil {
			t.Fatal(err)
		}
		if len(frame.Candidates) > 0 {
			return frame
		}
		if frame.Cursor == session.LastAsOf() {
			break
		}
	}
	t.Fatal("测试工件中没有任何包含候选的帧")
	return nil
}

func TestReplaySelectionAndCopyIsolation(t *testing.T) {
	artifact := openSmoke(t)
	row := defaultReplayRow(t, artifact)
	session := openRealSession(t, artifact, row, 120, 8)
	frame := frameWithCandidates(t, session)
	candidate := frame.Candidates[0]
	originalJSON := frame.ToSemanticJSON()
	originalSelected := candidate.Selected

	if _, err := session.Select(strconv.Itoa(len(frame.Candidates) + 1)); err == nil {
		t.Error("越界候选序号应报错")
	}
	if _, err := session.Select("0"); err == nil {
		t.Error("零序号候选应报错")
	}
	if _, err := session.Select("not-a-candidate-key"); err == nil {
		t.Error("未知候选键应报错")
	}
	if session.SelectedCandidate() != "" {
		t.Errorf("失败选择不应改变选中键，实际为 %q", session.SelectedCandidate())
	}
	afterErrors, err := session.Frame()
	if err != nil {
		t.Fatal(err)
	}
	if afterErrors.ToSemanticJSON() != originalJSON {
		t.Error("失败选择改变了当前帧")
	}

	byOrdinal, err := session.Select(strconv.Itoa(candidate.Ordinal + 1))
	if err != nil {
		t.Fatal(err)
	}
	if session.SelectedCandidate() != candidate.CandidateKey || byOrdinal.SelectedCandidate != candidate.CandidateKey {
		t.Errorf("按序号选择的候选键为 %q/%q，应为 %q",
			session.SelectedCandidate(), byOrdinal.SelectedCandidate, candidate.CandidateKey)
	}
	if frame.ToSemanticJSON() != originalJSON || frame.Candidates[0].Selected != originalSelected {
		t.Error("选择新候选修改了此前返回的帧")
	}
	byKey, err := session.Select(candidate.CandidateKey)
	if err != nil {
		t.Fatal(err)
	}
	if byOrdinal.ToSemanticJSON() != byKey.ToSemanticJSON() {
		t.Error("按序号选择与按键选择应得到相同帧")
	}
	selectedSnapshot := byKey.ToSemanticJSON()
	selectedJSONCount := 0
	for i, item := range byKey.Candidates {
		if item.Selected {
			selectedJSONCount++
			if item.CandidateKey != candidate.CandidateKey {
				t.Errorf("第 %d 个候选被错误标记为选中：%s", i, item.CandidateKey)
			}
			if !item.Overlayed {
				t.Error("选中候选应被叠加绘制")
			}
		}
	}
	if selectedJSONCount != 1 {
		t.Errorf("选中帧应有且仅有一个选中候选，实际为 %d", selectedJSONCount)
	}
	if _, err := session.Select(candidate.CandidateKey); err != nil {
		t.Fatal(err)
	}
	if byOrdinal.ToSemanticJSON() != selectedSnapshot {
		t.Error("重复选择同一候选修改了先前选中的帧")
	}
	cleared, err := session.ClearSelection()
	if err != nil {
		t.Fatal(err)
	}
	if session.SelectedCandidate() != "" || cleared.SelectedCandidate != "" {
		t.Errorf("清除选择后选中键仍为 %q/%q", session.SelectedCandidate(), cleared.SelectedCandidate)
	}
	for _, item := range cleared.Candidates {
		if item.Selected {
			t.Errorf("清除选择后候选 %s 仍标记选中", item.CandidateKey)
		}
	}
	if cleared.ToSemanticJSON() != originalJSON {
		t.Error("清除选择后应恢复到原始帧内容")
	}
	if byOrdinal.ToSemanticJSON() != selectedSnapshot {
		t.Error("清除选择修改了先前返回的选中帧")
	}
}

func TestReplayChartModelProperties(t *testing.T) {
	artifact := openSmoke(t)
	row := defaultReplayRow(t, artifact)
	session := openRealSession(t, artifact, row, 120, 8)
	frame := frameWithCandidates(t, session)
	selected, err := session.Select(frame.Candidates[0].CandidateKey)
	if err != nil {
		t.Fatal(err)
	}
	frame = selected
	frameJSON := frame.ToSemanticJSON()
	bars := session.Bars()

	model, err := replay.BuildReplayChartModel(frame, bars)
	if err != nil {
		t.Fatal(err)
	}
	if frame.ToSemanticJSON() != frameJSON {
		t.Error("构建图表模型修改了帧")
	}
	if model.WindowStart != frame.WindowStart {
		t.Errorf("模型窗口起点为 %d，帧为 %d", model.WindowStart, frame.WindowStart)
	}
	if !strings.Contains(model.Title, row.Key) ||
		!strings.Contains(model.Title, "bar "+strconv.Itoa(frame.Cursor)) ||
		!strings.Contains(model.Title, frame.AsOfTime) ||
		!strings.Contains(model.Title, frame.Status) ||
		!strings.Contains(model.Title, fmt.Sprintf("%d candidate(s)", len(frame.Candidates))) {
		t.Errorf("模型标题缺少帧元数据：%q", model.Title)
	}
	if frame.Direction != "" && !strings.Contains(model.Title, frame.Direction) {
		t.Errorf("模型标题缺少方向 %q：%q", frame.Direction, model.Title)
	}
	if frame.Truncated > 0 && !strings.Contains(model.Title, fmt.Sprintf(", %d not drawn", frame.Truncated)) {
		t.Errorf("模型标题缺少截断提示：%q", model.Title)
	}
	wantCandles := frame.Cursor - frame.WindowStart + 1
	if len(model.Candles) != wantCandles {
		t.Fatalf("模型 K 线数为 %d，应为 %d", len(model.Candles), wantCandles)
	}
	if len(model.Bars) != wantCandles {
		t.Errorf("模型携带的 K 线数为 %d，应为 %d", len(model.Bars), wantCandles)
	}
	parse := func(text, label string) float64 {
		value, err := strconv.ParseFloat(text, 64)
		if err != nil {
			t.Fatalf("%s 无法解析：%q", label, text)
		}
		return value
	}
	for i, candle := range model.Candles {
		bar := bars[frame.WindowStart+i]
		if candle.Open != parse(bar.Open, "open") || candle.High != parse(bar.High, "high") ||
			candle.Low != parse(bar.Low, "low") || candle.Close != parse(bar.Close, "close") ||
			candle.Volume != parse(bar.Volume, "volume") {
			t.Errorf("模型第 %d 根 K 线与源数据不一致", i)
		}
		if candle.Low < model.AxisLow || candle.High > model.AxisHigh {
			t.Errorf("模型第 %d 根 K 线超出轴范围 %v..%v", i, model.AxisLow, model.AxisHigh)
		}
	}
	frameLow, frameHigh := parse(frame.Axis.Low, "轴下限"), parse(frame.Axis.High, "轴上限")
	if model.AxisLow > frameLow || model.AxisHigh < frameHigh || model.AxisLow >= model.AxisHigh {
		t.Errorf("模型轴 %v..%v 未包络帧轴 %v..%v", model.AxisLow, model.AxisHigh, frameLow, frameHigh)
	}
	if frameHigh > frameLow {
		margin := (frameHigh - frameLow) * 0.04
		tolerance := math.Max(1, math.Abs(frameHigh)) * 1e-9
		if math.Abs((frameLow-model.AxisLow)-margin) > tolerance ||
			math.Abs((model.AxisHigh-frameHigh)-margin) > tolerance {
			t.Errorf("模型轴留白不对称：%v..%v 对帧轴 %v..%v", model.AxisLow, model.AxisHigh, frameLow, frameHigh)
		}
	}
	wantLayers := 3 + frame.Overlayed
	if len(model.Layers) != wantLayers {
		t.Fatalf("模型图层数为 %d，应为 %d", len(model.Layers), wantLayers)
	}
	pivotLayer, confirmationLayer := model.Layers[0], model.Layers[1]
	if pivotLayer.Name != "Confirmed pivots" || pivotLayer.Candidate != -1 || pivotLayer.Width != 1 {
		t.Errorf("枢轴层元数据无效：%+v", pivotLayer)
	}
	if confirmationLayer.Name != "Confirmation bars (cN = pivot N confirmed)" ||
		confirmationLayer.Candidate != -1 || confirmationLayer.Width != 0.5 {
		t.Errorf("确认层元数据无效：%+v", confirmationLayer)
	}
	offset := frame.WindowStart
	inWindowPivots := 0
	confirmationCount := 0
	pivotPointIndex := 0
	for _, pivot := range frame.Pivots {
		if pivot.InWindow {
			prefix, placement := "L", charting.LabelBelow
			if pivot.Type == "HIGH" {
				prefix, placement = "H", charting.LabelAbove
			}
			if inWindowPivots >= len(pivotLayer.Labels) || inWindowPivots >= len(pivotLayer.Line) {
				t.Errorf("枢轴层缺少窗口内枢轴 %d 的标注或折线点", pivot.Index)
			} else {
				label := pivotLayer.Labels[inWindowPivots]
				point := pivotLayer.Line[inWindowPivots]
				wantY := parse(pivot.Price, "枢轴价格")
				if label.BarIndex != pivot.Index-offset || label.Y != wantY ||
					label.Text != prefix+strconv.Itoa(pivot.Index) ||
					label.Placement != placement || label.Color.A != 0xFF {
					t.Errorf("枢轴标注与帧不一致：%+v", label)
				}
				if point.BarIndex != label.BarIndex || point.Y != wantY {
					t.Errorf("枢轴折线点与标注不一致：%+v 对 %+v", point, label)
				}
				pivotPointIndex++
			}
			inWindowPivots++
		}
		if pivot.ConfirmationIndex >= offset {
			if confirmationCount >= len(confirmationLayer.Labels) {
				t.Errorf("确认层缺少枢轴 %d 的确认标注", pivot.Index)
			} else {
				label := confirmationLayer.Labels[confirmationCount]
				wantY := parse(bars[pivot.ConfirmationIndex].Close, "确认 K 线收盘价")
				if label.BarIndex != pivot.ConfirmationIndex-offset || label.Y != wantY ||
					label.Text != "c"+strconv.Itoa(pivot.Index) ||
					label.Placement != charting.LabelCenter || label.Color.A != 0xFF {
					t.Errorf("确认标注与帧不一致：%+v", label)
				}
			}
			confirmationCount++
		}
	}
	if len(pivotLayer.Labels) != inWindowPivots || len(pivotLayer.Line) != pivotPointIndex ||
		pivotPointIndex != inWindowPivots {
		t.Errorf("枢轴层数量不守恒：labels=%d line=%d pivots=%d",
			len(pivotLayer.Labels), len(pivotLayer.Line), inWindowPivots)
	}
	if len(confirmationLayer.Labels) != confirmationCount {
		t.Errorf("确认层标注数为 %d，应为 %d", len(confirmationLayer.Labels), confirmationCount)
	}
	candidateLayerIndex := 2
	for _, candidate := range frame.Candidates {
		if !candidate.Overlayed {
			continue
		}
		layer := model.Layers[candidateLayerIndex]
		candidateLayerIndex++
		shortKey := candidate.CandidateKey
		if len(shortKey) > 8 {
			shortKey = shortKey[:8]
		}
		wantWidth := 1.6
		if candidate.Selected {
			wantWidth = 3.0
		}
		wantName := "#" + strconv.Itoa(candidate.Ordinal+1) + " " + shortKey + " " + candidate.Direction
		if layer.Name != wantName || layer.Candidate != candidate.Ordinal ||
			layer.Width != wantWidth || layer.Color.A != 0xFF {
			t.Errorf("候选图层与帧不一致：%+v，期望名称 %q 宽度 %v", layer, wantName, wantWidth)
		}
		visiblePoints := 0
		for _, point := range candidate.Placement {
			if point.InWindow {
				visiblePoints++
			}
		}
		if len(layer.Labels) != visiblePoints || len(layer.Line) != visiblePoints {
			t.Errorf("候选图层 %s 点数为 labels=%d line=%d，窗口内放置点为 %d",
				layer.Name, len(layer.Labels), len(layer.Line), visiblePoints)
		}
		marker := "#" + strconv.Itoa(candidate.Ordinal+1)
		if candidate.Selected {
			marker += "*"
		}
		for i := range min(len(layer.Labels), len(layer.Line)) {
			label, point := layer.Labels[i], layer.Line[i]
			if label.BarIndex != point.BarIndex || label.Y != point.Y || label.Text != marker {
				t.Errorf("候选图层 %s 的标注与折线点不一致：%+v 对 %+v", layer.Name, label, point)
			}
			if label.BarIndex < 0 || label.BarIndex >= len(model.Candles) {
				t.Errorf("候选图层 %s 的 BarIndex 越界：%d", layer.Name, label.BarIndex)
			}
			if label.Color != layer.Color || label.Color.A != 0xFF {
				t.Errorf("候选图层 %s 标注颜色与图层不一致", layer.Name)
			}
		}
	}
	asOfLayer := model.Layers[len(model.Layers)-1]
	if asOfLayer.Name != "As-of bar" || asOfLayer.Candidate != -1 || asOfLayer.Width != 0.5 {
		t.Errorf("as-of 图层元数据无效：%+v", asOfLayer)
	}
	if len(asOfLayer.Labels) != 1 {
		t.Fatalf("as-of 图层应有 1 个标注，实际为 %d", len(asOfLayer.Labels))
	}
	asOfLabel := asOfLayer.Labels[0]
	if asOfLabel.BarIndex != frame.Cursor-offset ||
		asOfLabel.Text != "as-of "+strconv.Itoa(frame.Cursor) ||
		asOfLabel.Placement != charting.LabelAbove ||
		asOfLabel.Y != model.Candles[len(model.Candles)-1].High ||
		asOfLabel.Color.A != 0xFF {
		t.Errorf("as-of 标注与帧不一致：%+v", asOfLabel)
	}

	rebuilt, err := replay.BuildReplayChartModel(frame, bars)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(model, rebuilt) {
		t.Error("重新构建的图表模型不一致")
	}
	firstPNG, err := model.RenderReplayChartPNG()
	if err != nil {
		t.Fatal(err)
	}
	if len(firstPNG) == 0 || !bytes.HasPrefix(firstPNG, []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatalf("重放图表输出不是有效 PNG：%d 字节", len(firstPNG))
	}
	config, err := png.DecodeConfig(bytes.NewReader(firstPNG))
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		t.Errorf("PNG 尺寸无效：%+v（%v）", config, err)
	}
	secondPNG, err := model.RenderReplayChartPNG()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(firstPNG, secondPNG) {
		t.Error("同一图表模型重复渲染的 PNG 不一致")
	}
}

func TestReplayCorruptBundleRejected(t *testing.T) {
	dir := t.TempDir()
	comparisons, err := os.ReadFile(filepath.Join("testdata", "smoke", "comparisons.csv"))
	if err != nil {
		t.Fatal(err)
	}
	runJSON, err := os.ReadFile(filepath.Join("testdata", "smoke", "run.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "comparisons.csv"), comparisons, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "run.json"), runJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := replay.OpenArtifact(dir); err != nil {
		t.Fatalf("合法的 run.json 与 comparisons.csv 应当能打开：%v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "comparisons.csv"),
		append(append([]byte{}, comparisons...), '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := replay.OpenArtifact(dir); err == nil {
		t.Fatal("追加字节后的 comparisons.csv 应当校验失败")
	}
	if err := os.WriteFile(filepath.Join(dir, "comparisons.csv"), comparisons, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "run.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := replay.OpenArtifact(dir); err == nil {
		t.Fatal("损坏的 run.json 应当校验失败")
	}
}
