package ta_test

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// closeEnough 按数值比较双精度输出：参考输出与被测输出的浮点路径
// 允许至多相对误差 1e-12 的末位差异；无法解析为数值时退回字符串精确比较。
func closeEnough(got, want string) bool {
	if got == want {
		return true
	}
	left, errLeft := strconv.ParseFloat(got, 64)
	right, errRight := strconv.ParseFloat(want, 64)
	if errLeft != nil || errRight != nil {
		return false
	}
	if math.IsNaN(left) || math.IsNaN(right) {
		return math.IsNaN(left) && math.IsNaN(right)
	}
	return math.Abs(left-right) <= 1e-12*math.Max(math.Abs(left), math.Abs(right))
}

func compatSeries(t *testing.T, double bool, rows [][]string) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, len(rows)-1)
	for i, row := range rows[1:] {
		value := func(text string) num.Num {
			if double {
				parsed, err := strconv.ParseFloat(text, 64)
				if err != nil {
					t.Fatal("解析双精度兼容数据失败", err)
				}
				return num.Double(parsed)
			}
			return parse(t, text)
		}
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(i+1)*60, 0), Open: value(row[0]), High: value(row[1]), Low: value(row[2]), Close: value(row[3]), Volume: value(row[4])}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal("构造兼容测试行情失败", err)
	}
	return s
}

func TestCompatibilityIndicatorsProperties(t *testing.T) {
	first := buildCompatIndicators(t)
	second := buildCompatIndicators(t)
	if len(first) == 0 || len(first) != len(second) {
		t.Fatalf("兼容指标字段数量不一致：%d vs %d", len(first), len(second))
	}
	for key, value := range first {
		if second[key] != value {
			t.Fatalf("%s 的两次构建结果不可复现：%s vs %s", key, value, second[key])
		}
		if strings.Contains(value, "Inf") {
			t.Fatalf("%s 的值为无穷大：%q", key, value)
		}
	}
}

