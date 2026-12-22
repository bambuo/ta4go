package ta_test

import (
	"sync"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 触发规则按窗口与复位语义验证：默认满足即复位，窗口由触发当根向后
// 延展；动量状态规则与状态序列逐根等价；并发回测互不干扰。
func TestTriggeredRuleWindowAndReset(t *testing.T) {
	// 触发当根满足且委托为真：默认复位语义下只在触发当根为真。
	rule := ta.TriggeredRule{Stages: []ta.TriggerStage{
		{Trigger: ta.Fixed(5, 8).WithRecord(), Delegate: ta.Boolean(true).WithRecord(), Window: 3},
	}}.NewRule()
	for i := range 16 {
		want := i == 5 || i == 8
		if got := rule(i, ta.Record{}); got != want {
			t.Fatalf("第 %d 根触发结果为 %t，应为 %t", i, got, want)
		}
	}

	// 触发当根委托为假，下一根（窗口内）委托为真：应在下一根满足后复位。
	delayed := ta.TriggeredRule{Stages: []ta.TriggerStage{
		{Trigger: ta.Fixed(5).WithRecord(), Delegate: ta.Fixed(6).WithRecord(), Window: 3},
	}}.NewRule()
	results := make([]bool, 12)
	for i := range results {
		results[i] = delayed(i, ta.Record{})
	}
	if results[5] {
		t.Error("触发当根委托为假时不应输出真")
	}
	for i, got := range results {
		if i != 5 && i != 6 && got {
			t.Fatalf("第 %d 根不应在窗口外触发", i)
		}
	}
	if !results[6] {
		t.Error("窗口内委托为真时应输出真")
	}

	// 同配置与同输入序列重建规则可复现。
	first := ta.TriggeredRule{Stages: []ta.TriggerStage{
		{Trigger: ta.Fixed(2, 7, 11).WithRecord(), Delegate: ta.Fixed(2, 8, 11, 12).WithRecord(), Window: 2},
	}}.NewRule()
	second := ta.TriggeredRule{Stages: []ta.TriggerStage{
		{Trigger: ta.Fixed(2, 7, 11).WithRecord(), Delegate: ta.Fixed(2, 8, 11, 12).WithRecord(), Window: 2},
	}}.NewRule()
	for i := range 20 {
		if first(i, ta.Record{}) != second(i, ta.Record{}) {
			t.Fatalf("第 %d 根的触发规则不可复现", i)
		}
	}
}

func TestEdgeHealthyAndMomentumStateRules(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	edge := s.Close().VolatilityNormalizedMACD(3, 7, 5, 4, num.Int(100)).Line
	states := edge.MomentumStates(ta.DefaultMACDVMomentumProfile())
	zero := s.Constant(num.Int(0))
	slope := s.Close().ROC(3)
	threshold := slope.SMA(5)

	healthyRules := []ta.Rule{
		edge.EdgeHealthy(zero), edge.EdgeHealthy(zero, slope),
		edge.EdgeHealthy(threshold, slope, threshold), edge.EdgeHealthy(edge),
	}
	for i := range s.Len() {
		for _, rule := range healthyRules {
			_ = rule(i)
		}
		// 状态规则与状态序列逐根等价。
		state := states.Value(i)
		for candidate := ta.MomentumUndefined; candidate <= ta.MomentumLowRisk; candidate++ {
			matched := ta.MomentumState(states, candidate)(i)
			if matched != (state == candidate) {
				t.Fatalf("第 %d 根的动量状态规则 %d 与状态序列不符", i, candidate)
			}
		}
	}

	// 复现性。
	againStates := edge.MomentumStates(ta.DefaultMACDVMomentumProfile())
	for i := range s.Len() {
		if againStates.Value(i) != states.Value(i) {
			t.Fatalf("第 %d 根的动量状态不可复现", i)
		}
	}
}

func TestTriggeredParallelBacktest(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	rule := ta.TriggeredRule{Stages: []ta.TriggerStage{{Trigger: ta.Fixed(1).WithRecord(), Delegate: ta.Fixed(7).WithRecord(), Window: 6}}}.NewRule()
	strategy := ta.Strategy{EntryWhen: rule, Exit: ta.Fixed(10)}
	var group sync.WaitGroup
	for range 32 {
		group.Go(func() {
			r, err := s.Backtest(strategy, ta.Execution{})
			if err != nil || len(r.Closed) != 1 || r.Closed[0].Entry.Index != 8 {
				t.Errorf("并发回测激活状态异常，持仓 %v，错误 %v", r.Closed, err)
			}
		})
	}
	group.Wait()
}

func TestTriggeredBacktestBehavior(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	buildStrategy := func(reset int, window int, resetAll bool) ta.Strategy {
		rule := ta.TriggeredRule{
			Always:        func(i int, _ ta.Record) bool { return i%29 == 22 },
			ExplicitReset: func(i int, _ ta.Record) bool { return i%19 == 2 },
			ResetAll:      resetAll,
			Stages: []ta.TriggerStage{
				{Trigger: func(i int, _ ta.Record) bool { return i%13 < 4 }, Delegate: func(i int, _ ta.Record) bool { return i%3 == 1 }, Window: window, Reset: ta.TriggerReset(reset)},
				{Trigger: func(i int, _ ta.Record) bool { return i%11 == 4 }, Delegate: func(i int, _ ta.Record) bool { return i%5 == 3 }, Window: 5},
			},
		}.NewRule()
		return ta.Strategy{EntryWhen: rule, ExitWhen: rule}
	}
	for _, reset := range []int{0, 1, 2} {
		for _, window := range []int{0, 2, 4} {
			for _, resetAll := range []bool{false, true} {
				for _, side := range []ta.Side{ta.Buy, ta.Sell} {
					for _, source := range []ta.PriceSource{ta.NextOpen, ta.CurrentClose} {
						strategy := buildStrategy(reset, window, resetAll)
						e := ta.Execution{Side: side, Source: source}
						r, err := s.Backtest(strategy, e)
						if err != nil {
							t.Fatalf("触发回测失败：%v", err)
						}
						for _, p := range r.Closed {
							if p.Entry.Index >= p.Exit.Index {
								t.Fatalf("进出场索引顺序错误")
							}
						}
						again, err := s.Backtest(strategy, e)
						if err != nil || len(again.Closed) != len(r.Closed) || !again.NetReturn().Equal(r.NetReturn()) {
							t.Fatalf("触发回测不可复现")
						}
					}
				}
			}
		}
	}
}
