package ta

import (
	"math"

	"github.com/biuware/ta4go/num"
)

// CapabilitySize 在预计成交索引读取统计量。正值按控制限缩减基础仓位，
// 非正值或缺失值沿用基础仓位。调用方应避免在统计量中引入未来行情。
func (x Indicator) CapabilitySize(base, limit num.Num) Sizer {
	for _, v := range []num.Num{base, limit} {
		if !num.Int(0).Less(v) || v.IsDouble() && math.IsInf(v.Float64(), 0) {
			panic("基础仓位和控制限必须为有限正数")
		}
	}
	return func(ctx SizingContext) num.Num {
		stat := x.Value(ctx.EntryIndex)
		price := ctx.EntryPrice
		active := num.Int(0).Less(stat) && !(stat.IsDouble() && math.IsInf(stat.Float64(), 0))
		if price.IsDouble() {
			return doubleCapabilitySize(base, limit, stat, active)
		}
		p := price.Precision()
		amount := base.WithPrecision(p)
		if active {
			ratio := stat.WithPrecision(p).Div(limit.WithPrecision(p))
			amount = amount.Div(num.Int(1).Add(ratio))
		}
		if math.IsInf(amount.Float64(), 0) {
			return finiteCeiling(price)
		}
		return amount
	}
}

// 低精度十进制可能把最大浮点数向上舍入到无穷大，搜索仍可表示的最大值。
func finiteCeiling(prototype num.Num) num.Num {
	high := math.MaxFloat64
	ceiling := prototype.FromFloat(high)
	if !math.IsInf(ceiling.Float64(), 0) {
		return ceiling
	}
	low := 1.0
	for math.Nextafter(high, 0) > low {
		mid := low/2 + high/2
		if math.IsInf(prototype.FromFloat(mid).Float64(), 0) {
			high = mid
		} else {
			low = mid
		}
	}
	return prototype.FromFloat(low)
}

func doubleCapabilitySize(base, limit, stat num.Num, active bool) num.Num {
	const epsilon = 1e-12
	raw := base.Float64()
	amount := min(raw, math.MaxFloat64)
	if amount == 0 {
		amount = epsilon
	}
	if !active {
		return num.Double(amount)
	}
	value, bound := stat.Float64(), limit.Float64()
	ratio := value / bound
	if math.IsInf(value, 0) || math.IsInf(bound, 0) || value == 0 || bound == 0 {
		ratio = stat.WithPrecision(34).Div(limit.WithPrecision(34)).Float64()
	}
	result := amount / (1 + ratio)
	if math.IsInf(ratio, 0) || math.IsInf(raw, 0) {
		// 指标与控制限的比值可能溢出，但最终仓位仍可表示。
		normalized := num.Double(ratio).WithPrecision(34)
		if math.IsInf(ratio, 0) {
			normalized = stat.WithPrecision(34).Div(limit.WithPrecision(34))
		}
		result = base.WithPrecision(34).Div(num.Int(1).Add(normalized)).Float64()
	}
	if result == 0 {
		return num.Double(min(epsilon, amount))
	}
	return num.Double(min(result, math.MaxFloat64))
}
