// num 包实现十进制与双精度两种模式的数值运算。
package num

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
)

const (
	defaultDigits = 16
	binaryDigits  = -1
)

// Num 是不可变数值。零值表示 0，使用 Equal 比较。
// 整数常量沿用另一操作数的精度，两个整数运算时采用默认精度。
type Num struct {
	d      decimal.Decimal
	f      float64
	digits int32
	nan    bool
	_      [0]func()
}

func NaN() Num               { return Num{nan: true} }
func (x Num) IsNaN() bool    { return x.nan }
func (x Num) IsDouble() bool { return x.digits == binaryDigits }
func (x Num) IsZero() bool {
	if x.IsDouble() {
		return x.f == 0
	}
	return !x.nan && x.d.IsZero()
}

func (x Num) Equal(y Num) bool {
	if x.nan || y.nan {
		return false
	}
	if x.IsDouble() || y.IsDouble() {
		return x.Float64() == y.Float64()
	}
	return x.d.Equal(y.d)
}

func (x Num) Less(y Num) bool {
	if x.nan || y.nan {
		return false
	}
	if x.IsDouble() || y.IsDouble() {
		return x.Float64() < y.Float64()
	}
	return x.d.LessThan(y.d)
}

// String 返回数值的规范文本：十进制数值保留有效位和标度，
// 双精度数值为最短往返格式并遵循其科学计数法阈值。
func (x Num) String() string {
	if x.nan {
		return "NaN"
	}
	if x.IsDouble() {
		return formatCanonicalDouble(x.f)
	}
	return formatCanonicalDecimal(x.d)
}

func formatCanonicalDecimal(value decimal.Decimal) string {
	coefficient := value.Coefficient()
	sign := coefficient.Sign()
	abs := new(big.Int).Abs(coefficient)
	digits := abs.String()
	precision := len(digits)
	scale := -int64(value.Exponent())
	adjusted := -scale + int64(precision-1)
	prefix := ""
	if sign < 0 {
		prefix = "-"
	}
	if scale >= 0 && adjusted >= -6 {
		if scale == 0 {
			return prefix + digits
		}
		if int64(precision) > scale {
			cut := int64(precision) - scale
			return prefix + digits[:cut] + "." + digits[cut:]
		}
		return prefix + "0." + strings.Repeat("0", int(scale-int64(precision))) + digits
	}
	mantissa := digits
	if precision > 1 {
		mantissa = digits[:1] + "." + digits[1:]
	}
	exponentSign := "-"
	if adjusted >= 0 {
		exponentSign = "+"
	}
	return prefix + mantissa + "E" + exponentSign + strconv.FormatInt(absInt64(adjusted), 10)
}

func absInt64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

func formatCanonicalDouble(value float64) string {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return strconv.FormatFloat(value, 'g', -1, 64)
	}
	if value == 0 {
		if math.Signbit(value) {
			return "-0.0"
		}
		return "0.0"
	}
	abs := math.Abs(value)
	if abs >= 1e-3 && abs < 1e7 {
		text := strconv.FormatFloat(value, 'f', -1, 64)
		if !strings.Contains(text, ".") {
			text += ".0"
		}
		return text
	}
	scientific := strconv.FormatFloat(value, 'e', -1, 64)
	parts := strings.SplitN(scientific, "e", 2)
	mantissa := parts[0]
	if abs < math.Float64frombits(0x0010000000000000) && !strings.Contains(mantissa, ".") {
		// 双精度字符串转换对次正规数至少保留两位有效数字。
		scientific = strconv.FormatFloat(value, 'e', 1, 64)
		parts = strings.SplitN(scientific, "e", 2)
		mantissa = parts[0]
	}
	if !strings.Contains(mantissa, ".") {
		mantissa += ".0"
	}
	exponent, err := strconv.Atoi(parts[1])
	if err != nil {
		return strconv.FormatFloat(value, 'g', -1, 64)
	}
	return mantissa + "E" + strconv.Itoa(exponent)
}

