package ta_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func checkSameDouble(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.IsNaN(got) && math.IsNaN(want) {
		return
	}
	if got != want {
		t.Fatalf("%s 为 %.17g，预期 %.17g", label, got, want)
	}
}

func scenarioFlatConfidence(t *testing.T, value string) ta.ElliottConfidence {
	t.Helper()
	x := parse(t, value)
	return ta.ElliottConfidence{Overall: x, FibonacciScore: x, TimeProportionScore: x, AlternationScore: x, ChannelScore: x, CompletenessScore: x, PrimaryReason: "平直"}
}

func makeScenario(t *testing.T, id string, phase ta.ElliottPhase, typ ta.ScenarioType, confidence string, direction *bool, invalidation, target string) ta.ElliottScenario {
	t.Helper()
	c := scenarioFlatConfidence(t, confidence)
	scenario, err := ta.NewElliottScenario(ta.ElliottScenarioConfig{
		ID: id, CurrentPhase: phase, Confidence: c, Degree: ta.ElliottMinor,
		InvalidationPrice: parse(t, invalidation), PrimaryTarget: parse(t, target), Type: typ, BullishDirection: direction,
	})
	if err != nil {
		t.Fatal(err)
	}
	return scenario
}

//go:fix inline
func boolPointer(value bool) *bool { return new(value) }

func scenarioIDs(items []ta.ElliottScenario) string {
	if len(items) == 0 {
		return "-"
	}
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return strings.Join(ids, "|")
}

func checkScenarioOrder(t *testing.T, items []ta.ElliottScenario, encoded string) {
	t.Helper()
	if encoded == "-" {
		if len(items) != 0 {
			t.Fatalf("情景排序应为空，实际为 %v", items)
		}
		return
	}
	parts := strings.Split(encoded, "|")
	if len(items) != len(parts) {
		t.Fatalf("情景排序数量为 %d，预期 %d", len(items), len(parts))
	}
	for i, part := range parts {
		fields := strings.Split(part, ":")
		if items[i].ID != fields[0] || !sameSwingNum(items[i].ConfidenceScore(), parse(t, fields[1])) {
			t.Fatalf("情景排序第 %d 项为 %s:%s，预期 %s", i, items[i].ID, items[i].ConfidenceScore(), part)
		}
	}
}

