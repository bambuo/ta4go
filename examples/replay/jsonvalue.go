// Package replay 提供 Elliott 研究运行目录的回放数据层：
// 解析运行工件、索引并校验追踪流，按记录时点重放观察状态、投影帧并验证
// 语义 JSON 摘要；图表模型仅产出渲染所需的数据，不负责绘图（绘图在 charting 包）。
package replay

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
)

// JSONKind 标记保序 JSON 值的类型。
type JSONKind uint8

const (
	JSONNull JSONKind = iota
	JSONBool
	JSONNumber
	JSONString
	JSONArray
	JSONObject
)

// JSONValue 是保持键序和数字原始文本的 JSON 值，
// 序列化输出为紧凑文本形态，供签名与摘要校验使用。
type JSONValue struct {
	kind   JSONKind
	bool   bool
	number string
	text   string
	keys   []string
	fields map[string]JSONValue
	items  []JSONValue
}

// JSONObjectFromPairs 按给定顺序构建对象。
func JSONObjectFromPairs(pairs ...any) JSONValue {
	value := JSONValue{kind: JSONObject, fields: map[string]JSONValue{}}
	for i := 0; i+1 < len(pairs); i += 2 {
		value.Set(pairs[i].(string), anyToJSON(pairs[i+1]))
	}
	return value
}

// JSONArrayOf 构建数组。
func JSONArrayOf(items ...JSONValue) JSONValue {
	return JSONValue{kind: JSONArray, items: items}
}

func anyToJSON(value any) JSONValue {
	switch typed := value.(type) {
	case JSONValue:
		return typed
	case nil:
		return JSONValue{kind: JSONNull}
	case bool:
		return JSONValue{kind: JSONBool, bool: typed}
	case string:
		return JSONValue{kind: JSONString, text: typed}
	case int:
		return JSONValue{kind: JSONNumber, number: strconv.Itoa(typed)}
	case int64:
		return JSONValue{kind: JSONNumber, number: strconv.FormatInt(typed, 10)}
	case float64:
		return JSONValue{kind: JSONNumber, number: strconv.FormatFloat(typed, 'f', -1, 64)}
	default:
		panic(fmt.Sprintf("无法转换为 JSON 值：%T", value))
	}
}

// Kind 返回值类型。
func (v JSONValue) Kind() JSONKind { return v.kind }

// Set 追加或替换对象字段并保持键序。
func (v *JSONValue) Set(key string, value JSONValue) {
	if _, exists := v.fields[key]; !exists {
		v.keys = append(v.keys, key)
	}
	v.fields[key] = value
}

// Get 读取对象字段，不存在时返回零值。
func (v JSONValue) Get(key string) JSONValue {
	if v.kind != JSONObject {
		return JSONValue{}
	}
	return v.fields[key]
}

// Has 报告对象是否含字段。
func (v JSONValue) Has(key string) bool {
	_, ok := v.fields[key]
	return v.kind == JSONObject && ok
}

// Keys 按插入顺序返回对象键。
func (v JSONValue) Keys() []string { return v.keys }

// Items 返回数组元素。
func (v JSONValue) Items() []JSONValue { return v.items }

// Append 向数组追加元素。
func (v *JSONValue) Append(item JSONValue) { v.items = append(v.items, item) }

// IsNull 报告是否为 null。
func (v JSONValue) IsNull() bool { return v.kind == JSONNull }

// Bool 返回布尔值。
func (v JSONValue) Bool() bool { return v.bool }

// NumberText 返回数字的原始文本。
func (v JSONValue) NumberText() string { return v.number }

// String 返回字符串值。
func (v JSONValue) String() string {
	if v.kind == JSONString {
		return v.text
	}
	return ""
}

