package datasources

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// BitstampTrade 保存一行 Bitstamp 逐笔成交。
type BitstampTrade struct {
	Time   time.Time
	Price  num.Num
	Volume num.Num
}

func parseBitstampSeconds(text string) (time.Time, error) {
	seconds, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(seconds, 0).UTC(), nil
}

func parseBitstampNumber(text string) (num.Num, error) {
	parsed, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil {
		return num.NaN(), err
	}
	if math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return num.NaN(), nil
	}
	// 先把文本解析为 float64，再经由 Double 的格式化文本转回十进制数。
	// 这一转换可保留整数末尾的 .0 标度，使逐笔聚合后的十进制文本保持稳定。
	return num.Parse(num.Double(parsed).String())
}

// LoadBitstampSeries 读取逐笔成交 CSV 并按五分钟窗口规则聚合。
// 找不到文件、没有有效成交时返回 nil 与空错误。
func LoadBitstampSeries(filename string) (*ta.Series, error) {
	if filename == "" || strings.ContainsRune(filename, 0) {
		return nil, nil
	}
	file, err := os.Open(filename)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("无法打开 Bitstamp CSV 文件 %s：%w", filename, err)
	}
	defer file.Close()
	reader := csv.NewReader(bufio.NewReader(file))
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil {
		return nil, nil
	}
	if len(rows) > 0 {
		rows = rows[1:]
	}
	if len(rows) == 0 {
		return nil, nil
	}
	begin, err := parseBitstampSeconds(rows[0][0])
	if err != nil {
		return nil, nil
	}
	end, err := parseBitstampSeconds(rows[len(rows)-1][0])
	if err != nil {
		return nil, nil
	}
	if begin.After(end) {
		begin = end
		slices.Reverse(rows)
	}
	// begin 实际为第一根窗口的起点，第一根有成交的 K 线在第一个五分钟后结束。
	series, err := aggregateBitstampTrades(rows, begin, end, 5*time.Minute)
	if err != nil {
		return nil, err
	}
	if series == nil || series.Len() == 0 {
		return nil, nil
	}
	return series, nil
}

func aggregateBitstampTrades(rows [][]string, begin, end time.Time, duration time.Duration) (*ta.Series, error) {
	if duration <= 0 {
		return nil, errors.New("Bitstamp K 线周期必须为正")
	}
	prototype := num.Int(0)
	zero := prototype.FromFloat(0)
	parseTimestamp := func(row []string) (time.Time, bool) {
		if len(row) == 0 {
			return time.Time{}, false
		}
		value, err := parseBitstampSeconds(row[0])
		return value, err == nil
	}
	parseTrade := func(row []string) (price, volume num.Num, ok bool) {
		if len(row) < 3 {
			return num.NaN(), num.NaN(), false
		}
		price, errPrice := parseBitstampNumber(row[1])
		volume, errVolume := parseBitstampNumber(row[2])
		return price, volume, errPrice == nil && errVolume == nil
	}
	var bars []ta.Bar
	position := 0
	// 窗口循环先聚合再判断终点，越界成交留给下一个窗口。
	for barStart := begin; ; {
		barEnd := barStart.Add(duration)
		var open, high, low, closePrice, volume, amount num.Num
		trades := int64(0)
		for position < len(rows) {
			timestamp, ok := parseTimestamp(rows[position])
			if !ok {
				position++
				continue
			}
			if timestamp.Before(barStart) || !timestamp.Before(barEnd) {
				// 越界成交已被消费并丢弃，不会计入当前窗口。
				position++
				break
			}
			price, tradeVolume, ok := parseTrade(rows[position])
			position++
			if !ok {
				continue
			}
			if trades == 0 {
				open, high, low = price, price, price
			} else {
				if high.Less(price) {
					high = price
				}
				if price.Less(low) {
					low = price
				}
			}
			closePrice = price
			if trades == 0 {
				volume, amount = zero, zero
			}
			volume = volume.Add(tradeVolume)
			amount = amount.Add(tradeVolume.Mul(price))
			trades++
		}
		if trades > 0 {
			bars = append(bars, ta.Bar{Period: duration, End: barEnd, Open: open, High: high, Low: low, Close: closePrice, Volume: volume, Amount: amount, Trades: trades})
		}
		if !barEnd.Before(end) {
			break
		}
		barStart = barEnd
	}
	return ta.NewSeries(bars)
}

// LoadBitstampTrades 返回 CSV 中可解析的逐笔成交，供独立核验聚合输入。
func LoadBitstampTrades(reader io.Reader) ([]BitstampTrade, error) {
	if reader == nil {
		return nil, nil
	}
	csvReader := csv.NewReader(bufio.NewReader(reader))
	csvReader.FieldsPerRecord = -1
	rows, err := csvReader.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		rows = rows[1:]
	}
	trades := make([]BitstampTrade, 0, len(rows))
	for _, row := range rows {
		if len(row) < 3 {
			continue
		}
		at, err := parseBitstampSeconds(row[0])
		if err != nil {
			continue
		}
		price, errPrice := parseBitstampNumber(row[1])
		volume, errVolume := parseBitstampNumber(row[2])
		if errPrice != nil || errVolume != nil {
			continue
		}
		trades = append(trades, BitstampTrade{Time: at, Price: price, Volume: volume})
	}
	return trades, nil
}
