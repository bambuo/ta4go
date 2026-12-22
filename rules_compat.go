package ta

import "slices"

import "github.com/biuware/ta4go/num"

// BooleanIndicatorRule 直接采用逐根布尔指标作为规则。
func BooleanIndicatorRule(values Values[bool]) Rule {
	if values.series == nil {
		panic("布尔规则需要有效指标")
	}
	return func(i int) bool { return values.Value(i) }
}

// AndWithThreshold 在最近 threshold 根内寻找两个规则都曾成立的窗口。
func AndWithThreshold(rule1, rule2 Rule, threshold int) Rule {
	if rule1 == nil || rule2 == nil || threshold < 1 {
		panic("阈值与复合规则不能为空，且阈值必须为正")
	}
	return rule1.AndWithin(rule2, threshold)
}

// OrWithThreshold 在最近 threshold 根内寻找任一规则成立的窗口。
func OrWithThreshold(rule1, rule2 Rule, threshold int) Rule {
	if rule1 == nil || rule2 == nil || threshold < 1 {
		panic("阈值与复合规则不能为空，且阈值必须为正")
	}
	return rule1.OrWithin(rule2, threshold)
}

// IsEqualRule 判断指标与另一指标或常量是否数值相等。
func IsEqualRule(indicator Indicator, value any) Rule {
	return indicator.Equal(numericOperand(NumericIndicator{indicator}, value))
}

// InPipeRule 判断指标是否位于上下界之间。
func InPipeRule(indicator, upper, lower Indicator) Rule { return indicator.InPipe(upper, lower) }

// IsHighestRule 判断指标是否等于最近窗口最大值。
func IsHighestRule(indicator Indicator, barCount int) Rule { return indicator.IsHighest(barCount) }

// IsLowestRule 判断指标是否等于最近窗口最小值。
func IsLowestRule(indicator Indicator, barCount int) Rule { return indicator.IsLowest(barCount) }

func IsSlopeRule(indicator Indicator, barCount int, low, high num.Num) Rule {
	return indicator.InSlope(barCount, low, high)
}

// DayOfWeekRule 创建星期规则。未提供日期时永不命中。
func DayOfWeekRule(dateTime DateTime, days ...int) Rule {
	parsed := make([]int, 0, len(days))
	for _, day := range days {
		if day < 1 || day > 7 {
			panic("星期必须在 1 到 7 之间")
		}
		parsed = append(parsed, day)
	}
	return func(i int) bool {
		weekday := int(dateTime.Value(i).UTC().Weekday())
		if weekday == 0 {
			weekday = 7
		}
		return slices.Contains(parsed, weekday)
	}
}

func HourOfDayRule(dateTime DateTime, hours ...int) Rule { return dateTime.Hour(hours...) }
func MinuteOfHourRule(dateTime DateTime, minutes ...int) Rule {
	return dateTime.Minute(minutes...)
}
func TimeRangeRule(dateTime DateTime, ranges ...TimeRange) Rule {
	return dateTime.InTime(ranges...)
}

// MomentumStateRule 判断 MACDV 动量状态指标是否等于期望状态。
func MomentumStateRule(states Values[MACDVMomentumState], expected MACDVMomentumState) Rule {
	if states.series == nil {
		panic("动量状态规则需要有效指标")
	}
	return func(i int) bool { return states.Value(i) == expected }
}

// OpenPositionDurationRule 要求当前持仓已经持续至少指标指定的 K 线数。
func OpenPositionDurationRule(minimum Indicator) PositionRule { return minimum.OpenDuration() }

// OpenedPositionMinimumBarCountRule 要求开仓后经过至少 barCount 根 K 线。
func OpenedPositionMinimumBarCountRule(barCount int) PositionRule { return HeldFor(barCount) }

// LossTriggeredCooldownRule 在最近一笔相关亏损平仓后实施冷却。
func LossTriggeredCooldownRule(cooldown Indicator, reset Rule, side *Side) PositionRule {
	return cooldown.Cooldown(side, reset)
}

func requirePositiveDistance(value num.Num, name string) {
	if !num.Int(0).Less(value) {
		panic(name + " 必须为正数")
	}
}

// FixedAmountStopLossRule 按固定金额距离止损。
func FixedAmountStopLossRule(price Indicator, amount num.Num) PositionRule {
	requirePositiveDistance(amount, "止损金额")
	return price.Stop(Stop{Mode: StopLoss, Distance: amount})
}

func FixedAmountStopGainRule(price Indicator, amount num.Num) PositionRule {
	requirePositiveDistance(amount, "止盈金额")
	return price.Stop(Stop{Mode: StopGain, Distance: amount})
}

