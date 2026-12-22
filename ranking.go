package ta

import (
	"cmp"
	"container/heap"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/biuware/ta4go/num"
)

// RankingCriterion 用名称标识报表中的分数。默认取较大值，提供 BetterThan 后由它决定优劣。
type RankingCriterion struct {
	Name       string
	Calculate  Criterion
	Minimize   bool
	BetterThan func(num.Num, num.Num) bool
}

// ChooseBest 按输入顺序回测，同分时保留最先出现的策略。
// 约定首项默认做多，后续回测才使用指定方向。
func (c RankingCriterion) ChooseBest(s *Series, e Execution, strategies []Strategy) (Strategy, error) {
	if s == nil || c.Calculate == nil || len(strategies) == 0 || e.Side > Sell {
		return Strategy{}, fmt.Errorf("选择策略需要行情、评价指标、有效方向和至少一项策略")
	}
	var best Strategy
	var score num.Num
	for i, strategy := range strategies {
		config := e
		if i == 0 {
			config.Side = Buy
		}
		r, err := s.Backtest(strategy, config)
		if err != nil {
			return Strategy{}, fmt.Errorf("策略 %d 回测失败，%w", i, err)
		}
		value := c.Calculate(s, r)
		if i == 0 || c.better(value, score) {
			best, score = strategy, value
		}
	}
	return best, nil
}

func (c RankingCriterion) better(a, b num.Num) bool {
	if c.BetterThan != nil {
		return c.BetterThan(a, b)
	}
	if c.Minimize {
		return a.Less(b)
	}
	return b.Less(a)
}
func (c RankingCriterion) compare(a, b num.Num) int {
	if c.better(a, b) {
		return -1
	}
	if c.better(b, a) {
		return 1
	}
	return 0
}

type MissingValuePolicy uint8

const (
	WorstScore MissingValuePolicy = iota
	RenormalizeWeights
	ExcludeStatement
)

type WeightedCriterion = WeightedValue[RankingCriterion]
type CriterionNormalizer func(criterion RankingCriterion, raw, best, worst, prototype num.Num) num.Num

// RankingProfile 的权重必须非负且至少一个为正。自定义归一化结果会裁剪到零至一。
type RankingProfile struct {
	Criteria  []WeightedCriterion
	Normalize CriterionNormalizer
	Missing   MissingValuePolicy
}

type RankedTradingStatement struct {
	Statement                   TradingStatement
	CompositeScore              num.Num
	RawScores, NormalizedScores MetricValues
	OriginalIndex               int
}

// DirectionAwareMinMax 以最优值为一，最差值为零。所有有效值相同时统一计一分。
func DirectionAwareMinMax(_ RankingCriterion, raw, best, worst, proto num.Num) num.Num {
	raw, best, worst = metricValue(proto, raw), metricValue(proto, best), metricValue(proto, worst)
	if raw.IsNaN() || best.IsNaN() || worst.IsNaN() {
		return num.NaN()
	}
	if best.Equal(worst) {
		return proto.FromFloat(1)
	}
	if worst.Less(best) {
		return raw.Sub(worst).Div(best.Sub(worst))
	}
	return worst.Sub(raw).Div(worst.Sub(best))
}

func (p RankingProfile) weights(proto num.Num) []WeightedCriterion {
	if p.Missing > ExcludeStatement || len(p.Criteria) == 0 {
		panic("排名需要有效的缺失值策略和至少一个指标")
	}
	seen := make(map[string]bool)
	weights := slices.Clone(p.Criteria)
	for i, item := range weights {
		c := item.Value
		if c.Calculate == nil || strings.TrimSpace(c.Name) == "" || seen[c.Name] {
			panic("排名指标缺少名称、计算方法或名称重复")
		}
		seen[c.Name] = true
		if item.Weight.IsNaN() || math.IsInf(item.Weight.Float64(), 0) || item.Weight.Less(num.Int(0)) {
			panic("排名权重必须为非负有限数值")
		}
		weights[i].Weight = metricValue(proto, item.Weight)
	}
	return NormalizeWeights(weights, proto)
}

