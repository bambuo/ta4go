package ta_test

import (
	"math"
	"strings"
	"testing"

	"github.com/biuware/ta4go"
)

// 威科夫周期分析按级别数量、快照不变量、阶段转换顺序与确定性验证。
func TestWyckoffCycleAnalysisProperties(t *testing.T) {
	for _, source := range []string{"varied", "reference"} {
		s, _ := reference(t, source, map[string]int{"varied": 128, "reference": 41}[source])
		cfg := ta.DefaultWyckoffCycleAnalysisConfig()
		cfg.HigherDegrees, cfg.LowerDegrees = 1, 1
		result, err := ta.AnalyzeWyckoffCycles(s, cfg)
		if err != nil {
			t.Fatalf("%s 周期分析失败：%v", source, err)
		}
		if result.BaseDegreeOffset != 0 || len(result.Analyses) != 3 || len(result.Notes) != 0 {
			t.Fatalf("%s 周期分析元数据不符：%+v", source, result)
		}
		base, ok := result.BaseAnalysis()
		if !ok || base.DegreeOffset != 0 {
			t.Fatalf("%s 缺少基准级别分析", source)
		}
		if _, ok := result.AnalysisFor(-2); ok {
			t.Fatal("不存在的级别不应返回分析")
		}
		offsets := map[int]bool{}
		for _, analysis := range result.Analyses {
			if offsets[analysis.DegreeOffset] {
				t.Fatalf("%s 出现重复的级别偏移 %d", source, analysis.DegreeOffset)
			}
			offsets[analysis.DegreeOffset] = true
			if analysis.BarCount <= 0 || analysis.BarDuration <= 0 {
				t.Fatalf("%s 级别 %d 的行情数量或时长无效", source, analysis.DegreeOffset)
			}
			if analysis.Configuration.PrecedingSwingBars < 1 || analysis.Configuration.FollowingSwingBars < 1 ||
				analysis.Configuration.VolumeShortWindow < 1 || analysis.Configuration.VolumeLongWindow < 1 {
				t.Fatalf("%s 级别 %d 的配置无效", source, analysis.DegreeOffset)
			}
			snapshot := analysis.CycleSnapshot
			if snapshot.StartIndex > snapshot.EndIndex {
				t.Fatalf("%s 级别 %d 的快照区间颠倒", source, analysis.DegreeOffset)
			}
			if snapshot.FinalPhase.Confidence < 0 || snapshot.FinalPhase.Confidence > 1 ||
				math.IsNaN(snapshot.FinalPhase.Confidence) {
				t.Fatalf("%s 级别 %d 的最终阶段置信度 %g 超出 [0,1]", source, analysis.DegreeOffset, snapshot.FinalPhase.Confidence)
			}
			if snapshot.FinalPhase.CycleType > ta.WyckoffUnknown || snapshot.FinalPhase.PhaseType > ta.WyckoffPhaseE {
				t.Fatalf("%s 级别 %d 的阶段枚举无效", source, analysis.DegreeOffset)
			}
			previousIndex := -1
			for _, transition := range snapshot.Transitions {
				if transition.Index < previousIndex || transition.Index > snapshot.EndIndex {
					t.Fatalf("%s 级别 %d 的阶段转换索引未递增或越界", source, analysis.DegreeOffset)
				}
				previousIndex = transition.Index
			}
			if len(snapshot.Transitions) > 0 && snapshot.LastTransitionIndex != snapshot.Transitions[len(snapshot.Transitions)-1].Index {
				t.Fatalf("%s 级别 %d 的最后转换索引与实际转换不一致", source, analysis.DegreeOffset)
			}
		}
		// 复现性：同配置重建结果一致。
		again, err := ta.AnalyzeWyckoffCycles(s, cfg)
		if err != nil || len(again.Analyses) != len(result.Analyses) {
			t.Fatalf("%s 的周期分析不可复现", source)
		}
		for i := range result.Analyses {
			left, right := result.Analyses[i].CycleSnapshot, again.Analyses[i].CycleSnapshot
			if left.StartIndex != right.StartIndex || left.EndIndex != right.EndIndex ||
				left.FinalPhase != right.FinalPhase || len(left.Transitions) != len(right.Transitions) {
				t.Fatalf("%s 级别 %d 的快照不可复现", source, result.Analyses[i].DegreeOffset)
			}
		}
	}
}

func TestWyckoffCycleFacadeAndErrors(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	facade := ta.NewWyckoffCycleFacade(s)
	if facade.Series() != s || facade.UnstableBars() != 19 || facade.NewPhaseIndicator().UnstableBars() != 19 {
		t.Fatal("Wyckoff 门面元数据不符")
	}
	cfg := ta.DefaultWyckoffCycleAnalysisConfig()
	result, err := ta.AnalyzeWyckoffCycles(s, cfg)
	if err != nil {
		t.Fatal(err)
	}
	base, _ := result.BaseAnalysis()
	for i := range s.Len() {
		if facade.Phase(i) != facade.NewPhaseIndicator().Value(i) || facade.LastPhaseTransitionIndex(i) != facade.NewPhaseIndicator().LastPhaseTransitionIndex(i) {
			t.Fatalf("门面第 %d 根与独立阶段指标不一致", i)
		}
	}
	if facade.Phase(s.Len()-1) != base.CycleSnapshot.FinalPhase {
		t.Fatal("门面的最终阶段与周期分析不一致")
	}
	if _, err := ta.AnalyzeWyckoffCycles(nil, cfg); err == nil {
		t.Fatal("应拒绝空行情周期分析")
	}
	empty, _ := ta.NewSeries(nil)
	if _, err := ta.AnalyzeWyckoffCycles(empty, cfg); err == nil {
		t.Fatal("应拒绝空序列周期分析")
	}
}

