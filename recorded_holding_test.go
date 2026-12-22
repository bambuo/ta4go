package ta

import (
	"testing"

	"github.com/biuware/ta4go/num"
)

func recordedHoldingFill(index int, price, amount float64, side Side, order, lot string) Trade {
	return Trade{Index: index, Price: num.Double(price), Side: side, Amount: num.Double(amount),
		OrderID: order, CorrelationID: lot}
}

func TestRecordHoldingCostSingleLot(t *testing.T) {
	book := Book{}
	if err := book.Apply(recordedHoldingFill(0, 100, 2, Buy, "entry-1", "lot-1")); err != nil {
		t.Fatal(err)
	}
	if err := book.RecordHoldingCost(2, num.Double(6)); err != nil {
		t.Fatal(err)
	}
	// 同索引结算合并，金额相加。
	if err := book.RecordHoldingCost(2, num.Double(-1)); err != nil {
		t.Fatal(err)
	}
	// 更早的结算仍按升序插入。
	if err := book.RecordHoldingCost(1, num.Double(0.5)); err != nil {
		t.Fatal(err)
	}
	record := book.Record()
	costs := record.OpenHoldingCosts()
	if len(costs) != 2 {
		t.Fatalf("期望两条结算记录，实际 %d", len(costs))
	}
	if costs[0].Index != 1 || !costs[0].Cost.Equal(num.Double(0.5)) {
		t.Fatalf("第一条记录不符：%+v", costs[0])
	}
	if costs[1].Index != 2 || !costs[1].Cost.Equal(num.Double(5)) {
		t.Fatalf("第二条记录不符：%+v", costs[1])
	}
	if !record.OpenHoldingCostAsOf(1).Equal(num.Double(0.5)) {
		t.Fatalf("截至索引 1 的成本不符：%v", record.OpenHoldingCostAsOf(1))
	}
	if !record.OpenHoldingCostAsOf(2).Equal(num.Double(5.5)) {
		t.Fatalf("截至索引 2 的成本不符：%v", record.OpenHoldingCostAsOf(2))
	}
}

func TestRecordHoldingCostProportionalSplit(t *testing.T) {
	book := Book{}
	if err := book.Apply(recordedHoldingFill(0, 100, 2, Buy, "entry-1", "lot-1")); err != nil {
		t.Fatal(err)
	}
	if err := book.Apply(recordedHoldingFill(1, 105, 1, Buy, "entry-2", "lot-2")); err != nil {
		t.Fatal(err)
	}
	// 6 按 2:1 分摊 → 4 与 2，恰好整除走精确分配。合并视图按索引归并同批结算。
	if err := book.RecordHoldingCost(3, num.Double(6)); err != nil {
		t.Fatal(err)
	}
	record := book.Record()
	costs := record.OpenHoldingCosts()
	if len(costs) != 1 {
		t.Fatalf("期望合并后一条结算记录，实际 %d", len(costs))
	}
	if !costs[0].Cost.Equal(num.Double(6)) {
		t.Fatalf("精确分配合计不符：%+v", costs)
	}
	// 平掉第一批全部 2 个单位应带走精确份额 4。
	if err := book.Apply(recordedHoldingFill(4, 110, 2, Sell, "exit-1", "")); err != nil {
		t.Fatal(err)
	}
	if !book.Record().Closed[0].HoldingCost.Equal(num.Double(4)) {
		t.Fatalf("精确分配的批次份额不符：%v", book.Record().Closed[0].HoldingCost)
	}
	book = Book{}
	if err := book.Apply(recordedHoldingFill(0, 100, 2, Buy, "entry-1", "lot-1")); err != nil {
		t.Fatal(err)
	}
	if err := book.Apply(recordedHoldingFill(1, 105, 1, Buy, "entry-2", "lot-2")); err != nil {
		t.Fatal(err)
	}
	if err := book.Apply(recordedHoldingFill(2, 106, 1, Buy, "entry-3", "lot-3")); err != nil {
		t.Fatal(err)
	}
	// 10 按 2:1:1 分摊，合计恒等于结算金额。
	if err := book.RecordHoldingCost(4, num.Double(10)); err != nil {
		t.Fatal(err)
	}
	record = book.Record()
	costs = record.OpenHoldingCosts()
	if len(costs) != 1 {
		t.Fatalf("期望合并后一条结算记录，实际 %d", len(costs))
	}
	if !costs[0].Cost.Equal(num.Double(10)) {
		t.Fatalf("分摊合计应等于结算金额，实际 %v", costs[0].Cost)
	}
}

