package ta_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func decodeElliottSwings(t *testing.T, encoded string) []ta.ElliottSwing {
	t.Helper()
	if encoded == "-" || encoded == "" {
		return []ta.ElliottSwing{}
	}
	parts := strings.Split(encoded, "|")
	swings := make([]ta.ElliottSwing, len(parts))
	for i, part := range parts {
		fields := strings.Split(part, ":")
		if len(fields) != 5 {
			t.Fatalf("摆动字段数不符：%s", part)
		}
		swings[i] = ta.ElliottSwing{
			FromIndex: walkInt(t, fields[0]),
			ToIndex:   walkInt(t, fields[1]),
			FromPrice: parse(t, fields[2]),
			ToPrice:   parse(t, fields[3]),
			Degree:    ta.ElliottDegree(walkInt(t, fields[4])),
		}
	}
	return swings
}

func checkElliottSwings(t *testing.T, label string, got, want []ta.ElliottSwing) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s 摆动数量为 %d，预期 %d", label, len(got), len(want))
	}
	for i := range got {
		g, w := got[i], want[i]
		if g.FromIndex != w.FromIndex || g.ToIndex != w.ToIndex || g.Degree != w.Degree ||
			!sameSwingNum(g.FromPrice, w.FromPrice) || !sameSwingNum(g.ToPrice, w.ToPrice) {
			t.Fatalf("%s 摆动 %d 为 %s，预期 %s", label, i, compressedSwingText(got), compressedSwingText(want))
		}
	}
}

func checkElliottNearMask(t *testing.T, indicator *ta.ElliottRatioIndicator, index int, encoded string) {
	t.Helper()
	got := indicator.Value(index)
	zero := parse(t, "0")
	targets := []struct {
		target, tolerance num.Num
	}{{zero, zero}, {zero, zero}, {zero, zero}, {zero, zero}}
	if got.Type != ta.ElliottRatioNone && finiteTestNum(got.Value) {
		pointTwo, pointOne, negative := parse(t, "0.2"), parse(t, "0.1"), parse(t, "-0.01")
		targets = []struct{ target, tolerance num.Num }{
			{got.Value, zero},
			{got.Value.Add(pointTwo), pointOne},
			{got.Value.Add(pointTwo), pointTwo},
			{got.Value, negative},
		}
	}
	wantTokens := strings.Split(encoded, "|")
	if len(wantTokens) != len(targets) {
		t.Fatalf("邻近判定数量不符：%s", encoded)
	}
	for i, check := range targets {
		want := wantTokens[i] == "true"
		if result := indicator.IsNearLevel(index, check.target, check.tolerance); result != want {
			t.Fatalf("索引 %d 邻近判定 %d 为 %v，预期 %v", index, i, result, want)
		}
	}
}

func finiteTestNum(value num.Num) bool { return !value.IsNaN() }

