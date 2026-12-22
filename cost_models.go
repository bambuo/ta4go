package ta

import (
	"errors"
	"math"

	"github.com/biuware/ta4go/num"
)

// CostModel 同时提供成交费用、单持仓费用和逐根累计费用计算。
type CostModel interface {
	CalculateTrade(price, amount num.Num) num.Num
	CalculatePosition(position Position) num.Num
	CalculatePositionAt(position Position, finalIndex int) num.Num
	CalculateRange(position Position, firstIndex, finalIndex int) ([]num.Num, error)
}

func costModelClosed(position Position) bool {
	return !position.Exit.Amount.IsZero() || !position.Exit.Price.IsZero()
}

func costModelEmpty(position Position) bool {
	return position.Entry.Amount.IsZero() && position.Entry.Price.IsZero()
}

func costModelRange(model CostModel, position Position, firstIndex, finalIndex int) ([]num.Num, error) {
	if firstIndex < 0 || finalIndex < firstIndex {
		return nil, errors.New("成本区间无效")
	}
	costs := make([]num.Num, finalIndex-firstIndex+1)
	if costModelEmpty(position) {
		value := model.CalculatePositionAt(position, firstIndex)
		for i := range costs {
			costs[i] = value
		}
		return costs, nil
	}
	prototype := position.Entry.Price
	if prototype.IsZero() && position.Entry.Amount.IsZero() {
		prototype = num.Int(0)
	}
	for offset := range costs {
		index := firstIndex + offset
		if index < position.Entry.Index {
			costs[offset] = prototype.FromFloat(0)
		} else {
			costs[offset] = model.CalculatePositionAt(position, index)
		}
	}
	return costs, nil
}

type FixedTransactionCostModel struct{ feePerTrade float64 }

func NewFixedTransactionCostModel(feePerTrade float64) (*FixedTransactionCostModel, error) {
	if math.IsNaN(feePerTrade) || math.IsInf(feePerTrade, 0) {
		return nil, errors.New("每笔固定费用必须为有限数")
	}
	return &FixedTransactionCostModel{feePerTrade}, nil
}
func (m *FixedTransactionCostModel) CalculateTrade(price, _ num.Num) num.Num {
	return price.FromFloat(m.feePerTrade)
}
func (m *FixedTransactionCostModel) CalculatePositionAt(position Position, _ int) num.Num {
	if costModelEmpty(position) {
		return num.NaN()
	}
	multiplier := 1
	if costModelClosed(position) {
		multiplier = 2
	}
	return position.Entry.Price.FromFloat(m.feePerTrade).Mul(num.Int(int64(multiplier)))
}
func (m *FixedTransactionCostModel) CalculatePosition(position Position) num.Num {
	return m.CalculatePositionAt(position, 0)
}
func (m *FixedTransactionCostModel) CalculateRange(position Position, first, last int) ([]num.Num, error) {
	return costModelRange(m, position, first, last)
}

type ZeroCostModel struct{ *FixedTransactionCostModel }

func NewZeroCostModel() *ZeroCostModel {
	model, _ := NewFixedTransactionCostModel(0)
	return &ZeroCostModel{model}
}

type LinearTransactionCostModel struct{ feePerPosition float64 }

func NewLinearTransactionCostModel(feePerPosition float64) (*LinearTransactionCostModel, error) {
	if math.IsNaN(feePerPosition) || math.IsInf(feePerPosition, 0) {
		return nil, errors.New("线性交易费率必须为有限数")
	}
	return &LinearTransactionCostModel{feePerPosition}, nil
}
func (m *LinearTransactionCostModel) CalculateTrade(price, amount num.Num) num.Num {
	return price.FromFloat(m.feePerPosition).Mul(price).Mul(amount)
}
func (m *LinearTransactionCostModel) CalculatePositionAt(position Position, _ int) num.Num {
	if costModelEmpty(position) {
		return num.NaN()
	}
	cost := position.Entry.Cost
	if costModelClosed(position) {
		cost = cost.Add(position.Exit.Cost)
	}
	return cost
}
func (m *LinearTransactionCostModel) CalculatePosition(position Position) num.Num {
	return m.CalculatePositionAt(position, 0)
}
func (m *LinearTransactionCostModel) CalculateRange(position Position, first, last int) ([]num.Num, error) {
	return costModelRange(m, position, first, last)
}

