//go:build goexperiment.simd

package ta

import (
	"math"
	"math/rand"
	"testing"
)

func checkFloatClose(t *testing.T, name string, got, want, tolerance float64) {
	t.Helper()
	if math.IsNaN(got) && math.IsNaN(want) {
		return
	}
	if math.Abs(got-want) > tolerance*math.Max(1, math.Abs(want)) {
		t.Fatalf("%s 不一致：got=%.17g want=%.17g", name, got, want)
	}
}

func TestLPPLSSIMDHelpersMatchScalar(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	lanes := lpplsSimdLanes()
	n := 37
	times := make([]float64, n)
	for i := range times {
		times[i] = float64(i) / float64(n-1)
	}
	tc := 1.03
	logDistances := make([]float64, n)
	lpplsFillLogDistances(times, tc, logDistances)
	for i, item := range times {
		want := math.Log(math.Max(math.Abs(tc-item), 1e-9))
		checkFloatClose(t, "lpplsFillLogDistances", logDistances[i], want, 1e-15)
	}
	m := 0.63
	powers := make([]float64, n)
	lpplsFillPowers(logDistances, m, powers)
	for i := range logDistances {
		want := math.Exp(m * logDistances[i])
		checkFloatClose(t, "lpplsFillPowers", powers[i], want, 1e-15)
	}
	omegas := make([]float64, lanes)
	for lane := range lanes {
		omegas[lane] = 6 + float64(lane)*3.5
	}
	cosGroup := make([]float64, n*lanes)
	sinGroup := make([]float64, n*lanes)
	lpplsFillGroupSinCos(logDistances, omegas, cosGroup, sinGroup)
	for i := range logDistances {
		for lane := range lanes {
			phase := omegas[lane] * logDistances[i]
			checkFloatClose(t, "lpplsFillGroupSinCos cos", cosGroup[i*lanes+lane], math.Cos(phase), 1e-15)
			checkFloatClose(t, "lpplsFillGroupSinCos sin", sinGroup[i*lanes+lane], math.Sin(phase), 1e-15)
		}
	}

	y := make([]float64, n)
	sumSquares := 0.0
	for i := range y {
		y[i] = 1.2 + rng.NormFloat64()*0.1
		sumSquares += y[i] * y[i]
	}
	solutions := make([]lpplsCandidateSolution, lanes)
	lpplsSolveCandidates(y, powers, cosGroup, sinGroup, lanes, sumSquares, solutions)
	for lane := range lanes {
		cos := make([]float64, n)
		sin := make([]float64, n)
		for i := range n {
			cos[i] = cosGroup[i*lanes+lane]
			sin[i] = sinGroup[i*lanes+lane]
		}
		normal := lpplsAccumulate(y, powers, cos, sin)
		beta, ok := solveLPPLSNormal(normal)
		if !ok {
			t.Fatal("标量正规方程求解失败")
		}
		wantRSS := sumSquares - (beta[0]*normal[10] + beta[1]*normal[11] + beta[2]*normal[12] + beta[3]*normal[13])
		if !solutions[lane].ok {
			t.Fatalf("lane %d 的 SIMD 候选应有效", lane)
		}
		checkFloatClose(t, "候选 RSS", solutions[lane].rss, wantRSS, 1e-12)
		for p := range 4 {
			checkFloatClose(t, "候选 beta", solutions[lane].beta[p], beta[p], 1e-12)
		}
	}
}

func TestLPPLFillBasisAndPredictionMatchScalar(t *testing.T) {
	window := 31
	tc := float64(window) + 3.5
	m, omega := 0.5, 9.0
	basis := make([]float64, window*4)
	lpplFillBasis(window, tc, m, omega, basis)
	for i := 0; i < window; i++ {
		dt := tc - float64(i)
		power := math.Pow(dt, m)
		logDt := math.Log(dt)
		want := []float64{1, power, power * math.Cos(omega*logDt), power * math.Sin(omega*logDt)}
		for j := range 4 {
			checkFloatClose(t, "lpplFillBasis", basis[i*4+j], want[j], 1e-14)
		}
	}
	predicted := make([]float64, window)
	a, b, c1, c2 := 1.2, -0.4, 0.07, -0.03
	lpplFillPrediction(window, tc, m, omega, a, b, c1, c2, predicted)
	for i := 0; i < window; i++ {
		dt := tc - float64(i)
		power := math.Pow(dt, m)
		logDt := math.Log(dt)
		want := a + b*power + c1*power*math.Cos(omega*logDt) + c2*power*math.Sin(omega*logDt)
		checkFloatClose(t, "lpplFillPrediction", predicted[i], want, 1e-14)
	}
}

func TestChangePointCachedDensityMatchesOriginal(t *testing.T) {
	p := newChangePointPosterior(100, 64, 0.001, 1e-4, 2, 1e-4)
	rng := rand.New(rand.NewSource(11))
	for r, logs := range p.shapeLogs {
		for trial := 0; trial < 8; trial++ {
			observation := rng.NormFloat64() * 0.01
			mean := rng.NormFloat64() * 0.005
			precision := 1e-4 + rng.Float64()*5
			scale := 1e-4 + rng.Float64()*0.01
			if trial == 0 {
				observation, mean = 1e140, -1e140
				precision, scale = 1e-20, 1e308
			}
			if trial == 1 {
				mean = observation
			}
			got := changePointStudentTLogDensityCached(observation, mean, precision, scale, logs)
			want := changePointStudentTLogDensity(observation, mean, precision, logs.shape, scale)
			if math.IsNaN(want) != math.IsNaN(got) || (!math.IsNaN(want) && math.Float64bits(want) != math.Float64bits(got)) {
				t.Fatalf("形状 %d 的第 %d 组密度不一致：got=%x want=%x", r, trial, math.Float64bits(got), math.Float64bits(want))
			}
		}
	}
}

