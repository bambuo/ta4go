package ta

import (
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/shopspring/decimal"
)

// NamedAssetKind 是别名命名空间的组件族。
type NamedAssetKind uint8

const (
	NamedAssetIndicator NamedAssetKind = iota
	NamedAssetRule
	NamedAssetStrategy
	NamedAssetAnalysisCriterion
)

func (k NamedAssetKind) String() string {
	switch k {
	case NamedAssetIndicator:
		return "INDICATOR"
	case NamedAssetRule:
		return "RULE"
	case NamedAssetStrategy:
		return "STRATEGY"
	case NamedAssetAnalysisCriterion:
		return "ANALYSIS_CRITERION"
	default:
		return fmt.Sprintf("NAMED_ASSET_KIND_%d", k)
	}
}

func namedDisplayKind(kind NamedAssetKind) string {
	switch kind {
	case NamedAssetIndicator:
		return "indicator"
	case NamedAssetRule:
		return "rule"
	case NamedAssetStrategy:
		return "strategy"
	case NamedAssetAnalysisCriterion:
		return "analysis criterion"
	default:
		return "named asset"
	}
}

// NamedAssetProvider 向默认注册表注册一组不可变命名资产绑定。
type NamedAssetProvider interface {
	RegisterNamedAssets(builder *NamedAssetRegistryBuilder)
}

var namedProviderRegistry struct {
	mu        sync.RWMutex
	providers []NamedAssetProvider
}

// SetNamedAssetProviders 设置默认注册表发现的服务提供程序。
func SetNamedAssetProviders(providers []NamedAssetProvider) {
	namedProviderRegistry.mu.Lock()
	namedProviderRegistry.providers = append([]NamedAssetProvider(nil), providers...)
	namedProviderRegistry.mu.Unlock()
}

// NamedArguments 是命名表达式参数的类型化视图。
type NamedArguments struct {
	registry  *NamedAssetRegistry
	binding   *namedAssetBinding
	arguments []namedParsedArgument
	location  string
}

func (a *NamedArguments) Size() int     { return len(a.arguments) }
func (a *NamedArguments) Alias() string { return a.binding.alias }

func (a *NamedArguments) RequireCount(expected int) {
	if len(a.arguments) != expected {
		panic(fmt.Errorf("%s 处的 %s 需要 %d 个参数，实际为 %d", a.location, a.binding.alias, expected, len(a.arguments)))
	}
}

func (a *NamedArguments) argument(index int) namedParsedArgument {
	if index < 0 || index >= len(a.arguments) {
		panic(fmt.Errorf("%s 缺少第 %d 个参数，%s 期望 %v", a.location, index, a.binding.alias, a.binding.parameterNames))
	}
	return a.arguments[index]
}

func (a *NamedArguments) argLocation(index int) string {
	return fmt.Sprintf("%s.args[%d]", a.location, index)
}

func (a *NamedArguments) literalText(index int) string {
	argument := a.argument(index)
	if argument.expression != nil {
		panic(fmt.Errorf("%s 需要字面值，实际为 %s", a.argLocation(index), argument.source))
	}
	return argument.literal
}

func (a *NamedArguments) IntValue(index int) int {
	text := a.literalText(index)
	if !namedIntegerLiteral(text) {
		panic(fmt.Errorf("%s 需要整数，实际为 %s", a.argLocation(index), text))
	}
	parsed, err := strconv.ParseInt(text, 10, 32)
	if err != nil {
		panic(fmt.Errorf("%s 整数无效：%s：%w", a.argLocation(index), text, err))
	}
	return int(parsed)
}

func (a *NamedArguments) PositiveInt(index int) int {
	value := a.IntValue(index)
	if value <= 0 {
		panic(fmt.Errorf("%s 需要大于零的整数，实际为 %d", a.argLocation(index), value))
	}
	return value
}

func (a *NamedArguments) StringValue(index int) string { return a.literalText(index) }

func (a *NamedArguments) FiniteNumberText(index int) string {
	text := a.literalText(index)
	if before, ok := strings.CutSuffix(text, "%"); ok {
		text = trimASCIISpace(before)
	}
	return namedNormalizeFiniteNumber(text, a.argLocation(index))
}

