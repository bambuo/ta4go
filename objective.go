package ta

import (
	"maps"
	"math"
	"slices"

	"github.com/biuware/ta4go/num"
)

type WeightedValue[T any] struct {
	Value  T
	Weight num.Num
}

func weightedNumber(proto, v num.Num) num.Num {
	if v.IsNaN() {
		return v
	}
	if v.IsDouble() && math.IsInf(v.Float64(), 0) {
		panic("加权项不能为无穷大")
	}
	if proto.IsDouble() {
		f := v.Float64()
		if math.IsInf(f, 0) || f == 0 && !v.IsZero() {
			panic("加权项超出双精度范围")
		}
		return num.Double(f)
	}
	return v.WithPrecision(proto.Precision())
}

// NormalizeWeights 按输入顺序归一化，允许负权重，但权重总和不能为零。
func NormalizeWeights[T any](values []WeightedValue[T], proto num.Num) []WeightedValue[T] {
	out := slices.Clone(values)
	total := proto.FromFloat(0)
	for i, v := range out {
		out[i].Weight = weightedNumber(proto, v.Weight)
		total = total.Add(out[i].Weight)
	}
	if total.IsZero() || total.IsNaN() {
		panic("权重总和无效")
	}
	for i, v := range out {
		out[i].Weight = v.Weight.Div(total)
	}
	return out
}

func WeightedSum[T any](values []WeightedValue[T], resolve func(T) num.Num, proto num.Num) num.Num {
	sum := proto.FromFloat(0)
	for _, item := range values {
		w := weightedNumber(proto, item.Weight)
		if w.IsNaN() {
			panic("权重必须为有限数值")
		}
		v := weightedNumber(proto, resolve(item.Value))
		if !v.IsNaN() {
			sum = sum.Add(w.Mul(v))
		}
	}
	return sum
}

type MetricLimits struct{ Minimum, Maximum MetricValues }

func (l MetricLimits) violations(values MetricValues) []string {
	var issues []string
	check := func(limits MetricValues, minimum bool) {
		for _, name := range slices.Sorted(maps.Keys(limits)) {
			v, ok := values[name]
			raw := limits[name]
			limit := metricValue(v, raw)
			if !ok || v.IsNaN() || limit.IsNaN() || minimum && v.Less(limit) || !minimum && limit.Less(v) {
				sign := " > "
				if minimum {
					sign = " < "
				}
				issues = append(issues, name+sign+raw.String())
			}
		}
	}
	check(l.Minimum, true)
	check(l.Maximum, false)
	return issues
}

type HoldoutReport struct {
	CandidateID string
	Horizon     int
	Metrics     MetricValues
	Passed      bool
	Notes       []string
}

func (r *WalkForwardResult[P, O]) ValidateHoldout(limits MetricLimits) HoldoutReport {
	h := r.Config.PrimaryHorizon
	values := maps.Clone(r.FoldMetrics[h]["holdout"])
	report := HoldoutReport{CandidateID: r.Manifest.CandidateID, Horizon: h, Metrics: values}
	if len(values) == 0 {
		report.Notes = []string{"保留集指标不可用"}
		return report
	}
	report.Notes = limits.violations(values)
	report.Passed = len(report.Notes) == 0
	if report.Passed {
		report.Notes = []string{"保留集通过全部阈值检查"}
	}
	return report
}

type ObjectiveScore struct {
	Total, Weighted, FoldVariance num.Num
	Passed                        bool
	Violations                    []string
	Metrics                       MetricValues
}

type WalkObjective func(MetricValues, []MetricValues) ObjectiveScore

func foldVariance(scores []num.Num) num.Num {
	if len(scores) == 0 {
		return num.NaN()
	}
	n := num.Int(int64(len(scores)))
	var sum, squares num.Num
	for _, v := range scores {
		sum = sum.Add(v)
	}
	mean := sum.Div(n)
	for _, v := range scores {
		d := v.Sub(mean)
		squares = squares.Add(d.Mul(d))
	}
	return squares.Div(n)
}

func metricPrototype(values MetricValues, folds []MetricValues) num.Num {
	for _, m := range append([]MetricValues{values}, folds...) {
		for _, name := range slices.Sorted(maps.Keys(m)) {
			if !m[name].IsNaN() {
				return m[name]
			}
		}
	}
	return num.Double(0)
}

// WeightedObjective 直接使用给定权重。评分减去折间总体方差惩罚，违反阈值时总分为 NaN。
func WeightedObjective(weights []WeightedValue[string], limits MetricLimits, penalty num.Num) WalkObjective {
	if penalty.IsNaN() || penalty.Less(num.Int(0)) || penalty.IsDouble() && math.IsInf(penalty.Float64(), 0) {
		panic("方差惩罚必须为非负有限数值")
	}
	weights = slices.Clone(weights)
	for _, v := range weights {
		if v.Weight.IsNaN() || v.Weight.IsDouble() && math.IsInf(v.Weight.Float64(), 0) {
			panic("指标权重无效")
		}
	}
	limits = MetricLimits{maps.Clone(limits.Minimum), maps.Clone(limits.Maximum)}
	return func(global MetricValues, folds []MetricValues) ObjectiveScore {
		proto := metricPrototype(global, folds)
		score := func(m MetricValues) num.Num {
			return WeightedSum(weights, func(key string) num.Num {
				v, ok := m[key]
				if !ok {
					return num.NaN()
				}
				return v
			}, proto)
		}
		weighted := score(global)
		scores := make([]num.Num, len(folds))
		for i, fold := range folds {
			scores[i] = score(fold)
		}
		variance := foldVariance(scores)
		total := weighted.Sub(metricValue(proto, penalty).Mul(variance))
		violations := limits.violations(global)
		if len(violations) > 0 {
			total = num.NaN()
		}
		return ObjectiveScore{total, weighted, variance, len(violations) == 0, violations, maps.Clone(global)}
	}
}
