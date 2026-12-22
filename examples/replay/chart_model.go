package replay

import (
	"fmt"
	"image/color"
	"math"
	"strconv"

	"github.com/biuware/ta4go/examples/charting"
)

// replayPalette 是候选层的循环配色。
var replayPalette = []color.RGBA{
	{R: 0xFF, G: 0x98, B: 0x00, A: 0xFF},
	{R: 0x4C, G: 0xAF, B: 0x50, A: 0xFF},
	{R: 0xE9, G: 0x1E, B: 0x63, A: 0xFF},
	{R: 0x03, G: 0xA9, B: 0xF4, A: 0xFF},
	{R: 0x9C, G: 0x27, B: 0xB0, A: 0xFF},
	{R: 0xCD, G: 0xDC, B: 0x39, A: 0xFF},
	{R: 0x79, G: 0x55, B: 0x48, A: 0xFF},
	{R: 0x00, G: 0xBC, B: 0xD4, A: 0xFF},
}

var (
	replayPivotColor        = color.RGBA{R: 0xB0, G: 0xBE, B: 0xC5, A: 0xFF}
	replayConfirmationColor = color.RGBA{R: 0xFF, G: 0xEB, B: 0x3B, A: 0xFF}
	replayAsOfColor         = color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
)

// ChartPoint 是图层折线上的一个点，BarIndex 相对窗口。
type ChartPoint struct {
	BarIndex int
	Y        float64
}

// ChartLabel 是图层上的文本标注，BarIndex 相对窗口。
type ChartLabel struct {
	BarIndex  int
	Y         float64
	Text      string
	Placement charting.LabelPlacement
	Color     color.RGBA
}

// ChartLayer 是一个可绘制的叠加层。
type ChartLayer struct {
	Name      string
	Color     color.RGBA
	Width     float64
	Line      []ChartPoint
	Labels    []ChartLabel
	Candidate int
}

// ReplayChartModel 是可绘制的帧图表：K 线窗口加注释层。
// 图层标签的索引相对窗口；加上 WindowStart 得到源 K 线索引。
type ReplayChartModel struct {
	Title       string
	WindowStart int
	Layers      []ChartLayer
	AxisLow     float64
	AxisHigh    float64
	Candles     []charting.Candle
	Bars        []PriceBar
}

