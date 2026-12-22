package ta

import (
	"cmp"
	"math"
	"slices"
	"time"

	"github.com/biuware/ta4go/num"
)

type ElliottDegree uint8

const (
	ElliottGrandSupercycle ElliottDegree = iota
	ElliottSupercycle
	ElliottCycle
	ElliottPrimary
	ElliottIntermediate
	ElliottMinor
	ElliottMinute
	ElliottMinuette
	ElliottSubMinuette
)

type ElliottRecommendedHistory struct{ MinDays, MaxDays float64 }

// String 返回级别的名称，如 "GRAND_SUPERCYCLE"。
func (d ElliottDegree) String() string {
	switch d {
	case ElliottGrandSupercycle:
		return "GRAND_SUPERCYCLE"
	case ElliottSupercycle:
		return "SUPER_CYCLE"
	case ElliottCycle:
		return "CYCLE"
	case ElliottPrimary:
		return "PRIMARY"
	case ElliottIntermediate:
		return "INTERMEDIATE"
	case ElliottMinor:
		return "MINOR"
	case ElliottMinute:
		return "MINUTE"
	case ElliottMinuette:
		return "MINUETTE"
	case ElliottSubMinuette:
		return "SUB_MINUETTE"
	default:
		return "UNKNOWN"
	}
}

func (h ElliottRecommendedHistory) HasMax() bool { return h.MaxDays > 0 }

var elliottRecommendedDays = [...]ElliottRecommendedHistory{{20000, 0}, {7000, 20000}, {1000, 7000}, {400, 1000}, {180, 400}, {60, 180}, {30, 90}, {7, 30}, {2, 7}}

func (d ElliottDegree) validate() {
	if d > ElliottSubMinuette {
		panic("Elliott 级别无效")
	}
}
func (d ElliottDegree) RecommendedHistory() ElliottRecommendedHistory {
	d.validate()
	return elliottRecommendedDays[d]
}
func (d ElliottDegree) HigherDegree() ElliottDegree {
	if d == 0 {
		return d
	}
	return d - 1
}
func (d ElliottDegree) LowerDegree() ElliottDegree {
	if d == ElliottSubMinuette {
		return d
	}
	return d + 1
}
func (d ElliottDegree) IsHigherOrEqual(other ElliottDegree) bool { return d <= other }
func (d ElliottDegree) IsLowerOrEqual(other ElliottDegree) bool  { return d >= other }

func elliottTotalDays(duration time.Duration, count int) float64 {
	days := float64(duration.Milliseconds()) / 86400000.0
	return float64(days * float64(count))
}
func elliottScoreForDays(r ElliottRecommendedHistory, total float64) float64 {
	if total < r.MinDays {
		return total / r.MinDays
	}
	if r.MaxDays > 0 && total > r.MaxDays {
		return r.MaxDays / total
	}
	return 1
}
func elliottMidpointDistance(r ElliottRecommendedHistory, total float64) float64 {
	if total < r.MinDays {
		return r.MinDays - total
	}
	if r.MaxDays <= 0 {
		return 0
	}
	if total > r.MaxDays {
		return total - r.MaxDays
	}
	return math.Abs(total - (r.MinDays+r.MaxDays)/2)
}
func (d ElliottDegree) HistoryFitScore(barDuration time.Duration, barCount int) float64 {
	if barCount <= 0 || barDuration <= 0 {
		panic("Elliott 历史评分需要正周期与正 K 线数量")
	}
	return elliottScoreForDays(d.RecommendedHistory(), elliottTotalDays(barDuration, barCount))
}
func minimumElliottDegree(duration time.Duration) ElliottDegree {
	if duration >= 7*24*time.Hour {
		return ElliottIntermediate
	}
	if duration >= 24*time.Hour {
		return ElliottMinute
	}
	if duration >= time.Hour || duration > 15*time.Minute {
		return ElliottMinuette
	}
	return ElliottSubMinuette
}
func RecommendedElliottDegrees(duration time.Duration, barCount int) []ElliottDegree {
	if barCount <= 0 || duration <= 0 {
		panic("Elliott 推荐需要正周期与正 K 线数量")
	}
	total := elliottTotalDays(duration, barCount)
	minimum := minimumElliottDegree(duration)
	type rec struct {
		degree          ElliottDegree
		score, distance float64
	}
	var recommendations []rec
	for degree := ElliottGrandSupercycle; degree <= ElliottSubMinuette; degree++ {
		if !degree.IsHigherOrEqual(minimum) {
			continue
		}
		r := elliottRecommendedDays[degree]
		recommendations = append(recommendations, rec{degree, elliottScoreForDays(r, total), elliottMidpointDistance(r, total)})
	}
	slices.SortFunc(recommendations, func(a, b rec) int {
		if c := cmp.Compare(b.score, a.score); c != 0 {
			return c
		}
		if c := cmp.Compare(a.distance, b.distance); c != 0 {
			return c
		}
		return cmp.Compare(a.degree, b.degree)
	})
	var filtered []ElliottDegree
	for _, r := range recommendations {
		if r.score >= .5 {
			filtered = append(filtered, r.degree)
		}
	}
	if len(filtered) > 0 {
		return filtered
	}
	if len(recommendations) == 0 {
		return nil
	}
	return []ElliottDegree{recommendations[0].degree}
}

type ElliottPhase uint8

const (
	ElliottNone ElliottPhase = iota
	ElliottWave1
	ElliottWave2
	ElliottWave3
	ElliottWave4
	ElliottWave5
	ElliottCorrectiveA
	ElliottCorrectiveB
	ElliottCorrectiveC
)

