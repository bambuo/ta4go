package ta

import "github.com/biuware/ta4go/num"

type CandleBodyIndicator struct{ Indicator }
type RealBodyIndicator struct{ Indicator }
type CandleRangeIndicator struct{ Indicator }
type UpperShadowIndicator struct{ Indicator }
type LowerShadowIndicator struct{ Indicator }

func NewCandleBodyIndicator(series *Series) *CandleBodyIndicator {
	return &CandleBodyIndicator{indicatorWithOrderedDescriptor(series.Candles().Body, "CandleBodyIndicator", nil)}
}
func NewRealBodyIndicator(series *Series) *RealBodyIndicator {
	return &RealBodyIndicator{indicatorWithOrderedDescriptor(series.Candles().RealBody, "RealBodyIndicator", nil)}
}
func NewCandleRangeIndicator(series *Series) *CandleRangeIndicator {
	return &CandleRangeIndicator{indicatorWithOrderedDescriptor(series.Candles().Range, "CandleRangeIndicator", nil)}
}
func NewUpperShadowIndicator(series *Series) *UpperShadowIndicator {
	return &UpperShadowIndicator{indicatorWithOrderedDescriptor(series.Candles().UpperShadow, "UpperShadowIndicator", nil)}
}
func NewLowerShadowIndicator(series *Series) *LowerShadowIndicator {
	return &LowerShadowIndicator{indicatorWithOrderedDescriptor(series.Candles().LowerShadow, "LowerShadowIndicator", nil)}
}

func candlePatternIndicator(series *Series, pattern CandlePattern, config ...CandleConfig) Values[bool] {
	if series == nil {
		panic("K 线形态指标需要有效行情序列")
	}
	selected := DefaultCandleConfig()
	if len(config) > 1 {
		panic("K 线形态配置只能提供一个")
	}
	if len(config) == 1 {
		selected = config[0]
	}
	result := series.CandlesWith(selected).Pattern(pattern)
	return result.withSerializationDescriptor(candlePatternSerializationDescriptor(pattern, selected))
}

func candlePatternTypeName(pattern CandlePattern) string {
	switch pattern {
	case BullishEngulfing:
		return "BullishEngulfingIndicator"
	case BearishEngulfing:
		return "BearishEngulfingIndicator"
	case BullishHarami:
		return "BullishHaramiIndicator"
	case BearishHarami:
		return "BearishHaramiIndicator"
	case BullishKicker:
		return "BullishKickerIndicator"
	case BearishKicker:
		return "BearishKickerIndicator"
	case BullishMarubozu:
		return "BullishMarubozuIndicator"
	case BearishMarubozu:
		return "BearishMarubozuIndicator"
	case DarkCloudCover:
		return "DarkCloudCoverIndicator"
	case DarkCloud:
		return "DarkCloudIndicator"
	case Doji:
		return "DojiIndicator"
	case EveningStar:
		return "EveningStarIndicator"
	case Hammer:
		return "HammerIndicator"
	case HangingMan:
		return "HangingManIndicator"
	case InvertedHammer:
		return "InvertedHammerIndicator"
	case MorningStar:
		return "MorningStarIndicator"
	case Piercing:
		return "PiercingIndicator"
	case PiercingLine:
		return "PiercingLineIndicator"
	case ShootingStar:
		return "ShootingStarIndicator"
	case ThreeBlackCrows:
		return "ThreeBlackCrowsIndicator"
	case ThreeInsideDown:
		return "ThreeInsideDownIndicator"
	case ThreeInsideUp:
		return "ThreeInsideUpIndicator"
	case ThreeWhiteSoldiers:
		return "ThreeWhiteSoldiersIndicator"
	default:
		return ""
	}
}

