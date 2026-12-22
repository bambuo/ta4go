package ta

import "github.com/biuware/ta4go/num"

func (b Bar) Bullish() bool { return b.Open.Less(b.Close) }
func (b Bar) Bearish() bool { return b.Close.Less(b.Open) }

// DirectionalMovement 汇总同一组窗口下的正负方向变动、方向指标和趋势强度。
type DirectionalMovement struct {
	PlusDM, MinusDM, PlusDI, MinusDI, DX, ADX Indicator
}

func (s *Series) Directional(diPeriod, adxPeriod int) DirectionalMovement {
	checkPeriod(diPeriod)
	checkPeriod(adxPeriod)
	atr := s.ATR(diPeriod)
	movement := func(positive bool) Indicator {
		return s.Map(1, func(i int, b Bar) num.Num {
			if i > 0 {
				prev := s.Bar(i - 1)
				up, down := b.High.Sub(prev.High), prev.Low.Sub(b.Low)
				if !positive {
					up, down = down, up
				}
				if down.Less(up) && (num.Num{}).Less(up) {
					return up
				}
			}
			return b.Close.FromFloat(0)
		})
	}
	direction := func(dm Indicator) Indicator {
		smoothed := dm.MMA(diPeriod)
		return s.Map(max(atr.unstable, dm.unstable+smoothed.unstable), func(i int, _ Bar) num.Num {
			v := atr.Value(i)
			if v.IsZero() {
				return v
			}
			return smoothed.Value(i).Div(v).Mul(hundred)
		})
	}
	up, down := movement(true), movement(false)
	plus, minus := direction(up), direction(down)
	dx := s.Map(max(plus.unstable, minus.unstable), func(i int, _ Bar) num.Num {
		a, b := plus.Value(i), minus.Value(i)
		sum := a.Add(b)
		if sum.IsZero() {
			return sum
		}
		return a.Sub(b).Abs().Div(sum).Mul(hundred)
	})
	// 预热完成前也返回已有的平滑结果，规则根据不稳定期决定是否采用。
	adx := dx.MMA(adxPeriod)
	adx.unstable += dx.unstable
	return DirectionalMovement{
		indicatorWithOrderedDescriptor(up, "PlusDMIndicator", nil),
		indicatorWithOrderedDescriptor(down, "MinusDMIndicator", nil),
		indicatorWithOrderedDescriptor(plus, "PlusDIIndicator", []ComponentParameter{{"barCount", diPeriod}}),
		indicatorWithOrderedDescriptor(minus, "MinusDIIndicator", []ComponentParameter{{"barCount", diPeriod}}),
		indicatorWithOrderedDescriptor(dx, "DXIndicator", []ComponentParameter{{"barCount", diPeriod}}),
		indicatorWithOrderedDescriptor(adx, "ADXIndicator", []ComponentParameter{{"diBarCount", diPeriod}, {"adxBarCount", adxPeriod}}),
	}
}

// Trend 使用当前 ADX 和上一根 K 线的正负方向指标，避免用当前方向替代前一根方向。
func (d DirectionalMovement) Trend(up bool, threshold num.Num) Values[bool] {
	unstable := max(d.ADX.unstable, 1+max(d.PlusDI.unstable, d.MinusDI.unstable))
	return d.ADX.series.MapValues(unstable, func(i int, _ Bar) bool {
		if i < unstable || !threshold.Less(d.ADX.Value(i)) {
			return false
		}
		a, b := d.PlusDI.Value(i-1), d.MinusDI.Value(i-1)
		if up {
			return b.Less(a)
		}
		return a.Less(b)
	})
}
