package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func TestChannelsIndicatorProperties(t *testing.T) {
	s, _ := reference(t, "varied", 128)

	t.Run("aroon", func(t *testing.T) {
		n := 7
		aroon := s.Aroon(n)
		again := s.Aroon(n)
		highs := func(i int) num.Num { return s.Bar(i).High }
		lows := func(i int) num.Num { return s.Bar(i).Low }
		closes := func(i int) num.Num { return s.Close().Value(i) }
		cases := []struct {
			name   string
			ind    ta.Indicator
			reb    ta.Indicator
			value  func(int) num.Num
			period int
			high   bool
			warmup int
		}{
			{"up", aroon.Up, again.Up, highs, n, true, n},
			{"down", aroon.Down, again.Down, lows, n, false, n},
			{"oscillator", aroon.Oscillator, again.Oscillator, nil, n, true, n},
			{"closeUp5", s.Close().AroonUp(5), s.Close().AroonUp(5), closes, 5, true, 5},
			{"closeDown5", s.Close().AroonDown(5), s.Close().AroonDown(5), closes, 5, false, 5},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if got := tc.ind.UnstableBars(); got != tc.warmup {
					t.Fatalf("预热为 %d，预期 %d", got, tc.warmup)
				}
				for i := range s.Len() {
					got, want := tc.ind.Value(i), tc.reb.Value(i)
					if !got.Equal(want) && !(got.IsNaN() && want.IsNaN()) {
						t.Fatalf("第 %d 根重建结果不一致", i)
					}
				}
				if tc.name == "oscillator" {
					for i := tc.warmup; i < s.Len(); i++ {
						v := tc.ind.Value(i)
						if !behaviorFinite(v) || v.Float64() < -100-1e-9 || v.Float64() > 100+1e-9 {
							t.Fatalf("第 %d 根振荡器 %s 应位于[-100,100]", i, v)
						}
						if !behaviorClose(v, aroon.Up.Value(i).Sub(aroon.Down.Value(i)), 1e-12) {
							t.Fatalf("第 %d 根振荡器应等于上线减下线", i)
						}
					}
					return
				}
				for i := tc.warmup; i < s.Len(); i++ {
					v := tc.ind.Value(i)
					if !behaviorFinite(v) || v.Float64() < -1e-9 || v.Float64() > 100+1e-9 {
						t.Fatalf("第 %d 根阿隆指标 %s 应位于[0,100]", i, v)
					}
					start := i - tc.period
					if start < 0 {
						start = 0
					}
					best := tc.value(start)
					for j := start + 1; j <= i; j++ {
						x := tc.value(j)
						if tc.high && best.Less(x) || !tc.high && x.Less(best) {
							best = x
						}
					}
					latest := start
					for j := i; j >= start; j-- {
						if tc.value(j).Equal(best) {
							latest = j
							break
						}
					}
					age := i - latest
					expected := num.Int(int64(tc.period - age)).Div(num.Int(int64(tc.period))).Mul(num.Int(100))
					if !behaviorClose(v, expected, 1e-9) {
						t.Fatalf("第 %d 根阿隆指标 %s，按最近极值年龄 %d 应为 %s", i, v, age, expected)
					}
				}
			})
		}
	})

	t.Run("donchian", func(t *testing.T) {
		n := 6
		d, again := s.Donchian(n), s.Donchian(n)
		for name, warm := range map[string]int{
			"lower": d.Lower.UnstableBars(), "middle": d.Middle.UnstableBars(), "upper": d.Upper.UnstableBars(),
		} {
			if warm != n-1 {
				t.Fatalf("%s 预热为 %d，预期 %d", name, warm, n-1)
			}
		}
		for i := range s.Len() {
			for name, pair := range map[string][2]num.Num{
				"lower":  {d.Lower.Value(i), again.Lower.Value(i)},
				"middle": {d.Middle.Value(i), again.Middle.Value(i)},
				"upper":  {d.Upper.Value(i), again.Upper.Value(i)},
			} {
				if !pair[0].Equal(pair[1]) && !(pair[0].IsNaN() && pair[1].IsNaN()) {
					t.Fatalf("第 %d 根的 %s 重建不一致", i, name)
				}
			}
		}
		for i := n - 1; i < s.Len(); i++ {
			lo, hi := s.Bar(i-n+1).Low, s.Bar(i-n+1).High
			for j := i - n + 2; j <= i; j++ {
				bar := s.Bar(j)
				if bar.Low.Less(lo) {
					lo = bar.Low
				}
				if hi.Less(bar.High) {
					hi = bar.High
				}
			}
			lower, middle, upper := d.Lower.Value(i), d.Middle.Value(i), d.Upper.Value(i)
			if !behaviorClose(lower, lo, 1e-12) || !behaviorClose(upper, hi, 1e-12) {
				t.Fatalf("第 %d 根唐奇安通道应为窗口最低/最高价：%s/%s，预期 %s/%s", i, lower, upper, lo, hi)
			}
			if !behaviorClose(middle, lo.Add(hi).Div(num.Int(2)), 1e-12) {
				t.Fatalf("第 %d 根中轨 %s 应为上下轨均值", i, middle)
			}
			bar := s.Bar(i)
			if !(!middle.Less(lower) && !upper.Less(middle)) {
				t.Fatalf("第 %d 根通道未满足下轨<=中轨<=上轨", i)
			}
			if !(!bar.Low.Less(lower) && !upper.Less(bar.High)) {
				t.Fatalf("第 %d 根当前价格未落在唐奇安通道内", i)
			}
		}
	})

	t.Run("keltner", func(t *testing.T) {
		typical, closePrice := s.TypicalPrice(), s.Close()
		checkKeltner := func(name string, ch, again ta.Channel, x ta.Indicator, n, atrPeriod int, ratio num.Num, midWarm, bandWarm int) {
			t.Helper()
			if got := ch.Middle.UnstableBars(); got != midWarm {
				t.Fatalf("%s 中轨预热为 %d，预期 %d", name, got, midWarm)
			}
			for label, pair := range map[string][2]int{
				"下轨": {ch.Lower.UnstableBars(), bandWarm},
				"上轨": {ch.Upper.UnstableBars(), bandWarm},
			} {
				if pair[0] != pair[1] {
					t.Fatalf("%s 的%s预热为 %d，预期 %d", name, label, pair[0], pair[1])
				}
			}
			ema, atr := x.EMA(n), s.ATR(atrPeriod)
			for i := range s.Len() {
				for label, pair := range map[string][2]num.Num{
					"下轨": {ch.Lower.Value(i), again.Lower.Value(i)},
					"中轨": {ch.Middle.Value(i), again.Middle.Value(i)},
					"上轨": {ch.Upper.Value(i), again.Upper.Value(i)},
				} {
					if !pair[0].Equal(pair[1]) && !(pair[0].IsNaN() && pair[1].IsNaN()) {
						t.Fatalf("%s 第 %d 根%s重建不一致", name, i, label)
					}
				}
				middle := ch.Middle.Value(i)
				if i < midWarm {
					if !middle.IsNaN() {
						t.Fatalf("%s 第 %d 根中轨处于预热期应为 NaN", name, i)
					}
				} else if !behaviorFinite(middle) || !behaviorClose(middle, ema.Value(i), 1e-9) {
					t.Fatalf("%s 第 %d 根中轨 %s 应等于输入价格的 EMA", name, i, middle)
				}
				lower, upper := ch.Lower.Value(i), ch.Upper.Value(i)
				if i < bandWarm {
					if !lower.IsNaN() || !upper.IsNaN() {
						t.Fatalf("%s 第 %d 根上下轨处于预热期应为 NaN", name, i)
					}
					continue
				}
				width := atr.Value(i)
				if !behaviorFinite(width) || width.Float64() < -1e-9 {
					t.Fatalf("%s 第 %d 根 ATR 应为非负有限数，实际为 %s", name, i, width)
				}
				if !behaviorFinite(middle) || !behaviorClose(upper, middle.Add(width.Mul(ratio)), 1e-9) ||
					!behaviorClose(lower, middle.Sub(width.Mul(ratio)), 1e-9) {
					t.Fatalf("%s 第 %d 根上下轨未按中轨加减倍数乘 ATR 计算", name, i)
				}
				if !(!middle.Less(lower) && !upper.Less(middle)) {
					t.Fatalf("%s 第 %d 根未满足下轨<=中轨<=上轨", name, i)
				}
			}
		}
		checkKeltner("typical", s.Keltner(5, 7, parse(t, "1.5")), s.Keltner(5, 7, parse(t, "1.5")),
			typical, 5, 7, parse(t, "1.5"), 5, 7)
		checkKeltner("close", closePrice.Keltner(8, 4, num.Int(2)), closePrice.Keltner(8, 4, num.Int(2)),
			closePrice, 8, 4, num.Int(2), 8, 8)
	})

	t.Run("ichimoku", func(t *testing.T) {
		checkIchimoku := func(name string, cloud, again ta.Ichimoku, conversion, base, span, offset, delay int) {
			t.Helper()
			tenWarm, kijWarm := conversion-1, base-1
			senAWarm := max(tenWarm, kijWarm) + offset - 1
			senBWarm := span - 1 + offset - 1
			for label, pair := range map[string][2]int{
				"转换线": {cloud.Tenkan.UnstableBars(), tenWarm},
				"基准线": {cloud.Kijun.UnstableBars(), kijWarm},
				"先行A": {cloud.SenkouA.UnstableBars(), senAWarm},
				"先行B": {cloud.SenkouB.UnstableBars(), senBWarm},
				"迟行线": {cloud.Chikou.UnstableBars(), 0},
			} {
				if pair[0] != pair[1] {
					t.Fatalf("%s 的%s预热为 %d，预期 %d", name, label, pair[0], pair[1])
				}
			}
			for i := range s.Len() {
				for label, pair := range map[string][2]num.Num{
					"转换线": {cloud.Tenkan.Value(i), again.Tenkan.Value(i)},
					"基准线": {cloud.Kijun.Value(i), again.Kijun.Value(i)},
					"先行A": {cloud.SenkouA.Value(i), again.SenkouA.Value(i)},
					"先行B": {cloud.SenkouB.Value(i), again.SenkouB.Value(i)},
					"迟行线": {cloud.Chikou.Value(i), again.Chikou.Value(i)},
				} {
					if !pair[0].Equal(pair[1]) && !(pair[0].IsNaN() && pair[1].IsNaN()) {
						t.Fatalf("%s 第 %d 根%s重建不一致", name, i, label)
					}
				}
			}
			midline := func(i, n int) num.Num {
				lo, hi := s.Bar(i-n+1).Low, s.Bar(i-n+1).High
				for j := i - n + 2; j <= i; j++ {
					bar := s.Bar(j)
					if bar.Low.Less(lo) {
						lo = bar.Low
					}
					if hi.Less(bar.High) {
						hi = bar.High
					}
				}
				return lo.Add(hi).Div(num.Int(2))
			}
			for i := tenWarm; i < s.Len(); i++ {
				want := midline(i, conversion)
				if v := cloud.Tenkan.Value(i); !behaviorFinite(v) || !behaviorClose(v, want, 1e-9) {
					t.Fatalf("%s 第 %d 根转换线 %s 应为转换窗口高低中点 %s", name, i, v, want)
				}
			}
			for i := kijWarm; i < s.Len(); i++ {
				want := midline(i, base)
				if v := cloud.Kijun.Value(i); !behaviorFinite(v) || !behaviorClose(v, want, 1e-9) {
					t.Fatalf("%s 第 %d 根基准线 %s 应为基准窗口高低中点 %s", name, i, v, want)
				}
			}
			for i := senAWarm; i < s.Len(); i++ {
				j := i - offset + 1
				want := cloud.Tenkan.Value(j).Add(cloud.Kijun.Value(j)).Div(num.Int(2))
				if v := cloud.SenkouA.Value(i); !behaviorFinite(v) || !behaviorClose(v, want, 1e-9) {
					t.Fatalf("%s 第 %d 根先行A %s 应为前置位置 %d 的转换/基准均值 %s", name, i, v, j, want)
				}
			}
			for i := senBWarm; i < s.Len(); i++ {
				j := i - offset + 1
				want := midline(j, span)
				if v := cloud.SenkouB.Value(i); !behaviorFinite(v) || !behaviorClose(v, want, 1e-9) {
					t.Fatalf("%s 第 %d 根先行B %s 应为前置位置 %d 的跨度中点 %s", name, i, v, j, want)
				}
			}
			closePrice := s.Close()
			for i := range s.Len() {
				v := cloud.Chikou.Value(i)
				if i+delay < s.Len() {
					if !v.Equal(closePrice.Value(i + delay)) {
						t.Fatalf("%s 第 %d 根迟行线 %s 应等于 %d 根后的收盘价", name, i, v, i+delay)
					}
				} else if !v.IsNaN() {
					t.Fatalf("%s 第 %d 根迟行线尾部应为 NaN，实际为 %s", name, i, v)
				}
			}
		}
		checkIchimoku("default", s.Ichimoku(), s.Ichimoku(), 9, 26, 52, 26, 26)
		checkIchimoku("short", s.IchimokuWith(3, 6, 10, 4, 4), s.IchimokuWith(3, 6, 10, 4, 4), 3, 6, 10, 4, 4)
	})

	t.Run("shortSeries", func(t *testing.T) {
		short := syntheticSeries(t,
			[]string{"10", "11"},
			[]string{"12", "13"},
			[]string{"8", "9"},
			[]string{"10.5", "11.5"},
			[]string{"1", "2"},
		)
		a := short.Aroon(7)
		d := short.Donchian(6)
		k := short.Keltner(5, 7, parse(t, "1.5"))
		cloud := short.Ichimoku()
		cloudShort := short.IchimokuWith(3, 6, 10, 4, 4)
		all := []ta.Indicator{
			a.Up, a.Down, a.Oscillator,
			d.Lower, d.Middle, d.Upper,
			k.Lower, k.Middle, k.Upper,
			cloud.Tenkan, cloud.Kijun, cloud.SenkouA, cloud.SenkouB, cloud.Chikou,
			cloudShort.Tenkan, cloudShort.Kijun, cloudShort.SenkouA, cloudShort.SenkouB, cloudShort.Chikou,
		}
		for _, ind := range all {
			for i := range short.Len() {
				_ = ind.Value(i)
			}
		}
		if a.Up.UnstableBars() != 7 || cloud.SenkouB.UnstableBars() != 76 {
			t.Fatal("短序列不应改变指标预热长度")
		}
	})

	t.Run("invalid", func(t *testing.T) {
		for name, fn := range map[string]func(){
			"Aroon零周期":          func() { s.Aroon(0) },
			"AroonUp零周期":        func() { s.Close().AroonUp(0) },
			"AroonDown零周期":      func() { s.Close().AroonDown(0) },
			"Donchian零周期":       func() { s.Donchian(0) },
			"Keltner均线零周期":      func() { s.Keltner(0, 7, parse(t, "1.5")) },
			"KeltnerATR零周期":     func() { s.Keltner(5, 0, parse(t, "1.5")) },
			"CloseKeltner均线零周期": func() { s.Close().Keltner(0, 4, num.Int(2)) },
			"Ichimoku转换零周期":     func() { s.IchimokuWith(0, 6, 10, 4, 4) },
			"Ichimoku基准零周期":     func() { s.IchimokuWith(3, 0, 10, 4, 4) },
			"Ichimoku先行零周期":     func() { s.IchimokuWith(3, 6, 0, 4, 4) },
			"Ichimoku偏移零":       func() { s.IchimokuWith(3, 6, 10, 0, 4) },
			"Ichimoku偏移负":       func() { s.IchimokuWith(3, 6, 10, -1, 4) },
			"Ichimoku延迟负":       func() { s.IchimokuWith(3, 6, 10, 4, -1) },
			"IchimokuLine零周期":   func() { ta.NewIchimokuLineIndicator(s, 0) },
			"IchimokuLine过多参数":  func() { ta.NewIchimokuLineIndicator(s, 3, 6) },
		} {
			t.Run(name, func(t *testing.T) {
				behaviorRequirePanic(t, name, fn)
			})
		}
	})
}
