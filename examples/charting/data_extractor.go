package charting

import (
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// FormatChartPrice 按 "#,##0.00###" 格式模式格式化数值：
// 千分位分组，小数保留二至五位，按 HALF_UP 舍入后去掉多余尾零。
func FormatChartPrice(value float64) string {
	rounded := decimal.NewFromFloat(value).Round(5)
	text := rounded.String()
	if !strings.Contains(text, ".") {
		return groupChartDigits(text) + ".00"
	}
	integral, fraction, _ := strings.Cut(text, ".")
	for len(fraction) > 2 && strings.HasSuffix(fraction, "0") {
		fraction = fraction[:len(fraction)-1]
	}
	for len(fraction) < 2 {
		fraction += "0"
	}
	return groupChartDigits(integral) + "." + fraction
}

// groupChartDigits 为整数部分插入千分位分隔符，保留前导符号。
func groupChartDigits(integral string) string {
	negative := strings.HasPrefix(integral, "-")
	if negative {
		integral = integral[1:]
	}
	grouped := make([]byte, 0, len(integral)+len(integral)/3)
	for index, digit := range []byte(integral) {
		if index > 0 && (len(integral)-index)%3 == 0 {
			grouped = append(grouped, ',')
		}
		grouped = append(grouped, digit)
	}
	if negative {
		return "-" + string(grouped)
	}
	return string(grouped)
}

// FormatChartTimestamp 按图表工具提示的时间格式渲染毫秒时间戳。
func FormatChartTimestamp(millis int64, location *time.Location) string {
	return time.UnixMilli(millis).In(location).Format("2006-01-02 15:04:05")
}

// FormatOHLCTooltip 生成 OHLC 数据点的悬停文本。
func FormatOHLCTooltip(millis int64, open, high, low, close, volume float64, location *time.Location) string {
	return fmt.Sprintf("Date: %s | O: %s | H: %s | L: %s | C: %s | V: %s",
		FormatChartTimestamp(millis, location), FormatChartPrice(open), FormatChartPrice(high),
		FormatChartPrice(low), FormatChartPrice(close), FormatChartPrice(volume))
}

// FormatXYTooltip 生成以时间为横轴的数值数据点悬停文本。
func FormatXYTooltip(millis int64, value float64, location *time.Location) string {
	return fmt.Sprintf("Date: %s | Value: %s", FormatChartTimestamp(millis, location), FormatChartPrice(value))
}

// FormatNamedSeriesTooltip 生成命名时间序列数据点的悬停文本，
// period 由调用方按其时间轴粒度提供。
func FormatNamedSeriesTooltip(seriesName, period string, value float64) string {
	return fmt.Sprintf("%s: %s | Value: %s", seriesName, period, FormatChartPrice(value))
}
