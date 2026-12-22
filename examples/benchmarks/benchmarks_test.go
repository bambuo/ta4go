package benchmarks_test

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/benchmarks"
	"github.com/biuware/ta4go/num"
)

func requireFiniteBenchNum(t *testing.T, label string, value num.Num) float64 {
	t.Helper()
	if value.IsNaN() {
		t.Fatalf("%s 为 NaN", label)
	}
	converted := value.Float64()
	if math.IsNaN(converted) || math.IsInf(converted, 0) {
		t.Fatalf("%s 不是有限数值：%s", label, value)
	}
	return converted
}

func samePrecisionSummary(left, right benchmarks.PrecisionSummary) bool {
	return left.EMA.String() == right.EMA.String() &&
		left.Mean.String() == right.Mean.String() &&
		left.Variance.String() == right.Variance.String() &&
		left.AvgVolatility.String() == right.AvgVolatility.String()
}

func TestPrecisionSummaryProperties(t *testing.T) {
	minSample, maxSample := math.Inf(1), math.Inf(-1)
	for index := range 512 {
		sample, err := strconv.ParseFloat(benchmarks.PrecisionSample(index), 64)
		if err != nil {
			t.Fatalf("第 %d 个精度样本无法解析：%v", index, err)
		}
		minSample = min(minSample, sample)
		maxSample = max(maxSample, sample)
	}
	for _, digits := range []int{8, 12, 16, 24, 32, 48, 64} {
		summary, err := benchmarks.ComputePrecisionSummary(digits)
		if err != nil {
			t.Fatalf("精度 %d 内核失败：%v", digits, err)
		}
		repeated, err := benchmarks.ComputePrecisionSummary(digits)
		if err != nil {
			t.Fatalf("精度 %d 重复运行失败：%v", digits, err)
		}
		if !samePrecisionSummary(summary, repeated) {
			t.Errorf("精度 %d 重复计算结果不一致", digits)
		}
		ema := requireFiniteBenchNum(t, "EMA", summary.EMA)
		mean := requireFiniteBenchNum(t, "均值", summary.Mean)
		variance := requireFiniteBenchNum(t, "方差", summary.Variance)
		avgVolatility := requireFiniteBenchNum(t, "平均波动", summary.AvgVolatility)
		for label, value := range map[string]float64{"EMA": ema, "均值": mean} {
			if value < minSample-1e-6 || value > maxSample+1e-6 {
				t.Errorf("精度 %d 的 %s=%g 超出样本区间 [%g, %g]", digits, label, value, minSample, maxSample)
			}
		}
		if variance < 0 {
			t.Errorf("精度 %d 的方差为负：%g", digits, variance)
		}
		if avgVolatility <= 0 {
			t.Errorf("精度 %d 的平均波动非正：%g", digits, avgVolatility)
		}
		if errValue := summary.MaxAbsoluteError(summary); errValue != 0 {
			t.Errorf("精度 %d 对自身最大绝对误差应为 0，得到 %g", digits, errValue)
		}
	}
}

func TestPrecisionSummaryConvergesWithDigits(t *testing.T) {
	baseline, err := benchmarks.ComputePrecisionSummary(64)
	if err != nil {
		t.Fatal(err)
	}
	previous := 0.0
	for position, digits := range []int{8, 12, 16, 24, 32, 48} {
		summary, err := benchmarks.ComputePrecisionSummary(digits)
		if err != nil {
			t.Fatalf("精度 %d 内核失败：%v", digits, err)
		}
		maxError := summary.MaxAbsoluteError(baseline)
		if math.IsNaN(maxError) || math.IsInf(maxError, 0) {
			t.Fatalf("精度 %d 的最大绝对误差不是有限值：%g", digits, maxError)
		}
		if maxError <= 0 {
			t.Errorf("精度 %d 对 64 位基准误差非正：%g", digits, maxError)
		}
		if position > 0 && maxError >= previous {
			t.Errorf("精度 %d 的误差 %g 未小于前档误差 %g", digits, maxError, previous)
		}
		previous = maxError
	}
}

func TestMaxAbsoluteErrorTakesLargestComponent(t *testing.T) {
	baseline := benchmarks.PrecisionSummary{
		EMA: num.Double(0), Mean: num.Double(0), Variance: num.Double(0), AvgVolatility: num.Double(0),
	}
	other := benchmarks.PrecisionSummary{
		EMA: num.Double(0.5), Mean: num.Double(-1.25), Variance: num.Double(3), AvgVolatility: num.Double(-2),
	}
	if got := baseline.MaxAbsoluteError(other); got != 3 {
		t.Errorf("最大绝对误差为 %g，期望 3", got)
	}
	if got := other.MaxAbsoluteError(baseline); got != 3 {
		t.Errorf("反向最大绝对误差为 %g，期望 3", got)
	}
}

