package doc_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/doc"
	"github.com/biuware/ta4go/num"
)

func docSeries(t *testing.T) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, 0, 120)
	for index := range 120 {
		price := 100 + math.Sin(float64(index)/5.0)*10
		value := num.Double(price)
		bars = append(bars, ta.Bar{Period: time.Minute, End: time.Unix(int64(index+1)*60, 0),
			Open: value, High: num.Double(price + 1), Low: num.Double(price - 1),
			Close: value, Volume: num.Double(100)})
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func collectJSONTypes(value any, types map[string]bool) {
	switch node := value.(type) {
	case map[string]any:
		if typeName, ok := node["type"].(string); ok && typeName != "" {
			types[typeName] = true
		}
		for _, child := range node {
			collectJSONTypes(child, types)
		}
	case []any:
		for _, child := range node {
			collectJSONTypes(child, types)
		}
	}
}

func TestSerializationExamplesProperties(t *testing.T) {
	series := docSeries(t)
	examples, err := doc.GenerateSerializationExamples(series)
	if err != nil {
		t.Fatal(err)
	}
	outputs := map[string]string{
		"indicator": examples.Indicator,
		"rule":      examples.Rule,
		"strategy":  examples.Strategy,
	}
	expectedTypes := map[string][]string{
		"indicator": {"RSIIndicator", "ClosePriceIndicator"},
		"rule": {"AndRule", "OverIndicatorRule", "UnderIndicatorRule",
			"ConstantIndicator", "RSIIndicator"},
		"strategy": {"BaseStrategy", "CrossedUpIndicatorRule", "CrossedDownIndicatorRule",
			"EMAIndicator", "ClosePriceIndicator"},
	}
	for name, text := range outputs {
		if strings.TrimSpace(text) == "" {
			t.Errorf("%s JSON 不应为空", name)
			continue
		}
		var decoded any
		if err := json.Unmarshal([]byte(text), &decoded); err != nil {
			t.Errorf("%s JSON 无效：%v", name, err)
			continue
		}
		object, ok := decoded.(map[string]any)
		if !ok {
			t.Errorf("%s JSON 顶层应为对象，实际为 %T", name, decoded)
			continue
		}
		if typeName, ok := object["type"].(string); !ok || typeName == "" {
			t.Errorf("%s JSON 缺少非空 type 字段", name)
		}
		types := map[string]bool{}
		collectJSONTypes(decoded, types)
		for _, want := range expectedTypes[name] {
			if !types[want] {
				t.Errorf("%s JSON 缺少类型 %s，实际类型：%v", name, want, types)
			}
		}
	}
	if examples.Indicator == examples.Rule || examples.Rule == examples.Strategy ||
		examples.Indicator == examples.Strategy {
		t.Error("三段序列化 JSON 应互不相同")
	}

	repeated, err := doc.GenerateSerializationExamples(series)
	if err != nil {
		t.Fatal(err)
	}
	if repeated != examples {
		t.Error("序列化示例重复生成结果不一致")
	}
}

func TestSerializationExamplesRoundTrip(t *testing.T) {
	series := docSeries(t)
	examples, err := doc.GenerateSerializationExamples(series)
	if err != nil {
		t.Fatal(err)
	}

	indicator, err := ta.IndicatorSerializationFromJSON(series, examples.Indicator)
	if err != nil {
		t.Fatalf("指标 JSON 反序列化失败：%v", err)
	}
	indicatorJSON, err := ta.IndicatorSerializationToJSON(indicator)
	if err != nil {
		t.Fatalf("指标重新序列化失败：%v", err)
	}
	if indicatorJSON != examples.Indicator {
		t.Errorf("指标往返 JSON 不一致：\n%s\n%s", indicatorJSON, examples.Indicator)
	}

	ruleDescriptor, err := ta.ComponentSerializationParse(examples.Rule)
	if err != nil {
		t.Fatalf("规则描述符解析失败：%v", err)
	}
	rule, err := ta.RuleSerializationFromDescriptor(series, ruleDescriptor)
	if err != nil {
		t.Fatalf("规则反序列化失败：%v", err)
	}
	ruleJSON, err := ta.RuleSerializationToJSONWithDescriptor(rule, ruleDescriptor)
	if err != nil {
		t.Fatalf("规则重新序列化失败：%v", err)
	}
	if ruleJSON != examples.Rule {
		t.Errorf("规则往返 JSON 不一致：\n%s\n%s", ruleJSON, examples.Rule)
	}
	rsi := series.Close().RSI(14)
	fifty, eighty := num.Double(50), num.Double(80)
	for index := range series.Len() {
		value := rsi.Value(index)
		want := !value.IsNaN() && fifty.Less(value) && value.Less(eighty)
		if got := rule(index); got != want {
			t.Fatalf("第 %d 根规则结果 %v，按 RSI 区间应为 %v（RSI=%s）",
				index, got, want, value.String())
		}
	}

	strategy, err := ta.StrategySerializationFromJSON(series, examples.Strategy)
	if err != nil {
		t.Fatalf("策略反序列化失败：%v", err)
	}
	if strategy.Name != "EMA Crossover" {
		t.Errorf("策略名称为 %q，应为 EMA Crossover", strategy.Name)
	}
	strategyJSON, err := ta.StrategySerializationToJSON(strategy)
	if err != nil {
		t.Fatalf("策略重新序列化失败：%v", err)
	}
	if strategyJSON != examples.Strategy {
		t.Errorf("策略往返 JSON 不一致：\n%s\n%s", strategyJSON, examples.Strategy)
	}
	entry, exit := strategy.Entry, strategy.Exit
	if entry == nil || exit == nil {
		t.Fatal("策略缺少开仓或平仓规则")
	}
	entrySignals, exitSignals := 0, 0
	for index := range series.Len() {
		if entry(index) {
			entrySignals++
		}
		if exit(index) {
			exitSignals++
		}
	}
	if entrySignals == 0 || exitSignals == 0 {
		t.Errorf("EMA 交叉策略在正弦行情上应同时产生开平仓信号，实际开仓 %d 次、平仓 %d 次",
			entrySignals, exitSignals)
	}
}

func TestExtractCodeSnippetBehavior(t *testing.T) {
	dir := t.TempDir()
	sample := filepath.Join(dir, "sample.java")
	source := "public class Sample {\n    void demo() {\n        // START_SNIPPET: demo-id\n        if (ready) {\n            runOnce();\n                runTwice();\n        }\n        // END_SNIPPET: demo-id\n    }\n}\n"
	if err := os.WriteFile(sample, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	snippet, ok := doc.ExtractCodeSnippet(sample, "demo-id")
	if !ok {
		t.Fatal("片段提取失败")
	}
	want := "if (ready) {\n    runOnce();\n        runTwice();\n}"
	if snippet != want {
		t.Errorf("片段内容不符：\n得到 %q\n期望 %q", snippet, want)
	}
	repeated, ok := doc.ExtractCodeSnippet(sample, "demo-id")
	if !ok || repeated != snippet {
		t.Errorf("重复提取结果不一致：%q / %q", repeated, snippet)
	}
	if _, ok := doc.ExtractCodeSnippet(sample, "missing"); ok {
		t.Error("缺失标记的片段应当提取失败")
	}
	if _, ok := doc.ExtractCodeSnippet(filepath.Join(dir, "missing.java"), "demo-id"); ok {
		t.Error("缺失源文件应当提取失败")
	}
	unterminated := filepath.Join(dir, "unterminated.java")
	if err := os.WriteFile(unterminated, []byte("// START_SNIPPET: open\ncode();\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc.ExtractCodeSnippet(unterminated, "open"); ok {
		t.Error("缺少结束标记的片段应当提取失败")
	}
}

func TestUpdateReadmeSnippetsBehavior(t *testing.T) {
	dir := t.TempDir()
	source := "class S {\n    // START_SNIPPET: ema-crossover\n    alpha();\n    beta();\n    // END_SNIPPET: ema-crossover\n}\n"
	sourcePath := filepath.Join(dir, "S.java")
	if err := os.WriteFile(sourcePath, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	readmePath := filepath.Join(dir, "README.md")
	readme := "# Title\n\n<!-- START_SNIPPET: ema-crossover -->\nold\n<!-- END_SNIPPET: ema-crossover -->\n"
	if err := os.WriteFile(readmePath, []byte(readme), 0o644); err != nil {
		t.Fatal(err)
	}
	updated, err := doc.UpdateReadmeSnippets(readmePath, sourcePath, "java")
	if err != nil || !updated {
		t.Fatalf("README 更新失败：%v（updated=%v）", err, updated)
	}
	content, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	for _, fragment := range []string{"```java\nalpha();\nbeta();\n```"} {
		if !strings.Contains(text, fragment) {
			t.Errorf("README 更新后缺少 %q：%q", fragment, text)
		}
	}
	if strings.Contains(text, "old\n") {
		t.Errorf("README 旧内容未替换：%q", text)
	}
	again, err := doc.UpdateReadmeSnippets(readmePath, sourcePath, "java")
	if err != nil {
		t.Fatalf("二次更新失败：%v", err)
	}
	if again {
		t.Error("内容已是最新时不应再次报告更新")
	}
	after, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != text {
		t.Error("幂等更新修改了 README 内容")
	}

	untouchedPath := filepath.Join(dir, "README-untouched.md")
	untouched := "# No Markers\n\nplain text\n"
	if err := os.WriteFile(untouchedPath, []byte(untouched), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := doc.UpdateReadmeSnippets(untouchedPath, sourcePath, "java")
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Error("无标记的 README 不应当被报告更新")
	}
	kept, err := os.ReadFile(untouchedPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(kept) != untouched {
		t.Error("无标记的 README 内容不应改变")
	}

	// CRLF 的 README 保持 CRLF。
	crlfPath := filepath.Join(dir, "README2.md")
	if err := os.WriteFile(crlfPath, []byte("<!-- START_SNIPPET: ema-crossover -->\r\nold\r\n<!-- END_SNIPPET: ema-crossover -->\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := doc.UpdateReadmeSnippets(crlfPath, sourcePath, "java"); err != nil {
		t.Fatal(err)
	}
	crlfContent, _ := os.ReadFile(crlfPath)
	if !strings.Contains(string(crlfContent), "```java\r\nalpha();") {
		t.Errorf("CRLF README 应保持 CRLF：%q", string(crlfContent))
	}
	if doc.DetectPreferredLineSeparator("a\r\nb\r\nc") != "\r\n" {
		t.Error("CRLF 检测失败")
	}
	if doc.DetectPreferredLineSeparator("a\nb\nc\nd") != "\n" {
		t.Error("LF 检测失败")
	}
	if doc.NormalizeLineSeparators("a\r\nb\rc\nd", "\r\n") != "a\r\nb\r\nc\r\nd" {
		t.Error("行分隔符归一失败")
	}
}

func TestReadmeCharts(t *testing.T) {
	bitstamp := filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources",
		"Bitstamp-BTC-USD-PT5M-20131125_20131201.csv")
	output := t.TempDir()
	results := map[string]doc.ReadmeChartResult{}
	result, err := doc.GenerateEmaCrossoverChart(bitstamp, output)
	if err != nil {
		t.Fatal(err)
	}
	results["ema-crossover-readme"] = result
	result, err = doc.GenerateRsiStrategyChart(bitstamp, output)
	if err != nil {
		t.Fatal(err)
	}
	results["rsi-strategy-readme"] = result
	result, err = doc.GenerateStrategyPerformanceChart(bitstamp, output)
	if err != nil {
		t.Fatal(err)
	}
	results["strategy-performance-readme"] = result
	result, err = doc.GenerateAdvancedStrategyChart(bitstamp, output)
	if err != nil {
		t.Fatal(err)
	}
	results["advanced-strategy-readme"] = result
	seenPaths := map[string]bool{}
	for name, chart := range results {
		if !strings.HasSuffix(chart.Path, name+".png") {
			t.Errorf("图表 %s 的路径不符：%s", name, chart.Path)
		}
		if seenPaths[chart.Path] {
			t.Errorf("图表 %s 复用了已有输出路径：%s", name, chart.Path)
		}
		seenPaths[chart.Path] = true
		if chart.Positions < 0 {
			t.Errorf("图表 %s 的已平仓数量不应为负：%d", name, chart.Positions)
		}
		if strings.TrimSpace(chart.Strategy) == "" {
			t.Errorf("图表 %s 缺少策略名称", name)
		}
		data, err := os.ReadFile(chart.Path)
		if err != nil {
			t.Errorf("图表 %s 未保存：%v", name, err)
			continue
		}
		if len(data) <= 8 || string(data[:8]) != "\x89PNG\r\n\x1a\n" {
			t.Errorf("图表 %s 不是有效的 PNG 文件（%d 字节）", name, len(data))
		}
	}
}
