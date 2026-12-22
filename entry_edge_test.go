package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func entryEdgeFinite(value num.Num) bool {
	number := value.Float64()
	return !value.IsNaN() && !math.IsNaN(number) && !math.IsInf(number, 0)
}

func entryEdgeApprox(got, want float64) bool {
	if math.IsNaN(got) || math.IsNaN(want) {
		return math.IsNaN(got) && math.IsNaN(want)
	}
	if math.IsInf(got, 0) || math.IsInf(want, 0) {
		return got == want
	}
	scale := math.Max(1, math.Max(math.Abs(got), math.Abs(want)))
	return math.Abs(got-want) <= 1e-9*scale
}

func entryEdgeConstantSeries(t *testing.T, price float64) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, 30)
	for i := range bars {
		value := num.Double(price)
		half := num.Double(price / 2)
		bars[i] = ta.Bar{
			End:    time.Unix(int64(i+1)*60, 0),
			Period: time.Minute,
			Open:   half,
			High:   value,
			Low:    half,
			Close:  value,
			Volume: num.Double(100),
		}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal("构造常量行情失败", err)
	}
	return s
}

// 入场优势按行为性质验证：预热长度等于输入预热加持有期、预热内为 NaN、
// 买卖方向严格取反、无信号时全为 NaN、常量序列上优势为零，以及斜率指标预热衔接。
func TestEntryEdgeBehavior(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	c := s.Close()
	for k := 0; k < 6; k++ {
		price := c
		priceWarm := 0
		if k == 3 {
			priceWarm = 8
			price = c.EMA(8)
		}
		if k == 4 {
			price = s.Map(0, func(i int, b ta.Bar) num.Num {
				if i%13 == 3 {
					return num.NaN()
				}
				if i%17 == 7 {
					return num.Int(0)
				}
				return b.Close
			})
		}
		signal := s.MapValues(priceWarm, func(i int, _ ta.Bar) bool {
			switch k {
			case 0:
				return i%5 == 2
			case 1:
				return true
			case 2:
				return i == 8 || i == 30
			case 3:
				return i%2 == 1
			case 4:
				return i%7 == 0
			default:
				return false
			}
		})
		horizon, lookback := 1+k, 3+2*k
		wantWarm := max(price.UnstableBars(), signal.UnstableBars()) + horizon
		buy := price.EntryEdge(signal, ta.Buy, horizon, lookback)
		sell := price.EntryEdge(signal, ta.Sell, horizon, lookback)
		if got := buy.UnstableBars(); got != wantWarm {
			t.Fatalf("配置 %d 的入场优势预热长度为 %d，预期 %d", k, got, wantWarm)
		}
		if got := sell.UnstableBars(); got != wantWarm {
			t.Fatalf("配置 %d 的空头入场优势预热长度为 %d，预期 %d", k, got, wantWarm)
		}
		for i := 0; i < wantWarm; i++ {
			if !buy.Value(i).IsNaN() || !sell.Value(i).IsNaN() {
				t.Fatalf("配置 %d 第 %d 根处于预热期，买卖输出应为 NaN，得到 %s/%s", k, i, buy.Value(i), sell.Value(i))
			}
		}
		for i := 0; i < s.Len(); i++ {
			buyValue, sellValue := buy.Value(i), sell.Value(i)
			if k == 1 && i >= wantWarm && (buyValue.IsNaN() || sellValue.IsNaN()) {
				t.Fatalf("全信号配置第 %d 根应输出有效优势，得到 %s/%s", i, buyValue, sellValue)
			}
			if buyValue.IsNaN() || sellValue.IsNaN() {
				if buyValue.IsNaN() != sellValue.IsNaN() {
					t.Fatalf("配置 %d 第 %d 根买卖输出的缺失状态不一致：%s/%s", k, i, buyValue, sellValue)
				}
				continue
			}
			if !entryEdgeFinite(buyValue) || !entryEdgeFinite(sellValue) {
				t.Fatalf("配置 %d 第 %d 根买卖输出应有限，得到 %s/%s", k, i, buyValue, sellValue)
			}
			if !entryEdgeApprox(buyValue.Float64(), -sellValue.Float64()) {
				t.Fatalf("配置 %d 第 %d 根买卖方向应互为相反数，得到 %s/%s", k, i, buyValue, sellValue)
			}
		}
	}

	allFalse := s.MapValues(0, func(int, ta.Bar) bool { return false })
	noSignal := c.EntryEdge(allFalse, ta.Buy, 2, 5)
	for i := 0; i < s.Len(); i++ {
		if !noSignal.Value(i).IsNaN() {
			t.Fatalf("无信号时第 %d 根应为 NaN，得到 %s", i, noSignal.Value(i))
		}
	}

	constant := entryEdgeConstantSeries(t, 100)
	allTrue := constant.MapValues(0, func(int, ta.Bar) bool { return true })
	edge := constant.Close().EntryEdge(allTrue, ta.Buy, 2, 5)
	if edge.UnstableBars() != 2 {
		t.Fatalf("常量行情入场优势预热为 %d，应为 2", edge.UnstableBars())
	}
	for i := 0; i < 2; i++ {
		if !edge.Value(i).IsNaN() {
			t.Fatalf("常量行情第 %d 根处于预热期，应为 NaN，得到 %s", i, edge.Value(i))
		}
	}
	for i := 2; i < constant.Len(); i++ {
		if !entryEdgeFinite(edge.Value(i)) || !edge.Value(i).IsZero() {
			t.Fatalf("常量行情第 %d 根入场优势应为零，得到 %s", i, edge.Value(i))
		}
	}
	slope := edge.EdgeDecaySlope(5)
	if got := slope.UnstableBars(); got != edge.UnstableBars()+4 {
		t.Fatalf("恒定优势衰减斜率预热为 %d，预期 %d", got, edge.UnstableBars()+4)
	}
	for i := 0; i < slope.UnstableBars(); i++ {
		if !slope.Value(i).IsNaN() {
			t.Fatalf("常量行情斜率指数第 %d 根处于预热期，应为 NaN，得到 %s", i, slope.Value(i))
		}
	}
	for i := slope.UnstableBars(); i < constant.Len(); i++ {
		if !entryEdgeFinite(slope.Value(i)) || !slope.Value(i).IsZero() {
			t.Fatalf("常量行情斜率指数第 %d 根应为零，得到 %s", i, slope.Value(i))
		}
	}
	referenceSignals := s.MapValues(0, func(int, ta.Bar) bool { return true })
	referenceEdge := c.EntryEdge(referenceSignals, ta.Buy, 2, 5)
	referenceSlope := referenceEdge.EdgeDecaySlope(5)
	if got := referenceSlope.UnstableBars(); got != referenceEdge.UnstableBars()+4 {
		t.Fatalf("参考行情优势衰减斜率预热为 %d，预期 %d", got, referenceEdge.UnstableBars()+4)
	}
	for i := referenceSlope.UnstableBars(); i < s.Len(); i++ {
		if !entryEdgeFinite(referenceSlope.Value(i)) {
			t.Fatalf("参考行情斜率指数第 %d 根应为有限值，得到 %s", i, referenceSlope.Value(i))
		}
	}
}

