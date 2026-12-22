package ta

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/biuware/ta4go/num"
)

type PredictionTest[P, O any] func(RankedPrediction[P], O) bool

func metric[P, O any](name string, rank int, compute func([]Observation[P, O], num.Num) num.Num) WalkMetric[P, O] {
	if rank < 1 || strings.TrimSpace(name) == "" {
		panic("指标名称不能为空且排名必须为正数")
	}
	return WalkMetric[P, O]{name, func(rows []Observation[P, O]) num.Num {
		if len(rows) == 0 {
			return num.NaN()
		}
		return compute(rows, rows[0].Prediction.Probability)
	}}
}

func Agreement[P, O any](name string, rank int, match PredictionTest[P, O]) WalkMetric[P, O] {
	return metric(name, rank, func(rows []Observation[P, O], proto num.Num) num.Num {
		count, hits := 0, 0
		for _, r := range rows {
			if r.Prediction.Rank == rank {
				count++
				if match(r.Prediction, r.Outcome) {
					hits++
				}
			}
		}
		return proto.FromFloat(float64(hits)).Div(num.Int(int64(count)))
	})
}

func BinaryF1[P, O any](name string, rank int, predicted PredictionTest[P, O], actual func(O) bool) WalkMetric[P, O] {
	return metric(name, rank, func(rows []Observation[P, O], proto num.Num) num.Num {
		var hits, pred, truth int64
		for _, r := range rows {
			if r.Prediction.Rank != rank {
				continue
			}
			p, y := predicted(r.Prediction, r.Outcome), actual(r.Outcome)
			if p {
				pred++
			}
			if y {
				truth++
			}
			if p && y {
				hits++
			}
		}
		if pred == 0 || truth == 0 {
			return num.NaN()
		}
		tp := proto.FromFloat(float64(hits))
		precision, recall := tp.Div(num.Int(pred)), tp.Div(num.Int(truth))
		if hits == 0 {
			return tp
		}
		return num.Int(2).Mul(precision).Mul(recall).Div(precision.Add(recall))
	})
}

func metricValue(proto, v num.Num) num.Num {
	if v.IsNaN() {
		return v
	}
	if proto.IsDouble() != v.IsDouble() || proto.Precision() != v.Precision() {
		return proto.FromFloat(v.Float64())
	}
	return v
}
func unitProbability(proto, v num.Num) num.Num {
	if v.IsNaN() {
		return proto.FromFloat(0)
	}
	return metricValue(proto, v).Max(proto.FromFloat(0)).Min(proto.FromFloat(1))
}
func openProbability(v num.Num) num.Num {
	epsilon := v.FromFloat(1e-12)
	return v.Max(epsilon).Min(num.Int(1).Sub(epsilon))
}

type probabilityPair struct{ p, y num.Num }

func rankProbabilities[P, O any](rows []Observation[P, O], rank int, extract func(O) num.Num) []probabilityPair {
	var pairs []probabilityPair
	for _, r := range rows {
		if r.Prediction.Rank == rank {
			proto := rows[0].Prediction.Probability
			pairs = append(pairs, probabilityPair{unitProbability(proto, r.Prediction.Probability), unitProbability(proto, extract(r.Outcome))})
		}
	}
	return pairs
}

func probabilityLoss(pairs []probabilityPair, logarithmic bool) num.Num {
	var sum num.Num
	one := num.Int(1)
	for _, pair := range pairs {
		p, y := pair.p, pair.y
		if logarithmic {
			p = openProbability(p)
			loss := y.Mul(p.Log()).Add(one.Sub(y).Mul(one.Sub(p).Log())).Negate()
			sum = sum.Add(loss)
		} else {
			d := p.Sub(y)
			sum = sum.Add(d.Mul(d))
		}
	}
	return sum.Div(num.Int(int64(len(pairs))))
}

