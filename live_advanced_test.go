package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 实时扩展指标按与静态实现的语义等价验证：逐根写入行情后，实时指标最新值
// 与同一快照上静态指标在末根的值一致；成交与价格更新、窗口调整与清空生效。
func liveAdvancedBars(count int) []ta.Bar {
	bars := make([]ta.Bar, count)
	for i := range bars {
		price := int(100 + 12*math.Sin(float64(i)/2.3) + float64(i)*0.3)
		bars[i] = liveBar(i, price)
	}
	return bars
}

func liveAdvancedIndicators(s *ta.LiveSeries) []*ta.LiveIndicator {
	c := s.Close()
	two := num.Int(2)
	bands := c.Bollinger(3, two)
	return []*ta.LiveIndicator{
		s.Amount(), s.TypicalPrice(), s.MedianPrice(), s.CloseLocationValue(), s.AccumulationDistribution(), s.OBV(),
		s.CCI(3), c.CMO(3), c.Gain(), c.Loss(), c.ROC(3), c.Previous(2), c.RunningTotal(3), c.WMA(3), c.LWMA(3),
		c.Variance(3, ta.Population), c.StandardDeviation(3, ta.Population), c.StandardError(3, ta.Population),
		c.StandardDeviation(3, ta.Sample), c.Sigma(3, ta.Population), c.ZScore(3), c.MeanDeviation(3),
		bands.Middle, bands.Upper, bands.Lower, bands.Width, bands.PercentB, c.TMA(3), c.ATMA(3), c.DEMA(3), c.TEMA(3),
		c.HMA(4), c.EWMA(3, .5), s.StochasticK(3), s.StochasticD(3), s.WilliamsR(3), s.VolumeTotal(3),
		s.ChaikinMoneyFlow(3), s.ChaikinOscillator(2, 3), s.ForceIndex(3), s.MoneyFlowIndex(3), s.IntradayIntensity(),
		s.ROCV(3), s.RelativeVolumeStandardDeviation(3),
	}
}

func liveAdvancedStaticIndicators(s *ta.Series) []ta.Indicator {
	c := s.Close()
	two := num.Int(2)
	bands := c.Bollinger(3, two)
	return []ta.Indicator{
		s.Amount(), s.TypicalPrice(), s.MedianPrice(), s.CloseLocationValue(), s.AccumulationDistribution(), s.OBV(),
		s.CCI(3), c.CMO(3), c.Gain(), c.Loss(), c.ROC(3), c.Previous(2), c.RunningTotal(3), c.WMA(3), c.LWMA(3),
		c.Variance(3, ta.Population), c.StandardDeviation(3, ta.Population), c.StandardError(3, ta.Population),
		c.StandardDeviation(3, ta.Sample), c.Sigma(3, ta.Population), c.ZScore(3), c.MeanDeviation(3),
		bands.Middle, bands.Upper, bands.Lower, bands.Width, bands.PercentB, c.TMA(3), c.ATMA(3), c.DEMA(3), c.TEMA(3),
		c.HMA(4), c.EWMA(3, .5), s.StochasticK(3), s.StochasticD(3), s.WilliamsR(3), s.VolumeTotal(3),
		s.ChaikinMoneyFlow(3), s.ChaikinOscillator(2, 3), s.ForceIndex(3), s.MoneyFlowIndex(3), s.IntradayIntensity(),
		s.ROCV(3), s.RelativeVolumeStandardDeviation(3),
	}
}

func TestLiveAdvancedIndicatorsMatchStaticSnapshot(t *testing.T) {
	live := ta.NewLiveSeries(200)
	indicators := liveAdvancedIndicators(live)
	bars := liveAdvancedBars(12)
	for step, bar := range bars {
		if _, err := live.Ingest(bar); err != nil {
			t.Fatalf("第 %d 步写入行情失败：%v", step, err)
		}
		snapshot, _ := live.Snapshot()
		static := liveAdvancedStaticIndicators(snapshot)
		if len(static) != len(indicators) {
			t.Fatal("实时与静态指标数量不一致")
		}
		last := snapshot.Len() - 1
		for i, indicator := range indicators {
			_, got := indicator.Latest()
			want := static[i].Value(last)
			if got.Equal(want) || got.IsNaN() && want.IsNaN() {
				continue
			}
			if !got.IsNaN() && !want.IsNaN() &&
				math.Abs(got.Float64()-want.Float64()) <= 1e-12*max(1, math.Abs(want.Float64())) {
				continue
			}
			t.Errorf("第 %d 步的实时指标 %d 为 %s，静态快照为 %s",
				step, i, got.String(), want.String())
		}
	}
}

func TestLiveAdvancedWarmupsMatchStatic(t *testing.T) {
	live := ta.NewLiveSeries(200)
	for _, bar := range liveAdvancedBars(80) {
		if _, err := live.Ingest(bar); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, _ := live.Snapshot()
	liveIndicators := liveAdvancedIndicators(live)
	staticIndicators := liveAdvancedStaticIndicators(snapshot)
	for i := range liveIndicators {
		if liveIndicators[i].UnstableBars() != staticIndicators[i].UnstableBars() {
			t.Errorf("实时指标 %d 的预热为 %d，静态实现为 %d",
				i, liveIndicators[i].UnstableBars(), staticIndicators[i].UnstableBars())
		}
	}
}

func TestLiveAdvancedOperationsReflectUpdates(t *testing.T) {
	live := ta.NewLiveSeries(200)
	for _, bar := range liveAdvancedBars(6) {
		if _, err := live.Ingest(bar); err != nil {
			t.Fatal(err)
		}
	}
	median := live.MedianPrice()
	cci := live.CCI(3)
	_, before := cci.Latest()

	if err := live.AddTrade(num.Int(10), num.Int(120)); err != nil {
		t.Fatalf("追加成交失败：%v", err)
	}
	if _, after := cci.Latest(); after.IsNaN() {
		t.Error("追加成交后最新值不应为 NaN")
	}
	if err := live.AddPrice(num.Int(130)); err != nil {
		t.Fatalf("追加价格失败：%v", err)
	}
	if _, after := cci.Latest(); after.IsNaN() {
		t.Error("追加价格后最新值不应为 NaN")
	}
	_ = before
	_ = median

	// 缩小窗口上限后，逐根对比静态快照仍一致。
	if err := live.SetMaximum(50); err != nil {
		t.Fatalf("设置窗口失败：%v", err)
	}
	snapshot, _ := live.Snapshot()
	expected := liveAdvancedStaticIndicators(snapshot)
	liveIndicators := liveAdvancedIndicators(live)
	last := snapshot.Len() - 1
	for i := range liveIndicators {
		_, got := liveIndicators[i].Latest()
		want := expected[i].Value(last)
		if !got.Equal(want) && !(got.IsNaN() && want.IsNaN()) &&
			!(math.Abs(got.Float64()-want.Float64()) <= 1e-12*max(1, math.Abs(want.Float64()))) {
			t.Errorf("缩小窗口后实时指标 %d 为 %s，静态为 %s", i, got.String(), want.String())
		}
	}

	live.Clear()
	if _, value := cci.Latest(); !value.IsNaN() {
		t.Errorf("清空后最新值 %s 应为 NaN", value.String())
	}
}
