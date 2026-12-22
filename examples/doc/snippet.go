// Package doc 提供 README 内容管理工具：
// 提取源码片段、同步 README 标记块并生成文档演示图表。
package doc

import (
	"os"
	"regexp"
	"strings"
)

// ExtractCodeSnippet 从源文件提取 START_SNIPPET 与 END_SNIPPET 标记之间的代码，
// 去除公共最小缩进并仅修剪末尾空白。
func ExtractCodeSnippet(sourceFile, snippetID string) (string, bool) {
	content, err := os.ReadFile(sourceFile)
	if err != nil {
		return "", false
	}
	text := string(content)
	startMarker := "// START_SNIPPET: " + snippetID
	endMarker := "// END_SNIPPET: " + snippetID
	startIndex := strings.Index(text, startMarker)
	if startIndex < 0 {
		return "", false
	}
	endIndex := strings.Index(text[startIndex:], endMarker)
	if endIndex < 0 {
		return "", false
	}
	endIndex += startIndex
	newlineIndex := strings.Index(text[startIndex:], "\n")
	if newlineIndex < 0 {
		return "", false
	}
	snippet := text[startIndex+newlineIndex+1 : endIndex]

	lines := strings.Split(snippet, "\n")
	minIndent := -1
	minIndentIncludingZero := -1
	hasIndentedLines := false
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := 0
		for _, symbol := range line {
			if symbol == ' ' {
				indent++
			} else {
				break
			}
		}
		if minIndentIncludingZero < 0 || indent < minIndentIncludingZero {
			minIndentIncludingZero = indent
		}
		if indent > 0 {
			if minIndent < 0 || indent < minIndent {
				minIndent = indent
			}
			hasIndentedLines = true
		}
	}
	indentToRemove := 0
	switch {
	case hasIndentedLines:
		indentToRemove = minIndent
	case minIndentIncludingZero >= 0:
		indentToRemove = minIndentIncludingZero
	}
	var result strings.Builder
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			result.WriteString("\n")
			continue
		}
		remove := min(indentToRemove, len(line))
		result.WriteString(line[remove:])
		result.WriteString("\n")
	}
	return strings.TrimRight(result.String(), "\n\r "), true
}

// ReadmeSnippetIDs 是 README 中维护的片段标识。
var ReadmeSnippetIDs = []string{"ema-crossover", "rsi-strategy", "strategy-performance", "advanced-strategy",
	"serialize-indicator", "serialize-rule", "serialize-strategy"}

// UpdateReadmeSnippets 用源文件片段替换 README 中 HTML 注释标记之间的代码块。
func UpdateReadmeSnippets(readmePath, sourceFile, language string) (bool, error) {
	content, err := os.ReadFile(readmePath)
	if err != nil {
		return false, err
	}
	readme := string(content)
	separator := DetectPreferredLineSeparator(readme)
	updated := false
	for _, snippetID := range ReadmeSnippetIDs {
		snippet, ok := ExtractCodeSnippet(sourceFile, snippetID)
		if !ok {
			continue
		}
		startMarker := "<!-- START_SNIPPET: " + snippetID + " -->"
		endMarker := "<!-- END_SNIPPET: " + snippetID + " -->"
		pattern := regexp.MustCompile(regexp.QuoteMeta(startMarker) + `(?s).*?` + regexp.QuoteMeta(endMarker))
		replacement := startMarker + separator + "```" + language + separator +
			NormalizeLineSeparators(snippet, separator) + separator + "```" + separator + endMarker
		next := pattern.ReplaceAllString(readme, replacement)
		if next != readme {
			updated = true
		}
		readme = next
	}
	if !updated {
		return false, nil
	}
	if err := os.WriteFile(readmePath, []byte(readme), 0o644); err != nil {
		return false, err
	}
	return true, nil
}

// DetectPreferredLineSeparator 统计 CRLF 与 LF 的数量并返回占优的分隔符。
func DetectPreferredLineSeparator(content string) string {
	crlfCount, lfCount := 0, 0
	for index := range len(content) {
		if content[index] == '\n' {
			if index > 0 && content[index-1] == '\r' {
				crlfCount++
			} else {
				lfCount++
			}
		}
	}
	if crlfCount >= lfCount && crlfCount > 0 {
		return "\r\n"
	}
	if lfCount > 0 {
		return "\n"
	}
	return "\n"
}

// NormalizeLineSeparators 把内容统一为目标行分隔符。
func NormalizeLineSeparators(content, separator string) string {
	normalized := strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\r", "\n")
	if separator == "\n" {
		return normalized
	}
	return strings.ReplaceAll(normalized, "\n", separator)
}
