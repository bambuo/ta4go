package ta

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"sync"
	"time"

	"github.com/biuware/ta4go/num"
)

// RealtimeSide 是逐笔成交的主动方。
type RealtimeSide uint8

const (
	RealtimeSideNone RealtimeSide = iota
	RealtimeSideBuy
	RealtimeSideSell
)

// RealtimeLiquidity 是逐笔成交的流动性分类。
type RealtimeLiquidity uint8

const (
	RealtimeLiquidityNone RealtimeLiquidity = iota
	RealtimeLiquidityMaker
	RealtimeLiquidityTaker
)

// RemainderCarryOverPolicy 决定成交量或成交额越界后侧边与流动性拆分的结转方式。
type RemainderCarryOverPolicy uint8

const (
	RemainderCarryNone RemainderCarryOverPolicy = iota
	RemainderCarryProportional
	RemainderCarryProportionalWithTradeCount
)

func (p RemainderCarryOverPolicy) String() string {
	switch p {
	case RemainderCarryNone:
		return "NONE"
	case RemainderCarryProportional:
		return "PROPORTIONAL"
	case RemainderCarryProportionalWithTradeCount:
		return "PROPORTIONAL_WITH_TRADE_COUNT"
	default:
		return fmt.Sprintf("REMAINDER_POLICY_%d", p)
	}
}

// BarBuilder 是单个 OHLCV K 线的增量构建器。
type BarBuilder interface {
	TimePeriod(time.Duration) BarBuilder
	BeginTime(time.Time) BarBuilder
	EndTime(time.Time) BarBuilder
	OpenPrice(num.Num) BarBuilder
	HighPrice(num.Num) BarBuilder
	LowPrice(num.Num) BarBuilder
	ClosePrice(num.Num) BarBuilder
	Volume(num.Num) BarBuilder
	Amount(num.Num) BarBuilder
	Trades(int64) BarBuilder
	AddTrade(at time.Time, volume, price num.Num) error
	AddClassifiedTrade(at time.Time, volume, price num.Num, side RealtimeSide, liquidity RealtimeLiquidity) error
	BindTo(*LiveSeries) BarBuilder
	Build() (Bar, error)
	Add() error
}

// BarBuilderFactory 按行情序列创建或复用 K 线构建器。
type BarBuilderFactory interface {
	CreateBarBuilder(series *LiveSeries) BarBuilder
}

func barNumFromFloat(prototype num.Num, value float64) num.Num {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return num.NaN()
	}
	if prototype.IsDouble() {
		return num.ExtendedDouble(value)
	}
	return elliottMonteCarloNumOfFloat(prototype, value)
}

func barNumFromString(prototype num.Num, value string) (num.Num, error) {
	if prototype.IsDouble() {
		parsed, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return num.NaN(), fmt.Errorf("解析浮点数值失败：%w", err)
		}
		return num.ExtendedDouble(parsed), nil
	}
	return num.ParsePrecision(value, prototype.Precision())
}

type barTradeState struct {
	prototype                num.Num
	realtimeBars             bool
	live                     *LiveSeries
	timePeriod               *time.Duration
	beginTime, endTime       *time.Time
	open, high, low, close   *num.Num
	volume, amount           *num.Num
	trades                   int64
	buyVolume, sellVolume    *num.Num
	buyAmount, sellAmount    *num.Num
	buyTrades, sellTrades    int64
	hasSideData              bool
	makerVolume, takerVolume *num.Num
	makerAmount, takerAmount *num.Num
	makerTrades, takerTrades int64
	hasLiquidityData         bool
}

func newBarTradeState(prototype num.Num, realtime bool) barTradeState {
	if prototype.IsNaN() {
		prototype = num.Double(0)
	}
	return barTradeState{prototype: prototype, realtimeBars: realtime}
}

//go:fix inline
func barNumPointer(value num.Num) *num.Num { return new(value) }

func (s *barTradeState) setOpen(value num.Num)         { s.open = new(value) }
func (s *barTradeState) setHigh(value num.Num)         { s.high = new(value) }
func (s *barTradeState) setLow(value num.Num)          { s.low = new(value) }
func (s *barTradeState) setClose(value num.Num)        { s.close = new(value) }
func (s *barTradeState) setVolume(value num.Num)       { s.volume = new(value) }
func (s *barTradeState) setAmount(value num.Num)       { s.amount = new(value) }
func (s *barTradeState) setBegin(value time.Time)      { utc := value.UTC(); s.beginTime = &utc }
func (s *barTradeState) setEnd(value time.Time)        { utc := value.UTC(); s.endTime = &utc }
func (s *barTradeState) setPeriod(value time.Duration) { s.timePeriod = &value }

func (s *barTradeState) addVolume(value num.Num) {
	if s.volume == nil {
		s.setVolume(value)
	} else {
		s.setVolume(s.volume.Add(value))
	}
}

func (s *barTradeState) addAmount(value num.Num) {
	if s.amount == nil {
		s.setAmount(value)
	} else {
		s.setAmount(s.amount.Add(value))
	}
}

func (s *barTradeState) tickPrice(value num.Num) {
	s.setClose(value)
	if s.open == nil {
		s.setOpen(value)
	}
	if s.high == nil || s.high.Less(value) {
		s.setHigh(value)
	}
	if s.low == nil || value.Less(*s.low) {
		s.setLow(value)
	}
}

func (s *barTradeState) recordTrade(volume, price num.Num, side RealtimeSide, liquidity RealtimeLiquidity) {
	if s.open == nil {
		s.setOpen(price)
		s.setHigh(price)
		s.setLow(price)
	} else {
		if s.high == nil || s.high.Less(price) {
			s.setHigh(price)
		}
		if s.low == nil || price.Less(*s.low) {
			s.setLow(price)
		}
	}
	s.setClose(price)
	s.addVolume(volume)
	tradeAmount := price.Mul(volume)
	s.addAmount(tradeAmount)
	s.trades++
	if side != RealtimeSideNone {
		s.hasSideData = true
		if side == RealtimeSideBuy {
			s.buyVolume = addOptionalNum(s.buyVolume, volume)
			s.buyAmount = addOptionalNum(s.buyAmount, tradeAmount)
			s.buyTrades++
		} else {
			s.sellVolume = addOptionalNum(s.sellVolume, volume)
			s.sellAmount = addOptionalNum(s.sellAmount, tradeAmount)
			s.sellTrades++
		}
	}
	if liquidity != RealtimeLiquidityNone {
		s.hasLiquidityData = true
		if liquidity == RealtimeLiquidityMaker {
			s.makerVolume = addOptionalNum(s.makerVolume, volume)
			s.makerAmount = addOptionalNum(s.makerAmount, tradeAmount)
			s.makerTrades++
		} else {
			s.takerVolume = addOptionalNum(s.takerVolume, volume)
			s.takerAmount = addOptionalNum(s.takerAmount, tradeAmount)
			s.takerTrades++
		}
	}
}

