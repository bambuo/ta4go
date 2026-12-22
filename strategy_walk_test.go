package ta_test

import (
	"errors"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 策略前推按折切分、强制平仓、失败隔离与指标一致性验证。
func TestStrategyWalkFoldsAndIsolation(t *testing.T) {
	for _, data := range []struct {
		name string
		n    int
	}{{"varied", 128}, {"reference", 41}} {
		s, _ := reference(t, data.name, data.n)
		cfg := ta.WalkForwardConfig{MinTrainBars: 17, TestBars: 12, StepBars: 9, PurgeBars: 1, EmbargoBars: 1,
			HoldoutBars: 9, PrimaryHorizon: 2, OptimizationTopK: 1, Seed: -81}
		for mode := range 5 {
			strategy := ta.Strategy{Entry: func(i int) bool { return mode != 4 && i%5 == 1 }, Exit: func(i int) bool { return i%5 == 4 }}
			progress := 0
			e := ta.StrategyWalkForwardExecutor{Execution: ta.Execution{Side: ta.Side(mode % 2), Amount: parse(t, "2.5"), Fee: ta.LinearFee(parse(t, ".001"))},
				Progress: func(i int) error {
					progress++
					if i != progress {
						t.Fatalf("%s 模式 %d 进度为 %d，应为 %d", data.name, mode, i, progress)
					}
					return nil
				}}
			if mode == 1 {
				e.Execution.Source = ta.CurrentClose
			}
			if mode >= 2 {
				e.Factory = func(f ta.WalkForwardSplit) (ta.Strategy, error) {
					if mode == 3 && f.ID == "fold-1" {
						return ta.Strategy{}, errors.New("第一折失败")
					}
					return ta.Strategy{Entry: func(i int) bool { return mode != 4 && i == f.TestStart }, Exit: func(int) bool { return false }}, nil
				}
				e.Execution.PositionSize = func(ctx ta.SizingContext) num.Num { return num.Int(int64(ctx.SignalIndex%3 + 1)) }
			}
			report, err := e.Execute(s, strategy, cfg)
			if err != nil {
				t.Fatalf("%s 模式 %d 前推失败：%v", data.name, mode, err)
			}
			criterion := ta.NetReturnCriterion(ta.MultiplicativeReturn).Calculate
			scores := report.CriterionValuesByFold(criterion)
			values := report.CriterionValues(criterion)
			hold, ok := report.HoldoutFold()
			if !ok || hold.Split.ID != "holdout" || len(report.Folds) != len(scores) || len(values) != len(scores) {
				t.Fatalf("%s 模式 %d 的保留折或分数缺失", data.name, mode)
			}
			if len(report.OutOfSampleFolds()) != 1 || report.OutOfSampleFolds()[0].Split.ID != "holdout" {
				t.Fatalf("%s 模式 %d 的样本外折应只有保留折", data.name, mode)
			}
			if len(report.InSampleFolds()) != len(report.Folds)-1 {
				t.Fatalf("%s 模式 %d 的样本内折数量不符", data.name, mode)
			}
			for index, f := range report.Folds {
				if f.Record.Open != nil {
					t.Fatalf("%s 模式 %d 第 %d 折结束时仍有持仓", data.name, mode, index)
				}
				split := f.Split
				if split.TestEnd < split.TestStart || split.TestStart > s.Len() {
					t.Fatalf("%s 模式 %d 第 %d 折的测试区间无效：%+v", data.name, mode, index, split)
				}
				if !values[index].Equal(scores[split.ID]) {
					t.Fatalf("%s 模式 %d 第 %d 折的分数映射不一致", data.name, mode, index)
				}
				if p := f.Performance; p.Wins+p.Losses+p.BreakEven != p.Positions {
					t.Fatalf("%s 模式 %d 第 %d 折的胜负统计与持仓数不一致", data.name, mode, index)
				}
			}
			if mode == 3 {
				if len(report.Failures) != 1 || report.Failures[0].Order != 0 {
					t.Fatalf("%s 模式 3 应隔离第一折失败，实际 %+v", data.name, report.Failures)
				}
			} else if len(report.Failures) != 0 {
				t.Fatalf("%s 模式 %d 不应有失败折", data.name, mode)
			}
			if mode == 4 {
				for _, f := range report.Folds {
					if f.Record.Open != nil || len(f.Record.Closed) != 0 {
						t.Fatalf("%s 模式 4 不应产生持仓", data.name)
					}
				}
			}
			// 复现性。
			againExec := e
			againExec.Progress = nil
			again, err := againExec.Execute(s, strategy, cfg)
			if err != nil || len(again.Folds) != len(report.Folds) {
				t.Fatalf("%s 模式 %d 的前推不可复现", data.name, mode)
			}
			againScores := again.CriterionValuesByFold(criterion)
			for id, score := range scores {
				if !againScores[id].Equal(score) {
					t.Fatalf("%s 模式 %d 的折分数不可复现", data.name, mode)
				}
			}
		}
	}
}

func TestStrategyWalkCallbacks(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	strategy := ta.Strategy{Entry: func(i int) bool { return i%3 == 0 }, Exit: func(i int) bool { return i%3 == 2 }}
	calls := 0
	e := ta.StrategyWalkForwardExecutor{Statement: func(_ *ta.Series, strategy ta.Strategy, r ta.Record) (ta.TradingStatement, error) {
		calls++
		if calls == 2 {
			panic("报表生成异常")
		}
		scores := ta.MetricValues{"净回报": r.NetReturn()}
		statement := r.Statement(strategy, scores)
		clear(scores)
		return statement, nil
	}}
	report, err := e.Execute(s, strategy, walkConfig())
	if err != nil || len(report.Failures) != 1 || report.Failures[0].Order != 1 || len(report.Folds) != 5 {
		t.Fatal("未隔离报表异常", err)
	}
	if report.Runtime.Min > report.Runtime.Median || report.Runtime.Median > report.Runtime.Max || report.Duration < report.Runtime.Max {
		t.Fatal("运行时间报告不一致")
	}
	for _, f := range report.Folds {
		if !f.Scores["净回报"].Equal(f.Record.NetReturn()) || f.Performance.CompareReport(f.Record.Performance()) != 0 {
			t.Fatal("交易报告未保留原始指标")
		}
	}
	stop := errors.New("用户停止")
	e.Progress = func(int) error { return stop }
	if _, err := e.Execute(s, strategy, walkConfig()); !errors.Is(err, stop) {
		t.Fatal("进度回调错误未传递")
	}
	empty, _ := ta.NewSeries(nil)
	report, err = e.Execute(empty, strategy, walkConfig())
	if err != nil || len(report.Folds) != 0 || report.Duration != 0 {
		t.Fatal("空行情不应执行回测", err)
	}
	if _, ok := report.HoldoutFold(); ok {
		t.Fatal("空行情不应返回保留折")
	}
}
