package ta

import (
	"fmt"
	"math"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	AccelerationProperty                     = "ta4j.acceleration.enabled"
	AccelerationMaxDeviceBytesProperty       = "ta4j.acceleration.maxDeviceBytes"
	AccelerationApproximateToleranceProperty = "ta4j.acceleration.approximateTolerance"
	accelerationDefaultMaxDeviceBytes        = int64(1) << 30
	accelerationMinimumPredictedSpeedup      = 1.5
	accelerationMaxHostBytes                 = int64(512) << 20
)

type accelerationConfiguration struct {
	mu           sync.RWMutex
	properties   map[string]string
	providers    []AccelerationProvider
	providersSet bool
}

var accelerationConfig = accelerationConfiguration{properties: map[string]string{}}

var accelerationExecution struct {
	mu         sync.Mutex
	current    *accelerationContext
	lastClosed *AccelerationDiagnostic
}

// SetAccelerationProperty 按属性名设置运行时配置。
func SetAccelerationProperty(name, value string) {
	accelerationConfig.mu.Lock()
	defer accelerationConfig.mu.Unlock()
	if value == "" {
		delete(accelerationConfig.properties, name)
	} else {
		accelerationConfig.properties[name] = value
	}
}

// ClearAccelerationProperties 清空进程内配置覆盖。
func ClearAccelerationProperties() {
	accelerationConfig.mu.Lock()
	accelerationConfig.properties = map[string]string{}
	accelerationConfig.mu.Unlock()
}

func accelerationProperty(name string) (string, bool) {
	accelerationConfig.mu.RLock()
	value, ok := accelerationConfig.properties[name]
	accelerationConfig.mu.RUnlock()
	if ok {
		return value, true
	}
	return os.LookupEnv(name)
}

// SetAccelerationProviders 设置当前进程可发现的加速提供程序。
func SetAccelerationProviders(providers []AccelerationProvider) {
	accelerationConfig.mu.Lock()
	accelerationConfig.providers = slices.Clone(providers)
	accelerationConfig.providersSet = true
	accelerationConfig.mu.Unlock()
}

// ResetAccelerationRuntimeForTests 清理提供程序、配置覆盖、当前作用域与最近诊断。
func ResetAccelerationRuntimeForTests() {
	accelerationConfig.mu.Lock()
	accelerationConfig.properties = map[string]string{}
	accelerationConfig.providers = nil
	accelerationConfig.providersSet = false
	accelerationConfig.mu.Unlock()
	accelerationExecution.mu.Lock()
	accelerationExecution.current = nil
	accelerationExecution.lastClosed = nil
	accelerationExecution.mu.Unlock()
}

func accelerationEnabled() bool {
	configured, ok := accelerationProperty(AccelerationProperty)
	if !ok || strings.TrimSpace(configured) == "" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(configured)) {
	case "off", "false":
		return false
	case "auto", "true":
		return true
	default:
		panic(fmt.Sprintf("%s 必须为 auto、true、off 或 false，实际为 %q", AccelerationProperty, configured))
	}
}

func accelerationMaxDeviceBytes() int64 {
	configured, ok := accelerationProperty(AccelerationMaxDeviceBytesProperty)
	if !ok || strings.TrimSpace(configured) == "" {
		return accelerationDefaultMaxDeviceBytes
	}
	parsed, err := strconv.ParseInt(strings.TrimSpace(configured), 10, 64)
	if err != nil || parsed <= 0 {
		return accelerationDefaultMaxDeviceBytes
	}
	return parsed
}

// AccelerationApproximateTolerance 返回当前要求的有限正近似容差；精确执行时为 NaN。
func AccelerationApproximateTolerance() float64 {
	configured, ok := accelerationProperty(AccelerationApproximateToleranceProperty)
	if !ok || strings.TrimSpace(configured) == "" {
		return math.NaN()
	}
	tolerance, err := strconv.ParseFloat(strings.TrimSpace(configured), 64)
	if err != nil || math.IsNaN(tolerance) || !finite64(tolerance) || tolerance <= 0 {
		return math.NaN()
	}
	return tolerance
}

