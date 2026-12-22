package ta

import (
	"math"
	"math/big"
	"sync"
	"time"

	"github.com/biuware/ta4go/num"
)

// FundingCostModel 按索引对齐资金费率和标记价格，仅使用两个快照共有的区间。
type FundingCostModel struct {
	rates, marks Indicator
}

func NewFundingCost(rates Indicator, mark ...Indicator) FundingCostModel {
	if rates.series == nil || len(mark) > 1 {
		panic("资金费率或标记价格配置无效")
	}
	var marks Indicator
	if len(mark) == 0 {
		marks = rates.series.Close()
	} else {
		marks = mark[0]
	}
	if marks.series == nil {
		panic("标记价格缺少行情")
	}
	if rates.series.Len() > 0 && marks.series.Len() > 0 && rates.series.Bar(0).Close.IsDouble() != marks.series.Bar(0).Close.IsDouble() {
		panic("资金费率与标记价格的数值类型不兼容")
	}
	return FundingCostModel{rates, marks}
}

// FixedFundingRate 以 Unix 纪元为结算锚点，统计每个左开右闭时间区间内的结算次数。
// 有行情缺口时按下一根 K 线的收盘价结算缺口内的全部费用。
func (s *Series) FixedFundingRate(rate num.Num, interval time.Duration) FundingCostModel {
	if interval <= 0 || !finiteScore(rate) {
		panic("资金费率必须有限且结算间隔必须为正")
	}
	// 用向下取整的整数除法处理纪元之前的时间，也避免 UnixNano 超出表示范围。
	period := big.NewInt(int64(interval))
	second := big.NewInt(int64(time.Second))
	number := func(t time.Time) *big.Int {
		n := big.NewInt(t.Unix())
		n.Mul(n, second).Add(n, big.NewInt(int64(t.Nanosecond())))
		return n.Div(n, period)
	}
	var previous *big.Int
	rates := s.Map(0, func(i int, b Bar) num.Num {
		if i == 0 {
			previous = number(b.End.Add(-b.Period))
		}
		end := number(b.End)
		count := previous.Sub(end, previous)
		previous = end
		if b.Close.IsDouble() || count.BitLen() <= 53 {
			f, _ := count.Float64()
			return weightedNumber(b.Close, rate).Mul(b.Close.FromFloat(f))
		}
		v, err := num.ParsePrecision(count.String(), b.Close.Precision())
		if err != nil {
			panic("结算次数超出范围")
		}
		return weightedNumber(b.Close, rate).Mul(v)
	})
	return NewFundingCost(rates)
}

func (m FundingCostModel) last() int { return min(m.rates.series.Len(), m.marks.series.Len()) - 1 }

func (m FundingCostModel) accumulate(total num.Num, i int, side Side, amount num.Num) num.Num {
	rate := m.rates.Value(i)
	if rate.IsNaN() || rate.IsZero() {
		return total
	}
	mark := m.marks.Value(i)
	cost := rate.Mul(mark).Mul(amount)
	if !finiteScore(rate) || !finiteScore(mark) || !finiteScore(cost) {
		return num.NaN()
	}
	if side == Sell {
		cost = cost.Negate()
	}
	return total.Add(cost)
}

// Costs 返回从开仓后到各观察时点的累计资金费。成交只影响下一根及其后的结算。
// entries 和 exits 分别表示同一持仓的开仓和平仓成交明细，未平仓时 exits 传 nil。
func (m FundingCostModel) Costs(entries, exits []Trade, first, last int) []num.Num {
	if first < 0 || last < first || last > math.MaxInt32 || last-first >= math.MaxInt32 {
		panic("资金费观察范围无效")
	}
	costs := make([]num.Num, last-first+1)
	if len(entries) == 0 {
		return costs
	}
	side := entries[0].Side
	start := entries[0].Index
	for _, v := range entries {
		if v.Side != side || side > Sell {
			panic("开仓方向不一致")
		}
		if v.Index < -1 || v.Index > math.MaxInt32 {
			panic("开仓索引无效")
		}
		start = min(start, v.Index)
	}
	end := min(last, m.last())
	if len(exits) > 0 {
		final := exits[0].Index
		for _, v := range exits {
			if v.Index < -1 || v.Index > math.MaxInt32 {
				panic("平仓索引无效")
			}
			if v.Side != Sell-side {
				panic("平仓方向无效")
			}
			final = max(final, v.Index)
		}
		end = min(end, final)
	}
	var total num.Num
	if m.rates.series.Len() > 0 {
		total = m.rates.series.Bar(0).Close.FromFloat(0)
	}
	// 超出行情或最后一次平仓之后，累计值不再变化。跳过观察区间前的空白索引。
	for i := range min(len(costs), max(0, start-first+1)) {
		costs[i] = total
	}
	for i := max(0, start+1); i <= end; i++ {
		held := entries[0].Amount.FromFloat(0)
		for _, t := range entries {
			if t.Index < i {
				held = held.Add(t.Amount)
			}
		}
		for _, t := range exits {
			if t.Index < i {
				held = held.Sub(t.Amount)
			}
		}
		total = m.accumulate(total, i, side, held.Max(num.Int(0)))
		if i >= first {
			costs[i-first] = total
		}
	}
	for j := max(0, end-first+1); j < len(costs); j++ {
		costs[j] = total
	}
	return costs
}

// HoldingCost 适配回测和持仓账本。缓存最近一次累计值，逐根估值时只追加新的结算项。
func (m FundingCostModel) HoldingCost() HoldingCost {
	var mu sync.Mutex
	var prior Trade
	var through int
	var total num.Num
	ready := false
	return func(entry, exit Trade) num.Num {
		mu.Lock()
		defer mu.Unlock()
		end := min(m.last(), exit.Index)
		if !ready || prior.Index != entry.Index || prior.Side != entry.Side || !prior.Amount.Equal(entry.Amount) || prior.Amount.IsDouble() != entry.Amount.IsDouble() || prior.Amount.Precision() != entry.Amount.Precision() || end < through {
			prior, through, total, ready = entry, max(-1, entry.Index), entry.Amount.FromFloat(0), true
		}
		for through < end {
			through++
			total = m.accumulate(total, through, entry.Side, entry.Amount)
		}
		return total
	}
}
