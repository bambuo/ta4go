package ta

import (
	"errors"
	"fmt"
	"slices"

	"github.com/biuware/ta4go/num"
)

// PortfolioCovarianceEstimator 选择收益率协方差估计方式。
type PortfolioCovarianceEstimator uint8

const (
	PortfolioCovarianceSample PortfolioCovarianceEstimator = iota
	PortfolioCovarianceLedoitWolf
)

// MinimumVarianceOptimizer 在有界概率单纯形上求解仅做多最小方差配置。
type MinimumVarianceOptimizer struct {
	series              *PortfolioSeries
	index               int
	barCount            int
	maximumAssetWeight  num.Num
	covarianceEstimator PortfolioCovarianceEstimator
}

func NewMinimumVarianceOptimizer(series *PortfolioSeries) (*MinimumVarianceOptimizer, error) {
	if series == nil {
		return nil, errors.New("最小方差优化器需要投资组合序列")
	}
	one := series.prototype.FromFloat(1)
	return NewMinimumVarianceOptimizerWindowWithCap(series, series.EndIndex(), series.EndIndex(), one)
}

func NewMinimumVarianceOptimizerWithCap(series *PortfolioSeries, maximumAssetWeight num.Num) (*MinimumVarianceOptimizer, error) {
	if series == nil {
		return nil, errors.New("最小方差优化器需要投资组合序列")
	}
	return NewMinimumVarianceOptimizerWindowWithCap(series, series.EndIndex(), series.EndIndex(), maximumAssetWeight)
}

func NewMinimumVarianceOptimizerWindow(series *PortfolioSeries, index, barCount int) (*MinimumVarianceOptimizer, error) {
	if series == nil {
		return nil, errors.New("最小方差优化器需要投资组合序列")
	}
	return NewMinimumVarianceOptimizerWindowWithCap(series, index, barCount, series.prototype.FromFloat(1))
}

func NewMinimumVarianceOptimizerWindowWithCap(series *PortfolioSeries, index, barCount int, maximumAssetWeight num.Num) (*MinimumVarianceOptimizer, error) {
	if series == nil {
		return nil, errors.New("最小方差优化器需要投资组合序列")
	}
	if index < 0 || index > series.EndIndex() {
		return nil, fmt.Errorf("index 必须位于 [0, %d]，实际为 %d", series.EndIndex(), index)
	}
	if barCount < 2 || barCount > index {
		return nil, errors.New("barCount 必须位于 2 与可用收益率数量之间")
	}
	normalized, err := portfolioNormalizeMaxWeight(series, maximumAssetWeight)
	if err != nil {
		return nil, err
	}
	return &MinimumVarianceOptimizer{
		series: series, index: index, barCount: barCount, maximumAssetWeight: normalized,
		covarianceEstimator: PortfolioCovarianceLedoitWolf,
	}, nil
}

func portfolioNormalizeMaxWeight(series *PortfolioSeries, maximum num.Num) (num.Num, error) {
	prototype := series.prototype
	zero := prototype.FromFloat(0)
	one := prototype.FromFloat(1)
	normalized := portfolioConvertNum(prototype, maximum)
	if !finiteNumber(normalized) || !zero.Less(normalized) || one.Less(normalized) {
		return num.NaN(), errors.New("maximumAssetWeight 必须有限且位于 (0, 1]")
	}
	assetCount := prototype.FromFloat(float64(len(series.assets)))
	if normalized.Mul(assetCount).Less(one) {
		return num.NaN(), errors.New("maximumAssetWeight 对投资组合资产数量不可行")
	}
	return normalized, nil
}

func (o MinimumVarianceOptimizer) WithCovarianceEstimator(estimator PortfolioCovarianceEstimator) (MinimumVarianceOptimizer, error) {
	if estimator != PortfolioCovarianceSample && estimator != PortfolioCovarianceLedoitWolf {
		return MinimumVarianceOptimizer{}, errors.New("协方差估计器无效")
	}
	o.covarianceEstimator = estimator
	return o, nil
}

// Optimize 计算完全投资的仅做多最小方差配置。
func (o MinimumVarianceOptimizer) Optimize() (*PortfolioAllocation, error) {
	covariance, err := o.CovarianceMatrix()
	if err != nil {
		return nil, err
	}
	weights, err := o.minimize(covariance)
	if err != nil {
		return nil, err
	}
	inputs := make([]PortfolioWeight, len(weights))
	for i, weight := range weights {
		inputs[i] = PortfolioWeight{Asset: o.series.assets[i], Weight: weight}
	}
	return NewPortfolioAllocation(inputs)
}

