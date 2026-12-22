package analysis

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/datasources"
	"github.com/biuware/ta4go/num"
)

const (
	TrendLineDefaultLookback     = 200
	TrendLineDefaultSurrounding  = 5
	TrendLineFractalPreceding    = 5
	TrendLineFractalFollowing    = 5
	TrendLineFractalAllowedEqual = 0
	TrendLineHeadroomSwingLimit  = ta.DefaultMaxTrendLineSwingPoints / 2
	TrendLineHeadroomPairLimit   = ta.DefaultMaxTrendLineCandidatePairs / 2
)

// TrendLineDataset 绑定资源名称和已加载行情。
type TrendLineDataset struct {
	Name   string
	Series *ta.Series
}

// TrendLineSwingStats 是滚动回溯窗口内观测到的摆动点与候选对峰值。
type TrendLineSwingStats struct{ MaxSwings, MaxPairs int }

// TrendLineHeadroomObservation 保存一个数据集、方法和价格侧的容量余量观察。
type TrendLineHeadroomObservation struct {
	DatasetName string              `json:"datasetName"`
	Method      string              `json:"method"`
	Side        string              `json:"side"`
	Lookback    int                 `json:"lookback"`
	Stats       TrendLineSwingStats `json:"stats"`
}

// TrendLineHeadroomSummary 汇总全部观察的最大摆动点与候选对。
type TrendLineHeadroomSummary struct {
	Datasets, MaxSwings, MaxPairs, SwingCap, PairCap, SwingLimit, PairLimit int
}

// RecentEthSeries 保存一个聚合成交周期的 ETH 行情。
type RecentEthSeries struct {
	Duration time.Duration
	Series   *ta.Series
}

// SwingObservation 保存某周期与检测方法的摆动点计数和首末确认位置。
type SwingObservation struct {
	Duration                                                time.Duration
	Method                                                  string
	HighCount, LowCount                                     int
	LatestHighIndex, LatestLowIndex                         int
	LatestHighConfirmationIndex, LatestLowConfirmationIndex int
}

// TrendLineSwingResult 保存容量验证和近期 ETH 摆动观察。
type TrendLineSwingResult struct {
	Headroom    []TrendLineHeadroomObservation
	Summary     TrendLineHeadroomSummary
	RecentEth   []RecentEthSeries
	SwingReport []SwingObservation
}

func swingMethodName(method ta.SwingMethod) string {
	switch method {
	case ta.SwingMethodFractal:
		return "FRACTAL"
	case ta.SwingMethodZigZag:
		return "ZIGZAG"
	case ta.SwingMethodAdaptiveZigZag:
		return "ADAPTIVE_ZIGZAG"
	case ta.SwingMethodSlopeChange:
		return "SLOPE_CHANGE"
	case ta.SwingMethodProminence:
		return "PROMINENCE"
	case ta.SwingMethodConsensus:
		return "CONSENSUS"
	default:
		return "CUSTOM"
	}
}

func trendLineSwingMethods(series *ta.Series) []ta.SwingPair {
	return []ta.SwingPair{
		ta.RecentSwings.Default(series), ta.RecentSwings.Fractal(series, 3, 3, 0),
		ta.RecentSwings.AdaptiveZigZag(series), ta.RecentSwings.SlopeChange(series),
		ta.RecentSwings.Prominence(series), ta.RecentSwings.Consensus(series),
	}
}

func validSwingPrice(value num.Num) bool {
	if value.IsNaN() {
		return false
	}
	if value.IsDouble() && (value.Float64() != value.Float64() || value.Float64() > 1e308 || value.Float64() < -1e308) {
		return false
	}
	return true
}

func validateSwingIndexes(series *ta.Series, indexes []int) error {
	previous := -1
	for _, index := range indexes {
		if index < 0 || index >= series.Len() {
			return fmt.Errorf("摆动索引 %d 超出 [0, %d]", index, series.Len()-1)
		}
		if previous >= 0 && index <= previous {
			return fmt.Errorf("摆动索引必须严格递增，发现 %d 后出现 %d", previous, index)
		}
		previous = index
	}
	return nil
}

