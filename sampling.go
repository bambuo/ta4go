package ta

import (
	"time"

	"github.com/biuware/ta4go/num"
)

// SamplingFrequency 按 K 线、日历周期或持仓区间采样。
type SamplingFrequency uint8

const (
	SampleByBar SamplingFrequency = iota
	SampleBySecond
	SampleByMinute
	SampleByHour
	SampleByDay
	SampleByWeek
	SampleByMonth
	SampleByTrade
)

// IndexPair 以两个收盘时点界定一个收益样本。
type IndexPair struct{ Previous, Current int }

// DeltaYears 按整秒计算年数，一年按 365.2425 天计。
func (s *Series) DeltaYears(previous, current int) num.Num {
	a, b := s.Bar(previous).End, s.Bar(current).End
	seconds := b.Unix() - a.Unix()
	if b.Nanosecond() < a.Nanosecond() {
		seconds--
	}
	return s.Bar(previous).Close.FromFloat(float64(max(0, seconds))).Div(num.Int(31556952))
}

func (f SamplingFrequency) samePeriod(a, b time.Time) bool {
	switch f {
	case SampleByMonth:
		return a.Year() == b.Year() && a.Month() == b.Month()
	case SampleByWeek:
		y, w := a.ISOWeek()
		yy, ww := b.ISOWeek()
		return y == yy && w == ww
	}
	if a.Year() != b.Year() || a.YearDay() != b.YearDay() {
		return false
	}
	if f == SampleByDay {
		return true
	}
	// 夏令时回拨后，即使本地小时相同，两个不同时区偏移也属于不同区间。
	_, za := a.Zone()
	_, zb := b.Zone()
	if za != zb || a.Hour() != b.Hour() {
		return false
	}
	if f == SampleByHour {
		return true
	}
	if a.Minute() != b.Minute() {
		return false
	}
	return f == SampleByMinute || a.Second() == b.Second()
}

// SampleIndexes 对每个周期取最后一根。首个周期以前置锚点为基准，逐根采样始终使用前一根。
func (s *Series) SampleIndexes(freq SamplingFrequency, zone *time.Location, anchor, start, end int) []IndexPair {
	if freq >= SampleByTrade {
		panic("按交易采样需要交易记录，或采样频率无效")
	}
	if start >= end {
		return nil
	}
	if start < 0 || end >= s.Len() {
		panic("采样范围超出行情序列")
	}
	if zone == nil {
		zone = time.UTC
	}
	var pairs []IndexPair
	for i := start; i <= end; i++ {
		if freq == SampleByBar {
			anchor = i - 1
		} else if i < end && freq.samePeriod(s.Bar(i).End.In(zone), s.Bar(i+1).End.In(zone)) {
			continue
		}
		pairs = append(pairs, IndexPair{anchor, i})
		anchor = i
	}
	return pairs
}

type ReturnSample struct{ Value, DeltaYears num.Num }

// SampleSummary 在线累计各阶中心矩之和。非正时长的样本只参与矩计算。
type SampleSummary struct {
	Count            int
	Mean, M2, M3, M4 num.Num
	positiveCount    int
	years            num.Num
}

func (s *SampleSummary) Add(sample ReturnSample) {
	x := sample.Value
	if num.Int(0).Less(sample.DeltaYears) {
		s.positiveCount++
		s.years = s.years.Add(sample.DeltaYears)
	}
	s.Count++
	if s.Count == 1 {
		s.Mean = x
		return
	}
	n := int64(s.Count)
	d := x.Sub(s.Mean)
	step := d.Div(num.Int(n))
	square := step.Mul(step)
	term := d.Mul(step).Mul(num.Int(n - 1))
	// 多项式 n²-3n+3 在转为 Num 之前按 32 位整数截断。
	multiplier := num.Int(int64(int32(n*n - 3*n + 3)))
	s.M4 = s.M4.Add(term.Mul(square).Mul(multiplier)).Add(square.Mul(s.M2).Mul(num.Int(6))).Sub(step.Mul(s.M3).Mul(num.Int(4)))
	s.M3 = s.M3.Add(term.Mul(step).Mul(num.Int(n - 2))).Sub(step.Mul(s.M2).Mul(num.Int(3)))
	s.M2 = s.M2.Add(term)
	s.Mean = s.Mean.Add(step)
}

func SummarizeSamples(samples []ReturnSample) SampleSummary {
	var summary SampleSummary
	for _, sample := range samples {
		summary.Add(sample)
	}
	return summary
}

func (s SampleSummary) Variance() num.Num {
	if s.Count < 2 {
		return num.NaN()
	}
	return s.M2.Div(num.Int(int64(s.Count - 1)))
}

func (s SampleSummary) Skewness() num.Num {
	if s.Count < 3 || s.M2.IsZero() {
		return num.NaN()
	}
	n := int64(s.Count)
	factor := s.Mean.FromFloat(float64(n)).Mul(num.Int(n - 1)).Sqrt().Div(num.Int(n - 2))
	return s.M3.Div(s.M2.Sqrt().Mul(s.M2)).Mul(factor)
}

func (s SampleSummary) Kurtosis() num.Num {
	if s.Count < 4 || s.M2.IsZero() {
		return num.NaN()
	}
	n := int64(s.Count)
	prev := s.Mean.FromFloat(float64(n - 1))
	term := num.Int(n + 1).Mul(s.M4).Div(s.M2.Mul(s.M2)).Sub(prev.Mul(num.Int(3)))
	return prev.Div(num.Int(n - 2).Mul(num.Int(n - 3))).Mul(term)
}

func (s SampleSummary) AnnualizationFactor() (num.Num, bool) {
	if s.positiveCount == 0 || s.years.IsZero() {
		return num.NaN(), false
	}
	return num.Int(int64(s.positiveCount)).Div(s.years).Sqrt(), true
}
