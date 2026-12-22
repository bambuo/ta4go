package ta

import (
	"errors"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/biuware/ta4go/num"
)

const (
	DefaultFibonacciWeight    = 0.35
	DefaultTimeWeight         = 0.20
	DefaultAlternationWeight  = 0.15
	DefaultChannelWeight      = 0.15
	DefaultCompletenessWeight = 0.15
)

// ElliottAlternationDiagnostics 保存第 2 浪和第 4 浪的交替诊断。
type ElliottAlternationDiagnostics struct {
	BarsWave2, BarsWave4                   int
	DurationRatio                          float64
	DepthDifference, TimeDifference, Score float64
}

func NeutralElliottAlternationDiagnostics() ElliottAlternationDiagnostics {
	return ElliottAlternationDiagnostics{DurationRatio: math.NaN(), Score: 0.5}
}

// ElliottConfidenceScorer 按加权因子计算 Elliott 结构置信度。
type ElliottConfidenceScorer struct {
	prototype                                      num.Num
	fibonacciWeight, timeWeight, alternationWeight float64
	channelWeight, completenessWeight              float64
}

func NewElliottConfidenceScorer(prototype num.Num) *ElliottConfidenceScorer {
	return NewElliottConfidenceScorerWithWeights(prototype, DefaultFibonacciWeight, DefaultTimeWeight,
		DefaultAlternationWeight, DefaultChannelWeight, DefaultCompletenessWeight)
}

func NewElliottConfidenceScorerWithWeights(prototype num.Num, fibonacciWeight, timeWeight, alternationWeight, channelWeight, completenessWeight float64) *ElliottConfidenceScorer {
	return &ElliottConfidenceScorer{
		prototype: prototype, fibonacciWeight: fibonacciWeight, timeWeight: timeWeight,
		alternationWeight: alternationWeight, channelWeight: channelWeight, completenessWeight: completenessWeight,
	}
}

// Score 计算结构置信度；空摆动或未知阶段返回全零置信度。
func (s *ElliottConfidenceScorer) Score(swings []ElliottSwing, phase ElliottPhase, channel *ElliottChannel) ElliottConfidence {
	if len(swings) == 0 || phase == ElliottNone {
		return ZeroElliottConfidence(s.prototype)
	}
	fibScore := s.ScoreFibonacci(swings, phase)
	timeScore := s.ScoreTimeProportions(swings, phase)
	altScore := s.ScoreAlternation(swings, phase)
	channelScore := s.ScoreChannel(swings, channel)
	completeScore := s.ScoreCompleteness(swings, phase)
	weight := func(value float64) num.Num { return prototypeNumber(s.prototype, value) }
	overall := fibScore.Mul(weight(s.fibonacciWeight)).
		Add(timeScore.Mul(weight(s.timeWeight))).
		Add(altScore.Mul(weight(s.alternationWeight))).
		Add(channelScore.Mul(weight(s.channelWeight))).
		Add(completeScore.Mul(weight(s.completenessWeight)))
	return ElliottConfidence{
		Overall: overall, FibonacciScore: fibScore, TimeProportionScore: timeScore, AlternationScore: altScore,
		ChannelScore: channelScore, CompletenessScore: completeScore,
		PrimaryReason: s.determinePrimaryReason(fibScore, timeScore, altScore, channelScore, completeScore),
	}
}

func (s *ElliottConfidenceScorer) ScoreFibonacci(swings []ElliottSwing, phase ElliottPhase) num.Num {
	zero := prototypeNumber(s.prototype, 0)
	if len(swings) < 2 || !phase.IsImpulse() {
		return zero
	}
	total := zero
	count := 0
	if len(swings) >= 2 {
		ratio := calculateElliottRatio(swings[1], swings[0], s.prototype)
		total = total.Add(s.scoreRetracementRatio(ratio, prototypeNumber(s.prototype, .382), prototypeNumber(s.prototype, .786)))
		count++
	}
	if len(swings) >= 3 {
		ratio := calculateElliottRatio(swings[2], swings[0], s.prototype)
		total = total.Add(s.scoreExtensionRatio(ratio, prototypeNumber(s.prototype, 1), prototypeNumber(s.prototype, 2.618), prototypeNumber(s.prototype, 1.618)))
		count++
	}
	if len(swings) >= 4 {
		ratio := calculateElliottRatio(swings[3], swings[2], s.prototype)
		total = total.Add(s.scoreRetracementRatio(ratio, prototypeNumber(s.prototype, .236), prototypeNumber(s.prototype, .786)))
		count++
	}
	if len(swings) >= 5 {
		ratio := calculateElliottRatio(swings[4], swings[0], s.prototype)
		total = total.Add(s.scoreExtensionRatio(ratio, prototypeNumber(s.prototype, .618), prototypeNumber(s.prototype, 1.618), prototypeNumber(s.prototype, 1)))
		count++
	}
	if count == 0 {
		return zero
	}
	return total.Div(prototypeNumber(s.prototype, float64(count)))
}

