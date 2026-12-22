package ta

import (
	"errors"
	"maps"
	"slices"

	"github.com/biuware/ta4go/num"
)

// ElliottWalkForwardSeriesSelector 为决策索引选择滚动前推分析行情。
type ElliottWalkForwardSeriesSelector func(series *Series, decisionIndex int) (*Series, error)

// ElliottWaveWalkForwardContext 保存预测提供器所需的运行器和序列选择策略。
type ElliottWaveWalkForwardContext struct {
	runner         *ElliottWaveAnalysisRunner
	seriesSelector ElliottWalkForwardSeriesSelector
	maxPredictions int
	metadata       map[string]string
}

func defaultElliottWalkForwardPrefixSelector(series *Series, decisionIndex int) (*Series, error) {
	if series == nil {
		return nil, errors.New("选择行情不能为空")
	}
	if decisionIndex < 0 || decisionIndex >= series.Len() {
		return nil, errors.New("决策索引超出行情范围")
	}
	return newSubSeries(series, 0, decisionIndex+1), nil
}

func NewElliottWaveWalkForwardContext(runner *ElliottWaveAnalysisRunner, selector ElliottWalkForwardSeriesSelector, maxPredictions int, metadata map[string]string) (ElliottWaveWalkForwardContext, error) {
	if runner == nil {
		return ElliottWaveWalkForwardContext{}, errors.New("滚动前推上下文需要分析运行器")
	}
	if selector == nil {
		selector = defaultElliottWalkForwardPrefixSelector
	}
	if maxPredictions <= 0 {
		return ElliottWaveWalkForwardContext{}, errors.New("最大预测数必须为正")
	}
	return ElliottWaveWalkForwardContext{runner: runner.Copy(), seriesSelector: selector, maxPredictions: maxPredictions, metadata: maps.Clone(metadata)}, nil
}

func ElliottWaveWalkForwardContextOf(runner *ElliottWaveAnalysisRunner, maxPredictions int) (ElliottWaveWalkForwardContext, error) {
	return NewElliottWaveWalkForwardContext(runner, nil, maxPredictions, nil)
}

func (c ElliottWaveWalkForwardContext) Runner() *ElliottWaveAnalysisRunner { return c.runner.Copy() }
func (c ElliottWaveWalkForwardContext) MaxPredictions() int                { return c.maxPredictions }
func (c ElliottWaveWalkForwardContext) Metadata() map[string]string        { return maps.Clone(c.metadata) }
func (c ElliottWaveWalkForwardContext) SelectSeries(series *Series, decisionIndex int) (*Series, error) {
	return c.seriesSelector(series, decisionIndex)
}

func walkForwardNormalizeClamp01(value float64, prototype num.Num) num.Num {
	if mathIsNaNOrInf(value) {
		return prototypeNumber(prototype, 0)
	}
	normalized := prototypeNumber(prototype, value)
	zero, one := prototypeNumber(prototype, 0), prototypeNumber(prototype, 1)
	if normalized.Less(zero) {
		return zero
	}
	if one.Less(normalized) {
		return one
	}
	return normalized
}

func mathIsNaNOrInf(value float64) bool {
	return value != value || value > 1.7976931348623157e308 || value < -1.7976931348623157e308
}

// ElliottWavePredictionProvider 将场景分析排名映射为通用滚动前推预测行。
type ElliottWavePredictionProvider struct{}

func (ElliottWavePredictionProvider) Predict(fullSeries *Series, decisionIndex int, context ElliottWaveWalkForwardContext) ([]RankedPrediction[ElliottBaseScenarioAssessment], error) {
	if fullSeries == nil {
		return nil, errors.New("预测提供器需要完整行情")
	}
	selected, err := context.SelectSeries(fullSeries, decisionIndex)
	if err != nil {
		return nil, err
	}
	if selected == nil || selected.Len() == 0 {
		return []RankedPrediction[ElliottBaseScenarioAssessment]{}, nil
	}
	result, err := context.Runner().Analyze(selected)
	if err != nil {
		return nil, err
	}
	scenarios := result.RankedBaseScenarios
	if len(scenarios) == 0 {
		return []RankedPrediction[ElliottBaseScenarioAssessment]{}, nil
	}
	maximum := min(context.MaxPredictions(), len(scenarios))
	prototype := elliottSeriesPrototype(selected)
	predictions := make([]RankedPrediction[ElliottBaseScenarioAssessment], 0, maximum)
	for i := range maximum {
		assessment := scenarios[i]
		predictions = append(predictions, RankedPrediction[ElliottBaseScenarioAssessment]{
			ID: assessment.Scenario.ID, Rank: i + 1,
			Probability: walkForwardNormalizeClamp01(assessment.CompositeScore, prototype),
			Confidence:  walkForwardNormalizeClamp01(assessment.ConfidenceScore, prototype),
			Payload:     assessment,
		})
	}
	return slices.Clone(predictions), nil
}

// ElliottEventOutcome 是固定期限评估的事件排序结果。
type ElliottEventOutcome uint8

const (
	ElliottTargetFirst ElliottEventOutcome = iota
	ElliottInvalidationFirst
	ElliottNeither
)

// ElliottPhaseProgression 是粗粒度阶段推进代理。
type ElliottPhaseProgression uint8

const (
	ElliottAdvancing ElliottPhaseProgression = iota
	ElliottStalled
	ElliottReversing
	ElliottProgressionUnknown
)

// ElliottWaveOutcome 保存固定期限实现结果。
type ElliottWaveOutcome struct {
	EventOutcome         ElliottEventOutcome
	PhaseProgression     ElliottPhaseProgression
	RealizedReturn       num.Num
	ReachedPrimaryTarget bool
	BreachedInvalidation bool
}

