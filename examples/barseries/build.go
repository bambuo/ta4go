// Package barseries 提供 K 线序列构建示例。
package barseries

import (
	"errors"
	"strconv"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func exampleNumber(prototype num.Num, value float64) num.Num {
	if prototype.IsDouble() {
		return num.Double(value)
	}
	parsed, err := num.Parse(num.Double(value).String())
	if err != nil {
		panic(err)
	}
	return parsed
}

func exampleInt(prototype num.Num, value int) num.Num {
	if prototype.IsDouble() {
		return num.Double(float64(value))
	}
	return num.Int(int64(value))
}

type exampleBar struct {
	offsetDays      int
	open, high, low float64
	closePrice      float64
	volume          int
	doubleVolume    bool
}

var exampleBars = []exampleBar{
	{0, 105.42, 112.99, 104.01, 111.42, 1337, false},
	{1, 111.43, 112.83, 107.77, 107.99, 1234, false},
	{2, 107.90, 117.50, 107.90, 115.42, 4242, false},
}

func buildBars(endTime time.Time, doubleFactory, doubleVolume bool) (*ta.Series, error) {
	prototype := num.Int(0)
	if doubleFactory {
		prototype = num.Double(0)
	}
	bars := make([]ta.Bar, len(exampleBars))
	for i, item := range exampleBars {
		builder := ta.NewTimeBarBuilder(prototype, false)
		builder.TimePeriod(24 * time.Hour).EndTime(endTime.Add(time.Duration(item.offsetDays) * 24 * time.Hour))
		builder.OpenPrice(exampleNumber(prototype, item.open)).HighPrice(exampleNumber(prototype, item.high)).
			LowPrice(exampleNumber(prototype, item.low)).ClosePrice(exampleNumber(prototype, item.closePrice))
		volume := exampleInt(prototype, item.volume)
		if doubleVolume {
			volume = prototype.FromFloat(float64(item.volume))
		}
		builder.Volume(volume)
		bar, err := builder.Build()
		if err != nil {
			return nil, err
		}
		bars[i] = bar
	}
	return ta.NewSeries(bars)
}

// BuildAndAddData 使用默认 DecimalNum 构建三根日线。
func BuildAndAddData(endTime time.Time) (*ta.Series, error) {
	return buildBars(endTime, false, false)
}

// BuildWithDouble 使用 DoubleNum 构建三根日线。
func BuildWithDouble(endTime time.Time) (*ta.Series, error) {
	return buildBars(endTime, true, false)
}

// BuildWithDecimal 显式使用十进制数构建三根日线。
func BuildWithDecimal(endTime time.Time) (*ta.Series, error) {
	return buildBars(endTime, false, false)
}

// BuildManually 展示手动构建 DecimalNum 日线。
func BuildManually(endTime time.Time) (*ta.Series, error) {
	return buildBars(endTime, false, false)
}

// BuildManuallyDoubleNum 展示手动构建 DoubleNum 日线。
func BuildManuallyDoubleNum(endTime time.Time) (*ta.Series, error) {
	return buildBars(endTime, true, false)
}

// BuildManuallyAndAddBarManually 以双精度小数成交量构建日线后加入序列。
func BuildManuallyAndAddBarManually(endTime time.Time) (*ta.Series, error) {
	return buildBars(endTime, true, true)
}

// BuildAll 按示例 a 到 f 的顺序返回六个构建结果。
func BuildAll(endTime time.Time) ([]*ta.Series, error) {
	if endTime.IsZero() {
		return nil, errors.New("K 线构建示例需要有效结束时间")
	}
	builders := []func(time.Time) (*ta.Series, error){
		BuildAndAddData, BuildWithDouble, BuildWithDecimal,
		BuildManually, BuildManuallyDoubleNum, BuildManuallyAndAddBarManually,
	}
	series := make([]*ta.Series, len(builders))
	for i, build := range builders {
		value, err := build(endTime)
		if err != nil {
			return nil, err
		}
		series[i] = value
	}
	return series, nil
}

// DescribeSeries 返回用于日志的简短标识，包含名称占位、数量和数值类型。
func DescribeSeries(series *ta.Series) string {
	if series == nil || series.Len() == 0 {
		return "empty"
	}
	kind := "DecimalNum"
	if series.Bar(0).Close.IsDouble() {
		kind = "DoubleNum"
	}
	return "mySeries:" + kind + ":" + strconv.Itoa(series.Len())
}
