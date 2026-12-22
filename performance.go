package ta

import "github.com/biuware/ta4go/num"

// PnL 汇总盈亏金额、平均值和比率，亏损为负数。
// Factor 用总开仓金额作为收益率分母。
type PnL struct {
	Total, Profit, Loss        num.Num
	AverageProfit, AverageLoss num.Num
	Ratio, Factor              num.Num
}

// Performance 汇总已平仓交易，按净盈亏统计胜负次数。
type Performance struct {
	Gross, Net                               PnL
	Wins, Losses, BreakEven, Positions, Bars int
	MaxProfit, MaxLoss                       num.Num
	MaxConsecutiveProfit, MaxConsecutiveLoss num.Num
	Expectancy                               num.Num
}

func (p *PnL) add(v num.Num) {
	p.Total = p.Total.Add(v)
	if v.Less(num.Num{}) {
		p.Loss = p.Loss.Add(v)
	} else {
		p.Profit = p.Profit.Add(v)
	}
}

func (p *PnL) finish(wins, losses int, basis num.Num) {
	if wins > 0 {
		p.AverageProfit = p.Profit.Div(num.Int(int64(wins)))
	}
	if losses > 0 {
		p.AverageLoss = p.Loss.Div(num.Int(int64(losses)))
	}
	if !p.AverageProfit.IsZero() {
		if p.AverageLoss.IsZero() {
			p.Ratio = num.Int(1)
		} else {
			p.Ratio = p.AverageProfit.Div(p.AverageLoss).Abs()
		}
	}
	p.Factor = p.Factor.FromFloat(1)
	if !basis.IsZero() {
		p.Factor = p.Factor.Add(p.Total.Div(basis))
	}
}

func (r Record) Performance() Performance {
	zero := r.numericPrototype().FromFloat(0)
	one := zero.FromFloat(1)
	result := Performance{
		Gross:                PnL{Total: zero, Profit: zero, Loss: zero, AverageProfit: zero, AverageLoss: zero, Ratio: zero, Factor: zero},
		Net:                  PnL{Total: zero, Profit: zero, Loss: zero, AverageProfit: zero, AverageLoss: zero, Ratio: zero, Factor: zero},
		MaxProfit:            zero,
		MaxLoss:              zero,
		Expectancy:           zero,
		MaxConsecutiveProfit: zero,
		MaxConsecutiveLoss:   zero,
	}
	var basis, winning, losing num.Num = zero, zero, zero
	result.Positions = len(r.Closed)
	for _, p := range r.Closed {
		result.Bars += p.Exit.Index - p.Entry.Index + 1
		basis = basis.Add(p.Entry.Value())
		net := p.Profit()
		result.Gross.add(p.GrossProfit())
		result.Net.add(net)
		switch {
		case zero.Less(net):
			result.Wins++
			winning, losing = winning.Add(net), zero
			result.MaxProfit = larger(result.MaxProfit, net)
			result.MaxConsecutiveProfit = larger(result.MaxConsecutiveProfit, winning)
		case net.Less(zero):
			result.Losses++
			winning, losing = zero, losing.Add(net)
			if net.Less(result.MaxLoss) {
				result.MaxLoss = net
			}
			if losing.Less(result.MaxConsecutiveLoss) {
				result.MaxConsecutiveLoss = losing
			}
		default:
			result.BreakEven++
			winning, losing = zero, zero
		}
	}
	result.Gross.finish(result.Wins, result.Losses, basis)
	result.Net.finish(result.Wins, result.Losses, basis)
	if result.Positions > 0 && !result.Net.Ratio.IsZero() {
		probability := num.Int(int64(result.Wins)).Div(num.Int(int64(result.Positions)))
		result.Expectancy = one.Add(result.Net.Ratio).Mul(probability).Sub(one)
	}
	return result
}

func (p Performance) ReturnOnCapital(capital num.Num) num.Num {
	if !(num.Num{}).Less(capital) {
		return num.NaN()
	}
	return capital.FromFloat(1).Add(p.Net.Total.Div(capital))
}
