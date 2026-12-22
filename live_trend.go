package ta

import "github.com/biuware/ta4go/num"

// AwesomeOscillator 使用中位价两条简单均线的差值。
func (x *LiveIndicator) AwesomeOscillator(short, long int) *LiveIndicator {
	checkPeriod(short)
	checkPeriod(long)
	return x.SMA(short).Sub(x.SMA(long))
}

// AccelerationDeceleration 是从动量振荡器减去其短周期均线后的结果。
func (s *LiveSeries) AccelerationDeceleration(short, long int) *LiveIndicator {
	ao := s.MedianPrice().AwesomeOscillator(short, long)
	return ao.Sub(ao.SMA(short))
}

// CoppockCurve 先合并长短周期变化率，再做加权移动平均。
func (x *LiveIndicator) CoppockCurve(long, short, weight int) *LiveIndicator {
	return x.ROC(long).Add(x.ROC(short)).WMA(weight)
}

// PPO 返回短长指数均线之间的百分比差。
func (x *LiveIndicator) PPO(short, long int) *LiveIndicator {
	if short < 1 || long < 1 || short > long {
		panic("PPO 周期必须为正且短周期不能大于长周期")
	}
	shortEMA, longEMA := x.EMA(short), x.EMA(long)
	warm := x.unstable + long
	return x.series.indicator(warm, false, func(i int, _ num.Num) num.Num {
		return percentDifference(shortEMA.value(i), longEMA.value(i))
	})
}

// PVO 对成交量滚动总和使用与 PPO 相同的计算。
func (s *LiveSeries) PVO(volumePeriod, short, long int) *LiveIndicator {
	return s.VolumeTotal(volumePeriod).PPO(short, long)
}

// RAVI 返回短长简单均线之间的百分比差。
func (x *LiveIndicator) RAVI(short, long int) *LiveIndicator {
	checkPeriod(short)
	checkPeriod(long)
	a, b := x.SMA(short), x.SMA(long)
	return a.Sub(b).Div(b).Mul(x.MapConstant(hundred))
}

// LiveDirectionalMovement 汇总实时方向指标和趋势强度。
type LiveDirectionalMovement struct {
	PlusDM, MinusDM, PlusDI, MinusDI, DX, ADX *LiveIndicator
}

// Directional 按乔迁后的保留窗口持续更新方向移动链。
func (s *LiveSeries) Directional(diPeriod, adxPeriod int) LiveDirectionalMovement {
	checkPeriod(diPeriod)
	checkPeriod(adxPeriod)
	movement := func(positive bool) *LiveIndicator {
		return s.indicator(1, false, func(i int, _ num.Num) num.Num {
			bar := s.bars[i-s.removed]
			zero := bar.Close.FromFloat(0)
			if i <= s.removed {
				return zero
			}
			previous := s.bars[i-s.removed-1]
			up, down := bar.High.Sub(previous.High), previous.Low.Sub(bar.Low)
			if !positive {
				up, down = down, up
			}
			if down.Less(up) && zero.Less(up) {
				return up
			}
			return zero
		})
	}
	atr := s.ATR(diPeriod)
	direction := func(dm *LiveIndicator) *LiveIndicator {
		smoothed := dm.MMA(diPeriod)
		warm := max(atr.unstable, dm.unstable+smoothed.unstable)
		return s.indicator(warm, false, func(i int, _ num.Num) num.Num {
			value := atr.value(i)
			if value.IsZero() {
				return value
			}
			return smoothed.value(i).Div(value).Mul(value.FromFloat(100))
		})
	}
	plusDM, minusDM := movement(true), movement(false)
	plusDI, minusDI := direction(plusDM), direction(minusDM)
	dx := s.indicator(max(plusDI.unstable, minusDI.unstable), false, func(i int, _ num.Num) num.Num {
		a, b := plusDI.value(i), minusDI.value(i)
		sum := a.Add(b)
		if sum.IsZero() {
			return sum
		}
		return a.Sub(b).Abs().Div(sum).Mul(sum.FromFloat(100))
	})
	averageDX := dx.MMA(adxPeriod)
	adx := s.indicator(dx.unstable+adxPeriod, false, func(i int, _ num.Num) num.Num { return averageDX.value(i) })
	return LiveDirectionalMovement{plusDM, minusDM, plusDI, minusDI, dx, adx}
}

// Stochastic 计算通用实时随机指标，零区间沿用前值，无前值时返回零。
func (x *LiveIndicator) Stochastic(n int) *LiveIndicator {
	checkPeriod(n)
	hi, lo := x.Highest(n), x.Lowest(n)
	x.requireLookback(n - 1)
	warm := hi.unstable
	return x.series.indicator(warm, false, func(i int, previous num.Num) num.Num {
		if i < warm {
			return num.NaN()
		}
		value, high, low := x.value(i), hi.value(i), lo.value(i)
		if value.IsNaN() || high.IsNaN() || low.IsNaN() {
			return num.NaN()
		}
		span := high.Sub(low)
		if span.IsZero() {
			if finiteNumber(previous) {
				return previous
			}
			return value.FromFloat(0)
		}
		return value.Sub(low).Div(span).Mul(value.FromFloat(100))
	})
}

