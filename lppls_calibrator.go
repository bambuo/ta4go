package ta

import "math"

type LPPLSShortFit struct {
	TC, M, Omega, A, B, C1, C2, RSS float64
}

func (f LPPLSShortFit) Oscillations() float64 {
	return f.Omega / (2 * math.Pi) * math.Log(math.Abs(f.TC)/math.Abs(f.TC-1))
}
func (f LPPLSShortFit) Damping() float64 {
	denominator := f.Omega * math.Hypot(f.C1, f.C2)
	if denominator == 0 {
		return math.NaN()
	}
	return f.M * math.Abs(f.B) / denominator
}
func (f LPPLSShortFit) CriticalTimeOffset() float64 { return f.TC - 1 }
func (f LPPLSShortFit) Qualify() (LPPLSBubble, bool) {
	if !(f.M >= .01 && f.M <= 1.2 && f.Omega >= 2 && f.Omega <= 25 && f.TC >= .95 && f.TC <= 1.1) {
		return 0, false
	}
	if !(f.Oscillations() >= 2.5) || !(f.Damping() >= .8) {
		return 0, false
	}
	if f.B < 0 {
		return LPPLPositive, true
	}
	if f.B > 0 {
		return LPPLNegative, true
	}
	return 0, false
}

type lpplsWorkspace struct {
	times, logPrices []float64
	sumSquares       float64
}

