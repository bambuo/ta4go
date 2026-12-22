package ta_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func barReferenceNum(t *testing.T, prototype num.Num, value float64) num.Num {
	t.Helper()
	if prototype.IsDouble() {
		return num.Double(value)
	}
	parsed, err := num.ParsePrecision(num.Double(value).String(), prototype.Precision())
	if err != nil {
		t.Fatal("构造 K 线基准数值失败", err)
	}
	return parsed
}

func TestBarBuildersProperties(t *testing.T) {
	first := buildBarBuilderFields(t)
	second := buildBarBuilderFields(t)
	if len(first) == 0 || len(first) != len(second) {
		t.Fatalf("K 线构建字段数量不一致：%d vs %d", len(first), len(second))
	}
	for key, value := range first {
		if second[key] != value {
			t.Fatalf("%s 的两次构建结果不可复现：%s vs %s", key, value, second[key])
		}
		if strings.Contains(value, "Inf") || value == "" {
			t.Fatalf("%s 的值为空或无穷大：%q", key, value)
		}
	}
	// 每根 K 线的高低价应包住开收，成交量与笔数不应为负。
	for key, value := range first {
		if strings.HasSuffix(key, "|trades") {
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil || n < 0 {
				t.Fatalf("%s 的成交笔数无效：%q", key, value)
			}
		}
	}
}