func addOptionalNum(current *num.Num, addend num.Num) *num.Num {
	if current == nil {
		return new(addend)
	}
	value := current.Add(addend)
	return &value
}

func (s *barTradeState) validateRealtime(side RealtimeSide, liquidity RealtimeLiquidity) error {
	if !s.realtimeBars && (side != RealtimeSideNone || liquidity != RealtimeLiquidityNone) {
		return errors.New("实时成交侧或流动性数据需要实时 K 线构建器")
	}
	if side > RealtimeSideSell || liquidity > RealtimeLiquidityTaker {
		return errors.New("成交侧或流动性枚举值无效")
	}
	return nil
}

func (s *barTradeState) bind(series *LiveSeries) error {
	if series == nil {
		return errors.New("K 线序列不能为空")
	}
	s.live = series
	if !s.prototype.IsDouble() && !s.prototype.IsNaN() && series.Window().Count == 0 {
		// 保持构建器自身原型；序列会在首次写入时学习相同类型。
	}
	return nil
}

func (s *barTradeState) resolveTime() (time.Duration, time.Time, time.Time, error) {
	var zero time.Time
	if s.timePeriod != nil {
		if s.beginTime != nil && s.endTime != nil {
			span := s.endTime.Sub(*s.beginTime)
			if span != *s.timePeriod {
				return 0, zero, zero, errors.New("起止时间差与给定 K 线周期不一致")
			}
		}
		if s.beginTime != nil {
			return *s.timePeriod, *s.beginTime, s.beginTime.Add(*s.timePeriod), nil
		}
		if s.endTime != nil {
			return *s.timePeriod, s.endTime.Add(-*s.timePeriod), *s.endTime, nil
		}
		return 0, zero, zero, errors.New("K 线开始时间不能为空")
	}
	if s.beginTime == nil || s.endTime == nil {
		return 0, zero, zero, errors.New("K 线周期不能为空")
	}
	period := s.endTime.Sub(*s.beginTime)
	return period, *s.beginTime, *s.endTime, nil
}

func (s *barTradeState) build() (Bar, error) {
	period, begin, end, err := s.resolveTime()
	if err != nil {
		return Bar{}, err
	}
	zero := s.prototype.FromFloat(0)
	valueOrZero := func(value *num.Num) num.Num {
		if value == nil {
			return zero
		}
		return *value
	}
	bar := Bar{End: end, Period: period, Open: valueOrZero(s.open), High: valueOrZero(s.high), Low: valueOrZero(s.low),
		Close: valueOrZero(s.close), Volume: valueOrZero(s.volume), Amount: valueOrZero(s.amount), Trades: s.trades}
	if s.high != nil && s.low != nil && s.high.Less(*s.low) {
		return Bar{}, errors.New("最高价不能低于最低价")
	}
	if s.high != nil && s.open != nil && s.high.Less(*s.open) || s.high != nil && s.close != nil && s.high.Less(*s.close) {
		return Bar{}, errors.New("最高价不能低于开盘价或收盘价")
	}
	if s.low != nil && s.open != nil && s.open.Less(*s.low) || s.low != nil && s.close != nil && s.close.Less(*s.low) {
		return Bar{}, errors.New("最低价不能高于开盘价或收盘价")
	}
	if s.volume != nil && s.volume.Less(zero) {
		return Bar{}, errors.New("成交量不能为负")
	}
	if s.amount != nil && s.amount.Less(zero) {
		return Bar{}, errors.New("成交额不能为负")
	}
	if s.trades < 0 {
		return Bar{}, errors.New("成交笔数不能为负")
	}
	if s.realtimeBars {
		bar.Realtime = true
		bar.HasSideData, bar.HasLiquidityData = s.hasSideData, s.hasLiquidityData
		bar.BuyVolume, bar.SellVolume = valueOrZero(s.buyVolume), valueOrZero(s.sellVolume)
		bar.BuyAmount, bar.SellAmount = valueOrZero(s.buyAmount), valueOrZero(s.sellAmount)
		bar.BuyTrades, bar.SellTrades = s.buyTrades, s.sellTrades
		bar.MakerVolume, bar.TakerVolume = valueOrZero(s.makerVolume), valueOrZero(s.takerVolume)
		bar.MakerAmount, bar.TakerAmount = valueOrZero(s.makerAmount), valueOrZero(s.takerAmount)
		bar.MakerTrades, bar.TakerTrades = s.makerTrades, s.takerTrades
	}
	_ = begin
	return bar, nil
}

func (s *barTradeState) appendBar(bar Bar) error {
	if s.live == nil {
		return errors.New("构建器尚未绑定 K 线序列")
	}
	_, err := s.live.Ingest(bar)
	return err
}

// TimeBarBuilder 按 UTC 纪元对齐的固定时间周期构建 K 线。
type TimeBarBuilder struct {
	state  barTradeState
	heikin *HeikinAshiBarBuilder
}

// NewDefaultTimeBarBuilder 使用 DoubleNum 兼容默认值创建时间 K 线构建器。
func NewDefaultTimeBarBuilder() *TimeBarBuilder {
	return NewTimeBarBuilder(num.Double(0), false)
}

// NewTimeBarBuilder 创建指定数值原型与实时标记的时间 K 线构建器。
func NewTimeBarBuilder(prototype num.Num, realtimeBars bool) *TimeBarBuilder {
	return &TimeBarBuilder{state: newBarTradeState(prototype, realtimeBars)}
}

