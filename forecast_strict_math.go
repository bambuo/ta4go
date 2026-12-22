package ta

import "math"

// 本文件逐项移植 OpenJDK FdLibm.Cos、Sin 与 RemPio2 的算法。
// 每次乘加都通过 elliottStrictMul 保留 binary64 舍入边界，避免 Go 自动收缩为 FMA。

const (
	fdExpSignifBits = 0x7fffffff
	fdExpBits       = 0x7ff00000
)

func fdHighWord(value float64) int32 {
	return int32(uint32(math.Float64bits(value) >> 32))
}

func fdFromHighLow(high int32, low uint32) float64 {
	return math.Float64frombits(uint64(uint32(high))<<32 | uint64(low))
}

var fdNpio2HW = [...]int{
	0x3FF921FB, 0x400921FB, 0x4012D97C, 0x401921FB, 0x401F6A7A, 0x4022D97C,
	0x4025FDBB, 0x402921FB, 0x402C463A, 0x402F6A7A, 0x4031475C, 0x4032D97C,
	0x40346B9C, 0x4035FDBB, 0x40378FDB, 0x403921FB, 0x403AB41B, 0x403C463A,
	0x403DD85A, 0x403F6A7A, 0x40407E4C, 0x4041475C, 0x4042106C, 0x4042D97C,
	0x4043A28C, 0x40446B9C, 0x404534AC, 0x4045FDBB, 0x4046C6CB, 0x40478FDB,
	0x404858EB, 0x404921FB,
}

func fdRemainderPiOver2(x float64) (int, float64, float64) {
	const (
		invpio2 = 0x1.45f306dc9c883p-1
		pio2_1  = 0x1.921fb544p0
		pio2_1t = 0x1.0b4611a626331p-34
		pio2_2  = 0x1.0b4611a6p-34
		pio2_2t = 0x1.3198a2e037073p-69
		pio2_3  = 0x1.3198a2ep-69
		pio2_3t = 0x1.b839a252049c1p-104
	)
	hx := fdHighWord(x)
	ix := int(hx) & fdExpSignifBits
	if ix <= 0x3fe921fb {
		return 0, x, 0
	}
	if ix < 0x4002d97c {
		if hx > 0 {
			z := x - pio2_1
			if ix != 0x3ff921fb {
				y0 := z - pio2_1t
				y1 := (z - y0) - pio2_1t
				return 1, y0, y1
			}
			z -= pio2_2
			y0 := z - pio2_2t
			y1 := (z - y0) - pio2_2t
			return 1, y0, y1
		}
		z := x + pio2_1
		if ix != 0x3ff921fb {
			y0 := z + pio2_1t
			y1 := (z - y0) + pio2_1t
			return -1, y0, y1
		}
		z += pio2_2
		y0 := z + pio2_2t
		y1 := (z - y0) + pio2_2t
		return -1, y0, y1
	}
	if ix <= 0x413921fb {
		t := math.Abs(x)
		n := int(elliottStrictMul(t, invpio2) + 0.5)
		fn := float64(n)
		r := t - elliottStrictMul(fn, pio2_1)
		w := elliottStrictMul(fn, pio2_1t)
		y0 := r - w
		if !(n < len(fdNpio2HW)+1 && n >= 1 && ix != fdNpio2HW[n-1]) {
			j := ix >> 20
			i := j - int((uint64(math.Float64bits(y0))>>52)&0x7ff)
			if i > 16 {
				t = r
				w = elliottStrictMul(fn, pio2_2)
				r = t - w
				w = elliottStrictMul(fn, pio2_2t) - ((t - r) - w)
				y0 = r - w
				i = j - int((uint64(math.Float64bits(y0))>>52)&0x7ff)
				if i > 49 {
					t = r
					w = elliottStrictMul(fn, pio2_3)
					r = t - w
					w = elliottStrictMul(fn, pio2_3t) - ((t - r) - w)
					y0 = r - w
				}
			}
		}
		y1 := (r - y0) - w
		if hx < 0 {
			return -n, -y0, -y1
		}
		return n, y0, y1
	}
	// 实际蒙特卡洛输入位于 [0, 2π)，不会进入大参数归约；超出时保持标准余弦的有限回退。
	return 0, x, 0
}

func fdKernelCos(x, y float64) float64 {
	const (
		c1 = 0x1.555555555554cp-5
		c2 = -0x1.6c16c16c15177p-10
		c3 = 0x1.a01a019cb159p-16
		c4 = -0x1.27e4f809c52adp-22
		c5 = 0x1.1ee9ebdb4b1c4p-29
		c6 = -0x1.8fae9be8838d4p-37
	)
	ix := int(fdHighWord(x)) & fdExpSignifBits
	if ix < 0x3e400000 && int32(x) == 0 {
		return 1
	}
	z := elliottStrictMul(x, x)
	r := elliottStrictMul(z, c1+elliottStrictMul(z, c2+elliottStrictMul(z, c3+elliottStrictMul(z, c4+elliottStrictMul(z, c5+elliottStrictMul(z, c6))))))
	if ix < 0x3fd33333 {
		return 1 - (elliottStrictMul(0.5, z) - (elliottStrictMul(z, r) - elliottStrictMul(x, y)))
	}
	qx := 0.0
	if ix > 0x3fe90000 {
		qx = 0.28125
	} else {
		qx = fdFromHighLow(int32(ix-0x00200000), 0)
	}
	hz := elliottStrictMul(0.5, z) - qx
	a := 1 - qx
	return a - (hz - (elliottStrictMul(z, r) - elliottStrictMul(x, y)))
}

