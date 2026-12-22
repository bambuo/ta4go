package ta_test

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func wyckoffEvents(events ta.WyckoffEventSet) string {
	values := events.Values()
	if len(values) == 0 {
		return "-"
	}
	parts := make([]string, len(values))
	for i, event := range values {
		parts[i] = strconv.Itoa(int(event))
	}
	return strings.Join(parts, "|")
}

// wyckoffSyntheticSeries 生成具有波动、趋势、放量与缩量的确定性合成行情。
func wyckoffSyntheticSeries(t *testing.T, count int) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, count)
	start := time.Unix(1_700_000_000, 0)
	for i := range bars {
		x := float64(i)
		center := 100 + 0.08*x + 7*math.Sin(x*0.42) + 2.5*math.Sin(x*1.31)
		open := center + 0.9*math.Sin(x*2.1+0.3)
		closePrice := center + 1.1*math.Cos(x*1.7+0.2)
		high := math.Max(open, closePrice) + 0.8 + 0.4*(1+math.Sin(x*0.9))
		low := math.Min(open, closePrice) - 0.8 - 0.4*(1+math.Cos(x*1.1))
		volume := 1000 + 250*math.Sin(x*0.55) + 80*math.Cos(x*1.9)
		if i%23 == 11 {
			volume *= 8
		}
		if i%17 == 5 {
			volume *= 0.3
		}
		bars[i] = ta.Bar{
			Period: time.Minute,
			End:    start.Add(time.Duration(i+1) * time.Minute),
			Open:   num.Double(open),
			High:   num.Double(high),
			Low:    num.Double(low),
			Close:  num.Double(closePrice),
			Volume: num.Double(volume),
		}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatalf("构造合成行情失败：%v", err)
	}
	return s
}

func wyckoffFinitePositive(v num.Num) bool {
	if v.IsNaN() {
		return false
	}
	f := v.Float64()
	return !math.IsInf(f, 0) && f > 0
}

