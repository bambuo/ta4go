package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func correlationFinite(value num.Num) bool {
	number := value.Float64()
	return !value.IsNaN() && !math.IsNaN(number) && !math.IsInf(number, 0)
}

func correlationApprox(got, want float64) bool {
	if math.IsNaN(got) || math.IsNaN(want) {
		return math.IsNaN(got) && math.IsNaN(want)
	}
	if math.IsInf(got, 0) || math.IsInf(want, 0) {
		return got == want
	}
	scale := math.Max(1, math.Max(math.Abs(got), math.Abs(want)))
	return math.Abs(got-want) <= 1e-7*scale
}

func correlationSameNum(left, right num.Num) bool {
	return left.IsNaN() && right.IsNaN() || left.Equal(right)
}

func correlationExpectWarmup(t *testing.T, name string, indicator ta.Indicator, warm int) {
	t.Helper()
	if got := indicator.UnstableBars(); got != warm {
		t.Fatalf("%s 的预热长度为 %d，预期 %d", name, got, warm)
	}
}

func correlationExpectNaNBefore(t *testing.T, name string, indicator ta.Indicator, warm int) {
	t.Helper()
	for i := 0; i < warm; i++ {
		if !indicator.Value(i).IsNaN() {
			t.Fatalf("%s 第 %d 根处于预热期，得到 %s，应为 NaN", name, i, indicator.Value(i))
		}
	}
}

