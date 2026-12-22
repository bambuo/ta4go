package ta

import (
	"fmt"
	"maps"
	"slices"
)

// ElliottConfirmationTracker 将摆动检测器输出转为带因果确认来源的枢轴历史。
type ElliottConfirmationTracker struct{ detector ElliottSwingDetector }

func NewElliottConfirmationTracker(detector ElliottSwingDetector) *ElliottConfirmationTracker {
	if detector == nil {
		panic("确认跟踪器需要摆动检测器")
	}
	return &ElliottConfirmationTracker{detector: detector}
}

func (t *ElliottConfirmationTracker) Observe(series *Series) ElliottPivotHistory {
	return t.ObserveReplay(series).History()
}

func (t *ElliottConfirmationTracker) ObserveReplay(series *Series) ElliottConfirmationReplay {
	if series == nil {
		panic("确认跟踪器需要行情")
	}
	if series.Len() == 0 {
		return t.ObserveReplayAt(series, -1)
	}
	return t.ObserveReplayAt(series, series.Len()-1)
}

// ElliottConfirmationReplay 保存最终历史及每个变化版本的因果视图。
type ElliottConfirmationReplay struct {
	history     ElliottPivotHistory
	versions    [][]ElliottConfirmedPivot
	versionAsOf []int
}

func (r ElliottConfirmationReplay) History() ElliottPivotHistory { return r.history }
func (r ElliottConfirmationReplay) VersionAsOf() []int           { return slices.Clone(r.versionAsOf) }
func (r ElliottConfirmationReplay) VersionCount() int            { return len(r.versions) }

func (r ElliottConfirmationReplay) Versions() [][]ElliottConfirmedPivot {
	out := make([][]ElliottConfirmedPivot, len(r.versions))
	for i, version := range r.versions {
		out[i] = slices.Clone(version)
	}
	return out
}

func (r ElliottConfirmationReplay) At(asOfIndex int) []ElliottConfirmedPivot {
	low, high, found := 0, len(r.versionAsOf)-1, -1
	for low <= high {
		mid := low + (high-low)/2
		if r.versionAsOf[mid] <= asOfIndex {
			found, low = mid, mid+1
		} else {
			high = mid - 1
		}
	}
	if found < 0 {
		return []ElliottConfirmedPivot{}
	}
	return slices.Clone(r.versions[found])
}

func (t *ElliottConfirmationTracker) ObserveReplayAt(series *Series, endIndex int) ElliottConfirmationReplay {
	if series == nil {
		panic("确认跟踪器需要行情")
	}
	known := map[int]ElliottConfirmedPivot{}
	collapsed := map[int]int{}
	order := make([]ElliottConfirmedPivot, 0)
	begin := 0
	end := min(series.Len()-1, endIndex)
	versionAsOf := make([]int, 0)
	versions := make([][]ElliottConfirmedPivot, 0)
	var previousReported []SwingPivot
	hasPreviousReported := false
	if begin <= end {
		for asOf := begin; ; asOf++ {
			reported := DetectElliottSwingPivots(t.detector, series, asOf)
			if !hasPreviousReported || !runnerPivotSlicesEqual(reported, previousReported) {
				changed := reconcileElliottConfirmations(&order, known, reported, asOf, collapsed)
				if changed {
					versions = append(versions, append([]ElliottConfirmedPivot(nil), order...))
					versionAsOf = append(versionAsOf, asOf)
				}
				previousReported = append([]SwingPivot(nil), reported...)
				hasPreviousReported = true
			}
			if asOf == end {
				break
			}
		}
	}
	history, err := NewElliottPivotHistory(order)
	if err != nil {
		panic(err)
	}
	return ElliottConfirmationReplay{history: history, versions: versions, versionAsOf: versionAsOf}
}

func runnerPivotSlicesEqual(first, second []SwingPivot) bool {
	if len(first) != len(second) {
		return false
	}
	for i := range first {
		a, b := first[i], second[i]
		if a.Index != b.Index || a.Type != b.Type || !(a.Price.Equal(b.Price) || a.Price.IsNaN() && b.Price.IsNaN()) {
			return false
		}
	}
	return true
}

