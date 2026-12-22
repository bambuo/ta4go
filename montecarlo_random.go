package ta

import "math"

// ElliottRandom 提供蒙特卡洛方法使用的确定性随机抽取接口。
type ElliottRandom interface {
	NextLong() int64
	NextInt(bound int) int
	NextDouble() float64
	NextGaussian() float64
}

// ElliottSplittableRandom 逐位复现 SplittableRandom 算法及其默认随机分布方法。
type ElliottSplittableRandom struct {
	seed  uint64
	gamma uint64
}

func NewElliottSplittableRandom(seed int64) *ElliottSplittableRandom {
	return &ElliottSplittableRandom{seed: uint64(seed), gamma: 0x9e3779b97f4a7c15}
}

func (r *ElliottSplittableRandom) nextSeed() uint64 {
	r.seed += r.gamma
	return r.seed
}

func (r *ElliottSplittableRandom) mix64(value uint64) uint64 {
	value = (value ^ (value >> 30)) * 0xbf58476d1ce4e5b9
	value = (value ^ (value >> 27)) * 0x94d049bb133111eb
	return value ^ (value >> 31)
}

func (r *ElliottSplittableRandom) mix32(value uint64) uint32 {
	value = (value ^ (value >> 33)) * 0x62a9d9ed799705f5
	value = (value ^ (value >> 28)) * 0xcb24d0a5c88c35b3
	return uint32(value >> 32)
}

func (r *ElliottSplittableRandom) NextLong() int64 { return int64(r.mix64(r.nextSeed())) }

func (r *ElliottSplittableRandom) nextInt32() uint32 { return r.mix32(r.nextSeed()) }

func (r *ElliottSplittableRandom) NextInt(bound int) int {
	if bound <= 0 {
		panic("随机整数边界必须为正")
	}
	m := uint32(bound - 1)
	value := r.nextInt32()
	if uint32(bound)&m == 0 {
		return int(value & m)
	}
	u := value >> 1
	for {
		value = u % uint32(bound)
		if int32(u+m-value) >= 0 {
			return int(value)
		}
		u = r.nextInt32() >> 1
	}
}

func (r *ElliottSplittableRandom) NextDouble() float64 {
	return float64(uint64(r.NextLong())>>11) * 0x1p-53
}

var forecastMaxExponential = 0x1p63 * forecastZigExponentialX0

func (r *ElliottSplittableRandom) NextGaussian() float64 {
	return forecastNextGaussian(r)
}

func forecastNextExponential(rng ElliottRandom) float64 {
	return forecastNextExponentialSoftCapped(rng, forecastMaxExponential)
}

func forecastNextExponentialSoftCapped(rng ElliottRandom, maxValue float64) float64 {
	U1 := rng.NextLong()
	i := U1 & forecastZigExponentialLayerMask
	if i < forecastZigExponentialNumberOfLayers {
		return forecastZigExponentialX[int(i)] * float64(int64(uint64(U1)>>1))
	}
	if maxValue <= 0 {
		return 0
	}
	var maxExtraMinus1 int64
	if maxValue >= forecastMaxExponential {
		maxExtraMinus1 = math.MaxInt64
	} else {
		maxExtraMinus1 = int64(maxValue / forecastZigExponentialX0)
	}
	for extra := int64(0); ; {
		UA := rng.NextLong()
		j := int(UA) & forecastZigExponentialAliasMask
		if UA >= forecastZigExponentialAliasThreshold[j] {
			j = int(forecastZigExponentialAliasMap[j]) & forecastZigExponentialSignCorrectionMask
		}
		if j > 0 {
			for U1 = int64(uint64(U1) >> 1); ; U1 = int64(uint64(rng.NextLong()) >> 1) {
				U2 := int64(uint64(rng.NextLong()) >> 1)
				Udiff := U2 - U1
				if Udiff < 0 {
					Udiff = -Udiff
					U2 = U1
					U1 -= Udiff
				}
				x := forecastZigExponentialX[j]*0x1p63 + (forecastZigExponentialX[j-1]-forecastZigExponentialX[j])*float64(U1)
				if Udiff >= forecastZigExponentialConvexMargin {
					return math.FMA(float64(extra), forecastZigExponentialX0, x)
				}
				y := forecastZigExponentialY[j]*0x1p63 + (forecastZigExponentialY[j-1]-forecastZigExponentialY[j])*float64(U2)
				if y <= math.Exp(-x) {
					return math.FMA(float64(extra), forecastZigExponentialX0, x)
				}
			}
		}
		if extra == maxExtraMinus1 {
			return maxValue
		}
		extra++
		U1 = rng.NextLong()
		i = U1 & forecastZigExponentialLayerMask
		if i < forecastZigExponentialNumberOfLayers {
			return math.FMA(float64(extra), forecastZigExponentialX0, forecastZigExponentialX[int(i)]*float64(int64(uint64(U1)>>1)))
		}
	}
}

