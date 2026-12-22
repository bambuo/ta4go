package elliottwave

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/biuware/ta4go"
)

const (
	DefaultAnchorRegistryResource = "ta4jexamples/analysis/elliottwave/backtest/BTC-anchor-registry-v2.json"
	ElliottBTCAnchorResource      = "TradingView-INDEX_BTCUSD-PT1D-20091005_20260306.json"
)

// ElliottAnchorType 表示锚点是局部高点还是低点。
type ElliottAnchorType uint8

const (
	ElliottAnchorTop ElliottAnchorType = iota
	ElliottAnchorBottom
)

func (t ElliottAnchorType) String() string {
	if t == ElliottAnchorTop {
		return "TOP"
	}
	return "BOTTOM"
}

func parseElliottAnchorType(value string) (ElliottAnchorType, error) {
	switch strings.TrimSpace(value) {
	case "TOP":
		return ElliottAnchorTop, nil
	case "BOTTOM":
		return ElliottAnchorBottom, nil
	default:
		return 0, fmt.Errorf("未知锚点类型 %q", value)
	}
}

// ElliottAnchorPartition 表示锚点用于验证还是保留测试。
type ElliottAnchorPartition uint8

const (
	ElliottAnchorValidation ElliottAnchorPartition = iota
	ElliottAnchorHoldout
)

func (p ElliottAnchorPartition) String() string {
	if p == ElliottAnchorValidation {
		return "VALIDATION"
	}
	return "HOLDOUT"
}

// AnchorSpec 是注册表文件中不可变的日历窗口规范。
type AnchorSpec struct {
	ID             string
	Label          string
	Kind           ElliottAnchorType
	WindowStart    time.Time
	WindowEnd      time.Time
	ExpectedPhases []ta.ElliottPhase
	Source         string
	Notes          string
}

func newAnchorSpec(spec AnchorSpec) (AnchorSpec, error) {
	if strings.TrimSpace(spec.ID) == "" || strings.TrimSpace(spec.Label) == "" ||
		strings.TrimSpace(spec.Source) == "" {
		return AnchorSpec{}, errors.New("锚点标识、标签和来源均不能为空")
	}
	if spec.WindowStart.IsZero() || spec.WindowEnd.IsZero() {
		return AnchorSpec{}, errors.New("锚点窗口时间不能为空")
	}
	if spec.WindowEnd.Before(spec.WindowStart) {
		return AnchorSpec{}, errors.New("锚点窗口结束时间不能早于开始时间")
	}
	phases := slices.Clone(spec.ExpectedPhases)
	if len(phases) == 0 {
		return AnchorSpec{}, errors.New("锚点预期阶段不能为空")
	}
	slices.Sort(phases)
	phases = slices.Compact(phases)
	spec.ExpectedPhases = phases
	spec.Notes = strings.TrimSpace(spec.Notes)
	return spec, nil
}

// ResolvedAnchor 是将日历窗口解析到具体 K 线极值后的锚点。
type ResolvedAnchor struct {
	Spec          AnchorSpec
	DecisionIndex int
	ResolvedTime  time.Time
	ResolvedPrice float64
	Partition     ElliottAnchorPartition
}

// AnchorRegistryDocument 是锚点注册表加载的文档结构。
type AnchorRegistryDocument struct {
	RegistryID      string
	DatasetResource string
	Provenance      string
	Anchors         []AnchorSpec
}

type anchorRegistryJSON struct {
	RegistryID      string `json:"registryId"`
	DatasetResource string `json:"datasetResource"`
	Provenance      string `json:"provenance"`
	Anchors         []struct {
		ID             string   `json:"id"`
		Label          string   `json:"label"`
		Kind           string   `json:"kind"`
		WindowStart    string   `json:"windowStart"`
		WindowEnd      string   `json:"windowEnd"`
		ExpectedPhases []string `json:"expectedPhases"`
		Source         string   `json:"source"`
		Notes          string   `json:"notes"`
	} `json:"anchors"`
}

