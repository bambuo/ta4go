package ta

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/biuware/ta4go/num"
)

// ResearchWindow 的索引指向原行情，窗口内部的 Series 从零计数。
type ResearchWindow struct {
	Series     *Series
	Start, End int
	Holdout    bool
	ID         string
}

type ResearchEvaluation struct {
	Score   num.Num
	Metrics MetricValues
}
type ResearchFailure struct {
	CandidateID string
	Parameters  ParameterSet
	Holdout     bool
	Err         error
	Metrics     MetricValues
}
type ResearchCounts struct {
	Proposed, Rejected, Repaired, Duplicate, Cached                              int
	Attempted, HoldoutAttempted, Successful, Failed, BudgetRemaining, Iterations int
}
type ResearchCandidate struct {
	ID                                      string
	Parameters                              ParameterSet
	TrainingRank, HoldoutRank               int
	TrainingScore, HoldoutScore, ScoreDelta num.Num
	TrainingMetrics, HoldoutMetrics         MetricValues
}
type ResearchReport struct {
	Plan                                    SearchPlan
	DatasetID, ObjectiveID                  string
	Training                                ResearchWindow
	Holdout                                 *ResearchWindow
	TrainingLeaderboard, HoldoutLeaderboard []ResearchCandidate
	Termination                             string
	Counts                                  ResearchCounts
	Failures                                []ResearchFailure
	Warnings                                []string
	EvaluationTime, OrchestrationTime       time.Duration
}

// GridSearch 在训练窗口中枚举参数，再使用保留窗口重建入选候选。TopK 默认为十。
type GridSearch[T any] = ParameterResearch[T]

// ParameterResearch 共享训练、缓存、评估和保留集排名过程，默认使用网格搜索。
type ParameterResearch[T any] struct {
	Plan                              SearchPlan
	DatasetID                         string
	Domains                           []ParameterDomain
	MaxEvaluations, TopK, HoldoutBars int
	HoldoutFraction                   float64
	Minimize                          bool
	Target                            *num.Num
	Normalize                         func(*Series, ParameterValue) (ParameterValue, error)
	Validate                          func(ParameterSet) error
	Build                             func(ResearchWindow, ParameterSet) (T, error)
	Evaluate                          func(T, ResearchWindow) (ResearchEvaluation, error)
}

func researchNumber(v num.Num) string {
	d := v.String()
	if v.IsDouble() {
		d = decimalText(v.Float64())
	}
	if v.IsZero() {
		return "0"
	}
	sign := ""
	if strings.HasPrefix(d, "-") {
		d = d[1:]
		sign = "-"
	}
	whole, part, _ := strings.Cut(d, ".")
	digits := strings.TrimLeft(whole+part, "0")
	exponent := len(digits) - len(part) - 1
	if exponent >= -6 && (part != "" || !strings.HasSuffix(whole, "0")) {
		return sign + d
	}
	digits = strings.TrimRight(digits, "0")
	if len(digits) > 1 {
		digits = digits[:1] + "." + digits[1:]
	}
	return fmt.Sprintf("%s%sE%+d", sign, digits, exponent)
}

func (g ParameterResearch[T]) objectiveID() string {
	direction := "MAXIMIZE"
	if g.Minimize {
		direction = "MINIMIZE"
	}
	parts := []string{direction}
	for _, d := range g.Domains {
		parts = append(parts, d.spec)
	}
	target := "null"
	if g.Target != nil {
		target = researchNumber(*g.Target)
	}
	limit := func(n int) string {
		if n == 0 {
			return "null"
		}
		return strconv.Itoa(n)
	}
	parts = append(parts, g.Plan.kind(), strconv.Itoa(g.MaxEvaluations), strconv.FormatInt(g.Plan.Seed, 10), strconv.Itoa(g.TopK), strconv.Itoa(g.HoldoutBars), target, limit(g.Plan.MaxIterations), limit(g.Plan.NoImprovementIterations))
	if settings := g.Plan.settings(); settings != "" {
		parts = append(parts, settings)
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(parts, "|"))))[:12]
}

func finiteScore(v num.Num) bool { return !v.IsNaN() && (!v.IsDouble() || !math.IsInf(v.Float64(), 0)) }

