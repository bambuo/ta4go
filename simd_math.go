//go:build goexperiment.simd

package ta

import (
	"math"
	"simd"
)

// 本文件提供 LPPLS、在线变点等 float64 热循环使用的可移植 SIMD 数学原语。
// Go 1.27 的可移植 simd 包只提供基本算术与 Sqrt，这里按 Go 标准库
// （FreeBSD msun / Cephes）的算法逐项移植 log、exp、sin/cos，并保持
// 与标量实现同等的精度（约 1 ulp）和跨平台确定性。

const simdMathFloorMagic = 0x1.8p52

// simdVecFloorPositive 返回非负有限输入（小于 2^51）的向下取整。
// 与 monteCarloKernelSIMDFloorPositive 等价，供通用数学原语复用。
func simdVecFloorPositive(y simd.Float64s) simd.Float64s {
	b := simd.BroadcastFloat64s
	magic := b(simdMathFloorMagic)
	rounded := y.Add(magic).Sub(magic)
	return rounded.Sub(b(1)).IfElse(rounded.Greater(y), rounded)
}

// simdVecLogPositive 是 Go math.log（FreeBSD msun e_log.c）的向量化移植，
// 输入域为 (0, +∞) 的有限数；0 返回 -Inf。
func simdVecLogPositive(x simd.Float64s) simd.Float64s {
	const (
		ln2Hi = 6.93147180369123816490e-01
		ln2Lo = 1.90821492927058770002e-10
		l1    = 6.666666666666735130e-01
		l2    = 3.999999999940941908e-01
		l3    = 2.857142874366239149e-01
		l4    = 2.222219843214978396e-01
		l5    = 1.818357216161805012e-01
		l6    = 1.531383769920937332e-01
		l7    = 1.479819860511658591e-01
	)
	b := simd.BroadcastFloat64s
	u := simd.BroadcastUint64s
	i := simd.BroadcastInt64s
	bits := x.ToBits()
	expField := bits.ShiftAllRight(52).And(u(0x7ff))
	subnormal := expField.Equal(u(0))
	xScaled := x.Mul(b(0x1p54).IfElse(subnormal, b(1)))
	bits = xScaled.ToBits()
	expField = bits.ShiftAllRight(52).And(u(0x7ff))
	f1 := bits.And(u(0x000fffffffffffff)).Or(u(0x3fe0000000000000)).BitsToFloat64()
	ki := expField.BitsToInt64().Sub(i(1022)).Sub(i(54).IfElse(subnormal, i(0)))
	small := f1.Less(b(0x1.6a09e667f3bccp-1))
	f1 = f1.Mul(b(2).IfElse(small, b(1)))
	ki = ki.Sub(i(1).IfElse(small, i(0)))
	f := f1.Sub(b(1))
	k := monteCarloKernelSIMDIntToFloat(ki)
	s := f.Div(b(2).Add(f))
	s2 := s.Mul(s)
	s4 := s2.Mul(s2)
	t1 := s2.Mul(b(l1).Add(s4.Mul(b(l3).Add(s4.Mul(b(l5).Add(s4.Mul(b(l7))))))))
	t2 := s4.Mul(b(l2).Add(s4.Mul(b(l4).Add(s4.Mul(b(l6))))))
	r := t1.Add(t2)
	hfsq := b(0.5).Mul(f).Mul(f)
	inner := hfsq.Sub(s.Mul(hfsq.Add(r)).Add(k.Mul(b(ln2Lo)))).Sub(f)
	res := k.Mul(b(ln2Hi)).Sub(inner)
	zero := bits.And(u(0x7fffffffffffffff)).Equal(u(0))
	return b(math.Inf(-1)).IfElse(zero, res)
}

// simdVecExp 是 Go math.exp（FreeBSD msun e_exp.c）的向量化移植。
func simdVecExp(x simd.Float64s) simd.Float64s {
	const (
		ln2Hi = 0x1.62e42fee00000p-1
		ln2Lo = 0x1.a39ef35793c76p-33
		log2e = 1.44269504088896338700e+00

		overflow  = 7.09782712893383973096e+02
		underflow = -7.45133219101941108420e+02

		p1 = 1.66666666666666657415e-01
		p2 = -2.77777777770155933842e-03
		p3 = 6.61375632143793436117e-05
		p4 = -1.65339022054652515390e-06
		p5 = 4.13813679705723846039e-08
	)
	b := simd.BroadcastFloat64s
	u := simd.BroadcastUint64s
	ln2HiV := b(ln2Hi)
	ln2LoV := b(ln2Lo)
	// 参数归约：k 取 log2e*x 的最近整数；魔数加法同时给出 k 的整数值与位模式。
	y := b(log2e).Mul(x)
	factored := y.Add(b(simdMathFloorMagic))
	kf := factored.Sub(b(simdMathFloorMagic))
	kBits := factored.ToBits().Sub(u(0x4338000000000000))
	hi := x.Sub(kf.Mul(ln2HiV))
	lo := kf.Mul(ln2LoV)
	r := hi.Sub(lo)
	t := r.Mul(r)
	p := b(p5)
	p = p.Mul(t).Add(b(p4))
	p = p.Mul(t).Add(b(p3))
	p = p.Mul(t).Add(b(p2))
	p = p.Mul(t).Add(b(p1))
	c := r.Sub(t.Mul(p))
	base := b(1).Sub(lo.Sub(r.Mul(c).Div(b(2).Sub(c))).Sub(hi))

	normal := kBits.Add(u(1023)).ShiftAllLeft(52).BitsToFloat64()
	// 次正规区（k < -1022）：先乘 2^(k+1022) 再乘 2^-1022。
	subScale := kBits.Add(u(2045)).ShiftAllLeft(52).BitsToFloat64().Mul(b(0x1p-1022))
	subnormalResult := base.Mul(subScale)
	// k == 1024 时 2^1024 溢出为 Inf，先乘 2 再乘 2^1023 保持正确舍入。
	bigScale := base.Mul(b(2)).Mul(b(0x1p1023))
	scaled := base.Mul(normal)
	scaled = subnormalResult.IfElse(kBits.BitsToInt64().Less(i64(-1022)), scaled)
	scaled = bigScale.IfElse(kBits.Equal(u(1024)), scaled)

	// 特殊值：Go exp 的判定顺序。
	isNaN := x.NotEqual(x)
	over := x.Greater(b(overflow))
	under := x.Less(b(underflow))
	res := scaled
	res = b(math.Inf(1)).IfElse(over, res)
	res = b(0).IfElse(under, res)
	res = x.IfElse(isNaN, res)
	return res
}