func (b *TimeBarBuilder) TimePeriod(value time.Duration) BarBuilder {
	b.state.setPeriod(value)
	return b
}
func (b *TimeBarBuilder) BeginTime(value time.Time) BarBuilder { b.state.setBegin(value); return b }
func (b *TimeBarBuilder) EndTime(value time.Time) BarBuilder   { b.state.setEnd(value); return b }
func (b *TimeBarBuilder) OpenPrice(value num.Num) BarBuilder   { b.state.setOpen(value); return b }
func (b *TimeBarBuilder) HighPrice(value num.Num) BarBuilder   { b.state.setHigh(value); return b }
func (b *TimeBarBuilder) LowPrice(value num.Num) BarBuilder    { b.state.setLow(value); return b }
func (b *TimeBarBuilder) ClosePrice(value num.Num) BarBuilder  { b.state.setClose(value); return b }
func (b *TimeBarBuilder) Volume(value num.Num) BarBuilder      { b.state.setVolume(value); return b }
func (b *TimeBarBuilder) Amount(value num.Num) BarBuilder      { b.state.setAmount(value); return b }
func (b *TimeBarBuilder) Trades(value int64) BarBuilder        { b.state.trades = value; return b }

func (b *TimeBarBuilder) OpenPriceFloat(value float64) *TimeBarBuilder {
	b.state.setOpen(barNumFromFloat(b.state.prototype, value))
	return b
}
func (b *TimeBarBuilder) OpenPriceInt(value int64) *TimeBarBuilder {
	b.state.setOpen(elliottMonteCarloNumOfInt(b.state.prototype, value))
	return b
}
func (b *TimeBarBuilder) OpenPriceString(value string) (*TimeBarBuilder, error) {
	parsed, err := barNumFromString(b.state.prototype, value)
	if err == nil {
		b.state.setOpen(parsed)
	}
	return b, err
}

func (b *TimeBarBuilder) BindTo(series *LiveSeries) BarBuilder { _ = b.state.bind(series); return b }

func (b *TimeBarBuilder) Build() (Bar, error) { return b.buildBar() }

func (b *TimeBarBuilder) buildBar() (Bar, error) {
	if b.heikin == nil || b.heikin.previousOpen == nil || b.heikin.previousClose == nil {
		return b.state.build()
	}
	if b.state.open == nil || b.state.high == nil || b.state.low == nil || b.state.close == nil {
		return Bar{}, errors.New("Heikin-Ashi K 线缺少开盘、最高、最低或收盘价")
	}
	four := elliottMonteCarloNumOfInt(b.state.prototype, 4)
	two := elliottMonteCarloNumOfInt(b.state.prototype, 2)
	haClose := b.state.open.Add(*b.state.high).Add(*b.state.low).Add(*b.state.close).Div(four)
	haOpen := b.heikin.previousOpen.Add(*b.heikin.previousClose).Div(two)
	haHigh := b.state.high.Max(haOpen).Max(haClose)
	haLow := b.state.low.Min(haOpen).Min(haClose)
	originalOpen, originalHigh, originalLow, originalClose := b.state.open, b.state.high, b.state.low, b.state.close
	b.state.open, b.state.high, b.state.low, b.state.close = &haOpen, &haHigh, &haLow, &haClose
	result, err := b.state.build()
	b.state.open, b.state.high, b.state.low, b.state.close = originalOpen, originalHigh, originalLow, originalClose
	return result, err
}

func (b *TimeBarBuilder) Add() error {
	if b.state.amount == nil && b.state.close != nil && b.state.volume != nil {
		b.state.setAmount(b.state.close.Mul(*b.state.volume))
	}
	bar, err := b.buildBar()
	if err != nil {
		return err
	}
	return b.state.appendBar(bar)
}

func timeBarAlign(timePeriod time.Duration, at time.Time) (time.Time, error) {
	if timePeriod <= 0 {
		return time.Time{}, errors.New("时间周期必须为正")
	}
	nanos := big.NewInt(timePeriod.Nanoseconds())
	secondsNanos := new(big.Int).Mul(big.NewInt(at.Unix()), big.NewInt(1_000_000_000))
	total := new(big.Int).Add(secondsNanos, big.NewInt(int64(at.Nanosecond())))
	mod := new(big.Int).Mod(total, nanos) // 除数为正时对负数取模结果仍为非负
	aligned := new(big.Int).Sub(total, mod)
	second := new(big.Int)
	nano := new(big.Int)
	second.QuoRem(aligned, big.NewInt(1_000_000_000), nano)
	return time.Unix(second.Int64(), nano.Int64()).UTC(), nil
}

func timeBarWholePeriods(from, to time.Time, period time.Duration) (int64, error) {
	deltaSeconds := new(big.Int).Sub(big.NewInt(to.Unix()), big.NewInt(from.Unix()))
	elapsed := new(big.Int).Mul(deltaSeconds, big.NewInt(1_000_000_000))
	elapsed.Add(elapsed, big.NewInt(int64(to.Nanosecond()-from.Nanosecond())))
	periodNanos := big.NewInt(period.Nanoseconds())
	periods := new(big.Int).Quo(elapsed, periodNanos)
	if periods.Sign() < 0 || !periods.IsInt64() || periods.Int64() > math.MaxInt64/2 {
		return 0, errors.New("成交时间距当前 K 线过远")
	}
	return periods.Int64(), nil
}

func (b *TimeBarBuilder) ensureTimeRange(at time.Time) error {
	if b.state.beginTime == nil && b.state.endTime == nil {
		if b.state.timePeriod == nil {
			return errors.New("摄取成交前必须设置时间周期")
		}
		begin, err := timeBarAlign(*b.state.timePeriod, at)
		if err != nil {
			return err
		}
		b.state.setBegin(begin)
		b.state.setEnd(begin.Add(*b.state.timePeriod))
		return nil
	}
	if b.state.timePeriod == nil {
		return errors.New("摄取成交前必须设置时间周期")
	}
	if b.state.beginTime == nil {
		b.state.setBegin(b.state.endTime.Add(-*b.state.timePeriod))
	} else if b.state.endTime == nil {
		b.state.setEnd(b.state.beginTime.Add(*b.state.timePeriod))
	}
	return nil
}

func (b *TimeBarBuilder) hasTradeData() bool {
	return b.state.open != nil || b.state.close != nil || b.state.volume != nil || b.state.trades > 0
}

