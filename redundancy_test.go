package ta_test

import (
	"math"
	"slices"
	"strconv"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func redundancyCase(s *ta.Series, k int) ta.RedundancyReport {
	c, o, volume := s.Close(), s.Open(), s.Volume()
	sum := s.Map(0, func(_ int, b ta.Bar) num.Num { return b.Close.Add(b.Volume) })
	flip := s.Map(0, func(_ int, b ta.Bar) num.Num { return b.Close.Negate() })
	warm := 2
	if k == 7 {
		warm = 118
	}
	custom := s.Map(warm, func(j int, b ta.Bar) num.Num {
		switch k {
		case 3:
			if j%17 == 0 || j == s.Len()-1 {
				return num.NaN()
			}
			return b.Close
		case 4:
			if j < s.Len()/2 {
				return b.Close
			}
			return b.Volume
		case 5:
			return num.Int(0)
		case 6:
			if j%23 == 0 {
				return num.Int(-1)
			}
			return b.Close
		}
		return num.Int(1)
	})
	a := s.Redundancy()
	switch k {
	case 0:
		a.Add("收盘", c).Add("开盘", o).Add("量", volume).Add("和", sum).Add("反向", flip).Add("常数", custom)
	case 1:
		a.Blocks(1).Threshold(.7).Add("五日", c.SMA(5)).Add("三日", c.SMA(3)).Add("十日", c.SMA(10)).Add("收盘", c).Add("开盘", o)
	case 2:
		a.Blocks(2).Threshold(.95).Add("收盘", c, ta.LevelView).Add("量", volume, ta.LevelView).Add("和", sum, ta.LevelView).Add("反向", flip, ta.LevelView).Add("开盘", o, ta.LevelView)
	case 3:
		a.Blocks(1).Add("有缺失", custom).Add("对数", c, ta.LogChangeView).Add("均线", c.SMA(6), ta.LevelView).Add("量", volume, ta.ChangeView)
	case 4:
		a.Blocks(2).Threshold(.5).Add("收盘", c, ta.LevelView).Add("量", volume, ta.LevelView).Add("切换", custom, ta.LevelView)
	case 5:
		a.Add("无效", custom, ta.LogChangeView).Add("收盘", c)
	case 6:
		a.Blocks(3).Threshold(.99).Add("对数", custom, ta.LogChangeView).Add("原始", c).Add("开盘", o, ta.LogChangeView).Add("量", volume, ta.LogChangeView)
	case 7:
		a.Add("预热", custom).Add("收盘", c).Add("重复", c)
	case 8:
		a.Blocks(1).Threshold(1).Add("收盘", c).Add("重复", c).Add("反向", flip).Add("常数", custom)
	}
	return a.Analyze()
}

func checkRedundancyNumber(t *testing.T, field, want string, got float64) {
	t.Helper()
	v, err := strconv.ParseFloat(want, 64)
	if err != nil || got != v && !(math.IsNaN(got) && math.IsNaN(v)) {
		t.Errorf("%s 得到 %.17g，预期 %s", field, got, want)
	}
}

// 冗余报告按判定完备、配对对称、唯一占比定义与确定性验证。
func TestRedundancyReportProperties(t *testing.T) {
	for _, data := range []struct {
		name string
		n    int
	}{{"varied", 128}, {"reference", 41}} {
		s, _ := reference(t, data.name, data.n)
		for k := range 9 {
			r := redundancyCase(s, k)
			if r.SampleCount == 0 {
				// 无有效样本时报告区间为 -1，所有判定不冗余且指标为 NaN。
				if r.StartIndex != -1 || r.EndIndex != -1 {
					t.Fatalf("%s 场景 %d 的无样本报告区间应为 -1：%d..%d", data.name, k, r.StartIndex, r.EndIndex)
				}
				for _, verdict := range r.Verdicts {
					if verdict.Redundant || !math.IsNaN(verdict.SharedVariance) || !math.IsNaN(verdict.WorstPeriodSharedVariance) || !math.IsNaN(verdict.UniqueShare) {
						t.Fatalf("%s 场景 %d 无样本时判定 %s 应为非冗余且指标为 NaN", data.name, k, verdict.Name)
					}
				}
				continue
			}
			if r.StartIndex < 0 || r.StartIndex > r.EndIndex || r.SampleCount <= 0 {
				t.Fatalf("%s 场景 %d 的区间无效：%d..%d 样本 %d", data.name, k, r.StartIndex, r.EndIndex, r.SampleCount)
			}
			if r.SampleCount > r.EndIndex-r.StartIndex+1 {
				t.Fatalf("%s 场景 %d 的样本数 %d 超出区间 [%d,%d]", data.name, k, r.SampleCount, r.StartIndex, r.EndIndex)
			}
			if r.Blocks < 1 || r.Blocks > 64 || r.Threshold < 0 || r.Threshold > 1 {
				t.Fatalf("%s 场景 %d 的块数或阈值无效：%d/%g", data.name, k, r.Blocks, r.Threshold)
			}
			kept, dropped := r.Kept(), r.Dropped()
			if len(kept)+len(dropped) != len(r.Verdicts) {
				t.Fatalf("%s 场景 %d 的保留 %d 与剔除 %d 之和不等于判定数 %d",
					data.name, k, len(kept), len(dropped), len(r.Verdicts))
			}
			for _, verdict := range r.Verdicts {
				explained := r.Explain(verdict.Name)
				if explained.Name != verdict.Name || explained.Redundant != verdict.Redundant ||
					!slices.Equal(explained.ExplainedBy, verdict.ExplainedBy) {
					t.Fatalf("%s 场景 %d 的指标 %s 判定查询不一致", data.name, k, verdict.Name)
				}
				unique := r.UniqueShare(verdict.Name)
				if !math.IsNaN(unique) && (unique < -1e-9 || unique > 1+1e-9) {
					t.Fatalf("%s 场景 %d 的指标 %s 独有占比 %g 超出 [-1,1]", data.name, k, verdict.Name, unique)
				}
				if !math.IsNaN(verdict.SharedVariance) && (verdict.SharedVariance < -1e-9 || verdict.SharedVariance > 1+1e-9) {
					t.Fatalf("%s 场景 %d 的指标 %s 共享方差 %g 超出 [-1,1]", data.name, k, verdict.Name, verdict.SharedVariance)
				}
			}
			n := len(r.Verdicts)
			if len(r.Pairs) != n*(n-1)/2 {
				t.Fatalf("%s 场景 %d 的配对数为 %d，应为 %d", data.name, k, len(r.Pairs), n*(n-1)/2)
			}
			for _, pair := range r.Pairs {
				reverse := r.Pair(pair.Second, pair.First)
				if reverse.First != pair.Second || reverse.Second != pair.First {
					t.Fatalf("%s 场景 %d 的配对查询不对称：%+v / %+v", data.name, k, pair, reverse)
				}
				if math.Abs(reverse.Correlation-pair.Correlation) > 1e-12 ||
					math.Abs(reverse.SharedVariance-pair.SharedVariance) > 1e-12 ||
					math.Abs(reverse.WorstPeriodSharedVariance-pair.WorstPeriodSharedVariance) > 1e-12 {
					t.Fatalf("%s 场景 %d 的配对指标不对称", data.name, k)
				}
				if pair.Correlation < -1-1e-9 || pair.Correlation > 1+1e-9 ||
					pair.SharedVariance < -1e-9 || pair.SharedVariance > 1+1e-9 ||
					pair.WorstPeriodSharedVariance < -1e-9 || pair.WorstPeriodSharedVariance > 1+1e-9 {
					t.Fatalf("%s 场景 %d 的配对指标越界：%+v", data.name, k, pair)
				}
			}
			// 复现性。
			again := redundancyCase(s, k)
			if !slices.Equal(kept, again.Kept()) || !slices.Equal(dropped, again.Dropped()) || len(again.Pairs) != len(r.Pairs) {
				t.Fatalf("%s 场景 %d 的冗余判定不可复现", data.name, k)
			}
		}
	}
}

// 极值输入下冗余分析应保持有界、可判定且不恐慌。
func TestRedundancyExtremeProperties(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	for k := range 5 {
		a := s.Redundancy()
		added := 0
		if k == 0 {
			for col := range 32 {
				id := col % 31
				x := s.Map(0, func(j int, _ ta.Bar) num.Num { return num.Double(float64((j + 1) * (id + 37) * (id + 37) % 211)) })
				a.Add("列"+strconv.Itoa(col), x, ta.LevelView)
				added++
			}
		} else {
			x := s.Map(0, func(j int, _ ta.Bar) num.Num {
				switch k {
				case 1:
					if j%3 == 0 {
						return num.Double(-math.MaxFloat64)
					}
					return num.Double(math.MaxFloat64)
				case 2:
					return num.Double(float64(j%3+1) * math.SmallestNonzeroFloat64)
				case 3:
					v, err := num.ParsePrecision("10000000000000000000"+strconv.Itoa(j%2), 40)
					if err != nil {
						t.Fatal(err)
					}
					return v
				default:
					return parse(t, []string{"2E+410", "5E+310", "1E-410"}[j%3])
				}
			})
			v, w := ta.LevelView, ta.LevelView
			if k == 3 {
				v, w = ta.ChangeView, ta.LogChangeView
			}
			if k == 4 {
				v, w = ta.LogChangeView, ta.LogChangeView
			}
			a.Add("原始", x, v).Add("重复", x, w).Add("价格", s.Close())
			added = 3
		}
		r := a.Analyze()
		if len(r.Verdicts) != added {
			t.Fatalf("场景 %d 的判定数为 %d，应为 %d", k, len(r.Verdicts), added)
		}
		for _, verdict := range r.Verdicts {
			for label, value := range map[string]float64{
				"共享方差": verdict.SharedVariance, "最差分段": verdict.WorstPeriodSharedVariance, "独有占比": verdict.UniqueShare,
			} {
				if math.IsInf(value, 0) {
					t.Fatalf("场景 %d 指标 %s 的%s为无穷大", k, verdict.Name, label)
				}
			}
		}
		again := a.Analyze()
		if len(again.Verdicts) != len(r.Verdicts) {
			t.Fatalf("场景 %d 的极值分析不可复现", k)
		}
	}
}

// 对数变化按 ln(当前/前值) 的定义与正数约束验证。
func TestLogChangeProperties(t *testing.T) {
	for _, pair := range [][2]float64{{1, 1}, {1, 2}, {2, 1}, {100, 50}, {1e-10, 1e10}} {
		current, previous := num.Double(pair[0]), num.Double(pair[1])
		got := current.LogChangeFloat64(previous)
		want := math.Log(pair[0] / pair[1])
		if math.Abs(got-want) > 1e-12*math.Max(1, math.Abs(want)) {
			t.Fatalf("LogChange(%g, %g) = %.17g，应为 %.17g", pair[0], pair[1], got, want)
		}
	}
	for _, bad := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		if !math.IsNaN(num.Double(bad).LogChangeFloat64(num.Double(1))) {
			t.Fatalf("非正或非有限当前值 %g 的对数变化应为 NaN", bad)
		}
	}
	// 高精度十进制输入应保持精度并得到一致结果。
	high, err := num.ParsePrecision("100000000000000000001", 40)
	if err != nil {
		t.Fatal(err)
	}
	low, err := num.ParsePrecision("100000000000000000000", 40)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := high.LogChangeFloat64(low), math.Log(1.00000000000000000001); math.Abs(got-want) > 1e-12 {
		t.Fatalf("高精度对数变化 %.17g 应为 %.17g", got, want)
	}
}

