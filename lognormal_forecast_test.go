package ta_test

import (
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

var lognormalPropertyQuantiles = []struct{ p, z float64 }{
	{.05, -1.644853626951473},
	{.25, -.6744897501960816},
	{.5, 0},
	{.75, .6744897501960816},
	{.95, 1.6448536269514724},
}

func lognormalPropertyNum(t *testing.T, value float64) num.Num {
	t.Helper()
	parsed, err := num.Parse(strconv.FormatFloat(value, 'g', -1, 64))
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func lognormalPropertySeries(t *testing.T, count int) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, count)
	for i := range bars {
		price := lognormalPropertyNum(t, 100+float64(i)*2)
		volume := lognormalPropertyNum(t, float64(1000+i))
		bars[i] = ta.Bar{
			Period: time.Minute,
			End:    time.Unix(int64(i+1)*60, 0),
			Open:   price,
			High:   price,
			Low:    price,
			Close:  price,
			Volume: volume,
		}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatalf("构造合成行情失败：%v", err)
	}
	return s
}

func lognormalPropertySource(t *testing.T, index, horizon int, mean, deviation float64, stable bool) ta.Forecast {
	t.Helper()
	if !stable {
		return ta.NewForecast(index, horizon, false, num.NaN(), num.NaN(), num.NaN(), nil)
	}
	mu := lognormalPropertyNum(t, mean)
	sigma := lognormalPropertyNum(t, deviation)
	quantiles := make(map[float64]num.Num, len(lognormalPropertyQuantiles))
	for _, entry := range lognormalPropertyQuantiles {
		quantiles[entry.p] = mu.Add(sigma.Mul(lognormalPropertyNum(t, entry.z)))
	}
	return ta.NewForecast(index, horizon, true, mu, mu, sigma, quantiles)
}

func lognormalPropertyFinitePositive(value num.Num) bool {
	number := value.Float64()
	return !math.IsNaN(number) && !math.IsInf(number, 0) && number > 0
}

func lognormalPropertyClose(got, want float64) bool {
	if math.IsNaN(got) || math.IsInf(got, 0) || math.IsNaN(want) || math.IsInf(want, 0) {
		return false
	}
	if want == 0 {
		return got == 0
	}
	return math.Abs(got-want) <= 1e-9*math.Abs(want)
}

func lognormalPropertyNumEqual(left, right num.Num) bool {
	return left.IsNaN() && right.IsNaN() || left.Equal(right)
}

func lognormalPropertyForecastEqual(left, right ta.Forecast, probabilities []float64) bool {
	if left.DecisionIndex != right.DecisionIndex || left.Horizon != right.Horizon || left.Stable != right.Stable ||
		!lognormalPropertyNumEqual(left.Mean, right.Mean) ||
		!lognormalPropertyNumEqual(left.Median, right.Median) ||
		!lognormalPropertyNumEqual(left.StandardDeviation, right.StandardDeviation) {
		return false
	}
	for _, probability := range probabilities {
		if !lognormalPropertyNumEqual(left.Quantile(probability), right.Quantile(probability)) {
			return false
		}
	}
	return true
}

