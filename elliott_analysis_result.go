package ta

import (
	"errors"
	"slices"

	"github.com/biuware/ta4go/num"
)

// ElliottWaveCount 统计已确认摆动及可选的单个临时终端摆动。
type ElliottWaveCount struct{ Confirmed, Provisional int }

func NewElliottWaveCount(confirmed, provisional int) (ElliottWaveCount, error) {
	if confirmed < 0 {
		return ElliottWaveCount{}, errors.New("已确认浪数不能为负")
	}
	if provisional < 0 || provisional > 1 {
		return ElliottWaveCount{}, errors.New("临时浪数只能为零或一")
	}
	if int64(confirmed)+int64(provisional) > int64(^uint(0)>>1) {
		return ElliottWaveCount{}, errors.New("总浪数超出整数范围")
	}
	return ElliottWaveCount{Confirmed: confirmed, Provisional: provisional}, nil
}

func ElliottConfirmedWaveCount(confirmed int) ElliottWaveCount {
	count, err := NewElliottWaveCount(confirmed, 0)
	if err != nil {
		panic(err)
	}
	return count
}

func (w ElliottWaveCount) IncludingProvisional() int { return w.Confirmed + w.Provisional }
func (w ElliottWaveCount) HasProvisional() bool      { return w.Provisional == 1 }

// ElliottAnalysisDiagnostics 保存一次情景生成的候选和分支诊断。
type ElliottAnalysisDiagnostics struct {
	CandidateScenarioCountBeforePrune, RetainedScenarioCount                        int
	ImpulseDecompositionBranchCount, CorrectiveDecompositionBranchCount             int
	ImpulseDecompositionPrunedBranchCount, CorrectiveDecompositionPrunedBranchCount int
}

func NewElliottAnalysisDiagnostics(candidates, retained, impulseBranches, correctiveBranches, impulsePruned, correctivePruned int) (ElliottAnalysisDiagnostics, error) {
	values := []int{candidates, retained, impulseBranches, correctiveBranches, impulsePruned, correctivePruned}
	for _, value := range values {
		if value < 0 {
			return ElliottAnalysisDiagnostics{}, errors.New("分析诊断计数不能为负")
		}
	}
	return ElliottAnalysisDiagnostics{
		CandidateScenarioCountBeforePrune: candidates, RetainedScenarioCount: retained,
		ImpulseDecompositionBranchCount: impulseBranches, CorrectiveDecompositionBranchCount: correctiveBranches,
		ImpulseDecompositionPrunedBranchCount: impulsePruned, CorrectiveDecompositionPrunedBranchCount: correctivePruned,
	}, nil
}

func EmptyElliottAnalysisDiagnostics() ElliottAnalysisDiagnostics {
	return ElliottAnalysisDiagnostics{}
}

func (d ElliottAnalysisDiagnostics) TotalImpulseDecompositionBranchCount() int {
	return d.ImpulseDecompositionBranchCount + d.ImpulseDecompositionPrunedBranchCount
}

func (d ElliottAnalysisDiagnostics) TotalCorrectiveDecompositionBranchCount() int {
	return d.CorrectiveDecompositionBranchCount + d.CorrectiveDecompositionPrunedBranchCount
}

func (d ElliottAnalysisDiagnostics) ImpulsePruningHitRate() float64 {
	total := d.TotalImpulseDecompositionBranchCount()
	if total == 0 {
		return 0
	}
	return float64(d.ImpulseDecompositionPrunedBranchCount) / float64(total)
}

func (d ElliottAnalysisDiagnostics) CorrectivePruningHitRate() float64 {
	total := d.TotalCorrectiveDecompositionBranchCount()
	if total == 0 {
		return 0
	}
	return float64(d.CorrectiveDecompositionPrunedBranchCount) / float64(total)
}

// ElliottAnalysisResultConfig 提供分析结果的原始字段。
type ElliottAnalysisResultConfig struct {
	Degree                     ElliottDegree
	Index                      int
	RawSwings, ProcessedSwings []ElliottSwing
	Scenarios                  *ElliottScenarioSet
	ConfidenceBreakdowns       map[string]ElliottConfidenceBreakdown
	Channel                    *ElliottChannel
	TrendBias                  *ElliottTrendBias
	WaveCount                  *ElliottWaveCount
	Diagnostics                *ElliottAnalysisDiagnostics
}

