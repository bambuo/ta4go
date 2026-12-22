package ta

import (
	"sync"

	"github.com/biuware/ta4go/num"
)

// LiveIndicator 在序列读锁保护下按需计算。
// 递推缓存最多在窗口外保留一个前驱值。
type LiveIndicator struct {
	series        *LiveSeries
	unstable      int
	step          func(i int, previous num.Num) num.Num
	recursive     bool
	lookback      int
	mu            sync.Mutex
	revision      int64
	observedHead  int
	direct        bool
	raw           bool
	start, anchor int
	values        []num.Num
	adapter       func(*Series) Indicator
}

func (s *LiveSeries) indicator(unstable int, recursive bool, step func(int, num.Num) num.Num) *LiveIndicator {
	return &LiveIndicator{series: s, unstable: unstable, recursive: recursive, step: step, observedHead: s.removed}
}

func (x *LiveIndicator) UnstableBars() int {
	if x.adapter == nil {
		return x.unstable
	}
	snapshot, _ := x.series.Snapshot()
	if snapshot.Len() == 0 {
		return 0
	}
	return x.adapter(snapshot).UnstableBars()
}

// Latest 在同一修订版本上返回最新绝对索引及指标值。
func (x *LiveIndicator) Latest() (int, num.Num) {
	s := x.series
	s.mu.RLock()
	defer s.mu.RUnlock()
	i := s.removed + len(s.bars) - 1
	if i < 0 {
		return -1, num.NaN()
	}
	return i, x.value(i)
}

func (x *LiveIndicator) Value(i int) num.Num {
	s := x.series
	s.mu.RLock()
	defer s.mu.RUnlock()
	if i < 0 || i >= s.removed+len(s.bars) {
		panic("指标索引越界")
	}
	return x.value(max(i, s.removed))
}

// value 的调用方必须已持有序列读锁。
// 加锁顺序从输出指向输入，避免两次读取之间发生写入。
func (x *LiveIndicator) value(i int) num.Num {
	x.mu.Lock()
	defer x.mu.Unlock()
	s := x.series
	if x.adapter != nil {
		if i < s.removed {
			i = s.removed
		}
		localEnd := min(i-s.removed, len(s.bars)-1)
		if localEnd < 0 {
			return num.NaN()
		}
		snapshot := &Series{bars: append([]Bar(nil), s.bars[:localEnd+1]...)}
		return x.adapter(snapshot).Value(localEnd)
	}
	if x.raw {
		// 原始行情字段为非缓存值指标，已淘汰索引直接读取最早保留的 K 线。
		if i < s.removed {
			i = s.removed
		}
		return x.step(i, num.NaN())
	}
	if x.revision != s.revision {
		if first := s.earliest(x.revision); first >= 0 {
			keep := min(len(x.values), max(0, first-x.start))
			clear(x.values[keep:])
			x.values = x.values[:keep]
		}
		x.revision = s.revision
	}
	if !x.recursive && x.unstable > 0 && x.observedHead != s.removed {
		// 头部推进时按默认缓存规则使不稳定区间内的旧缓存失效。
		floor := s.removed + x.unstable
		keepFrom := min(max(0, floor-x.start), len(x.values))
		clear(x.values[:keepFrom])
		x.values = x.values[keepFrom:]
		x.start += keepFrom
		if len(x.values) == 0 {
			x.start = s.removed
			x.anchor = x.start
		}
		x.observedHead = s.removed
	} else {
		x.observedHead = s.removed
	}
	head := s.removed
	retention := x.lookback
	if x.recursive {
		retention = max(retention, 1)
	}
	floor := max(0, head-retention)
	drop := min(len(x.values), max(0, floor-x.start))
	clear(x.values[:drop])
	x.values = x.values[drop:]
	x.start += drop
	if len(x.values) == 0 {
		x.start = head
		x.anchor = head
	}
	if i < head {
		// 基础序列把已淘汰索引映射到最早保留的 K 线。
		i = head
	}
	if i < x.start {
		// 缓存底部被头推进截断时，低于底部的中间索引按需重算且不插入空洞。
		x.direct = true
		defer func() { x.direct = false }()
		return x.step(i, num.NaN())
	}
	for j := x.start + len(x.values); j <= i; j++ {
		prev := num.NaN()
		if len(x.values) > 0 {
			prev = x.values[len(x.values)-1]
		}
		next := x.step(j, prev)
		if x.recursive && j-x.anchor < x.unstable {
			next = num.NaN()
		}
		x.values = append(x.values, next)
	}
	return x.values[i-x.start]
}

// Static 将任意基于快照的静态数值指标统一适配为实时指标。
// 每次读取都会在已保留行情的快照上重建指标，按绝对索引返回对应结果；
// 接近逐根复杂度上限的指标可优先使用已经提供增量实现的方法。
func (s *LiveSeries) Static(build func(*Series) Indicator) *LiveIndicator {
	if s == nil || build == nil {
		panic("静态实时适配需要有效行情和指标构造函数")
	}
	return &LiveIndicator{series: s, observedHead: s.removed, adapter: build}
}

// requireLookback 声明后续指标可能读取的本指标历史深度。
func (x *LiveIndicator) requireLookback(n int) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if n > x.lookback {
		x.lookback = n
	}
}