func fdKernelSin(x, y float64, iy int) float64 {
	const (
		s1 = -0x1.5555555555549p-3
		s2 = 0x1.111111110f8a6p-7
		s3 = -0x1.a01a019c161d5p-13
		s4 = 0x1.71de357b1fe7dp-19
		s5 = -0x1.ae5e68a2b9cebp-26
		s6 = 0x1.5d93a5acfd57cp-33
	)
	ix := int(fdHighWord(x)) & fdExpSignifBits
	if ix < 0x3e400000 && int32(x) == 0 {
		return x
	}
	z := elliottStrictMul(x, x)
	v := elliottStrictMul(z, x)
	r := s2 + elliottStrictMul(z, s3+elliottStrictMul(z, s4+elliottStrictMul(z, s5+elliottStrictMul(z, s6))))
	if iy == 0 {
		return x + elliottStrictMul(v, s1+elliottStrictMul(z, r))
	}
	nested := elliottStrictMul(0.5, y) - elliottStrictMul(v, r)
	inner := (elliottStrictMul(z, nested) - y) - elliottStrictMul(v, s1)
	return x - inner
}

func monteCarloStrictCos(x float64) float64 {
	ix := int(fdHighWord(x)) & fdExpSignifBits
	if ix <= 0x3fe921fb {
		return fdKernelCos(x, 0)
	}
	if ix >= fdExpBits {
		return math.NaN()
	}
	if ix > 0x413921fb {
		return math.Cos(x)
	}
	n, y0, y1 := fdRemainderPiOver2(x)
	switch n & 3 {
	case 0:
		return fdKernelCos(y0, y1)
	case 1:
		return -fdKernelSin(y0, y1, 1)
	case 2:
		return -fdKernelCos(y0, y1)
	default:
		return fdKernelSin(y0, y1, 1)
	}
}

func monteCarloStrictLog(x float64) float64 {
	const (
		ln2Hi = 0x1.62e42feep-1
		ln2Lo = 0x1.a39ef35793c76p-33
		lg1   = 0x1.5555555555593p-1
		lg2   = 0x1.999999997fa04p-2
		lg3   = 0x1.2492494229359p-2
		lg4   = 0x1.c71c51d8e78afp-3
		lg5   = 0x1.7466496cb03dep-3
		lg6   = 0x1.39a09d078c69fp-3
		lg7   = 0x1.2f112df3e5244p-3
	)
	bits := math.Float64bits(x)
	hx := int32(uint32(bits >> 32))
	lx := uint32(bits)
	k := 0
	if hx < 0x00100000 {
		if (uint32(hx)&fdExpSignifBits)|lx == 0 {
			return math.Inf(-1)
		}
		if hx < 0 {
			return math.NaN()
		}
		k -= 54
		x *= 0x1p54
		hx = fdHighWord(x)
	}
	if hx >= fdExpBits {
		return x + x
	}
	k += int(hx>>20) - 1023
	hx &= 0x000fffff
	i := int(hx+0x95f64) & 0x100000
	x = fdFromHighLow(hx|int32(i^0x3ff00000), lx)
	k += i >> 20
	f := x - 1
	if (0x000fffff & (2 + int(hx))) < 3 {
		if f == 0 {
			if k == 0 {
				return 0
			}
			dk := float64(k)
			return elliottStrictMul(dk, ln2Hi) + elliottStrictMul(dk, ln2Lo)
		}
		inner := 0.5 - elliottStrictMul(0.33333333333333333, f)
		r := elliottStrictMul(elliottStrictMul(f, f), inner)
		if k == 0 {
			return f - r
		}
		dk := float64(k)
		return elliottStrictMul(dk, ln2Hi) - ((r - elliottStrictMul(dk, ln2Lo)) - f)
	}
	s := f / (2 + f)
	dk := float64(k)
	z := elliottStrictMul(s, s)
	i = int(hx) - 0x6147a
	w := elliottStrictMul(z, z)
	j := 0x6b851 - int(hx)
	t1 := elliottStrictMul(w, lg2+elliottStrictMul(w, lg4+elliottStrictMul(w, lg6)))
	t2 := elliottStrictMul(z, lg1+elliottStrictMul(w, lg3+elliottStrictMul(w, lg5+elliottStrictMul(w, lg7))))
	i |= j
	r := t2 + t1
	if i > 0 {
		hfsq := elliottStrictMul(0.5, elliottStrictMul(f, f))
		if k == 0 {
			return f - (hfsq - elliottStrictMul(s, hfsq+r))
		}
		return elliottStrictMul(dk, ln2Hi) - ((hfsq - (elliottStrictMul(s, hfsq+r) + elliottStrictMul(dk, ln2Lo))) - f)
	}
	if k == 0 {
		return f - elliottStrictMul(s, f-r)
	}
	return elliottStrictMul(dk, ln2Hi) - ((elliottStrictMul(s, f-r) - elliottStrictMul(dk, ln2Lo)) - f)
}
