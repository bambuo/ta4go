package ta_test

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func samePivotPrice(a, b num.Num) bool {
	return a.IsNaN() && b.IsNaN() || a.Equal(b)
}

func equalDetectedPivots(left, right []ta.SwingPivot) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i].Index != right[i].Index || left[i].Type != right[i].Type || !samePivotPrice(left[i].Price, right[i].Price) {
			return false
		}
	}
	return true
}

func absPivotDiff(a, b int) int {
	if a < b {
		return b - a
	}
	return a - b
}

func finitePivotPrice(v num.Num) bool {
	f := v.Float64()
	return !math.IsNaN(f) && !math.IsInf(f, 0)
}

// assertDetectedPivotInvariants 验证枢轴索引位于已观察区间内、类型合法、价格有限且落在对应 K 线高低范围内，
// 并且序列按索引严格递增、类型交替。
func assertDetectedPivotInvariants(t *testing.T, label string, s *ta.Series, pivots []ta.SwingPivot) {
	t.Helper()
	for i, pivot := range pivots {
		if pivot.Index < 0 || pivot.Index >= s.Len() {
			t.Fatalf("%s 第 %d 个枢轴索引 %d 越界（行情长度 %d）", label, i, pivot.Index, s.Len())
		}
		if pivot.Type != ta.PivotHigh && pivot.Type != ta.PivotLow {
			t.Fatalf("%s 第 %d 个枢轴类型 %d 无效", label, i, pivot.Type)
		}
		if !finitePivotPrice(pivot.Price) {
			t.Fatalf("%s 第 %d 个枢轴价格 %s 不是有限值", label, i, pivot.Price)
		}
		bar := s.Bar(pivot.Index)
		if pivot.Price.Less(bar.Low) || bar.High.Less(pivot.Price) {
			t.Fatalf("%s 第 %d 个枢轴价格 %s 不在第 %d 根 K 线范围 [%s, %s] 内",
				label, i, pivot.Price, pivot.Index, bar.Low, bar.High)
		}
		if i == 0 {
			continue
		}
		previous := pivots[i-1]
		if pivot.Index <= previous.Index {
			t.Fatalf("%s 枢轴索引未严格递增：%d 出现在 %d 之后", label, pivot.Index, previous.Index)
		}
		if pivot.Type == previous.Type {
			t.Fatalf("%s 枢轴类型未交替：索引 %d 与 %d 同为 %d", label, previous.Index, pivot.Index, pivot.Type)
		}
	}
}

// verifyCompositePivots 验证组合检测器输出与成员检测器投票、交集/并集关系自洽。
func verifyCompositePivots(t *testing.T, label string, s *ta.Series, members [][]ta.SwingPivot, tolerance, required int, got []ta.SwingPivot) {
	t.Helper()
	assertDetectedPivotInvariants(t, label, s, got)
	for _, pivot := range got {
		copied := false
		for _, member := range members {
			for _, candidate := range member {
				if pivot.Index == candidate.Index && pivot.Type == candidate.Type && samePivotPrice(pivot.Price, candidate.Price) {
					copied = true
					break
				}
			}
			if copied {
				break
			}
		}
		if !copied {
			t.Fatalf("%s 输出枢轴 %+v 不是任何成员枢轴的副本", label, pivot)
		}
		votes := 0
		for _, member := range members {
			for _, candidate := range member {
				if candidate.Type == pivot.Type && absPivotDiff(candidate.Index, pivot.Index) <= tolerance {
					votes++
					break
				}
			}
		}
		if votes < required {
			t.Fatalf("%s 输出枢轴 %+v 仅有 %d 个成员支持，低于所需票数 %d", label, pivot, votes, required)
		}
		if tolerance != 0 {
			continue
		}
		for _, member := range members {
			for _, candidate := range member {
				if candidate.Index != pivot.Index || candidate.Type != pivot.Type {
					continue
				}
				if pivot.Type == ta.PivotHigh && pivot.Price.Less(candidate.Price) ||
					pivot.Type == ta.PivotLow && candidate.Price.Less(pivot.Price) {
					t.Fatalf("%s 输出枢轴 %+v 在索引 %d 不是同类型成员枢轴中的极值", label, pivot, pivot.Index)
				}
			}
		}
	}
	if tolerance != 0 || required != 1 {
		return
	}
	// 并集（零容差、一票）中每个有效成员枢轴都应被同类型且不更弱的输出枢轴覆盖。
	for memberIndex, member := range members {
		for _, candidate := range member {
			if candidate.Index < 0 || candidate.Index >= s.Len() || !finitePivotPrice(candidate.Price) {
				continue
			}
			covered := false
			for _, pivot := range got {
				if pivot.Type != candidate.Type {
					continue
				}
				if candidate.Type == ta.PivotHigh && !pivot.Price.Less(candidate.Price) ||
					candidate.Type == ta.PivotLow && !candidate.Price.Less(pivot.Price) {
					covered = true
					break
				}
			}
			if !covered {
				t.Fatalf("%s 成员 %d 的枢轴 %+v 未被并集结果覆盖", label, memberIndex, candidate)
			}
		}
	}
}

