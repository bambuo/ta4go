package ta_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func researchGrid(mode int) ta.GridSearch[ta.Record] { return crossoverResearch(mode, false) }

func crossoverResearch(mode int, swarm bool) ta.ParameterResearch[ta.Record] {
	g := ta.GridSearch[ta.Record]{
		Domains:        []ta.ParameterDomain{ta.IntegerDomain("fast", 2, 5, 1), ta.IntegerDomain("slow", 3, 9, 2), ta.DecimalDomain("fee", 0, .002, .001), ta.BooleanDomain("short"), ta.CategoricalDomain("a|b", "x=y", "z")},
		MaxEvaluations: 230, TopK: 7,
		Validate: func(p ta.ParameterSet) error {
			if mode == 5 || p.Int("fast") >= p.Int("slow") {
				return errors.New("周期无效")
			}
			return nil
		},
		Build: func(w ta.ResearchWindow, p ta.ParameterSet) (ta.Record, error) {
			x, y := p.Int("fast"), p.Int("slow")
			if mode == 2 && x == 3 && y == 5 || !swarm && mode == 3 && w.Holdout && p.Value("a|b") == "z" {
				return ta.Record{}, errors.New("测试评估失败")
			}
			close := w.Series.Close()
			a, b := close.SMA(x), close.SMA(y)
			side := ta.Buy
			if !swarm && p.Bool("short") {
				side = ta.Sell
			}
			return w.Series.Backtest(ta.Strategy{Entry: a.CrossedUp(b), Exit: a.CrossedDown(b)}, ta.Execution{Side: side, Fee: ta.LinearFee(close.Value(0).FromFloat(p.Float("fee")))})
		},
		Evaluate: func(r ta.Record, w ta.ResearchWindow) (ta.ResearchEvaluation, error) {
			score := r.NetReturn()
			if mode == 1 {
				score = w.Series.Equity(r, ta.EquitySettings{}).MaximumDrawdown().Amount
			}
			return ta.ResearchEvaluation{Score: score}, nil
		},
	}
	if swarm {
		g.Domains = g.Domains[:3]
	}
	switch mode {
	case 0:
		g.HoldoutBars = 12
	case 1:
		g.Minimize = true
		g.MaxEvaluations = 31
	case 2:
		g.HoldoutBars = 12
		g.Normalize = func(_ *ta.Series, v ta.ParameterValue) (ta.ParameterValue, error) {
			if v.Name == "fast" && v.Value == "4" {
				v.Value = "03"
				v.Normalized = true
				v.Note = "修复"
			}
			return v, nil
		}
	case 3:
		g.HoldoutFraction = .25
	case 4:
		g.Target = new(num.Int(102).Div(num.Int(100)))
	}
	return g
}

// 网格研究按计数自洽、排行榜排名、保留集映射与确定性验证。
func TestResearchGridProperties(t *testing.T) {
	for _, data := range []struct {
		name string
		n    int
	}{{"varied", 128}, {"reference", 41}} {
		s, _ := reference(t, data.name, data.n)
		for mode := range 6 {
			report, err := researchGrid(mode).Run(t.Context(), s)
			if err != nil {
				t.Fatalf("%s 模式 %d 搜索失败：%v", data.name, mode, err)
			}
			c := report.Counts
			if report.ObjectiveID == "" || report.Termination == "" {
				t.Fatalf("%s 模式 %d 缺少目标标识或终止原因", data.name, mode)
			}
			if c.Proposed <= 0 || c.Attempted < 0 || c.Cached < 0 || c.Failed < 0 || c.Successful < 0 {
				t.Fatalf("%s 模式 %d 的计数无效：%+v", data.name, mode, c)
			}
			if c.Proposed != c.Rejected+c.Cached+c.Attempted {
				t.Fatalf("%s 模式 %d 的提议计数不守恒：%+v", data.name, mode, c)
			}
			if c.Attempted != c.Successful+c.Failed {
				t.Fatalf("%s 模式 %d 的尝试计数不守恒：%+v", data.name, mode, c)
			}
			if len(report.TrainingLeaderboard) > researchGrid(mode).TopK {
				t.Fatalf("%s 模式 %d 的训练排行榜超出 TopK", data.name, mode)
			}
			seen := map[string]bool{}
			for i, entry := range report.TrainingLeaderboard {
				if entry.ID == "" || seen[entry.ID] {
					t.Fatalf("%s 模式 %d 的排行榜条目标识缺失或重复", data.name, mode)
				}
				seen[entry.ID] = true
				if entry.TrainingRank != i+1 {
					t.Fatalf("%s 模式 %d 第 %d 项的训练排名为 %d", data.name, mode, i, entry.TrainingRank)
				}
				if math.IsInf(entry.TrainingScore.Float64(), 0) {
					t.Fatalf("%s 模式 %d 第 %d 项的训练得分为无穷大", data.name, mode, i)
				}
				if entry.HoldoutRank != 0 {
					if entry.HoldoutRank < 1 || entry.HoldoutRank > len(report.HoldoutLeaderboard) {
						t.Fatalf("%s 模式 %d 第 %d 项的保留集排名越界", data.name, mode, i)
					}
					if report.HoldoutLeaderboard[entry.HoldoutRank-1].ID != entry.ID {
						t.Fatalf("%s 模式 %d 第 %d 项的保留集排名映射不一致", data.name, mode, i)
					}
				} else if !entry.HoldoutScore.IsNaN() || !entry.ScoreDelta.IsNaN() {
					t.Fatalf("%s 模式 %d 第 %d 项无保留集成绩时应为 NaN", data.name, mode, i)
				}
			}
			for i, entry := range report.HoldoutLeaderboard {
				if entry.HoldoutRank != i+1 {
					t.Fatalf("%s 模式 %d 保留集第 %d 项的排名为 %d", data.name, mode, i, entry.HoldoutRank)
				}
			}
			// 复现性。
			again, err := researchGrid(mode).Run(t.Context(), s)
			if err != nil || len(again.TrainingLeaderboard) != len(report.TrainingLeaderboard) {
				t.Fatalf("%s 模式 %d 的搜索不可复现", data.name, mode)
			}
			for i := range report.TrainingLeaderboard {
				if again.TrainingLeaderboard[i].ID != report.TrainingLeaderboard[i].ID {
					t.Fatalf("%s 模式 %d 第 %d 项的排行榜顺序不可复现", data.name, mode, i)
				}
			}
		}
	}
}

