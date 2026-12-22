package ta

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/biuware/ta4go/num"
)

// BarAggregator 将一组 K 线合并为新的 K 线序列。
type BarAggregator interface {
	Aggregate(bars []Bar) ([]Bar, error)
}

func elliottAggregatorBarBegin(bar Bar) time.Time {
	return bar.End.Add(-bar.Period)
}

// RequireEvenBarIntervals 验证源 K 线周期一致、连续且为正，并返回公共周期。
func RequireEvenBarIntervals(aggregatorName string, bars []Bar) (time.Duration, error) {
	if len(bars) == 0 {
		return 0, nil
	}
	validate := func(index int, bar Bar) error {
		if bar.Period <= 0 {
			return fmt.Errorf("%s 需要正的源周期：第 %d 根周期为 %s", aggregatorName, index, bar.Period)
		}
		if bar.End.IsZero() {
			return fmt.Errorf("%s 需要非空时间戳：第 %d 根结束时间为空", aggregatorName, index)
		}
		return nil
	}
	first := bars[0]
	if err := validate(0, first); err != nil {
		return 0, err
	}
	expectedPeriod := first.Period
	previous := first
	for i := 1; i < len(bars); i++ {
		current := bars[i]
		if err := validate(i, current); err != nil {
			return 0, err
		}
		if current.Period != expectedPeriod {
			return 0, fmt.Errorf("%s 需要一致的源周期：第 %d 根周期为 %s，预期为 %s", aggregatorName, i, current.Period, expectedPeriod)
		}
		if !elliottAggregatorBarBegin(current).Equal(previous.End) {
			return 0, fmt.Errorf("%s 需要连续源区间：第 %d 根始于 %s，但上一根结束于 %s", aggregatorName, i, elliottAggregatorBarBegin(current), previous.End)
		}
		previous = current
	}
	return expectedPeriod, nil
}

func elliottAggregatorRequirePositive(value num.Num, name string) error {
	if !finiteNumber(value) {
		return fmt.Errorf("%s 必须有限", name)
	}
	zero := value.FromFloat(0)
	if !zero.Less(value) {
		return fmt.Errorf("%s 必须大于零", name)
	}
	return nil
}

func elliottAggregatorResolveNum(prototype, value num.Num) (num.Num, error) {
	if prototype.IsDouble() {
		f := value.Float64()
		if !finite64(f) {
			return num.NaN(), errors.New("聚合阈值不能为 NaN 或无穷大")
		}
		return num.Double(f), nil
	}
	if value.IsDouble() {
		return prototype.FromFloat(value.Float64()), nil
	}
	if value.Precision() == prototype.Precision() {
		return value, nil
	}
	return num.ParsePrecision(value.String(), prototype.Precision())
}

// DurationBarAggregator 按固定目标时间周期汇总 K 线。
type DurationBarAggregator struct {
	TimePeriod    time.Duration
	OnlyFinalBars bool
}

// NewDurationBarAggregator 创建仅输出完整目标周期的聚合器。
func NewDurationBarAggregator(period time.Duration) (*DurationBarAggregator, error) {
	return NewDurationBarAggregatorWithFinal(period, true)
}

// NewDurationBarAggregatorWithFinal 创建可配置是否输出末尾未完成 K 线的聚合器。
func NewDurationBarAggregatorWithFinal(period time.Duration, onlyFinalBars bool) (*DurationBarAggregator, error) {
	if period <= 0 {
		return nil, fmt.Errorf("timePeriod 必须为正周期：%s", period)
	}
	return &DurationBarAggregator{TimePeriod: period, OnlyFinalBars: onlyFinalBars}, nil
}

func (a *DurationBarAggregator) Aggregate(bars []Bar) ([]Bar, error) {
	aggregated := make([]Bar, 0)
	if len(bars) == 0 {
		return aggregated, nil
	}
	actualPeriod := bars[0].Period
	if actualPeriod <= 0 {
		return nil, fmt.Errorf("源 K 线周期必须为正：%s", actualPeriod)
	}
	if a.TimePeriod%actualPeriod != 0 {
		return nil, errors.New("无法聚合 K 线：目标周期必须是实际源周期的整数倍")
	}
	zero := bars[0].Close.FromFloat(0)
	for i := 0; i < len(bars); {
		bar := bars[i]
		beginTime := elliottAggregatorBarBegin(bar)
		open := bar.Open
		high := bar.High
		low := bar.Low
		closePrice := zero
		volume, amount := zero, zero
		trades := int64(0)
		var sumDuration time.Duration
		for sumDuration < a.TimePeriod {
			if i < len(bars) {
				if elliottAggregatorBarBegin(bars[i]).Sub(beginTime) >= a.TimePeriod {
					break
				}
				bar = bars[i]
				if high.Less(bar.High) {
					high = bar.High
				}
				if bar.Low.Less(low) {
					low = bar.Low
				}
				closePrice = bar.Close
				volume = volume.Add(bar.Volume)
				amount = amount.Add(bar.Amount)
				if bar.Trades != 0 {
					trades += bar.Trades
				}
			}
			sumDuration += actualPeriod
			i++
		}
		if !a.OnlyFinalBars || i <= len(bars) {
			aggregated = append(aggregated, Bar{
				Period: a.TimePeriod, End: beginTime.Add(a.TimePeriod), Open: open, High: high, Low: low,
				Close: closePrice, Volume: volume, Amount: amount, Trades: trades,
			})
		}
	}
	return aggregated, nil
}