func TestRedundancyInvalidSettings(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	other, _ := ta.NewSeries(nil)
	c := s.Close()
	scan := func() *ta.ParameterSweep[int] { return s.Redundancy().Sweep(c.SMA, []int{2, 4}) }
	for name, run := range map[string]func(){
		"未选指标":     func() { s.Redundancy().Analyze() },
		"重复名称":     func() { s.Redundancy().Add("价格", c).Add("价格", s.Open()) },
		"空名称":      func() { s.Redundancy().Add("  ", c) },
		"不同快照":     func() { other.Redundancy().Add("价格", c) },
		"非法阈值":     func() { s.Redundancy().Threshold(math.NaN()) },
		"非法段数":     func() { s.Redundancy().Blocks(65) },
		"重复参数":     func() { s.Redundancy().Sweep(c.SMA, []int{2, 2}) },
		"无效参数":     func() { s.Redundancy().Sweep(func(float64) ta.Indicator { return c }, []float64{math.NaN()}) },
		"扫描跨快照":    func() { other.Redundancy().Sweep(c.SMA, []int{2}) },
		"覆盖率为零":    func() { scan().Coverage(0) },
		"共用两种标准":   func() { scan().Coverage(.8).MinimumShare(.7) },
		"反向共用两种标准": func() { scan().MinimumShare(.8).Coverage(.7) },
		"未知参数":     func() { scan().Analyze().RepresentativeOf(5) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效配置")
				}
			}()
			run()
		})
	}
}

func TestExtremeDecimalFloat(t *testing.T) {
	for input, want := range map[string]float64{"1e2147483647": math.Inf(1), "-2e2147483647": math.Inf(-1), "0e2147483647": 0, "-1e-2147483647": math.Copysign(0, -1), "50e-325": math.SmallestNonzeroFloat64} {
		x, err := num.Parse(input)
		if err != nil || math.Float64bits(x.Float64()) != math.Float64bits(want) {
			t.Fatalf("极端指数 %s 转换失败，预期 %g，错误 %v", input, want, err)
		}
	}
}
