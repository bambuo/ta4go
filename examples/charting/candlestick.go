package charting

import (
	"fmt"
	"image"
	"image/color"
)

// Candle 是一根 OHLC K 线。
type Candle struct {
	Open, High, Low, Close float64
	Volume                 float64
}

// OverlayLine 是叠加在 K 线图上的折线序列，索引对齐 K 线。
type OverlayLine struct {
	Name   string
	Color  color.RGBA
	Values []float64
}

// ChartAnnotation 是叠加在 K 线图上的文本标注。
type ChartAnnotation struct {
	BarIndex  int
	Y         float64
	Text      string
	Placement LabelPlacement
	Color     color.RGBA
}

// 蜡烛图配色。
var (
	CandleUpColor   = color.RGBA{R: 0x4C, G: 0xAF, B: 0x50, A: 0xFF}
	CandleDownColor = color.RGBA{R: 0xF4, G: 0x43, B: 0x36, A: 0xFF}
	CandleWickColor = color.RGBA{R: 0x75, G: 0x75, B: 0x75, A: 0xFF}
)

// RenderCandlestickChart 渲染蜡烛图 PNG，可叠加折线与标注。
func RenderCandlestickChart(title string, candles []Candle, overlays []OverlayLine,
	annotations []ChartAnnotation) ([]byte, error) {
	if len(candles) == 0 {
		return nil, fmt.Errorf("蜡烛图需要至少一根 K 线")
	}
	const margin = 12
	const headerHeight = 30
	const footerHeight = 22
	const column = 9
	const plotHeight = 300
	width := margin*2 + len(candles)*column
	height := headerHeight + margin + plotHeight + footerHeight + margin
	canvas, err := NewCanvas(width, height, ChartBackground)
	if err != nil {
		return nil, err
	}
	canvas.DrawText(margin, margin, title, ChartLine)
	low, high := candles[0].Low, candles[0].High
	for _, candle := range candles {
		low = min(low, candle.Low)
		high = max(high, candle.High)
	}
	for _, overlay := range overlays {
		for _, value := range overlay.Values {
			if value != value || value > 1e308 || value < -1e308 {
				continue
			}
			low = min(low, value)
			high = max(high, value)
		}
	}
	if high == low {
		high = low + 1
	}
	padding := (high - low) * 0.04
	low -= padding
	high += padding
	plotTop := headerHeight + margin
	plotBottom := plotTop + plotHeight
	yScale := NewLinearScale(low, high, float64(plotBottom), float64(plotTop))
	for index, candle := range candles {
		centerX := margin + index*column + column/2
		bodyTop := int(yScale.Map(max(candle.Open, candle.Close)))
		bodyBottom := int(yScale.Map(min(candle.Open, candle.Close)))
		if bodyBottom-bodyTop < 1 {
			bodyBottom = bodyTop + 1
		}
		bodyColor := CandleUpColor
		if candle.Close < candle.Open {
			bodyColor = CandleDownColor
		}
		wickTop := int(yScale.Map(candle.High))
		wickBottom := int(yScale.Map(candle.Low))
		canvas.DrawLine(centerX, wickTop, centerX, wickBottom, CandleWickColor, 1)
		canvas.FillRect(image.Rect(centerX-3, bodyTop, centerX+3, bodyBottom), bodyColor)
	}
	for _, overlay := range overlays {
		previousX, previousY := -1, -1
		for index, value := range overlay.Values {
			if value != value || value > 1e308 || value < -1e308 {
				previousX, previousY = -1, -1
				continue
			}
			x := margin + index*column + column/2
			y := int(yScale.Map(value))
			if previousX >= 0 {
				canvas.DrawLine(previousX, previousY, x, y, overlay.Color, 2)
			}
			previousX, previousY = x, y
		}
	}
	for _, annotation := range annotations {
		if annotation.BarIndex < 0 || annotation.BarIndex >= len(candles) {
			continue
		}
		x := margin + annotation.BarIndex*column + column/2
		y := int(yScale.Map(annotation.Y))
		offset := 4
		switch annotation.Placement {
		case LabelAbove:
			y -= TextHeight + 2
		case LabelBelow:
			y += 2
		default:
			y -= TextHeight / 2
			offset = 2
		}
		canvas.DrawText(x-offset, y, annotation.Text, annotation.Color)
	}
	// 价格轴刻度。
	for step := range 5 {
		value := low + (high-low)*float64(step)/4.0
		y := int(yScale.Map(value))
		canvas.DrawLine(margin-5, y, margin, y, ChartLine, 1)
		canvas.DrawText(2, y-TextHeight/2, FormatCorrelationLabel(value), ChartLine)
	}
	return canvas.PNG()
}
