package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
)

// K 线形态与影线指标的序列化按往返一致性验证：数值指标重建后逐值相等，
// 布尔指标重建后逐根一致；缺少可匹配构造参数的两个形态仅断言可序列化。
func TestCandleSerializationRoundTrip(t *testing.T) {
	_, sourceRows := reference(t, "reference", 41)
	for _, double := range []bool{false, true} {
		mode := "decimal"
		if double {
			mode = "double"
		}
		s := compatSeries(t, double, sourceRows)
		type candleCase struct {
			numeric ta.Indicator
			boolean ta.Values[bool]
		}
		cases := map[string]candleCase{
			"candle-body":          {numeric: ta.NewCandleBodyIndicator(s).Indicator},
			"real-body":            {numeric: ta.NewRealBodyIndicator(s).Indicator},
			"candle-range":         {numeric: ta.NewCandleRangeIndicator(s).Indicator},
			"upper-shadow":         {numeric: ta.NewUpperShadowIndicator(s).Indicator},
			"lower-shadow":         {numeric: ta.NewLowerShadowIndicator(s).Indicator},
			"bearish-engulfing":    {boolean: ta.NewBearishEngulfingIndicator(s).Values},
			"bearish-harami":       {boolean: ta.NewBearishHaramiIndicator(s).Values},
			"bearish-kicker":       {boolean: ta.NewBearishKickerIndicator(s).Values},
			"bearish-marubozu":     {boolean: ta.NewBearishMarubozuIndicator(s).Values},
			"bullish-engulfing":    {boolean: ta.NewBullishEngulfingIndicator(s).Values},
			"bullish-harami":       {boolean: ta.NewBullishHaramiIndicator(s).Values},
			"bullish-kicker":       {boolean: ta.NewBullishKickerIndicator(s).Values},
			"bullish-marubozu":     {boolean: ta.NewBullishMarubozuIndicator(s).Values},
			"dark-cloud-cover":     {boolean: ta.NewDarkCloudCoverIndicator(s).Values},
			"dark-cloud":           {boolean: ta.NewDarkCloudIndicator(s).Values},
			"doji":                 {boolean: ta.NewDojiIndicator(s).Values},
			"evening-star":         {boolean: ta.NewEveningStarIndicator(s).Values},
			"hammer":               {boolean: ta.NewHammerIndicator(s).Values},
			"hanging-man":          {boolean: ta.NewHangingManIndicator(s).Values},
			"inverted-hammer":      {boolean: ta.NewInvertedHammerIndicator(s).Values},
			"morning-star":         {boolean: ta.NewMorningStarIndicator(s).Values},
			"piercing":             {boolean: ta.NewPiercingIndicator(s).Values},
			"piercing-line":        {boolean: ta.NewPiercingLineIndicator(s).Values},
			"shooting-star":        {boolean: ta.NewShootingStarIndicator(s).Values},
			"three-black-crows":    {boolean: ta.NewThreeBlackCrowsIndicator(s).Values},
			"three-inside-down":    {boolean: ta.NewThreeInsideDownIndicator(s).Values},
			"three-inside-up":      {boolean: ta.NewThreeInsideUpIndicator(s).Values},
			"three-white-soldiers": {boolean: ta.NewThreeWhiteSoldiersIndicator(s).Values},
		}
		for name, item := range cases {
			if item.numeric.Series() != nil {
				serializationCheckRoundTrip(t, s, mode+"-"+name, item.numeric, false)
				continue
			}
			text, err := ta.BooleanIndicatorSerializationToJSON(item.boolean)
			if err != nil {
				t.Errorf("%s-%s 序列化失败：%v", mode, name, err)
				continue
			}
			if name == "dark-cloud" || name == "piercing" {
				// 这两个形态缺少可匹配的构造参数，fromJson 无法实例化。
				continue
			}
			rebuilt, err := ta.BooleanIndicatorSerializationFromJSON(s, text)
			if err != nil {
				t.Errorf("%s-%s 重建失败：%v", mode, name, err)
				continue
			}
			for i := range s.Len() {
				if got, want := rebuilt.Value(i), item.boolean.Value(i); got != want {
					t.Errorf("%s-%s 第 %d 根重建值不一致：%t / %t", mode, name, i, got, want)
					break
				}
			}
		}
	}
}
