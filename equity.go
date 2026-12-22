package ta

import (
	"sync"

	"github.com/biuware/ta4go/num"
)

type analysisWindow struct{ first, last int }

// EquitySettings 的零值逐根按市价估值，并包含期末未平仓批次。
type EquitySettings struct {
	RealizedOnly bool
	IgnoreOpen   bool
}

// EquityCurve 保存按原行情索引排列的净值、累计盈亏和逐根收益。
type EquityCurve struct {
	seeded                  bool
	First, Last             int
	CashFlow, CumulativePnL Indicator
	rates                   Indicator
	logs                    func() Indicator
}

// Returns 将同一根上的多笔收益按倍数相乘，对数收益则逐笔相加。
func (c EquityCurve) Returns(kind ReturnRepresentation) Indicator {
	switch kind {
	case LogarithmicReturn:
		return c.logs()
	case DecimalReturn:
		return c.rates
	default:
		return c.rates.series.Map(0, func(i int, _ Bar) num.Num { return kind.FromRate(c.rates.Value(i)) })
	}
}

// Equity 使用回测记录的实际首尾索引，末尾未参与回测的行情沿用最终净值。
func (s *Series) Equity(r Record, settings EquitySettings) EquityCurve {
	first, last := r.bounds(s)
	return s.EquityRange(r, settings, first, last)
}

// EquityRange 使用闭区间。跨越左边界的持仓在逐根估值时以首根收盘价为基准。
func (s *Series) EquityRange(r Record, settings EquitySettings, first, last int) EquityCurve {
	if r.window != nil {
		first = max(first, r.window.first)
	}
	first = max(0, first)
	last = max(first-1, min(last, s.Len()-1))
	zero, one := num.Int(0), num.Int(1)
	if s.Len() > 0 {
		zero = s.Bar(0).Close.FromFloat(0)
		one = s.Bar(0).Close.FromFloat(1)
	}
	c := EquityCurve{First: first, Last: last, CashFlow: s.Constant(one), CumulativePnL: s.Constant(zero), rates: s.Constant(one)}
	b := equityBuilder{curve: c, settings: settings, holding: r.holding, ordered: r.sequential(), through: first - 1}
	if last >= first {
		for _, p := range r.Closed {
			b.position(p, true)
		}
		if !settings.RealizedOnly && !settings.IgnoreOpen {
			for _, entry := range r.openLots() {
				b.position(Position{Entry: entry}, false)
			}
		}
		b.extend(s.Len() - 1)
	}
	c.seeded = b.seeded
	for i, v := range c.rates.values {
		if i < first || i == first && !b.seeded {
			c.rates.values[i] = num.NaN()
		} else {
			c.rates.values[i] = v.Sub(one)
		}
	}
	// 十进制对数需要高精度迭代，只在请求对数收益或尾部风险时计算。
	marks, seeded := b.marks, b.seeded
	c.logs = sync.OnceValue(func() Indicator {
		logs := s.Constant(zero)
		for i := range min(first, s.Len()) {
			logs.values[i] = num.NaN()
		}
		if first < s.Len() && !seeded {
			logs.values[first] = num.NaN()
		}
		for _, m := range marks {
			v := m.ratio.Log()
			if m.short {
				v = v.Negate()
			}
			logs.values[m.index] = logs.Value(m.index).Add(v)
		}
		return logs
	})
	return c
}

// CashFlowWindow 返回显式指定首尾的净值曲线，窗口外返回本金倍数一。
func (s *Series) CashFlowWindow(r Record, settings EquitySettings, first, last int) Indicator {
	c := s.EquityRange(r, settings, first, last)
	for i := c.Last + 1; i < s.Len(); i++ {
		c.CashFlow.values[i] = s.Bar(i).Close.FromFloat(1)
	}
	return c.CashFlow
}

type returnMark struct {
	index int
	ratio num.Num
	short bool
}

// 仅当各持仓按时间顺序且没有重叠时，允许延后填充平仓后的空仓区间。
func (r Record) sequential() bool {
	last := -1
	for _, p := range r.Closed {
		if p.Entry.Index < last || p.Exit.Index <= p.Entry.Index {
			return false
		}
		last = p.Exit.Index
	}
	lots := r.openLots()
	return len(lots) == 0 || len(lots) == 1 && lots[0].Index >= last
}