func TestLognormalPriceForecastProperties(t *testing.T) {
	s := lognormalPropertySeries(t, 8)
	defaultProbabilities := []float64{.05, .25, .5, .75, .95}
	customProbabilities := []float64{.1, .9}
	source := []ta.Forecast{
		lognormalPropertySource(t, 0, 2, 0, 0, false),
		lognormalPropertySource(t, 1, 2, .001, .02, true),
		lognormalPropertySource(t, 2, 2, 0, 0, true),
		lognormalPropertySource(t, 3, 2, .002, 1e-20, true),
		lognormalPropertySource(t, 4, 2, -.003, .25, true),
		lognormalPropertySource(t, 5, 2, .003, .05, true),
		lognormalPropertySource(t, 6, 2, -.001, .1, true),
		lognormalPropertySource(t, 7, 2, 0, .02, true),
	}
	inputs := ta.PrecomputedForecast(s, 0, source)
	projected := ta.LognormalPriceForecast(s.Close(), inputs, 2)
	repeated := ta.LognormalPriceForecast(s.Close(), inputs, 2)
	custom := ta.LognormalPriceForecast(s.Close(), inputs, 2, .1, .9)
	reversed := ta.LognormalPriceForecast(s.Close(), inputs, 2, .9, .1)
	duplicated := ta.LognormalPriceForecast(s.Close(), inputs, 2, .1, .1, .9)
	if projected.UnstableBars() != 0 || custom.UnstableBars() != 0 {
		t.Fatalf("预热长度应为 0，实际默认 %d、自定义 %d", projected.UnstableBars(), custom.UnstableBars())
	}
	for i := range source {
		got := projected.Value(i)
		gotCustom := custom.Value(i)
		if !lognormalPropertyForecastEqual(got, repeated.Value(i), defaultProbabilities) {
			t.Fatalf("第 %d 根默认预测不确定", i)
		}
		if !lognormalPropertyForecastEqual(gotCustom, reversed.Value(i), customProbabilities) ||
			!lognormalPropertyForecastEqual(gotCustom, duplicated.Value(i), customProbabilities) {
			t.Fatalf("第 %d 根自定义分位预测不确定或未规范化输入顺序", i)
		}
		if got.DecisionIndex != i || got.Horizon != 2 || gotCustom.DecisionIndex != i || gotCustom.Horizon != 2 {
			t.Fatalf("第 %d 根预测元数据不符：默认 %+v，自定义 %+v", i, got, gotCustom)
		}
		if !source[i].Stable {
			if got.Stable || gotCustom.Stable || !got.Mean.IsNaN() || !got.Median.IsNaN() ||
				!got.StandardDeviation.IsNaN() || !gotCustom.Mean.IsNaN() || !gotCustom.Median.IsNaN() ||
				!gotCustom.StandardDeviation.IsNaN() {
				t.Fatalf("第 %d 根不稳定来源应产生不稳定预测：默认 %+v，自定义 %+v", i, got, gotCustom)
			}
			for _, probability := range []float64{.05, .1, .25, .5, .75, .9, .95} {
				if !got.Quantile(probability).IsNaN() || !gotCustom.Quantile(probability).IsNaN() {
					t.Fatalf("第 %d 根不稳定预测不应含分位 %g", i, probability)
				}
			}
			continue
		}
		if !got.Stable || !gotCustom.Stable {
			t.Fatalf("第 %d 根有效来源应产生稳定预测：默认 %+v，自定义 %+v", i, got, gotCustom)
		}
		if !gotCustom.Mean.Equal(got.Mean) || !gotCustom.Median.Equal(got.Median) ||
			!gotCustom.StandardDeviation.Equal(got.StandardDeviation) {
			t.Fatalf("第 %d 根自定义分位不应改变分布矩", i)
		}
		positive := []struct {
			name  string
			value num.Num
		}{
			{"默认均值", got.Mean},
			{"默认中位数", got.Median},
			{"默认 5% 分位", got.Quantile(.05)},
			{"默认 25% 分位", got.Quantile(.25)},
			{"默认 50% 分位", got.Quantile(.5)},
			{"默认 75% 分位", got.Quantile(.75)},
			{"默认 95% 分位", got.Quantile(.95)},
			{"自定义 10% 分位", gotCustom.Quantile(.1)},
			{"自定义 90% 分位", gotCustom.Quantile(.9)},
		}
		for _, item := range positive {
			if !lognormalPropertyFinitePositive(item.value) {
				t.Fatalf("第 %d 根%s应为有限正数，实际为 %s", i, item.name, item.value)
			}
		}
		deviation := got.StandardDeviation.Float64()
		if math.IsNaN(deviation) || math.IsInf(deviation, 0) || deviation < 0 {
			t.Fatalf("第 %d 根标准差应为有限非负数，实际为 %s", i, got.StandardDeviation)
		}
		if source[i].StandardDeviation.IsZero() && (!got.StandardDeviation.IsZero() || !got.Mean.Equal(got.Median)) {
			t.Fatalf("第 %d 根零离散度预测应退化到单一价格", i)
		}
		ordered := []num.Num{got.Quantile(.05), got.Quantile(.25), got.Quantile(.5), got.Quantile(.75), got.Quantile(.95)}
		for j := 1; j < len(ordered); j++ {
			if ordered[j].Less(ordered[j-1]) {
				t.Fatalf("第 %d 根默认分位非单调：%s < %s", i, ordered[j], ordered[j-1])
			}
		}
		if !ordered[2].Equal(got.Median) {
			t.Fatalf("第 %d 根 50%% 分位 %s 应等于中位数 %s", i, ordered[2], got.Median)
		}
		if got.Mean.Less(got.Median) {
			t.Fatalf("第 %d 根均值 %s 不应小于中位数 %s", i, got.Mean, got.Median)
		}
		low, high := gotCustom.Quantile(.1), gotCustom.Quantile(.9)
		if low.Less(ordered[0]) || ordered[1].Less(low) || ordered[4].Less(high) || high.Less(ordered[3]) {
			t.Fatalf("第 %d 根自定义分位应落在相邻默认分位之间：%s/%s/%s/%s", i, low, ordered[0], ordered[1], high)
		}
		if gotCustom.Median.Less(low) || high.Less(gotCustom.Median) {
			t.Fatalf("第 %d 根自定义分位未包围中位数：%s <= %s <= %s", i, low, gotCustom.Median, high)
		}
		if !got.Quantile(.1).IsNaN() || !gotCustom.Quantile(.5).IsNaN() {
			t.Fatalf("第 %d 根未请求分位应返回 NaN", i)
		}
		price := s.Bar(i).Close.Float64()
		mu, sigma := source[i].Mean.Float64(), source[i].StandardDeviation.Float64()
		expectedMean := price * math.Exp(mu+sigma*sigma/2)
		expectedMedian := price * math.Exp(mu)
		expectedDeviation := expectedMean * math.Sqrt(math.Expm1(sigma*sigma))
		if !lognormalPropertyClose(got.Mean.Float64(), expectedMean) ||
			!lognormalPropertyClose(got.Median.Float64(), expectedMedian) ||
			!lognormalPropertyClose(got.StandardDeviation.Float64(), expectedDeviation) {
			t.Fatalf("第 %d 根矩关系不符：实际 mean=%s median=%s sd=%s，预期 %g/%g/%g",
				i, got.Mean, got.Median, got.StandardDeviation, expectedMean, expectedMedian, expectedDeviation)
		}
		for j, entry := range lognormalPropertyQuantiles {
			want := price * math.Exp(mu+sigma*entry.z)
			if !lognormalPropertyClose(ordered[j].Float64(), want) {
				t.Fatalf("第 %d 根 %g 分位为 %s，预期 %g", i, entry.p, ordered[j], want)
			}
		}
	}
}

