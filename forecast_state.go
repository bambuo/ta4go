package ta

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/biuware/ta4go/num"
	"github.com/shopspring/decimal"
)

// ForecastState 是所有预测状态共享的最小生命周期接口。
type ForecastState interface {
	StateIndex() int
	IsStable() bool
}

func forecastRequireFinite(value num.Num, name string) error {
	if !finiteNumber(value) {
		return fmt.Errorf("%s 必须有限", name)
	}
	return nil
}

func forecastNormalizeNum(prototype, value num.Num, name string) (num.Num, error) {
	if !finiteNumber(value) {
		return num.NaN(), fmt.Errorf("%s 必须有限", name)
	}
	normalized := portfolioConvertNum(prototype, value)
	if !finiteNumber(normalized) {
		return num.NaN(), fmt.Errorf("%s 无法在目标数值域中表示", name)
	}
	if normalized.IsZero() && !value.IsZero() {
		return num.NaN(), fmt.Errorf("%s 在目标数值域中下溢", name)
	}
	return normalized, nil
}

// ReturnMoments 是各收益率状态估计器共享的已校验统计矩。
type ReturnMoments struct {
	SourceIndex      int
	ObservationCount int
	Stable           bool
	Representation   ReturnRepresentation
	Mean             num.Num
	Drift            num.Num
	Variance         num.Num
}

func NewReturnMoments(sourceIndex, observationCount int, stable bool, representation ReturnRepresentation, mean, drift, variance num.Num) (ReturnMoments, error) {
	if sourceIndex < 0 {
		return ReturnMoments{}, errors.New("index 必须大于等于零")
	}
	if observationCount < 0 {
		return ReturnMoments{}, errors.New("observationCount 必须大于等于零")
	}
	if stable && observationCount == 0 {
		return ReturnMoments{}, errors.New("稳定统计矩至少需要一个观测")
	}
	if representation > LogarithmicReturn {
		return ReturnMoments{}, errors.New("收益率表示方式无效")
	}
	if stable {
		if err := forecastRequireFinite(mean, "mean"); err != nil {
			return ReturnMoments{}, err
		}
		if err := forecastRequireFinite(drift, "drift"); err != nil {
			return ReturnMoments{}, err
		}
		if err := forecastRequireFinite(variance, "variance"); err != nil {
			return ReturnMoments{}, err
		}
		if variance.Less(variance.FromFloat(0)) {
			return ReturnMoments{}, errors.New("variance 必须大于等于零")
		}
	} else if !mean.IsNaN() || !drift.IsNaN() || !variance.IsNaN() {
		return ReturnMoments{}, errors.New("不稳定统计矩必须使用 NaN")
	}
	return ReturnMoments{sourceIndex, observationCount, stable, representation, mean, drift, variance}, nil
}

func StableReturnMoments(index, observationCount int, representation ReturnRepresentation, mean, drift, variance num.Num) (ReturnMoments, error) {
	return NewReturnMoments(index, observationCount, true, representation, mean, drift, variance)
}

func UnstableReturnMoments(index, observationCount int, representation ReturnRepresentation) ReturnMoments {
	return ReturnMoments{SourceIndex: index, ObservationCount: observationCount, Stable: false, Representation: representation, Mean: num.NaN(), Drift: num.NaN(), Variance: num.NaN()}
}

func (m ReturnMoments) StateIndex() int { return m.SourceIndex }
func (m ReturnMoments) IsStable() bool  { return m.Stable }
func (m ReturnMoments) Volatility() num.Num {
	if !m.Stable {
		return num.NaN()
	}
	if m.Variance.IsZero() {
		return m.Variance.FromFloat(0)
	}
	return m.Variance.Sqrt()
}

// ReturnMomentState 暴露校验后的收益率统计矩。
type ReturnMomentState interface {
	ForecastState
	MomentValues() ReturnMoments
}

