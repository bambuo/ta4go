package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 分析窗口按手工可推的区间语义验证：索引范围、回看根数与时长、
// 时间窗口左闭右开、截断与越界拒绝、AsOf 因果限制、投影的包含规则
// 以及盯市合成平仓。
func analysisWindowTestSeries(t *testing.T, count int) *ta.Series {
	t.Helper()
	epoch := time.Unix(0, 0)
	bars := make([]ta.Bar, count)
	for i := range bars {
		price := num.Double(100 + float64(i))
		bars[i] = ta.Bar{End: epoch.Add(time.Duration(i+1) * time.Minute), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(1)}
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func analysisWindowRecord(t *testing.T, s *ta.Series) ta.Record {
	t.Helper()
	position := func(entryIndex, exitIndex int) ta.Position {
		return ta.Position{
			Entry: ta.Trade{Index: entryIndex, Side: ta.Buy, Price: s.Bar(entryIndex).Close, Amount: num.Int(1)},
			Exit:  ta.Trade{Index: exitIndex, Side: ta.Sell, Price: s.Bar(exitIndex).Close, Amount: num.Int(1)},
		}
	}
	return ta.Record{Closed: []ta.Position{position(2, 7), position(10, 15), position(12, 18)}}
}

func TestAnalysisWindowResolveSemantics(t *testing.T) {
	s := analysisWindowTestSeries(t, 20)
	epoch := time.Unix(0, 0)
	at := func(minutes int) *time.Time {
		value := epoch.Add(time.Duration(minutes) * time.Minute)
		return &value
	}
	cases := []struct {
		name  string
		win   ta.AnalysisWindow
		ctx   ta.AnalysisContext
		first int
		last  int
		bars  bool
	}{
		{"索引范围", ta.BarRange(4, 17), ta.AnalysisContext{}, 4, 17, true},
		{"越界截断", ta.BarRange(15, 25), ta.AnalysisContext{Clamp: true}, 15, 19, true},
		{"末端回看", ta.LookbackBars(5), ta.AnalysisContext{}, 15, 19, true},
		{"AsOf 回看", ta.LookbackBars(5), ta.AnalysisContext{AsOf: at(10)}, 5, 9, true},
		{"左闭右开时间窗", ta.TimeWindow(epoch.Add(3*time.Minute), epoch.Add(7*time.Minute)), ta.AnalysisContext{}, 2, 5, true},
		{"时长时间窗", ta.LookbackDuration(5 * time.Minute), ta.AnalysisContext{}, 15, 19, true},
		{"AsOf 时长时间窗", ta.LookbackDuration(5 * time.Minute), ta.AnalysisContext{AsOf: at(11)}, 5, 9, true},
		{"完全越界的空窗口", ta.BarRange(22, 25), ta.AnalysisContext{Clamp: true}, 19, 19, false},
	}
	for _, tc := range cases {
		got, err := tc.win.Resolve(s, tc.ctx)
		if err != nil {
			t.Errorf("%s：Resolve 失败：%v", tc.name, err)
			continue
		}
		if got.First != tc.first || got.Last != tc.last || got.HasBars != tc.bars {
			t.Errorf("%s：得到 %+v，应为 [%d,%d] bars=%t", tc.name, got, tc.first, tc.last, tc.bars)
		}
	}

	// 越界且未截断时拒绝。
	if _, err := (ta.BarRange(15, 25)).Resolve(s, ta.AnalysisContext{}); err == nil {
		t.Error("越界索引范围未截断时应返回错误")
	}
	// AsOf 早于首根时，回看窗口在截断后为空。
	got, err := ta.LookbackBars(5).Resolve(s, ta.AnalysisContext{AsOf: at(-10), Clamp: true})
	if err != nil || got.HasBars {
		t.Errorf("AsOf 早于首根且截断后窗口应为空，实际 %+v（错误 %v）", got, err)
	}
}

func TestAnalysisWindowConstructorsValidate(t *testing.T) {
	epoch := time.Unix(0, 0)
	invalid := map[string]func(){
		"负索引":       func() { ta.BarRange(-1, 2) },
		"倒序索引":      func() { ta.BarRange(2, 1) },
		"零回看根数":     func() { ta.LookbackBars(0) },
		"零时长":       func() { ta.LookbackDuration(0) },
		"时间起点不早于终点": func() { ta.TimeWindow(epoch, epoch) },
	}
	for name, run := range invalid {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效分析窗口")
				}
			}()
			run()
		})
	}
	empty, _ := ta.NewSeries(nil)
	if got, err := ta.LookbackBars(1).Resolve(empty, ta.AnalysisContext{}); err != nil || got != (ta.ResolvedWindow{First: -1, Last: -1}) {
		t.Fatalf("空行情的窗口应为 [-1,-1]，实际 %+v（错误 %v）", got, err)
	}
	if _, err := (ta.LookbackBars(1)).Resolve(nil, ta.AnalysisContext{}); err == nil {
		t.Error("空行情引用应返回错误")
	}
	if _, err := (ta.AnalysisWindow{}).Resolve(analysisWindowTestSeries(t, 5), ta.AnalysisContext{}); err == nil {
		t.Error("零值窗口应返回错误")
	}
}

