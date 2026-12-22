package rules_test

import (
	"encoding/csv"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/rules"
	"github.com/biuware/ta4go/num"
)

func readCSV(t *testing.T, path string) [][]string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	rows, err := csv.NewReader(file).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func seriesFromRows(t *testing.T, rows [][]string, double bool) *ta.Series {
	t.Helper()
	parse := func(text string) num.Num {
		if double {
			value, err := strconv.ParseFloat(text, 64)
			if err != nil {
				t.Fatal(err)
			}
			return num.Double(value)
		}
		value, err := num.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	bars := make([]ta.Bar, len(rows)-1)
	for i, row := range rows[1:] {
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(60*(i+1)), 0).UTC(),
			Open: parse(row[0]), High: parse(row[1]), Low: parse(row[2]), Close: parse(row[3]), Volume: parse(row[4])}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func collectSignals(t *testing.T, label string, rule ta.Rule, length int) []bool {
	t.Helper()
	signals := make([]bool, length)
	for i := range signals {
		first := rule(i)
		if second := rule(i); second != first {
			t.Fatalf("%s 第 %d 根重复评估不一致：%t / %t", label, i, first, second)
		}
		signals[i] = first
	}
	return signals
}

func countTrue(signals []bool) int {
	count := 0
	for _, signal := range signals {
		if signal {
			count++
		}
	}
	return count
}

func TestNamedRulesBehavior(t *testing.T) {
	rows := readCSV(t, "../strategies/testdata/bars.csv")
	modes := []bool{false, true}
	allSignals := make([]map[string][]bool, len(modes))
	for modeIndex, double := range modes {
		mode := "decimal"
		if double {
			mode = "double"
		}
		t.Run(mode, func(t *testing.T) {
			s := seriesFromRows(t, rows, double)
			rsiAbove, err := rules.ParseRsiThresholdRule(s, "ABOVE", "14", "60")
			if err != nil {
				t.Fatal(err)
			}
			direct, err := rules.NewRsiThresholdRule(s, rules.AboveThreshold, 14, num.Double(60))
			if err != nil || direct.Name != rsiAbove.Name {
				t.Fatalf("强类型 RSI 规则与标签重建不一致：%v", err)
			}
			rsiBelow, err := rules.NewRsiThresholdRule(s, rules.BelowThreshold, 14, num.Double(40))
			if err != nil {
				t.Fatal(err)
			}
			crossUpSMA, err := rules.ParseClosePriceCrossedMovingAverageRule(s, "UP", "SMA", "5")
			if err != nil {
				t.Fatal(err)
			}
			directCross, err := rules.NewClosePriceCrossedMovingAverageRule(s, rules.SMAverage, rules.CrossUp, 5)
			if err != nil || directCross.Name != crossUpSMA.Name {
				t.Fatalf("强类型穿越规则与标签重建不一致：%v", err)
			}
			crossDownSMA, err := rules.NewClosePriceCrossedMovingAverageRule(s, rules.SMAverage, rules.CrossDown, 5)
			if err != nil {
				t.Fatal(err)
			}
			crossDownEMA, err := rules.ParseClosePriceCrossedMovingAverageRule(s, "DOWN", "EMA", "9")
			if err != nil {
				t.Fatal(err)
			}
			crossUpEMA, err := rules.NewClosePriceCrossedMovingAverageRule(s, rules.EMAverge, rules.CrossUp, 9)
			if err != nil {
				t.Fatal(err)
			}

			for _, item := range []struct {
				label string
				got   string
				want  string
			}{
				{"RSI 上穿阈值", rsiAbove.Name, "RsiThresholdRule_ABOVE_14_60"},
				{"RSI 下穿阈值", rsiBelow.Name, "RsiThresholdRule_BELOW_14_40"},
				{"收盘价上穿 SMA", crossUpSMA.Name, "ClosePriceCrossedMovingAverageRule_UP_SMA_5"},
				{"收盘价下穿 SMA", crossDownSMA.Name, "ClosePriceCrossedMovingAverageRule_DOWN_SMA_5"},
				{"收盘价下穿 EMA", crossDownEMA.Name, "ClosePriceCrossedMovingAverageRule_DOWN_EMA_9"},
				{"收盘价上穿 EMA", crossUpEMA.Name, "ClosePriceCrossedMovingAverageRule_UP_EMA_9"},
			} {
				if item.got != item.want {
					t.Errorf("%s 名称为 %q，期望 %q", item.label, item.got, item.want)
				}
			}
			if rsiAbove.Period != 14 || rsiAbove.Direction != rules.AboveThreshold ||
				rsiBelow.Period != 14 || rsiBelow.Direction != rules.BelowThreshold ||
				rsiAbove.Threshold.IsDouble() != double || rsiBelow.Threshold.IsDouble() != double ||
				!closeNum(rsiAbove.Threshold, num.Double(60)) || !closeNum(rsiBelow.Threshold, num.Double(40)) {
				t.Errorf("RSI 规则元数据不正确：%+v / %+v", rsiAbove, rsiBelow)
			}
			if crossUpSMA.Period != 5 || crossUpSMA.AverageType != rules.SMAverage || crossUpSMA.Direction != rules.CrossUp ||
				crossDownSMA.Period != 5 || crossDownSMA.AverageType != rules.SMAverage || crossDownSMA.Direction != rules.CrossDown ||
				crossDownEMA.Period != 9 || crossDownEMA.AverageType != rules.EMAverge || crossDownEMA.Direction != rules.CrossDown ||
				crossUpEMA.Period != 9 || crossUpEMA.AverageType != rules.EMAverge || crossUpEMA.Direction != rules.CrossUp {
				t.Error("穿越规则元数据不正确")
			}

			above := collectSignals(t, "RSI>60", rsiAbove.Rule, s.Len())
			directSignals := collectSignals(t, "strong RSI>60", direct.Rule, s.Len())
			below := collectSignals(t, "RSI<40", rsiBelow.Rule, s.Len())
			upSMA := collectSignals(t, "UP SMA 5", crossUpSMA.Rule, s.Len())
			downSMA := collectSignals(t, "DOWN SMA 5", crossDownSMA.Rule, s.Len())
			downEMA := collectSignals(t, "DOWN EMA 9", crossDownEMA.Rule, s.Len())
			upEMA := collectSignals(t, "UP EMA 9", crossUpEMA.Rule, s.Len())
			directCrossSignals := collectSignals(t, "strong UP SMA 5", directCross.Rule, s.Len())
			for i := range above {
				if above[i] != directSignals[i] {
					t.Fatalf("第 %d 根强类型与标签重建 RSI 信号不一致：%t / %t", i, above[i], directSignals[i])
				}
				if upSMA[i] != directCrossSignals[i] {
					t.Fatalf("第 %d 根强类型与标签重建穿越信号不一致：%t / %t", i, upSMA[i], directCrossSignals[i])
				}
			}

			rsi := s.Close().RSI(14)
			if rsi.UnstableBars() <= 0 || rsi.UnstableBars() >= s.Len() {
				t.Fatalf("RSI 预热期异常：%d / %d", rsi.UnstableBars(), s.Len())
			}
			sma := s.Close().SMA(5)
			ema := s.Close().EMA(9)
			closePrice := s.Close()
			for i := 0; i < s.Len(); i++ {
				value := rsi.Value(i)
				if i < rsi.UnstableBars() {
					if !value.IsNaN() || above[i] || below[i] {
						t.Fatalf("第 %d 根处于 RSI 预热期却产生可用评分或信号", i)
					}
					continue
				}
				if value.IsNaN() {
					t.Fatalf("第 %d 根 RSI 已过预热期仍为 NaN", i)
				}
				if above[i] != (60 < value.Float64()) || below[i] != (value.Float64() < 40) {
					t.Errorf("第 %d 根 RSI=%.10f 与阈值方向不一致：above=%t below=%t", i, value.Float64(), above[i], below[i])
				}
				if above[i] && below[i] {
					t.Errorf("第 %d 根同时满足 RSI 高于 60 与低于 40", i)
				}
				if i <= sma.UnstableBars() && (upSMA[i] || downSMA[i]) {
					t.Errorf("第 %d 根处于 SMA 预热期却产生穿越信号", i)
				}
				if i <= ema.UnstableBars() && (upEMA[i] || downEMA[i]) {
					t.Errorf("第 %d 根处于 EMA 预热期却产生穿越信号", i)
				}
				if upSMA[i] && downSMA[i] {
					t.Errorf("第 %d 根 SMA 规则同时出现上穿与下穿", i)
				}
				if upEMA[i] && downEMA[i] {
					t.Errorf("第 %d 根 EMA 规则同时出现上穿与下穿", i)
				}
				closeValue := closePrice.Value(i).Float64()
				smaValue := sma.Value(i).Float64()
				emaValue := ema.Value(i).Float64()
				if upSMA[i] && !(smaValue < closeValue) {
					t.Errorf("第 %d 根 SMA 上穿时收盘价 %g 未高于均线 %g", i, closeValue, smaValue)
				}
				if downSMA[i] && !(closeValue < smaValue) {
					t.Errorf("第 %d 根 SMA 下穿时收盘价 %g 未低于均线 %g", i, closeValue, smaValue)
				}
				if upEMA[i] && !(emaValue < closeValue) {
					t.Errorf("第 %d 根 EMA 上穿时收盘价 %g 未高于均线 %g", i, closeValue, emaValue)
				}
				if downEMA[i] && !(closeValue < emaValue) {
					t.Errorf("第 %d 根 EMA 下穿时收盘价 %g 未低于均线 %g", i, closeValue, emaValue)
				}
			}
			for _, item := range []struct {
				label   string
				signals []bool
			}{
				{"RSI 高于 60", above},
				{"RSI 低于 40", below},
				{"SMA 上穿", upSMA},
				{"SMA 下穿", downSMA},
				{"EMA 下穿", downEMA},
				{"EMA 上穿", upEMA},
			} {
				count := countTrue(item.signals)
				if count == 0 || count == len(item.signals) {
					t.Errorf("%s 信号应同时包含满足与不满足的样本，实际 %d/%d", item.label, count, len(item.signals))
				}
			}
			allSignals[modeIndex] = map[string][]bool{
				"rsi-above": above, "rsi-below": below,
				"cross-up-sma": upSMA, "cross-down-sma": downSMA,
				"cross-down-ema": downEMA, "cross-up-ema": upEMA,
			}
		})
	}
	if allSignals[0] == nil || allSignals[1] == nil {
		return
	}
	for label, decimalSignals := range allSignals[0] {
		doubleSignals := allSignals[1][label]
		for i := range decimalSignals {
			if decimalSignals[i] != doubleSignals[i] {
				t.Fatalf("%s 在第 %d 根上 decimal 与 double 信号不一致：%t / %t", label, i, decimalSignals[i], doubleSignals[i])
			}
		}
	}
}

func TestNamedRulesValidation(t *testing.T) {
	bars := readCSV(t, "../strategies/testdata/bars.csv")
	s := seriesFromRows(t, bars, false)
	for _, action := range []func() error{
		func() error {
			_, err := rules.NewRsiThresholdRule(nil, rules.AboveThreshold, 14, num.Int(60))
			return err
		},
		func() error { _, err := rules.NewRsiThresholdRule(s, rules.AboveThreshold, 0, num.Int(60)); return err },
		func() error { _, err := rules.NewRsiThresholdRule(s, rules.AboveThreshold, 14, num.NaN()); return err },
		func() error { _, err := rules.ParseRsiThresholdRule(s, "SIDEWAYS", "14", "60"); return err },
		func() error { _, err := rules.ParseRsiThresholdRule(s, "ABOVE", "x", "60"); return err },
		func() error { _, err := rules.ParseRsiThresholdRule(s, "ABOVE", "14"); return err },
		func() error {
			_, err := rules.NewClosePriceCrossedMovingAverageRule(nil, rules.SMAverage, rules.CrossUp, 5)
			return err
		},
		func() error {
			_, err := rules.NewClosePriceCrossedMovingAverageRule(s, rules.SMAverage, rules.CrossUp, 0)
			return err
		},
		func() error { _, err := rules.ParseClosePriceCrossedMovingAverageRule(s, "up", "SMA", "5"); return err },
		func() error { _, err := rules.ParseClosePriceCrossedMovingAverageRule(s, "UP", "WMA", "5"); return err },
	} {
		if err := action(); err == nil {
			t.Error("无效命名规则参数未被拒绝")
		}
	}
	// 高精度十进制阈值在标签中保持原样。
	highPrecisionBars := make([]ta.Bar, len(bars)-1)
	for i, row := range bars[1:] {
		value := func(text string) num.Num {
			parsed, err := num.ParsePrecision(text, 40)
			if err != nil {
				t.Fatal(err)
			}
			return parsed
		}
		highPrecisionBars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(60*(i+1)), 0).UTC(), Open: value(row[0]), High: value(row[1]), Low: value(row[2]), Close: value(row[3]), Volume: value(row[4])}
	}
	s40, err := ta.NewSeries(highPrecisionBars)
	if err != nil {
		t.Fatal(err)
	}
	threshold, err := num.ParsePrecision("30.0000000000000000000001", 40)
	if err != nil {
		t.Fatal(err)
	}
	rule, err := rules.NewRsiThresholdRule(s40, rules.AboveThreshold, 14, threshold)
	if err != nil || rule.Name != "RsiThresholdRule_ABOVE_14_30.0000000000000000000001" {
		t.Fatalf("高精度阈值标签为 %s，错误 %v", rule.Name, err)
	}
}