func parseElliottPhaseName(value string) (ta.ElliottPhase, error) {
	switch strings.TrimSpace(value) {
	case "NONE":
		return ta.ElliottNone, nil
	case "WAVE1":
		return ta.ElliottWave1, nil
	case "WAVE2":
		return ta.ElliottWave2, nil
	case "WAVE3":
		return ta.ElliottWave3, nil
	case "WAVE4":
		return ta.ElliottWave4, nil
	case "WAVE5":
		return ta.ElliottWave5, nil
	case "CORRECTIVE_A":
		return ta.ElliottCorrectiveA, nil
	case "CORRECTIVE_B":
		return ta.ElliottCorrectiveB, nil
	case "CORRECTIVE_C":
		return ta.ElliottCorrectiveC, nil
	default:
		return ta.ElliottNone, fmt.Errorf("未知 Elliott 阶段 %q", value)
	}
}

// LoadAnchorRegistry 从文件系统读取并校验锚点注册表 JSON。
func LoadAnchorRegistry(path string) (*AnchorRegistryDocument, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取锚点注册表失败：%w", err)
	}
	var raw anchorRegistryJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("解析锚点注册表失败：%w", err)
	}
	if strings.TrimSpace(raw.RegistryID) == "" || strings.TrimSpace(raw.DatasetResource) == "" ||
		strings.TrimSpace(raw.Provenance) == "" {
		return nil, errors.New("锚点注册表缺少标识、数据集或来源")
	}
	if raw.Anchors == nil {
		return nil, errors.New("锚点注册表缺少 anchors")
	}
	specs := make([]AnchorSpec, 0, len(raw.Anchors))
	for index, item := range raw.Anchors {
		kind, err := parseElliottAnchorType(item.Kind)
		if err != nil {
			return nil, fmt.Errorf("第 %d 个锚点 %s：%w", index, item.ID, err)
		}
		start, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(item.WindowStart))
		if err != nil {
			return nil, fmt.Errorf("锚点 %s 的 windowStart 无效：%w", item.ID, err)
		}
		end, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(item.WindowEnd))
		if err != nil {
			return nil, fmt.Errorf("锚点 %s 的 windowEnd 无效：%w", item.ID, err)
		}
		phases := make([]ta.ElliottPhase, 0, len(item.ExpectedPhases))
		for _, phaseName := range item.ExpectedPhases {
			phase, err := parseElliottPhaseName(phaseName)
			if err != nil {
				return nil, fmt.Errorf("锚点 %s：%w", item.ID, err)
			}
			phases = append(phases, phase)
		}
		spec, err := newAnchorSpec(AnchorSpec{
			ID: item.ID, Label: item.Label, Kind: kind, WindowStart: start, WindowEnd: end,
			ExpectedPhases: phases, Source: item.Source, Notes: item.Notes,
		})
		if err != nil {
			return nil, fmt.Errorf("第 %d 个锚点无效：%w", index, err)
		}
		specs = append(specs, spec)
	}
	if len(specs) == 0 {
		return nil, errors.New("锚点注册表不能为空")
	}
	slices.SortStableFunc(specs, func(left, right AnchorSpec) int { return left.WindowStart.Compare(right.WindowStart) })
	return &AnchorRegistryDocument{
		RegistryID: raw.RegistryID, DatasetResource: raw.DatasetResource, Provenance: raw.Provenance, Anchors: specs,
	}, nil
}

func anchorPriceFor(bar ta.Bar, kind ElliottAnchorType) float64 {
	var value float64
	if kind == ElliottAnchorTop {
		value = bar.High.Float64()
	} else {
		value = bar.Low.Float64()
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		value = bar.Close.Float64()
	}
	return value
}

func compareDouble(left, right float64) int {
	if left < right {
		return -1
	}
	if left > right {
		return 1
	}
	leftBits, rightBits := math.Float64bits(left), math.Float64bits(right)
	if leftBits == rightBits {
		return 0
	}
	if leftBits&(1<<63) != 0 {
		return -1
	}
	return 1
}