func calculateElliottRatio(numerator, denominator ElliottSwing, prototype num.Num) num.Num {
	zero := prototypeNumber(prototype, 0)
	numAmplitude, denAmplitude := numerator.Amplitude(), denominator.Amplitude()
	if zero.Less(denAmplitude) {
		return numAmplitude.Div(denAmplitude)
	}
	return zero
}

func (s *ElliottConfidenceScorer) scoreRetracementRatio(ratio, minimum, maximum num.Num) num.Num {
	zero, one := prototypeNumber(s.prototype, 0), prototypeNumber(s.prototype, 1)
	if ratio.IsNaN() {
		return zero
	}
	lowerBound := minimum.Mul(prototypeNumber(s.prototype, .8))
	upperBound := maximum.Mul(prototypeNumber(s.prototype, 1.2))
	if ratio.Less(lowerBound) || upperBound.Less(ratio) {
		return zero
	}
	if !ratio.Less(minimum) && !maximum.Less(ratio) {
		return one
	}
	if ratio.Less(minimum) {
		score := one.Sub(minimum.Sub(ratio).Div(minimum))
		if score.Less(zero) {
			return zero
		}
		return score
	}
	score := one.Sub(ratio.Sub(maximum).Div(maximum))
	if score.Less(zero) {
		return zero
	}
	return score
}

func (s *ElliottConfidenceScorer) scoreExtensionRatio(ratio, minimum, maximum, ideal num.Num) num.Num {
	zero, one := prototypeNumber(s.prototype, 0), prototypeNumber(s.prototype, 1)
	if ratio.IsNaN() {
		return zero
	}
	lowerBound := minimum.Mul(prototypeNumber(s.prototype, .8))
	upperBound := maximum.Mul(prototypeNumber(s.prototype, 1.2))
	if ratio.Less(lowerBound) || upperBound.Less(ratio) {
		return zero
	}
	var score num.Num
	if ratio.Less(minimum) {
		fraction := ratio.Sub(lowerBound).Div(minimum.Sub(lowerBound))
		if fraction.Less(zero) {
			fraction = zero
		}
		score = prototypeNumber(s.prototype, .7).Mul(fraction)
	} else if maximum.Less(ratio) {
		fraction := upperBound.Sub(ratio).Div(upperBound.Sub(maximum))
		if fraction.Less(zero) {
			fraction = zero
		}
		score = prototypeNumber(s.prototype, .7).Mul(fraction)
	} else {
		score = prototypeNumber(s.prototype, .7)
	}
	distanceFromIdeal := ratio.Sub(ideal).Abs()
	bonusFactor := one.Sub(distanceFromIdeal.Div(ideal))
	if bonusFactor.Less(zero) {
		bonusFactor = zero
	}
	bonus := prototypeNumber(s.prototype, .3).Mul(bonusFactor)
	score = score.Add(bonus)
	if one.Less(score) {
		return one
	}
	return score
}

func (s *ElliottConfidenceScorer) ScoreTimeProportions(swings []ElliottSwing, phase ElliottPhase) num.Num {
	if len(swings) < 3 || !phase.IsImpulse() {
		return prototypeNumber(s.prototype, .5)
	}
	score := 0.5
	wave1Length, wave3Length := swings[0].Length(), swings[2].Length()
	if wave3Length >= wave1Length {
		score += 0.25
	}
	if len(swings) >= 5 {
		wave5Length := swings[4].Length()
		ratio := 0.0
		if wave1Length > 0 {
			ratio = float64(wave5Length) / float64(wave1Length)
		}
		if ratio >= 0.5 && ratio <= 1.5 {
			score += 0.25
		}
	}
	return prototypeNumber(s.prototype, min(1.0, score))
}

