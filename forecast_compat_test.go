package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func TestEWMAReturnForecastStateBehavior(t *testing.T) {
	type forecastCase struct {
		name               string
		initializationBars int
		decay              float64
		mode               ta.EWMADriftMode
	}
	cases := []forecastCase{
		{"零漂移三十根", 30, .94, ta.EWMADriftZero},
		{"滚动漂移三十根", 30, .94, ta.EWMADriftRollingMean},
		{"滚动漂移五根", 5, .8, ta.EWMADriftRollingMean},
	}
	source, _ := reference(t, "varied", 128)
	rebuiltSource, _ := reference(t, "varied", 128)
	logReturns := source.Close().LogReturn(1)
	rebuiltReturns := rebuiltSource.Close().LogReturn(1)
	finite := func(value num.Num) bool {
		if value.IsNaN() {
			return false
		}
		number := value.Float64()
		return !math.IsNaN(number) && !math.IsInf(number, 0)
	}
	allNaN := func(state ta.ReturnForecastState) bool {
		return state.Mean.IsNaN() && state.Drift.IsNaN() && state.Variance.IsNaN() && state.Volatility.IsNaN()
	}
	sameState := func(left, right ta.ReturnForecastState) bool {
		return left.Index == right.Index &&
			left.Observations == right.Observations &&
			left.Stable == right.Stable &&
			sameSwingNum(left.Mean, right.Mean) &&
			sameSwingNum(left.Drift, right.Drift) &&
			sameSwingNum(left.Variance, right.Variance) &&
			sameSwingNum(left.Volatility, right.Volatility)
	}
	results := make(map[string]ta.Values[ta.ReturnForecastState], len(cases))
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			states := ta.EWMAReturnForecastState(logReturns, tc.initializationBars, tc.decay, tc.mode)
			results[tc.name] = states
			if states.UnstableBars() != tc.initializationBars {
				t.Fatalf("预热长度为 %d，预期与构造参数 %d 一致", states.UnstableBars(), tc.initializationBars)
			}
			zero := num.Int(0)
			for i := 0; i < source.Len(); i++ {
				got := states.Value(i)
				if got.Index != i {
					t.Fatalf("第 %d 根状态索引为 %d", i, got.Index)
				}
				if got.Observations < 0 || got.Observations > i+1 {
					t.Fatalf("第 %d 根观测计数为 %d", i, got.Observations)
				}
				if i < tc.initializationBars {
					if got.Stable || !allNaN(got) {
						t.Fatalf("第 %d 根处于预热期，状态为 %+v，应为不稳定且四个数值均为 NaN", i, got)
					}
					continue
				}
				if !got.Stable {
					t.Fatalf("第 %d 根已过预热期，状态仍不稳定：%+v", i, got)
				}
				if got.Observations == 0 {
					t.Fatalf("第 %d 根稳定状态缺少观测计数：%+v", i, got)
				}
				if !finite(got.Mean) || !finite(got.Drift) || !finite(got.Variance) || !finite(got.Volatility) {
					t.Fatalf("第 %d 根稳定状态包含非有限数值：%+v", i, got)
				}
				if got.Variance.Less(zero) || got.Volatility.Less(zero) {
					t.Fatalf("第 %d 根方差/波动率为负：%s/%s", i, got.Variance, got.Volatility)
				}
				if !sameSwingNum(got.Volatility, got.Variance.Sqrt()) {
					t.Fatalf("第 %d 根波动率 %s 与方差的平方根 %s 不一致", i, got.Volatility, got.Variance.Sqrt())
				}
				switch tc.mode {
				case ta.EWMADriftZero:
					if !got.Drift.IsZero() {
						t.Fatalf("第 %d 根零漂移模式得到漂移 %s", i, got.Drift)
					}
				case ta.EWMADriftRollingMean:
					if !sameSwingNum(got.Drift, got.Mean) {
						t.Fatalf("第 %d 根滚动漂移 %s 与均值 %s 不一致", i, got.Drift, got.Mean)
					}
				}
			}

			repeated := ta.EWMAReturnForecastState(logReturns, tc.initializationBars, tc.decay, tc.mode)
			rebuilt := ta.EWMAReturnForecastState(rebuiltReturns, tc.initializationBars, tc.decay, tc.mode)
			for i := 0; i < source.Len(); i++ {
				if !sameState(states.Value(i), repeated.Value(i)) {
					t.Fatalf("第 %d 根重复计算结果不一致：%+v 与 %+v", i, states.Value(i), repeated.Value(i))
				}
				if !sameState(states.Value(i), rebuilt.Value(i)) {
					t.Fatalf("第 %d 根重建行情结果不一致：%+v 与 %+v", i, states.Value(i), rebuilt.Value(i))
				}
			}
		})
	}
	t.Run("漂移模式差异", func(t *testing.T) {
		zero := results["零漂移三十根"]
		rolling := results["滚动漂移三十根"]
		driftObserved := false
		for i := 0; i < source.Len(); i++ {
			zeroState, rollingState := zero.Value(i), rolling.Value(i)
			if zeroState.Stable != rollingState.Stable || zeroState.Index != rollingState.Index || zeroState.Observations != rollingState.Observations {
				t.Fatalf("第 %d 根不同漂移模式的元数据不一致：%+v 与 %+v", i, zeroState, rollingState)
			}
			if !sameSwingNum(zeroState.Mean, rollingState.Mean) ||
				!sameSwingNum(zeroState.Variance, rollingState.Variance) ||
				!sameSwingNum(zeroState.Volatility, rollingState.Volatility) {
				t.Fatalf("第 %d 根不同漂移模式不应改变均值/方差/波动率：%+v 与 %+v", i, zeroState, rollingState)
			}
			if zeroState.Stable && !zeroState.Mean.IsZero() {
				if sameSwingNum(zeroState.Drift, rollingState.Drift) {
					t.Fatalf("第 %d 根零漂移与滚动漂移输出相同：%+v", i, zeroState)
				}
				driftObserved = true
			}
		}
		if !driftObserved {
			t.Fatal("未观察到非零均值下的漂移模式差异")
		}
	})
}