func resolveAnchor(series *ta.Series, spec AnchorSpec) (ResolvedAnchor, error) {
	midpointMillis := spec.WindowStart.UnixMilli() + (spec.WindowEnd.UnixMilli()-spec.WindowStart.UnixMilli())/2
	bestIndex := -1
	bestPrice := math.Inf(1)
	if spec.Kind == ElliottAnchorTop {
		bestPrice = math.Inf(-1)
	}
	bestDistance := int64(math.MaxInt64)
	foundBar, foundValid := false, false
	for index := range series.Len() {
		bar := series.Bar(index)
		end := bar.End.UTC()
		if end.Before(spec.WindowStart) || end.After(spec.WindowEnd) {
			continue
		}
		foundBar = true
		candidate := anchorPriceFor(bar, spec.Kind)
		if math.IsNaN(candidate) || math.IsInf(candidate, 0) {
			continue
		}
		foundValid = true
		distance := end.UnixMilli() - midpointMillis
		if distance < 0 {
			distance = -distance
		}
		better := candidate < bestPrice
		if spec.Kind == ElliottAnchorTop {
			better = candidate > bestPrice
		}
		if bestIndex < 0 || better || compareDouble(candidate, bestPrice) == 0 &&
			(distance < bestDistance || distance == bestDistance && index < bestIndex) {
			bestIndex, bestPrice, bestDistance = index, candidate, distance
		}
	}
	if bestIndex < 0 {
		if !foundBar {
			return ResolvedAnchor{}, fmt.Errorf("锚点窗口 %s 内没有 K 线", spec.ID)
		}
		if !foundValid {
			return ResolvedAnchor{}, fmt.Errorf("锚点窗口 %s 内没有有限的%s价格", spec.ID, spec.Kind)
		}
		return ResolvedAnchor{}, fmt.Errorf("锚点窗口 %s 解析失败", spec.ID)
	}
	return ResolvedAnchor{
		Spec: spec, DecisionIndex: bestIndex, ResolvedTime: series.Bar(bestIndex).End.UTC(),
		ResolvedPrice: bestPrice, Partition: ElliottAnchorValidation,
	}, nil
}

// Resolve 将全部规范匹配到行情，并把尾部指定数量的锚点划入保留集。
func (r *AnchorRegistryDocument) Resolve(series *ta.Series, holdoutCount int) ([]ResolvedAnchor, error) {
	if series == nil || series.Len() == 0 {
		return nil, errors.New("解析锚点需要有效行情")
	}
	if holdoutCount < 0 || holdoutCount > len(r.Anchors) {
		return nil, fmt.Errorf("holdoutCount 必须位于 0 和 %d 之间", len(r.Anchors))
	}
	resolved := make([]ResolvedAnchor, len(r.Anchors))
	for i, spec := range r.Anchors {
		anchor, err := resolveAnchor(series, spec)
		if err != nil {
			return nil, err
		}
		resolved[i] = anchor
	}
	slices.SortStableFunc(resolved, func(left, right ResolvedAnchor) int { return left.ResolvedTime.Compare(right.ResolvedTime) })
	cutoff := len(resolved) - holdoutCount
	for i := range resolved {
		if i >= cutoff {
			resolved[i].Partition = ElliottAnchorHoldout
		}
	}
	return resolved, nil
}

// Anchor 是已附加容差、预期阶段、分区和来源的运行时锚点。
type Anchor struct {
	ID              string
	Type            ElliottAnchorType
	At              time.Time
	ToleranceBefore time.Duration
	ToleranceAfter  time.Duration
	ExpectedPhases  []ta.ElliottPhase
	Partition       ElliottAnchorPartition
	Provenance      string
}

// AnchorRegistry 保存校准研究使用的已解析锚点集合。
type AnchorRegistry struct {
	Version         string
	DatasetResource string
	Provenance      string
	Anchors         []Anchor
}