// NewReturnForecastState 使用现有平面收益率状态表示已验证统计矩。
func NewReturnForecastState(moments ReturnMoments) (ReturnForecastState, error) {
	validated, err := NewReturnMoments(moments.SourceIndex, moments.ObservationCount, moments.Stable, moments.Representation, moments.Mean, moments.Drift, moments.Variance)
	if err != nil {
		return ReturnForecastState{}, err
	}
	return ReturnForecastState{Index: validated.SourceIndex, Observations: validated.ObservationCount, Stable: validated.Stable, Mean: validated.Mean, Drift: validated.Drift, Variance: validated.Variance, Volatility: validated.Volatility()}, nil
}
func StableReturnForecastState(index, observationCount int, representation ReturnRepresentation, mean, drift, variance num.Num) (ReturnForecastState, error) {
	moments, err := StableReturnMoments(index, observationCount, representation, mean, drift, variance)
	if err != nil {
		return ReturnForecastState{}, err
	}
	return NewReturnForecastState(moments)
}
func UnstableReturnForecastState(index, observationCount int, representation ReturnRepresentation) ReturnForecastState {
	nan := num.NaN()
	return ReturnForecastState{Index: index, Observations: observationCount, Stable: false, Mean: nan, Drift: nan, Variance: nan, Volatility: nan}
}
func (s ReturnForecastState) StateIndex() int { return s.Index }
func (s ReturnForecastState) IsStable() bool  { return s.Stable }
func (s ReturnForecastState) MomentValues() ReturnMoments {
	return ReturnMoments{SourceIndex: s.Index, ObservationCount: s.Observations, Stable: s.Stable, Representation: LogarithmicReturn, Mean: s.Mean, Drift: s.Drift, Variance: s.Variance}
}

// KinematicKalmanForecastState 是恒定速度卡尔曼滤波的不可变状态。
type KinematicKalmanForecastState struct {
	SourceIndex                int
	ObservationCount           int
	Stable                     bool
	Position                   num.Num
	Velocity                   num.Num
	PositionVariance           num.Num
	PositionVelocityCovariance num.Num
	VelocityVariance           num.Num
	ProcessNoise               num.Num
	MeasurementNoise           num.Num
}

func NewKinematicKalmanForecastState(index, observationCount int, stable bool, position, velocity, positionVariance, positionVelocityCovariance, velocityVariance, processNoise, measurementNoise num.Num) (KinematicKalmanForecastState, error) {
	if index < 0 || observationCount < 0 {
		return KinematicKalmanForecastState{}, errors.New("卡尔曼状态索引或观测数不能为负")
	}
	state := KinematicKalmanForecastState{index, observationCount, stable, position, velocity, positionVariance, positionVelocityCovariance, velocityVariance, processNoise, measurementNoise}
	if !stable {
		for _, value := range []num.Num{position, velocity, positionVariance, positionVelocityCovariance, velocityVariance, processNoise, measurementNoise} {
			if !value.IsNaN() {
				return KinematicKalmanForecastState{}, errors.New("不稳定卡尔曼状态必须使用 NaN")
			}
		}
		return state, nil
	}
	if observationCount == 0 {
		return KinematicKalmanForecastState{}, errors.New("稳定卡尔曼状态至少需要一个观测")
	}
	if !finiteNumber(position) {
		return KinematicKalmanForecastState{}, errors.New("position 必须有限")
	}
	prototype := position
	var err error
	values := []struct {
		name  string
		value *num.Num
	}{{"position", &state.Position}, {"velocity", &state.Velocity}, {"positionVariance", &state.PositionVariance}, {"positionVelocityCovariance", &state.PositionVelocityCovariance}, {"velocityVariance", &state.VelocityVariance}, {"processNoise", &state.ProcessNoise}, {"measurementNoise", &state.MeasurementNoise}}
	for _, item := range values {
		*item.value, err = forecastNormalizeNum(prototype, *item.value, item.name)
		if err != nil {
			return KinematicKalmanForecastState{}, err
		}
	}
	zero := state.Position.FromFloat(0)
	if state.PositionVariance.Less(zero) || state.VelocityVariance.Less(zero) {
		return KinematicKalmanForecastState{}, errors.New("位置与速度方差不能为负")
	}
	if !num.ValidCovariance(state.PositionVariance, state.VelocityVariance, state.PositionVelocityCovariance) {
		return KinematicKalmanForecastState{}, errors.New("协方差矩阵必须半正定")
	}
	if !zero.Less(state.ProcessNoise) || !zero.Less(state.MeasurementNoise) {
		return KinematicKalmanForecastState{}, errors.New("过程噪声与测量噪声必须为正")
	}
	return state, nil
}

