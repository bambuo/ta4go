package ta

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/biuware/ta4go/num"
	"github.com/shopspring/decimal"
)

// PortfolioExecutionResult 是静态目标权重投资组合运行的最终结果。
type PortfolioExecutionResult struct {
	Series               *PortfolioSeries
	Allocation           *PortfolioAllocation
	InitialCash          num.Num
	Snapshots            []PortfolioSnapshot
	TotalTransactionCost num.Num
	TotalTradedNotional  num.Num
	TotalTurnover        num.Num
	rebalanceCounts      [4]int
}

func newPortfolioExecutionResult(series *PortfolioSeries, allocation *PortfolioAllocation, initialCash num.Num, snapshots []PortfolioSnapshot) (*PortfolioExecutionResult, error) {
	if series == nil || allocation == nil {
		return nil, errors.New("投资组合执行结果缺少序列或配置")
	}
	if len(snapshots) == 0 {
		return nil, errors.New("投资组合执行结果至少需要一个快照")
	}
	zero := initialCash.FromFloat(0)
	costs, traded, turnover := zero, zero, zero
	var counts [4]int
	for _, snapshot := range snapshots {
		costs = costs.Add(snapshot.TransactionCost)
		traded = traded.Add(snapshot.TradedNotional)
		turnover = turnover.Add(snapshot.Turnover)
		if snapshot.RebalanceStatus <= PortfolioRebalanceSkipped {
			counts[snapshot.RebalanceStatus]++
		}
	}
	return &PortfolioExecutionResult{
		Series: series, Allocation: allocation, InitialCash: initialCash, Snapshots: slices.Clone(snapshots),
		TotalTransactionCost: costs, TotalTradedNotional: traded, TotalTurnover: turnover, rebalanceCounts: counts,
	}, nil
}

func (r *PortfolioExecutionResult) SnapshotsFor(status PortfolioRebalanceStatus) []PortfolioSnapshot {
	result := make([]PortfolioSnapshot, 0)
	for _, snapshot := range r.Snapshots {
		if snapshot.RebalanceStatus == status {
			result = append(result, snapshot)
		}
	}
	return result
}

func (r *PortfolioExecutionResult) FinalSnapshot() PortfolioSnapshot {
	return r.Snapshots[len(r.Snapshots)-1]
}
func (r *PortfolioExecutionResult) FinalValue() num.Num { return r.FinalSnapshot().PortfolioValue }

func (r *PortfolioExecutionResult) TotalReturn() num.Num {
	return r.FinalValue().Sub(r.InitialCash).Div(r.InitialCash)
}

func (r *PortfolioExecutionResult) RebalanceCount(status PortfolioRebalanceStatus) int {
	if status > PortfolioRebalanceSkipped {
		panic("再平衡状态无效")
	}
	return r.rebalanceCounts[status]
}

func (r *PortfolioExecutionResult) FinalWeights() []PortfolioAssetValue {
	return r.FinalSnapshot().AssetWeights()
}

// ToPortfolioValueSeries 生成比快照多一根初始资本 K 线的投资组合价值序列。
func (r *PortfolioExecutionResult) ToPortfolioValueSeries() (*Series, error) {
	period := r.Series.timePeriod(0)
	zero := r.InitialCash.FromFloat(0)
	bars := make([]Bar, 0, len(r.Snapshots)+1)
	bars = append(bars, Bar{Period: period, End: r.Series.endTimes[0].Add(-period), Open: r.InitialCash, High: r.InitialCash, Low: r.InitialCash, Close: r.InitialCash, Volume: zero, Amount: zero})
	for _, snapshot := range r.Snapshots {
		bars = append(bars, Bar{
			Period: r.Series.timePeriod(snapshot.Index), End: snapshot.EndTime,
			Open: snapshot.PortfolioValue, High: snapshot.PortfolioValue, Low: snapshot.PortfolioValue,
			Close: snapshot.PortfolioValue, Volume: zero, Amount: zero,
		})
	}
	return NewSeries(bars)
}