// 相关与协方差指标按结构性质验证：预热长度、对称性、自身相关为一、
// 相关系数有界、样本/总体系数一致以及零滞后与皮尔森相关一致。
func TestCorrelationIndicatorsBehavior(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	c, v, h, o := s.Close(), s.Volume(), s.High(), s.Open()

	cov := c.Covariance(v, 7)
	correlationExpectWarmup(t, "Covariance(v,7)", cov, 6)
	swappedCov := v.Covariance(c, 7)
	selfCov := c.Covariance(c, 7)
	variance := c.Variance(7, ta.Population)
	for i := 6; i < s.Len(); i++ {
		value := cov.Value(i)
		if !correlationFinite(value) {
			t.Fatalf("协方差第 %d 根应为有限值，得到 %s", i, value)
		}
		if !correlationApprox(value.Float64(), swappedCov.Value(i).Float64()) {
			t.Fatalf("协方差第 %d 根应满足对称性：%s/%s", i, value, swappedCov.Value(i))
		}
		if selfCov.Value(i).Float64() < -1e-9 {
			t.Fatalf("自协方差第 %d 根不应为负：%s", i, selfCov.Value(i))
		}
		if !correlationApprox(selfCov.Value(i).Float64(), variance.Value(i).Float64()) {
			t.Fatalf("自协方差第 %d 根应为总体方差 %s，得到 %s", i, variance.Value(i), selfCov.Value(i))
		}
	}
	shortCov := c.Covariance(h, 4)
	correlationExpectWarmup(t, "Covariance(h,4)", shortCov, 3)
	for i := 3; i < s.Len(); i++ {
		if !correlationFinite(shortCov.Value(i)) {
			t.Fatalf("短窗协方差第 %d 根应为有限值，得到 %s", i, shortCov.Value(i))
		}
	}

	for _, tc := range []struct {
		name string
		kind ta.SampleType
		warm int
	}{
		{"CorrelationCoefficientPopulation", ta.Population, 6},
		{"CorrelationCoefficientSample", ta.Sample, 6},
	} {
		coefficient := c.CorrelationCoefficient(v, 7, tc.kind)
		correlationExpectWarmup(t, tc.name, coefficient, tc.warm)
		swapped := v.CorrelationCoefficient(c, 7, tc.kind)
		self := c.CorrelationCoefficient(c, 7, tc.kind)
		for i := tc.warm; i < s.Len(); i++ {
			value := coefficient.Value(i)
			if !correlationFinite(value) {
				t.Fatalf("%s 第 %d 根应为有限值，得到 %s", tc.name, i, value)
			}
			number := value.Float64()
			if number < -1-1e-9 || number > 1+1e-9 {
				t.Fatalf("%s 第 %d 根为 %g，应位于 [-1, 1]", tc.name, i, number)
			}
			if !correlationApprox(number, swapped.Value(i).Float64()) {
				t.Fatalf("%s 第 %d 根应满足对称性：%s/%s", tc.name, i, value, swapped.Value(i))
			}
			if !correlationApprox(self.Value(i).Float64(), 1) {
				t.Fatalf("%s 自身相关第 %d 根应为 1，得到 %s", tc.name, i, self.Value(i))
			}
		}
	}
	population := c.CorrelationCoefficient(v, 7, ta.Population)
	sample := c.CorrelationCoefficient(v, 7, ta.Sample)
	for i := 6; i < s.Len(); i++ {
		if !correlationApprox(population.Value(i).Float64(), sample.Value(i).Float64()) {
			t.Fatalf("样本与总体相关系数第 %d 根应成比例抵消：%s/%s", i, population.Value(i), sample.Value(i))
		}
	}

	for _, tc := range []struct {
		name      string
		indicator ta.Indicator
		second    ta.Indicator
		n         int
		warm      int
	}{
		{"Pearson(v,7)", c.PearsonCorrelation(v, 7), v, 7, 6},
		{"Pearson(h,5)", c.PearsonCorrelation(h, 5), h, 5, 4},
	} {
		correlationExpectWarmup(t, tc.name, tc.indicator, tc.warm)
		swapped := tc.second.PearsonCorrelation(c, tc.n)
		self := tc.second.PearsonCorrelation(tc.second, tc.n)
		for i := tc.warm; i < s.Len(); i++ {
			value, swappedValue := tc.indicator.Value(i), swapped.Value(i)
			if value.IsNaN() || swappedValue.IsNaN() {
				if value.IsNaN() != swappedValue.IsNaN() {
					t.Fatalf("%s 第 %d 根对称窗口的缺失状态不一致：%s/%s", tc.name, i, value, swappedValue)
				}
				continue
			}
			if !correlationFinite(value) {
				t.Fatalf("%s 第 %d 根应为有限值，得到 %s", tc.name, i, value)
			}
			number := value.Float64()
			if number < -1-1e-9 || number > 1+1e-9 {
				t.Fatalf("%s 第 %d 根为 %g，应位于 [-1, 1]", tc.name, i, number)
			}
			if !correlationApprox(number, swappedValue.Float64()) {
				t.Fatalf("%s 第 %d 根应满足对称性：%s/%s", tc.name, i, value, swappedValue)
			}
			if !self.Value(i).IsNaN() && !correlationApprox(self.Value(i).Float64(), 1) {
				t.Fatalf("自身皮尔森相关第 %d 根应为 1，得到 %s", i, self.Value(i))
			}
		}
	}

	avg := c.SMA(3)
	lagZero := c.LaggedCorrelation(v, 7, 0)
	correlationExpectWarmup(t, "LaggedCorrelation零滞后", lagZero, 6)
	pearson := c.PearsonCorrelation(v, 7)
	for i := 6; i < s.Len(); i++ {
		value := lagZero.Value(i)
		if !correlationFinite(value) || value.Float64() < -1-1e-9 || value.Float64() > 1+1e-9 {
			t.Fatalf("零滞后相关第 %d 根应为 [-1, 1] 内有限值，得到 %s", i, value)
		}
		if !correlationApprox(value.Float64(), pearson.Value(i).Float64()) {
			t.Fatalf("零滞后相关第 %d 根应与皮尔森相关 %s 一致，得到 %s", i, pearson.Value(i), value)
		}
	}
	positive := avg.LaggedCorrelation(o, 5, 2)
	correlationExpectWarmup(t, "LaggedCorrelation(+2)", positive, 8)
	correlationExpectNaNBefore(t, "LaggedCorrelation(+2)", positive, 8)
	negative := avg.LaggedCorrelation(o, 5, -2)
	correlationExpectWarmup(t, "LaggedCorrelation(-2)", negative, 6)
	correlationExpectNaNBefore(t, "LaggedCorrelation(-2)", negative, 6)
	swappedPositive := o.LaggedCorrelation(avg, 5, -2)
	for i := 8; i < s.Len(); i++ {
		for name, value := range map[string]num.Num{"正向": positive.Value(i), "负向": negative.Value(i), "镜像": swappedPositive.Value(i)} {
			if value.IsNaN() {
				continue
			}
			if !correlationFinite(value) || value.Float64() < -1-1e-9 || value.Float64() > 1+1e-9 {
				t.Fatalf("%s滞后相关第 %d 根应为 [-1, 1] 内有限值，得到 %s", name, i, value)
			}
		}
		mirror := swappedPositive.Value(i)
		if positive.Value(i).IsNaN() || mirror.IsNaN() {
			if positive.Value(i).IsNaN() != mirror.IsNaN() {
				t.Fatalf("交换序列并取反滞后后第 %d 根缺失状态不一致：%s/%s", i, positive.Value(i), mirror)
			}
			continue
		}
		if !correlationApprox(positive.Value(i).Float64(), mirror.Float64()) {
			t.Fatalf("交换序列并取反滞后后第 %d 根应一致：%s/%s", i, positive.Value(i), mirror)
		}
	}
}

