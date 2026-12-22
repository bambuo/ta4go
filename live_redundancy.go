package ta

import "errors"

// consistentAnalysis 先释放行情读锁再建立指标。计算期间追加、修订或淘汰数据都会触发重试。
func (s *LiveSeries) consistentAnalysis[T any](analyze func(*Series) T) (T, int, error) {
	for range 3 {
		snapshot, before := s.Snapshot()
		result := analyze(snapshot)
		after := s.Window()
		if before.Begin == after.Begin && before.End == after.End && before.Revision == after.Revision {
			return result, before.Removed, nil
		}
	}
	var zero T
	return zero, 0, errors.New("连续三次分析期间行情均发生变化，无法获取一致结果")
}

// AnalyzeRedundancy 从同一快照构造所有指标，返回原行情的绝对索引。构造函数可能被多次调用。
func (s *LiveSeries) AnalyzeRedundancy(build func(*Series) *IndicatorRedundancy) (RedundancyReport, error) {
	r, offset, err := s.consistentAnalysis(func(snapshot *Series) RedundancyReport {
		analysis := build(snapshot)
		if analysis == nil || analysis.series != snapshot {
			panic("冗余分析必须使用本次行情快照")
		}
		return analysis.Analyze()
	})
	if err == nil && r.StartIndex >= 0 {
		r.StartIndex += offset
		r.EndIndex += offset
	}
	return r, err
}

// AnalyzeSweep 为每次重试重建参数扫描，避免使用已淘汰行情的缓存。
func (s *LiveSeries) AnalyzeSweep[T comparable](build func(*Series) *ParameterSweep[T]) (SweepReport[T], error) {
	r, offset, err := s.consistentAnalysis(func(snapshot *Series) SweepReport[T] {
		scan := build(snapshot)
		if scan == nil || scan.series != snapshot {
			panic("参数扫描必须使用本次行情快照")
		}
		return scan.Analyze()
	})
	if err == nil && r.StartIndex >= 0 {
		r.StartIndex += offset
		r.EndIndex += offset
	}
	return r, err
}