func (a *NamedArguments) descriptorValue(index int, kind NamedAssetKind) *ComponentDescriptor {
	argument := a.argument(index)
	if argument.expression != nil {
		descriptor, err := a.registry.NamedToDescriptorAt(kind, argument.expression.source, a.argLocation(index))
		if err != nil {
			panic(err)
		}
		return descriptor
	}
	descriptor, err := a.registry.NamedToDescriptorAt(kind, argument.literal, a.argLocation(index))
	if err != nil {
		panic(err)
	}
	return descriptor
}

func (a *NamedArguments) IndicatorDescriptor(index int) *ComponentDescriptor {
	return a.descriptorValue(index, NamedAssetIndicator)
}
func (a *NamedArguments) RuleDescriptor(index int) *ComponentDescriptor {
	return a.descriptorValue(index, NamedAssetRule)
}

func (a *NamedArguments) indicatorOrNumericDescriptor(index int) *ComponentDescriptor {
	argument := a.argument(index)
	if argument.expression == nil && namedLooksNumeric(argument.literal) {
		return namedConstantDescriptor(a.FiniteNumberText(index))
	}
	return a.IndicatorDescriptor(index)
}

// NamedDescriptorFactory 将参数视图转换为规范描述符。
type NamedDescriptorFactory func(arguments *NamedArguments) *ComponentDescriptor

// NamedDescriptorFormatter 尝试将描述符压缩为别名表达式。
type NamedDescriptorFormatter func(descriptor *ComponentDescriptor, registry *NamedAssetRegistry) (string, bool)

type namedAssetBinding struct {
	alias          string
	parameterNames []string
	factory        NamedDescriptorFactory
	formatter      NamedDescriptorFormatter
}

// NamedAssetRegistry 保存不可变、按组件族隔离的别名绑定。
type NamedAssetRegistry struct {
	bindings map[NamedAssetKind][]*namedAssetBinding
	lookup   map[NamedAssetKind]map[string]*namedAssetBinding
}

// NamedAssetRegistryBuilder 构建不可变命名资产注册表。
type NamedAssetRegistryBuilder struct {
	bindings map[NamedAssetKind][]*namedAssetBinding
	lookup   map[NamedAssetKind]map[string]*namedAssetBinding
}

// NewNamedAssetRegistryBuilder 创建空注册表构建器。
func NewNamedAssetRegistryBuilder() *NamedAssetRegistryBuilder {
	return &NamedAssetRegistryBuilder{bindings: map[NamedAssetKind][]*namedAssetBinding{}, lookup: map[NamedAssetKind]map[string]*namedAssetBinding{}}
}

// DefaultNamedAssetRegistry 返回包含内建绑定及已注册提供程序的默认注册表。
func DefaultNamedAssetRegistry() *NamedAssetRegistry {
	builder := NewNamedAssetRegistryBuilder()
	builder.WithDefaults()
	namedProviderRegistry.mu.RLock()
	providers := append([]NamedAssetProvider(nil), namedProviderRegistry.providers...)
	namedProviderRegistry.mu.RUnlock()
	for _, provider := range providers {
		if provider != nil {
			provider.RegisterNamedAssets(builder)
		}
	}
	return builder.Build()
}

// Build 冻结当前注册顺序。
func (b *NamedAssetRegistryBuilder) Build() *NamedAssetRegistry {
	registry := &NamedAssetRegistry{bindings: map[NamedAssetKind][]*namedAssetBinding{}, lookup: map[NamedAssetKind]map[string]*namedAssetBinding{}}
	for kind, bindings := range b.bindings {
		registry.bindings[kind] = append([]*namedAssetBinding(nil), bindings...)
		registry.lookup[kind] = map[string]*namedAssetBinding{}
		for _, binding := range bindings {
			registry.lookup[kind][binding.alias] = binding
		}
	}
	return registry
}

func namedRequireAlias(alias string) error {
	if trimASCIISpace(alias) == "" {
		return errors.New("命名资产别名不能为空")
	}
	if !namedIsIdentifier(alias) {
		return fmt.Errorf("命名资产别名无效：%s", alias)
	}
	return nil
}

