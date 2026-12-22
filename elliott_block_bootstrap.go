package ta

import (
	"errors"
	"fmt"
	"math"

	"github.com/biuware/ta4go/num"
)

const (
	elliottBootstrapSeedMultiplier    int64 = 1_000_003
	elliottBootstrapMaxDirectExponent       = 700.0
)

var elliottBootstrapMaxFiniteLog = math.Log(math.MaxFloat64)

type elliottSplittableRandom struct {
	seed  uint64
	gamma uint64
}

func newElliottSplittableRandom(seed int64) elliottSplittableRandom {
	return elliottSplittableRandom{seed: uint64(seed), gamma: 0x9e3779b97f4a7c15}
}

func elliottSplitMix64(value uint64) uint64 {
	value = (value ^ (value >> 30)) * 0xbf58476d1ce4e5b9
	value = (value ^ (value >> 27)) * 0x94d049bb133111eb
	return value ^ (value >> 31)
}

func elliottSplitMix32(value uint64) uint32 {
	value = (value ^ (value >> 33)) * 0x62a9d9ed799705f5
	value = (value ^ (value >> 28)) * 0xcb24d0a5c88c35b3
	return uint32(value >> 32)
}

func (r *elliottSplittableRandom) nextSeed() uint64 {
	r.seed += r.gamma
	return r.seed
}

func (r *elliottSplittableRandom) nextInt32() uint32 {
	return elliottSplitMix32(r.nextSeed())
}

func (rng *elliottSplittableRandom) nextInt(bound int) int {
	if bound <= 0 {
		panic("SplittableRandom 边界必须为正")
	}
	m := uint32(bound - 1)
	value := rng.nextInt32()
	if uint32(bound)&m == 0 {
		return int(value & m)
	}
	u := value >> 1
	for {
		value = u % uint32(bound)
		if int32(u+m-value) >= 0 {
			return int(value)
		}
		u = rng.nextInt32() >> 1
	}
}

func elliottBootstrapPositive(value num.Num) bool {
	return value.FromFloat(0).Less(value)
}

// ElliottBootstrapLogReturns 计算每根 K 线的对数收益率，并保留高精度域的接近单位变化。
func ElliottBootstrapLogReturns(source *Series) ([]float64, error) {
	if source == nil {
		return nil, errors.New("自助法需要行情")
	}
	if source.Len() < 2 {
		return nil, errors.New("静态块自助法至少需要两根 K 线")
	}
	count := source.Len()
	returns := make([]float64, count-1)
	for offset := 1; offset < count; offset++ {
		previous := source.Bar(offset - 1).Close
		current := source.Bar(offset).Close
		if !elliottBootstrapPositive(previous) || !elliottBootstrapPositive(current) {
			return nil, errors.New("自助法源收盘价必须为正")
		}
		if !finiteNumber(previous) || !finiteNumber(current) {
			return nil, fmt.Errorf("自助法源收盘价必须有限；第 %d 根持有 %s", offset, current.String())
		}
		ratio := current.Div(previous)
		narrowedRatio := ratio.Float64()
		if finite64(narrowedRatio) && narrowedRatio != 0 {
			d := ratio.Sub(ratio.FromFloat(1)).Float64()
			if d != 0 && math.Abs(d) <= 0.5 {
				returns[offset-1] = math.Log1p(d)
			} else {
				returns[offset-1] = math.Log(narrowedRatio)
			}
		} else {
			currentLog, err := elliottBootstrapLogNum(current)
			if err != nil {
				return nil, err
			}
			previousLog, err := elliottBootstrapLogNum(previous)
			if err != nil {
				return nil, err
			}
			returns[offset-1] = currentLog - previousLog
		}
	}
	return returns, nil
}

