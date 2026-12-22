package charting_test

import (
	"bytes"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/biuware/ta4go/examples/charting"
)

func TestCorrelationPalette(t *testing.T) {
	endpoints := []struct {
		coefficient float64
		want        color.RGBA
	}{
		{-1, color.RGBA{R: 0x21, G: 0x66, B: 0xAC, A: 0xFF}},
		{0, color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}},
		{1, color.RGBA{R: 0xB2, G: 0x18, B: 0x2B, A: 0xFF}},
	}
	for _, test := range endpoints {
		if got := charting.CorrelationColor(test.coefficient); got != test.want {
			t.Errorf("CorrelationColor(%v) = %v，期望 %v", test.coefficient, got, test.want)
		}
	}

	palette := make([]color.RGBA, 21)
	for step := range palette {
		coefficient := -1.0 + float64(step)/10.0
		palette[step] = charting.CorrelationColor(coefficient)
		if palette[step].A != 0xFF {
			t.Errorf("色标 step %d 的透明度 = %d，期望 255", step, palette[step].A)
		}
		if step > 0 && palette[step] == palette[step-1] {
			t.Errorf("相邻色标 step %d 与 step %d 颜色相同：%v", step-1, step, palette[step])
		}
	}

	for step := 1; step <= 10; step++ {
		previous, current := palette[step-1], palette[step]
		if current.R < previous.R || current.G < previous.G || current.B < previous.B {
			t.Errorf("负相关段色标未逐步变亮：step %d %v -> %v", step-1, previous, current)
		}
	}
	for step := 11; step <= 20; step++ {
		previous, current := palette[step-1], palette[step]
		if current.R > previous.R || current.G > previous.G || current.B > previous.B {
			t.Errorf("正相关段色标未逐步变红：step %d %v -> %v", step-1, previous, current)
		}
	}

	clampSamples := []struct {
		coefficient float64
		want        color.RGBA
	}{
		{-1.5, palette[0]},
		{1.5, palette[20]},
		{-0.95, palette[0]},
		{-0.9, palette[1]},
		{0.12, palette[11]},
		{0.19, palette[11]},
		{0.2, palette[12]},
	}
	for _, sample := range clampSamples {
		if got := charting.CorrelationColor(sample.coefficient); got != sample.want {
			t.Errorf("CorrelationColor(%v) = %v，期望分档颜色 %v", sample.coefficient, got, sample.want)
		}
	}
}

func TestAnnotationColor(t *testing.T) {
	white := color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	tests := []struct {
		coefficient float64
		want        color.RGBA
	}{
		{0, charting.ChartLine},
		{0.549999, charting.ChartLine},
		{-0.549999, charting.ChartLine},
		{0.55, white},
		{-0.55, white},
		{1.25, white},
		{-1.25, white},
	}
	for _, test := range tests {
		if got := charting.AnnotationColor(test.coefficient); got != test.want {
			t.Errorf("AnnotationColor(%v) = %v，期望 %v", test.coefficient, got, test.want)
		}
	}
}

func TestCorrelationLabelFormatting(t *testing.T) {
	exact := []struct {
		coefficient float64
		want        string
	}{
		{1.0, "1.00"},
		{-1.0, "-1.00"},
		{0, "0.00"},
		{0.125, "0.13"},
		{-0.005, "-0.01"},
		{0.0049, "0.00"},
		{0.5499999, "0.55"},
		{1.0001, "1.00"},
	}
	for _, test := range exact {
		if got := charting.FormatCorrelationLabel(test.coefficient); got != test.want {
			t.Errorf("FormatCorrelationLabel(%v) = %q，期望 %q", test.coefficient, got, test.want)
		}
	}

	pattern := regexp.MustCompile(`^-?[0-9]+\.[0-9]{2}$`)
	for _, coefficient := range []float64{-1, -0.75, -0.125, 0, 0.005, 0.555, 1} {
		text := charting.FormatCorrelationLabel(coefficient)
		if !pattern.MatchString(text) {
			t.Errorf("FormatCorrelationLabel(%v) = %q，未保留两位小数", coefficient, text)
		}
		parsed, err := strconv.ParseFloat(text, 64)
		if err != nil {
			t.Errorf("标注 %q 无法解析：%v", text, err)
			continue
		}
		if math.Abs(parsed-coefficient) > 0.0051 {
			t.Errorf("FormatCorrelationLabel(%v) = %q，舍入误差过大", coefficient, text)
		}
	}
}

