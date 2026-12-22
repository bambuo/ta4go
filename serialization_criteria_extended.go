package ta

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/biuware/ta4go/num"
)

func serializationReturnRepresentation(descriptor *ComponentDescriptor, key string, fallback ReturnRepresentation) (ReturnRepresentation, error) {
	value, ok := descriptor.parameters[key]
	if !ok || value == nil {
		return fallback, nil
	}
	switch strings.ToUpper(valueToString(value)) {
	case "PERCENTAGE":
		return PercentageReturn, nil
	case "DECIMAL":
		return DecimalReturn, nil
	case "MULTIPLICATIVE":
		return MultiplicativeReturn, nil
	case "LOG", "LOGARITHMIC":
		return LogarithmicReturn, nil
	default:
		return fallback, fmt.Errorf("%s 的收益表示无效：%v", descriptor.typeName, value)
	}
}

func serializationFloatParameter(descriptor *ComponentDescriptor, key string, fallback float64) (float64, error) {
	value, ok := descriptor.parameters[key]
	if !ok || value == nil {
		return fallback, nil
	}
	parsed, err := strconv.ParseFloat(strings.TrimSpace(valueToString(value)), 64)
	if err != nil {
		return fallback, fmt.Errorf("%s 的参数 %s 无效：%w", descriptor.typeName, key, err)
	}
	return parsed, nil
}

func registerCriterionNoPayload(typeName string, factory func() Criterion) {
	serializationFactories.criteria[typeName] = func(descriptor *ComponentDescriptor) (Criterion, error) {
		if len(descriptor.components) != 0 || len(descriptor.parameters) != 0 {
			return nil, fmt.Errorf("%s 不接受参数或子组件", typeName)
		}
		return factory(), nil
	}
}

