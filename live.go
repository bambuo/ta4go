package ta

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/biuware/ta4go/num"
)

// IngestAction 表示本次行情写入的操作类型。
type IngestAction string

const (
	Appended           IngestAction = "APPENDED"
	ReplacedLast       IngestAction = "REPLACED_LAST"
	ReplacedHistorical IngestAction = "REPLACED_HISTORICAL"
)

// IngestResult 保存写入时的绝对索引，后续淘汰不会改变该索引。
type IngestResult struct {
	Action IngestAction
	Index  int
}

// Window 表示同一时刻的行情窗口状态。
// Begin 和 End 均包含在窗口内，空序列中两者均为 -1。
// Revision 统计修订和清空操作，追加仅推进结束索引。
type Window struct {
	Begin, End, Removed, Count, Maximum int
	Revision                            int64
}

const historyCapacity = 64

// LiveSeries 是并发安全的滑动行情序列，使用 NewLiveSeries 创建。
type LiveSeries struct {
	mu               sync.RWMutex
	bars             []Bar
	removed, maximum int
	revision         int64
	changes          [historyCapacity]int
	prototype        num.Num
	hasPrototype     bool
	barFactory       BarBuilderFactory
	tradeBuilder     BarBuilder
	tradeMu          sync.Mutex
}

func NewLiveSeries(maximum int) *LiveSeries {
	checkPeriod(maximum)
	return &LiveSeries{maximum: maximum, barFactory: NewTimeBarBuilderFactory(0, true)}
}

// NewLiveSeriesWithPrototype 使用指定数值原型创建滑动序列。
func NewLiveSeriesWithPrototype(maximum int, prototype num.Num) *LiveSeries {
	checkPeriod(maximum)
	return &LiveSeries{maximum: maximum, prototype: prototype, hasPrototype: true, barFactory: NewTimeBarBuilderFactory(0, true)}
}

// NewLiveSeriesWithBarBuilderFactory 创建指定成交聚合工厂的滑动序列。
func NewLiveSeriesWithBarBuilderFactory(maximum int, prototype num.Num, factory BarBuilderFactory) *LiveSeries {
	if factory == nil {
		panic("K 线构建器工厂不能为空")
	}
	series := NewLiveSeriesWithPrototype(maximum, prototype)
	series.barFactory = factory
	return series
}

// BarBuilder 每次返回一个绑定到本序列的新构建器。
func (s *LiveSeries) BarBuilder() BarBuilder {
	s.mu.RLock()
	factory := s.barFactory
	s.mu.RUnlock()
	if factory == nil {
		factory = NewTimeBarBuilderFactory(0, true)
	}
	return factory.CreateBarBuilder(s)
}

// TradeBarBuilder 返回用于逐笔成交摄取的有状态构建器门面。
// 多个门面共享同一份构建状态，每次调用都在序列写锁内执行。
func (s *LiveSeries) TradeBarBuilder() BarBuilder {
	return &lockedTradeBarBuilder{series: s}
}

func (s *LiveSeries) tradeBarBuilderUnsafe() BarBuilder {
	s.mu.RLock()
	if builder := s.tradeBuilder; builder != nil {
		s.mu.RUnlock()
		return builder
	}
	factory := s.barFactory
	s.mu.RUnlock()
	if factory == nil {
		factory = NewTimeBarBuilderFactory(0, true)
	}
	candidate := factory.CreateBarBuilder(s)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tradeBuilder == nil {
		s.tradeBuilder = candidate
	}
	return s.tradeBuilder
}

// IngestTrade 使用已配置的交易构建器摄取一笔成交。
func (s *LiveSeries) IngestTrade(at time.Time, volume, price num.Num) error {
	return s.IngestClassifiedTrade(at, volume, price, RealtimeSideNone, RealtimeLiquidityNone)
}

// IngestClassifiedTrade 使用已配置的交易构建器摄取带侧与流动性信息的成交。
func (s *LiveSeries) IngestClassifiedTrade(at time.Time, volume, price num.Num, side RealtimeSide, liquidity RealtimeLiquidity) error {
	s.tradeMu.Lock()
	defer s.tradeMu.Unlock()
	prototype := s.Prototype()
	if volume.IsDouble() != prototype.IsDouble() || price.IsDouble() != prototype.IsDouble() {
		return errors.New("成交数值类型与序列数值工厂不一致")
	}
	return s.tradeBarBuilderUnsafe().AddClassifiedTrade(at, volume, price, side, liquidity)
}

// lockedTradeBarBuilder 通过写锁串行化对成交 K 线构造器的全部访问。
type lockedTradeBarBuilder struct {
	series *LiveSeries
}

func (b *lockedTradeBarBuilder) withLock(action func(BarBuilder) error) error {
	b.series.tradeMu.Lock()
	defer b.series.tradeMu.Unlock()
	return action(b.series.tradeBarBuilderUnsafe())
}

