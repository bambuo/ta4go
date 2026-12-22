package charting

import (
	"fmt"
	"image"
)

// DendrogramBranch 是层次聚类合并形成的一条折线：
// 从左子簇当前高度上升到合并距离，横跨到右子簇再下降。
type DendrogramBranch struct {
	MergeIndex     int
	LeftX, LeftY   float64
	RightX, RightY float64
	Height         float64
}

// DendrogramBranches 按完全链接层次的合并顺序计算分支几何，
// 簇横坐标取左右子簇中点并逐层递推。
func DendrogramBranches(assetCount int, leafX []float64, merges [][2]int, distances []float64) []DendrogramBranch {
	clusterX := make([]float64, assetCount*2-1)
	copy(clusterX, leafX)
	clusterHeight := make([]float64, assetCount*2-1)
	branches := make([]DendrogramBranch, 0, len(merges))
	for index, merge := range merges {
		left, right := merge[0], merge[1]
		height := distances[index]
		branches = append(branches, DendrogramBranch{MergeIndex: index,
			LeftX: clusterX[left], LeftY: clusterHeight[left],
			RightX: clusterX[right], RightY: clusterHeight[right], Height: height})
		clusterIndex := assetCount + index
		clusterX[clusterIndex] = (clusterX[left] + clusterX[right]) / 2.0
		clusterHeight[clusterIndex] = height
	}
	return branches
}

// RenderCorrelationHeatmap 渲染带标注的相关性热图 PNG。
// 系数矩阵按行列对应 assets 顺序；值为 -1..1，超出范围按端点取色。
func RenderCorrelationHeatmap(title string, assets []string, coefficients [][]float64) ([]byte, error) {
	count := len(assets)
	if count == 0 || len(coefficients) != count {
		return nil, fmt.Errorf("热图需要非空的相关矩阵")
	}
	for _, row := range coefficients {
		if len(row) != count {
			return nil, fmt.Errorf("热图的相关矩阵必须为方阵")
		}
	}
	const margin = 12
	const cell = 64
	const legendWidth = 44
	const headerHeight = 34
	width := margin*2 + count*cell + legendWidth
	height := headerHeight + margin*2 + count*cell
	canvas, err := NewCanvas(width, height, ChartBackground)
	if err != nil {
		return nil, err
	}
	canvas.DrawText(margin, margin, title, ChartLine)
	grid := image.Rect(margin, headerHeight+margin, margin+count*cell, headerHeight+margin+count*cell)
	for row := range count {
		for column := range count {
			coefficient := coefficients[row][column]
			cellRect := image.Rect(grid.Min.X+column*cell, grid.Min.Y+row*cell,
				grid.Min.X+(column+1)*cell-1, grid.Min.Y+(row+1)*cell-1)
			canvas.FillRect(cellRect, CorrelationColor(coefficient))
			label := FormatCorrelationLabel(coefficient)
			labelColor := AnnotationColor(coefficient)
			canvas.DrawText(cellRect.Min.X+(cell-1-TextWidth(label))/2,
				cellRect.Min.Y+(cell-1-TextHeight)/2, label, labelColor)
		}
	}
	// 行标签（左侧）与列标签（顶部）。
	for index, asset := range assets {
		rowCenter := grid.Min.Y + index*cell + (cell-TextHeight)/2
		canvas.DrawText(max(1, grid.Min.X-TextWidth(asset)-4), rowCenter, asset, ChartLine)
		columnCenter := grid.Min.X + index*cell + (cell-TextWidth(asset))/2
		canvas.DrawText(columnCenter, grid.Min.Y-TextHeight-4, asset, ChartLine)
	}
	// 右侧色带图例：-1..1，每 0.25 一个刻度。
	legendLeft := grid.Max.X + 16
	legendTop := grid.Min.Y
	legendBottom := grid.Max.Y
	for y := legendTop; y < legendBottom; y++ {
		value := 1.0 - 2.0*float64(y-legendTop)/float64(legendBottom-legendTop)
		canvas.FillRect(image.Rect(legendLeft, y, legendLeft+14, y+1), CorrelationColor(value))
	}
	canvas.DrawRectStroke(image.Rect(legendLeft, legendTop, legendLeft+14, legendBottom), ChartLine, 1)
	scale := NewLinearScale(-1, 1, float64(legendBottom), float64(legendTop))
	for step := -100; step <= 100; step += 25 {
		value := float64(step) / 100.0
		y := int(scale.Map(value))
		canvas.DrawLine(legendLeft+14, y, legendLeft+19, y, ChartLine, 1)
		canvas.DrawText(legendLeft+22, y-TextHeight/2, FormatCorrelationLabel(value), ChartLine)
	}
	return canvas.PNG()
}

// RenderDendrogram 渲染完全链接树状图 PNG。
// leafX 为叶簇的横坐标（通常为出现顺序），merges/distances 来自层次结构。
func RenderDendrogram(title string, leaves []string, leafX []float64, merges [][2]int,
	distances []float64) ([]byte, error) {
	if len(leaves) == 0 || len(leafX) != len(leaves) {
		return nil, fmt.Errorf("树状图需要非空的叶簇列表")
	}
	branches := DendrogramBranches(len(leaves), leafX, merges, distances)
	const margin = 12
	const column = 72
	const headerHeight = 34
	const footerHeight = 30
	width := margin*2 + len(leaves)*column
	height := headerHeight + margin*2 + footerHeight + 320
	canvas, err := NewCanvas(width, height, ChartBackground)
	if err != nil {
		return nil, err
	}
	canvas.DrawText(margin, margin, title, ChartLine)
	maxHeight := 0.0
	for _, branch := range branches {
		if branch.Height > maxHeight {
			maxHeight = branch.Height
		}
	}
	if maxHeight <= 0 {
		maxHeight = 1
	}
	plotTop := headerHeight + margin
	plotBottom := height - footerHeight - margin
	xScale := NewLinearScale(0, float64(len(leaves)-1), float64(margin+column/2), float64(width-margin-column/2))
	yScale := NewLinearScale(0, maxHeight, float64(plotBottom), float64(plotTop))
	for _, branch := range branches {
		x0 := int(xScale.Map(branch.LeftX))
		y0 := int(yScale.Map(branch.LeftY))
		x1 := int(xScale.Map(branch.RightX))
		y1 := int(yScale.Map(branch.RightY))
		top := int(yScale.Map(branch.Height))
		canvas.DrawLine(x0, y0, x0, top, ChartLine, 2)
		canvas.DrawLine(x0, top, x1, top, ChartLine, 2)
		canvas.DrawLine(x1, top, x1, y1, ChartLine, 2)
	}
	for index, leaf := range leaves {
		x := int(xScale.Map(leafX[index]))
		canvas.DrawLine(x, plotBottom, x, plotBottom+6, ChartLine, 1)
		canvas.DrawText(x-TextWidth(leaf)/2, plotBottom+10, leaf, ChartLine)
	}
	// 距离轴刻度。
	for step := range 5 {
		value := maxHeight * float64(step) / 4.0
		y := int(yScale.Map(value))
		canvas.DrawLine(margin+column/2-14, y, margin+column/2-8, y, ChartLine, 1)
		canvas.DrawText(2, y-TextHeight/2, FormatCorrelationLabel(value), ChartLine)
	}
	return canvas.PNG()
}