func (s *LiveSeries) field(get func(Bar) num.Num) *LiveIndicator {
	out := s.indicator(0, false, func(i int, _ num.Num) num.Num {
		return get(s.bars[max(0, i-s.removed)])
	})
	out.raw = true
	return out
}

func (s *LiveSeries) Close() *LiveIndicator  { return s.field(func(b Bar) num.Num { return b.Close }) }
func (s *LiveSeries) Open() *LiveIndicator   { return s.field(func(b Bar) num.Num { return b.Open }) }
func (s *LiveSeries) High() *LiveIndicator   { return s.field(func(b Bar) num.Num { return b.High }) }
func (s *LiveSeries) Low() *LiveIndicator    { return s.field(func(b Bar) num.Num { return b.Low }) }
func (s *LiveSeries) Volume() *LiveIndicator { return s.field(func(b Bar) num.Num { return b.Volume }) }
func (s *LiveSeries) Amount() *LiveIndicator { return s.field(func(b Bar) num.Num { return b.Amount }) }

func (x *LiveIndicator) window(n int, step func(int, num.Num) num.Num) *LiveIndicator {
	checkPeriod(n)
	x.requireLookback(n - 1)
	out := x.series.indicator(x.unstable+n-1, false, step)
	return out
}

func (x *LiveIndicator) SMA(n int) *LiveIndicator {
	checkPeriod(n)
	total := x.RunningTotal(n)
	return x.series.indicator(x.unstable+n-1, false, func(i int, _ num.Num) num.Num {
		count := min(n, i-x.series.removed+1)
		return total.value(i).Div(num.Int(int64(count)))
	})
}

func (x *LiveIndicator) Highest(n int) *LiveIndicator { return x.extreme(n, true) }
func (x *LiveIndicator) Lowest(n int) *LiveIndicator  { return x.extreme(n, false) }
func (x *LiveIndicator) extreme(n int, high bool) *LiveIndicator {
	return x.window(n, func(i int, _ num.Num) num.Num {
		best := num.NaN()
		for j := max(x.series.removed, i-n+1); j <= i; j++ {
			v := x.value(j)
			if v.IsNaN() {
				continue
			}
			if best.IsNaN() || (high && best.Less(v)) || (!high && v.Less(best)) {
				best = v
			}
		}
		return best
	})
}

func (x *LiveIndicator) EMA(n int) *LiveIndicator { return x.smooth(n, 2/(float64(n)+1)) }
func (x *LiveIndicator) MMA(n int) *LiveIndicator { return x.smooth(n, 1/float64(n)) }
func (x *LiveIndicator) smooth(n int, weight float64) *LiveIndicator {
	checkPeriod(n)
	var multiplier num.Num
	return x.series.indicator(n, true, func(i int, prev num.Num) num.Num {
		current := x.value(i)
		if prev.IsNaN() {
			multiplier = current.FromFloat(weight)
		}
		return smoothValue(prev, current, multiplier)
	})
}

func (x *LiveIndicator) MACD(short, long int) *LiveIndicator {
	if short > long {
		panic("短周期不能大于长周期")
	}
	a, b := x.EMA(short), x.EMA(long)
	return x.series.indicator(x.unstable+long, false, func(i int, _ num.Num) num.Num {
		return a.value(i).Sub(b.value(i))
	})
}

func (x *LiveIndicator) change(loss bool) *LiveIndicator {
	x.requireLookback(1)
	return x.series.indicator(x.unstable+1, false, func(i int, _ num.Num) num.Num {
		if i > x.series.removed {
			a, b := x.value(i-1), x.value(i)
			if loss {
				a, b = b, a
			}
			if a.Less(b) {
				return b.Sub(a)
			}
		}
		return x.value(i).FromFloat(0)
	})
}

func (x *LiveIndicator) RSI(n int) *LiveIndicator {
	gain, loss := x.change(false).MMA(n), x.change(true).MMA(n)
	return x.series.indicator(x.unstable+n, false, func(i int, _ num.Num) num.Num {
		g, l := gain.value(i), loss.value(i)
		if i < x.unstable+n {
			return num.NaN()
		}
		return relativeStrength(g, l)
	})
}

func (s *LiveSeries) TrueRange() *LiveIndicator {
	return s.indicator(0, false, func(i int, _ num.Num) num.Num {
		j := i - s.removed
		b := s.bars[j]
		if j == 0 {
			return b.High.Sub(b.Low).Abs()
		}
		return trueRange(b, s.bars[j-1].Close)
	})
}
func (s *LiveSeries) ATR(n int) *LiveIndicator { return s.TrueRange().MMA(n) }

func (s *LiveSeries) OBV() *LiveIndicator {
	return s.indicator(0, true, func(i int, prev num.Num) num.Num {
		j := i - s.removed
		if j == 0 {
			return s.bars[0].Close.FromFloat(0)
		}
		b, c := s.bars[j], s.bars[j-1].Close
		if c.Less(b.Close) {
			return prev.Add(b.Volume)
		}
		if b.Close.Less(c) {
			return prev.Sub(b.Volume)
		}
		return prev
	})
}
