package ta

import "github.com/biuware/ta4go/num"

// ReturnRepresentation 区分百分数、收益率、含本金的收益倍数和对数收益。
type ReturnRepresentation uint8

const (
	PercentageReturn ReturnRepresentation = iota
	DecimalReturn
	MultiplicativeReturn
	LogarithmicReturn
)

func (r ReturnRepresentation) FromTotal(total num.Num) num.Num {
	switch r {
	case MultiplicativeReturn:
		return total
	case LogarithmicReturn:
		return total.Log()
	default:
		return r.FromRate(total.Sub(num.Int(1)))
	}
}

func (r ReturnRepresentation) FromRate(rate num.Num) num.Num {
	switch r {
	case PercentageReturn:
		return rate.Mul(hundred)
	case DecimalReturn:
		return rate
	case MultiplicativeReturn:
		return rate.Add(num.Int(1))
	case LogarithmicReturn:
		return rate.Add(num.Int(1)).Log()
	default:
		panic("未知收益表示方式")
	}
}

func (r ReturnRepresentation) FromLog(value num.Num) num.Num {
	if r == LogarithmicReturn {
		return value
	}
	return r.FromTotal(value.Exp())
}

func (r ReturnRepresentation) Total(value num.Num) num.Num {
	switch r {
	case MultiplicativeReturn:
		return value
	case LogarithmicReturn:
		return value.Exp()
	case DecimalReturn:
		return value.Add(num.Int(1))
	case PercentageReturn:
		return value.Div(hundred).Add(num.Int(1))
	default:
		panic("未知收益表示方式")
	}
}

func (r ReturnRepresentation) Rate(value num.Num) num.Num {
	switch r {
	case PercentageReturn:
		return value.Div(hundred)
	case DecimalReturn, MultiplicativeReturn:
		// 保留加回本金后再减去本金的舍入顺序。
		return r.Total(value).Sub(num.Int(1))
	case LogarithmicReturn:
		return value.Exp().Sub(num.Int(1))
	default:
		panic("未知收益表示方式")
	}
}

// ChangeWith 以百分点为阈值。触发当根仍使用旧基准，下一根再切换到新基准。
func (x Indicator) ChangeWith(previous Indicator, threshold num.Num, kind ReturnRepresentation) Indicator {
	if previous.series != x.series {
		panic("变化率输入必须来自同一行情序列")
	}
	if kind > LogarithmicReturn {
		panic("未知收益表示方式")
	}
	warm := max(x.unstable, previous.unstable+1)
	baseline := num.NaN()
	return x.series.Map(warm, func(i int, _ Bar) num.Num {
		current := x.Value(i)
		if !threshold.IsZero() && i > 0 {
			v := x.Value(i - 1)
			if !v.IsNaN() && !v.IsZero() {
				change := v.Div(baseline).Mul(hundred).Sub(hundred).Abs()
				if baseline.IsNaN() || threshold.Less(change) || threshold.Equal(change) {
					baseline = v
				}
			}
		} else if i > 0 {
			baseline = previous.Value(i - 1)
		}
		if i < warm || current.IsZero() || baseline.IsZero() {
			return num.NaN()
		}
		if kind == DecimalReturn || kind == PercentageReturn && threshold.IsZero() {
			return kind.FromRate(current.Sub(baseline).Div(baseline))
		}
		ratio := current.Div(baseline)
		if ratio.IsZero() {
			return num.NaN()
		}
		switch kind {
		case LogarithmicReturn:
			return ratio.LogRatio()
		case PercentageReturn:
			return ratio.Mul(hundred).Sub(hundred)
		default:
			return ratio
		}
	})
}

func (x Indicator) LogReturn(n int) Indicator {
	checkPeriod(n)
	result := x.series.afterWarmup(x.unstable+n, func(i int) num.Num {
		current, previous := x.Value(i), x.Value(i-n)
		if !num.Int(0).Less(current) || !num.Int(0).Less(previous) {
			return num.NaN()
		}
		return current.Div(previous).Log()
	})
	source := x
	result.source = &source
	base := x.component
	if base == nil {
		base = ComponentDescriptorTypeOnly("UnknownIndicator")
	}
	result.component = NewComponentDescriptorBuilder().WithType("LogReturnIndicator").
		WithOrderedParameters([]ComponentParameter{{"barCount", n}}).AddComponent(base).Build()
	return result
}

func (s *Series) Chop(n int) Indicator { return s.ChopScaled(n, hundred) }

// ChopScaled 使用一周期 ATR 的累积和与高低价极差计算震荡指数。
func (s *Series) ChopScaled(n int, scale num.Num) Indicator {
	if n < 2 {
		panic("震荡指数周期必须至少为二")
	}
	atr := s.ATR(1).runningTotalFrom(n, n)
	high, low := s.High().Highest(n), s.Low().Lowest(n)
	var divisor num.Num
	result := s.afterWarmup(n, func(i int) num.Num {
		if i == n {
			divisor = s.Bar(i).Close.FromFloat(float64(n)).Log()
		}
		span := high.Value(i).Sub(low.Value(i))
		if !num.Int(0).Less(span) {
			return num.NaN()
		}
		return atr.Value(i).Div(span).Log().Div(divisor).Mul(scale)
	})
	var scaleParameter any = descriptorNumberText(scale)
	if scale.Equal(scale.Floor()) {
		scaleParameter = int64(scale.Float64())
	}
	return indicatorWithOrderedDescriptor(result, "ChopIndicator", []ComponentParameter{{"ciTimeFrame", n}, {"scaleTo", scaleParameter}})
}
