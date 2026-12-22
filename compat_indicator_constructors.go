package ta

import (
	"errors"

	"github.com/biuware/ta4go/num"
)

func NewBollingerBandsMiddleIndicator(source Indicator) *BollingerBandsMiddleIndicator {
	return &BollingerBandsMiddleIndicator{source}
}

func NewBollingerBandsUpperIndicator(middle Indicator, deviation Indicator, k ...num.Num) (*BollingerBandsUpperIndicator, error) {
	if middle.series == nil || middle.series != deviation.series {
		return nil, errors.New("布林上轨需要同一行情的有效中轨和偏差指标")
	}
	multiplier := num.Int(2)
	if len(k) > 1 {
		return nil, errors.New("布林上轨倍数只能指定一次")
	}
	if len(k) == 1 {
		multiplier = k[0]
	}
	return &BollingerBandsUpperIndicator{middle.combine(deviation, func(center, width num.Num) num.Num {
		return center.Add(width.Mul(multiplier))
	})}, nil
}

func NewBollingerBandsLowerIndicator(middle Indicator, deviation Indicator, k ...num.Num) (*BollingerBandsLowerIndicator, error) {
	if middle.series == nil || middle.series != deviation.series {
		return nil, errors.New("布林下轨需要同一行情的有效中轨和偏差指标")
	}
	multiplier := num.Int(2)
	if len(k) > 1 {
		return nil, errors.New("布林下轨倍数只能指定一次")
	}
	if len(k) == 1 {
		multiplier = k[0]
	}
	return &BollingerBandsLowerIndicator{middle.combine(deviation, func(center, width num.Num) num.Num {
		return center.Sub(width.Mul(multiplier))
	})}, nil
}

func NewBollingerBandWidthIndicator(upper, middle, lower Indicator) (*BollingerBandWidthIndicator, error) {
	if upper.series == nil || upper.series != middle.series || lower.series != upper.series {
		return nil, errors.New("布林带宽需要同一行情的上下轨和中轨")
	}
	span := upper.combine(lower, num.Num.Sub)
	return &BollingerBandWidthIndicator{span.combine(middle, func(width, center num.Num) num.Num {
		return width.Div(center).Mul(hundred)
	})}, nil
}

func NewPercentBIndicator(source Indicator, barCount int, k num.Num) (*PercentBIndicator, error) {
	if source.series == nil || barCount < 1 || k.IsNaN() {
		return nil, errors.New("PercentB 需要有效行情、正窗口和有效倍数")
	}
	return &PercentBIndicator{source.Bollinger(barCount, k).PercentB}, nil
}

func NewDonchianChannelUpperIndicator(series *Series, barCount int) *DonchianChannelUpperIndicator {
	return &DonchianChannelUpperIndicator{series.High().Highest(barCount)}
}
func NewDonchianChannelMiddleIndicator(series *Series, barCount int) *DonchianChannelMiddleIndicator {
	return &DonchianChannelMiddleIndicator{series.Donchian(barCount).Middle}
}
func NewDonchianChannelLowerIndicator(series *Series, barCount int) *DonchianChannelLowerIndicator {
	return &DonchianChannelLowerIndicator{series.Low().Lowest(barCount)}
}

func NewKeltnerChannelUpperIndicator(source Indicator, barCount, atrPeriod int, multiplier num.Num) *KeltnerChannelUpperIndicator {
	return &KeltnerChannelUpperIndicator{source.Keltner(barCount, atrPeriod, multiplier).Upper}
}
func NewKeltnerChannelMiddleIndicator(source Indicator, barCount int) *KeltnerChannelMiddleIndicator {
	return &KeltnerChannelMiddleIndicator{source.EMA(barCount)}
}
func NewKeltnerChannelLowerIndicator(source Indicator, barCount, atrPeriod int, multiplier num.Num) *KeltnerChannelLowerIndicator {
	return &KeltnerChannelLowerIndicator{source.Keltner(barCount, atrPeriod, multiplier).Lower}
}

func NewIchimokuTenkanSenIndicator(series *Series, barCount ...int) *IchimokuTenkanSenIndicator {
	count := 9
	if len(barCount) == 1 {
		count = barCount[0]
	}
	return &IchimokuTenkanSenIndicator{series.Donchian(count).Middle}
}
func NewIchimokuKijunSenIndicator(series *Series, barCount ...int) *IchimokuKijunSenIndicator {
	count := 26
	if len(barCount) == 1 {
		count = barCount[0]
	}
	return &IchimokuKijunSenIndicator{series.Donchian(count).Middle}
}
func NewIchimokuSenkouSpanAIndicator(series *Series, conversion, base, offset int) *IchimokuSenkouSpanAIndicator {
	return &IchimokuSenkouSpanAIndicator{series.IchimokuWith(conversion, base, 52, offset, 26).SenkouA}
}
func NewIchimokuSenkouSpanBIndicator(series *Series, barCount, offset int) *IchimokuSenkouSpanBIndicator {
	return &IchimokuSenkouSpanBIndicator{series.IchimokuWith(9, 26, barCount, offset, 26).SenkouB}
}
func NewIchimokuChikouSpanIndicator(series *Series, delay int) *IchimokuChikouSpanIndicator {
	return &IchimokuChikouSpanIndicator{series.IchimokuWith(9, 26, 52, 26, delay).Chikou}
}

