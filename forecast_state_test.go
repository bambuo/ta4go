package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func forecastRepresentationName(value ta.ReturnRepresentation) string {
	switch value {
	case ta.LogarithmicReturn:
		return "LOG"
	case ta.DecimalReturn:
		return "DECIMAL"
	case ta.PercentageReturn:
		return "PERCENTAGE"
	case ta.MultiplicativeReturn:
		return "MULTIPLICATIVE"
	default:
		return "UNKNOWN"
	}
}

// 预测状态结构体按字段保留、波动率定义、特征模式与提取器定义验证。
func TestForecastStateProperties(t *testing.T) {
	stable, err := ta.StableReturnMoments(12, 6, ta.LogarithmicReturn, parse(t, "0.002"), parse(t, "0.0015"), parse(t, "0.00040"))
	if err != nil {
		t.Fatal(err)
	}
	if stable.SourceIndex != 12 || stable.ObservationCount != 6 || !stable.Stable || stable.Representation != ta.LogarithmicReturn {
		t.Fatalf("统计矩元数据不符：%+v", stable)
	}
	if math.Abs(stable.Volatility().Float64()-math.Sqrt(0.00040)) > 1e-12 {
		t.Fatalf("波动率 %.17g 应为方差的平方根", stable.Volatility().Float64())
	}
	unstable := ta.UnstableReturnMoments(12, 6, ta.DecimalReturn)
	if unstable.IsStable() || !unstable.Mean.IsNaN() || !unstable.Drift.IsNaN() || !unstable.Variance.IsNaN() || !unstable.Volatility().IsNaN() {
		t.Fatalf("不稳定统计矩应为 NaN：%+v", unstable)
	}

	posterior, err := ta.NewRunLengthPosterior(3, parse(t, "0.25"), num.Double(.015), parse(t, "0.0009"))
	if err != nil {
		t.Fatal(err)
	}
	if posterior.RunLength != 3 || math.Abs(posterior.Probability.Float64()-.25) > 1e-12 ||
		math.Abs(posterior.Mean.Float64()-.015) > 1e-12 || math.Abs(posterior.Variance.Float64()-.0009) > 1e-12 {
		t.Fatalf("运行长度后验字段不符：%+v", posterior)
	}

	kinematic, err := ta.StableKinematicKalmanForecastState(20, 5, parse(t, "12.5"), parse(t, "0.25"), parse(t, "0.04"), parse(t, "-0.002"), parse(t, "0.01"), parse(t, "0.0001"), parse(t, "0.002"))
	if err != nil {
		t.Fatal(err)
	}
	if kinematic.SourceIndex != 20 || kinematic.ObservationCount != 5 || !kinematic.Stable ||
		math.Abs(kinematic.Position.Float64()-12.5) > 1e-12 || math.Abs(kinematic.Velocity.Float64()-.25) > 1e-12 ||
		math.Abs(kinematic.PositionVariance.Float64()-.04) > 1e-12 || math.Abs(kinematic.PositionVelocityCovariance.Float64()+.002) > 1e-12 ||
		math.Abs(kinematic.VelocityVariance.Float64()-.01) > 1e-12 || math.Abs(kinematic.ProcessNoise.Float64()-.0001) > 1e-12 ||
		math.Abs(kinematic.MeasurementNoise.Float64()-.002) > 1e-12 {
		t.Fatalf("卡尔曼状态字段不符：%+v", kinematic)
	}
	kinematicUnstable := ta.UnstableKinematicKalmanForecastState(3, 8)
	if kinematicUnstable.Stable || kinematicUnstable.SourceIndex != 3 || !kinematicUnstable.Position.IsNaN() {
		t.Fatalf("不稳定卡尔曼状态不符：%+v", kinematicUnstable)
	}

	forecasts := []num.Num{parse(t, "0.00040"), parse(t, "0.00070"), parse(t, "0.00095")}
	rough, err := ta.StableRoughVolatilityForecastState(stable, parse(t, "0.2"), parse(t, "0.3"), forecasts)
	if err != nil {
		t.Fatal(err)
	}
	if rough.Moments.SourceIndex != 12 || !rough.IsStable() ||
		math.Abs(rough.RoughnessHurst.Float64()-.2) > 1e-12 || math.Abs(rough.VolOfVol.Float64()-.3) > 1e-12 ||
		len(rough.HorizonVarianceForecasts) != len(forecasts) {
		t.Fatalf("粗波动状态字段不符：%+v", rough)
	}
	roughUnstable := ta.UnstableRoughVolatilityForecastState(3, 4)
	if roughUnstable.Moments.ObservationCount != 4 || !roughUnstable.RoughnessHurst.IsNaN() || len(roughUnstable.HorizonVarianceForecasts) != 0 {
		t.Fatalf("不稳定粗波动状态不符：%+v", roughUnstable)
	}

	cpMoments, _ := ta.StableReturnMoments(18, 4, ta.LogarithmicReturn, parse(t, "0.002"), parse(t, "0.002"), parse(t, "0.00040"))
	posteriors := make([]ta.RunLengthPosterior, 3)
	for i, values := range [][4]string{{"0", "0.55", "0.002", "0.00040"}, {"1", "0.25", "0.001", "0.00030"}, {"4", "0.20", "-0.0005", "0.00020"}} {
		runLength, _ := walkIntParse(values[0])
		posteriors[i], err = ta.NewRunLengthPosterior(runLength, parse(t, values[1]), parse(t, values[2]), parse(t, values[3]))
		if err != nil {
			t.Fatal(err)
		}
	}
	change, err := ta.StableOnlineChangePointForecastState(cpMoments, 2, parse(t, "0.8"), 0, posteriors)
	if err != nil {
		t.Fatal(err)
	}
	if change.Moments.SourceIndex != 18 || change.RecentChangeWindow != 2 ||
		math.Abs(change.RecentChangeProbability.Float64()-.8) > 1e-12 || change.MostLikelyRunLength != 0 ||
		len(change.TopRunLengths) != 3 ||
		math.Abs(change.Volatility().Float64()-math.Sqrt(0.00040)) > 1e-12 {
		t.Fatalf("变点状态字段不符：%+v", change)
	}
	changeUnstable := ta.UnstableOnlineChangePointForecastState(4, 9, 3)
	if changeUnstable.RecentChangeWindow != 3 || !changeUnstable.RecentChangeProbability.IsNaN() ||
		changeUnstable.MostLikelyRunLength != -1 || len(changeUnstable.TopRunLengths) != 0 {
		t.Fatalf("不稳定变点状态不符：%+v", changeUnstable)
	}

	// 特征模式：标识与名称裁剪首尾空格，维度等于特征数。
	validSchema, err := ta.NewForecastFeatureSchema(" custom/schema ", 2, ta.PercentageReturn, []ta.ForecastFeature{{" alpha ", " points "}, {"beta", "ratio"}})
	if err != nil {
		t.Fatal(err)
	}
	if validSchema.ID != "custom/schema" || validSchema.Features[0].Name != "alpha" ||
		validSchema.Features[0].Unit != "points" || validSchema.Dimension() != 2 {
		t.Fatalf("特征模式裁剪或维度不符：%+v", validSchema)
	}

	returnState, _ := ta.StableReturnForecastState(5, 3, ta.LogarithmicReturn, parse(t, "0.0025"), parse(t, "0.0015"), parse(t, "0.00040"))
	mv, err := ta.ForecastMeanVolatilityExtractor[ta.ReturnForecastState](ta.LogarithmicReturn)
	if err != nil {
		t.Fatal(err)
	}
	mvTarget := make([]float64, 4)
	if err := mv.ExtractInto(returnState, mvTarget, 1); err != nil {
		t.Fatal(err)
	}
	if mv.Schema().Dimension() != 2 || mvTarget[0] != 0 ||
		mvTarget[1] != returnState.Mean.Float64() ||
		mvTarget[2] != returnState.Volatility.Float64() {
		t.Fatalf("均值波动率提取不符：%v", mvTarget)
	}
	dv, err := ta.ForecastDriftVolatilityExtractor[ta.ReturnForecastState](ta.LogarithmicReturn)
	if err != nil {
		t.Fatal(err)
	}
	dvTarget := make([]float64, 4)
	if err := dv.ExtractInto(returnState, dvTarget, 1); err != nil {
		t.Fatal(err)
	}
	if dvTarget[1] != returnState.Drift.Float64() || dvTarget[2] != returnState.Volatility.Float64() {
		t.Fatalf("漂移波动率提取不符：%v", dvTarget)
	}
	mdv, err := ta.ForecastMeanDriftVarianceExtractor[ta.ReturnForecastState](ta.LogarithmicReturn)
	if err != nil {
		t.Fatal(err)
	}
	if mdv.Schema().Dimension() != 3 {
		t.Fatalf("均值漂移方差维度为 %d，应为 3", mdv.Schema().Dimension())
	}
	mdvTarget := make([]float64, 5)
	if err := mdv.ExtractInto(returnState, mdvTarget, 1); err != nil {
		t.Fatal(err)
	}
	if mdvTarget[1] != returnState.Mean.Float64() || mdvTarget[2] != returnState.Drift.Float64() ||
		mdvTarget[3] != returnState.Variance.Float64() {
		t.Fatalf("均值漂移方差提取不符：%v", mdvTarget)
	}
	re, err := ta.ForecastRoughVolatilityExtractor()
	if err != nil {
		t.Fatal(err)
	}
	reTarget := make([]float64, 6)
	if err := re.ExtractInto(rough, reTarget, 1); err != nil {
		t.Fatal(err)
	}
	ce, err := ta.ForecastChangePointExtractor(2)
	if err != nil {
		t.Fatal(err)
	}
	ceTarget := make([]float64, 6)
	if err := ce.ExtractInto(change, ceTarget, 1); err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(ceTarget); i++ {
		if math.IsNaN(ceTarget[i]) || math.IsInf(ceTarget[i], 0) {
			t.Fatalf("变点提取第 %d 个特征为 %v，应有限", i, ceTarget[i])
		}
	}
	_ = forecastRepresentationName
}

