package ta

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

const elliottDefaultProtocolFingerprint = "in-kernel-default-unpinned"
const elliottDefaultPrimaryDetector = "in-kernel-default"

var elliottStructuralCompetingModes = []string{"3+3", "5+5", "change-point-baseline"}
var elliottNullGrammars = []ElliottTopologyGrammar{ElliottMotive5Grammar, ElliottCycle53Grammar}

// ElliottDetectorSpec 是鲁棒性矩阵中命名的检测器供应商。
type ElliottDetectorSpec struct {
	Name    string
	Factory *ElliottSwingDetectorFactory
}

// NewElliottDetectorSpec 验证名称与检测器创建函数。
func NewElliottDetectorSpec(name string, create func() ElliottSwingDetector) (ElliottDetectorSpec, error) {
	if strings.TrimSpace(name) == "" {
		return ElliottDetectorSpec{}, errors.New("检测器名称不能为空")
	}
	factory, err := NewElliottSwingDetectorFactory(create)
	if err != nil {
		return ElliottDetectorSpec{}, err
	}
	return ElliottDetectorSpec{Name: name, Factory: factory}, nil
}

// DefaultElliottDetectorSpecs 返回冻结协议登记的廉价检测器矩阵。
func DefaultElliottDetectorSpecs() ([]ElliottDetectorSpec, error) {
	specs := make([]ElliottDetectorSpec, 0, 4)
	for _, item := range []struct {
		name   string
		create func() ElliottSwingDetector
	}{
		{"fractal-w3", func() ElliottSwingDetector { return NewFractalElliottSwingDetector(3) }},
		{"fractal-w5", func() ElliottSwingDetector { return NewFractalElliottSwingDetector(5) }},
		{"prominence-default", func() ElliottSwingDetector { return NewProminenceElliottSwingDetector() }},
		{"slope-change-w5", func() ElliottSwingDetector { return NewSlopeChangeElliottSwingDetector(5) }},
	} {
		spec, err := NewElliottDetectorSpec(item.name, item.create)
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

// ElliottStudyConfiguration 是协议无关的锁定研究配置。
type ElliottStudyConfiguration struct {
	Partitions          ElliottStudyPartitions
	ProtocolFingerprint string
	Seed                int64
	NullBlockLengths    []int
	NullEnsembleSize    int
	RobustnessDetectors []ElliottDetectorSpec
	PrimaryDetector     string
	CompetingModes      []string
}

// NewElliottStudyConfiguration 验证并复制完整研究配置。
func NewElliottStudyConfiguration(partitions ElliottStudyPartitions, protocolFingerprint string, seed int64, nullBlockLengths []int, nullEnsembleSize int, robustnessDetectors []ElliottDetectorSpec, primaryDetector string, competingModes []string) (ElliottStudyConfiguration, error) {
	if err := partitions.Validate(); err != nil {
		return ElliottStudyConfiguration{}, fmt.Errorf("研究分区无效：%w", err)
	}
	if strings.TrimSpace(protocolFingerprint) == "" {
		return ElliottStudyConfiguration{}, errors.New("protocolFingerprint 不能为空")
	}
	if strings.TrimSpace(primaryDetector) == "" {
		return ElliottStudyConfiguration{}, errors.New("primaryDetector 不能为空")
	}
	if len(nullBlockLengths) == 0 {
		return ElliottStudyConfiguration{}, errors.New("nullBlockLengths 必须包含正数")
	}
	seenLengths := map[int]bool{}
	lengths := slices.Clone(nullBlockLengths)
	for _, length := range lengths {
		if length <= 0 {
			return ElliottStudyConfiguration{}, errors.New("nullBlockLengths 必须包含正数")
		}
		if seenLengths[length] {
			return ElliottStudyConfiguration{}, errors.New("nullBlockLengths 不得重复")
		}
		seenLengths[length] = true
	}
	if nullEnsembleSize <= 0 {
		return ElliottStudyConfiguration{}, errors.New("nullEnsembleSize 必须为正")
	}
	detectors := slices.Clone(robustnessDetectors)
	seenDetectors := map[string]bool{}
	for _, detector := range detectors {
		if strings.TrimSpace(detector.Name) == "" || detector.Factory == nil {
			return ElliottStudyConfiguration{}, errors.New("鲁棒性检测器需要名称与工厂")
		}
		if seenDetectors[detector.Name] {
			return ElliottStudyConfiguration{}, fmt.Errorf("鲁棒性检测器名称重复：%s", detector.Name)
		}
		seenDetectors[detector.Name] = true
	}
	var competing []string
	if competingModes != nil {
		competing = slices.Clone(competingModes)
		seenModes := map[string]bool{}
		for _, mode := range competing {
			if strings.TrimSpace(mode) == "" {
				return ElliottStudyConfiguration{}, errors.New("competingModes 不得包含空白项")
			}
			if seenModes[mode] {
				return ElliottStudyConfiguration{}, fmt.Errorf("competingModes 不得重复：%s", mode)
			}
			seenModes[mode] = true
			if slices.Contains(elliottStructuralCompetingModes, mode) {
				continue
			}
			if !elliottKnownGrammarName(mode) {
				return ElliottStudyConfiguration{}, fmt.Errorf("competingModes 包含不支持的模式：%s", mode)
			}
		}
	}
	return ElliottStudyConfiguration{
		Partitions: partitions, ProtocolFingerprint: protocolFingerprint, Seed: seed,
		NullBlockLengths: lengths, NullEnsembleSize: nullEnsembleSize,
		RobustnessDetectors: detectors, PrimaryDetector: primaryDetector, CompetingModes: competing,
	}, nil
}

func elliottKnownGrammarName(name string) bool {
	return name == "MOTIVE_5" || name == "CORRECTIVE_3" || name == "CYCLE_5_3"
}

func elliottParseKernelGrammar(name string) (ElliottTopologyGrammar, bool) {
	switch name {
	case "MOTIVE_5":
		return ElliottMotive5Grammar, true
	case "CORRECTIVE_3":
		return ElliottCorrective3Grammar, true
	case "CYCLE_5_3":
		return ElliottCycle53Grammar, true
	default:
		return 0, false
	}
}

// DefaultElliottStudyConfiguration 返回内核研究的锁定默认配置。
func DefaultElliottStudyConfiguration() ElliottStudyConfiguration {
	detectors, err := DefaultElliottDetectorSpecs()
	if err != nil {
		panic(err)
	}
	configuration, err := NewElliottStudyConfiguration(DefaultElliottStudyPartitions(), elliottDefaultProtocolFingerprint,
		5_252_026, []int{20, 60}, 200, detectors, elliottDefaultPrimaryDetector, nil)
	if err != nil {
		panic(err)
	}
	return configuration
}

// ElliottStudyConfigurationOf 使用默认主检测器与空鲁棒性矩阵构造配置。
func ElliottStudyConfigurationOf(partitions ElliottStudyPartitions, protocolFingerprint string, seed int64, nullBlockLengths []int, nullEnsembleSize int) (ElliottStudyConfiguration, error) {
	return NewElliottStudyConfiguration(partitions, protocolFingerprint, seed, nullBlockLengths, nullEnsembleSize, []ElliottDetectorSpec{}, elliottDefaultPrimaryDetector, nil)
}
