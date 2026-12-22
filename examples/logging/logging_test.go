package logging_test

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/datasources"
	"github.com/biuware/ta4go/examples/logging"
)

func TestStrategyExecutionLoggingProperties(t *testing.T) {
	resource := logging.BitstampResource()
	series, err := datasources.LoadBitstampSeries(resource)
	if err != nil || series == nil || series.Len() == 0 {
		t.Fatalf("加载 Bitstamp 行情失败：%v", err)
	}
	var output strings.Builder
	result, err := logging.RunStrategyExecutionLogging(resource, &output)
	if err != nil {
		t.Fatal(err)
	}
	if result.Bars != series.Len() {
		t.Errorf("K 线数量为 %d，行情序列长度为 %d", result.Bars, series.Len())
	}
	if result.Positions < 0 || result.Positions > result.Bars {
		t.Errorf("已平仓数量 %d 超出合法范围 [0, %d]", result.Positions, result.Bars)
	}
	if len(result.TraceLines) == 0 {
		t.Fatal("追踪日志为空")
	}
	for index, line := range result.TraceLines {
		if !strings.HasPrefix(line, "TRACE ") && !strings.HasPrefix(line, "DEBUG ") {
			t.Errorf("第 %d 条日志缺少级别前缀：%q", index, line)
		}
		if !strings.Contains(line, " - ") {
			t.Errorf("第 %d 条日志缺少记录器名称段：%q", index, line)
		}
	}
	if !strings.Contains(result.TraceLines[0], "Running strategy (indexes: ") {
		t.Errorf("首条追踪日志应包含策略执行区间：%q", result.TraceLines[0])
	}
	indexes, side, found := result.TraceHeadings()
	if !found {
		t.Fatal("没有捕获回测追踪日志")
	}
	wantIndexes := "0 -> " + strconv.Itoa(result.Bars-1)
	if indexes != wantIndexes {
		t.Errorf("追踪区间为 %q，应为完整区间 %q", indexes, wantIndexes)
	}
	if side != "BUY" && side != "SELL" {
		t.Errorf("起始方向为 %q，应为 BUY 或 SELL", side)
	}

	lines := strings.Split(strings.TrimSuffix(output.String(), "\n"), "\n")
	if len(lines) != len(result.TraceLines)+4 {
		t.Fatalf("输出共 %d 行，应为追踪日志 %d 行加 4 行摘要", len(lines), len(result.TraceLines))
	}
	summary := map[string]string{}
	for _, line := range lines[len(result.TraceLines):] {
		key, value, ok := strings.Cut(line, ",")
		if !ok {
			t.Errorf("摘要行格式不符：%q", line)
			continue
		}
		summary[key] = value
	}
	if summary["bars"] != strconv.Itoa(result.Bars) {
		t.Errorf("输出 bars=%q，应为 %d", summary["bars"], result.Bars)
	}
	if summary["positions"] != strconv.Itoa(result.Positions) {
		t.Errorf("输出 positions=%q，应为 %d", summary["positions"], result.Positions)
	}
	if summary["strategyName"] == "" {
		t.Error("输出 strategyName 不应为空")
	}
	if unstable, err := strconv.Atoi(summary["unstable"]); err != nil || unstable < 0 {
		t.Errorf("输出 unstable=%q 应为非负整数：%v", summary["unstable"], err)
	}

	repeated, err := logging.RunStrategyExecutionLogging(resource, nil)
	if err != nil {
		t.Fatal(err)
	}
	if repeated.Bars != result.Bars || repeated.Positions != result.Positions {
		t.Errorf("重复运行统计不一致：%+v 与 %+v", repeated, result)
	}
	if !slices.Equal(repeated.TraceLines, result.TraceLines) {
		t.Error("重复运行的追踪日志不一致")
	}
}

func TestStrategyExecutionLoggingErrorPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 文件权限语义不同，跳过不可读文件用例")
	}
	path := filepath.Join(t.TempDir(), "unreadable.csv")
	if err := os.WriteFile(path, []byte("timestamp,price,amount\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Skipf("无法设置不可读权限：%v", err)
	}
	defer os.Chmod(path, 0o644)
	if file, err := os.Open(path); err == nil {
		file.Close()
		t.Skip("当前用户可绕过文件权限，跳过不可读文件用例")
	}
	result, err := logging.RunStrategyExecutionLogging(path, nil)
	if err == nil {
		t.Fatal("不可读文件应返回错误")
	}
	if result.Bars != 0 || len(result.TraceLines) != 0 {
		t.Errorf("失败时应返回零值结果，实际 %+v", result)
	}
}

func TestFormatLogArguments(t *testing.T) {
	formatted := ta.FormatLogArguments("Skipping entry at index {} because the position sizer returned zero", 12)
	if formatted != "Skipping entry at index 12 because the position sizer returned zero" {
		t.Fatalf("日志展开不符：%q", formatted)
	}
	multiple := ta.FormatLogArguments("指数 {} 到 {}，方向 {}", 0, 1915, "BUY")
	if multiple != "指数 0 到 1915，方向 BUY" {
		t.Errorf("多占位展开不符：%q", multiple)
	}
	extra := ta.FormatLogArguments("值 {}", 1, 2)
	if extra != "值 1" {
		t.Errorf("多余参数不应追加到结果：%q", extra)
	}
	missing := ta.FormatLogArguments("值 {} 与 {}", 1)
	if missing != "值 1 与 {}" {
		t.Errorf("缺少参数时应保留剩余占位符：%q", missing)
	}
}
