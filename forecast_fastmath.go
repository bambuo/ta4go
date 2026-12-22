package ta

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"math"
)

var fastLnQuickCoef, fastLnHiPrecCoef, fastLnMant [][2]float64

func init() {
	data, err := base64.StdEncoding.DecodeString(forecastFastMathLogTablesBase64)
	if err != nil || len(data) != (9+6+1024)*16 {
		panic(errors.New("FastMath 对数表解码失败"))
	}
	offset := 0
	decode := func(count int) [][2]float64 {
		result := make([][2]float64, count)
		for i := range result {
			for j := range 2 {
				result[i][j] = math.Float64frombits(binary.LittleEndian.Uint64(data[offset : offset+8]))
				offset += 8
			}
		}
		return result
	}
	fastLnQuickCoef = decode(9)
	fastLnHiPrecCoef = decode(6)
	fastLnMant = decode(1024)
}

func fastTwoProduct(high, low, zHigh, zLow float64) (float64, float64) {
	t := elliottStrictMul(high, zHigh)
	t1 := elliottStrictMul(high, zLow) + elliottStrictMul(low, zHigh) + elliottStrictMul(low, zLow)
	d := elliottStrictMul(t, 1073741824)
	tHigh := t + d - d
	tLow := (t - tHigh) + t1
	return tHigh, tLow
}

func fastTwoSumRenormalize(high, low float64) (float64, float64) {
	d := elliottStrictMul(high, 1073741824)
	newHigh := high + d - d
	newLow := (high - newHigh) + low
	return newHigh, newLow
}

func forecastFastLogQuick(x float64) float64 {
	const splitScale = 1073741824.0
	f := x - 1
	d := elliottStrictMul(f, splitScale)
	zHigh := f + d - d
	zLow := f - zHigh
	last := len(fastLnQuickCoef) - 1
	pHigh, pLow := fastLnQuickCoef[last][0], fastLnQuickCoef[last][1]
	for i := last - 1; i >= 0; i-- {
		tHigh, tLow := fastTwoProduct(pHigh, pLow, zHigh, zLow)
		pHigh, pLow = fastTwoSumRenormalize(tHigh+fastLnQuickCoef[i][0], tLow+fastLnQuickCoef[i][1])
	}
	resultHigh, resultLow := fastTwoProduct(pHigh, pLow, zHigh, zLow)
	return resultHigh + resultLow
}

// forecastFastLog 复现 Commons Math 3.6.1 FastMath.log(double)，用于 Gamma.logGamma。
func forecastFastLog(x float64) float64 {
	if x == 0 {
		return math.Inf(-1)
	}
	bits := math.Float64bits(x)
	if bits>>63 != 0 && x != 0 || x < 0 {
		return math.NaN()
	}
	if math.IsInf(x, 1) {
		return math.Inf(1)
	}
	e := int(bits>>52) - 1023
	if bits&0x7ff0000000000000 == 0 {
		bits <<= 1
		for bits&0x0010000000000000 == 0 {
			e--
			bits <<= 1
		}
	}
	if (e == -1 || e == 0) && x < 1.01 && x > .99 {
		return forecastFastLogQuick(x)
	}
	coef := fastLnMant[int((bits&0x000ffc0000000000)>>42)]
	f := float64(bits&0x000003ffffffffff) / (4503599627370496.0 + float64(bits&0x000ffc0000000000))
	p := -0.16624882440418567
	p = elliottStrictMul(p, f) + 0.19999954120254515
	p = elliottStrictMul(p, f) - 0.2499999997677497
	p = elliottStrictMul(p, f) + 0.3333333333332802
	p = elliottStrictMul(p, f) - 0.5
	p = elliottStrictMul(p, f) + 1
	p = elliottStrictMul(p, f)

	hi, errAcc := 0.0, 0.0
	t := elliottStrictMul(float64(e), 0.6931470632553101)
	s := t + coef[0]
	errAcc += -((s - t) - coef[0])
	hi = s
	s = hi + p
	errAcc += -((s - hi) - p)
	hi = s
	t = elliottStrictMul(float64(e), 1.1730463525082348e-7)
	s = hi + t
	errAcc += -((s - hi) - t)
	hi = s
	s = hi + coef[1]
	errAcc += -((s - hi) - coef[1])
	hi = s
	return hi + errAcc
}

func forecastFastLogHighPrecision(x float64) (float64, float64) {
	bits := math.Float64bits(x)
	e := int(bits>>52) - 1023
	if bits&0x7ff0000000000000 == 0 {
		bits <<= 1
		for bits&0x0010000000000000 == 0 {
			e--
			bits <<= 1
		}
	}
	mantissaCoef := fastLnMant[int((bits&0x000ffc0000000000)>>42)]
	numerator := float64(bits & 0x000003ffffffffff)
	denominator := 4503599627370496.0 + float64(bits&0x000ffc0000000000)
	f := numerator / denominator
	d := elliottStrictMul(f, 1073741824)
	zHigh := f + d - d
	zLow := f - zHigh
	residual := numerator - elliottStrictMul(zHigh, denominator) - elliottStrictMul(zLow, denominator)
	zLow += residual / denominator
	last := len(fastLnHiPrecCoef) - 1
	pHigh, pLow := fastLnHiPrecCoef[last][0], fastLnHiPrecCoef[last][1]
	for i := last - 1; i >= 0; i-- {
		tHigh, tLow := fastTwoProduct(pHigh, pLow, zHigh, zLow)
		pHigh, pLow = fastTwoSumRenormalize(tHigh+fastLnHiPrecCoef[i][0], tLow+fastLnHiPrecCoef[i][1])
	}
	mantHigh, mantLowProduct := fastTwoProduct(pHigh, pLow, zHigh, zLow)
	mantMain := mantHigh + mantLowProduct
	mantError := -((mantMain - mantHigh) - mantLowProduct)

	hi, errAcc := 0.0, 0.0
	t := elliottStrictMul(float64(e), 0.6931470632553101)
	s := t + mantissaCoef[0]
	errAcc += -((s - t) - mantissaCoef[0])
	hi = s
	s = hi + mantMain
	errAcc += -((s - hi) - mantMain)
	hi = s
	t = elliottStrictMul(float64(e), 1.1730463525082348e-7)
	s = hi + t
	errAcc += -((s - hi) - t)
	hi = s
	s = hi + mantissaCoef[1]
	errAcc += -((s - hi) - mantissaCoef[1])
	hi = s
	s = hi + mantError
	errAcc += -((s - hi) - mantError)
	return s, errAcc
}

func forecastFastLog1p(x float64) float64 {
	if x == -1 {
		return math.Inf(-1)
	}
	if math.IsInf(x, 1) {
		return math.Inf(1)
	}
	if x > 1e-6 || x < -1e-6 {
		xp1 := 1 + x
		c := -((xp1 - 1) - x)
		hi, low := forecastFastLogHighPrecision(xp1)
		result := hi + low
		if math.IsInf(result, 0) {
			return result
		}
		cDiv := c / xp1
		prod := elliottStrictMul(0.5, cDiv) + 1
		return (elliottStrictMul(prod, cDiv) + low) + hi
	}
	t := elliottStrictMul(0.3333333333333333, x) - 0.5
	t = elliottStrictMul(t, x) + 1
	return elliottStrictMul(t, x)
}