// 摆动与比率指标按预热、枢轴顺序、比率类型与邻近判定性质验证。
func TestElliottSwingAndRatioProperties(t *testing.T) {
	seriesByName := map[string]*ta.Series{}
	for name, count := range map[string]int{"reference": 41, "varied": 128} {
		indicatorSeries, _ := reference(t, name, count)
		seriesByName[name] = indicatorSeries
	}
	for seriesName, s := range seriesByName {
		swings := map[string]*ta.ElliottSwingIndicator{
			"window1":           ta.NewElliottSwingIndicator(s, 1, ta.ElliottMinor),
			"window2":           ta.NewElliottSwingIndicator(s, 2, ta.ElliottCycle),
			"lookback2Forward3": ta.NewElliottSwingIndicatorWindow(s, 2, 3, ta.ElliottPrimary),
			"plateau":           ta.NewElliottSwingIndicatorWithAllowedEqual(s, 3, 2, 1, ta.ElliottMinute),
			"strict":            ta.NewElliottSwingIndicatorWithAllowedEqual(s, 1, 1, 0, ta.ElliottMinuette),
			"indicator2":        ta.NewElliottSwingIndicatorFromIndicator(s.Close(), 2, ta.ElliottIntermediate),
		}
		for configName, swing := range swings {
			ratio := ta.NewElliottRatioIndicator(swing)
			if ratio.UnstableBars() < swing.UnstableBars() {
				t.Fatalf("%s/%s 的比率预热 %d 不应小于摆动预热 %d", seriesName, configName, ratio.UnstableBars(), swing.UnstableBars())
			}
			for index := range s.Len() {
				pivots := swing.PivotIndexes(index)
				for i, pivot := range pivots {
					if pivot < 0 || pivot > index {
						t.Fatalf("%s/%s 第 %d 根的枢轴 %d 越界", seriesName, configName, index, pivot)
					}
					if i > 0 && pivot <= pivots[i-1] {
						t.Fatalf("%s/%s 第 %d 根的枢轴未递增：%v", seriesName, configName, index, pivots)
					}
				}
				got := ratio.Value(index)
				if got.Type == ta.ElliottRatioNone {
					if !got.Value.IsNaN() {
						t.Fatalf("%s/%s 第 %d 根无比率类型时值应为 NaN，实际 %s",
							seriesName, configName, index, got.Value.String())
					}
					if ratio.IsNearLevel(index, parse(t, "0.5"), parse(t, "1")) {
						t.Fatalf("%s/%s 第 %d 根无比率时不应判定邻近", seriesName, configName, index)
					}
					continue
				}
				if got.Value.IsNaN() || got.Value.Float64() < 0 {
					t.Fatalf("%s/%s 第 %d 根的比率值 %s 应为非负有限值",
						seriesName, configName, index, got.Value.String())
				}
				if !ratio.IsNearLevel(index, got.Value, got.Value.FromFloat(0)) {
					t.Fatalf("%s/%s 第 %d 根的比率应邻近自身", seriesName, configName, index)
				}
				far := got.Value.Add(got.Value.FromFloat(1e6))
				if ratio.IsNearLevel(index, far, got.Value.FromFloat(0)) {
					t.Fatalf("%s/%s 第 %d 根不应邻近远离的水平", seriesName, configName, index)
				}
			}
			// 复现性。
			again := ta.NewElliottRatioIndicator(swing)
			for index := range s.Len() {
				left, right := ratio.Value(index), again.Value(index)
				if left.Type != right.Type || !sameSwingNum(left.Value, right.Value) {
					t.Fatalf("%s/%s 第 %d 根的比率不可复现", seriesName, configName, index)
				}
			}
		}
	}
}

// 预计算摆动序列的比率指标按传递与邻近判定验证。
func TestElliottRatioSyntheticProperties(t *testing.T) {
	s, err := ta.NewSeries([]ta.Bar{{Period: time.Minute, End: time.Unix(60, 0), Open: num.Int(10), High: num.Int(10), Low: num.Int(10), Close: num.Int(10), Volume: num.Int(1)}})
	if err != nil {
		t.Fatal(err)
	}
	swing := func(from, to int, fromPrice, toPrice string) ta.ElliottSwing {
		return ta.ElliottSwing{FromIndex: from, ToIndex: to, FromPrice: parse(t, fromPrice), ToPrice: parse(t, toPrice), Degree: ta.ElliottMinor}
	}
	cases := []struct {
		unstable int
		swings   []ta.ElliottSwing
	}{
		{0, []ta.ElliottSwing{}},
		{0, []ta.ElliottSwing{swing(0, 1, "10", "12")}},
		{1, []ta.ElliottSwing{swing(0, 1, "10", "12"), swing(1, 2, "12", "11")}},
		{1, []ta.ElliottSwing{swing(0, 1, "10", "12"), swing(1, 2, "12", "11"), swing(2, 3, "11", "13")}},
	}
	for _, tc := range cases {
		indicator := ta.NewPrecomputedElliottSwingIndicator(s, tc.unstable, ta.ElliottMinor, [][]ta.ElliottSwing{tc.swings})
		ratio := ta.NewElliottRatioIndicator(indicator)
		if indicator.UnstableBars() != tc.unstable {
			t.Fatalf("预计算摆动预热为 %d，应为 %d", indicator.UnstableBars(), tc.unstable)
		}
		checkElliottSwings(t, "预计算摆动透传", indicator.Value(0), tc.swings)
		got := ratio.Value(0)
		if got.Type == ta.ElliottRatioNone {
			if !got.Value.IsNaN() {
				t.Fatalf("预计算摆动不足时比率应为 NaN，实际 %s", got.Value.String())
			}
		} else if got.Value.IsNaN() || got.Value.Float64() < 0 {
			t.Fatalf("预计算比率值 %s 应为非负有限值", got.Value.String())
		}
		if !ratio.IsNearLevel(0, got.Value, got.Value.FromFloat(1e9)) && !got.Value.IsNaN() {
			t.Fatalf("有限比率应在大容差下邻近任何水平")
		}
	}
}