func StableKinematicKalmanForecastState(index, observationCount int, position, velocity, positionVariance, positionVelocityCovariance, velocityVariance, processNoise, measurementNoise num.Num) (KinematicKalmanForecastState, error) {
	return NewKinematicKalmanForecastState(index, observationCount, true, position, velocity, positionVariance, positionVelocityCovariance, velocityVariance, processNoise, measurementNoise)
}
func UnstableKinematicKalmanForecastState(index, observationCount int) KinematicKalmanForecastState {
	return KinematicKalmanForecastState{index, observationCount, false, num.NaN(), num.NaN(), num.NaN(), num.NaN(), num.NaN(), num.NaN(), num.NaN()}
}
func (s KinematicKalmanForecastState) StateIndex() int { return s.SourceIndex }
func (s KinematicKalmanForecastState) IsStable() bool  { return s.Stable }

// RunLengthPosterior 是贝叶斯在线变点模型中的单个运行长度假设。
type RunLengthPosterior struct {
	RunLength   int
	Probability num.Num
	Mean        num.Num
	Variance    num.Num
}

func NewRunLengthPosterior(runLength int, probability, mean, variance num.Num) (RunLengthPosterior, error) {
	if runLength < 0 {
		return RunLengthPosterior{}, errors.New("runLength 不能为负")
	}
	if !finiteNumber(mean) {
		return RunLengthPosterior{}, errors.New("mean 必须有限")
	}
	prototype := mean
	var err error
	probability, err = forecastNormalizeNum(prototype, probability, "probability")
	if err != nil {
		return RunLengthPosterior{}, err
	}
	variance, err = forecastNormalizeNum(prototype, variance, "variance")
	if err != nil {
		return RunLengthPosterior{}, err
	}
	zero, one := prototype.FromFloat(0), prototype.FromFloat(1)
	if !zero.Less(probability) || one.Less(probability) {
		return RunLengthPosterior{}, errors.New("probability 必须位于 (0, 1]")
	}
	if variance.Less(zero) {
		return RunLengthPosterior{}, errors.New("variance 不能为负")
	}
	return RunLengthPosterior{runLength, probability, mean, variance}, nil
}

func forecastQuantizationTolerance(value, prototype num.Num) num.Num {
	zero := prototype.FromFloat(0)
	if value.IsDouble() || value.IsZero() {
		return zero
	}
	d, err := decimal.NewFromString(value.String())
	if err != nil {
		return zero
	}
	magnitude := d.Abs()
	precision := len(magnitude.Coefficient().String())
	scale := -int(magnitude.Exponent())
	unitExponent := precision - scale - int(value.Precision())
	text := "1E" + fmt.Sprintf("%d", unitExponent)
	result, err := num.ParsePrecision(text, prototype.Precision())
	if err != nil {
		return zero
	}
	return portfolioConvertNum(prototype, result)
}

// OnlineChangePointForecastState 是带有贝叶斯运行长度不确定性的对数收益率状态。
type OnlineChangePointForecastState struct {
	Moments                 ReturnMoments
	RecentChangeWindow      int
	RecentChangeProbability num.Num
	MostLikelyRunLength     int
	TopRunLengths           []RunLengthPosterior
}

