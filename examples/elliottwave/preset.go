package elliottwave

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/datasources"
)

const (
	defaultPresetBarDuration    = "PT1D"
	defaultPresetLookbackDays   = 1825
	defaultPresetChartDirectory = "temp/charts"
)

// PresetDependencies 允许测试和调用方替换网络、图表、宏观分析与套件执行入口。
type PresetDependencies struct {
	Now           func() time.Time
	LoadSeries    func(dataSource, ticker string, duration time.Duration, start, end time.Time) (*ta.Series, error)
	RunOssified   func(preset OssifiedPreset) error
	RunDailyMacro func(series *ta.Series, chartDirectory, dataSource, instrument string, lookbackDays int64) error
	RunSuite      func(args []string) error
	Output        io.Writer
}

func defaultPresetDependencies() PresetDependencies {
	return PresetDependencies{
		Now:           time.Now,
		LoadSeries:    loadPresetLiveSeries,
		RunOssified:   runDefaultOssifiedPreset,
		RunDailyMacro: runDefaultDailyMacroPreset,
		RunSuite: func(args []string) error {
			if code := RunIndicatorSuiteCLI(args, os.Stdout); code != 0 {
				return fmt.Errorf("艾略特指标套件返回状态码 %d", code)
			}
			return nil
		},
		Output: os.Stdout,
	}
}

func loadPresetLiveSeries(dataSource, ticker string, duration time.Duration, start, end time.Time) (*ta.Series, error) {
	client := datasources.NewHTTPClient()
	cacheDirectory := "temp/responses"
	switch {
	case strings.EqualFold(strings.TrimSpace(dataSource), "YahooFinance"):
		source, err := datasources.NewYahooFinanceHTTPDataSource(client, cacheDirectory)
		if err != nil {
			return nil, err
		}
		return source.LoadYahooSeriesByDuration(ticker, duration, start, end)
	case strings.EqualFold(strings.TrimSpace(dataSource), "Coinbase"):
		source, err := datasources.NewCoinbaseHTTPDataSource(client, cacheDirectory)
		if err != nil {
			return nil, err
		}
		return source.LoadCoinbaseSeriesByDuration(ticker, duration, start, end)
	default:
		return nil, fmt.Errorf("不支持的数据源 %q", dataSource)
	}
}

func withPresetDefaults(dependencies PresetDependencies) PresetDependencies {
	defaults := defaultPresetDependencies()
	if dependencies.Now == nil {
		dependencies.Now = defaults.Now
	}
	if dependencies.LoadSeries == nil {
		dependencies.LoadSeries = defaults.LoadSeries
	}
	if dependencies.RunOssified == nil {
		dependencies.RunOssified = defaults.RunOssified
	}
	if dependencies.RunDailyMacro == nil {
		dependencies.RunDailyMacro = defaults.RunDailyMacro
	}
	if dependencies.RunSuite == nil {
		dependencies.RunSuite = defaults.RunSuite
	}
	if dependencies.Output == nil {
		dependencies.Output = defaults.Output
	}
	return dependencies
}

// RunElliottPresetDemo 使用真实网络和文件系统运行预设启动器。
func RunElliottPresetDemo(args []string) int {
	return RunElliottPresetDemoWith(args, PresetDependencies{})
}

// RunElliottPresetDemoWith 使用可注入依赖运行预设路由。
func RunElliottPresetDemoWith(args []string, dependencies PresetDependencies) int {
	dependencies = withPresetDefaults(dependencies)
	if len(args) == 0 {
		logPresetUsage(dependencies.Output)
		return 0
	}
	switch strings.ToLower(strings.TrimSpace(args[0])) {
	case "help", "--help", "-h":
		logPresetUsage(dependencies.Output)
		return 0
	case "ossified":
		if len(args) < 2 {
			fmt.Fprintln(dependencies.Output, "错误：缺少固化预设，期望 btc、eth 或 sp500")
			logPresetUsage(dependencies.Output)
			return 2
		}
		preset, ok := ParseOssifiedPreset(args[1])
		if !ok {
			fmt.Fprintf(dependencies.Output, "错误：未知固化预设 %q，期望 btc、eth 或 sp500\n", args[1])
			logPresetUsage(dependencies.Output)
			return 2
		}
		if err := dependencies.RunOssified(preset); err != nil {
			fmt.Fprintf(dependencies.Output, "错误：固化预设执行失败：%v\n", err)
		}
		return 0
	case "live":
		return runLivePreset(args, dependencies)
	default:
		fmt.Fprintf(dependencies.Output, "错误：未知模式 %q，期望 ossified 或 live\n", args[0])
		logPresetUsage(dependencies.Output)
		return 2
	}
}

