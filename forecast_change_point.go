package ta

import (
	"errors"
	"math"
	"slices"
	"sort"

	"github.com/biuware/ta4go/num"
)

const onlineChangePointMaxRunLength = 10_000

type changePointFrame struct {
	observationCount          int
	logProbabilities          []float64
	means, precisions, shapes []float64
	scales                    []float64
}

func (f changePointFrame) available() bool { return len(f.logProbabilities) > 0 }
func (f changePointFrame) size() int       { return len(f.logProbabilities) }

func unavailableChangePointFrame() changePointFrame { return changePointFrame{} }

// changePointShapeLog 缓存仅由运行长度决定的形状相关量：
// shapes[r] = priorShape + 0.5*r，避免每个观测重复计算 Gamma 与对数函数。
type changePointShapeLog struct {
	shape, degreesOfFreedom    float64
	logShape, logDegrees       float64
	gammaLog, gammaLogPlusHalf float64
}

var changePointLogPi = math.Log(math.Pi)

type changePointPosterior struct {
	maximumRunLength              int
	logHazard, logSurvival        float64
	priorMean, priorMeanPrecision float64
	priorShape, priorScale        float64
	shapeLogs                     []changePointShapeLog
}

func newChangePointPosterior(expectedRunLength float64, maximumRunLength int, priorMean, priorMeanPrecision, priorShape, priorScale float64) *changePointPosterior {
	hazard := 1 / expectedRunLength
	shapeLogs := make([]changePointShapeLog, maximumRunLength+1)
	shape := priorShape
	for runLength := range shapeLogs {
		degreesOfFreedom := elliottStrictMul(2, shape)
		shapeLogs[runLength] = changePointShapeLog{
			shape: shape, degreesOfFreedom: degreesOfFreedom,
			logShape: math.Log(shape), logDegrees: math.Log(degreesOfFreedom),
			gammaLog:         forecastGammaLog(elliottStrictMul(degreesOfFreedom, 0.5)),
			gammaLogPlusHalf: forecastGammaLog(elliottStrictMul(degreesOfFreedom+1, 0.5)),
		}
		shape = shape + 0.5
	}
	return &changePointPosterior{
		maximumRunLength: maximumRunLength, logHazard: math.Log(hazard), logSurvival: math.Log1p(-hazard),
		priorMean: priorMean, priorMeanPrecision: priorMeanPrecision, priorShape: priorShape, priorScale: priorScale,
		shapeLogs: shapeLogs,
	}
}

func (p *changePointPosterior) initial() changePointFrame {
	return changePointFrame{0, []float64{0}, []float64{p.priorMean}, []float64{p.priorMeanPrecision}, []float64{p.priorShape}, []float64{p.priorScale}}
}

func changePointValidComponent(mean, precision, shape, scale float64) bool {
	return finite64(mean) && finite64(precision) && precision > 0 && finite64(shape) && shape > 1 && finite64(scale) && scale > 0
}

func changePointLogOnePlusExp(value float64) float64 {
	if math.IsInf(value, -1) {
		return 0
	}
	if value > 0 {
		return value + math.Log1p(math.Exp(-value))
	}
	return math.Log1p(math.Exp(value))
}

func changePointLogAbsoluteDifference(left, right float64) float64 {
	if left == right {
		return math.Inf(-1)
	}
	magnitude := math.Max(math.Abs(left), math.Abs(right))
	return math.Log(magnitude) + math.Log(math.Abs(left/magnitude-right/magnitude))
}