func (p RankingProfile) rank(s *Series, statements []TradingStatement) []RankedTradingStatement {
	proto := num.Int(0)
	if s.Len() > 0 {
		proto = s.Bar(0).Close
	}
	weights := p.weights(proto)
	if p.Normalize == nil {
		p.Normalize = DirectionAwareMinMax
	}
	best, worst := make([]num.Num, len(weights)), make([]num.Num, len(weights))
	for i := range weights {
		best[i], worst[i] = num.NaN(), num.NaN()
	}
	raw := make([]MetricValues, len(statements))
	for i, statement := range statements {
		raw[i] = make(MetricValues, len(weights))
		for j, item := range weights {
			c := item.Value
			v := c.Calculate(s, statement.Record)
			raw[i][c.Name] = v
			if v.IsNaN() {
				continue
			}
			if best[j].IsNaN() || c.better(v, best[j]) {
				best[j] = v
			}
			if worst[j].IsNaN() || c.better(worst[j], v) {
				worst[j] = v
			}
		}
	}
	ranked := make([]RankedTradingStatement, 0, len(statements))
nextStatement:
	for i, statement := range statements {
		normalized := make(MetricValues, len(weights))
		total, active := proto.FromFloat(0), proto.FromFloat(0)
		for j, item := range weights {
			c := item.Value
			score := raw[i][c.Name]
			if !score.IsNaN() {
				score = p.Normalize(c, score, best[j], worst[j], proto)
			}
			if score.IsNaN() {
				switch p.Missing {
				case ExcludeStatement:
					continue nextStatement
				case RenormalizeWeights:
					normalized[c.Name] = score
					continue
				}
			}
			score = unitProbability(proto, score)
			normalized[c.Name] = score
			total = total.Add(item.Weight.Mul(score))
			active = active.Add(item.Weight)
		}
		if p.Missing == RenormalizeWeights && !active.IsZero() {
			total = total.Div(active)
		}
		ranked = append(ranked, RankedTradingStatement{statement, total, raw[i], normalized, i})
	}
	slices.SortFunc(ranked, func(a, b RankedTradingStatement) int {
		return cmp.Or(compareNumbers(b.CompositeScore, a.CompositeScore), cmp.Compare(a.OriginalIndex, b.OriginalIndex))
	})
	return ranked
}

func (r StrategyWalkResult) TradingStatements() []TradingStatement {
	out := make([]TradingStatement, len(r.Folds))
	for i, f := range r.Folds {
		out[i] = f.TradingStatement
	}
	return out
}
func (r StrategyWalkResult) RankTradingStatements(p RankingProfile) []RankedTradingStatement {
	return p.rank(r.Series, r.TradingStatements())
}
func (r BacktestResult) RankTradingStatements(p RankingProfile) []RankedTradingStatement {
	return p.rank(r.Series, r.Statements)
}
func (r BacktestResult) TopStrategiesWeighted(limit int, p RankingProfile) []TradingStatement {
	if limit < 0 {
		panic("保留数量不能为负")
	}
	if limit == 0 {
		return nil
	}
	ranked := r.RankTradingStatements(p)
	out := make([]TradingStatement, min(limit, len(ranked)))
	for i := range out {
		out[i] = ranked[i].Statement
		out[i].Scores = maps.Clone(ranked[i].RawScores)
	}
	return out
}

// 保留最差项在堆顶；堆内并列项的顺序会影响多指标筛选的最终结果。
type worstHeap[T any] struct {
	entries []T
	compare func(T, T) int
}

func (h worstHeap[T]) Len() int           { return len(h.entries) }
func (h worstHeap[T]) Less(i, j int) bool { return h.compare(h.entries[i], h.entries[j]) > 0 }
func (h worstHeap[T]) Swap(i, j int)      { h.entries[i], h.entries[j] = h.entries[j], h.entries[i] }
func (h *worstHeap[T]) Push(v any)        { h.entries = append(h.entries, v.(T)) }
func (h *worstHeap[T]) Pop() any {
	last := h.Len() - 1
	v := h.entries[last]
	h.entries = slices.Delete(h.entries, last, last+1)
	return v
}

// TopStrategies 按指标声明顺序逐项比较。保留量小于总数整除四时，逐项入堆并即时淘汰最差项。
func (r BacktestResult) TopStrategies(limit int, criteria ...RankingCriterion) []TradingStatement {
	if limit < 0 || len(criteria) == 0 {
		panic("保留数量或排名指标无效")
	}
	if limit == 0 {
		return nil
	}
	type scored struct {
		statement TradingStatement
		values    []num.Num
	}
	compare := func(a, b scored) int {
		for i, c := range criteria {
			if order := c.compare(a.values[i], b.values[i]); order != 0 {
				return order
			}
		}
		return 0
	}
	h := worstHeap[scored]{compare: compare}
	small := limit < len(r.Statements)/4
	for _, statement := range r.Statements {
		statement.Scores = make(MetricValues, len(criteria))
		values := make([]num.Num, len(criteria))
		for j, c := range criteria {
			values[j] = c.Calculate(r.Series, statement.Record)
			statement.Scores[c.Name] = values[j]
		}
		v := scored{statement, values}
		if small {
			heap.Push(&h, v)
			if h.Len() > limit {
				heap.Pop(&h)
			}
		} else {
			h.entries = append(h.entries, v)
		}
	}
	slices.SortStableFunc(h.entries, compare)
	out := make([]TradingStatement, min(limit, h.Len()))
	for i := range out {
		out[i] = h.entries[i].statement
	}
	return out
}