func (g ParameterResearch[T]) prepare(s *Series) (ParameterResearch[T], error) {
	if s == nil || s.Len() == 0 || len(g.Domains) == 0 || g.Build == nil || g.Evaluate == nil {
		return g, errors.New("参数搜索需要行情、参数域、构造函数和目标函数")
	}
	if g.MaxEvaluations < 1 || g.MaxEvaluations > 1000000 || g.TopK < 0 {
		return g, errors.New("评估预算或保留数量无效")
	}
	if g.TopK == 0 {
		g.TopK = 10
	}
	if g.Target != nil && !finiteScore(*g.Target) {
		return g, errors.New("目标分数必须为有限值")
	}
	if g.HoldoutFraction != 0 {
		if g.HoldoutBars != 0 || !(g.HoldoutFraction > 0 && g.HoldoutFraction < 1) {
			return g, errors.New("保留比例无效或同时指定了保留长度")
		}
		g.HoldoutBars = max(1, int(math.Round(float64(s.Len())*g.HoldoutFraction)))
	}
	if g.HoldoutBars < 0 || g.HoldoutBars >= s.Len() || g.HoldoutBars > 0 && g.MaxEvaluations <= g.TopK {
		return g, errors.New("保留窗口必须留下训练数据和训练预算")
	}
	seen := make(map[string]bool)
	for _, d := range g.Domains {
		if d.size == 0 || seen[d.name] {
			return g, errors.New("参数域为空或参数重名")
		}
		seen[d.name] = true
	}
	if err := g.Plan.validate(g.Domains); err != nil {
		return g, err
	}
	if g.Plan.Genetic != nil {
		g.Plan.Genetic = new(*g.Plan.Genetic)
	}
	if g.Plan.Swarm != nil {
		g.Plan.Swarm = new(*g.Plan.Swarm)
	}
	if g.Target != nil {
		g.Target = new(*g.Target)
	}
	g.Domains = slices.Clone(g.Domains)
	if strings.TrimSpace(g.DatasetID) == "" {
		g.DatasetID = "series"
	}
	return g, nil
}

func (g ParameterResearch[T]) parameters(s *Series, indices []int) (set ParameterSet, valid bool) {
	defer func() {
		if recover() != nil {
			valid = false
		}
	}()
	set.values = make([]ParameterValue, len(indices))
	for i, d := range g.Domains {
		v := ParameterValue{Name: d.name, Value: d.value(indices[i])}
		if g.Normalize != nil {
			var err error
			v, err = g.Normalize(s, v)
			if err != nil || v.Name != d.name || strings.TrimSpace(v.Value) == "" {
				return ParameterSet{}, false
			}
			if canonical := d.canonical(v.Value); canonical != v.Value {
				v.Value, v.Normalized = canonical, true
				if strings.TrimSpace(v.Note) == "" {
					v.Note = "规范化"
				}
			}
		}
		set.values[i] = v
	}
	return set, g.Validate == nil || g.Validate(set) == nil
}

func (g ParameterResearch[T]) evaluate(w ResearchWindow, p ParameterSet) (result ResearchEvaluation, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("评估异常，%v", v)
		}
	}()
	candidate, err := g.Build(w, p)
	if err != nil {
		return result, err
	}
	result, err = g.Evaluate(candidate, w)
	result.Metrics = maps.Clone(result.Metrics)
	if err == nil && !finiteScore(result.Score) {
		err = errors.New("目标函数返回了无效分数")
	}
	return
}

func advanceGrid(domains []ParameterDomain, indices []int) bool {
	for i, d := range slices.Backward(domains) {
		indices[i]++
		if indices[i] < d.size {
			return true
		}
		indices[i] = 0
	}
	return false
}

type researchScore struct {
	id      string
	params  ParameterSet
	ordinal int
	ResearchEvaluation
}

func compareResearchScores(a, b num.Num) int {
	// 混合类型按可往返的十进制表示比较，避免把高精度得分降为浮点数。
	if a.IsDouble() != b.IsDouble() {
		if a.IsDouble() {
			a = a.WithPrecision(17)
		} else {
			b = b.WithPrecision(17)
		}
	}
	return compareNumbers(a, b)
}

func (g ParameterResearch[T]) compare(a, b researchScore) int {
	order := compareResearchScores(a.Score, b.Score)
	if !g.Minimize {
		order = -order
	}
	return cmp.Or(order, cmp.Compare(a.params.RepairCount(), b.params.RepairCount()), cmp.Compare(a.ordinal, b.ordinal), strings.Compare(a.id, b.id))
}

