package ta

import (
	"errors"
	"math"

	"github.com/biuware/ta4go/num"
)

const (
	DefaultMaxTrendLineSwingPoints    = 64
	DefaultMaxTrendLineCandidatePairs = 2048
	MaxTrendLineSwingPoints           = 512
	MaxTrendLineCandidatePairs        = MaxTrendLineSwingPoints * (MaxTrendLineSwingPoints - 1) / 2
)

type TrendLineSide uint8

const (
	TrendLineSupport TrendLineSide = iota
	TrendLineResistance
)

func (s TrendLineSide) violates(projected, swingPrice num.Num) bool {
	if s == TrendLineSupport {
		return swingPrice.Less(projected)
	}
	return projected.Less(swingPrice)
}
func (s TrendLineSide) pickExtreme(current, candidate num.Num, hasCurrent bool) num.Num {
	if !hasCurrent || s == TrendLineSupport && candidate.Less(current) || s == TrendLineResistance && current.Less(candidate) {
		return candidate
	}
	return current
}
func (s TrendLineSide) barPrice(bar Bar) num.Num {
	if s == TrendLineSupport {
		return bar.Low
	}
	return bar.High
}

// TrendLineToleranceMode 指定趋势线触碰容差的解释方式。
type TrendLineToleranceMode uint8

const (
	PercentageTolerance TrendLineToleranceMode = iota
	AbsoluteTolerance
	TickSizeTolerance
)

// TrendLineToleranceSettings 控制波段点到趋势线多远仍视为触碰。
type TrendLineToleranceSettings struct {
	Mode            TrendLineToleranceMode
	Value           float64
	MinimumAbsolute float64
}

func DefaultTrendLineToleranceSettings() TrendLineToleranceSettings {
	return PercentageTrendLineTolerance(.02, 1e-9)
}
func PercentageTrendLineTolerance(fraction, minimum float64) TrendLineToleranceSettings {
	x := TrendLineToleranceSettings{PercentageTolerance, fraction, max(0, minimum)}
	x.validate()
	return x
}
func AbsoluteTrendLineTolerance(value float64) TrendLineToleranceSettings {
	x := TrendLineToleranceSettings{AbsoluteTolerance, value, 0}
	x.validate()
	return x
}
func TickSizeTrendLineTolerance(value float64) TrendLineToleranceSettings {
	x := TrendLineToleranceSettings{TickSizeTolerance, value, 0}
	x.validate()
	return x
}
func (t TrendLineToleranceSettings) validate() {
	if math.IsNaN(t.Value) || math.IsInf(t.Value, 0) || t.Value < 0 || t.Mode == PercentageTolerance && t.Value > 1 || t.Mode > TickSizeTolerance {
		panic("趋势线触碰容差无效")
	}
	if math.IsNaN(t.MinimumAbsolute) || math.IsInf(t.MinimumAbsolute, 0) {
		panic("趋势线最小绝对容差必须有限")
	}
}
func (t TrendLineToleranceSettings) toleranceFor(swingRange, prototype num.Num) num.Num {
	minimum := prototypeNumber(prototype, max(0, t.MinimumAbsolute))
	var tolerance num.Num
	switch t.Mode {
	case AbsoluteTolerance, TickSizeTolerance:
		tolerance = prototypeNumber(prototype, t.Value)
	default:
		if !finiteNumber(swingRange) {
			return num.NaN()
		}
		tolerance = swingRange.Mul(prototypeNumber(prototype, t.Value))
	}
	if tolerance.IsNaN() || tolerance.IsZero() {
		return minimum
	}
	if tolerance.Less(minimum) {
		return minimum
	}
	return tolerance
}

// TrendLineScoringWeights 是五项评分权重，和必须为一。
type TrendLineScoringWeights struct {
	TouchCount, TouchesExtreme, OutsideCount, AverageDeviation, AnchorRecency float64
}

