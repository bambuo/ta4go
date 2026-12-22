//go:build goexperiment.simd

package ta

import (
	"math"
	"simd"
)

// 本文件在 GOEXPERIMENT=simd 构建下为 LPPLS/LPPL 的 float64 热循环提供
// 向量化超越函数批处理；默认构建在 lppls_simd_stub.go 中保留标量实现。

// lpplsFillLogDistances 填充 log(max(|tc - times[i]|, 1e-9))。
func lpplsFillLogDistances(times []float64, tc float64, out []float64) {
	b := simd.BroadcastFloat64s
	lanes := monteCarloKernelSIMDLaneCount()
	tcV := b(tc)
	floorV := b(1e-9)
	i := 0
	for ; i+lanes <= len(times); i += lanes {
		d := tcV.Sub(simd.LoadFloat64s(times[i:])).Abs().Max(floorV)
		simdVecLogPositive(d).Store(out[i:])
	}
	for ; i < len(times); i++ {
		out[i] = math.Log(math.Max(math.Abs(tc-times[i]), 1e-9))
	}
}

// lpplsFillPowers 填充 exp(m * logDistances[i])。
func lpplsFillPowers(logDistances []float64, m float64, out []float64) {
	mV := simd.BroadcastFloat64s(m)
	lanes := monteCarloKernelSIMDLaneCount()
	i := 0
	for ; i+lanes <= len(logDistances); i += lanes {
		simdVecExp(mV.Mul(simd.LoadFloat64s(logDistances[i:]))).Store(out[i:])
	}
	for ; i < len(logDistances); i++ {
		out[i] = math.Exp(m * logDistances[i])
	}
}

// lpplsFillSinCos 填充 cos(omega*logDistances[i]) 与 sin(omega*logDistances[i])。
func lpplsFillSinCos(logDistances []float64, omega float64, cosOut, sinOut []float64) {
	omegaV := simd.BroadcastFloat64s(omega)
	lanes := monteCarloKernelSIMDLaneCount()
	i := 0
	for ; i+lanes <= len(logDistances); i += lanes {
		phase := omegaV.Mul(simd.LoadFloat64s(logDistances[i:]))
		sinV, cosV := simdVecSinCos(phase)
		cosV.Store(cosOut[i:])
		sinV.Store(sinOut[i:])
	}
	for ; i < len(logDistances); i++ {
		phase := omega * logDistances[i]
		cosOut[i] = math.Cos(phase)
		sinOut[i] = math.Sin(phase)
	}
}

// lpplFillBasis 按 lpplBasis 的定义填充行主序窗口基函数矩阵。
// basis 长度为 window*4，每行依次为 {1, power, power*cos, power*sin}。
func lpplFillBasis(window int, tc, m, omega float64, basis []float64) {
	b := simd.BroadcastFloat64s
	lanes := monteCarloKernelSIMDLaneCount()
	tcV := b(tc)
	mV := b(m)
	omegaV := b(omega)
	var index [16]float64
	for lane := 0; lane < lanes; lane++ {
		index[lane] = float64(lane)
	}
	timesV := simd.LoadFloat64s(index[:lanes])
	var powerBuf, cosBuf, sinBuf [16]float64
	i := 0
	for ; i+lanes <= window; i += lanes {
		dt := tcV.Sub(timesV)
		logDt := simdVecLogPositive(dt)
		power := simdVecExp(mV.Mul(logDt))
		sinV, cosV := simdVecSinCos(omegaV.Mul(logDt))
		power.Store(powerBuf[:lanes])
		cosV.Store(cosBuf[:lanes])
		sinV.Store(sinBuf[:lanes])
		for lane := 0; lane < lanes; lane++ {
			base := (i + lane) * 4
			basis[base] = 1
			basis[base+1] = powerBuf[lane]
			basis[base+2] = powerBuf[lane] * cosBuf[lane]
			basis[base+3] = powerBuf[lane] * sinBuf[lane]
		}
		timesV = timesV.Add(b(float64(lanes)))
	}
	for ; i < window; i++ {
		dt := tc - float64(i)
		logDt := math.Log(dt)
		power := math.Exp(m * logDt)
		phase := omega * logDt
		base := i * 4
		basis[base] = 1
		basis[base+1] = power
		basis[base+2] = power * math.Cos(phase)
		basis[base+3] = power * math.Sin(phase)
	}
}