// Int 解析整数字段，非精确整数时返回错误。
func (v JSONValue) Int() (int, error) {
	if v.kind != JSONNumber {
		return 0, fmt.Errorf("值不是数字")
	}
	parsed, err := strconv.ParseInt(v.number, 10, 64)
	if err != nil {
		if strings.Contains(v.number, ".") || strings.ContainsAny(v.number, "eE") {
			return 0, fmt.Errorf("数字 %s 不是精确整数", v.number)
		}
		return 0, err
	}
	if parsed < -2147483648 || parsed > 2147483647 {
		return 0, fmt.Errorf("数字 %s 超出 32 位整数范围", v.number)
	}
	return int(parsed), nil
}

// Decimal 把数字或字符串解析为十进制数。
func (v JSONValue) Decimal() (decimal.Decimal, error) {
	if v.kind == JSONNumber || v.kind == JSONString {
		return decimal.NewFromString(v.rawText())
	}
	return decimal.Decimal{}, fmt.Errorf("值不是数字或字符串")
}

func (v JSONValue) rawText() string {
	if v.kind == JSONNumber {
		return v.number
	}
	return v.text
}

// JSONEquals 按数值等价深度比较两个值。
func JSONEquals(left, right JSONValue) bool {
	if left.kind != right.kind {
		return false
	}
	switch left.kind {
	case JSONObject:
		if len(left.keys) != len(right.keys) {
			return false
		}
		for key, value := range left.fields {
			other, ok := right.fields[key]
			if !ok || !JSONEquals(value, other) {
				return false
			}
		}
		return true
	case JSONArray:
		if len(left.items) != len(right.items) {
			return false
		}
		for index := range left.items {
			if !JSONEquals(left.items[index], right.items[index]) {
				return false
			}
		}
		return true
	case JSONNumber:
		leftValue, leftErr := decimal.NewFromString(left.number)
		rightValue, rightErr := decimal.NewFromString(right.number)
		if leftErr != nil || rightErr != nil {
			return left.number == right.number
		}
		return leftValue.Equal(rightValue)
	default:
		return left.rawText() == right.rawText() && left.bool == right.bool
	}
}

// GsonCompact 输出不带键值空白分隔的紧凑 JSON 文本。
func (v JSONValue) GsonCompact() string {
	var out strings.Builder
	v.writeCompact(&out)
	return out.String()
}

func (v JSONValue) writeCompact(out *strings.Builder) {
	switch v.kind {
	case JSONObject:
		out.WriteByte('{')
		for index, key := range v.keys {
			if index > 0 {
				out.WriteByte(',')
			}
			writeGsonString(out, key)
			out.WriteByte(':')
			v.fields[key].writeCompact(out)
		}
		out.WriteByte('}')
	case JSONArray:
		out.WriteByte('[')
		for index, item := range v.items {
			if index > 0 {
				out.WriteByte(',')
			}
			item.writeCompact(out)
		}
		out.WriteByte(']')
	case JSONString:
		writeGsonString(out, v.text)
	case JSONNumber:
		out.WriteString(v.number)
	case JSONBool:
		out.WriteString(strconv.FormatBool(v.bool))
	default:
		out.WriteString("null")
	}
}

// GsonPretty 输出两空格缩进的格式化文本，并以单个换行符结尾。
func (v JSONValue) GsonPretty() string {
	var out strings.Builder
	v.writePretty(&out, 0)
	out.WriteByte('\n')
	return out.String()
}

func (v JSONValue) writePretty(out *strings.Builder, depth int) {
	indent := strings.Repeat("  ", depth)
	switch v.kind {
	case JSONObject:
		if len(v.keys) == 0 {
			out.WriteString("{}")
			return
		}
		out.WriteString("{\n")
		for index, key := range v.keys {
			if index > 0 {
				out.WriteString(",\n")
			}
			out.WriteString(indent + "  ")
			writeGsonString(out, key)
			out.WriteString(": ")
			v.fields[key].writePretty(out, depth+1)
		}
		out.WriteByte('\n')
		out.WriteString(indent + "}")
	case JSONArray:
		if len(v.items) == 0 {
			out.WriteString("[]")
			return
		}
		out.WriteString("[\n")
		for index, item := range v.items {
			if index > 0 {
				out.WriteString(",\n")
			}
			out.WriteString(indent + "  ")
			item.writePretty(out, depth+1)
		}
		out.WriteByte('\n')
		out.WriteString(indent + "]")
	case JSONString:
		writeGsonString(out, v.text)
	case JSONNumber:
		out.WriteString(v.number)
	case JSONBool:
		out.WriteString(strconv.FormatBool(v.bool))
	default:
		out.WriteString("null")
	}
}

