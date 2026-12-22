package ta_test

import (
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func forecastSerializationSeries(t *testing.T, double bool) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, 80)
	for i := range bars {
		p := float64(10000+(((i*37)%23)-11)*25+((i*7)%11)*10) / 100.0
		value := num.Double(p)
		if !double {
			parsed, err := num.Parse(strconv.FormatFloat(p, 'g', -1, 64))
			if err != nil {
				t.Fatal(err)
			}
			value = parsed
		}
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(i+1)*60, 0),
			Open: value, High: value.Add(value.FromFloat(1)), Low: value.Sub(value.FromFloat(1)), Close: value,
			Volume: value.FromFloat(float64(100 + i))}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

// 预测系指标的序列化按往返一致性验证：可重建的状态指标重建后逐根等价，
// 蒙特卡洛与保形投影结果无法从 JSON 重建。
func TestForecastSerializationRoundTrip(t *testing.T) {
	for _, double := range []bool{false, true} {
		mode := "decimal"
		if double {
			mode = "double"
		}
		s := forecastSerializationSeries(t, double)
		returns := s.Close().LogReturn(1)
		ewma := ta.NewEWMAReturnForecastStateIndicatorWith(returns, 10, .9, ta.EWMADriftZero)
		kinematic, err := ta.NewDefaultKinematicKalmanForecastStateIndicator(s.Close())
		if err != nil {
			t.Fatal(err)
		}
		rough, err := ta.NewRoughVolatilityForecastStateIndicator(returns)
		if err != nil {
			t.Fatal(err)
		}
		online, err := ta.NewOnlineChangePointForecastStateIndicator(returns)
		if err != nil {
			t.Fatal(err)
		}
		change, err := ta.NewDefaultChangePointProbabilityIndicator(s)
		if err != nil {
			t.Fatal(err)
		}
		price, err := ta.NewKinematicKalmanPriceForecastIndicator(kinematic, 2)
		if err != nil {
			t.Fatal(err)
		}
		mcReturn, err := ta.NewMonteCarloReturnProjectionBuilder(ewma).Horizon(2).IterationCount(15).
			LookbackBarCount(10).Seed(31).Quantiles(.05, .5, .95).Build()
		if err != nil {
			t.Fatal(err)
		}
		mcPriceBuilder, err := ta.NewMonteCarloPriceForecastBuilder(s.Close(), ewma)
		if err != nil {
			t.Fatal(err)
		}
		mcPrice, err := mcPriceBuilder.Horizon(3).IterationCount(15).LookbackBarCount(10).Seed(31).Quantiles(.05, .5, .95).Build()
		if err != nil {
			t.Fatal(err)
		}
		lognormal, err := ta.NewLognormalApproximationPriceForecastIndicator(s.Close(), mcReturn)
		if err != nil {
			t.Fatal(err)
		}
		analogBuilder, err := ta.NewAnalogReturnProjectionBuilder(ewma)
		if err != nil {
			t.Fatal(err)
		}
		analog, err := analogBuilder.Horizon(3).LookbackBarCount(40).NeighborCount(8).MinimumNeighborCount(5).Quantiles(.05, .5, .95).Build()
		if err != nil {
			t.Fatal(err)
		}
		conformalBuilder, err := ta.NewRollingConformalForecastProjectionBuilder(price, s.Close())
		if err != nil {
			t.Fatal(err)
		}
		conformal, err := conformalBuilder.TargetCoverage(.8).CalibrationWindow(20).MinimumCalibrationCount(5).Build()
		if err != nil {
			t.Fatal(err)
		}

		reconstructable := map[string]any{
			"ewma-state": ewma, "kinematic-state": kinematic, "rough-state": rough, "online-state": online,
			"change-probability": change.Indicator(), "kinematic-price": price,
		}
		for name, source := range reconstructable {
			text, err := ta.ForecastIndicatorSerializationToJSON(source)
			if err != nil {
				t.Errorf("%s-%s 序列化失败：%v", mode, name, err)
				continue
			}
			rebuilt, err := ta.ForecastIndicatorSerializationFromJSON(s, text)
			if err != nil {
				t.Errorf("%s-%s 重建失败：%v", mode, name, err)
				continue
			}
			again, err := ta.ForecastIndicatorSerializationToJSON(rebuilt)
			if err != nil || again != text {
				t.Errorf("%s-%s 重建后再序列化不一致，错误 %v", mode, name, err)
				continue
			}
			switch left := source.(type) {
			case *ta.EWMAReturnForecastStateIndicator:
				right := rebuilt.(*ta.EWMAReturnForecastStateIndicator)
				for i := range s.Len() {
					if !reflect.DeepEqual(left.Value(i), right.Value(i)) {
						t.Errorf("%s-%s 第 %d 根状态不一致", mode, name, i)
						break
					}
				}
			case *ta.KinematicKalmanForecastStateIndicator:
				right := rebuilt.(*ta.KinematicKalmanForecastStateIndicator)
				for i := range s.Len() {
					if !sameKinematicState(left.Value(i), right.Value(i)) {
						t.Errorf("%s-%s 第 %d 根状态不一致", mode, name, i)
						break
					}
				}
			case *ta.RoughVolatilityForecastStateIndicator:
				right := rebuilt.(*ta.RoughVolatilityForecastStateIndicator)
				for i := range s.Len() {
					if !reflect.DeepEqual(left.Value(i), right.Value(i)) {
						t.Errorf("%s-%s 第 %d 根状态不一致", mode, name, i)
						break
					}
				}
			case *ta.OnlineChangePointForecastStateIndicator:
				right := rebuilt.(*ta.OnlineChangePointForecastStateIndicator)
				for i := range s.Len() {
					if !reflect.DeepEqual(left.Value(i), right.Value(i)) {
						t.Errorf("%s-%s 第 %d 根状态不一致", mode, name, i)
						break
					}
				}
			case ta.Indicator:
				right := rebuilt.(ta.Indicator)
				for i := range s.Len() {
					if !left.Value(i).Equal(right.Value(i)) && !(left.Value(i).IsNaN() && right.Value(i).IsNaN()) {
						t.Errorf("%s-%s 第 %d 根概率不一致", mode, name, i)
						break
					}
				}
			case *ta.KinematicKalmanPriceForecastIndicator:
				right := rebuilt.(*ta.KinematicKalmanPriceForecastIndicator)
				for i := range s.Len() {
					if !sameForecast(left.Value(i), right.Value(i)) {
						t.Errorf("%s-%s 第 %d 根预测不一致", mode, name, i)
						break
					}
				}
			}
		}
		for name, source := range map[string]any{
			"mc-return": mcReturn, "mc-price": mcPrice, "lognormal": lognormal, "analog": analog, "conformal": conformal,
		} {
			text, err := ta.ForecastIndicatorSerializationToJSON(source)
			if err != nil {
				t.Errorf("%s-%s 序列化失败：%v", mode, name, err)
				continue
			}
			if _, err := ta.ForecastIndicatorSerializationFromJSON(s, text); err == nil {
				t.Errorf("%s-%s 应无法从 JSON 重建", mode, name)
			}
		}
	}
}

