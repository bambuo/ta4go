package datasources

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/biuware/ta4go"
)

const maxHTTPCacheFilenameBytes = 255

// encodeTickerForCacheFilename 编码符号用于缓存文件名，保留连字符对应的 %2D 转义。
func encodeTickerForCacheFilename(symbol string) string {
	upper := strings.ToUpper(symbol)
	var encoded strings.Builder
	for _, char := range upper {
		if char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || char == '-' {
			encoded.WriteRune(char)
		} else {
			encoded.WriteByte('_')
		}
	}
	return strings.ReplaceAll(encoded.String(), "-", "%2D")
}

// encodeNotesForCacheFilename 保留小写字母、数字、连字符和下划线，其余 UTF-8 字节转义。
func encodeNotesForCacheFilename(notes string, maxLength int) string {
	bytes := []byte(notes)
	encoded := make([]byte, 0, min(len(bytes), maxHTTPCacheFilenameBytes))
	for _, value := range bytes {
		if value >= 'a' && value <= 'z' || value >= '0' && value <= '9' || value == '-' || value == '_' {
			encoded = append(encoded, value)
		} else {
			encoded = append(encoded, '%', "0123456789ABCDEF"[value>>4], "0123456789ABCDEF"[value&0x0f])
		}
		if len(encoded) > maxLength {
			digest := sha256.Sum256(bytes)
			return fmt.Sprintf("%%sha256-%X", digest)
		}
	}
	return string(encoded)
}

// decodeTickerFromCacheFilename 将缓存文件名中的符号字段还原。
func decodeTickerFromCacheFilename(token string) string {
	return strings.ReplaceAll(token, "%2D", "-")
}

// formatISODuration 输出形如 PT1H30M 的 ISO-8601 时长文本（按小时/分/秒计，不含天段）。
func formatISODuration(duration time.Duration) string {
	negative := duration < 0
	if negative {
		duration = -duration
	}
	seconds := int64(duration / time.Second)
	nanos := int64(duration % time.Second)
	hours := seconds / 3600
	minutes := seconds % 3600 / 60
	secs := seconds % 60
	var out strings.Builder
	if negative {
		out.WriteByte('-')
	}
	out.WriteString("PT")
	if hours > 0 {
		fmt.Fprintf(&out, "%dH", hours)
	}
	if minutes > 0 {
		fmt.Fprintf(&out, "%dM", minutes)
	}
	if secs > 0 || nanos > 0 || hours == 0 && minutes == 0 {
		if nanos == 0 {
			fmt.Fprintf(&out, "%dS", secs)
		} else {
			fraction := fmt.Sprintf("%09d", nanos)
			fraction = strings.TrimRight(fraction, "0")
			fmt.Fprintf(&out, "%d.%sS", secs, fraction)
		}
	}
	return out.String()
}

// truncateTimestampForCache 按 UTC 时间将时间戳向下取整到周期边界。
func truncateTimestampForCache(instant time.Time, interval time.Duration) time.Time {
	utc := instant.UTC()
	seconds := int64(interval / time.Second)
	minutes := seconds / 60
	hours := minutes / 60
	days := hours / 24
	switch {
	case days >= 30:
		return time.Date(utc.Year(), utc.Month(), 1, 0, 0, 0, 0, time.UTC)
	case days >= 7:
		daysFromMonday := (int(utc.Weekday()) + 6) % 7
		return time.Date(utc.Year(), utc.Month(), utc.Day()-daysFromMonday, 0, 0, 0, 0, time.UTC)
	case days >= 1:
		return time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
	case hours >= 1:
		hour := int64(utc.Hour()) / hours * hours
		return time.Date(utc.Year(), utc.Month(), utc.Day(), int(hour), 0, 0, 0, time.UTC)
	case minutes >= 1:
		minute := int64(utc.Minute()) / minutes * minutes
		return time.Date(utc.Year(), utc.Month(), utc.Day(), utc.Hour(), int(minute), 0, 0, time.UTC)
	default:
		if seconds <= 0 {
			seconds = 1
		}
		second := int64(utc.Second()) / seconds * seconds
		return time.Date(utc.Year(), utc.Month(), utc.Day(), utc.Hour(), utc.Minute(), int(second), 0, time.UTC)
	}
}

