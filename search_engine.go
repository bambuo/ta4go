package ta

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// SearchPlan 的零值按网格顺序枚举。遗传搜索和粒子群搜索使用各自独立的随机序列。
type SearchPlan struct {
	Seed                                   int64
	Genetic                                *GeneticSettings
	Swarm                                  *SwarmSettings
	MaxIterations, NoImprovementIterations int
}

type GeneticSettings struct {
	PopulationSize, ElitismCount, TournamentSize int
	CrossoverRate, MutationRate                  float64
}

type SwarmSettings struct {
	SwarmSize                                                         int
	InertiaWeight, CognitiveWeight, SocialWeight, VelocityClampFactor float64
}

func DefaultGeneticSettings() GeneticSettings { return GeneticSettings{50, 2, 5, .9, .1} }
func DefaultSwarmSettings() SwarmSettings     { return SwarmSettings{50, .7298, 1.49618, 1.49618, .2} }

func (p SearchPlan) kind() string {
	if p.Genetic != nil {
		return "GENETIC"
	}
	if p.Swarm != nil {
		return "PARTICLE_SWARM"
	}
	return "GRID"
}

// 记录字符串将整数浮点数写成带小数点的形式，参与目标标识计算。
func settingText(x float64) string {
	format := func(s string) string {
		if !strings.Contains(s, ".") {
			return s + ".0"
		}
		return s
	}
	if x == 0 || math.Abs(x) >= .001 && math.Abs(x) < 1e7 {
		return format(strconv.FormatFloat(x, 'f', -1, 64))
	}
	m, e, _ := strings.Cut(strconv.FormatFloat(x, 'E', -1, 64), "E")
	n, _ := strconv.Atoi(e)
	return format(m) + "E" + strconv.Itoa(n)
}
func (p SearchPlan) settings() string {
	if v := p.Genetic; v != nil {
		return fmt.Sprintf("GeneticSettings[populationSize=%d, elitismCount=%d, tournamentSize=%d, crossoverRate=%s, mutationRate=%s]", v.PopulationSize, v.ElitismCount, v.TournamentSize, settingText(v.CrossoverRate), settingText(v.MutationRate))
	}
	if v := p.Swarm; v != nil {
		return fmt.Sprintf("SwarmSettings[swarmSize=%d, inertiaWeight=%s, cognitiveWeight=%s, socialWeight=%s, velocityClampFactor=%s]", v.SwarmSize, settingText(v.InertiaWeight), settingText(v.CognitiveWeight), settingText(v.SocialWeight), settingText(v.VelocityClampFactor))
	}
	return ""
}
func (p SearchPlan) validate(domains []ParameterDomain) error {
	if p.MaxIterations < 0 || p.MaxIterations > math.MaxInt32 || p.NoImprovementIterations < 0 || p.NoImprovementIterations > math.MaxInt32 || p.Genetic != nil && p.Swarm != nil || p.kind() == "GRID" && p.Seed != 0 {
		return errors.New("搜索计划的迭代限制、算法或随机种子无效")
	}
	unit := func(x float64) bool { return x >= 0 && x <= 1 }
	if v := p.Genetic; v != nil {
		if v.PopulationSize < 2 || v.PopulationSize > 65536 || v.ElitismCount < 0 || v.ElitismCount >= v.PopulationSize || v.TournamentSize < 2 || v.TournamentSize > v.PopulationSize || !unit(v.CrossoverRate) || !unit(v.MutationRate) {
			return errors.New("遗传搜索的种群、精英、锦标赛规模或概率无效")
		}
	}
	if v := p.Swarm; v != nil {
		if v.SwarmSize < 2 || v.SwarmSize > 65536 || !unit(v.InertiaWeight) || !(v.CognitiveWeight >= 0 && v.SocialWeight >= 0 && v.VelocityClampFactor > 0) {
			return errors.New("粒子群规模、惯性、学习系数或速度限制无效")
		}
		for _, d := range domains {
			if d.axis == nil {
				return fmt.Errorf("粒子群仅支持数值参数，%s 不是数值域", d.name)
			}
			span := d.axis.upper - d.axis.lower
			if math.IsInf(span, 0) || math.IsInf(max(v.CognitiveWeight, v.SocialWeight, v.VelocityClampFactor)*max(1, span), 0) {
				return errors.New("粒子群速度范围超出浮点表示能力")
			}
		}
	}
	return nil
}