func TestEntryEdgeValidationAndEmpty(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	c := s.Close()
	signals := s.MapValues(0, func(i int, _ ta.Bar) bool { return i%3 == 0 })
	other := entryEdgeConstantSeries(t, 10)
	otherSignals := other.MapValues(0, func(i int, _ ta.Bar) bool { return i%2 == 0 })
	for name, run := range map[string]func(){
		"零持有期":    func() { c.EntryEdge(signals, ta.Buy, 0, 5) },
		"零回看窗口":   func() { c.EntryEdge(signals, ta.Buy, 2, 0) },
		"非法方向":    func() { c.EntryEdge(signals, ta.Sell+1, 2, 5) },
		"信号跨行情":   func() { c.EntryEdge(otherSignals, ta.Buy, 2, 5) },
		"衰减斜率短周期": func() { c.EntryEdge(signals, ta.Buy, 2, 5).EdgeDecaySlope(1) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("无效参数应触发异常")
				}
			}()
			run()
		})
	}

	empty, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal("构造空行情失败", err)
	}
	emptySignals := empty.MapValues(0, func(int, ta.Bar) bool { return true })
	edge := empty.Close().EntryEdge(emptySignals, ta.Buy, 2, 3)
	if edge.Series().Len() != 0 || edge.UnstableBars() != 2 {
		t.Fatalf("空行情入场优势应保留空输出且预热为 2，得到长度 %d、预热 %d", edge.Series().Len(), edge.UnstableBars())
	}
}
