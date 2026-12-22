// Package indicators 提供无需图形界面的指标输出示例。
package indicators

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/biuware/ta4go"
)

// IndicatorsCSVHeader 是指标 CSV 导出的固定标题行。
const IndicatorsCSVHeader = "timestamp,close,typical,variation,sma8,sma20,ema8,ema20,ppo,roc,rsi,williamsr,atr,sd\n"

// BuildIndicatorsCSV 按 IndicatorsCSVHeader 的列顺序逐根输出十三个指标值。
func BuildIndicatorsCSV(series *ta.Series) (string, error) {
	if series == nil || series.Len() == 0 {
		return "", errors.New("指标 CSV 导出需要有效行情")
	}
	closePrice := series.Close()
	typicalPrice := series.TypicalPrice()
	variation := ta.ClosePriceRatioIndicator(series)
	shortSMA, longSMA := closePrice.SMA(8), closePrice.SMA(20)
	shortEMA, longEMA := closePrice.EMA(8), closePrice.EMA(20)
	ppo := closePrice.PPO(12, 26)
	troc := closePrice.ROC(100)
	rsi := closePrice.RSI(14)
	williamsR := series.WilliamsR(20)
	atr := series.ATR(20)
	standardDeviation := closePrice.StandardDeviation(14, ta.Population)
	indicators := []ta.Indicator{closePrice, typicalPrice, variation, shortSMA, longSMA, shortEMA, longEMA, ppo, troc, rsi, williamsR, atr, standardDeviation}
	var out strings.Builder
	out.WriteString(IndicatorsCSVHeader)
	for i := range series.Len() {
		out.WriteString(series.Bar(i).End.UTC().Format(time.RFC3339Nano))
		for _, indicator := range indicators {
			out.WriteByte(',')
			out.WriteString(indicator.Value(i).String())
		}
		out.WriteByte('\n')
	}
	return out.String(), nil
}

// WriteIndicatorsCSV 计算并把指标 CSV 写入指定路径。
func WriteIndicatorsCSV(series *ta.Series, path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("指标 CSV 输出路径不能为空")
	}
	content, err := BuildIndicatorsCSV(series)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}