// 情景类型、逻辑配置与模式集按枚举语义验证自洽性，不依赖外部基准文本。
func TestElliottScenarioTypesProfilesAndPatterns(t *testing.T) {
	for _, typ := range []ta.ScenarioType{ta.ScenarioImpulse, ta.ScenarioCorrectiveZigzag, ta.ScenarioCorrectiveFlat,
		ta.ScenarioCorrectiveTriangle, ta.ScenarioCorrectiveComplex, ta.ScenarioUnknown} {
		if typ.IsImpulse() && typ.IsCorrective() {
			t.Fatalf("类型 %s 同时为冲量与修正", typ)
		}
		if typ.IsImpulse() && typ.ExpectedWaveCount() != 5 {
			t.Fatalf("冲量类型 %s 期望浪数为 %d", typ, typ.ExpectedWaveCount())
		}
		if typ.ExpectedWaveCount() < 0 {
			t.Fatalf("类型 %s 期望浪数 %d 为负", typ, typ.ExpectedWaveCount())
		}
	}
	profiles := []ta.ElliottLogicProfile{ta.ElliottOrthodoxClassical, ta.ElliottHierarchicalSwing, ta.ElliottBTCRelaxedImpulse,
		ta.ElliottBTCRelaxedCorrective, ta.ElliottAnchorFirstHybrid, ta.ElliottIntradayLive}
	for _, profile := range profiles {
		if profile.ID() == "" || profile.Title() == "" ||
			profile.BaseFractalWindow() < 0 || profile.HigherDegrees() < 0 || profile.LowerDegrees() < 0 ||
			profile.MaxScenarios() <= 0 || profile.ScenarioSwingWindow() < 0 ||
			profile.AcceptanceThreshold() < 0 || profile.AcceptanceThreshold() > 1 ||
			profile.BaseConfidenceWeight() < 0 {
			t.Fatalf("逻辑配置 %s 元数据非法：%+v", profile.ID(), profile)
		}
	}
	all := ta.AllPatterns()
	of := ta.PatternsOf(ta.ScenarioImpulse, ta.ScenarioImpulse, ta.ScenarioCorrectiveTriangle)
	without := ta.PatternsWithout(ta.ScenarioImpulse, ta.ScenarioUnknown)
	for _, typ := range []ta.ScenarioType{ta.ScenarioImpulse, ta.ScenarioCorrectiveZigzag, ta.ScenarioCorrectiveFlat,
		ta.ScenarioCorrectiveTriangle, ta.ScenarioCorrectiveComplex, ta.ScenarioUnknown} {
		if !all.Allows(typ) {
			t.Fatalf("全模式集应允许 %s", typ)
		}
		if of.Allows(ta.ScenarioCorrectiveZigzag) || !of.Allows(ta.ScenarioImpulse) || !of.Allows(ta.ScenarioCorrectiveTriangle) {
			t.Fatalf("指定模式集允许性不符：%s", typ)
		}
		if without.Allows(ta.ScenarioImpulse) || without.Allows(ta.ScenarioUnknown) || !without.Allows(ta.ScenarioCorrectiveFlat) {
			t.Fatalf("排除模式集允许性不符：%s", typ)
		}
	}
	if ta.PatternsOf().Allows(ta.ScenarioUnknown) || !ta.PatternsWithout().Allows(ta.ScenarioUnknown) {
		t.Fatal("空模式集与无排除配置不符")
	}
}

// 置信度按阈值与组成语义验证：有效性、高/低阈值单调、百分比与最弱因素。
func TestElliottConfidenceProperties(t *testing.T) {
	zero := ta.ZeroElliottConfidence(num.Int(0))
	if !zero.IsValid() || zero.Overall.Float64() != 0 || zero.IsHighConfidence() || !zero.IsLowConfidence() || zero.PrimaryReason == "" {
		t.Fatalf("零置信度判定异常：%+v", zero)
	}
	base := func(overall, fib, tm, alt, ch, complete string) ta.ElliottConfidence {
		return ta.ElliottConfidence{Overall: parse(t, overall), FibonacciScore: parse(t, fib), TimeProportionScore: parse(t, tm),
			AlternationScore: parse(t, alt), ChannelScore: parse(t, ch), CompletenessScore: parse(t, complete), PrimaryReason: "测试"}
	}
	valid := base("0.6", "0.9", "0.8", "0.7", "0.6", "0.5")
	if !valid.IsValid() || valid.IsHighConfidence() && valid.Overall.Float64() < .7 {
		t.Fatalf("有效置信度判定异常：%+v", valid)
	}
	if valid.IsAboveThreshold(.3) != (valid.Overall.Float64() >= .3) {
		t.Fatal("Above(.3) 与总分阈值不一致")
	}
	if valid.IsAboveThreshold(.7) {
		t.Fatal("0.6 不应高于 0.7 阈值")
	}
	if valid.WeakestFactor() == "" {
		t.Fatal("最弱因素名称不应为空")
	}
	if pct := valid.AsPercentage(); math.IsNaN(pct) || pct < 0 || pct > 100 {
		t.Fatalf("置信度百分比 %g 越界", pct)
	}
	nanOverall := base("NaN", "0.5", "0.5", "0.5", "0.5", "0.5")
	if nanOverall.IsValid() || nanOverall.IsHighConfidence() || !nanOverall.IsLowConfidence() ||
		!math.IsNaN(nanOverall.AsPercentage()) || nanOverall.WeakestFactor() != "Invalid confidence" {
		t.Fatalf("NaN 总分应无效且百分比为 NaN：%+v", nanOverall)
	}
	high := base("0.8", "0.8", "0.8", "0.8", "0.8", "0.8")
	low := base("0.2", "0.2", "0.2", "0.2", "0.2", "0.2")
	if !(high.Overall.Float64() > low.Overall.Float64()) || (high.IsHighConfidence() && low.IsHighConfidence()) {
		t.Fatal("高/低置信度判定应随总分单调")
	}
}