func TestAnalysisWindowProjectionIncludesAndMarkToMarket(t *testing.T) {
	s := analysisWindowTestSeries(t, 20)
	record := analysisWindowRecord(t, s)
	window := ta.BarRange(4, 17)

	// 默认包含退出索引在窗口内且不早于起点的持仓：(2,7) 与 (10,15)。
	projected, err := window.Project(s, record, ta.AnalysisContext{})
	if err != nil {
		t.Fatalf("投影失败：%v", err)
	}
	if len(projected.Closed) != 2 || projected.Closed[0].Entry.Index != 2 || projected.Closed[1].Entry.Index != 10 {
		t.Fatalf("默认投影应包含 (2,7) 与 (10,15)，实际 %d 笔", len(projected.Closed))
	}
	// 完全包含模式剔除起点早于窗口的持仓，只剩 (10,15)。
	contained, err := window.Project(s, record, ta.AnalysisContext{FullyContained: true})
	if err != nil {
		t.Fatalf("完全包含投影失败：%v", err)
	}
	if len(contained.Closed) != 1 || contained.Closed[0].Entry.Index != 10 {
		t.Fatalf("完全包含投影应只含 (10,15)，实际 %d 笔", len(contained.Closed))
	}
	// 盯市模式把窗口后平仓的 (12,18) 在窗口末根合成平仓。
	marked, err := window.Project(s, record, ta.AnalysisContext{MarkToMarket: true})
	if err != nil {
		t.Fatalf("盯市投影失败：%v", err)
	}
	if len(marked.Closed) != 3 {
		t.Fatalf("盯市投影应包含三笔持仓，实际 %d 笔", len(marked.Closed))
	}
	lastPosition := marked.Closed[2]
	if lastPosition.Exit.Index != 17 {
		t.Errorf("合成平仓索引为 %d，应为窗口末根 17", lastPosition.Exit.Index)
	}
	if !lastPosition.Exit.Price.Equal(s.Bar(17).Close) {
		t.Errorf("合成平仓价 %s 应为窗口末根收盘价 %s",
			lastPosition.Exit.Price.String(), s.Bar(17).Close.String())
	}
	if lastPosition.Entry.Index != 12 {
		t.Errorf("盯市持仓的入场索引为 %d，应为 12", lastPosition.Entry.Index)
	}
}

func TestAnalysisWindowCriterionCalculation(t *testing.T) {
	s := analysisWindowTestSeries(t, 20)
	record := analysisWindowRecord(t, s)
	window := ta.BarRange(4, 17)
	ctx := ta.AnalysisContext{}

	value, err := ta.NetReturnCriterion(ta.MultiplicativeReturn).Calculate.CalculateWindow(s, record, window, ctx)
	if err != nil {
		t.Fatalf("窗口绩效计算失败：%v", err)
	}
	// 两笔买入持仓的乘数收益为 (107/102) × (115/110)。
	expected := (107.0 / 102.0) * (115.0 / 110.0)
	if math.Abs(value.Float64()-expected) > 1e-12 {
		t.Errorf("窗口净收益 %.17g 应为 %.17g", value.Float64(), expected)
	}
	var nilCriterion ta.Criterion
	if _, err := nilCriterion.CalculateWindow(s, record, window, ctx); err == nil {
		t.Error("空评价指标应返回错误")
	}
	if _, err := window.Project(s, record, ta.AnalysisContext{Clamp: false}); err != nil {
		t.Errorf("窗口投影应成功：%v", err)
	}
}