func analyzeTrendLineSwings(series *ta.Series, swing ta.RecentSwingIndicator, side string, lookback int) (TrendLineSwingStats, error) {
	price := swing.PriceIndicator()
	begin, endIndex := 0, series.Len()-1
	if err := validateSwingIndexes(series, swing.SwingPointIndexesUpTo(endIndex)); err != nil {
		return TrendLineSwingStats{}, err
	}
	_ = swing.Value(endIndex)
	maxSwings := 0
	for end := begin; end <= endIndex; end++ {
		_ = swing.Value(end)
		windowStart := max(begin, end-lookback+1)
		swingCount := 0
		points := swing.SwingPointIndexesUpTo(end)
		for _, swingIndex := range slices.Backward(points) {

			if swingIndex < windowStart {
				break
			}
			valid := validSwingPrice(price.Value(swingIndex))
			if !valid && swingIndex >= 0 && swingIndex < series.Len() {
				bar := series.Bar(swingIndex)
				if side == "SUPPORT" {
					valid = validSwingPrice(bar.Low)
				} else {
					valid = validSwingPrice(bar.High)
				}
			}
			if valid {
				swingCount++
			}
		}
		maxSwings = max(maxSwings, swingCount)
	}
	maxPairs := 0
	if maxSwings >= 2 {
		maxPairs = maxSwings * (maxSwings - 1) / 2
	}
	return TrendLineSwingStats{MaxSwings: maxSwings, MaxPairs: maxPairs}, nil
}

// AnalyzeTrendLineHeadroom 计算单个数据集的分形与 ZigZag 摆动峰值，并验证默认容量余量。
func AnalyzeTrendLineHeadroom(dataset TrendLineDataset) ([]TrendLineHeadroomObservation, error) {
	if dataset.Series == nil || dataset.Series.Len() == 0 {
		return nil, fmt.Errorf("趋势线容量数据集 %s 为空", dataset.Name)
	}
	series := dataset.Series
	lookback := min(series.Len(), TrendLineDefaultLookback)
	fractalLows, err := ta.NewRecentFractalSwingLowIndicator(series.Low(), TrendLineFractalPreceding, TrendLineFractalFollowing, TrendLineFractalAllowedEqual)
	if err != nil {
		return nil, err
	}
	fractalHighs, err := ta.NewRecentFractalSwingHighIndicator(series.High(), TrendLineFractalPreceding, TrendLineFractalFollowing, TrendLineFractalAllowedEqual)
	if err != nil {
		return nil, err
	}
	zigzagLows, err := ta.NewRecentZigZagSwingLowIndicator(series)
	if err != nil {
		return nil, err
	}
	zigzagHighs, err := ta.NewRecentZigZagSwingHighIndicator(series)
	if err != nil {
		return nil, err
	}
	specs := []struct {
		method string
		side   string
		swing  ta.RecentSwingIndicator
	}{
		{"FRACTAL", "SUPPORT", fractalLows}, {"FRACTAL", "RESISTANCE", fractalHighs},
		{"ZIGZAG", "SUPPORT", zigzagLows}, {"ZIGZAG", "RESISTANCE", zigzagHighs},
	}
	observations := make([]TrendLineHeadroomObservation, 0, len(specs))
	for _, spec := range specs {
		stats, err := analyzeTrendLineSwings(series, spec.swing, spec.side, lookback)
		if err != nil {
			return nil, err
		}
		if stats.MaxSwings > ta.DefaultMaxTrendLineSwingPoints || stats.MaxPairs > ta.DefaultMaxTrendLineCandidatePairs || stats.MaxSwings > TrendLineHeadroomSwingLimit || stats.MaxPairs > TrendLineHeadroomPairLimit {
			return nil, fmt.Errorf("趋势线容量余量不足：dataset=%s method=%s side=%s lookback=%d observed=(%d,%d) limit=(%d,%d)", dataset.Name, spec.method, spec.side, lookback, stats.MaxSwings, stats.MaxPairs, TrendLineHeadroomSwingLimit, TrendLineHeadroomPairLimit)
		}
		observations = append(observations, TrendLineHeadroomObservation{DatasetName: dataset.Name, Method: spec.method, Side: spec.side, Lookback: lookback, Stats: stats})
	}
	return observations, nil
}

// AnalyzeRecentEthSwings 对五个对齐周期逐一运行六种摆动检测方法。
func AnalyzeRecentEthSwings(seriesByDuration []RecentEthSeries) ([]SwingObservation, error) {
	observations := make([]SwingObservation, 0, len(seriesByDuration)*6)
	for _, data := range seriesByDuration {
		if data.Series == nil || data.Series.Len() == 0 {
			return nil, errors.New("ETH 摆动分析需要非空行情")
		}
		end := data.Series.Len() - 1
		for _, pair := range trendLineSwingMethods(data.Series) {
			highs := pair.Highs.SwingPointIndexesUpTo(end)
			lows := pair.Lows.SwingPointIndexesUpTo(end)
			observations = append(observations, SwingObservation{
				Duration: data.Duration, Method: swingMethodName(pair.Method()),
				HighCount: len(highs), LowCount: len(lows), LatestHighIndex: pair.Highs.LatestSwingIndex(end), LatestLowIndex: pair.Lows.LatestSwingIndex(end),
				LatestHighConfirmationIndex: pair.Highs.LatestSwingConfirmationIndex(end), LatestLowConfirmationIndex: pair.Lows.LatestSwingConfirmationIndex(end),
			})
		}
	}
	return observations, nil
}