func DefaultTrendLineScoringWeights() TrendLineScoringWeights {
	return TrendLineScoringWeights{.10, .15, .05, .65, .05}
}
func TouchCountTrendLineWeights() TrendLineScoringWeights {
	return TrendLineScoringWeights{.55, .05, .20, .15, .05}
}
func ExtremeSwingTrendLineWeights() TrendLineScoringWeights {
	return TrendLineScoringWeights{.20, .50, .10, .15, .05}
}
func NewTrendLineScoringWeights(touch, extreme, outside, deviation, recency float64) (TrendLineScoringWeights, error) {
	w := TrendLineScoringWeights{touch, extreme, outside, deviation, recency}
	if err := w.validate(); err != nil {
		return TrendLineScoringWeights{}, err
	}
	return w, nil
}
func (w TrendLineScoringWeights) validate() error {
	for _, value := range []float64{w.TouchCount, w.TouchesExtreme, w.OutsideCount, w.AverageDeviation, w.AnchorRecency} {
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 1 {
			return errors.New("趋势线评分权重必须位于零至一")
		}
	}
	if math.Abs(1-(w.TouchCount+w.TouchesExtreme+w.OutsideCount+w.AverageDeviation+w.AnchorRecency)) > 1e-6 {
		return errors.New("趋势线评分权重之和必须为一")
	}
	return nil
}

// TrendLineConfig 汇总趋势线窗口、评分和容差参数。零值字段回退到默认配置。
type TrendLineConfig struct {
	BarCount                   int
	Weights                    TrendLineScoringWeights
	Tolerance                  *TrendLineToleranceSettings
	MaxSwingPointsForTrendline int
	MaxCandidatePairs          int
	Causal                     bool
}

func DefaultTrendLineConfig() TrendLineConfig {
	return TrendLineConfig{MaxSwingPointsForTrendline: DefaultMaxTrendLineSwingPoints, MaxCandidatePairs: DefaultMaxTrendLineCandidatePairs}
}

// TrendLineSegment 保存当前选定趋势线的几何和评分信息。
type TrendLineSegment struct {
	FirstIndex, SecondIndex  int
	Slope, Intercept         num.Num
	TouchCount, OutsideCount int
	TouchesExtreme           bool
	Score                    float64
	WindowStart, WindowEnd   int
}

type trendLineCandidate struct {
	firstIndex, secondIndex  int
	slope, intercept         num.Num
	touchCount, outsideCount int
	touchesExtreme           bool
	score                    float64
	windowStart, windowEnd   int
}

// TrendLineIndicator 实现支撑与阻力趋势线的公共候选搜索和评分。
type TrendLineIndicator struct {
	series     *Series
	swing      RecentSwingIndicator
	price      Indicator
	barCount   int
	side       TrendLineSide
	weights    TrendLineScoringWeights
	tolerance  TrendLineToleranceSettings
	maxSwings  int
	maxPairs   int
	causal     bool
	latest     *trendLineCandidate
	values     []num.Num
	unstable   int
	baseMillis int64
	component  *ComponentDescriptor
}

