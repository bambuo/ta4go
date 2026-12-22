package ta

import (
	"errors"

	"github.com/biuware/ta4go/num"
)

// BinningStrategy 指定事件互信息评估中的预测值离散化方式。
type BinningStrategy uint8

const (
	BinningEqualWidth BinningStrategy = iota
	BinningEqualFrequency
)

// MissingHistoryPolicy 指定窗口超出可用历史时的处理方式。
type MissingHistoryPolicy uint8

const (
	MissingHistoryStrict MissingHistoryPolicy = iota
	MissingHistoryClamp
)

// EventMutualInformationConfig 保存事件互信息评估的配置。
type EventMutualInformationConfig struct {
	TargetWindowStartBars, TargetWindowEndBars, PredictorBinCount int
	BinningStrategy                                               BinningStrategy
	HistoryPolicy                                                 MissingHistoryPolicy
}

// NewEventMutualInformationConfig 默认采用裁剪不可用历史的策略。
func NewEventMutualInformationConfig(startOffset, endOffset, binCount int, strategy BinningStrategy, policy ...MissingHistoryPolicy) (EventMutualInformationConfig, error) {
	selected := MissingHistoryClamp
	if len(policy) > 1 {
		return EventMutualInformationConfig{}, errors.New("缺失历史策略只能指定一次")
	}
	if len(policy) == 1 {
		selected = policy[0]
	}
	if startOffset < 0 || endOffset < startOffset || binCount < 2 || binCount > 1_000_000 || strategy > BinningEqualFrequency || selected > MissingHistoryClamp {
		return EventMutualInformationConfig{}, errors.New("事件互信息配置无效")
	}
	return EventMutualInformationConfig{
		TargetWindowStartBars: startOffset, TargetWindowEndBars: endOffset, PredictorBinCount: binCount,
		BinningStrategy: strategy, HistoryPolicy: selected,
	}, nil
}

// EventMutualInformationResult 是事件互信息评估的公开结果。
type EventMutualInformationResult struct {
	Config                                                                                    EventMutualInformationConfig
	MutualInformationNats, TargetEntropyNats, NormalizedMutualInformation, PositiveTargetRate num.Num
	SampleCount, PositiveTargetCount, RequestedBinCount, EffectiveBinCount                    int
}

// EventMutualInformationEvaluator 评估连续预测指标与未来布尔事件之间的互信息。
type EventMutualInformationEvaluator struct{}

func (EventMutualInformationEvaluator) Evaluate(predictor Indicator, target Values[bool], startIndex, endIndex int, config EventMutualInformationConfig) (EventMutualInformationResult, error) {
	if predictor.series == nil || target.series != predictor.series || startIndex > endIndex || config.PredictorBinCount < 2 {
		return EventMutualInformationResult{}, errors.New("事件互信息评估的序列、区间或配置无效")
	}
	core := EventInformationConfig{
		StartOffset: config.TargetWindowStartBars, EndOffset: config.TargetWindowEndBars, Bins: config.PredictorBinCount,
		EqualFrequency: config.BinningStrategy == BinningEqualFrequency, Strict: config.HistoryPolicy == MissingHistoryStrict,
	}
	result, err := predictor.EventMutualInformation(target, startIndex, endIndex, core)
	if err != nil {
		return EventMutualInformationResult{}, err
	}
	return EventMutualInformationResult{
		Config: config, MutualInformationNats: result.MutualInformationNats, TargetEntropyNats: result.TargetEntropyNats,
		NormalizedMutualInformation: result.NormalizedMutualInformation, PositiveTargetRate: result.PositiveTargetRate,
		SampleCount: result.SampleCount, PositiveTargetCount: result.PositiveTargetCount,
		RequestedBinCount: config.PredictorBinCount, EffectiveBinCount: result.EffectiveBins,
	}, nil
}
