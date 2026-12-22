package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
)

// LPPLS 标定配置与拟合按结构校验与闭式计算验证：配置约束与链式修改、
// 无效拟合状态、拟合参数诊断、拟合价格闭式公式与预计算序列投影。
func TestLPPLCalibrationProfileStructure(t *testing.T) {
	defaultProfile := ta.DefaultLPPLCalibrationProfile()
	valid := func(p ta.LPPLCalibrationProfile) {
		t.Helper()
		if p.Window < 5 || p.MinM <= 0 || p.MaxM <= p.MinM || p.MSteps < 1 ||
			p.MinOmega <= 0 || p.MaxOmega <= p.MinOmega || p.OmegaSteps < 1 ||
			p.MinCriticalOffset < 1 || p.MaxCriticalOffset < p.MinCriticalOffset || p.CriticalOffsetStep < 1 ||
			p.MaxEvaluations < 1 || p.MinRSquared <= 0 || p.MinRSquared > 1 {
			t.Fatalf("LPPLS 配置不满足约束：%+v", p)
		}
	}
	valid(defaultProfile)
	custom := defaultProfile.WithWindow(10).WithExponentSearch(.05, .95, 7).WithFrequencySearch(5.5, 12.5, 6).
		WithCriticalTimeSearch(2, 24, 4).WithOptimizerSettings(80, .8)
	valid(custom)
	if custom.Window != 10 || custom.MinM != .05 || custom.MaxM != .95 || custom.MSteps != 7 ||
		custom.MinOmega != 5.5 || custom.MaxOmega != 12.5 || custom.OmegaSteps != 6 ||
		custom.MinCriticalOffset != 2 || custom.MaxCriticalOffset != 24 || custom.CriticalOffsetStep != 4 ||
		custom.MaxEvaluations != 80 || custom.MinRSquared != .8 {
		t.Fatalf("链式修改后的配置字段不符：%+v", custom)
	}
	if defaultProfile.Window != ta.DefaultLPPLCalibrationProfile().Window {
		t.Error("链式修改不应改变原始配置")
	}
	windowed := defaultProfile.WithWindow(10)
	if good, err := ta.NewLPPLFit(10, ta.LPPLValid, 2, .8, .4, -.2, 15.2, .5, 8, 20, math.Sqrt(2), .9, 5, 42, 4, .3, 1, .3); err != nil {
		t.Fatal(err)
	} else if !good.IsConverged() || !good.IsQualified(windowed) || good.IsQualified(defaultProfile) {
		t.Fatalf("拟合合格判定不符：%+v", good)
	}
}

func TestLPPLFitStatusAndProjections(t *testing.T) {
	defaultProfile := ta.DefaultLPPLCalibrationProfile()
	bad, err := ta.InvalidLPPLFit(3, ta.LPPLInsufficientData)
	if err != nil || bad.IsConverged() || bad.IsQualified(defaultProfile) || !math.IsNaN(bad.FittedLogPriceAt(2)) {
		t.Fatalf("无效拟合状态不符：%+v，错误 %v", bad, err)
	}
	good, err := ta.NewLPPLFit(10, ta.LPPLValid, 2, .8, .4, -.2, 15.2, .5, 8, 20, math.Sqrt(2), .9, 5, 42, 4, .3, 1, .3)
	if err != nil {
		t.Fatal(err)
	}
	if !good.IsConverged() || good.Status != ta.LPPLValid || good.CriticalOffset != 5 ||
		good.Evaluations != 42 || good.Window != 10 {
		t.Fatalf("拟合元数据不符：%+v", good)
	}
	// 闭式拟合价格公式：A + B·dt^m + C1·dt^m·cos(ω·ln dt) + C2·dt^m·sin(ω·ln dt)。
	const probe = 12.5
	dt := 15.2 - probe
	power := math.Pow(dt, .5)
	expected := 2 + .8*power + .4*power*math.Cos(8*math.Log(dt)) + (-.2)*power*math.Sin(8*math.Log(dt))
	if got := good.FittedLogPriceAt(probe); math.Abs(got-expected) > 1e-12 {
		t.Errorf("拟合价格 %.17g，闭式期望 %.17g", got, expected)
	}
	if !math.IsNaN(good.FittedLogPriceAt(15.2)) {
		t.Error("临界时间处拟合价格应为 NaN")
	}
	if !math.IsNaN(good.FittedLogPriceAt(16)) {
		t.Error("临界时间之后拟合价格应为 NaN")
	}

	s, _ := reference(t, "varied", 128)
	profile := defaultProfile.WithWindow(10)
	fits := make([]ta.LPPLFit, s.Len())
	for i := range fits {
		fits[i], _ = ta.InvalidLPPLFit(3, ta.LPPLInsufficientData)
	}
	fits[2] = good
	projection := ta.NewLPPLPrecomputedFits(s, 2, profile, fits)
	if projection.UnstableBars() != 2 || projection.Value(2) != good {
		t.Fatal("LPPLS 预计算拟合元数据不符")
	}
	residual, predicted := projection.Residual(), projection.PredictedLogPrice()
	for i := range s.Len() {
		if i < 2 || i == 3 {
			if !residual.Value(i).IsNaN() || !predicted.Value(i).IsNaN() {
				t.Fatalf("第 %d 根不合格拟合应返回 NaN", i)
			}
		} else if i == 2 {
			if math.Abs(residual.Value(i).Float64()-.3) > 1e-15 || math.Abs(predicted.Value(i).Float64()-4) > 1e-15 {
				t.Fatalf("第 %d 根拟合投影为 %s/%s", i, residual.Value(i), predicted.Value(i))
			}
		}
	}
}