// CovarianceMatrix 返回窗口内单根 K 线简单收益率的（可收缩）协方差矩阵。
func (o MinimumVarianceOptimizer) CovarianceMatrix() ([][]num.Num, error) {
	prototype := o.series.prototype
	zero := prototype.FromFloat(0)
	one := prototype.FromFloat(1)
	assetCount := len(o.series.assets)
	deviations := make([][]num.Num, assetCount)
	firstReturnIndex := o.index - o.barCount + 1
	observationCount := prototype.FromFloat(float64(o.barCount))
	for assetIndex := range assetCount {
		assetDeviations := make([]num.Num, o.barCount)
		deviations[assetIndex] = assetDeviations
		sum := zero
		previous := o.series.closePriceAt(assetIndex, firstReturnIndex-1)
		if !finiteNumber(previous) || !zero.Less(previous) {
			return nil, fmt.Errorf("资产 %s 在索引 %d 的收盘价必须有限且大于零", o.series.assets[assetIndex], firstReturnIndex-1)
		}
		for observation := range o.barCount {
			currentIndex := firstReturnIndex + observation
			current := o.series.closePriceAt(assetIndex, currentIndex)
			if !finiteNumber(current) || !zero.Less(current) {
				return nil, fmt.Errorf("资产 %s 在索引 %d 的收盘价必须有限且大于零", o.series.assets[assetIndex], currentIndex)
			}
			value := current.Div(previous).Sub(one)
			if !finiteNumber(value) {
				return nil, fmt.Errorf("资产 %s 在索引 %d 的简单收益率必须有限", o.series.assets[assetIndex], currentIndex)
			}
			assetDeviations[observation] = value
			sum = sum.Add(value)
			previous = current
		}
		mean := sum.Div(observationCount)
		for observation := range o.barCount {
			assetDeviations[observation] = assetDeviations[observation].Sub(mean)
		}
	}
	covariance := make([][]num.Num, assetCount)
	for row := range covariance {
		covariance[row] = make([]num.Num, assetCount)
	}
	for row := range assetCount {
		for column := row; column < assetCount; column++ {
			sum := zero
			for observation := range o.barCount {
				sum = sum.Add(deviations[row][observation].Mul(deviations[column][observation]))
			}
			value := sum.Div(observationCount)
			if !finiteNumber(value) {
				return nil, errors.New("协方差矩阵必须仅包含有限值")
			}
			covariance[row][column], covariance[column][row] = value, value
		}
	}
	if o.covarianceEstimator == PortfolioCovarianceLedoitWolf {
		o.shrinkTowardScaledIdentity(covariance, deviations)
	}
	return covariance, nil
}

func (o MinimumVarianceOptimizer) shrinkTowardScaledIdentity(covariance, deviations [][]num.Num) {
	prototype := o.series.prototype
	zero := prototype.FromFloat(0)
	assetCount := len(covariance)
	assets := prototype.FromFloat(float64(assetCount))
	observations := prototype.FromFloat(float64(o.barCount))
	trace, squaredNorm := zero, zero
	for row := range assetCount {
		trace = trace.Add(covariance[row][row])
		for column := range assetCount {
			squaredNorm = squaredNorm.Add(covariance[row][column].Mul(covariance[row][column]))
		}
	}
	observationNorms := make([]num.Num, o.barCount)
	for i := range observationNorms {
		observationNorms[i] = zero
	}
	for row := range assetCount {
		for observation := range o.barCount {
			value := deviations[row][observation]
			observationNorms[observation] = observationNorms[observation].Add(value.Mul(value))
		}
	}
	fourthMoment := zero
	for _, norm := range observationNorms {
		fourthMoment = fourthMoment.Add(norm.Mul(norm))
	}
	delta := squaredNorm.Sub(trace.Mul(trace).Div(assets)).Div(assets)
	if !zero.Less(delta) {
		return
	}
	beta := fourthMoment.Div(observations).Sub(squaredNorm).Div(assets.Mul(observations)).Max(zero).Min(delta)
	shrinkage := beta.Div(delta)
	retained := prototype.FromFloat(1).Sub(shrinkage)
	target := shrinkage.Mul(trace.Div(assets))
	for row := range assetCount {
		for column := range assetCount {
			covariance[row][column] = covariance[row][column].Mul(retained)
		}
		covariance[row][row] = covariance[row][row].Add(target)
	}
}

func (o MinimumVarianceOptimizer) lipschitzBound(covariance [][]num.Num) num.Num {
	prototype := o.series.prototype
	zero := prototype.FromFloat(0)
	maxRowSum := zero
	for _, row := range covariance {
		rowSum := zero
		for _, value := range row {
			rowSum = rowSum.Add(value.Abs())
		}
		maxRowSum = maxRowSum.Max(rowSum)
	}
	return prototype.FromFloat(2).Mul(maxRowSum)
}