// BuildReplayChartModel 根据帧和保留 K 线构建图表模型。
func BuildReplayChartModel(frame *Frame, bars []PriceBar) (*ReplayChartModel, error) {
	offset := frame.WindowStart
	candles := make([]charting.Candle, 0, frame.Cursor-offset+1)
	for index := offset; index <= frame.Cursor; index++ {
		bar := bars[index]
		open, err := parseFloat64(bar.Open)
		if err != nil {
			return nil, fmt.Errorf("K 线 open 不是有效数字：%w", err)
		}
		high, _ := parseFloat64(bar.High)
		low, _ := parseFloat64(bar.Low)
		closePrice, _ := parseFloat64(bar.Close)
		volume, _ := parseFloat64(bar.Volume)
		candles = append(candles, charting.Candle{Open: open, High: high, Low: low, Close: closePrice, Volume: volume})
	}
	var layers []ChartLayer
	pivotLabels := make([]ChartLabel, 0, len(frame.Pivots))
	pivotPoints := make([]ChartPoint, 0, len(frame.Pivots))
	confirmationLabels := make([]ChartLabel, 0, len(frame.Pivots))
	for _, pivot := range frame.Pivots {
		price, err := parseFloat64(pivot.Price)
		if err != nil {
			return nil, fmt.Errorf("枢轴价格不是有效数字：%w", err)
		}
		placement := charting.LabelBelow
		prefix := "L"
		if pivot.Type == "HIGH" {
			placement = charting.LabelAbove
			prefix = "H"
		}
		if pivot.InWindow {
			pivotLabels = append(pivotLabels, ChartLabel{BarIndex: pivot.Index - offset, Y: price,
				Text: prefix + strconv.Itoa(pivot.Index), Placement: placement, Color: replayPivotColor})
			pivotPoints = append(pivotPoints, ChartPoint{BarIndex: pivot.Index - offset, Y: price})
		}
		if pivot.ConfirmationIndex >= offset {
			confirmationBar := bars[pivot.ConfirmationIndex]
			confirmationClose, _ := parseFloat64(confirmationBar.Close)
			confirmationColor := replayConfirmationColor
			if pivot.NewlyConfirmed {
				confirmationColor = replayAsOfColor
			}
			confirmationLabels = append(confirmationLabels, ChartLabel{
				BarIndex: pivot.ConfirmationIndex - offset, Y: confirmationClose,
				Text: "c" + strconv.Itoa(pivot.Index), Placement: charting.LabelCenter, Color: confirmationColor})
		}
	}
	layers = append(layers,
		ChartLayer{Name: "Confirmed pivots", Color: replayPivotColor, Width: 1, Line: pivotPoints,
			Labels: pivotLabels, Candidate: -1},
		ChartLayer{Name: "Confirmation bars (cN = pivot N confirmed)", Color: replayConfirmationColor,
			Width: 0.5, Labels: confirmationLabels, Candidate: -1})
	for _, candidate := range frame.Candidates {
		if !candidate.Overlayed {
			continue
		}
		layerColor := replayPalette[candidate.Ordinal%len(replayPalette)]
		width := 1.6
		if candidate.Selected {
			width = 3.0
		}
		labels := make([]ChartLabel, 0, len(candidate.Placement))
		points := make([]ChartPoint, 0, len(candidate.Placement))
		marker := "#" + strconv.Itoa(candidate.Ordinal+1)
		if candidate.Selected {
			marker += "*"
		}
		for _, point := range candidate.Placement {
			if !point.InWindow {
				continue
			}
			price, _ := parseFloat64(point.Price)
			placement := charting.LabelBelow
			if point.Type == "HIGH" {
				placement = charting.LabelAbove
			}
			labels = append(labels, ChartLabel{BarIndex: point.Index - offset, Y: price, Text: marker,
				Placement: placement, Color: layerColor})
			points = append(points, ChartPoint{BarIndex: point.Index - offset, Y: price})
		}
		shortKey := candidate.CandidateKey
		if len(shortKey) > 8 {
			shortKey = shortKey[:8]
		}
		layers = append(layers, ChartLayer{
			Name:  "#" + strconv.Itoa(candidate.Ordinal+1) + " " + shortKey + " " + candidate.Direction,
			Color: layerColor, Width: width, Line: points, Labels: labels, Candidate: candidate.Ordinal})
	}
	asOfHigh := candles[len(candles)-1].High
	layers = append(layers, ChartLayer{Name: "As-of bar", Color: replayAsOfColor, Width: 0.5,
		Labels: []ChartLabel{{BarIndex: frame.Cursor - offset, Y: asOfHigh,
			Text: "as-of " + strconv.Itoa(frame.Cursor), Placement: charting.LabelAbove,
			Color: replayAsOfColor}}, Candidate: -1})
	axisLow, err := parseFloat64(frame.Axis.Low)
	if err != nil {
		return nil, fmt.Errorf("轴下限不是有效数字：%w", err)
	}
	axisHigh, _ := parseFloat64(frame.Axis.High)
	margin := (axisHigh - axisLow) * 0.04
	if margin <= 0 {
		margin = axisHigh * 8e-16
	}
	return &ReplayChartModel{Title: replayChartTitle(frame), WindowStart: offset, Layers: layers,
		AxisLow: axisLow - margin, AxisHigh: axisHigh + margin, Candles: candles, Bars: bars[offset : frame.Cursor+1]}, nil
}

func replayChartTitle(frame *Frame) string {
	title := frame.ComparisonKey + " | bar " + strconv.Itoa(frame.Cursor) + " " + frame.AsOfTime +
		" | " + frame.Status
	if frame.Direction != "" {
		title += " " + frame.Direction
	}
	title += " | " + strconv.Itoa(len(frame.Candidates)) + " candidate(s)"
	if frame.Truncated > 0 {
		title += ", " + strconv.Itoa(frame.Truncated) + " not drawn"
	}
	return title
}

func parseFloat64(text string) (float64, error) {
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, err
	}
	return value, nil
}

// RenderReplayChartPNG 把模型渲染为蜡烛图 PNG，各图层折线与标注叠加其上。
func (m *ReplayChartModel) RenderReplayChartPNG() ([]byte, error) {
	overlays := make([]charting.OverlayLine, 0, len(m.Layers))
	annotations := make([]charting.ChartAnnotation, 0, 16)
	for _, layer := range m.Layers {
		if len(layer.Line) == 0 {
			continue
		}
		values := make([]float64, len(m.Candles))
		for index := range values {
			values[index] = math.NaN()
		}
		for _, point := range layer.Line {
			if point.BarIndex >= 0 && point.BarIndex < len(values) {
				values[point.BarIndex] = point.Y
			}
		}
		overlays = append(overlays, charting.OverlayLine{Name: layer.Name, Color: layer.Color, Values: values})
	}
	for _, layer := range m.Layers {
		for _, label := range layer.Labels {
			if label.BarIndex < 0 || label.BarIndex >= len(m.Candles) {
				continue
			}
			annotations = append(annotations, charting.ChartAnnotation{BarIndex: label.BarIndex, Y: label.Y,
				Text: label.Text, Placement: label.Placement, Color: label.Color})
		}
	}
	return charting.RenderCandlestickChart(m.Title, m.Candles, overlays, annotations)
}