func candlePatternSerializationDescriptor(pattern CandlePattern, cfg CandleConfig) *ComponentDescriptor {
	prototype := num.Int(0)
	parameters := make([]ComponentParameter, 0, 2)
	switch pattern {
	case BullishEngulfing, BearishEngulfing:
	case DarkCloud, Piercing:
		parameters = append(parameters, ComponentParameter{"bigBodyThresholdPercentage", descriptorNumberText(prototypeNumber(prototype, cfg.BigBodyRatio))})
	case Doji:
		parameters = append(parameters, ComponentParameter{"averagePeriod", cfg.Period}, ComponentParameter{"rangeFactor", descriptorNumberText(prototypeNumber(prototype, cfg.DojiFactor))})
	case DarkCloudCover, PiercingLine:
		parameters = append(parameters, ComponentParameter{"averagePeriod", cfg.Period}, ComponentParameter{"penetration", descriptorNumberText(prototypeNumber(prototype, cfg.LinePenetration))})
	case EveningStar, MorningStar:
		parameters = append(parameters, ComponentParameter{"averagePeriod", cfg.Period}, ComponentParameter{"penetration", descriptorNumberText(prototypeNumber(prototype, cfg.StarPenetration))})
	default:
		parameters = append(parameters, ComponentParameter{"averagePeriod", cfg.Period})
	}
	builder := NewComponentDescriptorBuilder().WithType(candlePatternTypeName(pattern)).WithOrderedParameters(parameters)
	if pattern == DarkCloud || pattern == Piercing {
		trendType := "DownTrendIndicator"
		if pattern == DarkCloud {
			trendType = "UpTrendIndicator"
		}
		trend := NewComponentDescriptorBuilder().WithType(trendType).WithOrderedParameters([]ComponentParameter{
			{"unstableBars", 5}, {"strengthThreshold", "25"},
		}).Build()
		builder.AddComponent(trend).AddComponent(ComponentDescriptorTypeOnly("CandleBodyIndicator"))
	}
	return builder.Build()
}

type BullishEngulfingIndicator struct{ Values[bool] }
type BearishEngulfingIndicator struct{ Values[bool] }
type BullishHaramiIndicator struct{ Values[bool] }
type BearishHaramiIndicator struct{ Values[bool] }
type BullishKickerIndicator struct{ Values[bool] }
type BearishKickerIndicator struct{ Values[bool] }
type BullishMarubozuIndicator struct{ Values[bool] }
type BearishMarubozuIndicator struct{ Values[bool] }
type DarkCloudCoverIndicator struct{ Values[bool] }
type DarkCloudIndicator struct{ Values[bool] }
type DojiIndicator struct{ Values[bool] }
type EveningStarIndicator struct{ Values[bool] }
type HammerIndicator struct{ Values[bool] }
type HangingManIndicator struct{ Values[bool] }
type InvertedHammerIndicator struct{ Values[bool] }
type MorningStarIndicator struct{ Values[bool] }
type PiercingIndicator struct{ Values[bool] }
type PiercingLineIndicator struct{ Values[bool] }
type ShootingStarIndicator struct{ Values[bool] }
type ThreeBlackCrowsIndicator struct{ Values[bool] }
type ThreeInsideDownIndicator struct{ Values[bool] }
type ThreeInsideUpIndicator struct{ Values[bool] }
type ThreeWhiteSoldiersIndicator struct{ Values[bool] }

