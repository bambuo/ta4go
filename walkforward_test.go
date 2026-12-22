package ta_test

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func walkConfig() ta.WalkForwardConfig {
	return ta.WalkForwardConfig{MinTrainBars: 51, TestBars: 19, StepBars: 13, PurgeBars: 2, EmbargoBars: 1, HoldoutBars: 17, PrimaryHorizon: 3, ReportingHorizons: []int{1, 7, 1, 3}, OptimizationTopK: 2, ReportingTopKs: []int{1, 3, 3}, Seed: -81}
}

func walkInt(t *testing.T, s string) int {
	t.Helper()
	i, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal("前推基准整数无效", err)
	}
	return i
}

func observed(y bool) num.Num {
	if y {
		return num.Int(1)
	}
	return num.Int(0)
}
func walkEngine() ta.WalkForwardEngine[int, bool, bool] {
	hit := func(p ta.RankedPrediction[bool], y bool) bool { return p.Payload == y }
	return ta.WalkForwardEngine[int, bool, bool]{
		Parallelism: 3,
		Predict: func(s *ta.Series, i, k int) ([]ta.RankedPrediction[bool], error) {
			if s.Len() != i+1 {
				return nil, errors.New("预测可见范围错误")
			}
			if k < 0 && i == 55 {
				return nil, errors.New("候选失败")
			}
			if i%11 == 0 {
				return nil, nil
			}
			var predictions []ta.RankedPrediction[bool]
			for _, rank := range []int{4, 2, 1, 3} {
				pct := (i*7 + rank*13 + k*9) % 101
				predictions = append(predictions, ta.RankedPrediction[bool]{ID: "p" + strconv.Itoa(rank), Rank: rank, Probability: num.Int(int64(pct)).Div(num.Int(100)), Confidence: num.Int(8).Div(num.Int(10)), Payload: pct >= 50})
			}
			return predictions, nil
		},
		Label: func(s *ta.Series, i, h int, _ ta.RankedPrediction[bool]) (bool, error) {
			if s.Len() != i+h+1 {
				return false, errors.New("标签可见范围错误")
			}
			return s.Bar(i).Close.Less(s.Bar(i + h).Close), nil
		},
		Metrics: []ta.WalkMetric[bool, bool]{
			ta.Agreement("acc", 1, hit),
			ta.BinaryF1("f1", 1, func(p ta.RankedPrediction[bool], y bool) bool { return p.Payload }, func(y bool) bool { return y }),
			ta.BrierScore[bool]("brier", 1, observed),
			ta.ExpectedCalibrationError[bool]("ece", 1, 7, observed),
			ta.LogLoss[bool]("log", 1, observed),
			ta.NDCG("ndcg", 3, func(p ta.RankedPrediction[bool], y bool) num.Num {
				if p.Payload == y {
					return num.Int(int64(4 - p.Rank))
				}
				return num.Int(0)
			}),
			ta.TopKHitRate("hit", 2, hit),
		},
	}
}

// 前推切分按窗口不变量、配置方法与确定性验证。
func TestWalkSplitsProperties(t *testing.T) {
	for _, count := range []int{1, 5, 20, 45, 60, 100, 130} {
		bars := make([]ta.Bar, count)
		for i := range bars {
			bars[i].End = time.Unix(int64(i), 0)
		}
		s, err := ta.NewSeries(bars)
		if err != nil {
			t.Fatal("行情构建失败", err)
		}
		configs := []ta.WalkForwardConfig{ta.DefaultWalkForwardConfig(), s.WalkForwardConfig(), walkConfig()}
		for configIndex, cfg := range configs {
			splits := s.WalkForwardSplits(cfg)
			ids := map[string]bool{}
			holdouts := 0
			for _, f := range splits {
				if f.ID == "" || ids[f.ID] {
					t.Fatalf("数量 %d 配置 %d 的切分标识缺失或重复", count, configIndex)
				}
				ids[f.ID] = true
				if f.TrainBarCount() < cfg.MinTrainBars || f.TestBarCount() < 1 {
					t.Fatalf("数量 %d 配置 %d 的切分 %s 训练不足或测试为空", count, configIndex, f.ID)
				}
				if f.TestStart <= f.TrainEnd {
					t.Fatalf("数量 %d 配置 %d 的切分 %s 训练与测试重叠", count, configIndex, f.ID)
				}
				if f.TestStart < 0 || f.TestEnd >= count || f.TrainStart < 0 || f.TrainEnd >= count {
					t.Fatalf("数量 %d 配置 %d 的切分 %s 索引越界", count, configIndex, f.ID)
				}
				if f.Holdout {
					holdouts++
				}
			}
			if holdouts > 1 {
				t.Fatalf("数量 %d 配置 %d 出现多个保留折", count, configIndex)
			}
			// 确定性。
			again := s.WalkForwardSplits(cfg)
			if len(again) != len(splits) {
				t.Fatalf("数量 %d 配置 %d 的切分不可复现", count, configIndex)
			}
			for i := range splits {
				if again[i] != splits[i] {
					t.Fatalf("数量 %d 配置 %d 第 %d 个切分不可复现", count, configIndex, i)
				}
			}
		}
		// 配置方法的稳定性质。
		cfg := walkConfig()
		horizons := cfg.AllHorizons()
		if !slices.Contains(horizons, cfg.PrimaryHorizon) {
			t.Fatal("主持有期应包含在全部持有期中")
		}
		if len(cfg.AllTopKs()) == 0 || cfg.ConfigHash() == "" {
			t.Fatal("配置的保留量与哈希应为非空")
		}
		other := cfg
		other.Seed++
		if other.ConfigHash() == cfg.ConfigHash() {
			t.Fatal("不同配置的哈希应不同")
		}
	}
}