func (b *NamedAssetRegistryBuilder) register(kind NamedAssetKind, alias string, parameterNames []string, factory NamedDescriptorFactory, formatter NamedDescriptorFormatter) error {
	if kind > NamedAssetAnalysisCriterion {
		return errors.New("命名资产类型无效")
	}
	if err := namedRequireAlias(alias); err != nil {
		return err
	}
	if factory == nil {
		return errors.New("命名资产工厂不能为空")
	}
	if b.lookup[kind] == nil {
		b.lookup[kind] = map[string]*namedAssetBinding{}
	}
	if _, exists := b.lookup[kind][alias]; exists {
		return fmt.Errorf("命名 %s 别名已注册：%s", namedDisplayKind(kind), alias)
	}
	if formatter == nil {
		formatter = namedFormatterNone
	}
	binding := &namedAssetBinding{alias: alias, parameterNames: append([]string(nil), parameterNames...), factory: factory, formatter: formatter}
	b.bindings[kind] = append(b.bindings[kind], binding)
	b.lookup[kind][alias] = binding
	return nil
}

func namedFormatterNone(*ComponentDescriptor, *NamedAssetRegistry) (string, bool) { return "", false }

func (b *NamedAssetRegistryBuilder) mustRegister(kind NamedAssetKind, alias string, names []string, factory NamedDescriptorFactory, formatter NamedDescriptorFormatter) {
	if err := b.register(kind, alias, names, factory, formatter); err != nil {
		panic(err)
	}
}

func (b *NamedAssetRegistryBuilder) RegisterIndicator(alias string, parameterNames []string, factory NamedDescriptorFactory, formatters ...NamedDescriptorFormatter) error {
	var formatter NamedDescriptorFormatter
	if len(formatters) > 0 {
		formatter = formatters[0]
	}
	return b.register(NamedAssetIndicator, alias, parameterNames, factory, formatter)
}
func (b *NamedAssetRegistryBuilder) RegisterRule(alias string, parameterNames []string, factory NamedDescriptorFactory, formatters ...NamedDescriptorFormatter) error {
	var formatter NamedDescriptorFormatter
	if len(formatters) > 0 {
		formatter = formatters[0]
	}
	return b.register(NamedAssetRule, alias, parameterNames, factory, formatter)
}
func (b *NamedAssetRegistryBuilder) RegisterStrategy(alias string, parameterNames []string, factory NamedDescriptorFactory, formatters ...NamedDescriptorFormatter) error {
	var formatter NamedDescriptorFormatter
	if len(formatters) > 0 {
		formatter = formatters[0]
	}
	return b.register(NamedAssetStrategy, alias, parameterNames, factory, formatter)
}
func (b *NamedAssetRegistryBuilder) RegisterAnalysisCriterion(alias string, parameterNames []string, factory NamedDescriptorFactory, formatters ...NamedDescriptorFormatter) error {
	var formatter NamedDescriptorFormatter
	if len(formatters) > 0 {
		formatter = formatters[0]
	}
	return b.register(NamedAssetAnalysisCriterion, alias, parameterNames, factory, formatter)
}

func namedDescriptor(typeName string) *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType(typeName).Build()
}

func namedIndicatorDescriptor(typeName string, base *ComponentDescriptor, barCount int) *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType(typeName).WithOrderedParameters([]ComponentParameter{{"barCount", barCount}}).AddComponent(base).Build()
}

func namedConstantDescriptor(value string) *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("ConstantIndicator").WithOrderedParameters([]ComponentParameter{{"value", value}}).Build()
}

func namedComparisonRule(typeName string, args *NamedArguments) *ComponentDescriptor {
	args.RequireCount(2)
	return NewComponentDescriptorBuilder().WithType(typeName).AddComponent(args.IndicatorDescriptor(0)).AddComponent(args.indicatorOrNumericDescriptor(1)).Build()
}

func namedCompositeRule(typeName string, args *NamedArguments) *ComponentDescriptor {
	args.RequireCount(2)
	return NewComponentDescriptorBuilder().WithType(typeName).AddComponent(args.RuleDescriptor(0)).AddComponent(args.RuleDescriptor(1)).Build()
}

func namedStopRule(typeName, parameter string, args *NamedArguments) *ComponentDescriptor {
	args.RequireCount(1)
	return NewComponentDescriptorBuilder().WithType(typeName).WithOrderedParameters([]ComponentParameter{{parameter, args.FiniteNumberText(0)}}).AddComponent(namedDescriptor("ClosePriceIndicator")).Build()
}

func namedMovingAverageIndicator(typeName string, args *NamedArguments) *ComponentDescriptor {
	if args.Size() == 1 {
		return namedIndicatorDescriptor(typeName, namedDescriptor("ClosePriceIndicator"), args.PositiveInt(0))
	}
	args.RequireCount(2)
	return namedIndicatorDescriptor(typeName, args.IndicatorDescriptor(0), args.PositiveInt(1))
}

