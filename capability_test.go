package ta_test

import (
	"math"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 过程能力与仓位上界按手算场景验证：空记录为零、相同收益返回零、
// 已知收益分布给出解析的 Cpk 值、上下规格限取较小一侧、仓位按控制限缩放。
func capabilityPosition(side ta.Side, entry, exit float64) ta.Position {
	return ta.Position{
		Entry: ta.Trade{Side: side, Price: num.Double(entry), Amount: num.Int(1)},
		Exit:  ta.Trade{Side: ta.Sell - side, Price: num.Double(exit), Amount: num.Int(1)},
	}
}

func TestProcessCapabilityClosedForm(t *testing.T) {
	if got := (ta.Record{}).ProcessCapability(num.Int(0), nil); !got.Equal(num.Int(0)) {
		t.Errorf("空记录的过程能力为 %s，应为 0", got.String())
	}

	same := ta.Record{Closed: []ta.Position{capabilityPosition(ta.Buy, 10, 12), capabilityPosition(ta.Buy, 10, 12)}}
	if got := same.ProcessCapability(num.Double(0), nil); got.Float64() != 0 {
		t.Errorf("相同收益的过程能力 %.17g 应为 0", got.Float64())
	}

	// 收益倍数 1.2 与 1.4：均值 1.3，三倍标准差 0.3；下限 0 一侧为 1.3/0.3。
	record := ta.Record{Closed: []ta.Position{capabilityPosition(ta.Buy, 10, 12), capabilityPosition(ta.Buy, 10, 14)}}
	lowerOnly := record.ProcessCapability(num.Double(0), nil).Float64()
	if math.Abs(lowerOnly-13.0/3) > 1e-9 {
		t.Errorf("下限一侧的过程能力 %.17g 应为 13/3", lowerOnly)
	}
	// 上限 2 一侧为 0.7/0.3 = 7/3，取较小一侧。
	upper := num.Double(2)
	both := record.ProcessCapability(num.Double(0), &upper).Float64()
	if math.Abs(both-7.0/3) > 1e-9 {
		t.Errorf("双侧过程能力 %.17g 应为 7/3", both)
	}
	// 高规格限不会限制结果。
	high := num.Double(10)
	if got := record.ProcessCapability(num.Double(0), &high).Float64(); math.Abs(got-13.0/3) > 1e-9 {
		t.Errorf("高上限下的过程能力 %.17g 应等于下限一侧", got)
	}
}

func TestProcessCapabilityInvalidSpec(t *testing.T) {
	record := ta.Record{Closed: []ta.Position{capabilityPosition(ta.Buy, 10, 12)}}
	upper := num.Double(0)
	for name, run := range map[string]func(){
		"下限为NaN":  func() { record.ProcessCapability(num.Double(math.NaN()), nil) },
		"上限不高于下限": func() { record.ProcessCapability(num.Double(1), &upper) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效规格限")
				}
			}()
			run()
		})
	}
}

func TestCapabilitySizeScaling(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	statIndicator := func(stat num.Num) ta.Indicator {
		return s.Map(0, func(j int, _ ta.Bar) num.Num {
			if j == 1 {
				return stat
			}
			return num.Int(0)
		})
	}
	base, limit := parse(t, "100"), parse(t, "4")
	price := parse(t, "1")

	// 非正统计量不激活缩放，返回基础仓位。
	zero := statIndicator(parse(t, "0")).CapabilitySize(base, limit)(ta.SizingContext{EntryIndex: 1, EntryPrice: price})
	if !zero.Equal(base) {
		t.Errorf("零统计量的仓位 %s，应为基础仓位 %s", zero.String(), base.String())
	}
	negative := statIndicator(parse(t, "-2")).CapabilitySize(base, limit)(ta.SizingContext{EntryIndex: 1, EntryPrice: price})
	if !negative.Equal(base) {
		t.Errorf("负统计量的仓位 %s，应为基础仓位 %s", negative.String(), base.String())
	}

	// 统计量为 2、控制限为 4 时仓位为 base/(1+0.5) = 200/3。
	active := statIndicator(parse(t, "2")).CapabilitySize(base, limit)(ta.SizingContext{EntryIndex: 1, EntryPrice: price})
	expected := base.Div(parse(t, "1.5"))
	if math.Abs(active.Float64()-expected.Float64()) > 1e-9*expected.Float64() {
		t.Errorf("激活缩放的仓位 %s，应为 %s", active.String(), expected.String())
	}
	// 统计量越大（相对控制限）仓位越小。
	larger := statIndicator(parse(t, "8")).CapabilitySize(base, limit)(ta.SizingContext{EntryIndex: 1, EntryPrice: price})
	if !(larger.Float64() < active.Float64()) {
		t.Errorf("更大的统计量应给出更小仓位：%g vs %g", larger.Float64(), active.Float64())
	}
	// 无效基础仓位与控制限被拒绝。
	for _, args := range [][2]num.Num{{parse(t, "0"), limit}, {base, parse(t, "0")}, {base, parse(t, "-1")}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝非正基础仓位或控制限")
				}
			}()
			statIndicator(parse(t, "2")).CapabilitySize(args[0], args[1])
		}()
	}
}

func TestCapabilityCancellation(t *testing.T) {
	var r ta.Record
	for _, side := range []ta.Side{ta.Buy, ta.Sell} {
		r.Closed = append(r.Closed, ta.Position{
			Entry: ta.Trade{Side: side, Price: num.Double(.1), Amount: num.Double(1)},
			Exit:  ta.Trade{Side: ta.Sell - side, Price: num.Double(1e308), Amount: num.Double(1)},
		})
	}
	if v := r.ProcessCapability(num.Int(0), nil); !v.Equal(num.Double(3.333333333333333333333333333333333e-310)) {
		t.Fatalf("混合方向残差错误 %s", v)
	}
}