func changePointStudentTLogDensity(observation, mean, precision, shape, scale float64) float64 {
	degreesOfFreedom := elliottStrictMul(2, shape)
	logPredictiveScaleSquared := math.Log(scale) + math.Log(precision+1) - math.Log(shape) - math.Log(precision)
	if !finite64(degreesOfFreedom) || degreesOfFreedom <= 0 || !finite64(logPredictiveScaleSquared) {
		return math.NaN()
	}
	logDifference := changePointLogAbsoluteDifference(observation, mean)
	logRatio := math.Inf(-1)
	if !math.IsInf(logDifference, -1) {
		logRatio = elliottStrictMul(2, logDifference) - math.Log(degreesOfFreedom) - logPredictiveScaleSquared
	}
	logKernel := changePointLogOnePlusExp(logRatio)
	dfPlusOne := degreesOfFreedom + 1
	return forecastGammaLog(elliottStrictMul(dfPlusOne, 0.5)) -
		forecastGammaLog(elliottStrictMul(degreesOfFreedom, 0.5)) -
		elliottStrictMul(0.5, math.Log(degreesOfFreedom)+math.Log(math.Pi)+logPredictiveScaleSquared) -
		elliottStrictMul(elliottStrictMul(0.5, dfPlusOne), logKernel)
}

// changePointStudentTLogDensityCached 使用按运行长度缓存好的形状量，
// 与 changePointStudentTLogDensity 的运算顺序一致。
func changePointStudentTLogDensityCached(observation, mean, precision, scale float64, logs changePointShapeLog) float64 {
	degreesOfFreedom := logs.degreesOfFreedom
	logPredictiveScaleSquared := math.Log(scale) + math.Log(precision+1) - logs.logShape - math.Log(precision)
	if !finite64(degreesOfFreedom) || degreesOfFreedom <= 0 || !finite64(logPredictiveScaleSquared) {
		return math.NaN()
	}
	logDifference := changePointLogAbsoluteDifference(observation, mean)
	logRatio := math.Inf(-1)
	if !math.IsInf(logDifference, -1) {
		logRatio = elliottStrictMul(2, logDifference) - logs.logDegrees - logPredictiveScaleSquared
	}
	logKernel := changePointLogOnePlusExp(logRatio)
	dfPlusOne := degreesOfFreedom + 1
	return logs.gammaLogPlusHalf - logs.gammaLog -
		elliottStrictMul(0.5, logs.logDegrees+changePointLogPi+logPredictiveScaleSquared) -
		elliottStrictMul(elliottStrictMul(0.5, dfPlusOne), logKernel)
}

func changePointScaledSquaredDifference(observation, mean, precision, updatedPrecision float64) float64 {
	magnitude := math.Max(math.Abs(observation), math.Abs(mean))
	if magnitude == 0 {
		return 0
	}
	scaledDifference := observation/magnitude - mean/magnitude
	rootWeight := math.Sqrt(precision/updatedPrecision) / math.Sqrt(2)
	rootIncrement := elliottStrictMul(elliottStrictMul(magnitude, rootWeight), math.Abs(scaledDifference))
	return elliottStrictMul(rootIncrement, rootIncrement)
}

func changePointUpdateComponent(observation, mean, precision, shape, scale float64, target int, means, precisions, shapes, scales []float64) {
	updatedPrecision := precision + 1
	meanWeight := precision / updatedPrecision
	observationWeight := 1 / updatedPrecision
	means[target] = elliottStrictMul(meanWeight, mean) + elliottStrictMul(observationWeight, observation)
	precisions[target] = updatedPrecision
	shapes[target] = shape + 0.5
	scales[target] = scale + changePointScaledSquaredDifference(observation, mean, precision, updatedPrecision)
}

func changePointLogAdd(left, right float64) float64 {
	if math.IsInf(left, -1) {
		return right
	}
	if math.IsInf(right, -1) {
		return left
	}
	maximum := math.Max(left, right)
	return maximum + math.Log(math.Exp(left-maximum)+math.Exp(right-maximum))
}

func changePointLogSum(values []float64) float64 {
	maximum := math.Inf(-1)
	for _, value := range values {
		maximum = math.Max(maximum, value)
	}
	if !finite64(maximum) {
		return math.NaN()
	}
	total := 0.0
	for _, value := range values {
		total += math.Exp(value - maximum)
	}
	return maximum + math.Log(total)
}

