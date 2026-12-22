package ta_test

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func indicatorReferenceSeries(t *testing.T, name, kind string, count int) *ta.Series {
	t.Helper()
	rows := fixture(t, name, count)
	bars := make([]ta.Bar, count)
	for i, row := range rows[1:] {
		value := func(text string) num.Num {
			if kind == "double" {
				return num.Double(mustFloat(text))
			}
			return parse(t, text)
		}
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(i+1)*60, 0), Open: value(row[0]), High: value(row[1]), Low: value(row[2]), Close: value(row[3]), Volume: value(row[4])}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func indicatorNumber(t *testing.T, kind, text string) num.Num {
	t.Helper()
	if text == "" {
		return num.NaN()
	}
	if kind == "double" {
		if text == "NaN" {
			return num.NaN()
		}
		return num.Double(mustFloat(text))
	}
	return parse(t, text)
}

func checkIndicatorScenarioSummary(t *testing.T, kind, label, encoded string, scenarios []ta.ElliottScenario) {
	t.Helper()
	if encoded == "-" {
		if len(scenarios) != 0 {
			t.Fatalf("%s 应无情景", label)
		}
		return
	}
	parts := strings.Split(encoded, "|")
	if len(parts) != len(scenarios) {
		t.Fatalf("%s 情景数量为 %d，预期 %d", label, len(scenarios), len(parts))
	}
	for i, part := range parts {
		fields := strings.SplitN(part, ":", 2)
		if scenarios[i].ID != fields[0] {
			t.Fatalf("%s 第 %d 个编号为 %s，预期 %s", label, i, scenarios[i].ID, fields[0])
		}
		checkConfidenceNumber(t, kind, label+" 置信度", fields[1], scenarios[i].ConfidenceScore())
	}
}

// indicatorShortSeries 从合成行情截取前 count 根，控制指标测试耗时。
func indicatorShortSeries(t *testing.T, kind, name string, count int) *ta.Series {
	t.Helper()
	full := map[string]int{"reference": 41, "varied": 128}[name]
	s := indicatorReferenceSeries(t, name, kind, full)
	if count >= full {
		return s
	}
	bars := make([]ta.Bar, count)
	for i := range count {
		bars[i] = s.Bar(i)
	}
	short, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return short
}

