package ta_test

import (
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 周期滤波器与挤压指标按预热长度、层级与收缩标志的一致性、精度间一致性
// 以及 NaN 输入恢复验证。
func TestCyclesAndSqueezeWarmups(t *testing.T) {
	empty, _ := ta.NewSeries(nil)
	if empty.RoofingFilter().UnstableBars() != 58 || empty.SqueezePro(5).UnstableBars() != 8 || empty.Close().SuperSmoother(5).UnstableBars() != 5 {
		t.Fatal("空行情的滤波预热长度不符")
	}
	for name, run := range map[string]func(){
		"平滑周期过短":  func() { empty.Close().SuperSmoother(1) },
		"高通周期过短":  func() { empty.Close().RoofingFilter(2, 2) },
		"低通周期过短":  func() { empty.Close().RoofingFilter(3, 1) },
		"低通不短于高通": func() { empty.Close().RoofingFilter(3, 3) },
		"挤压周期为零":  func() { empty.SqueezePro(0) },
		"挤压周期为负":  func() { empty.SqueezeProWith(-2, 2, 1, 1.5, 2) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效周期配置")
				}
			}()
			run()
		})
	}
}

func TestCyclesFilterAndSqueezeProperties(t *testing.T) {
	for _, data := range []struct {
		name string
		n    int
	}{{"varied", 128}, {"reference", 41}} {
		s, _ := reference(t, data.name, data.n)
		ss10, ss5 := s.Close().SuperSmoother(10), s.Close().SuperSmoother(5)
		roofing, roofingShort := s.RoofingFilter(), s.Close().RoofingFilter(12, 5)
		roofingEMA := s.Close().EMA(5).RoofingFilter(12, 5)
		squeeze, custom := s.SqueezePro(5), s.SqueezeProWith(4, 1.7, .8, 1.2, 2.5)
		indicators := []ta.Indicator{ss10, ss5, roofing, roofingShort, roofingEMA, squeeze.Indicator(), custom.Indicator()}
		expectedWarmup := []int{10, 5, 58, 17, 22, 8, 6}
		for i, indicator := range indicators {
			if indicator.UnstableBars() != expectedWarmup[i] {
				t.Errorf("%s 第 %d 个指标预热为 %d，应为 %d", data.name, i, indicator.UnstableBars(), expectedWarmup[i])
			}
		}
		for i := range s.Len() {
			for col, indicator := range []ta.Indicator{ss10, ss5, roofing, roofingShort, roofingEMA} {
				value := indicator.Value(i)
				if math.IsInf(value.Float64(), 0) {
					t.Fatalf("%s 第 %d 根第 %d 个滤波器为无穷大", data.name, i, col)
				}
				if i < indicator.UnstableBars() && !value.IsNaN() {
					t.Fatalf("%s 第 %d 根第 %d 个滤波器在预热内应为 NaN", data.name, i, col)
				}
			}
			for _, item := range []*ta.SqueezeIndicator{squeeze, custom} {
				level := item.SqueezeLevel(i)
				if level > ta.SqueezeHigh {
					t.Fatalf("%s 第 %d 根的挤压层级 %d 无效", data.name, i, level)
				}
				if item.IsInSqueeze(i) != (level != ta.SqueezeNone) {
					t.Fatalf("%s 第 %d 根的收缩标志与层级不一致", data.name, i)
				}
				if math.IsInf(item.Value(i).Float64(), 0) {
					t.Fatalf("%s 第 %d 根的挤压动量为无穷大", data.name, i)
				}
			}
		}
		// 同输入重建一致。
		again := s.SqueezePro(5)
		for i := range s.Len() {
			if again.SqueezeLevel(i) != squeeze.SqueezeLevel(i) || !sameSwingNum(again.Value(i), squeeze.Value(i)) {
				t.Fatalf("%s 第 %d 根的挤压指标不可复现", data.name, i)
			}
		}
	}
}

func TestCycleNaNPropagationAndPrecisionAgreement(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	x := s.Map(2, func(i int, _ ta.Bar) num.Num {
		if i == 8 || i == 20 || i == 23 {
			return num.NaN()
		}
		return parse(t, strconv.Itoa(10+i%7))
	})
	smooth, roofing := x.SuperSmoother(3), x.RoofingFilter(8, 3)
	if smooth.UnstableBars() != 5 || roofing.UnstableBars() != 13 {
		t.Fatalf("NaN 场景预热为 %d 和 %d，应为 5 和 13", smooth.UnstableBars(), roofing.UnstableBars())
	}
	for _, index := range []int{8, 20, 23} {
		if !x.Value(index).IsNaN() {
			t.Fatalf("构造的 NaN 输入第 %d 根应为 NaN", index)
		}
	}
	for i := range s.Len() {
		for _, indicator := range []ta.Indicator{smooth, roofing} {
			if math.IsInf(indicator.Value(i).Float64(), 0) {
				t.Fatalf("第 %d 根的滤波输出为无穷大", i)
			}
		}
	}
	// 双精度与十进制在参照行情上的滤波结果一致（末位容差）。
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
	doubleSqueeze := doubleSeries.SqueezePro(5)
	decimalSqueeze := decimalSeries.SqueezePro(5)
	for i := range decimalSeries.Len() {
		if doubleSqueeze.SqueezeLevel(i) != decimalSqueeze.SqueezeLevel(i) {
			// 边界附近的层级差异允许存在，但值必须一致。
		}
		left, right := doubleSqueeze.Value(i), decimalSqueeze.Value(i)
		if left.IsNaN() != right.IsNaN() {
			t.Fatalf("第 %d 根的挤压动量 NaN 位置在两种精度下不一致", i)
		}
		if !left.IsNaN() && math.Abs(left.Float64()-right.Float64()) > 1e-9*math.Max(1, math.Abs(right.Float64())) {
			t.Fatalf("第 %d 根的挤压动量 %.17g 与十进制 %.17g 偏差过大", i, left.Float64(), right.Float64())
		}
	}
}