// lpplFillPrediction 按给定线性投影系数填充整段窗口的预测值。
func lpplFillPrediction(window int, tc, m, omega, a, bb, c1, c2 float64, predicted []float64) {
	b := simd.BroadcastFloat64s
	lanes := monteCarloKernelSIMDLaneCount()
	tcV := b(tc)
	mV := b(m)
	omegaV := b(omega)
	aV := b(a)
	bV := b(bb)
	c1V := b(c1)
	c2V := b(c2)
	var index [16]float64
	for lane := 0; lane < lanes; lane++ {
		index[lane] = float64(lane)
	}
	timesV := simd.LoadFloat64s(index[:lanes])
	i := 0
	for ; i+lanes <= window; i += lanes {
		logDt := simdVecLogPositive(tcV.Sub(timesV))
		power := simdVecExp(mV.Mul(logDt))
		sinV, cosV := simdVecSinCos(omegaV.Mul(logDt))
		value := aV.Add(bV.Mul(power)).Add(c1V.Mul(power.Mul(cosV))).Add(c2V.Mul(power.Mul(sinV)))
		value.Store(predicted[i:])
		timesV = timesV.Add(b(float64(lanes)))
	}
	for ; i < window; i++ {
		dt := tc - float64(i)
		logDt := math.Log(dt)
		power := math.Exp(m * logDt)
		phase := omega * logDt
		predicted[i] = a + bb*power + c1*power*math.Cos(phase) + c2*power*math.Sin(phase)
	}
}

// lpplsSimdLanes 返回 LPPLS 候选分组的 lane 数。
func lpplsSimdLanes() int { return monteCarloKernelSIMDLaneCount() }

// lpplsFillGroupSinCos 按 [i*lanes+lane] 布局填充一组候选 omega 的 cos/sin。
func lpplsFillGroupSinCos(logDistances, omegas, cosGroup, sinGroup []float64) {
	lanes := lpplsSimdLanes()
	omegaV := simd.LoadFloat64s(omegas)
	for i, logDistance := range logDistances {
		phase := simd.BroadcastFloat64s(logDistance).Mul(omegaV)
		sinV, cosV := simdVecSinCos(phase)
		cosV.Store(cosGroup[i*lanes:])
		sinV.Store(sinGroup[i*lanes:])
	}
}

// lpplsCandidateSolution 是单个 (tc, m, omega) 候选的线性投影结果。
type lpplsCandidateSolution struct {
	beta [4]float64
	rss  float64
	ok   bool
}

