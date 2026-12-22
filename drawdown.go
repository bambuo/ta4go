package ta

import "github.com/biuware/ta4go/num"

// Drawdown 的长度为首次出现最大跌幅时距前一峰值的根数。
type Drawdown struct {
	Amount num.Num
	Length int
}

func (c EquityCurve) MaximumDrawdown() Drawdown {
	return c.drawdown(c.CashFlow, num.Int(1), true)
}

func (c EquityCurve) MaximumAbsoluteDrawdown() Drawdown {
	return c.drawdown(c.CumulativePnL, num.Int(0), false)
}

func (c EquityCurve) drawdown(line Indicator, peak num.Num, relative bool) Drawdown {
	var result Drawdown
	high := c.First - 1
	for i := c.First; i <= c.Last; i++ {
		v := line.Value(i)
		if peak.Less(v) || i == c.First && peak.Equal(v) {
			peak, high = v, i
		}
		drop := peak.Sub(v)
		if relative {
			drop = drop.Div(peak)
		}
		if result.Amount.Less(drop) {
			result = Drawdown{drop, i - high}
		}
	}
	return result
}

func (c EquityCurve) ReturnOverMaxDrawdown(kind ReturnRepresentation) num.Num {
	var rate num.Num
	if c.Last >= c.First {
		rate = c.CashFlow.Value(c.Last).Sub(num.Int(1))
	}
	if drawdown := c.MaximumDrawdown().Amount; !drawdown.IsZero() {
		rate = rate.Div(drawdown)
	}
	return kind.FromRate(rate)
}