func NewOnlineChangePointForecastState(moments ReturnMoments, recentChangeWindow int, recentChangeProbability num.Num, mostLikelyRunLength int, topRunLengths []RunLengthPosterior) (OnlineChangePointForecastState, error) {
	if moments.Representation != LogarithmicReturn {
		return OnlineChangePointForecastState{}, errors.New("变点统计矩必须使用 LOG 表示")
	}
	if recentChangeWindow < 1 {
		return OnlineChangePointForecastState{}, errors.New("recentChangeWindow 必须大于等于一")
	}
	posteriorInput := slices.Clone(topRunLengths)
	if !moments.Stable {
		if !recentChangeProbability.IsNaN() || mostLikelyRunLength != -1 || len(posteriorInput) != 0 {
			return OnlineChangePointForecastState{}, errors.New("不稳定变点状态必须使用 NaN 概率、-1 运行长度和空后验")
		}
		return OnlineChangePointForecastState{moments, recentChangeWindow, recentChangeProbability, mostLikelyRunLength, []RunLengthPosterior{}}, nil
	}
	if mostLikelyRunLength < 0 {
		return OnlineChangePointForecastState{}, errors.New("mostLikelyRunLength 必须大于等于零")
	}
	if !moments.Drift.Equal(moments.Mean) {
		return OnlineChangePointForecastState{}, errors.New("变点漂移必须等于最可能成分均值")
	}
	prototype := moments.Variance
	var err error
	recentChangeProbability, err = forecastNormalizeNum(prototype, recentChangeProbability, "recentChangeProbability")
	if err != nil {
		return OnlineChangePointForecastState{}, err
	}
	zero, one := prototype.FromFloat(0), prototype.FromFloat(1)
	if recentChangeProbability.Less(zero) || one.Less(recentChangeProbability) {
		return OnlineChangePointForecastState{}, errors.New("recentChangeProbability 必须位于 [0, 1]")
	}
	if len(posteriorInput) == 0 {
		return OnlineChangePointForecastState{}, errors.New("稳定变点状态必须包含后验摘要")
	}
	normalized := make([]RunLengthPosterior, 0, len(posteriorInput))
	seen := map[int]bool{}
	probabilityTotal := zero
	listedRecent := zero
	listedOlder := zero
	baseTolerance := prototype.FromFloat(1e-12)
	probabilityTotalTolerance := baseTolerance
	listedRecentTolerance := baseTolerance.Add(forecastQuantizationTolerance(recentChangeProbability, prototype))
	listedOlderTolerance := listedRecentTolerance
	var previous *RunLengthPosterior
	for _, input := range posteriorInput {
		if input.RunLength > moments.ObservationCount {
			return OnlineChangePointForecastState{}, errors.New("后验运行长度不能超过观测数")
		}
		probability, e := forecastNormalizeNum(prototype, input.Probability, "posterior probability")
		if e != nil {
			return OnlineChangePointForecastState{}, e
		}
		mean, e := forecastNormalizeNum(prototype, input.Mean, "posterior mean")
		if e != nil {
			return OnlineChangePointForecastState{}, e
		}
		variance, e := forecastNormalizeNum(prototype, input.Variance, "posterior variance")
		if e != nil {
			return OnlineChangePointForecastState{}, e
		}
		item, e := NewRunLengthPosterior(input.RunLength, probability, mean, variance)
		if e != nil {
			return OnlineChangePointForecastState{}, e
		}
		if seen[item.RunLength] {
			return OnlineChangePointForecastState{}, errors.New("后验运行长度不得重复")
		}
		seen[item.RunLength] = true
		if previous != nil && !(item.Probability.Less(previous.Probability) || item.Probability.Equal(previous.Probability) && item.RunLength > previous.RunLength) {
			return OnlineChangePointForecastState{}, errors.New("后验必须按概率降序、运行长度升序排列")
		}
		normalized = append(normalized, item)
		probabilityTotal = probabilityTotal.Add(item.Probability)
		componentTolerance := forecastQuantizationTolerance(item.Probability, prototype)
		probabilityTotalTolerance = probabilityTotalTolerance.Add(componentTolerance).Add(forecastQuantizationTolerance(probabilityTotal, prototype))
		if item.RunLength <= recentChangeWindow {
			listedRecent = listedRecent.Add(item.Probability)
			listedRecentTolerance = listedRecentTolerance.Add(componentTolerance).Add(forecastQuantizationTolerance(listedRecent, prototype))
		} else {
			listedOlder = listedOlder.Add(item.Probability)
			listedOlderTolerance = listedOlderTolerance.Add(componentTolerance).Add(forecastQuantizationTolerance(listedOlder, prototype))
		}
		copyItem := item
		previous = &copyItem
	}
	completeSupportTolerance := baseTolerance.Add(forecastQuantizationTolerance(recentChangeProbability, prototype))
	if recentChangeWindow >= moments.ObservationCount && recentChangeProbability.Less(one.Sub(completeSupportTolerance)) {
		return OnlineChangePointForecastState{}, errors.New("窗口包含全部运行长度时 recentChangeProbability 必须唯一")
	}
	if one.Add(probabilityTotalTolerance).Less(probabilityTotal) {
		return OnlineChangePointForecastState{}, errors.New("后验摘要概率之和不能超过一")
	}
	if recentChangeProbability.Add(listedRecentTolerance).Less(listedRecent) {
		return OnlineChangePointForecastState{}, errors.New("列出的近期后验质量不能超过 recentChangeProbability")
	}
	olderProbability := one.Sub(recentChangeProbability)
	if olderProbability.Add(listedOlderTolerance).Less(listedOlder) {
		return OnlineChangePointForecastState{}, errors.New("列出的较旧后验质量不能超过一减 recentChangeProbability")
	}
	completeListed := moments.ObservationCount < math.MaxInt32 && len(normalized) == moments.ObservationCount+1
	if completeListed {
		if probabilityTotal.Less(one.Sub(probabilityTotalTolerance)) {
			return OnlineChangePointForecastState{}, errors.New("完整后验摘要概率之和必须等于一")
		}
		if listedRecent.Less(recentChangeProbability.Sub(listedRecentTolerance)) {
			return OnlineChangePointForecastState{}, errors.New("完整列出的近期后验质量必须等于 recentChangeProbability")
		}
		if listedOlder.Less(olderProbability.Sub(listedOlderTolerance)) {
			return OnlineChangePointForecastState{}, errors.New("完整列出的较旧后验质量必须等于一减 recentChangeProbability")
		}
	}
	mostLikely := normalized[0]
	if mostLikely.RunLength != mostLikelyRunLength {
		return OnlineChangePointForecastState{}, errors.New("mostLikelyRunLength 必须匹配首个后验")
	}
	if !mostLikely.Mean.Equal(moments.Mean) || !mostLikely.Variance.Equal(moments.Variance) {
		return OnlineChangePointForecastState{}, errors.New("公共统计矩必须匹配首个后验")
	}
	return OnlineChangePointForecastState{moments, recentChangeWindow, recentChangeProbability, mostLikelyRunLength, normalized}, nil
}