type LinearBorrowingCostModel struct {
	feePerPeriod  float64
	applicability BorrowingSide
}

func NewLinearBorrowingCostModel(feePerPeriod float64, applicability ...BorrowingSide) (*LinearBorrowingCostModel, error) {
	if math.IsNaN(feePerPeriod) || math.IsInf(feePerPeriod, 0) {
		return nil, errors.New("借贷周期费率必须为有限数")
	}
	selected := ShortOnly
	if len(applicability) > 1 {
		return nil, errors.New("借贷适用方向最多指定一次")
	}
	if len(applicability) == 1 {
		selected = applicability[0]
	}
	if selected > BothSides {
		return nil, errors.New("借贷适用方向无效")
	}
	return &LinearBorrowingCostModel{feePerPeriod, selected}, nil
}
func (m *LinearBorrowingCostModel) CalculateTrade(price, _ num.Num) num.Num {
	return price.FromFloat(0)
}
func (m *LinearBorrowingCostModel) applies(side Side) bool {
	return m.applicability == BothSides || m.applicability == ShortOnly && side == Sell || m.applicability == LongOnly && side == Buy
}
func (m *LinearBorrowingCostModel) CalculatePositionAt(position Position, finalIndex int) num.Num {
	if costModelEmpty(position) {
		return num.NaN()
	}
	if !m.applies(position.Entry.Side) {
		return position.Entry.Price.FromFloat(0)
	}
	periods := 0
	if costModelClosed(position) {
		periods = position.Exit.Index - position.Entry.Index
	} else if finalIndex >= position.Entry.Index {
		periods = finalIndex - position.Entry.Index
	}
	return position.Entry.Value().Mul(num.Int(int64(periods))).Mul(position.Entry.Price.FromFloat(m.feePerPeriod))
}
func (m *LinearBorrowingCostModel) CalculatePosition(position Position) num.Num {
	if !costModelClosed(position) {
		panic("未平仓头寸必须指定观测索引")
	}
	return m.CalculatePositionAt(position, position.Exit.Index)
}
func (m *LinearBorrowingCostModel) CalculateRange(position Position, first, last int) ([]num.Num, error) {
	return costModelRange(m, position, first, last)
}

type RecordedTradeCostModel struct{}

var RecordedCostModel = &RecordedTradeCostModel{}

func NewRecordedTradeCostModel() *RecordedTradeCostModel { return &RecordedTradeCostModel{} }
func (*RecordedTradeCostModel) CalculateTrade(price, _ num.Num) num.Num {
	if price.IsNaN() {
		return num.Int(0)
	}
	return price.FromFloat(0)
}
func (*RecordedTradeCostModel) CalculatePositionAt(position Position, finalIndex int) num.Num {
	if costModelEmpty(position) {
		return num.Int(0)
	}
	if finalIndex < position.Entry.Index {
		return position.Entry.Price.FromFloat(0)
	}
	total := position.Entry.Cost
	if costModelClosed(position) && position.Exit.Index <= finalIndex {
		total = total.Add(position.Exit.Cost)
	}
	return total
}
func (m *RecordedTradeCostModel) CalculatePosition(position Position) num.Num {
	if costModelEmpty(position) {
		return num.Int(0)
	}
	total := position.Entry.Cost
	if costModelClosed(position) {
		total = total.Add(position.Exit.Cost)
	}
	return total
}
func (m *RecordedTradeCostModel) CalculateRange(position Position, first, last int) ([]num.Num, error) {
	return costModelRange(m, position, first, last)
}
