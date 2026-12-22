package charting_test

import (
	"encoding/csv"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/examples/charting"
	"github.com/biuware/ta4go/num"
)

func loadVariedSeries(t *testing.T) *ta.Series {
	t.Helper()
	file, err := os.Open(filepath.Join("..", "..", "testdata", "varied.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	rows, err := csv.NewReader(file).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	bars := make([]ta.Bar, 0, len(rows)-1)
	for _, row := range rows[1:] {
		open, err := num.Parse(row[0])
		if err != nil {
			t.Fatal(err)
		}
		high, _ := num.Parse(row[1])
		low, _ := num.Parse(row[2])
		closePrice, _ := num.Parse(row[3])
		volume, _ := num.Parse(row[4])
		index := len(bars)
		bars = append(bars, ta.Bar{Period: time.Minute, End: time.Unix(int64(index+1)*60, 0),
			Open: open, High: high, Low: low, Close: closePrice, Volume: volume})
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func expectNumClose(t *testing.T, label string, want, got num.Num, tolerance float64) {
	t.Helper()
	if want.IsNaN() || got.IsNaN() {
		if want.IsNaN() != got.IsNaN() {
			t.Errorf("%s = %s，期望 %s", label, got, want)
		}
		return
	}
	wantValue, gotValue := want.Float64(), got.Float64()
	if math.Abs(gotValue-wantValue) > tolerance*math.Max(1, math.Abs(wantValue)) {
		t.Errorf("%s = %s，期望 %s（容差 %g）", label, got, want, tolerance)
	}
}

func TestValidateChartImageSize(t *testing.T) {
	tests := []struct {
		name          string
		width, height int
		wantErr       bool
	}{
		{"最小有效尺寸", 1, 1, false},
		{"单边上限内", charting.MaxChartDimension, 100, false},
		{"总像素恰好到上限", 8000, 6250, false},
		{"宽度超过单边上限", charting.MaxChartDimension + 1, 100, true},
		{"高度超过单边上限", 100, charting.MaxChartDimension + 1, true},
		{"总像素超过上限", 8000, 6251, true},
		{"最大单边尺寸也受总像素约束", charting.MaxChartDimension, charting.MaxChartDimension, true},
		{"宽度为零", 0, 100, true},
		{"高度为零", 100, 0, true},
		{"宽度为负", -1, 100, true},
		{"高度为负", 100, -1, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := charting.ValidateChartImageSize(test.width, test.height)
			if (err != nil) != test.wantErr {
				t.Errorf("ValidateChartImageSize(%d, %d) error = %v，wantErr = %v",
					test.width, test.height, err, test.wantErr)
			}
		})
	}
}

func TestSanitizeChartPathComponent(t *testing.T) {
	t.Run("空内容回退", func(t *testing.T) {
		for _, input := range []string{"", "   ", "\t\n"} {
			if got := charting.SanitizeChartPathComponent(input); got != "unknown" {
				t.Errorf("SanitizeChartPathComponent(%q) = %q，期望 unknown", input, got)
			}
		}
	})

	t.Run("替换保留字符并压缩空白", func(t *testing.T) {
		input := "a:b/c\\d?e*f<g>h|i\"j k"
		got := charting.SanitizeChartPathComponent(input)
		const want = "a-b_c_d_e_f(g)h_ij_k"
		if got != want {
			t.Errorf("SanitizeChartPathComponent(%q) = %q，期望 %q", input, got, want)
		}
		if strings.ContainsAny(got, `/\:*?"<>|`) || strings.ContainsAny(got, " \t\n") {
			t.Errorf("清洗结果仍包含路径保留字符或空白：%q", got)
		}
	})

	t.Run("首尾空白和点被移除", func(t *testing.T) {
		if got := charting.SanitizeChartPathComponent("  spaced  name  "); got != "spaced_name" {
			t.Errorf("清洗空白失败：%q", got)
		}
		if got := charting.SanitizeChartPathComponent("..leading..trailing.."); got != "leading..trailing" {
			t.Errorf("清洗首尾点失败：%q", got)
		}
		if got := charting.SanitizeChartPathComponent("..."); got != "" {
			t.Errorf("清洗纯点失败：%q", got)
		}
	})

	t.Run("非空结果幂等", func(t *testing.T) {
		for _, input := range []string{"a:b/c\\d?e*f<g>h|i\"j k", "  spaced  name  ", "..leading..trailing..", "file.name"} {
			once := charting.SanitizeChartPathComponent(input)
			if once == "" {
				continue
			}
			if twice := charting.SanitizeChartPathComponent(once); twice != once {
				t.Errorf("清洗 %q 不幂等：%q -> %q", input, once, twice)
			}
		}
	})
}

func TestChartSaveFileName(t *testing.T) {
	series := loadVariedSeries(t)
	fixedNow := time.Date(2026, 12, 22, 8, 30, 15, 0, time.UTC)
	startDate := charting.FormatChartDateOnly(series.Bar(0).End)
	endDate := charting.FormatChartDateOnly(series.Bar(series.Len() - 1).End)

	auto := charting.ChartSaveFileName("varied", series, "", fixedNow)
	wantAuto := "varied_" + startDate + "_to_" + endDate + "_2026-12-22_08-30-15"
	if auto != wantAuto {
		t.Errorf("自动文件名 = %q，期望 %q", auto, wantAuto)
	}

	if got := charting.ChartSaveFileName("varied", series, "My Chart", fixedNow); got != "My_Chart" {
		t.Errorf("带标题文件名 = %q，期望 My_Chart", got)
	}
	if got := charting.ChartSaveFileName("varied", series, "  Q1: P&L.  ", fixedNow); got != "Q1-_P&L" {
		t.Errorf("标题应清洗后单独作为文件名，实际 %q", got)
	}
	if got := charting.ChartSaveFileName("varied", series, "   ", fixedNow); got != auto {
		t.Errorf("纯空白标题应回退为自动命名，实际 %q", got)
	}
	if got := charting.ChartSaveFileName("A/B", series, "", fixedNow); !strings.HasPrefix(got, "A_B_") {
		t.Errorf("序列名应被清洗，实际 %q", got)
	}

	empty, err := ta.NewSeries(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := charting.ChartSaveFileName("empty", empty, "", fixedNow); got != "empty_unknown_to_unknown_2026-12-22_08-30-15" {
		t.Errorf("空序列自动文件名 = %q", got)
	}

	zonedNow := time.Date(2026, 1, 1, 0, 30, 0, 0, time.FixedZone("UTC+8", 8*3600))
	if got := charting.ChartSaveFileName("varied", series, "", zonedNow); !strings.HasSuffix(got, "_2026-01-01_00-30-00") {
		t.Errorf("调用方时区未被保留：%q", got)
	}

	shifted := time.Date(2026, 1, 1, 1, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	if got := charting.FormatChartDateOnly(shifted); got != "2025-12-31" {
		t.Errorf("日期格式化未转换到 UTC：%q", got)
	}
}

func TestChannelBoundaryIndicator(t *testing.T) {
	series := loadVariedSeries(t)
	closePrice := series.Close()

	t.Run("边界角色标签", func(t *testing.T) {
		for _, test := range []struct {
			boundary charting.Boundary
			want     string
		}{
			{charting.BoundaryUpper, "upper"},
			{charting.BoundaryLower, "lower"},
			{charting.BoundaryMedian, "median"},
		} {
			if got := test.boundary.Label(); got != test.want {
				t.Errorf("Boundary(%d).Label() = %q，期望 %q", test.boundary, got, test.want)
			}
		}
	})

	t.Run("数值指标透传且标签随角色变化", func(t *testing.T) {
		for _, boundary := range []charting.Boundary{charting.BoundaryUpper, charting.BoundaryLower, charting.BoundaryMedian} {
			indicator, err := charting.NewChannelBoundaryIndicator(closePrice, boundary, "")
			if err != nil {
				t.Fatal(err)
			}
			if indicator.Boundary() != boundary {
				t.Errorf("Boundary() = %v，期望 %v", indicator.Boundary(), boundary)
			}
			wantLabel := "ClosePriceIndicator (" + boundary.Label() + ")"
			if indicator.String() != wantLabel {
				t.Errorf("默认标签 = %q，期望 %q", indicator.String(), wantLabel)
			}
			if indicator.Series() != series {
				t.Error("包装指标未保留原始序列")
			}
			for index := 0; index < series.Len(); index++ {
				if got, want := indicator.Value(index), closePrice.Value(index); !got.Equal(want) {
					t.Fatalf("索引 %d 的值 %s 未透传，期望 %s", index, got, want)
				}
			}
		}
	})

	custom, err := charting.NewChannelBoundaryIndicator(closePrice, charting.BoundaryLower, "自定义边界")
	if err != nil {
		t.Fatal(err)
	}
	if custom.String() != "自定义边界" {
		t.Errorf("自定义标签 = %q", custom.String())
	}
	if custom.Boundary() != charting.BoundaryLower {
		t.Errorf("自定义标签不应改变边界角色：%v", custom.Boundary())
	}

	if _, err := charting.NewChannelBoundaryIndicator(ta.Indicator{}, charting.BoundaryUpper, ""); err == nil {
		t.Error("未附加行情序列的指标应被拒绝")
	}
}

func TestElliottChannelBoundaryIndicator(t *testing.T) {
	series := loadVariedSeries(t)
	swing := ta.NewElliottSwingIndicatorWithAllowedEqual(series, 2, 2, 0, ta.ElliottMinute)
	channel := ta.NewElliottChannelIndicator(swing)

	upper := charting.NewElliottChannelBoundaryIndicator(series, channel, charting.BoundaryUpper, "")
	lower := charting.NewElliottChannelBoundaryIndicator(series, channel, charting.BoundaryLower, "")
	median := charting.NewElliottChannelBoundaryIndicator(series, channel, charting.BoundaryMedian, "")

	if upper.Boundary() != charting.BoundaryUpper || lower.Boundary() != charting.BoundaryLower || median.Boundary() != charting.BoundaryMedian {
		t.Error("通道边界角色未保留")
	}
	if upper.String() != "ElliottChannelIndicator (upper)" ||
		lower.String() != "ElliottChannelIndicator (lower)" ||
		median.String() != "ElliottChannelIndicator (median)" {
		t.Errorf("默认通道标签不符：%q / %q / %q", upper.String(), lower.String(), median.String())
	}

	custom := charting.NewElliottChannelBoundaryIndicator(series, channel, charting.BoundaryMedian, "自定义中线")
	if custom.String() != "自定义中线" || custom.Boundary() != charting.BoundaryMedian {
		t.Errorf("自定义中线标签或角色不符：%q / %v", custom.String(), custom.Boundary())
	}

	unstable := upper.UnstableBars()
	if unstable != channel.UnstableBars() || unstable <= 0 || unstable >= series.Len() {
		t.Fatalf("预热长度异常：boundary=%d channel=%d 序列=%d", unstable, channel.UnstableBars(), series.Len())
	}

	stableCount := 0
	for index := 0; index < series.Len(); index++ {
		channelValue := channel.Value(index)
		upperValue, lowerValue, medianValue := upper.Value(index), lower.Value(index), median.Value(index)
		if index < unstable {
			if !upperValue.IsNaN() || !lowerValue.IsNaN() || !medianValue.IsNaN() {
				t.Fatalf("预热索引 %d 应全部为 NaN，得到 %s / %s / %s", index, upperValue, lowerValue, medianValue)
			}
			continue
		}
		if channelValue.Upper.IsNaN() {
			if !upperValue.IsNaN() || !lowerValue.IsNaN() || !medianValue.IsNaN() {
				t.Fatalf("通道为空时边界应同为 NaN，索引 %d: %s / %s / %s", index, upperValue, lowerValue, medianValue)
			}
			continue
		}
		stableCount++
		expectNumClose(t, "upper["+strconv.Itoa(index)+"]", channelValue.Upper, upperValue, 1e-12)
		expectNumClose(t, "lower["+strconv.Itoa(index)+"]", channelValue.Lower, lowerValue, 1e-12)
		expectNumClose(t, "median["+strconv.Itoa(index)+"]", channelValue.Median, medianValue, 1e-12)
		middle := (channelValue.Upper.Float64() + channelValue.Lower.Float64()) / 2
		expectNumClose(t, "median 均值关系["+strconv.Itoa(index)+"]",
			num.Double(middle), channelValue.Median, 1e-12)
	}
	if stableCount == 0 {
		t.Fatal("通道在稳定区间没有任何可用值")
	}
}

func TestAnalysisCriterionIndicator(t *testing.T) {
	series := loadVariedSeries(t)
	closePrice := series.Close()
	fast, slow := closePrice.SMA(3), closePrice.SMA(5)
	strategy := ta.Strategy{Entry: fast.CrossedUp(slow), Exit: fast.CrossedDown(slow)}
	record := series.Run(strategy)
	trades := charting.RecordTrades(record)
	if len(trades) == 0 {
		t.Fatal("测试行情未产生任何成交")
	}
	criterion := ta.NetProfitLossCriterion()

	t.Run("标签规则", func(t *testing.T) {
		for _, test := range []struct {
			name, want string
			series     *ta.Series
		}{
			{"NetProfitLossCriterion", "NetProfitLoss", series},
			{"Sharpe", "Sharpe", series},
			{"", "Criterion", series},
			{"Criterion", "Criterion", series},
			{"MyCriterionCriterion", "MyCriterion", series},
		} {
			indicator := charting.NewAnalysisCriterionIndicator(test.series, criterion, record, test.name)
			if indicator.String() != test.want {
				t.Errorf("名称 %q 的标签 = %q，期望 %q", test.name, indicator.String(), test.want)
			}
			if indicator.UnstableBars() != 0 {
				t.Errorf("名称 %q 的预热长度 = %d，期望 0", test.name, indicator.UnstableBars())
			}
			if indicator.Series() != test.series {
				t.Errorf("名称 %q 未保留行情序列", test.name)
			}
		}
	})

	t.Run("交易展开保持顺序", func(t *testing.T) {
		wantLen := 2*len(record.Closed) + len(record.Lots)
		if len(trades) != wantLen {
			t.Fatalf("展开交易数 = %d，期望 %d", len(trades), wantLen)
		}
		for index, position := range record.Closed {
			if got := trades[2*index]; !sameTrade(got, position.Entry) {
				t.Errorf("已平仓 %d 的开仓成交顺序不符：%+v", index, got)
			}
			if got := trades[2*index+1]; !sameTrade(got, position.Exit) {
				t.Errorf("已平仓 %d 的平仓成交顺序不符：%+v", index, got)
			}
		}
		offset := 2 * len(record.Closed)
		for index, lot := range record.Lots {
			if got := trades[offset+index]; !sameTrade(got, lot) {
				t.Errorf("未平仓批次 %d 顺序不符：%+v", index, got)
			}
		}
	})

	t.Run("只重放截至当前索引的成交", func(t *testing.T) {
		countCriterion := ta.Criterion(func(_ *ta.Series, partial ta.Record) num.Num {
			return num.Int(int64(2*len(partial.Closed) + len(partial.Lots)))
		})
		indicator := charting.NewAnalysisCriterionIndicator(series, countCriterion, record, "累计成交数")
		for index := 0; index < series.Len(); index++ {
			expected := 0
			for _, trade := range trades {
				if trade.Index <= index {
					expected++
				}
			}
			if got := indicator.Value(index); got.Float64() != float64(expected) {
				t.Errorf("索引 %d 的累计成交数 = %s，期望 %d", index, got, expected)
			}
		}
		if got := indicator.Value(series.Len() - 1).Float64(); got != float64(len(trades)) {
			t.Errorf("末索引累计成交数 = %v，期望 %d", got, len(trades))
		}
	})

	t.Run("空交易前缀为零且末值等于完整指标", func(t *testing.T) {
		indicator := charting.NewAnalysisCriterionIndicator(series, criterion, record, "NetProfitLossCriterion")
		firstIndex := series.Len()
		for _, trade := range trades {
			if trade.Index < firstIndex {
				firstIndex = trade.Index
			}
		}
		for index := 0; index < firstIndex; index++ {
			value := indicator.Value(index)
			if value.IsNaN() || value.Float64() != 0 {
				t.Errorf("首笔成交前的索引 %d 指标 = %s，期望 0", index, value)
			}
		}
		expectNumClose(t, "完整记录末值", criterion(series, record), indicator.Value(series.Len()-1), 1e-12)

		rebuilt := charting.NewAnalysisCriterionIndicator(series, criterion, record, "NetProfitLossCriterion")
		for index := 0; index < series.Len(); index++ {
			expectNumClose(t, "重复计算["+strconv.Itoa(index)+"]", indicator.Value(index), rebuilt.Value(index), 1e-12)
		}
	})
}

func TestBarSeriesLabelIndicator(t *testing.T) {
	series := loadVariedSeries(t)
	closePrice := series.Close()

	first := charting.NewBarLabel(5, closePrice.Value(5), "first", charting.LabelAbove)
	second := charting.NewBarLabel(120, closePrice.Value(120), "second", charting.LabelBelow)
	duplicate := charting.NewBarLabel(5, closePrice.Value(5).Mul(num.Double(2)), "duplicate-wins", charting.LabelCenter)
	if first.FontScale != 1 || second.FontScale != 1 || duplicate.FontScale != 1 {
		t.Fatal("默认标注缩放应为 1")
	}

	indicator, err := charting.NewBarSeriesLabelIndicator(series, []charting.BarLabel{second, first, duplicate})
	if err != nil {
		t.Fatal(err)
	}

	labels := indicator.Labels()
	if len(labels) != 3 {
		t.Fatalf("标注数 = %d，期望 3", len(labels))
	}
	wantText := []string{"first", "duplicate-wins", "second"}
	for index, want := range wantText {
		if labels[index].Text != want {
			t.Errorf("第 %d 个标注 = %q，期望 %q", index, labels[index].Text, want)
		}
		if index > 0 && labels[index].BarIndex < labels[index-1].BarIndex {
			t.Errorf("标注未按 K 线索引升序排列：%+v", labels)
		}
	}

	for index := 0; index < series.Len(); index++ {
		value := indicator.Value(index)
		switch index {
		case 5:
			expectNumClose(t, "重复索引取最后标注", duplicate.YValue, value, 0)
		case 120:
			expectNumClose(t, "索引 120 标注", second.YValue, value, 0)
		default:
			if !value.IsNaN() {
				t.Errorf("未标注索引 %d 的值 = %s，期望 NaN", index, value)
			}
		}
	}

	labels[0].Text = "mutated"
	labels[0].YValue = num.Double(-1)
	labels[0].BarIndex = 99
	fresh := indicator.Labels()
	if fresh[0].Text != "first" || fresh[0].BarIndex != 5 || !fresh[0].YValue.Equal(first.YValue) {
		t.Errorf("Labels() 返回值未与内部状态隔离：%+v", fresh[0])
	}
	expectNumClose(t, "修改副本不应影响取值", duplicate.YValue, indicator.Value(5), 0)

	t.Run("空标注集", func(t *testing.T) {
		empty, err := charting.NewBarSeriesLabelIndicator(series, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(empty.Labels()) != 0 {
			t.Errorf("空标注集的标注数 = %d", len(empty.Labels()))
		}
		if !empty.Value(0).IsNaN() {
			t.Errorf("空标注集的取值 %s，期望 NaN", empty.Value(0))
		}
	})

	t.Run("无效标注被拒绝", func(t *testing.T) {
		negative := charting.NewBarLabel(-1, num.Double(0), "x", charting.LabelCenter)
		if _, err := charting.NewBarSeriesLabelIndicator(series, []charting.BarLabel{negative}); err == nil {
			t.Error("负索引标注应被拒绝")
		}
		for _, scale := range []float64{0, -1, math.NaN()} {
			invalid := charting.NewBarLabel(0, num.Double(1), "x", charting.LabelCenter)
			invalid.FontScale = scale
			if _, err := charting.NewBarSeriesLabelIndicator(series, []charting.BarLabel{invalid}); err == nil {
				t.Errorf("FontScale=%v 的标注应被拒绝", scale)
			}
		}
	})
}

func TestChartPriceFormatting(t *testing.T) {
	exact := []struct {
		value float64
		want  string
	}{
		{0, "0.00"},
		{1.5, "1.50"},
		{12.345, "12.345"},
		{1234.5678, "1,234.5678"},
		{-9876.54321, "-9,876.54321"},
		{0.0049999, "0.005"},
		{0.9999999, "1.00"},
		{1e-8, "0.00"},
		{1.2345678998765433e8, "123,456,789.98765"},
	}
	for _, test := range exact {
		if got := charting.FormatChartPrice(test.value); got != test.want {
			t.Errorf("FormatChartPrice(%v) = %q，期望 %q", test.value, got, test.want)
		}
	}

	pattern := regexp.MustCompile(`^-?[0-9]{1,3}(,[0-9]{3})*\.[0-9]{2,5}$`)
	for _, value := range []float64{0, 0.001, 1.5, 12.345, 1234.5678, 1234567.891, -9876.54321, 1e-8} {
		text := charting.FormatChartPrice(value)
		if !pattern.MatchString(text) {
			t.Errorf("FormatChartPrice(%v) = %q，不符合分组和小数位格式", value, text)
		}
		if strings.ContainsAny(text, "eE") {
			t.Errorf("FormatChartPrice(%v) 不应输出科学计数法：%q", value, text)
		}
		parsed, err := strconv.ParseFloat(strings.ReplaceAll(text, ",", ""), 64)
		if err != nil {
			t.Errorf("FormatChartPrice(%v) = %q 无法解析：%v", value, text, err)
			continue
		}
		if math.Abs(parsed-value) > 5.1e-6 {
			t.Errorf("FormatChartPrice(%v) = %q，误差 %g 超过五位小数舍入范围", value, text, parsed-value)
		}
	}
}

func TestChartTimestampFormatting(t *testing.T) {
	utc := time.UTC
	cases := []struct {
		millis int64
		loc    *time.Location
		want   string
	}{
		{0, utc, "1970-01-01 00:00:00"},
		{60000, utc, "1970-01-01 00:01:00"},
		{1698466560000, utc, "2023-10-28 04:16:00"},
		{4102444800000, utc, "2100-01-01 00:00:00"},
		{-3600000, utc, "1969-12-31 23:00:00"},
		{0, time.FixedZone("UTC+8", 8*3600), "1970-01-01 08:00:00"},
	}
	for _, test := range cases {
		if got := charting.FormatChartTimestamp(test.millis, test.loc); got != test.want {
			t.Errorf("FormatChartTimestamp(%d, %s) = %q，期望 %q", test.millis, test.loc, got, test.want)
		}
	}

	for _, millis := range []int64{0, 60000, 1698466560000, 4102444800000, -3600000} {
		text := charting.FormatChartTimestamp(millis, utc)
		parsed, err := time.ParseInLocation("2006-01-02 15:04:05", text, utc)
		if err != nil {
			t.Fatalf("格式化结果 %q 无法按约定布局解析：%v", text, err)
		}
		if got := parsed.UnixMilli(); got != millis {
			t.Errorf("时间戳往返：%d -> %q -> %d", millis, text, got)
		}
	}
}

func TestChartTooltipFormatting(t *testing.T) {
	utc := time.UTC
	ohlc := charting.FormatOHLCTooltip(60000, 1.5, 2.0, 1.0, 1.75, 1234.5, utc)
	const wantOHLC = "Date: 1970-01-01 00:01:00 | O: 1.50 | H: 2.00 | L: 1.00 | C: 1.75 | V: 1,234.50"
	if ohlc != wantOHLC {
		t.Errorf("OHLC tooltip = %q，期望 %q", ohlc, wantOHLC)
	}

	xy := charting.FormatXYTooltip(60000, 1234.5678, utc)
	const wantXY = "Date: 1970-01-01 00:01:00 | Value: 1,234.5678"
	if xy != wantXY {
		t.Errorf("XY tooltip = %q，期望 %q", xy, wantXY)
	}

	named := charting.FormatNamedSeriesTooltip("SMA(3)", "2023-10-28 04:16", 107.6205)
	const wantNamed = "SMA(3): 2023-10-28 04:16 | Value: 107.6205"
	if named != wantNamed {
		t.Errorf("命名序列 tooltip = %q，期望 %q", named, wantNamed)
	}

	shifted := charting.FormatXYTooltip(0, 1.5, time.FixedZone("UTC+8", 8*3600))
	if !strings.HasPrefix(shifted, "Date: 1970-01-01 08:00:00 | Value: 1.50") {
		t.Errorf("tooltip 未使用传入时区：%q", shifted)
	}
}

func sameTrade(a, b ta.Trade) bool {
	return a.Time.Equal(b.Time) &&
		a.Index == b.Index &&
		a.Side == b.Side &&
		a.OrderID == b.OrderID &&
		a.CorrelationID == b.CorrelationID &&
		a.Price.Equal(b.Price) &&
		a.Amount.Equal(b.Amount) &&
		a.Cost.Equal(b.Cost)
}
