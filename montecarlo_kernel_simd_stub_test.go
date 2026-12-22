//go:build !goexperiment.simd

package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
)

func TestMonteCarloKernelSIMDStub(t *testing.T) {
	if ta.MonteCarloKernelSIMDAvailable() {
		t.Fatal("默认构建不应报告 SIMD 可用")
	}
	provider := ta.NewMonteCarloKernelSIMDProvider()
	if provider == nil {
		t.Fatal("默认构建的占位提供程序不应为 nil")
	}
	settings, err := ta.NewMonteCarloSettings(2, 4, 3, 7, []float64{.5})
	if err != nil {
		t.Fatal(err)
	}
	kernel, err := ta.NewMonteCarloKernel(settings, ta.ElliottShockNormal, ta.ElliottVolatilityConstant, 0.94)
	if err != nil {
		t.Fatal(err)
	}
	request, err := ta.NewAccelerationKernelRequest(kernel.Operation(), 0, 0, 4, ta.AccelerationNumericFloat64,
		ta.AccelerationDeterminismBitwiseIdentical, 7, math.NaN(), kernel.Params(),
		[][]float64{make([]float64, 1), make([]float64, 1), make([]float64, 1), make([]float64, 1), make([]float64, 3)}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if assessment := provider.Assess(*request); assessment.Supported {
		t.Fatal("默认构建的占位提供程序应拒绝评估")
	}
	if _, err := provider.Execute(*request); err == nil {
		t.Fatal("默认构建的占位提供程序应拒绝执行")
	}
}