func TestLognormalPriceForecastWarmup(t *testing.T) {
	s := lognormalPropertySeries(t, 8)
	source := make([]ta.Forecast, s.Len())
	for i := range source {
		source[i] = lognormalPropertySource(t, i, 2, .001, .02, true)
	}
	checkWarmup := func(t *testing.T, projected ta.Values[ta.Forecast], warmup int) {
		t.Helper()
		if projected.UnstableBars() != warmup {
			t.Fatalf("预热长度应为 %d，实际为 %d", warmup, projected.UnstableBars())
		}
		for i := 0; i < s.Len(); i++ {
			forecast := projected.Value(i)
			if i < warmup {
				if forecast.Stable || !forecast.Mean.IsNaN() || !forecast.Median.IsNaN() || !forecast.StandardDeviation.IsNaN() {
					t.Fatalf("预热期第 %d 根应返回不稳定预测：%+v", i, forecast)
				}
				continue
			}
			if !forecast.Stable || !lognormalPropertyFinitePositive(forecast.Mean) ||
				!lognormalPropertyFinitePositive(forecast.Median) {
				t.Fatalf("预热后第 %d 根应为稳定正预测：%+v", i, forecast)
			}
		}
	}
	t.Run("来源预热", func(t *testing.T) {
		const warmup = 3
		projected := ta.LognormalPriceForecast(s.Close(), ta.PrecomputedForecast(s, warmup, source), 2)
		checkWarmup(t, projected, warmup)
	})
	t.Run("价格指标预热", func(t *testing.T) {
		price := s.Close().SMA(3)
		const warmup = 2
		if price.UnstableBars() != warmup {
			t.Fatalf("SMA 预热长度应为 %d，实际为 %d", warmup, price.UnstableBars())
		}
		projected := ta.LognormalPriceForecast(price, ta.PrecomputedForecast(s, 0, source), 2)
		checkWarmup(t, projected, warmup)
	})
	t.Run("预热取较大值", func(t *testing.T) {
		price := s.Close().SMA(3)
		projected := ta.LognormalPriceForecast(price, ta.PrecomputedForecast(s, 4, source), 2)
		checkWarmup(t, projected, 4)
	})
}

