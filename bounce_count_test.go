package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 反弹计数按手工可推的锯齿场景验证：反弹点为局部高低价、预热长度与
// 无效参数拒绝。值为反弹点价格，索引为反弹位置，无反弹时为 NaN。
func bounceTestSeries(t *testing.T, prices []float64) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, len(prices))
	for i := range bars {
		price := num.Double(prices[i])
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(1)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func TestBounceCountSawtoothScenario(t *testing.T) {
	s := bounceTestSeries(t, []float64{100, 101, 100, 101, 100, 101, 100})
	support := s.BounceCountSupport(parse(t, ".5"))
	resistance := s.BounceCountResistance(parse(t, ".5"))

	// 锯齿走势每两根出现一次同向极值，反弹需下一根确认后才公布。
	if !support.Value(0).IsNaN() || !support.Value(1).IsNaN() || !support.Value(2).IsNaN() {
		t.Error("支撑反弹在前三根不应确定")
	}
	if got := support.Value(3); !got.Equal(parse(t, "100")) || support.BounceIndex(3) != 2 {
		t.Errorf("支撑反弹首现于第 3 根指向第 2 根价格 100，实际 %s@%d", got.String(), support.BounceIndex(3))
	}
	if got := support.Value(5); !got.Equal(parse(t, "100")) || support.BounceIndex(5) != 4 {
		t.Errorf("支撑反弹应更新到第 5 根指向第 4 根，实际 %s@%d", got.String(), support.BounceIndex(5))
	}
	if got := resistance.Value(2); !got.Equal(parse(t, "101")) || resistance.BounceIndex(2) != 1 {
		t.Errorf("阻力反弹首现于第 2 根指向第 1 根价格 101，实际 %s@%d", got.String(), resistance.BounceIndex(2))
	}
	if got := resistance.Value(4); !got.Equal(parse(t, "101")) || resistance.BounceIndex(4) != 3 {
		t.Errorf("阻力反弹应更新到第 4 根指向第 3 根，实际 %s@%d", got.String(), resistance.BounceIndex(4))
	}

	// 反弹索引始终落在已观察区间内且随时间不回退。
	for _, indicator := range []*ta.BounceCountIndicator{support, resistance} {
		last := -1
		for i := range s.Len() {
			index := indicator.BounceIndex(i)
			if index == -1 {
				if !indicator.Value(i).IsNaN() {
					t.Fatalf("第 %d 根无反弹索引却给出值 %s", i, indicator.Value(i).String())
				}
				continue
			}
			if index < 0 || index > i {
				t.Fatalf("第 %d 根的反弹索引 %d 越界", i, index)
			}
			if index < last {
				t.Fatalf("第 %d 根的反弹索引 %d 回退到 %d 之前", i, index, last)
			}
			last = index
		}
	}
}

func TestBounceCountWindowWarmup(t *testing.T) {
	s := bounceTestSeries(t, []float64{100, 101, 100, 101, 100, 101, 100})
	window := s.Close().BounceCountWindow(3, parse(t, ".5"), true)

	if window.UnstableBars() != 2 {
		t.Errorf("回看 3 的反弹窗口预热为 %d，应为 2", window.UnstableBars())
	}
	if window.Indicator().UnstableBars() != 2 {
		t.Error("包装指标应沿用相同预热")
	}
	for i := range 3 {
		if !window.Value(i).IsNaN() {
			t.Errorf("预热期内第 %d 根应为 NaN", i)
		}
	}
	if got := window.Value(3); !got.Equal(parse(t, "100")) || window.BounceIndex(3) != 2 {
		t.Errorf("预热结束后的窗口反弹应为 100@2，实际 %s@%d", got.String(), window.BounceIndex(3))
	}
}

func TestBounceCountWarmupsMatchWindowSemantics(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	closePrice, ema := s.Close(), s.Close().EMA(5)
	cases := []struct {
		indicator *ta.BounceCountIndicator
		warmup    int
	}{
		{s.BounceCountSupport(parse(t, ".5")), 0},
		{s.BounceCountResistance(parse(t, ".5")), 0},
		{closePrice.BounceCountWindow(10, parse(t, "1.25"), true), 9},
		{closePrice.BounceCountWindow(10, parse(t, "1.25"), false), 9},
		{ema.BounceCountWindow(7, parse(t, "2"), true), 11},
		{ema.BounceCountWindow(7, parse(t, "2"), false), 11},
	}
	for i, tc := range cases {
		if tc.indicator.UnstableBars() != tc.warmup {
			t.Errorf("第 %d 个反弹指标预热为 %d，应为 %d", i, tc.indicator.UnstableBars(), tc.warmup)
		}
		if tc.indicator.Indicator().UnstableBars() != tc.warmup {
			t.Errorf("第 %d 个反弹指标的包装预热不一致", i)
		}
	}
}

func TestBounceCountValidation(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	for _, width := range []num.Num{num.Int(-1), num.NaN()} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效反弹桶宽")
				}
			}()
			s.BounceCountSupport(width)
		}()
	}
	empty, _ := ta.NewSeries(nil)
	if x := empty.BounceCountSupport(num.Int(1)); x.UnstableBars() != 0 {
		t.Fatal("空行情反弹计数预热不符")
	}
	_ = math.NaN
}
