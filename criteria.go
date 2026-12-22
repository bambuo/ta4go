package ta

import (
	"math"
	"slices"
	"time"

	"github.com/biuware/ta4go/num"
)

// TailRisk 保留收益符号，亏损为负。
type TailRisk struct{ ValueAtRisk, ExpectedShortfall num.Num }

// TailRisk 在对数收益上取左尾，含回测结束后填充的零收益。
func (c EquityCurve) TailRisk(confidence float64, kind ReturnRepresentation) TailRisk {
	if !(confidence >= 0 && confidence < 1) {
		panic("置信水平必须在 [0,1) 内")
	}
	start := c.First
	if !c.seeded {
		start++
	}
	if start >= len(c.rates.values) {
		neutral := kind.FromRate(num.Int(0))
		return TailRisk{neutral, neutral}
	}
	rates := slices.Clone(c.logs().values[start:])
	for _, rate := range rates {
		if rate.IsNaN() {
			return TailRisk{num.NaN(), num.NaN()}
		}
	}
	slices.SortFunc(rates, compareNumbers)
	count := len(rates) - int(float64(len(rates))*confidence)
	var sum num.Num
	for _, v := range rates[:count] {
		sum = sum.Add(v)
	}
	avg := sum.Div(num.Int(int64(count)))
	return TailRisk{kind.FromLog(rates[count-1].Min(num.Int(0))), kind.FromLog(avg.Min(num.Int(0)))}
}

func (c EquityCurve) OmegaRatio(threshold num.Num, kind ReturnRepresentation) num.Num {
	if threshold.IsNaN() {
		panic("欧米伽比率阈值无效")
	}
	var up, down, zero num.Num
	for i := c.First; i <= c.Last; i++ {
		excess := c.rates.Value(i).Sub(threshold)
		if zero.Less(excess) {
			up = up.Add(excess)
		} else if excess.Less(zero) {
			down = down.Sub(excess)
		}
	}
	if down.IsZero() && up.IsZero() {
		return zero
	}
	return kind.FromRate(up.Div(down))
}

// DistributionStats 按向上取整的秩选取分位数。
type DistributionStats struct{ Median, P95, P99, Mean, Min, Max num.Num }

// DurationStats 以秒为单位统计持仓时长。
type DurationStats = DistributionStats

func summarizeValues(values []num.Num) DistributionStats {
	if len(values) == 0 {
		return DistributionStats{}
	}
	var sum num.Num
	for _, v := range values {
		sum = sum.Add(v)
	}
	slices.SortFunc(values, compareNumbers)
	n := len(values)
	percentile := func(level float64) num.Num { return values[int(math.Ceil(float64(n)*level))-1] }
	return DistributionStats{percentile(.5), percentile(.95), percentile(.99), sum.Div(num.Int(int64(n))), values[0], values[n-1]}
}

// PositionMetrics 的比率使用所选收益表示，费用与浮盈保留原币种。
type PositionMetrics struct {
	TotalFees                                                      num.Num
	InPosition, WinRate, LossRate                                  num.Num
	ConsecutiveWins, ConsecutiveLosses                             int
	Commissions, CommissionImpact, OpenCostBasis, UnrealizedProfit num.Num
	SQN, AverageReturnPerBar                                       num.Num
	Duration                                                       DurationStats
}

func (r Record) bounds(s *Series) (int, int) {
	if r.window != nil {
		return r.window.first, min(s.Len()-1, r.window.last)
	}
	return 0, s.Len() - 1
}

func (r Record) openLots() []Trade {
	if len(r.Lots) == 0 && r.Open != nil {
		return []Trade{*r.Open}
	}
	return r.Lots
}