func TestForwardForecastAndEWMAValidation(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	items := []ta.Forecast{
		{DecisionIndex: 0, Horizon: 2, Stable: true, Mean: num.Int(10), StandardDeviation: num.Int(2)},
		{DecisionIndex: 1, Horizon: 2, Stable: false},
		{DecisionIndex: 2, Horizon: 3, Stable: true, Mean: num.Int(12)},
		{DecisionIndex: 1, Horizon: 2, Stable: true, Mean: num.Int(13)},
		{DecisionIndex: 4, Horizon: 2, Stable: true, Mean: num.NaN()},
	}
	forecasts := make([]ta.Forecast, s.Len())
	copy(forecasts, items)
	series := ta.PrecomputedForecast(s, 0, forecasts)
	forward := ta.ForwardForecast(series, 2, func(f ta.Forecast) num.Num { return f.Mean })
	if !forward.Value(0).Equal(num.Int(10)) {
		t.Fatalf("有效预测转发为 %s，预期十", forward.Value(0))
	}
	for i := 1; i < len(items); i++ {
		if !forward.Value(i).IsNaN() {
			t.Fatalf("无效预测 %d 应转发为 NaN，得到 %s", i, forward.Value(i))
		}
	}
	for name, run := range map[string]func(){
		"无效漂移模式": func() { ta.EWMAReturnForecastState(s.Close().LogReturn(1), 5, .8, ta.EWMADriftMode(9)) },
		"零初始化":   func() { ta.EWMAReturnForecastState(s.Close().LogReturn(1), 0, .8, ta.EWMADriftZero) },
		"衰减为一":   func() { ta.EWMAReturnForecastState(s.Close().LogReturn(1), 5, 1, ta.EWMADriftZero) },
		"零持有期":   func() { ta.ForwardForecast(series, 0, func(ta.Forecast) num.Num { return num.Int(1) }) },
		"空解析器":   func() { ta.ForwardForecast(series, 2, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效预测参数")
				}
			}()
			run()
		})
	}
}

func TestForecastProjectionWrappers(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	filter := s.Close().KinematicKalman()
	projection := filter.PriceForecast(5)
	raw := filter.Forecast(5)
	if projection.UnstableBars() != raw.UnstableBars() || projection.GetHorizon() != 5 {
		t.Fatal("预测投影元数据不符")
	}
	mean, median, deviation, lower := projection.Mean(), projection.Median(), projection.StandardDeviation(), projection.Quantile(.05)
	for i := range s.Len() {
		want := raw.Value(i)
		if got := projection.Value(i); got.Stable != want.Stable || got.DecisionIndex != want.DecisionIndex || got.Horizon != want.Horizon {
			t.Fatalf("第 %d 根预测元数据不一致", i)
		}
		for _, pair := range [][2]num.Num{{mean.Value(i), want.Mean}, {median.Value(i), want.Median}, {deviation.Value(i), want.StandardDeviation}, {lower.Value(i), want.Quantile(.05)}} {
			if !sameSwingNum(pair[0], pair[1]) {
				t.Fatalf("第 %d 根预测投影为 %s，直接预测为 %s", i, pair[0], pair[1])
			}
		}
	}
	for name, run := range map[string]func(){
		"零持有期":  func() { newForecastForTest(s, 0) },
		"非法概率":  func() { projection.Quantile(1.1) },
		"空序列长度": func() { ta.PrecomputedPriceForecast(s, 0, 2, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效预测投影")
				}
			}()
			run()
		})
	}
}

func newForecastForTest(s *ta.Series, horizon int) {
	forecasts := make([]ta.Forecast, s.Len())
	ta.PrecomputedPriceForecast(s, 0, horizon, forecasts)
}
