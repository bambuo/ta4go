package ta

import (
	"cmp"
	"math"
	"slices"
	"strings"
)

// RedundancyView 选择逐根差值、对数变化或原始水平。
type RedundancyView uint8

const (
	ChangeView RedundancyView = iota
	LogChangeView
	LevelView
)

const (
	MaxRedundancyIndicators = 128
	MaxRedundancyBlocks     = 64
	MaxSweepValues          = 512
)

type IndicatorRedundancy struct {
	series    *Series
	sources   []redundancySource
	threshold float64
	blocks    int
}

// Redundancy 按添加顺序筛选，优先保留较早加入的指标。
func (s *Series) Redundancy() *IndicatorRedundancy {
	if s == nil {
		panic("冗余分析缺少行情")
	}
	return &IndicatorRedundancy{series: s, threshold: .9, blocks: 4}
}

func (a *IndicatorRedundancy) Add(name string, x Indicator, view ...RedundancyView) *IndicatorRedundancy {
	if strings.TrimSpace(name) == "" || x.series != a.series {
		panic("指标名不能为空且指标必须来自当前行情")
	}
	if len(a.sources) >= MaxRedundancyIndicators {
		panic("冗余分析最多支持 128 个指标")
	}
	for _, v := range a.sources {
		if v.name == name {
			panic("指标名称重复，" + name)
		}
	}
	if len(view) > 1 || len(view) == 1 && view[0] > LevelView {
		panic("冗余分析视图无效")
	}
	v := ChangeView
	if len(view) > 0 {
		v = view[0]
	}
	a.sources = append(a.sources, redundancySource{name, x, v})
	return a
}
func requireShare(v float64) float64 {
	if !(v > 0 && v <= 1) {
		panic("方差比例必须大于零且不超过一")
	}
	return v
}
func (a *IndicatorRedundancy) Threshold(v float64) *IndicatorRedundancy {
	a.threshold = requireShare(v)
	return a
}
func (a *IndicatorRedundancy) Blocks(n int) *IndicatorRedundancy {
	if n < 1 || n > MaxRedundancyBlocks {
		panic("分段数必须在 1 至 64 之间")
	}
	a.blocks = n
	return a
}

type RedundancyVerdict struct {
	Name                                      string
	Redundant                                 bool
	SharedVariance, WorstPeriodSharedVariance float64
	ExplainedBy                               []string
	UniqueShare                               float64
}

type RedundancyPair struct {
	First, Second                                          string
	Correlation, SharedVariance, WorstPeriodSharedVariance float64
}

type RedundancyReport struct {
	StartIndex, EndIndex, SampleCount, Blocks int
	Threshold                                 float64
	Verdicts                                  []RedundancyVerdict
	Pairs                                     []RedundancyPair
}

func (r RedundancyReport) names(dropped bool) []string {
	var names []string
	for _, v := range r.Verdicts {
		if v.Redundant == dropped {
			names = append(names, v.Name)
		}
	}
	return names
}
func (r RedundancyReport) Kept() []string    { return r.names(false) }
func (r RedundancyReport) Dropped() []string { return r.names(true) }
func (r RedundancyReport) Explain(name string) RedundancyVerdict {
	for _, v := range r.Verdicts {
		if v.Name == name {
			v.ExplainedBy = slices.Clone(v.ExplainedBy)
			return v
		}
	}
	panic("未知的分析指标，" + name)
}
func (r RedundancyReport) UniqueShare(name string) float64 { return r.Explain(name).UniqueShare }
func (r RedundancyReport) Pair(first, second string) RedundancyPair {
	for _, p := range r.Pairs {
		if p.First == first && p.Second == second {
			return p
		}
		if p.First == second && p.Second == first {
			p.First, p.Second = first, second
			return p
		}
	}
	panic("查询需要两个不同的已分析指标")
}

func explainShare(kept []int, share func([]int) float64, goal float64) []int {
	remaining := slices.Clone(kept)
	chosen := make([]int, 0, len(kept))
	for reached := 0.0; len(remaining) > 0 && reached < goal; {
		best := 0
		reached = math.Inf(-1)
		for i, v := range remaining {
			if value := share(append(chosen, v)); value > reached {
				best, reached = i, value
			}
		}
		chosen = append(chosen, remaining[best])
		remaining = slices.Delete(remaining, best, best+1)
	}
	return chosen
}

// Analyze 用最弱分段的调整决定系数判断冗余。无法形成完整分段时仍报告全样本相关性。
func (a *IndicatorRedundancy) Analyze() RedundancyReport {
	if len(a.sources) == 0 {
		panic("请至少添加一个指标")
	}
	samples := readRedundancy(a.series, a.sources)
	whole := samples.correlations(0, samples.count)
	periods := samples.periods(a.blocks, whole)
	r := RedundancyReport{StartIndex: samples.start, EndIndex: samples.end, SampleCount: samples.count, Threshold: a.threshold, Blocks: a.blocks}
	var kept []int
	for candidate, src := range a.sources {
		all := func(indices []int) float64 { share, _ := fitShare(whole, candidate, indices); return share }
		byPeriod := func(indices []int) float64 { return worstShare(periods, candidate, indices) }
		shared, worst := all(kept), byPeriod(kept)
		var explaining []int
		// 联合拟合耗尽自由度时，逐对检查是否有单个指标已足以解释该候选。
		if math.IsNaN(worst) && len(periods) > 0 {
			for _, j := range kept {
				pair := byPeriod([]int{j})
				if pair >= a.threshold && !(pair <= worst) {
					worst, explaining = pair, []int{j}
				}
			}
		}
		redundant := len(kept) > 0 && worst >= a.threshold
		if len(explaining) == 0 {
			if redundant {
				explaining = explainShare(kept, byPeriod, a.threshold)
			} else if !math.IsNaN(shared) {
				explaining = explainShare(kept, all, shared-.01)
			}
		}
		var names []string
		for _, j := range explaining {
			names = append(names, a.sources[j].name)
		}
		others := make([]int, 0, len(a.sources)-1)
		for j := range a.sources {
			if j != candidate {
				others = append(others, j)
			}
		}
		r.Verdicts = append(r.Verdicts, RedundancyVerdict{src.name, redundant, shared, worst, names, 1 - all(others)})
		if !redundant {
			kept = append(kept, candidate)
		}
	}
	for i, src := range a.sources {
		for j := i + 1; j < len(a.sources); j++ {
			corr := whole[i][j]
			worst := math.NaN()
			if len(periods) > 0 {
				worst = math.Inf(1)
				for _, p := range periods {
					v := p.matrix[i][j]
					worst = min(worst, v*v)
				}
			}
			r.Pairs = append(r.Pairs, RedundancyPair{src.name, a.sources[j].name, corr, corr * corr, worst})
		}
	}
	slices.SortStableFunc(r.Pairs, func(x, y RedundancyPair) int { return cmp.Compare(y.SharedVariance, x.SharedVariance) })
	return r
}
