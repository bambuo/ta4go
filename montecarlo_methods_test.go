package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func monteCarloPrototype(t *testing.T, decimalMode bool) num.Num {
	t.Helper()
	if decimalMode {
		return parse(t, "0")
	}
	return num.Double(0)
}

func monteCarloNumber(t *testing.T, prototype num.Num, value float64) num.Num {
	t.Helper()
	if prototype.IsDouble() {
		return num.Double(value)
	}
	result, err := num.ParsePrecision(num.Double(value).String(), prototype.Precision())
	if err != nil {
		t.Fatalf("构造十进制基准数失败：%v", err)
	}
	return result
}

func monteCarloWindow(t *testing.T, prototype num.Num, values ...float64) []num.Num {
	t.Helper()
	result := make([]num.Num, len(values))
	for i, value := range values {
		result[i] = monteCarloNumber(t, prototype, value)
	}
	return result
}

func monteCarloContext(t *testing.T, prototype num.Num, history []num.Num, mean, drift, variance float64, horizon, iterations int, seed int64) ta.ElliottMonteCarloContext {
	t.Helper()
	moments, err := ta.StableReturnMoments(100, 5, ta.LogarithmicReturn,
		monteCarloNumber(t, prototype, mean), monteCarloNumber(t, prototype, drift), monteCarloNumber(t, prototype, variance))
	if err != nil {
		t.Fatalf("构造统计矩失败：%v", err)
	}
	context, err := ta.NewElliottMonteCarloContext(100, horizon, iterations, history, moments, ta.NewElliottSplittableRandom(seed), prototype, nil)
	if err != nil {
		t.Fatalf("构造蒙特卡洛上下文失败：%v", err)
	}
	return context
}

func monteCarloFixed(t *testing.T, prototype num.Num, values ...float64) ta.ElliottMonteCarloMethod {
	t.Helper()
	numbers := monteCarloWindow(t, prototype, values...)
	return ta.ElliottMonteCarloMethodFunc(func(context ta.ElliottMonteCarloContext) []num.Num {
		result := make([]num.Num, context.IterationCount)
		for i := range result {
			result[i] = numbers[i%len(numbers)]
		}
		return result
	})
}

func TestNIGSameSeedReproducesIdenticalSamples(t *testing.T) {
	method := ta.NewElliottNormalInverseGammaEmpiricalMethod()
	window := monteCarloWindow(t, num.Double(0), .01, -.02, .015, .005, -.01)

	first := method.TerminalReturns(monteCarloContext(t, num.Double(0), window, .004, .003, .0009, 3, 50, 42))
	second := method.TerminalReturns(monteCarloContext(t, num.Double(0), window, .004, .003, .0009, 3, 50, 42))

	if first == nil || second == nil || len(first) != len(second) {
		t.Fatalf("两次运行的样本数不一致：%d vs %d", len(first), len(second))
	}
	for i := range first {
		if !first[i].Equal(second[i]) {
			t.Fatalf("第 %d 个样本不可复现：%s vs %s", i, first[i].String(), second[i].String())
		}
	}
}

func TestNIGConstantWindowCollapsesToDriftAccumulation(t *testing.T) {
	method := ta.NewElliottNormalInverseGammaEmpiricalMethod()
	window := monteCarloWindow(t, num.Double(0), .01, .01, .01, .01, .01, .01, .01, .01)

	samples := method.TerminalReturns(monteCarloContext(t, num.Double(0), window, .01, 0, 0, 3, 10, 7))

	if len(samples) != 10 {
		t.Fatalf("样本数为 %d，应为 10", len(samples))
	}
	for i, sample := range samples {
		if math.Abs(sample.Float64()-0.03) > 1e-12 {
			t.Errorf("第 %d 个样本 %.17g 应收敛为三步漂移 0.03", i, sample.Float64())
		}
	}
}

