package ta

import (
	"time"

	"github.com/biuware/ta4go/num"
)

// RatioSettings 的零值按每根 K 线采样，以 UTC 分组，空仓资金享有无风险收益。
type RatioSettings struct {
	Equity             EquitySettings
	Frequency          SamplingFrequency
	Zone               *time.Location
	AnnualRiskFreeRate num.Num
	CashEarnsZero      bool
}

// ExcessReturns 保存同一回测快照的净值、持仓区间和逐笔采样边界。
type ExcessReturns struct {
	Curve         EquityCurve
	Invested      Values[bool]
	trades        []IndexPair
	rate          num.Num
	cashEarnsZero bool
}

func (s *Series) ExcessReturns(r Record, cfg RatioSettings) ExcessReturns {
	if cfg.AnnualRiskFreeRate.IsNaN() {
		panic("无风险利率不能为非数值")
	}
	curve := s.Equity(r, cfg.Equity)
	result := ExcessReturns{Curve: curve, rate: cfg.AnnualRiskFreeRate, cashEarnsZero: cfg.CashEarnsZero}
	result.Invested = Values[bool]{series: s, values: make([]bool, s.Len())}
	ignore := cfg.Equity.IgnoreOpen || cfg.Equity.RealizedOnly
	add := func(entry, exit int) {
		if ignore && exit > curve.Last {
			return
		}
		a, b := max(entry, curve.First), min(exit, curve.Last)
		if b < a || entry < a && b == a {
			return
		}
		result.trades = append(result.trades, IndexPair{a, b})
		// 入场所在 K 线结束之后才开始承担持仓风险，平仓所在区间仍计入。
		for i := a + 1; i <= b; i++ {
			result.Invested.values[i] = true
		}
	}
	for _, p := range r.Closed {
		add(p.Entry.Index, p.Exit.Index)
	}
	if !ignore {
		for _, entry := range r.openLots() {
			add(entry.Index, curve.Last)
		}
	}
	return result
}

// Between 按各相邻收盘时刻的实际时长扣除无风险增长，再复合各段收益。
func (e ExcessReturns) Between(previous, current int) num.Num {
	if current <= previous {
		return num.Int(0)
	}
	flow := e.Curve.CashFlow
	if previous < 0 || current >= flow.series.Len() {
		panic("超额收益索引越界")
	}
	one := flow.Value(previous).FromFloat(1)
	growth := one
	for i := previous + 1; i <= current; i++ {
		a, b := flow.Value(i-1), flow.Value(i)
		if !e.cashEarnsZero && a.Equal(b) && !e.Invested.Value(i) {
			continue
		}
		if a.IsZero() {
			if !b.IsZero() {
				growth = one.FromFloat(0)
			}
			continue
		}
		change := b.Div(a)
		if !e.rate.IsZero() {
			years := flow.series.DeltaYears(i-1, i)
			if !years.IsZero() {
				benchmark := one.Add(e.rate).Pow(years)
				if !benchmark.IsZero() {
					change = change.Div(benchmark)
				}
			}
		}
		growth = growth.Mul(change)
	}
	return growth.Sub(one)
}

// Samples 按交易采样时保留平仓记录顺序，最后追加仍处于持仓状态的批次。
func (e ExcessReturns) Samples(freq SamplingFrequency, zone *time.Location) []ReturnSample {
	s := e.Curve.CashFlow.series
	pairs := e.trades
	if freq != SampleByTrade {
		pairs = s.SampleIndexes(freq, zone, e.Curve.First, e.Curve.First+1, e.Curve.Last)
	}
	samples := make([]ReturnSample, len(pairs))
	for i, p := range pairs {
		samples[i] = ReturnSample{e.Between(p.Previous, p.Current), s.DeltaYears(p.Previous, p.Current)}
	}
	return samples
}