func StableOnlineChangePointForecastState(moments ReturnMoments, recentChangeWindow int, recentChangeProbability num.Num, mostLikelyRunLength int, topRunLengths []RunLengthPosterior) (OnlineChangePointForecastState, error) {
	if !moments.Stable {
		return OnlineChangePointForecastState{}, errors.New("moments 必须稳定")
	}
	return NewOnlineChangePointForecastState(moments, recentChangeWindow, recentChangeProbability, mostLikelyRunLength, topRunLengths)
}
func UnstableOnlineChangePointForecastState(index, observationCount, recentChangeWindow int) OnlineChangePointForecastState {
	return OnlineChangePointForecastState{UnstableReturnMoments(index, observationCount, LogarithmicReturn), recentChangeWindow, num.NaN(), -1, []RunLengthPosterior{}}
}
func (s OnlineChangePointForecastState) StateIndex() int             { return s.Moments.SourceIndex }
func (s OnlineChangePointForecastState) IsStable() bool              { return s.Moments.IsStable() }
func (s OnlineChangePointForecastState) MomentValues() ReturnMoments { return s.Moments }
func (s OnlineChangePointForecastState) ObservationCount() int       { return s.Moments.ObservationCount }
func (s OnlineChangePointForecastState) Mean() num.Num               { return s.Moments.Mean }
func (s OnlineChangePointForecastState) Drift() num.Num              { return s.Moments.Drift }
func (s OnlineChangePointForecastState) Variance() num.Num           { return s.Moments.Variance }
func (s OnlineChangePointForecastState) Volatility() num.Num         { return s.Moments.Volatility() }

// RoughVolatilityForecastState 保存粗波动诊断与累计视野方差预测。
type RoughVolatilityForecastState struct {
	Moments                  ReturnMoments
	RoughnessHurst           num.Num
	VolOfVol                 num.Num
	HorizonVarianceForecasts []num.Num
}