func runLivePreset(args []string, dependencies PresetDependencies) int {
	if len(args) < 3 {
		fmt.Fprintln(dependencies.Output, "错误：live 模式至少需要数据源和股票代码")
		logPresetUsage(dependencies.Output)
		return 2
	}
	dataSource := args[1]
	ticker := args[2]
	barDuration := defaultPresetBarDuration
	if len(args) > 3 {
		barDuration = args[3]
	}
	lookbackDays := int64(defaultPresetLookbackDays)
	if len(args) > 4 {
		parsed, err := strconv.ParseInt(args[4], 10, 64)
		if err != nil {
			fmt.Fprintf(dependencies.Output, "错误：lookbackDays %q 无效，需要正整数\n", args[4])
			return 2
		}
		lookbackDays = parsed
	}
	if lookbackDays <= 0 {
		fmt.Fprintf(dependencies.Output, "错误：lookbackDays %d 必须大于零\n", lookbackDays)
		return 2
	}
	var degree *ta.ElliottDegree
	if len(args) > 5 {
		parsed, ok := parseElliottDegree(args[5])
		if !ok {
			fmt.Fprintf(dependencies.Output, "错误：级别 %q 无效\n", args[5])
			return 2
		}
		degree = &parsed
	}
	if ShouldUseDailyMacroPreset(barDuration) {
		if degree != nil {
			fmt.Fprintf(dependencies.Output, "信息：日线宏观预设忽略显式级别 %s\n", degree.String())
		}
		end := dependencies.Now()
		start := end.Add(-time.Duration(lookbackDays) * 24 * time.Hour)
		duration, err := parseISODuration(barDuration)
		if err != nil {
			fmt.Fprintf(dependencies.Output, "错误：barDuration %q 无效：%v\n", barDuration, err)
			return 2
		}
		series, err := dependencies.LoadSeries(dataSource, ticker, duration, start, end)
		if err != nil || series == nil || series.Len() == 0 {
			fmt.Fprintf(dependencies.Output, "错误：无法加载日线宏观序列 %s %s %s：%v\n", dataSource, ticker, barDuration, err)
			return 1
		}
		if err := dependencies.RunDailyMacro(series, defaultPresetChartDirectory, dataSource,
			NormalizeInstrumentForReport(ticker), lookbackDays); err != nil {
			fmt.Fprintf(dependencies.Output, "错误：日线宏观预设失败：%v\n", err)
			return 1
		}
		return 0
	}
	suiteArgs := BuildLiveSuiteArgs(dataSource, ticker, barDuration, lookbackDays, dependencies.Now(), degree)
	if err := dependencies.RunSuite(suiteArgs); err != nil {
		fmt.Fprintf(dependencies.Output, "错误：指标套件执行失败：%v\n", err)
		return 1
	}
	return 0
}

func logPresetUsage(output io.Writer) {
	lines := []string{
		"用法：",
		"  help",
		"  ossified <btc|eth|sp500>",
		"  live <Coinbase|YahooFinance> <ticker> [barDuration] [lookbackDays] [degree]",
		"日线实时运行使用 PT1D 或 PT24H 时，会向 temp/charts 写入五套展望的宏观快照包。",
		"示例：live Coinbase BTC-USD PT1D 1825",
		"非日线实时运行沿用通用指标套件路径，并采用可选的级别参数。",
	}
	for _, line := range lines {
		fmt.Fprintln(output, line)
	}
}

// ShouldUseDailyMacroPreset 判断周期是否路由到日线宏观预设。
func ShouldUseDailyMacroPreset(barDuration string) bool {
	normalized := strings.ToUpper(strings.TrimSpace(barDuration))
	return normalized == "PT1D" || normalized == "PT24H"
}

// BuildLiveSuiteArgs 按约定的命令行布局构造自动或显式级别的位置参数。
func BuildLiveSuiteArgs(dataSource, ticker, barDuration string, lookbackDays int64, endTime time.Time,
	degree *ta.ElliottDegree) []string {
	if lookbackDays <= 0 {
		panic("lookbackDays 必须大于零")
	}
	startTime := endTime.Add(-time.Duration(lookbackDays) * 24 * time.Hour)
	startEpoch := strconv.FormatInt(startTime.Unix(), 10)
	endEpoch := strconv.FormatInt(endTime.Unix(), 10)
	if degree == nil {
		return []string{dataSource, ticker, barDuration, startEpoch, endEpoch}
	}
	return []string{dataSource, ticker, barDuration, degree.String(), startEpoch, endEpoch}
}

