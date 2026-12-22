package rules_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/rules"
	"github.com/biuware/ta4go/num"
)

func closeNum(a, b num.Num) bool {
	if a.IsNaN() || b.IsNaN() {
		return a.IsNaN() && b.IsNaN()
	}
	x, y := a.Float64(), b.Float64()
	return math.Abs(x-y) <= 1e-12*max(1, math.Abs(y))
}

func sameConfidence(a, b rules.ConfidenceEvaluation) bool {
	return a.Index == b.Index && a.Kind == b.Kind && closeNum(a.Score, b.Score) && closeNum(a.Threshold, b.Threshold)
}

func sameLiquidity(a, b rules.LiquidityEvaluation) bool {
	return a.Index == b.Index && a.Usable == b.Usable &&
		closeNum(a.Spread, b.Spread) && closeNum(a.Imbalance, b.Imbalance) &&
		closeNum(a.MaximumSpread, b.MaximumSpread) && closeNum(a.MinimumImbalance, b.MinimumImbalance) &&
		(a.Book == nil) == (b.Book == nil)
}

func checkClosedPositionInvariants(t *testing.T, label string, positions []ta.Position, seriesLen int) {
	t.Helper()
	for i, position := range positions {
		if position.Entry.Index < 0 || position.Entry.Index >= seriesLen ||
			position.Exit.Index < 0 || position.Exit.Index >= seriesLen ||
			position.Entry.Index >= position.Exit.Index {
			t.Errorf("%s 第 %d 笔成交索引无效：入场 %d，离场 %d，序列长度 %d",
				label, i, position.Entry.Index, position.Exit.Index, seriesLen)
			continue
		}
		if i > 0 && position.Entry.Index < positions[i-1].Exit.Index {
			t.Errorf("%s 第 %d 笔成交与上一笔时间重叠：入场 %d，上一笔离场 %d",
				label, i, position.Entry.Index, positions[i-1].Exit.Index)
		}
		if position.Entry.Side != ta.Buy || position.Exit.Side != ta.Sell {
			t.Errorf("%s 第 %d 笔成交方向应为先买后卖，实际入场 %v，离场 %v",
				label, i, position.Entry.Side, position.Exit.Side)
		}
		for _, trade := range []ta.Trade{position.Entry, position.Exit} {
			price := trade.Price.Float64()
			if trade.Price.IsNaN() || math.IsInf(price, 0) || price <= 0 {
				t.Errorf("%s 第 %d 笔成交价格无效：%v", label, i, price)
			}
			if trade.Amount.IsNaN() || trade.Amount.Float64() <= 0 {
				t.Errorf("%s 第 %d 笔成交数量无效：%v", label, i, trade.Amount)
			}
		}
		grossProfit := position.Exit.Value().Sub(position.Entry.Value()).Float64()
		if math.Abs(position.GrossProfit().Float64()-grossProfit) > 1e-9*max(1, math.Abs(grossProfit)) {
			t.Errorf("%s 第 %d 笔毛利润 %g 与离场价值减入场价值 %g 不一致",
				label, i, position.GrossProfit().Float64(), grossProfit)
		}
		ratio := position.Exit.Price.Float64() / position.Entry.Price.Float64()
		if math.Abs(position.GrossReturn().Float64()-ratio) > 1e-12*max(1, math.Abs(ratio)) {
			t.Errorf("%s 第 %d 笔毛收益 %g 与离场价除以入场价 %g 不一致",
				label, i, position.GrossReturn().Float64(), ratio)
		}
	}
}

