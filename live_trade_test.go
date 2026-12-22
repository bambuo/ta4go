package ta_test

import (
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 实时成交聚合按时间 K 线构建语义验证：同一周期的成交聚合为 OHLCV 与金额、
// 跨周期滚动生成独立 K 线、分类成交填充买卖与流动性统计并在未分类时重置。
func TestLiveTradeBarAggregation(t *testing.T) {
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	newSeries := func(realtime bool) *ta.LiveSeries {
		factory := ta.NewTimeBarBuilderFactory(0, realtime)
		return ta.NewLiveSeriesWithBarBuilderFactory(1000, num.Double(0), factory)
	}
	basic := newSeries(false)
	basic.TradeBarBuilder().TimePeriod(time.Minute)
	for _, trade := range []struct {
		offset time.Duration
		volume float64
		price  float64
	}{{30 * time.Second, 1, 100}, {40 * time.Second, 2, 105}, {50 * time.Second, 1, 95}} {
		if err := basic.IngestTrade(start.Add(trade.offset), num.Double(trade.volume), num.Double(trade.price)); err != nil {
			t.Fatal(err)
		}
	}
	if basic.Window().Count != 1 {
		t.Fatalf("同周期三笔成交应聚合为一根 K 线，实际 %d 根", basic.Window().Count)
	}
	bar := basic.Bar(0)
	if bar.Open.Float64() != 100 || bar.High.Float64() != 105 || bar.Low.Float64() != 95 || bar.Close.Float64() != 95 {
		t.Fatalf("聚合 OHLC 为 %g/%g/%g/%g，应为 100/105/95/95",
			bar.Open.Float64(), bar.High.Float64(), bar.Low.Float64(), bar.Close.Float64())
	}
	if bar.Volume.Float64() != 4 || bar.Amount.Float64() != 405 || bar.Trades != 3 {
		t.Fatalf("聚合量价统计为 %g/%g/%d，应为 4/405/3", bar.Volume.Float64(), bar.Amount.Float64(), bar.Trades)
	}
	if bar.Realtime || bar.HasSideData {
		t.Error("非实时未分类 K 线不应带实时或分类标志")
	}

	rolling := newSeries(false)
	rolling.TradeBarBuilder().TimePeriod(time.Minute)
	for _, trade := range []struct {
		offset time.Duration
		volume float64
		price  float64
	}{{0, 1, 100}, {70 * time.Second, 2, 110}, {125 * time.Second, 3, 120}} {
		if err := rolling.IngestTrade(start.Add(trade.offset), num.Double(trade.volume), num.Double(trade.price)); err != nil {
			t.Fatal(err)
		}
	}
	if rolling.Window().Count != 3 {
		t.Fatalf("跨周期成交应生成三根 K 线，实际 %d 根", rolling.Window().Count)
	}
	for i, expected := range []float64{100, 110, 120} {
		bar := rolling.Bar(i)
		if bar.Open.Float64() != expected || bar.Close.Float64() != expected || bar.Trades != 1 {
			t.Fatalf("第 %d 根的 K 线价格 %g 应为 %g", i, bar.Close.Float64(), expected)
		}
	}

	side := newSeries(true)
	side.TradeBarBuilder().TimePeriod(time.Minute)
	if err := side.IngestClassifiedTrade(start.Add(30*time.Second), num.Double(1), num.Double(100), ta.RealtimeSideBuy, ta.RealtimeLiquidityMaker); err != nil {
		t.Fatal(err)
	}
	if err := side.IngestClassifiedTrade(start.Add(40*time.Second), num.Double(2), num.Double(110), ta.RealtimeSideSell, ta.RealtimeLiquidityTaker); err != nil {
		t.Fatal(err)
	}
	if err := side.IngestTrade(start.Add(70*time.Second), num.Double(3), num.Double(120)); err != nil {
		t.Fatal(err)
	}
	if side.Window().Count != 2 {
		t.Fatalf("分类成交应生成两根 K 线，实际 %d 根", side.Window().Count)
	}
	first := side.Bar(0)
	if !first.Realtime || !first.HasSideData {
		t.Error("实时分类 K 线应带实时与分类标志")
	}
	if first.BuyVolume.Float64() != 1 || first.SellVolume.Float64() != 2 ||
		first.BuyAmount.Float64() != 100 || first.SellAmount.Float64() != 220 ||
		first.BuyTrades != 1 || first.SellTrades != 1 ||
		first.MakerVolume.Float64() != 1 || first.TakerVolume.Float64() != 2 ||
		first.MakerAmount.Float64() != 100 || first.TakerAmount.Float64() != 220 ||
		first.MakerTrades != 1 || first.TakerTrades != 1 {
		t.Fatalf("分类成交统计不符：%+v", first)
	}
	second := side.Bar(1)
	if second.HasSideData || second.BuyVolume.Float64() != 0 || second.SellVolume.Float64() != 0 {
		t.Error("未分类成交所在的新 K 线不应沿用上一周期的分类数据")
	}

	optional := newSeries(true)
	optional.TradeBarBuilder().TimePeriod(time.Minute)
	if err := optional.IngestClassifiedTrade(start, num.Double(1), num.Double(100), ta.RealtimeSideNone, ta.RealtimeLiquidityMaker); err != nil {
		t.Fatal(err)
	}
	if err := optional.IngestClassifiedTrade(start.Add(10*time.Second), num.Double(2), num.Double(110), ta.RealtimeSideBuy, ta.RealtimeLiquidityNone); err != nil {
		t.Fatal(err)
	}
	optionalBar := optional.Bar(0)
	if optionalBar.MakerVolume.Float64() != 1 || optionalBar.TakerVolume.Float64() != 0 {
		t.Errorf("仅流动性分类时做市量 %.17g 应为 1", optionalBar.MakerVolume.Float64())
	}
	if optionalBar.BuyVolume.Float64() != 2 || optionalBar.SellVolume.Float64() != 0 {
		t.Errorf("仅侧边分类时买量 %.17g 应为 2", optionalBar.BuyVolume.Float64())
	}
}

func TestLiveTradeConcurrentIngestion(t *testing.T) {
	series := ta.NewLiveSeries(10000)
	series.TradeBarBuilder().TimePeriod(time.Minute)
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	const workers, perWorker = 8, 200
	errors := make(chan error, workers*perWorker)
	for worker := range workers {
		go func(worker int) {
			for range perWorker {
				at := start.Add(30 * time.Second)
				errors <- series.IngestTrade(at, num.Int(1), num.Int(100))
			}
		}(worker)
	}
	for range workers * perWorker {
		if err := <-errors; err != nil {
			t.Fatal("并发成交摄取失败", err)
		}
	}
	if got := series.Bar(0).Trades; got != workers*perWorker {
		t.Fatalf("并发成交笔数 = %d，期望 %d", got, workers*perWorker)
	}
}
