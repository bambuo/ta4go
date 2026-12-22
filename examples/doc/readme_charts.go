package doc

import (
	"math"
	"os"
	"path/filepath"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/charting"
	"github.com/biuware/ta4go/examples/datasources"
)

// readmeSubsetBars 是 README 图表使用的尾部 K 线数量。
const readmeSubsetBars = 150

// ReadmeChartResult 是一张 README 图表的生成结果。
type ReadmeChartResult struct {
	Path      string
	Positions int
	Strategy  string
}

// loadReadmeSeries 加载 Bitstamp 行情并截取尾部子集。
func loadReadmeSeries(bitstampCSV string) (*ta.Series, error) {
	full, err := datasources.LoadBitstampSeries(bitstampCSV)
	if err != nil {
		return nil, err
	}
	start := max(0, full.Len()-readmeSubsetBars)
	bars := make([]ta.Bar, 0, full.Len()-start)
	for index := start; index < full.Len(); index++ {
		bars = append(bars, full.Bar(index))
	}
	return ta.NewSeries(bars)
}

// GenerateEmaCrossoverChart 生成 EMA 交叉策略图表：
// EMA12 上穿 EMA26 开仓，止盈 3% 或止损 1.5% 平仓。
func GenerateEmaCrossoverChart(bitstampCSV, outputDir string) (ReadmeChartResult, error) {
	series, err := loadReadmeSeries(bitstampCSV)
	if err != nil {
		return ReadmeChartResult{}, err
	}
	closePrice := series.Close()
	fast, slow := closePrice.EMA(12), closePrice.EMA(26)
	percentage := closePrice.Value(0).FromFloat(1)
	stopGain := ta.StopGainRule(closePrice, percentage.FromFloat(3))
	stopLoss := ta.StopLossRule(closePrice, percentage.FromFloat(1.5))
	strategy := ta.Strategy{Name: "EMA Crossover", Entry: fast.CrossedUp(slow),
		ExitWhen: combineExitRules(stopGain, stopLoss)}
	record, err := series.Backtest(strategy, ta.Execution{})
	if err != nil {
		return ReadmeChartResult{}, err
	}
	path, err := saveStrategyChart("EMA Crossover Strategy", series, record,
		[]charting.OverlayLine{overlayOf("EMA(12)", fast), overlayOf("EMA(26)", slow)}, "ema-crossover-readme", outputDir)
	if err != nil {
		return ReadmeChartResult{}, err
	}
	return ReadmeChartResult{Path: path, Positions: len(record.Closed), Strategy: "EMA Crossover"}, nil
}

// combineExitRules 把止盈与止损合并为任一触发即平仓。
func combineExitRules(first, second ta.PositionRule) ta.PositionRule {
	return func(index int, record ta.Record) bool {
		return first(index, record) || second(index, record)
	}
}

func overlayOf(name string, indicator ta.Indicator) charting.OverlayLine {
	values := make([]float64, indicator.Series().Len())
	for index := range values {
		value := indicator.Value(index)
		if value.IsNaN() {
			values[index] = math.NaN()
			continue
		}
		values[index] = value.Float64()
	}
	return charting.OverlayLine{Name: name, Color: charting.ChartLine, Values: values}
}

// GenerateRsiStrategyChart 生成 RSI 策略图表：RSI14 跌破 30 开仓、升破 70 平仓。
func GenerateRsiStrategyChart(bitstampCSV, outputDir string) (ReadmeChartResult, error) {
	series, err := loadReadmeSeries(bitstampCSV)
	if err != nil {
		return ReadmeChartResult{}, err
	}
	closePrice := series.Close()
	rsi := closePrice.RSI(14)
	numericRSI := ta.OfNumericIndicator(rsi)
	strategy := ta.Strategy{Name: "RSI Strategy",
		Entry: numericRSI.CrossedUnder(30),
		Exit:  numericRSI.CrossedOver(70)}
	record, err := series.Backtest(strategy, ta.Execution{})
	if err != nil {
		return ReadmeChartResult{}, err
	}
	path, err := saveStrategyChart("RSI Strategy with Subchart", series, record, nil,
		"rsi-strategy-readme", outputDir)
	if err != nil {
		return ReadmeChartResult{}, err
	}
	return ReadmeChartResult{Path: path, Positions: len(record.Closed), Strategy: "RSI Strategy"}, nil
}

