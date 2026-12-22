package ta

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/biuware/ta4go/num"
	"github.com/shopspring/decimal"
)

// ComponentDescriptor 描述可序列化的指标、规则或策略组件。
type ComponentDescriptor struct {
	typeName       string
	hasType        bool
	label          string
	hasLabel       bool
	parameters     map[string]any
	parameterOrder []string
	components     []*ComponentDescriptor
}

// NewComponentDescriptorBuilder 创建描述符构建器。
func NewComponentDescriptorBuilder() *ComponentDescriptorBuilder {
	return &ComponentDescriptorBuilder{}
}

// ComponentDescriptorTypeOnly 创建仅含类型的描述符。
func ComponentDescriptorTypeOnly(typeName string) *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType(typeName).Build()
}

// ComponentLabelOnly 创建仅含标签的描述符。
func ComponentLabelOnly(label string) *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithLabel(label).Build()
}

// GetType 返回组件类型，未设置时为空字符串。
func (d *ComponentDescriptor) GetType() string {
	if d == nil {
		return ""
	}
	return d.typeName
}

// HasType 报告描述符是否显式设置了类型。
func (d *ComponentDescriptor) HasType() bool { return d != nil && d.hasType }

// GetLabel 返回标签，未设置时为空字符串。
func (d *ComponentDescriptor) GetLabel() string {
	if d == nil {
		return ""
	}
	return d.label
}

// HasLabel 报告描述符是否显式设置了标签。
func (d *ComponentDescriptor) HasLabel() bool { return d != nil && d.hasLabel }

// GetParameters 返回参数映射的独立副本。
func (d *ComponentDescriptor) GetParameters() map[string]any {
	if d == nil {
		return map[string]any{}
	}
	result := make(map[string]any, len(d.parameters))
	maps.Copy(result, d.parameters)
	return result
}

// ParameterValue 返回指定参数。
func (d *ComponentDescriptor) ParameterValue(key string) (any, bool) {
	if d == nil {
		return nil, false
	}
	value, ok := d.parameters[key]
	return value, ok
}

// ParameterOrder 返回参数在 JSON 中保留的键顺序。
func (d *ComponentDescriptor) ParameterOrder() []string {
	if d == nil {
		return nil
	}
	return slices.Clone(d.parameterOrder)
}

// GetComponents 返回子描述符切片的独立副本；nil 项保留为占位符。
func (d *ComponentDescriptor) GetComponents() []*ComponentDescriptor {
	if d == nil {
		return nil
	}
	return slices.Clone(d.components)
}

// Equal 判断两个描述符在类型、标签、参数和子组件上是否相等。
func (d *ComponentDescriptor) Equal(other *ComponentDescriptor) bool {
	if d == other {
		return true
	}
	if d == nil || other == nil || d.hasType != other.hasType || d.typeName != other.typeName || d.hasLabel != other.hasLabel || d.label != other.label || len(d.parameters) != len(other.parameters) || len(d.components) != len(other.components) {
		return false
	}
	for key, value := range d.parameters {
		otherValue, ok := other.parameters[key]
		if !ok || !serializationValueEqual(value, otherValue) {
			return false
		}
	}
	for i := range d.components {
		if !d.components[i].Equal(other.components[i]) {
			return false
		}
	}
	return true
}

func serializationValueEqual(left, right any) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	if leftNumber, ok := serializationNumberText(left); ok {
		if rightNumber, ok := serializationNumberText(right); ok {
			leftDecimal, err1 := decimal.NewFromString(leftNumber)
			rightDecimal, err2 := decimal.NewFromString(rightNumber)
			return err1 == nil && err2 == nil && leftDecimal.Equal(rightDecimal)
		}
	}
	return reflect.DeepEqual(left, right)
}

// ComponentDescriptorBuilder 构建不可变组件描述符。
type ComponentDescriptorBuilder struct {
	descriptor ComponentDescriptor
}

