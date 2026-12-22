// Package bots 提供移动 K 线实时交易机器人示例。
package bots

import (
	"errors"
	"math/rand"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// TradeEvent 记录机器人实际完成的入场或离场。
type TradeEvent struct {
	Action string
	Index  int
	Price  num.Num
	Amount num.Num
}

// SimulationResult 保存最终滑动窗口、交易记录和事件顺序。
type SimulationResult struct {
	Series *ta.LiveSeries
	Record ta.Record
	Events []TradeEvent
}

// PriceGenerator 产生下一根随机 K 线，测试可注入确定性生成器。
type PriceGenerator func(state *GeneratorState, rng *rand.Rand, timestamp time.Time) (ta.Bar, error)

// GeneratorState 保存随机游走机器人最近收盘价与结束时间。
type GeneratorState struct {
	LastClose   num.Num
	LastEndTime time.Time
}

// GenerateRandomBar 在最近收盘价基础上产生 ±3% 的随机游走，并保证结束时间严格递增。
func GenerateRandomBar(state *GeneratorState, rng *rand.Rand, timestamp time.Time) (ta.Bar, error) {
	if state == nil || rng == nil {
		return ta.Bar{}, errors.New("随机 K 线生成需要状态和随机源")
	}
	prototype := state.LastClose
	if prototype.IsNaN() {
		return ta.Bar{}, errors.New("最近收盘价无效")
	}
	rangeValue := prototype.FromFloat(0.03)
	open := state.LastClose
	low := open.Sub(rangeValue.Mul(prototype.FromFloat(rng.Float64())))
	high := open.Add(rangeValue.Mul(prototype.FromFloat(rng.Float64())))
	position := high.Sub(low).Mul(prototype.FromFloat(rng.Float64()))
	closePrice := low.Add(position)
	state.LastClose = closePrice
	end := timestamp.UTC()
	if !state.LastEndTime.IsZero() && !end.After(state.LastEndTime) {
		end = state.LastEndTime.Add(time.Nanosecond)
	}
	state.LastEndTime = end
	one := prototype.FromFloat(1)
	return ta.Bar{Period: 24 * time.Hour, End: end, Open: open, High: high, Low: low, Close: closePrice, Volume: one, Amount: one}, nil
}

func initializeMovingSeries(initial *ta.Series, maxBars int) (*ta.LiveSeries, GeneratorState, error) {
	if initial == nil || initial.Len() == 0 || maxBars <= 0 {
		return nil, GeneratorState{}, errors.New("移动 K 线机器人需要非空行情和正窗口上限")
	}
	prototype := initial.Bar(initial.Len() - 1).Close
	// 先按原始长度装载，再缩小窗口，使后续绝对索引保持不变。
	live := ta.NewLiveSeriesWithPrototype(initial.Len(), prototype)
	for i := range initial.Len() {
		if _, err := live.Ingest(initial.Bar(i)); err != nil {
			return nil, GeneratorState{}, err
		}
	}
	if err := live.SetMaximum(maxBars); err != nil {
		return nil, GeneratorState{}, err
	}
	last := initial.Bar(initial.Len() - 1)
	return live, GeneratorState{LastClose: last.Close, LastEndTime: last.End}, nil
}

func liveSignal(snapshot *ta.Series, enter bool) bool {
	if snapshot.Len() < 12 {
		return false
	}
	closePrice := snapshot.Close()
	sma := closePrice.SMA(12)
	index := snapshot.Len() - 1
	if enter {
		// 入场信号要求 SMA 严格大于收盘价。
		return closePrice.Value(index).Less(sma.Value(index))
	}
	// 离场信号要求 SMA 严格小于收盘价。
	return sma.Value(index).Less(closePrice.Value(index))
}

// RunSimulation 在给定的初始 Bitstamp 类行情上追加 iterationCount 根随机 K 线。
// 买单数量固定为十单位，正数窗口上限保留最后 maxBars 根。
func RunSimulation(initial *ta.Series, maxBars, iterationCount int, seed int64, tickDelay time.Duration, generator PriceGenerator) (SimulationResult, error) {
	if iterationCount < 0 {
		return SimulationResult{}, errors.New("迭代次数不能为负")
	}
	if tickDelay < 0 {
		return SimulationResult{}, errors.New("tick 延迟不能为负")
	}
	live, state, err := initializeMovingSeries(initial, maxBars)
	if err != nil {
		return SimulationResult{}, err
	}
	if generator == nil {
		generator = GenerateRandomBar
	}
	rng := rand.New(rand.NewSource(seed))
	prototype := state.LastClose
	amount := prototype.FromFloat(10)
	timestamp := state.LastEndTime.Add(time.Second)
	var record ta.Record
	var events []TradeEvent
	for range iterationCount {
		if tickDelay > 0 {
			time.Sleep(tickDelay)
		}
		newBar, err := generator(&state, rng, timestamp)
		if err != nil {
			return SimulationResult{}, err
		}
		timestamp = state.LastEndTime.Add(time.Second)
		result, err := live.Ingest(newBar)
		if err != nil {
			return SimulationResult{}, err
		}
		snapshot, window := live.Snapshot()
		if liveSignal(snapshot, true) {
			if record.Open == nil {
				entry := ta.Trade{Time: newBar.End, Index: result.Index, Price: newBar.Close, Side: ta.Buy, Amount: amount}
				record.Open = &entry
				record.Lots = []ta.Trade{entry}
				events = append(events, TradeEvent{Action: "ENTER", Index: result.Index, Price: newBar.Close, Amount: amount})
			}
		} else if liveSignal(snapshot, false) && record.Open != nil {
			exit := ta.Trade{Time: newBar.End, Index: result.Index, Price: newBar.Close, Side: ta.Sell, Amount: record.Open.Amount}
			record.Closed = append(record.Closed, ta.Position{Entry: *record.Open, Exit: exit})
			record.Open, record.Lots = nil, nil
			events = append(events, TradeEvent{Action: "EXIT", Index: result.Index, Price: newBar.Close, Amount: exit.Amount})
		}
		_ = window
	}
	return SimulationResult{Series: live, Record: record, Events: events}, nil
}
