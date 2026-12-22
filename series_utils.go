package ta

import (
	"errors"
	"slices"
	"time"

	"github.com/biuware/ta4go/num"
)

// SecondsPerYear 是 ta4j 时间换算采用的儒略年秒数。
const SecondsPerYear = 365.2425 * 24 * 3600

// SortBars 按结束时间稳定升序排列副本。
func SortBars(bars []Bar) []Bar {
	result := slices.Clone(bars)
	slices.SortStableFunc(result, func(left, right Bar) int { return left.End.Compare(right.End) })
	return result
}

// AddBars 排序并只追加晚于当前最后一根的 K 线。
func AddBars(series *LiveSeries, bars []Bar) []IngestResult {
	if series == nil {
		return nil
	}
	ordered := SortBars(bars)
	var results []IngestResult
	for _, bar := range ordered {
		window := series.Window()
		if window.Count > 0 && !bar.End.After(series.Bar(window.Count-1).End) {
			continue
		}
		if result, err := series.Ingest(bar); err == nil {
			results = append(results, result)
		}
	}
	return results
}

// FindMissingBars 返回周期空洞以及开高低缺失的 K 线时间。
func FindMissingBars(series *Series, findOnlyNaNBars bool) []time.Time {
	if series == nil || series.Len() == 0 {
		return nil
	}
	bars := series.bars
	period := bars[0].Period
	var missing []time.Time
	for i, bar := range bars {
		if !findOnlyNaNBars && i+1 < len(bars) {
			nextBegin := bars[i+1].End.Add(-bars[i+1].Period)
			for elapsed := time.Duration(0); nextBegin.Add(-elapsed).After(bar.End); elapsed += period {
				missing = append(missing, bar.End.Add(elapsed).Add(period))
			}
		}
		if bar.Open.IsNaN() || bar.High.IsNaN() || bar.Low.IsNaN() {
			missing = append(missing, bar.End)
		}
	}
	return missing
}

// FindOverlappingBars 返回与前一根重叠或间隔超过首根周期的后续 K 线。
func FindOverlappingBars(series *Series) []Bar {
	if series == nil || series.Len() == 0 {
		return nil
	}
	period := series.bars[0].Period
	var overlapping []Bar
	for i := range series.Len() - 1 {
		bar, next := series.bars[i], series.bars[i+1]
		nextBegin := next.End.Add(-next.Period)
		if bar.End.After(nextBegin) || bar.End.Add(-bar.Period).Add(period).Before(nextBegin) {
			overlapping = append(overlapping, next)
		}
	}
	return overlapping
}

// AggregateBars 使用固定周期聚合器把行情合并为更长周期。
func AggregateBars(series *Series, period time.Duration) (*Series, error) {
	aggregator, err := NewDurationBarAggregator(period)
	if err != nil {
		return nil, err
	}
	return AggregateBarSeries(series, aggregator)
}

// ConvertBarSeries 将全部数值转换为目标原型对应的数值工厂。
func ConvertBarSeries(series *Series, prototype num.Num) (*Series, error) {
	if series == nil || series.Len() == 0 {
		return series, nil
	}
	convert := func(value num.Num) num.Num { return barNumFromFloat(prototype, value.Float64()) }
	bars := make([]Bar, series.Len())
	for i, bar := range series.bars {
		bar.Open, bar.High, bar.Low, bar.Close = convert(bar.Open), convert(bar.High), convert(bar.Low), convert(bar.Close)
		bar.Volume, bar.Amount = convert(bar.Volume), convert(bar.Amount)
		bar.BuyVolume, bar.SellVolume = convert(bar.BuyVolume), convert(bar.SellVolume)
		bar.BuyAmount, bar.SellAmount = convert(bar.BuyAmount), convert(bar.SellAmount)
		bar.MakerVolume, bar.TakerVolume = convert(bar.MakerVolume), convert(bar.TakerVolume)
		bar.MakerAmount, bar.TakerAmount = convert(bar.MakerAmount), convert(bar.TakerAmount)
		bars[i] = bar
	}
	return NewSeries(bars)
}

// DeltaYearsBetween 按给定起止结束时刻计算年数差。
func DeltaYearsBetween(previous, current time.Time, prototype num.Num) num.Num {
	seconds := current.Unix() - previous.Unix()
	if seconds <= 0 {
		return prototype.FromFloat(0)
	}
	return prototype.FromFloat(float64(seconds)).Div(num.Int(int64(SecondsPerYear)))
}

func BarSeriesDeltaYears(series *Series, previous, current int) (num.Num, error) {
	if series == nil || previous < 0 || current < 0 || previous >= series.Len() || current >= series.Len() {
		return num.NaN(), errors.New("行情索引无效")
	}
	return DeltaYearsBetween(series.Bar(previous).End, series.Bar(current).End, series.Bar(0).Close), nil
}
