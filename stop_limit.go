package ta

import (
	"errors"

	"github.com/biuware/ta4go/num"
)

// StopLimit 指定触发价和限价相对基准价的偏移，
// 以及每根 K 线可参与的成交量比例。订单从信号的下一根 K 线起生效。
type StopLimit struct {
	Trigger, Limit, Participation num.Num
	MaxBars                       int
}

func (m StopLimit) validate() error {
	zero, one := num.Num{}, num.Int(1)
	if m.MaxBars < 1 || m.Trigger.IsNaN() || m.Trigger.Less(zero) || m.Limit.Less(m.Trigger) || !m.Limit.Less(one) ||
		!zero.Less(m.Participation) || one.Less(m.Participation) {
		return errors.New("止损限价单参数无效")
	}
	return nil
}

type RejectedOrder struct {
	Signal, Index     int
	Side              Side
	Requested, Filled num.Num
	Reason            string
}

type pendingOrder struct {
	signal                         int
	side                           Side
	requested, filled, stop, limit num.Num
	triggered                      bool
	fills                          []Trade
}

func offsetPrice(price, ratio num.Num, side Side) num.Num {
	one := num.Int(1)
	if side == Buy {
		return price.Mul(one.Add(ratio))
	}
	return price.Mul(one.Sub(ratio))
}

func (e Execution) submit(r *Record, pending *pendingOrder, i, last int, side Side, amount, price num.Num) *pendingOrder {
	if pending != nil || i == last {
		reason := "已有待处理的止损限价单，忽略本次信号"
		if pending == nil {
			reason = "无法确定止损限价单的基准 K 线"
			if e.Source == CurrentClose {
				reason = "无法确定止损限价单的生效 K 线"
			}
		}
		r.Rejected = append(r.Rejected, RejectedOrder{Signal: i, Index: i, Side: side, Requested: amount, Reason: reason})
		return pending
	}
	return &pendingOrder{signal: i, side: side, requested: amount, stop: offsetPrice(price, e.StopLimit.Trigger, side), limit: offsetPrice(price, e.StopLimit.Limit, side)}
}

func (o *pendingOrder) advance(e Execution, r *Record, i int, b Bar) (*pendingOrder, error) {
	buy := o.side == Buy
	if !o.triggered {
		if buy {
			o.triggered = !b.High.IsNaN() && !b.High.Less(o.stop)
		} else {
			o.triggered = !b.Low.IsNaN() && !o.stop.Less(b.Low)
		}
	}
	reachable := (buy && !b.Low.IsNaN() && !o.limit.Less(b.Low)) || (!buy && !b.High.IsNaN() && !b.High.Less(o.limit))
	if o.triggered && reachable {
		amount := o.requested.Sub(o.filled)
		if !b.Volume.IsNaN() {
			available := b.Volume.Mul(e.StopLimit.Participation)
			if available.Less(amount) {
				amount = available
			}
		}
		if (num.Num{}).Less(amount) {
			o.fills = append(o.fills, Trade{Time: b.End, Index: i, Price: o.limit, Amount: amount, Side: o.side})
			o.filled = o.filled.Add(amount)
		}
	}
	if !o.filled.Less(o.requested) || i-o.signal >= e.StopLimit.MaxBars {
		return nil, o.finish(e, r, i)
	}
	return o, nil
}

func (o *pendingOrder) finish(e Execution, r *Record, i int) error {
	// BaseTrade 按整单计算费用，再按各笔成交金额分摊。
	// 最后一笔成交承接十进制舍入的余差。
	if e.Fee != nil && len(o.fills) > 0 {
		var weight num.Num
		for _, fill := range o.fills {
			weight = weight.Add(fill.Value())
		}
		cost := e.Fee(weight.Div(o.filled), o.filled)
		if (num.Num{}).Less(cost) && !weight.IsZero() {
			remaining := cost
			for j := range o.fills {
				share := remaining
				if j < len(o.fills)-1 {
					share = cost.Mul(o.fills[j].Value()).Div(weight)
				}
				o.fills[j].Cost = share
				remaining = remaining.Sub(share)
			}
		}
	}
	for _, fill := range o.fills {
		if err := r.apply(fill, FIFO, e.Holding); err != nil {
			return err
		}
	}
	if o.filled.Less(o.requested) {
		r.Rejected = append(r.Rejected, RejectedOrder{Signal: o.signal, Index: i, Side: o.side, Requested: o.requested, Filled: o.filled, Reason: "止损限价单到期时未全部成交"})
	}
	return nil
}
