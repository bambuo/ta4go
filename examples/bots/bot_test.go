package bots_test

import (
	"errors"
	"math/rand"
	"path/filepath"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/bots"
	"github.com/biuware/ta4go/examples/datasources"
	"github.com/biuware/ta4go/num"
)

func loadBitstampSeries(t *testing.T) *ta.Series {
	t.Helper()
	resource := filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources", "Bitstamp-BTC-USD-PT5M-20131125_20131201.csv")
	series, err := datasources.LoadBitstampSeries(resource)
	if err != nil || series == nil {
		t.Fatalf("加载 Bitstamp 行情失败：%v", err)
	}
	return series
}

func botTestNumber(value float64) num.Num {
	parsed, err := num.Parse(num.Double(value).String())
	if err != nil {
		panic(err)
	}
	return parsed
}

func closeDrivenGenerator(lastEnd time.Time, closes []float64) bots.PriceGenerator {
	return func(state *bots.GeneratorState, _ *rand.Rand, timestamp time.Time) (ta.Bar, error) {
		index := int(timestamp.Sub(lastEnd)/time.Second) - 1
		if index < 0 || index >= len(closes) {
			return ta.Bar{}, errors.New("测试行情索引越界")
		}
		closeValue := botTestNumber(closes[index])
		state.LastClose = closeValue
		state.LastEndTime = timestamp
		two := closeValue.FromFloat(2)
		return ta.Bar{
			Period: 24 * time.Hour, End: timestamp,
			Open: closeValue, High: closeValue.Add(two), Low: closeValue.Sub(two), Close: closeValue,
			Volume: num.Int(1), Amount: num.Int(1),
		}, nil
	}
}

func assertRecordMatchesEvents(t *testing.T, result bots.SimulationResult) {
	t.Helper()
	events := result.Events
	if len(result.Record.Closed) != len(events)/2 {
		t.Fatalf("已平仓数量 %d 与事件数 %d 不一致", len(result.Record.Closed), len(events))
	}
	if (result.Record.Open != nil) != (len(events)%2 == 1) {
		t.Fatalf("未平仓状态与事件奇偶不一致：open=%v events=%d", result.Record.Open, len(events))
	}
	if result.Record.Open == nil && len(result.Record.Lots) != 0 {
		t.Fatalf("空仓时仍保留批次：%+v", result.Record.Lots)
	}
	for i, position := range result.Record.Closed {
		enterEvent := events[2*i]
		exitEvent := events[2*i+1]
		if enterEvent.Action != "ENTER" || exitEvent.Action != "EXIT" {
			t.Fatalf("第 %d 笔平仓对应事件顺序错误：%s, %s", i, enterEvent.Action, exitEvent.Action)
		}
		if position.Entry.Side != ta.Buy || position.Exit.Side != ta.Sell {
			t.Fatalf("第 %d 笔方向错误：%v -> %v", i, position.Entry.Side, position.Exit.Side)
		}
		if position.Entry.Index >= position.Exit.Index {
			t.Fatalf("第 %d 笔开平仓索引顺序错误：%d -> %d", i, position.Entry.Index, position.Exit.Index)
		}
		if i > 0 && position.Entry.Index <= result.Record.Closed[i-1].Exit.Index {
			t.Fatalf("第 %d 笔与上一笔重叠：%d <= %d", i, position.Entry.Index, result.Record.Closed[i-1].Exit.Index)
		}
		if position.Entry.Index != enterEvent.Index || !position.Entry.Price.Equal(enterEvent.Price) || !position.Entry.Amount.Equal(enterEvent.Amount) {
			t.Fatalf("第 %d 笔入场与事件不一致：%+v vs %+v", i, position.Entry, enterEvent)
		}
		if position.Exit.Index != exitEvent.Index || !position.Exit.Price.Equal(exitEvent.Price) || !position.Exit.Amount.Equal(exitEvent.Amount) {
			t.Fatalf("第 %d 笔离场与事件不一致：%+v vs %+v", i, position.Exit, exitEvent)
		}
		expectedProfit := position.Exit.Price.Sub(position.Entry.Price).Mul(position.Entry.Amount)
		if !position.Profit().Equal(expectedProfit) {
			t.Fatalf("第 %d 笔盈亏 %s 应为 %s", i, position.Profit(), expectedProfit)
		}
	}
	if result.Record.Open != nil {
		open := *result.Record.Open
		enterEvent := events[len(events)-1]
		if enterEvent.Action != "ENTER" || open.Side != ta.Buy {
			t.Fatalf("未平仓交易方向或事件错误：%v %+v", open.Side, enterEvent)
		}
		if open.Index != enterEvent.Index || !open.Price.Equal(enterEvent.Price) || !open.Amount.Equal(enterEvent.Amount) {
			t.Fatalf("未平仓交易与事件不一致：%+v vs %+v", open, enterEvent)
		}
		if len(result.Record.Lots) != 1 || result.Record.Lots[0].Index != open.Index {
			t.Fatalf("未平仓批次与未平仓交易不一致：%+v", result.Record.Lots)
		}
	}
}