// lpplsSolveCandidates 针对同一 (tc, m) 并行求解一组 omega 候选。
// cosGroup/sinGroup 布局为 [i*lanes+lane]，validCount 为本组有效候选数。
func lpplsSolveCandidates(y, power, cosGroup, sinGroup []float64, validCount int, sumSquares float64, out []lpplsCandidateSolution) {
	b := simd.BroadcastFloat64s
	lanes := lpplsSimdLanes()
	zero := b(0)
	s02, s03 := zero, zero
	s12, s13 := zero, zero
	s22, s23, s33 := zero, zero, zero
	y2, y3 := zero, zero
	s01, s11, y0, y1 := 0.0, 0.0, 0.0, 0.0
	for i := range y {
		f1 := power[i]
		cosV := simd.LoadFloat64s(cosGroup[i*lanes:])
		sinV := simd.LoadFloat64s(sinGroup[i*lanes:])
		f2 := cosV.Mul(b(f1))
		f3 := sinV.Mul(b(f1))
		yi := y[i]
		f1V := b(f1)
		s01 += f1
		s11 += f1 * f1
		y0 += yi
		y1 += f1 * yi
		s02 = s02.Add(f2)
		s03 = s03.Add(f3)
		s12 = s12.Add(f1V.Mul(f2))
		s13 = s13.Add(f1V.Mul(f3))
		s22 = s22.Add(f2.Mul(f2))
		s23 = s23.Add(f2.Mul(f3))
		s33 = s33.Add(f3.Mul(f3))
		y2 = y2.Add(f2.Mul(b(yi)))
		y3 = y3.Add(f3.Mul(b(yi)))
	}
	n := [14]simd.Float64s{
		b(float64(len(y))), b(s01), s02, s03,
		b(s11), s12, s13, s22, s23, s33,
		b(y0), b(y1), y2, y3,
	}
	beta, ok := lpplsSolveNormalVec(n)
	dot := beta[0].Mul(n[10]).Add(beta[1].Mul(n[11])).Add(beta[2].Mul(n[12])).Add(beta[3].Mul(n[13]))
	rssV := b(sumSquares).Sub(dot)
	ok = ok.And(rssV.Abs().LessEqual(b(math.MaxFloat64)))
	var betaBuf [4][16]float64
	for p := 0; p < 4; p++ {
		beta[p].Store(betaBuf[p][:lanes])
	}
	var rssBuf [16]float64
	rssV.Store(rssBuf[:lanes])
	var okBuf [16]int64
	ok.ToInt64s().Store(okBuf[:lanes])
	for lane := 0; lane < validCount && lane < lanes; lane++ {
		solution := lpplsCandidateSolution{rss: rssBuf[lane], ok: okBuf[lane] != 0}
		for p := 0; p < 4; p++ {
			solution.beta[p] = betaBuf[p][lane]
		}
		out[lane] = solution
	}
}

// lpplsSolveNormalVec 是 solveLPPLSNormal 的向量化版本（每个 lane 一个独立候选）。
func lpplsSolveNormalVec(n [14]simd.Float64s) ([4]simd.Float64s, simd.Mask64s) {
	b := simd.BroadcastFloat64s
	a := [4][4]simd.Float64s{
		{n[0], n[1], n[2], n[3]},
		{n[1], n[4], n[5], n[6]},
		{n[2], n[5], n[7], n[8]},
		{n[3], n[6], n[8], n[9]},
	}
	var l [4][4]simd.Float64s
	ok := b(0).Equal(b(0))
	tolerance := b(1e-12)
	one := b(1)
	for i := 0; i < 4; i++ {
		for j := 0; j <= i; j++ {
			sum := a[i][j]
			for k := 0; k < j; k++ {
				sum = sum.Sub(l[i][k].Mul(l[j][k]))
			}
			if i == j {
				ok = ok.And(sum.Greater(tolerance.Mul(one.Max(a[i][i]))))
				l[i][i] = sum.Sqrt()
			} else {
				l[i][j] = sum.Div(l[j][j])
			}
		}
	}
	bb := [4]simd.Float64s{n[10], n[11], n[12], n[13]}
	var z, x [4]simd.Float64s
	for i := 0; i < 4; i++ {
		sum := bb[i]
		for k := 0; k < i; k++ {
			sum = sum.Sub(l[i][k].Mul(z[k]))
		}
		z[i] = sum.Div(l[i][i])
	}
	for i := 3; i >= 0; i-- {
		sum := z[i]
		for k := i + 1; k < 4; k++ {
			sum = sum.Sub(l[k][i].Mul(x[k]))
		}
		x[i] = sum.Div(l[i][i])
	}
	maxFloat := b(math.MaxFloat64)
	for i := 0; i < 4; i++ {
		ok = ok.And(x[i].Abs().LessEqual(maxFloat))
	}
	return x, ok
}
