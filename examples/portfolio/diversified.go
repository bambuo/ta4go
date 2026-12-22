package portfolio

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

const (
	DiversifiedPriceHeatmap       = "price-correlation-heatmap.png"
	DiversifiedPriceDendrogram    = "price-correlation-dendrogram.png"
	DiversifiedReturnHeatmap      = "return-correlation-heatmap.png"
	DiversifiedReturnDendrogram   = "return-correlation-dendrogram.png"
	DiversifiedPriceCorrelations  = "price-correlations.csv"
	DiversifiedReturnCorrelations = "return-correlations.csv"
	DiversifiedAllocationsCSV     = "allocations.csv"
	DiversifiedReturnLinkageCSV   = "return-linkage.csv"
	DiversifiedHTMLReport         = "report.html"
	DiversifiedAIPrompt           = "ai-analysis-prompt.md"
	DiversifiedMaximumAssetWeight = 0.25
)

// DiversifiedTickers 是年度匿名投资组合分析示例的资产顺序。
var DiversifiedTickers = []string{"QQQ", "VWO", "COIN", "FBTC", "IBIT", "ETHW", "RES", "XOM", "DOC", "NKE", "ARKK", "TLT"}

// DiversifiedPortfolioResult 保存相关矩阵与三种目标配置。
type DiversifiedPortfolioResult struct {
	Series                *ta.PortfolioSeries
	PriceMatrix           *ta.PortfolioCorrelationMatrix
	ReturnMatrix          *ta.PortfolioCorrelationMatrix
	EqualWeight           *ta.PortfolioAllocation
	MinimumVariance       *ta.PortfolioAllocation
	CappedMinimumVariance *ta.PortfolioAllocation
	MaximumAssetWeight    num.Num
}

// LoadDiversifiedPortfolio 按年初至今窗口加载并归一化示例中的十二个资产。
func LoadDiversifiedPortfolio(end time.Time, loader AdjustedSeriesLoader) (*ta.PortfolioSeries, error) {
	preset := CorrelationPreset{ID: "digital-asset-tilt", Tickers: sameNameTickers(DiversifiedTickers...)}
	return LoadCorrelationPortfolio(preset, CorrelationYearToDate, end, loader)
}

// AnalyzeDiversifiedPortfolio 计算价格和简单收益矩阵、等权重及无上限/25% 上限最小方差配置。
func AnalyzeDiversifiedPortfolio(series *ta.PortfolioSeries) (DiversifiedPortfolioResult, error) {
	if series == nil || series.BarCount() < 2 {
		return DiversifiedPortfolioResult{}, errors.New("多元化投资组合分析需要至少两根对齐行情")
	}
	correlations, err := ta.NewPortfolioCorrelations(series)
	if err != nil {
		return DiversifiedPortfolioResult{}, err
	}
	priceMatrix, err := correlations.GetPriceMatrix()
	if err != nil {
		return DiversifiedPortfolioResult{}, err
	}
	returnMatrix, err := correlations.GetSimpleReturnMatrix()
	if err != nil {
		return DiversifiedPortfolioResult{}, err
	}
	one := series.NumPrototype().FromFloat(1)
	assets := series.Assets()
	equalInputs := make([]ta.WeightedValue[string], len(assets))
	for i, asset := range assets {
		equalInputs[i] = ta.WeightedValue[string]{Value: asset, Weight: one}
	}
	equalWeight, err := ta.NewNormalizedPortfolioAllocation(equalInputs)
	if err != nil {
		return DiversifiedPortfolioResult{}, err
	}
	optimizer, err := ta.NewMinimumVarianceOptimizer(series)
	if err != nil {
		return DiversifiedPortfolioResult{}, err
	}
	minimumVariance, err := optimizer.Optimize()
	if err != nil {
		return DiversifiedPortfolioResult{}, err
	}
	capWeights, err := num.Parse("0.25")
	if err != nil {
		return DiversifiedPortfolioResult{}, err
	}
	cappedOptimizer, err := ta.NewMinimumVarianceOptimizerWithCap(series, capWeights)
	if err != nil {
		return DiversifiedPortfolioResult{}, err
	}
	capped, err := cappedOptimizer.Optimize()
	if err != nil {
		return DiversifiedPortfolioResult{}, err
	}
	return DiversifiedPortfolioResult{
		Series: series, PriceMatrix: priceMatrix, ReturnMatrix: returnMatrix,
		EqualWeight: equalWeight, MinimumVariance: minimumVariance,
		CappedMinimumVariance: capped, MaximumAssetWeight: series.ToPortfolioNum(capWeights),
	}, nil
}

