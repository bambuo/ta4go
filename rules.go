package ta

import (
	"slices"
	"sync/atomic"
	"time"

	"github.com/biuware/ta4go/num"
)

func Boolean(v bool) Rule { return func(int) bool { return v } }
func Fixed(indices ...int) Rule {
	selected := make(map[int]bool, len(indices))
	for _, i := range indices {
		selected[i] = true
	}
	return func(i int) bool { return selected[i] }
}

func (r Rule) Xor(other Rule) Rule { return func(i int) bool { return r(i) != other(i) } }

// JustOnce 仅在首次满足条件时返回真，每次回测应创建新的规则。
func (r Rule) JustOnce() Rule {
	var fired atomic.Bool
	return func(i int) bool { return !fired.Load() && r(i) && fired.CompareAndSwap(false, true) }
}

func Vote(required int, rules ...Rule) Rule {
	if required < 1 || required > len(rules) {
		panic("所需票数必须在 1 和规则总数之间")
	}
	rules = slices.Clone(rules)
	return func(i int) bool {
		votes := 0
		for _, rule := range rules {
			if rule(i) {
				votes++
				if votes >= required {
					return true
				}
			}
		}
		return false
	}
}

func (r Rule) AndWithin(other Rule, n int) Rule { return r.within(other, n, true) }
func (r Rule) OrWithin(other Rule, n int) Rule  { return r.within(other, n, false) }

func (r Rule) within(other Rule, n int, both bool) Rule {
	checkPeriod(n)
	return func(i int) bool {
		if i < n-1 {
			return false
		}
		a, b := false, false
		for j := i - n + 1; j <= i; j++ {
			a = a || r(j)
			b = b || other(j)
			if (a && b) || (!both && (a || b)) {
				return true
			}
		}
		return false
	}
}

// ChainLink 从上一个命中点向前搜索，包含命中点和回溯边界。
type ChainLink struct {
	Rule     Rule
	Lookback int
}

func (r Rule) Chain(links ...ChainLink) Rule {
	links = slices.Clone(links)
	return func(i int) bool {
		if !r(i) {
			return false
		}
		for _, link := range links {
			first := max(0, i-link.Lookback)
			for i >= first && !link.Rule(i) {
				i--
			}
			if i < first {
				return false
			}
		}
		return true
	}
}

func (x Indicator) compare(y Indicator, op func(num.Num, num.Num) bool) Rule {
	if x.series != y.series {
		panic("两个指标来自不同的行情序列")
	}
	return func(i int) bool { return op(x.Value(i), y.Value(i)) }
}
func (x Indicator) Under(y Indicator) Rule { return x.compare(y, num.Num.Less) }
func (x Indicator) Over(y Indicator) Rule  { return y.Under(x) }

// equalNumbers 判断数值相等：两个 NaN 相等，NaN 与有限数不等。
func equalNumbers(left, right num.Num) bool {
	return left.IsNaN() && right.IsNaN() || left.Equal(right)
}

func (x Indicator) Equal(y Indicator) Rule        { return x.compare(y, equalNumbers) }
func (x Indicator) UnderOrEqual(y Indicator) Rule { return x.compare(y, atMost) }
func (x Indicator) OverOrEqual(y Indicator) Rule  { return y.UnderOrEqual(x) }
func atMost(a, b num.Num) bool                    { return a.Less(b) || a.Equal(b) }
func (x Indicator) InPipe(upper, lower Indicator) Rule {
	return x.UnderOrEqual(upper).And(x.OverOrEqual(lower))
}
func (x Indicator) IsHighest(n int) Rule { return x.Equal(x.Highest(n)) }
func (x Indicator) IsLowest(n int) Rule  { return x.Equal(x.Lowest(n)) }

func (x Indicator) Previous(n int) Indicator {
	checkPeriod(n)
	result := x.series.Map(x.unstable+n, func(i int, _ Bar) num.Num {
		if i < n {
			return num.NaN()
		}
		return x.Value(i - n)
	})
	return indicatorWithOrderedDescriptor(result, "PreviousValueIndicator", []ComponentParameter{{"n", n}}, x.serializationChild())
}

// InSlope 比较相隔 n 根 K 线的差值。NaN 表示不设该侧边界。
func (x Indicator) InSlope(n int, low, high num.Num) Rule {
	prev := x.Previous(n)
	if low.IsNaN() && high.IsNaN() {
		return Boolean(false)
	}
	return func(i int) bool {
		diff := x.Value(i).Sub(prev.Value(i))
		return (low.IsNaN() || atMost(low, diff)) && (high.IsNaN() || atMost(diff, high))
	}
}

func (x Indicator) Rising(n int, strength float64) Rule  { return x.trend(n, strength, true) }
func (x Indicator) Falling(n int, strength float64) Rule { return x.trend(n, strength, false) }
func (x Indicator) trend(n int, strength float64, rising bool) Rule {
	checkPeriod(n)
	if strength >= 1 {
		strength = .99
	}
	counts := make([]int, len(x.values))
	for i := 1; i < len(counts); i++ {
		a, b := x.Value(i-1), x.Value(i)
		counts[i] = counts[i-1]
		if (rising && a.Less(b)) || (!rising && b.Less(a)) {
			counts[i]++
		}
	}
	return func(i int) bool { return float64(counts[i]-counts[max(0, i-n)])/float64(n) >= strength }
}

// DateTime 按 UTC 时间判断交易时段，默认采用 K 线开始时间。
type DateTime struct{ Values[time.Time] }

func (s *Series) DateTime() DateTime {
	return DateTime{s.MapValues(0, func(_ int, b Bar) time.Time { return b.End.Add(-b.Period).UTC() })}
}

func (x DateTime) Weekday(days ...time.Weekday) Rule {
	days = slices.Clone(days)
	return func(i int) bool { return slices.Contains(days, x.Value(i).UTC().Weekday()) }
}

func (x DateTime) Hour(hours ...int) Rule {
	hours = slices.Clone(hours)
	for _, h := range hours {
		if h < 0 || h >= 24 {
			panic("小时必须在 0 到 23 之间")
		}
	}
	return func(i int) bool { return slices.Contains(hours, x.Value(i).UTC().Hour()) }
}

func (x DateTime) Minute(minutes ...int) Rule {
	minutes = slices.Clone(minutes)
	for _, m := range minutes {
		if m < 0 || m >= 60 {
			panic("分钟必须在 0 到 59 之间")
		}
	}
	return func(i int) bool { return slices.Contains(minutes, x.Value(i).UTC().Minute()) }
}

// TimeRange 以 UTC 午夜后的秒数表示闭区间，跨日时分别提供两个区间。
type TimeRange struct{ From, To int }

func (x DateTime) InTime(ranges ...TimeRange) Rule {
	if len(ranges) == 0 {
		panic("至少需要一个时间区间")
	}
	ranges = slices.Clone(ranges)
	for _, r := range ranges {
		if r.From < 0 || r.To >= 86400 || r.To < r.From {
			panic("日内时间区间无效")
		}
	}
	return func(i int) bool {
		t := x.Value(i).UTC()
		second := t.Hour()*3600 + t.Minute()*60 + t.Second()
		for _, r := range ranges {
			if second >= r.From && (second < r.To || second == r.To && t.Nanosecond() == 0) {
				return true
			}
		}
		return false
	}
}