func TestRenderCorrelationHeatmapPNG(t *testing.T) {
	assets := []string{"BTC", "ETH", "AAPL", "SPX"}
	coefficients := [][]float64{
		{1.0, 0.82, 0.21, -0.35},
		{0.82, 1.0, 0.18, -0.30},
		{0.21, 0.18, 1.0, 0.64},
		{-0.35, -0.30, 0.64, 1.0},
	}
	data, err := charting.RenderCorrelationHeatmap("Adjusted price correlations", assets, coefficients)
	if err != nil {
		t.Fatal(err)
	}
	again, err := charting.RenderCorrelationHeatmap("Adjusted price correlations", assets, coefficients)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, again) {
		t.Error("相同输入重复渲染的 PNG 字节不一致")
	}

	png, size, err := decodePNG(t, data)
	if err != nil {
		t.Fatal(err)
	}
	if size.X < 200 || size.Y < 200 {
		t.Errorf("热图尺寸过小：%v", size)
	}
	if got := color.RGBAModel.Convert(png.At(0, 0)).(color.RGBA); got != charting.ChartBackground {
		t.Errorf("热图左上角背景色 = %v，期望 %v", got, charting.ChartBackground)
	}

	const margin = 12
	const cell = 64
	const headerHeight = 34
	for row, rowCoefficients := range coefficients {
		for column, coefficient := range rowCoefficients {
			x := margin + column*cell + 8
			y := headerHeight + margin + row*cell + 8
			got := color.RGBAModel.Convert(png.At(x, y)).(color.RGBA)
			want := charting.CorrelationColor(coefficient)
			if got != want {
				t.Errorf("单元格 [%d][%d] 颜色 = %v，期望 %v", row, column, got, want)
			}
		}
	}

	for _, test := range []struct {
		name         string
		assets       []string
		coefficients [][]float64
	}{
		{"空资产", nil, nil},
		{"行数不匹配", []string{"A", "B"}, [][]float64{{1, 0}}},
		{"非方阵", []string{"A", "B"}, [][]float64{{1, 0}, {0}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			data, err := charting.RenderCorrelationHeatmap("invalid", test.assets, test.coefficients)
			if err == nil {
				t.Error("无效相关矩阵应返回错误")
			}
			if len(data) != 0 {
				t.Errorf("错误路径不应返回 PNG 数据，实际 %d 字节", len(data))
			}
		})
	}
}

func TestRenderDendrogramPNG(t *testing.T) {
	leaves := []string{"BTC", "ETH", "AAPL", "SPX"}
	leafX := []float64{0, 1, 2, 3}
	merges := [][2]int{{0, 1}, {2, 3}, {4, 5}}
	distances := []float64{0.18, 0.36, 0.80}
	branches := charting.DendrogramBranches(4, leafX, merges, distances)
	if len(branches) != 3 {
		t.Fatalf("分支数为 %d，应为 3", len(branches))
	}
	// 合并簇的横坐标取左右子簇中点：第三条合并连接 0.5 与 2.5。
	if branches[2].LeftX != 0.5 || branches[2].RightX != 2.5 || branches[2].Height != 0.80 {
		t.Errorf("顶层分支几何不符：%+v", branches[2])
	}
	if branches[0].LeftX != 0 || branches[0].RightX != 1 || branches[0].LeftY != 0 {
		t.Errorf("首条分支几何不符：%+v", branches[0])
	}

	data, err := charting.RenderDendrogram("Adjusted price correlation hierarchy", leaves, leafX, merges, distances)
	if err != nil {
		t.Fatal(err)
	}
	again, err := charting.RenderDendrogram("Adjusted price correlation hierarchy", leaves, leafX, merges, distances)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, again) {
		t.Error("相同输入重复渲染的树状图 PNG 字节不一致")
	}
	png, size, err := decodePNG(t, data)
	if err != nil {
		t.Fatal(err)
	}
	if size.X < 200 || size.Y < 200 {
		t.Errorf("树状图尺寸过小：%v", size)
	}
	if got := color.RGBAModel.Convert(png.At(0, 0)).(color.RGBA); got != charting.ChartBackground {
		t.Errorf("树状图左上角背景色 = %v，期望 %v", got, charting.ChartBackground)
	}

	for _, test := range []struct {
		name   string
		leaves []string
		leafX  []float64
		merges [][2]int
		dist   []float64
	}{
		{"空叶簇", nil, nil, nil, nil},
		{"叶簇横坐标数量不符", []string{"A", "B"}, []float64{0}, [][2]int{{0, 1}}, []float64{0.5}},
	} {
		t.Run(test.name, func(t *testing.T) {
			data, err := charting.RenderDendrogram("invalid", test.leaves, test.leafX, test.merges, test.dist)
			if err == nil {
				t.Error("无效叶簇输入应返回错误")
			}
			if len(data) != 0 {
				t.Errorf("错误路径不应返回 PNG 数据，实际 %d 字节", len(data))
			}
		})
	}
}