// GenerateStrategyPerformanceChart 生成 EMA/SMA 交叉策略及回撤子图数据。
func GenerateStrategyPerformanceChart(bitstampCSV, outputDir string) (ReadmeChartResult, error) {
	series, err := loadReadmeSeries(bitstampCSV)
	if err != nil {
		return ReadmeChartResult{}, err
	}
	closePrice := series.Close()
	sma20, ema12 := closePrice.SMA(20), closePrice.EMA(12)
	strategy := ta.Strategy{Name: "EMA/SMA Crossover", Entry: ema12.CrossedUp(sma20),
		Exit: ema12.CrossedDown(sma20)}
	record, err := series.Backtest(strategy, ta.Execution{})
	if err != nil {
		return ReadmeChartResult{}, err
	}
	path, err := saveStrategyChart("Strategy Performance Analysis", series, record,
		[]charting.OverlayLine{overlayOf("SMA(20)", sma20), overlayOf("EMA(12)", ema12)},
		"strategy-performance-readme", outputDir)
	if err != nil {
		return ReadmeChartResult{}, err
	}
	return ReadmeChartResult{Path: path, Positions: len(record.Closed), Strategy: "EMA/SMA Crossover"}, nil
}

// GenerateAdvancedStrategyChart 生成多指标策略图表：
// EMA12 上穿 SMA50 且 RSI14 > 50 开仓，EMA12 下穿 SMA50 平仓。
func GenerateAdvancedStrategyChart(bitstampCSV, outputDir string) (ReadmeChartResult, error) {
	series, err := loadReadmeSeries(bitstampCSV)
	if err != nil {
		return ReadmeChartResult{}, err
	}
	closePrice := series.Close()
	sma50, ema12 := closePrice.SMA(50), closePrice.EMA(12)
	rsi := closePrice.RSI(14)
	fifty := closePrice.Value(0).FromFloat(50)
	strategy := ta.Strategy{Name: "Advanced Multi-Indicator Strategy",
		Entry: func(index int) bool {
			return ema12.CrossedUp(sma50)(index) && fifty.Less(rsi.Value(index))
		},
		Exit: ema12.CrossedDown(sma50)}
	record, err := series.Backtest(strategy, ta.Execution{})
	if err != nil {
		return ReadmeChartResult{}, err
	}
	path, err := saveStrategyChart("Advanced Multi-Indicator Strategy", series, record,
		[]charting.OverlayLine{overlayOf("SMA(50)", sma50), overlayOf("EMA(12)", ema12)},
		"advanced-strategy-readme", outputDir)
	if err != nil {
		return ReadmeChartResult{}, err
	}
	return ReadmeChartResult{Path: path, Positions: len(record.Closed), Strategy: "Advanced Multi-Indicator Strategy"}, nil
}

func saveStrategyChart(title string, series *ta.Series, record ta.Record, overlays []charting.OverlayLine,
	name, outputDir string) (string, error) {
	candles := make([]charting.Candle, 0, series.Len())
	for index := range series.Len() {
		bar := series.Bar(index)
		candles = append(candles, charting.Candle{Open: bar.Open.Float64(), High: bar.High.Float64(),
			Low: bar.Low.Float64(), Close: bar.Close.Float64(), Volume: bar.Volume.Float64()})
	}
	annotations := make([]charting.ChartAnnotation, 0, len(record.Closed)*2)
	for _, position := range record.Closed {
		annotations = append(annotations,
			charting.ChartAnnotation{BarIndex: position.Entry.Index, Y: position.Entry.Price.Float64(),
				Text: "B", Placement: charting.LabelBelow, Color: charting.CandleUpColor},
			charting.ChartAnnotation{BarIndex: position.Exit.Index, Y: position.Exit.Price.Float64(),
				Text: "S", Placement: charting.LabelAbove, Color: charting.CandleDownColor})
	}
	if err := charting.ValidateChartImageSize(1200, 900); err != nil {
		return "", err
	}
	data, err := charting.RenderCandlestickChart(title, candles, overlays, annotations)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(outputDir, name+".png")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", err
	}
	return path, nil
}
