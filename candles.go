package ta

import (
	"math"

	"github.com/biuware/ta4go/num"
	"github.com/shopspring/decimal"
)

// CandlePattern 对应 ta4j 的布尔 K 线形态。旧版乌云和刺透保留独立趋势条件。
type CandlePattern uint8

const (
	BullishEngulfing CandlePattern = iota
	BearishEngulfing
	BullishHarami
	BearishHarami
	BullishKicker
	BearishKicker
	BullishMarubozu
	BearishMarubozu
	DarkCloudCover
	DarkCloud
	Doji
	EveningStar
	Hammer
	HangingMan
	InvertedHammer
	MorningStar
	Piercing
	PiercingLine
	ShootingStar
	ThreeBlackCrows
	ThreeInsideDown
	ThreeInsideUp
	ThreeWhiteSoldiers
)

// MarubozuRatios 依次表示实体相对前期均值的下限、上下影线相对当前实体的上限。
type MarubozuRatios struct{ Body, Upper, Lower float64 }

// CandleConfig 只用之前的 K 线计算实体和振幅基准。星形允许完全穿透，双线形态要求部分穿透。
type CandleConfig struct {
	Period                                                     int
	DojiFactor, StarPenetration, LinePenetration, BigBodyRatio float64
	Marubozu                                                   *MarubozuRatios
}

func DefaultCandleConfig() CandleConfig {
	return CandleConfig{Period: 5, DojiFactor: .1, StarPenetration: .5, LinePenetration: .5, BigBodyRatio: .03}
}

// Candles 共享实体、上下影线和历史均值。形态值可直接通过 Rule(values.Value) 用于策略。
type Candles struct {
	Body, RealBody, Range, UpperShadow, LowerShadow Indicator
	config                                          CandleConfig
	priorBody, priorRange                           Indicator
}

func (s *Series) Candles() Candles { return s.CandlesWith(DefaultCandleConfig()) }

func (s *Series) CandlesWith(cfg CandleConfig) Candles {
	valid := func(v float64) bool { return v >= 0 && !math.IsInf(v, 0) }
	if cfg.Period < 1 || cfg.Period > 1000 || !valid(cfg.DojiFactor) || !valid(cfg.BigBodyRatio) ||
		!(cfg.StarPenetration > 0 && cfg.StarPenetration <= 1) || !(cfg.LinePenetration > 0 && cfg.LinePenetration < 1) {
		panic("K 线形态参数无效")
	}
	if m := cfg.Marubozu; m != nil {
		if !valid(m.Body) || m.Body == 0 || !valid(m.Upper) || !valid(m.Lower) {
			panic("光头光脚线比例无效")
		}
		cfg.Marubozu = new(*m)
	}
	signed := s.Map(0, func(_ int, b Bar) num.Num { return b.Close.Sub(b.Open) })
	body := s.Map(0, func(i int, _ Bar) num.Num { return signed.Value(i).Abs() })
	spread := s.Map(0, func(_ int, b Bar) num.Num { return b.High.Sub(b.Low) })
	return Candles{config: cfg, Body: body, RealBody: signed, Range: spread,
		UpperShadow: s.Map(0, func(_ int, b Bar) num.Num { return b.High.Sub(b.Open.Max(b.Close)) }),
		LowerShadow: s.Map(0, func(_ int, b Bar) num.Num { return b.Open.Min(b.Close).Sub(b.Low) }),
		priorBody:   body.SMA(cfg.Period).Previous(1), priorRange: spread.SMA(cfg.Period).Previous(1)}
}

