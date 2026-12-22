package ta

import (
	"slices"

	"github.com/biuware/ta4go/num"
)

type ElliottSwingCompressor struct {
	minimumAmplitude *num.Num
	minimumLength    int
}

func NewElliottSwingCompressor() *ElliottSwingCompressor { return &ElliottSwingCompressor{} }
func NewElliottSwingCompressorWithMinimum(amplitude num.Num, minimumBars int) (*ElliottSwingCompressor, error) {
	if minimumBars < 0 {
		return nil, elliottError("Elliott 压缩最小根数不能为负")
	}
	return &ElliottSwingCompressor{minimumAmplitude: &amplitude, minimumLength: minimumBars}, nil
}
func NewElliottSwingCompressorPercentage(indicator Indicator, percentage float64, minBars int) (*ElliottSwingCompressor, error) {
	if indicator.series == nil {
		return nil, elliottError("Elliott 压缩需要指标来源")
	}
	if percentage <= 0 || percentage > 1 {
		return nil, elliottError("Elliott 压缩百分比必须在 (0,1] 内")
	}
	if minBars < 0 {
		return nil, elliottError("Elliott 压缩最小根数不能为负")
	}
	if indicator.series.Len() == 0 {
		return nil, elliottError("Elliott 压缩不能使用空行情")
	}
	current := indicator.Value(indicator.series.Len() - 1)
	minimum := current.Mul(prototypeNumber(current, percentage))
	return &ElliottSwingCompressor{minimumAmplitude: &minimum, minimumLength: minBars}, nil
}
func NewSeriesElliottSwingCompressor(s *Series) (*ElliottSwingCompressor, error) {
	if s == nil || s.Len() == 0 {
		return nil, elliottError("Elliott 压缩不能使用空行情")
	}
	return NewElliottSwingCompressorPercentage(s.Close(), .01, 2)
}

type elliottError string

func (e elliottError) Error() string { return string(e) }
func (c *ElliottSwingCompressor) Compress(swings []ElliottSwing) []ElliottSwing {
	filtered := make([]ElliottSwing, 0, len(swings))
	for _, s := range swings {
		amplitude := s.Amplitude()
		if c.minimumAmplitude != nil && amplitude.Less(*c.minimumAmplitude) {
			continue
		}
		if c.minimumLength > 0 && s.Length() < c.minimumLength {
			continue
		}
		filtered = append(filtered, s)
	}
	if len(filtered) == 0 {
		return []ElliottSwing{}
	}
	if len(filtered) == 1 {
		return slices.Clone(filtered)
	}
	collapsed := make([]ElliottSwing, 0, len(filtered))
	current := filtered[0]
	for _, candidate := range filtered[1:] {
		if current.IsRising() == candidate.IsRising() {
			current = mergeElliottSwing(current, candidate)
			continue
		}
		collapsed = append(collapsed, current)
		current = candidate
	}
	return append(collapsed, current)
}
func mergeElliottSwing(current, candidate ElliottSwing) ElliottSwing {
	if current.IsRising() {
		if !candidate.ToPrice.Less(current.ToPrice) {
			return ElliottSwing{current.FromIndex, candidate.ToIndex, current.FromPrice, candidate.ToPrice, current.Degree}
		}
		return current
	}
	if !current.ToPrice.Less(candidate.ToPrice) {
		return ElliottSwing{current.FromIndex, candidate.ToIndex, current.FromPrice, candidate.ToPrice, current.Degree}
	}
	return current
}