func accelerationProviders() []AccelerationProvider {
	accelerationConfig.mu.RLock()
	defer accelerationConfig.mu.RUnlock()
	return slices.Clone(accelerationConfig.providers)
}

// AccelerationScope 是绑定当前计算上下文的可关闭加速范围。
type AccelerationScope struct {
	context  *accelerationContext
	previous *accelerationContext
	closed   bool
}

// OpenAccelerationScope 打开一个覆盖 [from, to] 的加速范围。
func OpenAccelerationScope(series *Series, from, to int) *AccelerationScope {
	if series == nil {
		panic("series 不能为空")
	}
	enabled := accelerationEnabled()
	accelerationExecution.mu.Lock()
	previous := accelerationExecution.current
	if !enabled {
		accelerationExecution.current = nil
		accelerationExecution.mu.Unlock()
		return &AccelerationScope{previous: previous}
	}
	context := &accelerationContext{
		fromInclusive: from, toInclusive: to, previous: previous, memoryLimitBytes: accelerationMaxDeviceBytes(),
		startedNanos: time.Now().UnixNano(), batches: map[AccelerationKernelIndicator]*accelerationCachedBatch{},
		scalarFallback: map[AccelerationKernelIndicator]bool{}, quarantine: map[string]string{},
		effectiveBackend: AccelerationBackendCPU, providerInUse: "none",
		diagnostic: AccelerationDiagnostic{Code: AccelerationDiagnosticUnsupported, ProviderID: "none", Detail: "no eligible acceleration request"},
	}
	accelerationExecution.current = context
	accelerationExecution.mu.Unlock()
	return &AccelerationScope{context: context, previous: previous}
}

// Close 恢复外层作用域并保留最近关闭范围的诊断。
func (s *AccelerationScope) Close() {
	if s == nil || s.closed {
		return
	}
	s.closed = true
	accelerationExecution.mu.Lock()
	defer accelerationExecution.mu.Unlock()
	if accelerationExecution.current != s.context && s.context != nil {
		return
	}
	accelerationExecution.current = s.previous
	if s.context != nil {
		diagnostic := s.context.diagnostic
		accelerationExecution.lastClosed = &diagnostic
	}
}

// LastAccelerationDiagnostic 返回当前范围或最近关闭范围的诊断。
func LastAccelerationDiagnostic() (AccelerationDiagnostic, bool) {
	accelerationExecution.mu.Lock()
	defer accelerationExecution.mu.Unlock()
	if accelerationExecution.current != nil {
		return accelerationExecution.current.diagnostic, true
	}
	if accelerationExecution.lastClosed != nil {
		return *accelerationExecution.lastClosed, true
	}
	return AccelerationDiagnostic{}, false
}

func accelerationBatchValue(indicator AccelerationKernelIndicator, index int) (any, bool) {
	accelerationExecution.mu.Lock()
	context := accelerationExecution.current
	accelerationExecution.mu.Unlock()
	if context == nil || context.suspended {
		return nil, false
	}
	return context.value(indicator, index)
}

func accelerationSatMul(left, right int64) int64 {
	if left == 0 || right == 0 {
		return 0
	}
	if left > 0 && right > 0 && left > math.MaxInt64/right {
		return math.MaxInt64
	}
	if left < 0 && right > 0 && left < math.MinInt64/right {
		return math.MaxInt64
	}
	if left > 0 && right < 0 && right < math.MinInt64/left {
		return math.MaxInt64
	}
	product := left * right
	if product < 0 {
		return math.MaxInt64
	}
	return product
}

func accelerationSatAdd(left, right int64) int64 {
	if left < 0 || right < 0 {
		return math.MaxInt64
	}
	if left > math.MaxInt64-right {
		return math.MaxInt64
	}
	return left + right
}

