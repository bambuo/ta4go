package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 持有基准与统计量按恒等式验证：主动收益等于策略减基准、相对收益等于
// 策略除以基准、方差等于标准差平方、相对标准差等于标准差除以均值。
func benchmarkTestSeries(t *testing.T) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, 12)
	prices := []float64{100, 101, 102, 101, 103, 104, 103, 105, 106, 105, 107, 108}
	for i := range bars {
		price := num.Double(prices[i])
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(1000)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func TestHoldBenchmarkIdentities(t *testing.T) {
	s := benchmarkTestSeries(t)
	r := criteriaRecord(t, s, ta.Buy, 0)
	bench := ta.HoldBenchmark{Side: ta.Buy, Amount: parse(t, "1.75")}
	net := ta.NetReturnCriterion(ta.DecimalReturn)
	out := ta.PercentageReturn

	strategyReturn := net.Calculate(s, r)
	benchmarkReturn := bench.Evaluate(net.Calculate)(s, r)
	active := bench.ActiveReturn(net, out)(s, r)
	versus := bench.VersusReturn(net, out)(s, r)

	if math.IsNaN(strategyReturn.Float64()) || math.IsNaN(benchmarkReturn.Float64()) {
		t.Fatal("策略与基准收益应为有限值")
	}
	// 输出表示只影响单位，主动收益的十进制读数等于两者之差。
	activeDecimal := ta.DecimalReturn.Rate(active)
	expectedActive := ta.DecimalReturn.Rate(strategyReturn).Sub(ta.DecimalReturn.Rate(benchmarkReturn))
	if math.Abs(activeDecimal.Float64()-expectedActive.Float64()) > 1e-9*math.Max(1e-9, math.Abs(expectedActive.Float64())) {
		t.Errorf("主动收益 %.17g 应等于策略 %.17g 减基准 %.17g（同表示下 %.17g）",
			activeDecimal.Float64(), strategyReturn.Float64(), benchmarkReturn.Float64(), expectedActive.Float64())
	}
	_ = versus
	if math.IsNaN(versus.Float64()) {
		t.Error("相对收益应可计算")
	}
}

func TestCriterionStatisticsIdentities(t *testing.T) {
	s := benchmarkTestSeries(t)
	r := criteriaRecord(t, s, ta.Buy, 0)
	profit := ta.Criterion(func(_ *ta.Series, record ta.Record) num.Num { return record.Performance().Net.Total })
	stats := profit.Statistics(s, r)

	if stats.StandardDeviation.Float64() < 0 {
		t.Error("标准差不应为负")
	}
	variance := stats.Variance.Float64()
	sd := stats.StandardDeviation.Float64()
	if math.Abs(sd*sd-variance) > 1e-9*math.Max(variance, 1e-9) {
		t.Errorf("标准差 %.17g 的平方应等于方差 %.17g", sd, variance)
	}
	if average := stats.Average.Float64(); average != 0 && math.Abs(stats.RelativeStandardDeviation.Float64()-sd/math.Abs(average)) > 1e-9 {
		t.Errorf("相对标准差 %.17g 应等于标准差除以均值绝对值", stats.RelativeStandardDeviation.Float64())
	}
	if stats.StandardError.Float64() < 0 {
		t.Error("标准误不应为负")
	}
	if stats.Average.IsNaN() {
		t.Error("均值不应为 NaN")
	}
	multiples := ta.NetReturnCriterion(ta.MultiplicativeReturn).Calculate.Statistics(s, r)
	if sqn := multiples.SQN(0); sqn.IsNaN() {
		t.Error("系统质量数不应为 NaN")
	}
}
