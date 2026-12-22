package ta_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func snapshot(t *testing.T, prices ...int64) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, len(prices))
	for i, price := range prices {
		p := num.Int(price)
		bars[i] = ta.Bar{End: time.Unix(int64(i), 0), Open: p, High: p, Low: p, Close: p}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal("执行失败", err)
	}
	return s
}

func TestSeriesSnapshot(t *testing.T) {
	bars := []ta.Bar{{Close: num.Int(7)}, {}}
	if _, err := ta.NewSeries(bars); err == nil {
		t.Fatal("错误接受了重复结束时间")
	}
	bars[1].End = time.Unix(1, 0)
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal("执行失败", err)
	}
	bars[0].Close = num.NaN()
	if !s.Bar(0).Close.Equal(num.Int(7)) {
		t.Error("快照与输入共享数据")
	}
	if !snapshot(t).Run(ta.Strategy{}).NetReturn().Equal(num.Int(1)) {
		t.Error("空序列收益错误")
	}
}

func TestInvalidInputs(t *testing.T) {
	x := snapshot(t, 1, 2).Close()
	for name, run := range map[string]func(){
		"period": func() { x.EMA(0) },
		"macd":   func() { x.MACD(5, 3) },
		"两个指标来自不同的行情序列": func() { x.CrossedUp(snapshot(t, 1, 2).Close()) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("预期触发异常")
				}
			}()
			run()
		})
	}
}

func TestMissingAndFlat(t *testing.T) {
	s := snapshot(t, 1, 1, 1, 1, 1, 1)
	x := s.Map(0, func(i int, b ta.Bar) num.Num {
		if i == 3 {
			return num.NaN()
		}
		return b.Close
	})
	for _, indicator := range []ta.Indicator{x.EMA(2), x.SMA(2), x.WMA(2)} {
		if !indicator.Value(3).IsNaN() || !indicator.Value(5).Equal(num.Int(1)) {
			t.Error("缺失值恢复失败", indicator.Value(3), indicator.Value(5))
		}
	}
	if !x.Highest(2).Value(3).Equal(num.Int(1)) || !x.Lowest(1).Value(3).IsNaN() {
		t.Error("极值计算错误")
	}
	if !s.Close().RSI(2).Value(5).IsZero() || !s.CCI(2).Value(5).IsZero() || !s.CloseLocationValue().Value(5).IsZero() {
		t.Error("横盘行情计算错误")
	}
	if !s.VWAP(2).Value(5).IsNaN() || !s.WilliamsR(2).Value(5).IsNaN() {
		t.Error("分母为零时结果错误")
	}
}

func TestRulesAndFinalSignal(t *testing.T) {
	s := snapshot(t, 1, 2, 2, 3)
	c := s.Close()
	level := s.Map(0, func(int, ta.Bar) num.Num { return num.Int(2) })
	up, down := c.CrossedUp(level), c.CrossedDown(level)
	if up(2) || !up.And(down.Not())(3) || up.Or(down)(1) {
		t.Error("连续相等后的交叉信号错误")
	}
	r := s.Run(ta.Strategy{Entry: up, Exit: down})
	if r.Open != nil || len(r.Closed) != 0 {
		t.Error("错误执行了末根信号")
	}
}

func ExampleSeries_Run() {
	var bars []ta.Bar
	for i, v := range []int64{3, 2, 1, 3, 4, 2, 1} {
		p := num.Int(v)
		bars = append(bars, ta.Bar{End: time.Unix(int64(i), 0), Open: p, High: p, Low: p, Close: p})
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		panic(err)
	}
	closePrice := s.Close()
	avg := closePrice.SMA(2)
	record := s.Run(ta.Strategy{Entry: closePrice.CrossedUp(avg), Exit: closePrice.CrossedDown(avg)})
	fmt.Println(len(record.Closed), record.NetReturn())
	// Output: 1 0.25
}
