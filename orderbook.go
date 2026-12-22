package ta

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/biuware/ta4go/num"
)

type BookSide uint8

const (
	Bid BookSide = iota
	Ask
)

type BookLevel struct{ Price, Amount num.Num }
type BookMetadata struct {
	Venue, Instrument, QuantityUnit          string
	EventTime, AvailableTime                 time.Time
	SourceSequence                           string
	Synchronized, CompleteBids, CompleteAsks bool
}

func (m BookMetadata) sameMarket(other BookMetadata) bool {
	return m.Venue == other.Venue && m.Instrument == other.Instrument && m.QuantityUnit == other.QuantityUnit
}

// OrderBook 是不可变盘口。买方按价格降序排列，卖方按价格升序排列。
type OrderBook struct {
	meta   BookMetadata
	zero   num.Num
	levels [2][]BookLevel
}

func checkBookSide(side BookSide) {
	if side > Ask {
		panic("盘口方向无效")
	}
}

func sortLevels(zero num.Num, side BookSide, levels []BookLevel, updates bool) ([]BookLevel, error) {
	sorted := slices.Clone(levels)
	for _, v := range sorted {
		if !finiteScore(v.Price) || !finiteScore(v.Amount) || v.Price.IsDouble() != zero.IsDouble() || v.Amount.IsDouble() != zero.IsDouble() {
			return nil, errors.New("报价和数量必须有限且与盘口数值类型一致")
		}
		if v.Amount.Less(zero) || !updates && v.Amount.IsZero() {
			return nil, errors.New("盘口数量必须为正，仅增量更新允许用零删除报价")
		}
	}
	slices.SortFunc(sorted, func(a, b BookLevel) int { return levelOrder(side, a, b) })
	for i := 1; i < len(sorted); i++ {
		if sorted[i].Price.Equal(sorted[i-1].Price) {
			return nil, errors.New("同侧盘口价格重复")
		}
	}
	return sorted, nil
}

func levelOrder(side BookSide, a, b BookLevel) int {
	if side == Bid {
		return compareNumbers(b.Price, a.Price)
	}
	return compareNumbers(a.Price, b.Price)
}

// NewOrderBook 以 prototype 的数值类型与精度创建快照。交易场所、标的和数量单位均不能为空。
func NewOrderBook(prototype num.Num, m BookMetadata, bids, asks []BookLevel) (*OrderBook, error) {
	if !finiteScore(prototype) || strings.TrimSpace(m.Venue) == "" || strings.TrimSpace(m.Instrument) == "" || strings.TrimSpace(m.QuantityUnit) == "" {
		return nil, errors.New("盘口标识或数值类型无效")
	}
	b := &OrderBook{meta: m, zero: prototype.FromFloat(0)}
	for side, levels := range [2][]BookLevel{bids, asks} {
		v, err := sortLevels(b.zero, BookSide(side), levels, false)
		if err != nil {
			return nil, err
		}
		b.levels[side] = v
	}
	return b, nil
}

func (b *OrderBook) Metadata() BookMetadata { return b.meta }
func (b *OrderBook) Levels(side BookSide) []BookLevel {
	checkBookSide(side)
	return slices.Clone(b.levels[side])
}

func (b *OrderBook) Best(side BookSide) (BookLevel, bool) {
	checkBookSide(side)
	if b == nil || len(b.levels[side]) == 0 {
		return BookLevel{}, false
	}
	return b.levels[side][0], true
}

// Replace 用全量快照恢复同步，不能切换标的或数量单位。
func (b *OrderBook) Replace(m BookMetadata, bids, asks []BookLevel) (*OrderBook, error) {
	if !m.sameMarket(b.meta) {
		return nil, errors.New("新快照的市场信息不匹配")
	}
	return NewOrderBook(b.zero, m, bids, asks)
}

// Invalidate 保留最后的报价，但使后续计算失效，直到收到新的全量快照。
func (b *OrderBook) Invalidate(at time.Time) *OrderBook {
	next := *b
	next.meta.Synchronized = false
	next.meta.AvailableTime = at
	return &next
}

// Apply 仅在完整的一侧按价格合并增量，数量为零表示撤销。任一侧失败都不会改变原快照。
func (b *OrderBook) Apply(m BookMetadata, bids, asks []BookLevel) (*OrderBook, error) {
	if !b.meta.Synchronized || !m.Synchronized || !m.sameMarket(b.meta) || m.CompleteBids != b.meta.CompleteBids || m.CompleteAsks != b.meta.CompleteAsks {
		return nil, errors.New("增量更新要求盘口已同步且市场信息和深度覆盖不变")
	}
	if !m.CompleteBids && len(bids) > 0 || !m.CompleteAsks && len(asks) > 0 {
		return nil, errors.New("截断的盘口只能全量替换")
	}
	next := *b
	next.meta = m
	for side, updates := range [2][]BookLevel{bids, asks} {
		if len(updates) == 0 {
			continue
		}
		changes, err := sortLevels(b.zero, BookSide(side), updates, true)
		if err != nil {
			return nil, err
		}
		old := b.levels[side]
		merged := make([]BookLevel, 0, len(old)+len(changes))
		for _, change := range changes {
			for len(old) > 0 && levelOrder(BookSide(side), old[0], change) < 0 {
				merged = append(merged, old[0])
				old = old[1:]
			}
			if len(old) > 0 && old[0].Price.Equal(change.Price) {
				old = old[1:]
			}
			if !change.Amount.IsZero() {
				merged = append(merged, change)
			}
		}
		next.levels[side] = append(merged, old...)
	}
	return &next, nil
}

func (b *OrderBook) normal() bool {
	return b != nil && b.meta.Synchronized && len(b.levels[Bid]) > 0 && len(b.levels[Ask]) > 0 && atMost(b.levels[Bid][0].Price, b.levels[Ask][0].Price)
}

func (b *OrderBook) HasDepth(side BookSide, n int) bool {
	checkBookSide(side)
	checkPeriod(n)
	return b != nil && (len(b.levels[side]) >= n || side == Bid && b.meta.CompleteBids || side == Ask && b.meta.CompleteAsks)
}

func (b *OrderBook) Ready(n int) bool {
	checkPeriod(n)
	return b.normal() && b.HasDepth(Bid, n) && b.HasDepth(Ask, n)
}

func (b *OrderBook) Spread() num.Num {
	if !b.normal() {
		return num.NaN()
	}
	return b.levels[Ask][0].Price.Sub(b.levels[Bid][0].Price)
}

func (b *OrderBook) MidPrice() num.Num {
	if !b.normal() {
		return num.NaN()
	}
	ask, bid := b.levels[Ask][0].Price, b.levels[Bid][0].Price
	return ask.Midpoint(bid, b.zero.Precision())
}

func (b *OrderBook) Depth(side BookSide, n int) num.Num {
	if !b.HasDepth(side, n) || !b.meta.Synchronized {
		return num.NaN()
	}
	levels := b.levels[side]
	sum := b.zero
	for _, level := range levels[:min(n, len(levels))] {
		sum = sum.Add(level.Amount)
	}
	return sum
}

func (b *OrderBook) Imbalance(n int) num.Num {
	if !b.Ready(n) {
		return num.NaN()
	}
	bid, ask := b.Depth(Bid, n), b.Depth(Ask, n)
	return bid.Sub(ask).Div(bid.Add(ask))
}
