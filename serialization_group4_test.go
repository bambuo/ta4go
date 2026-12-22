package ta_test

import (
	"strconv"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 第四组扩展指标的序列化：全部可写出 JSON 但无法从 JSON 重建，
// 断言序列化产出非空且重建被拒绝。
func TestGroup4SerializationRoundTrip(t *testing.T) {
	for _, double := range []bool{false, true} {
		s := compatSeries(t, double, referenceRows(t))
		value := func(text string) num.Num {
			if double {
				parsed, _ := strconv.ParseFloat(text, 64)
				return num.Double(parsed)
			}
			return parse(t, text)
		}
		close := s.Close()
		swing := ta.NewElliottSwingIndicatorFromIndicator(close, 1, ta.ElliottMinor)
		ratio := ta.NewElliottRatioIndicator(swing)
		channel := ta.NewElliottChannelIndicator(swing)
		confluence := ta.NewElliottConfluenceIndicator(close, ratio, channel).Indicator()
		customConfluence := ta.NewElliottConfluenceIndicatorWithLevels(close, ratio, channel,
			[]num.Num{value("0.25"), value("0.5"), value("0.75")},
			[]num.Num{value("1.5"), value("2.0")},
			value("0.03"), value("0.4"), value("1")).Indicator()
		empirical := ta.NewEmpiricalElliottWaveForecastIndicator(s)
		state, err := ta.NewDefaultKinematicKalmanForecastStateIndicator(close)
		if err != nil {
			t.Fatal(err)
		}
		projection, err := ta.NewKinematicKalmanPriceForecastIndicator(state, 1)
		if err != nil {
			t.Fatal(err)
		}
		forward := ta.NewForwardForecastIndicator(projection.Forecasts, 1, func(f ta.Forecast) num.Num { return f.Median })
		trendScore := ta.NewSeriesTrendScoreIndicator(s, 5, 10, 3, 5, 7).Value
		trendConclusion := ta.NewSeriesTrendConclusionIndicator(s, 5, 5, 10, 3, 5, 7, 9).Value
		numeric := map[string]ta.Indicator{
			"confluence-default": confluence, "confluence-custom": customConfluence,
			"forward-forecast": forward.Indicator, "trend-score": trendScore, "trend-conclusion": trendConclusion,
		}
		for name, indicator := range numeric {
			text, err := ta.IndicatorSerializationToJSON(indicator)
			if err != nil {
				t.Errorf("%s 序列化失败：%v", name, err)
				continue
			}
			if len(text) == 0 {
				t.Errorf("%s 的序列化结果为空", name)
				continue
			}
			if _, err := ta.IndicatorSerializationFromJSON(s, text); err == nil {
				t.Errorf("%s 应无法从 JSON 重建", name)
			}
		}
		empiricalJSON, err := ta.ForecastIndicatorSerializationToJSON(empirical)
		if err != nil {
			t.Errorf("empirical-elliott 序列化失败：%v", err)
		} else if _, err := ta.ForecastIndicatorSerializationFromJSON(s, empiricalJSON); err == nil {
			t.Error("empirical-elliott 应无法从 JSON 重建")
		}
	}
}
