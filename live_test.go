package ta_test

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func liveBar(minute, price int) ta.Bar {
	p := num.Int(int64(price))
	v := num.Int(int64(minute))
	return ta.Bar{End: time.Unix(int64(minute)*60, 0), Open: p, High: p.Add(num.Int(1)), Low: p.Sub(num.Int(1)), Close: p, Volume: v, Amount: v.Mul(p), Trades: 1}
}

// 实时序列按窗口不变量、操作语义与回放可复现性验证。
func TestLiveWindowInvariantsAndReplay(t *testing.T) {
	replay := func() []string {
		s := ta.NewLiveSeries(5)
		c := s.Close()
		indicators := []*ta.LiveIndicator{c.SMA(3), c.Highest(3), c.Lowest(3), c.EMA(3), c.MMA(3), c.MACD(2, 3), c.RSI(3), s.ATR(3), s.OBV()}
		var log []string
		record := func(label string) {
			w := s.Window()
			entry := fmt.Sprintf("%s|%d|%d|%d|%d|%d|%d|%d", label, w.Begin, w.End, w.Removed, w.Count, w.Maximum, w.Revision, w.Count)
			if w.Count == 0 {
				log = append(log, entry)
				return
			}
			last := s.Bar(w.End)
			entry += fmt.Sprintf("|%s|%s|%s|%s|%s", last.Open.String(), last.High.String(), last.Low.String(), last.Close.String(), last.Volume.String())
			for _, indicator := range indicators {
				index, value := indicator.Latest()
				if index != w.End {
					panic(fmt.Sprintf("最新值索引 %d 应为窗口末端 %d", index, w.End))
				}
				entry += "|" + value.String()
			}
			log = append(log, entry)
		}
		for minute := 1; minute <= 12; minute++ {
			if _, err := s.Ingest(liveBar(minute, 100+minute)); err != nil {
				t.Fatal(err)
			}
			record("bar")
		}
		if err := s.AddTrade(num.Int(20), num.Int(120)); err != nil {
			t.Fatal(err)
		}
		record("trade")
		if err := s.AddPrice(num.Int(121)); err != nil {
			t.Fatal(err)
		}
		record("price")
		if err := s.SetMaximum(3); err != nil {
			t.Fatal(err)
		}
		record("max")
		s.Clear()
		record("clear")
		return log
	}
	first, second := replay(), replay()
	if len(first) != len(second) {
		t.Fatalf("两次回放的记录长度不同：%d vs %d", len(first), len(second))
	}
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("第 %d 步回放不可复现：%s vs %s", i, first[i], second[i])
		}
	}
}

func TestLiveBatchAndCorrections(t *testing.T) {
	s := ta.NewLiveSeries(3)
	if s.AddPrice(num.Int(1)) == nil || s.SetMaximum(0) == nil {
		t.Fatal("错误接受了无效更新")
	}
	bars := []ta.Bar{liveBar(3, 30), liveBar(1, 10), liveBar(3, 32), liveBar(4, 40)}
	got, err := s.IngestBatch(bars)
	if err != nil || len(got) != 4 || got[2].Action != ta.ReplacedLast || bars[0].Close.String() != "30" {
		t.Fatal(got, err)
	}
	if _, err = s.Ingest(liveBar(2, 20)); err == nil {
		t.Fatal("错误插入了历史行情")
	}
	snap, w := s.Snapshot()
	if snap.Bar(1).Close.String() != "32" || w.Revision != 1 {
		t.Fatal(w)
	}
	c := s.Close().EMA(1)
	if c.Value(2).String() != "40" {
		t.Fatal("EMA 初值错误")
	}
	for i := range 65 {
		if err = s.AddPrice(num.Int(int64(i))); err != nil {
			t.Fatal("执行失败", err)
		}
	}
	if first, _ := s.ChangesSince(w.Revision); first != 0 {
		t.Fatal(first)
	}
	if first, _ := s.ChangesSince(2); first != 2 {
		t.Fatal(first)
	}
	if first, _ := s.ChangesSince(66); first != -1 {
		t.Fatal(first)
	}
	if c.Value(2).String() != "64" || snap.Bar(2).Close.String() != "40" {
		t.Fatal("缓存过期或快照被修改")
	}
}

func TestConcurrentLive(t *testing.T) {
	s := ta.NewLiveSeries(8)
	c := s.Close()
	indicators := []*ta.LiveIndicator{c.EMA(3), c.RSI(4), c.SMA(5), s.High(), s.Low(), s.Volume(), s.Open()}
	var wg sync.WaitGroup
	for _, x := range indicators {
		wg.Go(func() {
			for range 200 {
				x.Latest()
				snap, w := s.Snapshot()
				if w.Count != snap.Len() || w.Count > w.Maximum {
					t.Error(w)
				}
			}
		})
	}
	for i := 1; i <= 200; i++ {
		if _, err := s.Ingest(liveBar(i, i)); err != nil {
			t.Fatal("执行失败", err)
		}
	}
	wg.Wait()
	if i, v := c.Latest(); i != 199 || v.String() != "200" {
		t.Fatal(i, v)
	}
}