// 周期分析回调按跳过记录、配置替换与自定义运行器验证。
func TestWyckoffCycleHooks(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	cfg := DefaultWyckoffCycleAnalysisConfigForTest()
	cfg.HigherDegrees, cfg.LowerDegrees = 1, 1
	var baseDegree ta.WyckoffDegreeConfiguration
	cfg.SeriesSelector = func(series *ta.Series, offset int) *ta.Series {
		if offset == 1 {
			return nil
		}
		return series
	}
	cfg.ConfigurationProvider = func(_ *ta.Series, offset int, base ta.WyckoffDegreeConfiguration) *ta.WyckoffDegreeConfiguration {
		if offset == -1 {
			return nil
		}
		baseDegree = base
		next := base
		next.PrecedingSwingBars += 10
		next.FollowingSwingBars += 3
		next.AllowedEqualSwingBars += 2
		next.VolumeShortWindow++
		next.VolumeLongWindow += 5
		return &next
	}
	first, err := ta.AnalyzeWyckoffCycles(s, cfg)
	if err != nil {
		t.Fatalf("自定义跳过分析失败：%v", err)
	}
	if len(first.Analyses) != 1 || len(first.Notes) != 2 {
		t.Fatalf("自定义跳过结果的数量不符：分析 %d，备注 %d", len(first.Analyses), len(first.Notes))
	}
	for i, note := range first.Notes {
		if strings.TrimSpace(note) == "" {
			t.Fatalf("第 %d 条跳过备注不应为空", i)
		}
	}
	analysis := first.Analyses[0]
	if analysis.DegreeOffset != 0 || analysis.BarCount != s.Len() || analysis.BarDuration <= 0 {
		t.Fatalf("自定义配置分析的元数据不符：%+v", analysis)
	}
	c := analysis.Configuration
	if c.PrecedingSwingBars != baseDegree.PrecedingSwingBars+10 || c.FollowingSwingBars != baseDegree.FollowingSwingBars+3 ||
		c.AllowedEqualSwingBars != baseDegree.AllowedEqualSwingBars+2 ||
		c.VolumeShortWindow != baseDegree.VolumeShortWindow+1 || c.VolumeLongWindow != baseDegree.VolumeLongWindow+5 {
		t.Fatalf("配置提供器修改未生效：%+v", c)
	}
	if analysis.CycleSnapshot.FinalPhase.CycleType > ta.WyckoffUnknown ||
		analysis.CycleSnapshot.FinalPhase.PhaseType > ta.WyckoffPhaseE {
		t.Fatalf("分析的最终阶段枚举无效：%+v", analysis.CycleSnapshot.FinalPhase)
	}

	phase := ta.WyckoffPhase{CycleType: ta.WyckoffAccumulation, PhaseType: ta.WyckoffPhaseB, Confidence: .42, LatestEventIndex: 3}
	snapshot := ta.WyckoffCycleSnapshot{StartIndex: 5, EndIndex: 7, UnstableBars: 4, FinalPhase: phase,
		TradingRangeLow: parse(t, "11.5"), TradingRangeHigh: parse(t, "22.5"), LastTransitionIndex: 6,
		Transitions: []ta.WyckoffPhaseTransition{{Index: 6, Phase: phase, TradingRangeLow: parse(t, "11.5"), TradingRangeHigh: parse(t, "22.5")}}}
	secondConfig := DefaultWyckoffCycleAnalysisConfigForTest()
	secondConfig.AnalysisRunner = func(_ *ta.Series, _ ta.WyckoffDegreeConfiguration) *ta.WyckoffCycleSnapshot { return &snapshot }
	second, err := ta.AnalyzeWyckoffCycles(s, secondConfig)
	if err != nil || len(second.Analyses) != 1 || len(second.Notes) != 0 {
		t.Fatalf("自定义运行器结果不符：%+v，错误 %v", second, err)
	}
	got := second.Analyses[0].CycleSnapshot
	if got.StartIndex != 5 || got.EndIndex != 7 || got.UnstableBars != 4 || got.FinalPhase != phase ||
		!got.TradingRangeLow.Equal(parse(t, "11.5")) || !got.TradingRangeHigh.Equal(parse(t, "22.5")) ||
		got.LastTransitionIndex != 6 || len(got.Transitions) != 1 {
		t.Fatalf("自定义运行器快照不符：%+v", got)
	}
	missingBase := DefaultWyckoffCycleAnalysisConfigForTest()
	missingBase.SeriesSelector = func(*ta.Series, int) *ta.Series { return nil }
	if _, err := ta.AnalyzeWyckoffCycles(s, missingBase); err == nil {
		t.Fatal("基准级别被跳过时应返回错误")
	}
}

func DefaultWyckoffCycleAnalysisConfigForTest() ta.WyckoffCycleAnalysisConfig {
	return ta.DefaultWyckoffCycleAnalysisConfig()
}
