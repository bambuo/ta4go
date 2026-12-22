package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func momentumFinite(value num.Num) bool {
	number := value.Float64()
	return !value.IsNaN() && !math.IsNaN(number) && !math.IsInf(number, 0)
}

func momentumApprox(got, want float64) bool {
	if math.IsNaN(got) || math.IsNaN(want) {
		return math.IsNaN(got) && math.IsNaN(want)
	}
	if math.IsInf(got, 0) || math.IsInf(want, 0) {
		return got == want
	}
	scale := math.Max(1, math.Max(math.Abs(got), math.Abs(want)))
	return math.Abs(got-want) <= 1e-9*scale
}

func momentumSameNum(left, right num.Num) bool {
	return left.IsNaN() && right.IsNaN() || left.Equal(right)
}

func momentumExpectWarmup(t *testing.T, name string, indicator ta.Indicator, warm int) {
	t.Helper()
	if got := indicator.UnstableBars(); got != warm {
		t.Fatalf("%s 的预热长度为 %d，预期 %d", name, got, warm)
	}
}

func momentumExpectNaNBefore(t *testing.T, name string, indicator ta.Indicator, warm int) {
	t.Helper()
	for i := 0; i < warm; i++ {
		if !indicator.Value(i).IsNaN() {
			t.Fatalf("%s 第 %d 根处于预热期，得到 %s，应为 NaN", name, i, indicator.Value(i))
		}
	}
}

type momentumNamedIndicator struct {
	name      string
	indicator ta.Indicator
}

func buildMomentumIndicators(t *testing.T, s *ta.Series) []momentumNamedIndicator {
	t.Helper()
	c, g := s.Close(), s.Gator()
	exit, rwi := s.ChandelierExit(6, parse(t, "2.5")), s.RandomWalkIndex(6)
	items := []struct {
		name      string
		indicator ta.Indicator
	}{
		{"AwesomeOscillator", s.MedianPrice().AwesomeOscillator(3, 7)},
		{"AccelerationDeceleration", s.AccelerationDeceleration(3, 7)},
		{"GatorJaw", g.Jaw},
		{"GatorTeeth", g.Teeth},
		{"GatorLips", g.Lips},
		{"GatorUpper", g.Upper},
		{"GatorLower", g.Lower},
		{"Alligator", c.Alligator(4, 2)},
		{"ChandelierLong", exit.Long},
		{"ChandelierShort", exit.Short},
		{"CoppockCurve", c.CoppockCurve(7, 5, 4)},
		{"DPO", c.DPO(5)},
		{"DistanceFromMA", c.DistanceFromMA(c.SMA(5))},
		{"IntradayMomentumIndex", s.IntradayMomentumIndex(5)},
		{"KRI", c.KRI(5)},
		{"MarketFacilitationIndex", s.MarketFacilitationIndex()},
		{"MassIndex", s.MassIndex(4, 5)},
		{"PPO", c.PPO(3, 7)},
		{"PVO", s.PVO(2, 3, 7)},
		{"RAVI", c.RAVI(3, 7)},
		{"Stochastic", c.Stochastic(5)},
		{"StochasticD", s.StochasticD(5)},
		{"StochasticRSI", c.StochasticRSI(5)},
		{"TrueStrengthIndex", c.TrueStrengthIndex(5, 3)},
		{"UlcerIndex", c.UlcerIndex(6)},
		{"KST", c.KSTWith([4]ta.KSTPeriod{{3, 4}, {4, 6}, {5, 8}, {6, 10}})},
		{"UltimateOscillator", s.UltimateOscillator(3, 5, 7)},
		{"Vortex", s.Vortex(5).Difference},
		{"RWIHigh", rwi.High},
		{"RWILow", rwi.Low},
	}
	result := make([]momentumNamedIndicator, len(items))
	for i, item := range items {
		result[i] = momentumNamedIndicator{item.name, item.indicator}
	}
	return result
}

