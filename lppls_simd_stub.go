//go:build !goexperiment.simd

package ta

import "math"

// 本文件是 lppls_simd.go 在默认构建下的标量实现，保持原有数学函数与运算顺序。

func lpplsFillLogDistances(times []float64, tc float64, out []float64) {
	for i, t := range times {
		out[i] = math.Log(math.Max(math.Abs(tc-t), 1e-9))
	}
}

func lpplsFillPowers(logDistances []float64, m float64, out []float64) {
	for i, logDistance := range logDistances {
		out[i] = math.Exp(m * logDistance)
	}
}

func lpplsFillSinCos(logDistances []float64, omega float64, cosOut, sinOut []float64) {
	for i, logDistance := range logDistances {
		phase := omega * logDistance
		cosOut[i] = math.Cos(phase)
		sinOut[i] = math.Sin(phase)
	}
}

func lpplFillBasis(window int, tc, m, omega float64, basis []float64) {
	for i := 0; i < window; i++ {
		dt := tc - float64(i)
		power := math.Pow(dt, m)
		logDt := math.Log(dt)
		base := i * 4
		basis[base] = 1
		basis[base+1] = power
		basis[base+2] = power * math.Cos(omega*logDt)
		basis[base+3] = power * math.Sin(omega*logDt)
	}
}

func lpplFillPrediction(window int, tc, m, omega, a, bb, c1, c2 float64, predicted []float64) {
	for i := 0; i < window; i++ {
		dt := tc - float64(i)
		power := math.Pow(dt, m)
		logDt := math.Log(dt)
		phase := omega * logDt
		predicted[i] = a + bb*power + c1*power*math.Cos(phase) + c2*power*math.Sin(phase)
	}
}

// lpplsSimdLanes 在默认构建下退化为标量分组宽度 1。
func lpplsSimdLanes() int { return 1 }

func lpplsFillGroupSinCos(logDistances, omegas, cosGroup, sinGroup []float64) {
	omega := omegas[0]
	for i, logDistance := range logDistances {
		phase := omega * logDistance
		cosGroup[i] = math.Cos(phase)
		sinGroup[i] = math.Sin(phase)
	}
}

type lpplsCandidateSolution struct {
	beta [4]float64
	rss  float64
	ok   bool
}

func lpplsAccumulateStrided(y, power, cosGroup, sinGroup []float64, lane, stride int) [14]float64 {
	var s00, s01, s02, s03, s11, s12, s13, s22, s23, s33, y0, y1, y2, y3 float64
	for i := range y {
		f1 := power[i]
		f2 := f1 * cosGroup[i*stride+lane]
		f3 := f1 * sinGroup[i*stride+lane]
		yi := y[i]
		s00++
		s01 += f1
		s02 += f2
		s03 += f3
		s11 += f1 * f1
		s12 += f1 * f2
		s13 += f1 * f3
		s22 += f2 * f2
		s23 += f2 * f3
		s33 += f3 * f3
		y0 += yi
		y1 += f1 * yi
		y2 += f2 * yi
		y3 += f3 * yi
	}
	return [14]float64{s00, s01, s02, s03, s11, s12, s13, s22, s23, s33, y0, y1, y2, y3}
}

func lpplsSolveCandidates(y, power, cosGroup, sinGroup []float64, validCount int, sumSquares float64, out []lpplsCandidateSolution) {
	lanes := lpplsSimdLanes()
	for lane := 0; lane < validCount && lane < lanes; lane++ {
		normal := lpplsAccumulateStrided(y, power, cosGroup, sinGroup, lane, lanes)
		beta, ok := solveLPPLSNormal(normal)
		if !ok {
			out[lane] = lpplsCandidateSolution{}
			continue
		}
		rss := sumSquares - (beta[0]*normal[10] + beta[1]*normal[11] + beta[2]*normal[12] + beta[3]*normal[13])
		if !finite64(rss) {
			out[lane] = lpplsCandidateSolution{}
			continue
		}
		out[lane] = lpplsCandidateSolution{beta: beta, rss: rss, ok: true}
	}
}
