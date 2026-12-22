// Package rules 提供命名规则示例。
package rules

import (
	"errors"
	"strconv"

	"github.com/shopspring/decimal"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// ThresholdDirection 指定 RSI 阈值方向。
type ThresholdDirection uint8

const (
	AboveThreshold ThresholdDirection = iota
	BelowThreshold
)

func (d ThresholdDirection) String() string {
	if d == BelowThreshold {
		return "BELOW"
	}
	return "ABOVE"
}

// RsiThresholdRule 是按方向比较 RSI 与阈值的命名规则。
type RsiThresholdRule struct {
	Name      string
	Period    int
	Threshold num.Num
	Direction ThresholdDirection
	Rule      ta.Rule
}

func normalizeThreshold(series *ta.Series, threshold num.Num) (num.Num, error) {
	if threshold.IsNaN() || threshold.IsDouble() && (threshold.Float64() > 1e308 || threshold.Float64() < -1e308) {
		return num.NaN(), errors.New("RSI 阈值必须是有限数值")
	}
	prototype := series.Bar(0).Close
	if prototype.IsDouble() == threshold.IsDouble() {
		return threshold, nil
	}
	if prototype.IsDouble() {
		value, err := strconv.ParseFloat(threshold.String(), 64)
		if err != nil {
			return num.NaN(), errors.New("RSI 阈值必须是有限数值")
		}
		return num.Double(value), nil
	}
	value, err := num.Parse(threshold.String())
	if err != nil {
		return num.NaN(), errors.New("RSI 阈值必须是有限数值")
	}
	return value, nil
}

func formatThreshold(threshold num.Num) string {
	text := threshold.String()
	value, err := decimal.NewFromString(text)
	if err != nil {
		return text
	}
	trimmed := value.Truncate(0)
	if value.Equal(trimmed) {
		return trimmed.String()
	}
	return text
}

// NewRsiThresholdRule 创建强类型参数的 RSI 阈值规则。
func NewRsiThresholdRule(series *ta.Series, direction ThresholdDirection, period int, threshold num.Num) (*RsiThresholdRule, error) {
	if series == nil || series.Len() == 0 {
		return nil, errors.New("RSI 阈值规则需要有效行情序列")
	}
	if period <= 0 {
		return nil, errors.New("RSI 阈值规则周期必须大于零")
	}
	if direction != AboveThreshold && direction != BelowThreshold {
		return nil, errors.New("RSI 阈值规则方向无效")
	}
	normalized, err := normalizeThreshold(series, threshold)
	if err != nil {
		return nil, err
	}
	label, err := ta.BuildNamedStrategyLabel("RsiThresholdRule", direction.String(), strconv.Itoa(period), formatThreshold(normalized))
	if err != nil {
		return nil, err
	}
	rsi := series.Close().RSI(period)
	rule := func(index int) bool {
		value := rsi.Value(index)
		if direction == AboveThreshold {
			return normalized.Less(value)
		}
		return value.Less(normalized)
	}
	return &RsiThresholdRule{Name: label, Period: period, Threshold: normalized, Direction: direction, Rule: rule}, nil
}

// ParseRsiThresholdRule 按标签参数解析 RSI 阈值规则。
func ParseRsiThresholdRule(series *ta.Series, params ...string) (*RsiThresholdRule, error) {
	if len(params) != 3 {
		return nil, errors.New("RSI 阈值规则需要方向、周期、阈值三个参数")
	}
	var direction ThresholdDirection
	switch params[0] {
	case "ABOVE":
		direction = AboveThreshold
	case "BELOW":
		direction = BelowThreshold
	default:
		return nil, errors.New("RSI 阈值规则方向必须是 ABOVE 或 BELOW")
	}
	period, err := strconv.Atoi(params[1])
	if err != nil {
		return nil, errors.New("RSI 阈值规则周期必须是整数")
	}
	if series == nil || series.Len() == 0 {
		return nil, errors.New("RSI 阈值规则需要有效行情序列")
	}
	prototype := series.Bar(0).Close
	var threshold num.Num
	if prototype.IsDouble() {
		value, err := strconv.ParseFloat(params[2], 64)
		if err != nil {
			return nil, errors.New("RSI 阈值必须是有限数值")
		}
		threshold = num.Double(value)
	} else {
		value, err := num.Parse(params[2])
		if err != nil {
			return nil, errors.New("RSI 阈值必须是有限数值")
		}
		threshold = value
	}
	return NewRsiThresholdRule(series, direction, period, threshold)
}

// AverageType 指定移动平均线类型。
type AverageType uint8

const (
	SMAverage AverageType = iota
	EMAverge
)

func (a AverageType) String() string {
	if a == EMAverge {
		return "EMA"
	}
	return "SMA"
}

// CrossDirection 指定收盘价穿越均线的方向。
type CrossDirection uint8

const (
	CrossUp CrossDirection = iota
	CrossDown
)

func (d CrossDirection) String() string {
	if d == CrossDown {
		return "DOWN"
	}
	return "UP"
}

// ClosePriceCrossedMovingAverageRule 是收盘价穿越移动均线的命名规则。
type ClosePriceCrossedMovingAverageRule struct {
	Name        string
	Period      int
	AverageType AverageType
	Direction   CrossDirection
	Rule        ta.Rule
}

// NewClosePriceCrossedMovingAverageRule 创建收盘价穿越均线规则。
func NewClosePriceCrossedMovingAverageRule(series *ta.Series, averageType AverageType, direction CrossDirection, period int) (*ClosePriceCrossedMovingAverageRule, error) {
	if series == nil || series.Len() == 0 {
		return nil, errors.New("收盘价穿越规则需要有效行情序列")
	}
	if period <= 0 {
		return nil, errors.New("收盘价穿越规则周期必须大于零")
	}
	label, err := ta.BuildNamedStrategyLabel("ClosePriceCrossedMovingAverageRule", direction.String(), averageType.String(), strconv.Itoa(period))
	if err != nil {
		return nil, err
	}
	closePrice := series.Close()
	var movingAverage ta.Indicator
	if averageType == EMAverge {
		movingAverage = closePrice.EMA(period)
	} else {
		movingAverage = closePrice.SMA(period)
	}
	var rule ta.Rule
	if direction == CrossUp {
		rule = closePrice.CrossedUp(movingAverage)
	} else {
		rule = closePrice.CrossedDown(movingAverage)
	}
	return &ClosePriceCrossedMovingAverageRule{Name: label, Period: period, AverageType: averageType, Direction: direction, Rule: rule}, nil
}

// ParseClosePriceCrossedMovingAverageRule 按标签参数解析收盘价穿越规则。
func ParseClosePriceCrossedMovingAverageRule(series *ta.Series, params ...string) (*ClosePriceCrossedMovingAverageRule, error) {
	if len(params) != 3 {
		return nil, errors.New("收盘价穿越规则需要方向、均线类型、周期三个参数")
	}
	var direction CrossDirection
	switch params[0] {
	case "UP":
		direction = CrossUp
	case "DOWN":
		direction = CrossDown
	default:
		return nil, errors.New("收盘价穿越规则方向必须是 UP 或 DOWN")
	}
	var averageType AverageType
	switch params[1] {
	case "SMA":
		averageType = SMAverage
	case "EMA":
		averageType = EMAverge
	default:
		return nil, errors.New("收盘价穿越规则均线类型必须是 SMA 或 EMA")
	}
	period, err := strconv.Atoi(params[2])
	if err != nil {
		return nil, errors.New("收盘价穿越规则周期必须是整数")
	}
	return NewClosePriceCrossedMovingAverageRule(series, averageType, direction, period)
}