func TestEvaluatedRuleExampleProperties(t *testing.T) {
	rows := readCSV(t, "../strategies/testdata/bars.csv")
	for _, double := range []bool{false, true} {
		mode := "decimal"
		if double {
			mode = "double"
		}
		t.Run(mode, func(t *testing.T) {
			series := seriesFromRows(t, rows, double)
			score := ta.OfNumericIndicator(series.Close().RSI(14)).DividedBy(100).Indicator
			evaluated, err := rules.RunEvaluatedRuleExample(series, score)
			if err != nil {
				t.Fatal(err)
			}
			if evaluated.Confidence.Name() != "RSI score >= 0.6" ||
				evaluated.TradeBudget.Name() != "Flat with trade budget" ||
				evaluated.Entry.Name() != "Confidence with trade budget" ||
				evaluated.Strategy.Name != "Evaluated confidence gate" {
				t.Errorf("评估示例名称不正确：%s / %s / %s / %s",
					evaluated.Confidence.Name(), evaluated.TradeBudget.Name(),
					evaluated.Entry.Name(), evaluated.Strategy.Name)
			}
			if evaluated.Confidence.Kind != rules.HeuristicScore ||
				evaluated.Confidence.Threshold.IsDouble() != double ||
				!closeNum(evaluated.Confidence.Threshold, num.Double(0.6)) ||
				evaluated.TradeBudget.MaxPositions != 5 {
				t.Errorf("评估示例配置不正确：类型 %v，阈值 %v，预算 %d",
					evaluated.Confidence.Kind, evaluated.Confidence.Threshold, evaluated.TradeBudget.MaxPositions)
			}
			warmUp := evaluated.WarmUp
			if warmUp.Index != 0 || warmUp.Kind != rules.HeuristicScore ||
				warmUp.IsAvailable() || !warmUp.Score.IsNaN() ||
				evaluated.Confidence.ToBoolean(warmUp) || evaluated.Confidence.IsSatisfied(0, nil) {
				t.Errorf("首根预热快照应不可用且不满足：%+v", warmUp)
			}

			unstable := score.UnstableBars()
			if unstable <= 0 || unstable >= series.Len() {
				t.Fatalf("评分预热期异常：%d / %d", unstable, series.Len())
			}
			record := evaluated.Record
			for i := 0; i < series.Len(); i++ {
				snapshot := evaluated.Confidence.Evaluate(i, nil)
				withRecord := evaluated.Confidence.Evaluate(i, &record)
				if snapshot.Index != i || snapshot.Kind != rules.HeuristicScore ||
					snapshot.Threshold.IsDouble() != double || !closeNum(snapshot.Threshold, num.Double(0.6)) {
					t.Errorf("第 %d 根置信度快照元数据不正确：%+v", i, snapshot)
				}
				if !sameConfidence(snapshot, withRecord) {
					t.Errorf("第 %d 根置信度快照不应依赖交易记录：%+v / %+v", i, snapshot, withRecord)
				}
				if i < unstable {
					if snapshot.IsAvailable() || !snapshot.Score.IsNaN() ||
						evaluated.Confidence.ToBoolean(snapshot) || evaluated.Confidence.IsSatisfied(i, nil) {
						t.Errorf("第 %d 根处于预热期却可用或满足：%+v", i, snapshot)
					}
				} else {
					if !snapshot.IsAvailable() || snapshot.Score.IsNaN() {
						t.Fatalf("第 %d 根已过预热期却不可用：%+v", i, snapshot)
					}
					want := snapshot.Score.Float64() >= 0.6-1e-12
					if got := evaluated.Confidence.ToBoolean(snapshot); got != want {
						t.Errorf("第 %d 根评分 %g 的置信度决策为 %t，期望 %t",
							i, snapshot.Score.Float64(), got, want)
					}
					if got := evaluated.Confidence.IsSatisfied(i, nil); got != want {
						t.Errorf("第 %d 根置信度 IsSatisfied 为 %t，期望 %t", i, got, want)
					}
				}

				joined := evaluated.Entry.Evaluate(i, nil)
				if !sameConfidence(joined.Value.Confidence, snapshot) {
					t.Errorf("第 %d 根组合快照未保留置信度快照：%+v / %+v", i, joined.Value.Confidence, snapshot)
				}
				if joined.Value.Exposure.Index != i || joined.Value.Exposure.MaxPositions != 5 ||
					!joined.Value.Exposure.Flat || joined.Value.Exposure.ClosedPositions != 0 {
					t.Errorf("第 %d 根空记录下的预算快照不正确：%+v", i, joined.Value.Exposure)
				}
				wantEntry := evaluated.Confidence.ToBoolean(snapshot) &&
					evaluated.TradeBudget.ToBoolean(joined.Value.Exposure)
				if joined.Satisfied != wantEntry || evaluated.Entry.ToBoolean(joined) != wantEntry {
					t.Errorf("第 %d 根组合决策 %t 与左右决策合取 %t 不一致", i, joined.Satisfied, wantEntry)
				}
			}

			last := series.Len() - 1
			end := evaluated.Entry.Evaluate(last, &record)
			if end.Value.Exposure.Index != last || end.Value.Exposure.MaxPositions != 5 ||
				end.Value.Exposure.ClosedPositions != len(record.Closed) ||
				end.Value.Exposure.Flat != record.IsClosed() {
				t.Errorf("末根记录预算快照不正确：%+v，已平仓 %d，空仓 %t",
					end.Value.Exposure, len(record.Closed), record.IsClosed())
			}
			if !sameConfidence(end.Value.Confidence, evaluated.Confidence.Evaluate(last, &record)) {
				t.Error("末根记录置信度快照与独立评估不一致")
			}
			if !sameConfidence(evaluated.EntryAtEnd.Value.Confidence, end.Value.Confidence) ||
				evaluated.EntryAtEnd.Value.Exposure != end.Value.Exposure ||
				evaluated.EntryAtEnd.Satisfied != end.Satisfied ||
				evaluated.Entry.ToBoolean(evaluated.EntryAtEnd) != end.Satisfied {
				t.Errorf("末根组合快照与重新评估不一致：%+v / %+v", evaluated.EntryAtEnd, end)
			}

			if len(record.Closed) == 0 || len(record.Closed) > evaluated.TradeBudget.MaxPositions {
				t.Errorf("评估示例已平仓 %d 笔，应位于 1..%d 之间",
					len(record.Closed), evaluated.TradeBudget.MaxPositions)
			}
			checkClosedPositionInvariants(t, "评估示例", record.Closed, series.Len())

			rebuiltSeries := seriesFromRows(t, rows, double)
			rebuiltScore := ta.OfNumericIndicator(rebuiltSeries.Close().RSI(14)).DividedBy(100).Indicator
			rebuilt, err := rules.RunEvaluatedRuleExample(rebuiltSeries, rebuiltScore)
			if err != nil {
				t.Fatal(err)
			}
			if len(rebuilt.Record.Closed) != len(record.Closed) {
				t.Fatalf("重建行情后已平仓 %d 笔，原为 %d 笔",
					len(rebuilt.Record.Closed), len(record.Closed))
			}
			for i := range record.Closed {
				got, want := rebuilt.Record.Closed[i], record.Closed[i]
				if got.Entry.Index != want.Entry.Index || got.Exit.Index != want.Exit.Index ||
					!closeNum(got.Entry.Price, want.Entry.Price) || !closeNum(got.Exit.Price, want.Exit.Price) ||
					!closeNum(got.Profit(), want.Profit()) || !closeNum(got.GrossReturn(), want.GrossReturn()) {
					t.Errorf("重建行情后第 %d 笔成交不一致：%+v / %+v", i, got, want)
				}
			}
			for i := 0; i < series.Len(); i++ {
				if evaluated.Confidence.IsSatisfied(i, nil) != rebuilt.Confidence.IsSatisfied(i, nil) ||
					evaluated.Strategy.Exit(i) != rebuilt.Strategy.Exit(i) {
					t.Errorf("重建行情后第 %d 根评估或离场信号不一致", i)
				}
			}
		})
	}
}

