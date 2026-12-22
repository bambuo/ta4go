package ta

import "errors"

// WyckoffPhaseIndicatorSerializationToJSON 输出 Wyckoff 阶段指标的规范描述符。
func WyckoffPhaseIndicatorSerializationToJSON(indicator *WyckoffPhaseIndicator) (string, error) {
	if indicator == nil {
		return "", errors.New("Wyckoff 阶段指标不能为空")
	}
	return ComponentSerializationToJSON(indicator.SerializationDescriptor())
}

// WyckoffPhaseIndicatorSerializationFromJSON 按描述符重建 Wyckoff 阶段指标。
func WyckoffPhaseIndicatorSerializationFromJSON(series *Series, jsonText string) (*WyckoffPhaseIndicator, error) {
	if series == nil {
		return nil, errors.New("Wyckoff 阶段指标重建需要有效行情")
	}
	descriptor, err := ComponentSerializationParse(jsonText)
	if err != nil {
		return nil, err
	}
	if descriptor == nil || descriptor.typeName != "WyckoffPhaseIndicator" || serializationExpectComponents(descriptor, 0) != nil {
		return nil, errors.New("Wyckoff 阶段指标描述符无效")
	}
	preceding, okPreceding := namedIntParameter(descriptor, "precedingSwingBars")
	following, okFollowing := namedIntParameter(descriptor, "followingSwingBars")
	allowed, okAllowed := namedIntParameter(descriptor, "allowedEqualSwingBars")
	shortWindow, okShort := namedIntParameter(descriptor, "volumeShortWindow")
	longWindow, okLong := namedIntParameter(descriptor, "volumeLongWindow")
	if !okPreceding || !okFollowing || !okAllowed || !okShort || !okLong {
		return nil, errors.New("Wyckoff 阶段指标窗口参数无效")
	}
	breakout, err := serializationNumParameter(series, descriptor, "breakoutTolerance")
	if err != nil {
		return nil, err
	}
	retest, err := serializationNumParameter(series, descriptor, "retestTolerance")
	if err != nil {
		return nil, err
	}
	climax, err := serializationNumParameter(series, descriptor, "climaxThreshold")
	if err != nil {
		return nil, err
	}
	dryUp, err := serializationNumParameter(series, descriptor, "dryUpThreshold")
	if err != nil {
		return nil, err
	}
	config := WyckoffConfig{PrecedingSwingBars: preceding, FollowingSwingBars: following, AllowedEqualSwingBars: allowed,
		VolumeShortWindow: shortWindow, VolumeLongWindow: longWindow, BreakoutTolerance: breakout, RetestTolerance: retest,
		ClimaxThreshold: climax, DryUpThreshold: dryUp}
	if preceding < 1 || following < 0 || allowed < 0 || shortWindow < 1 || longWindow < shortWindow {
		return nil, errors.New("Wyckoff 阶段指标配置无效")
	}
	return NewWyckoffPhaseIndicatorWith(series, config), nil
}
