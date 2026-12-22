package ta_test

import (
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func batchStrategies() []ta.Strategy {
	out := make([]ta.Strategy, 20)
	for j := range out {
		k := j % 10
		out[j] = ta.Strategy{Name: "策略" + strconv.Itoa(j), Entry: func(i int) bool {
			if k == 4 {
				panic("无效规则")
			}
			return k != 9 && i%(k+3) == 1
		}, Exit: func(i int) bool { return i%(k+3) == k+2 }}
	}
	return out
}

func batchExecutor(t *testing.T) ta.BacktestExecutor {
	return ta.BacktestExecutor{Execution: ta.Execution{Fee: ta.LinearFee(parse(t, ".001")), Amount: parse(t, "2.5")}}
}
func batchCriterion(kind int) ta.RankingCriterion {
	return ta.RankingCriterion{Name: []string{"净回报", "笔数", "首笔", "固定", "缺失", "异常"}[kind], Minimize: kind == 1, Calculate: func(_ *ta.Series, r ta.Record) num.Num {
		n := len(r.Closed)
		switch kind {
		case 1:
			return num.Int(int64(n))
		case 2:
			if n%3 == 0 {
				return num.NaN()
			}
			return r.Closed[0].Profit()
		case 3:
			return num.Int(7)
		case 4:
			return num.NaN()
		case 5:
			if n == 0 {
				panic("无法计分")
			}
			return num.Int(int64(n))
		default:
			return r.NetReturn()
		}
	}}
}

// 批量回测按语句与运行明细一致、并发与串行结果一致、进度连续与
// 失败隔离验证。
func TestBatchExecuteProperties(t *testing.T) {
	for _, data := range []struct {
		name string
		n    int
	}{{"varied", 128}, {"reference", 41}} {
		s, _ := reference(t, data.name, data.n)
		for mode := range 7 {
			build := func(workers int) ta.BacktestExecutor {
				e := batchExecutor(t)
				e.Parallelism = workers
				if workers == 4 {
					e.BatchSize = 7
				}
				if mode == 1 || mode == 3 {
					e.Execution.Side = ta.Sell
					e.Execution.PositionSize = func(ctx ta.SizingContext) num.Num { return num.Int(int64(1 + ctx.SignalIndex%3)) }
				}
				return e
			}
			run := func(e ta.BacktestExecutor) (ta.BacktestResult, error) {
				if mode < 2 {
					return e.Execute(s, batchStrategies())
				}
				kind := []int{0, 1, 2, 5, 4}[mode-2]
				limit := []int{5, 4, 50, 8, 3}[mode-2]
				return e.ExecuteAndKeepTopK(s, batchStrategies(), batchCriterion(kind), limit)
			}
			e := build(4)
			progress := 0
			e.Progress = func(i int) error {
				progress++
				if progress != i {
					return errors.New("进度顺序错误")
				}
				return nil
			}
			result, err := run(e)
			if err != nil {
				t.Fatalf("%s 模式 %d 回测失败：%v", data.name, mode, err)
			}
			if len(result.Statements) == 0 {
				t.Fatalf("%s 模式 %d 应至少有一项成功", data.name, mode)
			}
			if len(result.Statements) != len(result.Runtimes) {
				t.Fatalf("%s 模式 %d 的语句与运行明细数量不一致", data.name, mode)
			}
			if len(result.TradingRecords()) != len(result.Statements) || len(result.CriterionValues(batchCriterion(0).Calculate)) != len(result.Statements) {
				t.Fatalf("%s 模式 %d 的记录与评分数量不一致", data.name, mode)
			}
			if progress != len(batchStrategies()) {
				t.Fatalf("%s 模式 %d 进度回调 %d 次，应为全部策略数 %d",
					data.name, mode, progress, len(batchStrategies()))
			}
			seen := map[string]bool{}
			for i, statement := range result.Statements {
				name := statement.Strategy.Name
				if name == "" || seen[name] {
					t.Fatalf("%s 模式 %d 的策略名缺失或重复", data.name, mode)
				}
				seen[name] = true
				if result.Runtimes[i].Strategy.Name != name {
					t.Fatalf("%s 模式 %d 第 %d 项的运行明细与语句不匹配", data.name, mode, i)
				}
				if result.Runtimes[i].Duration < result.Runtime.Min || result.Runtimes[i].Duration > result.Runtime.Max {
					t.Fatalf("%s 模式 %d 第 %d 项的耗时超出汇总区间", data.name, mode, i)
				}
			}
			// 并发与串行结果一致（同名顺序与净收益相同）。
			serial, err := run(build(1))
			if err != nil || len(serial.Statements) != len(result.Statements) {
				t.Fatalf("%s 模式 %d 的串行与并行结果数量不一致", data.name, mode)
			}
			for i := range result.Statements {
				if serial.Statements[i].Strategy.Name != result.Statements[i].Strategy.Name ||
					!serial.Statements[i].Record.NetReturn().Equal(result.Statements[i].Record.NetReturn()) {
					t.Fatalf("%s 模式 %d 第 %d 项的并发与串行结果不一致", data.name, mode, i)
				}
			}
		}
	}
}

func TestBatchFailures(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	e := batchExecutor(t)
	if r, err := e.Execute(s, nil); err != nil || r.Duration != 0 {
		t.Fatal("空批次结果异常", err)
	}
	list := batchStrategies()
	if r, err := e.Execute(s, []ta.Strategy{list[4], list[14]}); err == nil || len(r.Failures) != 2 {
		t.Fatal("全部失败时应保留原因并返回错误")
	}
	stop := errors.New("进度中止")
	e.Parallelism = 3
	var active atomic.Int32
	e.Statement = func(_ *ta.Series, strategy ta.Strategy, r ta.Record) (ta.TradingStatement, error) {
		defer active.Add(-1)
		if active.Add(1) > 3 {
			t.Error("并发数量超过限制")
		}
		return r.Statement(strategy, nil), nil
	}
	e.Progress = func(i int) error {
		if i == 3 {
			return stop
		}
		return nil
	}
	if _, err := e.Execute(s, list); !errors.Is(err, stop) || active.Load() != 0 {
		t.Fatal("中止后仍有任务未退出", err)
	}
	e.Progress = nil
	if _, err := e.ExecuteAndKeepTopK(s, list, batchCriterion(0), 0); err == nil {
		t.Fatal("不应允许零保留量")
	}
	e.Parallelism = -1
	if _, err := e.Execute(s, list); err == nil {
		t.Fatal("不应允许负并发度")
	}
}

// 组合回测按回测与折分析的一致性验证。
func TestBatchCombinedProperties(t *testing.T) {
	for _, data := range []struct {
		name string
		n    int
	}{{"varied", 128}, {"reference", 41}} {
		s, _ := reference(t, data.name, data.n)
		cfg := ta.WalkForwardConfig{MinTrainBars: 17, TestBars: 12, StepBars: 9, PurgeBars: 1, EmbargoBars: 1, HoldoutBars: 9, PrimaryHorizon: 2, OptimizationTopK: 1, Seed: -81}
		for mode := range 2 {
			e := batchExecutor(t)
			if mode == 1 {
				e.Execution.Side = ta.Sell
				e.Execution.PositionSize = func(ctx ta.SizingContext) num.Num { return num.Int(int64(1 + ctx.SignalIndex%3)) }
			}
			result, err := e.ExecuteWithWalkForward(s, batchStrategies()[1+mode], cfg)
			if err != nil {
				t.Fatalf("%s 模式 %d 组合回测失败：%v", data.name, mode, err)
			}
			if len(result.Backtest.Statements) != 1 {
				t.Fatalf("%s 模式 %d 的回测语句数量为 %d，应为 1", data.name, mode, len(result.Backtest.Statements))
			}
			wr := result.WalkForward
			if len(wr.Folds) == 0 {
				t.Fatalf("%s 模式 %d 的前推折为空", data.name, mode)
			}
			profile := ta.RankingProfile{Criteria: []ta.WeightedCriterion{
				{Value: batchCriterion(0), Weight: num.Int(2)}, {Value: batchCriterion(1), Weight: num.Int(1)},
			}}
			ranked := wr.RankTradingStatements(profile)
			if len(ranked) == 0 {
				t.Fatalf("%s 模式 %d 的折排名为空", data.name, mode)
			}
			seen := map[int]bool{}
			for _, item := range ranked {
				if item.OriginalIndex < 0 || item.OriginalIndex >= len(wr.Folds) {
					t.Fatalf("%s 模式 %d 的折排名索引 %d 越界", data.name, mode, item.OriginalIndex)
				}
				if seen[item.OriginalIndex] {
					t.Fatalf("%s 模式 %d 的折排名索引重复", data.name, mode)
				}
				seen[item.OriginalIndex] = true
				if wr.Folds[item.OriginalIndex].Split.ID == "" {
					t.Fatalf("%s 模式 %d 的折缺少标识", data.name, mode)
				}
				if _, ok := item.RawScores["净回报"]; !ok {
					t.Fatalf("%s 模式 %d 的折排名缺少净回报指标", data.name, mode)
				}
				if _, ok := item.RawScores["笔数"]; !ok {
					t.Fatalf("%s 模式 %d 的折排名缺少笔数指标", data.name, mode)
				}
			}
			// 复现性。
			again, err := e.ExecuteWithWalkForward(s, batchStrategies()[1+mode], cfg)
			if err != nil || len(again.WalkForward.Folds) != len(wr.Folds) {
				t.Fatalf("%s 模式 %d 的组合回测不可复现", data.name, mode)
			}
			againRanked := again.WalkForward.RankTradingStatements(profile)
			for i := range ranked {
				if againRanked[i].OriginalIndex != ranked[i].OriginalIndex {
					t.Fatalf("%s 模式 %d 的折排名顺序不可复现", data.name, mode)
				}
			}
		}
	}
}

// 批量大小与保留上限按候选计数守恒和进度连续性验证。
func TestBatchLimitsProperties(t *testing.T) {
	source, _ := reference(t, "varied", 128)
	s, err := ta.NewSeries([]ta.Bar{source.Bar(0), source.Bar(1)})
	if err != nil {
		t.Fatal(err)
	}
	for _, count := range []int{0, 1, 7, 50, 97, 200} {
		for _, keep := range []bool{false, true} {
			list := make([]ta.Strategy, count)
			for i := range list {
				list[i] = ta.Strategy{Name: "测试" + strconv.Itoa(i), Entry: func(int) bool {
					if i%97 == 0 {
						panic("测试异常")
					}
					return false
				}, Exit: ta.Boolean(false)}
			}
			calls := 0
			executor := ta.BacktestExecutor{Progress: func(completed int) error {
				calls++
				if completed != calls {
					return errors.New("回调次序错误")
				}
				return nil
			}}
			var r ta.BacktestResult
			var runErr error
			if !keep {
				executor.BatchSize = 313
				r, runErr = executor.Execute(s, list)
			} else {
				c := ta.RankingCriterion{Name: "净盈亏", Calculate: func(_ *ta.Series, r ta.Record) num.Num { return r.Performance().Net.Total }}
				r, runErr = executor.ExecuteAndKeepTopK(s, list, c, 7)
			}
			if runErr != nil && len(r.Failures) != count {
				t.Fatalf("数量 %d 保留 %t 的执行失败：%v", count, keep, runErr)
			}
			if calls != count {
				t.Fatalf("数量 %d 保留 %t 的进度回调 %d 应等于策略数", count, keep, calls)
			}
			if runErr != nil {
				continue
			}
			if len(r.Statements) > count {
				t.Fatalf("数量 %d 保留 %t 的结果条数超出输入", count, keep)
			}
			if keep && len(r.Statements) > 7 {
				t.Fatalf("保留上限 7 未被遵守，实际 %d", len(r.Statements))
			}
			if !keep && len(r.Statements)+len(r.Failures) != count {
				t.Fatalf("全量执行的成功与失败之和 %d 应等于输入 %d", len(r.Statements)+len(r.Failures), count)
			}
			_ = fmt.Sprint
		}
	}
}
