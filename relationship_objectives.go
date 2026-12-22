package ta

import (
	"errors"
	"fmt"

	"github.com/biuware/ta4go/num"
)

type ResearchObjective[T any] func(T, ResearchWindow) (ResearchEvaluation, error)

func relationship[T any](evaluate func(T, *Series) ResearchEvaluation) ResearchObjective[T] {
	return func(candidate T, w ResearchWindow) (out ResearchEvaluation, err error) {
		defer func() {
			if v := recover(); v != nil {
				err = fmt.Errorf("评估序列关系失败，%v", v)
			}
		}()
		if w.Series == nil || w.Series.Len() == 0 {
			return out, errors.New("研究窗口缺少行情")
		}
		out = evaluate(candidate, w.Series)
		if !finiteScore(out.Score) {
			return ResearchEvaluation{}, errors.New("研究窗口内的目标分数未定义")
		}
		for k, v := range out.Metrics {
			if !finiteScore(v) {
				delete(out.Metrics, k)
			}
		}
		return out, nil
	}
}

// EventF1Objective 对窗口末尾的事件执行一对一匹配，提前和滞后共用相同容差。
func EventF1Objective(reference func(*Series) Values[bool], n, tolerance int) ResearchObjective[Values[bool]] {
	if reference == nil || n <= 0 || tolerance < 0 {
		panic("事件同步目标配置无效")
	}
	return relationship(func(x Values[bool], s *Series) ResearchEvaluation {
		y := reference(s)
		if x.series != s || y.series != s || s.Len()-n < max(x.unstable, y.unstable) {
			panic("事件窗口不足或行情来源不一致")
		}
		r := SynchronizeEvents(x, y, s.Len()-n, s.Len()-1, tolerance, tolerance)
		return ResearchEvaluation{r.F1, MetricValues{"precision": r.Precision, "recall": r.Recall}}
	})
}

// LeadLagObjective 要求所有候选滞后都可计算，得分取最大绝对相关性并另存有符号的相关系数。
func LeadLagObjective(reference func(*Series) Indicator, n, low, high int) ResearchObjective[Indicator] {
	if reference == nil || n < 2 || low > high {
		panic("滞后相关目标配置无效")
	}
	return relationship(func(x Indicator, s *Series) ResearchEvaluation {
		y := reference(s)
		warm := lagWarmup(x, y, n, low, high)
		if x.series != s || s.Len() <= warm || high-low >= 1000000 {
			panic("滞后窗口不足、候选过多或行情来源不一致")
		}
		l := LeadLag{first: x, second: y, period: n, lower: low, upper: high, policy: MaximumAbsoluteCorrelation}
		profile := l.scan(s.Len()-1, true)
		for _, p := range profile.Points {
			if !finiteScore(p.Correlation) {
				panic("存在未定义的滞后相关系数")
			}
		}
		p := profile.Selected
		return ResearchEvaluation{p.Correlation.Abs(), MetricValues{"selectedCorrelation": p.Correlation, "selectedLag": num.Int(int64(p.Lag)), "sampleCount": num.Int(int64(p.SampleCount))}}
	})
}

// DTWObjective 只计算最后一个完整窗口的距离，通常配合最小化目标使用。
func DTWObjective(reference func(*Series) Indicator, n int, cfg DTWConfig) ResearchObjective[Indicator] {
	if reference == nil || n < 2 {
		panic("动态时间规整目标配置无效")
	}
	distance := cfg.distance(n)
	return relationship(func(x Indicator, s *Series) ResearchEvaluation {
		y := reference(s)
		start := s.Len() - n
		if x.series != s || y.series != s || start < max(x.unstable, y.unstable) {
			panic("动态时间规整窗口不足或行情来源不一致")
		}
		a, b := x.values[start:], y.values[start:]
		if !finitePair(a, b) {
			panic("动态时间规整输入存在非有限值")
		}
		return ResearchEvaluation{Score: distance(a, b)}
	})
}

// EventInformationObjective 可用原始或归一化互信息排名，附加指标只保留有限值。
func EventInformationObjective(target func(*Series) Values[bool], cfg EventInformationConfig, normalized bool) ResearchObjective[Indicator] {
	if target == nil || cfg.validate() != nil {
		panic("事件互信息目标配置无效")
	}
	return relationship(func(x Indicator, s *Series) ResearchEvaluation {
		r, err := x.EventMutualInformation(target(s), 0, s.Len()-1, cfg)
		if err != nil {
			panic(err)
		}
		score := r.MutualInformationNats
		if normalized {
			score = r.NormalizedMutualInformation
		}
		return ResearchEvaluation{score, MetricValues{"mutualInformationNats": r.MutualInformationNats, "normalizedMutualInformation": r.NormalizedMutualInformation, "targetEntropyNats": r.TargetEntropyNats, "sampleCount": num.Int(int64(r.SampleCount)), "positiveTargetRate": r.PositiveTargetRate}}
	})
}
