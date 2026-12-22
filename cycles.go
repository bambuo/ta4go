package ta

import (
	"math"
	"math/big"
	"strconv"

	"github.com/biuware/ta4go/num"
)

type poleFilter struct {
	values                            []num.Num
	sourceSeed                        bool
	inputStep, inputCurve, inputLevel num.Num
	outputStep, outputLevel           num.Num
}

func newPoleFilter(source Indicator, sourceSeed bool, b0, b1, b2, a1, a2 float64) poleFilter {
	prototype := source.series.Bar(0).Close
	zero := prototype.FromFloat(0)
	return poleFilter{
		values: make([]num.Num, source.series.Len()), sourceSeed: sourceSeed,
		inputStep: prototypeNumber(zero, b0), inputCurve: prototypeNumber(zero, b0+b1), inputLevel: prototypeNumber(zero, b0+b1+b2),
		outputStep: prototypeNumber(zero, a1-1), outputLevel: prototypeNumber(zero, a1-1+a2),
	}
}

// prototypeNumber 先把有限浮点数转为最短十进制表示，再按原型数值的精度舍入。
func prototypeNumber(prototype num.Num, value float64) num.Num {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return num.NaN()
	}
	if prototype.IsDouble() {
		return num.Double(value)
	}
	parsed, err := num.ParsePrecision(strconv.FormatFloat(value, 'g', -1, 64), prototype.Precision())
	if err != nil {
		return num.NaN()
	}
	return parsed
}

// 高阶精度计算后再回到双精度，贴近严格标准数学库对三角和指数函数的舍入。
// 输入仅来自周期滤波的有限区间，直接使用麦克劳林级数即可快速收敛。
func accurateCos(value float64) float64 {
	const precision = 256
	x := new(big.Float).SetPrec(precision).SetFloat64(value)
	x2 := new(big.Float).SetPrec(precision).Mul(x, x)
	sum := new(big.Float).SetPrec(precision).SetInt64(1)
	term := new(big.Float).SetPrec(precision).SetInt64(1)
	for n := 1; ; n++ {
		term.Mul(term, x2)
		term.Quo(term, new(big.Float).SetPrec(precision).SetInt64(int64((2*n-1)*(2*n))))
		term.Neg(term)
		next := new(big.Float).SetPrec(precision).Add(sum, term)
		if next.Cmp(sum) == 0 {
			break
		}
		sum = next
	}
	result, _ := sum.Float64()
	return result
}

func accurateSin(value float64) float64 {
	const precision = 256
	x := new(big.Float).SetPrec(precision).SetFloat64(value)
	x2 := new(big.Float).SetPrec(precision).Mul(x, x)
	sum := new(big.Float).SetPrec(precision).Set(x)
	term := new(big.Float).SetPrec(precision).Set(x)
	for n := 1; ; n++ {
		term.Mul(term, x2)
		term.Quo(term, new(big.Float).SetPrec(precision).SetInt64(int64((2*n)*(2*n+1))))
		term.Neg(term)
		next := new(big.Float).SetPrec(precision).Add(sum, term)
		if next.Cmp(sum) == 0 {
			break
		}
		sum = next
	}
	result, _ := sum.Float64()
	return result
}

func accurateExp(value float64) float64 {
	const precision = 256
	x := new(big.Float).SetPrec(precision).SetFloat64(value)
	sum := new(big.Float).SetPrec(precision).SetInt64(1)
	term := new(big.Float).SetPrec(precision).SetInt64(1)
	for n := 1; ; n++ {
		term.Mul(term, x)
		term.Quo(term, new(big.Float).SetPrec(precision).SetInt64(int64(n)))
		next := new(big.Float).SetPrec(precision).Add(sum, term)
		if next.Cmp(sum) == 0 {
			break
		}
		sum = next
	}
	result, _ := sum.Float64()
	return result
}

// stableDouble 阻止编译器把相邻乘加收缩为 FMA，确保双精度运算每一步都单独舍入。
//
//go:noinline
func stableDouble(value float64) float64 { return math.Float64frombits(math.Float64bits(value)) }

