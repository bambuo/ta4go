package ta

import (
	"math"
	"runtime"
	"sync"

	"github.com/biuware/ta4go/num"
)

// DrawdownSimulation 对平仓收益区块进行有放回抽样。Blocks 为零时使用实际平仓数量。
// 自定义 NextIndex 接受排他上界，未设置时按内置的确定性伪随机序列抽样。
type DrawdownSimulation struct {
	Iterations, Blocks int
	Seed               int64
	Equity             EquitySettings
	NextIndex          func(int) int
}

func DefaultDrawdownSimulation() DrawdownSimulation {
	return DrawdownSimulation{Iterations: 10000, Seed: 42}
}

type splitRandom uint64

func (r *splitRandom) index(bound int) int {
	n := uint32(bound)
	for {
		*r += 0x9e3779b97f4a7c15
		x := uint64(*r)
		x = (x ^ (x >> 33)) * 0x62a9d9ed799705f5
		x = (x ^ (x >> 28)) * 0xcb24d0a5c88c35b3
		v := uint32(x >> 32)
		if n&(n-1) == 0 {
			return int(v & (n - 1))
		}
		// 拒绝尾部不完整的一组，避免取模产生偏差。
		u := v >> 1
		if int32(u+n-1-u%n) >= 0 {
			return int(u % n)
		}
	}
}

// drawdownIterationSeed 按种子与迭代序号派生独立的随机流初态，使各次模拟可并行且可复现。
func drawdownIterationSeed(seed int64, iteration int) uint64 {
	return uint64(MonteCarloKernelMix64(seed ^ int64(uint64(iteration+1)*0x9E3779B97F4A7C15)))
}

func drawdownStep(equity, peak, best, factor float64) (float64, float64, float64) {
	equity = elliottStrictMul(equity, factor)
	if peak < equity {
		return equity, equity, best
	}
	if d := (peak - equity) / peak; best < d {
		best = d
	}
	return equity, peak, best
}

// drawdownSimulateScalar 是单条路径的标量 float64 实现。
func drawdownSimulateScalar(blocks [][]float64, padded []float64, stride int, usePadded bool,
	seed int64, blockCount, globalStart, chunkLocalStart, lane int, callbackIndices []uint32) float64 {
	equity, peak, best := 1.0, 1.0, 0.0
	var rng splitRandom
	if callbackIndices == nil {
		rng = splitRandom(drawdownIterationSeed(seed, globalStart+lane))
	}
	for step := 0; step < blockCount; step++ {
		var index int
		if callbackIndices != nil {
			index = int(callbackIndices[(chunkLocalStart+lane)*blockCount+step])
		} else {
			index = rng.index(len(blocks))
		}
		if usePadded {
			base := index * stride
			for j := 0; j < stride; j++ {
				equity, peak, best = drawdownStep(equity, peak, best, padded[base+j])
			}
		} else {
			for _, factor := range blocks[index] {
				equity, peak, best = drawdownStep(equity, peak, best, factor)
			}
		}
	}
	return best
}

