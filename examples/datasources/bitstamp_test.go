package datasources_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go/examples/datasources"
)

func TestBitstampAggregatesRealTrades(t *testing.T) {
	path := resourceFile("Bitstamp-BTC-USD-PT5M-20131125_20131201.csv")
	series, err := datasources.LoadBitstampSeries(path)
	if err != nil || series == nil {
		t.Fatalf("加载 Bitstamp CSV 失败：%v", err)
	}
	requireSeriesStructure(t, "bitstamp", series, 5*time.Minute)

	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	trades, err := datasources.LoadBitstampTrades(file)
	if err != nil || len(trades) == 0 {
		t.Fatalf("读取 Bitstamp 逐笔成交失败：%v", err)
	}
	origin := trades[0].Time
	for i := range series.Len() {
		bar := series.Bar(i)
		if (bar.End.Sub(origin))%(5*time.Minute) != 0 {
			t.Fatalf("第 %d 根结束时间 %s 未对齐五分钟窗口", i, bar.End.Format(time.RFC3339))
		}
		if bar.Trades <= 0 {
			t.Fatalf("第 %d 根成交笔数应为正，实际 %d", i, bar.Trades)
		}
		volume := bar.Volume.Float64()
		amount := bar.Amount.Float64()
		if volume < 0 || amount < 0 {
			t.Fatalf("第 %d 根成交量/成交额为负：%g / %g", i, volume, amount)
		}
		if volume > 0 {
			average := amount / volume
			low, high := bar.Low.Float64(), bar.High.Float64()
			if (average < low && !closeEnough(average, low)) || (average > high && !closeEnough(average, high)) {
				t.Errorf("第 %d 根成交均价 %g 超出高低价范围 [%g, %g]", i, average, low, high)
			}
		} else if amount != 0 {
			t.Errorf("第 %d 根零成交量却产生成交额 %g", i, amount)
		}
	}

	reloaded, err := datasources.LoadBitstampSeries(path)
	if err != nil || reloaded == nil {
		t.Fatalf("重新加载 Bitstamp CSV 失败：%v", err)
	}
	requireSameSeries(t, "bitstamp 重复加载", reloaded, series)
}

func TestBitstampSingleWindowAggregation(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2024, 3, 1, 12, 0, 0, 0, time.UTC).Unix()
	rows := [][3]string{
		{fmt.Sprint(base), "100", "1"},
		{fmt.Sprint(base + 10), "110", "2"},
		{fmt.Sprint(base + 20), "90", "3"},
		{fmt.Sprint(base + 299), "105", "0.5"},
	}
	writeTrades := func(name string, reversed bool) string {
		var builder strings.Builder
		builder.WriteString("timestamp,price,amount\n")
		for i := range rows {
			row := rows[i]
			if reversed {
				row = rows[len(rows)-1-i]
			}
			fmt.Fprintf(&builder, "%s,%s,%s\n", row[0], row[1], row[2])
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(builder.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}

	forwardPath := writeTrades("forward.csv", false)
	forward, err := datasources.LoadBitstampSeries(forwardPath)
	if err != nil || forward == nil {
		t.Fatalf("加载单窗口逐笔 CSV 失败：%v", err)
	}
	requireSeriesStructure(t, "single-window", forward, 5*time.Minute)
	if forward.Len() != 1 {
		t.Fatalf("单窗口成交应聚合为一根 K 线，实际 %d", forward.Len())
	}
	bar := forward.Bar(0)
	wantEnd := time.Unix(base, 0).UTC().Add(5 * time.Minute)
	if !bar.End.Equal(wantEnd) {
		t.Errorf("结束时间为 %s，期望 %s", bar.End.Format(time.RFC3339), wantEnd.Format(time.RFC3339))
	}
	if bar.Trades != int64(len(rows)) {
		t.Errorf("成交笔数为 %d，期望 %d", bar.Trades, len(rows))
	}
	requireNumEqual(t, "开盘价", bar.Open, "100")
	requireNumEqual(t, "最高价", bar.High, "110")
	requireNumEqual(t, "最低价", bar.Low, "90")
	requireNumEqual(t, "收盘价", bar.Close, "105")
	requireNumEqual(t, "成交量", bar.Volume, "6.5")
	requireNumEqual(t, "成交额", bar.Amount, "642.5")

	reversedPath := writeTrades("reversed.csv", true)
	reversed, err := datasources.LoadBitstampSeries(reversedPath)
	if err != nil || reversed == nil {
		t.Fatalf("加载逆序逐笔 CSV 失败：%v", err)
	}
	requireSameSeries(t, "逆序输入规范化", reversed, forward)

	trades, err := datasources.LoadBitstampTrades(strings.NewReader("timestamp,price,amount\nbad,1,2\n" +
		fmt.Sprintf("%d,100,1\n%d,105,0.5\n", base, base+1)))
	if err != nil {
		t.Fatalf("解析逐笔成交失败：%v", err)
	}
	if len(trades) != 2 || !trades[0].Price.Equal(parseDecimal(t, "100")) || !trades[1].Volume.Equal(parseDecimal(t, "0.5")) {
		t.Fatalf("逐笔成交解析结果不符：%+v", trades)
	}
	if missing, err := datasources.LoadBitstampTrades(nil); err != nil || missing != nil {
		t.Fatalf("空输入流应返回空结果：%v %v", missing, err)
	}
}

func TestBitstampEmptyAndBoundaryInputs(t *testing.T) {
	if missing, err := datasources.LoadBitstampSeries("missing-bitstamp.csv"); err != nil || missing != nil {
		t.Fatalf("缺失文件应返回空结果：%v %v", missing, err)
	}
	dir := t.TempDir()
	headerOnly := filepath.Join(dir, "header-only.csv")
	if err := os.WriteFile(headerOnly, []byte("timestamp,price,amount\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if series, err := datasources.LoadBitstampSeries(headerOnly); err != nil || series != nil {
		t.Fatalf("仅表头 CSV 应返回空结果：%v %v", series, err)
	}
	badTime := filepath.Join(dir, "bad-time.csv")
	if err := os.WriteFile(badTime, []byte("timestamp,price,amount\nnot-a-time,100,1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if series, err := datasources.LoadBitstampSeries(badTime); err != nil || series != nil {
		t.Fatalf("无效时间戳 CSV 应返回空结果：%v %v", series, err)
	}
}
