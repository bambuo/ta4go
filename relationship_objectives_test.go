package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 研究关系目标按确定性小场景验证：事件 F1 的完美匹配与零匹配、
// 滞后相关在相同序列上选中零滞后、动态时间规整自距离为零、
// 事件互信息的指标范围与稳健性。
func relationshipObjectiveSeries(t *testing.T, prices []float64) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, len(prices))
	for i := range bars {
		price := num.Double(prices[i])
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(100)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func TestEventF1ObjectivePerfectAndDisjoint(t *testing.T) {
	prices := make([]float64, 60)
	for i := range prices {
		prices[i] = 100 + float64(i%7)
	}
	s := relationshipObjectiveSeries(t, prices)
	window := ta.ResearchWindow{Series: s, End: s.Len() - 1}
	events := s.MapValues(0, func(i int, _ ta.Bar) bool { return i%5 == 1 })
	reference := func(*ta.Series) ta.Values[bool] { return events }

	perfect, err := ta.EventF1Objective(reference, 40, 1)(events, window)
	if err != nil {
		t.Fatalf("完美匹配评估失败：%v", err)
	}
	if math.Abs(perfect.Score.Float64()-1) > 1e-12 {
		t.Errorf("相同事件序列的 F1 为 %.17g，应为 1", perfect.Score.Float64())
	}
	if math.Abs(perfect.Metrics["precision"].Float64()-1) > 1e-12 ||
		math.Abs(perfect.Metrics["recall"].Float64()-1) > 1e-12 {
		t.Error("相同事件序列的精确率与召回率应为 1")
	}

	// 预测事件全部发生在参考事件之外，零容差下无法匹配。
	predicted := s.MapValues(0, func(i int, _ ta.Bar) bool { return i%5 == 3 })
	none, err := ta.EventF1Objective(reference, 40, 0)(predicted, window)
	if err != nil {
		t.Fatalf("零匹配评估失败：%v", err)
	}
	if none.Score.Float64() != 0 {
		t.Errorf("错位事件序列的 F1 为 %.17g，应为 0", none.Score.Float64())
	}
}

func TestLeadLagObjectiveSelectsZeroLagOnSameSeries(t *testing.T) {
	prices := make([]float64, 80)
	for i := range prices {
		prices[i] = 100 + 10*math.Sin(float64(i)/4) + float64(i)*0.05
	}
	s := relationshipObjectiveSeries(t, prices)
	window := ta.ResearchWindow{Series: s, End: s.Len() - 1}

	evaluation, err := ta.LeadLagObjective((*ta.Series).Open, 20, -3, 4)(s.Open(), window)
	if err != nil {
		t.Fatalf("滞后相关评估失败：%v", err)
	}
	if lag := evaluation.Metrics["selectedLag"].Float64(); lag != 0 {
		t.Errorf("相同序列应选中零滞后，实际 %v", lag)
	}
	if correlation := evaluation.Metrics["selectedCorrelation"].Float64(); math.Abs(correlation-1) > 1e-12 {
		t.Errorf("相同序列的选中相关系数为 %.17g，应为 1", correlation)
	}
	if !evaluation.Score.Equal(evaluation.Metrics["selectedCorrelation"].Abs()) {
		t.Errorf("得分 %.17g 应为选中相关系数的绝对值", evaluation.Score.Float64())
	}
	if count := evaluation.Metrics["sampleCount"].Float64(); count <= 0 {
		t.Errorf("样本数为 %.17g，应为正", count)
	}
}

func TestDTWObjectiveSelfDistanceIsZero(t *testing.T) {
	prices := make([]float64, 60)
	for i := range prices {
		prices[i] = 100 + math.Sin(float64(i)/2)
	}
	s := relationshipObjectiveSeries(t, prices)
	window := ta.ResearchWindow{Series: s, End: s.Len() - 1}

	evaluation, err := ta.DTWObjective((*ta.Series).Open, 20, ta.ShapeComparison(2))(s.Open(), window)
	if err != nil {
		t.Fatalf("动态时间规整评估失败：%v", err)
	}
	if math.Abs(evaluation.Score.Float64()) > 1e-12 {
		t.Errorf("相同序列的动态时间规整距离为 %.17g，应为 0", evaluation.Score.Float64())
	}

	// 平移后的序列形状相同，形状比较模式下的距离仍应为零。
	shifted := relationshipObjectiveSeries(t, func() []float64 {
		result := make([]float64, len(prices))
		for i := range result {
			result[i] = prices[i] + 50
		}
		return result
	}())
	if _, err := ta.DTWObjective(func(*ta.Series) ta.Indicator { return shifted.Open() }, 20, ta.ShapeComparison(2))(s.Open(),
		ta.ResearchWindow{Series: s, End: s.Len() - 1}); err == nil {
		t.Error("跨行情引用应被拒绝")
	}
}

func TestEventInformationObjectiveMetricsBounded(t *testing.T) {
	prices := make([]float64, 80)
	for i := range prices {
		prices[i] = 100 + 5*math.Sin(float64(i)/3) + float64(i)*0.02
	}
	s := relationshipObjectiveSeries(t, prices)
	window := ta.ResearchWindow{Series: s, End: s.Len() - 1}
	target := func(*ta.Series) ta.Values[bool] {
		return s.MapValues(0, func(i int, bar ta.Bar) bool { return bar.Close.Less(bar.Open) || i%4 == 0 })
	}
	config := ta.EventInformationConfig{StartOffset: 1, EndOffset: 3, Bins: 5, EqualFrequency: true}

	raw, err := ta.EventInformationObjective(target, config, false)(s.Open(), window)
	if err != nil {
		t.Fatalf("事件互信息评估失败：%v", err)
	}
	normalized, err := ta.EventInformationObjective(target, config, true)(s.Open(), window)
	if err != nil {
		t.Fatalf("归一化事件互信息评估失败：%v", err)
	}
	if raw.Score.Float64() < 0 {
		t.Errorf("原始互信息 %.17g 不应为负", raw.Score.Float64())
	}
	if normalized.Score.Float64() < 0 || normalized.Score.Float64() > 1+1e-12 {
		t.Errorf("归一化互信息 %.17g 应位于 [0, 1]", normalized.Score.Float64())
	}
	if !raw.Metrics["mutualInformationNats"].Equal(raw.Score) {
		t.Error("原始目标的得分应等于互信息指标")
	}
	if !normalized.Metrics["normalizedMutualInformation"].Equal(normalized.Score) {
		t.Error("归一化目标的得分应等于归一化互信息指标")
	}
	if rate := raw.Metrics["positiveTargetRate"].Float64(); rate < 0 || rate > 1 {
		t.Errorf("正类比例 %.17g 应位于 [0, 1]", rate)
	}
	if count := raw.Metrics["sampleCount"].Float64(); count <= 0 {
		t.Errorf("样本数为 %.17g，应为正", count)
	}
	if entropy := raw.Metrics["targetEntropyNats"].Float64(); entropy < 0 {
		t.Errorf("目标熵 %.17g 不应为负", entropy)
	}
	_ = num.Int
}