func TestRecordHoldingCostClosedTransfer(t *testing.T) {
	book := Book{}
	if err := book.Apply(recordedHoldingFill(0, 100, 2, Buy, "entry-1", "lot-1")); err != nil {
		t.Fatal(err)
	}
	if err := book.Apply(recordedHoldingFill(1, 105, 1, Buy, "entry-2", "lot-2")); err != nil {
		t.Fatal(err)
	}
	if err := book.RecordHoldingCost(3, num.Double(6)); err != nil {
		t.Fatal(err)
	}
	// 平掉第一批全部 2 个单位，带走 4 的记录成本。
	if err := book.Apply(recordedHoldingFill(4, 110, 2, Sell, "exit-1", "")); err != nil {
		t.Fatal(err)
	}
	record := book.Record()
	if len(record.Closed) != 1 {
		t.Fatalf("期望一笔已平仓，实际 %d", len(record.Closed))
	}
	if !record.Closed[0].HoldingCost.Equal(num.Double(4)) {
		t.Fatalf("已平仓记录成本不符：%v", record.Closed[0].HoldingCost)
	}
	remaining := record.OpenHoldingCosts()
	if len(remaining) != 1 || !remaining[0].Cost.Equal(num.Double(2)) {
		t.Fatalf("剩余批次记录成本不符：%+v", remaining)
	}
	// 第二批收到 2，抵减持仓成本。
	if err := book.RecordHoldingCost(5, num.Double(-2)); err != nil {
		t.Fatal(err)
	}
	// 平仓索引不得早于已记录的结算。
	if err := book.Apply(recordedHoldingFill(4, 110, 1, Sell, "exit-2", "")); err == nil {
		t.Fatal("早于结算索引的平仓应当报错")
	}
	if err := book.Apply(recordedHoldingFill(6, 110, 1, Sell, "exit-2", "")); err != nil {
		t.Fatal(err)
	}
	record = book.Record()
	if len(record.Closed) != 2 {
		t.Fatalf("期望两笔已平仓，实际 %d", len(record.Closed))
	}
	if !record.Closed[1].HoldingCost.Equal(num.Double(0)) {
		t.Fatalf("第二批记录成本应为零，实际 %v", record.Closed[1].HoldingCost)
	}
	if record.Open != nil || len(record.OpenHoldingCosts()) != 0 {
		t.Fatal("全部平仓后不应保留未平仓记录")
	}
}

func TestRecordHoldingCostPartialCloseTransfer(t *testing.T) {
	book := Book{}
	if err := book.Apply(recordedHoldingFill(0, 100, 4, Buy, "entry-1", "lot-1")); err != nil {
		t.Fatal(err)
	}
	if err := book.RecordHoldingCost(1, num.Double(8)); err != nil {
		t.Fatal(err)
	}
	// 部分平仓 2/4，带走一半记录成本，剩余一半留在批次。
	if err := book.Apply(recordedHoldingFill(2, 110, 2, Sell, "exit-1", "")); err != nil {
		t.Fatal(err)
	}
	record := book.Record()
	if !record.Closed[0].HoldingCost.Equal(num.Double(4)) {
		t.Fatalf("部分平仓带走的记录成本不符：%v", record.Closed[0].HoldingCost)
	}
	remaining := record.OpenHoldingCosts()
	if len(remaining) != 1 || !remaining[0].Cost.Equal(num.Double(4)) {
		t.Fatalf("剩余记录成本不符：%+v", remaining)
	}
	if !record.OpenHoldingCostAsOf(1).Equal(num.Double(4)) {
		t.Fatalf("未平仓汇总不符：%v", record.OpenHoldingCostAsOf(1))
	}
}

