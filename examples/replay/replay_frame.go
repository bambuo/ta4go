package replay

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/shopspring/decimal"
)

// FramePivot 是光标处可见的枢轴点。
type FramePivot struct {
	Index             int
	Price             string
	Type              string
	ConfirmationIndex int
	NewlyConfirmed    bool
	InWindow          bool
}

// FramePoint 是候选者的一个端点。
type FramePoint struct {
	Index    int
	Price    string
	Type     string
	InWindow bool
}

// FrameRule 是一条已记录的规则评估。
type FrameRule struct {
	ID           string
	State        string
	Score        string
	Observations []string
	Explanation  string
}

// FrameCandidate 是光标处保留的一个备选项。
type FrameCandidate struct {
	Ordinal      int
	CandidateKey string
	Version      string
	Direction    string
	Placement    []FramePoint
	Rules        []FrameRule
	Overlayed    bool
	Selected     bool
}

// FrameAxis 是仅来自可见窗口的价格范围。
type FrameAxis struct {
	Low, High string
}

// Frame 是一个重放光标观察到的不可变语义状态。
type Frame struct {
	ComparisonKey     string
	Family            Family
	ActiveRules       []string
	Cursor            int
	AsOfTime          string
	Kind              string
	Status            string
	Direction         string
	WindowStart       int
	Pivots            []FramePivot
	Candidates        []FrameCandidate
	Labels            []string
	OverlayCap        int
	Overlayed         int
	Truncated         int
	Axis              FrameAxis
	SuppressedFuture  int
	ClippedPoints     int
	Initial           bool
	Transition        bool
	SelectedCandidate string
	RuleEvidenceHint  string
}

// ProjectFrame 把已记录的记录投影为一个帧。
func ProjectFrame(comparisonKey string, family Family, activeRules []string, record JSONValue,
	bars []PriceBar, initial, transition bool, selected string, window, cap int,
	ruleEvidenceHint string, firstBar int) (*Frame, error) {
	if initial && transition {
		return nil, fmt.Errorf("初始记录没有前驱，不能是过渡")
	}
	if window < 1 || cap < 1 {
		return nil, fmt.Errorf("窗口和叠加上限必须为正")
	}
	cursor, err := record.Get("asOfIndex").Int()
	if err != nil {
		return nil, corrupt("", 0, "asOfIndex 不是精确整数")
	}
	if cursor >= len(bars) || cursor < firstBar {
		return nil, artifactError("追踪流记录 as-of %d 但保留的价格 K 线到 %d 结束；数据包不一致。请重新生成运行。",
			cursor, len(bars)-1)
	}
	windowStart := max(firstBar, cursor-window+1)
	suppressed := 0
	pivots := make([]FramePivot, 0, 8)
	rejected := map[int]bool{}
	for _, element := range record.Get("pivots").Items() {
		index, _ := element.Get("index").Int()
		confirmation, _ := element.Get("confirmationIndex").Int()
		if index > cursor || confirmation > cursor {
			suppressed++
			rejected[index] = true
			continue
		}
		pivots = append(pivots, FramePivot{Index: index, Price: jsonText(element, "price"),
			Type: jsonText(element, "type"), ConfirmationIndex: confirmation,
			NewlyConfirmed: confirmation == cursor, InWindow: index >= windowStart})
	}
	rawCandidates := record.Get("candidates")
	overlaySlots := computeOverlaySlots(rawCandidates, selected, cap)
	slotSet := map[int]bool{}
	for _, slot := range overlaySlots {
		slotSet[slot] = true
	}
	clipped := 0
	candidates := make([]FrameCandidate, 0, len(rawCandidates.Items()))
	for ordinal, element := range rawCandidates.Items() {
		overlay := slotSet[ordinal]
		placement := make([]FramePoint, 0, 8)
		for _, point := range element.Get("placement").Items() {
			index, _ := point.Get("index").Int()
			if index > cursor || rejected[index] {
				suppressed++
				continue
			}
			inWindow := index >= windowStart
			if overlay && !inWindow {
				clipped++
			}
			placement = append(placement, FramePoint{Index: index, Price: jsonText(point, "price"),
				Type: jsonText(point, "type"), InWindow: inWindow})
		}
		rules := make([]FrameRule, 0, 4)
		for _, rule := range element.Get("rules").Items() {
			observations := make([]string, 0, 4)
			for _, observation := range rule.Get("observations").Items() {
				observations = append(observations, observation.String())
			}
			score := ""
			if value := rule.Get("score"); value.Kind() == JSONNumber {
				score = value.NumberText()
			}
			rules = append(rules, FrameRule{ID: jsonText(rule, "id"), State: jsonText(rule, "state"),
				Score: score, Observations: observations, Explanation: jsonText(rule, "explanation")})
		}
		key := jsonText(element, "candidateKey")
		candidates = append(candidates, FrameCandidate{Ordinal: ordinal, CandidateKey: key,
			Version: jsonText(element, "version"), Direction: jsonText(element, "direction"),
			Placement: placement, Rules: rules, Overlayed: overlay, Selected: key == selected})
	}
	labels := make([]string, 0, 4)
	for _, label := range record.Get("labels").Items() {
		labels = append(labels, label.String())
	}
	axis, err := frameAxis(bars, windowStart, cursor, pivots, candidates)
	if err != nil {
		return nil, err
	}
	return &Frame{ComparisonKey: comparisonKey, Family: family, ActiveRules: activeRules, Cursor: cursor,
		AsOfTime: jsonText(record, "asOfTime"), Kind: jsonText(record, "kind"),
		Status: jsonText(record, "status"), Direction: jsonText(record, "direction"),
		WindowStart: windowStart, Pivots: pivots, Candidates: candidates, Labels: labels,
		OverlayCap: cap, Overlayed: len(overlaySlots), Truncated: len(rawCandidates.Items()) - len(overlaySlots),
		Axis: axis, SuppressedFuture: suppressed, ClippedPoints: clipped, Initial: initial,
		Transition: transition, SelectedCandidate: selected, RuleEvidenceHint: ruleEvidenceHint}, nil
}

