package ta

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/biuware/ta4go/num"
)

func portfolioEpsilon(prototype num.Num) num.Num {
	one := prototype.FromFloat(1)
	thousand := prototype.FromFloat(1000)
	return one.Div(thousand.PowInt(4))
}

func portfolioConvertNum(prototype, value num.Num) num.Num {
	if !finiteNumber(value) {
		return num.NaN()
	}
	if prototype.IsDouble() {
		return num.ExtendedDouble(value.Float64())
	}
	converted, err := num.ParsePrecision(value.String(), prototype.Precision())
	if err != nil {
		return num.NaN()
	}
	return converted
}

func portfolioTime(value time.Time) time.Time {
	return value.UTC().Round(0)
}

// PortfolioSeriesInput 是按投资组合顺序声明的资产与行情序列。
type PortfolioSeriesInput struct {
	Asset  string
	Series *Series
}

// PortfolioSeries 保存按共同结束时间对齐的多资产收盘价与源索引。
type PortfolioSeries struct {
	assets         []string
	assetPositions map[string]int
	ownedSeries    []*Series
	endTimes       []time.Time
	sourceIndexes  [][]int
	closePrices    [][]num.Num
	prototype      num.Num
}

// NewPortfolioSeries 验证资产声明并按严格结束时间交集对齐行情。
func NewPortfolioSeries(inputs []PortfolioSeriesInput) (*PortfolioSeries, error) {
	if len(inputs) == 0 {
		return nil, errors.New("投资组合序列至少需要一个资产")
	}
	assets := make([]string, 0, len(inputs))
	positions := map[string]int{}
	owned := make([]*Series, len(inputs))
	for i, input := range inputs {
		if strings.TrimSpace(input.Asset) == "" {
			return nil, errors.New("投资组合资产名称不能为空")
		}
		if input.Series == nil {
			return nil, fmt.Errorf("资产 %s 的行情不能为空", input.Asset)
		}
		if input.Series.Len() == 0 {
			return nil, fmt.Errorf("资产 %s 的行情不能为空", input.Asset)
		}
		if _, exists := positions[input.Asset]; exists {
			return nil, fmt.Errorf("投资组合资产重复：%s", input.Asset)
		}
		positions[input.Asset] = len(assets)
		assets = append(assets, input.Asset)
		owned[i] = &Series{bars: slices.Clone(input.Series.bars)}
	}
	indexesByEndTime := make([]map[time.Time]int, len(owned))
	for position, source := range owned {
		indexes := make(map[time.Time]int, source.Len())
		for i, bar := range source.bars {
			end := portfolioTime(bar.End)
			if _, exists := indexes[end]; exists {
				return nil, fmt.Errorf("资产 %s 存在重复结束时间：%s", assets[position], end.Format(time.RFC3339Nano))
			}
			indexes[end] = i
		}
		indexesByEndTime[position] = indexes
	}
	common := make([]time.Time, 0, owned[0].Len())
	for _, bar := range owned[0].bars {
		end := portfolioTime(bar.End)
		contains := true
		for position := 1; position < len(owned); position++ {
			if _, exists := indexesByEndTime[position][end]; !exists {
				contains = false
				break
			}
		}
		if contains {
			common = append(common, end)
		}
	}
	if len(common) == 0 {
		return nil, errors.New("投资组合行情没有任何共同 K 线结束时间")
	}
	slices.SortFunc(common, func(left, right time.Time) int { return left.Compare(right) })
	prototype := owned[0].bars[0].Close
	sourceIndexes := make([][]int, len(owned))
	closePrices := make([][]num.Num, len(owned))
	for position, source := range owned {
		sourceIndexes[position] = make([]int, len(common))
		closePrices[position] = make([]num.Num, len(common))
		for index, end := range common {
			sourceIndex := indexesByEndTime[position][end]
			sourceIndexes[position][index] = sourceIndex
			closePrices[position][index] = portfolioConvertNum(prototype, source.bars[sourceIndex].Close)
		}
	}
	return &PortfolioSeries{
		assets: assets, assetPositions: positions, ownedSeries: owned, endTimes: common,
		sourceIndexes: sourceIndexes, closePrices: closePrices, prototype: prototype,
	}, nil
}

