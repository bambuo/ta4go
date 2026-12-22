package portfolio_test

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/portfolio"
	"github.com/biuware/ta4go/num"
)

func correlationNum(t *testing.T, value float64) num.Num {
	t.Helper()
	parsed, err := num.Parse(num.Double(value).String())
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func correlationRaw(t *testing.T, closes []float64, duplicateIndex int) *ta.Series {
	t.Helper()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var bars []ta.Bar
	for i, closePrice := range closes {
		end := start.Add(time.Duration(i+1) * 24 * time.Hour)
		price := correlationNum(t, closePrice)
		one, three := price.FromFloat(1), price.FromFloat(3)
		bars = append(bars, ta.Bar{Period: 24 * time.Hour, End: end,
			Open: price.Sub(one), High: price.Add(price.FromFloat(2)), Low: price.Sub(three), Close: price,
			Volume: num.Int(int64(100 + i)), Amount: num.Int(int64(1000 + i))})
		if i == duplicateIndex {
			p5, p8, p6, p1 := price.FromFloat(5), price.FromFloat(8), price.FromFloat(6), price.FromFloat(1)
			bars = append(bars, ta.Bar{Period: time.Hour, End: end.Add(3 * time.Hour), Open: price.Add(p5), High: price.Add(p8), Low: price.Add(p1), Close: price.Add(p6), Volume: num.Int(900), Amount: num.Int(9000)})
		}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func normalizedCorrelationPortfolio(t *testing.T) (*ta.PortfolioSeries, map[string]*ta.Series) {
	t.Helper()
	closes := map[string]struct {
		values    []float64
		duplicate int
	}{
		"AAA": {[]float64{100, 102, 101, 105, 107, 106, 110, 108, 112, 115, 113, 118}, 3},
		"BBB": {[]float64{50, 50.5, 51, 51.2, 52, 52.1, 52.5, 53, 53.2, 53.8, 54, 54.4}, -1},
		"CCC": {[]float64{200, 198, 203, 199, 205, 202, 208, 207, 212, 210, 214, 217}, 7},
	}
	normalizedByAsset := make(map[string]*ta.Series, len(closes))
	var inputs []ta.PortfolioSeriesInput
	for _, asset := range []string{"AAA", "BBB", "CCC"} {
		item := closes[asset]
		normalized, err := portfolio.NormalizeDailySeries(asset, correlationRaw(t, item.values, item.duplicate))
		if err != nil {
			t.Fatal(err)
		}
		normalizedByAsset[asset] = normalized
		inputs = append(inputs, ta.PortfolioSeriesInput{Asset: asset, Series: normalized})
	}
	series, err := ta.NewPortfolioSeries(inputs)
	if err != nil {
		t.Fatal(err)
	}
	return series, normalizedByAsset
}

func assertCorrelationMatrixInvariants(t *testing.T, matrix *ta.PortfolioCorrelationMatrix, assets []string, barCount int) {
	t.Helper()
	if matrix == nil {
		t.Fatal("相关矩阵为空")
	}
	if len(matrix.Assets) != len(assets) {
		t.Fatalf("矩阵资产数为 %d，期望 %d", len(matrix.Assets), len(assets))
	}
	for i, asset := range assets {
		if matrix.Assets[i] != asset {
			t.Errorf("矩阵第 %d 个资产为 %s，期望 %s", i, matrix.Assets[i], asset)
		}
	}
	if matrix.BarCount != barCount {
		t.Errorf("矩阵 BarCount 为 %d，期望 %d", matrix.BarCount, barCount)
	}
	if matrix.SampleType != ta.Population {
		t.Errorf("矩阵样本类型为 %v，期望总体", matrix.SampleType)
	}
	if matrix.CountOfUnstableBars < 0 {
		t.Errorf("矩阵预热 K 线数为负：%d", matrix.CountOfUnstableBars)
	}
	for _, first := range assets {
		for _, second := range assets {
			value, err := matrix.GetCoefficient(first, second)
			if err != nil {
				t.Fatal(err)
			}
			numeric := value.Float64()
			if math.IsNaN(numeric) || math.IsInf(numeric, 0) {
				t.Errorf("系数 %s/%s 非有限：%s", first, second, value)
				continue
			}
			if numeric < -1-1e-9 || numeric > 1+1e-9 {
				t.Errorf("系数 %s/%s 超出 [-1,1]：%s", first, second, value)
			}
			if first == second && !closeEnough(numeric, 1, 1e-12) {
				t.Errorf("对角线系数 %s/%s 为 %s，期望 1", first, second, value)
			}
			reverse, err := matrix.GetCoefficient(second, first)
			if err != nil {
				t.Fatal(err)
			}
			if !closeEnough(numeric, reverse.Float64(), 1e-12) {
				t.Errorf("矩阵不对称：%s/%s=%s 与 %s/%s=%s", first, second, value, second, first, reverse)
			}
		}
	}
	pairs := matrix.Pairs()
	if expected := len(assets) * (len(assets) - 1) / 2; len(pairs) != expected {
		t.Errorf("配对数量为 %d，期望 %d", len(pairs), expected)
	}
	for _, pair := range pairs {
		direct, err := matrix.GetCoefficient(pair.FirstAsset, pair.SecondAsset)
		if err != nil {
			t.Fatal(err)
		}
		if !closeEnough(pair.Coefficient.Float64(), direct.Float64(), 1e-12) {
			t.Errorf("配对 %s/%s 系数与矩阵不一致", pair.FirstAsset, pair.SecondAsset)
		}
	}
	if _, err := matrix.GetCoefficient(assets[0], "UNKNOWN"); err == nil {
		t.Error("查询未知资产应报错")
	}
	// Pairs 返回副本，修改它不应影响矩阵。
	if len(pairs) > 0 {
		pairs[0].Coefficient = num.Double(12345)
		fresh := matrix.Pairs()
		if fresh[0].Coefficient.Float64() == 12345 {
			t.Error("修改 Pairs 副本影响了相关矩阵")
		}
	}
}

func assertHierarchyInvariants(t *testing.T, hierarchy *ta.PortfolioCorrelationHierarchy, assets []string) {
	t.Helper()
	if hierarchy == nil {
		t.Fatal("层次聚类为空")
	}
	if len(hierarchy.Merges) != len(assets)-1 {
		t.Fatalf("层次合并次数为 %d，期望 %d", len(hierarchy.Merges), len(assets)-1)
	}
	sizes := make([]int, len(assets), len(assets)+len(hierarchy.Merges))
	for i := range assets {
		sizes[i] = 1
	}
	for i, merge := range hierarchy.Merges {
		if merge.LeftClusterIndex < 0 || merge.LeftClusterIndex >= len(assets)+i {
			t.Errorf("第 %d 次合并左索引越界：%d", i, merge.LeftClusterIndex)
		}
		if merge.RightClusterIndex < 0 || merge.RightClusterIndex >= len(assets)+i {
			t.Errorf("第 %d 次合并右索引越界：%d", i, merge.RightClusterIndex)
		}
		if merge.LeftClusterIndex == merge.RightClusterIndex {
			t.Errorf("第 %d 次合并左右索引相同：%d", i, merge.LeftClusterIndex)
		}
		if merge.Distance.Float64() < -1e-12 || math.IsNaN(merge.Distance.Float64()) || math.IsInf(merge.Distance.Float64(), 0) {
			t.Errorf("第 %d 次合并距离无效：%s", i, merge.Distance)
		}
		if i > 0 && merge.Distance.Float64()+1e-12 < hierarchy.Merges[i-1].Distance.Float64() {
			t.Errorf("完全链接合并距离未单调不减：第 %d 次 %s 小于前一次 %s", i, merge.Distance, hierarchy.Merges[i-1].Distance)
		}
		expectedSize := 0
		for _, clusterIndex := range []int{merge.LeftClusterIndex, merge.RightClusterIndex} {
			if clusterIndex < len(sizes) {
				expectedSize += sizes[clusterIndex]
			}
		}
		if merge.Size != expectedSize {
			t.Errorf("第 %d 次合并大小为 %d，期望 %d", i, merge.Size, expectedSize)
		}
		sizes = append(sizes, merge.Size)
	}
	if len(sizes) > 0 && sizes[len(sizes)-1] != len(assets) {
		t.Errorf("根聚类大小为 %d，期望 %d", sizes[len(sizes)-1], len(assets))
	}
	if len(hierarchy.LeafOrder) != len(assets) {
		t.Errorf("叶顺序数量为 %d，期望 %d", len(hierarchy.LeafOrder), len(assets))
	}
	seen := map[string]bool{}
	for _, leaf := range hierarchy.LeafOrder {
		seen[leaf] = true
	}
	for _, asset := range assets {
		if !seen[asset] {
			t.Errorf("叶顺序缺少资产 %s", asset)
		}
	}
}

func TestCorrelationAnalysisProperties(t *testing.T) {
	series, normalizedByAsset := normalizedCorrelationPortfolio(t)
	assets := []string{"AAA", "BBB", "CCC"}
	if got := series.Assets(); len(got) != len(assets) || got[0] != "AAA" || got[1] != "BBB" || got[2] != "CCC" {
		t.Fatalf("投资组合资产顺序为 %v，期望 %v", got, assets)
	}
	if series.BarCount() != 12 {
		t.Fatalf("对齐 K 线数量为 %d，期望 12", series.BarCount())
	}
	seriesEndTimes := series.EndTimes()
	for i := 1; i < len(seriesEndTimes); i++ {
		if !seriesEndTimes[i].After(seriesEndTimes[i-1]) {
			t.Fatalf("对齐结束时间未严格递增：%s 后为 %s", seriesEndTimes[i-1], seriesEndTimes[i])
		}
	}
	for _, asset := range assets {
		normalized := normalizedByAsset[asset]
		if normalized.Len() != 12 {
			t.Fatalf("%s 归一化日线数量为 %d，期望 12", asset, normalized.Len())
		}
		for i := range normalized.Len() {
			bar := normalized.Bar(i)
			if bar.Period != 24*time.Hour {
				t.Errorf("%s 第 %d 根周期为 %s，期望 24h", asset, i, bar.Period)
			}
			if !bar.End.Equal(bar.End.UTC().Truncate(24 * time.Hour)) {
				t.Errorf("%s 第 %d 根结束时间未落在 UTC 午夜：%s", asset, i, bar.End)
			}
			if i > 0 && !bar.End.After(normalized.Bar(i-1).End) {
				t.Errorf("%s 归一化结束时间未递增", asset)
			}
			portfolioBar, err := series.Bar(asset, i)
			if err != nil {
				t.Fatal(err)
			}
			if !portfolioBar.End.Equal(bar.End) || portfolioBar.Close.Float64() != bar.Close.Float64() {
				t.Errorf("%s 第 %d 根对齐 K 线与归一化行情不一致", asset, i)
			}
			closePrice, err := series.ClosePrice(asset, i)
			if err != nil {
				t.Fatal(err)
			}
			if closePrice.Float64() != bar.Close.Float64() {
				t.Errorf("%s 第 %d 根收盘价不一致：%s vs %s", asset, i, closePrice, bar.Close)
			}
			if !seriesEndTimes[i].Equal(bar.End) {
				t.Errorf("%s 第 %d 根结束时间与组合结束时间不一致", asset, i)
			}
		}
	}
	// 同一 UTC 日的重复 K 线保留最后一条（含其 OHLCV）。
	duplicateDay := normalizedByAsset["AAA"].Bar(3)
	if !closeEnough(duplicateDay.Close.Float64(), 111, 1e-12) ||
		duplicateDay.Volume.Float64() != 900 ||
		duplicateDay.Amount.Float64() != 9000 {
		t.Errorf("重复日期应保留最后一条 K 线，实际 %+v", duplicateDay)
	}

	labelsPreset := portfolio.CorrelationPreset{Tickers: []portfolio.TickerLabel{{Ticker: "AAA", Label: "Alpha & Co"}, {Ticker: "BBB", Label: "Beta <Bond>"}, {Ticker: "CCC", Label: "Gamma"}}}
	for _, kind := range []portfolio.CorrelationAnalysisKind{portfolio.PriceCorrelation, portfolio.SimpleReturnCorrelation, portfolio.LogReturnCorrelation} {
		t.Run(kind.String(), func(t *testing.T) {
			spec := portfolio.CorrelationAnalysisSpec{Kind: kind, Period: portfolio.CorrelationMax}
			run, err := portfolio.RunCorrelationAnalysis(series, spec)
			if err != nil {
				t.Fatal(err)
			}
			if run.Spec != spec {
				t.Errorf("运行规格为 %+v，期望 %+v", run.Spec, spec)
			}
			if run.Series != series {
				t.Error("运行结果未保留输入序列")
			}
			if run.HierarchyErr != nil {
				t.Fatalf("有限矩阵不应产生层次错误：%v", run.HierarchyErr)
			}
			expectedBarCount := series.BarCount()
			if kind != portfolio.PriceCorrelation {
				// 收益率矩阵排除首根 K 线的预热观测。
				expectedBarCount = series.EndIndex()
			}
			assertCorrelationMatrixInvariants(t, run.Matrix, assets, expectedBarCount)
			if run.Matrix.Index != series.EndIndex() {
				t.Errorf("矩阵索引为 %d，期望 %d", run.Matrix.Index, series.EndIndex())
			}
			assertHierarchyInvariants(t, run.Hierarchy, assets)

			// 重复运行应产生完全一致的矩阵和层次结构。
			repeated, err := portfolio.RunCorrelationAnalysis(series, spec)
			if err != nil {
				t.Fatal(err)
			}
			for _, first := range assets {
				for _, second := range assets {
					a, _ := run.Matrix.GetCoefficient(first, second)
					b, _ := repeated.Matrix.GetCoefficient(first, second)
					if a.String() != b.String() {
						t.Errorf("重复运行系数 %s/%s 变化：%s vs %s", first, second, a, b)
					}
				}
			}
			if len(run.Hierarchy.Merges) != len(repeated.Hierarchy.Merges) {
				t.Fatal("重复运行合并次数不同")
			}
			for i, merge := range run.Hierarchy.Merges {
				other := repeated.Hierarchy.Merges[i]
				if merge.LeftClusterIndex != other.LeftClusterIndex || merge.RightClusterIndex != other.RightClusterIndex ||
					merge.Size != other.Size || merge.Distance.String() != other.Distance.String() {
					t.Errorf("重复运行第 %d 次合并不一致", i)
				}
			}

			report, err := portfolio.FormatCorrelationAnalysis(run, labelsPreset)
			if err != nil {
				t.Fatal(err)
			}
			reportAgain, err := portfolio.FormatCorrelationAnalysis(run, labelsPreset)
			if err != nil {
				t.Fatal(err)
			}
			if report != reportAgain {
				t.Error("同一次分析的报告渲染不稳定")
			}
			for _, required := range []string{
				"=== " + kind.String() + ", period=max ===",
				"Aligned daily bars: 12 (",
				"Correlation matrix:",
				"Pair report:",
				"Complete-linkage clusters:",
				"Alpha & Co",
				"Beta <Bond>",
				"Gamma",
			} {
				if !strings.Contains(report, required) {
					t.Errorf("报告缺少 %q：\n%s", required, report)
				}
			}
			if got := strings.Count(report, " / "); got != 3 {
				t.Errorf("配对报告行数为 %d，期望 3", got)
			}
			if got := strings.Count(report, "distance="); got != 2 {
				t.Errorf("层次距离出现次数为 %d，期望 2", got)
			}
			if got := strings.Count(report, "size="); got != 2 {
				t.Errorf("层次大小出现次数为 %d，期望 2", got)
			}
		})
	}

	if _, err := portfolio.RunCorrelationAnalysis(nil, portfolio.CorrelationAnalysisSpec{Kind: portfolio.PriceCorrelation, Period: portfolio.CorrelationMax}); err == nil {
		t.Error("空序列应报错")
	}
	if _, err := portfolio.RunCorrelationAnalysis(series, portfolio.CorrelationAnalysisSpec{Kind: portfolio.CorrelationAnalysisKind(99), Period: portfolio.CorrelationMax}); err == nil {
		t.Error("未知分析类型应报错")
	}
	if _, err := portfolio.FormatCorrelationAnalysis(portfolio.PortfolioCorrelationRun{}, labelsPreset); err == nil {
		t.Error("不完整运行结果格式化应报错")
	}
}

func TestCorrelationCoefficientExtremes(t *testing.T) {
	closesA := []float64{10, 11, 12, 13, 14}
	closesB := []float64{14, 13, 12, 11, 10}
	buildPortfolio := func(t *testing.T, second []float64) *ta.PortfolioSeries {
		t.Helper()
		firstSeries, err := portfolio.NormalizeDailySeries("A", correlationRaw(t, closesA, -1))
		if err != nil {
			t.Fatal(err)
		}
		secondSeries, err := portfolio.NormalizeDailySeries("B", correlationRaw(t, second, -1))
		if err != nil {
			t.Fatal(err)
		}
		series, err := ta.NewPortfolioSeries([]ta.PortfolioSeriesInput{
			{Asset: "A", Series: firstSeries},
			{Asset: "B", Series: secondSeries},
		})
		if err != nil {
			t.Fatal(err)
		}
		return series
	}
	same := buildPortfolio(t, closesA)
	for _, kind := range []portfolio.CorrelationAnalysisKind{portfolio.PriceCorrelation, portfolio.SimpleReturnCorrelation, portfolio.LogReturnCorrelation} {
		matrix, err := portfolio.AnalyzePortfolioCorrelations(same, kind)
		if err != nil {
			t.Fatal(err)
		}
		coefficient, err := matrix.GetCoefficient("A", "B")
		if err != nil {
			t.Fatal(err)
		}
		if !closeEnough(coefficient.Float64(), 1, 1e-9) {
			t.Errorf("同向线性序列在 %s 下相关系数为 %s，期望 1", kind, coefficient)
		}
	}
	opposite := buildPortfolio(t, closesB)
	priceMatrix, err := portfolio.AnalyzePortfolioCorrelations(opposite, portfolio.PriceCorrelation)
	if err != nil {
		t.Fatal(err)
	}
	coefficient, err := priceMatrix.GetCoefficient("A", "B")
	if err != nil {
		t.Fatal(err)
	}
	if !closeEnough(coefficient.Float64(), -1, 1e-9) {
		t.Errorf("反向线性价格序列价格相关系数为 %s，期望 -1", coefficient)
	}
}

func TestCorrelationLoadAndPresetSuiteProperties(t *testing.T) {
	end := time.Date(2026, 7, 23, 12, 30, 0, 0, time.UTC)
	type loaderCall struct {
		ticker     string
		start, end time.Time
	}
	portableSeries := func(start time.Time, closes []float64) *ta.Series {
		bars := make([]ta.Bar, len(closes))
		for i, closeValue := range closes {
			price := num.Double(closeValue)
			bars[i] = ta.Bar{Period: 24 * time.Hour, End: start.Add(time.Duration(i+1) * 24 * time.Hour),
				Open: price, High: price, Low: price, Close: price, Volume: num.Double(100)}
		}
		series, err := ta.NewSeries(bars)
		if err != nil {
			t.Fatal(err)
		}
		return series
	}
	calls := make([]loaderCall, 0)
	loader := func(ticker string, start, queryEnd time.Time) (*ta.Series, error) {
		calls = append(calls, loaderCall{ticker: ticker, start: start, end: queryEnd})
		if ticker == "AAA" {
			return portableSeries(start, []float64{100, 101, 103, 102, 105}), nil
		}
		return portableSeries(start, []float64{50, 50.5, 51, 52, 51.5}), nil
	}
	preset := portfolio.CorrelationPreset{
		ID:      "unit-test",
		Title:   "Unit test preset",
		Tickers: []portfolio.TickerLabel{{Ticker: "AAA", Label: "Alpha"}, {Ticker: "BBB", Label: "Beta"}},
		DefaultSpecs: []portfolio.CorrelationAnalysisSpec{
			{Kind: portfolio.PriceCorrelation, Period: portfolio.CorrelationMax},
			{Kind: portfolio.SimpleReturnCorrelation, Period: portfolio.CorrelationOneMonth},
		},
	}
	series, err := portfolio.LoadCorrelationPortfolio(preset, portfolio.CorrelationMax, end, loader)
	if err != nil {
		t.Fatal(err)
	}
	if got := series.Assets(); len(got) != 2 || got[0] != "AAA" || got[1] != "BBB" {
		t.Fatalf("加载后资产顺序为 %v", got)
	}
	if series.BarCount() != 5 {
		t.Fatalf("加载后 K 线数量为 %d，期望 5", series.BarCount())
	}
	if len(calls) != 2 {
		t.Fatalf("加载器调用次数为 %d，期望 2", len(calls))
	}
	for _, call := range calls {
		if !call.end.Equal(end) {
			t.Errorf("%s 加载结束时间 %s，期望 %s", call.ticker, call.end, end)
		}
		if !call.start.Equal(portfolio.CorrelationMax.Start(end)) {
			t.Errorf("%s 加载起始时间 %s，期望 %s", call.ticker, call.start, portfolio.CorrelationMax.Start(end))
		}
	}

	calls = calls[:0]
	runs, err := portfolio.RunCorrelationPresetSuite(preset, nil, end, loader)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != len(preset.DefaultSpecs) {
		t.Fatalf("预设套件运行次数为 %d，期望 %d", len(runs), len(preset.DefaultSpecs))
	}
	if len(calls) != 2*len(preset.DefaultSpecs) {
		t.Errorf("预设套件加载器调用次数为 %d，期望 %d", len(calls), 2*len(preset.DefaultSpecs))
	}
	for i, run := range runs {
		if run.Spec != preset.DefaultSpecs[i] {
			t.Errorf("第 %d 次运行规格为 %+v，期望 %+v", i, run.Spec, preset.DefaultSpecs[i])
		}
		if run.Series == nil || run.Matrix == nil || run.HierarchyErr != nil {
			t.Fatalf("第 %d 次运行结果不完整：%v", i, run.HierarchyErr)
		}
		expectedBarCount := run.Series.BarCount()
		if run.Spec.Kind != portfolio.PriceCorrelation {
			expectedBarCount = run.Series.EndIndex()
		}
		assertCorrelationMatrixInvariants(t, run.Matrix, []string{"AAA", "BBB"}, expectedBarCount)
		assertHierarchyInvariants(t, run.Hierarchy, []string{"AAA", "BBB"})
	}
	// 默认规格的窗口应分别对应各自周期起点。
	if len(calls) >= 4 {
		if !calls[0].start.Equal(portfolio.CorrelationMax.Start(end)) || !calls[1].start.Equal(portfolio.CorrelationMax.Start(end)) {
			t.Errorf("max 规格传入的起点错误：%s / %s", calls[0].start, calls[1].start)
		}
		if !calls[2].start.Equal(portfolio.CorrelationOneMonth.Start(end)) || !calls[3].start.Equal(portfolio.CorrelationOneMonth.Start(end)) {
			t.Errorf("1mo 规格传入的起点错误：%s / %s", calls[2].start, calls[3].start)
		}
	}

	override := portfolio.LogReturnCorrelation
	overridden, err := portfolio.RunCorrelationPresetSuite(preset, &override, end, loader)
	if err != nil {
		t.Fatal(err)
	}
	if len(overridden) != len(preset.DefaultSpecs) {
		t.Fatalf("覆盖类型后运行次数为 %d", len(overridden))
	}
	for i, run := range overridden {
		if run.Spec.Kind != override {
			t.Errorf("第 %d 次运行类型为 %s，期望 log-return", i, run.Spec.Kind)
		}
		if run.Spec.Period != preset.DefaultSpecs[i].Period {
			t.Errorf("第 %d 次运行周期为 %s，期望 %s", i, run.Spec.Period, preset.DefaultSpecs[i].Period)
		}
	}

	failing := func(string, time.Time, time.Time) (*ta.Series, error) {
		return nil, errors.New("provider down")
	}
	if _, err := portfolio.LoadCorrelationPortfolio(preset, portfolio.CorrelationMax, end, failing); err == nil {
		t.Error("行情提供器失败应报错")
	} else if !strings.Contains(err.Error(), "AAA") {
		t.Errorf("加载错误应包含失败代码，实际：%v", err)
	}
}

func TestCorrelationPresetsAndPeriods(t *testing.T) {
	presets := portfolio.CorrelationPresets()
	if len(presets) != 9 {
		t.Fatalf("预设数量为 %d，期望 9", len(presets))
	}
	wantIDs := []string{"diversified-stocks-bonds", "balanced-etfs", "digital-asset-tilt", "large-cap-income", "index", "pair", "crypto", "market-price-over-time", "market-price-change-over-time"}
	seenIDs := map[string]bool{}
	for i, preset := range presets {
		if preset.ID != wantIDs[i] {
			t.Errorf("第 %d 个预设为 %s，期望 %s", i, preset.ID, wantIDs[i])
		}
		if preset.Title == "" || len(preset.Tickers) == 0 || len(preset.DefaultSpecs) == 0 {
			t.Errorf("预设 %s 元数据不完整", preset.ID)
		}
		if seenIDs[preset.ID] {
			t.Errorf("预设 ID 重复：%s", preset.ID)
		}
		seenIDs[preset.ID] = true
		for _, spec := range preset.DefaultSpecs {
			if _, err := portfolio.ParseCorrelationAnalysisKind(spec.Kind.String()); err != nil {
				t.Errorf("预设 %s 的分析类型 %s 无法往返解析：%v", preset.ID, spec.Kind, err)
			}
			if spec.Period.String() == "" {
				t.Errorf("预设 %s 存在空周期标签", preset.ID)
			}
		}
		parsed, ok := portfolio.ParseCorrelationPreset(strings.ToUpper(strings.ReplaceAll(preset.ID, "-", "_")))
		if !ok || parsed.ID != preset.ID {
			t.Errorf("预设 %s 无法规范化解析", preset.ID)
		}
	}
	if preset, ok := portfolio.ParseCorrelationPreset("help"); ok || preset.ID != "" {
		t.Fatal("help 不应解析为预设")
	}
	for _, value := range []string{"-h", "--help", "HELP"} {
		if !portfolio.IsCorrelationHelp(value) {
			t.Errorf("%s 应识别为帮助参数", value)
		}
	}
	// CorrelationPresets 返回副本，修改它不应污染后续读取。
	originalLabel := presets[0].Tickers[0].Label
	originalPeriod := presets[0].DefaultSpecs[0].Period
	presets[0].Tickers[0].Label = "TAMPERED"
	presets[0].DefaultSpecs[0].Period = portfolio.CorrelationOneMonth
	fresh := portfolio.CorrelationPresets()
	if fresh[0].Tickers[0].Label != originalLabel || fresh[0].DefaultSpecs[0].Period != originalPeriod {
		t.Error("修改 CorrelationPresets 返回值影响了预设源数据")
	}
	parsedPreset, ok := portfolio.ParseCorrelationPreset(wantIDs[0])
	if !ok {
		t.Fatal("无法解析首个预设")
	}
	parsedPreset.Tickers[0].Label = "TAMPERED"
	reparsed, ok := portfolio.ParseCorrelationPreset(wantIDs[0])
	if !ok || reparsed.Tickers[0].Label == "TAMPERED" {
		t.Error("修改 ParseCorrelationPreset 返回值影响了预设源数据")
	}

	end := time.Date(2026, 7, 23, 12, 30, 0, 0, time.UTC)
	checks := []struct {
		period portfolio.CorrelationPeriod
		label  string
		start  time.Time
	}{
		{portfolio.CorrelationOneMonth, "1mo", end.Add(-31 * 24 * time.Hour)},
		{portfolio.CorrelationThreeMonths, "3mo", end.Add(-93 * 24 * time.Hour)},
		{portfolio.CorrelationSixMonths, "6mo", end.Add(-186 * 24 * time.Hour)},
		{portfolio.CorrelationOneYear, "1y", end.Add(-366 * 24 * time.Hour)},
		{portfolio.CorrelationFiveYears, "5y", end.Add(-5 * 366 * 24 * time.Hour)},
		{portfolio.CorrelationYearToDate, "ytd", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		{portfolio.CorrelationMax, "max", time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)},
	}
	for _, check := range checks {
		if check.period.String() != check.label || !check.period.Start(end).Equal(check.start) {
			t.Errorf("周期 %s 起点为 %s，期望 %s", check.label, check.period.Start(end), check.start)
		}
	}
	for i := 1; i <= 4; i++ {
		if !checks[i].period.Start(end).Before(checks[i-1].period.Start(end)) {
			t.Errorf("周期 %s 起点应早于 %s", checks[i].label, checks[i-1].label)
		}
	}
	if !checks[6].period.Start(end).Before(checks[4].period.Start(end)) {
		t.Error("max 周期起点应早于 5y")
	}
	if !checks[5].period.Start(end).Equal(time.Date(end.Year(), time.January, 1, 0, 0, 0, 0, time.UTC)) {
		t.Error("ytd 周期起点应为当年 1 月 1 日")
	}
	for _, raw := range []string{"price", "SIMPLE_RETURN", " log-return "} {
		kind, err := portfolio.ParseCorrelationAnalysisKind(raw)
		if err != nil {
			t.Errorf("分析类型 %q 应可解析：%v", raw, err)
			continue
		}
		if kind.String() == "" {
			t.Errorf("分析类型 %q 解析后标签为空", raw)
		}
	}
	if _, err := portfolio.ParseCorrelationAnalysisKind("unknown"); err == nil {
		t.Fatal("未知分析类型应报错")
	}
	if _, err := portfolio.LoadCorrelationPortfolio(presets[0], portfolio.CorrelationMax, end, nil); err == nil {
		t.Fatal("缺少加载器应报错")
	}
	if _, err := portfolio.LoadCorrelationPortfolio(presets[0], portfolio.CorrelationMax, end, func(string, time.Time, time.Time) (*ta.Series, error) { return nil, nil }); err == nil {
		t.Fatal("空行情应报错")
	}
	usage := portfolio.CorrelationUsage()
	if !strings.Contains(usage, "Usage: PortfolioCorrelationAnalysis") || !strings.Contains(usage, "market-price-change-over-time") {
		t.Errorf("用法文本不完整：%s", usage)
	}
}
