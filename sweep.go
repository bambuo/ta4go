package ta

import (
	"math"
	"slices"
)

// ParameterSweep 在同一行情上比较参数取值。默认目标是覆盖 90% 的平均共享方差。
type ParameterSweep[T comparable] struct {
	series            *Series
	values            []T
	sources           []redundancySource
	coverage, minimum float64
}

func (a *IndicatorRedundancy) Sweep[T comparable](factory func(T) Indicator, values []T) *ParameterSweep[T] {
	if factory == nil || len(values) == 0 || len(values) > MaxSweepValues {
		panic("扫描需要指标工厂和 1 至 512 个参数值")
	}
	scan := &ParameterSweep[T]{series: a.series, values: slices.Clone(values)}
	seen := make(map[T]bool)
	for _, v := range scan.values {
		if seen[v] || v != v {
			panic("扫描参数不能重复或为 NaN")
		}
		seen[v] = true
	}
	for _, v := range scan.values {
		x := factory(v)
		if x.series != a.series {
			panic("扫描指标必须来自当前行情")
		}
		scan.sources = append(scan.sources, redundancySource{x: x})
	}
	return scan
}

func (s *ParameterSweep[T]) View(view RedundancyView) *ParameterSweep[T] {
	if view > LevelView {
		panic("扫描视图无效")
	}
	for i := range s.sources {
		s.sources[i].view = view
	}
	return s
}
func (s *ParameterSweep[T]) Coverage(coverage float64) *ParameterSweep[T] {
	if s.minimum != 0 {
		panic("不能同时指定覆盖率和最低共享方差")
	}
	s.coverage = requireShare(coverage)
	return s
}
func (s *ParameterSweep[T]) MinimumShare(share float64) *ParameterSweep[T] {
	if s.coverage != 0 {
		panic("不能同时指定覆盖率和最低共享方差")
	}
	s.minimum = requireShare(share)
	return s
}

type SweepGroup[T comparable] struct {
	Representative T
	Members        []T
	MinimumShare   float64
}

type SweepReport[T comparable] struct {
	StartIndex, EndIndex, SampleCount int
	Values                            []T
	Groups                            []SweepGroup[T]
	Coverage                          float64
	CoverageCurve                     []float64
	positions                         map[T]int
	share                             [][]float64
	owners                            []int
}

func (r SweepReport[T]) Representatives() []T {
	out := make([]T, len(r.Groups))
	for i, g := range r.Groups {
		out[i] = g.Representative
	}
	return out
}
func (r SweepReport[T]) position(value T) int {
	i, ok := r.positions[value]
	if !ok {
		panic("指定参数未参与扫描")
	}
	return i
}
func (r SweepReport[T]) RepresentativeOf(value T) T { return r.Values[r.owners[r.position(value)]] }
func (r SweepReport[T]) SharedVariance(first, second T) float64 {
	return r.share[r.position(first)][r.position(second)]
}

// greedyCover 每轮选择使整体覆盖率最高的代表，得分相同时保留先输入的参数。
func greedyCover(share [][]float64) (order []int, curve []float64) {
	best := make([]float64, len(share))
	chosen := make([]bool, len(share))
	for len(order) < len(share) {
		pick, total := -1, -1.0
		for i, row := range share {
			if chosen[i] {
				continue
			}
			sum := 0.0
			for j, v := range row {
				sum += max(best[j], v)
			}
			if sum > total {
				pick, total = i, sum
			}
		}
		chosen[pick] = true
		order = append(order, pick)
		for j, v := range share[pick] {
			best[j] = max(best[j], v)
		}
		covered := total / float64(len(share))
		curve = append(curve, covered)
		if covered >= 1 {
			break
		}
	}
	return order, curve
}

func nearestOwners(share [][]float64, representatives []int) []int {
	owners := make([]int, len(share))
	for i := range owners {
		best := representatives[0]
		for _, j := range representatives {
			if j == i {
				best = j
				break
			}
			if share[j][i] > share[best][i] {
				best = j
			}
		}
		owners[i] = best
	}
	return owners
}

// bandOwners 只合并输入顺序上相邻、组内任意两项均达标的参数。
func bandOwners(share [][]float64, minimum float64) []int {
	owners := make([]int, len(share))
	for start := 0; start < len(share); {
		end := start + 1
	extend:
		for end < len(share) {
			for i := start; i < end; i++ {
				if share[i][end] < minimum {
					break extend
				}
			}
			end++
		}
		center, best := start, -1.0
		for i := start; i < end; i++ {
			worst := slices.Min(share[i][start:end])
			if worst > best {
				center, best = i, worst
			}
		}
		for i := start; i < end; i++ {
			owners[i] = center
		}
		start = end
	}
	return owners
}

func (s *ParameterSweep[T]) Analyze() SweepReport[T] {
	samples := readRedundancy(s.series, s.sources)
	n := len(s.values)
	r := SweepReport[T]{StartIndex: samples.start, EndIndex: samples.end, SampleCount: samples.count, Values: slices.Clone(s.values), Coverage: math.NaN(), positions: make(map[T]int, n), share: samples.correlations(0, samples.count)}
	for i, v := range s.values {
		r.positions[v] = i
	}
	if samples.count < MinRedundancySamples {
		r.owners = make([]int, n)
		for i, v := range s.values {
			r.owners[i] = i
			r.Groups = append(r.Groups, SweepGroup[T]{v, []T{v}, math.NaN()})
		}
		return r
	}
	// 常量序列在报告中的相关性未定义，但它自身可以充当自己的代表。
	share := floatMatrix(n, n)
	for i, row := range r.share {
		for j, c := range row {
			row[j] = c * c
			if i == j {
				share[i][j] = 1
			} else if !math.IsNaN(c) {
				share[i][j] = row[j]
			}
		}
	}
	order, curve := greedyCover(share)
	r.CoverageCurve = curve
	if s.minimum > 0 {
		r.owners = bandOwners(share, s.minimum)
	} else {
		goal := s.coverage
		if goal == 0 {
			goal = .9
		}
		needed := 1
		for needed < len(curve) && curve[needed-1] < goal {
			needed++
		}
		r.owners = nearestOwners(share, order[:needed])
	}
	total := 0.0
	for i, rep := range s.values {
		if r.owners[i] != i {
			continue
		}
		group := SweepGroup[T]{Representative: rep, MinimumShare: 1}
		for j, owner := range r.owners {
			if owner != i {
				continue
			}
			group.Members = append(group.Members, s.values[j])
			group.MinimumShare = min(group.MinimumShare, r.share[i][j])
			total += share[i][j]
		}
		r.Groups = append(r.Groups, group)
	}
	r.Coverage = total / float64(n)
	return r
}