func registerExtendedCriterionSerializationFactories() {
	for _, item := range []struct {
		typeName string
		factory  func() Criterion
	}{
		{"GrossProfitCriterion", GrossProfitCriterion},
		{"GrossLossCriterion", GrossLossCriterion},
		{"GrossProfitLossCriterion", GrossProfitLossCriterion},
		{"GrossAverageProfitCriterion", GrossAverageProfitCriterion},
		{"GrossAverageLossCriterion", GrossAverageLossCriterion},
		{"GrossProfitLossRatioCriterion", GrossProfitLossRatioCriterion},
		{"NetProfitCriterion", NetProfitCriterion},
		{"NetLossCriterion", NetLossCriterion},
		{"NetProfitLossCriterion", NetProfitLossCriterion},
		{"NetAverageProfitCriterion", NetAverageProfitCriterion},
		{"NetAverageLossCriterion", NetAverageLossCriterion},
		{"NetProfitLossRatioCriterion", NetProfitLossRatioCriterion},
		{"MaxConsecutiveProfitCriterion", MaxConsecutiveProfitCriterion},
		{"MaxConsecutiveLossCriterion", MaxConsecutiveLossCriterion},
		{"MaxPositionNetProfitCriterion", MaxPositionNetProfitCriterion},
		{"MaxPositionNetLossCriterion", MaxPositionNetLossCriterion},
		{"NumberOfBarsCriterion", NumberOfBarsCriterion},
		{"NumberOfWinningPositionsCriterion", NumberOfWinningPositionsCriterion},
		{"NumberOfLosingPositionsCriterion", NumberOfLosingPositionsCriterion},
		{"NumberOfBreakEvenPositionsCriterion", NumberOfBreakEvenPositionsCriterion},
		{"PositionDurationCriterion", PositionDurationCriterion},
		{"OpenPositionCostBasisCriterion", OpenPositionCostBasisCriterion},
		{"OpenPositionUnrealizedProfitCriterion", OpenPositionUnrealizedProfitCriterion},
		{"TotalFeesCriterion", TotalFeesCriterion},
		{"CommissionsCriterion", CommissionsCriterion},
		{"MaximumDrawdownCriterion", func() Criterion { return MaximumDrawdownCriterion() }},
		{"MaximumAbsoluteDrawdownCriterion", func() Criterion { return MaximumAbsoluteDrawdownCriterion() }},
		{"MaximumDrawdownBarLengthCriterion", func() Criterion { return MaximumDrawdownBarLengthCriterion() }},
	} {
		registerCriterionNoPayload(item.typeName, item.factory)
	}

	for _, item := range []struct {
		typeName string
		gross    bool
	}{
		{"GrossProfitLossPercentageCriterion", true},
		{"NetProfitLossPercentageCriterion", false},
	} {
		serializationFactories.criteria[item.typeName] = func(descriptor *ComponentDescriptor) (Criterion, error) {
			if len(descriptor.components) != 0 {
				return nil, fmt.Errorf("%s 不接受子组件", descriptor.typeName)
			}
			representation, err := serializationReturnRepresentation(descriptor, "representation", MultiplicativeReturn)
			if err != nil {
				return nil, err
			}
			if item.gross {
				return GrossProfitLossPercentageCriterion(representation), nil
			}
			return NetProfitLossPercentageCriterion(representation), nil
		}
	}

	for _, item := range []struct {
		typeName string
		gross    bool
	}{
		{"GrossReturnCriterion", true},
		{"NetReturnCriterion", false},
	} {
		serializationFactories.criteria[item.typeName] = func(descriptor *ComponentDescriptor) (Criterion, error) {
			if len(descriptor.components) != 0 {
				return nil, fmt.Errorf("%s 不接受子组件", descriptor.typeName)
			}
			representation, err := serializationReturnRepresentation(descriptor, "representation", MultiplicativeReturn)
			if err != nil {
				return nil, err
			}
			if item.gross {
				return GrossReturnCriterion(representation).Calculate, nil
			}
			return NetReturnCriterion(representation).Calculate, nil
		}
	}
	for _, typeName := range []string{
		"org.ta4j.core.criteria.pnl.GrossReturnCriterion",
		"org.ta4j.core.criteria.pnl.NetReturnCriterion",
	} {
		serializationFactories.criteria[typeName] = serializationFactories.criteria[strings.TrimPrefix(typeName, "org.ta4j.core.criteria.pnl.")]
	}

	serializationFactories.criteria["NumberOfPositionsCriterion"] = func(descriptor *ComponentDescriptor) (Criterion, error) {
		if len(descriptor.components) != 0 {
			return nil, errors.New("NumberOfPositionsCriterion 不接受子组件")
		}
		status := PositionsClosed
		if value, ok := descriptor.parameters["statusFilter"]; ok {
			switch strings.ToUpper(valueToString(value)) {
			case "CLOSED":
				status = PositionsClosed
			case "OPEN":
				status = PositionsOpen
			case "ALL":
				status = PositionsAll
			default:
				return nil, fmt.Errorf("未知持仓状态过滤：%v", value)
			}
		}
		return NumberOfPositionsCriterion(status), nil
	}
	serializationFactories.criteria["NumberOfConsecutivePositionsCriterion"] = func(descriptor *ComponentDescriptor) (Criterion, error) {
		if len(descriptor.components) != 0 {
			return nil, errors.New("NumberOfConsecutivePositionsCriterion 不接受子组件")
		}
		filter := strings.ToUpper(valueToString(descriptor.parameters["positionFilter"]))
		if filter != "PROFIT" && filter != "LOSS" {
			return nil, fmt.Errorf("未知持仓过滤：%v", descriptor.parameters["positionFilter"])
		}
		return NumberOfConsecutivePositionsCriterion(filter == "PROFIT"), nil
	}
	serializationFactories.criteria["PositionsRatioCriterion"] = func(descriptor *ComponentDescriptor) (Criterion, error) {
		if len(descriptor.components) != 0 {
			return nil, errors.New("PositionsRatioCriterion 不接受子组件")
		}
		filter := strings.ToUpper(valueToString(descriptor.parameters["positionFilter"]))
		if filter != "PROFIT" && filter != "LOSS" {
			return nil, fmt.Errorf("未知持仓过滤：%v", descriptor.parameters["positionFilter"])
		}
		representation, err := serializationReturnRepresentation(descriptor, "returnRepresentation", DecimalReturn)
		if err != nil {
			return nil, err
		}
		return PositionsRatioCriterion(filter == "PROFIT", representation), nil
	}

	serializationFactories.criteria["AverageReturnPerBarCriterion"] = func(descriptor *ComponentDescriptor) (Criterion, error) {
		representation, err := serializationReturnRepresentation(descriptor, "returnRepresentation", MultiplicativeReturn)
		if err != nil {
			return nil, err
		}
		return AverageReturnPerBarCriterion(representation), nil
	}
	serializationFactories.criteria["InPositionPercentageCriterion"] = func(descriptor *ComponentDescriptor) (Criterion, error) {
		representation, err := serializationReturnRepresentation(descriptor, "returnRepresentation", DecimalReturn)
		if err != nil {
			return nil, err
		}
		return InPositionPercentageCriterion(representation), nil
	}
	serializationFactories.criteria["CommissionsImpactPercentageCriterion"] = func(descriptor *ComponentDescriptor) (Criterion, error) {
		representation, err := serializationReturnRepresentation(descriptor, "returnRepresentation", DecimalReturn)
		if err != nil {
			return nil, err
		}
		return CommissionsImpactPercentageCriterion(representation), nil
	}
	serializationFactories.criteria["ReturnOverMaxDrawdownCriterion"] = func(descriptor *ComponentDescriptor) (Criterion, error) {
		representation, err := serializationReturnRepresentation(descriptor, "representation", DecimalReturn)
		if err != nil {
			return nil, err
		}
		return ReturnOverMaxDrawdownCriterion(representation), nil
	}
	serializationFactories.criteria["ReturnOnCapitalCriterion"] = func(descriptor *ComponentDescriptor) (Criterion, error) {
		capital, err := serializationNumParameter(nil, descriptor, "capital")
		if err != nil {
			return nil, err
		}
		return ReturnOnCapitalCriterion(capital), nil
	}
	serializationFactories.criteria["LinearTransactionCostCriterion"] = func(descriptor *ComponentDescriptor) (Criterion, error) {
		initial, err := serializationNumParameter(nil, descriptor, "initialAmount")
		if err != nil {
			return nil, err
		}
		a, err := serializationNumParameter(nil, descriptor, "a")
		if err != nil {
			return nil, err
		}
		b, err := serializationNumParameter(nil, descriptor, "b")
		if err != nil {
			return nil, err
		}
		return LinearTransactionCostCriterion(initial, a, b), nil
	}
	serializationFactories.criteria["ProcessCapabilityCriterion"] = func(descriptor *ComponentDescriptor) (Criterion, error) {
		lower, err := serializationNumParameter(nil, descriptor, "lsl")
		if err != nil {
			return nil, err
		}
		var upper *num.Num
		if _, ok := descriptor.parameters["usl"]; ok {
			value, err := serializationNumParameter(nil, descriptor, "usl")
			if err != nil {
				return nil, err
			}
			upper = &value
		}
		return ProcessCapabilityCriterion(lower, upper), nil
	}
	serializationFactories.criteria["ValueAtRiskCriterion"] = func(descriptor *ComponentDescriptor) (Criterion, error) {
		confidence, err := serializationFloatParameter(descriptor, "confidence", 0)
		if err != nil {
			return nil, err
		}
		representation, err := serializationReturnRepresentation(descriptor, "returnRepresentation", DecimalReturn)
		if err != nil {
			return nil, err
		}
		return ValueAtRiskCriterion(confidence, representation), nil
	}
	serializationFactories.criteria["ExpectedShortfallCriterion"] = func(descriptor *ComponentDescriptor) (Criterion, error) {
		confidence, err := serializationFloatParameter(descriptor, "confidence", 0)
		if err != nil {
			return nil, err
		}
		representation, err := serializationReturnRepresentation(descriptor, "returnRepresentation", DecimalReturn)
		if err != nil {
			return nil, err
		}
		return ExpectedShortfallCriterion(confidence, representation), nil
	}
	serializationFactories.criteria["OmegaRatioCriterion"] = func(descriptor *ComponentDescriptor) (Criterion, error) {
		threshold, err := serializationNumParameter(nil, descriptor, "threshold")
		if err != nil {
			return nil, err
		}
		representation, err := serializationReturnRepresentation(descriptor, "returnRepresentation", DecimalReturn)
		if err != nil {
			return nil, err
		}
		return OmegaRatioCriterion(threshold, representation), nil
	}
	serializationFactories.criteria["MonteCarloMaximumDrawdownCriterion"] = func(descriptor *ComponentDescriptor) (Criterion, error) {
		if len(descriptor.components) != 0 {
			return nil, errors.New("MonteCarloMaximumDrawdownCriterion 不接受子组件")
		}
		return MonteCarloMaximumDrawdownCriterion(), nil
	}
	for _, item := range []struct {
		typeName string
		annual   bool
	}{{"SharpeRatioCriterion", true}, {"SortinoRatioCriterion", false}} {
		serializationFactories.criteria[item.typeName] = func(descriptor *ComponentDescriptor) (Criterion, error) {
			if len(descriptor.components) != 0 {
				return nil, fmt.Errorf("%s 不接受子组件", item.typeName)
			}
			rate, err := serializationFloatParameter(descriptor, "annualRiskFreeRate", 0)
			if err != nil {
				return nil, err
			}
			settings := RatioSettings{AnnualRiskFreeRate: num.Double(rate)}
			if item.annual {
				return SharpeRatioCriterion(settings), nil
			}
			return SortinoRatioCriterion(settings), nil
		}
	}
	for typeName, factory := range serializationFactories.criteria {
		if strings.Contains(typeName, ".") || factory == nil {
			continue
		}
		if qualified := qualifiedCriterionType(typeName); qualified != "" {
			if _, exists := serializationFactories.criteria[qualified]; !exists {
				serializationFactories.criteria[qualified] = factory
			}
		}
	}
}

