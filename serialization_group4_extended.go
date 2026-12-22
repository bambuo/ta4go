package ta

func registerGroup4SerializationFactories() {
	for _, typeName := range []string{"ElliottConfluenceIndicator", "ForwardForecastIndicator"} {
		serializationFactories.indicators[typeName] = func(_ *Series, descriptor *ComponentDescriptor) (Indicator, error) {
			return Indicator{}, indicatorSerializationUnsupportedReconstruction(descriptor.typeName)
		}
	}
}
