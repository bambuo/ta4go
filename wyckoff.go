package ta

import (
	"math"

	"github.com/biuware/ta4go/num"
)

type WyckoffCycleType uint8

const (
	WyckoffAccumulation WyckoffCycleType = iota
	WyckoffDistribution
	WyckoffUnknown
)

// String 返回周期的名称。
func (p WyckoffCycleType) String() string {
	switch p {
	case WyckoffAccumulation:
		return "ACCUMULATION"
	case WyckoffDistribution:
		return "DISTRIBUTION"
	default:
		return "UNKNOWN"
	}
}

type WyckoffPhaseType uint8

const (
	WyckoffPhaseA WyckoffPhaseType = iota
	WyckoffPhaseB
	WyckoffPhaseC
	WyckoffPhaseD
	WyckoffPhaseE
)

// String 返回阶段的名称。
func (p WyckoffPhaseType) String() string {
	if p > WyckoffPhaseE {
		return "UNKNOWN"
	}
	return "PHASE_" + string(p.Letter())
}

func (p WyckoffPhaseType) Letter() rune { return rune('A' + p) }

type WyckoffPhase struct {
	CycleType        WyckoffCycleType
	PhaseType        WyckoffPhaseType
	Confidence       float64
	LatestEventIndex int
}

var WyckoffUnknownPhase = WyckoffPhase{CycleType: WyckoffUnknown, PhaseType: WyckoffPhaseA, Confidence: 0, LatestEventIndex: -1}

func (p WyckoffPhase) validate() {
	if p.CycleType > WyckoffUnknown || p.PhaseType > WyckoffPhaseE || math.IsNaN(p.Confidence) || math.IsInf(p.Confidence, 0) || p.Confidence < 0 || p.Confidence > 1 {
		panic("Wyckoff 阶段参数无效")
	}
}

func (p WyckoffPhase) WithConfidence(value float64) WyckoffPhase {
	next := p
	next.Confidence = value
	next.validate()
	return next
}

func (p WyckoffPhase) WithLatestEventIndex(index int) WyckoffPhase {
	next := p
	next.LatestEventIndex = index
	return next
}

type WyckoffVolumeSnapshot struct {
	Volume, RelativeVolume num.Num
	Climax, DryUp          bool
}

type WyckoffVolumeProfile struct {
	volume, shortSMA, longSMA       Indicator
	climaxThreshold, dryUpThreshold num.Num
}

func NewWyckoffVolumeProfile(s *Series, shortWindow, longWindow int, climaxThreshold, dryUpThreshold num.Num) *WyckoffVolumeProfile {
	if shortWindow < 1 || longWindow < shortWindow || !finiteNumber(climaxThreshold) || !finiteNumber(dryUpThreshold) {
		panic("Wyckoff 成交量分布窗口或阈值无效")
	}
	volume := s.Volume()
	return &WyckoffVolumeProfile{volume: volume, shortSMA: volume.SMA(shortWindow), longSMA: volume.SMA(longWindow), climaxThreshold: climaxThreshold, dryUpThreshold: dryUpThreshold}
}

func (p *WyckoffVolumeProfile) Snapshot(index int) WyckoffVolumeSnapshot {
	raw := p.volume.Value(index)
	empty := WyckoffVolumeSnapshot{Volume: num.NaN(), RelativeVolume: num.NaN()}
	if !finiteNumber(raw) {
		return empty
	}
	shortAverage, longAverage := p.shortSMA.Value(index), p.longSMA.Value(index)
	if !finiteNumber(shortAverage) || !finiteNumber(longAverage) || longAverage.IsZero() {
		return WyckoffVolumeSnapshot{Volume: raw, RelativeVolume: num.NaN()}
	}
	ratio := shortAverage.Div(longAverage)
	climax := finiteNumber(ratio) && p.climaxThreshold.Less(ratio)
	dryUp := finiteNumber(ratio) && ratio.Less(p.dryUpThreshold)
	return WyckoffVolumeSnapshot{Volume: raw, RelativeVolume: ratio, Climax: climax, DryUp: dryUp}
}

type WyckoffStructureSnapshot struct {
	RangeLow, RangeHigh                       num.Num
	RangeLowIndex, RangeHighIndex             int
	ClosePrice                                num.Num
	InRange, BrokeAboveRange, BrokeBelowRange bool
}

func emptyWyckoffStructure() WyckoffStructureSnapshot {
	return WyckoffStructureSnapshot{RangeLow: num.NaN(), RangeHigh: num.NaN(), RangeLowIndex: -1, RangeHighIndex: -1, ClosePrice: num.NaN()}
}

type WyckoffStructureTracker struct {
	series                *Series
	high, low, closePrice Indicator
	swingHigh, swingLow   *SwingIndicator
	breakoutTolerance     num.Num
	snapshots             []WyckoffStructureSnapshot
}

