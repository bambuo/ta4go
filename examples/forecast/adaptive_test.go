package forecast_test

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/biuware/ta4go/examples/datasources"
	"github.com/biuware/ta4go/examples/forecast"
)

// 自适应卡尔曼噪声示例按结构性质验证：两种噪声时机的产出结构一致、
// 噪声方差非负、评估计数自洽且分数有限。

func TestAdaptiveKalmanNoiseExampleProperties(t *testing.T) {
	resource := filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources",
		"YahooFinance-SP500-PT7D-19500103_20260730.json")
	snapshot, err := datasources.LoadJSONSeriesFromFile(resource)
	if err != nil || snapshot == nil {
		t.Fatalf("加载 S&P 500 周线失败：%v", err)
	}

	for _, lagNoise := range []bool{false, true} {
		mode := "当根噪声"
		if lagNoise {
			mode = "滞后噪声"
		}
		result, err := forecast.RunAdaptiveKalmanNoiseExample(snapshot, lagNoise)
		if err != nil {
			t.Fatalf("%s 模式运行失败：%v", mode, err)
		}
		completed := result.CompletedWeeks
		if completed.Len() == 0 || completed.Len() > snapshot.Len() {
			t.Errorf("%s 模式的完整周线数量 %d 不合理", mode, completed.Len())
		}
		noise, err := forecast.CreateAdaptiveNoiseInputs(completed.ATR(forecast.AdaptiveATRBarCount),
			completed.Volume(), forecast.AdaptiveVolumeBarCount)
		if err != nil {
			t.Fatalf("%s 模式构造噪声输入失败：%v", mode, err)
		}
		for i := noise.ProcessNoise.UnstableBars(); i < completed.Len(); i++ {
			if variance := noise.PriceVariance.Value(i).Float64(); variance < 0 {
				t.Fatalf("%s 模式第 %d 根的价格方差 %.17g 为负", mode, i, variance)
			}
			if relative := noise.RelativeVolume.Value(i).Float64(); relative < 0 {
				t.Fatalf("%s 模式第 %d 根的相对成交量 %.17g 为负", mode, i, relative)
			}
		}
		evaluation := result.Evaluation
		total := evaluation.SampleCount + evaluation.SkippedCount
		if total == 0 {
			t.Errorf("%s 模式的评估样本总数为零", mode)
		}
		for i, score := range evaluation.Scores {
			if score.Name == "" {
				t.Errorf("%s 模式的第 %d 个评分缺少名称", mode, i)
			}
			for name, value := range map[string]float64{
				"平均绝对误差": score.MeanAbsoluteError.Float64(),
				"均方根误差":  score.RootMeanSquaredError.Float64(),
				"相对平均误差": score.RelativeMAEToLastClose,
			} {
				if math.IsNaN(value) || math.IsInf(value, 0) {
					t.Fatalf("%s 模式第 %d 个评分的%s %.17g 应有限", mode, i, name, value)
				}
			}
		}
	}
}
