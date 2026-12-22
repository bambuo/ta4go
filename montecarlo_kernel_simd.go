//go:build goexperiment.simd

package ta

import (
	"errors"
	"fmt"
	"math"
	"simd"
	"time"
)

// 本文件在 GOEXPERIMENT=simd 构建下提供可移植的 SIMD 蒙特卡洛内核。
// 向量化只覆盖跨路径的浮点通道：SplitMix64 的 64 位整数乘法与拒绝采样门槛
// 由可移植 simd 包无法表达，因此随机数流逐 lane 以标量推进，再装入向量。
// 所有浮点预算都与标量内核保持相同的运算顺序与舍入边界，逐位一致。

const monteCarloKernelSIMDProviderID = "montecarlo-simd"

// monteCarloKernelSIMDConfig 是 SIMD 内核执行单个决策行所需的不可变参数。
type monteCarloKernelSIMDConfig struct {
	seed            int64
	horizon         int
	iterations      int
	lookback        int
	shockModel      int
	volatilityMode  int
	decay           float64
	smoothingFactor float64
}

// monteCarloKernelSIMDIntToFloat 将小整数向量转换为双精度向量。
// 使用 1.5*2^52 魔数常量：可移植 simd 包不提供 Int64s 到 Float64s 的转换。
func monteCarloKernelSIMDIntToFloat(value simd.Int64s) simd.Float64s {
	bits := value.ToBits().Add(simd.BroadcastUint64s(0x4338000000000000))
	return bits.BitsToFloat64().Sub(simd.BroadcastFloat64s(0x1.8p52))
}

// monteCarloKernelSIMDLog 是 monteCarloStrictLog 的向量化版本。
// 输入域为 (0, 1]；与标量实现逐位一致，包含非规格化数缩放分支。
func monteCarloKernelSIMDLog(x simd.Float64s) simd.Float64s {
	const (
		ln2Hi = 0x1.62e42feep-1
		ln2Lo = 0x1.a39ef35793c76p-33
		lg1   = 0x1.5555555555593p-1
		lg2   = 0x1.999999997fa04p-2
		lg3   = 0x1.2492494229359p-2
		lg4   = 0x1.c71c51d8e78afp-3
		lg5   = 0x1.7466496cb03dep-3
		lg6   = 0x1.39a09d078c69fp-3
		lg7   = 0x1.2f112df3e5244p-3
	)
	b := simd.BroadcastFloat64s
	u := simd.BroadcastUint64s
	i := simd.BroadcastInt64s
	bits := x.ToBits()
	hx := bits.ShiftAllRight(32)
	lx := bits.And(u(0xffffffff))
	subnormal := hx.Less(u(0x00100000))
	hx = hx.And(u(0x7fffffff))
	xScaled := x.Mul(b(0x1p54).IfElse(subnormal, b(1)))
	hx = xScaled.ToBits().ShiftAllRight(32)
	k := hx.ShiftAllRight(20).BitsToInt64().Sub(i(1023)).Sub(i(54).IfElse(subnormal, i(0)))
	hx = hx.And(u(0x000fffff))
	idx := hx.Add(u(0x95f64)).And(u(0x100000))
	x = hx.Or(idx.Xor(u(0x3ff00000))).ShiftAllLeft(32).Or(lx).BitsToFloat64()
	k = k.Add(idx.ShiftAllRight(20).BitsToInt64())
	f := x.Sub(b(1.0))
	dk := monteCarloKernelSIMDIntToFloat(k)
	condA := hx.Add(u(2)).And(u(0x000fffff)).Less(u(3))
	kZero := k.Equal(i(0))
	fZero := f.Equal(b(0))
	inner := b(0.5).Sub(b(0.33333333333333333).Mul(f))
	rA := f.Mul(f).Mul(inner)
	resA0 := f.Sub(rA)
	resA1 := dk.Mul(b(ln2Hi)).Sub(rA.Sub(dk.Mul(b(ln2Lo))).Sub(f))
	resA := resA0.IfElse(kZero, resA1)
	resAZero1 := dk.Mul(b(ln2Hi)).Add(dk.Mul(b(ln2Lo)))
	resA = b(0).IfElse(kZero, resAZero1).IfElse(fZero, resA)
	s := f.Div(b(2).Add(f))
	z := s.Mul(s)
	w := z.Mul(z)
	t1 := w.Mul(b(lg2).Add(w.Mul(b(lg4).Add(w.Mul(b(lg6))))))
	t2 := z.Mul(b(lg1).Add(w.Mul(b(lg3).Add(w.Mul(b(lg5).Add(w.Mul(b(lg7))))))))
	r := t2.Add(t1)
	hxi := hx.BitsToInt64()
	ii := hxi.Sub(i(0x6147a))
	jj := i(0x6b851).Sub(hxi)
	condB := ii.Or(jj).Greater(i(0))
	hfsq := b(0.5).Mul(f.Mul(f))
	sHfsqR := s.Mul(hfsq.Add(r))
	resBa0 := f.Sub(hfsq.Sub(sHfsqR))
	resBa1 := dk.Mul(b(ln2Hi)).Sub(hfsq.Sub(sHfsqR.Add(dk.Mul(b(ln2Lo)))).Sub(f))
	resBa := resBa0.IfElse(kZero, resBa1)
	sFR := s.Mul(f.Sub(r))
	resBb0 := f.Sub(sFR)
	resBb1 := dk.Mul(b(ln2Hi)).Sub(sFR.Sub(dk.Mul(b(ln2Lo))).Sub(f))
	resBb := resBb0.IfElse(kZero, resBb1)
	resB := resBa.IfElse(condB, resBb)
	return resA.IfElse(condA, resB)
}