func TestElliottSwingAndRatioBehavior(t *testing.T) {
	bars := make([]ta.Bar, 7)
	for i, value := range []int64{10, 12, 11, 13, 12, 14, 13} {
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(i+1)*60, 0), Open: num.Int(value), High: num.Int(value), Low: num.Int(value), Close: num.Int(value), Volume: num.Int(1)}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	swing := ta.NewElliottSwingIndicator(s, 1, ta.ElliottMinor)
	ratio := ta.NewElliottRatioIndicator(swing)
	if got := ratio.Value(5); got.Type != ta.ElliottRetracement || !got.Value.Equal(parse(t, "0.5")) {
		t.Fatalf("索引 5 应得到 0.5 的回撤，实际为 %+v", got)
	}
	if got := ratio.Value(6); got.Type != ta.ElliottExtension || !got.Value.Equal(num.Int(1)) {
		t.Fatalf("索引 6 应得到 1 的扩展，实际为 %+v", got)
	}
	if !ratio.IsNearLevel(5, parse(t, "0.5"), parse(t, "0.2")) || ratio.IsNearLevel(5, parse(t, "1"), parse(t, "0.2")) {
		t.Fatal("邻近区间判定不符")
	}
	exposed := ratio.SwingIndicator()
	if exposed == swing {
		t.Fatal("比率指标应返回独立复制的摆动指标")
	}
	checkElliottSwings(t, "访问器副本", exposed.Value(6), swing.Value(6))
	if len(swing.Value(-1)) != 0 || len(swing.Value(99)) != 0 || len(swing.PivotIndexes(-1)) != 0 || len(swing.PivotIndexes(99)) != 0 {
		t.Fatal("越界查询应返回空快照")
	}
	snapshot := swing.Value(6)
	if len(snapshot) == 0 {
		t.Fatal("应为非空摆动快照")
	}
	snapshot[0].FromIndex = 99
	if swing.Value(6)[0].FromIndex == 99 {
		t.Fatal("外部修改快照影响了指标缓存")
	}
	copySwing := swing.Copy()
	if copySwing == swing || copySwing.Degree() != swing.Degree() || copySwing.SwingHighIndicator() != swing.SwingHighIndicator() || copySwing.SwingLowIndicator() != swing.SwingLowIndicator() {
		t.Fatal("摆动指标副本元数据不符")
	}
	var nilIndicator *ta.ElliottSwingIndicator
	if nilIndicator.Copy() != nil || nilIndicator.UnstableBars() != 0 || len(nilIndicator.Value(0)) != 0 || len(nilIndicator.PivotIndexes(0)) != 0 {
		t.Fatal("空摆动指标访问行为不符")
	}
	indicatorSource := ta.NewElliottSwingIndicatorFromIndicator(s.Close(), 1, ta.ElliottMinor)
	indicatorWindow := ta.NewElliottSwingIndicatorFromIndicatorWindow(s.Close(), 1, 1, ta.ElliottMinor)
	indicatorStrict := ta.NewElliottSwingIndicatorFromIndicatorWithAllowedEqual(s.Close(), 1, 1, 0, ta.ElliottMinor)
	if len(indicatorSource.Value(6)) == 0 || len(indicatorWindow.Value(6)) == 0 || len(indicatorStrict.Value(6)) == 0 {
		t.Fatal("自定义数值来源应产生摆动")
	}
	zigzag := ta.NewZigZagElliottSwingIndicator(s.ZigZagDefault(), ta.ElliottMinor)
	if !slices.Equal(zigzag.PivotIndexes(6), ta.NewElliottSwingIndicatorFromPair(s.ZigZagDefault().Swings(), ta.ElliottMinor).PivotIndexes(6)) {
		t.Fatal("ZigZag Elliot 摆动适配不符")
	}
	if ratio.IsNearLevel(0, num.Int(0), num.Int(1)) {
		t.Fatal("无类型比率不应接近任何目标")
	}

	precomputedInput := make([][]ta.ElliottSwing, s.Len())
	precomputedInput[0] = []ta.ElliottSwing{{FromIndex: 0, ToIndex: 1, FromPrice: num.Int(10), ToPrice: num.Int(12), Degree: ta.ElliottMinor}}
	precomputed := ta.NewPrecomputedElliottSwingIndicator(s, 2, ta.ElliottMinor, precomputedInput)
	precomputedInput[0][0].FromIndex = 7
	if precomputed.Value(0)[0].FromIndex != 0 {
		t.Fatal("预计算输入修改影响了内部快照")
	}

	mustPanic := func(name string, run func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Fatalf("%s 应触发 panic", name)
			}
		}()
		run()
	}
	mustPanic("空行情", func() { ta.NewElliottSwingIndicator(nil, 1, ta.ElliottMinor) })
	mustPanic("零窗口", func() { ta.NewElliottSwingIndicator(s, 0, ta.ElliottMinor) })
	mustPanic("负后置窗口", func() { ta.NewElliottSwingIndicatorWindow(s, 1, 0, ta.ElliottMinor) })
	mustPanic("负相等根数", func() { ta.NewElliottSwingIndicatorWithAllowedEqual(s, 1, 1, -1, ta.ElliottMinor) })
	mustPanic("无效级别", func() { ta.NewElliottSwingIndicator(s, 1, ta.ElliottDegree(99)) })
	mustPanic("无效数值来源", func() { ta.NewElliottSwingIndicatorFromIndicator(ta.Indicator{}, 1, ta.ElliottMinor) })
	mustPanic("不完整摆动对", func() { ta.NewElliottSwingIndicatorFromPair(ta.SwingPair{}, ta.ElliottMinor) })
	mustPanic("空 ZigZag", func() { ta.NewZigZagElliottSwingIndicator(nil, ta.ElliottMinor) })
	mustPanic("空比率来源", func() { ta.NewElliottRatioIndicator(nil) })
	mustPanic("预计算负数预热", func() {
		ta.NewPrecomputedElliottSwingIndicator(s, -1, ta.ElliottMinor, make([][]ta.ElliottSwing, s.Len()))
	})
	mustPanic("预计算长度不符", func() { ta.NewPrecomputedElliottSwingIndicator(s, 0, ta.ElliottMinor, nil) })
	mustPanic("预计算无效级别", func() {
		ta.NewPrecomputedElliottSwingIndicator(s, 0, ta.ElliottDegree(99), make([][]ta.ElliottSwing, s.Len()))
	})

	otherBars := append([]ta.Bar(nil), bars...)
	for i := range otherBars {
		otherBars[i].End = otherBars[i].End.Add(24 * time.Hour)
	}
	other, _ := ta.NewSeries(otherBars)
	mustPanic("跨行情摆动对", func() {
		ta.NewElliottSwingIndicatorFromPair(ta.SwingPair{Highs: s.High().FractalHigh(1, 1, 0), Lows: other.Low().FractalLow(1, 1, 0)}, ta.ElliottMinor)
	})
}
