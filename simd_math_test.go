//go:build goexperiment.simd

package ta

import (
	"math"
	"math/rand"
	"simd"
	"testing"
)

func simdVecTestMaxULP(t *testing.T, name string, xs []float64, got, want []float64, allowUlps int) {
	t.Helper()
	maxUlps := 0
	for i := range xs {
		if math.IsNaN(want[i]) && math.IsNaN(got[i]) {
			continue
		}
		if want[i] == got[i] {
			continue
		}
		g, w := math.Float64bits(got[i]), math.Float64bits(want[i])
		if g>>63 != w>>63 {
			t.Fatalf("%s x=%.17g 符号不一致: got=%v want=%v", name, xs[i], got[i], want[i])
		}
		diff := int64(g) - int64(w)
		if diff < 0 {
			diff = -diff
		}
		if int(diff) > maxUlps {
			maxUlps = int(diff)
		}
		if int(diff) > allowUlps {
			t.Fatalf("%s x=%.17g 误差 %d ulp: got=%x(%v) want=%x(%v)", name, xs[i], diff, g, got[i], w, want[i])
		}
	}
	t.Logf("%s 最大误差 %d ulp（样本 %d）", name, maxUlps, len(xs))
}

func TestSimdVecMathAccuracy(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	lanes := simd.BroadcastFloat64s(1).Len()
	n := 4096 * lanes
	xs := make([]float64, n)
	for i := range xs {
		xs[i] = math.Exp(rng.Float64()*120 - 60)
	}
	out := make([]float64, n)
	for base := 0; base < n; base += lanes {
		simdVecLogPositive(simd.LoadFloat64s(xs[base:])).Store(out[base:])
	}
	want := make([]float64, n)
	for i, x := range xs {
		want[i] = math.Log(x)
	}
	simdVecTestMaxULP(t, "log", xs, out, want, 2)

	for i := range xs {
		xs[i] = rng.Float64()*1600 - 800
	}
	for base := 0; base < n; base += lanes {
		simdVecExp(simd.LoadFloat64s(xs[base:])).Store(out[base:])
	}
	for i, x := range xs {
		want[i] = math.Exp(x)
	}
	simdVecTestMaxULP(t, "exp", xs, out, want, 2)

	for i := range xs {
		xs[i] = (rng.Float64()*2 - 1) * 2000
	}
	sinOut := make([]float64, n)
	cosOut := make([]float64, n)
	for base := 0; base < n; base += lanes {
		s, c := simdVecSinCos(simd.LoadFloat64s(xs[base:]))
		s.Store(sinOut[base:])
		c.Store(cosOut[base:])
	}
	sinWant := make([]float64, n)
	cosWant := make([]float64, n)
	for i, x := range xs {
		sinWant[i] = math.Sin(x)
		cosWant[i] = math.Cos(x)
	}
	simdVecTestMaxULP(t, "sin", xs, sinOut, sinWant, 2)
	simdVecTestMaxULP(t, "cos", xs, cosOut, cosWant, 2)

	// 特殊值
	specials := []float64{0, math.Copysign(0, -1), math.Inf(1), math.Inf(-1), math.NaN(), 1, -1, 700, -700, 709.78, 709.79, -745.13, -745.14, 1e-300, 1e300}
	for base := 0; base < len(specials); base += lanes {
		batch := make([]float64, lanes)
		copy(batch, specials[base:])
		e := make([]float64, lanes)
		simdVecExp(simd.LoadFloat64s(batch)).Store(e)
		for j := range e {
			w := math.Exp(batch[j])
			if math.IsNaN(w) {
				if !math.IsNaN(e[j]) {
					t.Fatalf("exp 特殊值不一致 x=%v got=%v want=%v", batch[j], e[j], w)
				}
			} else if e[j] != w {
				t.Fatalf("exp 特殊值不一致 x=%v got=%v want=%v", batch[j], e[j], w)
			}
		}
	}
	t.Logf("exp 特殊值测试完成")
}