func TestRecordHoldingCostValidation(t *testing.T) {
	book := Book{}
	if err := book.RecordHoldingCost(0, num.Double(1)); err == nil {
		t.Fatal("没有未平仓批次时应当报错")
	}
	if err := book.Apply(recordedHoldingFill(2, 100, 1, Buy, "entry-1", "lot-1")); err != nil {
		t.Fatal(err)
	}
	if err := book.RecordHoldingCost(1, num.Double(1)); err == nil {
		t.Fatal("结算索引早于入场索引应当报错")
	}
	if err := book.RecordHoldingCost(3, num.NaN()); err == nil {
		t.Fatal("非有限金额应当报错")
	}
	if err := book.RecordHoldingCost(3, num.Double(0)); err != nil {
		t.Fatalf("零金额应直接忽略：%v", err)
	}
	// 快照独立：后续记录不影响先前快照。
	snapshot := book.Record()
	if err := book.RecordHoldingCost(3, num.Double(5)); err != nil {
		t.Fatal(err)
	}
	if costs := snapshot.OpenHoldingCosts(); len(costs) != 0 {
		t.Fatalf("先前快照不应包含新结算：%+v", costs)
	}
	if costs := book.Record().OpenHoldingCosts(); len(costs) != 1 {
		t.Fatalf("新结算未写入：%+v", costs)
	}
}

func TestRecordHoldingCostAverageCostMerge(t *testing.T) {
	book := Book{Policy: AverageCost}
	if err := book.Apply(recordedHoldingFill(0, 100, 2, Buy, "entry-1", "lot-1")); err != nil {
		t.Fatal(err)
	}
	if err := book.RecordHoldingCost(1, num.Double(3)); err != nil {
		t.Fatal(err)
	}
	// 平均成本策略合并批次时，记录成本随之合并。
	if err := book.Apply(recordedHoldingFill(2, 110, 2, Buy, "entry-2", "lot-2")); err != nil {
		t.Fatal(err)
	}
	if err := book.RecordHoldingCost(3, num.Double(4)); err != nil {
		t.Fatal(err)
	}
	record := book.Record()
	costs := record.OpenHoldingCosts()
	if len(costs) != 2 {
		t.Fatalf("期望两条合并后的结算记录，实际 %d", len(costs))
	}
	if !costs[0].Cost.Equal(num.Double(3)) || !costs[1].Cost.Equal(num.Double(4)) {
		t.Fatalf("合并后的记录成本不符：%+v", costs)
	}
}

func TestRecordHoldingCostDecimalExactSplit(t *testing.T) {
	price, _ := num.Parse("100")
	amountA, _ := num.Parse("3")
	amountB, _ := num.Parse("1")
	cost, _ := num.Parse("8")
	book := Book{}
	if err := book.Apply(Trade{Index: 0, Price: price, Side: Buy, Amount: amountA}); err != nil {
		t.Fatal(err)
	}
	if err := book.Apply(Trade{Index: 1, Price: price, Side: Buy, Amount: amountB}); err != nil {
		t.Fatal(err)
	}
	if err := book.RecordHoldingCost(2, cost); err != nil {
		t.Fatal(err)
	}
	costs := book.Record().OpenHoldingCosts()
	if len(costs) != 1 || !costs[0].Cost.Equal(cost) {
		t.Fatalf("十进制精确分配合计不符：%+v", costs)
	}
	// 平掉 3 个单位带走精确份额 6。
	exitPrice, _ := num.Parse("110")
	if err := book.Apply(Trade{Index: 3, Price: exitPrice, Side: Sell, Amount: amountA}); err != nil {
		t.Fatal(err)
	}
	shareA, _ := num.Parse("6")
	if !book.Record().Closed[0].HoldingCost.Equal(shareA) {
		t.Fatalf("十进制精确分配的批次份额不符：%v", book.Record().Closed[0].HoldingCost)
	}
}
