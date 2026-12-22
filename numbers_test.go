package ta_test

import (
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 数值运算按代数恒等式与边界验证，覆盖双精度、八位与三十四位十进制精度。
func numberReader(t *testing.T, digits int) func(string) num.Num {
	return func(s string) num.Num {
		if digits == 0 {
			v, err := strconv.ParseFloat(s, 64)
			if err != nil {
				t.Fatal("浮点数解析失败", err)
			}
			return num.Double(v)
		}
		v, err := num.ParsePrecision(s, int32(digits))
		if err != nil {
			t.Fatal("十进制数解析失败", err)
		}
		return v
	}
}

func TestNumbersArithmeticIdentities(t *testing.T) {
	for _, digits := range []int{0, 8, 34} {
		read := numberReader(t, digits)
		a, b := read("7.5"), read("2.5")
		if !a.Add(b).Equal(read("10")) {
			t.Errorf("精度 %d：7.5+2.5 应为 10", digits)
		}
		if !a.Sub(b).Equal(read("5")) {
			t.Errorf("精度 %d：7.5-2.5 应为 5", digits)
		}
		if !a.Mul(b).Equal(read("18.75")) {
			t.Errorf("精度 %d：7.5×2.5 应为 18.75", digits)
		}
		if !a.Div(b).Equal(read("3")) {
			t.Errorf("精度 %d：7.5÷2.5 应为 3", digits)
		}
		if !a.Rem(b).Equal(read("0")) {
			t.Errorf("精度 %d：7.5 对 2.5 取余应为 0", digits)
		}
	}
	for _, digits := range []int{0, 8, 34} {
		read := numberReader(t, digits)
		negative := read("-3.25")
		if !negative.Floor().Equal(read("-4")) {
			t.Errorf("精度 %d：-3.25 向下取整应为 -4", digits)
		}
		if !negative.Ceil().Equal(read("-3")) {
			t.Errorf("精度 %d：-1.25 向上取整应为 -3", digits)
		}
		if !negative.Abs().Equal(read("3.25")) {
			t.Errorf("精度 %d：-3.25 的绝对值应为 3.25", digits)
		}
		if !negative.Negate().Equal(read("3.25")) {
			t.Errorf("精度 %d：-3.25 取反应为 3.25", digits)
		}
		if !read("2").Sqrt().Equal(read("2").FromFloat(math.Sqrt2)) &&
			math.Abs(read("2").Sqrt().Float64()-math.Sqrt2) > 1e-12 {
			t.Errorf("精度 %d：2 的平方根错误", digits)
		}
		if !negative.Min(read("1")).Equal(read("-3.25")) || !negative.Max(read("1")).Equal(read("1")) {
			t.Errorf("精度 %d：最小最大值错误", digits)
		}
		if !read("1").Div(read("0")).IsNaN() {
			t.Errorf("精度 %d：除以零应得到 NaN", digits)
		}
	}
}

func TestIndicatorPrecisionConsistency(t *testing.T) {
	data := fixture(t, "reference", 41)
	buildSeries := func(digits int) *ta.Series {
		read := numberReader(t, digits)
		bars := make([]ta.Bar, 0, len(data)-1)
		for i := 1; i < len(data); i++ {
			row := data[i]
			bars = append(bars, ta.Bar{Open: read(row[0]), High: read(row[1]), Low: read(row[2]),
				Close: read(row[3]), Volume: read(row[4]), End: time.Unix(int64(i+1)*60, 0)})
		}
		s, err := ta.NewSeries(bars)
		if err != nil {
			t.Fatal("创建行情序列失败", err)
		}
		return s
	}
	doubleSeries := buildSeries(0)
	highPrecision := buildSeries(34)
	build := func(s *ta.Series) []ta.Indicator {
		c := s.Close()
		return []ta.Indicator{c.SMA(5), c.EMA(6), c.MMA(3), c.MACD(3, 6), c.RSI(3), s.ATR(3), c.ROC(3), s.OBV(),
			s.TypicalPrice(), c.WMA(5), s.VWAP(5), c.CMO(3), s.CCI(5)}
	}
	doubleIndicators, highIndicators := build(doubleSeries), build(highPrecision)
	for j := range doubleIndicators {
		for i := range doubleSeries.Len() {
			left, right := doubleIndicators[j].Value(i), highIndicators[j].Value(i)
			if left.IsNaN() && right.IsNaN() {
				continue
			}
			if left.IsNaN() != right.IsNaN() {
				t.Fatalf("指标 %d 第 %d 根的 NaN 位置在双精度与高精度间不一致", j, i)
			}
			if diff := math.Abs(left.Float64() - right.Float64()); diff > 1e-6*math.Max(1, math.Abs(right.Float64())) {
				t.Fatalf("指标 %d 第 %d 根的精度差异 %.17g 超出容差", j, i, diff)
			}
		}
	}
	for _, x := range highIndicators {
		value := x.Value(highPrecision.Len() - 1)
		if math.IsInf(value.Float64(), 0) {
			t.Fatal("指标末端值不应为无穷大")
		}
	}
}
