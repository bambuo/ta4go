package walkforward_test

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/datasources"
	"github.com/biuware/ta4go/examples/walkforward"
	"github.com/biuware/ta4go/num"
)

func loadBitstampSeries(t *testing.T) *ta.Series {
	t.Helper()
	resource := filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources", "Bitstamp-BTC-USD-PT5M-20131125_20131201.csv")
	series, err := datasources.LoadBitstampSeries(resource)
	if err != nil || series == nil {
		t.Fatalf("加载 Bitstamp 行情失败：%v", err)
	}
	return series
}

func syntheticSeries(t *testing.T, count int) *ta.Series {
	t.Helper()
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	bars := make([]ta.Bar, count)
	previousClose := num.Double(100)
	for i := range count {
		closeValue := num.Double(100 + 10*math.Sin(float64(i)/7) + float64(i)*0.02)
		open := previousClose
		high := num.Double(math.Max(open.Float64(), closeValue.Float64()) + 1)
		low := num.Double(math.Min(open.Float64(), closeValue.Float64()) - 1)
		bars[i] = ta.Bar{
			Period: 5 * time.Minute,
			End:    start.Add(time.Duration(i+1) * 5 * time.Minute),
			Open:   open, High: high, Low: low, Close: closeValue,
			Volume: num.Int(1), Amount: num.Int(1),
		}
		previousClose = closeValue
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func approxEqual(a, b num.Num, tolerance float64) bool {
	af, bf := a.Float64(), b.Float64()
	return math.Abs(af-bf) <= tolerance*math.Max(1, math.Max(math.Abs(af), math.Abs(bf)))
}

func finite(value num.Num) bool {
	return !value.IsNaN() && !math.IsInf(value.Float64(), 0)
}

func TestWalkForwardPropertiesOnMarketData(t *testing.T) {
	series := loadBitstampSeries(t)
	length := series.Len()
	result, err := walkforward.RunWalkForward(series)
	if err != nil {
		t.Fatal(err)
	}
	if result.Series != series || series.Len() != length {
		t.Fatal("结果应引用且不修改输入行情")
	}
	config := result.Config
	if config.MinTrainBars <= 0 || config.TestBars <= 0 || config.StepBars <= 0 ||
		config.HoldoutBars < 0 || config.PurgeBars < 0 || config.EmbargoBars < 0 {
		t.Fatalf("前推配置非法：%+v", config)
	}
	if result.ConfigHash == "" || result.ConfigHash != config.ConfigHash() || result.ConfigHash != series.WalkForwardConfig().ConfigHash() {
		t.Fatalf("配置哈希不一致：%s", result.ConfigHash)
	}

	wantNames := map[string]bool{
		"CCI Correction":  true,
		"Global Extrema":  true,
		"Moving Momentum": true,
		"RSI-2":           true,
	}
	if len(result.Scores) != len(wantNames) {
		t.Fatalf("策略数量 %d 应为 %d", len(result.Scores), len(wantNames))
	}
	seen := make(map[string]bool, len(wantNames))
	criterion := ta.GrossReturnCriterion(ta.MultiplicativeReturn).Calculate
	prototype := series.Bar(0).Close
	one := prototype.FromFloat(1)
	for i := range result.Scores {
		score := result.Scores[i]
		if !wantNames[score.Name] || seen[score.Name] {
			t.Fatalf("策略名称缺失或重复：%q", score.Name)
		}
		seen[score.Name] = true
		if score.Result.Series != series {
			t.Fatalf("策略 %s 未引用输入行情", score.Name)
		}
		if len(score.Result.Folds) == 0 {
			t.Fatalf("策略 %s 应有前推折", score.Name)
		}
		ids := make(map[string]bool, len(score.Result.Folds))
		holdoutCount := 0
		for fi, fold := range score.Result.Folds {
			split := fold.Split
			if split.ID == "" || ids[split.ID] {
				t.Fatalf("策略 %s 第 %d 折标识缺失或重复：%q", score.Name, fi, split.ID)
			}
			ids[split.ID] = true
			if split.TrainStart < 0 || split.TrainStart > split.TrainEnd || split.TrainEnd >= length {
				t.Fatalf("策略 %s 第 %d 折训练区间越界：%+v", score.Name, fi, split)
			}
			if split.TestStart < 0 || split.TestStart > split.TestEnd || split.TestEnd >= length {
				t.Fatalf("策略 %s 第 %d 折测试区间越界：%+v", score.Name, fi, split)
			}
			if split.TestStart <= split.TrainEnd {
				t.Fatalf("策略 %s 第 %d 折训练与测试区间未隔离：%+v", score.Name, fi, split)
			}
			if split.TrainBarCount() < config.MinTrainBars {
				t.Fatalf("策略 %s 第 %d 折训练长度不足：%d", score.Name, fi, split.TrainBarCount())
			}
			if split.TestBarCount() > config.TestBars {
				t.Fatalf("策略 %s 第 %d 折测试长度超出配置：%d", score.Name, fi, split.TestBarCount())
			}
			if split.Holdout {
				holdoutCount++
				if split.TestEnd != length-1 {
					t.Fatalf("策略 %s 保留折未覆盖序列末尾：%+v", score.Name, split)
				}
			} else if config.HoldoutBars > 0 && split.TestEnd >= length-config.HoldoutBars {
				t.Fatalf("策略 %s 第 %d 折侵入保留区间：%+v", score.Name, fi, split)
			}
			if fold.Record.Open != nil {
				t.Fatalf("策略 %s 第 %d 折期末应强制平仓", score.Name, fi)
			}
			for pi, position := range fold.Record.Closed {
				if position.Entry.Index < split.TestStart || position.Exit.Index > split.TestEnd || position.Entry.Index >= position.Exit.Index {
					t.Fatalf("策略 %s 第 %d 折第 %d 笔超出测试区间：%d -> %d [%d,%d]",
						score.Name, fi, pi, position.Entry.Index, position.Exit.Index, split.TestStart, split.TestEnd)
				}
			}
		}
		if holdoutCount > 1 {
			t.Fatalf("策略 %s 保留折过多：%d", score.Name, holdoutCount)
		}
		holdoutFold, hasFold := score.Result.HoldoutFold()
		if hasFold != score.HasHoldoutValue {
			t.Fatalf("策略 %s 保留折存在性与标志不一致", score.Name)
		}
		if !hasFold {
			t.Fatalf("真实行情应生成保留折：%s", score.Name)
		}
		if len(score.OutOfSample) != 1 {
			t.Fatalf("策略 %s 样本外数量 %d 应为 1", score.Name, len(score.OutOfSample))
		}
		expectedHoldout := criterion(series, holdoutFold.Record)
		if !score.HoldoutValue.Equal(expectedHoldout) || !score.OutOfSample[0].Equal(expectedHoldout) {
			t.Fatalf("策略 %s 保留折指标不一致：%s vs %s", score.Name, score.HoldoutValue, expectedHoldout)
		}
		if !finite(score.AverageOOS) || !finite(score.HoldoutValue) {
			t.Fatalf("策略 %s 指标应为有限值：avg=%s holdout=%s", score.Name, score.AverageOOS, score.HoldoutValue)
		}
		if !score.AverageOOS.Equal(score.OutOfSample[0]) {
			t.Fatalf("策略 %s 单值平均应为自身：%s vs %s", score.Name, score.AverageOOS, score.OutOfSample[0])
		}
	}

	var best *walkforward.StrategyScore
	for i := range result.Scores {
		if result.Scores[i].Name == result.BestName {
			best = &result.Scores[i]
		}
	}
	if best == nil {
		t.Fatalf("最佳策略 %q 不在评分列表中", result.BestName)
	}
	for _, score := range result.Scores {
		if best.AverageOOS.Less(score.AverageOOS) {
			t.Fatalf("最佳策略 %s 平均样本外 %s 低于 %s 的 %s", result.BestName, best.AverageOOS, score.Name, score.AverageOOS)
		}
	}

	if len(result.Combined.Backtest.Statements) == 0 {
		t.Fatal("合并回测缺少报表")
	}
	if len(result.Combined.WalkForward.Folds) != len(best.Result.Folds) {
		t.Fatalf("合并前推折数 %d 应与最佳策略 %d 一致", len(result.Combined.WalkForward.Folds), len(best.Result.Folds))
	}
	combinedOOS := result.Combined.WalkForward.OutOfSampleCriterionValues(criterion)
	if len(combinedOOS) != len(best.OutOfSample) {
		t.Fatalf("合并前推样本外数量 %d 应为 %d", len(combinedOOS), len(best.OutOfSample))
	}
	for i := range combinedOOS {
		if !combinedOOS[i].Equal(best.OutOfSample[i]) {
			t.Fatalf("合并前推与最佳策略样本外 %d 不一致：%s vs %s", i, combinedOOS[i], best.OutOfSample[i])
		}
	}
	statement := result.Combined.Backtest.Statements[0]
	if !finite(result.BacktestGrossReturn) || !result.BacktestGrossReturn.Equal(statement.Record.GrossReturn()) {
		t.Fatalf("合并回测收益 %s 应为报表总收益 %s", result.BacktestGrossReturn, statement.Record.GrossReturn())
	}
	if len(combinedOOS) == 0 {
		if !result.CombinedOOSAverage.Equal(one) {
			t.Fatalf("无样本外折时平均应为 1：%s", result.CombinedOOSAverage)
		}
	} else {
		sum := combinedOOS[0].FromFloat(0)
		for _, value := range combinedOOS {
			sum = sum.Add(value)
		}
		expectedAverage := sum.Div(combinedOOS[0].FromFloat(float64(len(combinedOOS))))
		if !approxEqual(result.CombinedOOSAverage, expectedAverage, 1e-12) {
			t.Fatalf("合并样本外平均 %s 应为 %s", result.CombinedOOSAverage, expectedAverage)
		}
	}
}

func TestWalkForwardDeterministicAndShortSeries(t *testing.T) {
	series := syntheticSeries(t, 320)
	first, err := walkforward.RunWalkForward(series)
	if err != nil {
		t.Fatal(err)
	}
	second, err := walkforward.RunWalkForward(series)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Scores) != 4 || len(first.Scores[0].Result.Folds) == 0 {
		t.Fatalf("合成行情应产生完整评分和前推折：%d", len(first.Scores[0].Result.Folds))
	}
	if first.ConfigHash != second.ConfigHash || first.BestName != second.BestName {
		t.Fatalf("重复运行配置或最佳策略不一致：%q/%q vs %q/%q", first.ConfigHash, first.BestName, second.ConfigHash, second.BestName)
	}
	if !first.BacktestGrossReturn.Equal(second.BacktestGrossReturn) || !first.CombinedOOSAverage.Equal(second.CombinedOOSAverage) {
		t.Fatalf("重复运行合并指标不一致：%s/%s vs %s/%s",
			first.BacktestGrossReturn, first.CombinedOOSAverage, second.BacktestGrossReturn, second.CombinedOOSAverage)
	}
	if len(first.Scores) != len(second.Scores) {
		t.Fatal("重复运行策略数量不一致")
	}
	for i := range first.Scores {
		a, b := first.Scores[i], second.Scores[i]
		if a.Name != b.Name || len(a.Result.Folds) != len(b.Result.Folds) ||
			len(a.OutOfSample) != len(b.OutOfSample) || a.HasHoldoutValue != b.HasHoldoutValue {
			t.Fatalf("重复运行策略 %d 结构不一致：%s/%s", i, a.Name, b.Name)
		}
		if !a.AverageOOS.Equal(b.AverageOOS) {
			t.Fatalf("重复运行策略 %s 平均不一致：%s vs %s", a.Name, a.AverageOOS, b.AverageOOS)
		}
		for j := range a.OutOfSample {
			if !a.OutOfSample[j].Equal(b.OutOfSample[j]) {
				t.Fatalf("重复运行策略 %s 样本外 %d 不一致：%s vs %s", a.Name, j, a.OutOfSample[j], b.OutOfSample[j])
			}
		}
		if a.HasHoldoutValue && !a.HoldoutValue.Equal(b.HoldoutValue) {
			t.Fatalf("重复运行策略 %s 保留值不一致：%s vs %s", a.Name, a.HoldoutValue, b.HoldoutValue)
		}
	}

	short := syntheticSeries(t, 1)
	shortResult, err := walkforward.RunWalkForward(short)
	if err != nil {
		t.Fatal(err)
	}
	one := short.Bar(0).Close.FromFloat(1)
	for i := range shortResult.Scores {
		score := shortResult.Scores[i]
		if len(score.Result.Folds) != 0 || len(score.OutOfSample) != 0 || score.HasHoldoutValue {
			t.Fatalf("单根行情不应生成折或保留值：%+v", score)
		}
		if !score.AverageOOS.Equal(one) {
			t.Fatalf("无样本外折时平均应为 1：%s", score.AverageOOS)
		}
	}
	if !shortResult.CombinedOOSAverage.Equal(one) {
		t.Fatalf("单根行情合并样本外平均应为 1：%s", shortResult.CombinedOOSAverage)
	}
	if !shortResult.BacktestGrossReturn.Equal(one) {
		t.Fatalf("单根行情合并回测收益应为 1：%s", shortResult.BacktestGrossReturn)
	}

	if _, err := walkforward.RunWalkForward(nil); err == nil {
		t.Fatal("空行情应被拒绝")
	}
	empty, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := walkforward.RunWalkForward(empty); err == nil {
		t.Fatal("空序列应被拒绝")
	}
}
