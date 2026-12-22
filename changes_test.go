package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func changesFinite(value num.Num) bool {
	number := value.Float64()
	return !value.IsNaN() && !math.IsNaN(number) && !math.IsInf(number, 0)
}

func changesApprox(got, want float64) bool {
	if math.IsNaN(got) || math.IsNaN(want) {
		return math.IsNaN(got) && math.IsNaN(want)
	}
	if math.IsInf(got, 0) || math.IsInf(want, 0) {
		return got == want
	}
	scale := math.Max(1, math.Max(math.Abs(got), math.Abs(want)))
	return math.Abs(got-want) <= 1e-7*scale
}

func changesExpectWarmup(t *testing.T, name string, indicator ta.Indicator, warm int) {
	t.Helper()
	if got := indicator.UnstableBars(); got != warm {
		t.Fatalf("%s 的预热长度为 %d，预期 %d", name, got, warm)
	}
}

func changesExpectNaNBefore(t *testing.T, name string, indicator ta.Indicator, warm int) {
	t.Helper()
	for i := 0; i < warm; i++ {
		if !indicator.Value(i).IsNaN() {
			t.Fatalf("%s 第 %d 根处于预热期，得到 %s，应为 NaN", name, i, indicator.Value(i))
		}
	}
}

// 变化、赫斯特、累积和与动态时间规整指标按性质验证：周期增长率公式与总回报乘法关系、
// 有界赫斯特指数、非负 CUSUM、DTW 非负性/自距离为零/预热规则及空序列安全。
func TestChangesIndicatorsBehavior(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	c := s.Close()

	growth := c.PeriodicalGrowthRate(5)
	changesExpectWarmup(t, "PeriodicalGrowthRate(5)", growth.Indicator, 5)
	periods := s.Len() / 5
	for i := 0; i < s.Len(); i++ {
		value := growth.Value(i)
		if i < 5 || i/5 >= periods {
			if !value.IsNaN() {
				t.Fatalf("周期增长率第 %d 根应因不足完整周期或越界为 NaN，得到 %s", i, value)
			}
			continue
		}
		if !changesFinite(value) {
			t.Fatalf("周期增长率第 %d 根应为有限值，得到 %s", i, value)
		}
		old := c.Value(i - 5)
		current := c.Value(i)
		exponent := 1.0
		if offset := i % 5; offset != 0 {
			exponent = 5 / float64(offset)
		}
		ratio := (current.Float64()-old.Float64())/old.Float64() + 1
		want := math.Pow(ratio, exponent) - 1
		if !changesApprox(value.Float64(), want) {
			t.Fatalf("周期增长率第 %d 根为 %s，按公式应为 %g", i, value, want)
		}
	}
	product := c.Value(0).FromFloat(1)
	for i := 1; i < periods; i++ {
		product = product.Mul(growth.Value(i * 5).Add(num.Int(1)))
	}
	wantTotal := product.Pow(product.FromFloat(1).Div(num.Int(int64(periods))))
	if !growth.TotalReturn.Equal(wantTotal) {
		t.Fatalf("周期增长率总回报为 %s，应为各完整周期因子几何平均 %s", growth.TotalReturn, wantTotal)
	}

	volumeGrowth := s.Volume().PeriodicalGrowthRate(4)
	changesExpectWarmup(t, "PeriodicalGrowthRate(4)", volumeGrowth.Indicator, 4)
	volumePeriods := s.Len() / 4
	for i := 0; i < s.Len(); i++ {
		value := volumeGrowth.Value(i)
		if i < 4 || i/4 >= volumePeriods {
			if !value.IsNaN() {
				t.Fatalf("成交量周期增长率第 %d 根应为 NaN，得到 %s", i, value)
			}
			continue
		}
		if !changesFinite(value) {
			t.Fatalf("成交量周期增长率第 %d 根应为有限值，得到 %s", i, value)
		}
	}

	flat := s.Constant(num.Double(10))
	flatGrowth := flat.PeriodicalGrowthRate(5)
	if !changesApprox(flatGrowth.TotalReturn.Float64(), 1) {
		t.Fatalf("常量序列周期总回报应为 1，得到 %s", flatGrowth.TotalReturn)
	}
	for i := 5; i < s.Len(); i++ {
		if i/5 >= periods {
			continue
		}
		if !changesApprox(flatGrowth.Value(i).Float64(), 0) {
			t.Fatalf("常量序列周期增长率第 %d 根应为 0，得到 %s", i, flatGrowth.Value(i))
		}
	}

	hurst := c.HurstWithLag(10, 5)
	changesExpectWarmup(t, "HurstWithLag", hurst, 9)
	changesExpectNaNBefore(t, "HurstWithLag", hurst, 9)
	for i := 9; i < s.Len(); i++ {
		value := hurst.Value(i)
		if !changesFinite(value) || value.Float64() < 0 || value.Float64() > 1 {
			t.Fatalf("Hurst 指数第 %d 根应为 [0, 1] 内有限值，得到 %s", i, value)
		}
	}
	volumeHurst := s.Volume().HurstExponent(12)
	changesExpectWarmup(t, "HurstExponent", volumeHurst, 11)
	changesExpectNaNBefore(t, "HurstExponent", volumeHurst, 11)
	for i := 11; i < s.Len(); i++ {
		value := volumeHurst.Value(i)
		if !changesFinite(value) || value.Float64() < 0 || value.Float64() > 1 {
			t.Fatalf("成交量赫斯特指数第 %d 根应为 [0, 1] 内有限值，得到 %s", i, value)
		}
	}

	for _, tc := range []struct {
		name      string
		indicator ta.Indicator
		warm      int
	}{
		{"CUSUM", c.CUSUM(num.Int(100), parse(t, ".25")), 0},
		{"CUSUMWith", c.CUSUMWith(parse(t, "12.5"), parse(t, ".1"), parse(t, "1.25"), parse(t, ".8")), 0},
		{"SMA CUSUM", c.SMA(3).CUSUM(num.Int(111), parse(t, ".2")), 2},
		{"Volume CUSUM", s.Volume().CUSUM(num.Int(500), num.Int(5)), 0},
	} {
		changesExpectWarmup(t, tc.name, tc.indicator, tc.warm)
		changesExpectNaNBefore(t, tc.name, tc.indicator, tc.warm)
		for i := tc.warm; i < s.Len(); i++ {
			value := tc.indicator.Value(i)
			if !changesFinite(value) || value.Float64() < 0 {
				t.Fatalf("%s 第 %d 根应为非负有限值，得到 %s", tc.name, i, value)
			}
		}
	}
	flatCUSUM := flat.CUSUM(num.Int(10), num.Int(0))
	for i := 0; i < s.Len(); i++ {
		if !changesFinite(flatCUSUM.Value(i)) || !flatCUSUM.Value(i).IsZero() {
			t.Fatalf("价格始终等于目标的 CUSUM 第 %d 根应为零，得到 %s", i, flatCUSUM.Value(i))
		}
	}

	dtwConfigs := make([]struct {
		name string
		cfg  ta.DTWConfig
	}, 0, 8)
	for norm := 0; norm < 2; norm++ {
		for squared := 0; squared < 2; squared++ {
			for path := 0; path < 2; path++ {
				name := "原值"
				if norm == 1 {
					name = "标准化"
				}
				name += "绝对"
				if squared == 1 {
					name += "平方"
				}
				if path == 1 {
					name += "平均"
				} else {
					name += "总成本"
				}
				dtwConfigs = append(dtwConfigs, struct {
					name string
					cfg  ta.DTWConfig
				}{name, ta.DTWConfig{
					Standardize:  norm == 1,
					Squared:      squared == 1,
					ByPathLength: path == 1,
					Unrestricted: squared == 0,
					Radius:       squared * 2,
				}})
			}
		}
	}
	for _, tc := range dtwConfigs {
		distance := c.DynamicTimeWarping(s.High(), 6, tc.cfg)
		changesExpectWarmup(t, "DTW-"+tc.name, distance, 5)
		changesExpectNaNBefore(t, "DTW-"+tc.name, distance, 5)
		for i := 5; i < s.Len(); i++ {
			value := distance.Value(i)
			if !changesFinite(value) || value.Float64() < 0 {
				t.Fatalf("DTW-%s 第 %d 根应为非负有限值，得到 %s", tc.name, i, value)
			}
		}
		identical := c.DynamicTimeWarping(c, 6, tc.cfg)
		for i := 5; i < s.Len(); i++ {
			if !changesFinite(identical.Value(i)) || !identical.Value(i).IsZero() {
				t.Fatalf("DTW-%s 对相同序列第 %d 根距离应为零，得到 %s", tc.name, i, identical.Value(i))
			}
		}
	}

	shapeSmall := c.DynamicTimeWarping(s.Open(), 5, ta.ShapeComparison(0))
	changesExpectWarmup(t, "ShapeComparison(0)", shapeSmall, 4)
	changesExpectNaNBefore(t, "ShapeComparison(0)", shapeSmall, 4)
	for i := 4; i < s.Len(); i++ {
		value := shapeSmall.Value(i)
		if !changesFinite(value) || value.Float64() < 0 {
			t.Fatalf("ShapeComparison(0) 第 %d 根应为非负有限值，得到 %s", i, value)
		}
	}
	shapeLarge := c.DynamicTimeWarping(s.Volume(), 7, ta.ShapeComparison(1))
	changesExpectWarmup(t, "ShapeComparison(1)", shapeLarge, 6)
	changesExpectNaNBefore(t, "ShapeComparison(1)", shapeLarge, 6)
	for i := 6; i < s.Len(); i++ {
		value := shapeLarge.Value(i)
		if !changesFinite(value) || value.Float64() < 0 {
			t.Fatalf("ShapeComparison(1) 第 %d 根应为非负有限值，得到 %s", i, value)
		}
	}
}