func NewSuperTrendUpperBandIndicator(series *Series, barCount int, multiplier num.Num) *SuperTrendUpperBandIndicator {
	return &SuperTrendUpperBandIndicator{series.SuperTrend(barCount, multiplier).Upper}
}
func NewSuperTrendLowerBandIndicator(series *Series, barCount int, multiplier num.Num) *SuperTrendLowerBandIndicator {
	return &SuperTrendLowerBandIndicator{series.SuperTrend(barCount, multiplier).Lower}
}

type RenkoStateIndicator struct{ Values[RenkoState] }

func NewRenkoStateIndicator(source Indicator, pointSize float64) *RenkoStateIndicator {
	return &RenkoStateIndicator{source.RenkoStates(pointSize)}
}

type OrderBookSpreadIndicator struct{ Indicator }
type OrderBookMidPriceIndicator struct{ Indicator }
type OrderBookDepthIndicator struct{ Indicator }
type OrderBookImbalanceIndicator struct{ Indicator }
type OrderBookIndicator = OrderBooks

func NewOrderBookSpreadIndicator(books OrderBooks) *OrderBookSpreadIndicator {
	return &OrderBookSpreadIndicator{books.Spread()}
}
func NewOrderBookMidPriceIndicator(books OrderBooks) *OrderBookMidPriceIndicator {
	return &OrderBookMidPriceIndicator{books.MidPrice()}
}
func NewOrderBookDepthIndicator(books OrderBooks, side BookSide, levels int) *OrderBookDepthIndicator {
	return &OrderBookDepthIndicator{books.Depth(side, levels)}
}
func NewOrderBookImbalanceIndicator(books OrderBooks, levels int) *OrderBookImbalanceIndicator {
	return &OrderBookImbalanceIndicator{books.Imbalance(levels)}
}
func NewOrderBookReadyRule(books OrderBooks, requiredLevels int) Rule {
	return books.Ready(requiredLevels)
}

type VWAPIndicator struct{ Indicator }
type AnchoredVWAPIndicator struct {
	*WeightedPrice
}
type VWAPStandardDeviationIndicator struct{ Indicator }
type VWAPDeviationIndicator struct{ Indicator }
type VWAPZScoreIndicator struct{ Indicator }
type VWAPBandIndicator struct{ *Channel }

func NewVWAPIndicator(series *Series, barCount int) *VWAPIndicator {
	return &VWAPIndicator{series.VWAP(barCount)}
}
func NewAnchoredVWAPIndicator(series *Series, anchor int) *AnchoredVWAPIndicator {
	value := series.AnchoredVWAP(anchor)
	return &AnchoredVWAPIndicator{&value}
}
func NewVWAPStandardDeviationIndicator(value WeightedPrice) *VWAPStandardDeviationIndicator {
	return &VWAPStandardDeviationIndicator{value.StandardDeviation}
}
func NewVWAPDeviationIndicator(value WeightedPrice, price Indicator) *VWAPDeviationIndicator {
	return &VWAPDeviationIndicator{value.Deviation(price)}
}
func NewVWAPZScoreIndicator(value WeightedPrice, price Indicator) *VWAPZScoreIndicator {
	return &VWAPZScoreIndicator{value.ZScore(price)}
}
func NewVWAPBandIndicator(value WeightedPrice, multiplier num.Num) *VWAPBandIndicator {
	channel := value.Bands(multiplier)
	return &VWAPBandIndicator{&channel}
}

type AccumulationDistributionIndicator struct{ Indicator }
type ChaikinMoneyFlowIndicator struct{ Indicator }
type ChaikinOscillatorIndicator struct{ Indicator }
type EaseOfMovementIndicator struct{ Indicator }
type ForceIndexIndicator struct{ Indicator }
type IIIIndicator struct{ Indicator }
type KlingerVolumeOscillatorIndicator struct{ Indicator }
type MVWAPIndicator struct{ Indicator }
type MoneyFlowIndexIndicator struct{ Indicator }
type OnBalanceVolumeIndicator struct{ Indicator }
type PVIIndicator struct{ Indicator }
type NVIIndicator struct{ Indicator }
type ROCVIndicator struct{ Indicator }
type RelativeVolumeStandardDeviationIndicator struct{ Indicator }
type TimeSegmentedVolumeIndicator struct{ Indicator }