// writeGsonString 转义引号、反斜杠与控制字符后输出 JSON 字符串字面量。
func writeGsonString(out *strings.Builder, text string) {
	out.WriteByte('"')
	for _, symbol := range text {
		switch symbol {
		case '"':
			out.WriteString("\\\"")
		case '\\':
			out.WriteString("\\\\")
		case '\b':
			out.WriteString("\\b")
		case '\f':
			out.WriteString("\\f")
		case '\n':
			out.WriteString("\\n")
		case '\r':
			out.WriteString("\\r")
		case '\t':
			out.WriteString("\\t")
		default:
			if symbol < 0x20 || symbol == 0x2028 || symbol == 0x2029 {
				fmt.Fprintf(out, "\\u%04x", symbol)
				continue
			}
			out.WriteRune(symbol)
		}
	}
	out.WriteByte('"')
}

// ParseOrderedJSON 解析文本并保留键序与数字词素。
func ParseOrderedJSON(text string) (JSONValue, error) {
	parser := &orderedJSONParser{source: []byte(text)}
	parser.skipWhitespace()
	value, err := parser.parseValue()
	if err != nil {
		return JSONValue{}, err
	}
	parser.skipWhitespace()
	if parser.position != len(parser.source) {
		return JSONValue{}, fmt.Errorf("JSON 文本在 %d 处有多余内容", parser.position)
	}
	return value, nil
}

type orderedJSONParser struct {
	source   []byte
	position int
}

func (p *orderedJSONParser) skipWhitespace() {
	for p.position < len(p.source) {
		switch p.source[p.position] {
		case ' ', '\t', '\n', '\r':
			p.position++
		default:
			return
		}
	}
}

func (p *orderedJSONParser) parseValue() (JSONValue, error) {
	if p.position >= len(p.source) {
		return JSONValue{}, fmt.Errorf("JSON 文本意外结束")
	}
	switch p.source[p.position] {
	case '{':
		return p.parseObject()
	case '[':
		return p.parseArray()
	case '"':
		text, err := p.parseString()
		if err != nil {
			return JSONValue{}, err
		}
		return JSONValue{kind: JSONString, text: text}, nil
	case 't':
		if err := p.expect("true"); err != nil {
			return JSONValue{}, err
		}
		return JSONValue{kind: JSONBool, bool: true}, nil
	case 'f':
		if err := p.expect("false"); err != nil {
			return JSONValue{}, err
		}
		return JSONValue{kind: JSONBool, bool: false}, nil
	case 'n':
		if err := p.expect("null"); err != nil {
			return JSONValue{}, err
		}
		return JSONValue{kind: JSONNull}, nil
	default:
		start := p.position
		for p.position < len(p.source) {
			c := p.source[p.position]
			if c == ',' || c == '}' || c == ']' || c == ' ' || c == '\t' || c == '\n' || c == '\r' {
				break
			}
			p.position++
		}
		token := string(p.source[start:p.position])
		if _, err := decimal.NewFromString(token); err != nil {
			return JSONValue{}, fmt.Errorf("JSON 数字 %q 无效", token)
		}
		return JSONValue{kind: JSONNumber, number: token}, nil
	}
}

