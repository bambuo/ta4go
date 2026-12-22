package datasources_test

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go/examples/datasources"
)

type mockHTTPClient struct {
	requests []datasources.HTTPRequest
	body     string
	status   int
	err      error
}

func (m *mockHTTPClient) Send(request datasources.HTTPRequest) (datasources.HTTPResponse, error) {
	m.requests = append(m.requests, request)
	if m.err != nil {
		return datasources.HTTPResponse{}, m.err
	}
	return datasources.HTTPResponse{StatusCode: m.status, Body: m.body}, nil
}

func parseRequestURL(t *testing.T, request datasources.HTTPRequest) (*url.URL, url.Values) {
	t.Helper()
	parsed, err := url.Parse(request.URL)
	if err != nil {
		t.Fatalf("解析请求 URL %q 失败：%v", request.URL, err)
	}
	return parsed, parsed.Query()
}

func TestCoinbaseHTTPDataSourceSingleLoad(t *testing.T) {
	body, err := os.ReadFile(resourceFile("Coinbase-ETH-USD-PT5M-20260721_20260723.json"))
	if err != nil {
		t.Fatal(err)
	}
	mock := &mockHTTPClient{body: string(body), status: 200}
	source, err := datasources.NewCoinbaseHTTPDataSource(mock, "")
	if err != nil {
		t.Fatal(err)
	}
	if source.ResponseCachingEnabled() {
		t.Error("空缓存目录应禁用缓存")
	}
	pauseCalls := 0
	source.PauseBetweenRequests = func() { pauseCalls++ }
	start := time.Date(2023, 3, 13, 0, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	series, err := source.LoadSeriesInstance("ETH-USD", datasources.CoinbaseFiveMinute, start, end, "")
	if err != nil {
		t.Fatalf("加载 Coinbase 响应失败：%v", err)
	}
	if len(mock.requests) != 1 {
		t.Fatalf("单次加载应发送一次请求，实际 %d", len(mock.requests))
	}
	if pauseCalls != 0 {
		t.Fatalf("单次加载不应触发请求间隔，实际调用 %d 次", pauseCalls)
	}
	requireSeriesStructure(t, "coinbase", series, 5*time.Minute)
	for i := range series.Len() {
		bar := series.Bar(i)
		if bar.End.Unix()%int64(5*time.Minute/time.Second) != 0 {
			t.Errorf("第 %d 根结束时间不是五分钟边界：%s", i, bar.End.Format(time.RFC3339))
		}
		if !bar.Amount.Equal(bar.Close.Mul(bar.Volume)) {
			t.Errorf("第 %d 根成交额不等于收盘价乘成交量：%s != %s",
				i, bar.Amount.String(), bar.Close.Mul(bar.Volume).String())
		}
	}

	parsed, query := parseRequestURL(t, mock.requests[0])
	if parsed.Scheme != "https" || parsed.Host != "api.coinbase.com" {
		t.Errorf("Coinbase 请求目标异常：%s", mock.requests[0].URL)
	}
	if !strings.HasSuffix(parsed.Path, "/products/ETH-USD/candles") {
		t.Errorf("Coinbase 请求路径异常：%s", parsed.Path)
	}
	if mock.requests[0].Headers["Accept"] != "application/json" {
		t.Errorf("Coinbase 请求缺少 JSON Accept 头：%v", mock.requests[0].Headers)
	}
	if query.Get("granularity") != "FIVE_MINUTE" {
		t.Errorf("Coinbase 粒度参数为 %q", query.Get("granularity"))
	}
	if query.Get("limit") != strconv.Itoa(datasources.CoinbaseMaxCandles) {
		t.Errorf("Coinbase limit 参数为 %q", query.Get("limit"))
	}
	if query.Get("start") != strconv.FormatInt(start.Unix(), 10) ||
		query.Get("end") != strconv.FormatInt(end.Unix(), 10) {
		t.Errorf("Coinbase 时间参数异常：%s", parsed.RawQuery)
	}

	mock.requests = nil
	again, err := source.LoadSeriesInstance("ETH-USD", datasources.CoinbaseFiveMinute, start, end, "")
	if err != nil {
		t.Fatalf("重复加载 Coinbase 响应失败：%v", err)
	}
	requireSameSeries(t, "coinbase 重复加载", again, series)
	if len(mock.requests) != 1 {
		t.Errorf("重复加载应各自发送一次请求，实际 %d", len(mock.requests))
	}
}

func TestCoinbaseHTTPDataSourcePagination(t *testing.T) {
	body, err := os.ReadFile(resourceFile("Coinbase-ETH-USD-PT5M-20260721_20260723.json"))
	if err != nil {
		t.Fatal(err)
	}
	mock := &mockHTTPClient{body: string(body), status: 200}
	source, err := datasources.NewCoinbaseHTTPDataSource(mock, "")
	if err != nil {
		t.Fatal(err)
	}
	pauseCalls := 0
	source.PauseBetweenRequests = func() { pauseCalls++ }
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(400 * time.Hour)
	series, err := source.LoadSeriesInstance("ETH-USD", datasources.CoinbaseOneHour, start, end, "")
	if err != nil {
		t.Fatalf("分页加载 Coinbase 失败：%v", err)
	}
	if len(mock.requests) != 2 {
		t.Fatalf("超过 350 根应拆成两次请求，实际 %d", len(mock.requests))
	}
	if pauseCalls != 1 {
		t.Fatalf("两次分页请求之间应暂停一次，实际 %d", pauseCalls)
	}
	requireSeriesStructure(t, "coinbase-paged", series, time.Hour)
	for i := range series.Len() {
		if !series.Bar(i).Amount.IsZero() {
			t.Fatalf("合并后的第 %d 根成交额应为零", i)
		}
	}
	chunkSeconds := int64((350 * time.Hour) / time.Second)
	expectations := []struct {
		start int64
		end   int64
	}{
		{start.Unix(), start.Unix() + chunkSeconds},
		{start.Unix() + chunkSeconds, end.Unix()},
	}
	for i, request := range mock.requests {
		_, query := parseRequestURL(t, request)
		if query.Get("granularity") != "ONE_HOUR" {
			t.Errorf("第 %d 个分页请求粒度异常：%q", i, query.Get("granularity"))
		}
		if query.Get("start") != strconv.FormatInt(expectations[i].start, 10) ||
			query.Get("end") != strconv.FormatInt(expectations[i].end, 10) {
			t.Errorf("第 %d 个分页请求区间异常：%s", i, request.URL)
		}
	}
}

func TestCoinbaseHTTPDataSourceErrorsAndBoundaries(t *testing.T) {
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)

	t.Run("状态码错误", func(t *testing.T) {
		mock := &mockHTTPClient{body: "{}", status: 503}
		source, err := datasources.NewCoinbaseHTTPDataSource(mock, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := source.LoadSeriesInstance("ETH-USD", datasources.CoinbaseFiveMinute, start, end, ""); err == nil {
			t.Error("Coinbase 503 应返回错误")
		}
		if len(mock.requests) != 1 {
			t.Errorf("失败请求应只发送一次，实际 %d", len(mock.requests))
		}
	})
	t.Run("传输错误", func(t *testing.T) {
		mock := &mockHTTPClient{status: 200, err: errors.New("连接失败")}
		source, err := datasources.NewCoinbaseHTTPDataSource(mock, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := source.LoadSeriesInstance("ETH-USD", datasources.CoinbaseFiveMinute, start, end, ""); err == nil {
			t.Error("传输错误应返回错误")
		}
	})
	t.Run("非法参数", func(t *testing.T) {
		mock := &mockHTTPClient{body: `{"candles":[]}`, status: 200}
		source, err := datasources.NewCoinbaseHTTPDataSource(mock, "")
		if err != nil {
			t.Fatal(err)
		}
		cases := []struct {
			name     string
			product  string
			interval datasources.CoinbaseInterval
			start    time.Time
			end      time.Time
		}{
			{"空白产品", " ", datasources.CoinbaseFiveMinute, start, end},
			{"零开始时间", "ETH-USD", datasources.CoinbaseFiveMinute, time.Time{}, end},
			{"零结束时间", "ETH-USD", datasources.CoinbaseFiveMinute, start, time.Time{}},
			{"反向区间", "ETH-USD", datasources.CoinbaseFiveMinute, end, start},
			{"零周期", "ETH-USD", datasources.CoinbaseInterval{Duration: 0, APIValue: "FIVE_MINUTE"}, start, end},
			{"负周期", "ETH-USD", datasources.CoinbaseInterval{Duration: -time.Minute, APIValue: "FIVE_MINUTE"}, start, end},
		}
		for _, tc := range cases {
			if _, err := source.LoadSeriesInstance(tc.product, tc.interval, tc.start, tc.end, ""); err == nil {
				t.Errorf("%s 应返回错误", tc.name)
			}
		}
		if len(mock.requests) != 0 {
			t.Errorf("参数校验失败不应发送请求，实际 %d", len(mock.requests))
		}
		if _, err := source.LoadCoinbaseSeriesByDuration("ETH-USD", 0, start, end); err == nil {
			t.Error("零 Duration 应返回错误")
		}
		if _, err := source.LoadCoinbaseSeriesByBarCount("ETH-USD", datasources.CoinbaseFiveMinute, 0, end, ""); err == nil {
			t.Error("零根数应返回错误")
		}
	})
	t.Run("无效响应", func(t *testing.T) {
		for _, body := range []string{"not json", `{}`, `{"candles":[]}`, `{"candles":[{"start":"bad"}]}`} {
			mock := &mockHTTPClient{body: body, status: 200}
			source, err := datasources.NewCoinbaseHTTPDataSource(mock, "")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := source.LoadSeriesInstance("ETH-USD", datasources.CoinbaseFiveMinute, start, end, ""); err == nil {
				t.Errorf("响应 %q 应返回错误", body)
			}
		}
	})
	t.Run("构造校验", func(t *testing.T) {
		if _, err := datasources.NewCoinbaseHTTPDataSource(nil, ""); err == nil {
			t.Error("空客户端应被拒绝")
		}
		if _, err := datasources.NewCoinbaseHTTPDataSource(&mockHTTPClient{}, "   "); err == nil {
			t.Error("空白缓存目录应被拒绝")
		}
	})
	t.Run("请求构造与枚举映射", func(t *testing.T) {
		minimal := `{"candles":[{"start":"1704067200","open":"100","high":"102","low":"99","close":"101","volume":"2"}]}`
		mock := &mockHTTPClient{body: minimal, status: 200}
		source, err := datasources.NewCoinbaseHTTPDataSource(mock, "")
		if err != nil {
			t.Fatal(err)
		}
		series, err := source.LoadCoinbaseSeriesByDuration("ETH-USD", 90*time.Minute, start, start.Add(48*time.Hour))
		if err != nil {
			t.Fatalf("按 Duration 加载失败：%v", err)
		}
		requireSeriesStructure(t, "coinbase-duration", series, 24*time.Hour)
		_, query := parseRequestURL(t, mock.requests[0])
		if query.Get("granularity") != "ONE_DAY" {
			t.Errorf("未匹配的 Duration 应回退日线，实际粒度 %q", query.Get("granularity"))
		}
		mock.requests = nil
		barEnd := time.Date(2024, 1, 10, 0, 0, 0, 0, time.UTC)
		series, err = source.LoadCoinbaseSeriesByBarCount("ETH-USD", datasources.CoinbaseFiveMinute, 12, barEnd, "")
		if err != nil {
			t.Fatalf("按根数加载失败：%v", err)
		}
		requireSeriesStructure(t, "coinbase-count", series, 5*time.Minute)
		_, query = parseRequestURL(t, mock.requests[0])
		if query.Get("start") != strconv.FormatInt(barEnd.Add(-12*5*time.Minute).Unix(), 10) ||
			query.Get("end") != strconv.FormatInt(barEnd.Unix(), 10) {
			t.Errorf("按根数加载的区间异常：%s", mock.requests[0].URL)
		}
		if got := datasources.MapToCoinbaseInterval(15 * time.Minute); got != datasources.CoinbaseFifteenMinute {
			t.Errorf("15 分钟应映射到 CoinbaseFifteenMinute，实际 %+v", got)
		}
		if got := datasources.MapToCoinbaseInterval(90 * time.Minute); got != datasources.CoinbaseOneDay {
			t.Errorf("未知间隔应回退日线，实际 %+v", got)
		}
	})
}

func readYahooFixture(t *testing.T) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "yahoo_chart_fixture.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestYahooHTTPDataSourceRawAndAdjustedBehavior(t *testing.T) {
	fixture := readYahooFixture(t)
	mock := &mockHTTPClient{body: fixture, status: 200}
	source, err := datasources.NewYahooFinanceHTTPDataSource(mock, "")
	if err != nil {
		t.Fatal(err)
	}
	if source.ResponseCachingEnabled() {
		t.Error("空缓存目录应禁用缓存")
	}
	pauseCalls := 0
	source.PauseBetweenRequests = func() { pauseCalls++ }
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(10 * 24 * time.Hour)
	raw, err := source.LoadSeriesInstance("TEST", datasources.YahooDay1, start, end, "")
	if err != nil {
		t.Fatalf("加载 Yahoo 原始行情失败：%v", err)
	}
	if len(mock.requests) != 1 {
		t.Fatalf("单次 Yahoo 加载应发送一次请求，实际 %d", len(mock.requests))
	}
	if pauseCalls != 0 {
		t.Fatalf("单次 Yahoo 加载不应暂停，实际 %d", pauseCalls)
	}
	requireSeriesStructure(t, "yahoo-raw", raw, 24*time.Hour)
	if raw.Len() != 5 {
		t.Fatalf("含空值的 Yahoo 响应应保留 5 根有效 K 线，实际 %d", raw.Len())
	}
	wantEnds := []int64{1704067200, 1704153600, 1704326400, 1704412800, 1704499200}
	for i, unix := range wantEnds {
		if raw.Bar(i).End.Unix() != unix {
			t.Errorf("Yahoo 第 %d 根结束时间为 %d，期望 %d", i, raw.Bar(i).End.Unix(), unix)
		}
	}
	requireNumEqual(t, "Yahoo 首根开盘", raw.Bar(0).Open, "100")
	requireNumEqual(t, "Yahoo 首根最高", raw.Bar(0).High, "102")
	requireNumEqual(t, "Yahoo 首根最低", raw.Bar(0).Low, "99.5")
	requireNumEqual(t, "Yahoo 首根收盘", raw.Bar(0).Close, "101")
	requireNumEqual(t, "Yahoo 首根成交量", raw.Bar(0).Volume, "1000")
	if !raw.Bar(4).Volume.IsZero() {
		t.Errorf("缺失成交量应按零处理，实际 %s", raw.Bar(4).Volume.String())
	}
	parsed, query := parseRequestURL(t, mock.requests[0])
	if parsed.Scheme != "https" || parsed.Host != "query1.finance.yahoo.com" {
		t.Errorf("Yahoo 请求目标异常：%s", mock.requests[0].URL)
	}
	if !strings.Contains(mock.requests[0].URL, "/chart/TEST?") {
		t.Errorf("Yahoo 请求未包含标的路径：%s", mock.requests[0].URL)
	}
	if mock.requests[0].Headers["User-Agent"] != "Mozilla/5.0" {
		t.Errorf("Yahoo 请求缺少 User-Agent：%v", mock.requests[0].Headers)
	}
	if query.Get("interval") != "1d" ||
		query.Get("period1") != strconv.FormatInt(start.Unix(), 10) ||
		query.Get("period2") != strconv.FormatInt(end.Unix(), 10) {
		t.Errorf("Yahoo 请求参数异常：%s", parsed.RawQuery)
	}

	mock.requests = nil
	adjusted, err := source.LoadAdjustedSeriesInstance("^GSPC", datasources.YahooDay1, start, end)
	if err != nil {
		t.Fatalf("加载 Yahoo 复权行情失败：%v", err)
	}
	if len(mock.requests) != 1 {
		t.Fatalf("复权加载应发送一次请求，实际 %d", len(mock.requests))
	}
	if !strings.Contains(mock.requests[0].URL, "/chart/%5EGSPC?") {
		t.Errorf("Yahoo 请求应转义特殊标的：%s", mock.requests[0].URL)
	}
	requireSeriesStructure(t, "yahoo-adjusted", adjusted, 24*time.Hour)
	if adjusted.Len() != raw.Len() {
		t.Fatalf("复权后 K 线数量为 %d，期望 %d", adjusted.Len(), raw.Len())
	}
	for i := range adjusted.Len() {
		rawBar, adjustedBar := raw.Bar(i), adjusted.Bar(i)
		if !adjustedBar.End.Equal(rawBar.End) {
			t.Errorf("复权第 %d 根结束时间发生变化：%s != %s",
				i, adjustedBar.End.Format(time.RFC3339), rawBar.End.Format(time.RFC3339))
		}
		ratio := adjustedBar.Close.Float64() / rawBar.Close.Float64()
		if ratio <= 0 || ratio >= 1 {
			t.Errorf("第 %d 根复权比例应介于 0 和 1：%g", i, ratio)
		}
		if !closeEnough(adjustedBar.Open.Float64(), rawBar.Open.Float64()*ratio) {
			t.Errorf("第 %d 根复权开盘价未按比例缩放：%g vs %g",
				i, adjustedBar.Open.Float64(), rawBar.Open.Float64()*ratio)
		}
		if !closeEnough(adjustedBar.High.Float64(), rawBar.High.Float64()*ratio) {
			t.Errorf("第 %d 根复权最高价未按比例缩放：%g vs %g",
				i, adjustedBar.High.Float64(), rawBar.High.Float64()*ratio)
		}
		if !closeEnough(adjustedBar.Low.Float64(), rawBar.Low.Float64()*ratio) {
			t.Errorf("第 %d 根复权最低价未按比例缩放：%g vs %g",
				i, adjustedBar.Low.Float64(), rawBar.Low.Float64()*ratio)
		}
		if !closeEnough(adjustedBar.Volume.Float64(), rawBar.Volume.Float64()) {
			t.Errorf("第 %d 根复权成交量不应改变：%g vs %g",
				i, adjustedBar.Volume.Float64(), rawBar.Volume.Float64())
		}
	}
}

func TestYahooHTTPDataSourcePaginationAndErrors(t *testing.T) {
	fixture := readYahooFixture(t)
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)

	t.Run("分页", func(t *testing.T) {
		mock := &mockHTTPClient{body: fixture, status: 200}
		source, err := datasources.NewYahooFinanceHTTPDataSource(mock, "")
		if err != nil {
			t.Fatal(err)
		}
		pauseCalls := 0
		source.PauseBetweenRequests = func() { pauseCalls++ }
		end := start.Add(400 * 24 * time.Hour)
		series, err := source.LoadSeriesInstance("TEST", datasources.YahooDay1, start, end, "")
		if err != nil {
			t.Fatalf("分页加载 Yahoo 失败：%v", err)
		}
		if len(mock.requests) != 2 {
			t.Fatalf("超过保守上限应拆成两次请求，实际 %d", len(mock.requests))
		}
		if pauseCalls != 1 {
			t.Fatalf("分页之间应暂停一次，实际 %d", pauseCalls)
		}
		requireSeriesStructure(t, "yahoo-paged", series, 24*time.Hour)
		if series.Len() != 5 {
			t.Fatalf("分页合并应去重为 5 根 K 线，实际 %d", series.Len())
		}
		chunkSeconds := int64((365 * 24 * time.Hour) / time.Second)
		expectations := []struct {
			start int64
			end   int64
		}{
			{start.Unix(), start.Unix() + chunkSeconds},
			{start.Unix() + chunkSeconds, end.Unix()},
		}
		for i, request := range mock.requests {
			_, query := parseRequestURL(t, request)
			if query.Get("interval") != "1d" {
				t.Errorf("第 %d 个分页请求间隔异常：%q", i, query.Get("interval"))
			}
			if query.Get("period1") != strconv.FormatInt(expectations[i].start, 10) ||
				query.Get("period2") != strconv.FormatInt(expectations[i].end, 10) {
				t.Errorf("第 %d 个分页请求区间异常：%s", i, request.URL)
			}
		}
	})
	t.Run("状态码与传输错误", func(t *testing.T) {
		mock := &mockHTTPClient{body: "{}", status: 429}
		source, err := datasources.NewYahooFinanceHTTPDataSource(mock, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := source.LoadSeriesInstance("TEST", datasources.YahooDay1, start, start.Add(24*time.Hour), ""); err == nil {
			t.Error("Yahoo 429 应返回错误")
		}
		if len(mock.requests) != 1 {
			t.Errorf("失败请求应只发送一次，实际 %d", len(mock.requests))
		}
		mock.err = errors.New("连接失败")
		mock.status = 200
		mock.requests = nil
		if _, err := source.LoadSeriesInstance("TEST", datasources.YahooDay1, start, start.Add(24*time.Hour), ""); err == nil {
			t.Error("传输错误应返回错误")
		}
	})
	t.Run("非法参数", func(t *testing.T) {
		mock := &mockHTTPClient{body: fixture, status: 200}
		source, err := datasources.NewYahooFinanceHTTPDataSource(mock, "")
		if err != nil {
			t.Fatal(err)
		}
		invalid := []struct {
			name     string
			ticker   string
			interval datasources.YahooFinanceInterval
			start    time.Time
			end      time.Time
		}{
			{"空白标的", " ", datasources.YahooDay1, start, start.Add(24 * time.Hour)},
			{"零开始时间", "TEST", datasources.YahooDay1, time.Time{}, start.Add(24 * time.Hour)},
			{"零结束时间", "TEST", datasources.YahooDay1, start, time.Time{}},
			{"反向区间", "TEST", datasources.YahooDay1, start.Add(24 * time.Hour), start},
			{"零间隔", "TEST", datasources.YahooFinanceInterval{Duration: 0, APIValue: "1d"}, start, start.Add(24 * time.Hour)},
		}
		for _, tc := range invalid {
			if _, err := source.LoadSeriesInstance(tc.ticker, tc.interval, tc.start, tc.end, ""); err == nil {
				t.Errorf("%s 应返回错误", tc.name)
			}
		}
		if len(mock.requests) != 0 {
			t.Errorf("参数校验失败不应发送请求，实际 %d", len(mock.requests))
		}
		if _, err := source.LoadYahooSeriesByDuration("TEST", 0, start, start.Add(time.Hour)); err == nil {
			t.Error("零 Duration 应返回错误")
		}
		if _, err := source.LoadYahooSeriesByBarCount("TEST", datasources.YahooDay1, 0, start.Add(24*time.Hour), ""); err == nil {
			t.Error("零根数应返回错误")
		}
	})
	t.Run("无效响应", func(t *testing.T) {
		bodies := []string{
			"not json",
			`{}`,
			`{"chart":{"result":[]}}`,
			`{"chart":{"result":[{}]}}`,
			`{"chart":{"result":[{"timestamp":[1704067200,1704153600],"indicators":{"quote":[{"open":[100],"high":[102],"low":[99],"close":[101],"volume":[10]}]}}]}}`,
			`{"chart":{"result":[{"timestamp":[1704067200],"indicators":{"quote":[{"open":[null],"high":[null],"low":[null],"close":[null],"volume":[null]}]}}]}}`,
		}
		for _, body := range bodies {
			mock := &mockHTTPClient{body: body, status: 200}
			source, err := datasources.NewYahooFinanceHTTPDataSource(mock, "")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := source.LoadSeriesInstance("TEST", datasources.YahooDay1, start, start.Add(24*time.Hour), ""); err == nil {
				t.Errorf("响应 %q 应返回错误", body)
			}
		}
	})
	t.Run("构造与映射", func(t *testing.T) {
		if _, err := datasources.NewYahooFinanceHTTPDataSource(nil, ""); err == nil {
			t.Error("空客户端应被拒绝")
		}
		if _, err := datasources.NewYahooFinanceHTTPDataSource(&mockHTTPClient{}, "   "); err == nil {
			t.Error("空白缓存目录应被拒绝")
		}
		if got := datasources.MapToYahooInterval(2 * time.Minute); got != datasources.YahooDay1 {
			t.Errorf("未知间隔应回退日线，实际 %+v", got)
		}
		if got := datasources.MapToYahooInterval(time.Hour); got != datasources.YahooHour1 {
			t.Errorf("1 小时应映射到 YahooHour1，实际 %+v", got)
		}
	})
	t.Run("按根数加载", func(t *testing.T) {
		mock := &mockHTTPClient{body: fixture, status: 200}
		source, err := datasources.NewYahooFinanceHTTPDataSource(mock, "")
		if err != nil {
			t.Fatal(err)
		}
		end := time.Date(2024, 1, 10, 0, 0, 0, 0, time.UTC)
		series, err := source.LoadYahooSeriesByBarCount("TEST", datasources.YahooDay1, 5, end, "")
		if err != nil {
			t.Fatalf("按根数加载 Yahoo 失败：%v", err)
		}
		requireSeriesStructure(t, "yahoo-count", series, 24*time.Hour)
		if len(mock.requests) != 1 {
			t.Fatalf("按根数加载应发送一次请求，实际 %d", len(mock.requests))
		}
		_, query := parseRequestURL(t, mock.requests[0])
		if query.Get("period1") != strconv.FormatInt(end.Add(-5*24*time.Hour).Unix(), 10) ||
			query.Get("period2") != strconv.FormatInt(end.Unix(), 10) {
			t.Errorf("按根数加载的区间异常：%s", mock.requests[0].URL)
		}
	})
}
