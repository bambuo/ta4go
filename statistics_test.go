package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 统计指标按数学恒等式验证：样本与总体方差的比例、标准差与方差、
// 标准误与样本容量、Z 分数定义以及布林带与回归直线的几何关系。
func TestStatisticsIdentities(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	c := s.Close()
	bars := 5
	sample := c.Variance(bars, ta.Sample).Value(s.Len() - 1)
	population := c.Variance(bars, ta.Population).Value(s.Len() - 1)
	ratio := sample.Div(population).Float64()
	if math.Abs(ratio-float64(bars)/float64(bars-1)) > 1e-12 {
		t.Errorf("样本与总体方差之比 %.17g 应为 n/(n-1)", ratio)
	}
	sd := c.StandardDeviation(bars, ta.Sample).Value(s.Len() - 1)
	if math.Abs(sd.Float64()*sd.Float64()-sample.Float64()) > 1e-12*math.Max(sample.Float64(), 1) {
		t.Errorf("标准差的平方 %.17g 应等于样本方差 %.17g", sd.Float64()*sd.Float64(), sample.Float64())
	}
	stderr := c.StandardError(bars, ta.Population).Value(s.Len() - 1)
	populationSD := c.StandardDeviation(bars, ta.Population).Value(s.Len() - 1)
	expected := populationSD.Div(populationSD.FromFloat(math.Sqrt(float64(bars)))).Float64()
	if math.Abs(stderr.Float64()-expected) > 1e-12*expected {
		t.Errorf("总体标准误 %.17g 应为总体标准差除以根号 n（%.17g）", stderr.Float64(), expected)
	}
	last := s.Len() - 1
	closeLast := c.Value(last)
	sma := c.SMA(bars).Value(last)
	zscore := c.ZScore(bars).Value(last)
	expectedZ := closeLast.Sub(sma).Div(c.StandardDeviation(bars, ta.Population).Value(last))
	if math.Abs(zscore.Float64()-expectedZ.Float64()) > 1e-12 {
		t.Errorf("Z 分数 %.17g 应等于 (收盘-均值)/总体标准差 %.17g", zscore.Float64(), expectedZ.Float64())
	}

	bands := c.Bollinger(bars, num.Int(2))
	middle := bands.Middle.Value(last)
	upper := bands.Upper.Value(last)
	lower := bands.Lower.Value(last)
	if !middle.Equal(c.SMA(bars).Value(last)) {
		t.Error("布林中轨应等于简单均线")
	}
	two := middle.FromFloat(2)
	expectedUpper := middle.Add(c.StandardDeviation(bars, ta.Population).Value(last).Mul(two))
	if math.Abs(upper.Float64()-expectedUpper.Float64()) > 1e-12*expectedUpper.Float64() {
		t.Errorf("布林上轨 %.17g 应为中轨加两倍总体标准差 %.17g", upper.Float64(), expectedUpper.Float64())
	}
	width := bands.Width.Value(last)
	expectedWidth := upper.Sub(lower).Div(middle).Mul(middle.FromFloat(100))
	if math.Abs(width.Float64()-expectedWidth.Float64()) > 1e-12*expectedWidth.Float64() {
		t.Errorf("布林宽度 %.17g 应为 (上轨-下轨)/中轨×100（%.17g）", width.Float64(), expectedWidth.Float64())
	}

	fit := c.Regression(bars)
	line := fit.Line.Value(last)
	if math.IsNaN(line.Float64()) {
		t.Fatal("回归直线不应为 NaN")
	}
	if math.Abs(fit.Slope.Value(last).Float64()) > math.Abs(c.Value(last).Float64()) {
		t.Error("回归斜率的量级不应超过价格量级")
	}
	// 回归直线在窗口末端等于截距加斜率乘以窗口步数。
	// 回归的横轴是绝对 K 线索引，截距位于索引零处。
	expectedLine := fit.Intercept.Value(last).Add(fit.Slope.Value(last).Mul(fit.Intercept.Value(last).FromFloat(float64(last))))
	if math.Abs(fit.Line.Value(last).Float64()-expectedLine.Float64()) > 1e-9*expectedLine.Float64() {
		t.Errorf("回归直线末端 %.17g 应为截距加斜率×末端索引（%.17g）", fit.Line.Value(last).Float64(), expectedLine.Float64())
	}
}