func (p *poleFilter) run(source Indicator, zero num.Num) {
	for i := range p.values {
		p.values[i] = num.NaN()
		current := source.Value(i)
		if !finiteNumber(current) {
			continue
		}
		seed := zero
		if p.sourceSeed {
			seed = current
		}
		if i < 2 {
			p.values[i] = seed
			continue
		}
		previousOutput, olderOutput := p.values[i-1], p.values[i-2]
		previousInput, olderInput := source.Value(i-1), source.Value(i-2)
		if !finiteNumber(previousOutput) || !finiteNumber(olderOutput) || !finiteNumber(previousInput) || !finiteNumber(olderInput) {
			p.values[i] = seed
			continue
		}
		change := p.inputStep.Mul(current.Sub(previousInput)).
			Add(p.inputCurve.Mul(previousInput.Sub(olderInput))).
			Add(p.inputLevel.Mul(olderInput)).
			Add(p.outputStep.Mul(previousOutput.Sub(olderOutput))).
			Add(p.outputLevel.Mul(olderOutput))
		value := previousOutput.Add(change)
		if finiteNumber(value) {
			p.values[i] = value
		}
	}
}

func rawSuperSmoother(source Indicator, period int) []num.Num {
	if source.series.Len() == 0 {
		return []num.Num{}
	}
	angle := stableDouble(math.Sqrt(2) * math.Pi / float64(period))
	a := stableDouble(accurateExp(-angle))
	c2 := stableDouble(2 * a * accurateCos(angle))
	c3 := stableDouble(-a * a)
	c1 := stableDouble(stableDouble(1-c2) - c3)
	filter := newPoleFilter(source, true, c1/2, c1/2, 0, c2, c3)
	filter.run(source, source.series.Bar(0).Close.FromFloat(0))
	return filter.values
}

func rawHighPass(source Indicator, period int) []num.Num {
	if source.series.Len() == 0 {
		return []num.Num{}
	}
	angle := stableDouble(2 * math.Pi * stableDouble(math.Sqrt(2)/2) / float64(period))
	cos := stableDouble(accurateCos(angle))
	alpha := stableDouble(stableDouble(stableDouble(cos+accurateSin(angle))-1) / cos)
	gain := stableDouble(stableDouble(1-stableDouble(alpha/2)) * stableDouble(1-stableDouble(alpha/2)))
	decay := stableDouble(1 - alpha)
	filter := newPoleFilter(source, false, gain, -2*gain, gain, 2*decay, -decay*decay)
	filter.run(source, source.series.Bar(0).Close.FromFloat(0))
	return filter.values
}

// SuperSmoother 是 Ehlers 二极点平滑滤波器，前若干根输出为 NaN。
func (x Indicator) SuperSmoother(period int) Indicator {
	if period < 2 {
		panic("超级平滑周期至少为二")
	}
	raw := rawSuperSmoother(x, period)
	unstable := x.unstable + period
	values := make([]num.Num, x.series.Len())
	for i := range values {
		values[i] = num.NaN()
		if i >= unstable {
			values[i] = raw[i]
		}
	}
	result := Indicator{series: x.series, values: values, unstable: unstable}
	return indicatorWithOrderedDescriptor(result, "SuperSmootherIndicator", []ComponentParameter{{"period", period}}, x.serializationChild())
}

// RoofingFilter 先用二极点高通去除长周期漂移，再用超级平滑器保留短周期分量。
func (x Indicator) RoofingFilter(highPassPeriod, lowPassPeriod int) Indicator {
	if highPassPeriod < 3 || lowPassPeriod < 2 || lowPassPeriod >= highPassPeriod {
		panic("屋顶滤波需要至少为三的高通周期，以及至少为二且更短的平滑周期")
	}
	intermediate := Indicator{series: x.series, values: rawHighPass(x, highPassPeriod), unstable: x.unstable}
	values := rawSuperSmoother(intermediate, lowPassPeriod)
	unstable := x.unstable + highPassPeriod + lowPassPeriod
	result := make([]num.Num, x.series.Len())
	for i := range result {
		result[i] = num.NaN()
		if i >= unstable {
			result[i] = values[i]
		}
	}
	filtered := Indicator{series: x.series, values: result, unstable: unstable}
	return indicatorWithOrderedDescriptor(filtered, "RoofingFilterIndicator", []ComponentParameter{
		{"highPassPeriod", highPassPeriod}, {"lowPassPeriod", lowPassPeriod},
	}, x.serializationChild())
}

// RoofingFilter 使用默认的高通四十八周期与低通十周期处理收盘价。
func (s *Series) RoofingFilter() Indicator { return s.Close().RoofingFilter(48, 10) }