// HeikinAshiBarAggregator 按 Heikin-Ashi 公式转换 K 线。
type HeikinAshiBarAggregator struct{}

func NewHeikinAshiBarAggregator() *HeikinAshiBarAggregator { return &HeikinAshiBarAggregator{} }

func (a *HeikinAshiBarAggregator) Aggregate(bars []Bar) ([]Bar, error) {
	result := make([]Bar, 0, len(bars))
	var previousOpen, previousClose num.Num
	hasPrevious := false
	for _, bar := range bars {
		if !hasPrevious {
			result = append(result, bar)
			previousOpen, previousClose = bar.Open, bar.Close
			hasPrevious = true
			continue
		}
		prototype := bar.Open
		four := prototype.FromFloat(4)
		two := prototype.FromFloat(2)
		haClose := bar.Open.Add(bar.High).Add(bar.Low).Add(bar.Close).Div(four)
		haOpen := previousOpen.Add(previousClose).Div(two)
		haHigh := bar.High.Max(haOpen).Max(haClose)
		haLow := bar.Low.Min(haOpen).Min(haClose)
		result = append(result, Bar{
			Period: bar.Period, End: bar.End, Open: haOpen, High: haHigh, Low: haLow, Close: haClose,
			Volume: bar.Volume, Amount: bar.Amount, Trades: bar.Trades,
		})
		previousOpen, previousClose = haOpen, haClose
	}
	return result, nil
}

type elliottMutableAggregationWindow struct {
	zero                   num.Num
	hasValue               bool
	beginTime, endTime     time.Time
	open, high, low, close num.Num
	volume, amount         num.Num
	trades                 int64
}

func newElliottMutableAggregationWindow(zero num.Num) *elliottMutableAggregationWindow {
	return &elliottMutableAggregationWindow{zero: zero, volume: zero, amount: zero}
}

func (w *elliottMutableAggregationWindow) add(bar Bar) {
	if !w.hasValue {
		w.beginTime = elliottAggregatorBarBegin(bar)
		w.open = bar.Open
		w.high = bar.High
		w.low = bar.Low
		w.hasValue = true
	} else {
		if w.high.Less(bar.High) {
			w.high = bar.High
		}
		if bar.Low.Less(w.low) {
			w.low = bar.Low
		}
	}
	w.endTime = bar.End
	w.close = bar.Close
	w.volume = w.volume.Add(bar.Volume)
	w.amount = w.amount.Add(bar.Amount)
	w.trades += bar.Trades
}

func (w *elliottMutableAggregationWindow) reset() {
	w.hasValue = false
	w.beginTime, w.endTime = time.Time{}, time.Time{}
	w.open, w.high, w.low, w.close = num.Num{}, num.Num{}, num.Num{}, num.Num{}
	w.volume, w.amount = w.zero, w.zero
	w.trades = 0
}

func (w *elliottMutableAggregationWindow) buildTimeBar() Bar {
	return Bar{
		Period: w.endTime.Sub(w.beginTime), End: w.endTime, Open: w.open, High: w.high, Low: w.low,
		Close: w.close, Volume: w.volume, Amount: w.amount, Trades: w.trades,
	}
}

func elliottAggregateByThreshold(bars []Bar, zero num.Num, onlyFinalBars bool, complete func(*elliottMutableAggregationWindow) bool) []Bar {
	aggregated := make([]Bar, 0)
	if len(bars) == 0 {
		return aggregated
	}
	window := newElliottMutableAggregationWindow(zero)
	for _, bar := range bars {
		window.add(bar)
		if complete(window) {
			aggregated = append(aggregated, window.buildTimeBar())
			window.reset()
		}
	}
	if !onlyFinalBars && window.hasValue {
		aggregated = append(aggregated, window.buildTimeBar())
	}
	return aggregated
}