func TestChangePointAdvanceSIMDMatchesScalarUpdates(t *testing.T) {
	p := newChangePointPosterior(100, 64, 0.001, 1e-4, 2, 1e-4)
	frame := p.initial()
	for i := 0; i < 20; i++ {
		frame = p.advance(frame, 0.001+0.002*math.Sin(float64(i)))
	}
	if !frame.available() {
		t.Fatal("预热后的变点帧应可用")
	}
	observation := 0.002
	resultSize := frame.size() + 1
	if frame.size() > p.maximumRunLength {
		resultSize = frame.size()
	}
	previous := frame
	// 标量参考：逐分量使用原更新函数，logWeights[0] 使用逐项 logAdd。
	expectedLogWeights := make([]float64, resultSize)
	expectedMeans := make([]float64, resultSize)
	expectedPrecisions := make([]float64, resultSize)
	expectedShapes := make([]float64, resultSize)
	expectedScales := make([]float64, resultSize)
	for i := range expectedLogWeights {
		expectedLogWeights[i] = math.Inf(-1)
	}
	expectedMeans[0], expectedPrecisions[0], expectedShapes[0], expectedScales[0] = p.priorMean, p.priorMeanPrecision, p.priorShape, p.priorScale
	for runLength := 0; runLength < previous.size(); runLength++ {
		logs := p.shapeLogs[runLength]
		logPredictive := changePointStudentTLogDensityCached(observation, previous.means[runLength], previous.precisions[runLength], previous.scales[runLength], logs)
		if !finite64(logPredictive) {
			continue
		}
		previousWeight := previous.logProbabilities[runLength] + logPredictive
		expectedLogWeights[0] = changePointLogAdd(expectedLogWeights[0], previousWeight+p.logHazard)
		grown := runLength + 1
		if grown < resultSize {
			expectedLogWeights[grown] = previousWeight + p.logSurvival
			changePointUpdateComponent(observation, previous.means[runLength], previous.precisions[runLength], previous.shapes[runLength], previous.scales[runLength], grown, expectedMeans, expectedPrecisions, expectedShapes, expectedScales)
		}
	}
	actual := p.advance(previous, observation)
	if !actual.available() {
		t.Fatal("SIMD 推进后的变点帧应可用")
	}
	evidence := changePointLogSum(expectedLogWeights)
	if !finite64(evidence) {
		t.Fatal("标量参考证据应有限")
	}
	for i := 0; i < resultSize; i++ {
		expectedLogWeights[i] -= evidence
	}
	for i := 1; i < resultSize; i++ {
		if math.Float64bits(actual.means[i]) != math.Float64bits(expectedMeans[i]) ||
			math.Float64bits(actual.precisions[i]) != math.Float64bits(expectedPrecisions[i]) ||
			math.Float64bits(actual.shapes[i]) != math.Float64bits(expectedShapes[i]) ||
			math.Float64bits(actual.scales[i]) != math.Float64bits(expectedScales[i]) {
			t.Fatalf("第 %d 个分量的 SIMD 更新与标量不一致", i)
		}
	}
	for i := 0; i < resultSize; i++ {
		if math.IsNaN(actual.logProbabilities[i]) || math.IsNaN(expectedLogWeights[i]) {
			t.Fatal("归一化后的对数概率不应为 NaN")
		}
		checkFloatClose(t, "changePoint 归一化对数概率", actual.logProbabilities[i], expectedLogWeights[i], 1e-11)
	}
}

func TestDrawdownSIMDGroupMatchesScalar(t *testing.T) {
	rng := rand.New(rand.NewSource(13))
	blocks := make([][]float64, 7)
	maxLength := 0
	for i := range blocks {
		length := 1 + rng.Intn(4)
		if length > maxLength {
			maxLength = length
		}
		block := make([]float64, length)
		for j := range block {
			block[j] = 0.95 + rng.Float64()*0.1
		}
		blocks[i] = block
	}
	stride := maxLength
	padded := make([]float64, len(blocks)*stride)
	for i, block := range blocks {
		copy(padded[i*stride:], block)
		for j := len(block); j < stride; j++ {
			padded[i*stride+j] = 1
		}
	}
	lanes := drawdownLanes()
	blockCount := 5
	seed := int64(29)
	globalStart := 3
	out := make([]float64, lanes)
	drawdownSimulateGroup(blocks, padded, stride, true, seed, blockCount, globalStart, 0, lanes, nil, out)
	for lane := range lanes {
		want := drawdownSimulateScalar(blocks, padded, stride, true, seed, blockCount, globalStart, 0, lane, nil)
		if math.Float64bits(out[lane]) != math.Float64bits(want) {
			t.Fatalf("默认随机流 lane %d 不一致：got=%x want=%x", lane, math.Float64bits(out[lane]), math.Float64bits(want))
		}
	}
	callbackIndices := make([]uint32, lanes*blockCount)
	for i := range callbackIndices {
		callbackIndices[i] = uint32(rng.Intn(len(blocks)))
	}
	drawdownSimulateGroup(blocks, padded, stride, true, seed, blockCount, globalStart, 0, lanes, callbackIndices, out)
	for lane := range lanes {
		want := drawdownSimulateScalar(blocks, padded, stride, true, seed, blockCount, globalStart, 0, lane, callbackIndices)
		if math.Float64bits(out[lane]) != math.Float64bits(want) {
			t.Fatalf("回调索引 lane %d 不一致：got=%x want=%x", lane, math.Float64bits(out[lane]), math.Float64bits(want))
		}
	}
}
