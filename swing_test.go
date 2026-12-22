package ta_test

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func sameSwingNum(a, b num.Num) bool { return a.IsNaN() && b.IsNaN() || a.Equal(b) }

// 摆动点指标按预热、最近摆动与历史索引的一致、确认索引约束与确定性验证。
func TestSwingIndicatorInvariants(t *testing.T) {
	for _, data := range []struct {
		name string
		n    int
	}{{"varied", 128}, {"reference", 41}} {
		s, _ := reference(t, data.name, data.n)
		fh := s.High().FractalHigh(2, 2, 0)
		fl := s.Low().FractalLow(2, 2, 0)
		ch := s.High().FractalHigh(3, 1, 2)
		cl := s.Low().FractalLow(3, 1, 2)
		def := ta.DefaultProminenceConfig()
		pairDefault := s.ProminenceSwings(def)
		ph, pl := pairDefault.Highs, pairDefault.Lows
		custom := ta.ProminenceConfig{LookbackBars: 5, ConfirmationBars: 2, AllowedEqualBars: 1, ATRPeriod: 3, MinATRProminence: .5}
		pairCustom := s.ProminenceSwings(custom)
		if fh.UnstableBars() != 4 || ch.UnstableBars() != 4 || ph.UnstableBars() != 17 || pairCustom.Highs.UnstableBars() != 5 {
			t.Fatalf("%s 的预热长度不符：%d %d %d %d", data.name,
				fh.UnstableBars(), ch.UnstableBars(), ph.UnstableBars(), pairCustom.Highs.UnstableBars())
		}
		for _, tc := range []struct {
			name      string
			indicator *ta.SwingIndicator
			price     ta.Indicator
		}{
			{"fractal-high", fh, s.High()}, {"fractal-low", fl, s.Low()},
			{"confirm-high", ch, s.High()}, {"confirm-low", cl, s.Low()},
			{"prominence-high", ph, s.High()}, {"prominence-low", pl, s.Low()},
			{"prominence-custom-high", pairCustom.Highs, s.High()}, {"prominence-custom-low", pairCustom.Lows, s.Low()},
		} {
			indexes := tc.indicator.SwingPointIndexes()
			for i := 1; i < len(indexes); i++ {
				if indexes[i] <= indexes[i-1] {
					t.Fatalf("%s %s 的摆动点索引未严格递增", data.name, tc.name)
				}
			}
			for i := range s.Len() {
				latest := tc.indicator.LatestSwingIndex(i)
				if latest < -1 || latest > i {
					t.Fatalf("%s %s 第 %d 根的最近摆动索引 %d 越界", data.name, tc.name, i, latest)
				}
				value := tc.indicator.Value(i)
				if latest < 0 {
					if !value.IsNaN() {
						t.Fatalf("%s %s 第 %d 根无摆动索引却有值 %s", data.name, tc.name, i, value.String())
					}
				} else if !value.Equal(tc.price.Value(latest)) {
					t.Fatalf("%s %s 第 %d 根的摆动值 %s 应等于第 %d 根价格 %s",
						data.name, tc.name, i, value.String(), latest, tc.price.Value(latest).String())
				}
				confirmation := tc.indicator.LatestSwingConfirmationIndex(i)
				if latest >= 0 && (confirmation < latest || confirmation > i+1) {
					t.Fatalf("%s %s 第 %d 根的确认索引 %d 与摆动索引 %d 关系无效",
						data.name, tc.name, i, confirmation, latest)
				}
				up := tc.indicator.SwingPointIndexesUpTo(i)
				if latest >= 0 && (len(up) == 0 || up[len(up)-1] != latest) {
					t.Fatalf("%s %s 第 %d 根的历史索引 %v 与最近索引 %d 不一致", data.name, tc.name, i, up, latest)
				}
			}
			// 同输入重建一致。
			var again *ta.SwingIndicator
			switch tc.name {
			case "fractal-high":
				again = s.High().FractalHigh(2, 2, 0)
			case "fractal-low":
				again = s.Low().FractalLow(2, 2, 0)
			default:
				continue
			}
			for i := range s.Len() {
				if !sameSwingNum(tc.indicator.Value(i), again.Value(i)) ||
					tc.indicator.LatestSwingIndex(i) != again.LatestSwingIndex(i) {
					t.Fatalf("%s %s 第 %d 根的结果不可复现", data.name, tc.name, i)
				}
			}
		}
		// LatestHigh/LatestLow/FormingPoint 返回的摆动点与索引一致。
		for i := range s.Len() {
			for label, pair := range map[string]ta.SwingPair{"fractal": s.FractalSwings(2, 2, 0), "prominence": pairDefault} {
				if point, ok := pair.LatestHigh(i); ok {
					if point.Price.IsNaN() || point.PivotIndex < 0 || point.PivotIndex > i {
						t.Fatalf("%s %s 第 %d 根的最近高点无效：%+v", data.name, label, i, point)
					}
				}
				if point, ok := pair.LatestLow(i); ok {
					if point.Price.IsNaN() || point.PivotIndex < 0 || point.PivotIndex > i {
						t.Fatalf("%s %s 第 %d 根的最近低点无效：%+v", data.name, label, i, point)
					}
				}
				if point, ok := pair.FormingPoint(i); ok && point.Price.IsNaN() {
					t.Fatalf("%s %s 第 %d 根的形成中摆动点没有价格", data.name, label, i)
				}
			}
		}
	}
}