func (g ParameterResearch[T]) Run(ctx context.Context, s *Series) (ResearchReport, error) {
	var report ResearchReport
	g, err := g.prepare(s)
	if err != nil {
		return report, err
	}
	started := time.Now()
	report.DatasetID, report.ObjectiveID = g.DatasetID, g.objectiveID()
	window := func(first, last int, holdout bool) ResearchWindow {
		phase := "training"
		if holdout {
			phase = "holdout"
		}
		return ResearchWindow{&Series{bars: s.bars[first : last+1 : last+1]}, first, last, holdout, fmt.Sprintf("%s|%s|%d|%d", g.DatasetID, phase, first, last)}
	}
	cut := s.Len() - g.HoldoutBars
	budget := g.MaxEvaluations
	report.Training = window(0, cut-1, false)
	if g.HoldoutBars > 0 {
		report.Holdout = new(window(cut, s.Len()-1, true))
		budget -= g.TopK
	}
	counts := &report.Counts
	evaluate := func(w ResearchWindow, p ParameterSet, id string, ordinal int) (researchScore, bool) {
		start := time.Now()
		result, err := g.evaluate(w, p)
		report.EvaluationTime += time.Since(start)
		if err != nil {
			report.Failures = append(report.Failures, ResearchFailure{id, p, w.Holdout, err, result.Metrics})
		}
		return researchScore{id, p, ordinal, result}, err == nil
	}
	report.Plan = g.Plan
	engine := newSearch(g.Plan, g.Domains, g.compare)
	cache := make(map[string]*researchScore)
	var ranked []researchScore
	for report.Termination == "" {
		if ctx.Err() != nil {
			report.Termination = "CANCELED"
			break
		}
		allowance := 1000000 - counts.Proposed
		if allowance <= 0 {
			report.Termination = "PROPOSAL_LIMIT_EXCEEDED"
			break
		}
		batch := engine.propose(min(allowance, budget-counts.Attempted))
		if len(batch) == 0 {
			report.Termination = engine.reason
			if report.Termination == "" && counts.Attempted >= budget {
				report.Termination = "EVALUATION_BUDGET_EXHAUSTED"
			}
			break
		}
		results := make([]*researchScore, len(batch))
		for i, indices := range batch {
			if ctx.Err() != nil {
				report.Termination = "CANCELED"
				break
			}
			counts.Proposed++
			p, ok := g.parameters(report.Training.Series, indices)
			if p.RepairCount() > 0 {
				counts.Repaired++
			}
			if !ok {
				counts.Rejected++
				continue
			}
			id := p.StableID()
			if prior, found := cache[id]; found {
				counts.Duplicate++
				counts.Cached++
				results[i] = prior
				continue
			}
			counts.Attempted++
			evaluation, valid := evaluate(report.Training, p, id, counts.Attempted)
			if !valid {
				counts.Failed++
				cache[id] = nil
				continue
			}
			counts.Successful++
			cache[id] = &evaluation
			results[i] = &evaluation
			ranked = append(ranked, evaluation)
			if g.Target != nil && (g.Minimize && compareResearchScores(evaluation.Score, *g.Target) <= 0 || !g.Minimize && compareResearchScores(evaluation.Score, *g.Target) >= 0) {
				report.Termination = "TARGET_SCORE_REACHED"
				break
			}
		}
		engine.finish(batch, results)
		if report.Termination == "" {
			report.Termination = engine.reason
		}
	}
	counts.Iterations = engine.iterations
	if report.Termination == "" {
		report.Termination = "SEARCH_SPACE_EXHAUSTED"
	}
	if ctx.Err() != nil {
		report.Termination = "CANCELED"
	}
	if counts.Successful == 0 && report.Termination != "CANCELED" {
		report.Termination = "NO_VALID_CANDIDATES"
	}
	slices.SortFunc(ranked, g.compare)
	if len(ranked) < g.TopK {
		report.Warnings = append(report.Warnings, fmt.Sprintf("要求保留 %d 个候选，实际有效候选为 %d 个", g.TopK, len(ranked)))
	}
	var holdout []researchScore
	for i, v := range ranked[:min(len(ranked), g.TopK)] {
		entry := ResearchCandidate{ID: v.id, Parameters: v.params, TrainingRank: i + 1, TrainingScore: v.Score, TrainingMetrics: v.Metrics, HoldoutScore: num.NaN(), ScoreDelta: num.NaN()}
		report.TrainingLeaderboard = append(report.TrainingLeaderboard, entry)
		if report.Holdout != nil && ctx.Err() == nil {
			counts.HoldoutAttempted++
			if test, valid := evaluate(*report.Holdout, v.params, v.id, i+1); valid {
				holdout = append(holdout, test)
			}
		}
	}
	slices.SortFunc(holdout, g.compare)
	for i, v := range holdout {
		entry := &report.TrainingLeaderboard[v.ordinal-1]
		entry.HoldoutRank, entry.HoldoutScore, entry.HoldoutMetrics = i+1, v.Score, v.Metrics
		entry.ScoreDelta = v.Score.SubExact(entry.TrainingScore)
		report.HoldoutLeaderboard = append(report.HoldoutLeaderboard, *entry)
	}
	if ctx.Err() != nil {
		report.Termination = "CANCELED"
	}
	counts.BudgetRemaining = g.MaxEvaluations - counts.Attempted - counts.HoldoutAttempted
	report.OrchestrationTime = time.Since(started) - report.EvaluationTime
	return report, nil
}