func accelerationFixedDeviceBytes(kernel AccelerationKernel) int64 {
	prefix := kernel.WindowLength() - 1
	if prefix <= 0 {
		return 0
	}
	return accelerationSatMul(int64(prefix), 8)
}

func newAccelerationRequest(kernel AccelerationKernel, fromInclusive, rows int, rowColumns [][]float64, window []float64, tolerance float64) *AccelerationKernelRequest {
	inputs := make([][]float64, len(rowColumns))
	for i, column := range rowColumns {
		inputs[i] = slices.Clone(column)
	}
	if kernel.WindowLength() > 0 {
		inputs = append(inputs, slices.Clone(window))
	}
	scalarPerRow := kernel.ScalarNanosPerRow()
	scalarNanos := int64(0)
	if scalarPerRow > 0 {
		scalarNanos = accelerationSatMul(scalarPerRow, int64(rows))
	}
	peak := accelerationSatAdd(accelerationFixedDeviceBytes(kernel), accelerationSatMul(kernel.DeviceBytesPerRow(), int64(rows)))
	determinism := AccelerationDeterminismBitwiseIdentical
	if !math.IsNaN(tolerance) {
		determinism = AccelerationDeterminismApproximate
	}
	request, err := NewAccelerationKernelRequest(kernel.Operation(), fromInclusive, fromInclusive+rows-1, kernel.OutputsPerRow(),
		AccelerationNumericFloat64, determinism, kernel.Seed(), tolerance, kernel.Params(), inputs, scalarNanos, peak)
	if err != nil {
		panic(err)
	}
	return request
}

type accelerationSeriesState struct {
	series *Series
	end    int
}

type accelerationCachedBatch struct {
	fromInclusive, toInclusive int
	values                     []any
	snapshot                   accelerationSeriesState
}

func (b *accelerationCachedBatch) value(index int) (any, bool) {
	offset := index - b.fromInclusive
	if offset < 0 || offset >= len(b.values) {
		return nil, false
	}
	return b.values[offset], true
}

type accelerationRankedProvider struct {
	provider   AccelerationProvider
	providerID string
	assessment AccelerationAssessment
}

type accelerationEvaluation struct {
	batch     *accelerationCachedBatch
	permanent bool
}

type accelerationContext struct {
	fromInclusive, toInclusive int
	previous                   *accelerationContext
	memoryLimitBytes           int64
	startedNanos               int64
	batches                    map[AccelerationKernelIndicator]*accelerationCachedBatch
	scalarFallback             map[AccelerationKernelIndicator]bool
	quarantine                 map[string]string
	suspended                  bool
	requested                  bool
	effectiveBackend           AccelerationBackend
	providerInUse              string
	nativeInitialized          bool
	providerElapsedNanos       int64
	diagnostic                 AccelerationDiagnostic
}

func (c *accelerationContext) seriesState(indicator AccelerationKernelIndicator) accelerationSeriesState {
	series := indicator.Series()
	end := -1
	if series != nil {
		end = series.Len() - 1
	}
	return accelerationSeriesState{series: series, end: end}
}

func (c *accelerationContext) value(indicator AccelerationKernelIndicator, index int) (any, bool) {
	if indicator == nil || index < c.fromInclusive || index > c.toInclusive || c.scalarFallback[indicator] {
		return nil, false
	}
	currentState := c.seriesState(indicator)
	cached := c.batches[indicator]
	if cached != nil && (cached.snapshot != currentState || index > cached.toInclusive) {
		delete(c.batches, indicator)
		cached = nil
	}
	if cached == nil {
		evaluation := c.evaluate(indicator, index)
		if evaluation.batch == nil {
			if evaluation.permanent {
				c.scalarFallback[indicator] = true
			}
			return nil, false
		}
		c.batches[indicator] = evaluation.batch
		cached = evaluation.batch
	}
	return cached.value(index)
}