func qualifiedCriterionType(typeName string) string {
	pnl := map[string]bool{
		"GrossProfitCriterion": true, "GrossLossCriterion": true, "GrossProfitLossCriterion": true,
		"GrossProfitLossPercentageCriterion": true, "GrossAverageProfitCriterion": true, "GrossAverageLossCriterion": true,
		"GrossProfitLossRatioCriterion": true, "NetProfitCriterion": true, "NetLossCriterion": true,
		"NetProfitLossCriterion": true, "NetProfitLossPercentageCriterion": true, "NetAverageProfitCriterion": true,
		"NetAverageLossCriterion": true, "NetProfitLossRatioCriterion": true, "GrossReturnCriterion": true,
		"NetReturnCriterion": true, "MaxConsecutiveProfitCriterion": true, "MaxConsecutiveLossCriterion": true,
		"MaxPositionNetProfitCriterion": true, "MaxPositionNetLossCriterion": true, "ReturnOnCapitalCriterion": true,
	}
	if pnl[typeName] {
		return "org.ta4j.core.criteria.pnl." + typeName
	}
	drawdown := map[string]bool{
		"MaximumDrawdownCriterion": true, "MaximumAbsoluteDrawdownCriterion": true,
		"MaximumDrawdownBarLengthCriterion": true, "MonteCarloMaximumDrawdownCriterion": true,
		"ReturnOverMaxDrawdownCriterion": true,
	}
	if drawdown[typeName] {
		return "org.ta4j.core.criteria.drawdown." + typeName
	}
	commissions := map[string]bool{"CommissionsCriterion": true, "CommissionsImpactPercentageCriterion": true, "TotalFeesCriterion": true}
	if commissions[typeName] {
		return "org.ta4j.core.criteria.commissions." + typeName
	}
	helpers := map[string]bool{
		"AverageCriterion": true, "RelativeStandardDeviationCriterion": true, "StandardDeviationCriterion": true,
		"StandardErrorCriterion": true, "VarianceCriterion": true,
	}
	if helpers[typeName] {
		return "org.ta4j.core.criteria.helpers." + typeName
	}
	if strings.HasSuffix(typeName, "Criterion") {
		return "org.ta4j.core.criteria." + typeName
	}
	return ""
}
