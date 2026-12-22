package ta_test

import (
	"math"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func bookMeta(id, sec int, full bool) ta.BookMetadata {
	return ta.BookMetadata{Venue: "X", Instrument: "P", QuantityUnit: "U", EventTime: time.Unix(0, 0), AvailableTime: time.Unix(int64(sec), 0), SourceSequence: strconv.Itoa(id), Synchronized: true, CompleteBids: full, CompleteAsks: full}
}

func levels(pairs ...int64) []ta.BookLevel {
	var out []ta.BookLevel
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, ta.BookLevel{Price: num.Int(pairs[i]), Amount: num.Int(pairs[i+1])})
	}
	return out
}

func bookHistory(t *testing.T) []*ta.OrderBook {
	t.Helper()
	var books []*ta.OrderBook
	var b *ta.OrderBook
	add := func(next *ta.OrderBook, err error) {
		t.Helper()
		if err != nil {
			t.Fatal("创建盘口失败", err)
		}
		b = next
		books = append(books, b)
	}
	add(ta.NewOrderBook(num.Int(0), bookMeta(1, 60, true), levels(98, 5, 100, 3, 99, 4), levels(104, 7, 102, 4)))
	add(b.Apply(bookMeta(2, 120, true), levels(100, 0, 98, 2, 101, 7), levels(102, 12, 103, 8)))
	add(b.Apply(bookMeta(3, 120, true), levels(101, 1), levels(102, 0)))
	add(b.Invalidate(time.Unix(179, 0)), nil)
	add(b.Replace(bookMeta(4, 240, false), levels(103, 7), levels(104, 9, 105, 3)))
	add(b.Replace(bookMeta(5, 301, true), levels(103, 5), levels(102, 6)))
	add(b.Replace(bookMeta(6, 420, true), nil, levels(102, 6)))
	add(b.Replace(bookMeta(7, 480, true), levels(0, 3), levels(0, 1)))
	add(b.Replace(bookMeta(8, 660, true), levels(-5, 6, -7, 1), levels(-3, 1)))
	return books
}

// 盘口馈送按静态对齐与实时读取一致性、价差中价失衡恒等式验证。
func TestOrderBookFeedConsistency(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	history := bookHistory(t)
	live := ta.NewLiveSeries(16)
	for i := range 16 {
		if _, err := live.Ingest(s.Bar(i)); err != nil {
			t.Fatal(err)
		}
	}
	const depth = 3
	for _, boundary := range []ta.BookBoundary{ta.BookAtEnd, ta.BookAtBegin} {
		feed, err := ta.NewBookFeed(num.Int(0), time.Minute, boundary, history[:2]...)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range history[2:] {
			if err := feed.Add(b); err != nil {
				t.Fatal(err)
			}
		}
		feed.DiscardBefore(time.Unix(120, 0))
		x := feed.Align(s)
		spread, mid := x.Spread(), x.MidPrice()
		bidDepth, askDepth, imbalance := x.Depth(ta.Bid, depth), x.Depth(ta.Ask, depth), x.Imbalance(depth)
		ready := x.Ready(depth)
		for i := range 16 {
			b := x.Value(i)
			if b != feed.At(live, i) {
				t.Fatalf("第 %d 根的静态对齐与实时读取不一致", i)
			}
			if b == nil {
				continue
			}
			bid, hasBid := b.Best(ta.Bid)
			ask, hasAsk := b.Best(ta.Ask)
			same := func(a, c num.Num) bool { return a.Equal(c) || a.IsNaN() && c.IsNaN() }
			if !same(spread.Value(i), b.Spread()) || !same(mid.Value(i), b.MidPrice()) ||
				!same(bidDepth.Value(i), b.Depth(ta.Bid, depth)) || !same(askDepth.Value(i), b.Depth(ta.Ask, depth)) ||
				!same(imbalance.Value(i), b.Imbalance(depth)) {
				t.Fatalf("第 %d 根的对齐指标与盘口对象方法不一致", i)
			}
			if hasBid && hasAsk && !b.Spread().IsNaN() {
				wantSpread := ask.Price.Sub(bid.Price)
				if !spread.Value(i).Equal(wantSpread) {
					t.Fatalf("第 %d 根的价差 %s 应为 %s", i, spread.Value(i).String(), wantSpread.String())
				}
				center := bid.Price.Add(ask.Price).Div(bid.Price.FromFloat(2))
				if math.Abs(mid.Value(i).Float64()-center.Float64()) > 1e-9*math.Max(1, math.Abs(center.Float64())) {
					t.Fatalf("第 %d 根的中价 %s 应为 %s", i, mid.Value(i).String(), center.String())
				}
			}
			if b.Ready(depth) && ready(i) != true {
				t.Fatalf("第 %d 根的就绪规则应为真", i)
			}
			if !b.Ready(depth) && ready(i) {
				t.Fatalf("第 %d 根未就绪时规则应为假", i)
			}
			if !imbalance.Value(i).IsNaN() {
				value := imbalance.Value(i).Float64()
				if value < -1-1e-9 || value > 1+1e-9 {
					t.Fatalf("第 %d 根的失衡 %.17g 超出 [-1,1]", i, value)
				}
				if !bidDepth.Value(i).IsNaN() && !askDepth.Value(i).IsNaN() {
					want := bidDepth.Value(i).Sub(askDepth.Value(i)).Div(bidDepth.Value(i).Add(askDepth.Value(i)))
					if math.Abs(value-want.Float64()) > 1e-9 {
						t.Fatalf("第 %d 根的失衡 %.17g 应为 (买深度-卖深度)/(买深度+卖深度)", i, value)
					}
				}
			}
			for name, value := range map[string]num.Num{"价差": spread.Value(i), "中价": mid.Value(i), "买深度": bidDepth.Value(i), "卖深度": askDepth.Value(i), "失衡": imbalance.Value(i)} {
				if math.IsInf(value.Float64(), 0) {
					t.Fatalf("第 %d 根的%s为无穷大", i, name)
				}
			}
		}
		if _, err := live.Ingest(s.Bar(16)); err != nil || feed.At(live, 0) != nil {
			t.Fatal("已淘汰的绝对索引不应返回盘口")
		}
	}
}

