package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 收益率指标与表示方式按代数恒等式验证。
func TestReturnIdentities(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	c := s.Close()
	last := s.Len() - 1
	zero := c.Value(0).FromFloat(0)

	if !c.PercentageChange().Value(0).IsNaN() {
		t.Error("首根的百分比变化应为 NaN")
	}
	previous, current := c.Value(last-1), c.Value(last)
	expected := current.Sub(previous).Div(previous).Mul(previous.FromFloat(100))
	if !c.PercentageChange().Value(last).Equal(expected) {
		t.Errorf("百分比变化 %s 应为 (现价-前价)/前价×100（%s）",
			c.PercentageChange().Value(last).String(), expected.String())
	}

	// 对数收益率与复利表示的相互转换。
	logReturn := c.ChangeWith(c, zero, ta.LogarithmicReturn).Value(last)
	rate := ta.LogarithmicReturn.Rate(logReturn)
	back := ta.LogarithmicReturn.FromRate(rate)
	if math.Abs(back.Float64()-logReturn.Float64()) > 1e-12*math.Max(math.Abs(logReturn.Float64()), 1e-12) {
		t.Errorf("FromRate(Rate(x)) = %s 应还原 %s", back.String(), logReturn.String())
	}
	decimalReturn := c.ChangeWith(c, zero, ta.DecimalReturn).Value(last)
	multiplicative := decimalReturn.Add(decimalReturn.FromFloat(1))
	if math.Abs(c.ChangeWith(c, zero, ta.MultiplicativeReturn).Value(last).Float64()-multiplicative.Float64()) > 1e-12 {
		t.Error("乘数收益应等于十进制收益加一")
	}
	if !ta.DecimalReturn.FromTotal(num.Int(1)).Equal(num.Int(0)) {
		t.Error("总量为一时十进制收益应为零")
	}
}

func TestRepresentationConversions(t *testing.T) {
	representations := []ta.ReturnRepresentation{
		ta.PercentageReturn, ta.MultiplicativeReturn, ta.LogarithmicReturn, ta.DecimalReturn,
	}
	for _, kind := range representations {
		// Rate(FromRate(x)) ≈ x：往返转换在浮点容差内保持不变。
		round := kind.Rate(kind.FromRate(num.Double(.04))).Float64()
		if math.Abs(round-.04) > 1e-12 {
			t.Errorf("%v 的 Rate(FromRate(x)) = %.17g 不能还原 0.04", kind, round)
		}
		roundTotal := kind.Total(kind.FromTotal(num.Double(1.04))).Float64()
		if math.Abs(roundTotal-1.04) > 1e-12 {
			t.Errorf("%v 的 Total(FromTotal(x)) = %.17g 不能还原 1.04", kind, roundTotal)
		}
	}
	logarithmic := ta.LogarithmicReturn
	x := num.Double(.04)
	if !logarithmic.FromLog(x).Equal(x) {
		t.Errorf("对数表示的 FromLog(x) 应等于 x")
	}
	if !logarithmic.Total(logarithmic.FromTotal(num.Double(1.1))).Equal(num.Double(1.1)) {
		t.Errorf("对数表示的 Total(FromTotal(x)) 应等于 x")
	}
	decimal := ta.DecimalReturn
	if math.Abs(decimal.FromTotal(num.Double(1.1)).Float64()-.1) > 1e-12 {
		t.Error("十进制表示下总量 1.1 的收益率应为 0.1")
	}
	percentage := ta.PercentageReturn
	if !percentage.FromRate(num.Double(.04)).Equal(num.Double(4)) {
		t.Error("百分比表示下 4% 利率应为 4")
	}
}
