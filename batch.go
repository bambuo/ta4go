package ta

import (
	"cmp"
	"container/heap"
	"errors"
	"fmt"
	"math"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/biuware/ta4go/num"
)

type StrategyFailure struct {
	Index    int
	Strategy Strategy
	Err      error
}
type StrategyRuntime struct {
	Index    int
	Strategy Strategy
	Duration time.Duration
}

// BacktestResult 中的运行明细与报表顺序一致，耗时统计覆盖全部成功策略。
type BacktestResult struct {
	Series     *Series
	Statements []TradingStatement
	Runtimes   []StrategyRuntime
	Failures   []StrategyFailure
	Runtime    RuntimeSummary
	Duration   time.Duration
}

func (r BacktestResult) TradingRecords() []Record {
	out := make([]Record, len(r.Statements))
	for i, v := range r.Statements {
		out[i] = v.Record
	}
	return out
}
func (r BacktestResult) CriterionValues(c Criterion) []num.Num {
	out := make([]num.Num, len(r.Statements))
	for i, v := range r.Statements {
		out[i] = c(r.Series, v.Record)
	}
	return out
}

// BacktestExecutor 按输入顺序汇总多个策略。并发度为零时使用当前运行时并行度。
// 规则、仓位和报表回调需要支持并发调用，进度回调串行执行且包含失败策略。
type BacktestExecutor struct {
	Execution              Execution
	Parallelism, BatchSize int
	Statement              func(*Series, Strategy, Record) (TradingStatement, error)
	Progress               func(int) error
}

type strategyEvaluation struct {
	statement TradingStatement
	runtime   StrategyRuntime
	score     num.Num
	err       error
}

func (e BacktestExecutor) evaluate(s *Series, strategy Strategy, index int, rank *RankingCriterion) (v strategyEvaluation) {
	start := time.Now()
	v.runtime = StrategyRuntime{Index: index, Strategy: strategy}
	defer func() {
		if failure := recover(); failure != nil {
			v.err = fmt.Errorf("策略 %d 执行异常，%v", index, failure)
		}
	}()
	r, err := s.Backtest(strategy, e.Execution)
	if err != nil {
		v.err = err
		return
	}
	if e.Statement == nil {
		v.statement = r.Statement(strategy, nil)
	} else {
		v.statement, v.err = e.Statement(s, strategy, r)
	}
	v.runtime.Duration = time.Since(start)
	if rank != nil && v.err == nil {
		v.score = rank.Calculate(s, v.statement.Record)
	}
	return
}

func (c RankingCriterion) compareEvaluation(a, b strategyEvaluation) int {
	if a.score.IsNaN() != b.score.IsNaN() {
		if a.score.IsNaN() {
			return 1
		}
		return -1
	}
	if !a.score.IsNaN() {
		if order := c.compare(a.score, b.score); order != 0 {
			return order
		}
		if order := compareNumbers(a.score, b.score); order != 0 {
			return order
		}
	}
	return cmp.Compare(a.runtime.Index, b.runtime.Index)
}

// runBatch 由调用方统一派发任务并报告进度。回调中止时等待已派发的工作退出。
func (e BacktestExecutor) runBatch(s *Series, strategies []Strategy, first, workers int, rank *RankingCriterion) ([]strategyEvaluation, error) {
	workers = min(workers, len(strategies))
	jobs := make(chan int)
	results := make(chan strategyEvaluation, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for i := range jobs {
				results <- e.evaluate(s, strategies[i], first+i, rank)
			}
		})
	}
	defer func() { close(jobs); wg.Wait() }()
	out := make([]strategyEvaluation, len(strategies))
	sent, done := 0, 0
	for done < len(strategies) {
		var dispatch chan int
		if sent < len(strategies) && sent-done < workers {
			dispatch = jobs
		}
		select {
		case dispatch <- sent:
			sent++
		case v := <-results:
			out[v.runtime.Index-first] = v
			done++
			if e.Progress != nil {
				if err := e.Progress(first + done); err != nil {
					return nil, err
				}
			}
		}
	}
	return out, nil
}