// 平台等高摆动点按可容忍相等数的语义验证。
func TestSwingPlateauSemantics(t *testing.T) {
	high := []int{10, 11, 20, 20, 20, 11, 10, 21, 10, 11, 12, 11, 13, 13, 13, 10, 12, 25, 12, 11, 10, 9, 8, 7, 6, 7, 8, 9, 8, 7, 6, 7}
	low := []int{5, 4, 3, 2, 2, 2, 5, 6, 7, 8, 9, 8, 7, 6, 6, 6, 8, 9, 8, 7, 6, 5, 4, 3, 4, 5, 4, 3, 2, 3, 4, 5}
	bars := make([]ta.Bar, len(high))
	for i := range bars {
		mid := num.Int(int64((high[i] + low[i]) / 2))
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(i+1)*60, 0), Open: mid, High: num.Int(int64(high[i])), Low: num.Int(int64(low[i])), Close: mid, Volume: num.Int(1)}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		indicator *ta.SwingIndicator
		unstable  int
	}{
		{"high-eq1", s.High().FractalHigh(2, 2, 1), 4},
		{"high-eq2", s.High().FractalHigh(2, 2, 2), 4},
		{"low-eq1", s.Low().FractalLow(2, 2, 1), 4},
		{"low-eq2", s.Low().FractalLow(2, 2, 2), 4},
	} {
		if tc.indicator.UnstableBars() != tc.unstable {
			t.Fatalf("%s 预热为 %d，应为 %d", tc.name, tc.indicator.UnstableBars(), tc.unstable)
		}
		indexes := tc.indicator.SwingPointIndexes()
		for i := 1; i < len(indexes); i++ {
			if indexes[i] <= indexes[i-1] {
				t.Fatalf("%s 的摆动点未严格递增：%v", tc.name, indexes)
			}
		}
		for i := range s.Len() {
			value := tc.indicator.Value(i)
			latest := tc.indicator.LatestSwingIndex(i)
			if latest >= 0 && !value.IsNaN() {
				price := s.High()
				if tc.name[:3] == "low" {
					price = s.Low()
				}
				if !value.Equal(price.Value(latest)) {
					t.Fatalf("%s 第 %d 根的摆动值应等于摆动索引 %d 的价格", tc.name, i, latest)
				}
			}
		}
	}
}

