package num

import (
	"strconv"
	"testing"
)

func TestLogExpValues(t *testing.T) {
	for _, tc := range []struct{ input, log, exp, binary string }{
		{"0", "NaN", "1", ""}, {"-1", "NaN", "0.3678794411714424", ""},
		{"1", "0", "2.718281828459046", "0x0p0"},
		{"0.1234567890123456", "-2.091864070678394", "1.131401114526200", "-0x1.0bc233ad9edd8p1"},
		{"1.000000000000001", "9.99999999999999E-16", "2.718281828459048", "0x1.3fffffffffffdp-50"},
		{"2", "0.6931471805599450", "7.389056098930649", "0x1.62e42fefa39efp-1"},
		{"10", "2.302585092994045", "22026.46579480673", "0x1.26bb1bbb55516p1"},
		{"0.01", "-4.605170185988090", "1.010050167084168", "-0x1.26bb1bbb55515p2"},
		{"-5.4", "NaN", "0.004516580942606124", ""},
		{"0.5", "-0.6931471805599453", "1.648721270700128", "-0x1.62e42fefa39efp-1"},
		{"4.4", "1.481604540924216", "81.45086866496809", "0x1.7b4a6f68dfe5cp0"},
		{"1.33", "0.2851789422336624", "3.781043387568778", "0x1.2405f2d99b16ap-2"},
		{"1.51", "0.4121096508268330", "4.526730794314252", "0x1.a6001282ab3d9p-2"},
	} {
		x, err := Parse(tc.input)
		if err != nil {
			t.Fatal("输入解析失败", err)
		}
		if got := x.Log().String(); got != tc.log {
			t.Errorf("%s 的对数为 %s，预期为 %s", x, got, tc.log)
		}
		if got := x.Exp().String(); got != tc.exp {
			t.Errorf("%s 的指数为 %s，预期为 %s", x, got, tc.exp)
		}
		if tc.binary != "" {
			expected, err := strconv.ParseFloat(tc.binary, 64)
			if err != nil {
				t.Fatal("解析浮点基准失败", err)
			}
			if got := Double(x.Float64()).Log(); got.Float64() != expected {
				t.Errorf("%s 的浮点对数为 %x，预期为 %x", x, got.Float64(), expected)
			}
		}
	}
}