// Assets 返回投资组合资产顺序。
func (p *PortfolioSeries) Assets() []string { return slices.Clone(p.assets) }

// BeginIndex 返回首个对齐索引，始终为零。
func (p *PortfolioSeries) BeginIndex() int { return 0 }

// EndIndex 返回最后一个对齐索引。
func (p *PortfolioSeries) EndIndex() int { return len(p.endTimes) - 1 }

// BarCount 返回对齐 K 线数量。
func (p *PortfolioSeries) BarCount() int { return len(p.endTimes) }

// EndTimes 返回按时间顺序对齐的 K 线结束时间。
func (p *PortfolioSeries) EndTimes() []time.Time { return slices.Clone(p.endTimes) }

// NumPrototype 返回用于投资组合会计的数值域原型。
func (p *PortfolioSeries) NumPrototype() num.Num { return p.prototype }

// ToPortfolioNum 将数值转换到投资组合的数值域；非有限值映射为 NaN。
func (p *PortfolioSeries) ToPortfolioNum(value num.Num) num.Num {
	return portfolioConvertNum(p.prototype, value)
}

func (p *PortfolioSeries) position(asset string) (int, error) {
	position, ok := p.assetPositions[asset]
	if !ok {
		return 0, fmt.Errorf("资产不在投资组合序列中：%s", asset)
	}
	return position, nil
}

func (p *PortfolioSeries) requireIndex(index int) error {
	if index < 0 || index >= len(p.endTimes) {
		return fmt.Errorf("索引必须位于 [0, %d]，实际为 %d", p.EndIndex(), index)
	}
	return nil
}

// BarSeries 返回资产完整源历史的独立副本。
func (p *PortfolioSeries) BarSeries(asset string) (*Series, error) {
	position, err := p.position(asset)
	if err != nil {
		return nil, err
	}
	return &Series{bars: slices.Clone(p.ownedSeries[position].bars)}, nil
}

// SourceIndex 返回对齐索引对应的资产源行情索引。
func (p *PortfolioSeries) SourceIndex(asset string, index int) (int, error) {
	position, err := p.position(asset)
	if err != nil {
		return 0, err
	}
	if err := p.requireIndex(index); err != nil {
		return 0, err
	}
	return p.sourceIndexes[position][index], nil
}

// Bar 返回资产在对齐索引处的独立 K 线副本。
func (p *PortfolioSeries) Bar(asset string, index int) (Bar, error) {
	position, err := p.position(asset)
	if err != nil {
		return Bar{}, err
	}
	if err := p.requireIndex(index); err != nil {
		return Bar{}, err
	}
	return p.ownedSeries[position].bars[p.sourceIndexes[position][index]], nil
}

// ClosePrice 返回资产在对齐索引处的投资组合数值域收盘价。
func (p *PortfolioSeries) ClosePrice(asset string, index int) (num.Num, error) {
	position, err := p.position(asset)
	if err != nil {
		return num.NaN(), err
	}
	if err := p.requireIndex(index); err != nil {
		return num.NaN(), err
	}
	return p.closePrices[position][index], nil
}

func (p *PortfolioSeries) closePriceAt(position, index int) num.Num {
	return p.closePrices[position][index]
}

func (p *PortfolioSeries) timePeriod(index int) time.Duration {
	return p.ownedSeries[0].bars[p.sourceIndexes[0][index]].Period
}

// PortfolioAssetValue 是保持资产顺序的数值条目。
type PortfolioAssetValue struct {
	Asset string
	Value num.Num
}

// PortfolioWeight 是构造静态配置时的资产目标权重输入。
type PortfolioWeight struct {
	Asset  string
	Weight num.Num
}

// PortfolioAllocation 保存仅做多的静态目标权重，剩余权重为现金。
type PortfolioAllocation struct {
	weights     []PortfolioAssetValue
	positions   map[string]int
	totalWeight num.Num
	zero        num.Num
	one         num.Num
}