func namedSmaStrategy(args *NamedArguments) *ComponentDescriptor {
	args.RequireCount(2)
	fast, slow := args.PositiveInt(0), args.PositiveInt(1)
	fastSma := namedIndicatorDescriptor("SMAIndicator", namedDescriptor("ClosePriceIndicator"), fast)
	slowSma := namedIndicatorDescriptor("SMAIndicator", namedDescriptor("ClosePriceIndicator"), slow)
	entry := NewComponentDescriptorBuilder().WithType("CrossedUpIndicatorRule").WithLabel("entry").AddComponent(fastSma).AddComponent(slowSma).Build()
	exit := NewComponentDescriptorBuilder().WithType("CrossedDownIndicatorRule").WithLabel("exit").AddComponent(fastSma).AddComponent(slowSma).Build()
	return NewComponentDescriptorBuilder().WithType("BaseStrategy").WithLabel(fmt.Sprintf("SMA(%d,%d)", fast, slow)).WithOrderedParameters([]ComponentParameter{{"unstableBars", slow}}).AddComponent(entry).AddComponent(exit).Build()
}

// WithDefaults 注册 ta4j 内置指标、规则、策略和绩效指标简写。
func (b *NamedAssetRegistryBuilder) WithDefaults() *NamedAssetRegistryBuilder {
	noFormat := NamedDescriptorFormatter(namedFormatterNone)
	b.mustRegister(NamedAssetIndicator, "ClosePrice", nil, func(args *NamedArguments) *ComponentDescriptor {
		args.RequireCount(0)
		return namedDescriptor("ClosePriceIndicator")
	}, namedClosePriceExpression)
	b.mustRegister(NamedAssetIndicator, "ClosePriceIndicator", nil, func(args *NamedArguments) *ComponentDescriptor {
		args.RequireCount(0)
		return namedDescriptor("ClosePriceIndicator")
	}, noFormat)
	for _, item := range []struct{ alias, typeName string }{{"SMA", "SMAIndicator"}, {"EMA", "EMAIndicator"}, {"RSI", "RSIIndicator"}} {
		alias, typeName := item.alias, item.typeName
		b.mustRegister(NamedAssetIndicator, alias, []string{"barCount"}, func(args *NamedArguments) *ComponentDescriptor { return namedMovingAverageIndicator(typeName, args) }, func(d *ComponentDescriptor, r *NamedAssetRegistry) (string, bool) {
			return namedMovingAverageExpression(alias, typeName, d, r)
		})
	}
	for _, item := range []struct{ alias, typeName string }{{"SmaCrossUp", "CrossedUpIndicatorRule"}, {"SmaCrossDown", "CrossedDownIndicatorRule"}} {
		alias, typeName := item.alias, item.typeName
		b.mustRegister(NamedAssetRule, alias, []string{"fast", "slow"}, func(args *NamedArguments) *ComponentDescriptor {
			args.RequireCount(2)
			fast := namedIndicatorDescriptor("SMAIndicator", namedDescriptor("ClosePriceIndicator"), args.PositiveInt(0))
			slow := namedIndicatorDescriptor("SMAIndicator", namedDescriptor("ClosePriceIndicator"), args.PositiveInt(1))
			return NewComponentDescriptorBuilder().WithType(typeName).AddComponent(fast).AddComponent(slow).Build()
		}, func(d *ComponentDescriptor, _ *NamedAssetRegistry) (string, bool) {
			return namedSmaCrossRuleExpression(alias, typeName, d, false)
		})
	}
	for _, item := range []struct{ alias, typeName string }{{"And", "AndRule"}, {"Or", "OrRule"}} {
		alias, typeName := item.alias, item.typeName
		b.mustRegister(NamedAssetRule, alias, []string{"left", "right"}, func(args *NamedArguments) *ComponentDescriptor { return namedCompositeRule(typeName, args) }, func(d *ComponentDescriptor, r *NamedAssetRegistry) (string, bool) {
			return namedCompositeRuleExpression(alias, typeName, d, r)
		})
		b.mustRegister(NamedAssetRule, typeName, []string{"left", "right"}, func(args *NamedArguments) *ComponentDescriptor { return namedCompositeRule(typeName, args) }, noFormat)
	}
	for _, item := range []struct{ alias, typeName string }{{"CrossedUp", "CrossedUpIndicatorRule"}, {"CrossedDown", "CrossedDownIndicatorRule"}, {"Over", "OverIndicatorRule"}, {"Under", "UnderIndicatorRule"}} {
		alias, typeName := item.alias, item.typeName
		b.mustRegister(NamedAssetRule, alias, []string{"indicator", "thresholdOrIndicator"}, func(args *NamedArguments) *ComponentDescriptor { return namedComparisonRule(typeName, args) }, func(d *ComponentDescriptor, r *NamedAssetRegistry) (string, bool) {
			return namedComparisonRuleExpression(alias, typeName, d, r)
		})
		b.mustRegister(NamedAssetRule, typeName, []string{"indicator", "thresholdOrIndicator"}, func(args *NamedArguments) *ComponentDescriptor { return namedComparisonRule(typeName, args) }, noFormat)
	}
	for _, item := range []struct{ alias, typeName, parameter string }{{"StopLoss", "StopLossRule", "lossPercentage"}, {"StopGain", "StopGainRule", "gainPercentage"}} {
		alias, typeName, parameter := item.alias, item.typeName, item.parameter
		b.mustRegister(NamedAssetRule, alias, []string{parameter}, func(args *NamedArguments) *ComponentDescriptor { return namedStopRule(typeName, parameter, args) }, func(d *ComponentDescriptor, _ *NamedAssetRegistry) (string, bool) {
			return namedStopRuleExpression(alias, typeName, parameter, d)
		})
		b.mustRegister(NamedAssetRule, typeName, []string{parameter}, func(args *NamedArguments) *ComponentDescriptor { return namedStopRule(typeName, parameter, args) }, noFormat)
	}
	b.mustRegister(NamedAssetStrategy, "SMA", []string{"fast", "slow"}, namedSmaStrategy, func(d *ComponentDescriptor, _ *NamedAssetRegistry) (string, bool) {
		return namedSmaStrategyExpression(d)
	})
	for _, criterion := range []struct{ alias, typeName string }{
		{"NetProfit", "org.ta4j.core.criteria.pnl.NetProfitCriterion"},
		{"GrossReturn", "org.ta4j.core.criteria.pnl.GrossReturnCriterion"},
		{"NetReturn", "org.ta4j.core.criteria.pnl.NetReturnCriterion"},
		{"MaximumDrawdown", "org.ta4j.core.criteria.drawdown.MaximumDrawdownCriterion"},
		{"ReturnOverMaxDrawdown", "org.ta4j.core.criteria.drawdown.ReturnOverMaxDrawdownCriterion"},
		{"SharpeRatio", "org.ta4j.core.criteria.SharpeRatioCriterion"},
		{"SortinoRatio", "org.ta4j.core.criteria.SortinoRatioCriterion"},
		{"TotalFees", "org.ta4j.core.criteria.commissions.TotalFeesCriterion"},
		{"NumberOfPositions", "org.ta4j.core.criteria.NumberOfPositionsCriterion"},
	} {
		alias, typeName := criterion.alias, criterion.typeName
		b.mustRegister(NamedAssetAnalysisCriterion, alias, nil, func(args *NamedArguments) *ComponentDescriptor {
			args.RequireCount(0)
			return namedDescriptor(typeName)
		}, func(d *ComponentDescriptor, _ *NamedAssetRegistry) (string, bool) {
			return namedCriterionExpression(alias, typeName, d)
		})
	}
	return b
}

