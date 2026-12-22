package ta

// ElliottImpulseAssessment 保存当前推动浪评估的阶段、分段区间、起点与方向。
type ElliottImpulseAssessment struct {
	Phase      ElliottPhase
	Segment    []ElliottSwing
	StartIndex int
	Rising     bool
}

type elliottCycleAssessment struct {
	impulse         ElliottImpulseAssessment
	correction      []ElliottSwing
	correctivePhase ElliottPhase
}

// ElliottPhaseIndicator 按逐根摆动快照确定唯一 Elliott 阶段。
type ElliottPhaseIndicator struct {
	swingIndicator     *ElliottSwingIndicator
	fibonacciValidator *ElliottFibonacciValidator
	values             []ElliottPhase
	unstableBars       int
}

func NewElliottPhaseIndicator(swingIndicator *ElliottSwingIndicator) *ElliottPhaseIndicator {
	if swingIndicator == nil || swingIndicator.series == nil {
		panic("Elliott 阶段指标需要摆动来源")
	}
	prototype := elliottSeriesPrototype(swingIndicator.series)
	return NewElliottPhaseIndicatorWithValidator(swingIndicator, NewElliottFibonacciValidator(prototype))
}

func NewElliottPhaseIndicatorWithValidator(swingIndicator *ElliottSwingIndicator, validator *ElliottFibonacciValidator) *ElliottPhaseIndicator {
	if swingIndicator == nil || swingIndicator.series == nil {
		panic("Elliott 阶段指标需要摆动来源")
	}
	if validator == nil {
		panic("Elliott 阶段指标需要斐波那契验证器")
	}
	owned := swingIndicator.Copy()
	x := &ElliottPhaseIndicator{
		swingIndicator: owned, fibonacciValidator: validator, values: make([]ElliottPhase, owned.series.Len()), unstableBars: owned.UnstableBars(),
	}
	for i := range x.values {
		x.values[i] = x.calculate(i)
	}
	return x
}

func (x *ElliottPhaseIndicator) Value(index int) ElliottPhase { return x.values[index] }
func (x *ElliottPhaseIndicator) UnstableBars() int            { return x.unstableBars }
func (x *ElliottPhaseIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("ElliottPhaseIndicator").
		AddComponent(x.swingIndicator.SerializationDescriptor()).Build()
}

func (x *ElliottPhaseIndicator) Series() *Series {
	if x == nil || x.swingIndicator == nil {
		return nil
	}
	return x.swingIndicator.series
}

func (x *ElliottPhaseIndicator) SwingIndicator() *ElliottSwingIndicator {
	return x.swingIndicator.Copy()
}

func (x *ElliottPhaseIndicator) Metadata(index int) ElliottSwingMetadata {
	prototype := elliottSeriesPrototype(x.swingIndicator.series)
	return NewElliottSwingMetadata(x.swingIndicator.snapshots[index], prototype)
}

func (x *ElliottPhaseIndicator) calculate(index int) ElliottPhase {
	metadata := x.Metadata(index)
	if !metadata.IsValid() || metadata.IsEmpty() {
		return ElliottNone
	}
	cycle := x.assessCycle(metadata)
	if !cycle.impulse.Phase.IsImpulse() {
		return ElliottNone
	}
	if cycle.correctivePhase.IsCorrective() {
		return cycle.correctivePhase
	}
	return cycle.impulse.Phase
}

func (x *ElliottPhaseIndicator) ImpulseSwings(index int) []ElliottSwing {
	metadata := x.Metadata(index)
	if !metadata.IsValid() {
		return []ElliottSwing{}
	}
	return cloneElliottSwings(x.assessCycle(metadata).impulse.Segment)
}

func (x *ElliottPhaseIndicator) CorrectiveSwings(index int) []ElliottSwing {
	metadata := x.Metadata(index)
	if !metadata.IsValid() {
		return []ElliottSwing{}
	}
	cycle := x.assessCycle(metadata)
	if cycle.impulse.Phase != ElliottWave5 || !cycle.correctivePhase.IsCorrective() {
		return []ElliottSwing{}
	}
	length := cycle.correctivePhase.CorrectiveIndex()
	return cloneElliottSwings(cycle.correction[:min(length, len(cycle.correction))])
}