func portfolioDecimal16(value num.Num) (num.Num, error) {
	if !finiteNumber(value) {
		return num.NaN(), errors.New("目标权重必须有限")
	}
	return num.ParsePrecision(value.String(), 16)
}

// NewPortfolioAllocation 按给定顺序构造直接目标权重配置。
func NewPortfolioAllocation(weights []PortfolioWeight) (*PortfolioAllocation, error) {
	if len(weights) == 0 {
		return nil, errors.New("targetWeights 不能为空")
	}
	zero, one := num.Int(0), num.Int(1)
	normalized := make([]PortfolioAssetValue, 0, len(weights))
	positions := map[string]int{}
	total := zero
	for _, entry := range weights {
		if strings.TrimSpace(entry.Asset) == "" {
			return nil, errors.New("资产名称不能为空")
		}
		if _, exists := positions[entry.Asset]; exists {
			return nil, fmt.Errorf("目标权重资产重复：%s", entry.Asset)
		}
		weight, err := portfolioDecimal16(entry.Weight)
		if err != nil {
			return nil, fmt.Errorf("资产 %s 的目标权重无效：%w", entry.Asset, err)
		}
		if weight.Less(zero) {
			return nil, fmt.Errorf("资产 %s 的目标权重不能为负", entry.Asset)
		}
		positions[entry.Asset] = len(normalized)
		normalized = append(normalized, PortfolioAssetValue{Asset: entry.Asset, Value: weight})
		total = total.Add(weight)
	}
	epsilon := portfolioEpsilon(zero)
	if one.Add(epsilon).Less(total) {
		return nil, fmt.Errorf("目标权重之和必须不大于 1，实际为 %s", total.String())
	}
	if one.Less(total) {
		for i := range normalized {
			normalized[i].Value = normalized[i].Value.Div(total)
		}
		total = one
	}
	return &PortfolioAllocation{weights: normalized, positions: positions, totalWeight: total, zero: zero, one: one}, nil
}

// NewNormalizedPortfolioAllocation 将相对权重归一化为总和为一，并合并重复资产。
func NewNormalizedPortfolioAllocation(weighted []WeightedValue[string]) (*PortfolioAllocation, error) {
	if len(weighted) == 0 {
		return nil, errors.New("weightedAssets 不能为空")
	}
	zero, one := num.Int(0), num.Int(1)
	converted := make([]WeightedValue[string], len(weighted))
	total := zero
	for i, item := range weighted {
		if strings.TrimSpace(item.Value) == "" {
			return nil, errors.New("资产名称不能为空")
		}
		weight, err := portfolioDecimal16(item.Weight)
		if err != nil {
			return nil, fmt.Errorf("资产 %s 的权重无效：%w", item.Value, err)
		}
		if weight.Less(zero) {
			return nil, fmt.Errorf("资产 %s 的权重不能为负", item.Value)
		}
		converted[i] = WeightedValue[string]{Value: item.Value, Weight: weight}
		total = total.Add(weight)
	}
	if total.IsZero() {
		return nil, errors.New("权重之和必须大于零")
	}
	normalized := make([]PortfolioAssetValue, 0, len(weighted))
	positions := map[string]int{}
	for _, item := range converted {
		weight := item.Weight.Div(total)
		if position, exists := positions[item.Value]; exists {
			normalized[position].Value = normalized[position].Value.Add(weight)
		} else {
			positions[item.Value] = len(normalized)
			normalized = append(normalized, PortfolioAssetValue{Asset: item.Value, Value: weight})
		}
	}
	finalTotal := zero
	for _, item := range normalized {
		finalTotal = finalTotal.Add(item.Value)
	}
	return &PortfolioAllocation{weights: normalized, positions: positions, totalWeight: finalTotal, zero: zero, one: one}, nil
}

// TargetWeights 按配置顺序返回资产目标权重。
func (a *PortfolioAllocation) TargetWeights() []PortfolioAssetValue {
	return slices.Clone(a.weights)
}

