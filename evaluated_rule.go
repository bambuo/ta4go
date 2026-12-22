package ta

import (
	"fmt"
	"reflect"
	"strings"
)

// EvaluatedRule 在判断规则时保留不可变的结果快照。
// Go 不支持带额外类型参数的方法，因此异类型组合使用 JoinAnd 与 JoinOr。
type EvaluatedRule[R any] struct {
	name        string
	defaultName string
	evaluate    func(index int, record *Record) R
	toBoolean   func(R) bool
}

// AbstractEvaluatedRule 是 EvaluatedRule 的类型别名，沿用原抽象基类名称。
type AbstractEvaluatedRule[R any] = EvaluatedRule[R]

// JoinedResult 保存异类型规则组合的载荷，以及与载荷分开的布尔决策。
type JoinedResult[T any] struct {
	Value     T
	Satisfied bool
}

func requireEvaluatedResult[R any](value R) R {
	if any(value) == nil {
		panic("evaluate(...) 必须返回非空结果")
	}
	kind := reflect.ValueOf(value).Kind()
	switch kind {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		if reflect.ValueOf(value).IsNil() {
			panic("evaluate(...) 必须返回非空结果")
		}
	}
	return value
}

// NewEvaluatedRule 创建带类型化结果快照的评估规则。
// evaluate 与 toBoolean 都是必需的编程依赖，缺失时立即拒绝。
func NewEvaluatedRule[R any](evaluate func(index int, record *Record) R, toBoolean func(R) bool) EvaluatedRule[R] {
	if evaluate == nil {
		panic("评估规则必须提供 evaluate 函数")
	}
	if toBoolean == nil {
		panic("评估规则必须提供 toBoolean 函数")
	}
	return EvaluatedRule[R]{defaultName: "EvaluatedRule", evaluate: evaluate, toBoolean: toBoolean}
}

// WithName 返回使用指定显示名称的快照，不修改原规则。
func (r EvaluatedRule[R]) WithName(name string) EvaluatedRule[R] {
	if strings.TrimSpace(name) == "" {
		name = ""
	}
	r.name = name
	return r
}

// SetName 设置规则显示名称，空白名称恢复默认名称。
func (r *EvaluatedRule[R]) SetName(name string) {
	if strings.TrimSpace(name) == "" {
		name = ""
	}
	r.name = name
}

// Name 返回规则的自定义名称；未命名时返回默认名称。
func (r EvaluatedRule[R]) Name() string {
	if r.name != "" {
		return r.name
	}
	if r.defaultName != "" {
		return r.defaultName
	}
	return "EvaluatedRule"
}

func (r EvaluatedRule[R]) check() {
	if r.evaluate == nil || r.toBoolean == nil {
		panic("评估规则未初始化")
	}
}

// Evaluate 计算一次规则并返回非空的结果快照。record 为 nil 表示使用空交易记录。
func (r EvaluatedRule[R]) Evaluate(index int, record *Record) R {
	r.check()
	return requireEvaluatedResult(r.evaluate(index, record))
}

// EvaluateWithoutRecord 在空交易记录上评估规则，等价于省略 record 的单参数评估。
func (r EvaluatedRule[R]) EvaluateWithoutRecord(index int) R {
	return r.Evaluate(index, nil)
}

// ToBoolean 将先前捕获的快照投影为布尔决策，不重新评估规则。
func (r EvaluatedRule[R]) ToBoolean(result R) bool {
	r.check()
	return r.toBoolean(requireEvaluatedResult(result))
}

// IsSatisfied 评估一次并投影同一份快照，作为返回布尔决策的桥接方法。
func (r EvaluatedRule[R]) IsSatisfied(index int, record *Record) bool {
	result := r.Evaluate(index, record)
	return r.toBoolean(result)
}

// Rule 返回忽略交易记录的普通规则闭包。
// 依赖持仓或交易批次的规则应使用 PositionRule，并在 Strategy 的 *When 字段中绑定。
func (r EvaluatedRule[R]) Rule() Rule {
	return func(index int) bool { return r.IsSatisfied(index, nil) }
}

// PositionRule 返回接收当前回测记录的规则闭包，可直接赋给 Strategy 的 EntryWhen 或 ExitWhen。
func (r EvaluatedRule[R]) PositionRule() PositionRule {
	return func(index int, record Record) bool { return r.IsSatisfied(index, &record) }
}

func joinEvaluated[L, R, T any](left EvaluatedRule[L], right EvaluatedRule[R], joiner func(L, R) T, conjunction bool) EvaluatedRule[JoinedResult[T]] {
	if joiner == nil {
		panic("评估规则组合必须提供 joiner 函数")
	}
	kind := "Or"
	if conjunction {
		kind = "And"
	}
	// 先完成左右两侧的评估与投影，再执行连接函数；一侧出错不会短路另一侧操作数。
	evaluate := func(index int, record *Record) JoinedResult[T] {
		leftResult := left.Evaluate(index, record)
		leftSatisfied := left.toBoolean(leftResult)
		rightResult := right.Evaluate(index, record)
		rightSatisfied := right.toBoolean(rightResult)
		value := requireEvaluatedResult(joiner(leftResult, rightResult))
		satisfied := leftSatisfied && rightSatisfied
		if !conjunction {
			satisfied = leftSatisfied || rightSatisfied
		}
		return JoinedResult[T]{Value: value, Satisfied: satisfied}
	}
	rule := NewEvaluatedRule(evaluate, func(result JoinedResult[T]) bool {
		requireEvaluatedResult(result.Value)
		return result.Satisfied
	})
	rule.defaultName = fmt.Sprintf("JoinedEvaluatedRule%s(%s,%s)", kind, left.Name(), right.Name())
	return rule
}

// JoinAnd 在保留两份类型化快照的前提下组合 AND 规则。
// 与普通 Rule 的 And 不同，两侧始终都会被评估。
func JoinAnd[L, R, T any](left EvaluatedRule[L], right EvaluatedRule[R], joiner func(L, R) T) EvaluatedRule[JoinedResult[T]] {
	return joinEvaluated(left, right, joiner, true)
}

// JoinOr 在保留两份类型化快照的前提下组合 OR 规则。
// 与普通 Rule 的 Or 不同，两侧始终都会被评估。
func JoinOr[L, R, T any](left EvaluatedRule[L], right EvaluatedRule[R], joiner func(L, R) T) EvaluatedRule[JoinedResult[T]] {
	return joinEvaluated(left, right, joiner, false)
}
