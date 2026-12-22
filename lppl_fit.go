package ta

import (
	"errors"
	"math"
)

type LPPLCalibrationProfile struct {
	Window, MSteps, OmegaSteps                               int
	MinM, MaxM                                               float64
	MinOmega, MaxOmega                                       float64
	MinCriticalOffset, MaxCriticalOffset, CriticalOffsetStep int
	MaxEvaluations                                           int
	MinRSquared                                              float64
}

func DefaultLPPLCalibrationProfile() LPPLCalibrationProfile {
	return LPPLCalibrationProfile{Window: 500, MinM: .1, MaxM: .9, MSteps: 5, MinOmega: 6, MaxOmega: 13, OmegaSteps: 8, MinCriticalOffset: 1, MaxCriticalOffset: 60, CriticalOffsetStep: 5, MaxEvaluations: 120, MinRSquared: .75}
}

func NewLPPLCalibrationProfile(window int, minM, maxM float64, mSteps int, minOmega, maxOmega float64, omegaSteps, minCriticalOffset, maxCriticalOffset, criticalOffsetStep, maxEvaluations int, minRSquared float64) (LPPLCalibrationProfile, error) {
	if window < 5 {
		return LPPLCalibrationProfile{}, errors.New("LPPLS 窗口至少五根")
	}
	if !finite64(minM) || !finite64(maxM) || minM <= 0 || maxM <= minM || maxM >= 1 {
		return LPPLCalibrationProfile{}, errors.New("LPPLS m 范围必须满足 0 < minM < maxM < 1")
	}
	if mSteps < 1 {
		return LPPLCalibrationProfile{}, errors.New("LPPLS m 步数必须为正")
	}
	if !finite64(minOmega) || !finite64(maxOmega) || minOmega <= 0 || maxOmega <= minOmega {
		return LPPLCalibrationProfile{}, errors.New("LPPLS omega 范围必须满足 0 < minOmega < maxOmega")
	}
	if omegaSteps < 1 {
		return LPPLCalibrationProfile{}, errors.New("LPPLS omega 步数必须为正")
	}
	if minCriticalOffset < 1 || maxCriticalOffset < minCriticalOffset {
		return LPPLCalibrationProfile{}, errors.New("LPPLS 临界时间偏移必须为正且有序")
	}
	if criticalOffsetStep < 1 || maxEvaluations < 1 {
		return LPPLCalibrationProfile{}, errors.New("LPPLS 步数和评估数必须为正")
	}
	if !finite64(minRSquared) || minRSquared < 0 || minRSquared > 1 {
		return LPPLCalibrationProfile{}, errors.New("LPPLS 最小决定系数必须位于零至一")
	}
	if maxEvaluations > 10000 {
		return LPPLCalibrationProfile{}, errors.New("LPPLS 最大评估数不能超过一万")
	}
	criticalSteps := int64(maxCriticalOffset-minCriticalOffset)/int64(criticalOffsetStep) + 1
	if criticalSteps > 100000 || int64(mSteps) > 100000 || int64(omegaSteps) > 100000 || criticalSteps*int64(mSteps)*int64(omegaSteps) > 100000 {
		return LPPLCalibrationProfile{}, errors.New("LPPLS 搜索网格不能超过十万个点")
	}
	grid := criticalSteps * int64(mSteps) * int64(omegaSteps)
	if (grid+int64(maxEvaluations))*int64(window) > 100000000 {
		return LPPLCalibrationProfile{}, errors.New("LPPLS 每次拟合的计算量超出上限")
	}
	return LPPLCalibrationProfile{Window: window, MinM: minM, MaxM: maxM, MSteps: mSteps, MinOmega: minOmega, MaxOmega: maxOmega, OmegaSteps: omegaSteps, MinCriticalOffset: minCriticalOffset, MaxCriticalOffset: maxCriticalOffset, CriticalOffsetStep: criticalOffsetStep, MaxEvaluations: maxEvaluations, MinRSquared: minRSquared}, nil
}

