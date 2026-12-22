package ta

import (
	"math"

	"github.com/biuware/ta4go/num"
)

// EntryEdge 以基点衡量入场优势。仅当持有期已结束时才纳入该信号。
// 信号窗口按有效信号次数计，基准窗口按行情根数计，二者可覆盖不同的时间段。
func (x Indicator) EntryEdge(signals Values[bool], side Side, horizon, lookback int) Indicator {
	checkPeriod(horizon)
	checkPeriod(lookback)
	if x.series != signals.series || side > Sell {
		panic("入场信号必须来自相同行情并指定有效方向")
	}
	warm := max(x.unstable, signals.unstable) + horizon
	returns := make([]float64, x.series.Len())
	queue := make([]float64, min(x.series.Len(), lookback))
	head, count, valid, updates := 0, 0, 0, lookback
	var base, total float64
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	return x.series.Map(warm, func(i int, b Bar) num.Num {
		j := i - horizon
		if j < signals.unstable {
			return num.NaN()
		}
		entry := x.Value(j)
		v := x.Value(i).Sub(entry).Div(entry).Mul(entry.FromFloat(10000)).Float64()
		if side == Sell {
			v = -v
		}
		returns[j] = v
		prevBase, prevTotal := base, total
		if j-signals.unstable >= lookback {
			if old := returns[j-lookback]; finite(old) {
				base -= old
				valid--
			}
		}
		if finite(v) {
			base += v
			valid++
			if signals.Value(j) {
				if count == lookback {
					total -= queue[head]
					head = (head + 1) % len(queue)
					count--
				}
				queue[(head+count)%len(queue)] = v
				count++
				total += v
			}
		}
		if i < warm || valid == 0 || count == 0 {
			updates = lookback
			return num.NaN()
		}
		// 定期重算，或在大数相减严重抵消时重算。两种窗口均按固定顺序求和以保证结果确定。
		if updates >= lookback || !finite(total) || !finite(base) || math.Abs(base) < math.Abs(prevBase)*1e-8 || math.Abs(total) < math.Abs(prevTotal)*1e-8 {
			total, base = 0, 0
			for k := count - 1; k >= 0; k-- {
				total += queue[(head+k)%len(queue)]
			}
			for _, r := range returns[max(signals.unstable, j-lookback+1) : j+1] {
				if finite(r) {
					base += r
				}
			}
			updates = 0
		} else {
			updates++
		}
		return b.Close.FromFloat(total/float64(count) - base/float64(valid))
	})
}

// EdgeDecaySlope 返回优势随时间变化的线性回归斜率。
func (x Indicator) EdgeDecaySlope(period int) Indicator {
	if period < 2 {
		panic("优势衰减的回归周期至少为二")
	}
	slope := x.Regression(period).Slope
	regression := NewComponentDescriptorBuilder().WithType("SimpleLinearRegressionIndicator").
		WithOrderedParameters([]ComponentParameter{{"barCount", period}, {"type", "SLOPE"}}).
		AddComponent(x.serializationChild()).Build()
	return indicatorWithOrderedDescriptor(slope, "EdgeDecaySlopeIndicator", []ComponentParameter{{"barCount", period}},
		x.serializationChild(), regression)
}