func adaptiveWarmup(cfg ta.AdaptiveZigZagConfig) int {
	warmup := cfg.ATRPeriod
	if cfg.SmoothingPeriod > 1 {
		warmup += cfg.SmoothingPeriod - 1
	}
	return warmup
}

func slopeChangeWarmup(cfg ta.SlopeChangeConfig) int {
	return 2*cfg.Window + cfg.ConfirmationBars - 2
}

func swingSampleIndexes(length int) []int {
	if length <= 1 {
		indexes := make([]int, length)
		for i := range indexes {
			indexes[i] = i
		}
		return indexes
	}
	indexes := []int{0, 1, 6, 13, length / 3, length / 2, length * 2 / 3, length - 2, length - 1}
	seen := make(map[int]bool, len(indexes))
	result := indexes[:0]
	for _, index := range indexes {
		if index < 0 || index >= length || seen[index] {
			continue
		}
		seen[index] = true
		result = append(result, index)
	}
	slices.Sort(result)
	return result
}

// AdaptiveZigZag 与斜率变化枢轴按预热、结构不变量、越界裁剪、空行情与确定性验证。
func TestAdaptiveZigZagAndSlopeChangeProperties(t *testing.T) {
	adaptiveConfigs := []ta.AdaptiveZigZagConfig{
		{ATRPeriod: 14, ATRMultiplier: 1, SmoothingPeriod: 3},
		{ATRPeriod: 5, ATRMultiplier: .8, MinThreshold: 1, MaxThreshold: 5, SmoothingPeriod: 1},
		{ATRPeriod: 4, ATRMultiplier: 2, MaxThreshold: 4, SmoothingPeriod: 3},
	}
	slopeConfigs := []ta.SlopeChangeConfig{
		{Window: 5, ConfirmationBars: 2, ATRPeriod: 14, MinATRReversal: .5},
		{Window: 3, ConfirmationBars: 3, ATRPeriod: 5, MinSlopeChange: .01, MinATRReversal: .2},
		{Window: 2, ConfirmationBars: 1, ATRPeriod: 2, MinSlopeChange: .001, MinATRReversal: .1},
	}
	for _, input := range []struct {
		name   string
		count  int
		sample bool
	}{{"reference", 41, false}, {"varied", 128, true}} {
		t.Run(input.name, func(t *testing.T) {
			s, _ := reference(t, input.name, input.count)
			rebuilt, _ := reference(t, input.name, input.count)
			indexes := make([]int, s.Len())
			for i := range indexes {
				indexes[i] = i
			}
			if input.sample {
				indexes = swingSampleIndexes(s.Len())
			}
			for configIndex, cfg := range adaptiveConfigs {
				warmup := adaptiveWarmup(cfg)
				indicator := s.AdaptiveZigZag(cfg)
				if indicator.UnstableBars() != warmup {
					t.Fatalf("自适应配置 %d 预热为 %d，应为 %d", configIndex, indicator.UnstableBars(), warmup)
				}
				again := rebuilt.AdaptiveZigZag(cfg)
				if again.UnstableBars() != warmup {
					t.Fatalf("重建自适应配置 %d 预热为 %d，应为 %d", configIndex, again.UnstableBars(), warmup)
				}
				for i := 0; i < warmup && i < s.Len(); i++ {
					if got := indicator.Pivots(i); len(got) != 0 {
						t.Fatalf("自适应配置 %d 预热第 %d 根不应有枢轴，得到 %+v", configIndex, i, got)
					}
				}
				detector := ta.AdaptiveZigZagDetector{Config: cfg}
				nonEmpty := false
				for _, i := range indexes {
					got := indicator.Pivots(i)
					label := fmt.Sprintf("自适应配置%d第%d根", configIndex, i)
					assertDetectedPivotInvariants(t, label, s, got)
					if !equalDetectedPivots(got, again.Pivots(i)) {
						t.Fatalf("%s 重建行情后输出不一致", label)
					}
					if !equalDetectedPivots(got, detector.Detect(s, i)) {
						t.Fatalf("%s 内置检测器输出不一致", label)
					}
					if !equalDetectedPivots(got, s.AdaptiveZigZagPivots(cfg, i)) {
						t.Fatalf("%s 便捷接口输出不一致", label)
					}
					if !equalDetectedPivots(got, indicator.Pivots(i)) {
						t.Fatalf("%s 重复读取输出不一致", label)
					}
					if len(got) > 0 {
						nonEmpty = true
					}
				}
				if got := s.AdaptiveZigZagPivots(cfg, -5); !equalDetectedPivots(got, s.AdaptiveZigZagPivots(cfg, 0)) {
					t.Fatalf("自适应配置 %d 负索引未裁剪到区间起点，得到 %+v", configIndex, got)
				}
				if got := detector.Detect(s, 999); !equalDetectedPivots(got, detector.Detect(s, s.Len()-1)) {
					t.Fatalf("自适应配置 %d 大索引未裁剪到区间终点，得到 %+v", configIndex, got)
				}
				if configIndex > 0 && !nonEmpty {
					t.Fatalf("自适应配置 %d 在非空行情上未产生任何枢轴", configIndex)
				}
			}
			for configIndex, cfg := range slopeConfigs {
				warmup := slopeChangeWarmup(cfg)
				for i := 0; i < warmup && i < s.Len(); i++ {
					if got := s.SlopeChangePivots(cfg, i); len(got) != 0 {
						t.Fatalf("斜率配置 %d 预热第 %d 根不应有枢轴，得到 %+v", configIndex, i, got)
					}
				}
				detector := ta.SlopeChangeDetector{Config: cfg}
				nonEmpty := false
				for _, i := range indexes {
					got := s.SlopeChangePivots(cfg, i)
					label := fmt.Sprintf("斜率配置%d第%d根", configIndex, i)
					assertDetectedPivotInvariants(t, label, s, got)
					if !equalDetectedPivots(got, detector.Detect(s, i)) {
						t.Fatalf("%s 内置检测器输出不一致", label)
					}
					if !equalDetectedPivots(got, rebuilt.SlopeChangePivots(cfg, i)) {
						t.Fatalf("%s 重建行情后输出不一致", label)
					}
					if !equalDetectedPivots(got, s.SlopeChangePivots(cfg, i)) {
						t.Fatalf("%s 重复读取输出不一致", label)
					}
					if len(got) > 0 {
						nonEmpty = true
					}
				}
				if got := s.SlopeChangePivots(cfg, -5); len(got) != 0 {
					t.Fatalf("斜率配置 %d 负索引应返回空枢轴，得到 %+v", configIndex, got)
				}
				if got := s.SlopeChangePivots(cfg, 999); !equalDetectedPivots(got, s.SlopeChangePivots(cfg, s.Len()-1)) {
					t.Fatalf("斜率配置 %d 大索引未裁剪到区间终点，得到 %+v", configIndex, got)
				}
				if !nonEmpty {
					t.Fatalf("斜率配置 %d 在非空行情上未产生任何枢轴", configIndex)
				}
			}
		})
	}

	empty, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal("空行情构造失败", err)
	}
	for configIndex, cfg := range adaptiveConfigs {
		if z := empty.AdaptiveZigZag(cfg); z == nil || len(z.Pivots(0)) != 0 {
			t.Fatalf("空行情自适应配置 %d 应返回空枢轴", configIndex)
		}
		if got := empty.AdaptiveZigZagPivots(cfg, 0); len(got) != 0 {
			t.Fatalf("空行情自适应配置 %d 应返回空枢轴，得到 %+v", configIndex, got)
		}
		if got := (ta.AdaptiveZigZagDetector{Config: cfg}).Detect(empty, 0); len(got) != 0 {
			t.Fatalf("空行情自适应检测器 %d 应返回空枢轴，得到 %+v", configIndex, got)
		}
	}
	for configIndex, cfg := range slopeConfigs {
		if got := empty.SlopeChangePivots(cfg, 0); len(got) != 0 {
			t.Fatalf("空行情斜率配置 %d 应返回空枢轴，得到 %+v", configIndex, got)
		}
		if got := (ta.SlopeChangeDetector{Config: cfg}).Detect(empty, 0); len(got) != 0 {
			t.Fatalf("空行情斜率检测器 %d 应返回空枢轴，得到 %+v", configIndex, got)
		}
	}
}