// NamedToDescriptor 使用默认位置名称展开表达式。
func (r *NamedAssetRegistry) NamedToDescriptor(kind NamedAssetKind, expression string) (*ComponentDescriptor, error) {
	return r.NamedToDescriptorAt(kind, expression, strings.ToLower(kind.String()))
}

// NamedToDescriptorAt 在指定错误位置名称下展开表达式。
func (r *NamedAssetRegistry) NamedToDescriptorAt(kind NamedAssetKind, expression, location string) (descriptor *ComponentDescriptor, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			if recoveredErr, ok := recovered.(error); ok {
				err = recoveredErr
			} else {
				err = fmt.Errorf("%v", recovered)
			}
			descriptor = nil
		}
	}()
	if kind > NamedAssetAnalysisCriterion {
		return nil, errors.New("命名资产类型无效")
	}
	parser := newNamedParser(expression, location)
	parsed, err := parser.parseDocument()
	if err != nil {
		return nil, err
	}
	return r.namedResolve(kind, parsed, location), nil
}

func (r *NamedAssetRegistry) namedResolve(kind NamedAssetKind, parsed namedParsedExpression, location string) *ComponentDescriptor {
	binding := r.lookup[kind][parsed.alias]
	if binding == nil {
		if kind == NamedAssetStrategy && len(parsed.arguments) == 0 && strings.Contains(parsed.alias, "_") {
			return NewComponentDescriptorBuilder().WithType("NamedStrategy").WithLabel(parsed.alias).Build()
		}
		if kind == NamedAssetAnalysisCriterion && len(parsed.arguments) == 0 {
			return ComponentDescriptorTypeOnly(parsed.alias)
		}
		panic(fmt.Errorf("%s 处未知命名%s别名：%s", location, namedDisplayKind(kind), parsed.alias))
	}
	arguments := &NamedArguments{registry: r, binding: binding, arguments: append([]namedParsedArgument(nil), parsed.arguments...), location: location}
	return binding.factory(arguments)
}