// VolumeBarAggregator 在累计成交量达到阈值时关闭 K 线。
type VolumeBarAggregator struct {
	VolumeThreshold num.Num
	OnlyFinalBars   bool
}

// NewVolumeBarAggregator 创建仅输出已完成成交量 K 线的聚合器。
func NewVolumeBarAggregator(threshold num.Num) (*VolumeBarAggregator, error) {
	return NewVolumeBarAggregatorWithFinal(threshold, true)
}

// NewVolumeBarAggregatorWithFinal 创建可保留末尾未完成 K 线的成交量聚合器。
func NewVolumeBarAggregatorWithFinal(threshold num.Num, onlyFinalBars bool) (*VolumeBarAggregator, error) {
	if err := elliottAggregatorRequirePositive(threshold, "volumeThreshold"); err != nil {
		return nil, err
	}
	return &VolumeBarAggregator{VolumeThreshold: threshold, OnlyFinalBars: onlyFinalBars}, nil
}

func (a *VolumeBarAggregator) Aggregate(bars []Bar) ([]Bar, error) {
	if len(bars) == 0 {
		return []Bar{}, nil
	}
	if _, err := RequireEvenBarIntervals("VolumeBarAggregator", bars); err != nil {
		return nil, err
	}
	prototype := bars[0].Close
	resolved, err := elliottAggregatorResolveNum(prototype, a.VolumeThreshold)
	if err != nil {
		return nil, err
	}
	zero := prototype.FromFloat(0)
	return elliottAggregateByThreshold(bars, zero, a.OnlyFinalBars, func(window *elliottMutableAggregationWindow) bool {
		return !window.volume.Less(resolved)
	}), nil
}

// RangeBarAggregator 在累计最高最低区间达到阈值时关闭 K 线。
type RangeBarAggregator struct {
	RangeSize     num.Num
	OnlyFinalBars bool
}

// NewRangeBarAggregator 创建仅输出已完成区间 K 线的聚合器。
func NewRangeBarAggregator(rangeSize num.Num) (*RangeBarAggregator, error) {
	return NewRangeBarAggregatorWithFinal(rangeSize, true)
}

// NewRangeBarAggregatorWithFinal 创建可保留末尾未完成 K 线的区间聚合器。
func NewRangeBarAggregatorWithFinal(rangeSize num.Num, onlyFinalBars bool) (*RangeBarAggregator, error) {
	if err := elliottAggregatorRequirePositive(rangeSize, "rangeSize"); err != nil {
		return nil, err
	}
	return &RangeBarAggregator{RangeSize: rangeSize, OnlyFinalBars: onlyFinalBars}, nil
}

func (a *RangeBarAggregator) Aggregate(bars []Bar) ([]Bar, error) {
	if len(bars) == 0 {
		return []Bar{}, nil
	}
	if _, err := RequireEvenBarIntervals("RangeBarAggregator", bars); err != nil {
		return nil, err
	}
	prototype := bars[0].Close
	resolved, err := elliottAggregatorResolveNum(prototype, a.RangeSize)
	if err != nil {
		return nil, err
	}
	zero := prototype.FromFloat(0)
	return elliottAggregateByThreshold(bars, zero, a.OnlyFinalBars, func(window *elliottMutableAggregationWindow) bool {
		currentRange := zero
		if window.hasValue {
			currentRange = window.high.Sub(window.low)
		}
		return !currentRange.Less(resolved)
	}), nil
}

// RenkoBarAggregator 根据收盘价波动生成 Renko 砖块。
type RenkoBarAggregator struct {
	BoxSize        num.Num
	ReversalAmount int
}

// NewRenkoBarAggregator 创建默认双砖反转的 Renko 聚合器。
func NewRenkoBarAggregator(boxSize num.Num) (*RenkoBarAggregator, error) {
	return NewRenkoBarAggregatorWithReversal(boxSize, 2)
}

// NewRenkoBarAggregatorWithReversal 创建指定反转砖数的 Renko 聚合器。
func NewRenkoBarAggregatorWithReversal(boxSize num.Num, reversalAmount int) (*RenkoBarAggregator, error) {
	if err := elliottAggregatorRequirePositive(boxSize, "boxSize"); err != nil {
		return nil, err
	}
	if reversalAmount <= 0 {
		return nil, errors.New("reversalAmount 必须大于零")
	}
	return &RenkoBarAggregator{BoxSize: boxSize, ReversalAmount: reversalAmount}, nil
}

type elliottRenkoDirection uint8

