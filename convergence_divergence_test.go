package ta_test

import (
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 收敛发散指标按手工走势场景验证：同步上升为正收敛、反向走势为发散、
// 严格模式要求全部子区间同向、自定义强度阈值过滤弱趋势。
func convergenceSeries(t *testing.T) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, 12)
	for i := range bars {
		price := num.Double(100)
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(1)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func convergenceFixed(t *testing.T, s *ta.Series, values ...float64) ta.Indicator {
	t.Helper()
	return s.Map(0, func(i int, _ ta.Bar) num.Num {
		if i < len(values) {
			return num.Double(values[i])
		}
		return num.Double(values[len(values)-1])
	})
}

func TestConvergenceDivergenceScenarios(t *testing.T) {
	s := convergenceSeries(t)
	rising := []float64{100, 102, 104, 106, 108, 110, 112, 114, 116, 118}
	falling := []float64{200, 196, 192, 188, 184, 180, 176, 172, 168, 164}
	first := convergenceFixed(t, s, rising...)
	second := convergenceFixed(t, s, rising...)
	reverse := convergenceFixed(t, s, falling...)

	// 温和走势需要较低的相关强度与相对斜率阈值。
	positiveConvergent := ta.NewConvergenceDivergenceIndicator(first, second, 5, ta.PositiveConvergent, .5, .01)
	positiveDivergent := ta.NewConvergenceDivergenceIndicator(first, reverse, 5, ta.PositiveDivergent, .5, .01)
	negativeConvergent := ta.NewConvergenceDivergenceIndicator(first, reverse, 5, ta.NegativeConvergent, .5, .01)

	convergentSeen, divergentSeen := false, false
	for i := 5; i < s.Len(); i++ {
		if positiveConvergent.Value(i) {
			convergentSeen = true
		}
		if positiveDivergent.Value(i) {
			divergentSeen = true
		}
		// 同步上升满足正收敛，不应判为负收敛。
		if positiveConvergent.Value(i) && negativeConvergent.Value(i) {
			t.Fatalf("第 %d 根同时判为正收敛与负收敛", i)
		}
	}
	if !convergentSeen {
		t.Error("同步上升的走势应至少出现一次正收敛")
	}
	if !divergentSeen {
		t.Error("反向走势应至少出现一次正发散")
	}

	strict := ta.NewStrictConvergenceDivergenceIndicator(first, second, 5, ta.PositiveConvergentStrict)
	strictSeen := false
	for i := 5; i < s.Len(); i++ {
		if strict.Value(i) {
			strictSeen = true
		}
	}
	if !strictSeen {
		t.Error("全程同步上升的严格正收敛应出现")
	}
}

func TestConvergenceDivergenceCustomStrength(t *testing.T) {
	s := convergenceSeries(t)
	rising := []float64{100, 101, 102, 103, 104, 105, 106, 107, 108, 109}
	weak := convergenceFixed(t, s, rising...)
	strong := convergenceFixed(t, s, 100, 105, 110, 115, 120, 125, 130, 135, 140, 145)

	// 第二个阈值为相对斜率：每根百分之一的弱趋势需要低于百分之一的斜率阈值。
	lax := ta.NewConvergenceDivergenceIndicator(weak, weak, 5, ta.PositiveConvergent, .5, .005)
	strict := ta.NewConvergenceDivergenceIndicator(weak, weak, 5, ta.PositiveConvergent, .5, .5)
	strongSignal := ta.NewConvergenceDivergenceIndicator(strong, strong, 5, ta.PositiveConvergent, .6, .03)

	laxSeen, strictSeen, strongSeen := false, false, false
	for i := 5; i < s.Len(); i++ {
		laxSeen = laxSeen || lax.Value(i)
		strictSeen = strictSeen || strict.Value(i)
		strongSeen = strongSeen || strongSignal.Value(i)
	}
	if !laxSeen {
		t.Error("低强度阈值下弱趋势应被识别")
	}
	if strictSeen {
		t.Error("高强度阈值下百分之一的弱趋势不应被识别")
	}
	if !strongSeen {
		t.Error("高强度走势应被识别")
	}
}
