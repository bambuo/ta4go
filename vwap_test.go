package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func TestVWAPIndicatorProperties(t *testing.T) {
	for _, tc := range []struct {
		source string
		count  int
	}{{"varied", 128}, {"reference", 41}} {
		t.Run(tc.source, func(t *testing.T) {
			s, _ := reference(t, tc.source, tc.count)
			checkVWAPProperties(t, s)
		})
	}
	t.Run("syntheticExact", func(t *testing.T) {
		s := syntheticSeries(t,
			[]string{"10", "12", "6", "12"},
			[]string{"12", "15", "13", "14"},
			[]string{"8", "9", "5", "10"},
			[]string{"10", "12", "6", "12"},
			[]string{"1", "3", "2", "4"},
		)
		v := s.Volume()
		vwap2 := s.VWAP(2)
		if vwap2.UnstableBars() != 1 {
			t.Fatalf("VWAP(2) 预热为 %d，预期 1", vwap2.UnstableBars())
		}
		if !vwap2.Value(0).IsNaN() {
			t.Fatalf("VWAP(2) 预热内应为 NaN，实际为 %s", vwap2.Value(0))
		}
		for i, want := range map[int]num.Num{1: parse(t, "11.5"), 2: parse(t, "10.4"), 3: parse(t, "32").Div(parse(t, "3"))} {
			if !behaviorClose(vwap2.Value(i), want, 1e-12) {
				t.Fatalf("VWAP(2) 第 %d 根为 %s，预期 %s", i, vwap2.Value(i), want)
			}
		}
		unit := s.TypicalPrice().VolumeWeighted(v, 1)
		typical := s.TypicalPrice()
		unitBands := unit.Bands(parse(t, "1.5"))
		for i := range s.Len() {
			if unit.Mean.UnstableBars() != 0 || unit.StandardDeviation.UnstableBars() != 0 {
				t.Fatal("单周期加权均值的预热应为 0")
			}
			if !behaviorClose(unit.Mean.Value(i), typical.Value(i), 1e-12) {
				t.Fatalf("单周期加权均值第 %d 根应等于典型价", i)
			}
			if !behaviorClose(unit.StandardDeviation.Value(i), num.Num{}, 1e-12) {
				t.Fatalf("单周期加权标准差第 %d 根应为 0，实际为 %s", i, unit.StandardDeviation.Value(i))
			}
			if !behaviorClose(unitBands.Upper.Value(i), typical.Value(i), 1e-12) ||
				!behaviorClose(unitBands.Lower.Value(i), typical.Value(i), 1e-12) {
				t.Fatalf("单周期带宽第 %d 根应等于典型价", i)
			}
		}
		anchored := s.AnchoredVWAP(2)
		for i := range s.Len() {
			if anchored.Start.Value(i) != 2 {
				t.Fatalf("固定锚点第 %d 根为 %d，预期 2", i, anchored.Start.Value(i))
			}
		}
		if !behaviorClose(anchored.Mean.Value(2), parse(t, "8"), 1e-12) ||
			!behaviorClose(anchored.StandardDeviation.Value(2), num.Num{}, 1e-12) {
			t.Fatalf("固定锚点起始处应为单点均值与零标准差")
		}
		if !behaviorClose(anchored.Mean.Value(3), parse(t, "32").Div(parse(t, "3")), 1e-12) {
			t.Fatalf("固定锚点第 3 根均值为 %s，预期 32/3", anchored.Mean.Value(3))
		}
	})
	t.Run("zeroVolume", func(t *testing.T) {
		s := syntheticSeries(t,
			[]string{"10", "11", "12"},
			[]string{"12", "13", "14"},
			[]string{"8", "9", "10"},
			[]string{"10", "11", "12"},
			[]string{"0", "0", "0"},
		)
		w := s.TypicalPrice().VolumeWeighted(s.Volume(), 2)
		bands := w.Bands(parse(t, "1.5"))
		dev := w.Deviation(s.Close())
		for i := range s.Len() {
			for label, ind := range map[string]ta.Indicator{
				"mean": w.Mean, "std": w.StandardDeviation, "dev": dev,
				"upper": bands.Upper, "lower": bands.Lower,
			} {
				if !ind.Value(i).IsNaN() {
					t.Fatalf("全零成交量第 %d 根的 %s 应为 NaN，实际为 %s", i, label, ind.Value(i))
				}
			}
		}
	})
	t.Run("invalid", func(t *testing.T) {
		s := syntheticSeries(t,
			[]string{"10", "11"},
			[]string{"12", "13"},
			[]string{"8", "9"},
			[]string{"10", "11"},
			[]string{"2", "3"},
		)
		other := syntheticSeries(t,
			[]string{"20", "21"},
			[]string{"22", "23"},
			[]string{"18", "19"},
			[]string{"20", "21"},
			[]string{"4", "5"},
		)
		c, v := s.Close(), s.Volume()
		otherSignal := other.MapValues(0, func(int, ta.Bar) bool { return true })
		behaviorRequirePanic(t, "VWAP零周期", func() { s.VWAP(0) })
		behaviorRequirePanic(t, "加权均价零周期", func() { s.TypicalPrice().VolumeWeighted(v, 0) })
		behaviorRequirePanic(t, "价格与成交量不同序列", func() { s.TypicalPrice().VolumeWeighted(other.Volume(), 2) })
		behaviorRequirePanic(t, "锚点信号来自其他序列", func() { c.AnchoredVWAP(v, 0, otherSignal) })
		emptySignal := s.MapValues(0, func(int, ta.Bar) bool { return false })
		behaviorRequirePanic(t, "锚点成交量来自其他序列", func() { c.AnchoredVWAP(other.Volume(), 0, emptySignal) })
		w := s.TypicalPrice().VolumeWeighted(v, 2)
		behaviorRequirePanic(t, "偏离价格来自其他序列", func() { w.Deviation(other.TypicalPrice()) })
		behaviorRequirePanic(t, "Z分数价格来自其他序列", func() { w.ZScore(other.TypicalPrice()) })
	})
}