func portfolioBrief(value num.Num) string {
	if !finiteNumber(value) {
		return value.String()
	}
	d, err := decimal.NewFromString(value.String())
	if err != nil {
		return value.String()
	}
	digits := len(new(big.Int).Abs(d.Coefficient()).String())
	if digits > 6 {
		d = d.Round(6 - int32(digits) - d.Exponent())
	}
	return d.String()
}

func (r *PortfolioExecutionResult) String() string {
	var weights strings.Builder
	weights.WriteByte('{')
	for _, entry := range r.FinalWeights() {
		weights.WriteString(entry.Asset)
		weights.WriteByte('=')
		weights.WriteString(portfolioBrief(entry.Value))
		weights.WriteString(", ")
	}
	weights.WriteString("cash=")
	weights.WriteString(portfolioBrief(r.FinalSnapshot().CashWeight()))
	weights.WriteByte('}')
	totalReturn := r.TotalReturn()
	return fmt.Sprintf("PortfolioExecutionResult{bars=%d, from=%s, to=%s, initialCash=%s, finalValue=%s, totalReturn=%s (%s%%), transactionCost=%s, tradedNotional=%s, rebalances={completed=%d, partial=%d, skipped=%d}, finalWeights=%s}",
		len(r.Snapshots), r.Series.endTimes[0].Format(time.RFC3339Nano), r.Series.endTimes[len(r.Series.endTimes)-1].Format(time.RFC3339Nano),
		portfolioBrief(r.InitialCash), portfolioBrief(r.FinalValue()), portfolioBrief(totalReturn),
		portfolioBrief(totalReturn.Mul(totalReturn.FromFloat(100))), portfolioBrief(r.TotalTransactionCost),
		portfolioBrief(r.TotalTradedNotional), r.rebalanceCounts[PortfolioRebalanceCompleted],
		r.rebalanceCounts[PortfolioRebalancePartial], r.rebalanceCounts[PortfolioRebalanceSkipped], weights.String())
}

// PortfolioSeriesManager 在共同时间线上按静态目标权重进行确定性回测。
type PortfolioSeriesManager struct {
	series *PortfolioSeries
	cost   TransactionCost
}

func NewPortfolioSeriesManager(series *PortfolioSeries) (*PortfolioSeriesManager, error) {
	return NewPortfolioSeriesManagerWithCost(series, nil)
}

func NewPortfolioSeriesManagerWithCost(series *PortfolioSeries, cost TransactionCost) (*PortfolioSeriesManager, error) {
	if series == nil {
		return nil, errors.New("投资组合管理器需要序列")
	}
	return &PortfolioSeriesManager{series: series, cost: cost}, nil
}

func (m *PortfolioSeriesManager) Run(allocation *PortfolioAllocation, initialCash num.Num) (*PortfolioExecutionResult, error) {
	return m.RunWithPolicy(allocation, initialCash, RebalanceAtStart())
}

func (m *PortfolioSeriesManager) RunWithPolicy(allocation *PortfolioAllocation, initialCash num.Num, policy RebalancePolicy) (*PortfolioExecutionResult, error) {
	if m == nil || m.series == nil {
		return nil, errors.New("投资组合管理器未初始化")
	}
	if allocation == nil {
		return nil, errors.New("投资组合管理器需要目标配置")
	}
	if policy == nil {
		return nil, errors.New("投资组合管理器需要再平衡策略")
	}
	execution, err := newPortfolioExecution(m, allocation, initialCash, policy)
	if err != nil {
		return nil, err
	}
	return execution.run()
}

type portfolioExecution struct {
	manager       *PortfolioSeriesManager
	series        *PortfolioSeries
	allocation    *PortfolioAllocation
	initialCash   num.Num
	policy        RebalancePolicy
	assets        []string
	targetWeights []num.Num
	zero          num.Num
}