func TestCanvasPrimitives(t *testing.T) {
	canvas, err := charting.NewCanvas(40, 20, charting.ChartBackground)
	if err != nil {
		t.Fatal(err)
	}
	if canvas.Width() != 40 || canvas.Height() != 20 {
		t.Errorf("画布尺寸 = %dx%d，期望 40x20", canvas.Width(), canvas.Height())
	}
	if got := canvas.At(0, 0); got != charting.ChartBackground {
		t.Errorf("画布初始背景色 = %v，期望 %v", got, charting.ChartBackground)
	}

	canvas.DrawLine(0, 0, 39, 19, charting.ChartLine, 1)
	if got := canvas.At(0, 0); got != charting.ChartLine {
		t.Errorf("线段起点颜色不符：%v", got)
	}
	if got := canvas.At(39, 19); got != charting.ChartLine {
		t.Errorf("线段终点颜色不符：%v", got)
	}

	canvas.DrawText(2, 6, "Go 1", charting.ChartLine)
	if got := canvas.At(3, 6); got != charting.ChartLine {
		t.Errorf("文本像素未被绘制：%v", got)
	}
	if charting.TextWidth("AB") != 11 {
		t.Errorf("文本宽度计算不符：%d", charting.TextWidth("AB"))
	}
	if charting.TextWidth("") != 0 || charting.TextWidth("中") != 5 {
		t.Errorf("空文本或单字符文本宽度不符：%d / %d", charting.TextWidth(""), charting.TextWidth("中"))
	}

	first, err := canvas.PNG()
	if err != nil {
		t.Fatal(err)
	}
	second, err := canvas.PNG()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Error("画布重复编码的 PNG 字节不一致")
	}
	if err := charting.ValidateChartImageSize(100000, 100000); err == nil {
		t.Error("超大尺寸应当被拒绝")
	}
}

func TestSaveChartPNG(t *testing.T) {
	canvas, err := charting.NewCanvas(40, 20, charting.ChartBackground)
	if err != nil {
		t.Fatal(err)
	}
	data, err := canvas.PNG()
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "nested", "charts")
	path, err := charting.SaveChartPNG(data, output, "varied", nil, "My Chart", 40, 20, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(path) {
		t.Errorf("返回路径应为绝对路径：%s", path)
	}
	if !bytes.HasSuffix([]byte(path), []byte("My_Chart.png")) {
		t.Errorf("标题命名的图表路径不符：%s", path)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(saved, data) {
		t.Error("保存的 PNG 字节与输入不一致")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}

	customPath, err := charting.SaveChartPNG(data, output, "varied", nil, "Q1: P&L", 40, 20, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(customPath) != "Q1-_P&L.png" {
		t.Errorf("标题清洗后的文件名不符：%s", customPath)
	}

	if _, err := charting.SaveChartPNG(data, output, "varied", nil, "", 0, 20, time.Unix(0, 0)); err == nil {
		t.Error("无效尺寸应当被拒绝")
	}
}
