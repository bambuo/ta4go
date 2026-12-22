package ta_test

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func TestCompatibilityRulesAndCriteriaProperties(t *testing.T) {
	first := buildCompatRulesCriteria(t)
	second := buildCompatRulesCriteria(t)
	if len(first) == 0 || len(first) != len(second) {
		t.Fatalf("兼容规则与绩效字段数量不一致：%d vs %d", len(first), len(second))
	}
	for key, value := range first {
		if second[key] != value {
			t.Fatalf("%s 的两次构建结果不可复现：%s vs %s", key, value, second[key])
		}
		if strings.HasSuffix(key, "|bits") {
			continue
		}
		if strings.Contains(value, "Inf") {
			t.Fatalf("%s 的值为无穷大：%q", key, value)
		}
	}
}

func buildCompatRulesCriteria(t *testing.T) map[string]string {
	actual := make(map[string]string)
	put := func(mode, name string, index int, field, value string) {
		actual[mode+"-"+name+"|"+strconv.Itoa(index)+"|"+field] = value
	}
	dumpRule := func(mode, name string, rule ta.Rule) {
		put(mode, name, -1, "unstable", "0")
		for i := range 41 {
			put(mode, name, i, "value", strconv.FormatBool(rule(i)))
		}
	}
	dumpPositionRule := func(mode, name string, rule ta.PositionRule, record ta.Record) {
		for i := range 41 {
			put(mode, name, i, "value", strconv.FormatBool(rule(i, record)))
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
		closePrice := s.Close()
		avg := closePrice.SMA(3)
		up, down := closePrice.Over(avg), closePrice.Under(avg)
		booleanValues := s.MapValues(0, func(i int, _ ta.Bar) bool { return i%4 == 1 })
		dateTime := s.DateTime()
		standalone := []struct {
			name string
			rule ta.Rule
		}{
			{"boolean-indicator", ta.BooleanIndicatorRule(booleanValues)},
			{"and-threshold", ta.AndWithThreshold(up, down, 4)},
			{"or-threshold", ta.OrWithThreshold(down, ta.Fixed(2, 8, 15), 3)},
			{"equal-constant", ta.IsEqualRule(closePrice, 10)},
			{"in-pipe", ta.InPipeRule(closePrice, s.Constant(value("13")), s.Constant(value("9")))},
			{"highest", ta.IsHighestRule(closePrice, 4)},
			{"lowest", ta.IsLowestRule(closePrice, 4)},
			{"day", ta.DayOfWeekRule(dateTime, 4)},
			{"hour", ta.HourOfDayRule(dateTime, 0)},
			{"minute", ta.MinuteOfHourRule(dateTime, 1, 3, 8, 13, 21, 34)},
			{"time-range", ta.TimeRangeRule(dateTime, ta.TimeRange{From: 0, To: 120}, ta.TimeRange{From: 900, To: 1320})},
		}
		for _, item := range standalone {
			dumpRule(mode, "rule-"+item.name, item.rule)
		}
		record := s.Run(ta.Strategy{Entry: up, Exit: down})
		atr := s.ATR(5)
		positionRules := []struct {
			name string
			rule ta.PositionRule
		}{
			{"opened-min", ta.OpenedPositionMinimumBarCountRule(3)},
			{"open-duration", ta.OpenPositionDurationRule(s.Constant(value("3")))},
			{"cooldown", ta.LossTriggeredCooldownRule(s.Constant(value("3")), nil, nil)},
			{"cooldown-buy-reset", ta.LossTriggeredCooldownRule(s.Constant(value("4")), ta.Boolean(true), new(ta.Buy))},
			{"wait-buy", ta.WaitFor(ta.Buy, 3)},
			{"stop-loss", ta.StopLossRule(closePrice, value("5"))},
			{"stop-gain", ta.StopGainRule(closePrice, value("5"))},
			{"fixed-loss", ta.FixedAmountStopLossRule(closePrice, value("2"))},
			{"fixed-gain", ta.FixedAmountStopGainRule(closePrice, value("2"))},
			{"trailing-fixed-loss", ta.TrailingFixedAmountStopLossRule(closePrice, value("2"), 3)},
			{"trailing-fixed-gain", ta.TrailingFixedAmountStopGainRule(closePrice, value("2"), 3)},
			{"trailing-loss", ta.TrailingStopLossRule(closePrice, value("5"), 3)},
			{"trailing-gain", ta.TrailingStopGainRule(closePrice, value("5"), 3)},
			{"atr-loss", ta.AverageTrueRangeStopLossRule(closePrice, 5, value("1.5"))},
			{"atr-gain", ta.AverageTrueRangeStopGainRule(closePrice, 5, value("1.5"))},
			{"atr-trailing-loss", ta.AverageTrueRangeTrailingStopLossRule(closePrice, 5, value("1.5"), 3)},
			{"atr-trailing-gain", ta.AverageTrueRangeTrailingStopGainRule(closePrice, 5, value("1.5"), 3)},
			{"volatility-loss", ta.VolatilityStopLossRule(closePrice, atr, value("1.5"))},
			{"volatility-gain", ta.VolatilityStopGainRule(closePrice, atr, value("1.5"))},
			{"volatility-trailing-loss", ta.VolatilityTrailingStopLossRule(closePrice, atr, value("1.5"), 3)},
			{"volatility-trailing-gain", ta.VolatilityTrailingStopGainRule(closePrice, atr, value("1.5"), 3)},
		}
		openRecord := ta.Record{Open: &ta.Trade{Index: 1, Price: value("10"), Side: ta.Buy, Amount: value("1")}}
		for _, item := range positionRules {
			dumpPositionRule(mode, "position-rule-"+item.name, item.rule, openRecord)
		}
		netReturn := ta.NetReturnCriterion(ta.MultiplicativeReturn)
		hold := ta.HoldBenchmark{Side: ta.Buy, Amount: num.Int(1)}
		enterHold := ta.EnterAndHoldCriterion(ta.Buy, num.Int(1), netReturn.Calculate)
		drawdown := ta.EquitySettings{}
		upper := value("1.5")
		criteria := []struct {
			name      string
			criterion ta.Criterion
		}{
			{"gross-profit", ta.GrossProfitCriterion()}, {"gross-loss", ta.GrossLossCriterion()},
			{"gross-profit-loss", ta.GrossProfitLossCriterion()},
			{"gross-pct-decimal", ta.GrossProfitLossPercentageCriterion(ta.DecimalReturn)},
			{"gross-pct-multiple", ta.GrossProfitLossPercentageCriterion(ta.MultiplicativeReturn)},
			{"gross-average-profit", ta.GrossAverageProfitCriterion()}, {"gross-average-loss", ta.GrossAverageLossCriterion()},
			{"gross-ratio", ta.GrossProfitLossRatioCriterion()},
			{"net-profit", ta.NetProfitCriterion()}, {"net-loss", ta.NetLossCriterion()},
			{"net-profit-loss", ta.NetProfitLossCriterion()},
			{"net-pct-decimal", ta.NetProfitLossPercentageCriterion(ta.DecimalReturn)},
			{"net-pct-multiple", ta.NetProfitLossPercentageCriterion(ta.MultiplicativeReturn)},
			{"net-average-profit", ta.NetAverageProfitCriterion()}, {"net-average-loss", ta.NetAverageLossCriterion()},
			{"net-ratio", ta.NetProfitLossRatioCriterion()},
			{"max-consecutive-profit", ta.MaxConsecutiveProfitCriterion()}, {"max-consecutive-loss", ta.MaxConsecutiveLossCriterion()},
			{"max-profit", ta.MaxPositionNetProfitCriterion()}, {"max-loss", ta.MaxPositionNetLossCriterion()},
			{"bars", ta.NumberOfBarsCriterion()}, {"wins", ta.NumberOfWinningPositionsCriterion()},
			{"losses", ta.NumberOfLosingPositionsCriterion()}, {"break-even", ta.NumberOfBreakEvenPositionsCriterion()},
			{"positions-closed", ta.NumberOfPositionsCriterion()}, {"positions-all", ta.NumberOfPositionsCriterion(ta.PositionsAll)},
			{"consecutive-profit", ta.NumberOfConsecutivePositionsCriterion(true)}, {"consecutive-loss", ta.NumberOfConsecutivePositionsCriterion(false)},
			{"win-rate", ta.PositionsRatioCriterion(true, ta.DecimalReturn)}, {"loss-rate", ta.PositionsRatioCriterion(false, ta.DecimalReturn)},
			{"duration", ta.PositionDurationCriterion()}, {"avg-return-bar", ta.AverageReturnPerBarCriterion(ta.DecimalReturn)},
			{"in-position", ta.InPositionPercentageCriterion(ta.DecimalReturn)}, {"open-basis", ta.OpenPositionCostBasisCriterion()},
			{"unrealized", ta.OpenPositionUnrealizedProfitCriterion()}, {"expectancy", ta.ExpectancyCriterion()},
			{"sqn", ta.SqnCriterion()}, {"capital", ta.ReturnOnCapitalCriterion(num.Int(1000))},
			{"total-fees", ta.TotalFeesCriterion()}, {"commissions", ta.CommissionsCriterion()},
			{"commission-impact", ta.CommissionsImpactPercentageCriterion(ta.DecimalReturn)},
			{"linear-cost", ta.LinearTransactionCostCriterion(num.Int(1000), value("0.001"), value("0.5"))},
			{"cpk", ta.ProcessCapabilityCriterion(value("0.1"), &upper)},
			{"var", ta.ValueAtRiskCriterion(0.9, ta.DecimalReturn)}, {"es", ta.ExpectedShortfallCriterion(0.9, ta.DecimalReturn)},
			{"omega", ta.OmegaRatioCriterion(value("0.001"), ta.DecimalReturn)},
			{"max-dd", ta.MaximumDrawdownCriterion()}, {"max-abs-dd", ta.MaximumAbsoluteDrawdownCriterion()},
			{"max-dd-length", ta.MaximumDrawdownBarLengthCriterion()},
			{"return-over-dd", ta.ReturnOverMaxDrawdownCriterion(ta.DecimalReturn)},
			{"mc-dd", ta.MonteCarloMaximumDrawdownCriterion()},
			{"rmultiple", ta.RMultipleCriterion(ta.StopLossRisk(value("5")))},
			{"net-return", netReturn.Calculate}, {"enter-hold", enterHold},
			{"active-return", ta.ActiveReturnCriterion(netReturn, ta.ReturnCriterion{Calculate: enterHold, Kind: ta.MultiplicativeReturn}, ta.DecimalReturn)},
			{"active-vs-hold", ta.ActiveReturnVersusEnterAndHoldCriterion(netReturn, hold, ta.DecimalReturn)},
			{"versus-hold", ta.VersusEnterAndHoldReturnCriterion(netReturn, hold, ta.DecimalReturn)},
		}
		_ = drawdown
		for _, item := range criteria {
			result := item.criterion(s, record)
			put(mode, "criterion-"+item.name, -1, "value", result.String())
			if double {
				put(mode, "criterion-"+item.name, -1, "bits", strconv.FormatUint(math.Float64bits(result.Float64()), 16))
			}
		}
	}
	return actual
}

//go:fix inline
func sidePointer(side ta.Side) *ta.Side { return new(side) }
