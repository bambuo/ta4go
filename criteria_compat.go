package ta

import (
	"github.com/biuware/ta4go/num"
)

func criterionPrototype(s *Series, r Record) num.Num {
	if s != nil && s.Len() > 0 {
		return s.Bar(0).Close
	}
	return r.numericPrototype()
}

// ActiveReturnCriterion 把两个收益指标的数值转换为小数收益率后相减。
func ActiveReturnCriterion(primary, benchmark ReturnCriterion, out ReturnRepresentation) Criterion {
	return primary.ActiveReturn(benchmark, out)
}

// EnterAndHoldCriterion 用给定方向与数量运行持有基准，再计算指定绩效。
func EnterAndHoldCriterion(side Side, amount num.Num, criterion Criterion) Criterion {
	return HoldBenchmark{Side: side, Amount: amount}.Evaluate(criterion)
}

// ActiveReturnVersusEnterAndHoldCriterion 返回策略相对持有基准的主动收益。
func ActiveReturnVersusEnterAndHoldCriterion(primary ReturnCriterion, benchmark HoldBenchmark, out ReturnRepresentation) Criterion {
	return benchmark.ActiveReturn(primary, out)
}

// VersusEnterAndHoldCriterion 返回普通指标相对持有基准的表现。
func VersusEnterAndHoldCriterion(criterion Criterion, benchmark HoldBenchmark, out ReturnRepresentation) Criterion {
	return benchmark.Versus(criterion, out)
}

// VersusEnterAndHoldReturnCriterion 返回收益指标相对持有基准的表现。
func VersusEnterAndHoldReturnCriterion(criterion ReturnCriterion, benchmark HoldBenchmark, out ReturnRepresentation) Criterion {
	return benchmark.VersusReturn(criterion, out)
}

func pnlCriterion(selectValue func(Performance) num.Num) Criterion {
	return func(_ *Series, record Record) num.Num { return selectValue(record.Performance()) }
}

func pnlAmountCriterion(gross bool, selector func(PnL) num.Num) Criterion {
	return pnlCriterion(func(performance Performance) num.Num {
		if gross {
			return selector(performance.Gross)
		}
		return selector(performance.Net)
	})
}

func GrossProfitCriterion() Criterion {
	return pnlAmountCriterion(true, func(p PnL) num.Num { return p.Profit })
}
func GrossLossCriterion() Criterion {
	return pnlAmountCriterion(true, func(p PnL) num.Num { return p.Loss })
}
func GrossProfitLossCriterion() Criterion {
	return pnlAmountCriterion(true, func(p PnL) num.Num { return p.Total })
}
func GrossAverageProfitCriterion() Criterion {
	return pnlAmountCriterion(true, func(p PnL) num.Num { return p.AverageProfit })
}
func GrossAverageLossCriterion() Criterion {
	return pnlAmountCriterion(true, func(p PnL) num.Num { return p.AverageLoss })
}
func GrossProfitLossRatioCriterion() Criterion {
	return pnlAmountCriterion(true, func(p PnL) num.Num { return p.Ratio })
}
func NetProfitCriterion() Criterion {
	return pnlAmountCriterion(false, func(p PnL) num.Num { return p.Profit })
}
func NetLossCriterion() Criterion {
	return pnlAmountCriterion(false, func(p PnL) num.Num { return p.Loss })
}
func NetProfitLossCriterion() Criterion {
	return pnlAmountCriterion(false, func(p PnL) num.Num { return p.Total })
}
func NetAverageProfitCriterion() Criterion {
	return pnlAmountCriterion(false, func(p PnL) num.Num { return p.AverageProfit })
}
func NetAverageLossCriterion() Criterion {
	return pnlAmountCriterion(false, func(p PnL) num.Num { return p.AverageLoss })
}
func NetProfitLossRatioCriterion() Criterion {
	return pnlAmountCriterion(false, func(p PnL) num.Num { return p.Ratio })
}

func profitLossPercentageCriterion(gross bool, representation ReturnRepresentation) Criterion {
	return func(_ *Series, record Record) num.Num {
		performance := record.Performance()
		pnl := performance.Net
		if gross {
			pnl = performance.Gross
		}
		var basis num.Num
		for _, position := range record.Closed {
			basis = basis.Add(position.Entry.Value())
		}
		if basis.IsZero() {
			if representation == MultiplicativeReturn {
				return num.Int(1)
			}
			return num.Int(0)
		}
		return representation.FromTotal(pnl.Total.Div(basis).Add(basis.FromFloat(1)))
	}
}