func (s *ElliottConfidenceScorer) AlternationDiagnostics(swings []ElliottSwing, phase ElliottPhase) ElliottAlternationDiagnostics {
	if len(swings) < 4 || !phase.IsImpulse() {
		return NeutralElliottAlternationDiagnostics()
	}
	wave2, wave4 := swings[1], swings[3]
	zero := prototypeNumber(s.prototype, 0)
	wave1Amplitude, wave3Amplitude := swings[0].Amplitude(), swings[2].Amplitude()
	wave2Depth, wave4Depth := zero, zero
	if zero.Less(wave1Amplitude) {
		wave2Depth = wave2.Amplitude().Div(wave1Amplitude)
	}
	if zero.Less(wave3Amplitude) {
		wave4Depth = wave4.Amplitude().Div(wave3Amplitude)
	}
	depthDifference := wave2Depth.Sub(wave4Depth).Abs()
	wave2Bars, wave4Bars := wave2.Length(), wave4.Length()
	timeDifference := zero
	if wave2Bars > 0 || wave4Bars > 0 {
		diff := prototypeNumber(s.prototype, float64(absInt(wave2Bars-wave4Bars)))
		maximum := prototypeNumber(s.prototype, float64(max(wave2Bars, wave4Bars)))
		timeDifference = diff.Div(maximum)
	}
	durationRatio := math.NaN()
	if wave2Bars > 0 {
		durationRatio = prototypeNumber(s.prototype, float64(wave4Bars)).Div(prototypeNumber(s.prototype, float64(wave2Bars))).Float64()
	}
	depthScore := depthDifference.Mul(prototypeNumber(s.prototype, 2))
	if one := prototypeNumber(s.prototype, 1); one.Less(depthScore) {
		depthScore = one
	}
	timeScore := timeDifference
	if one := prototypeNumber(s.prototype, 1); one.Less(timeScore) {
		timeScore = one
	}
	score := depthScore.Add(timeScore).Div(prototypeNumber(s.prototype, 2))
	return ElliottAlternationDiagnostics{
		BarsWave2: wave2Bars, BarsWave4: wave4Bars, DurationRatio: durationRatio,
		DepthDifference: depthDifference.Float64(), TimeDifference: timeDifference.Float64(), Score: score.Float64(),
	}
}

func (s *ElliottConfidenceScorer) ScoreAlternation(swings []ElliottSwing, phase ElliottPhase) num.Num {
	return prototypeNumber(s.prototype, s.AlternationDiagnostics(swings, phase).Score)
}

func (s *ElliottConfidenceScorer) ScoreChannel(swings []ElliottSwing, channel *ElliottChannel) num.Num {
	if len(swings) == 0 || channel == nil || !channel.IsValid() {
		return prototypeNumber(s.prototype, .5)
	}
	withinChannel, totalPoints := 0, 0
	zero := prototypeNumber(s.prototype, 0)
	for _, swing := range swings {
		if channel.Contains(swing.FromPrice, zero) {
			withinChannel++
		}
		totalPoints++
		if channel.Contains(swing.ToPrice, zero) {
			withinChannel++
		}
		totalPoints++
	}
	if totalPoints == 0 {
		return prototypeNumber(s.prototype, .5)
	}
	return prototypeNumber(s.prototype, float64(withinChannel)).Div(prototypeNumber(s.prototype, float64(totalPoints)))
}

func (s *ElliottConfidenceScorer) ScoreCompleteness(swings []ElliottSwing, phase ElliottPhase) num.Num {
	if len(swings) == 0 {
		return prototypeNumber(s.prototype, 0)
	}
	expected := 0
	if phase.IsImpulse() {
		expected = 5
	} else if phase.IsCorrective() {
		expected = 3
	} else {
		return prototypeNumber(s.prototype, 0)
	}
	completeness := prototypeNumber(s.prototype, float64(len(swings))).Div(prototypeNumber(s.prototype, float64(expected)))
	one := prototypeNumber(s.prototype, 1)
	if one.Less(completeness) {
		completeness = one
	}
	if phase.CompletesStructure() {
		completeness = completeness.Add(prototypeNumber(s.prototype, .1))
		if one.Less(completeness) {
			completeness = one
		}
	}
	return completeness
}