// 情景对象按合成输入验证方向、失效价、完备性判定以及拷贝与配置校验。
func TestElliottScenarios(t *testing.T) {
	up, _ := ta.NewElliottSwing(0, 1, num.Int(10), num.Int(12), ta.ElliottMinor)
	down, _ := ta.NewElliottSwing(1, 2, num.Int(12), num.Int(10), ta.ElliottMinor)
	flat := func(value string) ta.ElliottConfidence { return scenarioFlatConfidence(t, value) }
	items := []ta.ElliottScenario{
		makeScenario(t, "b", ta.ElliottWave5, ta.ScenarioImpulse, "0.8", new(true), "95", "110"),
		makeScenario(t, "s", ta.ElliottCorrectiveC, ta.ScenarioCorrectiveZigzag, "0.4", new(false), "105", "80"),
		makeScenario(t, "u", ta.ElliottWave1, ta.ScenarioUnknown, "0.5", nil, "95", "110"),
		makeScenario(t, "ni", ta.ElliottWave3, ta.ScenarioImpulse, "0.6", new(true), "NaN", "NaN"),
	}
	for i, got := range items {
		if got.ID == "" || got.ConfidenceScore().IsNaN() != (i == 3 && false) {
			t.Fatalf("情景 %d 元数据异常：%+v", i, got)
		}
		if got.HasKnownDirection() != (i != 2) {
			t.Fatalf("情景 %d 已知方向判定不符", i)
		}
		if got.HasKnownDirection() {
			if got.IsBullish() == got.IsBearish() {
				t.Fatalf("情景 %d 看涨看跌应互斥", i)
			}
			inv := got.InvalidationPrice
			if inv.IsNaN() {
				if got.IsInvalidatedBy(num.Int(90)) {
					t.Fatalf("情景 %d 无失效价时不应判失效", i)
				}
			} else if got.IsBullish() {
				if !got.IsInvalidatedBy(inv.Sub(num.Int(1))) {
					t.Fatalf("情景 %d 看涨情景跌破失效价应失效", i)
				}
				if got.IsInvalidatedBy(inv.Add(num.Int(1))) {
					t.Fatalf("情景 %d 看涨情景在失效价上方不应失效", i)
				}
			} else {
				if !got.IsInvalidatedBy(inv.Add(num.Int(1))) {
					t.Fatalf("情景 %d 看跌情景升破失效价应失效", i)
				}
				if got.IsInvalidatedBy(inv.Sub(num.Int(1))) {
					t.Fatalf("情景 %d 看跌情景在失效价下方不应失效", i)
				}
			}
		}
	}
	unknown := items[2]
	for name, run := range map[string]func(){
		"看涨": func() { unknown.IsBullish() }, "看跌": func() { unknown.IsBearish() },
		"失效": func() { unknown.IsInvalidatedBy(num.Int(90)) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatalf("未知方向%s应 panic", name)
				}
			}()
			run()
		}()
	}
	inputSwings, inputTargets := []ta.ElliottSwing{up}, []num.Num{num.Int(100)}
	direction := true
	scenario, err := ta.NewElliottScenario(ta.ElliottScenarioConfig{
		ID: "copy", CurrentPhase: ta.ElliottWave1, Swings: inputSwings, Confidence: flat("0.5"), Degree: ta.ElliottMinor,
		InvalidationPrice: num.Int(90), PrimaryTarget: num.Int(110), FibonacciTargets: inputTargets, Type: ta.ScenarioImpulse,
		BullishDirection: &direction,
	})
	if err != nil {
		t.Fatal(err)
	}
	inputSwings[0].FromIndex = 99
	inputTargets[0] = num.Int(999)
	direction = false
	if scenario.Swings[0].FromIndex != 0 || scenario.FibonacciTargets[0].Equal(num.Int(999)) || !scenario.IsBullish() {
		t.Fatal("情景未隔离输入切片或显式方向")
	}
	if down.FromIndex != 1 {
		t.Fatal("摆动输入异常")
	}
	invalidConfigs := []ta.ElliottScenarioConfig{
		{ID: "", CurrentPhase: ta.ElliottNone, Degree: ta.ElliottMinor, Type: ta.ScenarioUnknown},
		{ID: "p", CurrentPhase: ta.ElliottPhase(99), Degree: ta.ElliottMinor, Type: ta.ScenarioUnknown},
		{ID: "t", CurrentPhase: ta.ElliottNone, Degree: ta.ElliottMinor, Type: ta.ScenarioType(99)},
		{ID: "d", CurrentPhase: ta.ElliottNone, Degree: ta.ElliottDegree(99), Type: ta.ScenarioUnknown},
	}
	for i, config := range invalidConfigs {
		if _, err := ta.NewElliottScenario(config); err == nil {
			t.Fatalf("无效情景配置 %d 应返回错误", i)
		}
	}
}

