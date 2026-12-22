package ta_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/biuware/ta4go"
)

func searchConfig(mode int, swarm bool) ta.ParameterResearch[ta.Record] {
	g := crossoverResearch(mode, swarm)
	g.MaxEvaluations = 43
	g.Plan.Seed = int64(-337 + mode*217)
	if mode == 0 || mode == 5 {
		g.Plan.MaxIterations = 4
	}
	if mode == 3 {
		g.Plan.NoImprovementIterations = 2
	}
	if swarm {
		g.Plan.Swarm = &ta.SwarmSettings{SwarmSize: 9, InertiaWeight: .65, CognitiveWeight: 1.3, SocialWeight: 1.7, VelocityClampFactor: .3}
		switch mode {
		case 7:
			g.MaxEvaluations = 70
			g.Plan.Swarm = new(ta.DefaultSwarmSettings())
		case 8:
			g.MaxEvaluations = 30
			g.Plan.Swarm = &ta.SwarmSettings{SwarmSize: 6, VelocityClampFactor: 1}
		}
	} else {
		g.Plan.Genetic = &ta.GeneticSettings{PopulationSize: 9, ElitismCount: 2, TournamentSize: 3, CrossoverRate: .8, MutationRate: .15}
		switch mode {
		case 6:
			g.MaxEvaluations = 240
		case 7:
			g.MaxEvaluations = 70
			g.Plan.Genetic = new(ta.DefaultGeneticSettings())
		case 8:
			g.MaxEvaluations = 24
			g.Plan.Genetic = &ta.GeneticSettings{PopulationSize: 6, TournamentSize: 4}
		}
	}
	return g
}

// 随机搜索按预算约束、计数守恒、排行榜完备与同种子可复现验证。
func TestSearchProperties(t *testing.T) {
	for _, data := range []struct {
		name string
		n    int
	}{{"varied", 128}, {"reference", 41}} {
		s, _ := reference(t, data.name, data.n)
		for _, swarm := range []bool{false, true} {
			kind := "遗传"
			if swarm {
				kind = "粒子群"
			}
			for mode := range 9 {
				g := searchConfig(mode, swarm)
				normalizer := g.Normalize
				var trace []string
				g.Normalize = func(s *ta.Series, v ta.ParameterValue) (ta.ParameterValue, error) {
					trace = append(trace, v.Value)
					if normalizer != nil {
						return normalizer(s, v)
					}
					return v, nil
				}
				report, err := g.Run(t.Context(), s)
				if err != nil {
					t.Fatalf("%s/%s/%d 搜索失败：%v", data.name, kind, mode, err)
				}
				if len(trace) == 0 {
					t.Fatalf("%s/%s/%d 应至少提议一次参数", data.name, kind, mode)
				}
				if report.Counts.Proposed*len(g.Domains) != len(trace) {
					t.Fatalf("%s/%s/%d 的参数提议数 %d 与提议计数 %d 不一致",
						data.name, kind, mode, len(trace), report.Counts.Proposed)
				}
				c := report.Counts
				if c.Proposed != c.Rejected+c.Cached+c.Attempted ||
					c.Attempted != c.Successful+c.Failed {
					t.Fatalf("%s/%s/%d 的计数不守恒：%+v", data.name, kind, mode, c)
				}
				if report.ObjectiveID == "" || report.Termination == "" {
					t.Fatalf("%s/%s/%d 缺少目标标识或终止原因", data.name, kind, mode)
				}
				if c.Successful > 0 && (len(report.TrainingLeaderboard) == 0 || len(report.TrainingLeaderboard) > g.TopK) {
					t.Fatalf("%s/%s/%d 的排行榜长度 %d 超界", data.name, kind, mode, len(report.TrainingLeaderboard))
				}
				for i, entry := range report.TrainingLeaderboard {
					if entry.TrainingRank != i+1 || math.IsInf(entry.TrainingScore.Float64(), 0) {
						t.Fatalf("%s/%s/%d 第 %d 项的排名或得分为无穷大", data.name, kind, mode, i)
					}
				}
				// 同种子重建的搜索应给出相同的参数提议序列与排行榜。
				again := searchConfig(mode, swarm)
				var againTrace []string
				againNormalizer := again.Normalize
				again.Normalize = func(s *ta.Series, v ta.ParameterValue) (ta.ParameterValue, error) {
					againTrace = append(againTrace, v.Value)
					if againNormalizer != nil {
						return againNormalizer(s, v)
					}
					return v, nil
				}
				againReport, err := again.Run(t.Context(), s)
				if err != nil || len(againTrace) != len(trace) {
					t.Fatalf("%s/%s/%d 的搜索不可复现", data.name, kind, mode)
				}
				for i := range trace {
					if trace[i] != againTrace[i] {
						t.Fatalf("%s/%s/%d 第 %d 次参数提议不可复现：%s vs %s",
							data.name, kind, mode, i, trace[i], againTrace[i])
					}
				}
				if len(againReport.TrainingLeaderboard) != len(report.TrainingLeaderboard) {
					t.Fatalf("%s/%s/%d 的排行榜长度不可复现", data.name, kind, mode)
				}
				for i := range report.TrainingLeaderboard {
					if againReport.TrainingLeaderboard[i].ID != report.TrainingLeaderboard[i].ID {
						t.Fatalf("%s/%s/%d 的排行榜顺序不可复现", data.name, kind, mode)
					}
				}
			}
		}
	}
}

