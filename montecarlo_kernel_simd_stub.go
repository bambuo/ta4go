//go:build !goexperiment.simd

package ta

import "errors"

const monteCarloKernelSIMDProviderID = "montecarlo-simd"

// monteCarloKernelSIMDProvider 在未开启 GOEXPERIMENT=simd 的构建中报告不支持。
type monteCarloKernelSIMDProvider struct{}

// NewMonteCarloKernelSIMDProvider 返回一个在默认构建中始终拒绝请求的占位提供程序。
// 启用 SIMD 需要以 GOEXPERIMENT=simd 构建。
func NewMonteCarloKernelSIMDProvider() AccelerationProvider {
	return monteCarloKernelSIMDProvider{}
}

// ProviderID 返回稳定的提供程序标识。
func (monteCarloKernelSIMDProvider) ProviderID() string { return monteCarloKernelSIMDProviderID }

// MonteCarloKernelSIMDAvailable 返回当前构建是否包含原生（非模拟）SIMD 内核。
func MonteCarloKernelSIMDAvailable() bool { return false }

// Assess 在默认构建中拒绝所有请求，并给出明确的构建提示。
func (monteCarloKernelSIMDProvider) Assess(request AccelerationKernelRequest) AccelerationAssessment {
	return NewUnsupportedAccelerationAssessment(AccelerationBackendCPU, "simd-unavailable", AccelerationDiagnosticUnsupported,
		monteCarloKernelSIMDProviderID, "需要以 GOEXPERIMENT=simd 构建才能启用 SIMD 内核")
}

// Execute 在默认构建中始终失败。
func (monteCarloKernelSIMDProvider) Execute(request AccelerationKernelRequest) (*AccelerationKernelResult, error) {
	return nil, errors.New("SIMD 内核需要以 GOEXPERIMENT=simd 构建")
}
