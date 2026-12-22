package ta_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 策略选择按已知优劣的场景验证：收益最大化、最小化准则生效、
// 空列表与回测失败被拒绝。
func chooseTestSeries(t *testing.T) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, 40)
	prices := make([]float64, 40)
	prices[0] = 100
	for i := 1; i < len(prices); i++ {
		prices[i] = prices[i-1] + 1
	}
	for i := range bars {
		price := num.Double(prices[i])
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(100)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func TestChooseBestMaximizesCriterion(t *testing.T) {
	s := chooseTestSeries(t)
	// 信号在下一根成交：第 39 根触发的离场无法成交，须提前一根。
	winner := ta.Strategy{Name: "winner",
		Entry: func(i int) bool { return i == 1 },
		Exit:  func(i int) bool { return i == s.Len()-2 }}
	loser := ta.Strategy{Name: "loser",
		Entry: func(i int) bool { return i == 2 },
		Exit:  func(i int) bool { return i == 3 }}
	idle := ta.Strategy{Name: "idle", Entry: ta.Boolean(false), Exit: ta.Boolean(true)}

	net := ta.RankingCriterion{Calculate: ta.NetReturnCriterion(ta.MultiplicativeReturn).Calculate}
	best, err := net.ChooseBest(s, ta.Execution{}, []ta.Strategy{idle, loser, winner})
	if err != nil {
		t.Fatalf("选择最佳策略失败：%v", err)
	}
	if best.Name != "winner" {
		t.Errorf("净收益准则选择了 %s，应为 winner", best.Name)
	}

	count := func(_ *ta.Series, r ta.Record) num.Num { return num.Int(int64(len(r.Closed))) }
	minCount := ta.RankingCriterion{Calculate: count, Minimize: true}
	bestIdle, err := minCount.ChooseBest(s, ta.Execution{}, []ta.Strategy{winner, loser, idle})
	if err != nil {
		t.Fatalf("选择最少交易策略失败：%v", err)
	}
	if bestIdle.Name != "idle" {
		t.Errorf("最小化交易数选择了 %s，应为 idle", bestIdle.Name)
	}
	maxCount := ta.RankingCriterion{Calculate: count}
	bestBusy, err := maxCount.ChooseBest(s, ta.Execution{}, []ta.Strategy{idle, loser, winner})
	if err != nil {
		t.Fatalf("选择最多交易策略失败：%v", err)
	}
	if bestBusy.Name == "idle" {
		t.Errorf("最大化交易数不应选择 idle")
	}
}

func TestChooseBestErrors(t *testing.T) {
	s := chooseTestSeries(t)
	c := ta.RankingCriterion{Calculate: ta.NetReturnCriterion(ta.MultiplicativeReturn).Calculate}
	for _, strategies := range [][]ta.Strategy{nil, {{Entry: ta.Boolean(false), Exit: ta.Boolean(true)}, {}}} {
		if _, err := c.ChooseBest(s, ta.Execution{}, strategies); err == nil {
			t.Fatal("无可选策略或回测失败时应返回错误")
		}
	}
	_ = strconv.Itoa
}
