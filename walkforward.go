package ta

import (
	"crypto/sha256"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// WalkForwardConfig 按 K 线数量定义扩展训练窗口和样本外测试窗口。
type WalkForwardConfig struct {
	MinTrainBars, TestBars, StepBars    int
	PurgeBars, EmbargoBars, HoldoutBars int
	PrimaryHorizon                      int
	ReportingHorizons                   []int
	OptimizationTopK                    int
	ReportingTopKs                      []int
	Seed                                int64
}

func DefaultWalkForwardConfig() WalkForwardConfig {
	return WalkForwardConfig{120, 40, 20, 1, 1, 40, 15, []int{7, 30}, 3, []int{1, 5}, 42}
}

// WalkForwardConfig 根据行情长度推导参数，短序列的可用上限优先于建议下限。
func (s *Series) WalkForwardConfig() WalkForwardConfig {
	n := s.Len()
	if n == 0 {
		panic("推导前推配置需要至少一根行情")
	}
	cfg := DefaultWalkForwardConfig()
	cfg.HoldoutBars = n / 10
	gap := 0
	if n >= 200 {
		gap = 2
	} else if n >= 80 {
		gap = 1
	}
	cfg.PurgeBars, cfg.EmbargoBars = gap, gap
	size := n - cfg.HoldoutBars
	train := min(max(20, size*3/5), max(1, size-2*gap-1))
	test := min(max(10, size/6), max(1, size-train-2*gap))
	cfg.MinTrainBars, cfg.TestBars, cfg.StepBars = train, test, max(1, test/2)
	h := min(test, max(5, test/3))
	cfg.PrimaryHorizon = h
	cfg.ReportingHorizons = nil
	for _, v := range []int{max(1, h/2), min(test, 2*h)} {
		if v != h {
			cfg.ReportingHorizons = append(cfg.ReportingHorizons, v)
		}
	}
	return cfg
}

func positiveUnique(values []int) []int {
	seen := make(map[int]bool)
	var out []int
	for _, v := range values {
		if v <= 0 || v > math.MaxInt32 {
			panic("预测周期与排名必须为正整数")
		}
		if !seen[v] {
			out = append(out, v)
			seen[v] = true
		}
	}
	return out
}

func (c WalkForwardConfig) normalized() WalkForwardConfig {
	for _, v := range []int{c.MinTrainBars, c.TestBars, c.StepBars, c.PrimaryHorizon, c.OptimizationTopK} {
		if v <= 0 || v > math.MaxInt32 {
			panic("训练、测试、步长、预测周期与优化排名必须为正整数")
		}
	}
	for _, v := range []int{c.PurgeBars, c.EmbargoBars, c.HoldoutBars} {
		if v < 0 || v > math.MaxInt32 {
			panic("清除期、隔离期与保留集长度无效")
		}
	}
	c.ReportingHorizons = positiveUnique(c.ReportingHorizons)
	c.ReportingTopKs = positiveUnique(c.ReportingTopKs)
	return c
}

func (c WalkForwardConfig) AllHorizons() []int {
	return positiveUnique(append([]int{c.PrimaryHorizon}, c.ReportingHorizons...))
}
func (c WalkForwardConfig) AllTopKs() []int {
	return positiveUnique(append([]int{c.OptimizationTopK}, c.ReportingTopKs...))
}

// ConfigHash 使用方括号逗号分隔的列表格式和原有字段顺序，便于核对实验清单。
func (c WalkForwardConfig) ConfigHash() string {
	c = c.normalized()
	list := func(v []int) string { return strings.ReplaceAll(fmt.Sprint(v), " ", ", ") }
	text := fmt.Sprintf("%d|%d|%d|%d|%d|%d|%d|%s|%d|%s|%d", c.MinTrainBars, c.TestBars, c.StepBars, c.PurgeBars, c.EmbargoBars, c.HoldoutBars, c.PrimaryHorizon, list(c.ReportingHorizons), c.OptimizationTopK, list(c.ReportingTopKs), c.Seed)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
}

// WalkForwardSplit 的训练和测试区间均包含左右端点。
type WalkForwardSplit struct {
	ID                                       string
	TrainStart, TrainEnd, TestStart, TestEnd int
	PurgeBars, EmbargoBars                   int
	Holdout                                  bool
}

func (f WalkForwardSplit) TrainBarCount() int { return f.TrainEnd - f.TrainStart + 1 }
func (f WalkForwardSplit) TestBarCount() int  { return f.TestEnd - f.TestStart + 1 }

func (s *Series) WalkForwardSplits(c WalkForwardConfig) []WalkForwardSplit {
	c = c.normalized()
	end := s.Len() - 1 - c.HoldoutBars
	if end <= 0 {
		return nil
	}
	gap := c.PurgeBars + c.EmbargoBars
	var folds []WalkForwardSplit
	add := func(id string, start, last int, holdout bool) {
		folds = append(folds, WalkForwardSplit{id, 0, start - gap - 1, start, last, c.PurgeBars, c.EmbargoBars, holdout})
	}
	for i := c.MinTrainBars + gap; i <= end; i += c.StepBars {
		add("fold-"+strconv.Itoa(len(folds)+1), i, min(i+c.TestBars-1, end), false)
	}
	if c.HoldoutBars > 0 && end+1-gap >= c.MinTrainBars {
		add("holdout", end+1, s.Len()-1, true)
	}
	return folds
}
