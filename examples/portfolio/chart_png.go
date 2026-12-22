package portfolio

import (
	"fmt"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/charting"
)

// PortfolioAnalysisReport 输出的图表文件名。
const (
	PriceHeatmapPNG     = "price-correlation-heatmap.png"
	PriceDendrogramPNG  = "price-correlation-dendrogram.png"
	ReturnHeatmapPNG    = "return-correlation-heatmap.png"
	ReturnDendrogramPNG = "return-correlation-dendrogram.png"
)

// RenderCorrelationChartPNGs 生成价格与简单收益的相关性热图和树状图，
// 即示例报告写出的四张图表。
func RenderCorrelationChartPNGs(priceMatrix, returnMatrix *ta.PortfolioCorrelationMatrix) (map[string][]byte, error) {
	charts := map[string][]byte{}
	heatmap, err := renderHeatmapPNG("Adjusted price correlations", priceMatrix)
	if err != nil {
		return nil, err
	}
	charts[PriceHeatmapPNG] = heatmap
	returnHeatmap, err := renderHeatmapPNG("Simple-return correlations", returnMatrix)
	if err != nil {
		return nil, err
	}
	charts[ReturnHeatmapPNG] = returnHeatmap
	priceHierarchy, err := priceMatrix.CompleteLinkage()
	if err != nil {
		return nil, err
	}
	priceDendrogram, err := renderDendrogramPNG("Adjusted price correlation hierarchy", priceHierarchy)
	if err != nil {
		return nil, err
	}
	charts[PriceDendrogramPNG] = priceDendrogram
	returnHierarchy, err := returnMatrix.CompleteLinkage()
	if err != nil {
		return nil, err
	}
	returnDendrogram, err := renderDendrogramPNG("Simple-return correlation hierarchy", returnHierarchy)
	if err != nil {
		return nil, err
	}
	charts[ReturnDendrogramPNG] = returnDendrogram
	return charts, nil
}

func renderHeatmapPNG(title string, matrix *ta.PortfolioCorrelationMatrix) ([]byte, error) {
	assets := matrix.Assets
	coefficients := make([][]float64, len(assets))
	for row, rowAsset := range assets {
		coefficients[row] = make([]float64, len(assets))
		for column, columnAsset := range assets {
			value, err := matrix.GetCoefficient(rowAsset, columnAsset)
			if err != nil {
				return nil, err
			}
			coefficient := value.Float64()
			if coefficient != coefficient || coefficient > 1e308 || coefficient < -1e308 {
				return nil, fmt.Errorf("热图要求有限的相关系数")
			}
			coefficients[row][column] = coefficient
		}
	}
	return charting.RenderCorrelationHeatmap(title, assets, coefficients)
}

func renderDendrogramPNG(title string, hierarchy *ta.PortfolioCorrelationHierarchy) ([]byte, error) {
	leafPosition := map[string]int{}
	for position, leaf := range hierarchy.LeafOrder {
		leafPosition[leaf] = position
	}
	leafX := make([]float64, len(hierarchy.Assets))
	for index, asset := range hierarchy.Assets {
		leafX[index] = float64(leafPosition[asset])
	}
	merges := make([][2]int, len(hierarchy.Merges))
	distances := make([]float64, len(hierarchy.Merges))
	for index, merge := range hierarchy.Merges {
		merges[index] = [2]int{merge.LeftClusterIndex, merge.RightClusterIndex}
		distances[index] = merge.Distance.Float64()
	}
	return charting.RenderDendrogram(title, hierarchy.LeafOrder, leafX, merges, distances)
}