func TestResearchCancellation(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r, err := researchGrid(0).Run(ctx, s)
	if err != nil || r.Termination != "CANCELED" || r.Counts.Proposed != 0 {
		t.Fatalf("取消后仍执行了搜索 %v，%v", r.Counts, err)
	}
}

func TestResearchDomainBoundaries(t *testing.T) {
	d := ta.DecimalDomain("价差", 1, 1.0000000000000004, 1e-17)
	if d.Size() != 3 || d.ValueAt(1) != "1.0000000000000002" {
		t.Fatal("未合并相邻的相同浮点数")
	}
	s, _ := reference(t, "reference", 41)
	for _, change := range []func(*ta.GridSearch[ta.Record]){
		func(g *ta.GridSearch[ta.Record]) { g.HoldoutFraction = .2 },
		func(g *ta.GridSearch[ta.Record]) { g.TopK = g.MaxEvaluations },
		func(g *ta.GridSearch[ta.Record]) { g.Domains = append(g.Domains, g.Domains[0]) },
		func(g *ta.GridSearch[ta.Record]) { g.Target = new(num.NaN()) },
		func(g *ta.GridSearch[ta.Record]) { g.HoldoutBars = s.Len() },
	} {
		g := researchGrid(0)
		change(&g)
		if _, err := g.Run(t.Context(), s); err == nil {
			t.Fatal("未拒绝无效搜索配置")
		}
	}
}

func TestResearchScoreDeltaProperties(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	g := ta.GridSearch[num.Num]{
		Domains: []ta.ParameterDomain{ta.IntegerDomain("周期", 1, 1, 1)}, MaxEvaluations: 2, TopK: 1, HoldoutBars: 5,
		Build: func(w ta.ResearchWindow, _ ta.ParameterSet) (num.Num, error) {
			if w.Holdout {
				return parse(t, "110"), nil
			}
			return parse(t, "100"), nil
		},
		Evaluate: func(score num.Num, _ ta.ResearchWindow) (ta.ResearchEvaluation, error) {
			return ta.ResearchEvaluation{Score: score}, nil
		},
	}
	result, err := g.Run(t.Context(), s)
	if err != nil || len(result.HoldoutLeaderboard) != 1 {
		t.Fatal("保留集评估失败", err)
	}
	entry := result.HoldoutLeaderboard[0]
	if math.Abs(entry.ScoreDelta.Float64()-10) > 1e-9 {
		t.Fatalf("保留集差值为 %s，应为 10（保留集减去训练得分）", entry.ScoreDelta.String())
	}
	if math.Abs(entry.HoldoutScore.Float64()-110) > 1e-9 || math.Abs(entry.TrainingScore.Float64()-100) > 1e-9 {
		t.Fatalf("训练/保留集得分应为 100/110，实际 %s/%s",
			entry.TrainingScore.String(), entry.HoldoutScore.String())
	}
}
