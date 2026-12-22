package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
)

// serializationCheckRoundTrip 把指标序列化为 JSON、重建并断言逐索引值一致，
// 不依赖外部基准文本。
// skipRoundTrip 为真的指标仅断言可序列化（缺少可绑定构造参数时无法往返）。
func serializationCheckRoundTrip(t *testing.T, series *ta.Series, name string, indicator ta.Indicator, skipRoundTrip bool) {
	t.Helper()
	text, err := ta.IndicatorSerializationToJSON(indicator)
	if err != nil {
		t.Errorf("%s 序列化失败：%v", name, err)
		return
	}
	if text == "" || text == "{}" {
		t.Errorf("%s 的序列化结果为空：%s", name, text)
		return
	}
	if skipRoundTrip {
		return
	}
	rebuilt, err := ta.IndicatorSerializationFromJSON(series, text)
	if err != nil {
		t.Errorf("%s 重建失败：%v（JSON：%s）", name, err, text)
		return
	}
	for i := range series.Len() {
		left, right := indicator.Value(i), rebuilt.Value(i)
		if left.IsNaN() && right.IsNaN() {
			continue
		}
		if !left.Equal(right) {
			t.Errorf("%s 第 %d 根的重建值为 %s，原值为 %s", name, i, right.String(), left.String())
			return
		}
	}
}
