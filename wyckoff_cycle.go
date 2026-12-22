package ta

import (
	"errors"
	"strconv"
	"time"

	"github.com/biuware/ta4go/num"
)

// WyckoffCycleFacade 暴露同一配置下的 Wyckoff 阶段指标及其区间和转换位置。
type WyckoffCycleFacade struct {
	series         *Series
	config         WyckoffConfig
	phaseIndicator *WyckoffPhaseIndicator
}

func NewWyckoffCycleFacade(s *Series) *WyckoffCycleFacade {
	return NewWyckoffCycleFacadeWith(s, DefaultWyckoffConfig())
}

func NewWyckoffCycleFacadeWith(s *Series, config WyckoffConfig) *WyckoffCycleFacade {
	if s == nil {
		panic("Wyckoff 周期门面缺少行情")
	}
	return &WyckoffCycleFacade{series: s, config: config, phaseIndicator: NewWyckoffPhaseIndicatorWith(s, config)}
}

func (f *WyckoffCycleFacade) Series() *Series { return f.series }

// NewPhaseIndicator 每次返回使用相同配置构建的独立阶段指标。
func (f *WyckoffCycleFacade) NewPhaseIndicator() *WyckoffPhaseIndicator {
	return NewWyckoffPhaseIndicatorWith(f.series, f.config)
}

func (f *WyckoffCycleFacade) Phase(index int) WyckoffPhase { return f.phaseIndicator.Value(index) }
func (f *WyckoffCycleFacade) TradingRangeHigh(index int) num.Num {
	return f.phaseIndicator.TradingRangeHigh(index)
}
func (f *WyckoffCycleFacade) TradingRangeLow(index int) num.Num {
	return f.phaseIndicator.TradingRangeLow(index)
}
func (f *WyckoffCycleFacade) LastPhaseTransitionIndex(index int) int {
	return f.phaseIndicator.LastPhaseTransitionIndex(index)
}
func (f *WyckoffCycleFacade) UnstableBars() int { return f.phaseIndicator.UnstableBars() }

type WyckoffDegreeConfiguration struct {
	PrecedingSwingBars, FollowingSwingBars, AllowedEqualSwingBars       int
	VolumeShortWindow, VolumeLongWindow                                 int
	BreakoutTolerance, RetestTolerance, ClimaxThreshold, DryUpThreshold num.Num
}

type WyckoffPhaseTransition struct {
	Index                             int
	Phase                             WyckoffPhase
	TradingRangeLow, TradingRangeHigh num.Num
}

type WyckoffCycleSnapshot struct {
	StartIndex, EndIndex, UnstableBars int
	FinalPhase                         WyckoffPhase
	TradingRangeLow, TradingRangeHigh  num.Num
	LastTransitionIndex                int
	Transitions                        []WyckoffPhaseTransition
}

type WyckoffDegreeAnalysis struct {
	DegreeOffset  int
	BarCount      int
	BarDuration   time.Duration
	Configuration WyckoffDegreeConfiguration
	CycleSnapshot WyckoffCycleSnapshot
}

type WyckoffCycleAnalysisResult struct {
	BaseDegreeOffset int
	Analyses         []WyckoffDegreeAnalysis
	Notes            []string
}

func (r WyckoffCycleAnalysisResult) AnalysisFor(offset int) (WyckoffDegreeAnalysis, bool) {
	for _, analysis := range r.Analyses {
		if analysis.DegreeOffset == offset {
			return analysis, true
		}
	}
	return WyckoffDegreeAnalysis{}, false
}

func (r WyckoffCycleAnalysisResult) BaseAnalysis() (WyckoffDegreeAnalysis, bool) {
	return r.AnalysisFor(r.BaseDegreeOffset)
}

type WyckoffCycleAnalysisConfig struct {
	Base                        WyckoffConfig
	HigherDegrees, LowerDegrees int
	// 以下回调是可选的扩展点。返回空值会跳过该级别。
	SeriesSelector        func(*Series, int) *Series
	ConfigurationProvider func(*Series, int, WyckoffDegreeConfiguration) *WyckoffDegreeConfiguration
	AnalysisRunner        func(*Series, WyckoffDegreeConfiguration) *WyckoffCycleSnapshot
}

func DefaultWyckoffCycleAnalysisConfig() WyckoffCycleAnalysisConfig {
	return WyckoffCycleAnalysisConfig{Base: DefaultWyckoffConfig()}
}

func wyckoffDegreeConfig(base WyckoffConfig, offset int) WyckoffConfig {
	base.PrecedingSwingBars = max(1, base.PrecedingSwingBars+offset)
	base.FollowingSwingBars = max(0, base.FollowingSwingBars+offset)
	base.VolumeShortWindow = max(1, base.VolumeShortWindow+offset)
	base.VolumeLongWindow = max(base.VolumeShortWindow, base.VolumeLongWindow+2*offset)
	return base
}

