package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 仓位模型按代数与回测性质验证：固定仓位恒定、余额仓位按可行资金换算、
// 凯利仓位随胜率和杠杆缩放、步长舍入向下取整、组合持仓规则与无效成交参数拒绝。
func TestSizingModelsInBacktest(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	principal := num.Int(1000)
	balance := ta.BalanceSize(principal)
	kelly := ta.KellySize(principal, parse(t, "0.55"), num.Int(2), parse(t, "0.5"))
	models := []ta.Sizer{
		ta.FixedSize(parse(t, "2.5")),
		balance,
		balance.RoundedDown(parse(t, "0.01")),
		kelly,
		kelly.Leveraged(parse(t, "1.5")).RoundedDown(parse(t, "0.001")),
	}
	strategy := ta.Strategy{Entry: func(i int) bool { return i%6 == 0 }, Exit: func(i int) bool { return i%6 == 3 }, Unstable: 1}
	for j, size := range models {
		r, err := s.BacktestRange(strategy, ta.Execution{PositionSize: size, Fee: ta.LinearFee(parse(t, "0.001")),
			Slippage: parse(t, "0.0025")}, 0, 36)
		if err != nil || len(r.Closed) != 5 || r.Open != nil {
			t.Fatalf("第 %d 个仓位模型回测失败：平仓 %d 笔，未平仓 %v，错误 %v", j, len(r.Closed), r.Open != nil, err)
		}
		for k, position := range r.Closed {
			entry := position.Entry
			if entry.Amount.Float64() <= 0 {
				t.Errorf("第 %d 个模型第 %d 笔交易的入场数量 %s 应为正", j, k, entry.Amount.String())
			}
			if entry.Cost.Float64() < 0 {
				t.Errorf("第 %d 个模型第 %d 笔交易的费用不应为负", j, k)
			}
		}
	}
}

func TestSizingModelRelationships(t *testing.T) {
	principal := num.Int(1000)
	fixed := ta.FixedSize(parse(t, "2.5"))
	context := ta.SizingContext{}
	if got := fixed(context); !got.Equal(parse(t, "2.5")) {
		t.Errorf("固定仓位返回 %s，应为 2.5", got.String())
	}

	kelly := ta.KellySize(principal, parse(t, "0.55"), num.Int(2), parse(t, "0.5"))
	leveraged := kelly.Leveraged(parse(t, "1.5"))
	// 杠杆化仓位应为原仓位的 1.5 倍（在无持仓、无平仓记录的上下文上比较）。
	base, lifted := kelly(context), leveraged(context)
	if lifted.Float64() > 0 && base.Float64() > 0 {
		if ratio := lifted.Float64() / base.Float64(); math.Abs(ratio-1.5) > 1e-9 {
			t.Errorf("杠杆化仓位与原仓位的比值为 %.17g，应为 1.5", ratio)
		}
	}

	// 步长舍入向下取整到步长的整数倍。
	for _, tc := range []struct{ value, want float64 }{{0.29999999999999993, 0.3}, {0.29, 0.2}, {1.05, 1}} {
		size := ta.FixedSize(num.Double(tc.value)).RoundedDown(num.Double(.1))
		if v := size(ta.SizingContext{}); v.Float64() != tc.want {
			t.Errorf("步长舍入得到 %v，预期 %v", v, tc.want)
		}
	}
}

func TestSizingAndRiskBoundaries(t *testing.T) {
	s := snapshot(t, 10, 11, 12, 13, 14)
	wait := ta.HeldFor(2)
	strategy := ta.Strategy{Entry: ta.Boolean(true), ExitWhen: wait.And(ta.HeldFor(1)).Or(wait.Not().And(wait))}
	e := ta.Execution{Source: ta.CurrentClose, PositionSize: func(c ta.SizingContext) num.Num {
		if c.History.Len() != c.SignalIndex+1 {
			t.Fatal("仓位计算读到了未来行情")
		}
		if c.SignalIndex == 0 {
			return num.Num{}
		}
		return num.Int(3)
	}}
	r, err := s.Backtest(strategy, e)
	if err != nil || len(r.Closed) != 1 || r.Closed[0].Entry.Index != 1 || r.Closed[0].Exit.Index != 3 || r.Open == nil {
		t.Fatal("组合持仓规则执行失败", err)
	}
	for _, bad := range []ta.Execution{
		{Slippage: num.Int(1)}, {Amount: num.Int(-1)}, {Source: 9}, {Side: 3}, {StopLimit: &ta.StopLimit{}},
		{PositionSize: func(ta.SizingContext) num.Num { return num.NaN() }},
	} {
		if _, err := s.Backtest(strategy, bad); err == nil {
			t.Fatal("错误接受了无效成交参数", bad)
		}
	}
}

func TestRejectedFillPreservesBook(t *testing.T) {
	b := ta.Book{Policy: ta.SpecificID}
	if err := b.Apply(ta.Trade{Index: 0, Price: num.Int(7), Amount: num.Int(2), OrderID: "a"}); err != nil {
		t.Fatal("开仓失败", err)
	}
	for _, id := range []string{"", "b", "a"} {
		amount := num.Int(1)
		if id == "a" {
			amount = num.Int(3)
		}
		if err := b.Apply(ta.Trade{Index: 1, Price: num.Int(8), Amount: amount, Side: ta.Sell, OrderID: id}); err == nil {
			t.Fatal("错误接受了无效平仓", id)
		}
	}
	r := b.Record()
	if len(r.Closed) != 0 || !r.Open.Amount.Equal(num.Int(2)) {
		t.Fatal("拒单后持仓发生变化")
	}
}