func newPortfolioExecution(manager *PortfolioSeriesManager, allocation *PortfolioAllocation, initialCash num.Num, policy RebalancePolicy) (*portfolioExecution, error) {
	series := manager.series
	zero := series.prototype.FromFloat(0)
	convertedCash := series.ToPortfolioNum(initialCash)
	if !finiteNumber(convertedCash) || !zero.Less(convertedCash) {
		return nil, fmt.Errorf("initialCash 必须有限且大于零，实际为 %s", initialCash.String())
	}
	assets := series.Assets()
	assetSet := map[string]bool{}
	for _, asset := range assets {
		assetSet[asset] = true
	}
	for _, entry := range allocation.TargetWeights() {
		if !assetSet[entry.Asset] {
			return nil, fmt.Errorf("配置资产不在投资组合序列中：%s（资产：%v）", entry.Asset, assets)
		}
	}
	targetWeights := make([]num.Num, len(assets))
	for i, asset := range assets {
		targetWeights[i] = series.ToPortfolioNum(allocation.GetTargetWeight(asset))
	}
	return &portfolioExecution{manager: manager, series: series, allocation: allocation, initialCash: convertedCash, policy: policy, assets: assets, targetWeights: targetWeights, zero: zero}, nil
}

func (e *portfolioExecution) assetValues(values []num.Num) []PortfolioAssetValue {
	result := make([]PortfolioAssetValue, len(values))
	for i, value := range values {
		result[i] = PortfolioAssetValue{Asset: e.assets[i], Value: value}
	}
	return result
}

func (e *portfolioExecution) portfolioValue(cash num.Num, units, prices []num.Num) num.Num {
	value := cash
	for i := range units {
		value = value.Add(prices[i].Mul(units[i]))
	}
	return value
}

func (e *portfolioExecution) run() (*PortfolioExecutionResult, error) {
	assetCount := len(e.assets)
	units := make([]num.Num, assetCount)
	for i := range units {
		units[i] = e.zero
	}
	cash := e.initialCash
	previousValue := e.initialCash
	snapshots := make([]PortfolioSnapshot, 0, e.series.BarCount())
	prices := make([]num.Num, assetCount)
	for index := range e.series.BarCount() {
		for position := range assetCount {
			price := e.series.closePriceAt(position, index)
			if !finiteNumber(price) || !e.zero.Less(price) {
				return nil, fmt.Errorf("资产 %s 在 %s 的收盘价必须有限且大于零，实际为 %s", e.assets[position], e.series.endTimes[index].Format(time.RFC3339Nano), price.String())
			}
			prices[position] = price
		}
		preTradeValue := e.portfolioValue(cash, units, prices)
		transactionCost, tradedNotional := e.zero, e.zero
		status := PortfolioNotScheduled
		context := PortfolioRebalanceContext{
			Series: e.series, Index: index, units: slices.Clone(units), cash: cash,
			portfolioValue: preTradeValue, targetWeights: slices.Clone(e.targetWeights),
		}
		if e.policy(context) {
			rebalance := newPortfolioRebalance(e, prices, units, cash, preTradeValue)
			if err := rebalance.execute(); err != nil {
				return nil, err
			}
			units = rebalance.units
			cash = rebalance.cash
			transactionCost = rebalance.transactionCost
			tradedNotional = rebalance.tradedNotional
			status = rebalance.status()
		}
		value := e.portfolioValue(cash, units, prices)
		periodReturn := e.zero
		if !previousValue.IsZero() {
			periodReturn = value.Sub(previousValue).Div(previousValue)
		}
		turnover := e.zero
		if !preTradeValue.IsZero() {
			turnover = tradedNotional.Div(preTradeValue)
		}
		snapshots = append(snapshots, newPortfolioSnapshot(index, e.series.endTimes[index], e.assetValues(prices), e.assetValues(units), cash, value, periodReturn, transactionCost, tradedNotional, turnover, status))
		previousValue = value
	}
	return newPortfolioExecutionResult(e.series, e.allocation, e.initialCash, snapshots)
}

