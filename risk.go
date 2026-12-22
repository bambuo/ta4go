package ta

import (
	"slices"

	"github.com/biuware/ta4go/num"
)

// PositionRule 根据当前行情索引和只读交易记录判断条件。
type PositionRule func(i int, r Record) bool

func (x PositionRule) And(y PositionRule) PositionRule {
	return func(i int, r Record) bool { return x(i, r) && y(i, r) }
}
func (x PositionRule) Or(y PositionRule) PositionRule {
	return func(i int, r Record) bool { return x(i, r) || y(i, r) }
}
func (x PositionRule) Not() PositionRule {
	return func(i int, r Record) bool { return !x(i, r) }
}

func WaitFor(side Side, bars int) PositionRule {
	if bars < 0 || side > Sell {
		panic("等待周期或交易方向无效")
	}
	return func(i int, r Record) bool {
		if r.Open != nil && r.Open.Side == side {
			return i-r.Open.Index >= bars
		}
		for _, p := range slices.Backward(r.Closed) {
			if p.Exit.Side == side {
				return i-p.Exit.Index >= bars
			}
			if p.Entry.Side == side {
				return i-p.Entry.Index >= bars
			}
		}
		return false
	}
}

func HeldFor(n int) PositionRule {
	checkPeriod(n)
	return func(i int, r Record) bool { return r.Open != nil && i-r.Open.Index >= n }
}

func (x Indicator) OpenDuration() PositionRule {
	return func(i int, r Record) bool {
		return r.Open != nil && i > r.Open.Index && atMost(x.Value(i), num.Int(int64(i-r.Open.Index)))
	}
}

// Cooldown 在最近一笔亏损平仓后暂停交易，允许按开仓方向过滤或由规则提前解除。
func (x Indicator) Cooldown(side *Side, reset Rule) PositionRule {
	return func(i int, r Record) bool {
		for _, p := range slices.Backward(r.Closed) {
			if side != nil && p.Entry.Side != *side {
				continue
			}
			if !p.Profit().Less(num.Num{}) || reset != nil && reset(i) {
				return true
			}
			return i >= p.Exit.Index && atMost(x.Value(i), num.Int(int64(i-p.Exit.Index)))
		}
		return true
	}
}

func (x Indicator) RiskReward(stop, target Indicator, side Side, minimum num.Num) Rule {
	if x.series != stop.series || x.series != target.series || side > Sell {
		panic("盈亏比规则参数无效")
	}
	return func(i int) bool {
		price, low, high := x.Value(i), stop.Value(i), target.Value(i)
		if side == Sell {
			low, high = high, low
		}
		if !low.Less(price) || !price.Less(high) {
			return false
		}
		risk, reward := price.Sub(low), high.Sub(price)
		if side == Sell {
			risk, reward = reward, risk
		}
		return atMost(minimum, reward.Div(risk))
	}
}

// StopMode 指定止损、止盈或跟踪模式。
type StopMode uint8

const (
	StopLoss StopMode = iota
	StopGain
	TrailingLoss
	TrailingGain
)

// Stop 的百分数以 15 表示 15%。跟踪窗口为零时从开仓开始计算。
type Stop struct {
	Mode     StopMode
	Distance num.Num
	Percent  bool
	Lookback int
}

func (s Stop) target(base, distance num.Num, above bool) num.Num {
	if s.Percent {
		factor := hundred.Sub(distance)
		if above {
			factor = hundred.Add(distance)
		}
		return base.Mul(factor.Div(hundred))
	}
	if above {
		return base.Add(distance)
	}
	return base.Sub(distance)
}

func (x Indicator) Stop(config Stop) PositionRule { return x.stop(config, nil) }

// VolatilityStop 按当前波动指标乘以系数确定止损或止盈距离。
func (x Indicator) VolatilityStop(mode StopMode, volatility Indicator, multiplier num.Num, lookback int) PositionRule {
	if x.series != volatility.series {
		panic("波动指标和价格必须来自同一行情序列")
	}
	return x.stop(Stop{Mode: mode, Distance: multiplier, Lookback: lookback}, &volatility)
}

func (x Indicator) stop(config Stop, volatility *Indicator) PositionRule {
	if config.Mode > TrailingGain || config.Lookback < 0 || config.Distance.IsNaN() || config.Distance.Less(num.Num{}) {
		panic("止损或止盈参数无效")
	}
	return func(i int, r Record) bool {
		if r.Open == nil || i < r.Open.Index {
			return false
		}
		entry, current := r.Open.NetPrice(), x.Value(i)
		long := r.Open.Side == Buy
		distance := config.Distance
		if volatility != nil {
			distance = volatility.Value(i).Mul(distance)
		}
		if distance.IsNaN() || distance.Less(num.Int(0)) || entry.IsNaN() || current.IsNaN() {
			return false
		}
		base := entry
		if config.Mode == TrailingLoss || config.Mode == TrailingGain {
			start := r.Open.Index
			if config.Lookback > 0 {
				start = max(start, i-config.Lookback+1)
			}
			base = current
			for _, price := range x.values[start:i] {
				if long && base.Less(price) || !long && price.Less(base) {
					base = price
				}
			}
			if config.Mode == TrailingGain {
				activation := config.target(entry, distance, long)
				if long && base.Less(activation) || !long && activation.Less(base) {
					return false
				}
			}
			if volatility != nil && (long && base.Less(entry) || !long && entry.Less(base)) {
				base = entry
			}
		}
		above := (config.Mode == StopGain) == long
		threshold := config.target(base, distance, above)
		if above {
			return atMost(threshold, current)
		}
		return atMost(current, threshold)
	}
}
