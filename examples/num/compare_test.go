package num_test

import (
	"math"
	"slices"
	"testing"

	numexamples "github.com/biuware/ta4go/examples/num"
	coreNum "github.com/biuware/ta4go/num"
)

func requireFiniteNum(t *testing.T, label string, value coreNum.Num) float64 {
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

func sameNumValue(left, right coreNum.Num) bool {
	return left.IsDouble() == right.IsDouble() && left.String() == right.String()
}

func samePrecisionSummary(left, right numexamples.PrecisionSummary) bool {
	return left.Precision == right.Precision &&
		sameNumValue(left.EMA, right.EMA) &&
		sameNumValue(left.Mean, right.Mean) &&
		sameNumValue(left.Variance, right.Variance) &&
		sameNumValue(left.AvgVolatility, right.AvgVolatility)
}

func compareTestPrices() []int {
	prices := make([]int, 256)
	for index := range prices {
		prices[index] = 80 + ((index*17+index*index*3)%21+21)%21
	}
	return prices
}

func TestCompareNumTypesProducesConsistentFiniteResults(t *testing.T) {
	prices := compareTestPrices()
	original := slices.Clone(prices)
	comparison, err := numexamples.RunCompareNumTypes(prices)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(prices, original) {
		t.Error("RunCompareNumTypes 不应修改输入价格切片")
	}
	repeated, err := numexamples.RunCompareNumTypes(prices)
	if err != nil {
		t.Fatal(err)
	}
	fields := []struct {
		label string
		value coreNum.Num
		again coreNum.Num
	}{
		{"双精度收益", comparison.DoubleReturn, repeated.DoubleReturn},
		{"16 位十进制收益", comparison.Decimal16Return, repeated.Decimal16Return},
		{"256 位十进制收益", comparison.Decimal256Return, repeated.Decimal256Return},
		{"双精度误差百分比", comparison.DoubleErrorPercent, repeated.DoubleErrorPercent},
		{"16 位十进制误差百分比", comparison.Decimal16ErrorPercent, repeated.Decimal16ErrorPercent},
	}
	for _, field := range fields {
		if !sameNumValue(field.value, field.again) {
			t.Errorf("%s 重复运行不一致：%s vs %s", field.label, field.value, field.again)
		}
		requireFiniteNum(t, field.label, field.value)
	}
	standard := requireFiniteNum(t, "256 位十进制收益", comparison.Decimal256Return)
	if standard <= 0 {
		t.Fatalf("256 位十进制收益应为正数，得到 %g", standard)
	}
	for _, field := range []struct {
		label string
		value coreNum.Num
	}{
		{"双精度收益", comparison.DoubleReturn},
		{"16 位十进制收益", comparison.Decimal16Return},
	} {
		value := requireFiniteNum(t, field.label, field.value)
		if relative := math.Abs(value-standard) / math.Abs(standard); relative > 1e-6 {
			t.Errorf("%s=%g 相对 256 位基准 %g 偏差过大：%g", field.label, value, standard, relative)
		}
	}
	for _, field := range []struct {
		label string
		value coreNum.Num
	}{
		{"双精度误差百分比", comparison.DoubleErrorPercent},
		{"16 位十进制误差百分比", comparison.Decimal16ErrorPercent},
	} {
		value := requireFiniteNum(t, field.label, field.value)
		if math.Abs(value) > 1e-6 {
			t.Errorf("%s=%g 绝对值过大", field.label, value)
		}
	}
}

func TestCompareNumTypesRejectsEmptyPrices(t *testing.T) {
	for _, prices := range [][]int{nil, {}} {
		if _, err := numexamples.RunCompareNumTypes(prices); err == nil {
			t.Errorf("空价格切片 %v 应被拒绝", prices)
		}
	}
}

func sampleBounds() (float64, float64) {
	minimum, maximum := math.Inf(1), math.Inf(-1)
	for index := range 512 {
		base := math.Sin(float64(index)/10.0)*250 + 1000 + float64(index)*0.1
		value := math.Round(base*1e8) / 1e8
		minimum = min(minimum, value)
		maximum = max(maximum, value)
	}
	return minimum, maximum
}

func TestPrecisionSummaryProperties(t *testing.T) {
	minimum, maximum := sampleBounds()
	for _, precision := range []int{8, 12, 16, 24, 32, 48, 64} {
		summary, err := numexamples.ComputePrecisionSummary(precision)
		if err != nil {
			t.Fatalf("精度 %d 汇总失败：%v", precision, err)
		}
		repeated, err := numexamples.ComputePrecisionSummary(precision)
		if err != nil {
			t.Fatalf("精度 %d 重复汇总失败：%v", precision, err)
		}
		if !samePrecisionSummary(summary, repeated) {
			t.Errorf("精度 %d 重复计算不一致", precision)
		}
		if summary.Precision != precision {
			t.Errorf("摘要精度为 %d，期望 %d", summary.Precision, precision)
		}
		ema := requireFiniteNum(t, "EMA", summary.EMA)
		mean := requireFiniteNum(t, "均值", summary.Mean)
		variance := requireFiniteNum(t, "方差", summary.Variance)
		avgVolatility := requireFiniteNum(t, "平均波动", summary.AvgVolatility)
		for label, value := range map[string]float64{"EMA": ema, "均值": mean} {
			if value < minimum-1e-6 || value > maximum+1e-6 {
				t.Errorf("精度 %d 的 %s=%g 超出样本区间 [%g, %g]",
					precision, label, value, minimum, maximum)
			}
		}
		if variance < 0 {
			t.Errorf("精度 %d 的方差为负：%g", precision, variance)
		}
		if avgVolatility <= 0 {
			t.Errorf("精度 %d 的平均波动非正：%g", precision, avgVolatility)
		}
		if maxError := summary.MaxAbsoluteError(summary); !maxError.IsZero() {
			t.Errorf("精度 %d 对自身最大绝对误差应为 0，得到 %s", precision, maxError)
		}
	}
}

func TestPrecisionSummaryConvergesToBaseline(t *testing.T) {
	baseline, err := numexamples.ComputePrecisionSummary(64)
	if err != nil {
		t.Fatal(err)
	}
	var previous coreNum.Num
	for position, precision := range []int{8, 12, 16, 24, 32, 48} {
		summary, err := numexamples.ComputePrecisionSummary(precision)
		if err != nil {
			t.Fatalf("精度 %d 汇总失败：%v", precision, err)
		}
		maxError := summary.MaxAbsoluteError(baseline)
		requireFiniteNum(t, "最大绝对误差", maxError)
		if maxError.Float64() <= 0 {
			t.Errorf("精度 %d 相对基准误差非正：%s", precision, maxError)
		}
		if position > 0 && !maxError.Less(previous) {
			t.Errorf("精度 %d 的误差 %s 未小于前档误差 %s", precision, maxError, previous)
		}
		previous = maxError
	}
	baseA := numexamples.PrecisionSummary{
		EMA: coreNum.Double(0), Mean: coreNum.Double(0),
		Variance: coreNum.Double(0), AvgVolatility: coreNum.Double(0),
	}
	baseB := numexamples.PrecisionSummary{
		EMA: coreNum.Double(1.5), Mean: coreNum.Double(-2),
		Variance: coreNum.Double(0.25), AvgVolatility: coreNum.Double(-0.75),
	}
	if got := baseA.MaxAbsoluteError(baseB).Float64(); got != 2 {
		t.Errorf("最大绝对误差为 %g，期望 2", got)
	}
	if got := baseB.MaxAbsoluteError(baseA).Float64(); got != 2 {
		t.Errorf("反向最大绝对误差为 %g，期望 2", got)
	}
}

func TestPrecisionSummaryRejectsNonPositivePrecision(t *testing.T) {
	for _, precision := range []int{0, -7} {
		if _, err := numexamples.ComputePrecisionSummary(precision); err == nil {
			t.Errorf("精度 %d 应被拒绝", precision)
		}
	}
}