func (c *accelerationContext) evaluate(indicator AccelerationKernelIndicator, index int) accelerationEvaluation {
	c.requested = true
	request, ineligibleReason, ok := c.planSafely(indicator, index)
	if ineligibleReason != "" {
		c.diagnostic = AccelerationDiagnostic{Code: AccelerationDiagnosticUnsupported, ProviderID: "none", Detail: ineligibleReason}
		return accelerationEvaluation{permanent: true}
	}
	if !ok {
		return accelerationEvaluation{}
	}
	if request.PeakDeviceBytesEstimate > c.memoryLimitBytes {
		c.diagnostic = AccelerationDiagnostic{Code: AccelerationDiagnosticUnsupported, ProviderID: "none",
			Detail: fmt.Sprintf("peak device estimate %d exceeds budget %d", request.PeakDeviceBytesEstimate, c.memoryLimitBytes)}
		return accelerationEvaluation{permanent: true}
	}
	providers := accelerationProviders()
	if len(providers) == 0 {
		c.diagnostic = AccelerationDiagnostic{Code: AccelerationDiagnosticNoProvider, ProviderID: "none", Detail: "no acceleration provider was discovered"}
		return accelerationEvaluation{permanent: true}
	}
	candidates := c.assess(*request, providers)
	if len(candidates) == 0 {
		return accelerationEvaluation{permanent: true}
	}
	quarantinedSkipped := 0
	for _, candidate := range candidates {
		key := accelerationQuarantineKey(candidate, *request)
		if _, blocked := c.quarantine[key]; blocked {
			quarantinedSkipped++
			continue
		}
		var result *AccelerationKernelResult
		var failure error
		c.suspended = true
		started := time.Now()
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					failure = fmt.Errorf("panic: %v", recovered)
				}
			}()
			result, failure = candidate.provider.Execute(*request)
		}()
		c.providerElapsedNanos += time.Since(started).Nanoseconds()
		c.suspended = false
		if failure != nil {
			c.quarantine[key] = accelerationFailureMessage(failure)
			c.diagnostic = AccelerationDiagnostic{Code: AccelerationDiagnosticProviderFailure, ProviderID: candidate.providerID, Detail: accelerationFailureMessage(failure)}
			continue
		}
		if result == nil {
			c.quarantine[key] = "acceleration provider returned null"
			c.diagnostic = AccelerationDiagnostic{Code: AccelerationDiagnosticProviderFailure, ProviderID: candidate.providerID, Detail: "acceleration provider returned null"}
			continue
		}
		c.nativeInitialized = c.nativeInitialized || result.NativeInitialized
		rawOutputs := result.Outputs
		if len(rawOutputs) != request.ExpectedOutputLength() || !accelerationAllFinite(rawOutputs) {
			c.quarantine[key] = "malformed raw output"
			c.diagnostic = AccelerationDiagnostic{Code: AccelerationDiagnosticInvalidResult, ProviderID: candidate.providerID,
				Detail: fmt.Sprintf("provider output was malformed or non-finite for [%d, %d]", request.FromInclusive, request.ToInclusive)}
			continue
		}
		decoded, decodeErr := accelerationDecodeAll(*request, rawOutputs, indicator)
		if decodeErr != nil {
			message := accelerationFailureMessage(decodeErr)
			c.quarantine[key] = message
			c.diagnostic = AccelerationDiagnostic{Code: AccelerationDiagnosticInvalidResult, ProviderID: candidate.providerID, Detail: message}
			continue
		}
		c.effectiveBackend = candidate.assessment.Backend
		c.providerInUse = candidate.providerID
		c.diagnostic = AccelerationDiagnostic{Code: AccelerationDiagnosticAccelerated, ProviderID: c.providerInUse,
			Detail: strings.ToLower(candidate.assessment.Backend.String()) + "/" + candidate.assessment.DeviceID + " executed " + request.Operation.String()}
		return accelerationEvaluation{batch: &accelerationCachedBatch{request.FromInclusive, request.ToInclusive, decoded, c.seriesState(indicator)}}
	}
	if quarantinedSkipped == len(candidates) {
		c.diagnostic = AccelerationDiagnostic{Code: AccelerationDiagnosticProviderFailure, ProviderID: "none", Detail: "every eligible provider is quarantined in this scope"}
	}
	return accelerationEvaluation{permanent: true}
}

