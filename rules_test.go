package ta_test

import (
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// 交易规则按布尔代数与组合语义验证：基本比较规则互补、逻辑组合遵循
// 真值表、JustOnce 只触发一次、投票规则按票数、时间规则按已知时间戳。
func ruleTestSeries(t *testing.T) *ta.Series {
	t.Helper()
	bars := make([]ta.Bar, 6)
	prices := []float64{10, 12, 11, 13, 12, 14}
	for i := range bars {
		price := num.Double(prices[i])
		// 周四 00:01 起逐分钟递增。
		end := time.Date(2024, 1, 4, 0, 1+i, 0, 0, time.UTC)
		bars[i] = ta.Bar{End: end, Period: time.Minute,
			Open: price, High: price, Low: price, Close: price, Volume: price.FromFloat(100)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func TestRuleComparisonSemantics(t *testing.T) {
	s := ruleTestSeries(t)
	c := s.Close()
	avg := c.SMA(3)
	over, under, equal := c.Over(avg), c.Under(avg), c.Equal(avg)

	for i := range s.Len() {
		o, u, e := over(i), under(i), equal(i)
		if o && u {
			t.Fatalf("第 %d 根不能同时高于与低于均线", i)
		}
		if o && e || u && e {
			t.Fatalf("第 %d 根相等与严格比较互斥", i)
		}
		if !o && !u && !e {
			t.Fatalf("第 %d 根三种比较必居其一", i)
		}
		if c.OverOrEqual(avg)(i) != (o || e) {
			t.Fatalf("第 %d 根的高于或等于语义错误", i)
		}
		if c.UnderOrEqual(avg)(i) != (u || e) {
			t.Fatalf("第 %d 根的低于或等于语义错误", i)
		}
	}
}

func TestRuleBooleanAlgebra(t *testing.T) {
	s := ruleTestSeries(t)
	fixedTrue := ta.Fixed(0, 1, 2, 3, 4, 5)
	fixedFalse := ta.Fixed()
	varied := s.Close().Over(s.Close().SMA(3))

	for i := range s.Len() {
		a, b := varied(i), fixedTrue(i)
		if varied.And(fixedTrue)(i) != (a && b) {
			t.Fatalf("第 %d 根 And 真值表错误", i)
		}
		if varied.Or(fixedTrue)(i) != (a || b) {
			t.Fatalf("第 %d 根 Or 真值表错误", i)
		}
		if varied.Xor(fixedTrue)(i) != (a != b) {
			t.Fatalf("第 %d 根 Xor 真值表错误", i)
		}
		if varied.Not()(i) != !a {
			t.Fatalf("第 %d 根 Not 真值表错误", i)
		}
		if ta.Boolean(true)(i) != true || ta.Boolean(false)(i) != false {
			t.Fatalf("第 %d 根常量规则错误", i)
		}
		if fixedFalse(i) {
			t.Fatalf("第 %d 根的空固定规则不应触发", i)
		}
	}
}

func TestRuleJustOnceAndVote(t *testing.T) {
	s := ruleTestSeries(t)
	fixed := ta.Fixed(0, 3, 5, 6, 9, 12, 20, 35)
	justOnce := fixed.JustOnce()

	fired := 0
	for i := range 100 {
		if justOnce(i) {
			fired++
		}
	}
	if fired != 1 {
		t.Errorf("JustOnce 触发 %d 次，应为 1 次", fired)
	}

	varied := s.Close().Over(s.Close().SMA(3))
	twoOfThree := ta.Vote(2, varied, ta.Boolean(true), ta.Boolean(true))
	for i := range s.Len() {
		// 两张常量真票加上 varied 本身，票数恒不少于 2。
		if !twoOfThree(i) {
			t.Errorf("第 %d 根的两票投票规则应通过", i)
		}
	}
	twoOfVariedPlusOne := ta.Vote(2, varied, ta.Boolean(true), ta.Boolean(false))
	for i := range s.Len() {
		// 票数为 varied 加一张真票，达到两票当且仅当 varied 为真。
		if want := varied(i); twoOfVariedPlusOne(i) != want {
			t.Errorf("第 %d 根的两票投票规则应退化为 varied 本身", i)
		}
	}
}

func TestRuleExtremesAndPipes(t *testing.T) {
	s := ruleTestSeries(t)
	c := s.Close()
	highest, lowest := c.IsHighest(4), c.IsLowest(4)
	highestSeen, lowestSeen := 0, 0
	for i := range s.Len() {
		if highest(i) {
			highestSeen++
		}
		if lowest(i) {
			lowestSeen++
		}
	}
	if highestSeen == 0 || lowestSeen == 0 {
		t.Error("参照行情上应出现最高与最低标记")
	}

	pipe := c.InPipe(s.Constant(num.Int(13)), s.Constant(num.Int(9)))
	for i := range s.Len() {
		value := c.Value(i).Float64()
		if pipe(i) != (value >= 9 && value <= 13) {
			t.Errorf("第 %d 根的管道规则语义错误", i)
		}
	}
}

func TestRuleTimeSemantics(t *testing.T) {
	s := ruleTestSeries(t)
	date := s.DateTime()
	for i := range s.Len() {
		end := s.Bar(i).End
		if date.Weekday(end.Weekday())(i) != (end.Weekday() == time.Thursday) {
			t.Errorf("第 %d 根的星期规则语义错误", i)
		}
		if date.Hour(end.Hour())(i) != (end.Hour() == 0) {
			t.Errorf("第 %d 根的小时规则语义错误", i)
		}
		_ = end
	}
}
