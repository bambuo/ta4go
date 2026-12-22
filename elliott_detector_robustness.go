package ta

import (
	"errors"
	"fmt"
	"strings"
)

// EvaluateElliottDetectorRobustnessMatrix 在预注册检测器矩阵上运行仅拓扑 MOTIVE_5。
func EvaluateElliottDetectorRobustnessMatrix(series *Series, fromIndex, toIndex int, partitions ElliottStudyPartitions, detectors []ElliottDetectorSpec, observer ElliottStudyObserver, replays *ElliottDetectorReplays) (ElliottStudyRobustnessReport, error) {
	if series == nil {
		return ElliottStudyRobustnessReport{}, errors.New("检测器鲁棒性矩阵需要行情")
	}
	if err := partitions.Validate(); err != nil {
		return ElliottStudyRobustnessReport{}, err
	}
	results := make([]ElliottStudyDetectorResult, len(detectors))
	for i, detector := range detectors {
		if strings.TrimSpace(detector.Name) == "" || detector.Factory == nil {
			return ElliottStudyRobustnessReport{}, fmt.Errorf("鲁棒性检测器 %d 需要名称与工厂", i)
		}
		mode, err := EvaluateElliottStudyTopologyMode(series, fromIndex, toIndex, partitions, detector.Factory, ElliottMotive5Grammar, "topology-only", observer, ElliottStudyRealScope("robustness", "topology-only", "MOTIVE_5", []string{}, detector.Name), replays)
		if err != nil {
			return ElliottStudyRobustnessReport{}, err
		}
		result, err := NewElliottStudyDetectorResult(detector.Name, mode)
		if err != nil {
			return ElliottStudyRobustnessReport{}, err
		}
		results[i] = result
	}
	return NewElliottStudyRobustnessReport(results), nil
}