// lcgRandom 是 48 位线性同余伪随机数（乘数 0x5DEECE66D、增量 11），索引取值采用 31 位拒绝采样，每次研究单独初始化。
type lcgRandom uint64

func (r *lcgRandom) next(bits int) uint64 {
	*r = (*r*0x5deece66d + 11) & ((1 << 48) - 1)
	return uint64(*r) >> (48 - bits)
}
func (r *lcgRandom) index(n int) int {
	if n&(n-1) == 0 {
		return int(uint64(n) * r.next(31) >> 31)
	}
	for {
		bits := r.next(31)
		v := bits % uint64(n)
		if bits-v+uint64(n-1) <= math.MaxInt32 {
			return int(v)
		}
	}
}
func (r *lcgRandom) fraction() float64 { return float64(r.next(26)<<27+r.next(27)) / (1 << 53) }

type searchState struct {
	plan               SearchPlan
	domains            []ParameterDomain
	compare            func(researchScore, researchScore) int
	rng                lcgRandom
	total              int64
	proposed           map[string]bool
	iterations, streak int
	reason             string
	best               *researchScore
	genetic            geneticState
	swarm              swarmState
	grid               []int
}

func newSearch(p SearchPlan, domains []ParameterDomain, compare func(researchScore, researchScore) int) *searchState {
	e := &searchState{plan: p, domains: domains, compare: compare, rng: lcgRandom(uint64(p.Seed) ^ 0x5deece66d), total: 1, proposed: make(map[string]bool), grid: make([]int, len(domains))}
	for _, d := range domains {
		if e.total > math.MaxInt64/int64(d.size) {
			e.total = math.MaxInt64
			break
		}
		e.total *= int64(d.size)
	}
	return e
}

// 规范化前每个域内的值唯一，原始网格坐标可直接作为去重键。
func gridKey(indices []int) string {
	buf := make([]byte, 0, 4*len(indices))
	for _, x := range indices {
		buf = binary.LittleEndian.AppendUint32(buf, uint32(x))
	}
	return string(buf)
}
func (e *searchState) randomCell() []int {
	cell := make([]int, len(e.domains))
	for i, d := range e.domains {
		cell[i] = e.rng.index(d.size)
	}
	return cell
}
func (e *searchState) exhausted() bool { return int64(len(e.proposed)) >= e.total }
func (e *searchState) stalled() bool {
	return e.plan.NoImprovementIterations > 0 && e.streak >= e.plan.NoImprovementIterations
}
func (e *searchState) limited() bool {
	return e.plan.MaxIterations > 0 && e.iterations >= e.plan.MaxIterations
}
func (e *searchState) propose(limit int) [][]int {
	if e.plan.Genetic == nil && e.plan.Swarm == nil {
		if limit <= 0 {
			return nil
		}
		batch := [][]int{slices.Clone(e.grid)}
		if !advanceGrid(e.domains, e.grid) {
			e.reason = "SEARCH_SPACE_EXHAUSTED"
		}
		return batch
	}
	if e.limited() {
		e.reason = "ITERATION_LIMIT"
		return nil
	}
	if limit <= 0 {
		return nil
	}
	if e.plan.Swarm != nil {
		return e.swarmBatch(limit)
	}
	batch := e.geneticBatch(min(limit, e.plan.Genetic.PopulationSize))
	for _, cell := range batch {
		e.proposed[gridKey(cell)] = true
	}
	return batch
}

// 同分时排名可因修复次数而改变，停滞计数只在主分数改善时清零。
func (e *searchState) finish(batch [][]int, results []*researchScore) {
	if e.plan.Genetic == nil && e.plan.Swarm == nil {
		return
	}
	old := e.best
	var valid bool
	if e.plan.Genetic != nil {
		valid = e.finishGeneration(batch, results)
	} else {
		valid = e.finishSwarm(results)
	}
	if e.exhausted() {
		e.reason = "SEARCH_SPACE_EXHAUSTED"
		return
	}
	if !valid {
		return
	}
	if old == nil || compareResearchScores(e.best.Score, old.Score) != 0 {
		e.streak = 0
	} else {
		e.streak++
	}
	if e.stalled() {
		e.reason = "NO_IMPROVEMENT"
	}
}
