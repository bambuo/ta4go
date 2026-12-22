package ta_test

import (
	"strconv"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 摆动类指标的序列化按往返一致性验证：数值与布尔指标逐根一致，
// ZigZag 状态按完整状态字段比较；swing-point-marker 无法重建。
func TestSwingSerializationRoundTrip(t *testing.T) {
	for _, double := range []bool{false, true} {
		mode := "decimal"
		if double {
			mode = "double"
		}
		s := compatSeries(t, double, referenceRows(t))
		value := func(text string) num.Num {
			if double {
				parsed, _ := strconv.ParseFloat(text, 64)
				return num.Double(parsed)
			}
			return parse(t, text)
		}
		close := s.Close()
		recentFractalHigh, err := ta.NewRecentFractalSwingHighIndicator(close, 2, 3, 1)
		if err != nil {
			t.Fatal(err)
		}
		recentFractalLow, err := ta.NewRecentFractalSwingLowIndicator(close, 2, 3, 1)
		if err != nil {
			t.Fatal(err)
		}
		recentFractalDefault, err := ta.NewSeriesRecentFractalHigh(s, 3)
		if err != nil {
			t.Fatal(err)
		}
		prominenceHigh, err := ta.NewRecentProminenceSwingHighIndicator(s)
		if err != nil {
			t.Fatal(err)
		}
		prominenceLow, err := ta.NewRecentProminenceSwingLowIndicator(s)
		if err != nil {
			t.Fatal(err)
		}
		recentZigZagHigh, err := ta.NewRecentZigZagSwingHighIndicator(s)
		if err != nil {
			t.Fatal(err)
		}
		recentZigZagLow, err := ta.NewRecentZigZagSwingLowIndicator(s)
		if err != nil {
			t.Fatal(err)
		}
		state, err := ta.NewZigZagStateIndicator(close, close, s.Constant(value("2.5")), close)
		if err != nil {
			t.Fatal(err)
		}
		pivotHigh, err := ta.NewZigZagPivotHighIndicator(state)
		if err != nil {
			t.Fatal(err)
		}
		pivotLow, err := ta.NewZigZagPivotLowIndicator(state)
		if err != nil {
			t.Fatal(err)
		}
		marker, err := ta.NewSwingPointMarkerIndicator(s, recentFractalHigh)
		if err != nil {
			t.Fatal(err)
		}

		zigzagJSON, err := ta.ZigZagStateIndicatorSerializationToJSON(state)
		if err != nil {
			t.Fatalf("%s ZigZag 状态序列化失败：%v", mode, err)
		}
		rebuiltState, err := ta.ZigZagStateIndicatorSerializationFromJSON(s, zigzagJSON)
		if err != nil {
			t.Fatalf("%s ZigZag 状态重建失败：%v", mode, err)
		}
		for i := range s.Len() {
			if !sameZigZagState(state.Value(i), rebuiltState.Value(i)) {
				t.Fatalf("%s 第 %d 根 ZigZag 状态不一致", mode, i)
			}
		}

		numeric := map[string]ta.Indicator{
			"recent-fractal-high": recentFractalHigh.Indicator(), "recent-fractal-low": recentFractalLow.Indicator(),
			"recent-fractal-high-default": recentFractalDefault.Indicator(),
			"prominence-high":             prominenceHigh.Indicator(), "prominence-low": prominenceLow.Indicator(),
			"recent-zigzag-high": recentZigZagHigh.Indicator(), "recent-zigzag-low": recentZigZagLow.Indicator(),
		}
		for name, indicator := range numeric {
			serializationCheckRoundTrip(t, s, mode+"-"+name, indicator, false)
		}
		markerJSON, err := ta.IndicatorSerializationToJSON(marker.Indicator)
		if err != nil {
			t.Errorf("%s swing-point-marker 序列化失败：%v", mode, err)
		} else if _, err := ta.IndicatorSerializationFromJSON(s, markerJSON); err == nil {
			t.Errorf("%s swing-point-marker 应无法重建", mode)
		}

		booleans := map[string]ta.Values[bool]{
			"fractal-high":        ta.NewFractalHighIndicator(close, 2, 2).Values,
			"fractal-low":         ta.NewFractalLowIndicator(s.Low(), 2, 2).Values,
			"fractal-high-series": ta.NewSeriesFractalHighIndicator(s, 2, 2).Values,
			"zigzag-pivot-high":   pivotHigh.Values,
			"zigzag-pivot-low":    pivotLow.Values,
		}
		for name, indicator := range booleans {
			text, err := ta.BooleanIndicatorSerializationToJSON(indicator)
			if err != nil {
				t.Errorf("%s-%s 序列化失败：%v", mode, name, err)
				continue
			}
			rebuilt, err := ta.BooleanIndicatorSerializationFromJSON(s, text)
			if err != nil {
				t.Errorf("%s-%s 重建失败：%v", mode, name, err)
				continue
			}
			for i := range s.Len() {
				if indicator.Value(i) != rebuilt.Value(i) {
					t.Errorf("%s-%s 第 %d 根重建值不一致", mode, name, i)
					break
				}
			}
		}
	}
}

func sameZigZagState(left, right ta.ZigZagState) bool {
	return left.LastHighIndex == right.LastHighIndex && left.LastLowIndex == right.LastLowIndex &&
		left.Trend == right.Trend && left.LastExtremeIndex == right.LastExtremeIndex &&
		left.InitialHighIndex == right.InitialHighIndex && left.InitialLowIndex == right.InitialLowIndex &&
		sameStateNum(left.LastHighPrice, right.LastHighPrice) && sameStateNum(left.LastLowPrice, right.LastLowPrice) &&
		sameStateNum(left.LastExtremePrice, right.LastExtremePrice) && sameStateNum(left.LastExtremeReversalAmount, right.LastExtremeReversalAmount) &&
		sameStateNum(left.InitialHighPrice, right.InitialHighPrice) && sameStateNum(left.InitialHighReversalAmount, right.InitialHighReversalAmount) &&
		sameStateNum(left.InitialLowPrice, right.InitialLowPrice) && sameStateNum(left.InitialLowReversalAmount, right.InitialLowReversalAmount)
}

func sameStateNum(left, right num.Num) bool {
	return left.Equal(right) || left.IsNaN() && right.IsNaN()
}
