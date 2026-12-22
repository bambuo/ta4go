package datasources

import (
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestHTTPCacheFilenames(t *testing.T) {
	dir := t.TempDir()
	start := time.Date(2024, 1, 2, 15, 45, 30, 0, time.UTC)
	end := time.Date(2024, 1, 3, 16, 5, 59, 0, time.UTC)
	durationTokens := map[time.Duration]string{
		time.Minute:         "PT1M",
		5 * time.Minute:     "PT5M",
		15 * time.Minute:    "PT15M",
		30 * time.Minute:    "PT30M",
		time.Hour:           "PT1H",
		2 * time.Hour:       "PT2H",
		4 * time.Hour:       "PT4H",
		6 * time.Hour:       "PT6H",
		24 * time.Hour:      "PT24H",
		7 * 24 * time.Hour:  "PT168H",
		30 * 24 * time.Hour: "PT720H",
	}
	coinbaseDurations := []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute,
		time.Hour, 2 * time.Hour, 4 * time.Hour, 6 * time.Hour, 24 * time.Hour}
	yahooDurations := []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute,
		time.Hour, 4 * time.Hour, 24 * time.Hour, 7 * 24 * time.Hour, 30 * 24 * time.Hour}
	encodedTickers := map[string]string{
		"BTC-USD": "BTC%2DUSD",
		"^GSPC":   "_GSPC",
	}
	seen := make(map[string]string)
	check := func(source, symbol string, interval time.Duration) {
		t.Helper()
		path, err := httpCacheFilePath(dir, source, symbol, start, end, interval, "")
		if err != nil {
			t.Fatalf("%s %s %s 生成缓存路径失败：%v", source, symbol, interval, err)
		}
		cleanDir := filepath.Clean(dir)
		if filepath.Dir(path) != cleanDir {
			t.Errorf("缓存路径 %s 不在缓存目录 %s 下", path, cleanDir)
		}
		base := filepath.Base(path)
		if strings.ContainsAny(base, `/\`) {
			t.Errorf("缓存文件名包含路径分隔符：%s", base)
		}
		prefix := source + "-" + encodedTickers[symbol] + "-" + durationTokens[interval] + "-"
		if !strings.HasPrefix(base, prefix) || !strings.HasSuffix(base, ".json") {
			t.Errorf("缓存文件名 %s 未按 %s 前缀加 .json 组成", base, prefix)
			return
		}
		rest := strings.TrimSuffix(strings.TrimPrefix(base, prefix), ".json")
		parts := strings.Split(rest, "-")
		if len(parts) != 2 {
			t.Errorf("缓存文件名时间字段异常：%s", base)
			return
		}
		startUnix, errStart := strconv.ParseInt(parts[0], 10, 64)
		endUnix, errEnd := strconv.ParseInt(parts[1], 10, 64)
		if errStart != nil || errEnd != nil {
			t.Errorf("缓存文件名时间字段不是整数：%s", base)
			return
		}
		if startUnix > start.Unix() || endUnix > end.Unix() {
			t.Errorf("缓存时间应向下截断：%s 对应 %d/%d，原始 %d/%d",
				base, startUnix, endUnix, start.Unix(), end.Unix())
		}
		if startUnix > endUnix {
			t.Errorf("缓存起始时间晚于结束时间：%s", base)
		}
		if start.Sub(time.Unix(startUnix, 0).UTC()) >= interval ||
			end.Sub(time.Unix(endUnix, 0).UTC()) >= interval {
			t.Errorf("缓存时间截断偏差不应达到间隔 %s：%s", interval, base)
		}
		if interval <= 24*time.Hour {
			seconds := int64(interval / time.Second)
			if startUnix%seconds != 0 || endUnix%seconds != 0 {
				t.Errorf("缓存时间未对齐 %s 间隔边界：%s", interval, base)
			}
		}
		if previous, exists := seen[base]; exists {
			t.Errorf("不同输入产生了相同缓存文件名 %s：%s 与 %s|%s|%s",
				base, previous, source, symbol, interval)
		}
		seen[base] = source + "|" + symbol + "|" + interval.String()
		again, err := httpCacheFilePath(dir, source, symbol, start, end, interval, "")
		if err != nil || again != path {
			t.Errorf("相同输入生成缓存路径不一致：%s / %s (%v)", path, again, err)
		}
	}
	for _, interval := range coinbaseDurations {
		check("Coinbase", "BTC-USD", interval)
	}
	for _, interval := range yahooDurations {
		check("YahooFinance", "^GSPC", interval)
	}

	monthStart := time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC)
	monthPath, err := httpCacheFilePath(dir, "Coinbase", "BTC-USD",
		time.Date(2024, 2, 15, 23, 59, 59, 0, time.UTC),
		time.Date(2024, 2, 16, 0, 0, 1, 0, time.UTC), 30*24*time.Hour, "")
	if err != nil {
		t.Fatal(err)
	}
	monthBase := filepath.Base(monthPath)
	token := "Coinbase-BTC%2DUSD-PT720H-"
	if monthBase != token+strconv.FormatInt(monthStart.Unix(), 10)+"-"+strconv.FormatInt(monthStart.Unix(), 10)+".json" {
		t.Errorf("同一月内的区间应截断到同一月初：%s", monthBase)
	}
}

func TestHTTPCacheTimestampTruncation(t *testing.T) {
	intervals := []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute,
		time.Hour, 4 * time.Hour, 24 * time.Hour, 7 * 24 * time.Hour, 30 * 24 * time.Hour}
	samples := []time.Time{
		time.Date(2024, 1, 2, 15, 45, 30, 123456789, time.UTC),
		time.Date(2024, 1, 2, 15, 46, 0, 0, time.UTC),
		time.Date(2024, 1, 8, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 2, 15, 23, 59, 59, 0, time.UTC),
	}
	for _, interval := range intervals {
		t.Run(interval.String(), func(t *testing.T) {
			var previous time.Time
			for _, sample := range samples {
				truncated := truncateTimestampForCache(sample, interval)
				if truncated.After(sample) {
					t.Errorf("%s 截断结果 %s 晚于原始时间 %s", interval, truncated, sample)
				}
				if truncated.Location() != time.UTC || truncated.Nanosecond() != 0 {
					t.Errorf("%s 截断结果应为整秒 UTC：%s", interval, truncated)
				}
				if !truncateTimestampForCache(truncated, interval).Equal(truncated) {
					t.Errorf("%s 截断不满足幂等性：%s -> %s", interval, truncated, truncateTimestampForCache(truncated, interval))
				}
				if !previous.IsZero() && truncated.Before(previous) {
					t.Errorf("%s 截断应保持时间单调：%s 早于 %s", interval, truncated, previous)
				}
				if sample.Sub(truncated) >= interval {
					t.Errorf("%s 截断偏差 %s 不应达到间隔", interval, sample.Sub(truncated))
				}
				if interval <= 24*time.Hour && truncated.Unix()%int64(interval/time.Second) != 0 {
					t.Errorf("%s 截断结果未对齐日内间隔边界：%s", interval, truncated)
				}
				previous = truncated
			}
		})
	}
}

func isUpperHex(text string) bool {
	for _, char := range text {
		if !(char >= '0' && char <= '9' || char >= 'A' && char <= 'F') {
			return false
		}
	}
	return true
}

func TestHTTPCacheEncodingHelpers(t *testing.T) {
	tickerCases := []struct {
		input string
		want  string
	}{
		{"btc-usd", "BTC%2DUSD"},
		{"BTC-USD", "BTC%2DUSD"},
		{"^GSPC", "_GSPC"},
		{"测试 42", "___42"},
	}
	for _, tc := range tickerCases {
		if got := encodeTickerForCacheFilename(tc.input); got != tc.want {
			t.Errorf("编码标的 %q 得到 %q，期望 %q", tc.input, got, tc.want)
		}
	}
	if got := decodeTickerFromCacheFilename("BTC%2DUSD"); got != "BTC-USD" {
		t.Errorf("解码 %q 得到 %q", "BTC%2DUSD", got)
	}
	if got := decodeTickerFromCacheFilename("A_B%2DC"); got != "A_B-C" {
		t.Errorf("解码 %q 得到 %q", "A_B%2DC", got)
	}
	if got := decodeTickerFromCacheFilename(encodeTickerForCacheFilename("btc-usd")); got != "BTC-USD" {
		t.Errorf("标的编码解码往返得到 %q", got)
	}

	if got := encodeNotesForCacheFilename("close_42-ok", 100); got != "close_42-ok" {
		t.Errorf("安全备注字符不应被转义：%q", got)
	}
	encodedNotes := encodeNotesForCacheFilename("研究 42/%", 100)
	if strings.ContainsAny(encodedNotes, ` /\`) {
		t.Errorf("编码后备注不应含空白或路径分隔符：%q", encodedNotes)
	}
	decoded, err := url.PathUnescape(encodedNotes)
	if err != nil || decoded != "研究 42/%" {
		t.Errorf("备注百分号编码无法还原：%q -> %q (%v)", encodedNotes, decoded, err)
	}

	longNotes := strings.Repeat("中", 100)
	hashed := encodeNotesForCacheFilename(longNotes, 40)
	const hashPrefix = "%sha256-"
	if !strings.HasPrefix(hashed, hashPrefix) || len(hashed) != len(hashPrefix)+64 || !isUpperHex(hashed[len(hashPrefix):]) {
		t.Errorf("超长备注应转换为 SHA-256 摘要：%q", hashed)
	}
	if again := encodeNotesForCacheFilename(longNotes, 40); again != hashed {
		t.Errorf("相同超长备注摘要应保持一致：%q / %q", hashed, again)
	}
	if other := encodeNotesForCacheFilename(strings.Repeat("国", 100), 40); other == hashed {
		t.Errorf("不同超长备注不应得到相同摘要：%q", hashed)
	}
}

func TestHTTPCacheNotesAndPathSafety(t *testing.T) {
	dir := t.TempDir()
	start := time.Date(2024, 1, 2, 15, 45, 30, 0, time.UTC)
	end := time.Date(2024, 1, 3, 16, 5, 59, 0, time.UTC)
	noNotes, err := httpCacheFilePath(dir, "Coinbase", "BTC-USD", start, end, time.Hour, "")
	if err != nil {
		t.Fatal(err)
	}
	plain, err := httpCacheFilePath(dir, "Coinbase", "BTC-USD", start, end, time.Hour, "  Close_42-ok  ")
	if err != nil {
		t.Fatal(err)
	}
	if plain == noNotes {
		t.Error("有备注时应生成不同缓存文件名")
	}
	if base := filepath.Base(plain); !strings.HasSuffix(base, "_%43lose_42-ok.json") {
		t.Errorf("备注应去除首尾空白并保留安全字符：%s", base)
	}
	whitespace, err := httpCacheFilePath(dir, "Coinbase", "BTC-USD", start, end, time.Hour, "   ")
	if err != nil {
		t.Fatal(err)
	}
	if whitespace != noNotes {
		t.Errorf("纯空白备注应等同无备注：%s / %s", whitespace, noNotes)
	}

	safePaths := []struct {
		symbol string
		notes  string
	}{
		{"ETH-USD", "../../etc/passwd"},
		{"../../x", ""},
		{"测试 42", "研究 42/"},
	}
	for _, tc := range safePaths {
		path, err := httpCacheFilePath(dir, "Coinbase", tc.symbol, start, end, 15*time.Minute, tc.notes)
		if err != nil {
			t.Fatalf("生成路径失败 symbol=%q notes=%q：%v", tc.symbol, tc.notes, err)
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil || filepath.IsAbs(rel) || strings.HasPrefix(rel, "..") {
			t.Errorf("缓存路径越出目录：%s", path)
		}
		base := filepath.Base(path)
		if strings.ContainsAny(base, `/\`) || strings.Contains(base, "..") {
			t.Errorf("缓存文件名不应包含未转义的路径片段：%s", base)
		}
		if len([]byte(base)) > maxHTTPCacheFilenameBytes {
			t.Errorf("缓存文件名超过 %d 字节：%d", maxHTTPCacheFilenameBytes, len([]byte(base)))
		}
	}

	longNotes := strings.Repeat("中", 100)
	longPath, err := httpCacheFilePath(dir, "YahooFinance", "LONG-TICKER", start, end, time.Hour, longNotes)
	if err != nil {
		t.Fatal(err)
	}
	longBase := filepath.Base(longPath)
	if len([]byte(longBase)) > maxHTTPCacheFilenameBytes || !strings.HasSuffix(longBase, ".json") {
		t.Errorf("超长备注缓存文件名长度异常：%s", longBase)
	}
	if !strings.Contains(longBase, "_%sha256-") {
		t.Errorf("超长备注应使用摘要文件名：%s", longBase)
	}
	otherLong, err := httpCacheFilePath(dir, "YahooFinance", "LONG-TICKER", start, end, time.Hour, strings.Repeat("国", 100))
	if err != nil {
		t.Fatal(err)
	}
	if otherLong == longPath {
		t.Error("不同超长备注不应共用缓存路径")
	}
}

func TestHTTPCacheValidityBounds(t *testing.T) {
	now := time.Date(2025, 1, 10, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "cache.json")
	if err := os.WriteFile(path, []byte("内容"), 0o644); err != nil {
		t.Fatal(err)
	}
	interval := time.Hour
	if err := os.Chtimes(path, now.Add(-interval), now.Add(-interval)); err != nil {
		t.Fatal(err)
	}
	if isHTTPCacheValid(path, interval, now, now) {
		t.Error("年龄达到时间间隔时按严格小于规则应判定过期")
	}
	if !isHTTPCacheValid(path, interval, now.Add(-2*time.Hour), now) {
		t.Error("历史区间缓存应无限期有效")
	}
	if err := os.Chtimes(path, now.Add(-30*time.Minute), now.Add(-30*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !isHTTPCacheValid(path, interval, now, now) {
		t.Error("未到期缓存应有效")
	}
	if !isHTTPCacheValid(path, interval, now.Add(-30*time.Minute), now) {
		t.Error("结束时刻刚好等于当前时间减间隔时应按当前数据检查文件年龄")
	}
	if err := os.Chtimes(path, now.Add(-2*time.Hour), now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if isHTTPCacheValid(path, interval, now, now) {
		t.Error("当前数据对应的缓存达到时间间隔后应失效")
	}
	if isHTTPCacheValid(filepath.Join(t.TempDir(), "missing.json"), interval, now, now) {
		t.Error("不存在的缓存应无效")
	}
}

func TestHTTPCacheDeleteFiltersAndAges(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2025, 1, 10, 12, 0, 0, 0, time.UTC)
	names := []string{"Coinbase-old.json", "Coinbase-new.json", "YahooFinance-old.json", "notes.txt"}
	for i, name := range names {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(strconv.Itoa(i)), 0o644); err != nil {
			t.Fatal(err)
		}
		modified := now.Add(-48 * time.Hour)
		if name == "Coinbase-new.json" {
			modified = now.Add(-time.Hour)
		}
		if err := os.Chtimes(path, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	if deleted := deleteHTTPCacheFiles(dir, "Coinbase", 24*time.Hour, now); deleted != 1 {
		t.Fatalf("应只删除一个过期 Coinbase 文件，实际 %d", deleted)
	}
	if _, err := os.Stat(filepath.Join(dir, "YahooFinance-old.json")); err != nil {
		t.Error("不应删除其他数据源的缓存")
	}
	if deleted := deleteHTTPCacheFiles(dir, "Coinbase", 0, now); deleted != 1 {
		t.Fatalf("全部清理应删除剩余 Coinbase 文件，实际 %d", deleted)
	}
	if deleted := deleteHTTPCacheFiles(dir, "YahooFinance", 0, now); deleted != 1 {
		t.Fatalf("Yahoo 清理应删除自身缓存，实际 %d", deleted)
	}
	if _, err := os.Stat(filepath.Join(dir, "notes.txt")); err != nil {
		t.Error("不应删除不匹配前缀的文件")
	}
}

type cacheTestClient struct {
	requests int
	body     string
}

func (c *cacheTestClient) Send(HTTPRequest) (HTTPResponse, error) {
	c.requests++
	return HTTPResponse{StatusCode: 200, Body: c.body}, nil
}

func TestHTTPResponseCacheReuseAndLegacyFallback(t *testing.T) {
	resources := filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources")
	body, err := os.ReadFile(filepath.Join(resources, "Coinbase-ETH-USD-PT5M-20260721_20260723.json"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	client := &cacheTestClient{body: string(body)}
	source, err := NewCoinbaseHTTPDataSource(client, dir)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2023, 3, 13, 0, 0, 0, 0, time.UTC)
	end := start.Add(4 * time.Minute)
	if _, err := source.LoadSeriesInstance("ETH-USD", CoinbaseFiveMinute, start, end, "Close 42"); err != nil {
		t.Fatal(err)
	}
	if client.requests != 1 {
		t.Fatalf("首次请求次数应为 1，实际 %d", client.requests)
	}
	path, err := httpCacheFilePath(dir, "Coinbase", "ETH-USD", start, end, 5*time.Minute, "Close 42")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("应写出缓存文件：%v", err)
	}
	if _, err := source.LoadSeriesInstance("ETH-USD", CoinbaseFiveMinute, start.Add(time.Minute), end.Add(-time.Minute), "Close 42"); err != nil {
		t.Fatal(err)
	}
	if client.requests != 1 {
		t.Fatalf("同一截断窗口应命中缓存，请求次数为 %d", client.requests)
	}
	legacyPath, err := httpCacheFilePath(dir, "Coinbase", "ETH-USD", start, end, 5*time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, legacyPath); err != nil {
		t.Fatal(err)
	}
	if _, err := source.LoadSeriesInstance("ETH-USD", CoinbaseFiveMinute, start, end, "Close 42"); err != nil {
		t.Fatal(err)
	}
	if client.requests != 1 {
		t.Fatalf("无注释旧缓存应回退命中，请求次数为 %d", client.requests)
	}
	if deleted := source.DeleteAllCacheFiles(); deleted != 1 {
		t.Fatalf("清理 Coinbase 缓存数量为 %d", deleted)
	}
}

func TestHTTPResponseCacheExpiresForCurrentData(t *testing.T) {
	resources := filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources")
	body, err := os.ReadFile(filepath.Join(resources, "Coinbase-ETH-USD-PT5M-20260721_20260723.json"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	client := &cacheTestClient{body: string(body)}
	source, err := NewCoinbaseHTTPDataSource(client, dir)
	if err != nil {
		t.Fatal(err)
	}
	nowBucket := time.Now().UTC().Truncate(5 * time.Minute)
	start := nowBucket.Add(-time.Minute)
	end := nowBucket.Add(4 * time.Minute)
	if _, err := source.LoadSeriesInstance("ETH-USD", CoinbaseFiveMinute, start, end, ""); err != nil {
		t.Fatal(err)
	}
	if client.requests != 1 {
		t.Fatalf("首次当前数据请求次数为 %d", client.requests)
	}
	path, err := httpCacheFilePath(dir, "Coinbase", "ETH-USD", start, end, 5*time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := source.LoadSeriesInstance("ETH-USD", CoinbaseFiveMinute, start, end, ""); err != nil {
		t.Fatal(err)
	}
	if client.requests != 2 {
		t.Fatalf("当前数据过期后应重新请求，请求次数为 %d", client.requests)
	}
}

func TestYahooRawAndAdjustedShareCachePath(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("testdata", "yahoo_chart_fixture.json"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	client := &cacheTestClient{body: string(body)}
	source, err := NewYahooFinanceHTTPDataSource(client, dir)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(10 * 24 * time.Hour)
	if _, err := source.loadSeriesInstance("TEST", YahooDay1, start, end, "", false); err != nil {
		t.Fatal(err)
	}
	adjusted, err := source.loadSeriesInstance("TEST", YahooDay1, start, end, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if adjusted == nil || adjusted.Len() == 0 {
		t.Fatal("复权行情缓存命中应产生有效结果")
	}
	if client.requests != 1 {
		t.Fatalf("原始与复权 Yahoo 响应共用路径，请求次数为 %d", client.requests)
	}
}
