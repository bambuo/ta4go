package ta

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
)

// AccelerationOperation 是版本化的加速操作标识。
type AccelerationOperation uint8

const (
	AccelerationOperationMonteCarloShockPathsV1 AccelerationOperation = iota
)

func (o AccelerationOperation) Version() int {
	if o == AccelerationOperationMonteCarloShockPathsV1 {
		return 1
	}
	return 0
}

func (o AccelerationOperation) String() string {
	if o == AccelerationOperationMonteCarloShockPathsV1 {
		return "MONTE_CARLO_SHOCK_PATHS_V1"
	}
	return fmt.Sprintf("ACCELERATION_OPERATION_%d", o)
}

// AccelerationNumericEncoding 是原始内核缓冲区编码。
type AccelerationNumericEncoding uint8

const AccelerationNumericFloat64 AccelerationNumericEncoding = iota

func (e AccelerationNumericEncoding) String() string { return "FLOAT64" }

// AccelerationDeterminism 是提供程序必须满足的确定性合约。
type AccelerationDeterminism uint8

const (
	AccelerationDeterminismBitwiseIdentical AccelerationDeterminism = iota
	AccelerationDeterminismApproximate
)

func (d AccelerationDeterminism) String() string {
	if d == AccelerationDeterminismApproximate {
		return "APPROXIMATE"
	}
	return "BITWISE_IDENTICAL"
}

// AccelerationBackend 标识有效执行后端。
type AccelerationBackend uint8

const (
	AccelerationBackendCPU AccelerationBackend = iota
	AccelerationBackendMetal
	AccelerationBackendCUDA
	AccelerationBackendOpenCL
)

func (b AccelerationBackend) String() string {
	switch b {
	case AccelerationBackendCPU:
		return "CPU"
	case AccelerationBackendMetal:
		return "METAL"
	case AccelerationBackendCUDA:
		return "CUDA"
	case AccelerationBackendOpenCL:
		return "OPENCL"
	default:
		return fmt.Sprintf("BACKEND_%d", b)
	}
}

// AccelerationDiagnosticCode 是稳定诊断与回退代码。
type AccelerationDiagnosticCode uint8

const (
	AccelerationDiagnosticAccelerated AccelerationDiagnosticCode = iota
	AccelerationDiagnosticNoProvider
	AccelerationDiagnosticUnsupported
	AccelerationDiagnosticProviderUnavailable
	AccelerationDiagnosticCPUFaster
	AccelerationDiagnosticStaleSeries
	AccelerationDiagnosticProviderFailure
	AccelerationDiagnosticInvalidResult
	AccelerationDiagnosticNotQualified
)

func (c AccelerationDiagnosticCode) String() string {
	switch c {
	case AccelerationDiagnosticAccelerated:
		return "ACCELERATED"
	case AccelerationDiagnosticNoProvider:
		return "NO_PROVIDER"
	case AccelerationDiagnosticUnsupported:
		return "UNSUPPORTED"
	case AccelerationDiagnosticProviderUnavailable:
		return "PROVIDER_UNAVAILABLE"
	case AccelerationDiagnosticCPUFaster:
		return "CPU_FASTER"
	case AccelerationDiagnosticStaleSeries:
		return "STALE_SERIES"
	case AccelerationDiagnosticProviderFailure:
		return "PROVIDER_FAILURE"
	case AccelerationDiagnosticInvalidResult:
		return "INVALID_RESULT"
	case AccelerationDiagnosticNotQualified:
		return "NOT_QUALIFIED"
	default:
		return fmt.Sprintf("DIAGNOSTIC_%d", c)
	}
}

// AccelerationDiagnostic 是带类型的提供程序诊断。
type AccelerationDiagnostic struct {
	Code       AccelerationDiagnosticCode
	ProviderID string
	Detail     string
}

