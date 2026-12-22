package charting

import (
	"cmp"
	"slices"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// LabelPlacement 标注相对 K 线的位置。
type LabelPlacement uint8

const (
	LabelAbove LabelPlacement = iota
	LabelBelow
	LabelCenter
)

// ChartColor 以 RGBA 描述图表颜色。
type ChartColor struct{ R, G, B, A uint8 }

// BarLabel 是叠加在图表上的一条 K 线标注。
type BarLabel struct {
	BarIndex  int
	YValue    num.Num
	Text      string
	Placement LabelPlacement
	Color     *ChartColor
	FontScale float64
}

// NewBarLabel 创建默认缩放的标注。
func NewBarLabel(barIndex int, yValue num.Num, text string, placement LabelPlacement) BarLabel {
	return BarLabel{BarIndex: barIndex, YValue: yValue, Text: text, Placement: placement, FontScale: 1}
}

// Validate 校验标注内容：barIndex 必须非负，fontScale 必须为正的有限值。
func (l BarLabel) Validate() error {
	if l.BarIndex < 0 {
		return &barLabelError{"barIndex 必须非负"}
	}
	if !(l.FontScale > 0) {
		return &barLabelError{"fontScale 必须为正的有限值"}
	}
	return nil
}

type barLabelError struct{ message string }

func (e *barLabelError) Error() string { return e.message }

// BarSeriesLabelIndicator 在标记索引处输出标签 Y 值，其余位置为 NaN。
type BarSeriesLabelIndicator struct {
	series        *ta.Series
	labels        []BarLabel
	labelsByIndex map[int]BarLabel
}

// NewBarSeriesLabelIndicator 构建标注指标，输入按 K 线索引升序整理，重复索引保留最后一个。
func NewBarSeriesLabelIndicator(series *ta.Series, labels []BarLabel) (*BarSeriesLabelIndicator, error) {
	sorted := make([]BarLabel, 0, len(labels))
	for _, label := range labels {
		if err := label.Validate(); err != nil {
			return nil, err
		}
		sorted = append(sorted, label)
	}
	slices.SortStableFunc(sorted, func(left, right BarLabel) int { return cmp.Compare(left.BarIndex, right.BarIndex) })
	byIndex := make(map[int]BarLabel, len(sorted))
	for _, label := range sorted {
		byIndex[label.BarIndex] = label
	}
	return &BarSeriesLabelIndicator{series: series, labels: sorted, labelsByIndex: byIndex}, nil
}

// Value 在标记索引处返回标签 Y 值，否则返回 NaN。
func (x *BarSeriesLabelIndicator) Value(index int) num.Num {
	if label, ok := x.labelsByIndex[index]; ok {
		return label.YValue
	}
	return num.NaN()
}

// UnstableBars 返回预热长度，标注没有不稳定 K 线。
func (x *BarSeriesLabelIndicator) UnstableBars() int { return 0 }

// Series 返回关联行情。
func (x *BarSeriesLabelIndicator) Series() *ta.Series { return x.series }

// Labels 返回按索引升序的标注列表副本。
func (x *BarSeriesLabelIndicator) Labels() []BarLabel {
	labels := make([]BarLabel, len(x.labels))
	copy(labels, x.labels)
	return labels
}
