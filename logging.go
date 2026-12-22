package ta

import (
	"fmt"
	"strings"
	"sync/atomic"
)

// ExecutionLogger 接收回测执行过程的追踪日志。
// 输出策略运行与跳过等执行事件，消息模板以 {} 占位参数展开。
type ExecutionLogger interface {
	Trace(message string, arguments ...any)
	Debug(message string, arguments ...any)
}

type noopLogger struct{}

func (noopLogger) Trace(string, ...any) {}
func (noopLogger) Debug(string, ...any) {}

// loggerHolder 保持 atomic.Value 存取的具体类型一致。
type loggerHolder struct{ logger ExecutionLogger }

var executionLogger atomic.Value

// SetExecutionLogger 注入回测执行的日志追踪器，传 nil 恢复静默。
func SetExecutionLogger(logger ExecutionLogger) {
	executionLogger.Store(loggerHolder{logger: logger})
}

func currentExecutionLogger() ExecutionLogger {
	if stored, ok := executionLogger.Load().(loggerHolder); ok && stored.logger != nil {
		return stored.logger
	}
	return noopLogger{}
}

// FormatLogArguments 依序把消息模板中的 {} 占位替换为参数。
func FormatLogArguments(message string, arguments ...any) string {
	for _, argument := range arguments {
		index := strings.Index(message, "{}")
		if index < 0 {
			break
		}
		message = message[:index] + fmt.Sprint(argument) + message[index+2:]
	}
	return message
}

func sideLogName(side Side) string {
	if side == Sell {
		return "SELL"
	}
	return "BUY"
}
