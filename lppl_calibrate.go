package ta

import "math"

type lpplModel struct {
	predicted []float64
	finite    bool
}

func lpplPredict(logPrices []float64, point [3]float64, profile LPPLCalibrationProfile) lpplModel {
	seed, ok := solveLPPLLinear(logPrices, point[0], point[1], point[2], profile)
	if !ok {
		return lpplModel{predicted: make([]float64, len(logPrices))}
	}
	predicted := make([]float64, len(logPrices))
	for i := range predicted {
		basis, _ := lpplBasis(point[0], point[1], point[2], float64(i))
		predicted[i] = seed.A*basis[0] + seed.B*basis[1] + seed.C1*basis[2] + seed.C2*basis[3]
	}
	return lpplModel{predicted: predicted, finite: true}
}
func lpplSSR(values []float64) float64 {
	var sum float64
	for _, v := range values {
		sum += v * v
	}
	return sum
}
func lpplClampPoint(point [3]float64, window int, profile LPPLCalibrationProfile) [3]float64 {
	clamp := func(v, lo, hi float64) float64 {
		if !finite64(v) {
			return (lo + hi) * .5
		}
		return math.Max(lo, math.Min(hi, v))
	}
	return [3]float64{clamp(point[0], float64(window+profile.MinCriticalOffset), float64(window+profile.MaxCriticalOffset)), clamp(point[1], profile.MinM, profile.MaxM), clamp(point[2], profile.MinOmega, profile.MaxOmega)}
}
func solve3(m [3][3]float64, b [3]float64) ([3]float64, bool) {
	a := m
	x := b
	for k := range 3 {
		pivot := k
		for i := k + 1; i < 3; i++ {
			if math.Abs(a[i][k]) > math.Abs(a[pivot][k]) {
				pivot = i
			}
		}
		if math.Abs(a[pivot][k]) < 1e-14 {
			return [3]float64{}, false
		}
		a[k], a[pivot] = a[pivot], a[k]
		x[k], x[pivot] = x[pivot], x[k]
		for i := k + 1; i < 3; i++ {
			f := a[i][k] / a[k][k]
			for j := k; j < 3; j++ {
				a[i][j] -= f * a[k][j]
			}
			x[i] -= f * x[k]
		}
	}
	var out [3]float64
	for i := 2; i >= 0; i-- {
		v := x[i]
		for j := i + 1; j < 3; j++ {
			v -= a[i][j] * out[j]
		}
		out[i] = v / a[i][i]
	}
	return out, true
}

// CalibrateLPPLFit 先用网格初值，再以有界 Levenberg-Marquardt 阻尼最小二乘精修非线性参数。
func CalibrateLPPLFit(logPrices []float64, evaluation float64, profile LPPLCalibrationProfile) (LPPLFit, error) {
	if _, err := NewLPPLCalibrationProfile(profile.Window, profile.MinM, profile.MaxM, profile.MSteps, profile.MinOmega, profile.MaxOmega, profile.OmegaSteps, profile.MinCriticalOffset, profile.MaxCriticalOffset, profile.CriticalOffsetStep, profile.MaxEvaluations, profile.MinRSquared); err != nil {
		return LPPLFit{}, err
	}
	window := len(logPrices)
	if window < 5 {
		return InvalidLPPLFit(window, LPPLInsufficientData)
	}
	if !finite64(evaluation) {
		return InvalidLPPLFit(window, LPPLInvalidInput)
	}
	for _, v := range logPrices {
		if !finite64(v) {
			return InvalidLPPLFit(window, LPPLInvalidInput)
		}
	}
	seed, ok := FindLPPLGridSeed(logPrices, profile)
	if !ok {
		return InvalidLPPLFit(window, LPPLOptimizerFailed)
	}
	point := [3]float64{seed.CriticalTime, seed.M, seed.Omega}
	evaluations := 0
	model := lpplPredict(logPrices, point, profile)
	if !model.finite {
		return InvalidLPPLFit(window, LPPLOptimizerFailed)
	}
	evaluations++
	cost := 0.0
	for i, actual := range logPrices {
		r := model.predicted[i] - actual
		cost += r * r
	}
	lambda := 1e-3
	for range profile.MaxEvaluations {
		jac := [][3]float64{}
		for i := range window {
			jp := [3]float64{}
			for p := range 3 {
				delta := 1e-5
				if p == 0 {
					delta = math.Max(1e-3, math.Abs(point[0])*1e-5)
				} else if p == 2 {
					delta = 1e-4
				}
				forward := point
				backward := point
				forward[p] += delta
				backward[p] -= delta
				forward = lpplClampPoint(forward, window, profile)
				backward = lpplClampPoint(backward, window, profile)
				fm := lpplPredict(logPrices, forward, profile)
				bm := lpplPredict(logPrices, backward, profile)
				denom := forward[p] - backward[p]
				if math.Abs(denom) < 1e-9 {
					denom = delta
				}
				if fm.finite && bm.finite {
					jp[p] = (fm.predicted[i] - bm.predicted[i]) / denom
				}
			}
			jac = append(jac, jp)
		}
		var normal [3][3]float64
		var rhs [3]float64
		for i := range window {
			r := model.predicted[i] - logPrices[i]
			for p := range 3 {
				rhs[p] -= jac[i][p] * r
				for q := range 3 {
					normal[p][q] += jac[i][p] * jac[i][q]
				}
			}
		}
		for p := range 3 {
			normal[p][p] += lambda * math.Max(1, normal[p][p])
		}
		step, ok := solve3(normal, rhs)
		if !ok {
			break
		}
		candidate := lpplClampPoint([3]float64{point[0] + step[0], point[1] + step[1], point[2] + step[2]}, window, profile)
		if candidate == point {
			break
		}
		next := lpplPredict(logPrices, candidate, profile)
		evaluations++
		if !next.finite {
			lambda *= 10
			continue
		}
		nextCost := 0.0
		for i, actual := range logPrices {
			r := next.predicted[i] - actual
			nextCost += r * r
		}
		if nextCost < cost {
			point, model, cost = candidate, next, nextCost
			lambda = math.Max(1e-12, lambda*.1)
		} else {
			lambda = math.Min(1e12, lambda*10)
		}
	}
	linear, ok := solveLPPLLinear(logPrices, point[0], point[1], point[2], profile)
	if !ok {
		return InvalidLPPLFit(window, LPPLOptimizerFailed)
	}
	basis, ok := lpplBasis(point[0], point[1], point[2], float64(window))
	if !ok {
		return InvalidLPPLFit(window, LPPLOptimizerFailed)
	}
	pred := linear.A*basis[0] + linear.B*basis[1] + linear.C1*basis[2] + linear.C2*basis[3]
	residual := evaluation - pred
	maxAbs := math.Abs(residual)
	predicted := lpplPredict(logPrices, point, profile).predicted
	for i, actual := range logPrices {
		if d := math.Abs(actual - predicted[i]); d > maxAbs {
			maxAbs = d
		}
	}
	return NewLPPLFit(window, LPPLValid, linear.A, linear.B, linear.C1, linear.C2, point[0], point[1], point[2], linear.RSS, linear.RMS, linear.RSquared, linear.CriticalOffset, evaluations, pred, residual, maxAbs, normalizeLPPLResidual(residual, maxAbs, pred))
}
