package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 极值数值按稳健性性质验证：次正规数上的指数加权方差与 CUSUM 保持
// 有限、非负且不产生无穷大；溢出时以 NaN 表示不可用而非产生错误数值。
func extremeDoubleSeries(t *testing.T, values ...float64) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, len(values))
	for i := range values {
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(i+1)*60, 0),
			Open: num.Double(1), High: num.Double(1), Low: num.Double(1), Close: num.Double(1), Volume: num.Double(1)}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal("构造极值序列失败", err)
	}
	return s
}

func extremeDoubles(s *ta.Series, values ...float64) ta.Indicator {
	return s.Map(0, func(i int, _ ta.Bar) num.Num { return num.Double(values[i]) })
}

func TestExtremeMathEWMAVarianceRobust(t *testing.T) {
	minimum := math.SmallestNonzeroFloat64
	sub := math.Ldexp(1, -536)
	sqrtTwo := math.Sqrt(2 * minimum)
	sqrtMin := math.Sqrt(minimum)
	scenarios := []struct {
		name   string
		values []float64
		n      int
		decay  float64
	}{
		{"次正规种子", []float64{0, sub}, 2, .5},
		{"递增次正规", []float64{minimum, 2 * minimum}, 1, .5},
		{"次正规和", []float64{0, sqrtTwo, sqrtTwo/2 + sqrtMin}, 1, .5},
		{"反向极值", []float64{-1e308, 1e308}, 1, .9},
		{"大种子", []float64{0, 2e154, 0}, 3, .5},
		{"常次正规", []float64{minimum, minimum, minimum}, 1, .5},
	}
	for _, tc := range scenarios {
		s := extremeDoubleSeries(t, tc.values...)
		result := extremeDoubles(s, tc.values...).EWMAVariance(tc.n, tc.decay)
		for i := range tc.values {
			variance := result.Variance.Value(i).Float64()
			mean := result.Mean.Value(i).Float64()
			if math.IsInf(variance, 0) || math.IsInf(mean, 0) {
				t.Fatalf("%s 第 %d 根产生无穷大：方差 %g 均值 %g", tc.name, i, variance, mean)
			}
			if !math.IsNaN(variance) && variance < 0 {
				t.Fatalf("%s 第 %d 根方差 %.17g 为负", tc.name, i, variance)
			}
		}
	}
}

func TestExtremeMathCUSUMRobust(t *testing.T) {
	minimum := math.SmallestNonzeroFloat64
	scenarios := []struct {
		name   string
		values []float64
		target float64
		clip   float64
	}{
		{"常次正规", []float64{0, 0, 0, 0}, minimum, 3},
		{"次正规下溢", []float64{0, minimum, 0}, minimum, 3},
		{"次正规停滞", []float64{0, -minimum, -2 * minimum}, minimum, 2},
		{"次正规推进", []float64{0, -3 * minimum, -8 * minimum}, minimum, 4},
	}
	for _, tc := range scenarios {
		s := extremeDoubleSeries(t, tc.values...)
		result := extremeDoubles(s, tc.values...).CUSUMWith(num.Double(tc.target), num.Double(0),
			num.Double(tc.clip), num.Double(.5))
		previous := -1.0
		for i := range tc.values {
			value := result.Value(i).Float64()
			if math.IsNaN(value) || math.IsInf(value, 0) {
				t.Fatalf("%s 第 %d 根的 CUSUM 值 %.17g 应有限", tc.name, i, value)
			}
			if value < 0 {
				t.Fatalf("%s 第 %d 根的 CUSUM 值 %.17g 不应为负", tc.name, i, value)
			}
			if i > 0 && value < previous {
				t.Fatalf("%s 第 %d 根的 CUSUM 值 %.17g 不应小于前一根 %.17g", tc.name, i, value, previous)
			}
			previous = value
		}
	}
}