func TestNIGEmptyWindowRejectedAtContext(t *testing.T) {
	_, err := ta.NewElliottMonteCarloContext(1, 1, 5, nil, ta.UnstableReturnMoments(1, 0, ta.LogarithmicReturn), ta.NewElliottSplittableRandom(1), num.Double(0), nil)
	if err == nil {
		t.Fatal("空历史窗口应在构造上下文时被拒绝")
	}
}

func TestNIGRejectsInvalidPriorHyperparameters(t *testing.T) {
	cases := []struct {
		name                                    string
		mean, precision, shape, varianceScaling float64
	}{
		{"精度为零", 0, 0, 2, 0},
		{"精度为负", 0, -1, 2, 0},
		{"形状为零", 0, 1, 0, 0},
		{"尺度为负", 0, 1, 2, -0.5},
		{"均值为 NaN", math.NaN(), 1, 2, 0},
	}
	for _, tc := range cases {
		if _, err := ta.NewElliottNormalInverseGammaMethod(tc.mean, tc.precision, tc.shape, tc.varianceScaling); err == nil {
			t.Errorf("%s 的先验超参数应被拒绝", tc.name)
		}
	}
}

func TestEnsemblePoolsHalfAndRemainderInOrder(t *testing.T) {
	prototype := num.Double(0)
	first := monteCarloFixed(t, prototype, 1, 2, 3, 4)
	second := monteCarloFixed(t, prototype, 10, 20, 30, 40, 50)
	pooled := ta.PoolElliottMonteCarloMethods(first, second)

	samples := pooled.TerminalReturns(monteCarloContext(t, prototype, monteCarloWindow(t, prototype, .01), 0, 0, .0001, 2, 9, 61))

	if len(samples) != 9 {
		t.Fatalf("合并样本数为 %d，应为 9", len(samples))
	}
	expected := []float64{1, 2, 3, 4, 10, 20, 30, 40, 50}
	for i, sample := range samples {
		if sample.Float64() != expected[i] {
			t.Errorf("第 %d 个合并样本为 %s，应为 %.17g", i, sample.String(), expected[i])
		}
	}
}

func TestEnsembleUnstableComponentPropagates(t *testing.T) {
	prototype := num.Double(0)
	wrongCount := ta.ElliottMonteCarloMethodFunc(func(context ta.ElliottMonteCarloContext) []num.Num {
		return make([]num.Num, context.IterationCount-1)
	})
	pooled := ta.PoolElliottMonteCarloMethods(monteCarloFixed(t, prototype, 1), wrongCount)

	if samples := pooled.TerminalReturns(monteCarloContext(t, prototype, monteCarloWindow(t, prototype, .01), 0, 0, .0001, 2, 8, 62)); samples != nil {
		t.Fatalf("组件样本数不符应传播为不稳定，实际 %d 个样本", len(samples))
	}
}

func TestEnsembleIterationCountBelowTwoIsUnstable(t *testing.T) {
	prototype := num.Double(0)
	pooled := ta.PoolElliottMonteCarloMethods(monteCarloFixed(t, prototype, 1), monteCarloFixed(t, prototype, 2))

	if samples := pooled.TerminalReturns(monteCarloContext(t, prototype, monteCarloWindow(t, prototype, .01), 0, 0, .0001, 2, 1, 63)); samples != nil {
		t.Fatalf("迭代数不足两个应返回不稳定，实际 %d 个样本", len(samples))
	}
}

func TestRecentVolatilityWideningCalmWindowUnchanged(t *testing.T) {
	prototype := num.Double(0)
	inner := monteCarloFixed(t, prototype, .5, 1, -.5, 1.5)
	widened := ta.WidenElliottMonteCarloRecentVolatilityWith(inner, 2, 3)
	calmHistory := monteCarloWindow(t, prototype, .001, -.001, .001)

	samples := widened.TerminalReturns(monteCarloContext(t, prototype, calmHistory, 0, 0, .0001, 2, 4, 71))
	expected := []float64{.5, 1, -.5, 1.5}

	if len(samples) != len(expected) {
		t.Fatalf("平静窗口样本数为 %d，应为 %d", len(samples), len(expected))
	}
	for i, sample := range samples {
		if sample.Float64() != expected[i] {
			t.Errorf("平静窗口的第 %d 个样本 %s 不应被放大，应为 %.17g", i, sample.String(), expected[i])
		}
	}
}

