package ta_test

import (
	"strconv"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 辅助类指标的序列化按往返一致性验证；无法从描述符重建的闭包类指标
// 仅断言可序列化且无法重建。
func TestHelperSerializationRoundTrip(t *testing.T) {
	_, sourceRows := reference(t, "reference", 41)
	for _, double := range []bool{false, true} {
		mode := "decimal"
		if double {
			mode = "double"
		}
		s := compatSeries(t, double, sourceRows)
		value := func(text string) num.Num {
			if double {
				parsed, err := strconv.ParseFloat(text, 64)
				if err != nil {
					t.Fatal("解析双精度参数失败", err)
				}
				return num.Double(parsed)
			}
			return parse(t, text)
		}
		close := s.Close()
		sma := close.SMA(3)
		numeric := map[string]ta.Indicator{
			"band-upper":         mustBandIndicator(t, close, close.StandardDeviation(3, ta.Population), value("2"), ta.UpperBand),
			"band-lower":         mustBandIndicator(t, sma, close, value("1.5"), ta.LowerBand),
			"close-diff":         ta.ClosePriceDifferenceIndicator(s),
			"close-ratio":        ta.ClosePriceRatioIndicator(s),
			"combine-plus":       mustCombineIndicator(t, close, sma, num.Num.Add),
			"combine-divide":     mustCombineIndicator(t, sma, close, num.Num.Div),
			"diff-pct":           ta.NewDifferencePercentageIndicator(close).Indicator,
			"diff-pct-threshold": ta.NewDifferencePercentageIndicator(close, value("0.05")).Indicator,
			"fixed-num-double":   ta.NewFixedNumIndicator(s, value("1"), value("2.5")),
			"fixed-num-string":   ta.NewFixedNumIndicator(s, value("1.25"), value("2.5")),
			"unstable":           ta.UnstableIndicator(close, 3),
			"unary-abs":          mustUnaryOp(t, ta.UnaryOperationAbs, close).Indicator,
			"unary-sqrt":         mustUnaryOp(t, ta.UnaryOperationSqrt, sma).Indicator,
			"unary-log":          mustUnaryOp(t, ta.UnaryOperationLog, close).Indicator,
			"unary-pow":          mustUnaryPow(t, close, value("2.5")).Indicator,
			"unary-substitute":   mustUnarySub(t, close, value("50"), value("99")).Indicator,
			"numeric-close":      ta.NumericClosePrice(s).Indicator,
			"numeric-expr":       ta.NumericClosePrice(s).Plus(sma).Abs().Indicator,
		}
		numIndicator, err := ta.NewNumIndicator(s, func(bar ta.Bar) num.Num { return bar.Close })
		if err != nil {
			t.Fatal(err)
		}
		numeric["num-indicator"] = numIndicator
		unreconstructable := map[string]bool{
			"boolean-gt": true, "boolean-positive": true, "close-diff": true, "combine-plus": true,
			"combine-divide": true, "num-indicator": true, "cd-basic": true, "cd-custom": true, "cd-strict": true,
		}
		for name, indicator := range numeric {
			limit := s.Len()
			if name == "fixed-num-double" || name == "fixed-num-string" {
				limit = 2
			}
			_ = limit
			serializationCheckRoundTrip(t, s, mode+"-"+name, indicator,
				unreconstructable[name] || name == "fixed-num-double" || name == "fixed-num-string" && false)
		}

		fixedNum := ta.NewFixedIndicator(s, value("1"), value("2"))
		fixedJSON, err := ta.FixedIndicatorSerializationToJSON(fixedNum)
		if err != nil {
			t.Errorf("%s fixed-num 序列化失败：%v", mode, err)
			continue
		}
		fixedRebuilt, err := ta.FixedIndicatorSerializationFromJSON(s, fixedJSON)
		if err != nil {
			t.Errorf("%s fixed-num 重建失败：%v", mode, err)
			continue
		}
		for i := range 2 {
			if !fixedNum.Value(i).Equal(fixedRebuilt.Value(i)) {
				t.Errorf("%s fixed-num 第 %d 根不一致", mode, i)
				break
			}
		}

		dateTime := ta.NewDateTimeIndicator(s)
		dateJSON, err := ta.DateTimeIndicatorSerializationToJSON(dateTime)
		if err != nil {
			t.Errorf("%s date-time 序列化失败：%v", mode, err)
			continue
		}
		dateRebuilt, err := ta.DateTimeIndicatorSerializationFromJSON(s, dateJSON)
		if err != nil {
			t.Errorf("%s date-time 重建失败：%v", mode, err)
			continue
		}
		for i := range s.Len() {
			if !dateTime.Value(i).Equal(dateRebuilt.Value(i)) {
				t.Errorf("%s date-time 第 %d 根不一致", mode, i)
				break
			}
		}

		tradeCount := ta.NewTradeCountIndicator(s)
		tradeJSON, err := ta.TradeCountIndicatorSerializationToJSON(tradeCount)
		if err != nil {
			t.Errorf("%s trade-count 序列化失败：%v", mode, err)
			continue
		}
		tradeRebuilt, err := ta.TradeCountIndicatorSerializationFromJSON(s, tradeJSON)
		if err != nil {
			t.Errorf("%s trade-count 重建失败：%v", mode, err)
			continue
		}
		for i := range s.Len() {
			if tradeCount.Value(i) != tradeRebuilt.Value(i) {
				t.Errorf("%s trade-count 第 %d 根不一致", mode, i)
				break
			}
		}

		booleans := map[string]ta.Values[bool]{
			"boolean-gt":       ta.BooleanTransformIndicator(close, func(v num.Num) bool { return value("50").Less(v) }),
			"boolean-positive": ta.BooleanTransformIndicator(close, func(v num.Num) bool { return value("0").Less(v) }),
			"cross":            ta.CrossIndicator(close, sma),
			"cd-basic":         ta.NewConvergenceDivergenceIndicator(close, sma, 5, ta.PositiveConvergent).Values,
			"cd-custom":        ta.NewConvergenceDivergenceIndicator(close, sma, 4, ta.NegativeDivergent, 0.6, 0.4).Values,
			"cd-strict":        ta.NewStrictConvergenceDivergenceIndicator(close, sma, 3, ta.PositiveConvergentStrict).Values,
		}
		for name, indicator := range booleans {
			text, err := ta.BooleanIndicatorSerializationToJSON(indicator)
			if err != nil {
				t.Errorf("%s-%s 序列化失败：%v", mode, name, err)
				continue
			}
			if unreconstructable[name] {
				if _, err := ta.BooleanIndicatorSerializationFromJSON(s, text); err == nil {
					t.Errorf("%s-%s 应无法重建", mode, name)
				}
				continue
			}
			rebuilt, err := ta.BooleanIndicatorSerializationFromJSON(s, text)
			if err != nil {
				t.Errorf("%s-%s 重建失败：%v", mode, name, err)
				continue
			}
			for i := range s.Len() {
				if indicator.Value(i) != rebuilt.Value(i) {
					t.Errorf("%s-%s 第 %d 根不一致", mode, name, i)
					break
				}
			}
		}
	}
}
