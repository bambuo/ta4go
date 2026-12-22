package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func aggregatorNum(t *testing.T, kind string, value float64) num.Num {
	t.Helper()
	if kind == "double" {
		return num.Double(value)
	}
	precision := int32(16)
	if kind == "precision34" {
		precision = 34
	}
	text := num.Double(value).String()
	result, err := num.ParsePrecision(text, precision)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func aggregatorRow(t *testing.T, kind string, index int, end time.Time, period time.Duration, open, high, low, closePrice, volume float64, trades int64) ta.Bar {
	t.Helper()
	return ta.Bar{
		Period: period, End: end, Open: aggregatorNum(t, kind, open), High: aggregatorNum(t, kind, high),
		Low: aggregatorNum(t, kind, low), Close: aggregatorNum(t, kind, closePrice),
		Volume: aggregatorNum(t, kind, volume), Amount: aggregatorNum(t, kind, closePrice*volume), Trades: trades,
	}
}

func aggregatorFromRows(t *testing.T, kind string, rows [][]float64, offsets []int) []ta.Bar {
	t.Helper()
	base := time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)
	bars := make([]ta.Bar, len(rows))
	for i, row := range rows {
		end := base.Add(time.Duration(offsets[i]-1) * time.Minute)
		bars[i] = aggregatorRow(t, kind, i, end, time.Minute, row[0], row[1], row[2], row[3], row[4], int64(math.Max(1, math.Round(row[4]/5))))
	}
	return bars
}

func aggregatorTrendingBars(t *testing.T, kind string) []ta.Bar {
	return aggregatorFromRows(t, kind, [][]float64{{100, 102, 99, 101, 30}, {101, 104, 100, 103, 25}, {103, 106, 102, 105, 28}, {105, 108, 104, 107, 22}, {107, 110, 106, 109, 26}, {109, 112, 108, 111, 24}}, []int{1, 2, 3, 4, 5, 6})
}

func aggregatorVolatileBars(t *testing.T, kind string) []ta.Bar {
	return aggregatorFromRows(t, kind, [][]float64{{100, 108, 94, 96, 40}, {96, 112, 95, 110, 45}, {110, 111, 90, 92, 35}, {92, 118, 91, 115, 50}, {115, 116, 88, 90, 55}, {90, 120, 89, 118, 60}}, []int{1, 2, 3, 4, 5, 6})
}

func aggregatorFlatBars(t *testing.T, kind string) []ta.Bar {
	rows := make([][]float64, 6)
	for i := range rows {
		rows[i] = []float64{100, 101, 99, 100, 20}
	}
	return aggregatorFromRows(t, kind, rows, []int{1, 2, 3, 4, 5, 6})
}

func aggregatorCloseBars(t *testing.T, kind string, closes ...float64) []ta.Bar {
	t.Helper()
	base := time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)
	bars := make([]ta.Bar, len(closes))
	for i, closePrice := range closes {
		open := closePrice
		if i > 0 {
			open = closes[i-1]
		}
		high, low := math.Max(open, closePrice), math.Min(open, closePrice)
		bars[i] = aggregatorRow(t, kind, i, base.Add(time.Duration(i)*time.Minute), time.Minute, open, high, low, closePrice, 10, 2)
	}
	return bars
}

func aggregatorHeikinBars(t *testing.T, kind string) []ta.Bar {
	t.Helper()
	start := time.Date(2024, 1, 1, 1, 0, 0, 0, time.UTC)
	first := aggregatorRow(t, kind, 0, start, time.Hour, 100, 105, 95, 100, 10, 1)
	first.Amount = aggregatorNum(t, kind, 50)
	second := aggregatorRow(t, kind, 1, start.Add(time.Hour), time.Hour, 100, 110, 98, 105, 20, 2)
	second.Amount = aggregatorNum(t, kind, 100)
	return []ta.Bar{first, second}
}

func aggregatorGapBars(t *testing.T, kind string) []ta.Bar {
	t.Helper()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return []ta.Bar{
		aggregatorRow(t, kind, 0, base.Add(time.Minute), time.Minute, 1, 2, 1, 2, 1, 1),
		aggregatorRow(t, kind, 1, base.Add(2*time.Minute), time.Minute, 1, 3, 1, 3, 1, 1),
		aggregatorRow(t, kind, 2, base.Add(60*time.Minute), time.Minute, 1, 1, 1, 1, 1, 1),
	}
}

