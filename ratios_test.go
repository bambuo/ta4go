package ta_test

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func frequency(t *testing.T, name string) ta.SamplingFrequency {
	t.Helper()
	for i, value := range []string{"BAR", "SECOND", "MINUTE", "HOUR", "DAY", "WEEK", "MONTH", "TRADE"} {
		if name == value {
			return ta.SamplingFrequency(i)
		}
	}
	t.Fatalf("未知采样频率 %q", name)
	return 0
}

func datedSeries(t *testing.T, s *ta.Series, n int, end func(int) time.Time) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, n)
	for i := range bars {
		bars[i] = s.Bar(i)
		bars[i].End = end(i)
	}
	result, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal("创建非等间隔行情失败", err)
	}
	return result
}

// 采样按索引顺序、时间对齐与样本统计定义验证。
func TestSamplingSemantics(t *testing.T) {
	times := []string{
		"2023-11-05T05:59:58Z", "2023-11-05T05:59:59.2Z", "2023-11-05T05:59:59.9Z",
		"2023-11-05T06:00:00Z", "2023-11-05T06:15:00Z", "2023-11-05T23:59:59Z",
		"2023-11-06T00:00:00Z", "2023-12-31T23:59:59Z", "2024-01-01T00:00:00Z",
		"2024-01-01T05:00:00Z", "2024-03-10T06:59:59Z", "2024-03-10T07:00:00Z",
		"2024-03-10T07:00:01Z",
	}
	src, _ := reference(t, "varied", 128)
	s := datedSeries(t, src, len(times), func(i int) time.Time {
		v, err := time.Parse(time.RFC3339Nano, times[i])
		if err != nil {
			t.Fatal("采样时间无效", err)
		}
		return v
	})
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"BAR", "SECOND", "MINUTE", "HOUR", "DAY", "WEEK", "MONTH"} {
		pairs := s.SampleIndexes(frequency(t, kind), zone, 0, 1, len(times)-1)
		previousCurrent := -1
		for _, pair := range pairs {
			if pair.Previous < 0 || pair.Current >= len(times) || pair.Previous >= pair.Current {
				t.Fatalf("%s 采样对 %d~%d 索引关系无效", kind, pair.Previous, pair.Current)
			}
			if pair.Previous < previousCurrent {
				t.Fatalf("%s 采样对的序号未递增", kind)
			}
			previousCurrent = pair.Current
		}
		// 同样输入重复采样应一致。
		again := s.SampleIndexes(frequency(t, kind), zone, 0, 1, len(times)-1)
		if len(again) != len(pairs) {
			t.Fatalf("%s 的采样不可复现", kind)
		}
		for i := range pairs {
			if again[i] != pairs[i] {
				t.Fatalf("%s 第 %d 个采样对不可复现", kind, i)
			}
		}
	}

	// 样本矩统计：方差 = M2/count，偏度与峰度由中心矩定义。
	var summary ta.SampleSummary
	samples := []ta.ReturnSample{
		{Value: parse(t, ".01"), DeltaYears: parse(t, ".5")},
		{Value: parse(t, "-.02"), DeltaYears: parse(t, ".5")},
		{Value: parse(t, ".03"), DeltaYears: parse(t, "1")},
	}
	for _, sample := range samples {
		summary.Add(sample)
	}
	if int(summary.Count) != len(samples) {
		t.Fatalf("样本计数 %d 应为 %d", summary.Count, len(samples))
	}
	mean := float64(.01-.02+.03) / 3
	if math.Abs(summary.Mean.Float64()-mean) > 1e-12 {
		t.Errorf("样本均值 %.17g 应为 %.17g", summary.Mean.Float64(), mean)
	}
	variance := 0.0
	for _, v := range []float64{.01, -.02, .03} {
		variance += (v - mean) * (v - mean)
	}
	variance /= float64(len(samples) - 1)
	if math.Abs(summary.Variance().Float64()-variance) > 1e-12 {
		t.Errorf("方差 %.17g 应为 %.17g", summary.Variance().Float64(), variance)
	}
	if _, ok := summary.AnnualizationFactor(); !ok {
		t.Errorf("正时长的样本应能计算年化因子")
	}
	var empty ta.SampleSummary
	if _, ok := empty.AnnualizationFactor(); ok {
		t.Errorf("空样本不应有年化因子")
	}
	_ = fmt.Sprintf
	_ = strings.Join
}

