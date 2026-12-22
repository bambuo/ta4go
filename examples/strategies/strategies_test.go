package strategies_test

import (
	"encoding/csv"
	"math"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/strategies"
	"github.com/biuware/ta4go/num"
)

// loadBarsCSV 读取共享行情 CSV 作为策略行为测试的真实输入。
func loadBarsCSV(t *testing.T, path string, double bool) *ta.Series {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("打开行情文件 %s 失败：%v", path, err)
	}
	defer file.Close()
	rows, err := csv.NewReader(file).ReadAll()
	if err != nil {
		t.Fatalf("解析行情文件 %s 失败：%v", path, err)
	}
	if len(rows) < 2 {
		t.Fatalf("行情文件 %s 没有数据行", path)
	}
	bars := make([]ta.Bar, 0, len(rows)-1)
	for i, row := range rows[1:] {
		if len(row) < 5 {
			t.Fatalf("行情文件 %s 第 %d 行字段不足", path, i+2)
		}
		var values [5]num.Num
		for field := range values {
			if double {
				value, err := strconv.ParseFloat(row[field], 64)
				if err != nil {
					t.Fatalf("行情文件 %s 第 %d 行第 %d 列为非法浮点数：%v", path, i+2, field+1, err)
				}
				values[field] = num.Double(value)
				continue
			}
			value, err := num.Parse(row[field])
			if err != nil {
				t.Fatalf("行情文件 %s 第 %d 行第 %d 列为非法数值：%v", path, i+2, field+1, err)
			}
			values[field] = value
		}
		bars = append(bars, ta.Bar{
			Period: time.Minute, End: time.Unix(int64(60*(i+1)), 0).UTC(),
			Open: values[0], High: values[1], Low: values[2], Close: values[3], Volume: values[4],
		})
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatalf("构建行情序列失败：%v", err)
	}
	return series
}

type simpleStrategyCase struct {
	label             string
	name              string
	unstable          int
	mutuallyExclusive bool
	build             func(*ta.Series) ta.Strategy
}

func simpleStrategyCases() []simpleStrategyCase {
	return []simpleStrategyCase{
		{label: "ADXStrategy", name: "ADXStrategy", unstable: 14, mutuallyExclusive: true, build: strategies.BuildADXStrategy},
		{label: "CCICorrectionStrategy", name: "CCICorrectionStrategy", unstable: 5, mutuallyExclusive: true, build: strategies.BuildCCICorrectionStrategy},
		{label: "GlobalExtremaStrategy", name: "GlobalExtremaStrategy", unstable: 0, build: strategies.BuildGlobalExtremaStrategy},
		{label: "MACDVMomentumStateStrategy", name: "MACDVMomentumStateStrategy", unstable: 26, mutuallyExclusive: true, build: strategies.BuildMACDVMomentumStateStrategy},
		{label: "MovingMomentumStrategy", name: "MovingMomentumStrategy", unstable: 0, mutuallyExclusive: true, build: strategies.BuildMovingMomentumStrategy},
		{label: "RSI2Strategy", name: "RSI2Strategy", unstable: 0, mutuallyExclusive: true, build: strategies.BuildRSI2Strategy},
		{label: "UnstableIndicatorStrategy", name: "", unstable: 3, mutuallyExclusive: true, build: strategies.BuildUnstableIndicatorStrategy},
		{label: "NetMomentumStrategy", name: "NetMomentumStrategy", unstable: 0, mutuallyExclusive: true, build: strategies.BuildNetMomentumStrategy},
	}
}

func evaluateSignals(strategy ta.Strategy, length int) (entries, exits []bool) {
	entries, exits = make([]bool, length), make([]bool, length)
	for i := range length {
		entries[i], exits[i] = strategy.Entry(i), strategy.Exit(i)
	}
	return entries, exits
}

func closeTo(left, right float64) bool {
	return math.Abs(left-right) <= 1e-9*max(1, math.Abs(right))
}

