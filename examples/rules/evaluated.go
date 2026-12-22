package rules

import (
	"errors"
	"fmt"
	"math"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// ScoreKind 指定评分值的解释方式。
type ScoreKind uint8

const (
	// HeuristicScore 表示未校准的启发式评分。
	HeuristicScore ScoreKind = iota
	// CalibratedProbability 表示限制在 [0,1] 内的校准概率。
	CalibratedProbability
)

func (k ScoreKind) String() string {
	if k == CalibratedProbability {
		return "CALIBRATED_PROBABILITY"
	}
	return "HEURISTIC_SCORE"
}

// ConfidenceEvaluation 是评估 K 线时的不可变置信度快照。
type ConfidenceEvaluation struct {
	Index     int
	Score     num.Num
	Threshold num.Num
	Kind      ScoreKind
}

// IsAvailable 返回该 K 线是否已有可用评分。
func (e ConfidenceEvaluation) IsAvailable() bool { return !e.Score.IsNaN() }

// ConfidenceGateRule 在评分至少达到阈值时满足，期间保留完整评估快照。
type ConfidenceGateRule struct {
	ta.EvaluatedRule[ConfidenceEvaluation]
	Score     ta.Indicator
	Threshold num.Num
	Kind      ScoreKind
}

// NewConfidenceGateRule 创建置信度门限规则。
// 启发式评分允许任意有限阈值，校准概率阈值必须位于 [0,1]。
func NewConfidenceGateRule(score ta.Indicator, threshold float64, kind ScoreKind) (*ConfidenceGateRule, error) {
	series := score.Series()
	if series == nil || series.Len() == 0 {
		return nil, errors.New("置信度规则需要有效行情序列")
	}
	if kind != HeuristicScore && kind != CalibratedProbability {
		return nil, fmt.Errorf("未知评分类型：%d", kind)
	}
	if math.IsNaN(threshold) || math.IsInf(threshold, 0) {
		return nil, fmt.Errorf("置信度阈值必须是有限数值：%v", threshold)
	}
	if kind == CalibratedProbability && (threshold < 0 || threshold > 1) {
		return nil, fmt.Errorf("概率阈值必须位于 [0,1]：%v", threshold)
	}
	prototype := series.Bar(0).Close
	thresholdNum := prototype.FromFloat(threshold)
	if thresholdNum.IsNaN() {
		return nil, fmt.Errorf("置信度阈值无法转换为行情数值类型：%v", threshold)
	}
	evaluate := func(index int, _ *ta.Record) ConfidenceEvaluation {
		value := num.NaN()
		if index >= score.UnstableBars() {
			value = score.Value(index)
		}
		return ConfidenceEvaluation{Index: index, Score: value, Threshold: thresholdNum, Kind: kind}
	}
	rule := &ConfidenceGateRule{Score: score, Threshold: thresholdNum, Kind: kind}
	rule.EvaluatedRule = ta.NewEvaluatedRule(evaluate, func(result ConfidenceEvaluation) bool {
		return result.IsAvailable() && (result.Score.Equal(result.Threshold) || result.Threshold.Less(result.Score))
	}).WithName("ConfidenceGateRule")
	return rule, nil
}

// ExposureEvaluation 是不可变的持仓与交易预算快照。
type ExposureEvaluation struct {
	Index           int
	Flat            bool
	ClosedPositions int
	MaxPositions    int
}

// FlatWithTradeBudgetRule 在空仓且已平仓次数尚未达到预算时满足。
type FlatWithTradeBudgetRule struct {
	ta.EvaluatedRule[ExposureEvaluation]
	MaxPositions int
}

// NewFlatWithTradeBudgetRule 创建要求正数交易预算的空仓规则。
func NewFlatWithTradeBudgetRule(maxPositions int) (*FlatWithTradeBudgetRule, error) {
	if maxPositions <= 0 {
		return nil, fmt.Errorf("交易预算必须为正数：%d", maxPositions)
	}
	evaluate := func(index int, record *ta.Record) ExposureEvaluation {
		flat, closed := true, 0
		if record != nil {
			flat = record.IsClosed()
			closed = record.PositionCount()
		}
		return ExposureEvaluation{Index: index, Flat: flat, ClosedPositions: closed, MaxPositions: maxPositions}
	}
	rule := &FlatWithTradeBudgetRule{MaxPositions: maxPositions}
	rule.EvaluatedRule = ta.NewEvaluatedRule(evaluate, func(result ExposureEvaluation) bool {
		return result.Flat && result.ClosedPositions < result.MaxPositions
	}).WithName("FlatWithTradeBudgetRule")
	return rule, nil
}

// EntryContext 连接置信度与交易预算两种快照。
type EntryContext struct {
	Confidence ConfidenceEvaluation
	Exposure   ExposureEvaluation
}

// EvaluatedRuleExampleResult 保存主示例的回测、复合快照和预热观察。
type EvaluatedRuleExampleResult struct {
	Series      *ta.Series
	Score       ta.Indicator
	Confidence  *ConfidenceGateRule
	TradeBudget *FlatWithTradeBudgetRule
	Entry       ta.EvaluatedRule[ta.JoinedResult[EntryContext]]
	Strategy    ta.Strategy
	Record      ta.Record
	EntryAtEnd  ta.JoinedResult[EntryContext]
	WarmUp      ConfidenceEvaluation
}

// RunEvaluatedRuleExample 在给定行情上执行评估规则的完整示例流程。
// score 是分子为 100 的 RSI 启发式评分，例如 RSI(14) 除以 100。
func RunEvaluatedRuleExample(series *ta.Series, score ta.Indicator) (EvaluatedRuleExampleResult, error) {
	if series == nil || series.Len() == 0 || score.Series() != series {
		return EvaluatedRuleExampleResult{}, errors.New("评估规则示例需要与评分匹配的有效行情")
	}
	confidence, err := NewConfidenceGateRule(score, 0.6, HeuristicScore)
	if err != nil {
		return EvaluatedRuleExampleResult{}, fmt.Errorf("构造置信度门限失败：%w", err)
	}
	confidence.SetName("RSI score >= 0.6")
	budget, err := NewFlatWithTradeBudgetRule(5)
	if err != nil {
		return EvaluatedRuleExampleResult{}, fmt.Errorf("构造交易预算规则失败：%w", err)
	}
	budget.SetName("Flat with trade budget")
	entry := ta.JoinAnd(confidence.EvaluatedRule, budget.EvaluatedRule, func(c ConfidenceEvaluation, e ExposureEvaluation) EntryContext {
		return EntryContext{Confidence: c, Exposure: e}
	}).WithName("Confidence with trade budget")
	prototype := series.Bar(0).Close
	exit := score.Under(series.Constant(prototype.FromFloat(0.4)))
	strategy := ta.Strategy{Name: "Evaluated confidence gate", EntryWhen: entry.PositionRule(), Exit: exit}
	record, err := series.Backtest(strategy, ta.Execution{})
	if err != nil {
		return EvaluatedRuleExampleResult{}, fmt.Errorf("运行评估规则策略失败：%w", err)
	}
	endIndex := series.Len() - 1
	entryAtEnd := entry.Evaluate(endIndex, &record)
	warmUp := confidence.Evaluate(0, nil)
	return EvaluatedRuleExampleResult{
		Series: series, Score: score, Confidence: confidence, TradeBudget: budget,
		Entry: entry, Strategy: strategy, Record: record, EntryAtEnd: entryAtEnd, WarmUp: warmUp,
	}, nil
}
