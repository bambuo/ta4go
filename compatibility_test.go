package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
)

func TestCompatibilityAliasesMatchCoreIndicators(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	k := ta.StochasticOscillatorKWith(s.Close(), s.High(), s.Low(), 5)
	d := ta.StochasticOscillatorDWith(k)
	wantK, wantD := s.StochasticK(5), s.StochasticD(5)
	rwi := s.RandomWalkIndex(6)
	for i := range s.Len() {
		if !sameSwingNum(k.Value(i), wantK.Value(i)) || !sameSwingNum(d.Value(i), wantD.Value(i)) ||
			!sameSwingNum(s.StochasticOscillatorK(5).Value(i), wantK.Value(i)) ||
			!sameSwingNum(s.StochasticOscillatorD(5).Value(i), wantD.Value(i)) ||
			!sameSwingNum(s.RWIHigh(6).Value(i), rwi.High.Value(i)) || !sameSwingNum(s.RWILow(6).Value(i), rwi.Low.Value(i)) {
			t.Fatalf("第 %d 根兼容层结果不一致", i)
		}
	}
}