func NewRoughVolatilityForecastState(moments ReturnMoments, roughnessHurst, volOfVol num.Num, horizonForecasts []num.Num) (RoughVolatilityForecastState, error) {
	if moments.Representation != LogarithmicReturn {
		return RoughVolatilityForecastState{}, errors.New("粗波动统计矩必须使用 LOG 表示")
	}
	forecasts := slices.Clone(horizonForecasts)
	if !moments.Stable {
		if !roughnessHurst.IsNaN() || !volOfVol.IsNaN() || len(forecasts) != 0 {
			return RoughVolatilityForecastState{}, errors.New("不稳定粗波动状态必须使用 NaN 标量及空期限结构")
		}
		return RoughVolatilityForecastState{moments, roughnessHurst, volOfVol, []num.Num{}}, nil
	}
	prototype := moments.Variance
	var err error
	roughnessHurst, err = forecastNormalizeNum(prototype, roughnessHurst, "roughnessHurst")
	if err != nil {
		return RoughVolatilityForecastState{}, err
	}
	volOfVol, err = forecastNormalizeNum(prototype, volOfVol, "volOfVol")
	if err != nil {
		return RoughVolatilityForecastState{}, err
	}
	zero, half := prototype.FromFloat(0), prototype.FromFloat(.5)
	if !zero.Less(roughnessHurst) || !roughnessHurst.Less(half) {
		return RoughVolatilityForecastState{}, errors.New("roughnessHurst 必须位于 (0, 0.5)")
	}
	if volOfVol.Less(zero) {
		return RoughVolatilityForecastState{}, errors.New("volOfVol 必须大于等于零")
	}
	if len(forecasts) == 0 {
		return RoughVolatilityForecastState{}, errors.New("稳定粗波动状态必须包含视野方差")
	}
	normalized := make([]num.Num, len(forecasts))
	var previous *num.Num
	for i, forecast := range forecasts {
		value, err := forecastNormalizeNum(prototype, forecast, "horizon variance")
		if err != nil {
			return RoughVolatilityForecastState{}, err
		}
		if value.Less(zero) {
			return RoughVolatilityForecastState{}, errors.New("视野方差必须大于等于零")
		}
		if previous != nil && value.Less(*previous) {
			return RoughVolatilityForecastState{}, errors.New("累计视野方差必须非递减")
		}
		normalized[i] = value
		copyValue := value
		previous = &copyValue
	}
	if !normalized[0].Equal(moments.Variance) {
		return RoughVolatilityForecastState{}, errors.New("首个视野方差必须等于当前方差")
	}
	return RoughVolatilityForecastState{moments, roughnessHurst, volOfVol, normalized}, nil
}

func StableRoughVolatilityForecastState(moments ReturnMoments, roughnessHurst, volOfVol num.Num, horizonForecasts []num.Num) (RoughVolatilityForecastState, error) {
	if !moments.Stable {
		return RoughVolatilityForecastState{}, errors.New("moments 必须稳定")
	}
	return NewRoughVolatilityForecastState(moments, roughnessHurst, volOfVol, horizonForecasts)
}
func UnstableRoughVolatilityForecastState(index, observationCount int) RoughVolatilityForecastState {
	return RoughVolatilityForecastState{UnstableReturnMoments(index, observationCount, LogarithmicReturn), num.NaN(), num.NaN(), []num.Num{}}
}
func (s RoughVolatilityForecastState) StateIndex() int             { return s.Moments.SourceIndex }
func (s RoughVolatilityForecastState) IsStable() bool              { return s.Moments.IsStable() }
func (s RoughVolatilityForecastState) MomentValues() ReturnMoments { return s.Moments }

// ForecastFeature 是特征向量中的一个有序描述符。
type ForecastFeature struct {
	Name string
	Unit string
}

// ForecastFeatureSchema 是特征向量的稳定身份、顺序、单位和表示形式。
type ForecastFeatureSchema struct {
	ID             string
	Version        int
	Representation ReturnRepresentation
	Features       []ForecastFeature
}

// trimASCIISpace 只去除字符串首尾码点小于等于 U+0020 的字符，
// 不像 strings.TrimSpace 那样处理全部 Unicode 空白。
func trimASCIISpace(value string) string {
	return strings.TrimFunc(value, func(character rune) bool { return character <= ' ' })
}