// computeOverlaySlots 先选中的候选者优先，然后按记录顺序填满上限。
func computeOverlaySlots(candidates JSONValue, selected string, cap int) []int {
	slots := make([]int, 0, cap)
	items := candidates.Items()
	for i := 0; i < len(items) && len(slots) < cap; i++ {
		if jsonText(items[i], "candidateKey") == selected {
			slots = append(slots, i)
		}
	}
	for i := 0; i < len(items) && len(slots) < cap; i++ {
		contains := slices.Contains(slots, i)
		if !contains {
			slots = append(slots, i)
		}
	}
	return slots
}

func frameAxis(bars []PriceBar, from, to int, pivots []FramePivot, candidates []FrameCandidate) (FrameAxis, error) {
	low, high := decimal.Zero, decimal.Zero
	first := true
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
	for i := from; i <= to; i++ {
		barLow, errLow := decimal.NewFromString(bars[i].Low)
		barHigh, errHigh := decimal.NewFromString(bars[i].High)
		if errLow != nil || errHigh != nil {
			return FrameAxis{}, artifactError("价格 K 线的 low/high 不是有效数字")
		}
		consider(barLow)
		consider(barHigh)
	}
	for _, pivot := range pivots {
		if pivot.InWindow {
			value, err := decimal.NewFromString(pivot.Price)
			if err != nil {
				return FrameAxis{}, artifactError("枢轴价格不是有效数字")
			}
			consider(value)
		}
	}
	for _, candidate := range candidates {
		if !candidate.Overlayed {
			continue
		}
		for _, point := range candidate.Placement {
			if point.InWindow {
				value, err := decimal.NewFromString(point.Price)
				if err != nil {
					return FrameAxis{}, artifactError("叠加点价格不是有效数字")
				}
				consider(value)
			}
		}
	}
	return FrameAxis{Low: low.String(), High: high.String()}, nil
}