func (b *TimeBarBuilder) resetTradeState() {
	b.state.open, b.state.high, b.state.low, b.state.close = nil, nil, nil, nil
	b.state.volume, b.state.amount, b.state.trades = nil, nil, 0
	b.state.buyVolume, b.state.sellVolume, b.state.buyAmount, b.state.sellAmount = nil, nil, nil, nil
	b.state.buyTrades, b.state.sellTrades, b.state.hasSideData = 0, 0, false
	b.state.makerVolume, b.state.takerVolume, b.state.makerAmount, b.state.takerAmount = nil, nil, nil, nil
	b.state.makerTrades, b.state.takerTrades, b.state.hasLiquidityData = 0, 0, false
}

func (b *TimeBarBuilder) AddTrade(at time.Time, volume, price num.Num) error {
	return b.AddClassifiedTrade(at, volume, price, RealtimeSideNone, RealtimeLiquidityNone)
}

func (b *TimeBarBuilder) AddClassifiedTrade(at time.Time, volume, price num.Num, side RealtimeSide, liquidity RealtimeLiquidity) error {
	if err := b.state.validateRealtime(side, liquidity); err != nil {
		return err
	}
	if b.state.timePeriod == nil {
		return errors.New("摄取成交前必须设置时间周期")
	}
	if *b.state.timePeriod <= 0 {
		return errors.New("时间周期必须为正")
	}
	if b.state.live == nil {
		return errors.New("构建器尚未绑定 K 线序列")
	}
	if err := b.ensureTimeRange(at); err != nil {
		return err
	}
	if at.Before(*b.state.beginTime) {
		return fmt.Errorf("成交时间 %s 早于当前 K 线开始时间 %s", at, *b.state.beginTime)
	}
	if !at.Before(*b.state.endTime) {
		if b.hasTradeData() {
			if b.state.amount == nil && b.state.close != nil && b.state.volume != nil {
				b.state.setAmount(b.state.close.Mul(*b.state.volume))
			}
			bar, err := b.buildBar()
			if err != nil {
				return err
			}
			if err := b.state.appendBar(bar); err != nil {
				return err
			}
			b.resetTradeState()
		}
		oldEnd := *b.state.endTime
		periods, err := timeBarWholePeriods(oldEnd, at, *b.state.timePeriod)
		if err != nil {
			return err
		}
		begin := oldEnd.Add(time.Duration(periods) * *b.state.timePeriod)
		b.state.setBegin(begin)
		b.state.setEnd(begin.Add(*b.state.timePeriod))
	}
	b.state.recordTrade(volume, price, side, liquidity)
	bar, err := b.buildBar()
	if err != nil {
		return err
	}
	return b.state.appendBar(bar)
}

// HeikinAshiBarBuilder 在 TimeBarBuilder 基础上使用前一根变换后开收盘价平滑 K 线。
type HeikinAshiBarBuilder struct {
	*TimeBarBuilder
	previousOpen, previousClose *num.Num
}

func NewHeikinAshiBarBuilder(prototype num.Num) *HeikinAshiBarBuilder {
	base := NewTimeBarBuilder(prototype, false)
	result := &HeikinAshiBarBuilder{TimeBarBuilder: base}
	base.heikin = result
	return result
}

func (b *HeikinAshiBarBuilder) PreviousHeikinAshiOpenPrice(value num.Num) *HeikinAshiBarBuilder {
	b.previousOpen = new(value)
	return b
}
func (b *HeikinAshiBarBuilder) PreviousHeikinAshiClosePrice(value num.Num) *HeikinAshiBarBuilder {
	b.previousClose = new(value)
	return b
}

// TickBarBuilder 每接收固定笔数成交生成一根 K 线。
type TickBarBuilder struct {
	state             barTradeState
	tickCount, passed int
}

func NewTickBarBuilder(prototype num.Num, tickCount int, realtimeBars bool) (*TickBarBuilder, error) {
	if tickCount <= 0 {
		return nil, errors.New("tickCount 必须为正数")
	}
	b := &TickBarBuilder{tickCount: tickCount}
	b.reset()
	// reset 需要原型初始化，先构造状态。
	b.state = newBarTradeState(prototype, realtimeBars)
	b.reset()
	return b, nil
}

func (b *TickBarBuilder) reset() {
	proto := b.state.prototype
	if proto.IsNaN() {
		proto = num.Double(0)
	}
	zero := proto.FromFloat(0)
	b.state.timePeriod = nil
	b.state.beginTime, b.state.endTime = nil, nil
	b.state.open, b.state.close, b.state.amount = nil, nil, nil
	b.state.high, b.state.low, b.state.volume = new(zero), new(proto.FromFloat(math.MaxInt32)), new(zero)
	b.state.trades = 0
	b.state.buyVolume, b.state.sellVolume, b.state.buyAmount, b.state.sellAmount = nil, nil, nil, nil
	b.state.buyTrades, b.state.sellTrades, b.state.hasSideData = 0, 0, false
	b.state.makerVolume, b.state.takerVolume, b.state.makerAmount, b.state.takerAmount = nil, nil, nil, nil
	b.state.makerTrades, b.state.takerTrades, b.state.hasLiquidityData = 0, 0, false
}