func aggregatorSubsecondBars(t *testing.T, kind string) []ta.Bar {
	t.Helper()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	bars := make([]ta.Bar, 8)
	for i := range bars {
		bars[i] = aggregatorRow(t, kind, i, start.Add(time.Duration(i+1)*250*time.Millisecond), 250*time.Millisecond, 1, 3, 0, 2, 1, 1)
		bars[i].Amount = aggregatorNum(t, kind, 1)
	}
	return bars
}

func aggregatorCaseInput(t *testing.T, caseID string) (string, string, []ta.Bar, error) {
	t.Helper()
	dash := -1
	for i := range caseID {
		if caseID[i] == '-' {
			dash = i
			break
		}
	}
	if dash < 0 {
		t.Fatalf("聚合器用例名称无效：%s", caseID)
	}
	kind, suffix := caseID[:dash], caseID[dash+1:]
	switch suffix {
	case "duration-trending-2-final", "duration-trending-2-pending":
		aggregator, _ := ta.NewDurationBarAggregatorWithFinal(2*time.Minute, suffix[len(suffix)-5:] == "final")
		bars, err := aggregator.Aggregate(aggregatorTrendingBars(t, kind))
		return kind, suffix, bars, err
	case "duration-trending-4-final", "duration-trending-4-pending":
		aggregator, _ := ta.NewDurationBarAggregatorWithFinal(4*time.Minute, suffix[len(suffix)-5:] == "final")
		bars, err := aggregator.Aggregate(aggregatorTrendingBars(t, kind))
		return kind, suffix, bars, err
	case "duration-gaps-2-pending", "duration-gaps-4-pending":
		minutes := 2
		if suffix == "duration-gaps-4-pending" {
			minutes = 4
		}
		aggregator, _ := ta.NewDurationBarAggregatorWithFinal(time.Duration(minutes)*time.Minute, false)
		bars, err := aggregator.Aggregate(aggregatorGapBars(t, kind))
		return kind, suffix, bars, err
	case "duration-subsecond-1s":
		aggregator, _ := ta.NewDurationBarAggregator(time.Second)
		bars, err := aggregator.Aggregate(aggregatorSubsecondBars(t, kind))
		return kind, suffix, bars, err
	case "heikin":
		bars, err := ta.NewHeikinAshiBarAggregator().Aggregate(aggregatorHeikinBars(t, kind))
		return kind, suffix, bars, err
	case "range-trending-6":
		aggregator, _ := ta.NewRangeBarAggregator(aggregatorNum(t, kind, 6))
		bars, err := aggregator.Aggregate(aggregatorTrendingBars(t, kind))
		return kind, suffix, bars, err
	case "range-volatile-10":
		aggregator, _ := ta.NewRangeBarAggregator(aggregatorNum(t, kind, 10))
		bars, err := aggregator.Aggregate(aggregatorVolatileBars(t, kind))
		return kind, suffix, bars, err
	case "range-flat-4-final", "range-flat-4-pending":
		aggregator, _ := ta.NewRangeBarAggregatorWithFinal(aggregatorNum(t, kind, 4), suffix[len(suffix)-5:] == "final")
		bars, err := aggregator.Aggregate(aggregatorFlatBars(t, kind))
		return kind, suffix, bars, err
	case "volume-trending-100-final":
		aggregator, _ := ta.NewVolumeBarAggregator(aggregatorNum(t, kind, 100))
		bars, err := aggregator.Aggregate(aggregatorTrendingBars(t, kind))
		return kind, suffix, bars, err
	case "volume-trending-40-final":
		aggregator, _ := ta.NewVolumeBarAggregator(aggregatorNum(t, kind, 40))
		bars, err := aggregator.Aggregate(aggregatorTrendingBars(t, kind))
		return kind, suffix, bars, err
	case "volume-volatile-100-final":
		aggregator, _ := ta.NewVolumeBarAggregator(aggregatorNum(t, kind, 100))
		bars, err := aggregator.Aggregate(aggregatorVolatileBars(t, kind))
		return kind, suffix, bars, err
	case "volume-flat-200-final", "volume-flat-200-pending":
		aggregator, _ := ta.NewVolumeBarAggregatorWithFinal(aggregatorNum(t, kind, 200), suffix[len(suffix)-5:] == "final")
		bars, err := aggregator.Aggregate(aggregatorFlatBars(t, kind))
		return kind, suffix, bars, err
	case "renko-trending":
		aggregator, _ := ta.NewRenkoBarAggregatorWithReversal(aggregatorNum(t, kind, 2), 2)
		bars, err := aggregator.Aggregate(aggregatorCloseBars(t, kind, 100, 101, 103, 105, 107, 109))
		return kind, suffix, bars, err
	case "renko-downtrend":
		aggregator, _ := ta.NewRenkoBarAggregatorWithReversal(aggregatorNum(t, kind, 2), 2)
		bars, err := aggregator.Aggregate(aggregatorCloseBars(t, kind, 100, 99, 97, 95, 93))
		return kind, suffix, bars, err
	case "renko-volatile":
		aggregator, _ := ta.NewRenkoBarAggregatorWithReversal(aggregatorNum(t, kind, 2), 2)
		bars, err := aggregator.Aggregate(aggregatorCloseBars(t, kind, 100, 104, 99, 95, 101, 107))
		return kind, suffix, bars, err
	case "renko-reversal3":
		aggregator, _ := ta.NewRenkoBarAggregatorWithReversal(aggregatorNum(t, kind, 2), 3)
		bars, err := aggregator.Aggregate(aggregatorCloseBars(t, kind, 100, 104, 99))
		return kind, suffix, bars, err
	case "renko-multi":
		aggregator, _ := ta.NewRenkoBarAggregatorWithReversal(aggregatorNum(t, kind, 2), 2)
		bars, err := aggregator.Aggregate(aggregatorCloseBars(t, kind, 100, 106))
		return kind, suffix, bars, err
	case "renko-flat":
		aggregator, _ := ta.NewRenkoBarAggregatorWithReversal(aggregatorNum(t, kind, 2), 2)
		bars, err := aggregator.Aggregate(aggregatorCloseBars(t, kind, 100, 100.5, 99.5, 100, 100.2))
		return kind, suffix, bars, err
	default:
		t.Fatalf("未知聚合器用例：%s", caseID)
		return "", "", nil, nil
	}
}

