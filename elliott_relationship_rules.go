package ta

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/biuware/ta4go/num"
)

// ElliottRuleEvidence 是单个关系规则对拓扑候选的结构化评估结果。
type ElliottRuleEvidence struct {
	RuleID       string
	State        ElliottEvidenceState
	Score        *float64
	Observations []string
	Explanation  string
}

const elliottEvidenceScoreEpsilon = 1e-9

func NewElliottRuleEvidence(ruleID string, state ElliottEvidenceState, score *float64, observations []string, explanation string) (ElliottRuleEvidence, error) {
	if ruleID == "" {
		return ElliottRuleEvidence{}, errors.New("证据规则标识不能为空")
	}
	if state > ElliottEvidenceNotApplicable {
		return ElliottRuleEvidence{}, errors.New("证据状态无效")
	}
	if state != ElliottEvidencePass && score != nil {
		return ElliottRuleEvidence{}, errors.New("只有 PASS 证据可以携带得分")
	}
	var storedScore *float64
	if score != nil {
		value := *score
		if math.IsNaN(value) || math.IsInf(value, 0) || value < -elliottEvidenceScoreEpsilon || value > 1+elliottEvidenceScoreEpsilon {
			return ElliottRuleEvidence{}, fmt.Errorf("证据得分必须位于零至一：%v", value)
		}
		value = math.Min(1, math.Max(0, value))
		storedScore = &value
	}
	return ElliottRuleEvidence{RuleID: ruleID, State: state, Score: storedScore, Observations: slices.Clone(observations), Explanation: explanation}, nil
}

func mustElliottRuleEvidence(evidence ElliottRuleEvidence, err error) ElliottRuleEvidence {
	if err != nil {
		panic(err)
	}
	return evidence
}

// elliottEvidenceNumberText 返回证据观察数值的规范文本形式。
func elliottEvidenceNumberText(value num.Num) string {
	return value.String()
}

func ElliottRuleEvidencePass(ruleID string, observations []string, explanation string) ElliottRuleEvidence {
	return mustElliottRuleEvidence(NewElliottRuleEvidence(ruleID, ElliottEvidencePass, nil, observations, explanation))
}
func ElliottRuleEvidenceFail(ruleID string, observations []string, explanation string) ElliottRuleEvidence {
	return mustElliottRuleEvidence(NewElliottRuleEvidence(ruleID, ElliottEvidenceFail, nil, observations, explanation))
}
func ElliottRuleEvidencePending(ruleID string, observations []string, explanation string) ElliottRuleEvidence {
	return mustElliottRuleEvidence(NewElliottRuleEvidence(ruleID, ElliottEvidencePending, nil, observations, explanation))
}
func ElliottRuleEvidenceUnavailable(ruleID, explanation string) ElliottRuleEvidence {
	return mustElliottRuleEvidence(NewElliottRuleEvidence(ruleID, ElliottEvidenceUnavailable, nil, nil, explanation))
}
func ElliottRuleEvidenceNotApplicable(ruleID, explanation string) ElliottRuleEvidence {
	return mustElliottRuleEvidence(NewElliottRuleEvidence(ruleID, ElliottEvidenceNotApplicable, nil, nil, explanation))
}
func ElliottRuleEvidenceScored(ruleID string, score float64, observations []string, explanation string) ElliottRuleEvidence {
	return mustElliottRuleEvidence(NewElliottRuleEvidence(ruleID, ElliottEvidencePass, &score, observations, explanation))
}

// ElliottRelationshipRule 是拓扑候选上的可独立选择关系规则。
type ElliottRelationshipRule interface {
	ID() string
	Evaluate(candidate ElliottTopologyCandidate) ElliottRuleEvidence
	EvaluateOnSeries(candidate ElliottTopologyCandidate, series *Series) ElliottRuleEvidence
}

type ElliottWave2OriginRule struct{}

func (ElliottWave2OriginRule) ID() string { return "wave2-origin" }
func (r ElliottWave2OriginRule) Evaluate(candidate ElliottTopologyCandidate) ElliottRuleEvidence {
	if candidate.Grammar != ElliottMotive5Grammar && candidate.Grammar != ElliottCycle53Grammar {
		return ElliottRuleEvidenceNotApplicable(r.ID(), "wave 2 origin protection applies only to five-wave grammars")
	}
	originPrice, wave2EndPrice := candidate.Pivots[0].Price, candidate.Pivots[2].Price
	observations := []string{"origin price=" + elliottEvidenceNumberText(originPrice), "wave 2 end price=" + elliottEvidenceNumberText(wave2EndPrice)}
	holdsOrigin := originPrice.Less(wave2EndPrice)
	if candidate.Direction == ElliottWaveBearish {
		holdsOrigin = wave2EndPrice.Less(originPrice)
	}
	if holdsOrigin {
		return ElliottRuleEvidencePass(r.ID(), observations, "wave 2 holds the wave 1 origin")
	}
	return ElliottRuleEvidenceFail(r.ID(), observations, "wave 2 crosses or touches the wave 1 origin")
}
func (r ElliottWave2OriginRule) EvaluateOnSeries(candidate ElliottTopologyCandidate, _ *Series) ElliottRuleEvidence {
	return r.Evaluate(candidate)
}

