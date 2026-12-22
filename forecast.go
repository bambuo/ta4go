package ta

import "github.com/biuware/ta4go/num"

// KinematicState 表示单根 K 线更新后的状态。观测无效时仅保留索引和历史有效观测数。
type KinematicState struct {
	Index, Observations                                                int
	Stable                                                             bool
	Position, Velocity, PositionVariance, Covariance, VelocityVariance num.Num
	ProcessNoise, MeasurementNoise                                     num.Num
}

type KinematicFilter struct {
	States   Values[KinematicState]
	Position Indicator
}

func (x Indicator) KinematicKalman() KinematicFilter {
	var v num.Num
	if x.series.Len() > 0 {
		v = x.Value(0)
	}
	return x.KinematicKalmanWith(x.series.Constant(v.FromFloat(.0001)), x.series.Constant(v.FromFloat(.001)))
}

func (x Indicator) KinematicKalmanWith(process, measurement Indicator) KinematicFilter {
	warm := noiseWarmup(x, process, measurement)
	var state KinematicState
	states := x.series.MapValues(warm, func(i int, _ Bar) KinematicState {
		v, q, r := x.Value(i), process.Value(i), measurement.Value(i)
		if validObservation(v, q, r) {
			state = state.update(i, v, q, r)
			if state.Stable {
				return state
			}
		}
		nan := num.NaN()
		return KinematicState{i, state.Observations, false, nan, nan, nan, nan, nan, nan, nan}
	})
	position := x.series.Map(warm, func(i int, _ Bar) num.Num { return states.Value(i).Position })
	return KinematicFilter{states, position}
}

func (p KinematicState) update(i int, v, q, r num.Num) KinematicState {
	next := KinematicState{Index: i, Observations: p.Observations + 1, ProcessNoise: q, MeasurementNoise: r}
	one, two := num.Int(1), num.Int(2)
	if !p.Stable {
		prior := one.Add(q)
		gain := prior.Div(prior.Add(r))
		next.Observations = 1
		next.Position, next.Velocity = v, v.FromFloat(0)
		next.PositionVariance = one.Sub(gain).Mul(prior)
		next.Covariance, next.VelocityVariance = v.FromFloat(0), prior
	} else {
		predicted := p.Position.Add(p.Velocity)
		pp := p.PositionVariance.Add(p.Covariance.Mul(two)).Add(p.VelocityVariance).Add(q)
		pv := p.Covariance.Add(p.VelocityVariance)
		vv := p.VelocityVariance.Add(q)
		innovation := v.Sub(predicted)
		variance := pp.Add(r)
		kp, kv := pp.Div(variance), pv.Div(variance)
		next.Position = predicted.Add(kp.Mul(innovation))
		next.Velocity = p.Velocity.Add(kv.Mul(innovation))
		next.PositionVariance = correctedVariance(pp, kp, r)
		next.Covariance = one.Sub(kp).Mul(pv.Sub(kv.Mul(pp))).Add(kp.Mul(kv).Mul(r))
		next.VelocityVariance = kv.Mul(kv).Mul(pp).Sub(kv.Mul(pv).Mul(two)).Add(vv).Add(kv.Mul(kv).Mul(r))
	}
	next.Stable = !next.Position.IsNaN() && !next.Velocity.IsNaN() && num.ValidCovariance(next.PositionVariance, next.VelocityVariance, next.Covariance)
	return next
}

// Forecast 以决策索引标记预测的产生时间，预测期按 K 线根数计。
type Forecast struct {
	DecisionIndex, Horizon, SampleCount int
	Stable                              bool
	Mean, Median, StandardDeviation     num.Num
	quantiles                           map[float64]num.Num
	support                             ForecastSupport
}

func (f Forecast) Quantile(probability float64) num.Num {
	if !(probability >= 0 && probability <= 1) {
		panic("分位概率必须在零和一之间")
	}
	if v, ok := f.quantiles[probability]; ok {
		return v
	}
	return num.NaN()
}

func unstableForecast(index, horizon int) Forecast {
	if err := forecastValidateMetadata(index, horizon); err != nil {
		panic(err)
	}
	return Forecast{
		DecisionIndex: index, Horizon: horizon, Mean: num.NaN(), Median: num.NaN(), StandardDeviation: num.NaN(),
		support: NewUnavailableForecastSupport(),
	}
}

// Support 返回预测分布的来源说明。
func (f Forecast) Support() ForecastSupport {
	if !f.Stable {
		return NewUnavailableForecastSupport()
	}
	if f.support.Kind() == ForecastSupportUnavailable {
		return ForecastSupport{kind: ForecastSupportAnalytic, assumption: "external"}
	}
	return f.support
}

// 默认采用五个标准正态分位点，保留逆累积分布计算中的尾数差异。
var normalQuantiles = [...]struct{ p, z float64 }{
	{.05, -1.644853626951473}, {.25, -.6744897501960816}, {.5, 0}, {.75, .6744897501960816}, {.95, 1.6448536269514724},
}

// Forecast 传播位置、速度和协方差，预测方差包含过程噪声与未来观测噪声。
func (k KinematicFilter) Forecast(horizon int) Values[Forecast] {
	checkPeriod(horizon)
	return k.States.series.MapValues(k.States.unstable, func(i int, _ Bar) Forecast {
		p := k.States.Value(i)
		if !p.Stable || p.Index != i {
			return unstableForecast(i, horizon)
		}
		h := p.Position.FromFloat(float64(horizon))
		twoH := h.Mul(num.Int(2))
		mean := p.Position.Add(p.Velocity.Mul(h))
		propagated := p.PositionVariance.Add(p.Covariance.Mul(twoH)).Add(p.VelocityVariance.Mul(h.Mul(h)))
		squares := h.Sub(num.Int(1)).Mul(h).Mul(twoH.Sub(num.Int(1))).Div(num.Int(6))
		sd := propagated.Add(p.ProcessNoise.Mul(h.Add(squares))).Add(p.MeasurementNoise).Sqrt()
		if mean.IsNaN() || sd.IsNaN() {
			return unstableForecast(i, horizon)
		}
		quantiles := make(map[float64]num.Num, len(normalQuantiles))
		for _, entry := range normalQuantiles {
			v := mean.Add(sd.Mul(mean.FromFloat(entry.z)))
			if !v.IsNaN() {
				quantiles[entry.p] = v
			}
		}
		support, _ := NewAnalyticForecastSupport("linear-gaussian-kalman-observation")
		return forecastStableOrPanic(i, horizon, mean, support, mean, mean, sd, quantiles)
	})
}
