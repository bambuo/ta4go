package ta

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/biuware/ta4go/num"
)

// AnalysisContext 默认要求完整历史，按平仓索引纳入持仓，忽略期末仍未平仓的头寸。
// AsOf 仅作用于回看窗口，按根数回看包含该时点，按时长回看不包含该时点。
type AnalysisContext struct {
	Clamp, FullyContained, MarkToMarket bool
	AsOf                                *time.Time
}

type windowKind uint8

const (
	indexRange windowKind = iota + 1
	trailingBars
	instantRange
	trailingDuration
)

type AnalysisWindow struct {
	kind        windowKind
	first, last int
	start, end  time.Time
	duration    time.Duration
}

func BarRange(first, last int) AnalysisWindow {
	if first < 0 || last < first {
		panic("分析索引范围无效")
	}
	return AnalysisWindow{kind: indexRange, first: first, last: last}
}
func LookbackBars(n int) AnalysisWindow {
	if n <= 0 {
		panic("回看根数必须为正")
	}
	return AnalysisWindow{kind: trailingBars, first: n}
}

// TimeWindow 以 K 线结束时间匹配左闭右开区间。
func TimeWindow(start, end time.Time) AnalysisWindow {
	if !start.Before(end) {
		panic("分析开始时间必须早于结束时间")
	}
	return AnalysisWindow{kind: instantRange, start: start, end: end}
}
func LookbackDuration(d time.Duration) AnalysisWindow {
	if d <= 0 {
		panic("回看时长必须为正")
	}
	return AnalysisWindow{kind: trailingDuration, duration: d}
}

type ResolvedWindow struct {
	First, Last int
	HasBars     bool
}

// Resolve 使用结束时间二分定位。空区间仍返回钳制后的锚点索引而非空窗口。
func (w AnalysisWindow) Resolve(s *Series, ctx AnalysisContext) (ResolvedWindow, error) {
	if s == nil || w.kind == 0 {
		return ResolvedWindow{}, errors.New("分析需要行情和有效窗口")
	}
	if s.Len() == 0 {
		return ResolvedWindow{First: -1, Last: -1}, nil
	}
	last := s.Len() - 1
	low, high := s.Bar(0).End, s.Bar(last).End.Add(time.Nanosecond)
	firstAt := func(at time.Time) int {
		return sort.Search(s.Len(), func(i int) bool { return !s.Bar(i).End.Before(at) })
	}
	first, end := w.first, w.last
	outside := false
	switch w.kind {
	case trailingBars:
		end = last
		if ctx.AsOf != nil {
			at := *ctx.AsOf
			outside = at.Before(low) || at.After(high)
			end = sort.Search(s.Len(), func(i int) bool { return s.Bar(i).End.After(at) }) - 1
		}
		first = end - w.first + 1
	case instantRange, trailingDuration:
		a, b := w.start, w.end
		if w.kind == trailingDuration {
			b = high
			if ctx.AsOf != nil {
				b = *ctx.AsOf
			}
			a = b.Add(-w.duration)
		}
		outside = a.Before(low) || b.After(high)
		first, end = firstAt(a), firstAt(b)-1
		if first > end {
			first, end = 0, -1
		}
	}
	if !ctx.Clamp && (outside || first < 0 || end > last) {
		return ResolvedWindow{}, fmt.Errorf("请求的窗口 [%d, %d] 超出可用行情 [0, %d]", first, end, last)
	}
	first, end = max(0, first), min(last, end)
	if first > end {
		anchor := min(first, last)
		return ResolvedWindow{First: anchor, Last: anchor}, nil
	}
	return ResolvedWindow{first, end, true}, nil
}

// Project 按分析窗口重建独立交易记录，不修改原始交易。
// 期末估值也包括当时尚未平仓、后来已经平仓的持仓，按窗口末尾收盘价估值，保留持仓成本。
func (w AnalysisWindow) Project(s *Series, source Record, ctx AnalysisContext) (Record, error) {
	bounds, err := w.Resolve(s, ctx)
	if err != nil {
		return Record{}, err
	}
	if s.Len() == 0 {
		return source, nil
	}
	first, last := bounds.First, bounds.Last
	out := Record{fee: source.fee, holding: source.holding, prototype: source.numericPrototype(), window: &analysisWindow{first, last}}
	if !bounds.HasBars {
		return out, nil
	}
	include := func(p Position) {
		if p.Exit.Index <= last && (ctx.FullyContained && p.Entry.Index >= first || !ctx.FullyContained && p.Exit.Index >= first) {
			out.Closed = append(out.Closed, p)
		}
	}
	for _, p := range source.Closed {
		include(p)
	}
	if ctx.MarkToMarket {
		// 已记录成交的成本模型不会为合成平仓新增交易手续费。
		e := Execution{}
		mark := func(entry Trade) {
			if entry.Index > last || ctx.FullyContained && entry.Index < first {
				return
			}
			exit := e.fill(last, s.Bar(last).Close, entry.Amount, Sell-entry.Side)
			p := Position{Entry: entry, Exit: exit}
			if source.holding != nil {
				p.HoldingCost = source.holding(entry, exit)
			}
			include(p)
		}
		for _, entry := range source.openLots() {
			mark(entry)
		}
		for _, p := range source.Closed {
			if p.Exit.Index > last {
				mark(p.Entry)
			}
		}
	}
	slices.SortStableFunc(out.Closed, func(a, b Position) int { return cmp.Compare(a.Exit.Index, b.Exit.Index) })
	return out, nil
}

func (c Criterion) CalculateWindow(s *Series, r Record, w AnalysisWindow, ctx AnalysisContext) (num.Num, error) {
	if c == nil {
		return num.NaN(), errors.New("缺少评价指标")
	}
	projected, err := w.Project(s, r, ctx)
	if err != nil {
		return num.NaN(), err
	}
	return c(s, projected), nil
}
