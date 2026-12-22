package ta_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 行情工具按可推理的小场景验证：缺失 K 线检测、NaN K 线过滤与数值域转换。
func utilsTestSeries(t *testing.T) *ta.Series {
	t.Helper()
	ends := []int64{60, 120, 300, 360, 420}
	bars := make([]ta.Bar, len(ends))
	for i, end := range ends {
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(end, 0).UTC(),
			Open: parse(t, strconv.Itoa(10+i)), High: parse(t, strconv.Itoa(12+i)),
			Low: parse(t, strconv.Itoa(8+i)), Close: parse(t, strconv.Itoa(11+i)),
			Volume: parse(t, strconv.Itoa(100+i)), Amount: parse(t, strconv.Itoa((10+i)*(100+i)))}
	}
	series, _ := ta.NewSeries(bars)
	return series
}

func TestFindMissingBars(t *testing.T) {
	series := utilsTestSeries(t)
	missing := ta.FindMissingBars(series, false)
	// 间隔序列 60、120、300、360、420 按一分钟周期缺失 180 与 240 两根。
	if len(missing) != 2 {
		t.Fatalf("缺失 K 线数为 %d，应为 2", len(missing))
	}
	expected := []time.Time{time.Unix(180, 0).UTC(), time.Unix(240, 0).UTC()}
	for i, value := range missing {
		if !value.Equal(expected[i]) {
			t.Errorf("缺失 K 线 %d 为 %s，应为 %s", i, value.Format(time.RFC3339), expected[i].Format(time.RFC3339))
		}
	}
}

func TestFindMissingBarsWithNaN(t *testing.T) {
	nanBar := ta.Bar{Period: time.Minute, End: time.Unix(60, 0).UTC(),
		Open: parse(t, "1"), High: num.NaN(), Low: parse(t, "1"), Close: parse(t, "1"), Volume: parse(t, "1")}
	nanSeries, _ := ta.NewSeries([]ta.Bar{nanBar})
	// 无论是否只查 NaN，含 NaN 字段的 K 线都会被报告为缺失。
	for _, onlyNaN := range []bool{true, false} {
		if missing := ta.FindMissingBars(nanSeries, onlyNaN); len(missing) != 1 || !missing[0].Equal(time.Unix(60, 0).UTC()) {
			t.Fatalf("含 NaN 的单根 K 线（onlyNaN=%t）应报告缺失，实际 %d", onlyNaN, len(missing))
		}
	}
}

func TestConvertBarSeries(t *testing.T) {
	series := utilsTestSeries(t)
	converted, err := ta.ConvertBarSeries(series, num.Double(0))
	if err != nil {
		t.Fatalf("数值类型转换失败：%v", err)
	}
	if converted.Len() != series.Len() {
		t.Fatalf("转换后长度为 %d，应为 %d", converted.Len(), series.Len())
	}
	for i := range converted.Len() {
		if !converted.Bar(i).Close.IsDouble() {
			t.Fatalf("第 %d 根的转换结果未使用双精度数值", i)
		}
		if converted.Bar(i).Close.Float64() != series.Bar(i).Close.Float64() {
			t.Fatalf("第 %d 根的转换值不一致", i)
		}
		if !converted.Bar(i).End.Equal(series.Bar(i).End) {
			t.Fatalf("第 %d 根的结束时间不应改变", i)
		}
	}
}