func NewAccumulationDistributionIndicator(series *Series) *AccumulationDistributionIndicator {
	return &AccumulationDistributionIndicator{series.AccumulationDistribution()}
}
func NewChaikinMoneyFlowIndicator(series *Series, n int) *ChaikinMoneyFlowIndicator {
	return &ChaikinMoneyFlowIndicator{series.ChaikinMoneyFlow(n)}
}
func NewChaikinOscillatorIndicator(series *Series, short, long int) *ChaikinOscillatorIndicator {
	return &ChaikinOscillatorIndicator{series.ChaikinOscillator(short, long)}
}
func NewEaseOfMovementIndicator(series *Series, n int, divisor num.Num) *EaseOfMovementIndicator {
	return &EaseOfMovementIndicator{series.EaseOfMovement(n, divisor)}
}
func NewForceIndexIndicator(series *Series, n int) *ForceIndexIndicator {
	return &ForceIndexIndicator{series.ForceIndex(n)}
}
func NewIIIIndicator(series *Series) *IIIIndicator { return &IIIIndicator{series.IntradayIntensity()} }
func NewKlingerVolumeOscillatorIndicator(series *Series, short, long int, scale num.Num) *KlingerVolumeOscillatorIndicator {
	return &KlingerVolumeOscillatorIndicator{series.KlingerVolumeOscillator(short, long, scale)}
}
func NewMVWAPIndicator(series *Series, vwapPeriod, n int) *MVWAPIndicator {
	return &MVWAPIndicator{series.MVWAP(vwapPeriod, n)}
}
func NewMoneyFlowIndexIndicator(series *Series, n int) *MoneyFlowIndexIndicator {
	return &MoneyFlowIndexIndicator{series.MoneyFlowIndex(n)}
}
func NewOnBalanceVolumeIndicator(series *Series) *OnBalanceVolumeIndicator {
	return &OnBalanceVolumeIndicator{series.OBV()}
}
func NewPVIIndicator(series *Series) *PVIIndicator { return &PVIIndicator{series.PVI()} }
func NewNVIIndicator(series *Series) *NVIIndicator { return &NVIIndicator{series.NVI()} }
func NewROCVIndicator(series *Series, n int) *ROCVIndicator {
	return &ROCVIndicator{series.ROCV(n)}
}
func NewRelativeVolumeStandardDeviationIndicator(series *Series, n int) *RelativeVolumeStandardDeviationIndicator {
	return &RelativeVolumeStandardDeviationIndicator{series.RelativeVolumeStandardDeviation(n)}
}
func NewTimeSegmentedVolumeIndicator(series *Series, n int) *TimeSegmentedVolumeIndicator {
	return &TimeSegmentedVolumeIndicator{series.TimeSegmentedVolume(n)}
}

type PriceClusterSupportIndicator struct{ *PriceClusterIndicator }
type PriceClusterResistanceIndicator struct{ *PriceClusterIndicator }

func NewPriceClusterSupportIndicator(series *Series, lookback int, tolerance num.Num) *PriceClusterSupportIndicator {
	return &PriceClusterSupportIndicator{series.PriceClusterSupport(lookback, tolerance)}
}
func NewPriceClusterResistanceIndicator(series *Series, lookback int, tolerance num.Num) *PriceClusterResistanceIndicator {
	return &PriceClusterResistanceIndicator{series.PriceClusterResistance(lookback, tolerance)}
}

type BounceCountSupportIndicator = BounceCountIndicator
type BounceCountResistanceIndicator = BounceCountIndicator

func NewBounceCountSupportIndicator(series *Series, bucketSize num.Num) *BounceCountSupportIndicator {
	return series.BounceCountSupport(bucketSize)
}
func NewBounceCountResistanceIndicator(series *Series, bucketSize num.Num) *BounceCountResistanceIndicator {
	return series.BounceCountResistance(bucketSize)
}

type LPPLSCalibrator struct{ LogPrices []float64 }
type LPPLFitCalibrator struct{ Profile LPPLCalibrationProfile }

func NewLPPLSCalibrator(logPrices []float64) *LPPLSCalibrator {
	return &LPPLSCalibrator{LogPrices: append([]float64(nil), logPrices...)}
}
func (c *LPPLSCalibrator) Fit() (LPPLSShortFit, bool) { return FitLPPLSShort(c.LogPrices) }

func NewLPPLFitCalibrator(profile LPPLCalibrationProfile) *LPPLFitCalibrator {
	return &LPPLFitCalibrator{Profile: profile}
}
func (c *LPPLFitCalibrator) Fit(logPrices []float64, evaluation float64) (LPPLFit, error) {
	return CalibrateLPPLFit(logPrices, evaluation, c.Profile)
}
