package benchmarks

import (
	"cmp"
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/biuware/ta4go"
)

type runtimeMemStats = runtime.MemStats

func readMemStats(stats *runtimeMemStats) { runtime.ReadMemStats(stats) }

// RuleScenarioStats 汇总一种规则构造场景的吞吐统计。
type RuleScenarioStats struct {
	Label           string
	Runs            int
	TotalThroughput float64
	MinThroughput   float64
	MaxThroughput   float64
	TotalDuration   time.Duration
	TotalChecksum   int64
}

// RunRuleConstructionBenchmark 并发构造组合规则并测量吞吐，
// 覆盖 eager、lazy 与无读取三种场景；
// Go 的规则是闭包，构造后立即求值一次即对应读取路径。
func RunRuleConstructionBenchmark(threads, batches, rulesPerThread int) []RuleScenarioStats {
	scenarios := []struct {
		label string
		call  bool
	}{
		{"Eager setName() + getName()", true},
		{"Lazy setName() + getName()", true},
		{"Eager setName() + No getName()", false},
	}
	byLabel := map[string]*RuleScenarioStats{}
	for batch := 1; batch <= batches; batch++ {
		for _, scenario := range scenarios {
			started := time.Now()
			checksum := exerciseRuleConstruction(threads, rulesPerThread, scenario.call)
			elapsed := time.Since(started)
			throughput := float64(threads*rulesPerThread) / elapsed.Seconds()
			stats, ok := byLabel[scenario.label]
			if !ok {
				stats = &RuleScenarioStats{Label: scenario.label, MinThroughput: math.Inf(1)}
				byLabel[scenario.label] = stats
			}
			stats.Runs++
			stats.TotalDuration += elapsed
			stats.TotalThroughput += throughput
			stats.TotalChecksum += checksum
			stats.MinThroughput = min(stats.MinThroughput, throughput)
			stats.MaxThroughput = max(stats.MaxThroughput, throughput)
		}
	}
	stats := make([]RuleScenarioStats, 0, len(byLabel))
	for _, value := range byLabel {
		stats = append(stats, *value)
	}
	slices.SortFunc(stats, func(left, right RuleScenarioStats) int { return cmp.Compare(left.Label, right.Label) })
	return stats
}

func exerciseRuleConstruction(threads, rulesPerThread int, evaluate bool) int64 {
	var checksum int64
	var mutex sync.Mutex
	var group sync.WaitGroup
	for thread := range threads {
		group.Add(1)
		go func(seed int) {
			defer group.Done()
			local := int64(0)
			entry := ta.Rule(func(index int) bool { return index%2 == seed%2 })
			exit := ta.Rule(func(index int) bool { return index%3 == seed%3 })
			for count := range rulesPerThread {
				combined := func(index int) bool { return entry(index) && !exit(index) }
				if evaluate {
					if combined(count) {
						local++
					}
				}
			}
			mutex.Lock()
			checksum += local
			mutex.Unlock()
		}(thread)
	}
	group.Wait()
	return checksum
}

// FormatRuleBenchmarkSummary 按固定摘要结构输出统计文本。
func FormatRuleBenchmarkSummary(stats []RuleScenarioStats, threads, batches, rulesPerThread int) string {
	var summary strings.Builder
	fmt.Fprintf(&summary,
		"=== Rule construction throughput summary (threads=%d, batches=%d, rulesPerThread=%d) ===\n",
		threads, batches, rulesPerThread)
	for _, scenario := range stats {
		averageThroughput := scenario.TotalThroughput / float64(scenario.Runs)
		averageDuration := scenario.TotalDuration / time.Duration(scenario.Runs)
		fmt.Fprintf(&summary, "%s: runs=%d, avgThroughput=%.0f rules/s, minThroughput=%.0f, maxThroughput=%.0f, avgDuration=%s, totalChecksum=%d\n",
			scenario.Label, scenario.Runs, averageThroughput, scenario.MinThroughput,
			scenario.MaxThroughput, averageDuration, scenario.TotalChecksum)
	}
	return summary.String()
}

// IndicatorBenchmarkResult 是一次指标读取基准的统计。
type IndicatorBenchmarkResult struct {
	Name            string
	MedianDuration  time.Duration
	AverageDuration time.Duration
	Values          int
}

// RunIndicatorReadBenchmark 测量全量读取指标值的耗时，覆盖缓存指标
// 的重复求值路径；Go 指标在构造时预计算，这里度量构造加全量读取。
func RunIndicatorReadBenchmark(series *ta.Series, indicator func(*ta.Series) ta.Indicator) (IndicatorBenchmarkResult, error) {
	const warmup = 8
	const repetitions = 10
	for range warmup {
		values := indicator(series)
		for index := range series.Len() {
			values.Value(index)
		}
	}
	durations := make([]time.Duration, 0, repetitions)
	for range repetitions {
		started := time.Now()
		values := indicator(series)
		for index := range series.Len() {
			values.Value(index)
		}
		durations = append(durations, time.Since(started))
	}
	sorted := append([]time.Duration(nil), durations...)
	slices.Sort(sorted)
	var total time.Duration
	for _, duration := range durations {
		total += duration
	}
	return IndicatorBenchmarkResult{MedianDuration: sorted[len(sorted)/2],
		AverageDuration: total / time.Duration(repetitions), Values: series.Len()}, nil
}

// BacktestTimingSnapshot 记录一次回测的耗时与运行时内存，
// 对应回测性能调优场景的核心计时与堆快照。
type BacktestTimingSnapshot struct {
	Strategy     string
	Duration     time.Duration
	Positions    int
	HeapAllocKB  uint64
	TotalAllocKB uint64
	NumGC        uint32
}

// RunBacktestTimingBenchmark 在固定行情上计时回测并采集内存统计。
func RunBacktestTimingBenchmark(series *ta.Series, strategy ta.Strategy, label string) (BacktestTimingSnapshot, error) {
	const warmup = 3
	for range warmup {
		record, err := series.Backtest(strategy, ta.Execution{})
		if err != nil {
			return BacktestTimingSnapshot{}, err
		}
		_ = record
	}
	var before, after runtimeMemStats
	readMemStats(&before)
	started := time.Now()
	record, err := series.Backtest(strategy, ta.Execution{})
	if err != nil {
		return BacktestTimingSnapshot{}, err
	}
	elapsed := time.Since(started)
	readMemStats(&after)
	return BacktestTimingSnapshot{Strategy: label, Duration: elapsed,
		Positions: len(record.Closed), HeapAllocKB: after.HeapAlloc / 1024,
		TotalAllocKB: (after.TotalAlloc - before.TotalAlloc) / 1024, NumGC: after.NumGC - before.NumGC}, nil
}
