package ta

import (
	"math"
	"testing"
)

// 自有数学内核按属性断言验证：快速对数与 log1p 对照标准库保持高精度，
// logGamma 对照 math.Lgamma，正态分位数函数对照已知分位数值与对称性。
// 无效输入保持约定的非数值传播。

func TestForecastFastLogMatchesMathLog(t *testing.T) {
	inputs := []float64{1e-8, 0.001, 0.25, 0.5, 1, 1.5, 2.718281828459045, 10, 123.456, 1e6, 1e12}
	for _, x := range inputs {
		got, want := forecastFastLog(x), math.Log(x)
		if math.Abs(got-want) > 1e-12*math.Max(math.Abs(want), 1e-300) {
			t.Errorf("forecastFastLog(%g) = %.17g，与 math.Log 的 %.17g 偏差超过 1e-12", x, got, want)
		}
	}
}

func TestForecastFastLogInvalidInputs(t *testing.T) {
	if got := forecastFastLog(0); !math.IsInf(got, -1) {
		t.Errorf("forecastFastLog(0) = %v，应为 -Inf", got)
	}
	if got := forecastFastLog(-1); !math.IsNaN(got) {
		t.Errorf("forecastFastLog(-1) = %v，应为 NaN", got)
	}
	if got := forecastFastLog(math.Inf(1)); !math.IsInf(got, 1) {
		t.Errorf("forecastFastLog(+Inf) = %v，应为 +Inf", got)
	}
}

func TestForecastFastLog1pMatchesMathLog1p(t *testing.T) {
	inputs := []float64{-0.999, -0.5, -1e-8, 0, 1e-12, 0.5, 2, 1e6}
	for _, x := range inputs {
		got, want := forecastFastLog1p(x), math.Log1p(x)
		if math.Abs(got-want) > 1e-12*math.Max(math.Abs(want), 1e-300) {
			t.Errorf("forecastFastLog1p(%g) = %.17g，与 math.Log1p 的 %.17g 偏差超过 1e-12", x, got, want)
		}
	}
	if got := forecastFastLog1p(-1); !math.IsInf(got, -1) {
		t.Errorf("forecastFastLog1p(-1) = %v，应为 -Inf", got)
	}
}

func TestForecastGammaLogMatchesLgamma(t *testing.T) {
	inputs := []float64{1e-4, 0.1, 0.5, 1, 1.5, 2, 2.5, 8.5, 42, 171.6}
	for _, x := range inputs {
		want, _ := math.Lgamma(x)
		got := forecastGammaLog(x)
		tolerance := 1e-12 * math.Max(math.Max(math.Abs(got), math.Abs(want)), 1)
		if math.Abs(got-want) > tolerance {
			t.Errorf("forecastGammaLog(%g) = %.17g，与 math.Lgamma 的 %.17g 偏差超过 1e-12", x, got, want)
		}
	}
	for _, x := range []float64{0, -0.5, -1, math.NaN()} {
		if got := forecastGammaLog(x); !math.IsNaN(got) {
			t.Errorf("forecastGammaLog(%v) = %v，应为 NaN", x, got)
		}
	}
}

func TestNormalInverseQuantiles(t *testing.T) {
	cases := []struct {
		probability float64
		want        float64
	}{
		{0.5, 0},
		{0.975, 1.9599639845400545},
		{0.95, 1.6448536269514729},
		{0.05, -1.6448536269514729},
		{0.0001, -3.719016485455709},
	}
	for _, tc := range cases {
		got := normalInverse(tc.probability)
		if math.Abs(got-tc.want) > 1e-12 {
			t.Errorf("normalInverse(%g) = %.17g，应为 %.17g", tc.probability, got, tc.want)
		}
	}
}

func TestNormalInverseSymmetryAndBounds(t *testing.T) {
	for _, p := range []float64{0.01, 0.1, 0.37, 0.5, 0.73, 0.99} {
		left, right := normalInverse(p), normalInverse(1-p)
		if math.Abs(left+right) > 1e-12 {
			t.Errorf("normalInverse(%g) + normalInverse(%g) = %.17g，应接近 0", p, 1-p, left+right)
		}
	}
	if got := normalInverse(0); !math.IsInf(got, -1) {
		t.Errorf("normalInverse(0) = %v，应为 -Inf", got)
	}
	if got := normalInverse(1); !math.IsInf(got, 1) {
		t.Errorf("normalInverse(1) = %v，应为 +Inf", got)
	}
}