// 秩相关、距离相关、互信息与状态分段相关按性质验证：单调变换的符号、
// [0, 1] 或 [-1, 1] 有界性、信息量非负且不超过分箱熵上界、无有效状态时为 NaN。
func TestRankAndInformationCorrelationBehavior(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	c, v, h := s.Close(), s.Volume(), s.High()
	negHigh := s.Map(0, func(i int, b ta.Bar) num.Num { return b.High.Negate() })

	rankCorrelation := c.SpearmanRankCorrelation(h, 7)
	correlationExpectWarmup(t, "SpearmanRankCorrelation", rankCorrelation, 6)
	correlationExpectNaNBefore(t, "SpearmanRankCorrelation", rankCorrelation, 6)
	selfSpearman := h.SpearmanRankCorrelation(h, 7)
	reverseSpearman := h.SpearmanRankCorrelation(negHigh, 7)
	kendall := c.KendallTau(h, 7)
	correlationExpectWarmup(t, "KendallTau", kendall, 6)
	correlationExpectNaNBefore(t, "KendallTau", kendall, 6)
	selfKendall := h.KendallTau(h, 7)
	reverseKendall := h.KendallTau(negHigh, 7)
	for i := 6; i < s.Len(); i++ {
		for name, value := range map[string]num.Num{"Spearman": rankCorrelation.Value(i), "Kendall": kendall.Value(i)} {
			if !correlationFinite(value) || value.Float64() < -1-1e-9 || value.Float64() > 1+1e-9 {
				t.Fatalf("%s 第 %d 根应为 [-1, 1] 内有限值，得到 %s", name, i, value)
			}
		}
		if !correlationApprox(selfSpearman.Value(i).Float64(), 1) {
			t.Fatalf("自身秩相关第 %d 根应为 1，得到 %s", i, selfSpearman.Value(i))
		}
		if !correlationApprox(reverseSpearman.Value(i).Float64(), -1) {
			t.Fatalf("严格递减变换秩相关第 %d 根应为 -1，得到 %s", i, reverseSpearman.Value(i))
		}
		if !correlationApprox(selfKendall.Value(i).Float64(), 1) {
			t.Fatalf("自身肯德尔系数第 %d 根应为 1，得到 %s", i, selfKendall.Value(i))
		}
		if !correlationApprox(reverseKendall.Value(i).Float64(), -1) {
			t.Fatalf("严格递减变换肯德尔系数第 %d 根应为 -1，得到 %s", i, reverseKendall.Value(i))
		}
	}

	distance := c.DistanceCorrelation(v, 6)
	correlationExpectWarmup(t, "DistanceCorrelation", distance, 5)
	correlationExpectNaNBefore(t, "DistanceCorrelation", distance, 5)
	selfDistance := c.DistanceCorrelation(c, 6)
	for i := 5; i < s.Len(); i++ {
		value := distance.Value(i)
		if !correlationFinite(value) || value.Float64() < -1e-9 || value.Float64() > 1+1e-9 {
			t.Fatalf("距离相关第 %d 根应为 [0, 1] 内有限值，得到 %s", i, value)
		}
		if !correlationFinite(selfDistance.Value(i)) || !correlationApprox(selfDistance.Value(i).Float64(), 1) {
			t.Fatalf("自身距离相关第 %d 根应为 1，得到 %s", i, selfDistance.Value(i))
		}
	}

	mutual := c.MutualInformation(h, 6, 3)
	correlationExpectWarmup(t, "MutualInformation", mutual, 5)
	correlationExpectNaNBefore(t, "MutualInformation", mutual, 5)
	swappedMutual := h.MutualInformation(c, 6, 3)
	for i := 5; i < s.Len(); i++ {
		value := mutual.Value(i)
		if !correlationFinite(value) || value.Float64() < -1e-9 || value.Float64() > math.Log(3)+1e-9 {
			t.Fatalf("互信息第 %d 根应为 [0, log(3)] 内有限值，得到 %s", i, value)
		}
		if !correlationApprox(value.Float64(), swappedMutual.Value(i).Float64()) {
			t.Fatalf("互信息第 %d 根应满足对称性：%s/%s", i, value, swappedMutual.Value(i))
		}
	}
	constantMI := s.Constant(num.Int(5)).MutualInformation(h, 6, 3)
	for i := 5; i < s.Len(); i++ {
		if !correlationFinite(constantMI.Value(i)) || !constantMI.Value(i).IsZero() {
			t.Fatalf("常量输入的互信息第 %d 根应为零，得到 %s", i, constantMI.Value(i))
		}
	}

	active := s.MapValues(0, func(i int, _ ta.Bar) bool { return i >= 10 && i%2 == 0 })
	regime := c.RegimeCorrelation(v, active, 6)
	correlationExpectWarmup(t, "RegimeCorrelation", regime, 5)
	correlationExpectNaNBefore(t, "RegimeCorrelation", regime, 5)
	finiteObserved := false
	for i := 5; i < s.Len(); i++ {
		activeCount := 0
		for j := i - 5; j <= i; j++ {
			if active.Value(j) && !c.Value(j).IsNaN() && !v.Value(j).IsNaN() {
				activeCount++
			}
		}
		value := regime.Value(i)
		if activeCount < 2 {
			if !value.IsNaN() {
				t.Fatalf("状态相关第 %d 根有效样本不足时应为 NaN，得到 %s", i, value)
			}
			continue
		}
		if value.IsNaN() {
			continue
		}
		finiteObserved = true
		if !correlationFinite(value) || value.Float64() < -1-1e-9 || value.Float64() > 1+1e-9 {
			t.Fatalf("状态相关第 %d 根应为 [-1, 1] 内有限值，得到 %s", i, value)
		}
	}
	if !finiteObserved {
		t.Fatal("状态相关在足够有效样本下应产生有限结果")
	}
	noActive := s.MapValues(0, func(int, ta.Bar) bool { return false })
	emptyRegime := c.RegimeCorrelation(v, noActive, 6)
	for i := 5; i < s.Len(); i++ {
		if !emptyRegime.Value(i).IsNaN() {
			t.Fatalf("无激活状态时第 %d 根应为 NaN，得到 %s", i, emptyRegime.Value(i))
		}
	}
}

