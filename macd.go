package ta

import "github.com/biuware/ta4go/num"

// MACDLines 共享主线、信号线和柱状图，避免重复计算信号均线。
type MACDLines struct{ Line, Signal, Histogram Indicator }
type MACDLineValues struct{ Line, Signal, Histogram num.Num }

func (lines MACDLines) Value(i int) MACDLineValues {
	return MACDLineValues{lines.Line.Value(i), lines.Signal.Value(i), lines.Histogram.Value(i)}
}

func (line Indicator) MACDSignal(n int) MACDLines {
	return line.MACDSignalWith(n, Indicator.EMA, false)
}

// MACDSignalWith 可自定义信号均线。reverse 为真时计算信号线减主线。
func (line Indicator) MACDSignalWith(n int, average func(Indicator, int) Indicator, reverse bool) MACDLines {
	checkPeriod(n)
	if average == nil {
		panic("信号线均线函数不能为空")
	}
	signal := average(line, n)
	a, b := line, signal
	if reverse {
		a, b = b, a
	}
	return MACDLines{line, signal, a.combine(b, num.Num.Sub)}
}

type MACDV struct {
	Fast, Slow, FastATR, SlowATR Indicator
	MACDLines
}

// MACDV 使用成交量除以各自周期的 ATR 作为指数均线权重。
func (x Indicator) MACDV(fast, slow, signal int) MACDV {
	if fast > slow {
		panic("快速周期不能大于慢速周期")
	}
	v := x.series.Volume()
	branch := func(n int) (Indicator, Indicator) {
		atr := x.series.ATR(n)
		weights := v.combine(atr, num.Num.Div)
		return x.VWMAWith(weights, n, Indicator.EMA), atr
	}
	a, fastATR := branch(fast)
	b, slowATR := a, fastATR
	if fast != slow {
		b, slowATR = branch(slow)
	}
	line := a.combine(b, num.Num.Sub)
	line = indicatorWithOrderedDescriptor(line, "MACDVIndicator", []ComponentParameter{
		{"shortBarCount", fast}, {"longBarCount", slow}, {"defaultSignalBarCount", signal},
	}, x.serializationChild())
	return MACDV{a, b, fastATR, slowATR, line.MACDSignal(signal)}
}

// VolatilityNormalizedMACD 按 ATR 归一化普通 MACD 的均线差。
func (x Indicator) VolatilityNormalizedMACD(fast, slow, period, signal int, scale num.Num) MACDLines {
	if !num.Int(0).Less(scale) {
		panic("归一化倍数必须为正数")
	}
	spread, atr := x.MACD(fast, slow), x.series.ATR(period)
	line := x.series.afterWarmup(max(spread.unstable, atr.unstable), func(i int) num.Num {
		d, r := spread.Value(i), atr.Value(i)
		if r.IsZero() && d.IsZero() {
			return r
		}
		return d.Div(r).Mul(scale)
	})
	lines := line.MACDSignal(signal)
	lines.Line = indicatorWithOrderedDescriptor(lines.Line, "VolatilityNormalizedMACDIndicator", []ComponentParameter{
		{"fastBarCount", fast}, {"slowBarCount", slow}, {"atrBarCount", period},
		{"defaultSignalBarCount", signal}, {"scaleFactor", descriptorNumberText(scale)},
	}, x.serializationChild())
	return lines
}

type MACDVMomentumState uint8

const (
	MomentumUndefined MACDVMomentumState = iota
	MomentumHighRisk
	MomentumRallyingOrRetracing
	MomentumRanging
	MomentumReboundingOrReversing
	MomentumLowRisk
)

func (s MACDVMomentumState) String() string {
	switch s {
	case MomentumHighRisk:
		return "HIGH_RISK"
	case MomentumRallyingOrRetracing:
		return "RALLYING_OR_RETRACING"
	case MomentumRanging:
		return "RANGING"
	case MomentumReboundingOrReversing:
		return "REBOUNDING_OR_REVERSING"
	case MomentumLowRisk:
		return "LOW_RISK"
	default:
		return "UNDEFINED"
	}
}

type MACDVMomentumProfile struct {
	PositiveRange, PositiveRisk, NegativeRange, NegativeRisk num.Num
}

func DefaultMACDVMomentumProfile() MACDVMomentumProfile {
	return MACDVMomentumProfile{num.Int(50), num.Int(150), num.Int(-50), num.Int(-150)}
}

func (p MACDVMomentumProfile) validate() {
	if p.PositiveRange.Less(num.Int(0)) || num.Int(0).Less(p.NegativeRange) || !p.PositiveRange.Less(p.PositiveRisk) || !p.NegativeRisk.Less(p.NegativeRange) {
		panic("动量阈值必须满足负风险值小于负区间边界、正风险值大于正区间边界，且区间包含零")
	}
}

func (p MACDVMomentumProfile) Classify(value num.Num) MACDVMomentumState {
	p.validate()
	return p.classify(value)
}
func (p MACDVMomentumProfile) classify(value num.Num) MACDVMomentumState {
	switch {
	case value.IsNaN():
		return MomentumUndefined
	case p.PositiveRisk.Less(value):
		return MomentumHighRisk
	case !value.Less(p.PositiveRange):
		return MomentumRallyingOrRetracing
	case !value.Less(p.NegativeRange):
		return MomentumRanging
	case !value.Less(p.NegativeRisk):
		return MomentumReboundingOrReversing
	default:
		return MomentumLowRisk
	}
}

func (line Indicator) MomentumStates(profile MACDVMomentumProfile) Values[MACDVMomentumState] {
	profile.validate()
	return line.series.MapValues(line.unstable, func(i int, _ Bar) MACDVMomentumState {
		if i < line.unstable {
			return MomentumUndefined
		}
		return profile.classify(line.Value(i))
	})
}
