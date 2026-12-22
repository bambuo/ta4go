package ta

import "github.com/biuware/ta4go/num"

func (x Indicator) squaredLogReturn() Indicator {
	value := x.LogReturn(1)
	return x.series.Map(value.unstable, func(i int, _ Bar) num.Num {
		v := value.Value(i)
		return v.Mul(v)
	})
}

// RealizedVolatility 返回滚动窗口内对数回报平方均值的平方根。
func (x Indicator) RealizedVolatility(barCount int) Indicator {
	meanSquare := x.squaredLogReturn().SMA(barCount)
	unstable := meanSquare.unstable
	result := x.series.Map(unstable, func(i int, _ Bar) num.Num {
		if i < unstable {
			return num.NaN()
		}
		value := meanSquare.Value(i)
		if !finiteNumber(value) || value.Less(value.FromFloat(0)) {
			return num.NaN()
		}
		volatility := value.Sqrt()
		if !finiteNumber(volatility) {
			return num.NaN()
		}
		return volatility
	})
	return indicatorWithOrderedDescriptor(result, "RealizedVolatilityIndicator", []ComponentParameter{{"barCount", barCount}}, x.serializationChild())
}

func (s *Series) RealizedVolatility(barCount int) Indicator {
	return s.Close().RealizedVolatility(barCount)
}

// StandardizedReturn 用前一期的已实现波动率标准化当前对数回报。
func (x Indicator) StandardizedReturn(volatilityBarCount int) Indicator {
	if volatilityBarCount < 2 {
		panic("标准化回报的波动窗口至少为二")
	}
	currentReturn := x.LogReturn(1)
	volatility := x.RealizedVolatility(volatilityBarCount)
	unstable := volatility.unstable + 1
	result := x.series.Map(unstable, func(i int, _ Bar) num.Num {
		if i < unstable {
			return num.NaN()
		}
		current, previous := currentReturn.Value(i), volatility.Value(i-1)
		if !finiteNumber(current) || !finiteNumber(previous) || !previous.FromFloat(0).Less(previous) {
			return num.NaN()
		}
		value := current.Div(previous)
		if !finiteNumber(value) {
			return num.NaN()
		}
		return value
	})
	return indicatorWithOrderedDescriptor(result, "StandardizedReturnIndicator", []ComponentParameter{{"volatilityBarCount", volatilityBarCount}}, x.serializationChild())
}

func (s *Series) StandardizedReturn() Indicator { return s.Close().StandardizedReturn(60) }

// VolatilityOfVolatility 返回已实现波动率在滚动窗口内的总体标准差。
func (x Indicator) VolatilityOfVolatility(volatilityBarCount, barCount int) Indicator {
	if volatilityBarCount < 1 || barCount < 2 {
		panic("波动率之波动需要正的波动窗口及至少为二的统计窗口")
	}
	volatility := x.RealizedVolatility(volatilityBarCount)
	deviation := volatility.StandardDeviation(barCount, Population)
	unstable := volatility.unstable + barCount - 1
	result := x.series.Map(unstable, func(i int, _ Bar) num.Num {
		if i < unstable {
			return num.NaN()
		}
		value := deviation.Value(i)
		if !finiteNumber(value) {
			return num.NaN()
		}
		return value
	})
	return indicatorWithOrderedDescriptor(result, "VolatilityOfVolatilityIndicator", []ComponentParameter{{"volatilityBarCount", volatilityBarCount}, {"barCount", barCount}}, x.serializationChild())
}

func (s *Series) VolatilityOfVolatility() Indicator { return s.Close().VolatilityOfVolatility(10, 60) }

// VolatilityExpansion 返回短期与长期已实现波动率之比的自然对数。
func (x Indicator) VolatilityExpansion(shortBarCount, longBarCount int) Indicator {
	if shortBarCount < 1 || longBarCount <= shortBarCount {
		panic("波动扩张需要正的短窗口以及更长的长窗口")
	}
	short, long := x.RealizedVolatility(shortBarCount), x.RealizedVolatility(longBarCount)
	unstable := max(short.unstable, long.unstable)
	result := x.series.Map(unstable, func(i int, _ Bar) num.Num {
		if i < unstable {
			return num.NaN()
		}
		a, b := short.Value(i), long.Value(i)
		zero := a.FromFloat(0)
		if !finiteNumber(a) || !finiteNumber(b) || !zero.Less(a) || !zero.Less(b) {
			return num.NaN()
		}
		ratio := a.Div(b).Log()
		if !finiteNumber(ratio) {
			return num.NaN()
		}
		return ratio
	})
	return indicatorWithOrderedDescriptor(result, "VolatilityExpansionIndicator", []ComponentParameter{{"shortBarCount", shortBarCount}, {"longBarCount", longBarCount}}, x.serializationChild())
}

func (s *Series) VolatilityExpansion() Indicator { return s.Close().VolatilityExpansion(10, 60) }

