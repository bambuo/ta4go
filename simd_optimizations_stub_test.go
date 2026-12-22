//go:build !goexperiment.simd

package ta

import (
	"math"
	"testing"
)

func TestScalarOptimizationFallbacks(t *testing.T) {
	if got := lpplsSimdLanes(); got != 1 {
		t.Fatalf("默认构建的 LPPLS 分组宽度应为 1，实际为 %d", got)
	}
	if got := drawdownLanes(); got != 1 {
		t.Fatalf("默认构建的回撤模拟 lane 数应为 1，实际为 %d", got)
	}
	times := []float64{0, 0.5, 1}
	logDistances := make([]float64, len(times))
	lpplsFillLogDistances(times, 1.05, logDistances)
	for i, item := range times {
		want := math.Log(math.Max(math.Abs(1.05-item), 1e-9))
		if logDistances[i] != want {
			t.Fatalf("标量 logDistance 不一致：got=%.17g want=%.17g", logDistances[i], want)
		}
	}
	basis := make([]float64, 4*2)
	lpplFillBasis(2, 5.2, 0.5, 8, basis)
	for i := 0; i < 2; i++ {
		dt := 5.2 - float64(i)
		power := math.Pow(dt, 0.5)
		logDt := math.Log(dt)
		want := []float64{1, power, power * math.Cos(8*logDt), power * math.Sin(8*logDt)}
		for j := range 4 {
			if basis[i*4+j] != want[j] {
				t.Fatalf("标量基函数不一致：got=%.17g want=%.17g", basis[i*4+j], want[j])
			}
		}
	}
}