func TestBarAggregatorsProperties(t *testing.T) {
	suffixes := []string{
		"duration-trending-2-final", "duration-trending-2-pending", "duration-trending-4-final", "duration-trending-4-pending",
		"duration-gaps-2-pending", "duration-gaps-4-pending", "duration-subsecond-1s", "heikin",
		"range-trending-6", "range-volatile-10", "range-flat-4-final", "range-flat-4-pending",
		"volume-trending-100-final", "volume-trending-40-final", "volume-volatile-100-final",
		"volume-flat-200-final", "volume-flat-200-pending",
		"renko-trending", "renko-downtrend", "renko-volatile", "renko-reversal3", "renko-multi", "renko-flat",
	}
	sameBar := func(left, right ta.Bar) bool {
		return left.Period == right.Period && left.End.Equal(right.End) &&
			left.Open.Equal(right.Open) && left.High.Equal(right.High) && left.Low.Equal(right.Low) &&
			left.Close.Equal(right.Close) && left.Volume.Equal(right.Volume) && left.Amount.Equal(right.Amount) &&
			left.Trades == right.Trades
	}
	for _, kind := range []string{"decimal", "double", "precision34"} {
		for _, suffix := range suffixes {
			caseID := kind + "-" + suffix
			_, _, bars, err := aggregatorCaseInput(t, caseID)
			if err != nil {
				t.Fatalf("%s 聚合失败：%v", caseID, err)
			}
			for i, bar := range bars {
				if bar.Period <= 0 || bar.End.IsZero() {
					t.Fatalf("%s 第 %d 根的周期或结束时间无效", caseID, i)
				}
				if i > 0 && !bar.End.After(bars[i-1].End) {
					t.Fatalf("%s 第 %d 根的结束时间未递增", caseID, i)
				}
				for name, value := range map[string]num.Num{
					"开": bar.Open, "高": bar.High, "低": bar.Low, "收": bar.Close, "量": bar.Volume, "额": bar.Amount,
				} {
					if value.IsNaN() || math.IsInf(value.Float64(), 0) {
						t.Fatalf("%s 第 %d 根的%s为非有限值", caseID, i, name)
					}
				}
				if bar.High.Less(bar.Open) || bar.High.Less(bar.Close) || bar.Open.Less(bar.Low) || bar.Close.Less(bar.Low) {
					t.Fatalf("%s 第 %d 根的最高最低未包住开收：%+v", caseID, i, bar)
				}
				if bar.Volume.Float64() < 0 || bar.Amount.Float64() < 0 || bar.Trades < 0 {
					t.Fatalf("%s 第 %d 根的成交量金额或笔数为负", caseID, i)
				}
			}
			// 复现性。
			_, _, again, err := aggregatorCaseInput(t, caseID)
			if err != nil || len(again) != len(bars) {
				t.Fatalf("%s 的聚合不可复现", caseID)
			}
			for i := range bars {
				if !sameBar(bars[i], again[i]) {
					t.Fatalf("%s 第 %d 根聚合结果不可复现", caseID, i)
				}
			}
		}
	}
}

