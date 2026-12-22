package forecast

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/datasources"
	"github.com/biuware/ta4go/num"
)

const (
	BakeoffHorizon         = 4
	BakeoffLookback        = 252
	BakeoffIterations      = 1000
	BakeoffSeed            = int64(42)
	BakeoffEWMADecay       = 0.94
	BakeoffNominalCoverage = 0.90
	BakeoffCheckpointEvery = 250
)

var bakeoffPinballProbabilities = [...]float64{0.05, 0.5, 0.95}

// BakeoffDataset 指定一个固化数据集的路径、展示标签和文件令牌。
type BakeoffDataset struct {
	Resource string `json:"resource"`
	Label    string `json:"dataset"`
	Token    string `json:"token"`
}

// DefaultBakeoffDatasets 返回内置默认的 S&P 500 周线和 ETH 日线数据集。
func DefaultBakeoffDatasets() []BakeoffDataset {
	return []BakeoffDataset{
		{"YahooFinance-SP500-PT7D-19500103_20260730.json", "SP500-weekly", "sp500"},
		{"Coinbase-ETH-USD-PT1D-20160517_20251028.json", "ETH-USD-daily", "eth"},
	}
}

// BakeoffArmSpec 是一种蒙特卡洛校准方案。
type BakeoffArmSpec struct {
	Token  string
	Name   string
	Method ta.ElliottMonteCarloMethod
}

// BakedoffOriginRow 是单个起点上的样本外校准结果。
type BakeoffOriginRow struct {
	Index       int     `json:"index"`
	Regime      int     `json:"regime"`
	CoverageHit float64 `json:"coverageHit"`
	Pinball05   float64 `json:"pinball05"`
	Pinball50   float64 `json:"pinball50"`
	Pinball95   float64 `json:"pinball95"`
	CRPS        float64 `json:"crps"`
}

// BakeoffRegimeResult 汇总低、中、高波动率三分位区间。
type BakeoffRegimeResult struct {
	Regime    string   `json:"regime"`
	Count     int      `json:"count"`
	Coverage  *float64 `json:"coverage"`
	Pinball05 *float64 `json:"pinball05"`
	Pinball50 *float64 `json:"pinball50"`
	Pinball95 *float64 `json:"pinball95"`
	CRPS      *float64 `json:"crps"`
}

// BakeoffArmResult 保存一个方案的整体与分波动状态校准指标。
type BakeoffArmResult struct {
	Name          string                `json:"name"`
	StableCount   int                   `json:"stableCount"`
	UnstableCount int                   `json:"unstableCount"`
	Metrics       []*float64            `json:"metrics"`
	Regimes       []BakeoffRegimeResult `json:"regimes"`
}

// BakeoffResult 是聚合结果 JSON 的顶层对象。
type BakeoffResult struct {
	Dataset       string             `json:"dataset"`
	Resource      string             `json:"resource"`
	Horizon       int                `json:"horizon"`
	Lookback      int                `json:"lookback"`
	Iterations    int                `json:"iterations"`
	Seed          int64              `json:"seed"`
	UsableOrigins int                `json:"usableOrigins"`
	Arms          []BakeoffArmResult `json:"arms"`
}

type bakeoffArmCheckpoint struct {
	Arm           string             `json:"arm"`
	UnstableCount int                `json:"unstableCount"`
	Rows          []BakeoffOriginRow `json:"rows"`
}

