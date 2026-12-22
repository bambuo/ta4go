package ta

import (
	"math"

	"github.com/biuware/ta4go/num"
)

type WyckoffConfig struct {
	PrecedingSwingBars, FollowingSwingBars, AllowedEqualSwingBars       int
	VolumeShortWindow, VolumeLongWindow                                 int
	BreakoutTolerance, RetestTolerance, ClimaxThreshold, DryUpThreshold num.Num
}

func DefaultWyckoffConfig() WyckoffConfig {
	read := func(text string) num.Num {
		value, err := num.Parse(text)
		if err != nil {
			panic(err)
		}
		return value
	}
	return WyckoffConfig{
		PrecedingSwingBars: 3, FollowingSwingBars: 3, AllowedEqualSwingBars: 1,
		VolumeShortWindow: 5, VolumeLongWindow: 20,
		BreakoutTolerance: read(".02"), RetestTolerance: read(".05"),
		ClimaxThreshold: read("1.6"), DryUpThreshold: read(".7"),
	}
}

func (c WyckoffConfig) validate() {
	for _, value := range []num.Num{c.BreakoutTolerance, c.RetestTolerance, c.ClimaxThreshold, c.DryUpThreshold} {
		if !finiteNumber(value) || value.Less(value.FromFloat(0)) {
			panic("Wyckoff 容差和成交量阈值必须是非负有限数")
		}
	}
	if c.PrecedingSwingBars < 1 || c.FollowingSwingBars < 0 || c.AllowedEqualSwingBars < 0 || c.VolumeShortWindow < 1 || c.VolumeLongWindow < c.VolumeShortWindow {
		panic("Wyckoff 摆动窗口或成交量窗口无效")
	}
}

// WyckoffPhaseIndicator 逐根组合区间结构、成交量与事件，输出积累或派发阶段。
type WyckoffPhaseIndicator struct {
	series      *Series
	config      WyckoffConfig
	structure   *WyckoffStructureTracker
	volumes     *WyckoffVolumeProfile
	detector    *WyckoffEventDetector
	phases      []WyckoffPhase
	transitions []int
	snapshots   []WyckoffStructureSnapshot
	unstable    int
}

func NewWyckoffPhaseIndicator(s *Series) *WyckoffPhaseIndicator {
	return NewWyckoffPhaseIndicatorWith(s, DefaultWyckoffConfig())
}

func NewWyckoffPhaseIndicatorWith(s *Series, config WyckoffConfig) *WyckoffPhaseIndicator {
	config.validate()
	x := &WyckoffPhaseIndicator{
		series:    s,
		config:    config,
		structure: NewWyckoffStructureTracker(s, config.PrecedingSwingBars, config.FollowingSwingBars, config.AllowedEqualSwingBars, config.BreakoutTolerance),
		volumes:   NewWyckoffVolumeProfile(s, config.VolumeShortWindow, config.VolumeLongWindow, config.ClimaxThreshold, config.DryUpThreshold),
		detector:  NewWyckoffEventDetector(s, config.RetestTolerance),
		unstable:  max(config.PrecedingSwingBars+config.FollowingSwingBars, max(0, config.VolumeLongWindow-1)),
	}
	n := s.Len()
	x.phases = make([]WyckoffPhase, n)
	x.transitions = make([]int, n)
	x.snapshots = make([]WyckoffStructureSnapshot, n)
	lastTransition := -1
	for i := range n {
		previous := WyckoffUnknownPhase
		if i > 0 {
			previous = x.phases[i-1]
		}
		if i < x.unstable {
			x.phases[i] = WyckoffUnknownPhase
			x.transitions[i] = lastTransition
			x.snapshots[i] = x.structure.Snapshot(i)
			continue
		}
		structure, volume := x.structure.Snapshot(i), x.volumes.Snapshot(i)
		x.snapshots[i] = structure
		decayed := previous
		decayed.Confidence = math.Max(0, previous.Confidence*.95)
		events := x.detector.Detect(i, &structure, &volume, &previous)
		next := wyckoffTransition(decayed, events)
		if previous.CycleType != next.CycleType || previous.PhaseType != next.PhaseType {
			lastTransition = i
		}
		x.transitions[i] = lastTransition
		if len(events.Values()) > 0 {
			next.LatestEventIndex = i
		}
		x.phases[i] = next
	}
	return x
}