// 盘口算术按极端价格场景验证：价差与中价定义、无效盘口返回 NaN、
// 买卖对称时失衡反号。
func TestOrderBookExtremeArithmetic(t *testing.T) {
	meta := bookMeta(1, 0, true)
	cases := []struct {
		bid, ask int64
	}{
		{1, 2}, {100, 104}, {1_000_000, 1_000_001}, {0, 5}, {-5, -1},
	}
	for _, tc := range cases {
		book, err := ta.NewOrderBook(num.Int(0), meta,
			[]ta.BookLevel{{Price: num.Int(tc.bid), Amount: num.Int(3)}},
			[]ta.BookLevel{{Price: num.Int(tc.ask), Amount: num.Int(1)}})
		if err != nil {
			t.Fatal(err)
		}
		if !book.Spread().Equal(num.Int(tc.ask - tc.bid)) {
			t.Fatalf("价差 %s 应为 %d", book.Spread().String(), tc.ask-tc.bid)
		}
		expectedMid := float64(tc.bid+tc.ask) / 2
		if math.Abs(book.MidPrice().Float64()-expectedMid) > 1e-12 {
			t.Fatalf("中价 %s 应为 %.17g", book.MidPrice().String(), expectedMid)
		}
		if imbalance := book.Imbalance(1).Float64(); math.Abs(imbalance-0.5) > 1e-12 {
			t.Fatalf("买 3 卖 1 的失衡 %.17g 应为 0.5", imbalance)
		}
	}
	// 卖价低于买价（交叉盘）时价差与中价为 NaN。
	crossed, err := ta.NewOrderBook(num.Int(0), meta,
		[]ta.BookLevel{{Price: num.Int(10), Amount: num.Int(1)}},
		[]ta.BookLevel{{Price: num.Int(8), Amount: num.Int(1)}})
	if err != nil {
		t.Fatal(err)
	}
	if !crossed.Spread().IsNaN() || !crossed.MidPrice().IsNaN() {
		t.Error("交叉盘的价差与中价应为 NaN")
	}
	// 买卖数量互换时失衡反号。
	normal, _ := ta.NewOrderBook(num.Int(0), meta,
		[]ta.BookLevel{{Price: num.Int(99), Amount: num.Int(4)}},
		[]ta.BookLevel{{Price: num.Int(101), Amount: num.Int(1)}})
	flipped, _ := ta.NewOrderBook(num.Int(0), meta,
		[]ta.BookLevel{{Price: num.Int(99), Amount: num.Int(1)}},
		[]ta.BookLevel{{Price: num.Int(101), Amount: num.Int(4)}})
	if normal.Imbalance(1).Add(flipped.Imbalance(1)).Float64() != 0 {
		t.Errorf("买卖数量互换后失衡应互为相反数：%s / %s",
			normal.Imbalance(1).String(), flipped.Imbalance(1).String())
	}
}

func TestOrderBookValidation(t *testing.T) {
	h := bookHistory(t)
	m := h[0].Metadata()
	for _, bad := range [][]ta.BookLevel{levels(1, -1), levels(1, 0), levels(1, 1, 1, 2), {{Price: num.NaN(), Amount: num.Int(1)}}, {{Price: num.Double(1), Amount: num.Int(1)}}} {
		if _, err := h[0].Replace(m, bad, nil); err == nil {
			t.Fatal("应拒绝无效盘口", bad)
		}
	}
	for _, idx := range []int{3, 4} {
		if _, err := h[idx].Apply(h[idx].Metadata(), levels(100, 1), nil); err == nil {
			t.Fatal("失步或截断时不应接受增量")
		}
	}
	m.Venue = "Y"
	if _, err := h[0].Replace(m, nil, nil); err == nil {
		t.Fatal("不能切换市场")
	}
	if _, err := h[0].Apply(h[0].Metadata(), levels(100, 0), levels(102, 1, 102, 2)); err == nil {
		t.Fatal("不应接受重复价格")
	}
	h[0].Levels(ta.Bid)[0] = ta.BookLevel{}
	if !h[0].Depth(ta.Bid, 1).Equal(num.Int(3)) {
		t.Fatal("失败的更新或外部修改污染了原快照")
	}
	if _, err := ta.NewBookFeed(num.Int(0), 0, ta.BookAtEnd, h[1], h[0]); err == nil {
		t.Fatal("不应接受时间回退")
	}
}

func TestOrderBookConcurrent(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	h := bookHistory(t)
	f, err := ta.NewBookFeed(num.Int(0), time.Minute, ta.BookAtEnd, h[0])
	if err != nil {
		t.Fatal("创建盘口失败", err)
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		for _, b := range h[1:] {
			if err := f.Add(b); err != nil {
				t.Error("追加失败", err)
			}
		}
	})
	wg.Go(func() {
		for i := range 16 {
			f.DiscardBefore(s.Bar(i).End)
		}
	})
	wg.Go(func() {
		for range 16 {
			f.Align(s).MidPrice()
		}
	})
	wg.Wait()
	if f.Align(s).Value(10) != h[len(h)-1] {
		t.Fatal("最后一次盘口更新丢失")
	}
}