// 前推执行按审计因果约束、指标完备性、并行确定性与进度一致验证。
func TestWalkForwardProperties(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	run := func(parallel int) (*ta.WalkForwardResult[bool, bool], []ta.LeakageAudit, int, error) {
		e := walkEngine()
		e.Parallelism = parallel
		var events []ta.LeakageAudit
		e.Audit = func(a ta.LeakageAudit) { events = append(events, a) }
		count := 0
		e.Progress = func(i int) error {
			count++
			if count != i {
				return errors.New("进度回调顺序错误")
			}
			return nil
		}
		res, err := e.Run(s, 2, walkConfig())
		return res, events, count, err
	}
	serial, serialEvents, serialCount, err := run(1)
	if err != nil {
		t.Fatal("串行前推执行失败", err)
	}
	parallel, _, parallelCount, err := run(3)
	if err != nil {
		t.Fatal("并行前推执行失败", err)
	}
	if len(serial.Failures) != 0 || len(serial.Audit) == 0 {
		t.Fatalf("前推汇总不符：失败折 %v，审计 %d", serial.Failures, len(serial.Audit))
	}
	if serialCount != len(serial.Snapshots) || parallelCount != len(parallel.Snapshots) {
		t.Fatalf("进度回调次数与快照数量不一致：%d/%d", serialCount, len(serial.Snapshots))
	}
	if !slices.Equal(serialEvents, serial.Audit) || len(serial.Audit) != len(parallel.Audit) {
		t.Fatalf("审计事件与结果不一致：串行 %d，并行 %d", len(serial.Audit), len(parallel.Audit))
	}
	// 审计的因果约束：可见范围不超过决策根，标签从决策之后开始。
	for i, audit := range serial.Audit {
		if audit.VisibleStart < 0 || audit.VisibleEnd > audit.Decision || audit.LabelStart <= audit.Decision {
			t.Fatalf("审计 %d 违反因果约束：%+v", i, audit)
		}
		if audit.LabelEnd < audit.LabelStart || audit.Horizon < 1 || audit.FoldID == "" {
			t.Fatalf("审计 %d 的标签区间或折标识无效：%+v", i, audit)
		}
		if audit.Decision < audit.VisibleStart {
			t.Fatalf("审计 %d 的决策根位于可见范围之前", i)
		}
	}
	// 并行与串行结果一致（审计顺序与全局指标）。
	for i := range serial.Audit {
		if serial.Audit[i] != parallel.Audit[i] {
			t.Fatalf("审计 %d 在串行与并行执行间不一致", i)
		}
	}
	for h, metrics := range serial.GlobalMetrics {
		other := parallel.GlobalMetrics[h]
		for name, value := range metrics {
			if !sameSerializedNum(value, other[name]) {
				t.Fatalf("持有期 %d 的全局指标 %s 在并行执行间不一致", h, name)
			}
		}
		if len(serial.Observations[h]) == 0 {
			t.Fatalf("持有期 %d 应有观测", h)
		}
		for foldID, foldMetrics := range serial.FoldMetrics[h] {
			for name, value := range foldMetrics {
				if !sameSerializedNum(value, parallel.FoldMetrics[h][foldID][name]) {
					t.Fatalf("持有期 %d 折 %s 的指标 %s 在并行执行间不一致", h, foldID, name)
				}
			}
		}
	}
	// 指标齐全：全局指标包含每个已注册指标名。
	for h := range serial.GlobalMetrics {
		for _, metric := range walkEngine().Metrics {
			if _, ok := serial.GlobalMetrics[h][metric.Name]; !ok {
				t.Fatalf("持有期 %d 缺少指标 %s", h, metric.Name)
			}
		}
	}
	if len(serial.Runtimes) == 0 {
		t.Fatal("前推应记录运行耗时")
	}
	_ = fmt.Sprint
	_ = strings.Join
}