func (b *TickBarBuilder) TimePeriod(value time.Duration) BarBuilder {
	d := b.state.timePeriod
	if d == nil {
		b.state.setPeriod(value)
	} else {
		b.state.setPeriod(*d + value)
	}
	return b
}
func (b *TickBarBuilder) BeginTime(value time.Time) BarBuilder { b.state.setBegin(value); return b }
func (b *TickBarBuilder) EndTime(value time.Time) BarBuilder   { b.state.setEnd(value); return b }
func (b *TickBarBuilder) OpenPrice(num.Num) BarBuilder         { panic("TickBar 只能由 closePrice 构建") }
func (b *TickBarBuilder) HighPrice(num.Num) BarBuilder         { panic("TickBar 只能由 closePrice 构建") }
func (b *TickBarBuilder) LowPrice(num.Num) BarBuilder          { panic("TickBar 只能由 closePrice 构建") }
func (b *TickBarBuilder) ClosePrice(value num.Num) BarBuilder  { b.state.tickPrice(value); return b }
func (b *TickBarBuilder) Volume(value num.Num) BarBuilder {
	b.state.volume = addOptionalNum(b.state.volume, value)
	return b
}
func (b *TickBarBuilder) Amount(value num.Num) BarBuilder      { b.state.addAmount(value); return b }
func (b *TickBarBuilder) Trades(value int64) BarBuilder        { b.state.trades += value; return b }
func (b *TickBarBuilder) BindTo(series *LiveSeries) BarBuilder { _ = b.state.bind(series); return b }
func (b *TickBarBuilder) Build() (Bar, error)                  { return b.state.build() }
func (b *TickBarBuilder) Add() error {
	b.passed++
	if b.passed%b.tickCount != 0 {
		return nil
	}
	if b.state.amount == nil && b.state.volume != nil && b.state.close != nil {
		b.state.setAmount(b.state.close.Mul(*b.state.volume))
	}
	bar, err := b.state.build()
	if err != nil {
		return err
	}
	if err = b.state.appendBar(bar); err != nil {
		return err
	}
	b.reset()
	return nil
}
func (b *TickBarBuilder) AddTrade(at time.Time, volume, price num.Num) error {
	return b.AddClassifiedTrade(at, volume, price, RealtimeSideNone, RealtimeLiquidityNone)
}
func (b *TickBarBuilder) AddClassifiedTrade(at time.Time, volume, price num.Num, side RealtimeSide, liquidity RealtimeLiquidity) error {
	if err := b.state.validateRealtime(side, liquidity); err != nil {
		return err
	}
	if b.state.endTime != nil && at.Before(*b.state.endTime) {
		return errors.New("成交时间早于当前 K 线结束时间")
	}
	if b.state.beginTime == nil {
		b.state.setBegin(at)
	}
	b.state.setEnd(at)
	b.state.tickPrice(price)
	b.state.addVolume(volume)
	b.state.trades++
	b.state.recordTradeClassificationOnly(volume, price, side, liquidity)
	return b.Add()
}

func (s *barTradeState) recordTradeClassificationOnly(volume, price num.Num, side RealtimeSide, liquidity RealtimeLiquidity) {
	amount := price.Mul(volume)
	if side != RealtimeSideNone {
		s.hasSideData = true
		if side == RealtimeSideBuy {
			s.buyVolume = addOptionalNum(s.buyVolume, volume)
			s.buyAmount = addOptionalNum(s.buyAmount, amount)
			s.buyTrades++
		} else {
			s.sellVolume = addOptionalNum(s.sellVolume, volume)
			s.sellAmount = addOptionalNum(s.sellAmount, amount)
			s.sellTrades++
		}
	}
	if liquidity != RealtimeLiquidityNone {
		s.hasLiquidityData = true
		if liquidity == RealtimeLiquidityMaker {
			s.makerVolume = addOptionalNum(s.makerVolume, volume)
			s.makerAmount = addOptionalNum(s.makerAmount, amount)
			s.makerTrades++
		} else {
			s.takerVolume = addOptionalNum(s.takerVolume, volume)
			s.takerAmount = addOptionalNum(s.takerAmount, amount)
			s.takerTrades++
		}
	}
}

type barCarrySnapshot struct {
	buyVolume, sellVolume, buyAmount, sellAmount, makerVolume, takerVolume, makerAmount, takerAmount *num.Num
	trades, buyTrades, sellTrades, makerTrades, takerTrades                                          int64
	hasSideData, hasLiquidityData                                                                    bool
}

func subtractOrNil(current *num.Num, remainder num.Num) *num.Num {
	if current == nil {
		return nil
	}
	updated := current.Sub(remainder)
	if updated.IsZero() {
		return nil
	}
	return &updated
}

func barShouldCarryCount(policy RemainderCarryOverPolicy, remainder num.Num, later *num.Num) bool {
	if policy != RemainderCarryProportionalWithTradeCount || later == nil || later.IsZero() {
		return false
	}
	two := later.FromFloat(2)
	return !remainder.Mul(two).Less(*later)
}

func (s *barTradeState) proportionalCarry(policy RemainderCarryOverPolicy, volumeRemainder num.Num, amountRemainder *num.Num, lastVol, lastPrice *num.Num, lastSide RealtimeSide, lastLiquidity RealtimeLiquidity) *barCarrySnapshot {
	if volumeRemainder.IsZero() || lastVol == nil || lastPrice == nil {
		return nil
	}
	amount := lastPrice.Mul(volumeRemainder)
	if amountRemainder != nil {
		amount = *amountRemainder
	}
	snap := &barCarrySnapshot{}
	carryCount := barShouldCarryCount(policy, volumeRemainder, lastVol)
	if lastSide != RealtimeSideNone {
		if lastSide == RealtimeSideBuy {
			s.buyVolume = subtractOrNil(s.buyVolume, volumeRemainder)
			s.buyAmount = subtractOrNil(s.buyAmount, amount)
			snap.buyVolume = new(volumeRemainder)
			snap.buyAmount = new(amount)
			if carryCount {
				s.buyTrades = max(0, s.buyTrades-1)
				snap.buyTrades = 1
			}
		} else {
			s.sellVolume = subtractOrNil(s.sellVolume, volumeRemainder)
			s.sellAmount = subtractOrNil(s.sellAmount, amount)
			snap.sellVolume = new(volumeRemainder)
			snap.sellAmount = new(amount)
			if carryCount {
				s.sellTrades = max(0, s.sellTrades-1)
				snap.sellTrades = 1
			}
		}
	}
	if lastLiquidity != RealtimeLiquidityNone {
		if lastLiquidity == RealtimeLiquidityMaker {
			s.makerVolume = subtractOrNil(s.makerVolume, volumeRemainder)
			s.makerAmount = subtractOrNil(s.makerAmount, amount)
			snap.makerVolume = new(volumeRemainder)
			snap.makerAmount = new(amount)
			if carryCount {
				s.makerTrades = max(0, s.makerTrades-1)
				snap.makerTrades = 1
			}
		} else {
			s.takerVolume = subtractOrNil(s.takerVolume, volumeRemainder)
			s.takerAmount = subtractOrNil(s.takerAmount, amount)
			snap.takerVolume = new(volumeRemainder)
			snap.takerAmount = new(amount)
			if carryCount {
				s.takerTrades = max(0, s.takerTrades-1)
				snap.takerTrades = 1
			}
		}
	}
	if carryCount {
		s.trades = max(0, s.trades-1)
		snap.trades = 1
	}
	snap.hasSideData = snap.buyVolume != nil || snap.sellVolume != nil
	snap.hasLiquidityData = snap.makerVolume != nil || snap.takerVolume != nil
	return snap
}

