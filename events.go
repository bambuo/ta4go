package ta

import (
	"math"
	"slices"

	"github.com/biuware/ta4go/num"
)

// EventMatch 的偏移为参考索引减去预测索引，正数表示提前预测。
type EventMatch struct{ Predicted, Reference int }

type EventSynchronizationResult struct {
	Start, End                                                   int
	Available                                                    bool
	Matches                                                      []EventMatch
	UnmatchedPredicted, UnmatchedReference                       []int
	Exact                                                        int
	Precision, Recall, F1                                        num.Num
	MeanSigned, MeanAbsolute, MedianSigned, MinSigned, MaxSigned num.Num
}

type EventWindow struct {
	Indicator
	predicted, reference Values[bool]
	size, lead, lag      int
}

func validateEvents(p, r Values[bool], lead, lag int) {
	if p.series == nil || p.series != r.series || lead < 0 || lag < 0 {
		panic("事件序列必须来自同一行情且提前与滞后容差不能为负")
	}
}

// EventSynchronization 仅对两个输入都已稳定的完整窗口计算 F1。
func EventSynchronization(p, r Values[bool], size, lead, lag int) EventWindow {
	validateEvents(p, r, lead, lag)
	if size < 1 || size > math.MaxInt32 {
		panic("事件窗口长度超出范围")
	}
	w := EventWindow{predicted: p, reference: r, size: size, lead: lead, lag: lag}
	warm := min(math.MaxInt32-size+1, max(p.unstable, r.unstable)) + size - 1
	w.Indicator = p.series.afterWarmup(warm, func(i int) num.Num {
		result, ok := matchWindow(p, r, i-size+1, i, lead, lag)
		if !ok {
			return num.NaN()
		}
		return result.F1
	})
	w.Indicator = indicatorWithOrderedDescriptor(w.Indicator, "EventSynchronizationIndicator", []ComponentParameter{
		{"barCount", size}, {"maxLeadBars", lead}, {"maxLagBars", lag},
	}, p.serializationChild(), r.serializationChild())
	return w
}

func unavailableEvents(start, end int) EventSynchronizationResult {
	n := num.NaN()
	return EventSynchronizationResult{Start: start, End: end, Precision: n, Recall: n, F1: n, MeanSigned: n, MeanAbsolute: n, MedianSigned: n, MinSigned: n, MaxSigned: n}
}

// Result 按需重建匹配明细，调用方修改结果不会影响后续查询。
func (w EventWindow) Result(i int) EventSynchronizationResult {
	start := max(i, math.MinInt32+w.size-1) - w.size + 1
	if i < w.unstable || i >= w.series.Len() {
		return unavailableEvents(start, i)
	}
	return SynchronizeEvents(w.predicted, w.reference, start, i, w.lead, w.lag)
}

// SynchronizeEvents 将指定的闭区间裁剪到两个输入共有的稳定区间。
func SynchronizeEvents(p, r Values[bool], start, end, lead, lag int) EventSynchronizationResult {
	validateEvents(p, r, lead, lag)
	a, b := max(start, p.unstable, r.unstable), min(end, p.series.Len()-1)
	if a > b {
		return unavailableEvents(start, end)
	}
	result, ok := matchWindow(p, r, a, b, lead, lag)
	if !ok {
		panic("事件匹配矩阵超过八百万个单元")
	}
	return result
}

type matchScore struct {
	total        int64
	pairs, worst int32
}

func (s matchScore) add(offset int) matchScore {
	d := max(offset, -offset)
	return matchScore{s.total + int64(d), s.pairs + 1, max(s.worst, int32(d))}
}
func (s matchScore) better(t matchScore) bool {
	if s.pairs != t.pairs {
		return s.pairs > t.pairs
	}
	if s.total != t.total {
		return s.total < t.total
	}
	return s.worst < t.worst
}

