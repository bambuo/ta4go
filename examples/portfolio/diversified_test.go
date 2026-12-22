package portfolio_test

import (
	"bytes"
	"encoding/csv"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/portfolio"
	"github.com/biuware/ta4go/num"
)

func diversifiedRaw(t *testing.T, asset string, closes []float64) *ta.Series {
	t.Helper()
	start := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	bars := make([]ta.Bar, len(closes))
	for i, closeValue := range closes {
		price := correlationNum(t, closeValue)
		half := price.FromFloat(0.5)
		bars[i] = ta.Bar{Period: 24 * time.Hour, End: start.Add(time.Duration(i+1) * 24 * time.Hour),
			Open: price, High: price.Add(half), Low: price.Sub(half), Close: price,
			Volume: num.Int(int64(100 + i)), Amount: num.Int(0)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func diversifiedSeries(t *testing.T) *ta.PortfolioSeries {
	t.Helper()
	assets := []string{"QQQ", "VWO", "COIN", "FBTC", "IBIT"}
	values := [][]float64{
		{100, 101, 102, 101.5, 103, 104, 103, 105, 106, 107, 106.5, 108, 109, 108.5, 110, 111, 112, 113},
		{50, 50.1, 49.9, 50.3, 50.4, 50.2, 50.6, 50.7, 50.5, 50.9, 51, 50.8, 51.2, 51.1, 51.4, 51.5, 51.3, 51.7},
		{200, 207, 198, 215, 190, 220, 185, 225, 180, 230, 175, 235, 170, 240, 165, 245, 160, 250},
		{100, 100.1, 100.2, 100.15, 100.3, 100.25, 100.4, 100.35, 100.5, 100.45, 100.6, 100.55, 100.7, 100.65, 100.8, 100.75, 100.9, 100.85},
		{80, 78, 82, 76, 84, 74, 86, 72, 88, 70, 90, 68, 92, 66, 94, 64, 96, 62},
	}
	inputs := make([]ta.PortfolioSeriesInput, len(assets))
	for i, asset := range assets {
		inputs[i] = ta.PortfolioSeriesInput{Asset: asset, Series: diversifiedRaw(t, asset, values[i])}
	}
	series, err := ta.NewPortfolioSeries(inputs)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func parseNum(t *testing.T, text string) num.Num {
	t.Helper()
	value, err := num.Parse(text)
	if err != nil {
		t.Fatalf("无法解析数值 %q：%v", text, err)
	}
	return value
}

func assertAllocationInvariants(t *testing.T, name string, allocation *ta.PortfolioAllocation, assets []string, maximum *float64) {
	t.Helper()
	if allocation == nil {
		t.Fatalf("%s 配置为空", name)
	}
	sum := 0.0
	seen := map[string]bool{}
	for _, entry := range allocation.TargetWeights() {
		weight := entry.Value.Float64()
		if math.IsNaN(weight) || math.IsInf(weight, 0) || weight < -1e-12 {
			t.Errorf("%s 资产 %s 权重无效：%s", name, entry.Asset, entry.Value)
		}
		if maximum != nil && weight > *maximum+1e-9 {
			t.Errorf("%s 资产 %s 权重 %g 超过上限 %g", name, entry.Asset, weight, *maximum)
		}
		if weight > 1+1e-9 {
			t.Errorf("%s 资产 %s 权重 %g 超过 1", name, entry.Asset, weight)
		}
		if seen[entry.Asset] {
			t.Errorf("%s 资产 %s 权重重复", name, entry.Asset)
		}
		seen[entry.Asset] = true
		sum += weight
		if !closeEnough(allocation.GetTargetWeight(entry.Asset).Float64(), weight, 1e-12) {
			t.Errorf("%s 资产 %s GetTargetWeight 与 TargetWeights 不一致", name, entry.Asset)
		}
	}
	for _, asset := range assets {
		if !seen[asset] {
			t.Errorf("%s 缺少资产 %s 的目标权重", name, asset)
		}
	}
	if !closeEnough(sum, 1, 1e-9) {
		t.Errorf("%s 权重总和为 %g，期望 1", name, sum)
	}
	if !closeEnough(allocation.TotalWeight().Float64(), 1, 1e-9) {
		t.Errorf("%s TotalWeight 为 %s，期望 1", name, allocation.TotalWeight())
	}
	if math.Abs(allocation.CashWeight().Float64()) > 1e-9 {
		t.Errorf("%s 现金权重为 %s，期望 0", name, allocation.CashWeight())
	}
	if weight := allocation.GetTargetWeight("UNKNOWN").Float64(); weight != 0 {
		t.Errorf("%s 未配置资产权重为 %g，期望 0", name, weight)
	}
}

func assertMatrixReportRows(t *testing.T, name string, rows [][]string, matrix *ta.PortfolioCorrelationMatrix, assets []string) {
	t.Helper()
	if len(rows) != len(assets)+1 {
		t.Fatalf("%s 报告行数为 %d，期望 %d", name, len(rows), len(assets)+1)
	}
	header := rows[0]
	if len(header) != len(assets)+1 || header[0] != "asset" {
		t.Fatalf("%s 报告表头为 %v", name, header)
	}
	for i, asset := range assets {
		if header[i+1] != asset {
			t.Errorf("%s 报告表头第 %d 列为 %s，期望 %s", name, i+1, header[i+1], asset)
		}
	}
	for i, row := range rows[1:] {
		if len(row) != len(assets)+1 || row[0] != assets[i] {
			t.Fatalf("%s 第 %d 行为 %v", name, i, row)
		}
		for j, columnAsset := range assets {
			coefficient, err := matrix.GetCoefficient(assets[i], columnAsset)
			if err != nil {
				t.Fatal(err)
			}
			parsed := parseNum(t, row[j+1])
			if !parsed.Equal(coefficient) {
				t.Errorf("%s 单元格 %s/%s 为 %s，矩阵为 %s", name, assets[i], columnAsset, row[j+1], coefficient)
			}
		}
	}
}

func readReportFile(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestDiversifiedPortfolioAnalysisProperties(t *testing.T) {
	series := diversifiedSeries(t)
	result, err := portfolio.AnalyzeDiversifiedPortfolio(series)
	if err != nil {
		t.Fatal(err)
	}
	assets := []string{"QQQ", "VWO", "COIN", "FBTC", "IBIT"}
	if got := series.Assets(); len(got) != len(assets) {
		t.Fatalf("资产数量为 %d，期望 %d", len(got), len(assets))
	} else {
		for i, asset := range assets {
			if got[i] != asset {
				t.Errorf("第 %d 个资产为 %s，期望 %s", i, got[i], asset)
			}
		}
	}
	if series.BarCount() != 18 {
		t.Fatalf("对齐 K 线数量为 %d，期望 18", series.BarCount())
	}
	endTimes := series.EndTimes()
	for i := 1; i < series.BarCount(); i++ {
		if !endTimes[i].After(endTimes[i-1]) {
			t.Fatalf("结束时间未严格递增：%s 后为 %s", endTimes[i-1], endTimes[i])
		}
	}
	if result.Series != series {
		t.Error("分析结果未保留输入序列")
	}
	if !closeEnough(result.MaximumAssetWeight.Float64(), portfolio.DiversifiedMaximumAssetWeight, 1e-12) {
		t.Errorf("最大单一资产权重为 %s，期望 %g", result.MaximumAssetWeight, portfolio.DiversifiedMaximumAssetWeight)
	}
	if result.PriceMatrix == nil || result.ReturnMatrix == nil {
		t.Fatal("分析结果缺少相关矩阵")
	}
	if result.PriceMatrix.Index != series.EndIndex() || result.ReturnMatrix.Index != series.EndIndex() {
		t.Errorf("相关矩阵索引与序列末索引不一致：%d/%d vs %d", result.PriceMatrix.Index, result.ReturnMatrix.Index, series.EndIndex())
	}

	t.Run("矩阵合法性", func(t *testing.T) {
		assertCorrelationMatrixInvariants(t, result.PriceMatrix, assets, series.BarCount())
		// 简单收益率矩阵排除首根预热，观测数比价格矩阵少一。
		assertCorrelationMatrixInvariants(t, result.ReturnMatrix, assets, series.EndIndex())
	})

	t.Run("配置权重", func(t *testing.T) {
		assertAllocationInvariants(t, "等权重", result.EqualWeight, assets, nil)
		for _, entry := range result.EqualWeight.TargetWeights() {
			if !closeEnough(entry.Value.Float64(), 1/float64(len(assets)), 1e-9) {
				t.Errorf("等权重 %s 为 %s，期望 %g", entry.Asset, entry.Value, 1/float64(len(assets)))
			}
		}
		assertAllocationInvariants(t, "无上限最小方差", result.MinimumVariance, assets, nil)
		cap := portfolio.DiversifiedMaximumAssetWeight
		assertAllocationInvariants(t, "上限最小方差", result.CappedMinimumVariance, assets, &cap)

		targetWeights := result.EqualWeight.TargetWeights()
		targetWeights[0].Value = num.Double(99)
		if !closeEnough(result.EqualWeight.GetTargetWeight(assets[0]).Float64(), 1/float64(len(assets)), 1e-9) {
			t.Error("修改 TargetWeights 副本影响了配置")
		}
		for _, allocation := range []*ta.PortfolioAllocation{result.MinimumVariance, result.CappedMinimumVariance} {
			if total := allocation.TotalWeight().Float64(); !closeEnough(total, 1, 1e-9) {
				t.Errorf("最小方差配置总权重为 %g，期望 1", total)
			}
		}
	})

	t.Run("报告行与CSV编码", func(t *testing.T) {
		priceRows, err := portfolio.CorrelationMatrixReportRows(result.PriceMatrix)
		if err != nil {
			t.Fatal(err)
		}
		returnRows, err := portfolio.CorrelationMatrixReportRows(result.ReturnMatrix)
		if err != nil {
			t.Fatal(err)
		}
		assertMatrixReportRows(t, "价格", priceRows, result.PriceMatrix, assets)
		assertMatrixReportRows(t, "收益", returnRows, result.ReturnMatrix, assets)

		allocationRows, err := portfolio.AllocationReportRows(assets, result.EqualWeight, result.MinimumVariance, result.CappedMinimumVariance, result.MaximumAssetWeight)
		if err != nil {
			t.Fatal(err)
		}
		if len(allocationRows) != len(assets)+1 {
			t.Fatalf("配置报告行数为 %d，期望 %d", len(allocationRows), len(assets)+1)
		}
		header := allocationRows[0]
		if len(header) != 4 || header[0] != "asset" || header[1] != "equal_weight" || header[2] != "minimum_variance" ||
			!strings.HasPrefix(header[3], "minimum_variance_capped_") || !strings.HasSuffix(header[3], result.MaximumAssetWeight.String()) {
			t.Errorf("配置报告表头为 %v", header)
		}
		columnSums := [3]float64{}
		for i, row := range allocationRows[1:] {
			if len(row) != 4 || row[0] != assets[i] {
				t.Fatalf("配置报告第 %d 行为 %v", i, row)
			}
			allocations := []*ta.PortfolioAllocation{result.EqualWeight, result.MinimumVariance, result.CappedMinimumVariance}
			for column, allocation := range allocations {
				weight := parseNum(t, row[column+1]).Float64()
				if !closeEnough(weight, allocation.GetTargetWeight(assets[i]).Float64(), 1e-12) {
					t.Errorf("配置报告 %s 第 %d 列权重为 %g", assets[i], column+1, weight)
				}
				if column == 2 && weight > portfolio.DiversifiedMaximumAssetWeight+1e-9 {
					t.Errorf("上限配置 %s 权重 %g 超过上限", assets[i], weight)
				}
				columnSums[column] += weight
			}
		}
		for column, sum := range columnSums {
			if !closeEnough(sum, 1, 1e-9) {
				t.Errorf("配置报告第 %d 列权重和为 %g，期望 1", column+1, sum)
			}
		}

		linkage, err := result.ReturnMatrix.CompleteLinkage()
		if err != nil {
			t.Fatal(err)
		}
		assertHierarchyInvariants(t, linkage, assets)
		linkageRows, err := portfolio.LinkageReportRows(linkage)
		if err != nil {
			t.Fatal(err)
		}
		if len(linkageRows) != len(linkage.Merges)+1 || len(linkageRows) != len(assets) {
			t.Fatalf("层次报告行数为 %d，期望 %d", len(linkageRows), len(assets))
		}
		if header := linkageRows[0]; len(header) != 5 || header[0] != "merge" || header[1] != "left_cluster" ||
			header[2] != "right_cluster" || header[3] != "distance" || header[4] != "size" {
			t.Errorf("层次报告表头为 %v", header)
		}
		for i, row := range linkageRows[1:] {
			if len(row) != 5 {
				t.Fatalf("层次报告第 %d 行列数为 %d", i, len(row))
			}
			merge := linkage.Merges[i]
			if row[0] != strconv.Itoa(i+1) {
				t.Errorf("层次报告第 %d 行序号为 %s", i, row[0])
			}
			left, errLeft := strconv.Atoi(row[1])
			right, errRight := strconv.Atoi(row[2])
			size, errSize := strconv.Atoi(row[4])
			if errLeft != nil || errRight != nil || errSize != nil {
				t.Fatalf("层次报告第 %d 行整数解析失败：%v", i, row)
			}
			if left != merge.LeftClusterIndex || right != merge.RightClusterIndex || size != merge.Size {
				t.Errorf("层次报告第 %d 行与层次结构不一致：%v", i, row)
			}
			if parseNum(t, row[3]).String() != merge.Distance.String() {
				t.Errorf("层次报告第 %d 行距离为 %s，期望 %s", i, row[3], merge.Distance)
			}
			if size > len(assets) || size < 2 {
				t.Errorf("层次报告第 %d 行聚类大小无效：%d", i, size)
			}
		}

		encoded := portfolio.EncodeReportCSV(allocationRows)
		if !strings.HasSuffix(encoded, "\r\n") {
			t.Error("编码后的 CSV 应以 CRLF 结束")
		}
		parsedRows, err := csv.NewReader(strings.NewReader(encoded)).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		if len(parsedRows) != len(allocationRows) {
			t.Fatalf("CSV 回读行数为 %d，期望 %d", len(parsedRows), len(allocationRows))
		}
		for i, row := range allocationRows {
			if len(parsedRows[i]) != len(row) {
				t.Fatalf("CSV 回读第 %d 行列数不一致", i)
			}
			for j, cell := range row {
				if parsedRows[i][j] != cell {
					t.Errorf("CSV 回读第 %d 行第 %d 列为 %q，期望 %q", i, j, parsedRows[i][j], cell)
				}
			}
		}

		specialRows := [][]string{{"plain", "a,b", `a"b`, "line1\nline2"}}
		parsedSpecial, err := csv.NewReader(strings.NewReader(portfolio.EncodeReportCSV(specialRows))).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		if len(parsedSpecial) != 1 || len(parsedSpecial[0]) != len(specialRows[0]) {
			t.Fatalf("特殊 CSV 回读结果形状错误：%v", parsedSpecial)
		}
		for i, cell := range specialRows[0] {
			if parsedSpecial[0][i] != cell {
				t.Errorf("特殊 CSV 字段 %d 回读为 %q，期望 %q", i, parsedSpecial[0][i], cell)
			}
		}
		if got := portfolio.ReportCSVField("plain"); got != "plain" {
			t.Errorf("普通字段编码为 %q", got)
		}
		if got := portfolio.ReportCSVField("a,b"); got != `"a,b"` {
			t.Errorf("含逗号字段编码为 %q", got)
		}
		if got := portfolio.ReportCSVField(`a"b`); got != `"a""b"` {
			t.Errorf("含引号字段编码为 %q", got)
		}
		if got := portfolio.ReportCSVField("a\rb"); got != "\"a\rb\"" {
			t.Errorf("含回车字段编码为 %q", got)
		}
	})

	t.Run("提示与HTML报告", func(t *testing.T) {
		prompt, err := portfolio.DiversifiedAIPromptText(series, result.ReturnMatrix, result.CappedMinimumVariance, result.MaximumAssetWeight)
		if err != nil {
			t.Fatal(err)
		}
		promptAgain, err := portfolio.DiversifiedAIPromptText(series, result.ReturnMatrix, result.CappedMinimumVariance, result.MaximumAssetWeight)
		if err != nil {
			t.Fatal(err)
		}
		if prompt != promptAgain {
			t.Error("AI 提示文本渲染不稳定")
		}
		startText := endTimes[0].UTC().Format("2006-01-02T15:04:05Z")
		endText := endTimes[len(endTimes)-1].UTC().Format("2006-01-02T15:04:05Z")
		for _, required := range []string{
			"# Portfolio analysis review",
			"Assets: " + strings.Join(assets, ", "),
			"- Adjusted daily bars: 18",
			"- Start: " + startText,
			"- End: " + endText,
			"## Recommended allocation (25.00% maximum per asset)",
		} {
			if !strings.Contains(prompt, required) {
				t.Errorf("AI 提示缺少 %q", required)
			}
		}
		for _, asset := range assets {
			if !strings.Contains(prompt, "- "+asset+": ") {
				t.Errorf("AI 提示缺少资产配置行：%s", asset)
			}
		}
		for _, pair := range result.ReturnMatrix.Pairs() {
			line := "- " + pair.FirstAsset + " / " + pair.SecondAsset + ": "
			if !strings.Contains(prompt, line) {
				t.Errorf("AI 提示缺少收益相关行：%s", line)
			}
		}

		withoutExternal, err := portfolio.DiversifiedHTMLReportText(series, result.ReturnMatrix, result.EqualWeight, result.MinimumVariance, result.CappedMinimumVariance, result.MaximumAssetWeight, nil)
		if err != nil {
			t.Fatal(err)
		}
		external := "<script>alert('x' & \"y\")</script>\nline 2"
		withExternal, err := portfolio.DiversifiedHTMLReportText(series, result.ReturnMatrix, result.EqualWeight, result.MinimumVariance, result.CappedMinimumVariance, result.MaximumAssetWeight, &external)
		if err != nil {
			t.Fatal(err)
		}
		withExternalAgain, err := portfolio.DiversifiedHTMLReportText(series, result.ReturnMatrix, result.EqualWeight, result.MinimumVariance, result.CappedMinimumVariance, result.MaximumAssetWeight, &external)
		if err != nil {
			t.Fatal(err)
		}
		if withExternal != withExternalAgain {
			t.Error("HTML 报告渲染不稳定")
		}
		if withoutExternal == withExternal {
			t.Error("传入外部分析文本后 HTML 报告未变化")
		}
		for _, required := range []string{
			"<!doctype html>",
			"<title>Diversified Portfolio Analysis</title>",
			startText,
			endText,
			"18 common observations",
			"25.00%-capped",
			"price-correlation-heatmap.png",
			"return-correlation-dendrogram.png",
			"allocations.csv",
		} {
			if !strings.Contains(withoutExternal, required) {
				t.Errorf("HTML 报告缺少 %q", required)
			}
		}
		if !strings.Contains(withoutExternal, "No external AI response") {
			t.Error("默认 HTML 报告应包含无外部分析提示")
		}
		if strings.Contains(withoutExternal, "<pre class=\"ai-response\">") {
			t.Error("默认 HTML 报告不应包含外部分析区块")
		}
		escaped := "&lt;script&gt;alert(&#39;x&#39; &amp; &quot;y&quot;)&lt;/script&gt;"
		if !strings.Contains(withExternal, escaped) || !strings.Contains(withExternal, "line 2") {
			t.Errorf("HTML 报告未按规则转义外部文本：\n%s", withExternal)
		}
		if strings.Contains(withExternal, "<script>") || strings.Contains(withExternal, external) {
			t.Error("HTML 报告包含未转义的外部文本")
		}
		if got := portfolio.EscapeReportHTML(`&<>"'`); got != "&amp;&lt;&gt;&quot;&#39;" {
			t.Errorf("HTML 转义结果为 %q", got)
		}
		if got := portfolio.EscapeReportHTML("plain"); got != "plain" {
			t.Errorf("普通文本 HTML 转义结果为 %q", got)
		}

		if _, err := portfolio.DiversifiedAIPromptText(nil, result.ReturnMatrix, result.CappedMinimumVariance, result.MaximumAssetWeight); err == nil {
			t.Error("缺少序列时 AI 提示应报错")
		}
		if _, err := portfolio.DiversifiedAIPromptText(series, nil, result.CappedMinimumVariance, result.MaximumAssetWeight); err == nil {
			t.Error("缺少相关矩阵时 AI 提示应报错")
		}
		if _, err := portfolio.DiversifiedAIPromptText(series, result.ReturnMatrix, nil, result.MaximumAssetWeight); err == nil {
			t.Error("缺少配置时 AI 提示应报错")
		}
		if _, err := portfolio.DiversifiedHTMLReportText(nil, result.ReturnMatrix, result.EqualWeight, result.MinimumVariance, result.CappedMinimumVariance, result.MaximumAssetWeight, nil); err == nil {
			t.Error("缺少序列时 HTML 报告应报错")
		}
		if _, err := portfolio.DiversifiedHTMLReportText(series, nil, result.EqualWeight, result.MinimumVariance, result.CappedMinimumVariance, result.MaximumAssetWeight, nil); err == nil {
			t.Error("缺少矩阵时 HTML 报告应报错")
		}
		if _, err := portfolio.DiversifiedHTMLReportText(series, result.ReturnMatrix, nil, result.MinimumVariance, result.CappedMinimumVariance, result.MaximumAssetWeight, nil); err == nil {
			t.Error("缺少等权重配置时 HTML 报告应报错")
		}
	})

	t.Run("数据报告文件", func(t *testing.T) {
		outputDir := t.TempDir()
		paths, err := portfolio.DiversifiedDataReportFiles(outputDir, result, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(paths) != 6 {
			t.Fatalf("数据报告文件数为 %d，期望 6", len(paths))
		}
		expectedNames := map[string]bool{
			portfolio.DiversifiedPriceCorrelations:  true,
			portfolio.DiversifiedReturnCorrelations: true,
			portfolio.DiversifiedAllocationsCSV:     true,
			portfolio.DiversifiedReturnLinkageCSV:   true,
			portfolio.DiversifiedAIPrompt:           true,
			portfolio.DiversifiedHTMLReport:         true,
		}
		seen := map[string]bool{}
		for _, path := range paths {
			base := filepath.Base(path)
			if !expectedNames[base] {
				t.Errorf("出现未预期的报告文件：%s", base)
			}
			if seen[base] {
				t.Errorf("报告文件重复：%s", base)
			}
			seen[base] = true
			info, err := os.Stat(path)
			if err != nil {
				t.Errorf("报告文件不存在：%s：%v", base, err)
			} else if info.Size() == 0 {
				t.Errorf("报告文件为空：%s", base)
			}
		}
		if len(seen) != len(expectedNames) {
			t.Errorf("写入文件集合不完整：%v", seen)
		}

		priceRows, _ := portfolio.CorrelationMatrixReportRows(result.PriceMatrix)
		returnRows, _ := portfolio.CorrelationMatrixReportRows(result.ReturnMatrix)
		allocationRows, _ := portfolio.AllocationReportRows(assets, result.EqualWeight, result.MinimumVariance, result.CappedMinimumVariance, result.MaximumAssetWeight)
		linkage, _ := result.ReturnMatrix.CompleteLinkage()
		linkageRows, _ := portfolio.LinkageReportRows(linkage)
		if got := readReportFile(t, outputDir, portfolio.DiversifiedPriceCorrelations); got != portfolio.EncodeReportCSV(priceRows) {
			t.Error("价格相关 CSV 文件内容与渲染不一致")
		}
		if got := readReportFile(t, outputDir, portfolio.DiversifiedReturnCorrelations); got != portfolio.EncodeReportCSV(returnRows) {
			t.Error("收益相关 CSV 文件内容与渲染不一致")
		}
		if got := readReportFile(t, outputDir, portfolio.DiversifiedAllocationsCSV); got != portfolio.EncodeReportCSV(allocationRows) {
			t.Error("配置 CSV 文件内容与渲染不一致")
		}
		if got := readReportFile(t, outputDir, portfolio.DiversifiedReturnLinkageCSV); got != portfolio.EncodeReportCSV(linkageRows) {
			t.Error("层次 CSV 文件内容与渲染不一致")
		}
		withoutExternal, _ := portfolio.DiversifiedHTMLReportText(series, result.ReturnMatrix, result.EqualWeight, result.MinimumVariance, result.CappedMinimumVariance, result.MaximumAssetWeight, nil)
		if got := readReportFile(t, outputDir, portfolio.DiversifiedHTMLReport); got != withoutExternal {
			t.Error("HTML 文件内容与渲染文本不一致")
		}
		prompt, _ := portfolio.DiversifiedAIPromptText(series, result.ReturnMatrix, result.CappedMinimumVariance, result.MaximumAssetWeight)
		if got := readReportFile(t, outputDir, portfolio.DiversifiedAIPrompt); got != prompt {
			t.Error("AI 提示文件内容与渲染文本不一致")
		}

		external := "external review"
		withExternalDir := t.TempDir()
		if _, err := portfolio.DiversifiedDataReportFiles(withExternalDir, result, &external); err != nil {
			t.Fatal(err)
		}
		expectedExternal, _ := portfolio.DiversifiedHTMLReportText(series, result.ReturnMatrix, result.EqualWeight, result.MinimumVariance, result.CappedMinimumVariance, result.MaximumAssetWeight, &external)
		if got := readReportFile(t, withExternalDir, portfolio.DiversifiedHTMLReport); got != expectedExternal {
			t.Error("写入的外部分析 HTML 与渲染文本不一致")
		}
		if !strings.Contains(readReportFile(t, withExternalDir, portfolio.DiversifiedHTMLReport), "<pre class=\"ai-response\">external review</pre>") {
			t.Error("写入的外部分析未按预期渲染")
		}

		if _, err := portfolio.DiversifiedDataReportFiles("", result, nil); err == nil {
			t.Error("空输出目录应报错")
		}
		if _, err := portfolio.DiversifiedDataReportFiles(t.TempDir(), portfolio.DiversifiedPortfolioResult{}, nil); err == nil {
			t.Error("空结果应报错")
		}
		missingPrice := result
		missingPrice.PriceMatrix = nil
		if _, err := portfolio.DiversifiedDataReportFiles(t.TempDir(), missingPrice, nil); err == nil {
			t.Error("缺少价格矩阵应报错")
		}
		missingReturn := result
		missingReturn.ReturnMatrix = nil
		if _, err := portfolio.DiversifiedDataReportFiles(t.TempDir(), missingReturn, nil); err == nil {
			t.Error("缺少收益矩阵应报错")
		}
	})

	t.Run("重建一致性", func(t *testing.T) {
		rebuiltSeries := diversifiedSeries(t)
		rebuilt, err := portfolio.AnalyzeDiversifiedPortfolio(rebuiltSeries)
		if err != nil {
			t.Fatal(err)
		}
		for _, pair := range []struct {
			name       string
			first, sec *ta.PortfolioCorrelationMatrix
		}{
			{"price", result.PriceMatrix, rebuilt.PriceMatrix},
			{"return", result.ReturnMatrix, rebuilt.ReturnMatrix},
		} {
			for _, rowAsset := range assets {
				for _, columnAsset := range assets {
					left, errLeft := pair.first.GetCoefficient(rowAsset, columnAsset)
					right, errRight := pair.sec.GetCoefficient(rowAsset, columnAsset)
					if errLeft != nil || errRight != nil {
						t.Fatal(errLeft, errRight)
					}
					if left.String() != right.String() {
						t.Errorf("重建后 %s 矩阵 %s/%s 不一致：%s vs %s", pair.name, rowAsset, columnAsset, left, right)
					}
				}
			}
		}
		for _, pair := range []struct {
			name       string
			first, sec *ta.PortfolioAllocation
		}{
			{"equal", result.EqualWeight, rebuilt.EqualWeight},
			{"min", result.MinimumVariance, rebuilt.MinimumVariance},
			{"capped", result.CappedMinimumVariance, rebuilt.CappedMinimumVariance},
		} {
			for _, asset := range assets {
				left := pair.first.GetTargetWeight(asset)
				right := pair.sec.GetTargetWeight(asset)
				if left.String() != right.String() {
					t.Errorf("重建后 %s 配置 %s 权重不一致：%s vs %s", pair.name, asset, left, right)
				}
			}
		}
		leftLinkage, err := result.ReturnMatrix.CompleteLinkage()
		if err != nil {
			t.Fatal(err)
		}
		rightLinkage, err := rebuilt.ReturnMatrix.CompleteLinkage()
		if err != nil {
			t.Fatal(err)
		}
		if len(leftLinkage.Merges) != len(rightLinkage.Merges) {
			t.Fatal("重建后层次合并数量不同")
		}
		for i, merge := range leftLinkage.Merges {
			other := rightLinkage.Merges[i]
			if merge.LeftClusterIndex != other.LeftClusterIndex || merge.RightClusterIndex != other.RightClusterIndex ||
				merge.Size != other.Size || merge.Distance.String() != other.Distance.String() {
				t.Errorf("重建后第 %d 次合并不一致", i)
			}
		}
	})

	if _, err := portfolio.AnalyzeDiversifiedPortfolio(nil); err == nil {
		t.Error("空序列分析应报错")
	}
	if _, err := portfolio.AnalyzeDiversifiedPortfolio(seriesWithoutTwoBars(t)); err == nil {
		t.Error("少于两根 K 线的序列分析应报错")
	}
}

func seriesWithoutTwoBars(t *testing.T) *ta.PortfolioSeries {
	t.Helper()
	terms := []ta.PortfolioSeriesInput{
		{Asset: "AAA", Series: diversifiedRaw(t, "AAA", []float64{100})},
		{Asset: "BBB", Series: diversifiedRaw(t, "BBB", []float64{50})},
	}
	series, err := ta.NewPortfolioSeries(terms)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func TestPortfolioCorrelationChartPNGs(t *testing.T) {
	// 三个资产的合成日线，相关性矩阵有限且层次结构确定。
	base := time.Date(2023, 1, 2, 0, 0, 0, 0, time.UTC)
	assets := []struct {
		name  string
		drift float64
	}{
		{"AAA", 1.0},
		{"BBB", 0.5},
		{"CCC", -0.7},
	}
	inputs := make([]ta.PortfolioSeriesInput, 0, len(assets))
	for _, asset := range assets {
		bars := make([]ta.Bar, 0, 32)
		for day := range 32 {
			open := 100 + asset.drift*float64(day)
			closePrice := 100 + asset.drift*float64(day+1)
			high := closePrice + 0.5
			low := open - 0.5
			bars = append(bars, ta.Bar{Period: 24 * time.Hour,
				End:  base.Add(time.Duration(day) * 24 * time.Hour),
				Open: num.Double(open), High: num.Double(high),
				Low: num.Double(low), Close: num.Double(closePrice), Volume: num.Double(1000)})
		}
		series, err := ta.NewSeries(bars)
		if err != nil {
			t.Fatal(err)
		}
		normalized, err := portfolio.NormalizeDailySeries(asset.name, series)
		if err != nil {
			t.Fatal(err)
		}
		inputs = append(inputs, ta.PortfolioSeriesInput{Asset: asset.name, Series: normalized})
	}
	portfolioSeries, err := ta.NewPortfolioSeries(inputs)
	if err != nil {
		t.Fatal(err)
	}
	correlations, err := ta.NewPortfolioCorrelations(portfolioSeries)
	if err != nil {
		t.Fatal(err)
	}
	priceMatrix, err := correlations.GetPriceMatrix()
	if err != nil {
		t.Fatal(err)
	}
	returnMatrix, err := correlations.GetSimpleReturnMatrix()
	if err != nil {
		t.Fatal(err)
	}
	charts, err := portfolio.RenderCorrelationChartPNGs(priceMatrix, returnMatrix)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{
		portfolio.DiversifiedPriceHeatmap, portfolio.DiversifiedPriceDendrogram,
		portfolio.DiversifiedReturnHeatmap, portfolio.DiversifiedReturnDendrogram,
	}
	for _, name := range expected {
		data, ok := charts[name]
		if !ok {
			t.Fatalf("缺少图表 %s", name)
		}
		decoded, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s 不是有效的 PNG：%v", name, err)
		}
		size := decoded.Bounds().Size()
		if size.X < 200 || size.Y < 200 {
			t.Errorf("%s 尺寸过小：%v", name, size)
		}
	}
	if len(charts) != len(expected) {
		t.Errorf("生成的图表数量为 %d，期望 %d", len(charts), len(expected))
	}
}
