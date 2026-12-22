package ta

import (
	"math"
	"sort"
)

type lpplsVertex struct {
	point [3]float64
	value float64
}

func lpplsObjective(logPrices []float64, best *LPPLSShortFit, point [3]float64) float64 {
	fit, ok := SolveLPPLSAt(logPrices, point[0], point[1], point[2])
	if !ok {
		return math.MaxFloat64
	}
	if fit.RSS < best.RSS {
		*best = fit
	}
	return fit.RSS
}

// RefineLPPLSShort 使用 Nelder–Mead 单纯形精修固定种子的临界时间、m 与 omega。
func RefineLPPLSShort(logPrices []float64, seed LPPLSShortFit) LPPLSShortFit {
	best := seed
	steps := [3]float64{.02, .1, 1.0}
	vertices := make([]lpplsVertex, 4)
	vertices[0] = lpplsVertex{point: [3]float64{seed.TC, seed.M, seed.Omega}, value: lpplsObjective(logPrices, &best, vertices[0].point)}
	for i := range 3 {
		p := [3]float64{seed.TC, seed.M, seed.Omega}
		p[i] += steps[i]
		vertices[i+1] = lpplsVertex{point: p, value: lpplsObjective(logPrices, &best, p)}
	}
	sort.SliceStable(vertices, func(i, j int) bool { return vertices[i].value < vertices[j].value })
	evaluations := 4
	for ; evaluations < 300; evaluations++ {
		lo, hi := vertices[0], vertices[3]
		spanValue := hi.value - lo.value
		spanPoint := 0.0
		for j := range 3 {
			spanPoint = math.Max(spanPoint, math.Abs(hi.point[j]-lo.point[j]))
		}
		if spanValue <= 1e-14+1e-10*math.Max(math.Abs(lo.value), math.Abs(hi.value)) && spanPoint <= 1e-10*math.Max(1, math.Max(math.Abs(lo.point[0]), math.Abs(hi.point[0]))) {
			break
		}
		centroid := [3]float64{}
		for i := range 3 {
			for j := range 3 {
				centroid[j] += vertices[i].point[j] / 3
			}
		}
		combine := func(alpha float64) [3]float64 {
			var p [3]float64
			for j := range 3 {
				p[j] = centroid[j] + alpha*(centroid[j]-vertices[3].point[j])
			}
			return p
		}
		reflected := combine(1)
		refValue := lpplsObjective(logPrices, &best, reflected)
		evaluations++
		if refValue < vertices[0].value {
			expanded := combine(2)
			expValue := lpplsObjective(logPrices, &best, expanded)
			evaluations++
			if expValue < refValue {
				vertices[3] = lpplsVertex{expanded, expValue}
			} else {
				vertices[3] = lpplsVertex{reflected, refValue}
			}
		} else if refValue < vertices[2].value {
			vertices[3] = lpplsVertex{reflected, refValue}
		} else {
			var contracted [3]float64
			if refValue < vertices[3].value {
				contracted = combine(.5)
			} else {
				contracted = [3]float64{centroid[0] + .5*(vertices[3].point[0]-centroid[0]), centroid[1] + .5*(vertices[3].point[1]-centroid[1]), centroid[2] + .5*(vertices[3].point[2]-centroid[2])}
			}
			contractValue := lpplsObjective(logPrices, &best, contracted)
			evaluations++
			if contractValue < math.Min(refValue, vertices[3].value) {
				vertices[3] = lpplsVertex{contracted, contractValue}
			} else {
				for i := 1; i < 4; i++ {
					for j := range 3 {
						vertices[i].point[j] = vertices[0].point[j] + .5*(vertices[i].point[j]-vertices[0].point[j])
					}
					vertices[i].value = lpplsObjective(logPrices, &best, vertices[i].point)
					evaluations++
				}
			}
		}
		sort.SliceStable(vertices, func(i, j int) bool { return vertices[i].value < vertices[j].value })
	}
	return best
}

// FitLPPLSShort 对三组网格种子分别精修并返回 RSS 最低的拟合。
func FitLPPLSShort(logPrices []float64) (LPPLSShortFit, bool) {
	seeds := LPPLSGridSeeds(logPrices)
	if len(seeds) == 0 {
		return LPPLSShortFit{}, false
	}
	best := RefineLPPLSShort(logPrices, seeds[0])
	for _, seed := range seeds[1:] {
		candidate := RefineLPPLSShort(logPrices, seed)
		if candidate.RSS < best.RSS {
			best = candidate
		}
	}
	return best, true
}