func TestLognormalPriceForecastUnavailableInputs(t *testing.T) {
	s := lognormalPropertySeries(t, 5)
	t.Run("不匹配来源元数据", func(t *testing.T) {
		source := make([]ta.Forecast, s.Len())
		for i := range source {
			source[i] = lognormalPropertySource(t, i, 2, .001, .02, true)
		}
		source[1] = lognormalPropertySource(t, 0, 2, .001, .02, true)
		source[2] = lognormalPropertySource(t, 2, 1, .001, .02, true)
		source[3] = lognormalPropertySource(t, 3, 2, 0, 0, false)
		projected := ta.LognormalPriceForecast(s.Close(), ta.PrecomputedForecast(s, 0, source), 2)
		for _, i := range []int{1, 2, 3} {
			forecast := projected.Value(i)
			if forecast.Stable || !forecast.Mean.IsNaN() || !forecast.Median.IsNaN() || !forecast.StandardDeviation.IsNaN() {
				t.Fatalf("第 %d 根不匹配来源应返回不稳定预测：%+v", i, forecast)
			}
		}
		if !projected.Value(0).Stable || !projected.Value(4).Stable {
			t.Fatal("有效来源应保持稳定预测")
		}
	})
	t.Run("非法来源数值", func(t *testing.T) {
		source := make([]ta.Forecast, s.Len())
		for i := range source {
			source[i] = lognormalPropertySource(t, i, 2, .001, .02, true)
		}
		zero := lognormalPropertyNum(t, 0)
		source[0] = ta.Forecast{
			DecisionIndex: 0, Horizon: 2, Stable: true,
			Mean: num.NaN(), Median: zero, StandardDeviation: lognormalPropertyNum(t, .02),
		}
		source[1] = ta.Forecast{
			DecisionIndex: 1, Horizon: 2, Stable: true,
			Mean: zero, Median: zero, StandardDeviation: lognormalPropertyNum(t, -.01),
		}
		source[2] = ta.Forecast{
			DecisionIndex: 2, Horizon: 2, Stable: true,
			Mean: num.Double(math.Inf(1)), Median: zero, StandardDeviation: lognormalPropertyNum(t, .02),
		}
		projected := ta.LognormalPriceForecast(s.Close(), ta.PrecomputedForecast(s, 0, source), 2)
		for _, i := range []int{0, 1, 2} {
			forecast := projected.Value(i)
			if forecast.Stable || !forecast.Mean.IsNaN() || !forecast.Median.IsNaN() || !forecast.StandardDeviation.IsNaN() {
				t.Fatalf("第 %d 根非法来源应返回不稳定预测：%+v", i, forecast)
			}
		}
		if !projected.Value(3).Stable || !projected.Value(4).Stable {
			t.Fatal("非法来源之后的合法预测应保持稳定")
		}
	})
	t.Run("非正价格", func(t *testing.T) {
		bars := make([]ta.Bar, 2)
		for i, price := range []float64{0, -5} {
			value := lognormalPropertyNum(t, price)
			bars[i] = ta.Bar{
				Period: time.Minute,
				End:    time.Unix(int64(i+1)*60, 0),
				Open:   value,
				High:   value,
				Low:    value,
				Close:  value,
				Volume: lognormalPropertyNum(t, 1),
			}
		}
		nonPositive, err := ta.NewSeries(bars)
		if err != nil {
			t.Fatalf("构造合成行情失败：%v", err)
		}
		source := []ta.Forecast{
			lognormalPropertySource(t, 0, 2, .001, .02, true),
			lognormalPropertySource(t, 1, 2, .001, .02, true),
		}
		projected := ta.LognormalPriceForecast(nonPositive.Close(), ta.PrecomputedForecast(nonPositive, 0, source), 2)
		for i := range source {
			if projected.Value(i).Stable {
				t.Fatalf("非正价格第 %d 根应返回不稳定预测", i)
			}
		}
	})
	t.Run("极端指数守卫与恢复", func(t *testing.T) {
		source := make([]ta.Forecast, s.Len())
		for i := range source {
			source[i] = lognormalPropertySource(t, i, 2, .001, .02, true)
		}
		source[0] = lognormalPropertySource(t, 0, 2, 1000, 0, true)
		source[1] = lognormalPropertySource(t, 1, 2, 0, 0, true)
		projected := ta.LognormalPriceForecast(s.Close(), ta.PrecomputedForecast(s, 0, source), 2)
		if projected.Value(0).Stable {
			t.Fatal("极端均值应触发指数守卫并返回不稳定预测")
		}
		recovered := projected.Value(1)
		if !recovered.Stable || !lognormalPropertyFinitePositive(recovered.Mean) ||
			!lognormalPropertyFinitePositive(recovered.Median) {
			t.Fatalf("后续有效预测应恢复：%+v", recovered)
		}
	})
}