func (o MinimumVarianceOptimizer) minimize(covariance [][]num.Num) ([]num.Num, error) {
	prototype := o.series.prototype
	zero := prototype.FromFloat(0)
	one := prototype.FromFloat(1)
	two := prototype.FromFloat(2)
	four := two.Mul(two)
	tolerance := portfolioEpsilon(zero)
	assetCount := len(covariance)
	lipschitz := o.lipschitzBound(covariance)
	if !finiteNumber(lipschitz) {
		return nil, errors.New("协方差矩阵必须仅包含有限值")
	}
	weights := make([]num.Num, assetCount)
	initial := one.Div(prototype.FromFloat(float64(assetCount)))
	for i := range weights {
		weights[i] = initial
	}
	if lipschitz.IsZero() {
		return weights, nil
	}
	step := two.Div(lipschitz)
	accelerated := slices.Clone(weights)
	acceleration := one
	unprojected := make([]num.Num, assetCount)
	for range 20000 {
		for row := range assetCount {
			product := zero
			for column := range assetCount {
				product = product.Add(covariance[row][column].Mul(accelerated[column]))
			}
			unprojected[row] = accelerated[row].Sub(step.Mul(product))
		}
		nextWeights, err := o.project(unprojected)
		if err != nil {
			return nil, err
		}
		maximumChange, momentumAlignment := zero, zero
		for i := range assetCount {
			change := nextWeights[i].Sub(weights[i])
			maximumChange = maximumChange.Max(change.Abs())
			momentumAlignment = momentumAlignment.Add(accelerated[i].Sub(nextWeights[i]).Mul(change))
		}
		if !tolerance.Less(maximumChange) {
			return nextWeights, nil
		}
		if zero.Less(momentumAlignment) {
			acceleration = one
			accelerated = slices.Clone(nextWeights)
		} else {
			nextAcceleration := one.Add(one.Add(four.Mul(acceleration.Mul(acceleration))).Sqrt()).Div(two)
			momentum := acceleration.Sub(one).Div(nextAcceleration)
			for i := range assetCount {
				change := nextWeights[i].Sub(weights[i])
				accelerated[i] = nextWeights[i].Add(momentum.Mul(change))
			}
			acceleration = nextAcceleration
		}
		weights = nextWeights
	}
	return nil, errors.New("最小方差优化未收敛")
}

func (o MinimumVarianceOptimizer) clamp(value num.Num) num.Num {
	zero := o.series.prototype.FromFloat(0)
	if value.Less(zero) {
		return zero
	}
	return value.Min(o.maximumAssetWeight)
}

func (o MinimumVarianceOptimizer) clampedSum(values []num.Num, threshold num.Num) num.Num {
	sum := o.series.prototype.FromFloat(0)
	for _, value := range values {
		sum = sum.Add(o.clamp(value.Sub(threshold)))
	}
	return sum
}

func (o MinimumVarianceOptimizer) correctProjectionResidual(projected []num.Num, residual num.Num) error {
	zero := o.series.prototype.FromFloat(0)
	for index := 0; index < len(projected) && !residual.IsZero(); index++ {
		current := projected[index]
		if zero.Less(residual) {
			adjustment := residual.Min(o.maximumAssetWeight.Sub(current))
			projected[index] = current.Add(adjustment)
			residual = residual.Sub(adjustment)
		} else {
			adjustment := residual.Abs().Min(current)
			projected[index] = current.Sub(adjustment)
			residual = residual.Add(adjustment)
		}
	}
	if portfolioEpsilon(zero).Less(residual.Abs()) {
		return errors.New("无法投影配置权重")
	}
	return nil
}

func (o MinimumVarianceOptimizer) project(values []num.Num) ([]num.Num, error) {
	prototype := o.series.prototype
	zero, one := prototype.FromFloat(0), prototype.FromFloat(1)
	breakpoints := make([]num.Num, len(values)*2)
	for i, value := range values {
		if !finiteNumber(value) {
			return nil, errors.New("最小方差优化未收敛")
		}
		breakpoints[2*i] = value.Sub(o.maximumAssetWeight)
		breakpoints[2*i+1] = value
	}
	slices.SortFunc(breakpoints, compareNumbers)
	low, high := 0, len(breakpoints)-1
	for high-low > 1 {
		middle := (low + high) >> 1
		if !o.clampedSum(values, breakpoints[middle]).Less(one) {
			low = middle
		} else {
			high = middle
		}
	}
	lowSum := o.clampedSum(values, breakpoints[low])
	highSum := o.clampedSum(values, breakpoints[high])
	threshold := breakpoints[low]
	if highSum.Less(lowSum) {
		threshold = threshold.Add(lowSum.Sub(one).Div(lowSum.Sub(highSum)).Mul(breakpoints[high].Sub(breakpoints[low])))
	}
	projected := make([]num.Num, len(values))
	sum := zero
	for i, value := range values {
		projected[i] = o.clamp(value.Sub(threshold))
		sum = sum.Add(projected[i])
	}
	if err := o.correctProjectionResidual(projected, one.Sub(sum)); err != nil {
		return nil, err
	}
	return projected, nil
}