// trimASCIISpace 只去除码点小于等于 U+0020 的首尾字符，
// 不处理 strings.TrimSpace 覆盖的全部 Unicode 空白。
func trimASCIISpace(value string) string {
	return strings.TrimFunc(value, func(char rune) bool { return char <= ' ' })
}

// httpCacheFilePath 生成 HTTP 数据源的缓存文件路径。
func httpCacheFilePath(directory, source, symbol string, start, end time.Time,
	interval time.Duration, notes string) (string, error) {
	truncatedStart := truncateTimestampForCache(start, interval)
	truncatedEnd := truncateTimestampForCache(end, interval)
	sourcePrefix := ""
	if source != "" {
		sourcePrefix = source + "-"
	}
	filenamePrefix := fmt.Sprintf("%s%s-%s-%d-%d", sourcePrefix, encodeTickerForCacheFilename(symbol),
		formatISODuration(interval), truncatedStart.Unix(), truncatedEnd.Unix())
	notesBudget := maxHTTPCacheFilenameBytes - len([]byte(filenamePrefix)) - len("_") - len(".json")
	encodedNotes := ""
	if notes != "" {
		encodedNotes = encodeNotesForCacheFilename(trimASCIISpace(notes), notesBudget)
	}
	filename := filenamePrefix
	if encodedNotes != "" {
		filename += "_" + encodedNotes
	}
	filename += ".json"
	cacheDir, err := filepath.Abs(directory)
	if err != nil {
		return "", err
	}
	cacheDir = filepath.Clean(cacheDir)
	resolved := filepath.Clean(filepath.Join(cacheDir, filename))
	if resolved != cacheDir && !strings.HasPrefix(resolved, cacheDir+string(os.PathSeparator)) {
		return "", errors.New("缓存文件路径超出缓存目录")
	}
	return resolved, nil
}

func readHTTPCache(path string) (string, bool) {
	data, err := os.ReadFile(path)
	return string(data), err == nil
}

func writeHTTPCache(path, body string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(body), 0o644)
}

func isHTTPCacheValid(path string, interval time.Duration, end, now time.Time) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	if end.Before(now.Add(-interval)) {
		return true
	}
	return now.Sub(info.ModTime()) < interval
}

func readValidHTTPCache(path string, interval time.Duration, end, now time.Time) (string, bool) {
	if !isHTTPCacheValid(path, interval, end, now) {
		return "", false
	}
	return readHTTPCache(path)
}

func loadCachedHTTPSeries(loader func(body string) (*ta.Series, error), directory, source, symbol string,
	start, end time.Time, interval time.Duration, notes string, now time.Time) (*ta.Series, string, bool) {
	if directory == "" {
		return nil, "", false
	}
	path, err := httpCacheFilePath(directory, source, symbol, start, end, interval, notes)
	if err == nil {
		if body, ok := readValidHTTPCache(path, interval, end, now); ok {
			if series, loadErr := loader(body); loadErr == nil {
				return series, path, true
			}
		}
	}
	if notes != "" && trimASCIISpace(notes) != "" {
		legacyPath, legacyErr := httpCacheFilePath(directory, source, symbol, start, end, interval, "")
		if legacyErr == nil {
			if body, ok := readValidHTTPCache(legacyPath, interval, end, now); ok {
				if series, loadErr := loader(body); loadErr == nil {
					return series, path, true
				}
			}
		}
	}
	if err != nil {
		return nil, "", false
	}
	return nil, path, false
}

func deleteHTTPCacheFiles(directory, source string, maxAge time.Duration, now time.Time) int {
	if directory == "" {
		return 0
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return 0
	}
	sourcePrefix := ""
	if source != "" {
		sourcePrefix = source + "-"
	}
	cutoff := now.Add(-maxAge)
	deleted := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if sourcePrefix != "" && !strings.HasPrefix(entry.Name(), sourcePrefix) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if maxAge == 0 || info.ModTime().Before(cutoff) {
			if os.Remove(filepath.Join(directory, entry.Name())) == nil {
				deleted++
			}
		}
	}
	return deleted
}