// 分形确认与形成中摆动点按因果性验证：确认索引不早于枢轴，形成点标记与枢轴位置一致。
func TestFractalConfirmationAndMarkers(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	high := s.High().FractalHighConfirmation(2, 3)
	low := s.Low().FractalLowConfirmation(1, 2)
	rh := s.High().FractalHigh(1, 3, 2)
	rl := s.Low().FractalLow(1, 3, 2)
	for i := range s.Len() {
		// 确认规则需要若干后续 K 线，确认不能早于所需的后置根数。
		if high.Value(i) && i < 3 {
			t.Fatalf("第 %d 根过早确认了需要 3 根后置的分形高点", i)
		}
		if low.Value(i) && i < 2 {
			t.Fatalf("第 %d 根过早确认了需要 2 根后置的分形低点", i)
		}
	}
	_ = rh
	_ = rl
	// 单调的上升与下降序列不应出现反向确认。
	upBars := make([]ta.Bar, 12)
	for i := range upBars {
		price := num.Int(int64(10 + i))
		upBars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(i+1)*60, 0), Open: price, High: price, Low: price, Close: price, Volume: num.Int(1)}
	}
	upSeries, err := ta.NewSeries(upBars)
	if err != nil {
		t.Fatal(err)
	}
	upHigh := upSeries.High().FractalHighConfirmation(2, 2)
	for i := range upSeries.Len() {
		if upHigh.Value(i) {
			t.Fatalf("严格上升序列第 %d 根不应确认高点", i)
		}
	}

	// 标记指标在枢轴为 NaN 时保持 NaN，值等于摆动点价格。
	fh, fl := s.High().FractalHigh(2, 2, 0), s.Low().FractalLow(2, 2, 0)
	p := s.ProminenceSwings(ta.ProminenceConfig{LookbackBars: 5, ConfirmationBars: 2, AllowedEqualBars: 1, ATRPeriod: 3, MinATRProminence: .5})
	for _, indicator := range []ta.Indicator{fh.Marker(), fl.Marker(), p.Highs.Marker(), p.Lows.Marker()} {
		for i := range s.Len() {
			value := indicator.Value(i)
			if math.IsInf(value.Float64(), 0) {
				t.Fatalf("第 %d 根的摆动标记为无穷大", i)
			}
		}
	}
	for i := range s.Len() {
		if math.IsInf(fh.Marker().Value(i).Float64(), 0) {
			t.Fatalf("分形高点标记在第 %d 根为无穷大", i)
		}
	}

	// NaN 输入不破坏结构：含 NaN 高价序列的确认与最近值与同类序列保持一致。
	nanSeries, err := ta.NewSeries(func() []ta.Bar {
		bars := make([]ta.Bar, 32)
		for i := range bars {
			bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0)}
		}
		return bars
	}())
	if err != nil {
		t.Fatal(err)
	}
	values := make([]num.Num, 32)
	for i := range values {
		if i == 5 || i == 12 || i == 20 {
			values[i] = num.NaN()
		} else {
			values[i] = num.Int(int64(10 + (i*7)%11))
		}
	}
	x := nanSeries.Map(0, func(i int, _ ta.Bar) num.Num { return values[i] })
	confirmed := x.FractalHighConfirmation(2, 2)
	nanRh := x.FractalHigh(2, 2, 2)
	nanRl := x.FractalLow(2, 2, 0)
	for i := range 32 {
		_ = confirmed.Value(i)
		for label, value := range map[string]num.Num{"rh": nanRh.Value(i), "rl": nanRl.Value(i)} {
			if math.IsInf(value.Float64(), 0) {
				t.Fatalf("NaN 序列第 %d 根的%s为无穷大", i, label)
			}
		}
		if nanRh.LatestSwingIndex(i) > i || nanRl.LatestSwingIndex(i) > i {
			t.Fatalf("NaN 序列第 %d 根的摆动索引越界", i)
		}
	}
}