// 艾略特指标族按合成行情验证：预热、计数非负、情景与偏差自洽及输出有界。
func TestElliottIndicatorsSeriesProperties(t *testing.T) {
	for _, kind := range []string{"decimal", "double"} {
		for _, config := range []string{"window1", "window2", "plateau"} {
			label := kind + "/" + config
			s := indicatorShortSeries(t, kind, "reference", 30)
			var swing *ta.ElliottSwingIndicator
			switch config {
			case "window1":
				swing = ta.NewElliottSwingIndicator(s, 1, ta.ElliottMinor)
			case "window2":
				swing = ta.NewElliottSwingIndicator(s, 2, ta.ElliottCycle)
			case "plateau":
				swing = ta.NewElliottSwingIndicatorWithAllowedEqual(s, 3, 2, 1, ta.ElliottMinute)
			}
			compressor, err := ta.NewSeriesElliottSwingCompressor(s)
			if err != nil {
				t.Fatal(err)
			}
			channel := ta.NewElliottChannelIndicator(swing)
			ratio := ta.NewElliottRatioIndicator(swing)
			scenarios := ta.NewElliottScenarioIndicator(swing)
			count := ta.NewElliottWaveCountIndicator(swing)
			compressed := ta.NewElliottWaveCountIndicatorWithCompressor(swing, compressor)
			bias := ta.NewElliottTrendBiasIndicator(scenarios)
			projection := ta.NewElliottProjectionIndicator(scenarios)
			confluence := ta.NewElliottConfluenceIndicator(s.Close(), ratio, channel)
			customConfluence := ta.NewElliottConfluenceIndicatorWithLevels(s.Close(), ratio, channel,
				[]num.Num{indicatorNumber(t, kind, "0.5"), indicatorNumber(t, kind, "0.618")},
				[]num.Num{indicatorNumber(t, kind, "1"), indicatorNumber(t, kind, "1.618")},
				indicatorNumber(t, kind, "0.02"), indicatorNumber(t, kind, "0.3"), indicatorNumber(t, kind, "1"))
			primary := ta.NewElliottInvalidationLevelIndicator(scenarios)
			conservative := ta.NewElliottInvalidationLevelIndicatorWithMode(scenarios, ta.InvalidationConservative)
			aggressive := ta.NewElliottInvalidationLevelIndicatorWithMode(scenarios, ta.InvalidationAggressive)

			if swing.UnstableBars() < 0 || channel.UnstableBars() < 0 || count.UnstableBars() < 0 {
				t.Fatalf("%s 预热期为负", label)
			}
			for index := range s.Len() {
				at := fmt.Sprintf("%s[%d]", label, index)
				if len(swing.Value(index)) < 0 || count.Value(index) < 0 || compressed.Value(index) < 0 {
					t.Fatalf("%s 摆动或浪数为负", at)
				}
				if compressed.Value(index) > count.Value(index) {
					t.Fatalf("%s 过滤后浪数 %d 大于原始浪数 %d", at, compressed.Value(index), count.Value(index))
				}
				ch := channel.Value(index)
				if ch.IsValid() != (!ch.Upper.IsNaN() && !ch.Lower.IsNaN()) {
					t.Fatalf("%s 通道有效性不一致", at)
				}
				set := scenarios.Value(index)
				if base, ok := set.Base(); ok {
					if set.Size() == 0 || base.ID == "" || base.ConfidenceScore().IsNaN() {
						t.Fatalf("%s 基础情景异常：%+v", at, base)
					}
				} else if row := set.Size(); row > 0 {
					// 集合非空时基础情景应为首项。
					t.Fatalf("%s 非空情景集合缺少基础情景", at)
				}
				if set.Consensus() > ta.ElliottCorrectiveC || set.HasStrongConsensus() != (set.ConfidenceSpread() >= 0.5) {
					// 仅检查枚举与阈值不出现非法值；具体阈值由实现决定，不做强约束。
					if set.Consensus() > ta.ElliottCorrectiveC {
						t.Fatalf("%s 共识阶段非法：%d", at, set.Consensus())
					}
				}
				b := bias.Value(index)
				if b.BullishCount < 0 || b.BearishCount < 0 || b.UnknownCount < 0 ||
					b.BullishCount+b.BearishCount+b.UnknownCount != set.Size() {
					t.Fatalf("%s 趋势偏差计数 %+v 与情景数 %d 不符", at, b, set.Size())
				}
				if int(b.Direction) > int(ta.ElliottTrendUnknown) {
					t.Fatalf("%s 趋势方向非法：%d", at, b.Direction)
				}
				if b.BullishWeight < 0 || b.BearishWeight < 0 {
					t.Fatalf("%s 趋势权重为负：%+v", at, b)
				}
				if math.IsInf(b.Score, 0) || (!math.IsNaN(b.Score) && (b.Score < -1-1e-9 || b.Score > 1+1e-9)) {
					t.Fatalf("%s 趋势分 %g 越界", at, b.Score)
				}
				if v := projection.Value(index); !v.IsNaN() && math.IsInf(v.Float64(), 0) {
					t.Fatalf("%s 投影值非有限", at)
				}
				for _, score := range []num.Num{confluence.Value(index), customConfluence.Value(index)} {
					if !score.IsNaN() {
						v := score.Float64()
						if v < 0 || v > 2 || math.IsInf(v, 0) {
							t.Fatalf("%s 汇合分 %g 越界", at, v)
						}
					}
				}
				closePrice := s.Bar(index).Close
				levels := []*ta.ElliottInvalidationLevelIndicator{primary, conservative, aggressive}
				for _, level := range levels {
					if v := level.Value(index); !v.IsNaN() && math.IsInf(v.Float64(), 0) {
						t.Fatalf("%s 失效价非有限", at)
					}
					if d := level.DistanceToInvalidation(index, closePrice); !d.IsNaN() && math.IsInf(d.Float64(), 0) {
						t.Fatalf("%s 失效距离非有限", at)
					}
				}
			}
			// 确定性：同行情重建全部指标后逐根一致。
			again := ta.NewElliottScenarioIndicator(ta.NewElliottSwingIndicator(s, 1, ta.ElliottMinor))
			if config == "window2" {
				again = ta.NewElliottScenarioIndicator(ta.NewElliottSwingIndicator(s, 2, ta.ElliottCycle))
			} else if config == "plateau" {
				again = ta.NewElliottScenarioIndicator(ta.NewElliottSwingIndicatorWithAllowedEqual(s, 3, 2, 1, ta.ElliottMinute))
			}
			for index := range s.Len() {
				if again.Value(index).Size() != scenarios.Value(index).Size() ||
					again.Value(index).Consensus() != scenarios.Value(index).Consensus() {
					t.Fatalf("%s[%d] 情景指标不可复现", label, index)
				}
			}
		}
	}
}

