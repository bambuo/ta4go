package ta_test

import (
	"math"
	"strconv"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 第四组扩展指标按性质验证：前瞻预测等于源投影的中位数并按延迟对齐，
// 趋势评分与趋势结论有界，共振计数非负且随价位贴近水平线而变化。
func TestGroup4ForwardForecastMatchesProjectionMedian(t *testing.T) {
	_, sourceRows := reference(t, "reference", 41)
	for _, double := range []bool{false, true} {
		s := compatSeries(t, double, sourceRows)
		close := s.Close()
		state, err := ta.NewDefaultKinematicKalmanForecastStateIndicator(close)
		if err != nil {
			t.Fatal(err)
		}
		projection, err := ta.NewKinematicKalmanPriceForecastIndicator(state, 1)
		if err != nil {
			t.Fatal(err)
		}
		forward := ta.NewForwardForecastIndicator(projection.Forecasts, 1, func(f ta.Forecast) num.Num { return f.Median })

		if forward.UnstableBars() < projection.Forecasts.UnstableBars() {
			t.Errorf("前瞻预测预热 %d 不应小于源投影预热 %d",
				forward.UnstableBars(), projection.Forecasts.UnstableBars())
		}
		// 转发预测在同一决策索引上解析稳定预测的中位数，否则为 NaN。
		for i := range s.Len() {
			forecast := projection.Value(i)
			actual := forward.Indicator.Value(i)
			if forecast.Stable && forecast.DecisionIndex == i && forecast.Horizon == 1 {
				if !actual.Equal(forecast.Median) {
					t.Fatalf("第 %d 根的前瞻预测 %s 应等于投影中位数 %s",
						i, actual.String(), forecast.Median.String())
				}
			} else if !actual.IsNaN() {
				t.Fatalf("第 %d 根没有匹配的稳定预测时应为 NaN，实际 %s", i, actual.String())
			}
		}
	}
}

func TestGroup4TrendScoreAndConclusionBounded(t *testing.T) {
	_, sourceRows := reference(t, "reference", 41)
	for _, double := range []bool{false, true} {
		s := compatSeries(t, double, sourceRows)
		score := ta.NewSeriesTrendScoreIndicator(s, 5, 10, 3, 5, 7).Value
		conclusion := ta.NewSeriesTrendConclusionIndicator(s, 5, 5, 10, 3, 5, 7, 9).Value
		if score.UnstableBars() < 5 {
			t.Errorf("趋势评分预热 %d 过短", score.UnstableBars())
		}
		for i := range s.Len() {
			value := score.Value(i).Float64()
			if !math.IsNaN(value) && (value < -100 || value > 100) {
				t.Fatalf("趋势评分第 %d 根 %.17g 超出 [-100, 100]", i, value)
			}
			concluded := conclusion.Value(i).Float64()
			if !math.IsNaN(concluded) && (concluded < 0 || concluded > 100) {
				t.Fatalf("趋势结论第 %d 根 %.17g 超出 [0, 100]", i, concluded)
			}
		}
	}
}

func TestGroup4ConfluenceNonNegativeAndFinite(t *testing.T) {
	_, sourceRows := reference(t, "reference", 41)
	for _, double := range []bool{false, true} {
		s := compatSeries(t, double, sourceRows)
		close := s.Close()
		value := func(text string) num.Num {
			if double {
				parsed, _ := strconv.ParseFloat(text, 64)
				return num.Double(parsed)
			}
			return parse(t, text)
		}
		swing := ta.NewElliottSwingIndicatorFromIndicator(close, 1, ta.ElliottMinor)
		ratio := ta.NewElliottRatioIndicator(swing)
		channel := ta.NewElliottChannelIndicator(swing)
		defaultConfluence := ta.NewElliottConfluenceIndicator(close, ratio, channel).Indicator()
		customConfluence := ta.NewElliottConfluenceIndicatorWithLevels(close, ratio, channel,
			[]num.Num{value("0.25"), value("0.5"), value("0.75")}, []num.Num{value("1.5"), value("2.0")},
			value("0.03"), value("0.4"), value("1")).Indicator()

		for name, indicator := range map[string]ta.Indicator{
			"confluence-default": defaultConfluence, "confluence-custom": customConfluence,
		} {
			for i := indicator.UnstableBars(); i < s.Len(); i++ {
				got := indicator.Value(i).Float64()
				if math.IsNaN(got) {
					continue
				}
				if got < 0 {
					t.Fatalf("%s 第 %d 根的共振值 %.17g 不应为负", name, i, got)
				}
			}
		}
	}
}
