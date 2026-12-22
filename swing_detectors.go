package ta

import (
	"errors"
	"math"
	"slices"

	"github.com/biuware/ta4go/num"
)

// PivotType 标识摆动枢轴是高点还是低点。
type PivotType uint8

const (
	PivotHigh PivotType = iota
	PivotLow
)

// SwingPivot 是检测器输出的价格转折点。
type SwingPivot struct {
	Index int
	Price num.Num
	Type  PivotType
}

func absorbPivot(pivots []SwingPivot, pivot SwingPivot) []SwingPivot {
	if !finiteNumber(pivot.Price) {
		return pivots
	}
	if len(pivots) == 0 {
		return append(pivots, pivot)
	}
	last := &pivots[len(pivots)-1]
	if last.Type == pivot.Type {
		if pivot.Type == PivotHigh && !pivot.Price.Less(last.Price) || pivot.Type == PivotLow && !last.Price.Less(pivot.Price) {
			*last = pivot
		}
		return pivots
	}
	return append(pivots, pivot)
}

// Pivots 合并截至 index 已确认的高点和低点，剔除同向较弱枢轴并保留交替序列。
func (z *ZigZagIndicator) Pivots(index int) []SwingPivot {
	if z == nil || z.series == nil || index < 0 || index >= z.series.Len() {
		return nil
	}
	pivots := mergeSwingPivots(z.swings.Highs, z.swings.Lows, index)
	// 与 ElliottSwingIndicator 一致，至少两个转折点才开始构成一个已确认摆动。
	if len(pivots) < 2 {
		return nil
	}
	return pivots
}

func mergeSwingPivots(highs, lows *SwingIndicator, index int) []SwingPivot {
	highIndexes, lowIndexes := highs.SwingPointIndexesUpTo(index), lows.SwingPointIndexesUpTo(index)
	if len(highIndexes) == 0 && len(lowIndexes) == 0 {
		return nil
	}
	var pivots []SwingPivot
	hi, li := 0, 0
	for hi < len(highIndexes) || li < len(lowIndexes) {
		highIndex, lowIndex := int(^uint(0)>>1), int(^uint(0)>>1)
		if hi < len(highIndexes) {
			highIndex = highIndexes[hi]
		}
		if li < len(lowIndexes) {
			lowIndex = lowIndexes[li]
		}
		if highIndex == lowIndex {
			highPrice, lowPrice := highs.price.Value(highIndex), lows.price.Value(lowIndex)
			var chosen PivotType
			if len(pivots) == 0 {
				switch {
				case !finiteNumber(highPrice):
					chosen = PivotLow
				case !finiteNumber(lowPrice):
					chosen = PivotHigh
				case !highPrice.Less(lowPrice):
					chosen = PivotHigh
				default:
					chosen = PivotLow
				}
			} else if pivots[len(pivots)-1].Type == PivotHigh {
				chosen = PivotLow
			} else {
				chosen = PivotHigh
			}
			if chosen == PivotHigh {
				pivots = absorbPivot(pivots, SwingPivot{Index: highIndex, Price: highPrice, Type: PivotHigh})
			} else {
				pivots = absorbPivot(pivots, SwingPivot{Index: lowIndex, Price: lowPrice, Type: PivotLow})
			}
			hi++
			li++
		} else if highIndex < lowIndex {
			pivots = absorbPivot(pivots, SwingPivot{Index: highIndex, Price: highs.price.Value(highIndex), Type: PivotHigh})
			hi++
		} else {
			pivots = absorbPivot(pivots, SwingPivot{Index: lowIndex, Price: lows.price.Value(lowIndex), Type: PivotLow})
			li++
		}
	}
	return pivots
}

// AdaptiveZigZagConfig 控制 ATR 自适应反转阈值及可选上下限。
type AdaptiveZigZagConfig struct {
	ATRPeriod                   int
	ATRMultiplier, MinThreshold float64
	MaxThreshold                float64
	SmoothingPeriod             int
}

