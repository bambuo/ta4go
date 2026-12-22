package ta_test

import (
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 风险与持仓规则按手工场景验证：止损止盈的百分比与绝对距离、跟踪止损的
// 峰值回撤、持仓时长、等待周期、冷却期与盈亏比。
func riskTestSeries(t *testing.T, prices []float64) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, len(prices))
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

// openRecordAt 返回在第 index 根以买价开多仓的只读记录。
func openRecordAt(t *testing.T, s *ta.Series, index int) ta.Record {
	t.Helper()
	book := ta.Book{}
	if err := book.Apply(ta.Trade{Index: index, Side: ta.Buy, Price: s.Close().Value(index), Amount: num.Int(2), Cost: num.Int(0)}); err != nil {
		t.Fatalf("写入开仓成交失败：%v", err)
	}
	return book.Record()
}

func TestStopRulesPercentAndAbsolute(t *testing.T) {
	s := riskTestSeries(t, []float64{100, 95, 80})
	record := openRecordAt(t, s, 0)
	closePrice := s.Close()

	lossPercent := closePrice.Stop(ta.Stop{Mode: ta.StopLoss, Distance: num.Int(15), Percent: true})
	if lossPercent(1, record) {
		t.Error("下跌 5% 不应触发 15% 止损")
	}
	if !lossPercent(2, record) {
		t.Error("下跌 20% 应触发 15% 止损")
	}

	gainPercent := closePrice.Stop(ta.Stop{Mode: ta.StopGain, Distance: num.Int(15), Percent: true})
	if gainPercent(1, record) {
		t.Error("下跌时不应触发止盈")
	}

	s2 := riskTestSeries(t, []float64{100, 99, 97.5})
	record2 := openRecordAt(t, s2, 0)
	lossAbsolute := s2.Close().Stop(ta.Stop{Mode: ta.StopLoss, Distance: num.Int(2), Percent: false})
	if lossAbsolute(1, record2) {
		t.Error("下跌 1 不应触发距离开仓价 2 的绝对止损")
	}
	if !lossAbsolute(2, record2) {
		t.Error("下跌 2.5 应触发距离开仓价 2 的绝对止损")
	}

	withoutPosition := closePrice.Stop(ta.Stop{Mode: ta.StopLoss, Distance: num.Int(15), Percent: true})
	if withoutPosition(2, ta.Record{}) {
		t.Error("无持仓时止损规则不应触发")
	}
}

func TestStopRulesGainAndTrailing(t *testing.T) {
	up := riskTestSeries(t, []float64{100, 112, 120})
	record := openRecordAt(t, up, 0)
	gain := up.Close().Stop(ta.Stop{Mode: ta.StopGain, Distance: num.Int(15), Percent: true})
	if gain(1, record) {
		t.Error("上涨 12% 不应触发 15% 止盈")
	}
	if !gain(2, record) {
		t.Error("上涨 20% 应触发 15% 止盈")
	}

	// 价格升至 110 后回撤：15% 跟踪止损的阈值随峰值移动。
	trailingSeries := riskTestSeries(t, []float64{100, 110, 96, 92})
	trailingRecord := openRecordAt(t, trailingSeries, 0)
	trailing := trailingSeries.Close().Stop(ta.Stop{Mode: ta.TrailingLoss, Distance: num.Int(10), Percent: true})
	if trailing(1, trailingRecord) {
		t.Error("创新高时跟踪止损不应触发")
	}
	if !trailing(2, trailingRecord) {
		t.Error("峰值 110 回撤 12.7% 应触发 10% 跟踪止损")
	}
	// 回撤不足阈值时不应触发：峰值 110 回撤至 101（8.2%）仍在阈值内。
	small := riskTestSeries(t, []float64{100, 110, 101})
	smallRecord := openRecordAt(t, small, 0)
	smallTrailing := small.Close().Stop(ta.Stop{Mode: ta.TrailingLoss, Distance: num.Int(10), Percent: true})
	if smallTrailing(2, smallRecord) {
		t.Error("峰值 110 回撤 8.2% 不应触发 10% 跟踪止损")
	}
}