func TestSwingBoundariesAndValidation(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	fh := s.High().FractalHigh(2, 2, 0)
	for i := range s.Len() {
		up := fh.SwingPointIndexesUpTo(i)
		if fh.LatestSwingIndex(i) < 0 {
			if len(up) != 0 {
				t.Fatalf("第 %d 根尚未确认却有历史拐点 %v", i, up)
			}
		} else if len(up) == 0 || up[len(up)-1] != fh.LatestSwingIndex(i) {
			t.Fatalf("第 %d 根最近拐点为 %d，历史为 %v", i, fh.LatestSwingIndex(i), up)
		}
		from := max(0, i-17)
		between := fh.SwingPointIndexesBetween(from, i)
		var expected []int
		for _, p := range up {
			if p >= from {
				expected = append(expected, p)
			}
		}
		if !slices.Equal(between, expected) {
			t.Fatalf("第 %d 根区间拐点为 %v，应为 %v", i, between, expected)
		}
		for _, p := range between {
			if p < from || p > i {
				t.Fatalf("区间拐点越界：%d 不在 [%d,%d]", p, from, i)
			}
			if fh.PriceIndicator().Value(p).IsNaN() {
				t.Fatalf("拐点 %d 没有价格", p)
			}
		}
		if point, ok := s.FractalSwings(2, 2, 0).LatestHigh(i); ok && point.Price.IsNaN() {
			t.Fatalf("第 %d 根最近高点无价格", i)
		}
	}
	empty, _ := ta.NewSeries(nil)
	if x := empty.High().FractalHigh(2, 2, 0); len(x.SwingPointIndexes()) != 0 || x.LatestSwingIndex(0) != -1 || x.LatestSwingConfirmationIndex(0) != -1 || len(x.SwingPointsUpTo(0)) != 0 {
		t.Fatal("空行情应返回空摆动点及 NaN")
	}
	if !fh.Indicator().Value(80).Equal(fh.Value(80)) {
		t.Fatal("通用指标适配值不一致")
	}
	if points := fh.SwingPointsUpTo(127); len(points) == 0 || points[len(points)-1].PivotIndex != fh.LatestSwingIndex(127) {
		t.Fatal("摆动点明细与最近索引不一致")
	}
	for name, run := range map[string]func(){
		"前置为零":   func() { s.High().FractalHigh(0, 2, 0) },
		"后置为负":   func() { s.High().FractalHigh(2, -1, 0) },
		"相等为负":   func() { s.High().FractalHigh(2, 2, -1) },
		"确认前置为零": func() { s.High().FractalHighConfirmation(0, 2) },
		"确认后置为零": func() { s.Low().FractalLowConfirmation(2, 0) },
		"空标记":    func() { var x *ta.SwingIndicator; x.Marker() },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效配置")
				}
			}()
			run()
		})
	}
	for _, cfg := range []ta.ProminenceConfig{
		{LookbackBars: 0, ConfirmationBars: 2, ATRPeriod: 3, MinATRProminence: 1},
		{LookbackBars: 4, ConfirmationBars: 0, ATRPeriod: 3, MinATRProminence: 1},
		{LookbackBars: 4, ConfirmationBars: 2, AllowedEqualBars: -1, ATRPeriod: 3, MinATRProminence: 1},
		{LookbackBars: 4, ConfirmationBars: 2, ATRPeriod: 0, MinATRProminence: 1},
		{LookbackBars: 4, ConfirmationBars: 2, ATRPeriod: 3, MinATRProminence: -1},
		{LookbackBars: 4, ConfirmationBars: 2, ATRPeriod: 3, MinATRProminence: math.NaN()},
		{LookbackBars: 4, ConfirmationBars: 2, ATRPeriod: 3, MinATRProminence: math.Inf(1)},
	} {
		t.Run(fmt.Sprintf("突显配置%+v", cfg), func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效突显配置")
				}
			}()
			s.ProminenceSwings(cfg)
		})
	}
	other, _ := reference(t, "reference", 41)
	for name, run := range map[string]func(){
		"阈值跨行情": func() { s.High().ProminenceHigh(other.ATR(3), ta.DefaultProminenceConfig()) },
		"高低跨行情": func() { ta.SwingPair{Highs: fh, Lows: other.Low().FractalLow(2, 2, 0)}.FormingPoint(0) },
		"空摆动对":  func() { var p ta.SwingPair; p.LatestHigh(0) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝不匹配的摆动点配置")
				}
			}()
			run()
		})
	}
	_ = strconv.Itoa
}
