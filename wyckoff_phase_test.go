package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func TestWyckoffPhaseProperties(t *testing.T) {
	s := wyckoffSyntheticSeries(t, 96)
	cases := []struct {
		name      string
		config    ta.WyckoffConfig
		unstable  int
		useSimple bool
	}{
		{"default", ta.DefaultWyckoffConfig(), 19, true},
		{"custom", ta.WyckoffConfig{
			PrecedingSwingBars: 2, FollowingSwingBars: 2, AllowedEqualSwingBars: 0,
			VolumeShortWindow: 3, VolumeLongWindow: 10,
			BreakoutTolerance: parse(t, ".01"), RetestTolerance: parse(t, ".04"),
			ClimaxThreshold: parse(t, "1.3"), DryUpThreshold: parse(t, ".75"),
		}, 9, false},
		{"swingWindowDominant", ta.WyckoffConfig{
			PrecedingSwingBars: 5, FollowingSwingBars: 4, AllowedEqualSwingBars: 0,
			VolumeShortWindow: 2, VolumeLongWindow: 4,
			BreakoutTolerance: parse(t, ".01"), RetestTolerance: parse(t, ".03"),
			ClimaxThreshold: parse(t, "1.2"), DryUpThreshold: parse(t, ".8"),
		}, 9, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var indicator *ta.WyckoffPhaseIndicator
			if tc.useSimple {
				indicator = ta.NewWyckoffPhaseIndicator(s)
			} else {
				indicator = ta.NewWyckoffPhaseIndicatorWith(s, tc.config)
			}
			rebuilt := ta.NewWyckoffPhaseIndicatorWith(s, tc.config)
			if indicator.UnstableBars() != tc.unstable {
				t.Fatalf("%s 预热长度为 %d，预期为 %d", tc.name, indicator.UnstableBars(), tc.unstable)
			}
			tracker := ta.NewWyckoffStructureTracker(s, tc.config.PrecedingSwingBars, tc.config.FollowingSwingBars,
				tc.config.AllowedEqualSwingBars, tc.config.BreakoutTolerance)
			profile := ta.NewWyckoffVolumeProfile(s, tc.config.VolumeShortWindow, tc.config.VolumeLongWindow,
				tc.config.ClimaxThreshold, tc.config.DryUpThreshold)
			detector := ta.NewWyckoffEventDetector(s, tc.config.RetestTolerance)
			sawRange, sawEvent, sawTransition := false, false, false
			previousTransition := -1
			for i := 0; i < s.Len(); i++ {
				phase := indicator.Value(i)
				if phase != rebuilt.Value(i) {
					t.Fatalf("%s 第 %d 根阶段不可复现：%+v / %+v", tc.name, i, phase, rebuilt.Value(i))
				}
				if phase.CycleType > ta.WyckoffUnknown || phase.PhaseType > ta.WyckoffPhaseE {
					t.Fatalf("%s 第 %d 根阶段枚举非法：%+v", tc.name, i, phase)
				}
				if !(phase.Confidence >= 0 && phase.Confidence <= 1) {
					t.Fatalf("%s 第 %d 根置信度 %g 超出 [0,1]", tc.name, i, phase.Confidence)
				}
				if phase.LatestEventIndex < -1 || phase.LatestEventIndex > i {
					t.Fatalf("%s 第 %d 根最近事件索引 %d 越界", tc.name, i, phase.LatestEventIndex)
				}
				if phase.LatestEventIndex >= 0 && phase.LatestEventIndex < indicator.UnstableBars() {
					t.Fatalf("%s 第 %d 根在预热期内记录了事件索引 %d", tc.name, i, phase.LatestEventIndex)
				}
				transition := indicator.LastPhaseTransitionIndex(i)
				if transition != rebuilt.LastPhaseTransitionIndex(i) {
					t.Fatalf("%s 第 %d 根阶段转换索引不可复现：%d / %d", tc.name, i, transition, rebuilt.LastPhaseTransitionIndex(i))
				}
				if transition < -1 || transition > i || transition < previousTransition {
					t.Fatalf("%s 第 %d 根转换索引 %d 不单调或越界，上一索引 %d", tc.name, i, transition, previousTransition)
				}
				low, high := indicator.TradingRangeLow(i), indicator.TradingRangeHigh(i)
				wantLow, wantHigh := tracker.Snapshot(i).RangeLow, tracker.Snapshot(i).RangeHigh
				if !sameSwingNum(low, rebuilt.TradingRangeLow(i)) || !sameSwingNum(high, rebuilt.TradingRangeHigh(i)) ||
					!sameSwingNum(low, wantLow) || !sameSwingNum(high, wantHigh) {
					t.Fatalf("%s 第 %d 根区间 %s..%s 与结构快照 %s..%s 不一致", tc.name, i, low, high, wantLow, wantHigh)
				}
				if (!low.IsNaN() && !wyckoffFinitePositive(low)) || (!high.IsNaN() && !wyckoffFinitePositive(high)) {
					t.Fatalf("%s 第 %d 根区间边界非有限正数：%s..%s", tc.name, i, low, high)
				}
				if !low.IsNaN() && !high.IsNaN() {
					sawRange = true
					if high.Less(low) {
						t.Fatalf("%s 第 %d 根交易区间高低倒置：%s..%s", tc.name, i, low, high)
					}
				}
				if i < indicator.UnstableBars() {
					if phase != ta.WyckoffUnknownPhase || transition != -1 || phase.LatestEventIndex != -1 {
						t.Fatalf("%s 第 %d 根预热期内阶段或转换异常：%+v，转换 %d", tc.name, i, phase, transition)
					}
				} else {
					previousPhase := ta.WyckoffUnknownPhase
					if i > 0 {
						previousPhase = indicator.Value(i - 1)
					}
					structure, volume := tracker.Snapshot(i), profile.Snapshot(i)
					events := detector.Detect(i, &structure, &volume, &previousPhase)
					if len(events.Values()) > 0 {
						sawEvent = true
						if phase.LatestEventIndex != i {
							t.Fatalf("%s 第 %d 根产生事件 %s，但最近事件索引为 %d", tc.name, i, wyckoffEvents(events), phase.LatestEventIndex)
						}
					} else if phase.LatestEventIndex != previousPhase.LatestEventIndex {
						t.Fatalf("%s 第 %d 根无事件，最近事件索引却从 %d 变为 %d", tc.name, i, previousPhase.LatestEventIndex, phase.LatestEventIndex)
					}
				}
				if i > 0 {
					previousPhase := indicator.Value(i - 1)
					if phase.LatestEventIndex < previousPhase.LatestEventIndex {
						t.Fatalf("%s 第 %d 根最近事件索引回退：%d -> %d", tc.name, i, previousPhase.LatestEventIndex, phase.LatestEventIndex)
					}
					changed := phase.CycleType != previousPhase.CycleType || phase.PhaseType != previousPhase.PhaseType
					if changed != (transition == i) || !changed && transition != previousTransition {
						t.Fatalf("%s 第 %d 根阶段变化 %t 与转换索引 %d（上一 %d）不一致：%+v -> %+v",
							tc.name, i, changed, transition, previousTransition, previousPhase, phase)
					}
					if changed {
						sawTransition = true
					}
				}
				previousTransition = transition
			}
			if !sawRange || !sawEvent || !sawTransition {
				t.Fatalf("%s 合成行情未覆盖区间/事件/阶段转换路径：区间 %t，事件 %t，转换 %t", tc.name, sawRange, sawEvent, sawTransition)
			}
		})
	}
}

