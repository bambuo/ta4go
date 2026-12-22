package datasources

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

const YahooFinanceAPIURL = "https://query1.finance.yahoo.com/v8/finance/chart/"

// YahooFinanceInterval 对应 Yahoo 图表 API 的时间间隔。
type YahooFinanceInterval struct {
	Duration time.Duration
	APIValue string
}

var (
	YahooMinute1  = YahooFinanceInterval{time.Minute, "1m"}
	YahooMinute5  = YahooFinanceInterval{5 * time.Minute, "5m"}
	YahooMinute15 = YahooFinanceInterval{15 * time.Minute, "15m"}
	YahooMinute30 = YahooFinanceInterval{30 * time.Minute, "30m"}
	YahooHour1    = YahooFinanceInterval{time.Hour, "1h"}
	YahooHour4    = YahooFinanceInterval{4 * time.Hour, "4h"}
	YahooDay1     = YahooFinanceInterval{24 * time.Hour, "1d"}
	YahooWeek1    = YahooFinanceInterval{7 * 24 * time.Hour, "1wk"}
	YahooMonth1   = YahooFinanceInterval{30 * 24 * time.Hour, "1mo"}
)

var yahooIntervals = []YahooFinanceInterval{YahooMinute1, YahooMinute5, YahooMinute15, YahooMinute30, YahooHour1, YahooHour4, YahooDay1, YahooWeek1, YahooMonth1}

// ConservativeLimit 返回单次请求允许的最大时间跨度，避免单次请求过大。
func (interval YahooFinanceInterval) ConservativeLimit() time.Duration {
	switch interval {
	case YahooMinute1, YahooMinute5, YahooMinute15, YahooMinute30:
		return 30 * 24 * time.Hour
	case YahooHour1, YahooHour4:
		return 60 * 24 * time.Hour
	case YahooDay1:
		return 365 * 24 * time.Hour
	case YahooWeek1, YahooMonth1:
		return 365 * 5 * 24 * time.Hour
	default:
		return 365 * 24 * time.Hour
	}
}

// YahooFinanceHTTPDataSource 通过可注入 HTTP 客户端加载 Yahoo 图表 API。
type YahooFinanceHTTPDataSource struct {
	Client               HTTPClientWrapper
	ResponseCacheDir     string
	PauseBetweenRequests func()
}

func NewYahooFinanceHTTPDataSource(client HTTPClientWrapper, responseCacheDir string) (*YahooFinanceHTTPDataSource, error) {
	if client == nil {
		return nil, errors.New("Yahoo Finance 数据源需要 HTTP 客户端")
	}
	if responseCacheDir != "" {
		responseCacheDir = strings.TrimSpace(responseCacheDir)
		if responseCacheDir == "" {
			return nil, errors.New("Yahoo Finance 响应缓存目录不能为空白")
		}
	}
	if responseCacheDir != "" {
		if err := os.MkdirAll(responseCacheDir, 0o755); err != nil {
			return nil, err
		}
	}
	return &YahooFinanceHTTPDataSource{Client: client, ResponseCacheDir: responseCacheDir, PauseBetweenRequests: func() { time.Sleep(100 * time.Millisecond) }}, nil
}

func (*YahooFinanceHTTPDataSource) SourceName() string             { return "YahooFinance" }
func (d *YahooFinanceHTTPDataSource) ResponseCachingEnabled() bool { return d.ResponseCacheDir != "" }

func (d *YahooFinanceHTTPDataSource) LoadSeriesInstance(ticker string, interval YahooFinanceInterval, start, end time.Time, notes string) (*ta.Series, error) {
	return d.loadSeriesInstance(ticker, interval, start, end, notes, false)
}
func (d *YahooFinanceHTTPDataSource) LoadAdjustedSeriesInstance(ticker string, interval YahooFinanceInterval, start, end time.Time) (*ta.Series, error) {
	return d.loadSeriesInstance(ticker, interval, start, end, "", true)
}

func (d *YahooFinanceHTTPDataSource) loadSeriesInstance(ticker string, interval YahooFinanceInterval, start, end time.Time, notes string, adjusted bool) (*ta.Series, error) {
	if strings.TrimSpace(ticker) == "" || start.IsZero() || end.IsZero() || start.After(end) {
		return nil, errors.New("Yahoo Finance 加载参数无效")
	}
	if interval.Duration <= 0 {
		return nil, errors.New("Yahoo Finance 间隔无效")
	}
	if end.Sub(start) > interval.ConservativeLimit() {
		return d.loadPaginated(ticker, interval, start, end, notes, adjusted)
	}
	return d.loadSingle(ticker, interval, start, end, notes, adjusted)
}

