//go:build goexperiment.simd

package ta

import (
	"math"
	"simd"
)

// changePointAdvanceRows 在 GOEXPERIMENT=simd 构建下：
// 逐分量的标量密度计算（使用缓存的形状量）保持不变，参数更新与权重写入向量化。
func changePointAdvanceRows(p *changePointPosterior, previous changePointFrame, observation float64,
	logWeights, means, precisions, shapes, scales []float64) {
	n := previous.size()
	resultSize := len(logWeights)
	logPredictives := make([]float64, n)
	for runLength := 0; runLength < n; runLength++ {
		logs := p.shapeLogs[runLength]
		logPredictives[runLength] = changePointStudentTLogDensityCached(observation, previous.means[runLength], previous.precisions[runLength], previous.scales[runLength], logs)
	}
	logWeights[0] = changePointLogWeightZero(previous, logPredictives, p.logHazard)
	limit := min(n, resultSize-1)
	if limit <= 0 {
		return
	}
	lanes := monteCarloKernelSIMDLaneCount()
	b := simd.BroadcastFloat64s
	one := b(1)
	zero := b(0)
	half := b(0.5)
	sqrtTwo := b(math.Sqrt(2))
	obs := b(observation)
	logSurvival := b(p.logSurvival)
	maxFloat := b(math.MaxFloat64)
	i := 0
	for ; i+lanes <= limit; i += lanes {
		logPredictive := simd.LoadFloat64s(logPredictives[i:])
		valid := logPredictive.Abs().LessEqual(maxFloat)
		mean := simd.LoadFloat64s(previous.means[i:])
		precision := simd.LoadFloat64s(previous.precisions[i:])
		shape := simd.LoadFloat64s(previous.shapes[i:])
		scale := simd.LoadFloat64s(previous.scales[i:])
		logProbability := simd.LoadFloat64s(previous.logProbabilities[i:])
		previousWeight := logProbability.Add(logPredictive)
		grownWeights := previousWeight.Add(logSurvival).IfElse(valid, b(math.Inf(-1)))
		grownWeights.Store(logWeights[1+i:])

		updatedPrecision := precision.Add(one)
		meanWeight := precision.Div(updatedPrecision)
		observationWeight := one.Div(updatedPrecision)
		newMean := meanWeight.Mul(mean).Add(observationWeight.Mul(obs))
		newShape := shape.Add(half)
		magnitude := obs.Abs().Max(mean.Abs())
		magnitudeZero := magnitude.Equal(zero)
		scaledDifference := obs.Div(magnitude).Sub(mean.Div(magnitude))
		rootWeight := precision.Div(updatedPrecision).Sqrt().Div(sqrtTwo)
		rootIncrement := magnitude.Mul(rootWeight).Mul(scaledDifference.Abs())
		scaledSquared := rootIncrement.Mul(rootIncrement)
		scaledSquared = zero.IfElse(magnitudeZero, scaledSquared)
		newScale := scale.Add(scaledSquared)

		newMean.IfElse(valid, zero).Store(means[1+i:])
		updatedPrecision.IfElse(valid, zero).Store(precisions[1+i:])
		newShape.IfElse(valid, zero).Store(shapes[1+i:])
		newScale.IfElse(valid, zero).Store(scales[1+i:])
	}
	for ; i < limit; i++ {
		logPredictive := logPredictives[i]
		grown := i + 1
		if !finite64(logPredictive) {
			continue
		}
		logWeights[grown] = previous.logProbabilities[i] + logPredictive + p.logSurvival
		changePointUpdateComponent(observation, previous.means[i], previous.precisions[i], previous.shapes[i], previous.scales[i], grown, means, precisions, shapes, scales)
	}
}
