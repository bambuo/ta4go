package ta

import (
	"time"

	"github.com/biuware/ta4go/num"
)

// Rule 在第 i 根 K 线收盘时判断信号。
type Rule func(i int) bool

func (r Rule) And(other Rule) Rule { return func(i int) bool { return r(i) && other(i) } }

func (r Rule) Or(other Rule) Rule { return func(i int) bool { return r(i) || other(i) } }

func (r Rule) Not() Rule { return func(i int) bool { return !r(i) } }

func (x Indicator) CrossedUp(y Indicator) Rule {
	if x.series != y.series {
		panic("两个指标来自不同的行情序列")
	}
	boundary := max(x.unstable, y.unstable)
	return func(i int) bool {
		if i <= boundary || x.Value(i).Less(y.Value(i)) || x.Value(i).Equal(y.Value(i)) {
			return false
		}
		i--
		for i > boundary && x.Value(i).Equal(y.Value(i)) {
			i--
		}
		return x.Value(i).Less(y.Value(i))
	}
}

func (x Indicator) CrossedDown(y Indicator) Rule { return y.CrossedUp(x) }

// Strategy 分别指定空仓和持仓时的操作规则。
type Strategy struct {
	Name                string
	Entry, Exit         Rule
	EntryWhen, ExitWhen PositionRule
	Unstable            int
	StartingType        Side
	component           *ComponentDescriptor
}

// WithSerializationDescriptor 为策略附加可往返的描述符元数据。
func (s Strategy) WithSerializationDescriptor(descriptor *ComponentDescriptor) Strategy {
	s.component = descriptor
	return s
}

// SerializationDescriptor 返回策略的描述符元数据。
func (s Strategy) SerializationDescriptor() *ComponentDescriptor { return s.component }

// ShouldOperate 同时检查行情信号和持仓条件，未配置的一方不参与判断。
func (s Strategy) ShouldOperate(i int, r Record) bool {
	if i < s.Unstable {
		return false
	}
	signal, condition := s.Entry, s.EntryWhen
	if r.Open != nil {
		signal, condition = s.Exit, s.ExitWhen
	}
	return (signal != nil || condition != nil) && (signal == nil || signal(i)) && (condition == nil || condition(i, r))
}

// Side 表示成交方向，开仓方向为 Sell 时做空。
type Side uint8

const (
	Buy Side = iota
	Sell
)

// PriceSource 指定应用滑点前的基准价格来源。
type PriceSource uint8

const (
	NextOpen PriceSource = iota
	CurrentClose
)

// Trade 保存单笔成交，Cost 为该笔成交的总费用。
type Trade struct {
	Time                   time.Time
	Index                  int
	Price                  num.Num
	Side                   Side
	Amount, Cost           num.Num
	OrderID, CorrelationID string
	// holdingCosts 保存记录式持仓成本，随批次结转，不参与序列化。
	holdingCosts []RecordedHoldingCost
}

func (t Trade) Value() num.Num { return t.Price.Mul(t.Amount) }

func (t Trade) NetPrice() num.Num {
	if t.Cost.IsZero() {
		return t.Price
	}
	perUnit := t.Cost.Div(t.Amount)
	if t.Side == Sell {
		return t.Price.Sub(perUnit)
	}
	return t.Price.Add(perUnit)
}

// Position 表示已完成开仓和平仓的一笔持仓。
type Position struct {
	Entry, Exit Trade
	HoldingCost num.Num
}

func (p Position) GrossProfit() num.Num {
	if p.Entry.Side == Sell {
		return p.Entry.Value().Sub(p.Exit.Value())
	}
	return p.Exit.Value().Sub(p.Entry.Value())
}

func (p Position) Cost() num.Num   { return p.Entry.Cost.Add(p.Exit.Cost).Add(p.HoldingCost) }
func (p Position) Profit() num.Num { return p.GrossProfit().Sub(p.Cost()) }

func (p Position) GrossReturn() num.Num {
	ratio := p.Exit.Price.Div(p.Entry.Price)
	if p.Entry.Side == Buy {
		return ratio
	}
	one := num.Int(1)
	return one.Sub(ratio.Sub(one))
}

func (p Position) NetReturn() num.Num {
	one := num.Int(1)
	basis := p.Entry.NetPrice().Mul(p.Entry.Amount)
	if basis.IsZero() {
		return one
	}
	return p.Profit().Div(basis).Add(one)
}

// Record 将未平仓批次和已实现盈亏分开记录。
type Record struct {
	triggers        *triggerSessions
	recordedFees    num.Num
	hasRecordedFees bool
	prototype       num.Num
	// 保留回测边界和持仓成本模型，供逐根估值使用。
	window   *analysisWindow
	holding  HoldingCost
	fee      TransactionCost
	Lots     []Trade
	Rejected []RejectedOrder
	Closed   []Position
	Open     *Trade
}

// Run 默认在下一根开盘时以一个单位做多，费用为零。
func (s *Series) Run(strategy Strategy) Record {
	r, err := s.Backtest(strategy, Execution{})
	if err != nil {
		panic(err)
	}
	return r
}

// NetReturn 返回已平仓交易的复合收益倍数，1 表示持平。
func (r Record) NetReturn() num.Num {
	total := r.numericPrototype().FromFloat(1)
	for _, p := range r.Closed {
		total = total.Mul(p.NetReturn())
	}
	return total
}

func (r Record) GrossReturn() num.Num {
	total := r.numericPrototype().FromFloat(1)
	for _, p := range r.Closed {
		total = total.Mul(p.GrossReturn())
	}
	return total
}

// IsClosed 返回当前是否没有未平仓交易。
func (r Record) IsClosed() bool { return r.Open == nil }

// PositionCount 返回已平仓交易的数量。
func (r Record) PositionCount() int { return len(r.Closed) }

// RecordedTotalFees 返回按成交顺序累计的记录费用，未通过成交簿写入时汇总持仓费用。
func (r Record) RecordedTotalFees() num.Num {
	if r.hasRecordedFees {
		return r.recordedFees
	}
	total := r.numericPrototype().FromFloat(0)
	for _, position := range r.Closed {
		total = total.Add(position.Cost())
	}
	for _, lot := range r.Lots {
		total = total.Add(lot.Cost)
	}
	return total
}

// numericPrototype 返回记录所对应的数值工厂原型，保证双精度记录的空值也保持双精度类型。
func (r Record) numericPrototype() num.Num {
	if r.prototype.IsDouble() {
		return r.prototype
	}
	if r.Open != nil && r.Open.Price.IsDouble() {
		return r.Open.Price
	}
	for _, p := range r.Closed {
		if p.Entry.Price.IsDouble() || p.Exit.Price.IsDouble() {
			if p.Entry.Price.IsDouble() {
				return p.Entry.Price
			}
			return p.Exit.Price
		}
	}
	for _, lot := range r.Lots {
		if lot.Price.IsDouble() {
			return lot.Price
		}
	}
	return r.prototype
}
