package ta_test

import (
	"errors"
	"math"
	"sync/atomic"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

type accelerationTestProvider struct {
	id            string
	backend       ta.AccelerationBackend
	device        string
	predicted     int64
	deterministic bool
	assess        func(ta.AccelerationKernelRequest) ta.AccelerationAssessment
	execute       func(ta.AccelerationKernelRequest) (*ta.AccelerationKernelResult, error)
	assessCalls   atomic.Int32
	executeCalls  atomic.Int32
}

func (p *accelerationTestProvider) ProviderID() string { return p.id }
func (p *accelerationTestProvider) Assess(request ta.AccelerationKernelRequest) ta.AccelerationAssessment {
	p.assessCalls.Add(1)
	if p.assess != nil {
		return p.assess(request)
	}
	return ta.NewSupportedAccelerationAssessment(p.backend, p.device, p.predicted, 0, p.deterministic)
}
func (p *accelerationTestProvider) Execute(request ta.AccelerationKernelRequest) (*ta.AccelerationKernelResult, error) {
	p.executeCalls.Add(1)
	if p.execute != nil {
		return p.execute(request)
	}
	return accelerationCPUResult(request)
}

func accelerationCPUResult(request ta.AccelerationKernelRequest) (*ta.AccelerationKernelResult, error) {
	settings, err := ta.NewMonteCarloSettings(int(request.Param(ta.MonteCarloKernelParamHorizon)),
		int(request.Param(ta.MonteCarloKernelParamIterations)), int(request.Param(ta.MonteCarloKernelParamLookback)),
		request.Seed, []float64{.5})
	if err != nil {
		return nil, err
	}
	kernel, err := ta.NewMonteCarloKernel(settings, ta.ElliottShockModel(request.Param(ta.MonteCarloKernelParamShockModel)),
		ta.ElliottVolatilityUpdateMode(request.Param(ta.MonteCarloKernelParamVolatilityMode)), request.Param(ta.MonteCarloKernelParamDecay))
	if err != nil {
		return nil, err
	}
	outputs := make([]float64, request.ExpectedOutputLength())
	for row := range request.Size() {
		kernel.Run(request, row, outputs[row*request.OutputsPerIndex:(row+1)*request.OutputsPerIndex])
	}
	return ta.NewAccelerationKernelResult(outputs, false, 1)
}

func accelerationPriceFixture(t *testing.T) (*ta.MonteCarloPriceForecastIndicator, *ta.EWMAReturnForecastStateIndicator) {
	t.Helper()
	series := forecastRoughSeries(t, true)
	returns := series.Close().LogReturn(1)
	state := ta.NewEWMAReturnForecastStateIndicatorWith(returns, 10, .9, ta.EWMADriftZero)
	builder, err := ta.NewMonteCarloPriceForecastBuilder(series.Close(), state)
	if err != nil {
		t.Fatal("构造加速价格构建器失败", err)
	}
	indicator, err := builder.Horizon(3).IterationCount(15).LookbackBarCount(10).Seed(99).Quantiles(.05, .5, .95).Build()
	if err != nil {
		t.Fatal("构造加速价格指标失败", err)
	}
	return indicator, state
}

func assertSameForecast(t *testing.T, index int, expected, actual ta.Forecast) {
	t.Helper()
	if expected.Stable != actual.Stable || expected.DecisionIndex != actual.DecisionIndex || expected.Horizon != actual.Horizon || expected.SampleCount != actual.SampleCount || !expected.Support().Equal(actual.Support()) {
		t.Fatalf("索引 %d 预测元数据不同：%+v / %+v", index, expected, actual)
	}
	sameNum := func(left, right num.Num) bool { return left.Equal(right) || left.IsNaN() && right.IsNaN() }
	if !sameNum(expected.Mean, actual.Mean) || !sameNum(expected.Median, actual.Median) || !sameNum(expected.StandardDeviation, actual.StandardDeviation) {
		t.Fatalf("索引 %d 预测矩不同", index)
	}
	for probability, value := range expected.Quantiles() {
		if !sameNum(value, actual.Quantile(probability)) {
			t.Fatalf("索引 %d 分位 %v 不同", index, probability)
		}
	}
}

func TestAccelerationRuntimeBehavior(t *testing.T) {
	ta.ResetAccelerationRuntimeForTests()
	t.Cleanup(ta.ResetAccelerationRuntimeForTests)
	baseline, _ := accelerationPriceFixture(t)

	t.Run("默认关闭不接触提供程序", func(t *testing.T) {
		ta.ResetAccelerationRuntimeForTests()
		provider := &accelerationTestProvider{id: "p", backend: ta.AccelerationBackendCPU, device: "d", predicted: 1, deterministic: true}
		ta.SetAccelerationProviders([]ta.AccelerationProvider{provider})
		scope := ta.OpenAccelerationScope(baseline.Series(), 0, baseline.Series().Len()-1)
		actual, _ := accelerationPriceFixture(t)
		scope.Close()
		if provider.assessCalls.Load() != 0 || provider.executeCalls.Load() != 0 {
			t.Fatal("关闭模式不得调用提供程序")
		}
		if _, ok := ta.LastAccelerationDiagnostic(); ok {
			t.Fatal("关闭模式不应产生加速诊断")
		}
		for i := range baseline.Series().Len() {
			assertSameForecast(t, i, baseline.Value(i), actual.Value(i))
		}
	})

	t.Run("自动模式批量加速并逐位一致", func(t *testing.T) {
		ta.ResetAccelerationRuntimeForTests()
		provider := &accelerationTestProvider{id: "cpu-provider", backend: ta.AccelerationBackendCPU, device: "device-a", predicted: 1, deterministic: true}
		ta.SetAccelerationProperty(ta.AccelerationProperty, "auto")
		ta.SetAccelerationProviders([]ta.AccelerationProvider{provider})
		scope := ta.OpenAccelerationScope(baseline.Series(), 0, baseline.Series().Len()-1)
		actual, _ := accelerationPriceFixture(t)
		scope.Close()
		diagnostic, ok := ta.LastAccelerationDiagnostic()
		if !ok || diagnostic.Code != ta.AccelerationDiagnosticAccelerated || diagnostic.ProviderID != "cpu-provider" {
			t.Fatalf("诊断不符：%+v", diagnostic)
		}
		if provider.assessCalls.Load() != 1 || provider.executeCalls.Load() != 1 {
			t.Fatalf("应单次评估并单次批量执行，实际 %d/%d", provider.assessCalls.Load(), provider.executeCalls.Load())
		}
		for i := range baseline.Series().Len() {
			assertSameForecast(t, i, baseline.Value(i), actual.Value(i))
		}
	})

	t.Run("失败与非法结果隔离后回退健康兄弟", func(t *testing.T) {
		for _, mode := range []string{"error", "nan"} {
			t.Run(mode, func(t *testing.T) {
				ta.ResetAccelerationRuntimeForTests()
				faulty := &accelerationTestProvider{id: "faulty", backend: ta.AccelerationBackendMetal, device: "gpu", predicted: 1, deterministic: true}
				if mode == "error" {
					faulty.execute = func(ta.AccelerationKernelRequest) (*ta.AccelerationKernelResult, error) {
						return nil, errors.New("故障提供程序")
					}
				} else {
					faulty.execute = func(request ta.AccelerationKernelRequest) (*ta.AccelerationKernelResult, error) {
						outputs := make([]float64, request.ExpectedOutputLength())
						for i := range outputs {
							outputs[i] = math.NaN()
						}
						return ta.NewAccelerationKernelResult(outputs, false, 1)
					}
				}
				healthy := &accelerationTestProvider{id: "healthy", backend: ta.AccelerationBackendCPU, device: "cpu", predicted: 2, deterministic: true}
				ta.SetAccelerationProperty(ta.AccelerationProperty, "true")
				ta.SetAccelerationProviders([]ta.AccelerationProvider{faulty, healthy})
				scope := ta.OpenAccelerationScope(baseline.Series(), 0, baseline.Series().Len()-1)
				actual, _ := accelerationPriceFixture(t)
				scope.Close()
				diagnostic, _ := ta.LastAccelerationDiagnostic()
				if diagnostic.Code != ta.AccelerationDiagnosticAccelerated || diagnostic.ProviderID != "healthy" || faulty.executeCalls.Load() != 1 {
					t.Fatalf("隔离回退不符：%+v，故障调用 %d", diagnostic, faulty.executeCalls.Load())
				}
				for i := range baseline.Series().Len() {
					assertSameForecast(t, i, baseline.Value(i), actual.Value(i))
				}
			})
		}
	})

	t.Run("成本资格与预算门控", func(t *testing.T) {
		cases := []struct {
			name  string
			setup func(*accelerationTestProvider)
			want  ta.AccelerationDiagnosticCode
		}{
			{"CPU更快", func(p *accelerationTestProvider) {
				p.assess = func(r ta.AccelerationKernelRequest) ta.AccelerationAssessment {
					return ta.NewSupportedAccelerationAssessment(ta.AccelerationBackendMetal, "gpu", r.EstimatedScalarNanos, 0, true)
				}
			}, ta.AccelerationDiagnosticCPUFaster},
			{"未测量", func(p *accelerationTestProvider) { p.predicted = math.MaxInt64 }, ta.AccelerationDiagnosticNotQualified},
			{"非确定性", func(p *accelerationTestProvider) { p.deterministic = false }, ta.AccelerationDiagnosticUnsupported},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				ta.ResetAccelerationRuntimeForTests()
				provider := &accelerationTestProvider{id: "p", backend: ta.AccelerationBackendMetal, device: "gpu", predicted: 1, deterministic: true}
				tc.setup(provider)
				ta.SetAccelerationProperty(ta.AccelerationProperty, "auto")
				ta.SetAccelerationProviders([]ta.AccelerationProvider{provider})
				scope := ta.OpenAccelerationScope(baseline.Series(), 0, baseline.Series().Len()-1)
				actual, _ := accelerationPriceFixture(t)
				scope.Close()
				diagnostic, _ := ta.LastAccelerationDiagnostic()
				if diagnostic.Code != tc.want || provider.executeCalls.Load() != 0 {
					t.Fatalf("诊断或执行次数不符：%+v，执行 %d", diagnostic, provider.executeCalls.Load())
				}
				assertSameForecast(t, baseline.Series().Len()-1, baseline.Value(baseline.Series().Len()-1), actual.Value(baseline.Series().Len()-1))
			})
		}
		t.Run("设备预算", func(t *testing.T) {
			ta.ResetAccelerationRuntimeForTests()
			provider := &accelerationTestProvider{id: "p", backend: ta.AccelerationBackendMetal, device: "gpu", predicted: 1, deterministic: true}
			ta.SetAccelerationProperty(ta.AccelerationProperty, "auto")
			ta.SetAccelerationProperty(ta.AccelerationMaxDeviceBytesProperty, "1")
			ta.SetAccelerationProviders([]ta.AccelerationProvider{provider})
			scope := ta.OpenAccelerationScope(baseline.Series(), 0, baseline.Series().Len()-1)
			_, _ = accelerationPriceFixture(t)
			scope.Close()
			diagnostic, _ := ta.LastAccelerationDiagnostic()
			if diagnostic.Code != ta.AccelerationDiagnosticUnsupported || provider.assessCalls.Load() != 0 {
				t.Fatalf("预算门控不符：%+v", diagnostic)
			}
		})
	})

	t.Run("确定性相同时的稳定仲裁", func(t *testing.T) {
		ta.ResetAccelerationRuntimeForTests()
		metal := &accelerationTestProvider{id: "z-provider", backend: ta.AccelerationBackendMetal, device: "a", predicted: 1, deterministic: true}
		cpu := &accelerationTestProvider{id: "a-provider", backend: ta.AccelerationBackendCPU, device: "z", predicted: 1, deterministic: true}
		ta.SetAccelerationProperty(ta.AccelerationProperty, "auto")
		ta.SetAccelerationProviders([]ta.AccelerationProvider{metal, cpu})
		scope := ta.OpenAccelerationScope(baseline.Series(), 0, baseline.Series().Len()-1)
		_, _ = accelerationPriceFixture(t)
		scope.Close()
		diagnostic, _ := ta.LastAccelerationDiagnostic()
		if diagnostic.ProviderID != "a-provider" || metal.executeCalls.Load() != 0 {
			t.Fatalf("稳定仲裁不符：%+v", diagnostic)
		}
	})

	t.Run("近似容差合约", func(t *testing.T) {
		ta.ResetAccelerationRuntimeForTests()
		var observed ta.AccelerationKernelRequest
		provider := &accelerationTestProvider{id: "p", backend: ta.AccelerationBackendMetal, device: "gpu", predicted: 1, deterministic: true}
		provider.assess = func(request ta.AccelerationKernelRequest) ta.AccelerationAssessment {
			observed = request
			return ta.NewSupportedAccelerationAssessment(ta.AccelerationBackendMetal, "gpu", 1, 0, request.Determinism == ta.AccelerationDeterminismApproximate || math.IsNaN(request.Tolerance))
		}
		ta.SetAccelerationProperty(ta.AccelerationProperty, "auto")
		ta.SetAccelerationProperty(ta.AccelerationApproximateToleranceProperty, "0.0001")
		ta.SetAccelerationProviders([]ta.AccelerationProvider{provider})
		scope := ta.OpenAccelerationScope(baseline.Series(), 0, baseline.Series().Len()-1)
		_, _ = accelerationPriceFixture(t)
		scope.Close()
		if observed.Determinism != ta.AccelerationDeterminismApproximate || observed.Tolerance != .0001 {
			t.Fatalf("确定性合约不符：%+v %v", observed.Determinism, observed.Tolerance)
		}
	})

	t.Run("设备预算分段批次", func(t *testing.T) {
		ta.ResetAccelerationRuntimeForTests()
		var sizes []int
		provider := &accelerationTestProvider{id: "p", backend: ta.AccelerationBackendCPU, device: "d", predicted: 1, deterministic: true}
		provider.execute = func(request ta.AccelerationKernelRequest) (*ta.AccelerationKernelResult, error) {
			sizes = append(sizes, request.Size())
			return accelerationCPUResult(request)
		}
		ta.SetAccelerationProperty(ta.AccelerationProperty, "auto")
		// 每行 520 字节，窗口前缀 9*8=72 字节，预算允许 10 行。
		ta.SetAccelerationProperty(ta.AccelerationMaxDeviceBytesProperty, "5272")
		ta.SetAccelerationProviders([]ta.AccelerationProvider{provider})
		scope := ta.OpenAccelerationScope(baseline.Series(), 0, baseline.Series().Len()-1)
		actual, _ := accelerationPriceFixture(t)
		scope.Close()
		if len(sizes) != 17 {
			t.Fatalf("预算应切分为 17 批，实际 %v", sizes)
		}
		for _, size := range sizes {
			if size != 10 {
				t.Fatalf("批次大小不是 10：%v", sizes)
			}
		}
		for i := range baseline.Series().Len() {
			assertSameForecast(t, i, baseline.Value(i), actual.Value(i))
		}
	})

	t.Run("嵌套关闭与配置校验", func(t *testing.T) {
		ta.ResetAccelerationRuntimeForTests()
		provider := &accelerationTestProvider{id: "p", backend: ta.AccelerationBackendCPU, device: "d", predicted: 1, deterministic: true}
		ta.SetAccelerationProperty(ta.AccelerationProperty, "auto")
		ta.SetAccelerationProviders([]ta.AccelerationProvider{provider})
		outer := ta.OpenAccelerationScope(baseline.Series(), 0, baseline.Series().Len()-1)
		ta.SetAccelerationProperty(ta.AccelerationProperty, "off")
		inner := ta.OpenAccelerationScope(baseline.Series(), 0, baseline.Series().Len()-1)
		_, _ = accelerationPriceFixture(t)
		inner.Close()
		if provider.executeCalls.Load() != 0 {
			t.Fatal("嵌套关闭范围仍在执行提供程序")
		}
		ta.SetAccelerationProperty(ta.AccelerationProperty, "auto")
		actual, _ := accelerationPriceFixture(t)
		outer.Close()
		if provider.executeCalls.Load() == 0 {
			t.Fatal("关闭内层后未恢复外层自动范围")
		}
		for i := range baseline.Series().Len() {
			assertSameForecast(t, i, baseline.Value(i), actual.Value(i))
		}
		ta.SetAccelerationProperty(ta.AccelerationProperty, "removed")
		defer func() {
			if recover() == nil {
				t.Fatal("未知加速模式未被拒绝")
			}
		}()
		ta.OpenAccelerationScope(baseline.Series(), 0, 1)
	})

	t.Run("请求校验", func(t *testing.T) {
		if _, err := ta.NewAccelerationKernelRequest(ta.AccelerationOperationMonteCarloShockPathsV1, 0, 0, 1, ta.AccelerationNumericFloat64, ta.AccelerationDeterminismBitwiseIdentical, 1, .1, []float64{}, [][]float64{}, 0, 0); err == nil {
			t.Fatal("位相同合约接受了非 NaN 容差")
		}
		if _, err := ta.NewAccelerationKernelRequest(ta.AccelerationOperationMonteCarloShockPathsV1, 0, 0, 1, ta.AccelerationNumericFloat64, ta.AccelerationDeterminismApproximate, 1, math.NaN(), []float64{}, [][]float64{}, 0, 0); err == nil {
			t.Fatal("近似合约接受了 NaN 容差")
		}
		if _, err := ta.NewAccelerationKernelRequest(ta.AccelerationOperationMonteCarloShockPathsV1, 0, 0, 1, ta.AccelerationNumericFloat64, ta.AccelerationDeterminismBitwiseIdentical, 1, math.NaN(), []float64{}, [][]float64{}, 0, -1); err == nil {
			t.Fatal("负设备内存估计未被拒绝")
		}
	})
}
