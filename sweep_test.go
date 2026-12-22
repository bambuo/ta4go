package ta_test

import (
	"math"
	"slices"
	"testing"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 参数扫描按结构性质验证：候选顺序保留、样本区间自洽、覆盖曲线单调、
// 共享方差有界且对称、分组与代表映射一致、等价候选合并为单一代表。
func TestSweepReportProperties(t *testing.T) {
	for _, data := range []struct {
		name string
		n    int
	}{{"varied", 128}, {"reference", 41}} {
		s, _ := reference(t, data.name, data.n)
		values := []int{2, 4, 3, 5, 7, 9}
		report := s.Redundancy().Sweep(s.Close().SMA, values).Analyze()

		if !slices.Equal(report.Values, values) {
			t.Fatalf("%s 的候选顺序被修改：%v", data.name, report.Values)
		}
		if report.SampleCount != report.EndIndex-report.StartIndex+1 || report.SampleCount <= 0 {
			t.Fatalf("%s 的样本数 %d 与区间 [%d,%d] 不一致",
				data.name, report.SampleCount, report.StartIndex, report.EndIndex)
		}
		if report.Coverage < 0 || report.Coverage > 1+1e-9 {
			t.Fatalf("%s 的覆盖率 %.17g 超出 [0,1]", data.name, report.Coverage)
		}
		if len(report.CoverageCurve) == 0 {
			t.Fatalf("%s 的覆盖曲线不应为空", data.name)
		}
		previous := 0.0
		for i, point := range report.CoverageCurve {
			if point < previous-1e-12 || point > 1+1e-9 {
				t.Fatalf("%s 的覆盖曲线第 %d 点 %.17g 非单调或有界", data.name, i, point)
			}
			previous = point
		}

		for _, value := range values {
			if shared := report.SharedVariance(value, value); math.Abs(shared-1) > 1e-12 {
				t.Fatalf("%s 的候选 %d 与自身共享方差为 %.17g，应为 1", data.name, value, shared)
			}
			representative := report.RepresentativeOf(value)
			if !slices.Contains(values, representative) {
				t.Fatalf("%s 的候选 %d 代表 %d 不在候选集中", data.name, value, representative)
			}
			if report.RepresentativeOf(representative) != representative {
				t.Fatalf("%s 的代表 %d 的再映射不稳定", data.name, representative)
			}
		}
		for _, a := range values {
			for _, b := range values {
				ab, ba := report.SharedVariance(a, b), report.SharedVariance(b, a)
				if math.Abs(ab-ba) > 1e-12 {
					t.Fatalf("%s 的共享方差不对称：%d/%d=%g，%d/%d=%g", data.name, a, b, ab, b, a, ba)
				}
				if ab < -1e-12 || ab > 1+1e-9 {
					t.Fatalf("%s 的共享方差 %d/%d=%.17g 超出 [0,1]", data.name, a, b, ab)
				}
			}
		}

		if len(report.Groups) != len(report.Representatives()) {
			t.Fatalf("%s 的分组数 %d 与代表数 %d 不一致", data.name, len(report.Groups), len(report.Representatives()))
		}
		seen := map[int]bool{}
		for i, group := range report.Groups {
			if group.MinimumShare < 0 || group.MinimumShare > 1+1e-9 {
				t.Fatalf("%s 第 %d 组的最低共享 %.17g 超出 [0,1]", data.name, i, group.MinimumShare)
			}
			if len(group.Members) == 0 {
				t.Fatalf("%s 第 %d 组没有成员", data.name, i)
			}
			representative := report.Representatives()[i]
			for _, member := range group.Members {
				seen[member] = true
				if report.RepresentativeOf(member) != representative {
					t.Fatalf("%s 第 %d 组成员 %d 的代表映射与分组不一致", data.name, i, member)
				}
			}
		}
		for _, value := range values {
			if !seen[value] {
				t.Fatalf("%s 的候选 %d 未出现在任何分组中", data.name, value)
			}
		}

		// 等价工厂（恒返回同一均线）合并为单一代表。
		identical := s.Redundancy().Sweep(func(int) ta.Indicator { return s.Close().SMA(3) }, values).Analyze()
		if len(identical.Representatives()) != 1 || len(identical.Groups) != 1 {
			t.Fatalf("%s 的等价候选应合并为单一代表，实际 %v", data.name, identical.Representatives())
		}
		if identical.Representatives()[0] != values[0] {
			t.Fatalf("%s 的等价值应保留首个候选 %d，实际 %d", data.name, values[0], identical.Representatives()[0])
		}
		for _, value := range values {
			if identical.RepresentativeOf(value) != values[0] {
				t.Fatalf("%s 的等价候选 %d 应映射到首个候选", data.name, value)
			}
		}

		// 常量候选全部内联为 1 的序列：覆盖率仍应有界且分析不报错。
		constant := s.Redundancy().Sweep(func(j int) ta.Indicator {
			if j <= 4 {
				return s.Constant(num.Int(1))
			}
			return s.Close().SMA(j)
		}, values).Coverage(1).Analyze()
		if constant.Coverage < 0 || constant.Coverage > 1+1e-9 {
			t.Fatalf("%s 常量候选扫描的覆盖率 %.17g 超出 [0,1]", data.name, constant.Coverage)
		}
		for _, representative := range constant.Representatives() {
			if !slices.Contains(values, representative) {
				t.Fatalf("%s 常量候选扫描的代表 %d 不在候选集中", data.name, representative)
			}
		}
	}
}

func TestSweepViewAndThresholdInterfaces(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	values := []int{2, 3, 4, 5}
	level := s.Redundancy().Sweep(s.Close().SMA, values).View(ta.LevelView).MinimumShare(.7).Analyze()
	logChange := s.Redundancy().Sweep(s.Close().SMA, values).View(ta.LogChangeView).Coverage(.94).Analyze()
	if level.Coverage < 0 || level.Coverage > 1+1e-9 {
		t.Fatalf("水平视角的覆盖率 %.17g 超出 [0,1]", level.Coverage)
	}
	if logChange.Coverage < 0 || logChange.Coverage > 1+1e-9 {
		t.Fatalf("对数变化视角的覆盖率 %.17g 超出 [0,1]", logChange.Coverage)
	}
	if !slices.Equal(level.Values, values) || !slices.Equal(logChange.Values, values) {
		t.Fatal("视角与阈值配置不应改变候选顺序")
	}
}