// monteCarloKernelSIMDFloorPositive 返回非负有限输入（小于 2^51）的向下取整。
func monteCarloKernelSIMDFloorPositive(y simd.Float64s) simd.Float64s {
	b := simd.BroadcastFloat64s
	magic := b(0x1.8p52)
	rounded := y.Add(magic).Sub(magic)
	return rounded.Sub(b(1)).IfElse(rounded.Greater(y), rounded)
}

// monteCarloKernelSIMDKernelCos 是 fdKernelCos 的向量化版本。
func monteCarloKernelSIMDKernelCos(x, y simd.Float64s) simd.Float64s {
	const (
		c1 = 0x1.555555555554cp-5
		c2 = -0x1.6c16c16c15177p-10
		c3 = 0x1.a01a019cb159p-16
		c4 = -0x1.27e4f809c52adp-22
		c5 = 0x1.1ee9ebdb4b1c4p-29
		c6 = -0x1.8fae9be8838d4p-37
	)
	b := simd.BroadcastFloat64s
	u := simd.BroadcastUint64s
	ix := x.ToBits().ShiftAllRight(32).And(u(0x7fffffff))
	tiny := ix.Less(u(0x3e400000))
	z := x.Mul(x)
	r := z.Mul(b(c1).Add(z.Mul(b(c2).Add(z.Mul(b(c3).Add(z.Mul(b(c4).Add(z.Mul(b(c5).Add(z.Mul(b(c6))))))))))))
	xy := x.Mul(y)
	small := b(1).Sub(b(0.5).Mul(z).Sub(z.Mul(r).Sub(xy)))
	qx := b(0.28125).IfElse(ix.Greater(u(0x3fe90000)), ix.Sub(u(0x00200000)).ShiftAllLeft(32).BitsToFloat64())
	hz := b(0.5).Mul(z).Sub(qx)
	a := b(1).Sub(qx)
	large := a.Sub(hz.Sub(z.Mul(r).Sub(xy)))
	res := small.IfElse(ix.Less(u(0x3fd33333)), large)
	return b(1).IfElse(tiny, res)
}

// monteCarloKernelSIMDKernelSin 是 fdKernelSin 在 iy=1 分支上的向量化版本。
func monteCarloKernelSIMDKernelSin(x, y simd.Float64s) simd.Float64s {
	const (
		s1 = -0x1.5555555555549p-3
		s2 = 0x1.111111110f8a6p-7
		s3 = -0x1.a01a019c161d5p-13
		s4 = 0x1.71de357b1fe7dp-19
		s5 = -0x1.ae5e68a2b9cebp-26
		s6 = 0x1.5d93a5acfd57cp-33
	)
	b := simd.BroadcastFloat64s
	u := simd.BroadcastUint64s
	ix := x.ToBits().ShiftAllRight(32).And(u(0x7fffffff))
	tiny := ix.Less(u(0x3e400000))
	z := x.Mul(x)
	v := z.Mul(x)
	r := b(s2).Add(z.Mul(b(s3).Add(z.Mul(b(s4).Add(z.Mul(b(s5).Add(z.Mul(b(s6)))))))))
	nested := b(0.5).Mul(y).Sub(v.Mul(r))
	inner := z.Mul(nested).Sub(y).Sub(v.Mul(b(s1)))
	res := x.Sub(inner)
	return x.IfElse(tiny, res)
}

