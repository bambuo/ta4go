package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
)

// LPPLS 短拟合按合成 LPPLS 曲线验证：固定参数求解保留输入参数且残差
// 有限，精修后残差显著小于网格初值，种子按残差升序且结果可复现，
// 越界参数与样本不足被拒绝。
func lpplsSyntheticLogPrices() []float64 {
	const tc, m, omega, A, B, C1, C2 = 1.05, .5, 10.0, 1.0, -.5, .1, -.05
	prices := make([]float64, 20)
	for i := range prices {
		x := float64(i+1) / 21.0
		dt := tc - x
		f := math.Pow(dt, m)
		prices[i] = A + B*f + C1*f*math.Cos(omega*math.Log(dt)) + C2*f*math.Sin(omega*math.Log(dt))
	}
	return prices
}

func lpplsSyntheticPricesFit(t *testing.T, fit ta.LPPLSShortFit) bool {
	t.Helper()
	return fit.RSS >= 0 && !math.IsNaN(fit.RSS)
}

func TestLPPLSGridSeedsProperties(t *testing.T) {
	prices := lpplsSyntheticLogPrices()
	seeds := ta.LPPLSGridSeeds(prices)
	if len(seeds) != 3 {
		t.Fatalf("种子数为 %d，应为 3", len(seeds))
	}
	for i, seed := range seeds {
		if !lpplsSyntheticPricesFit(t, seed) {
			t.Fatalf("种子 %d 的残差 %.17g 应有限非负", i, seed.RSS)
		}
		if seed.TC < .8 || seed.TC > 1.2 || seed.M < 0 || seed.M > 2 || seed.Omega < 1 || seed.Omega > 50 {
			t.Fatalf("种子 %d 参数越界：%+v", i, seed)
		}
		if i > 0 && seed.RSS < seeds[i-1].RSS {
			t.Fatalf("种子未按残差升序：%g 后出现 %g", seeds[i-1].RSS, seed.RSS)
		}
	}
	if again := ta.LPPLSGridSeeds(prices); len(again) != len(seeds) || again[0] != seeds[0] {
		t.Error("同输入的网格种子应可复现")
	}
	if seeds := ta.LPPLSGridSeeds(prices[:1]); seeds != nil {
		t.Error("单点序列不应产生种子")
	}
}

func TestLPPLSSolveAtFixedParameters(t *testing.T) {
	prices := lpplsSyntheticLogPrices()
	fixed, ok := ta.SolveLPPLSAt(prices, 1.05, .5, 10)
	if !ok {
		t.Fatal("固定参数求解应成功")
	}
	if fixed.TC != 1.05 || fixed.M != .5 || fixed.Omega != 10 {
		t.Errorf("固定参数未被保留：TC=%g M=%g Omega=%g", fixed.TC, fixed.M, fixed.Omega)
	}
	if !lpplsSyntheticPricesFit(t, fixed) {
		t.Errorf("固定拟合的残差 %.17g 应有限非负", fixed.RSS)
	}
	for name, value := range map[string]float64{
		"A": fixed.A, "B": fixed.B, "C1": fixed.C1, "C2": fixed.C2,
	} {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			t.Errorf("固定拟合参数 %s 为 %.17g，应有限", name, value)
		}
	}
	if _, ok := ta.SolveLPPLSAt(prices[:1], 1, .5, 10); ok {
		t.Fatal("不足样本不应求解")
	}
	if _, ok := ta.SolveLPPLSAt(prices, 2, .5, 10); ok {
		t.Fatal("越界临界时间不应求解")
	}
	if _, ok := ta.SolveLPPLSAt(prices, 1, -.1, 10); ok {
		t.Fatal("越界指数不应求解")
	}
	if _, ok := ta.SolveLPPLSAt(prices, 1, .5, 0); ok {
		t.Fatal("越界频率不应求解")
	}
}

func TestLPPLSShortFitRefinesGridSeeds(t *testing.T) {
	prices := lpplsSyntheticLogPrices()
	fit, ok := ta.FitLPPLSShort(prices)
	if !ok {
		t.Fatal("LPPLS-S 精修应成功")
	}
	seeds := ta.LPPLSGridSeeds(prices)
	if len(seeds) == 0 {
		t.Fatal("网格搜索应产生至少一个种子")
	}
	if fit.RSS > seeds[0].RSS {
		t.Errorf("精修残差 %.17g 不应大于最佳网格种子 %.17g", fit.RSS, seeds[0].RSS)
	}
	if fit.RSS >= 1e-9 {
		t.Errorf("可精确表示的合成曲线精修残差 %.17g 应接近零", fit.RSS)
	}
	if again, ok := ta.FitLPPLSShort(prices); !ok || again != fit {
		t.Error("同输入的 LPPLS-S 精修应可复现")
	}
	if _, qualified := fit.Qualify(); qualified {
		// 资格要求参数落在研究区间内；若返回合格则须满足阈值。
		if !(fit.M >= .01 && fit.M <= 1.2 && fit.Omega >= 2 && fit.Omega <= 25 &&
			fit.TC >= .95 && fit.TC <= 1.1 && fit.Oscillations() >= 2.5 && fit.Damping() >= .8) {
			t.Error("合格判定与参数阈值不一致")
		}
	}
	if _, ok := ta.FitLPPLSShort(prices[:1]); ok {
		t.Error("单点序列不应精修成功")
	}
}