func requireDefinedCorrelationMatrix(name string, matrix *ta.PortfolioCorrelationMatrix) error {
	if matrix == nil {
		return fmt.Errorf("%s 不能为空", name)
	}
	for _, pair := range matrix.Pairs() {
		value := pair.Coefficient
		if value.IsNaN() || math.IsInf(value.Float64(), 0) {
			return fmt.Errorf("%s 在 %s / %s 上存在未定义相关系数，请移除窗口内价格恒定的资产", name, pair.FirstAsset, pair.SecondAsset)
		}
	}
	return nil
}

// CorrelationMatrixReportRows 生成资产×资产矩阵的 CSV 行，数值保留完整十进制文本。
func CorrelationMatrixReportRows(matrix *ta.PortfolioCorrelationMatrix) ([][]string, error) {
	if matrix == nil {
		return nil, errors.New("相关矩阵不能为空")
	}
	header := append([]string{"asset"}, matrix.Assets...)
	rows := [][]string{header}
	for _, rowAsset := range matrix.Assets {
		row := []string{rowAsset}
		for _, columnAsset := range matrix.Assets {
			coefficient, err := matrix.GetCoefficient(rowAsset, columnAsset)
			if err != nil {
				return nil, err
			}
			row = append(row, coefficient.String())
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// AllocationReportRows 生成等权重、无上限最小方差和上限最小方差配置行。
func AllocationReportRows(assets []string, equalWeight, minimumVariance, cappedMinimumVariance *ta.PortfolioAllocation, maximumAssetWeight num.Num) ([][]string, error) {
	if equalWeight == nil || minimumVariance == nil || cappedMinimumVariance == nil {
		return nil, errors.New("投资组合配置报告需要三种配置")
	}
	rows := [][]string{{"asset", "equal_weight", "minimum_variance", "minimum_variance_capped_" + maximumAssetWeight.String()}}
	for _, asset := range assets {
		rows = append(rows, []string{asset, equalWeight.GetTargetWeight(asset).String(), minimumVariance.GetTargetWeight(asset).String(), cappedMinimumVariance.GetTargetWeight(asset).String()})
	}
	return rows, nil
}

// LinkageReportRows 生成完全链接层次合并 CSV 行。
func LinkageReportRows(hierarchy *ta.PortfolioCorrelationHierarchy) ([][]string, error) {
	if hierarchy == nil {
		return nil, errors.New("层次聚类结果不能为空")
	}
	rows := [][]string{{"merge", "left_cluster", "right_cluster", "distance", "size"}}
	for index, merge := range hierarchy.Merges {
		rows = append(rows, []string{fmt.Sprint(index + 1), fmt.Sprint(merge.LeftClusterIndex), fmt.Sprint(merge.RightClusterIndex), merge.Distance.String(), fmt.Sprint(merge.Size)})
	}
	return rows, nil
}

// ReportCSVField 仅在字段包含逗号、引号或换行时加引号。
func ReportCSVField(value string) string {
	if strings.ContainsAny(value, ",\"\n\r") {
		return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
	}
	return value
}

// EncodeReportCSV 使用 CRLF 行结束符编码报告 CSV。
func EncodeReportCSV(rows [][]string) string {
	var out strings.Builder
	for _, row := range rows {
		for column, value := range row {
			if column > 0 {
				out.WriteByte(',')
			}
			out.WriteString(ReportCSVField(value))
		}
		out.WriteString("\r\n")
	}
	return out.String()
}

func reportPercent(value num.Num) string {
	return fmt.Sprintf("%.2f%%", value.Float64()*100)
}

func appendMarkdownAllocation(out *strings.Builder, assets []string, allocation *ta.PortfolioAllocation) {
	for _, asset := range assets {
		fmt.Fprintf(out, "- %s: %s\n", asset, reportPercent(allocation.GetTargetWeight(asset)))
	}
}

// DiversifiedAIPromptText 生成供外部分析使用的提示文本。
func DiversifiedAIPromptText(series *ta.PortfolioSeries, returnMatrix *ta.PortfolioCorrelationMatrix, recommendation *ta.PortfolioAllocation, maximumAssetWeight num.Num) (string, error) {
	if series == nil || returnMatrix == nil || recommendation == nil {
		return "", errors.New("AI 分析提示缺少投资组合数据")
	}
	endTimes := series.EndTimes()
	var out strings.Builder
	out.WriteString("# Portfolio analysis review\n\nReview this anonymous, long-only portfolio analysis. Explain diversification strengths, concentration\nrisks, highly correlated holdings, and practical limitations. Do not infer an account owner and do not\npresent the output as personalized financial advice.\n\n## Data window\n\n")
	out.WriteString("- Assets: " + strings.Join(series.Assets(), ", ") + "\n")
	fmt.Fprintf(&out, "- Adjusted daily bars: %d\n", series.BarCount())
	out.WriteString("- Start: " + endTimes[0].UTC().Format("2006-01-02T15:04:05Z") + "\n")
	out.WriteString("- End: " + endTimes[len(endTimes)-1].UTC().Format("2006-01-02T15:04:05Z") + "\n\n")
	out.WriteString("## Recommended allocation (" + reportPercent(maximumAssetWeight) + " maximum per asset)\n\n")
	appendMarkdownAllocation(&out, series.Assets(), recommendation)
	out.WriteString("\n## Simple-return correlations\n\n")
	for _, pair := range returnMatrix.Pairs() {
		fmt.Fprintf(&out, "- %s / %s: %.4f\n", pair.FirstAsset, pair.SecondAsset, pair.Coefficient.Float64())
	}
	return out.String(), nil
}

// EscapeReportHTML 对 HTML 特殊字符执行五个转义替换。
func EscapeReportHTML(value string) string {
	replacer := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")
	return replacer.Replace(value)
}

func allocationTableHTML(assets []string, equalWeight, minimumVariance, cappedMinimumVariance *ta.PortfolioAllocation, maximumAssetWeight num.Num) string {
	var html strings.Builder
	html.WriteString("<div class=\"table-wrap\"><table><thead><tr><th>Asset</th><th>Equal</th><th>Minimum variance</th><th class=\"recommended\">" + reportPercent(maximumAssetWeight) + " capped</th></tr></thead><tbody>")
	for _, asset := range assets {
		html.WriteString("<tr><td>" + EscapeReportHTML(asset) + "</td><td>" + reportPercent(equalWeight.GetTargetWeight(asset)) + "</td><td>" + reportPercent(minimumVariance.GetTargetWeight(asset)) + "</td><td class=\"recommended\">" + reportPercent(cappedMinimumVariance.GetTargetWeight(asset)) + "</td></tr>")
	}
	html.WriteString("</tbody></table></div>")
	return html.String()
}

const diversifiedHTMLTemplate = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Diversified Portfolio Analysis</title>
  <style>
    body { font-family: system-ui, sans-serif; margin: 0; color: #202124; background: #fafaf8; }
    main { max-width: 1180px; margin: auto; padding: 28px; }
    h1, h2 { color: #17252a; }
    .meta { color: #5f6368; }
    .charts { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 460px), 1fr)); gap: 18px; }
    figure { margin: 0; }
    img { width: 100%; height: auto; border: 1px solid #d9d9d4; }
    .table-wrap { overflow-x: auto; }
    table { width: 100%; min-width: 640px; border-collapse: collapse; margin: 12px 0 24px; }
    th, td { padding: 7px 10px; border-bottom: 1px solid #ddd; text-align: right; }
    th:first-child, td:first-child { text-align: left; }
    .recommended { background: #e8f4ef; }
    .ai-response { white-space: pre-wrap; overflow-wrap: anywhere; padding: 16px; background: #f0f2f1; }
    code { font-family: ui-monospace, monospace; }
  </style>
</head>
<body><main>
  <h1>Diversified Portfolio Analysis</h1>
  <p class="meta">Adjusted daily data from @START@ through @END@, @BARS@ common observations.</p>
  <p>This report compares equal weight, unconstrained minimum variance, and a practical @CAP@-capped
  minimum-variance allocation. The capped result is the recommendation shown here; it is analytical
  research, not personalized financial advice.</p>
  <h2>Allocation comparison</h2>
  @ALLOCATION_TABLE@
  <h2>Correlation highlights</h2>
  <p>The largest absolute simple-return relationship is @FIRST@ / @SECOND@ at @COEFFICIENT@. Review both the heatmap and
  hierarchy before treating apparently distinct tickers as independent risk sources.</p>
  <div class="charts">
    <figure><img src="@PRICE_HEATMAP@" alt="Annotated adjusted-price correlation heatmap"></figure>
    <figure><img src="@PRICE_DENDROGRAM@" alt="Adjusted-price complete-linkage dendrogram"></figure>
    <figure><img src="@RETURN_HEATMAP@" alt="Annotated simple-return correlation heatmap"></figure>
    <figure><img src="@RETURN_DENDROGRAM@" alt="Simple-return complete-linkage dendrogram"></figure>
  </div>
  <h2>External AI analysis</h2>
  @AI_SECTION@
  <p>Raw data as CSV: <a href="@PRICE_CSV@">price correlations</a>, <a href="@RETURN_CSV@">return correlations</a>,
  <a href="@ALLOC_CSV@">allocations</a>, and <a href="@LINKAGE_CSV@">return linkage merges</a>.</p>
</main></body></html>
`

// DiversifiedHTMLReportText 生成完整的 HTML 分析报告文档。
func DiversifiedHTMLReportText(series *ta.PortfolioSeries, returnMatrix *ta.PortfolioCorrelationMatrix, equalWeight, minimumVariance, cappedMinimumVariance *ta.PortfolioAllocation, maximumAssetWeight num.Num, externalAnalysis *string) (string, error) {
	if series == nil || returnMatrix == nil || equalWeight == nil || minimumVariance == nil || cappedMinimumVariance == nil {
		return "", errors.New("HTML 报告缺少投资组合数据")
	}
	pairs := returnMatrix.Pairs()
	if len(pairs) == 0 {
		return "", errors.New("HTML 报告需要至少一对资产相关系数")
	}
	strongest := pairs[0]
	for _, pair := range pairs[1:] {
		if strongest.AbsoluteCoefficient().Less(pair.AbsoluteCoefficient()) {
			strongest = pair
		}
	}
	aiSection := "<p>No external AI response was supplied. Use <code>ai-analysis-prompt.md</code> with your preferred model, then rerun with <code>--ai-analysis=&lt;file&gt;</code>.</p>"
	if externalAnalysis != nil {
		aiSection = "<pre class=\"ai-response\">" + EscapeReportHTML(*externalAnalysis) + "</pre>"
	}
	endTimes := series.EndTimes()
	replacements := map[string]string{
		"@START@": endTimes[0].UTC().Format("2006-01-02T15:04:05Z"),
		"@END@":   endTimes[len(endTimes)-1].UTC().Format("2006-01-02T15:04:05Z"),
		"@BARS@":  fmt.Sprint(series.BarCount()), "@CAP@": reportPercent(maximumAssetWeight),
		"@ALLOCATION_TABLE@": allocationTableHTML(series.Assets(), equalWeight, minimumVariance, cappedMinimumVariance, maximumAssetWeight),
		"@FIRST@":            EscapeReportHTML(strongest.FirstAsset), "@SECOND@": EscapeReportHTML(strongest.SecondAsset),
		"@COEFFICIENT@": fmt.Sprintf("%.3f", strongest.Coefficient.Float64()), "@AI_SECTION@": aiSection,
		"@PRICE_HEATMAP@": DiversifiedPriceHeatmap, "@PRICE_DENDROGRAM@": DiversifiedPriceDendrogram,
		"@RETURN_HEATMAP@": DiversifiedReturnHeatmap, "@RETURN_DENDROGRAM@": DiversifiedReturnDendrogram,
		"@PRICE_CSV@": DiversifiedPriceCorrelations, "@RETURN_CSV@": DiversifiedReturnCorrelations,
		"@ALLOC_CSV@": DiversifiedAllocationsCSV, "@LINKAGE_CSV@": DiversifiedReturnLinkageCSV,
	}
	text := diversifiedHTMLTemplate
	for key, value := range replacements {
		text = strings.ReplaceAll(text, key, value)
	}
	return text, nil
}

// DiversifiedDataReportFiles 保存 CSV、提示和 HTML，返回各文件路径。图表由独立图表工作流生成。
func DiversifiedDataReportFiles(outputDirectory string, result DiversifiedPortfolioResult, externalAnalysis *string) ([]string, error) {
	if outputDirectory == "" || result.Series == nil {
		return nil, errors.New("投资组合数据报告需要有效输出目录和结果")
	}
	if err := requireDefinedCorrelationMatrix("priceMatrix", result.PriceMatrix); err != nil {
		return nil, err
	}
	if err := requireDefinedCorrelationMatrix("returnMatrix", result.ReturnMatrix); err != nil {
		return nil, err
	}
	hierarchy, err := result.ReturnMatrix.CompleteLinkage()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(outputDirectory, 0o755); err != nil {
		return nil, fmt.Errorf("创建报告目录失败：%w", err)
	}
	priceRows, _ := CorrelationMatrixReportRows(result.PriceMatrix)
	returnRows, _ := CorrelationMatrixReportRows(result.ReturnMatrix)
	allocationRows, _ := AllocationReportRows(result.Series.Assets(), result.EqualWeight, result.MinimumVariance, result.CappedMinimumVariance, result.MaximumAssetWeight)
	linkageRows, _ := LinkageReportRows(hierarchy)
	prompt, err := DiversifiedAIPromptText(result.Series, result.ReturnMatrix, result.CappedMinimumVariance, result.MaximumAssetWeight)
	if err != nil {
		return nil, err
	}
	htmlText, err := DiversifiedHTMLReportText(result.Series, result.ReturnMatrix, result.EqualWeight, result.MinimumVariance, result.CappedMinimumVariance, result.MaximumAssetWeight, externalAnalysis)
	if err != nil {
		return nil, err
	}
	files := []struct{ name, content string }{
		{DiversifiedPriceCorrelations, EncodeReportCSV(priceRows)}, {DiversifiedReturnCorrelations, EncodeReportCSV(returnRows)},
		{DiversifiedAllocationsCSV, EncodeReportCSV(allocationRows)}, {DiversifiedReturnLinkageCSV, EncodeReportCSV(linkageRows)},
		{DiversifiedAIPrompt, prompt}, {DiversifiedHTMLReport, htmlText},
	}
	paths := make([]string, 0, len(files))
	for _, file := range files {
		path := filepath.Join(outputDirectory, file.name)
		if err := os.WriteFile(path, []byte(file.content), 0o644); err != nil {
			return nil, fmt.Errorf("写入报告文件 %s 失败：%w", path, err)
		}
		paths = append(paths, path)
	}
	return paths, nil
}