// TrendDeceleration 对对数价格斜率的斜率取符号，上涨趋势中加速为负、减速为正。
func (x Indicator) TrendDeceleration(barCount int) Indicator {
	if barCount < 2 {
		panic("趋势减速的回归窗口至少为二")
	}
	unstable := x.unstable
	logPrice := x.series.Map(unstable, func(i int, _ Bar) num.Num {
		value := x.Value(i)
		if !finiteNumber(value) || !value.FromFloat(0).Less(value) {
			return num.NaN()
		}
		logValue := value.Log()
		if !finiteNumber(logValue) {
			return num.NaN()
		}
		return logValue
	})
	slope := logPrice.Regression(barCount).Slope
	acceleration := slope.Regression(barCount).Slope
	warm := acceleration.unstable
	result := x.series.Map(warm, func(i int, _ Bar) num.Num {
		if i < warm {
			return num.NaN()
		}
		current, change := slope.Value(i), acceleration.Value(i)
		if !finiteNumber(current) || !finiteNumber(change) || current.IsZero() {
			return num.NaN()
		}
		if current.FromFloat(0).Less(current) {
			return change.Negate()
		}
		return change
	})
	return indicatorWithOrderedDescriptor(result, "TrendDecelerationIndicator", []ComponentParameter{{"barCount", barCount}}, x.serializationChild())
}

func (s *Series) TrendDeceleration() Indicator { return s.Close().TrendDeceleration(20) }

// MomentumDisagreementIndicator 衡量慢速动量方向与快速标准化动量的背离。
type MomentumDisagreementIndicator struct {
	series                        *Series
	price, slowReturn, fastReturn Indicator
	fastVolatility                Indicator
	slow, fast                    int
	position                      *Side
	unstable                      int
	values                        []num.Num
}

func newMomentumDisagreement(price Indicator, slow, fast int, position *Side) *MomentumDisagreementIndicator {
	if fast < 2 || slow <= fast {
		panic("动量分歧需要至少为二的快窗口以及更大的慢窗口")
	}
	x := &MomentumDisagreementIndicator{series: price.series, price: price, slow: slow, fast: fast}
	if position != nil {
		if *position > Sell {
			panic("动量分歧持仓方向无效")
		}
		value := *position
		x.position = &value
	}
	x.slowReturn = price.LogReturn(slow)
	x.fastReturn = price.LogReturn(fast)
	x.fastVolatility = price.RealizedVolatility(fast)
	x.unstable = max(x.slowReturn.unstable, x.fastVolatility.unstable)
	x.values = make([]num.Num, price.series.Len())
	for i := range x.values {
		x.values[i] = x.calculate(i)
	}
	return x
}

func (x Indicator) MomentumDisagreement(slow, fast int, position ...Side) *MomentumDisagreementIndicator {
	var side *Side
	if len(position) > 1 {
		panic("动量分歧最多指定一个持仓方向")
	}
	if len(position) == 1 {
		side = &position[0]
	}
	return newMomentumDisagreement(x, slow, fast, side)
}

func (s *Series) MomentumDisagreement() *MomentumDisagreementIndicator {
	return newMomentumDisagreement(s.Close(), 252, 21, nil)
}

func (x *MomentumDisagreementIndicator) Value(index int) num.Num { return x.values[index] }
func (x *MomentumDisagreementIndicator) UnstableBars() int       { return x.unstable }
func (x *MomentumDisagreementIndicator) Indicator() Indicator {
	result := Indicator{series: x.series, values: x.values, unstable: x.unstable}
	return indicatorWithOrderedDescriptor(result, "MomentumDisagreementIndicator",
		[]ComponentParameter{{"slowBarCount", x.slow}, {"fastBarCount", x.fast}}, x.price.serializationChild())
}

func (x *MomentumDisagreementIndicator) FastMomentum(index int) num.Num {
	if index < x.fastVolatility.unstable || index < 0 || index >= x.series.Len() {
		return num.NaN()
	}
	fast, volatility := x.fastReturn.Value(index), x.fastVolatility.Value(index)
	zero := volatility.FromFloat(0)
	if !finiteNumber(fast) || !finiteNumber(volatility) || !zero.Less(volatility) {
		return num.NaN()
	}
	prototype := x.series.Bar(0).Close.FromFloat(0)
	scale := volatility.Mul(prototypeNumber(prototype, float64(x.fast)).Sqrt())
	normalized := fast.Div(scale)
	if !finiteNumber(normalized) {
		return num.NaN()
	}
	return normalized
}

func (x *MomentumDisagreementIndicator) calculate(index int) num.Num {
	if index < x.unstable {
		return num.NaN()
	}
	slow, fast := x.slowReturn.Value(index), x.FastMomentum(index)
	if !finiteNumber(slow) || !finiteNumber(fast) {
		return num.NaN()
	}
	zero := x.series.Bar(0).Close.FromFloat(0)
	slowSign := 0
	if zero.Less(slow) {
		slowSign = 1
	} else if slow.Less(zero) {
		slowSign = -1
	}
	direction := slowSign
	if x.position != nil {
		if *x.position == Buy {
			direction = 1
		} else {
			direction = -1
		}
	}
	if slowSign == 0 || slowSign != direction {
		return zero
	}
	opposing := fast
	if direction > 0 {
		opposing = fast.Negate()
	}
	if zero.Less(opposing) {
		return opposing
	}
	return zero
}