func (r *NamedAssetRegistry) IsNamedRegistered(kind NamedAssetKind, alias string) bool {
	return r.lookup[kind][alias] != nil
}

// NamedToExpression 在识别到内建格式时返回紧凑表达式。
func (r *NamedAssetRegistry) NamedToExpression(kind NamedAssetKind, descriptor *ComponentDescriptor) (string, bool) {
	if descriptor == nil {
		return "", false
	}
	for _, binding := range r.bindings[kind] {
		if expression, ok := binding.formatter(descriptor, r); ok {
			return expression, true
		}
	}
	return "", false
}

// NamedAliases 按注册顺序返回某组件族的别名。
func (r *NamedAssetRegistry) NamedAliases(kind NamedAssetKind) []string {
	bindings := r.bindings[kind]
	result := make([]string, len(bindings))
	for i, binding := range bindings {
		result[i] = binding.alias
	}
	return result
}

// NamedSplitTopLevel 按顶层逗号切分表达式列表。
func (r *NamedAssetRegistry) SplitTopLevel(text string) ([]string, error) {
	if strings.TrimSpace(text) == "" {
		return []string{}, nil
	}
	return namedSplitTopLevel(text, "expression list")
}

type namedParsedExpression struct {
	alias     string
	arguments []namedParsedArgument
	source    string
}

type namedParsedArgument struct {
	expression *namedParsedExpression
	literal    string
	source     string
}

type namedParser struct {
	text     string
	runes    []rune
	index    int
	location string
}

func namedIsIdentifier(value string) bool {
	if value == "" {
		return false
	}
	for i, r := range []rune(value) {
		if i == 0 {
			if !(unicode.IsLetter(r) || r == '_' || r == '$') {
				return false
			}
		} else if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$' || r == '.') {
			return false
		}
	}
	return true
}

func namedIdentifierStart(r rune) bool { return unicode.IsLetter(r) || r == '_' || r == '$' }
func namedIdentifierPart(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$' || r == '.'
}

func newNamedParser(text, location string) *namedParser {
	trimmed := trimASCIISpace(text)
	return &namedParser{text: trimmed, runes: []rune(trimmed), location: location}
}

func (p *namedParser) eof() bool        { return p.index >= len(p.runes) }
func (p *namedParser) current() rune    { return p.runes[p.index] }
func (p *namedParser) peek(r rune) bool { return !p.eof() && p.current() == r }
func (p *namedParser) skipWhitespace() {
	for !p.eof() && unicode.IsSpace(p.current()) {
		p.index++
	}
}

func (p *namedParser) parseDocument() (namedParsedExpression, error) {
	if p.text == "" {
		return namedParsedExpression{}, fmt.Errorf("%s 处简写表达式为空", p.location)
	}
	parsed, err := p.parseExpression()
	if err != nil {
		return namedParsedExpression{}, err
	}
	p.skipWhitespace()
	if !p.eof() {
		return namedParsedExpression{}, fmt.Errorf("%s 处表达式存在多余尾部内容：%s", p.location, string(p.runes[p.index:]))
	}
	return parsed, nil
}

func (p *namedParser) parseIdentifier() (string, error) {
	if p.eof() || !namedIdentifierStart(p.current()) {
		near := "<end>"
		if !p.eof() {
			near = string(p.runes[p.index:])
		}
		return "", fmt.Errorf("%s 处需要标识符，实际为 %s", p.location, near)
	}
	start := p.index
	p.index++
	for !p.eof() && namedIdentifierPart(p.current()) {
		p.index++
	}
	return string(p.runes[start:p.index]), nil
}