func NewWyckoffStructureTracker(s *Series, precedingBars, followingBars, allowedEqualBars int, breakoutTolerance num.Num) *WyckoffStructureTracker {
	if precedingBars < 1 || followingBars < 0 || allowedEqualBars < 0 || !finiteNumber(breakoutTolerance) {
		panic("Wyckoff 结构窗口或突破容差无效")
	}
	t := &WyckoffStructureTracker{series: s, high: s.High(), low: s.Low(), closePrice: s.Close(), swingHigh: s.High().FractalHigh(precedingBars, followingBars, allowedEqualBars), swingLow: s.Low().FractalLow(precedingBars, followingBars, allowedEqualBars), breakoutTolerance: breakoutTolerance, snapshots: make([]WyckoffStructureSnapshot, s.Len())}
	previous := emptyWyckoffStructure()
	for i := range t.snapshots {
		previous = t.compute(i, previous)
		t.snapshots[i] = previous
	}
	return t
}

func (t *WyckoffStructureTracker) compute(index int, previous WyckoffStructureSnapshot) WyckoffStructureSnapshot {
	closePrice := t.closePrice.Value(index)
	if !finiteNumber(closePrice) {
		return emptyWyckoffStructure()
	}
	highIndex, lowIndex := t.swingHigh.LatestSwingIndex(index), t.swingLow.LatestSwingIndex(index)
	rangeHigh, rangeLow := num.NaN(), num.NaN()
	if highIndex >= 0 {
		rangeHigh = t.high.Value(highIndex)
	}
	if lowIndex >= 0 {
		rangeLow = t.low.Value(lowIndex)
	}
	rangeHighIndex, rangeLowIndex := highIndex, lowIndex
	if finiteNumber(previous.RangeHigh) && (!finiteNumber(rangeHigh) || rangeHigh.Less(previous.RangeHigh)) {
		rangeHigh, rangeHighIndex = previous.RangeHigh, previous.RangeHighIndex
	}
	if finiteNumber(previous.RangeLow) && (!finiteNumber(rangeLow) || previous.RangeLow.Less(rangeLow)) {
		rangeLow, rangeLowIndex = previous.RangeLow, previous.RangeLowIndex
	}
	hasRange := finiteNumber(rangeHigh) && finiteNumber(rangeLow)
	inRange := hasRange && !rangeHigh.Less(closePrice) && !closePrice.Less(rangeLow)
	tolerance := num.NaN()
	brokeAbove, brokeBelow := false, false
	if hasRange {
		tolerance = rangeHigh.Sub(rangeLow).Mul(t.breakoutTolerance)
		above := rangeHigh.Add(tolerance)
		below := rangeLow.Sub(tolerance)
		brokeAbove = finiteNumber(above) && above.Less(closePrice)
		brokeBelow = finiteNumber(below) && closePrice.Less(below)
	}
	return WyckoffStructureSnapshot{RangeLow: rangeLow, RangeHigh: rangeHigh, RangeLowIndex: rangeLowIndex, RangeHighIndex: rangeHighIndex, ClosePrice: closePrice, InRange: inRange, BrokeAboveRange: brokeAbove, BrokeBelowRange: brokeBelow}
}

func (t *WyckoffStructureTracker) Snapshot(index int) WyckoffStructureSnapshot {
	if index < 0 || index >= len(t.snapshots) {
		return emptyWyckoffStructure()
	}
	return t.snapshots[index]
}

type WyckoffEvent uint8

const (
	WyckoffPreliminarySupport WyckoffEvent = iota
	WyckoffPreliminarySupply
	WyckoffSellingClimax
	WyckoffBuyingClimax
	WyckoffAutomaticRally
	WyckoffAutomaticReaction
	WyckoffSecondaryTest
	WyckoffSignOfStrength
	WyckoffUpthrust
	WyckoffUpthrustAfterDistribution
	WyckoffSpring
	WyckoffLastPointOfSupport
	WyckoffLastPointOfSupply
	WyckoffRangeBreakout
	WyckoffRangeBreakdown
)

type WyckoffEventSet uint16

func (s *WyckoffEventSet) add(event WyckoffEvent)     { *s |= 1 << event }
func (s WyckoffEventSet) Has(event WyckoffEvent) bool { return s&(1<<event) != 0 }
func (s WyckoffEventSet) Values() []WyckoffEvent {
	var out []WyckoffEvent
	for event := WyckoffPreliminarySupport; event <= WyckoffRangeBreakdown; event++ {
		if s.Has(event) {
			out = append(out, event)
		}
	}
	return out
}

type WyckoffEventDetector struct {
	series                *Series
	high, low, closePrice Indicator
	retestTolerance       num.Num
	lowest, highest       []num.Num
}

