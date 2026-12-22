package ta_test

import (
	"math"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// Elliott 级别、相位与摆动摘要按结构不变量、比较关系与校验验证。
func TestElliottDegreesProperties(t *testing.T) {
	for i := range 9 {
		degree := ta.ElliottDegree(i)
		history := degree.RecommendedHistory()
		if history.MinDays < 0 || history.MaxDays < 0 || history.HasMax() != (history.MaxDays > 0) ||
			history.HasMax() && history.MaxDays < history.MinDays {
			t.Fatalf("级别 %d 的推荐历史无效：%+v", i, history)
		}
		if !degree.IsHigherOrEqual(degree) {
			t.Fatalf("级别 %d 应与自身同等或更高", i)
		}
		if degree.HigherDegree() > 8 || degree.LowerDegree() > 8 {
			t.Fatalf("级别 %d 的相邻级别越界：%d/%d", i, degree.HigherDegree(), degree.LowerDegree())
		}
		for _, tc := range []struct {
			duration time.Duration
			count    int
		}{{30 * time.Second, 10}, {15 * time.Minute, 100}, {time.Hour, 100}, {24 * time.Hour, 10}, {30 * 24 * time.Hour, 100}} {
			score := degree.HistoryFitScore(tc.duration, tc.count)
			if math.IsNaN(score) || math.IsInf(score, 0) || score < 0 {
				t.Fatalf("级别 %d 的历史评分 %g 无效", i, score)
			}
		}
	}
	if !ta.ElliottIntermediate.IsHigherOrEqual(ta.ElliottMinor) || ta.ElliottMinor.IsHigherOrEqual(ta.ElliottIntermediate) {
		t.Fatal("级别高低比较不符")
	}
	for _, duration := range []time.Duration{time.Minute, time.Hour, 24 * time.Hour, 30 * 24 * time.Hour} {
		recommended := ta.RecommendedElliottDegrees(duration, 10)
		if len(recommended) == 0 {
			t.Fatalf("周期 %s 应推荐至少一个级别", duration)
		}
		for i := 1; i < len(recommended); i++ {
			if recommended[i] == recommended[i-1] {
				t.Fatalf("周期 %s 的推荐级别重复", duration)
			}
		}
		again := ta.RecommendedElliottDegrees(duration, 10)
		if len(again) != len(recommended) || again[0] != recommended[0] {
			t.Fatalf("周期 %s 的推荐级别不可复现", duration)
		}
	}
}

func TestElliottPhasesAndSwingProperties(t *testing.T) {
	phases := map[ta.ElliottPhase]bool{}
	for phase := range 10 {
		p := ta.ElliottPhase(phase)
		impulse, corrective := p.ImpulseIndex(), p.CorrectiveIndex()
		if impulse < -1 || impulse > 10 || corrective < -1 || corrective > 10 {
			t.Fatalf("相位 %d 的冲量/修正索引 %d/%d 越界", phase, impulse, corrective)
		}
		phases[p] = true
	}
	if len(phases) != 10 {
		t.Fatal("相位枚举应覆盖十个取值")
	}

	a, err := ta.NewElliottSwing(2, 5, num.Int(10), num.Int(12), ta.ElliottMinor)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ta.NewElliottSwing(5, 8, num.Int(12), num.Int(8), ta.ElliottMinor)
	if err != nil {
		t.Fatal(err)
	}
	if !a.IsRising() || !a.Amplitude().Equal(num.Int(2)) || a.Length() != 3 {
		t.Fatalf("摆动 a 的上升、振幅或长度不符：%+v", a)
	}
	if b.IsRising() || !b.Amplitude().Equal(num.Int(4)) || b.Length() != 3 {
		t.Fatalf("摆动 b 的下降、振幅或长度不符：%+v", b)
	}
	m := ta.NewElliottSwingMetadata([]ta.ElliottSwing{a, b}, num.Int(0))
	if !m.IsValid() || m.Size() != 2 || !m.HighestPrice().Equal(num.Int(12)) || !m.LowestPrice().Equal(num.Int(8)) {
		t.Fatalf("摆动摘要不符：%+v", m)
	}
	if len(m.Leading(1)) != 1 || len(m.Trailing(1)) != 1 || len(m.SubList(1, 9)) != 1 {
		t.Fatal("摆动摘要的切分长度不符")
	}
	copied := m.Swings()
	if len(copied) != 2 || copied[0].FromIndex != a.FromIndex || copied[1].ToIndex != b.ToIndex {
		t.Fatal("摆动摘要内容不符")
	}
	copied[0].FromIndex = 99
	if m.Swings()[0].FromIndex != a.FromIndex {
		t.Fatal("摆动摘要应返回防御性副本")
	}
	empty := ta.NewElliottSwingMetadata(nil, num.Int(0))
	if !empty.IsValid() || !empty.IsEmpty() || len(empty.Leading(2)) != 0 || len(empty.SubList(0, 1)) != 0 {
		t.Fatal("空摆动摘要不符")
	}
	invalid := ta.NewElliottSwingMetadata([]ta.ElliottSwing{{FromPrice: num.NaN()}}, num.Int(0))
	if invalid.IsValid() || !invalid.HighestPrice().IsZero() || len(invalid.Swings()) != 0 {
		t.Fatal("无效摆动摘要未清空")
	}
	if _, err := ta.NewElliottSwing(0, 1, num.Int(1), num.Int(2), ta.ElliottMinor); err != nil {
		t.Fatal(err)
	}
	for name, run := range map[string]func() (ta.ElliottSwing, error){
		"负索引": func() (ta.ElliottSwing, error) {
			return ta.NewElliottSwing(-1, 1, num.Int(1), num.Int(2), ta.ElliottMinor)
		},
		"相同索引": func() (ta.ElliottSwing, error) {
			return ta.NewElliottSwing(1, 1, num.Int(1), num.Int(2), ta.ElliottMinor)
		},
		"NaN 价格": func() (ta.ElliottSwing, error) {
			return ta.NewElliottSwing(0, 1, num.NaN(), num.Int(2), ta.ElliottMinor)
		},
	} {
		if _, err := run(); err == nil {
			t.Fatalf("%s 应被拒绝", name)
		}
	}
	if ratio := (ta.ElliottRatio{Value: num.Int(1), Type: ta.ElliottExtension}); !ratio.IsValid() {
		t.Fatal("有效比率判定不符")
	}
	if (ta.ElliottRatio{Value: num.Int(1), Type: ta.ElliottRatioNone}).IsValid() {
		t.Fatal("无类型比率不应有效")
	}
}