// AccelerationKernelRequest 是不可变、仅含原始数据的一批内核请求。
type AccelerationKernelRequest struct {
	Operation               AccelerationOperation
	FromInclusive           int
	ToInclusive             int
	OutputsPerIndex         int
	Numeric                 AccelerationNumericEncoding
	Determinism             AccelerationDeterminism
	Seed                    int64
	Tolerance               float64
	Params                  []float64
	Inputs                  [][]float64
	EstimatedScalarNanos    int64
	PeakDeviceBytesEstimate int64
}

// NewAccelerationKernelRequest 校验并防御性复制内核请求。
func NewAccelerationKernelRequest(operation AccelerationOperation, fromInclusive, toInclusive, outputsPerIndex int,
	numeric AccelerationNumericEncoding, determinism AccelerationDeterminism, seed int64, tolerance float64,
	params []float64, inputs [][]float64, estimatedScalarNanos, peakDeviceBytesEstimate int64) (*AccelerationKernelRequest, error) {
	if fromInclusive > toInclusive || outputsPerIndex < 1 {
		return nil, fmt.Errorf("请求范围 [%d, %d] 无效", fromInclusive, toInclusive)
	}
	if peakDeviceBytesEstimate < 0 {
		return nil, errors.New("peakDeviceBytesEstimate 必须大于等于零")
	}
	if determinism == AccelerationDeterminismApproximate {
		if !finite64(tolerance) || tolerance <= 0 {
			return nil, fmt.Errorf("APPROXIMATE 请求需要有限正容差，实际为 %v", tolerance)
		}
	} else if !math.IsNaN(tolerance) {
		return nil, fmt.Errorf("BITWISE_IDENTICAL 请求必须携带 NaN 容差，实际为 %v", tolerance)
	}
	if params == nil || inputs == nil {
		return nil, errors.New("params 与 inputs 不能为 nil")
	}
	copiedInputs := make([][]float64, len(inputs))
	for i, input := range inputs {
		if input == nil {
			return nil, errors.New("输入缓冲区不能为 nil")
		}
		copiedInputs[i] = slices.Clone(input)
	}
	return &AccelerationKernelRequest{
		Operation: operation, FromInclusive: fromInclusive, ToInclusive: toInclusive, OutputsPerIndex: outputsPerIndex,
		Numeric: numeric, Determinism: determinism, Seed: seed, Tolerance: tolerance, Params: slices.Clone(params),
		Inputs: copiedInputs, EstimatedScalarNanos: estimatedScalarNanos, PeakDeviceBytesEstimate: peakDeviceBytesEstimate,
	}, nil
}

// InputsCopy 返回输入缓冲区的独立副本。
func (r AccelerationKernelRequest) InputsCopy() [][]float64 {
	result := make([][]float64, len(r.Inputs))
	for i, input := range r.Inputs {
		result[i] = slices.Clone(input)
	}
	return result
}

// ParamsCopy 返回参数副本。
func (r AccelerationKernelRequest) ParamsCopy() []float64 { return slices.Clone(r.Params) }

// Size 返回批次中的决策指标数量。
func (r AccelerationKernelRequest) Size() int {
	difference := r.ToInclusive - r.FromInclusive
	if r.ToInclusive < r.FromInclusive || difference == math.MaxInt {
		panic("请求范围溢出")
	}
	return difference + 1
}

// ExpectedOutputLength 返回预期原始输出长度。
func (r AccelerationKernelRequest) ExpectedOutputLength() int {
	rows := r.Size()
	if r.OutputsPerIndex > 0 && rows > math.MaxInt/r.OutputsPerIndex {
		panic("请求输出长度溢出")
	}
	return rows * r.OutputsPerIndex
}

// Input 返回指定输入缓冲区位置的值。
func (r AccelerationKernelRequest) Input(buffer, position int) float64 {
	return r.Inputs[buffer][position]
}

// Param 返回指定操作参数。
func (r AccelerationKernelRequest) Param(index int) float64 { return r.Params[index] }

// AccelerationKernelResult 是提供程序返回的原始内核结果。
type AccelerationKernelResult struct {
	Outputs           []float64
	NativeInitialized bool
	ElapsedNanos      int64
}