// monteCarloKernelSIMDCos 是 monteCarloStrictCos 的向量化版本。
// 输入域为 [0, 2π)；此域外由调用方回退到标量内核。
func monteCarloKernelSIMDCos(x simd.Float64s) simd.Float64s {
	const (
		invpio2 = 0x1.45f306dc9c883p-1
		pio2_1  = 0x1.921fb544p0
		pio2_1t = 0x1.0b4611a626331p-34
		pio2_2  = 0x1.0b4611a6p-34
		pio2_2t = 0x1.3198a2e037073p-69
		pio2_3  = 0x1.3198a2ep-69
		pio2_3t = 0x1.b839a252049c1p-104
	)
	b := simd.BroadcastFloat64s
	u := simd.BroadcastUint64s
	i := simd.BroadcastInt64s
	ix := x.ToBits().ShiftAllRight(32).And(u(0x7fffffff))
	smallDirect := ix.LessEqual(u(0x3fe921fb))
	direct := monteCarloKernelSIMDKernelCos(x, b(0))

	// 归约分支 A：ix < 0x4002d97c，结果固定落在 n = 1。
	zA := x.Sub(b(pio2_1))
	y0a1 := zA.Sub(b(pio2_1t))
	y1a1 := zA.Sub(y0a1).Sub(b(pio2_1t))
	zA2 := zA.Sub(b(pio2_2))
	y0a2 := zA2.Sub(b(pio2_2t))
	y1a2 := zA2.Sub(y0a2).Sub(b(pio2_2t))
	exactHQ := ix.Equal(u(0x3ff921fb))
	y0a := y0a2.IfElse(exactHQ, y0a1)
	y1a := y1a2.IfElse(exactHQ, y1a1)

	// 归约分支 B：ix >= 0x4002d97c。
	t := x
	nF := monteCarloKernelSIMDFloorPositive(t.Mul(b(invpio2)).Add(b(0.5)))
	fn := nF
	r1 := t.Sub(fn.Mul(b(pio2_1)))
	w1 := fn.Mul(b(pio2_1t))
	y0b1 := r1.Sub(w1)

	// fdNpio2HW 在 n = 1..4 上的查表特例：ix 与 n*π/2 的高字完全一致时启用二次归约。
	n2 := nF.Equal(b(2))
	n3 := nF.Equal(b(3))
	n4 := nF.Equal(b(4))
	tip := u(0x3FF921FB)
	tip = u(0x400921FB).IfElse(n2, tip)
	tip = u(0x4012D97C).IfElse(n3, tip)
	tip = u(0x401921FB).IfElse(n4, tip)
	special := ix.Equal(tip)
	j := ix.ShiftAllRight(20).BitsToInt64()
	expY0 := y0b1.ToBits().ShiftAllRight(52).And(u(0x7ff)).BitsToInt64()
	cond2 := special.And(j.Sub(expY0).Greater(i(16)))

	t2 := r1
	w2 := fn.Mul(b(pio2_2))
	r2 := t2.Sub(w2)
	w2b := fn.Mul(b(pio2_2t)).Sub(t2.Sub(r2).Sub(w2))
	y0b2 := r2.Sub(w2b)

	expY02 := y0b2.ToBits().ShiftAllRight(52).And(u(0x7ff)).BitsToInt64()
	cond3 := cond2.And(j.Sub(expY02).Greater(i(49)))

	t3 := r2
	w3 := fn.Mul(b(pio2_3))
	r3 := t3.Sub(w3)
	w3b := fn.Mul(b(pio2_3t)).Sub(t3.Sub(r3).Sub(w3))
	y0b3 := r3.Sub(w3b)

	rB := r2.IfElse(cond2, r1)
	rB = r3.IfElse(cond3, rB)
	wB := w2b.IfElse(cond2, w1)
	wB = w3b.IfElse(cond3, wB)
	y0B := y0b2.IfElse(cond2, y0b1)
	y0B = y0b3.IfElse(cond3, y0B)
	y1B := rB.Sub(y0B).Sub(wB)

	branchA := ix.Less(u(0x4002d97c))
	y0 := y0a.IfElse(branchA, y0B)
	y1 := y1a.IfElse(branchA, y1B)

	cosY := monteCarloKernelSIMDKernelCos(y0, y1)
	sinY := monteCarloKernelSIMDKernelSin(y0, y1)
	nAbs := b(1).IfElse(branchA, nF)
	isN1 := nAbs.Equal(b(1))
	isN2 := nAbs.Equal(b(2))
	isN3 := nAbs.Equal(b(3))
	res := cosY.Neg().IfElse(isN2, cosY)
	res = sinY.IfElse(isN3, res)
	res = sinY.Neg().IfElse(isN1, res)
	return direct.IfElse(smallDirect, res)
}

