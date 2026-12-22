package ta_test

import (
	"testing"
	"time"

	"github.com/biuware/ta4go"
	"github.com/biuware/ta4go/num"
)

// TestOrderBookSerializationRejected 验证盘口指标拒绝描述符序列化。
func TestOrderBookSerializationRejected(t *testing.T) {
	s, _ := reference(t, "varied", 128)
	feed, err := ta.NewBookFeed(num.Int(0), time.Minute, ta.BookAtEnd, bookHistory(t)...)
	if err != nil {
		t.Fatal(err)
	}
	books := feed.Align(s)
	for name, indicator := range map[string]ta.Indicator{
		"spread":    books.Spread(),
		"mid-price": books.MidPrice(),
		"bid-depth": books.Depth(ta.Bid, 3),
		"ask-depth": books.Depth(ta.Ask, 3),
		"imbalance": books.Imbalance(3),
	} {
		if text, err := ta.IndicatorSerializationToJSON(indicator); err == nil {
			t.Errorf("%s 应拒绝序列化，实际输出了 %s", name, text)
		}
	}
}
