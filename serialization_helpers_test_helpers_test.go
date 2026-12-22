package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func mustBandIndicator(t *testing.T, middle, width ta.Indicator, multiplier num.Num, kind ta.BandType) ta.Indicator {
	t.Helper()
	result, err := ta.BandIndicator(middle, width, multiplier, kind)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func mustCombineIndicator(t *testing.T, left, right ta.Indicator, combine func(num.Num, num.Num) num.Num) ta.Indicator {
	t.Helper()
	result, err := ta.CombineIndicator(left, right, combine)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func mustUnaryOp(t *testing.T, operation ta.UnaryOperation, operand ta.Indicator) *ta.UnaryOperationIndicator {
	t.Helper()
	indicator, err := ta.NewUnaryOperationIndicator(operation, operand)
	if err != nil {
		t.Fatal(err)
	}
	return indicator
}

func mustUnaryPow(t *testing.T, operand ta.Indicator, exponent num.Num) *ta.UnaryOperationIndicator {
	t.Helper()
	result, err := ta.NewUnaryPowIndicator(operand, exponent)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func mustUnarySub(t *testing.T, operand ta.Indicator, oldValue, newValue num.Num) *ta.UnaryOperationIndicator {
	t.Helper()
	result, err := ta.NewUnarySubstituteIndicator(operand, oldValue, newValue)
	if err != nil {
		t.Fatal(err)
	}
	return result
}