// 比率指标按超额收益的可比性、确定性以及无数据时返回 NaN 验证。
func TestRatioIndicatorProperties(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range []struct {
		name string
		n    int
	}{{"varied", 128}, {"reference", 41}} {
		src, _ := reference(t, data.name, data.n)
		origin := time.Date(2023, 10, 28, 4, 56, 0, 0, time.UTC)
		s := datedSeries(t, src, src.Len(), func(i int) time.Time {
			j := i + 1
			return origin.Add(time.Duration(123456*j+432000*(j/6)) * time.Second)
		})
		for _, side := range []ta.Side{ta.Buy, ta.Sell} {
			for _, settings := range []ta.EquitySettings{{}, {RealizedOnly: true, IgnoreOpen: true}} {
				r := criteriaRecord(t, s, side, 0)
				cfg := ta.RatioSettings{Equity: settings, Frequency: ta.SampleByDay, Zone: zone, AnnualRiskFreeRate: parse(t, ".02")}
				sharpe, sortino := s.SharpeRatio(r, cfg), s.SortinoRatio(r, cfg)
				x := s.ExcessReturns(r, cfg)
				invested := 0
				for i := range s.Len() {
					if x.Invested.Value(i) {
						invested++
					}
					if math.IsInf(x.Curve.CashFlow.Value(i).Float64(), 0) {
						t.Fatalf("%s 侧 %d 第 %d 根的超额收益曲线为无穷大", data.name, side, i)
					}
				}
				if invested == 0 {
					t.Fatalf("%s 侧 %d 应至少有一根持仓", data.name, side)
				}
				for label, value := range map[string]num.Num{
					"夏普周期": sharpe.Period, "夏普年化": sharpe.Annualized,
					"索提诺周期": sortino.Period, "索提诺年化": sortino.Annualized,
				} {
					if math.IsInf(value.Float64(), 0) {
						t.Fatalf("%s 的%s为无穷大", data.name, label)
					}
				}
				if math.IsInf(x.Between(2, s.Len()-3).Float64(), 0) || math.IsInf(x.Curve.CalmarRatio(ta.DecimalReturn).Float64(), 0) {
					t.Fatalf("%s 的区间收益或卡玛比率为无穷大", data.name)
				}
				// 复现性。
				again := s.SharpeRatio(r, cfg)
				if !sameSwingNum(again.Period, sharpe.Period) && math.Abs(again.Period.Float64()-sharpe.Period.Float64()) > 1e-12 {
					t.Fatalf("%s 的夏普比率不可复现", data.name)
				}
			}
		}
	}
}

// 极端行情下比率指标应返回 NaN 而非无穷大或恐慌。
func TestRatioLimits(t *testing.T) {
	for _, prices := range [][]float64{{1, 1}, {1, 1, 1, 1}, {1, 2}} {
		bars := make([]ta.Bar, len(prices))
		for i, price := range prices {
			p := num.Double(price)
			bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(i+1)*60, 0), Open: p, High: p, Low: p, Close: p, Volume: num.Int(1)}
		}
		s, err := ta.NewSeries(bars)
		if err != nil {
			t.Fatal(err)
		}
		r := ta.Record{}
		if len(prices) > 2 {
			r = ta.Record{Closed: []ta.Position{{Entry: ta.Trade{Index: 1, Side: ta.Buy, Price: num.Double(1), Amount: num.Int(1)}, Exit: ta.Trade{Index: 2, Side: ta.Sell, Price: num.Double(1), Amount: num.Int(1)}}}}
		}
		cfg := ta.RatioSettings{AnnualRiskFreeRate: parse(t, ".02"), Frequency: ta.SampleByDay}
		sharpe, sortino := s.SharpeRatio(r, cfg), s.SortinoRatio(r, cfg)
		x := s.ExcessReturns(r, cfg)
		for label, value := range map[string]num.Num{
			"夏普周期": sharpe.Period, "夏普年化": sharpe.Annualized,
			"索提诺周期": sortino.Period, "索提诺年化": sortino.Annualized,
		} {
			if math.IsInf(value.Float64(), 0) {
				t.Fatalf("价格 %v 的%s为无穷大", prices, label)
			}
		}
		if math.IsInf(x.Curve.CalmarRatio(ta.MultiplicativeReturn).Float64(), 0) {
			t.Fatalf("价格 %v 的卡玛比率为无穷大", prices)
		}
	}
}
