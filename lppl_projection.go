package ta

import "github.com/biuware/ta4go/num"

// LPPLPrecomputedFits 封装逐根已校准拟合及对应配置，供指标与残差投影复用。
type LPPLPrecomputedFits struct {
	Series   *Series
	Profile  LPPLCalibrationProfile
	Fits     []LPPLFit
	Unstable int
}

func NewLPPLPrecomputedFits(s *Series, unstable int, profile LPPLCalibrationProfile, fits []LPPLFit) *LPPLPrecomputedFits {
	if s == nil || unstable < 0 || len(fits) != s.Len() {
		panic("LPPLS 拟合序列需要有效行情及等长拟合切片")
	}
	if _, err := NewLPPLCalibrationProfile(profile.Window, profile.MinM, profile.MaxM, profile.MSteps, profile.MinOmega, profile.MaxOmega, profile.OmegaSteps, profile.MinCriticalOffset, profile.MaxCriticalOffset, profile.CriticalOffsetStep, profile.MaxEvaluations, profile.MinRSquared); err != nil {
		panic(err)
	}
	return &LPPLPrecomputedFits{Series: s, Profile: profile, Fits: fits, Unstable: unstable}
}

func (f *LPPLPrecomputedFits) Value(index int) LPPLFit { return f.Fits[index] }
func (f *LPPLPrecomputedFits) UnstableBars() int       { return f.Unstable }

// Residual 返回合格拟合的归一化残差，不合格或预热期内返回 NaN。
func (f *LPPLPrecomputedFits) Residual() Indicator {
	values := make([]num.Num, f.Series.Len())
	for i := range values {
		values[i] = num.NaN()
		if i < f.Unstable || !f.Fits[i].IsQualified(f.Profile) {
			continue
		}
		factory := f.Series.Bar(0).Close.FromFloat(0)
		values[i] = factory.Add(factory.FromFloat(f.Fits[i].NormalizedResidual))
	}
	return Indicator{series: f.Series, values: values, unstable: f.Unstable}
}

// PredictedLogPrice 返回合格拟合在当前根的预测对数价格。
func (f *LPPLPrecomputedFits) PredictedLogPrice() Indicator {
	values := make([]num.Num, f.Series.Len())
	for i := range values {
		values[i] = num.NaN()
		if i < f.Unstable || !f.Fits[i].IsQualified(f.Profile) {
			continue
		}
		factory := f.Series.Bar(0).Close.FromFloat(0)
		values[i] = factory.Add(factory.FromFloat(f.Fits[i].PredictedLogPrice))
	}
	return Indicator{series: f.Series, values: values, unstable: f.Unstable}
}
