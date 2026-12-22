package ta_test

import (
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 价格集群指标按预热语义、参数校验与确定性走势的性质验证：
// 集群索引始终落在已观察区间内且不回退，常价序列上收敛到该价格。
func priceClusterTestSeries(t *testing.T, prices []float64) *ta.Series {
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

func TestPriceClusterWarmups(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	closePrice, volume := s.Close(), s.Volume()
	one := parse(t, "1")
	clusters := []struct {
		indicator *ta.PriceClusterIndicator
		warmup    int
	}{
		{s.PriceClusterSupport(20, parse(t, ".75")), 38},
		{s.PriceClusterResistance(20, parse(t, ".75")), 38},
		{closePrice.PriceClusterWithWeights(s.Constant(one), 10, parse(t, ".5"), true), 9},
		{closePrice.PriceClusterWithWeights(volume, 12, parse(t, "1"), false), 11},
		{ta.PriceClusterKDE(closePrice, volume, 8, parse(t, "1.5"), parse(t, "2.5"), true), 14},
		{ta.PriceClusterKDE(closePrice, volume, 8, parse(t, "1.5"), parse(t, "2.5"), false), 14},
	}
	for i, tc := range clusters {
		if tc.indicator.UnstableBars() != tc.warmup {
			t.Errorf("第 %d 个集群预热为 %d，应为 %d", i, tc.indicator.UnstableBars(), tc.warmup)
		}
		if tc.indicator.Indicator().UnstableBars() != tc.warmup {
			t.Errorf("第 %d 个集群的包装预热不一致", i)
		}
	}
	empty, _ := ta.NewSeries(nil)
	if cluster := empty.PriceClusterSupport(5, num.Int(1)); cluster.UnstableBars() != 8 || cluster.Indicator().UnstableBars() != 8 {
		t.Fatal("空行情价格集群预热应为 8")
	}
}

func TestPriceClusterConstantSeriesConverges(t *testing.T) {
	prices := make([]float64, 30)
	for i := range prices {
		prices[i] = 100
	}
	s := priceClusterTestSeries(t, prices)
	cluster := s.PriceClusterSupport(4, parse(t, ".5"))
	for i := cluster.UnstableBars(); i < s.Len(); i++ {
		if got := cluster.Value(i).Float64(); got < 99.999 || got > 100.001 {
			t.Fatalf("常价序列第 %d 根集群中心为 %.17g，应接近 100", i, got)
		}
		if index := cluster.ClusterIndex(i); index < 0 || index > i {
			t.Fatalf("常价序列第 %d 根集群索引 %d 越界", i, index)
		}
	}
}

func TestPriceClusterIndexesStayInRange(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	closePrice, volume := s.Close(), s.Volume()
	clusters := []*ta.PriceClusterIndicator{
		s.PriceClusterSupport(8, parse(t, ".5")),
		s.PriceClusterResistance(8, parse(t, ".5")),
		ta.PriceClusterKDE(closePrice, volume, 5, parse(t, "1"), parse(t, "1"), true),
	}
	for j, cluster := range clusters {
		for i := cluster.UnstableBars(); i < s.Len(); i++ {
			index := cluster.ClusterIndex(i)
			if cluster.Value(i).IsNaN() {
				continue
			}
			if index < 0 || index > i {
				t.Fatalf("集群 %d 第 %d 根索引 %d 越界", j, i, index)
			}
		}
	}
}

func TestPriceClusterValidation(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	other, _ := reference(t, "varied", 128)
	for name, run := range map[string]func(){
		"负容差":    func() { s.PriceClusterSupport(5, num.Int(-1)) },
		"NaN容差":  func() { s.PriceClusterResistance(5, num.NaN()) },
		"跨行情权重":  func() { s.Close().PriceClusterWithWeights(other.Volume(), 5, num.Int(1), true) },
		"KDE跨行情": func() { ta.PriceClusterKDE(s.Close(), other.Volume(), 5, num.Int(1), num.Int(1), true) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效价格集群")
				}
			}()
			run()
		})
	}
}