func finiteNumber(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

// checkBacktestProperties 校验回测结果的守恒关系、成交顺序和信号对应关系。
func checkBacktestProperties(t *testing.T, mode string, series *ta.Series, strategy ta.Strategy, record ta.Record) {
	t.Helper()
	if len(record.Closed) > series.Len() {
		t.Errorf("%s 已平仓交易数 %d 超过行情根数 %d", mode, len(record.Closed), series.Len())
	}
	gross := record.GrossReturn().Float64()
	if !finiteNumber(gross) || gross <= 0 {
		t.Errorf("%s 毛收益 %g 应为有限正数", mode, gross)
	}
	if len(record.Closed) == 0 && !closeTo(gross, 1) {
		t.Errorf("%s 无交易时毛收益应为 1，实际为 %g", mode, gross)
	}
	product := 1.0
	for i, position := range record.Closed {
		entryIndex, exitIndex := position.Entry.Index, position.Exit.Index
		if entryIndex < 0 || entryIndex >= series.Len() || exitIndex < 0 || exitIndex >= series.Len() {
			t.Errorf("%s 第 %d 笔交易的成交索引越界：%d/%d", mode, i, entryIndex, exitIndex)
			continue
		}
		if entryIndex > exitIndex {
			t.Errorf("%s 第 %d 笔交易的入场索引 %d 晚于离场索引 %d", mode, i, entryIndex, exitIndex)
		}
		if i > 0 && entryIndex < record.Closed[i-1].Exit.Index {
			t.Errorf("%s 第 %d 笔交易与上一笔持仓区间重叠", mode, i)
		}
		if position.Entry.Side != ta.Buy || position.Exit.Side != ta.Sell {
			t.Errorf("%s 第 %d 笔交易的成交方向应为先买后卖", mode, i)
		}
		if !position.Entry.Amount.Equal(position.Exit.Amount) || position.Entry.Amount.Float64() <= 0 {
			t.Errorf("%s 第 %d 笔交易的开平仓数量不一致或非正数", mode, i)
		}
		if position.Entry.Price.Float64() <= 0 || position.Exit.Price.Float64() <= 0 {
			t.Errorf("%s 第 %d 笔交易的成交价格应为正数", mode, i)
		}
		if entryIndex == 0 || !strategy.Entry(entryIndex-1) {
			t.Errorf("%s 第 %d 笔交易的入场未对应上一根的入场信号", mode, i)
		}
		if exitIndex == 0 || !strategy.Exit(exitIndex-1) {
			t.Errorf("%s 第 %d 笔交易的离场未对应上一根的离场信号", mode, i)
		}
		product *= position.GrossReturn().Float64()
	}
	if !closeTo(product, gross) {
		t.Errorf("%s 逐笔复利毛收益 %g 与记录毛收益 %g 不一致", mode, product, gross)
	}
	if net := record.NetReturn().Float64(); !closeTo(net, gross) {
		t.Errorf("%s 零费用下净收益 %g 与毛收益 %g 不一致", mode, net, gross)
	}
}

func TestSimpleStrategiesProperties(t *testing.T) {
	inputs := []struct {
		mode   string
		series *ta.Series
	}{
		{mode: "decimal", series: loadBarsCSV(t, "testdata/bars.csv", false)},
		{mode: "double", series: loadBarsCSV(t, "testdata/bars.csv", true)},
	}
	for _, tc := range simpleStrategyCases() {
		t.Run(tc.label, func(t *testing.T) {
			var signals [2][2][]bool
			for inputIndex, input := range inputs {
				strategy := tc.build(input.series)
				rebuild := tc.build(input.series)
				if strategy.Name != tc.name {
					t.Errorf("%s 策略名称为 %q，应为 %q", input.mode, strategy.Name, tc.name)
				}
				if strategy.Unstable != tc.unstable {
					t.Errorf("%s 预热根数为 %d，应为 %d", input.mode, strategy.Unstable, tc.unstable)
				}
				if strategy.Entry == nil || strategy.Exit == nil {
					t.Fatalf("%s 策略缺少入场或离场规则", input.mode)
				}
				if strategy.Unstable < 0 || strategy.Unstable > input.series.Len() {
					t.Errorf("%s 预热根数 %d 超出合法范围", input.mode, strategy.Unstable)
				}
				if rebuild.Name != strategy.Name || rebuild.Unstable != strategy.Unstable || rebuild.Entry == nil || rebuild.Exit == nil {
					t.Errorf("%s 重复构建的策略元数据不一致", input.mode)
				}
				entries, exits := evaluateSignals(strategy, input.series.Len())
				rebuiltEntries, rebuiltExits := evaluateSignals(rebuild, input.series.Len())
				for i := range input.series.Len() {
					if entries[i] != rebuiltEntries[i] || exits[i] != rebuiltExits[i] {
						t.Fatalf("%s 重复构建第 %d 根信号不一致", input.mode, i)
					}
					if i < strategy.Unstable && (entries[i] || exits[i]) {
						t.Errorf("%s 预热期第 %d 根不应产生入场或离场信号", input.mode, i)
					}
					if tc.mutuallyExclusive && entries[i] && exits[i] {
						t.Errorf("%s 第 %d 根不应同时出现入场和离场信号", input.mode, i)
					}
				}
				signals[inputIndex] = [2][]bool{entries, exits}

				record := input.series.Run(strategy)
				repeat := input.series.Run(rebuild)
				checkBacktestProperties(t, input.mode, input.series, strategy, record)
				if len(record.Closed) != len(repeat.Closed) || !record.GrossReturn().Equal(repeat.GrossReturn()) {
					t.Errorf("%s 重复回测结果不一致", input.mode)
				}
			}
			for i := range inputs[0].series.Len() {
				if signals[0][0][i] != signals[1][0][i] || signals[0][1][i] != signals[1][1][i] {
					t.Fatalf("%s 在 decimal 与 double 模式下第 %d 根信号不一致", tc.label, i)
				}
			}
		})
	}
}

func TestGlobalExtremaStrategyBoundaries(t *testing.T) {
	const (
		window = 12 * 24 * 7
		total  = window + 3
	)
	for _, double := range []bool{false, true} {
		mode := "decimal"
		if double {
			mode = "double"
		}
		value := func(v float64) num.Num {
			if double {
				return num.Double(v)
			}
			parsed, err := num.Parse(strconv.FormatFloat(v, 'f', -1, 64))
			if err != nil {
				t.Fatal(err)
			}
			return parsed
		}
		bars := make([]ta.Bar, total)
		for i := range bars {
			open, high, low, close := 100.0, 101.0, 99.0, 100.0
			switch {
			case i == window:
				open, high, low, close = 100, 101, 89, 89.1
			case i == window+1:
				open, high, low, close = 90, 111, 89, 111
			case i > window+1:
				open, high, low, close = 111, 111, 89, 111
			}
			bars[i] = ta.Bar{
				Period: time.Minute, End: time.Unix(int64(60*(i+1)), 0).UTC(),
				Open: value(open), High: value(high), Low: value(low), Close: value(close), Volume: value(100),
			}
		}
		series, err := ta.NewSeries(bars)
		if err != nil {
			t.Fatal(err)
		}
		strategy := strategies.BuildGlobalExtremaStrategy(series)
		if strategy.Unstable != 0 {
			t.Errorf("%s 全局极值策略预热应为 0，实际为 %d", mode, strategy.Unstable)
		}
		for i := 0; i < window; i++ {
			if strategy.Entry(i) || strategy.Exit(i) {
				t.Fatalf("%s 未满 %d 根滚动窗口时第 %d 根不应产生信号", mode, window, i)
			}
		}
		if !strategy.Entry(window) || strategy.Exit(window) {
			t.Errorf("%s 收盘跌破滚动低点时第 %d 根应只触发入场", mode, window)
		}
		if strategy.Entry(window+1) || !strategy.Exit(window+1) {
			t.Errorf("%s 收盘突破滚动高点时第 %d 根应只触发出场", mode, window+1)
		}
		record := series.Run(strategy)
		if len(record.Closed) != 1 {
			t.Fatalf("%s 应恰好完成 1 笔交易，实际为 %d", mode, len(record.Closed))
		}
		position := record.Closed[0]
		if position.Entry.Index != window+1 || position.Exit.Index != window+2 {
			t.Errorf("%s 成交索引为 %d/%d，应为 %d/%d", mode, position.Entry.Index, position.Exit.Index, window+1, window+2)
		}
		if got, want := position.GrossReturn().Float64(), 111.0/90.0; !closeTo(got, want) {
			t.Errorf("%s 毛收益倍数为 %g，应为 %g", mode, got, want)
		}
	}
}

func TestStrategyBuildersRejectNilSeries(t *testing.T) {
	for _, tc := range simpleStrategyCases() {
		t.Run(tc.label, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Errorf("%s 应拒绝空行情", tc.label)
				}
			}()
			_ = tc.build(nil)
		})
	}
	if _, err := strategies.BuildHighRewardElliottWaveStrategy(nil); err == nil {
		t.Error("HighRewardElliottWaveStrategy 应拒绝空行情")
	}
}

