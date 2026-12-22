package ta_test

import (
	"strconv"
	"testing"

	"github.com/biuware/ta4go"
)

// 策略的 JSON 往返按回测一致性验证：重建策略的回测记录与原策略相同。
func TestStrategySerializationRoundTrip(t *testing.T) {
	_, sourceRows := reference(t, "reference", 41)
	for _, double := range []bool{false, true} {
		s := compatSeries(t, double, sourceRows)
		strategy, err := ta.StrategySerializationFromExpression(s, "SMA(3,5)")
		if err != nil {
			t.Fatalf("从表达式重建策略失败：%v", err)
		}
		canonical, err := ta.StrategySerializationToJSON(strategy)
		if err != nil {
			t.Fatalf("序列化策略失败：%v", err)
		}
		rebuilt, err := ta.StrategySerializationFromJSON(s, canonical)
		if err != nil {
			t.Fatalf("从规范 JSON 重建策略失败：%v", err)
		}

		originalRecord, err := s.Backtest(strategy, ta.Execution{})
		if err != nil {
			t.Fatalf("原策略回测失败：%v", err)
		}
		rebuiltRecord, err := s.Backtest(rebuilt, ta.Execution{})
		if err != nil {
			t.Fatalf("重建策略回测失败：%v", err)
		}
		if len(originalRecord.Closed) != len(rebuiltRecord.Closed) {
			t.Fatalf("往返平仓数为 %d，原为 %d", len(rebuiltRecord.Closed), len(originalRecord.Closed))
		}
		if len(originalRecord.Closed) == 0 {
			t.Fatal("参照行情上应有交易")
		}
		for i, position := range originalRecord.Closed {
			other := rebuiltRecord.Closed[i]
			if position.Entry.Index != other.Entry.Index || position.Exit.Index != other.Exit.Index {
				t.Errorf("第 %d 笔交易的进出场索引不一致", i)
			}
			if !position.Entry.NetPrice().Equal(other.Entry.NetPrice()) {
				t.Errorf("第 %d 笔交易的入场价不一致", i)
			}
		}
		compact, err := ta.StrategySerializationToCompactJSON(strategy)
		if err != nil {
			t.Fatalf("紧凑序列化失败：%v", err)
		}
		fromCompact, err := ta.StrategySerializationFromJSON(s, compact)
		if err != nil {
			t.Fatalf("从紧凑 JSON 重建失败：%v", err)
		}
		compactRecord, err := s.Backtest(fromCompact, ta.Execution{})
		if err != nil {
			t.Fatalf("紧凑策略回测失败：%v", err)
		}
		if len(compactRecord.Closed) != len(originalRecord.Closed) {
			t.Errorf("紧凑往返平仓数为 %s，原为 %s",
				strconv.Itoa(len(compactRecord.Closed)), strconv.Itoa(len(originalRecord.Closed)))
		}
	}
}