func (b *lockedTradeBarBuilder) config(action func(BarBuilder)) BarBuilder {
	_ = b.withLock(func(builder BarBuilder) error {
		action(builder)
		return nil
	})
	return b
}

func (b *lockedTradeBarBuilder) TimePeriod(value time.Duration) BarBuilder {
	return b.config(func(builder BarBuilder) { builder.TimePeriod(value) })
}
func (b *lockedTradeBarBuilder) BeginTime(value time.Time) BarBuilder {
	return b.config(func(builder BarBuilder) { builder.BeginTime(value) })
}
func (b *lockedTradeBarBuilder) EndTime(value time.Time) BarBuilder {
	return b.config(func(builder BarBuilder) { builder.EndTime(value) })
}
func (b *lockedTradeBarBuilder) OpenPrice(value num.Num) BarBuilder {
	return b.config(func(builder BarBuilder) { builder.OpenPrice(value) })
}
func (b *lockedTradeBarBuilder) HighPrice(value num.Num) BarBuilder {
	return b.config(func(builder BarBuilder) { builder.HighPrice(value) })
}
func (b *lockedTradeBarBuilder) LowPrice(value num.Num) BarBuilder {
	return b.config(func(builder BarBuilder) { builder.LowPrice(value) })
}
func (b *lockedTradeBarBuilder) ClosePrice(value num.Num) BarBuilder {
	return b.config(func(builder BarBuilder) { builder.ClosePrice(value) })
}
func (b *lockedTradeBarBuilder) Volume(value num.Num) BarBuilder {
	return b.config(func(builder BarBuilder) { builder.Volume(value) })
}
func (b *lockedTradeBarBuilder) Amount(value num.Num) BarBuilder {
	return b.config(func(builder BarBuilder) { builder.Amount(value) })
}
func (b *lockedTradeBarBuilder) Trades(value int64) BarBuilder {
	return b.config(func(builder BarBuilder) { builder.Trades(value) })
}
func (b *lockedTradeBarBuilder) AddTrade(at time.Time, volume, price num.Num) error {
	return b.withLock(func(builder BarBuilder) error { return builder.AddTrade(at, volume, price) })
}
func (b *lockedTradeBarBuilder) AddClassifiedTrade(at time.Time, volume, price num.Num, side RealtimeSide, liquidity RealtimeLiquidity) error {
	return b.withLock(func(builder BarBuilder) error {
		return builder.AddClassifiedTrade(at, volume, price, side, liquidity)
	})
}
func (b *lockedTradeBarBuilder) BindTo(series *LiveSeries) BarBuilder {
	return b.config(func(builder BarBuilder) { builder.BindTo(series) })
}
func (b *lockedTradeBarBuilder) Build() (Bar, error) {
	var result Bar
	err := b.withLock(func(builder BarBuilder) error {
		var buildErr error
		result, buildErr = builder.Build()
		return buildErr
	})
	return result, err
}
func (b *lockedTradeBarBuilder) Add() error {
	return b.withLock(func(builder BarBuilder) error { return builder.Add() })
}

// Prototype 返回构建器应使用的数值原型。
func (s *LiveSeries) Prototype() num.Num {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.hasPrototype {
		return s.prototype
	}
	return num.Int(0)
}

func (s *LiveSeries) window() Window {
	begin := s.removed
	if len(s.bars) == 0 {
		begin = -1
	}
	return Window{Begin: begin, End: s.removed + len(s.bars) - 1, Removed: s.removed, Count: len(s.bars), Maximum: s.maximum, Revision: s.revision}
}

func (s *LiveSeries) Window() Window {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.window()
}

// Snapshot 返回索引从零开始的独立快照及其原始绝对索引范围。
func (s *LiveSeries) Snapshot() (*Series, Window) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return &Series{bars: slices.Clone(s.bars)}, s.window()
}

// Bar 对已淘汰的非负索引返回当前窗口最早的 K 线。
func (s *LiveSeries) Bar(i int) Bar {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if i < 0 {
		panic("K 线索引不能为负")
	}
	return s.bars[max(0, i-s.removed)]
}

func (s *LiveSeries) changed(i int) {
	s.changes[s.revision%historyCapacity] = i
	s.revision++
}

func (s *LiveSeries) earliest(since int64) int {
	if since < 0 || since > s.revision || s.revision-since > historyCapacity {
		return 0
	}
	first := -1
	for r := since; r < s.revision; r++ {
		i := s.changes[r%historyCapacity]
		if first < 0 || i < first {
			first = i
		}
	}
	return first
}

// ChangesSince 返回最早修订的索引和当前窗口，未修订时索引为 -1。
func (s *LiveSeries) ChangesSince(revision int64) (int, Window) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.earliest(revision), s.window()
}

func (s *LiveSeries) trim() {
	if excess := len(s.bars) - s.maximum; excess > 0 {
		clear(s.bars[:excess])
		s.bars = s.bars[excess:]
		s.removed += excess
		if cap(s.bars) > 2*len(s.bars) {
			s.bars = slices.Clone(s.bars)
		}
	}
}

