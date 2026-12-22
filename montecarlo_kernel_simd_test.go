//go:build goexperiment.simd

package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
)

func monteCarloKernelSIMDTestRequest(t *testing.T, shockModel ta.ElliottShockModel, volMode ta.ElliottVolatilityUpdateMode,
	horizon, iterations, lookback, rows, seed int, fromInclusive int) (*ta.MonteCarloKernel, *ta.AccelerationKernelRequest) {
	t.Helper()
	settings, err := ta.NewMonteCarloSettings(horizon, iterations, lookback, int64(seed), []float64{.05, .5, .95})
	if err != nil {
		t.Fatal("构造蒙特卡洛设置失败", err)
	}
	kernel, err := ta.NewMonteCarloKernel(settings, shockModel, volMode, 0.94)
	if err != nil {
		t.Fatal("构造蒙特卡洛内核失败", err)
	}
	history := make([]float64, rows+lookback-1)
	for i := range history {
		// 确定性伪随机样本，避免测试依赖随机种子。
		history[i] = math.Sin(float64(i+1)*1.37) * 0.02
	}
	prices := make([]float64, rows)
	means := make([]float64, rows)
	drifts := make([]float64, rows)
	variances := make([]float64, rows)
	for row := range rows {
		prices[row] = 100 + float64(row)
		means[row] = math.Cos(float64(row+1)*0.41) * 0.001
		drifts[row] = math.Sin(float64(row+2)*0.73) * 0.0005
		variances[row] = 1e-4 + float64(row)*1e-6
	}
	inputs := [][]float64{prices, means, drifts, variances, history}
	request, err := ta.NewAccelerationKernelRequest(kernel.Operation(), fromInclusive, fromInclusive+rows-1, iterations,
		ta.AccelerationNumericFloat64, ta.AccelerationDeterminismBitwiseIdentical, int64(seed), math.NaN(),
		kernel.Params(), inputs, 0, 0)
	if err != nil {
		t.Fatal("构造加速请求失败", err)
	}
	return kernel, request
}

func TestMonteCarloKernelSIMDBitwiseMatchesScalar(t *testing.T) {
	if !ta.MonteCarloKernelSIMDAvailable() {
		t.Fatal("GOEXPERIMENT=simd 构建应报告 SIMD 可用")
	}
	provider := ta.NewMonteCarloKernelSIMDProvider()
	models := []ta.ElliottShockModel{ta.ElliottShockHistoricalBootstrap, ta.ElliottShockStandardizedEmpirical,
		ta.ElliottShockSmoothedEmpirical, ta.ElliottShockNormal}
	volModes := []ta.ElliottVolatilityUpdateMode{ta.ElliottVolatilityConstant, ta.ElliottVolatilityEWMA}
	iterationCases := []int{1, 2, 3, 7, 16, 17}
	for _, model := range models {
		for _, volMode := range volModes {
			for _, iterations := range iterationCases {
				rows, horizon, lookback, seed, fromInclusive := 3, 4, 7, 31+iterations, 11
				kernel, request := monteCarloKernelSIMDTestRequest(t, model, volMode, horizon, iterations, lookback, rows, seed, fromInclusive)
				assessment := provider.Assess(*request)
				if !assessment.Supported || !assessment.Deterministic {
					t.Fatalf("模型 %d 模式 %d 的评估应受支持且确定：%+v", model, volMode, assessment)
				}
				result, err := provider.Execute(*request)
				if err != nil {
					t.Fatalf("SIMD 执行失败：%v", err)
				}
				if len(result.Outputs) != request.ExpectedOutputLength() {
					t.Fatalf("输出长度 %d 与预期 %d 不符", len(result.Outputs), request.ExpectedOutputLength())
				}
				expected := make([]float64, request.ExpectedOutputLength())
				for row := range rows {
					kernel.Run(*request, row, expected[row*iterations:(row+1)*iterations])
				}
				for i := range expected {
					if math.Float64bits(expected[i]) != math.Float64bits(result.Outputs[i]) {
						t.Fatalf("模型 %d 模式 %d 迭代 %d 的第 %d 条路径不一致：标量 %x(%v) / SIMD %x(%v)",
							model, volMode, iterations, i, math.Float64bits(expected[i]), expected[i],
							math.Float64bits(result.Outputs[i]), result.Outputs[i])
					}
				}
			}
		}
	}
}

func TestMonteCarloKernelSIMDAccelerationRuntime(t *testing.T) {
	ta.ResetAccelerationRuntimeForTests()
	t.Cleanup(ta.ResetAccelerationRuntimeForTests)
	baseline, _ := accelerationPriceFixture(t)
	ta.SetAccelerationProperty(ta.AccelerationProperty, "auto")
	ta.SetAccelerationProviders([]ta.AccelerationProvider{ta.NewMonteCarloKernelSIMDProvider()})
	scope := ta.OpenAccelerationScope(baseline.Series(), 0, baseline.Series().Len()-1)
	actual, _ := accelerationPriceFixture(t)
	scope.Close()
	diagnostic, ok := ta.LastAccelerationDiagnostic()
	if !ok || diagnostic.Code != ta.AccelerationDiagnosticAccelerated || diagnostic.ProviderID != "montecarlo-simd" {
		t.Fatalf("SIMD 提供程序未被选中：%+v", diagnostic)
	}
	for i := range baseline.Series().Len() {
		assertSameForecast(t, i, baseline.Value(i), actual.Value(i))
	}
}

func TestMonteCarloKernelSIMDRejectsInvalidRequest(t *testing.T) {
	provider := ta.NewMonteCarloKernelSIMDProvider()
	_, request := monteCarloKernelSIMDTestRequest(t, ta.ElliottShockNormal, ta.ElliottVolatilityConstant, 3, 5, 4, 2, 7, 0)
	invalid := *request
	invalid.Params = append([]float64(nil), request.Params...)
	invalid.Params[ta.MonteCarloKernelParamShockModel] = 99
	if assessment := provider.Assess(invalid); assessment.Supported {
		t.Fatal("非法冲击模型应被 SIMD 评估拒绝")
	}
	if _, err := provider.Execute(invalid); err == nil {
		t.Fatal("非法冲击模型应被 SIMD 执行拒绝")
	}
	short := *request
	short.Inputs = append([][]float64(nil), request.Inputs[:ta.MonteCarloKernelInputReturns]...)
	if assessment := provider.Assess(short); assessment.Supported {
		t.Fatal("缺少历史窗口应被 SIMD 评估拒绝")
	}
}
