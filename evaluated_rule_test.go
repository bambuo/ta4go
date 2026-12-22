package ta_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

type evaluatedSnapshot struct {
	index     int
	satisfied bool
}

type evaluatedProbe struct {
	rule        ta.EvaluatedRule[evaluatedSnapshot]
	evaluations int
	coercions   int
	lastIndex   int
	lastRecord  *ta.Record
	lastValue   evaluatedSnapshot
}

func newEvaluatedProbe(value func(int, *ta.Record) evaluatedSnapshot, project func(evaluatedSnapshot) bool) *evaluatedProbe {
	probe := &evaluatedProbe{lastIndex: -1}
	probe.rule = ta.NewEvaluatedRule(func(index int, record *ta.Record) evaluatedSnapshot {
		probe.evaluations++
		probe.lastIndex = index
		probe.lastRecord = record
		probe.lastValue = value(index, record)
		return probe.lastValue
	}, func(snapshot evaluatedSnapshot) bool {
		probe.coercions++
		return project(snapshot)
	})
	return probe
}

func constantEvaluatedProbe(satisfied bool) *evaluatedProbe {
	return newEvaluatedProbe(func(index int, _ *ta.Record) evaluatedSnapshot {
		return evaluatedSnapshot{index: index, satisfied: satisfied}
	}, func(snapshot evaluatedSnapshot) bool { return snapshot.satisfied })
}

func TestEvaluatedRuleEvaluatesAndProjectsExactlyOnce(t *testing.T) {
	probe := constantEvaluatedProbe(true)
	record := ta.Record{}
	if !probe.rule.IsSatisfied(3, &record) {
		t.Fatal("规则应在第 3 根满足")
	}
	if probe.evaluations != 1 || probe.coercions != 1 || probe.lastIndex != 3 || probe.lastRecord != &record {
		t.Fatalf("评估次数 %d，投影次数 %d，索引 %d，记录指针 %p", probe.evaluations, probe.coercions, probe.lastIndex, probe.lastRecord)
	}
	probe.lastRecord = &record
	snapshot := probe.rule.EvaluateWithoutRecord(4)
	if snapshot != (evaluatedSnapshot{index: 4, satisfied: true}) || probe.lastRecord != nil || probe.coercions != 1 {
		t.Fatalf("无记录重载未传入 nil 或错误投影：快照 %+v，记录 %p，投影次数 %d", snapshot, probe.lastRecord, probe.coercions)
	}
	probe.lastRecord = &record
	if !probe.rule.Rule()(5) || probe.lastRecord != nil || probe.lastIndex != 5 {
		t.Fatalf("普通规则桥接未传入 nil 或索引错误：记录 %p，索引 %d", probe.lastRecord, probe.lastIndex)
	}
	if probe.evaluations != 3 || probe.coercions != 2 {
		t.Fatalf("无记录调用次数不正确：评估 %d，投影 %d", probe.evaluations, probe.coercions)
	}
}

func TestEvaluatedRuleRejectsNullResultBeforeProjection(t *testing.T) {
	var nilSnapshot *evaluatedSnapshot
	evaluations, coercions := 0, 0
	rule := ta.NewEvaluatedRule(func(int, *ta.Record) *evaluatedSnapshot {
		evaluations++
		return nilSnapshot
	}, func(*evaluatedSnapshot) bool {
		coercions++
		return true
	})
	defer func() {
		if recover() == nil {
			t.Fatal("空评估结果未触发异常")
		}
		if evaluations != 1 || coercions != 0 {
			t.Fatalf("空结果检查前已执行额外阶段：评估 %d，投影 %d", evaluations, coercions)
		}
	}()
	rule.IsSatisfied(0, nil)
}

