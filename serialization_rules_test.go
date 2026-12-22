package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 规则的 JSON 重建按行为等价验证：重建规则与直接构造的规则逐根一致。
func TestRuleSerializationRoundTrip(t *testing.T) {
	_, sourceRows := reference(t, "reference", 41)
	s := compatSeries(t, true, sourceRows)
	c := s.Close()
	record := ta.Record{Open: &ta.Trade{Index: 1, Price: num.Double(10), Side: ta.Buy, Amount: num.Double(1)}}
	ruleCases := []struct {
		name string
		json string
		want ta.Rule
	}{
		{"crossed-up", `{"type":"CrossedUpIndicatorRule","components":[{"type":"SMAIndicator","parameters":{"barCount":3},"components":[{"type":"ClosePriceIndicator"}]},{"type":"SMAIndicator","parameters":{"barCount":5},"components":[{"type":"ClosePriceIndicator"}]}]}`,
			c.SMA(3).CrossedUp(c.SMA(5))},
		{"over", `{"type":"OverIndicatorRule","components":[{"type":"ClosePriceIndicator"},{"type":"ConstantIndicator","parameters":{"value":100}}]}`,
			c.Over(s.Constant(num.Double(100)))},
		{"under", `{"type":"UnderIndicatorRule","components":[{"type":"ClosePriceIndicator"},{"type":"SMAIndicator","parameters":{"barCount":5},"components":[{"type":"ClosePriceIndicator"}]}]}`,
			c.Under(c.SMA(5))},
		{"boolean-indicator", `{"type":"BooleanIndicatorRule","components":[{"type":"FixedBooleanIndicator","parameters":{"values":[true,false,true,true,false]}}]}`,
			ta.BooleanIndicatorRule(ta.NewFixedBooleanIndicator(s, true, false, true, true, false))},
	}
	for _, tc := range ruleCases {
		rule, err := ta.RuleSerializationFromJSON(s, tc.json)
		if err != nil {
			t.Errorf("%s 重建失败：%v", tc.name, err)
			continue
		}
		for i := range s.Len() {
			if rule(i) != tc.want(i) {
				t.Errorf("%s 第 %d 根为 %t，直接构造为 %t", tc.name, i, rule(i), tc.want(i))
				break
			}
		}
	}
	positionRuleCases := []struct {
		name string
		json string
	}{
		{"stop-gain", `{"type":"StopGainRule","parameters":{"gainPercentage":100},"components":[{"type":"ClosePriceIndicator"}]}`},
		{"stop-loss", `{"type":"StopLossRule","parameters":{"lossPercentage":50},"components":[{"type":"ClosePriceIndicator"}]}`},
	}
	for _, tc := range positionRuleCases {
		descriptor, err := ta.ComponentSerializationParse(tc.json)
		if err != nil {
			t.Errorf("%s 解析失败：%v", tc.name, err)
			continue
		}
		rule, err := ta.PositionRuleSerializationFromDescriptor(s, descriptor)
		if err != nil {
			t.Errorf("%s 重建失败：%v", tc.name, err)
			continue
		}
		// 持仓规则至少在持仓起点可求值且不恐慌。
		_ = rule(1, record)
	}
}
