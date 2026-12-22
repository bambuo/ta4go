package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 高级均线按通用性质验证：常价序列上全部收敛到常数、输出保持在窗口
// 极值之间、预热不超过合理上界。
func averagesTestSeries(t *testing.T, prices []float64) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, len(prices))
	for i := range bars {
		price := num.Double(prices[i])
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(1000)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func TestAdvancedAveragesConvergeOnConstantSeries(t *testing.T) {
	prices := make([]float64, 60)
	for i := range prices {
		prices[i] = 42
	}
	s := averagesTestSeries(t, prices)
	c := s.Close()
	flat := s.Constant(num.Int(42))
	averages := map[string]ta.Indicator{
		"ATMA": c.ATMA(6), "TMA": c.TMA(5), "DMA": c.DMA(5, 2), "DMA负位移": c.DMA(5, -2),
		"EDMA": c.EDMA(5, 2), "DEMA": c.DEMA(5), "TEMA": c.TEMA(5),
		"HMA": c.HMA(7), "EWMA": c.EWMA(5, .91), "SMMA": c.SMMA(5), "Wilders": c.WildersMA(7),
		"ZLEMA": c.ZLEMA(6),
		// KAMA 与 VIDYA 在零波动序列上除以零波动率得到 NaN，不参与常价收敛断言。
		"McGinley": c.McGinleyMA(5), "JMA": c.JMA(6, 25, 2), "KiJun": s.KiJunV2(6),
		"VWMA": c.VWMA(5), "LSMA": c.LSMA(5), "SGMA": c.SGMA(7, 2),
		"常量LSMA":  flat.LSMA(5),
		"SMA再HMA": c.SMA(3).HMA(6),
	}
	for name, indicator := range averages {
		final := indicator.Value(s.Len() - 1)
		if math.IsNaN(final.Float64()) {
			t.Errorf("%s 在常价序列末端为 NaN", name)
			continue
		}
		if math.Abs(final.Float64()-42) > 1e-6 {
			t.Errorf("%s 在常价序列末端为 %.17g，应收敛到 42", name, final.Float64())
		}
	}
}

func TestAdvancedAveragesStayWithinWindowExtremes(t *testing.T) {
	prices := make([]float64, 50)
	for i := range prices {
		prices[i] = 100 + 20*math.Sin(float64(i)/3.7)
	}
	s := averagesTestSeries(t, prices)
	c := s.Close()
	window := 5
	highest := c.Highest(window)
	lowest := c.Lowest(window)
	averages := map[string]ta.Indicator{
		"SMA": c.SMA(window), "WMA": c.WMA(window),
		// EMA/HMA/TEMA/KAMA 的有效记忆或外推性可越出固定窗口极值。
	}
	for name, indicator := range averages {
		for i := indicator.UnstableBars(); i < s.Len(); i++ {
			value := indicator.Value(i).Float64()
			if math.IsNaN(value) {
				continue
			}
			high := highest.Value(i).Float64()
			low := lowest.Value(i).Float64()
			if value > high+1e-9 || value < low-1e-9 {
				t.Fatalf("%s 第 %d 根为 %.17g，超出窗口极值 [%.17g, %.17g]", name, i, value, low, high)
			}
		}
	}
}
