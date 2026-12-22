package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
)

// LPPL 拟合序列按性质验证：预热与元数据、拟合质量字段的有界性、
// 残差指标与拟合对象一致、同配置重建可复现。
func TestLPPLSeriesProperties(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	profile := ta.DefaultLPPLCalibrationProfile().WithWindow(10).WithExponentSearch(.1, .9, 3).
		WithFrequencySearch(6, 13, 3).WithCriticalTimeSearch(1, 5, 2).WithOptimizerSettings(120, .5)
	series := ta.NewSeriesLPPLFits(s, profile)
	if series.UnstableBars() != 10 {
		t.Fatalf("LPPLS 序列预热为 %d，应为 10", series.UnstableBars())
	}
	if series.Profile() != profile {
		t.Fatal("LPPLS 序列应保留标定配置")
	}
	residual := series.Residual()
	convergedSeen := false
	for i := range s.Len() {
		fit := series.Value(i)
		if fit.RSS < 0 || fit.RMS < 0 {
			t.Fatalf("第 %d 根的残差平方和或均方根为负", i)
		}
		if !math.IsNaN(fit.RSquared) && (fit.RSquared < 0 || fit.RSquared > 1+1e-9) {
			t.Fatalf("第 %d 根的拟合优度 %.17g 应位于 [0, 1]", i, fit.RSquared)
		}
		if !math.IsNaN(fit.CriticalTime) && (fit.CriticalTime < 0 || fit.CriticalTime > float64(s.Len())+10) {
			t.Fatalf("第 %d 根的临界时间 %.17g 超出合理范围", i, fit.CriticalTime)
		}
		if fit.IsConverged() {
			convergedSeen = true
			// 残差指标只在满足资格条件时输出，且与拟合的归一化残差一致。
			if fit.IsQualified(profile) {
				if math.IsNaN(residual.Value(i).Float64()) {
					t.Fatalf("第 %d 根合格拟合的残差指标不应为 NaN", i)
				}
				if math.Abs(residual.Value(i).Float64()-fit.NormalizedResidual) > 1e-12 {
					t.Fatalf("第 %d 根的残差指标与归一化残差不一致", i)
				}
			}
		}
	}
	if !convergedSeen {
		t.Fatal("参照行情上应至少出现一次收敛拟合")
	}

	again := ta.NewSeriesLPPLFits(s, profile)
	for i := range s.Len() {
		left, right := series.Value(i), again.Value(i)
		if left.Status != right.Status || left.Window != right.Window || left.Evaluations != right.Evaluations {
			t.Fatalf("第 %d 根的同配置拟合不可复现", i)
		}
		if left.Status == ta.LPPLFitStatus(1) && left.A != right.A {
			t.Fatalf("第 %d 根的收敛参数不可复现", i)
		}
	}
}
