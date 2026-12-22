package ta

import (
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/biuware/ta4go/num"
)

// TradingStatement 将本次运行的策略、交易记录、绩效和额外评价指标放在一起。
// 默认报告的总盈亏和收益倍数分别对应 Performance.Net.Total 和 Performance.Net.Factor。
type TradingStatement struct {
	Strategy          Strategy
	Record            Record
	Performance       Performance
	Scores            MetricValues
	PositionStats     PositionStatsReport
	PerformanceReport BasePerformanceReport
}

func (r Record) Statement(strategy Strategy, scores MetricValues) TradingStatement {
	performance := r.Performance()
	return TradingStatement{
		Strategy: strategy, Record: r, Performance: performance, Scores: maps.Clone(scores),
		PositionStats:     PositionStatsReport{ProfitCount: num.Int(int64(performance.Wins)), LossCount: num.Int(int64(performance.Losses)), BreakEvenCount: num.Int(int64(performance.BreakEven))},
		PerformanceReport: basePerformanceReport(performance),
	}
}

// CompareReport 依次比较净盈亏、收益倍数、盈利和亏损。
func (p Performance) CompareReport(other Performance) int {
	a, b := p.Net, other.Net
	for _, pair := range [][2]num.Num{{a.Total, b.Total}, {a.Factor, b.Factor}, {a.Profit, b.Profit}, {a.Loss, b.Loss}} {
		if order := compareNumbers(pair[0], pair[1]); order != 0 {
			return order
		}
	}
	return 0
}

type StrategyFold struct {
	Split WalkForwardSplit
	TradingStatement
	Duration time.Duration
}

type StrategyWalkResult struct {
	Series   *Series
	Strategy Strategy
	Config   WalkForwardConfig
	Folds    []StrategyFold
	Failures []FoldFailure
	Duration time.Duration
	Runtime  RuntimeSummary
}

func (r StrategyWalkResult) HoldoutFold() (StrategyFold, bool) {
	for _, fold := range r.Folds {
		if fold.Split.Holdout {
			return fold, true
		}
	}
	return StrategyFold{}, false
}

func (r StrategyWalkResult) selectFolds(holdout bool) []StrategyFold {
	var out []StrategyFold
	for _, fold := range r.Folds {
		if fold.Split.Holdout == holdout {
			out = append(out, fold)
		}
	}
	return out
}

func (r StrategyWalkResult) InSampleFolds() []StrategyFold    { return r.selectFolds(false) }
func (r StrategyWalkResult) OutOfSampleFolds() []StrategyFold { return r.selectFolds(true) }

func (r StrategyWalkResult) CriterionValuesByFold(c Criterion) MetricValues {
	out := make(MetricValues, len(r.Folds))
	for _, f := range r.Folds {
		out[f.Split.ID] = c(r.Series, f.Record)
	}
	return out
}

func (r StrategyWalkResult) CriterionValues(c Criterion) []num.Num {
	values := make([]num.Num, len(r.Folds))
	for i, f := range r.Folds {
		values[i] = c(r.Series, f.Record)
	}
	return values
}

// InSampleCriterionValues 按折顺序返回各训练窗口样本内指标值。
func (r StrategyWalkResult) InSampleCriterionValues(c Criterion) []num.Num {
	folds := r.InSampleFolds()
	values := make([]num.Num, len(folds))
	for i, fold := range folds {
		values[i] = c(r.Series, fold.Record)
	}
	return values
}

// OutOfSampleCriterionValues 按折顺序返回各测试窗口样本外指标值。
func (r StrategyWalkResult) OutOfSampleCriterionValues(c Criterion) []num.Num {
	folds := r.OutOfSampleFolds()
	values := make([]num.Num, len(folds))
	for i, fold := range folds {
		values[i] = c(r.Series, fold.Record)
	}
	return values
}

// HoldoutCriterionValue 返回保留折上的指标值，没有保留折时返回 false。
func (r StrategyWalkResult) HoldoutCriterionValue(c Criterion) (num.Num, bool) {
	fold, ok := r.HoldoutFold()
	if !ok {
		return num.NaN(), false
	}
	return c(r.Series, fold.Record), true
}

// StrategyWalkForwardExecutor 在每个测试区间独立回测，按区间末尾收盘价强制平仓。
// Factory 可按折构建独立策略，Progress 在每折结束后执行，包括失败的折。
type StrategyWalkForwardExecutor struct {
	Execution Execution
	Factory   func(WalkForwardSplit) (Strategy, error)
	Statement func(*Series, Strategy, Record) (TradingStatement, error)
	Progress  func(int) error
}

func (e StrategyWalkForwardExecutor) runFold(s *Series, strategy Strategy, f WalkForwardSplit) (fold StrategyFold, err error) {
	start := time.Now()
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("前推窗口 %s 回测异常，%v", f.ID, v)
		}
	}()
	if e.Factory != nil {
		strategy, err = e.Factory(f)
		if err != nil {
			return fold, err
		}
	}
	e.Execution.ExitOnEnd = true
	r, err := s.BacktestRange(strategy, e.Execution, f.TestStart, f.TestEnd)
	if err != nil {
		return fold, err
	}
	fold.Split = f
	if e.Statement == nil {
		fold.TradingStatement = r.Statement(strategy, nil)
	} else {
		fold.TradingStatement, err = e.Statement(s, strategy, r)
	}
	fold.Duration = time.Since(start)
	return fold, err
}

func (e StrategyWalkForwardExecutor) Execute(s *Series, strategy Strategy, cfg WalkForwardConfig) (StrategyWalkResult, error) {
	if s == nil {
		return StrategyWalkResult{}, errors.New("滚动前推缺少行情")
	}
	result := StrategyWalkResult{Series: s, Strategy: strategy, Config: cfg.normalized()}
	splits := s.WalkForwardSplits(result.Config)
	if len(splits) == 0 {
		return result, nil
	}
	start := time.Now()
	durations := make([]time.Duration, 0, len(splits))
	for i, f := range splits {
		fold, err := e.runFold(s, strategy, f)
		if err != nil {
			result.Failures = append(result.Failures, FoldFailure{f.ID, i, err})
		} else {
			result.Folds = append(result.Folds, fold)
			durations = append(durations, fold.Duration)
		}
		if e.Progress != nil {
			if err := e.Progress(i + 1); err != nil {
				return StrategyWalkResult{}, err
			}
		}
	}
	result.Duration = time.Since(start)
	result.Runtime = runtimeSummary(durations)
	return result, nil
}