func (x *ElliottPhaseIndicator) IsImpulseConfirmed(index int) bool {
	metadata := x.Metadata(index)
	return metadata.IsValid() && x.assessCycle(metadata).impulse.Phase == ElliottWave5
}

func (x *ElliottPhaseIndicator) IsCorrectiveConfirmed(index int) bool {
	metadata := x.Metadata(index)
	return metadata.IsValid() && x.assessCycle(metadata).correctivePhase == ElliottCorrectiveC
}

// AssessImpulse 返回完整周期评估中当前周期的推动浪结果。
func (x *ElliottPhaseIndicator) AssessImpulse(metadata ElliottSwingMetadata) ElliottImpulseAssessment {
	return x.assessCycle(metadata).impulse
}

func (x *ElliottPhaseIndicator) assessCycle(metadata ElliottSwingMetadata) elliottCycleAssessment {
	startIndex, maxIterations, iterations := 0, metadata.Size(), 0
	for {
		if iterations >= maxIterations {
			return elliottCycleAssessment{
				impulse:    ElliottImpulseAssessment{Phase: ElliottNone, Segment: []ElliottSwing{}, StartIndex: startIndex, Rising: true},
				correction: []ElliottSwing{}, correctivePhase: ElliottNone,
			}
		}
		iterations++
		impulse := x.assessImpulseAt(metadata, startIndex)
		if impulse.Phase != ElliottWave5 {
			return elliottCycleAssessment{impulse: impulse, correction: []ElliottSwing{}, correctivePhase: ElliottNone}
		}
		correctionStart := startIndex + len(impulse.Segment)
		if metadata.Size() <= correctionStart {
			return elliottCycleAssessment{impulse: impulse, correction: []ElliottSwing{}, correctivePhase: ElliottNone}
		}
		correctionEnd := min(correctionStart+3, metadata.Size())
		correction := metadata.SubList(correctionStart, correctionEnd)
		correctivePhase := x.EvaluateCorrective(correction, impulse.Rising)
		if correctivePhase == ElliottCorrectiveC && metadata.Size() > correctionEnd {
			startIndex = correctionEnd
			continue
		}
		if !correctivePhase.IsCorrective() {
			return elliottCycleAssessment{impulse: impulse, correction: []ElliottSwing{}, correctivePhase: ElliottNone}
		}
		return elliottCycleAssessment{impulse: impulse, correction: correction, correctivePhase: correctivePhase}
	}
}

func (x *ElliottPhaseIndicator) assessImpulseAt(metadata ElliottSwingMetadata, startIndex int) ElliottImpulseAssessment {
	if !metadata.IsValid() || metadata.IsEmpty() || startIndex < 0 || startIndex >= metadata.Size() {
		return ElliottImpulseAssessment{Phase: ElliottNone, Segment: []ElliottSwing{}, StartIndex: startIndex, Rising: true}
	}
	endIndex := min(startIndex+5, metadata.Size())
	segment := metadata.SubList(startIndex, endIndex)
	phase := x.EvaluateImpulse(segment)
	rising := len(segment) > 0 && segment[0].IsRising()
	return ElliottImpulseAssessment{Phase: phase, Segment: segment, StartIndex: startIndex, Rising: rising}
}

func validElliottPriceSwing(swing ElliottSwing) bool {
	return !swing.FromPrice.IsNaN() && !swing.ToPrice.IsNaN()
}