func TestPrecisionSummaryRejectsNonPositiveDigits(t *testing.T) {
	for _, digits := range []int{0, -1} {
		if _, err := benchmarks.ComputePrecisionSummary(digits); err == nil {
			t.Errorf("精度 %d 应被拒绝", digits)
		}
	}
}

func TestPrecisionSampleIsDeterministicAndParseable(t *testing.T) {
	for index := range 32 {
		first := benchmarks.PrecisionSample(index)
		if second := benchmarks.PrecisionSample(index); second != first {
			t.Errorf("第 %d 个样本重复生成不一致：%q vs %q", index, first, second)
		}
		value, err := strconv.ParseFloat(first, 64)
		if err != nil {
			t.Fatalf("第 %d 个样本无法解析：%v", index, err)
		}
		if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
			t.Errorf("第 %d 个样本不是正的有限值：%q", index, first)
		}
	}
}

func TestPrecisionBenchmarkReport(t *testing.T) {
	results, err := benchmarks.RunPrecisionBenchmarks()
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 7 {
		t.Fatalf("精度档数为 %d，应为 7", len(results))
	}
	report := benchmarks.FormatPrecisionReport(results)
	if !strings.HasPrefix(report, "Precision,MedianMillis,AvgMillis,MinMillis,MaxMillis,RelativeDuration,MaxAbsoluteError\n") {
		t.Errorf("报告表头不符：%q", report)
	}
	for _, result := range results {
		if result.MaxDurationNanos < result.MinDurationNanos {
			t.Errorf("精度 %d 的最大时长小于最小时长", result.Precision)
		}
		if result.MedianDurationNanos <= 0 {
			t.Errorf("精度 %d 的中位时长非正", result.Precision)
		}
	}
	// 64 位是基线，相对时长恒为 1.000。
	baseline := results[len(results)-1]
	if baseline.Precision != 64 {
		t.Fatalf("基线精度为 %d", baseline.Precision)
	}
}

func TestRuleConstructionBenchmark(t *testing.T) {
	stats := benchmarks.RunRuleConstructionBenchmark(4, 2, 2000)
	if len(stats) != 3 {
		t.Fatalf("场景数为 %d，应为 3", len(stats))
	}
	for _, scenario := range stats {
		if scenario.Runs != 2 {
			t.Errorf("场景 %s 运行次数为 %d", scenario.Label, scenario.Runs)
		}
		if scenario.TotalThroughput <= 0 || scenario.MinThroughput <= 0 || scenario.MaxThroughput <= 0 {
			t.Errorf("场景 %s 吞吐非正：%+v", scenario.Label, scenario)
		}
	}
	summary := benchmarks.FormatRuleBenchmarkSummary(stats, 4, 2, 2000)
	if !strings.Contains(summary, "=== Rule construction throughput summary (threads=4, batches=2, rulesPerThread=2000) ===") {
		t.Errorf("摘要头不符：%q", summary)
	}
	// 不读取名称的场景不产生校验和差异之外的计数。
	reading := int64(0)
	for _, scenario := range stats {
		if strings.Contains(scenario.Label, "getName()") {
			reading += scenario.TotalChecksum
		}
	}
	if reading == 0 && stats[2].TotalChecksum != 0 {
		t.Error("无读取场景不应产生计数")
	}
}

func benchmarkSeries(t *testing.T) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, 0, 256)
	base := time.Unix(60, 0)
	for index := range 256 {
		price := 100 + float64(index%37)*0.5 + float64(index)*0.01
		bars = append(bars, ta.Bar{Period: time.Minute, End: base.Add(time.Duration(index) * time.Minute),
			Open: num.Double(price), High: num.Double(price + 0.4), Low: num.Double(price - 0.4),
			Close: num.Double(price + 0.2), Volume: num.Double(float64(1000 + index))})
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func TestIndicatorReadBenchmark(t *testing.T) {
	series := benchmarkSeries(t)
	result, err := benchmarks.RunIndicatorReadBenchmark(series, func(s *ta.Series) ta.Indicator {
		return s.Close().SMA(14)
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Values != series.Len() || result.MedianDuration <= 0 {
		t.Errorf("指标基准结果不符：%+v", result)
	}
}

func TestBacktestTimingBenchmark(t *testing.T) {
	series := benchmarkSeries(t)
	fast, slow := series.Close().SMA(3), series.Close().SMA(5)
	strategy := ta.Strategy{Entry: fast.CrossedUp(slow), Exit: fast.CrossedDown(slow)}
	snapshot, err := benchmarks.RunBacktestTimingBenchmark(series, strategy, "sma-cross")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Duration <= 0 || snapshot.Strategy != "sma-cross" {
		t.Errorf("回测计时快照不符：%+v", snapshot)
	}
}