func assertAlternatingEvents(t *testing.T, events []bots.TradeEvent, firstIndex, endExclusive int) {
	t.Helper()
	if len(events) == 0 {
		t.Fatal("事件序列不应为空")
	}
	for i, event := range events {
		wantAction := "ENTER"
		if i%2 == 1 {
			wantAction = "EXIT"
		}
		if event.Action != wantAction {
			t.Fatalf("事件 %d 动作 %s 应为 %s", i, event.Action, wantAction)
		}
		if event.Index < firstIndex || event.Index >= endExclusive {
			t.Fatalf("事件 %d 索引 %d 越界 [%d, %d)", i, event.Index, firstIndex, endExclusive)
		}
		if i > 0 && event.Index <= events[i-1].Index {
			t.Fatalf("事件索引未严格递增：%d <= %d", event.Index, events[i-1].Index)
		}
		zero := event.Price.FromFloat(0)
		if !zero.Less(event.Price) || !zero.Less(event.Amount) {
			t.Fatalf("事件 %d 价格或数量非正：%+v", i, event)
		}
	}
}

func TestTradingBotSimulationPropertiesOnMarketData(t *testing.T) {
	series := loadBitstampSeries(t)
	originalLen := series.Len()
	lastOriginal := series.Bar(originalLen - 1)
	closes := []float64{100, 101, 102, 103, 102, 101, 100, 99, 98, 97, 96, 95, 94, 93, 92, 93, 94, 95, 96, 97, 98, 99, 100, 101, 102, 103, 102, 101, 100, 99}
	generator := closeDrivenGenerator(lastOriginal.End, closes)
	const maxBars = 20
	amount := series.Bar(0).Close.FromFloat(10)

	result, err := bots.RunSimulation(series, maxBars, len(closes), 42, 0, generator)
	if err != nil {
		t.Fatal(err)
	}
	if result.Series == nil {
		t.Fatal("模拟结果缺少滑动行情")
	}
	if series.Len() != originalLen || !series.Bar(originalLen-1).Close.Equal(lastOriginal.Close) || !series.Bar(originalLen-1).End.Equal(lastOriginal.End) {
		t.Fatal("模拟修改了原始行情")
	}

	window := result.Series.Window()
	if window.Maximum != maxBars || window.Count != maxBars {
		t.Fatalf("最终窗口上限或数量错误：%+v", window)
	}
	if window.End != originalLen+len(closes)-1 || window.Begin != window.End-window.Count+1 {
		t.Fatalf("最终窗口边界错误：%+v", window)
	}
	for index := window.Begin + 1; index <= window.End; index++ {
		if !result.Series.Bar(index).End.After(result.Series.Bar(index - 1).End) {
			t.Fatalf("窗口内第 %d 根 K 线结束时间未递增", index)
		}
	}
	lastClose := result.Series.Bar(window.End).Close
	if !lastClose.Equal(botTestNumber(closes[len(closes)-1])) {
		t.Fatalf("最终收盘价 %s 与最后输入不一致", lastClose)
	}

	assertAlternatingEvents(t, result.Events, originalLen, originalLen+len(closes))
	for i, event := range result.Events {
		if !event.Amount.Equal(amount) {
			t.Fatalf("事件 %d 下单量 %s 应为 %s", i, event.Amount, amount)
		}
		offset := event.Index - originalLen
		wantPrice := botTestNumber(closes[offset])
		if !event.Price.Equal(wantPrice) {
			t.Fatalf("事件 %d 价格 %s 应为 %s", i, event.Price, wantPrice)
		}
	}
	for i, position := range result.Record.Closed {
		if !position.Entry.Amount.Equal(amount) {
			t.Fatalf("第 %d 笔入场数量 %s 应为 %s", i, position.Entry.Amount, amount)
		}
	}
	assertRecordMatchesEvents(t, result)

	repeated, err := bots.RunSimulation(series, maxBars, len(closes), 42, 0, generator)
	if err != nil {
		t.Fatal(err)
	}
	if repeated.Series.Window() != window {
		t.Fatalf("重复运行窗口不一致：%+v vs %+v", repeated.Series.Window(), window)
	}
	if len(repeated.Events) != len(result.Events) || len(repeated.Record.Closed) != len(result.Record.Closed) {
		t.Fatalf("重复运行事件或平仓数量不一致：%d/%d vs %d/%d",
			len(repeated.Events), len(repeated.Record.Closed), len(result.Events), len(result.Record.Closed))
	}
	for i := range result.Events {
		a, b := result.Events[i], repeated.Events[i]
		if a.Action != b.Action || a.Index != b.Index || !a.Price.Equal(b.Price) || !a.Amount.Equal(b.Amount) {
			t.Fatalf("重复运行事件 %d 不一致：%+v vs %+v", i, a, b)
		}
	}
	for i := range result.Record.Closed {
		a, b := result.Record.Closed[i], repeated.Record.Closed[i]
		if a.Entry.Index != b.Entry.Index || a.Exit.Index != b.Exit.Index ||
			!a.Entry.Price.Equal(b.Entry.Price) || !a.Exit.Price.Equal(b.Exit.Price) || !a.Profit().Equal(b.Profit()) {
			t.Fatalf("重复运行平仓 %d 不一致：%+v vs %+v", i, a, b)
		}
	}
	if (result.Record.Open == nil) != (repeated.Record.Open == nil) {
		t.Fatal("重复运行未平仓状态不一致")
	}
	if result.Record.Open != nil && (result.Record.Open.Index != repeated.Record.Open.Index || !result.Record.Open.Price.Equal(repeated.Record.Open.Price)) {
		t.Fatalf("重复运行未平仓交易不一致：%+v vs %+v", *result.Record.Open, *repeated.Record.Open)
	}
}

