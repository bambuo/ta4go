package ta_test

import (
	"strconv"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func TestElliottSplittableRandomSequence(t *testing.T) {
	r := ta.NewElliottSplittableRandom(-987654321)
	for i, want := range []int64{-8207729577696087843, -8091861440979982432, 7060959230344786715, 5506150973217306149} {
		if got := r.NextLong(); got != want {
			t.Fatalf("NextLong %d = %d，预期 %d", i, got, want)
		}
	}
	alphaGaussian := ta.NewElliottSplittableRandom(42)
	for i, want := range []string{"-0.7171651812264004", "1.026760016036332", "1.0366872928889295", "0.9597335727977285", "0.04410488558367284", "-0.7950889192926069"} {
		if got := num.Double(alphaGaussian.NextGaussian()).String(); got != want {
			t.Fatalf("NextGaussian %d = %s，预期 %s", i, got, want)
		}
	}
	alphaDouble := ta.NewElliottSplittableRandom(42)
	for i, want := range []string{"0.7415648787718233", "0.1599103928769201", "0.27860113025513866", "0.34419071652363753"} {
		if got := strconv.FormatFloat(alphaDouble.NextDouble(), 'g', -1, 64); got != want {
			t.Fatalf("NextDouble %d = %s，预期 %s", i, got, want)
		}
	}
}
