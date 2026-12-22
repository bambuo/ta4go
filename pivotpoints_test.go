package ta_test

import (
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func pivotSeries(t *testing.T) *ta.Series {
	t.Helper()
	start := time.Date(2024, 12, 20, 12, 0, 0, 0, time.UTC)
	bars := make([]ta.Bar, 60)
	for i := range bars {
		base := 100 + float64((i*7)%23)*.5
		open := base + float64(i%5)*.25
		read := func(v float64) num.Num {
			x, err := num.Parse(strconv.FormatFloat(v, 'g', -1, 64))
			if err != nil {
				t.Fatal(err)
			}
			return x
		}
		bars[i] = ta.Bar{Period: 24 * time.Hour, End: start.Add(time.Duration(i) * 24 * time.Hour), Open: read(open), High: read(base + 2.25), Low: read(base - 1.75), Close: read(base + float64(i%3-1)*.5), Volume: read(1)}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// 枢轴点按层级几何关系验证：标准枢轴的阻力高于枢轴高于支撑，斐波那契
// 方向与枢轴相对位置一致，上一周期索引严格早于当前根且可复现。
func TestPivotPointsLevelOrdering(t *testing.T) {
	s := pivotSeries(t)
	for _, level := range []ta.PivotTimeLevel{ta.PivotBarBased, ta.PivotDay, ta.PivotWeek, ta.PivotMonth, ta.PivotYear} {
		standard, demark := s.PivotPoints(level), s.DeMarkPivotPoints(level)
		pivot := standard.Indicator()
		r1, r3 := standard.Standard(ta.Resistance1), standard.Standard(ta.Resistance3)
		s1, s3 := standard.Standard(ta.Support1), standard.Standard(ta.Support3)
		for _, ind := range []ta.Indicator{pivot, r1, r3, s1, s3, demark.Indicator(), demark.DeMarkReversal(ta.DeMarkResistance), demark.DeMarkReversal(ta.DeMarkSupport)} {
			if ind.UnstableBars() != 0 {
				t.Fatalf("枢轴指标预热为 %d，应为 0", ind.UnstableBars())
			}
		}
		for i := range s.Len() {
			p, a, b, c, d := pivot.Value(i).Float64(), r1.Value(i).Float64(), r3.Value(i).Float64(), s1.Value(i).Float64(), s3.Value(i).Float64()
			if math.IsNaN(p) {
				continue
			}
			if !(a > p && p > c) {
				t.Fatalf("第 %d 根的标准枢轴不满足 R1>P>S1：%g / %g / %g", i, a, p, c)
			}
			if !(b >= a) || !(c >= d) {
				t.Fatalf("第 %d 根的标准枢轴不满足 R3>=R1 或 S1>=S3", i)
			}
			if level == ta.PivotBarBased || level == ta.PivotDay || level == ta.PivotWeek {
				fs, fr := standard.Fibonacci(.382, ta.FibonacciSupport), standard.Fibonacci(.618, ta.FibonacciResistance)
				if !(fs.Value(i).Float64() < p && fr.Value(i).Float64() > p) {
					t.Fatalf("第 %d 根的斐波那契支撑与阻力应分别位于枢轴两侧", i)
				}
			}
		}
		// 同输入重建的枢轴值一致。
		againStandard := s.PivotPoints(level)
		for i := range s.Len() {
			left, right := againStandard.Indicator().Value(i), pivot.Value(i)
			if !left.Equal(right) && !(left.IsNaN() && right.IsNaN()) {
				t.Fatalf("第 %d 根的标准枢轴值不可复现", i)
			}
		}
	}
}

func TestPivotPreviousPeriodIndexes(t *testing.T) {
	s := pivotSeries(t)
	levels := []ta.PivotTimeLevel{ta.PivotBarBased, ta.PivotDay, ta.PivotWeek, ta.PivotMonth, ta.PivotYear}
	indicators := make([]*ta.PivotPointIndicator, len(levels))
	for i, level := range levels {
		indicators[i] = s.PivotPoints(level)
	}
	for j, pivot := range indicators {
		seenNonEmpty := false
		for i := range s.Len() {
			previous := pivot.PreviousBars(i)
			for _, index := range previous {
				if index < 0 || index > i {
					t.Fatalf("%v 第 %d 根的上一周期索引 %d 越界", levels[j], i, index)
				}
				seenNonEmpty = true
			}
			if levels[j] == ta.PivotBarBased && i >= 2 {
				if len(previous) != 1 || previous[0] != i-1 {
					t.Fatalf("逐根枢轴第 %d 根的上一周期应为 [%d]，实际 %v", i, i-1, previous)
				}
			}
		}
		if !seenNonEmpty {
			t.Fatalf("%v 的上一周期索引不应全部为空", levels[j])
		}
		if again := s.PivotPoints(levels[j]).PreviousBars(s.Len() - 1); len(again) != len(pivot.PreviousBars(s.Len()-1)) {
			t.Fatalf("%v 的上一周期索引不可复现", levels[j])
		}
	}
}

func TestPivotPointsValidationAndEmpty(t *testing.T) {
	s := pivotSeries(t)
	empty, _ := ta.NewSeries(nil)
	if empty.PivotPoints(ta.PivotWeek).Indicator().UnstableBars() != 0 {
		t.Fatal("空枢轴预热不符")
	}
	if empty.DeMarkPivotPoints(ta.PivotYear).UnstableBars() != 0 {
		t.Fatal("空 DeMark 预热不符")
	}
	standard, demark := s.PivotPoints(ta.PivotDay), s.DeMarkPivotPoints(ta.PivotDay)
	for name, run := range map[string]func(){
		"无效标准周期":         func() { s.PivotPoints(ta.PivotTimeLevel(9)) },
		"无效 DeMark 周期":   func() { s.DeMarkPivotPoints(ta.PivotTimeLevel(9)) },
		"无效标准层级":         func() { standard.Standard(ta.PivotLevel(8)) },
		"标准指标求 DeMark":   func() { standard.DeMarkReversal(ta.DeMarkSupport) },
		"DeMark 指标求标准":   func() { demark.Standard(ta.Support1) },
		"DeMark 指标求斐波那契": func() { demark.Fibonacci(.5, ta.FibonacciSupport) },
		"无效斐波那契方向":       func() { standard.Fibonacci(.5, ta.FibonacciDirection(4)) },
		"无效 DeMark 层级":   func() { demark.DeMarkReversal(ta.DeMarkLevel(4)) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效枢轴配置")
				}
			}()
			run()
		})
	}
}
