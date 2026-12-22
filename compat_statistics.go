package ta

import (
	"errors"

	"github.com/biuware/ta4go/num"
)

type CovarianceIndicator struct{ Indicator }

func NewCovarianceIndicator(first, second Indicator, barCount int) (*CovarianceIndicator, error) {
	if first.series == nil || second.series != first.series || barCount < 1 {
		return nil, errors.New("协方差需要同一行情和正窗口")
	}
	return &CovarianceIndicator{first.Covariance(second, barCount)}, nil
}

type CorrelationCoefficientIndicator struct{ Indicator }

func NewCorrelationCoefficientIndicator(first, second Indicator, barCount int, kind ...SampleType) (*CorrelationCoefficientIndicator, error) {
	if first.series == nil || second.series != first.series || barCount < 1 || len(kind) > 1 {
		return nil, errors.New("相关系数需要同一行情、正窗口和至多一个样本类型")
	}
	selected := Population
	if len(kind) == 1 {
		selected = kind[0]
	}
	if selected > Sample {
		return nil, errors.New("样本类型无效")
	}
	return &CorrelationCoefficientIndicator{first.CorrelationCoefficient(second, barCount, selected)}, nil
}

type PearsonCorrelationIndicator struct{ Indicator }

func NewPearsonCorrelationIndicator(first, second Indicator, barCount int) *PearsonCorrelationIndicator {
	return &PearsonCorrelationIndicator{first.PearsonCorrelation(second, barCount)}
}

type SpearmanRankCorrelationIndicator struct{ Indicator }

func NewSpearmanRankCorrelationIndicator(first, second Indicator, barCount int) *SpearmanRankCorrelationIndicator {
	return &SpearmanRankCorrelationIndicator{first.SpearmanRankCorrelation(second, barCount)}
}

type KendallTauIndicator struct{ Indicator }

func NewKendallTauIndicator(first, second Indicator, barCount int) *KendallTauIndicator {
	return &KendallTauIndicator{first.KendallTau(second, barCount)}
}

type DistanceCorrelationIndicator struct{ Indicator }

func NewDistanceCorrelationIndicator(first, second Indicator, barCount int) *DistanceCorrelationIndicator {
	return &DistanceCorrelationIndicator{first.DistanceCorrelation(second, barCount)}
}

type MutualInformationIndicator struct{ Indicator }

func NewMutualInformationIndicator(first, second Indicator, barCount, bins int) *MutualInformationIndicator {
	return &MutualInformationIndicator{first.MutualInformation(second, barCount, bins)}
}

type LaggedCorrelationIndicator struct {
	Indicator
	Lag int
}

func NewLaggedCorrelationIndicator(first, second Indicator, barCount, lag int) *LaggedCorrelationIndicator {
	return &LaggedCorrelationIndicator{first.LaggedCorrelation(second, barCount, lag), lag}
}

type LeadLagCorrelationIndicator struct{ LeadLag }

func NewLeadLagCorrelationIndicator(first, second Indicator, barCount, minimumLag, maximumLag int, policy LagSelection) *LeadLagCorrelationIndicator {
	return &LeadLagCorrelationIndicator{first.LeadLagCorrelation(second, barCount, minimumLag, maximumLag, policy)}
}

type MeanDeviationIndicator struct{ Indicator }

func NewMeanDeviationIndicator(source Indicator, barCount int) *MeanDeviationIndicator {
	return &MeanDeviationIndicator{source.MeanDeviation(barCount)}
}

type HurstExponentIndicator struct{ Indicator }

func NewHurstExponentIndicator(source Indicator, barCount int) *HurstExponentIndicator {
	return &HurstExponentIndicator{source.HurstExponent(barCount)}
}
func NewHurstExponentIndicatorWithLag(source Indicator, barCount, maximumLag int) *HurstExponentIndicator {
	return &HurstExponentIndicator{source.HurstWithLag(barCount, maximumLag)}
}

type CusumIndicator struct {
	Indicator
	Target, Allowance, Clip, Decay num.Num
}

func NewCusumIndicator(source Indicator, target, allowance num.Num, options ...num.Num) *CusumIndicator {
	clip := num.Int(3)
	decay := num.Int(94).Div(hundred)
	if len(options) == 2 {
		clip, decay = options[0], options[1]
	} else if len(options) != 0 {
		panic("累积和指标需要零个或两个截断、衰减参数")
	}
	return &CusumIndicator{source.CUSUMWith(target, allowance, clip, decay), target, allowance, clip, decay}
}

type EwmaVarianceIndicator struct {
	Indicator
	Moments  EWMAMoments
	BarCount int
	Decay    float64
}

func NewEwmaVarianceIndicator(source Indicator, barCount int, decay float64) *EwmaVarianceIndicator {
	moments := source.EWMAVariance(barCount, decay)
	return &EwmaVarianceIndicator{moments.Variance, moments, barCount, decay}
}

type PeriodicalGrowthRateIndicator struct {
	PeriodicalGrowth
	BarCount int
}

func NewPeriodicalGrowthRateIndicator(source Indicator, barCount int) *PeriodicalGrowthRateIndicator {
	return &PeriodicalGrowthRateIndicator{source.PeriodicalGrowthRate(barCount), barCount}
}