func DefaultAdaptiveZigZagConfig() AdaptiveZigZagConfig {
	return AdaptiveZigZagConfig{ATRPeriod: 14, ATRMultiplier: 1, SmoothingPeriod: 3}
}

func (c AdaptiveZigZagConfig) validate() {
	if c.ATRPeriod < 1 || c.ATRMultiplier <= 0 || c.MinThreshold < 0 || c.MaxThreshold < 0 || c.MaxThreshold > 0 && c.MinThreshold > c.MaxThreshold || c.SmoothingPeriod < 1 {
		panic("自适应 ZigZag 需要正的 ATR 周期、乘数和平滑窗口，以及有效的阈值范围")
	}
}

// AdaptiveZigZag 使用平滑 ATR 生成动态阈值，并在极值位置锁定当时有效的阈值。
func (s *Series) AdaptiveZigZag(config AdaptiveZigZagConfig) *ZigZagIndicator {
	config.validate()
	base := s.ATR(config.ATRPeriod)
	if config.SmoothingPeriod > 1 {
		base = base.SMA(config.SmoothingPeriod)
	}
	threshold := s.Map(base.unstable, func(i int, _ Bar) num.Num {
		v := base.Value(i)
		if v.IsNaN() {
			return v
		}
		amount := v.Mul(v.FromFloat(config.ATRMultiplier))
		if config.MinThreshold > 0 {
			minimum := v.FromFloat(config.MinThreshold)
			if amount.Less(minimum) {
				amount = minimum
			}
		}
		if config.MaxThreshold > 0 {
			maximum := v.FromFloat(config.MaxThreshold)
			if maximum.Less(amount) {
				amount = maximum
			}
		}
		return amount
	})
	return s.ZigZag(threshold)
}

// AdaptiveZigZagPivots 返回截至 index 的自适应 ZigZag 枢轴序列。
func (s *Series) AdaptiveZigZagPivots(config AdaptiveZigZagConfig, index int) []SwingPivot {
	if s.Len() == 0 {
		return nil
	}
	return s.AdaptiveZigZag(config).Pivots(max(0, min(index, s.Len()-1)))
}

// SlopeChangeConfig 控制回归窗口、持续确认与 ATR 幅度过滤。
type SlopeChangeConfig struct {
	Window, ConfirmationBars, ATRPeriod int
	MinSlopeChange, MinATRReversal      float64
}

func DefaultSlopeChangeConfig(window int) SlopeChangeConfig {
	return SlopeChangeConfig{Window: window, ConfirmationBars: 2, ATRPeriod: 14, MinATRReversal: .5}
}

func (c SlopeChangeConfig) validate() {
	if c.Window < 2 || c.ConfirmationBars < 1 || c.ATRPeriod < 1 || (math.IsNaN(c.MinSlopeChange) || math.IsInf(c.MinSlopeChange, 0)) || c.MinSlopeChange < 0 || (math.IsNaN(c.MinATRReversal) || math.IsInf(c.MinATRReversal, 0)) || c.MinATRReversal < 0 {
		panic("斜率变化配置需要有效窗口、确认根数、ATR 周期和非负有限阈值")
	}
}

func regressionSlope(closePrice Indicator, start, end int, zero num.Num) num.Num {
	sumX, sumY, sumXY, sumXX := zero, zero, zero, zero
	for i := start; i <= end; i++ {
		y := closePrice.Value(i)
		if !finiteNumber(y) {
			return num.NaN()
		}
		x := zero.FromFloat(float64(i - start))
		sumX = sumX.Add(x)
		sumY = sumY.Add(y)
		sumXY = sumXY.Add(x.Mul(y))
		sumXX = sumXX.Add(x.Mul(x))
	}
	n := zero.FromFloat(float64(end - start + 1))
	denominator := n.Mul(sumXX).Sub(sumX.Mul(sumX))
	if denominator.IsZero() {
		return zero
	}
	return n.Mul(sumXY).Sub(sumX.Mul(sumY)).Div(denominator)
}

