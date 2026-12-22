package ta

import (
	"time"

	"github.com/biuware/ta4go/num"
)

// PivotTimeLevel 指定用于计算枢轴的上一完整周期。BARBASED 改用前一根 K 线。
type PivotTimeLevel uint8

const (
	PivotBarBased PivotTimeLevel = iota
	PivotDay
	PivotWeek
	PivotMonth
	PivotYear
)

// PivotLevel 标识标准枢轴支撑位和阻力位。
type PivotLevel uint8

const (
	Resistance3 PivotLevel = iota
	Resistance2
	Resistance1
	Support1
	Support2
	Support3
)

// FibonacciDirection 选择在枢轴上方加入或下方减去斐波那契幅度。
type FibonacciDirection uint8

const (
	FibonacciSupport FibonacciDirection = iota
	FibonacciResistance
)

// DeMarkLevel 标识 DeMark 阻力或支撑。
type DeMarkLevel uint8

const (
	DeMarkResistance DeMarkLevel = iota
	DeMarkSupport
)

// PivotPointIndicator 保存标准或 DeMark 枢轴点及上一周期 K 线索引。
// 日历周期使用本机时区 time.Local 处理。
type PivotPointIndicator struct {
	series *Series
	level  PivotTimeLevel
	demark bool
	values []num.Num
}

func (s *Series) PivotPoints(level PivotTimeLevel) *PivotPointIndicator {
	if level > PivotYear {
		panic("枢轴周期级别无效")
	}
	p := &PivotPointIndicator{series: s, level: level, values: make([]num.Num, s.Len())}
	for i := range p.values {
		p.values[i] = p.standardValue(p.PreviousBars(i))
	}
	return p
}

func (s *Series) DeMarkPivotPoints(level PivotTimeLevel) *PivotPointIndicator {
	if level > PivotYear {
		panic("枢轴周期级别无效")
	}
	p := &PivotPointIndicator{series: s, level: level, demark: true, values: make([]num.Num, s.Len())}
	for i := range p.values {
		p.values[i] = p.demarkValue(p.PreviousBars(i))
	}
	return p
}

func (p *PivotPointIndicator) Value(i int) num.Num { return p.values[i] }
func (p *PivotPointIndicator) UnstableBars() int   { return 0 }
func (p *PivotPointIndicator) Indicator() Indicator {
	result := Indicator{series: p.series, values: p.values, unstable: 0}
	typeName := "PivotPointIndicator"
	parameters := []ComponentParameter{{"three", "3"}, {"timeLevel", pivotTimeLevelName(p.level)}}
	if p.demark {
		typeName = "DeMarkPivotPointIndicator"
		parameters = []ComponentParameter{{"two", "2"}, {"four", "4"}, {"timeLevel", pivotTimeLevelName(p.level)}}
	}
	return indicatorWithOrderedDescriptor(result, typeName, parameters)
}

func pivotTimeLevelName(level PivotTimeLevel) string {
	switch level {
	case PivotDay:
		return "DAY"
	case PivotWeek:
		return "WEEK"
	case PivotMonth:
		return "MONTH"
	case PivotYear:
		return "YEAR"
	default:
		return "BARBASED"
	}
}

func pivotLevelName(level PivotLevel) string {
	switch level {
	case Resistance3:
		return "RESISTANCE_3"
	case Resistance2:
		return "RESISTANCE_2"
	case Resistance1:
		return "RESISTANCE_1"
	case Support1:
		return "SUPPORT_1"
	case Support2:
		return "SUPPORT_2"
	default:
		return "SUPPORT_3"
	}
}

func pivotPeriod(bar Bar, level PivotTimeLevel) int {
	t := bar.End.In(time.Local)
	switch level {
	case PivotDay:
		return t.YearDay()
	case PivotWeek:
		_, week := t.ISOWeek()
		return week
	case PivotMonth:
		return int(t.Month())
	default:
		return t.Year()
	}
}

// PreviousBars 按从最近到最早返回参与当前枢轴的上一周期 K 线索引。
func (p *PivotPointIndicator) PreviousBars(index int) []int {
	if p.level == PivotBarBased {
		return []int{max(0, index-1)}
	}
	if index <= 0 || index >= p.series.Len() {
		return nil
	}
	current := p.series.Bar(index)
	position := index
	for position-1 >= 0 && pivotPeriod(p.series.Bar(position-1), p.level) == pivotPeriod(current, p.level) {
		position--
	}
	local := current.End.In(time.Local)
	var previousPeriod int
	switch p.level {
	case PivotDay:
		if position-1 >= 0 {
			previousPeriod = pivotPeriod(p.series.Bar(position-1), p.level)
		} else {
			previousPeriod = local.AddDate(0, 0, -1).YearDay()
		}
	case PivotWeek:
		_, previousPeriod = local.AddDate(0, 0, -7).ISOWeek()
	case PivotMonth:
		previousPeriod = int(local.AddDate(0, -1, 0).Month())
	case PivotYear:
		previousPeriod = local.AddDate(-1, 0, 0).Year()
	}
	var previous []int
	for position-1 >= 0 && pivotPeriod(p.series.Bar(position-1), p.level) == previousPeriod {
		position--
		previous = append(previous, position)
	}
	return previous
}

func pivotHighLow(series *Series, bars []int) (high, low num.Num) {
	first := series.Bar(bars[0])
	high, low = first.High, first.Low
	for _, index := range bars {
		bar := series.Bar(index)
		if high.Less(bar.High) {
			high = bar.High
		}
		if bar.Low.Less(low) {
			low = bar.Low
		}
	}
	return high, low
}

