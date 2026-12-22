// Package datasources 提供 CSV 与 JSON 行情数据源。
package datasources

import (
	"bufio"
	"cmp"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// coinbaseEntry 是 Coinbase 行情接口的单根 K 线响应。
type coinbaseEntry struct {
	EndTime    int64       `json:"endTime"`
	OpenPrice  json.Number `json:"openPrice"`
	HighPrice  json.Number `json:"highPrice"`
	LowPrice   json.Number `json:"lowPrice"`
	ClosePrice json.Number `json:"closePrice"`
	Volume     json.Number `json:"volume"`
	Amount     json.Number `json:"amount"`
}

// LoadCSVSeries 加载日线 CSV 文件，格式为 date,open,high,low,close,volume。
// 找不到文件、CSV 语法无效或没有有效行时返回 nil 与空错误；文件读取失败返回错误。
func LoadCSVSeries(filename string) (*ta.Series, error) {
	return loadCSVSeries(filename, false)
}

// LoadCSVSeriesStrict 遇到任意无法解析的数据行时拒绝整个输入。
func LoadCSVSeriesStrict(filename string) (*ta.Series, error) {
	return loadCSVSeries(filename, true)
}

func loadCSVSeries(filename string, strict bool) (*ta.Series, error) {
	if filename == "" || strings.ContainsRune(filename, 0) {
		return nil, nil
	}
	file, err := os.Open(filename)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("无法打开 CSV 文件 %s：%w", filename, err)
	}
	defer file.Close()
	info, _ := file.Stat()
	seriesName := filename
	if info != nil {
		seriesName = filepath.Base(filename)
	}
	reader := csv.NewReader(bufio.NewReader(file))
	reader.FieldsPerRecord = -1
	if _, err := reader.Read(); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		return nil, nil
	}
	bars := make([]ta.Bar, 0)
	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil
		}
		if len(record) == 1 && strings.TrimSpace(record[0]) == "" {
			continue
		}
		if len(record) < 6 {
			if strict {
				return nil, nil
			}
			continue
		}
		date, err := time.Parse("2006-01-02", strings.TrimSpace(record[0]))
		if err != nil {
			if strict {
				return nil, nil
			}
			continue
		}
		// 数值使用高精度十进制类型；先按 double 解析，
		// 再由 double 的最短十进制表示构造十进制数值。
		decimalPrototype := num.Int(0)
		values := make([]num.Num, 5)
		valid := true
		for i := range 5 {
			parsed, err := strconv.ParseFloat(strings.TrimSpace(record[i+1]), 64)
			if err != nil || parsed != parsed || parsed > 1e308 || parsed < -1e308 {
				valid = false
				break
			}
			values[i] = decimalPrototype.FromFloat(parsed)
		}
		if !valid {
			if strict {
				return nil, nil
			}
			continue
		}
		end := date.UTC()
		bars = append(bars, ta.Bar{Period: 24 * time.Hour, End: end, Open: values[0], High: values[1], Low: values[2], Close: values[3], Volume: values[4], Amount: decimalPrototype.FromFloat(0)})
	}
	if len(bars) == 0 {
		return nil, nil
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		return nil, nil
	}
	_ = seriesName
	return series, nil
}

type coinbaseCandle struct {
	Start  string
	Open   string
	High   string
	Low    string
	Close  string
	Volume string
}

type binanceBar struct {
	EndTime    int64
	OpenPrice  json.Number
	HighPrice  json.Number
	LowPrice   json.Number
	ClosePrice json.Number
	Volume     json.Number
	Amount     json.Number
}

func inferDuration(previous, current, next *time.Time, fallback time.Duration) time.Duration {
	var candidate time.Duration
	hasCandidate := false
	if next != nil {
		candidate, hasCandidate = next.Sub(*current), true
	} else if previous != nil {
		candidate, hasCandidate = current.Sub(*previous), true
	}
	if hasCandidate {
		if candidate < 0 {
			candidate = -candidate
		}
		if candidate > 0 {
			return candidate
		}
	}
	if fallback > 0 {
		return fallback
	}
	return time.Second
}

// LoadJSONSeriesFromFile 从本地 JSON 文件加载 Coinbase 或 Binance 行情。
func LoadJSONSeriesFromFile(filename string) (*ta.Series, error) {
	if filename == "" || strings.ContainsRune(filename, 0) {
		return nil, nil
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return LoadJSONSeriesBytes(data)
}

// LoadJSONSeriesFromReader 从输入流加载 Coinbase 或 Binance 行情。
func LoadJSONSeriesFromReader(reader io.Reader) (*ta.Series, error) {
	if reader == nil {
		return nil, nil
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}
	return LoadJSONSeriesBytes(data)
}

// LoadJSONSeriesBytes 解析 Coinbase candles 或 Binance ohlc 格式。
func LoadJSONSeriesBytes(data []byte) (*ta.Series, error) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, nil
	}
	if candles, ok := root["candles"]; ok {
		return parseCoinbaseCandles(candles, "CoinbaseData", 0)
	}
	if ohlc, ok := root["ohlc"]; ok {
		name := "BinanceData"
		if raw, ok := root["name"]; ok {
			_ = json.Unmarshal(raw, &name)
		}
		return parseBinanceOHLC(ohlc, name)
	}
	return nil, nil
}

