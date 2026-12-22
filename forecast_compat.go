package ta

import "github.com/biuware/ta4go/num"

type EWMADriftMode uint8

const (
	EWMADriftZero EWMADriftMode = iota
	EWMADriftRollingMean
)

// EWMAReturnForecastState 返回指数加权对数收益预测状态。输入必须是对数收益序列。
func EWMAReturnForecastState(logReturns Indicator, initializationBars int, decay float64, mode EWMADriftMode) Values[ReturnForecastState] {
	if mode > EWMADriftRollingMean {
		panic("指数加权收益预测的漂移模式无效")
	}
	return logReturns.EWMAReturnForecast(initializationBars, decay, mode == EWMADriftRollingMean)
}

// ForwardForecast 从有效且与当前索引和持有期一致的预测中提取单一数值。
func ForwardForecast(forecasts Values[Forecast], horizon int, resolver func(Forecast) num.Num) Indicator {
	checkPeriod(horizon)
	if resolver == nil {
		panic("预测转发需要数值解析函数")
	}
	result := forecasts.series.Map(forecasts.unstable, func(i int, _ Bar) num.Num {
		forecast := forecasts.Value(i)
		if !forecast.Stable || forecast.DecisionIndex != i || forecast.Horizon != horizon {
			return num.NaN()
		}
		value := resolver(forecast)
		if !finiteNumber(value) {
			return num.NaN()
		}
		return value
	})
	if forecasts.component != nil {
		result = indicatorWithOrderedDescriptor(result, "ForwardForecastIndicator", nil, forecasts.component)
	}
	return result
}

// PrecomputedForecast 将预测切片适配为预测序列，供 ForwardForecast 或报告逻辑使用。
func PrecomputedForecast(s *Series, unstable int, forecasts []Forecast) Values[Forecast] {
	if s == nil || unstable < 0 || len(forecasts) != s.Len() {
		panic("预测序列需要有效行情及非负预热长度")
	}
	return Values[Forecast]{series: s, values: forecasts, unstable: unstable}
}

// NewForecast 构造供自定义预测模型或报告使用的不可变预测快照。
func NewForecast(decisionIndex, horizon int, stable bool, mean, median, standardDeviation num.Num, quantiles map[float64]num.Num) Forecast {
	if err := forecastValidateMetadata(decisionIndex, horizon); err != nil {
		panic(err)
	}
	if !stable {
		return unstableForecast(decisionIndex, horizon)
	}
	support, err := NewAnalyticForecastSupport("external")
	if err != nil {
		panic(err)
	}
	builder, err := NewForecastBuilder(decisionIndex, horizon, mean, support)
	if err != nil {
		panic(err)
	}
	result, err := builder.Mean(mean).Median(median).StandardDeviation(standardDeviation).Quantiles(quantiles).Build()
	if err != nil {
		panic(err)
	}
	return result
}

// ForecastProjection 是带固定持有期的预测序列，可提取常用统计量和分位点。
type ForecastProjection struct {
	Forecasts Values[Forecast]
	Horizon   int
}

// ForecastProjectionIndicator 是带固定持有期的预测序列公共接口。
type ForecastProjectionIndicator interface {
	Value(index int) Forecast
	UnstableBars() int
	GetHorizon() int
	Series() *Series
}

// ReturnForecastProjectionIndicator 是保留收益率表示语义的预测投影接口。
type ReturnForecastProjectionIndicator interface {
	ForecastProjectionIndicator
	ReturnRepresentation() ReturnRepresentation
}

func newForecastProjection(forecasts Values[Forecast], horizon int) *ForecastProjection {
	if forecasts.series == nil || horizon < 1 {
		panic("预测投影需要有效行情和正的持有期")
	}
	return &ForecastProjection{Forecasts: forecasts, Horizon: horizon}
}

func (p *ForecastProjection) Value(index int) Forecast { return p.Forecasts.Value(index) }
func (p *ForecastProjection) UnstableBars() int        { return p.Forecasts.unstable }
func (p *ForecastProjection) GetHorizon() int          { return p.Horizon }
func (p *ForecastProjection) Series() *Series          { return p.Forecasts.series }

func (p *ForecastProjection) Forward(resolver func(Forecast) num.Num) Indicator {
	return ForwardForecast(p.Forecasts, p.Horizon, resolver)
}

func (p *ForecastProjection) Mean() Indicator {
	return p.Forward(func(f Forecast) num.Num { return f.Mean })
}
func (p *ForecastProjection) Median() Indicator {
	return p.Forward(func(f Forecast) num.Num { return f.Median })
}
func (p *ForecastProjection) StandardDeviation() Indicator {
	return p.Forward(func(f Forecast) num.Num { return f.StandardDeviation })
}
func (p *ForecastProjection) Quantile(probability float64) Indicator {
	if !(probability >= 0 && probability <= 1) {
		panic("分位概率必须在零和一之间")
	}
	return p.Forward(func(f Forecast) num.Num { return f.Quantile(probability) })
}

// PriceForecast 将运动学滤波状态传播到指定未来持有期。
func (k KinematicFilter) PriceForecast(horizon int) *ForecastProjection {
	return newForecastProjection(k.Forecast(horizon), horizon)
}

// PriceForecast 将已构造的价格预测序列封装为固定持有期投影。
func PrecomputedPriceForecast(s *Series, unstable, horizon int, forecasts []Forecast) *ForecastProjection {
	return newForecastProjection(PrecomputedForecast(s, unstable, forecasts), horizon)
}
