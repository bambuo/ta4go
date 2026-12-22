// Package walkforward 提供滚动前推策略比较示例。
package walkforward

import (
	"errors"
	"fmt"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/strategies"
	"github.com/biuware/ta4go/num"
)

// StrategyScore 保存单个策略的滚动前推结果、样本外收益及平均值。
type StrategyScore struct {
	Name            string
	Strategy        ta.Strategy
	Result          ta.StrategyWalkResult
	OutOfSample     []num.Num
	AverageOOS      num.Num
	HoldoutValue    num.Num
	HasHoldoutValue bool
}

// DemoResult 保存四个策略的比较、最佳选择以及该策略的合并运行结果。
type DemoResult struct {
	Series              *ta.Series
	Config              ta.WalkForwardConfig
	ConfigHash          string
	Scores              []StrategyScore
	BestName            string
	Combined            ta.BacktestAndWalkForwardResult
	BacktestGrossReturn num.Num
	CombinedOOSAverage  num.Num
}

func averageReturns(values []num.Num, fallback num.Num) num.Num {
	if len(values) == 0 {
		return fallback
	}
	sum := values[0].FromFloat(0)
	for _, value := range values {
		sum = sum.Add(value)
	}
	return sum.Div(values[0].FromFloat(float64(len(values))))
}

// RunWalkForward 评估四个策略并选择平均样本外收益最高者。
func RunWalkForward(series *ta.Series) (DemoResult, error) {
	if series == nil || series.Len() == 0 {
		return DemoResult{}, errors.New("滚动前推示例需要有效行情")
	}
	config := series.WalkForwardConfig()
	strategies := []struct {
		name     string
		strategy ta.Strategy
	}{
		{"CCI Correction", strategies.BuildCCICorrectionStrategy(series)},
		{"Global Extrema", strategies.BuildGlobalExtremaStrategy(series)},
		{"Moving Momentum", strategies.BuildMovingMomentumStrategy(series)},
		{"RSI-2", strategies.BuildRSI2Strategy(series)},
	}
	criterion := ta.GrossReturnCriterion(ta.MultiplicativeReturn).Calculate
	prototype := series.Bar(0).Close
	fallback := prototype.FromFloat(1)
	manager := ta.BacktestExecutor{}
	result := DemoResult{Series: series, Config: config, ConfigHash: config.ConfigHash()}
	bestIndex, bestScore := -1, num.NaN()
	for i, item := range strategies {
		walk, err := manager.ExecuteWalkForward(series, item.strategy, config)
		if err != nil {
			return DemoResult{}, fmt.Errorf("策略 %s 滚动前推失败：%w", item.name, err)
		}
		oos := walk.OutOfSampleCriterionValues(criterion)
		average := averageReturns(oos, fallback)
		holdout, hasHoldout := walk.HoldoutCriterionValue(criterion)
		result.Scores = append(result.Scores, StrategyScore{
			Name: item.name, Strategy: item.strategy, Result: walk, OutOfSample: oos,
			AverageOOS: average, HoldoutValue: holdout, HasHoldoutValue: hasHoldout,
		})
		if bestIndex < 0 || bestScore.Less(average) {
			bestIndex, bestScore = i, average
		}
	}
	if bestIndex < 0 {
		return DemoResult{}, errors.New("滚动前推未选择到最佳策略")
	}
	best := strategies[bestIndex]
	result.BestName = best.name
	combined, err := manager.ExecuteWithWalkForward(series, best.strategy, config)
	if err != nil {
		return DemoResult{}, fmt.Errorf("最佳策略 %s 合并运行失败：%w", best.name, err)
	}
	result.Combined = combined
	if len(combined.Backtest.Statements) == 0 {
		return DemoResult{}, errors.New("合并回测缺少交易报表")
	}
	result.BacktestGrossReturn = criterion(series, combined.Backtest.Statements[0].Record)
	result.CombinedOOSAverage = averageReturns(combined.WalkForward.OutOfSampleCriterionValues(criterion), fallback)
	return result, nil
}
