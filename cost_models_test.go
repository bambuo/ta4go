package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func TestCostModelsAndCompatibilityFacades(t *testing.T) {
	s, rows := reference(t, "reference", 41)
	entry := ta.Trade{Index: 2, Price: num.Int(10), Side: ta.Buy, Amount: num.Int(2), Cost: parse(t, ".15")}
	exit := ta.Trade{Index: 6, Price: num.Int(12), Side: ta.Sell, Amount: num.Int(2), Cost: parse(t, ".25")}
	position := ta.Position{Entry: entry, Exit: exit}

	fixed, err := ta.NewFixedTransactionCostModel(1.5)
	if err != nil {
		t.Fatal(err)
	}
	if got := fixed.CalculateTrade(num.Int(10), num.Int(2)); !got.Equal(parse(t, "1.5")) {
		t.Fatalf("固定交易费用为 %s", got)
	}
	if got := fixed.CalculatePosition(position); !got.Equal(num.Int(3)) {
		t.Fatalf("固定持仓费用为 %s", got)
	}
	rangeCosts, err := fixed.CalculateRange(position, 0, 7)
	if err != nil || len(rangeCosts) != 8 || !rangeCosts[1].IsZero() || !rangeCosts[2].Equal(num.Int(3)) || !rangeCosts[7].Equal(num.Int(3)) {
		t.Fatalf("固定费用逐根序列错误：%v %v", err, rangeCosts)
	}

	linear, err := ta.NewLinearTransactionCostModel(.01)
	if err != nil {
		t.Fatal(err)
	}
	if got := linear.CalculateTrade(num.Int(10), num.Int(2)); !got.Equal(parse(t, ".2")) {
		t.Fatalf("线性交易费用为 %s", got)
	}
	if got := linear.CalculatePosition(position); !got.Equal(parse(t, ".4")) {
		t.Fatalf("线性持仓费用为 %s", got)
	}

	borrow, err := ta.NewLinearBorrowingCostModel(.003, ta.BothSides)
	if err != nil {
		t.Fatal(err)
	}
	if got := borrow.CalculatePosition(position); !got.Equal(parse(t, ".24")) {
		t.Fatalf("借贷费用为 %s", got)
	}
	short, err := ta.NewLinearBorrowingCostModel(.003)
	if err != nil {
		t.Fatal(err)
	}
	if !short.CalculatePosition(position).IsZero() {
		t.Fatal("默认借贷模型不应向多头收费")
	}
	if got := short.CalculateTrade(num.Int(10), num.Int(2)); !got.IsZero() {
		t.Fatalf("借贷模型单笔交易费用应为零，实际为 %s", got)
	}

	recorded := ta.NewRecordedTradeCostModel()
	if got := recorded.CalculatePositionAt(position, 1); !got.IsZero() {
		t.Fatalf("开仓前记录费用应为零，实际为 %s", got)
	}
	if got := recorded.CalculatePositionAt(position, 3); !got.Equal(parse(t, ".15")) {
		t.Fatalf("开仓后记录费用为 %s", got)
	}
	if got := recorded.CalculatePositionAt(position, 6); !got.Equal(parse(t, ".4")) {
		t.Fatalf("平仓后记录费用为 %s", got)
	}
	if !ta.NewZeroCostModel().CalculatePosition(position).IsZero() {
		t.Fatal("零成本模型返回了非零费用")
	}

	record := ta.Record{Closed: []ta.Position{position}}
	invested := ta.NewInvestedInterval(s, record)
	for i := range s.Len() {
		want := i >= 3 && i <= 6
		if got := invested.Value(i); got != want {
			t.Fatalf("持仓区间第 %d 根为 %t，预期 %t", i, got, want)
		}
	}

	policy := ta.ReturnRepresentationPolicy{}
	policy.SetDefault(ta.DecimalReturn)
	if policy.Default() != ta.DecimalReturn {
		t.Fatal("收益政策未更新")
	}
	policy.SetDefault(ta.ReturnRepresentation(99))
	if policy.Default() != ta.MultiplicativeReturn {
		t.Fatal("无效收益政策未恢复默认值")
	}

	closePrice := s.Close()
	jsonText, err := (ta.IndicatorSerialization{}).ToJSON(closePrice)
	if err != nil || jsonText != `{"type":"ClosePriceIndicator"}` {
		t.Fatalf("门面序列化失败：%s %v", jsonText, err)
	}
	if rebuilt, err := (ta.IndicatorSerialization{}).FromJSON(s, jsonText); err != nil || !rebuilt.Value(0).Equal(closePrice.Value(0)) {
		t.Fatalf("门面反序列化失败：%v", err)
	}
	_ = rows
}
