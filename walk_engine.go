package ta

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/biuware/ta4go/num"
)

type RankedPrediction[P any] struct {
	ID                      string
	Rank                    int
	Probability, Confidence num.Num
	Payload                 P
}

type PredictionSnapshot[P any] struct {
	FoldID      string
	Decision    int
	Predictions []RankedPrediction[P]
	Holdout     bool
}

func (p PredictionSnapshot[P]) Key() string { return p.FoldID + "@" + strconv.Itoa(p.Decision) }

type Observation[P, O any] struct {
	Snapshot   PredictionSnapshot[P]
	Prediction RankedPrediction[P]
	Outcome    O
	Horizon    int
}

type LeakageAudit struct {
	FoldID                                                            string
	Decision, VisibleStart, VisibleEnd, LabelStart, LabelEnd, Horizon int
	WithinFold, Holdout                                               bool
}

type FoldFailure struct {
	FoldID string
	Order  int
	Err    error
}

type MetricValues map[string]num.Num
type WalkMetric[P, O any] struct {
	Name    string
	Compute func([]Observation[P, O]) num.Num
}

type ExperimentManifest struct {
	DatasetID, CandidateID, ConfigHash string
	Seed                               int64
	Metadata                           map[string]string
}

type RuntimeSummary struct{ Min, Max, Mean, Median time.Duration }
type SnapshotRuntime struct {
	Decision, Predictions int
	Duration              time.Duration
}
type FoldRuntime struct {
	FoldID    string
	Duration  time.Duration
	Snapshots []SnapshotRuntime
	Summary   RuntimeSummary
}

func runtimeSummary(d []time.Duration) RuntimeSummary {
	if len(d) == 0 {
		return RuntimeSummary{}
	}
	slices.Sort(d)
	var sum time.Duration
	for _, x := range d {
		sum += x
	}
	m := len(d) / 2
	return RuntimeSummary{d[0], d[len(d)-1], sum / time.Duration(len(d)), (d[m] + d[(len(d)-1)/2]) / 2}
}

type WalkForwardResult[P, O any] struct {
	Config                       WalkForwardConfig
	Manifest                     ExperimentManifest
	Splits                       []WalkForwardSplit
	Snapshots                    []PredictionSnapshot[P]
	Observations                 map[int][]Observation[P, O]
	GlobalMetrics                map[int]MetricValues
	FoldMetrics                  map[int]map[string]MetricValues
	Audit                        []LeakageAudit
	Failures                     []FoldFailure
	Runtimes                     []FoldRuntime
	FoldSummary, SnapshotSummary RuntimeSummary
	Duration                     time.Duration
}

// WalkForwardEngine 将预测与标签分开，预测只读截至决策时点的行情，标签只读到预测窗口末尾。
// 启用并行时，预测与标签回调必须支持并发调用。进度通知串行执行，审计按折顺序发出。
type WalkForwardEngine[C, P, O any] struct {
	Predict     func(*Series, int, C) ([]RankedPrediction[P], error)
	Label       func(*Series, int, int, RankedPrediction[P]) (O, error)
	Metrics     []WalkMetric[P, O]
	Split       func(*Series, WalkForwardConfig) []WalkForwardSplit
	Parallelism int
	Progress    func(int) error
	Audit       func(LeakageAudit)
	DatasetID   string
}

type foldOutput[P, O any] struct {
	snapshots []PredictionSnapshot[P]
	rows      map[int][]Observation[P, O]
	audit     []LeakageAudit
	runtime   FoldRuntime
	err       error
}

func (e WalkForwardEngine[C, P, O]) evaluate(s *Series, ctx C, f WalkForwardSplit, horizons []int, limit int, progress func() error) (out foldOutput[P, O]) {
	defer func() {
		if v := recover(); v != nil {
			out.err = fmt.Errorf("前推折 %s 计算异常，%v", f.ID, v)
		}
	}()
	start := time.Now()
	out.runtime.FoldID = f.ID
	out.rows = make(map[int][]Observation[P, O])
	var durations []time.Duration
	for i := f.TestStart; i <= f.TestEnd; i++ {
		now := time.Now()
		raw, err := e.Predict(&Series{bars: s.bars[: i+1 : i+1]}, i, ctx)
		if err != nil {
			out.err = err
			return
		}
		predictions := slices.Clone(raw)
		for _, p := range predictions {
			if strings.TrimSpace(p.ID) == "" || p.Rank < 1 {
				out.err = errors.New("预测标识或排名无效")
				return
			}
			for _, v := range []num.Num{p.Probability, p.Confidence} {
				if v.IsNaN() || v.Less(num.Int(0)) || num.Int(1).Less(v) {
					out.err = errors.New("概率与置信度必须在零和一之间")
					return
				}
			}
		}
		slices.SortStableFunc(predictions, func(a, b RankedPrediction[P]) int { return cmp.Compare(a.Rank, b.Rank) })
		predictions = slices.Clip(predictions[:min(limit, len(predictions))])
		snapshot := PredictionSnapshot[P]{f.ID, i, predictions, f.Holdout}
		out.snapshots = append(out.snapshots, snapshot)
		for _, h := range horizons {
			end := i + h
			audit := LeakageAudit{f.ID, i, 0, i, i + 1, end, h, end <= f.TestEnd && end < s.Len(), f.Holdout}
			out.audit = append(out.audit, audit)
			if !audit.WithinFold {
				continue
			}
			for _, p := range predictions {
				y, err := e.Label(&Series{bars: s.bars[: end+1 : end+1]}, i, h, p)
				if err != nil {
					out.err = err
					return
				}
				out.rows[h] = append(out.rows[h], Observation[P, O]{snapshot, p, y, h})
			}
		}
		elapsed := time.Since(now)
		durations = append(durations, elapsed)
		out.runtime.Snapshots = append(out.runtime.Snapshots, SnapshotRuntime{i, len(predictions), elapsed})
		if err := progress(); err != nil {
			out.err = err
			return
		}
	}
	out.runtime.Duration = time.Since(start)
	out.runtime.Summary = runtimeSummary(durations)
	return
}

