package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// K 线指标与形态按手工 OHLC 场景验证：实体、影线与振幅的几何定义，
// 方向指标的上升趋势行为，以及手工构造的吞没与十字星形态。
func candleTestSeries(t *testing.T, rows [][4]float64) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, len(rows))
	for i, row := range rows {
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: num.Double(row[0]), High: num.Double(row[1]), Low: num.Double(row[2]),
			Close: num.Double(row[3]), Volume: num.Double(100)}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCandleIndicatorIdentities(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	c := s.Candles()
	if c.Body.UnstableBars() != 0 || c.RealBody.UnstableBars() != 0 ||
		c.Range.UnstableBars() != 0 || c.UpperShadow.UnstableBars() != 0 || c.LowerShadow.UnstableBars() != 0 {
		t.Error("几何类 K 线指标不应有预热")
	}
	for i := range s.Len() {
		bar := s.Bar(i)
		open, high, low, closePrice := bar.Open, bar.High, bar.Low, bar.Close
		if !c.Body.Value(i).Equal(closePrice.Sub(open).Abs()) {
			t.Fatalf("第 %d 根的实体 %s 应为 |收盘-开盘|", i, c.Body.Value(i).String())
		}
		if !c.RealBody.Value(i).Equal(closePrice.Sub(open)) {
			t.Fatalf("第 %d 根的带符号实体 %s 应为 收盘-开盘", i, c.RealBody.Value(i).String())
		}
		if !c.Range.Value(i).Equal(high.Sub(low)) {
			t.Fatalf("第 %d 根的振幅应为最高-最低", i)
		}
		if !c.UpperShadow.Value(i).Equal(high.Sub(open.Max(closePrice))) {
			t.Fatalf("第 %d 根的上影线应为最高-max(开盘,收盘)", i)
		}
		if !c.LowerShadow.Value(i).Equal(open.Min(closePrice).Sub(low)) {
			t.Fatalf("第 %d 根的下影线应为 min(开盘,收盘)-最低", i)
		}
	}
}

func TestDirectionalIndicatorsOnRisingSeries(t *testing.T) {
	rows := make([][4]float64, 20)
	for i := range rows {
		price := 100 + float64(i)
		rows[i] = [4]float64{price, price + 1, price - .5, price + .5}
	}
	s := candleTestSeries(t, rows)
	d := s.Directional(5, 5)
	if d.PlusDM.UnstableBars() != 1 || d.DX.UnstableBars() != 6 || d.ADX.UnstableBars() != 11 {
		t.Errorf("方向指标预热为 %d/%d/%d，应为 1/6/11",
			d.PlusDM.UnstableBars(), d.DX.UnstableBars(), d.ADX.UnstableBars())
	}
	for i := d.PlusDM.UnstableBars(); i < s.Len(); i++ {
		if d.MinusDM.Value(i).Float64() != 0 {
			t.Fatalf("第 %d 根的下跌动向 %.17g 应为零", i, d.MinusDM.Value(i).Float64())
		}
		if d.PlusDM.Value(i).Float64() != 1 {
			t.Fatalf("第 %d 根的上涨动向 %.17g 应为 1", i, d.PlusDM.Value(i).Float64())
		}
	}
	for i := d.PlusDI.UnstableBars(); i < s.Len(); i++ {
		if d.MinusDI.Value(i).Float64() != 0 {
			t.Fatalf("第 %d 根的下跌指标 %.17g 应为零", i, d.MinusDI.Value(i).Float64())
		}
		if d.PlusDI.Value(i).Float64() <= 0 {
			t.Fatalf("第 %d 根的上涨指标 %.17g 应为正", i, d.PlusDI.Value(i).Float64())
		}
	}
	for i := d.DX.UnstableBars(); i < d.DX.UnstableBars()+3; i++ {
		if math.Abs(d.DX.Value(i).Float64()-100) > 1e-9 {
			t.Fatalf("第 %d 根的 DX %.17g 在单向趋势中应为 100", i, d.DX.Value(i).Float64())
		}
	}
	for i := d.ADX.UnstableBars(); i < s.Len(); i++ {
		if math.Abs(d.ADX.Value(i).Float64()-100) > 1e-9 {
			t.Fatalf("第 %d 根的 ADX %.17g 在单向趋势中应为 100", i, d.ADX.Value(i).Float64())
		}
	}
}