func (s *barTradeState) applyCarry(snap *barCarrySnapshot) {
	if snap == nil {
		return
	}
	s.buyVolume, s.sellVolume, s.buyAmount, s.sellAmount = snap.buyVolume, snap.sellVolume, snap.buyAmount, snap.sellAmount
	s.makerVolume, s.takerVolume, s.makerAmount, s.takerAmount = snap.makerVolume, snap.takerVolume, snap.makerAmount, snap.takerAmount
	s.trades, s.buyTrades, s.sellTrades, s.makerTrades, s.takerTrades = snap.trades, snap.buyTrades, snap.sellTrades, snap.makerTrades, snap.takerTrades
	s.hasSideData, s.hasLiquidityData = snap.hasSideData, snap.hasLiquidityData
}

// VolumeBarBuilder 在累计成交量达到阈值时生成 K 线并结转剩余成交量。
type VolumeBarBuilder struct {
	state                 barTradeState
	threshold             num.Num
	policy                RemainderCarryOverPolicy
	lastVolume, lastPrice *num.Num
	lastSide              RealtimeSide
	lastLiquidity         RealtimeLiquidity
}

func NewVolumeBarBuilder(prototype num.Num, threshold int, realtimeBars bool, policy RemainderCarryOverPolicy) (*VolumeBarBuilder, error) {
	if threshold <= 0 {
		return nil, errors.New("volumeThreshold 必须为正数")
	}
	if prototype.IsNaN() {
		prototype = num.Double(0)
	}
	b := &VolumeBarBuilder{threshold: elliottMonteCarloNumOfInt(prototype, int64(threshold)), policy: policy, state: newBarTradeState(prototype, realtimeBars)}
	b.reset()
	return b, nil
}
func (b *VolumeBarBuilder) reset() {
	b.state.timePeriod = nil
	b.state.beginTime, b.state.endTime = nil, nil
	zero := b.state.prototype.FromFloat(0)
	b.state.open, b.state.close, b.state.amount = nil, nil, nil
	b.state.high, b.state.low = new(zero), new(b.state.prototype.FromFloat(math.MaxInt32))
	b.state.trades = 0
	b.state.buyVolume, b.state.sellVolume, b.state.buyAmount, b.state.sellAmount = nil, nil, nil, nil
	b.state.buyTrades, b.state.sellTrades, b.state.hasSideData = 0, 0, false
	b.state.makerVolume, b.state.takerVolume, b.state.makerAmount, b.state.takerAmount = nil, nil, nil, nil
	b.state.makerTrades, b.state.takerTrades, b.state.hasLiquidityData = 0, 0, false
	b.lastVolume, b.lastPrice = nil, nil
	b.lastSide, b.lastLiquidity = RealtimeSideNone, RealtimeLiquidityNone
}
func (b *VolumeBarBuilder) TimePeriod(v time.Duration) BarBuilder {
	if b.state.timePeriod == nil {
		b.state.setPeriod(v)
	} else {
		b.state.setPeriod(*b.state.timePeriod + v)
	}
	return b
}
func (b *VolumeBarBuilder) BeginTime(v time.Time) BarBuilder { b.state.setBegin(v); return b }
func (b *VolumeBarBuilder) EndTime(v time.Time) BarBuilder   { b.state.setEnd(v); return b }
func (b *VolumeBarBuilder) OpenPrice(num.Num) BarBuilder {
	panic("VolumeBar 只能由 closePrice 构建")
}
func (b *VolumeBarBuilder) HighPrice(num.Num) BarBuilder {
	panic("VolumeBar 只能由 closePrice 构建")
}
func (b *VolumeBarBuilder) LowPrice(num.Num) BarBuilder {
	panic("VolumeBar 只能由 closePrice 构建")
}
func (b *VolumeBarBuilder) ClosePrice(v num.Num) BarBuilder { b.state.tickPrice(v); return b }
func (b *VolumeBarBuilder) Volume(v num.Num) BarBuilder     { b.state.addVolume(v); return b }
func (b *VolumeBarBuilder) Amount(v num.Num) BarBuilder     { b.state.addAmount(v); return b }
func (b *VolumeBarBuilder) Trades(v int64) BarBuilder       { b.state.trades += v; return b }
func (b *VolumeBarBuilder) BindTo(s *LiveSeries) BarBuilder { _ = b.state.bind(s); return b }
func (b *VolumeBarBuilder) Build() (Bar, error)             { return b.state.build() }
func (b *VolumeBarBuilder) Add() error {
	if b.state.volume == nil || b.state.volume.Less(b.threshold) {
		return nil
	}
	remainder := b.state.prototype.FromFloat(0)
	var snap *barCarrySnapshot
	if b.threshold.Less(*b.state.volume) {
		remainder = b.state.volume.Sub(b.threshold)
		b.state.volume = new(b.threshold)
		if b.policy != RemainderCarryNone {
			snap = b.state.proportionalCarry(b.policy, remainder, nil, b.lastVolume, b.lastPrice, b.lastSide, b.lastLiquidity)
		}
	}
	if b.state.amount == nil && b.state.close != nil {
		b.state.setAmount(b.state.close.Mul(*b.state.volume))
	}
	bar, err := b.state.build()
	if err != nil {
		return err
	}
	if err = b.state.appendBar(bar); err != nil {
		return err
	}
	b.state.volume = new(remainder)
	b.reset()
	b.state.applyCarry(snap)
	return nil
}
func (b *VolumeBarBuilder) AddTrade(at time.Time, volume, price num.Num) error {
	return b.AddClassifiedTrade(at, volume, price, RealtimeSideNone, RealtimeLiquidityNone)
}
func (b *VolumeBarBuilder) AddClassifiedTrade(at time.Time, volume, price num.Num, side RealtimeSide, liquidity RealtimeLiquidity) error {
	if err := b.state.validateRealtime(side, liquidity); err != nil {
		return err
	}
	if b.state.endTime != nil && at.Before(*b.state.endTime) {
		return errors.New("成交时间早于当前 K 线结束时间")
	}
	if b.state.beginTime == nil {
		b.state.setBegin(at)
	}
	b.state.setEnd(at)
	b.state.tickPrice(price)
	b.state.addVolume(volume)
	b.state.trades++
	b.lastVolume = new(volume)
	b.lastPrice = new(price)
	b.lastSide, b.lastLiquidity = side, liquidity
	b.state.recordTradeClassificationOnly(volume, price, side, liquidity)
	return b.Add()
}