func (s *ElliottConfidenceScorer) determinePrimaryReason(fibScore, timeScore, altScore, channelScore, completeScore num.Num) string {
	weight := func(value float64) num.Num { return prototypeNumber(s.prototype, value) }
	fibContrib := fibScore.Mul(weight(s.fibonacciWeight))
	timeContrib := timeScore.Mul(weight(s.timeWeight))
	altContrib := altScore.Mul(weight(s.alternationWeight))
	channelContrib := channelScore.Mul(weight(s.channelWeight))
	completeContrib := completeScore.Mul(weight(s.completenessWeight))
	maxContrib, reason := fibContrib, "Strong Fibonacci conformance"
	if maxContrib.Less(timeContrib) {
		maxContrib, reason = timeContrib, "Good time proportions"
	}
	if maxContrib.Less(altContrib) {
		maxContrib, reason = altContrib, "Clear wave alternation"
	}
	if maxContrib.Less(channelContrib) {
		maxContrib, reason = channelContrib, "Strong channel adherence"
	}
	if maxContrib.Less(completeContrib) {
		reason = "Complete structure"
	}
	return reason
}

// ConfidenceFactorCategory 用于分组和汇总置信度因素。
type ConfidenceFactorCategory uint8

const (
	ConfidenceFibonacci ConfidenceFactorCategory = iota
	ConfidenceTime
	ConfidenceAlternation
	ConfidenceChannel
	ConfidenceCompleteness
	ConfidenceOther
)

// ConfidenceFactorResult 保存单个因素得分、权重、诊断和摘要。
type ConfidenceFactorResult struct {
	Name        string
	Category    ConfidenceFactorCategory
	Score       num.Num
	Weight      num.Num
	Diagnostics map[string]any
	Summary     string
}

func validateConfidenceWeight(weight num.Num) error {
	if weight.IsNaN() {
		return errors.New("置信度权重不能为 NaN")
	}
	double := weight.Float64()
	if math.IsNaN(double) || math.IsInf(double, 0) {
		return errors.New("置信度权重必须有限")
	}
	if weight.Less(weight.FromFloat(0)) {
		return errors.New("置信度权重不能为负")
	}
	return nil
}

func NewConfidenceFactorResult(name string, category ConfidenceFactorCategory, score, weight num.Num, diagnostics map[string]any, summary string) (ConfidenceFactorResult, error) {
	if name == "" {
		return ConfidenceFactorResult{}, errors.New("置信度因素名称不能为空")
	}
	if category > ConfidenceOther {
		return ConfidenceFactorResult{}, errors.New("置信度因素类别无效")
	}
	if err := validateConfidenceWeight(weight); err != nil {
		return ConfidenceFactorResult{}, err
	}
	return ConfidenceFactorResult{Name: name, Category: category, Score: score, Weight: weight, Diagnostics: maps.Clone(diagnostics), Summary: summary}, nil
}

func ConfidenceFactorResultOf(name string, category ConfidenceFactorCategory, score num.Num, diagnostics map[string]any, summary string) ConfidenceFactorResult {
	result, err := NewConfidenceFactorResult(name, category, score, score.FromFloat(0), diagnostics, summary)
	if err != nil {
		panic(err)
	}
	return result
}

func (r ConfidenceFactorResult) WithWeight(weight num.Num) ConfidenceFactorResult {
	result, err := NewConfidenceFactorResult(r.Name, r.Category, r.Score, weight, r.Diagnostics, r.Summary)
	if err != nil {
		panic(err)
	}
	return result
}

func (r ConfidenceFactorResult) WithWeightFloat(weight float64) ConfidenceFactorResult {
	return r.WithWeight(num.Double(weight))
}

// ConfidenceFactor 是可按上下文评分的置信度因素。
type ConfidenceFactor interface {
	Name() string
	Category() ConfidenceFactorCategory
	Score(context ElliottConfidenceContext) ConfidenceFactorResult
}

// ElliottConfidenceContext 保存因素评分所需的不可变上下文。
type ElliottConfidenceContext struct {
	Swings    []ElliottSwing
	Phase     ElliottPhase
	Channel   *ElliottChannel
	Validator *ElliottFibonacciValidator
	Prototype num.Num
}

