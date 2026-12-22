package ta

import (
	"math"

	"github.com/biuware/ta4go/num"
)

// ProcessCapability 计算毛收益倍数的过程能力指数。上限为 nil 时只计算下限一侧。
// 规格限可用比交易价格更高的十进制精度传入，以保留相邻限值之间的差距。
func (r Record) ProcessCapability(lower num.Num, upper *num.Num) num.Num {
	if lower.IsNaN() || upper != nil && !lower.Less(*upper) {
		panic("过程能力规格限无效")
	}
	if len(r.Closed) == 0 {
		return num.Int(0)
	}
	values := make([]num.Num, len(r.Closed))
	for i, p := range r.Closed {
		v := p.GrossReturn()
		boundary := p.Entry.Side == Buy && v.IsZero() || p.Entry.Side == Sell && v.Equal(num.Int(2))
		if v.IsNaN() || boundary && !p.Entry.Price.IsZero() && !p.Exit.Price.IsZero() {
			return r.recoverCapability(lower, upper)
		}
		values[i] = v
	}
	mean := compensatedMean(values)
	if mean.IsNaN() {
		return r.recoverCapability(lower, upper)
	}
	scale := mean.Abs()
	for _, v := range values {
		scale = scale.Max(v.Abs())
	}
	if scale.IsZero() {
		return scale
	}
	center := mean.Div(scale)
	for i, v := range values {
		d := v.Div(scale).Sub(center)
		values[i] = d.Mul(d)
	}
	squared := compensatedSum(values)
	if squared.IsZero() {
		return squared
	}
	sigma3 := squared.Div(num.Int(int64(len(values)))).Sqrt().Mul(num.Int(3))
	side := func(limit num.Num, upper bool) num.Num {
		precision := mean.Precision()
		var rounded num.Num
		if mean.IsDouble() {
			precision = 34
			rounded = num.Double(limit.Float64())
		} else {
			rounded = limit.WithPrecision(precision)
		}
		d := mean.Sub(rounded)
		if upper {
			d = d.Negate()
		}
		if rounded.IsNaN() || d.IsZero() || !rounded.WithPrecision(10000).Equal(limit.WithPrecision(10000)) {
			// 先保留规格限的全部有效位，再按交易精度舍入差值。
			raw := mean.WithPrecision(10000).Sub(limit.WithPrecision(10000)).WithPrecision(precision)
			if upper {
				raw = raw.Negate()
			}
			denom := scale.WithPrecision(precision).Mul(sigma3.WithPrecision(precision))
			return capabilityResult(raw.Div(denom), mean)
		}
		if mean.IsDouble() {
			if d.IsNaN() {
				a, b := center.Div(sigma3), rounded.Div(scale).Div(sigma3)
				if upper {
					return b.Sub(a)
				}
				return a.Sub(b)
			}
			ratio := d.Float64() / scale.Float64()
			if math.IsInf(ratio, 0) {
				return num.ExtendedDouble(d.Float64() / (scale.Float64() * sigma3.Float64()))
			}
			return num.ExtendedDouble(ratio / sigma3.Float64())
		}
		return d.Div(scale).Div(sigma3)
	}
	result := side(lower, false)
	if upper != nil {
		result = result.Min(side(*upper, true))
	}
	return result
}

func capabilityResult(value, prototype num.Num) num.Num {
	if prototype.IsDouble() {
		return num.ExtendedDouble(value.Float64())
	}
	return value.WithPrecision(prototype.Precision())
}

// 在收益倍数或均值溢出时，从原始价格重新计算。纯空头以二为中心，
// 混合方向以一为中心，避免微小的价格比在减法中丢失。
func (r Record) recoverCapability(lower num.Num, upper *num.Num) num.Num {
	prototype := r.Closed[0].Entry.Price
	precision := prototype.Precision()
	if prototype.IsDouble() {
		precision = 34
	}
	long, short := false, false
	for _, p := range r.Closed {
		long = long || p.Entry.Side == Buy
		short = short || p.Entry.Side == Sell
	}
	center := num.Int(0)
	if short {
		center = num.Int(2)
	}
	if long && short {
		center = num.Int(1)
	}
	work := max(precision, 10000)
	center = center.WithPrecision(work)
	var sum num.Num
	values := make([]num.Num, len(r.Closed))
	for i, p := range r.Closed {
		a, b := p.Entry.Price, p.Exit.Price
		if a.IsNaN() || a.IsZero() || b.IsNaN() {
			return num.Int(0)
		}
		ratio := b.WithPrecision(precision).Div(a.WithPrecision(precision))
		v := ratio.Sub(center)
		if p.Entry.Side == Sell {
			v = num.Int(2).Sub(center).Sub(ratio)
		}
		values[i] = v
		sum = sum.Add(v)
		if !long || !short {
			sum = sum.WithPrecision(precision)
		}
	}
	count := num.Int(int64(len(values)))
	mean := sum.Div(count).WithPrecision(precision)
	var squares num.Num
	for _, v := range values {
		d := v.Sub(mean)
		if !long || !short {
			d = d.WithPrecision(precision)
		}
		squares = squares.Add(d.Mul(d).WithPrecision(precision))
	}
	sigma3 := squares.Div(count).Sqrt().Mul(num.Int(3))
	if sigma3.IsZero() {
		return num.Int(0)
	}
	distance := mean.Sub(lower.Sub(center)).WithPrecision(precision)
	if upper != nil {
		distance = distance.Min(upper.Sub(center).Sub(mean).WithPrecision(precision))
	}
	return capabilityResult(distance.Div(sigma3), prototype)
}
