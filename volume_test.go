package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func TestVolumeIndicatorProperties(t *testing.T) {
	for _, tc := range []struct {
		name  string
		count int
	}{{"reference", 41}, {"varied", 128}} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := reference(t, tc.name, tc.count)
			checkVolumeProperties(t, s)
		})
	}
	t.Run("synthetic", func(t *testing.T) {
		s := syntheticSeries(t,
			[]string{"10", "10", "12", "10"},
			[]string{"12", "13", "12", "11"},
			[]string{"8", "9", "10", "9"},
			[]string{"10", "12", "10", "11"},
			[]string{"2", "4", "0", "6"},
		)
		total := s.VolumeTotal(2)
		for i, want := range []string{"2", "6", "4", "6"} {
			if !behaviorClose(total.Value(i), parse(t, want), 1e-12) {
				t.Fatalf("两日成交总量第 %d 根为 %s，预期 %s", i, total.Value(i), want)
			}
		}
		iii := s.IntradayIntensity()
		if !behaviorClose(iii.Value(1), parse(t, "0.125"), 1e-12) {
			t.Fatalf("第 1 根盘中强度为 %s，预期 0.125", iii.Value(1))
		}
		if behaviorFinite(iii.Value(2)) {
			t.Fatalf("零成交量或平振幅的盘中强度应为非有限值，实际为 %s", iii.Value(2))
		}
		if !behaviorClose(iii.Value(3), parse(t, "1").Div(parse(t, "6")), 1e-12) {
			t.Fatalf("第 3 根盘中强度为 %s，预期 1/6", iii.Value(3))
		}
	})
	t.Run("invalid", func(t *testing.T) {
		s, _ := reference(t, "reference", 41)
		for name, fn := range map[string]func(){
			"VolumeTotal零周期":            func() { s.VolumeTotal(0) },
			"ChaikinMoneyFlow零周期":       func() { s.ChaikinMoneyFlow(0) },
			"ChaikinOscillator短周期大于长周期": func() { s.ChaikinOscillator(7, 3) },
			"EaseOfMovement零周期":         func() { s.EaseOfMovement(0, num.Int(1)) },
			"EaseOfMovement零除数":         func() { s.EaseOfMovement(2, num.Num{}) },
			"EaseOfMovement负除数":         func() { s.EaseOfMovement(2, num.Int(-1)) },
			"ForceIndex零周期":             func() { s.ForceIndex(0) },
			"Klinger零周期":                func() { s.KlingerVolumeOscillator(0, 7, num.Int(1)) },
			"Klinger短长周期相等":             func() { s.KlingerVolumeOscillator(3, 3, num.Int(1)) },
			"Klinger非正缩放":               func() { s.KlingerVolumeOscillator(3, 7, num.Num{}) },
			"MVWAP零均价周期":                func() { s.MVWAP(0, 4) },
			"MVWAP零平滑周期":                func() { s.MVWAP(5, 0) },
			"MoneyFlowIndex零周期":         func() { s.MoneyFlowIndex(0) },
			"ROCV零周期":                   func() { s.ROCV(0) },
			"RelativeVolumeStd零周期":      func() { s.RelativeVolumeStandardDeviation(0) },
			"TimeSegmentedVolume零周期":    func() { s.TimeSegmentedVolume(0) },
		} {
			t.Run(name, func(t *testing.T) {
				behaviorRequirePanic(t, name, fn)
			})
		}
	})
}

type volumeIndicatorCase struct {
	name       string
	warmup     int
	fullFinite bool
	nanBefore  bool
	build      func(*ta.Series) ta.Indicator
}