func (e *portfolioExecution) tradeCost(price, gross, noTradeBand num.Num) (num.Num, error) {
	if !noTradeBand.Less(gross) {
		return e.zero, nil
	}
	cost := e.zero
	if e.manager.cost == nil {
		if price.IsDouble() {
			cost = num.Double(0)
		} else {
			cost, _ = num.ParsePrecision("0.0", price.Precision())
		}
	} else {
		cost = e.manager.cost(price, gross.Div(price))
	}
	cost = e.series.ToPortfolioNum(cost)
	if !finiteNumber(cost) || cost.Less(e.zero) {
		return num.NaN(), fmt.Errorf("交易成本必须有限且非负，实际为 %s", cost.String())
	}
	return cost, nil
}

func portfolioMidpoint(low, high, tolerance, zero num.Num) (num.Num, bool) {
	if !tolerance.Less(high.Sub(low)) {
		return num.NaN(), false
	}
	mid := low.Add(high).Div(zero.FromFloat(2))
	if mid.Equal(low) || mid.Equal(high) {
		return num.NaN(), false
	}
	return mid, true
}

type portfolioRebalance struct {
	execution       *portfolioExecution
	prices          []num.Num
	startUnits      []num.Num
	preTradeValue   num.Num
	noTradeBand     num.Num
	solverTolerance num.Num
	units           []num.Num
	cash            num.Num
	transactionCost num.Num
	tradedNotional  num.Num
}

func newPortfolioRebalance(execution *portfolioExecution, prices, units []num.Num, cash, preTradeValue num.Num) *portfolioRebalance {
	solverTolerance := preTradeValue.Mul(portfolioEpsilon(execution.zero))
	return &portfolioRebalance{
		execution: execution, prices: slices.Clone(prices), startUnits: slices.Clone(units), units: slices.Clone(units),
		cash: cash, preTradeValue: preTradeValue, solverTolerance: solverTolerance,
		noTradeBand: solverTolerance.Mul(execution.zero.FromFloat(1000)), transactionCost: execution.zero, tradedNotional: execution.zero,
	}
}

func (r *portfolioRebalance) notional(position int) num.Num {
	return r.prices[position].Mul(r.startUnits[position])
}

func (r *portfolioRebalance) tradeCost(position int, gross num.Num) (num.Num, error) {
	return r.execution.tradeCost(r.prices[position], gross, r.noTradeBand)
}

func (r *portfolioRebalance) portfolioValue() num.Num {
	return r.execution.portfolioValue(r.cash, r.units, r.prices)
}

func (r *portfolioRebalance) rebalanceCost(targetValue num.Num) (num.Num, error) {
	total := r.execution.zero
	for position := range r.units {
		gross := r.execution.targetWeights[position].Mul(targetValue).Sub(r.notional(position)).Abs()
		cost, err := r.tradeCost(position, gross)
		if err != nil {
			return num.NaN(), err
		}
		total = total.Add(cost)
	}
	return total, nil
}

func (r *portfolioRebalance) isFeasible(targetValue num.Num) (bool, error) {
	cost, err := r.rebalanceCost(targetValue)
	if err != nil {
		return false, err
	}
	return !r.preTradeValue.Less(targetValue.Add(cost)), nil
}

func (r *portfolioRebalance) fixedPointTargetValue() (num.Num, bool, error) {
	value := r.preTradeValue
	for range 32 {
		cost, err := r.rebalanceCost(value)
		if err != nil {
			return num.NaN(), false, err
		}
		next := r.preTradeValue.Sub(cost)
		if !r.execution.zero.Less(next) {
			return num.NaN(), false, nil
		}
		if !r.solverTolerance.Less(next.Sub(value).Abs()) {
			candidate := next.Min(value)
			feasible, err := r.isFeasible(candidate)
			if err != nil {
				return num.NaN(), false, err
			}
			if feasible {
				return candidate, true, nil
			}
			return num.NaN(), false, nil
		}
		value = next
	}
	return num.NaN(), false, nil
}

