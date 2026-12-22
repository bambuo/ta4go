package ta

import (
	"math"

	"github.com/biuware/ta4go/num"
)

func validateElliottScenarioSource(source ElliottScenarioSetSource) *Series {
	if source == nil || source.Series() == nil {
		panic("Elliott 规则需要有效情景来源")
	}
	return source.Series()
}

func elliottRuleBaseScenario(source ElliottScenarioSetSource, index int) (ElliottScenario, bool) {
	return source.Value(index).Base()
}

func elliottScenarioValueIndicator(source ElliottScenarioSetSource, extractor func(ElliottScenario) num.Num) Indicator {
	series := validateElliottScenarioSource(source)
	if extractor == nil {
		panic("Elliott 情景数值提取函数不能为空")
	}
	return series.Map(source.UnstableBars(), func(index int, _ Bar) num.Num {
		base, ok := elliottRuleBaseScenario(source, index)
		if !ok {
			return num.NaN()
		}
		value := extractor(base)
		if value.IsNaN() {
			return num.NaN()
		}
		return value
	})
}

func elliottSelectStop(base ElliottScenario) num.Num {
	if len(base.Swings) == 0 {
		return base.InvalidationPrice
	}
	correctiveIndex := -1
	if base.CurrentPhase == ElliottWave3 {
		correctiveIndex = 1
	} else if base.CurrentPhase == ElliottWave5 {
		correctiveIndex = 3
	}
	if correctiveIndex >= 0 && len(base.Swings) > correctiveIndex {
		return base.Swings[correctiveIndex].ToPrice
	}
	return base.InvalidationPrice
}

func elliottSelectTarget(base ElliottScenario, bullish bool) num.Num {
	selected := num.NaN()
	hasSelected := false
	if !base.PrimaryTarget.IsNaN() {
		selected, hasSelected = base.PrimaryTarget, true
	}
	for _, target := range base.FibonacciTargets {
		if target.IsNaN() {
			continue
		}
		if !hasSelected {
			selected, hasSelected = target, true
			continue
		}
		if bullish && selected.Less(target) || !bullish && target.Less(selected) {
			selected = target
		}
	}
	if !hasSelected {
		return num.NaN()
	}
	return selected
}

func elliottScenarioTargetIndicator(source ElliottScenarioSetSource, bullish bool) Indicator {
	return elliottScenarioValueIndicator(source, func(base ElliottScenario) num.Num {
		return elliottSelectTarget(base, bullish)
	})
}

func elliottScenarioStopIndicator(source ElliottScenarioSetSource) Indicator {
	return elliottScenarioValueIndicator(source, elliottSelectStop)
}

func elliottScenarioConfidenceIndicator(source ElliottScenarioSetSource) Indicator {
	return elliottScenarioValueIndicator(source, func(base ElliottScenario) num.Num { return base.ConfidenceScore() })
}

func elliottWave3DurationIndicator(source ElliottScenarioSetSource, multiplier num.Num) Indicator {
	series := validateElliottScenarioSource(source)
	if multiplier.IsNaN() {
		// NaN 倍数属于合法配置，此时结果指标每根均为 NaN。
	}
	return elliottScenarioValueIndicator(source, func(base ElliottScenario) num.Num {
		if len(base.Swings) < 3 {
			return num.NaN()
		}
		wave3Bars := base.Swings[2].Length()
		if wave3Bars <= 0 {
			return num.NaN()
		}
		prototype := elliottSeriesPrototype(series)
		return prototypeNumber(prototype, float64(wave3Bars)).Mul(multiplier)
	})
}

// NewElliottImpulsePhaseRule 检查基础情景是否为允许阶段内的推动模式。
func NewElliottImpulsePhaseRule(source ElliottScenarioSetSource, phases ...ElliottPhase) Rule {
	validateElliottScenarioSource(source)
	if len(phases) == 0 {
		panic("Elliott 脉冲阶段规则至少需要一个允许阶段")
	}
	allowed := map[ElliottPhase]bool{}
	for _, phase := range phases {
		allowed[phase] = true
	}
	return func(index int) bool {
		base, ok := elliottRuleBaseScenario(source, index)
		return ok && base.Type == ScenarioImpulse && allowed[base.CurrentPhase]
	}
}

// NewElliottScenarioAlternationRule 检查第二与第四浪持续时间比例。
func NewElliottScenarioAlternationRule(source ElliottScenarioSetSource, minAlternationRatio float64) Rule {
	validateElliottScenarioSource(source)
	if minAlternationRatio < 1 {
		panic("最小交替持续时间比例不能小于一")
	}
	return func(index int) bool {
		base, ok := elliottRuleBaseScenario(source, index)
		if !ok || len(base.Swings) < 4 || !base.CurrentPhase.IsImpulse() {
			return false
		}
		wave2Bars, wave4Bars := base.Swings[1].Length(), base.Swings[3].Length()
		if wave2Bars <= 0 || wave4Bars <= 0 {
			return false
		}
		ratio := float64(wave4Bars) / float64(wave2Bars)
		if math.IsNaN(ratio) || ratio <= 0 {
			return false
		}
		normalized := ratio
		if ratio < 1 {
			normalized = 1 / ratio
		}
		return normalized >= minAlternationRatio
	}
}

func NewElliottScenarioCompletionRule(source ElliottScenarioSetSource) Rule {
	validateElliottScenarioSource(source)
	return func(index int) bool {
		base, ok := elliottRuleBaseScenario(source, index)
		return ok && base.ExpectsCompletion()
	}
}

