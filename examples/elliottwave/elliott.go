// Package elliottwave 提供 Elliott 波浪分析、报告与回测流程示例。
package elliottwave

import (
	"errors"
	"fmt"
	"strings"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/datasources"
	"github.com/biuware/ta4go/num"
)

const (
	ElliottBTCResource   = "Coinbase-BTC-USD-PT1D-20230616_20231011.json"
	ElliottBTC20Resource = "Coinbase-BTC-USD-PT1D-20230616_20231020.json"
	ElliottETHResource   = "Coinbase-ETH-USD-PT1D-20241105_20251020.json"
	ElliottSP500Resource = "YahooFinance-SP500-PT1D-20230616_20231011.json"
)

// LoadOssifiedElliottSeries 加载固化 Elliott 波浪序列 JSON 资源。
// Go 的 Series 不保存显示名称，调用方可通过返回值单独使用所需标签。
func LoadOssifiedElliottSeries(resourcePath string) (*ta.Series, error) {
	if strings.TrimSpace(resourcePath) == "" {
		return nil, errors.New("Elliott 固化资源路径不能为空")
	}
	series, err := datasources.LoadJSONSeriesFromFile(resourcePath)
	if err != nil {
		return nil, err
	}
	if series == nil || series.Len() == 0 {
		return nil, fmt.Errorf("Elliott 固化资源 %s 为空", resourcePath)
	}
	return series, nil
}

// AutoSelectDegree 按 K 线周期和历史数量选择首个推荐级别，异常时回退 PRIMARY。
func AutoSelectDegree(series *ta.Series) ta.ElliottDegree {
	if series == nil || series.Len() == 0 {
		return ta.ElliottPrimary
	}
	duration := series.Bar(0).Period
	if duration <= 0 {
		return ta.ElliottPrimary
	}
	recommendations := ta.RecommendedElliottDegrees(duration, series.Len())
	if len(recommendations) == 0 {
		return ta.ElliottPrimary
	}
	return recommendations[0]
}

// ScenarioFactorObservation 是日志所需的因素快照。
type ScenarioFactorObservation struct {
	Name        string
	Score       float64
	Weight      float64
	Diagnostics map[string]any
}

// ScenarioObservation 保存情景及其置信度分解。
type ScenarioObservation struct {
	Label                string
	Scenario             ta.ElliottScenario
	ConfidencePercentage float64
	Factors              []ScenarioFactorObservation
}

// AdaptiveSwingDemoResult 保存自适应组合检测器的多级别结果与日志视图。
type AdaptiveSwingDemoResult struct {
	BaseDegree ta.ElliottDegree
	Analysis   ta.ElliottWaveAnalysisResult
	BaseResult ta.ElliottAnalysisResult
	TrendBias  ta.ElliottTrendBias
	Scenarios  []ScenarioObservation
}

// RunAdaptiveSwingDemo 复刻自适应 ZigZag 与分形 OR 组合的五级分析演示。
func RunAdaptiveSwingDemo(series *ta.Series) (AdaptiveSwingDemoResult, error) {
	if series == nil || series.Len() == 0 {
		return AdaptiveSwingDemoResult{}, errors.New("自适应摆动演示需要有效行情")
	}
	baseDegree := AutoSelectDegree(series)
	config := ta.DefaultAdaptiveZigZagConfig()
	detector := ta.NewCompositeElliottSwingDetector(ta.PivotUnion,
		ta.NewFractalElliottSwingDetector(5), ta.NewAdaptiveZigZagElliottSwingDetector(config))
	runner := ta.NewElliottWaveAnalysisRunnerBuilder().Degree(baseDegree).HigherDegrees(1).LowerDegrees(1).
		SwingDetector(detector).SwingFilter(ta.NewMinMagnitudeElliottSwingFilter(0.2)).Build()
	analysis, err := runner.Analyze(series)
	if err != nil {
		return AdaptiveSwingDemoResult{}, err
	}
	degreeAnalysis, ok := analysis.AnalysisFor(baseDegree)
	if !ok {
		return AdaptiveSwingDemoResult{}, errors.New("自适应摆动分析缺少基础级别结果")
	}
	result := degreeAnalysis.Analysis
	observations := make([]ScenarioObservation, 0, 3)
	appendScenario := func(label string, scenario ta.ElliottScenario) {
		observation := ScenarioObservation{Label: label, Scenario: scenario, ConfidencePercentage: scenario.Confidence.AsPercentage()}
		if breakdown, ok := result.BreakdownFor(scenario); ok {
			for _, factor := range breakdown.Factors {
				observation.Factors = append(observation.Factors, ScenarioFactorObservation{Name: factor.Name, Score: factor.Score.Float64(), Weight: factor.Weight.Float64(), Diagnostics: factor.Diagnostics})
			}
		}
		observations = append(observations, observation)
	}
	if base, ok := result.Scenarios.Base(); ok {
		appendScenario("BASE", base)
	}
	alternatives := result.Scenarios.Alternatives()
	for i := range min(2, len(alternatives)) {
		appendScenario(fmt.Sprintf("ALT %d", i+1), alternatives[i])
	}
	return AdaptiveSwingDemoResult{BaseDegree: baseDegree, Analysis: analysis, BaseResult: result, TrendBias: result.TrendBias, Scenarios: observations}, nil
}

// MultiDegreeDemoResult 保存三级分析的统计、推荐评估及说明。
type MultiDegreeDemoResult struct {
	BaseDegree     ta.ElliottDegree
	Analysis       ta.ElliottWaveAnalysisResult
	Recommended    ta.ElliottBaseScenarioAssessment
	HasRecommended bool
	Notes          []string
}

