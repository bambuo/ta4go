package ta

import (
	"math"
	"slices"
)

type genome struct {
	cell   []int
	result *researchScore
}
type geneticState struct {
	parents []genome
	cursor  int64
}

func (e *searchState) finishGeneration(batch [][]int, results []*researchScore) bool {
	e.iterations++
	parents := e.genetic.parents[:0]
	for i, v := range results {
		if v != nil {
			parents = append(parents, genome{batch[i], v})
		}
	}
	slices.SortStableFunc(parents, func(a, b genome) int { return e.compare(*a.result, *b.result) })
	e.genetic.parents = parents
	if len(parents) == 0 {
		return false
	}
	if e.best == nil || e.compare(*parents[0].result, *e.best) < 0 {
		e.best = parents[0].result
	}
	return true
}

func (e *searchState) tournament() []int {
	parents := e.genetic.parents
	best := e.rng.index(len(parents))
	for i := 1; i < e.plan.Genetic.TournamentSize; i++ {
		// 规范化后不同基因可能复用同一评估，平局时保留先抽到的基因。
		pick := e.rng.index(len(parents))
		if e.compare(*parents[pick].result, *parents[best].result) < 0 {
			best = pick
		}
	}
	return parents[best].cell
}
func (e *searchState) child() []int {
	if len(e.genetic.parents) == 0 {
		return e.randomCell()
	}
	v := e.plan.Genetic
	a, b := e.tournament(), e.tournament()
	cell := slices.Clone(a)
	// 先对所有维度交叉，再逐维变异。顺序决定种子对应的随机序列。
	for i := range cell {
		if e.rng.fraction() < v.CrossoverRate && e.rng.next(1) == 0 {
			cell[i] = b[i]
		}
	}
	for i, d := range e.domains {
		if e.rng.fraction() < v.MutationRate {
			cell[i] = e.rng.index(d.size)
		}
	}
	return cell
}
func (e *searchState) genomeAt(index int64) []int {
	cell := make([]int, len(e.domains))
	for i, d := range slices.Backward(e.domains) {
		cell[i] = int(index % int64(d.size))
		index /= int64(d.size)
	}
	return cell
}

func (e *searchState) geneticBatch(size int) [][]int {
	batch := make([][]int, 0, size)
	seen := make(map[string]bool)
	accept := func(cell []int) bool {
		key := gridKey(cell)
		if seen[key] || e.proposed[key] {
			return false
		}
		seen[key] = true
		batch = append(batch, cell)
		return true
	}
	if e.iterations == 0 {
		for range min(int64(size)*100, e.total) {
			accept(e.randomCell())
			if len(batch) == size {
				return batch
			}
		}
		if e.total <= math.MaxInt32 {
			for i := int64(0); i < e.total && len(batch) < size; i++ {
				accept(e.genomeAt(i))
			}
		}
		return batch
	}
	elite := min(size-1, e.plan.Genetic.ElitismCount, len(e.genetic.parents))
	for _, parent := range e.genetic.parents[:elite] {
		batch = append(batch, parent.cell)
		seen[gridKey(parent.cell)] = true
	}
	// 当交叉和变异不能产生新候选时，依次尝试随机采样和确定性扫描。
	next := func() bool {
		for range 1000 {
			if accept(e.child()) {
				return true
			}
		}
		for range 1000 {
			if accept(e.randomCell()) {
				return true
			}
		}
		if e.total <= math.MaxInt32 {
			for range e.total {
				cell := e.genomeAt(e.genetic.cursor)
				e.genetic.cursor = (e.genetic.cursor + 1) % e.total
				if accept(cell) {
					return true
				}
			}
		}
		return false
	}
	for len(batch) < size && next() {
	}
	if len(batch) == elite {
		e.reason = "NO_IMPROVEMENT"
		return nil
	}
	return batch
}
