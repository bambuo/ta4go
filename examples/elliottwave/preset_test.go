package elliottwave_test

import (
	"bytes"
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/elliottwave"
	"github.com/biuware/ta4go/num"
)

func TestPresetDemoRouting(t *testing.T) {
	fixedEnd := time.Date(2026, 2, 25, 0, 0, 0, 0, time.UTC)
	expectedStart := fixedEnd.Add(-1825 * 24 * time.Hour)
	withoutDegree := elliottwave.BuildLiveSuiteArgs("Coinbase", "BTC-USD", "PT1D", 1825, fixedEnd, nil)
	wantWithoutDegree := []string{"Coinbase", "BTC-USD", "PT1D",
		strconv.FormatInt(expectedStart.Unix(), 10), strconv.FormatInt(fixedEnd.Unix(), 10)}
	if !reflect.DeepEqual(withoutDegree, wantWithoutDegree) {
		t.Fatalf("自动级别参数为 %#v，期望 %#v", withoutDegree, wantWithoutDegree)
	}
	degree := ta.ElliottPrimary
	withDegree := elliottwave.BuildLiveSuiteArgs("YahooFinance", "AAPL", "PT1D", 1825, fixedEnd, &degree)
	wantWithDegree := []string{"YahooFinance", "AAPL", "PT1D", "PRIMARY",
		strconv.FormatInt(expectedStart.Unix(), 10), strconv.FormatInt(fixedEnd.Unix(), 10)}
	if !reflect.DeepEqual(withDegree, wantWithDegree) {
		t.Fatalf("显式级别参数为 %#v，期望 %#v", withDegree, wantWithDegree)
	}
	for _, daily := range []string{"PT1D", "PT24H", " pt24h "} {
		if !elliottwave.ShouldUseDailyMacroPreset(daily) {
			t.Errorf("周期 %q 应路由到日线宏观预设", daily)
		}
	}
	for _, intraday := range []string{"PT4H", "PT1H", ""} {
		if elliottwave.ShouldUseDailyMacroPreset(intraday) {
			t.Errorf("周期 %q 不应路由到日线宏观预设", intraday)
		}
	}
	for _, args := range [][]string{{"--help"}, {"help"}, {"-h"}, {}} {
		var output bytes.Buffer
		if code := elliottwave.RunElliottPresetDemoWith(args, elliottwave.PresetDependencies{Output: &output}); code != 0 {
			t.Errorf("参数 %#v 应返回 0，实际 %d", args, code)
		}
		if output.Len() == 0 {
			t.Errorf("参数 %#v 应输出用法", args)
		}
	}
	for _, args := range [][]string{
		{"unknown"}, {"live", "Coinbase"}, {"live", "Coinbase", "BTC-USD", "PT1D", "zero"},
		{"live", "Coinbase", "BTC-USD", "PT1D", "0"}, {"ossified"}, {"ossified", "unknown"},
		{"live", "Coinbase", "BTC-USD", "PT4H", "30", "INVALID"},
	} {
		var output bytes.Buffer
		if code := elliottwave.RunElliottPresetDemoWith(args, elliottwave.PresetDependencies{Output: &output}); code != 2 {
			t.Errorf("参数 %#v 应返回 2，实际 %d", args, code)
		}
	}
}

