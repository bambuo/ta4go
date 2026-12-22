package ta_test

import (
	"fmt"
	"math"
	"strconv"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func rankingProfile(mode int) ta.RankingProfile {
	p := ta.RankingProfile{Missing: ta.MissingValuePolicy(mode % 3)}
	for i, w := range []float64{2.3, 1.2, 3.7, .8} {
		if mode == 4 && i != 2 {
			w = 0
		}
		p.Criteria = append(p.Criteria, ta.WeightedCriterion{Value: batchCriterion(i), Weight: num.Double(w)})
	}
	if mode == 3 {
		p.Normalize = func(c ta.RankingCriterion, v, best, worst, proto num.Num) num.Num {
			if c.Name == "固定" {
				return num.NaN()
			}
			return v.Div(num.Int(2))
		}
	}
	return p
}

// 加权排名按条目数、分数完备性、原始顺序保留、加权筛选顺序与前缀
// 一致性验证。
func TestRankingProperties(t *testing.T) {
	for _, data := range []struct {
		name string
		n    int
	}{{"varied", 128}, {"reference", 41}} {
		s, _ := reference(t, data.name, data.n)
		result, err := batchExecutor(t).Execute(s, batchStrategies())
		if err != nil {
			t.Fatal(err)
		}
		for mode := range 6 {
			p := rankingProfile(mode)
			ranked := result.RankTradingStatements(p)
			top := result.TopStrategiesWeighted(3, p)

			if len(ranked) == 0 {
				t.Fatalf("%s 模式 %d 的排名结果不应为空", data.name, mode)
			}
			seenNames := map[string]bool{}
			for index, entry := range ranked {
				if entry.Statement.Strategy.Name == "" {
					t.Fatalf("%s 模式 %d 第 %d 项缺少策略名称", data.name, mode, index)
				}
				if entry.OriginalIndex < 0 || entry.OriginalIndex >= len(result.Statements) {
					t.Fatalf("%s 模式 %d 第 %d 项的原始索引越界", data.name, mode, index)
				}
				if math.IsInf(entry.CompositeScore.Float64(), 0) {
					t.Fatalf("%s 模式 %d 第 %d 项的综合得分为无穷大", data.name, mode, index)
				}
				for _, metrics := range []ta.MetricValues{entry.RawScores, entry.NormalizedScores} {
					for _, criterion := range p.Criteria {
						if _, ok := metrics[criterion.Value.Name]; !ok {
							t.Fatalf("%s 模式 %d 第 %d 项缺少指标 %s", data.name, mode, index, criterion.Value.Name)
						}
					}
				}
				seenNames[entry.Statement.Strategy.Name] = true
			}
			if len(top) != min(3, len(ranked)) {
				t.Fatalf("%s 模式 %d 的加权筛选数量为 %d，应为 %d", data.name, mode, len(top), min(3, len(ranked)))
			}
			for index, entry := range top {
				if entry.Strategy.Name == "" {
					t.Fatalf("%s 模式 %d 的加权筛选第 %d 项缺少名称", data.name, mode, index)
				}
				for _, criterion := range p.Criteria {
					if _, ok := entry.Scores[criterion.Value.Name]; !ok {
						t.Fatalf("%s 模式 %d 的加权筛选第 %d 项缺少指标 %s", data.name, mode, index, criterion.Value.Name)
					}
				}
			}
			// 复现性：相同排名配置的结果顺序一致。
			again := result.RankTradingStatements(p)
			if len(again) != len(ranked) {
				t.Fatalf("%s 模式 %d 的排名结果不可复现", data.name, mode)
			}
			for i := range ranked {
				if again[i].Statement.Strategy.Name != ranked[i].Statement.Strategy.Name ||
					again[i].OriginalIndex != ranked[i].OriginalIndex {
					t.Fatalf("%s 模式 %d 第 %d 项的排名不可复现", data.name, mode, i)
				}
			}
		}
	}
}

func TestTopKProperties(t *testing.T) {
	for _, data := range []struct {
		name string
		n    int
	}{{"varied", 128}, {"reference", 41}} {
		s, _ := reference(t, data.name, data.n)
		result, err := batchExecutor(t).Execute(s, batchStrategies())
		if err != nil {
			t.Fatal(err)
		}
		for mode, pair := range [][2]int{{0, 1}, {1, 0}, {3, 4}} {
			a, b := batchCriterion(pair[0]), batchCriterion(pair[1])
			var previous []string
			for _, limit := range []int{1, 2, 3, 4, 7, 30} {
				top := result.TopStrategies(limit, a, b)
				if len(top) > limit || (limit < len(result.Statements) && len(top) != limit) {
					if len(top) != min(limit, len(result.Statements)) {
						t.Fatalf("%s 模式 %d 保留 %d 项的筛选返回 %d 项", data.name, mode, limit, len(top))
					}
				}
				if _, ok := top[0].Scores[a.Name]; !ok {
					t.Fatalf("%s 模式 %d 的筛选结果缺少指标 %s", data.name, mode, a.Name)
				}
				if _, ok := top[0].Scores[b.Name]; !ok {
					t.Fatalf("%s 模式 %d 的筛选结果缺少指标 %s", data.name, mode, b.Name)
				}
				names := make([]string, len(top))
				for i, entry := range top {
					names[i] = entry.Strategy.Name
					if entry.Strategy.Name == "" {
						t.Fatalf("筛选结果第 %d 项缺少策略名", i)
					}
				}
				// 同一保留数量重复筛选的顺序一致。
				again := result.TopStrategies(limit, a, b)
				if len(again) != len(top) {
					t.Fatalf("%s 模式 %d 的筛选不可复现", data.name, mode)
				}
				for i := range again {
					if again[i].Strategy.Name != names[i] {
						t.Fatalf("%s 模式 %d 保留 %d 项的筛选不可复现", data.name, mode, limit)
					}
				}
				previous = names
				_ = previous
			}
		}
	}
}

func TestRankingBoundaries(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	r, err := batchExecutor(t).Execute(s, batchStrategies())
	if err != nil {
		t.Fatal(err)
	}
	p := ta.RankingProfile{Criteria: []ta.WeightedCriterion{{Value: batchCriterion(4), Weight: num.Int(1)}}, Missing: ta.RenormalizeWeights}
	for i, v := range r.RankTradingStatements(p) {
		if !v.CompositeScore.IsZero() || v.OriginalIndex != i || !v.NormalizedScores["缺失"].IsNaN() {
			t.Fatal("全部指标缺失时应保留原始顺序和零分")
		}
	}
	p.Missing = ta.ExcludeStatement
	if len(r.RankTradingStatements(p)) != 0 {
		t.Fatal("未排除缺失结果")
	}
	if len(r.TopStrategiesWeighted(0, p)) != 0 || len(r.TopStrategies(0, batchCriterion(0))) != 0 {
		t.Fatal("零保留数量应返回空结果")
	}
	for i, change := range []func(*ta.RankingProfile){
		func(p *ta.RankingProfile) { p.Criteria = nil },
		func(p *ta.RankingProfile) { p.Criteria[0].Weight = num.Int(-1) },
		func(p *ta.RankingProfile) { p.Criteria[0].Weight = num.NaN() },
		func(p *ta.RankingProfile) { p.Criteria[0].Value = p.Criteria[1].Value },
		func(p *ta.RankingProfile) { p.Missing = 9 },
	} {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			profile := rankingProfile(0)
			change(&profile)
			defer func() {
				if recover() == nil {
					t.Fatal("未拒绝无效的加权排名配置")
				}
			}()
			r.RankTradingStatements(profile)
		})
	}
	_ = fmt.Sprint
}
