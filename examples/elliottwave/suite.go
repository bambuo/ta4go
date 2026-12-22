package elliottwave

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// BarSeriesRequest 保存指标套件从位置参数解析出的行情请求。
type BarSeriesRequest struct {
	DataSource  string
	Ticker      string
	BarDuration time.Duration
	StartTime   time.Time
	EndTime     time.Time
}

// IndicatorSuiteAnalysis 保存指标套件从同一门面提取的全部非图形结果。
type IndicatorSuiteAnalysis struct {
	SeriesName          string
	Degree              ta.ElliottDegree
	EndIndex            int
	Facade              *ta.ElliottWaveFacade
	Phase               ta.ElliottPhase
	ImpulseConfirmed    bool
	CorrectiveConfirmed bool
	Ratio               ta.ElliottRatio
	Channel             ta.ElliottChannel
	ConfluenceScore     num.Num
	Confluent           bool
	Invalidation        bool
	SwingMetadata       ta.ElliottSwingMetadata
	ScenarioSet         ta.ElliottScenarioSet
	TrendBias           ta.ElliottTrendBias
	RawSwingCount       int
	FilteredSwingCount  int
	SwingCount          *ta.ElliottWaveCountIndicator
	FilteredCount       *ta.ElliottWaveCountIndicator
}

// AnalyzeIndicatorSuite 按 1% 最低波动、至少两根压缩器及给定容差构建门面。
func AnalyzeIndicatorSuite(series *ta.Series, degree ta.ElliottDegree, fibTolerance float64) (IndicatorSuiteAnalysis, error) {
	if series == nil || series.Len() == 0 {
		return IndicatorSuiteAnalysis{}, errors.New("Elliott 指标套件需要有效行情")
	}
	if fibTolerance < 0 || fibTolerance > 1 || fibTolerance != fibTolerance {
		return IndicatorSuiteAnalysis{}, errors.New("斐波那契容差必须位于 [0,1]")
	}
	compressor, err := ta.NewSeriesElliottSwingCompressor(series)
	if err != nil {
		return IndicatorSuiteAnalysis{}, err
	}
	tolerance := series.Bar(0).Close.FromFloat(fibTolerance)
	facade := ta.NewElliottWaveFacadeZigZagWithOptions(series, degree, ta.ElliottWaveFacadeOptions{
		FibonacciTolerance: &tolerance, Compressor: compressor,
	})
	end := series.Len() - 1
	phaseIndicator := facade.Phase()
	ratioIndicator := facade.Ratio()
	channelIndicator := facade.Channel()
	confluence := facade.Confluence()
	invalidation := facade.Invalidation()
	rawCount := facade.WaveCount()
	filteredCount := facade.FilteredWaveCount()
	scenarioIndicator := facade.Scenarios()
	scenarioSet := scenarioIndicator.Value(end)
	prototype := series.Bar(0).Close
	metadata := ta.NewElliottSwingMetadata(facade.Swing().Value(end), prototype)
	return IndicatorSuiteAnalysis{
		SeriesName: "BTC-USD_PT1D@Coinbase (daily)", Degree: degree, EndIndex: end, Facade: facade,
		Phase: phaseIndicator.Value(end), ImpulseConfirmed: phaseIndicator.IsImpulseConfirmed(end),
		CorrectiveConfirmed: phaseIndicator.IsCorrectiveConfirmed(end), Ratio: ratioIndicator.Value(end),
		Channel: channelIndicator.Value(end), ConfluenceScore: confluence.Value(end), Confluent: confluence.IsConfluent(end),
		Invalidation: invalidation.Value(end), SwingMetadata: metadata, ScenarioSet: scenarioSet,
		TrendBias: scenarioSet.TrendBias(), RawSwingCount: rawCount.Value(end), FilteredSwingCount: filteredCount.Value(end),
		SwingCount: rawCount, FilteredCount: filteredCount,
	}, nil
}

// LoadIndicatorSuiteResource 加载固化 JSON 并以默认配置运行指标套件分析。
func LoadIndicatorSuiteResource(resourcePath string, degreeOverride *ta.ElliottDegree) (IndicatorSuiteAnalysis, error) {
	series, err := LoadOssifiedElliottSeries(resourcePath)
	if err != nil {
		return IndicatorSuiteAnalysis{}, err
	}
	degree := AutoSelectDegree(series)
	if degreeOverride != nil {
		degree = *degreeOverride
	}
	return AnalyzeIndicatorSuite(series, degree, 0.25)
}

