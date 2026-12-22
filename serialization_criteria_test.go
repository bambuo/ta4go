package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
)

func TestCriterionSerializationRoundTrip(t *testing.T) {
	_, sourceRows := reference(t, "reference", 41)
	for _, double := range []bool{false, true} {
		s := compatSeries(t, double, sourceRows)
		closePrice := s.Close()
		avg := closePrice.SMA(3)
		record := s.Run(ta.Strategy{Entry: closePrice.Over(avg), Exit: closePrice.Under(avg)})
		for _, expression := range []string{
			"NetProfit", "GrossReturn", "NetReturn", "MaximumDrawdown", "ReturnOverMaxDrawdown",
			"SharpeRatio", "SortinoRatio", "TotalFees", "NumberOfPositions",
		} {
			criterion, err := ta.CriterionSerializationFromExpression(expression)
			if err != nil {
				t.Errorf("%s 重建失败：%v", expression, err)
				continue
			}
			value := criterion(s, record)
			if value.IsNaN() {
				t.Errorf("%s 的计算值为 NaN", expression)
			}
		}
	}
	if _, err := ta.CriterionSerializationFromExpression("NoSuchCriterion"); err == nil {
		t.Error("未知绩效表达式应被拒绝")
	}
}
