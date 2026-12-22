package ta_test

import (
	"math"
	"sync"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 权益曲线按表示转换恒等式、回撤非负与窗口边界验证。
func TestEquityReturnsRepresentationIdentities(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	for _, side := range []ta.Side{ta.Buy, ta.Sell} {
		for _, settings := range []ta.EquitySettings{
			{RealizedOnly: false, IgnoreOpen: false},
			{RealizedOnly: true, IgnoreOpen: false},
			{RealizedOnly: false, IgnoreOpen: true},
		} {
			c := s.Equity(criteriaRecord(t, s, side, 0), settings)
			if c.First != 2 || c.Last != s.Len()-3 {
				t.Fatalf("权益窗口为 [%d,%d]，应为 [2,%d]", c.First, c.Last, s.Len()-3)
			}
			multiplicative := c.Returns(ta.MultiplicativeReturn)
			decimal := c.Returns(ta.DecimalReturn)
			percentage := c.Returns(ta.PercentageReturn)
			for i := c.First; i <= c.Last; i++ {
				m, d, p := multiplicative.Value(i), decimal.Value(i), percentage.Value(i)
				if math.IsNaN(m.Float64()) {
					continue
				}
				if math.Abs(d.Float64()-(m.Float64()-1)) > 1e-9*math.Max(1, math.Abs(m.Float64())) {
					t.Fatalf("第 %d 根的十进制收益 %.17g 应为乘数收益减一（%.17g）", i, d.Float64(), m.Float64()-1)
				}
				if math.Abs(p.Float64()-d.Float64()*100) > 1e-6*math.Max(1, math.Abs(p.Float64())) {
					t.Fatalf("第 %d 根的百分比收益 %.17g 应为十进制收益乘以 100", i, p.Float64())
				}
			}
			draw := c.MaximumDrawdown()
			if draw.Amount.Float64() < 0 || draw.Length < 0 {
				t.Fatalf("最大回撤金额 %s 或长度 %d 为负", draw.Amount.String(), draw.Length)
			}
			if c.MaximumAbsoluteDrawdown().Amount.Float64() < 0 {
				t.Errorf("最大绝对回撤 %.17g 不应为负", c.MaximumAbsoluteDrawdown().Amount.Float64())
			}
			if od := c.ReturnOverMaxDrawdown(ta.DecimalReturn); math.IsInf(od.Float64(), 0) {
				t.Errorf("收益回撤比不应为无穷大")
			}
			for i := c.First; i <= c.Last; i++ {
				if math.IsInf(c.CashFlow.Value(i).Float64(), 0) || math.IsInf(c.CumulativePnL.Value(i).Float64(), 0) {
					t.Fatalf("第 %d 根的现金流入或累计盈亏为无穷大", i)
				}
			}
		}
	}
}

func TestEquityRangeAndCashFlowWindow(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	book := ta.Book{Holding: ta.LinearBorrowing(parse(t, ".0003"), ta.ShortOnly)}
	fee := ta.LinearFee(parse(t, ".001"))
	side := ta.Buy
	for _, i := range []int{0, 0, 1, 5, 6, 6, 8, 13, 14} {
		price := s.Bar(i).Close
		if err := book.Apply(ta.Trade{Index: i, Side: side, Amount: num.Int(2), Price: price, Cost: fee(price, num.Int(2))}); err != nil {
			t.Fatal("成交失败", err)
		}
		side = ta.Sell - side
	}
	end := 20
	c := s.EquityRange(book.Record(), ta.EquitySettings{}, 0, end)
	sub := s.CashFlowWindow(book.Record(), ta.EquitySettings{}, 3, end)
	if c.Last != end {
		t.Fatalf("权益窗口末端为 %d，应为 %d", c.Last, end)
	}
	for i := c.First; i <= c.Last; i++ {
		for name, value := range map[string]num.Num{
			"现金流入": c.CashFlow.Value(i), "累计盈亏": c.CumulativePnL.Value(i),
			"对数收益": c.Returns(ta.LogarithmicReturn).Value(i), "十进制收益": c.Returns(ta.DecimalReturn).Value(i),
		} {
			if math.IsInf(value.Float64(), 0) {
				t.Fatalf("第 %d 根的%s为无穷大", i, name)
			}
		}
	}
	for i := c.First; i <= end; i++ {
		if math.IsInf(sub.Value(i).Float64(), 0) {
			t.Fatalf("子窗口第 %d 根为无穷大", i)
		}
	}
	for i := end + 1; i < s.Len(); i++ {
		if !sub.Value(i).Equal(num.Int(1)) {
			t.Fatalf("子窗口在截止索引之后第 %d 根为 %s，应为 1", i, sub.Value(i).String())
		}
	}
}

func TestEquityMatchingPolicies(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	for name, policy := range map[string]ta.MatchPolicy{
		"FIFO": ta.FIFO, "LIFO": ta.LIFO, "AVG_COST": ta.AverageCost, "SPECIFIC_ID": ta.SpecificID,
	} {
		r := matchedLots(t, policy)
		c := s.Equity(r, ta.EquitySettings{})
		metrics := s.PositionMetrics(r, ta.DecimalReturn)
		if len(r.Closed) == 0 {
			t.Fatalf("%s 策略应产生平仓记录", name)
		}
		if metrics.Commissions.Float64() < 0 || metrics.TotalFees.Float64() < 0 || metrics.OpenCostBasis.Float64() < 0 {
			t.Fatalf("%s 的费用或成本基础为负", name)
		}
		if c.First > c.Last {
			t.Fatalf("%s 的权益区间为空", name)
		}
		for i := c.First; i <= c.Last; i++ {
			for _, value := range []num.Num{c.CashFlow.Value(i), c.CumulativePnL.Value(i),
				c.Returns(ta.DecimalReturn).Value(i), c.Returns(ta.LogarithmicReturn).Value(i)} {
				if math.IsInf(value.Float64(), 0) {
					t.Fatalf("%s 第 %d 根权益值为无穷大", name, i)
				}
			}
		}
	}
}

func TestEquityEmpty(t *testing.T) {
	s, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal("创建空行情失败", err)
	}
	c := s.Equity(ta.Record{}, ta.EquitySettings{})
	if c.First != 0 || c.Last != -1 || !c.MaximumDrawdown().Amount.IsZero() || !c.MaximumAbsoluteDrawdown().Amount.IsZero() {
		t.Fatal("空行情不应有回撤")
	}
	tail := c.TailRisk(.9, ta.MultiplicativeReturn)
	if !tail.ExpectedShortfall.Equal(num.Int(1)) || !tail.ValueAtRisk.Equal(num.Int(1)) || !c.ReturnOverMaxDrawdown(ta.MultiplicativeReturn).Equal(num.Int(1)) {
		t.Fatal("空行情收益倍数应为一")
	}
	if !c.OmegaRatio(num.Int(0), ta.DecimalReturn).IsZero() {
		t.Fatal("空行情的欧米伽比率应为零")
	}
	if !s.PositionMetrics(ta.Record{}, ta.DecimalReturn).WinRate.IsNaN() {
		t.Fatal("无持仓时胜率应为未定义")
	}
}

func TestConcurrentEquityReturns(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	c := s.Equity(criteriaRecord(t, s, ta.Buy, 0), ta.EquitySettings{})
	want := c.Returns(ta.LogarithmicReturn).Value(4)
	var group sync.WaitGroup
	for range 12 {
		group.Go(func() {
			v := c.Returns(ta.LogarithmicReturn).Value(4)
			if !v.Equal(want) {
				t.Errorf("并发读取收益得到 %v，期望 %v", v, want)
			}
		})
	}
	group.Wait()
}

var _ = time.Second
