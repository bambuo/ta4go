package portfolio

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/biuware/ta4go"
)

// CorrelationAnalysisKind 指定相关矩阵使用的价格或收益率变换。
type CorrelationAnalysisKind uint8

const (
	PriceCorrelation CorrelationAnalysisKind = iota
	SimpleReturnCorrelation
	LogReturnCorrelation
)

func (k CorrelationAnalysisKind) String() string {
	switch k {
	case SimpleReturnCorrelation:
		return "simple-return"
	case LogReturnCorrelation:
		return "log-return"
	default:
		return "price"
	}
}

// ParseCorrelationAnalysisKind 解析 price、simple-return 或 log-return。
func ParseCorrelationAnalysisKind(value string) (CorrelationAnalysisKind, error) {
	switch normalizeAnalysisToken(value) {
	case "price":
		return PriceCorrelation, nil
	case "simple-return":
		return SimpleReturnCorrelation, nil
	case "log-return":
		return LogReturnCorrelation, nil
	default:
		return 0, fmt.Errorf("未知相关性分析类型：%s", value)
	}
}

func normalizeAnalysisToken(value string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(value)), "_", "-")
}

// CorrelationPeriod 指定相对当前时刻的数据窗口。
type CorrelationPeriod uint8

const (
	CorrelationOneMonth CorrelationPeriod = iota
	CorrelationThreeMonths
	CorrelationSixMonths
	CorrelationOneYear
	CorrelationFiveYears
	CorrelationYearToDate
	CorrelationMax
)

func (p CorrelationPeriod) String() string {
	switch p {
	case CorrelationOneMonth:
		return "1mo"
	case CorrelationThreeMonths:
		return "3mo"
	case CorrelationSixMonths:
		return "6mo"
	case CorrelationOneYear:
		return "1y"
	case CorrelationFiveYears:
		return "5y"
	case CorrelationYearToDate:
		return "ytd"
	default:
		return "max"
	}
}

// Start 计算窗口起始时刻，按周期规格固定的回溯天数从结束时刻倒推。
func (p CorrelationPeriod) Start(end time.Time) time.Time {
	end = end.UTC()
	switch p {
	case CorrelationOneMonth:
		return end.Add(-31 * 24 * time.Hour)
	case CorrelationThreeMonths:
		return end.Add(-93 * 24 * time.Hour)
	case CorrelationSixMonths:
		return end.Add(-186 * 24 * time.Hour)
	case CorrelationOneYear:
		return end.Add(-366 * 24 * time.Hour)
	case CorrelationFiveYears:
		return end.Add(-(5 * 366) * 24 * time.Hour)
	case CorrelationYearToDate:
		return time.Date(end.Year(), time.January, 1, 0, 0, 0, 0, time.UTC)
	default:
		return time.Date(1900, time.January, 1, 0, 0, 0, 0, time.UTC)
	}
}

// TickerLabel 保留预设的代码顺序及展示名称。
type TickerLabel struct{ Ticker, Label string }

// CorrelationAnalysisSpec 指定一次分析的类型和窗口。
type CorrelationAnalysisSpec struct {
	Kind   CorrelationAnalysisKind
	Period CorrelationPeriod
}

// CorrelationPreset 描述匿名投资组合样本宇宙。
type CorrelationPreset struct {
	ID           string
	Title        string
	Tickers      []TickerLabel
	DefaultSpecs []CorrelationAnalysisSpec
}

func sameNameTickers(names ...string) []TickerLabel {
	result := make([]TickerLabel, len(names))
	for i, name := range names {
		result[i] = TickerLabel{Ticker: name, Label: name}
	}
	return result
}

func friendlyTickers(pairs ...string) []TickerLabel {
	if len(pairs)%2 != 0 {
		panic("ticker/name pairs 必须成对提供")
	}
	result := make([]TickerLabel, 0, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		result = append(result, TickerLabel{Ticker: pairs[i], Label: pairs[i+1]})
	}
	return result
}

func periodSpecs(kind CorrelationAnalysisKind, periods ...CorrelationPeriod) []CorrelationAnalysisSpec {
	result := make([]CorrelationAnalysisSpec, len(periods))
	for i, period := range periods {
		result[i] = CorrelationAnalysisSpec{Kind: kind, Period: period}
	}
	return result
}