func BrierScore[P, O any](name string, rank int, extract func(O) num.Num) WalkMetric[P, O] {
	return metric(name, rank, func(rows []Observation[P, O], _ num.Num) num.Num {
		return probabilityLoss(rankProbabilities(rows, rank, extract), false)
	})
}
func LogLoss[P, O any](name string, rank int, extract func(O) num.Num) WalkMetric[P, O] {
	return metric(name, rank, func(rows []Observation[P, O], _ num.Num) num.Num {
		return probabilityLoss(rankProbabilities(rows, rank, extract), true)
	})
}

func calibrationError(pairs []probabilityPair, bins int) num.Num {
	if len(pairs) == 0 {
		return num.NaN()
	}
	type bucket struct{ pred, actual, count float64 }
	groups := make([]bucket, bins)
	for _, v := range pairs {
		p := v.p.Float64()
		b := &groups[min(bins-1, int(p*float64(bins)))]
		b.pred += p
		b.actual += v.y.Float64()
		b.count++
	}
	var total float64
	for _, b := range groups {
		if b.count != 0 {
			total += math.Abs(b.pred/b.count-b.actual/b.count) * b.count / float64(len(pairs))
		}
	}
	return pairs[0].p.FromFloat(total)
}
func ExpectedCalibrationError[P, O any](name string, rank, bins int, extract func(O) num.Num) WalkMetric[P, O] {
	if bins <= 0 {
		panic("校准分箱数量必须为正数")
	}
	return metric(name, rank, func(rows []Observation[P, O], _ num.Num) num.Num {
		return calibrationError(rankProbabilities(rows, rank, extract), bins)
	})
}

// 同一决策索引可能属于不同的折，按快照首次出现的顺序分组。
func groupSnapshots[P, O any](rows []Observation[P, O]) [][]Observation[P, O] {
	groups := make([][]Observation[P, O], 0)
	indices := make(map[string]int)
	for _, r := range rows {
		key := r.Snapshot.Key()
		i, ok := indices[key]
		if !ok {
			i = len(groups)
			indices[key] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], r)
	}
	return groups
}

func TopKHitRate[P, O any](name string, k int, hit PredictionTest[P, O]) WalkMetric[P, O] {
	return metric(name, k, func(rows []Observation[P, O], proto num.Num) num.Num {
		groups := groupSnapshots(rows)
		hits := 0
		for _, group := range groups {
			for _, r := range group {
				if r.Prediction.Rank <= k && hit(r.Prediction, r.Outcome) {
					hits++
					break
				}
			}
		}
		return proto.FromFloat(float64(hits)).Div(num.Int(int64(len(groups))))
	})
}

func discountedGain(values []float64) float64 {
	var total float64
	log2 := num.Double(2).Log().Float64()
	for i, v := range values {
		gain := math.Pow(2, v) - 1
		total += gain / (num.Double(float64(i+2)).Log().Float64() / log2)
	}
	return total
}

// NDCG 只对前 k 名重新排序以构造理想排名。
func NDCG[P, O any](name string, k int, relevance func(RankedPrediction[P], O) num.Num) WalkMetric[P, O] {
	return metric(name, k, func(rows []Observation[P, O], proto num.Num) num.Num {
		var total, count float64
		for _, group := range groupSnapshots(rows) {
			slices.SortStableFunc(group, func(a, b Observation[P, O]) int { return cmp.Compare(a.Prediction.Rank, b.Prediction.Rank) })
			var values []float64
			for _, r := range group {
				if r.Prediction.Rank > k {
					break
				}
				v := metricValue(proto, relevance(r.Prediction, r.Outcome))
				if v.IsNaN() {
					v = num.Int(0)
				}
				values = append(values, max(0, v.Float64()))
			}
			if len(values) == 0 {
				continue
			}
			score := discountedGain(values)
			slices.Sort(values)
			slices.Reverse(values)
			if ideal := discountedGain(values); ideal != 0 {
				total += score / ideal
			}
			count++
		}
		return proto.FromFloat(total / count)
	})
}