func TestEvaluatedRuleCapturesSnapshotBeforeRecordMutation(t *testing.T) {
	probe := newEvaluatedProbe(func(index int, record *ta.Record) evaluatedSnapshot {
		return evaluatedSnapshot{index: index, satisfied: record == nil || record.IsClosed()}
	}, func(snapshot evaluatedSnapshot) bool { return snapshot.satisfied })
	record := ta.Record{}
	before := probe.rule.Evaluate(0, &record)
	record.Open = &ta.Trade{Index: 0, Price: num.Int(100)}
	if !probe.rule.ToBoolean(before) {
		t.Fatal("旧快照不应受后续记录变化影响")
	}
	if probe.rule.IsSatisfied(1, &record) {
		t.Fatal("新评估应观察到未平仓交易")
	}
	if after := probe.rule.Evaluate(1, nil); !after.satisfied {
		t.Fatal("空记录应视为空仓")
	}
}

func TestJoinedEvaluatedRulesTruthTablesAndEvaluationOrder(t *testing.T) {
	for _, conjunction := range []bool{true, false} {
		for _, leftValue := range []bool{true, false} {
			for _, rightValue := range []bool{true, false} {
				left := constantEvaluatedProbe(leftValue)
				right := constantEvaluatedProbe(rightValue)
				var calls []string
				leftOrdered := newEvaluatedProbe(func(index int, _ *ta.Record) evaluatedSnapshot {
					calls = append(calls, "左评估")
					return evaluatedSnapshot{index: index, satisfied: leftValue}
				}, func(snapshot evaluatedSnapshot) bool { calls = append(calls, "左投影"); return snapshot.satisfied })
				rightOrdered := newEvaluatedProbe(func(index int, _ *ta.Record) evaluatedSnapshot {
					calls = append(calls, "右评估")
					return evaluatedSnapshot{index: index, satisfied: rightValue}
				}, func(snapshot evaluatedSnapshot) bool { calls = append(calls, "右投影"); return snapshot.satisfied })
				joins := 0
				joiner := func(l, r evaluatedSnapshot) int {
					calls = append(calls, "连接")
					joins++
					if l.index != 7 || r.index != 7 {
						t.Fatalf("连接收到错误快照：%+v %+v", l, r)
					}
					return 99
				}
				var joined ta.EvaluatedRule[ta.JoinedResult[int]]
				if conjunction {
					joined = ta.JoinAnd(leftOrdered.rule, rightOrdered.rule, joiner)
				} else {
					joined = ta.JoinOr(leftOrdered.rule, rightOrdered.rule, joiner)
				}
				record := ta.Record{}
				result := joined.Evaluate(7, &record)
				want := leftValue && rightValue
				if !conjunction {
					want = leftValue || rightValue
				}
				if result.Value != 99 || result.Satisfied != want || joined.ToBoolean(result) != want {
					t.Fatalf("组合结果错误：%+v，期望决策 %t", result, want)
				}
				if leftOrdered.evaluations != 1 || leftOrdered.coercions != 1 || rightOrdered.evaluations != 1 || rightOrdered.coercions != 1 || joins != 1 {
					t.Fatalf("两侧未各评估一次：左 %d/%d，右 %d/%d，连接 %d", leftOrdered.evaluations, leftOrdered.coercions, rightOrdered.evaluations, rightOrdered.coercions, joins)
				}
				if !reflect.DeepEqual(calls, []string{"左评估", "左投影", "右评估", "右投影", "连接"}) {
					t.Fatalf("评估顺序为 %v", calls)
				}
				if left.lastRecord != nil || right.lastRecord != nil {
					t.Fatal("未使用的探针不应被调用")
				}
			}
		}
	}
}

func TestJoinedEvaluatedRulesKeepDecisionSeparateFromPayloadAndRepeatOperands(t *testing.T) {
	probe := constantEvaluatedProbe(true)
	joined := ta.JoinAnd(probe.rule, probe.rule, func(left, right evaluatedSnapshot) int {
		return left.index + right.index
	})
	if result := joined.Evaluate(3, nil); result.Value != 6 || !result.Satisfied {
		t.Fatalf("重复操作数结果为 %+v", result)
	}
	if probe.evaluations != 2 || probe.coercions != 2 {
		t.Fatalf("重复操作数未分别评估：评估 %d，投影 %d", probe.evaluations, probe.coercions)
	}
	payloadIsFalse := ta.JoinedResult[bool]{Value: false, Satisfied: true}
	if !joined.ToBoolean(ta.JoinedResult[int]{Value: 0, Satisfied: true}) {
		t.Fatal("组合决策不应由载荷值推断")
	}
	if payloadIsFalse.Satisfied != true || payloadIsFalse.Value != false {
		t.Fatal("显式载荷与决策应保持独立")
	}
}