func (p ElliottPhase) ImpulseIndex() int {
	if p >= ElliottWave1 && p <= ElliottWave5 {
		return int(p)
	}
	return 0
}
func (p ElliottPhase) CorrectiveIndex() int {
	if p >= ElliottCorrectiveA && p <= ElliottCorrectiveC {
		return int(p-ElliottCorrectiveA) + 1
	}
	return 0
}
func (p ElliottPhase) IsImpulse() bool          { return p.ImpulseIndex() > 0 }
func (p ElliottPhase) IsCorrective() bool       { return p.CorrectiveIndex() > 0 }
func (p ElliottPhase) CompletesStructure() bool { return p == ElliottWave5 || p == ElliottCorrectiveC }

// String 返回阶段的名称，如 "NONE"。
func (p ElliottPhase) String() string {
	switch p {
	case ElliottNone:
		return "NONE"
	case ElliottWave1:
		return "WAVE1"
	case ElliottWave2:
		return "WAVE2"
	case ElliottWave3:
		return "WAVE3"
	case ElliottWave4:
		return "WAVE4"
	case ElliottWave5:
		return "WAVE5"
	case ElliottCorrectiveA:
		return "CORRECTIVE_A"
	case ElliottCorrectiveB:
		return "CORRECTIVE_B"
	case ElliottCorrectiveC:
		return "CORRECTIVE_C"
	default:
		return "UNKNOWN"
	}
}

type ElliottSwing struct {
	FromIndex, ToIndex int
	FromPrice, ToPrice num.Num
	Degree             ElliottDegree
}

func NewElliottSwing(from, to int, fromPrice, toPrice num.Num, degree ElliottDegree) (ElliottSwing, error) {
	if from < 0 || to < 0 {
		return ElliottSwing{}, &elliottValidationError{"Elliott 摆动索引不能为负"}
	}
	if from == to {
		return ElliottSwing{}, &elliottValidationError{"Elliott 摆动起止索引不能相同"}
	}
	if fromPrice.IsNaN() || toPrice.IsNaN() {
		return ElliottSwing{}, &elliottValidationError{"Elliott 摆动价格不能为 NaN"}
	}
	degree.validate()
	return ElliottSwing{from, to, fromPrice, toPrice, degree}, nil
}

type elliottValidationError struct{ message string }

func (e *elliottValidationError) Error() string { return e.message }
func (s ElliottSwing) IsRising() bool           { return !s.ToPrice.Less(s.FromPrice) }
func (s ElliottSwing) Amplitude() num.Num       { return s.ToPrice.Sub(s.FromPrice).Abs() }
func (s ElliottSwing) Length() int              { return absInt(s.ToIndex - s.FromIndex) }

type ElliottRatioType uint8

const (
	ElliottRetracement ElliottRatioType = iota
	ElliottExtension
	ElliottRatioNone
)

type ElliottRatio struct {
	Value num.Num
	Type  ElliottRatioType
}

func (r ElliottRatio) IsValid() bool { return r.Type != ElliottRatioNone && finiteNumber(r.Value) }

type ElliottSwingMetadata struct {
	swings          []ElliottSwing
	valid           bool
	highest, lowest num.Num
}

func NewElliottSwingMetadata(swings []ElliottSwing, prototype num.Num) ElliottSwingMetadata {
	zero := prototype.FromFloat(0)
	if len(swings) == 0 {
		return ElliottSwingMetadata{swings: []ElliottSwing{}, valid: true, highest: zero, lowest: zero}
	}
	valid := true
	highest, lowest := num.NaN(), num.NaN()
	for _, s := range swings {
		if !finiteNumber(s.FromPrice) || !finiteNumber(s.ToPrice) {
			valid = false
			break
		}
		high, low := s.FromPrice, s.ToPrice
		if high.Less(low) {
			high, low = low, high
		}
		if !finiteNumber(highest) || highest.Less(high) {
			highest = high
		}
		if !finiteNumber(lowest) || low.Less(lowest) {
			lowest = low
		}
	}
	if !valid {
		return ElliottSwingMetadata{swings: []ElliottSwing{}, valid: false, highest: zero, lowest: zero}
	}
	return ElliottSwingMetadata{swings: slices.Clone(swings), valid: true, highest: highest, lowest: lowest}
}
func (m ElliottSwingMetadata) IsValid() bool          { return m.valid }
func (m ElliottSwingMetadata) Size() int              { return len(m.swings) }
func (m ElliottSwingMetadata) IsEmpty() bool          { return len(m.swings) == 0 }
func (m ElliottSwingMetadata) HighestPrice() num.Num  { return m.highest }
func (m ElliottSwingMetadata) LowestPrice() num.Num   { return m.lowest }
func (m ElliottSwingMetadata) Swings() []ElliottSwing { return slices.Clone(m.swings) }
func (m ElliottSwingMetadata) Leading(length int) []ElliottSwing {
	if length <= 0 || len(m.swings) == 0 {
		return []ElliottSwing{}
	}
	return slices.Clone(m.swings[:min(length, len(m.swings))])
}
func (m ElliottSwingMetadata) Trailing(length int) []ElliottSwing {
	if length <= 0 || len(m.swings) == 0 {
		return []ElliottSwing{}
	}
	return slices.Clone(m.swings[max(0, len(m.swings)-length):])
}
func (m ElliottSwingMetadata) SubList(from, to int) []ElliottSwing {
	if len(m.swings) == 0 {
		return []ElliottSwing{}
	}
	from = max(0, min(from, len(m.swings)))
	to = max(from, min(to, len(m.swings)))
	if from == to {
		return []ElliottSwing{}
	}
	return slices.Clone(m.swings[from:to])
}
func (m ElliottSwingMetadata) Swing(index int) ElliottSwing { return m.swings[index] }