func checkVWAPProperties(t *testing.T, s *ta.Series) {
	t.Helper()
	c, v := s.Close(), s.Volume()
	signal := s.MapValues(0, func(i int, _ ta.Bar) bool { return i%11 == 3 || i == 4 })
	anchored := c.AnchoredVWAP(v, 2, signal)

	expectedStart := 2
	for i := range s.Len() {
		if i%11 == 3 || i == 4 {
			expectedStart = max(expectedStart, i)
		}
		if got := anchored.Start.Value(i); got != expectedStart {
			t.Fatalf("索引 %d 的锚点为 %d，预期 %d", i, got, expectedStart)
		}
	}
	for i, want := range []int{2, 2, 2, 3, 4, 4, 4} {
		if got := anchored.Start.Value(i); got != want {
			t.Fatalf("索引 %d 的锚点为 %d，预期 %d", i, got, want)
		}
	}

	multiplier := parse(t, "1.5")
	typical := s.TypicalPrice()
	families := []struct {
		name      string
		build     func() ta.WeightedPrice
		price     ta.Indicator
		startWarm int
		meanWarm  int
		stdWarm   int
		devWarm   int
		zWarm     int
		bandWarm  int
		validFrom int
	}{
		{"typicalVWAP7", func() ta.WeightedPrice { return typical.VolumeWeighted(v, 7) }, typical, 6, 6, 6, 6, 6, 6, 6},
		{"anchoredFixed5", func() ta.WeightedPrice { return s.AnchoredVWAP(5) }, typical, 0, 0, 0, 0, 0, 0, 5},
		{"anchoredSignal2", func() ta.WeightedPrice { return c.AnchoredVWAP(v, 2, signal) }, c, 0, 0, 0, 0, 0, 0, 2},
		{"closeVWAP3", func() ta.WeightedPrice { return c.VolumeWeighted(v, 3) }, c, 2, 2, 2, 2, 2, 2, 2},
	}
	for _, tc := range families {
		t.Run(tc.name, func(t *testing.T) {
			w := tc.build()
			dev, z := w.Deviation(c), w.ZScore(c)
			bands := w.Bands(multiplier)
			if got := w.Start.UnstableBars(); got != tc.startWarm {
				t.Fatalf("窗口起点预热为 %d，预期 %d", got, tc.startWarm)
			}
			for label, pair := range map[string][2]int{
				"均值":  {w.Mean.UnstableBars(), tc.meanWarm},
				"标准差": {w.StandardDeviation.UnstableBars(), tc.stdWarm},
				"偏离":  {dev.UnstableBars(), tc.devWarm},
				"Z分数": {z.UnstableBars(), tc.zWarm},
				"上轨":  {bands.Upper.UnstableBars(), tc.bandWarm},
				"下轨":  {bands.Lower.UnstableBars(), tc.bandWarm},
			} {
				if pair[0] != pair[1] {
					t.Fatalf("%s预热为 %d，预期 %d", label, pair[0], pair[1])
				}
			}
			again := tc.build()
			againDev, againZ := again.Deviation(c), again.ZScore(c)
			againBands := again.Bands(multiplier)
			for i := range s.Len() {
				if w.Start.Value(i) != again.Start.Value(i) {
					t.Fatalf("第 %d 根窗口起点重建不一致", i)
				}
				for label, pair := range map[string][2]num.Num{
					"均值":  {w.Mean.Value(i), again.Mean.Value(i)},
					"标准差": {w.StandardDeviation.Value(i), again.StandardDeviation.Value(i)},
					"偏离":  {dev.Value(i), againDev.Value(i)},
					"Z分数": {z.Value(i), againZ.Value(i)},
					"上轨":  {bands.Upper.Value(i), againBands.Upper.Value(i)},
					"下轨":  {bands.Lower.Value(i), againBands.Lower.Value(i)},
				} {
					if !pair[0].Equal(pair[1]) && !(pair[0].IsNaN() && pair[1].IsNaN()) {
						t.Fatalf("第 %d 根 %s重建不一致", i, label)
					}
				}
				if i < tc.validFrom {
					for label, value := range map[string]num.Num{
						"均值": w.Mean.Value(i), "标准差": w.StandardDeviation.Value(i),
						"偏离": dev.Value(i), "Z分数": z.Value(i),
						"上轨": bands.Upper.Value(i), "下轨": bands.Lower.Value(i),
					} {
						if !value.IsNaN() {
							t.Fatalf("第 %d 根的%s在预热/未生效期应为 NaN，实际为 %s", i, label, value)
						}
					}
					continue
				}
				left := w.Start.Value(i)
				if left < 0 || left > i {
					t.Fatalf("第 %d 根窗口起点 %d 越界", i, left)
				}
				var low, high, totalVolume num.Num
				for j := left; j <= i; j++ {
					bar := s.Bar(j)
					if j == left || bar.Low.Less(low) {
						low = bar.Low
					}
					if j == left || high.Less(bar.High) {
						high = bar.High
					}
					totalVolume = totalVolume.Add(bar.Volume)
				}
				if totalVolume.IsZero() {
					for label, value := range map[string]num.Num{
						"均值": w.Mean.Value(i), "标准差": w.StandardDeviation.Value(i),
						"偏离": dev.Value(i), "Z分数": z.Value(i),
						"上轨": bands.Upper.Value(i), "下轨": bands.Lower.Value(i),
					} {
						if !value.IsNaN() {
							t.Fatalf("第 %d 根窗口成交量为零时 %s 应为 NaN，实际为 %s", i, label, value)
						}
					}
					continue
				}
				mean, std := w.Mean.Value(i), w.StandardDeviation.Value(i)
				if !behaviorFinite(mean) || !behaviorFinite(std) {
					t.Fatalf("第 %d 根均值或标准差非有限：%s / %s", i, mean, std)
				}
				if std.Float64() < -1e-9 {
					t.Fatalf("第 %d 根标准差为负：%s", i, std)
				}
				tolerance := 1e-9 * math.Max(1, math.Max(math.Abs(low.Float64()), math.Abs(high.Float64())))
				if mean.Float64() < low.Float64()-tolerance || mean.Float64() > high.Float64()+tolerance {
					t.Fatalf("第 %d 根加权均值 %s 超出窗口价格区间 [%s, %s]", i, mean, low, high)
				}
				if left == i {
					point := tc.price.Value(i)
					if !behaviorClose(mean, point, 1e-9) {
						t.Fatalf("第 %d 根单点窗口均值 %s 应等于输入价格 %s", i, mean, point)
					}
					if !behaviorClose(std, num.Num{}, 1e-9) {
						t.Fatalf("第 %d 根单点窗口标准差 %s 应为 0", i, std)
					}
				}
				if !behaviorFinite(dev.Value(i)) || !behaviorClose(dev.Value(i), c.Value(i).Sub(mean), 1e-9) {
					t.Fatalf("第 %d 根偏离 %s 应等于收盘价减均值 %s", i, dev.Value(i), c.Value(i).Sub(mean))
				}
				upper, lower := bands.Upper.Value(i), bands.Lower.Value(i)
				if !behaviorFinite(upper) || !behaviorFinite(lower) || lower.Float64() > upper.Float64()+1e-9 {
					t.Fatalf("第 %d 根带宽上下轨非法：%s / %s", i, lower, upper)
				}
				if !behaviorClose(upper, mean.Add(std.Mul(multiplier)), 1e-9) ||
					!behaviorClose(lower, mean.Sub(std.Mul(multiplier)), 1e-9) {
					t.Fatalf("第 %d 根带宽未按均值加减倍数乘标准差计算", i)
				}
				if std.Float64() > 0 {
					if !behaviorFinite(z.Value(i)) || !behaviorClose(z.Value(i), dev.Value(i).Div(std), 1e-9) {
						t.Fatalf("第 %d 根 Z 分数 %s 应等于偏离除以标准差", i, z.Value(i))
					}
				}
			}
		})
	}
}