// NormalizeInstrumentForReport 去除空白、将斜杠转为连字符并转成大写。
func NormalizeInstrumentForReport(ticker string) string {
	normalized := strings.TrimSpace(strings.ReplaceAll(ticker, "/", "-"))
	return strings.ToUpper(normalized)
}

func parseElliottDegree(token string) (ta.ElliottDegree, bool) {
	switch strings.ToUpper(strings.TrimSpace(token)) {
	case "GRAND_SUPERCYCLE":
		return ta.ElliottGrandSupercycle, true
	case "SUPER_CYCLE":
		return ta.ElliottSupercycle, true
	case "CYCLE":
		return ta.ElliottCycle, true
	case "PRIMARY":
		return ta.ElliottPrimary, true
	case "INTERMEDIATE":
		return ta.ElliottIntermediate, true
	case "MINOR":
		return ta.ElliottMinor, true
	case "MINUTE":
		return ta.ElliottMinute, true
	case "MINUETTE":
		return ta.ElliottMinuette, true
	case "SUB_MINUETTE":
		return ta.ElliottSubMinuette, true
	default:
		return ta.ElliottPrimary, false
	}
}

func parseISODuration(value string) (time.Duration, error) {
	normalized := strings.ToUpper(strings.TrimSpace(value))
	if strings.HasPrefix(normalized, "PT") && strings.HasSuffix(normalized, "D") {
		days, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(normalized, "PT"), "D"), 10, 32)
		if err != nil {
			return 0, fmt.Errorf("日数无效：%w", err)
		}
		const maxDuration = time.Duration(1<<63 - 1)
		if days < 0 || time.Duration(days) > maxDuration/(24*time.Hour) {
			return 0, errors.New("日数超出可表示范围")
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	if !strings.HasPrefix(normalized, "PT") {
		return 0, errors.New("仅支持 PT 小时、分钟、秒格式")
	}
	rest := normalized[2:]
	if rest == "" {
		return 0, errors.New("持续时间不能为空")
	}
	var total time.Duration
	consumed := false
	for rest != "" {
		index := 0
		for index < len(rest) && (rest[index] >= '0' && rest[index] <= '9' || rest[index] == '.') {
			index++
		}
		if index == 0 || index == len(rest) {
			return 0, fmt.Errorf("持续时间格式无效：%s", value)
		}
		number := rest[:index]
		unit := rest[index]
		rest = rest[index+1:]
		switch unit {
		case 'H':
			hours, err := strconv.ParseInt(number, 10, 64)
			const maxDuration = time.Duration(1<<63 - 1)
			if err != nil || hours < 0 || time.Duration(hours) > maxDuration/time.Hour {
				return 0, errors.New("小时数无效")
			}
			total += time.Duration(hours) * time.Hour
		case 'M':
			minutes, err := strconv.ParseInt(number, 10, 64)
			const maxDuration = time.Duration(1<<63 - 1)
			if err != nil || minutes < 0 || time.Duration(minutes) > maxDuration/time.Minute {
				return 0, errors.New("分钟数无效")
			}
			total += time.Duration(minutes) * time.Minute
		case 'S':
			seconds, err := strconv.ParseFloat(number, 64)
			if err != nil || seconds < 0 {
				return 0, errors.New("秒数无效")
			}
			total += time.Duration(seconds * float64(time.Second))
		default:
			return 0, fmt.Errorf("未知时间单位 %q", unit)
		}
		consumed = true
	}
	if !consumed {
		return 0, errors.New("持续时间缺少数值")
	}
	return total, nil
}

func resolveExampleResource(name string) (string, error) {
	candidates := []string{
		filepath.Join("..", "ta4j-examples", "src", "main", "resources", name),
		filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources", name),
		filepath.Join("ta4j-examples", "src", "main", "resources", name),
		filepath.Join("examples", "elliottwave", "testdata", filepath.Base(name)),
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("找不到资源 %s", name)
}

func runDefaultOssifiedPreset(preset OssifiedPreset) error {
	path, err := resolveExampleResource(preset.Resource)
	if err != nil {
		return err
	}
	suite, err := LoadIndicatorSuiteResource(path, preset.DegreeOverride)
	if err != nil {
		return err
	}
	report := BuildAnalysisReport(suite)
	text, err := report.ToJSON(false)
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, text)
	return nil
}

// runDefaultDailyMacroPreset 将在宏观周期模块接入后执行完整五展望快照。
func runDefaultDailyMacroPreset(_ *ta.Series, _, _, _ string, _ int64) error {
	return errors.New("日线宏观周期执行器尚未接入")
}