func TestOrderBookEvaluatedExampleProperties(t *testing.T) {
	result, err := rules.RunOrderBookEvaluatedExample()
	if err != nil {
		t.Fatal(err)
	}
	seriesLen := result.Series.Len()
	if seriesLen != 4 || len(result.History) != 4 {
		t.Fatalf("盘口示例应包含 4 根行情与 4 个历史盘口，实际 %d / %d", seriesLen, len(result.History))
	}
	if result.Liquidity.Name() != "Captured spread and imbalance" || result.Liquidity.Levels != 1 {
		t.Errorf("流动性规则元数据不正确：%s / %d", result.Liquidity.Name(), result.Liquidity.Levels)
	}
	if !closeNum(result.Liquidity.MaximumSpread, num.Int(3)) ||
		!closeNum(result.Liquidity.MinimumImbalance, num.Double(0.25)) {
		t.Errorf("流动性阈值不正确：%v / %v", result.Liquidity.MaximumSpread, result.Liquidity.MinimumImbalance)
	}
	for i := 0; i < seriesLen; i++ {
		evaluation := result.Liquidity.Evaluate(i, nil)
		book := result.Books.Value(i)
		if evaluation.Index != i || evaluation.Book == nil || evaluation.Book != book {
			t.Errorf("第 %d 根快照未保留对应盘口：%+v", i, evaluation)
		}
		if !closeNum(evaluation.MaximumSpread, result.Liquidity.MaximumSpread) ||
			!closeNum(evaluation.MinimumImbalance, result.Liquidity.MinimumImbalance) {
			t.Errorf("第 %d 根快照阈值与规则不一致：%+v", i, evaluation)
		}
		ordinary := result.Liquidity.ToBoolean(evaluation)
		if i == 2 {
			if evaluation.Usable || !evaluation.Spread.IsNaN() || !evaluation.Imbalance.IsNaN() ||
				ordinary || result.Liquidity.IsSatisfied(i, nil) {
				t.Errorf("未同步盘口应由不可用快照拒绝：%+v", evaluation)
			}
		} else {
			if !evaluation.Usable || !closeNum(evaluation.Spread, num.Int(2)) ||
				!closeNum(evaluation.Imbalance, num.Double(0.6)) ||
				!ordinary || !result.Liquidity.IsSatisfied(i, nil) {
				t.Errorf("同步盘口应满足零附近阈值：%+v", evaluation)
			}
		}
		wantComposition := ordinary && result.Series.Bar(i).Close.Float64() > 101
		if result.RichFirst(i) != wantComposition || result.LegacyFirst(i) != wantComposition ||
			result.RichFirst(i) != result.LegacyFirst(i) {
			t.Errorf("第 %d 根组合决策不正确：richFirst=%t legacyFirst=%t 期望 %t",
				i, result.RichFirst(i), result.LegacyFirst(i), wantComposition)
		}
	}

	captured := result.Captured
	if captured.Index != 1 || captured.Book == nil || captured.Book != result.Books.Value(1) ||
		!captured.Usable || !closeNum(captured.Spread, num.Int(2)) ||
		!closeNum(captured.Imbalance, num.Double(0.6)) || !result.Liquidity.ToBoolean(captured) {
		t.Errorf("第 1 根捕获快照不正确：%+v", captured)
	}
	if result.RichDecision != result.RichFirst(1) || result.LegacyDecision != result.LegacyFirst(1) ||
		!result.RichDecision || !result.LegacyDecision {
		t.Errorf("组合决策与规则评估不一致：%t / %t", result.RichDecision, result.LegacyDecision)
	}
	gap := result.Gap
	if gap.Index != 2 || gap.Book != result.Books.Value(2) || gap.Usable ||
		!gap.Spread.IsNaN() || !gap.Imbalance.IsNaN() || result.Liquidity.ToBoolean(gap) {
		t.Errorf("第 2 根失同步快照不正确：%+v", gap)
	}

	if len(result.Record.Closed) == 0 {
		t.Fatal("盘口示例应至少产生一笔已平仓成交")
	}
	checkClosedPositionInvariants(t, "盘口示例", result.Record.Closed, seriesLen)

	again, err := rules.RunOrderBookEvaluatedExample()
	if err != nil {
		t.Fatal(err)
	}
	if again.Series.Len() != seriesLen || len(again.History) != len(result.History) ||
		again.RichDecision != result.RichDecision || again.LegacyDecision != result.LegacyDecision ||
		!sameLiquidity(again.Captured, captured) || !sameLiquidity(again.Gap, gap) {
		t.Errorf("重复运行盘口示例结果不一致：%+v / %+v", again.Captured, captured)
		return
	}
	for i := 0; i < seriesLen; i++ {
		if (again.Books.Value(i) == nil) != (result.Books.Value(i) == nil) ||
			again.RichFirst(i) != result.RichFirst(i) || again.LegacyFirst(i) != result.LegacyFirst(i) {
			t.Errorf("重复运行第 %d 根盘口对齐或组合结果不一致", i)
		}
	}
	if len(again.Record.Closed) != len(result.Record.Closed) {
		t.Fatalf("重复运行已平仓 %d 笔，原为 %d 笔", len(again.Record.Closed), len(result.Record.Closed))
	}
	for i := range result.Record.Closed {
		got, want := again.Record.Closed[i], result.Record.Closed[i]
		if got.Entry.Index != want.Entry.Index || got.Exit.Index != want.Exit.Index ||
			!closeNum(got.Entry.Price, want.Entry.Price) || !closeNum(got.Exit.Price, want.Exit.Price) ||
			!closeNum(got.Profit(), want.Profit()) || !closeNum(got.GrossReturn(), want.GrossReturn()) {
			t.Errorf("重复运行第 %d 笔成交不一致：%+v / %+v", i, got, want)
		}
	}
}