func (r *portfolioRebalance) bisectTargetValue() (num.Num, error) {
	low, high := r.execution.zero, r.preTradeValue
	for range 200 {
		mid, ok := portfolioMidpoint(low, high, r.solverTolerance, r.execution.zero)
		if !ok {
			break
		}
		feasible, err := r.isFeasible(mid)
		if err != nil {
			return num.NaN(), err
		}
		if feasible {
			low = mid
		} else {
			high = mid
		}
	}
	return low, nil
}

func (r *portfolioRebalance) holdValue() (num.Num, bool) {
	invested := r.execution.zero
	totalWeight := r.execution.zero
	for position := range r.units {
		invested = invested.Add(r.notional(position))
		totalWeight = totalWeight.Add(r.execution.targetWeights[position])
	}
	if totalWeight.IsZero() {
		return num.NaN(), false
	}
	holdValue := invested.Div(totalWeight)
	if r.preTradeValue.Less(holdValue) {
		return num.NaN(), false
	}
	for position := range r.units {
		gross := r.execution.targetWeights[position].Mul(holdValue).Sub(r.notional(position)).Abs()
		if r.noTradeBand.Less(gross) {
			return num.NaN(), false
		}
	}
	return holdValue, true
}

func (r *portfolioRebalance) postCostTargetValue() (num.Num, bool, error) {
	cost, err := r.rebalanceCost(r.preTradeValue)
	if err != nil {
		return num.NaN(), false, err
	}
	if cost.IsZero() {
		return r.preTradeValue, true, nil
	}
	low, ok, err := r.fixedPointTargetValue()
	if err != nil {
		return num.NaN(), false, err
	}
	if !ok {
		low, err = r.bisectTargetValue()
		if err != nil {
			return num.NaN(), false, err
		}
	}
	if hold, holdOK := r.holdValue(); holdOK && low.Less(hold) {
		return hold, true, nil
	}
	if low.IsZero() {
		return num.NaN(), false, nil
	}
	return low, true, nil
}

func (r *portfolioRebalance) execute() error {
	if r.preTradeValue.IsZero() {
		return nil
	}
	targetValue, ok, err := r.postCostTargetValue()
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	deltas := make([]num.Num, len(r.units))
	sells, buys := []int{}, []int{}
	for position := range r.units {
		deltas[position] = r.execution.targetWeights[position].Mul(targetValue).Sub(r.notional(position))
		if r.noTradeBand.Less(deltas[position].Abs()) {
			if deltas[position].Less(r.execution.zero) {
				sells = append(sells, position)
			} else {
				buys = append(buys, position)
			}
		}
	}
	cashConsumingSells := []int{}
	for _, position := range sells {
		gross := deltas[position].Abs()
		cost, err := r.tradeCost(position, gross)
		if err != nil {
			return err
		}
		if !gross.Less(cost) {
			if err := r.trade(position, gross.Negate(), true); err != nil {
				return err
			}
		} else {
			cashConsumingSells = append(cashConsumingSells, position)
		}
	}
	var sortErr error
	sort.SliceStable(cashConsumingSells, func(i, j int) bool {
		if sortErr != nil {
			return false
		}
		left, right := cashConsumingSells[i], cashConsumingSells[j]
		leftGross, rightGross := deltas[left].Abs(), deltas[right].Abs()
		leftCost, err := r.tradeCost(left, leftGross)
		if err != nil {
			sortErr = err
			return false
		}
		rightCost, err := r.tradeCost(right, rightGross)
		if err != nil {
			sortErr = err
			return false
		}
		if order := compareNumbers(leftCost.Sub(leftGross), rightCost.Sub(rightGross)); order != 0 {
			return order < 0
		}
		return r.execution.assets[left] < r.execution.assets[right]
	})
	if sortErr != nil {
		return sortErr
	}
	for _, position := range cashConsumingSells {
		if err := r.sell(position, deltas[position].Abs()); err != nil {
			return err
		}
	}
	if err := r.buy(buys, deltas); err != nil {
		return err
	}
	if r.cash.Less(r.execution.zero) {
		if r.solverTolerance.Less(r.cash.Abs()) {
			return fmt.Errorf("再平衡产生负现金：%s", r.cash.String())
		}
		r.cash = r.execution.zero
	}
	return nil
}

