package ta

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/shopspring/decimal"
)

// ParameterDomain 惰性生成域内的规范值。网格按声明顺序枚举，最后一个参数变化最快。
type ParameterDomain struct {
	name, spec string
	size       int
	value      func(int) string
	canonical  func(string) string
	axis       *numericAxis
}

func prefixed(value string) string {
	return strconv.Itoa(len(utf16.Encode([]rune(value)))) + ":" + value
}
func domainName(name string) string {
	if strings.TrimSpace(name) == "" {
		panic("参数名不能为空")
	}
	return prefixed(name)
}

func IntegerDomain(name string, from, to, step int) ParameterDomain {
	if from < math.MinInt32 || to > math.MaxInt32 || step <= 0 || step > math.MaxInt32 || from > to {
		panic("整数参数范围或步长无效")
	}
	n := (int64(to)-int64(from))/int64(step) + 1
	if n > math.MaxInt32 {
		panic("整数参数数量超过上限")
	}
	return ParameterDomain{name, fmt.Sprintf("integer:%s:%d:%d:%d", domainName(name), from, to, step), int(n),
		func(i int) string { return strconv.Itoa(from + i*step) },
		func(raw string) string {
			v, err := strconv.Atoi(raw)
			if err == nil && v >= from && v <= to && (v-from)%step == 0 {
				return strconv.Itoa(v)
			}
			return raw
		}, &numericAxis{lower: float64(from), upper: float64(to), step: float64(step)}}
}

func decimalText(x float64) string {
	if x == 0 {
		return "0"
	}
	return strconv.FormatFloat(x, 'f', -1, 64)
}

func DecimalDomain(name string, from, to, step float64) ParameterDomain {
	if !(from <= to && step > 0) || math.IsInf(from, 0) || math.IsInf(to, 0) || math.IsInf(step, 0) {
		panic("小数参数范围或步长无效")
	}
	start, delta := decimal.NewFromFloat(from), decimal.NewFromFloat(step)
	span := decimal.NewFromFloat(to).Sub(start)
	count, _ := span.QuoRem(delta, 0)
	if count.GreaterThan(decimal.NewFromInt(math.MaxInt32 - 1)) {
		panic("小数参数数量超过上限")
	}
	size := int(count.IntPart()) + 1
	at := func(i int) string {
		return decimalText(min(to, start.Add(delta.Mul(decimal.NewFromInt(int64(i)))).InexactFloat64()))
	}
	// 当步长小于浮点间距时，合并舍入到同一数值的相邻位置。
	largest := max(math.Abs(from), math.Abs(to))
	_, exp := math.Frexp(largest)
	spacing := max(math.SmallestNonzeroFloat64, math.Ldexp(1, exp-53))
	axis := &numericAxis{lower: from, upper: to, step: step}
	if step < spacing {
		if size > 100000 {
			panic("小数步长低于浮点间距且参数域过大")
		}
		values := make([]string, 0, size)
		for i := range size {
			v := at(i)
			if len(values) == 0 || values[len(values)-1] != v {
				values = append(values, v)
				x, _ := strconv.ParseFloat(v, 64)
				axis.distinct = append(axis.distinct, x)
			}
		}
		size = len(values)
		at = func(i int) string { return values[i] }
	}
	spec := "decimal:" + domainName(name) + ":" + decimalText(from) + ":" + decimalText(to) + ":" + decimalText(step)
	return ParameterDomain{name, spec, size, at, func(raw string) string {
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil || !(f >= from && f <= to) {
			return raw
		}
		lo, hi := 0, size
		for lo < hi {
			mid := (lo + hi) / 2
			x, _ := strconv.ParseFloat(at(mid), 64)
			if x < f {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		if lo < size && at(lo) == decimalText(f) {
			return at(lo)
		}
		return raw
	}, axis}
}

func BooleanDomain(name string) ParameterDomain {
	d := CategoricalDomain(name, "false", "true")
	d.spec = "bool:" + domainName(name)
	return d
}

func CategoricalDomain(name string, values ...string) ParameterDomain {
	if len(values) == 0 {
		panic("分类参数不能为空")
	}
	seen := make(map[string]bool)
	var spec strings.Builder
	spec.WriteString("categorical:" + domainName(name) + ":")
	for _, v := range values {
		if strings.TrimSpace(v) == "" || seen[v] {
			panic("分类参数含空值或重复项")
		}
		seen[v] = true
		spec.WriteString(prefixed(v) + ";")
	}
	values = slices.Clone(values)
	return ParameterDomain{name, spec.String(), len(values), func(i int) string { return values[i] }, func(v string) string { return v }, nil}
}

func (d ParameterDomain) Size() int { return d.size }
func (d ParameterDomain) ValueAt(i int) string {
	if i < 0 || i >= d.size {
		panic("参数索引越界")
	}
	return d.value(i)
}

type ParameterValue struct {
	Name, Value string
	Normalized  bool
	Note        string
}
type ParameterSet struct{ values []ParameterValue }

func (p ParameterSet) Values() []ParameterValue { return slices.Clone(p.values) }
func (p ParameterSet) Value(name string) string {
	for _, v := range p.values {
		if v.Name == name {
			return v.Value
		}
	}
	panic("未知参数 " + name)
}
func (p ParameterSet) Int(name string) int {
	v, err := strconv.ParseInt(p.Value(name), 10, 32)
	if err != nil {
		panic("参数不是整数 " + name)
	}
	return int(v)
}
func (p ParameterSet) Float(name string) float64 {
	v, err := strconv.ParseFloat(p.Value(name), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		panic("参数不是有限数值 " + name)
	}
	return v
}
func (p ParameterSet) Bool(name string) bool {
	switch p.Value(name) {
	case "true":
		return true
	case "false":
		return false
	}
	panic("参数不是布尔值 " + name)
}
func (p ParameterSet) RepairCount() int {
	count := 0
	for _, v := range p.values {
		if v.Normalized {
			count++
		}
	}
	return count
}

var escapeParameter = strings.NewReplacer("\\", "\\\\", "|", "\\|", "=", "\\=")

func (p ParameterSet) StableID() string {
	var b strings.Builder
	for i, v := range p.values {
		if i > 0 {
			b.WriteByte('|')
		}
		b.WriteString(escapeParameter.Replace(v.Name))
		b.WriteByte('=')
		b.WriteString(escapeParameter.Replace(v.Value))
	}
	return b.String()
}