// changePointLogWeightZero 以 log-sum-exp 汇总新运行长度 0 的权重，
// 替代逐分量串行 logAdd，避免长链依赖并保持相同数学语义。
func changePointLogWeightZero(previous changePointFrame, logPredictives []float64, logHazard float64) float64 {
	maximum := math.Inf(-1)
	any := false
	for i, logPredictive := range logPredictives {
		if !finite64(logPredictive) {
			continue
		}
		value := previous.logProbabilities[i] + logPredictive + logHazard
		if value > maximum {
			maximum = value
		}
		any = true
	}
	if !any {
		return math.Inf(-1)
	}
	total := 0.0
	for i, logPredictive := range logPredictives {
		if !finite64(logPredictive) {
			continue
		}
		total += math.Exp(previous.logProbabilities[i] + logPredictive + logHazard - maximum)
	}
	return maximum + math.Log(total)
}

func (p *changePointPosterior) advance(previous changePointFrame, observation float64) changePointFrame {
	resultSize := previous.size() + 1
	if previous.size() > p.maximumRunLength {
		resultSize = previous.size()
	}
	logWeights := make([]float64, resultSize)
	means, precisions, shapes, scales := make([]float64, resultSize), make([]float64, resultSize), make([]float64, resultSize), make([]float64, resultSize)
	for i := range logWeights {
		logWeights[i] = math.Inf(-1)
	}
	means[0], precisions[0], shapes[0], scales[0] = p.priorMean, p.priorMeanPrecision, p.priorShape, p.priorScale
	changePointAdvanceRows(p, previous, observation, logWeights, means, precisions, shapes, scales)
	logEvidence := changePointLogSum(logWeights)
	if !finite64(logEvidence) {
		return unavailableChangePointFrame()
	}
	for runLength := range resultSize {
		logWeights[runLength] -= logEvidence
		if math.IsNaN(logWeights[runLength]) || !changePointValidComponent(means[runLength], precisions[runLength], shapes[runLength], scales[runLength]) {
			return unavailableChangePointFrame()
		}
	}
	return changePointFrame{previous.observationCount + 1, logWeights, means, precisions, shapes, scales}
}

// OnlineChangePointForecastStateIndicator 使用恒定风险 Normal-Inverse-Gamma 在线变点模型估计运行长度后验。
type OnlineChangePointForecastStateIndicator struct {
	returnIndicator         Indicator
	expectedRunLength       float64
	maximumRunLength        int
	topRunLengthCount       int
	minimumObservationCount int
	recentChangeWindow      int
	priorMean               float64
	priorMeanPrecision      float64
	priorShape              float64
	priorScale              float64
	unstableBarCount        int
	states                  Values[OnlineChangePointForecastState]
}

// OnlineChangePointForecastStateBuilder 配置在线变点状态模型。
type OnlineChangePointForecastStateBuilder struct {
	returnIndicator         Indicator
	expectedRunLength       float64
	maximumRunLength        int
	topRunLengthCount       int
	minimumObservationCount int
	recentChangeWindow      int
	priorMean               float64
	priorMeanPrecision      float64
	priorShape              float64
	priorScale              float64
}

// NewOnlineChangePointForecastStateBuilder 使用默认参数启动构建器。
func NewOnlineChangePointForecastStateBuilder(returnIndicator Indicator) *OnlineChangePointForecastStateBuilder {
	if returnIndicator.series == nil {
		panic("returnIndicator 不能为空")
	}
	return &OnlineChangePointForecastStateBuilder{
		returnIndicator: returnIndicator, expectedRunLength: 100, maximumRunLength: 252, topRunLengthCount: 5,
		minimumObservationCount: 20, recentChangeWindow: 5, priorMean: 0, priorMeanPrecision: 1e-4, priorShape: 2, priorScale: 1e-4,
	}
}