func sameSerializedNum(left, right num.Num) bool {
	return left.Equal(right) || left.IsNaN() && right.IsNaN()
}

func sameKinematicState(left, right ta.KinematicKalmanForecastState) bool {
	return left.SourceIndex == right.SourceIndex && left.ObservationCount == right.ObservationCount && left.Stable == right.Stable &&
		sameSerializedNum(left.Position, right.Position) && sameSerializedNum(left.Velocity, right.Velocity) &&
		sameSerializedNum(left.PositionVariance, right.PositionVariance) && sameSerializedNum(left.PositionVelocityCovariance, right.PositionVelocityCovariance) &&
		sameSerializedNum(left.VelocityVariance, right.VelocityVariance) && sameSerializedNum(left.ProcessNoise, right.ProcessNoise) &&
		sameSerializedNum(left.MeasurementNoise, right.MeasurementNoise)
}

func sameForecast(left, right ta.Forecast) bool {
	if left.DecisionIndex != right.DecisionIndex || left.Horizon != right.Horizon || left.SampleCount != right.SampleCount || left.Stable != right.Stable ||
		!sameSerializedNum(left.Mean, right.Mean) || !sameSerializedNum(left.Median, right.Median) || !sameSerializedNum(left.StandardDeviation, right.StandardDeviation) {
		return false
	}
	for _, p := range []float64{.05, .25, .5, .75, .95} {
		if !sameSerializedNum(left.Quantile(p), right.Quantile(p)) {
			return false
		}
	}
	return true
}
