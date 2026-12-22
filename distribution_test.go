package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func distributionFinite(value num.Num) bool {
	number := value.Float64()
	return !value.IsNaN() && !math.IsNaN(number) && !math.IsInf(number, 0)
}

func distributionSameNum(left, right num.Num) bool {
	return left.IsNaN() && right.IsNaN() || left.Equal(right)
}

func distributionApprox(got, want float64) bool {
	if math.IsNaN(got) || math.IsNaN(want) {
		return math.IsNaN(got) && math.IsNaN(want)
	}
	if math.IsInf(got, 0) || math.IsInf(want, 0) {
		return got == want
	}
	scale := math.Max(1, math.Max(math.Abs(got), math.Abs(want)))
	return math.Abs(got-want) <= 1e-9*scale
}

// 分布类指标按性质验证：指数加权矩的预热与非负性、收益预测状态的一致性、
// 样本预测矩与分位单调性，以及仿射变换（含负倍率）对矩和分位的正确作用。
func TestDistributionIndicatorsBehavior(t *testing.T) {
	s, _ := reference(t, "reference", 41)

	for _, tc := range []struct {
		name      string
		moments   ta.EWMAMoments
		warm      int
		sourceLen int
	}{
		{"收益", s.Close().EWMAVariance(6, .91), 5, s.Len()},
		{"成交量", s.Volume().EWMAVariance(3, .94), 2, s.Len()},
	} {
		if tc.moments.Mean.UnstableBars() != tc.warm || tc.moments.Variance.UnstableBars() != tc.warm {
			t.Fatalf("%s EWMAVariance 预热为 %d/%d，预期 %d", tc.name, tc.moments.Mean.UnstableBars(), tc.moments.Variance.UnstableBars(), tc.warm)
		}
		for i := 0; i < tc.warm; i++ {
			if !tc.moments.Mean.Value(i).IsNaN() || !tc.moments.Variance.Value(i).IsNaN() {
				t.Fatalf("%s EWMAVariance 第 %d 根处于预热期，均值/方差应为 NaN，得到 %s/%s", tc.name, i, tc.moments.Mean.Value(i), tc.moments.Variance.Value(i))
			}
		}
		for i := tc.warm; i < tc.sourceLen; i++ {
			mean, variance := tc.moments.Mean.Value(i), tc.moments.Variance.Value(i)
			if !distributionFinite(mean) || !distributionFinite(variance) {
				t.Fatalf("%s EWMAVariance 第 %d 根应为有限值，得到 %s/%s", tc.name, i, mean, variance)
			}
			if variance.Float64() < 0 {
				t.Fatalf("%s EWMAVariance 第 %d 根方差为负：%s", tc.name, i, variance)
			}
		}
	}

	flat := s.Constant(num.Double(7)).EWMAVariance(6, .91)
	for i := 0; i < 5; i++ {
		if !flat.Mean.Value(i).IsNaN() || !flat.Variance.Value(i).IsNaN() {
			t.Fatalf("常量序列 EWMAVariance 第 %d 根预热期应为 NaN", i)
		}
	}
	for i := 5; i < s.Len(); i++ {
		if !distributionApprox(flat.Mean.Value(i).Float64(), 7) {
			t.Fatalf("常量序列 EWMAVariance 第 %d 根均值应为 7，得到 %s", i, flat.Mean.Value(i))
		}
		if !distributionApprox(flat.Variance.Value(i).Float64(), 0) {
			t.Fatalf("常量序列 EWMAVariance 第 %d 根方差应为 0，得到 %s", i, flat.Variance.Value(i))
		}
	}

	returns := s.Close().LogReturn(1)
	if returns.UnstableBars() != 1 {
		t.Fatalf("对数收益预热为 %d，应为 1", returns.UnstableBars())
	}
	if !returns.Value(0).IsNaN() {
		t.Fatalf("对数收益第 0 根应为 NaN，得到 %s", returns.Value(0))
	}
	for i := 1; i < s.Len(); i++ {
		if !distributionFinite(returns.Value(i)) {
			t.Fatalf("对数收益第 %d 根应为有限值，得到 %s", i, returns.Value(i))
		}
	}

	state := returns.EWMAReturnForecast(5, .94, false)
	rolling := returns.EWMAReturnForecast(5, .94, true)
	if state.UnstableBars() != 5 || rolling.UnstableBars() != 5 {
		t.Fatalf("收益预测状态预热为 %d/%d，应为 5", state.UnstableBars(), rolling.UnstableBars())
	}
	driftDifferenceObserved := false
	for i := 0; i < s.Len(); i++ {
		left, right := state.Value(i), rolling.Value(i)
		if left.Index != i || right.Index != i {
			t.Fatalf("第 %d 根预测状态索引应为自身：%d/%d", i, left.Index, right.Index)
		}
		if left.Observations < 0 || left.Observations > i+1 || right.Observations < 0 || right.Observations > i+1 {
			t.Fatalf("第 %d 根观测计数无效：%d/%d", i, left.Observations, right.Observations)
		}
		if i < 5 {
			for _, st := range []ta.ReturnForecastState{left, right} {
				if st.Stable {
					t.Fatalf("第 %d 根处于预热期，预测状态不应稳定：%+v", i, st)
				}
				if !st.Mean.IsNaN() || !st.Drift.IsNaN() || !st.Variance.IsNaN() || !st.Volatility.IsNaN() {
					t.Fatalf("第 %d 根不稳定状态应全部为 NaN：%+v", i, st)
				}
			}
			continue
		}
		for _, st := range []ta.ReturnForecastState{left, right} {
			if !st.Stable {
				t.Fatalf("第 %d 根已过预热期，预测状态应稳定：%+v", i, st)
			}
			if !distributionFinite(st.Mean) || !distributionFinite(st.Drift) || !distributionFinite(st.Variance) || !distributionFinite(st.Volatility) {
				t.Fatalf("第 %d 根稳定预测状态应有限：%+v", i, st)
			}
			if st.Variance.Float64() < 0 || st.Volatility.Float64() < 0 {
				t.Fatalf("第 %d 根方差/波动率不应为负：%+v", i, st)
			}
			if !distributionSameNum(st.Volatility, st.Variance.Sqrt()) {
				t.Fatalf("第 %d 根波动率 %s 应等于方差平方根 %s", i, st.Volatility, st.Variance.Sqrt())
			}
		}
		if !left.Drift.IsZero() {
			t.Fatalf("第 %d 根零漂移模式漂移应为零，得到 %s", i, left.Drift)
		}
		if !distributionSameNum(right.Drift, right.Mean) {
			t.Fatalf("第 %d 根滚动漂移模式漂移应等于均值 %s，得到 %s", i, right.Mean, right.Drift)
		}
		if left.Stable != right.Stable || left.Observations != right.Observations ||
			!distributionSameNum(left.Mean, right.Mean) || !distributionSameNum(left.Variance, right.Variance) ||
			!distributionSameNum(left.Volatility, right.Volatility) {
			t.Fatalf("第 %d 根漂移模式不应改变预测矩：%+v / %+v", i, left, right)
		}
		if !left.Mean.IsZero() && !distributionSameNum(left.Drift, right.Drift) {
			driftDifferenceObserved = true
		}
	}
	if !driftDifferenceObserved {
		t.Fatal("未观察到零漂移和滚动漂移模式在非零均值上的差异")
	}

	repeated := returns.EWMAReturnForecast(5, .94, false)
	rebuiltSeries, _ := reference(t, "reference", 41)
	rebuilt := rebuiltSeries.Close().LogReturn(1).EWMAReturnForecast(5, .94, false)
	for i := 0; i < s.Len(); i++ {
		if !distributionSameNum(state.Value(i).Mean, repeated.Value(i).Mean) ||
			!distributionSameNum(state.Value(i).Variance, repeated.Value(i).Variance) ||
			!distributionSameNum(state.Value(i).Volatility, repeated.Value(i).Volatility) ||
			!distributionSameNum(state.Value(i).Drift, repeated.Value(i).Drift) ||
			state.Value(i).Stable != repeated.Value(i).Stable ||
			state.Value(i).Observations != repeated.Value(i).Observations {
			t.Fatalf("第 %d 根重复计算结果不一致", i)
		}
		if !distributionSameNum(state.Value(i).Mean, rebuilt.Value(i).Mean) ||
			!distributionSameNum(state.Value(i).Variance, rebuilt.Value(i).Variance) ||
			!distributionSameNum(state.Value(i).Volatility, rebuilt.Value(i).Volatility) ||
			!distributionSameNum(state.Value(i).Drift, rebuilt.Value(i).Drift) ||
			state.Value(i).Stable != rebuilt.Value(i).Stable ||
			state.Value(i).Observations != rebuilt.Value(i).Observations {
			t.Fatalf("第 %d 根重建行情结果不一致", i)
		}
	}
}

