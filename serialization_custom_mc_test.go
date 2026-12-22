package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 自定义蒙特卡洛方法的序列化：可写出 JSON，但无法从 JSON 重建。
func TestCustomMonteCarloSerializationRoundTrip(t *testing.T) {
	for _, double := range []bool{false, true} {
		s := compatSeries(t, double, referenceRows(t))
		returns := s.Close().LogReturn(1)
		state := ta.NewEWMAReturnForecastStateIndicator(returns)
		builder, err := ta.NewMonteCarloPriceForecastBuilder(s.Close(), state)
		if err != nil {
			t.Fatal(err)
		}
		method := ta.ElliottMonteCarloMethodFunc(func(context ta.ElliottMonteCarloContext) []num.Num {
			values := make([]num.Num, context.IterationCount)
			prototype := s.Bar(0).Close
			for i := range values {
				if i%3 == 0 {
					values[i] = prototype.FromFloat(0.01)
				} else {
					values[i] = prototype.FromFloat(-0.02)
				}
			}
			return values
		})
		custom, err := builder.Horizon(2).IterationCount(9).LookbackBarCount(10).Seed(42).
			Quantiles(0.05, 0.5, 0.95).MonteCarloMethod(method).Build()
		if err != nil {
			t.Fatal(err)
		}
		text, err := ta.ForecastIndicatorSerializationToJSON(custom)
		if err != nil {
			t.Fatalf("自定义蒙特卡洛序列化失败：%v", err)
		}
		if text == "" {
			t.Fatal("序列化结果为空")
		}
		if _, err := ta.ForecastIndicatorSerializationFromJSON(s, text); err == nil {
			t.Error("自定义蒙特卡洛方法无法从 JSON 重建，应返回错误")
		}
	}
}