func forecastNextGaussian(rng ElliottRandom) float64 {
	U1 := rng.NextLong()
	i := U1 & forecastZigNormalLayerMask
	if i < forecastZigNormalNumberOfLayers {
		return forecastZigNormalX[int(i)] * float64(U1)
	}
	signBit := -1.0
	if U1 >= 0 {
		signBit = 1
	}
	U1 = int64(uint64(U1) << 1 >> 1)
	UA := rng.NextLong()
	j := int(UA) & forecastZigNormalAliasMask
	if UA >= forecastZigNormalAliasThreshold[j] {
		j = int(forecastZigNormalAliasMap[j]) & forecastZigNormalSignCorrectionMask
	}
	var x float64
	if j > forecastZigNormalInflectionIndex {
		for {
			U2 := int64(uint64(rng.NextLong()) >> 1)
			x = forecastZigNormalX[j]*0x1p63 + (forecastZigNormalX[j-1]-forecastZigNormalX[j])*float64(U1)
			Udiff := U2 - U1
			if Udiff >= 0 {
				break
			}
			if Udiff <= -forecastZigNormalConcaveMargin {
				U1 = int64(uint64(rng.NextLong()) >> 1)
				continue
			}
			y := forecastZigNormalY[j]*0x1p63 + (forecastZigNormalY[j-1]-forecastZigNormalY[j])*float64(U2)
			if y <= math.Exp(-0.5*x*x) {
				break
			}
			U1 = int64(uint64(rng.NextLong()) >> 1)
		}
	} else if j == 0 {
		var limit float64
		for {
			x = (1.0 / forecastZigNormalX0) * forecastNextExponential(rng)
			limit = 0.5 * x * x
			if forecastNextExponentialSoftCapped(rng, limit) >= limit {
				break
			}
		}
		x += forecastZigNormalX0
	} else if j < forecastZigNormalInflectionIndex {
		for {
			U2 := int64(uint64(rng.NextLong()) >> 1)
			Udiff := U2 - U1
			if Udiff < 0 {
				Udiff = -Udiff
				U2 = U1
				U1 -= Udiff
			}
			x = forecastZigNormalX[j]*0x1p63 + (forecastZigNormalX[j-1]-forecastZigNormalX[j])*float64(U1)
			if Udiff >= forecastZigNormalConvexMargin {
				break
			}
			y := forecastZigNormalY[j]*0x1p63 + (forecastZigNormalY[j-1]-forecastZigNormalY[j])*float64(U2)
			if y <= math.Exp(-0.5*x*x) {
				break
			}
			U1 = int64(uint64(rng.NextLong()) >> 1)
		}
	} else {
		for {
			U2 := int64(uint64(rng.NextLong()) >> 1)
			x = math.FMA(forecastZigNormalX[j-1]-forecastZigNormalX[j], float64(U1), forecastZigNormalX[j]*0x1p63)
			Udiff := U2 - U1
			if Udiff >= forecastZigNormalConvexMargin {
				break
			}
			if Udiff <= -forecastZigNormalConcaveMargin {
				U1 = int64(uint64(rng.NextLong()) >> 1)
				continue
			}
			y := math.FMA(forecastZigNormalY[j-1]-forecastZigNormalY[j], float64(U2), forecastZigNormalY[j]*0x1p63)
			if y <= math.Exp(-0.5*x*x) {
				break
			}
			U1 = int64(uint64(rng.NextLong()) >> 1)
		}
	}
	return signBit * x
}