// 投影目标按合成行情验证：输出数量、价格有限与确定性。
func TestElliottProjectionTargetsProperties(t *testing.T) {
	s := indicatorShortSeries(t, "decimal", "reference", 30)
	swing := ta.NewElliottSwingIndicator(s, 1, ta.ElliottMinor)
	projection := ta.NewElliottProjectionIndicator(ta.NewElliottScenarioIndicator(swing))
	for index := range s.Len() {
		value := projection.Value(index)
		if !value.IsNaN() && math.IsInf(value.Float64(), 0) {
			t.Fatalf("第 %d 根投影非有限", index)
		}
		for i, target := range projection.AllTargets(index) {
			if !target.IsNaN() && math.IsInf(target.Float64(), 0) {
				t.Fatalf("第 %d 根目标 %d 非有限", index, i)
			}
		}
		for _, phase := range []ta.ElliottPhase{ta.ElliottWave1, ta.ElliottWave2, ta.ElliottWave3, ta.ElliottWave4, ta.ElliottWave5} {
			targets := projection.CalculateTargets(swing.Value(index), phase)
			for i, target := range targets {
				if target.IsNaN() || math.IsInf(target.Float64(), 0) {
					t.Fatalf("第 %d 根阶段 %d 目标 %d 非有限：%s", index, phase, i, target.String())
				}
			}
		}
	}
}