// ElliottAnalysisResult 保存某一级别和 K 线索引处的完整分析快照。
type ElliottAnalysisResult struct {
	Degree               ElliottDegree
	Index                int
	RawSwings            []ElliottSwing
	ProcessedSwings      []ElliottSwing
	Scenarios            ElliottScenarioSet
	ConfidenceBreakdowns map[string]ElliottConfidenceBreakdown
	Channel              ElliottChannel
	TrendBias            ElliottTrendBias
	WaveCount            ElliottWaveCount
	Diagnostics          ElliottAnalysisDiagnostics
}

func NewElliottAnalysisResult(config ElliottAnalysisResultConfig) (ElliottAnalysisResult, error) {
	if config.Degree > ElliottSubMinuette {
		return ElliottAnalysisResult{}, errors.New("Elliott 分析结果级别无效")
	}
	result := ElliottAnalysisResult{
		Degree: config.Degree, Index: config.Index, RawSwings: cloneElliottSwings(config.RawSwings),
		ProcessedSwings:      cloneElliottSwings(config.ProcessedSwings),
		Scenarios:            EmptyElliottScenarioSet(config.Index),
		ConfidenceBreakdowns: map[string]ElliottConfidenceBreakdown{},
		Channel:              ElliottChannel{Upper: num.NaN(), Lower: num.NaN(), Median: num.NaN()},
		TrendBias:            UnknownElliottTrendBias(), WaveCount: ElliottConfirmedWaveCount(len(config.ProcessedSwings)),
		Diagnostics: EmptyElliottAnalysisDiagnostics(),
	}
	if config.Scenarios != nil {
		result.Scenarios = *config.Scenarios
	}
	if config.ConfidenceBreakdowns != nil {
		result.ConfidenceBreakdowns = make(map[string]ElliottConfidenceBreakdown, len(config.ConfidenceBreakdowns))
		for id, breakdown := range config.ConfidenceBreakdowns {
			copied := breakdown
			copied.Factors = slices.Clone(breakdown.Factors)
			result.ConfidenceBreakdowns[id] = copied
		}
	}
	if config.Channel != nil {
		result.Channel = *config.Channel
	}
	if config.TrendBias != nil {
		result.TrendBias = *config.TrendBias
	}
	if config.WaveCount != nil {
		if _, err := NewElliottWaveCount(config.WaveCount.Confirmed, config.WaveCount.Provisional); err != nil {
			return ElliottAnalysisResult{}, err
		}
		result.WaveCount = *config.WaveCount
	}
	if config.Diagnostics != nil {
		d := *config.Diagnostics
		if _, err := NewElliottAnalysisDiagnostics(d.CandidateScenarioCountBeforePrune, d.RetainedScenarioCount,
			d.ImpulseDecompositionBranchCount, d.CorrectiveDecompositionBranchCount,
			d.ImpulseDecompositionPrunedBranchCount, d.CorrectiveDecompositionPrunedBranchCount); err != nil {
			return ElliottAnalysisResult{}, err
		}
		result.Diagnostics = d
	}
	if result.WaveCount.HasProvisional() && len(result.ProcessedSwings) == 0 {
		return ElliottAnalysisResult{}, errors.New("存在临时浪时必须包含处理的终端摆动")
	}
	return result, nil
}

func (r ElliottAnalysisResult) ProvisionalTerminalSwing() (ElliottSwing, bool) {
	if !r.WaveCount.HasProvisional() || len(r.ProcessedSwings) == 0 {
		return ElliottSwing{}, false
	}
	return r.ProcessedSwings[len(r.ProcessedSwings)-1], true
}

func (r ElliottAnalysisResult) UsesProvisionalTerminal(scenario ElliottScenario) bool {
	if len(scenario.Swings) == 0 {
		return false
	}
	provisional, ok := r.ProvisionalTerminalSwing()
	if !ok {
		return false
	}
	terminal := scenario.Swings[len(scenario.Swings)-1]
	return terminal.Degree == provisional.Degree && terminal.ToIndex == provisional.ToIndex &&
		(terminal.ToPrice.Equal(provisional.ToPrice) || terminal.ToPrice.Less(provisional.ToPrice) || provisional.ToPrice.Less(terminal.ToPrice))
}

func (r ElliottAnalysisResult) BreakdownFor(scenario ElliottScenario) (ElliottConfidenceBreakdown, bool) {
	breakdown, ok := r.ConfidenceBreakdowns[scenario.ID]
	return breakdown, ok
}