func NewWyckoffEventDetector(s *Series, retestTolerance num.Num) *WyckoffEventDetector {
	if !finiteNumber(retestTolerance) {
		panic("Wyckoff 事件容差无效")
	}
	d := &WyckoffEventDetector{series: s, high: s.High(), low: s.Low(), closePrice: s.Close(), retestTolerance: retestTolerance, lowest: make([]num.Num, s.Len()), highest: make([]num.Num, s.Len())}
	lowest, highest := num.NaN(), num.NaN()
	for i := range s.Len() {
		candidateLow, candidateHigh := d.low.Value(i), d.high.Value(i)
		if !finiteNumber(lowest) {
			if finiteNumber(candidateLow) {
				lowest = candidateLow
			}
		} else if finiteNumber(candidateLow) && candidateLow.Less(lowest) {
			lowest = candidateLow
		}
		if !finiteNumber(highest) {
			if finiteNumber(candidateHigh) {
				highest = candidateHigh
			}
		} else if finiteNumber(candidateHigh) && highest.Less(candidateHigh) {
			highest = candidateHigh
		}
		d.lowest[i], d.highest[i] = lowest, highest
	}
	return d
}

func (d *WyckoffEventDetector) near(anchor, value num.Num) bool {
	if !finiteNumber(anchor) || !finiteNumber(value) {
		return false
	}
	return anchor.Sub(value).Abs().Less(anchor.Mul(d.retestTolerance))
}

func (d *WyckoffEventDetector) Detect(index int, structure *WyckoffStructureSnapshot, volume *WyckoffVolumeSnapshot, previous *WyckoffPhase) WyckoffEventSet {
	var events WyckoffEventSet
	if structure == nil || volume == nil || index < 0 || index >= d.series.Len() {
		return events
	}
	closePrice := d.closePrice.Value(index)
	if !finiteNumber(closePrice) {
		return events
	}
	hasRange := finiteNumber(structure.RangeHigh) && finiteNumber(structure.RangeLow)
	priorCycle := WyckoffUnknown
	if previous != nil {
		priorCycle = previous.CycleType
	}
	newLow := finiteNumber(d.low.Value(index)) && !(index > 0 && finiteNumber(d.lowest[index-1]) && !d.low.Value(index).Less(d.lowest[index-1]))
	newHigh := finiteNumber(d.high.Value(index)) && !(index > 0 && finiteNumber(d.highest[index-1]) && !d.highest[index-1].Less(d.high.Value(index)))
	if !hasRange && volume.Climax {
		if newLow {
			events.add(WyckoffSellingClimax)
		}
		if newHigh {
			events.add(WyckoffBuyingClimax)
		}
	}
	if !hasRange {
		return events
	}
	if volume.Climax && d.near(structure.RangeLow, closePrice) && priorCycle != WyckoffDistribution {
		events.add(WyckoffSellingClimax)
	}
	if volume.Climax && d.near(structure.RangeHigh, closePrice) && priorCycle != WyckoffAccumulation {
		events.add(WyckoffBuyingClimax)
	}
	if structure.InRange && volume.Climax {
		width := structure.RangeHigh.Sub(structure.RangeLow)
		if closePrice.Less(structure.RangeLow.Add(width.Mul(d.retestTolerance))) {
			events.add(WyckoffPreliminarySupport)
		}
		if structure.RangeHigh.Sub(width.Mul(d.retestTolerance)).Less(closePrice) {
			events.add(WyckoffPreliminarySupply)
		}
	}
	if structure.BrokeAboveRange {
		events.add(WyckoffRangeBreakout)
		if volume.Climax {
			if priorCycle == WyckoffAccumulation {
				events.add(WyckoffSignOfStrength)
			} else {
				events.add(WyckoffBuyingClimax)
			}
		}
	}
	if structure.BrokeBelowRange {
		events.add(WyckoffRangeBreakdown)
		if volume.Climax && (priorCycle == WyckoffAccumulation || priorCycle == WyckoffUnknown) {
			events.add(WyckoffSpring)
		}
	}
	if d.near(structure.RangeLow, closePrice) && volume.DryUp {
		events.add(WyckoffLastPointOfSupport)
	}
	if d.near(structure.RangeHigh, closePrice) && volume.DryUp {
		events.add(WyckoffLastPointOfSupply)
	}
	if structure.InRange && !volume.Climax && !volume.DryUp {
		events.add(WyckoffSecondaryTest)
	}
	if structure.BrokeAboveRange && !volume.Climax {
		events.add(WyckoffUpthrust)
	}
	if structure.BrokeAboveRange && volume.DryUp {
		events.add(WyckoffUpthrustAfterDistribution)
	}
	return events
}
