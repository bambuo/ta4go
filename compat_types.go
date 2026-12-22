package ta

import (
	"errors"
	"time"

	"github.com/biuware/ta4go/num"
)

// 以下别名保留原有的公共类型名称，行为分别由对应的 Go 主类型提供。
type BaseBar = Bar
type RealtimeBar = Bar
type BaseBarSeries = Series
type ConcurrentBarSeries = LiveSeries
type TradingRecord = Record
type BaseTradingRecord = Record
type LiveTradingRecord = Record
type TradeFill = Trade
type ExecutionFill = Trade
type LiveTrade = Trade
type SimulatedTrade = Trade
type OrderBookLevel = BookLevel
type ExecutionSide = Side
type ExecutionMatchPolicy = MatchPolicy
type PositionLedger = Book
type BarSeriesAggregator = BarAggregator
type BaseBarSeriesAggregator = DurationBarAggregator
type BaseTradingStatement = TradingStatement
type BaseOrderBook = OrderBook
type PositionSizer = Sizer
type TradeExecutionModel = Execution
type SlippageExecutionModel = Execution
type StopLimitExecutionModel = StopLimit
type ExitOnRunEndModel = Execution
type ProgressCompletion = func(int) error
type BacktestExecutionResult = BacktestResult
type TradingStatementExecutionResult = TradingStatement
type StrategyWalkForwardExecutionResult = StrategyWalkResult
type BacktestRuntimeReport = RuntimeSummary
type TimeLevel = PivotTimeLevel
type WalkForwardRuntimeReport = RuntimeSummary
type AdaptiveZigZagSwingDetector = AdaptiveZigZagElliottSwingDetector
type CompositeSwingDetector = ElliotCompositeSwingDetector
type FractalSwingDetector = FractalElliottSwingDetector
type MinMagnitudeSwingFilter = MinMagnitudeElliottSwingFilter
type ProminenceSwingDetector = ProminenceElliottSwingDetector
type SlopeChangeSwingDetector = SlopeChangeElliottSwingDetector
type SwingDetectorResult = ElliottSwingDetectorResult
type SwingPivotType = PivotType
type ZigZagSwingDetector = ZigZagElliottSwingDetector
type ElliottImpulsePhaseRule = Rule
type ElliottScenarioAlternationRule = Rule
type ElliottScenarioCompletionRule = Rule
type ElliottScenarioConfidenceRule = Rule
type ElliottScenarioDirectionRule = Rule
type ElliottScenarioInvalidationRule = Rule
type ElliottScenarioRiskRewardRule = Rule
type ElliottScenarioStopViolationRule = Rule
type ElliottScenarioTargetReachedRule = Rule
type ElliottScenarioTimeStopRule = Rule
type ElliottScenarioValidRule = Rule
type ElliottTrendBiasRule = Rule
type ProminenceSwingConfig = ProminenceConfig
type MonteCarloContext = ElliottMonteCarloContext
type NormalInverseGammaForecastMethod = ElliottNormalInverseGammaMethod

type TradeOnNextOpenModel struct{}
type TradeOnCurrentCloseModel struct{}

func NewNormalInverseGammaForecastMethod(priorMean, priorStrength, priorShape, priorScale float64) (*NormalInverseGammaForecastMethod, error) {
	return NewElliottNormalInverseGammaMethod(priorMean, priorStrength, priorShape, priorScale)
}
func NewEmpiricalNormalInverseGammaForecastMethod() *NormalInverseGammaForecastMethod {
	return NewElliottNormalInverseGammaEmpiricalMethod()
}

const (
	ExecutionSideBuy  = Buy
	ExecutionSideSell = Sell
)

// EquityCurveMode 指定净值曲线仅在平仓时更新还是逐根盯市。
type EquityCurveMode uint8

const (
	EquityMarkToMarket EquityCurveMode = iota
	EquityRealized
)

// OpenPositionHandling 指定分析时如何处理未平仓头寸。
type OpenPositionHandling uint8

const (
	OpenPositionMarkToMarket OpenPositionHandling = iota
	OpenPositionIgnore
)

// Annualization 指定比率保持每周期值或进行年化。
type Annualization uint8

const (
	PeriodicAnnualization Annualization = iota
	AnnualizedRatio
)

// NamedScoreFunction 为评分函数提供稳定名称。
type NamedScoreFunction[I, S any] interface {
	Name() string
	Score(I) S
}