// PositionMetrics 按实际时间计算持仓占比，持仓时长按索引差乘首根周期计算。
func (s *Series) PositionMetrics(r Record, kind ReturnRepresentation) PositionMetrics {
	prototype := num.Int(0)
	if s.Len() > 0 {
		prototype = s.Bar(0).Close
	}
	zero := prototype.FromFloat(0)
	m := PositionMetrics{
		TotalFees: zero, InPosition: zero, WinRate: zero, LossRate: zero, Commissions: zero,
		CommissionImpact: zero, OpenCostBasis: zero, UnrealizedProfit: zero, SQN: zero, AverageReturnPerBar: zero,
	}
	first, last := r.bounds(s)
	var length []num.Num
	var invested time.Duration
	var wins, losses int
	stats := r.Performance()
	count := elliottMonteCarloNumOfInt(prototype, int64(stats.Positions))
	m.WinRate = kind.FromRate(elliottMonteCarloNumOfInt(prototype, int64(stats.Wins)).Div(count))
	m.LossRate = kind.FromRate(elliottMonteCarloNumOfInt(prototype, int64(stats.Losses)).Div(count))
	one := prototype.FromFloat(1)
	m.AverageReturnPerBar = kind.FromTotal(one)
	if last < first {
		return m
	}
	duration := func(a, b int) time.Duration { return s.Bar(b).End.Sub(s.Bar(a).End.Add(-s.Bar(a).Period)) }
	mean := stats.Net.Total.Div(count)
	var variance num.Num
	for _, p := range r.Closed {
		if p.Exit.Index > last || p.Exit.Index < first {
			continue
		}
		m.Commissions = m.Commissions.Add(p.Entry.Cost.Add(p.Exit.Cost))
		invested += duration(max(first, p.Entry.Index), p.Exit.Index)
		length = append(length, elliottMonteCarloNumOfInt(prototype, int64(p.Exit.Index-p.Entry.Index)*int64(s.Bar(0).Period/time.Second)))
		value := p.Profit()
		variance = variance.Add(value.Sub(mean).PowInt(2))
		switch {
		case num.Int(0).Less(value):
			wins++
			losses = 0
		case value.Less(num.Int(0)):
			losses++
			wins = 0
		default:
			wins, losses = 0, 0
		}
		m.ConsecutiveWins = max(m.ConsecutiveWins, wins)
		m.ConsecutiveLosses = max(m.ConsecutiveLosses, losses)
	}
	m.Duration = summarizeValues(length)
	if stats.Positions > 0 {
		if total := duration(first, last); total != 0 {
			m.InPosition = kind.FromRate(elliottMonteCarloNumOfInt(prototype, int64(invested)).Div(elliottMonteCarloNumOfInt(prototype, int64(total))))
		}
		m.SQN = (CriterionStats{Count: stats.Positions, Average: mean, StandardDeviation: variance.Div(count).Sqrt()}).SQN(0)
		if stats.Bars > 0 {
			total := kind.Total(kind.FromTotal(r.NetReturn()))
			m.AverageReturnPerBar = kind.FromTotal(total.Pow(one.Div(elliottMonteCarloNumOfInt(prototype, int64(stats.Bars)))))
		}
	}
	for _, entry := range r.openLots() {
		if entry.Index > last {
			continue
		}
		m.Commissions = m.Commissions.Add(entry.Cost)
		m.OpenCostBasis = m.OpenCostBasis.Add(entry.Value().Add(entry.Cost))
		p := Position{Entry: entry, Exit: Trade{Index: last, Side: Sell - entry.Side, Amount: entry.Amount, Price: s.Bar(last).Close}}
		if r.holding != nil {
			p.HoldingCost = r.holding(entry, p.Exit)
		}
		m.UnrealizedProfit = m.UnrealizedProfit.Add(p.Profit())
	}
	m.TotalFees = m.Commissions
	if r.window == nil && r.hasRecordedFees {
		m.TotalFees = r.recordedFees
	}
	if gross := stats.Gross.Total.Abs(); !gross.IsZero() {
		m.CommissionImpact = kind.FromRate(m.Commissions.Abs().Div(gross))
	}
	return m
}

// LinearTransactionCost 用扣费后的资金滚动模拟后续交易。
func (r Record) LinearTransactionCost(capital, rate, fixed num.Num) num.Num {
	fee := func() num.Num { return rate.Mul(capital).Add(fixed) }
	var total num.Num
	for _, p := range r.Closed {
		entry := fee()
		capital = capital.Sub(entry).Mul(p.GrossReturn())
		exit := fee()
		total = total.Add(entry.Add(exit))
		capital = capital.Sub(exit)
	}
	for range r.openLots() {
		total = total.Add(fee())
	}
	return total
}

// PositionRisk 返回一笔持仓的初始风险金额。
type PositionRisk func(Position) num.Num

// StopPriceRisk 允许按持仓信息自定义止损价。
func StopPriceRisk(price func(Position) num.Num) PositionRisk {
	if price == nil {
		panic("必须提供止损价模型")
	}
	return func(p Position) num.Num {
		entry := p.Entry.NetPrice()
		if entry.IsNaN() || p.Entry.Amount.IsNaN() || p.Entry.Amount.IsZero() {
			return num.Int(0)
		}
		stop := price(p)
		if stop.IsNaN() {
			return num.Int(0)
		}
		return entry.Sub(stop).Abs().Mul(p.Entry.Amount.Abs())
	}
}

// StopLossRisk 用净开仓价计算风险金额，百分数 3.5 表示 3.5%。
func StopLossRisk(percent num.Num) PositionRisk {
	if !num.Int(0).Less(percent) {
		panic("止损百分比必须为正数")
	}
	return StopPriceRisk(func(p Position) num.Num {
		return (Stop{Percent: true}).target(p.Entry.NetPrice(), percent, p.Entry.Side == Sell)
	})
}

// RMultiple 返回持仓净盈亏与风险的比值，第二个返回值表示是否计入平均值。
func (p Position) RMultiple(model PositionRisk) (num.Num, bool) {
	if model == nil {
		panic("必须提供风险模型")
	}
	risk := model(p)
	if risk.IsZero() || risk.Less(num.Int(0)) {
		return p.Entry.Price.FromFloat(0), false
	}
	return p.Profit().Div(risk), true
}

func (r Record) RMultiple(model PositionRisk) num.Num {
	if model == nil {
		panic("必须提供风险模型")
	}
	sum := r.numericPrototype().FromFloat(0)
	var count int64
	for _, p := range r.Closed {
		if v, ok := p.RMultiple(model); ok {
			sum = sum.Add(v)
			count++
		}
	}
	if count == 0 {
		return sum
	}
	return sum.Div(num.Int(count))
}