func (x *ElliottPhaseIndicator) EvaluateImpulse(swings []ElliottSwing) ElliottPhase {
	if len(swings) == 0 {
		return ElliottNone
	}
	wave1 := swings[0]
	if !validElliottPriceSwing(wave1) {
		return ElliottNone
	}
	rising := wave1.IsRising()
	phase := ElliottWave1
	if len(swings) < 2 {
		return phase
	}
	wave2 := swings[1]
	if !x.IsWaveTwoValid(wave1, wave2, rising) {
		return phase
	}
	phase = ElliottWave2
	if len(swings) < 3 {
		return phase
	}
	wave3 := swings[2]
	if !x.IsWaveThreeValid(wave1, wave3, rising) {
		return phase
	}
	phase = ElliottWave3
	if len(swings) < 4 {
		return phase
	}
	wave4 := swings[3]
	if !x.IsWaveFourValid(wave1, wave3, wave4, rising) {
		return phase
	}
	phase = ElliottWave4
	if len(swings) < 5 {
		return phase
	}
	wave5 := swings[4]
	if !x.IsWaveFiveValid(wave1, wave3, wave5, rising) {
		return phase
	}
	return ElliottWave5
}

func (x *ElliottPhaseIndicator) EvaluateCorrective(correction []ElliottSwing, impulseRising bool) ElliottPhase {
	if len(correction) == 0 {
		return ElliottNone
	}
	waveA := correction[0]
	if !validElliottPriceSwing(waveA) || waveA.IsRising() == impulseRising {
		return ElliottNone
	}
	phase := ElliottCorrectiveA
	if len(correction) < 2 {
		return phase
	}
	waveB := correction[1]
	if !x.IsWaveBValid(waveA, waveB, impulseRising) {
		return phase
	}
	phase = ElliottCorrectiveB
	if len(correction) < 3 {
		return phase
	}
	waveC := correction[2]
	if !x.IsWaveCValid(waveA, waveC, impulseRising) {
		return phase
	}
	return ElliottCorrectiveC
}

func (x *ElliottPhaseIndicator) IsWaveTwoValid(wave1, wave2 ElliottSwing, impulseRising bool) bool {
	if !validElliottPriceSwing(wave2) || wave1.IsRising() == wave2.IsRising() || !x.fibonacciValidator.WaveTwoRetracementValid(wave1, wave2) {
		return false
	}
	boundary, candidate := wave1.FromPrice, wave2.ToPrice
	if candidate.IsNaN() || boundary.IsNaN() {
		return false
	}
	if impulseRising {
		return !candidate.Less(boundary)
	}
	return !boundary.Less(candidate)
}

func (x *ElliottPhaseIndicator) IsWaveThreeValid(wave1, wave3 ElliottSwing, impulseRising bool) bool {
	if !validElliottPriceSwing(wave3) || wave3.IsRising() != impulseRising || !x.fibonacciValidator.WaveThreeExtensionValid(wave1, wave3) {
		return false
	}
	candidate, boundary := wave3.ToPrice, wave1.ToPrice
	if candidate.IsNaN() || boundary.IsNaN() {
		return false
	}
	if impulseRising {
		return boundary.Less(candidate)
	}
	return candidate.Less(boundary)
}

func (x *ElliottPhaseIndicator) IsWaveFourValid(wave1, wave3, wave4 ElliottSwing, impulseRising bool) bool {
	if !validElliottPriceSwing(wave4) || wave4.IsRising() == impulseRising || !x.fibonacciValidator.WaveFourRetracementValid(wave3, wave4) {
		return false
	}
	candidate, boundary := wave4.ToPrice, wave1.ToPrice
	if candidate.IsNaN() || boundary.IsNaN() {
		return false
	}
	if impulseRising {
		return !candidate.Less(boundary)
	}
	return !boundary.Less(candidate)
}

func (x *ElliottPhaseIndicator) IsWaveFiveValid(wave1, wave3, wave5 ElliottSwing, impulseRising bool) bool {
	if !validElliottPriceSwing(wave5) || wave5.IsRising() != impulseRising || !x.fibonacciValidator.WaveFiveProjectionValid(wave1, wave5) {
		return false
	}
	candidate, boundary := wave5.ToPrice, wave3.ToPrice
	if candidate.IsNaN() || boundary.IsNaN() {
		return false
	}
	if impulseRising {
		return boundary.Less(candidate)
	}
	return candidate.Less(boundary)
}

