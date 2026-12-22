package ta_test

import (
	"math"
	"slices"
	"testing"

	"github.com/biuware/ta4go"
)

// 实时行情的冗余与扫描分析按结构性质验证：样本区间自洽、相关性有界、
// 扫描代表来自候选集、结果可复现，修订后的历史变化触发重试。
func retainedAnalysis(s *ta.Series) *ta.IndicatorRedundancy {
	return s.Redundancy().Add("价", s.Close()).Add("量", s.Volume()).Blocks(2)
}

func liveRedundancyData(t *testing.T) *ta.LiveSeries {
	t.Helper()
	s, _ := reference(t, "varied", 128)
	live := ta.NewLiveSeries(128)
	for i := range s.Len() {
		if _, err := live.Ingest(s.Bar(i)); err != nil {
			t.Fatal(err)
		}
	}
	return live
}

func TestLiveRedundancyProperties(t *testing.T) {
	live := liveRedundancyData(t)
	for _, maximum := range []int{40, 80, 128} {
		if err := live.SetMaximum(maximum); err != nil {
			t.Fatal(err)
		}
		report, err := live.AnalyzeRedundancy(retainedAnalysis)
		if err != nil {
			t.Fatalf("保留 %d 根时冗余分析失败：%v", maximum, err)
		}
		if report.SampleCount != report.EndIndex-report.StartIndex+1 {
			t.Fatalf("保留 %d 根时样本数 %d 与区间 [%d,%d] 不一致",
				maximum, report.SampleCount, report.StartIndex, report.EndIndex)
		}
		if report.SampleCount <= 0 {
			t.Fatalf("保留 %d 根时样本数 %d 应为正", maximum, report.SampleCount)
		}
		pair := report.Pair("价", "量")
		if pair.Correlation < -1-1e-9 || pair.Correlation > 1+1e-9 {
			t.Fatalf("保留 %d 根时相关系数 %.17g 超出 [-1,1]", maximum, pair.Correlation)
		}
		if pair.SharedVariance < 0 || pair.SharedVariance > 1+1e-9 {
			t.Fatalf("保留 %d 根时共享方差 %.17g 超出 [0,1]", maximum, pair.SharedVariance)
		}
		if pair.WorstPeriodSharedVariance < 0 || pair.WorstPeriodSharedVariance > 1+1e-9 {
			t.Fatalf("保留 %d 根时最差周期共享方差 %.17g 超出 [0,1]", maximum, pair.WorstPeriodSharedVariance)
		}

		scan, err := live.AnalyzeSweep(func(s *ta.Series) *ta.ParameterSweep[int] {
			return s.Redundancy().Sweep(s.Close().SMA, []int{2, 4, 5, 8, 10}).Coverage(.5)
		})
		if err != nil {
			t.Fatalf("保留 %d 根时扫描失败：%v", maximum, err)
		}
		if scan.SampleCount != scan.EndIndex-scan.StartIndex+1 {
			t.Fatalf("保留 %d 根时扫描样本数与区间不一致", maximum)
		}
		if scan.Coverage < 0 || scan.Coverage > 1+1e-9 {
			t.Fatalf("保留 %d 根时覆盖率 %.17g 超出 [0,1]", maximum, scan.Coverage)
		}
		candidates := []int{2, 4, 5, 8, 10}
		for _, representative := range scan.Representatives() {
			if !slices.Contains(candidates, representative) {
				t.Fatalf("扫描代表 %d 不在候选集中", representative)
			}
		}
		if len(scan.Representatives()) == 0 {
			t.Fatalf("保留 %d 根时扫描应至少有一个代表", maximum)
		}

		// 同输入重复分析结果一致。
		repeat, err := live.AnalyzeRedundancy(retainedAnalysis)
		sameFloat := func(a, b float64) bool { return a == b || math.IsNaN(a) && math.IsNaN(b) }
		repeatPair := repeat.Pair("价", "量")
		if err != nil || repeat.StartIndex != report.StartIndex || repeat.EndIndex != report.EndIndex ||
			repeat.SampleCount != report.SampleCount ||
			!sameFloat(repeatPair.Correlation, pair.Correlation) ||
			!sameFloat(repeatPair.SharedVariance, pair.SharedVariance) ||
			!sameFloat(repeatPair.WorstPeriodSharedVariance, pair.WorstPeriodSharedVariance) {
			t.Fatalf("保留 %d 根时重复分析不可复现", maximum)
		}
	}
}

func TestLiveRedundancyRetry(t *testing.T) {
	live := liveRedundancyData(t)
	calls := 0
	r, err := live.AnalyzeRedundancy(func(s *ta.Series) *ta.IndicatorRedundancy {
		calls++
		if calls == 1 {
			if err := live.SetMaximum(90); err != nil {
				t.Fatal(err)
			}
		}
		return retainedAnalysis(s)
	})
	if err != nil || r.StartIndex != 39 || calls != 2 {
		t.Fatal("淘汰历史后没有重试", calls, r.StartIndex, err)
	}
	calls = 0
	_, err = live.AnalyzeSweep(func(s *ta.Series) *ta.ParameterSweep[int] {
		calls++
		if _, err := live.Ingest(s.Bar(1)); err != nil {
			t.Fatal(err)
		}
		return s.Redundancy().Sweep(s.Close().SMA, []int{3, 5})
	})
	if err == nil || calls != 3 {
		t.Fatal("持续修订未触发三次重试限制")
	}
}
