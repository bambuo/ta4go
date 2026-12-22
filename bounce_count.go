package ta

import "github.com/biuware/ta4go/num"

// BounceCountIndicator 统计滚动窗口内的局部转折价格，并按价格桶寻找最频繁的支撑或阻力。
type BounceCountIndicator struct {
	series             *Series
	priceIndicator     Indicator
	lookback, unstable int
	bucketSize         num.Num
	preferLower        bool
	values             []num.Num
	bounceIndexes      []int
}

func newBounceCount(price Indicator, lookback int, bucketSize num.Num, preferLower bool) *BounceCountIndicator {
	if price.series == nil || !finiteNumber(bucketSize) || bucketSize.Less(bucketSize.FromFloat(0)) {
		panic("反弹计数的行情或桶宽无效")
	}
	x := &BounceCountIndicator{series: price.series, priceIndicator: price, lookback: lookback, unstable: price.unstable + max(0, lookback-1), bucketSize: bucketSize, preferLower: preferLower}
	x.values = make([]num.Num, price.series.Len())
	x.bounceIndexes = make([]int, price.series.Len())
	for i := range x.values {
		x.values[i], x.bounceIndexes[i] = x.calculate(i)
	}
	return x
}

func (s *Series) BounceCountSupport(bucketSize num.Num) *BounceCountIndicator {
	return newBounceCount(s.Close(), 0, bucketSize, true)
}

func (s *Series) BounceCountResistance(bucketSize num.Num) *BounceCountIndicator {
	return newBounceCount(s.Close(), 0, bucketSize, false)
}

func (x Indicator) BounceCountSupport(bucketSize num.Num) *BounceCountIndicator {
	return newBounceCount(x, 0, bucketSize, true)
}

func (x Indicator) BounceCountResistance(bucketSize num.Num) *BounceCountIndicator {
	return newBounceCount(x, 0, bucketSize, false)
}

// BounceCountWindow 允许指定滚动窗口。preferLower 为真时选择支撑，否则选择阻力。
func (x Indicator) BounceCountWindow(lookback int, bucketSize num.Num, preferLower bool) *BounceCountIndicator {
	return newBounceCount(x, lookback, bucketSize, preferLower)
}

func (x *BounceCountIndicator) Value(index int) num.Num   { return x.values[index] }
func (x *BounceCountIndicator) UnstableBars() int         { return x.unstable }
func (x *BounceCountIndicator) BounceIndex(index int) int { return x.bounceIndexes[index] }
func (x *BounceCountIndicator) Indicator() Indicator {
	result := Indicator{series: x.priceIndicator.series, values: x.values, unstable: x.unstable}
	typeName := "BounceCountResistanceIndicator"
	if x.preferLower {
		typeName = "BounceCountSupportIndicator"
	}
	return indicatorWithOrderedDescriptor(result, typeName, []ComponentParameter{
		{"lookbackCount", x.lookback}, {"bucketSize", descriptorNumberText(x.bucketSize)},
	}, x.priceIndicator.serializationChild())
}

type bounceBucket struct {
	anchor, representative num.Num
	count, lastIndex       int
}

func (x *BounceCountIndicator) calculate(index int) (num.Num, int) {
	if index < x.unstable || index < 0 || index >= x.series.Len() {
		return num.NaN(), -1
	}
	start := 0
	if x.lookback > 0 {
		start = max(0, index-x.lookback+1)
	}
	seeded := -1
	for i := start - 1; i >= 0; i-- {
		if finiteNumber(x.priceIndicator.Value(i)) {
			seeded = i
			break
		}
	}
	prevValue, zero := num.NaN(), x.bucketSize.FromFloat(0)
	prevIndex, hasDirection, previousDirection := seeded, false, 0
	if seeded >= 0 {
		prevValue = x.priceIndicator.Value(seeded)
	}
	var buckets []bounceBucket
	register := func(value num.Num, at int) {
		for i := range buckets {
			bucket := &buckets[i]
			if atMost(value.Sub(bucket.anchor).Abs(), x.bucketSize) {
				count := x.bucketSize.FromFloat(float64(bucket.count))
				bucket.representative = bucket.representative.Mul(count).Add(value).Div(x.bucketSize.FromFloat(float64(bucket.count + 1)))
				bucket.count++
				bucket.lastIndex = at
				return
			}
		}
		buckets = append(buckets, bounceBucket{anchor: value, representative: value, count: 1, lastIndex: at})
	}
	for i := start; i <= index; i++ {
		value := x.priceIndicator.Value(i)
		if !finiteNumber(value) {
			continue
		}
		if !finiteNumber(prevValue) {
			prevValue, prevIndex = value, i
			continue
		}
		delta := value.Sub(prevValue)
		if delta.IsZero() {
			prevValue, prevIndex = value, i
			continue
		}
		direction := -1
		if zero.Less(delta) {
			direction = 1
		}
		if !hasDirection {
			hasDirection, previousDirection = true, direction
			prevValue, prevIndex = value, i
			continue
		}
		if direction != previousDirection && prevIndex >= start {
			record := previousDirection > 0 && direction < 0
			if x.preferLower {
				record = previousDirection < 0 && direction > 0
			}
			if record {
				register(prevValue, prevIndex)
			}
		}
		previousDirection = direction
		prevValue, prevIndex = value, i
	}
	best := -1
	for i := range buckets {
		bucket := &buckets[i]
		if best < 0 || buckets[best].count < bucket.count {
			best = i
			continue
		}
		if bucket.count != buckets[best].count {
			continue
		}
		if x.preferLower && bucket.representative.Less(buckets[best].representative) ||
			!x.preferLower && buckets[best].representative.Less(bucket.representative) {
			best = i
			continue
		}
		if bucket.representative.Equal(buckets[best].representative) && bucket.lastIndex > buckets[best].lastIndex {
			best = i
		}
	}
	if best < 0 {
		return num.NaN(), -1
	}
	return buckets[best].representative, buckets[best].lastIndex
}
