package datasources_test

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/datasources"
	"github.com/biuware/ta4go/num"
)

func resourceFile(name string) string {
	return filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources", name)
}

func closeEnough(got, want float64) bool {
	return got == want || math.Abs(got-want) <= 1e-9*max(1, math.Abs(want))
}

func parseDecimal(t *testing.T, text string) num.Num {
	t.Helper()
	value, err := num.Parse(text)
	if err != nil {
		t.Fatalf("解析十进制 %q 失败：%v", text, err)
	}
	return value
}

func requireNumEqual(t *testing.T, label string, got num.Num, want string) {
	t.Helper()
	expected := parseDecimal(t, want)
	if !got.Equal(expected) {
		t.Errorf("%s 为 %s，期望 %s", label, got.String(), want)
	}
}

func requireValidBar(t *testing.T, label string, bar ta.Bar) {
	t.Helper()
	numbers := []struct {
		name  string
		value num.Num
	}{
		{"开盘价", bar.Open}, {"最高价", bar.High}, {"最低价", bar.Low},
		{"收盘价", bar.Close}, {"成交量", bar.Volume}, {"成交额", bar.Amount},
	}
	for _, item := range numbers {
		value := item.value.Float64()
		if item.value.IsNaN() || math.IsNaN(value) || math.IsInf(value, 0) {
			t.Fatalf("%s 的%s不是有限数值：%s", label, item.name, item.value.String())
		}
	}
	zero := num.Int(0)
	if !zero.Less(bar.Low) || !zero.Less(bar.Open) || !zero.Less(bar.High) || !zero.Less(bar.Close) {
		t.Errorf("%s 价格必须为正：O=%s H=%s L=%s C=%s", label,
			bar.Open.String(), bar.High.String(), bar.Low.String(), bar.Close.String())
	}
	if bar.High.Less(bar.Open) || bar.High.Less(bar.Close) || bar.High.Less(bar.Low) ||
		bar.Open.Less(bar.Low) || bar.Close.Less(bar.Low) {
		t.Errorf("%s 高低价关系无效：O=%s H=%s L=%s C=%s", label,
			bar.Open.String(), bar.High.String(), bar.Low.String(), bar.Close.String())
	}
	if bar.Volume.Less(zero) {
		t.Errorf("%s 成交量为负：%s", label, bar.Volume.String())
	}
	if bar.Amount.Less(zero) {
		t.Errorf("%s 成交额为负：%s", label, bar.Amount.String())
	}
}

func requireSeriesStructure(t *testing.T, label string, series *ta.Series, period time.Duration) {
	t.Helper()
	if series == nil {
		t.Fatalf("%s：数据序列为空", label)
	}
	if series.Len() == 0 {
		t.Fatalf("%s：数据序列没有任何 K 线", label)
	}
	var previous time.Time
	for i := range series.Len() {
		bar := series.Bar(i)
		if bar.Period != period {
			t.Fatalf("%s 第 %d 根周期为 %s，期望 %s", label, i, bar.Period, period)
		}
		if bar.End.IsZero() || bar.End.Location() != time.UTC {
			t.Fatalf("%s 第 %d 根结束时间不是 UTC：%v", label, i, bar.End)
		}
		if i > 0 && !bar.End.After(previous) {
			t.Errorf("%s 第 %d 根结束时间 %s 未晚于前一根 %s", label, i,
				bar.End.Format(time.RFC3339Nano), previous.Format(time.RFC3339Nano))
		}
		requireValidBar(t, fmt.Sprintf("%s 第 %d 根", label, i), bar)
		previous = bar.End
	}
}

func sameBar(left, right ta.Bar) bool {
	return left.End.Equal(right.End) &&
		left.Period == right.Period &&
		left.Trades == right.Trades &&
		left.Open.Equal(right.Open) &&
		left.High.Equal(right.High) &&
		left.Low.Equal(right.Low) &&
		left.Close.Equal(right.Close) &&
		left.Volume.Equal(right.Volume) &&
		left.Amount.Equal(right.Amount)
}

func requireSameSeries(t *testing.T, label string, got, want *ta.Series) {
	t.Helper()
	if got == nil || want == nil {
		t.Fatalf("%s：比较的数据序列不能为空：%v / %v", label, got, want)
	}
	if got.Len() != want.Len() {
		t.Fatalf("%s：K 线数量为 %d，期望 %d", label, got.Len(), want.Len())
	}
	for i := range want.Len() {
		if !sameBar(got.Bar(i), want.Bar(i)) {
			t.Errorf("%s 第 %d 根不一致：%+v / %+v", label, i, got.Bar(i), want.Bar(i))
		}
	}
}