// 动量与波动指标按结构性质验证：预热长度、预热内 NaN 规则、输出范围、
// 组合恒等式及重建后结果一致。
func TestMomentumIndicatorsBehavior(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	c := s.Close()
	median := s.MedianPrice()

	ao := median.AwesomeOscillator(3, 7)
	momentumExpectWarmup(t, "AO", ao, 6)
	medianSMA3, medianSMA7 := median.SMA(3), median.SMA(7)
	for i := 0; i < s.Len(); i++ {
		want := medianSMA3.Value(i).Sub(medianSMA7.Value(i))
		if !ao.Value(i).Equal(want) {
			t.Fatalf("AO 第 %d 根为 %s，应为两条均线之差 %s", i, ao.Value(i), want)
		}
	}

	ad := s.AccelerationDeceleration(3, 7)
	momentumExpectWarmup(t, "AD", ad, 8)
	aoSMA3 := ao.SMA(3)
	for i := 0; i < s.Len(); i++ {
		want := ao.Value(i).Sub(aoSMA3.Value(i))
		if !ad.Value(i).Equal(want) {
			t.Fatalf("AD 第 %d 根为 %s，应为 %s", i, ad.Value(i), want)
		}
	}

	g := s.Gator()
	for _, tc := range []struct {
		name      string
		indicator ta.Indicator
		warm      int
	}{
		{"GatorJaw", g.Jaw, 21},
		{"GatorTeeth", g.Teeth, 13},
		{"GatorLips", g.Lips, 8},
		{"GatorUpper", g.Upper, 21},
		{"GatorLower", g.Lower, 13},
		{"Alligator", c.Alligator(4, 2), 6},
	} {
		momentumExpectWarmup(t, tc.name, tc.indicator, tc.warm)
		momentumExpectNaNBefore(t, tc.name, tc.indicator, tc.warm)
		for i := tc.warm; i < s.Len(); i++ {
			if !momentumFinite(tc.indicator.Value(i)) {
				t.Fatalf("%s 第 %d 根应为有限值，得到 %s", tc.name, i, tc.indicator.Value(i))
			}
		}
	}
	for i := 21; i < s.Len(); i++ {
		wantUpper := g.Jaw.Value(i).Sub(g.Teeth.Value(i)).Abs()
		if !g.Upper.Value(i).Equal(wantUpper) || g.Upper.Value(i).Float64() < 0 {
			t.Fatalf("Gator 上轨第 %d 根为 %s，应为非负的鳄鱼线间距 %s", i, g.Upper.Value(i), wantUpper)
		}
	}
	for i := 13; i < s.Len(); i++ {
		distance := g.Teeth.Value(i).Sub(g.Lips.Value(i)).Abs()
		wantLower := distance
		if !distance.IsZero() {
			wantLower = distance.Negate()
		}
		if !g.Lower.Value(i).Equal(wantLower) || g.Lower.Value(i).Float64() > 0 {
			t.Fatalf("Gator 下轨第 %d 根为 %s，应为非正的间距 %s", i, g.Lower.Value(i), wantLower)
		}
	}

	exit := s.ChandelierExit(6, parse(t, "2.5"))
	high6, low6, atr6 := s.High().Highest(6), s.Low().Lowest(6), s.ATR(6)
	for _, tc := range []struct {
		name      string
		indicator ta.Indicator
	}{
		{"ChandelierLong", exit.Long},
		{"ChandelierShort", exit.Short},
	} {
		momentumExpectWarmup(t, tc.name, tc.indicator, 6)
		momentumExpectNaNBefore(t, tc.name, tc.indicator, 6)
	}
	for i := 6; i < s.Len(); i++ {
		k := parse(t, "2.5")
		wantLong := high6.Value(i).Sub(atr6.Value(i).Mul(k))
		wantShort := low6.Value(i).Add(atr6.Value(i).Mul(k))
		if !exit.Long.Value(i).Equal(wantLong) || !exit.Long.Value(i).Less(high6.Value(i)) && !exit.Long.Value(i).Equal(high6.Value(i)) {
			t.Fatalf("Chandelier 多头止损第 %d 根为 %s，应为 %s 且不超过窗口最高价", i, exit.Long.Value(i), wantLong)
		}
		if !exit.Short.Value(i).Equal(wantShort) || exit.Short.Value(i).Less(low6.Value(i)) {
			t.Fatalf("Chandelier 空头止损第 %d 根为 %s，应为 %s 且不低于窗口最低价", i, exit.Short.Value(i), wantShort)
		}
	}

	coppock := c.CoppockCurve(7, 5, 4)
	momentumExpectWarmup(t, "Coppock", coppock, 10)
	momentumExpectNaNBefore(t, "Coppock", coppock, 10)
	for i := 10; i < s.Len(); i++ {
		if !momentumFinite(coppock.Value(i)) {
			t.Fatalf("Coppock 第 %d 根应为有限值，得到 %s", i, coppock.Value(i))
		}
	}

	dpo := c.DPO(5)
	momentumExpectWarmup(t, "DPO", dpo, 7)
	sma5 := c.SMA(5)
	for i := 0; i < s.Len(); i++ {
		if i < 3 {
			if !dpo.Value(i).IsNaN() {
				t.Fatalf("DPO 第 %d 根应因位移不足为 NaN，得到 %s", i, dpo.Value(i))
			}
			continue
		}
		want := c.Value(i).Sub(sma5.Value(i - 3))
		if !dpo.Value(i).Equal(want) {
			t.Fatalf("DPO 第 %d 根为 %s，应为 %s", i, dpo.Value(i), want)
		}
	}

	dist := c.DistanceFromMA(sma5)
	momentumExpectWarmup(t, "DistanceFromMA", dist, 4)
	for i := 4; i < s.Len(); i++ {
		want := c.Value(i).Sub(sma5.Value(i)).Div(sma5.Value(i))
		if !momentumApprox(dist.Value(i).Float64(), want.Float64()) {
			t.Fatalf("DistanceFromMA 第 %d 根为 %s，应为 %s", i, dist.Value(i), want)
		}
	}

	imi := s.IntradayMomentumIndex(5)
	momentumExpectWarmup(t, "IMI", imi, 4)
	momentumExpectNaNBefore(t, "IMI", imi, 4)
	for i := 4; i < s.Len(); i++ {
		value := imi.Value(i)
		if value.IsNaN() {
			continue
		}
		number := value.Float64()
		if math.IsInf(number, 0) || number < 0 || number > 100 {
			t.Fatalf("IMI 第 %d 根为 %g，应位于 [0, 100]", i, number)
		}
	}

	kri := c.KRI(5)
	momentumExpectWarmup(t, "KRI", kri, 4)
	for i := 4; i < s.Len(); i++ {
		want := c.Value(i).Sub(sma5.Value(i)).Div(sma5.Value(i)).Mul(num.Int(100))
		if !momentumApprox(kri.Value(i).Float64(), want.Float64()) {
			t.Fatalf("KRI 第 %d 根为 %s，应为 %s", i, kri.Value(i), want)
		}
	}

	mfi := s.MarketFacilitationIndex()
	momentumExpectWarmup(t, "MFI", mfi, 0)
	for i := 0; i < s.Len(); i++ {
		bar := s.Bar(i)
		if bar.Volume.IsZero() {
			continue
		}
		want := bar.High.Sub(bar.Low).Div(bar.Volume)
		if !momentumApprox(mfi.Value(i).Float64(), want.Float64()) {
			t.Fatalf("MFI 第 %d 根为 %s，应为 %s", i, mfi.Value(i), want)
		}
		if mfi.Value(i).Float64() < 0 {
			t.Fatalf("MFI 第 %d 根为负：%s", i, mfi.Value(i))
		}
	}

	mass := s.MassIndex(4, 5)
	momentumExpectWarmup(t, "MassIndex", mass, 12)
	for i := 12; i < s.Len(); i++ {
		value := mass.Value(i)
		if !momentumFinite(value) || value.Float64() < 0 {
			t.Fatalf("MassIndex 第 %d 根应为非负有限值，得到 %s", i, value)
		}
	}

	ppo := c.PPO(3, 7)
	ppoEMA3, ppoEMA7 := c.EMA(3), c.EMA(7)
	momentumExpectWarmup(t, "PPO", ppo, 7)
	momentumExpectNaNBefore(t, "PPO", ppo, 7)
	for i := 7; i < s.Len(); i++ {
		want := ppoEMA3.Value(i).Sub(ppoEMA7.Value(i)).Div(ppoEMA7.Value(i)).Mul(num.Int(100))
		if !momentumApprox(ppo.Value(i).Float64(), want.Float64()) {
			t.Fatalf("PPO 第 %d 根为 %s，应为 %s", i, ppo.Value(i), want)
		}
	}

	pvo := s.PVO(2, 3, 7)
	volumeTotal := s.VolumeTotal(2)
	pvoEMA3, pvoEMA7 := volumeTotal.EMA(3), volumeTotal.EMA(7)
	momentumExpectWarmup(t, "PVO", pvo, 8)
	for i := 8; i < s.Len(); i++ {
		want := pvoEMA3.Value(i).Sub(pvoEMA7.Value(i)).Div(pvoEMA7.Value(i)).Mul(num.Int(100))
		if !momentumApprox(pvo.Value(i).Float64(), want.Float64()) {
			t.Fatalf("PVO 第 %d 根为 %s，应为 %s", i, pvo.Value(i), want)
		}
	}

	ravi := c.RAVI(3, 7)
	raviSMA3, raviSMA7 := c.SMA(3), c.SMA(7)
	momentumExpectWarmup(t, "RAVI", ravi, 6)
	for i := 6; i < s.Len(); i++ {
		want := raviSMA3.Value(i).Sub(raviSMA7.Value(i)).Div(raviSMA7.Value(i)).Mul(num.Int(100))
		if !momentumApprox(ravi.Value(i).Float64(), want.Float64()) {
			t.Fatalf("RAVI 第 %d 根为 %s，应为 %s", i, ravi.Value(i), want)
		}
	}

	stochastic := c.Stochastic(5)
	momentumExpectWarmup(t, "Stochastic", stochastic, 4)
	momentumExpectNaNBefore(t, "Stochastic", stochastic, 4)
	for i := 4; i < s.Len(); i++ {
		value := stochastic.Value(i).Float64()
		if math.IsNaN(value) {
			continue
		}
		if math.IsInf(value, 0) || value < 0 || value > 100 {
			t.Fatalf("Stochastic 第 %d 根为 %g，应位于 [0, 100]", i, value)
		}
	}

	stochasticD := s.StochasticD(5)
	momentumExpectWarmup(t, "StochasticD", stochasticD, 6)
	for i := 6; i < s.Len(); i++ {
		value := stochasticD.Value(i).Float64()
		if math.IsNaN(value) {
			continue
		}
		if math.IsInf(value, 0) || value < 0 || value > 100 {
			t.Fatalf("StochasticD 第 %d 根为 %g，应位于 [0, 100]", i, value)
		}
	}

	stochasticRSI := c.StochasticRSI(5)
	momentumExpectWarmup(t, "StochasticRSI", stochasticRSI, 9)
	momentumExpectNaNBefore(t, "StochasticRSI", stochasticRSI, 9)
	for i := 9; i < s.Len(); i++ {
		value := stochasticRSI.Value(i).Float64()
		if math.IsNaN(value) {
			continue
		}
		if math.IsInf(value, 0) || value < 0 || value > 100 {
			t.Fatalf("StochasticRSI 第 %d 根为 %g，应位于 [0, 100]", i, value)
		}
	}

	tsi := c.TrueStrengthIndex(5, 3)
	momentumExpectWarmup(t, "TSI", tsi, 8)
	momentumExpectNaNBefore(t, "TSI", tsi, 8)
	for i := 8; i < s.Len(); i++ {
		value := tsi.Value(i).Float64()
		if math.IsNaN(value) {
			continue
		}
		if math.IsInf(value, 0) || value < -100-1e-6 || value > 100+1e-6 {
			t.Fatalf("TSI 第 %d 根为 %g，应位于 [-100, 100]", i, value)
		}
	}

	ulcer := c.UlcerIndex(6)
	momentumExpectWarmup(t, "UlcerIndex", ulcer, 5)
	for i := 0; i < s.Len(); i++ {
		value := ulcer.Value(i)
		if !momentumFinite(value) || value.Float64() < 0 {
			t.Fatalf("UlcerIndex 第 %d 根应为非负有限值，得到 %s", i, value)
		}
	}

	periods := [4]ta.KSTPeriod{{3, 4}, {4, 6}, {5, 8}, {6, 10}}
	kst := c.KSTWith(periods)
	momentumExpectWarmup(t, "KST", kst, 15)
	for i := 15; i < s.Len(); i++ {
		if !momentumFinite(kst.Value(i)) {
			t.Fatalf("KST 第 %d 根应为有限值，得到 %s", i, kst.Value(i))
		}
	}

	ultimate := s.UltimateOscillator(3, 5, 7)
	momentumExpectWarmup(t, "UltimateOscillator", ultimate, 7)
	momentumExpectNaNBefore(t, "UltimateOscillator", ultimate, 7)
	for i := 7; i < s.Len(); i++ {
		value := ultimate.Value(i)
		if value.IsNaN() {
			continue
		}
		number := value.Float64()
		if math.IsInf(number, 0) || number < 0 || number > 100 {
			t.Fatalf("UltimateOscillator 第 %d 根为 %g，应位于 [0, 100]", i, number)
		}
	}

	vortex := s.Vortex(5)
	for _, tc := range []struct {
		name      string
		indicator ta.Indicator
	}{
		{"VortexPositive", vortex.Positive},
		{"VortexNegative", vortex.Negative},
		{"VortexDifference", vortex.Difference},
	} {
		momentumExpectWarmup(t, tc.name, tc.indicator, 5)
		momentumExpectNaNBefore(t, tc.name, tc.indicator, 5)
	}
	for i := 5; i < s.Len(); i++ {
		positive, negative := vortex.Positive.Value(i), vortex.Negative.Value(i)
		if positive.Float64() < 0 || negative.Float64() < 0 {
			t.Fatalf("Vortex 第 %d 根的正负方向移动应非负，得到 %s/%s", i, positive, negative)
		}
		if want := positive.Sub(negative); !vortex.Difference.Value(i).Equal(want) {
			t.Fatalf("Vortex 差值第 %d 根为 %s，应为 %s", i, vortex.Difference.Value(i), want)
		}
	}

	rwi := s.RandomWalkIndex(6)
	for _, tc := range []struct {
		name      string
		indicator ta.Indicator
	}{
		{"RWIHigh", rwi.High},
		{"RWILow", rwi.Low},
	} {
		momentumExpectWarmup(t, tc.name, tc.indicator, 6)
		momentumExpectNaNBefore(t, tc.name, tc.indicator, 6)
		for i := 6; i < s.Len(); i++ {
			value := tc.indicator.Value(i)
			if !momentumFinite(value) || value.Float64() < 0 {
				t.Fatalf("%s 第 %d 根应为非负有限值，得到 %s", tc.name, i, value)
			}
		}
	}
}

