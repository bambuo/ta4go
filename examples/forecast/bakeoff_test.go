package forecast_test

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/biuware/ta4go/examples/forecast"
)

// 前推校准对比示例按结构性质验证：两个数据集、十一种方案、五种指标、
// 方案计数自洽且指标有限。
func TestWalkForwardCalibrationBakeoffProperties(t *testing.T) {
	resourceRoot := filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources")
	outputDir := t.TempDir()
	results, err := forecast.RunWalkForwardCalibrationBakeoff(2, outputDir, resourceRoot, nil)
	if err != nil {
		t.Fatalf("运行前推校准对比失败：%v", err)
	}
	if len(results) != 2 {
		t.Fatalf("数据集数量为 %d，应为 2", len(results))
	}
	for index, result := range results {
		if result.Dataset == "" || result.Resource == "" {
			t.Errorf("第 %d 个数据集缺少名称或资源路径", index)
		}
		if result.Horizon < 1 || result.Lookback < 1 || result.Iterations < 1 {
			t.Errorf("%s 的预测期、回看或迭代数不合理：%+v", result.Dataset, result)
		}
		if result.UsableOrigins < 1 {
			t.Errorf("%s 的可用起点数 %d 不合理", result.Dataset, result.UsableOrigins)
		}
		if len(result.Arms) != 11 {
			t.Fatalf("%s 的方案数为 %d，应为 11", result.Dataset, len(result.Arms))
		}
		for armIndex, arm := range result.Arms {
			if arm.Name == "" {
				t.Errorf("%s 的第 %d 个方案缺少名称", result.Dataset, armIndex)
			}
			if arm.StableCount+arm.UnstableCount != result.UsableOrigins {
				t.Errorf("%s 方案 %s 的稳定 %d 与不稳定 %d 之和应为 %d",
					result.Dataset, arm.Name, arm.StableCount, arm.UnstableCount, result.UsableOrigins)
			}
			if len(arm.Metrics) != 5 {
				t.Errorf("%s 方案 %s 的指标数为 %d，应为 5", result.Dataset, arm.Name, len(arm.Metrics))
			}
			for metricIndex, metric := range arm.Metrics {
				if metric == nil {
					continue
				}
				if math.IsNaN(*metric) || math.IsInf(*metric, 0) {
					t.Errorf("%s 方案 %s 的第 %d 个指标 %.17g 应有限", result.Dataset, arm.Name, metricIndex, *metric)
				}
			}
		}
	}
}