type ElliottWave3NotShortestRule struct{}

func (ElliottWave3NotShortestRule) ID() string { return "wave3-not-shortest" }
func (r ElliottWave3NotShortestRule) Evaluate(candidate ElliottTopologyCandidate) ElliottRuleEvidence {
	if candidate.Grammar != ElliottMotive5Grammar && candidate.Grammar != ElliottCycle53Grammar {
		return ElliottRuleEvidenceNotApplicable(r.ID(), "wave 3 length comparison applies only to five-wave grammars")
	}
	if len(candidate.Pivots) < ElliottMotive5Grammar.RequiredPivots() {
		return ElliottRuleEvidencePending(r.ID(), []string{}, "wave 3 length comparison awaits the complete five-wave candidate")
	}
	wave1 := elliottRuleMagnitude(candidate.LegSize(0))
	wave3 := elliottRuleMagnitude(candidate.LegSize(2))
	wave5 := elliottRuleMagnitude(candidate.LegSize(4))
	if !finiteNumber(wave1) || !finiteNumber(wave3) || !finiteNumber(wave5) {
		return ElliottRuleEvidenceUnavailable(r.ID(), "wave 3 length comparison requires finite leg magnitudes")
	}
	observations := []string{"wave 1 magnitude=" + elliottEvidenceNumberText(wave1), "wave 3 magnitude=" + elliottEvidenceNumberText(wave3), "wave 5 magnitude=" + elliottEvidenceNumberText(wave5)}
	if wave3.Less(wave1) && wave3.Less(wave5) {
		return ElliottRuleEvidenceFail(r.ID(), observations, "wave 3 is strictly the shortest motive wave")
	}
	return ElliottRuleEvidencePass(r.ID(), observations, "wave 3 is not strictly the shortest motive wave")
}
func (r ElliottWave3NotShortestRule) EvaluateOnSeries(candidate ElliottTopologyCandidate, _ *Series) ElliottRuleEvidence {
	return r.Evaluate(candidate)
}

func elliottRuleMagnitude(leg num.Num) num.Num {
	zero := leg.FromFloat(0)
	if leg.Less(zero) {
		return leg.Negate()
	}
	return leg
}

type ElliottWave4NonOverlapRule struct{}

func (ElliottWave4NonOverlapRule) ID() string { return "wave4-nonoverlap" }
func (r ElliottWave4NonOverlapRule) Evaluate(candidate ElliottTopologyCandidate) ElliottRuleEvidence {
	if candidate.Grammar != ElliottMotive5Grammar && candidate.Grammar != ElliottCycle53Grammar {
		return ElliottRuleEvidenceNotApplicable(r.ID(), "wave 4 overlap protection applies only to five-wave grammars")
	}
	wave1Extreme, wave4Extreme := candidate.Pivots[1].Price, candidate.Pivots[4].Price
	observations := []string{"wave 1 extreme price=" + elliottEvidenceNumberText(wave1Extreme), "wave 4 extreme price=" + elliottEvidenceNumberText(wave4Extreme)}
	doesNotOverlap := wave1Extreme.Less(wave4Extreme)
	if candidate.Direction == ElliottWaveBearish {
		doesNotOverlap = wave4Extreme.Less(wave1Extreme)
	}
	if doesNotOverlap {
		return ElliottRuleEvidencePass(r.ID(), observations, "wave 4 does not overlap the wave 1 extreme")
	}
	return ElliottRuleEvidenceFail(r.ID(), observations, "wave 4 overlaps or breaches the wave 1 extreme")
}
func (r ElliottWave4NonOverlapRule) EvaluateOnSeries(candidate ElliottTopologyCandidate, _ *Series) ElliottRuleEvidence {
	return r.Evaluate(candidate)
}

type ElliottMomentumIndicatorFactory func(series *Series) Indicator

type ElliottWave5MomentumDivergenceRule struct {
	fixedSeries     *Series
	fixedMomentum   Indicator
	momentumFactory ElliottMomentumIndicatorFactory
}

func NewElliottWave5MomentumDivergenceRule(momentum Indicator) *ElliottWave5MomentumDivergenceRule {
	if momentum.series == nil {
		panic("动量背离规则需要有效动量指标")
	}
	return &ElliottWave5MomentumDivergenceRule{fixedSeries: momentum.series, fixedMomentum: momentum}
}