// 组合检测器按成员投票、交集/并集约束、越界裁剪、空行情与确定性验证。
func TestCompositeSwingDetectorProperties(t *testing.T) {
	a1 := ta.AdaptiveZigZagDetector{Config: ta.AdaptiveZigZagConfig{ATRPeriod: 5, ATRMultiplier: .8, MinThreshold: 1, MaxThreshold: 5, SmoothingPeriod: 1}}
	a2 := ta.AdaptiveZigZagDetector{Config: ta.AdaptiveZigZagConfig{ATRPeriod: 4, ATRMultiplier: 2, MaxThreshold: 4, SmoothingPeriod: 3}}
	s0 := ta.SlopeChangeDetector{Config: ta.SlopeChangeConfig{Window: 5, ConfirmationBars: 2, ATRPeriod: 14, MinATRReversal: .5}}
	cases := []struct {
		name     string
		detector *ta.CompositeDetector
		members  []ta.SwingDetector
	}{
		{"consensus-exact-2of3", ta.NewConsensusDetector(0, 2, a1, a2, s0), []ta.SwingDetector{a1, a2, s0}},
		{"consensus-duplicate-votes", ta.NewConsensusDetector(0, 2, a1, a1, s0), []ta.SwingDetector{a1, a1, s0}},
		{"consensus-tolerance", ta.NewConsensusDetector(2, 2, a1, a2, s0), []ta.SwingDetector{a1, a2, s0}},
		{"intersection-single", ta.NewCompositeDetector(ta.PivotIntersection, a1), []ta.SwingDetector{a1}},
		{"intersection-duplicate", ta.NewCompositeDetector(ta.PivotIntersection, a1, a1), []ta.SwingDetector{a1, a1}},
		{"intersection-pair", ta.NewCompositeDetector(ta.PivotIntersection, a1, s0), []ta.SwingDetector{a1, s0}},
		{"union", ta.NewCompositeDetector(ta.PivotUnion, a1, a2, s0), []ta.SwingDetector{a1, a2, s0}},
	}
	if cases[0].detector.IndexTolerance() != 0 || cases[0].detector.RequiredVotes() != 2 ||
		cases[2].detector.IndexTolerance() != 2 || cases[2].detector.RequiredVotes() != 2 ||
		cases[3].detector.RequiredVotes() != 1 || cases[4].detector.RequiredVotes() != 2 ||
		cases[5].detector.RequiredVotes() != 2 || cases[6].detector.RequiredVotes() != 1 {
		t.Fatal("组合检测器配置回读不符")
	}
	for _, input := range []struct {
		name   string
		count  int
		sample bool
	}{{"reference", 41, false}, {"varied", 128, true}} {
		t.Run(input.name, func(t *testing.T) {
			s, _ := reference(t, input.name, input.count)
			indexes := make([]int, s.Len())
			for i := range indexes {
				indexes[i] = i
			}
			if input.sample {
				indexes = swingSampleIndexes(s.Len())
			}
			nonEmpty := make([]bool, len(cases))
			for _, i := range indexes {
				memberOutputs := make([][][]ta.SwingPivot, len(cases))
				for caseIndex, tc := range cases {
					memberOutputs[caseIndex] = make([][]ta.SwingPivot, len(tc.members))
					for memberIndex, member := range tc.members {
						memberOutputs[caseIndex][memberIndex] = member.Detect(s, i)
						assertDetectedPivotInvariants(t, fmt.Sprintf("%s成员%d第%d根", tc.name, memberIndex, i), s, memberOutputs[caseIndex][memberIndex])
					}
				}
				for caseIndex, tc := range cases {
					got := tc.detector.Detect(s, i)
					label := fmt.Sprintf("%s第%d根", tc.name, i)
					verifyCompositePivots(t, label, s, memberOutputs[caseIndex], tc.detector.IndexTolerance(), tc.detector.RequiredVotes(), got)
					if (tc.name == "intersection-single" || tc.name == "intersection-duplicate") && !equalDetectedPivots(got, memberOutputs[caseIndex][0]) {
						t.Fatalf("%s 输出应与成员检测器枢轴一致，得到 %+v，成员为 %+v", label, got, memberOutputs[caseIndex][0])
					}
					if !equalDetectedPivots(got, tc.detector.Detect(s, i)) {
						t.Fatalf("%s 重复读取输出不一致", label)
					}
					if len(got) > 0 {
						nonEmpty[caseIndex] = true
					}
				}
			}
			for caseIndex, tc := range cases {
				if !nonEmpty[caseIndex] {
					t.Fatalf("%s 在非空行情上未产生任何枢轴", tc.name)
				}
				if got := tc.detector.Detect(s, -5); !equalDetectedPivots(got, tc.detector.Detect(s, 0)) {
					t.Fatalf("%s 负索引未裁剪到区间起点，得到 %+v", tc.name, got)
				}
				if got := tc.detector.Detect(s, 999); !equalDetectedPivots(got, tc.detector.Detect(s, s.Len()-1)) {
					t.Fatalf("%s 大索引未裁剪到区间终点，得到 %+v", tc.name, got)
				}
			}
		})
	}
	empty, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal("空行情构造失败", err)
	}
	for _, tc := range cases {
		for _, query := range []int{0, -5, 999} {
			if got := tc.detector.Detect(empty, query); len(got) != 0 {
				t.Fatalf("%s 空行情应返回空枢轴，查询 %d 得到 %+v", tc.name, query, got)
			}
		}
	}
	if got := (ta.AdaptiveZigZagDetector{Config: a1.Config}).Detect(empty, 0); len(got) != 0 {
		t.Fatalf("空行情自适应检测器应返回空枢轴，得到 %+v", got)
	}
	if got := (ta.SlopeChangeDetector{Config: s0.Config}).Detect(empty, 0); len(got) != 0 {
		t.Fatalf("空行情斜率检测器应返回空枢轴，得到 %+v", got)
	}
}

