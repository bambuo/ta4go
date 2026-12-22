package barseries_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/barseries"
	"github.com/biuware/ta4go/num"
)

type barSeriesBuilder struct {
	name   string
	build  func(time.Time) (*ta.Series, error)
	double bool
}

var barSeriesBuilders = []barSeriesBuilder{
	{"BuildAndAddData", barseries.BuildAndAddData, false},
	{"BuildWithDouble", barseries.BuildWithDouble, true},
	{"BuildWithDecimal", barseries.BuildWithDecimal, false},
	{"BuildManually", barseries.BuildManually, false},
	{"BuildManuallyDoubleNum", barseries.BuildManuallyDoubleNum, true},
	{"BuildManuallyAndAddBarManually", barseries.BuildManuallyAndAddBarManually, true},
}

func sameNum(left, right num.Num) bool {
	return left.IsDouble() == right.IsDouble() && left.String() == right.String()
}

func sameBar(left, right ta.Bar) bool {
	return left.End.Equal(right.End) &&
		left.Period == right.Period &&
		sameNum(left.Open, right.Open) &&
		sameNum(left.High, right.High) &&
		sameNum(left.Low, right.Low) &&
		sameNum(left.Close, right.Close) &&
		sameNum(left.Volume, right.Volume)
}

func sameSeries(left, right *ta.Series) bool {
	if left.Len() != right.Len() {
		return false
	}
	for index := range left.Len() {
		if !sameBar(left.Bar(index), right.Bar(index)) {
			return false
		}
	}
	return true
}

func TestBuildAllProducesWellFormedDailySeries(t *testing.T) {
	end := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	series, err := barseries.BuildAll(end)
	if err != nil {
		t.Fatal(err)
	}
	if len(series) != len(barSeriesBuilders) {
		t.Fatalf("构建了 %d 个序列，期望 %d 个", len(series), len(barSeriesBuilders))
	}
	for position, s := range series {
		builder := barSeriesBuilders[position]
		if s.Len() == 0 {
			t.Fatalf("%s 返回了空序列", builder.name)
		}
		for index := range s.Len() {
			bar := s.Bar(index)
			if bar.Period != 24*time.Hour {
				t.Errorf("%s 第 %d 根周期为 %s", builder.name, index, bar.Period)
			}
			wantEnd := end.Add(time.Duration(index) * 24 * time.Hour)
			if !bar.End.Equal(wantEnd) {
				t.Errorf("%s 第 %d 根结束时间为 %s，期望 %s", builder.name, index, bar.End, wantEnd)
			}
			if index > 0 && !bar.End.After(s.Bar(index-1).End) {
				t.Errorf("%s 第 %d 根结束时间未严格递增", builder.name, index)
			}
			values := []num.Num{bar.Open, bar.High, bar.Low, bar.Close, bar.Volume}
			for _, value := range values {
				if value.IsNaN() || value.Float64() <= 0 {
					t.Errorf("%s 第 %d 根包含非正或 NaN 数值：%s", builder.name, index, value)
				}
				if value.IsDouble() != builder.double {
					t.Errorf("%s 第 %d 根数值类型不符合预期（IsDouble=%v）", builder.name, index, value.IsDouble())
				}
			}
			if bar.High.Less(bar.Open) || bar.High.Less(bar.Close) {
				t.Errorf("%s 第 %d 根最高价低于开盘价或收盘价", builder.name, index)
			}
			if bar.Low.Float64() > bar.Open.Float64() || bar.Low.Float64() > bar.Close.Float64() {
				t.Errorf("%s 第 %d 根最低价高于开盘价或收盘价", builder.name, index)
			}
			if bar.Low.Float64() > bar.High.Float64() {
				t.Errorf("%s 第 %d 根最低价高于最高价", builder.name, index)
			}
		}
		kind := "DecimalNum"
		if builder.double {
			kind = "DoubleNum"
		}
		wantDescription := "mySeries:" + kind + ":" + strconv.Itoa(s.Len())
		if description := barseries.DescribeSeries(s); description != wantDescription {
			t.Errorf("%s 描述为 %q，期望 %q", builder.name, description, wantDescription)
		}
	}
}

func TestBuildersAreDeterministicAndEquivalentByFactory(t *testing.T) {
	end := time.Date(2025, 6, 15, 8, 30, 0, 0, time.UTC)
	combined, err := barseries.BuildAll(end)
	if err != nil {
		t.Fatal(err)
	}
	for position, builder := range barSeriesBuilders {
		first, err := builder.build(end)
		if err != nil {
			t.Fatalf("%s 首次构建失败：%v", builder.name, err)
		}
		second, err := builder.build(end)
		if err != nil {
			t.Fatalf("%s 再次构建失败：%v", builder.name, err)
		}
		if !sameSeries(first, second) {
			t.Errorf("%s 重复构建结果不一致", builder.name)
		}
		if !sameSeries(first, combined[position]) {
			t.Errorf("%s 结果与 BuildAll 第 %d 项不一致", builder.name, position)
		}
		for index := range first.Len() {
			bar := first.Bar(index)
			if !barseriesSameEnd(bar, end, index) {
				t.Errorf("%s 第 %d 根结束时间偏移不符", builder.name, index)
			}
		}
	}
	decimalReference := combined[0]
	doubleReference := combined[1]
	for position, builder := range barSeriesBuilders {
		reference := doubleReference
		if !builder.double {
			reference = decimalReference
		}
		if !sameSeries(reference, combined[position]) {
			t.Errorf("%s 与同数值工厂的其他构建方式结果不一致", builder.name)
		}
	}
	// 数值工厂不同不应改变输入的行情语义。
	for index := range decimalReference.Len() {
		decimalBar := decimalReference.Bar(index)
		doubleBar := doubleReference.Bar(index)
		fields := [][2]num.Num{
			{decimalBar.Open, doubleBar.Open},
			{decimalBar.High, doubleBar.High},
			{decimalBar.Low, doubleBar.Low},
			{decimalBar.Close, doubleBar.Close},
			{decimalBar.Volume, doubleBar.Volume},
		}
		for fieldIndex, pair := range fields {
			if pair[0].Float64() != pair[1].Float64() {
				t.Errorf("第 %d 根字段 %d 的十进制与双精度值不等：%s vs %s",
					index, fieldIndex, pair[0], pair[1])
			}
		}
	}
}

func barseriesSameEnd(bar ta.Bar, end time.Time, index int) bool {
	return bar.End.Equal(end.Add(time.Duration(index) * 24 * time.Hour))
}

func TestBuildAllRejectsZeroEndTime(t *testing.T) {
	series, err := barseries.BuildAll(time.Time{})
	if err == nil {
		t.Fatal("零时间应被拒绝")
	}
	if series != nil {
		t.Fatalf("失败时应返回空序列集合，得到 %d 个", len(series))
	}
}

func TestDescribeSeriesHandlesMissingAndEmptySeries(t *testing.T) {
	if description := barseries.DescribeSeries(nil); description != "empty" {
		t.Errorf("nil 序列描述为 %q", description)
	}
	empty, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal(err)
	}
	if description := barseries.DescribeSeries(empty); description != "empty" {
		t.Errorf("空序列描述为 %q", description)
	}
}
