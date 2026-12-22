package num

import (
	"math"
	"testing"
)

// 覆盖十进制数的整数幂与小数幂两条计算路径。
func TestPowerValues(t *testing.T) {
	for _, tc := range []struct{ x, y, power, integer string }{
		{"1.234567890123456", "7", "4.371241899268706", "4.371241899268706"},
		{"-2", "-3", "-0.1250", "-0.125"}, {"0", "-1", "NaN", "NaN"}, {"0", "0", "1.0", "1"},
		{"0", "0.5", "0.0", "1"}, {"4", "-0.5", "0.5", "1"}, {"-4", "0.5", "NaN", "1"},
		{"0.5135135135135135", "1.5", "0.3679830505298673", "0.5135135135135135"},
		{"0.1234567890123456", "-7", "2287679.389619908", "2287679.389619908"},
		{"2", "1000000000", "NaN", "NaN"},
		{"3.141592653589793", "21", "27551631842.87325", "27551631842.87325"},
	} {
		x, err := Parse(tc.x)
		if err != nil {
			t.Fatal("底数解析失败", err)
		}
		y, err := Parse(tc.y)
		if err != nil {
			t.Fatal("指数解析失败", err)
		}
		if got := x.Pow(y).String(); got != tc.power {
			t.Errorf("%s 的 %s 次幂得到 %s，预期 %s", x, y, got, tc.power)
		}
		if got := x.PowInt(int(y.Float64())).String(); got != tc.integer {
			t.Errorf("%s 的整数幂得到 %s，预期 %s", x, got, tc.integer)
		}
	}
}
func TestPowerBoundaries(t *testing.T) {
	if !Double(2).PowInt(-1).Equal(Double(.5)) || !Double(4).Pow(Double(.5)).Equal(Int(2)) || !Int(4).Pow(Double(.5)).Equal(Int(2)) {
		t.Error("浮点幂结果不符")
	}
	small, err := ParsePrecision("2", 1)
	if err != nil {
		t.Fatal("构造数值失败", err)
	}
	for _, v := range []Num{NaN().PowInt(1), Int(2).Pow(NaN()), small.PowInt(11), Int(0).Pow(Double(-.5))} {
		if !v.IsNaN() {
			t.Errorf("预期无效幂返回 NaN，得到 %s", v)
		}
	}
}

// 小数幂按解析性质验证：与 math.Pow 近似一致、有限范围内无 NaN/Inf、边界语义稳定。
func TestFractionalPowerProperties(t *testing.T) {
	xs := []float64{.5, 1, 1.5, 2, 2.718281828459045, 3.141592653589793, 10, 1e-9, 1e9}
	ys := []float64{-.75, -.5, -.25, .25, .5, .75, 1.5, 2.5, 7}
	for _, x := range xs {
		for _, y := range ys {
			got := fractionalPower(x, y)
			want := math.Pow(x, y)
			if math.IsNaN(got) || math.IsInf(got, 0) {
				t.Fatalf("fractionalPower(%g,%g) 非有限：%g", x, y, got)
			}
			tolerance := 1e-12 * math.Max(1, math.Abs(want))
			if math.Abs(got-want) > tolerance {
				t.Fatalf("fractionalPower(%g,%g)=%g，与 math.Pow=%g 偏差过大", x, y, got, want)
			}
			if again := fractionalPower(x, y); again != got {
				t.Fatalf("fractionalPower(%g,%g) 不可复现", x, y)
			}
		}
	}
	for _, tc := range []struct{ x, y, want float64 }{
		{0, 0, 1}, {0, 1, 0}, {1, 1e9, 1}, {4, 0, 1}, {2, .5, math.Sqrt2},
	} {
		if got := fractionalPower(tc.x, tc.y); got != tc.want {
			t.Fatalf("边界 fractionalPower(%g,%g)=%g，预期 %g", tc.x, tc.y, got, tc.want)
		}
	}
	if got := fractionalPower(-4, .5); !math.IsNaN(got) {
		t.Fatalf("负数开方应为 NaN，得到 %g", got)
	}
}