// GetTargetWeight 返回资产权重，未配置资产返回零。
func (a *PortfolioAllocation) GetTargetWeight(asset string) num.Num {
	if strings.TrimSpace(asset) == "" {
		panic("资产名称不能为空")
	}
	if position, ok := a.positions[asset]; ok {
		return a.weights[position].Value
	}
	return a.zero
}

// TotalWeight 返回目标权重总和。
func (a *PortfolioAllocation) TotalWeight() num.Num { return a.totalWeight }

// CashWeight 返回现金目标权重。
func (a *PortfolioAllocation) CashWeight() num.Num { return a.one.Sub(a.totalWeight) }

func (a *PortfolioAllocation) String() string {
	var out strings.Builder
	out.WriteString("PortfolioAllocation{")
	for _, entry := range a.weights {
		out.WriteString(entry.Asset)
		out.WriteByte('=')
		out.WriteString(entry.Value.String())
		out.WriteString(", ")
	}
	out.WriteString("cash=")
	out.WriteString(a.CashWeight().String())
	out.WriteByte('}')
	return out.String()
}

// PortfolioRebalanceStatus 描述某根 K 线的再平衡结果。
type PortfolioRebalanceStatus uint8

const (
	PortfolioNotScheduled PortfolioRebalanceStatus = iota
	PortfolioRebalanceCompleted
	PortfolioRebalancePartial
	PortfolioRebalanceSkipped
)

func (s PortfolioRebalanceStatus) String() string {
	switch s {
	case PortfolioNotScheduled:
		return "NOT_SCHEDULED"
	case PortfolioRebalanceCompleted:
		return "COMPLETED"
	case PortfolioRebalancePartial:
		return "PARTIAL"
	case PortfolioRebalanceSkipped:
		return "SKIPPED"
	default:
		return "UNKNOWN"
	}
}

// PortfolioSnapshot 是某根对齐 K 线收盘后的不可变投资组合状态。
type PortfolioSnapshot struct {
	Index           int
	EndTime         time.Time
	Prices          []PortfolioAssetValue
	Holdings        []PortfolioAssetValue
	Cash            num.Num
	PortfolioValue  num.Num
	PeriodReturn    num.Num
	TransactionCost num.Num
	TradedNotional  num.Num
	Turnover        num.Num
	RebalanceStatus PortfolioRebalanceStatus
	pricesByAsset   map[string]int
	holdingsByAsset map[string]int
}

func newPortfolioSnapshot(index int, endTime time.Time, prices, holdings []PortfolioAssetValue, cash, value, periodReturn, cost, traded, turnover num.Num, status PortfolioRebalanceStatus) PortfolioSnapshot {
	pricesCopy, holdingsCopy := slices.Clone(prices), slices.Clone(holdings)
	pricesByAsset, holdingsByAsset := map[string]int{}, map[string]int{}
	for i, item := range pricesCopy {
		pricesByAsset[item.Asset] = i
	}
	for i, item := range holdingsCopy {
		holdingsByAsset[item.Asset] = i
	}
	return PortfolioSnapshot{
		Index: index, EndTime: endTime, Prices: pricesCopy, Holdings: holdingsCopy, Cash: cash,
		PortfolioValue: value, PeriodReturn: periodReturn, TransactionCost: cost, TradedNotional: traded,
		Turnover: turnover, RebalanceStatus: status, pricesByAsset: pricesByAsset, holdingsByAsset: holdingsByAsset,
	}
}

func (s PortfolioSnapshot) Price(asset string) (num.Num, error) {
	i, ok := s.pricesByAsset[asset]
	if !ok {
		return num.NaN(), fmt.Errorf("资产不在该投资组合中：%s", asset)
	}
	return s.Prices[i].Value, nil
}

func (s PortfolioSnapshot) Holding(asset string) (num.Num, error) {
	i, ok := s.holdingsByAsset[asset]
	if !ok {
		return num.NaN(), fmt.Errorf("资产不在该投资组合中：%s", asset)
	}
	return s.Holdings[i].Value, nil
}

