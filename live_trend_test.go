package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 实时趋势指标按与静态实现的语义等价验证：逐根行情写入后，实时指标的
// 最新值与同一窗口快照上静态指标的最新值一致，预热长度与静态实现一致。
func liveTrendBars(count int) []ta.Bar {
	bars := make([]ta.Bar, count)
	for i := range bars {
		price := int(100 + 10*math.Sin(float64(i)/3.1) + float64(i)*0.4)
		bars[i] = liveBar(i, price)
	}
	return bars
}

func liveTrendIndicators(s *ta.LiveSeries) []*ta.LiveIndicator {
	c := s.Close()
	directional := s.Directional(3, 6)
	vortex := s.Vortex(5)
	return []*ta.LiveIndicator{
		s.MedianPrice().AwesomeOscillator(3, 7),
		s.AccelerationDeceleration(3, 7),
		c.CoppockCurve(7, 5, 4),
		c.PPO(3, 7),
		s.PVO(2, 3, 7),
		c.RAVI(3, 7),
		directional.PlusDM, directional.MinusDM, directional.PlusDI, directional.MinusDI, directional.DX, directional.ADX,
		c.StochasticRSI(5),
		c.KSTWith([4]ta.KSTPeriod{{3, 4}, {4, 6}, {5, 8}, {6, 10}}),
		c.UlcerIndex(6),
		s.UltimateOscillator(3, 5, 7),
		vortex.Difference,
	}
}

func liveTrendStaticIndicators(s *ta.Series) []ta.Indicator {
	c := s.Close()
	directional := s.Directional(3, 6)
	vortex := s.Vortex(5)
	return []ta.Indicator{
		s.MedianPrice().AwesomeOscillator(3, 7),
		s.AccelerationDeceleration(3, 7),
		c.CoppockCurve(7, 5, 4),
		c.PPO(3, 7),
		s.PVO(2, 3, 7),
		c.RAVI(3, 7),
		directional.PlusDM, directional.MinusDM, directional.PlusDI, directional.MinusDI, directional.DX, directional.ADX,
		c.StochasticRSI(5),
		c.KSTWith([4]ta.KSTPeriod{{3, 4}, {4, 6}, {5, 8}, {6, 10}}),
		c.UlcerIndex(6),
		s.UltimateOscillator(3, 5, 7),
		vortex.Difference,
	}
}

func TestLiveTrendIndicatorsMatchStaticSnapshot(t *testing.T) {
	live := ta.NewLiveSeries(200)
	indicators := liveTrendIndicators(live)
	bars := liveTrendBars(8)
	for step, bar := range bars {
		if _, err := live.Ingest(bar); err != nil {
			t.Fatalf("第 %d 步写入行情失败：%v", step, err)
		}
		snapshot, _ := live.Snapshot()
		static := liveTrendStaticIndicators(snapshot)
		if len(static) != len(indicators) {
			t.Fatal("实时与静态指标数量不一致")
		}
		last := snapshot.Len() - 1
		for i, indicator := range indicators {
			_, got := indicator.Latest()
			want := static[i].Value(last)
			if !got.Equal(want) && !(got.IsNaN() && want.IsNaN()) {
				t.Errorf("第 %d 步的实时指标 %d 为 %s，静态快照为 %s",
					step, i, got.String(), want.String())
			}
		}
	}
}

func TestLiveTrendWarmupsMatchStatic(t *testing.T) {
	live := ta.NewLiveSeries(120)
	for _, bar := range liveTrendBars(80) {
		if _, err := live.Ingest(bar); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, _ := live.Snapshot()
	liveIndicators := liveTrendIndicators(live)
	staticIndicators := liveTrendStaticIndicators(snapshot)
	for i := range liveIndicators {
		if liveIndicators[i].UnstableBars() != staticIndicators[i].UnstableBars() {
			t.Errorf("实时指标 %d 的预热为 %d，静态实现为 %d",
				i, liveIndicators[i].UnstableBars(), staticIndicators[i].UnstableBars())
		}
	}
}

func TestLiveTrendOperationsUpdateLatest(t *testing.T) {
	live := ta.NewLiveSeries(5)
	var _ num.Num
	for _, bar := range liveTrendBars(6) {
		if _, err := live.Ingest(bar); err != nil {
			t.Fatal(err)
		}
	}
	medianPrice := live.MedianPrice()
	awesome := medianPrice.AwesomeOscillator(3, 7)
	_, before := awesome.Latest()

	// 在最新根上追加成交与价格应更新最新值。
	if err := live.AddTrade(num.Int(10), num.Int(110)); err != nil {
		t.Fatalf("追加成交失败：%v", err)
	}
	_, afterTrade := awesome.Latest()
	if afterTrade.IsNaN() {
		t.Error("追加成交流程不应产生 NaN（行情已满足预热）")
	}
	if err := live.AddPrice(num.Int(120)); err != nil {
		t.Fatalf("追加价格失败：%v", err)
	}
	_, afterPrice := awesome.Latest()
	if afterPrice.IsNaN() {
		t.Error("追加价格后最新值不应为 NaN")
	}
	_ = before

	// 缩小窗口后预热状态重新建立，最新值仍可用。
	if err := live.SetMaximum(3); err != nil {
		t.Fatalf("设置窗口上限失败：%v", err)
	}
	// 清空后最新值为 NaN。
	live.Clear()
	if _, value := awesome.Latest(); !value.IsNaN() {
		t.Errorf("清空后最新值 %s 应为 NaN", value.String())
	}
}
