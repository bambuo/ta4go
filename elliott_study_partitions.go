package ta

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// ElliottStudyPartition 是一个包含首尾日期的锁定命名评估窗口。
type ElliottStudyPartition struct {
	Name       string
	Start, End time.Time
}

// ElliottStudyPartitions 是不可变的有序分区集合及禁止校准日期边界。
type ElliottStudyPartitions struct {
	Entries                   []ElliottStudyPartition
	ForbiddenCalibrationStart time.Time
}

func elliottCivilDate(value time.Time) time.Time {
	utc := value.UTC()
	return time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
}

// NewElliottStudyPartition 验证并规范化单个日期分区。
func NewElliottStudyPartition(name string, start, end time.Time) (ElliottStudyPartition, error) {
	if strings.TrimSpace(name) == "" {
		return ElliottStudyPartition{}, errors.New("分区名称不能为空")
	}
	if start.IsZero() || end.IsZero() {
		return ElliottStudyPartition{}, errors.New("分区起止日期不能为空")
	}
	start, end = elliottCivilDate(start), elliottCivilDate(end)
	if start.After(end) {
		return ElliottStudyPartition{}, errors.New("分区起始日期不能晚于结束日期")
	}
	return ElliottStudyPartition{Name: name, Start: start, End: end}, nil
}

// Contains 判断日期是否位于该分区内。
func (p ElliottStudyPartition) Contains(date time.Time) bool {
	date = elliottCivilDate(date)
	start, end := elliottCivilDate(p.Start), elliottCivilDate(p.End)
	return !date.Before(start) && !date.After(end)
}

// NewElliottStudyPartitions 验证分区有序、不重叠且名称唯一，并设置禁止校准边界。
func NewElliottStudyPartitions(entries []ElliottStudyPartition, forbiddenCalibrationStart time.Time) (ElliottStudyPartitions, error) {
	if len(entries) == 0 {
		return ElliottStudyPartitions{}, errors.New("至少需要一个锁定分区")
	}
	if forbiddenCalibrationStart.IsZero() {
		return ElliottStudyPartitions{}, errors.New("禁止校准起始日期不能为空")
	}
	normalized := make([]ElliottStudyPartition, len(entries))
	names := map[string]bool{}
	for index, entry := range entries {
		item, err := NewElliottStudyPartition(entry.Name, entry.Start, entry.End)
		if err != nil {
			return ElliottStudyPartitions{}, err
		}
		if names[item.Name] {
			return ElliottStudyPartitions{}, fmt.Errorf("分区名称重复：%s", item.Name)
		}
		names[item.Name] = true
		if index > 0 && !normalized[index-1].End.Before(item.Start) {
			return ElliottStudyPartitions{}, errors.New("分区必须有序且不得重叠")
		}
		normalized[index] = item
	}
	return ElliottStudyPartitions{Entries: slices.Clone(normalized), ForbiddenCalibrationStart: elliottCivilDate(forbiddenCalibrationStart)}, nil
}

// DefaultElliottStudyPartitions 返回锁定的默认研究分区。
func DefaultElliottStudyPartitions() ElliottStudyPartitions {
	partitions, err := NewElliottStudyPartitions([]ElliottStudyPartition{
		{Name: "calibration", Start: time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2019, 12, 31, 0, 0, 0, 0, time.UTC)},
		{Name: "validation", Start: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2023, 6, 15, 0, 0, 0, 0, time.UTC)},
		{Name: "holdout", Start: time.Date(2023, 6, 16, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 3, 6, 0, 0, 0, 0, time.UTC)},
	}, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		panic(err)
	}
	return partitions
}

func (p ElliottStudyPartitions) Validate() error {
	_, err := NewElliottStudyPartitions(p.Entries, p.ForbiddenCalibrationStart)
	return err
}

func (p ElliottStudyPartitions) byName(name string) (ElliottStudyPartition, error) {
	for _, entry := range p.Entries {
		if entry.Name == name {
			return entry, nil
		}
	}
	return ElliottStudyPartition{}, fmt.Errorf("缺少锁定分区：%s", name)
}

// Calibration 返回校准分区。
func (p ElliottStudyPartitions) Calibration() (ElliottStudyPartition, error) {
	return p.byName("calibration")
}

// Validation 返回验证分区。
func (p ElliottStudyPartitions) Validation() (ElliottStudyPartition, error) {
	return p.byName("validation")
}

// Holdout 返回留出分区。
func (p ElliottStudyPartitions) Holdout() (ElliottStudyPartition, error) { return p.byName("holdout") }

// AssertCalibrationConfiguration 检查校准分区是否在禁止日期前结束。
func (p ElliottStudyPartitions) AssertCalibrationConfiguration() error {
	if err := p.Validate(); err != nil {
		return err
	}
	calibration, err := p.Calibration()
	if err != nil {
		return err
	}
	if !calibration.End.Before(elliottCivilDate(p.ForbiddenCalibrationStart)) {
		return fmt.Errorf("校准分区触及禁止日期 %s", p.ForbiddenCalibrationStart.Format("2006-01-02"))
	}
	return nil
}

// AssertCalibrationDateAllowed 拒绝对位于或晚于禁止边界的校准观测。
func (p ElliottStudyPartitions) AssertCalibrationDateAllowed(date time.Time) error {
	for _, entry := range p.Entries {
		if entry.Contains(date) && entry.Name == "calibration" && !elliottCivilDate(date).Before(elliottCivilDate(p.ForbiddenCalibrationStart)) {
			return fmt.Errorf("校准观测触及禁止日期 %s（起点 %s）", elliottCivilDate(date).Format("2006-01-02"), elliottCivilDate(p.ForbiddenCalibrationStart).Format("2006-01-02"))
		}
	}
	return nil
}

func elliottBarDate(series *Series, index int) time.Time {
	bar := series.Bar(index)
	return elliottCivilDate(bar.End.Add(-bar.Period))
}

func elliottStudyPartitionIndex(series *Series, index int, partitions ElliottStudyPartitions) int {
	date := elliottBarDate(series, index)
	for partitionIndex, entry := range partitions.Entries {
		if entry.Contains(date) {
			return partitionIndex
		}
	}
	return -1
}
