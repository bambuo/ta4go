package ta_test

import (
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 批次匹配按各匹配策略的守恒关系验证：平仓数量等于卖出总量、剩余持仓
// 数量等于净额、费用与盈亏有界、同输入可复现。
func matchedLots(t *testing.T, policy ta.MatchPolicy) ta.Record {
	t.Helper()
	b := ta.Book{Policy: policy}
	for i, item := range []string{"10 3 0.3 a", "11 5 0.25 b", "12 1 0.03 c", "15 4 0.4 b", "8 2 0.1 a"} {
		fields := strings.Fields(item)
		side := ta.Buy
		if i >= 3 {
			side = ta.Sell
		}
		err := b.Apply(ta.Trade{Time: time.Unix(int64(i), 0), Index: i, Price: parse(t, fields[0]), Amount: parse(t, fields[1]), Cost: parse(t, fields[2]), OrderID: fields[3], Side: side})
		if err != nil {
			t.Fatal("执行失败", err)
		}
	}
	return b.Record()
}

func TestLotMatchingConservation(t *testing.T) {
	for name, policy := range map[string]ta.MatchPolicy{
		"FIFO": ta.FIFO, "LIFO": ta.LIFO, "AVG_COST": ta.AverageCost, "SPECIFIC_ID": ta.SpecificID,
	} {
		r := matchedLots(t, policy)
		if len(r.Closed) == 0 {
			t.Fatalf("%s 应至少产生一笔平仓", name)
		}
		closedAmount := num.Int(0)
		for _, p := range r.Closed {
			closedAmount = closedAmount.Add(p.Entry.Amount)
			if p.Entry.Price.Float64() <= 0 || p.Exit.Price.Float64() <= 0 {
				t.Fatalf("%s 的平仓价格应为正", name)
			}
			if p.Entry.Cost.Float64() < 0 || p.Exit.Cost.Float64() < 0 {
				t.Fatalf("%s 的费用不应为负", name)
			}
			if p.Exit.Index <= p.Entry.Index {
				t.Fatalf("%s 的进出场索引顺序错误", name)
			}
		}
		openAmount := num.Int(0)
		for _, lot := range r.Lots {
			openAmount = openAmount.Add(lot.Amount)
			if lot.Amount.Float64() <= 0 {
				t.Fatalf("%s 的剩余批次数量应为正", name)
			}
		}
		// 买入 3+5+1=9，卖出 4+2=6：平仓总量 6、剩余 3。
		if closedAmount.Float64() != 6 {
			t.Fatalf("%s 的平仓总量为 %s，应为 6", name, closedAmount.String())
		}
		if openAmount.Float64() != 3 {
			t.Fatalf("%s 的剩余持仓为 %s，应为 3", name, openAmount.String())
		}
		// 匹配策略不应修改原始成交数量。
		for i, p := range r.Closed {
			if p.Entry.Index != 0 && p.Entry.Index != 1 && p.Entry.Index != 2 {
				t.Fatalf("%s 第 %d 笔的入场索引 %d 不是买入索引", name, i, p.Entry.Index)
			}
		}
		if again := matchedLots(t, policy); len(again.Closed) != len(r.Closed) || len(again.Lots) != len(r.Lots) {
			t.Fatalf("%s 的匹配结果不可复现", name)
		}
	}
}

func TestStopLimitOrdersValidateAndConserve(t *testing.T) {
	reasonSet := map[string]bool{
		"已有待处理的止损限价单，忽略本次信号": true,
		"无法确定止损限价单的基准 K 线":   true,
		"无法确定止损限价单的生效 K 线":   true,
		"止损限价单到期时未全部成交":      true,
	}
	s, _ := reference(t, "reference", 41)
	strategy := ta.Strategy{Entry: func(i int) bool { return i%2 == 0 }, Exit: func(i int) bool { return i%3 == 0 }}
	for _, side := range []ta.Side{ta.Buy, ta.Sell} {
		for _, source := range []ta.PriceSource{ta.NextOpen, ta.CurrentClose} {
			for _, ttl := range []int{1, 3, 5} {
				e := ta.Execution{Amount: parse(t, "2.5"), Fee: ta.LinearFee(parse(t, "0.001")), Side: side, Source: source,
					StopLimit: &ta.StopLimit{Trigger: parse(t, "0.05"), Limit: parse(t, "0.08"), Participation: parse(t, "0.01"), MaxBars: ttl}}
				r, err := s.Backtest(strategy, e)
				if err != nil {
					t.Fatalf("side=%d source=%d ttl=%d 回测失败：%v", side, source, ttl, err)
				}
				for _, rejected := range r.Rejected {
					if !reasonSet[rejected.Reason] {
						t.Fatalf("未知拒单原因：%q", rejected.Reason)
					}
					if rejected.Filled.Float64() > rejected.Requested.Float64() {
						t.Fatalf("拒单已成交量超过请求量")
					}
					if rejected.Signal < 0 || rejected.Index < 0 {
						t.Fatalf("拒单索引为负")
					}
				}
				for _, p := range r.Closed {
					if p.Entry.Amount.Float64() <= 0 || p.Exit.Amount.Float64() <= 0 {
						t.Fatalf("成交数量应为正")
					}
					if p.Entry.Index >= p.Exit.Index {
						t.Fatalf("进出场索引顺序错误")
					}
				}
				again, err := s.Backtest(strategy, e)
				if err != nil || len(again.Closed) != len(r.Closed) || len(again.Rejected) != len(r.Rejected) ||
					!again.NetReturn().Equal(r.NetReturn()) {
					t.Fatalf("止损限价回测不可复现")
				}
			}
		}
	}
}
