package ta

import "errors"

// ElliottSwingDetectorFactory 延迟创建摆动检测器，并以实例身份共享因果重放。
type ElliottSwingDetectorFactory struct {
	create func() ElliottSwingDetector
}

// NewElliottSwingDetectorFactory 创建检测器工厂。
func NewElliottSwingDetectorFactory(create func() ElliottSwingDetector) (*ElliottSwingDetectorFactory, error) {
	if create == nil {
		return nil, errors.New("检测器工厂不能为空")
	}
	return &ElliottSwingDetectorFactory{create: create}, nil
}

// New 每次调用都创建新的检测器实例。
func (f *ElliottSwingDetectorFactory) New() (ElliottSwingDetector, error) {
	if f == nil || f.create == nil {
		return nil, errors.New("检测器工厂不能为空")
	}
	detector := f.create()
	if detector == nil {
		return nil, errors.New("检测器工厂返回了空检测器")
	}
	return detector, nil
}

// ElliottDetectorReplays 在绑定到特定行情与结束索引时共享各工厂的因果重放。
type ElliottDetectorReplays struct {
	series   *Series
	end      int
	replays  map[*ElliottSwingDetectorFactory]ElliottConfirmationReplay
	computed int
}

// ElliottUncachedDetectorReplays 返回从不共享或缓存重放记录的实例。
func ElliottUncachedDetectorReplays() *ElliottDetectorReplays {
	return &ElliottDetectorReplays{end: -1}
}

// NewElliottDetectorReplaysForSeries 将共享重放绑定到行情和因果结束索引。
func NewElliottDetectorReplaysForSeries(series *Series, end int) (*ElliottDetectorReplays, error) {
	if series == nil {
		return nil, errors.New("重放缓存需要行情")
	}
	return &ElliottDetectorReplays{series: series, end: end, replays: map[*ElliottSwingDetectorFactory]ElliottConfirmationReplay{}}, nil
}

// Replay 返回指定检测器的因果重放；仅在行情、结束索引与工厂身份均匹配时复用。
func (r *ElliottDetectorReplays) Replay(target *Series, factory *ElliottSwingDetectorFactory, endIndex int) (ElliottConfirmationReplay, error) {
	if r == nil {
		return ElliottConfirmationReplay{}, errors.New("重放缓存不能为空")
	}
	if factory == nil {
		return ElliottConfirmationReplay{}, errors.New("检测器工厂不能为空")
	}
	if r.series == nil || target != r.series || endIndex != r.end {
		return r.compute(target, factory, endIndex)
	}
	if shared, ok := r.replays[factory]; ok {
		return shared, nil
	}
	fresh, err := r.compute(target, factory, endIndex)
	if err != nil {
		return ElliottConfirmationReplay{}, err
	}
	r.replays[factory] = fresh
	return fresh, nil
}

// ComputedCount 返回绑定缓存实际计算的重放次数。
func (r *ElliottDetectorReplays) ComputedCount() int {
	if r == nil {
		return 0
	}
	return r.computed
}

func (r *ElliottDetectorReplays) compute(target *Series, factory *ElliottSwingDetectorFactory, endIndex int) (ElliottConfirmationReplay, error) {
	if target == nil {
		return ElliottConfirmationReplay{}, errors.New("重放目标行情不能为空")
	}
	detector, err := factory.New()
	if err != nil {
		return ElliottConfirmationReplay{}, err
	}
	if r.series != nil {
		r.computed++
	}
	return NewElliottConfirmationTracker(detector).ObserveReplayAt(target, endIndex), nil
}
