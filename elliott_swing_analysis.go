package ta

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/biuware/ta4go/num"
)

// ElliottSwingDetectorResult 保存一致的枢轴点与 Elliott 摆动链。
type ElliottSwingDetectorResult struct {
	Pivots []SwingPivot
	Swings []ElliottSwing
}

func (r ElliottSwingDetectorResult) IsEmpty() bool { return len(r.Swings) == 0 }

func sameAnalysisPivot(first, second SwingPivot) bool {
	return first.Index == second.Index && first.Type == second.Type &&
		(first.Price.Equal(second.Price) || first.Price.IsNaN() && second.Price.IsNaN())
}

func sameAnalysisPivots(first, second []SwingPivot) bool {
	if len(first) != len(second) {
		return false
	}
	for i := range first {
		if !sameAnalysisPivot(first[i], second[i]) {
			return false
		}
	}
	return true
}

func NewElliottSwingDetectorResult(pivots []SwingPivot, swings []ElliottSwing) (ElliottSwingDetectorResult, error) {
	result := ElliottSwingDetectorResult{Pivots: slices.Clone(pivots), Swings: cloneElliottSwings(swings)}
	if result.Pivots == nil {
		result.Pivots = []SwingPivot{}
	}
	for _, pivot := range result.Pivots {
		if pivot.Index < 0 || pivot.Type > PivotLow {
			return ElliottSwingDetectorResult{}, errors.New("枢轴索引或类型无效")
		}
	}
	for i, swing := range result.Swings {
		if swing.FromIndex < 0 || swing.ToIndex < 0 || swing.FromIndex == swing.ToIndex {
			return ElliottSwingDetectorResult{}, errors.New("摆动索引无效")
		}
		if i == 0 {
			continue
		}
		previous := result.Swings[i-1]
		if swing.FromIndex != previous.ToIndex || !(swing.FromPrice.Equal(previous.ToPrice) || swing.FromPrice.IsNaN() && previous.ToPrice.IsNaN()) {
			return ElliottSwingDetectorResult{}, fmt.Errorf("摆动必须形成连续链：摆动 %d 从前一摆动终点之后开始", i)
		}
	}
	if len(result.Pivots) > 0 && len(result.Swings) > 0 {
		derived := elliottPivotsFromSwings(result.Swings)
		if !sameAnalysisPivots(derived, result.Pivots) {
			return ElliottSwingDetectorResult{}, errors.New("枢轴点与摆动链不一致")
		}
	}
	return result, nil
}

func elliottPivotsFromSwings(swings []ElliottSwing) []SwingPivot {
	if len(swings) == 0 {
		return []SwingPivot{}
	}
	pivots := make([]SwingPivot, 0, len(swings)+1)
	first := swings[0]
	firstType := PivotHigh
	if first.IsRising() {
		firstType = PivotLow
	}
	pivots = append(pivots, SwingPivot{Index: first.FromIndex, Price: first.FromPrice, Type: firstType})
	for _, swing := range swings {
		pivotType := PivotLow
		if swing.IsRising() {
			pivotType = PivotHigh
		}
		pivots = append(pivots, SwingPivot{Index: swing.ToIndex, Price: swing.ToPrice, Type: pivotType})
	}
	return normalizeSwingPivots(pivots)
}

func elliottSwingsFromPivots(pivots []SwingPivot, degree ElliottDegree) ([]ElliottSwing, error) {
	degree.validate()
	if len(pivots) < 2 {
		return []ElliottSwing{}, nil
	}
	swings := make([]ElliottSwing, 0, len(pivots)-1)
	for i := 1; i < len(pivots); i++ {
		previous, current := pivots[i-1], pivots[i]
		if previous.Index == current.Index {
			continue
		}
		swing, err := NewElliottSwing(previous.Index, current.Index, previous.Price, current.Price, degree)
		if err != nil {
			return nil, err
		}
		swings = append(swings, swing)
	}
	return swings, nil
}

func ElliottSwingDetectorResultFromSwings(swings []ElliottSwing) (ElliottSwingDetectorResult, error) {
	return NewElliottSwingDetectorResult(elliottPivotsFromSwings(swings), swings)
}