func slopeExtreme(values Indicator, start, end int, kind PivotType) (SwingPivot, bool) {
	extremeIndex := start
	extreme := values.Value(start)
	if !finiteNumber(extreme) {
		return SwingPivot{}, false
	}
	for i := start + 1; i <= end; i++ {
		v := values.Value(i)
		if !finiteNumber(v) {
			return SwingPivot{}, false
		}
		if kind == PivotHigh && extreme.Less(v) || kind == PivotLow && v.Less(extreme) {
			extremeIndex, extreme = i, v
		}
	}
	return SwingPivot{Index: extremeIndex, Price: extreme, Type: kind}, true
}

// SlopeChangePivots 从因果滚动回归的斜率转向中提取枢轴，仅读取 index 及之前的数据。
func (s *Series) SlopeChangePivots(config SlopeChangeConfig, index int) []SwingPivot {
	config.validate()
	if s.Len() == 0 || index < 0 {
		return nil
	}
	endIndex := min(index, s.Len()-1)
	closePrice, high, low, atr := s.Close(), s.High(), s.Low(), s.ATR(config.ATRPeriod)
	pivots := make([]SwingPivot, 0)
	firstCandidate := config.Window - 1
	lastCandidate := endIndex - config.Window - config.ConfirmationBars + 1
	prototype := s.Bar(0).Close
	zero := prototype.FromFloat(0)
	minSlopeChange := prototype.FromFloat(config.MinSlopeChange)
	atrMultiplier := prototype.FromFloat(config.MinATRReversal)
	positive := func(v num.Num) bool { return finiteNumber(v) && zero.Less(v) }
	negative := func(v num.Num) bool { return finiteNumber(v) && v.Less(zero) }
	for candidate := firstCandidate; candidate <= lastCandidate; candidate++ {
		before := regressionSlope(closePrice, candidate-config.Window+1, candidate, zero)
		after := regressionSlope(closePrice, candidate+1, candidate+config.Window, zero)
		if !finiteNumber(before) || !finiteNumber(after) || before.Sub(after).Abs().Less(minSlopeChange) {
			continue
		}
		var kind PivotType
		if positive(before) && negative(after) {
			kind = PivotHigh
		} else if negative(before) && positive(after) {
			kind = PivotLow
		} else {
			continue
		}
		persists := true
		for offset := range config.ConfirmationBars {
			end := candidate + config.Window + offset
			value := regressionSlope(closePrice, end-config.Window+1, end, zero)
			if !finiteNumber(value) || kind == PivotHigh && !negative(value) || kind == PivotLow && !positive(value) {
				persists = false
				break
			}
		}
		if !persists {
			continue
		}
		values := high
		if kind == PivotLow {
			values = low
		}
		pivot, ok := slopeExtreme(values, candidate, candidate+config.Window-1, kind)
		if !ok {
			continue
		}
		if len(pivots) > 0 && !atrMultiplier.IsZero() {
			if !finiteNumber(atr.Value(pivot.Index)) || pivot.Price.Sub(pivots[len(pivots)-1].Price).Abs().Less(atr.Value(pivot.Index).Mul(atrMultiplier)) {
				continue
			}
		}
		if len(pivots) == 0 {
			pivots = append(pivots, pivot)
			continue
		}
		previous := &pivots[len(pivots)-1]
		if previous.Type != pivot.Type {
			pivots = append(pivots, pivot)
		} else if kind == PivotHigh && previous.Price.Less(pivot.Price) || kind == PivotLow && pivot.Price.Less(previous.Price) {
			*previous = pivot
		}
	}
	return pivots
}

// DefaultSlopeChangePivots 使用默认确认与 ATR 配置返回斜率变化枢轴。
func (s *Series) DefaultSlopeChangePivots(window, index int) []SwingPivot {
	return s.SlopeChangePivots(DefaultSlopeChangeConfig(window), index)
}

// SwingDetector 返回截至 index 已确认的枢轴序列。
type SwingDetector interface {
	Detect(s *Series, index int) []SwingPivot
}