func GrossProfitLossPercentageCriterion(representation ReturnRepresentation) Criterion {
	return profitLossPercentageCriterion(true, representation)
}
func NetProfitLossPercentageCriterion(representation ReturnRepresentation) Criterion {
	return profitLossPercentageCriterion(false, representation)
}

func MaxConsecutiveProfitCriterion() Criterion {
	return pnlCriterion(func(p Performance) num.Num { return p.MaxConsecutiveProfit })
}
func MaxConsecutiveLossCriterion() Criterion {
	return pnlCriterion(func(p Performance) num.Num { return p.MaxConsecutiveLoss })
}
func MaxPositionNetProfitCriterion() Criterion {
	return pnlCriterion(func(p Performance) num.Num { return p.MaxProfit })
}
func MaxPositionNetLossCriterion() Criterion {
	return pnlCriterion(func(p Performance) num.Num { return p.MaxLoss })
}

func NumberOfBarsCriterion() Criterion {
	return func(s *Series, r Record) num.Num {
		prototype := criterionPrototype(s, r)
		return elliottMonteCarloNumOfInt(prototype, int64(r.Performance().Bars))
	}
}
func NumberOfWinningPositionsCriterion() Criterion {
	return countedPerformance(func(p Performance) int { return p.Wins })
}
func NumberOfLosingPositionsCriterion() Criterion {
	return countedPerformance(func(p Performance) int { return p.Losses })
}
func NumberOfBreakEvenPositionsCriterion() Criterion {
	return countedPerformance(func(p Performance) int { return p.BreakEven })
}

func countedPerformance(count func(Performance) int) Criterion {
	return func(s *Series, record Record) num.Num {
		prototype := criterionPrototype(s, record)
		return elliottMonteCarloNumOfInt(prototype, int64(count(record.Performance())))
	}
}

// PositionStatusFilter 指定持仓数量统计包含的状态。
type PositionStatusFilter uint8

const (
	PositionsClosed PositionStatusFilter = iota
	PositionsOpen
	PositionsAll
)

func NumberOfPositionsCriterion(filter ...PositionStatusFilter) Criterion {
	selected := PositionsClosed
	if len(filter) > 1 {
		panic("持仓状态过滤只能指定一次")
	}
	if len(filter) == 1 {
		selected = filter[0]
	}
	if selected > PositionsAll {
		panic("持仓状态过滤无效")
	}
	return func(s *Series, record Record) num.Num {
		closed := len(record.Closed)
		open := len(record.openLots())
		prototype := criterionPrototype(s, record)
		switch selected {
		case PositionsOpen:
			return elliottMonteCarloNumOfInt(prototype, int64(open))
		case PositionsAll:
			return elliottMonteCarloNumOfInt(prototype, int64(closed+open))
		default:
			return elliottMonteCarloNumOfInt(prototype, int64(closed))
		}
	}
}

func NumberOfConsecutivePositionsCriterion(profitable bool) Criterion {
	return func(s *Series, record Record) num.Num {
		prototype := criterionPrototype(s, record)
		metrics := s.PositionMetrics(record, DecimalReturn)
		if profitable {
			return elliottMonteCarloNumOfInt(prototype, int64(metrics.ConsecutiveWins))
		}
		return elliottMonteCarloNumOfInt(prototype, int64(metrics.ConsecutiveLosses))
	}
}

func PositionsRatioCriterion(profitable bool, representation ReturnRepresentation) Criterion {
	return func(s *Series, record Record) num.Num {
		if len(record.Closed) == 0 {
			// 无平仓仓位时按 0 / 0 计算，Num 除法返回 NaN；不能把它折叠成零胜率。
			return num.NaN()
		}
		metrics := s.PositionMetrics(record, representation)
		if profitable {
			return metrics.WinRate
		}
		return metrics.LossRate
	}
}

func PositionDurationCriterion() Criterion {
	return func(s *Series, record Record) num.Num {
		return s.PositionMetrics(record, DecimalReturn).Duration.Mean
	}
}

func AverageReturnPerBarCriterion(representation ReturnRepresentation) Criterion {
	return func(s *Series, record Record) num.Num {
		return s.PositionMetrics(record, representation).AverageReturnPerBar
	}
}