func newLPPLSShortWorkspace(logPrices []float64) lpplsWorkspace {
	n := len(logPrices)
	w := lpplsWorkspace{times: make([]float64, n), logPrices: logPrices}
	for i := range n {
		w.times[i] = float64(i) / (float64(n) - 1)
		w.sumSquares += logPrices[i] * logPrices[i]
	}
	return w
}
func lpplsAccumulate(y, power, cos, sin []float64) [14]float64 {
	var s00, s01, s02, s03, s11, s12, s13, s22, s23, s33, y0, y1, y2, y3 float64
	for i := range y {
		f1 := power[i]
		f2 := f1 * cos[i]
		f3 := f1 * sin[i]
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
func solveLPPLSNormal(n [14]float64) ([4]float64, bool) {
	a := [4][4]float64{{n[0], n[1], n[2], n[3]}, {n[1], n[4], n[5], n[6]}, {n[2], n[5], n[7], n[8]}, {n[3], n[6], n[8], n[9]}}
	var l [4][4]float64
	for i := range 4 {
		for j := range i + 1 {
			sum := a[i][j]
			for k := range j {
				sum -= l[i][k] * l[j][k]
			}
			if i == j {
				if !(sum > 1e-12*math.Max(1, a[i][i])) {
					return [4]float64{}, false
				}
				l[i][i] = math.Sqrt(sum)
			} else {
				l[i][j] = sum / l[j][j]
			}
		}
	}
	b := [4]float64{n[10], n[11], n[12], n[13]}
	var z, x [4]float64
	for i := range 4 {
		sum := b[i]
		for k := range i {
			sum -= l[i][k] * z[k]
		}
		z[i] = sum / l[i][i]
	}
	for i := 3; i >= 0; i-- {
		sum := z[i]
		for k := i + 1; k < 4; k++ {
			sum -= l[k][i] * x[k]
		}
		x[i] = sum / l[i][i]
	}
	for _, v := range x {
		if !finite64(v) {
			return [4]float64{}, false
		}
	}
	return x, true
}

// SolveLPPLSAt 固定临界时间、m 与 omega，求解四参数 LPPLS 线性投影。
func SolveLPPLSAt(logPrices []float64, tc, m, omega float64) (LPPLSShortFit, bool) {
	if !(tc >= .8 && tc <= 1.2 && m >= 0 && m <= 2 && omega >= 1 && omega <= 50) || len(logPrices) < 2 {
		return LPPLSShortFit{}, false
	}
	w := newLPPLSShortWorkspace(logPrices)
	n := len(w.times)
	logDistance := make([]float64, n)
	power := make([]float64, n)
	cos := make([]float64, n)
	sin := make([]float64, n)
	lpplsFillLogDistances(w.times, tc, logDistance)
	lpplsFillPowers(logDistance, m, power)
	lpplsFillSinCos(logDistance, omega, cos, sin)
	beta, ok := solveLPPLSNormal(lpplsAccumulate(w.logPrices, power, cos, sin))
	if !ok {
		return LPPLSShortFit{}, false
	}
	rss := 0.0
	for i := range w.logPrices {
		p := power[i]
		pred := beta[0] + beta[1]*p + beta[2]*p*cos[i] + beta[3]*p*sin[i]
		r := w.logPrices[i] - pred
		rss += r * r
	}
	if !finite64(rss) {
		return LPPLSShortFit{}, false
	}
	return LPPLSShortFit{tc, m, omega, beta[0], beta[1], beta[2], beta[3], rss}, true
}

func lpplsMidpoint(minimum, maximum float64, steps, index int) float64 {
	return minimum + (maximum-minimum)*(float64(index)+.5)/float64(steps)
}

// LPPLSGridSeeds 返回网格搜索中 RSS 最低的前三组拟合，按 RSS 升序排列。
func LPPLSGridSeeds(logPrices []float64) []LPPLSShortFit {
	if len(logPrices) < 2 {
		return nil
	}
	w := newLPPLSShortWorkspace(logPrices)
	n := len(w.times)
	seeds := make([]LPPLSShortFit, 0, 3)
	logDistance := make([]float64, n)
	power := make([]float64, n)
	const omegaCount = 12
	omegas := [omegaCount]float64{}
	for i := range omegas {
		omegas[i] = lpplsMidpoint(1, 50, omegaCount, i)
	}
	lanes := lpplsSimdLanes()
	groups := (omegaCount + lanes - 1) / lanes
	paddedOmegas := make([]float64, lanes)
	cosGroups := make([][]float64, groups)
	sinGroups := make([][]float64, groups)
	for g := range groups {
		cosGroups[g] = make([]float64, n*lanes)
		sinGroups[g] = make([]float64, n*lanes)
	}
	solutions := make([]lpplsCandidateSolution, lanes)
	insert := func(candidate LPPLSShortFit) {
		inserted := false
		for i := range len(seeds) {
			if candidate.RSS < seeds[i].RSS {
				if len(seeds) < 3 {
					seeds = append(seeds, LPPLSShortFit{})
				}
				copy(seeds[i+1:], seeds[i:])
				seeds[i] = candidate
				inserted = true
				break
			}
		}
		if !inserted && len(seeds) < 3 {
			seeds = append(seeds, candidate)
		}
	}
	for k := range 15 {
		tc := .8 + (1.2-.8)*float64(k)/14
		lpplsFillLogDistances(w.times, tc, logDistance)
		for g := range groups {
			valid := min(lanes, omegaCount-g*lanes)
			for lane := range lanes {
				paddedOmegas[lane] = omegas[g*lanes+min(lane, valid-1)]
			}
			lpplsFillGroupSinCos(logDistance, paddedOmegas, cosGroups[g], sinGroups[g])
		}
		for mi := range 8 {
			m := lpplsMidpoint(0, 2, 8, mi)
			lpplsFillPowers(logDistance, m, power)
			for g := range groups {
				valid := min(lanes, omegaCount-g*lanes)
				lpplsSolveCandidates(w.logPrices, power, cosGroups[g], sinGroups[g], valid, w.sumSquares, solutions)
				for lane := 0; lane < valid; lane++ {
					solution := solutions[lane]
					if !solution.ok {
						continue
					}
					oi := g*lanes + lane
					insert(LPPLSShortFit{tc, m, omegas[oi], solution.beta[0], solution.beta[1], solution.beta[2], solution.beta[3], solution.rss})
				}
			}
		}
	}
	return seeds
}
