package ta

import (
	"errors"
	"slices"

	"github.com/biuware/ta4go/num"
	"github.com/shopspring/decimal"
)

// RecordedHoldingCost 描述一次已结算的持仓成本：Index 为结算发生的行情索引，
// Cost 为已支付（正数）或已收到（负数）的金额。
type RecordedHoldingCost struct {
	Index int
	Cost  num.Num
}

// mergeRecordedHoldingCosts 按索引归并两份升序记录，同索引金额相加。
func mergeRecordedHoldingCosts(first, second []RecordedHoldingCost) []RecordedHoldingCost {
	if len(first) == 0 {
		return slices.Clone(second)
	}
	if len(second) == 0 {
		return slices.Clone(first)
	}
	merged := make([]RecordedHoldingCost, 0, len(first)+len(second))
	left, right := 0, 0
	for left < len(first) && right < len(second) {
		switch {
		case first[left].Index < second[right].Index:
			merged = append(merged, first[left])
			left++
		case first[left].Index > second[right].Index:
			merged = append(merged, second[right])
			right++
		default:
			merged = append(merged, RecordedHoldingCost{Index: first[left].Index,
				Cost: first[left].Cost.Add(second[right].Cost)})
			left++
			right++
		}
	}
	merged = append(merged, first[left:]...)
	merged = append(merged, second[right:]...)
	return merged
}

// addRecordedHoldingCost 把一笔结算并入按索引升序的记录：同索引金额相加，否则有序插入。
// 返回新切片，不修改原记录。
func addRecordedHoldingCost(costs []RecordedHoldingCost, index int, cost num.Num) []RecordedHoldingCost {
	position := len(costs)
	for i := range costs {
		if costs[i].Index >= index {
			position = i
			break
		}
	}
	updated := slices.Clone(costs)
	if position < len(updated) && updated[position].Index == index {
		updated[position].Cost = updated[position].Cost.Add(cost)
		return updated
	}
	return slices.Insert(updated, position, RecordedHoldingCost{Index: index, Cost: cost})
}

// exactRecordedHoldingShares 在十进制模式下尝试无舍入的按数量分摊：
// 每个份额都能被精确表示且合计等于结算金额时返回份额，否则返回 false。
func exactRecordedHoldingShares(cost num.Num, lots []Trade) ([]num.Num, bool) {
	if cost.IsDouble() || cost.IsNaN() {
		return nil, false
	}
	costExact := cost.ExactDecimal()
	total := decimal.Zero
	for i := range lots {
		if lots[i].Amount.IsDouble() || lots[i].Amount.IsNaN() {
			return nil, false
		}
		total = total.Add(lots[i].Amount.ExactDecimal())
	}
	shares := make([]num.Num, len(lots))
	sum := decimal.Zero
	for i := range lots {
		quotient, remainder := costExact.Mul(lots[i].Amount.ExactDecimal()).QuoRem(total, 64)
		if !remainder.IsZero() {
			return nil, false
		}
		sum = sum.Add(quotient)
		shares[i] = cost.FromDecimal(quotient)
	}
	if !sum.Equal(costExact) {
		return nil, false
	}
	return shares, true
}

// RecordHoldingCost 记录一笔已支付（正数）或已收到（负数）的持仓成本，
// 按未平仓批次的数量分摊。金额会与 Book.Holding 模型叠加，请勿对同一结算重复记账。
// 结算索引不得早于任何未平仓批次的入场索引，之后平仓的索引也不得早于已记录的结算。
func (b *Book) RecordHoldingCost(index int, cost num.Num) error {
	if cost.IsNaN() {
		return errors.New("持仓成本必须有限")
	}
	if cost.IsZero() {
		return nil
	}
	lots := b.record.Lots
	if len(lots) == 0 {
		return errors.New("没有可记费的未平仓批次")
	}
	for i := range lots {
		if index < lots[i].Index {
			return errors.New("结算索引早于未平仓批次的入场索引")
		}
	}
	updated := slices.Clone(lots)
	if len(lots) == 1 {
		updated[0].holdingCosts = addRecordedHoldingCost(lots[0].holdingCosts, index, cost)
		b.record.Lots = updated
		b.record.refreshOpen()
		return nil
	}
	shares, exact := exactRecordedHoldingShares(cost, lots)
	if !exact {
		shares = make([]num.Num, len(lots))
		total := lots[0].Amount
		for _, lot := range lots[1:] {
			total = total.Add(lot.Amount)
		}
		remaining := cost
		for i := range len(lots) - 1 {
			share := lots[i].Amount.Div(total).Mul(cost)
			shares[i] = share
			remaining = remaining.Sub(share)
		}
		shares[len(lots)-1] = remaining
	}
	for i := range updated {
		updated[i].holdingCosts = addRecordedHoldingCost(lots[i].holdingCosts, index, shares[i])
	}
	b.record.Lots = updated
	b.record.refreshOpen()
	return nil
}

// OpenHoldingCosts 返回未平仓批次合并后的记录式持仓成本，按索引升序。
func (r Record) OpenHoldingCosts() []RecordedHoldingCost {
	if r.Open == nil {
		return nil
	}
	return slices.Clone(r.Open.holdingCosts)
}

// OpenHoldingCostAsOf 返回截至 finalIndex（含）已结算的未平仓记录成本合计。
func (r Record) OpenHoldingCostAsOf(finalIndex int) num.Num {
	total := r.numericPrototype().FromFloat(0)
	for _, cost := range r.OpenHoldingCosts() {
		if cost.Index > finalIndex {
			break
		}
		total = total.Add(cost.Cost)
	}
	return total
}
