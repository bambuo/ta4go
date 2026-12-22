package ta

import (
	"maps"
	"slices"

	"github.com/biuware/ta4go/num"
)

func compareNumbers(a, b num.Num) int {
	if a.Less(b) {
		return -1
	}
	if b.Less(a) {
		return 1
	}
	return 0
}

// averageRanks 对相同数值分配平均名次，返回的秩仍按原时间顺序排列。
func averageRanks(values []num.Num) []num.Num {
	order := make([]int, len(values))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(i, j int) int { return compareNumbers(values[i], values[j]) })
	ranks := make([]num.Num, len(values))
	for i := 0; i < len(order); {
		end := i + 1
		for end < len(order) && values[order[i]].Equal(values[order[end]]) {
			end++
		}
		rank := values[0].FromFloat(float64(i + end + 1)).Div(num.Int(2))
		for _, j := range order[i:end] {
			ranks[j] = rank
		}
		i = end
	}
	return ranks
}

func (x Indicator) SpearmanRankCorrelation(y Indicator, n int) Indicator {
	result := x.paired(y, n, func(a, b []num.Num) num.Num { return scaledPearson(averageRanks(a), averageRanks(b)) })
	return indicatorWithOrderedDescriptor(result, "SpearmanRankCorrelationIndicator", []ComponentParameter{{"barCount", n}}, x.serializationChild(), y.serializationChild())
}

// KendallTau 使用 tau-b，两个维度同时并列的样本对不参与分母。
func (x Indicator) KendallTau(y Indicator, n int) Indicator {
	result := x.paired(y, n, func(a, b []num.Num) num.Num {
		var same, opposite, tieA, tieB int64
		for i := range a {
			for j := i + 1; j < n; j++ {
				u, v := compareNumbers(a[i], a[j]), compareNumbers(b[i], b[j])
				switch {
				case u == 0 && v == 0:
					continue
				case u == 0:
					tieA++
				case v == 0:
					tieB++
				case u == v:
					same++
				default:
					opposite++
				}
			}
		}
		number := func(v int64) num.Num { return a[0].FromFloat(float64(v)) }
		total := number(same).Add(number(opposite))
		denominator := total.Add(number(tieA)).Mul(total.Add(number(tieB))).Sqrt()
		return number(same).Sub(number(opposite)).Div(denominator)
	})
	return indicatorWithOrderedDescriptor(result, "KendallTauIndicator", []ComponentParameter{{"barCount", n}}, x.serializationChild(), y.serializationChild())
}

// 只保存距离矩阵的行均值和总均值，避免分配两份平方规模的矩阵。
func centeredDistance(values []num.Num) func(int, int) num.Num {
	size := num.Int(int64(len(values)))
	rows := make([]num.Num, len(values))
	var total num.Num
	for i, a := range values {
		var sum num.Num
		for _, b := range values {
			sum = sum.Add(a.Sub(b).Abs())
		}
		rows[i] = sum.Div(size)
		total = total.Add(sum)
	}
	mean := total.Div(size.Mul(size))
	return func(i, j int) num.Num { return values[i].Sub(values[j]).Abs().Sub(rows[i]).Sub(rows[j]).Add(mean) }
}

func (x Indicator) DistanceCorrelation(y Indicator, n int) Indicator {
	result := x.paired(y, n, func(a, b []num.Num) num.Num {
		left, right := centeredDistance(a), centeredDistance(b)
		var p pairedMoments
		for i := range n {
			for j := range n {
				p.add(left(i, j), right(i, j))
			}
		}
		size := num.Int(int64(n) * int64(n))
		denominator := p.xx.Div(size).Mul(p.yy.Div(size)).Sqrt()
		return p.xy.Div(size).Div(denominator).Max(num.Int(0)).Sqrt()
	})
	return indicatorWithOrderedDescriptor(result, "DistanceCorrelationIndicator", []ComponentParameter{{"barCount", n}}, x.serializationChild(), y.serializationChild())
}

type binRange struct{ lo, hi, width num.Num }

func binsOf(values []num.Num, count int) binRange {
	lo, hi := values[0], values[0]
	for _, v := range values[1:] {
		lo = lo.Min(v)
		hi = hi.Max(v)
	}
	return binRange{lo, hi, hi.Sub(lo).Div(num.Int(int64(count)))}
}
func (r binRange) index(v num.Num, count int) int {
	if !v.Less(r.hi) {
		return count - 1
	}
	return min(count-1, max(0, int(v.Sub(r.lo).Div(r.width).Floor().Float64())))
}

// MutualInformation 在两个独立的等宽分箱上计算自然对数互信息。
func (x Indicator) MutualInformation(y Indicator, n, bins int) Indicator {
	if bins < 2 || bins > 1<<31-1 {
		panic("分箱数量必须在 2 到 2147483647 之间")
	}
	// 同一窗口长度和频数对应的对数项可跨窗口复用。
	cache := make(map[[3]int]num.Num)
	result := x.paired(y, n, func(a, b []num.Num) num.Num {
		ra, rb := binsOf(a, bins), binsOf(b, bins)
		if ra.width.IsNaN() || rb.width.IsNaN() || ra.width.IsZero() && !ra.lo.Equal(ra.hi) || rb.width.IsZero() && !rb.lo.Equal(rb.hi) {
			return num.NaN()
		}
		if ra.lo.Equal(ra.hi) || rb.lo.Equal(rb.hi) {
			return a[0].FromFloat(0)
		}
		joint := map[int64]int{}
		left, right := map[int]int{}, map[int]int{}
		for j, v := range a {
			l, r := ra.index(v, bins), rb.index(b[j], bins)
			joint[int64(l)*int64(bins)+int64(r)]++
			left[l]++
			right[r]++
		}
		probability := func(k int) num.Num { return a[0].FromFloat(float64(k)).Div(num.Int(int64(n))) }
		var result num.Num
		// 排序后再累加，以固定十进制舍入顺序。
		for _, key := range slices.Sorted(maps.Keys(joint)) {
			freq := [3]int{joint[key], left[int(key/int64(bins))], right[int(key%int64(bins))]}
			term, ok := cache[freq]
			if !ok {
				p := probability(freq[0])
				ratio := p.Div(probability(freq[1]).Mul(probability(freq[2])))
				term = p.Mul(ratio.Log())
				cache[freq] = term
			}
			result = result.Add(term)
		}
		return result
	})
	return indicatorWithOrderedDescriptor(result, "MutualInformationIndicator", []ComponentParameter{{"barCount", n}, {"binCount", bins}}, x.serializationChild(), y.serializationChild())
}
