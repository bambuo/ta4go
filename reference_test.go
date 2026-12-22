package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func parse(t *testing.T, s string) num.Num {
	t.Helper()
	x, err := num.Parse(s)
	if err != nil {
		t.Fatal("执行失败", err)
	}
	return x
}

func reference(t *testing.T, name string, count int) (*ta.Series, [][]string) {
	t.Helper()
	rows := fixture(t, name, count)
	bars := make([]ta.Bar, len(rows)-1)
	for i, row := range rows[1:] {
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(i+1)*60, 0), Open: parse(t, row[0]), High: parse(t, row[1]), Low: parse(t, row[2]), Close: parse(t, row[3]), Volume: parse(t, row[4])}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal("执行失败", err)
	}
	return s, rows
}

// syntheticSeries 用给定开高低收量构造短合成行情，便于验证行为与边界。
func syntheticSeries(t *testing.T, opens, highs, lows, closes, volumes []string) *ta.Series {
	t.Helper()
	n := len(closes)
	if len(opens) != n || len(highs) != n || len(lows) != n || len(volumes) != n {
		t.Fatal("合成行情各列长度必须一致")
	}
	bars := make([]ta.Bar, n)
	for i := range n {
		bars[i] = ta.Bar{
			Period: time.Minute,
			End:    time.Unix(int64(i+1)*60, 0),
			Open:   parse(t, opens[i]),
			High:   parse(t, highs[i]),
			Low:    parse(t, lows[i]),
			Close:  parse(t, closes[i]),
			Volume: parse(t, volumes[i]),
		}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func behaviorFinite(v num.Num) bool {
	if v.IsNaN() {
		return false
	}
	f := v.Float64()
	return !math.IsNaN(f) && !math.IsInf(f, 0)
}

func behaviorClose(got, want num.Num, tolerance float64) bool {
	if got.IsNaN() || want.IsNaN() {
		return got.IsNaN() && want.IsNaN()
	}
	g, w := got.Float64(), want.Float64()
	if math.IsNaN(g) || math.IsNaN(w) || math.IsInf(g, 0) || math.IsInf(w, 0) {
		return g == w
	}
	scale := math.Max(1, math.Max(math.Abs(g), math.Abs(w)))
	return math.Abs(g-w) <= tolerance*scale
}

func behaviorRequirePanic(t *testing.T, name string, fn func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Errorf("%s 应触发 panic", name)
		}
	}()
	fn()
}

func TestReferenceIndicatorProperties(t *testing.T) { checkReference(t, "reference", 41) }

func TestVariedIndicatorProperties(t *testing.T) { checkReference(t, "varied", 128) }