func smallScoreSeries(t *testing.T, double bool, values ...num.Num) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, len(values))
	for i := range values {
		price := num.Int(int64(i + 1))
		if double {
			price = num.Double(float64(i + 1))
		}
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(60*(i+1)), 0).UTC(), Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(1)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func TestConfidenceGateRuleValidationAndBoundaries(t *testing.T) {
	series := smallScoreSeries(t, false, num.Int(0), num.NaN(), num.Int(0))
	values := []num.Num{num.Int(0), num.NaN(), series.Bar(0).Close.FromFloat(0.49)}
	score := series.Map(0, func(i int, _ ta.Bar) num.Num { return values[i] })
	for _, item := range []struct {
		threshold float64
		kind      rules.ScoreKind
	}{
		{math.NaN(), rules.HeuristicScore}, {math.Inf(1), rules.HeuristicScore},
		{1.01, rules.CalibratedProbability}, {-0.01, rules.CalibratedProbability},
		{0.5, rules.ScoreKind(99)},
	} {
		if _, err := rules.NewConfidenceGateRule(score, item.threshold, item.kind); err == nil {
			t.Errorf("阈值 %v 与类别 %v 应被拒绝", item.threshold, item.kind)
		}
	}
	if _, err := rules.NewConfidenceGateRule(score, 55, rules.HeuristicScore); err != nil {
		t.Errorf("启发式评分应允许有限阈值 55：%v", err)
	}
	if _, err := rules.NewConfidenceGateRule(score, 1, rules.CalibratedProbability); err != nil {
		t.Errorf("校准概率应允许阈值 1：%v", err)
	}
	zeroRule, err := rules.NewConfidenceGateRule(score, 0, rules.CalibratedProbability)
	if err != nil {
		t.Fatal(err)
	}
	zero := zeroRule.Evaluate(0, nil)
	if !zero.IsAvailable() || !zeroRule.ToBoolean(zero) {
		t.Fatal("零分应可用且满足包含式零阈值")
	}
	missing := zeroRule.Evaluate(1, nil)
	if missing.IsAvailable() || zeroRule.ToBoolean(missing) || zeroRule.IsSatisfied(1, nil) {
		t.Fatal("NaN 评分应不可用且不满足")
	}
	strict, err := rules.NewConfidenceGateRule(score, 0.5, rules.CalibratedProbability)
	if err != nil || strict.IsSatisfied(2, nil) {
		t.Fatalf("0.49 分不应满足 0.5 阈值：%v", err)
	}
	for _, double := range []bool{false, true} {
		sample := smallScoreSeries(t, double, num.Int(1))
		score := sample.Constant(sample.Bar(0).Close.FromFloat(0.6))
		rule, err := rules.NewConfidenceGateRule(score, 0.5, rules.CalibratedProbability)
		if err != nil || rule.Threshold.IsDouble() != double || !rule.IsSatisfied(0, nil) {
			t.Fatalf("双精度=%t 时阈值类型或比较错误：%v", double, err)
		}
	}
}

