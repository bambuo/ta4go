package research_test

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/research"
	"github.com/biuware/ta4go/num"
)

func TestCandleMorphologyExample(t *testing.T) {
	series, err := research.BuildResearchSeries()
	if err != nil {
		t.Fatal(err)
	}
	if series.Len() < 3 {
		t.Fatalf("研究序列过短：%d", series.Len())
	}
	rule := research.CustomMorphologyRule(series)
	matches := 0
	for i := range series.Len() {
		bar := series.Bar(i)
		open, high, low, closePrice := bar.Open.Float64(), bar.High.Float64(), bar.Low.Float64(), bar.Close.Float64()
		body := math.Abs(closePrice - open)
		span := high - low
		upperShadow := high - math.Max(open, closePrice)
		lowerShadow := math.Min(open, closePrice) - low
		want := span > 0 && body > span*0.5 && upperShadow < span*0.1 && lowerShadow < span*0.1
		got := rule(i)
		if got != want {
			t.Errorf("第 %d 根形态结果为 %t，按实体/影线比例应为 %t", i, got, want)
		}
		if got != rule(i) {
			t.Errorf("第 %d 根形态结果不可重复", i)
		}
		if got {
			matches++
		}
	}
	if matches == 0 {
		t.Error("合成行情中应至少有一根满足实体与上下影线约束")
	}
	if !rule(series.Len() - 1) {
		t.Error("文档所述形态在最后一根 K 线应成立")
	}
	again, err := research.BuildResearchSeries()
	if err != nil {
		t.Fatal(err)
	}
	ruleAgain := research.CustomMorphologyRule(again)
	for i := range series.Len() {
		if rule(i) != ruleAgain(i) {
			t.Errorf("重建序列后第 %d 根形态结果不一致", i)
		}
	}
}

func TestNamedPatternContextExample(t *testing.T) {
	series, err := research.BuildResearchSeries()
	if err != nil {
		t.Fatal(err)
	}
	pattern := research.PatternRule(series)
	downtrend := research.PriorDowntrendRule(series)
	last := series.Len() - 1
	if !pattern(last) || !downtrend(last) {
		t.Error("命名形态或前置下降趋势未在最后一根成立")
	}
	if combined := pattern(last) && downtrend(last); !combined {
		t.Error("组合反转规则未成立")
	}
	reliable := research.FirstReliableIndex(series)
	if reliable <= 0 || reliable >= series.Len() {
		t.Fatalf("首个可靠索引应位于预热之后且不越界，实际为 %d（长度 %d）", reliable, series.Len())
	}
	if got := research.FirstReliableIndex(series); got != reliable {
		t.Errorf("首个可靠索引重复计算结果不同：%d 对 %d", got, reliable)
	}
	wantReliable := max(
		ta.NewPiercingLineIndicator(series).UnstableBars(),
		series.Close().SMA(20).Previous(2).UnstableBars(),
	)
	if reliable != wantReliable {
		t.Errorf("首个可靠索引为 %d，应等于分量预热期的最大值 %d", reliable, wantReliable)
	}
	if !pattern(last) || !downtrend(last) {
		t.Error("可靠索引之后最后一条应仍满足组合上下文")
	}
	again, err := research.BuildResearchSeries()
	if err != nil {
		t.Fatal(err)
	}
	patternAgain := research.PatternRule(again)
	downtrendAgain := research.PriorDowntrendRule(again)
	for i := range series.Len() {
		if pattern(i) != patternAgain(i) || downtrend(i) != downtrendAgain(i) {
			t.Errorf("重建序列后第 %d 根上下文结果不一致", i)
		}
	}
}

func momentumSeries(size int) *ta.Series {
	bars := make([]ta.Bar, size)
	for i := range bars {
		price := 100 + float64(i)*0.12 + math.Sin(float64(i)/3.0)*8 + math.Cos(float64(i)/7.0)*3
		value := num.Double(price)
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(60*(i+1)), 0).UTC(), Open: value, High: value, Low: value, Close: value, Volume: num.Double(1)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		panic(err)
	}
	return series
}