func (d *YahooFinanceHTTPDataSource) loadSingle(ticker string, interval YahooFinanceInterval, start, end time.Time, notes string, adjusted bool) (*ta.Series, error) {
	encoded := url.QueryEscape(strings.TrimSpace(ticker))
	requestURL := fmt.Sprintf("%s%s?interval=%s&period1=%d&period2=%d", YahooFinanceAPIURL, encoded, interval.APIValue, start.Unix(), end.Unix())
	if d.ResponseCachingEnabled() {
		series, cachePath, hit := loadCachedHTTPSeries(func(body string) (*ta.Series, error) {
			return ParseYahooFinanceHTTPResponse(body, ticker, interval.Duration, adjusted)
		}, d.ResponseCacheDir, d.SourceName(), ticker, start, end, interval.Duration, notes, time.Now())
		if hit {
			return series, nil
		}
		response, err := d.Client.Send(HTTPRequest{URL: requestURL, Headers: map[string]string{"User-Agent": "Mozilla/5.0"}})
		if err != nil {
			return nil, fmt.Errorf("请求 Yahoo Finance 失败：%w", err)
		}
		if response.StatusCode != 200 {
			return nil, fmt.Errorf("Yahoo Finance API 返回状态码 %d", response.StatusCode)
		}
		_ = writeHTTPCache(cachePath, response.Body)
		return ParseYahooFinanceHTTPResponse(response.Body, ticker, interval.Duration, adjusted)
	}
	response, err := d.Client.Send(HTTPRequest{URL: requestURL, Headers: map[string]string{"User-Agent": "Mozilla/5.0"}})
	if err != nil {
		return nil, fmt.Errorf("请求 Yahoo Finance 失败：%w", err)
	}
	if response.StatusCode != 200 {
		return nil, fmt.Errorf("Yahoo Finance API 返回状态码 %d", response.StatusCode)
	}
	return ParseYahooFinanceHTTPResponse(response.Body, ticker, interval.Duration, adjusted)
}

// DeleteAllCacheFiles 删除该数据源前缀下的全部缓存文件。
func (d *YahooFinanceHTTPDataSource) DeleteAllCacheFiles() int {
	return deleteHTTPCacheFiles(d.ResponseCacheDir, d.SourceName(), 0, time.Now())
}

// DeleteCacheFilesOlderThan 删除超过指定年龄的 Yahoo Finance 缓存文件。
func (d *YahooFinanceHTTPDataSource) DeleteCacheFilesOlderThan(maxAge time.Duration) int {
	return deleteHTTPCacheFiles(d.ResponseCacheDir, d.SourceName(), maxAge, time.Now())
}

// DeleteStaleCacheFiles 按默认的三十天过期阈值清理缓存。
func (d *YahooFinanceHTTPDataSource) DeleteStaleCacheFiles() int {
	return d.DeleteCacheFilesOlderThan(30 * 24 * time.Hour)
}

// DeleteStaleCacheFilesOlderThan 使用指定阈值清理缓存。
func (d *YahooFinanceHTTPDataSource) DeleteStaleCacheFilesOlderThan(maxAge time.Duration) int {
	return d.DeleteCacheFilesOlderThan(maxAge)
}

func yahooJSONNumber(raw json.RawMessage) (float64, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return 0, false
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
	return value, err == nil
}

func yahooJSONInt64(raw json.RawMessage) (int64, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return 0, false
	}
	value, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	return value, err == nil
}