func TestChangesIndicatorsDeterministic(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	build := func() []struct {
		name      string
		indicator ta.Indicator
	} {
		c := s.Close()
		return []struct {
			name      string
			indicator ta.Indicator
		}{
			{"PeriodicalGrowth", c.PeriodicalGrowthRate(5).Indicator},
			{"Hurst", c.HurstWithLag(10, 5)},
			{"CUSUM", c.CUSUM(num.Int(100), parse(t, ".25"))},
			{"DTW", c.DynamicTimeWarping(s.High(), 6, ta.DTWConfig{Standardize: true, Squared: true, ByPathLength: true, Radius: 1})},
			{"ShapeComparison", c.DynamicTimeWarping(s.Open(), 5, ta.ShapeComparison(0))},
		}
	}
	first, second := build(), build()
	for index := range first {
		left, right := first[index], second[index]
		if left.name != right.name {
			t.Fatalf("第 %d 项名称不一致：%s/%s", index, left.name, right.name)
		}
		if left.indicator.UnstableBars() != right.indicator.UnstableBars() {
			t.Fatalf("%s 两次预热长度不一致：%d/%d", left.name, left.indicator.UnstableBars(), right.indicator.UnstableBars())
		}
		for i := 0; i < s.Len(); i++ {
			a, b := left.indicator.Value(i), right.indicator.Value(i)
			if !(a.IsNaN() && b.IsNaN() || a.Equal(b)) {
				t.Fatalf("%s 第 %d 根重复计算结果不一致：%s/%s", left.name, i, a, b)
			}
		}
	}
}

