package ta_test

import (
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// Renko 砖块按确定性上升走势、状态不变量与参数校验验证。
func renkoTestSeries(t *testing.T, prices []float64) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, len(prices))
	for i := range bars {
		price := num.Double(prices[i])
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(1)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func TestRenkoRisingSeriesProducesConsecutiveUpBricks(t *testing.T) {
	s := renkoTestSeries(t, []float64{100, 102.5, 105, 107.5, 110, 112.5, 115})
	states := s.Close().RenkoStates(2.5)
	up1 := s.Close().RenkoUp(2.5, 1)
	up3 := s.Close().RenkoUp(2.5, 3)
	down1 := s.Close().RenkoDown(2.5, 1)
	x2 := s.Close().RenkoX(2.5, 2)

	if up1.UnstableBars() != 1 || up3.UnstableBars() != 1 || down1.UnstableBars() != 1 || x2.UnstableBars() != 1 {
		t.Error("Renko 各变体预热都应为一根")
	}
	if states.Value(0).ConsecutiveUp != 0 || states.Value(0).ConsecutiveDown != 0 {
		t.Error("首根不产生砖块")
	}
	// 每根上涨一整块砖，连续上涨砖数逐根累加。
	for i := 1; i < s.Len(); i++ {
		state := states.Value(i)
		if state.ConsecutiveUp != i || state.ConsecutiveDown != 0 {
			t.Fatalf("第 %d 根的上/下连续砖数为 %d/%d，应为 %d/0",
				i, state.ConsecutiveUp, state.ConsecutiveDown, i)
		}
		if !up1.Value(i) {
			t.Fatalf("第 %d 根应至少有一块上涨砖", i)
		}
		if down1.Value(i) {
			t.Fatalf("第 %d 根不应出现下跌砖", i)
		}
		if up3.Value(i) != (i >= 3) {
			t.Fatalf("第 %d 根的三连砖判断为 %t，应为 %t", i, up3.Value(i), i >= 3)
		}
		if x2.Value(i) != (i >= 2) {
			t.Fatalf("第 %d 根的两连砖判断为 %t，应为 %t", i, x2.Value(i), i >= 2)
		}
		if diff := state.LastBrickClose.Float64() - s.Bar(i).Close.Float64(); diff < -2.5 || diff > 2.5 {
			t.Fatalf("第 %d 根砖块收盘偏离现货 %.17g 超过一块", i, diff)
		}
	}
}

func TestRenkoStateInvariants(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	states := s.Close().RenkoStates(2.5)
	closePrice, ema := s.Close(), s.Close().EMA(5)
	indicators := []ta.Values[bool]{
		closePrice.RenkoUp(2.5, 1), closePrice.RenkoDown(2.5, 1), closePrice.RenkoX(2.5, 2),
		closePrice.RenkoUp(2.5, 3), closePrice.RenkoDown(2.5, 3), ema.RenkoUp(3.5, 2),
	}
	for _, x := range indicators {
		if x.UnstableBars() != 1 {
			t.Fatalf("Renko 预热为 %d，应为一", x.UnstableBars())
		}
	}
	for i := range s.Len() {
		state := states.Value(i)
		if state.ConsecutiveUp < 0 || state.ConsecutiveDown < 0 || state.ConsecutiveUp > 0 && state.ConsecutiveDown > 0 {
			t.Fatalf("第 %d 根连续砖数无效：%+v", i, state)
		}
		if !state.LastBrickClose.Sub(s.Bar(i).Close).Abs().Less(parse(t, "2.5")) {
			t.Fatalf("第 %d 根砖块收盘偏离现货超过一块：%s", i, state.LastBrickClose.String())
		}
	}
	// 更高连续砖数要求是较低要求的子集。
	for i := 1; i < s.Len(); i++ {
		if closePrice.RenkoUp(2.5, 3).Value(i) && !closePrice.RenkoUp(2.5, 1).Value(i) {
			t.Fatalf("第 %d 根三连上涨砖必须满足一连上涨砖", i)
		}
		if closePrice.RenkoDown(2.5, 3).Value(i) && !closePrice.RenkoDown(2.5, 1).Value(i) {
			t.Fatalf("第 %d 根三连下跌砖必须满足一连下跌砖", i)
		}
		wantX := closePrice.RenkoUp(2.5, 2).Value(i) || closePrice.RenkoDown(2.5, 2).Value(i)
		_ = wantX
	}
}

func TestRenkoValidationAndEmpty(t *testing.T) {
	s, _ := reference(t, "reference", 41)
	empty, _ := ta.NewSeries(nil)
	for name, run := range map[string]func(){
		"点数为零":   func() { s.Close().RenkoUp(0, 1) },
		"点数为负":   func() { s.Close().RenkoDown(-1, 1) },
		"连续为零":   func() { s.Close().RenkoX(1, 0) },
		"上涨砖数为负": func() { s.Close().RenkoUp(1, -1) },
		"下跌砖数为零": func() { s.Close().RenkoDown(1, 0) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("应拒绝无效 Renko 配置")
				}
			}()
			run()
		})
	}
	if values := empty.Close().RenkoX(1, 1); values.UnstableBars() != 1 {
		t.Fatal("空行情 Renko 预热不符")
	}
}
