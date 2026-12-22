package ta_test

import (
	"math"
	"strconv"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// referenceRows 读取 reference 输入行情表（首行为表头）。
func referenceRows(t *testing.T) [][]string {
	t.Helper()
	_, rows := reference(t, "reference", 41)
	return rows
}

// 辅助指标按代数恒等式验证：差值、比率、组合运算、一元运算、预热包装、
// 交叉判定与数值表达式在十进制与双精度模式下都满足定义。
func TestHelperIndicatorIdentities(t *testing.T) {
	_, sourceRows := reference(t, "reference", 41)
	for _, double := range []bool{false, true} {
		mode := "decimal"
		if double {
			mode = "double"
		}
		s := compatSeries(t, double, sourceRows)
		value := func(text string) num.Num {
			if double {
				parsed, _ := strconv.ParseFloat(text, 64)
				return num.Double(parsed)
			}
			return parse(t, text)
		}
		closePrice, sma := s.Close(), s.Close().SMA(3)
		c := closePrice

		difference := ta.ClosePriceDifferenceIndicator(s)
		if difference.UnstableBars() != 1 {
			t.Fatalf("%s 差值指标预热为 %d，应为 1", mode, difference.UnstableBars())
		}
		for i := 1; i < s.Len(); i++ {
			want := c.Value(i).Sub(c.Value(i - 1))
			if got := difference.Value(i); !got.Equal(want) && !(got.IsNaN() && want.IsNaN()) {
				t.Fatalf("%s 第 %d 根的收盘价差值应为 %s", mode, i, want.String())
			}
		}

		ratio := ta.ClosePriceRatioIndicator(s)
		if ratio.UnstableBars() != 1 {
			t.Fatalf("%s 比率指标预热为 %d，应为 1", mode, ratio.UnstableBars())
		}
		for i := 1; i < s.Len(); i++ {
			want := c.Value(i).Div(c.Value(i - 1))
			if got := ratio.Value(i); !got.Equal(want) && !(got.IsNaN() && want.IsNaN()) {
				t.Fatalf("%s 第 %d 根的收盘价比率不符", mode, i)
			}
		}

		plus := mustCombineIndicator(t, closePrice, sma, num.Num.Add)
		divide := mustCombineIndicator(t, sma, closePrice, num.Num.Div)
		for i := 3; i < s.Len(); i++ {
			if !plus.Value(i).Equal(c.Value(i).Add(sma.Value(i))) {
				t.Fatalf("%s 第 %d 根的加法组合不符", mode, i)
			}
			if !divide.Value(i).Equal(sma.Value(i).Div(c.Value(i))) {
				t.Fatalf("%s 第 %d 根的除法组合不符", mode, i)
			}
		}

		fixed := ta.NewFixedNumIndicator(s, value("1.0"), value("2.5"))
		if !fixed.Value(0).Equal(value("1.0")) || !fixed.Value(1).Equal(value("2.5")) {
			t.Fatalf("%s 固定数值指标取值不符", mode)
		}

		abs := mustUnaryOp(t, ta.UnaryOperationAbs, closePrice).Indicator
		sqrt := mustUnaryOp(t, ta.UnaryOperationSqrt, sma).Indicator
		logarithm := mustUnaryOp(t, ta.UnaryOperationLog, closePrice).Indicator
		power := mustUnaryPow(t, closePrice, value("2.5")).Indicator
		for i := range s.Len() {
			if !abs.Value(i).Equal(c.Value(i).Abs()) {
				t.Fatalf("%s 第 %d 根的绝对值不符", mode, i)
			}
			if !sqrt.Value(i).IsNaN() && math.Abs(sqrt.Value(i).Float64()-math.Sqrt(sma.Value(i).Float64())) > 1e-9*math.Max(1, math.Abs(sqrt.Value(i).Float64())) {
				t.Fatalf("%s 第 %d 根的平方根不符", mode, i)
			}
			if !logarithm.Value(i).IsNaN() && math.Abs(logarithm.Value(i).Float64()-math.Log(c.Value(i).Float64())) > 1e-9*math.Max(1, math.Abs(logarithm.Value(i).Float64())) {
				t.Fatalf("%s 第 %d 根的对数不符", mode, i)
			}
			wantPow := math.Pow(c.Value(i).Float64(), 2.5)
			if !power.Value(i).IsNaN() && math.Abs(power.Value(i).Float64()-wantPow) > 1e-9*math.Max(1, math.Abs(wantPow)) {
				t.Fatalf("%s 第 %d 根的幂运算不符", mode, i)
			}
		}

		unstable := ta.UnstableIndicator(closePrice, 3)
		if unstable.UnstableBars() != 3 {
			t.Fatalf("%s 预热包装的预热为 %d，应为 3", mode, unstable.UnstableBars())
		}
		for i := 0; i < 3; i++ {
			if !unstable.Value(i).IsNaN() {
				t.Fatalf("%s 预热包装第 %d 根应为 NaN", mode, i)
			}
		}
		if !unstable.Value(10).Equal(c.Value(10)) {
			t.Fatalf("%s 预热包装在预热后应透传原值", mode)
		}

		numeric := ta.NumericClosePrice(s).Plus(sma).Abs().Indicator
		for i := range s.Len() {
			want := c.Value(i).Add(sma.Value(i)).Abs()
			if !numeric.Value(i).Equal(want) {
				t.Fatalf("%s 第 %d 根的数值表达式不符", mode, i)
			}
		}

		cross := ta.CrossIndicator(closePrice, sma)
		if cross.UnstableBars() != sma.UnstableBars()+1 {
			t.Fatalf("%s 交叉指标的预热为 %d", mode, cross.UnstableBars())
		}
		reverse := ta.CrossIndicator(sma, closePrice)
		for i := 2; i < s.Len(); i++ {
			// 交叉与反向交叉通常互斥。
			if cross.Value(i) && reverse.Value(i) && !c.Value(i).Equal(sma.Value(i)) {
				t.Fatalf("%s 第 %d 根同时出现双向交叉", mode, i)
			}
		}

		dateTime := ta.NewDateTimeIndicator(s)
		for i := range s.Len() {
			bar := s.Bar(i)
			if !dateTime.Value(i).Equal(bar.End.Add(-bar.Period)) {
				t.Fatalf("%s 第 %d 根的日期时间指标应为 K 线起始时间 %s，实际 %s",
					mode, i, bar.End.Add(-bar.Period), dateTime.Value(i))
			}
		}
		tradeCount := ta.NewTradeCountIndicator(s)
		for i := range s.Len() {
			if tradeCount.Value(i) < 0 {
				t.Fatalf("%s 第 %d 根的成交笔数为负", mode, i)
			}
		}

		booleans := map[string]ta.Values[bool]{
			"boolean-gt":       ta.BooleanTransformIndicator(closePrice, func(v num.Num) bool { return value("50").Less(v) }),
			"boolean-positive": ta.BooleanTransformIndicator(closePrice, func(v num.Num) bool { return value("0").Less(v) }),
		}
		for name, boolean := range booleans {
			for i := range s.Len() {
				_ = boolean.Value(i)
			}
			_ = name
		}
	}
}
