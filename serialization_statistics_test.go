package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 统计类指标的序列化按往返一致性验证；反射无法匹配构造器的两项仅断言可序列化。
func TestStatisticsSerializationRoundTrip(t *testing.T) {
	_, sourceRows := reference(t, "reference", 41)
	for _, double := range []bool{false, true} {
		mode := "decimal"
		if double {
			mode = "double"
		}
		s := compatSeries(t, double, sourceRows)
		c, v := s.Close(), s.Volume()
		regressionY, errY := ta.NewSimpleLinearRegressionIndicator(c, 4)
		regressionSlope, errSlope := ta.NewSimpleLinearRegressionIndicator(c, 4, ta.RegressionSlope)
		if errY != nil || errSlope != nil {
			t.Fatal(errY, errSlope)
		}
		indicators := map[string]ta.Indicator{
			"covariance": c.Covariance(v, 4), "correlation": c.CorrelationCoefficient(v, 4, ta.Population),
			"correlation-sample": c.CorrelationCoefficient(v, 4, ta.Sample), "pearson": c.PearsonCorrelation(v, 4),
			"spearman": c.SpearmanRankCorrelation(v, 4), "kendall": c.KendallTau(v, 4),
			"distance-correlation": c.DistanceCorrelation(v, 4), "mutual-information": c.MutualInformation(v, 4, 3),
			"lagged-correlation":   c.LaggedCorrelation(v, 4, 1),
			"lead-lag-correlation": c.LeadLagCorrelation(v, 4, -1, 2, ta.MaximumAbsoluteCorrelation).Indicator,
			"mean-deviation":       c.MeanDeviation(4), "hurst": c.HurstWithLag(6, 3),
			"cusum":             c.CUSUM(num.Int(15), num.Int(1)),
			"cusum-custom":      c.CUSUMWith(num.Int(15), num.Int(1), num.Int(2), parse(t, ".9")),
			"ewma-variance":     c.EWMAVariance(4, .8).Variance,
			"periodical-growth": c.PeriodicalGrowthRate(4).Indicator,
			"regression-y":      regressionY.Indicator, "regression-slope": regressionSlope.Indicator,
		}
		for name, indicator := range indicators {
			serializationCheckRoundTrip(t, s, mode+"-"+name, indicator, name == "mean-deviation" || name == "periodical-growth")
		}
	}
}