// PerformanceIndicator 是交易记录衍生数值指标的公共接口。
type PerformanceIndicator interface {
	Value(int) num.Num
	UnstableBars() int
	GetEquityCurveMode() EquityCurveMode
	GetBaselineValue() num.Num
}

// InvestedInterval 标记开仓之后到平仓（含）之间的 K 线区间。
type InvestedInterval struct{ Values[bool] }

func NewInvestedInterval(series *Series, record Record, handling ...OpenPositionHandling) *InvestedInterval {
	if series == nil {
		panic("持仓区间需要有效行情")
	}
	selected := OpenPositionMarkToMarket
	if len(handling) > 1 {
		panic("未平仓处理方式最多指定一次")
	}
	if len(handling) == 1 {
		selected = handling[0]
	}
	if selected > OpenPositionIgnore {
		panic("未知的未平仓处理方式")
	}
	invested := make([]bool, series.Len())
	first, last := record.bounds(series)
	mark := func(entry, exit int) {
		for i := max(entry+1, first); i <= min(exit, last); i++ {
			invested[i] = true
		}
	}
	for _, position := range record.Closed {
		mark(position.Entry.Index, position.Exit.Index)
	}
	if selected == OpenPositionMarkToMarket {
		for _, entry := range record.openLots() {
			mark(entry.Index, last)
		}
	}
	return &InvestedInterval{series.MapValues(0, func(index int, _ Bar) bool { return invested[index] })}
}

// 前推研究中通用类型的别名。
type WalkForwardMetric[P, O any] = WalkMetric[P, O]
type WalkForwardObservation[P, O any] = Observation[P, O]
type WalkForwardRunResult[P, O any] = WalkForwardResult[P, O]
type WalkForwardCandidate[C any] = Candidate[C]
type WalkForwardLeaderboard[C, P, O any] = Leaderboard[C, P, O]
type WalkForwardExperimentManifest = ExperimentManifest
type WalkForwardObjective = WalkObjective
type WalkForwardSplitter func(*Series, WalkForwardConfig) []WalkForwardSplit

type AnchoredExpandingWalkForwardSplitter struct{}

func (AnchoredExpandingWalkForwardSplitter) Split(series *Series, config WalkForwardConfig) []WalkForwardSplit {
	return series.WalkForwardSplits(config)
}

type PredictionProvider[C, P any] interface {
	Predict(series *Series, decisionIndex int, context C) ([]RankedPrediction[P], error)
}

type OutcomeLabeler[P, O any] interface {
	Label(series *Series, decisionIndex, horizon int, prediction RankedPrediction[P]) (O, error)
}

// PositionRiskModel 根据行情与持仓计算初始风险金额。
type PositionRiskModel interface {
	Risk(series *Series, position Position) num.Num
}

// StopLossPositionRiskModel 按固定百分比或自定义止损价模型计算风险金额。
type StopLossPositionRiskModel struct {
	percent num.Num
	model   StopLossPriceModel
}

// ProcessCapabilityPositionSizer 在开仓索引按能力统计量阻尼基础仓位。
type ProcessCapabilityPositionSizer struct{ Sizer }

func NewProcessCapabilityPositionSizer(capability Indicator, baseAmount, controlLimit num.Num) *ProcessCapabilityPositionSizer {
	return &ProcessCapabilityPositionSizer{capability.CapabilitySize(baseAmount, controlLimit)}
}
func (s *ProcessCapabilityPositionSizer) Amount(context SizingContext) num.Num {
	return s.Sizer(context)
}

// BarSeriesManager 使用固定执行配置运行策略。
type BarSeriesManager struct{ Execution Execution }

func (m BarSeriesManager) Run(series *Series, strategy Strategy) (Record, error) {
	return series.Backtest(strategy, m.Execution)
}

// PercentRankIndicator 是滚动百分位排名的具名包装。
type PercentRankIndicator struct{ Indicator }

func NewPercentRankIndicator(source Indicator, period int) *PercentRankIndicator {
	return &PercentRankIndicator{source.PercentRank(period)}
}

// StreakIndicator 是连续同向计数的具名包装。
type StreakIndicator struct{ Indicator }

func NewStreakIndicator(source Indicator) *StreakIndicator { return &StreakIndicator{source.Streak()} }

type RealizedVolatilityIndicator struct{ Indicator }
type StandardizedReturnIndicator struct{ Indicator }
type TrendDecelerationIndicator struct{ Indicator }
type VolatilityExpansionIndicator struct{ Indicator }
type VolatilityOfVolatilityIndicator struct{ Indicator }