func (p *orderedJSONParser) expect(word string) error {
	if bytes.HasPrefix(p.source[p.position:], []byte(word)) {
		p.position += len(word)
		return nil
	}
	return fmt.Errorf("JSON 文本在 %d 处缺少 %q", p.position, word)
}

func (p *orderedJSONParser) parseObject() (JSONValue, error) {
	p.position++ // '{'
	value := JSONValue{kind: JSONObject, fields: map[string]JSONValue{}}
	p.skipWhitespace()
	if p.position < len(p.source) && p.source[p.position] == '}' {
		p.position++
		return value, nil
	}
	for {
		p.skipWhitespace()
		if p.position >= len(p.source) || p.source[p.position] != '"' {
			return JSONValue{}, fmt.Errorf("JSON 对象在 %d 处缺少键", p.position)
		}
		key, err := p.parseString()
		if err != nil {
			return JSONValue{}, err
		}
		p.skipWhitespace()
		if p.position >= len(p.source) || p.source[p.position] != ':' {
			return JSONValue{}, fmt.Errorf("JSON 对象在 %d 处缺少冒号", p.position)
		}
		p.position++
		p.skipWhitespace()
		field, err := p.parseValue()
		if err != nil {
			return JSONValue{}, err
		}
		value.Set(key, field)
		p.skipWhitespace()
		if p.position >= len(p.source) {
			return JSONValue{}, fmt.Errorf("JSON 对象意外结束")
		}
		switch p.source[p.position] {
		case ',':
			p.position++
		case '}':
			p.position++
			return value, nil
		default:
			return JSONValue{}, fmt.Errorf("JSON 对象在 %d 处缺少逗号或右花括号", p.position)
		}
	}
}

func (p *orderedJSONParser) parseArray() (JSONValue, error) {
	p.position++ // '['
	value := JSONValue{kind: JSONArray}
	p.skipWhitespace()
	if p.position < len(p.source) && p.source[p.position] == ']' {
		p.position++
		return value, nil
	}
	for {
		p.skipWhitespace()
		item, err := p.parseValue()
		if err != nil {
			return JSONValue{}, err
		}
		value.items = append(value.items, item)
		p.skipWhitespace()
		if p.position >= len(p.source) {
			return JSONValue{}, fmt.Errorf("JSON 数组意外结束")
		}
		switch p.source[p.position] {
		case ',':
			p.position++
		case ']':
			p.position++
			return value, nil
		default:
			return JSONValue{}, fmt.Errorf("JSON 数组在 %d 处缺少逗号或右方括号", p.position)
		}
	}
}

func (p *orderedJSONParser) parseString() (string, error) {
	p.position++ // '"'
	var out strings.Builder
	for p.position < len(p.source) {
		c := p.source[p.position]
		if c == '"' {
			p.position++
			return out.String(), nil
		}
		if c == '\\' {
			p.position++
			if p.position >= len(p.source) {
				break
			}
			switch p.source[p.position] {
			case '"':
				out.WriteByte('"')
			case '\\':
				out.WriteByte('\\')
			case '/':
				out.WriteByte('/')
			case 'b':
				out.WriteByte('\b')
			case 'f':
				out.WriteByte('\f')
			case 'n':
				out.WriteByte('\n')
			case 'r':
				out.WriteByte('\r')
			case 't':
				out.WriteByte('\t')
			case 'u':
				if p.position+4 >= len(p.source) {
					return "", fmt.Errorf("JSON 转义在 %d 处不完整", p.position)
				}
				code, err := strconv.ParseUint(string(p.source[p.position+1:p.position+5]), 16, 32)
				if err != nil {
					return "", fmt.Errorf("JSON Unicode 转义无效：%v", err)
				}
				out.WriteRune(rune(code))
				p.position += 4
			default:
				return "", fmt.Errorf("JSON 转义 %q 无效", p.source[p.position])
			}
			p.position++
			continue
		}
		out.WriteByte(c)
		p.position++
	}
	return "", fmt.Errorf("JSON 字符串意外结束")
}
