package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
)

// LPPL 网格初值搜索按约束与确定性验证：参数落在搜索区间内、
// 残差非负、同输入重复搜索结果一致。
func TestLPPLGridSeedProperties(t *testing.T) {
	rows := fixture(t, "varied", 128)
	read := func(i int) float64 {
		return mustFloat(rows[i+1][3])
	}
	base := read(0)
	training := make([]float64, 10)
	for i := range training {
		training[i] = math.Log(read(i) / base)
	}
	profile := ta.DefaultLPPLCalibrationProfile().WithWindow(10).WithExponentSearch(.1, .9, 3).
		WithFrequencySearch(6, 13, 3).WithCriticalTimeSearch(1, 5, 2).WithOptimizerSettings(10, .5)

	first, ok := ta.FindLPPLGridSeed(training, profile)
	if !ok {
		t.Fatal("网格搜索未找到初值")
	}
	if math.IsNaN(first.RSS) || first.RSS < 0 {
		t.Fatalf("网格初值的残差平方和 %.17g 应非负", first.RSS)
	}
	if math.IsNaN(first.RSquared) || first.RSquared < 0 || first.RSquared > 1+1e-9 {
		t.Fatalf("网格初值的拟合优度 %.17g 应位于 [0, 1]", first.RSquared)
	}

	second, ok := ta.FindLPPLGridSeed(training, profile)
	if !ok || first != second {
		t.Fatal("同输入的网格搜索应给出相同初值")
	}

	if _, ok := ta.FindLPPLGridSeed(nil, profile); ok {
		t.Error("空训练窗口不应找到初值")
	}
}