func newTrendLineIndicator(swing RecentSwingIndicator, side TrendLineSide, config TrendLineConfig) *TrendLineIndicator {
	if swing == nil {
		panic("趋势线需要有效摆动指标")
	}
	price := swing.PriceIndicator()
	if price.series == nil {
		panic("摆动指标必须提供价格来源")
	}
	series := price.series
	if config.BarCount == 0 {
		config.BarCount = max(2, series.Len())
	}
	if config.Weights == (TrendLineScoringWeights{}) {
		config.Weights = DefaultTrendLineScoringWeights()
	}
	if err := config.Weights.validate(); err != nil {
		panic(err)
	}
	if config.Tolerance == nil {
		value := DefaultTrendLineToleranceSettings()
		config.Tolerance = &value
	} else {
		config.Tolerance.validate()
	}
	if config.MaxSwingPointsForTrendline == 0 {
		config.MaxSwingPointsForTrendline = DefaultMaxTrendLineSwingPoints
	}
	if config.MaxCandidatePairs == 0 {
		config.MaxCandidatePairs = DefaultMaxTrendLineCandidatePairs
	}
	if config.BarCount < 2 || config.MaxSwingPointsForTrendline < 2 || config.MaxSwingPointsForTrendline > MaxTrendLineSwingPoints || config.MaxCandidatePairs < 1 || config.MaxCandidatePairs > MaxTrendLineCandidatePairs || side > TrendLineResistance {
		panic("趋势线窗口或搜索上限配置无效")
	}
	x := &TrendLineIndicator{series: series, swing: swing, price: price, barCount: config.BarCount, side: side,
		weights: config.Weights, tolerance: *config.Tolerance, maxSwings: config.MaxSwingPointsForTrendline,
		maxPairs: config.MaxCandidatePairs, causal: config.Causal}
	typeName := "TrendLineSupportIndicator"
	if side == TrendLineResistance {
		typeName = "TrendLineResistanceIndicator"
	}
	parameters := []ComponentParameter{
		{"barCount", x.barCount},
		{"touchCountWeight", x.weights.TouchCount}, {"touchesExtremeWeight", x.weights.TouchesExtreme},
		{"outsideCountWeight", x.weights.OutsideCount}, {"averageDeviationWeight", x.weights.AverageDeviation},
		{"anchorRecencyWeight", x.weights.AnchorRecency},
		{"maxSwingPointsForTrendline", x.maxSwings}, {"maxCandidatePairs", x.maxPairs},
		{"toleranceMode", trendLineToleranceModeName(x.tolerance.Mode)}, {"toleranceValue", x.tolerance.Value},
		{"toleranceMinimum", x.tolerance.MinimumAbsolute},
	}
	if x.causal {
		parameters = append(parameters, ComponentParameter{"causal", true})
	}
	descriptor := NewComponentDescriptorBuilder().WithType(typeName).WithOrderedParameters(parameters)
	if indicator, ok := swing.(*SwingIndicator); ok && indicator.component != nil {
		descriptor.AddComponent(indicator.component)
	} else {
		descriptor.AddComponent(swing.Indicator().serializationChild())
	}
	x.component = descriptor.Build()
	if config.Causal {
		x.unstable = min(math.MaxInt32, swing.UnstableBars()+x.barCount-1)
	} else {
		x.unstable = swing.UnstableBars()
	}
	x.values = make([]num.Num, series.Len())
	for i := range x.values {
		x.values[i] = num.NaN()
	}
	if series.Len() == 0 {
		return x
	}
	x.baseMillis = series.Bar(0).End.UnixMilli()
	if x.causal {
		for i := range series.Len() {
			if candidate := x.fitWindowEndingAt(i); candidate != nil {
				x.values[i] = x.valueAt(candidate, i)
			}
		}
		x.latest = x.fitWindowEndingAt(series.Len() - 1)
	} else {
		x.latest = x.fitWindowEndingAt(series.Len() - 1)
		windowStart := max(0, series.Len()-x.barCount)
		if x.latest != nil {
			for i := windowStart; i < series.Len(); i++ {
				x.values[i] = x.valueAt(x.latest, i)
			}
		}
	}
	return x
}

func (x *TrendLineIndicator) Value(index int) num.Num { return x.values[index] }
func (x *TrendLineIndicator) UnstableBars() int       { return x.unstable }
func (x *TrendLineIndicator) Indicator() Indicator {
	result := Indicator{series: x.series, values: x.values, unstable: x.unstable}
	result.component = x.component
	return result
}
func (x *TrendLineIndicator) IsCausal() bool                                { return x.causal }
func (x *TrendLineIndicator) ScoringWeights() TrendLineScoringWeights       { return x.weights }
func (x *TrendLineIndicator) ToleranceSettings() TrendLineToleranceSettings { return x.tolerance }
func (x *TrendLineIndicator) MaxSwingPointsForTrendline() int               { return x.maxSwings }
func (x *TrendLineIndicator) MaxCandidatePairs() int                        { return x.maxPairs }
func (x *TrendLineIndicator) SwingPointIndexes() []int                      { return x.swing.SwingPointIndexes() }

func trendLineToleranceModeName(mode TrendLineToleranceMode) string {
	switch mode {
	case AbsoluteTolerance:
		return "ABSOLUTE"
	case TickSizeTolerance:
		return "TICK_SIZE"
	default:
		return "PERCENTAGE"
	}
}

func (x *TrendLineIndicator) CurrentSegment() *TrendLineSegment {
	if x.latest == nil {
		return nil
	}
	c := x.latest
	return &TrendLineSegment{c.firstIndex, c.secondIndex, c.slope, c.intercept, c.touchCount, c.outsideCount, c.touchesExtreme, c.score, c.windowStart, c.windowEnd}
}

func (x *TrendLineIndicator) fitWindowEndingAt(windowEnd int) *trendLineCandidate {
	windowStart := max(0, windowEnd-x.barCount+1)
	swings := x.windowedSwings(windowStart, windowEnd, x.swing.SwingPointIndexesBetween(windowStart, windowEnd))
	geometries := x.buildGeometries(windowStart, windowEnd, swings)
	if len(geometries) == 0 {
		return nil
	}
	return x.selectBest(geometries, windowEnd, x.resolvePrice(windowEnd))
}

func (x *TrendLineIndicator) windowedSwings(windowStart, windowEnd int, points []int) []int {
	out := make([]int, 0, len(points))
	for _, index := range points {
		if index >= windowStart && index <= windowEnd && finiteNumber(x.swingPrice(index)) {
			out = append(out, index)
		}
	}
	if len(out) > x.maxSwings {
		out = out[len(out)-x.maxSwings:]
	}
	return out
}