// AssetValue 返回指定资产的市值。
func (s PortfolioSnapshot) AssetValue(asset string) (num.Num, error) {
	i, ok := s.holdingsByAsset[asset]
	if !ok {
		return num.NaN(), fmt.Errorf("资产不在该投资组合中：%s", asset)
	}
	return s.Prices[i].Value.Mul(s.Holdings[i].Value), nil
}

// AssetWeight 返回指定资产占投资组合价值的权重。
func (s PortfolioSnapshot) AssetWeight(asset string) (num.Num, error) {
	value, err := s.AssetValue(asset)
	if err != nil {
		return num.NaN(), err
	}
	if s.PortfolioValue.IsZero() {
		return s.PortfolioValue.FromFloat(0), nil
	}
	return value.Div(s.PortfolioValue), nil
}

// AssetWeights 按投资组合顺序返回资产权重。
func (s PortfolioSnapshot) AssetWeights() []PortfolioAssetValue {
	result := make([]PortfolioAssetValue, len(s.Holdings))
	zero := s.PortfolioValue.FromFloat(0)
	for i, item := range s.Holdings {
		var weight num.Num
		if s.PortfolioValue.IsZero() {
			weight = zero
		} else {
			weight = s.Prices[i].Value.Mul(item.Value).Div(s.PortfolioValue)
		}
		result[i] = PortfolioAssetValue{Asset: item.Asset, Value: weight}
	}
	return result
}

// CashWeight 返回现金占投资组合价值的权重。
func (s PortfolioSnapshot) CashWeight() num.Num {
	if s.PortfolioValue.IsZero() {
		return s.PortfolioValue.FromFloat(0)
	}
	return s.Cash.Div(s.PortfolioValue)
}

// PortfolioRebalanceContext 是再平衡策略在交易前看到的只读状态。
type PortfolioRebalanceContext struct {
	Series         *PortfolioSeries
	Index          int
	units          []num.Num
	cash           num.Num
	portfolioValue num.Num
	targetWeights  []num.Num
	maxDrift       *num.Num
}

func (c PortfolioRebalanceContext) EndTime() time.Time      { return c.Series.endTimes[c.Index] }
func (c PortfolioRebalanceContext) PortfolioValue() num.Num { return c.portfolioValue }

func (c PortfolioRebalanceContext) position(asset string) (int, error) {
	for i, name := range c.Series.assets {
		if name == asset {
			return i, nil
		}
	}
	return 0, fmt.Errorf("资产不在该投资组合中：%s", asset)
}

func (c PortfolioRebalanceContext) AssetWeight(asset string) (num.Num, error) {
	position, err := c.position(asset)
	if err != nil {
		return num.NaN(), err
	}
	return c.weight(c.Series.closePriceAt(position, c.Index).Mul(c.units[position])), nil
}

func (c PortfolioRebalanceContext) TargetWeight(asset string) (num.Num, error) {
	position, err := c.position(asset)
	if err != nil {
		return num.NaN(), err
	}
	return c.targetWeights[position], nil
}

func (c PortfolioRebalanceContext) CashWeight() num.Num { return c.weight(c.cash) }

func (c PortfolioRebalanceContext) weight(value num.Num) num.Num {
	if c.portfolioValue.IsZero() {
		return c.portfolioValue.FromFloat(0)
	}
	return value.Div(c.portfolioValue)
}

// MaxDrift 返回资产和现金相对目标权重的最大绝对偏差。
func (c PortfolioRebalanceContext) MaxDrift() num.Num {
	if c.maxDrift != nil {
		return *c.maxDrift
	}
	zero := c.portfolioValue.FromFloat(0)
	one := c.portfolioValue.FromFloat(1)
	targetCash := one
	drift := zero
	for position := range c.units {
		weight := c.weight(c.Series.closePriceAt(position, c.Index).Mul(c.units[position]))
		drift = drift.Max(weight.Sub(c.targetWeights[position]).Abs())
		targetCash = targetCash.Sub(c.targetWeights[position])
	}
	drift = drift.Max(c.weight(c.cash).Sub(targetCash).Abs())
	c.maxDrift = &drift
	return drift
}