func TestConfidenceGateWarmupMatchesIndicatorStability(t *testing.T) {
	series := smallScoreSeries(t, false, num.Int(1), num.Int(2), num.Int(3), num.Int(2), num.Int(3), num.Int(4), num.Int(5), num.Int(4), num.Int(5), num.Int(6))
	rsi := series.Close().RSI(3)
	rule, err := rules.NewConfidenceGateRule(rsi, 0, rules.HeuristicScore)
	if err != nil {
		t.Fatal(err)
	}
	for i := range rsi.UnstableBars() {
		if rule.Evaluate(i, nil).IsAvailable() || rule.IsSatisfied(i, nil) {
			t.Errorf("第 %d 根仍处于 RSI 预热期", i)
		}
	}
	if !rule.Evaluate(rsi.UnstableBars(), nil).IsAvailable() || !rule.IsSatisfied(rsi.UnstableBars(), nil) {
		t.Fatal("RSI 首个稳定点应可用并满足零阈值")
	}
}

func TestExposureAndBudgetRules(t *testing.T) {
	if _, err := rules.NewFlatWithTradeBudgetRule(0); err == nil {
		t.Fatal("零交易预算应被拒绝")
	}
	rule, err := rules.NewFlatWithTradeBudgetRule(1)
	if err != nil {
		t.Fatal(err)
	}
	record := ta.Record{}
	flat := rule.Evaluate(0, &record)
	record.Open = &ta.Trade{Index: 0}
	if !rule.ToBoolean(flat) || rule.IsSatisfied(1, &record) {
		t.Fatal("旧空仓快照应保持满足，新评估应观察到未平仓")
	}
	record.Open = nil
	record.Closed = []ta.Position{{}}
	exhausted := rule.Evaluate(2, &record)
	if !exhausted.Flat || exhausted.ClosedPositions != 1 || rule.ToBoolean(exhausted) || !rule.IsSatisfied(2, nil) {
		t.Fatal("达到预算后带记录评估应拒绝，空记录仍为独立空仓")
	}
}

