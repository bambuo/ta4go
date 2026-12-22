package ta

import (
	"math"

	"github.com/biuware/ta4go/num"
)

type LagSelection uint8

const (
	MaximumCorrelation LagSelection = iota
	MaximumAbsoluteCorrelation
)

type LagPoint struct {
	Lag, SampleCount int
	Correlation      num.Num
}
type LagProfile struct {
	Index, Period, MinimumLag, MaximumLag int
	Policy                                LagSelection
	Points                                []LagPoint
	BestLags                              []int
	Selected                              LagPoint
}

// LeadLag 保留原始输入，以便按需查看任一时点的完整滞后分布。
type LeadLag struct {
	Indicator
	first, second        Indicator
	period, lower, upper int
	policy               LagSelection
}

func lagWarmup(x, y Indicator, n, low, high int) int {
	checkPair(x, y, n)
	if low < n-math.MaxInt32 || high > math.MaxInt32-n || low > high {
		panic("滞后区间无效或超出索引范围")
	}
	return min(math.MaxInt32, max(x.unstable+max(high, 0), y.unstable+max(-low, 0))+n-1)
}

func lagPoint(x, y Indicator, n, i, lag int) LagPoint {
	p := LagPoint{Lag: lag, Correlation: num.NaN()}
	a, b := i+1-max(lag, 0), i+1+min(lag, 0)
	if a-n < x.unstable || b-n < y.unstable {
		return p
	}
	left, right := x.values[a-n:a], y.values[b-n:b]
	if !finitePair(left, right) {
		return p
	}
	p.SampleCount = n
	p.Correlation = scaledPearson(left, right)
	return p
}

// LaggedCorrelation 正滞后将第一个序列向历史方向移动，负滞后移动第二个序列。
func (x Indicator) LaggedCorrelation(y Indicator, n, lag int) Indicator {
	warm := lagWarmup(x, y, n, lag, lag)
	result := x.series.afterWarmup(warm, func(i int) num.Num { return lagPoint(x, y, n, i, lag).Correlation })
	return indicatorWithOrderedDescriptor(result, "LaggedCorrelationIndicator",
		[]ComponentParameter{{"barCount", n}, {"lag", lag}}, x.serializationChild(), y.serializationChild())
}

func (x Indicator) LeadLagCorrelation(y Indicator, n, low, high int, policy LagSelection) LeadLag {
	warm := lagWarmup(x, y, n, low, high)
	if high-low >= 1_000_000 || policy > MaximumAbsoluteCorrelation {
		panic("滞后候选过多或选择策略无效")
	}
	scan := LeadLag{first: x, second: y, period: n, lower: low, upper: high, policy: policy}
	policyName := "MAXIMUM_CORRELATION"
	if policy == MaximumAbsoluteCorrelation {
		policyName = "MAXIMUM_ABSOLUTE_CORRELATION"
	}
	scan.Indicator = indicatorWithOrderedDescriptor(x.series.afterWarmup(warm, func(i int) num.Num { return scan.scan(i, false).Selected.Correlation }),
		"LeadLagCorrelationIndicator", []ComponentParameter{{"barCount", n}, {"minimumLag", low}, {"maximumLag", high}, {"selectionPolicy", policyName}},
		x.serializationChild(), y.serializationChild())
	return scan
}

// Profile 允许预热期间查看已满足各自窗口要求的候选项。
func (l LeadLag) Profile(i int) LagProfile {
	if i < 0 || i >= l.series.Len() {
		panic("滞后分布索引越界")
	}
	return l.scan(i, true)
}

func (l LeadLag) scan(i int, details bool) LagProfile {
	profile := LagProfile{Index: i, Period: l.period, MinimumLag: l.lower, MaximumLag: l.upper, Policy: l.policy, Selected: LagPoint{Correlation: num.NaN()}}
	best := num.NaN()
	for lag := l.lower; lag <= l.upper; lag++ {
		p := lagPoint(l.first, l.second, l.period, i, lag)
		p.Correlation = p.Correlation.Max(num.Int(-1)).Min(num.Int(1))
		if details {
			profile.Points = append(profile.Points, p)
		}
		score := p.Correlation
		if score.IsNaN() {
			continue
		}
		if l.policy == MaximumAbsoluteCorrelation {
			score = score.Abs()
		}
		if best.IsNaN() || best.Less(score) {
			best = score
			profile.Selected = p
			profile.BestLags = profile.BestLags[:0]
		} else if !score.Equal(best) {
			continue
		}
		if details {
			profile.BestLags = append(profile.BestLags, lag)
		}
		// 候选按升序遍历，等距离时保留数值更小的滞后。
		old := profile.Selected.Lag
		if max(lag, -lag) < max(old, -old) {
			profile.Selected = p
		}
	}
	return profile
}