func NewElliottConfidenceContext(swings []ElliottSwing, phase ElliottPhase, channel *ElliottChannel, validator *ElliottFibonacciValidator, prototype num.Num) ElliottConfidenceContext {
	if phase > ElliottCorrectiveC {
		panic("置信度上下文阶段无效")
	}
	if validator == nil {
		panic("置信度上下文需要斐波那契验证器")
	}
	return ElliottConfidenceContext{Swings: cloneElliottSwings(swings), Phase: phase, Channel: channel, Validator: validator, Prototype: prototype}
}

// ElliottConfidenceBreakdown 保存聚合置信度与各因素结果。
type ElliottConfidenceBreakdown struct {
	Confidence ElliottConfidence
	Factors    []ConfidenceFactorResult
}

// WeightedConfidenceFactor 为因素及其非负有限权重。
type WeightedConfidenceFactor struct {
	Factor ConfidenceFactor
	Weight num.Num
}

func NewWeightedConfidenceFactor(factor ConfidenceFactor, weight num.Num) (WeightedConfidenceFactor, error) {
	if factor == nil {
		return WeightedConfidenceFactor{}, errors.New("加权置信度因素不能为空")
	}
	if err := validateConfidenceWeight(weight); err != nil {
		return WeightedConfidenceFactor{}, err
	}
	return WeightedConfidenceFactor{Factor: factor, Weight: weight}, nil
}

func NewWeightedConfidenceFactorFloat(factor ConfidenceFactor, weight float64) (WeightedConfidenceFactor, error) {
	return NewWeightedConfidenceFactor(factor, num.Double(weight))
}

func normalizeConfidenceWeight(prototype, weight num.Num) num.Num {
	if prototype.IsDouble() && weight.IsDouble() || !prototype.IsDouble() && !weight.IsDouble() && prototype.Precision() == weight.Precision() {
		return weight
	}
	return prototypeNumber(prototype, weight.Float64())
}

// ConfidenceProfile 定义一组加权置信度因素。
type ConfidenceProfile struct{ Factors []WeightedConfidenceFactor }

func NewConfidenceProfile(factors []WeightedConfidenceFactor) ConfidenceProfile {
	return ConfidenceProfile{Factors: slices.Clone(factors)}
}

func (p ConfidenceProfile) Score(context ElliottConfidenceContext) ElliottConfidenceBreakdown {
	if len(p.Factors) == 0 {
		return ElliottConfidenceBreakdown{Confidence: ZeroElliottConfidence(context.Prototype), Factors: []ConfidenceFactorResult{}}
	}
	zero := prototypeNumber(context.Prototype, 0)
	weightedSum, weightSum := zero, zero
	type categoryTotal struct{ weightedSum, weightSum num.Num }
	totals := map[ConfidenceFactorCategory]categoryTotal{}
	results := make([]ConfidenceFactorResult, 0, len(p.Factors))
	hasTop := false
	var topContributor ConfidenceFactorResult
	var topContribution num.Num
	for _, factor := range p.Factors {
		weight := normalizeConfidenceWeight(context.Prototype, factor.Weight)
		if err := validateConfidenceWeight(weight); err != nil {
			panic(err)
		}
		weightedResult := factor.Factor.Score(context).WithWeight(weight)
		results = append(results, weightedResult)
		contribution := weightedResult.Score.Mul(weight)
		weightedSum = weightedSum.Add(contribution)
		weightSum = weightSum.Add(weight)
		if !hasTop || topContribution.Less(contribution) {
			topContribution, topContributor, hasTop = contribution, weightedResult, true
		}
		total := totals[weightedResult.Category]
		if total.weightedSum.IsNaN() && total.weightSum.IsNaN() {
			total.weightedSum, total.weightSum = zero, zero
		}
		total.weightedSum = total.weightedSum.Add(weightedResult.Score.Mul(weight))
		total.weightSum = total.weightSum.Add(weight)
		totals[weightedResult.Category] = total
	}
	overall := zero
	if zero.Less(weightSum) {
		overall = weightedSum.Div(weightSum)
	}
	categoryScore := func(category ConfidenceFactorCategory) num.Num {
		total := totals[category]
		if total.weightSum.IsZero() {
			return zero
		}
		return total.weightedSum.Div(total.weightSum)
	}
	reason := "Insufficient data"
	if hasTop {
		reason = strings.TrimSpace(topContributor.Summary)
		if reason == "" {
			reason = topContributor.Name
		}
	}
	confidence := ElliottConfidence{
		Overall: overall, FibonacciScore: categoryScore(ConfidenceFibonacci),
		TimeProportionScore: categoryScore(ConfidenceTime), AlternationScore: categoryScore(ConfidenceAlternation),
		ChannelScore: categoryScore(ConfidenceChannel), CompletenessScore: categoryScore(ConfidenceCompleteness),
		PrimaryReason: reason,
	}
	return ElliottConfidenceBreakdown{Confidence: confidence, Factors: results}
}