var correlationPresets = []CorrelationPreset{
	{"diversified-stocks-bonds", "Diversified stocks and bonds", sameNameTickers("AAP", "AAPL", "BABA", "COIN", "FBT", "FBTC", "GXO", "HOOD", "IBIT", "IJH", "INTC", "JPM", "JWN", "MCHI", "MED", "PYPL", "RSP", "SWK", "TLT", "VB", "VGIT", "VWO"), periodSpecs(PriceCorrelation, CorrelationMax)},
	{"balanced-etfs", "Balanced growth and income ETFs", sameNameTickers("VIGAX", "FDRR", "SPY", "QUS", "VBR", "AKREX", "BIV", "ICLN"), periodSpecs(PriceCorrelation, CorrelationYearToDate)},
	{"digital-asset-tilt", "Diversified portfolio with a digital-asset tilt", sameNameTickers("QQQ", "VWO", "COIN", "FBTC", "IBIT", "ETHW", "RES", "XOM", "DOC", "NKE", "ARKK", "TLT"), periodSpecs(PriceCorrelation, CorrelationYearToDate)},
	{"large-cap-income", "Large-cap equity and income mix", sameNameTickers("BABA", "CSCO", "GOOG", "INTC", "JPM", "MMM", "MSFT", "PFE", "PYPL", "RES", "SOLV", "TLT", "TMUS", "VNQ", "XOM"), periodSpecs(PriceCorrelation, CorrelationMax)},
	{"index", "Index, futures, crypto, and treasury-yield mix", sameNameTickers("BTC-USD", "ETH-USD", "^GSPC", "^IXIC", "^DJI", "^RUT", "GC=F", "QI=F", "CL=F", "^TNX", "^FVX", "^FTSE", "^N225", "^VIX", "HG=F"), periodSpecs(PriceCorrelation, CorrelationOneMonth)},
	{"pair", "BTC, bonds, gold, and Monero pair study", sameNameTickers("BTC-USD", "TLT", "GC=F", "XMR-USD"), periodSpecs(PriceCorrelation, CorrelationFiveYears)},
	{"crypto", "Crypto asset universe", sameNameTickers("BTC-USD", "ETH-USD", "XRP-USD", "ADA-USD", "DOGE-USD", "SOL-USD", "MATIC-USD", "DOT-USD", "ZEC-USD", "BNB-USD", "HEX-USD", "LTC-USD", "SHIB-USD", "AVAX-USD", "UNI7083-USD", "LINK-USD", "ATOM-USD", "XNO-USD", "XMR-USD", "AAVE-USD", "SNX-USD", "CFX-USD", "BAT-USD", "COMP5692-USD", "METIS-USD", "VRSC-USD", "PREMIA-USD", "APT-USD", "FIL-USD", "MKR-USD"), periodSpecs(PriceCorrelation, CorrelationMax)},
	{"market-price-over-time", "Asset price correlations over multiple periods", friendlyTickers("BTC-USD", "BTC-USD", "ETH-USD", "ETH-USD", "^GSPC", "S&P 500", "^IXIC", "NASDAQ", "^DJI", "Dow Jones", "^RUT", "Russell 2000", "GC=F", "Gold", "QI=F", "Silver", "CL=F", "Crude Oil", "HG=F", "Copper", "^TNX", "10 Year Treasury Yield", "^FVX", "5 Year Treasury Yield", "VWO", "VWO"), periodSpecs(PriceCorrelation, CorrelationOneMonth, CorrelationThreeMonths, CorrelationSixMonths, CorrelationOneYear, CorrelationMax)},
	{"market-price-change-over-time", "Asset price-change correlations over multiple periods", friendlyTickers("BTC-USD", "BTC-USD", "ETH-USD", "ETH-USD", "^GSPC", "S&P 500", "RSP", "S&P 500 Equal Weight", "^IXIC", "NASDAQ", "^DJI", "Dow Jones", "^RUT", "Russell 2000", "GC=F", "Gold", "QI=F", "Silver", "CL=F", "Crude Oil", "HG=F", "Copper", "^TNX", "10Y Treasury Yield", "^FVX", "5Y Treasury Yield", "VWO", "VWO"), periodSpecs(SimpleReturnCorrelation, CorrelationOneMonth, CorrelationThreeMonths, CorrelationSixMonths, CorrelationOneYear, CorrelationMax)},
}

// CorrelationPresets 返回按预设定义顺序排列的副本。
func CorrelationPresets() []CorrelationPreset {
	result := make([]CorrelationPreset, len(correlationPresets))
	for i, preset := range correlationPresets {
		result[i] = preset
		result[i].Tickers = append([]TickerLabel(nil), preset.Tickers...)
		result[i].DefaultSpecs = append([]CorrelationAnalysisSpec(nil), preset.DefaultSpecs...)
	}
	return result
}