func TestMomentumIndicatorsDeterministic(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	first, second := buildMomentumIndicators(t, s), buildMomentumIndicators(t, s)
	if len(first) != len(second) {
		t.Fatalf("两次构建数量不一致：%d/%d", len(first), len(second))
	}
	for index := range first {
		left, right := first[index], second[index]
		if left.name != right.name {
			t.Fatalf("第 %d 项名称不一致：%s/%s", index, left.name, right.name)
		}
		if left.indicator.UnstableBars() != right.indicator.UnstableBars() {
			t.Fatalf("%s 两次预热长度不一致：%d/%d", left.name, left.indicator.UnstableBars(), right.indicator.UnstableBars())
		}
		for i := 0; i < s.Len(); i++ {
			if !momentumSameNum(left.indicator.Value(i), right.indicator.Value(i)) {
				t.Fatalf("%s 第 %d 根重复计算结果不一致：%s/%s", left.name, i, left.indicator.Value(i), right.indicator.Value(i))
			}
		}
	}
}

func TestMomentumIndicatorValidation(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	c := s.Close()
	for name, run := range map[string]func(){
		"负位移鳄鱼线":  func() { c.Alligator(4, -1) },
		"动量周期倒置":  func() { c.PPO(6, 5) },
		"牛熊压力周期":  func() { s.UltimateOscillator(4, 3, 7) },
		"随机指标零周期": func() { c.Stochastic(0) },
		"质量指数零周期": func() { s.MassIndex(0, 5) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("无效参数应触发异常")
				}
			}()
			run()
		})
	}
}
