package ta

import "github.com/biuware/ta4go/num"

type ElliottFibonacciValidator struct {
	prototype                                                                                  num.Num
	tolerance                                                                                  num.Num
	w2Min, w2Max, w3Min, w3Max, w4Min, w4Max, w5Min, w5Max, wBMin, wBMax, wBFlat, wCMin, wCMax num.Num
}

func NewElliottFibonacciValidator(prototype num.Num) *ElliottFibonacciValidator {
	return NewElliottFibonacciValidatorWithTolerance(prototype, prototype.FromFloat(.05))
}
func NewElliottFibonacciValidatorWithTolerance(prototype, tolerance num.Num) *ElliottFibonacciValidator {
	v := func(f float64) num.Num { return prototypeNumber(prototype, f) }
	return &ElliottFibonacciValidator{prototype: prototype, tolerance: tolerance, w2Min: v(.382), w2Max: v(.786), w3Min: v(1), w3Max: v(2.618), w4Min: v(.236), w4Max: v(.786), w5Min: v(.618), w5Max: v(1.618), wBMin: v(.382), wBMax: v(.886), wBFlat: v(.786), wCMin: v(1), wCMax: v(1.618)}
}
func (v *ElliottFibonacciValidator) Tolerance() num.Num { return v.tolerance }
func (v *ElliottFibonacciValidator) rangeValid(numerator, denominator, lower, upper num.Num) bool {
	if !finiteNumber(numerator) || !finiteNumber(denominator) || denominator.IsZero() {
		return false
	}
	ratio := numerator.Div(denominator).Abs()
	low, high := lower.Sub(v.tolerance), upper.Add(v.tolerance)
	return !ratio.Less(low) && !high.Less(ratio)
}
func (v *ElliottFibonacciValidator) WaveTwoRetracementValid(w1, w2 ElliottSwing) bool {
	return v.rangeValid(w2.Amplitude(), w1.Amplitude(), v.w2Min, v.w2Max)
}
func (v *ElliottFibonacciValidator) WaveThreeExtensionValid(w1, w3 ElliottSwing) bool {
	return v.rangeValid(w3.Amplitude(), w1.Amplitude(), v.w3Min, v.w3Max)
}
func (v *ElliottFibonacciValidator) WaveFourRetracementValid(w3, w4 ElliottSwing) bool {
	return v.rangeValid(w4.Amplitude(), w3.Amplitude(), v.w4Min, v.w4Max)
}
func (v *ElliottFibonacciValidator) WaveFiveProjectionValid(w1, w5 ElliottSwing) bool {
	return v.rangeValid(w5.Amplitude(), w1.Amplitude(), v.w5Min, v.w5Max)
}
func (v *ElliottFibonacciValidator) WaveBRetracementValid(wA, wB ElliottSwing) bool {
	return v.rangeValid(wB.Amplitude(), wA.Amplitude(), v.wBMin, v.wBMax)
}
func (v *ElliottFibonacciValidator) WaveBFlatRetracementValid(wA, wB ElliottSwing) bool {
	return v.rangeValid(wB.Amplitude(), wA.Amplitude(), v.wBFlat, v.wBMax)
}
func (v *ElliottFibonacciValidator) WaveCExtensionValid(wA, wC ElliottSwing) bool {
	return v.rangeValid(wC.Amplitude(), wA.Amplitude(), v.wCMin, v.wCMax)
}

func (v *ElliottFibonacciValidator) RatioProximityScore(numerator, denominator, lower, upper, ideal num.Num) num.Num {
	unknown := v.prototype.FromFloat(0)
	if !finiteNumber(numerator) || !finiteNumber(denominator) || denominator.IsZero() {
		return unknown
	}
	ratio := numerator.Div(denominator).Abs()
	low, high := lower.Sub(v.tolerance), upper.Add(v.tolerance)
	if ratio.Less(low) || high.Less(ratio) {
		return unknown
	}
	distance := ratio.Sub(ideal).Abs()
	half := upper.Sub(lower).Div(prototypeNumber(v.prototype, 2))
	if half.IsZero() {
		return prototypeNumber(v.prototype, 1)
	}
	one := prototypeNumber(v.prototype, 1)
	score := one.Sub(distance.Div(half).Mul(prototypeNumber(v.prototype, .5)))
	if score.Less(unknown) {
		return unknown
	}
	if one.Less(score) {
		return one
	}
	return score
}
func (v *ElliottFibonacciValidator) waveScore(a, b ElliottSwing, lower, upper, ideal num.Num) num.Num {
	return v.RatioProximityScore(b.Amplitude(), a.Amplitude(), lower, upper, ideal)
}
func (v *ElliottFibonacciValidator) WaveTwoProximityScore(w1, w2 ElliottSwing) num.Num {
	return v.waveScore(w1, w2, v.w2Min, v.w2Max, prototypeNumber(v.prototype, .618))
}
func (v *ElliottFibonacciValidator) WaveThreeProximityScore(w1, w3 ElliottSwing) num.Num {
	return v.waveScore(w1, w3, v.w3Min, v.w3Max, prototypeNumber(v.prototype, 1.618))
}
func (v *ElliottFibonacciValidator) WaveFourProximityScore(w3, w4 ElliottSwing) num.Num {
	return v.waveScore(w3, w4, v.w4Min, v.w4Max, prototypeNumber(v.prototype, .382))
}
func (v *ElliottFibonacciValidator) WaveFiveProximityScore(w1, w5 ElliottSwing) num.Num {
	return v.waveScore(w1, w5, v.w5Min, v.w5Max, prototypeNumber(v.prototype, 1))
}
func (v *ElliottFibonacciValidator) WaveBProximityScore(wA, wB ElliottSwing) num.Num {
	return v.waveScore(wA, wB, v.wBMin, v.wBMax, prototypeNumber(v.prototype, .618))
}
func (v *ElliottFibonacciValidator) WaveCProximityScore(wA, wC ElliottSwing) num.Num {
	return v.waveScore(wA, wC, v.wCMin, v.wCMax, prototypeNumber(v.prototype, 1))
}