func (x *TrendLineIndicator) resolvePrice(index int) num.Num {
	value := x.price.Value(index)
	if !value.IsNaN() {
		return value
	}
	if index < 0 || index >= x.series.Len() {
		return value
	}
	return x.side.barPrice(x.series.Bar(index))
}

func (x *TrendLineIndicator) swingPrice(index int) num.Num {
	value := x.price.Value(index)
	if !value.IsNaN() {
		return value
	}
	fallback := x.side.barPrice(x.series.Bar(index))
	if fallback.IsNaN() {
		return value
	}
	return fallback
}

func (x *TrendLineIndicator) coordinate(index int) num.Num {
	if index < 0 || index >= x.series.Len() {
		return num.NaN()
	}
	prototype := x.series.Bar(0).Close.FromFloat(0)
	return prototypeNumber(prototype, float64(x.series.Bar(index).End.UnixMilli()-x.baseMillis))
}

func (x *TrendLineIndicator) extremePrice(points []int) num.Num {
	extreme, has := num.NaN(), false
	for _, index := range points {
		price := x.swingPrice(index)
		if price.IsNaN() {
			continue
		}
		extreme, has = x.side.pickExtreme(extreme, price, has), true
	}
	if !has {
		return num.NaN()
	}
	return extreme
}

func (x *TrendLineIndicator) swingRange(points []int) num.Num {
	minimum, maximum, has := num.NaN(), num.NaN(), false
	for _, index := range points {
		price := x.swingPrice(index)
		if price.IsNaN() {
			continue
		}
		if !has || price.Less(minimum) {
			minimum = price
		}
		if !has || maximum.Less(price) {
			maximum = price
		}
		has = true
	}
	if !has {
		return num.NaN()
	}
	rangeValue := maximum.Sub(minimum)
	if rangeValue.IsZero() {
		return prototypeNumber(x.series.Bar(0).Close.FromFloat(0), 1e-9)
	}
	return rangeValue
}

func (x *TrendLineIndicator) buildGeometries(windowStart, windowEnd int, points []int) []*trendLineCandidate {
	if len(points) < 2 {
		return nil
	}
	extreme, swingRange := x.extremePrice(points), x.swingRange(points)
	if extreme.IsNaN() || swingRange.IsNaN() {
		return nil
	}
	windowLength := windowEnd - windowStart + 1
	geometries := make([]*trendLineCandidate, 0)
	for i := range len(points) - 1 {
		for j := i + 1; j < len(points); j++ {
			candidate := x.buildCandidate(points[i], points[j], points, windowStart, windowLength, extreme, swingRange)
			if candidate != nil {
				geometries = append(geometries, candidate)
				if len(geometries) >= x.maxPairs {
					return geometries
				}
			}
		}
	}
	return geometries
}

func (x *TrendLineIndicator) buildCandidate(first, second int, points []int, windowStart, windowLength int, extreme, swingRange num.Num) *trendLineCandidate {
	firstValue, secondValue := x.swingPrice(first), x.swingPrice(second)
	if firstValue.IsNaN() || secondValue.IsNaN() {
		return nil
	}
	x1, x2 := x.coordinate(first), x.coordinate(second)
	denominator := x2.Sub(x1)
	if denominator.IsNaN() || denominator.IsZero() {
		return nil
	}
	slope := secondValue.Sub(firstValue).Div(denominator)
	if slope.IsNaN() {
		return nil
	}
	intercept := firstValue.Sub(slope.Mul(x1))
	if intercept.IsNaN() {
		return nil
	}
	prototype := x.series.Bar(0).Close.FromFloat(0)
	tolerance := x.tolerance.toleranceFor(swingRange, prototype)
	touchCount, outsideCount := 0, 0
	touchesExtreme := false
	totalDeviation := prototype.FromFloat(0)
	for _, index := range points {
		price := x.swingPrice(index)
		if price.IsNaN() {
			return nil
		}
		projected := slope.Mul(x.coordinate(index)).Add(intercept)
		if projected.IsNaN() {
			return nil
		}
		isAnchor := index == first || index == second
		deviation := projected.Sub(price).Abs()
		touches := isAnchor || !tolerance.IsNaN() && (deviation.IsZero() || atMost(deviation, tolerance))
		if touches {
			touchCount++
			if !extreme.IsNaN() && price.Equal(extreme) {
				touchesExtreme = true
			}
		} else {
			outsideCount++
			if x.side.violates(projected, price) {
				return nil
			}
		}
		totalDeviation = totalDeviation.Add(deviation)
	}
	recent := max(first, second)
	recency := min(1.0, max(0.0, float64(recent-windowStart)/float64(windowLength)))
	touchScore := float64(touchCount) / float64(len(points))
	extremeScore := 0.0
	if touchesExtreme {
		extremeScore = 1
	}
	outsidePenalty := min(outsideCount, len(points))
	outsideScore := 1 - float64(outsidePenalty)/float64(len(points))
	averageDeviation := totalDeviation.Float64() / float64(len(points))
	rangeValue := swingRange.Float64()
	normalizedDeviation := 0.0
	if !math.IsNaN(rangeValue) && rangeValue > 0 {
		normalizedDeviation = min(1, averageDeviation/rangeValue)
	}
	proximityScore := 1 - normalizedDeviation
	score := x.weights.TouchCount*touchScore + x.weights.TouchesExtreme*extremeScore +
		x.weights.OutsideCount*outsideScore + x.weights.AverageDeviation*proximityScore + x.weights.AnchorRecency*recency
	return &trendLineCandidate{first, second, slope, intercept, touchCount, outsideCount, touchesExtreme, score, windowStart, windowStart + windowLength - 1}
}

