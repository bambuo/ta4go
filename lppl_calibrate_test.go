package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
)

// LPPLS 标定按合成曲线的恢复性与诊断一致性验证：标定状态有效、残差诊断
// 自洽、结果可复现、不足样本与非有限输入返回约定的无效状态。
func lpplCalibrationSyntheticLogPrices() ([]float64, float64) {
	const tc, m, omega, A, B, C1, C2 = 1.05, .5, 8.0, -.1, -.2, .006, .003
	train := make([]float64, 10)
	for i := range train {
		x := float64(i) / 15.0
		dt := tc - x
		power := math.Pow(dt, m)
		train[i] = A + B*power + C1*power*math.Cos(omega*math.Log(dt)) + C2*power*math.Sin(omega*math.Log(dt))
	}
	evaluation := 0.0
	{
		x := 10.0 / 15.0
		dt := tc - x
		power := math.Pow(dt, m)
		evaluation = A + B*power + C1*power*math.Cos(omega*math.Log(dt)) + C2*power*math.Sin(omega*math.Log(dt))
	}
	return train, evaluation
}

func TestLPPLCalibratedFitProperties(t *testing.T) {
	training, evaluation := lpplCalibrationSyntheticLogPrices()
	profile := ta.DefaultLPPLCalibrationProfile().WithWindow(10).WithExponentSearch(.1, .9, 3).
		WithFrequencySearch(6, 13, 3).WithCriticalTimeSearch(1, 5, 2).WithOptimizerSettings(120, .5)
	fit, err := ta.CalibrateLPPLFit(training, evaluation, profile)
	if err != nil {
		t.Fatalf("标定失败：%v", err)
	}
	if fit.Status != ta.LPPLValid {
		t.Fatalf("合成 LPPLS 曲线的标定状态为 %v，应为有效", fit.Status)
	}
	if fit.Window != 10 {
		t.Errorf("窗口为 %d，应为 10", fit.Window)
	}
	if fit.RSS < 0 || math.IsNaN(fit.RMS) || math.IsNaN(fit.RSquared) {
		t.Fatalf("残差诊断无效：%+v", fit)
	}
	if math.Abs(fit.RMS-math.Sqrt(fit.RSS/float64(fit.Window))) > 1e-9*math.Max(1, math.Abs(fit.RMS)) {
		t.Errorf("均方根残差 %.17g 与残差平方和 %.17g 不一致", fit.RMS, fit.RSS)
	}
	if fit.RSquared < 0 || fit.RSquared > 1+1e-9 {
		t.Errorf("拟合优度 %.17g 超出 [0,1]", fit.RSquared)
	}
	if fit.CriticalOffset < 1 || fit.CriticalOffset != int(math.Floor(fit.CriticalTime-float64(fit.Window)+.5)) {
		t.Errorf("临界偏移 %d 与临界时间 %g 不一致", fit.CriticalOffset, fit.CriticalTime)
	}
	if fit.NormalizedResidual < -1-1e-9 || fit.NormalizedResidual > 1+1e-9 {
		t.Errorf("归一化残差 %.17g 超出 [-1,1]", fit.NormalizedResidual)
	}
	// 合成曲线的标定应给出较小的均方根残差。
	if fit.RMS > 0.05 {
		t.Errorf("合成 LPPLS 曲线的均方根残差 %.17g 应较小", fit.RMS)
	}
	again, err := ta.CalibrateLPPLFit(training, evaluation, profile)
	if err != nil || again != fit {
		t.Error("同输入标定应可复现")
	}

	if short, err := ta.CalibrateLPPLFit(training[:4], evaluation, profile); err != nil || short.Status != ta.LPPLInsufficientData || short.Window != 4 {
		t.Fatalf("短训练窗口状态不符：%+v，错误 %v", short, err)
	}
	if invalid, err := ta.CalibrateLPPLFit(training, math.NaN(), profile); err != nil || invalid.Status != ta.LPPLInvalidInput {
		t.Fatalf("非有限评估值状态不符：%+v，错误 %v", invalid, err)
	}
	broken := append([]float64(nil), training...)
	broken[3] = math.Inf(1)
	if invalid, err := ta.CalibrateLPPLFit(broken, evaluation, profile); err != nil || invalid.Status != ta.LPPLInvalidInput {
		t.Fatalf("非有限训练值状态不符：%+v，错误 %v", invalid, err)
	}
}