func finite64(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

func (p LPPLCalibrationProfile) rebuild(change func(*LPPLCalibrationProfile)) LPPLCalibrationProfile {
	change(&p)
	next, err := NewLPPLCalibrationProfile(p.Window, p.MinM, p.MaxM, p.MSteps, p.MinOmega, p.MaxOmega, p.OmegaSteps, p.MinCriticalOffset, p.MaxCriticalOffset, p.CriticalOffsetStep, p.MaxEvaluations, p.MinRSquared)
	if err != nil {
		panic(err)
	}
	return next
}
func (p LPPLCalibrationProfile) WithWindow(window int) LPPLCalibrationProfile {
	return p.rebuild(func(n *LPPLCalibrationProfile) { n.Window = window })
}
func (p LPPLCalibrationProfile) WithExponentSearch(min, max float64, steps int) LPPLCalibrationProfile {
	return p.rebuild(func(n *LPPLCalibrationProfile) { n.MinM, n.MaxM, n.MSteps = min, max, steps })
}
func (p LPPLCalibrationProfile) WithFrequencySearch(min, max float64, steps int) LPPLCalibrationProfile {
	return p.rebuild(func(n *LPPLCalibrationProfile) { n.MinOmega, n.MaxOmega, n.OmegaSteps = min, max, steps })
}
func (p LPPLCalibrationProfile) WithCriticalTimeSearch(minimumOffset, maximumOffset, step int) LPPLCalibrationProfile {
	return p.rebuild(func(n *LPPLCalibrationProfile) {
		n.MinCriticalOffset, n.MaxCriticalOffset, n.CriticalOffsetStep = minimumOffset, maximumOffset, step
	})
}
func (p LPPLCalibrationProfile) WithOptimizerSettings(maxEvaluations int, minRSquared float64) LPPLCalibrationProfile {
	return p.rebuild(func(n *LPPLCalibrationProfile) { n.MaxEvaluations, n.MinRSquared = maxEvaluations, minRSquared })
}

type LPPLFitStatus uint8

const (
	LPPLInsufficientData LPPLFitStatus = iota
	LPPLInvalidInput
	LPPLOptimizerFailed
	LPPLValid
)

type LPPLFit struct {
	Window                                                          int
	Status                                                          LPPLFitStatus
	A, B, C1, C2, CriticalTime, M, Omega, RSS, RMS, RSquared        float64
	CriticalOffset, Evaluations                                     int
	PredictedLogPrice, Residual, MaxAbsResidual, NormalizedResidual float64
}

func NewLPPLFit(window int, status LPPLFitStatus, a, b, c1, c2, criticalTime, m, omega, rss, rms, rSquared float64, criticalOffset, evaluations int, predictedLogPrice, residual, maxAbsResidual, normalizedResidual float64) (LPPLFit, error) {
	if window < 0 || status > LPPLValid || evaluations < 0 {
		return LPPLFit{}, errors.New("LPPLS 拟合窗口、状态或评估次数无效")
	}
	fit := LPPLFit{window, status, a, b, c1, c2, criticalTime, m, omega, rss, rms, rSquared, criticalOffset, evaluations, predictedLogPrice, residual, maxAbsResidual, normalizedResidual}
	if status != LPPLValid {
		return fit, nil
	}
	if window < 5 {
		return LPPLFit{}, errors.New("有效 LPPLS 拟合至少需要五根")
	}
	for _, v := range []float64{a, b, c1, c2, criticalTime, m, omega, rss, rms, rSquared, predictedLogPrice, residual, maxAbsResidual, normalizedResidual} {
		if !finite64(v) {
			return LPPLFit{}, errors.New("有效 LPPLS 拟合诊断必须有限")
		}
	}
	if criticalTime <= float64(window) || m <= 0 || m >= 1 || omega <= 0 {
		return LPPLFit{}, errors.New("有效 LPPLS 拟合参数超出可接受范围")
	}
	if rss < 0 || rms < 0 || rSquared > 1 || maxAbsResidual < 0 || math.Abs(residual) > maxAbsResidual {
		return LPPLFit{}, errors.New("有效 LPPLS 拟合残差诊断不一致")
	}
	if criticalOffset < 1 || criticalOffset != int(math.Floor(criticalTime-float64(window)+.5)) {
		return LPPLFit{}, errors.New("临界时间偏移与临界时间不一致")
	}
	if !lpplNearlyEqual(rms, math.Sqrt(rss/float64(window))) {
		return LPPLFit{}, errors.New("均方根残差与残差平方和不一致")
	}
	if !lpplNearlyEqual(normalizedResidual, normalizeLPPLResidual(residual, maxAbsResidual, predictedLogPrice)) {
		return LPPLFit{}, errors.New("归一化残差与残差诊断不一致")
	}
	return fit, nil
}

func InvalidLPPLFit(window int, status LPPLFitStatus) (LPPLFit, error) {
	nan := math.NaN()
	return NewLPPLFit(window, status, nan, nan, nan, nan, nan, nan, nan, nan, nan, nan, -1, 0, nan, nan, nan, nan)
}

func lpplNearlyEqual(a, b float64) bool {
	scale := math.Max(1, math.Max(math.Abs(a), math.Abs(b)))
	return math.Abs(a-b) <= 1e-12*scale
}

func normalizeLPPLResidual(residual, maxAbsResidual, predictedLogPrice float64) float64 {
	if maxAbsResidual <= 1e-10*math.Max(1, math.Abs(predictedLogPrice)) {
		return 0
	}
	return math.Max(-1, math.Min(1, residual/maxAbsResidual))
}

func (f LPPLFit) IsConverged() bool {
	if f.Status != LPPLValid {
		return false
	}
	for _, v := range []float64{f.A, f.B, f.C1, f.C2, f.CriticalTime, f.M, f.Omega, f.RSS, f.RMS, f.RSquared, f.PredictedLogPrice, f.Residual, f.MaxAbsResidual, f.NormalizedResidual} {
		if !finite64(v) {
			return false
		}
	}
	return true
}

func (f LPPLFit) IsQualified(profile LPPLCalibrationProfile) bool {
	return f.IsConverged() && f.Window == profile.Window && f.RSquared >= profile.MinRSquared && f.M >= profile.MinM && f.M <= profile.MaxM && f.Omega >= profile.MinOmega && f.Omega <= profile.MaxOmega && f.B != 0 && f.CriticalOffset >= profile.MinCriticalOffset && f.CriticalOffset <= profile.MaxCriticalOffset
}

func (f LPPLFit) FittedLogPriceAt(time float64) float64 {
	if !f.IsConverged() {
		return math.NaN()
	}
	dt := f.CriticalTime - time
	if !finite64(dt) || dt <= 0 {
		return math.NaN()
	}
	power := math.Pow(dt, f.M)
	logDt := math.Log(dt)
	return f.A + f.B*power + f.C1*power*math.Cos(f.Omega*logDt) + f.C2*power*math.Sin(f.Omega*logDt)
}