// simdVecSinCos 返回 sin(x) 与 cos(x)。输入需满足 |x| < 2^29（LPPLS 相位域）。
// 算法与 Go math/sin.go 的 Cephes 实现一致。
func simdVecSinCos(x simd.Float64s) (simd.Float64s, simd.Float64s) {
	const (
		pi4A = 7.85398125648498535156e-1
		pi4B = 3.77489470793079817668e-8
		pi4C = 2.69515142907905952645e-15
		sin0 = 1.58962301576546568060e-10
		sin1 = -2.50507477628578072866e-8
		sin2 = 2.75573136213857245213e-6
		sin3 = -1.98412698295895385996e-4
		sin4 = 8.33333333332211858878e-3
		sin5 = -1.66666666666666307295e-1
		cos0 = -1.13585365213876817300e-11
		cos1 = 2.08757008419747316778e-9
		cos2 = -2.75573141792967388112e-7
		cos3 = 2.48015872888517045348e-5
		cos4 = -1.38888888888730564116e-3
		cos5 = 4.16666666666665929218e-2
	)
	b := simd.BroadcastFloat64s
	u := simd.BroadcastUint64s
	ax := x.Abs()
	t := ax.Mul(b(4 / math.Pi))
	yf := simdVecFloorPositive(t)
	// yf 为 [0, 2^51) 内的非负整数，加魔数后尾数低位即 j。
	jBits := yf.Add(b(simdMathFloorMagic)).ToBits().Sub(u(0x4338000000000000))
	odd := jBits.And(u(1)).Equal(u(1))
	jBits = jBits.Add(u(1)).IfElse(odd, jBits)
	yf = yf.Add(b(1)).IfElse(odd, yf)
	j := jBits.And(u(7))
	z := ax.Sub(yf.Mul(b(pi4A))).Sub(yf.Mul(b(pi4B))).Sub(yf.Mul(b(pi4C)))
	zz := z.Mul(z)
	pSin := b(sin0)
	pSin = pSin.Mul(zz).Add(b(sin1))
	pSin = pSin.Mul(zz).Add(b(sin2))
	pSin = pSin.Mul(zz).Add(b(sin3))
	pSin = pSin.Mul(zz).Add(b(sin4))
	pSin = pSin.Mul(zz).Add(b(sin5))
	sinPoly := z.Add(z.Mul(zz).Mul(pSin))
	pCos := b(cos0)
	pCos = pCos.Mul(zz).Add(b(cos1))
	pCos = pCos.Mul(zz).Add(b(cos2))
	pCos = pCos.Mul(zz).Add(b(cos3))
	pCos = pCos.Mul(zz).Add(b(cos4))
	pCos = pCos.Mul(zz).Add(b(cos5))
	zzzz := zz.Mul(zz)
	cosPoly := b(1).Sub(b(0.5).Mul(zz)).Add(zzzz.Mul(pCos))

	gt3 := j.Greater(u(3))
	j4 := j.Sub(u(4)).IfElse(gt3, j)
	is12 := j4.Equal(u(1)).Or(j4.Equal(u(2)))

	sinRes := cosPoly.IfElse(is12, sinPoly)
	sinRes = sinRes.Neg().IfElse(x.Less(b(0)), sinRes)
	sinRes = sinRes.Neg().IfElse(gt3, sinRes)

	cosRes := sinPoly.IfElse(is12, cosPoly)
	cosRes = cosRes.Neg().IfElse(gt3, cosRes)
	cosRes = cosRes.Neg().IfElse(j4.Greater(u(1)), cosRes)

	// ±0 的精确语义：sin(±0) = ±0，cos(±0) = 1。
	zero := ax.Equal(b(0))
	sinRes = x.IfElse(zero, sinRes)
	cosRes = b(1).IfElse(zero, cosRes)
	return sinRes, cosRes
}

// simdVecPowPositive 计算 x^y，输入 x > 0；用于 LPPL 基函数的幂次。
func simdVecPowPositive(x, y simd.Float64s) simd.Float64s {
	return simdVecExp(y.Mul(simdVecLogPositive(x)))
}

// i64 仅用于构造向量比较常量。
func i64(value int64) simd.Int64s { return simd.BroadcastInt64s(value) }
