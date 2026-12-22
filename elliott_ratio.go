package ta

import "github.com/biuware/ta4go/num"

// ElliottRatioIndicator 根据连续 Elliott 摆动计算斐波那契式回撤或扩展比率。
type ElliottRatioIndicator struct {
	swingIndicator *ElliottSwingIndicator
	values         []ElliottRatio
	unstableBars   int
}

// NewElliottRatioIndicator 创建独立的比率指标，并在构造时复制底层摆动指标。
func NewElliottRatioIndicator(swingIndicator *ElliottSwingIndicator) *ElliottRatioIndicator {
	if swingIndicator == nil || swingIndicator.series == nil {
		panic("Elliott 比率需要具有行情的摆动指标")
	}
	owned := swingIndicator.Copy()
	x := &ElliottRatioIndicator{
		swingIndicator: owned,
		values:         make([]ElliottRatio, owned.series.Len()),
		unstableBars:   owned.UnstableBars(),
	}
	for i := range x.values {
		x.values[i] = x.calculate(i)
	}
	return x
}

// Value 返回指定索引的 Elliott 比率。
func (x *ElliottRatioIndicator) Value(index int) ElliottRatio { return x.values[index] }

// UnstableBars 返回底层摆动指标所需的预热根数。
func (x *ElliottRatioIndicator) UnstableBars() int { return x.unstableBars }
func (x *ElliottRatioIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("ElliottRatioIndicator").
		AddComponent(x.swingIndicator.SerializationDescriptor()).Build()
}

// SwingIndicator 返回底层摆动指标的独立副本。
func (x *ElliottRatioIndicator) SwingIndicator() *ElliottSwingIndicator {
	return x.swingIndicator.Copy()
}

// Copy 返回重新计算但结果一致的独立比率指标。
func (x *ElliottRatioIndicator) Copy() *ElliottRatioIndicator {
	if x == nil {
		return nil
	}
	return NewElliottRatioIndicator(x.swingIndicator)
}

func (x *ElliottRatioIndicator) calculate(index int) ElliottRatio {
	swings := x.swingIndicator.snapshots[index]
	if len(swings) < 2 {
		return ElliottRatio{Value: num.NaN(), Type: ElliottRatioNone}
	}
	latest := swings[len(swings)-1]
	latestAmplitude := latest.Amplitude()
	if !finiteNumber(latestAmplitude) {
		return ElliottRatio{Value: num.NaN(), Type: ElliottRatioNone}
	}
	searchStart := len(swings) - 2
	sameDirectionIndex := findMostRecentElliottSwing(swings, latest.IsRising(), searchStart)
	oppositeDirectionIndex := findMostRecentElliottSwing(swings, !latest.IsRising(), searchStart)
	if sameDirectionIndex >= 0 {
		reference := swings[sameDirectionIndex]
		if isElliottExtensionExtreme(latest, reference) {
			extension := elliottRatio(latestAmplitude, reference, ElliottExtension)
			if extension.Type != ElliottRatioNone {
				return extension
			}
		}
	}
	if oppositeDirectionIndex >= 0 {
		return elliottRatio(latestAmplitude, swings[oppositeDirectionIndex], ElliottRetracement)
	}
	return ElliottRatio{Value: num.NaN(), Type: ElliottRatioNone}
}

func findMostRecentElliottSwing(swings []ElliottSwing, rising bool, startIndex int) int {
	for i := startIndex; i >= 0; i-- {
		if swings[i].IsRising() == rising {
			return i
		}
	}
	return -1
}

func isElliottExtensionExtreme(latest, reference ElliottSwing) bool {
	if latest.IsRising() != reference.IsRising() {
		return false
	}
	latestPrice, referencePrice := latest.ToPrice, reference.ToPrice
	if !finiteNumber(latestPrice) || !finiteNumber(referencePrice) {
		return false
	}
	if latest.IsRising() {
		return referencePrice.Less(latestPrice)
	}
	return latestPrice.Less(referencePrice)
}

func elliottRatio(numerator num.Num, denominatorSwing ElliottSwing, ratioType ElliottRatioType) ElliottRatio {
	if !finiteNumber(numerator) {
		return ElliottRatio{Value: num.NaN(), Type: ElliottRatioNone}
	}
	denominator := denominatorSwing.Amplitude()
	if !finiteNumber(denominator) || denominator.IsZero() {
		return ElliottRatio{Value: num.NaN(), Type: ElliottRatioNone}
	}
	return ElliottRatio{Value: numerator.Div(denominator), Type: ratioType}
}

// IsNearLevel 判断指定索引的有效比率是否位于目标水平两侧的对称绝对容差内。
func (x *ElliottRatioIndicator) IsNearLevel(index int, target, tolerance num.Num) bool {
	ratio := x.Value(index)
	if ratio.Type == ElliottRatioNone || !finiteNumber(ratio.Value) {
		return false
	}
	delta := ratio.Value.Sub(target).Abs()
	return atMost(delta, tolerance)
}