func NewForecastFeatureSchema(id string, version int, representation ReturnRepresentation, features []ForecastFeature) (ForecastFeatureSchema, error) {
	id = trimASCIISpace(id)
	if id == "" {
		return ForecastFeatureSchema{}, errors.New("特征模式 id 不能为空")
	}
	if version <= 0 {
		return ForecastFeatureSchema{}, errors.New("特征模式版本必须为正")
	}
	if representation > LogarithmicReturn {
		return ForecastFeatureSchema{}, errors.New("收益率表示方式无效")
	}
	if len(features) == 0 {
		return ForecastFeatureSchema{}, errors.New("特征模式不能为空")
	}
	seen := map[string]bool{}
	stored := make([]ForecastFeature, len(features))
	for i, feature := range features {
		name, unit := trimASCIISpace(feature.Name), trimASCIISpace(feature.Unit)
		if name == "" || unit == "" {
			return ForecastFeatureSchema{}, errors.New("特征名称与单位不能为空")
		}
		if seen[name] {
			return ForecastFeatureSchema{}, errors.New("特征名称必须唯一")
		}
		seen[name] = true
		stored[i] = ForecastFeature{Name: name, Unit: unit}
	}
	return ForecastFeatureSchema{ID: id, Version: version, Representation: representation, Features: stored}, nil
}

func (s ForecastFeatureSchema) Dimension() int { return len(s.Features) }

// ForecastFeatureExtractor 从收益率状态提取固定形状的原始特征向量。
type ForecastFeatureExtractor[S ReturnMomentState] interface {
	Schema() ForecastFeatureSchema
	ExtractInto(state S, target []float64, offset int) error
}

func forecastFiniteDouble(value num.Num, fieldName string) (float64, error) {
	if !finiteNumber(value) {
		return 0, fmt.Errorf("%s 必须有限", fieldName)
	}
	d := value.Float64()
	if !finite64(d) {
		return 0, fmt.Errorf("%s 无法表示为有限双精度数", fieldName)
	}
	if d == 0 && !value.IsZero() {
		return 0, fmt.Errorf("%s 下溢到双精度零", fieldName)
	}
	return d, nil
}

type forecastMomentExtractor[S ReturnMomentState] struct {
	schema    ForecastFeatureSchema
	resolvers []func(ReturnMoments) num.Num
}

func (e forecastMomentExtractor[S]) Schema() ForecastFeatureSchema { return e.schema }
func (e forecastMomentExtractor[S]) ExtractInto(state S, target []float64, offset int) error {
	moments := state.MomentValues()
	if !moments.Stable {
		return errors.New("状态必须稳定")
	}
	if moments.Representation != e.schema.Representation {
		return errors.New("状态表示必须匹配特征模式表示")
	}
	if offset < 0 || offset > len(target)-e.schema.Dimension() {
		return errors.New("目标数组没有足够容量")
	}
	for i, resolver := range e.resolvers {
		value, err := forecastFiniteDouble(resolver(moments), e.schema.Features[i].Name)
		if err != nil {
			return err
		}
		target[offset+i] = value
	}
	return nil
}

func forecastFeatureUnit(representation ReturnRepresentation) string {
	switch representation {
	case LogarithmicReturn:
		return "log-return"
	case DecimalReturn:
		return "decimal-return"
	case PercentageReturn:
		return "percentage-points"
	case MultiplicativeReturn:
		return "multiplicative-return"
	default:
		panic("收益率表示方式无效")
	}
}

func ForecastMeanVolatilityExtractor[S ReturnMomentState](representation ReturnRepresentation) (ForecastFeatureExtractor[S], error) {
	unit := forecastFeatureUnit(representation)
	schema, err := NewForecastFeatureSchema("return-moments/mean-volatility", 1, representation, []ForecastFeature{{"mean", unit}, {"volatility", unit}})
	if err != nil {
		return nil, err
	}
	return forecastMomentExtractor[S]{schema, []func(ReturnMoments) num.Num{func(m ReturnMoments) num.Num { return m.Mean }, func(m ReturnMoments) num.Num { return m.Volatility() }}}, nil
}

func ForecastDriftVolatilityExtractor[S ReturnMomentState](representation ReturnRepresentation) (ForecastFeatureExtractor[S], error) {
	unit := forecastFeatureUnit(representation)
	schema, err := NewForecastFeatureSchema("return-moments/drift-volatility", 1, representation, []ForecastFeature{{"drift", unit}, {"volatility", unit}})
	if err != nil {
		return nil, err
	}
	return forecastMomentExtractor[S]{schema, []func(ReturnMoments) num.Num{func(m ReturnMoments) num.Num { return m.Drift }, func(m ReturnMoments) num.Num { return m.Volatility() }}}, nil
}