// 临近浮点舍入边界时使用十进制原值重算，避免相等边界被窗口累加误差改变。
func (c Candles) comparePrior(i int, value num.Num, factor float64, body bool) bool {
	baseline, source := c.priorRange.Value(i), c.Range
	if body {
		baseline, source = c.priorBody.Value(i), c.Body
	}
	if value.IsNaN() || baseline.IsNaN() || value.Less(num.Num{}) || baseline.Less(num.Num{}) {
		return false
	}
	if factor == 0 {
		return value.IsZero()
	}
	scaled := value.Div(value.FromFloat(factor))
	if factor == .1 {
		scaled = value.Mul(num.Int(10))
	}
	if scaled.IsDouble() && baseline.IsDouble() {
		a, b := scaled.Float64(), baseline.Float64()
		ulp := func(v float64) float64 { return math.Nextafter(v, math.Inf(1)) - v }
		if math.Abs(a-b) <= float64(c.config.Period)*max(ulp(a), ulp(b)) {
			sum := decimal.Zero
			for _, v := range source.values[i-c.config.Period : i] {
				if v.IsNaN() {
					return false
				}
				sum = sum.Add(decimal.NewFromFloat(v.Float64()))
			}
			left := decimal.NewFromFloat(value.Float64()).Mul(decimal.NewFromInt(int64(c.config.Period)))
			cmp := left.Cmp(sum.Mul(decimal.NewFromFloat(factor)))
			return cmp < 0 || (!body && cmp == 0)
		}
	}
	if body {
		return scaled.Less(baseline)
	}
	return atMost(scaled, baseline)
}

func (c Candles) short(i int) bool           { return c.comparePrior(i, c.Body.Value(i), .5, true) }
func (c Candles) long(i int) bool            { return c.priorBody.Value(i).Less(c.Body.Value(i)) }
func (c Candles) near(i int, v num.Num) bool { return c.comparePrior(i, v, .1, false) }

func (c Candles) marubozu(i int, custom bool) bool {
	upper, lower := c.UpperShadow.Value(i), c.LowerShadow.Value(i)
	if m := c.config.Marubozu; custom && m != nil {
		body := c.Body.Value(i)
		return c.priorBody.Value(i).Mul(body.FromFloat(m.Body)).Less(body) &&
			atMost(num.Num{}, upper) && atMost(num.Num{}, lower) && atMost(upper, body.Mul(body.FromFloat(m.Upper))) && atMost(lower, body.Mul(body.FromFloat(m.Lower)))
	}
	return c.long(i) && c.near(i, upper) && c.near(i, lower)
}

func containsBody(outer, inner Bar) bool {
	return atMost(outer.Open.Min(outer.Close), inner.Open.Min(inner.Close)) && atMost(inner.Open.Max(inner.Close), outer.Open.Max(outer.Close))
}

func (c Candles) harami(i int, bull bool) bool {
	a, b := c.Body.series.Bar(i-1), c.Body.series.Bar(i)
	opposite := bull && a.Bearish() && b.Bullish() || !bull && a.Bullish() && b.Bearish()
	return opposite && c.long(i-1) && c.short(i) && containsBody(a, b)
}

func penetration(b Bar, ratio float64) num.Num {
	weight := b.Open.FromFloat(ratio)
	return b.Close.Mul(num.Int(1).Sub(weight)).Add(b.Open.Mul(weight))
}

