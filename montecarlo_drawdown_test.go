package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 蒙特卡洛回撤按自洽性质验证：固定种子可复现、分位数单调有序、
// 区块不足时回退到实际回撤。

func TestMonteCarloDrawdownSameSeedIsReproducible(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	record := criteriaRecord(t, s, ta.Buy, 0)
	cfg := ta.DrawdownSimulation{Iterations: 64, Blocks: 4, Seed: 37,
		Equity: ta.EquitySettings{RealizedOnly: true, IgnoreOpen: false}}

	first := s.MonteCarloDrawdown(record, cfg)
	second := s.MonteCarloDrawdown(record, cfg)

	for name, pair := range map[string][2]num.Num{
		"中位数": {first.Median, second.Median},
		"P95": {first.P95, second.P95},
		"P99": {first.P99, second.P99},
		"均值":  {first.Mean, second.Mean},
		"最小值": {first.Min, second.Min},
		"最大值": {first.Max, second.Max},
	} {
		if !pair[0].Equal(pair[1]) {
			t.Errorf("同种子的%s不可复现：%s vs %s", name, pair[0].String(), pair[1].String())
		}
	}
}

func TestMonteCarloDrawdownQuantilesAreOrdered(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	record := criteriaRecord(t, s, ta.Buy, 0)
	d := s.MonteCarloDrawdown(record, ta.DrawdownSimulation{Iterations: 96, Blocks: 4, Seed: 11})

	ordered := []num.Num{d.Min, d.Median, d.P95, d.P99, d.Max}
	for i := 1; i < len(ordered); i++ {
		if ordered[i-1].Float64() > ordered[i].Float64() {
			t.Fatalf("分位数未按大小有序：位置 %d 的 %s 大于位置 %d 的 %s",
				i-1, ordered[i-1].String(), i, ordered[i].String())
		}
	}
	if mean := d.Mean.Float64(); mean < d.Min.Float64() || mean > d.Max.Float64() {
		t.Errorf("均值 %.17g 应位于 [%.17g, %.17g]", mean, d.Min.Float64(), d.Max.Float64())
	}
}

func TestMonteCarloDrawdownSingleIterationCollapses(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	record := criteriaRecord(t, s, ta.Buy, 0)
	d := s.MonteCarloDrawdown(record, ta.DrawdownSimulation{Iterations: 1, Blocks: 1, Seed: 5})

	if !d.Min.Equal(d.Max) || !d.Median.Equal(d.Max) || !d.P95.Equal(d.Max) || !d.P99.Equal(d.Max) {
		t.Fatalf("单次模拟的统计量应收敛为同一值：min=%s median=%s p95=%s p99=%s max=%s",
			d.Min.String(), d.Median.String(), d.P95.String(), d.P99.String(), d.Max.String())
	}
}

func TestMonteCarloDrawdownFallback(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	r := criteriaRecord(t, s, ta.Buy, 0)
	r.Closed = r.Closed[:2]
	cfg := ta.DefaultDrawdownSimulation()
	cfg.NextIndex = func(int) int { t.Fatal("不足三个区块时不应抽样"); return 0 }
	actual := s.Equity(r, cfg.Equity).MaximumDrawdown().Amount
	d := s.MonteCarloDrawdown(r, cfg)
	if !actual.Equal(d.P95) || !d.Max.Equal(d.Min) || !d.Mean.Equal(actual) {
		t.Fatal("回撤未回退到实际值")
	}
}