func TestChangesIndicatorsValidationAndEmpty(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	c := s.Close()
	for name, run := range map[string]func(){
		"周期增长率零周期":  func() { c.PeriodicalGrowthRate(0) },
		"赫斯特窗口过短":   func() { c.HurstWithLag(2, 1) },
		"赫斯特滞后越界":   func() { c.HurstWithLag(5, 5) },
		"累积和负容差":    func() { c.CUSUM(num.Int(100), num.Int(-1)) },
		"累积和零截断":    func() { c.CUSUMWith(num.Int(100), num.Int(0), num.Int(0), parse(t, ".9")) },
		"累积和衰减越界":   func() { c.CUSUMWith(num.Int(100), num.Int(0), num.Int(3), num.Int(1)) },
		"DTW负半径":    func() { c.DynamicTimeWarping(s.High(), 5, ta.DTWConfig{Radius: -1}) },
		"DTW无限制带半径": func() { c.DynamicTimeWarping(s.High(), 5, ta.DTWConfig{Unrestricted: true, Radius: 1}) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("无效参数应触发异常")
				}
			}()
			run()
		})
	}

	empty, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal("构造空行情失败", err)
	}
	emptyClose := empty.Close()
	growth := emptyClose.PeriodicalGrowthRate(5)
	if growth.UnstableBars() != 5 || growth.Indicator.Series().Len() != 0 || !growth.TotalReturn.IsNaN() {
		t.Fatalf("空行情周期增长率应保留空输出、预热 5 且总回报为 NaN，得到 %d/%d/%s",
			growth.UnstableBars(), growth.Indicator.Series().Len(), growth.TotalReturn)
	}
	for name, indicator := range map[string]ta.Indicator{
		"空Hurst": emptyClose.HurstWithLag(10, 5),
		"空CUSUM": emptyClose.CUSUM(num.Int(100), num.Int(0)),
		"空DTW":   emptyClose.DynamicTimeWarping(empty.High(), 5, ta.DTWConfig{Unrestricted: true}),
	} {
		if indicator.Series().Len() != 0 {
			t.Fatalf("%s 应保留空序列长度，得到 %d", name, indicator.Series().Len())
		}
	}
}
