package ta

import "github.com/biuware/ta4go/num"

// LPPLFitSeries 对每个索引之前的窗口做 LPPLS 校准，并把当前价格作为评估点。
type LPPLFitSeries struct {
	series   *Series
	price    Indicator
	profile  LPPLCalibrationProfile
	fits     []LPPLFit
	unstable int
}

func NewLPPLFitSeries(price Indicator, profile LPPLCalibrationProfile) *LPPLFitSeries {
	if price.series == nil {
		panic("LPPLS 拟合需要行情来源")
	}
	if _, err := NewLPPLCalibrationProfile(profile.Window, profile.MinM, profile.MaxM, profile.MSteps, profile.MinOmega, profile.MaxOmega, profile.OmegaSteps, profile.MinCriticalOffset, profile.MaxCriticalOffset, profile.CriticalOffsetStep, profile.MaxEvaluations, profile.MinRSquared); err != nil {
		panic(err)
	}
	x := &LPPLFitSeries{series: price.series, price: price, profile: profile, fits: make([]LPPLFit, price.series.Len()), unstable: price.unstable + profile.Window}
	for index := range x.fits {
		x.fits[index] = x.calculate(index)
	}
	return x
}

func NewSeriesLPPLFits(s *Series, profile LPPLCalibrationProfile) *LPPLFitSeries {
	return NewLPPLFitSeries(s.Close(), profile)
}

func (x *LPPLFitSeries) centeredLogPrice(index int, level, logLevel num.Num) float64 {
	value := x.price.Value(index)
	zero := value.FromFloat(0)
	if !finiteNumber(value) || !zero.Less(value) {
		return mathNaN()
	}
	ratio := value.Div(level)
	centered := num.NaN()
	if finiteNumber(ratio) && zero.Less(ratio) {
		centered = ratio.Log()
	} else {
		logValue := value.Log()
		if !finiteNumber(logValue) {
			return mathNaN()
		}
		centered = logValue.Sub(logLevel)
	}
	if !finiteNumber(centered) {
		return mathNaN()
	}
	result := centered.Float64()
	if !finite64(result) {
		return mathNaN()
	}
	return result
}

func mathNaN() float64 { return num.NaN().Float64() }

func (x *LPPLFitSeries) calculate(index int) LPPLFit {
	window := x.profile.Window
	if index < x.unstable {
		fit, _ := InvalidLPPLFit(window, LPPLInsufficientData)
		return fit
	}
	start := index - window
	level := x.price.Value(start)
	zero := level.FromFloat(0)
	if !finiteNumber(level) || !zero.Less(level) {
		fit, _ := InvalidLPPLFit(window, LPPLInvalidInput)
		return fit
	}
	logLevel := level.Log()
	if !finiteNumber(logLevel) {
		fit, _ := InvalidLPPLFit(window, LPPLInvalidInput)
		return fit
	}
	training := make([]float64, window)
	for j := range window {
		centered := x.centeredLogPrice(start+j, level, logLevel)
		if !finite64(centered) {
			fit, _ := InvalidLPPLFit(window, LPPLInvalidInput)
			return fit
		}
		training[j] = centered
	}
	evaluation := x.centeredLogPrice(index, level, logLevel)
	primitive := logLevel.Float64()
	if !finite64(evaluation) || !finite64(primitive) {
		fit, _ := InvalidLPPLFit(window, LPPLInvalidInput)
		return fit
	}
	centeredFit, _ := CalibrateLPPLFit(training, evaluation, x.profile)
	if centeredFit.IsConverged() {
		centeredFit.A += primitive
		centeredFit.PredictedLogPrice += primitive
	}
	return centeredFit
}

func (x *LPPLFitSeries) Value(index int) LPPLFit         { return x.fits[index] }
func (x *LPPLFitSeries) UnstableBars() int               { return x.unstable }
func (x *LPPLFitSeries) Profile() LPPLCalibrationProfile { return x.profile }
func (x *LPPLFitSeries) Residual() Indicator {
	values := make([]num.Num, x.series.Len())
	for i := range values {
		values[i] = num.NaN()
		if i < x.unstable || !x.fits[i].IsQualified(x.profile) {
			continue
		}
		values[i] = x.series.Bar(0).Close.FromFloat(0).Add(x.series.Bar(0).Close.FromFloat(0).FromFloat(x.fits[i].NormalizedResidual))
	}
	return Indicator{series: x.series, values: values, unstable: x.unstable}
}