func NewElliottWave5MomentumDivergenceRuleWithFactory(factory ElliottMomentumIndicatorFactory) *ElliottWave5MomentumDivergenceRule {
	if factory == nil {
		panic("动量背离规则需要动量指标工厂")
	}
	return &ElliottWave5MomentumDivergenceRule{momentumFactory: factory}
}

func (*ElliottWave5MomentumDivergenceRule) ID() string { return "wave5-divergence" }
func (r *ElliottWave5MomentumDivergenceRule) Evaluate(ElliottTopologyCandidate) ElliottRuleEvidence {
	return ElliottRuleEvidenceUnavailable(r.ID(), "momentum rule requires the evaluated series binding")
}

func (r *ElliottWave5MomentumDivergenceRule) EvaluateOnSeries(candidate ElliottTopologyCandidate, series *Series) ElliottRuleEvidence {
	if candidate.Grammar != ElliottMotive5Grammar && candidate.Grammar != ElliottCycle53Grammar {
		return ElliottRuleEvidenceNotApplicable(r.ID(), "wave 5 divergence applies only to five-wave grammars")
	}
	if series == nil {
		return ElliottRuleEvidenceUnavailable(r.ID(), "momentum rule requires the evaluated series binding")
	}
	var momentum Indicator
	if r.momentumFactory != nil {
		momentum = r.momentumFactory(series)
		if momentum.series == nil || momentum.series != series {
			panic("动量工厂返回了绑定到其他行情的指标")
		}
	} else {
		if r.fixedSeries != series {
			panic("固定动量指标绑定到其他行情，请使用工厂构造器")
		}
		momentum = r.fixedMomentum
	}
	wave3Index, wave5Index := candidate.Pivots[3].PivotIndex, candidate.Pivots[5].PivotIndex
	if !elliottMomentumAvailableAt(momentum, wave3Index) || !elliottMomentumAvailableAt(momentum, wave5Index) {
		return ElliottRuleEvidenceUnavailable(r.ID(), "momentum is unavailable at one or more wave endpoints")
	}
	wave3Momentum, wave5Momentum := momentum.Value(wave3Index), momentum.Value(wave5Index)
	if !finiteNumber(wave3Momentum) || !finiteNumber(wave5Momentum) {
		return ElliottRuleEvidenceUnavailable(r.ID(), "momentum is missing or non-finite at one or more wave endpoints")
	}
	wave3Price, wave5Price := candidate.Pivots[3].Price, candidate.Pivots[5].Price
	observations := []string{
		"wave 3 momentum=" + elliottEvidenceNumberText(wave3Momentum), "wave 5 momentum=" + elliottEvidenceNumberText(wave5Momentum),
		"wave 3 end price=" + elliottEvidenceNumberText(wave3Price), "wave 5 end price=" + elliottEvidenceNumberText(wave5Price),
	}
	divergence := false
	if candidate.Direction == ElliottWaveBullish {
		divergence = wave3Price.Less(wave5Price) && wave5Momentum.Less(wave3Momentum)
	} else {
		divergence = wave5Price.Less(wave3Price) && wave3Momentum.Less(wave5Momentum)
	}
	if !divergence {
		observations = append(observations, "aligned")
		return ElliottRuleEvidenceFail(r.ID(), observations, "price and momentum are aligned")
	}
	momentumMagnitude := wave3Momentum.Abs()
	magnitudeDifference := wave3Momentum.Sub(wave5Momentum).Abs()
	score := 1.0
	if momentumMagnitude.IsZero() || momentumMagnitude.Less(magnitudeDifference) {
		score = 1.0
	} else {
		score = magnitudeDifference.Div(momentumMagnitude).Float64()
	}
	return ElliottRuleEvidenceScored(r.ID(), score, observations, "price and momentum diverge at wave 5")
}

func elliottMomentumAvailableAt(momentum Indicator, index int) bool {
	series := momentum.series
	unstableFloor := int64(0) + int64(momentum.unstable)
	return int64(index) >= unstableFloor && index >= 0 && index < series.Len()
}

func ClassicalElliottRelationshipRules() []ElliottRelationshipRule {
	return []ElliottRelationshipRule{ElliottWave2OriginRule{}, ElliottWave3NotShortestRule{}, ElliottWave4NonOverlapRule{}}
}

func ClassicalElliottRelationshipRulesWithMomentum(momentum Indicator) []ElliottRelationshipRule {
	return []ElliottRelationshipRule{ElliottWave2OriginRule{}, ElliottWave3NotShortestRule{}, ElliottWave4NonOverlapRule{}, NewElliottWave5MomentumDivergenceRule(momentum)}
}

func ClassicalElliottRelationshipRulesWithMomentumFactory(factory ElliottMomentumIndicatorFactory) []ElliottRelationshipRule {
	return []ElliottRelationshipRule{ElliottWave2OriginRule{}, ElliottWave3NotShortestRule{}, ElliottWave4NonOverlapRule{}, NewElliottWave5MomentumDivergenceRuleWithFactory(factory)}
}
