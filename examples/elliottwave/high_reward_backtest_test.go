package elliottwave_test

import (
	"math"
	"reflect"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/elliottwave"
	"github.com/biuware/ta4go/examples/strategies"
	"github.com/biuware/ta4go/num"
)

func sameBacktestNumber(left, right num.Num) bool {
	if left.IsNaN() && right.IsNaN() {
		return true
	}
	return elliottNear(left.Float64(), right.Float64())
}

func firstBarsSeries(t *testing.T, series *ta.Series, count int) *ta.Series {
	t.Helper()
	if count <= 0 || count > series.Len() {
		t.Fatalf("截取数量 %d 超出行情长度 %d", count, series.Len())
	}
	bars := make([]ta.Bar, count)
	for i := range bars {
		bars[i] = series.Bar(i)
	}
	trimmed, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return trimmed
}

func TestHighRewardBacktestProperties(t *testing.T) {
	specs := elliottwave.DefaultHighRewardBacktestSpecs()
	if len(specs) != 4 {
		t.Fatalf("默认高回报回测参数应有四组，实际 %d", len(specs))
	}
	labels := map[string]bool{}
	for i, spec := range specs {
		if spec.Label == "" || labels[spec.Label] {
			t.Errorf("第 %d 组参数标签为空或重复：%q", i, spec.Label)
		}
		labels[spec.Label] = true
		if err := strategies.ValidateHighRewardElliottSettings(spec.Settings); err != nil {
			t.Errorf("第 %d 组参数无效：%v", i, err)
		}
		if !elliottInRange(spec.Settings.MinimumPhaseProbability, 0, 1) || spec.Settings.MinimumPhaseProbability == 0 {
			t.Errorf("第 %d 组最小阶段概率超出范围：%v", i, spec.Settings.MinimumPhaseProbability)
		}
		if spec.Settings.ProfitTargetPercentage < spec.Settings.FixedStopLossPercentage {
			t.Errorf("第 %d 组止盈目标低于止损：%+v", i, spec.Settings)
		}
		if spec.Settings.MaximumHoldingBars <= 0 || spec.Settings.TrailingLookbackBars <= 0 ||
			spec.Settings.ATRBarCount <= 0 || spec.Settings.ATRMultiplier <= 0 {
			t.Errorf("第 %d 组窗口或 ATR 参数应为正：%+v", i, spec.Settings)
		}
		forecast := spec.Settings.ForecastSettings
		if forecast.TrainingLookbackBars <= 0 || forecast.NeighborCount <= 0 ||
			forecast.MinimumSamples <= 0 || forecast.MinimumSamples > forecast.NeighborCount ||
			!elliottInRange(forecast.MinimumScenarioConfidence, 0, 1) ||
			!elliottFinite(forecast.MaximumAnalogDistance) || forecast.MaximumAnalogDistance <= 0 {
			t.Errorf("第 %d 组经验预测设置无效：%+v", i, forecast)
		}
	}

	full := loadExampleSeries(t, elliottwave.DefaultHighRewardBacktestResource)
	series := firstBarsSeries(t, full, 90)
	results, err := elliottwave.RunHighRewardElliottBacktests(series)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != len(specs) {
		t.Fatalf("返回结果数量为 %d，期望 %d", len(results), len(specs))
	}
	totalPositions := 0
	for i, result := range results {
		if result.Label != specs[i].Label {
			t.Errorf("第 %d 组结果标签为 %q，期望 %q", i, result.Label, specs[i].Label)
		}
		if !reflect.DeepEqual(result.Settings, specs[i].Settings) {
			t.Errorf("%s 结果设置与默认参数不一致：%+v 与 %+v", result.Label, result.Settings, specs[i].Settings)
		}
		if result.Record.PositionCount() != len(result.Record.Closed) {
			t.Errorf("%s 持仓计数 %d 与已平仓记录 %d 不一致",
				result.Label, result.Record.PositionCount(), len(result.Record.Closed))
		}
		totalPositions += result.Record.PositionCount()
		wins := 0
		for tradeIndex, position := range result.Record.Closed {
			entry, exit := position.Entry, position.Exit
			if entry.Index < 0 || exit.Index < 0 || exit.Index >= series.Len() || entry.Index >= exit.Index {
				t.Errorf("%s 第 %d 笔成交索引越界或未正向推进：入场 %d，出场 %d",
					result.Label, tradeIndex, entry.Index, exit.Index)
			}
			if entry.Side != ta.Buy || exit.Side != ta.Sell {
				t.Errorf("%s 第 %d 笔成交方向应为一买一卖，实际 %v / %v",
					result.Label, tradeIndex, entry.Side, exit.Side)
			}
			for sideName, price := range map[string]num.Num{"入场": entry.Price, "出场": exit.Price} {
				if !elliottFinite(price.Float64()) || price.Float64() <= 0 {
					t.Errorf("%s 第 %d 笔成交%s价格非法：%v", result.Label, tradeIndex, sideName, price)
				}
			}
			if !elliottFinite(entry.Amount.Float64()) || entry.Amount.Float64() <= 0 {
				t.Errorf("%s 第 %d 笔成交数量非法：%v", result.Label, tradeIndex, entry.Amount)
			}
			if !elliottFinite(position.Cost().Float64()) || position.Cost().Float64() < 0 {
				t.Errorf("%s 第 %d 笔成交成本非法：%v", result.Label, tradeIndex, position.Cost())
			}
			expectedProfit := exit.Price.Sub(entry.Price).Mul(entry.Amount).Sub(position.Cost())
			if !sameBacktestNumber(position.Profit(), expectedProfit) {
				t.Errorf("%s 第 %d 笔成交利润 %v，按价差与成本应为 %v",
					result.Label, tradeIndex, position.Profit(), expectedProfit)
			}
			if position.Profit().Float64() > 0 {
				wins++
			}
		}
		if !sameBacktestNumber(result.NetProfit, ta.NetProfitLossCriterion()(series, result.Record)) {
			t.Errorf("%s 净盈亏与重算结果不一致", result.Label)
		}
		if !sameBacktestNumber(result.GrossReturn, ta.GrossReturnCriterion(ta.MultiplicativeReturn).Calculate(series, result.Record)) {
			t.Errorf("%s 总收益与重算结果不一致", result.Label)
		}
		if !sameBacktestNumber(result.ProfitFactor, ta.GrossProfitLossRatioCriterion()(series, result.Record)) {
			t.Errorf("%s 盈亏比与重算结果不一致", result.Label)
		}
		if !sameBacktestNumber(result.MaxDrawdown, ta.MaximumDrawdownCriterion()(series, result.Record)) {
			t.Errorf("%s 最大回撤与重算结果不一致", result.Label)
		}
		if !sameBacktestNumber(result.WinRate, ta.PositionsRatioCriterion(true, ta.DecimalReturn)(series, result.Record)) {
			t.Errorf("%s 胜率与重算结果不一致", result.Label)
		}
		if !sameBacktestNumber(result.Expectancy, ta.ExpectancyCriterion()(series, result.Record)) {
			t.Errorf("%s 期望收益与重算结果不一致", result.Label)
		}

		if result.Record.PositionCount() > 0 {
			winRate := result.WinRate.Float64()
			if !elliottInRange(winRate, 0, 1) {
				t.Errorf("%s 胜率超出范围：%v", result.Label, winRate)
			}
			expectedWinRate := float64(wins) / float64(result.Record.PositionCount())
			if math.Abs(winRate-expectedWinRate) > 1e-9 {
				t.Errorf("%s 胜率 %v 与盈利笔数比例 %v 不一致", result.Label, winRate, expectedWinRate)
			}
			if !elliottFinite(result.NetProfit.Float64()) {
				t.Errorf("%s 净盈亏非有限：%v", result.Label, result.NetProfit)
			}
			if !elliottFinite(result.GrossReturn.Float64()) || result.GrossReturn.Float64() <= 0 {
				t.Errorf("%s 总收益应为正有限数：%v", result.Label, result.GrossReturn)
			}
			if !elliottFinite(result.MaxDrawdown.Float64()) || result.MaxDrawdown.Float64() < 0 {
				t.Errorf("%s 最大回撤应为非负有限数：%v", result.Label, result.MaxDrawdown)
			}
			profitFactor := result.ProfitFactor.Float64()
			if math.IsNaN(profitFactor) || math.IsInf(profitFactor, -1) || profitFactor < 0 {
				t.Errorf("%s 盈亏比非法：%v", result.Label, result.ProfitFactor)
			}
			if !elliottFinite(result.Expectancy.Float64()) {
				t.Errorf("%s 期望收益非有限：%v", result.Label, result.Expectancy)
			}
		} else if !result.WinRate.IsNaN() {
			t.Errorf("%s 无成交时胜率应为 NaN，实际 %v", result.Label, result.WinRate)
		}
	}
	if totalPositions == 0 {
		t.Fatal("截断的真实行情应至少产生一笔已平仓成交")
	}

	if _, err := elliottwave.RunHighRewardElliottBacktests(nil); err == nil {
		t.Error("空行情应被拒绝")
	}
	emptySeries, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := elliottwave.RunHighRewardElliottBacktests(emptySeries); err == nil {
		t.Error("无 K 线行情应被拒绝")
	}
}
