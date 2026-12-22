// Package charting 提供与显示框架无关的图形数据与工具逻辑。
package charting

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/biuware/ta4go"
)

// 图像尺寸限制。
const (
	MaxChartDimension = 16_384
	MaxChartPixels    = 50_000_000
)

// ValidateChartImageSize 校验图表图像或面板的尺寸。
func ValidateChartImageSize(width, height int) error {
	if width <= 0 {
		return fmt.Errorf("图像宽度必须为正数")
	}
	if height <= 0 {
		return fmt.Errorf("图像高度必须为正数")
	}
	if width > MaxChartDimension || height > MaxChartDimension {
		return fmt.Errorf("图像尺寸 %dx%d 超过单边上限 %d 像素", width, height, MaxChartDimension)
	}
	if int64(width)*int64(height) > MaxChartPixels {
		return fmt.Errorf("图像尺寸 %dx%d 超过总像素上限 %d", width, height, MaxChartPixels)
	}
	return nil
}

var trailingDotsPattern = regexp.MustCompile(`^\.+|\.+$`)
var whitespacePattern = regexp.MustCompile(`\s+`)

// SanitizeChartPathComponent 清洗文件名成分以保持文件系统兼容，
// 替换路径分隔符等不安全字符，空白转为下划线并去除首尾点号。
func SanitizeChartPathComponent(component string) string {
	if strings.TrimSpace(component) == "" {
		return "unknown"
	}
	component = strings.ReplaceAll(component, ":", "-")
	component = strings.ReplaceAll(component, "/", "_")
	component = strings.ReplaceAll(component, "\\", "_")
	component = strings.ReplaceAll(component, "?", "_")
	component = strings.ReplaceAll(component, "*", "_")
	component = strings.ReplaceAll(component, "<", "(")
	component = strings.ReplaceAll(component, ">", ")")
	component = strings.ReplaceAll(component, "|", "_")
	component = strings.ReplaceAll(component, "\"", "")
	component = strings.TrimSpace(component)
	component = trailingDotsPattern.ReplaceAllString(component, "")
	component = whitespacePattern.ReplaceAllString(component, "_")
	return component
}

// FormatChartDateOnly 以 UTC 日期格式化 K 线结束时间。
func FormatChartDateOnly(end time.Time) string {
	return end.UTC().Format("2006-01-02")
}

// ChartSaveFileName 构建图表保存文件名（不含扩展名）：标题非空时只用清洗后的标题，
// 否则按 <序列名>_<开始日期>_to_<结束日期>_<当前时间> 生成。时间保留调用方时区。
func ChartSaveFileName(seriesName string, series *ta.Series, title string, now time.Time) string {
	if strings.TrimSpace(title) != "" {
		return SanitizeChartPathComponent(title)
	}
	name := SanitizeChartPathComponent(seriesName)
	start, end := "unknown", "unknown"
	if series.Len() > 0 {
		start = FormatChartDateOnly(series.Bar(0).End)
		end = FormatChartDateOnly(series.Bar(series.Len() - 1).End)
	}
	return fmt.Sprintf("%s_%s_to_%s_%s", name, start, end, now.Format("2006-01-02_15-04-05"))
}

// SaveChartPNG 把图表字节保存到运行目录风格的输出目录，
// 文件名按标题优先与自动命名规则生成，扩展名为 .png。
func SaveChartPNG(data []byte, outputDirectory, seriesName string, series *ta.Series, title string,
	width, height int, now time.Time) (string, error) {
	if err := ValidateChartImageSize(width, height); err != nil {
		return "", err
	}
	name := ChartSaveFileName(seriesName, series, title, now)
	if err := os.MkdirAll(outputDirectory, 0o755); err != nil {
		return "", fmt.Errorf("无法创建输出目录 %s：%w", outputDirectory, err)
	}
	path := filepath.Join(outputDirectory, name+".png")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("无法保存图表 %s：%w", path, err)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return path, nil
	}
	return absolute, nil
}
