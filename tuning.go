package ta

import (
	"cmp"
	"container/heap"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

type Candidate[C any] struct {
	ID      string
	Context C
}
type LeaderboardEntry[C, P, O any] struct {
	Candidate   Candidate[C]
	Score       ObjectiveScore
	Metrics     MetricValues
	Calibration CalibrationSelection
	Run         *WalkForwardResult[P, O]
}
type Leaderboard[C, P, O any] struct {
	Entries                           []LeaderboardEntry[C, P, O]
	Evaluated, Failed, PrimaryHorizon int
}

type WalkForwardTuner[C, P, O any] struct {
	Engine          WalkForwardEngine[C, P, O]
	Objective       WalkObjective
	Keep, BatchSize int
	Calibration     CalibrationConfig[O]
	// ExcludeHoldout 在评分与校准时排除保留集，原始运行结果仍供独立验证。
	ExcludeHoldout bool
}

// 以双精度总分维护小顶堆，NaN 排在所有有效得分之后。
type scoreHeap[C, P, O any] []LeaderboardEntry[C, P, O]

func (h scoreHeap[C, P, O]) Len() int { return len(h) }
func (h scoreHeap[C, P, O]) Less(i, j int) bool {
	return cmp.Less(h[i].Score.Total.Float64(), h[j].Score.Total.Float64())
}
func (h scoreHeap[C, P, O]) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *scoreHeap[C, P, O]) Push(v any)   { *h = append(*h, v.(LeaderboardEntry[C, P, O])) }
func (h *scoreHeap[C, P, O]) Pop() any {
	a := *h
	last := a[len(a)-1]
	*h = slices.Delete(a, len(a)-1, len(a))
	return last
}

// 按哈希桶序折叠调参结果，以保持稳定的十进制舍入顺序。
func foldOrder(ids []string) []string {
	capacity := uint32(16)
	for len(ids) > int(capacity)*3/4 {
		capacity *= 2
	}
	bucket := func(id string) uint32 {
		var hash uint32
		for _, ch := range utf16.Encode([]rune(id)) {
			hash = 31*hash + uint32(ch)
		}
		return (hash ^ (hash >> 16)) & (capacity - 1)
	}
	out := slices.Clone(ids)
	slices.SortStableFunc(out, func(a, b string) int { return cmp.Compare(bucket(a), bucket(b)) })
	return out
}

type progressError struct{ error }

func (err progressError) Unwrap() error { return err.error }

func (t WalkForwardTuner[C, P, O]) score(s *Series, cfg WalkForwardConfig, candidate Candidate[C], batch int) (entry LeaderboardEntry[C, P, O], err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("候选 %s 执行异常，%v", candidate.ID, v)
		}
	}()
	run, err := t.Engine.run(s, candidate.Context, cfg, candidate.ID, map[string]string{"batchIndex": strconv.Itoa(batch)})
	if err != nil {
		return entry, err
	}
	if len(run.Failures) > 0 {
		return entry, run.Failures[0].Err
	}
	h := cfg.PrimaryHorizon
	global := maps.Clone(run.GlobalMetrics[h])
	rows := run.Observations[h]
	var ids []string
	for _, f := range run.Splits {
		if !t.ExcludeHoldout || !f.Holdout {
			ids = append(ids, f.ID)
		}
	}
	if t.ExcludeHoldout {
		rows = slices.DeleteFunc(slices.Clone(rows), func(r Observation[P, O]) bool { return r.Snapshot.Holdout })
		global = t.Engine.compute(rows)
	}
	var folds []MetricValues
	for _, id := range foldOrder(ids) {
		folds = append(folds, maps.Clone(run.FoldMetrics[h][id]))
	}
	selection := calibrate(t.Calibration, rows, global, folds)
	score := t.Objective(global, folds)
	return LeaderboardEntry[C, P, O]{candidate, score, global, selection, run}, nil
}

func (t WalkForwardTuner[C, P, O]) Tune(s *Series, candidates []Candidate[C], cfg WalkForwardConfig) (Leaderboard[C, P, O], error) {
	board := Leaderboard[C, P, O]{PrimaryHorizon: cfg.PrimaryHorizon}
	if t.Keep <= 0 || t.BatchSize <= 0 || t.Objective == nil || t.Engine.Predict == nil || t.Engine.Label == nil || t.Engine.Parallelism < 0 {
		return board, errors.New("调参器配置无效")
	}
	if err := t.Calibration.validate(); err != nil {
		return board, err
	}
	cfg = cfg.normalized()
	var top scoreHeap[C, P, O]
	for i, candidate := range candidates {
		if strings.TrimSpace(candidate.ID) == "" {
			return board, errors.New("候选标识不能为空")
		}
		entry, err := t.score(s, cfg, candidate, i/t.BatchSize)
		if err != nil {
			if progress, ok := errors.AsType[progressError](err); ok {
				return board, progress.error
			}
			board.Failed++
			continue
		}
		heap.Push(&top, entry)
		if len(top) > t.Keep {
			heap.Pop(&top)
		}
		board.Evaluated++
	}
	slices.SortStableFunc(top, func(a, b LeaderboardEntry[C, P, O]) int {
		return cmp.Compare(b.Score.Total.Float64(), a.Score.Total.Float64())
	})
	board.Entries = top
	return board, nil
}
