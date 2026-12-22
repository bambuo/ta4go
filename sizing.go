package ta

import (
	"math"

	"github.com/biuware/ta4go/num"
	"github.com/shopspring/decimal"
)

// SizingContext 提供信号时刻的行情、预期成交价格和已平仓记录。
type SizingContext struct {
	SignalIndex, EntryIndex int
	EntryPrice              num.Num
	Side                    Side
	History                 *Series
	Record                  Record
	Fee                     TransactionCost
}

// Sizer 仅在开仓时计算数量，返回零表示跳过本次开仓。
type Sizer func(SizingContext) num.Num

func (c SizingContext) Balance(principal num.Num) num.Num {
	for _, p := range c.Record.Closed {
		principal = principal.Add(p.Profit())
	}
	return principal
}

func (c SizingContext) EntryCost(amount num.Num) num.Num {
	cost := c.EntryPrice.Mul(amount)
	if c.Fee != nil {
		cost = cost.Add(c.Fee(c.EntryPrice, amount))
	}
	return cost
}

// Affordable 在计入手续费后，二分查找预算能够承担的最大数量。
func (c SizingContext) Affordable(budget num.Num) num.Num {
	var low num.Num
	if !low.Less(c.EntryPrice) || budget.IsNaN() {
		return num.NaN()
	}
	if !low.Less(budget) {
		return low
	}
	high := budget.Div(c.EntryPrice)
	if atMost(c.EntryCost(high), budget) {
		return high
	}
	const maxIterations = 80
	for range maxIterations {
		mid := low.Add(high).Div(num.Int(2))
		if mid.Equal(low) || mid.Equal(high) {
			break
		}
		if atMost(c.EntryCost(mid), budget) {
			low = mid
		} else {
			high = mid
		}
	}
	return low
}

func requirePositive(v num.Num) {
	if !(num.Num{}).Less(v) || math.IsInf(v.Float64(), 0) {
		panic("仓位参数必须为有限正数")
	}
}

func FixedSize(amount num.Num) Sizer {
	requirePositive(amount)
	return func(SizingContext) num.Num { return amount }
}

func BalanceSize(principal num.Num) Sizer {
	requirePositive(principal)
	return func(c SizingContext) num.Num { return c.Affordable(c.Balance(principal)) }
}

func KellySize(principal, probability, payoff, coefficient num.Num) Sizer {
	for _, v := range []num.Num{principal, probability, payoff, coefficient} {
		requirePositive(v)
	}
	one := num.Int(1)
	if !probability.Less(one) {
		panic("胜率必须小于 1")
	}
	fraction := probability.Sub(one.Sub(probability).Div(payoff)).Mul(coefficient)
	requirePositive(fraction)
	return func(c SizingContext) num.Num { return c.Affordable(c.Balance(principal).Mul(fraction)) }
}

func (s Sizer) Leveraged(leverage num.Num) Sizer {
	requirePositive(leverage)
	return func(c SizingContext) num.Num { return s(c).Mul(leverage) }
}

func (s Sizer) RoundedDown(step num.Num) Sizer {
	requirePositive(step)
	unit := decimal.RequireFromString(step.String())
	return func(c SizingContext) num.Num {
		amount := s(c)
		if !(num.Num{}).Less(amount) {
			return amount
		}
		quantity := decimal.RequireFromString(amount.String())
		remainder := quantity.Mod(unit)
		if remainder.IsZero() {
			return amount
		}
		rounded := quantity.Sub(remainder)
		if amount.IsDouble() {
			// 距离上一个整步长的误差不超过两个浮点间隔时，恢复该边界。
			if unit.Sub(remainder).LessThanOrEqual(unit.Shift(-9)) {
				next := rounded.Add(unit)
				v := amount.Float64()
				boundary := next.InexactFloat64()
				if boundary > v && boundary <= math.Nextafter(math.Nextafter(v, math.Inf(1)), math.Inf(1)) {
					rounded = next
				}
			}
			value := rounded.InexactFloat64()
			if math.IsInf(value, 0) || !decimal.NewFromFloat(value).Equal(rounded) {
				return num.NaN()
			}
			return num.Double(value)
		}
		result, err := num.ParsePrecision(rounded.String(), amount.Precision())
		if err != nil || !decimal.RequireFromString(result.String()).Equal(rounded) {
			return num.NaN()
		}
		return result
	}
}