// Pattern 对预热不足的索引返回 false。默认窗口为前 5 根，穿透比例为 50%。
func (c Candles) Pattern(pattern CandlePattern) Values[bool] {
	s := c.Body.series
	warm := c.config.Period
	var trend Values[bool]
	switch pattern {
	case BullishEngulfing, BearishEngulfing:
		warm = 1
	case BullishHarami, BearishHarami, BullishKicker, BearishKicker, DarkCloudCover, PiercingLine:
		warm++
	case MorningStar, EveningStar, ThreeInsideUp, ThreeInsideDown, ThreeWhiteSoldiers, ThreeBlackCrows:
		warm += 2
	case DarkCloud, Piercing:
		trend = s.Directional(5, 5).Trend(pattern == DarkCloud, num.Int(25))
		warm = trend.unstable
	case Doji, Hammer, HangingMan, InvertedHammer, ShootingStar, BullishMarubozu, BearishMarubozu:
	default:
		panic("未知 K 线形态")
	}
	return s.MapValues(warm, func(i int, b Bar) bool {
		if i < warm {
			return false
		}
		prev := s.Bar(i - 1)
		bull, bear := b.Bullish(), b.Bearish()
		up, down := bull && prev.Bearish(), bear && prev.Bullish()
		switch pattern {
		case BullishEngulfing, BearishEngulfing:
			return (pattern == BullishEngulfing && up || pattern == BearishEngulfing && down) && containsBody(b, prev) && !containsBody(prev, b)
		case BullishHarami, BearishHarami:
			return c.harami(i, pattern == BullishHarami)
		case BullishKicker, BearishKicker:
			gap := pattern == BullishKicker && up && prev.Open.Less(b.Open) || pattern == BearishKicker && down && b.Open.Less(prev.Open)
			return gap && c.marubozu(i-1, false) && c.marubozu(i, false)
		case BullishMarubozu, BearishMarubozu:
			return (pattern == BullishMarubozu && bull || pattern == BearishMarubozu && bear) && c.marubozu(i, true)
		case Doji:
			return c.comparePrior(i, c.Body.Value(i), c.config.DojiFactor, false)
		case Hammer, HangingMan:
			if !c.short(i) || !c.priorBody.Value(i).Mul(num.Int(2)).Less(c.LowerShadow.Value(i)) || !c.near(i, c.UpperShadow.Value(i)) {
				return false
			}
			if pattern == Hammer {
				return c.near(i, b.Open.Min(b.Close).Sub(prev.Low).Abs())
			}
			return c.near(i, b.Open.Max(b.Close).Sub(prev.High).Abs())
		case InvertedHammer, ShootingStar:
			gap := pattern == InvertedHammer && b.Open.Less(prev.Close) || pattern == ShootingStar && prev.Close.Less(b.Open)
			return gap && c.short(i) && c.priorBody.Value(i).Mul(num.Int(2)).Less(c.UpperShadow.Value(i)) && c.near(i, c.LowerShadow.Value(i))
		case DarkCloud, Piercing:
			threshold := b.Open.FromFloat(c.config.BigBodyRatio)
			if !trend.Value(i) || !atMost(threshold, c.Body.Value(i-1).Div(prev.Open)) || !atMost(threshold, c.Body.Value(i).Div(b.Open)) {
				return false
			}
			mid := c.Body.Value(i - 1).Div(num.Int(2)).Add(prev.Open.Min(prev.Close))
			if pattern == Piercing {
				return up && b.Open.Less(prev.Close) && mid.Less(b.Close)
			}
			return down && prev.Close.Less(b.Open) && b.Close.Less(mid)
		case PiercingLine, DarkCloudCover:
			if !c.long(i - 1) {
				return false
			}
			level := penetration(prev, c.config.LinePenetration)
			if pattern == PiercingLine {
				return up && b.Open.Less(prev.Low) && b.Close.Less(prev.Open) && atMost(level, b.Close)
			}
			return down && prev.High.Less(b.Open) && prev.Open.Less(b.Close) && atMost(b.Close, level)
		}
		first := s.Bar(i - 2)
		switch pattern {
		case MorningStar, EveningStar:
			if !c.long(i-2) || !c.short(i-1) || !c.long(i) {
				return false
			}
			level := penetration(first, c.config.StarPenetration)
			if pattern == MorningStar {
				return first.Bearish() && prev.Open.Max(prev.Close).Less(first.Close) && bull && atMost(level, b.Close)
			}
			return first.Bullish() && first.Close.Less(prev.Open.Min(prev.Close)) && bear && atMost(b.Close, level)
		case ThreeInsideUp:
			return c.harami(i-1, true) && bull && first.Open.Less(b.Close)
		case ThreeInsideDown:
			return c.harami(i-1, false) && bear && b.Close.Less(first.Open)
		case ThreeWhiteSoldiers:
			return first.Bullish() && prev.Bullish() && bull && first.Close.Less(prev.Close) && prev.Close.Less(b.Close) &&
				atMost(first.Open, prev.Open) && atMost(prev.Open, first.Close) && atMost(prev.Open, b.Open) && atMost(b.Open, prev.Close) &&
				c.near(i-2, c.UpperShadow.Value(i-2)) && c.near(i-1, c.UpperShadow.Value(i-1)) && c.near(i, c.UpperShadow.Value(i))
		case ThreeBlackCrows:
			leading := s.Bar(i - 3)
			return leading.Bullish() && first.Bearish() && prev.Bearish() && bear && first.Open.Less(leading.High) &&
				first.Close.Less(prev.Open) && prev.Open.Less(first.Open) && prev.Close.Less(first.Close) && prev.Close.Less(b.Open) && b.Open.Less(prev.Open) && b.Close.Less(prev.Close) &&
				c.near(i-2, c.LowerShadow.Value(i-2)) && c.near(i-1, c.LowerShadow.Value(i-1)) && c.near(i, c.LowerShadow.Value(i))
		}
		return false
	})
}
