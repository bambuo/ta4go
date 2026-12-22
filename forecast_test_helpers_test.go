package ta_test

import (
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// forecastRoughSeries 构造 180 根确定性合成行情，供预测系测试共用；
// decimalMode 为真时使用十六位小数精度的十进制价格。
func forecastRoughSeries(t *testing.T, decimalMode bool) *ta.Series {
	t.Helper()
	const count = 180
	bars := make([]ta.Bar, count)
	for i := range bars {
		cents := 10000 + (((i*37)%23)-11)*25 + ((i*7)%11)*10
		value := float64(cents) / 100
		var closeValue num.Num
		if decimalMode {
			var err error
			closeValue, err = num.ParsePrecision(num.Double(value).String(), 16)
			if err != nil {
				t.Fatal("构造粗波动基准价格失败", err)
			}
		} else {
			closeValue = num.Double(value)
		}
		bars[i] = ta.Bar{End: time.Unix(int64(i+1)*60, 0), Period: time.Minute, Open: closeValue, High: closeValue,
			Low: closeValue, Close: closeValue, Volume: closeValue.FromFloat(0)}
	}
	series, err := ta.NewSeries(bars)
	if err != nil {
		t.Fatal("构造粗波动基准行情失败", err)
	}
	return series
}
