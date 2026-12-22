//go:build !goexperiment.simd

package ta

// drawdownLanes 在默认构建下退化为单 lane 标量执行。
func drawdownLanes() int { return 1 }

// drawdownSimulateGroup 在默认构建下逐个迭代调用标量实现。
func drawdownSimulateGroup(blocks [][]float64, padded []float64, stride int, usePadded bool,
	seed int64, blockCount, globalStart, chunkLocalStart, valid int, callbackIndices []uint32, out []float64) {
	for lane := 0; lane < valid; lane++ {
		out[lane] = drawdownSimulateScalar(blocks, padded, stride, usePadded, seed, blockCount,
			globalStart, chunkLocalStart, lane, callbackIndices)
	}
}