func (x *ElliottPhaseIndicator) IsWaveBValid(waveA, waveB ElliottSwing, impulseRising bool) bool {
	if !validElliottPriceSwing(waveB) || waveB.IsRising() != impulseRising || !x.fibonacciValidator.WaveBRetracementValid(waveA, waveB) {
		return false
	}
	candidate, boundary := waveB.ToPrice, waveA.FromPrice
	if candidate.IsNaN() || boundary.IsNaN() {
		return false
	}
	if impulseRising {
		return !boundary.Less(candidate)
	}
	return !candidate.Less(boundary)
}

func (x *ElliottPhaseIndicator) IsWaveCValid(waveA, waveC ElliottSwing, impulseRising bool) bool {
	if !validElliottPriceSwing(waveC) || waveC.IsRising() == impulseRising || !x.fibonacciValidator.WaveCExtensionValid(waveA, waveC) {
		return false
	}
	candidate, boundary := waveC.ToPrice, waveA.ToPrice
	if candidate.IsNaN() || boundary.IsNaN() {
		return false
	}
	if impulseRising {
		return candidate.Less(boundary)
	}
	return boundary.Less(candidate)
}

func (x *ElliottPhaseIndicator) Copy() *ElliottPhaseIndicator {
	if x == nil {
		return nil
	}
	return NewElliottPhaseIndicatorWithValidator(x.swingIndicator, x.fibonacciValidator)
}

// ElliottInvalidationIndicator 在推动浪结构违反任一约束时标记无效。
type ElliottInvalidationIndicator struct {
	phaseIndicator *ElliottPhaseIndicator
	values         []bool
	unstableBars   int
}

func NewElliottInvalidationIndicator(phaseIndicator *ElliottPhaseIndicator) *ElliottInvalidationIndicator {
	if phaseIndicator == nil {
		panic("Elliott 无效指标需要阶段来源")
	}
	owned := phaseIndicator.Copy()
	x := &ElliottInvalidationIndicator{
		phaseIndicator: owned, values: make([]bool, len(owned.values)), unstableBars: owned.UnstableBars(),
	}
	for i := range x.values {
		x.values[i] = x.calculate(i)
	}
	return x
}

func (x *ElliottInvalidationIndicator) Value(index int) bool { return x.values[index] }
func (x *ElliottInvalidationIndicator) UnstableBars() int    { return x.unstableBars }
func (x *ElliottInvalidationIndicator) SerializationDescriptor() *ComponentDescriptor {
	return NewComponentDescriptorBuilder().WithType("ElliottInvalidationIndicator").
		AddComponent(x.phaseIndicator.SerializationDescriptor()).Build()
}
func (x *ElliottInvalidationIndicator) PhaseIndicator() *ElliottPhaseIndicator {
	return x.phaseIndicator.Copy()
}

func (x *ElliottInvalidationIndicator) calculate(index int) bool {
	metadata := x.phaseIndicator.Metadata(index)
	if !metadata.IsValid() {
		return false
	}
	impulse := x.phaseIndicator.AssessImpulse(metadata)
	swings := impulse.Segment
	if len(swings) == 0 {
		return false
	}
	invalid := false
	if len(swings) >= 2 {
		invalid = !x.phaseIndicator.IsWaveTwoValid(swings[0], swings[1], impulse.Rising)
	}
	if !invalid && len(swings) >= 3 {
		invalid = !x.phaseIndicator.IsWaveThreeValid(swings[0], swings[2], impulse.Rising)
	}
	if !invalid && len(swings) >= 4 {
		invalid = !x.phaseIndicator.IsWaveFourValid(swings[0], swings[2], swings[3], impulse.Rising)
	}
	if !invalid && len(swings) >= 5 {
		invalid = !x.phaseIndicator.IsWaveFiveValid(swings[0], swings[2], swings[4], impulse.Rising)
	}
	return invalid
}

func (x *ElliottInvalidationIndicator) Copy() *ElliottInvalidationIndicator {
	if x == nil {
		return nil
	}
	return NewElliottInvalidationIndicator(x.phaseIndicator)
}
