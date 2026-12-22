package datasources

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

const (
	CoinbaseAPIURL     = "https://api.coinbase.com/api/v3/brokerage/market/products/"
	CoinbaseMaxCandles = 350
)

// CoinbaseInterval 对应 Coinbase 高级交易 API 支持的时间粒度。
type CoinbaseInterval struct {
	Duration time.Duration
	APIValue string
}

var (
	CoinbaseOneMinute     = CoinbaseInterval{time.Minute, "ONE_MINUTE"}
	CoinbaseFiveMinute    = CoinbaseInterval{5 * time.Minute, "FIVE_MINUTE"}
	CoinbaseFifteenMinute = CoinbaseInterval{15 * time.Minute, "FIFTEEN_MINUTE"}
	CoinbaseThirtyMinute  = CoinbaseInterval{30 * time.Minute, "THIRTY_MINUTE"}
	CoinbaseOneHour       = CoinbaseInterval{time.Hour, "ONE_HOUR"}
	CoinbaseTwoHour       = CoinbaseInterval{2 * time.Hour, "TWO_HOUR"}
	CoinbaseFourHour      = CoinbaseInterval{4 * time.Hour, "FOUR_HOUR"}
	CoinbaseSixHour       = CoinbaseInterval{6 * time.Hour, "SIX_HOUR"}
	CoinbaseOneDay        = CoinbaseInterval{24 * time.Hour, "ONE_DAY"}
)

var coinbaseIntervals = []CoinbaseInterval{
	CoinbaseOneMinute, CoinbaseFiveMinute, CoinbaseFifteenMinute, CoinbaseThirtyMinute,
	CoinbaseOneHour, CoinbaseTwoHour, CoinbaseFourHour, CoinbaseSixHour, CoinbaseOneDay,
}

// CoinbaseHTTPDataSource 通过可注入 HTTP 客户端加载 Coinbase 蜡烛图。
type CoinbaseHTTPDataSource struct {
	Client               HTTPClientWrapper
	ResponseCacheDir     string
	PauseBetweenRequests func()
}

// NewCoinbaseHTTPDataSource 创建数据源，空缓存目录表示禁用缓存。
func NewCoinbaseHTTPDataSource(client HTTPClientWrapper, responseCacheDir string) (*CoinbaseHTTPDataSource, error) {
	if client == nil {
		return nil, errors.New("Coinbase 数据源需要 HTTP 客户端")
	}
	if responseCacheDir != "" {
		responseCacheDir = strings.TrimSpace(responseCacheDir)
		if responseCacheDir == "" {
			return nil, errors.New("Coinbase 响应缓存目录不能为空白")
		}
	}
	if responseCacheDir != "" {
		if err := os.MkdirAll(responseCacheDir, 0o755); err != nil {
			return nil, err
		}
	}
	return &CoinbaseHTTPDataSource{Client: client, ResponseCacheDir: responseCacheDir, PauseBetweenRequests: func() { time.Sleep(100 * time.Millisecond) }}, nil
}

// SourceName 返回数据源名称。
func (*CoinbaseHTTPDataSource) SourceName() string { return "Coinbase" }

// ResponseCachingEnabled 返回是否启用响应缓存。
func (d *CoinbaseHTTPDataSource) ResponseCachingEnabled() bool { return d.ResponseCacheDir != "" }

// LoadSeriesInstance 加载指定产品、粒度和时间范围，超过 350 根时自动分页合并。
func (d *CoinbaseHTTPDataSource) LoadSeriesInstance(productID string, interval CoinbaseInterval, start, end time.Time, notes string) (*ta.Series, error) {
	if productID == "" || strings.TrimSpace(productID) == "" {
		return nil, errors.New("Coinbase 产品 ID 不能为空")
	}
	if start.IsZero() || end.IsZero() {
		return nil, errors.New("Coinbase 起止时间不能为空")
	}
	if start.After(end) {
		return nil, errors.New("Coinbase 开始时间不能晚于结束时间")
	}
	if interval.Duration <= 0 {
		return nil, errors.New("Coinbase 时间间隔必须为正")
	}
	requestedBars := end.Sub(start) / interval.Duration
	if requestedBars > CoinbaseMaxCandles {
		return d.loadPaginated(productID, interval, start, end, notes)
	}
	return d.loadSingle(productID, interval, start, end, notes)
}

func (d *CoinbaseHTTPDataSource) loadSingle(productID string, interval CoinbaseInterval, start, end time.Time, notes string) (*ta.Series, error) {
	encoded := url.QueryEscape(strings.TrimSpace(productID))
	requestURL := fmt.Sprintf("%s%s/candles?start=%d&end=%d&granularity=%s&limit=%d", CoinbaseAPIURL, encoded, start.Unix(), end.Unix(), interval.APIValue, CoinbaseMaxCandles)
	if d.ResponseCachingEnabled() {
		series, cachePath, hit := loadCachedHTTPSeries(func(body string) (*ta.Series, error) {
			return ParseCoinbaseHTTPResponse(body, productID, interval.Duration)
		}, d.ResponseCacheDir, d.SourceName(), productID, start, end, interval.Duration, notes, time.Now())
		if hit {
			return series, nil
		}
		response, err := d.Client.Send(HTTPRequest{URL: requestURL, Headers: map[string]string{"Accept": "application/json"}})
		if err != nil {
			return nil, fmt.Errorf("请求 Coinbase 失败：%w", err)
		}
		if response.StatusCode != 200 {
			return nil, fmt.Errorf("Coinbase API 返回状态码 %d", response.StatusCode)
		}
		_ = writeHTTPCache(cachePath, response.Body)
		return ParseCoinbaseHTTPResponse(response.Body, productID, interval.Duration)
	}
	response, err := d.Client.Send(HTTPRequest{URL: requestURL, Headers: map[string]string{"Accept": "application/json"}})
	if err != nil {
		return nil, fmt.Errorf("请求 Coinbase 失败：%w", err)
	}
	if response.StatusCode != 200 {
		return nil, fmt.Errorf("Coinbase API 返回状态码 %d", response.StatusCode)
	}
	return ParseCoinbaseHTTPResponse(response.Body, productID, interval.Duration)
}

