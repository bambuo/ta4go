package ta

import (
	"errors"
	"slices"
	"strings"

	"github.com/biuware/ta4go/num"
)

// MatchPolicy 指定反向成交优先平掉的持仓批次。
type MatchPolicy uint8

const (
	FIFO MatchPolicy = iota
	LIFO
	AverageCost
	SpecificID
)

func mergeEntries(a, b Trade) Trade {
	earliest := a.Time
	if b.Time.Before(earliest) {
		earliest = b.Time
	}
	total := a.Amount.Add(b.Amount)
	merged := Trade{Time: earliest, Index: min(a.Index, b.Index), Side: a.Side, Amount: total,
		Price: a.Value().Add(b.Value()).Div(total), Cost: a.Cost.Add(b.Cost)}
	merged.holdingCosts = mergeRecordedHoldingCosts(a.holdingCosts, b.holdingCosts)
	return merged
}

func (t Trade) portion(amount num.Num) Trade {
	if !t.Cost.IsZero() {
		t.Cost = t.Cost.Mul(amount).Div(t.Amount)
	}
	t.Amount = amount
	// 对未提供成交时间的模拟交易按成交明细重新计算加权均价。
	if t.Time.IsZero() {
		t.Price = t.Value().Div(amount)
	}
	return t
}

// Book 按到达顺序处理实际成交。Record 返回独立快照，
// 后续部分平仓不会修改先前的报告。
type Book struct {
	Policy  MatchPolicy
	Holding HoldingCost
	record  Record
}

func (b *Book) Record() Record {
	r := b.record
	r.holding = b.Holding
	r.Closed = slices.Clone(r.Closed)
	r.Lots = cloneLots(r.Lots)
	if r.Open != nil {
		open := *r.Open
		open.holdingCosts = slices.Clone(r.Open.holdingCosts)
		r.Open = &open
	}
	return r
}

// cloneLots 复制批次切片并深拷贝各自的记录式持仓成本。
func cloneLots(lots []Trade) []Trade {
	cloned := slices.Clone(lots)
	for i := range cloned {
		cloned[i].holdingCosts = slices.Clone(cloned[i].holdingCosts)
	}
	return cloned
}

// takeLotHoldingCosts 按平仓数量拆出记录式持仓成本：全平带走全部，
// 部分平仓按数量比例分摊，余下留在批次内。剩余部分写回 lot。
func takeLotHoldingCosts(lot *Trade, closeAmount num.Num) []RecordedHoldingCost {
	costs := lot.holdingCosts
	if len(costs) == 0 {
		return nil
	}
	if closeAmount.Equal(lot.Amount) {
		lot.holdingCosts = nil
		return costs
	}
	fraction := closeAmount.Div(lot.Amount)
	closed := make([]RecordedHoldingCost, len(costs))
	remaining := make([]RecordedHoldingCost, len(costs))
	for i, cost := range costs {
		share := cost.Cost.Mul(fraction)
		closed[i] = RecordedHoldingCost{Index: cost.Index, Cost: share}
		remaining[i] = RecordedHoldingCost{Index: cost.Index, Cost: cost.Cost.Sub(share)}
	}
	lot.holdingCosts = remaining
	return closed
}

func (b *Book) Apply(fill Trade) error {
	if b.Policy > SpecificID {
		return errors.New("未知的批次匹配方式")
	}
	if err := b.record.apply(fill, b.Policy, b.Holding); err != nil {
		return err
	}
	// 按原始成交顺序累计，避免部分平仓分摊后的舍入影响记录总费用。
	b.record.recordedFees = b.record.recordedFees.Add(fill.Cost)
	b.record.hasRecordedFees = true
	return nil
}

func (r *Record) refreshOpen() {
	if len(r.Lots) == 0 {
		r.Open = nil
		return
	}
	entry := r.Lots[0]
	value := entry.Value()
	costs := slices.Clone(entry.holdingCosts)
	for _, lot := range r.Lots[1:] {
		entry.Index = min(entry.Index, lot.Index)
		if lot.Time.Before(entry.Time) {
			entry.Time = lot.Time
		}
		entry.Amount = entry.Amount.Add(lot.Amount)
		value = value.Add(lot.Value())
		entry.Cost = entry.Cost.Add(lot.Cost)
		costs = mergeRecordedHoldingCosts(costs, lot.holdingCosts)
	}
	entry.Price = value.Div(entry.Amount)
	entry.OrderID, entry.CorrelationID = "", ""
	entry.holdingCosts = costs
	r.Open = &entry
}

func (r *Record) apply(fill Trade, policy MatchPolicy, holding HoldingCost) error {
	if fill.Index < 0 || fill.Side > Sell || fill.Price.IsNaN() || fill.Cost.IsNaN() || !(num.Num{}).Less(fill.Amount) {
		return errors.New("成交数据无效")
	}
	if r.Open == nil || r.Open.Side == fill.Side {
		if policy == AverageCost && len(r.Lots) > 0 {
			r.Lots[0] = mergeEntries(r.Lots[0], fill)
		} else {
			r.Lots = append(r.Lots, fill)
		}
		r.refreshOpen()
		return nil
	}
	if r.Open.Amount.Less(fill.Amount) {
		return errors.New("平仓数量超过持仓数量")
	}
	for _, lot := range r.Lots {
		if n := len(lot.holdingCosts); n > 0 && fill.Index < lot.holdingCosts[n-1].Index {
			return errors.New("平仓索引早于已记录的持仓成本")
		}
	}
	specific := 0
	if policy == SpecificID {
		key := fill.CorrelationID
		if strings.TrimSpace(key) == "" {
			key = fill.OrderID
		}
		if strings.TrimSpace(key) == "" {
			return errors.New("缺少批次标识")
		}
		specific = slices.IndexFunc(r.Lots, func(t Trade) bool { return t.OrderID == key || t.CorrelationID == key })
		if specific < 0 || r.Lots[specific].Amount.Less(fill.Amount) {
			return errors.New("没有数量足够的匹配批次")
		}
	}
	// 暂存批次变更，确保整笔平仓都能匹配后再写回。
	lots := slices.Clone(r.Lots)
	var closed []Position
	for (num.Num{}).Less(fill.Amount) {
		if len(lots) == 0 {
			return errors.New("可平仓数量不足")
		}
		i := specific
		if policy == LIFO {
			i = len(lots) - 1
		}
		lot := lots[i]
		amount := fill.Amount
		if lot.Amount.Less(amount) {
			amount = lot.Amount
		}
		entry, exit := lot.portion(amount), fill.portion(amount)
		p := Position{Entry: entry, Exit: exit}
		if holding != nil {
			p.HoldingCost = holding(entry, exit)
		}
		for _, cost := range takeLotHoldingCosts(&lot, amount) {
			p.HoldingCost = p.HoldingCost.Add(cost.Cost)
		}
		closed = append(closed, p)
		if amount.Equal(lot.Amount) {
			lots = slices.Delete(lots, i, i+1)
		} else {
			lots[i].Amount = lot.Amount.Sub(amount)
			lots[i].Cost = lot.Cost.Sub(entry.Cost)
			lots[i].holdingCosts = lot.holdingCosts
		}
		fill.Amount = fill.Amount.Sub(amount)
		fill.Cost = fill.Cost.Sub(exit.Cost)
	}
	r.Lots = lots
	r.Closed = append(r.Closed, closed...)
	r.refreshOpen()
	return nil
}