func TestForecastDistributionProperties(t *testing.T) {
	samples := []num.Num{num.Int(1), num.Int(2), num.Int(3), num.Int(4)}
	probabilities := []float64{.05, .25, .5, .75, .95}
	forecast := ta.ForecastOfSamples(3, 2, samples, probabilities...)
	if !forecast.Stable || forecast.DecisionIndex != 3 || forecast.Horizon != 2 || forecast.SampleCount != 4 {
		t.Fatalf("样本预测元数据不正确：%+v", forecast)
	}
	if !distributionApprox(forecast.Mean.Float64(), 2.5) || !distributionApprox(forecast.Median.Float64(), 2.5) {
		t.Fatalf("样本预测均值/中位数应为 2.5，得到 %s/%s", forecast.Mean, forecast.Median)
	}
	if !distributionApprox(forecast.StandardDeviation.Float64(), math.Sqrt(1.25)) {
		t.Fatalf("样本预测总体标准差应为 sqrt(1.25)，得到 %s", forecast.StandardDeviation)
	}
	previous := math.Inf(-1)
	for _, probability := range probabilities {
		if !forecast.HasQuantile(probability) {
			t.Fatalf("样本预测缺少分位 %v", probability)
		}
		quantile := forecast.Quantile(probability).Float64()
		if math.IsNaN(quantile) || math.IsInf(quantile, 0) || quantile < 1-1e-9 || quantile > 4+1e-9 {
			t.Fatalf("分位 %v 为 %g，应位于样本范围内", probability, quantile)
		}
		if quantile < previous-1e-9 {
			t.Fatalf("分位 %v 为 %g，小于前一分位 %g", probability, quantile, previous)
		}
		previous = quantile
	}

	scaled := forecast.Affine(parse(t, "-2.5"), num.Int(10))
	if !scaled.Stable || scaled.DecisionIndex != forecast.DecisionIndex || scaled.Horizon != forecast.Horizon || scaled.SampleCount != forecast.SampleCount {
		t.Fatalf("仿射变换不应改变预测元数据：%+v", scaled)
	}
	if !distributionApprox(scaled.Mean.Float64(), -2.5*2.5+10) {
		t.Fatalf("负倍率变换均值错误：%s", scaled.Mean)
	}
	if !distributionApprox(scaled.Median.Float64(), -2.5*forecast.Median.Float64()+10) {
		t.Fatalf("负倍率变换中位数错误：%s", scaled.Median)
	}
	if !distributionApprox(scaled.StandardDeviation.Float64(), 2.5*forecast.StandardDeviation.Float64()) {
		t.Fatalf("负倍率变换标准差应为绝对值倍率：%s", scaled.StandardDeviation)
	}
	complements := map[float64]float64{.05: .95, .25: .75, .5: .5, .75: .25, .95: .05}
	previous = math.Inf(-1)
	for _, probability := range probabilities {
		if !scaled.HasQuantile(probability) {
			t.Fatalf("负倍率变换缺少分位 %v", probability)
		}
		want := -2.5*forecast.Quantile(complements[probability]).Float64() + 10
		got := scaled.Quantile(probability).Float64()
		if !distributionApprox(got, want) {
			t.Fatalf("负倍率分位 %v 为 %g，应为 %g", probability, got, want)
		}
		if got < previous-1e-9 {
			t.Fatalf("负倍率变换后分位应按概率递增：%v 的 %g 小于前值 %g", probability, got, previous)
		}
		previous = got
	}

	reversed := forecast.Scale(num.Int(-2))
	if !distributionApprox(reversed.Mean.Float64(), -5) || !distributionApprox(reversed.StandardDeviation.Float64(), 2*forecast.StandardDeviation.Float64()) {
		t.Fatalf("负缩放后的均值或标准差不正确：%+v", reversed)
	}
	if reversed.HasQuantile(.1) {
		t.Fatal("原始预测不存在的分位不应凭空出现")
	}

	if unstable := ta.ForecastOfSamples(0, 1, []num.Num{num.NaN()}); unstable.Stable {
		t.Fatal("全部缺失样本的预测不应稳定")
	}
	if unstable := ta.ForecastOfSamples(0, 1, nil); unstable.Stable {
		t.Fatal("空样本列表的预测不应稳定")
	}
}