// monteCarloKernelSIMDGaussian 是 Box-Muller 余弦分支的向量化版本。
func monteCarloKernelSIMDGaussian(first, second simd.Float64s) simd.Float64s {
	b := simd.BroadcastFloat64s
	radius := b(-2).Mul(monteCarloKernelSIMDLog(b(1).Sub(first))).Sqrt()
	angle := b(2 * math.Pi).Mul(second)
	return radius.Mul(monteCarloKernelSIMDCos(angle))
}

// monteCarloKernelSIMDRunDecision 按与 runDecision 完全相同的语义模拟单个决策行。
func monteCarloKernelSIMDRunDecision(cfg monteCarloKernelSIMDConfig, decisionIndex int,
	startMean, drift, startVariance float64, history, outputs []float64) {
	horizon := cfg.horizon
	iterations := cfg.iterations
	lookback := cfg.lookback
	ewma := cfg.volatilityMode == MonteCarloKernelVolatilityEWMA
	decay := cfg.decay
	oneMinusDecay := 1 - decay
	bootstrap := cfg.shockModel == MonteCarloKernelShockHistoricalBootstrap
	normal := cfg.shockModel == MonteCarloKernelShockNormal
	startVolatility := 0.0
	if startVariance != 0 {
		startVolatility = math.Sqrt(startVariance)
	}
	zeroShocks := !bootstrap && !normal && startVolatility == 0
	var table []float64
	bandwidth := 0.0
	if !normal && !zeroShocks {
		table = make([]float64, lookback)
		for offset := 0; offset < lookback; offset++ {
			value := history[offset]
			if bootstrap {
				table[offset] = value
			} else {
				table[offset] = (value - startMean) / startVolatility
			}
		}
		if cfg.shockModel == MonteCarloKernelShockSmoothedEmpirical {
			bandwidth = monteCarloKernelBandwidth(table, cfg.smoothingFactor)
		}
	}
	lanes := simd.BroadcastFloat64s(1).Len()
	b := simd.BroadcastFloat64s
	zero := b(0)
	bDrift := b(drift)
	bDecay := b(decay)
	bOneMinusDecay := b(oneMinusDecay)
	bBandwidth := b(bandwidth)
	firstBuf := make([]float64, lanes)
	secondBuf := make([]float64, lanes)
	shockBuf := make([]float64, lanes)
	outBuf := make([]float64, lanes)
	states := make([]uint64, lanes)

	// 注意：此处必须使用传统计数循环；Go 1.27.5 在 `for range n` 循环中
	// 跨迭代携带 simd 值时会产生编译器 ICE（空指针崩溃）。
	for base := 0; base < iterations; base += lanes {
		for lane := 0; lane < lanes; lane++ {
			states[lane] = uint64(MonteCarloKernelInitialPathState(cfg.seed, decisionIndex, horizon, base+lane))
		}
		cumulative := zero
		mean := b(startMean)
		variance := b(startVariance)
		volatility := b(startVolatility)
		for step := 0; step < horizon; step++ {
			var shock simd.Float64s
			switch {
			case normal:
				for lane := 0; lane < lanes; lane++ {
					r := forecastDeterministicRandom{state: states[lane]}
					firstBuf[lane] = r.NextDouble()
					secondBuf[lane] = r.NextDouble()
					states[lane] = r.state
				}
				shock = monteCarloKernelSIMDGaussian(simd.LoadFloat64s(firstBuf), simd.LoadFloat64s(secondBuf))
			case zeroShocks:
				shock = zero
			default:
				for lane := 0; lane < lanes; lane++ {
					r := forecastDeterministicRandom{state: states[lane]}
					shockBuf[lane] = table[r.NextInt(lookback)]
					states[lane] = r.state
				}
				shock = simd.LoadFloat64s(shockBuf)
				if bandwidth != 0 {
					for lane := 0; lane < lanes; lane++ {
						r := forecastDeterministicRandom{state: states[lane]}
						firstBuf[lane] = r.NextDouble()
						secondBuf[lane] = r.NextDouble()
						states[lane] = r.state
					}
					shock = shock.Add(monteCarloKernelSIMDGaussian(simd.LoadFloat64s(firstBuf), simd.LoadFloat64s(secondBuf)).Mul(bBandwidth))
				}
			}
			stepReturn := shock
			if !bootstrap {
				stepReturn = bDrift.Add(volatility.Mul(shock))
			}
			cumulative = cumulative.Add(stepReturn)
			if ewma {
				deviation := stepReturn.Sub(mean)
				mean = mean.Mul(bDecay).Add(stepReturn.Mul(bOneMinusDecay))
				varianceProduct := variance.Mul(bDecay)
				deviationSquare := deviation.Mul(deviation)
				variance = varianceProduct.Add(deviationSquare.Mul(bOneMinusDecay))
				volatility = zero.IfElse(variance.Equal(zero), variance.Sqrt())
			}
		}
		cumulative.Store(outBuf)
		for lane := 0; lane < lanes; lane++ {
			if base+lane < iterations {
				outputs[base+lane] = outBuf[lane]
			}
		}
	}
}

