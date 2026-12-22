package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 市场状态指标按预热语义、有界性与方向一致性验证。
func TestRegimeIndicatorWarmups(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	price := s.Close()
	shifted := s.Map(2, func(i int, b ta.Bar) num.Num { return b.Close.Sub(num.Int(int64(i % 7))) })
	neutral := price.MomentumDisagreement(12, 4)
	indicators := []ta.Indicator{
		s.RealizedVolatility(5), s.RealizedVolatility(1), shifted.RealizedVolatility(4),
		price.StandardizedReturn(5), price.VolatilityOfVolatility(4, 6),
		s.VolatilityExpansion(), price.VolatilityExpansion(3, 8),
		s.TrendDeceleration(), price.TrendDeceleration(5),
		neutral.Indicator(), price.MomentumDisagreement(12, 4, ta.Buy).Indicator(),
		price.MomentumDisagreement(12, 4, ta.Sell).Indicator(),
	}
	expected := []int{5, 1, 6, 6, 9, 60, 8, 38, 8, 12, 12, 12}
	for i, indicator := range indicators {
		if indicator.UnstableBars() != expected[i] {
			t.Errorf("状态指标 %d 预热为 %d，应为 %d", i, indicator.UnstableBars(), expected[i])
		}
	}
}

func TestRegimeIndicatorBoundsAndConsistency(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	price := s.Close()
	volatility := s.RealizedVolatility(5)
	standardized := price.StandardizedReturn(5)
	volOfVol := price.VolatilityOfVolatility(4, 6)
	expansion := price.VolatilityExpansion(3, 8)
	deceleration := price.TrendDeceleration(5)
	disagreement := price.MomentumDisagreement(12, 4)
	buy := price.MomentumDisagreement(12, 4, ta.Buy).Indicator()
	sell := price.MomentumDisagreement(12, 4, ta.Sell).Indicator()

	for i := range s.Len() {
		for name, value := range map[string]num.Num{
			"RealizedVolatility": volatility.Value(i), "StandardizedReturn": standardized.Value(i),
			"VolatilityOfVolatility": volOfVol.Value(i), "VolatilityExpansion": expansion.Value(i),
			"TrendDeceleration": deceleration.Value(i), "MomentumDisagreement": disagreement.Indicator().Value(i),
			"DisagreementBuy": buy.Value(i), "DisagreementSell": sell.Value(i),
		} {
			v := value.Float64()
			if math.IsInf(v, 0) {
				t.Fatalf("%s 第 %d 根产生无穷大", name, i)
			}
			if name == "RealizedVolatility" || name == "VolatilityOfVolatility" ||
				name == "MomentumDisagreement" || name == "DisagreementBuy" || name == "DisagreementSell" {
				if !math.IsNaN(v) && v < -1e-12 {
					t.Fatalf("%s 第 %d 根 %.17g 不应为负", name, i, v)
				}
			}
		}
		// 多空方向的分歧不会同时为正。
		buyValue, sellValue := buy.Value(i).Float64(), sell.Value(i).Float64()
		if !math.IsNaN(buyValue) && !math.IsNaN(sellValue) && buyValue > 0 && sellValue > 0 {
			t.Fatalf("第 %d 根多空分歧同时为正：%g / %g", i, buyValue, sellValue)
		}
		// 中间方向的分歧应至少不小于固定方向分歧之一，或为零。
		neutralValue := disagreement.Indicator().Value(i).Float64()
		if !math.IsNaN(neutralValue) && !math.IsNaN(buyValue) && neutralValue > 0 && buyValue > neutralValue+1e-12 &&
			!math.IsNaN(sellValue) && sellValue > neutralValue+1e-12 {
			t.Fatalf("第 %d 根中性分歧 %.17g 小于多空两方向的分歧", i, neutralValue)
		}
	}
}

func TestRegimeIndicatorValidation(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	price := s.Close()
	for name, run := range map[string]func(){
		"波动窗口为零":     func() { price.RealizedVolatility(0) },
		"标准化窗口过短":    func() { price.StandardizedReturn(1) },
		"波动之波动窗口零":   func() { price.VolatilityOfVolatility(0, 5) },
		"波动之波动统计窗口短": func() { price.VolatilityOfVolatility(3, 1) },
		"扩张短窗口零":     func() { price.VolatilityExpansion(0, 5) },
		"扩张长窗口不更长":   func() { price.VolatilityExpansion(5, 5) },
		"减速窗口短":      func() { price.TrendDeceleration(1) },
		"动量快窗口短":     func() { price.MomentumDisagreement(10, 1) },
		"动量慢窗口不够长":   func() { price.MomentumDisagreement(4, 4) },
		"动量多方向":      func() { price.MomentumDisagreement(10, 4, ta.Buy, ta.Sell) },
		"动量方向无效":     func() { price.MomentumDisagreement(10, 4, ta.Side(8)) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效状态指标配置")
				}
			}()
			run()
		})
	}
	empty, _ := ta.NewSeries(nil)
	if empty.RealizedVolatility(5).UnstableBars() != 5 || empty.TrendDeceleration().UnstableBars() != 38 {
		t.Fatal("空行情状态指标预热不符")
	}
}