// ParseBarSeriesRequest 解析指标套件支持的四至六位置参数布局。
func ParseBarSeriesRequest(args []string, now time.Time) (BarSeriesRequest, error) {
	if len(args) < 4 {
		return BarSeriesRequest{}, errors.New("参数不足：至少需要数据源、代码、周期和开始时间")
	}
	dataSource := strings.TrimSpace(args[0])
	if dataSource == "" || !strings.EqualFold(dataSource, "YahooFinance") && !strings.EqualFold(dataSource, "Coinbase") {
		return BarSeriesRequest{}, fmt.Errorf("不支持的数据源 %q", args[0])
	}
	if strings.EqualFold(dataSource, "YahooFinance") {
		dataSource = "YahooFinance"
	} else {
		dataSource = "Coinbase"
	}
	ticker := strings.TrimSpace(args[1])
	if ticker == "" {
		return BarSeriesRequest{}, errors.New("股票或产品代码不能为空")
	}
	durationText := strings.TrimSpace(args[2])
	if durationText == "" {
		return BarSeriesRequest{}, errors.New("K 线周期不能为空")
	}
	normalized := strings.ToUpper(durationText)
	if strings.HasPrefix(normalized, "PT") && strings.HasSuffix(normalized, "D") {
		if days, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(normalized, "PT"), "D"), 10, 32); err == nil {
			normalized = fmt.Sprintf("PT%dH", days*24)
		}
	}
	duration, err := parseISODuration(normalized)
	if err != nil || duration <= 0 {
		return BarSeriesRequest{}, fmt.Errorf("K 线周期 %q 无效", args[2])
	}
	hasDegree := hasDegreeToken(args)
	if len(args) >= 6 && isEpochSeconds(args[3]) {
		return BarSeriesRequest{}, errors.New("六参数形式在第 4 个位置需要级别名称")
	}
	startIndex := 3
	if hasDegree {
		startIndex = 4
	}
	startEpoch, err := strconv.ParseInt(strings.TrimSpace(args[startIndex]), 10, 64)
	if err != nil || startEpoch < 0 {
		return BarSeriesRequest{}, fmt.Errorf("开始时间 %q 无效", args[startIndex])
	}
	endTime := now
	if len(args) > startIndex+1 {
		endText := strings.TrimSpace(args[startIndex+1])
		if endText != "" {
			endEpoch, err := strconv.ParseInt(endText, 10, 64)
			if err != nil || endEpoch < 0 {
				return BarSeriesRequest{}, fmt.Errorf("结束时间 %q 无效", endText)
			}
			endTime = time.Unix(endEpoch, 0).UTC()
		}
	}
	startTime := time.Unix(startEpoch, 0).UTC()
	if !startTime.Before(endTime) {
		return BarSeriesRequest{}, errors.New("开始时间必须早于结束时间")
	}
	return BarSeriesRequest{DataSource: dataSource, Ticker: ticker, BarDuration: duration, StartTime: startTime, EndTime: endTime}, nil
}

func hasDegreeToken(args []string) bool {
	if len(args) < 5 {
		return false
	}
	if len(args) >= 6 {
		return true
	}
	return !isEpochSeconds(args[3])
}

func isEpochSeconds(value string) bool {
	_, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	return err == nil && strings.TrimSpace(value) != ""
}

// ResolveIndicatorSuiteDegree 按显式级别优先、自动推荐兜底的顺序选择级别。
func ResolveIndicatorSuiteDegree(args []string, series *ta.Series) ta.ElliottDegree {
	if hasDegreeToken(args) && len(args) > 3 {
		if degree, ok := parseElliottDegree(args[3]); ok {
			return degree
		}
		return ta.ElliottPrimary
	}
	return AutoSelectDegree(series)
}

// RunIndicatorSuiteCLI 运行指标套件演示的参数解析、分析与结构化 JSON 输出。
func RunIndicatorSuiteCLI(args []string, output io.Writer) int {
	if output == nil {
		output = io.Discard
	}
	var suite IndicatorSuiteAnalysis
	var err error
	if len(args) >= 4 {
		request, parseErr := ParseBarSeriesRequest(args, time.Now())
		if parseErr != nil {
			fmt.Fprintf(output, "错误：%v\n", parseErr)
			return 1
		}
		series, loadErr := loadPresetLiveSeries(request.DataSource, request.Ticker, request.BarDuration,
			request.StartTime, request.EndTime)
		if loadErr != nil {
			fmt.Fprintf(output, "错误：加载行情失败：%v\n", loadErr)
			return 1
		}
		suite, err = AnalyzeIndicatorSuite(series, ResolveIndicatorSuiteDegree(args, series), 0.25)
	} else {
		path, findErr := resolveExampleResource(ElliottBTCResource)
		if findErr != nil {
			fmt.Fprintf(output, "错误：%v\n", findErr)
			return 1
		}
		series, loadErr := LoadOssifiedElliottSeries(path)
		if loadErr != nil {
			fmt.Fprintf(output, "错误：%v\n", loadErr)
			return 1
		}
		suite, err = AnalyzeIndicatorSuite(series, ResolveIndicatorSuiteDegree(args, series), 0.25)
	}
	if err != nil {
		fmt.Fprintf(output, "错误：%v\n", err)
		return 1
	}
	text, err := BuildAnalysisReport(suite).ToJSON(false)
	if err != nil {
		fmt.Fprintf(output, "错误：生成报告失败：%v\n", err)
		return 1
	}
	fmt.Fprintf(output, "结构化分析结果：\n%s\n", text)
	return 0
}