func TestEvaluatedRulesUseLiveRecordInBacktest(t *testing.T) {
	bars := make([]ta.Bar, 6)
	for i := range bars {
		price := num.Int(int64(i + 1))
		bars[i] = ta.Bar{Period: 24 * time.Hour, End: time.Unix(int64(60*(i+1)), 0).UTC(), Open: price, High: price, Low: price, Close: price, Volume: num.Int(1)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	entry := ta.NewEvaluatedRule(func(index int, _ *ta.Record) evaluatedSnapshot {
		return evaluatedSnapshot{index: index, satisfied: index == 1}
	}, func(snapshot evaluatedSnapshot) bool { return snapshot.satisfied })
	var exitRecord *ta.Record
	exit := ta.NewEvaluatedRule(func(index int, record *ta.Record) evaluatedSnapshot {
		exitRecord = record
		satisfied := record != nil && record.Open != nil && index-record.Open.Index >= 2
		return evaluatedSnapshot{index: index, satisfied: satisfied}
	}, func(snapshot evaluatedSnapshot) bool { return snapshot.satisfied })
	strategy := ta.Strategy{EntryWhen: entry.PositionRule(), ExitWhen: exit.PositionRule()}
	record, err := series.Backtest(strategy, ta.Execution{Source: ta.CurrentClose})
	if err != nil {
		t.Fatal(err)
	}
	if len(record.Closed) != 1 || record.Closed[0].Entry.Index != 1 || record.Closed[0].Exit.Index != 3 {
		t.Fatalf("评估规则回测成交不正确：%+v", record.Closed)
	}
	if exitRecord == nil || exitRecord.Open == nil {
		t.Fatal("退出评估没有收到回测中的真实记录")
	}
}

func TestEvaluatedRuleNamesAndInvalidConstruction(t *testing.T) {
	probe := constantEvaluatedProbe(true)
	if probe.rule.Name() != "EvaluatedRule" {
		t.Fatalf("默认名称为 %q", probe.rule.Name())
	}
	named := probe.rule.WithName("第一条")
	if named.Name() != "第一条" || probe.rule.Name() != "EvaluatedRule" {
		t.Fatal("WithName 不应修改原规则")
	}
	named.SetName("  ")
	if named.Name() != "EvaluatedRule" {
		t.Fatalf("空白名称未恢复默认值：%q", named.Name())
	}
	other := constantEvaluatedProbe(false).rule.WithName("第二条")
	joined := ta.JoinAnd(named, other, func(l, r evaluatedSnapshot) int { return l.index + r.index })
	if joined.Name() != "JoinedEvaluatedRuleAnd(EvaluatedRule,第二条)" {
		t.Fatalf("默认组合名称为 %q", joined.Name())
	}
	for _, build := range []func(){
		func() { ta.NewEvaluatedRule[evaluatedSnapshot](nil, func(evaluatedSnapshot) bool { return true }) },
		func() {
			ta.NewEvaluatedRule(func(int, *ta.Record) evaluatedSnapshot { return evaluatedSnapshot{} }, nil)
		},
		func() { ta.JoinAnd[evaluatedSnapshot, evaluatedSnapshot, int](named, other, nil) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("无效评估规则构造未被拒绝")
				}
			}()
			build()
		}()
	}
	var abstract ta.AbstractEvaluatedRule[evaluatedSnapshot] = named
	if !abstract.IsSatisfied(0, nil) {
		t.Fatal("AbstractEvaluatedRule 兼容别名不可用")
	}
}
