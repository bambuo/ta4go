package ta

import (
	"errors"
	"fmt"
	"slices"

	"github.com/biuware/ta4go/num"
)

// PortfolioCorrelations 对已对齐多资产序列计算价格、简单收益与对数收益相关矩阵。
type PortfolioCorrelations struct{ series *PortfolioSeries }

func NewPortfolioCorrelations(series *PortfolioSeries) (*PortfolioCorrelations, error) {
	if series == nil {
		return nil, errors.New("相关性分析需要投资组合序列")
	}
	if len(series.assets) < 2 {
		return nil, errors.New("相关性分析至少需要两个资产")
	}
	return &PortfolioCorrelations{series: series}, nil
}

func (p *PortfolioCorrelations) PortfolioSeries() *PortfolioSeries { return p.series }

func (p *PortfolioCorrelations) GetPriceMatrix() (*PortfolioCorrelationMatrix, error) {
	return p.GetPriceMatrixAt(p.series.EndIndex(), p.series.BarCount(), Population)
}

func (p *PortfolioCorrelations) GetSimpleReturnMatrix() (*PortfolioCorrelationMatrix, error) {
	// 完整窗口的收益率观测数等于最后对齐索引，首根收益率作为预热排除。
	return p.GetSimpleReturnMatrixAt(p.series.EndIndex(), p.series.EndIndex(), Population)
}

func (p *PortfolioCorrelations) GetLogReturnMatrix() (*PortfolioCorrelationMatrix, error) {
	return p.GetLogReturnMatrixAt(p.series.EndIndex(), p.series.EndIndex(), Population)
}

func (p *PortfolioCorrelations) alignedCloseSeries(asset string) *Series {
	zero := p.series.prototype.FromFloat(0)
	bars := make([]Bar, p.series.BarCount())
	position := p.series.assetPositions[asset]
	for index := range bars {
		source := p.series.ownedSeries[position].bars[p.series.sourceIndexes[position][index]]
		closePrice := p.series.closePrices[position][index]
		bars[index] = Bar{
			Period: source.Period, End: p.series.endTimes[index], Open: closePrice, High: closePrice, Low: closePrice,
			Close: closePrice, Volume: zero, Amount: zero,
		}
	}
	return &Series{bars: bars}
}

func (p *PortfolioCorrelations) indicators(transformation string) map[string]Indicator {
	indicators := make(map[string]Indicator, len(p.series.assets))
	for _, asset := range p.series.assets {
		series := p.alignedCloseSeries(asset)
		closePrice := series.Close()
		switch transformation {
		case "price":
			indicators[asset] = closePrice
		case "simple":
			indicators[asset] = portfolioSimpleReturnIndicator(closePrice)
		case "log":
			indicators[asset] = closePrice.LogReturn(1)
		}
	}
	return indicators
}

func portfolioSimpleReturnIndicator(closePrice Indicator) Indicator {
	values := make([]num.Num, closePrice.Series().Len())
	unstable := closePrice.UnstableBars() + 1
	for index := range values {
		if index < unstable {
			values[index] = num.NaN()
			continue
		}
		current, previous := closePrice.Value(index), closePrice.Value(index-1)
		if !finiteNumber(current) || !finiteNumber(previous) || previous.IsZero() {
			values[index] = num.NaN()
			continue
		}
		result := current.Div(previous).Sub(current.FromFloat(1))
		if finiteNumber(result) {
			values[index] = result
		} else {
			values[index] = num.NaN()
		}
	}
	return Indicator{series: closePrice.Series(), values: values, unstable: unstable}
}

func (p *PortfolioCorrelations) matrix(index, barCount int, sampleType SampleType, transformation string, sourceUnstable int) (*PortfolioCorrelationMatrix, error) {
	if index < 0 || index > p.series.EndIndex() {
		return nil, fmt.Errorf("索引必须位于 [0, %d]", p.series.EndIndex())
	}
	if barCount < 2 {
		return nil, errors.New("barCount 必须至少为 2")
	}
	if sampleType != Population && sampleType != Sample {
		return nil, errors.New("样本类型无效")
	}
	indicators := p.indicators(transformation)
	assets := p.series.assets
	one := p.series.prototype.FromFloat(1)
	coefficients := make(map[string]map[string]num.Num, len(assets))
	for rowIndex, rowAsset := range assets {
		row := make(map[string]num.Num, len(assets))
		for columnIndex, columnAsset := range assets {
			var coefficient num.Num
			switch {
			case rowIndex == columnIndex:
				coefficient = one
			case columnIndex < rowIndex:
				coefficient = coefficients[columnAsset][rowAsset]
			default:
				coefficient = indicators[rowAsset].CorrelationCoefficient(indicators[columnAsset], barCount, sampleType).Value(index)
			}
			row[columnAsset] = coefficient
		}
		coefficients[rowAsset] = row
	}
	return newPortfolioCorrelationMatrix(assets, index, barCount, sourceUnstable+barCount-1, sampleType, coefficients)
}