func ForecastMeanDriftVarianceExtractor[S ReturnMomentState](representation ReturnRepresentation) (ForecastFeatureExtractor[S], error) {
	unit := forecastFeatureUnit(representation)
	schema, err := NewForecastFeatureSchema("return-moments/mean-drift-variance", 1, representation, []ForecastFeature{{"mean", unit}, {"drift", unit}, {"variance", unit + "^2"}})
	if err != nil {
		return nil, err
	}
	return forecastMomentExtractor[S]{schema, []func(ReturnMoments) num.Num{func(m ReturnMoments) num.Num { return m.Mean }, func(m ReturnMoments) num.Num { return m.Drift }, func(m ReturnMoments) num.Num { return m.Variance }}}, nil
}

type forecastRoughExtractor struct{ schema ForecastFeatureSchema }

func (e forecastRoughExtractor) Schema() ForecastFeatureSchema { return e.schema }
func (e forecastRoughExtractor) ExtractInto(state RoughVolatilityForecastState, target []float64, offset int) error {
	if !state.Moments.Stable || state.Moments.Representation != LogarithmicReturn {
		return errors.New("状态必须包含稳定对数收益率统计矩")
	}
	if offset < 0 || offset > len(target)-e.schema.Dimension() {
		return errors.New("目标数组没有足够容量")
	}
	values := []struct {
		value num.Num
		name  string
	}{{state.Moments.Mean, "mean"}, {state.Moments.Volatility(), "volatility"}, {state.RoughnessHurst, "roughness_hurst"}, {state.VolOfVol, "vol_of_vol"}}
	for i, item := range values {
		value, err := forecastFiniteDouble(item.value, item.name)
		if err != nil {
			return err
		}
		target[offset+i] = value
	}
	return nil
}

func ForecastRoughVolatilityExtractor() (ForecastFeatureExtractor[RoughVolatilityForecastState], error) {
	schema, err := NewForecastFeatureSchema("rough-volatility/default", 1, LogarithmicReturn, []ForecastFeature{{"mean", "log-return"}, {"volatility", "log-return"}, {"roughness_hurst", "dimensionless"}, {"vol_of_vol", "dimensionless"}})
	if err != nil {
		return nil, err
	}
	return forecastRoughExtractor{schema}, nil
}

type forecastChangePointExtractor struct {
	schema ForecastFeatureSchema
	window int
}

func (e forecastChangePointExtractor) Schema() ForecastFeatureSchema { return e.schema }
func (e forecastChangePointExtractor) ExtractInto(state OnlineChangePointForecastState, target []float64, offset int) error {
	if !state.Moments.Stable || state.Moments.Representation != LogarithmicReturn {
		return errors.New("状态必须包含稳定对数收益率统计矩")
	}
	if state.RecentChangeWindow != e.window {
		return errors.New("状态的近期变化窗口必须匹配特征模式")
	}
	if offset < 0 || offset > len(target)-e.schema.Dimension() {
		return errors.New("目标数组没有足够容量")
	}
	values := []struct {
		value num.Num
		name  string
	}{{state.Moments.Mean, "mean"}, {state.Moments.Volatility(), "volatility"}, {state.RecentChangeProbability, "recent_change_probability"}}
	for i, item := range values {
		value, err := forecastFiniteDouble(item.value, item.name)
		if err != nil {
			return err
		}
		target[offset+i] = value
	}
	target[offset+3] = float64(state.MostLikelyRunLength)
	return nil
}

func ForecastChangePointExtractor(recentChangeWindow int) (ForecastFeatureExtractor[OnlineChangePointForecastState], error) {
	if recentChangeWindow < 1 {
		return nil, errors.New("recentChangeWindow 必须大于等于一")
	}
	id := "change-point/default"
	if recentChangeWindow != 5 {
		id = fmt.Sprintf("change-point/recent-change/%d", recentChangeWindow)
	}
	schema, err := NewForecastFeatureSchema(id, 1, LogarithmicReturn, []ForecastFeature{{"mean", "log-return"}, {"volatility", "log-return"}, {"recent_change_probability", "probability"}, {"most_likely_run_length", "observations"}})
	if err != nil {
		return nil, err
	}
	return forecastChangePointExtractor{schema, recentChangeWindow}, nil
}