func (p *namedParser) parseExpression() (namedParsedExpression, error) {
	p.skipWhitespace()
	start := p.index
	alias, err := p.parseIdentifier()
	if err != nil {
		return namedParsedExpression{}, err
	}
	p.skipWhitespace()
	var arguments []namedParsedArgument
	if p.peek('(') {
		p.index++
		arguments, err = p.parseArguments()
		if err != nil {
			return namedParsedExpression{}, err
		}
	}
	source := trimASCIISpace(string(p.runes[start:p.index]))
	return namedParsedExpression{alias: alias, arguments: arguments, source: source}, nil
}

func (p *namedParser) parseArguments() ([]namedParsedArgument, error) {
	var arguments []namedParsedArgument
	p.skipWhitespace()
	if p.peek(')') {
		p.index++
		return arguments, nil
	}
	for {
		argument, err := p.parseArgument()
		if err != nil {
			return nil, err
		}
		arguments = append(arguments, argument)
		p.skipWhitespace()
		if p.peek(',') {
			p.index++
			p.skipWhitespace()
			if p.peek(')') {
				return nil, fmt.Errorf("%s 处存在空参数", p.location)
			}
			continue
		}
		if p.peek(')') {
			p.index++
			return arguments, nil
		}
		near := "<end>"
		if !p.eof() {
			near = string(p.runes[p.index:])
		}
		return nil, fmt.Errorf("%s 处需要 ',' 或 ')'，实际为 %s", p.location, near)
	}
}

func (p *namedParser) parseArgument() (namedParsedArgument, error) {
	p.skipWhitespace()
	start := p.index
	if p.eof() {
		return namedParsedArgument{}, fmt.Errorf("%s 处缺少参数", p.location)
	}
	if p.peek('"') {
		literal, err := p.parseQuotedString()
		if err != nil {
			return namedParsedArgument{}, err
		}
		return namedParsedArgument{literal: literal, source: string(p.runes[start:p.index])}, nil
	}
	if namedIdentifierStart(p.current()) {
		token, _ := p.parseIdentifier()
		p.skipWhitespace()
		if p.peek('(') {
			p.index = start
			expression, err := p.parseExpression()
			if err != nil {
				return namedParsedArgument{}, err
			}
			copy := expression
			return namedParsedArgument{expression: &copy, source: expression.source}, nil
		}
		return namedParsedArgument{literal: token, source: token}, nil
	}
	for !p.eof() && p.current() != ',' && p.current() != ')' {
		p.index++
	}
	literal := trimASCIISpace(string(p.runes[start:p.index]))
	if literal == "" {
		return namedParsedArgument{}, fmt.Errorf("%s 处存在空参数", p.location)
	}
	return namedParsedArgument{literal: literal, source: literal}, nil
}

func (p *namedParser) parseQuotedString() (string, error) {
	var builder strings.Builder
	p.index++
	escaping := false
	for !p.eof() {
		r := p.current()
		p.index++
		if escaping {
			switch r {
			case '"', '\\', '/':
				builder.WriteRune(r)
			case 'b':
				builder.WriteRune('\b')
			case 'f':
				builder.WriteRune('\f')
			case 'n':
				builder.WriteRune('\n')
			case 'r':
				builder.WriteRune('\r')
			case 't':
				builder.WriteRune('\t')
			default:
				return "", fmt.Errorf("%s 处存在不支持的字符串转义：\\%c", p.location, r)
			}
			escaping = false
		} else if r == '\\' {
			escaping = true
		} else if r == '"' {
			return builder.String(), nil
		} else {
			builder.WriteRune(r)
		}
	}
	return "", fmt.Errorf("%s 处字符串未结束", p.location)
}