func TestLognormalPriceForecastEndpointQuantiles(t *testing.T) {
	s := lognormalPropertySeries(t, 2)
	source := []ta.Forecast{
		lognormalPropertySource(t, 0, 2, .001, .02, true),
		lognormalPropertySource(t, 1, 2, .001, .02, true),
	}
	projected := ta.LognormalPriceForecast(s.Close(), ta.PrecomputedForecast(s, 0, source), 2, 0, 1, .25, .75)
	if projected.UnstableBars() != 0 {
		t.Fatalf("预热长度应为 0，实际为 %d", projected.UnstableBars())
	}
	forecast := projected.Value(1)
	if !forecast.Stable {
		t.Fatalf("端点分位参数不应使预测失效：%+v", forecast)
	}
	for _, probability := range []float64{.25, .75} {
		if !lognormalPropertyFinitePositive(forecast.Quantile(probability)) {
			t.Fatalf("%g 分位应为有限正数，实际为 %s", probability, forecast.Quantile(probability))
		}
	}
	for _, probability := range []float64{0, .5, 1} {
		if !forecast.Quantile(probability).IsNaN() {
			t.Fatalf("端点或未请求分位 %g 应为 NaN，实际为 %s", probability, forecast.Quantile(probability))
		}
	}
}

func TestLognormalPriceForecastValidation(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	emptyForecast := make([]ta.Forecast, s.Len())
	values := ta.PrecomputedForecast(s, 0, emptyForecast)
	for name, run := range map[string]func(){
		"零持有期": func() { ta.LognormalPriceForecast(s.Close(), values, 0) },
		"跨行情": func() {
			other, _ := reference(t, "varied", 128)
			ta.LognormalPriceForecast(other.Close(), values, 2)
		},
		"非法分位": func() { ta.LognormalPriceForecast(s.Close(), values, 2, math.NaN()) },
		"分位过小": func() { ta.LognormalPriceForecast(s.Close(), values, 2, -0.1) },
		"分位过大": func() { ta.LognormalPriceForecast(s.Close(), values, 2, 1.1) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效对数正态预测参数")
				}
			}()
			run()
		})
	}
}