type SwingDetectorFunc func(s *Series, index int) []SwingPivot

func (f SwingDetectorFunc) Detect(s *Series, index int) []SwingPivot { return f(s, index) }

// FractalPivotDetector 将因果分形高低点合并为交替的摆动枢轴。
type FractalPivotDetector struct {
	LookbackLength, LookforwardLength, AllowedEqualBars int
}

// NewFractalPivotDetector 创建对称窗口分形检测器，回溯、前瞻与允许相等根数均取同一窗口值。
func NewFractalPivotDetector(window int) *FractalPivotDetector {
	return &FractalPivotDetector{window, window, window}
}

// NewFractalPivotDetectorWith 创建显式回溯、前瞻与平台相等根数检测器。
func NewFractalPivotDetectorWith(lookback, lookforward, allowedEqual int) (*FractalPivotDetector, error) {
	if lookback < 1 || lookforward < 1 || allowedEqual < 0 {
		return nil, errors.New("分形检测窗口长度必须为正且允许相等根数不能为负")
	}
	return &FractalPivotDetector{lookback, lookforward, allowedEqual}, nil
}

func oppositePivotType(kind PivotType) PivotType {
	if kind == PivotHigh {
		return PivotLow
	}
	return PivotHigh
}

func fractalReconcileShared(last, candidate SwingPivot, pivots []SwingPivot) SwingPivot {
	var preferHigh bool
	if len(pivots) >= 2 {
		preferHigh = pivots[len(pivots)-2].Type == PivotLow
	} else {
		highPrice, lowPrice := last.Price, candidate.Price
		if last.Type != PivotHigh {
			highPrice, lowPrice = candidate.Price, last.Price
		}
		preferHigh = !highPrice.Less(lowPrice)
	}
	if preferHigh {
		if last.Type == PivotHigh {
			return last
		}
		return candidate
	}
	if last.Type == PivotLow {
		return last
	}
	return candidate
}

func fractalAbsorb(pivots []SwingPivot, pivot SwingPivot) []SwingPivot {
	if !finiteNumber(pivot.Price) {
		return pivots
	}
	if len(pivots) == 0 {
		return append(pivots, pivot)
	}
	last := pivots[len(pivots)-1]
	if last.Type == pivot.Type {
		if pivot.Type == PivotHigh && !pivot.Price.Less(last.Price) || pivot.Type == PivotLow && !last.Price.Less(pivot.Price) {
			pivots[len(pivots)-1] = pivot
		}
		return pivots
	}
	if last.Index == pivot.Index {
		winner := fractalReconcileShared(last, pivot, pivots)
		if winner.Type != last.Type {
			pivots[len(pivots)-1] = winner
		}
		return pivots
	}
	if pivot.Index < last.Index {
		var displaced []SwingPivot
		for len(pivots) > 0 && pivots[len(pivots)-1].Index > pivot.Index {
			lastIndex := len(pivots) - 1
			displaced = append(displaced, pivots[lastIndex])
			pivots = pivots[:lastIndex]
		}
		pivots = fractalAbsorb(pivots, pivot)
		for _, d := range slices.Backward(displaced) {
			pivots = fractalAbsorb(pivots, d)
		}
		return pivots
	}
	return append(pivots, pivot)
}