func TestHeldForOpenDurationAndWaitFor(t *testing.T) {
	s := riskTestSeries(t, []float64{100, 101, 102, 103, 104, 105, 106})
	record := openRecordAt(t, s, 1)

	held := ta.HeldFor(4)
	for i := 1; i < 5; i++ {
		if held(i, record) {
			t.Errorf("持仓第 %d 根距开仓不足 4 根，不应触发", i)
		}
	}
	if !held(5, record) {
		t.Error("持仓满 4 根应触发 HeldFor")
	}

	// OpenDuration 指标值为 3 时，持仓时长达到 3 根开始触发。
	duration := s.Constant(num.Int(3)).OpenDuration()
	if duration(3, record) {
		t.Error("持仓经过 2 根未达到 3，不应触发 OpenDuration")
	}
	if !duration(4, record) {
		t.Error("持仓经过 3 根应触发 OpenDuration")
	}

	waitBuy := ta.WaitFor(ta.Buy, 3)
	if waitBuy(3, record) {
		t.Error("开多后第 2 根不应满足 3 根等待")
	}
	if !waitBuy(4, record) {
		t.Error("开多后第 3 根应满足 3 根等待")
	}
	waitSell := ta.WaitFor(ta.Sell, 3)
	if waitSell(6, record) {
		t.Error("持仓方向不匹配时等待规则不应触发")
	}
	if waitBuy(0, ta.Record{}) {
		t.Error("无持仓且无平仓记录时等待规则不应触发")
	}
}

func TestLinearCooldown(t *testing.T) {
	s := riskTestSeries(t, []float64{100, 95, 90, 85, 80, 75})
	book := ta.Book{}
	if err := book.Apply(ta.Trade{Index: 0, Side: ta.Buy, Price: s.Close().Value(0), Amount: num.Int(1), Cost: num.Int(0)}); err != nil {
		t.Fatal(err)
	}
	if err := book.Apply(ta.Trade{Index: 1, Side: ta.Sell, Price: s.Close().Value(1), Amount: num.Int(1), Cost: num.Int(0)}); err != nil {
		t.Fatal(err)
	}
	record := book.Record()
	cooldown := s.Constant(num.Int(3)).Cooldown(nil, nil)

	// 规则返回 true 表示允许交易：亏损平仓后 3 根内禁止，之后解除。
	if cooldown(1, record) {
		t.Error("亏损平仓当根应处于冷却中")
	}
	for i := 1; i < 4; i++ {
		if cooldown(i, record) {
			t.Errorf("亏损平仓后第 %d 根仍应处于冷却中", i-1)
		}
	}
	if !cooldown(4, record) {
		t.Error("冷却期满 3 根后应允许交易")
	}
	if !cooldown(0, ta.Record{}) {
		t.Error("无平仓记录时应允许交易")
	}
}

func TestRiskRewardRule(t *testing.T) {
	s := riskTestSeries(t, []float64{100, 110, 120})
	closePrice := s.Close()
	stop := s.Constant(num.Int(90))
	target := s.Constant(num.Int(130))
	// 现价 100：风险 10、回报 30，盈亏比 3。
	rule := closePrice.RiskReward(stop, target, ta.Buy, num.Int(2))
	if !rule(0) {
		t.Error("盈亏比 3 应满足最低 2 的要求")
	}
	strict := closePrice.RiskReward(stop, target, ta.Buy, num.Int(4))
	if strict(0) {
		t.Error("盈亏比 3 不应满足最低 4 的要求")
	}
	// 现价 120：风险 30、回报 10，盈亏比不足，且现价超出现价范围判断仍成立。
	if rule(2) {
		t.Error("现价 120 的盈亏比不足，不应触发")
	}
	// 现价等于止盈价时不算高于目标，应拒绝。
	atTarget := closePrice.RiskReward(s.Constant(num.Int(90)), s.Constant(num.Int(100)), ta.Buy, num.Int(1))
	if atTarget(0) {
		t.Error("现价等于目标价时不应满足盈亏比")
	}
}