func (b *OnlineChangePointForecastStateBuilder) ExpectedRunLength(value float64) *OnlineChangePointForecastStateBuilder {
	b.expectedRunLength = value
	return b
}
func (b *OnlineChangePointForecastStateBuilder) MaximumRunLength(value int) *OnlineChangePointForecastStateBuilder {
	b.maximumRunLength = value
	return b
}
func (b *OnlineChangePointForecastStateBuilder) TopRunLengthCount(value int) *OnlineChangePointForecastStateBuilder {
	b.topRunLengthCount = value
	return b
}
func (b *OnlineChangePointForecastStateBuilder) MinimumObservationCount(value int) *OnlineChangePointForecastStateBuilder {
	b.minimumObservationCount = value
	return b
}
func (b *OnlineChangePointForecastStateBuilder) RecentChangeWindow(value int) *OnlineChangePointForecastStateBuilder {
	b.recentChangeWindow = value
	return b
}
func (b *OnlineChangePointForecastStateBuilder) PriorMean(value float64) *OnlineChangePointForecastStateBuilder {
	b.priorMean = value
	return b
}
func (b *OnlineChangePointForecastStateBuilder) PriorMeanPrecision(value float64) *OnlineChangePointForecastStateBuilder {
	b.priorMeanPrecision = value
	return b
}
func (b *OnlineChangePointForecastStateBuilder) PriorShape(value float64) *OnlineChangePointForecastStateBuilder {
	b.priorShape = value
	return b
}
func (b *OnlineChangePointForecastStateBuilder) PriorScale(value float64) *OnlineChangePointForecastStateBuilder {
	b.priorScale = value
	return b
}

func (b *OnlineChangePointForecastStateBuilder) validate() error {
	if b.returnIndicator.series == nil {
		return errors.New("returnIndicator 不能为空")
	}
	if !finite64(b.expectedRunLength) || b.expectedRunLength <= 1 {
		return errors.New("expectedRunLength 必须为大于一的有限值")
	}
	if b.maximumRunLength < 1 || b.maximumRunLength > onlineChangePointMaxRunLength {
		return errors.New("maximumRunLength 必须位于 [1, 10000]")
	}
	if b.topRunLengthCount < 1 || b.topRunLengthCount > b.maximumRunLength+1 {
		return errors.New("topRunLengthCount 必须位于 [1, maximumRunLength + 1]")
	}
	if b.minimumObservationCount < 1 {
		return errors.New("minimumObservationCount 必须大于等于一")
	}
	if b.returnIndicator.unstable < 0 || b.returnIndicator.unstable > math.MaxInt-b.minimumObservationCount+1 {
		return errors.New("组合预热长度超过整数上限")
	}
	if b.recentChangeWindow < 1 || b.recentChangeWindow > b.maximumRunLength {
		return errors.New("recentChangeWindow 必须位于 [1, maximumRunLength]")
	}
	if !finite64(b.priorMean) {
		return errors.New("priorMean 必须有限")
	}
	if !finite64(b.priorMeanPrecision) || b.priorMeanPrecision <= 0 {
		return errors.New("priorMeanPrecision 必须为有限正数")
	}
	if !finite64(b.priorShape) || b.priorShape <= 1 {
		return errors.New("priorShape 必须为大于一的有限值")
	}
	if !finite64(b.priorScale) || b.priorScale <= 0 {
		return errors.New("priorScale 必须为有限正数")
	}
	priorVariance := b.priorScale / (b.priorShape - 1)
	priorDensity := changePointStudentTLogDensity(b.priorMean, b.priorMean, b.priorMeanPrecision, b.priorShape, b.priorScale)
	if !finite64(priorVariance) || priorVariance <= 0 || !finite64(priorDensity) {
		return errors.New("先验参数必须产生可表示的方差和预测密度")
	}
	return nil
}