func (p *PivotPointIndicator) standardValue(bars []int) num.Num {
	if len(bars) == 0 {
		return num.NaN()
	}
	closePrice := p.series.Bar(bars[0]).Close
	high, low := pivotHighLow(p.series, bars)
	three := pivotConstant(p.series.Bar(0).Close.FromFloat(0), 3)
	return high.Add(low).Add(closePrice).Div(three)
}

func (p *PivotPointIndicator) demarkValue(bars []int) num.Num {
	if len(bars) == 0 {
		return num.NaN()
	}
	open := p.series.Bar(bars[len(bars)-1]).Open
	closePrice := p.series.Bar(bars[0]).Close
	high, low := pivotHighLow(p.series, bars)
	zero := p.series.Bar(0).Close.FromFloat(0)
	two, four := pivotConstant(zero, 2), pivotConstant(zero, 4)
	var x num.Num
	switch {
	case closePrice.Less(open):
		x = high.Add(two.Mul(low)).Add(closePrice)
	case open.Less(closePrice):
		x = two.Mul(high).Add(low).Add(closePrice)
	default:
		x = high.Add(low).Add(two.Mul(closePrice))
	}
	return x.Div(four)
}

// Standard 返回标准枢轴对应的三档阻力或支撑指标。
func (p *PivotPointIndicator) Standard(level PivotLevel) Indicator {
	if p.demark || level > Support3 {
		panic("标准枢轴级别无效或指标属于 DeMark")
	}
	values := make([]num.Num, p.series.Len())
	if len(values) == 0 {
		return Indicator{series: p.series, values: values}
	}
	two := pivotConstant(p.series.Bar(0).Close.FromFloat(0), 2)
	for i := range values {
		values[i] = num.NaN()
		bars := p.PreviousBars(i)
		if len(bars) == 0 {
			continue
		}
		high, low := pivotHighLow(p.series, bars)
		pivot := p.values[i]
		switch level {
		case Resistance3:
			values[i] = high.Add(two.Mul(pivot.Sub(low)))
		case Resistance2:
			values[i] = pivot.Add(high.Sub(low))
		case Resistance1:
			values[i] = two.Mul(pivot).Sub(low)
		case Support1:
			values[i] = two.Mul(pivot).Sub(high)
		case Support2:
			values[i] = pivot.Sub(high.Sub(low))
		case Support3:
			values[i] = low.Sub(two.Mul(high.Sub(pivot)))
		}
	}
	result := Indicator{series: p.series, values: values}
	return indicatorWithOrderedDescriptor(result, "StandardReversalIndicator", []ComponentParameter{
		{"level", pivotLevelName(level)}, {"two", "2"},
	}, p.Indicator().serializationChild())
}

// Fibonacci 返回枢轴加上或减去最高最低价差的指定斐波那契比例。
func (p *PivotPointIndicator) Fibonacci(factor float64, direction FibonacciDirection) Indicator {
	if p.demark || direction > FibonacciResistance {
		panic("斐波那契枢轴需要标准枢轴和有效方向")
	}
	values := make([]num.Num, p.series.Len())
	if p.series.Len() > 0 {
		multiplier := prototypeNumber(p.series.Bar(0).Close.FromFloat(0), factor)
		for i := range values {
			values[i] = num.NaN()
			bars := p.PreviousBars(i)
			if len(bars) == 0 {
				continue
			}
			high, low := pivotHighLow(p.series, bars)
			fibValue := multiplier.Mul(high.Sub(low))
			if direction == FibonacciResistance {
				values[i] = p.values[i].Add(fibValue)
			} else {
				values[i] = p.values[i].Sub(fibValue)
			}
		}
	}
	result := Indicator{series: p.series, values: values}
	directionName := "SUPPORT"
	if direction == FibonacciResistance {
		directionName = "RESISTANCE"
	}
	prototype := num.Int(0)
	if p.series.Len() > 0 {
		prototype = p.series.Bar(0).Close
	}
	return indicatorWithOrderedDescriptor(result, "FibonacciReversalIndicator", []ComponentParameter{
		{"fibReversalTyp", directionName}, {"fibonacciFactor", descriptorNumberText(prototypeNumber(prototype, factor))},
	}, p.Indicator().serializationChild())
}

// DeMarkReversal 返回四倍枢轴折半后减去上一周期最低价或最高价的结果。
func (p *PivotPointIndicator) DeMarkReversal(level DeMarkLevel) Indicator {
	if !p.demark || level > DeMarkSupport {
		panic("DeMark 反转指标需要 DeMark 枢轴和有效层级")
	}
	values := make([]num.Num, p.series.Len())
	if p.series.Len() > 0 {
		zero := p.series.Bar(0).Close.FromFloat(0)
		two, four := pivotConstant(zero, 2), pivotConstant(zero, 4)
		for i := range values {
			values[i] = num.NaN()
			bars := p.PreviousBars(i)
			if len(bars) == 0 {
				continue
			}
			high, low := pivotHighLow(p.series, bars)
			x := p.values[i].Mul(four).Div(two)
			if level == DeMarkSupport {
				values[i] = x.Sub(high)
			} else {
				values[i] = x.Sub(low)
			}
		}
	}
	result := Indicator{series: p.series, values: values}
	levelName := "RESISTANCE"
	if level == DeMarkSupport {
		levelName = "SUPPORT"
	}
	return indicatorWithOrderedDescriptor(result, "DeMarkReversalIndicator", []ComponentParameter{{"level", levelName}}, p.Indicator().serializationChild())
}

func pivotConstant(prototype num.Num, value int) num.Num {
	return prototypeNumber(prototype, float64(value))
}