func TestWyckoffCoreProperties(t *testing.T) {
	s := wyckoffSyntheticSeries(t, 96)
	cases := []struct {
		name                     string
		preceding, following, eq int
		tolerance, climax, dry   num.Num
		retest                   num.Num
	}{
		{"balanced", 2, 2, 0, parse(t, ".02"), parse(t, "1.2"), parse(t, ".8"), parse(t, ".03")},
		{"swingDominant", 4, 3, 1, parse(t, ".01"), parse(t, "1.1"), parse(t, ".9"), parse(t, ".02")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tracker := ta.NewWyckoffStructureTracker(s, tc.preceding, tc.following, tc.eq, tc.tolerance)
			againTracker := ta.NewWyckoffStructureTracker(s, tc.preceding, tc.following, tc.eq, tc.tolerance)
			profile := ta.NewWyckoffVolumeProfile(s, 5, 20, tc.climax, tc.dry)
			againProfile := ta.NewWyckoffVolumeProfile(s, 5, 20, tc.climax, tc.dry)
			detector := ta.NewWyckoffEventDetector(s, tc.retest)
			againDetector := ta.NewWyckoffEventDetector(s, tc.retest)
			prior := []*ta.WyckoffPhase{
				nil,
				{CycleType: ta.WyckoffAccumulation, PhaseType: ta.WyckoffPhaseA, Confidence: .5, LatestEventIndex: -1},
				{CycleType: ta.WyckoffDistribution, PhaseType: ta.WyckoffPhaseB, Confidence: .5, LatestEventIndex: -1},
				{CycleType: ta.WyckoffUnknown, PhaseType: ta.WyckoffPhaseA, LatestEventIndex: -1},
			}
			warmup := tc.preceding + tc.following
			previousHigh, previousLow := num.NaN(), num.NaN()
			sawRange, sawClimax, sawDryUp, sawEventSet := false, false, false, false
			for i := 0; i < s.Len(); i++ {
				bar := s.Bar(i)
				structure := tracker.Snapshot(i)
				rebuilt := againTracker.Snapshot(i)
				if !sameSwingNum(structure.RangeLow, rebuilt.RangeLow) || !sameSwingNum(structure.RangeHigh, rebuilt.RangeHigh) ||
					structure.RangeLowIndex != rebuilt.RangeLowIndex || structure.RangeHighIndex != rebuilt.RangeHighIndex ||
					!sameSwingNum(structure.ClosePrice, rebuilt.ClosePrice) ||
					structure.InRange != rebuilt.InRange || structure.BrokeAboveRange != rebuilt.BrokeAboveRange || structure.BrokeBelowRange != rebuilt.BrokeBelowRange {
					t.Fatalf("%s 第 %d 根结构快照不可复现：%+v / %+v", tc.name, i, structure, rebuilt)
				}
				if i < warmup && (!structure.RangeLow.IsNaN() || !structure.RangeHigh.IsNaN() ||
					structure.RangeLowIndex != -1 || structure.RangeHighIndex != -1 ||
					structure.InRange || structure.BrokeAboveRange || structure.BrokeBelowRange) {
					t.Fatalf("%s 第 %d 根尚未形成摆动窗口，却产生了区间结构：%+v", tc.name, i, structure)
				}
				if !sameSwingNum(structure.ClosePrice, bar.Close) {
					t.Fatalf("%s 第 %d 根结构收盘价 %s 与行情 %s 不符", tc.name, i, structure.ClosePrice, bar.Close)
				}
				if structure.RangeLow.IsNaN() {
					if structure.RangeLowIndex != -1 {
						t.Fatalf("%s 第 %d 根空区间下沿索引为 %d", tc.name, i, structure.RangeLowIndex)
					}
				} else {
					if structure.RangeLowIndex < 0 || structure.RangeLowIndex > i ||
						!structure.RangeLow.Equal(s.Bar(structure.RangeLowIndex).Low) {
						t.Fatalf("%s 第 %d 根区间下沿 %s 或索引 %d 无效", tc.name, i, structure.RangeLow, structure.RangeLowIndex)
					}
				}
				if structure.RangeHigh.IsNaN() {
					if structure.RangeHighIndex != -1 {
						t.Fatalf("%s 第 %d 根空区间上沿索引为 %d", tc.name, i, structure.RangeHighIndex)
					}
				} else {
					if structure.RangeHighIndex < 0 || structure.RangeHighIndex > i ||
						!structure.RangeHigh.Equal(s.Bar(structure.RangeHighIndex).High) {
						t.Fatalf("%s 第 %d 根区间上沿 %s 或索引 %d 无效", tc.name, i, structure.RangeHigh, structure.RangeHighIndex)
					}
				}
				if !previousHigh.IsNaN() {
					if structure.RangeHigh.IsNaN() || structure.RangeHigh.Less(previousHigh) {
						t.Fatalf("%s 第 %d 根区间上沿不应收缩：%s -> %s", tc.name, i, previousHigh, structure.RangeHigh)
					}
				}
				if !previousLow.IsNaN() {
					if structure.RangeLow.IsNaN() || previousLow.Less(structure.RangeLow) {
						t.Fatalf("%s 第 %d 根区间下沿不应抬升：%s -> %s", tc.name, i, previousLow, structure.RangeLow)
					}
				}
				if !structure.RangeHigh.IsNaN() {
					previousHigh = structure.RangeHigh
				}
				if !structure.RangeLow.IsNaN() {
					previousLow = structure.RangeLow
				}
				hasRange := !structure.RangeLow.IsNaN() && !structure.RangeHigh.IsNaN()
				if hasRange {
					sawRange = true
					if structure.RangeHigh.Less(structure.RangeLow) {
						t.Fatalf("%s 第 %d 根区间高低倒置：%s..%s", tc.name, i, structure.RangeLow, structure.RangeHigh)
					}
					wantInRange := !structure.RangeHigh.Less(bar.Close) && !bar.Close.Less(structure.RangeLow)
					widthTolerance := structure.RangeHigh.Sub(structure.RangeLow).Mul(tc.tolerance)
					wantAbove := structure.RangeHigh.Add(widthTolerance).Less(bar.Close)
					wantBelow := bar.Close.Less(structure.RangeLow.Sub(widthTolerance))
					if structure.InRange != wantInRange || structure.BrokeAboveRange != wantAbove || structure.BrokeBelowRange != wantBelow {
						t.Fatalf("%s 第 %d 根区间状态与价格不一致：%+v，收盘 %s，容差 %s", tc.name, i, structure, bar.Close, widthTolerance)
					}
				} else if structure.InRange || structure.BrokeAboveRange || structure.BrokeBelowRange {
					t.Fatalf("%s 第 %d 根无有效区间却标记了区间状态：%+v", tc.name, i, structure)
				}

				volume := profile.Snapshot(i)
				rebuiltVolume := againProfile.Snapshot(i)
				if !sameSwingNum(volume.Volume, rebuiltVolume.Volume) || !sameSwingNum(volume.RelativeVolume, rebuiltVolume.RelativeVolume) ||
					volume.Climax != rebuiltVolume.Climax || volume.DryUp != rebuiltVolume.DryUp {
					t.Fatalf("%s 第 %d 根成交量快照不可复现：%+v / %+v", tc.name, i, volume, rebuiltVolume)
				}
				if !volume.Volume.Equal(bar.Volume) || !wyckoffFinitePositive(volume.Volume) {
					t.Fatalf("%s 第 %d 根成交量 %s 与行情 %s 不符", tc.name, i, volume.Volume, bar.Volume)
				}
				if !wyckoffFinitePositive(volume.RelativeVolume) {
					t.Fatalf("%s 第 %d 根相对成交量 %s 非有限正数", tc.name, i, volume.RelativeVolume)
				}
				if volume.Climax != tc.climax.Less(volume.RelativeVolume) || volume.DryUp != volume.RelativeVolume.Less(tc.dry) {
					t.Fatalf("%s 第 %d 根量能标记与相对成交量 %s 不一致：%+v", tc.name, i, volume.RelativeVolume, volume)
				}
				if volume.Climax {
					sawClimax = true
				}
				if volume.DryUp {
					sawDryUp = true
				}

				for j, phase := range prior {
					events := detector.Detect(i, &structure, &volume, phase)
					rebuiltEvents := againDetector.Detect(i, &rebuilt, &rebuiltVolume, phase)
					if events != rebuiltEvents {
						t.Fatalf("%s 第 %d 根周期 %d 事件不可复现：%s / %s", tc.name, i, j, wyckoffEvents(events), wyckoffEvents(rebuiltEvents))
					}
					values := events.Values()
					var mask uint16
					previousEvent := -1
					for _, event := range values {
						if event < ta.WyckoffPreliminarySupport || event > ta.WyckoffRangeBreakdown {
							t.Fatalf("%s 第 %d 根出现非法事件 %d", tc.name, i, event)
						}
						if int(event) <= previousEvent || !events.Has(event) {
							t.Fatalf("%s 第 %d 根事件枚举未按序或重复：%v", tc.name, i, values)
						}
						previousEvent = int(event)
						mask |= 1 << uint(event)
					}
					if uint16(events) != mask {
						t.Fatalf("%s 第 %d 根事件集合包含未知位：%s，掩码 %d", tc.name, i, wyckoffEvents(events), mask)
					}
					if (wyckoffEvents(events) == "-") != (len(values) == 0) {
						t.Fatalf("%s 第 %d 根事件文本与集合不符：%s / %v", tc.name, i, wyckoffEvents(events), values)
					}
					if len(values) > 0 {
						sawEventSet = true
					}
					if events.Has(ta.WyckoffRangeBreakout) != structure.BrokeAboveRange ||
						events.Has(ta.WyckoffRangeBreakdown) != structure.BrokeBelowRange {
						t.Fatalf("%s 第 %d 根突破事件 %s 与结构 %+v 不一致", tc.name, i, wyckoffEvents(events), structure)
					}
					if events.Has(ta.WyckoffSecondaryTest) != (structure.InRange && !volume.Climax && !volume.DryUp) ||
						events.Has(ta.WyckoffUpthrust) != (structure.BrokeAboveRange && !volume.Climax) ||
						events.Has(ta.WyckoffUpthrustAfterDistribution) != (structure.BrokeAboveRange && volume.DryUp) {
						t.Fatalf("%s 第 %d 根次要测试或上冲事件 %s 与快照不一致", tc.name, i, wyckoffEvents(events))
					}
					if events.Has(ta.WyckoffSignOfStrength) &&
						!(structure.BrokeAboveRange && volume.Climax && phase != nil && phase.CycleType == ta.WyckoffAccumulation) {
						t.Fatalf("%s 第 %d 根强势信号 %s 缺少前提", tc.name, i, wyckoffEvents(events))
					}
					if (events.Has(ta.WyckoffSellingClimax) || events.Has(ta.WyckoffBuyingClimax) ||
						events.Has(ta.WyckoffSpring) || events.Has(ta.WyckoffSignOfStrength)) && !volume.Climax {
						t.Fatalf("%s 第 %d 根高潮类事件 %s 未处于放量状态", tc.name, i, wyckoffEvents(events))
					}
					if (events.Has(ta.WyckoffPreliminarySupport) || events.Has(ta.WyckoffPreliminarySupply)) &&
						!(structure.InRange && volume.Climax) {
						t.Fatalf("%s 第 %d 根初步支撑或供应 %s 缺少区间放量前提", tc.name, i, wyckoffEvents(events))
					}
					if (events.Has(ta.WyckoffLastPointOfSupport) || events.Has(ta.WyckoffLastPointOfSupply)) && !volume.DryUp {
						t.Fatalf("%s 第 %d 根最后支撑或供应 %s 未处于缩量状态", tc.name, i, wyckoffEvents(events))
					}
					if events.Has(ta.WyckoffSpring) &&
						!(structure.BrokeBelowRange && volume.Climax && (phase == nil || phase.CycleType != ta.WyckoffDistribution)) {
						t.Fatalf("%s 第 %d 根弹簧事件 %s 缺少前提", tc.name, i, wyckoffEvents(events))
					}
				}
			}
			if !sawRange || !sawClimax || !sawDryUp || !sawEventSet {
				t.Fatalf("%s 合成行情未覆盖区间/放量/缩量/事件路径：区间 %t，放量 %t，缩量 %t，事件 %t",
					tc.name, sawRange, sawClimax, sawDryUp, sawEventSet)
			}
			empty := tracker.Snapshot(-1)
			if !empty.RangeLow.IsNaN() || !empty.RangeHigh.IsNaN() || empty.RangeLowIndex != -1 || empty.RangeHighIndex != -1 {
				t.Fatalf("%s 负索引结构快照应为空：%+v", tc.name, empty)
			}
			empty = tracker.Snapshot(s.Len())
			if !empty.RangeLow.IsNaN() || !empty.RangeHigh.IsNaN() || empty.RangeLowIndex != -1 || empty.RangeHighIndex != -1 {
				t.Fatalf("%s 越界结构快照应为空：%+v", tc.name, empty)
			}
			lastStructure := tracker.Snapshot(s.Len() - 1)
			lastVolume := profile.Snapshot(s.Len() - 1)
			for _, events := range []ta.WyckoffEventSet{
				detector.Detect(-1, &lastStructure, &lastVolume, nil),
				detector.Detect(s.Len(), &lastStructure, &lastVolume, nil),
				detector.Detect(0, nil, &lastVolume, nil),
				detector.Detect(0, &lastStructure, nil, nil),
			} {
				if wyckoffEvents(events) != "-" {
					t.Fatalf("%s 无效输入应返回空事件集，实际为 %s", tc.name, wyckoffEvents(events))
				}
			}
		})
	}
}