func wyckoffBaseDegreeConfig(base WyckoffConfig) WyckoffDegreeConfiguration {
	return WyckoffDegreeConfiguration{PrecedingSwingBars: base.PrecedingSwingBars, FollowingSwingBars: base.FollowingSwingBars, AllowedEqualSwingBars: base.AllowedEqualSwingBars, VolumeShortWindow: base.VolumeShortWindow, VolumeLongWindow: base.VolumeLongWindow, BreakoutTolerance: base.BreakoutTolerance, RetestTolerance: base.RetestTolerance, ClimaxThreshold: base.ClimaxThreshold, DryUpThreshold: base.DryUpThreshold}
}

func wyckoffConfigFromDegree(config WyckoffDegreeConfiguration) WyckoffConfig {
	return WyckoffConfig{PrecedingSwingBars: config.PrecedingSwingBars, FollowingSwingBars: config.FollowingSwingBars, AllowedEqualSwingBars: config.AllowedEqualSwingBars, VolumeShortWindow: config.VolumeShortWindow, VolumeLongWindow: config.VolumeLongWindow, BreakoutTolerance: config.BreakoutTolerance, RetestTolerance: config.RetestTolerance, ClimaxThreshold: config.ClimaxThreshold, DryUpThreshold: config.DryUpThreshold}
}

func defaultWyckoffSnapshot(s *Series, degree WyckoffDegreeConfiguration) *WyckoffCycleSnapshot {
	facade := NewWyckoffCycleFacadeWith(s, wyckoffConfigFromDegree(degree))
	snapshot := facade.phaseIndicator
	start, end := snapshot.unstable, s.Len()-1
	var transitions []WyckoffPhaseTransition
	if start <= end {
		for i := start; i <= end; i++ {
			phase := snapshot.Value(i)
			if phase.CycleType == WyckoffUnknown || snapshot.LastPhaseTransitionIndex(i) != i {
				continue
			}
			transitions = append(transitions, WyckoffPhaseTransition{Index: i, Phase: phase, TradingRangeLow: snapshot.TradingRangeLow(i), TradingRangeHigh: snapshot.TradingRangeHigh(i)})
		}
	}
	return &WyckoffCycleSnapshot{StartIndex: start, EndIndex: end, UnstableBars: snapshot.UnstableBars(), FinalPhase: snapshot.Value(end), TradingRangeLow: snapshot.TradingRangeLow(end), TradingRangeHigh: snapshot.TradingRangeHigh(end), LastTransitionIndex: snapshot.LastPhaseTransitionIndex(end), Transitions: transitions}
}

// AnalyzeWyckoffCycles 按从更高级别到更低级别的顺序分析偏移零作为基准。
func AnalyzeWyckoffCycles(s *Series, config WyckoffCycleAnalysisConfig) (WyckoffCycleAnalysisResult, error) {
	if s == nil || s.Len() == 0 {
		return WyckoffCycleAnalysisResult{}, errors.New("Wyckoff 周期分析需要非空行情")
	}
	config.Base.validate()
	higher, lower := max(0, config.HigherDegrees), max(0, config.LowerDegrees)
	var offsets []int
	for i := higher; i >= 1; i-- {
		offsets = append(offsets, i)
	}
	offsets = append(offsets, 0)
	for i := 1; i <= lower; i++ {
		offsets = append(offsets, -i)
	}
	result := WyckoffCycleAnalysisResult{BaseDegreeOffset: 0}
	for _, offset := range offsets {
		selected := s
		if config.SeriesSelector != nil {
			selected = config.SeriesSelector(s, offset)
		}
		if selected == nil || selected.Len() == 0 {
			result.Notes = append(result.Notes, "Skipped degreeOffset="+strconv.Itoa(offset)+" analysis: selected series was empty")
			continue
		}
		base := wyckoffBaseDegreeConfig(config.Base)
		var degree WyckoffDegreeConfiguration
		if config.ConfigurationProvider != nil {
			provided := config.ConfigurationProvider(selected, offset, base)
			if provided == nil {
				result.Notes = append(result.Notes, "Skipped degreeOffset="+strconv.Itoa(offset)+" analysis: configuration provider returned null")
				continue
			}
			degree = *provided
		} else {
			degree = wyckoffBaseDegreeConfig(wyckoffDegreeConfig(config.Base, offset))
		}
		var cycle *WyckoffCycleSnapshot
		if config.AnalysisRunner != nil {
			cycle = config.AnalysisRunner(selected, degree)
		} else {
			cycle = defaultWyckoffSnapshot(selected, degree)
		}
		if cycle == nil {
			result.Notes = append(result.Notes, "Skipped degreeOffset="+strconv.Itoa(offset)+" analysis: runner returned null snapshot")
			continue
		}
		result.Analyses = append(result.Analyses, WyckoffDegreeAnalysis{DegreeOffset: offset, BarCount: selected.Len(), BarDuration: selected.Bar(0).Period, Configuration: degree, CycleSnapshot: *cycle})
	}
	if _, ok := result.AnalysisFor(0); !ok {
		return WyckoffCycleAnalysisResult{}, errors.New("基准 degreeOffset=0 的分析不可用")
	}
	return result, nil
}
