package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 事件互信息按确定性场景验证：完美预测的归一化互信息为一、常值预测为
// 零、偏移窗口抽样计数、边界拒绝与等频分箱。
func eventInfoTestSeries(t *testing.T) *ta.Series {
	t.Helper()
	const count = 60
	bars := make([]ta.Bar, count)
	for i := range bars {
		price := num.Double(100 + float64(i%9) + float64(i)*0.1)
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(1)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func TestEventMutualInformationPerfectPrediction(t *testing.T) {
	s := eventInfoTestSeries(t)
	target := s.MapValues(0, func(i int, _ ta.Bar) bool { return i%3 == 0 })
	perfect := s.Map(0, func(i int, _ ta.Bar) num.Num {
		if target.Value(i) {
			return num.Double(1)
		}
		return num.Double(0)
	})

	r, err := perfect.EventMutualInformation(target, 0, s.Len()-1, ta.EventInformationConfig{Bins: 2})
	if err != nil {
		t.Fatalf("完美预测评估失败：%v", err)
	}
	if r.SampleCount != s.Len() {
		t.Errorf("样本数为 %d，应为 %d", r.SampleCount, s.Len())
	}
	if math.Abs(r.NormalizedMutualInformation.Float64()-1) > 1e-12 {
		t.Errorf("完美预测的归一化互信息为 %.17g，应为 1", r.NormalizedMutualInformation.Float64())
	}
	if math.Abs(r.MutualInformationNats.Float64()-r.TargetEntropyNats.Float64()) > 1e-12 {
		t.Errorf("完美预测的互信息 %.17g 应等于目标熵 %.17g",
			r.MutualInformationNats.Float64(), r.TargetEntropyNats.Float64())
	}
	if math.Abs(r.TargetEntropyNats.Float64()-(math.Log(3)-2.0/3*math.Log(2))) > 1e-9 {
		t.Errorf("均匀三类事件的目标熵 %.17g 与解析值不符", r.TargetEntropyNats.Float64())
	}
	if rate := r.PositiveTargetRate.Float64(); math.Abs(rate-1.0/3) > 1e-12 {
		t.Errorf("正类比例为 %.17g，应为 1/3", rate)
	}
	if r.EffectiveBins != 2 {
		t.Errorf("有效分箱数为 %d，应为 2", r.EffectiveBins)
	}
}

func TestEventMutualInformationConstantPrediction(t *testing.T) {
	s := eventInfoTestSeries(t)
	target := s.MapValues(0, func(i int, _ ta.Bar) bool { return i%3 == 0 })
	constant := s.Constant(num.Double(0))

	r, err := constant.EventMutualInformation(target, 0, s.Len()-1, ta.EventInformationConfig{Bins: 2})
	if err != nil {
		t.Fatalf("常值预测评估失败：%v", err)
	}
	if r.EffectiveBins != 1 {
		t.Errorf("常值预测的有效分箱数为 %d，应为 1", r.EffectiveBins)
	}
	if r.MutualInformationNats.Float64() != 0 || r.NormalizedMutualInformation.Float64() != 0 {
		t.Errorf("常值预测的互信息与归一化互信息应均为零，实际 %s/%s",
			r.MutualInformationNats.String(), r.NormalizedMutualInformation.String())
	}
}

func TestEventMutualInformationOffsetWindow(t *testing.T) {
	s := eventInfoTestSeries(t)
	target := s.MapValues(0, func(i int, _ ta.Bar) bool { return i%3 == 0 })
	perfect := s.Map(0, func(i int, _ ta.Bar) num.Num {
		if target.Value(i) {
			return num.Double(1)
		}
		return num.Double(0)
	})

	shifted, err := perfect.EventMutualInformation(target, 0, s.Len()-1,
		ta.EventInformationConfig{StartOffset: 1, EndOffset: 2, Bins: 2})
	if err != nil {
		t.Fatalf("偏移窗口评估失败：%v", err)
	}
	if shifted.SampleCount != s.Len()-2 {
		t.Errorf("偏移 [1,2] 的样本数为 %d，应为 %d", shifted.SampleCount, s.Len()-2)
	}
	if shifted.NormalizedMutualInformation.Float64() < 0 || shifted.NormalizedMutualInformation.Float64() > 1+1e-12 {
		t.Errorf("归一化互信息 %.17g 应位于 [0, 1]", shifted.NormalizedMutualInformation.Float64())
	}
}

func TestEventMutualInformationBoundsAndEqualFrequency(t *testing.T) {
	s := eventInfoTestSeries(t)
	pred := s.Map(6, func(i int, _ ta.Bar) num.Num { return s.Close().Value(i) })
	target := s.MapValues(2, func(i int, _ ta.Bar) bool { return i%5 == 1 })
	strict := ta.EventInformationConfig{Bins: 2, Strict: true}
	if _, err := pred.EventMutualInformation(target, 0, s.Len()-1, strict); err == nil {
		t.Fatal("严格模式应拒绝预热期内的窗口")
	}
	if _, err := pred.EventMutualInformation(target, 6, s.Len()-1, strict); err != nil {
		t.Fatalf("预热期之后的严格评估应成功：%v", err)
	}

	equal, err := pred.EventMutualInformation(target, 6, s.Len()-1,
		ta.EventInformationConfig{Bins: 4, EqualFrequency: true})
	if err != nil {
		t.Fatalf("等频分箱评估失败：%v", err)
	}
	if equal.EffectiveBins != 4 {
		t.Errorf("等频分箱的有效分箱数为 %d，应为 4", equal.EffectiveBins)
	}
	if equal.NormalizedMutualInformation.Float64() < 0 || equal.NormalizedMutualInformation.Float64() > 1+1e-12 {
		t.Errorf("归一化互信息 %.17g 应位于 [0, 1]", equal.NormalizedMutualInformation.Float64())
	}
	if equal.MutualInformationNats.Float64() < 0 || equal.TargetEntropyNats.Float64() < 0 {
		t.Error("互信息与目标熵不应为负")
	}

	// 预测含非有限值时整体结果不可用，指标以 NaN 传播。
	withNaN := s.Map(0, func(i int, bar ta.Bar) num.Num {
		if i == 12 {
			return num.NaN()
		}
		return bar.Close
	})
	nanResult, err := withNaN.EventMutualInformation(target, 0, s.Len()-1, ta.EventInformationConfig{Bins: 4})
	if err != nil {
		t.Fatalf("含 NaN 的预测评估失败：%v", err)
	}
	if nanResult.SampleCount != s.Len()-2 {
		t.Errorf("含 NaN 预测的样本数为 %d，应为 %d", nanResult.SampleCount, s.Len()-2)
	}
	if !math.IsNaN(nanResult.MutualInformationNats.Float64()) {
		t.Errorf("含 NaN 预测的互信息 %.17g 应以 NaN 传播", nanResult.MutualInformationNats.Float64())
	}
}
