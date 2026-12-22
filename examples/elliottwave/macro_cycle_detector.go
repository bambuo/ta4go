package elliottwave

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/biuware/ta4go"
)

const (
	inferredRegistryVersion      = "inferred-macro-cycle-anchors-v1"
	macroHoldoutAnchorCount      = 2
	minMacroDrawdownFraction     = 0.55
	minMacroSpan                 = 120 * 24 * time.Hour
	defaultMacroAnchorTolerance  = 45 * 24 * time.Hour
	inferredAnchorProvenanceText = "Inferred from full-history orthodox Elliott swings and macro drawdown turns."
)

// MacroPivot 是处理后 Elliott 摆动链上的一个转折点。
type MacroPivot struct {
	Index int
	At    time.Time
	Price float64
	High  bool
}

func newMacroPivot(index int, at time.Time, price float64, high bool) (MacroPivot, error) {
	if index < 0 {
		return MacroPivot{}, errors.New("宏观枢轴索引不能为负")
	}
	if at.IsZero() {
		return MacroPivot{}, errors.New("宏观枢轴时间不能为空")
	}
	if math.IsNaN(price) || math.IsInf(price, 0) {
		return MacroPivot{}, errors.New("宏观枢轴价格必须有限")
	}
	return MacroPivot{Index: index, At: at, Price: price, High: high}, nil
}

// MacroDrawdown 是从历史高点进入下一个更高高点之前的深度回撤。
type MacroDrawdown struct {
	Top              MacroPivot
	Trough           MacroPivot
	DrawdownFraction float64
}

// ToMacroPivots 保留摆动首尾端点和方向标记。
func ToMacroPivots(series *ta.Series, swings []ta.ElliottSwing) []MacroPivot {
	if series == nil || len(swings) == 0 {
		return []MacroPivot{}
	}
	pivots := make([]MacroPivot, 0, len(swings)+1)
	first := swings[0]
	pivot, _ := newMacroPivot(first.FromIndex, series.Bar(first.FromIndex).End.UTC(), first.FromPrice.Float64(), !first.IsRising())
	pivots = append(pivots, pivot)
	for _, swing := range swings {
		pivot, _ = newMacroPivot(swing.ToIndex, series.Bar(swing.ToIndex).End.UTC(), swing.ToPrice.Float64(), swing.IsRising())
		pivots = append(pivots, pivot)
	}
	return pivots
}

// DetectMacroDrawdowns 保留幅度至少 55% 且持续至少 120 天的成熟宏观回撤。
func DetectMacroDrawdowns(pivots []MacroPivot) []MacroDrawdown {
	allTimeHighs := make([]MacroPivot, 0)
	bestHigh := math.Inf(-1)
	for _, pivot := range pivots {
		if !pivot.High || pivot.Price <= bestHigh {
			continue
		}
		allTimeHighs = append(allTimeHighs, pivot)
		bestHigh = pivot.Price
	}
	drawdowns := make([]MacroDrawdown, 0)
	for i, top := range allTimeHighs {
		var nextHigherHigh *time.Time
		if i+1 < len(allTimeHighs) {
			next := allTimeHighs[i+1].At
			nextHigherHigh = &next
		}
		var trough *MacroPivot
		for index := range pivots {
			pivot := &pivots[index]
			if !pivot.At.After(top.At) || pivot.High {
				continue
			}
			if nextHigherHigh != nil && !pivot.At.Before(*nextHigherHigh) {
				break
			}
			if trough == nil || pivot.Price < trough.Price {
				trough = pivot
			}
		}
		if trough == nil {
			continue
		}
		fraction := (top.Price - trough.Price) / top.Price
		span := trough.At.Sub(top.At)
		if fraction >= minMacroDrawdownFraction && span >= minMacroSpan {
			drawdowns = append(drawdowns, MacroDrawdown{Top: top, Trough: *trough, DrawdownFraction: fraction})
		}
	}
	return drawdowns
}

