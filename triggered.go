package ta

import (
	"math"
	"slices"
	"sync"
)

// EdgeHealthy 同时检查优势和可选的斜率下限。只传斜率时下限为零。
func (x Indicator) EdgeHealthy(minimum Indicator, slope ...Indicator) Rule {
	healthy := x.OverOrEqual(minimum)
	if len(slope) > 0 && slope[0].series != x.series {
		panic("斜率与优势必须来自同一行情")
	}
	switch len(slope) {
	case 0:
		return healthy
	case 1:
		line := slope[0]
		return healthy.And(func(i int) bool {
			v := line.Value(i)
			return !v.IsNaN() && !v.Less(v.FromFloat(0))
		})
	case 2:
		return healthy.And(slope[0].OverOrEqual(slope[1]))
	default:
		panic("只可指定斜率和斜率下限")
	}
}

func MomentumState(states Values[MACDVMomentumState], expected MACDVMomentumState) Rule {
	return func(i int) bool { return states.Value(i) == expected }
}

// WithRecord 将不依赖持仓的规则用于持仓规则组合。
func (r Rule) WithRecord() PositionRule {
	if r == nil {
		return nil
	}
	return func(i int, _ Record) bool { return r(i) }
}

type TriggerReset uint8

const (
	ResetOnSatisfaction TriggerReset = iota
	ResetOnPositionChange
	ResetOnExplicitRule
)
const UnboundedWindow = math.MaxInt32

// TriggerStage 的有效区间包含触发当根和之后 Window 根。零表示仅当根有效。
type TriggerStage struct {
	Trigger, Delegate PositionRule
	Window            int
	PrimeInactive     bool
	Reset             TriggerReset
}

type TriggeredRule struct {
	Always, ExplicitReset PositionRule
	ResetAll              bool
	Stages                []TriggerStage
}

type triggerStatus struct {
	active, waitRelease bool
	since               int
}

type triggerPosition struct {
	count, index int
	open         bool
	side         Side
}

func positionStamp(r Record) triggerPosition {
	p := triggerPosition{count: len(r.Closed)}
	if r.Open != nil {
		p.open, p.index, p.side = true, r.Open.Index, r.Open.Side
	} else if p.count > 0 {
		last := r.Closed[p.count-1].Exit
		p.index, p.side = last.Index, last.Side
	}
	return p
}

type triggerState struct {
	mu       sync.Mutex
	stages   []triggerStatus
	last     int
	position triggerPosition
}

// 每次回测单独持有状态，不让并发策略之间共享激活窗口。
type triggerSessions struct{ states sync.Map }

// NewRule 固定本次配置。手动逐根调用时，每份独立交易记录应创建新规则。
func (c TriggeredRule) NewRule() PositionRule {
	c.Stages = slices.Clone(c.Stages)
	explicit := false
	for _, stage := range c.Stages {
		if stage.Trigger == nil || stage.Delegate == nil || stage.Window < 0 || stage.Reset > ResetOnExplicitRule {
			panic("触发阶段的规则、窗口或复位方式无效")
		}
		explicit = explicit || stage.Reset == ResetOnExplicitRule
	}
	if !explicit {
		c.ExplicitReset = nil
	}
	standalone := &triggerState{}
	return func(i int, r Record) bool {
		state := standalone
		if r.triggers != nil {
			states := &r.triggers.states
			v, ok := states.Load(standalone)
			if !ok {
				v, _ = states.LoadOrStore(standalone, &triggerState{})
			}
			state = v.(*triggerState)
		}
		state.mu.Lock()
		defer state.mu.Unlock()
		return c.evaluate(state, i, r)
	}
}

func (c TriggeredRule) evaluate(state *triggerState, i int, r Record) bool {
	if state.stages == nil {
		state.stages = make([]triggerStatus, len(c.Stages))
	}
	if i < state.last {
		clear(state.stages)
	}
	pos := positionStamp(r)
	changed := pos != state.position
	state.last, state.position = i, pos
	reset := c.ExplicitReset != nil && c.ExplicitReset(i, r)
	for k, stage := range c.Stages {
		if changed && stage.Reset == ResetOnPositionChange || reset && stage.Reset == ResetOnExplicitRule {
			state.stages[k] = triggerStatus{}
		}
	}
	if c.Always != nil && c.Always(i, r) {
		return true
	}
	satisfied := false
	for k, stage := range c.Stages {
		status := &state.stages[k]
		held := stage.Trigger(i, r)
		if !held {
			status.waitRelease = false
		} else if !status.active && !status.waitRelease {
			status.active = true
			status.since = i
		}
		if !status.active {
			if stage.PrimeInactive {
				stage.Delegate(i, r)
			}
			continue
		}
		// 过期当根不调用委托。持续为真的触发信号必须先释放才可重新激活。
		if stage.Window != UnboundedWindow && i-status.since > stage.Window {
			*status = triggerStatus{waitRelease: held}
			continue
		}
		if stage.Delegate(i, r) {
			satisfied = true
			if c.ResetAll {
				clear(state.stages)
				break
			}
			if stage.Reset == ResetOnSatisfaction {
				*status = triggerStatus{}
			}
		}
	}
	return satisfied
}