func (e WalkForwardEngine[C, P, O]) compute(rows []Observation[P, O]) MetricValues {
	result := make(MetricValues, len(e.Metrics))
	for _, m := range e.Metrics {
		result[m.Name] = m.Compute(rows)
	}
	return result
}

func (e WalkForwardEngine[C, P, O]) Run(s *Series, ctx C, cfg WalkForwardConfig) (*WalkForwardResult[P, O], error) {
	return e.run(s, ctx, cfg, "candidate-default", nil)
}

func (e WalkForwardEngine[C, P, O]) run(s *Series, ctx C, cfg WalkForwardConfig, id string, metadata map[string]string) (*WalkForwardResult[P, O], error) {
	if s == nil || s.Len() == 0 || e.Predict == nil || e.Label == nil || e.Parallelism < 0 {
		return nil, errors.New("行情、预测函数、标签函数或并行度无效")
	}
	for _, metric := range e.Metrics {
		if strings.TrimSpace(metric.Name) == "" || metric.Compute == nil {
			return nil, errors.New("评分指标名称与计算函数不能为空")
		}
	}
	start := time.Now()
	cfg = cfg.normalized()
	split := e.Split
	if split == nil {
		split = (*Series).WalkForwardSplits
	}
	folds := slices.Clone(split(s, cfg))
	for _, f := range folds {
		if strings.TrimSpace(f.ID) == "" || f.TrainStart < 0 || f.TrainEnd < f.TrainStart || f.TestStart <= f.TrainEnd || f.TestEnd < f.TestStart || f.TestEnd >= s.Len() || f.PurgeBars < 0 || f.EmbargoBars < 0 {
			return nil, fmt.Errorf("前推折 %q 的范围无效", f.ID)
		}
	}
	dataset := e.DatasetID
	if strings.TrimSpace(dataset) == "" {
		dataset = "series"
	}
	result := &WalkForwardResult[P, O]{Config: cfg, Splits: folds, Manifest: ExperimentManifest{dataset, id, cfg.ConfigHash(), cfg.Seed, maps.Clone(metadata)}, Observations: make(map[int][]Observation[P, O]), GlobalMetrics: make(map[int]MetricValues), FoldMetrics: make(map[int]map[string]MetricValues)}
	horizons, limit := cfg.AllHorizons(), slices.Max(cfg.AllTopKs())
	for _, h := range horizons {
		result.FoldMetrics[h] = make(map[string]MetricValues)
		result.Observations[h] = nil
	}
	var mu sync.Mutex
	var progressErr error
	var count, next int
	progress := func() (err error) {
		if e.Progress == nil {
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		defer func() {
			if v := recover(); v != nil {
				progressErr = fmt.Errorf("进度回调异常，%v", v)
				err = progressErr
			}
		}()
		if progressErr == nil {
			count++
			progressErr = e.Progress(count)
		}
		return progressErr
	}
	outputs := make([]foldOutput[P, O], len(folds))
	var workers sync.WaitGroup
	for range min(len(folds), max(1, e.Parallelism)) {
		workers.Go(func() {
			for {
				mu.Lock()
				if next >= len(folds) || progressErr != nil {
					mu.Unlock()
					return
				}
				i := next
				next++
				mu.Unlock()
				outputs[i] = e.evaluate(s, ctx, folds[i], horizons, limit, progress)
			}
		})
	}
	workers.Wait()
	if progressErr != nil {
		return nil, progressError{progressErr}
	}
	var durations, times []time.Duration
	for i, out := range outputs {
		if out.err != nil {
			result.Failures = append(result.Failures, FoldFailure{folds[i].ID, i, out.err})
			continue
		}
		result.Runtimes = append(result.Runtimes, out.runtime)
		durations = append(durations, out.runtime.Duration)
		for _, snap := range out.runtime.Snapshots {
			times = append(times, snap.Duration)
		}
		result.Snapshots = append(result.Snapshots, out.snapshots...)
		result.Audit = append(result.Audit, out.audit...)
		if e.Audit != nil {
			for _, a := range out.audit {
				e.Audit(a)
			}
		}
		for _, h := range horizons {
			result.Observations[h] = append(result.Observations[h], out.rows[h]...)
		}
	}
	for _, h := range horizons {
		result.GlobalMetrics[h] = e.compute(result.Observations[h])
	}
	for _, h := range horizons {
		for i, out := range outputs {
			if out.err == nil {
				result.FoldMetrics[h][folds[i].ID] = e.compute(out.rows[h])
			}
		}
	}
	result.FoldSummary, result.SnapshotSummary = runtimeSummary(durations), runtimeSummary(times)
	result.Duration = time.Since(start)
	return result, nil
}
