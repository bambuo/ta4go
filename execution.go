package ta

import (
	"errors"
	"fmt"

	"github.com/biuware/ta4go/num"
)

// TransactionCost 计算单笔交易费用。
type TransactionCost func(price, amount num.Num) num.Num

func LinearFee(rate num.Num) TransactionCost {
	return func(price, amount num.Num) num.Num { return rate.Mul(price).Mul(amount) }
}
func FixedFee(fee num.Num) TransactionCost {
	return func(_, _ num.Num) num.Num { return fee }
}

// HoldingCost 计算开仓至平仓期间的持仓成本。
type HoldingCost func(entry, exit Trade) num.Num
type BorrowingSide uint8

const (
	ShortOnly BorrowingSide = iota
	LongOnly
	BothSides
)

func LinearBorrowing(rate num.Num, side BorrowingSide) HoldingCost {
	return func(entry, exit Trade) num.Num {
		if (side == ShortOnly && entry.Side == Buy) || (side == LongOnly && entry.Side == Sell) {
			return num.Num{}
		}
		periods := num.Int(int64(exit.Index - entry.Index))
		return entry.Value().Mul(periods.Mul(rate))
	}
}

// Execution 配置回测。零值表示在下一根 K 线开盘时买入一个单位。
// PositionSize 优先于 Amount，ExitOnEnd 按期末原始收盘价平仓。
type Execution struct {
	StopLimit        *StopLimit
	Side             Side
	Source           PriceSource
	Slippage, Amount num.Num
	PositionSize     Sizer
	Fee              TransactionCost
	Holding          HoldingCost
	ExitOnEnd        bool
}

func (e Execution) fill(index int, price, amount num.Num, side Side) Trade {
	trade := Trade{Index: index, Price: price, Side: side, Amount: amount}
	if e.Fee != nil {
		trade.Cost = e.Fee(price, amount)
	} else if price.IsDouble() {
		trade.Cost = num.Double(0)
	} else if zero, err := num.ParsePrecision("0.0", price.Precision()); err == nil {
		trade.Cost = zero
	}
	return trade
}

func (s *Series) Backtest(strategy Strategy, e Execution) (Record, error) {
	return s.BacktestRange(strategy, e, 0, s.Len()-1)
}

// BacktestRange 将指定的闭区间裁剪到行情范围内。
// 成交价格不会取自区间结束之后的行情。
func (s *Series) BacktestRange(strategy Strategy, e Execution, first, last int) (Record, error) {
	var r Record
	if s.Len() > 0 {
		r.prototype = s.Bar(0).Close
	}
	one := num.Int(1)
	if e.Side > Sell || strategy.StartingType > Sell || e.Source > CurrentClose {
		return r, errors.New("交易方向或价格来源无效")
	}
	if strategy.StartingType == Sell {
		e.Side = Sell
	}
	if e.Slippage.Less(num.Num{}) || !e.Slippage.Less(one) {
		return r, errors.New("滑点比例必须在 [0,1) 内")
	}
	if e.Amount.IsZero() {
		e.Amount = one
	}
	if e.Amount.IsNaN() || e.Amount.Less(num.Num{}) {
		return r, errors.New("下单数量无效")
	}
	first, last = max(0, first), min(s.Len()-1, last)
	if first > last {
		return r, nil
	}
	if strategy.Entry == nil && strategy.EntryWhen == nil || strategy.Exit == nil && strategy.ExitWhen == nil {
		return r, errors.New("必须同时提供开仓和平仓规则")
	}
	r.window = &analysisWindow{first, last}
	r.holding = e.Holding
	r.fee = e.Fee
	var pending *pendingOrder
	if e.StopLimit != nil {
		if !e.Slippage.IsZero() {
			return r, errors.New("滑点模型和止损限价模型不能同时启用")
		}
		if err := e.StopLimit.validate(); err != nil {
			return r, err
		}
	}
	var sessions triggerSessions
	logger := currentExecutionLogger()
	strategyName := strategy.Name
	if strategyName == "" {
		strategyName = "BaseStrategy"
	}
	logger.Trace("Running strategy (indexes: {} -> {}): {} (starting with {})", first, last, strategyName, sideLogName(e.Side))
	for i := first; i <= last; i++ {
		if pending != nil {
			var err error
			pending, err = pending.advance(e, &r, i, s.Bar(i))
			if err != nil {
				return r, err
			}
		}
		entering := r.Open == nil
		evaluation := r
		evaluation.triggers = &sessions
		if !strategy.ShouldOperate(i, evaluation) {
			continue
		}
		index, price := i, s.Bar(i).Close
		if e.Source == NextOpen && i < last {
			index, price = i+1, s.Bar(i+1).Open
		}
		amount := e.Amount
		if entering && e.PositionSize != nil {
			entry, estimate := index, price
			if e.StopLimit != nil && i < last {
				entry, estimate = i+1, offsetPrice(price, e.StopLimit.Limit, e.Side)
			} else if e.Source == CurrentClose || i < last {
				estimate = offsetPrice(price, e.Slippage, e.Side)
			}
			amount = e.PositionSize(SizingContext{SignalIndex: i, EntryIndex: entry, EntryPrice: estimate, Side: e.Side, History: &Series{bars: s.bars[: i+1 : i+1]}, Record: r, Fee: e.Fee})
			if amount.IsZero() {
				logger.Debug("Skipping entry at index {} because the position sizer returned zero", i)
				continue
			}
			if amount.IsNaN() || amount.Less(num.Num{}) {
				return r, fmt.Errorf("第 %d 根 K 线的下单量无效", i)
			}
		}
		side := e.Side
		if !entering {
			amount = r.Open.Amount
			if side == Buy {
				side = Sell
			} else {
				side = Buy
			}
		}
		if e.StopLimit != nil {
			pending = e.submit(&r, pending, i, last, side, amount, price)
			continue
		}
		if e.Source == NextOpen && i == last {
			continue
		}
		price = offsetPrice(price, e.Slippage, side)
		if err := r.apply(e.fill(index, price, amount, side), FIFO, e.Holding); err != nil {
			return r, err
		}
	}
	if pending != nil {
		if err := pending.finish(e, &r, last); err != nil {
			return r, err
		}
	}
	if e.ExitOnEnd && r.Open != nil {
		side := Sell
		if r.Open.Side == Sell {
			side = Buy
		}
		exit := e.fill(last, s.Bar(last).Close, r.Open.Amount, side)
		if err := r.apply(exit, FIFO, e.Holding); err != nil {
			return r, err
		}
	}
	return r, nil
}
