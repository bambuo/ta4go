package ta_test

import (
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

func TestLiveStaticUnifiedAdapter(t *testing.T) {
	_, sourceRows := reference(t, "reference", 41)
	bars := make([]ta.Bar, len(sourceRows)-1)
	for i, row := range sourceRows[1:] {
		bars[i] = ta.Bar{Period: time.Minute, End: time.Unix(int64(60*(i+1)), 0),
			Open: parse(t, row[0]), High: parse(t, row[1]), Low: parse(t, row[2]), Close: parse(t, row[3]), Volume: parse(t, row[4])}
	}
	live := ta.NewLiveSeriesWithPrototype(20, num.Int(0))
	adapters := map[string]func(*ta.Series) ta.Indicator{
		"band": func(s *ta.Series) ta.Indicator {
			result, err := ta.BandIndicator(s.Close(), s.Close().StandardDeviation(3, ta.Population), num.Int(2), ta.UpperBand)
			if err != nil {
				panic(err)
			}
			return result
		},
		"gator":      func(s *ta.Series) ta.Indicator { return ta.NewSeriesGatorOscillator(s, true).Indicator },
		"roofing":    func(s *ta.Series) ta.Indicator { return ta.NewSeriesRoofingFilterIndicator(s).Indicator },
		"smoother":   func(s *ta.Series) ta.Indicator { return s.Close().SuperSmoother(10) },
		"trendscore": func(s *ta.Series) ta.Indicator { return ta.NewSeriesTrendScoreIndicator(s, 5, 10, 3, 5, 7).Value },
		"correntropy": func(s *ta.Series) ta.Indicator {
			result, err := ta.NewCorrentropyKalmanFilterIndicator(s.Close(), s.Constant(parse(t, "0.0003")), s.Constant(parse(t, "0.002")), parse(t, "2.5"))
			if err != nil {
				panic(err)
			}
			return result.Indicator
		},
	}
	checks := map[string]*ta.LiveIndicator{}
	for name, build := range adapters {
		checks[name] = live.Static(build)
	}
	verify := func(label string, absolute int) {
		t.Helper()
		snapshot, window := live.Snapshot()
		if snapshot.Len() == 0 {
			return
		}
		localEnd := absolute - window.Removed
		if localEnd < 0 || localEnd >= snapshot.Len() {
			t.Fatalf("%s 索引 %d 超出窗口", label, absolute)
		}
		prefixBars := make([]ta.Bar, localEnd+1)
		for i := range prefixBars {
			prefixBars[i] = snapshot.Bar(i)
		}
		prefix, err := ta.NewSeries(prefixBars)
		if err != nil {
			t.Fatal(err)
		}
		for name, adapter := range checks {
			want := adapters[name](prefix)
			got := adapter.Value(absolute)
			if !(got.Equal(want.Value(localEnd)) || got.IsNaN() && want.Value(localEnd).IsNaN()) {
				t.Errorf("%s %s 第 %d 根为 %s，静态为 %s", label, name, absolute, got, want.Value(localEnd))
			}
			if adapter.UnstableBars() != want.UnstableBars() {
				t.Errorf("%s %s 预热为 %d，静态为 %d", label, name, adapter.UnstableBars(), want.UnstableBars())
			}
		}
	}
	for i := range 12 {
		if _, err := live.Ingest(bars[i]); err != nil {
			t.Fatal(err)
		}
	}
	latest, _ := checks["roofing"].Latest()
	verify("初始追加", latest)
	verify("旧索引", 3)
	if _, err := live.Ingest(bars[12]); err != nil {
		t.Fatal(err)
	}
	latest, _ = checks["roofing"].Latest()
	verify("追加后", latest)
	if err := live.AddPrice(parse(t, "99")); err != nil {
		t.Fatal(err)
	}
	latest, _ = checks["roofing"].Latest()
	verify("价格修订后", latest)
	if _, err := live.Ingest(bars[5]); err != nil {
		t.Fatal(err)
	}
	latest, _ = checks["roofing"].Latest()
	verify("历史替换后", latest)
	for i := 13; i < len(bars); i++ {
		if _, err := live.Ingest(bars[i]); err != nil {
			t.Fatal(err)
		}
	}
	latest, _ = checks["roofing"].Latest()
	verify("淘汰后", latest)
	live.Clear()
	if _, value := checks["roofing"].Latest(); !value.IsNaN() {
		t.Fatal("清空后应返回 NaN")
	}
	if _, err := live.Ingest(bars[0]); err != nil {
		t.Fatal(err)
	}
	latest, _ = checks["band"].Latest()
	verify("重建后", latest)
}