func ElliottSwingDetectorResultFromPivots(pivots []SwingPivot, degree ElliottDegree) (ElliottSwingDetectorResult, error) {
	normalized := normalizeSwingPivots(pivots)
	swings, err := elliottSwingsFromPivots(normalized, degree)
	if err != nil {
		return ElliottSwingDetectorResult{}, err
	}
	return NewElliottSwingDetectorResult(normalized, swings)
}

// ElliottSwingDetector 是分析运行器可插拔的摆动检测接口。
type ElliottSwingDetector interface {
	Detect(series *Series, index int, degree ElliottDegree) ElliottSwingDetectorResult
}

type ElliottSwingDetectorFunc func(series *Series, index int, degree ElliottDegree) ElliottSwingDetectorResult

func (f ElliottSwingDetectorFunc) Detect(series *Series, index int, degree ElliottDegree) ElliottSwingDetectorResult {
	return f(series, index, degree)
}

// DetectElliottSwingPivots 以默认级别查询检测器的已确认枢轴点。
func DetectElliottSwingPivots(detector ElliottSwingDetector, series *Series, index int) []SwingPivot {
	if detector == nil {
		panic("摆动检测器不能为空")
	}
	return detector.Detect(series, index, ElliottMinuette).Pivots
}

// ElliottSwingFilter 对检测得到的摆动链进行后处理。
type ElliottSwingFilter interface {
	Filter(swings []ElliottSwing) []ElliottSwing
}

type ElliottSwingFilterFunc func(swings []ElliottSwing) []ElliottSwing

func (f ElliottSwingFilterFunc) Filter(swings []ElliottSwing) []ElliottSwing { return f(swings) }

// FractalElliottSwingDetector 使用可配置回看/前瞻窗口识别分形枢轴。
type FractalElliottSwingDetector struct {
	LookbackLength, LookforwardLength, AllowedEqualBars int
}

func NewFractalElliottSwingDetector(window int) *FractalElliottSwingDetector {
	return NewFractalElliottSwingDetectorWithWindow(window, window, min(window, window))
}

func NewFractalElliottSwingDetectorWithWindow(lookbackLength, lookforwardLength, allowedEqualBars int) *FractalElliottSwingDetector {
	if lookbackLength < 1 || lookforwardLength < 1 {
		panic("分形检测窗口长度必须为正")
	}
	if allowedEqualBars < 0 {
		panic("分形检测允许相等根数不能为负")
	}
	return &FractalElliottSwingDetector{lookbackLength, lookforwardLength, allowedEqualBars}
}

func (d *FractalElliottSwingDetector) Detect(series *Series, index int, degree ElliottDegree) ElliottSwingDetectorResult {
	if series == nil {
		panic("分形检测需要行情")
	}
	degree.validate()
	if series.Len() == 0 {
		return ElliottSwingDetectorResult{Pivots: []SwingPivot{}, Swings: []ElliottSwing{}}
	}
	clamped := max(0, min(index, series.Len()-1))
	pair := series.FractalSwings(d.LookbackLength, d.LookforwardLength, d.AllowedEqualBars)
	pivots := mergeSwingPivots(pair.Highs, pair.Lows, clamped)
	result, err := ElliottSwingDetectorResultFromPivots(pivots, degree)
	if err != nil {
		panic(err)
	}
	return result
}

// AdaptiveZigZagElliottSwingDetector 使用 ATR 驱动的动态反转阈值。
type AdaptiveZigZagElliottSwingDetector struct {
	Config AdaptiveZigZagConfig
}

func NewAdaptiveZigZagElliottSwingDetector(config AdaptiveZigZagConfig) *AdaptiveZigZagElliottSwingDetector {
	config.validate()
	return &AdaptiveZigZagElliottSwingDetector{Config: config}
}

func (d *AdaptiveZigZagElliottSwingDetector) Detect(series *Series, index int, degree ElliottDegree) ElliottSwingDetectorResult {
	if series == nil {
		panic("自适应 ZigZag 检测需要行情")
	}
	degree.validate()
	if series.Len() == 0 {
		return ElliottSwingDetectorResult{Pivots: []SwingPivot{}, Swings: []ElliottSwing{}}
	}
	clamped := max(0, min(index, series.Len()-1))
	zigzag := series.AdaptiveZigZag(d.Config)
	swings := NewZigZagElliottSwingIndicator(zigzag, degree).Value(clamped)
	result, err := ElliottSwingDetectorResultFromSwings(swings)
	if err != nil {
		panic(err)
	}
	return result
}