func TestNamedTimeStrategies(t *testing.T) {
	// 星期序列：2019-09-16 星期一至 2019-09-22 星期日。
	weekBars := make([]ta.Bar, 7)
	for i := range weekBars {
		begin := time.Date(2019, 9, 16+i, 0, 0, 0, 0, time.UTC)
		end := begin.Add(23*time.Hour + 59*time.Minute + 59*time.Second)
		weekBars[i] = ta.Bar{Period: end.Sub(begin), End: end, Open: num.Int(100 + int64(i)), High: num.Int(101 + int64(i)), Low: num.Int(99 + int64(i)), Close: num.Int(100 + int64(i)), Volume: num.Int(1)}
	}
	weekSeries, err := ta.NewSeries(weekBars)
	if err != nil {
		t.Fatal(err)
	}
	strategy, err := strategies.NewDayOfWeekStrategy(weekSeries, time.Monday, time.Friday)
	if err != nil {
		t.Fatal(err)
	}
	if strategy.Name != "DayOfWeekStrategy_MONDAY_FRIDAY" {
		t.Fatalf("星期策略名称为 %s", strategy.Name)
	}
	if text, err := ta.StrategySerializationToJSON(strategy); err != nil || text != `{"type":"NamedStrategy","label":"DayOfWeekStrategy_MONDAY_FRIDAY"}` {
		t.Fatalf("星期策略 JSON 为 %s，错误 %v", text, err)
	}
	if !strategy.Entry(0) || strategy.Entry(1) || strategy.Entry(4) || !strategy.Exit(4) || strategy.Exit(0) {
		t.Fatal("星期策略信号不符合预期")
	}
	if _, err := ta.NamedStrategyFromLabel(weekSeries, strategy.Name); err != nil {
		t.Fatal("从标签重建星期策略失败", err)
	}
	dayPermutations, err := strategies.BuildAllDayOfWeekStrategies(weekSeries)
	if err != nil || len(dayPermutations) != 42 {
		t.Fatalf("星期策略排列数量为 %d，错误 %v", len(dayPermutations), err)
	}
	seen := map[string]bool{}
	for _, item := range dayPermutations {
		if seen[item.Name] {
			t.Fatalf("星期策略名称重复：%s", item.Name)
		}
		seen[item.Name] = true
	}
	if dayPermutations[0].Name != "DayOfWeekStrategy_MONDAY_TUESDAY" {
		t.Fatalf("星期策略排列顺序不符合预期：%s", dayPermutations[0].Name)
	}
	for _, invalid := range [][]string{nil, {"MONDAY"}, {"INVALID", "FRIDAY"}, {"monday", "friday"}} {
		if _, err := strategies.ParseDayOfWeekStrategy(weekSeries, invalid...); err == nil {
			t.Errorf("星期策略应拒绝参数 %v", invalid)
		}
	}

	hours := make([]ta.Bar, 24)
	for hour := range hours {
		begin := time.Date(2019, 9, 16, hour, 0, 0, 0, time.UTC)
		end := begin.Add(59*time.Minute + 59*time.Second)
		hours[hour] = ta.Bar{Period: end.Sub(begin), End: end, Open: num.Int(100 + int64(hour)), High: num.Int(101 + int64(hour)), Low: num.Int(99 + int64(hour)), Close: num.Int(100 + int64(hour)), Volume: num.Int(1)}
	}
	hourSeries, _ := ta.NewSeries(hours)
	hourStrategy, err := strategies.NewHourOfDayStrategy(hourSeries, 9, 17)
	if err != nil || hourStrategy.Name != "HourOfDayStrategy_9_17" {
		t.Fatalf("小时策略创建失败：%v %+v", err, hourStrategy.Name)
	}
	if text, _ := ta.StrategySerializationToJSON(hourStrategy); text != `{"type":"NamedStrategy","label":"HourOfDayStrategy_9_17"}` {
		t.Fatalf("小时策略 JSON 为 %s", text)
	}
	if !hourStrategy.Entry(9) || !hourStrategy.Exit(17) || hourStrategy.Entry(10) {
		t.Fatal("小时策略信号不符合预期")
	}
	if parsed, err := strategies.ParseHourOfDayStrategy(hourSeries, "9", "17"); err != nil || parsed.Name != hourStrategy.Name {
		t.Fatal("解析小时策略失败", err)
	}
	for _, params := range [][]string{nil, {"9"}, {"-1", "17"}, {"24", "17"}, {"9", "-1"}, {"9", "24"}, {"12", "12"}, {"abc", "17"}, {"9", "xyz"}} {
		if _, err := strategies.ParseHourOfDayStrategy(hourSeries, params...); err == nil {
			t.Errorf("小时策略应拒绝参数 %v", params)
		}
	}
	if all, err := strategies.BuildAllHourOfDayStrategies(hourSeries); err != nil || len(all) != 552 {
		t.Fatalf("小时策略排列数量为 %d，错误 %v", len(all), err)
	}

	minutes := make([]ta.Bar, 60)
	for minute := range minutes {
		begin := time.Date(2019, 9, 16, 12, minute, 0, 0, time.UTC)
		end := begin.Add(59 * time.Second)
		minutes[minute] = ta.Bar{Period: end.Sub(begin), End: end, Open: num.Int(100 + int64(minute)), High: num.Int(101 + int64(minute)), Low: num.Int(99 + int64(minute)), Close: num.Int(100 + int64(minute)), Volume: num.Int(1)}
	}
	minuteSeries, _ := ta.NewSeries(minutes)
	minuteStrategy, err := strategies.NewMinuteOfHourStrategy(minuteSeries, 15, 45)
	if err != nil || minuteStrategy.Name != "MinuteOfHourStrategy_15_45" {
		t.Fatalf("分钟策略创建失败：%v", err)
	}
	if text, _ := ta.StrategySerializationToJSON(minuteStrategy); text != `{"type":"NamedStrategy","label":"MinuteOfHourStrategy_15_45"}` {
		t.Fatalf("分钟策略 JSON 为 %s", text)
	}
	if !minuteStrategy.Entry(15) || !minuteStrategy.Exit(45) || minuteStrategy.Entry(16) {
		t.Fatal("分钟策略信号不符合预期")
	}
	for _, params := range [][]string{nil, {"15"}, {"-1", "45"}, {"60", "45"}, {"15", "-1"}, {"15", "60"}, {"30", "30"}, {"abc", "45"}, {"15", "xyz"}} {
		if _, err := strategies.ParseMinuteOfHourStrategy(minuteSeries, params...); err == nil {
			t.Errorf("分钟策略应拒绝参数 %v", params)
		}
	}
	if all, err := strategies.BuildAllMinuteOfHourStrategies(minuteSeries); err != nil || len(all) != 3540 {
		t.Fatalf("分钟策略排列数量为 %d，错误 %v", len(all), err)
	}
}

