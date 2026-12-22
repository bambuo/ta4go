package ta

import "github.com/biuware/ta4go/num"

// PriceClusterIndicator 是滚动价格集群的支撑或阻力指标。
type PriceClusterIndicator struct {
	series                      *Series
	price, weight, weightSource Indicator
	lookback, unstable          int
	tolerance, bandwidth        num.Num
	preferLower                 bool
	values                      []num.Num
	clusterIndexes              []int
}

func validateCluster(price Indicator, weight Indicator, tolerance num.Num) {
	if price.series == nil || weight.series != price.series {
		panic("价格集群的行情或权重来源不一致")
	}
	if !finiteNumber(tolerance) || tolerance.Less(tolerance.FromFloat(0)) {
		panic("价格集群容差必须是非负有限数")
	}
}

func newPriceCluster(price, weight, weightSource Indicator, lookback int, tolerance num.Num, preferLower bool) *PriceClusterIndicator {
	validateCluster(price, weight, tolerance)
	x := &PriceClusterIndicator{
		series: price.series, price: price, weight: weight, weightSource: weightSource, lookback: lookback,
		unstable: max(price.unstable, weight.unstable) + max(0, lookback-1), tolerance: tolerance, preferLower: preferLower,
		bandwidth: tolerance,
		values:    make([]num.Num, price.series.Len()), clusterIndexes: make([]int, price.series.Len()),
	}
	for i := range x.values {
		x.values[i], x.clusterIndexes[i] = x.calculate(i)
	}
	return x
}

// PriceClusterSupport 使用收盘价、成交量以及带宽等于容差的成交量密度权重计算支撑。
func (s *Series) PriceClusterSupport(lookback int, tolerance num.Num) *PriceClusterIndicator {
	volume := s.Volume()
	weight := NewVolumeProfileKDE(s.Close(), volume, lookback, tolerance)
	return newPriceCluster(s.Close(), weight.Indicator(), volume, lookback, tolerance, true)
}

// PriceClusterResistance 使用收盘价、成交量以及带宽等于容差的成交量密度权重计算阻力。
func (s *Series) PriceClusterResistance(lookback int, tolerance num.Num) *PriceClusterIndicator {
	volume := s.Volume()
	weight := NewVolumeProfileKDE(s.Close(), volume, lookback, tolerance)
	return newPriceCluster(s.Close(), weight.Indicator(), volume, lookback, tolerance, false)
}

// PriceClusterWithWeights 使用给定正权重直接计算价格集群。
func (x Indicator) PriceClusterWithWeights(weight Indicator, lookback int, tolerance num.Num, preferLower bool) *PriceClusterIndicator {
	return newPriceCluster(x, weight, weight, lookback, tolerance, preferLower)
}

// PriceClusterKDE 使用指定带宽的成交量密度作为权重计算价格集群。
func PriceClusterKDE(price, volume Indicator, lookback int, tolerance, bandwidth num.Num, preferLower bool) *PriceClusterIndicator {
	weight := NewVolumeProfileKDE(price, volume, lookback, bandwidth)
	result := newPriceCluster(price, weight.Indicator(), volume, lookback, tolerance, preferLower)
	result.bandwidth = bandwidth
	return result
}

func (x *PriceClusterIndicator) Value(index int) num.Num    { return x.values[index] }
func (x *PriceClusterIndicator) UnstableBars() int          { return x.unstable }
func (x *PriceClusterIndicator) ClusterIndex(index int) int { return x.clusterIndexes[index] }
func (x *PriceClusterIndicator) Indicator() Indicator {
	result := Indicator{series: x.series, values: x.values, unstable: x.unstable}
	typeName := "PriceClusterResistanceIndicator"
	if x.preferLower {
		typeName = "PriceClusterSupportIndicator"
	}
	return indicatorWithOrderedDescriptor(result, typeName, []ComponentParameter{
		{"bandwidth", descriptorNumberText(x.bandwidth)}, {"lookbackCount", x.lookback}, {"tolerance", descriptorNumberText(x.tolerance)},
	}, x.price.serializationChild(), x.weightSource.serializationChild())
}

type priceCluster struct {
	weightedSum, totalWeight, representative num.Num
	count, lastIndex                         int
}

func (x *PriceClusterIndicator) calculate(index int) (num.Num, int) {
	if index < x.unstable || index < 0 || index >= x.series.Len() {
		return num.NaN(), -1
	}
	start := 0
	if x.lookback > 0 {
		start = max(0, index-x.lookback+1)
	}
	clusters := make([]priceCluster, 0)
	zero := x.tolerance.FromFloat(0)
	for i := start; i <= index; i++ {
		value := x.price.Value(i)
		if !finiteNumber(value) {
			continue
		}
		weight := x.weight.Value(i)
		if !finiteNumber(weight) || !zero.Less(weight) {
			continue
		}
		assigned := false
		for j := range clusters {
			cluster := &clusters[j]
			delta := value.Sub(cluster.representative).Abs()
			if atMost(delta, x.tolerance) {
				cluster.weightedSum = cluster.weightedSum.Add(value.Mul(weight))
				cluster.totalWeight = cluster.totalWeight.Add(weight)
				cluster.count++
				cluster.representative = cluster.weightedSum.Div(cluster.totalWeight)
				cluster.lastIndex = i
				assigned = true
				break
			}
		}
		if !assigned {
			clusters = append(clusters, priceCluster{weightedSum: value.Mul(weight), totalWeight: weight, representative: value, count: 1, lastIndex: i})
		}
	}
	best := -1
	for i := range clusters {
		cluster := &clusters[i]
		if best < 0 || clusters[best].totalWeight.Less(cluster.totalWeight) {
			best = i
			continue
		}
		if !cluster.totalWeight.Equal(clusters[best].totalWeight) {
			continue
		}
		if cluster.count > clusters[best].count {
			best = i
			continue
		}
		if cluster.count != clusters[best].count {
			continue
		}
		if x.preferLower && cluster.representative.Less(clusters[best].representative) ||
			!x.preferLower && clusters[best].representative.Less(cluster.representative) {
			best = i
			continue
		}
		if cluster.representative.Equal(clusters[best].representative) && cluster.lastIndex > clusters[best].lastIndex {
			best = i
		}
	}
	if best < 0 {
		return num.NaN(), -1
	}
	return clusters[best].representative, clusters[best].lastIndex
}