// Build 校验假设并在完整序列上递归计算状态。
func (b *OnlineChangePointForecastStateBuilder) Build() (*OnlineChangePointForecastStateIndicator, error) {
	if err := b.validate(); err != nil {
		return nil, err
	}
	indicator := &OnlineChangePointForecastStateIndicator{
		returnIndicator: b.returnIndicator, expectedRunLength: b.expectedRunLength, maximumRunLength: b.maximumRunLength,
		topRunLengthCount: b.topRunLengthCount, minimumObservationCount: b.minimumObservationCount, recentChangeWindow: b.recentChangeWindow,
		priorMean: b.priorMean, priorMeanPrecision: b.priorMeanPrecision, priorShape: b.priorShape, priorScale: b.priorScale,
		unstableBarCount: b.returnIndicator.unstable + b.minimumObservationCount - 1,
	}
	posterior := newChangePointPosterior(b.expectedRunLength, b.maximumRunLength, b.priorMean, b.priorMeanPrecision, b.priorShape, b.priorScale)
	series := b.returnIndicator.series
	states := make([]OnlineChangePointForecastState, series.Len())
	frame := unavailableChangePointFrame()
	sourceUnstable := b.returnIndicator.unstable
	prototype := num.NaN()
	if series.Len() > 0 {
		prototype = series.Bar(0).Close
	}
	for index := range series.Len() {
		observation := monteCarloDoubleValue(b.returnIndicator.Value(index))
		if index < sourceUnstable || !finite64(observation) {
			frame = unavailableChangePointFrame()
		} else {
			previous := frame
			if !previous.available() {
				previous = posterior.initial()
			}
			frame = posterior.advance(previous, observation)
		}
		states[index] = indicator.toState(index, frame, prototype)
	}
	indicator.states = Values[OnlineChangePointForecastState]{series: series, values: states, unstable: indicator.unstableBarCount}
	return indicator, nil
}

// NewOnlineChangePointForecastStateIndicator 使用默认假设创建在线变点指标。
func NewOnlineChangePointForecastStateIndicator(logReturns Indicator) (*OnlineChangePointForecastStateIndicator, error) {
	return NewOnlineChangePointForecastStateBuilder(logReturns).Build()
}