// BakeoffArms 创建示例的全部十一种蒙特卡洛方法组合。
func BakeoffArms() ([]BakeoffArmSpec, error) {
	posteriorOverSmoothed := ta.NewEmpiricalNormalInverseGammaForecastMethod().OverSmoothedResiduals()
	normalResidual, err := ta.NewElliottShockPathMonteCarloMethod(ta.ElliottShockNormal, ta.ElliottVolatilityConstant, BakeoffEWMADecay)
	if err != nil {
		return nil, err
	}
	posteriorOverNormal := ta.NewEmpiricalNormalInverseGammaForecastMethod().OverResiduals(normalResidual)
	bootstrap, err := ta.NewElliottShockPathMonteCarloMethod(ta.ElliottShockHistoricalBootstrap, ta.ElliottVolatilityEWMA, BakeoffEWMADecay)
	if err != nil {
		return nil, err
	}
	standardized, err := ta.NewElliottShockPathMonteCarloMethod(ta.ElliottShockStandardizedEmpirical, ta.ElliottVolatilityEWMA, BakeoffEWMADecay)
	if err != nil {
		return nil, err
	}
	normalConstant, err := ta.NewElliottShockPathMonteCarloMethod(ta.ElliottShockNormal, ta.ElliottVolatilityConstant, BakeoffEWMADecay)
	if err != nil {
		return nil, err
	}
	smoothed, err := ta.NewElliottShockPathMonteCarloMethod(ta.ElliottShockSmoothedEmpirical, ta.ElliottVolatilityEWMA, BakeoffEWMADecay)
	if err != nil {
		return nil, err
	}
	nig := ta.NewEmpiricalNormalInverseGammaForecastMethod()
	return []BakeoffArmSpec{
		{"standardized-empirical-ewma", "STANDARDIZED_EMPIRICAL+EWMA", standardized},
		{"normal-constant", "NORMAL+CONSTANT", normalConstant},
		{"historical-bootstrap-ewma", "HISTORICAL_BOOTSTRAP+EWMA", bootstrap},
		{"smoothed-empirical-ewma", "SMOOTHED_EMPIRICAL+EWMA", smoothed},
		{"nig-empirical-priors", "NI-GAMMA", nig},
		{"posterior-smoothed-empirical", "NIG-COMPOSED", posteriorOverSmoothed},
		{"nig-composed-recentvol", "NIG-COMPOSED+RECENTVOL", ta.WidenElliottMonteCarloRecentVolatility(posteriorOverSmoothed)},
		{"nig-composed-ttail", "NIG-COMPOSED+TTAIL", ta.MixElliottMonteCarloStudentT(posteriorOverSmoothed)},
		{"nig-composed-recentvol-ttail", "NIG-COMPOSED+RECENTVOL+TTAIL", ta.MixElliottMonteCarloStudentT(ta.WidenElliottMonteCarloRecentVolatility(posteriorOverSmoothed))},
		{"nig-normal-composed-recentvol-ttail", "NIG-NORMAL+RECENTVOL+TTAIL", ta.MixElliottMonteCarloStudentT(ta.WidenElliottMonteCarloRecentVolatility(posteriorOverNormal))},
		{"ensemble-boot-nig-recentvol-ttail", "ENSEMBLE-BOOT+NIG+RECENTVOL+TTAIL", ta.MixElliottMonteCarloStudentT(ta.WidenElliottMonteCarloRecentVolatility(ta.PoolElliottMonteCarloMethods(bootstrap, posteriorOverSmoothed)))},
	}, nil
}

// BakeoffPercentile 在已排序样本上按线性插值计算分位数。
func BakeoffPercentile(sorted []float64, probability float64) float64 {
	n := len(sorted)
	if n == 0 {
		return math.NaN()
	}
	if n == 1 {
		return sorted[0]
	}
	rank := probability * float64(n-1)
	low, high := int(math.Floor(rank)), int(math.Ceil(rank))
	if low == high {
		return sorted[low]
	}
	weight := rank - float64(low)
	return sorted[low]*(1-weight) + sorted[high]*weight
}

// BakeoffPinball 返回分位数预测在实现值上的 pinball 损失。
func BakeoffPinball(probability, quantile, realized float64) float64 {
	difference := realized - quantile
	return math.Max(probability*difference, (probability-1)*difference)
}

// BakeoffCRPS 从排序后的终端累计对数收益样本计算样本型 CRPS。
func BakeoffCRPS(sorted []float64, realized float64) float64 {
	n := len(sorted)
	if n == 0 {
		return math.NaN()
	}
	meanAbsolute, weighted := 0.0, 0.0
	for k := 1; k <= n; k++ {
		sample := sorted[k-1]
		meanAbsolute += math.Abs(sample - realized)
		weighted += (2*float64(k) - float64(n) - 1) * sample
	}
	return meanAbsolute/float64(n) - weighted/(float64(n)*float64(n))
}