// Detect 从不可变行情前缀重放分形摆动的因果合并规则。
func (d *FractalPivotDetector) Detect(s *Series, index int) []SwingPivot {
	if d == nil || s == nil || s.Len() == 0 {
		return nil
	}
	index = max(0, min(index, s.Len()-1))
	highs := s.High().FractalHigh(d.LookbackLength, d.LookforwardLength, d.AllowedEqualBars)
	lows := s.Low().FractalLow(d.LookbackLength, d.LookforwardLength, d.AllowedEqualBars)
	var pivots []SwingPivot
	lastHigh, lastLow := math.MinInt, math.MinInt
	process := func(highIndex, lowIndex int) {
		if highIndex < 0 && lastHigh >= 0 {
			retained := pivots[:0]
			for _, pivot := range pivots {
				if pivot.Type != PivotHigh {
					retained = append(retained, pivot)
				}
			}
			pivots = retained[:0]
			for _, pivot := range retained {
				pivots = fractalAbsorb(pivots, pivot)
			}
		}
		if lowIndex < 0 && lastLow >= 0 {
			retained := pivots[:0]
			for _, pivot := range pivots {
				if pivot.Type != PivotLow {
					retained = append(retained, pivot)
				}
			}
			pivots = retained[:0]
			for _, pivot := range retained {
				pivots = fractalAbsorb(pivots, pivot)
			}
		}
		newHigh, newLow := highIndex != lastHigh, lowIndex != lastLow
		highPivot := func() SwingPivot {
			return SwingPivot{Index: highIndex, Price: highs.PriceIndicator().Value(highIndex), Type: PivotHigh}
		}
		lowPivot := func() SwingPivot {
			return SwingPivot{Index: lowIndex, Price: lows.PriceIndicator().Value(lowIndex), Type: PivotLow}
		}
		switch {
		case newHigh && newLow && highIndex == lowIndex:
			if highIndex >= 0 {
				highPrice, lowPrice := highs.PriceIndicator().Value(highIndex), lows.PriceIndicator().Value(lowIndex)
				chosen := PivotHigh
				if len(pivots) == 0 {
					if !finiteNumber(highPrice) {
						chosen = PivotLow
					} else if !finiteNumber(lowPrice) {
						chosen = PivotHigh
					} else if highPrice.Less(lowPrice) {
						chosen = PivotLow
					}
				} else {
					chosen = oppositePivotType(pivots[len(pivots)-1].Type)
				}
				if chosen == PivotHigh {
					pivots = fractalAbsorb(pivots, highPivot())
				} else {
					pivots = fractalAbsorb(pivots, lowPivot())
				}
			}
		case newHigh && newLow:
			if highIndex < lowIndex {
				if highIndex >= 0 {
					pivots = fractalAbsorb(pivots, highPivot())
				}
				if lowIndex >= 0 {
					pivots = fractalAbsorb(pivots, lowPivot())
				}
			} else {
				if lowIndex >= 0 {
					pivots = fractalAbsorb(pivots, lowPivot())
				}
				if highIndex >= 0 {
					pivots = fractalAbsorb(pivots, highPivot())
				}
			}
		default:
			if newHigh && highIndex >= 0 {
				pivots = fractalAbsorb(pivots, highPivot())
			}
			if newLow && lowIndex >= 0 {
				pivots = fractalAbsorb(pivots, lowPivot())
			}
		}
		lastHigh, lastLow = highIndex, lowIndex
	}
	for observation := range index + 1 {
		process(highs.LatestSwingIndex(observation), lows.LatestSwingIndex(observation))
	}
	// 检测过程先返回由原始枢轴构造的摆动链，再推导出规范化枢轴视图。
	// 价格顺序与原始方向冲突时推导类型会翻转，因此组合检测器必须使用该规范化视图，
	// 不能直接返回原始枢轴。
	if len(pivots) < 2 {
		return normalizeSwingPivots(pivots)
	}
	derived := make([]SwingPivot, 1, len(pivots))
	firstRising := pivots[0].Price.Less(pivots[1].Price)
	firstType := PivotHigh
	if firstRising {
		firstType = PivotLow
	}
	derived[0] = SwingPivot{Index: pivots[0].Index, Price: pivots[0].Price, Type: firstType}
	for i := 1; i < len(pivots); i++ {
		pivotType := PivotLow
		if pivots[i-1].Price.Less(pivots[i].Price) {
			pivotType = PivotHigh
		}
		derived = append(derived, SwingPivot{Index: pivots[i].Index, Price: pivots[i].Price, Type: pivotType})
	}
	return normalizeSwingPivots(derived)
}

