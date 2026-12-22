package ta

import (
	"math"
	"math/big"

	"github.com/biuware/ta4go/num"
)

func checkPair(x, y Indicator, n int) {
	if x.series != y.series {
		panic("相关指标必须来自同一行情序列")
	}
	if n < 2 || n > 10_000_000 {
		panic("相关窗口长度必须在 2 到 10000000 之间")
	}
}

func finitePair(a, b []num.Num) bool {
	for j, v := range a {
		if v.IsNaN() || b[j].IsNaN() {
			return false
		}
	}
	return true
}

func (x Indicator) paired(y Indicator, n int, calc func([]num.Num, []num.Num) num.Num) Indicator {
	checkPair(x, y, n)
	return x.series.afterWarmup(max(x.unstable, y.unstable)+n-1, func(i int) num.Num {
		a, b := x.values[i-n+1:i+1], y.values[i-n+1:i+1]
		if !finitePair(a, b) {
			return num.NaN()
		}
		return calc(a, b)
	})
}

// Covariance 使用总体分母。均值乘积接近乘积均值时，以窗口首值为基准重新累计。
func (x Indicator) Covariance(y Indicator, n int) Indicator {
	n = max(1, n)
	if y.series.Len() < x.series.Len() {
		panic("协方差的第二个序列长度不足")
	}
	warm := max(x.unstable, y.unstable) + n - 1
	var product, a, b Indicator
	if x.series == y.series && n > 1 {
		product = x.combine(y, num.Num.Mul).SMA(n)
		a, b = x.SMA(n), y.SMA(n)
	}
	result := x.series.Map(warm, func(i int, _ Bar) num.Num {
		if product.series != nil && rollingSupported(x.Value(i)) {
			p, q := product.Value(i), a.Value(i).Mul(b.Value(i))
			d := p.Sub(q)
			if p.Abs().Max(q.Abs()).Div(cancellationFactor).Less(d.Abs()) {
				return d
			}
		}
		start := max(0, i-n+1)
		return centeredCovariance(x.values[start:i+1], y.values[start:i+1])
	})
	return indicatorWithOrderedDescriptor(result, "CovarianceIndicator", []ComponentParameter{{"barCount", n}}, x.serializationChild(), y.serializationChild())
}

const minNormal = 0x1p-1022

func centeredCovariance(x, y []num.Num) num.Num {
	if !finitePair(x, y) {
		return num.NaN()
	}
	var mx, my, total num.Num
	for j := 1; j < len(x); j++ {
		a, b := x[j].Sub(x[0]), y[j].Sub(y[0])
		dx, dy := a.Sub(mx), b.Sub(my)
		count := num.Int(int64(j + 1))
		ix, iy := dx.Div(count), dy.Div(count)
		if x[0].IsDouble() && (ix.IsNaN() || iy.IsNaN() || math.Abs(ix.Float64()) < minNormal && !ix.Mul(count).Equal(dx) || math.Abs(iy.Float64()) < minNormal && !iy.Mul(count).Equal(dy)) {
			return binaryCovariance(x, y)
		}
		mx, my = mx.Add(ix), my.Add(iy)
		total = total.Add(dx.Mul(b.Sub(my)))
	}
	result := total.Div(num.Int(int64(len(x))))
	if x[0].IsDouble() && (result.IsNaN() || math.Abs(result.Float64()) < minNormal) {
		return binaryCovariance(x, y)
	}
	return result
}

// 二进制次正规数可能在乘法阶段下溢，先按精确分数求和，最终只舍入一次。
func binaryCovariance(x, y []num.Num) num.Num {
	var sx, sy, xy big.Rat
	for i, v := range x {
		a, b := new(big.Rat).SetFloat64(v.Float64()), new(big.Rat).SetFloat64(y[i].Float64())
		sx.Add(&sx, a)
		sy.Add(&sy, b)
		xy.Add(&xy, a.Mul(a, b))
	}
	size := big.NewRat(int64(len(x)), 1)
	xy.Mul(&xy, size).Sub(&xy, sx.Mul(&sx, &sy))
	value, _ := xy.Quo(&xy, size.Mul(size, size)).Float64()
	return num.Double(value)
}

func (x Indicator) CorrelationCoefficient(y Indicator, n int, kind SampleType) Indicator {
	n = max(1, n)
	cov := x.Covariance(y, n)
	a, b := x.Variance(n, kind), y.Variance(n, kind)
	result := x.series.Map(cov.unstable, func(i int, _ Bar) num.Num {
		c := cov.Value(i)
		if size := min(n, i+1); kind == Sample && size > 1 {
			c = c.Mul(num.Int(int64(size))).Div(num.Int(int64(size - 1)))
		}
		vx, vy := a.Value(i), b.Value(i)
		product := vx.Mul(vy)
		if vx.IsDouble() && (product.IsNaN() || math.Abs(product.Float64()) < minNormal) && num.Int(0).Less(vx) && num.Int(0).Less(vy) {
			return c.Div(vx.Sqrt().Mul(vy.Sqrt()))
		}
		return c.Div(product.Sqrt())
	})
	return indicatorWithOrderedDescriptor(result, "CorrelationCoefficientIndicator", []ComponentParameter{{"barCount", n}, {"sampleType", sampleTypeName(kind)}}, x.serializationChild(), y.serializationChild())
}

