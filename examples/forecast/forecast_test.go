package forecast_test

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/datasources"
	"github.com/biuware/ta4go/examples/forecast"
)

// 预测示例按结构性质验证：末端索引、各状态稳定、分位数单调、
// 粗波动赫斯特有界与滚动保形覆盖合理。

func TestStateComparisonExampleProperties(t *testing.T) {
	resource := filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources",
		"Coinbase-BTC-USD-PT1D-20230616_20231020.json")
	series, err := datasources.LoadJSONSeriesFromFile(resource)
	if err != nil || series == nil {
		t.Fatalf("加载 BTC JSON 失败：%v", err)
	}
	if series.Bar(0).Close.IsDouble() {
		t.Fatal("JSON 数据源应默认加载为 DecimalNum 十进制类型")
	}
	comparison, err := forecast.RunStateComparisonExample(series)
	if err != nil {
		t.Fatalf("运行状态比较示例失败：%v", err)
	}

	if comparison.Index != series.Len()-1 {
		t.Errorf("末端索引为 %d，期望 %d", comparison.Index, series.Len()-1)
	}
	if !comparison.EWMA.Stable {
		t.Error("末端 EWMA 状态应稳定")
	}
	rough := comparison.Rough
	if !rough.IsStable() {
		t.Fatal("末端粗波动状态应稳定")
	}
	if hurst := rough.RoughnessHurst.Float64(); hurst <= 0 || hurst >= 0.5 {
		t.Errorf("赫斯特指数 %.17g 应位于 (0, 0.5)", hurst)
	}
	if volatility := rough.Moments.Volatility().Float64(); volatility <= 0 {
		t.Errorf("粗波动 %.17g 应为正", volatility)
	}
	if len(rough.HorizonVarianceForecasts) == 0 {
		t.Error("方差期限结构不应为空")
	}
	previous := -1.0
	for i, value := range rough.HorizonVarianceForecasts {
		current := value.Float64()
		if math.IsNaN(current) || math.IsInf(current, 0) {
			t.Fatalf("期限结构第 %d 步 %.17g 应有限", i, current)
		}
		if current < previous {
			t.Fatalf("期限结构第 %d 步 %.17g 小于前一步 %.17g", i, current, previous)
		}
		previous = current
	}
	if !comparison.ChangePoint.IsStable() {
		t.Error("末端变点状态应稳定")
	}
	probability := comparison.ChangePoint.RecentChangeProbability.Float64()
	if probability < 0 || probability > 1 {
		t.Errorf("近期变化概率 %.17g 应位于 [0, 1]", probability)
	}
}

func TestRollingConformalForecastExampleProperties(t *testing.T) {
	resource := filepath.Join("..", "..", "..", "ta4j-examples", "src", "main", "resources",
		"Coinbase-BTC-USD-PT1D-20230616_20231020.json")
	series, err := datasources.LoadJSONSeriesFromFile(resource)
	if err != nil || series == nil {
		t.Fatalf("加载 BTC JSON 失败：%v", err)
	}
	rolling, err := forecast.RunRollingConformalForecastExample(series)
	if err != nil {
		t.Fatalf("运行滚动保形示例失败：%v", err)
	}

	if rolling.Index != series.Len()-1 {
		t.Errorf("末端索引为 %d，期望 %d", rolling.Index, series.Len()-1)
	}
	base := rolling.BaseForecast
	if !base.Stable {
		t.Fatal("末端基础预测应稳定")
	}
	calibrated := rolling.Conformal
	if !calibrated.Stable {
		t.Fatal("末端保形预测应稳定")
	}
	if !calibrated.Mean.Equal(base.Mean) {
		t.Errorf("保形校准不应改变均值：%s vs %s",
			calibrated.Mean.String(), base.Mean.String())
	}
	// 校准区间应不窄于基础区间（覆盖侧分位数外扩或持平）。
	if calibrated.Quantile(.05).Float64() > base.Quantile(.05).Float64() {
		t.Error("保形下分位数应不大于基础预测")
	}
	if calibrated.Quantile(.95).Float64() < base.Quantile(.95).Float64() {
		t.Error("保形上分位数应不小于基础预测")
	}
}

var _ ta.Forecast // 保持对根包的引用以示示例的使用范围。
