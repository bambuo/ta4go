package ta_test

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func analysisPivotsText(pivots []ta.SwingPivot) string {
	if len(pivots) == 0 {
		return "-"
	}
	parts := make([]string, len(pivots))
	for i, pivot := range pivots {
		parts[i] = strconv.Itoa(pivot.Index) + ":" + pivot.Price.String() + ":" + strconv.Itoa(int(pivot.Type))
	}
	return strings.Join(parts, "|")
}

func checkAnalysisPivots(t *testing.T, kind, label, encoded string, got []ta.SwingPivot) {
	t.Helper()
	if encoded == "-" {
		if len(got) != 0 {
			t.Fatalf("%s 枢轴应为空", label)
		}
		return
	}
	parts := strings.Split(encoded, "|")
	if len(parts) != len(got) {
		t.Fatalf("%s 枢轴数量为 %d，预期 %d", label, len(got), len(parts))
	}
	for i, part := range parts {
		fields := strings.Split(part, ":")
		if got[i].Index != walkInt(t, fields[0]) || got[i].Type != ta.PivotType(walkInt(t, fields[2])) {
			t.Fatalf("%s 枢轴 %d 元数据为 %+v，预期 %s", label, i, got[i], part)
		}
		checkConfidenceNumber(t, kind, label+" 枢轴价格", fields[1], got[i].Price)
	}
}

func analysisDetectorsForSeries(t *testing.T, s *ta.Series) map[string]ta.ElliottSwingDetector {
	t.Helper()
	fractal1 := ta.NewFractalElliottSwingDetector(1)
	adaptiveDefault := ta.NewAdaptiveZigZagElliottSwingDetector(ta.DefaultAdaptiveZigZagConfig())
	prominenceDefault := ta.NewProminenceElliottSwingDetector()
	zigzagATR := ta.NewATRZigZagElliottSwingDetector(s, 14)
	slope5 := ta.NewSlopeChangeElliottSwingDetector(5)
	return map[string]ta.ElliottSwingDetector{
		"fractal1":          fractal1,
		"fractalCustom":     ta.NewFractalElliottSwingDetectorWithWindow(2, 3, 1),
		"adaptiveDefault":   adaptiveDefault,
		"adaptiveClamp":     ta.NewAdaptiveZigZagElliottSwingDetector(ta.AdaptiveZigZagConfig{ATRPeriod: 5, ATRMultiplier: .8, MinThreshold: .2, MaxThreshold: 1.5, SmoothingPeriod: 2}),
		"slope5":            slope5,
		"slopeCustom":       ta.NewSlopeChangeElliottSwingDetectorWithConfig(ta.SlopeChangeConfig{Window: 4, ConfirmationBars: 2, ATRPeriod: 3, MinSlopeChange: .01, MinATRReversal: .4}),
		"prominenceDefault": prominenceDefault,
		"prominenceCustom":  ta.NewProminenceElliottSwingDetectorWithConfig(ta.ProminenceConfig{LookbackBars: 5, ConfirmationBars: 2, AllowedEqualBars: 1, ATRPeriod: 3, MinATRProminence: .5}),
		"zigzagATR":         zigzagATR,
		"and":               ta.NewCompositeElliottSwingDetector(ta.PivotIntersection, fractal1, zigzagATR),
		"or":                ta.NewCompositeElliottSwingDetector(ta.PivotUnion, fractal1, slope5),
		"consensus":         ta.NewConsensusElliottSwingDetector(1, 2, fractal1, adaptiveDefault, prominenceDefault),
	}
}