// BakeoffTercileBounds 返回前向波动率的三分位切分边界。
func BakeoffTercileBounds(values []float64) [2]float64 {
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	low := int(math.Floor(float64(len(sorted)) / 3.0))
	high := int(math.Floor(2.0 * float64(len(sorted)) / 3.0))
	return [2]float64{sorted[low], sorted[high]}
}

func bakeoffBucket(value float64, bounds [2]float64) int {
	if value < bounds[0] {
		return 0
	}
	if value < bounds[1] {
		return 1
	}
	return 2
}

func bakeoffForwardVolatility(returns ta.Indicator, index, horizon int) (float64, bool) {
	sumSquares := 0.0
	for i := index + 1; i <= index+horizon; i++ {
		value := returns.Value(i)
		if !forecastFinite(value) {
			return 0, false
		}
		r := value.Float64()
		sumSquares += r * r
	}
	return math.Sqrt(sumSquares / float64(horizon)), true
}

func bakeoffRealizedReturn(returns ta.Indicator, index, horizon int) (num.Num, bool) {
	sum := returns.Series().Bar(0).Close.FromFloat(0)
	for i := index + 1; i <= index+horizon; i++ {
		value := returns.Value(i)
		if !forecastFinite(value) {
			return num.NaN(), false
		}
		sum = sum.Add(value)
	}
	return sum, true
}

func bakeoffValidWindow(returns ta.Indicator, index, lookback int) bool {
	for i := index - lookback + 1; i <= index; i++ {
		if !forecastFinite(returns.Value(i)) {
			return false
		}
	}
	return true
}

type bakeoffCapture struct {
	delegate      ta.ElliottMonteCarloMethod
	allowed       map[int]bool
	rows          map[int]BakeoffOriginRow
	returns       ta.Indicator
	horizon       int
	tercileBounds [2]float64
}

func (c *bakeoffCapture) TerminalReturns(context ta.ElliottMonteCarloContext) []num.Num {
	samples := c.delegate.TerminalReturns(context)
	if !c.allowed[context.Index] || len(samples) == 0 {
		return samples
	}
	values := make([]float64, len(samples))
	for i, sample := range samples {
		if !forecastFinite(sample) {
			return samples
		}
		values[i] = sample.Float64()
	}
	realizedValue, ok := bakeoffRealizedReturn(c.returns, context.Index, c.horizon)
	if !ok || !forecastFinite(realizedValue) {
		return samples
	}
	slices.Sort(values)
	q05, q50, q95 := BakeoffPercentile(values, 0.05), BakeoffPercentile(values, 0.50), BakeoffPercentile(values, 0.95)
	realized := realizedValue.Float64()
	hit := 0.0
	if realized >= q05 && realized <= q95 {
		hit = 1
	}
	forwardVol, ok := bakeoffForwardVolatility(c.returns, context.Index, c.horizon)
	if !ok {
		return samples
	}
	c.rows[context.Index] = BakeoffOriginRow{
		Index: context.Index, Regime: bakeoffBucket(forwardVol, c.tercileBounds), CoverageHit: hit,
		Pinball05: BakeoffPinball(0.05, q05, realized), Pinball50: BakeoffPinball(0.50, q50, realized),
		Pinball95: BakeoffPinball(0.95, q95, realized), CRPS: BakeoffCRPS(values, realized),
	}
	return samples
}

type bakeoffAccumulator struct {
	sampleCount, unstableCount                    int
	coverageHits, pinball05, pinball50, pinball95 float64
	crps                                          float64
	rows                                          []BakeoffOriginRow
}

func nullableFloat(value float64) *float64 {
	if math.IsNaN(value) {
		return nil
	}
	return new(value)
}

