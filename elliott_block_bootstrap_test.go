package ta_test

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

var bootstrapVariedCloses = []string{"100.00", "102.35", "101.10", "105.80", "104.40", "107.25",
	"103.90", "108.60", "110.15", "109.20", "112.70", "111.05", "115.40", "114.10", "118.25",
	"116.90", "120.60", "119.15", "122.80", "121.45", "125.30", "123.80", "127.15", "126.40"}

var bootstrapHighPrecisionCloses = []string{"1000000000000000000000000000000.0000",
	"1000000000000000000000000000000.0001", "1000000000000000000000000000000.0002",
	"1000000000000000000000000000000.0000", "1000000000000000000000000000000.0003",
	"1000000000000000000000000000000.0001", "1000000000000000000000000000000.0004",
	"1000000000000000000000000000000.0002", "1000000000000000000000000000000.0005",
	"1000000000000000000000000000000.0003", "1000000000000000000000000000000.0006",
	"1000000000000000000000000000000.0004"}

var bootstrapFlatCloses = []string{"100.00", "100.00", "100.00", "100.00", "100.00", "100.00", "100.00",
	"100.00", "100.00", "100.00", "100.00", "100.00", "100.00", "100.00", "100.00", "100.00",
	"100.00", "100.00", "100.00", "100.00"}

func bootstrapSourceSpec(t *testing.T, caseID string) (bool, int32, []string, bool) {
	t.Helper()
	switch caseID {
	case "decimal-varied", "decimal-block-one":
		return false, 16, bootstrapVariedCloses, false
	case "double-varied":
		return true, 0, bootstrapVariedCloses, false
	case "decimal-flat":
		return false, 16, bootstrapFlatCloses, true
	case "decimal-high-precision":
		return false, 34, bootstrapHighPrecisionCloses, false
	default:
		t.Fatalf("未知自助法源用例：%s", caseID)
		return false, 0, nil, false
	}
}