func TestWyckoffValidationAndUnknown(t *testing.T) {
	if ta.WyckoffUnknownPhase.CycleType != ta.WyckoffUnknown || ta.WyckoffUnknownPhase.PhaseType.Letter() != 'A' {
		t.Fatal("未知 Wyckoff 阶段常量不符")
	}
	phase := ta.WyckoffUnknownPhase.WithConfidence(.75).WithLatestEventIndex(8)
	if phase.Confidence != .75 || phase.LatestEventIndex != 8 || ta.WyckoffPhaseE.Letter() != 'E' {
		t.Fatal("Wyckoff 阶段更新不符")
	}
	s := wyckoffSyntheticSeries(t, 41)
	for name, run := range map[string]func(){
		"负置信度":     func() { ta.WyckoffPhase{}.WithConfidence(-.1) },
		"置信度过大":    func() { ta.WyckoffPhase{}.WithConfidence(1.1) },
		"成交量短窗":    func() { ta.NewWyckoffVolumeProfile(s, 0, 5, parse(t, "1.2"), parse(t, ".8")) },
		"成交量窗口逆序":  func() { ta.NewWyckoffVolumeProfile(s, 6, 5, parse(t, "1.2"), parse(t, ".8")) },
		"成交量阈值NaN": func() { ta.NewWyckoffVolumeProfile(s, 2, 5, num.NaN(), parse(t, ".8")) },
		"结构窗口为零":   func() { ta.NewWyckoffStructureTracker(s, 0, 2, 0, parse(t, ".02")) },
		"结构容差NaN":  func() { ta.NewWyckoffStructureTracker(s, 2, 2, 0, num.NaN()) },
		"事件容差NaN":  func() { ta.NewWyckoffEventDetector(s, num.NaN()) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效 Wyckoff 配置")
				}
			}()
			run()
		})
	}
	empty, _ := ta.NewSeries(nil)
	tracker := ta.NewWyckoffStructureTracker(empty, 2, 2, 0, parse(t, ".02"))
	if snapshot := tracker.Snapshot(0); !snapshot.RangeLow.IsNaN() || snapshot.RangeLowIndex != -1 {
		t.Fatal("空行情结构快照应为空")
	}
	detector := ta.NewWyckoffEventDetector(empty, parse(t, ".03"))
	if events := detector.Detect(0, &ta.WyckoffStructureSnapshot{}, &ta.WyckoffVolumeSnapshot{}, nil); len(events.Values()) != 0 {
		t.Fatal("空行情事件检测应为空")
	}
}