// FibonacciRelationshipFactor 评估推动浪或调整浪的斐波那契邻近关系。
type FibonacciRelationshipFactor struct{}

func (FibonacciRelationshipFactor) Name() string { return "Fibonacci relationships" }
func (FibonacciRelationshipFactor) Category() ConfidenceFactorCategory {
	return ConfidenceFibonacci
}
func (f FibonacciRelationshipFactor) Score(context ElliottConfidenceContext) ConfidenceFactorResult {
	diagnostics := map[string]any{}
	zero := prototypeNumber(context.Prototype, 0)
	if len(context.Swings) == 0 || context.Phase == ElliottNone {
		return ConfidenceFactorResultOf(f.Name(), f.Category(), zero, diagnostics, "Insufficient swings")
	}
	total, count := zero, 0
	if context.Phase.IsImpulse() {
		if len(context.Swings) >= 2 {
			score := context.Validator.WaveTwoProximityScore(context.Swings[0], context.Swings[1])
			diagnostics["wave2"] = score.Float64()
			total, count = total.Add(score), count+1
		}
		if len(context.Swings) >= 3 {
			score := context.Validator.WaveThreeProximityScore(context.Swings[0], context.Swings[2])
			diagnostics["wave3"] = score.Float64()
			total, count = total.Add(score), count+1
		}
		if len(context.Swings) >= 4 {
			score := context.Validator.WaveFourProximityScore(context.Swings[2], context.Swings[3])
			diagnostics["wave4"] = score.Float64()
			total, count = total.Add(score), count+1
		}
		if len(context.Swings) >= 5 {
			score := context.Validator.WaveFiveProximityScore(context.Swings[0], context.Swings[4])
			diagnostics["wave5"] = score.Float64()
			total, count = total.Add(score), count+1
		}
	} else if context.Phase.IsCorrective() {
		if len(context.Swings) >= 2 {
			score := context.Validator.WaveBProximityScore(context.Swings[0], context.Swings[1])
			diagnostics["waveB"] = score.Float64()
			total, count = total.Add(score), count+1
		}
		if len(context.Swings) >= 3 {
			score := context.Validator.WaveCProximityScore(context.Swings[0], context.Swings[2])
			diagnostics["waveC"] = score.Float64()
			total, count = total.Add(score), count+1
		}
	}
	average := zero
	if count > 0 {
		average = total.Div(prototypeNumber(context.Prototype, float64(count)))
	}
	return ConfidenceFactorResultOf(f.Name(), f.Category(), average, diagnostics, "Fibonacci proximity")
}

type TimeProportionFactor struct{ scorer *ElliottConfidenceScorer }

func NewTimeProportionFactor(scorer *ElliottConfidenceScorer) TimeProportionFactor {
	if scorer == nil {
		panic("时间比例因素需要置信度评分器")
	}
	return TimeProportionFactor{scorer: scorer}
}
func (TimeProportionFactor) Name() string                       { return "Time proportions" }
func (TimeProportionFactor) Category() ConfidenceFactorCategory { return ConfidenceTime }
func (f TimeProportionFactor) Score(context ElliottConfidenceContext) ConfidenceFactorResult {
	score := f.scorer.ScoreTimeProportions(context.Swings, context.Phase)
	diagnostics := map[string]any{}
	if len(context.Swings) >= 1 {
		diagnostics["wave1Bars"] = context.Swings[0].Length()
	}
	if len(context.Swings) >= 3 {
		diagnostics["wave3Bars"] = context.Swings[2].Length()
	}
	if len(context.Swings) >= 5 {
		diagnostics["wave5Bars"] = context.Swings[4].Length()
	}
	return ConfidenceFactorResultOf(f.Name(), f.Category(), score, diagnostics, "Time proportions")
}