func TestTradingBotDefaultGeneratorIsDeterministicAndValid(t *testing.T) {
	series := loadBitstampSeries(t)
	originalLen := series.Len()
	lastClose := series.Bar(originalLen - 1).Close
	const maxBars = 30
	const iterations = 15
	const seed = 123

	first, err := bots.RunSimulation(series, maxBars, iterations, seed, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := bots.RunSimulation(series, maxBars, iterations, seed, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	window := first.Series.Window()
	if window.Maximum != maxBars || window.Count != maxBars || window.End != originalLen+iterations-1 {
		t.Fatalf("最终窗口错误：%+v", window)
	}
	if second.Series.Window() != window {
		t.Fatalf("相同种子的窗口不一致：%+v vs %+v", first.Series.Window(), window)
	}
	if len(first.Events) != len(second.Events) || len(first.Record.Closed) != len(second.Record.Closed) {
		t.Fatal("相同种子的事件或平仓数量不一致")
	}
	for i := range first.Events {
		a, b := first.Events[i], second.Events[i]
		if a.Action != b.Action || a.Index != b.Index || !a.Price.Equal(b.Price) || !a.Amount.Equal(b.Amount) {
			t.Fatalf("相同种子事件 %d 不一致：%+v vs %+v", i, a, b)
		}
	}
	for i := range first.Record.Closed {
		a, b := first.Record.Closed[i], second.Record.Closed[i]
		if a.Entry.Index != b.Entry.Index || a.Exit.Index != b.Exit.Index ||
			!a.Entry.Price.Equal(b.Entry.Price) || !a.Exit.Price.Equal(b.Exit.Price) || !a.Profit().Equal(b.Profit()) {
			t.Fatalf("相同种子平仓 %d 不一致", i)
		}
	}

	previousClose := lastClose
	for index := originalLen; index <= window.End; index++ {
		bar := first.Series.Bar(index)
		if bar.Period != 24*time.Hour {
			t.Fatalf("生成 K 线 %d 周期错误：%s", index, bar.Period)
		}
		if !bar.Open.Equal(previousClose) {
			t.Fatalf("生成 K 线 %d 开盘价 %s 应为上一收盘价 %s", index, bar.Open, previousClose)
		}
		if bar.Open.Less(bar.Low) || bar.Close.Less(bar.Low) {
			t.Fatalf("生成 K 线 %d 最低价高于开收盘：%+v", index, bar)
		}
		if bar.High.Less(bar.Open) || bar.High.Less(bar.Close) {
			t.Fatalf("生成 K 线 %d 最高价低于开收盘：%+v", index, bar)
		}
		rangeValue := bar.Open.FromFloat(0.03)
		lower := bar.Open.Sub(rangeValue)
		upper := bar.Open.Add(rangeValue)
		if bar.Low.Less(lower) || upper.Less(bar.High) {
			t.Fatalf("生成 K 线 %d 超出开盘价 ±3%% 范围：%+v", index, bar)
		}
		zero := bar.Open.FromFloat(0)
		if !bar.Volume.Equal(bar.Open.FromFloat(1)) || !bar.Amount.Equal(bar.Open.FromFloat(1)) || !zero.Less(bar.Volume) {
			t.Fatalf("生成 K 线 %d 成交量或成交额非正", index)
		}
		previousClose = bar.Close
	}
	if !first.Series.Bar(originalLen).End.After(series.Bar(originalLen - 1).End) {
		t.Fatal("首根生成 K 线结束时间未晚于原始最后一根")
	}
	for index := originalLen + 1; index <= window.End; index++ {
		if !first.Series.Bar(index).End.After(first.Series.Bar(index - 1).End) {
			t.Fatalf("生成 K 线 %d 结束时间未严格递增", index)
		}
	}

	if len(first.Events) > 0 {
		assertAlternatingEvents(t, first.Events, originalLen, originalLen+iterations)
	}
	for i, event := range first.Events {
		bar := first.Series.Bar(event.Index)
		if !event.Price.Equal(bar.Close) {
			t.Fatalf("事件 %d 价格 %s 应为生成 K 线收盘价 %s", i, event.Price, bar.Close)
		}
	}
	assertRecordMatchesEvents(t, first)
}

func TestGenerateRandomBarContract(t *testing.T) {
	start := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	newState := func() bots.GeneratorState {
		return bots.GeneratorState{LastClose: botTestNumber(100), LastEndTime: start}
	}
	state := newState()
	twin := newState()
	rng := rand.New(rand.NewSource(7))
	twinRng := rand.New(rand.NewSource(7))
	previousClose := state.LastClose
	previousEnd := state.LastEndTime
	for i := range 25 {
		timestamp := start.Add(time.Duration(i+1) * time.Minute)
		bar, err := bots.GenerateRandomBar(&state, rng, timestamp)
		if err != nil {
			t.Fatal(err)
		}
		twinBar, err := bots.GenerateRandomBar(&twin, twinRng, timestamp)
		if err != nil {
			t.Fatal(err)
		}
		if !bar.End.Equal(twinBar.End) || !bar.Open.Equal(twinBar.Open) || !bar.High.Equal(twinBar.High) ||
			!bar.Low.Equal(twinBar.Low) || !bar.Close.Equal(twinBar.Close) {
			t.Fatalf("相同种子第 %d 根不一致：%+v vs %+v", i, bar, twinBar)
		}
		if !bar.End.After(previousEnd) {
			t.Fatalf("第 %d 根结束时间未递增：%s <= %s", i, bar.End, previousEnd)
		}
		if !bar.Open.Equal(previousClose) {
			t.Fatalf("第 %d 根开盘价 %s 应为 %s", i, bar.Open, previousClose)
		}
		if bar.Open.Less(bar.Low) || bar.Close.Less(bar.Low) {
			t.Fatalf("第 %d 根最低价高于开收盘：%+v", i, bar)
		}
		if bar.High.Less(bar.Open) || bar.High.Less(bar.Close) {
			t.Fatalf("第 %d 根最高价低于开收盘：%+v", i, bar)
		}
		rangeValue := bar.Open.FromFloat(0.03)
		if bar.Low.Less(bar.Open.Sub(rangeValue)) || bar.Open.Add(rangeValue).Less(bar.High) {
			t.Fatalf("第 %d 根超出 ±3%% 范围：%+v", i, bar)
		}
		one := bar.Open.FromFloat(1)
		if !bar.Volume.Equal(one) || !bar.Amount.Equal(one) || bar.Period != 24*time.Hour {
			t.Fatalf("第 %d 根元数据错误：%+v", i, bar)
		}
		if !state.LastClose.Equal(bar.Close) || !state.LastEndTime.Equal(bar.End) {
			t.Fatalf("第 %d 根未回写状态：%+v", i, state)
		}
		previousClose, previousEnd = bar.Close, bar.End
	}

	nonIncreasing := bots.GeneratorState{LastClose: botTestNumber(50), LastEndTime: start}
	first, err := bots.GenerateRandomBar(&nonIncreasing, rand.New(rand.NewSource(1)), start.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	second, err := bots.GenerateRandomBar(&nonIncreasing, rand.New(rand.NewSource(1)), start.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !first.End.After(start) || !second.End.After(first.End) {
		t.Fatalf("非递增时间戳未产生严格递增结束时间：%s, %s", first.End, second.End)
	}

	if _, err := bots.GenerateRandomBar(nil, rand.New(rand.NewSource(1)), start); err == nil {
		t.Fatal("空状态应被拒绝")
	}
	if _, err := bots.GenerateRandomBar(&bots.GeneratorState{LastClose: botTestNumber(100)}, nil, start); err == nil {
		t.Fatal("空随机源应被拒绝")
	}
	nanState := bots.GeneratorState{LastClose: num.NaN(), LastEndTime: start}
	if _, err := bots.GenerateRandomBar(&nanState, rand.New(rand.NewSource(1)), start); err == nil {
		t.Fatal("无效收盘价应被拒绝")
	}
}

func TestRunSimulationBoundariesAndErrors(t *testing.T) {
	series := loadBitstampSeries(t)
	originalLen := series.Len()
	lastEnd := series.Bar(originalLen - 1).End

	if _, err := bots.RunSimulation(nil, 20, 0, 1, 0, nil); err == nil {
		t.Fatal("空初始行情应被拒绝")
	}
	empty, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bots.RunSimulation(empty, 20, 0, 1, 0, nil); err == nil {
		t.Fatal("空序列应被拒绝")
	}
	if _, err := bots.RunSimulation(series, 0, 0, 1, 0, nil); err == nil {
		t.Fatal("非正窗口上限应被拒绝")
	}
	if _, err := bots.RunSimulation(series, -5, 0, 1, 0, nil); err == nil {
		t.Fatal("负窗口上限应被拒绝")
	}
	if _, err := bots.RunSimulation(series, 20, -1, 1, 0, nil); err == nil {
		t.Fatal("负迭代次数应被拒绝")
	}
	if _, err := bots.RunSimulation(series, 20, 0, 1, -time.Second, nil); err == nil {
		t.Fatal("负 tick 延迟应被拒绝")
	}
	failure := errors.New("生成器失败")
	if _, err := bots.RunSimulation(series, 20, 2, 1, 0, func(*bots.GeneratorState, *rand.Rand, time.Time) (ta.Bar, error) {
		return ta.Bar{}, failure
	}); !errors.Is(err, failure) {
		t.Fatalf("生成器错误未传播：%v", err)
	}

	closes := []float64{100, 101, 102, 103, 102}
	generator := closeDrivenGenerator(lastEnd, closes)

	zeroIter, err := bots.RunSimulation(series, 20, 0, 1, 0, generator)
	if err != nil {
		t.Fatal(err)
	}
	zeroWindow := zeroIter.Series.Window()
	if zeroWindow.Count != 20 || zeroWindow.Begin != originalLen-20 || zeroWindow.End != originalLen-1 {
		t.Fatalf("零迭代窗口应为原始行情尾部：%+v", zeroWindow)
	}
	if len(zeroIter.Events) != 0 || len(zeroIter.Record.Closed) != 0 || zeroIter.Record.Open != nil {
		t.Fatalf("零迭代不应产生交易：%+v", zeroIter)
	}

	wide, err := bots.RunSimulation(series, originalLen+50, 0, 1, 0, generator)
	if err != nil {
		t.Fatal(err)
	}
	wideWindow := wide.Series.Window()
	if wideWindow.Count != originalLen || wideWindow.Begin != 0 || wideWindow.End != originalLen-1 {
		t.Fatalf("大窗口应保留全部原始行情：%+v", wideWindow)
	}

	oneBar, err := bots.RunSimulation(series, 1, len(closes), 1, 0, generator)
	if err != nil {
		t.Fatal(err)
	}
	oneWindow := oneBar.Series.Window()
	if oneWindow.Count != 1 || oneWindow.Begin != oneWindow.End || oneWindow.End != originalLen+len(closes)-1 {
		t.Fatalf("单根窗口错误：%+v", oneWindow)
	}
	if !oneBar.Series.Bar(oneWindow.End).Close.Equal(botTestNumber(closes[len(closes)-1])) {
		t.Fatal("单根窗口未保留最后一个生成收盘价")
	}
	if len(oneBar.Events) != 0 || len(oneBar.Record.Closed) != 0 || oneBar.Record.Open != nil {
		t.Fatalf("单根窗口不应产生信号：%+v", oneBar.Events)
	}

	warmup, err := bots.RunSimulation(series, 10, 5, 1, 0, generator)
	if err != nil {
		t.Fatal(err)
	}
	warmupWindow := warmup.Series.Window()
	if warmupWindow.Count != 10 || warmupWindow.End != originalLen+4 {
		t.Fatalf("预热窗口错误：%+v", warmupWindow)
	}
	if len(warmup.Events) != 0 || len(warmup.Record.Closed) != 0 || warmup.Record.Open != nil {
		t.Fatalf("不足 12 根 K 线时不应交易：%+v", warmup.Events)
	}
}