func wyckoffTransition(previous WyckoffPhase, events WyckoffEventSet) WyckoffPhase {
	cycle, phase, confidence := previous.CycleType, previous.PhaseType, previous.Confidence
	promotedToDistributionC := false
	if events.Has(WyckoffSellingClimax) {
		cycle, phase, confidence = WyckoffAccumulation, WyckoffPhaseA, math.Max(confidence, .4)
	}
	if events.Has(WyckoffAutomaticRally) || events.Has(WyckoffSecondaryTest) {
		if cycle == WyckoffAccumulation && phase <= WyckoffPhaseB {
			phase, confidence = WyckoffPhaseB, math.Max(confidence, .55)
		}
	}
	if events.Has(WyckoffSpring) || events.Has(WyckoffLastPointOfSupport) {
		if cycle == WyckoffAccumulation && phase <= WyckoffPhaseC {
			phase, confidence = WyckoffPhaseC, math.Max(confidence, .7)
		}
	}
	if events.Has(WyckoffSignOfStrength) {
		if cycle == WyckoffAccumulation && phase <= WyckoffPhaseD {
			phase, confidence = WyckoffPhaseD, math.Max(confidence, .85)
		}
	}
	if events.Has(WyckoffRangeBreakout) {
		if cycle == WyckoffAccumulation && phase <= WyckoffPhaseE {
			phase, confidence = WyckoffPhaseE, math.Max(confidence, .95)
		}
	}
	if events.Has(WyckoffBuyingClimax) {
		cycle, phase, confidence = WyckoffDistribution, WyckoffPhaseA, math.Max(confidence, .4)
	}
	if events.Has(WyckoffUpthrust) || events.Has(WyckoffSecondaryTest) {
		if cycle == WyckoffDistribution && phase <= WyckoffPhaseB {
			phase, confidence = WyckoffPhaseB, math.Max(confidence, .55)
		}
	}
	if events.Has(WyckoffUpthrustAfterDistribution) || events.Has(WyckoffLastPointOfSupply) {
		if cycle == WyckoffDistribution && phase <= WyckoffPhaseC {
			promotedToDistributionC = phase < WyckoffPhaseC
			phase, confidence = WyckoffPhaseC, math.Max(confidence, .7)
		}
	}
	if events.Has(WyckoffRangeBreakdown) {
		if cycle == WyckoffDistribution && phase <= WyckoffPhaseE {
			phase, confidence = WyckoffPhaseE, math.Max(confidence, .95)
		}
	}
	if events.Has(WyckoffLastPointOfSupply) && cycle == WyckoffDistribution && !promotedToDistributionC && phase <= WyckoffPhaseD {
		phase, confidence = WyckoffPhaseD, math.Max(confidence, .85)
	}
	if confidence < .15 {
		cycle, phase = WyckoffUnknown, WyckoffPhaseA
	}
	return WyckoffPhase{CycleType: cycle, PhaseType: phase, Confidence: math.Min(confidence, 1), LatestEventIndex: previous.LatestEventIndex}
}

func (x *WyckoffPhaseIndicator) Value(index int) WyckoffPhase { return x.phases[index] }
func (x *WyckoffPhaseIndicator) UnstableBars() int            { return x.unstable }

// SerializationDescriptor 返回 Wyckoff 阶段指标的规范描述符。
func (x *WyckoffPhaseIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("WyckoffPhaseIndicator").WithOrderedParameters([]ComponentParameter{
		{"precedingSwingBars", x.config.PrecedingSwingBars}, {"followingSwingBars", x.config.FollowingSwingBars},
		{"allowedEqualSwingBars", x.config.AllowedEqualSwingBars}, {"volumeShortWindow", x.config.VolumeShortWindow},
		{"volumeLongWindow", x.config.VolumeLongWindow}, {"breakoutTolerance", descriptorNumberText(x.config.BreakoutTolerance)},
		{"retestTolerance", descriptorNumberText(x.config.RetestTolerance)}, {"climaxThreshold", descriptorNumberText(x.config.ClimaxThreshold)},
		{"dryUpThreshold", descriptorNumberText(x.config.DryUpThreshold)},
	}).Build()
}
func (x *WyckoffPhaseIndicator) TradingRangeHigh(index int) num.Num {
	return x.snapshots[index].RangeHigh
}
func (x *WyckoffPhaseIndicator) TradingRangeLow(index int) num.Num {
	return x.snapshots[index].RangeLow
}
func (x *WyckoffPhaseIndicator) LastPhaseTransitionIndex(index int) int {
	if index < 0 || index >= len(x.transitions) {
		return -1
	}
	return x.transitions[index]
}