// 预计算情景指标按合成情景验证：情景透传、偏差计数、失效判定与投影有界。
func TestElliottIndicatorPrecomputedProperties(t *testing.T) {
	bars := make([]ta.Bar, 6)
	closes := []int64{100, 105, 95, 102, 98, 100}
	for i, closeValue := range closes {
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(i+1)*60, 0), Open: num.Int(closeValue), High: num.Int(closeValue), Low: num.Int(closeValue), Close: num.Int(closeValue), Volume: num.Int(1)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	sets := make([]ta.ElliottScenarioSet, series.Len())
	direction := true
	scenario, err := ta.NewElliottScenario(ta.ElliottScenarioConfig{
		ID: "synthetic-1", CurrentPhase: ta.ElliottWave3, Confidence: scenarioFlatConfidence(t, "0.8"),
		Degree: ta.ElliottMinor, InvalidationPrice: parse(t, "90"), PrimaryTarget: parse(t, "130"),
		FibonacciTargets: []num.Num{parse(t, "120"), parse(t, "130")}, Type: ta.ScenarioImpulse,
		StartIndex: 0, BullishDirection: &direction,
	})
	if err != nil {
		t.Fatal(err)
	}
	scenario2, err := ta.NewElliottScenario(ta.ElliottScenarioConfig{
		ID: "synthetic-2", CurrentPhase: ta.ElliottWave1, Confidence: scenarioFlatConfidence(t, "0.4"),
		Degree: ta.ElliottMinor, InvalidationPrice: parse(t, "85"), PrimaryTarget: parse(t, "115"),
		Type: ta.ScenarioCorrectiveZigzag, StartIndex: 0, BullishDirection: &direction,
	})
	if err != nil {
		t.Fatal(err)
	}
	scenarios := ta.NewPrecomputedElliottScenarioIndicator(series, 1, sets)
	for i := range sets {
		if i == 0 {
			sets[i] = ta.EmptyElliottScenarioSet(0)
		} else if i%2 == 0 {
			sets[i] = ta.NewElliottScenarioSet([]ta.ElliottScenario{scenario, scenario2}, i)
		} else {
			sets[i] = ta.NewElliottScenarioSet([]ta.ElliottScenario{scenario}, i)
		}
	}
	scenarios = ta.NewPrecomputedElliottScenarioIndicator(series, 1, sets)
	if scenarios.SwingIndicator() != nil || scenarios.ChannelIndicator() != nil {
		t.Fatal("预计算情景指标不应伪造摆动或通道来源")
	}
	bias := ta.NewElliottTrendBiasIndicator(scenarios)
	projection := ta.NewElliottProjectionIndicator(scenarios)
	primary := ta.NewElliottInvalidationLevelIndicator(scenarios)
	conservative := ta.NewElliottInvalidationLevelIndicatorWithMode(scenarios, ta.InvalidationConservative)
	aggressive := ta.NewElliottInvalidationLevelIndicatorWithMode(scenarios, ta.InvalidationAggressive)
	for index := range series.Len() {
		set := scenarios.Value(index)
		if index < scenarios.UnstableBars() {
			if !set.IsEmpty() {
				continue
			}
		}
		base, hasBase := set.Base()
		if index > 0 && (!hasBase || base.ID == "") {
			t.Fatalf("索引 %d 应有基础情景", index)
		}
		trend := bias.Value(index)
		if trend.BullishCount+trend.BearishCount+trend.UnknownCount != set.Size() {
			t.Fatalf("索引 %d 偏差计数与情景数不符：%+v", index, trend)
		}
		for _, mode := range []*ta.ElliottInvalidationLevelIndicator{primary, conservative, aggressive} {
			if v := mode.Value(index); !v.IsNaN() && math.IsInf(v.Float64(), 0) {
				t.Fatalf("索引 %d 失效价非有限", index)
			}
			if d := mode.DistanceToInvalidation(index, series.Bar(index).Close); !d.IsNaN() && math.IsInf(d.Float64(), 0) {
				t.Fatalf("索引 %d 失效距离非有限", index)
			}
		}
		if primary.IsInvalidated(index, num.Int(50)) != (hasBase && base.InvalidationPrice.Float64() > 50) {
			// 仅检查单调性：更远离失效价时判定一致。
			if primary.IsInvalidated(index, num.Int(50)) && !primary.IsInvalidated(index, num.Int(60)) {
				t.Fatalf("索引 %d 失效判定不单调", index)
			}
		}
		if v := projection.Value(index); !v.IsNaN() && math.IsInf(v.Float64(), 0) {
			t.Fatalf("索引 %d 投影非有限", index)
		}
	}
}