// 领先滞后相关按性质验证：预热长度由两侧预热与滞后期决定，滞后分布点数完整，
// 最大值策略选择全局最优滞后、并列时优先绝对值更小的滞后，且 Indicator 与 Profile 一致。
func TestLeadLagCorrelationBehavior(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	c, v, h := s.Close(), s.Volume(), s.High()
	avg := c.SMA(3)
	lead := avg.LeadLagCorrelation(v, 6, -2, 3, ta.MaximumAbsoluteCorrelation)
	correlationExpectWarmup(t, "LeadLag(maxabs)", lead.Indicator, 10)
	correlationExpectNaNBefore(t, "LeadLag(maxabs)", lead.Indicator, 10)
	checkProfile := func(t *testing.T, profile ta.LagProfile, policy ta.LagSelection, expected string) {
		t.Helper()
		if len(profile.Points) != profile.MaximumLag-profile.MinimumLag+1 {
			t.Fatalf("%s 滞后分布应有完整候选，得到 %d", expected, len(profile.Points))
		}
		best := num.NaN()
		finiteCount := 0
		for index, point := range profile.Points {
			if point.Lag != profile.MinimumLag+index {
				t.Fatalf("%s 滞后候选顺序错误：%+v", expected, profile.Points)
			}
			if point.SampleCount < 0 || point.SampleCount > profile.Period {
				t.Fatalf("%s 滞后 %d 的样本数越界：%d", expected, point.Lag, point.SampleCount)
			}
			if point.Correlation.IsNaN() {
				continue
			}
			if !correlationFinite(point.Correlation) {
				t.Fatalf("%s 滞后 %d 的相关应为有限值，得到 %s", expected, point.Lag, point.Correlation)
			}
			if point.Correlation.Float64() < -1-1e-9 || point.Correlation.Float64() > 1+1e-9 {
				t.Fatalf("%s 滞后 %d 的相关越界：%s", expected, point.Lag, point.Correlation)
			}
			finiteCount++
			score := point.Correlation
			if policy == ta.MaximumAbsoluteCorrelation {
				score = score.Abs()
			}
			if best.IsNaN() || best.Less(score) {
				best = score
			}
		}
		if profile.Selected.Correlation.IsNaN() {
			if finiteCount != 0 {
				t.Fatalf("%s 存在 %d 个有效候选却选择了 NaN：%+v", expected, finiteCount, profile)
			}
			return
		}
		if finiteCount == 0 {
			t.Fatalf("%s 无有效候选却选择了 %s", expected, profile.Selected.Correlation)
		}
		if !correlationFinite(profile.Selected.Correlation) || profile.Selected.Correlation.Float64() < -1-1e-9 || profile.Selected.Correlation.Float64() > 1+1e-9 {
			t.Fatalf("%s 选中的相关越界或非有限：%s", expected, profile.Selected.Correlation)
		}
		selectedScore := profile.Selected.Correlation
		if policy == ta.MaximumAbsoluteCorrelation {
			selectedScore = selectedScore.Abs()
		}
		if selectedScore.Less(best) && !selectedScore.Equal(best) {
			t.Fatalf("%s 选中的相关 %s 不是最优 %s", expected, selectedScore, best)
		}
		for _, point := range profile.Points {
			if point.Correlation.IsNaN() {
				continue
			}
			score := point.Correlation
			if policy == ta.MaximumAbsoluteCorrelation {
				score = score.Abs()
			}
			if score.Equal(best) && !correlationContainsInt(profile.BestLags, point.Lag) {
				t.Fatalf("%s 最优并列滞后 %d 未记录在 %v", expected, point.Lag, profile.BestLags)
			}
			if policy == ta.MaximumCorrelation && point.Correlation.Float64() > selectedScore.Float64()+1e-9 {
				t.Fatalf("%s 滞后 %d 的相关 %s 大于选中值 %s", expected, point.Lag, point.Correlation, selectedScore)
			}
			if policy == ta.MaximumAbsoluteCorrelation && point.Correlation.Abs().Float64() > selectedScore.Float64()+1e-9 {
				t.Fatalf("%s 滞后 %d 的绝对相关 %s 大于选中值 %s", expected, point.Lag, point.Correlation.Abs(), selectedScore)
			}
		}
		if !correlationContainsInt(profile.BestLags, profile.Selected.Lag) {
			t.Fatalf("%s 选中滞后 %d 不在并列列表 %v", expected, profile.Selected.Lag, profile.BestLags)
		}
		bestLagAbs := profile.Selected.Lag
		if bestLagAbs < 0 {
			bestLagAbs = -bestLagAbs
		}
		for _, lag := range profile.BestLags {
			absLag := lag
			if absLag < 0 {
				absLag = -absLag
			}
			if bestLagAbs > absLag {
				t.Fatalf("%s 在并列最优 %v 中选择的滞后 %d 绝对值不是最小", expected, profile.BestLags, profile.Selected.Lag)
			}
		}
	}
	for i := 10; i < s.Len(); i++ {
		profile := lead.Profile(i)
		value := lead.Indicator.Value(i)
		if profile.Selected.Correlation.IsNaN() {
			if !value.IsNaN() {
				t.Fatalf("领先滞后指标第 %d 根在无有效候选时应为 NaN，得到 %s", i, value)
			}
		} else {
			if !correlationFinite(value) || value.Float64() < -1-1e-9 || value.Float64() > 1+1e-9 {
				t.Fatalf("领先滞后指标第 %d 根应为 [-1, 1] 内有限值，得到 %s", i, value)
			}
			if !correlationSameNum(value, profile.Selected.Correlation) && !correlationApprox(value.Float64(), profile.Selected.Correlation.Float64()) {
				t.Fatalf("领先滞后指标第 %d 根 %s 与分布选中相关 %s 不一致", i, value, profile.Selected.Correlation)
			}
		}
		checkProfile(t, profile, ta.MaximumAbsoluteCorrelation, "最大绝对相关")
	}

	signed := c.LeadLagCorrelation(h, 5, -2, 2, ta.MaximumCorrelation)
	correlationExpectWarmup(t, "LeadLag(signed)", signed.Indicator, 6)
	correlationExpectNaNBefore(t, "LeadLag(signed)", signed.Indicator, 6)
	for i := 6; i < s.Len(); i++ {
		profile := signed.Profile(i)
		value := signed.Indicator.Value(i)
		if profile.Selected.Correlation.IsNaN() {
			if !value.IsNaN() {
				t.Fatalf("带符号领先滞后第 %d 根在无有效候选时应为 NaN，得到 %s", i, value)
			}
		} else {
			if !correlationFinite(value) || value.Float64() < -1-1e-9 || value.Float64() > 1+1e-9 {
				t.Fatalf("带符号领先滞后第 %d 根应为 [-1, 1] 内有限值，得到 %s", i, value)
			}
			if !correlationSameNum(value, profile.Selected.Correlation) && !correlationApprox(value.Float64(), profile.Selected.Correlation.Float64()) {
				t.Fatalf("带符号领先滞后第 %d 根 %s 与分布选中相关 %s 不一致", i, value, profile.Selected.Correlation)
			}
		}
		checkProfile(t, profile, ta.MaximumCorrelation, "最大相关")
	}
}