type equityBuilder struct {
	marks    []returnMark
	ordered  bool
	through  int
	curve    EquityCurve
	settings EquitySettings
	holding  HoldingCost
	seeded   bool
}

func (b *equityBuilder) extend(to int) {
	if !b.ordered || b.through >= to {
		return
	}
	if b.through >= b.curve.First {
		for i := b.through + 1; i <= to; i++ {
			b.curve.CashFlow.values[i] = b.curve.CashFlow.Value(b.through)
			b.curve.CumulativePnL.values[i] = b.curve.CumulativePnL.Value(b.through)
		}
	}
	b.through = to
}

func (b *equityBuilder) position(p Position, closed bool) {
	c := b.curve
	entry := p.Entry
	exited := closed && p.Exit.Index <= c.Last
	if entry.Index > c.Last || !exited && (b.settings.RealizedOnly || b.settings.IgnoreOpen) {
		return
	}
	end := c.Last
	if exited {
		end = p.Exit.Index
	}
	if end < c.First {
		return
	}
	s := c.CashFlow.series
	start := max(c.First, entry.Index)
	b.extend(end)
	long := entry.Side == Buy
	// 净值耗尽后不再复投，独立的金额盈亏和逐根收益仍需计算。
	invest := (num.Num{}).Less(c.CashFlow.Value(start))
	holding := func(i int) num.Num {
		if exited && i == end {
			return p.HoldingCost
		}
		if b.holding == nil {
			return num.Num{}
		}
		return b.holding(entry, Trade{Index: i, Side: Sell - entry.Side, Amount: entry.Amount, Price: s.Bar(i).Close})
	}
	adjust := func(price, cost num.Num) num.Num {
		if entry.Amount.IsZero() {
			return price
		}
		unit := cost.Div(entry.Amount)
		if long {
			return price.Sub(unit)
		}
		return price.Add(unit)
	}
	basis, amountBasis, entryFee, initialCost := entry.NetPrice(), entry.Value(), entry.Cost, num.Num{}
	if !b.settings.RealizedOnly && entry.Index < c.First {
		price := s.Bar(c.First).Close
		initialCost = holding(c.First)
		basis, amountBasis, entryFee = adjust(price, initialCost), price.Mul(entry.Amount), num.Num{}
	}
	previous := basis
	firstMark := min(start+1, end)
	if b.settings.RealizedOnly {
		firstMark = end
	}
	for i := firstMark; i <= end; i++ {
		cost := holding(i)
		price, amount, fee := s.Bar(i).Close, entry.Amount, num.Num{}
		net := price
		if exited && i == end {
			price, amount, fee, net = p.Exit.Price, p.Exit.Amount, p.Exit.Cost, p.Exit.NetPrice()
		}
		net = adjust(net, cost)
		change := price.Mul(amount).Sub(amountBasis)
		if !long {
			change = change.Negate()
		}
		profit := change.Sub(entryFee.Add(fee).Add(cost.Sub(initialCost)))
		ratio := net.Div(previous)
		b.marks = append(b.marks, returnMark{i, ratio, !long})
		rate := ratio.Sub(num.Int(1))
		if !long {
			rate = rate.Negate()
		}
		c.rates.values[i] = c.rates.Value(i).Mul(rate.Add(num.Int(1)))

		b.seeded = b.seeded || i == c.First
		previous = net
		until := i
		if i == end && !b.ordered {
			until = s.Len() - 1
		}
		for j := i; j <= until; j++ {
			c.CumulativePnL.values[j] = c.CumulativePnL.Value(j).Add(profit)
		}
		if invest {
			factor := net.Div(basis)
			if !long {
				factor = num.Int(2).Sub(factor)
			}
			// 同根开平仓时净值在下一根生效，金额盈亏仍记在平仓当根。
			from := i
			if i == entry.Index && i < c.Last {
				from++
			}
			for j := from; j <= until; j++ {
				c.CashFlow.values[j] = c.CashFlow.Value(j).Mul(factor)
			}
		}
	}
}
