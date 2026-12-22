package ta

import "github.com/biuware/ta4go/num"

// Criterion 根据行情与交易记录计算绩效，可用于基准对照和逐笔统计。
type Criterion func(*Series, Record) num.Num

// ReturnCriterion 明确标记实际收益的表示方式，供主动收益计算使用。
type ReturnCriterion struct {
	Calculate Criterion
	Kind      ReturnRepresentation
}

func NetReturnCriterion(kind ReturnRepresentation) ReturnCriterion {
	return ReturnCriterion{func(_ *Series, r Record) num.Num { return kind.FromTotal(r.NetReturn()) }, kind}
}

func GrossReturnCriterion(kind ReturnRepresentation) ReturnCriterion {
	return ReturnCriterion{func(_ *Series, r Record) num.Num { return kind.FromTotal(r.GrossReturn()) }, kind}
}

// ActiveReturn 把两种收益分别转换为小数收益率后再相减。
func (c ReturnCriterion) ActiveReturn(other ReturnCriterion, out ReturnRepresentation) Criterion {
	return func(s *Series, r Record) num.Num {
		x := c.Kind.Rate(c.Calculate(s, r))
		y := other.Kind.Rate(other.Calculate(s, r))
		return out.FromRate(x.Sub(y))
	}
}

// HoldBenchmark 在回测首尾收盘价各成交一次，默认做多一个单位。
type HoldBenchmark struct {
	Side   Side
	Amount num.Num
}

// Record 沿用原回测的费用模型，不套用策略本身的信号或滑点。
func (h HoldBenchmark) Record(s *Series, source Record) Record {
	if h.Side > Sell || h.Amount.IsNaN() || h.Amount.Less(num.Int(0)) {
		panic("持有基准的方向或数量无效")
	}
	first, last := source.bounds(s)
	var result Record
	if first > last {
		return result
	}
	if h.Amount.IsZero() {
		h.Amount = num.Int(1)
	}
	e := Execution{Fee: source.fee, Holding: source.holding}
	result.prototype = source.numericPrototype()
	result.fee, result.holding = e.Fee, e.Holding
	for _, trade := range []Trade{e.fill(first, s.Bar(first).Close, h.Amount, h.Side), e.fill(last, s.Bar(last).Close, h.Amount, Sell-h.Side)} {
		if err := result.apply(trade, FIFO, e.Holding); err != nil {
			panic("持有基准成交失败：" + err.Error())
		}
	}
	return result
}

func (h HoldBenchmark) Evaluate(c Criterion) Criterion {
	if c == nil {
		panic("持有基准需要绩效函数")
	}
	return func(s *Series, r Record) num.Num {
		if s.Len() == 0 {
			return num.Int(1)
		}
		return c(s, h.Record(s, r))
	}
}

func (h HoldBenchmark) ActiveReturn(c ReturnCriterion, out ReturnRepresentation) Criterion {
	compare := c.ActiveReturn(ReturnCriterion{h.Evaluate(c.Calculate), c.Kind}, out)
	return func(s *Series, r Record) num.Num {
		if s.Len() == 0 {
			return out.FromRate(num.Int(0))
		}
		return compare(s, r)
	}
}

// VersusReturn 对收益倍数先扣除本金；其他表示在其自身单位下比较。
func (h HoldBenchmark) VersusReturn(c ReturnCriterion, out ReturnRepresentation) Criterion {
	return h.compare(c.Calculate, c.Kind == MultiplicativeReturn, out)
}

// Versus 比较金额等普通指标，以基准绝对值为分母。
func (h HoldBenchmark) Versus(c Criterion, out ReturnRepresentation) Criterion {
	return h.compare(c, false, out)
}

func (h HoldBenchmark) compare(c Criterion, multiple bool, out ReturnRepresentation) Criterion {
	benchmark := h.Evaluate(c)
	return func(s *Series, r Record) num.Num {
		one := num.Int(1)
		if s.Len() == 0 {
			return one
		}
		x, y := c(s, r), benchmark(s, r)
		if multiple {
			x, y = x.Sub(one), y.Sub(one)
		}
		if y.IsZero() {
			return out.FromRate(num.Int(0))
		}
		var ratio num.Num
		if multiple {
			ratio = x.Sub(y).Div(y.Abs())
		} else if y.Less(num.Int(0)) {
			ratio = x.Div(y.Abs()).Add(one)
		} else {
			ratio = x.Div(y.Abs()).Sub(one)
		}
		return out.FromRate(ratio)
	}
}

// CriterionStats 的方差使用总体分母，均值取整段绩效除以已平仓数量。
type CriterionStats struct {
	Count                                                                          int
	Average, Variance, StandardDeviation, RelativeStandardDeviation, StandardError num.Num
}

func (c Criterion) Statistics(s *Series, r Record) CriterionStats {
	result := CriterionStats{Count: len(r.Closed)}
	if result.Count == 0 {
		return result
	}
	total := c(s, r)
	n := total.FromFloat(float64(result.Count))
	result.Average = total.Div(n)
	for _, p := range r.Closed {
		single := Record{Closed: []Position{p}, holding: r.holding, fee: r.fee, prototype: r.numericPrototype()}
		d := c(s, single).Sub(result.Average)
		result.Variance = result.Variance.Add(d.PowInt(2))
	}
	result.Variance = result.Variance.Div(n)
	result.StandardDeviation = result.Variance.Sqrt()
	result.RelativeStandardDeviation = result.StandardDeviation.Div(result.Average)
	result.StandardError = result.StandardDeviation.Div(n.Sqrt())
	return result
}

// SQN 当持仓数超过一百时可指定用于缩放的样本数，零表示使用实际数量。
func (stats CriterionStats) SQN(sampleCount int) num.Num {
	if stats.Count == 0 || stats.StandardDeviation.IsZero() {
		return num.Int(0)
	}
	n := stats.Count
	if n > 100 && sampleCount > 0 {
		n = sampleCount
	}
	return stats.Average.Div(stats.StandardDeviation).Mul(stats.Average.FromFloat(float64(n)).Sqrt())
}