func TestOrderBookLiquidityRuleValidationAndSnapshots(t *testing.T) {
	result, err := rules.RunOrderBookEvaluatedExample()
	if err != nil {
		t.Fatal(err)
	}
	prototype := result.Series.Bar(0).Close
	one, zero := prototype.FromFloat(1), prototype.FromFloat(0)
	for _, item := range []struct {
		levels           int
		maximumSpread    num.Num
		minimumImbalance num.Num
	}{
		{0, one, zero}, {1, num.NaN(), zero}, {1, prototype.FromFloat(-1), zero},
		{1, one, prototype.FromFloat(2)}, {1, one, prototype.FromFloat(-2)},
		{1, num.Double(1), zero},
	} {
		if _, err := rules.NewOrderBookLiquidityRule(result.Books, item.levels, item.maximumSpread, item.minimumImbalance); err == nil {
			t.Errorf("无效盘口阈值未被拒绝：%+v", item)
		}
	}
	if _, err := rules.NewOrderBookLiquidityRule(nil, 1, one, zero); err == nil {
		t.Fatal("空盘口来源应被拒绝")
	}
	// 锁定盘口满足包含式零阈值，且评估结果不会在投影时重新读取来源。
	start := time.Unix(0, 0).UTC()
	locked, err := ta.NewOrderBook(prototype, ta.BookMetadata{Venue: "v", Instrument: "i", QuantityUnit: "u", AvailableTime: start, Synchronized: true, CompleteBids: true, CompleteAsks: true},
		[]ta.BookLevel{{Price: prototype.FromFloat(100), Amount: prototype.FromFloat(2)}}, []ta.BookLevel{{Price: prototype.FromFloat(100), Amount: prototype.FromFloat(2)}})
	if err != nil {
		t.Fatal(err)
	}
	bars := make([]ta.Bar, 3)
	for i := range bars {
		bars[i] = ta.Bar{Period: time.Second, End: start.Add(time.Duration(i+1) * time.Second), Open: prototype.FromFloat(100), High: prototype.FromFloat(100), Low: prototype.FromFloat(100), Close: prototype.FromFloat(100), Volume: one}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	source := &mutableBookSource{series: series, book: locked}
	rule, err := rules.NewOrderBookLiquidityRule(source, 1, zero, zero)
	if err != nil {
		t.Fatal(err)
	}
	captured := rule.Evaluate(0, nil)
	if !captured.Usable || !rule.ToBoolean(captured) || source.reads != 1 {
		t.Fatalf("锁定盘口应满足零阈值：%+v，读取次数 %d", captured, source.reads)
	}
	source.book = nil
	if !rule.ToBoolean(captured) || source.reads != 1 {
		t.Fatal("旧快照投影不应重读来源")
	}
	if fresh := rule.Evaluate(1, nil); fresh.Usable || rule.ToBoolean(fresh) || source.reads != 2 {
		t.Fatalf("新评估应读取来源并发现缺失盘口：%+v，读取次数 %d", fresh, source.reads)
	}
	source.book, source.unstable = locked, 2
	if value := rule.Evaluate(1, nil); value.Book != nil || value.Usable || source.reads != 2 {
		t.Fatalf("预热期不应读取盘口来源：%+v，读取次数 %d", value, source.reads)
	}
	if value := rule.Evaluate(2, nil); value.Book == nil || !value.Usable || source.reads != 3 {
		t.Fatalf("预热边界后应读取盘口：%+v，读取次数 %d", value, source.reads)
	}
}

type mutableBookSource struct {
	series   *ta.Series
	book     *ta.OrderBook
	unstable int
	reads    int
}

func (s *mutableBookSource) Value(int) *ta.OrderBook {
	s.reads++
	return s.book
}
func (s *mutableBookSource) UnstableBars() int  { return s.unstable }
func (s *mutableBookSource) Series() *ta.Series { return s.series }