func (c *accelerationContext) plan(indicator AccelerationKernelIndicator, index int) (*AccelerationKernelRequest, string, bool) {
	kernel := indicator.Kernel()
	windowLength, inputsPerRow, outputsPerRow := kernel.WindowLength(), kernel.InputsPerRow(), kernel.OutputsPerRow()
	deviceBytesPerRow := kernel.DeviceBytesPerRow()
	if windowLength < 0 || inputsPerRow < 0 || outputsPerRow < 1 || deviceBytesPerRow < 0 {
		return nil, "kernel declares an invalid row shape", false
	}
	series := indicator.Series()
	if series == nil || series.Len() == 0 {
		return nil, "", false
	}
	windowStart := int64(index) - int64(windowLength) + 1
	if index < 0 || windowStart < 0 {
		return nil, "", false
	}
	prefixLength := max(0, windowLength-1)
	rowHostBytes := accelerationSatAdd(
		accelerationSatMul(int64(inputsPerRow+boolInt(windowLength > 0)), 8*3),
		accelerationSatMul(int64(outputsPerRow), 8*4))
	fixedHostBytes := accelerationSatMul(int64(prefixLength), 8*3)
	hostRows := int64(math.MaxInt64)
	if rowHostBytes > 0 {
		available := accelerationMaxHostBytes - fixedHostBytes
		if available < rowHostBytes {
			hostRows = 0
		} else {
			hostRows = available / rowHostBytes
		}
	}
	deviceRows := int64(math.MaxInt64)
	if deviceBytesPerRow != 0 {
		available := c.memoryLimitBytes - accelerationFixedDeviceBytes(kernel)
		if available < deviceBytesPerRow {
			deviceRows = 0
		} else {
			deviceRows = available / deviceBytesPerRow
		}
	}
	arrayRows := min(int64(math.MaxInt32-prefixLength), int64(math.MaxInt32/outputsPerRow))
	fittingRows := min(hostRows, min(deviceRows, arrayRows))
	if fittingRows < 1 {
		return nil, fmt.Sprintf("a single %s row exceeds the host, device (%d bytes) or array budget", kernel.Operation(), c.memoryLimitBytes), false
	}
	maxRows := int(min(fittingRows, int64(min(c.toInclusive, series.Len()-1)-index+1)))
	if maxRows < 1 {
		return nil, "", false
	}
	rowInputs := make([]float64, inputsPerRow)
	if !indicator.Snapshot(index, rowInputs) {
		return nil, "", false
	}
	window := make([]float64, prefixLength+min(maxRows, 1024))
	for offset := range prefixLength {
		value := indicator.WindowValue(int(windowStart) + offset)
		if math.IsNaN(value) {
			return nil, "", false
		}
		window[offset] = value
	}
	columns := make([][]float64, inputsPerRow)
	if inputsPerRow > 0 {
		for buffer := range columns {
			columns[buffer] = make([]float64, min(maxRows, 1024))
		}
	}
	rows := 0
	for {
		decisionIndex := index + rows
		if windowLength > 0 {
			newest := indicator.WindowValue(decisionIndex)
			if math.IsNaN(newest) {
				break
			}
			if prefixLength+rows == len(window) {
				window = accelerationResize(window, prefixLength+accelerationGrownCapacity(rows, maxRows))
			}
			window[prefixLength+rows] = newest
		}
		if inputsPerRow > 0 && rows == len(columns[0]) {
			capacity := accelerationGrownCapacity(rows, maxRows)
			for buffer := range columns {
				columns[buffer] = accelerationResize(columns[buffer], capacity)
			}
		}
		for buffer := range inputsPerRow {
			columns[buffer][rows] = rowInputs[buffer]
		}
		rows++
		if rows == maxRows || !indicator.Snapshot(index+rows, rowInputs) {
			break
		}
	}
	if rows == 0 {
		return nil, "", false
	}
	rowColumns := make([][]float64, inputsPerRow)
	for buffer := range rowColumns {
		rowColumns[buffer] = slices.Clone(columns[buffer][:rows])
	}
	var rowWindow []float64
	if windowLength > 0 {
		rowWindow = slices.Clone(window[:prefixLength+rows])
	}
	return newAccelerationRequest(kernel, index, rows, rowColumns, rowWindow, indicator.ApproximateTolerance()), "", true
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func accelerationGrownCapacity(rows, maxRows int) int {
	return int(min(int64(maxRows), max(int64(1), int64(rows)*2)))
}

func accelerationResize(values []float64, length int) []float64 {
	if cap(values) >= length {
		return values[:length]
	}
	result := make([]float64, length)
	copy(result, values)
	return result
}

func (c *accelerationContext) planSafely(indicator AccelerationKernelIndicator, index int) (request *AccelerationKernelRequest, ineligible string, ok bool) {
	defer func() {
		if recovered := recover(); recovered != nil {
			request, ok = nil, false
			ineligible = fmt.Sprintf("planning failed for %T: %v", indicator, recovered)
		}
	}()
	return c.plan(indicator, index)
}

func accelerationEvaluateSafely(provider AccelerationProvider, request AccelerationKernelRequest) (assessment AccelerationAssessment, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("panic: %v", recovered)
		}
	}()
	return provider.Assess(request), nil
}

