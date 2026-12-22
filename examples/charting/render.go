package charting

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
)

// Canvas 是图表渲染画布，输出 PNG 时无需外部依赖。
type Canvas struct {
	pixels *image.RGBA
}

// NewCanvas 创建指定尺寸的画布并填充背景色。
func NewCanvas(width, height int, background color.RGBA) (*Canvas, error) {
	if err := ValidateChartImageSize(width, height); err != nil {
		return nil, err
	}
	canvas := &Canvas{pixels: image.NewRGBA(image.Rect(0, 0, width, height))}
	canvas.FillRect(image.Rect(0, 0, width, height), background)
	return canvas, nil
}

// Width 返回画布宽度。
func (c *Canvas) Width() int { return c.pixels.Bounds().Dx() }

// Height 返回画布高度。
func (c *Canvas) Height() int { return c.pixels.Bounds().Dy() }

// FillRect 用纯色填充矩形。
func (c *Canvas) FillRect(rect image.Rectangle, col color.RGBA) {
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			c.pixels.SetRGBA(x, y, col)
		}
	}
}

// SetPixel 写入单个像素。
func (c *Canvas) SetPixel(x, y int, col color.RGBA) {
	if (image.Point{X: x, Y: y}).In(c.pixels.Bounds()) {
		c.pixels.SetRGBA(x, y, col)
	}
}

// At 读取像素颜色。
func (c *Canvas) At(x, y int) color.RGBA {
	return color.RGBAModel.Convert(c.pixels.At(x, y)).(color.RGBA)
}

// DrawLine 绘制任意斜率的线段（Bresenham），线宽向两端扩展。
func (c *Canvas) DrawLine(x0, y0, x1, y1 int, col color.RGBA, width int) {
	dx := abs(x1 - x0)
	dy := -abs(y1 - y0)
	sx, sy := -1, -1
	if x0 < x1 {
		sx = 1
	}
	if y0 < y1 {
		sy = 1
	}
	err := dx + dy
	x, y := x0, y0
	for {
		c.strokeDot(x, y, col, width)
		if x == x1 && y == y1 {
			break
		}
		double := 2 * err
		if double >= dy {
			err += dy
			x += sx
		}
		if double <= dx {
			err += dx
			y += sy
		}
	}
}

func (c *Canvas) strokeDot(x, y int, col color.RGBA, width int) {
	if width <= 1 {
		c.SetPixel(x, y, col)
		return
	}
	radius := width / 2
	for offsetY := -radius; offsetY <= radius; offsetY++ {
		for offsetX := -radius; offsetX <= radius; offsetX++ {
			c.SetPixel(x+offsetX, y+offsetY, col)
		}
	}
}

// DrawRectStroke 绘制矩形边框。
func (c *Canvas) DrawRectStroke(rect image.Rectangle, col color.RGBA, width int) {
	c.DrawLine(rect.Min.X, rect.Min.Y, rect.Max.X-1, rect.Min.Y, col, width)
	c.DrawLine(rect.Min.X, rect.Max.Y-1, rect.Max.X-1, rect.Max.Y-1, col, width)
	c.DrawLine(rect.Min.X, rect.Min.Y, rect.Min.X, rect.Max.Y-1, col, width)
	c.DrawLine(rect.Max.X-1, rect.Min.Y, rect.Max.X-1, rect.Max.Y-1, col, width)
}

// TextHeight 是位图字体的字符高度。
const TextHeight = 7

// TextWidth 返回文本的像素宽度（5 列字模加 1 列间隔）。
func TextWidth(text string) int { return max(0, 6*len([]rune(text))-1) }

// DrawText 以 5x7 位图字体绘制文本，(x, y) 为左上角。
func (c *Canvas) DrawText(x, y int, text string, col color.RGBA) {
	cursor := x
	for _, symbol := range text {
		glyph, ok := fontGlyph(symbol)
		if !ok {
			glyph, _ = fontGlyph('?')
		}
		for column := range 5 {
			bits := glyph[column]
			for row := range 7 {
				if bits&(1<<row) != 0 {
					c.SetPixel(cursor+column, y+row, col)
				}
			}
		}
		cursor += 6
	}
}

// PNG 编码画布。
func (c *Canvas) PNG() ([]byte, error) {
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, c.pixels); err != nil {
		return nil, fmt.Errorf("PNG 编码失败：%w", err)
	}
	return buffer.Bytes(), nil
}

// LinearScale 把数值区间线性映射到像素区间。
type LinearScale struct {
	sourceLow, sourceHigh float64
	targetLow, targetHigh float64
}

// NewLinearScale 创建线性映射，源区间不得退化。
func NewLinearScale(sourceLow, sourceHigh float64, targetLow, targetHigh float64) LinearScale {
	return LinearScale{sourceLow: sourceLow, sourceHigh: sourceHigh, targetLow: targetLow, targetHigh: targetHigh}
}

// Map 把值映射到目标区间，超出源区间时按线性外推。
func (s LinearScale) Map(value float64) float64 {
	if math.Abs(s.sourceHigh-s.sourceLow) < 1e-15 {
		return (s.targetLow + s.targetHigh) / 2
	}
	fraction := (value - s.sourceLow) / (s.sourceHigh - s.sourceLow)
	return s.targetLow + fraction*(s.targetHigh-s.targetLow)
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