func buildCompatIndicators(t *testing.T) map[string]string {
	actual := make(map[string]string)
	put := func(mode, name string, index int, field, value string) {
		actual[mode+"-"+name+"|"+strconv.Itoa(index)+"|"+field] = value
	}
	dumpNum := func(mode, name string, indicator ta.Indicator) {
		put(mode, name, -1, "unstable", strconv.Itoa(indicator.UnstableBars()))
		for i := range indicator.Series().Len() {
			put(mode, name, i, "value", indicator.Value(i).String())
		}
	}
	dumpBool := func(mode, name string, indicator ta.Values[bool]) {
		put(mode, name, -1, "unstable", strconv.Itoa(indicator.UnstableBars()))
		for i := range indicator.Series().Len() {
			put(mode, name, i, "value", strconv.FormatBool(indicator.Value(i)))
		}
	}
	joinInts := func(values []int) string {
		if len(values) == 0 {
			return "-"
		}
		parts := make([]string, len(values))
		for i, value := range values {
			parts[i] = strconv.Itoa(value)
		}
		return strings.Join(parts, "|")
	}
	typeLabel := func(high bool) string {
		if high {
			return "HIGH"
		}
		return "LOW"
	}
	stateLabel := func(point ta.SwingPoint) string {
		if point.Provisional {
			return "PROVISIONAL"
		}
		return "CONFIRMED"
	}
	methodLabel := func(method ta.SwingMethod) string {
		switch method {
		case ta.SwingMethodFractal:
			return "FRACTAL"
		case ta.SwingMethodZigZag:
			return "ZIGZAG"
		case ta.SwingMethodAdaptiveZigZag:
			return "ADAPTIVE_ZIGZAG"
		case ta.SwingMethodSlopeChange:
			return "SLOPE_CHANGE"
		case ta.SwingMethodProminence:
			return "PROMINENCE"
		case ta.SwingMethodConsensus:
			return "CONSENSUS"
		default:
			return "CUSTOM"
		}
	}
	dumpPair := func(mode, name string, pair ta.SwingPair) {
		put(mode, name, -1, "method", methodLabel(pair.Method()))
		put(mode, name, -1, "highUnstable", strconv.Itoa(pair.Highs.UnstableBars()))
		put(mode, name, -1, "lowUnstable", strconv.Itoa(pair.Lows.UnstableBars()))
		for i := range pair.Highs.PriceIndicator().Series().Len() {
			put(mode, name, i, "highValue", pair.Highs.Value(i).String())
			put(mode, name, i, "lowValue", pair.Lows.Value(i).String())
			put(mode, name, i, "highIndex", strconv.Itoa(pair.Highs.LatestSwingIndex(i)))
			put(mode, name, i, "lowIndex", strconv.Itoa(pair.Lows.LatestSwingIndex(i)))
			put(mode, name, i, "highConfirm", strconv.Itoa(pair.Highs.LatestSwingConfirmationIndex(i)))
			put(mode, name, i, "lowConfirm", strconv.Itoa(pair.Lows.LatestSwingConfirmationIndex(i)))
			put(mode, name, i, "highIndexes", joinInts(pair.Highs.SwingPointIndexesUpTo(i)))
			put(mode, name, i, "lowIndexes", joinInts(pair.Lows.SwingPointIndexesUpTo(i)))
			if point, ok := pair.FormingPoint(i); ok {
				put(mode, name, i, "forming", "true")
				put(mode, name, i, "formingPivot", strconv.Itoa(point.PivotIndex))
				put(mode, name, i, "formingConfirm", strconv.Itoa(point.ConfirmationIndex))
				put(mode, name, i, "formingPrice", point.Price.String())
				put(mode, name, i, "formingType", typeLabel(point.High))
				put(mode, name, i, "formingState", stateLabel(point))
			} else {
				put(mode, name, i, "forming", "false")
			}
			if point, ok := pair.LatestHigh(i); ok {
				put(mode, name, i, "latestHigh", "true")
				put(mode, name, i, "latestHighPivot", strconv.Itoa(point.PivotIndex))
				put(mode, name, i, "latestHighPrice", point.Price.String())
				put(mode, name, i, "latestHighType", typeLabel(point.High))
				put(mode, name, i, "latestHighState", stateLabel(point))
			} else {
				put(mode, name, i, "latestHigh", "false")
			}
			if point, ok := pair.LatestLow(i); ok {
				put(mode, name, i, "latestLow", "true")
				put(mode, name, i, "latestLowPivot", strconv.Itoa(point.PivotIndex))
				put(mode, name, i, "latestLowPrice", point.Price.String())
				put(mode, name, i, "latestLowType", typeLabel(point.High))
				put(mode, name, i, "latestLowState", stateLabel(point))
			} else {
				put(mode, name, i, "latestLow", "false")
			}
		}
	}
	_, sourceRows := reference(t, "reference", 41)
	for _, double := range []bool{false, true} {
		mode := "decimal"
		if double {
			mode = "double"
		}
		s := compatSeries(t, double, sourceRows)
		value := func(text string) num.Num {
			if double {
				parsed, _ := strconv.ParseFloat(text, 64)
				return num.Double(parsed)
			}
			return parse(t, text)
		}
		closePrice, volume := s.Close(), s.Volume()
		avg := closePrice.SMA(3)
		numeric := ta.NumericClosePrice(s)
		closeNumeric := ta.OfNumericIndicator(closePrice)
		numericValues := []struct {
			name  string
			value ta.NumericIndicator
		}{
			{"plus", numeric.Plus(2)}, {"minus", numeric.Minus(3.5)}, {"mul", numeric.MultipliedBy(0.5)},
			{"div", numeric.DividedBy(ta.OfNumericIndicator(volume))}, {"min", numeric.Min(closeNumeric.Plus(1))},
			{"max", numeric.Max(closeNumeric.Minus(1))}, {"abs", numeric.Minus(11).Abs()},
			{"sqrt", numeric.Abs().Sqrt()}, {"squared", numeric.Squared()}, {"pow", numeric.Pow(1.5)},
			{"log", ta.OfNumericIndicator(ta.UnaryLogIndicator(numeric.Indicator).Indicator)},
			{"sma", numeric.SMA(5)}, {"ema", numeric.EMA(5)}, {"stddev", numeric.StdDev(5)},
			{"highest", numeric.Highest(5)}, {"lowest", numeric.Lowest(5)}, {"previous", numeric.Previous()},
		}
		for _, item := range numericValues {
			dumpNum(mode, "numeric-"+item.name, item.value.Indicator)
		}
		dumpNum(mode, "unary-abs", ta.UnaryAbsIndicator(closeNumeric.Minus(11).Indicator).Indicator)
		dumpNum(mode, "unary-sqrt", ta.UnarySqrtIndicator(closePrice).Indicator)
		dumpNum(mode, "unary-log", ta.UnaryLogIndicator(closePrice).Indicator)
		dumpNum(mode, "unary-pow", ta.UnaryPowIndicator(closePrice, value("1.5")).Indicator)
		dumpNum(mode, "unary-sub", ta.UnarySubstituteIndicator(closePrice, value("10"), value("99")).Indicator)
		dumpNum(mode, "binary-sum", ta.BinarySum(closePrice, volume).Indicator)
		dumpNum(mode, "binary-diff", ta.BinaryDifference(closePrice, avg).Indicator)
		dumpNum(mode, "binary-prod", ta.BinaryProduct(closePrice, volume).Indicator)
		dumpNum(mode, "binary-quot", ta.BinaryQuotient(closePrice, volume).Indicator)
		dumpNum(mode, "binary-min", ta.BinaryMin(closePrice, avg).Indicator)
		dumpNum(mode, "binary-max", ta.BinaryMax(closePrice, avg).Indicator)
		put(mode, "numeric-rules", -1, "unstable", "0")
		over, under := numeric.IsGreaterThan(avg), numeric.CrossedUnder(avg)
		for i := range s.Len() {
			put(mode, "numeric-rules", i, "over", strconv.FormatBool(over(i)))
			put(mode, "numeric-rules", i, "under", strconv.FormatBool(under(i)))
		}
		gatorUpper, _ := ta.NewSeriesGatorOscillator(s, true), 0
		gatorLower := ta.NewSeriesGatorOscillator(s, false)
		dumpNum(mode, "gator-upper", gatorUpper.Indicator)
		dumpNum(mode, "gator-lower", gatorLower.Indicator)
		kalmanDefault, _ := ta.NewKalmanFilterIndicator(closePrice)
		kalmanCustom, _ := ta.NewKalmanFilterIndicatorWithVariances(closePrice, 0.0003, 0.002)
		process, _ := ta.NewKalmanNoiseIndicator(closePrice.SMA(3), value("0.0001"))
		measurement, _ := ta.NewKalmanNoiseIndicator(volume, value("0.00001"))
		kalmanDynamic, _ := ta.NewKalmanFilterIndicatorWithNoise(closePrice, process, measurement)
		dumpNum(mode, "kalman-default", kalmanDefault.Indicator)
		dumpNum(mode, "kalman-custom", kalmanCustom.Indicator)
		dumpNum(mode, "kalman-dynamic", kalmanDynamic.Indicator)
		kinematicDefault, _ := ta.NewKinematicKalmanFilterIndicator(closePrice)
		kinematicCustom, _ := ta.NewKinematicKalmanFilterIndicator(closePrice, 0.0003, 0.002)
		dumpNum(mode, "kinematic-default", kinematicDefault.Indicator)
		dumpNum(mode, "kinematic-custom", kinematicCustom.Indicator)
		correntropy, _ := ta.NewCorrentropyKalmanFilterIndicator(closePrice, s.Constant(value("0.01")), s.Constant(value("0.1")), value("2.5"))
		dumpNum(mode, "correntropy-estimate", correntropy.Indicator)
		dumpNum(mode, "correntropy-residual", correntropy.Residual().Indicator)
		dumpNum(mode, "correntropy-weight", correntropy.MeasurementWeight().Indicator)
		lsrLine, _ := ta.NewSimpleLinearRegressionIndicator(closePrice, 7)
		lsrSlope, _ := ta.NewSimpleLinearRegressionIndicator(closePrice, 7, ta.RegressionSlope)
		lsrIntercept, _ := ta.NewSimpleLinearRegressionIndicator(closePrice, 7, ta.RegressionIntercept)
		dumpNum(mode, "lsr-line", lsrLine.Indicator)
		dumpNum(mode, "lsr-slope", lsrSlope.Indicator)
		dumpNum(mode, "lsr-intercept", lsrIntercept.Indicator)
		active := s.MapValues(0, func(i int, _ ta.Bar) bool { return i%3 == 0 })
		regime, _ := ta.NewRegimeSegmentedCorrelationIndicator(closePrice, volume, active, 8)
		dumpNum(mode, "regime-corr", regime.Indicator)
		predicted := s.MapValues(0, func(i int, _ ta.Bar) bool { return i%7 == 0 })
		referenceEvent := s.MapValues(0, func(i int, _ ta.Bar) bool { return i%5 == 1 })
		eventSync, _ := ta.NewEventSynchronizationIndicator(predicted, referenceEvent, 16, 3, 1)
		dumpNum(mode, "event-sync", eventSync.Indicator)
		dumpNum(mode, "aroon-up", s.High().AroonUp(14))
		dumpNum(mode, "aroon-down", s.Low().AroonDown(14))
		aroonOsc, _ := ta.NewAroonOscillatorIndicator(s, 14)
		dumpNum(mode, "aroon-osc", aroonOsc.Indicator)
		aroonFacade, _ := ta.NewAroonFacade(s, 14)
		dumpNum(mode, "aroon-facade-up", aroonFacade.Up.Indicator)
		dumpNum(mode, "aroon-facade-down", aroonFacade.Down.Indicator)
		dumpNum(mode, "aroon-facade-osc", aroonFacade.Oscillator.Indicator)
		dumpNum(mode, "atr-wrapper", ta.NewATRIndicator(s, 5).Indicator)
		bollinger, _ := ta.NewBollingerBandFacade(closePrice, 5, value("2.0"))
		dumpNum(mode, "bb-middle", bollinger.Middle)
		dumpNum(mode, "bb-upper", bollinger.Upper)
		dumpNum(mode, "bb-lower", bollinger.Lower)
		donchian, _ := ta.NewDonchianChannelFacade(s, 5)
		dumpNum(mode, "don-middle", donchian.Middle)
		dumpNum(mode, "don-upper", donchian.Upper)
		dumpNum(mode, "don-lower", donchian.Lower)
		supertrend, _ := ta.NewSuperTrendIndicator(s, 5, value("1.5"))
		dumpNum(mode, "st-line", supertrend.Indicator)
		dumpNum(mode, "st-upper", supertrend.UpperBand)
		dumpNum(mode, "st-lower", supertrend.LowerBand)
		dumpPair(mode, "recent-fractal", ta.RecentSwings.Fractal(s, 3, 3, 0))
		dumpPair(mode, "recent-zigzag", ta.RecentSwings.ZigZag(s))
		dumpPair(mode, "recent-adaptive", ta.RecentSwings.AdaptiveZigZag(s))
		dumpPair(mode, "recent-slope", ta.RecentSwings.SlopeChange(s))
		dumpPair(mode, "recent-prominence", ta.RecentSwings.Prominence(s))
		dumpPair(mode, "recent-consensus", ta.RecentSwings.Consensus(s))
		_ = dumpBool
	}
	return actual
}