type TimeAlternationFactor struct{ scorer *ElliottConfidenceScorer }

func NewTimeAlternationFactor(scorer *ElliottConfidenceScorer) TimeAlternationFactor {
	if scorer == nil {
		panic("交替因素需要置信度评分器")
	}
	return TimeAlternationFactor{scorer: scorer}
}
func (TimeAlternationFactor) Name() string                       { return "Time alternation" }
func (TimeAlternationFactor) Category() ConfidenceFactorCategory { return ConfidenceAlternation }
func (f TimeAlternationFactor) Score(context ElliottConfidenceContext) ConfidenceFactorResult {
	d := f.scorer.AlternationDiagnostics(context.Swings, context.Phase)
	score := prototypeNumber(context.Prototype, d.Score)
	diagnostics := map[string]any{
		"barsWave2": d.BarsWave2, "barsWave4": d.BarsWave4, "durationRatio": d.DurationRatio,
		"depthDifference": d.DepthDifference, "timeDifference": d.TimeDifference,
	}
	return ConfidenceFactorResultOf(f.Name(), f.Category(), score, diagnostics, "Wave alternation")
}

type ChannelAdherenceFactor struct{ scorer *ElliottConfidenceScorer }

func NewChannelAdherenceFactor(scorer *ElliottConfidenceScorer) ChannelAdherenceFactor {
	if scorer == nil {
		panic("通道因素需要置信度评分器")
	}
	return ChannelAdherenceFactor{scorer: scorer}
}
func (ChannelAdherenceFactor) Name() string                       { return "Channel adherence" }
func (ChannelAdherenceFactor) Category() ConfidenceFactorCategory { return ConfidenceChannel }
func (f ChannelAdherenceFactor) Score(context ElliottConfidenceContext) ConfidenceFactorResult {
	score := f.scorer.ScoreChannel(context.Swings, context.Channel)
	return ConfidenceFactorResultOf(f.Name(), f.Category(), score, map[string]any{"withinChannelRatio": score.Float64()}, "Channel adherence")
}

type StructureCompletenessFactor struct{ scorer *ElliottConfidenceScorer }

func NewStructureCompletenessFactor(scorer *ElliottConfidenceScorer) StructureCompletenessFactor {
	if scorer == nil {
		panic("结构完整性因素需要置信度评分器")
	}
	return StructureCompletenessFactor{scorer: scorer}
}
func (StructureCompletenessFactor) Name() string                       { return "Structure completeness" }
func (StructureCompletenessFactor) Category() ConfidenceFactorCategory { return ConfidenceCompleteness }
func (f StructureCompletenessFactor) Score(context ElliottConfidenceContext) ConfidenceFactorResult {
	score := f.scorer.ScoreCompleteness(context.Swings, context.Phase)
	expected := 0
	if context.Phase.IsImpulse() {
		expected = 5
	} else if context.Phase.IsCorrective() {
		expected = 3
	}
	diagnostics := map[string]any{"actualWaves": len(context.Swings), "expectedWaves": expected}
	return ConfidenceFactorResultOf(f.Name(), f.Category(), score, diagnostics, "Structure completeness")
}

// ConfidenceModel 根据情景类型选择置信度配置并评分。
type ConfidenceModel interface {
	Score(swings []ElliottSwing, phase ElliottPhase, channel *ElliottChannel, scenarioType ScenarioType) ElliottConfidenceBreakdown
}

// ScenarioTypeConfidenceModel 按情景类型覆盖置信度配置。
type ScenarioTypeConfidenceModel struct {
	prototype      num.Num
	validator      *ElliottFibonacciValidator
	defaultProfile ConfidenceProfile
	overrides      map[ScenarioType]ConfidenceProfile
}

type ScenarioTypeConfidenceModelBuilder struct {
	prototype      num.Num
	defaultProfile *ConfidenceProfile
	overrides      map[ScenarioType]ConfidenceProfile
}

func NewScenarioTypeConfidenceModelBuilder(prototype num.Num) *ScenarioTypeConfidenceModelBuilder {
	return &ScenarioTypeConfidenceModelBuilder{prototype: prototype, overrides: map[ScenarioType]ConfidenceProfile{}}
}

