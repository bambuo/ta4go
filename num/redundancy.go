package num

import (
	"math"

	"github.com/shopspring/decimal"
)

// decimalParts 把非零数拆为绝对值在 [0.1,1) 的尾数和十进制指数。
// 指数之差可能超出 int32 范围，不能先对原数直接做除法。
func (x Num) decimalParts() (decimal.Decimal, int64) {
	d := x.d
	if x.IsDouble() {
		d = decimal.NewFromFloat(x.f)
	}
	digits := int32(d.NumDigits())
	return decimal.NewFromBigInt(d.Coefficient(), -digits), int64(d.Exponent()) + int64(digits)
}

// relativeChange 的减法按 34 位有效数字舍入，除法按 16 位有效数字舍入，两次都取最接近的偶数。
func relativeChange(a, b decimal.Decimal) float64 {
	delta := a.Sub(b)
	if delta.IsZero() {
		return 0
	}
	if digits := int32(delta.NumDigits()); digits > 34 {
		delta = delta.RoundBank(34 - digits - delta.Exponent())
	}
	order := delta.Exponent() - b.Exponent() + int32(delta.NumDigits()-b.NumDigits())
	if delta.Abs().LessThan(b.Shift(order)) {
		order--
	}
	places := 15 - order
	q, r := delta.QuoRem(b, places)
	half := r.Abs().Mul(decimal.NewFromInt(2)).Cmp(b.Shift(-places))
	if half > 0 || half == 0 && q.Coefficient().Bit(0) == 1 {
		q = q.Add(decimal.New(int64(delta.Sign()), -places))
	}
	return q.InexactFloat64()
}

// LogChangeFloat64 返回统计分析使用的对数变化，保留高精度价格之间的小差值。
func (x Num) LogChangeFloat64(previous Num) float64 {
	for _, v := range [...]Num{x, previous} {
		if v.nan || v.IsDouble() && (!(v.f > 0) || math.IsInf(v.f, 0)) || !v.IsDouble() && !v.d.IsPositive() {
			return math.NaN()
		}
	}
	if x.IsDouble() && previous.IsDouble() {
		relative := (x.f - previous.f) / previous.f
		if relative > -.5 && relative < 1 {
			return math.Log1p(relative)
		}
		ratio := x.f / previous.f
		if ratio > 0 && !math.IsInf(ratio, 0) {
			return math.Log(ratio)
		}
		return math.Log(x.f) - math.Log(previous.f)
	}
	a, ax := x.decimalParts()
	b, bx := previous.decimalParts()
	diff := ax - bx
	if diff >= -1 && diff <= 1 {
		relative := relativeChange(a.Shift(int32(diff)), b)
		if relative > -.5 && relative < 1 {
			return math.Log1p(relative)
		}
	}
	return math.Log(a.InexactFloat64()/b.InexactFloat64()) + float64(float64(diff)*math.Ln10)
}
