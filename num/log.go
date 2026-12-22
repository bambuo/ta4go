package num

import (
	"math"

	"github.com/shopspring/decimal"
)

// BinaryLogValue 先将输入舍入到双精度，再按双精度对数结果构造同类型数值。
// Fisher 等指标在十进制运算中明确依赖该双精度对数结果。
func (x Num) BinaryLogValue() Num {
	f := x.Float64()
	if !(f > 0) || math.IsInf(f, 0) {
		return NaN()
	}
	if f == 1 {
		return x.FromFloat(0)
	}
	// 按双精度对数参考算法对尾数分区，分别计算接近一和远离一的修正项。
	m, k := math.Frexp(f)
	prefix := int(math.Float64bits(m)>>32) & 0xfffff
	if prefix < 1048576-614244 {
		m *= 2
		k--
	}
	t := m - 1
	hi := float64(float64(k) * 0.6931471803691238)
	lo := float64(float64(k) * 1.9082149292705877e-10)
	if (prefix+2)&0xfffff < 3 {
		correction := float64(t * t * (.5 - float64(t/3)))
		return x.FromFloat(hi - ((correction - lo) - t))
	}
	r := t / (2 + t)
	z := r * r
	w := z * z
	// 固定每次乘法后的舍入点，避免不同架构的融合乘加改变尾数。
	odd := float64(z * polynomial(w, .14798198605116586, .1818357216161805, .2857142874366239, .6666666666666735))
	even := float64(w * polynomial(w, .15313837699209373, .22222198432149784, .3999999999940942))
	rem := odd + even
	correction := float64(r*(t-rem)) - lo
	if prefix >= 398458 && prefix <= 440401 {
		half := float64(.5 * t * t)
		correction = half - (float64(r*(half+rem)) + lo)
	}
	return x.FromFloat(hi - (correction - t))
}

// Log 对十进制数按千阶连分式逐步舍入。
func (x Num) Log() Num {
	if x.IsDouble() {
		return x.BinaryLogValue()
	}
	if x.nan || !x.d.IsPositive() {
		return NaN()
	}
	if x.Equal(Int(1)) {
		return x.FromFloat(0)
	}
	offset := Num{d: x.d.Sub(decimal.NewFromInt(1)), digits: x.Precision()}
	result := Int(1001)
	for i := int64(1000); i >= 0; i-- {
		k := i/2 + 1
		result = Int(k * k).Mul(offset).Div(result).Add(Int(i + 1))
	}
	return offset.Div(result)
}

// LogRatio 用于变化率的对数表示，先调整数量级，再以额外精度计算，最后舍入一次。
func (x Num) LogRatio() Num {
	if x.IsDouble() {
		return x.BinaryLogValue()
	}
	if x.nan || !x.d.IsPositive() {
		return NaN()
	}
	p := x.Precision()
	if x.Equal(Int(1)) {
		return x.FromFloat(0)
	}
	exponent := int64(x.d.Exponent()) + int64(x.d.NumDigits()) - 1
	mantissa := decimal.NewFromBigInt(x.d.Coefficient(), 1-int32(x.d.NumDigits()))
	if !mantissa.LessThan(decimal.NewFromInt(5)) {
		mantissa = mantissa.Shift(-1)
		exponent++
	}
	// 接近一的比值需要额外小数位，以免对数的前导零挤占有效位数。
	work := 2*p + 12
	result, err := mantissa.Ln(work)
	if err != nil {
		return NaN()
	}
	if exponent != 0 {
		logTen, err := decimal.NewFromInt(10).Ln(work)
		if err != nil {
			return NaN()
		}
		result = result.Add(logTen.Mul(decimal.NewFromInt(exponent)))
	}
	return rounded(result, p)
}

// Exp 按十进制实现逐项累加级数项，直到当前精度下总和不再变化。
func (x Num) Exp() Num {
	if x.nan {
		return NaN()
	}
	if x.IsDouble() {
		return Double(math.Exp(x.f))
	}
	sum := x.FromFloat(1)
	term := sum
	for i := int64(1); ; i++ {
		term = term.Mul(x).Div(Int(i))
		next := sum.Add(term)
		if next.Equal(sum) {
			return sum
		}
		sum = next
	}
}