func NewElliottScenarioConfidenceRule(source ElliottScenarioSetSource, minConfidence float64) Rule {
	series := validateElliottScenarioSource(source)
	indicator := elliottScenarioConfidenceIndicator(source)
	threshold := prototypeNumber(elliottSeriesPrototype(series), minConfidence)
	return indicator.OverOrEqual(series.Constant(threshold))
}

func NewElliottScenarioDirectionRule(source ElliottScenarioSetSource, bullish bool) Rule {
	validateElliottScenarioSource(source)
	return func(index int) bool {
		base, ok := elliottRuleBaseScenario(source, index)
		if !ok || !base.HasKnownDirection() {
			return false
		}
		if bullish {
			return base.IsBullish()
		}
		return base.IsBearish()
	}
}

func NewElliottScenarioInvalidationRule(source ElliottScenarioSetSource, priceIndicator Indicator) Rule {
	series := validateElliottScenarioSource(source)
	if priceIndicator.series != series {
		panic("Elliott 失效规则的价格指标必须与情景来源一致")
	}
	return func(index int) bool {
		base, ok := elliottRuleBaseScenario(source, index)
		price := priceIndicator.Value(index)
		return ok && !price.IsNaN() && base.IsInvalidatedBy(price)
	}
}

func NewElliottScenarioRiskRewardRule(source ElliottScenarioSetSource, priceIndicator Indicator, bullish bool, minRiskReward float64) Rule {
	series := validateElliottScenarioSource(source)
	if priceIndicator.series != series {
		panic("Elliott 盈亏比规则的价格指标必须与情景来源一致")
	}
	return NewElliottScenarioRiskRewardRuleWithNum(source, priceIndicator, bullish, prototypeNumber(elliottSeriesPrototype(series), minRiskReward))
}

func NewElliottScenarioRiskRewardRuleWithNum(source ElliottScenarioSetSource, priceIndicator Indicator, bullish bool, minRiskReward num.Num) Rule {
	series := validateElliottScenarioSource(source)
	if priceIndicator.series != series {
		panic("Elliott 盈亏比规则的价格指标必须与情景来源一致")
	}
	stopIndicator := elliottScenarioStopIndicator(source)
	targetIndicator := elliottScenarioTargetIndicator(source, bullish)
	side := Sell
	if bullish {
		side = Buy
	}
	return priceIndicator.RiskReward(stopIndicator, targetIndicator, side, minRiskReward)
}

func NewElliottScenarioStopViolationRule(source ElliottScenarioSetSource, priceIndicator Indicator, bullish bool) Rule {
	series := validateElliottScenarioSource(source)
	if priceIndicator.series != series {
		panic("Elliott 止损违反规则的价格指标必须与情景来源一致")
	}
	stopIndicator := elliottScenarioStopIndicator(source)
	if bullish {
		return priceIndicator.UnderOrEqual(stopIndicator)
	}
	return priceIndicator.OverOrEqual(stopIndicator)
}

func NewElliottScenarioTargetReachedRule(source ElliottScenarioSetSource, priceIndicator Indicator, bullish bool) Rule {
	series := validateElliottScenarioSource(source)
	if priceIndicator.series != series {
		panic("Elliott 目标到达规则的价格指标必须与情景来源一致")
	}
	targetIndicator := elliottScenarioTargetIndicator(source, bullish)
	if bullish {
		return priceIndicator.OverOrEqual(targetIndicator)
	}
	return priceIndicator.UnderOrEqual(targetIndicator)
}

// NewElliottScenarioValidRule 检查基础情景存在且参考价有效。
func NewElliottScenarioValidRule(source ElliottScenarioSetSource, priceIndicator Indicator) Rule {
	series := validateElliottScenarioSource(source)
	if priceIndicator.series != series {
		panic("Elliott 有效规则的价格指标必须与情景来源一致")
	}
	return func(index int) bool {
		_, ok := elliottRuleBaseScenario(source, index)
		return ok && !priceIndicator.Value(index).IsNaN()
	}
}

// NewElliottScenarioTimeStopRule 在持仓时长达到第三浪长度乘以倍数后触发。
func NewElliottScenarioTimeStopRule(source ElliottScenarioSetSource, maxWaveDurationMultiplier float64) PositionRule {
	series := validateElliottScenarioSource(source)
	if maxWaveDurationMultiplier <= 0 {
		panic("最大波浪时长倍数必须为正")
	}
	multiplier := prototypeNumber(elliottSeriesPrototype(series), maxWaveDurationMultiplier)
	minimumBars := elliottWave3DurationIndicator(source, multiplier)
	return func(index int, record Record) bool {
		if record.Open == nil {
			return false
		}
		barsOpen := index - record.Open.Index
		if barsOpen <= 0 {
			return false
		}
		required := minimumBars.Value(index)
		if required.IsNaN() {
			return false
		}
		barsOpenNum := prototypeNumber(required, float64(barsOpen))
		return !barsOpenNum.Less(required)
	}
}

func NewElliottTrendBiasRule(source ElliottScenarioSetSource, bullish bool, minStrength float64) Rule {
	validateElliottScenarioSource(source)
	if minStrength < 0 || minStrength > 1 {
		panic("Elliott 趋势偏差强度阈值必须位于零至一")
	}
	return func(index int) bool {
		set := source.Value(index)
		bias := ElliottTrendBiasFromScenariosWithThreshold(set.scenarios, minStrength)
		if bias.IsUnknown() || bias.IsNeutral() {
			return false
		}
		if bullish {
			return bias.IsBullish()
		}
		return bias.IsBearish()
	}
}
