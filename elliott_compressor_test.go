package ta_test

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func compressedSwingText(swings []ta.ElliottSwing) string {
	if len(swings) == 0 {
		return ""
	}
	parts := make([]string, len(swings))
	for i, s := range swings {
		parts[i] = strconv.Itoa(s.FromIndex) + ":" + strconv.Itoa(s.ToIndex) + ":" + s.FromPrice.String() + ":" + s.ToPrice.String() + ":" + strconv.Itoa(int(s.Degree))
	}
	return strings.Join(parts, "|")
}

// 摆动压缩器按输出顺序、程度与防御性副本验证，无效配置被拒绝。
func TestElliottSwingCompressorProperties(t *testing.T) {
	bars := make([]ta.Bar, 21)
	for i := range bars {
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(i+1)*60, 0), Open: num.Int(100), High: num.Int(100), Low: num.Int(100), Close: num.Int(100), Volume: num.Int(1)}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	swing := func(fi, ti int, fp, tp float64) ta.ElliottSwing {
		a, _ := ta.NewElliottSwing(fi, ti, parse(t, strconv.FormatFloat(fp, 'g', -1, 64)), parse(t, strconv.FormatFloat(tp, 'g', -1, 64)), ta.ElliottMinor)
		return a
	}
	swings := []ta.ElliottSwing{swing(0, 2, 10, 12), swing(3, 5, 11, 15), swing(6, 8, 15, 11), swing(9, 11, 14, 10), swing(12, 14, 10, 10.2), swing(15, 16, 10, 12), swing(17, 20, 13, 9)}
	c1, _ := ta.NewElliottSwingCompressorWithMinimum(parse(t, "1.5"), 2)
	c2, _ := ta.NewElliottSwingCompressorPercentage(s.Close(), .02, 2)
	c3, _ := ta.NewSeriesElliottSwingCompressor(s)
	compressors := []*ta.ElliottSwingCompressor{ta.NewElliottSwingCompressor(), c1, c2, c3}
	for index, compressor := range compressors {
		got := compressor.Compress(swings)
		if len(got) == 0 {
			t.Fatalf("压缩器 %d 应保留至少一个摆动", index)
		}
		for i := 1; i < len(got); i++ {
			if got[i].FromIndex < got[i-1].FromIndex {
				t.Fatalf("压缩器 %d 的输出未按起始索引排序", index)
			}
		}
		for _, item := range got {
			if item.FromIndex < 0 || item.ToIndex <= item.FromIndex || item.ToIndex >= len(bars) {
				t.Fatalf("压缩器 %d 输出的索引范围无效：%+v", index, item)
			}
			if item.FromPrice.IsNaN() || item.ToPrice.IsNaN() || item.Degree > ta.ElliottMinor {
				t.Fatalf("压缩器 %d 输出的价格或级别无效：%+v", index, item)
			}
		}
		// 复现性。
		again := compressor.Compress(swings)
		if compressedSwingText(again) != compressedSwingText(got) {
			t.Fatalf("压缩器 %d 的输出不可复现", index)
		}
	}
	if got := ta.NewElliottSwingCompressor().Compress(nil); len(got) != 0 {
		t.Fatal("空输入应返回空")
	}
	result := ta.NewElliottSwingCompressor().Compress(swings)
	first := result[0]
	first.FromIndex = 99
	if result[0].FromIndex != 0 {
		t.Fatal("压缩结果被外部修改")
	}
	for _, run := range []func() error{
		func() error { _, e := ta.NewElliottSwingCompressorPercentage(s.Close(), 0, 1); return e },
		func() error { _, e := ta.NewElliottSwingCompressorPercentage(s.Close(), 1.1, 1); return e },
		func() error { _, e := ta.NewElliottSwingCompressorWithMinimum(num.Int(1), -1); return e },
		func() error {
			empty, _ := ta.NewSeries(nil)
			_, e := ta.NewSeriesElliottSwingCompressor(empty)
			return e
		},
	} {
		if run() == nil {
			t.Fatal("应拒绝无效压缩配置")
		}
	}
	if c, pctErr := ta.NewElliottSwingCompressorPercentage(s.Close(), math.NaN(), 0); pctErr != nil || c == nil {
		t.Fatal("NaN 百分比应按无过滤阈值处理")
	}
}
