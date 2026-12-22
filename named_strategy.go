package ta

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

const NamedStrategySerializedType = "NamedStrategy"

// NamedStrategyFactory 使用紧凑标签参数重建策略。
type NamedStrategyFactory func(series *Series, parameters []string) (Strategy, error)

var namedStrategyRegistry struct {
	sync.RWMutex
	factories map[string]NamedStrategyFactory
}

func init() {
	namedStrategyRegistry.factories = map[string]NamedStrategyFactory{}
	serializationFactories.strategies[NamedStrategySerializedType] = func(series *Series, descriptor *ComponentDescriptor) (Strategy, error) {
		if len(descriptor.components) != 0 || len(descriptor.parameters) != 0 {
			return Strategy{}, errors.New("NamedStrategy 描述符不接受参数或子组件")
		}
		return NamedStrategyFromLabel(series, descriptor.label)
	}
}

// RegisterNamedStrategyImplementation 注册可仅由紧凑标签重建的命名策略。
func RegisterNamedStrategyImplementation(simpleName string, factory NamedStrategyFactory) error {
	if strings.TrimSpace(simpleName) == "" || strings.Contains(simpleName, "_") {
		return fmt.Errorf("命名策略类名无效：%s", simpleName)
	}
	if factory == nil {
		return errors.New("命名策略工厂不能为空")
	}
	namedStrategyRegistry.Lock()
	defer namedStrategyRegistry.Unlock()
	if _, exists := namedStrategyRegistry.factories[simpleName]; exists {
		return fmt.Errorf("简单名称的命名策略已注册：%s", simpleName)
	}
	namedStrategyRegistry.factories[simpleName] = factory
	return nil
}

// UnregisterNamedStrategyImplementation 移除指定简单名称的命名策略。
func UnregisterNamedStrategyImplementation(simpleName string) bool {
	namedStrategyRegistry.Lock()
	defer namedStrategyRegistry.Unlock()
	if _, exists := namedStrategyRegistry.factories[simpleName]; !exists {
		return false
	}
	delete(namedStrategyRegistry.factories, simpleName)
	return true
}

// LookupNamedStrategy 返回已注册的命名策略工厂。
func LookupNamedStrategy(simpleName string) (NamedStrategyFactory, bool) {
	namedStrategyRegistry.RLock()
	defer namedStrategyRegistry.RUnlock()
	factory, ok := namedStrategyRegistry.factories[simpleName]
	return factory, ok
}

// BuildNamedStrategyLabel 用简单名称与下划线分隔的参数构建紧凑标签。
func BuildNamedStrategyLabel(simpleName string, parameters ...string) (string, error) {
	if strings.TrimSpace(simpleName) == "" || strings.Contains(simpleName, "_") {
		return "", fmt.Errorf("命名策略类名不能为空且不能包含下划线：%s", simpleName)
	}
	for i, parameter := range parameters {
		if strings.Contains(parameter, "_") {
			return "", fmt.Errorf("命名策略参数不能包含下划线：parameters[%d]", i)
		}
	}
	if len(parameters) == 0 {
		return simpleName, nil
	}
	return simpleName + "_" + strings.Join(parameters, "_"), nil
}

// SplitNamedStrategyLabel 按保留空段的下划线规则切分紧凑标签。
func SplitNamedStrategyLabel(label string) ([]string, error) {
	if strings.TrimSpace(label) == "" {
		return nil, errors.New("命名策略标签不能为空")
	}
	return strings.Split(label, "_"), nil
}

// NamedStrategyFromLabel 通过注册工厂从紧凑标签构建策略。
func NamedStrategyFromLabel(series *Series, label string) (Strategy, error) {
	if err := serializationRequireSeries(series); err != nil {
		return Strategy{}, err
	}
	tokens, err := SplitNamedStrategyLabel(label)
	if err != nil {
		return Strategy{}, err
	}
	if strings.TrimSpace(tokens[0]) == "" {
		return Strategy{}, fmt.Errorf("命名策略标签缺少类名：%s", label)
	}
	factory, ok := LookupNamedStrategy(tokens[0])
	if !ok {
		return Strategy{}, fmt.Errorf("未知命名策略 %s，请先注册实现", tokens[0])
	}
	strategy, err := factory(series, slices.Clone(tokens[1:]))
	if err != nil {
		return Strategy{}, fmt.Errorf("无法根据标签 %s 构建命名策略：%w", label, err)
	}
	return strategy, nil
}

// NamedStrategyDescriptor 返回命名策略的规范描述符。
func NamedStrategyDescriptor(strategy Strategy) *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType(NamedStrategySerializedType).WithLabel(strategy.Name).Build()
}

// NamedStrategyPermutationFailureHandler 接收失败参数快照。
type NamedStrategyPermutationFailureHandler func(parameters []string, failure error)

// BuildAllNamedStrategyPermutations 按参数排列顺序构建策略，可跳过失败排列。
func BuildAllNamedStrategyPermutations(series *Series, parameterPermutations [][]string, factory NamedStrategyFactory, failureHandler NamedStrategyPermutationFailureHandler) ([]Strategy, error) {
	if err := serializationRequireSeries(series); err != nil {
		return nil, err
	}
	if factory == nil {
		return nil, errors.New("命名策略工厂不能为空")
	}
	var result []Strategy
	for _, parameters := range parameterPermutations {
		args := slices.Clone(parameters)
		strategy, err := factory(series, args)
		if err != nil {
			if failureHandler == nil {
				return nil, err
			}
			failureHandler(slices.Clone(args), err)
			continue
		}
		result = append(result, strategy)
	}
	return result, nil
}
