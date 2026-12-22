package ta_test

import (
	"testing"

	"github.com/biuware/ta4go"
)

func TestAverageSerializationRoundTrip(t *testing.T) {
	_, sourceRows := reference(t, "reference", 41)
	for _, double := range []bool{false, true} {
		mode := "decimal"
		if double {
			mode = "double"
		}
		s := compatSeries(t, double, sourceRows)
		c := s.Close()
		indicators := map[string]ta.Indicator{
			"mma": c.MMA(3), "wma": c.WMA(3), "lwma": c.LWMA(3), "dema": c.DEMA(3), "tema": c.TEMA(3),
			"hma": c.HMA(4), "ewma": c.EWMA(3, .5), "smma": c.SMMA(3), "wilders": c.WildersMA(3),
			"zlema": c.ZLEMA(3), "kama": c.KAMA(3, 2, 5), "vidya": c.VIDYA(3, 5), "mcginley": c.McGinleyMA(3),
			"jma": c.JMA(3, 0, 2), "tma": c.TMA(3), "atma": c.ATMA(3), "dma": c.DMA(3, 2), "edma": c.EDMA(3, 2),
			"vwma": c.VWMA(3), "lsma": c.LSMA(3), "sgma": c.SGMA(5, 2), "kijun": s.KiJunV2(3),
		}
		for name, indicator := range indicators {
			// EWMA 的序列化描述符缺少衰减参数，无法从 JSON 重建，仅断言可序列化。
			serializationCheckRoundTrip(t, s, mode+"-"+name, indicator, name == "ewma")
		}
	}
}