// monteCarloKernelSIMDLaneCount 返回当前硬件向量宽度下的 Float64 lane 数。
// 单独的辅助函数用于规避 Go 1.27.5 在普通方法内联 simd 值表达式时的编译器 ICE。
func monteCarloKernelSIMDLaneCount() int { return simd.BroadcastFloat64s(1).Len() }

// monteCarloKernelSIMDConfigFromRequest 从原始请求中解析并校验 SIMD 内核参数。
func monteCarloKernelSIMDConfigFromRequest(request AccelerationKernelRequest) (monteCarloKernelSIMDConfig, int, error) {
	var cfg monteCarloKernelSIMDConfig
	if len(request.Params) < MonteCarloKernelParamCount {
		return cfg, 0, fmt.Errorf("内核请求参数数量不足：%d", len(request.Params))
	}
	readInt := func(index int, name string, minimum int) (int, error) {
		value := request.Params[index]
		if math.IsNaN(value) || math.IsInf(value, 0) || value != math.Trunc(value) || value < float64(minimum) || value > float64(math.MaxInt32) {
			return 0, fmt.Errorf("%s 参数无效：%v", name, value)
		}
		return int(value), nil
	}
	var err error
	if cfg.shockModel, err = readInt(MonteCarloKernelParamShockModel, "冲击模型", 0); err != nil {
		return cfg, 0, err
	}
	if cfg.shockModel > MonteCarloKernelShockNormal {
		return cfg, 0, fmt.Errorf("冲击模型超出范围：%d", cfg.shockModel)
	}
	if cfg.volatilityMode, err = readInt(MonteCarloKernelParamVolatilityMode, "波动率模式", 0); err != nil {
		return cfg, 0, err
	}
	if cfg.volatilityMode > MonteCarloKernelVolatilityEWMA {
		return cfg, 0, fmt.Errorf("波动率模式超出范围：%d", cfg.volatilityMode)
	}
	if cfg.horizon, err = readInt(MonteCarloKernelParamHorizon, "持有期", 1); err != nil {
		return cfg, 0, err
	}
	if cfg.iterations, err = readInt(MonteCarloKernelParamIterations, "迭代次数", 1); err != nil {
		return cfg, 0, err
	}
	if cfg.lookback, err = readInt(MonteCarloKernelParamLookback, "回看长度", 1); err != nil {
		return cfg, 0, err
	}
	cfg.decay = request.Params[MonteCarloKernelParamDecay]
	if !finite64(cfg.decay) || cfg.decay <= 0 || cfg.decay >= 1 {
		return cfg, 0, fmt.Errorf("volatilityDecayFactor 必须位于 (0, 1)：%v", cfg.decay)
	}
	cfg.smoothingFactor = request.Params[MonteCarloKernelParamSmoothing]
	if !finite64(cfg.smoothingFactor) {
		return cfg, 0, fmt.Errorf("平滑带宽因子必须有限：%v", cfg.smoothingFactor)
	}
	cfg.seed = request.Seed
	rows := request.Size()
	if request.OutputsPerIndex != cfg.iterations {
		return cfg, 0, fmt.Errorf("输出数量 %d 与迭代次数 %d 不符", request.OutputsPerIndex, cfg.iterations)
	}
	if len(request.Inputs) < MonteCarloKernelInputCount {
		return cfg, 0, fmt.Errorf("内核请求缺少历史收益率窗口：输入数量 %d", len(request.Inputs))
	}
	for buffer := 0; buffer < MonteCarloKernelInputReturns; buffer++ {
		if len(request.Inputs[buffer]) < rows {
			return cfg, 0, fmt.Errorf("输入缓冲区 %d 长度 %d 小于决策行数 %d", buffer, len(request.Inputs[buffer]), rows)
		}
	}
	if len(request.Inputs[MonteCarloKernelInputReturns]) < rows+cfg.lookback-1 {
		return cfg, 0, fmt.Errorf("历史收益率窗口长度 %d 小于所需的 %d", len(request.Inputs[MonteCarloKernelInputReturns]), rows+cfg.lookback-1)
	}
	return cfg, rows, nil
}

