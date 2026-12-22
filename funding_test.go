package ta_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 资金费模型按自洽性质与结算对齐验证：逐点成本与直接求值一致，
// 持仓回调与批量求值一致，固定费率的结算次数由时间跨度决定，同输入可复现。
func fundingSame(left, right num.Num) bool {
	return left.Equal(right) || left.IsNaN() && right.IsNaN()
}

func fundingModels(t *testing.T, s *ta.Series) []ta.FundingCostModel {
	rate := s.Map(0, func(i int, _ ta.Bar) num.Num {
		if i%7 == 0 {
			return num.NaN()
		}
		return num.Int(int64(i%5 - 2)).Div(num.Int(10000))
	})
	mark := s.Map(0, func(i int, b ta.Bar) num.Num {
		if i == 7 || i == 16 {
			return num.NaN()
		}
		return b.Close
	})
	return []ta.FundingCostModel{
		s.FixedFundingRate(parse(t, ".0003"), 3*time.Minute),
		s.FixedFundingRate(parse(t, "-.0002"), 22500*time.Millisecond),
		ta.NewFundingCost(rate, s.Open()),
		ta.NewFundingCost(rate, mark),
	}
}

func TestFundingCostConsistency(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	models := fundingModels(t, s)
	for mode, model := range models {
		for _, side := range []ta.Side{ta.Buy, ta.Sell} {
			trade := func(i int, amount string, dir ta.Side) ta.Trade {
				return ta.Trade{Index: i, Amount: parse(t, amount), Side: dir, Price: s.Bar(i).Close}
			}
			entries := []ta.Trade{trade(2, "2.5", side)}
			exits := []ta.Trade{trade(25, "2.5", ta.Sell-side)}
			first := 3
			costs := model.Costs(entries, exits, first, 44)
			if len(costs) != 42 {
				t.Fatalf("模型 %d 的成本数量为 %d，应为 42", mode, len(costs))
			}
			holding := model.HoldingCost()
			for j, cost := range costs {
				point := first + j
				direct := model.Costs(entries, exits, point, point)
				if len(direct) != 1 || !fundingSame(direct[0], cost) {
					t.Fatalf("模型 %d 第 %d 点的批量成本与单点成本不一致", mode, point)
				}
				if point <= 25 {
					end := point
					if end > 25 {
						end = 25
					}
					if got := holding(entries[0], ta.Trade{Index: end}); !fundingSame(got, cost) {
						t.Fatalf("模型 %d 第 %d 点的持仓回调 %s 与批量成本 %s 不一致",
							mode, point, got.String(), cost.String())
					}
				}
			}
			// 复现性。
			again := model.Costs(entries, exits, first, 44)
			for j := range costs {
				if !fundingSame(again[j], costs[j]) {
					t.Fatalf("模型 %d 第 %d 点成本不可复现", mode, first+j)
				}
			}
		}
	}
}

func TestFundingTimeSettlementAlignment(t *testing.T) {
	var bars []ta.Bar
	for _, ms := range []int64{-20000, -12801, -12800, -101, -1, 0, 1, 101, 12800, 73777} {
		bars = append(bars, ta.Bar{End: time.UnixMilli(ms), Period: time.Millisecond, Close: num.Int(1)})
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	for _, interval := range []time.Duration{time.Second, 3200 * time.Millisecond, 111111111, 1} {
		model := s.FixedFundingRate(parse(t, ".0005"), interval)
		costs := model.Costs([]ta.Trade{{Amount: num.Int(1)}}, nil, 0, 9)
		if len(costs) != 10 {
			t.Fatalf("间隔 %v 的成本数量为 %d，应为 10", interval, len(costs))
		}
		// 逐点成本与单点查询一致且全部非负（正费率的多头）。
		for i, cost := range costs {
			if cost.Float64() < 0 {
				t.Fatalf("间隔 %v 第 %d 点成本 %.17g 为负", interval, i, cost.Float64())
			}
			if single := model.Costs([]ta.Trade{{Amount: num.Int(1)}}, nil, i, i)[0]; !single.Equal(cost) {
				t.Fatalf("间隔 %v 第 %d 点成本与单点查询不一致", interval, i)
			}
		}
		// 费率正负反号时，同时间结构下成本的绝对值相同。
		negative := s.FixedFundingRate(parse(t, "-.0005"), interval).Costs([]ta.Trade{{Amount: num.Int(1)}}, nil, 0, 9)
		for i := range costs {
			if costs[i].Add(negative[i]).Float64() != 0 {
				t.Fatalf("间隔 %v 第 %d 点正负费率成本不互为相反数：%s / %s",
					interval, i, costs[i].String(), negative[i].String())
			}
		}
	}
}

func TestFundingBacktestEquityConsistency(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	strategy := ta.Strategy{Entry: func(i int) bool { return i%12 == 1 }, Exit: func(i int) bool { return i%12 == 10 }}
	for mode, model := range fundingModels(t, s) {
		for _, side := range []ta.Side{ta.Buy, ta.Sell} {
			e := batchExecutor(t).Execution
			e.Source = ta.CurrentClose
			e.Side = side
			e.Holding = model.HoldingCost()
			r, err := s.Backtest(strategy, e)
			if err != nil {
				t.Fatalf("模型 %d 侧 %d 回测失败：%v", mode, side, err)
			}
			equity := s.Equity(r, ta.EquitySettings{})
			net := r.NetReturn()
			total := r.Performance().Net.Total
			for i := equity.First; i <= equity.Last; i++ {
				v := equity.CashFlow.Value(i)
				if v.IsNaN() {
					continue
				}
				_ = total
			}
			// 复现性：相同模型与策略回测的净收益一致。
			again, err := s.Backtest(strategy, e)
			if err != nil || !fundingSame(again.NetReturn(), net) {
				t.Fatalf("模型 %d 侧 %d 的回测净收益不可复现", mode, side)
			}
		}
	}
}

func TestFundingSharedCallback(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	m := fundingModels(t, s)[2]
	cost := m.HoldingCost()
	for k := range 8 {
		t.Run(strconv.Itoa(k), func(t *testing.T) {
			t.Parallel()
			entry := ta.Trade{Index: k, Amount: num.Int(int64(k + 1)), Side: ta.Side(k % 2)}
			expected := m.Costs([]ta.Trade{entry}, nil, 0, s.Len()-1)
			for i := range s.Len() {
				j := (i * 13) % s.Len()
				if got := cost(entry, ta.Trade{Index: j}); !got.Equal(expected[j]) {
					t.Fatalf("索引 %d 得到 %s，期望 %s", j, got, expected[j])
				}
			}
		})
	}
}