func (e BacktestExecutor) Execute(s *Series, strategies []Strategy) (BacktestResult, error) {
	return e.execute(s, strategies, nil, 0)
}

// ExecuteAndKeepTopK 边执行边筛选，只保留当前批次和入选报表。NaN 排在末尾，同分时优先保留输入靠前的策略。
func (e BacktestExecutor) ExecuteAndKeepTopK(s *Series, strategies []Strategy, c RankingCriterion, k int) (BacktestResult, error) {
	if c.Calculate == nil || k <= 0 {
		return BacktestResult{}, errors.New("筛选需要评价指标和正数保留量")
	}
	return e.execute(s, strategies, &c, k)
}
func (e BacktestExecutor) execute(s *Series, strategies []Strategy, rank *RankingCriterion, k int) (BacktestResult, error) {
	r := BacktestResult{Series: s}
	if s == nil || e.Parallelism < 0 || e.BatchSize < 0 {
		return r, errors.New("行情、并发度或批量大小无效")
	}
	if len(strategies) == 0 {
		return r, nil
	}
	strategies = slices.Clone(strategies)
	workers, size := e.Parallelism, e.BatchSize
	if workers == 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	if size == 0 {
		size = 500
		if rank == nil && (len(strategies) <= 1000 || e.Parallelism > 0) {
			size = len(strategies)
		}
	}
	if len(strategies) > 5000 {
		size = min(size, 250)
	}
	var best worstHeap[strategyEvaluation]
	if rank != nil {
		best.compare = rank.compareEvaluation
	}
	keep := func(v strategyEvaluation) {
		r.Statements = append(r.Statements, v.statement)
		r.Runtimes = append(r.Runtimes, v.runtime)
	}
	start := time.Now()
	durations := make([]time.Duration, 0, len(strategies))
	var sum time.Duration
	offset := 0
	for batch := range slices.Chunk(strategies, size) {
		results, err := e.runBatch(s, batch, offset, workers, rank)
		if err != nil {
			return r, err
		}
		offset += len(batch)
		for _, v := range results {
			if v.err != nil {
				r.Failures = append(r.Failures, StrategyFailure{v.runtime.Index, v.runtime.Strategy, v.err})
				continue
			}
			sum += v.runtime.Duration
			durations = append(durations, v.runtime.Duration)
			switch {
			case rank == nil:
				keep(v)
			case best.Len() < k:
				heap.Push(&best, v)
			case best.compare(v, best.entries[0]) < 0:
				heap.Pop(&best)
				heap.Push(&best, v)
			}
		}
	}
	r.Duration = time.Since(start)
	if len(durations) == 0 {
		causes := make([]error, len(r.Failures))
		for i, f := range r.Failures {
			causes[i] = f.Err
		}
		return r, fmt.Errorf("全部 %d 个策略执行失败，%w", len(strategies), errors.Join(causes...))
	}
	r.Runtime = runtimeSummary(durations)
	// 批量回测的平均耗时按纳秒四舍五入；滚动前推的汇总统计采用整数除法。
	r.Runtime.Mean = time.Duration(math.Round(float64(sum) / float64(len(durations))))
	if rank != nil {
		slices.SortFunc(best.entries, best.compare)
		for _, v := range best.entries {
			keep(v)
		}
	}
	return r, nil
}

type BacktestAndWalkForwardResult struct {
	Backtest    BacktestResult
	WalkForward StrategyWalkResult
}

func (e BacktestExecutor) ExecuteWalkForward(s *Series, strategy Strategy, cfg WalkForwardConfig) (StrategyWalkResult, error) {
	w := StrategyWalkForwardExecutor{Execution: e.Execution, Statement: e.Statement, Progress: e.Progress}
	return w.Execute(s, strategy, cfg)
}
func (e BacktestExecutor) ExecuteWithWalkForward(s *Series, strategy Strategy, cfg WalkForwardConfig) (BacktestAndWalkForwardResult, error) {
	b, err := e.Execute(s, []Strategy{strategy})
	if err != nil {
		return BacktestAndWalkForwardResult{Backtest: b}, err
	}
	w, err := e.ExecuteWalkForward(s, strategy, cfg)
	return BacktestAndWalkForwardResult{b, w}, err
}
