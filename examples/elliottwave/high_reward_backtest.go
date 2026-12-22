package elliottwave

import (
	"errors"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/datasources"
	"github.com/biuware/ta4go/examples/strategies"
	"github.com/biuware/ta4go/num"
)

const DefaultHighRewardBacktestResource = "Binance-ETH-USD-PT5M-20230313_20230315.json"

// HighRewardBacktestResult 保存一组经验 Elliott 策略设置的成交与绩效结果。
type HighRewardBacktestResult struct {
	Label        string
	Settings     strategies.HighRewardElliottSettings
	Record       ta.Record
	NetProfit    num.Num
	GrossReturn  num.Num
	ProfitFactor num.Num
	MaxDrawdown  num.Num
	WinRate      num.Num
	Expectancy   num.Num
}

// DefaultHighRewardBacktestSpecs 返回四组固定的回测参数。
func DefaultHighRewardBacktestSpecs() []HighRewardBacktestResult {
	specs := []struct {
		label         string
		probability   float64
		fixedStop     float64
		target        float64
		atrMultiplier float64
		timeoutBars   int
	}{
		{"balanced", 0.55, 1.5, 4.0, 3.0, 360},
		{"broad analogs", 0.45, 1.8, 4.5, 3.5, 480},
		{"fast turns", 0.50, 1.2, 3.0, 2.5, 240},
		{"concentrated", 0.70, 1.0, 5.0, 2.5, 300},
	}
	results := make([]HighRewardBacktestResult, len(specs))
	for i, spec := range specs {
		forecast := ta.EmpiricalForecastSettings{
			Degree: ta.ElliottSubMinuette, TrainingLookbackBars: 2880, NeighborCount: 48,
			MinimumSamples: 12, MaximumAnalogDistance: 5.0, MinimumScenarioConfidence: 0.20,
		}
		results[i] = HighRewardBacktestResult{Label: spec.label, Settings: strategies.HighRewardElliottSettings{
			ForecastSettings: forecast, MinimumPhaseProbability: spec.probability,
			FixedStopLossPercentage: spec.fixedStop, ProfitTargetPercentage: spec.target,
			TrailingStopPercentage: 1.25, TrailingLookbackBars: 120, ATRBarCount: 14,
			ATRMultiplier: spec.atrMultiplier, MaximumHoldingBars: spec.timeoutBars,
		}}
	}
	return results
}

// RunHighRewardElliottBacktests 在给定行情上运行四组经验 Elliott 日内参数。
func RunHighRewardElliottBacktests(series *ta.Series) ([]HighRewardBacktestResult, error) {
	if series == nil || series.Len() == 0 {
		return nil, errors.New("高回报 Elliott 回测需要有效行情")
	}
	specs := DefaultHighRewardBacktestSpecs()
	for i := range specs {
		result := &specs[i]
		forecast, err := ta.NewEmpiricalElliottWaveForecastIndicatorWithSettings(series, result.Settings.ForecastSettings)
		if err != nil {
			return nil, err
		}
		strategy, err := strategies.NewHighRewardElliottWaveStrategy(series, result.Settings, forecast)
		if err != nil {
			return nil, err
		}
		record, err := series.Backtest(strategy, ta.Execution{})
		if err != nil {
			return nil, err
		}
		result.Record = record
		result.NetProfit = ta.NetProfitLossCriterion()(series, record)
		result.GrossReturn = ta.GrossReturnCriterion(ta.MultiplicativeReturn).Calculate(series, record)
		result.ProfitFactor = ta.GrossProfitLossRatioCriterion()(series, record)
		result.MaxDrawdown = ta.MaximumDrawdownCriterion()(series, record)
		result.WinRate = ta.PositionsRatioCriterion(true, ta.DecimalReturn)(series, record)
		result.Expectancy = ta.ExpectancyCriterion()(series, record)
	}
	return specs, nil
}

// RunDefaultHighRewardBacktest 加载默认的五分钟 ETH 数据集并运行四组参数。
func RunDefaultHighRewardBacktest() ([]HighRewardBacktestResult, error) {
	path, err := resolveExampleResource(DefaultHighRewardBacktestResource)
	if err != nil {
		return nil, err
	}
	series, err := datasources.LoadJSONSeriesFromFile(path)
	if err != nil {
		return nil, err
	}
	return RunHighRewardElliottBacktests(series)
}