func (a *bakeoffAccumulator) toResult(name string) BakeoffArmResult {
	mean := func(value float64) *float64 {
		if a.sampleCount == 0 {
			return nil
		}
		return nullableFloat(value / float64(a.sampleCount))
	}
	metrics := []*float64{mean(a.coverageHits), mean(a.pinball05), mean(a.pinball50), mean(a.pinball95), mean(a.crps)}
	regimes := make([]BakeoffRegimeResult, 3)
	names := [...]string{"low", "mid", "high"}
	for regime := range 3 {
		count := 0
		coverageHits, pinball05, pinball50, pinball95, crps := 0.0, 0.0, 0.0, 0.0, 0.0
		for _, row := range a.rows {
			if row.Regime != regime {
				continue
			}
			count++
			coverageHits += row.CoverageHit
			pinball05 += row.Pinball05
			pinball50 += row.Pinball50
			pinball95 += row.Pinball95
			crps += row.CRPS
		}
		summary := BakeoffRegimeResult{Regime: names[regime], Count: count}
		if count > 0 {
			summary.Coverage = nullableFloat(coverageHits / float64(count))
			summary.Pinball05 = nullableFloat(pinball05 / float64(count))
			summary.Pinball50 = nullableFloat(pinball50 / float64(count))
			summary.Pinball95 = nullableFloat(pinball95 / float64(count))
			summary.CRPS = nullableFloat(crps / float64(count))
		}
		regimes[regime] = summary
	}
	return BakeoffArmResult{Name: name, StableCount: a.sampleCount, UnstableCount: a.unstableCount, Metrics: metrics, Regimes: regimes}
}

func bakeoffWriteJSONAtomic(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, data, 0o644); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

func bakeoffEvaluateArm(arm BakeoffArmSpec, returns ta.Indicator, state *ta.EWMAReturnForecastStateIndicator, origins []int, bounds [2]float64, horizon int, checkpoint string) (BakeoffArmResult, error) {
	allowed := make(map[int]bool, len(origins))
	for _, index := range origins {
		allowed[index] = true
	}
	capture := &bakeoffCapture{delegate: arm.Method, allowed: allowed, rows: make(map[int]BakeoffOriginRow), returns: returns, horizon: horizon, tercileBounds: bounds}
	projection, err := ta.NewMonteCarloReturnProjectionBuilder(state).Horizon(horizon).IterationCount(BakeoffIterations).
		LookbackBarCount(BakeoffLookback).Seed(BakeoffSeed).MonteCarloMethod(capture).ForecastIndexes(origins...).Build()
	if err != nil {
		return BakeoffArmResult{}, err
	}
	accumulator := bakeoffAccumulator{}
	for evaluated, index := range origins {
		row, captured := capture.rows[index]
		if !projection.Value(index).Stable || !captured {
			accumulator.unstableCount++
		} else {
			accumulator.sampleCount++
			accumulator.coverageHits += row.CoverageHit
			accumulator.pinball05 += row.Pinball05
			accumulator.pinball50 += row.Pinball50
			accumulator.pinball95 += row.Pinball95
			accumulator.crps += row.CRPS
			accumulator.rows = append(accumulator.rows, row)
		}
		if (evaluated+1)%BakeoffCheckpointEvery == 0 {
			if err := bakeoffWriteJSONAtomic(checkpoint, bakeoffArmCheckpoint{Arm: arm.Name, UnstableCount: accumulator.unstableCount, Rows: slices.Clone(accumulator.rows)}); err != nil {
				return BakeoffArmResult{}, err
			}
		}
	}
	if len(accumulator.rows) > 0 || accumulator.unstableCount > 0 {
		if err := bakeoffWriteJSONAtomic(checkpoint, bakeoffArmCheckpoint{Arm: arm.Name, UnstableCount: accumulator.unstableCount, Rows: slices.Clone(accumulator.rows)}); err != nil {
			return BakeoffArmResult{}, err
		}
	}
	return accumulator.toResult(arm.Name), nil
}

