package ta_test

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func elliottRulesSeries(t *testing.T, kind string) *ta.Series {
	t.Helper()
	values := []string{"100", "150", "200", "240", "260", "280"}
	bars := make([]ta.Bar, len(values))
	for i, value := range values {
		price := indicatorNumber(t, kind, value)
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(i+1)*60, 0), Open: price, High: price, Low: price, Close: price, Volume: indicatorNumber(t, kind, "1")}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func parseRuleNums(t *testing.T, kind, encoded string) []num.Num {
	t.Helper()
	if encoded == "-" {
		return []num.Num{}
	}
	parts := strings.Split(encoded, "|")
	values := make([]num.Num, len(parts))
	for i, part := range parts {
		values[i] = indicatorNumber(t, kind, part)
	}
	return values
}

func elliottRuleScenario(t *testing.T, kind string) (*ta.Series, *ta.ElliottScenarioIndicator) {
	t.Helper()
	s := elliottRulesSeries(t, kind)
	proto := confidencePrototype(kind)
	swing := func(from, to int, fromPrice, toPrice string) ta.ElliottSwing {
		return ta.ElliottSwing{FromIndex: from, ToIndex: to,
			FromPrice: indicatorNumber(t, kind, fromPrice), ToPrice: indicatorNumber(t, kind, toPrice), Degree: ta.ElliottPrimary}
	}
	confidence := ta.ElliottConfidence{Overall: proto.FromFloat(.8), FibonacciScore: proto.FromFloat(.8),
		TimeProportionScore: proto.FromFloat(.8), AlternationScore: proto.FromFloat(.8),
		ChannelScore: proto.FromFloat(.8), CompletenessScore: proto.FromFloat(.8), PrimaryReason: "Test"}
	bullish := true
	scenario, err := ta.NewElliottScenario(ta.ElliottScenarioConfig{
		ID: "test", CurrentPhase: ta.ElliottWave3,
		Swings: []ta.ElliottSwing{swing(0, 1, "100", "120"), swing(1, 2, "120", "110"), swing(2, 4, "110", "140"),
			swing(4, 5, "140", "130"), swing(5, 6, "130", "160")},
		Confidence: confidence, Degree: ta.ElliottPrimary, InvalidationPrice: indicatorNumber(t, kind, "90"),
		PrimaryTarget: indicatorNumber(t, kind, "160"), FibonacciTargets: parseRuleNums(t, kind, "160|180"),
		Type: ta.ScenarioImpulse, BullishDirection: &bullish,
	})
	if err != nil {
		t.Fatal(err)
	}
	sets := make([]ta.ElliottScenarioSet, s.Len())
	for i := range sets {
		sets[i] = ta.NewElliottScenarioSet([]ta.ElliottScenario{scenario}, 0)
	}
	return s, ta.NewPrecomputedElliottScenarioIndicator(s, 0, sets)
}

