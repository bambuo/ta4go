package ta_test

import (
	"encoding/csv"
	"os"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// fixture 读取测试数据表（行数为 count+1，首行为表头）。
// checkNumbers 逐项对照数值列表，NaN 视为相等。
func fixture(t *testing.T, name string, count int) [][]string {
	t.Helper()
	f, err := os.Open("testdata/" + name + ".csv")
	if err != nil {
		t.Fatal("执行失败", err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal("执行失败", err)
	}
	if len(rows) != count+1 {
		t.Fatalf("%s 行数不符，实际为 %d", name, len(rows))
	}
	return rows
}

func checkNumbers(t *testing.T, names, want []string, got ...num.Num) {
	t.Helper()
	if len(want) != len(got) {
		t.Fatalf("预期 %d 个数值，实际 %d 个", len(want), len(got))
	}
	for i, v := range got {
		expected := parse(t, want[i])
		if !v.Equal(expected) && !(v.IsNaN() && expected.IsNaN()) {
			t.Errorf("%s = %s，预期 %s", names[i], v, want[i])
		}
	}
}

// 执行配置按成交数量、费用模型、价格来源与期末平仓的行为验证。
func TestExecutionConfigurations(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	strategy := ta.Strategy{Entry: func(i int) bool { return i%6 == 0 }, Exit: func(i int) bool { return i%6 == 3 }}
	type configCase struct {
		name      string
		execution ta.Execution
	}
	cases := []configCase{
		{"成交默认", ta.Execution{Amount: parse(t, "2.5")}},
		{"当根收盘", ta.Execution{Amount: parse(t, "2.5"), Source: ta.CurrentClose}},
		{"固定费用", ta.Execution{Amount: parse(t, "2.5"), Fee: ta.FixedFee(parse(t, "0.125"))}},
		{"比例费用", ta.Execution{Amount: parse(t, "2.5"), Fee: ta.LinearFee(parse(t, "0.001")), Slippage: parse(t, "0.0025")}},
		{"空头借贷", ta.Execution{Amount: parse(t, "2.5"), Side: ta.Sell, Holding: ta.LinearBorrowing(parse(t, "0.0003"), ta.ShortOnly)}},
		{"期末平仓", ta.Execution{Amount: parse(t, "2.5"), ExitOnEnd: true}},
	}
	for _, tc := range cases {
		r, err := s.BacktestRange(strategy, tc.execution, 0, 38)
		if err != nil {
			t.Fatalf("%s 回测失败：%v", tc.name, err)
		}
		if tc.execution.ExitOnEnd {
			if r.Open != nil || len(r.Closed) != 7 {
				t.Fatalf("%s 应得到 7 笔平仓且无未平仓，实际 %d/%v", tc.name, len(r.Closed), r.Open != nil)
			}
		} else if r.Open == nil || len(r.Closed) != 6 {
			t.Fatalf("%s 应得到 6 笔平仓并保留未平仓，实际 %d/%v", tc.name, len(r.Closed), r.Open != nil)
		}
		for k, p := range r.Closed {
			if p.Entry.Index >= p.Exit.Index {
				t.Fatalf("%s 第 %d 笔的进出场索引顺序错误", tc.name, k)
			}
			if p.Entry.Amount.Float64() <= 0 {
				t.Fatalf("%s 第 %d 笔的成交数量应为正", tc.name, k)
			}
			if p.Entry.Cost.Float64() < 0 || p.Exit.Cost.Float64() < 0 {
				t.Fatalf("%s 第 %d 笔的费用不应为负", tc.name, k)
			}
			if p.HoldingCost.Float64() < 0 {
				t.Fatalf("%s 第 %d 笔的持仓成本不应为负", tc.name, k)
			}
		}
		p := r.Performance()
		if p.Positions != len(r.Closed) {
			t.Fatalf("%s 的持仓统计 %d 与记录不符", tc.name, p.Positions)
		}
		if p.Wins+p.Losses+p.BreakEven != p.Positions {
			t.Fatalf("%s 的胜负统计与持仓数不一致", tc.name)
		}
		assertPerformanceConsistent(t, tc.name, r)
		// 复现性。
		again, err := s.BacktestRange(strategy, tc.execution, 0, 38)
		if err != nil || len(again.Closed) != len(r.Closed) || !again.NetReturn().Equal(r.NetReturn()) {
			t.Fatalf("%s 的回测不可复现", tc.name)
		}
	}

	// 期末平仓与不平仓的净收益不同：前者多平一笔。
	openCfg := ta.Execution{Amount: parse(t, "2.5")}
	closedCfg := ta.Execution{Amount: parse(t, "2.5"), ExitOnEnd: true}
	opened, _ := s.BacktestRange(strategy, openCfg, 0, 38)
	closed, _ := s.BacktestRange(strategy, closedCfg, 0, 38)
	if closed.NetReturn().Equal(opened.NetReturn()) {
		t.Error("期末平仓应改变净收益")
	}
}

func assertPerformanceConsistent(t *testing.T, name string, r ta.Record) {
	t.Helper()
	p := r.Performance()
	if p.Gross.Total.Float64() < 0 && p.Net.Total.Float64() > p.Gross.Total.Float64()+1e-9 {
		t.Fatalf("%s 的净收益不应高于毛收益", name)
	}
	if p.Net.Profit.Float64()+p.Net.Loss.Float64()-p.Net.Total.Float64() > 1e-6 {
		t.Fatalf("%s 的净盈亏与盈亏分量不一致", name)
	}
	if p.Wins < 0 || p.Losses < 0 || p.BreakEven < 0 {
		t.Fatalf("%s 的胜负计数为负", name)
	}
	if p.MaxConsecutiveProfit.Float64() < 0 || p.MaxConsecutiveLoss.Float64() > 0 {
		t.Fatalf("%s 的连续盈亏统计为负", name)
	}
}

func TestExecutionRejectsInvalidParameters(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	strategy := ta.Strategy{Entry: func(i int) bool { return i%6 == 0 }, Exit: func(i int) bool { return i%6 == 3 }}
	for _, bad := range []ta.Execution{
		{Slippage: num.Int(1)}, {Amount: num.Int(-1)}, {Source: 9}, {Side: 3}, {StopLimit: &ta.StopLimit{}},
		{PositionSize: func(ta.SizingContext) num.Num { return num.NaN() }},
	} {
		if _, err := s.Backtest(strategy, bad); err == nil {
			t.Fatal("错误接受了无效成交参数", bad)
		}
	}
}