func NewBullishEngulfingIndicator(series *Series, config ...CandleConfig) *BullishEngulfingIndicator {
	return &BullishEngulfingIndicator{candlePatternIndicator(series, BullishEngulfing, config...)}
}
func NewBearishEngulfingIndicator(series *Series, config ...CandleConfig) *BearishEngulfingIndicator {
	return &BearishEngulfingIndicator{candlePatternIndicator(series, BearishEngulfing, config...)}
}
func NewBullishHaramiIndicator(series *Series, config ...CandleConfig) *BullishHaramiIndicator {
	return &BullishHaramiIndicator{candlePatternIndicator(series, BullishHarami, config...)}
}
func NewBearishHaramiIndicator(series *Series, config ...CandleConfig) *BearishHaramiIndicator {
	return &BearishHaramiIndicator{candlePatternIndicator(series, BearishHarami, config...)}
}
func NewBullishKickerIndicator(series *Series, config ...CandleConfig) *BullishKickerIndicator {
	return &BullishKickerIndicator{candlePatternIndicator(series, BullishKicker, config...)}
}
func NewBearishKickerIndicator(series *Series, config ...CandleConfig) *BearishKickerIndicator {
	return &BearishKickerIndicator{candlePatternIndicator(series, BearishKicker, config...)}
}
func NewBullishMarubozuIndicator(series *Series, config ...CandleConfig) *BullishMarubozuIndicator {
	return &BullishMarubozuIndicator{candlePatternIndicator(series, BullishMarubozu, config...)}
}
func NewBearishMarubozuIndicator(series *Series, config ...CandleConfig) *BearishMarubozuIndicator {
	return &BearishMarubozuIndicator{candlePatternIndicator(series, BearishMarubozu, config...)}
}
func NewDarkCloudCoverIndicator(series *Series, config ...CandleConfig) *DarkCloudCoverIndicator {
	return &DarkCloudCoverIndicator{candlePatternIndicator(series, DarkCloudCover, config...)}
}
func NewDarkCloudIndicator(series *Series, config ...CandleConfig) *DarkCloudIndicator {
	return &DarkCloudIndicator{candlePatternIndicator(series, DarkCloud, config...)}
}
func NewDojiIndicator(series *Series, config ...CandleConfig) *DojiIndicator {
	return &DojiIndicator{candlePatternIndicator(series, Doji, config...)}
}
func NewEveningStarIndicator(series *Series, config ...CandleConfig) *EveningStarIndicator {
	return &EveningStarIndicator{candlePatternIndicator(series, EveningStar, config...)}
}
func NewHammerIndicator(series *Series, config ...CandleConfig) *HammerIndicator {
	return &HammerIndicator{candlePatternIndicator(series, Hammer, config...)}
}
func NewHangingManIndicator(series *Series, config ...CandleConfig) *HangingManIndicator {
	return &HangingManIndicator{candlePatternIndicator(series, HangingMan, config...)}
}
func NewInvertedHammerIndicator(series *Series, config ...CandleConfig) *InvertedHammerIndicator {
	return &InvertedHammerIndicator{candlePatternIndicator(series, InvertedHammer, config...)}
}
func NewMorningStarIndicator(series *Series, config ...CandleConfig) *MorningStarIndicator {
	return &MorningStarIndicator{candlePatternIndicator(series, MorningStar, config...)}
}
func NewPiercingIndicator(series *Series, config ...CandleConfig) *PiercingIndicator {
	return &PiercingIndicator{candlePatternIndicator(series, Piercing, config...)}
}
func NewPiercingLineIndicator(series *Series, config ...CandleConfig) *PiercingLineIndicator {
	return &PiercingLineIndicator{candlePatternIndicator(series, PiercingLine, config...)}
}
func NewShootingStarIndicator(series *Series, config ...CandleConfig) *ShootingStarIndicator {
	return &ShootingStarIndicator{candlePatternIndicator(series, ShootingStar, config...)}
}
func NewThreeBlackCrowsIndicator(series *Series, config ...CandleConfig) *ThreeBlackCrowsIndicator {
	return &ThreeBlackCrowsIndicator{candlePatternIndicator(series, ThreeBlackCrows, config...)}
}
func NewThreeInsideDownIndicator(series *Series, config ...CandleConfig) *ThreeInsideDownIndicator {
	return &ThreeInsideDownIndicator{candlePatternIndicator(series, ThreeInsideDown, config...)}
}
func NewThreeInsideUpIndicator(series *Series, config ...CandleConfig) *ThreeInsideUpIndicator {
	return &ThreeInsideUpIndicator{candlePatternIndicator(series, ThreeInsideUp, config...)}
}
func NewThreeWhiteSoldiersIndicator(series *Series, config ...CandleConfig) *ThreeWhiteSoldiersIndicator {
	return &ThreeWhiteSoldiersIndicator{candlePatternIndicator(series, ThreeWhiteSoldiers, config...)}
}