// 摆动检测器按枢轴顺序、链条一致与确定性验证。
func TestElliottAnalysisSwingDetectorsProperties(t *testing.T) {
	for _, seriesName := range []string{"reference", "varied"} {
		count := map[string]int{"reference": 41, "varied": 128}[seriesName]
		for _, kind := range []string{"decimal", "double"} {
			s := indicatorReferenceSeries(t, seriesName, kind, count)
			detectors := analysisDetectorsForSeries(t, s)
			for name, detector := range detectors {
				for _, index := range []int{0, 1, s.Len() / 2, s.Len() - 1} {
					result := detector.Detect(s, index, ta.ElliottMinor)
					for i, pivot := range result.Pivots {
						if pivot.Index < 0 || pivot.Index > index {
							t.Fatalf("%s/%s/%s 第 %d 个枢轴索引 %d 越界", seriesName, kind, name, i, pivot.Index)
						}
						if i > 0 && pivot.Index <= result.Pivots[i-1].Index {
							t.Fatalf("%s/%s/%s 的枢轴索引未严格递增", seriesName, kind, name)
						}
					}
					for i, swing := range result.Swings {
						if swing.FromIndex >= swing.ToIndex || swing.FromPrice.IsNaN() || swing.ToPrice.IsNaN() {
							t.Fatalf("%s/%s/%s 第 %d 个摆动无效", seriesName, kind, name, i)
						}
					}
					// 复现性。
					again := detectors[name].Detect(s, index, ta.ElliottMinor)
					if len(again.Pivots) != len(result.Pivots) || len(again.Swings) != len(result.Swings) {
						t.Fatalf("%s/%s/%s 的检测结果不可复现", seriesName, kind, name)
					}
				}
			}
		}
	}
}