func (p *PortfolioCorrelations) GetPriceMatrixAt(index, barCount int, sampleType SampleType) (*PortfolioCorrelationMatrix, error) {
	return p.matrix(index, barCount, sampleType, "price", 0)
}
func (p *PortfolioCorrelations) GetSimpleReturnMatrixAt(index, barCount int, sampleType SampleType) (*PortfolioCorrelationMatrix, error) {
	return p.matrix(index, barCount, sampleType, "simple", 1)
}
func (p *PortfolioCorrelations) GetLogReturnMatrixAt(index, barCount int, sampleType SampleType) (*PortfolioCorrelationMatrix, error) {
	return p.matrix(index, barCount, sampleType, "log", 1)
}

// PortfolioCorrelationPair 是矩阵中唯一的非对角线资产配对。
type PortfolioCorrelationPair struct {
	FirstAsset, SecondAsset string
	Coefficient             num.Num
}

func (p PortfolioCorrelationPair) AbsoluteCoefficient() num.Num { return p.Coefficient.Abs() }

// PortfolioCorrelationMatrix 是不可变的对称相关矩阵。
type PortfolioCorrelationMatrix struct {
	Assets              []string
	Index               int
	BarCount            int
	CountOfUnstableBars int
	SampleType          SampleType
	values              map[string]map[string]num.Num
	pairs               []PortfolioCorrelationPair
}

func newPortfolioCorrelationMatrix(assets []string, index, barCount, unstable int, sampleType SampleType, values map[string]map[string]num.Num) (*PortfolioCorrelationMatrix, error) {
	assetsCopy := slices.Clone(assets)
	immutable := make(map[string]map[string]num.Num, len(assetsCopy))
	for _, rowAsset := range assetsCopy {
		sourceRow, ok := values[rowAsset]
		if !ok {
			return nil, errors.New("相关性矩阵行不能为空")
		}
		row := make(map[string]num.Num, len(assetsCopy))
		for _, columnAsset := range assetsCopy {
			value, ok := sourceRow[columnAsset]
			if !ok {
				return nil, errors.New("相关系数不能为空")
			}
			row[columnAsset] = value
		}
		immutable[rowAsset] = row
	}
	pairs := make([]PortfolioCorrelationPair, 0, len(assetsCopy)*(len(assetsCopy)-1)/2)
	for i, first := range assetsCopy {
		for j := i + 1; j < len(assetsCopy); j++ {
			second := assetsCopy[j]
			pairs = append(pairs, PortfolioCorrelationPair{FirstAsset: first, SecondAsset: second, Coefficient: immutable[first][second]})
		}
	}
	return &PortfolioCorrelationMatrix{Assets: assetsCopy, Index: index, BarCount: barCount, CountOfUnstableBars: unstable, SampleType: sampleType, values: immutable, pairs: pairs}, nil
}

func (m *PortfolioCorrelationMatrix) IsStable() bool { return m.Index >= m.CountOfUnstableBars }

func (m *PortfolioCorrelationMatrix) Values() map[string]map[string]num.Num {
	result := make(map[string]map[string]num.Num, len(m.Assets))
	for _, rowAsset := range m.Assets {
		row := make(map[string]num.Num, len(m.Assets))
		for _, columnAsset := range m.Assets {
			row[columnAsset] = m.values[rowAsset][columnAsset]
		}
		result[rowAsset] = row
	}
	return result
}

func (m *PortfolioCorrelationMatrix) GetCoefficient(firstAsset, secondAsset string) (num.Num, error) {
	row, ok := m.values[firstAsset]
	if !ok {
		return num.NaN(), fmt.Errorf("资产不在相关矩阵中：%s", firstAsset)
	}
	value, ok := row[secondAsset]
	if !ok {
		return num.NaN(), fmt.Errorf("资产不在相关矩阵中：%s", secondAsset)
	}
	return value, nil
}

func (m *PortfolioCorrelationMatrix) Pairs() []PortfolioCorrelationPair { return slices.Clone(m.pairs) }

