package charting

import (
	"image/color"
	"math"

	"github.com/shopspring/decimal"
)

// 图表背景、网格、线条与相关性色标端点的配色。
var (
	ChartBackground = color.RGBA{R: 0xFA, G: 0xFA, B: 0xF8, A: 0xFF}
	ChartGrid       = color.RGBA{R: 0xD9, G: 0xD9, B: 0xD4, A: 0xFF}
	ChartLine       = color.RGBA{R: 0x33, G: 0x33, B: 0x33, A: 0xFF}
	// 相关性色标端点。
	correlationLow  = color.RGBA{R: 0x21, G: 0x66, B: 0xAC, A: 0xFF}
	correlationHigh = color.RGBA{R: 0xB2, G: 0x18, B: 0x2B, A: 0xFF}
)

// interpolateColor 在两色之间按比例插值，各通道按四舍五入取整。
func interpolateColor(start, end color.RGBA, fraction float64) color.RGBA {
	red := math.Round(float64(start.R) + fraction*(float64(end.R)-float64(start.R)))
	green := math.Round(float64(start.G) + fraction*(float64(end.G)-float64(start.G)))
	blue := math.Round(float64(start.B) + fraction*(float64(end.B)-float64(start.B)))
	return color.RGBA{R: uint8(red), G: uint8(green), B: uint8(blue), A: 0xFF}
}

// CorrelationColor 返回相关系数的色标颜色：[-1, 0) 从蓝到白，(0, 1] 从白到红，
// 色标按 0.1 步长建表并取不大于系数的最大档位。
func CorrelationColor(coefficient float64) color.RGBA {
	steps := correlationPalette()
	step := max(int(math.Floor((coefficient+1.0)*10.0+1e-9)), 0)
	if step > 20 {
		step = 20
	}
	return steps[step]
}

func correlationPalette() []color.RGBA {
	palette := make([]color.RGBA, 21)
	white := color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	for step := range 21 {
		value := -1.0 + float64(step)/10.0
		normalized := (value + 1.0) / 2.0
		if normalized < 0.5 {
			palette[step] = interpolateColor(correlationLow, white, normalized*2.0)
		} else {
			palette[step] = interpolateColor(white, correlationHigh, (normalized-0.5)*2.0)
		}
	}
	return palette
}

// AnnotationColor 返回热图标注的文本颜色：|系数| >= 0.55 用白色，否则用深灰。
func AnnotationColor(coefficient float64) color.RGBA {
	if math.Abs(coefficient) >= 0.55 {
		return color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	}
	return ChartLine
}

// FormatCorrelationLabel 以两位小数（HALF_UP 进位）格式化系数。
func FormatCorrelationLabel(coefficient float64) string {
	rounded := decimal.NewFromFloat(coefficient).Round(2)
	return rounded.StringFixed(2)
}