func (b *ComponentDescriptorBuilder) WithType(value string) *ComponentDescriptorBuilder {
	b.descriptor.typeName, b.descriptor.hasType = value, true
	return b
}

func (b *ComponentDescriptorBuilder) WithLabel(value string) *ComponentDescriptorBuilder {
	b.descriptor.label, b.descriptor.hasLabel = value, true
	return b
}

// WithParameters 复制参数；Go map 的键按字典序固定，以保持确定性输出。
func (b *ComponentDescriptorBuilder) WithParameters(parameters map[string]any) *ComponentDescriptorBuilder {
	if len(parameters) == 0 {
		b.descriptor.parameters, b.descriptor.parameterOrder = nil, nil
		return b
	}
	keys := make([]string, 0, len(parameters))
	for key := range parameters {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	b.descriptor.parameters = make(map[string]any, len(parameters))
	b.descriptor.parameterOrder = keys
	for _, key := range keys {
		b.descriptor.parameters[key] = parameters[key]
	}
	return b
}

// WithOrderedParameters 按给定顺序复制参数，用于精确复现输入 JSON 的参数顺序。
func (b *ComponentDescriptorBuilder) WithOrderedParameters(ordered []ComponentParameter) *ComponentDescriptorBuilder {
	if len(ordered) == 0 {
		b.descriptor.parameters, b.descriptor.parameterOrder = nil, nil
		return b
	}
	b.descriptor.parameters = make(map[string]any, len(ordered))
	b.descriptor.parameterOrder = make([]string, 0, len(ordered))
	for _, entry := range ordered {
		if _, exists := b.descriptor.parameters[entry.Key]; !exists {
			b.descriptor.parameterOrder = append(b.descriptor.parameterOrder, entry.Key)
		}
		b.descriptor.parameters[entry.Key] = entry.Value
	}
	return b
}

// ComponentParameter 是保留顺序的参数条目。
type ComponentParameter struct {
	Key   string
	Value any
}

func (b *ComponentDescriptorBuilder) AddComponent(component *ComponentDescriptor) *ComponentDescriptorBuilder {
	b.descriptor.components = append(b.descriptor.components, component)
	return b
}

func (b *ComponentDescriptorBuilder) Build() *ComponentDescriptor {
	copyDescriptor := b.descriptor
	copyDescriptor.parameters = mapsCloneAny(b.descriptor.parameters)
	copyDescriptor.parameterOrder = slices.Clone(b.descriptor.parameterOrder)
	copyDescriptor.components = slices.Clone(b.descriptor.components)
	return &copyDescriptor
}

func mapsCloneAny(source map[string]any) map[string]any {
	if len(source) == 0 {
		return nil
	}
	result := make(map[string]any, len(source))
	maps.Copy(result, source)
	return result
}

func (d *ComponentDescriptor) String() string {
	text, err := ComponentSerializationToJSON(d)
	if err != nil {
		panic(err)
	}
	return text
}

func serializationIsIndicator(descriptor *ComponentDescriptor) bool {
	if descriptor == nil {
		return false
	}
	typeName := descriptor.typeName
	if strings.HasSuffix(typeName, "Rule") {
		return false
	}
	return strings.HasSuffix(typeName, "Indicator")
}

func serializationComponentsField(descriptor *ComponentDescriptor) string {
	if descriptor != nil && strings.HasSuffix(descriptor.typeName, "Strategy") {
		return "rules"
	}
	return "components"
}

// ComponentSerializationToJSON 以固定字段顺序和紧凑格式输出描述符。
func ComponentSerializationToJSON(descriptor *ComponentDescriptor) (string, error) {
	if descriptor == nil {
		return "null", nil
	}
	var builder strings.Builder
	if err := serializationWriteDescriptor(&builder, descriptor); err != nil {
		return "", err
	}
	return builder.String(), nil
}

func serializationWriteDescriptor(builder *strings.Builder, descriptor *ComponentDescriptor) error {
	if descriptor == nil {
		builder.WriteString("null")
		return nil
	}
	builder.WriteByte('{')
	first := true
	writeField := func(name string) {
		if !first {
			builder.WriteByte(',')
		}
		first = false
		serializationWriteJSONString(builder, name)
		builder.WriteByte(':')
	}
	if descriptor.hasType {
		writeField("type")
		serializationWriteJSONString(builder, descriptor.typeName)
	}
	if descriptor.hasLabel && !serializationIsIndicator(descriptor) {
		writeField("label")
		serializationWriteJSONString(builder, descriptor.label)
	}
	if len(descriptor.parameters) > 0 {
		writeField("parameters")
		if err := serializationWriteParameters(builder, descriptor); err != nil {
			return err
		}
	}
	if len(descriptor.components) > 0 {
		writeField(serializationComponentsField(descriptor))
		builder.WriteByte('[')
		for i, component := range descriptor.components {
			if i > 0 {
				builder.WriteByte(',')
			}
			if err := serializationWriteDescriptor(builder, component); err != nil {
				return err
			}
		}
		builder.WriteByte(']')
	}
	builder.WriteByte('}')
	return nil
}

func serializationWriteParameters(builder *strings.Builder, descriptor *ComponentDescriptor) error {
	builder.WriteByte('{')
	keys := descriptor.parameterOrder
	if len(keys) == 0 {
		keys = make([]string, 0, len(descriptor.parameters))
		for key := range descriptor.parameters {
			keys = append(keys, key)
		}
		slices.Sort(keys)
	}
	seen := map[string]bool{}
	written := 0
	for _, key := range append(slices.Clone(keys), missingParameterKeys(descriptor, keys)...) {
		if seen[key] {
			continue
		}
		value, ok := descriptor.parameters[key]
		if !ok {
			continue
		}
		seen[key] = true
		if written > 0 {
			builder.WriteByte(',')
		}
		written++
		serializationWriteJSONString(builder, key)
		builder.WriteByte(':')
		if err := serializationWriteValue(builder, value); err != nil {
			return err
		}
	}
	builder.WriteByte('}')
	return nil
}

func missingParameterKeys(descriptor *ComponentDescriptor, order []string) []string {
	present := make(map[string]bool, len(order))
	for _, key := range order {
		present[key] = true
	}
	var missing []string
	for key := range descriptor.parameters {
		if !present[key] {
			missing = append(missing, key)
		}
	}
	slices.Sort(missing)
	return missing
}

func serializationWriteJSONString(builder *strings.Builder, value string) {
	builder.WriteByte('"')
	for len(value) > 0 {
		r, size := utf8.DecodeRuneInString(value)
		if r == utf8.RuneError && size == 1 {
			r, size = rune(value[0]), 1
		}
		value = value[size:]
		switch r {
		case '"':
			builder.WriteString(`\"`)
		case '\\':
			builder.WriteString(`\\`)
		case '\b':
			builder.WriteString(`\b`)
		case '\f':
			builder.WriteString(`\f`)
		case '\n':
			builder.WriteString(`\n`)
		case '\r':
			builder.WriteString(`\r`)
		case '\t':
			builder.WriteString(`\t`)
		case '<', '>', '&', '=', '\'', '\u2028', '\u2029':
			fmt.Fprintf(builder, `\u%04x`, r)
		default:
			if r < 0x20 {
				fmt.Fprintf(builder, `\u%04x`, r)
			} else {
				builder.WriteRune(r)
			}
		}
	}
	builder.WriteByte('"')
}

func serializationNumberText(value any) (string, bool) {
	switch number := value.(type) {
	case json.Number:
		return number.String(), true
	case int:
		return strconv.Itoa(number), true
	case int8:
		return strconv.FormatInt(int64(number), 10), true
	case int16:
		return strconv.FormatInt(int64(number), 10), true
	case int32:
		return strconv.FormatInt(int64(number), 10), true
	case int64:
		return strconv.FormatInt(number, 10), true
	case uint:
		return strconv.FormatUint(uint64(number), 10), true
	case uint8:
		return strconv.FormatUint(uint64(number), 10), true
	case uint16:
		return strconv.FormatUint(uint64(number), 10), true
	case uint32:
		return strconv.FormatUint(uint64(number), 10), true
	case uint64:
		return strconv.FormatUint(number, 10), true
	case float32:
		return strconv.FormatFloat(float64(number), 'g', -1, 32), true
	case float64:
		return num.Double(number).String(), true
	case decimal.Decimal:
		return number.String(), true
	}
	return "", false
}

func serializationWriteValue(builder *strings.Builder, value any) error {
	if value == nil {
		builder.WriteString("null")
		return nil
	}
	if text, ok := serializationNumberText(value); ok {
		if jsonNumberPattern(text) {
			if f, err := strconv.ParseFloat(text, 64); err == nil && (math.IsNaN(f) || math.IsInf(f, 0)) {
				return errors.New("无效的有限 JSON 数字：" + text)
			}
			builder.WriteString(text)
			return nil
		}
		return errors.New("不支持的数值文本：" + text)
	}
	switch converted := value.(type) {
	case *serializationObject:
		builder.WriteByte('{')
		for i, key := range converted.keys {
			if i > 0 {
				builder.WriteByte(',')
			}
			serializationWriteJSONString(builder, key)
			builder.WriteByte(':')
			if err := serializationWriteValue(builder, converted.values[key]); err != nil {
				return err
			}
		}
		builder.WriteByte('}')
	case string:
		serializationWriteJSONString(builder, converted)
	case bool:
		builder.WriteString(strconv.FormatBool(converted))
	case time.Duration:
		serializationWriteJSONString(builder, FormatISODuration(converted))
	case []any:
		builder.WriteByte('[')
		for i, item := range converted {
			if i > 0 {
				builder.WriteByte(',')
			}
			if err := serializationWriteValue(builder, item); err != nil {
				return err
			}
		}
		builder.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(converted))
		for key := range converted {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		builder.WriteByte('{')
		for i, key := range keys {
			if i > 0 {
				builder.WriteByte(',')
			}
			serializationWriteJSONString(builder, key)
			builder.WriteByte(':')
			if err := serializationWriteValue(builder, converted[key]); err != nil {
				return err
			}
		}
		builder.WriteByte('}')
	default:
		return fmt.Errorf("不支持的参数类型 %T", value)
	}
	return nil
}

func jsonNumberPattern(value string) bool {
	i := 0
	if i < len(value) && value[i] == '-' {
		i++
	}
	if i == len(value) {
		return false
	}
	if value[i] == '0' {
		i++
	} else if value[i] >= '1' && value[i] <= '9' {
		for i < len(value) && value[i] >= '0' && value[i] <= '9' {
			i++
		}
	} else {
		return false
	}
	if i < len(value) && value[i] == '.' {
		i++
		start := i
		for i < len(value) && value[i] >= '0' && value[i] <= '9' {
			i++
		}
		if i == start {
			return false
		}
	}
	if i < len(value) && (value[i] == 'e' || value[i] == 'E') {
		i++
		if i < len(value) && (value[i] == '+' || value[i] == '-') {
			i++
		}
		start := i
		for i < len(value) && value[i] >= '0' && value[i] <= '9' {
			i++
		}
		if i == start {
			return false
		}
	}
	return i == len(value)
}

// ComponentSerializationParse 解析描述符 JSON；普通文本按标签处理。
func ComponentSerializationParse(input string) (*ComponentDescriptor, error) {
	trimmed := trimASCIISpace(input)
	if trimmed == "" {
		return nil, nil
	}
	first := trimmed[0]
	looksLikeJSON := first == '{' || first == '[' || first == '"' || first == '-' || first >= '0' && first <= '9' || trimmed == "true" || trimmed == "false" || trimmed == "null"
	if !looksLikeJSON {
		return ComponentLabelOnly(input), nil
	}
	decoder := json.NewDecoder(bytes.NewBufferString(trimmed))
	decoder.UseNumber()
	value, err := serializationDecodeJSONValue(decoder)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err == nil {
		return nil, errors.New("JSON 尾部存在多余内容")
	}
	return serializationDecodeDescriptor(value)
}

type serializationObject struct {
	keys   []string
	values map[string]any
}

func (o *serializationObject) value(key string) (any, bool) {
	if o == nil {
		return nil, false
	}
	value, ok := o.values[key]
	return value, ok
}

func serializationDecodeJSONValue(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	delim, isDelim := token.(json.Delim)
	if !isDelim {
		return token, nil
	}
	switch delim {
	case '{':
		object := &serializationObject{values: map[string]any{}}
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, errors.New("JSON 对象键必须为字符串")
			}
			value, err := serializationDecodeJSONValue(decoder)
			if err != nil {
				return nil, err
			}
			if _, exists := object.values[key]; !exists {
				object.keys = append(object.keys, key)
			}
			object.values[key] = value
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim('}') {
			return nil, errors.New("JSON 对象未正确结束")
		}
		return object, nil
	case '[':
		var array []any
		for decoder.More() {
			value, err := serializationDecodeJSONValue(decoder)
			if err != nil {
				return nil, err
			}
			array = append(array, value)
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim(']') {
			return nil, errors.New("JSON 数组未正确结束")
		}
		return array, nil
	default:
		return nil, fmt.Errorf("意外的 JSON 分隔符 %v", delim)
	}
}

func serializationDecodeDescriptor(value any) (*ComponentDescriptor, error) {
	if value == nil {
		return nil, nil
	}
	if text, ok := value.(string); ok {
		return ComponentLabelOnly(text), nil
	}
	object, ok := value.(*serializationObject)
	if !ok {
		return nil, fmt.Errorf("不支持的组件描述符负载：%v", value)
	}
	builder := NewComponentDescriptorBuilder()
	if raw, exists := object.value("type"); exists && raw != nil {
		text, ok := raw.(string)
		if !ok {
			return nil, errors.New("描述符 type 必须为字符串")
		}
		builder.WithType(text)
	}
	if raw, exists := object.value("label"); exists && raw != nil {
		text, ok := raw.(string)
		if !ok {
			return nil, errors.New("描述符 label 必须为字符串")
		}
		builder.WithLabel(text)
	}
	if raw, exists := object.value("parameters"); exists && raw != nil {
		params, ok := raw.(*serializationObject)
		if !ok {
			return nil, errors.New("描述符 parameters 必须为对象")
		}
		ordered := make([]ComponentParameter, 0, len(params.keys))
		for _, key := range params.keys {
			ordered = append(ordered, ComponentParameter{Key: key, Value: params.values[key]})
		}
		builder.WithOrderedParameters(ordered)
	}
	child := serializationResolveChildren(object)
	if array, ok := child.([]any); ok {
		for _, item := range array {
			decoded, err := serializationDecodeDescriptor(item)
			if err != nil {
				return nil, err
			}
			builder.AddComponent(decoded)
		}
	}
	return builder.Build(), nil
}

func serializationResolveChildren(object *serializationObject) any {
	typeRaw, _ := object.value("type")
	typeValue, _ := typeRaw.(string)
	if typeValue != "" {
		if strings.HasSuffix(typeValue, "Strategy") {
			if value, ok := object.value("rules"); ok {
				return value
			}
			if value, ok := object.value("components"); ok {
				return value
			}
		} else if strings.HasSuffix(typeValue, "Indicator") || strings.HasSuffix(typeValue, "Rule") {
			if value, ok := object.value("components"); ok {
				return value
			}
			if value, ok := object.value("rules"); ok {
				return value
			}
		}
	}
	for _, key := range []string{"rules", "components", "children", "baseIndicators"} {
		if value, ok := object.value(key); ok {
			return value
		}
	}
	return nil
}

// ParseFiniteJSONNumber 解析严格 JSON 数字文本并返回十进制值。
func ParseFiniteJSONNumber(value, location string) (decimal.Decimal, error) {
	trimmed := trimASCIISpace(value)
	if !jsonNumberPattern(trimmed) {
		return decimal.Zero, fmt.Errorf("%s 处的数字参数无效：%s", location, trimmed)
	}
	parsed, err := decimal.NewFromString(trimmed)
	if err != nil {
		return decimal.Zero, fmt.Errorf("%s 处的数字参数无效：%s", location, trimmed)
	}
	return parsed, nil
}

// FormatISODuration 返回 ISO-8601 风格的时长文本（如 PT1H30M、P2DT3H4M5.001S）。
func FormatISODuration(value time.Duration) string {
	if value == 0 {
		return "PT0S"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	seconds := int64(value / time.Second)
	nanos := int64(value % time.Second)
	var builder strings.Builder
	if negative {
		builder.WriteByte('-')
	}
	builder.WriteByte('P')
	days := seconds / 86400
	seconds %= 86400
	hours := seconds / 3600
	seconds %= 3600
	minutes := seconds / 60
	seconds %= 60
	if days > 0 {
		fmt.Fprintf(&builder, "%dD", days)
	}
	if hours > 0 || minutes > 0 || seconds > 0 || nanos > 0 {
		builder.WriteByte('T')
		if hours > 0 {
			fmt.Fprintf(&builder, "%dH", hours)
		}
		if minutes > 0 {
			fmt.Fprintf(&builder, "%dM", minutes)
		}
		if seconds > 0 || nanos > 0 {
			if nanos == 0 {
				fmt.Fprintf(&builder, "%dS", seconds)
			} else {
				fraction := fmt.Sprintf("%09d", nanos)
				fraction = strings.TrimRight(fraction, "0")
				fmt.Fprintf(&builder, "%d.%sS", seconds, fraction)
			}
		}
	}
	return builder.String()
}

// ParseISODuration 解析 ISO-8601 时长文本（如 PT1H30M、-PT2M）。
func ParseISODuration(text string) (time.Duration, error) {
	original := text
	negative := strings.HasPrefix(text, "-")
	if negative {
		text = text[1:]
	}
	if !strings.HasPrefix(text, "P") {
		return 0, fmt.Errorf("无效的 Duration 文本：%s", original)
	}
	text = text[1:]
	var total time.Duration
	inTime := false
	for len(text) > 0 {
		if text[0] == 'T' {
			inTime = true
			text = text[1:]
			continue
		}
		i := 0
		for i < len(text) && (text[i] >= '0' && text[i] <= '9' || text[i] == '.') {
			i++
		}
		if i == 0 || i >= len(text) {
			return 0, fmt.Errorf("无效的 Duration 文本：%s", original)
		}
		number := text[:i]
		unit := text[i]
		text = text[i+1:]
		if !inTime && unit == 'D' {
			value, err := strconv.ParseInt(number, 10, 64)
			if err != nil {
				return 0, err
			}
			total += time.Duration(value) * 24 * time.Hour
			continue
		}
		if !inTime {
			return 0, fmt.Errorf("无效的 Duration 文本：%s", original)
		}
		switch unit {
		case 'H':
			value, err := strconv.ParseInt(number, 10, 64)
			if err != nil {
				return 0, err
			}
			total += time.Duration(value) * time.Hour
		case 'M':
			value, err := strconv.ParseInt(number, 10, 64)
			if err != nil {
				return 0, err
			}
			total += time.Duration(value) * time.Minute
		case 'S':
			value, err := strconv.ParseFloat(number, 64)
			if err != nil {
				return 0, err
			}
			total += time.Duration(value * float64(time.Second))
		default:
			return 0, fmt.Errorf("无效的 Duration 文本：%s", original)
		}
	}
	if negative {
		total = -total
	}
	return total, nil
}
