// Package benchmarks 提供性能基准脚本：
// 计算内核与统计报告结构固定，便于跨运行比较。
package benchmarks

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/biuware/ta4go/num"
	"github.com/shopspring/decimal"
)

// 精度基准使用固定的采样与迭代参数，保证结果可复现。
const (
	precisionSampleSize         = 512
	precisionWarmupIterations   = 64
	precisionMeasureIterations  = 128
	precisionMeasureRepetitions = 6
	precisionBaselineDigits     = 64
)

var precisionPrecisions = []int{8, 12, 16, 24, 32, 48, 64}

// PrecisionSample 按固定公式生成第 index 个样本。
func PrecisionSample(index int) string {
	base := math.Sin(float64(index)/10.0)*250 + 1000 + float64(index)*0.1
	value := decimal.NewFromFloat(base).Round(8)
	return value.String()
}

// PrecisionSummary 是精度内核的计算结果。
type PrecisionSummary struct {
	EMA           num.Num
	Mean          num.Num
	Variance      num.Num
	AvgVolatility num.Num
}

// ComputePrecisionSummary 以指定精度跑 EMA、均值、方差和平均波动内核。
func ComputePrecisionSummary(digits int) (PrecisionSummary, error) {
	parse := func(text string) (num.Num, error) {
		return num.ParsePrecision(text, int32(digits))
	}
	alpha, err := parse("0.2")
	if err != nil {
		return PrecisionSummary{}, err
	}
	one, err := parse("1")
	if err != nil {
		return PrecisionSummary{}, err
	}
	decay := one.Sub(alpha)
	first, err := parse(PrecisionSample(0))
	if err != nil {
		return PrecisionSummary{}, err
	}
	ema := first
	prev := first
	sum := first.FromFloat(0)
	sumSquared := sum
	volatility := sum
	for index := range precisionSampleSize {
		value, err := parse(PrecisionSample(index))
		if err != nil {
			return PrecisionSummary{}, err
		}
		sum = sum.Add(value)
		sumSquared = sumSquared.Add(value.Mul(value))
		delta := value.Sub(prev)
		volatility = volatility.Add(delta.Abs())
		ema = ema.Mul(decay).Add(value.Mul(alpha))
		prev = value
	}
	count := first.FromFloat(precisionSampleSize)
	mean := sum.Div(count)
	variance := sumSquared.Div(count).Sub(mean.Mul(mean))
	avgVolatility := volatility.Div(count)
	return PrecisionSummary{EMA: ema, Mean: mean, Variance: variance, AvgVolatility: avgVolatility}, nil
}

// MaxAbsoluteError 返回两份摘要对应分量的最大绝对差。
func (s PrecisionSummary) MaxAbsoluteError(other PrecisionSummary) float64 {
	candidates := []num.Num{
		s.EMA.Sub(other.EMA).Abs(),
		s.Mean.Sub(other.Mean).Abs(),
		s.Variance.Sub(other.Variance).Abs(),
		s.AvgVolatility.Sub(other.AvgVolatility).Abs(),
	}
	maximum := 0.0
	for _, candidate := range candidates {
		if value := candidate.Float64(); value > maximum {
			maximum = value
		}
	}
	return maximum
}

// PrecisionBenchmarkResult 是单个精度的基准结果。
type PrecisionBenchmarkResult struct {
	Precision            int
	MedianDurationNanos  time.Duration
	AverageDurationNanos time.Duration
	MinDurationNanos     time.Duration
	MaxDurationNanos     time.Duration
	Summary              PrecisionSummary
}

// RunPrecisionBenchmarks 按精度列表运行基准并返回结果，顺序与输入一致。
func RunPrecisionBenchmarks() ([]PrecisionBenchmarkResult, error) {
	results := make([]PrecisionBenchmarkResult, 0, len(precisionPrecisions))
	for _, precision := range precisionPrecisions {
		result, err := benchmarkPrecision(precision)
		if err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, nil
}

func benchmarkPrecision(digits int) (PrecisionBenchmarkResult, error) {
	for range precisionWarmupIterations {
		if _, err := ComputePrecisionSummary(digits); err != nil {
			return PrecisionBenchmarkResult{}, err
		}
	}
	durations := make([]time.Duration, 0, precisionMeasureRepetitions)
	var summary PrecisionSummary
	var err error
	for range precisionMeasureRepetitions {
		started := time.Now()
		for range precisionMeasureIterations {
			summary, err = ComputePrecisionSummary(digits)
			if err != nil {
				return PrecisionBenchmarkResult{}, err
			}
		}
		durations = append(durations, time.Since(started))
	}
	sorted := append([]time.Duration(nil), durations...)
	slices.Sort(sorted)
	var total time.Duration
	for _, duration := range durations {
		total += duration
	}
	count := time.Duration(len(durations))
	return PrecisionBenchmarkResult{Precision: digits,
		MedianDurationNanos:  sorted[len(sorted)/2],
		AverageDurationNanos: total / count,
		MinDurationNanos:     sorted[0],
		MaxDurationNanos:     sorted[len(sorted)-1],
		Summary:              summary}, nil
}

// FormatPrecisionReport 按固定表头与列格式输出报告。
func FormatPrecisionReport(results []PrecisionBenchmarkResult) string {
	baselineIndex := -1
	for index, result := range results {
		if result.Precision == precisionBaselineDigits {
			baselineIndex = index
			break
		}
	}
	if baselineIndex < 0 {
		baselineIndex = len(results) - 1
	}
	baseline := results[baselineIndex]
	baselineMillis := float64(baseline.MedianDurationNanos) / float64(time.Millisecond)
	var report strings.Builder
	report.WriteString("Precision,MedianMillis,AvgMillis,MinMillis,MaxMillis,RelativeDuration,MaxAbsoluteError\n")
	for _, result := range results {
		medianMillis := float64(result.MedianDurationNanos) / float64(time.Millisecond)
		averageMillis := float64(result.AverageDurationNanos) / float64(time.Millisecond)
		minMillis := float64(result.MinDurationNanos) / float64(time.Millisecond)
		maxMillis := float64(result.MaxDurationNanos) / float64(time.Millisecond)
		relative := medianMillis / baselineMillis
		maxError := result.Summary.MaxAbsoluteError(baseline.Summary)
		report.WriteString(fmt.Sprintf("%d,%.4f,%.4f,%.4f,%.4f,%.3f,%.10f\n",
			result.Precision, medianMillis, averageMillis, minMillis, maxMillis, relative, maxError))
	}
	return report.String()
}