// Candidate 返回该键在当前光标处的候选。
func (f *Frame) Candidate(candidateKey string) (FrameCandidate, bool) {
	for _, candidate := range f.Candidates {
		if candidate.CandidateKey == candidateKey {
			return candidate, true
		}
	}
	return FrameCandidate{}, false
}

// ToSemanticJSON 以固定的字段顺序序列化帧，相等的帧在字节层面一致。
func (f *Frame) ToSemanticJSON() string {
	root := JSONObjectFromPairs(
		"schema", "elliott-replay-frame/1",
		"comparisonKey", f.ComparisonKey,
		"family", JSONObjectFromPairs(
			"section", f.Family.Section,
			"mode", f.Family.Mode,
			"grammar", f.Family.Grammar,
			"detector", f.Family.Detector,
			"partition", f.Family.Partition),
		"activeRules", stringArray(f.ActiveRules),
		"cursor", f.Cursor,
		"asOfTime", f.AsOfTime,
		"kind", f.Kind,
		"status", f.Status,
		"direction", f.Direction,
		"initial", f.Initial,
		"transition", f.Transition,
		"window", JSONObjectFromPairs("start", f.WindowStart, "end", f.Cursor),
		"axis", JSONObjectFromPairs("low", f.Axis.Low, "high", f.Axis.High),
	)
	pivotArray := JSONArrayOf()
	for _, pivot := range f.Pivots {
		pivotArray.Append(JSONObjectFromPairs(
			"index", pivot.Index,
			"price", pivot.Price,
			"type", pivot.Type,
			"confirmationIndex", pivot.ConfirmationIndex,
			"newlyConfirmed", pivot.NewlyConfirmed,
			"inWindow", pivot.InWindow))
	}
	root.Set("pivots", pivotArray)
	root.Set("overlay", JSONObjectFromPairs(
		"cap", f.OverlayCap,
		"total", len(f.Candidates),
		"drawn", f.Overlayed,
		"truncated", f.Truncated,
		"clippedPoints", f.ClippedPoints))
	root.Set("selectedCandidate", anyToJSON(f.SelectedCandidate))
	candidateArray := JSONArrayOf()
	for _, candidate := range f.Candidates {
		candidateArray.Append(f.candidateJSON(candidate))
	}
	root.Set("candidates", candidateArray)
	root.Set("labels", stringArray(f.Labels))
	root.Set("suppressedFuture", anyToJSON(f.SuppressedFuture))
	root.Set("ruleEvidenceHint", anyToJSON(f.RuleEvidenceHint))
	return root.GsonPretty()
}

func (f *Frame) candidateJSON(candidate FrameCandidate) JSONValue {
	object := JSONObjectFromPairs(
		"ordinal", candidate.Ordinal,
		"candidateKey", candidate.CandidateKey,
		"version", candidate.Version,
		"direction", candidate.Direction,
		"overlayed", candidate.Overlayed,
		"selected", candidate.Selected)
	placement := JSONArrayOf()
	for _, point := range candidate.Placement {
		placement.Append(JSONObjectFromPairs(
			"index", point.Index,
			"price", point.Price,
			"type", point.Type,
			"inWindow", point.InWindow))
	}
	object.Set("placement", placement)
	rules := JSONArrayOf()
	for _, rule := range candidate.Rules {
		rules.Append(JSONObjectFromPairs(
			"id", rule.ID,
			"state", rule.State,
			"score", rule.Score,
			"observations", stringArray(rule.Observations),
			"explanation", rule.Explanation))
	}
	object.Set("rules", rules)
	return object
}

func stringArray(values []string) JSONValue {
	array := JSONArrayOf()
	for _, value := range values {
		array.Append(anyToJSON(value))
	}
	return array
}

// Digest 返回语义 JSON 的 SHA-256。
func (f *Frame) Digest() string {
	return SHA256Hex([]byte(f.ToSemanticJSON()))
}

// plainInt 提供帧内数字的稳定文本。
func plainInt(value int) string { return strconv.Itoa(value) }