func TestDistributionValidation(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	c := s.Close()
	samples := []num.Num{num.Int(1), num.Int(2)}
	for name, run := range map[string]func(){
		"零衰减":    func() { c.EWMAVariance(3, 0) },
		"单位衰减":   func() { c.EWMAVariance(3, 1) },
		"零周期":    func() { c.EWMAVariance(0, .5) },
		"负样本索引":  func() { ta.ForecastOfSamples(-1, 2, samples) },
		"零预测持有期": func() { ta.ForecastOfSamples(0, 0, samples) },
		"非法样本概率": func() { ta.ForecastOfSamples(0, 1, samples, 1.5) },
		"负样本概率":  func() { ta.ForecastOfSamples(0, 1, samples, -.1) },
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
}

func TestForecastQuantiles(t *testing.T) {
	f := ta.ForecastOfSamples(3, 2, []num.Num{num.NaN(), num.Int(2), num.Int(0), num.Int(4)}, .1, .5, .8)
	if !f.Stable || f.SampleCount != 3 || !f.Median.Equal(num.Int(2)) || f.HasQuantile(.25) {
		t.Fatal("样本预测的统计量不正确")
	}
	q := f.Quantiles()
	delete(q, .1)
	if !f.HasQuantile(.1) {
		t.Fatal("调用方修改了预测内部数据")
	}
	reversed := f.Scale(num.Int(-2))
	if !reversed.Quantile(.9).Equal(parse(t, "-.8")) || !reversed.HasQuantile(.2) {
		t.Fatal("负倍率变换后的分位数不正确")
	}
	if ta.ForecastOfSamples(0, 1, []num.Num{num.NaN()}).Stable {
		t.Error("缺失样本不能生成稳定预测")
	}
}

func TestForecastReset(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	x := s.Map(0, func(i int, b ta.Bar) num.Num {
		if i == 4 {
			return num.NaN()
		}
		return b.Close
	})
	states := x.EWMAReturnForecast(3, .94, false)
	for i, expected := range []int{1, 2, 3, 4, 0, 1, 2, 3} {
		v := states.Value(i)
		if v.Observations != expected || v.Stable != (expected >= 3) {
			t.Fatalf("索引 %d 的有效观测计数或预热状态错误", i)
		}
	}
}