type fixedForecastSource struct {
	series *ta.Series
	values map[int]ta.ElliottWaveForecast
}

func (f fixedForecastSource) Value(index int) ta.ElliottWaveForecast {
	if value, ok := f.values[index]; ok {
		return value
	}
	return ta.ElliottWaveForecast{WaveNumberForecast: ta.Forecast{DecisionIndex: index, Horizon: 1, Mean: num.NaN(), Median: num.NaN(), StandardDeviation: num.NaN()}, MostLikelyPhase: ta.ElliottNone, Probability: num.NaN(), PhaseProbabilities: map[ta.ElliottPhase]num.Num{}}
}
func (f fixedForecastSource) UnstableBars() int  { return 0 }
func (f fixedForecastSource) Series() *ta.Series { return f.series }

func highRewardSeries(values ...float64) *ta.Series {
	bars := make([]ta.Bar, len(values))
	for i, close := range values {
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(60*(i+1)), 0).UTC(),
			Open: num.Double(close), High: num.Double(close + 0.5), Low: num.Double(close - 0.5), Close: num.Double(close), Volume: num.Int(100)}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		panic(err)
	}
	return s
}

func stableWaveForecast(t *testing.T, series *ta.Series, index int, phase ta.ElliottPhase, probability float64) ta.ElliottWaveForecast {
	t.Helper()
	alternative := ta.ElliottWave1
	if phase == ta.ElliottWave1 {
		alternative = ta.ElliottWave2
	}
	samples := make([]num.Num, 100)
	modalSamples := int(math.Round(probability * 100))
	probabilities := map[ta.ElliottPhase]num.Num{}
	for _, candidate := range []ta.ElliottPhase{ta.ElliottWave1, ta.ElliottWave2, ta.ElliottWave3, ta.ElliottWave4, ta.ElliottWave5} {
		candidateProbability := 0.0
		if candidate == phase {
			candidateProbability = probability
		} else if candidate == alternative {
			candidateProbability = 1 - probability
		}
		probabilities[candidate] = num.Double(candidateProbability)
	}
	for sample := range samples {
		if sample < modalSamples {
			samples[sample] = num.Double(float64(phase.ImpulseIndex()))
		} else {
			samples[sample] = num.Double(float64(alternative.ImpulseIndex()))
		}
	}
	summary := ta.ForecastOfSamples(index, 1, samples)
	result, err := ta.NewElliottWaveForecast(summary, probabilities, phase, probabilities[phase])
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestHighRewardElliottWaveStrategyRules(t *testing.T) {
	settings := strategies.DefaultHighRewardElliottSettings()
	settings.ForecastSettings = ta.EmpiricalForecastSettings{Degree: ta.ElliottSubMinuette, TrainingLookbackBars: 100, NeighborCount: 10, MinimumSamples: 3, MaximumAnalogDistance: 100, MinimumScenarioConfidence: 0}
	settings.MinimumPhaseProbability = 0.60
	settings.FixedStopLossPercentage = 1.5
	settings.ProfitTargetPercentage = 10
	settings.TrailingStopPercentage = 5
	settings.TrailingLookbackBars = 20
	settings.ATRBarCount = 14
	settings.ATRMultiplier = 10
	settings.MaximumHoldingBars = 100
	// 入场阶段：WAVE1、WAVE2、WAVE4 且出现向上转折。
	for _, phase := range []ta.ElliottPhase{ta.ElliottWave1, ta.ElliottWave2, ta.ElliottWave4} {
		s := highRewardSeries(100, 99, 101)
		index := s.Len() - 1
		forecast := fixedForecastSource{s, map[int]ta.ElliottWaveForecast{index: stableWaveForecast(t, s, index, phase, 0.75)}}
		strategy, err := strategies.NewHighRewardElliottWaveStrategy(s, settings, forecast)
		if err != nil {
			t.Fatal(err)
		}
		if strategy.Name != "HighRewardElliottWaveStrategy" || !strategy.Entry(index) {
			t.Errorf("%s 入场规则未满足", phase)
		}
	}
	falling := highRewardSeries(100, 102, 101)
	fallingForecast := fixedForecastSource{falling, map[int]ta.ElliottWaveForecast{2: stableWaveForecast(t, falling, 2, ta.ElliottWave2, 0.8)}}
	fallingStrategy, _ := strategies.NewHighRewardElliottWaveStrategy(falling, settings, fallingForecast)
	if fallingStrategy.Entry(2) {
		t.Error("下降行情不应满足入场规则")
	}
	rising := highRewardSeries(100, 99, 101)
	noStructure, _ := strategies.NewHighRewardElliottWaveStrategy(rising, settings, fixedForecastSource{rising, map[int]ta.ElliottWaveForecast{}})
	if noStructure.Entry(2) {
		t.Error("无结构预测不应满足入场规则")
	}
	// 离场阶段：WAVE1、WAVE3、WAVE5 的峰值反转。
	for _, phase := range []ta.ElliottPhase{ta.ElliottWave1, ta.ElliottWave3, ta.ElliottWave5} {
		s := highRewardSeries(100, 103, 102)
		forecast := fixedForecastSource{s, map[int]ta.ElliottWaveForecast{1: stableWaveForecast(t, s, 1, phase, 0.8), 2: stableWaveForecast(t, s, 2, phase, 0.8)}}
		strategy, err := strategies.NewHighRewardElliottWaveStrategy(s, settings, forecast)
		if err != nil {
			t.Fatal(err)
		}
		record := openRecord(s, 1)
		if !strategy.ExitWhen(2, record) {
			t.Errorf("%s 峰值离场规则未满足", phase)
		}
	}
	s := highRewardSeries(104, 103, 102)
	forecast := fixedForecastSource{s, map[int]ta.ElliottWaveForecast{1: stableWaveForecast(t, s, 1, ta.ElliottWave3, 0.8), 2: stableWaveForecast(t, s, 2, ta.ElliottWave3, 0.8)}}
	strategy, _ := strategies.NewHighRewardElliottWaveStrategy(s, settings, forecast)
	if strategy.ExitWhen(2, openRecord(s, 1)) {
		t.Error("中途向下漂移不应触发峰值离场")
	}
	transition := highRewardSeries(100, 101, 102)
	transitionForecast := fixedForecastSource{transition, map[int]ta.ElliottWaveForecast{1: stableWaveForecast(t, transition, 1, ta.ElliottWave3, 0.8), 2: stableWaveForecast(t, transition, 2, ta.ElliottWave4, 0.8)}}
	transitionStrategy, _ := strategies.NewHighRewardElliottWaveStrategy(transition, settings, transitionForecast)
	if !transitionStrategy.ExitWhen(2, openRecord(transition, 1)) {
		t.Error("稳定预测从峰值阶段转换时应离场")
	}
	risk := highRewardSeries(100, 100, 97)
	riskForecast := fixedForecastSource{risk, map[int]ta.ElliottWaveForecast{1: stableWaveForecast(t, risk, 1, ta.ElliottWave2, 0.8), 2: stableWaveForecast(t, risk, 2, ta.ElliottWave2, 0.8)}}
	riskStrategy, _ := strategies.NewHighRewardElliottWaveStrategy(risk, settings, riskForecast)
	if !riskStrategy.ExitWhen(2, openRecord(risk, 1)) {
		t.Error("固定止损应在峰值阶段之外触发")
	}
	invalid := settings
	invalid.MinimumPhaseProbability = 0
	if _, err := strategies.NewHighRewardElliottWaveStrategy(risk, invalid, riskForecast); err == nil {
		t.Error("无效设置应被拒绝")
	}
}

func openRecord(series *ta.Series, index int) ta.Record {
	return ta.Record{Open: &ta.Trade{Index: index, Side: ta.Buy, Price: series.Bar(index).Close, Amount: num.Int(1)}}
}
