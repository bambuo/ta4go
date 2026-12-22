package ta

import (
	"math"

	"github.com/biuware/ta4go/num"
)

// DrawdownSimulation 对平仓收益区块进行有放回抽样。Blocks 为零时使用实际平仓数量。
// 自定义 NextIndex 接受排他上界，未设置时按内置的确定性伪随机序列抽样。
type DrawdownSimulation struct {
	Iterations, Blocks int
	Seed               int64
	Equity             EquitySettings
	NextIndex          func(int) int
}

func DefaultDrawdownSimulation() DrawdownSimulation {
	return DrawdownSimulation{Iterations: 10000, Seed: 42}
}

type splitRandom uint64

func (r *splitRandom) index(bound int) int {
	n := uint32(bound)
	for {
		*r += 0x9e3779b97f4a7c15
		x := uint64(*r)
		x = (x ^ (x >> 33)) * 0x62a9d9ed799705f5
		x = (x ^ (x >> 28)) * 0xcb24d0a5c88c35b3
		v := uint32(x >> 32)
		if n&(n-1) == 0 {
			return int(v & (n - 1))
		}
		// 拒绝尾部不完整的一组，避免取模产生偏差。
		u := v >> 1
		if int32(u+n-1-u%n) >= 0 {
			return int(u % n)
		}
	}
}

// MonteCarloDrawdown 返回各条模拟路径的最大相对回撤统计。少于三个区块时返回实际回撤。
func (s *Series) MonteCarloDrawdown(r Record, cfg DrawdownSimulation) DistributionStats {
	if cfg.Iterations < 0 || cfg.Blocks < 0 || len(r.Closed) > math.MaxInt32 {
		panic("回撤模拟次数或区块数量无效")
	}
	curve := s.Equity(r, cfg.Equity)
	one := num.Int(1)
	blocks := make([][]num.Num, 0, len(r.Closed))
	for _, p := range r.Closed {
		first, last := max(p.Entry.Index, curve.First), min(p.Exit.Index, curve.Last)
		if last < first {
			continue
		}
		previous := one
		if first > curve.First {
			previous = curve.CashFlow.Value(first - 1)
		}
		block := make([]num.Num, 0, last-first+1)
		for i := first; i <= last; i++ {
			current := curve.CashFlow.Value(i)
			// 先减去本金再加回，保留两次运算各自产生的舍入结果。
			block = append(block, one.Add(current.Div(previous).Sub(one)))
			previous = current
		}
		blocks = append(blocks, block)
	}
	if len(blocks) < 3 {
		return summarizeValues([]num.Num{curve.MaximumDrawdown().Amount})
	}
	if cfg.Blocks == 0 {
		cfg.Blocks = len(blocks)
	}
	if cfg.NextIndex == nil {
		rng := splitRandom(cfg.Seed)
		cfg.NextIndex = rng.index
	}
	drops := make([]num.Num, cfg.Iterations)
	for i := range drops {
		equity, peak := one, one
		for range cfg.Blocks {
			index := cfg.NextIndex(len(blocks))
			if index < 0 || index >= len(blocks) {
				panic("回撤模拟的区块索引越界")
			}
			for _, factor := range blocks[index] {
				equity = equity.Mul(factor)
				if peak.Less(equity) {
					peak = equity
					continue
				}
				if d := peak.Sub(equity).Div(peak); drops[i].Less(d) {
					drops[i] = d
				}
			}
		}
	}
	return summarizeValues(drops)
}