func monteCarloKernelSIMDDeviceID() string {
	return fmt.Sprintf("cpu-simd-%dbit", simd.VectorBitSize())
}

// monteCarloKernelSIMDProvider 是通过 AccelerationProvider 合约暴露的 SIMD 内核。
type monteCarloKernelSIMDProvider struct{}

// NewMonteCarloKernelSIMDProvider 返回可注册到加速运行时的 SIMD 提供程序。
func NewMonteCarloKernelSIMDProvider() AccelerationProvider {
	return monteCarloKernelSIMDProvider{}
}

// ProviderID 返回稳定的提供程序标识。
func (monteCarloKernelSIMDProvider) ProviderID() string { return monteCarloKernelSIMDProviderID }

// MonteCarloKernelSIMDAvailable 返回当前构建是否包含原生（非模拟）SIMD 内核。
func MonteCarloKernelSIMDAvailable() bool { return !simd.Emulated() }

// Assess 评估请求并给出基于向量宽度的预测耗时。
func (monteCarloKernelSIMDProvider) Assess(request AccelerationKernelRequest) AccelerationAssessment {
	deviceID := monteCarloKernelSIMDDeviceID()
	reject := func(detail string) AccelerationAssessment {
		return NewUnsupportedAccelerationAssessment(AccelerationBackendCPU, deviceID, AccelerationDiagnosticUnsupported, monteCarloKernelSIMDProviderID, detail)
	}
	if request.Operation != AccelerationOperationMonteCarloShockPathsV1 {
		return reject("不支持的加速操作：" + request.Operation.String())
	}
	if request.Numeric != AccelerationNumericFloat64 {
		return reject("不支持的数值编码")
	}
	if simd.Emulated() {
		return reject("simd 包处于纯 Go 模拟模式，不提供硬件加速")
	}
	cfg, rows, err := monteCarloKernelSIMDConfigFromRequest(request)
	if err != nil {
		return reject(err.Error())
	}
	lanes := int64(monteCarloKernelSIMDLaneCount())
	perStep := int64(44) / lanes
	if perStep < 4 {
		perStep = 4
	}
	steps := accelerationSatMul(int64(rows), accelerationSatMul(int64(cfg.iterations), int64(cfg.horizon)))
	predicted := accelerationSatMul(steps, perStep)
	return NewSupportedAccelerationAssessment(AccelerationBackendCPU, deviceID, predicted, 0, true)
}

// Execute 批量执行请求范围内所有决策行的路径模拟。
func (monteCarloKernelSIMDProvider) Execute(request AccelerationKernelRequest) (*AccelerationKernelResult, error) {
	if request.Operation != AccelerationOperationMonteCarloShockPathsV1 {
		return nil, errors.New("SIMD 提供程序不支持该加速操作")
	}
	if simd.Emulated() {
		return nil, errors.New("simd 包处于纯 Go 模拟模式，拒绝执行")
	}
	cfg, rows, err := monteCarloKernelSIMDConfigFromRequest(request)
	if err != nil {
		return nil, err
	}
	started := time.Now()
	outputsPerRow := request.OutputsPerIndex
	outputs := make([]float64, request.ExpectedOutputLength())
	for row := 0; row < rows; row++ {
		startMean := request.Input(MonteCarloKernelInputMeans, row)
		drift := request.Input(MonteCarloKernelInputDrifts, row)
		variance := request.Input(MonteCarloKernelInputVariances, row)
		history := request.Inputs[MonteCarloKernelInputReturns][row : row+cfg.lookback]
		monteCarloKernelSIMDRunDecision(cfg, request.FromInclusive+row, startMean, drift, variance,
			history, outputs[row*outputsPerRow:(row+1)*outputsPerRow])
	}
	return NewAccelerationKernelResult(outputs, false, time.Since(started).Nanoseconds())
}