func parseCoinbaseCandles(raw json.RawMessage, seriesName string, knownInterval time.Duration) (*ta.Series, error) {
	var entries []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, nil
	}
	if len(entries) == 0 {
		return ta.NewSeries(nil)
	}
	type candle struct {
		start                          int64
		open, high, low, close, volume string
	}
	parsed := make([]candle, 0, len(entries))
	for _, entry := range entries {
		readString := func(key string, required bool) (string, bool) {
			val, ok := entry[key]
			if !ok || string(val) == "null" {
				return "", !required
			}
			var text string
			if err := json.Unmarshal(val, &text); err == nil {
				return text, true
			}
			return strings.Trim(string(val), "\""), true
		}
		startText, ok := readString("start", true)
		if !ok {
			continue
		}
		open, okOpen := readString("open", true)
		high, okHigh := readString("high", true)
		low, okLow := readString("low", true)
		closeText, okClose := readString("close", true)
		if !okOpen || !okHigh || !okLow || !okClose {
			continue
		}
		start, err := strconv.ParseInt(startText, 10, 64)
		if err != nil {
			continue
		}
		volume, ok := readString("volume", false)
		if !ok || volume == "" {
			volume = "0"
		}
		parsed = append(parsed, candle{start, open, high, low, closeText, volume})
	}
	slices.SortStableFunc(parsed, func(left, right candle) int { return cmp.Compare(left.start, right.start) })
	bars := make([]ta.Bar, 0, len(parsed))
	lastDuration := knownInterval
	for i, item := range parsed {
		start := time.Unix(item.start, 0).UTC()
		duration := knownInterval
		if duration <= 0 {
			var previous, next *time.Time
			if i > 0 {
				value := time.Unix(parsed[i-1].start, 0).UTC()
				previous = &value
			}
			if i+1 < len(parsed) {
				value := time.Unix(parsed[i+1].start, 0).UTC()
				next = &value
			}
			duration = inferDuration(previous, &start, next, lastDuration)
			lastDuration = duration
		}
		parseNum := func(text string) num.Num {
			// 币种字符串直接交给高精度十进制数值工厂解析，不经过浮点中转。
			value, err := num.Parse(text)
			if err != nil {
				return num.NaN()
			}
			return value
		}
		closeValue, volumeValue := parseNum(item.close), parseNum(item.volume)
		bars = append(bars, ta.Bar{Period: duration, End: start.Add(duration), Open: parseNum(item.open), High: parseNum(item.high), Low: parseNum(item.low), Close: closeValue, Volume: volumeValue, Amount: closeValue.Mul(volumeValue)})
	}
	return ta.NewSeries(bars)
}

func parseBinanceOHLC(raw json.RawMessage, seriesName string) (*ta.Series, error) {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	var entries []coinbaseEntry
	if err := decoder.Decode(&entries); err != nil {
		return nil, nil
	}
	slices.SortStableFunc(entries, func(left, right coinbaseEntry) int { return cmp.Compare(left.EndTime, right.EndTime) })
	bars := make([]ta.Bar, 0, len(entries))
	var lastDuration time.Duration
	for i, entry := range entries {
		end := time.UnixMilli(entry.EndTime).UTC()
		var previous, next *time.Time
		if i > 0 {
			value := time.UnixMilli(entries[i-1].EndTime).UTC()
			previous = &value
		}
		if i+1 < len(entries) {
			value := time.UnixMilli(entries[i+1].EndTime).UTC()
			next = &value
		}
		duration := inferDuration(previous, &end, next, lastDuration)
		lastDuration = duration
		parseNum := func(value json.Number) num.Num {
			// json.Number 保留了 JSON 原文，高精度十进制数值据此精确解析。
			parsed, err := num.Parse(value.String())
			if err != nil {
				return num.NaN()
			}
			return parsed
		}
		bars = append(bars, ta.Bar{Period: duration, End: end, Open: parseNum(entry.OpenPrice), High: parseNum(entry.HighPrice), Low: parseNum(entry.LowPrice), Close: parseNum(entry.ClosePrice), Volume: parseNum(entry.Volume), Amount: parseNum(entry.Amount)})
	}
	_ = seriesName
	return ta.NewSeries(bars)
}