// ParseYahooFinanceHTTPResponse 解析 chart.result[0] 行情，复刻 double 计算后转 DecimalNum 的语义。
func ParseYahooFinanceHTTPResponse(body, ticker string, barInterval time.Duration, adjusted bool) (*ta.Series, error) {
	var root struct {
		Chart struct {
			Result []struct {
				Timestamp  []json.RawMessage `json:"timestamp"`
				Indicators struct {
					Quote []struct {
						Open   []json.RawMessage `json:"open"`
						High   []json.RawMessage `json:"high"`
						Low    []json.RawMessage `json:"low"`
						Close  []json.RawMessage `json:"close"`
						Volume []json.RawMessage `json:"volume"`
					} `json:"quote"`
					Adjusted []struct {
						Adjusted []json.RawMessage `json:"adjclose"`
					} `json:"adjclose"`
				} `json:"indicators"`
			} `json:"result"`
		} `json:"chart"`
	}
	if err := json.Unmarshal([]byte(body), &root); err != nil {
		return nil, err
	}
	if len(root.Chart.Result) == 0 {
		return nil, errors.New("Yahoo Finance 响应没有 result")
	}
	result := root.Chart.Result[0]
	if result.Timestamp == nil || len(result.Indicators.Quote) == 0 {
		return nil, errors.New("Yahoo Finance 响应缺少 timestamp、quote 或 indicators")
	}
	quote := result.Indicators.Quote[0]
	if len(quote.Open) < len(result.Timestamp) || len(quote.High) < len(result.Timestamp) || len(quote.Low) < len(result.Timestamp) || len(quote.Close) < len(result.Timestamp) || len(quote.Volume) < len(result.Timestamp) {
		return nil, errors.New("Yahoo Finance 行情数组长度不足")
	}
	var adjustedCloses []json.RawMessage
	if len(result.Indicators.Adjusted) > 0 {
		adjustedCloses = result.Indicators.Adjusted[0].Adjusted
	}
	var bars []ta.Bar
	for i, rawTimestamp := range result.Timestamp {
		if len(rawTimestamp) == 0 || string(rawTimestamp) == "null" || len(quote.Open[i]) == 0 || string(quote.Open[i]) == "null" || len(quote.High[i]) == 0 || string(quote.High[i]) == "null" || len(quote.Low[i]) == 0 || string(quote.Low[i]) == "null" || len(quote.Close[i]) == 0 || string(quote.Close[i]) == "null" {
			continue
		}
		timestamp, ok := yahooJSONInt64(rawTimestamp)
		open, okOpen := yahooJSONNumber(quote.Open[i])
		high, okHigh := yahooJSONNumber(quote.High[i])
		low, okLow := yahooJSONNumber(quote.Low[i])
		closeValue, okClose := yahooJSONNumber(quote.Close[i])
		if !ok || !okOpen || !okHigh || !okLow || !okClose {
			return nil, errors.New("Yahoo Finance 数值无法解析")
		}
		volume := 0.0
		if len(quote.Volume[i]) != 0 && string(quote.Volume[i]) != "null" {
			value, okVolume := yahooJSONNumber(quote.Volume[i])
			if !okVolume {
				return nil, errors.New("Yahoo Finance 成交量无法解析")
			}
			volume = value
		}
		if adjusted && adjustedCloses != nil && i < len(adjustedCloses) && len(adjustedCloses[i]) != 0 && string(adjustedCloses[i]) != "null" && closeValue != 0 {
			adjustedClose, okAdjusted := yahooJSONNumber(adjustedCloses[i])
			if !okAdjusted {
				return nil, errors.New("Yahoo Finance 复权收盘价无法解析")
			}
			ratio := adjustedClose / closeValue
			if !math.IsNaN(ratio) && !math.IsInf(ratio, 0) {
				open *= ratio
				high *= ratio
				low *= ratio
				closeValue = adjustedClose
			}
		}
		bars = append(bars, ta.Bar{Period: barInterval, End: time.Unix(timestamp, 0).UTC(), Open: decimalFromDouble(open), High: decimalFromDouble(high), Low: decimalFromDouble(low), Close: decimalFromDouble(closeValue), Volume: decimalFromDouble(volume), Amount: num.Int(0)})
	}
	if len(bars) == 0 {
		return nil, errors.New("Yahoo Finance 响应没有有效 K 线")
	}
	return ta.NewSeries(bars)
}

func (d *YahooFinanceHTTPDataSource) loadPaginated(ticker string, interval YahooFinanceInterval, start, end time.Time, notes string, adjusted bool) (*ta.Series, error) {
	chunkSize := interval.ConservativeLimit()
	var chunks []*ta.Series
	for current := start; current.Before(end); {
		chunkEnd := current.Add(chunkSize)
		if chunkEnd.After(end) {
			chunkEnd = end
		}
		chunk, err := d.loadSingle(ticker, interval, current, chunkEnd, notes, adjusted)
		if err == nil && chunk != nil && chunk.Len() > 0 {
			chunks = append(chunks, chunk)
		}
		current = chunkEnd
		if chunkEnd.Equal(end) || !current.Before(end) {
			break
		}
		if d.PauseBetweenRequests != nil {
			d.PauseBetweenRequests()
		}
	}
	if len(chunks) == 0 {
		return nil, errors.New("所有 Yahoo Finance 分页请求均失败")
	}
	return mergeHTTPChunks(chunks, interval.Duration)
}

// MapToYahooInterval 将常见 Duration 映射到 Yahoo 粒度，未匹配时回退日线。
func MapToYahooInterval(duration time.Duration) YahooFinanceInterval {
	for _, interval := range yahooIntervals {
		if interval.Duration == duration {
			return interval
		}
	}
	return YahooDay1
}

// LoadYahooSeriesByDuration 对应接口方法。
func (d *YahooFinanceHTTPDataSource) LoadYahooSeriesByDuration(ticker string, interval time.Duration, start, end time.Time) (*ta.Series, error) {
	if strings.TrimSpace(ticker) == "" || interval <= 0 || start.IsZero() || end.IsZero() || start.After(end) {
		return nil, errors.New("Yahoo Finance 加载参数无效")
	}
	return d.LoadSeriesInstance(ticker, MapToYahooInterval(interval), start, end, "")
}

// LoadYahooSeriesByBarCount 使用 end 作为末端加载指定根数。
func (d *YahooFinanceHTTPDataSource) LoadYahooSeriesByBarCount(ticker string, interval YahooFinanceInterval, barCount int, end time.Time, notes string) (*ta.Series, error) {
	if barCount <= 0 {
		return nil, errors.New("barCount 必须大于零")
	}
	start := end.Add(-time.Duration(barCount) * interval.Duration)
	return d.LoadSeriesInstance(ticker, interval, start, end, notes)
}
