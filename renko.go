package ta

import "github.com/biuware/ta4go/num"

// RenkoState 表示经过当前价格后的最后砖块收盘价和连续同向砖数。
type RenkoState struct {
	LastBrickClose                 num.Num
	ConsecutiveUp, ConsecutiveDown int
}

func advanceRenko(state RenkoState, price, pointSize num.Num) RenkoState {
	lastClose, up, down := state.LastBrickClose, state.ConsecutiveUp, state.ConsecutiveDown
	nextUp := lastClose.Add(pointSize)
	for atMost(nextUp, price) {
		lastClose = nextUp
		up++
		down = 0
		nextUp = lastClose.Add(pointSize)
	}
	nextDown := lastClose.Sub(pointSize)
	for atMost(price, nextDown) {
		lastClose = nextDown
		down++
		up = 0
		nextDown = lastClose.Sub(pointSize)
	}
	if lastClose.Equal(state.LastBrickClose) && up == state.ConsecutiveUp && down == state.ConsecutiveDown {
		return state
	}
	return RenkoState{LastBrickClose: lastClose, ConsecutiveUp: up, ConsecutiveDown: down}
}

func renkoStates(x Indicator, pointSize float64) Values[RenkoState] {
	if pointSize <= 0 {
		panic("Renko 每块点数必须为正")
	}
	states := make([]RenkoState, x.series.Len())
	if len(states) == 0 {
		return Values[RenkoState]{series: x.series, values: states, unstable: 1}
	}
	point := prototypeNumber(x.series.Bar(0).Close.FromFloat(0), pointSize)
	current := RenkoState{LastBrickClose: x.Value(0)}
	states[0] = current
	for i := 1; i < len(states); i++ {
		current = advanceRenko(current, x.Value(i), point)
		states[i] = current
	}
	return Values[RenkoState]{series: x.series, values: states, unstable: 1}
}

// RenkoStates 返回逐根砖块状态。该状态与是否达到指定连续砖数无关。
func (x Indicator) RenkoStates(pointSize float64) Values[RenkoState] {
	return renkoStates(x, pointSize)
}

// RenkoUp 报告连续上涨砖数是否达到 brickCount。
func (x Indicator) RenkoUp(pointSize float64, brickCount int) Values[bool] {
	if brickCount < 1 {
		panic("Renko 连续砖数至少为一")
	}
	states := renkoStates(x, pointSize)
	return x.series.MapValues(1, func(i int, _ Bar) bool { return states.Value(i).ConsecutiveUp >= brickCount })
}

func (x Indicator) RenkoDown(pointSize float64, brickCount int) Values[bool] {
	if brickCount < 1 {
		panic("Renko 连续砖数至少为一")
	}
	states := renkoStates(x, pointSize)
	return x.series.MapValues(1, func(i int, _ Bar) bool { return states.Value(i).ConsecutiveDown >= brickCount })
}

func (x Indicator) RenkoX(pointSize float64, brickCount int) Values[bool] {
	if brickCount < 1 {
		panic("Renko 连续砖数至少为一")
	}
	states := renkoStates(x, pointSize)
	return x.series.MapValues(1, func(i int, _ Bar) bool {
		s := states.Value(i)
		return max(s.ConsecutiveUp, s.ConsecutiveDown) >= brickCount
	})
}
