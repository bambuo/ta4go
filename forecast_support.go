package ta

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/biuware/ta4go/num"
)

// ForecastSupportKind 区分预测分布的来源类型。
type ForecastSupportKind uint8

const (
	ForecastSupportUnavailable ForecastSupportKind = iota
	ForecastSupportEmpirical
	ForecastSupportAnalytic
)

// ForecastSupport 描述预测值来自有限样本、命名解析分布还是不可用状态。
type ForecastSupport struct {
	kind       ForecastSupportKind
	count      int
	assumption string
}

// NewUnavailableForecastSupport 返回不稳定预测使用的来源说明。
func NewUnavailableForecastSupport() ForecastSupport {
	return ForecastSupport{kind: ForecastSupportUnavailable}
}

// NewEmpiricalForecastSupport 返回表示指定有限样本数的来源说明。
func NewEmpiricalForecastSupport(count int) (ForecastSupport, error) {
	if count <= 0 {
		return ForecastSupport{}, errors.New("经验预测的样本数必须大于零")
	}
	return ForecastSupport{kind: ForecastSupportEmpirical, count: count}, nil
}

// NewAnalyticForecastSupport 返回命名解析分布假设的来源说明。
func NewAnalyticForecastSupport(assumption string) (ForecastSupport, error) {
	normalized := trimASCIISpace(assumption)
	if normalized == "" {
		return ForecastSupport{}, errors.New("解析预测的分布假设不能为空")
	}
	return ForecastSupport{kind: ForecastSupportAnalytic, assumption: normalized}, nil
}

// Kind 返回来源类型。
func (s ForecastSupport) Kind() ForecastSupportKind { return s.kind }

// Count 返回经验来源的样本数；非经验来源返回零。
func (s ForecastSupport) Count() int {
	if s.kind == ForecastSupportEmpirical {
		return s.count
	}
	return 0
}

// Assumption 返回解析来源的假设名称；其他来源返回空字符串。
func (s ForecastSupport) Assumption() string {
	if s.kind == ForecastSupportAnalytic {
		return s.assumption
	}
	return ""
}

// Equal 判断两项来源说明是否完全相同。
func (s ForecastSupport) Equal(other ForecastSupport) bool {
	if s.kind != other.kind {
		return false
	}
	if s.kind == ForecastSupportEmpirical {
		return s.count == other.count
	}
	if s.kind == ForecastSupportAnalytic {
		return s.assumption == other.assumption
	}
	return true
}

func forecastNormalizeSupport(support ForecastSupport) (ForecastSupport, error) {
	switch support.kind {
	case ForecastSupportUnavailable:
		return NewUnavailableForecastSupport(), nil
	case ForecastSupportEmpirical:
		return NewEmpiricalForecastSupport(support.count)
	case ForecastSupportAnalytic:
		return NewAnalyticForecastSupport(support.assumption)
	default:
		return ForecastSupport{}, errors.New("未知预测来源类型")
	}
}

// forecastCoerce 将有限数值转换至目标工厂，并把双精度下的负零规范化为正零。
func forecastCoerce(prototype, value num.Num, fieldName string) (num.Num, error) {
	normalized, err := forecastNormalizeNum(prototype, value, fieldName)
	if err != nil {
		return num.NaN(), err
	}
	if prototype.IsDouble() && normalized.IsZero() {
		return num.Double(0), nil
	}
	return normalized, nil
}

func forecastValidateMetadata(decisionIndex, horizon int) error {
	if decisionIndex < 0 {
		return errors.New("decisionIndex 必须大于等于零")
	}
	if horizon <= 0 {
		return errors.New("horizon 必须大于零")
	}
	return nil
}

// ForecastBuilder 验证并构建稳定的预测摘要。
type ForecastBuilder struct {
	decisionIndex, horizon int
	prototype              num.Num
	support                ForecastSupport
	mean, median, stddev   num.Num
	hasMean, hasMedian     bool
	hasStddev              bool
	quantiles              map[float64]num.Num
}

// NewForecastBuilder 创建稳定预测摘要的构建器。
func NewForecastBuilder(decisionIndex, horizon int, prototype num.Num, support ForecastSupport) (*ForecastBuilder, error) {
	if err := forecastValidateMetadata(decisionIndex, horizon); err != nil {
		return nil, err
	}
	normalized, err := forecastNormalizeSupport(support)
	if err != nil {
		return nil, err
	}
	if normalized.kind == ForecastSupportUnavailable {
		return nil, errors.New("稳定预测不能使用不可用来源")
	}
	return &ForecastBuilder{decisionIndex: decisionIndex, horizon: horizon, prototype: prototype, support: normalized}, nil
}

func (b *ForecastBuilder) Mean(value num.Num) *ForecastBuilder {
	b.mean, b.hasMean = value, true
	return b
}

func (b *ForecastBuilder) Median(value num.Num) *ForecastBuilder {
	b.median, b.hasMedian = value, true
	return b
}