func (c *accelerationContext) assess(request AccelerationKernelRequest, providers []AccelerationProvider) []accelerationRankedProvider {
	var candidates []accelerationRankedProvider
	var decline *AccelerationDiagnostic
	cpuFasterObserved := false
	cpuFasterProvider, cpuFasterDetail := "none", ""
	notQualifiedProvider, notQualifiedDetail := "", ""
	for _, provider := range providers {
		c.suspended = true
		providerID := accelerationProviderID(provider)
		assessment, err := accelerationEvaluateSafely(provider, request)
		c.suspended = false
		if err != nil {
			diagnostic := AccelerationDiagnostic{Code: AccelerationDiagnosticProviderFailure, ProviderID: providerID, Detail: accelerationFailureMessage(err)}
			if decline == nil {
				decline = &diagnostic
			}
			continue
		}
		providerID = accelerationProviderID(provider)
		if rejection := c.assessmentRejection(request, providerID, assessment); rejection != nil {
			if decline == nil {
				decline = rejection
			}
			continue
		}
		baseline := request.EstimatedScalarNanos
		if assessment.PredictedTotalNanos == math.MaxInt64 {
			if notQualifiedProvider == "" {
				notQualifiedProvider = providerID
				notQualifiedDetail = fmt.Sprintf("no measured cost for %s on %s; it stays on the CPU until the provider is qualified", request.Operation, assessment.DeviceID)
			}
			continue
		}
		if baseline > 0 && float64(assessment.PredictedTotalNanos)*accelerationMinimumPredictedSpeedup > float64(baseline) {
			cpuFasterObserved = true
			cpuFasterProvider = providerID
			cpuFasterDetail = fmt.Sprintf("predicted %dns vs scalar baseline %dns; automatic selection needs a %vx predicted speedup", assessment.PredictedTotalNanos, baseline, accelerationMinimumPredictedSpeedup)
			continue
		}
		candidates = append(candidates, accelerationRankedProvider{provider, providerID, assessment})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		left, right := candidates[i], candidates[j]
		if left.assessment.PredictedTotalNanos != right.assessment.PredictedTotalNanos {
			return left.assessment.PredictedTotalNanos < right.assessment.PredictedTotalNanos
		}
		if left.assessment.Backend.String() != right.assessment.Backend.String() {
			return left.assessment.Backend.String() < right.assessment.Backend.String()
		}
		if left.assessment.DeviceID != right.assessment.DeviceID {
			return left.assessment.DeviceID < right.assessment.DeviceID
		}
		return left.providerID < right.providerID
	})
	if len(candidates) == 0 {
		switch {
		case decline != nil:
			c.diagnostic = *decline
		case cpuFasterObserved:
			c.diagnostic = AccelerationDiagnostic{Code: AccelerationDiagnosticCPUFaster, ProviderID: cpuFasterProvider, Detail: cpuFasterDetail}
		case notQualifiedProvider != "":
			c.diagnostic = AccelerationDiagnostic{Code: AccelerationDiagnosticNotQualified, ProviderID: notQualifiedProvider, Detail: notQualifiedDetail}
		default:
			c.diagnostic = AccelerationDiagnostic{Code: AccelerationDiagnosticUnsupported, ProviderID: "none", Detail: "no provider accepted " + request.Operation.String()}
		}
	}
	return candidates
}