func TestPresetDemoDispatchesInjectedRuntimes(t *testing.T) {
	fixedEnd := time.Date(2026, 2, 25, 0, 0, 0, 0, time.UTC)
	var ossifiedID string
	var output bytes.Buffer
	code := elliottwave.RunElliottPresetDemoWith([]string{"ossified", "s&p500"}, elliottwave.PresetDependencies{
		Output: &output,
		RunOssified: func(preset elliottwave.OssifiedPreset) error {
			ossifiedID = preset.ID
			return nil
		},
	})
	if code != 0 || ossifiedID != "SP500" {
		t.Fatalf("固化预设路由结果为代码 %d、标识 %q", code, ossifiedID)
	}

	var gotDataSource, gotTicker, gotInstrument string
	var gotDuration time.Duration
	var gotStart, gotEnd time.Time
	var gotLookback int64
	code = elliottwave.RunElliottPresetDemoWith([]string{"live", "Coinbase", "BTC/USD", "PT1D", "30", "MINOR"}, PresetTestDependencies{
		output: &output, now: fixedEnd,
		onLoad: func(dataSource, ticker string, duration time.Duration, start, end time.Time) (*ta.Series, error) {
			gotDataSource, gotTicker, gotDuration, gotStart, gotEnd = dataSource, ticker, duration, start, end
			return testSeries(t), nil
		},
		onMacro: func(_ *ta.Series, chartDirectory, dataSource, instrument string, lookback int64) error {
			if chartDirectory != "temp/charts" {
				t.Errorf("宏观图表目录为 %s", chartDirectory)
			}
			gotInstrument, gotLookback = instrument, lookback
			return nil
		},
	}.dependencies())
	if code != 0 || gotDataSource != "Coinbase" || gotTicker != "BTC/USD" || gotDuration != 24*time.Hour ||
		!gotStart.Equal(fixedEnd.Add(-30*24*time.Hour)) || !gotEnd.Equal(fixedEnd) ||
		gotInstrument != "BTC-USD" || gotLookback != 30 {
		t.Fatalf("日线宏观路由不一致：代码=%d 来源=%s 代码=%s 周期=%s 起点=%s 终点=%s 品种=%s 回看=%d",
			code, gotDataSource, gotTicker, gotDuration, gotStart, gotEnd, gotInstrument, gotLookback)
	}

	var suiteArgs []string
	code = elliottwave.RunElliottPresetDemoWith([]string{"live", "YahooFinance", "AAPL", "PT4H", "10", "MINOR"}, PresetTestDependencies{
		output: &output, now: fixedEnd,
		onSuite: func(args []string) error {
			suiteArgs = args
			return nil
		},
	}.dependencies())
	wantStart := strconv.FormatInt(fixedEnd.Add(-10*24*time.Hour).Unix(), 10)
	if code != 0 || len(suiteArgs) != 6 || suiteArgs[0] != "YahooFinance" || suiteArgs[1] != "AAPL" ||
		suiteArgs[2] != "PT4H" || suiteArgs[3] != "MINOR" || suiteArgs[4] != wantStart ||
		suiteArgs[5] != strconv.FormatInt(fixedEnd.Unix(), 10) {
		t.Fatalf("非日线套件参数不一致：代码=%d，参数=%#v", code, suiteArgs)
	}

	code = elliottwave.RunElliottPresetDemoWith([]string{"live", "Coinbase", "BTC-USD", "PT1D"}, PresetTestDependencies{
		output: &output, now: fixedEnd,
		onLoad: func(string, string, time.Duration, time.Time, time.Time) (*ta.Series, error) {
			return nil, errors.New("模拟网络失败")
		},
	}.dependencies())
	if code != 1 {
		t.Fatalf("行情加载失败应返回 1，实际 %d", code)
	}
}

type PresetTestDependencies struct {
	output  *bytes.Buffer
	now     time.Time
	onLoad  func(string, string, time.Duration, time.Time, time.Time) (*ta.Series, error)
	onMacro func(*ta.Series, string, string, string, int64) error
	onSuite func([]string) error
}

func (p PresetTestDependencies) dependencies() elliottwave.PresetDependencies {
	d := elliottwave.PresetDependencies{
		Output: p.output,
		Now:    func() time.Time { return p.now },
		RunDailyMacro: func(series *ta.Series, directory, source, instrument string, lookback int64) error {
			if p.onMacro != nil {
				return p.onMacro(series, directory, source, instrument, lookback)
			}
			return nil
		},
		RunSuite: func(args []string) error {
			if p.onSuite != nil {
				return p.onSuite(args)
			}
			return nil
		},
		RunOssified: func(elliottwave.OssifiedPreset) error { return nil },
	}
	if p.onLoad != nil {
		d.LoadSeries = p.onLoad
	}
	return d
}