func correlationContainsInt(values []int, target int) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// 极值数值按稳健性性质验证：次正规数和最大浮点数不产生错误结果，
// 对称反号序列得到完全负秩相关与最大距离相关，极端距离保持有限，滞后并列优先负滞后。
func TestExtremeStatisticsBehavior(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	x := s.Map(0, func(i int, _ ta.Bar) num.Num { return num.Double(float64(1 - 2*(i%2))) })
	y := s.Map(0, func(i int, _ ta.Bar) num.Num { return x.Value(i).Negate() })
	small := s.Map(0, func(i int, _ ta.Bar) num.Num {
		return num.Double(float64(i%4) * math.SmallestNonzeroFloat64)
	})
	large := s.Constant(num.Double(math.MaxFloat64))
	zero := s.Constant(num.Double(0))
	sparse := s.Map(0, func(i int, _ ta.Bar) num.Num {
		if i%4 == 1 {
			return num.Double(1.6e154)
		}
		return num.Double(0)
	})
	subnormalCov := small.Covariance(x, 4)
	extremeCov := large.Covariance(x, 4)
	spearman := x.SpearmanRankCorrelation(y, 4)
	kendall := x.KendallTau(y, 4)
	distance := x.DistanceCorrelation(y, 4)
	extremeAbsolute := large.DynamicTimeWarping(zero, 4, ta.DTWConfig{ByPathLength: true})
	extremeSquared := sparse.DynamicTimeWarping(zero, 4, ta.DTWConfig{ByPathLength: true, Squared: true})
	sparseAbsolute := sparse.DynamicTimeWarping(zero, 4, ta.DTWConfig{ByPathLength: true})
	for i := 3; i < 8; i++ {
		if !correlationFinite(subnormalCov.Value(i)) || math.Abs(subnormalCov.Value(i).Float64()) > math.SmallestNonzeroFloat64 {
			t.Fatalf("次正规数协方差第 %d 根应有限且不超最小次正规数，得到 %s", i, subnormalCov.Value(i))
		}
		if !correlationFinite(extremeCov.Value(i)) || !extremeCov.Value(i).IsZero() {
			t.Fatalf("极值常数协方差第 %d 根应为零，得到 %s", i, extremeCov.Value(i))
		}
		if !correlationApprox(spearman.Value(i).Float64(), -1) {
			t.Fatalf("反号序列 Spearman 第 %d 根应为 -1，得到 %s", i, spearman.Value(i))
		}
		if !correlationApprox(kendall.Value(i).Float64(), -1) {
			t.Fatalf("反号序列 Kendall 第 %d 根应为 -1，得到 %s", i, kendall.Value(i))
		}
		if !correlationApprox(distance.Value(i).Float64(), 1) {
			t.Fatalf("反号序列距离相关第 %d 根应为 1，得到 %s", i, distance.Value(i))
		}
		if !correlationFinite(extremeAbsolute.Value(i)) || extremeAbsolute.Value(i).Float64() <= 0 || extremeAbsolute.Value(i).Float64() > math.MaxFloat64 {
			t.Fatalf("极值绝对距离第 %d 根应有限为正，得到 %s", i, extremeAbsolute.Value(i))
		}
		if !correlationFinite(sparseAbsolute.Value(i)) || !correlationFinite(extremeSquared.Value(i)) || extremeSquared.Value(i).Float64() < sparseAbsolute.Value(i).Float64() {
			t.Fatalf("极值平方距离第 %d 根应有限且不小于绝对距离：%s/%s", i, extremeSquared.Value(i), sparseAbsolute.Value(i))
		}
	}
	lead := x.LeadLagCorrelation(y, 4, -2, 2, ta.MaximumCorrelation).Profile(7)
	if len(lead.BestLags) != 2 || lead.Selected.Lag != -1 {
		t.Fatalf("对称并列时应选择绝对值最小且偏负滞后，得到 %+v", lead)
	}
}
