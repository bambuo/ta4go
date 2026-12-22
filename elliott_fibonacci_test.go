package ta_test

import (
	"strconv"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// Fibonacci 验证器按比例区间的数学性质验证：区间内有效、区间外无效、
// 容差扩展边界、接近度得分在理想比例处最高且向区间端点递减。
func elliottFibonacciSwing(t *testing.T, ratio float64, from int) ta.ElliottSwing {
	t.Helper()
	base := 100.0
	end := base + 50*ratio
	value, err := ta.NewElliottSwing(from, from+1,
		parse(t, strconv.FormatFloat(base, 'g', -1, 64)),
		parse(t, strconv.FormatFloat(end, 'g', -1, 64)), ta.ElliottMinor)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestElliottFibonacciValidatorRanges(t *testing.T) {
	validator := ta.NewElliottFibonacciValidator(num.Int(0))
	cases := []struct {
		name         string
		valid        func(a, b ta.ElliottSwing) bool
		score        func(a, b ta.ElliottSwing) num.Num
		lower, upper float64
	}{
		{"二浪回撤", validator.WaveTwoRetracementValid, validator.WaveTwoProximityScore, .382, .786},
		{"三浪扩展", validator.WaveThreeExtensionValid, validator.WaveThreeProximityScore, 1, 2.618},
		{"四浪回撤", validator.WaveFourRetracementValid, validator.WaveFourProximityScore, .236, .786},
		{"五浪投影", validator.WaveFiveProjectionValid, validator.WaveFiveProximityScore, .618, 1.618},
		{"B 浪回撤", validator.WaveBRetracementValid, validator.WaveBProximityScore, .382, .886},
		{"C 浪扩展", validator.WaveCExtensionValid, validator.WaveCProximityScore, 1, 1.618},
	}
	for _, tc := range cases {
		mid := (tc.lower + tc.upper) / 2
		if !tc.valid(elliottFibonacciSwing(t, 1, 0), elliottFibonacciSwing(t, mid, 1)) {
			t.Errorf("%s：区间中点 %.3f 应有效", tc.name, mid)
		}
		if tc.valid(elliottFibonacciSwing(t, 1, 0), elliottFibonacciSwing(t, tc.lower/3, 1)) {
			t.Errorf("%s：远低于下限的 %.3f 应无效", tc.name, tc.lower/3)
		}
		if tc.valid(elliottFibonacciSwing(t, 1, 0), elliottFibonacciSwing(t, tc.upper*2, 1)) {
			t.Errorf("%s：远高于上限的 %.3f 应无效", tc.name, tc.upper*2)
		}
		// 容差 0.05 使边界外 3% 仍然有效。
		if !tc.valid(elliottFibonacciSwing(t, 1, 0), elliottFibonacciSwing(t, tc.upper+0.03, 1)) {
			t.Errorf("%s：容差内略超上限的 %.3f 应有效", tc.name, tc.upper+0.03)
		}
	}
}

func TestElliottFibonacciProximityScorePeaksAtIdeal(t *testing.T) {
	validator := ta.NewElliottFibonacciValidator(num.Int(0))
	w1 := elliottFibonacciSwing(t, 1, 0)
	// 三浪的理想扩展为 1.618：该比例得分应高于偏离比例。
	ideal := validator.WaveThreeProximityScore(w1, elliottFibonacciSwing(t, 1.618, 1))
	deviant := validator.WaveThreeProximityScore(w1, elliottFibonacciSwing(t, 2.4, 1))
	if !(deviant.Less(ideal)) {
		t.Errorf("理想比例的得分 %s 应高于偏离比例的 %s", ideal.String(), deviant.String())
	}
	// 区间外的比例得分为零。
	outside := validator.WaveThreeProximityScore(w1, elliottFibonacciSwing(t, 0.2, 1))
	if !outside.IsZero() {
		t.Errorf("区间外的得分 %s 应为零", outside.String())
	}
}

func TestElliottFibonacciValidatorTolerance(t *testing.T) {
	if !ta.NewElliottFibonacciValidator(num.Int(0)).Tolerance().Equal(num.Int(0).FromFloat(.05)) {
		t.Fatal("默认容差应为 0.05")
	}
	custom := ta.NewElliottFibonacciValidatorWithTolerance(num.Int(0), parse(t, ".1"))
	if !custom.Tolerance().Equal(parse(t, ".1")) {
		t.Fatal("自定义容差不符")
	}
	// 容差 0.1 使 0.85 的二浪回撤（上限 0.786 之外 6.4%）有效。
	w1, w2 := elliottFibonacciSwing(t, 1, 0), elliottFibonacciSwing(t, .85, 1)
	if !custom.WaveTwoRetracementValid(w1, w2) {
		t.Error("容差 0.1 应接受 0.85 的二浪回撤")
	}
	defaultValidator := ta.NewElliottFibonacciValidator(num.Int(0))
	if defaultValidator.WaveTwoRetracementValid(w1, w2) {
		t.Error("默认容差应拒绝 0.85 的二浪回撤")
	}
}

func TestElliottFibonacciFlatBRetracement(t *testing.T) {
	validator := ta.NewElliottFibonacciValidator(num.Int(0))
	wA := elliottFibonacciSwing(t, 1, 0)
	// 平台形 B 浪的回撤区间为 [0.786, 0.886]：特征是接近全程回撤。
	if !validator.WaveBFlatRetracementValid(wA, elliottFibonacciSwing(t, .82, 1)) {
		t.Error("平台形的 0.82 B 浪回撤应有效")
	}
	if validator.WaveBFlatRetracementValid(wA, elliottFibonacciSwing(t, .7, 1)) {
		t.Error("平台形的 0.7 B 浪回撤应无效")
	}
}
