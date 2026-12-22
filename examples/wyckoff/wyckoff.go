// Package wyckoff 提供 Wyckoff 周期指标套件演示。
package wyckoff

import (
	"errors"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// TransitionObservation 保存一次可见阶段转换的行情时间、阶段和交易区间。
type TransitionObservation struct {
	Index     int
	EndTime   time.Time
	Phase     ta.WyckoffPhase
	RangeLow  num.Num
	RangeHigh num.Num
}

// CycleDemoResult 同时保存逐根门面转换和一次性周期分析的结果。
type CycleDemoResult struct {
	Series                 *ta.Series
	Facade                 *ta.WyckoffCycleFacade
	Transitions            []TransitionObservation
	Analysis               ta.WyckoffCycleAnalysisResult
	OneShotTransitionCount int
}

// RunCycleIndicatorSuiteDemo 使用周期指标套件演示的相同参数分析给定行情。
func RunCycleIndicatorSuiteDemo(series *ta.Series) (CycleDemoResult, error) {
	if series == nil || series.Len() == 0 {
		return CycleDemoResult{}, errors.New("Wyckoff 周期演示需要有效行情")
	}
	prototype := series.Bar(0).Close
	facade := ta.NewWyckoffCycleFacadeBuilder(series).
		WithSwingConfiguration(3, 3, 1).
		WithVolumeWindows(5, 20).
		WithTolerances(prototype.FromFloat(0.02), prototype.FromFloat(0.05)).
		WithVolumeThresholds(prototype.FromFloat(1.5), prototype.FromFloat(0.7)).
		Build()
	begin := facade.UnstableBars()
	var transitions []TransitionObservation
	for i := begin; i < series.Len(); i++ {
		phase := facade.Phase(i)
		if phase.CycleType == ta.WyckoffUnknown || facade.LastPhaseTransitionIndex(i) != i {
			continue
		}
		transitions = append(transitions, TransitionObservation{
			Index: i, EndTime: series.Bar(i).End, Phase: phase,
			RangeLow: facade.TradingRangeLow(i), RangeHigh: facade.TradingRangeHigh(i),
		})
	}
	runner := ta.NewWyckoffCycleAnalysisRunnerBuilder().
		WithSwingConfiguration(3, 3, 1).
		WithVolumeWindows(5, 20).
		WithTolerances(prototype.FromFloat(0.02), prototype.FromFloat(0.05)).
		WithVolumeThresholds(prototype.FromFloat(1.5), prototype.FromFloat(0.7)).
		Build()
	analysis, err := runner.Analyze(series)
	if err != nil {
		return CycleDemoResult{}, err
	}
	count := 0
	if base, ok := analysis.BaseAnalysis(); ok {
		count = len(base.CycleSnapshot.Transitions)
	}
	return CycleDemoResult{Series: series, Facade: facade, Transitions: transitions, Analysis: analysis, OneShotTransitionCount: count}, nil
}