func TrailingFixedAmountStopLossRule(price Indicator, amount num.Num, lookback ...int) PositionRule {
	requirePositiveDistance(amount, "跟踪止损金额")
	count := 0
	if len(lookback) > 1 || len(lookback) == 1 && lookback[0] < 1 {
		panic("跟踪止损回溯窗口无效")
	}
	if len(lookback) == 1 && lookback[0] != int(^uint(0)>>1) {
		count = lookback[0]
	}
	return price.Stop(Stop{Mode: TrailingLoss, Distance: amount, Lookback: count})
}

func TrailingFixedAmountStopGainRule(price Indicator, amount num.Num, lookback ...int) PositionRule {
	requirePositiveDistance(amount, "跟踪止盈金额")
	count := 0
	if len(lookback) > 1 || len(lookback) == 1 && lookback[0] < 1 {
		panic("跟踪止盈回溯窗口无效")
	}
	if len(lookback) == 1 && lookback[0] != int(^uint(0)>>1) {
		count = lookback[0]
	}
	return price.Stop(Stop{Mode: TrailingGain, Distance: amount, Lookback: count})
}

func StopLossRule(price Indicator, percentage num.Num) PositionRule {
	if percentage.IsNaN() || percentage.Less(num.Int(0)) {
		panic("止损百分比不能为负")
	}
	return price.Stop(Stop{Mode: StopLoss, Distance: percentage, Percent: true})
}

func StopGainRule(price Indicator, percentage num.Num) PositionRule {
	if percentage.IsNaN() || percentage.Less(num.Int(0)) {
		panic("止盈百分比不能为负")
	}
	return price.Stop(Stop{Mode: StopGain, Distance: percentage, Percent: true})
}

func TrailingStopLossRule(price Indicator, percentage num.Num, lookback ...int) PositionRule {
	if percentage.IsNaN() || percentage.Less(num.Int(0)) {
		panic("跟踪止损百分比不能为负")
	}
	count := trailingLookback(lookback)
	return price.Stop(Stop{Mode: TrailingLoss, Distance: percentage, Percent: true, Lookback: count})
}

func TrailingStopGainRule(price Indicator, percentage num.Num, lookback ...int) PositionRule {
	if percentage.IsNaN() || percentage.Less(num.Int(0)) {
		panic("跟踪止盈百分比不能为负")
	}
	count := trailingLookback(lookback)
	return price.Stop(Stop{Mode: TrailingGain, Distance: percentage, Percent: true, Lookback: count})
}

func trailingLookback(values []int) int {
	if len(values) > 1 || len(values) == 1 && values[0] < 1 {
		panic("跟踪回溯窗口无效")
	}
	if len(values) == 1 && values[0] != int(^uint(0)>>1) {
		return values[0]
	}
	return 0
}

func VolatilityStopLossRule(price, volatility Indicator, coefficient num.Num, lookback ...int) PositionRule {
	requirePositiveDistance(coefficient, "波动率止损系数")
	return price.VolatilityStop(StopLoss, volatility, coefficient, trailingLookback(lookback))
}

func VolatilityStopGainRule(price, volatility Indicator, coefficient num.Num, lookback ...int) PositionRule {
	requirePositiveDistance(coefficient, "波动率止盈系数")
	return price.VolatilityStop(StopGain, volatility, coefficient, trailingLookback(lookback))
}

func VolatilityTrailingStopLossRule(price, volatility Indicator, coefficient num.Num, lookback ...int) PositionRule {
	requirePositiveDistance(coefficient, "波动率跟踪止损系数")
	return price.VolatilityStop(TrailingLoss, volatility, coefficient, trailingLookback(lookback))
}

func VolatilityTrailingStopGainRule(price, volatility Indicator, coefficient num.Num, lookback ...int) PositionRule {
	requirePositiveDistance(coefficient, "波动率跟踪止盈系数")
	return price.VolatilityStop(TrailingGain, volatility, coefficient, trailingLookback(lookback))
}

func AverageTrueRangeStopLossRule(price Indicator, atrPeriod int, coefficient num.Num) PositionRule {
	return VolatilityStopLossRule(price, price.series.ATR(atrPeriod), coefficient)
}

func AverageTrueRangeStopGainRule(price Indicator, atrPeriod int, coefficient num.Num) PositionRule {
	return VolatilityStopGainRule(price, price.series.ATR(atrPeriod), coefficient)
}

func AverageTrueRangeTrailingStopLossRule(price Indicator, atrPeriod int, coefficient num.Num, lookback ...int) PositionRule {
	return VolatilityTrailingStopLossRule(price, price.series.ATR(atrPeriod), coefficient, lookback...)
}

func AverageTrueRangeTrailingStopGainRule(price Indicator, atrPeriod int, coefficient num.Num, lookback ...int) PositionRule {
	return VolatilityTrailingStopGainRule(price, price.series.ATR(atrPeriod), coefficient, lookback...)
}

// OrderBookReadyRule 判断当前盘口是否同步并具有两侧所需深度。
func OrderBookReadyRule(books OrderBooks, requiredLevels int) Rule {
	return books.Ready(requiredLevels)
}