func namedSplitTopLevel(value, location string) ([]string, error) {
	var entries []string
	depth, start := 0, 0
	inString, escaping := false, false
	runes := []rune(value)
	add := func(raw string) error {
		trimmed := trimASCIISpace(raw)
		if trimmed == "" {
			return fmt.Errorf("%s 处存在空条目", location)
		}
		entries = append(entries, trimmed)
		return nil
	}
	for i, r := range runes {
		if inString {
			if escaping {
				escaping = false
			} else if r == '\\' {
				escaping = true
			} else if r == '"' {
				inString = false
			}
			continue
		}
		switch r {
		case '"':
			inString = true
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				return nil, fmt.Errorf("%s 处存在意外的 ')'", location)
			}
		case ',':
			if depth == 0 {
				if err := add(string(runes[start:i])); err != nil {
					return nil, err
				}
				start = i + 1
			}
		}
	}
	if inString {
		return nil, fmt.Errorf("%s 处字符串未结束", location)
	}
	if depth != 0 {
		return nil, fmt.Errorf("%s 处括号不平衡", location)
	}
	if err := add(string(runes[start:])); err != nil {
		return nil, err
	}
	return entries, nil
}

func namedDecimalPlainString(value decimal.Decimal) string {
	if value.IsZero() {
		return "0"
	}
	negative := value.IsNegative()
	abs := value.Abs()
	digits := abs.Coefficient().String()
	exponent := int(abs.Exponent())
	if negative {
		digits = "-" + digits
	}
	if exponent >= 0 {
		return digits + strings.Repeat("0", exponent)
	}
	scale := -exponent
	sign := ""
	unsigned := digits
	if strings.HasPrefix(unsigned, "-") {
		sign, unsigned = "-", unsigned[1:]
	}
	if len(unsigned) > scale {
		return sign + unsigned[:len(unsigned)-scale] + "." + unsigned[len(unsigned)-scale:]
	}
	return sign + "0." + strings.Repeat("0", scale-len(unsigned)) + unsigned
}

func namedDecimalText(value decimal.Decimal) string {
	if value.IsZero() {
		return "0"
	}
	negative := value.IsNegative()
	abs := value.Abs()
	digits := abs.Coefficient().String()
	precision := len(digits)
	scale := -int(abs.Exponent())
	adjusted := precision - 1 - scale
	prefix := ""
	if negative {
		prefix = "-"
	}
	if scale >= 0 && adjusted >= -6 {
		if scale == 0 {
			return prefix + digits
		}
		if precision > scale {
			return prefix + digits[:precision-scale] + "." + digits[precision-scale:]
		}
		return prefix + "0." + strings.Repeat("0", scale-precision) + digits
	}
	mantissa := digits
	if precision > 1 {
		mantissa = digits[:1] + "." + digits[1:]
	}
	sign := "-"
	if adjusted >= 0 {
		sign = "+"
	}
	if adjusted < 0 {
		adjusted = -adjusted
	}
	return prefix + mantissa + "E" + sign + strconv.Itoa(adjusted)
}

func namedNormalizeFiniteNumber(value, location string) string {
	trimmed := trimASCIISpace(value)
	if !jsonNumberPattern(trimmed) {
		panic(fmt.Errorf("%s 处数字参数无效：%s", location, trimmed))
	}
	parsed, err := decimal.NewFromString(trimmed)
	if err != nil {
		panic(fmt.Errorf("%s 处数字参数无效：%s", location, trimmed))
	}
	normalized := parsed
	if !normalized.IsZero() && normalized.Exponent() < 0 {
		coefficient := new(big.Int).Set(normalized.Coefficient())
		exponent := normalized.Exponent()
		ten := big.NewInt(10)
		for exponent < 0 {
			quotient, remainder := new(big.Int), new(big.Int)
			quotient.QuoRem(coefficient, ten, remainder)
			if remainder.Sign() != 0 {
				break
			}
			coefficient, exponent = quotient, exponent+1
		}
		normalized = decimal.NewFromBigInt(coefficient, exponent)
	}
	scale := -int(normalized.Exponent())
	if scale < 0 {
		scale = -scale
	}
	if scale <= 1024 {
		return namedDecimalPlainString(normalized)
	}
	return namedDecimalText(normalized)
}

func namedLooksNumeric(text string) bool {
	trimmed := trimASCIISpace(text)
	if before, ok := strings.CutSuffix(trimmed, "%"); ok {
		trimmed = trimASCIISpace(before)
	}
	return jsonNumberPattern(trimmed)
}

func namedIntegerLiteral(value string) bool {
	if value == "" {
		return false
	}
	i := 0
	if value[0] == '-' {
		i++
	}
	if i >= len(value) {
		return false
	}
	if value[i] == '0' {
		return i == len(value)-1
	}
	if value[i] < '1' || value[i] > '9' {
		return false
	}
	for i++; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}