func (b *ScenarioTypeConfidenceModelBuilder) DefaultProfile(profile ConfidenceProfile) *ScenarioTypeConfidenceModelBuilder {
	p := profile
	b.defaultProfile = &p
	return b
}

func (b *ScenarioTypeConfidenceModelBuilder) OverrideProfile(typ ScenarioType, profile ConfidenceProfile) *ScenarioTypeConfidenceModelBuilder {
	if typ > ScenarioUnknown {
		panic("置信度模型情景类型无效")
	}
	b.overrides[typ] = profile
	return b
}

func (b *ScenarioTypeConfidenceModelBuilder) Build() (*ScenarioTypeConfidenceModel, error) {
	if b.defaultProfile == nil {
		return nil, errors.New("场景类型置信度模型必须提供默认配置")
	}
	return &ScenarioTypeConfidenceModel{
		prototype: b.prototype, validator: NewElliottFibonacciValidator(b.prototype),
		defaultProfile: *b.defaultProfile, overrides: maps.Clone(b.overrides),
	}, nil
}

func (m *ScenarioTypeConfidenceModel) Score(swings []ElliottSwing, phase ElliottPhase, channel *ElliottChannel, scenarioType ScenarioType) ElliottConfidenceBreakdown {
	resolved := min(scenarioType, ScenarioUnknown)
	profile, ok := m.overrides[resolved]
	if !ok {
		profile = m.defaultProfile
	}
	if phase > ElliottCorrectiveC {
		phase = ElliottNone
	}
	context := ElliottConfidenceContext{Swings: cloneElliottSwings(swings), Phase: phase, Channel: channel, Validator: m.validator, Prototype: m.prototype}
	return profile.Score(context)
}

func confidenceProfileWithWeights(prototype num.Num, fibonacciWeight, timeWeight, alternationWeight, channelWeight, completenessWeight float64) ConfidenceProfile {
	scorer := NewElliottConfidenceScorer(prototype)
	weight := func(value float64) num.Num { return prototypeNumber(prototype, value) }
	factors := []WeightedConfidenceFactor{
		{Factor: FibonacciRelationshipFactor{}, Weight: weight(fibonacciWeight)},
		{Factor: NewTimeProportionFactor(scorer), Weight: weight(timeWeight)},
		{Factor: NewTimeAlternationFactor(scorer), Weight: weight(alternationWeight)},
		{Factor: NewChannelAdherenceFactor(scorer), Weight: weight(channelWeight)},
		{Factor: NewStructureCompletenessFactor(scorer), Weight: weight(completenessWeight)},
	}
	return ConfidenceProfile{Factors: factors}
}

// DefaultConfidenceProfile 使用与直接评分器一致的默认权重。
func DefaultConfidenceProfile(prototype num.Num) ConfidenceProfile {
	return confidenceProfileWithWeights(prototype, DefaultFibonacciWeight, DefaultTimeWeight, DefaultAlternationWeight, DefaultChannelWeight, DefaultCompletenessWeight)
}

// DefaultScenarioTypeConfidenceModel 创建所有情景类型共用默认配置的模型。
func DefaultScenarioTypeConfidenceModel(prototype num.Num) *ScenarioTypeConfidenceModel {
	model, err := NewScenarioTypeConfidenceModelBuilder(prototype).DefaultProfile(DefaultConfidenceProfile(prototype)).Build()
	if err != nil {
		panic(err)
	}
	return model
}

// PatternAwareScenarioTypeConfidenceModel 为调整浪使用独立的模式感知权重。
func PatternAwareScenarioTypeConfidenceModel(prototype num.Num) *ScenarioTypeConfidenceModel {
	impulse := DefaultConfidenceProfile(prototype)
	corrective := confidenceProfileWithWeights(prototype, .30, .25, .10, .20, .15)
	builder := NewScenarioTypeConfidenceModelBuilder(prototype).DefaultProfile(impulse)
	for _, typ := range []ScenarioType{ScenarioCorrectiveZigzag, ScenarioCorrectiveFlat, ScenarioCorrectiveTriangle, ScenarioCorrectiveComplex} {
		builder.OverrideProfile(typ, corrective)
	}
	model, err := builder.Build()
	if err != nil {
		panic(err)
	}
	return model
}
