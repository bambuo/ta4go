package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
)

// LPPLS 置信度按定义与校验验证：置信度为合格窗口占比、接近度按方向读取、
// 未定义状态以 NaN 传播、预计算序列包装后逐根一致。
func TestLPPLSConfidenceSemantics(t *testing.T) {
	confidence, err := ta.NewLPPLSConfidence(10, 4, 3, .5, .25)
	if err != nil {
		t.Fatalf("有效置信度被拒绝：%v", err)
	}
	if !confidence.Defined() {
		t.Error("窗口数大于零的置信度应已定义")
	}
	if got := confidence.ConfidenceFor(ta.LPPLPositive); math.Abs(got-.4) > 1e-12 {
		t.Errorf("正向置信度 %.17g 应为 0.4", got)
	}
	if got := confidence.ConfidenceFor(ta.LPPLNegative); math.Abs(got-.3) > 1e-12 {
		t.Errorf("负向置信度 %.17g 应为 0.3", got)
	}
	if confidence.QualifiedCount(ta.LPPLPositive) != 4 || confidence.QualifiedCount(ta.LPPLNegative) != 3 {
		t.Error("合格窗口计数不符")
	}
	if got := confidence.CriticalTimeProximity(ta.LPPLPositive); got != .5 {
		t.Errorf("正向临界时间接近度为 %.17g，应为 0.5", got)
	}
	if got := confidence.CriticalTimeProximity(ta.LPPLNegative); got != .25 {
		t.Errorf("负向临界时间接近度为 %.17g，应为 0.25", got)
	}

	undefined := ta.LPPLSUndefinedConfidence()
	if undefined.Defined() {
		t.Error("未定义置信度不应标记为已定义")
	}
	if !math.IsNaN(undefined.ConfidenceFor(ta.LPPLPositive)) || !math.IsNaN(undefined.CriticalTimeProximity(ta.LPPLNegative)) {
		t.Error("未定义置信度的置信度与接近度应为 NaN")
	}
}

func TestLPPLSConfidenceValidation(t *testing.T) {
	for _, c := range [][2]int{{-1, 1}, {0, 1}, {2, 3}, {1, -1}} {
		if _, err := ta.NewLPPLSConfidence(c[0], c[1], 0, math.NaN(), math.NaN()); err == nil {
			t.Fatalf("应拒绝计数 %v", c)
		}
	}
	if _, err := ta.NewLPPLSConfidence(2, 1, 0, .5, .1); err == nil {
		t.Fatal("无合格负拟合时接近度必须为 NaN")
	}
	if _, err := ta.NewLPPLSConfidence(2, 0, 1, 1.1, math.NaN()); err == nil {
		t.Fatal("应拒绝越界接近度")
	}
	if _, err := ta.NewLPPLSConfidence(2, 1, 0, math.NaN(), math.NaN()); err == nil {
		t.Fatal("有合格拟合时接近度不能为 NaN")
	}
	if !math.IsNaN(ta.LPPLSUndefinedConfidence().ConfidenceFor(ta.LPPLPositive)) {
		t.Fatal("未定义置信度应返回 NaN")
	}
}

func TestLPPLSConfidenceIndicatorWrapsPrecomputed(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	states := make([]ta.LPPLSConfidence, s.Len())
	for i := range states {
		states[i] = ta.LPPLSConfidence{WindowCount: 5, PositiveQualified: i % 5, NegativeQualified: (i + 1) % 3,
			PositiveTcProximity: .5, NegativeTcProximity: .25}
	}
	source := ta.PrecomputedLPPLSConfidence(s, 2, states)
	positive := ta.NewLPPLSConfidenceIndicator(source, ta.LPPLPositive)
	negative := ta.NewLPPLSConfidenceIndicator(source, ta.LPPLNegative)
	posProx := ta.NewLPPLSCriticalTimeProximityIndicator(source, ta.LPPLPositive)
	negProx := ta.NewLPPLSCriticalTimeProximityIndicator(source, ta.LPPLNegative)
	if positive.UnstableBars() != 2 || positive.Bubble() != ta.LPPLPositive || negProx.Bubble() != ta.LPPLNegative {
		t.Fatal("LPPLS 指标的元数据不符")
	}
	for i := range s.Len() {
		if i < 2 {
			if !positive.Value(i).IsNaN() || !negProx.Value(i).IsNaN() {
				t.Fatal("预热内 LPPLS 数值应为 NaN")
			}
			continue
		}
		if got := positive.Value(i).Float64(); math.Abs(got-float64(i%5)/5) > 1e-12 {
			t.Fatalf("第 %d 根的正向置信度 %.17g 不符", i, got)
		}
		if got := negative.Value(i).Float64(); math.Abs(got-float64((i+1)%3)/5) > 1e-12 {
			t.Fatalf("第 %d 根的负向置信度 %.17g 不符", i, got)
		}
		if posProx.Value(i).Float64() != .5 || negProx.Value(i).Float64() != .25 {
			t.Fatalf("第 %d 根的临界时间接近度不符", i)
		}
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("长度不等的预计算序列应被拒绝")
			}
		}()
		ta.PrecomputedLPPLSConfidence(s, 2, states[:10])
	}()
}