// drawdownSimulateDrops 并行执行全部迭代，并在 lane 足够时按块向量化路径更新。
func drawdownSimulateDrops(blocks [][]float64, iterations, blockCount int, seed int64, nextIndex func(int) int) []float64 {
	blockTotal := len(blocks)
	maxLength, totalFactors := 0, 0
	for _, block := range blocks {
		if len(block) > maxLength {
			maxLength = len(block)
		}
		totalFactors += len(block)
	}
	stride := maxLength
	padded := make([]float64, blockTotal*stride)
	for blockIndex, block := range blocks {
		base := blockIndex * stride
		copy(padded[base:], block)
		for j := len(block); j < stride; j++ {
			// 填充因子 1 不改变 equity/peak，也不会放大最大回撤。
			padded[base+j] = 1
		}
	}
	averageLength := 0.0
	if blockTotal > 0 {
		averageLength = float64(totalFactors) / float64(blockTotal)
	}
	// 区块长度差异过大时，锁步填充空转成本高于并行标量，回退标量路径。
	usePadded := averageLength > 0 && float64(stride) <= 4*averageLength+4

	lanes := drawdownLanes()
	drops := make([]float64, iterations)
	if iterations == 0 {
		return drops
	}
	const chunkIndexBudget = 1 << 20
	chunkIterations := iterations
	if nextIndex != nil && int64(blockCount)*int64(iterations) > chunkIndexBudget {
		per := int(chunkIndexBudget / int64(blockCount))
		if per < 1 {
			per = 1
		}
		if per < chunkIterations {
			chunkIterations = per
		}
	}
	workers := runtime.GOMAXPROCS(0)
	for chunkStart := 0; chunkStart < iterations; chunkStart += chunkIterations {
		chunkEnd := min(chunkStart+chunkIterations, iterations)
		chunkCount := chunkEnd - chunkStart
		var callbackIndices []uint32
		if nextIndex != nil {
			callbackIndices = make([]uint32, chunkCount*blockCount)
			for local := 0; local < chunkCount; local++ {
				base := local * blockCount
				for step := 0; step < blockCount; step++ {
					index := nextIndex(blockTotal)
					if index < 0 || index >= blockTotal {
						panic("回撤模拟的区块索引越界")
					}
					callbackIndices[base+step] = uint32(index)
				}
			}
		}
		groups := (chunkCount + lanes - 1) / lanes
		workerCount := min(workers, groups)
		runGroups := func(worker int) {
			for group := worker; group < groups; group += workerCount {
				chunkLocalStart := group * lanes
				valid := min(lanes, chunkCount-chunkLocalStart)
				globalStart := chunkStart + chunkLocalStart
				drawdownSimulateGroup(blocks, padded, stride, usePadded, seed, blockCount,
					globalStart, chunkLocalStart, valid, callbackIndices, drops[globalStart:globalStart+valid])
			}
		}
		if workerCount == 1 {
			runGroups(0)
			continue
		}
		var wait sync.WaitGroup
		for worker := 0; worker < workerCount; worker++ {
			wait.Add(1)
			go func(worker int) {
				defer wait.Done()
				runGroups(worker)
			}(worker)
		}
		wait.Wait()
	}
	return drops
}

// MonteCarloDrawdown 返回各条模拟路径的最大相对回撤统计。少于三个区块时返回实际回撤。
func (s *Series) MonteCarloDrawdown(r Record, cfg DrawdownSimulation) DistributionStats {
	if cfg.Iterations < 0 || cfg.Blocks < 0 || len(r.Closed) > math.MaxInt32 {
		panic("回撤模拟次数或区块数量无效")
	}
	curve := s.Equity(r, cfg.Equity)
	one := num.Int(1)
	blocks := make([][]float64, 0, len(r.Closed))
	for _, p := range r.Closed {
		first, last := max(p.Entry.Index, curve.First), min(p.Exit.Index, curve.Last)
		if last < first {
			continue
		}
		previous := one
		if first > curve.First {
			previous = curve.CashFlow.Value(first - 1)
		}
		block := make([]float64, 0, last-first+1)
		for i := first; i <= last; i++ {
			current := curve.CashFlow.Value(i)
			// 保持与标量合约一致的区块因子计算，再转为 float64 供模拟热循环使用。
			block = append(block, one.Add(current.Div(previous).Sub(one)).Float64())
			previous = current
		}
		blocks = append(blocks, block)
	}
	if len(blocks) < 3 {
		return summarizeValues([]num.Num{curve.MaximumDrawdown().Amount})
	}
	if cfg.Blocks == 0 {
		cfg.Blocks = len(blocks)
	}
	if cfg.Iterations == 0 {
		return summarizeValues([]num.Num{})
	}
	drops := drawdownSimulateDrops(blocks, cfg.Iterations, cfg.Blocks, cfg.Seed, cfg.NextIndex)
	values := make([]num.Num, len(drops))
	for i, drop := range drops {
		values[i] = num.Double(drop)
	}
	return summarizeValues(values)
}
