package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
)

// LPPL 系指标的序列化按往返一致性验证：拟合与扫描走预测序列化通道并
// 按完整状态字段比较，派生指标走通用往返。
func TestLPPLSerializationRoundTrip(t *testing.T) {
	_, sourceRows := reference(t, "reference", 41)
	for _, double := range []bool{false, true} {
		mode := "decimal"
		if double {
			mode = "double"
		}
		s := compatSeries(t, double, sourceRows)
		fit := ta.NewLPPLFitIndicator(s.Close())
		residual := ta.NewLPPLResidualIndicator(s.Close())
		scan := ta.NewLPPLSConfidenceScanIndicator(s.Close(), 10, 20, 5)
		confidence := ta.NewLPPLSConfidenceIndicator(scan.Results(), ta.LPPLPositive)
		proximity := ta.NewLPPLSCriticalTimeProximityIndicator(scan.Results(), ta.LPPLNegative)

		fitJSON, err := ta.ForecastIndicatorSerializationToJSON(fit)
		if err != nil {
			t.Fatalf("%s fit 序列化失败：%v", mode, err)
		}
		fitRebuiltAny, err := ta.ForecastIndicatorSerializationFromJSON(s, fitJSON)
		if err != nil {
			t.Fatalf("%s fit 重建失败：%v", mode, err)
		}
		fitRebuilt, ok := fitRebuiltAny.(*ta.LPPLFitIndicator)
		if !ok || fitRebuilt.Profile() != fit.Profile() {
			t.Fatalf("%s fit 配置不一致", mode)
		}
		for i := range s.Len() {
			if !sameLPPLFit(fit.Value(i), fitRebuilt.Value(i)) {
				t.Fatalf("%s fit 第 %d 根不一致", mode, i)
			}
		}

		scanJSON, err := ta.ForecastIndicatorSerializationToJSON(scan)
		if err != nil {
			t.Fatalf("%s scan 序列化失败：%v", mode, err)
		}
		scanRebuiltAny, err := ta.ForecastIndicatorSerializationFromJSON(s, scanJSON)
		if err != nil {
			t.Fatalf("%s scan 重建失败：%v", mode, err)
		}
		scanRebuilt, ok := scanRebuiltAny.(*ta.LPPLSConfidenceScanIndicator)
		if !ok || scanRebuilt.MinWindow() != 10 || scanRebuilt.MaxWindow() != 20 || scanRebuilt.WindowStep() != 5 {
			t.Fatalf("%s scan 配置不一致", mode)
		}
		for i := range s.Len() {
			if !sameLPPLSConfidence(scan.Value(i), scanRebuilt.Value(i)) {
				t.Fatalf("%s scan 第 %d 根不一致", mode, i)
			}
		}

		for name, source := range map[string]ta.Indicator{
			"residual": residual.Indicator, "confidence": confidence.Indicator(), "proximity": proximity.Indicator(),
		} {
			serializationCheckRoundTrip(t, s, mode+"-"+name, source, false)
		}
	}
}

func sameLPPLFloat(left, right float64) bool {
	return left == right || math.IsNaN(left) && math.IsNaN(right)
}

func sameLPPLFit(left, right ta.LPPLFit) bool {
	return left.Window == right.Window && left.Status == right.Status && left.CriticalOffset == right.CriticalOffset && left.Evaluations == right.Evaluations &&
		sameLPPLFloat(left.A, right.A) && sameLPPLFloat(left.B, right.B) && sameLPPLFloat(left.C1, right.C1) && sameLPPLFloat(left.C2, right.C2) &&
		sameLPPLFloat(left.CriticalTime, right.CriticalTime) && sameLPPLFloat(left.M, right.M) && sameLPPLFloat(left.Omega, right.Omega) &&
		sameLPPLFloat(left.RSS, right.RSS) && sameLPPLFloat(left.RMS, right.RMS) && sameLPPLFloat(left.RSquared, right.RSquared) &&
		sameLPPLFloat(left.PredictedLogPrice, right.PredictedLogPrice) && sameLPPLFloat(left.Residual, right.Residual) &&
		sameLPPLFloat(left.MaxAbsResidual, right.MaxAbsResidual) && sameLPPLFloat(left.NormalizedResidual, right.NormalizedResidual)
}

func sameLPPLSConfidence(left, right ta.LPPLSConfidence) bool {
	return left.WindowCount == right.WindowCount && left.PositiveQualified == right.PositiveQualified &&
		left.NegativeQualified == right.NegativeQualified && sameLPPLFloat(left.PositiveTcProximity, right.PositiveTcProximity) &&
		sameLPPLFloat(left.NegativeTcProximity, right.NegativeTcProximity)
}
