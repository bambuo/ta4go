package num

import "math"

import "testing"

func TestPrecision(t *testing.T) {
	for _, tc := range []struct{ a, b, want string }{
		{"1", "3", "0.3333333333333333"},
		{"999999999999999", "7", "142857142857142.7"},
		{"1", "999999999999999", "1.000000000000001E-15"},
		{"3.141592653589793", "999999999999999", "3.141592653589796E-15"},
		{"-1", "6", "-0.1666666666666667"},
		{"1.2345678901234565", "1", "1.234567890123457"},
		{"-12345678901234565", "1", "-1.234567890123457E+16"},
		{"1e-23", "7", "1.428571428571429E-24"},
		{"1e20", "3", "3.333333333333333E+19"},
		{"0", "5", "0"}, {"1", "0", "NaN"}, {"NaN", "3", "NaN"}, {"2", "NaN", "NaN"},
	} {
		a, err := Parse(tc.a)
		if err != nil {
			t.Fatal("执行失败", err)
		}
		b, err := Parse(tc.b)
		if err != nil {
			t.Fatal("执行失败", err)
		}
		if got := a.Div(b).String(); got != tc.want {
			t.Errorf("%s / %s = %s，预期为 %s", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestDivisionScalePrecision(t *testing.T) {
	for _, tc := range []struct{ a, b, want string }{
		{"20.0", "50.0", "0.4"}, {"1.00", "2.0", "0.5"}, {"1.00", "2", "0.50"},
		{"1", "3", "0.3333333333333333"}, {"100", "50", "2"}, {"0.000001", "2", "5E-7"},
		{"1000", "2", "500"}, {"1", "40", "0.025"}, {"1", "4000", "0.00025"},
		{"1", "7", "0.1428571428571429"}, {"0.00", "2.0", "0.0"}, {"0", "2.0", "0E+1"},
	} {
		a, err := Parse(tc.a)
		if err != nil {
			t.Fatal(err)
		}
		b, err := Parse(tc.b)
		if err != nil {
			t.Fatal(err)
		}
		if got := a.Div(b).String(); got != tc.want {
			t.Fatalf("%s / %s 的标度文本为 %s，预期为 %s", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestMultiplicationRoundingCarryPrecision(t *testing.T) {
	a, err := ParsePrecision("1000000000000000000000000000000.001", 34)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParsePrecision("0.9999999999999999999999999999999990", 34)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := a.Mul(b).String(), "1000000000000000000000000000000.000"; got != want {
		t.Fatalf("乘法进位后的标度文本为 %s，预期为 %s", got, want)
	}
}

func TestSqrtScalePrecision(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"0.00040", "0.02"}, {"0.0004", "0.02"}, {"0.0009", "0.03"},
		{"0.0016", "0.04"}, {"4.00", "2.0"}, {"4.0", "2"}, {"2", "1.414213562373095"},
		{"2.00", "1.414213562373095"}, {"1E-5", "0.003162277660168379"},
		{"1E-4", "0.01"}, {"123.4500", "11.11080555135405"}, {"0.00", "0"},
	} {
		value, err := Parse(tc.input)
		if err != nil {
			t.Fatal("解析失败", tc.input, err)
		}
		if got := value.Sqrt().String(); got != tc.want {
			t.Errorf("%s 的平方根文本为 %s，预期为 %s", tc.input, got, tc.want)
		}
	}
}

func TestSpecialValues(t *testing.T) {
	if _, err := Parse("bad"); err == nil {
		t.Error("错误接受了无效十进制数")
	}
	n := NaN()
	if n.Equal(n) || n.Less(Int(1)) || n.IsZero() {
		t.Error("NaN 比较结果错误")
	}
	for _, v := range []Num{n.Add(Int(1)), Int(1).Sub(n), n.Mul(Int(0)), n.Abs()} {
		if !v.IsNaN() {
			t.Error(v)
		}
	}
	if !(Num{}).Equal(Int(0)) {
		t.Error("零值错误")
	}
}

func TestNumericContexts(t *testing.T) {
	if _, err := ParsePrecision("2", 0); err == nil {
		t.Fatal("错误接受了零精度")
	}
	for _, digits := range []int32{8, 16, 34} {
		a, err := ParsePrecision("2.25", digits)
		if err != nil {
			t.Fatal("创建数值失败", err)
		}
		if a.Sqrt().String() != "1.5" || a.Precision() != digits || a.FromFloat(0.5).Precision() != digits {
			t.Fatal("运算未保留精度", digits)
		}
		if !a.Floor().Equal(Int(2)) || !a.Ceil().Equal(Int(3)) || !a.Rem(Int(2)).Equal(a.FromFloat(.25)) {
			t.Fatal("十进制取整或取余错误")
		}
	}
	a, b := Double(.25), Double(.5)
	if !a.Min(b).Equal(a) || !a.Max(b).Equal(b) || !a.Negate().Abs().Equal(a) || a.Float64() != .25 {
		t.Fatal("浮点比较错误")
	}
	if !a.Add(b).Equal(Double(.75)) || !b.Sub(a).Equal(a) || !a.Mul(b).Equal(Double(.125)) || !a.Div(b).Equal(b) {
		t.Fatal("浮点运算错误")
	}
	if !a.Sqrt().Equal(b) || !b.Rem(a).IsZero() || !a.Ceil().Equal(Int(1)) || !a.Floor().IsZero() {
		t.Fatal("浮点取整或开方错误")
	}
	for _, v := range []Num{NaN().Min(a), a.Max(NaN()), Int(-1).Sqrt(), a.Rem(Int(0)), a.Div(Int(0))} {
		if !v.IsNaN() {
			t.Fatal("预期结果为 NaN", v)
		}
	}
}

func TestCanonicalStringFormatting(t *testing.T) {
	for input, want := range map[string]string{
		"100.0": "100.0", "1.2300": "1.2300", "0": "0", "0.000000": "0.000000",
		"0.000001": "0.000001", "0.0000001": "1E-7", "-0.0000001": "-1E-7",
		"1.23e3": "1.23E+3", "1e3": "1E+3", "0.0000000": "0E-7",
	} {
		value, err := Parse(input)
		if err != nil {
			t.Fatal("解析失败", input, err)
		}
		if got := value.String(); got != want {
			t.Fatalf("%s 的格式化文本为 %s，预期为 %s", input, got, want)
		}
	}
	for input, want := range map[float64]string{
		1: "1.0", 0.001: "0.001", 1e-4: "1.0E-4", 1e7: "1.0E7",
		-12.5: "-12.5", 1234567: "1234567.0", 12345678: "1.2345678E7",
	} {
		if got := Double(input).String(); got != want {
			t.Fatalf("浮点数 %v 的格式化文本为 %s，预期为 %s", input, got, want)
		}
	}
	if got := Double(math.Copysign(0, -1)).String(); got != "-0.0" {
		t.Fatalf("负零的格式化文本为 %s，预期为 -0.0", got)
	}
}
