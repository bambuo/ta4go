package ta

import (
	"math"

	"github.com/biuware/ta4go/num"
)

// LSMA 按窗口内从一开始的横坐标回归，返回末点拟合值。
func (x Indicator) LSMA(n int) Indicator {
	total, weighted := x.RunningTotal(n), x.LWMA(n)
	result := x.series.afterWarmup(total.unstable, func(i int) num.Num {
		v := x.Value(i)
		count := v.FromFloat(float64(n))
		var sx, sxx, sy, sxy num.Num
		rebuild := n <= 1 || n > 10000 || !rollingSupported(v)
		if !rebuild {
			sx = v.FromFloat(float64(n * (n + 1) / 2))
			sxx = v.FromFloat(float64(n * (n + 1) * (2*n + 1) / 6))
			sy = total.Value(i)
			sxy = weighted.Value(i).Mul(sx)
			a, b := count.Mul(sxy), sx.Mul(sy)
			rebuild = !a.Abs().Max(b.Abs()).Div(cancellationFactor).Less(a.Sub(b).Abs())
		}
		if rebuild {
			sx, sxx, sy, sxy = num.Int(0), num.Int(0), num.Int(0), num.Int(0)
			for j, y := range x.values[i-n+1 : i+1] {
				k := v.FromFloat(float64(j + 1))
				sx = sx.Add(k)
				sxx = sxx.Add(k.Mul(k))
				sy = sy.Add(y)
				sxy = sxy.Add(k.Mul(y))
			}
		}
		denom := count.Mul(sxx).Sub(sx.Mul(sx))
		if denom.IsZero() {
			return v.FromFloat(0)
		}
		slope := count.Mul(sxy).Sub(sx.Mul(sy)).Div(denom)
		intercept := sy.Sub(slope.Mul(sx)).Div(count)
		return slope.Mul(count).Add(intercept)
	})
	return indicatorWithDescriptor(result, x, "LSMAIndicator", map[string]any{"barCount": n})
}

// SGMA 使用滑动窗口末端的 Savitzky-Golay 拟合值，不读取未来价格。
func (x Indicator) SGMA(n, order int) Indicator {
	if n < 1 || n > 10001 || n%2 == 0 || order < 0 || order > 32 || order >= n {
		panic("窗口必须为 1 至 10001 的奇数，阶数必须在 0 至 32 之间且小于窗口")
	}
	weights := endpointWeights(n, order+1)
	coeff := make([]num.Num, n)
	result := x.series.afterWarmup(x.unstable+n-1, func(i int) num.Num {
		if i == x.unstable+n-1 {
			for j, w := range weights {
				coeff[j] = x.Value(i).FromFloat(w)
			}
		}
		var sum num.Num
		for j, y := range x.values[i-n+1 : i+1] {
			sum = sum.Add(y.Mul(coeff[j]))
		}
		return sum
	})
	orderText := prototypeText(x, order)
	return indicatorWithOrderedDescriptor(result, "SGMAIndicator", []ComponentParameter{{"barCount", n}, {"polynomialOrder", orderText}}, x.serializationChild())
}

func prototypeText(x Indicator, order int) string {
	prototype := num.Int(0)
	if len(x.values) > 0 {
		prototype = x.Value(0)
	}
	return descriptorNumberText(prototype.FromFloat(float64(order)))
}

// 以勒让德多项式构造设计矩阵，用豪斯霍尔德反射进行 QR 分解。
// 显式 float64 转换保留乘法后的舍入，防止编译器融合乘加。
func endpointWeights(n, cols int) []float64 {
	weights := make([]float64, n)
	if cols == n {
		weights[n-1] = 1
		return weights
	}
	design := make([][]float64, cols)
	for j := range cols {
		design[j] = make([]float64, n)
	}
	for i := range n {
		t := float64(2*i-(n-1)) / float64(n-1)
		design[0][i] = 1
		if cols > 1 {
			design[1][i] = t
		}
		for j := 1; j+1 < cols; j++ {
			design[j+1][i] = (float64(float64(2*j+1)*t*design[j][i]) - float64(float64(j)*design[j-1][i])) / float64(j+1)
		}
	}
	diagonal := make([]float64, cols)
	for j, u := range design {
		var norm float64
		for _, v := range u[j:] {
			norm = columnNorm(norm, v)
		}
		if norm == 0 {
			panic("多项式设计矩阵秩不足")
		}
		if u[j] > 0 {
			norm = -norm
		}
		diagonal[j] = norm
		u[j] -= norm
		for _, v := range design[j+1:] {
			reflectVector(u[j:], v[j:])
		}
	}
	for j, u := range design {
		sum := 1.0
		for k := range j {
			sum -= float64(u[k] * weights[k])
		}
		weights[j] = sum / diagonal[j]
	}
	for j := cols - 1; j >= 0; j-- {
		reflectVector(design[j][j:], weights[j:])
	}
	return weights
}

func reflectVector(u, v []float64) {
	var norm, dot float64
	for i, x := range u {
		norm += float64(x * x)
		dot += float64(x * v[i])
	}
	scale := 2 * dot / norm
	for i, x := range u {
		v[i] -= float64(scale * x)
	}
}

// 矩阵元素已归一化。按高低位拆分顺序累加平方和，
// 避免范数的末位误差经 QR 分解放大后改变十进制权重。
func columnNorm(a, b float64) float64 {
	b = math.Abs(b)
	if a < b {
		a, b = b, a
	}
	if b == 0 || a > 0x1p60*b {
		return a + b
	}
	high := func(v float64) float64 { return math.Float64frombits(math.Float64bits(v) & 0xffffffff00000000) }
	d := a - b
	if d > b {
		h := high(a)
		return math.Sqrt(float64(h*h) + (float64(b*b) + float64((a-h)*(a+h))))
	}
	h, k := high(2*a), high(b)
	return math.Sqrt(float64(h*k) + (float64(d*d) + (float64(h*(b-k)) + float64((2*a-h)*b))))
}
