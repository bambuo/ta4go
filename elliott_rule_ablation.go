package ta

import (
	"errors"
	"fmt"
	"strings"
)

var elliottFrozenRuleIDs = []string{"wave2-origin", "wave3-not-shortest", "wave4-nonoverlap", "wave5-divergence"}
var elliottFrozenModeNames = []string{"topology-only", "+wave2-origin", "+wave3-not-shortest", "+wave4-nonoverlap", "+wave5-divergence", "classical-all"}

// ElliottRuleAblationMode 是一种不可变消融模式及其相关规则。
type ElliottRuleAblationMode struct {
	Name  string
	Rules []ElliottRelationshipRule
}

// NewElliottRuleAblationMode 创建消融模式并克隆规则列表。
func NewElliottRuleAblationMode(name string, rules []ElliottRelationshipRule) (ElliottRuleAblationMode, error) {
	if strings.TrimSpace(name) == "" {
		return ElliottRuleAblationMode{}, errors.New("消融模式名称不能为空")
	}
	return ElliottRuleAblationMode{Name: name, Rules: slicesCloneRules(rules)}, nil
}

// RuleIDs 按评估顺序返回规则标识。
func (m ElliottRuleAblationMode) RuleIDs() []string {
	ids := make([]string, len(m.Rules))
	for i, rule := range m.Rules {
		ids[i] = rule.ID()
	}
	return ids
}

func slicesCloneRules(rules []ElliottRelationshipRule) []ElliottRelationshipRule {
	result := make([]ElliottRelationshipRule, len(rules))
	copy(result, rules)
	return result
}

// ElliottRuleAblationFrozenModeNames 返回冻结协议声明的消融标签。
func ElliottRuleAblationFrozenModeNames() []string {
	return append([]string(nil), elliottFrozenModeNames...)
}

// ElliottRuleAblationModes 为经典关系规则构建单规则消融阶梯。
func ElliottRuleAblationModes() []ElliottRuleAblationMode {
	modes, _ := ElliottRuleAblationModesForRules(ClassicalElliottRelationshipRules(), "all-rules")
	return modes
}

// ElliottRuleAblationFrozenModes 按冻结协议顺序选择四条必需规则。
func ElliottRuleAblationFrozenModes(supplied []ElliottRelationshipRule) ([]ElliottRuleAblationMode, error) {
	frozen := make([]ElliottRelationshipRule, 0, len(elliottFrozenRuleIDs))
	for _, id := range elliottFrozenRuleIDs {
		var found ElliottRelationshipRule
		for _, candidate := range supplied {
			if candidate != nil && candidate.ID() == id {
				found = candidate
				break
			}
		}
		if found == nil {
			return nil, fmt.Errorf("冻结协议需要关系规则 %s", id)
		}
		frozen = append(frozen, found)
	}
	return ElliottRuleAblationModesForRules(frozen, "classical-all")
}

// ElliottRuleAblationModesForRules 构建仅拓扑、逐规则和全规则模式。
func ElliottRuleAblationModesForRules(suppliedRules []ElliottRelationshipRule, allRulesModeName string) ([]ElliottRuleAblationMode, error) {
	rules := slicesCloneRules(suppliedRules)
	modes := make([]ElliottRuleAblationMode, 0, len(rules)+2)
	modes = append(modes, ElliottRuleAblationMode{Name: "topology-only", Rules: []ElliottRelationshipRule{}})
	for _, rule := range rules {
		if rule == nil {
			return nil, errors.New("消融规则列表不能包含空规则")
		}
		mode, err := NewElliottRuleAblationMode("+"+rule.ID(), []ElliottRelationshipRule{rule})
		if err != nil {
			return nil, err
		}
		modes = append(modes, mode)
	}
	all, err := NewElliottRuleAblationMode(allRulesModeName, rules)
	if err != nil {
		return nil, err
	}
	modes = append(modes, all)
	return modes, nil
}
