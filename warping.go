package ta

import (
	"math"

	"github.com/biuware/ta4go/num"
)

// DTWConfig 的零值限制到主对角线，使用原值和绝对距离并返回路径总成本。
type DTWConfig struct {
	Radius                                           int
	Unrestricted, Standardize, Squared, ByPathLength bool
}

func ShapeComparison(radius int) DTWConfig {
	return DTWConfig{Radius: radius, Standardize: true, Squared: true, ByPathLength: true}
}

func standardizeSequence(values []num.Num) []num.Num {
	centered := centeredValues(values)
	if centered == nil {
		zeros := make([]num.Num, len(values))
		for i := range zeros {
			zeros[i] = values[0].FromFloat(0)
		}
		return zeros
	}
	var squares num.Num
	for _, v := range centered {
		squares = squares.Add(v.Mul(v))
	}
	sd := squares.Div(num.Int(int64(len(values)))).Sqrt()
	for j, v := range centered {
		if sd.IsZero() {
			centered[j] = v.FromFloat(0)
		} else {
			centered[j] = v.Div(sd)
		}
	}
	return centered
}

// 路径总成本按二的幂缩放，避免浮点累计溢出而平均成本仍可表示。
type pathCost struct {
	total            num.Num
	exponent, length int
}

func (p pathCost) scaled(exponent int) num.Num {
	if p.exponent == exponent {
		return p.total
	}
	shift := exponent - p.exponent
	v := math.Ldexp(p.total.Float64(), -min(1023, shift))
	return num.Double(math.Ldexp(v, -max(0, shift-1023)))
}

func (p pathCost) better(q pathCost) bool {
	if p.length == 0 || p.total.IsNaN() {
		return false
	}
	if q.length == 0 || q.total.IsNaN() {
		return true
	}
	if p.total.IsZero() != q.total.IsZero() {
		return p.total.IsZero()
	}
	exponent := max(p.exponent, q.exponent)
	a, b := p.scaled(exponent), q.scaled(exponent)
	return a.Less(b) || a.Equal(b) && p.length < q.length
}

func (cfg DTWConfig) extend(p pathCost, a, b num.Num) pathCost {
	delta := a.Sub(b)
	cost := pathCost{total: delta.Abs(), length: 1}
	if cfg.Squared {
		cost.total = delta.Mul(delta)
		if cost.total.IsZero() && !delta.IsZero() {
			cost.total = num.NaN()
		}
		if cfg.ByPathLength && cost.total.IsNaN() && delta.IsDouble() && !delta.IsZero() {
			m, e := math.Frexp(delta.Float64())
			cost.total = num.Double((2 * m) * (2 * m))
			cost.exponent = 2 * (e - 1)
		}
	} else if cfg.ByPathLength && delta.IsNaN() && a.IsDouble() && b.IsDouble() {
		cost.total = num.Double(math.Abs(a.Float64())/2 + math.Abs(b.Float64())/2)
		cost.exponent = 1
	}
	if p.length == 0 {
		return cost
	}
	e := max(p.exponent, cost.exponent)
	left, right := p.scaled(e), cost.scaled(e)
	if cfg.ByPathLength && left.IsDouble() && left.Float64() > math.MaxFloat64-right.Float64() {
		left, right = num.Double(left.Float64()/2), num.Double(right.Float64()/2)
		e++
	}
	return pathCost{left.Add(right), e, p.length + 1}
}

// DynamicTimeWarping 按累计成本选路径，成本相同优先短路径，最后才按路径长度归一化。
func (x Indicator) DynamicTimeWarping(y Indicator, n int, cfg DTWConfig) Indicator {
	result := x.paired(y, n, cfg.distance(n))
	normalization := "NONE"
	if cfg.Standardize {
		normalization = "Z_SCORE"
	}
	localDistance := "ABSOLUTE"
	if cfg.Squared {
		localDistance = "SQUARED"
	}
	pathNormalization := "NONE"
	if cfg.ByPathLength {
		pathNormalization = "BY_PATH_LENGTH"
	}
	return indicatorWithOrderedDescriptor(result, "DynamicTimeWarpingDistanceIndicator", []ComponentParameter{
		{"barCount", n}, {"normalization", normalization}, {"localDistance", localDistance},
		{"radius", cfg.Radius}, {"unconstrained", cfg.Unrestricted}, {"pathCostNormalization", pathNormalization},
	}, x.serializationChild(), y.serializationChild())
}

func (cfg DTWConfig) distance(n int) func([]num.Num, []num.Num) num.Num {
	if n > 1_000_000 || cfg.Radius < 0 || cfg.Unrestricted && cfg.Radius != 0 {
		panic("动态时间规整窗口或半径无效")
	}
	radius := min(n, cfg.Radius)
	if cfg.Unrestricted {
		radius = n
	}
	return func(a, b []num.Num) num.Num {
		if cfg.Standardize {
			a, b = standardizeSequence(a), standardizeSequence(b)
		}
		previous, current := make([]pathCost, n+2), make([]pathCost, n+2)
		for row, v := range a {
			first, last := max(0, row-radius)+1, min(n, row+radius+1)
			current[first-1], current[last+1] = pathCost{}, pathCost{}
			for j := first; j <= last; j++ {
				best := previous[j-1]
				if previous[j].better(best) {
					best = previous[j]
				}
				if current[j-1].better(best) {
					best = current[j-1]
				}
				if (best.length == 0 || best.total.IsNaN()) && (row != 0 || j != 1) {
					current[j] = pathCost{}
					continue
				}
				current[j] = cfg.extend(best, v, b[j-1])
			}
			current, previous = previous, current
		}
		result := previous[n]
		if result.length == 0 {
			return num.NaN()
		}
		if !cfg.ByPathLength {
			return result.total
		}
		mean := result.total.Div(num.Int(int64(result.length)))
		if result.exponent > 0 {
			mean = num.Double(math.Ldexp(mean.Float64(), result.exponent))
		}
		if mean.IsZero() && !result.total.IsZero() {
			return num.NaN()
		}
		return mean
	}
}
