package ta

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// ElliottStudyScope 标识观察记录所属的报告部分、模式、语法、规则与检测器。
type ElliottStudyScope struct {
	Section         string
	Mode            string
	Grammar         string
	ActiveRules     []string
	Detector        string
	NullBlockLength int
	NullMemberIndex int
}

// NewElliottStudyScope 验证并复制观察范围。
func NewElliottStudyScope(section, mode, grammar string, activeRules []string, detector string, nullBlockLength, nullMemberIndex int) (ElliottStudyScope, error) {
	if section == "" || strings.TrimSpace(mode) == "" || strings.TrimSpace(grammar) == "" || strings.TrimSpace(detector) == "" {
		return ElliottStudyScope{}, errors.New("观察范围的章节、模式、语法与检测器不能为空")
	}
	return ElliottStudyScope{section, mode, grammar, slices.Clone(activeRules), detector, nullBlockLength, nullMemberIndex}, nil
}

// ElliottStudyRealScope 创建真实数据的观察范围。
func ElliottStudyRealScope(section, mode, grammar string, activeRules []string, detector string) ElliottStudyScope {
	scope, err := NewElliottStudyScope(section, mode, grammar, activeRules, detector, -1, -1)
	if err != nil {
		panic(err)
	}
	return scope
}

// ElliottStudyObserver 接收逐 K 线的只读研究观测。
type ElliottStudyObserver interface {
	Topology(scope ElliottStudyScope, partition string, recordedIndex int, asOfEnd time.Time, visiblePivots []ElliottConfirmedPivot, analysis ElliottTopologyAnalysis, candidateEvidence [][]ElliottRuleEvidence)
	Alternative(scope ElliottStudyScope, partition string, recordedIndex int, asOfEnd time.Time, visiblePivots []ElliottConfirmedPivot, outcome string, labels map[string]bool)
}

// ElliottNullTapeObserver 是可选的空集合磁带通知接口。
type ElliottNullTapeObserver interface {
	NullTape(nullBlockLength, nullMemberIndex int, partition string, sourceOffset int, member *Series)
}

// ElliottNullBarObserver 是可选的空成员价格 K 线通知接口。
type ElliottNullBarObserver interface {
	NullBar(scope ElliottStudyScope, partition string, recordedIndex int, bar Bar)
}

// ElliottStudyObserverFunc 便于用函数实现观察者。
type ElliottStudyObserverFunc struct {
	TopologyFunc    func(ElliottStudyScope, string, int, time.Time, []ElliottConfirmedPivot, ElliottTopologyAnalysis, [][]ElliottRuleEvidence)
	AlternativeFunc func(ElliottStudyScope, string, int, time.Time, []ElliottConfirmedPivot, string, map[string]bool)
}

func (o ElliottStudyObserverFunc) Topology(scope ElliottStudyScope, partition string, recordedIndex int, asOfEnd time.Time, visiblePivots []ElliottConfirmedPivot, analysis ElliottTopologyAnalysis, candidateEvidence [][]ElliottRuleEvidence) {
	if o.TopologyFunc != nil {
		o.TopologyFunc(scope, partition, recordedIndex, asOfEnd, visiblePivots, analysis, candidateEvidence)
	}
}

func (o ElliottStudyObserverFunc) Alternative(scope ElliottStudyScope, partition string, recordedIndex int, asOfEnd time.Time, visiblePivots []ElliottConfirmedPivot, outcome string, labels map[string]bool) {
	if o.AlternativeFunc != nil {
		o.AlternativeFunc(scope, partition, recordedIndex, asOfEnd, visiblePivots, outcome, labels)
	}
}