// ParseCorrelationPreset 解析预设标识，不接受帮助参数。
func ParseCorrelationPreset(value string) (CorrelationPreset, bool) {
	normalized := normalizeAnalysisToken(value)
	for _, preset := range correlationPresets {
		if preset.ID == normalized {
			preset.Tickers = append([]TickerLabel(nil), preset.Tickers...)
			preset.DefaultSpecs = append([]CorrelationAnalysisSpec(nil), preset.DefaultSpecs...)
			return preset, true
		}
	}
	return CorrelationPreset{}, false
}

// IsCorrelationHelp 判断参数是否请求帮助。
func IsCorrelationHelp(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	return value == "-h" || value == "--help" || lower == "help"
}

// AdjustedSeriesLoader 返回单个代码在给定窗口内的原始复权行情。
// HTTP 数据源接入后可将其作为此回调传入。
type AdjustedSeriesLoader func(ticker string, start, end time.Time) (*ta.Series, error)

// LoadCorrelationPortfolio 按预设顺序加载、归一化并严格对齐所有资产。
func LoadCorrelationPortfolio(preset CorrelationPreset, period CorrelationPeriod, end time.Time, loader AdjustedSeriesLoader) (*ta.PortfolioSeries, error) {
	if loader == nil {
		return nil, errors.New("加载相关投资组合需要行情数据提供器")
	}
	start := period.Start(end)
	inputs := make([]ta.PortfolioSeriesInput, 0, len(preset.Tickers))
	for _, item := range preset.Tickers {
		raw, err := loader(item.Ticker, start, end)
		if err != nil {
			return nil, fmt.Errorf("加载 %s 失败：%w", item.Ticker, err)
		}
		if raw == nil || raw.Len() == 0 {
			return nil, fmt.Errorf("Yahoo Finance 未返回 %s 的数据", item.Ticker)
		}
		normalized, err := NormalizeDailySeries(item.Ticker, raw)
		if err != nil {
			return nil, err
		}
		inputs = append(inputs, ta.PortfolioSeriesInput{Asset: item.Ticker, Series: normalized})
	}
	return ta.NewPortfolioSeries(inputs)
}

// PortfolioCorrelationRun 保存一次分析的对齐行情、矩阵及完全链接层次。
type PortfolioCorrelationRun struct {
	Spec         CorrelationAnalysisSpec
	Series       *ta.PortfolioSeries
	Matrix       *ta.PortfolioCorrelationMatrix
	Hierarchy    *ta.PortfolioCorrelationHierarchy
	HierarchyErr error
}

// AnalyzePortfolioCorrelations 按分析类型计算整个对齐窗口的相关矩阵。
func AnalyzePortfolioCorrelations(series *ta.PortfolioSeries, requested CorrelationAnalysisKind) (*ta.PortfolioCorrelationMatrix, error) {
	correlations, err := ta.NewPortfolioCorrelations(series)
	if err != nil {
		return nil, err
	}
	switch requested {
	case PriceCorrelation:
		return correlations.GetPriceMatrix()
	case SimpleReturnCorrelation:
		return correlations.GetSimpleReturnMatrix()
	case LogReturnCorrelation:
		return correlations.GetLogReturnMatrix()
	default:
		return nil, fmt.Errorf("未知相关性分析类型：%d", requested)
	}
}

// RunCorrelationAnalysis 分析一份已对齐的组合及指定分析规格。
func RunCorrelationAnalysis(series *ta.PortfolioSeries, spec CorrelationAnalysisSpec) (PortfolioCorrelationRun, error) {
	if series == nil {
		return PortfolioCorrelationRun{}, errors.New("投资组合相关性分析需要有效序列")
	}
	matrix, err := AnalyzePortfolioCorrelations(series, spec.Kind)
	if err != nil {
		return PortfolioCorrelationRun{}, err
	}
	hierarchy, hierarchyErr := matrix.CompleteLinkage()
	return PortfolioCorrelationRun{Spec: spec, Series: series, Matrix: matrix, Hierarchy: hierarchy, HierarchyErr: hierarchyErr}, nil
}

