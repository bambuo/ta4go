package ta_test

import (
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 支撑阻力的回撤与成交量分布按预热、有界与确定性验证。
func TestSupportResistanceWarmupAndBounds(t *testing.T) {
	for _, data := range []struct {
		name string
		n    int
	}{{"varied", 128}, {"reference", 41}} {
		s, _ := reference(t, data.name, data.n)
		defaultRetracement := s.SwingRetracement(parse(t, ".382"))
		fractalRetracement := s.FractalSwings(2, 2, 0).Retracement(parse(t, ".618"))
		if defaultRetracement.UnstableBars() != 14 || fractalRetracement.UnstableBars() != 4 {
			t.Fatalf("%s 回撤预热为 %d 和 %d，应为 14 和 4",
				data.name, defaultRetracement.UnstableBars(), fractalRetracement.UnstableBars())
		}
		kdeDefault := s.VolumeProfileKDE(parse(t, "2.5"))
		kdeCustom := ta.NewVolumeProfileKDE(s.TypicalPrice(), s.Volume(), 10, parse(t, "1.5"))
		kdeZero := s.VolumeProfileKDE(num.Int(0))
		if kdeDefault.UnstableBars() != 0 || kdeCustom.UnstableBars() != 9 || kdeZero.UnstableBars() != 0 {
			t.Fatalf("%s 成交量分布预热不符", data.name)
		}
		minPrice, maxPrice := math.Inf(1), math.Inf(-1)
		for i := range s.Len() {
			low, high := s.Bar(i).Low.Float64(), s.Bar(i).High.Float64()
			minPrice, maxPrice = math.Min(minPrice, low), math.Max(maxPrice, high)
		}
		for i := range s.Len() {
			for j, indicator := range []ta.Indicator{defaultRetracement, fractalRetracement} {
				value := indicator.Value(i).Float64()
				if i < indicator.UnstableBars() {
					if !math.IsNaN(value) {
						t.Fatalf("%s 第 %d 根回撤 %d 在预热内应为 NaN", data.name, i, j)
					}
					continue
				}
				if math.IsInf(value, 0) {
					t.Fatalf("%s 第 %d 根回撤 %d 为无穷大", data.name, i, j)
				}
			}
			query := s.Close().Value(i).Sub(parse(t, "1.25"))
			for j, kde := range []*ta.VolumeProfileKDE{kdeDefault, kdeCustom, kdeZero} {
				value, density, mode := kde.Value(i), kde.DensityAtPrice(i, query), kde.ModePrice(i)
				for name, v := range map[string]num.Num{"密度": value, "点密度": density, "众数价": mode} {
					if math.IsInf(v.Float64(), 0) {
						t.Fatalf("%s 第 %d 根分布 %d 的%s为无穷大", data.name, i, j, name)
					}
				}
				if i >= kde.UnstableBars() && !value.IsNaN() && value.Float64() < 0 {
					t.Fatalf("%s 第 %d 根分布 %d 的密度为负", data.name, i, j)
				}
				if !mode.IsNaN() && (mode.Float64() < minPrice-1e-9 || mode.Float64() > maxPrice+1e-9) {
					t.Fatalf("%s 第 %d 根分布 %d 的众数价 %g 超出价格范围 [%g, %g]",
						data.name, i, j, mode.Float64(), minPrice, maxPrice)
				}
			}
		}
		// 同输入重建一致。
		again := s.SwingRetracement(parse(t, ".382"))
		for i := range s.Len() {
			left, right := defaultRetracement.Value(i), again.Value(i)
			if !left.Equal(right) && !(left.IsNaN() && right.IsNaN()) {
				t.Fatalf("%s 第 %d 根的回撤值不可复现", data.name, i)
			}
		}
	}
}

func TestSupportResistanceValidation(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	other, _ := reference(t, "varied", 128)
	pair := s.FractalSwings(2, 2, 0)
	for _, ratio := range []num.Num{num.Double(-.01), parse(t, "1.01"), num.NaN()} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效回撤比例")
				}
			}()
			pair.Retracement(ratio)
		}()
	}
	for _, bandwidth := range []num.Num{num.Int(-1), num.NaN()} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效密度带宽")
				}
			}()
			s.VolumeProfileKDE(bandwidth)
		}()
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("应拒绝跨行情的成交量分布")
			}
		}()
		ta.NewVolumeProfileKDE(s.Close(), other.Volume(), 0, num.Int(1))
	}()
	empty, _ := ta.NewSeries(nil)
	if x := empty.VolumeProfileKDE(num.Int(1)); x.UnstableBars() != 0 || !x.Value(0).IsNaN() || !x.DensityAtPrice(0, num.Int(1)).IsNaN() || !x.ModePrice(0).IsNaN() {
		t.Fatal("空行情成交量分布应返回 NaN")
	}
}

// 双精度与十进制下的成交量分布应给出一致结果（末位舍入容差）。
func TestVolumeProfileNumericModesAgree(t *testing.T) {
	_, rows := reference(t, "varied", 128)
	bars := make([]ta.Bar, len(rows)-1)
	for i, row := range rows[1:] {
		read := func(j int) num.Num {
			v, err := strconv.ParseFloat(row[j], 64)
			if err != nil {
				t.Fatal(err)
			}
			return num.Double(v)
		}
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(i+1)*60, 0), Open: read(0), High: read(1), Low: read(2), Close: read(3), Volume: read(4)}
	}
	doubleSeries, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	decimalSeries, _ := reference(t, "varied", 128)
	doubleKDE := doubleSeries.VolumeProfileKDE(num.Double(2.5))
	decimalKDE := decimalSeries.VolumeProfileKDE(parse(t, "2.5"))
	for i := range doubleSeries.Len() {
		left, right := doubleKDE.Value(i), decimalKDE.Value(i)
		if left.IsNaN() != right.IsNaN() {
			t.Fatalf("第 %d 根的 NaN 位置在两种精度下不一致", i)
		}
		if !left.IsNaN() && math.Abs(left.Float64()-right.Float64()) > 1e-9*math.Max(1, math.Abs(right.Float64())) {
			t.Fatalf("第 %d 根的密度 %.17g 与十进制结果 %.17g 偏差过大", i, left.Float64(), right.Float64())
		}
	}
}