func (x Num) Float64() float64 {
	if x.nan {
		return math.NaN()
	}
	if x.IsDouble() {
		return x.f
	}
	// 极端指数直接按浮点范围处理，避免为转换构造数十亿位的十次幂。
	if exp := x.d.Exponent(); exp > 308 || exp < -324 {
		sign := x.d.Sign()
		if sign == 0 {
			return 0
		}
		order := int64(exp) + int64(x.d.NumDigits()) - 1
		if order > 308 {
			return math.Inf(sign)
		}
		if order < -324 {
			return math.Copysign(0, float64(sign))
		}
	}
	return x.d.InexactFloat64()
}

// ExactDecimal 返回数值的精确十进制展开。
// 浮点数按其 IEEE 754 binary64 精确值展开，不经过十进制舍入。
func (x Num) ExactDecimal() decimal.Decimal {
	if !x.IsDouble() {
		return x.d
	}
	if x.nan || math.IsInf(x.f, 0) || x.f == 0 {
		return decimal.Zero
	}
	value := new(big.Rat).SetFloat64(x.f)
	denominator := value.Denom()
	scale := int(denominator.TrailingZeroBits())
	power := new(big.Int).Exp(big.NewInt(5), big.NewInt(int64(scale)), nil)
	coefficient := new(big.Int).Mul(value.Num(), power)
	return decimal.NewFromBigInt(coefficient, -int32(scale))
}

// FromDecimal 按当前数值的工厂规则舍入精确十进制结果。
func (x Num) FromDecimal(value decimal.Decimal) Num {
	if x.IsDouble() {
		return Double(value.InexactFloat64())
	}
	return rounded(value, x.Precision())
}

func Double(f float64) Num {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return NaN()
	}
	return Num{f: f, digits: binaryDigits}
}

func Parse(s string) (Num, error) { return ParsePrecision(s, defaultDigits) }

// ParsePrecision 按指定有效位数解析并以 HALF_UP 舍入。
func ParsePrecision(s string, digits int32) (Num, error) {
	if digits <= 0 {
		return NaN(), fmt.Errorf("有效位数必须为正数，收到 %d", digits)
	}
	if s == "NaN" {
		return NaN(), nil
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return NaN(), fmt.Errorf("十进制数解析失败，%w", err)
	}
	return rounded(d, digits), nil
}

func Int(i int64) Num {
	d := decimal.NewFromInt(i)
	if d.NumDigits() > defaultDigits {
		return rounded(d, defaultDigits)
	}
	return Num{d: d}
}

func (x Num) Precision() int32 {
	if x.digits == 0 {
		return defaultDigits
	}
	return x.digits
}

func precisionOf(x, y Num) int32 {
	if x.digits == 0 && y.digits == 0 {
		return defaultDigits
	}
	return max(x.digits, y.digits)
}

func rounded(d decimal.Decimal, precision int32) Num {
	for digits := int32(d.NumDigits()); digits > precision; digits = int32(d.NumDigits()) {
		d = d.Round(precision - digits - d.Exponent())
	}
	return Num{d: d, digits: precision}
}

func (x Num) Add(y Num) Num {
	if x.nan || y.nan {
		return NaN()
	}
	if x.IsDouble() || y.IsDouble() {
		return Double(x.Float64() + y.Float64())
	}
	return rounded(x.d.Add(y.d), precisionOf(x, y))
}

func (x Num) Sub(y Num) Num {
	if x.nan || y.nan {
		return NaN()
	}
	if x.IsDouble() || y.IsDouble() {
		return Double(x.Float64() - y.Float64())
	}
	return rounded(x.d.Sub(y.d), precisionOf(x, y))
}

func (x Num) Mul(y Num) Num {
	if x.nan || y.nan {
		return NaN()
	}
	if x.IsDouble() || y.IsDouble() {
		return Double(x.Float64() * y.Float64())
	}
	return rounded(x.d.Mul(y.d), precisionOf(x, y))
}