const defaultBitcoinHoldoutAnchors = 2

// DefaultBitcoinAnchorRegistry 加载锁定注册表并针对给定 BTC 行情确定性解析。
func DefaultBitcoinAnchorRegistry(series *ta.Series) (AnchorRegistry, error) {
	resource, err := resolveExampleResource(DefaultAnchorRegistryResource)
	if err != nil {
		return AnchorRegistry{}, err
	}
	document, err := LoadAnchorRegistry(resource)
	if err != nil {
		return AnchorRegistry{}, err
	}
	return resolveDefaultAnchors(document, series)
}

func resolveDefaultAnchors(document *AnchorRegistryDocument, series *ta.Series) (AnchorRegistry, error) {
	resolved, err := document.Resolve(series, defaultBitcoinHoldoutAnchors)
	if err != nil {
		return AnchorRegistry{}, err
	}
	anchors := make([]Anchor, len(resolved))
	for i, item := range resolved {
		spec := item.Spec
		provenance := spec.Source
		if strings.TrimSpace(spec.Notes) != "" {
			provenance += " " + strings.TrimSpace(spec.Notes)
		}
		anchors[i] = Anchor{
			ID: spec.ID, Type: spec.Kind, At: item.ResolvedTime,
			ToleranceBefore: item.ResolvedTime.Sub(spec.WindowStart), ToleranceAfter: spec.WindowEnd.Sub(item.ResolvedTime),
			ExpectedPhases: slices.Clone(spec.ExpectedPhases), Partition: item.Partition, Provenance: provenance,
		}
	}
	return AnchorRegistry{
		Version: document.RegistryID, DatasetResource: document.DatasetResource, Provenance: document.Provenance,
		Anchors: anchors,
	}, nil
}

// TargetedBitcoinSeries 截取 2016-01-01 至 2024-12-31 的日线区间。
func TargetedBitcoinSeries(series *ta.Series) (*ta.Series, error) {
	start := time.Date(2016, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2024, 12, 31, 23, 59, 59, 0, time.UTC)
	startIndex, endExclusive := -1, -1
	for i := range series.Len() {
		at := series.Bar(i).End.UTC()
		if startIndex < 0 && !at.Before(start) {
			startIndex = i
		}
		if !at.After(end) {
			endExclusive = i + 1
		}
	}
	if startIndex < 0 || startIndex >= endExclusive {
		return nil, errors.New("目标 BTC 验证窗口为空")
	}
	bars := make([]ta.Bar, endExclusive-startIndex)
	for i := range bars {
		bars[i] = series.Bar(startIndex + i)
	}
	subSeries, err := ta.NewSeries(bars)
	if err != nil {
		return nil, err
	}
	return subSeries, nil
}

// TargetedBitcoinAnchorRegistry 将默认锚点限制到目标区间。
func TargetedBitcoinAnchorRegistry(series *ta.Series) (AnchorRegistry, error) {
	registry, err := DefaultBitcoinAnchorRegistry(series)
	if err != nil {
		return AnchorRegistry{}, err
	}
	targeted, err := TargetedBitcoinSeries(series)
	if err != nil {
		return AnchorRegistry{}, err
	}
	start := targeted.Bar(0).End.UTC()
	end := targeted.Bar(targeted.Len() - 1).End.UTC()
	anchors := make([]Anchor, 0, len(registry.Anchors))
	for _, anchor := range registry.Anchors {
		if !anchor.At.Before(start) && !anchor.At.After(end) {
			anchors = append(anchors, anchor)
		}
	}
	if len(anchors) == 0 {
		return AnchorRegistry{}, errors.New("目标 BTC 验证窗口没有锚点")
	}
	registry.DatasetResource += "#targeted-2016-2024"
	registry.Provenance += "; targeted-window=2016-01-01..2024-12-31"
	registry.Anchors = anchors
	return registry, nil
}