// 先最大化匹配数量，再最小化绝对偏移总和及最大绝对偏移。
func alignEvents(p, r []int, lead, lag int) ([]EventMatch, bool) {
	stride := len(r) + 1
	if len(p)+1 > 8_000_000/stride {
		return nil, false
	}
	if len(p) == 0 || len(r) == 0 {
		return nil, true
	}
	best := make([]matchScore, (len(p)+1)*stride)
	for i, predicted := range slices.Backward(p) {
		for j, reference := range slices.Backward(r) {
			k := i*stride + j
			s := best[k+stride]
			if t := best[k+1]; t.better(s) {
				s = t
			}
			if d := reference - predicted; d >= -lag && d <= lead {
				if t := best[k+stride+1].add(d); t.better(s) {
					s = t
				}
			}
			best[k] = s
		}
	}
	// 并列时按索引字典序重建，始终沿用全局最大偏移上限。
	matches := make([]EventMatch, 0, best[0].pairs)
	j := 0
	for i, index := range p {
		target := best[i*stride+j]
		if target.pairs == 0 {
			break
		}
		for k := j; k < len(r); k++ {
			d := r[k] - index
			if d > lead {
				break
			}
			if d < -lag {
				continue
			}
			s := best[(i+1)*stride+k+1].add(d)
			if s.pairs == target.pairs && s.total == target.total && s.worst <= best[0].worst {
				matches = append(matches, EventMatch{index, r[k]})
				j = k + 1
				break
			}
		}
	}
	if len(matches) != int(best[0].pairs) {
		panic("事件匹配路径与最优分数不一致")
	}
	return matches, true
}

func matchWindow(p, r Values[bool], start, end, lead, lag int) (EventSynchronizationResult, bool) {
	events := func(x Values[bool]) []int {
		var list []int
		for i := start; i <= end; i++ {
			if x.Value(i) {
				list = append(list, i)
			}
		}
		return list
	}
	a, b := events(p), events(r)
	out := unavailableEvents(start, end)
	matches, ok := alignEvents(a, b, lead, lag)
	if !ok {
		return out, false
	}
	out.Available = true
	out.Matches = matches
	if len(a)+len(b) == 0 {
		return out, true
	}
	number := p.series.Bar(start).Close.FromFloat
	count := number(float64(len(matches)))
	out.Precision = count.Div(number(float64(len(a))))
	out.Recall = count.Div(number(float64(len(b))))
	if len(matches) == 0 {
		out.UnmatchedPredicted, out.UnmatchedReference = a, b
		out.F1 = count
		return out, true
	}
	out.F1 = num.Int(2).Mul(out.Precision).Mul(out.Recall).Div(out.Precision.Add(out.Recall))
	offsets := make([]int, len(matches))
	var signed, absolute int64
	for i, m := range matches {
		for a[0] != m.Predicted {
			out.UnmatchedPredicted = append(out.UnmatchedPredicted, a[0])
			a = a[1:]
		}
		for b[0] != m.Reference {
			out.UnmatchedReference = append(out.UnmatchedReference, b[0])
			b = b[1:]
		}
		a, b = a[1:], b[1:]
		d := m.Reference - m.Predicted
		offsets[i] = d
		if d == 0 {
			out.Exact++
		}
		signed += int64(d)
		absolute += int64(max(d, -d))
	}
	out.UnmatchedPredicted = append(out.UnmatchedPredicted, a...)
	out.UnmatchedReference = append(out.UnmatchedReference, b...)
	slices.Sort(offsets)
	out.MeanSigned = number(float64(signed)).Div(count)
	out.MeanAbsolute = number(float64(absolute)).Div(count)
	out.MinSigned = number(float64(offsets[0]))
	out.MaxSigned = number(float64(offsets[len(offsets)-1]))
	out.MedianSigned = number(float64(offsets[len(offsets)/2]))
	if len(offsets)%2 == 0 {
		out.MedianSigned = out.MedianSigned.Add(number(float64(offsets[len(offsets)/2-1]))).Div(num.Int(2))
	}
	return out, true
}