const (
	elliottRenkoNone elliottRenkoDirection = iota
	elliottRenkoUp
	elliottRenkoDown
)

func (a *RenkoBarAggregator) Aggregate(bars []Bar) ([]Bar, error) {
	renkoBars := make([]Bar, 0)
	if len(bars) == 0 {
		return renkoBars, nil
	}
	sourcePeriod, err := RequireEvenBarIntervals("RenkoBarAggregator", bars)
	if err != nil {
		return nil, err
	}
	prototype := bars[0].Close
	resolvedBoxSize, err := elliottAggregatorResolveNum(prototype, a.BoxSize)
	if err != nil {
		return nil, err
	}
	reversalFactor := prototype.FromFloat(float64(a.ReversalAmount))
	reversalDistance := resolvedBoxSize.Mul(reversalFactor)
	zero := prototype.FromFloat(0)
	requireClose := func(bar Bar, index int) (num.Num, error) {
		if !finiteNumber(bar.Close) {
			return num.NaN(), fmt.Errorf("RenkoBarAggregator 需要所有源 K 线具有有限收盘价，索引 %d 缺失", index)
		}
		return bar.Close, nil
	}
	lastBrickClose, err := requireClose(bars[0], 0)
	if err != nil {
		return nil, err
	}
	direction := elliottRenkoNone
	pendingVolume, pendingAmount := zero, zero
	var pendingTrades int64
	nextBrickEndTime := bars[0].End
	for i, sourceBar := range bars {
		closePrice, err := requireClose(sourceBar, i)
		if err != nil {
			return nil, err
		}
		pendingVolume = pendingVolume.Add(sourceBar.Volume)
		pendingAmount = pendingAmount.Add(sourceBar.Amount)
		pendingTrades += sourceBar.Trades
		emittedFromCurrent := false
		emitBrick := func(positive bool) {
			openPrice := lastBrickClose
			closeValue := lastBrickClose.Sub(resolvedBoxSize)
			if positive {
				closeValue = lastBrickClose.Add(resolvedBoxSize)
			}
			brickEndTime := nextBrickEndTime
			if sourceBar.End.After(nextBrickEndTime) {
				brickEndTime = sourceBar.End
			}
			volume, amount, trades := pendingVolume, pendingAmount, pendingTrades
			if emittedFromCurrent {
				volume, amount, trades = zero, zero, 0
			}
			highPrice, lowPrice := openPrice.Max(closeValue), openPrice.Min(closeValue)
			renkoBars = append(renkoBars, Bar{
				Period: sourcePeriod, End: brickEndTime, Open: openPrice, High: highPrice, Low: lowPrice,
				Close: closeValue, Volume: volume, Amount: amount, Trades: trades,
			})
			lastBrickClose = closeValue
			if positive {
				direction = elliottRenkoUp
			} else {
				direction = elliottRenkoDown
			}
			nextBrickEndTime = brickEndTime.Add(sourcePeriod)
			if !emittedFromCurrent {
				pendingVolume, pendingAmount, pendingTrades = zero, zero, 0
				emittedFromCurrent = true
			}
		}
		if direction == elliottRenkoUp || direction == elliottRenkoNone {
			for !closePrice.Less(lastBrickClose.Add(resolvedBoxSize)) {
				emitBrick(true)
			}
		}
		if direction == elliottRenkoNone {
			for !lastBrickClose.Sub(resolvedBoxSize).Less(closePrice) {
				emitBrick(false)
			}
		}
		if direction == elliottRenkoUp && !lastBrickClose.Sub(reversalDistance).Less(closePrice) {
			for !lastBrickClose.Sub(resolvedBoxSize).Less(closePrice) {
				emitBrick(false)
			}
		}
		if direction == elliottRenkoDown {
			for !lastBrickClose.Sub(resolvedBoxSize).Less(closePrice) {
				emitBrick(false)
			}
			if !closePrice.Less(lastBrickClose.Add(reversalDistance)) {
				for !closePrice.Less(lastBrickClose.Add(resolvedBoxSize)) {
					emitBrick(true)
				}
			}
		}
	}
	return renkoBars, nil
}

// AggregateBarSeries 使用给定聚合器处理行情快照并返回新快照。
func AggregateBarSeries(series *Series, aggregator BarAggregator) (*Series, error) {
	if series == nil {
		return nil, errors.New("聚合需要行情")
	}
	if aggregator == nil {
		return nil, errors.New("聚合需要聚合器")
	}
	bars, err := aggregator.Aggregate(slices.Clone(series.bars))
	if err != nil {
		return nil, err
	}
	return NewSeries(bars)
}