func (b *ForecastBuilder) StandardDeviation(value num.Num) *ForecastBuilder {
	b.stddev, b.hasStddev = value, true
	return b
}

func (b *ForecastBuilder) Quantiles(values map[float64]num.Num) *ForecastBuilder {
	if values == nil {
		b.quantiles = nil
		return b
	}
	b.quantiles = make(map[float64]num.Num, len(values))
	maps.Copy(b.quantiles, values)
	return b
}

func forecastProbabilityOrder(left, right float64) int {
	if left < right {
		return -1
	}
	if left > right {
		return 1
	}
	leftBits, rightBits := math.Float64bits(left), math.Float64bits(right)
	if leftBits == rightBits {
		return 0
	}
	// 排序时将 -0.0 排在 +0.0 之前。
	if left == 0 && right == 0 {
		if math.Signbit(left) {
			return -1
		}
		return 1
	}
	return 0
}

func forecastValidateProbability(probability float64) error {
	if math.IsNaN(probability) || probability < 0 || probability > 1 {
		return errors.New("分位概率必须位于闭区间 [0, 1]")
	}
	return nil
}

// Build 返回通过工厂、单调性和离散度一致性校验的预测。
func (b *ForecastBuilder) Build() (Forecast, error) {
	if b == nil {
		return Forecast{}, errors.New("预测构建器不能为空")
	}
	if !b.hasMean || !b.hasMedian || !b.hasStddev {
		return Forecast{}, errors.New("预测必须同时提供均值、中位数和标准差")
	}
	mean, err := forecastCoerce(b.prototype, b.mean, "mean")
	if err != nil {
		return Forecast{}, err
	}
	median, err := forecastCoerce(b.prototype, b.median, "median")
	if err != nil {
		return Forecast{}, err
	}
	deviation, err := forecastCoerce(b.prototype, b.stddev, "standardDeviation")
	if err != nil {
		return Forecast{}, err
	}
	if deviation.Less(b.prototype.FromFloat(0)) {
		return Forecast{}, errors.New("standardDeviation 必须大于等于零")
	}
	type quantileEntry struct {
		probability float64
		value       num.Num
	}
	entries := make([]quantileEntry, 0, len(b.quantiles))
	for probability, value := range b.quantiles {
		if err := forecastValidateProbability(probability); err != nil {
			return Forecast{}, err
		}
		normalized, err := forecastCoerce(b.prototype, value, "quantile value")
		if err != nil {
			return Forecast{}, err
		}
		entries = append(entries, quantileEntry{probability, normalized})
	}
	slices.SortFunc(entries, func(left, right quantileEntry) int {
		return forecastProbabilityOrder(left.probability, right.probability)
	})
	quantiles := make(map[float64]num.Num, len(entries))
	var previous *num.Num
	for i := range entries {
		entry := entries[i]
		if previous != nil && entry.value.Less(*previous) {
			return Forecast{}, errors.New("分位数值必须非递减")
		}
		quantiles[entry.probability] = entry.value
		if entry.probability == .5 && !entry.value.Equal(median) {
			return Forecast{}, errors.New("中位数必须等于零点五分位")
		}
		if entry.probability < .5 && median.Less(entry.value) {
			return Forecast{}, errors.New("较低分位不得高于中位数")
		}
		if entry.probability > .5 && entry.value.Less(median) {
			return Forecast{}, errors.New("较高分位不得低于中位数")
		}
		copyValue := entry.value
		previous = &copyValue
	}
	singleValueSupport := b.support.kind == ForecastSupportEmpirical && b.support.count == 1
	if deviation.IsZero() || singleValueSupport {
		if !mean.Equal(median) {
			return Forecast{}, errors.New("零离散度预测必须只有一个位置值")
		}
		for _, value := range quantiles {
			if !value.Equal(mean) {
				return Forecast{}, errors.New("零离散度预测的分位必须等于位置值")
			}
		}
		if singleValueSupport && !deviation.IsZero() {
			return Forecast{}, errors.New("单样本经验预测的标准差必须为零")
		}
	}
	return Forecast{
		DecisionIndex:     b.decisionIndex,
		Horizon:           b.horizon,
		SampleCount:       b.support.Count(),
		Stable:            true,
		Mean:              mean,
		Median:            median,
		StandardDeviation: deviation,
		quantiles:         quantiles,
		support:           b.support,
	}, nil
}

func forecastMustBuild(builder *ForecastBuilder, err error) Forecast {
	if err != nil {
		panic(err)
	}
	value, err := builder.Build()
	if err != nil {
		panic(err)
	}
	return value
}

func forecastStableOrPanic(decisionIndex, horizon int, prototype num.Num, support ForecastSupport, mean, median, deviation num.Num, quantiles map[float64]num.Num) Forecast {
	builder, err := NewForecastBuilder(decisionIndex, horizon, prototype, support)
	if err != nil {
		panic(fmt.Sprintf("构造预测失败：%v", err))
	}
	return forecastMustBuild(builder.Mean(mean).Median(median).StandardDeviation(deviation).Quantiles(quantiles), nil)
}
