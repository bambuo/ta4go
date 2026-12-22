package ta_test

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func buildFacadeForReference(t *testing.T, kind, seriesName, config string, count int) (*ta.ElliottWaveFacade, *ta.Series) {
	t.Helper()
	full := map[string]int{"reference": 41, "varied": 128}[seriesName]
	s := indicatorReferenceSeries(t, seriesName, kind, full)
	if count < full {
		bars := make([]ta.Bar, count)
		for i := range count {
			bars[i] = s.Bar(i)
		}
		var err error
		s, err = ta.NewSeries(bars)
		if err != nil {
			t.Fatal(err)
		}
	}
	switch config {
	case "fractal1":
		return ta.NewElliottWaveFacadeFractal(s, 1, ta.ElliottMinor), s
	case "fractalOptions":
		tolerance := indicatorNumber(t, kind, "0.2")
		compressor, err := ta.NewElliottSwingCompressorWithMinimum(indicatorNumber(t, kind, "1.5"), 2)
		if err != nil {
			t.Fatal(err)
		}
		return ta.NewElliottWaveFacadeFractalWithOptions(s, 2, ta.ElliottCycle, ta.ElliottWaveFacadeOptions{FibonacciTolerance: &tolerance, Compressor: compressor}), s
	case "fractalWindow":
		return ta.NewElliottWaveFacadeFractalWindow(s, 2, 3, ta.ElliottPrimary), s
	case "zigzag":
		return ta.NewElliottWaveFacadeZigZag(s, ta.ElliottMinor), s
	case "zigzagOptions":
		tolerance := indicatorNumber(t, kind, "0.1")
		compressor, err := ta.NewSeriesElliottSwingCompressor(s)
		if err != nil {
			t.Fatal(err)
		}
		return ta.NewElliottWaveFacadeZigZagWithOptions(s, ta.ElliottIntermediate, ta.ElliottWaveFacadeOptions{FibonacciTolerance: &tolerance, Compressor: compressor}), s
	case "fromClose":
		tolerance := indicatorNumber(t, kind, "0.15")
		swing := ta.NewElliottSwingIndicatorFromIndicator(s.Close(), 2, ta.ElliottMinute)
		return ta.NewElliottWaveFacadeFromWithOptions(swing, s.High(), ta.ElliottWaveFacadeOptions{FibonacciTolerance: &tolerance}), s
	case "fromDefault":
		swing := ta.NewElliottSwingIndicator(s, 1, ta.ElliottCycle)
		return ta.NewElliottWaveFacadeFrom(swing, s.Close()), s
	default:
		t.Fatalf("未知门面配置 %s", config)
		return nil, nil
	}
}

func scenarioAlternativeIDs(items []ta.ElliottScenario) string {
	if len(items) == 0 {
		return "-"
	}
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return strings.Join(ids, "|")
}