func (s *LiveSeries) SetMaximum(n int) error {
	if n <= 0 {
		return errors.New("最大 K 线数必须为正数")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.maximum = n
	s.trim()
	return nil
}

func (s *LiveSeries) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.bars) > 0 {
		s.changed(0)
	}
	s.bars = nil
	s.removed = 0
}

func (s *LiveSeries) ingest(b Bar) (IngestResult, error) {
	if !s.hasPrototype && len(s.bars) == 0 {
		s.prototype = b.Close
		s.hasPrototype = true
	}
	n := len(s.bars)
	if n == 0 || b.End.After(s.bars[n-1].End) {
		index := s.removed + n
		s.bars = append(s.bars, b)
		s.trim()
		return IngestResult{Appended, index}, nil
	}
	i, ok := slices.BinarySearchFunc(s.bars, b.End, func(bar Bar, end time.Time) int { return bar.End.Compare(end) })
	if !ok {
		return IngestResult{}, fmt.Errorf("无法在保留的历史窗口中插入结束时间为 %s 的 K 线", b.End)
	}
	s.bars[i] = b
	s.changed(s.removed + i)
	action := ReplacedHistorical
	if i == n-1 {
		action = ReplacedLast
	}
	return IngestResult{action, s.removed + i}, nil
}

// Ingest 追加新 K 线，或替换窗口内结束时间相同的 K 线。
func (s *LiveSeries) Ingest(b Bar) (IngestResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ingest(b)
}

// IngestBatch 稳定排序输入副本，并在同一写锁内按时间顺序处理。
// 发生错误时保留此前已经成功写入的行情。
func (s *LiveSeries) IngestBatch(bars []Bar) ([]IngestResult, error) {
	ordered := slices.Clone(bars)
	slices.SortStableFunc(ordered, func(a, b Bar) int { return a.End.Compare(b.End) })
	results := make([]IngestResult, 0, len(ordered))
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range ordered {
		r, err := s.ingest(b)
		if err != nil {
			return results, err
		}
		results = append(results, r)
	}
	return results, nil
}

func (b *Bar) AddPrice(price num.Num) {
	b.Close = price
	if b.High.Less(price) {
		b.High = price
	}
	if price.Less(b.Low) {
		b.Low = price
	}
}

func (b *Bar) AddTrade(volume, price num.Num) {
	b.AddPrice(price)
	b.Volume = b.Volume.Add(volume)
	b.Amount = b.Amount.Add(volume.Mul(price))
	b.Trades++
}

// AddClassifiedTrade 在普通成交更新之外累计实时侧与流动性分解。
func (b *Bar) AddClassifiedTrade(volume, price num.Num, side RealtimeSide, liquidity RealtimeLiquidity) error {
	if side > RealtimeSideSell || liquidity > RealtimeLiquidityTaker {
		return errors.New("成交侧或流动性分类无效")
	}
	b.AddTrade(volume, price)
	tradeAmount := price.Mul(volume)
	if side != RealtimeSideNone {
		b.HasSideData = true
		if side == RealtimeSideBuy {
			b.BuyVolume = b.BuyVolume.Add(volume)
			b.BuyAmount = b.BuyAmount.Add(tradeAmount)
			b.BuyTrades++
		} else {
			b.SellVolume = b.SellVolume.Add(volume)
			b.SellAmount = b.SellAmount.Add(tradeAmount)
			b.SellTrades++
		}
	}
	if liquidity != RealtimeLiquidityNone {
		b.HasLiquidityData = true
		if liquidity == RealtimeLiquidityMaker {
			b.MakerVolume = b.MakerVolume.Add(volume)
			b.MakerAmount = b.MakerAmount.Add(tradeAmount)
			b.MakerTrades++
		} else {
			b.TakerVolume = b.TakerVolume.Add(volume)
			b.TakerAmount = b.TakerAmount.Add(tradeAmount)
			b.TakerTrades++
		}
	}
	return nil
}

func (s *LiveSeries) AddPrice(price num.Num) error         { return s.update(price, nil) }
func (s *LiveSeries) AddTrade(volume, price num.Num) error { return s.update(price, &volume) }

// AddClassifiedTrade 将带侧与流动性信息的成交更新到当前最后一根 K 线。
func (s *LiveSeries) AddClassifiedTrade(volume, price num.Num, side RealtimeSide, liquidity RealtimeLiquidity) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := len(s.bars) - 1
	if i < 0 {
		return errors.New("当前没有 K 线")
	}
	if err := s.bars[i].AddClassifiedTrade(volume, price, side, liquidity); err != nil {
		return err
	}
	s.changed(s.removed + i)
	return nil
}

func (s *LiveSeries) update(price num.Num, volume *num.Num) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := len(s.bars) - 1
	if i < 0 {
		return errors.New("当前没有 K 线")
	}
	if volume == nil {
		s.bars[i].AddPrice(price)
	} else {
		s.bars[i].AddTrade(*volume, price)
	}
	s.changed(s.removed + i)
	return nil
}