// MacroAnchorsFromDrawdowns 将每个回撤的顶部和底部转换为运行时锚点。
func MacroAnchorsFromDrawdowns(drawdowns []MacroDrawdown) []Anchor {
	anchorCount := len(drawdowns) * 2
	validationCutoff := max(0, anchorCount-macroHoldoutAnchorCount)
	anchors := make([]Anchor, 0, anchorCount)
	anchorIndex := 0
	for i, drawdown := range drawdowns {
		for _, item := range []struct {
			pivot      MacroPivot
			typeValue  ElliottAnchorType
			phaseValue ta.ElliottPhase
			direction  string
		}{
			{drawdown.Top, ElliottAnchorTop, ta.ElliottWave5, "top"},
			{drawdown.Trough, ElliottAnchorBottom, ta.ElliottCorrectiveC, "bottom"},
		} {
			partition := ElliottAnchorValidation
			if anchorIndex >= validationCutoff {
				partition = ElliottAnchorHoldout
			}
			phase := []ta.ElliottPhase{item.phaseValue}
			anchors = append(anchors, Anchor{
				ID: fmt.Sprintf("inferred-%s-%d", item.direction, i+1), Type: item.typeValue,
				At: item.pivot.At, ToleranceBefore: defaultMacroAnchorTolerance,
				ToleranceAfter: defaultMacroAnchorTolerance, ExpectedPhases: phase, Partition: partition,
				Provenance: inferredAnchorProvenanceText,
			})
			anchorIndex++
		}
	}
	return anchors
}

func buildMacroDetectorRunner() *ta.ElliottWaveAnalysisRunner {
	profile := ta.ElliottOrthodoxClassical
	return ta.NewElliottWaveAnalysisRunnerBuilder().Degree(ta.ElliottMinor).LogicProfile(profile).
		MaxScenarios(profile.MaxScenarios()).MinConfidence(0).
		SeriesSelector(func(series *ta.Series, _ ta.ElliottDegree) *ta.Series { return series }).Build()
}

// InferAnchorRegistry 不依赖人工锚点，从完整历史正统 Elliott 摆动推断宏观周期。
func InferAnchorRegistry(series *ta.Series) (AnchorRegistry, error) {
	return InferAnchorRegistryForDataset(series, "in-memory-series")
}

// InferAnchorRegistryForDataset 使用指定数据集名称记录推断锚点注册表。
func InferAnchorRegistryForDataset(series *ta.Series, datasetName string) (AnchorRegistry, error) {
	if series == nil || series.Len() == 0 {
		return AnchorRegistry{}, errors.New("推断宏观周期需要有效行情")
	}
	if datasetName == "" {
		datasetName = "in-memory-series"
	}
	analysis, err := buildMacroDetectorRunner().Analyze(series)
	if err != nil {
		return AnchorRegistry{}, err
	}
	baseAnalysis, ok := analysis.AnalysisFor(ta.ElliottMinor)
	if !ok {
		return AnchorRegistry{}, errors.New("缺少基础级别 MINOR 分析")
	}
	pivots := ToMacroPivots(series, baseAnalysis.Analysis.RawSwings)
	drawdowns := DetectMacroDrawdowns(pivots)
	if len(drawdowns) == 0 {
		return AnchorRegistry{}, errors.New("无法从处理后摆动推断宏观周期锚点")
	}
	anchors := MacroAnchorsFromDrawdowns(drawdowns)
	provenance := "Inferred from full-history orthodox Elliott swing pivots for " + datasetName +
		" without a curated anchor registry."
	registry := AnchorRegistry{
		Version: inferredRegistryVersion, DatasetResource: datasetName, Provenance: provenance, Anchors: anchors,
	}
	return registry, nil
}

// MacroCycleAnchorPhases 返回给定锚点类型对应的唯一可接受阶段。
func MacroCycleAnchorPhases(kind ElliottAnchorType) []ta.ElliottPhase {
	if kind == ElliottAnchorTop {
		return []ta.ElliottPhase{ta.ElliottWave5}
	}
	return []ta.ElliottPhase{ta.ElliottCorrectiveC}
}