func TestDirectionalIndicatorsBoundedOnRealSeries(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	d := s.Directional(5, 5)
	for i := range s.Len() {
		if d.PlusDM.Value(i).Float64() < 0 || d.MinusDM.Value(i).Float64() < 0 {
			t.Fatalf("第 %d 根的动向为负", i)
		}
		for name, value := range map[string]num.Num{
			"PlusDI": d.PlusDI.Value(i), "MinusDI": d.MinusDI.Value(i),
			"DX": d.DX.Value(i), "ADX": d.ADX.Value(i),
		} {
			v := value.Float64()
			if !math.IsNaN(v) && (v < -1e-9 || v > 100+1e-9) {
				t.Fatalf("第 %d 根的 %s %.17g 超出 [0, 100]", i, name, v)
			}
		}
	}
}

func TestCandlePatternsOnCraftedBars(t *testing.T) {
	rows := make([][4]float64, 0, 10)
	for range 8 {
		rows = append(rows, [4]float64{10, 10.5, 9.5, 10})
	}
	rows = append(rows, [4]float64{10, 10.5, 8.5, 9}) // 阴线
	rows = append(rows, [4]float64{8.5, 11, 8, 10.5}) // 阳线吞没
	s := candleTestSeries(t, rows)
	c := s.Candles()

	bullish := c.Pattern(ta.BullishEngulfing)
	if bullish.UnstableBars() != 1 {
		t.Errorf("看涨吞没预热为 %d，应为 1", bullish.UnstableBars())
	}
	if !bullish.Value(9) {
		t.Error("手工构造的第 9 根应为看涨吞没")
	}
	if bullish.Value(8) {
		t.Error("形态确认前一根不应命中")
	}
	bearish := c.Pattern(ta.BearishEngulfing)
	for i := range s.Len() {
		if bearish.Value(i) {
			t.Fatalf("上升吞没序列不应命中看跌吞没于第 %d 根", i)
		}
	}

	// 十字星：实体为零的 K 线在预热后命中。
	doji := c.Pattern(ta.Doji)
	if doji.UnstableBars() != 5 {
		t.Errorf("默认周期的十字星预热为 %d，应为 5", doji.UnstableBars())
	}
	for i := range s.Len() {
		match := doji.Value(i)
		if i >= doji.UnstableBars() && s.Bar(i).Open.Equal(s.Bar(i).Close) && !match {
			t.Fatalf("第 %d 根开盘等于收盘应命中十字星", i)
		}
		if i < doji.UnstableBars() && match {
			t.Fatalf("预热期内第 %d 根不应命中十字星", i)
		}
	}
}

func TestCandleCustomConfigPatternsAndValidation(t *testing.T) {
	rows := make([][4]float64, 10)
	for i := range rows {
		rows[i] = [4]float64{10, 10.5, 9.5, 10}
	}
	s := candleTestSeries(t, rows)
	cfg := ta.DefaultCandleConfig()
	cfg.Period = 3
	cfg.DojiFactor = 0
	cfg.Marubozu = &ta.MarubozuRatios{Body: .8, Upper: .2, Lower: .3}
	cfg.StarPenetration = .25
	cfg.LinePenetration = .25
	custom := s.CandlesWith(cfg)
	for _, p := range []ta.CandlePattern{ta.Doji, ta.BullishMarubozu, ta.BearishMarubozu, ta.MorningStar, ta.EveningStar, ta.DarkCloudCover, ta.PiercingLine} {
		values := custom.Pattern(p)
		if values.UnstableBars() <= 0 {
			t.Errorf("形态 %d 的自定义配置预热应为正", p)
		}
	}
	defer func() {
		if recover() == nil {
			t.Error("无效形态配置应被拒绝")
		}
	}()
	bad := ta.DefaultCandleConfig()
	bad.Period = 0
	s.CandlesWith(bad)
}