// SlopeChangeElliottSwingDetector 使用因果滚动回归斜率转向检测枢轴。
type SlopeChangeElliottSwingDetector struct {
	Config SlopeChangeConfig
}

func NewSlopeChangeElliottSwingDetector(window int) *SlopeChangeElliottSwingDetector {
	return NewSlopeChangeElliottSwingDetectorWithConfig(DefaultSlopeChangeConfig(window))
}

func NewSlopeChangeElliottSwingDetectorWithConfig(config SlopeChangeConfig) *SlopeChangeElliottSwingDetector {
	config.validate()
	return &SlopeChangeElliottSwingDetector{Config: config}
}

func (d *SlopeChangeElliottSwingDetector) Detect(series *Series, index int, degree ElliottDegree) ElliottSwingDetectorResult {
	if series == nil {
		panic("斜率变化检测需要行情")
	}
	degree.validate()
	if series.Len() == 0 {
		return ElliottSwingDetectorResult{Pivots: []SwingPivot{}, Swings: []ElliottSwing{}}
	}
	clamped := max(0, min(index, series.Len()-1))
	result, err := ElliottSwingDetectorResultFromPivots(series.SlopeChangePivots(d.Config, clamped), degree)
	if err != nil {
		panic(err)
	}
	return result
}

// ProminenceElliottSwingDetector 使用局部重要性阈值检测枢轴。
type ProminenceElliottSwingDetector struct {
	Config ProminenceConfig
}

func NewProminenceElliottSwingDetector() *ProminenceElliottSwingDetector {
	return NewProminenceElliottSwingDetectorWithConfig(DefaultProminenceConfig())
}

func NewProminenceElliottSwingDetectorWithConfig(config ProminenceConfig) *ProminenceElliottSwingDetector {
	config.validate()
	return &ProminenceElliottSwingDetector{Config: config}
}

func (d *ProminenceElliottSwingDetector) Detect(series *Series, index int, degree ElliottDegree) ElliottSwingDetectorResult {
	if series == nil {
		panic("突显检测需要行情")
	}
	degree.validate()
	if series.Len() == 0 {
		return ElliottSwingDetectorResult{Pivots: []SwingPivot{}, Swings: []ElliottSwing{}}
	}
	clamped := max(0, min(index, series.Len()-1))
	pair := series.ProminenceSwings(d.Config)
	pivots := mergeSwingPivots(pair.Highs, pair.Lows, clamped)
	swings, err := elliottSwingsFromPivots(pivots, degree)
	if err != nil {
		panic(err)
	}
	result, err := ElliottSwingDetectorResultFromSwings(swings)
	if err != nil {
		panic(err)
	}
	return result
}

// ZigZagElliottSwingDetector 根据给定反转阈值指标运行 ZigZag。
type ZigZagElliottSwingDetector struct{ ReversalIndicator Indicator }

func NewZigZagElliottSwingDetector(reversalIndicator Indicator) *ZigZagElliottSwingDetector {
	if reversalIndicator.series == nil {
		panic("ZigZag 检测需要反转阈值指标")
	}
	return &ZigZagElliottSwingDetector{ReversalIndicator: reversalIndicator}
}

func NewATRZigZagElliottSwingDetector(series *Series, atrPeriod int) *ZigZagElliottSwingDetector {
	if series == nil {
		panic("ZigZag 检测需要行情")
	}
	return NewZigZagElliottSwingDetector(series.ATR(atrPeriod))
}

func (d *ZigZagElliottSwingDetector) Detect(series *Series, index int, degree ElliottDegree) ElliottSwingDetectorResult {
	if series == nil || d.ReversalIndicator.series != series {
		panic("ZigZag 反转指标必须与检测行情一致")
	}
	degree.validate()
	if series.Len() == 0 {
		return ElliottSwingDetectorResult{Pivots: []SwingPivot{}, Swings: []ElliottSwing{}}
	}
	clamped := max(0, min(index, series.Len()-1))
	swings := NewZigZagElliottSwingIndicator(series.ZigZag(d.ReversalIndicator), degree).Value(clamped)
	result, err := ElliottSwingDetectorResultFromSwings(swings)
	if err != nil {
		panic(err)
	}
	return result
}