// ElliottWaveOutcomeLabeler 根据预测载荷中的目标与失效价生成固定期限结果。
type ElliottWaveOutcomeLabeler struct{}

func (ElliottWaveOutcomeLabeler) Label(fullSeries *Series, decisionIndex, horizonBars int, prediction RankedPrediction[ElliottBaseScenarioAssessment]) (ElliottWaveOutcome, error) {
	if fullSeries == nil {
		return ElliottWaveOutcome{}, errors.New("结果标注器需要完整行情")
	}
	if decisionIndex < 0 || decisionIndex >= fullSeries.Len() {
		return ElliottWaveOutcome{}, errors.New("决策索引超出行情范围")
	}
	if horizonBars <= 0 {
		return ElliottWaveOutcome{}, errors.New("持有期必须为正")
	}
	scenario := prediction.Payload.Scenario
	if !scenario.HasKnownDirection() {
		return ElliottWaveOutcome{ElliottNeither, ElliottProgressionUnknown, num.NaN(), false, false}, nil
	}
	labelStart := decisionIndex + 1
	labelEnd := min(fullSeries.Len()-1, decisionIndex+horizonBars)
	if labelStart > labelEnd {
		return ElliottWaveOutcome{ElliottNeither, ElliottProgressionUnknown, num.NaN(), false, false}, nil
	}
	startClose := fullSeries.Bar(decisionIndex).Close
	endClose := fullSeries.Bar(labelEnd).Close
	bullish := scenario.IsBullish()
	target, invalidation := scenario.PrimaryTarget, scenario.InvalidationPrice
	eventOutcome := ElliottNeither
	reachedTarget, breachedInvalidation := false, false
	for i := labelStart; i <= labelEnd; i++ {
		bar := fullSeries.Bar(i)
		closePrice := bar.Close
		high, low := bar.High, bar.Low
		if high.IsNaN() {
			high = closePrice
		}
		if low.IsNaN() {
			low = closePrice
		}
		targetTouched := runnerTargetTouch(bullish, target, high, low)
		invalidationTouched := runnerInvalidationTouch(bullish, invalidation, high, low)
		if targetTouched && invalidationTouched {
			reachedTarget, breachedInvalidation = true, true
			eventOutcome = ElliottInvalidationFirst
			break
		}
		if targetTouched {
			reachedTarget = true
			eventOutcome = ElliottTargetFirst
			break
		}
		if invalidationTouched {
			breachedInvalidation = true
			eventOutcome = ElliottInvalidationFirst
			break
		}
	}
	realizedReturn := num.NaN()
	if !startClose.IsNaN() && !endClose.IsNaN() && !startClose.IsZero() {
		realizedReturn = endClose.Sub(startClose).Div(startClose)
	}
	progression := runnerOutcomeProgression(bullish, startClose, endClose)
	return ElliottWaveOutcome{eventOutcome, progression, realizedReturn, reachedTarget, breachedInvalidation}, nil
}

func runnerTargetTouch(bullish bool, target, high, low num.Num) bool {
	if target.IsNaN() || high.IsNaN() || low.IsNaN() {
		return false
	}
	if bullish {
		return !high.Less(target)
	}
	return !target.Less(low)
}

func runnerInvalidationTouch(bullish bool, invalidation, high, low num.Num) bool {
	if invalidation.IsNaN() || high.IsNaN() || low.IsNaN() {
		return false
	}
	if bullish {
		return !invalidation.Less(low)
	}
	return !high.Less(invalidation)
}

func runnerOutcomeProgression(bullish bool, startClose, endClose num.Num) ElliottPhaseProgression {
	if startClose.IsNaN() || endClose.IsNaN() {
		return ElliottProgressionUnknown
	}
	if endClose.Equal(startClose) {
		return ElliottStalled
	}
	if bullish && startClose.Less(endClose) || !bullish && endClose.Less(startClose) {
		return ElliottAdvancing
	}
	return ElliottReversing
}

const ElliottWalkForwardBaselineDegree = ElliottMinute

func ElliottWalkForwardBaselineConfig() WalkForwardConfig {
	return WalkForwardConfig{
		MinTrainBars: 252, TestBars: 200, StepBars: 65, PurgeBars: 5, EmbargoBars: 5, HoldoutBars: 320,
		PrimaryHorizon: 60, ReportingHorizons: []int{30, 150}, OptimizationTopK: 3, ReportingTopKs: []int{1, 5}, Seed: 42,
	}
}

func DefaultElliottWalkForwardBaselineContext() (ElliottWaveWalkForwardContext, error) {
	return NewElliottWalkForwardBaselineContext(ElliottWalkForwardBaselineDegree)
}

func NewElliottWalkForwardBaselineContext(degree ElliottDegree) (ElliottWaveWalkForwardContext, error) {
	if degree > ElliottSubMinuette {
		return ElliottWaveWalkForwardContext{}, errors.New("Elliott 基线级别无效")
	}
	filter := ElliottSwingFilterFunc(func(swings []ElliottSwing) []ElliottSwing {
		if swings == nil {
			return []ElliottSwing{}
		}
		return slices.Clone(swings)
	})
	runner := NewElliottWaveAnalysisRunnerBuilder().Degree(degree).HigherDegrees(2).LowerDegrees(2).MaxScenarios(25).
		MinConfidence(0).ScenarioSwingWindow(0).SwingDetector(NewFractalElliottSwingDetector(2)).SwingFilter(filter).Build()
	return NewElliottWaveWalkForwardContext(runner, nil, 5, map[string]string{
		"profile": "baseline-minute-f2-h2l2-max25-sw0", "degree": degree.String(),
	})
}
