package ta

import "math"

type LPPLSeed struct {
	A, B, C1, C2, CriticalTime, M, Omega, RSS, RMS, RSquared float64
	CriticalOffset                                           int
}

func lpplBasis(criticalTime, m, omega, time float64) ([]float64, bool) {
	dt := criticalTime - time
	if math.IsNaN(dt) || math.IsInf(dt, 0) || dt <= 0 {
		return nil, false
	}
	power := math.Pow(dt, m)
	logDt := math.Log(dt)
	return []float64{1, power, power * math.Cos(omega*logDt), power * math.Sin(omega*logDt)}, true
}

// solveLPPLLinear 使用 Householder QR 分解求解四参数线性最小二乘。
func solveLPPLLinear(logPrices []float64, criticalTime, m, omega float64, profile LPPLCalibrationProfile) (LPPLSeed, bool) {
	window := len(logPrices)
	if !finite64(criticalTime) || !finite64(m) || !finite64(omega) ||
		criticalTime < float64(window+profile.MinCriticalOffset) || criticalTime > float64(window+profile.MaxCriticalOffset) ||
		m < profile.MinM || m > profile.MaxM || omega < profile.MinOmega || omega > profile.MaxOmega {
		return LPPLSeed{}, false
	}
	matrix := make([][]float64, window)
	rhs := make([]float64, window)
	for i := range window {
		basis, ok := lpplBasis(criticalTime, m, omega, float64(i))
		if !ok {
			return LPPLSeed{}, false
		}
		matrix[i], rhs[i] = basis, logPrices[i]
	}
	// Householder 反射得到上三角矩阵，再把同一变换作用于右端项。
	for k := range 4 {
		norm := 0.0
		for i := k; i < window; i++ {
			norm = math.Hypot(norm, matrix[i][k])
		}
		if norm <= 1e-9 {
			return LPPLSeed{}, false
		}
		alpha := -math.Copysign(norm, matrix[k][k])
		v := make([]float64, window)
		for i := k; i < window; i++ {
			v[i] = matrix[i][k]
		}
		v[k] -= alpha
		vv := 0.0
		for i := k; i < window; i++ {
			vv += v[i] * v[i]
		}
		if vv == 0 {
			return LPPLSeed{}, false
		}
		beta := 2 / vv
		for j := k; j < 4; j++ {
			dot := 0.0
			for i := k; i < window; i++ {
				dot += v[i] * matrix[i][j]
			}
			for i := k; i < window; i++ {
				matrix[i][j] -= beta * dot * v[i]
			}
		}
		dot := 0.0
		for i := k; i < window; i++ {
			dot += v[i] * rhs[i]
		}
		for i := k; i < window; i++ {
			rhs[i] -= beta * dot * v[i]
		}
	}
	coefficients := [4]float64{}
	for i := 3; i >= 0; i-- {
		value := rhs[i]
		for j := i + 1; j < 4; j++ {
			value -= matrix[i][j] * coefficients[j]
		}
		coefficients[i] = value / matrix[i][i]
		if !finite64(coefficients[i]) {
			return LPPLSeed{}, false
		}
	}
	predicted := make([]float64, window)
	// 直接以原始基函数计算预测，避免把 reflector 的尾项带入。
	for i := range window {
		basis, _ := lpplBasis(criticalTime, m, omega, float64(i))
		predicted[i] = 0
		for j := range 4 {
			predicted[i] += basis[j] * coefficients[j]
		}
	}
	mean := 0.0
	for _, value := range logPrices {
		mean += value
	}
	mean /= float64(window)
	rss, tss := 0.0, 0.0
	for i, actual := range logPrices {
		residual := actual - predicted[i]
		rss += residual * residual
		centered := actual - mean
		tss += centered * centered
	}
	rSquared := 0.0
	if tss > 1e-9 {
		rSquared = 1 - rss/tss
	}
	return LPPLSeed{A: coefficients[0], B: coefficients[1], C1: coefficients[2], C2: coefficients[3], CriticalTime: criticalTime, M: m, Omega: omega, RSS: rss, RMS: math.Sqrt(rss / float64(window)), RSquared: rSquared, CriticalOffset: int(math.Floor(criticalTime - float64(window) + .5))}, true
}

func lpplGridValue(minimum, maximum float64, steps, index int) float64 {
	if steps == 1 {
		return (minimum + maximum) * .5
	}
	return minimum + (maximum-minimum)*float64(index)/float64(steps-1)
}

// FindLPPLGridSeed 返回网格搜索中残差平方和最小的线性投影拟合。
func FindLPPLGridSeed(logPrices []float64, profile LPPLCalibrationProfile) (LPPLSeed, bool) {
	if len(logPrices) < 5 {
		return LPPLSeed{}, false
	}
	for _, value := range logPrices {
		if !finite64(value) {
			return LPPLSeed{}, false
		}
	}
	window := len(logPrices)
	minTc, maxTc := float64(window+profile.MinCriticalOffset), float64(window+profile.MaxCriticalOffset)
	var best LPPLSeed
	found := false
	for tc := minTc; tc <= maxTc+1e-9; tc += float64(profile.CriticalOffsetStep) {
		for mi := range profile.MSteps {
			m := lpplGridValue(profile.MinM, profile.MaxM, profile.MSteps, mi)
			for oi := range profile.OmegaSteps {
				omega := lpplGridValue(profile.MinOmega, profile.MaxOmega, profile.OmegaSteps, oi)
				candidate, ok := solveLPPLLinear(logPrices, tc, m, omega, profile)
				if ok && (!found || candidate.RSS < best.RSS) {
					best, found = candidate, true
				}
			}
		}
	}
	return best, found
}