// ElliotCompositeSwingDetector 组合多个检测器并支持容差聚类投票。
type ElliotCompositeSwingDetector struct {
	detectors                     []ElliottSwingDetector
	indexTolerance, requiredVotes int
}

func newElliottCompositeDetector(detectors []ElliottSwingDetector, tolerance, required int) *ElliotCompositeSwingDetector {
	if len(detectors) == 0 || tolerance < 0 || required < 1 || required > len(detectors) {
		panic("Elliott 组合检测器需要至少一个检测器及合法的容差和票数")
	}
	for _, detector := range detectors {
		if detector == nil {
			panic("Elliott 组合检测器不能包含空检测器")
		}
	}
	return &ElliotCompositeSwingDetector{detectors: slices.Clone(detectors), indexTolerance: tolerance, requiredVotes: required}
}

func NewCompositeElliottSwingDetector(policy CompositePolicy, detectors ...ElliottSwingDetector) *ElliotCompositeSwingDetector {
	required := 1
	if policy == PivotIntersection {
		required = len(detectors)
	} else if policy != PivotUnion {
		panic("Elliott 组合检测策略无效")
	}
	return newElliottCompositeDetector(detectors, 0, required)
}

func NewConsensusElliottSwingDetector(indexTolerance, requiredVotes int, detectors ...ElliottSwingDetector) *ElliotCompositeSwingDetector {
	return newElliottCompositeDetector(detectors, indexTolerance, requiredVotes)
}

func (d *ElliotCompositeSwingDetector) IndexTolerance() int { return d.indexTolerance }
func (d *ElliotCompositeSwingDetector) RequiredVotes() int  { return d.requiredVotes }

func (d *ElliotCompositeSwingDetector) Detect(series *Series, index int, degree ElliottDegree) ElliottSwingDetectorResult {
	if series == nil {
		panic("Elliott 组合检测需要行情")
	}
	degree.validate()
	if series.Len() == 0 {
		return ElliottSwingDetectorResult{Pivots: []SwingPivot{}, Swings: []ElliottSwing{}}
	}
	sets := make([][]SwingPivot, len(d.detectors))
	for i, detector := range d.detectors {
		sets[i] = detector.Detect(series, index, degree).Pivots
	}
	result, err := ElliottSwingDetectorResultFromPivots(mergeDetectorPivots(sets, d.indexTolerance, d.requiredVotes), degree)
	if err != nil {
		panic(err)
	}
	return result
}

// MinMagnitudeElliottSwingFilter 移除振幅低于最大振幅给定比例的摆动。
type MinMagnitudeElliottSwingFilter struct{ MinRelativeMagnitude float64 }

func NewMinMagnitudeElliottSwingFilter(minRelativeMagnitude float64) *MinMagnitudeElliottSwingFilter {
	if minRelativeMagnitude <= 0 || minRelativeMagnitude > 1 {
		panic("最小相对振幅必须位于 (0,1]")
	}
	return &MinMagnitudeElliottSwingFilter{MinRelativeMagnitude: minRelativeMagnitude}
}

func (f *MinMagnitudeElliottSwingFilter) Filter(swings []ElliottSwing) []ElliottSwing {
	if len(swings) == 0 {
		return []ElliottSwing{}
	}
	hasMaximum := false
	var maxAmplitude num.Num
	for _, swing := range swings {
		amplitude := swing.Amplitude()
		if amplitude.IsNaN() {
			continue
		}
		if !hasMaximum || numGreaterThan(amplitude, maxAmplitude) {
			maxAmplitude, hasMaximum = amplitude, true
		}
	}
	if !hasMaximum {
		return []ElliottSwing{}
	}
	// 双精度工厂会把 NaN 包装为普通数值，其比较语义高于任何有限振幅。
	if maxAmplitude.IsDouble() && math.IsNaN(f.MinRelativeMagnitude) {
		return []ElliottSwing{}
	}
	threshold := maxAmplitude.Mul(prototypeNumber(maxAmplitude, f.MinRelativeMagnitude))
	filtered := make([]ElliottSwing, 0, len(swings))
	for _, swing := range swings {
		amplitude := swing.Amplitude()
		if amplitude.IsNaN() || amplitude.Less(threshold) {
			continue
		}
		filtered = append(filtered, swing)
	}
	return filtered
}