// RebalancePolicy 决定哪些对齐 K 线执行向目标配置的交易。
type RebalancePolicy func(PortfolioRebalanceContext) bool

func (p RebalancePolicy) Or(other RebalancePolicy) RebalancePolicy {
	if other == nil {
		panic("其他再平衡策略不能为空")
	}
	return func(context PortfolioRebalanceContext) bool { return p(context) || other(context) }
}

func (p RebalancePolicy) And(other RebalancePolicy) RebalancePolicy {
	if other == nil {
		panic("其他再平衡策略不能为空")
	}
	return func(context PortfolioRebalanceContext) bool { return p(context) && other(context) }
}

func RebalanceAtStart() RebalancePolicy {
	return func(context PortfolioRebalanceContext) bool { return context.Index == 0 }
}

func RebalanceEveryBar() RebalancePolicy {
	return func(PortfolioRebalanceContext) bool { return true }
}

func RebalanceEveryNthBar(n int) (RebalancePolicy, error) {
	if n <= 0 {
		return nil, errors.New("n 必须大于零")
	}
	return func(context PortfolioRebalanceContext) bool { return context.Index%n == 0 }, nil
}

func RebalanceOnIndexes(indexes ...int) (RebalancePolicy, error) {
	set := map[int]bool{}
	for _, index := range indexes {
		if index < 0 {
			return nil, fmt.Errorf("索引不能为负：%d", index)
		}
		set[index] = true
	}
	return func(context PortfolioRebalanceContext) bool { return set[context.Index] }, nil
}

// PortfolioCalendarUnit 是日历再平衡支持的周期单位。
type PortfolioCalendarUnit uint8

const (
	PortfolioCalendarDay PortfolioCalendarUnit = iota
	PortfolioCalendarWeek
	PortfolioCalendarMonth
	PortfolioCalendarQuarter
	PortfolioCalendarYear
)

func portfolioCalendarPeriodKey(moment time.Time, unit PortfolioCalendarUnit, location *time.Location) int64 {
	if location == nil {
		location = time.UTC
	}
	local := moment.In(location)
	date := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	switch unit {
	case PortfolioCalendarDay:
		return date.Unix() / 86400
	case PortfolioCalendarWeek:
		offset := (int(date.Weekday()) + 6) % 7
		return date.AddDate(0, 0, -offset).Unix() / 86400
	case PortfolioCalendarMonth:
		return int64(date.Year()*12 + int(date.Month()))
	case PortfolioCalendarQuarter:
		return int64(date.Year()*4 + (int(date.Month())-1)/3)
	case PortfolioCalendarYear:
		return int64(date.Year())
	default:
		panic("不支持的日历再平衡单位")
	}
}

// RebalanceFirstBarOf 在每个日历周期首根对齐 K 线再平衡，首根 K 线始终触发。
func RebalanceFirstBarOf(unit PortfolioCalendarUnit, location *time.Location) (RebalancePolicy, error) {
	if unit > PortfolioCalendarYear {
		return nil, errors.New("不支持的日历再平衡单位")
	}
	return func(context PortfolioRebalanceContext) bool {
		if context.Index == 0 {
			return true
		}
		current := context.Series.endTimes[context.Index].Add(-time.Nanosecond)
		previous := context.Series.endTimes[context.Index-1].Add(-time.Nanosecond)
		return portfolioCalendarPeriodKey(current, unit, location) != portfolioCalendarPeriodKey(previous, unit, location)
	}, nil
}

func RebalanceWhenDriftExceeds(band float64) (RebalancePolicy, error) {
	if !(band > 0 && band < 1) || math.IsNaN(band) || math.IsInf(band, 0) {
		return nil, fmt.Errorf("band 必须位于 (0, 1)，实际为 %v", band)
	}
	return func(context PortfolioRebalanceContext) bool {
		threshold := context.Series.prototype.FromFloat(band)
		return threshold.Less(context.MaxDrift())
	}, nil
}