// DeleteAllCacheFiles 删除该数据源前缀下的全部缓存文件。
func (d *CoinbaseHTTPDataSource) DeleteAllCacheFiles() int {
	return deleteHTTPCacheFiles(d.ResponseCacheDir, d.SourceName(), 0, time.Now())
}

// DeleteCacheFilesOlderThan 删除超过指定年龄的 Coinbase 缓存文件。
func (d *CoinbaseHTTPDataSource) DeleteCacheFilesOlderThan(maxAge time.Duration) int {
	return deleteHTTPCacheFiles(d.ResponseCacheDir, d.SourceName(), maxAge, time.Now())
}

// DeleteStaleCacheFiles 使用默认的三十天阈值清理缓存。
func (d *CoinbaseHTTPDataSource) DeleteStaleCacheFiles() int {
	return d.DeleteCacheFilesOlderThan(30 * 24 * time.Hour)
}

// DeleteStaleCacheFilesOlderThan 使用指定阈值清理缓存。
func (d *CoinbaseHTTPDataSource) DeleteStaleCacheFilesOlderThan(maxAge time.Duration) int {
	return d.DeleteCacheFilesOlderThan(maxAge)
}

// ParseCoinbaseHTTPResponse 解析 Coinbase candles 响应并沿用 DecimalNum 文本精度。
func ParseCoinbaseHTTPResponse(body, productID string, barInterval time.Duration) (*ta.Series, error) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &root); err != nil {
		return nil, err
	}
	raw, ok := root["candles"]
	if !ok {
		return nil, errors.New("Coinbase 响应缺少 candles")
	}
	series, err := parseCoinbaseCandles(raw, productID, barInterval)
	if err != nil || series == nil || series.Len() == 0 {
		return nil, errors.New("Coinbase 响应中没有有效蜡烛图")
	}
	return series, nil
}

func decimalFromDouble(value float64) num.Num {
	if value != value || value > 1.7976931348623157e308 || value < -1.7976931348623157e308 {
		return num.NaN()
	}
	parsed, err := num.Parse(num.Double(value).String())
	if err != nil {
		return num.NaN()
	}
	return parsed
}

func mergeHTTPChunks(chunks []*ta.Series, barInterval time.Duration) (*ta.Series, error) {
	byEnd := make(map[int64]ta.Bar)
	for _, chunk := range chunks {
		for i := range chunk.Len() {
			bar := chunk.Bar(i)
			key := bar.End.UnixNano()
			if _, exists := byEnd[key]; !exists {
				byEnd[key] = bar
			}
		}
	}
	keys := make([]int64, 0, len(byEnd))
	for key := range byEnd {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	bars := make([]ta.Bar, len(keys))
	for i, key := range keys {
		bar := byEnd[key]
		bars[i] = ta.Bar{Period: barInterval, End: bar.End, Open: decimalFromDouble(bar.Open.Float64()), High: decimalFromDouble(bar.High.Float64()), Low: decimalFromDouble(bar.Low.Float64()), Close: decimalFromDouble(bar.Close.Float64()), Volume: decimalFromDouble(bar.Volume.Float64()), Amount: num.Int(0)}
	}
	return ta.NewSeries(bars)
}

func (d *CoinbaseHTTPDataSource) loadPaginated(productID string, interval CoinbaseInterval, start, end time.Time, notes string) (*ta.Series, error) {
	chunkSize := interval.Duration * CoinbaseMaxCandles
	var chunks []*ta.Series
	for current := start; current.Before(end); {
		chunkEnd := current.Add(chunkSize)
		if chunkEnd.After(end) {
			chunkEnd = end
		}
		chunk, err := d.loadSingle(productID, interval, current, chunkEnd, notes)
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
		return nil, errors.New("所有 Coinbase 分页请求均失败")
	}
	return mergeHTTPChunks(chunks, interval.Duration)
}

// MapToCoinbaseInterval 将常见 Duration 映射到 Coinbase 粒度，未匹配时回退日线。
func MapToCoinbaseInterval(duration time.Duration) CoinbaseInterval {
	for _, interval := range coinbaseIntervals {
		if interval.Duration == duration {
			return interval
		}
	}
	return CoinbaseOneDay
}

// LoadCoinbaseSeriesByDuration 对应接口方法，校验参数后加载。
func (d *CoinbaseHTTPDataSource) LoadCoinbaseSeriesByDuration(productID string, interval time.Duration, start, end time.Time) (*ta.Series, error) {
	if strings.TrimSpace(productID) == "" || interval <= 0 || start.IsZero() || end.IsZero() || start.After(end) {
		return nil, errors.New("Coinbase 加载参数无效")
	}
	return d.LoadSeriesInstance(productID, MapToCoinbaseInterval(interval), start, end, "")
}

// LoadCoinbaseSeriesByBarCount 使用 end 作为末端加载指定根数。
func (d *CoinbaseHTTPDataSource) LoadCoinbaseSeriesByBarCount(productID string, interval CoinbaseInterval, barCount int, end time.Time, notes string) (*ta.Series, error) {
	if barCount <= 0 {
		return nil, errors.New("barCount 必须大于零")
	}
	start := end.Add(-time.Duration(barCount) * interval.Duration)
	return d.LoadSeriesInstance(productID, interval, start, end, notes)
}