// 艾略特门面按全部配置验证：输出结构有界、情景集合自洽、主备选一致与确定性。
// 为控制测试耗时，128 根合成行情只跑代表性配置，确定性复算只抽样代表性配置。
func TestElliottWaveFacadeProperties(t *testing.T) {
	type facadeCase struct{ kind, seriesName, config string }
	cases := []facadeCase{}
	configs := []string{"fractal1", "fractalOptions", "fractalWindow", "zigzag", "zigzagOptions", "fromClose", "fromDefault"}
	counts := map[facadeCase]int{}
	for _, kind := range []string{"decimal", "double"} {
		for _, config := range configs {
			item := facadeCase{kind, "reference", config}
			cases = append(cases, item)
			counts[item] = 24
		}
	}
	extra := facadeCase{"decimal", "varied", "zigzag"}
	cases = append(cases, extra)
	counts[extra] = 48
	determinism := map[string]bool{
		"decimal/reference/fractal1": true, "double/reference/fromClose": true,
	}
	for _, item := range cases {
		label := item.kind + "/" + item.seriesName + "/" + item.config
		facade, s := buildFacadeForReference(t, item.kind, item.seriesName, item.config, counts[item])
		phase, ratio, channel := facade.Phase(), facade.Ratio(), facade.Channel()
		count, filtered, confluence := facade.WaveCount(), facade.FilteredWaveCount(), facade.Confluence()
		invalidation, scenarios, projection := facade.Invalidation(), facade.Scenarios(), facade.Projection()
		invalidationLevel, bias := facade.InvalidationLevel(), facade.TrendBias()
		var again *ta.ElliottWaveFacade
		if determinism[label] {
			again, _ = buildFacadeForReference(t, item.kind, item.seriesName, item.config, counts[item])
		}
		for index := range s.Len() {
			p := phase.Value(index)
			if p > ta.ElliottCorrectiveC {
				t.Fatalf("%s[%d] 阶段枚举非法：%d", label, index, p)
			}
			r := ratio.Value(index)
			if r.Type > ta.ElliottRatioNone {
				t.Fatalf("%s[%d] 比率类型非法：%d", label, index, r.Type)
			}
			ch := channel.Value(index)
			if ch.IsValid() && ch.Width().IsNaN() {
				t.Fatalf("%s[%d] 通道有效但宽度为 NaN", label, index)
			}
			if count.Value(index) < 0 || filtered.Value(index) < 0 || filtered.Value(index) > count.Value(index) {
				t.Fatalf("%s[%d] 浪数 %d 与过滤浪数 %d 不合理", label, index, count.Value(index), filtered.Value(index))
			}
			if score := confluence.Value(index); !score.IsNaN() {
				v := score.Float64()
				if v < 0 || v > 2 || math.IsInf(v, 0) {
					t.Fatalf("%s[%d] 汇合分 %g 越界", label, index, v)
				}
			}
			set := scenarios.Value(index)
			ids := map[string]bool{}
			for _, scenario := range set.All() {
				if ids[scenario.ID] {
					t.Fatalf("%s[%d] 情景编号重复：%s", label, index, scenario.ID)
				}
				ids[scenario.ID] = true
				if scenario.ConfidenceScore().IsNaN() {
					t.Fatalf("%s[%d] 情景 %s 置信度为 NaN", label, index, scenario.ID)
				}
			}
			if base, ok := set.Base(); ok && !ids[base.ID] {
				t.Fatalf("%s[%d] 基础情景 %s 不在情景集合中", label, index, base.ID)
			}
			if primary, ok := facade.PrimaryScenario(index); ok && !ids[primary.ID] {
				t.Fatalf("%s[%d] 主情景 %s 不在情景集合中", label, index, primary.ID)
			}
			for _, alternative := range facade.AlternativeScenarios(index) {
				if !ids[alternative.ID] {
					t.Fatalf("%s[%d] 备选情景 %s 不在情景集合中", label, index, alternative.ID)
				}
			}
			for _, value := range []num.Num{projection.Value(index), invalidationLevel.Value(index)} {
				if !value.IsNaN() && math.IsInf(value.Float64(), 0) {
					t.Fatalf("%s[%d] 投影或失效价出现无穷值", label, index)
				}
			}
			b := bias.Value(index)
			if int(b.Direction) > int(ta.ElliottTrendUnknown) {
				t.Fatalf("%s[%d] 趋势方向枚举非法：%d", label, index, b.Direction)
			}
			if math.IsInf(b.Score, 0) || (!math.IsNaN(b.Score) && (b.Score < -1-1e-9 || b.Score > 1+1e-9)) {
				t.Fatalf("%s[%d] 趋势分 %g 越界", label, index, b.Score)
			}
			if confidence := facade.ConfidenceForPhase(index, ta.ElliottWave3); !confidence.IsNaN() {
				v := confidence.Float64()
				if v < 0 || v > 1 || math.IsInf(v, 0) {
					t.Fatalf("%s[%d] 指定阶段置信 %g 越界", label, index, v)
				}
			}
			if set.Size() > 0 && facade.ScenarioConsensus(index) != set.Consensus() {
				t.Fatalf("%s[%d] 门面共识与情景集合不一致", label, index)
			}
			if again != nil {
				againRatio := again.Ratio().Value(index)
				if again.Phase().Value(index) != p || againRatio.Type != r.Type ||
					(againRatio.Value.IsNaN() != r.Value.IsNaN()) ||
					(!r.Value.IsNaN() && !r.Value.Equal(againRatio.Value)) ||
					again.WaveCount().Value(index) != count.Value(index) ||
					again.FilteredWaveCount().Value(index) != filtered.Value(index) ||
					again.Confluence().IsConfluent(index) != confluence.IsConfluent(index) ||
					again.Invalidation().Value(index) != invalidation.Value(index) ||
					again.Scenarios().Value(index).Size() != set.Size() ||
					scenarioAlternativeIDs(again.AlternativeScenarios(index)) != scenarioAlternativeIDs(facade.AlternativeScenarios(index)) ||
					again.TrendBias().Value(index).Direction != b.Direction ||
					(!math.IsNaN(b.Score) && again.TrendBias().Value(index).Score != b.Score) ||
					(math.IsNaN(b.Score) != math.IsNaN(again.TrendBias().Value(index).Score)) ||
					again.HasScenarioConsensus(index) != facade.HasScenarioConsensus(index) ||
					again.ScenarioConsensus(index) != facade.ScenarioConsensus(index) ||
					again.ScenarioSummary(index) != facade.ScenarioSummary(index) {
					t.Fatalf("%s[%d] 门面输出不可复现", label, index)
				}
			}
		}
	}
}

