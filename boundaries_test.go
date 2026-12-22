package ta_test

import (
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func TestIndicatorBoundaries(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	other, _ := reference(t, "reference", 41)
	c := s.Close()
	for name, f := range map[string]func(){
		"位移":     func() { c.Alligator(4, -1) },
		"鳄鱼线跨序列": func() { ta.NewGator(c, c, other.Close()) },
		"动量周期":   func() { c.PPO(6, 5) },
		"震荡周期顺序": func() { s.UltimateOscillator(4, 3, 7) },
		"趋势周期顺序": func() { c.SchaffTrendCycle(5, 5, 4, 2) },
		"测量噪声":   func() { c.KalmanNoise(num.Int(0)) },
		"滤波跨序列":  func() { c.KinematicKalmanWith(c, other.Close()) },
		"核带宽":    func() { c.CorrentropyKalman(c, c, num.Int(0)) },
		"动量衰减":   func() { c.NetMomentum(5, num.Int(50), num.Int(2)) },
		"预测周期":   func() { c.KinematicKalman().Forecast(0) },
		"方差权重":   func() { c.EWMAVariance(4, 1) },
		"样本索引":   func() { ta.ForecastOfSamples(-1, 3, nil) },
		"样本分位点":  func() { ta.ForecastOfSamples(1, 1, []num.Num{num.Int(2)}, 1.1) },
		"分位概率":   func() { ta.Forecast{}.Quantile(-1) },
		"均线差跨序列": func() { c.DistanceFromMA(other.Close()) },
		"归一化倍数":  func() { c.VolatilityNormalizedMACD(2, 4, 3, 2, num.Int(-1)) },
		"加权均线周期": func() { c.MACDV(6, 3, 2) },
		"信号线函数":  func() { c.MACDSignalWith(3, nil, false) },
		"动量分类阈值": func() { ta.MACDVMomentumProfile{}.Classify(num.Int(2)) },
		"震荡指数周期": func() { s.Chop(1) },
		"变化率跨序列": func() { c.ChangeWith(other.Close(), num.Int(0), ta.DecimalReturn) },
		"收益类型":   func() { c.ChangeWith(c, num.Int(0), 99) },
		"衰减系数":   func() { c.EWMA(3, 1) },
		"滤波偶数窗口": func() { c.SGMA(4, 2) },
		"滤波阶数":   func() { c.SGMA(5, 5) },
		"迟行线延迟":  func() { s.IchimokuWith(3, 5, 10, 2, -1) },
		"零除数":    func() { s.EaseOfMovement(5, num.Int(0)) },
		"长短周期":   func() { s.KlingerVolumeOscillator(5, 4, num.Int(100)) },
		"价量跨序列":  func() { c.VolumeWeighted(other.Volume(), 5) },
		"锚点跨序列":  func() { c.AnchoredVWAP(s.Volume(), 0, other.Candles().Pattern(ta.Hammer)) },
		"偏差跨序列":  func() { s.AnchoredVWAP(2).Deviation(other.Close()) },
		"均线函数缺失": func() { c.VWMAWith(s.Volume(), 5, nil) },
		"均线跨序列":  func() { c.VWMAWith(s.Volume(), 5, func(ta.Indicator, int) ta.Indicator { return other.Close() }) },
		"未知形态":   func() { s.Candles().Pattern(255) },
		"形态周期":   func() { s.CandlesWith(ta.CandleConfig{}) },
		"实体比例":   func() { cfg := ta.DefaultCandleConfig(); cfg.Marubozu = new(ta.MarubozuRatios); s.CandlesWith(cfg) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("无效参数应触发异常")
				}
			}()
			f()
		})
	}
}

func TestInvalidVolumeWindowRecovery(t *testing.T) {
	var bars []ta.Bar
	for i, v := range []num.Num{num.Int(0), num.Int(0), num.Int(-1), num.NaN(), num.Int(4), num.Int(2)} {
		bars = append(bars, ta.Bar{End: time.Unix(int64(i), 0), Close: num.Int(int64(i + 1)), Volume: v})
	}
	s, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal("构造行情失败", err)
	}
	weighted, total := s.Close().VolumeWeighted(s.Volume(), 2), s.VolumeTotal(2)
	for i := range 5 {
		if !weighted.Mean.Value(i).IsNaN() {
			t.Errorf("索引 %d 的异常窗口应返回 NaN", i)
		}
	}
	if !weighted.Mean.Value(5).Equal(num.Int(32).Div(num.Int(6))) || !total.Value(5).Equal(num.Int(6)) {
		t.Error("无效数据移出后窗口未恢复")
	}
}