// PearsonCorrelation 在预热期按完整窗口长度归一化。
func (x Indicator) PearsonCorrelation(y Indicator, n int) Indicator {
	checkPeriod(n)
	if y.series.Len() < x.series.Len() {
		panic("皮尔森相关的第二个序列长度不足")
	}
	var sums pearsonSums
	updates := n
	result := x.series.Map(max(x.unstable, y.unstable)+n-1, func(i int, _ Bar) num.Num {
		v := x.Value(i)
		count := v.FromFloat(float64(n))
		if n > 1 && updates < n && x.series == y.series && rollingSupported(v) {
			ok := i < n || sums.adjust(x.Value(i-n), y.Value(i-n), true)
			if ok && sums.adjust(v, y.Value(i), false) {
				if r, stable := sums.result(count); stable {
					updates++
					return r
				}
			}
		}
		sums = pearsonSums{}
		for j := max(0, i-n+1); j <= i; j++ {
			for k, t := range pairTerms(x.Value(j), y.Value(j)) {
				sums[k] = sums[k].Add(t)
			}
		}
		updates = 0
		r, _ := sums.result(count)
		return r
	})
	return indicatorWithOrderedDescriptor(result, "PearsonCorrelationIndicator", []ComponentParameter{{"barCount", n}}, x.serializationChild(), y.serializationChild())
}

type pearsonSums [5]num.Num

var pearsonThreshold = num.Int(1_000_000_000)

func pairTerms(a, b num.Num) pearsonSums { return pearsonSums{a, b, a.Mul(a), b.Mul(b), a.Mul(b)} }

func (s *pearsonSums) adjust(a, b num.Num, remove bool) bool {
	for j, t := range pairTerms(a, b) {
		old := s[j]
		if remove {
			t = t.Negate()
		}
		next := old.Add(t)
		if next.IsNaN() || (!old.IsZero() && !t.IsZero() && old.Less(num.Int(0)) != t.Less(num.Int(0)) && atMost(next.Abs(), old.Abs().Max(t.Abs()).Div(pearsonThreshold))) {
			return false
		}
		s[j] = next
	}
	return true
}

func (s pearsonSums) result(count num.Num) (num.Num, bool) {
	terms := [3]num.Num{s[0].Mul(s[0]), s[1].Mul(s[1]), s[0].Mul(s[1])}
	stable := true
	for j, product := range terms {
		a := s[j+2].Mul(count)
		terms[j] = a.Sub(product)
		if !a.Abs().Div(pearsonThreshold).Less(terms[j].Abs()) {
			stable = false
		}
	}
	product := terms[0].Mul(terms[1])
	if !num.Int(0).Less(product) {
		return num.NaN(), stable && !product.IsNaN()
	}
	return terms[2].Div(product.Sqrt()), stable
}

// 滞后和秩相关先缩放到单位区间附近，再减去首点和平均偏移。
func centeredValues(values []num.Num) []num.Num {
	var scale num.Num
	for _, v := range values {
		scale = scale.Max(v.Abs())
	}
	if scale.IsZero() || scale.IsNaN() {
		return nil
	}
	anchor := values[0].Div(scale)
	deltas := make([]num.Num, len(values))
	var sum num.Num
	for j, v := range values {
		deltas[j] = v.Div(scale).Sub(anchor)
		sum = sum.Add(deltas[j])
	}
	mean := sum.Div(num.Int(int64(len(values))))
	for j, d := range deltas {
		deltas[j] = d.Sub(mean)
	}
	return deltas
}

type pairedMoments struct{ xx, yy, xy num.Num }

func (p *pairedMoments) add(x, y num.Num) {
	p.xx = p.xx.Add(x.Mul(x))
	p.yy = p.yy.Add(y.Mul(y))
	p.xy = p.xy.Add(x.Mul(y))
}

func scaledPearson(x, y []num.Num) num.Num {
	if len(x) < 2 {
		return num.NaN()
	}
	a, b := centeredValues(x), centeredValues(y)
	if a == nil || b == nil {
		return num.NaN()
	}
	var p pairedMoments
	for i, v := range a {
		p.add(v, b[i])
	}
	return p.xy.Div(p.xx.Mul(p.yy).Sqrt())
}

func (x Indicator) RegimeCorrelation(y Indicator, active Values[bool], n int) Indicator {
	checkPair(x, y, n)
	if active.series != x.series {
		panic("状态信号必须与指标来自同一序列")
	}
	result := x.series.afterWarmup(max(x.unstable, y.unstable, active.unstable)+n-1, func(i int) num.Num {
		var a, b []num.Num
		for j := i - n + 1; j <= i; j++ {
			if active.Value(j) && !x.Value(j).IsNaN() && !y.Value(j).IsNaN() {
				a = append(a, x.Value(j))
				b = append(b, y.Value(j))
			}
		}
		return scaledPearson(a, b)
	})
	return indicatorWithOrderedDescriptor(result, "RegimeSegmentedCorrelationIndicator", []ComponentParameter{{"barCount", n}},
		x.serializationChild(), y.serializationChild(), active.serializationChild())
}
