package ta

import (
	"errors"
	"fmt"

	"github.com/biuware/ta4go/num"
)

// PerformanceReport 是可比较的绩效报告接口。
type PerformanceReport interface {
	GetPerformanceMetric() num.Num
	CompareTo(other PerformanceReport) int
}

// BasePerformanceReport 保存总盈亏、盈亏百分比、总利润与总损失。
type BasePerformanceReport struct {
	TotalProfitLoss           num.Num
	TotalProfitLossPercentage num.Num
	TotalProfit               num.Num
	TotalLoss                 num.Num
}

func NewBasePerformanceReport(totalProfitLoss, totalProfitLossPercentage, totalProfit, totalLoss num.Num) BasePerformanceReport {
	return BasePerformanceReport{
		TotalProfitLoss: totalProfitLoss, TotalProfitLossPercentage: totalProfitLossPercentage,
		TotalProfit: totalProfit, TotalLoss: totalLoss,
	}
}

func basePerformanceReport(performance Performance) BasePerformanceReport {
	return BasePerformanceReport{
		TotalProfitLoss: performance.Net.Total, TotalProfitLossPercentage: performance.Net.Factor,
		TotalProfit: performance.Net.Profit, TotalLoss: performance.Net.Loss,
	}
}

// GetPerformanceMetric 返回用于默认比较的总盈亏。
func (r BasePerformanceReport) GetPerformanceMetric() num.Num { return r.TotalProfitLoss }

// CompareTo 依次比较总盈亏、盈亏百分比、总利润与总损失。
func (r BasePerformanceReport) CompareTo(other PerformanceReport) int {
	if other == nil {
		panic("不能与空绩效报告比较")
	}
	base, ok := other.(BasePerformanceReport)
	if !ok {
		if pointer, pointerOK := other.(*BasePerformanceReport); pointerOK && pointer != nil {
			base, ok = *pointer, true
		}
	}
	if !ok {
		panic(fmt.Sprintf("BasePerformanceReport 无法与 %T 比较", other))
	}
	for _, pair := range [][2]num.Num{
		{r.TotalProfitLoss, base.TotalProfitLoss},
		{r.TotalProfitLossPercentage, base.TotalProfitLossPercentage},
		{r.TotalProfit, base.TotalProfit},
		{r.TotalLoss, base.TotalLoss},
	} {
		if result := compareNumbers(pair[0], pair[1]); result != 0 {
			return result
		}
	}
	return 0
}

// PositionStatsReport 保存盈利、亏损与盈亏平衡的持仓数量。
type PositionStatsReport struct {
	ProfitCount    num.Num
	LossCount      num.Num
	BreakEvenCount num.Num
}

// ReportGenerator 根据策略、交易记录与行情生成结构化报告。
type ReportGenerator[T any] interface {
	Generate(strategy Strategy, record Record, series *Series) (T, error)
}

// PerformanceReportGenerator 根据交易记录生成基础绩效报告。
type PerformanceReportGenerator struct{}

func (PerformanceReportGenerator) Generate(_ Strategy, record Record, series *Series) (BasePerformanceReport, error) {
	if series == nil {
		return BasePerformanceReport{}, errors.New("绩效报告需要行情")
	}
	return basePerformanceReport(record.Performance()), nil
}

// PositionStatsReportGenerator 根据交易记录统计盈利、亏损和盈亏平衡持仓数。
type PositionStatsReportGenerator struct{}

func (PositionStatsReportGenerator) Generate(_ Strategy, record Record, series *Series) (PositionStatsReport, error) {
	if series == nil {
		return PositionStatsReport{}, errors.New("持仓统计报告需要行情")
	}
	performance := record.Performance()
	prototype := num.Int(0)
	if series.Len() > 0 {
		prototype = series.Bar(series.Len() - 1).Close
	}
	count := func(value int) num.Num {
		if series.Len() > 0 {
			if prototype.IsDouble() {
				return num.Double(float64(value))
			}
			return prototype.FromFloat(float64(value))
		}
		return num.Int(int64(value))
	}
	return PositionStatsReport{
		ProfitCount: count(performance.Wins), LossCount: count(performance.Losses),
		BreakEvenCount: count(performance.BreakEven),
	}, nil
}

// TradingStatementGenerator 组合绩效报告与持仓统计报告。
type TradingStatementGenerator struct {
	PerformanceReportGenerator   *PerformanceReportGenerator
	PositionStatsReportGenerator *PositionStatsReportGenerator
}

func NewTradingStatementGenerator() TradingStatementGenerator {
	return TradingStatementGenerator{&PerformanceReportGenerator{}, &PositionStatsReportGenerator{}}
}

func (g TradingStatementGenerator) Generate(strategy Strategy, record Record, series *Series) (TradingStatement, error) {
	performanceGenerator := PerformanceReportGenerator{}
	if g.PerformanceReportGenerator != nil {
		performanceGenerator = *g.PerformanceReportGenerator
	}
	positionGenerator := PositionStatsReportGenerator{}
	if g.PositionStatsReportGenerator != nil {
		positionGenerator = *g.PositionStatsReportGenerator
	}
	performanceReport, err := performanceGenerator.Generate(strategy, record, series)
	if err != nil {
		return TradingStatement{}, err
	}
	positionStats, err := positionGenerator.Generate(strategy, record, series)
	if err != nil {
		return TradingStatement{}, err
	}
	statement := record.Statement(strategy, nil)
	statement.PerformanceReport = performanceReport
	statement.PositionStats = positionStats
	return statement, nil
}