func InPositionPercentageCriterion(representation ReturnRepresentation) Criterion {
	return func(s *Series, record Record) num.Num {
		return s.PositionMetrics(record, representation).InPosition
	}
}

func OpenPositionCostBasisCriterion() Criterion {
	return func(s *Series, record Record) num.Num {
		return s.PositionMetrics(record, DecimalReturn).OpenCostBasis
	}
}

func OpenPositionUnrealizedProfitCriterion() Criterion {
	return func(s *Series, record Record) num.Num {
		return s.PositionMetrics(record, DecimalReturn).UnrealizedProfit
	}
}

func ExpectancyCriterion() Criterion {
	return pnlCriterion(func(p Performance) num.Num { return p.Expectancy })
}

func SqnCriterion() Criterion {
	return func(s *Series, record Record) num.Num {
		return s.PositionMetrics(record, DecimalReturn).SQN
	}
}

func ReturnOnCapitalCriterion(capital num.Num) Criterion {
	return ReturnOnCapitalCriterionWith(MultiplicativeReturn, capital)
}

// ReturnOnCapitalCriterionWith 以指定收益表示返回净盈亏相对承诺资本的收益率。
// 收益率以 0 为基数计算，再按指定表示转换。
func ReturnOnCapitalCriterionWith(kind ReturnRepresentation, capital num.Num) Criterion {
	return func(_ *Series, record Record) num.Num {
		if !(num.Num{}).Less(capital) {
			return num.NaN()
		}
		return kind.FromRate(record.Performance().Net.Total.Div(capital))
	}
}

func TotalFeesCriterion() Criterion {
	return func(s *Series, record Record) num.Num {
		return s.PositionMetrics(record, DecimalReturn).TotalFees
	}
}
func CommissionsCriterion() Criterion {
	return func(s *Series, record Record) num.Num {
		return s.PositionMetrics(record, DecimalReturn).Commissions
	}
}
func CommissionsImpactPercentageCriterion(representation ReturnRepresentation) Criterion {
	return func(s *Series, record Record) num.Num {
		return s.PositionMetrics(record, representation).CommissionImpact
	}
}

func LinearTransactionCostCriterion(initialAmount, rate, fixed num.Num) Criterion {
	return func(_ *Series, record Record) num.Num {
		return record.LinearTransactionCost(initialAmount, rate, fixed)
	}
}

func ProcessCapabilityCriterion(lower num.Num, upper *num.Num) Criterion {
	return func(_ *Series, record Record) num.Num { return record.ProcessCapability(lower, upper) }
}

func ValueAtRiskCriterion(confidence float64, representation ReturnRepresentation, settings ...EquitySettings) Criterion {
	selected := EquitySettings{}
	if len(settings) > 1 {
		panic("权益曲线设置只能提供一个")
	}
	if len(settings) == 1 {
		selected = settings[0]
	}
	return func(s *Series, record Record) num.Num {
		return s.Equity(record, selected).TailRisk(confidence, representation).ValueAtRisk
	}
}

func ExpectedShortfallCriterion(confidence float64, representation ReturnRepresentation, settings ...EquitySettings) Criterion {
	selected := EquitySettings{}
	if len(settings) > 1 {
		panic("权益曲线设置只能提供一个")
	}
	if len(settings) == 1 {
		selected = settings[0]
	}
	return func(s *Series, record Record) num.Num {
		return s.Equity(record, selected).TailRisk(confidence, representation).ExpectedShortfall
	}
}

func OmegaRatioCriterion(threshold num.Num, representation ReturnRepresentation, settings ...EquitySettings) Criterion {
	selected := EquitySettings{}
	if len(settings) > 1 {
		panic("权益曲线设置只能提供一个")
	}
	if len(settings) == 1 {
		selected = settings[0]
	}
	return func(s *Series, record Record) num.Num {
		return s.Equity(record, selected).OmegaRatio(threshold, representation)
	}
}

func MaximumDrawdownCriterion(settings ...EquitySettings) Criterion {
	selected := EquitySettings{}
	if len(settings) > 1 {
		panic("权益曲线设置只能提供一个")
	}
	if len(settings) == 1 {
		selected = settings[0]
	}
	return func(s *Series, record Record) num.Num { return s.Equity(record, selected).MaximumDrawdown().Amount }
}

