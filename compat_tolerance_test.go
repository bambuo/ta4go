package ta_test

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/biuware/ta4go"
)

// almostEqualCanonical 按数值比较双精度输出：不同数学库实现
// 允许至多相对误差 1e-12 的末位差异；无法解析为数值时退回字符串精确比较。
// 竖线分隔的复合字段逐段比较。
func almostEqualCanonical(got, want string) bool {
	if got == want {
		return true
	}
	gotParts, wantParts := strings.Split(got, "|"), strings.Split(want, "|")
	if len(gotParts) != len(wantParts) {
		return false
	}
	for i := range gotParts {
		if !almostEqualCanonicalScalar(gotParts[i], wantParts[i]) {
			return false
		}
	}
	return true
}

func almostEqualCanonicalScalar(got, want string) bool {
	if got == want {
		return true
	}
	left, errLeft := strconv.ParseFloat(got, 64)
	right, errRight := strconv.ParseFloat(want, 64)
	if errLeft != nil || errRight != nil {
		return false
	}
	if math.IsNaN(left) || math.IsNaN(right) {
		return math.IsNaN(left) && math.IsNaN(right)
	}
	return math.Abs(left-right) <= 1e-12*math.Max(math.Abs(left), math.Abs(right))
}

// mustFloat 解析测试常量浮点数，供尚未移除的对照测试使用。
func mustFloat(text string) float64 {
	value, _ := strconv.ParseFloat(text, 64)
	return value
}

// criteriaRecord 构造供绩效与回测测试使用的代表性交易记录。
func criteriaRecord(t *testing.T, s *ta.Series, side ta.Side, scenario int) ta.Record {
	t.Helper()
	last := s.Len() - 3
	strategy := ta.Strategy{Entry: func(i int) bool { return i%8 == 2 || i == last-1 }, Exit: func(i int) bool { return i%8 == 7 }}
	switch scenario {
	case 1:
		strategy = ta.Strategy{Entry: func(i int) bool { return i%5 == 1 }, Exit: func(i int) bool { return i%7 == 4 }}
	case 2:
		strategy = ta.Strategy{Entry: ta.Boolean(false), Exit: ta.Boolean(false)}
	}
	r, err := s.BacktestRange(strategy, ta.Execution{Source: ta.CurrentClose, Side: side, Amount: parse(t, "2.5"),
		Fee: ta.LinearFee(parse(t, "0.001")), Holding: ta.LinearBorrowing(parse(t, "0.0003"), ta.ShortOnly)}, 2, last)
	if err != nil {
		t.Fatal("回测失败", err)
	}
	return r
}