// 情景规则按可复现、互斥与阈值单调性验证。
func TestElliottScenarioRulesProperties(t *testing.T) {
	for _, kind := range []string{"decimal", "double"} {
		s, source := elliottRuleScenario(t, kind)
		price := s.Constant(indicatorNumber(t, kind, "130"))
		buildRules := func() []ta.Rule {
			return []ta.Rule{
				ta.NewElliottImpulsePhaseRule(source, ta.ElliottWave3, ta.ElliottWave5),
				ta.NewElliottScenarioAlternationRule(source, 1.5),
				ta.NewElliottScenarioAlternationRule(source, 1),
				ta.NewElliottScenarioCompletionRule(source),
				ta.NewElliottScenarioConfidenceRule(source, .7),
				ta.NewElliottScenarioConfidenceRule(source, .9),
				ta.NewElliottScenarioDirectionRule(source, true),
				ta.NewElliottScenarioDirectionRule(source, false),
				ta.NewElliottScenarioInvalidationRule(source, price),
				ta.NewElliottScenarioRiskRewardRuleWithNum(source, price, true, indicatorNumber(t, kind, "1.5")),
				ta.NewElliottScenarioRiskRewardRuleWithNum(source, price, false, indicatorNumber(t, kind, "1.5")),
				ta.NewElliottScenarioStopViolationRule(source, price, true),
				ta.NewElliottScenarioStopViolationRule(source, price, false),
				ta.NewElliottScenarioTargetReachedRule(source, price, true),
				ta.NewElliottScenarioTargetReachedRule(source, price, false),
				ta.NewElliottScenarioValidRule(source, price),
				ta.NewElliottTrendBiasRule(source, true, .3),
				ta.NewElliottTrendBiasRule(source, false, .3),
				ta.NewElliottTrendBiasRule(source, true, .7),
				ta.NewElliottTrendBiasRule(source, false, .7),
			}
		}
		rules := buildRules()
		for i, rule := range rules {
			first, second := rule(0), rule(0)
			if first != second {
				t.Fatalf("%s 规则 %d 的两次求值不一致", kind, i)
			}
		}
		// 阈值更高的置信度规则不应在较低阈值规则为假时仍为真。
		low, high := rules[4], rules[5]
		if high(0) && !low(0) {
			t.Fatalf("%s 的高阈值置信度规则为真时低阈值规则也应为真", kind)
		}
		// 多空方向规则互斥。
		if rules[6](0) && rules[7](0) {
			t.Fatalf("%s 的多空方向规则不应同时为真", kind)
		}
		// 情景的有效性与失效规则在价格远低于止损或远高于目标时行为确定。
		lowPrice := s.Constant(indicatorNumber(t, kind, "50"))
		highPrice := s.Constant(indicatorNumber(t, kind, "200"))
		invalidationLow := ta.NewElliottScenarioInvalidationRule(source, lowPrice)
		invalidationHigh := ta.NewElliottScenarioInvalidationRule(source, highPrice)
		targetLow := ta.NewElliottScenarioTargetReachedRule(source, lowPrice, true)
		targetHigh := ta.NewElliottScenarioTargetReachedRule(source, highPrice, true)
		_ = invalidationLow(0)
		_ = invalidationHigh(0)
		if targetLow(0) {
			t.Fatalf("%s 价格低于目标时不应判定达到目标", kind)
		}
		if !targetHigh(0) {
			t.Fatalf("%s 价格高于目标时应判定达到目标", kind)
		}
	}
}

// 时间止损规则按无持仓恒假与阈值单调性验证。
func TestElliottScenarioTimeStopRuleProperties(t *testing.T) {
	for _, kind := range []string{"decimal", "double"} {
		s := elliottRulesSeries(t, kind)
		proto := confidencePrototype(kind)
		makeSwing := func(from, to int, fromPrice, toPrice string) ta.ElliottSwing {
			return ta.ElliottSwing{FromIndex: from, ToIndex: to,
				FromPrice: indicatorNumber(t, kind, fromPrice), ToPrice: indicatorNumber(t, kind, toPrice), Degree: ta.ElliottPrimary}
		}
		confidence := ta.ElliottConfidence{Overall: proto.FromFloat(.8), FibonacciScore: proto.FromFloat(.8),
			TimeProportionScore: proto.FromFloat(.8), AlternationScore: proto.FromFloat(.8),
			ChannelScore: proto.FromFloat(.8), CompletenessScore: proto.FromFloat(.8), PrimaryReason: "Test"}
		scenario, err := ta.NewElliottScenario(ta.ElliottScenarioConfig{
			ID: "short", CurrentPhase: ta.ElliottWave3, Confidence: confidence, Degree: ta.ElliottPrimary,
			InvalidationPrice: indicatorNumber(t, kind, "90"), PrimaryTarget: indicatorNumber(t, kind, "160"),
			FibonacciTargets: []num.Num{indicatorNumber(t, kind, "160")}, Type: ta.ScenarioImpulse,
			Swings: []ta.ElliottSwing{makeSwing(0, 1, "100", "120"), makeSwing(1, 2, "120", "110"),
				makeSwing(2, 4, "110", "140"), makeSwing(4, 5, "140", "130"), makeSwing(5, 6, "130", "160")},
		})
		if err != nil {
			t.Fatal(err)
		}
		sets := make([]ta.ElliottScenarioSet, s.Len())
		for i := range sets {
			sets[i] = ta.NewElliottScenarioSet([]ta.ElliottScenario{scenario}, 0)
		}
		source := ta.NewPrecomputedElliottScenarioIndicator(s, 0, sets)
		tight := ta.NewElliottScenarioTimeStopRule(source, 1)
		loose := ta.NewElliottScenarioTimeStopRule(source, 10)
		open := ta.Record{Open: &ta.Trade{Index: 0}}
		for _, index := range []int{0, 1, 3, 5} {
			// 无持仓时时间止损不应触发。
			if tight(index, ta.Record{}) || loose(index, ta.Record{}) {
				t.Fatalf("%s 第 %d 根无持仓时时间止损不应触发", kind, index)
			}
			if tight(index, open) != tight(index, open) {
				t.Fatalf("%s 第 %d 根时间止损求值不稳定", kind, index)
			}
			// 更宽松的阈值不应更早触发。
			if loose(index, open) && !tight(index, open) {
				t.Fatalf("%s 第 %d 根宽松阈值触发而严格阈值未触发", kind, index)
			}
		}
	}
}