// 最小幅值过滤器按保序子序列、阈值单调性与 NaN 透传验证。
func TestMinMagnitudeElliottSwingFilterProperties(t *testing.T) {
	swings := make([]ta.ElliottSwing, 6)
	fromPrices := []string{"100", "120", "110", "150", "130", "180"}
	toPrices := []string{"120", "110", "150", "130", "180", "160"}
	for i := range swings {
		swings[i] = ta.ElliottSwing{FromIndex: i * 2, ToIndex: i*2 + 1,
			FromPrice: parse(t, fromPrices[i]), ToPrice: parse(t, toPrices[i]), Degree: ta.ElliottMinor}
	}
	var previousCount int
	for _, threshold := range []float64{0.01, 0.1, 0.3, 0.6, 0.9} {
		filtered := ta.NewMinMagnitudeElliottSwingFilter(threshold).Filter(swings)
		if len(filtered) > previousCount && threshold > 0.01 {
			t.Fatalf("阈值 %.2f 的输出数量 %d 超过了更低阈值的 %d", threshold, len(filtered), previousCount)
		}
		previousCount = len(filtered)
		// 输出应为输入的子序列。
		position := 0
		for _, item := range filtered {
			found := false
			for position < len(swings) {
				candidate := swings[position]
				position++
				if candidate.FromIndex == item.FromIndex && candidate.ToIndex == item.ToIndex {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("阈值 %.2f 的输出不是输入的子序列", threshold)
			}
		}
	}
	// NaN 阈值保留全部摆动。
	if got := ta.NewMinMagnitudeElliottSwingFilter(math.NaN()).Filter(swings); len(got) != len(swings) {
		t.Fatalf("NaN 阈值应保留全部摆动，实际 %d/%d", len(got), len(swings))
	}
}

func TestElliottSwingDetectorResultsAndValidation(t *testing.T) {
	s := indicatorReferenceSeries(t, "reference", "decimal", 41)
	detector := ta.NewFractalElliottSwingDetectorWithWindow(2, 3, 1)
	result := detector.Detect(s, 20, ta.ElliottMinor)
	if result.IsEmpty() || len(result.Pivots) != len(result.Swings)+1 {
		t.Fatal("有效检测结果结构不符")
	}
	fromSwings, err := ta.ElliottSwingDetectorResultFromSwings(result.Swings)
	if err != nil || analysisPivotsText(fromSwings.Pivots) != analysisPivotsText(result.Pivots) {
		t.Fatal("由摆动重建枢轴失败")
	}
	fromPivots, err := ta.ElliottSwingDetectorResultFromPivots(result.Pivots, ta.ElliottMinor)
	if err != nil || len(fromPivots.Swings) != len(result.Swings) {
		t.Fatal("由枢轴重建摆动失败")
	}
	if _, err := ta.NewElliottSwingDetectorResult(nil, []ta.ElliottSwing{result.Swings[0], {FromIndex: result.Swings[0].ToIndex + 1, ToIndex: result.Swings[0].ToIndex + 2, FromPrice: num.Int(10), ToPrice: num.Int(11), Degree: ta.ElliottMinor}}); err == nil {
		t.Fatal("不连续摆动链应返回错误")
	}
	if _, err := ta.NewElliottSwingDetectorResult([]ta.SwingPivot{{Index: -1, Price: num.Int(1), Type: ta.PivotHigh}}, nil); err == nil {
		t.Fatal("负枢轴索引应返回错误")
	}
	if _, err := ta.NewElliottSwingDetectorResult([]ta.SwingPivot{{Index: 0, Price: num.Int(10), Type: ta.PivotLow}, {Index: 1, Price: num.Int(19), Type: ta.PivotHigh}}, result.Swings); err == nil {
		t.Fatal("枢轴与摆动不一致应返回错误")
	}
	funcDetector := ta.ElliottSwingDetectorFunc(func(series *ta.Series, index int, degree ta.ElliottDegree) ta.ElliottSwingDetectorResult {
		return result
	})
	if len(ta.DetectElliottSwingPivots(funcDetector, s, 20)) != len(result.Pivots) {
		t.Fatal("函数检测器适配失败")
	}
	var identity ta.ElliottSwingFilter = ta.ElliottSwingFilterFunc(func(swings []ta.ElliottSwing) []ta.ElliottSwing { return swings })
	if len(identity.Filter(result.Swings)) != len(result.Swings) {
		t.Fatal("函数过滤器适配失败")
	}
	if got := ta.NewMinMagnitudeElliottSwingFilter(math.NaN()).Filter(result.Swings); len(got) != len(result.Swings) {
		t.Fatal("NaN 相对阈值应保留全部有效振幅摆动")
	}
	empty, _ := ta.NewSeries(nil)
	for name, selected := range map[string]ta.ElliottSwingDetector{
		"fractal": ta.NewFractalElliottSwingDetector(1), "adaptive": ta.NewAdaptiveZigZagElliottSwingDetector(ta.DefaultAdaptiveZigZagConfig()),
		"slope": ta.NewSlopeChangeElliottSwingDetector(5), "prominence": ta.NewProminenceElliottSwingDetector(),
	} {
		if got := selected.Detect(empty, 0, ta.ElliottMinor); !got.IsEmpty() || len(got.Pivots) != 0 {
			t.Fatalf("%s 空行情应返回空结果", name)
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
	mustPanic("零分形窗口", func() { ta.NewFractalElliottSwingDetector(0) })
	mustPanic("负相等根数", func() { ta.NewFractalElliottSwingDetectorWithWindow(1, 1, -1) })
	mustPanic("无效自适应配置", func() { ta.NewAdaptiveZigZagElliottSwingDetector(ta.AdaptiveZigZagConfig{}) })
	mustPanic("无效斜率配置", func() { ta.NewSlopeChangeElliottSwingDetector(1) })
	mustPanic("无效突显配置", func() { ta.NewProminenceElliottSwingDetectorWithConfig(ta.ProminenceConfig{}) })
	mustPanic("空反转指标", func() { ta.NewZigZagElliottSwingDetector(ta.Indicator{}) })
	mustPanic("跨行情反转指标", func() {
		detector := ta.NewZigZagElliottSwingDetector(s.ATR(3))
		other := indicatorReferenceSeries(t, "reference", "decimal", 41)
		detector.Detect(other, 40, ta.ElliottMinor)
	})
	mustPanic("空组合", func() { ta.NewCompositeElliottSwingDetector(ta.PivotUnion) })
	mustPanic("无效组合票数", func() { ta.NewConsensusElliottSwingDetector(0, 2, detector) })
	mustPanic("零幅值比例", func() { ta.NewMinMagnitudeElliottSwingFilter(0) })
	mustPanic("超幅值比例", func() { ta.NewMinMagnitudeElliottSwingFilter(1.1) })
	mustPanic("空检测器枢轴查询", func() { ta.DetectElliottSwingPivots(nil, s, 0) })
}
