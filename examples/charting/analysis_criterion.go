package charting

import (
	"strings"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// AnalysisCriterionIndicator 把绩效指标按时间可视化：
// 每根 K 线只用截至该索引的成交构造部分交易记录，再计算指标值。
type AnalysisCriterionIndicator struct {
	series    *ta.Series
	criterion ta.Criterion
	trades    []ta.Trade
	label     string
}

// RecordTrades 按原始顺序展开交易记录中的全部成交（含未平仓批次）。
func RecordTrades(record ta.Record) []ta.Trade {
	trades := make([]ta.Trade, 0, 2*len(record.Closed)+len(record.Lots))
	for _, position := range record.Closed {
		trades = append(trades, position.Entry, position.Exit)
	}
	for _, lot := range record.Lots {
		trades = append(trades, lot)
	}
	return trades
}

// NewAnalysisCriterionIndicator 构建逐根计算绩效指标的指标。
// criterionName 为指标名称，传入以 Criterion 结尾的名称时自动去掉后缀。
func NewAnalysisCriterionIndicator(series *ta.Series, criterion ta.Criterion, record ta.Record, criterionName string) *AnalysisCriterionIndicator {
	return &AnalysisCriterionIndicator{
		series:    series,
		criterion: criterion,
		trades:    RecordTrades(record),
		label:     criterionLabel(criterionName),
	}
}

// Value 返回截至该索引的部分交易记录的指标值。
func (x *AnalysisCriterionIndicator) Value(index int) num.Num {
	return x.criterion(x.series, partialRecord(x.trades, index))
}

// UnstableBars 返回预热长度，绩效指标按交易记录计算，没有不稳定 K 线。
func (x *AnalysisCriterionIndicator) UnstableBars() int { return 0 }

// Series 返回关联行情。
func (x *AnalysisCriterionIndicator) Series() *ta.Series { return x.series }

// String 返回指标标签。
func (x *AnalysisCriterionIndicator) String() string { return x.label }

// partialRecord 重放索引不大于 upTo 的成交，构成部分交易记录。
func partialRecord(trades []ta.Trade, upTo int) ta.Record {
	book := ta.Book{}
	for _, trade := range trades {
		if trade.Index > upTo {
			continue
		}
		if err := book.Apply(trade); err != nil {
			continue
		}
	}
	return book.Record()
}

// criterionLabel 按去后缀规则返回指标展示标签。
func criterionLabel(name string) string {
	if name == "" {
		return "Criterion"
	}
	if strings.HasSuffix(name, "Criterion") && len(name) > len("Criterion") {
		return name[:len(name)-len("Criterion")]
	}
	return name
}