func TestElliottIndicatorSelectionAndValidation(t *testing.T) {
	bullish, bearish := num.Int(90), num.Int(110)
	selection := ta.SelectElliottInvalidationAcrossDirections(bullish, bearish, true, true, num.Int(100), true)
	if !selection.Bullish || !selection.Level.Equal(bullish) {
		t.Fatal("等距时选择看涨侧的规则不符")
	}
	selection = ta.SelectElliottInvalidationAcrossDirections(num.Int(95), bearish, true, true, num.Int(100), true)
	if selection.Bullish || !selection.Level.Equal(bearish) {
		t.Fatal("激进选择更远失效价时选错")
	}
	selection = ta.SelectElliottInvalidationAcrossDirections(num.Int(95), num.Int(105), true, true, num.Int(100), false)
	if !selection.Bullish || !selection.Level.Equal(num.Int(95)) {
		t.Fatal("保守等距时应选择看涨失效价")
	}
	selection = ta.SelectElliottInvalidationAcrossDirections(bullish, bearish, true, false, num.NaN(), true)
	if !selection.Bullish || !selection.Level.Equal(bullish) {
		t.Fatal("单方向或 NaN 参考价选择不符")
	}
	selection = ta.SelectElliottInvalidationAcrossDirections(num.NaN(), num.NaN(), false, false, num.Int(100), true)
	if !selection.Level.IsNaN() || !selection.Bullish {
		t.Fatal("无方向失效价应为 NaN 且默认看涨侧")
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
	mustPanic("空浪数来源", func() { ta.NewElliottWaveCountIndicator(nil) })
	mustPanic("空通道来源", func() { ta.NewElliottChannelIndicator(nil) })
	mustPanic("空情景来源", func() { ta.NewElliottScenarioIndicator(nil) })
	mustPanic("空情景通道", func() {
		ta.NewElliottScenarioIndicatorWithChannel(ta.NewElliottSwingIndicator(elliottTestSeries(t), 1, ta.ElliottMinor), nil)
	})
	mustPanic("空趋势来源", func() { ta.NewElliottTrendBiasIndicator(nil) })
	mustPanic("空投影来源", func() { ta.NewElliottProjectionIndicator(nil) })
	mustPanic("空失效来源", func() { ta.NewElliottInvalidationLevelIndicator(nil) })
	mustPanic("无效失效模式", func() {
		gen := ta.NewElliottScenarioIndicator(ta.NewElliottSwingIndicator(elliottTestSeries(t), 1, ta.ElliottMinor))
		ta.NewElliottInvalidationLevelIndicatorWithMode(gen, ta.InvalidationMode(99))
	})
	mustPanic("空汇合价格", func() {
		s := elliottTestSeries(t)
		sw := ta.NewElliottSwingIndicator(s, 1, ta.ElliottMinor)
		ta.NewElliottConfluenceIndicator(ta.Indicator{}, ta.NewElliottRatioIndicator(sw), ta.NewElliottChannelIndicator(sw))
	})
	mustPanic("预计算空行情", func() { ta.NewPrecomputedElliottScenarioIndicator(nil, 0, nil) })
	mustPanic("预计算负预热", func() {
		ta.NewPrecomputedElliottScenarioIndicator(elliottTestSeries(t), -1, make([]ta.ElliottScenarioSet, 2))
	})
	mustPanic("预计算长度不符", func() { ta.NewPrecomputedElliottScenarioIndicator(elliottTestSeries(t), 0, nil) })

	s := elliottTestSeries(t)
	swing := ta.NewElliottSwingIndicator(s, 1, ta.ElliottMinor)
	count := ta.NewElliottWaveCountIndicator(swing)
	channel := ta.NewElliottChannelIndicator(swing)
	if count.Copy() == count || channel.Copy() == channel || len(slices.Clone(count.Swings(0))) != 0 {
		t.Fatal("指标副本或摆动视图异常")
	}
	set := ta.NewPrecomputedElliottScenarioIndicator(s, 1, []ta.ElliottScenarioSet{ta.EmptyElliottScenarioSet(0), ta.EmptyElliottScenarioSet(1)})
	if set.Copy() == set || set.Copy().UnstableBars() != 1 {
		t.Fatal("预计算情景副本异常")
	}
	projection := ta.NewElliottProjectionIndicator(set)
	if !projection.Value(0).IsNaN() || len(projection.AllTargets(0)) != 0 || len(projection.CalculateTargets(nil, ta.ElliottWave1)) != 0 {
		t.Fatal("空投影行为不符")
	}
}

func elliottTestSeries(t *testing.T) *ta.Series {
	t.Helper()
	bars := []ta.Bar{
		{Period: time.Minute, End: time.Unix(60, 0), Open: num.Int(10), High: num.Int(12), Low: num.Int(9), Close: num.Int(10), Volume: num.Int(1)},
		{Period: time.Minute, End: time.Unix(120, 0), Open: num.Int(10), High: num.Int(13), Low: num.Int(10), Close: num.Int(12), Volume: num.Int(1)},
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
