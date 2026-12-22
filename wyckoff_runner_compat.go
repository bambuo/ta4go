package ta

import (
	"errors"

	"github.com/biuware/ta4go/num"
)

// WyckoffCycleAnalysisRunner 按配置执行基准及高低级别 Wyckoff 周期分析。
type WyckoffCycleAnalysisRunner struct{ Config WyckoffCycleAnalysisConfig }

type WyckoffCycleAnalysisRunnerBuilder struct{ Config WyckoffCycleAnalysisConfig }

// WyckoffCycleFacadeBuilder 按给定行情序列构建 Wyckoff 周期门面。
type WyckoffCycleFacadeBuilder struct {
	series *Series
	config WyckoffConfig
}

// NewWyckoffCycleFacadeBuilder 创建使用默认参数的门面构造器。
func NewWyckoffCycleFacadeBuilder(series *Series) *WyckoffCycleFacadeBuilder {
	if series == nil {
		panic("Wyckoff 周期门面构造器缺少行情")
	}
	return &WyckoffCycleFacadeBuilder{series: series, config: DefaultWyckoffConfig()}
}

// WithSwingConfiguration 配置摆动前置、后置及允许相等根数。
func (b *WyckoffCycleFacadeBuilder) WithSwingConfiguration(preceding, following, allowedEqual int) *WyckoffCycleFacadeBuilder {
	if preceding < 1 || following < 0 || allowedEqual < 0 {
		panic("Wyckoff 摆动窗口需要正前置根数和非负后置、相等根数")
	}
	b.config.PrecedingSwingBars, b.config.FollowingSwingBars, b.config.AllowedEqualSwingBars = preceding, following, allowedEqual
	return b
}

// WithVolumeWindows 配置成交量短长均值窗口。
func (b *WyckoffCycleFacadeBuilder) WithVolumeWindows(short, long int) *WyckoffCycleFacadeBuilder {
	if short < 1 || long < short {
		panic("Wyckoff 成交量窗口无效")
	}
	b.config.VolumeShortWindow, b.config.VolumeLongWindow = short, long
	return b
}

// WithTolerances 配置突破和回测容差。
func (b *WyckoffCycleFacadeBuilder) WithTolerances(breakout, retest num.Num) *WyckoffCycleFacadeBuilder {
	if breakout.IsNaN() || retest.IsNaN() || breakout.Less(num.Int(0)) || retest.Less(num.Int(0)) {
		panic("Wyckoff 容差不能为负或非数值")
	}
	b.config.BreakoutTolerance, b.config.RetestTolerance = breakout, retest
	return b
}

// WithVolumeThresholds 配置高潮和枯竭成交量阈值。
func (b *WyckoffCycleFacadeBuilder) WithVolumeThresholds(climax, dryUp num.Num) *WyckoffCycleFacadeBuilder {
	if climax.IsNaN() || dryUp.IsNaN() || climax.Less(num.Int(0)) || dryUp.Less(num.Int(0)) {
		panic("Wyckoff 成交量阈值不能为负或非数值")
	}
	b.config.ClimaxThreshold, b.config.DryUpThreshold = climax, dryUp
	return b
}

// Build 构造独立门面，不修改后续对构造器的更改。
func (b *WyckoffCycleFacadeBuilder) Build() *WyckoffCycleFacade {
	return NewWyckoffCycleFacadeWith(b.series, b.config)
}

func NewWyckoffCycleAnalysisRunnerBuilder() *WyckoffCycleAnalysisRunnerBuilder {
	return &WyckoffCycleAnalysisRunnerBuilder{Config: DefaultWyckoffCycleAnalysisConfig()}
}

func (b *WyckoffCycleAnalysisRunnerBuilder) HigherDegrees(value int) *WyckoffCycleAnalysisRunnerBuilder {
	b.Config.HigherDegrees = value
	return b
}
func (b *WyckoffCycleAnalysisRunnerBuilder) LowerDegrees(value int) *WyckoffCycleAnalysisRunnerBuilder {
	b.Config.LowerDegrees = value
	return b
}
func (b *WyckoffCycleAnalysisRunnerBuilder) SeriesSelector(value func(*Series, int) *Series) *WyckoffCycleAnalysisRunnerBuilder {
	b.Config.SeriesSelector = value
	return b
}
func (b *WyckoffCycleAnalysisRunnerBuilder) ConfigurationProvider(value func(*Series, int, WyckoffDegreeConfiguration) *WyckoffDegreeConfiguration) *WyckoffCycleAnalysisRunnerBuilder {
	b.Config.ConfigurationProvider = value
	return b
}
func (b *WyckoffCycleAnalysisRunnerBuilder) AnalysisRunner(value func(*Series, WyckoffDegreeConfiguration) *WyckoffCycleSnapshot) *WyckoffCycleAnalysisRunnerBuilder {
	b.Config.AnalysisRunner = value
	return b
}
func (b *WyckoffCycleAnalysisRunnerBuilder) WithSwingConfiguration(preceding, following, allowedEqual int) *WyckoffCycleAnalysisRunnerBuilder {
	if preceding < 1 || following < 0 || allowedEqual < 0 {
		panic("Wyckoff 摆动窗口需要正前置根数和非负后置、相等根数")
	}
	b.Config.Base.PrecedingSwingBars, b.Config.Base.FollowingSwingBars, b.Config.Base.AllowedEqualSwingBars = preceding, following, allowedEqual
	return b
}
func (b *WyckoffCycleAnalysisRunnerBuilder) WithVolumeWindows(short, long int) *WyckoffCycleAnalysisRunnerBuilder {
	if short < 1 || long < short {
		panic("Wyckoff 成交量窗口无效")
	}
	b.Config.Base.VolumeShortWindow, b.Config.Base.VolumeLongWindow = short, long
	return b
}
func (b *WyckoffCycleAnalysisRunnerBuilder) WithTolerances(breakout, retest num.Num) *WyckoffCycleAnalysisRunnerBuilder {
	if breakout.IsNaN() || retest.IsNaN() || breakout.Less(num.Int(0)) || retest.Less(num.Int(0)) {
		panic("Wyckoff 容差不能为负或非数值")
	}
	b.Config.Base.BreakoutTolerance, b.Config.Base.RetestTolerance = breakout, retest
	return b
}
func (b *WyckoffCycleAnalysisRunnerBuilder) WithVolumeThresholds(climax, dryUp num.Num) *WyckoffCycleAnalysisRunnerBuilder {
	if climax.IsNaN() || dryUp.IsNaN() || climax.Less(num.Int(0)) || dryUp.Less(num.Int(0)) {
		panic("Wyckoff 成交量阈值不能为负或非数值")
	}
	b.Config.Base.ClimaxThreshold, b.Config.Base.DryUpThreshold = climax, dryUp
	return b
}
func (b *WyckoffCycleAnalysisRunnerBuilder) Build() *WyckoffCycleAnalysisRunner {
	return &WyckoffCycleAnalysisRunner{Config: b.Config}
}

func (r *WyckoffCycleAnalysisRunner) Analyze(series *Series) (WyckoffCycleAnalysisResult, error) {
	if r == nil {
		return WyckoffCycleAnalysisResult{}, errors.New("Wyckoff 分析运行器不能为空")
	}
	return AnalyzeWyckoffCycles(series, r.Config)
}
