package charting

import (
	"fmt"
	"strings"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// Boundary 标识通道边界角色。
type Boundary uint8

const (
	BoundaryUpper Boundary = iota
	BoundaryLower
	BoundaryMedian
)

// Label 返回该边界的规范标签。
func (b Boundary) Label() string {
	switch b {
	case BoundaryUpper:
		return "upper"
	case BoundaryLower:
		return "lower"
	default:
		return "median"
	}
}

// ChannelBoundaryIndicator 为图表叠加层处理通道边界值：
// 数值指标原样透传，通道类指标按配置提取上沿、下沿或中位数。
type ChannelBoundaryIndicator struct {
	ta.Indicator
	boundary Boundary
	label    string
}

// IndicatorSimpleName 返回指标的简单名。
func IndicatorSimpleName(indicator ta.Indicator) string {
	if descriptor := indicator.SerializationDescriptor(); descriptor != nil {
		if name := descriptor.GetType(); name != "" {
			return name
		}
	}
	return "UnknownIndicator"
}

// NewChannelBoundaryIndicator 包装输出数值的指标并透传其值。
func NewChannelBoundaryIndicator(indicator ta.Indicator, boundary Boundary, label string) (ChannelBoundaryIndicator, error) {
	if indicator.Series() == nil {
		return ChannelBoundaryIndicator{}, fmt.Errorf("指标没有附加到行情序列")
	}
	return ChannelBoundaryIndicator{
		Indicator: indicator,
		boundary:  boundary,
		label:     resolveBoundaryLabel(label, IndicatorSimpleName(indicator), boundary),
	}, nil
}

// NewElliottChannelBoundaryIndicator 从逐根输出 Elliott 通道的指标提取选定边界。
func NewElliottChannelBoundaryIndicator(series *ta.Series, channel *ta.ElliottChannelIndicator, boundary Boundary, label string) ChannelBoundaryIndicator {
	indicator := series.Map(channel.UnstableBars(), func(index int, _ ta.Bar) num.Num {
		value := channel.Value(index)
		switch boundary {
		case BoundaryUpper:
			return value.Upper
		case BoundaryLower:
			return value.Lower
		default:
			return value.Median
		}
	})
	return ChannelBoundaryIndicator{
		Indicator: indicator,
		boundary:  boundary,
		label:     resolveBoundaryLabel(label, "ElliottChannelIndicator", boundary),
	}
}

// Boundary 返回配置的边界角色。
func (b ChannelBoundaryIndicator) Boundary() Boundary { return b.boundary }

// String 返回图例标签。
func (b ChannelBoundaryIndicator) String() string { return b.label }

func resolveBoundaryLabel(label, baseLabel string, boundary Boundary) string {
	if strings.TrimSpace(label) != "" {
		return label
	}
	boundaryLabel := boundary.Label()
	if strings.TrimSpace(baseLabel) == "" {
		return boundaryLabel
	}
	return baseLabel + " (" + boundaryLabel + ")"
}