// AdaptiveZigZagDetector 将自适应配置适配为 SwingDetector。
type AdaptiveZigZagDetector struct{ Config AdaptiveZigZagConfig }

func (d AdaptiveZigZagDetector) Detect(s *Series, index int) []SwingPivot {
	return s.AdaptiveZigZagPivots(d.Config, index)
}

// SlopeChangeDetector 将斜率变化配置适配为 SwingDetector。
type SlopeChangeDetector struct{ Config SlopeChangeConfig }

func (d SlopeChangeDetector) Detect(s *Series, index int) []SwingPivot {
	return s.SlopeChangePivots(d.Config, index)
}

// CompositePolicy 控制不使用容差时的枢轴合并方式。
type CompositePolicy uint8

const (
	PivotIntersection CompositePolicy = iota
	PivotUnion
)

// CompositeDetector 聚合同类型且位置接近的枢轴，并按不同检测器的票数筛选。
type CompositeDetector struct {
	detectors                     []SwingDetector
	indexTolerance, requiredVotes int
}

func validatedComposite(detectors []SwingDetector, tolerance, required int) *CompositeDetector {
	if len(detectors) == 0 || tolerance < 0 || required < 1 || required > len(detectors) {
		panic("组合检测器需要至少一个有效检测器，以及合法的容差和所需票数")
	}
	copied := slices.Clone(detectors)
	for _, detector := range copied {
		if detector == nil {
			panic("组合检测器不能包含空检测器")
		}
	}
	return &CompositeDetector{detectors: copied, indexTolerance: tolerance, requiredVotes: required}
}

// NewCompositeDetector 创建精确的 AND 或 OR 检测器。
func NewCompositeDetector(policy CompositePolicy, detectors ...SwingDetector) *CompositeDetector {
	if policy > PivotUnion {
		panic("组合策略无效")
	}
	required := 1
	if policy == PivotIntersection {
		required = len(detectors)
	}
	return validatedComposite(detectors, 0, required)
}

// NewConsensusDetector 创建容差聚类检测器。每个聚类内只计每个检测器一票。
func NewConsensusDetector(indexTolerance, requiredVotes int, detectors ...SwingDetector) *CompositeDetector {
	return validatedComposite(detectors, indexTolerance, requiredVotes)
}

func (d *CompositeDetector) IndexTolerance() int { return d.indexTolerance }
func (d *CompositeDetector) RequiredVotes() int  { return d.requiredVotes }

func (d *CompositeDetector) Detect(s *Series, index int) []SwingPivot {
	if s == nil || s.Len() == 0 {
		return nil
	}
	index = max(0, min(index, s.Len()-1))
	sets := make([][]SwingPivot, len(d.detectors))
	for i, detector := range d.detectors {
		sets[i] = detector.Detect(s, index)
	}
	return mergeDetectorPivots(sets, d.indexTolerance, d.requiredVotes)
}

type taggedPivot struct {
	detector int
	pivot    SwingPivot
}

type pivotCluster struct {
	kind, anchor   int
	representative SwingPivot
	voters         map[int]bool
}

