//go:build goexperiment.simd

package ta

import (
	"math"
	"simd"
	"testing"
)

func monteCarloKernelSIMDTestUniform(state *uint64) float64 {
	// 确定性伪随机 53 位均匀数，模拟 NextDouble 的取值分布。
	*state = *state*6364136223846793005 + 1442695040888963407
	mixed := MonteCarloKernelMix64(int64(*state))
	return MonteCarloKernelToUnitDouble(mixed)
}

func TestMonteCarloKernelSIMDVectorMathMatchesScalar(t *testing.T) {
	lanes := simd.BroadcastFloat64s(1).Len()
	state := uint64(0x9E3779B97F4A7C15)
	for iter := 0; iter < 4000; iter++ {
		logInputs := make([]float64, lanes)
		cosInputs := make([]float64, lanes)
		firstInputs := make([]float64, lanes)
		secondInputs := make([]float64, lanes)
		for lane := 0; lane < lanes; lane++ {
			u := monteCarloKernelSIMDTestUniform(&state)
			logInputs[lane] = 1 - u
			cosInputs[lane] = 2 * math.Pi * monteCarloKernelSIMDTestUniform(&state)
			firstInputs[lane] = monteCarloKernelSIMDTestUniform(&state)
			secondInputs[lane] = monteCarloKernelSIMDTestUniform(&state)
			if logInputs[lane] <= 0 {
				logInputs[lane] = 0.5
			}
		}
		logOut := make([]float64, lanes)
		cosOut := make([]float64, lanes)
		gaussianOut := make([]float64, lanes)
		monteCarloKernelSIMDLog(simd.LoadFloat64s(logInputs)).Store(logOut)
		monteCarloKernelSIMDCos(simd.LoadFloat64s(cosInputs)).Store(cosOut)
		monteCarloKernelSIMDGaussian(simd.LoadFloat64s(firstInputs), simd.LoadFloat64s(secondInputs)).Store(gaussianOut)
		for lane := 0; lane < lanes; lane++ {
			if want, got := monteCarloStrictLog(logInputs[lane]), logOut[lane]; math.Float64bits(want) != math.Float64bits(got) {
				t.Fatalf("log 第 %d 轮 lane %d 不一致：x=%.17g want %x got %x", iter, lane, logInputs[lane], math.Float64bits(want), math.Float64bits(got))
			}
			if want, got := monteCarloStrictCos(cosInputs[lane]), cosOut[lane]; math.Float64bits(want) != math.Float64bits(got) {
				t.Fatalf("cos 第 %d 轮 lane %d 不一致：x=%.17g want %x got %x", iter, lane, cosInputs[lane], math.Float64bits(want), math.Float64bits(got))
			}
			wantGaussian := MonteCarloKernelGaussian(firstInputs[lane], secondInputs[lane])
			if got := gaussianOut[lane]; math.Float64bits(wantGaussian) != math.Float64bits(got) {
				t.Fatalf("gaussian 第 %d 轮 lane %d 不一致：want %x got %x", iter, lane, math.Float64bits(wantGaussian), math.Float64bits(got))
			}
		}
	}
}