func checkVolumeProperties(t *testing.T, s *ta.Series) {
	t.Helper()
	cases := []volumeIndicatorCase{
		{"volumeTotal", 4, true, false, func(s *ta.Series) ta.Indicator { return s.VolumeTotal(5) }},
		{"chaikinMoneyFlow", 4, true, false, func(s *ta.Series) ta.Indicator { return s.ChaikinMoneyFlow(5) }},
		{"chaikinOscillator", 7, true, true, func(s *ta.Series) ta.Indicator { return s.ChaikinOscillator(3, 7) }},
		{"easeOfMovementLargeDivisor", 5, false, true, func(s *ta.Series) ta.Indicator { return s.EaseOfMovement(5, num.Int(100000000)) }},
		{"easeOfMovementUnit", 1, false, true, func(s *ta.Series) ta.Indicator { return s.EaseOfMovement(1, num.Int(10)) }},
		{"forceIndex", 6, true, true, func(s *ta.Series) ta.Indicator { return s.ForceIndex(5) }},
		{"intradayIntensity", 0, false, false, func(s *ta.Series) ta.Indicator { return s.IntradayIntensity() }},
		{"klingerInteger", 8, false, true, func(s *ta.Series) ta.Indicator { return s.KlingerVolumeOscillator(3, 7, num.Int(100)) }},
		{"klingerDecimal", 10, false, true, func(s *ta.Series) ta.Indicator { return s.KlingerVolumeOscillator(4, 9, parse(t, "2.5")) }},
		{"mvwap", 7, true, true, func(s *ta.Series) ta.Indicator { return s.MVWAP(5, 4) }},
		{"moneyFlowIndex", 5, true, true, func(s *ta.Series) ta.Indicator { return s.MoneyFlowIndex(5) }},
		{"nvi", 0, true, false, func(s *ta.Series) ta.Indicator { return s.NVI() }},
		{"pvi", 0, true, false, func(s *ta.Series) ta.Indicator { return s.PVI() }},
		{"rocv", 5, false, false, func(s *ta.Series) ta.Indicator { return s.ROCV(5) }},
		{"relativeVolumeStd", 4, true, true, func(s *ta.Series) ta.Indicator { return s.RelativeVolumeStandardDeviation(5) }},
		{"timeSegmentedVolume", 5, true, true, func(s *ta.Series) ta.Indicator { return s.TimeSegmentedVolume(5) }},
	}
	volume := s.Volume()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ind := tc.build(s)
			if got := ind.UnstableBars(); got != tc.warmup {
				t.Fatalf("预热长度为 %d，预期为 %d", got, tc.warmup)
			}
			again := tc.build(s)
			for i := range s.Len() {
				got, want := ind.Value(i), again.Value(i)
				if !got.Equal(want) && !(got.IsNaN() && want.IsNaN()) {
					t.Fatalf("第 %d 根重建结果不一致：%s vs %s", i, got, want)
				}
				if tc.nanBefore && i < tc.warmup && !got.IsNaN() {
					t.Fatalf("第 %d 根处于预热期，应为 NaN，实际为 %s", i, got)
				}
			}
			finiteCount := 0
			for i := tc.warmup; i < s.Len(); i++ {
				v := ind.Value(i)
				if v.Float64() == math.Inf(1) || v.Float64() == math.Inf(-1) {
					t.Fatalf("第 %d 根出现无穷值 %s", i, v)
				}
				if tc.fullFinite && !behaviorFinite(v) {
					t.Fatalf("第 %d 根应为有限数，实际为 %s", i, v)
				}
				if !behaviorFinite(v) {
					continue
				}
				finiteCount++
				bar := s.Bar(i)
				fail := func(label string) {
					t.Fatalf("第 %d 根的 %s 性质不成立（值 %s）", i, label, v)
				}
				switch tc.name {
				case "volumeTotal":
					sum := num.Num{}
					for j := max(0, i-4); j <= i; j++ {
						sum = sum.Add(s.Bar(j).Volume)
					}
					if !behaviorClose(v, sum, 1e-9) {
						fail("应等于最近5根成交量之和")
					}
					if v.Less(num.Num{}) {
						fail("应非负")
					}
				case "chaikinMoneyFlow":
					if v.Float64() < -1-1e-9 || v.Float64() > 1+1e-9 {
						fail("应位于[-1,1]")
					}
				case "intradayIntensity":
					if i == 0 {
						if !v.IsZero() {
							fail("首根应为零")
						}
					} else if !bar.Volume.IsZero() && !bar.High.Equal(bar.Low) {
						want := bar.Close.Mul(num.Int(2)).Sub(bar.High.Add(bar.Low)).
							Div(bar.High.Sub(bar.Low).Mul(bar.Volume))
						if !behaviorClose(v, want, 1e-9) {
							fail("应等于盘中强度公式")
						}
					}
				case "mvwap":
					vwap := s.VWAP(5)
					sum := num.Num{}
					for j := i - 3; j <= i; j++ {
						sum = sum.Add(vwap.Value(j))
					}
					if !behaviorClose(v, sum.Div(num.Int(4)), 1e-9) {
						fail("应等于最近4根VWAP的均值")
					}
				case "moneyFlowIndex":
					if v.Float64() < -1e-9 || v.Float64() > 100+1e-9 {
						fail("应位于[0,100]")
					}
				case "nvi", "pvi":
					if i == 0 {
						if !behaviorClose(v, num.Int(1000), 1e-12) {
							fail("首根应为1000")
						}
						continue
					}
					prev := ind.Value(i - 1)
					prevBar := s.Bar(i - 1)
					want := prev
					var moved bool
					if tc.name == "pvi" {
						moved = prevBar.Volume.Less(bar.Volume)
					} else {
						moved = bar.Volume.Less(prevBar.Volume)
					}
					if moved {
						want = prev.Add(bar.Close.Sub(prevBar.Close).Div(prevBar.Close).Mul(prev))
					}
					if !behaviorClose(v, want, 1e-9) {
						fail("应仅按对应成交量方向更新指数")
					}
				case "rocv":
					old := volume.Value(i - 5)
					if !old.IsZero() {
						want := volume.Value(i).Sub(old).Div(old).Mul(num.Int(100))
						if !behaviorClose(v, want, 1e-9) {
							fail("应等于成交量5周期变化率")
						}
					}
				case "relativeVolumeStd":
					values := make([]float64, 0, 5)
					sum := 0.0
					for j := i - 4; j <= i; j++ {
						x := volume.Value(j).Float64()
						values = append(values, x)
						sum += x
					}
					mean := sum / float64(len(values))
					variance := 0.0
					for _, x := range values {
						d := x - mean
						variance += d * d
					}
					variance /= float64(len(values))
					if variance > 0 {
						want := (volume.Value(i).Float64() - mean) / math.Sqrt(variance)
						if math.Abs(v.Float64()-want) > 1e-7*math.Max(1, math.Abs(want)) {
							fail("应等于相对成交量标准差")
						}
					}
				case "timeSegmentedVolume":
					sum := num.Num{}
					for j := i - 4; j <= i; j++ {
						force := s.Bar(j).Close.Sub(s.Bar(j - 1).Close).Mul(s.Bar(j).Volume)
						sum = sum.Add(force)
					}
					if !behaviorClose(v, sum, 1e-9) {
						fail("应等于最近5根价格变化成交额之和")
					}
				}
			}
			if finiteCount == 0 {
				t.Fatal("预热后没有任何有限值")
			}
		})
	}
}