func mergeDetectorPivots(sets [][]SwingPivot, tolerance, required int) []SwingPivot {
	var candidates []taggedPivot
	for detectorIndex, pivots := range sets {
		for _, pivot := range pivots {
			if pivot.Index < 0 || !finiteNumber(pivot.Price) || pivot.Type > PivotLow {
				continue
			}
			candidates = append(candidates, taggedPivot{detector: detectorIndex, pivot: pivot})
		}
	}
	slices.SortStableFunc(candidates, func(a, b taggedPivot) int {
		if a.pivot.Index != b.pivot.Index {
			return a.pivot.Index - b.pivot.Index
		}
		if a.pivot.Type != b.pivot.Type {
			return int(a.pivot.Type) - int(b.pivot.Type)
		}
		return a.detector - b.detector
	})
	var clusters []*pivotCluster
	for _, candidate := range candidates {
		pivot := candidate.pivot
		var cluster *pivotCluster
		for _, existing := range clusters {
			if existing.kind == int(pivot.Type) && absInt(existing.anchor-pivot.Index) <= tolerance {
				cluster = existing
				break
			}
		}
		if cluster == nil {
			cluster = &pivotCluster{kind: int(pivot.Type), anchor: pivot.Index, representative: pivot, voters: map[int]bool{}}
			clusters = append(clusters, cluster)
		}
		cluster.voters[candidate.detector] = true
		if pivot.Type == PivotHigh && cluster.representative.Price.Less(pivot.Price) || pivot.Type == PivotLow && pivot.Price.Less(cluster.representative.Price) {
			cluster.representative = pivot
		}
	}
	var merged []SwingPivot
	for _, cluster := range clusters {
		if len(cluster.voters) >= required && finiteNumber(cluster.representative.Price) {
			merged = append(merged, cluster.representative)
		}
	}
	return normalizeSwingPivots(merged)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func moreExtremePivot(first, second SwingPivot) SwingPivot {
	if !finiteNumber(first.Price) {
		return second
	}
	if !finiteNumber(second.Price) {
		return first
	}
	if first.Type == PivotHigh && first.Price.Less(second.Price) || first.Type == PivotLow && second.Price.Less(first.Price) {
		return second
	}
	return first
}

func sharedIndexTieBreak(first, second SwingPivot) SwingPivot {
	if first.Type != second.Type {
		if first.Type == PivotHigh {
			return first
		}
		return second
	}
	return moreExtremePivot(first, second)
}

func chooseSharedIndexPivot(prior []SwingPivot, existing, candidate SwingPivot) SwingPivot {
	if !finiteNumber(existing.Price) {
		if !finiteNumber(candidate.Price) {
			return sharedIndexTieBreak(existing, candidate)
		}
		return candidate
	}
	if !finiteNumber(candidate.Price) {
		return existing
	}
	if existing.Type == candidate.Type {
		return moreExtremePivot(existing, candidate)
	}
	if len(prior) >= 2 && finiteNumber(prior[len(prior)-2].Price) {
		anchor := prior[len(prior)-2].Price
		existingDistance, candidateDistance := existing.Price.Sub(anchor).Abs(), candidate.Price.Sub(anchor).Abs()
		if existingDistance.Less(candidateDistance) {
			return candidate
		}
		if candidateDistance.Less(existingDistance) {
			return existing
		}
	}
	if candidate.Price.Less(existing.Price) {
		if existing.Type == PivotHigh {
			return existing
		}
		if candidate.Type == PivotHigh {
			return candidate
		}
		return sharedIndexTieBreak(existing, candidate)
	}
	if existing.Price.Less(candidate.Price) {
		if candidate.Type == PivotHigh {
			return candidate
		}
		if existing.Type == PivotHigh {
			return existing
		}
		return sharedIndexTieBreak(existing, candidate)
	}
	return sharedIndexTieBreak(existing, candidate)
}

func normalizeSwingPivots(pivots []SwingPivot) []SwingPivot {
	if len(pivots) == 0 {
		return nil
	}
	sorted := slices.Clone(pivots)
	slices.SortStableFunc(sorted, func(a, b SwingPivot) int { return a.Index - b.Index })
	byIndex := make([]SwingPivot, 0, len(sorted))
	for position := 0; position < len(sorted); {
		resolved := sorted[position]
		position++
		for position < len(sorted) && sorted[position].Index == resolved.Index {
			resolved = chooseSharedIndexPivot(byIndex, resolved, sorted[position])
			position++
		}
		byIndex = append(byIndex, resolved)
	}
	normalized := make([]SwingPivot, 0, len(byIndex))
	for _, pivot := range byIndex {
		if len(normalized) == 0 {
			normalized = append(normalized, pivot)
			continue
		}
		last := normalized[len(normalized)-1]
		if last.Type == pivot.Type {
			normalized[len(normalized)-1] = moreExtremePivot(last, pivot)
		} else {
			normalized = append(normalized, pivot)
		}
	}
	return normalized
}