func reconcileElliottConfirmations(order *[]ElliottConfirmedPivot, known map[int]ElliottConfirmedPivot, reported []SwingPivot, asOf int, collapsed map[int]int) bool {
	changed := false
	reportedByIndex := make(map[int]SwingPivot, len(reported)*2)
	for _, pivot := range reported {
		if previous, exists := reportedByIndex[pivot.Index]; exists && (previous.Type != pivot.Type || !(previous.Price.Equal(pivot.Price) || previous.Price.IsNaN() && pivot.Price.IsNaN())) {
			panic(fmt.Sprintf("检测器在第 %d 根报告了索引 %d 的矛盾枢轴", asOf, pivot.Index))
		}
		reportedByIndex[pivot.Index] = pivot
	}
	reportedIndices := map[int]bool{}
	for index := range reportedByIndex {
		reportedIndices[index] = true
	}
	retractableIndex := -1
	if len(*order) > 0 {
		retractableIndex = (*order)[len(*order)-1].PivotIndex
	}
	frozenBeforeAdmission := map[int]bool{}
	for i := range len(*order) - 1 {
		frozenBeforeAdmission[(*order)[i].PivotIndex] = true
	}
	for len(*order) > 0 && !reportedIndices[(*order)[len(*order)-1].PivotIndex] {
		removed := (*order)[len(*order)-1]
		*order = (*order)[:len(*order)-1]
		if retractableIndex != -1 && removed.PivotIndex != retractableIndex {
			panic(fmt.Sprintf("检测器在第 %d 根撤回了冻结枢轴 %d", asOf, removed.PivotIndex))
		}
		delete(known, removed.PivotIndex)
		for key, dominator := range collapsed {
			if dominator == removed.PivotIndex {
				delete(collapsed, key)
			}
		}
		changed = true
	}
	for _, pivot := range reported {
		existing, exists := known[pivot.Index]
		if !exists {
			continue
		}
		if existing.Type == pivot.Type && (existing.Price.Equal(pivot.Price) || existing.Price.IsNaN() && pivot.Price.IsNaN()) {
			continue
		}
		if retractableIndex != -1 && retractableIndex == existing.PivotIndex {
			revised, err := NewElliottConfirmedPivot(pivot.Index, asOf, pivot.Price, pivot.Type)
			if err != nil {
				panic(err)
			}
			projected := slices.Clone(*order)
			projected[len(projected)-1] = revised
			history, err := NewElliottPivotHistory(projected)
			if err != nil {
				panic(err)
			}
			keptAfter := map[int]bool{}
			for _, normalized := range history.pivots {
				keptAfter[normalized.PivotIndex] = true
			}
			for _, tracked := range *order {
				if tracked.PivotIndex != revised.PivotIndex && !keptAfter[tracked.PivotIndex] {
					panic(fmt.Sprintf("检测器在第 %d 根修订会规范化掉冻结枢轴 %d", asOf, tracked.PivotIndex))
				}
			}
			known[pivot.Index] = revised
			(*order)[len(*order)-1] = revised
			changed = true
			continue
		}
		panic(fmt.Sprintf("检测器在第 %d 根与冻结枢轴历史索引 %d 矛盾", asOf, pivot.Index))
	}
	for _, pivot := range reported {
		if _, exists := known[pivot.Index]; exists {
			continue
		}
		if dominatorIndex, exists := collapsed[pivot.Index]; exists {
			dominator, dominatorExists := known[dominatorIndex]
			if dominatorExists && elliottConfirmationDominates(dominator, pivot) && elliottUninterruptedSameTypeRun(reported, pivot, dominator) {
				continue
			}
			delete(collapsed, pivot.Index)
		}
		confirmed, err := NewElliottConfirmedPivot(pivot.Index, asOf, pivot.Price, pivot.Type)
		if err != nil {
			panic(err)
		}
		known[pivot.Index] = confirmed
		at := len(*order)
		for at > 0 && (*order)[at-1].PivotIndex > pivot.Index {
			at--
		}
		*order = append(*order, ElliottConfirmedPivot{})
		copy((*order)[at+1:], (*order)[at:])
		(*order)[at] = confirmed
		changed = true
	}
	projectedOrder := slices.Clone(*order)
	projectedKnown := maps.Clone(known)
	projectedCollapsed := map[int]int{}
	normalizeElliottConfirmationOrder(&projectedOrder, projectedKnown, projectedCollapsed)
	keptAfterNormalization := map[int]bool{}
	for _, kept := range projectedOrder {
		keptAfterNormalization[kept.PivotIndex] = true
	}
	for index := range frozenBeforeAdmission {
		if !keptAfterNormalization[index] {
			panic(fmt.Sprintf("检测器在第 %d 根接纳会规范化掉冻结枢轴 %d", asOf, index))
		}
	}
	if normalizeElliottConfirmationOrder(order, known, collapsed) {
		changed = true
	}
	for _, pivot := range *order {
		if !reportedIndices[pivot.PivotIndex] {
			panic(fmt.Sprintf("检测器在第 %d 根撤回了非尾部枢轴 %d", asOf, pivot.PivotIndex))
		}
	}
	return changed
}

func normalizeElliottConfirmationOrder(order *[]ElliottConfirmedPivot, known map[int]ElliottConfirmedPivot, collapsedSink map[int]int) bool {
	if len(*order) < 2 {
		return false
	}
	history, err := NewElliottPivotHistory(*order)
	if err != nil {
		panic(err)
	}
	normalized := history.pivots
	if len(normalized) == len(*order) {
		return false
	}
	kept := map[int]bool{}
	for _, pivot := range normalized {
		kept[pivot.PivotIndex] = true
	}
	keptCursor := 0
	for _, pivot := range *order {
		if keptCursor < len(normalized) && normalized[keptCursor].PivotIndex == pivot.PivotIndex {
			keptCursor++
		} else {
			dominator := normalized[max(0, keptCursor-1)]
			if keptCursor < len(normalized) && normalized[keptCursor].Type == pivot.Type {
				dominator = normalized[keptCursor]
			}
			collapsedSink[pivot.PivotIndex] = dominator.PivotIndex
		}
	}
	for index, dominator := range collapsedSink {
		if !kept[dominator] {
			delete(collapsedSink, index)
		}
	}
	for index := range known {
		if !kept[index] {
			delete(known, index)
		}
	}
	*order = slices.Clone(normalized)
	return true
}

func elliottConfirmationDominates(dominator ElliottConfirmedPivot, dominated SwingPivot) bool {
	if dominator.Type != dominated.Type {
		return false
	}
	if dominator.Type == PivotHigh {
		return !dominator.Price.Less(dominated.Price)
	}
	return !dominated.Price.Less(dominator.Price)
}

func elliottUninterruptedSameTypeRun(reported []SwingPivot, dominated SwingPivot, dominator ElliottConfirmedPivot) bool {
	low, high := dominated.Index, dominator.PivotIndex
	if low > high {
		low, high = high, low
	}
	for _, other := range reported {
		if other.Index > low && other.Index < high && other.Type != dominated.Type {
			return false
		}
	}
	return true
}
