package ta

import (
	"encoding/json"
	"strconv"
	"strings"
)

func namedIsClosePrice(descriptor *ComponentDescriptor) bool {
	return descriptor != nil && descriptor.typeName == "ClosePriceIndicator" && len(descriptor.components) == 0
}

func namedClosePriceExpression(descriptor *ComponentDescriptor, _ *NamedAssetRegistry) (string, bool) {
	if descriptor != nil && descriptor.typeName == "ClosePriceIndicator" && len(descriptor.components) == 0 && len(descriptor.parameters) == 0 {
		return "ClosePrice", true
	}
	return "", false
}

func namedIntParameter(descriptor *ComponentDescriptor, key string) (int, bool) {
	if descriptor == nil {
		return 0, false
	}
	value, ok := descriptor.parameters[key]
	if !ok || value == nil {
		return 0, false
	}
	switch number := value.(type) {
	case int:
		return number, true
	case int64:
		return int(number), true
	case json.Number:
		parsed, err := strconv.Atoi(number.String())
		return parsed, err == nil
	case float64:
		return int(number), true
	case string:
		parsed, err := strconv.Atoi(number)
		return parsed, err == nil
	default:
		parsed, err := strconv.Atoi(strings.TrimSpace(valueToString(value)))
		return parsed, err == nil
	}
}

func valueToString(value any) string {
	if text, ok := serializationNumberText(value); ok {
		return text
	}
	return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(strings.TrimPrefix(strings.TrimSpace(toStringFallback(value)), ""), "\n", ""), "\t", ""))
}

func toStringFallback(value any) string {
	switch item := value.(type) {
	case string:
		return item
	case bool:
		if item {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func namedMovingAverageExpression(alias, typeName string, descriptor *ComponentDescriptor, registry *NamedAssetRegistry) (string, bool) {
	if descriptor == nil || descriptor.typeName != typeName || len(descriptor.components) != 1 {
		return "", false
	}
	barCount, ok := namedIntParameter(descriptor, "barCount")
	if !ok {
		return "", false
	}
	base := descriptor.components[0]
	if namedIsClosePrice(base) {
		return alias + "(" + strconv.Itoa(barCount) + ")", true
	}
	baseExpression, ok := registry.NamedToExpression(NamedAssetIndicator, base)
	if !ok {
		return "", false
	}
	return alias + "(" + baseExpression + "," + strconv.Itoa(barCount) + ")", true
}

func namedIndicatorOrConstantExpression(descriptor *ComponentDescriptor, registry *NamedAssetRegistry) (string, bool) {
	if descriptor != nil && descriptor.typeName == "ConstantIndicator" {
		if value, ok := descriptor.parameters["value"]; ok && value != nil {
			return valueToString(value), true
		}
	}
	return registry.NamedToExpression(NamedAssetIndicator, descriptor)
}

func namedComparisonRuleExpression(alias, typeName string, descriptor *ComponentDescriptor, registry *NamedAssetRegistry) (string, bool) {
	if descriptor == nil || descriptor.typeName != typeName || len(descriptor.components) != 2 {
		return "", false
	}
	first, ok1 := registry.NamedToExpression(NamedAssetIndicator, descriptor.components[0])
	second, ok2 := namedIndicatorOrConstantExpression(descriptor.components[1], registry)
	if !ok1 || !ok2 {
		return "", false
	}
	return alias + "(" + first + "," + second + ")", true
}

func namedCompositeRuleExpression(alias, typeName string, descriptor *ComponentDescriptor, registry *NamedAssetRegistry) (string, bool) {
	if descriptor == nil || descriptor.typeName != typeName || len(descriptor.components) != 2 {
		return "", false
	}
	first, ok1 := registry.NamedToExpression(NamedAssetRule, descriptor.components[0])
	second, ok2 := registry.NamedToExpression(NamedAssetRule, descriptor.components[1])
	if !ok1 || !ok2 {
		return "", false
	}
	return alias + "(" + first + "," + second + ")", true
}

func namedSimpleSmaBarCount(descriptor *ComponentDescriptor) (int, bool) {
	if descriptor == nil || descriptor.typeName != "SMAIndicator" || len(descriptor.components) != 1 || !namedIsClosePrice(descriptor.components[0]) {
		return 0, false
	}
	return namedIntParameter(descriptor, "barCount")
}

func namedSmaCrossRuleExpression(alias, typeName string, descriptor *ComponentDescriptor, reverse bool) (string, bool) {
	if descriptor == nil || descriptor.typeName != typeName || len(descriptor.components) != 2 {
		return "", false
	}
	first, second := descriptor.components[0], descriptor.components[1]
	if reverse {
		first, second = second, first
	}
	fast, ok1 := namedSimpleSmaBarCount(first)
	slow, ok2 := namedSimpleSmaBarCount(second)
	if !ok1 || !ok2 {
		return "", false
	}
	return alias + "(" + strconv.Itoa(fast) + "," + strconv.Itoa(slow) + ")", true
}

func namedStopRuleExpression(alias, typeName, parameter string, descriptor *ComponentDescriptor) (string, bool) {
	if descriptor == nil || descriptor.typeName != typeName || len(descriptor.components) != 1 || !namedIsClosePrice(descriptor.components[0]) {
		return "", false
	}
	value, ok := descriptor.parameters[parameter]
	if !ok || value == nil {
		return "", false
	}
	return alias + "(" + valueToString(value) + ")", true
}

func namedSmaStrategyExpression(descriptor *ComponentDescriptor) (string, bool) {
	if descriptor == nil || descriptor.typeName != "BaseStrategy" || len(descriptor.components) != 2 {
		return "", false
	}
	entry, exit := descriptor.components[0], descriptor.components[1]
	if entry == nil || exit == nil || entry.label != "entry" || exit.label != "exit" {
		return "", false
	}
	if entry.typeName != "CrossedUpIndicatorRule" || exit.typeName != "CrossedDownIndicatorRule" {
		return "", false
	}
	if len(entry.components) != 2 || len(exit.components) != 2 {
		return "", false
	}
	entryFast, ok1 := namedSimpleSmaBarCount(entry.components[0])
	entrySlow, ok2 := namedSimpleSmaBarCount(entry.components[1])
	exitFast, ok3 := namedSimpleSmaBarCount(exit.components[0])
	exitSlow, ok4 := namedSimpleSmaBarCount(exit.components[1])
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return "", false
	}
	same := entryFast == exitFast && entrySlow == exitSlow
	reversed := entryFast == exitSlow && entrySlow == exitFast
	if !same && !reversed {
		return "", false
	}
	return "SMA(" + strconv.Itoa(entryFast) + "," + strconv.Itoa(entrySlow) + ")", true
}

func namedCriterionExpression(alias, typeName string, descriptor *ComponentDescriptor) (string, bool) {
	if descriptor == nil || len(descriptor.parameters) != 0 || len(descriptor.components) != 0 {
		return "", false
	}
	simple := typeName[strings.LastIndex(typeName, ".")+1:]
	if descriptor.typeName == typeName || descriptor.typeName == simple || strings.HasSuffix(descriptor.typeName, "."+simple) {
		return alias, true
	}
	return "", false
}