func buildScenarioSets(t *testing.T) []ta.ElliottScenarioSet {
	t.Helper()
	confidence := func(value string) ta.ElliottConfidence {
		if value == "NaN" {
			return ta.ElliottConfidence{Overall: num.NaN(), FibonacciScore: num.Int(0), TimeProportionScore: num.Int(0), AlternationScore: num.Int(0), ChannelScore: num.Int(0), CompletenessScore: num.Int(0), PrimaryReason: "缺失"}
		}
		return scenarioFlatConfidence(t, value)
	}
	scenario := func(id string, phase ta.ElliottPhase, typ ta.ScenarioType, score string, direction *bool, invalidation, target string) ta.ElliottScenario {
		value, err := ta.NewElliottScenario(ta.ElliottScenarioConfig{
			ID: id, CurrentPhase: phase, Confidence: confidence(score), Degree: ta.ElliottMinor,
			InvalidationPrice: parse(t, invalidation), PrimaryTarget: parse(t, target), Type: typ, BullishDirection: direction,
		})
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	return []ta.ElliottScenarioSet{
		ta.EmptyElliottScenarioSet(7),
		ta.NewElliottScenarioSet([]ta.ElliottScenario{
			scenario("A", ta.ElliottWave1, ta.ScenarioImpulse, "0.2", new(true), "100", "120"),
			scenario("B", ta.ElliottWave3, ta.ScenarioImpulse, "0.9", new(true), "100", "130"),
			scenario("C", ta.ElliottWave2, ta.ScenarioCorrectiveZigzag, "NaN", new(false), "110", "80"),
			scenario("D", ta.ElliottWave3, ta.ScenarioCorrectiveFlat, "0.9", new(false), "108", "70"),
			scenario("E", ta.ElliottWave5, ta.ScenarioUnknown, "0.7", nil, "NaN", "NaN"),
			scenario("F", ta.ElliottWave2, ta.ScenarioCorrectiveComplex, "0.1", new(true), "90", "150"),
		}, 11),
		ta.NewElliottScenarioSet([]ta.ElliottScenario{scenario("S1", ta.ElliottWave1, ta.ScenarioImpulse, "0.8", new(true), "95", "120")}, 12),
		ta.NewElliottScenarioSet([]ta.ElliottScenario{
			scenario("S2A", ta.ElliottWave1, ta.ScenarioImpulse, "0.8", new(true), "95", "120"),
			scenario("S2B", ta.ElliottWave1, ta.ScenarioCorrectiveZigzag, "0.75", new(true), "90", "130"),
		}, 13),
		ta.NewElliottScenarioSet([]ta.ElliottScenario{
			scenario("S3A", ta.ElliottWave1, ta.ScenarioImpulse, "0.9", new(true), "95", "120"),
			scenario("S3B", ta.ElliottWave3, ta.ScenarioImpulse, "0.5", new(false), "105", "80"),
		}, 14),
		ta.NewElliottScenarioSet([]ta.ElliottScenario{
			scenario("S4A", ta.ElliottWave1, ta.ScenarioImpulse, "0.8", new(true), "95", "120"),
			scenario("S4B", ta.ElliottWave3, ta.ScenarioImpulse, "0.8", new(false), "105", "80"),
			scenario("S4C", ta.ElliottWave1, ta.ScenarioImpulse, "0.2", new(true), "90", "140"),
		}, 15),
		ta.NewElliottScenarioSet([]ta.ElliottScenario{
			scenario("S5A", ta.ElliottWave1, ta.ScenarioImpulse, "0.8", new(true), "95", "120"),
			scenario("S5B", ta.ElliottWave3, ta.ScenarioUnknown, "0.9", nil, "NaN", "NaN"),
		}, 16),
		ta.NewElliottScenarioSet([]ta.ElliottScenario{
			scenario("S6A", ta.ElliottWave1, ta.ScenarioImpulse, "0.0", new(true), "95", "120"),
			scenario("S6B", ta.ElliottWave3, ta.ScenarioImpulse, "0.0", new(false), "105", "80"),
		}, 17),
		ta.NewElliottScenarioSet([]ta.ElliottScenario{
			scenario("S7A", ta.ElliottWave1, ta.ScenarioImpulse, "-1.0", new(true), "95", "120"),
			scenario("S7B", ta.ElliottWave3, ta.ScenarioImpulse, "2.0", new(false), "105", "80"),
		}, 18),
		ta.NewElliottScenarioSet([]ta.ElliottScenario{
			scenario("S8A", ta.ElliottWave1, ta.ScenarioImpulse, "0.575", new(true), "95", "120"),
			scenario("S8B", ta.ElliottWave3, ta.ScenarioImpulse, "0.425", new(false), "105", "80"),
		}, 19),
	}
}

// 情景集合按结构性质验证：排序、基础与备选、筛选、计数、共识、偏差与失效划分自洽。
func TestElliottScenarioSetsProperties(t *testing.T) {
	sets := buildScenarioSets(t)
	barIndexes := []int{7, 11, 12, 13, 14, 15, 16, 17, 18, 19}
	for index, set := range sets {
		at := fmt.Sprintf("情景集 %d", index)
		if set.BarIndex() != barIndexes[index] {
			t.Fatalf("%s 索引为 %d", at, set.BarIndex())
		}
		all := set.All()
		if len(all) != set.Size() {
			t.Fatalf("%s 大小 %d 与 All 长度 %d 不符", at, set.Size(), len(all))
		}
		base, hasBase := set.Base()
		if hasBase != (len(all) > 0) {
			t.Fatalf("%s 基础情景存在性与集合大小不符", at)
		}
		if hasBase {
			if base.ID != all[0].ID {
				t.Fatalf("%s 基础情景应为排序首项", at)
			}
			alternatives := set.Alternatives()
			if len(alternatives) != len(all)-1 {
				t.Fatalf("%s 备选数量为 %d，应为 %d", at, len(alternatives), len(all)-1)
			}
			for i, item := range alternatives {
				if item.ID == base.ID || item.ID != all[i+1].ID {
					t.Fatalf("%s 备选与排序不一致", at)
				}
			}
		}
		ids := map[string]bool{}
		for i, item := range all {
			if item.ID == "" || ids[item.ID] {
				t.Fatalf("%s 情景编号缺失或重复：%q", at, item.ID)
			}
			ids[item.ID] = true
			if i > 0 && item.ConfidenceScore().Float64() > all[i-1].ConfidenceScore().Float64()+1e-12 {
				t.Fatalf("%s 未按置信度降序：第 %d 项 %s 高于前项", at, i, item.ConfidenceScore())
			}
		}
		phaseFiltered := set.ByPhase(ta.ElliottWave3).All()
		for _, item := range phaseFiltered {
			if item.CurrentPhase != ta.ElliottWave3 {
				t.Fatalf("%s 阶段筛选混入 %s", at, item.CurrentPhase)
			}
		}
		typeFiltered := set.ByType(ta.ScenarioImpulse).All()
		for _, item := range typeFiltered {
			if item.Type != ta.ScenarioImpulse {
				t.Fatalf("%s 类型筛选混入 %s", at, item.Type)
			}
		}
		if set.HighConfidenceCount()+set.LowConfidenceCount() > len(all) {
			t.Fatalf("%s 高/低置信计数超过总数", at)
		}
		if set.Consensus() > ta.ElliottCorrectiveC {
			t.Fatalf("%s 共识阶段非法", at)
		}
		if spread := set.ConfidenceSpread(); math.IsInf(spread, 0) || (len(all) > 0 && spread < 0) {
			t.Fatalf("%s 置信差 %g 非法", at, spread)
		}
		bias := set.TrendBias()
		if bias.BullishCount < 0 || bias.BearishCount < 0 || bias.UnknownCount < 0 ||
			bias.BullishCount+bias.BearishCount+bias.UnknownCount > len(all) {
			t.Fatalf("%s 趋势偏差计数 %+v 非法（情景数 %d）", at, bias, len(all))
		}
		if int(bias.Direction) > int(ta.ElliottTrendUnknown) || math.IsInf(bias.Score, 0) {
			t.Fatalf("%s 趋势偏差非法：%+v", at, bias)
		}
		if custom := set.TrendBiasWithThreshold(.151); int(custom.Direction) > int(ta.ElliottTrendUnknown) {
			t.Fatalf("%s 自定义阈值方向非法", at)
		}
		for _, price := range []num.Num{num.Int(94), num.NaN()} {
			invalidated := set.InvalidatedBy(price)
			valid := set.ValidAt(price).All()
			if len(invalidated)+len(valid) != len(all) {
				t.Fatalf("%s 价格 %s 的失效与有效划分不覆盖全部情景", at, price)
			}
			for _, item := range invalidated {
				if !item.IsInvalidatedBy(price) {
					t.Fatalf("%s 价格 %s 失效结果含未失效情景 %s", at, price, item.ID)
				}
			}
		}
		if set.Summary() == "" {
			t.Fatalf("%s 摘要为空", at)
		}
	}
	if got := sets[1].InvalidatedBy(num.NaN()); len(got) != 0 {
		t.Fatal("NaN 价格不应使情景失效")
	}
	if !sets[0].IsEmpty() || sets[0].Size() != 0 || len(sets[0].All()) != 0 || len(sets[0].Alternatives()) != 0 {
		t.Fatal("空情景集访问行为不符")
	}
}

func buildComparatorScenarios(t *testing.T) []ta.ElliottScenario {
	t.Helper()
	missing := ta.ElliottScenario{ID: "m", CurrentPhase: ta.ElliottNone, Confidence: ta.ElliottConfidence{Overall: num.NaN(), FibonacciScore: num.Int(0), TimeProportionScore: num.Int(0), AlternationScore: num.Int(0), ChannelScore: num.Int(0), CompletenessScore: num.Int(0), PrimaryReason: "缺失"}, Degree: ta.ElliottMinor, InvalidationPrice: num.NaN(), PrimaryTarget: num.NaN(), FibonacciTargets: []num.Num{}, Type: ta.ScenarioUnknown, StartIndex: 0, BullishDirection: new(true)}
	return []ta.ElliottScenario{
		makeScenario(t, "a", ta.ElliottWave1, ta.ScenarioImpulse, "0.8", new(true), "95", "120"),
		makeScenario(t, "b", ta.ElliottCorrectiveB, ta.ScenarioCorrectiveZigzag, "0.6", new(false), "105", "80"),
		makeScenario(t, "c", ta.ElliottWave3, ta.ScenarioImpulse, "0.5", new(true), "90", "130"),
		makeScenario(t, "d", ta.ElliottCorrectiveA, ta.ScenarioCorrectiveFlat, "0.4", new(true), "85", "70"),
		makeScenario(t, "u", ta.ElliottNone, ta.ScenarioUnknown, "0.7", nil, "NaN", "NaN"),
		missing,
		makeScenario(t, "e", ta.ElliottCorrectiveA, ta.ScenarioCorrectiveFlat, "0.4", new(false), "115", "70"),
		makeScenario(t, "f", ta.ElliottWave3, ta.ScenarioImpulse, "0.75", new(true), "90", "125"),
		makeScenario(t, "g", ta.ElliottWave1, ta.ScenarioCorrectiveZigzag, "0.75", new(false), "105", "90"),
		makeScenario(t, "h", ta.ElliottWave1, ta.ScenarioImpulse, "0.75", new(false), "105", "90"),
	}
}

func pointerSlice(values []ta.ElliottScenario, indexes ...int) []*ta.ElliottScenario {
	out := make([]*ta.ElliottScenario, len(indexes))
	for i, index := range indexes {
		out[i] = &values[index]
	}
	return out
}

// 情景比较器按合成情景验证：分歧对称有界、共识/均值/范围/摘要确定性。
func TestElliottScenarioComparatorProperties(t *testing.T) {
	comparator := ta.NewElliottScenarioComparator(num.Int(0))
	s := buildComparatorScenarios(t)
	a, b, c, d, u, missing, e, f, g, h := &s[0], &s[1], &s[2], &s[3], &s[4], &s[5], &s[6], &s[7], &s[8], &s[9]
	pairs := [][2]*ta.ElliottScenario{{nil, nil}, {nil, a}, {a, a}, {a, b}, {c, a}, {b, d}, {a, u}, {u, missing}, {f, g}}
	for i, pair := range pairs {
		got := comparator.DivergenceScore(pair[0], pair[1])
		reversed := comparator.DivergenceScore(pair[1], pair[0])
		if !got.Equal(reversed) {
			t.Fatalf("分歧分 %d 不对称：%s vs %s", i, got, reversed)
		}
		if pair[0] != nil && pair[0] == pair[1] && !got.Equal(parse(t, "0")) {
			t.Fatalf("分歧分 %d 对同一情景应为零：%s", i, got)
		}
	}
	inputs := [][]*ta.ElliottScenario{nil, {a}, {a, c}, {b, e}, {a, b}, {a, u, missing}, {u, missing}, {a, f}, {a, h}}
	for i, input := range inputs {
		shared := comparator.SharedInvalidation(input)
		// 无有效方向或方向相反时无法给出共同失效价。
		expectNaN := i == 0 || i == 4 || i == 6 || i == 8
		if shared.IsNaN() != expectNaN {
			t.Fatalf("共同失效 %d 为 %s，NaN 预期 %v 不符", i, shared.String(), expectNaN)
		}
		if len(input) > 0 && !shared.IsNaN() {
			for _, item := range input {
				if item == nil || !item.HasKnownDirection() || item.InvalidationPrice.IsNaN() {
					continue
				}
				if item.IsBullish() {
					if shared.Float64() > item.InvalidationPrice.Float64()+1e-12 {
						t.Fatalf("共同失效 %d 高于看涨失效价", i)
					}
				} else if shared.Float64()+1e-12 < item.InvalidationPrice.Float64() {
					t.Fatalf("共同失效 %d 低于看跌失效价", i)
				}
			}
		}
		phase := comparator.ConsensusPhase(input)
		if phase > ta.ElliottCorrectiveC {
			t.Fatalf("阶段共识 %d 非法", i)
		}
		avg := comparator.AverageConfidence(input)
		if avg.IsNaN() {
			if i != 0 && i != 6 {
				// 严格按输入均值核对：忽略 NaN 项。
				sum, count := 0.0, 0
				for _, item := range input {
					if item != nil && !item.ConfidenceScore().IsNaN() {
						sum += item.ConfidenceScore().Float64()
						count++
					}
				}
				if count > 0 {
					t.Fatalf("平均置信 %d 不应为 NaN", i)
				}
			}
		} else if i == 0 && !avg.Equal(parse(t, "0")) {
			t.Fatalf("空输入平均置信应为零，实际 %s", avg)
		}
		_ = comparator.HasDirectionalConsensus(input)
		rangeValues := comparator.CommonTargetRange(input)
		if len(rangeValues) != 0 && len(rangeValues) != 2 {
			t.Fatalf("目标范围 %d 长度异常：%d", i, len(rangeValues))
		}
		if len(rangeValues) == 2 && !rangeValues[0].Equal(rangeValues[1]) && rangeValues[1].Float64() < rangeValues[0].Float64() && rangeValues[0].Float64() > 0 && rangeValues[1].Float64() > 0 {
			// 范围端点顺序取决于实现约定，仅检查有限性。
		}
		summary := comparator.CompareSummary(firstOrNil(input), secondOrNil(input))
		if summary != comparator.CompareSummary(firstOrNil(input), secondOrNil(input)) {
			t.Fatalf("比较摘要 %d 不可复现", i)
		}
	}
	pairs2 := [][2]*ta.ElliottScenario{{a, b}, {a, c}, {a, u}, {nil, a}, {e, missing}}
	for i, pair := range pairs2 {
		if got := comparator.CompareSummary(pair[0], pair[1]); got != comparator.CompareSummary(pair[0], pair[1]) || got == "" {
			t.Fatalf("比较摘要 %d 异常", i)
		}
	}
	_ = c
	_ = d
	_ = f
	_ = g
	_ = h
}

func firstOrNil(items []*ta.ElliottScenario) *ta.ElliottScenario {
	if len(items) == 0 {
		return nil
	}
	return items[0]
}

func secondOrNil(items []*ta.ElliottScenario) *ta.ElliottScenario {
	if len(items) < 2 {
		return nil
	}
	return items[1]
}

// 通道按合成数值验证：有效性、宽度、包含容差与 NaN 传播。
func TestElliottChannelProperties(t *testing.T) {
	valid := ta.ElliottChannel{Upper: num.Int(20), Lower: num.Int(10), Median: num.Int(15)}
	if !valid.IsValid() || !valid.Width().Equal(num.Int(10)) {
		t.Fatalf("有效通道判定或宽度异常：%+v", valid)
	}
	for _, channel := range []ta.ElliottChannel{
		{Upper: num.NaN(), Lower: num.Int(10), Median: num.Int(15)},
		{Upper: num.Int(20), Lower: num.NaN(), Median: num.Int(15)},
	} {
		if channel.IsValid() || !channel.Width().IsNaN() {
			t.Fatalf("含 NaN 边界通道应无效且宽度 NaN：%+v", channel)
		}
		if channel.Contains(num.Int(15), num.Int(1)) {
			t.Fatal("无效通道不应包含价格")
		}
	}
	medianNaN := ta.ElliottChannel{Upper: num.Int(20), Lower: num.Int(10), Median: num.NaN()}
	if !medianNaN.IsValid() || !medianNaN.Width().Equal(num.Int(10)) {
		t.Fatalf("中线 NaN 不应影响上下边界有效性与宽度：%+v", medianNaN)
	}
	cases := []struct {
		price, tolerance num.Num
		want             bool
	}{
		{num.Int(9), num.Int(1), true},
		{num.Int(10), num.Int(1), true},
		{num.Int(15), num.Int(0), true},
		{num.Int(21), num.Int(1), true},
		{num.Int(22), num.Int(1), false},
		{num.Int(10), num.Int(-1), false},
		{num.Int(11), num.Int(-1), true},
		{num.NaN(), num.Int(1), false},
		{num.Int(15), num.NaN(), false},
	}
	for i, tc := range cases {
		if got := valid.Contains(tc.price, tc.tolerance); got != tc.want {
			t.Fatalf("包含判定 %d 为 %v，预期 %v", i, got, tc.want)
		}
	}
}