func MaximumAbsoluteDrawdownCriterion(settings ...EquitySettings) Criterion {
	selected := EquitySettings{}
	if len(settings) > 1 {
		panic("权益曲线设置只能提供一个")
	}
	if len(settings) == 1 {
		selected = settings[0]
	}
	return func(s *Series, record Record) num.Num {
		return s.Equity(record, selected).MaximumAbsoluteDrawdown().Amount
	}
}

func MaximumDrawdownBarLengthCriterion(settings ...EquitySettings) Criterion {
	selected := EquitySettings{}
	if len(settings) > 1 {
		panic("权益曲线设置只能提供一个")
	}
	if len(settings) == 1 {
		selected = settings[0]
	}
	return func(s *Series, record Record) num.Num {
		return elliottMonteCarloNumOfInt(criterionPrototype(s, record), int64(s.Equity(record, selected).MaximumDrawdown().Length))
	}
}

func ReturnOverMaxDrawdownCriterion(representation ReturnRepresentation, settings ...EquitySettings) Criterion {
	selected := EquitySettings{}
	if len(settings) > 1 {
		panic("权益曲线设置只能提供一个")
	}
	if len(settings) == 1 {
		selected = settings[0]
	}
	return func(s *Series, record Record) num.Num {
		return s.Equity(record, selected).ReturnOverMaxDrawdown(representation)
	}
}

func MonteCarloMaximumDrawdownCriterion(simulation ...DrawdownSimulation) Criterion {
	selected := DefaultDrawdownSimulation()
	if len(simulation) > 1 {
		panic("蒙特卡洛回撤配置只能提供一个")
	}
	if len(simulation) == 1 {
		selected = simulation[0]
	}
	return func(s *Series, record Record) num.Num {
		return s.MonteCarloDrawdown(record, selected).P95
	}
}

func CalmarRatioCriterion(representation ReturnRepresentation, settings ...EquitySettings) Criterion {
	selected := EquitySettings{}
	if len(settings) > 1 {
		panic("权益曲线设置只能提供一个")
	}
	if len(settings) == 1 {
		selected = settings[0]
	}
	return func(s *Series, record Record) num.Num {
		return s.Equity(record, selected).CalmarRatio(representation)
	}
}

func SharpeRatioCriterion(settings RatioSettings) Criterion {
	return func(s *Series, record Record) num.Num {
		adjusted := settings
		if s.Len() > 0 && settings.AnnualRiskFreeRate.IsDouble() != s.Bar(0).Close.IsDouble() {
			adjusted.AnnualRiskFreeRate = barNumFromFloat(s.Bar(0).Close, settings.AnnualRiskFreeRate.Float64())
		}
		return s.SharpeRatio(record, adjusted).Annualized
	}
}

func SortinoRatioCriterion(settings RatioSettings) Criterion {
	return func(s *Series, record Record) num.Num {
		adjusted := settings
		if s.Len() > 0 && settings.AnnualRiskFreeRate.IsDouble() != s.Bar(0).Close.IsDouble() {
			adjusted.AnnualRiskFreeRate = barNumFromFloat(s.Bar(0).Close, settings.AnnualRiskFreeRate.Float64())
		}
		return s.SortinoRatio(record, adjusted).Annualized
	}
}

func VarianceCriterion(criterion Criterion) Criterion {
	return func(s *Series, record Record) num.Num { return criterion.Statistics(s, record).Variance }
}
func StandardDeviationCriterion(criterion Criterion) Criterion {
	return func(s *Series, record Record) num.Num { return criterion.Statistics(s, record).StandardDeviation }
}
func StandardErrorCriterion(criterion Criterion) Criterion {
	return func(s *Series, record Record) num.Num { return criterion.Statistics(s, record).StandardError }
}
func RelativeStandardDeviationCriterion(criterion Criterion) Criterion {
	return func(s *Series, record Record) num.Num {
		return criterion.Statistics(s, record).RelativeStandardDeviation
	}
}
func AverageCriterion(criterion Criterion) Criterion {
	return func(s *Series, record Record) num.Num { return criterion.Statistics(s, record).Average }
}

// RMultipleCriterion 对每笔平仓持仓计算盈亏风险倍数后取平均。
func RMultipleCriterion(model PositionRisk) Criterion {
	return func(_ *Series, record Record) num.Num { return record.RMultiple(model) }
}
