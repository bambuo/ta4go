//go:build goexperiment.simd

package ta

import "simd"

// drawdownLanes 返回回撤路径模拟的向量 lane 数。
func drawdownLanes() int { return monteCarloKernelSIMDLaneCount() }

// drawdownSimulateGroup 在可用填充布局时以 Float64s 锁步模拟一组迭代。
func drawdownSimulateGroup(blocks [][]float64, padded []float64, stride int, usePadded bool,
	seed int64, blockCount, globalStart, chunkLocalStart, valid int, callbackIndices []uint32, out []float64) {
	lanes := drawdownLanes()
	if !usePadded || valid < lanes || lanes < 2 {
		for lane := 0; lane < valid; lane++ {
			out[lane] = drawdownSimulateScalar(blocks, padded, stride, usePadded, seed, blockCount,
				globalStart, chunkLocalStart, lane, callbackIndices)
		}
		return
	}
	b := simd.BroadcastFloat64s
	equity := b(1)
	peak := b(1)
	drops := b(0)
	nBlocks := len(blocks)
	var states [16]splitRandom
	var indexBuf [16]uint32
	var factorBuf [16]float64
	for lane := 0; lane < lanes; lane++ {
		if lane >= valid {
			continue
		}
		if callbackIndices == nil {
			states[lane] = splitRandom(drawdownIterationSeed(seed, globalStart+lane))
		}
	}
	for lane := valid; lane < lanes; lane++ {
		if callbackIndices == nil {
			states[lane] = states[valid-1]
		}
	}
	for step := 0; step < blockCount; step++ {
		for lane := 0; lane < lanes; lane++ {
			if callbackIndices != nil {
				effective := min(lane, valid-1)
				indexBuf[lane] = callbackIndices[(chunkLocalStart+effective)*blockCount+step]
			} else {
				indexBuf[lane] = uint32(states[lane].index(nBlocks))
			}
		}
		for j := 0; j < stride; j++ {
			for lane := 0; lane < lanes; lane++ {
				factorBuf[lane] = padded[int(indexBuf[lane])*stride+j]
			}
			factor := simd.LoadFloat64s(factorBuf[:lanes])
			equity = equity.Mul(factor)
			peak = peak.Max(equity)
			drawdown := peak.Sub(equity).Div(peak)
			drops = drops.Max(drawdown)
		}
	}
	drops.Store(factorBuf[:lanes])
	for lane := 0; lane < valid; lane++ {
		out[lane] = factorBuf[lane]
	}
}