// NewAccelerationKernelResult 校验并防御性复制结果。
func NewAccelerationKernelResult(outputs []float64, nativeInitialized bool, elapsedNanos int64) (*AccelerationKernelResult, error) {
	if outputs == nil {
		return nil, errors.New("outputs 不能为空")
	}
	if elapsedNanos < 0 {
		return nil, errors.New("elapsedNanos 必须大于等于零")
	}
	return &AccelerationKernelResult{Outputs: slices.Clone(outputs), NativeInitialized: nativeInitialized, ElapsedNanos: elapsedNanos}, nil
}

// OutputsCopy 返回原始输出副本。
func (r AccelerationKernelResult) OutputsCopy() []float64 { return slices.Clone(r.Outputs) }

// AccelerationAssessment 是提供程序对请求的无副作用评估。
type AccelerationAssessment struct {
	Supported           bool
	Backend             AccelerationBackend
	DeviceID            string
	PredictedTotalNanos int64
	PeakDeviceBytes     int64
	Deterministic       bool
	Diagnostic          AccelerationDiagnostic
}

// NewSupportedAccelerationAssessment 创建支持请求的评估。
func NewSupportedAccelerationAssessment(backend AccelerationBackend, deviceID string, predictedTotalNanos, peakDeviceBytes int64, deterministic bool) AccelerationAssessment {
	return AccelerationAssessment{Supported: true, Backend: backend, DeviceID: deviceID, PredictedTotalNanos: predictedTotalNanos,
		PeakDeviceBytes: peakDeviceBytes, Deterministic: deterministic,
		Diagnostic: AccelerationDiagnostic{Code: AccelerationDiagnosticAccelerated, ProviderID: "assessed", Detail: "supported"}}
}

// NewUnsupportedAccelerationAssessment 创建拒绝请求的评估。
func NewUnsupportedAccelerationAssessment(backend AccelerationBackend, deviceID string, code AccelerationDiagnosticCode, providerID, detail string) AccelerationAssessment {
	return AccelerationAssessment{Supported: false, Backend: backend, DeviceID: deviceID, PredictedTotalNanos: math.MaxInt64,
		PeakDeviceBytes: math.MaxInt64, Diagnostic: AccelerationDiagnostic{Code: code, ProviderID: providerID, Detail: detail}}
}

// AccelerationProvider 是仅处理原始内核请求的提供程序。
type AccelerationProvider interface {
	Assess(request AccelerationKernelRequest) AccelerationAssessment
	Execute(request AccelerationKernelRequest) (*AccelerationKernelResult, error)
}

// AccelerationProviderID 可由提供程序实现以返回稳定标识符。
type AccelerationProviderID interface {
	ProviderID() string
}

// AccelerationKernel 定义 CPU 标量通道与提供程序共享的原始计算合同。
type AccelerationKernel interface {
	Operation() AccelerationOperation
	Seed() int64
	Params() []float64
	InputsPerRow() int
	WindowLength() int
	OutputsPerRow() int
	DeviceBytesPerRow() int64
	ScalarNanosPerRow() int64
	Run(request AccelerationKernelRequest, row int, outputs []float64)
}

// AccelerationKernelIndicator 是可被运行时批处理的指标合同。
type AccelerationKernelIndicator interface {
	Kernel() AccelerationKernel
	Series() *Series
	ApproximateTolerance() float64
	Snapshot(index int, rowInputs []float64) bool
	WindowValue(barIndex int) float64
	Decode(index int, outputs []float64) any
	Unavailable(index int) any
}

func accelerationProviderID(provider AccelerationProvider) string {
	if named, ok := provider.(AccelerationProviderID); ok {
		return named.ProviderID()
	}
	if provider == nil {
		return "<nil>"
	}
	typeName := reflect.TypeOf(provider).String()
	if after, ok := strings.CutPrefix(typeName, "*"); ok {
		return after
	}
	return typeName
}