func (o *OnlineChangePointForecastStateIndicator) toState(index int, frame changePointFrame, prototype num.Num) OnlineChangePointForecastState {
	if !frame.available() || frame.observationCount < o.minimumObservationCount {
		return UnstableOnlineChangePointForecastState(index, frame.observationCount, o.recentChangeWindow)
	}
	ordered := make([]int, frame.size())
	for i := range ordered {
		ordered[i] = i
	}
	sort.SliceStable(ordered, func(left, right int) bool {
		l, r := ordered[left], ordered[right]
		if frame.logProbabilities[r] != frame.logProbabilities[l] {
			return frame.logProbabilities[r] < frame.logProbabilities[l]
		}
		return l < r
	})
	published := min(o.topRunLengthCount, len(ordered))
	candidates := make([]RunLengthPosterior, 0, published)
	for position := range published {
		runLength := ordered[position]
		probability := math.Exp(frame.logProbabilities[runLength])
		if probability == 0 && finite64(frame.logProbabilities[runLength]) {
			return UnstableOnlineChangePointForecastState(index, frame.observationCount, o.recentChangeWindow)
		}
		variance := frame.scales[runLength] / (frame.shapes[runLength] - 1)
		if variance == 0 && frame.scales[runLength] > 0 {
			return UnstableOnlineChangePointForecastState(index, frame.observationCount, o.recentChangeWindow)
		}
		if !finite64(probability) || !finite64(frame.means[runLength]) || !finite64(variance) {
			return UnstableOnlineChangePointForecastState(index, frame.observationCount, o.recentChangeWindow)
		}
		candidate, err := NewRunLengthPosterior(runLength,
			elliottMonteCarloNumOfFloat(prototype, probability), elliottMonteCarloNumOfFloat(prototype, frame.means[runLength]),
			elliottMonteCarloNumOfFloat(prototype, variance))
		if err != nil {
			return UnstableOnlineChangePointForecastState(index, frame.observationCount, o.recentChangeWindow)
		}
		candidates = append(candidates, candidate)
	}
	sort.SliceStable(candidates, func(left, right int) bool {
		if candidates[left].Probability.Equal(candidates[right].Probability) {
			return candidates[left].RunLength < candidates[right].RunLength
		}
		return candidates[right].Probability.Less(candidates[left].Probability)
	})
	mostLikely := candidates[0]
	recentProbability := 0.0
	lastRecent := min(o.recentChangeWindow, frame.size()-1)
	for runLength := range lastRecent + 1 {
		recentProbability += math.Exp(frame.logProbabilities[runLength])
	}
	recentProbability = min(1, max(0, recentProbability))
	if !finite64(recentProbability) {
		return UnstableOnlineChangePointForecastState(index, frame.observationCount, o.recentChangeWindow)
	}
	moments, err := StableReturnMoments(index, frame.observationCount, LogarithmicReturn, mostLikely.Mean, mostLikely.Mean, mostLikely.Variance)
	if err != nil {
		return UnstableOnlineChangePointForecastState(index, frame.observationCount, o.recentChangeWindow)
	}
	result, err := StableOnlineChangePointForecastState(moments, o.recentChangeWindow,
		elliottMonteCarloNumOfFloat(prototype, recentProbability), mostLikely.RunLength, candidates)
	if err != nil {
		return UnstableOnlineChangePointForecastState(index, frame.observationCount, o.recentChangeWindow)
	}
	return result
}

func (o *OnlineChangePointForecastStateIndicator) Value(index int) OnlineChangePointForecastState {
	return o.states.Value(index)
}
func (o *OnlineChangePointForecastStateIndicator) StateValue(index int) ReturnMomentState {
	return o.states.Value(index)
}
func (o *OnlineChangePointForecastStateIndicator) UnstableBars() int              { return o.states.UnstableBars() }
func (o *OnlineChangePointForecastStateIndicator) RestartsAfterHeadAdvance() bool { return true }
func (o *OnlineChangePointForecastStateIndicator) ReturnIndicator() Indicator {
	return o.returnIndicator
}
func (o *OnlineChangePointForecastStateIndicator) ReturnRepresentation() ReturnRepresentation {
	return LogarithmicReturn
}
func (o *OnlineChangePointForecastStateIndicator) Series() *Series { return o.states.Series() }
func (o *OnlineChangePointForecastStateIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("OnlineChangePointForecastStateIndicator").WithOrderedParameters([]ComponentParameter{
		{"expectedRunLength", descriptorNumberText(num.Double(o.expectedRunLength))}, {"maximumRunLength", o.maximumRunLength},
		{"topRunLengthCount", o.topRunLengthCount}, {"minimumObservationCount", o.minimumObservationCount},
		{"recentChangeWindow", o.recentChangeWindow}, {"priorMean", descriptorNumberText(num.Double(o.priorMean))},
		{"priorMeanPrecision", descriptorNumberText(num.Double(o.priorMeanPrecision))},
		{"priorShape", descriptorNumberText(num.Double(o.priorShape))},
		{"priorScale", descriptorNumberText(num.Double(o.priorScale))},
	}).AddComponent(o.returnIndicator.serializationChild()).Build()
}
func (o *OnlineChangePointForecastStateIndicator) RecentChangeWindow() int {
	return o.recentChangeWindow
}
func (o *OnlineChangePointForecastStateIndicator) MaximumRunLength() int { return o.maximumRunLength }
func (o *OnlineChangePointForecastStateIndicator) States() []OnlineChangePointForecastState {
	return slices.Clone(o.states.values)
}
