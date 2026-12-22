package ta

func compressionNumeric(inner *ComponentDescriptor) *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("NumericIndicator").AddComponent(inner).Build()
}

func compressionBinary(operation string, left, right *ComponentDescriptor) *ComponentDescriptor {
	return compressionNumeric(NewComponentDescriptorBuilder().WithType("BinaryOperationIndicator").
		WithOrderedParameters([]ComponentParameter{{"operation", operation}}).
		AddComponent(left).AddComponent(right).Build())
}

func compressionConstant(value string) *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("ConstantIndicator").
		WithOrderedParameters([]ComponentParameter{{"value", value}}).Build()
}

func compressionDescriptor(s *Series, period, percentile int) *ComponentDescriptor {
	closeNumeric := compressionNumeric(ComponentDescriptorTypeOnly("ClosePriceIndicator"))
	atrNumeric := compressionNumeric(s.ATR(period).serializationChild())
	atrPercent := compressionBinary("MULTIPLY", compressionBinary("DIVIDE", atrNumeric, ComponentDescriptorTypeOnly("ClosePriceIndicator")), compressionConstant("100"))

	sma := compressionNumeric(NewComponentDescriptorBuilder().WithType("SMAIndicator").
		WithOrderedParameters([]ComponentParameter{{"barCount", period}}).AddComponent(closeNumeric).Build())
	smaTwice := compressionNumeric(sma)
	std := compressionNumeric(NewComponentDescriptorBuilder().WithType("StandardDeviationIndicator").
		WithOrderedParameters([]ComponentParameter{{"barCount", period}, {"sampleType", "POPULATION"}}).
		AddComponent(closeNumeric).Build())
	width := compressionBinary("MULTIPLY", std, compressionConstant("2"))
	upper := compressionBinary("PLUS", smaTwice, width)
	lower := compressionBinary("MINUS", smaTwice, width)
	bollingerPercent := compressionBinary("MULTIPLY", compressionBinary("DIVIDE", compressionBinary("MINUS", upper, lower), smaTwice), compressionConstant("100"))

	donchianUpper := compressionNumeric(NewComponentDescriptorBuilder().WithType("DonchianChannelUpperIndicator").
		WithOrderedParameters([]ComponentParameter{{"barCount", period}}).Build())
	donchianLower := compressionNumeric(NewComponentDescriptorBuilder().WithType("DonchianChannelLowerIndicator").
		WithOrderedParameters([]ComponentParameter{{"barCount", period}}).Build())
	donchianMiddle := compressionNumeric(NewComponentDescriptorBuilder().WithType("DonchianChannelMiddleIndicator").
		WithOrderedParameters([]ComponentParameter{{"barCount", period}}).Build())
	donchianPercent := compressionBinary("MULTIPLY",
		compressionBinary("DIVIDE", compressionBinary("MINUS", donchianUpper, donchianLower), donchianMiddle),
		compressionConstant("100"))

	return NewComponentDescriptorBuilder().WithType("CompressionIndicator").
		WithOrderedParameters([]ComponentParameter{{"barCount", period}, {"percentileBarCount", percentile}}).
		AddComponent(atrPercent).AddComponent(bollingerPercent).AddComponent(donchianPercent).Build()
}
