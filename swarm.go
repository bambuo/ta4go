package ta

import (
	"math"
	"slices"
)

type numericAxis struct {
	lower, upper, step float64
	distinct           []float64
}

func (a *numericAxis) point(i int) float64 {
	if a.distinct != nil {
		return a.distinct[i]
	}
	return a.lower + float64(float64(i)*a.step)
}
func (d ParameterDomain) project(x float64) int {
	a := d.axis
	if v := a.distinct; v != nil {
		i, ok := slices.BinarySearch(v, x)
		if ok || i == 0 {
			return i
		}
		if i == len(v) || x-v[i-1] <= v[i]-x {
			return i - 1
		}
		return i
	}
	offset := (x - a.lower) / a.step
	if math.IsNaN(offset) || offset <= 0 {
		return 0
	}
	if offset >= float64(d.size-1) {
		return d.size - 1
	}
	return int(math.Round(offset))
}

type particle struct {
	position, velocity, bestPosition []float64
	best                             *researchScore
}
type swarmState struct {
	particles    []particle
	bestPosition []float64
	cursor       []int
}

func (e *searchState) finishSwarm(results []*researchScore) bool {
	valid := false
	for i, v := range results {
		if v == nil {
			continue
		}
		valid = true
		p := &e.swarm.particles[i]
		if p.best == nil || e.compare(*v, *p.best) < 0 {
			p.best = v
			p.bestPosition = slices.Clone(p.position)
		}
	}
	for _, p := range e.swarm.particles {
		if p.best != nil && (e.best == nil || e.compare(*p.best, *e.best) < 0) {
			e.best = p.best
			e.swarm.bestPosition = p.bestPosition
		}
	}
	return valid
}

func (e *searchState) swarmBatch(limit int) [][]int {
	s := &e.swarm
	size := min(e.plan.Swarm.SwarmSize, limit)
	if s.particles == nil {
		s.particles = make([]particle, size)
		for i := range s.particles {
			x := make([]float64, len(e.domains))
			for j, d := range e.domains {
				a := d.axis
				x[j] = a.lower + float64(e.rng.fraction()*(a.upper-a.lower))
			}
			s.particles[i] = particle{position: x, velocity: make([]float64, len(x))}
		}
	} else {
		e.moveSwarm()
	}
	e.iterations++
	size = min(size, len(s.particles))
	for range 16 {
		batch := make([][]int, size)
		fresh := false
		for i, p := range s.particles[:size] {
			cell := make([]int, len(e.domains))
			for j, d := range e.domains {
				cell[j] = d.project(p.position[j])
			}
			key := gridKey(cell)
			if !e.proposed[key] {
				fresh = true
			}
			e.proposed[key] = true
			batch[i] = cell
		}
		if fresh {
			return batch
		}
		if e.exhausted() {
			e.reason = "SEARCH_SPACE_EXHAUSTED"
			return nil
		}
		if e.limited() {
			e.reason = "ITERATION_LIMIT"
			return nil
		}
		e.streak++
		if e.stalled() {
			break
		}
		e.moveSwarm()
		e.iterations++
	}
	e.reason = "NO_IMPROVEMENT"
	return nil
}

// 尚无有效最优解时，从随机起点顺序搜索未访问的网格，避免整群停在无效区域。
func (e *searchState) resample() {
	cursor := e.swarm.cursor
	if cursor == nil {
		cursor = e.randomCell()
		e.swarm.cursor = cursor
	}
	assigned := make(map[string]bool)
	for _, p := range e.swarm.particles {
		start := slices.Clone(cursor)
		for {
			id := gridKey(cursor)
			if !e.proposed[id] && !assigned[id] {
				assigned[id] = true
				for i, d := range e.domains {
					p.position[i] = d.axis.point(cursor[i])
					p.velocity[i] = 0
				}
				advanceGrid(e.domains, cursor)
				break
			}
			advanceGrid(e.domains, cursor)
			if slices.Equal(start, cursor) {
				return
			}
		}
	}
}
func (e *searchState) moveSwarm() {
	if e.best == nil {
		e.resample()
		return
	}
	v := e.plan.Swarm
	for _, p := range e.swarm.particles {
		for j, x := range p.position {
			a := e.domains[j].axis
			bound := v.VelocityClampFactor * (a.upper - a.lower)
			r1, r2 := e.rng.fraction(), e.rng.fraction()
			pull := 0.0
			if p.best != nil {
				pull = p.bestPosition[j] - x
			}
			// 每一项单独舍入，避免融合乘加导致边界位置落入相邻网格。
			velocity := float64(v.InertiaWeight*p.velocity[j]) + float64(v.CognitiveWeight*r1*pull) + float64(v.SocialWeight*r2*(e.swarm.bestPosition[j]-x))
			velocity = min(bound, max(-bound, velocity))
			x += velocity
			if x < a.lower || x > a.upper {
				x = min(a.upper, max(a.lower, x))
				velocity = 0
			}
			p.position[j], p.velocity[j] = x, velocity
		}
	}
}
