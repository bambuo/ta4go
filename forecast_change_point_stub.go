//go:build !goexperiment.simd

package ta

// changePointAdvanceRows 在默认构建下逐分量执行密度计算与参数更新。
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
	for runLength := 0; runLength < limit; runLength++ {
		logPredictive := logPredictives[runLength]
		if !finite64(logPredictive) {
			continue
		}
		grown := runLength + 1
		logWeights[grown] = previous.logProbabilities[runLength] + logPredictive + p.logSurvival
		changePointUpdateComponent(observation, previous.means[runLength], previous.precisions[runLength], previous.shapes[runLength], previous.scales[runLength], grown, means, precisions, shapes, scales)
	}
}
