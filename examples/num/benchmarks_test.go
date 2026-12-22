package num_test

import (
	"testing"

	numexamples "github.com/biuware/ta4go/examples/num"
)

// BenchmarkCompareNumTypes 对应 CompareNumTypes 的数值工厂吞吐比较，不计入普通测试运行时间。
func BenchmarkCompareNumTypes(b *testing.B) {
	prices := make([]int, 512)
	for i := range prices {
		prices[i] = 80 + ((i*17+i*i*3)%21+21)%21
	}
	for b.Loop() {
		if _, err := numexamples.RunCompareNumTypes(prices); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkDecimalPrecision 对应 DecimalNumPrecisionPerformanceTest 的精度性能权衡。
func BenchmarkDecimalPrecision(b *testing.B) {
	for _, precision := range []int{8, 12, 16, 24, 32, 48, 64} {
		b.Run(string(rune('0'+precision/10))+string(rune('0'+precision%10)), func(b *testing.B) {
			for b.Loop() {
				if _, err := numexamples.ComputePrecisionSummary(precision); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
