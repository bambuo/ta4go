package ta_test

import (
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 调参按候选保留、失败隔离、校准门控与权重归一验证。
func TestWalkForwardTuningProperties(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	cfg := walkConfig()
	cfg.TestBars, cfg.StepBars, cfg.HoldoutBars, cfg.ReportingHorizons = 10, 23, 9, nil
	e := walkEngine()
	e.Metrics[4].Name = "log_loss"
	weights := []ta.WeightedValue[string]{
		{Value: "acc", Weight: parse(t, "1.5")}, {Value: "brier", Weight: parse(t, "-.3")},
		{Value: "ece", Weight: parse(t, "-.4")}, {Value: "missing", Weight: parse(t, ".9")},
	}
	limits := ta.MetricLimits{Minimum: ta.MetricValues{"acc": parse(t, ".35")}, Maximum: ta.MetricValues{"ece": parse(t, ".49")}}
	objective := ta.WeightedObjective(weights, limits, parse(t, ".25"))
	var candidates []ta.Candidate[int]
	for i, k := range []int{-1, 1, 2, 3, 4, 5, 2} {
		candidates = append(candidates, ta.Candidate[int]{ID: fmt.Sprintf("c%d", i), Context: k})
	}
	gate := ta.CalibrationGate{MinimumSamples: 10, MinimumECEImprovement: parse(t, ".005"), MaximumVarianceIncrease: parse(t, ".1")}
	for _, mode := range []ta.CalibrationMode{ta.NoCalibration, ta.PlattCalibration, ta.PlattWithIsotonic} {
		keep := 6
		if mode == ta.NoCalibration {
			keep = 4
		}
		tuner := ta.WalkForwardTuner[int, bool, bool]{Engine: e, Objective: objective, Keep: keep, BatchSize: 2,
			Calibration: ta.CalibrationConfig[bool]{Mode: mode, Gate: &gate, Rank: 1, Observed: observed}}
		result, err := tuner.Tune(s, candidates, cfg)
		if err != nil {
			t.Fatalf("模式 %d 调参失败：%v", mode, err)
		}
		if len(result.Entries) != keep {
			t.Fatalf("模式 %d 保留 %d 项，应为 %d（失败 %d）", mode, len(result.Entries), keep, result.Failed)
		}
		if result.Evaluated == 0 {
			t.Fatalf("模式 %d 的评估计数异常：评估 %d", mode, result.Evaluated)
		}
		seen := map[string]bool{}
		for index, entry := range result.Entries {
			if entry.Candidate.ID == "" || seen[entry.Candidate.ID] {
				t.Fatalf("模式 %d 第 %d 项的候选标识缺失或重复", mode, index)
			}
			seen[entry.Candidate.ID] = true
			if _, ok := entry.Run.Manifest.Metadata["batchIndex"]; !ok {
				t.Fatalf("模式 %d 第 %d 项缺少批次元数据", mode, index)
			}
			score := entry.Score
			if math.IsInf(score.Total.Float64(), 0) || math.IsInf(score.Weighted.Float64(), 0) ||
				math.IsInf(score.FoldVariance.Float64(), 0) {
				t.Fatalf("模式 %d 第 %d 项得分含无穷大", mode, index)
			}
			report := entry.Run.ValidateHoldout(ta.MetricLimits{Minimum: ta.MetricValues{"acc": parse(t, ".5")}, Maximum: ta.MetricValues{"ece": parse(t, ".5")}})
			_ = report.Passed
			cal := entry.Calibration
			if cal.Selected == "" || cal.SampleCount < 0 {
				t.Fatalf("模式 %d 第 %d 项的校准选择缺失或样本数为负", mode, index)
			}
			if cal.Selected != "none" && math.IsNaN(cal.RawECE.Float64()) {
				t.Fatalf("模式 %d 第 %d 项启用校准后原始 ECE 应可用", mode, index)
			}
			for _, name := range []string{"brier", "ece", "log_loss"} {
				if _, ok := entry.Metrics[name]; !ok {
					t.Fatalf("模式 %d 第 %d 项缺少指标 %s", mode, index, name)
				}
			}
		}
		// 复现性。
		again, err := tuner.Tune(s, candidates, cfg)
		if err != nil || len(again.Entries) != len(result.Entries) {
			t.Fatalf("模式 %d 的调参不可复现", mode)
		}
		for i := range result.Entries {
			if again.Entries[i].Candidate.ID != result.Entries[i].Candidate.ID ||
				!sameSerializedNum(again.Entries[i].Score.Total, result.Entries[i].Score.Total) {
				t.Fatalf("模式 %d 第 %d 项的调参结果不可复现", mode, i)
			}
		}
	}
}

func TestWalkFailureIsolation(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	e := walkEngine()
	e.Metrics = e.Metrics[:1]
	res, err := e.Run(s, -1, walkConfig())
	if err != nil || len(res.Failures) != 1 || res.Failures[0].FoldID != "fold-1" || len(res.Runtimes) != 5 {
		t.Fatal("未正确隔离单折异常", err)
	}
	for _, snap := range res.Snapshots {
		if snap.FoldID == "fold-1" {
			t.Fatal("失败折的快照不应保留")
		}
	}
	stop := errors.New("用户终止")
	e.Progress = func(i int) error {
		if i == 2 {
			return stop
		}
		return nil
	}
	tuner := ta.WalkForwardTuner[int, bool, bool]{Engine: e, Objective: ta.WeightedObjective(nil, ta.MetricLimits{}, num.Int(0)), Keep: 1, BatchSize: 1}
	_, err = tuner.Tune(s, []ta.Candidate[int]{{ID: "测试", Context: 1}}, walkConfig())
	if !errors.Is(err, stop) {
		t.Fatalf("进度异常必须中止调参，得到 %v", err)
	}
}

func TestWeightNormalizationAndSum(t *testing.T) {
	values := []ta.WeightedValue[int]{{Value: 0, Weight: num.Int(2)}, {Value: 1, Weight: num.Int(2)}, {Value: 2, Weight: num.Int(0)}}
	normalized := ta.NormalizeWeights(values, num.Int(0))
	if len(normalized) != 3 {
		t.Fatal("归一化不应改变条目数")
	}
	sum := 0.0
	for _, w := range normalized {
		sum += w.Weight.Float64()
	}
	if math.Abs(sum-1) > 1e-12 {
		t.Errorf("归一化权重之和 %.17g 应为 1", sum)
	}
	if math.Abs(normalized[0].Weight.Float64()-.5) > 1e-12 || math.Abs(normalized[1].Weight.Float64()-.5) > 1e-12 {
		t.Errorf("等权条目应各占一半：%.17g / %.17g", normalized[0].Weight.Float64(), normalized[1].Weight.Float64())
	}
	if normalized[2].Weight.Float64() != 0 {
		t.Errorf("零权重的归一化结果应为 0，实际 %.17g", normalized[2].Weight.Float64())
	}
	numbers := []num.Num{parse(t, "1.875"), num.NaN(), parse(t, "-9.1")}
	weighted := ta.WeightedSum(normalized, func(i int) num.Num { return numbers[i] }, num.Int(0))
	expected := normalized[0].Weight.Float64()*1.875 + normalized[2].Weight.Float64()*(-9.1)
	if math.Abs(weighted.Float64()-expected) > 1e-9*math.Max(1, math.Abs(expected)) {
		t.Errorf("加权和 %.17g 应为 %.17g（NaN 条目不计入）", weighted.Float64(), expected)
	}
	// 全零权重归一化应被拒绝。
	func() {
		defer func() {
			if recover() == nil {
				t.Error("全零权重归一化应被拒绝")
			}
		}()
		ta.NormalizeWeights([]ta.WeightedValue[int]{{Value: 0, Weight: num.Int(0)}}, num.Int(0))
	}()
}

func TestHoldoutExclusion(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	e := walkEngine()
	e.Metrics = e.Metrics[:1]
	weights := []ta.WeightedValue[string]{{Value: "acc", Weight: num.Int(1)}}
	objective := ta.WeightedObjective(weights, ta.MetricLimits{Minimum: ta.MetricValues{"acc": parse(t, ".435")}}, num.Int(0))
	tuner := ta.WalkForwardTuner[int, bool, bool]{Engine: e, Objective: objective, Keep: 1, BatchSize: 1, ExcludeHoldout: true}
	b, err := tuner.Tune(s, []ta.Candidate[int]{{ID: "候选", Context: 2}}, walkConfig())
	if err != nil || len(b.Entries) != 1 {
		t.Fatal("排除保留集后候选丢失", err)
	}
	entry := b.Entries[0]
	if entry.Score.Passed || !entry.Score.Total.IsNaN() || !entry.Score.Weighted.Equal(num.Int(26).Div(num.Int(60))) || len(entry.Score.Violations) != 1 {
		t.Fatalf("排除保留集后的阈值检查不符 %+v", entry.Score)
	}
	if !entry.Run.ValidateHoldout(ta.MetricLimits{}).Passed || entry.Run.ValidateHoldout(ta.MetricLimits{Maximum: ta.MetricValues{"缺失": num.Int(1)}}).Passed {
		t.Fatal("保留集验证未独立检查缺失指标")
	}
}