func (x *TrendLineIndicator) valueAt(candidate *trendLineCandidate, index int) num.Num {
	return candidate.slope.Mul(x.coordinate(index)).Add(candidate.intercept)
}

func (x *TrendLineIndicator) selectBest(candidates []*trendLineCandidate, evaluationIndex int, evaluationPrice num.Num) *trendLineCandidate {
	var best *trendLineCandidate
	for _, candidate := range candidates {
		projected := x.valueAt(candidate, evaluationIndex)
		if projected.IsNaN() {
			continue
		}
		if best == nil || x.better(candidate, best, evaluationPrice) {
			best = candidate
		}
	}
	return best
}

func (x *TrendLineIndicator) better(a, b *trendLineCandidate, price num.Num) bool {
	if a.score != b.score {
		return a.score > b.score
	}
	if a.touchCount != b.touchCount {
		return a.touchCount > b.touchCount
	}
	if a.outsideCount != b.outsideCount {
		return a.outsideCount < b.outsideCount
	}
	if span, other := a.secondIndex-a.firstIndex, b.secondIndex-b.firstIndex; span != other {
		return span > other
	}
	if finiteNumber(price) {
		distance := x.valueAt(a, a.windowEnd).Sub(price).Abs()
		otherDistance := x.valueAt(b, b.windowEnd).Sub(price).Abs()
		if distance.Less(otherDistance) {
			return true
		}
		if otherDistance.Less(distance) {
			return false
		}
	}
	return a.secondIndex > b.secondIndex
}

// TrendLineSupportIndicator 是连接波段低点并位于价格下方的趋势线。
type TrendLineSupportIndicator struct{ *TrendLineIndicator }

// TrendLineResistanceIndicator 是连接波段高点并位于价格上方的趋势线。
type TrendLineResistanceIndicator struct{ *TrendLineIndicator }

func NewTrendLineSupportIndicator(swing RecentSwingIndicator, config TrendLineConfig) *TrendLineSupportIndicator {
	return &TrendLineSupportIndicator{newTrendLineIndicator(swing, TrendLineSupport, config)}
}
func NewTrendLineResistanceIndicator(swing RecentSwingIndicator, config TrendLineConfig) *TrendLineResistanceIndicator {
	return &TrendLineResistanceIndicator{newTrendLineIndicator(swing, TrendLineResistance, config)}
}
func NewSeriesTrendLineSupportIndicator(series *Series, surrounding, barCount int, weights TrendLineScoringWeights) *TrendLineSupportIndicator {
	low := series.Low()
	swing := low.FractalLow(surrounding, surrounding, 0)
	return NewTrendLineSupportIndicator(swing, TrendLineConfig{BarCount: barCount, Weights: weights})
}
func NewSeriesTrendLineResistanceIndicator(series *Series, surrounding, barCount int, weights TrendLineScoringWeights) *TrendLineResistanceIndicator {
	high := series.High()
	swing := high.FractalHigh(surrounding, surrounding, 0)
	return NewTrendLineResistanceIndicator(swing, TrendLineConfig{BarCount: barCount, Weights: weights})
}