func (x Num) Div(y Num) Num {
	if x.nan || y.nan || y.IsZero() {
		return NaN()
	}
	if x.IsDouble() || y.IsDouble() {
		return Double(x.Float64() / y.Float64())
	}
	precision := precisionOf(x, y)
	preferredScale := int64(y.d.Exponent()) - int64(x.d.Exponent())
	if x.IsZero() {
		exponent := -preferredScale
		if exponent > int64(^uint32(0)>>1) {
			exponent = int64(^uint32(0) >> 1)
		} else if exponent < -int64(^uint32(0)>>1)-1 {
			exponent = -int64(^uint32(0)>>1) - 1
		}
		return Num{d: decimal.New(0, int32(exponent)), digits: precision}
	}
	// 先确定商的十进制数量级，再按有效位数舍入，避免二次舍入。
	order := x.d.Exponent() - y.d.Exponent() + int32(x.d.NumDigits()-y.d.NumDigits())
	if x.d.Abs().LessThan(y.d.Abs().Shift(order)) {
		order--
	}
	quotient := x.d.DivRound(y.d, precision-1-order)
	if quotient.Mul(y.d).Equal(x.d) {
		quotient = trimDivisionScale(quotient, preferredScale)
	}
	return Num{d: quotient, digits: precision}
}

// trimDivisionScale 在给定精度上下文下为有限小数的除法结果选择标度。
func trimDivisionScale(value decimal.Decimal, preferredScale int64) decimal.Decimal {
	coefficient := value.Coefficient()
	exponent := value.Exponent()
	ten := big.NewInt(10)
	quotient, remainder := new(big.Int), new(big.Int)
	for -int64(exponent) > preferredScale {
		quotient.QuoRem(coefficient, ten, remainder)
		if remainder.Sign() != 0 {
			break
		}
		coefficient = new(big.Int).Set(quotient)
		exponent++
	}
	return decimal.NewFromBigInt(coefficient, exponent)
}

func (x Num) Rem(y Num) Num {
	if x.nan || y.nan || y.IsZero() {
		return NaN()
	}
	if x.IsDouble() || y.IsDouble() {
		return Double(math.Mod(x.Float64(), y.Float64()))
	}
	return Num{d: x.d.Mod(y.d), digits: precisionOf(x, y)}
}

func (x Num) Abs() Num {
	if x.IsDouble() {
		return ExtendedDouble(math.Abs(x.f))
	}
	x.d = x.d.Abs()
	return x
}

func (x Num) Negate() Num {
	if x.IsDouble() {
		return ExtendedDouble(-x.f)
	}
	x.d = x.d.Neg()
	return x
}

func (x Num) Floor() Num {
	if x.IsDouble() {
		return ExtendedDouble(math.Floor(x.f))
	}
	x.d = x.d.Floor()
	return x
}

func (x Num) Ceil() Num {
	if x.IsDouble() {
		return ExtendedDouble(math.Ceil(x.f))
	}
	x.d = x.d.Ceil()
	return x
}

func (x Num) Min(y Num) Num {
	if x.nan || y.nan {
		return NaN()
	}
	if y.Less(x) {
		return y
	}
	return x
}

func (x Num) Max(y Num) Num {
	if x.nan || y.nan {
		return NaN()
	}
	if x.Less(y) {
		return y
	}
	return x
}

func (x Num) Sqrt() Num {
	if x.nan || x.Less(Num{}) {
		return NaN()
	}
	if x.IsDouble() {
		return Double(math.Sqrt(x.f))
	}
	if x.IsZero() {
		// 零值返回默认精度的零。
		return Num{d: decimal.NewFromInt(0), digits: defaultDigits}
	}
	// 把根的最后一位有效数字移到个位。整数平方根给出下界，
	// 用精确的中点平方决定是否进位，避免先转换成二进制浮点数。
	order := int32(x.d.NumDigits()) - 1 + x.d.Exponent()
	scale := x.Precision() - 1 - (order >> 1)
	scaled := x.d.Shift(2 * scale)
	root := new(big.Int).Sqrt(scaled.BigInt())
	midpoint := decimal.NewFromBigInt(root, 0).Add(decimal.New(5, -1))
	if !scaled.LessThan(midpoint.Mul(midpoint)) {
		root.Add(root, big.NewInt(1))
	}
	value := decimal.NewFromBigInt(root, -scale)
	// 平方根的首选标度为原标度的一半（向零截断），
	// 精确根的多余尾随零会收缩到该标度。
	inputScale := -int64(x.d.Exponent())
	preferredScale := inputScale / 2
	value = trimDivisionScale(value, preferredScale)
	return Num{d: value, digits: x.Precision()}
}

