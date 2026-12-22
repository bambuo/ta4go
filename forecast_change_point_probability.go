package ta

import (
	"errors"
	"fmt"
	"math"

	"github.com/biuware/ta4go/num"
)

const (
	ChangePointDefaultExpectedRunLength = 100.0
	ChangePointDefaultMaximumRunLength  = 500
	ChangePointDefaultRecentRunLength   = 10
	ChangePointMinimumObservationCount  = 20
)

// ChangePointProbabilityIndicator 返回最近若干运行长度上的贝叶斯变点后验概率。
type ChangePointProbabilityIndicator struct {
	observationIndicator Indicator
	expectedRunLength    float64
	maximumRunLength     int
	recentRunLength      int
	probabilities        Values[num.Num]
}

// NewDefaultChangePointProbabilityIndicator 使用六十根 K 线的标准化收盘收益率与默认先验创建指标。
func NewDefaultChangePointProbabilityIndicator(series *Series) (*ChangePointProbabilityIndicator, error) {
	if series == nil || series.Len() == 0 {
		return nil, errors.New("行情序列不能为空")
	}
	return NewChangePointProbabilityIndicator(series.StandardizedReturn(), ChangePointDefaultExpectedRunLength,
		ChangePointDefaultMaximumRunLength, ChangePointDefaultRecentRunLength)
}

// NewChangePointProbabilityIndicator 校验参数并在完整序列上计算概率。
func NewChangePointProbabilityIndicator(observationIndicator Indicator, expectedRunLength float64, maximumRunLength, recentRunLength int) (*ChangePointProbabilityIndicator, error) {
	if observationIndicator.series == nil {
		return nil, errors.New("observationIndicator 不能为空")
	}
	if !finite64(expectedRunLength) || expectedRunLength <= 1 {
		return nil, errors.New("expectedRunLength 必须为大于一的有限值")
	}
	if recentRunLength < 1 {
		return nil, errors.New("recentRunLength 必须大于等于一")
	}
	if maximumRunLength < recentRunLength || maximumRunLength > onlineChangePointMaxRunLength {
		return nil, errors.New("maximumRunLength 必须位于 [recentRunLength, 10000]")
	}
	if observationIndicator.unstable < 0 || observationIndicator.unstable > int(^uint(0)>>1)-(ChangePointMinimumObservationCount-1) {
		return nil, errors.New("组合预热长度超过整数上限")
	}
	posterior := newChangePointPosterior(expectedRunLength, maximumRunLength, 0, 1, 2, 1)
	series := observationIndicator.series
	prototype := series.Bar(0).Close
	values := make([]num.Num, series.Len())
	frame := unavailableChangePointFrame()
	for index := range series.Len() {
		values[index] = num.NaN()
		if index < observationIndicator.unstable {
			frame = unavailableChangePointFrame()
			continue
		}
		observation := monteCarloDoubleValue(observationIndicator.Value(index))
		if !finite64(observation) {
			frame = unavailableChangePointFrame()
			continue
		}
		previous := frame
		if !previous.available() {
			previous = posterior.initial()
		}
		frame = posterior.advance(previous, observation)
		if !frame.available() || frame.observationCount < ChangePointMinimumObservationCount {
			continue
		}
		probability := 0.0
		lastRecent := min(recentRunLength, frame.size()) - 1
		for runLength := range lastRecent + 1 {
			probability += math.Exp(frame.logProbabilities[runLength])
		}
		probability = min(1, max(0, probability))
		converted := elliottMonteCarloNumOfFloat(prototype, probability)
		if finiteNumber(converted) {
			values[index] = converted
		}
	}
	unstable := observationIndicator.unstable + ChangePointMinimumObservationCount - 1
	indicator := &ChangePointProbabilityIndicator{
		observationIndicator: observationIndicator, expectedRunLength: expectedRunLength, maximumRunLength: maximumRunLength,
		recentRunLength: recentRunLength, probabilities: Values[num.Num]{series: series, values: values, unstable: unstable},
	}
	return indicator, nil
}

func (c *ChangePointProbabilityIndicator) Value(index int) num.Num {
	return c.probabilities.Value(index)
}
func (c *ChangePointProbabilityIndicator) UnstableBars() int { return c.probabilities.UnstableBars() }
func (c *ChangePointProbabilityIndicator) Series() *Series   { return c.probabilities.Series() }
func (c *ChangePointProbabilityIndicator) Indicator() Indicator {
	result := Indicator{Values: c.probabilities}
	result.component = NewComponentDescriptorBuilder().WithType("ChangePointProbabilityIndicator").WithOrderedParameters([]ComponentParameter{
		{"expectedRunLength", descriptorNumberText(num.Double(c.expectedRunLength))}, {"maximumRunLength", c.maximumRunLength},
		{"recentRunLength", c.recentRunLength},
	}).AddComponent(c.observationIndicator.serializationChild()).Build()
	return result
}
func (c *ChangePointProbabilityIndicator) ObservationIndicator() Indicator {
	return c.observationIndicator
}
func (c *ChangePointProbabilityIndicator) ExpectedRunLength() float64 { return c.expectedRunLength }
func (c *ChangePointProbabilityIndicator) MaximumRunLength() int      { return c.maximumRunLength }
func (c *ChangePointProbabilityIndicator) RecentRunLength() int       { return c.recentRunLength }

func (c *ChangePointProbabilityIndicator) String() string {
	return fmt.Sprintf("ChangePointProbabilityIndicator expectedRunLength: %v maximumRunLength: %d recentRunLength: %d",
		c.expectedRunLength, c.maximumRunLength, c.recentRunLength)
}