func TestBarAggregatorsValidationAndEmpty(t *testing.T) {
	good := parse(t, "2.0")
	for _, bad := range []num.Num{num.Int(0), num.Int(-1), num.NaN(), num.ExtendedDouble(math.Inf(1))} {
		if _, err := ta.NewVolumeBarAggregator(bad); err == nil {
			t.Fatalf("非法成交量阈值 %s 应被拒绝", bad.String())
		}
		if _, err := ta.NewRangeBarAggregator(bad); err == nil {
			t.Fatalf("非法区间阈值 %s 应被拒绝", bad.String())
		}
		if _, err := ta.NewRenkoBarAggregator(bad); err == nil {
			t.Fatalf("非法 Renko 箱体 %s 应被拒绝", bad.String())
		}
	}
	if _, err := ta.NewRenkoBarAggregatorWithReversal(good, 0); err == nil {
		t.Fatal("零反转砖数应被拒绝")
	}
	if _, err := ta.NewDurationBarAggregator(0); err == nil {
		t.Fatal("零目标周期应被拒绝")
	}
	if _, err := ta.NewDurationBarAggregator(-time.Second); err == nil {
		t.Fatal("负目标周期应被拒绝")
	}
	if _, err := ta.NewHeikinAshiBarAggregator().Aggregate(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := ta.NewRangeBarAggregator(good); err != nil {
		t.Fatal(err)
	}
	empty := []ta.Bar{}
	for _, aggregate := range []func() ([]ta.Bar, error){
		func() ([]ta.Bar, error) { a, _ := ta.NewDurationBarAggregator(time.Minute); return a.Aggregate(empty) },
		func() ([]ta.Bar, error) { a, _ := ta.NewVolumeBarAggregator(good); return a.Aggregate(empty) },
		func() ([]ta.Bar, error) { a, _ := ta.NewRangeBarAggregator(good); return a.Aggregate(empty) },
		func() ([]ta.Bar, error) { a, _ := ta.NewRenkoBarAggregator(good); return a.Aggregate(empty) },
	} {
		bars, err := aggregate()
		if err != nil || len(bars) != 0 {
			t.Fatal("空源应返回空聚合结果")
		}
	}

	kind := "decimal"
	// 未完成范围、成交量与 Renko 在默认模式下应省略。
	if a, _ := ta.NewRangeBarAggregator(aggregatorNum(t, kind, 4)); true {
		bars, _ := a.Aggregate(aggregatorFlatBars(t, kind))
		if len(bars) != 0 {
			t.Fatal("默认区间聚合应丢弃未完成 K 线")
		}
	}
	if a, _ := ta.NewRangeBarAggregatorWithFinal(aggregatorNum(t, kind, 4), false); true {
		bars, _ := a.Aggregate(aggregatorFlatBars(t, kind))
		if len(bars) != 1 || bars[0].Period != 6*time.Minute {
			t.Fatal("未完成区间 K 线不合预期")
		}
	}
	if a, _ := ta.NewVolumeBarAggregator(aggregatorNum(t, kind, 200)); true {
		bars, _ := a.Aggregate(aggregatorFlatBars(t, kind))
		if len(bars) != 0 {
			t.Fatal("默认成交量聚合应丢弃未完成 K 线")
		}
	}
	if a, _ := ta.NewVolumeBarAggregatorWithFinal(aggregatorNum(t, kind, 200), false); true {
		bars, _ := a.Aggregate(aggregatorFlatBars(t, kind))
		if len(bars) != 1 || bars[0].Volume.String() != "120.0" {
			t.Fatal("未完成成交量 K 线不合预期")
		}
	}
	if a, _ := ta.NewRenkoBarAggregator(aggregatorNum(t, kind, 2)); true {
		bars, _ := a.Aggregate(aggregatorCloseBars(t, kind, 100, 100.5, 99.5, 100, 100.2))
		if len(bars) != 0 {
			t.Fatal("平稳行情不应生成 Renko 砖")
		}
	}

	// 子秒周期与不可整除目标周期。
	millis1500 := aggregatorCloseBars(t, kind, 1)
	millis1500[0] = aggregatorRow(t, kind, 0, time.Date(2026, 1, 1, 0, 0, 1, 500000000, time.UTC), 1500*time.Millisecond, 10, 12, 9, 10, 1, 1)
	if a, _ := ta.NewDurationBarAggregator(2 * time.Second); true {
		if _, err := a.Aggregate(millis1500); err == nil {
			t.Fatal("非整数倍源周期应被拒绝")
		}
	}
	threeHundred := aggregatorSubsecondBars(t, kind)
	for i := range threeHundred {
		threeHundred[i].Period = 300 * time.Millisecond
		threeHundred[i].End = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i+1) * 300 * time.Millisecond)
	}
	if a, _ := ta.NewDurationBarAggregator(time.Second); true {
		if _, err := a.Aggregate(threeHundred[:4]); err == nil {
			t.Fatal("不可整除子秒周期应被拒绝")
		}
	}

	uneven := aggregatorTrendingBars(t, kind)
	uneven[2].End = uneven[2].End.Add(2 * time.Minute)
	for _, aggregate := range []func() ([]ta.Bar, error){
		func() ([]ta.Bar, error) { a, _ := ta.NewVolumeBarAggregator(good); return a.Aggregate(uneven) },
		func() ([]ta.Bar, error) { a, _ := ta.NewRangeBarAggregator(good); return a.Aggregate(uneven) },
		func() ([]ta.Bar, error) { a, _ := ta.NewRenkoBarAggregator(good); return a.Aggregate(uneven) },
	} {
		if _, err := aggregate(); err == nil {
			t.Fatal("非均匀间隔应被拒绝")
		}
	}
	inconsistent := aggregatorTrendingBars(t, kind)
	inconsistent[1].Period = 2 * time.Minute
	for _, aggregate := range []func() ([]ta.Bar, error){
		func() ([]ta.Bar, error) { a, _ := ta.NewVolumeBarAggregator(good); return a.Aggregate(inconsistent) },
		func() ([]ta.Bar, error) { a, _ := ta.NewRangeBarAggregator(good); return a.Aggregate(inconsistent) },
		func() ([]ta.Bar, error) { a, _ := ta.NewRenkoBarAggregator(good); return a.Aggregate(inconsistent) },
	} {
		if _, err := aggregate(); err == nil {
			t.Fatal("不一致源周期应被拒绝")
		}
	}
	zeroEnd := aggregatorTrendingBars(t, kind)
	zeroEnd[1].End = time.Time{}
	if a, _ := ta.NewRangeBarAggregator(good); true {
		if _, err := a.Aggregate(zeroEnd); err == nil {
			t.Fatal("空结束时间应被拒绝")
		}
	}
	zeroPeriod := aggregatorTrendingBars(t, kind)
	zeroPeriod[1].Period = 0
	if a, _ := ta.NewVolumeBarAggregator(good); true {
		if _, err := a.Aggregate(zeroPeriod); err == nil {
			t.Fatal("零周期应被拒绝")
		}
	}
	missingClose := aggregatorCloseBars(t, kind, 100, 101)
	missingClose[1].Close = num.NaN()
	if a, _ := ta.NewRenkoBarAggregator(good); true {
		if _, err := a.Aggregate(missingClose); err == nil {
			t.Fatal("缺失 Renko 收盘价应被拒绝")
		}
	}
	series, _ := ta.NewSeries(aggregatorTrendingBars(t, kind))
	aggregator, _ := ta.NewDurationBarAggregator(2 * time.Minute)
	aggregated, err := ta.AggregateBarSeries(series, aggregator)
	if err != nil || aggregated.Len() != 3 {
		t.Fatalf("行情聚合结果不符：%v/%d", err, aggregated.Len())
	}
	if _, err := ta.AggregateBarSeries(nil, aggregator); err == nil {
		t.Fatal("空行情聚合应报错")
	}
	if _, err := ta.AggregateBarSeries(series, nil); err == nil {
		t.Fatal("空聚合器应报错")
	}
}
