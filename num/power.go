package num

import (
	"math"
	"math/bits"
	"strconv"

	"github.com/shopspring/decimal"
)

// PowInt 从最高有效位开始平方，并保留指数位数加一位的保护精度。
func (x Num) PowInt(n int) Num {
	if x.nan {
		return NaN()
	}
	if x.IsDouble() {
		return Double(math.Pow(x.f, float64(n)))
	}
	if n < -999999999 || n > 999999999 || (n < 0 && x.IsZero()) {
		return NaN()
	}
	negative := n < 0
	if negative {
		n = -n
	}
	p := x.Precision()
	digits := int32(len(strconv.Itoa(n)))
	if digits > p {
		return NaN()
	}
	work := p + digits + 1
	result := Num{d: decimal.NewFromInt(1), digits: work}
	for i := bits.Len(uint(n)) - 1; i >= 0; i-- {
		result = result.Mul(result)
		if n&(1<<i) != 0 {
			result = result.Mul(x)
		}
	}
	if negative {
		result = Int(1).Div(result)
	}
	return rounded(result.d, p)
}

// Pow 将指数拆成整数和小数两部分，只有小数部分采用浮点幂运算。
func (x Num) Pow(exponent Num) Num {
	if x.nan || exponent.nan {
		return NaN()
	}
	if x.IsDouble() {
		return Double(math.Pow(x.f, exponent.Float64()))
	}
	if exponent.IsDouble() {
		exponent = x.FromFloat(exponent.f)
	}
	part := exponent.d.Truncate(0)
	if part.Abs().GreaterThan(decimal.NewFromInt(999999999)) {
		return NaN()
	}
	fraction := exponent.d.Sub(part)
	if x.d.IsNegative() && !fraction.IsZero() {
		return NaN()
	}
	base := x
	base.digits = x.Precision() + 10
	whole := base.PowInt(int(part.IntPart()))
	f := fractionalPower(x.Float64(), fraction.InexactFloat64())
	if whole.nan || math.IsInf(f, 0) || math.IsNaN(f) {
		return NaN()
	}
	factor, err := decimal.NewFromString(formatCanonicalDouble(f))
	if err != nil {
		factor = decimal.NewFromFloat(f)
	}
	return rounded(whole.d.Mul(factor), x.Precision())
}

// 分离高低位，使多项式乘加的舍入点与 JDK 的 FdLibm 一致。
func highPart(v float64) float64 {
	return math.Float64frombits(math.Float64bits(v) & 0xffffffff00000000)
}

func polynomial(x float64, coefficients ...float64) float64 {
	value := 0.0
	for _, c := range coefficients {
		value = c + float64(value*x)
	}
	return value
}

// splitLog2 把尾数归约到 1 或 1.5 附近，返回以二为底的对数及其低位补偿。
func splitLog2(x float64) (float64, float64) {
	m, e := math.Frexp(x)
	prefix := int(math.Float64bits(m)>>32) & 0xfffff
	ref, offset, correction := 1.0, 0.0, 0.0
	if prefix <= 767610 {
		m *= 2
		e--
		if prefix > 235662 {
			ref, offset, correction = 1.5, .5849624872207642, 1.350039202129749e-8
		}
	}
	difference, reciprocal := m-ref, 1/(m+ref)
	ratio := difference * reciprocal
	hi := highPart(ratio)
	sumHi := highPart(m + ref)
	sumLo := m - (sumHi - ref)
	lo := reciprocal * ((difference - float64(hi*sumHi)) - float64(hi*sumLo))
	z := ratio * ratio
	poly := polynomial(z, .20697501780033842, .23066074577556175, .272728123808534, .33333332981837743, .4285714285785502, .5999999999999946)
	tail := float64(z*z*poly) + float64(lo*(hi+ratio))
	square := hi * hi
	factor := highPart(3 + square + tail)
	residual := tail - ((factor - 3) - square)
	u, v := hi*factor, float64(lo*factor)+float64(residual*ratio)
	p := highPart(u + v)
	q := v - (p - u)
	a := float64(.9617967009544373 * p)
	b := float64(-7.028461650952758e-9*p) + float64(.9617966939259756*q) + correction
	main := highPart(a + b + offset + float64(e))
	return main, b - (((main - float64(e)) - offset) - a)
}

// fractionalPower 用于十进制幂的小数部分，先分拆二进制指数，再计算余量的指数函数。
func fractionalPower(x, y float64) float64 {
	if !(x > 0) || math.IsInf(x, 0) || y == 0 || y == .5 || x == 1 {
		return math.Pow(x, y)
	}
	a, b := splitLog2(x)
	first := highPart(y)
	low := float64((y-first)*a) + float64(y*b)
	high := first * a
	exponent := 0
	if math.Abs(high+low) > .5 {
		exponent = int(math.Round(high + low))
		high -= float64(exponent)
	}
	t := highPart(high + low)
	u := t * .6931471824645996
	v := float64((low-(t-high))*.6931471805599453) + float64(t*(-1.904654299957768e-9))
	z := u + v
	w := v - (z - u)
	square := z * z
	poly := polynomial(square, 4.1381367970572385e-8, -1.6533902205465252e-6, 6.613756321437934e-5, -.0027777777777015593, .16666666666666602)
	p := z - float64(square*poly)
	r := z*p/(p-2) - (w + float64(z*w))
	return math.Ldexp(1-(r-z), exponent)
}
