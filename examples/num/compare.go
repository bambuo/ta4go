// Package num 提供数值类型和十进制精度对照示例。
package num

import (
	"errors"
	"fmt"
	"math"
	"time"

	shopspring "github.com/shopspring/decimal"

	"github.com/biuware/ta4go"
	coreNum "github.com/biuware/ta4go/num"
)

// ComparisonResult 保存三种数值工厂的收益及相对 256 位基准的误差百分比。
type ComparisonResult struct {
	DoubleReturn          coreNum.Num
	Decimal16Return       coreNum.Num
	Decimal256Return      coreNum.Num
	DoubleErrorPercent    coreNum.Num
	Decimal16ErrorPercent coreNum.Num
}

func comparisonSeries(prices []int, prototype coreNum.Num) (*ta.Series, error) {
	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	bars := make([]ta.Bar, len(prices))
	twentyOne, five := prototype.FromFloat(21), prototype.FromFloat(5)
	zero := prototype.FromFloat(0)
	for i, price := range prices {
		open := prototype.FromFloat(float64(price))
		closePrice := open.Add(twentyOne)
		bars[i] = ta.Bar{Period: 24 * time.Hour, End: start.Add(time.Duration(i+1) * time.Second),
			Open: open, High: closePrice, Low: open.Sub(five), Close: closePrice, Volume: zero, Amount: zero}
	}
	return ta.NewSeries(bars)
}

func runNumberTypeStrategy(series *ta.Series) (coreNum.Num, error) {
	closePrice := series.Close()
	rsi := closePrice.RSI(100)
	macd := rsi.MACD(12, 26)
	emaShort, emaLong := rsi.EMA(12), rsi.EMA(26)
	macdDifference := ta.BinaryDifference(emaShort, emaLong).Indicator
	strategy := ta.Strategy{
		Entry: ta.IsEqualRule(macd, macdDifference),
		Exit:  series.Low().Under(series.High()),
	}
	record, err := series.Backtest(strategy, ta.Execution{})
	if err != nil {
		return coreNum.NaN(), err
	}
	return ta.GrossReturnCriterion(ta.MultiplicativeReturn).Calculate(series, record), nil
}

// RunCompareNumTypes 使用相同确定性价格序列比较双精度、16 位十进制及 256 位十进制回测。
func RunCompareNumTypes(prices []int) (ComparisonResult, error) {
	if len(prices) == 0 {
		return ComparisonResult{}, errors.New("数值类型比较需要非空价格序列")
	}
	decimal256, err := coreNum.ParsePrecision("0", 256)
	if err != nil {
		return ComparisonResult{}, err
	}
	factories := []coreNum.Num{coreNum.Double(0), coreNum.Int(0), decimal256}
	returns := make([]coreNum.Num, len(factories))
	for i, prototype := range factories {
		series, err := comparisonSeries(prices, prototype)
		if err != nil {
			return ComparisonResult{}, err
		}
		returns[i], err = runNumberTypeStrategy(series)
		if err != nil {
			return ComparisonResult{}, fmt.Errorf("第 %d 种数值类型回测失败：%w", i, err)
		}
	}
	toHighPrecision := func(value coreNum.Num) (coreNum.Num, error) {
		return coreNum.ParsePrecision(value.String(), 256)
	}
	doubleValue, err := toHighPrecision(returns[0])
	if err != nil {
		return ComparisonResult{}, err
	}
	decimalValue, err := toHighPrecision(returns[1])
	if err != nil {
		return ComparisonResult{}, err
	}
	standard, err := toHighPrecision(returns[2])
	if err != nil {
		return ComparisonResult{}, err
	}
	hundred, _ := coreNum.ParsePrecision("100", 256)
	errorPercent := func(value coreNum.Num) coreNum.Num {
		return value.Sub(standard).Div(standard).Mul(hundred)
	}
	return ComparisonResult{
		DoubleReturn: returns[0], Decimal16Return: returns[1], Decimal256Return: returns[2],
		DoubleErrorPercent: errorPercent(doubleValue), Decimal16ErrorPercent: errorPercent(decimalValue),
	}, nil
}

// PrecisionSummary 是 DecimalNum 精度性能研究中的四项汇总。
type PrecisionSummary struct {
	Precision                          int
	EMA, Mean, Variance, AvgVolatility coreNum.Num
}

func precisionSampleValues() []string {
	const sampleSize = 512
	values := make([]string, sampleSize)
	for index := range sampleSize {
		base := math.Sin(float64(index)/10.0)*250 + 1000 + float64(index)*0.1
		value, err := shopspring.NewFromString(coreNum.Double(base).String())
		if err != nil {
			panic(err)
		}
		values[index] = value.Round(8).StringFixed(8)
	}
	return values
}

// ComputePrecisionSummary 在指定有效位数下逐样本执行汇总统计循环并计算结果。
func ComputePrecisionSummary(precision int) (PrecisionSummary, error) {
	if precision <= 0 {
		return PrecisionSummary{}, errors.New("十进制精度必须为正数")
	}
	samples := precisionSampleValues()
	parse := func(text string) coreNum.Num {
		value, err := coreNum.ParsePrecision(text, int32(precision))
		if err != nil {
			panic(err)
		}
		return value
	}
	alpha, one := parse("0.2"), parse("1")
	decay := one.Sub(alpha)
	ema, prev := parse(samples[0]), parse(samples[0])
	sum, sumSquared, volatility := parse("0"), parse("0"), parse("0")
	for _, sample := range samples {
		value := parse(sample)
		sum = sum.Add(value)
		sumSquared = sumSquared.Add(value.Mul(value))
		delta := value.Sub(prev)
		volatility = volatility.Add(delta.Abs())
		ema = ema.Mul(decay).Add(value.Mul(alpha))
		prev = value
	}
	count := parse(fmt.Sprint(len(samples)))
	mean := sum.Div(count)
	variance := sumSquared.Div(count).Sub(mean.Mul(mean))
	avgVolatility := volatility.Div(count)
	return PrecisionSummary{Precision: precision, EMA: ema, Mean: mean, Variance: variance, AvgVolatility: avgVolatility}, nil
}

// MaxAbsoluteError 返回当前精度汇总相对基准四项结果的最大绝对差。
func (s PrecisionSummary) MaxAbsoluteError(baseline PrecisionSummary) coreNum.Num {
	values := []coreNum.Num{
		s.EMA.Sub(baseline.EMA).Abs(), s.Mean.Sub(baseline.Mean).Abs(),
		s.Variance.Sub(baseline.Variance).Abs(), s.AvgVolatility.Sub(baseline.AvgVolatility).Abs(),
	}
	maximum := values[0]
	for _, value := range values[1:] {
		if maximum.Less(value) {
			maximum = value
		}
	}
	return maximum
}
