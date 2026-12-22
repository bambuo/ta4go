package ta

import (
	"errors"
	"math"
	"slices"

	"github.com/biuware/ta4go/num"
)

// EventInformationConfig 指定目标事件相对预测时点的闭区间。默认使用等宽分箱并裁剪不可用的历史。
type EventInformationConfig struct {
	StartOffset, EndOffset, Bins int
	EqualFrequency, Strict       bool
}
type EventInformationResult struct {
	Config                                                                                    EventInformationConfig
	MutualInformationNats, TargetEntropyNats, NormalizedMutualInformation, PositiveTargetRate num.Num
	SampleCount, PositiveTargetCount, EffectiveBins                                           int
}

func (c EventInformationConfig) validate() error {
	if c.StartOffset < 0 || c.EndOffset < c.StartOffset || c.EndOffset > math.MaxInt32 || c.Bins < 2 || c.Bins > 1000000 {
		return errors.New("事件目标区间或分箱数无效")
	}
	return nil
}

func (c EventInformationConfig) assign(values []num.Num) []int {
	bins := make([]int, len(values))
	if c.EqualFrequency {
		order := make([]int, len(values))
		for i := range order {
			order[i] = i
		}
		slices.SortFunc(order, func(i, j int) int { return compareNumbers(values[i], values[j]) })
		// 并列值必须分到同一箱，后续按剩余样本与剩余箱数重新估算箱宽。
		for i, b := 0, 0; i < len(order); b++ {
			remaining := c.Bins - b
			end := i + (len(order)-i+remaining-1)/remaining
			for end < len(order) && values[order[end]].Equal(values[order[end-1]]) {
				end++
			}
			for _, index := range order[i:end] {
				bins[index] = b
			}
			i = end
		}
		return bins
	}
	lo, hi := slices.MinFunc(values, compareNumbers), slices.MaxFunc(values, compareNumbers)
	span := hi.Sub(lo)
	if span.IsZero() {
		return bins
	}
	var scale num.Num
	if !finiteScore(span) {
		// 极大异号浮点数相减可能溢出，先用二的整数次幂缩放。
		_, exp := math.Frexp(max(math.Abs(lo.Float64()), math.Abs(hi.Float64())))
		scale = lo.FromFloat(math.Ldexp(1, 1-exp))
		lo = lo.Mul(scale)
		span = hi.Mul(scale).Sub(lo)
	}
	count := lo.FromFloat(float64(c.Bins))
	for i, v := range values {
		if !scale.IsZero() {
			v = v.Mul(scale)
		}
		bins[i] = min(c.Bins-1, max(0, int(v.Sub(lo).Div(span).Mul(count).Floor().Float64())))
	}
	return bins
}

// EventMutualInformation 将目标区间内至少出现一次事件的样本标记为正样本。
// 目标恒定时熵与互信息均为零，归一化互信息为 NaN。
func (x Indicator) EventMutualInformation(target Values[bool], first, last int, c EventInformationConfig) (EventInformationResult, error) {
	r := EventInformationResult{Config: c, MutualInformationNats: num.NaN(), TargetEntropyNats: num.NaN(), NormalizedMutualInformation: num.NaN(), PositiveTargetRate: num.NaN()}
	if err := c.validate(); err != nil {
		return r, err
	}
	if x.series == nil || x.series != target.series || first > last {
		return r, errors.New("事件序列来源或评估范围无效")
	}
	start := max(first, x.unstable, target.unstable-c.StartOffset)
	end := min(last, x.series.Len()-1)
	if c.Strict && (first != start || end != last || end-c.EndOffset < first) {
		return r, errors.New("可用历史不足以覆盖指定的事件窗口")
	}
	if start > end-c.EndOffset {
		return r, nil
	}
	n := end - c.EndOffset - start + 1
	width := c.EndOffset - c.StartOffset + 1
	if n > 2000000 || n+width > 10000000 {
		return r, nil
	}
	prefix := make([]int, n+width)
	for j := range len(prefix) - 1 {
		prefix[j+1] = prefix[j]
		if target.Value(start + c.StartOffset + j) {
			prefix[j+1]++
		}
	}
	r.SampleCount = n
	values := x.values[start : start+n]
	valid := true
	labels := make([]int, n)
	for i, v := range values {
		if !finiteScore(v) {
			valid = false
		}
		if prefix[i+width] > prefix[i] {
			labels[i] = 1
			r.PositiveTargetCount++
		}
	}
	proto := x.series.Bar(start).Close
	probability := func(k int) num.Num { return proto.FromFloat(float64(k)).Div(proto.FromFloat(float64(n))) }
	r.PositiveTargetRate = probability(r.PositiveTargetCount)
	if !valid {
		return r, nil
	}
	bins := c.assign(values)
	r.EffectiveBins = slices.Max(bins) + 1
	zero := proto.FromFloat(0)
	if r.PositiveTargetCount == 0 || r.PositiveTargetCount == n {
		r.MutualInformationNats, r.TargetEntropyNats = zero, zero
		return r, nil
	}
	joint := make([][2]int, r.EffectiveBins)
	for i, bin := range bins {
		joint[bin][labels[i]]++
	}
	targetRates := [2]num.Num{probability(n - r.PositiveTargetCount), r.PositiveTargetRate}
	info, cells := zero, 0
	for _, counts := range joint {
		for label, count := range counts {
			if count == 0 {
				continue
			}
			cells++
			p := probability(count)
			ratio := p.Div(probability(counts[0] + counts[1]).Mul(targetRates[label]))
			info = info.Add(p.Mul(ratio.Log()))
		}
	}
	tolerance := proto.FromFloat(1e-12).Mul(num.Int(int64(1 + cells)))
	if info.Less(zero) && !tolerance.Less(info.Abs()) {
		info = zero
	}
	positive := r.PositiveTargetRate
	negative := proto.FromFloat(1).Sub(positive)
	r.TargetEntropyNats = positive.Mul(positive.Log()).Add(negative.Mul(negative.Log())).Negate()
	r.MutualInformationNats = info.Min(r.TargetEntropyNats)
	r.NormalizedMutualInformation = r.MutualInformationNats.Div(r.TargetEntropyNats)
	return r, nil
}
