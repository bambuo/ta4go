package ta

import "github.com/biuware/ta4go/num"

// RatioValue 在样本没有正时长时保留原始比率。
type RatioValue struct{ Period, Annualized num.Num }

func (s SampleSummary) ratio(value num.Num) RatioValue {
	result := RatioValue{value, value}
	if factor, ok := s.AnnualizationFactor(); ok {
		result.Annualized = value.Mul(factor)
	}
	return result
}

// SharpeRatio 使用样本标准差。样本不足或收益恒定时返回零。
func (s *Series) SharpeRatio(r Record, cfg RatioSettings) RatioValue {
	samples := s.ExcessReturns(r, cfg).Samples(cfg.Frequency, cfg.Zone)
	summary := SummarizeSamples(samples)
	if summary.Count < 2 {
		return RatioValue{}
	}
	sd := summary.Variance().Sqrt()
	if sd.IsZero() {
		return RatioValue{}
	}
	return summary.ratio(summary.Mean.Div(sd))
}

// SortinoRatio 始终按市价估值（强制 RealizedOnly 为假），IgnoreOpen 设置保持不变。
// 下行标准差的分子只含负收益的平方，分母为全部样本数。
func (s *Series) SortinoRatio(r Record, cfg RatioSettings) RatioValue {
	cfg.Equity.RealizedOnly = false
	samples := s.ExcessReturns(r, cfg).Samples(cfg.Frequency, cfg.Zone)
	if len(samples) < 2 {
		return RatioValue{}
	}
	var squares num.Num
	for _, sample := range samples {
		v := sample.Value
		if v.Less(num.Int(0)) {
			squares = squares.Add(v.Mul(v))
		}
	}
	if squares.IsZero() {
		return RatioValue{num.NaN(), num.NaN()}
	}
	deviation := squares.Div(num.Int(int64(len(samples)))).Sqrt()
	summary := SummarizeSamples(samples)
	return summary.ratio(summary.Mean.Div(deviation))
}

// AnnualizedReturn 按窗口首尾收盘时刻计算复合年化收益率。
func (c EquityCurve) AnnualizedReturn() num.Num {
	if c.Last <= c.First {
		return num.Int(0)
	}
	years := c.CashFlow.series.DeltaYears(c.First, c.Last)
	if years.IsZero() {
		return num.Int(0)
	}
	one := num.Int(1)
	return c.CashFlow.Value(c.Last).Div(one).Pow(one.Div(years)).Sub(one)
}

// CalmarRatio 在没有回撤时直接返回年化收益。
func (c EquityCurve) CalmarRatio(kind ReturnRepresentation) num.Num {
	if c.Last <= c.First {
		return num.Int(0)
	}
	value := c.AnnualizedReturn()
	if drop := c.MaximumDrawdown().Amount; !drop.IsZero() {
		value = value.Div(drop)
	}
	return kind.FromRate(value)
}
