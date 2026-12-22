package ta

import (
	"cmp"
	"errors"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/biuware/ta4go/num"
)

type CalibrationMode uint8

const (
	NoCalibration CalibrationMode = iota
	PlattCalibration
	PlattWithIsotonic
)

type CalibrationGate struct {
	MinimumSamples                                 int
	MinimumECEImprovement, MaximumVarianceIncrease num.Num
}

func DefaultCalibrationGate() CalibrationGate {
	return CalibrationGate{150, num.Double(.005), num.Double(.01)}
}

type CalibrationConfig[O any] struct {
	Mode     CalibrationMode
	Rank     int
	Observed func(O) num.Num
	Gate     *CalibrationGate
}

func (c CalibrationConfig[O]) validate() error {
	if c.Mode == NoCalibration {
		return nil
	}
	if c.Mode > PlattWithIsotonic || c.Rank <= 0 || c.Observed == nil {
		return errors.New("校准模式、排名或实际概率函数无效")
	}
	if g := c.Gate; g != nil && (g.MinimumSamples <= 0 || !atMost(num.Int(0), g.MinimumECEImprovement) || !atMost(num.Int(0), g.MaximumVarianceIncrease)) {
		return errors.New("概率校准阈值无效")
	}
	return nil
}

type CalibrationSelection struct {
	Selected                      string
	SampleCount                   int
	RawECE, PlattECE, IsotonicECE num.Num
	Reason                        string
}

type probabilityTransform func(num.Num) num.Num

func fitPlatt(pairs []probabilityPair) probabilityTransform {
	const epsilon = 1e-12
	clamp := func(v num.Num) float64 { return max(epsilon, min(1-epsilon, v.Float64())) }
	logit := func(v num.Num) float64 {
		x := clamp(v)
		return num.Double(x / max(epsilon, 1-x)).Log().Float64()
	}
	a, b := 1.0, 0.0
	sigmoid := func(x float64) float64 { return 1 / (1 + math.Exp(-(float64(a*x) + b))) }
	logits := make([]float64, len(pairs))
	for i, p := range pairs {
		logits[i] = logit(p.p)
	}
	for range 200 {
		var da, db float64
		for i, p := range pairs {
			d := sigmoid(logits[i]) - clamp(p.y)
			da += float64(d * logits[i])
			db += d
		}
		a -= float64(.05 * (da / float64(len(pairs))))
		b -= float64(.05 * (db / float64(len(pairs))))
	}
	return func(v num.Num) num.Num { return v.FromFloat(clamp(v.FromFloat(sigmoid(logit(v))))) }
}

// 相邻区块违反单调性时合并，重复的概率按原始顺序参与拟合。
func fitIsotonic(pairs []probabilityPair) probabilityTransform {
	type block struct{ end, sum, count float64 }
	points := slices.Clone(pairs)
	slices.SortStableFunc(points, func(a, b probabilityPair) int { return cmp.Compare(a.p.Float64(), b.p.Float64()) })
	var blocks []block
	for _, p := range points {
		b := block{p.p.Float64(), p.y.Float64(), 1}
		for len(blocks) > 0 {
			left := blocks[len(blocks)-1]
			if left.sum/left.count <= b.sum/b.count {
				break
			}
			b.sum += left.sum
			b.count += left.count
			blocks = blocks[:len(blocks)-1]
		}
		blocks = append(blocks, b)
	}
	return func(v num.Num) num.Num {
		x := v.Float64()
		i := sort.Search(len(blocks), func(i int) bool { return blocks[i].end >= x })
		b := blocks[min(i, len(blocks)-1)]
		return v.FromFloat(max(0, min(1, b.sum/b.count)))
	}
}

type calibrationScores struct{ brier, loss, ece, variance num.Num }

func measureCalibration(input []probabilityPair, groups []string, transform probabilityTransform) calibrationScores {
	pairs := slices.Clone(input)
	perFold := make(map[string][]probabilityPair)
	var ids []string
	for i, p := range input {
		if transform != nil {
			pairs[i].p = transform(p.p)
		}
		id := groups[i]
		if _, ok := perFold[id]; !ok {
			ids = append(ids, id)
		}
		perFold[id] = append(perFold[id], pairs[i])
	}
	ece := calibrationError(pairs, 10)
	var errors []num.Num
	for _, id := range foldOrder(ids) {
		errors = append(errors, calibrationError(perFold[id], 10))
	}
	for i, p := range pairs {
		pairs[i].p = openProbability(p.p)
	}
	return calibrationScores{probabilityLoss(pairs, false), probabilityLoss(pairs, true), ece, foldVariance(errors)}
}

func calibrate[P, O any](cfg CalibrationConfig[O], rows []Observation[P, O], global MetricValues, folds []MetricValues) CalibrationSelection {
	result := CalibrationSelection{"none", 0, num.NaN(), num.NaN(), num.NaN(), "未启用校准"}
	if cfg.Mode == NoCalibration {
		return result
	}
	pairs := rankProbabilities(rows, cfg.Rank, cfg.Observed)
	result.SampleCount = len(pairs)
	if len(pairs) == 0 {
		result.Reason = "指定排名没有样本"
		return result
	}
	var groups []string
	for _, row := range rows {
		if row.Prediction.Rank == cfg.Rank {
			groups = append(groups, row.Snapshot.FoldID)
		}
	}
	result.RawECE = calibrationError(pairs, 10)
	chosen := measureCalibration(pairs, groups, fitPlatt(pairs))
	result.Selected, result.PlattECE, result.Reason = "platt", chosen.ece, "默认采用 Platt 校准"
	gate := DefaultCalibrationGate()
	if cfg.Gate != nil {
		gate = *cfg.Gate
	}
	if cfg.Mode == PlattWithIsotonic && len(pairs) >= gate.MinimumSamples {
		iso := measureCalibration(pairs, groups, fitIsotonic(pairs))
		result.IsotonicECE = iso.ece
		proto := pairs[0].p
		if atMost(metricValue(proto, gate.MinimumECEImprovement), chosen.ece.Sub(iso.ece)) && atMost(iso.variance.Sub(chosen.variance), metricValue(proto, gate.MaximumVarianceIncrease)) {
			chosen = iso
			result.Selected, result.Reason = "isotonic", "保序校准通过误差改善和方差检查"
		} else {
			result.Reason = "保序校准未通过阈值检查"
		}
	}
	// 用同一组校准后分数替换用于调参的全局及逐折指标，保留原始运行结果。
	for _, m := range append([]MetricValues{global}, folds...) {
		for key := range m {
			name := strings.ToLower(key)
			switch {
			case strings.Contains(name, "brier"):
				m[key] = chosen.brier
			case strings.Contains(name, "logloss") || strings.Contains(name, "log_loss") || strings.Contains(name, "log-loss"):
				m[key] = chosen.loss
			case strings.Contains(name, "ece"):
				m[key] = chosen.ece
			}
		}
	}
	return result
}