func TestElliottRulesValidationAndEdges(t *testing.T) {
	s := elliottRulesSeries(t, "decimal")
	emptySet := ta.NewElliottScenarioSet(nil, 0)
	sets := make([]ta.ElliottScenarioSet, s.Len())
	for i := range sets {
		sets[i] = emptySet
	}
	source := ta.NewPrecomputedElliottScenarioIndicator(s, 0, sets)
	price := s.Close()
	if ta.NewElliottScenarioCompletionRule(source)(0) || ta.NewElliottScenarioAlternationRule(source, math.NaN())(0) ||
		ta.NewElliottScenarioDirectionRule(source, true)(0) || ta.NewElliottTrendBiasRule(source, true, 0)(0) {
		t.Fatal("空情景集不应满足正向 Elliott 规则")
	}
	if ta.NewElliottScenarioAlternationRule(source, math.NaN())(0) {
		t.Fatal("NaN 最小交替比例不应使空情景通过")
	}
	mustPanic := func(name string, run func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Fatalf("%s 应 panic", name)
			}
		}()
		run()
	}
	mustPanic("空脉冲阶段来源", func() { ta.NewElliottImpulsePhaseRule(nil, ta.ElliottWave3) })
	mustPanic("空脉冲阶段列表", func() { ta.NewElliottImpulsePhaseRule(source) })
	mustPanic("过小交替比例", func() { ta.NewElliottScenarioAlternationRule(source, .9) })
	mustPanic("空完成来源", func() { ta.NewElliottScenarioCompletionRule(nil) })
	mustPanic("空置信来源", func() { ta.NewElliottScenarioConfidenceRule(nil, .5) })
	mustPanic("空方向来源", func() { ta.NewElliottScenarioDirectionRule(nil, true) })
	mustPanic("空失效来源", func() { ta.NewElliottScenarioInvalidationRule(nil, price) })
	mustPanic("跨行情失效价格", func() {
		other := elliottRulesSeries(t, "decimal")
		ta.NewElliottScenarioInvalidationRule(source, other.Close())
	})
	mustPanic("空盈亏比价格", func() { ta.NewElliottScenarioRiskRewardRule(source, ta.Indicator{}, true, 1) })
	mustPanic("空止损价格", func() { ta.NewElliottScenarioStopViolationRule(source, ta.Indicator{}, true) })
	mustPanic("空目标价格", func() { ta.NewElliottScenarioTargetReachedRule(source, ta.Indicator{}, true) })
	mustPanic("空有效价格", func() { ta.NewElliottScenarioValidRule(source, ta.Indicator{}) })
	mustPanic("非正时间止损倍数", func() { ta.NewElliottScenarioTimeStopRule(source, 0) })
	mustPanic("越界偏差阈值", func() { ta.NewElliottTrendBiasRule(source, true, 1.1) })
	if ta.NewElliottScenarioTimeStopRule(source, math.NaN())(1, ta.Record{Open: &ta.Trade{Index: 0}}) {
		t.Fatal("NaN 时间止损倍数不应触发")
	}
}