func TestLPPLCalibrationAndFitValidation(t *testing.T) {
	invalidProfiles := []func() (ta.LPPLCalibrationProfile, error){
		func() (ta.LPPLCalibrationProfile, error) {
			return ta.NewLPPLCalibrationProfile(4, .1, .9, 5, 6, 13, 8, 1, 60, 5, 120, .75)
		},
		func() (ta.LPPLCalibrationProfile, error) {
			return ta.NewLPPLCalibrationProfile(10, 0, .9, 5, 6, 13, 8, 1, 60, 5, 120, .75)
		},
		func() (ta.LPPLCalibrationProfile, error) {
			return ta.NewLPPLCalibrationProfile(10, .1, 1, 5, 6, 13, 8, 1, 60, 5, 120, .75)
		},
		func() (ta.LPPLCalibrationProfile, error) {
			return ta.NewLPPLCalibrationProfile(10, .1, .9, 5, 6, 13, 8, 0, 60, 5, 120, .75)
		},
		func() (ta.LPPLCalibrationProfile, error) {
			return ta.NewLPPLCalibrationProfile(200000, .1, .9, 5, 6, 13, 8, 1, 60, 5, 120, .75)
		},
		func() (ta.LPPLCalibrationProfile, error) {
			return ta.NewLPPLCalibrationProfile(10, .1, .9, 5, 6, 13, 8, 1, 60, 5, 10001, .75)
		},
		func() (ta.LPPLCalibrationProfile, error) {
			return ta.NewLPPLCalibrationProfile(10, .1, .9, 5, 6, 13, 8, 1, 60, 5, 120, 1.1)
		},
	}
	for i, run := range invalidProfiles {
		if _, err := run(); err == nil {
			t.Fatalf("应拒绝非法 LPPLS 配置 %d", i)
		}
	}
	nan := math.NaN()
	invalidFits := []func() (ta.LPPLFit, error){
		func() (ta.LPPLFit, error) {
			return ta.NewLPPLFit(4, ta.LPPLValid, 1, 1, 1, 1, 6, .5, 8, 1, 1, .8, 2, 1, 1, 0, 1, 0)
		},
		func() (ta.LPPLFit, error) {
			return ta.NewLPPLFit(10, ta.LPPLValid, nan, 1, 1, 1, 16, .5, 8, 1, 1, .8, 6, 1, 1, 0, 1, 0)
		},
		func() (ta.LPPLFit, error) {
			return ta.NewLPPLFit(10, ta.LPPLValid, 1, 1, 1, 1, 16, .5, 8, 1, 2, .8, 6, 1, 1, 0, 1, 0)
		},
		func() (ta.LPPLFit, error) {
			return ta.NewLPPLFit(10, ta.LPPLValid, 1, 1, 1, 1, 16, .5, 8, 1, 1, .8, 5, 1, 1, 0, 1, 0)
		},
	}
	for i, run := range invalidFits {
		if _, err := run(); err == nil {
			t.Fatalf("应拒绝诊断不一致的 LPPLS 拟合 %d", i)
		}
	}
}