func checkF1(t *testing.T, label string, score num.Num) {
	t.Helper()
	if score.IsNaN() || math.IsNaN(score.Float64()) || math.IsInf(score.Float64(), 0) ||
		score.Float64() < 0 || score.Float64() > 1 {
		t.Errorf("%s 分数无效：%s", label, score)
	}
}

func checkMetricRange(t *testing.T, label string, metrics ta.MetricValues) {
	t.Helper()
	for _, name := range []string{"Precision", "Recall"} {
		value, ok := metrics[name]
		if !ok {
			t.Errorf("%s 缺少 %s", label, name)
			continue
		}
		if value.IsNaN() || math.IsNaN(value.Float64()) || math.IsInf(value.Float64(), 0) ||
			value.Float64() < 0 || value.Float64() > 1 {
			t.Errorf("%s 的 %s 无效：%s", label, name, value)
		}
	}
}

func TestRelationshipObjectiveSearchExample(t *testing.T) {
	series := momentumSeries(200)
	plan := ta.SearchPlan{}
	const (
		maxEvaluations = 32
		validationBars = 40
		topK           = 3
	)
	report, err := research.RunRelationshipResearch(series, plan, maxEvaluations, validationBars)
	if err != nil {
		t.Fatal(err)
	}
	if report.Plan != plan {
		t.Errorf("报告搜索计划与输入不一致：%+v", report.Plan)
	}
	if strings.TrimSpace(report.ObjectiveID) == "" || report.DatasetID == "" {
		t.Errorf("报告缺少目标或数据集标识：%q/%q", report.ObjectiveID, report.DatasetID)
	}
	if report.Counts.Proposed != report.Counts.Attempted+report.Counts.Rejected+report.Counts.Duplicate {
		t.Errorf("候选计数不守恒：%+v", report.Counts)
	}
	if report.Counts.Successful+report.Counts.Failed != report.Counts.Attempted {
		t.Errorf("评估计数不守恒：%+v", report.Counts)
	}
	if len(report.Failures) != report.Counts.Failed {
		t.Errorf("失败记录数为 %d，计数为 %d", len(report.Failures), report.Counts.Failed)
	}
	if report.Counts.Attempted+report.Counts.HoldoutAttempted > maxEvaluations {
		t.Errorf("评估次数超过预算：%+v", report.Counts)
	}
	if report.Counts.BudgetRemaining != maxEvaluations-report.Counts.Attempted-report.Counts.HoldoutAttempted {
		t.Errorf("剩余预算与计数不一致：%+v", report.Counts)
	}
	expectedGridSize := 29 // lookback 2..30 步长 1
	if report.Counts.Failed != 0 || len(report.Failures) != 0 {
		t.Errorf("存在失败评估：%v", report.Failures)
	}
	if report.Counts.Attempted != expectedGridSize || report.Counts.Successful != expectedGridSize {
		t.Errorf("网格搜索应评估全部 %d 个参数组合，实际计数为 %+v", expectedGridSize, report.Counts)
	}
	if report.Termination == "" || report.Termination == "CANCELED" || report.Termination == "NO_VALID_CANDIDATES" {
		t.Errorf("搜索终止原因无效：%q", report.Termination)
	}
	if len(report.Warnings) != 0 {
		t.Errorf("有效候选充足时不应有警告：%v", report.Warnings)
	}
	if report.Training.Start != 0 || report.Training.End != series.Len()-1-validationBars {
		t.Errorf("训练窗口为 %d..%d，应为 0..%d", report.Training.Start, report.Training.End, series.Len()-1-validationBars)
	}
	if report.Training.Holdout || report.Training.Series.Len() != report.Training.End-report.Training.Start+1 {
		t.Errorf("训练窗口元数据不一致：%+v", report.Training)
	}
	if report.Holdout == nil {
		t.Fatal("保留窗口缺失")
	}
	if !report.Holdout.Holdout || report.Holdout.Start != report.Training.End+1 || report.Holdout.End != series.Len()-1 {
		t.Errorf("保留窗口为 %+v，应紧接训练窗口并覆盖序列末尾", *report.Holdout)
	}
	if report.Holdout.End-report.Holdout.Start+1 != validationBars {
		t.Errorf("保留窗口长度为 %d，应为 %d", report.Holdout.End-report.Holdout.Start+1, validationBars)
	}
	if len(report.TrainingLeaderboard) != min(topK, report.Counts.Successful) {
		t.Fatalf("训练排行榜大小为 %d，应为 %d", len(report.TrainingLeaderboard), min(topK, report.Counts.Successful))
	}
	if len(report.HoldoutLeaderboard) != len(report.TrainingLeaderboard) {
		t.Errorf("保留排行榜大小为 %d，应与训练排行榜 %d 一致", len(report.HoldoutLeaderboard), len(report.TrainingLeaderboard))
	}
	if report.Counts.HoldoutAttempted != len(report.HoldoutLeaderboard) {
		t.Errorf("保留评估计数为 %d，排行榜为 %d", report.Counts.HoldoutAttempted, len(report.HoldoutLeaderboard))
	}
	seenIDs := map[string]bool{}
	for i, candidate := range report.TrainingLeaderboard {
		if candidate.TrainingRank != i+1 {
			t.Errorf("训练候选 %s 排名为 %d，应为 %d", candidate.ID, candidate.TrainingRank, i+1)
		}
		if candidate.ID != candidate.Parameters.StableID() {
			t.Errorf("候选标识 %q 与参数稳定标识 %q 不一致", candidate.ID, candidate.Parameters.StableID())
		}
		if seenIDs[candidate.ID] {
			t.Errorf("候选标识重复：%s", candidate.ID)
		}
		seenIDs[candidate.ID] = true
		lookback := candidate.Parameters.Int("lookback")
		if lookback < 2 || lookback > 30 || candidate.Parameters.RepairCount() != 0 {
			t.Errorf("候选参数越界或发生修复：%s (%d)", candidate.ID, lookback)
		}
		checkF1(t, "训练候选 "+candidate.ID, candidate.TrainingScore)
		checkMetricRange(t, "训练候选 "+candidate.ID, candidate.TrainingMetrics)
		if i > 0 {
			previous := report.TrainingLeaderboard[i-1].TrainingScore.Float64()
			if candidate.TrainingScore.Float64() > previous {
				t.Errorf("训练排行榜未按非增顺序排列：%v 后为 %v", previous, candidate.TrainingScore.Float64())
			}
		}
		if !math.IsNaN(candidate.HoldoutScore.Float64()) {
			checkF1(t, "候选 "+candidate.ID+" 保留集", candidate.HoldoutScore)
			checkMetricRange(t, "候选 "+candidate.ID+" 保留集", candidate.HoldoutMetrics)
			delta := math.Abs(candidate.ScoreDelta.Float64() - (candidate.HoldoutScore.Float64() - candidate.TrainingScore.Float64()))
			if delta > 1e-12 {
				t.Errorf("候选 %s 的分数差 %s 与差分之差 %v 不一致", candidate.ID, candidate.ScoreDelta, delta)
			}
		}
	}
	trainingRanks := map[string]int{}
	for _, candidate := range report.TrainingLeaderboard {
		trainingRanks[candidate.ID] = candidate.TrainingRank
	}
	for i, candidate := range report.HoldoutLeaderboard {
		if candidate.HoldoutRank != i+1 {
			t.Errorf("保留候选 %s 排名为 %d，应为 %d", candidate.ID, candidate.HoldoutRank, i+1)
		}
		if rank, ok := trainingRanks[candidate.ID]; !ok || candidate.TrainingRank != rank {
			t.Errorf("保留候选 %s 不在训练排行榜或训练排名不一致", candidate.ID)
		}
		checkF1(t, "保留候选 "+candidate.ID, candidate.HoldoutScore)
		if i > 0 {
			previous := report.HoldoutLeaderboard[i-1].HoldoutScore.Float64()
			if candidate.HoldoutScore.Float64() > previous {
				t.Errorf("保留排行榜未按非增顺序排列：%v 后为 %v", previous, candidate.HoldoutScore.Float64())
			}
		}
	}
	repeat, err := research.RunRelationshipResearch(series, plan, maxEvaluations, validationBars)
	if err != nil {
		t.Fatal(err)
	}
	if repeat.Counts != report.Counts || repeat.Termination != report.Termination ||
		repeat.ObjectiveID != report.ObjectiveID {
		t.Errorf("重复运行报告元数据不一致：%+v 对 %+v", repeat.Counts, report.Counts)
	}
	assertLeaderboardEqual(t, "训练", report.TrainingLeaderboard, repeat.TrainingLeaderboard)
	assertLeaderboardEqual(t, "保留", report.HoldoutLeaderboard, repeat.HoldoutLeaderboard)

	narrative := research.FormatResearchNarrative(report, 2)
	for _, token := range []string{
		"Momentum/rally synchronization parameter research",
		"Candidate space:",
		"Training top candidates:",
		"Validation top candidates:",
		"Takeaway:",
		"F1=",
		"Precision=",
		"Recall=",
		report.Termination,
	} {
		if !strings.Contains(narrative, token) {
			t.Errorf("研究报告缺少 %q", token)
		}
	}
	if narrative != research.FormatResearchNarrative(report, 2) {
		t.Error("研究报告文本应可重复生成")
	}
	allRows := strings.Count(narrative, "  #")
	if allRows > 2*2 || allRows == 0 {
		t.Errorf("限制两行时报告候选行数为 %d", allRows)
	}
	oneRow := research.FormatResearchNarrative(report, 1)
	if strings.Count(oneRow, "  #") > 2 || strings.Count(oneRow, "  #") > allRows {
		t.Errorf("限制一行时不应多于限制两行：%d 对 %d", strings.Count(oneRow, "  #"), allRows)
	}
	empty := research.FormatResearchNarrative(ta.ResearchReport{}, 2)
	if strings.Count(empty, "(none)") != 2 || !strings.Contains(empty, "Takeaway:") {
		t.Errorf("空报告叙述应标记两个空缺排行榜：%q", empty)
	}
}