// RunMultiDegreeDemo 使用平滑窗口为一的自适应 ZigZag 复刻多级别演示。
func RunMultiDegreeDemo(series *ta.Series) (MultiDegreeDemoResult, error) {
	if series == nil || series.Len() == 0 {
		return MultiDegreeDemoResult{}, errors.New("多级别 Elliott 演示需要有效行情")
	}
	baseDegree := AutoSelectDegree(series)
	config := ta.AdaptiveZigZagConfig{ATRPeriod: 14, ATRMultiplier: 1.0, MinThreshold: 0, MaxThreshold: 0, SmoothingPeriod: 1}
	runner := ta.NewElliottWaveAnalysisRunnerBuilder().Degree(baseDegree).HigherDegrees(1).LowerDegrees(1).
		SwingDetector(ta.NewAdaptiveZigZagElliottSwingDetector(config)).Build()
	analysis, err := runner.Analyze(series)
	if err != nil {
		return MultiDegreeDemoResult{}, err
	}
	recommended, ok := analysis.RecommendedScenario()
	return MultiDegreeDemoResult{BaseDegree: baseDegree, Analysis: analysis, Recommended: recommended, HasRecommended: ok, Notes: append([]string(nil), analysis.Notes...)}, nil
}

// PatternProfileDemoResult 保存默认与模式感知置信度模型的对照。
type PatternProfileDemoResult struct {
	BaseDegree      ta.ElliottDegree
	DefaultSnapshot ta.ElliottWaveAnalysisResult
	PatternSnapshot ta.ElliottWaveAnalysisResult
	DefaultBase     *ta.ElliottScenario
	PatternBase     *ta.ElliottScenario
}

func baseScenario(result ta.ElliottAnalysisResult) *ta.ElliottScenario {
	if scenario, ok := result.Scenarios.Base(); ok {
		copyScenario := scenario
		return &copyScenario
	}
	return nil
}

// RunPatternProfileDemo 比较默认与调整浪模式感知模型对基础情景信心的影响。
func RunPatternProfileDemo(series *ta.Series) (PatternProfileDemoResult, error) {
	if series == nil || series.Len() == 0 {
		return PatternProfileDemoResult{}, errors.New("模式轮廓演示需要有效行情")
	}
	baseDegree := AutoSelectDegree(series)
	builder := func(modelFactory ta.ElliottConfidenceModelFactory) *ta.ElliottWaveAnalysisRunner {
		return ta.NewElliottWaveAnalysisRunnerBuilder().Degree(baseDegree).HigherDegrees(1).LowerDegrees(1).
			SwingDetector(ta.NewFractalElliottSwingDetector(5)).ConfidenceModelFactory(modelFactory).Build()
	}
	defaultSnapshot, err := builder(func(prototype num.Num) ta.ConfidenceModel { return ta.DefaultScenarioTypeConfidenceModel(prototype) }).Analyze(series)
	if err != nil {
		return PatternProfileDemoResult{}, err
	}
	patternSnapshot, err := builder(func(prototype num.Num) ta.ConfidenceModel {
		return ta.PatternAwareScenarioTypeConfidenceModel(prototype)
	}).Analyze(series)
	if err != nil {
		return PatternProfileDemoResult{}, err
	}
	defaultDegree, ok := defaultSnapshot.AnalysisFor(baseDegree)
	if !ok {
		return PatternProfileDemoResult{}, errors.New("默认模式快照缺少基础级别")
	}
	patternDegree, ok := patternSnapshot.AnalysisFor(baseDegree)
	if !ok {
		return PatternProfileDemoResult{}, errors.New("模式感知快照缺少基础级别")
	}
	return PatternProfileDemoResult{BaseDegree: baseDegree, DefaultSnapshot: defaultSnapshot, PatternSnapshot: patternSnapshot, DefaultBase: baseScenario(defaultDegree.Analysis), PatternBase: baseScenario(patternDegree.Analysis)}, nil
}

// OssifiedPreset 列出预设演示数据集。
type OssifiedPreset struct {
	ID, Resource, SeriesName string
	DegreeOverride           *ta.ElliottDegree
}

var (
	OssifiedBTC   = OssifiedPreset{ID: "BTC", Resource: ElliottBTCResource, SeriesName: "BTC-USD_PT1D@Coinbase (ossified)"}
	OssifiedETH   = OssifiedPreset{ID: "ETH", Resource: ElliottETHResource, SeriesName: "ETH-USD_PT1D@Coinbase (ossified)"}
	OssifiedSP500 = OssifiedPreset{ID: "SP500", Resource: ElliottSP500Resource, SeriesName: "^GSPC_PT1D@YahooFinance (ossified)"}
)

// ParseOssifiedPreset 按预设代码或别名解析对应预设。
func ParseOssifiedPreset(token string) (OssifiedPreset, bool) {
	switch strings.ToLower(strings.TrimSpace(token)) {
	case "btc":
		return OssifiedBTC, true
	case "eth":
		return OssifiedETH, true
	case "sp500", "s&p500", "gspc", "^gspc":
		return OssifiedSP500, true
	default:
		return OssifiedPreset{}, false
	}
}

// RecommendedDegree 返回预设使用的自动选择级别；当前三个内置预设覆盖均为空。
func (p OssifiedPreset) RecommendedDegree(series *ta.Series) ta.ElliottDegree {
	if p.DegreeOverride != nil {
		return *p.DegreeOverride
	}
	return AutoSelectDegree(series)
}