func loadTrendLineDataset(resourceDir, name string) (*ta.Series, error) {
	path := filepath.Join(resourceDir, name)
	switch filepath.Ext(name) {
	case ".csv":
		if name == "Bitstamp-BTC-USD-PT5M-20131125_20131201.csv" {
			return datasources.LoadBitstampSeries(path)
		}
		return datasources.LoadCSVSeries(path)
	default:
		return datasources.LoadJSONSeriesFromFile(path)
	}
}

// LoadRecentEthSeries 加载并聚合示例使用的五个 ETH 周期。
func LoadRecentEthSeries(resourceDir string) ([]RecentEthSeries, error) {
	required := func(name string) (*ta.Series, error) {
		series, err := datasources.LoadJSONSeriesFromFile(filepath.Join(resourceDir, name))
		if err != nil || series == nil || series.Len() == 0 {
			return nil, fmt.Errorf("必需数据集 %s 缺失或为空：%w", name, err)
		}
		return series, nil
	}
	fiveMinute, err := required("Coinbase-ETH-USD-PT5M-20260721_20260723.json")
	if err != nil {
		return nil, err
	}
	hourly, err := required("Coinbase-ETH-USD-PT1H-20260718_20260723.json")
	if err != nil {
		return nil, err
	}
	fourHour, err := required("Coinbase-ETH-USD-PT4H-20260401_20260723.json")
	if err != nil {
		return nil, err
	}
	daily, err := required("Coinbase-ETH-USD-PT1D-20260101_20260723.json")
	if err != nil {
		return nil, err
	}
	fifteenMinute, err := ta.AggregateBars(fiveMinute, 15*time.Minute)
	if err != nil {
		return nil, err
	}
	return []RecentEthSeries{
		{5 * time.Minute, fiveMinute}, {15 * time.Minute, fifteenMinute}, {time.Hour, hourly},
		{4 * time.Hour, fourHour}, {24 * time.Hour, daily},
	}, nil
}

// RunTrendLineSwingAnalysis 加载全部内置数据并执行入口的两项非图表验证。
func RunTrendLineSwingAnalysis(resourceDir string) (TrendLineSwingResult, error) {
	names := []string{
		"AAPL-PT1D-20130102_20131231.csv", "Bitstamp-BTC-USD-PT5M-20131125_20131201.csv",
		"Binance-ETH-USD-PT5M-20230313_20230315.json", "Coinbase-ETH-USD-PT1D-20241105_20251020.json",
		"Coinbase-ETH-USD-PT1D-20160517_20251028.json",
	}
	result := TrendLineSwingResult{}
	for _, name := range names {
		series, err := loadTrendLineDataset(resourceDir, name)
		if err != nil {
			return TrendLineSwingResult{}, err
		}
		if series == nil || series.Len() == 0 {
			return TrendLineSwingResult{}, fmt.Errorf("必需数据集 %s 缺失或为空", name)
		}
		observations, err := AnalyzeTrendLineHeadroom(TrendLineDataset{name, series})
		if err != nil {
			return TrendLineSwingResult{}, err
		}
		result.Headroom = append(result.Headroom, observations...)
	}
	result.Summary = TrendLineHeadroomSummary{Datasets: len(names), SwingCap: ta.DefaultMaxTrendLineSwingPoints, PairCap: ta.DefaultMaxTrendLineCandidatePairs, SwingLimit: TrendLineHeadroomSwingLimit, PairLimit: TrendLineHeadroomPairLimit}
	for _, observation := range result.Headroom {
		result.Summary.MaxSwings = max(result.Summary.MaxSwings, observation.Stats.MaxSwings)
		result.Summary.MaxPairs = max(result.Summary.MaxPairs, observation.Stats.MaxPairs)
	}
	recent, err := LoadRecentEthSeries(resourceDir)
	if err != nil {
		return TrendLineSwingResult{}, err
	}
	result.RecentEth = recent
	result.SwingReport, err = AnalyzeRecentEthSwings(recent)
	if err != nil {
		return TrendLineSwingResult{}, err
	}
	return result, nil
}

// TrendLineVariants 保存默认、触碰偏差与极值偏差的支撑和阻力趋势线。
type TrendLineVariants struct {
	Support, SupportTouchBiased, SupportExtremeBiased          *ta.TrendLineSupportIndicator
	Resistance, ResistanceTouchBiased, ResistanceExtremeBiased *ta.TrendLineResistanceIndicator
}

// SwingMarkerVariants 保存分形与 ZigZag 四组摆动标记。
type SwingMarkerVariants struct {
	FractalLows, FractalHighs, ZigZagLows, ZigZagHighs *ta.SwingPointMarkerIndicator
}