func NewRealizedVolatilityIndicator(source Indicator, barCount int) *RealizedVolatilityIndicator {
	return &RealizedVolatilityIndicator{source.RealizedVolatility(barCount)}
}
func NewSeriesRealizedVolatilityIndicator(series *Series, barCount int) *RealizedVolatilityIndicator {
	return &RealizedVolatilityIndicator{series.RealizedVolatility(barCount)}
}
func NewStandardizedReturnIndicator(source Indicator, barCount int) *StandardizedReturnIndicator {
	return &StandardizedReturnIndicator{source.StandardizedReturn(barCount)}
}
func NewTrendDecelerationIndicator(source Indicator, barCount int) *TrendDecelerationIndicator {
	return &TrendDecelerationIndicator{source.TrendDeceleration(barCount)}
}
func NewVolatilityExpansionIndicator(source Indicator, short, long int) *VolatilityExpansionIndicator {
	return &VolatilityExpansionIndicator{source.VolatilityExpansion(short, long)}
}
func NewVolatilityOfVolatilityIndicator(source Indicator, volatilityPeriod, barCount int) *VolatilityOfVolatilityIndicator {
	return &VolatilityOfVolatilityIndicator{source.VolatilityOfVolatility(volatilityPeriod, barCount)}
}

type DeMarkReversalIndicator struct{ Indicator }

func NewDeMarkReversalIndicator(pivot *PivotPointIndicator, level DeMarkLevel) *DeMarkReversalIndicator {
	return &DeMarkReversalIndicator{pivot.DeMarkReversal(level)}
}

// ForwardForecastIndicator 把预测分布按指定分位解析器投影为数值指标。
type ForwardForecastIndicator struct{ Indicator }

func NewForwardForecastIndicator(forecasts Values[Forecast], horizon int, resolver func(Forecast) num.Num) *ForwardForecastIndicator {
	return &ForwardForecastIndicator{ForwardForecast(forecasts, horizon, resolver)}
}

// SamplingFrequencyIndexes 是日历周期采样的辅助类型。
type SamplingFrequencyIndexes struct {
	Frequency SamplingFrequency
	Location  *time.Location
}

func NewSamplingFrequencyIndexes(frequency SamplingFrequency, location *time.Location) (*SamplingFrequencyIndexes, error) {
	if frequency >= SampleByTrade {
		return nil, errors.New("按交易采样需要交易记录")
	}
	if location == nil {
		location = time.UTC
	}
	return &SamplingFrequencyIndexes{Frequency: frequency, Location: location}, nil
}
func (s SamplingFrequencyIndexes) Sample(series *Series, anchorIndex, start, end int) []IndexPair {
	return series.SampleIndexes(s.Frequency, s.Location, anchorIndex, start, end)
}

func NewStopLossPositionRiskModel(percent num.Num) *StopLossPositionRiskModel {
	if !finiteNumber(percent) || percent.Less(percent.FromFloat(0)) || percent.IsZero() {
		panic("止损风险百分比必须为正的有限数")
	}
	return &StopLossPositionRiskModel{percent: percent}
}
func NewStopLossPositionRiskModelWith(model StopLossPriceModel) *StopLossPositionRiskModel {
	if model == nil {
		panic("止损价格模型不能为空")
	}
	return &StopLossPositionRiskModel{model: model}
}
func (m *StopLossPositionRiskModel) Risk(series *Series, position Position) num.Num {
	if series == nil {
		panic("风险模型需要有效行情")
	}
	if position.Entry.Amount.IsZero() || position.Entry.Amount.IsNaN() || position.Entry.Price.IsNaN() {
		return series.Bar(0).Close.FromFloat(0)
	}
	entry := position.Entry.NetPrice()
	var stop num.Num
	var ok bool
	if m.model != nil {
		stop, ok = m.model.StopPrice(series, position)
	} else {
		loss := m.percent.Mul(entry).Div(num.Int(100))
		if position.Entry.Side == Buy {
			stop = entry.Sub(loss)
		} else {
			stop = entry.Add(loss)
		}
		ok = true
	}
	if !ok || !finiteNumber(stop) || !finiteNumber(entry) {
		return entry.FromFloat(0)
	}
	return entry.Sub(stop).Abs().Mul(position.Entry.Amount.Abs())
}
