package indicators_test

import (
	"encoding/csv"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/datasources"
	"github.com/biuware/ta4go/examples/indicators"
	"github.com/biuware/ta4go/num"
)

func parseCSVRows(t *testing.T, content string) [][]string {
	t.Helper()
	rows, err := csv.NewReader(strings.NewReader(content)).ReadAll()
	if err != nil {
		t.Fatalf("CSV 解析失败：%v", err)
	}
	return rows
}

func loadBitstampSeries(t *testing.T) *ta.Series {
	t.Helper()
	resource := filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources",
		"Bitstamp-BTC-USD-PT5M-20131125_20131201.csv")
	series, err := datasources.LoadBitstampSeries(resource)
	if err != nil || series == nil || series.Len() == 0 {
		t.Fatalf("加载 Bitstamp 行情失败：%v", err)
	}
	return series
}

func syntheticSeries(t *testing.T, count int) *ta.Series {
	t.Helper()
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	bars := make([]ta.Bar, 0, count)
	for index := range count {
		price := 100 + math.Sin(float64(index)/5.0)*10
		bars = append(bars, ta.Bar{
			Period: time.Minute,
			End:    start.Add(time.Duration(index+1) * time.Minute),
			Open:   num.Double(price - 0.5),
			High:   num.Double(price + 1),
			Low:    num.Double(price - 1),
			Close:  num.Double(price),
			Volume: num.Double(10),
		})
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func TestBuildIndicatorsCSVStructure(t *testing.T) {
	series := loadBitstampSeries(t)
	content, err := indicators.BuildIndicatorsCSV(series)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(content, indicators.IndicatorsCSVHeader) {
		t.Fatalf("内容未以固定标题开头：%q", content[:min(len(content), len(indicators.IndicatorsCSVHeader))])
	}
	if !strings.HasSuffix(content, "\n") || strings.Contains(content, "\r") {
		t.Error("CSV 应以 LF 换行并保留末尾换行")
	}
	header := strings.Split(strings.TrimSuffix(indicators.IndicatorsCSVHeader, "\n"), ",")
	rows := parseCSVRows(t, content)
	if len(rows) != series.Len()+1 {
		t.Fatalf("CSV 行数为 %d，应为行情长度 %d 加标题行", len(rows), series.Len())
	}
	if !reflect.DeepEqual(rows[0], header) {
		t.Errorf("标题行为 %v，应为 %v", rows[0], header)
	}
	var previous time.Time
	for index, row := range rows[1:] {
		if len(row) != len(header) {
			t.Fatalf("第 %d 行列数为 %d，应为 %d", index+1, len(row), len(header))
		}
		bar := series.Bar(index)
		if row[0] != bar.End.UTC().Format(time.RFC3339Nano) {
			t.Errorf("第 %d 行时间为 %s，K 线结束时间为 %s",
				index+1, row[0], bar.End.UTC().Format(time.RFC3339Nano))
		}
		parsedTime, err := time.Parse(time.RFC3339Nano, row[0])
		if err != nil {
			t.Errorf("第 %d 行时间格式无效：%v", index+1, err)
		} else if index > 0 && !parsedTime.After(previous) {
			t.Errorf("第 %d 行时间 %s 未晚于上一行 %s", index+1, row[0], previous)
			previous = parsedTime
		} else {
			previous = parsedTime
		}
		if row[1] != bar.Close.String() {
			t.Errorf("第 %d 行收盘价为 %s，K 线收盘价为 %s",
				index+1, row[1], bar.Close.String())
		}
		nanCount := 0
		for column := 1; column < len(row); column++ {
			value, err := num.Parse(row[column])
			if err != nil {
				t.Errorf("第 %d 行第 %d 列 %q 无法解析：%v", index+1, column, row[column], err)
				continue
			}
			if value.IsNaN() {
				nanCount++
			}
		}
		if index == 0 && nanCount == 0 {
			t.Error("首根 K 线的指标应包含预热期 NaN")
		}
		if index == len(rows)-2 && nanCount != 0 {
			t.Errorf("最后一根 K 线不应再有 NaN，实际有 %d 个", nanCount)
		}
	}
}

func TestBuildIndicatorsCSVDeterminismAndWarmup(t *testing.T) {
	series := syntheticSeries(t, 140)
	first, err := indicators.BuildIndicatorsCSV(series)
	if err != nil {
		t.Fatal(err)
	}
	second, err := indicators.BuildIndicatorsCSV(series)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Error("相同输入重复生成的指标 CSV 不一致")
	}
	rows := parseCSVRows(t, first)
	header := strings.Split(strings.TrimSuffix(indicators.IndicatorsCSVHeader, "\n"), ",")
	if len(rows) != series.Len()+1 {
		t.Fatalf("CSV 行数为 %d，应为 %d", len(rows), series.Len()+1)
	}
	firstRow := rows[1]
	lastRow := rows[len(rows)-1]
	if len(firstRow) != len(header) || len(lastRow) != len(header) {
		t.Fatalf("数据行列数不统一：首行 %d、末行 %d、标题 %d",
			len(firstRow), len(lastRow), len(header))
	}
	firstNaN := 0
	for column := 1; column < len(firstRow); column++ {
		value, err := num.Parse(firstRow[column])
		if err != nil {
			t.Fatalf("首行第 %d 列无法解析：%v", column, err)
		}
		if value.IsNaN() {
			firstNaN++
		}
	}
	if firstNaN == 0 {
		t.Error("短序列首行应包含指标预热期 NaN")
	}
	for column := 1; column < len(lastRow); column++ {
		value, err := num.Parse(lastRow[column])
		if err != nil {
			t.Fatalf("末行第 %d 列无法解析：%v", column, err)
		}
		if value.IsNaN() {
			t.Errorf("经过完整预热后末行第 %d 列仍为 NaN", column)
		}
	}
}

func TestWriteIndicatorsCSVBehavior(t *testing.T) {
	series := syntheticSeries(t, 140)
	content, err := indicators.BuildIndicatorsCSV(series)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "nested", "indicators.csv")
	if err := indicators.WriteIndicatorsCSV(series, path); err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(written) != content {
		t.Error("写入的指标 CSV 与渲染文本不一致")
	}
	if !reflect.DeepEqual(parseCSVRows(t, string(written)), parseCSVRows(t, content)) {
		t.Error("从文件读回的 CSV 与内存解析结果不一致")
	}

	rewrittenPath := filepath.Join(t.TempDir(), "rewrite.csv")
	if err := indicators.WriteIndicatorsCSV(series, rewrittenPath); err != nil {
		t.Fatal(err)
	}
	rewritten, err := os.ReadFile(rewrittenPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(rewritten) != content {
		t.Error("相同行情重复写入的文件内容不一致")
	}

	if _, err := indicators.BuildIndicatorsCSV(nil); err == nil {
		t.Error("nil 行情应被拒绝")
	}
	empty, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := indicators.BuildIndicatorsCSV(empty); err == nil {
		t.Error("空行情应被拒绝")
	}
	if err := indicators.WriteIndicatorsCSV(series, "   "); err == nil {
		t.Error("空白输出路径应被拒绝")
	}
	missingPath := filepath.Join(t.TempDir(), "missing", "out.csv")
	if err := indicators.WriteIndicatorsCSV(nil, missingPath); err == nil {
		t.Error("nil 行情写入应被拒绝")
	}
	if _, err := os.Stat(missingPath); !os.IsNotExist(err) {
		t.Errorf("失败写入不应创建文件，stat 错误为 %v", err)
	}
	if err := indicators.WriteIndicatorsCSV(empty, missingPath); err == nil {
		t.Error("空行情写入应被拒绝")
	}
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := indicators.WriteIndicatorsCSV(series, filepath.Join(blocker, "out.csv")); err == nil {
		t.Error("父路径为普通文件时应当返回错误")
	}
}