func TestZigZagAndDetectorValidation(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	other, _ := reference(t, "varied", 128)
	empty, _ := ta.NewSeries(nil)
	for name, run := range map[string]func(){
		"低点来源不同":  func() { s.High().NewZigZag(other.Close()) },
		"确认来源不同":  func() { s.High().ZigZagWith(s.Low(), other.Close(), s.Constant(num.Int(1))) },
		"高点与阈值不同": func() { s.High().NewZigZag(other.ATR(3)) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝来自不同行情的 ZigZag 来源")
				}
			}()
			run()
		})
	}
	if empty.ZigZagDefault() == nil || empty.AdaptiveZigZag(ta.DefaultAdaptiveZigZagConfig()) == nil || len(empty.ZigZagDefault().Pivots(0)) != 0 {
		t.Fatal("空行情不应产生 ZigZag 状态")
	}
	if len(s.AdaptiveZigZagPivots(ta.DefaultAdaptiveZigZagConfig(), -5)) != 0 || len(s.AdaptiveZigZagPivots(ta.DefaultAdaptiveZigZagConfig(), 999)) == 0 {
		t.Fatal("自适应枢轴应裁剪到行情范围")
	}
	if s.SlopeChangePivots(ta.DefaultSlopeChangeConfig(5), 999) == nil && s.SlopeChangePivots(ta.DefaultSlopeChangeConfig(5), 40) == nil {
		t.Fatal("斜率变化应输出参考区间内的枢轴")
	}
	def := ta.DefaultAdaptiveZigZagConfig()
	if def.ATRPeriod != 14 || def.ATRMultiplier != 1 || def.SmoothingPeriod != 3 || def.MinThreshold != 0 || def.MaxThreshold != 0 {
		t.Fatalf("自适应默认配置不符：%+v", def)
	}
	for _, cfg := range []ta.AdaptiveZigZagConfig{
		{ATRPeriod: 0, ATRMultiplier: 1, SmoothingPeriod: 1},
		{ATRPeriod: 5, ATRMultiplier: 0, SmoothingPeriod: 1},
		{ATRPeriod: 5, ATRMultiplier: -1, SmoothingPeriod: 1},
		{ATRPeriod: 5, ATRMultiplier: 1, MinThreshold: -1, SmoothingPeriod: 1},
		{ATRPeriod: 5, ATRMultiplier: 1, MaxThreshold: -1, SmoothingPeriod: 1},
		{ATRPeriod: 5, ATRMultiplier: 1, MinThreshold: 5, MaxThreshold: 4, SmoothingPeriod: 1},
		{ATRPeriod: 5, ATRMultiplier: 1, SmoothingPeriod: 0},
	} {
		t.Run(fmt.Sprintf("自适应无效配置%+v", cfg), func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效自适应配置")
				}
			}()
			s.AdaptiveZigZag(cfg)
		})
	}
	slope := ta.DefaultSlopeChangeConfig(5)
	if slope.Window != 5 || slope.ConfirmationBars != 2 || slope.ATRPeriod != 14 || slope.MinSlopeChange != 0 || slope.MinATRReversal != .5 {
		t.Fatalf("斜率变化默认配置不符：%+v", slope)
	}
	for _, cfg := range []ta.SlopeChangeConfig{
		{Window: 1, ConfirmationBars: 1, ATRPeriod: 1},
		{Window: 2, ConfirmationBars: 0, ATRPeriod: 1},
		{Window: 2, ConfirmationBars: 1, ATRPeriod: 0},
		{Window: 2, ConfirmationBars: 1, ATRPeriod: 1, MinSlopeChange: -1},
		{Window: 2, ConfirmationBars: 1, ATRPeriod: 1, MinSlopeChange: math.NaN()},
		{Window: 2, ConfirmationBars: 1, ATRPeriod: 1, MinSlopeChange: math.Inf(1)},
		{Window: 2, ConfirmationBars: 1, ATRPeriod: 1, MinATRReversal: -1},
		{Window: 2, ConfirmationBars: 1, ATRPeriod: 1, MinATRReversal: math.NaN()},
		{Window: 2, ConfirmationBars: 1, ATRPeriod: 1, MinATRReversal: math.Inf(1)},
	} {
		t.Run(fmt.Sprintf("斜率无效配置%+v", cfg), func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效斜率变化配置")
				}
			}()
			s.SlopeChangePivots(cfg, 40)
		})
	}
	adapter := ta.SwingDetectorFunc(func(s *ta.Series, i int) []ta.SwingPivot { return s.AdaptiveZigZagPivots(def, i) })
	if got := adapter.Detect(s, 40); len(got) != len(s.AdaptiveZigZagPivots(def, 40)) {
		t.Fatal("函数适配器输出不一致")
	}
	det := ta.AdaptiveZigZagDetector{Config: def}
	if len(det.Detect(s, 0)) < 0 || len((ta.SlopeChangeDetector{Config: slope}).Detect(empty, 0)) != 0 {
		t.Fatal("内置检测器适配器结果不符")
	}
	for name, run := range map[string]func(){
		"空组合":  func() { ta.NewCompositeDetector(ta.PivotUnion) },
		"空检测器": func() { ta.NewConsensusDetector(0, 1, adapter, nil) },
		"负容差":  func() { ta.NewConsensusDetector(-1, 1, adapter) },
		"零票数":  func() { ta.NewConsensusDetector(0, 0, adapter) },
		"票数过多": func() { ta.NewConsensusDetector(0, 2, adapter) },
		"无效策略": func() { ta.NewCompositeDetector(ta.CompositePolicy(7), adapter) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效组合检测器")
				}
			}()
			run()
		})
	}
}
