package ta_test

import (
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// LPPLS 置信度扫描按元数据、计数自洽与包装投影验证：扫描窗口计数与配置
// 一致、合格计数不超过窗口数、置信度指标等于合格占比、预热期输出 NaN。
func TestLPPLSConfidenceScanMetadataAndProjection(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	scan := ta.NewLPPLSConfidenceScanIndicator(s.Close(), 10, 15, 2)
	if scan.UnstableBars() != 14 || scan.WindowCount() != 3 || scan.MinWindow() != 10 ||
		scan.MaxWindow() != 15 || scan.WindowStep() != 2 || !scan.PriceIndicator().Value(0).Equal(s.Close().Value(0)) {
		t.Fatal("LPPLS 扫描元数据不符")
	}
	positive := ta.NewLPPLSConfidenceIndicator(scan.Results(), ta.LPPLPositive)
	negative := ta.NewLPPLSConfidenceIndicator(scan.Results(), ta.LPPLNegative)
	posProximity := ta.NewLPPLSCriticalTimeProximityIndicator(scan.Results(), ta.LPPLPositive)
	negProximity := ta.NewLPPLSCriticalTimeProximityIndicator(scan.Results(), ta.LPPLNegative)

	for i := range s.Len() {
		if i < scan.UnstableBars() {
			if !positive.Value(i).IsNaN() || !negative.Value(i).IsNaN() {
				t.Fatalf("预热内第 %d 根的置信度应为 NaN", i)
			}
			continue
		}
		got := scan.Value(i)
		if got.WindowCount != scan.WindowCount() {
			t.Fatalf("第 %d 根的窗口计数为 %d，应为 %d", i, got.WindowCount, scan.WindowCount())
		}
		if got.PositiveQualified < 0 || got.NegativeQualified < 0 ||
			got.PositiveQualified+got.NegativeQualified > got.WindowCount {
			t.Fatalf("第 %d 根的合格计数自相矛盾：%+v", i, got)
		}
		if math.Abs(positive.Value(i).Float64()-got.ConfidenceFor(ta.LPPLPositive)) > 1e-15 {
			t.Fatalf("第 %d 根的正向置信度投影不符", i)
		}
		if math.Abs(negative.Value(i).Float64()-got.ConfidenceFor(ta.LPPLNegative)) > 1e-15 {
			t.Fatalf("第 %d 根的负向置信度投影不符", i)
		}
		if !sameScanFloat(posProximity.Value(i).Float64(), got.PositiveTcProximity) {
			t.Fatalf("第 %d 根的临界时间接近度投影不符", i)
		}
		if !sameScanFloat(negProximity.Value(i).Float64(), got.NegativeTcProximity) {
			t.Fatalf("第 %d 根的负向临界时间接近度投影不符", i)
		}
	}

	// 同输入重建的扫描结果逐根一致。
	again := ta.NewLPPLSConfidenceScanIndicator(s.Close(), 10, 15, 2)
	for i := range s.Len() {
		left, right := scan.Value(i), again.Value(i)
		if left.WindowCount != right.WindowCount || left.PositiveQualified != right.PositiveQualified ||
			left.NegativeQualified != right.NegativeQualified ||
			!sameScanFloat(left.PositiveTcProximity, right.PositiveTcProximity) ||
			!sameScanFloat(left.NegativeTcProximity, right.NegativeTcProximity) {
			t.Fatalf("第 %d 根的扫描结果不可复现", i)
		}
	}
}

func sameScanFloat(left, right float64) bool {
	return left == right || math.IsNaN(left) && math.IsNaN(right)
}

func TestLPPLSShortQualification(t *testing.T) {
	fit := ta.LPPLSShortFit{TC: 1.05, M: .5, Omega: 8, B: -3, C1: .1, C2: .1, RSS: 1}
	if bubble, ok := fit.Qualify(); !ok || bubble != ta.LPPLPositive {
		t.Fatalf("负线性项应判正泡沫：%v %t", bubble, ok)
	}
	fit.B = 3
	if bubble, ok := fit.Qualify(); !ok || bubble != ta.LPPLNegative {
		t.Fatalf("正线性项应判负泡沫：%v %t", bubble, ok)
	}
	fit.B = 0
	if _, ok := fit.Qualify(); ok {
		t.Fatal("零线性项不应合格")
	}
	if got := (ta.LPPLSConfidence{WindowCount: 4, PositiveQualified: 2, NegativeQualified: 1, PositiveTcProximity: .3, NegativeTcProximity: .6}).ConfidenceFor(ta.LPPLPositive); got != .5 {
		t.Fatalf("正泡沫置信度为 %g", got)
	}
}

func TestLPPLSConfidenceScanSyntheticPositiveBubble(t *testing.T) {
	bars := make([]ta.Bar, 20)
	for i := range bars {
		t0 := float64(i) / 19
		dt := math.Max(math.Abs(1.05-t0), 1e-9)
		power := math.Exp(.5 * math.Log(dt))
		logPrice := -.1 - .2*power + .006*power*math.Cos(8*math.Log(dt)) + .003*power*math.Sin(8*math.Log(dt))
		price := math.Exp(logPrice)
		value, err := num.Parse(strconv.FormatFloat(price, 'g', -1, 64))
		if err != nil {
			t.Fatal(err)
		}
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(i+1)*60, 0), Open: value, High: value, Low: value, Close: value, Volume: num.Int(1)}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	scan := ta.NewLPPLSConfidenceScanIndicator(s.Close(), 20, 20, 1)
	got := scan.Value(19)
	if got.WindowCount != 1 {
		t.Fatalf("单窗口扫描的窗口计数为 %d，应为 1", got.WindowCount)
	}
	if got.PositiveQualified != 1 || got.NegativeQualified != 0 {
		t.Fatalf("合成正泡沫应只合格一个正向窗口：%+v", got)
	}
	if got.PositiveTcProximity < 0 || got.PositiveTcProximity > 1 || math.IsNaN(got.PositiveTcProximity) {
		t.Fatalf("正向接近度 %g 应位于 [0,1]", got.PositiveTcProximity)
	}
	if !math.IsNaN(got.NegativeTcProximity) {
		t.Fatalf("无负向合格窗口时负向接近度应为 NaN，实际 %g", got.NegativeTcProximity)
	}
	positive := ta.NewLPPLSConfidenceIndicator(scan.Results(), ta.LPPLPositive).Value(19)
	if positive.Float64() != 1 {
		t.Fatalf("正例置信度为 %s，预期 1", positive.String())
	}
	proximity := ta.NewLPPLSCriticalTimeProximityIndicator(scan.Results(), ta.LPPLPositive).Value(19)
	if math.Abs(proximity.Float64()-got.PositiveTcProximity) > 1e-12 {
		t.Fatalf("正例接近度投影 %s 与扫描值 %g 不一致", proximity.String(), got.PositiveTcProximity)
	}
}