// PortfolioClusterMerge 是完全链接层次结构中的一次合并。
type PortfolioClusterMerge struct {
	LeftClusterIndex  int
	RightClusterIndex int
	Distance          num.Num
	Size              int
}

// PortfolioCorrelationHierarchy 是确定性的完全链接层次结构。
type PortfolioCorrelationHierarchy struct {
	Assets    []string
	Merges    []PortfolioClusterMerge
	LeafOrder []string
}

func (h *PortfolioCorrelationHierarchy) RootClusterIndex() int {
	return len(h.Assets) + len(h.Merges) - 1
}

type portfolioWorkingCluster struct {
	clusterIndex int
	members      []int
}

type portfolioClusterPair struct {
	leftIndex, rightIndex int
	distance              num.Num
}

func portfolioCompleteDistance(left, right portfolioWorkingCluster, rows [][]num.Num, zero num.Num) num.Num {
	distance := zero
	for _, leftMember := range left.members {
		for _, rightMember := range right.members {
			squared := zero
			for i := range rows[leftMember] {
				diff := rows[leftMember][i].Sub(rows[rightMember][i])
				squared = squared.Add(diff.Mul(diff))
			}
			distance = distance.Max(squared.Sqrt())
		}
	}
	return distance
}

// CompleteLinkage 按欧几里得完全链接构建确定性的层次结构。
func (m *PortfolioCorrelationMatrix) CompleteLinkage() (*PortfolioCorrelationHierarchy, error) {
	assetCount := len(m.Assets)
	rows := make([][]num.Num, assetCount)
	for rowIndex := range assetCount {
		rows[rowIndex] = make([]num.Num, assetCount)
		for columnIndex := range assetCount {
			value, _ := m.GetCoefficient(m.Assets[rowIndex], m.Assets[columnIndex])
			if !finiteNumber(value) {
				return nil, errors.New("完全链接需要有限相关系数")
			}
			rows[rowIndex][columnIndex] = value
		}
	}
	zero := m.values[m.Assets[0]][m.Assets[0]].FromFloat(0)
	clusters := make([]portfolioWorkingCluster, assetCount)
	for i := range clusters {
		clusters[i] = portfolioWorkingCluster{clusterIndex: i, members: []int{i}}
	}
	merges := make([]PortfolioClusterMerge, 0, assetCount-1)
	for len(clusters) > 1 {
		var closest *portfolioClusterPair
		for leftIndex := range len(clusters) {
			for rightIndex := leftIndex + 1; rightIndex < len(clusters); rightIndex++ {
				distance := portfolioCompleteDistance(clusters[leftIndex], clusters[rightIndex], rows, zero)
				candidate := portfolioClusterPair{leftIndex, rightIndex, distance}
				if closest == nil {
					copyCandidate := candidate
					closest = &copyCandidate
					continue
				}
				order := compareNumbers(candidate.distance, closest.distance)
				if order < 0 || order == 0 && (candidate.leftIndex < closest.leftIndex || candidate.leftIndex == closest.leftIndex && candidate.rightIndex < closest.rightIndex) {
					copyCandidate := candidate
					closest = &copyCandidate
				}
			}
		}
		left, right := clusters[closest.leftIndex], clusters[closest.rightIndex]
		mergedMembers := append(slices.Clone(left.members), right.members...)
		mergedIndex := assetCount + len(merges)
		merges = append(merges, PortfolioClusterMerge{LeftClusterIndex: left.clusterIndex, RightClusterIndex: right.clusterIndex, Distance: closest.distance, Size: len(mergedMembers)})
		clusters = slices.Delete(clusters, closest.rightIndex, closest.rightIndex+1)
		clusters = slices.Delete(clusters, closest.leftIndex, closest.leftIndex+1)
		clusters = append(clusters, portfolioWorkingCluster{clusterIndex: mergedIndex, members: mergedMembers})
	}
	hierarchy := &PortfolioCorrelationHierarchy{Assets: slices.Clone(m.Assets), Merges: merges}
	var appendLeaves func(int)
	appendLeaves = func(clusterIndex int) {
		if clusterIndex < assetCount {
			hierarchy.LeafOrder = append(hierarchy.LeafOrder, m.Assets[clusterIndex])
			return
		}
		merge := merges[clusterIndex-assetCount]
		appendLeaves(merge.LeftClusterIndex)
		appendLeaves(merge.RightClusterIndex)
	}
	appendLeaves(hierarchy.RootClusterIndex())
	return hierarchy, nil
}