func assertLeaderboardEqual(t *testing.T, label string, left, right []ta.ResearchCandidate) {
	t.Helper()
	if len(left) != len(right) {
		t.Errorf("%s排行榜长度不一致：%d 对 %d", label, len(left), len(right))
		return
	}
	for i := range left {
		if left[i].ID != right[i].ID ||
			!left[i].TrainingScore.Equal(right[i].TrainingScore) ||
			!left[i].HoldoutScore.Equal(right[i].HoldoutScore) ||
			!left[i].ScoreDelta.Equal(right[i].ScoreDelta) {
			t.Errorf("%s排行榜第 %d 项不一致：%+v 对 %+v", label, i, left[i], right[i])
		}
	}
}

func TestRelationshipObjectiveSearchEdges(t *testing.T) {
	series := momentumSeries(200)
	window := ta.ResearchWindow{Series: series, Start: 0, End: 199}
	// 动量交叉事件只能在预热期之后出现，且与收盘价差分定义一致。
	events := research.MomentumCrossUpEvents(series, 5)
	eventCount := 0
	for i := range series.Len() {
		got := events.Value(i)
		want := false
		if i-5-1 >= 0 {
			momentum := series.Bar(i).Close.Float64() - series.Bar(i-5).Close.Float64()
			previous := series.Bar(i-1).Close.Float64() - series.Bar(i-6).Close.Float64()
			want = momentum > 0 && previous <= 0
		}
		if got != want {
			t.Errorf("第 %d 根动量交叉事件为 %t，应为 %t", i, got, want)
		}
		if i <= 5 && got {
			t.Errorf("预热期第 %d 根不应产生动量交叉事件", i)
		}
		if got {
			eventCount++
		}
	}
	if eventCount == 0 {
		t.Error("合成行情应至少产生一次动量零轴交叉")
	}

	// 一侧事件流只发布有限指标。
	reference := research.RallyAheadEvents(series)
	rallyIndex := -1
	for i := range series.Len() - 1 - research.ForecastBars {
		if reference.Value(i) {
			rallyIndex = i
			break
		}
	}
	if rallyIndex < 0 {
		t.Fatal("测试行情缺少可评估上涨")
	}
	silent := series.MapValues(0, func(int, ta.Bar) bool { return false })
	evaluation, err := research.ScoreSynchronization(silent, window)
	if err != nil {
		t.Fatalf("静默预测流应产出零 F1：%v", err)
	}
	if evaluation.Score.Float64() != 0 {
		t.Errorf("静默预测流 F1 为 %s", evaluation.Score)
	}
	if _, ok := evaluation.Metrics["Precision"]; ok {
		t.Error("未定义精确度不应发布")
	}
	if _, ok := evaluation.Metrics["Recall"]; !ok {
		t.Error("有限召回率应发布")
	}
	// 终端预测不应影响同步 F1。
	clean := series.MapValues(0, func(i int, _ ta.Bar) bool { return i == rallyIndex })
	contaminated := series.MapValues(0, func(i int, _ ta.Bar) bool { return i == rallyIndex || i > series.Len()-1-research.ForecastBars })
	cleanScore, err := research.ScoreSynchronization(clean, window)
	if err != nil {
		t.Fatal(err)
	}
	contaminatedScore, err := research.ScoreSynchronization(contaminated, window)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(cleanScore.Score.Float64()-contaminatedScore.Score.Float64()) > 1e-12 {
		t.Errorf("终端预测污染了 F1：%s 对 %s", cleanScore.Score, contaminatedScore.Score)
	}
	// 过短窗口失败。
	short := momentumSeries(4)
	if _, err := research.ScoreSynchronization(research.MomentumCrossUpEvents(short, 1), ta.ResearchWindow{Series: short, Start: 0, End: 2}); err == nil {
		t.Error("过短窗口应失败")
	}
	if _, err := research.RunRelationshipResearch(nil, ta.SearchPlan{}, 32, 40); err == nil {
		t.Error("空序列应报错")
	}
	// 随机引擎可重复。
	for _, plan := range []ta.SearchPlan{
		{Genetic: new(ta.DefaultGeneticSettings()), Seed: 42},
		{Swarm: new(ta.DefaultSwarmSettings()), Seed: 42},
	} {
		first, err := research.RunRelationshipResearch(series, plan, 29, 40)
		if err != nil {
			t.Fatal(err)
		}
		second, err := research.RunRelationshipResearch(series, plan, 29, 40)
		if err != nil {
			t.Fatal(err)
		}
		if len(first.TrainingLeaderboard) == 0 || len(second.TrainingLeaderboard) == 0 {
			t.Error("随机搜索应产出候选")
			continue
		}
		if first.Counts != second.Counts || first.Termination != second.Termination {
			t.Errorf("随机搜索计数或终止原因不可重复：%+v/%s 对 %+v/%s",
				first.Counts, first.Termination, second.Counts, second.Termination)
		}
		for i := range first.TrainingLeaderboard {
			left, right := first.TrainingLeaderboard[i], second.TrainingLeaderboard[i]
			if left.ID != right.ID || !left.TrainingScore.Equal(right.TrainingScore) ||
				!left.HoldoutScore.Equal(right.HoldoutScore) {
				t.Errorf("随机搜索不可重复：%s@%s 对 %s@%s", left.ID, left.TrainingScore, right.ID, right.TrainingScore)
			}
		}
	}
}