func testSeries(t *testing.T) *ta.Series {
	t.Helper()
	series, err := ta.NewSeries([]ta.Bar{{End: time.Unix(1, 0).UTC(), Period: 24 * time.Hour, Open: numOne(), High: numOne(), Low: numOne(), Close: numOne(), Volume: numOne()}})
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func numOne() num.Num { return num.Double(1) }

func TestBarSeriesRequestParsingAndDegreeResolution(t *testing.T) {
	now := time.Date(2026, 2, 25, 0, 0, 0, 0, time.UTC)
	startEpoch := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	request, err := elliottwave.ParseBarSeriesRequest([]string{"coinbase", " BTC-USD ", "PT1D", strconv.FormatInt(startEpoch, 10), strconv.FormatInt(now.Unix(), 10)}, now)
	if err != nil || request.DataSource != "Coinbase" || request.Ticker != "BTC-USD" || request.BarDuration != 24*time.Hour ||
		!request.StartTime.Equal(time.Unix(startEpoch, 0).UTC()) || !request.EndTime.Equal(now) {
		t.Fatalf("日周期请求解析错误：%+v，错误 %v", request, err)
	}
	request, err = elliottwave.ParseBarSeriesRequest([]string{"YahooFinance", "AAPL", "PT4H", "minor", strconv.FormatInt(startEpoch, 10)}, now)
	if err != nil || request.BarDuration != 4*time.Hour || !request.EndTime.Equal(now) {
		t.Fatalf("显式级别请求解析错误：%+v，错误 %v", request, err)
	}

	series := testSeries(t)
	if got := elliottwave.ResolveIndicatorSuiteDegree([]string{"Coinbase", "BTC-USD", "PT1D", "minor", "1"}, series); got != ta.ElliottMinor {
		t.Errorf("显式级别应为 MINOR，实际 %s", got)
	}
	if got := elliottwave.ResolveIndicatorSuiteDegree([]string{"Coinbase", "BTC-USD", "PT1D", "bad", "1"}, series); got != ta.ElliottPrimary {
		t.Errorf("无效显式级别应回退 PRIMARY，实际 %s", got)
	}
	if got := elliottwave.ResolveIndicatorSuiteDegree([]string{"Coinbase", "BTC-USD", "PT1D", "1"}, series); got != ta.ElliottMinute {
		t.Errorf("自动级别在单根日线行情上应为 MINUTE，实际 %s", got)
	}

	badCases := [][]string{
		{"Coinbase", "BTC-USD", "PT1D"},
		{"Other", "BTC-USD", "PT1D", "1"},
		{"Coinbase", " ", "PT1D", "1"},
		{"Coinbase", "BTC-USD", "bad", "1"},
		{"Coinbase", "BTC-USD", "PT1D", "-1"},
		{"Coinbase", "BTC-USD", "PT1D", "1", "not-epoch"},
		{"Coinbase", "BTC-USD", "PT1D", "PRIMARY", "-1"},
	}
	for _, args := range badCases {
		if _, err := elliottwave.ParseBarSeriesRequest(args, now); err == nil {
			t.Errorf("无效参数 %#v 应返回错误", args)
		}
	}

	var output bytes.Buffer
	if code := elliottwave.RunIndicatorSuiteCLI(nil, &output); code != 0 {
		t.Fatalf("默认固化套件运行失败：代码=%d 输出=%s", code, output.String())
	}
	if !bytes.Contains(output.Bytes(), []byte(`"degree": "MINOR"`)) {
		t.Errorf("默认套件输出缺少 MINOR 报告：%s", output.String())
	}
}
