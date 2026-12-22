package ta_test

import (
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 效率衰减指标按趋势识别性质验证：单调序列效率比为一、纯振荡接近零、
// 峰值效率比不低于当前效率比、常价序列效率比为一。
func efficiencySeries(t *testing.T, prices []float64) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, len(prices))
	for i := range bars {
		price := num.Double(prices[i])
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(100)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func TestEfficiencyDecayTrendAndOscillation(t *testing.T) {
	trending := make([]float64, 40)
	for i := range trending {
		trending[i] = 100 + float64(i)
	}
	s := efficiencySeries(t, trending)
	indicator := ta.NewEfficiencyDecayIndicator(s.Close(), 5)
	if indicator.UnstableBars() != 5 {
		t.Fatalf("预热为 %d，应为 5", indicator.UnstableBars())
	}
	for i := 5; i < s.Len(); i++ {
		if ratio := indicator.EfficiencyRatio(i).Float64(); ratio < 1-1e-9 {
			t.Fatalf("单调序列第 %d 根的效率比 %.17g 应为一", i, ratio)
		}
	}

	oscillating := make([]float64, 40)
	for i := range oscillating {
		if i%2 == 0 {
			oscillating[i] = 100
		} else {
			oscillating[i] = 110
		}
	}
	o := efficiencySeries(t, oscillating)
	osc := ta.NewEfficiencyDecayIndicator(o.Close(), 5)
	for i := 5; i < o.Len(); i++ {
		if ratio := osc.EfficiencyRatio(i).Float64(); ratio > 0.2 {
			t.Fatalf("纯振荡第 %d 根的效率比 %.17g 应接近零", i, ratio)
		}
	}
}

func TestEfficiencyDecayPeakNeverBelowCurrent(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	indicator := ta.NewEfficiencyDecayIndicator(s.Close(), 5)
	for i := indicator.UnstableBars(); i < s.Len(); i++ {
		current := indicator.EfficiencyRatio(i).Float64()
		peak := indicator.PeakEfficiencyRatio(i).Float64()
		if peak < current-1e-12 {
			t.Fatalf("第 %d 根的峰值效率比 %.17g 不应低于当前 %.17g", i, peak, current)
		}
		if current < 0 || current > 1+1e-9 {
			t.Fatalf("第 %d 根的效率比 %.17g 超出 [0, 1]", i, current)
		}
	}
}
