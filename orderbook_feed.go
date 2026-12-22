package ta

import (
	"errors"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/biuware/ta4go/num"
)

type BookBoundary uint8

const (
	BookAtEnd BookBoundary = iota
	BookAtBegin
)

// BookFeed 按可用时间保存同一市场的盘口快照，允许并发追加、查询与清理。
type BookFeed struct {
	mu         sync.RWMutex
	books      []*OrderBook
	maximumAge time.Duration
	boundary   BookBoundary
	double     bool
}

func NewBookFeed(prototype num.Num, age time.Duration, boundary BookBoundary, books ...*OrderBook) (*BookFeed, error) {
	if age < 0 || boundary > BookAtBegin || !finiteScore(prototype) {
		return nil, errors.New("盘口时限、边界或数值类型无效")
	}
	f := &BookFeed{maximumAge: age, boundary: boundary, double: prototype.IsDouble()}
	for _, b := range books {
		if err := f.Add(b); err != nil {
			return nil, err
		}
	}
	return f, nil
}

func (f *BookFeed) Add(b *OrderBook) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if b == nil || b.meta.Venue == "" || b.zero.IsDouble() != f.double {
		return errors.New("盘口无效或数值类型不一致")
	}
	if n := len(f.books); n > 0 {
		prev := f.books[n-1].meta
		if !prev.sameMarket(b.meta) || b.meta.AvailableTime.Before(prev.AvailableTime) {
			return errors.New("盘口必须来自同一市场并按可用时间非递减排列")
		}
	}
	f.books = append(f.books, b)
	return nil
}

func (f *BookFeed) position(t time.Time) int {
	return sort.Search(len(f.books), func(i int) bool { return f.books[i].meta.AvailableTime.After(t) }) - 1
}

// DiscardBefore 仍保留边界时刻可见的最后一个盘口，以便后续 K 线使用。
func (f *BookFeed) DiscardBefore(t time.Time) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := max(0, f.position(t))
	f.books = slices.Delete(f.books, 0, count)
	return count
}

func (f *BookFeed) selectBook(bar Bar) *OrderBook {
	cutoff := bar.End
	if f.boundary == BookAtBegin {
		cutoff = cutoff.Add(-bar.Period)
	}
	i := f.position(cutoff)
	if i < 0 || cutoff.After(f.books[i].meta.AvailableTime.Add(f.maximumAge)) {
		return nil
	}
	return f.books[i]
}

// At 使用实时行情绝对索引。历史已淘汰、未收到盘口或盘口过期时返回空值。
func (f *BookFeed) At(s *LiveSeries, i int) *OrderBook {
	s.mu.RLock()
	if i < 0 || i >= s.removed+len(s.bars) {
		s.mu.RUnlock()
		panic("盘口行情索引越界")
	}
	if i < s.removed {
		s.mu.RUnlock()
		return nil
	}
	bar := s.bars[i-s.removed]
	s.mu.RUnlock()
	f.mu.RLock()
	defer f.mu.RUnlock()
	f.checkBar(bar)
	return f.selectBook(bar)
}

func (f *BookFeed) checkBar(bar Bar) {
	if !bar.Close.IsNaN() && bar.Close.IsDouble() != f.double {
		panic("盘口与行情数值类型不一致")
	}
}

type OrderBooks struct{ Values[*OrderBook] }

// Align 按同一版本的盘口历史生成静态指标。追加盘口后可重新对齐。
func (f *BookFeed) Align(s *Series) OrderBooks {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return OrderBooks{s.MapValues(0, func(_ int, b Bar) *OrderBook { f.checkBar(b); return f.selectBook(b) })}
}

func (x OrderBooks) metric(fn func(*OrderBook) num.Num) Indicator {
	return x.series.Map(x.unstable, func(i int, _ Bar) num.Num {
		if i < x.unstable || x.Value(i) == nil {
			return num.NaN()
		}
		return fn(x.Value(i))
	})
}

func (x OrderBooks) Spread() Indicator   { return x.metric((*OrderBook).Spread) }
func (x OrderBooks) MidPrice() Indicator { return x.metric((*OrderBook).MidPrice) }
func (x OrderBooks) Depth(side BookSide, n int) Indicator {
	checkBookSide(side)
	checkPeriod(n)
	return x.metric(func(b *OrderBook) num.Num { return b.Depth(side, n) })
}

func (x OrderBooks) Imbalance(n int) Indicator {
	checkPeriod(n)
	return x.metric(func(b *OrderBook) num.Num { return b.Imbalance(n) })
}

func (x OrderBooks) Ready(n int) Rule {
	checkPeriod(n)
	return func(i int) bool { return i >= x.unstable && x.Value(i).Ready(n) }
}