// RunBakeoffDataset 在给定固化数据上评估全部方案并写出同名 JSON 检查点与聚合文件。
// decisionCap 为零表示使用所有可用起点，等价于无参数运行。
func RunBakeoffDataset(dataset BakeoffDataset, decisionCap int, outputDirectory string) (BakeoffResult, error) {
	if decisionCap < 0 {
		return BakeoffResult{}, errors.New("decision cap 必须大于等于零")
	}
	series, err := datasources.LoadJSONSeriesFromFile(dataset.Resource)
	if err != nil {
		return BakeoffResult{}, err
	}
	if series == nil {
		return BakeoffResult{}, fmt.Errorf("%s 资源不可用", dataset.Resource)
	}
	returns := series.Close().LogReturn(1)
	state := ta.NewEWMAReturnForecastStateIndicator(returns)
	arms, err := BakeoffArms()
	if err != nil {
		return BakeoffResult{}, err
	}
	lastDecision := series.Len() - 1 - BakeoffHorizon
	firstDecision := max(BakeoffLookback, state.UnstableBars())
	if decisionCap > 0 {
		firstDecision = max(firstDecision, lastDecision-decisionCap+1)
	}
	if firstDecision > lastDecision {
		return BakeoffResult{Dataset: dataset.Label, Resource: dataset.Resource, Horizon: BakeoffHorizon, Lookback: BakeoffLookback, Iterations: BakeoffIterations, Seed: BakeoffSeed}, nil
	}
	var forwardVols []float64
	var origins []int
	for index := firstDecision; index <= lastDecision; index++ {
		forwardVol, ok := bakeoffForwardVolatility(returns, index, BakeoffHorizon)
		if !ok {
			continue
		}
		value := state.Value(index)
		moments := value.MomentValues()
		if !moments.Stable || moments.SourceIndex != index || !bakeoffValidWindow(returns, index, BakeoffLookback) {
			continue
		}
		forwardVols = append(forwardVols, forwardVol)
		origins = append(origins, index)
	}
	result := BakeoffResult{Dataset: dataset.Label, Resource: dataset.Resource, Horizon: BakeoffHorizon, Lookback: BakeoffLookback, Iterations: BakeoffIterations, Seed: BakeoffSeed, UsableOrigins: len(origins)}
	if len(origins) == 0 {
		return result, nil
	}
	if outputDirectory == "" {
		outputDirectory = filepath.Join("temp", "walk-forward-calibration")
	}
	if err := os.MkdirAll(outputDirectory, 0o755); err != nil {
		return BakeoffResult{}, fmt.Errorf("创建校准输出目录失败：%w", err)
	}
	bounds := BakeoffTercileBounds(forwardVols)
	for _, arm := range arms {
		checkpoint := filepath.Join(outputDirectory, dataset.Token+"-"+arm.Token+".json")
		armResult, err := bakeoffEvaluateArm(arm, returns, state, origins, bounds, BakeoffHorizon, checkpoint)
		if err != nil {
			return BakeoffResult{}, fmt.Errorf("评估 %s 失败：%w", arm.Name, err)
		}
		result.Arms = append(result.Arms, armResult)
	}
	if err := bakeoffWriteJSONAtomic(filepath.Join(outputDirectory, dataset.Token+"-bakeoff.json"), result); err != nil {
		return BakeoffResult{}, fmt.Errorf("写入聚合校准结果失败：%w", err)
	}
	return result, nil
}

// RunWalkForwardCalibrationBakeoff 按给定顺序运行数据集，resourceRoot 非空时解析默认相对资源名。
func RunWalkForwardCalibrationBakeoff(decisionCap int, outputDirectory, resourceRoot string, datasets []BakeoffDataset) ([]BakeoffResult, error) {
	if decisionCap < 0 {
		return nil, errors.New("decision cap 必须大于等于零")
	}
	if len(datasets) == 0 {
		datasets = DefaultBakeoffDatasets()
	}
	results := make([]BakeoffResult, 0, len(datasets))
	for _, dataset := range datasets {
		resolved := dataset
		if resourceRoot != "" {
			resolved.Resource = filepath.Join(resourceRoot, dataset.Resource)
		}
		result, err := RunBakeoffDataset(resolved, decisionCap, outputDirectory)
		if err != nil {
			return nil, err
		}
		// 聚合 JSON 保留示例的原始资源名，便于与基准结果直接比较。
		result.Resource = dataset.Resource
		results = append(results, result)
	}
	return results, nil
}