func phaseName(encoded string) string {
	phase, err := strconv.Atoi(encoded)
	if err != nil {
		return encoded
	}
	return ta.ElliottPhase(phase).String()
}

func TestElliottWaveFacadeOptionsAndValidation(t *testing.T) {
	s := indicatorReferenceSeries(t, "reference", "decimal", 41)
	tolerance := parse(t, "0.2")
	facade := ta.NewElliottWaveFacadeFractalWithOptions(s, 2, ta.ElliottCycle, ta.ElliottWaveFacadeOptions{FibonacciTolerance: &tolerance})
	before := facade.Phase().Value(40)
	tolerance = num.Int(9)
	if after := facade.Phase().Value(40); after != before {
		t.Fatal("门面未隔离外部可变容差变量")
	}
	expectedTolerance := parse(t, "0.2")
	if before != ta.NewElliottWaveFacadeFractalWithOptions(s, 2, ta.ElliottCycle, ta.ElliottWaveFacadeOptions{FibonacciTolerance: &expectedTolerance}).Phase().Value(40) {
		t.Fatal("门面复制的容差与原值不一致")
	}
	if facade.Series() != s || facade.Swing() == facade.Swing() {
		t.Fatal("门面行情引用或摆动副本行为不符")
	}
	plain := ta.NewElliottWaveFacadeFractal(s, 1, ta.ElliottMinor)
	for i := range s.Len() {
		if plain.FilteredWaveCount().Value(i) != plain.WaveCount().Value(i) {
			t.Fatal("未配置压缩器时过滤浪数应与原始浪数一致")
		}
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
	mustPanic("空分形行情", func() { ta.NewElliottWaveFacadeFractal(nil, 1, ta.ElliottMinor) })
	mustPanic("空分形窗口行情", func() { ta.NewElliottWaveFacadeFractalWindow(nil, 1, 1, ta.ElliottMinor) })
	mustPanic("空 ZigZag 行情", func() { ta.NewElliottWaveFacadeZigZag(nil, ta.ElliottMinor) })
	mustPanic("空来源摆动", func() { ta.NewElliottWaveFacadeFrom(nil, s.Close()) })
	mustPanic("空来源价格", func() {
		ta.NewElliottWaveFacadeFrom(ta.NewElliottSwingIndicator(s, 1, ta.ElliottMinor), ta.Indicator{})
	})
	mustPanic("无效查询阶段", func() { plain.ConfidenceForPhase(0, ta.ElliottPhase(99)) })
}