// RunCorrelationPresetSuite 按预设声明顺序执行所有分析，requestedKind 非空时覆盖各规格类型。
func RunCorrelationPresetSuite(preset CorrelationPreset, requestedKind *CorrelationAnalysisKind, end time.Time, loader AdjustedSeriesLoader) ([]PortfolioCorrelationRun, error) {
	specs := preset.DefaultSpecs
	if requestedKind != nil {
		specs = make([]CorrelationAnalysisSpec, len(preset.DefaultSpecs))
		for i, spec := range preset.DefaultSpecs {
			specs[i] = CorrelationAnalysisSpec{Kind: *requestedKind, Period: spec.Period}
		}
	}
	runs := make([]PortfolioCorrelationRun, 0, len(specs))
	for _, spec := range specs {
		series, err := LoadCorrelationPortfolio(preset, spec.Period, end, loader)
		if err != nil {
			return nil, err
		}
		run, err := RunCorrelationAnalysis(series, spec)
		if err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, nil
}

func correlationLabels(preset CorrelationPreset) map[string]string {
	labels := make(map[string]string, len(preset.Tickers))
	for _, item := range preset.Tickers {
		labels[item.Ticker] = item.Label
	}
	return labels
}

// FormatCorrelationAnalysis 生成矩阵、配对和层次聚类的文本报告。
func FormatCorrelationAnalysis(run PortfolioCorrelationRun, preset CorrelationPreset) (string, error) {
	if run.Series == nil || run.Matrix == nil {
		return "", errors.New("相关分析结果不完整")
	}
	labels := correlationLabels(preset)
	var out strings.Builder
	endTimes := run.Series.EndTimes()
	fmt.Fprintf(&out, "=== %s, period=%s ===\n", run.Spec.Kind, run.Spec.Period)
	fmt.Fprintf(&out, "Aligned daily bars: %d (%s to %s)\n", run.Series.BarCount(), endTimes[0].UTC().Format("2006-01-02T15:04:05Z"), endTimes[len(endTimes)-1].UTC().Format("2006-01-02T15:04:05Z"))
	out.WriteString("Correlation matrix:\n")
	fmt.Fprintf(&out, "%11s", "")
	for _, asset := range run.Matrix.Assets {
		fmt.Fprintf(&out, " %9s", asset)
	}
	out.WriteByte('\n')
	for _, rowAsset := range run.Matrix.Assets {
		fmt.Fprintf(&out, "%11s", rowAsset)
		for _, columnAsset := range run.Matrix.Assets {
			value, err := run.Matrix.GetCoefficient(rowAsset, columnAsset)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&out, " %9.4f", value.Float64())
		}
		fmt.Fprintf(&out, "  %s\n", labels[rowAsset])
	}
	out.WriteString("Pair report:\n")
	for _, pair := range run.Matrix.Pairs() {
		fmt.Fprintf(&out, "  %s / %s: %.4f\n", labels[pair.FirstAsset], labels[pair.SecondAsset], pair.Coefficient.Float64())
	}
	if run.HierarchyErr != nil || run.Hierarchy == nil {
		out.WriteString("Complete-linkage clusters: skipped because the matrix contains non-finite values\n")
		return out.String(), nil
	}
	clusterLabels := make(map[int]string, len(run.Hierarchy.Assets)+len(run.Hierarchy.Merges))
	for index, asset := range run.Hierarchy.Assets {
		clusterLabels[index] = labels[asset]
	}
	out.WriteString("Complete-linkage clusters:\n")
	for index, merge := range run.Hierarchy.Merges {
		left, right := clusterLabels[merge.LeftClusterIndex], clusterLabels[merge.RightClusterIndex]
		fmt.Fprintf(&out, "  %2d. %s + %s distance=%.4f size=%d\n", index+1, left, right, merge.Distance.Float64(), merge.Size)
		clusterLabels[len(run.Hierarchy.Assets)+index] = left + " + " + right
	}
	return out.String(), nil
}

// CorrelationUsage 返回命令用法帮助文本。
func CorrelationUsage() string {
	var out strings.Builder
	out.WriteString("Usage: PortfolioCorrelationAnalysis [preset] [price|simple-return|log-return]\nPresets:\n")
	for _, preset := range correlationPresets {
		fmt.Fprintf(&out, "  %-28s %s\n", preset.ID, preset.Title)
	}
	return out.String()
}

func finiteCorrelationMatrix(matrix *ta.PortfolioCorrelationMatrix) bool {
	for _, pair := range matrix.Pairs() {
		if pair.Coefficient.IsNaN() || math.IsInf(pair.Coefficient.Float64(), 0) {
			return false
		}
	}
	return true
}