func (c *accelerationContext) assessmentRejection(request AccelerationKernelRequest, providerID string, assessment AccelerationAssessment) *AccelerationDiagnostic {
	if !assessment.Supported {
		diagnostic := assessment.Diagnostic
		return &diagnostic
	}
	if !assessment.Deterministic {
		diagnostic := AccelerationDiagnostic{Code: AccelerationDiagnosticUnsupported, ProviderID: providerID, Detail: "assessment does not meet the " + request.Determinism.String() + " contract"}
		return &diagnostic
	}
	if assessment.PredictedTotalNanos < 0 {
		diagnostic := AccelerationDiagnostic{Code: AccelerationDiagnosticInvalidResult, ProviderID: providerID, Detail: "assessment predicted a negative cost"}
		return &diagnostic
	}
	peakBytes := max(request.PeakDeviceBytesEstimate, assessment.PeakDeviceBytes)
	if peakBytes > c.memoryLimitBytes {
		diagnostic := AccelerationDiagnostic{Code: AccelerationDiagnosticUnsupported, ProviderID: providerID,
			Detail: fmt.Sprintf("assessment peak of %d bytes exceeds the %d-byte budget", peakBytes, c.memoryLimitBytes)}
		return &diagnostic
	}
	return nil
}

func accelerationAllFinite(outputs []float64) bool {
	for _, output := range outputs {
		if !finite64(output) {
			return false
		}
	}
	return true
}

func accelerationDecodeAll(request AccelerationKernelRequest, rawOutputs []float64, indicator AccelerationKernelIndicator) (values []any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			values = nil
			err = fmt.Errorf("%v", recovered)
		}
	}()
	values = make([]any, request.Size())
	slice := make([]float64, request.OutputsPerIndex)
	for position := range values {
		index := request.FromInclusive + position
		copy(slice, rawOutputs[position*request.OutputsPerIndex:(position+1)*request.OutputsPerIndex])
		value := indicator.Decode(index, slice)
		if value == nil {
			return nil, fmt.Errorf("decoder returned null for index %d of %s", index, request.Operation)
		}
		values[position] = value
	}
	return values, nil
}

func accelerationQuarantineKey(candidate accelerationRankedProvider, request AccelerationKernelRequest) string {
	return fmt.Sprintf("%s|%s|%s/v%d", candidate.providerID, candidate.assessment.DeviceID, request.Operation, request.Operation.Version())
}

func accelerationFailureMessage(failure error) string {
	if failure == nil {
		return "unknown failure"
	}
	typeName := fmt.Sprintf("%T", failure)
	return typeName + ": " + failure.Error()
}