// TrendLineSwingArtifacts 是图表层消费的非图形分析模型。
type TrendLineSwingArtifacts struct {
	Series     *ta.Series
	TrendLines TrendLineVariants
	Swings     SwingMarkerVariants
}

// BuildTrendLineSwingArtifacts 构造分析图表工件中的指标部分。
func BuildTrendLineSwingArtifacts(series *ta.Series, lookback, surrounding int) (TrendLineSwingArtifacts, error) {
	if series == nil || series.Len() == 0 {
		return TrendLineSwingArtifacts{}, errors.New("趋势线图表分析需要有效行情")
	}
	if lookback < 2 || surrounding < 2 {
		return TrendLineSwingArtifacts{}, errors.New("趋势线回溯与周围 K 线数量至少为二")
	}
	defaultWeights, touchWeights, extremeWeights := ta.DefaultTrendLineScoringWeights(), ta.TouchCountTrendLineWeights(), ta.ExtremeSwingTrendLineWeights()
	trendLines := TrendLineVariants{
		Support:                 ta.NewSeriesTrendLineSupportIndicator(series, surrounding, lookback, defaultWeights),
		SupportTouchBiased:      ta.NewSeriesTrendLineSupportIndicator(series, surrounding, lookback, touchWeights),
		SupportExtremeBiased:    ta.NewSeriesTrendLineSupportIndicator(series, surrounding, lookback, extremeWeights),
		Resistance:              ta.NewSeriesTrendLineResistanceIndicator(series, surrounding, lookback, defaultWeights),
		ResistanceTouchBiased:   ta.NewSeriesTrendLineResistanceIndicator(series, surrounding, lookback, touchWeights),
		ResistanceExtremeBiased: ta.NewSeriesTrendLineResistanceIndicator(series, surrounding, lookback, extremeWeights),
	}
	fractalLows, err := ta.NewRecentFractalSwingLowIndicator(series.Low(), TrendLineFractalPreceding, TrendLineFractalFollowing, TrendLineFractalAllowedEqual)
	if err != nil {
		return TrendLineSwingArtifacts{}, err
	}
	fractalHighs, err := ta.NewRecentFractalSwingHighIndicator(series.High(), TrendLineFractalPreceding, TrendLineFractalFollowing, TrendLineFractalAllowedEqual)
	if err != nil {
		return TrendLineSwingArtifacts{}, err
	}
	zigzagLows, err := ta.NewRecentZigZagSwingLowIndicator(series)
	if err != nil {
		return TrendLineSwingArtifacts{}, err
	}
	zigzagHighs, err := ta.NewRecentZigZagSwingHighIndicator(series)
	if err != nil {
		return TrendLineSwingArtifacts{}, err
	}
	marker := func(swing ta.RecentSwingIndicator) (*ta.SwingPointMarkerIndicator, error) {
		return ta.NewSwingPointMarkerIndicator(series, swing)
	}
	var swings SwingMarkerVariants
	if swings.FractalLows, err = marker(fractalLows); err != nil {
		return TrendLineSwingArtifacts{}, err
	}
	if swings.FractalHighs, err = marker(fractalHighs); err != nil {
		return TrendLineSwingArtifacts{}, err
	}
	if swings.ZigZagLows, err = marker(zigzagLows); err != nil {
		return TrendLineSwingArtifacts{}, err
	}
	if swings.ZigZagHighs, err = marker(zigzagHighs); err != nil {
		return TrendLineSwingArtifacts{}, err
	}
	return TrendLineSwingArtifacts{Series: series, TrendLines: trendLines, Swings: swings}, nil
}

// WarmTrendLineSegments 评估趋势线末端并返回各序列的当前片段，nil 表示无活动片段。
func WarmTrendLineSegments(artifacts TrendLineSwingArtifacts) map[string]*ta.TrendLineSegment {
	end := artifacts.Series.Len() - 1
	result := make(map[string]*ta.TrendLineSegment, 6)
	items := []struct {
		label string
		value *ta.TrendLineIndicator
	}{
		{"Support (default)", artifacts.TrendLines.Support.TrendLineIndicator},
		{"Support (touchCountBiasPreset)", artifacts.TrendLines.SupportTouchBiased.TrendLineIndicator},
		{"Support (extremeSwingBiasPreset)", artifacts.TrendLines.SupportExtremeBiased.TrendLineIndicator},
		{"Resistance (default)", artifacts.TrendLines.Resistance.TrendLineIndicator},
		{"Resistance (touchCountBiasPreset)", artifacts.TrendLines.ResistanceTouchBiased.TrendLineIndicator},
		{"Resistance (extremeSwingBiasPreset)", artifacts.TrendLines.ResistanceExtremeBiased.TrendLineIndicator},
	}
	for _, item := range items {
		_ = item.value.Value(end)
		result[item.label] = item.value.CurrentSegment()
	}
	return result
}