// AmountBarBuilder 在累计成交额达到阈值时生成 K 线并结转剩余成交额。
type AmountBarBuilder struct {
	state                 barTradeState
	threshold             num.Num
	setAmountByVolume     bool
	policy                RemainderCarryOverPolicy
	distinctVolume        *num.Num
	lastVolume, lastPrice *num.Num
	lastSide              RealtimeSide
	lastLiquidity         RealtimeLiquidity
}

func NewAmountBarBuilder(prototype num.Num, threshold int, setAmountByVolume, realtimeBars bool, policy RemainderCarryOverPolicy) (*AmountBarBuilder, error) {
	if threshold <= 0 {
		return nil, errors.New("amountThreshold 必须为正数")
	}
	if prototype.IsNaN() {
		prototype = num.Double(0)
	}
	b := &AmountBarBuilder{threshold: elliottMonteCarloNumOfInt(prototype, int64(threshold)), setAmountByVolume: setAmountByVolume, policy: policy, state: newBarTradeState(prototype, realtimeBars)}
	b.reset()
	return b, nil
}
func (b *AmountBarBuilder) reset() {
	b.distinctVolume = nil
	b.state.timePeriod = nil
	b.state.beginTime, b.state.endTime = nil, nil
	b.state.open, b.state.close = nil, nil
	zero := b.state.prototype.FromFloat(0)
	b.state.high, b.state.low = new(zero), new(b.state.prototype.FromFloat(math.MaxInt32))
	b.state.trades = 0
	b.state.buyVolume, b.state.sellVolume, b.state.buyAmount, b.state.sellAmount = nil, nil, nil, nil
	b.state.buyTrades, b.state.sellTrades, b.state.hasSideData = 0, 0, false
	b.state.makerVolume, b.state.takerVolume, b.state.makerAmount, b.state.takerAmount = nil, nil, nil, nil
	b.state.makerTrades, b.state.takerTrades, b.state.hasLiquidityData = 0, 0, false
	b.lastVolume, b.lastPrice = nil, nil
	b.lastSide, b.lastLiquidity = RealtimeSideNone, RealtimeLiquidityNone
}
func (b *AmountBarBuilder) TimePeriod(v time.Duration) BarBuilder {
	if b.state.timePeriod == nil {
		b.state.setPeriod(v)
	} else {
		b.state.setPeriod(*b.state.timePeriod + v)
	}
	return b
}
func (b *AmountBarBuilder) BeginTime(v time.Time) BarBuilder { b.state.setBegin(v); return b }
func (b *AmountBarBuilder) EndTime(v time.Time) BarBuilder   { b.state.setEnd(v); return b }
func (b *AmountBarBuilder) OpenPrice(num.Num) BarBuilder {
	panic("AmountBar 只能由 closePrice 构建")
}
func (b *AmountBarBuilder) HighPrice(num.Num) BarBuilder {
	panic("AmountBar 只能由 closePrice 构建")
}
func (b *AmountBarBuilder) LowPrice(num.Num) BarBuilder {
	panic("AmountBar 只能由 closePrice 构建")
}
func (b *AmountBarBuilder) ClosePrice(v num.Num) BarBuilder { b.state.tickPrice(v); return b }
func (b *AmountBarBuilder) Volume(v num.Num) BarBuilder {
	b.distinctVolume = new(v)
	b.state.addVolume(v)
	return b
}
func (b *AmountBarBuilder) Amount(v num.Num) BarBuilder {
	if b.setAmountByVolume {
		panic("AmountBar amount 只能由 closePrice*volume 构建")
	}
	b.state.addAmount(v)
	return b
}
func (b *AmountBarBuilder) Trades(v int64) BarBuilder       { b.state.trades += v; return b }
func (b *AmountBarBuilder) BindTo(s *LiveSeries) BarBuilder { _ = b.state.bind(s); return b }
func (b *AmountBarBuilder) Build() (Bar, error)             { return b.state.build() }
func (b *AmountBarBuilder) Add() error {
	if b.setAmountByVolume {
		if b.state.close == nil || b.distinctVolume == nil {
			return errors.New("按成交量计算成交额时缺少收盘价或成交量")
		}
		b.state.addAmount(b.state.close.Mul(*b.distinctVolume))
	}
	if b.state.amount == nil || b.state.amount.Less(b.threshold) {
		return nil
	}
	amountRemainder := b.state.prototype.FromFloat(0)
	volumeRemainder := amountRemainder
	var snap *barCarrySnapshot
	if b.threshold.Less(*b.state.amount) {
		amountRemainder = b.state.amount.Sub(b.threshold)
		priceForDivision := b.state.close
		if (priceForDivision == nil || priceForDivision.IsZero()) && b.lastPrice != nil && !b.lastPrice.IsZero() {
			priceForDivision = b.lastPrice
		}
		if priceForDivision == nil || priceForDivision.IsZero() {
			return errors.New("存在成交额剩余但收盘价与最后成交价均为零")
		}
		volumeRemainder = amountRemainder.Div(*priceForDivision)
		b.state.setAmount(b.threshold)
		if b.state.volume == nil {
			return errors.New("缺少可结转的成交量")
		}
		b.state.setVolume(b.state.volume.Sub(volumeRemainder))
		if b.policy != RemainderCarryNone {
			snap = b.state.proportionalCarry(b.policy, volumeRemainder, &amountRemainder, b.lastVolume, b.lastPrice, b.lastSide, b.lastLiquidity)
		}
	}
	bar, err := b.state.build()
	if err != nil {
		return err
	}
	if err = b.state.appendBar(bar); err != nil {
		return err
	}
	b.state.setAmount(amountRemainder)
	b.state.setVolume(volumeRemainder)
	b.reset()
	b.state.applyCarry(snap)
	return nil
}
func (b *AmountBarBuilder) AddTrade(at time.Time, volume, price num.Num) error {
	return b.AddClassifiedTrade(at, volume, price, RealtimeSideNone, RealtimeLiquidityNone)
}
func (b *AmountBarBuilder) AddClassifiedTrade(at time.Time, volume, price num.Num, side RealtimeSide, liquidity RealtimeLiquidity) error {
	if err := b.state.validateRealtime(side, liquidity); err != nil {
		return err
	}
	if b.state.endTime != nil && at.Before(*b.state.endTime) {
		return errors.New("成交时间早于当前 K 线结束时间")
	}
	if b.state.beginTime == nil {
		b.state.setBegin(at)
	}
	b.state.setEnd(at)
	b.state.tickPrice(price)
	b.distinctVolume = new(volume)
	b.state.addVolume(volume)
	if !b.setAmountByVolume {
		b.state.addAmount(price.Mul(volume))
	}
	b.state.trades++
	b.lastVolume = new(volume)
	b.lastPrice = new(price)
	b.lastSide, b.lastLiquidity = side, liquidity
	b.state.recordTradeClassificationOnly(volume, price, side, liquidity)
	return b.Add()
}