func walkIntParse(text string) (int, error) {
	value := 0
	for _, r := range text {
		if r < '0' || r > '9' {
			continue
		}
		value = value*10 + int(r-'0')
	}
	return value, nil
}

func TestForecastStateValidation(t *testing.T) {
	if _, err := ta.NewReturnMoments(-1, 1, true, ta.LogarithmicReturn, parse(t, "0"), parse(t, "0"), parse(t, "0")); err == nil {
		t.Fatal("接受了负索引统计矩")
	}
	if _, err := ta.StableReturnMoments(0, 1, ta.LogarithmicReturn, parse(t, "0"), parse(t, "0"), parse(t, "-0.1")); err == nil {
		t.Fatal("接受了负方差统计矩")
	}
	if _, err := ta.NewReturnMoments(0, 0, false, ta.LogarithmicReturn, parse(t, "0"), num.NaN(), num.NaN()); err == nil {
		t.Fatal("接受了含有限值的不稳定统计矩")
	}
	if _, err := ta.NewRunLengthPosterior(0, parse(t, "0"), parse(t, "0"), parse(t, "0")); err == nil {
		t.Fatal("接受了零概率运行长度后验")
	}
	if _, err := ta.StableKinematicKalmanForecastState(0, 1, parse(t, "1"), parse(t, "0"), parse(t, "0.01"), parse(t, "0.2"), parse(t, "0.01"), parse(t, "0.01"), parse(t, "0.01")); err == nil {
		t.Fatal("接受了非半正定卡尔曼协方差")
	}
	if _, err := ta.StableRoughVolatilityForecastState(ta.UnstableReturnMoments(0, 1, ta.LogarithmicReturn), num.NaN(), num.NaN(), []num.Num{}); err == nil {
		t.Fatal("粗糙状态工厂接受了不稳定统计矩")
	}
	stable, _ := ta.StableReturnMoments(0, 2, ta.LogarithmicReturn, parse(t, "0"), parse(t, "0"), parse(t, "0.01"))
	if _, err := ta.StableRoughVolatilityForecastState(stable, parse(t, "0.5"), parse(t, "0"), []num.Num{parse(t, "0.01")}); err == nil {
		t.Fatal("接受了越界 Hurst 指数")
	}
	if _, err := ta.StableRoughVolatilityForecastState(stable, parse(t, "0.2"), parse(t, "0"), []num.Num{parse(t, "0.01"), parse(t, "0.009")}); err == nil {
		t.Fatal("接受了递减累计方差预测")
	}
	cpMoments, _ := ta.StableReturnMoments(0, 2, ta.LogarithmicReturn, parse(t, "0"), parse(t, "0"), parse(t, "0.01"))
	cpPosterior, _ := ta.NewRunLengthPosterior(0, parse(t, "0.6"), parse(t, "0"), parse(t, "0.01"))
	if _, err := ta.StableOnlineChangePointForecastState(cpMoments, 1, parse(t, "0.5"), 0, []ta.RunLengthPosterior{cpPosterior}); err == nil {
		t.Fatal("接受了超过近期窗口概率的变点后验")
	}
	if _, err := ta.NewForecastFeatureSchema("", 1, ta.LogarithmicReturn, []ta.ForecastFeature{{"a", "u"}}); err == nil {
		t.Fatal("接受了空特征模式标识")
	}
	if _, err := ta.NewForecastFeatureSchema("模式", 1, ta.LogarithmicReturn, []ta.ForecastFeature{{"a", "u"}, {" a ", "v"}}); err == nil {
		t.Fatal("接受了重复特征名")
	}
	nbspSchema, err := ta.NewForecastFeatureSchema("\u00a0", 1, ta.LogarithmicReturn, []ta.ForecastFeature{{"\u00a0", "u"}})
	if err != nil || nbspSchema.ID != "\u00a0" || nbspSchema.Features[0].Name != "\u00a0" {
		t.Fatal("空白裁剪应保留码点大于 U+0020 的不间断空格", err)
	}
	returnState, _ := ta.StableReturnForecastState(0, 2, ta.LogarithmicReturn, parse(t, "0"), parse(t, "0"), parse(t, "0.01"))
	mv, _ := ta.ForecastMeanVolatilityExtractor[ta.ReturnForecastState](ta.LogarithmicReturn)
	if err := mv.ExtractInto(returnState, make([]float64, 1), 0); err == nil {
		t.Fatal("目标数组不足时未拒绝提取")
	}
	if err := mv.ExtractInto(ta.UnstableReturnForecastState(0, 1, ta.LogarithmicReturn), make([]float64, 2), 0); err == nil {
		t.Fatal("不稳定状态未被特征提取器拒绝")
	}
	if _, err := ta.ForecastRoughVolatilityExtractor(); err != nil {
		t.Fatal("无法构造粗波动特征提取器", err)
	}
	if _, err := ta.ForecastChangePointExtractor(0); err == nil {
		t.Fatal("接受了零窗口变点提取器")
	}
}