func TestSearchInvalidPlans(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	for _, plan := range []ta.SearchPlan{
		{Seed: 1}, {MaxIterations: -1}, {NoImprovementIterations: -1},
		{Swarm: new(ta.DefaultSwarmSettings()), Genetic: new(ta.DefaultGeneticSettings())},
		{Genetic: &ta.GeneticSettings{PopulationSize: 2, TournamentSize: 3}},
		{Genetic: &ta.GeneticSettings{PopulationSize: 2, TournamentSize: 2, CrossoverRate: math.NaN()}},
		{Swarm: &ta.SwarmSettings{SwarmSize: 2, VelocityClampFactor: math.Inf(1)}},
		{Swarm: &ta.SwarmSettings{SwarmSize: 2, VelocityClampFactor: .2, InertiaWeight: -1}},
	} {
		g := searchConfig(0, true)
		g.Plan = plan
		if _, err := g.Run(t.Context(), s); err == nil {
			t.Fatalf("未拒绝无效计划 %+v", plan)
		}
	}
	g := searchConfig(0, true)
	g.Domains = append(g.Domains, ta.BooleanDomain("方向"))
	if _, err := g.Run(t.Context(), s); err == nil {
		t.Fatal("粒子群不应接受布尔参数")
	}
}

func TestSearchBoundaryDomains(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	for mode := range 5 {
		var trace []string
		g := ta.ParameterResearch[ta.ParameterSet]{
			TopK: 1, MaxEvaluations: 46,
			Plan: ta.SearchPlan{MaxIterations: 8},
			Normalize: func(_ *ta.Series, v ta.ParameterValue) (ta.ParameterValue, error) {
				trace = append(trace, v.Value)
				if mode == 1 && v.Name == "x" {
					v.Value = "1"
					v.Normalized = true
				}
				return v, nil
			},
			Build: func(_ ta.ResearchWindow, p ta.ParameterSet) (ta.ParameterSet, error) { return p, nil },
			Evaluate: func(p ta.ParameterSet, _ ta.ResearchWindow) (ta.ResearchEvaluation, error) {
				return ta.ResearchEvaluation{Score: parse(t, p.Value("x")).Add(parse(t, p.Value("y")))}, nil
			},
		}
		switch mode {
		case 0:
			g.Domains = []ta.ParameterDomain{ta.IntegerDomain("x", 0, 1500000000, 1), ta.IntegerDomain("y", 1, 4, 1)}
		case 1:
			g.Domains = []ta.ParameterDomain{ta.IntegerDomain("x", 0, 199, 1), ta.IntegerDomain("y", 0, 1, 1)}
		case 2:
			g.Domains = []ta.ParameterDomain{ta.DecimalDomain("x", 1, 1.0000000000000004, 1e-17), ta.IntegerDomain("y", -3, 4, 2)}
		case 3:
			g.Domains = []ta.ParameterDomain{ta.IntegerDomain("x", 0, 0, 1), ta.DecimalDomain("y", .001, .005, .001)}
		case 4:
			g.Domains = []ta.ParameterDomain{ta.IntegerDomain("x", -10, 11, 3), ta.DecimalDomain("y", .001, .024, .003)}
		}
		if mode < 2 {
			g.Plan.Seed = -9000000000000
			g.Plan.Genetic = &ta.GeneticSettings{PopulationSize: 8, ElitismCount: 3, TournamentSize: 5, CrossoverRate: .9, MutationRate: .4}
		} else {
			g.Plan.Seed = 42
			g.Plan.Swarm = &ta.SwarmSettings{SwarmSize: 4, InertiaWeight: .8, CognitiveWeight: 1, SocialWeight: 1, VelocityClampFactor: .5}
		}
		report, err := g.Run(t.Context(), s)
		if err != nil || len(report.TrainingLeaderboard) != 1 {
			t.Fatalf("模式 %d 边界搜索失败：%v", mode, err)
		}
		if len(trace) == 0 {
			t.Fatalf("模式 %d 应至少提议一次参数", mode)
		}
		if report.Counts.Proposed*len(g.Domains) != len(trace) {
			t.Fatalf("模式 %d 的提议计数与参数轨迹不一致", mode)
		}
		best := report.TrainingLeaderboard[0]
		if best.ID == "" || report.ObjectiveID == "" || report.Termination == "" {
			t.Fatalf("模式 %d 的结果缺少标识或终止原因", mode)
		}
		if math.IsInf(best.TrainingScore.Float64(), 0) || math.IsNaN(best.TrainingScore.Float64()) {
			t.Fatalf("模式 %d 的最佳得分为非有限值", mode)
		}
		// 复现性。
		againTrace := []string{}
		g.Normalize = func(_ *ta.Series, v ta.ParameterValue) (ta.ParameterValue, error) {
			againTrace = append(againTrace, v.Value)
			if mode == 1 && v.Name == "x" {
				v.Value = "1"
				v.Normalized = true
			}
			return v, nil
		}
		again, err := g.Run(t.Context(), s)
		if err != nil || len(again.TrainingLeaderboard) != 1 || strings.Join(againTrace, ";") != strings.Join(trace, ";") ||
			again.TrainingLeaderboard[0].ID != best.ID {
			t.Fatalf("模式 %d 的边界搜索不可复现", mode)
		}
		_ = fmt.Sprint
	}
}