// TimeBarBuilderFactory 创建无状态时间 K 线构建器。
type TimeBarBuilderFactory struct {
	period       *time.Duration
	realtimeBars bool
}

func NewTimeBarBuilderFactory(period time.Duration, realtimeBars ...bool) *TimeBarBuilderFactory {
	var p *time.Duration
	if period != 0 {
		if period < 0 {
			panic("timePeriod 必须为正数")
		}
		copy := period
		p = &copy
	}
	rt := false
	if len(realtimeBars) > 0 {
		rt = realtimeBars[0]
	}
	return &TimeBarBuilderFactory{period: p, realtimeBars: rt}
}
func NewDefaultTimeBarBuilderFactory() *TimeBarBuilderFactory { return &TimeBarBuilderFactory{} }
func (f *TimeBarBuilderFactory) CreateBarBuilder(series *LiveSeries) BarBuilder {
	if series == nil {
		panic("series 不能为空")
	}
	b := NewTimeBarBuilder(series.Prototype(), f.realtimeBars)
	if f.period != nil {
		b.TimePeriod(*f.period)
	}
	return b.BindTo(series)
}

// HeikinAshiBarBuilderFactory 每序列创建新的 Heikin-Ashi 构建器。
type HeikinAshiBarBuilderFactory struct{}

func (f *HeikinAshiBarBuilderFactory) CreateBarBuilder(series *LiveSeries) BarBuilder {
	if series == nil {
		panic("series 不能为空")
	}
	return NewHeikinAshiBarBuilder(series.Prototype()).BindTo(series)
}

// TickBarBuilderFactory 为每个序列缓存有状态 Tick 构建器。
type TickBarBuilderFactory struct {
	mu           sync.Mutex
	tickCount    int
	realtimeBars bool
	builders     map[*LiveSeries]*TickBarBuilder
}

func NewTickBarBuilderFactory(tickCount int, realtimeBars bool) (*TickBarBuilderFactory, error) {
	if tickCount <= 0 {
		return nil, errors.New("tickCount 必须为正数")
	}
	return &TickBarBuilderFactory{tickCount: tickCount, realtimeBars: realtimeBars, builders: map[*LiveSeries]*TickBarBuilder{}}, nil
}
func (f *TickBarBuilderFactory) CreateBarBuilder(series *LiveSeries) BarBuilder {
	if series == nil {
		panic("series 不能为空")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if b := f.builders[series]; b != nil {
		return b
	}
	b, _ := NewTickBarBuilder(series.Prototype(), f.tickCount, f.realtimeBars)
	b.BindTo(series)
	f.builders[series] = b
	return b
}

// VolumeBarBuilderFactory 为每个序列缓存有状态 Volume 构建器。
type VolumeBarBuilderFactory struct {
	mu           sync.Mutex
	threshold    int
	realtimeBars bool
	policy       RemainderCarryOverPolicy
	builders     map[*LiveSeries]*VolumeBarBuilder
}

func NewVolumeBarBuilderFactory(threshold int, realtimeBars bool, policy RemainderCarryOverPolicy) (*VolumeBarBuilderFactory, error) {
	if threshold <= 0 {
		return nil, errors.New("volumeThreshold 必须为正数")
	}
	return &VolumeBarBuilderFactory{threshold: threshold, realtimeBars: realtimeBars, policy: policy, builders: map[*LiveSeries]*VolumeBarBuilder{}}, nil
}
func (f *VolumeBarBuilderFactory) CreateBarBuilder(series *LiveSeries) BarBuilder {
	if series == nil {
		panic("series 不能为空")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if b := f.builders[series]; b != nil {
		return b
	}
	b, _ := NewVolumeBarBuilder(series.Prototype(), f.threshold, f.realtimeBars, f.policy)
	b.BindTo(series)
	f.builders[series] = b
	return b
}

// AmountBarBuilderFactory 为每个序列缓存有状态 Amount 构建器。
type AmountBarBuilderFactory struct {
	mu                              sync.Mutex
	threshold                       int
	setAmountByVolume, realtimeBars bool
	policy                          RemainderCarryOverPolicy
	builders                        map[*LiveSeries]*AmountBarBuilder
}

func NewAmountBarBuilderFactory(threshold int, setAmountByVolume, realtimeBars bool, policy RemainderCarryOverPolicy) (*AmountBarBuilderFactory, error) {
	if threshold <= 0 {
		return nil, errors.New("amountThreshold 必须为正数")
	}
	return &AmountBarBuilderFactory{threshold: threshold, setAmountByVolume: setAmountByVolume, realtimeBars: realtimeBars, policy: policy, builders: map[*LiveSeries]*AmountBarBuilder{}}, nil
}
func (f *AmountBarBuilderFactory) CreateBarBuilder(series *LiveSeries) BarBuilder {
	if series == nil {
		panic("series 不能为空")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if b := f.builders[series]; b != nil {
		return b
	}
	b, _ := NewAmountBarBuilder(series.Prototype(), f.threshold, f.setAmountByVolume, f.realtimeBars, f.policy)
	b.BindTo(series)
	f.builders[series] = b
	return b
}