// checkReference 验证参考指标的结构性质：预热期、预热内 NaN 规则、取值范围、
// 窗口关系、信号语义、策略成交与重建确定性，不依赖逐列外部基准。
func checkReference(t *testing.T, name string, count int) {
	t.Helper()
	s, _ := reference(t, name, count)
	c := s.Close()
	clv := s.CloseLocationValue()
	indicators := []struct {
		name      string
		build     func(*ta.Series) ta.Indicator
		warmup    int
		nanBefore bool
	}{
		{"open", func(s *ta.Series) ta.Indicator { return s.Open() }, 0, false},
		{"high", func(s *ta.Series) ta.Indicator { return s.High() }, 0, false},
		{"low", func(s *ta.Series) ta.Indicator { return s.Low() }, 0, false},
		{"close", func(s *ta.Series) ta.Indicator { return s.Close() }, 0, false},
		{"volume", func(s *ta.Series) ta.Indicator { return s.Volume() }, 0, false},
		{"sma3", func(s *ta.Series) ta.Indicator { return s.Close().SMA(3) }, 2, false},
		{"sma5", func(s *ta.Series) ta.Indicator { return s.Close().SMA(5) }, 4, false},
		{"ema5", func(s *ta.Series) ta.Indicator { return s.Close().EMA(5) }, 5, true},
		{"mma3", func(s *ta.Series) ta.Indicator { return s.Close().MMA(3) }, 3, true},
		{"rsi3", func(s *ta.Series) ta.Indicator { return s.Close().RSI(3) }, 3, true},
		{"macd3_5", func(s *ta.Series) ta.Indicator { return s.Close().MACD(3, 5) }, 5, true},
		{"roc3", func(s *ta.Series) ta.Indicator { return s.Close().ROC(3) }, 3, false},
		{"tr", func(s *ta.Series) ta.Indicator { return s.TrueRange() }, 0, false},
		{"atr3", func(s *ta.Series) ta.Indicator { return s.ATR(3) }, 3, true},
		{"k5", func(s *ta.Series) ta.Indicator { return s.StochasticK(5) }, 4, false},
		{"willr5", func(s *ta.Series) ta.Indicator { return s.WilliamsR(5) }, 4, false},
		{"obv", func(s *ta.Series) ta.Indicator { return s.OBV() }, 0, false},
		{"typical", func(s *ta.Series) ta.Indicator { return s.TypicalPrice() }, 0, false},
		{"highest3", func(s *ta.Series) ta.Indicator { return s.Close().Highest(3) }, 2, false},
		{"lowest3", func(s *ta.Series) ta.Indicator { return s.Close().Lowest(3) }, 2, false},
		{"gain", func(s *ta.Series) ta.Indicator { return s.Close().Gain() }, 1, false},
		{"loss", func(s *ta.Series) ta.Indicator { return s.Close().Loss() }, 1, false},
		{"cmo3", func(s *ta.Series) ta.Indicator { return s.Close().CMO(3) }, 3, false},
		{"median", func(s *ta.Series) ta.Indicator { return s.MedianPrice() }, 0, false},
		{"clv", func(s *ta.Series) ta.Indicator { return s.CloseLocationValue() }, 0, false},
		{"ad", func(s *ta.Series) ta.Indicator { return s.AccumulationDistribution() }, 0, false},
		{"dev5", func(s *ta.Series) ta.Indicator { return s.Close().MeanDeviation(5) }, 4, false},
		{"cci5", func(s *ta.Series) ta.Indicator { return s.CCI(5) }, 4, false},
		{"wma5", func(s *ta.Series) ta.Indicator { return s.Close().WMA(5) }, 4, false},
		{"vwap5", func(s *ta.Series) ta.Indicator { return s.VWAP(5) }, 4, true},
	}
	closeValues := make([]num.Num, s.Len())
	for i := range s.Len() {
		closeValues[i] = c.Value(i)
	}
	globalMin, globalMax := behaviorMinMax(closeValues)
	ema3, ema5 := c.EMA(3), c.EMA(5)
	for _, tc := range indicators {
		t.Run(tc.name, func(t *testing.T) {
			ind := tc.build(s)
			if got := ind.UnstableBars(); got != tc.warmup {
				t.Fatalf("预热长度为 %d，预期为 %d", got, tc.warmup)
			}
			again := tc.build(s)
			for i := range s.Len() {
				got, want := ind.Value(i), again.Value(i)
				if !got.Equal(want) && !(got.IsNaN() && want.IsNaN()) {
					t.Fatalf("第 %d 根重建结果不一致：%s vs %s", i, got, want)
				}
				if tc.nanBefore && i < tc.warmup && !got.IsNaN() {
					t.Fatalf("第 %d 根处于预热期，应为 NaN，实际为 %s", i, got)
				}
			}
			for i := tc.warmup; i < s.Len(); i++ {
				v := ind.Value(i)
				if !behaviorFinite(v) {
					if tc.name == "cmo3" && c.Value(i).Equal(c.Value(i-2)) {
						continue
					}
					t.Fatalf("第 %d 根预热后应为有限数，实际为 %s", i, v)
				}
				bar := s.Bar(i)
				check := func(label string, ok bool) {
					t.Helper()
					if !ok {
						t.Fatalf("第 %d 根的 %s 性质不成立", i, label)
					}
				}
				switch tc.name {
				case "open":
					check("等于开盘价", v.Equal(bar.Open))
				case "high":
					check("等于最高价", v.Equal(bar.High))
				case "low":
					check("等于最低价", v.Equal(bar.Low))
				case "close":
					check("等于收盘价", v.Equal(bar.Close))
				case "volume":
					check("成交量非负", !v.Less(num.Num{}))
					check("等于成交量字段", v.Equal(bar.Volume))
				case "sma3":
					lo, hi := behaviorWindowMinMax(closeValues, i, 3)
					check("落在3根收盘区间内", !v.Less(lo) && !hi.Less(v))
				case "sma5":
					lo, hi := behaviorWindowMinMax(closeValues, i, 5)
					check("落在5根收盘区间内", !v.Less(lo) && !hi.Less(v))
				case "ema5", "mma3":
					check("落在全局收盘区间内", !v.Less(globalMin) && !globalMax.Less(v))
				case "rsi3":
					check("位于[0,100]", !v.Less(num.Num{}) && v.Float64() <= 100+1e-9)
				case "roc3":
					old := c.Value(i - 3)
					check("变化率不低于-100", v.Float64() >= -100-1e-9)
					switch {
					case old.Less(c.Value(i)):
						check("上涨时变化率为正", v.Float64() > 0)
					case c.Value(i).Less(old):
						check("下跌时变化率为负", v.Float64() < 0)
					default:
						check("持平变化率为零", v.IsZero())
					}
				case "tr":
					hl := bar.High.Sub(bar.Low).Abs()
					check("真实波幅不小于当日振幅", !v.Less(hl))
					if i > 0 {
						prev := s.Bar(i - 1).Close
						check("覆盖跳空上沿", !v.Less(bar.High.Sub(prev).Abs()))
						check("覆盖跳空下沿", !v.Less(bar.Low.Sub(prev).Abs()))
					}
				case "atr3":
					check("ATR非负", !v.Less(num.Num{}))
				case "k5":
					check("随机指标位于[0,100]", v.Float64() >= -1e-9 && v.Float64() <= 100+1e-9)
				case "willr5":
					check("威廉指标位于[-100,0]", v.Float64() >= -100-1e-9 && v.Float64() <= 1e-9)
				case "obv":
					if i == 0 {
						check("首根为零", v.IsZero())
					} else {
						delta := v.Sub(ind.Value(i - 1))
						prevClose := c.Value(i - 1)
						switch {
						case prevClose.Less(bar.Close):
							check("上涨时增加当日成交量", behaviorClose(delta, bar.Volume, 1e-12))
						case bar.Close.Less(prevClose):
							check("下跌时减少当日成交量", behaviorClose(delta, bar.Volume.Negate(), 1e-12))
						default:
							check("持平时不变化", behaviorClose(delta, num.Num{}, 1e-12))
						}
					}
				case "typical":
					expected := bar.High.Add(bar.Low).Add(bar.Close).Div(num.Int(3))
					check("等于典型价公式", behaviorClose(v, expected, 1e-12))
					check("介于最低与最高之间", !v.Less(bar.Low) && !bar.High.Less(v))
				case "highest3":
					_, hi := behaviorWindowMinMax(closeValues, i, 3)
					check("等于3根最高收盘", behaviorClose(v, hi, 1e-12))
					check("不低于当前收盘", !v.Less(bar.Close))
				case "lowest3":
					lo, _ := behaviorWindowMinMax(closeValues, i, 3)
					check("等于3根最低收盘", behaviorClose(v, lo, 1e-12))
					check("不高于当前收盘", !bar.Close.Less(v))
				case "gain":
					want := c.Value(i).Sub(c.Value(i - 1))
					if want.Float64() < 0 {
						want = num.Num{}
					}
					check("涨幅非负", !v.Less(num.Num{}))
					check("等于正向收盘变化", behaviorClose(v, want, 1e-12))
				case "loss":
					want := c.Value(i - 1).Sub(c.Value(i))
					if want.Float64() < 0 {
						want = num.Num{}
					}
					check("跌幅非负", !v.Less(num.Num{}))
					check("等于负向收盘变化", behaviorClose(v, want, 1e-12))
				case "macd3_5":
					expected := ema3.Value(i).Sub(ema5.Value(i))
					check("等于快慢EMA之差", behaviorClose(v, expected, 1e-9))
				case "cmo3":
					check("位于[-100,100]", v.Float64() >= -100-1e-9 && v.Float64() <= 100+1e-9)
				case "median":
					expected := bar.High.Add(bar.Low).Div(num.Int(2))
					check("等于中价公式", behaviorClose(v, expected, 1e-12))
					check("介于最低与最高之间", !v.Less(bar.Low) && !bar.High.Less(v))
				case "clv":
					check("位于[-1,1]", v.Float64() >= -1-1e-9 && v.Float64() <= 1+1e-9)
				case "ad":
					if i == 0 {
						check("首根为零", v.IsZero())
					} else {
						delta := v.Sub(ind.Value(i - 1))
						expected := clv.Value(i).Mul(bar.Volume)
						check("累计变化等于 CLV 乘成交量", behaviorClose(delta, expected, 1e-12))
					}
				case "dev5":
					check("平均偏差非负", !v.Less(num.Num{}))
				case "cci5":
					check("为有限数", behaviorFinite(v))
				case "wma5":
					lo, hi := behaviorWindowMinMax(closeValues, i, 5)
					check("落在5根收盘区间内", !v.Less(lo) && !hi.Less(v))
				case "vwap5":
					var low, high num.Num
					for j := i - 4; j <= i; j++ {
						b := s.Bar(j)
						if j == i-4 || b.Low.Less(low) {
							low = b.Low
						}
						if j == i-4 || high.Less(b.High) {
							high = b.High
						}
					}
					check("落在5根价格区间内", !v.Less(low) && !high.Less(v))
				default:
					t.Fatalf("未覆盖的指标性质：%s", tc.name)
				}
			}
		})
	}

	a, b := c.SMA(3), c.SMA(5)
	up, down := a.CrossedUp(b), a.CrossedDown(b)
	boundary := max(a.UnstableBars(), b.UnstableBars())
	seenUp, seenDown := false, false
	for i := range s.Len() {
		isUp, isDown := up(i), down(i)
		if isUp && isDown {
			t.Fatalf("第 %d 根同时出现上穿和下穿", i)
		}
		if i <= boundary && (isUp || isDown) {
			t.Fatalf("第 %d 根仍处于均线预热边界 %d 内，不应产生交叉信号", i, boundary)
		}
		if isUp {
			seenUp = true
			if !b.Value(i).Less(a.Value(i)) {
				t.Fatalf("第 %d 根上穿时短均线应高于长均线", i)
			}
		}
		if isDown {
			seenDown = true
			if !a.Value(i).Less(b.Value(i)) {
				t.Fatalf("第 %d 根下穿时短均线应低于长均线", i)
			}
		}
	}
	if !seenUp || !seenDown {
		t.Fatalf("样本应同时出现上穿和下穿信号，实际 up=%t down=%t", seenUp, seenDown)
	}

	strategy := ta.Strategy{Entry: up, Exit: down}
	r := s.Run(strategy)
	again := s.Run(strategy)
	if len(r.Closed) == 0 {
		t.Fatal("策略应产生平仓记录")
	}
	if len(r.Closed) != len(again.Closed) || !r.NetReturn().Equal(again.NetReturn()) {
		t.Fatal("重复运行策略结果不一致")
	}
	if (r.Open == nil) != (again.Open == nil) {
		t.Fatal("重复运行未平仓状态不一致")
	}
	if !(r.NetReturn().Float64() > 0) {
		t.Fatalf("默认多头的净收益倍数应为正，实际为 %s", r.NetReturn())
	}
	checkFill := func(trade ta.Trade, label string) {
		t.Helper()
		if trade.Index < 0 || trade.Index >= s.Len() {
			t.Fatalf("%s 成交索引 %d 越界", label, trade.Index)
		}
		if !trade.Price.Equal(s.Bar(trade.Index).Open) {
			t.Fatalf("%s 成交价 %s 应等于第 %d 根开盘价 %s", label, trade.Price, trade.Index, s.Bar(trade.Index).Open)
		}
	}
	for k, p := range r.Closed {
		if p.Entry.Index >= p.Exit.Index {
			t.Fatalf("第 %d 笔的进场索引 %d 应早于出场索引 %d", k, p.Entry.Index, p.Exit.Index)
		}
		checkFill(p.Entry, "进场")
		checkFill(p.Exit, "出场")
		q := again.Closed[k]
		if p.Entry.Index != q.Entry.Index || p.Exit.Index != q.Exit.Index ||
			!p.Entry.Price.Equal(q.Entry.Price) || !p.Exit.Price.Equal(q.Exit.Price) {
			t.Fatalf("第 %d 笔重建后成交不一致", k)
		}
	}
	if r.Open != nil {
		checkFill(*r.Open, "未平仓")
		if again.Open == nil || again.Open.Index != r.Open.Index || !again.Open.Price.Equal(r.Open.Price) {
			t.Fatal("未平仓记录重建后不一致")
		}
	}
}

func behaviorMinMax(values []num.Num) (num.Num, num.Num) {
	lo, hi := values[0], values[0]
	for _, v := range values[1:] {
		if v.Less(lo) {
			lo = v
		}
		if hi.Less(v) {
			hi = v
		}
	}
	return lo, hi
}

func behaviorWindowMinMax(values []num.Num, end, n int) (num.Num, num.Num) {
	start := max(0, end-n+1)
	return behaviorMinMax(values[start : end+1])
}