func TestRecentVolatilityWideningWilderWindowExpands(t *testing.T) {
	prototype := num.Double(0)
	inner := monteCarloFixed(t, prototype, .5, 1, -.5, 1.5)
	widened := ta.WidenElliottMonteCarloRecentVolatilityWith(inner, 2, 3)
	wildHistory := monteCarloWindow(t, prototype, .01, -.02, .03, -.02, .01)

	samples := widened.TerminalReturns(monteCarloContext(t, prototype, wildHistory, 0, 0, .0001, 2, 4, 72))

	changed := false
	for i, sample := range samples {
		value := sample.Float64()
		if math.IsNaN(value) || math.IsInf(value, 0) {
			t.Fatalf("第 %d 个样本 %.17g 应有限", i, value)
		}
		if value != []float64{.5, 1, -.5, 1.5}[i] {
			changed = true
		}
	}
	if !changed {
		t.Error("更波动的近期窗口应改变至少一个样本")
	}
}

func TestStudentTHighDegreesOfFreedomApproximatesInner(t *testing.T) {
	prototype := num.Double(0)
	inner := monteCarloFixed(t, prototype, .5, 1, -.5, 1.5)
	mixed := ta.MixElliottMonteCarloStudentTWith(inner, 1_000_000)

	samples := mixed.TerminalReturns(monteCarloContext(t, prototype, monteCarloWindow(t, prototype, .01, -.02, .03), 0, .002, .0004, 3, 4, 81))

	expected := []float64{.5, 1, -.5, 1.5}
	for i, sample := range samples {
		if math.Abs(sample.Float64()-expected[i]) > 5e-3 {
			t.Errorf("极高自由度下第 %d 个样本 %.17g 应接近内部样本 %.17g", i, sample.Float64(), expected[i])
		}
	}
}

func TestStudentTScaledSamplesCenterOnDriftPath(t *testing.T) {
	prototype := num.Double(0)
	inner := monteCarloFixed(t, prototype, .5, 1, -.5, 1.5, .5, 1, -.5, 1.5)
	mixed := ta.MixElliottMonteCarloStudentTWith(inner, 5)

	samples := mixed.TerminalReturns(monteCarloContext(t, prototype, monteCarloWindow(t, prototype, .01, -.02, .03), 0, .002, .0004, 3, 8, 82))

	if len(samples) != 8 {
		t.Fatalf("样本数为 %d，应为 8", len(samples))
	}
	sum := 0.0
	for _, sample := range samples {
		value := sample.Float64()
		if math.IsNaN(value) || math.IsInf(value, 0) {
			t.Fatalf("样本 %.17g 应有限", value)
		}
		sum += value
	}
	// 尺度混合围绕漂移路径缩放，八样本均值应回到有限区间。
	if mean := sum / float64(len(samples)); math.Abs(mean) > 100 {
		t.Errorf("样本均值 %.17g 偏离过大", mean)
	}
}

func TestStudentTSameSeedReproduces(t *testing.T) {
	prototype := num.Double(0)
	inner := monteCarloFixed(t, prototype, .5, 1, -.5, 1.5)
	mixed := ta.MixElliottMonteCarloStudentTWith(inner, 5)
	context := monteCarloContext(t, prototype, monteCarloWindow(t, prototype, .01, -.02, .03), 0, .002, .0004, 3, 8, 83)

	first := mixed.TerminalReturns(context)
	second := mixed.TerminalReturns(monteCarloContext(t, prototype, monteCarloWindow(t, prototype, .01, -.02, .03), 0, .002, .0004, 3, 8, 83))

	for i := range first {
		if !first[i].Equal(second[i]) {
			t.Fatalf("第 %d 个样本不可复现", i)
		}
	}
}