func elliottBootstrapLogNum(value num.Num) (float64, error) {
	narrowed := value.Float64()
	if finite64(narrowed) && narrowed > 0 {
		return math.Log(narrowed), nil
	}
	if !finiteNumber(value) || !elliottBootstrapPositive(value) {
		return 0, fmt.Errorf("对数需要有限正数，实际为 %s", value.String())
	}
	scale := value.FromFloat(2)
	scaleValue := scale.Float64()
	if !finite64(scaleValue) || scaleValue <= 1 {
		return 0, errors.New("数值域的二必须有限且大于一")
	}
	logScale := math.Log(scaleValue)
	scaled := value
	applications := int64(0)
	for math.IsInf(narrowed, 0) {
		scaled = scaled.Div(scale)
		narrowed = scaled.Float64()
		applications++
	}
	for narrowed == 0 {
		scaled = scaled.Mul(scale)
		narrowed = scaled.Float64()
		applications--
	}
	if !finite64(narrowed) || narrowed <= 0 {
		return 0, fmt.Errorf("无法把有限正数分解到双精度范围：%s", value.String())
	}
	return math.Log(narrowed) + float64(applications)*logScale, nil
}

func elliottBootstrapExpNum(prototype num.Num, exponent float64) num.Num {
	if exponent < 0 {
		if prototype.IsDouble() {
			return num.Double(math.Exp(exponent))
		}
		return prototype.FromFloat(1).Div(elliottBootstrapExpNum(prototype, -exponent))
	}
	if prototype.IsDouble() {
		bounded := exponent
		if exponent <= elliottBootstrapMaxFiniteLog {
			bounded = min(exponent, math.Nextafter(elliottBootstrapMaxFiniteLog, math.Inf(-1)))
		}
		return num.Double(math.Exp(bounded))
	}
	whole := int64(math.Floor(exponent))
	result := prototype.FromFloat(exponent - float64(whole)).Exp()
	base := prototype.FromFloat(1).Exp()
	n := whole
	for n > 0 {
		if n&1 == 1 {
			result = result.Mul(base)
		}
		n >>= 1
		if n > 0 {
			base = base.Mul(base)
		}
	}
	return result
}

func elliottBootstrapMemberSeed(seed int64, memberIndex int) int64 {
	return seed*elliottBootstrapSeedMultiplier + int64(memberIndex)
}