// StochasticRSI 在实时 RSI 上应用通用随机指标。
// 即使仍处于不稳定期也先推进 RSI 缓存。
func (x *LiveIndicator) StochasticRSI(n int) *LiveIndicator {
	rsi := x.RSI(n)
	stochastic := rsi.Stochastic(n)
	warm := rsi.unstable + n - 1
	return x.series.indicator(warm, false, func(i int, _ num.Num) num.Num {
		rsi.value(i)
		if i < warm {
			return num.NaN()
		}
		return stochastic.value(i)
	})
}

// KSTWith 按四组变化率及简单均线周期计算实时 KST。
func (x *LiveIndicator) KSTWith(periods [4]KSTPeriod) *LiveIndicator {
	var lines [4]*LiveIndicator
	warm := 0
	for i, period := range periods {
		lines[i] = x.ROC(period.ROC).SMA(period.SMA)
		warm = max(warm, lines[i].unstable)
	}
	return x.series.indicator(warm, false, func(i int, _ num.Num) num.Num {
		var sum num.Num
		for j, line := range lines {
			sum = sum.Add(line.value(i).Mul(num.Int(int64(j + 1))))
		}
		return sum
	})
}

// UlcerIndex 计算最近窗口内相对滚动峰值的回撤平方均值。
func (x *LiveIndicator) UlcerIndex(n int) *LiveIndicator {
	checkPeriod(n)
	x.requireLookback(n - 1)
	return x.series.indicator(x.unstable+n-1, false, func(i int, _ num.Num) num.Num {
		start := max(0, i-n+1)
		peak := x.value(start)
		sum := peak.FromFloat(0)
		for j := start; j <= i; j++ {
			value := x.value(j)
			peak = larger(peak, value)
			deviation := percentDifference(value, peak)
			sum = sum.Add(deviation.PowInt(2))
		}
		return sum.Div(num.Int(int64(i - start + 1))).Sqrt()
	})
}

// UltimateOscillator 汇总三个周期的买入压力占比。
func (s *LiveSeries) UltimateOscillator(short, middle, long int) *LiveIndicator {
	if short <= 0 || middle <= short || long <= middle {
		panic("买入压力周期必须为递增正整数")
	}
	closePrice := s.Close()
	pressure := s.indicator(1, false, func(i int, _ num.Num) num.Num {
		if i <= s.removed {
			return num.NaN()
		}
		bar := s.bars[i-s.removed]
		return bar.Close.Sub(bar.Low.Min(closePrice.value(i - 1)))
	})
	trueRange := s.TrueRange()
	ratio := func(n int) *LiveIndicator {
		return pressure.RunningTotal(n).Div(trueRange.RunningTotal(n))
	}
	a, b, c := ratio(short), ratio(middle), ratio(long)
	base := s.Close()
	result := a.Mul(base.MapConstant(num.Int(4))).Add(b.Mul(base.MapConstant(num.Int(2)))).Add(c).Div(base.MapConstant(num.Int(7))).Mul(base.MapConstant(hundred))
	return liveMaskedBefore(result, long)
}

// LiveVortex 保存实时涡旋指标的正负线与差值。
type LiveVortex struct{ Positive, Negative, Difference *LiveIndicator }

// Vortex 在保留窗口上滚动累计方向移动与真实波幅。
func (s *LiveSeries) Vortex(n int) LiveVortex {
	if n <= 1 {
		panic("Vortex 回溯周期必须大于一")
	}
	high, low := s.High(), s.Low()
	movement := func(positive bool) *LiveIndicator {
		return s.indicator(1, false, func(i int, _ num.Num) num.Num {
			if i <= s.removed {
				return num.NaN()
			}
			currentHigh, currentLow := high.value(i), low.value(i)
			previousHigh, previousLow := high.value(i-1), low.value(i-1)
			if !positive {
				currentHigh, currentLow = currentLow, currentHigh
				previousHigh, previousLow = previousLow, previousHigh
			}
			return currentHigh.Sub(previousLow).Abs()
		})
	}
	tr := s.TrueRange().RunningTotal(n)
	line := func(move *LiveIndicator) *LiveIndicator {
		totalMovement := move.RunningTotal(n)
		return s.indicator(n, false, func(i int, _ num.Num) num.Num {
			totalTR, movementSum := tr.value(i), totalMovement.value(i)
			if !finiteNumber(totalTR) || totalTR.IsZero() || !finiteNumber(movementSum) {
				return num.NaN()
			}
			return movementSum.Div(totalTR)
		})
	}
	positive, negative := line(movement(true)), line(movement(false))
	return LiveVortex{positive, negative, positive.Sub(negative)}
}