func TestRealMarketSeriesProperties(t *testing.T) {
	cases := []struct {
		name   string
		file   string
		period time.Duration
		load   func(string) (*ta.Series, error)
		check  func(*testing.T, *ta.Series)
	}{
		{
			name:   "aapl-csv",
			file:   "AAPL-PT1D-20130102_20131231.csv",
			period: 24 * time.Hour,
			load:   datasources.LoadCSVSeries,
			check: func(t *testing.T, series *ta.Series) {
				for i := range series.Len() {
					if !series.Bar(i).Amount.IsZero() {
						t.Fatalf("CSV 日线第 %d 根成交额应为零：%s", i, series.Bar(i).Amount.String())
					}
				}
			},
		},
		{
			name:   "coinbase-json",
			file:   "Coinbase-ETH-USD-PT1D-20241105_20251020.json",
			period: 24 * time.Hour,
			load:   datasources.LoadJSONSeriesFromFile,
			check: func(t *testing.T, series *ta.Series) {
				for i := range series.Len() {
					bar := series.Bar(i)
					if !bar.Amount.Equal(bar.Close.Mul(bar.Volume)) {
						t.Fatalf("Coinbase 第 %d 根成交额应等于收盘价乘成交量：%s != %s",
							i, bar.Amount.String(), bar.Close.Mul(bar.Volume).String())
					}
				}
			},
		},
		{
			name:   "binance-json",
			file:   "Binance-ETH-USD-PT5M-20230313_20230315.json",
			period: 5 * time.Minute,
			load:   datasources.LoadJSONSeriesFromFile,
			check: func(t *testing.T, series *ta.Series) {
				if series.Len() < 2 {
					t.Fatalf("币安 JSON 应含多根 K 线，实际 %d", series.Len())
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			first, err := tc.load(resourceFile(tc.file))
			if err != nil || first == nil {
				t.Fatalf("加载真实行情 %s 失败：%v", tc.file, err)
			}
			requireSeriesStructure(t, tc.name, first, tc.period)
			tc.check(t, first)

			second, err := tc.load(resourceFile(tc.file))
			if err != nil || second == nil {
				t.Fatalf("重新加载真实行情 %s 失败：%v", tc.file, err)
			}
			requireSameSeries(t, tc.name+" 重复加载", second, first)
		})
	}
}

func TestCSVLoaderFilteringStrictAndIsolation(t *testing.T) {
	dir := t.TempDir()
	mixedPath := filepath.Join(dir, "mixed.csv")
	mixed := "date,open,high,low,close,volume\n" +
		"2024-01-02,10,12,9,11,100\n" +
		"bad-date,10,12,9,11,100\n" +
		"2024-01-03,11,13,10,12.5,200\n" +
		"2024-01-04,1,2\n" +
		"\n" +
		"2024-01-05,12,14,11,13,300\n"
	if err := os.WriteFile(mixedPath, []byte(mixed), 0o644); err != nil {
		t.Fatal(err)
	}
	lenient, err := datasources.LoadCSVSeries(mixedPath)
	if err != nil || lenient == nil {
		t.Fatalf("宽松模式应跳过无效行并保留有效数据：%v", err)
	}
	requireSeriesStructure(t, "mixed-csv", lenient, 24*time.Hour)
	if lenient.Len() != 3 {
		t.Fatalf("宽松模式应保留 3 根有效 K 线，实际 %d", lenient.Len())
	}
	wantEnds := []time.Time{
		time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 1, 3, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC),
	}
	for i, end := range wantEnds {
		if !lenient.Bar(i).End.Equal(end) {
			t.Errorf("第 %d 根结束时间为 %s，期望 %s", i, lenient.Bar(i).End.Format(time.RFC3339), end.Format(time.RFC3339))
		}
	}
	requireNumEqual(t, "首根收盘价", lenient.Bar(0).Close, "11")
	requireNumEqual(t, "次根收盘价", lenient.Bar(1).Close, "12.5")
	requireNumEqual(t, "末根成交量", lenient.Bar(2).Volume, "300")
	if !lenient.Bar(0).Amount.IsZero() || !lenient.Bar(2).Amount.IsZero() {
		t.Error("CSV 日线加载器应将成交额置零")
	}

	strictMixed, err := datasources.LoadCSVSeriesStrict(mixedPath)
	if err != nil || strictMixed != nil {
		t.Fatalf("严格模式遇到无效行应返回空结果：%v %v", strictMixed, err)
	}

	snapshot := make([]ta.Bar, lenient.Len())
	for i := range snapshot {
		snapshot[i] = lenient.Bar(i)
	}
	if err := os.WriteFile(mixedPath, []byte("date,open,high,low,close,volume\n2025-06-01,1,2,0.5,1.5,42\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i, bar := range snapshot {
		if !sameBar(lenient.Bar(i), bar) {
			t.Fatalf("覆盖源文件后第 %d 根 K 线发生变化", i)
		}
	}

	validPath := filepath.Join(dir, "valid.csv")
	valid := "date,open,high,low,close,volume\n2024-01-02,10,12,9,11,100\n2024-01-03,11,13,10,12.5,200\n"
	if err := os.WriteFile(validPath, []byte(valid), 0o644); err != nil {
		t.Fatal(err)
	}
	normalValid, err := datasources.LoadCSVSeries(validPath)
	if err != nil || normalValid == nil {
		t.Fatalf("有效 CSV 加载失败：%v", err)
	}
	strictValid, err := datasources.LoadCSVSeriesStrict(validPath)
	if err != nil || strictValid == nil {
		t.Fatalf("严格模式加载有效 CSV 失败：%v", err)
	}
	requireSameSeries(t, "严格与宽松模式", strictValid, normalValid)

	emptyPath := filepath.Join(dir, "empty.csv")
	if err := os.WriteFile(emptyPath, []byte("date,open,high,low,close,volume\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, loader := range []func(string) (*ta.Series, error){datasources.LoadCSVSeries, datasources.LoadCSVSeriesStrict} {
		if series, err := loader(emptyPath); err != nil || series != nil {
			t.Fatalf("仅表头 CSV 应返回空结果：%v %v", series, err)
		}
	}
}

func TestJSONSeriesStructuralSemantics(t *testing.T) {
	coinbaseBody := []byte(`{"candles":[
		{"start":"1704153600","open":"102.5","high":"104","low":"101.5","close":"103.25","volume":"4"},
		{"start":"bad","open":"1","high":"1","low":"1","close":"1","volume":"1"},
		{"start":"1704067200","open":"100","high":"102","low":"99.5","close":"101","volume":"2"},
		{"start":"1704326400","high":"1","low":"1","close":"1","volume":"1"},
		{"start":"1704240000","open":"103","high":"105","low":"102","close":"104.5"}
	]}`)
	coinbase, err := datasources.LoadJSONSeriesBytes(coinbaseBody)
	if err != nil || coinbase == nil {
		t.Fatalf("解析 Coinbase JSON 失败：%v", err)
	}
	requireSeriesStructure(t, "coinbase", coinbase, 24*time.Hour)
	if coinbase.Len() != 3 {
		t.Fatalf("Coinbase 应保留 3 根有效 K 线并排序，实际 %d", coinbase.Len())
	}
	firstEnd := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
	for i := range coinbase.Len() {
		if !coinbase.Bar(i).End.Equal(firstEnd.Add(time.Duration(i) * 24 * time.Hour)) {
			t.Errorf("Coinbase 第 %d 根结束时间未按起点加周期递增：%s", i, coinbase.Bar(i).End.Format(time.RFC3339))
		}
	}
	requireNumEqual(t, "Coinbase 首根开盘", coinbase.Bar(0).Open, "100")
	requireNumEqual(t, "Coinbase 首根最高", coinbase.Bar(0).High, "102")
	requireNumEqual(t, "Coinbase 首根最低", coinbase.Bar(0).Low, "99.5")
	requireNumEqual(t, "Coinbase 首根收盘", coinbase.Bar(0).Close, "101")
	requireNumEqual(t, "Coinbase 首根成交量", coinbase.Bar(0).Volume, "2")
	requireNumEqual(t, "Coinbase 首根成交额", coinbase.Bar(0).Amount, "202")
	requireNumEqual(t, "Coinbase 缺省成交量", coinbase.Bar(2).Volume, "0")
	requireNumEqual(t, "Coinbase 缺省成交额", coinbase.Bar(2).Amount, "0")
	if !coinbase.Bar(1).Amount.Equal(coinbase.Bar(1).Close.Mul(coinbase.Bar(1).Volume)) {
		t.Error("Coinbase 成交额应由收盘价乘成交量得出")
	}

	binanceBody := []byte(`{"name":"TEST","ohlc":[
		{"endTime":1704067500000,"openPrice":101,"highPrice":102,"lowPrice":100,"closePrice":101.5,"volume":3,"amount":304.5},
		{"endTime":1704067200000,"openPrice":100,"highPrice":101,"lowPrice":99,"closePrice":100.5,"volume":2,"amount":201},
		{"endTime":1704067800000,"openPrice":101.5,"highPrice":103,"lowPrice":101,"closePrice":102,"volume":4,"amount":408}
	]}`)
	binance, err := datasources.LoadJSONSeriesBytes(binanceBody)
	if err != nil || binance == nil {
		t.Fatalf("解析 Binance JSON 失败：%v", err)
	}
	requireSeriesStructure(t, "binance", binance, 5*time.Minute)
	if binance.Len() != 3 {
		t.Fatalf("Binance 应保留 3 根 K 线，实际 %d", binance.Len())
	}
	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range binance.Len() {
		bar := binance.Bar(i)
		if !bar.End.Equal(base.Add(time.Duration(i) * 5 * time.Minute)) {
			t.Errorf("Binance 第 %d 根结束时间未按升序排列：%s", i, bar.End.Format(time.RFC3339Nano))
		}
	}
	requireNumEqual(t, "Binance 首根收盘", binance.Bar(0).Close, "100.5")
	requireNumEqual(t, "Binance 首根成交额", binance.Bar(0).Amount, "201")
	requireNumEqual(t, "Binance 中根成交量", binance.Bar(1).Volume, "3")
	requireNumEqual(t, "Binance 末根开盘", binance.Bar(2).Open, "101.5")
}

func TestJSONInputIsolationAndReaderConsistency(t *testing.T) {
	body := []byte(`{"candles":[{"start":"1704067200","open":"100","high":"102","low":"99.5","close":"101","volume":"2"},` +
		`{"start":"1704153600","open":"102.5","high":"104","low":"101.5","close":"103.25","volume":"4"}]}`)
	original := string(body)
	fromBytes, err := datasources.LoadJSONSeriesBytes(body)
	if err != nil || fromBytes == nil {
		t.Fatalf("加载 JSON 字节失败：%v", err)
	}
	for i := range body {
		body[i] = ' '
	}
	fromBytesAgain, err := datasources.LoadJSONSeriesBytes([]byte(original))
	if err != nil || fromBytesAgain == nil {
		t.Fatalf("重新加载 JSON 字节失败：%v", err)
	}
	requireSameSeries(t, "字节输入隔离", fromBytes, fromBytesAgain)

	fromReader, err := datasources.LoadJSONSeriesFromReader(strings.NewReader(original))
	if err != nil || fromReader == nil {
		t.Fatalf("从 Reader 加载 JSON 失败：%v", err)
	}
	requireSameSeries(t, "Reader 与字节一致", fromReader, fromBytes)

	bar := fromBytes.Bar(0)
	bar.Close = num.Int(-1)
	if !fromBytes.Bar(0).Close.Equal(fromBytesAgain.Bar(0).Close) {
		t.Error("修改返回的 Bar 值不应影响数据序列")
	}
}

func TestDatasourceEdgeCases(t *testing.T) {
	if series, err := datasources.LoadCSVSeries("not-found-file.csv"); err != nil || series != nil {
		t.Fatalf("缺失 CSV 应返回空结果：%v %v", series, err)
	}
	if series, err := datasources.LoadCSVSeries(""); err != nil || series != nil {
		t.Fatalf("空 CSV 路径应返回空结果：%v %v", series, err)
	}
	if series, err := datasources.LoadJSONSeriesFromFile("not-found-file.json"); err != nil || series != nil {
		t.Fatalf("缺失 JSON 应返回空结果：%v %v", series, err)
	}
	if series, err := datasources.LoadJSONSeriesFromReader(nil); err != nil || series != nil {
		t.Fatalf("空输入流应返回空结果：%v %v", series, err)
	}
	if series, err := datasources.LoadJSONSeriesBytes([]byte("invalid json")); err != nil || series != nil {
		t.Fatalf("无效 JSON 应返回空结果：%v %v", series, err)
	}
	if series, err := datasources.LoadJSONSeriesBytes([]byte(`{"unknown":[]}`)); err != nil || series != nil {
		t.Fatalf("未知 JSON 格式应返回空结果：%v %v", series, err)
	}
	for _, body := range []string{`{"candles":[]}`, `{"ohlc":[]}`} {
		series, err := datasources.LoadJSONSeriesBytes([]byte(body))
		if err != nil || series == nil || series.Len() != 0 {
			t.Fatalf("空行情数组 %s 应得到空序列：%v %v", body, series, err)
		}
	}
}