// FromFloat 用接收者的精度构造系数。十进制模式先取最短可往返的十进制表示。
func (x Num) FromFloat(f float64) Num {
	if x.IsDouble() || math.IsNaN(f) || math.IsInf(f, 0) {
		return Double(f)
	}
	return rounded(decimal.NewFromFloat(f), x.Precision())
}

// ValidCovariance 用未舍入的乘积判断二阶协方差矩阵是否半正定。
func ValidCovariance(a, b, covariance Num) bool {
	if a.nan || b.nan || covariance.nan || a.Less(Int(0)) || b.Less(Int(0)) {
		return false
	}
	exact := func(x Num) decimal.Decimal {
		if x.IsDouble() {
			return decimal.NewFromFloat(x.f)
		}
		return x.d
	}
	c := exact(covariance)
	return !exact(a).Mul(exact(b)).LessThan(c.Mul(c))
}

// Deviation 在精确域计算目标值减观测值再减容差，按观测值类型只舍入一次。
func (x Num) Deviation(target, allowance Num) Num {
	if x.nan || target.nan || allowance.nan {
		return NaN()
	}
	asDecimal := func(v Num) decimal.Decimal {
		if v.IsDouble() {
			return decimal.NewFromFloat(v.f)
		}
		return v.d
	}
	base := asDecimal(target).Sub(asDecimal(allowance))
	if x.IsDouble() {
		r := base.Rat()
		r.Sub(r, new(big.Rat).SetFloat64(x.f))
		f, _ := r.Float64()
		return Double(min(math.MaxFloat64, max(-math.MaxFloat64, f)))
	}
	return rounded(base.Sub(x.d), x.Precision())
}

// WithPrecision 将数值转成指定精度的十进制数，浮点输入采用可往返的十进制表示。
func (x Num) WithPrecision(digits int32) Num {
	if digits <= 0 {
		panic("十进制精度必须为正数")
	}
	if x.nan {
		return x
	}
	if x.IsDouble() {
		if math.IsInf(x.f, 0) {
			return NaN()
		}
		return rounded(decimal.NewFromFloat(x.f), digits)
	}
	return rounded(x.d, digits)
}

// ExtendedDouble 保留最终统计结果的正负无穷大。普通中间计算继续通过 Double 检查溢出。
func ExtendedDouble(f float64) Num {
	if math.IsInf(f, 0) {
		return Num{digits: binaryDigits, f: f}
	}
	return Double(f)
}

// SubExact 用十进制精确相减，结果精度至少为默认精度。用于需要保留全部差值位数的研究报告。
func (x Num) SubExact(y Num) Num {
	if x.IsDouble() {
		x = x.WithPrecision(17)
	}
	if y.IsDouble() {
		y = y.WithPrecision(17)
	}
	if x.IsNaN() || y.IsNaN() {
		return NaN()
	}
	d := x.d.Sub(y.d)
	return Num{d: d, digits: max(defaultDigits, int32(d.NumDigits()))}
}

// Midpoint 对十进制数保留两个半价的完整精度，相加后才舍入。
// 浮点数优先先求和，以免极小值折半时下溢，只有和溢出时才分别折半。
func (x Num) Midpoint(y Num, minimumPrecision int32) Num {
	if x.nan || y.nan {
		return NaN()
	}
	if x.IsDouble() || y.IsDouble() {
		a, b := x.Float64(), y.Float64()
		if sum := a + b; !math.IsInf(sum, 0) {
			return Double(sum / 2)
		}
		return Double(a/2 + b/2)
	}
	half := decimal.New(5, -1)
	return rounded(x.d.Mul(half).Add(y.d.Mul(half)), max(x.Precision(), y.Precision(), minimumPrecision))
}