func buildBarBuilderFields(t *testing.T) map[string]string {
	actual := make(map[string]string)
	put := func(name string, index int, field, value string) {
		actual["K线|"+name+"|"+strconv.Itoa(index)+"|"+field] = value
	}
	putNum := func(name string, index int, field string, value num.Num) {
		put(name, index, field, value.String())
	}
	dump := func(name string, series *ta.LiveSeries, realtime bool) {
		window := series.Window()
		put(name, -1, "barCount", strconv.Itoa(window.Count))
		for i := range window.Count {
			bar := series.Bar(i)
			put(name, i, "end", strconv.FormatInt(bar.End.UnixMilli(), 10))
			put(name, i, "period", strconv.FormatInt(bar.Period.Milliseconds(), 10))
			putNum(name, i, "open", bar.Open)
			putNum(name, i, "high", bar.High)
			putNum(name, i, "low", bar.Low)
			putNum(name, i, "close", bar.Close)
			putNum(name, i, "volume", bar.Volume)
			putNum(name, i, "amount", bar.Amount)
			put(name, i, "trades", strconv.FormatInt(bar.Trades, 10))
			if realtime {
				put(name, i, "hasSide", strconv.FormatBool(bar.HasSideData))
				put(name, i, "hasLiq", strconv.FormatBool(bar.HasLiquidityData))
				putNum(name, i, "buyVol", bar.BuyVolume)
				putNum(name, i, "sellVol", bar.SellVolume)
				putNum(name, i, "buyAmt", bar.BuyAmount)
				putNum(name, i, "sellAmt", bar.SellAmount)
				put(name, i, "buyTrades", strconv.FormatInt(bar.BuyTrades, 10))
				put(name, i, "sellTrades", strconv.FormatInt(bar.SellTrades, 10))
				putNum(name, i, "makerVol", bar.MakerVolume)
				putNum(name, i, "takerVol", bar.TakerVolume)
				putNum(name, i, "makerAmt", bar.MakerAmount)
				putNum(name, i, "takerAmt", bar.TakerAmount)
				put(name, i, "makerTrades", strconv.FormatInt(bar.MakerTrades, 10))
				put(name, i, "takerTrades", strconv.FormatInt(bar.TakerTrades, 10))
			}
		}
	}
	side := func(i int) ta.RealtimeSide {
		switch i % 3 {
		case 0:
			return ta.RealtimeSideBuy
		case 1:
			return ta.RealtimeSideSell
		default:
			return ta.RealtimeSideNone
		}
	}
	liquidity := func(i int) ta.RealtimeLiquidity {
		switch i % 3 {
		case 0:
			return ta.RealtimeLiquidityMaker
		case 1:
			return ta.RealtimeLiquidityTaker
		default:
			return ta.RealtimeLiquidityNone
		}
	}
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	mins := []int{1, 5, 14, 15, 31, 32, 47}
	vols := []float64{2, 3, 1.5, 4, 2.5, 1, 3}
	prices := []float64{100, 101, 99.5, 102, 103, 102.5, 104}
	for _, decimalMode := range []bool{true, false} {
		mode := "double"
		var prototype num.Num = num.Double(0)
		if decimalMode {
			mode = "decimal"
			prototype = parse(t, "0")
		}
		for _, realtime := range []bool{false, true} {
			timeName := mode + "-time"
			if realtime {
				timeName = mode + "-time-rt"
			}
			timeSeries := ta.NewLiveSeriesWithPrototype(1000, prototype)
			timeBuilder := ta.NewTimeBarBuilder(prototype, realtime)
			timeBuilder.TimePeriod(15 * time.Minute)
			timeBuilder.BindTo(timeSeries)
			for i := range mins {
				volume, price := barReferenceNum(t, prototype, vols[i]), barReferenceNum(t, prototype, prices[i])
				var err error
				if realtime {
					err = timeBuilder.AddClassifiedTrade(start.Add(time.Duration(mins[i])*time.Minute), volume, price, side(i), liquidity(i))
				} else {
					err = timeBuilder.AddTrade(start.Add(time.Duration(mins[i])*time.Minute), volume, price)
				}
				if err != nil {
					t.Fatal("时间 K 线摄取失败", err)
				}
			}
			dump(timeName, timeSeries, realtime)

			tickName := mode + "-tick"
			if realtime {
				tickName = mode + "-tick-rt"
			}
			tickSeries := ta.NewLiveSeriesWithPrototype(1000, prototype)
			tickBuilder, err := ta.NewTickBarBuilder(prototype, 3, realtime)
			if err != nil {
				t.Fatal("构造 Tick 构建器失败", err)
			}
			tickBuilder.BindTo(tickSeries)
			for i := range 8 {
				at := start.Add(time.Duration(i) * time.Minute)
				volume, price := barReferenceNum(t, prototype, vols[i%len(vols)]), barReferenceNum(t, prototype, prices[i%len(prices)])
				if realtime {
					err = tickBuilder.AddClassifiedTrade(at, volume, price, side(i), liquidity(i))
				} else {
					err = tickBuilder.AddTrade(at, volume, price)
				}
				if err != nil {
					t.Fatal("Tick K 线摄取失败", err)
				}
			}
			dump(tickName, tickSeries, realtime)

			for _, policy := range []ta.RemainderCarryOverPolicy{ta.RemainderCarryNone, ta.RemainderCarryProportional, ta.RemainderCarryProportionalWithTradeCount} {
				suffix := []string{"none", "proportional", "proportional_with_trade_count"}[policy]
				volumePrefix := "vol-"
				if realtime {
					volumePrefix = "vol-rt-"
				}
				volumeSeries := ta.NewLiveSeriesWithPrototype(1000, prototype)
				volumeBuilder, err := ta.NewVolumeBarBuilder(prototype, 10, realtime, policy)
				if err != nil {
					t.Fatal("构造 Volume 构建器失败", err)
				}
				volumeBuilder.BindTo(volumeSeries)
				vv := []float64{4, 8, 3, 6, 10}
				vp := []float64{10, 11, 12, 13, 14}
				for i := range vv {
					at := start.Add(time.Duration(i) * time.Minute)
					volume, price := barReferenceNum(t, prototype, vv[i]), barReferenceNum(t, prototype, vp[i])
					if realtime {
						err = volumeBuilder.AddClassifiedTrade(at, volume, price, side(i), liquidity(i))
					} else {
						err = volumeBuilder.AddTrade(at, volume, price)
					}
					if err != nil {
						t.Fatal("Volume K 线摄取失败", err)
					}
				}
				dump(mode+"-"+volumePrefix+suffix, volumeSeries, realtime)

				amountPrefix := "amt-"
				if realtime {
					amountPrefix = "amt-rt-"
				}
				amountSeries := ta.NewLiveSeriesWithPrototype(1000, prototype)
				amountBuilder, err := ta.NewAmountBarBuilder(prototype, 100, true, realtime, policy)
				if err != nil {
					t.Fatal("构造 Amount 构建器失败", err)
				}
				amountBuilder.BindTo(amountSeries)
				av := []float64{4, 8, 3, 10, 9}
				for i := range av {
					at := start.Add(time.Duration(i) * time.Minute)
					volume, price := barReferenceNum(t, prototype, av[i]), barReferenceNum(t, prototype, 10)
					if realtime {
						err = amountBuilder.AddClassifiedTrade(at, volume, price, side(i), liquidity(i))
					} else {
						err = amountBuilder.AddTrade(at, volume, price)
					}
					if err != nil {
						t.Fatal("Amount K 线摄取失败", err)
					}
				}
				dump(mode+"-"+amountPrefix+suffix, amountSeries, realtime)
			}
		}
		heikinSeries := ta.NewLiveSeriesWithPrototype(1000, prototype)
		heikin := ta.NewHeikinAshiBarBuilder(prototype)
		heikin.TimePeriod(time.Minute)
		heikin.BindTo(heikinSeries)
		heikinNum := func(value int64) num.Num {
			if prototype.IsDouble() {
				return num.Double(float64(value))
			}
			return num.Int(value)
		}
		heikin.BeginTime(start).OpenPrice(heikinNum(10)).HighPrice(heikinNum(12)).LowPrice(heikinNum(9)).ClosePrice(heikinNum(11)).Volume(heikinNum(5)).Add()
		heikin.PreviousHeikinAshiOpenPrice(heikinNum(10)).PreviousHeikinAshiClosePrice(heikinNum(11))
		heikin.BeginTime(start.Add(time.Minute)).OpenPrice(heikinNum(11)).HighPrice(heikinNum(13)).LowPrice(heikinNum(10)).ClosePrice(heikinNum(12)).Volume(heikinNum(6)).Add()
		dump(mode+"-heikin", heikinSeries, false)
	}
	return actual
}

func TestBarBuilderFactoriesCachePerSeries(t *testing.T) {
	prototype := num.Double(0)
	series := ta.NewLiveSeriesWithPrototype(10, prototype)
	factory, err := ta.NewTickBarBuilderFactory(2, false)
	if err != nil {
		t.Fatal("构造 Tick 工厂失败", err)
	}
	if factory.CreateBarBuilder(series) != factory.CreateBarBuilder(series) {
		t.Fatal("Tick 工厂未按序列复用有状态构建器")
	}
	heikinFactory := &ta.HeikinAshiBarBuilderFactory{}
	if heikinFactory.CreateBarBuilder(series) == heikinFactory.CreateBarBuilder(series) {
		t.Fatal("Heikin-Ashi 工厂错误复用无状态构建器")
	}
}
