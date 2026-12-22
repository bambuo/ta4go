package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 绩效指标按自洽性质验证：胜负率互补、尾部风险有序、持续时间分位数
// 单调、佣金影响非负、R 倍数与止损风险的关系。
func criteriaPropertySeries(t *testing.T) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, 12)
	prices := []float64{100, 101, 102, 101, 103, 104, 103, 105, 106, 105, 107, 108}
	for i := range bars {
		price := num.Double(prices[i])
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(1000)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func TestCriteriaProperties(t *testing.T) {
	s := criteriaPropertySeries(t)
	for _, kind := range []ta.ReturnRepresentation{ta.MultiplicativeReturn, ta.DecimalReturn, ta.PercentageReturn, ta.LogarithmicReturn} {
		r := criteriaRecord(t, s, ta.Buy, 0)
		c := s.Equity(r, ta.EquitySettings{})
		tail := c.TailRisk(.9, kind)
		m := s.PositionMetrics(r, kind)

		if math.IsNaN(tail.ValueAtRisk.Float64()) || math.IsNaN(tail.ExpectedShortfall.Float64()) {
			t.Fatalf("%v 的尾部风险应为有限值", kind)
		}
		// 胜率按表示方式编码，解码回比率域后与败率互补。
		win, loss := kind.Rate(m.WinRate).Float64(), kind.Rate(m.LossRate).Float64()
		if math.Abs(win+loss-1) > 1e-12 {
			t.Errorf("%v 的胜率 %.17g 与败率 %.17g 之和应为 1", kind, win, loss)
		}
		if tail.ExpectedShortfall.Float64() < tail.ValueAtRisk.Float64() {
			t.Errorf("%v 的期望损失 %.17g 不应小于在险价值 %.17g", kind,
				tail.ExpectedShortfall.Float64(), tail.ValueAtRisk.Float64())
		}
		if m.Commissions.Float64() < 0 || m.TotalFees.Float64() < 0 {
			t.Errorf("%v 的佣金与费用不应为负", kind)
		}
		if m.CommissionImpact.Float64() < 0 {
			t.Errorf("%v 的佣金影响不应为负", kind)
		}
		d := m.Duration
		ordered := []num.Num{d.Min, d.Median, d.P95, d.P99, d.Max}
		for i := 1; i < len(ordered); i++ {
			if ordered[i-1].Float64() > ordered[i].Float64() {
				t.Errorf("%v 的持仓时长分位数未按大小有序", kind)
				break
			}
		}
		if m.ConsecutiveWins < 0 || m.ConsecutiveLosses < 0 {
			t.Errorf("%v 的连续胜负场数不应为负", kind)
		}
		if !math.IsNaN(m.SQN.Float64()) && m.SQN.Float64() < -100 {
			t.Errorf("%v 的系统质量数 %.17g 异常", kind, m.SQN.Float64())
		}
	}
}

func TestCriteriaLinearTransactionCost(t *testing.T) {
	s := criteriaPropertySeries(t)
	r := criteriaRecord(t, s, ta.Buy, 0)
	cost := r.LinearTransactionCost(num.Int(1000), parse(t, ".002"), parse(t, ".05"))
	if cost.Float64() < 0 {
		t.Errorf("线性交易成本 %.17g 不应为负", cost.Float64())
	}
	zeroCost := r.LinearTransactionCost(num.Int(1000), parse(t, "0"), parse(t, "0"))
	if !zeroCost.Equal(num.Int(0)) {
		t.Errorf("零费率的交易成本 %s 应为零", zeroCost.String())
	}
}

func TestCriteriaRMultiple(t *testing.T) {
	s := criteriaPropertySeries(t)
	r := criteriaRecord(t, s, ta.Buy, 0)
	fixedRisk := ta.StopLossRisk(parse(t, "3.5"))
	total := num.Int(0)
	for _, position := range r.Closed {
		risk := fixedRisk(position)
		if !risk.IsZero() {
			total = total.Add(position.Profit().Div(risk))
		}
	}
	rMultiple := r.RMultiple(fixedRisk)
	if math.Abs(rMultiple.Float64()-total.Float64()) > 1e-9*math.Max(1, math.Abs(total.Float64())) {
		t.Errorf("R 倍数 %.17g 应等于各笔利润除以风险之和 %.17g", rMultiple.Float64(), total.Float64())
	}
}