// ElliottBootstrapGenerate 返回按整体顺序排列的不可变空序列。
func ElliottBootstrapGenerate(source *Series, blockLength, ensembleSize int, seed int64) ([]*Series, error) {
	generated := make([]*Series, 0, ensembleSize)
	err := ElliottBootstrapForEachMember(source, blockLength, ensembleSize, seed, func(_ int, member *Series) error {
		generated = append(generated, member)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return generated, nil
}

// ElliottBootstrapForEachMember 依次生成集合成员并在消费后释放内存。
func ElliottBootstrapForEachMember(source *Series, blockLength, ensembleSize int, seed int64, consumer func(int, *Series) error) error {
	if source == nil {
		return errors.New("自助法需要源行情")
	}
	if consumer == nil {
		return errors.New("自助法需要成员消费函数")
	}
	if blockLength <= 0 || ensembleSize <= 0 {
		return errors.New("blockLength 与 ensembleSize 必须为正")
	}
	returns, err := ElliottBootstrapLogReturns(source)
	if err != nil {
		return err
	}
	for ensembleIndex := range ensembleSize {
		member, err := elliottBootstrapGenerateMember(source, returns, blockLength, elliottBootstrapMemberSeed(seed, ensembleIndex), ensembleIndex)
		if err != nil {
			return err
		}
		if err := consumer(ensembleIndex, member); err != nil {
			return err
		}
	}
	return nil
}

// ElliottBootstrapMember 重新生成指定索引的集合成员。
func ElliottBootstrapMember(source *Series, blockLength int, seed int64, memberIndex int) (*Series, error) {
	if source == nil {
		return nil, errors.New("自助法需要源行情")
	}
	if blockLength <= 0 {
		return nil, errors.New("blockLength 必须为正")
	}
	if memberIndex < 0 {
		return nil, errors.New("memberIndex 不能为负")
	}
	returns, err := ElliottBootstrapLogReturns(source)
	if err != nil {
		return nil, err
	}
	return elliottBootstrapGenerateMember(source, returns, blockLength, elliottBootstrapMemberSeed(seed, memberIndex), memberIndex)
}

func elliottBootstrapGenerateMember(source *Series, logReturns []float64, blockLength int, seed int64, _ int) (*Series, error) {
	count := source.Len()
	random := newElliottSplittableRandom(seed)
	closes := make([]num.Num, count)
	closes[0] = source.Bar(0).Close
	shapePositions := make([]int, count)
	runningLogClose, err := elliottBootstrapLogNum(closes[0])
	if err != nil {
		return nil, err
	}
	tapePosition := random.nextInt(len(logReturns))
	for offset := 1; offset < count; offset++ {
		if offset > 1 && random.nextInt(blockLength) == 0 {
			tapePosition = random.nextInt(len(logReturns))
		}
		drawnReturn := logReturns[tapePosition]
		runningLogClose += drawnReturn
		previousClose := closes[offset-1]
		direct := false
		var directClose num.Num
		if math.Abs(drawnReturn) <= elliottBootstrapMaxDirectExponent {
			candidate := previousClose.Mul(elliottBootstrapExpNum(previousClose, drawnReturn))
			if finiteNumber(candidate) && elliottBootstrapPositive(candidate) {
				direct = true
				directClose = candidate
			}
		}
		if direct {
			closes[offset] = directClose
		} else {
			reconstructed := elliottBootstrapExpNum(closes[0], runningLogClose)
			if !finiteNumber(reconstructed) || !elliottBootstrapPositive(reconstructed) {
				return nil, fmt.Errorf("重采样空路径在第 %d 根离开活动数值域（累计对数收盘 %v）", offset, runningLogClose)
			}
			closes[offset] = reconstructed
		}
		shapePositions[offset] = tapePosition + 1
		tapePosition = (tapePosition + 1) % len(logReturns)
	}
	bars := make([]Bar, count)
	for offset := range count {
		timelineBar := source.Bar(offset)
		shapeBar := timelineBar
		if offset > 0 {
			shapeBar = source.Bar(shapePositions[offset])
		}
		closePrice := closes[offset]
		sourceClose := shapeBar.Close
		open := ElliottBootstrapScaled(shapeBar.Open, sourceClose, closePrice)
		high := ElliottBootstrapScaled(shapeBar.High, sourceClose, closePrice)
		low := ElliottBootstrapScaled(shapeBar.Low, sourceClose, closePrice)
		if high.Less(open) {
			high = open
		}
		if high.Less(closePrice) {
			high = closePrice
		}
		if open.Less(low) {
			low = open
		}
		if closePrice.Less(low) {
			low = closePrice
		}
		bars[offset] = Bar{
			Period: timelineBar.Period, End: timelineBar.End, Open: open, High: high, Low: low,
			Close: closePrice, Volume: timelineBar.Volume, Amount: timelineBar.Amount, Trades: timelineBar.Trades,
		}
	}
	return NewSeries(bars)
}

// ElliottBootstrapScaled 将源 K 线内价格按源收盘至成员收盘的比例缩放。
func ElliottBootstrapScaled(value, sourceClose, closePrice num.Num) num.Num {
	if !elliottBootstrapPositive(sourceClose) {
		return closePrice
	}
	if value.Equal(sourceClose) {
		return closePrice
	}
	scaled := closePrice.Mul(value.Div(sourceClose))
	if scaled.IsZero() && !value.IsZero() && !closePrice.IsZero() {
		scaled = value.Mul(closePrice.Div(sourceClose))
	} else if !finiteNumber(scaled) {
		scaled = value.Mul(closePrice.Div(sourceClose))
	}
	if scaled.IsZero() && !value.IsZero() && !closePrice.IsZero() {
		return closePrice
	}
	if !finiteNumber(scaled) {
		return closePrice
	}
	return scaled
}