func bootstrapParseValue(t *testing.T, doubleMode bool, precision int32, text string) num.Num {
	t.Helper()
	if doubleMode {
		value, err := strconv.ParseFloat(text, 64)
		if err != nil {
			t.Fatal(err)
		}
		return num.Double(value)
	}
	value, err := num.ParsePrecision(text, precision)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func bootstrapSource(t *testing.T, caseID string) *ta.Series {
	t.Helper()
	doubleMode, precision, closes, flatShape := bootstrapSourceSpec(t, caseID)
	parseValue := func(text string) num.Num { return bootstrapParseValue(t, doubleMode, precision, text) }
	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	bars := make([]ta.Bar, len(closes))
	for i := range closes {
		open := parseValue("100.00")
		if i > 0 {
			open = parseValue(closes[i-1])
		}
		closePrice := parseValue(closes[i])
		highBase, lowBase := open, open
		if open.Less(closePrice) {
			highBase = closePrice
		} else if closePrice.Less(open) {
			lowBase = closePrice
		}
		high := highBase.Add(parseValue("1.50"))
		low := lowBase.Sub(parseValue("0.75"))
		if flatShape {
			high = high.Add(parseValue("0.10").Mul(parseValue(strconv.Itoa(i % 3))))
			low = low.Sub(parseValue("0.10").Mul(parseValue(strconv.Itoa(i % 2))))
		}
		bars[i] = ta.Bar{
			Period: 24 * time.Hour, End: start.AddDate(0, 0, i+1), Open: open, High: high, Low: low, Close: closePrice,
			Volume: parseValue(fmt.Sprintf("%d.0", 10+i)), Amount: parseValue(fmt.Sprintf("%d.00", 1000+i*10)), Trades: int64(i + 1),
		}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func TestElliottBlockBootstrapProperties(t *testing.T) {
	for _, caseID := range []string{"decimal-varied", "double-varied", "decimal-flat", "decimal-high-precision", "decimal-block-one"} {
		source := bootstrapSource(t, caseID)
		got, err := ta.ElliottBootstrapLogReturns(source)
		if err != nil {
			t.Fatalf("%s 对数收益失败：%v", caseID, err)
		}
		if len(got) != source.Len()-1 {
			t.Fatalf("%s 对数收益数量为 %d，应为 %d", caseID, len(got), source.Len()-1)
		}
		for i, value := range got {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				t.Fatalf("%s 第 %d 个对数收益为非有限值", caseID, i)
			}
		}
		again, err := ta.ElliottBootstrapLogReturns(source)
		if err != nil || len(again) != len(got) {
			t.Fatalf("%s 的对数收益不可复现", caseID)
		}
		for i := range got {
			if got[i] != again[i] {
				t.Fatalf("%s 第 %d 个对数收益不可复现", caseID, i)
			}
		}
	}
	// 平盘序列的对数收益应全为零。
	flat, _ := ta.ElliottBootstrapLogReturns(bootstrapSource(t, "decimal-flat"))
	for i, value := range flat {
		if value != 0 {
			t.Fatalf("平盘序列第 %d 个对数收益 %g 应为零", i, value)
		}
	}
}

func TestElliottBlockBootstrapMembersProperties(t *testing.T) {
	for _, caseID := range []string{"decimal-varied", "double-varied", "decimal-flat", "decimal-high-precision"} {
		source := bootstrapSource(t, caseID)
		const blockLength, memberCount, seed = 4, 3, int64(7)
		generated, err := ta.ElliottBootstrapGenerate(source, blockLength, memberCount, seed)
		if err != nil {
			t.Fatalf("%s 生成失败：%v", caseID, err)
		}
		if len(generated) != memberCount {
			t.Fatalf("%s 的成员数量为 %d，应为 %d", caseID, len(generated), memberCount)
		}
		for memberIndex, member := range generated {
			if member.Len() != source.Len() {
				t.Fatalf("%s 成员 %d 的 K 线数量为 %d，应为 %d", caseID, memberIndex, member.Len(), source.Len())
			}
			for i := range member.Len() {
				bar := member.Bar(i)
				if bar.Period != 24*time.Hour || bar.End.IsZero() {
					t.Fatalf("%s 成员 %d 第 %d 根的时间或周期无效", caseID, memberIndex, i)
				}
				if bar.High.Less(bar.Open) || bar.High.Less(bar.Close) || bar.Open.Less(bar.Low) || bar.Close.Less(bar.Low) {
					t.Fatalf("%s 成员 %d 第 %d 根的高低未包住开收", caseID, memberIndex, i)
				}
				if bar.Volume.Float64() < 0 || bar.Amount.Float64() < 0 || bar.Trades < 0 {
					t.Fatalf("%s 成员 %d 第 %d 根的量额为负", caseID, memberIndex, i)
				}
				for name, value := range map[string]num.Num{"开": bar.Open, "高": bar.High, "低": bar.Low, "收": bar.Close} {
					if value.IsNaN() || math.IsInf(value.Float64(), 0) {
						t.Fatalf("%s 成员 %d 第 %d 根的%s为非有限值", caseID, memberIndex, i, name)
					}
				}
			}
			direct, err := ta.ElliottBootstrapMember(source, blockLength, seed, memberIndex)
			if err != nil {
				t.Fatalf("%s 单成员生成失败：%v", caseID, err)
			}
			if direct.Len() != member.Len() || !direct.Bar(0).Close.Equal(member.Bar(0).Close) {
				t.Fatalf("%s 的单成员生成与批量生成不一致", caseID)
			}
		}
		seen := 0
		if err := ta.ElliottBootstrapForEachMember(source, blockLength, memberCount, seed, func(memberIndex int, member *ta.Series) error {
			seen++
			if memberIndex < 0 || memberIndex >= memberCount || member.Len() != source.Len() {
				t.Fatalf("%s 流式成员 %d 无效", caseID, memberIndex)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if seen != memberCount {
			t.Fatalf("%s 的流式成员数为 %d，应为 %d", caseID, seen, memberCount)
		}
		// 复现性。
		again, err := ta.ElliottBootstrapGenerate(source, blockLength, memberCount, seed)
		if err != nil || len(again) != memberCount {
			t.Fatalf("%s 的生成不可复现", caseID)
		}
		for memberIndex := range again {
			if !again[memberIndex].Bar(0).Close.Equal(generated[memberIndex].Bar(0).Close) ||
				!again[memberIndex].Bar(again[memberIndex].Len()-1).Close.Equal(generated[memberIndex].Bar(generated[memberIndex].Len()-1).Close) {
				t.Fatalf("%s 的成员 %d 不可复现", caseID, memberIndex)
			}
		}
	}
}

func TestElliottBlockBootstrapValidation(t *testing.T) {
	source := bootstrapSource(t, "decimal-varied")
	if _, err := ta.ElliottBootstrapLogReturns(nil); err == nil {
		t.Fatal("空源应被拒绝")
	}
	one, _ := ta.NewSeries([]ta.Bar{{Period: time.Hour, End: time.Unix(60, 0), Close: parse(t, "100.0")}})
	if _, err := ta.ElliottBootstrapLogReturns(one); err == nil {
		t.Fatal("单根 K 线应被拒绝")
	}
	badCloses := []ta.Bar{{Period: time.Hour, End: time.Unix(60, 0), Close: parse(t, "0")}, {Period: time.Hour, End: time.Unix(120, 0), Close: parse(t, "1")}}
	badSeries, _ := ta.NewSeries(badCloses)
	if _, err := ta.ElliottBootstrapLogReturns(badSeries); err == nil {
		t.Fatal("非正收盘价应被拒绝")
	}
	nanBars := []ta.Bar{{Period: time.Hour, End: time.Unix(60, 0), Close: parse(t, "1")}, {Period: time.Hour, End: time.Unix(120, 0), Close: num.NaN()}}
	nanSeries, _ := ta.NewSeries(nanBars)
	if _, err := ta.ElliottBootstrapLogReturns(nanSeries); err == nil {
		t.Fatal("NaN 收盘价应被拒绝")
	}
	if _, err := ta.ElliottBootstrapGenerate(source, 0, 2, 1); err == nil {
		t.Fatal("零块长应被拒绝")
	}
	if _, err := ta.ElliottBootstrapGenerate(source, 3, 0, 1); err == nil {
		t.Fatal("零集合规模应被拒绝")
	}
	if _, err := ta.ElliottBootstrapMember(source, 0, 1, 0); err == nil {
		t.Fatal("单元零块长应被拒绝")
	}
	if _, err := ta.ElliottBootstrapMember(source, 3, 1, -1); err == nil {
		t.Fatal("负成员索引应被拒绝")
	}
	if err := ta.ElliottBootstrapForEachMember(source, 3, 2, 1, nil); err == nil {
		t.Fatal("空消费函数应被拒绝")
	}
	if err := ta.ElliottBootstrapForEachMember(source, 3, 2, 1, func(int, *ta.Series) error { return fmt.Errorf("停止") }); err == nil || !strings.Contains(err.Error(), "停止") {
		t.Fatal("消费错误应向外传播")
	}
	if got := ta.ElliottBootstrapScaled(num.NaN(), parse(t, "100.0"), parse(t, "90.0")); !got.Equal(parse(t, "90.0")) {
		t.Fatal("无效源价格应退化为成员收盘价")
	}
	sourceClose := parse(t, "100.0")
	if got := ta.ElliottBootstrapScaled(parse(t, "101.0"), sourceClose, parse(t, "200.0")); !got.Equal(parse(t, "202.0")) {
		t.Fatalf("影线缩放为 %s，预期 202", got.String())
	}
	if got := ta.ElliottBootstrapScaled(num.Double(math.MaxFloat64), num.Double(math.MaxFloat64), num.Double(1)); !got.Equal(num.Double(1)) || got.IsNaN() {
		t.Fatalf("等值收盘缩放应为成员收盘价，实际为 %s", got.String())
	}
}