func TestWyckoffPhaseEmptyAndOutOfRange(t *testing.T) {
	empty, _ := ta.NewSeries(nil)
	indicator := ta.NewWyckoffPhaseIndicator(empty)
	if indicator.UnstableBars() != 19 {
		t.Fatalf("空行情默认预热长度为 %d", indicator.UnstableBars())
	}
	if indicator.LastPhaseTransitionIndex(-1) != -1 || indicator.LastPhaseTransitionIndex(0) != -1 ||
		indicator.LastPhaseTransitionIndex(5) != -1 {
		t.Fatal("空行情或越界转换索引应为 -1")
	}
	config := ta.DefaultWyckoffConfig()
	config.PrecedingSwingBars, config.FollowingSwingBars = 4, 3
	config.VolumeShortWindow, config.VolumeLongWindow = 2, 4
	custom := ta.NewWyckoffPhaseIndicatorWith(empty, config)
	if custom.UnstableBars() != 7 {
		t.Fatalf("空行情自定义预热长度为 %d，预期为 7", custom.UnstableBars())
	}
}

func TestWyckoffPhaseValidation(t *testing.T) {
	s := wyckoffSyntheticSeries(t, 41)
	base := ta.DefaultWyckoffConfig()
	for name, mutate := range map[string]func(*ta.WyckoffConfig){
		"前置为零":    func(c *ta.WyckoffConfig) { c.PrecedingSwingBars = 0 },
		"后置为负":    func(c *ta.WyckoffConfig) { c.FollowingSwingBars = -1 },
		"相等为负":    func(c *ta.WyckoffConfig) { c.AllowedEqualSwingBars = -1 },
		"短量为零":    func(c *ta.WyckoffConfig) { c.VolumeShortWindow = 0 },
		"长量逆序":    func(c *ta.WyckoffConfig) { c.VolumeLongWindow = c.VolumeShortWindow - 1 },
		"突破容差负":   func(c *ta.WyckoffConfig) { c.BreakoutTolerance = num.Int(-1) },
		"回测容差NaN": func(c *ta.WyckoffConfig) { c.RetestTolerance = num.NaN() },
		"高潮阈值负":   func(c *ta.WyckoffConfig) { c.ClimaxThreshold = num.Int(-1) },
		"枯竭阈值NaN": func(c *ta.WyckoffConfig) { c.DryUpThreshold = num.NaN() },
	} {
		t.Run(name, func(t *testing.T) {
			cfg := base
			mutate(&cfg)
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效 Wyckoff 阶段配置")
				}
			}()
			ta.NewWyckoffPhaseIndicatorWith(s, cfg)
		})
	}
}
