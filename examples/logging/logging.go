// Package logging 提供策略执行日志示例。
package logging

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/datasources"
	"github.com/biuware/ta4go/examples/strategies"
)

// ExecutionLoggingResult 保存策略执行日志示例的运行结果。
type ExecutionLoggingResult struct {
	Bars       int
	Positions  int
	TraceLines []string
}

// BitstampResource 返回仓库自带的 Bitstamp 五分钟行情文件路径。
func BitstampResource() string {
	return filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources",
		"Bitstamp-BTC-USD-PT5M-20131125_20131201.csv")
}

// RunStrategyExecutionLogging 加载 Bitstamp 行情、构建 CCI 修正策略并运行回测，
// 执行过程的追踪日志写入 output。默认日志输出的阈值高于 trace，
// 因此常规配置下不落任何执行日志。
func RunStrategyExecutionLogging(bitstampCSV string, output io.Writer) (ExecutionLoggingResult, error) {
	var traceLines []string
	captured := &capturingLogger{lines: &traceLines}
	ta.SetExecutionLogger(captured)
	defer ta.SetExecutionLogger(nil)
	series, err := datasources.LoadBitstampSeries(bitstampCSV)
	if err != nil {
		return ExecutionLoggingResult{}, err
	}
	strategy := strategies.BuildCCICorrectionStrategy(series)
	record := series.Run(strategy)
	result := ExecutionLoggingResult{Bars: series.Len(), Positions: len(record.Closed), TraceLines: traceLines}
	if output != nil {
		for _, line := range traceLines {
			fmt.Fprintln(output, line)
		}
		fmt.Fprintf(output, "bars,%d\n", result.Bars)
		fmt.Fprintf(output, "positions,%d\n", result.Positions)
		fmt.Fprintf(output, "strategyName,%s\n", strategy.Name)
		fmt.Fprintf(output, "unstable,%d\n", strategy.Unstable)
	}
	return result, nil
}

// capturingLogger 收集格式化后的日志行，输出为级别前缀加日志器名称的风格。
type capturingLogger struct{ lines *[]string }

func (l *capturingLogger) Trace(message string, arguments ...any) {
	l.append("TRACE", message, arguments...)
}

func (l *capturingLogger) Debug(message string, arguments ...any) {
	l.append("DEBUG", message, arguments...)
}

func (l *capturingLogger) append(level, message string, arguments ...any) {
	formatted := fmt.Sprintf("%s org.ta4j.core.backtest.BarSeriesManager - %s", level,
		ta.FormatLogArguments(message, arguments...))
	*l.lines = append(*l.lines, formatted)
}

// TraceHeadings 返回回测追踪行中的策略执行区间与起始方向。
func (r ExecutionLoggingResult) TraceHeadings() (indexes string, side string, found bool) {
	for _, line := range r.TraceLines {
		const marker = "Running strategy (indexes: "
		if _, after, ok := strings.Cut(line, marker); ok {
			rest := after
			before, _, ok := strings.Cut(rest, "):")
			if !ok {
				continue
			}
			indexes = before
			if _, after, ok := strings.Cut(rest, "(starting with "); ok {
				side = strings.TrimSpace(after)
				side = strings.TrimSuffix(side, ")")
			}
			return indexes, side, true
		}
	}
	return "", "", false
}