func (r *portfolioRebalance) status() PortfolioRebalanceStatus {
	value := r.portfolioValue()
	for position := range r.units {
		achieved := r.prices[position].Mul(r.units[position])
		if r.noTradeBand.Less(achieved.Sub(r.execution.targetWeights[position].Mul(value)).Abs()) {
			if r.tradedNotional.IsZero() {
				return PortfolioRebalanceSkipped
			}
			return PortfolioRebalancePartial
		}
	}
	return PortfolioRebalanceCompleted
}

func (r *portfolioRebalance) isSellAffordable(price, gross num.Num) (bool, error) {
	cost, err := r.execution.tradeCost(price, gross, r.noTradeBand)
	if err != nil {
		return false, err
	}
	return !r.cash.Add(gross).Sub(cost).Add(r.solverTolerance).Less(r.execution.zero), nil
}

func (r *portfolioRebalance) sell(position int, desiredGross num.Num) error {
	price := r.prices[position]
	affordable, err := r.isSellAffordable(price, desiredGross)
	if err != nil {
		return err
	}
	if affordable {
		return r.trade(position, desiredGross.Negate(), true)
	}
	low, high := r.execution.zero, desiredGross
	for range 200 {
		mid, ok := portfolioMidpoint(low, high, r.solverTolerance, r.execution.zero)
		if !ok {
			break
		}
		affordable, err := r.isSellAffordable(price, mid)
		if err != nil {
			return err
		}
		if affordable {
			low = mid
		} else {
			high = mid
		}
	}
	if r.noTradeBand.Less(low) {
		return r.trade(position, low.Negate(), false)
	}
	return nil
}

func (r *portfolioRebalance) buyCashNeed(buys []int, deltas []num.Num, scale num.Num) (num.Num, error) {
	need := r.execution.zero
	for _, position := range buys {
		gross := deltas[position].Mul(scale)
		cost, err := r.tradeCost(position, gross)
		if err != nil {
			return num.NaN(), err
		}
		need = need.Add(gross).Add(cost)
	}
	return need, nil
}

func (r *portfolioRebalance) buy(buys []int, deltas []num.Num) error {
	if len(buys) == 0 {
		return nil
	}
	one := r.execution.zero.FromFloat(1)
	scale := one
	availableCash := r.cash.Add(r.solverTolerance)
	need, err := r.buyCashNeed(buys, deltas, one)
	if err != nil {
		return err
	}
	if availableCash.Less(need) {
		low, high := r.execution.zero, one
		for range 200 {
			mid, ok := portfolioMidpoint(low, high, portfolioEpsilon(r.execution.zero), r.execution.zero)
			if !ok {
				break
			}
			need, err := r.buyCashNeed(buys, deltas, mid)
			if err != nil {
				return err
			}
			if !availableCash.Less(need) {
				low = mid
			} else {
				high = mid
			}
		}
		scale = low
	}
	for _, position := range buys {
		gross := deltas[position].Mul(scale)
		if r.noTradeBand.Less(gross) {
			if err := r.trade(position, gross, false); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *portfolioRebalance) trade(position int, signedGross num.Num, fullSale bool) error {
	price := r.prices[position]
	gross := signedGross.Abs()
	cost, err := r.tradeCost(position, gross)
	if err != nil {
		return err
	}
	targetUnits := r.startUnits[position].Add(signedGross.Div(price))
	if fullSale && r.execution.targetWeights[position].IsZero() {
		r.units[position] = r.execution.zero
	} else {
		r.units[position] = targetUnits
	}
	r.cash = r.cash.Sub(signedGross).Sub(cost)
	r.transactionCost = r.transactionCost.Add(cost)
	r.tradedNotional = r.tradedNotional.Add(gross)
	return nil
}
