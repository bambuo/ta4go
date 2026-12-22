# ta4go

纯 Go 实现的技术分析与策略回测库，支持行情快照、实时滑动窗口、多空交易、绩效统计和多种分析模型。需要 Go 1.27 或更新版本，唯一第三方依赖为 `github.com/shopspring/decimal v1.4.0`。模块路径为 `github.com/biuware/ta4go`，根包名为 `ta`，数值子包为 `num`，示例位于 `examples/` 下。

## 本地运行

在仓库根目录执行：

```sh
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
gofmt -l .
```

完整示例见 [series_test.go](series_test.go)。已有按结束时间严格递增的 `[]ta.Bar` 时：

```go
s, err := ta.NewSeries(bars)
if err != nil {
    return err
}
closePrice := s.Close()
fast, slow := closePrice.SMA(3), closePrice.SMA(5)
record := s.Run(ta.Strategy{
    Entry: fast.CrossedUp(slow),
    Exit:  fast.CrossedDown(slow),
})
fmt.Println(len(record.Closed), record.NetReturn())
```

## 数值与序列模型

- `num.Parse` 从字符串读取十进制数，解析错误由调用方处理。`num.ParsePrecision` 指定十进制有效位数，`num.Double` 使用 `float64`。
- 同一行情应使用一致的数值类型和精度。十进制默认使用 16 位有效数字和 `HALF_UP` 舍入；除零得到 `NaN`。
- 用 `Equal` 比较数值，用 `IsNaN` 检查缺失值。`num.Num` 提供 `ExactDecimal`、`FromDecimal` 等与 IEEE 754 值转换的辅助方法。
- `NewSeries` 复制输入 K 线。指标按时间顺序计算并缓存全部结果，索引从 0 开始；越界访问、非正周期和跨序列交叉比较会 panic。
- `UnstableBars` 表示预热长度。不同指标在预热期内的规则不同：例如 SMA 可在窗口未满时返回部分均值，EMA/MMA 在预热期返回 `NaN`，交叉规则会跳过连续相等的值。
- 规则和回测应使用同一组行情；`Bar.Period` 用于时间类规则，时间默认按 UTC 的 K 线开始时间判断。

## 实时行情与实时指标

```go
live := ta.NewLiveSeries(500)
ema := live.Close().EMA(20)
for _, bar := range bars {
    if _, err := live.Ingest(bar); err != nil {
        return err
    }
    index, value := ema.Latest()
    fmt.Println("行情索引", index, "指数移动平均值", value)
}
```

- `LiveSeries` 在窗口淘汰后保留绝对索引。较晚的 K 线追加到末尾，结束时间相同的 K 线替换已有记录，不能向历史中间插入缺失时间点。`Snapshot` 返回从零开始的快照及原窗口边界。
- 递推指标需要持续读取才能保留内部状态；首次订阅时已被淘汰的数据无法恢复。
- 实时指标包括行情字段、通用算术与前值、累计和、SMA/EMA/MMA/WMA/LWMA/TMA/ATMA/DEMA/TEMA/HMA/EWMA、极值、MACD、RSI、CMO、ROC、方差与标准差族、Z 分数、布林带、ATR、随机指标、随机 RSI、威廉指标、OBV、累积分布、蔡金指标、力度指标、资金流指数、ROC V、相对成交量标准差、动量加速、Coppock、PPO、PVO、RAVI、KST、溃疡指数、终极振荡器、涡旋、ADX/DX/DM/DI 全链路以及 K 线常用派生指标。
- `LiveSeries.Static` 将静态数值指标适配为实时读取，每次读取基于当前保留窗口重建结果，跟随追加、同时间替换、价格修订、窗口淘汰和清空。
- `TradeBarBuilder` 用于配置实时 K 线周期；`IngestTrade` 与 `IngestClassifiedTrade` 使用同一份持久状态聚合逐笔成交，`NewLiveSeriesWithBarBuilderFactory` 可接入 Tick、Volume、Amount 或 Heikin-Ashi 工厂。
- `RealtimeSide` 与 `RealtimeLiquidity` 分别累计买卖方向和 maker/taker 的成交量、成交额与笔数；无分类成交不设置对应的 `Has*Data` 标记。`Bar.Realtime` 区分实时 K 线与普通 K 线，`Bar.AddClassifiedTrade` 补充分类成交字段。

## 策略、执行与持仓

- `Strategy.EntryWhen` 与 `ExitWhen` 可读取交易记录，并与行情信号同时生效；回调收到的交易记录应视为只读。`JustOnce` 有状态，每次回测都应重新创建。
- `BacktestRange` 接受闭区间。`Execution` 可配置开仓方向、成交时间、滑点、手续费、借贷成本、期末平仓、仓位计算或止损限价单；滑点与止损限价对应独立成交模型。
- `Run` 默认按下一根 K 线开盘价成交、费用为零，最后一根的信号不会成交。`Open` 单独保存未平仓交易；`NetReturn` 为已平仓交易的复合收益倍数，`1` 表示持平。
- `Book.Apply` 按到达顺序处理成交，支持 FIFO、LIFO、平均成本和指定批次。`Record.Lots` 保留剩余批次，`Record.Open` 表示合并后的持仓，`Record.Performance()` 汇总已平仓批次。
- `Book.RecordHoldingCost(index, cost)` 记录已支付（正）或已收到（负）的持仓成本并按未平仓批次数量分摊：单批次直接累计，多批次优先做精确十进制分配，不能整除时按比例分配、末批吸收余数；部分平仓按数量比例带走记录成本，全部平仓时汇入 `Position.HoldingCost` 并与 `Execution.Holding` 模型叠加。
- `Record.OpenHoldingCosts` 返回未平仓批次合并后的记录，`OpenHoldingCostAsOf` 返回截至指定索引的合计。
- `BuildFillRecordingRecord` 可从成交与资金结算序列构建记录式持仓批次。

## 权益曲线与绩效指标

```go
curve := s.Equity(record, ta.EquitySettings{})
drawdown := curve.MaximumDrawdown()
tail := curve.TailRisk(0.90, ta.DecimalReturn)
metrics := s.PositionMetrics(record, ta.DecimalReturn)
fmt.Println("最大回撤", drawdown.Amount, "回撤长度", drawdown.Length)
fmt.Println("在险价值", tail.ValueAtRisk, "预期损失", tail.ExpectedShortfall)
fmt.Println("胜率", metrics.WinRate, "未实现盈亏", metrics.UnrealizedProfit)
```

- `EquitySettings.RealizedOnly` 只在平仓时确认收益；仅设置 `IgnoreOpen` 时已平仓交易仍逐根估值，截止时未平仓的交易整笔排除；回测范围外的尾部行情沿用期末净值，`CashFlowWindow` 在指定窗口外返回 `1`。
- 最大相对回撤从净值计算，最大绝对回撤从累计金额盈亏计算；长度指从峰值到首次最大跌幅所经历的根数。尾部风险按对数收益排序，亏损以负数表示。逐根收益与净值使用的分母不同，做空时需注意。
- `record.RMultiple(ta.StopLossRisk(percent))` 对每笔已平仓交易计算净盈亏与初始风险金额之比后求均值；百分比 `3.5` 表示 3.5%，自定义风险模型返回非正值时跳过该笔。
- 多周期绩效与年化：

```go
cfg := ta.RatioSettings{Frequency: ta.SampleByWeek}
sharpe := s.SharpeRatio(record, cfg)
sortino := s.SortinoRatio(record, cfg)
calmar := curve.CalmarRatio(ta.DecimalReturn)
hold := ta.HoldBenchmark{Side: ta.Buy}
active := hold.ActiveReturn(ta.NetReturnCriterion(ta.MultiplicativeReturn), ta.DecimalReturn)(s, record)
```

- 采样可按每根 K 线、秒、分钟、小时、日、ISO 周、月或每笔交易；默认按 UTC 分组。年化使用收盘时刻之间的整秒数，每年按 365.2425 天计；无正时长样本时保留原比率。
- 年无风险利率使用小数，默认空仓资金按无风险利率计息，设置 `CashEarnsZero` 可改为空仓零收益。索提诺比率按市价估值并保留 `IgnoreOpen` 设置；样本不少于两个且没有负收益时返回 `NaN`。
- 持有基准按原回测首尾收盘价成交，沿用交易费和持仓成本模型；`VersusReturn` 计算相对表现。
- `s.MonteCarloDrawdown(record, ta.DefaultDrawdownSimulation()).P95` 对有放回抽样的已平仓交易区块计算回撤分位数；默认种子 42、模拟一万次，少于三个区块时返回实际最大回撤。
- `record.ProcessCapability(lower, upper)` 使用毛收益倍数，单侧下限模式传入空上限；`ta.CapabilitySize(base, limit)` 仓位模型在预计成交索引读取指标。

## 资金费

- 固定费率通过 `s.FixedFundingRate(rate, interval)` 创建，浮动费率通过 `ta.NewFundingCost(rates, marks)` 创建；省略标记价格时使用收盘价。将 `model.HoldingCost()` 赋给 `Execution.Holding` 即可用于回测。
- 结算以 Unix 纪元为锚点，计算上根结束时间之后至当前结束时间为止的结算次数。正费率下多头支付、空头收取；缺失或为零的费率跳过结算，有效非零费率对应的标记价格缺失时累计费用为 `NaN`。
- `model.Costs(entries, exits, first, last)` 可按分批成交明细查看累计费用。当前索引上的成交从下一次结算开始影响持仓数量。资金费模型使用不可变行情快照，实时窗口变化后需重新构建模型。

## 主要指标类别

所有指标实现 `ta.Indicator` 接口，可通过序列字段方法和链式接口组合。主要类别如下：

- 均线与平滑：SMA、EMA、MMA、WMA、LWMA、TMA、ATMA、DEMA、TEMA、HMA、EWMA、KiJunV2、多项式滤波、均线位移与组合。
- 动量与振荡：MACD、MACDV、波动率归一化 MACD、RSI、CMO、ROC、ROC V、随机指标、随机 RSI、威廉指标、动量加速、Coppock、PPO、PVO、RAVI、KST、溃疡指数、终极振荡器、涡旋、Fisher 变换、Connors RSI、沙夫趋势周期、DPO、真实强度、净动量。
- 波动率与通道：ATR、真实波幅、标准差族、布林带、唐奇安通道、肯特纳通道、一目均衡表、阿隆、超级趋势、抛物线 SAR、Chop、挤压动量（Squeeze Pro）、周期滤波（SuperSmoother、RoofingFilter）。
- 成交量与量价：OBV、累积分布、蔡金指标、力度指标、资金流指数、成交量加权价格 VWAP、锚定 VWAP、相对成交量标准差、NVI/PVI、MFI、CMF、时间分段成交量、成交量分布与成交量密度。
- 统计与关系：样本/总体方差与标准差、标准误、Sigma、Z 分数、协方差、相关系数、滚动 Pearson、滞后相关、秩相关、距离相关、互信息、分段相关、线性回归、赫斯特指数、单边累积和、动态时间规整、事件同步、领先滞后相关、事件互信息。
- 形态与结构：K 线实体、影线、方向变动、K 线形态、枢轴点、DeMark 枢轴、Renko、ZigZag、斜率变化、分形与突显摆动点、摆动回撤、支撑/阻力集群、反弹计数、趋势线与摆动分析、盘口指标。
- 高级模型：卡尔曼与运动学卡尔曼滤波、相关熵滤波、预测状态、对数正态价格预测、滚动共形预测、蒙特卡洛收益与价格预测、LPPLS 校准与置信度、Elliott 与 Wyckoff 分析。

常用示例：

```go
closePrice := s.Close()
sma := closePrice.SMA(20)
rsi := closePrice.RSI(14)
macd := closePrice.MACD(12, 26)
atr := s.ATR(14)
bands := closePrice.Bollinger(20, num.Int(2)) // 返回 Middle/Upper/Lower/Width/PercentB

// 摆动点与回撤
ratio, _ := num.Parse(".618")
swings := s.FractalSwings(2, 2, 0)
retracement := s.SwingRetracement(ratio)

// ZigZag 与检测器
zigzag := s.ZigZagDefault()
pivots := zigzag.Pivots(s.Len() - 1)
adaptive := s.AdaptiveZigZag(ta.DefaultAdaptiveZigZagConfig())
slope := s.SlopeChangePivots(ta.DefaultSlopeChangeConfig(5), s.Len()-1)

// 通道与支撑阻力
donchian := s.Donchian(20)
cloud := s.Ichimoku()
support := s.PriceClusterSupport(20, tolerance)
bounce := s.BounceCountSupport(bucketSize)

// 价格预测
kalman := s.Close().KinematicKalman()
forecast := kalman.Forecast(5)
projection := kalman.PriceForecast(5)
```

## 预测、分布与统计模型

- `EWMAReturnForecastState` 以对数收益为输入，按初始化窗口和衰减系数更新指数加权均值、漂移、方差和波动率；`EWMADriftZero` 使用零漂移，`EWMADriftRollingMean` 使用滚动均值作为漂移，连续观测不足或中间值非有限时返回不稳定状态并保留当前有效观测计数。
- `ForwardForecast(forecasts, horizon, extractor)` 只接受稳定、决策索引等于当前索引且持有期匹配的预测，解析结果为非有限值时输出 `NaN`；`PrecomputedForecast` 将等长预测切片适配为预测序列，长度不匹配或负预热会 panic。
- `KinematicKalman().Forecast(horizon)` 返回逐根预测，`ForecastProjection` / `PriceForecast` 提供 `Value`、`UnstableBars`、`GetHorizon` 以及按索引查询的 `Mean`、`Median`、`StandardDeviation`、`Quantile` 指标；默认分位为 0.05、0.25、0.5、0.75、0.95。
- `LognormalPriceForecast` 将对数收益预测传播为价格分布，计算对数方差、均值指数与收益指数，任一指数的绝对值不得超过 700；支持默认五个分位点和自定义概率；零标准差输出零离散度，方差不稳定或预热期查询返回 `NaN`。
- `LPPLSConfidence` 保存窗口总数、正负泡沫合格拟合数与临界时间接近度；`LPPLSConfidenceIndicator` 和 `LPPLSCriticalTimeProximityIndicator` 投影指定泡沫方向的比例和接近度，`PrecomputedLPPLSConfidence` 可接入外部扫描结果。
- LPPL 配置与校准通过 `LPPLCalibrationProfile`、`LPPLFit`、`FindLPPLGridSeed`、`CalibrateLPPLFit`、`RefineLPPLSShort`、`FitLPPLSShort`、`NewLPPLSConfidenceScanIndicator`、`NewLPPLFitSeries` 等 API 提供校验、网格搜索、有界 Levenberg–Marquardt 与单纯形精修，以及逐根拟合序列和残差/预测指标。
- `LognormalPriceForecast`、`Distribution`、`Forecast` 与 `ForecastProjection` 都遵循稳定标记与预热期规则：不稳定或预热期查询返回 `NaN`。

## 冗余分析、参数扫描与区间绩效

```go
closePrice := s.Close()
report := s.Redundancy().
    Add("收盘价", closePrice).
    Add("五日均线", closePrice.SMA(5)).
    Analyze()
scan := s.Redundancy().Sweep(closePrice.SMA, []int{5, 10, 15, 20}).
    View(ta.LevelView).Coverage(0.9).Analyze()
fmt.Println("保留指标", report.Kept(), "代表周期", scan.Representatives())
```

- 冗余分析默认按加入顺序比较逐根变化，所有指标共用有效样本；默认分成四段，每段至少需要 30 个样本才会剔除冗余指标。可为指标指定 `LevelView` 或 `LogChangeView`。
- 参数扫描默认选择达到 90% 平均覆盖率的代表参数；`MinimumShare` 按输入顺序连续分组，组内任意两项共享方差需达到指定下限，两种标准互斥。实时行情使用 `AnalyzeRedundancy` / `AnalyzeSweep` 返回绝对索引，行情变化时会重新调用构造函数，连续三次变化则返回错误。
- `criterion.CalculateWindow(s, record, window, ctx)` 支持闭区间索引 `BarRange`、按 K 线结束时间匹配的左闭右开区间 `TimeWindow`、按根数或时长回看的 `LookbackBars` 和 `LookbackDuration`。按根数回看包含 `AsOf`，按时长回看排除该时点。
- `AnalysisContext` 支持 `Clamp` 裁剪范围、`FullyContained` 要求开仓也在窗口内、`MarkToMarket` 在期末按收盘价估值；估值保留开仓费用和截至期末的持仓成本，不额外收取模拟平仓手续费。

## 参数搜索、滚动前推与批量回测

- `GridSearch[T]` 按声明顺序枚举参数域，最后一项变化最快；设置保留窗口时会从总预算中预留 `TopK` 次评估。训练与保留窗口使用独立策略实例，两个排行榜通过候选 ID 关联，保留集失败仍可查询训练分数与失败原因。
- `ParameterResearch[T]` 在搜索配置上设置 `SearchPlan` 可切换为遗传算法或粒子群优化。默认按网格枚举；`Genetic` 和 `Swarm` 使用 `DefaultGeneticSettings` / `DefaultSwarmSettings`，每次运行重新初始化随机序列。迭代限制为零表示不指定，评估预算仍需显式设置；重复候选复用缓存，失败评估也会缓存。
- `WalkForwardEngine` 支持滚动训练与测试切分，可通过 `s.WalkForwardConfig()` 根据行情长度推导配置；默认切分器固定训练起点并逐折扩大训练窗口。预测回调只接收截至决策时点的行情，标签回调只接收截至预测期末的行情，以限制未来数据泄漏；并行执行时回调需支持并发调用。
- `WalkForwardTuner` 默认全局评分和校准包含保留集，设置 `ExcludeHoldout` 可在两项计算中排除保留集；`entry.Run.ValidateHoldout` 检查未经校准的保留集指标。
- `StrategyWalkForwardExecutor` 在各折测试区间独立下单并在折末强制平仓，`Factory` 按折创建策略；失败折进入 `Failures`，进度回调仍计数。`InSampleFolds()` 返回非保留折，`OutOfSampleFolds()` 返回保留折。
- `BacktestExecutor.Execute` 并行运行策略并按输入顺序返回成功报表，`Parallelism` 为零时使用 Go 运行时并行度。进度回调串行接收完成数量，失败也计数；全部策略失败时返回错误和逐项失败原因。`ExecuteAndKeepTopK` 在回测过程中筛选，`NaN` 排在最后，同分优先保留输入靠前的策略；`ExecuteWithWalkForward` 在同一行情快照上运行普通回测与前推评估。
- `TopStrategies` 用于完整回测后的排序统计；`RankTradingStatements` 支持原始值、归一化值和综合分，`RenormalizeWeights` 重新分配有效项权重，`ExcludeStatement` 排除缺失项所在策略。

## 规则、触发、盘口与策略选择

- 规则支持比较、趋势、投票、组合、链式、时间、区间、斜率、持仓时长、固定金额/百分比/ATR/波动率/跟踪止损止盈等类型；`EdgeHealthy` 同时检查优势与斜率下限，`MomentumState` 检查 MACD-V 动量分类。
- `TriggeredRule` 支持多阶段触发、窗口、复位和按持仓变化或显式回调复位。窗口内触发当根及后续若干根生效；窗口过期后持续为真的触发信号需先释放才能再次激活。回测自动隔离每次运行的触发状态，手动逐根评估时每份交易记录需单独调用 `NewRule()`；有状态规则如 `JustOnce` 需每次重新创建。
- `NewOrderBook` 创建不可变盘口；`Apply` 更新完整一侧，数量为零表示撤单，失步后调用 `Invalidate` 再用 `Replace` 全量恢复。完整一侧不足指定档数也可求深度，截断的一侧缺档返回 `NaN`。
- `NewBookFeed` 按可用时间接收同一市场快照，`BookAtBegin` / `BookAtEnd` 指定对齐边界；同一时刻以最后收到的快照为准，年龄等于上限时仍可用。静态行情使用 `feed.Align(s)` 对齐，追加快照后需重新对齐。对齐结果提供 `Spread()`、`MidPrice()`、`Depth(side, levels)`、`Imbalance(levels)` 和 `Ready(levels)`；买一高于卖一时仍可读取单侧深度，但就绪规则返回假。
- `RankingCriterion.ChooseBest` 按顺序选择策略，同分保留先出现的策略；首个策略固定按做多回测，后续策略使用 `Execution.Side`。

## 摆动、ZigZag 与结构检测

- `EntryEdge` 以基点表示最近若干个已成熟有效信号的平均前瞻回报减去同时成熟行的平均回报；信号数达到回看次数后稀疏信号的信号窗口可覆盖更长时段，零价格、非有限中间结果与无信号区段返回 `NaN`。`EdgeDecaySlope` 是指标最近若干根的线性回归斜率。
- `FractalHigh` / `FractalLow` 返回 `SwingIndicator`，`Value(i)` 是截至第 `i` 根最近确认的摆动价，`LatestSwingIndex(i)` 与 `LatestSwingConfirmationIndex(i)` 给出位置与确认时点；`FractalHighConfirmation` / `FractalLowConfirmation` 报告严格分形确认事件。
- `ProminenceHigh` / `ProminenceLow` 接受候选位置最小幅度指标；`Series.ProminenceSwings` 使用 ATR 乘突显系数作为阈值；`AllowedEqualBars` 控制平台处理，阈值在候选位置读取，左右基线在观察窗口内寻找阻挡点。
- `SwingPair.LatestHigh`、`LatestLow`、`FormingPoint` 区分已确认与形成中的拐点；形成中候选须严格越过最后一个确认拐点价格。`SwingIndicator.Marker` 仅当截至当前根已确认且位置正好等于当前根时显示价格，分形与突显指标通常返回 `NaN`。`SwingPointIndexes`、`SwingPointIndexesUpTo`、`SwingPointIndexesBetween` 按升序返回已确认位置。
- `Series.ZigZagDefault` 使用最高价、最低价、收盘价和十四周期 ATR；`Indicator.NewZigZag` 使用同一价格来源，`ZigZagFixed` / `ZigZagATR` 提供常用阈值，`ZigZagWith` 可分别指定低点、确认价格和阈值。动态阈值在创建新极值时锁定。
- `ZigZagIndicator.Value` 返回包含趋势、最近确认高低点、当前极值和初始区间的不可变状态；`PivotHighs` / `PivotLows` 标记实际确认新枢轴的 K 线，`Swings` 返回可直接用于信号规则的摆动，`Pivots` 合并为交替枢轴序列。
- `AdaptiveZigZagConfig` 从可平滑的 ATR 生成阈值并应用上下限；`SlopeChangeConfig` 比较转折前后最小二乘斜率，要求反向斜率持续若干根后在过渡区间选择极值并按 ATR 位移过滤。斜率变化检测只读取查询索引及之前行情。
- `SwingDetector` 统一返回 `[]SwingPivot`；`NewCompositeDetector` 提供交集或并集，`NewConsensusDetector` 按索引容差聚合同类型枢轴，每个检测器在聚类中计一票。代表价格取同类中更极端者，输出前处理共享索引并去除同向较弱枢轴。
- 支撑/阻力趋势线实现候选搜索、评分、触碰容差、因果模式与线段元数据；`SwingRetracement` 在最近确认摆动高低点之间按比例计算回撤；`VolumeProfileKDE` 用高斯核估计成交量密度并支持滚动或全历史窗口。

## Elliott、Wyckoff 与 LPPL

Elliott 分析由基础到高层组件组成：

```go
history := ta.ElliottMinor.RecommendedHistory()
swing, err := ta.NewElliottSwing(2, 5, fromPrice, toPrice, ta.ElliottMinor)
metadata := ta.NewElliottSwingMetadata([]ta.ElliottSwing{swing}, prototype)

swings := ta.NewElliottSwingIndicator(s, 2, ta.ElliottMinor)
ratios := ta.NewElliottRatioIndicator(swings)

prototype := s.Bar(0).Close
generator := ta.NewElliottScenarioGenerator(prototype)
set := generator.GenerateAt(swingList, ta.ElliottMinor, &channel, last)
facade := ta.NewElliottWaveFacadeFractal(s, 2, ta.ElliottMinor)
phase := facade.Phase().Value(last)
trend := facade.TrendBias().Value(last)

runner := ta.NewElliottWaveAnalysisRunnerBuilder().
    Degree(ta.ElliottMinor).HigherDegrees(1).LowerDegrees(1).Build()
analysis, err := runner.Analyze(s)
```

- `ElliottDegree` 覆盖从 Grand Supercycle 到 Sub Minuette 的九个级别；`RecommendedElliottDegrees` 按周期长度、K 线数量和最小适用级别评分排序。
- `ElliottPhase` 区分五个推动浪和三个调整浪；`ElliottSwing` 校验索引、价格和级别；`ElliottSwingMetadata` 汇总摆动最高最低价并支持子集和切片；`ElliottRatio` 保存比率数值与回撤/扩展/无类型。
- `ElliottFibonacciValidator` 默认容差 0.05，按各浪幅度比率范围验证并输出 0–1 邻近距离评分；`ElliottSwingCompressor` 可按幅度、最小根数、百分比阈值过滤并合并相邻同方向摆动，返回新切片。
- `ElliottSwingIndicator` 将确认的分形高低点合并为交替枢轴并形成带级别的摆动，支持分形、既有 `SwingPair`、ZigZag 适配及外部快照注入；`ElliottRatioIndicator` 读取最近两次摆动，优先计算扩展比率，否则回退为回撤比率，`IsNearLevel` 判断容差内是否接近目标比例。
- `ElliottConfidenceScorer` 按斐波那契邻近度、时间比例、第二与第四浪交替、通道遵守和结构完整性加权评分；`ConfidenceProfile` 支持自定义因素与权重，默认模型与 `PatternAware` 模型为不同调整模式使用不同权重。
- `ElliottScenarioGenerator` 从可行起点探索推动与锯齿、平台、三角形、复杂调整模式，并按结构约束评分后按最低置信度、完成度、浪数、跨度和编号排序、按起点多样性与最早起点修剪；提供 `LastDiagnostics` 与独立 `Copy`。
- 高层指标包括波数、价格通道、情景门面、趋势偏差、投影、汇合评分、失效价与失效聚合模式、阶段与无效信号；`ElliottWaveFacade` 用同一摆动源延迟构建整套组件，支持分形、非对称窗口、ZigZag、自定义价格源、容差与压缩器。
- `EmpiricalElliottWaveForecastIndicator` 从因果历史特征与已确认看涨推动阶段寻找近邻，输出持有期为一根 K 线的波数分布与阶段概率；`ElliottAnalysisResult` / `ElliottWaveAnalysisResult` 保存单级别、多级别、临时终端浪、置信度分解、窗口插值和跨级别排名。
- `ElliottWaveAnalysisRunner` 支持链式逻辑画像、自定义序列选择器、分析函数、摆动检测器、过滤器、置信度模型、层次检测、窗口锚定、当前周期搜索与历史宏观结构搜索；支持分析、历史和窗口选择，以及滚动前推与规则层。

Wyckoff 由结构、成交量、事件与阶段状态机组成：

```go
tracker := ta.NewWyckoffStructureTracker(s, 2, 2, 0, breakoutTolerance)
volumes := ta.NewWyckoffVolumeProfile(s, 5, 20, climaxThreshold, dryUpThreshold)
detector := ta.NewWyckoffEventDetector(s, retestTolerance)
structure := tracker.Snapshot(last)
volume := volumes.Snapshot(last)
events := detector.Detect(last, &structure, &volume, &previousPhase)

phases := ta.NewWyckoffPhaseIndicator(s)
current := phases.Value(last)
rangeLow, rangeHigh := phases.TradingRangeLow(last), phases.TradingRangeHigh(last)
since := phases.LastPhaseTransitionIndex(last)

facade := ta.NewWyckoffCycleFacade(s)
cfg := ta.DefaultWyckoffCycleAnalysisConfig()
cfg.HigherDegrees, cfg.LowerDegrees = 1, 1
result, err := ta.AnalyzeWyckoffCycles(s, cfg)
```

- `WyckoffStructureTracker` 根据最近确认的分形高低点维护区间上下沿，保留历史极端边界，并按区间宽度乘突破容差标记突破；`WyckoffVolumeProfile` 比较短长期成交量均值比值，输出原始量、相对量、高峰与枯竭标记。
- `WyckoffEventDetector` 根据结构快照、成交量快照和前一周期的 `WyckoffCycleType` 生成 `WyckoffEventSet`，事件包括初撑、初压、卖出/买入高潮、二次测试、强势信号、上冲、弹簧、最后支撑点、最后供应点、区间突破与跌破。
- `WyckoffPhaseIndicator` 每根先将上一阶段置信度衰减为 95%，再按事件顺序推进积累/派发周期与 A–E 阶段；置信度低于 0.15 时回到未知阶段；周期或阶段变化时记录转换位置，事件集非空时记录最新事件索引。
- `WyckoffCycleFacade` 将阶段、区间与转换索引封装为同一配置的查询接口；`AnalyzeWyckoffCycles` 从更高偏移降序到基准零再递增到更低偏移，每个级别按偏移调整摆动窗口、成交量短窗和两倍调整的长窗；空序列或空行情返回错误。分析配置可选提供 `SeriesSelector`、`ConfigurationProvider` 和 `AnalysisRunner` 回调，跳过原因与空配置分别记录。

## 序列化

- `IndicatorSerializationToJSON` / `IndicatorSerializationFromJSON` 支持指标、规则、策略与绩效组件的描述符 JSON 序列化和反序列化；`ComponentDescriptor` 提供类型、标签、参数和子组件结构。
- 覆盖价格、成交量、常数、对数收益、SMA/EMA/RSI/MACD/MACDV/ROC、增益与损失、极值、TR/ATR、方差与标准差族、布林带族、PercentB、抛物线 SAR、Chop、卡尔曼滤波、累加、前值、求和、均线与 KiJunV2、振荡器、成交量、趋势、统计、辅助、均线组合、相关熵/运动学卡尔曼、分组预测与 LPPL、Elliott、Wyckoff 等类别。
- 规则注册表覆盖复合、比较、交叉、固定索引、投票、阈值、时间、区间、斜率、持仓时长和止损止盈；策略重建支持 `BUY`、`SELL` 起始方向及依赖交易记录的退出条件；绩效注册表同时接受规范简单名与完整包名。
- 部分类型（如盘口 5 个指标与 `EntryEdgeIndicator`）拒绝序列化；`EdgeDecaySlopeIndicator`、`ElliottConfluenceIndicator`、`EmpiricalElliottWaveForecastIndicator`、`ForwardForecastIndicator` 和 `CombineIndicator` 等无法匹配构造器的类型在反序列化时明确报错。未注册类型始终报错，不会静默重建为不同组件。

## 订单簿与盘口

- `NewOrderBook` 创建不可变盘口快照；`Apply` 更新一侧，`Invalidate` / `Replace` 处理失步后的恢复。
- `NewBookFeed` 接收带可用时间的市场快照，`BookAtBegin` / `BookAtEnd` 决定对齐边界；静态行情通过 `feed.Align(s)` 获取 `AlignedBooks`。
- `AlignedBooks` 提供 `Spread()`、`MidPrice()`、`Depth(ta.Bid, 5)`、`Imbalance(5)`、`Ready(5)` 等查询；数据不足或交叉盘口按对应规则返回 `NaN`/假。
- 盘口指标与规则可直接用于策略条件，支持根据深度、失衡和就绪状态生成交易规则。

## 示例包

所有示例位于 `examples/`：

- `examples/strategies`：ADX、CCI 修正、全局极值、MACD-V 动量状态、移动动量、RSI2、净动量、不稳定指标、HighReward Elliott 策略，以及按星期、小时、分钟命名的策略与参数排列构造。
- `examples/rules`：`RsiThresholdRule`、`ClosePriceCrossedMovingAverageRule`、`EvaluatedRule`、组合规则与盘口规则。
- `examples/datasources`：CSV、Coinbase JSON、Binance JSON、Bitstamp 逐笔、Yahoo Finance HTTP 与 Coinbase HTTP 数据源，包含分页、缓存、持续时间和错误路径。
- `examples/backtesting`：双均线回测、执行模型对比、范围研究与交叉研究、逐笔成交与批次匹配、永续合约资金费、杠杆与倒价格序列。
- `examples/analysis`：事件同步、领先滞后相关、动态时间规整、事件互信息、冗余分析与 SMA 周期扫描、策略成本与趋势线摆动分析。
- `examples/portfolio`：静态目标权重、每月再平衡、3% 漂移带再平衡、九套相关性预设、文本矩阵、完全链接层次、最小方差配置、CSV、AI 提示和 HTML 报告。
- `examples/analysis` / `examples/research` / `examples/walkforward`：参数搜索、遗传与粒子群、保留窗口、网格搜索与跨折研究。
- `examples/forecast`：EWMA 状态、粗波动、在线变点、滚动共形校准、运动学卡尔曼、自适应噪声、相关熵与十一种蒙特卡洛方法对比。
- `examples/elliottwave`：级别与摆动演示、宏观周期检测、锚点注册、配置预设、回测与报告。
- `examples/wyckoff`：Wyckoff 周期演示。
- `examples/charting`：图形数据层与纯 Go PNG 渲染（蜡烛图、相关性热图、树状图）；依赖标准库 `image/png`。
- `examples/replay`：回放工作流、运行目录与追踪流解析、导航、图表模型和语义 JSON/摘要。
- `examples/barseries`、`examples/indicators`、`examples/bots`、`examples/quickstart`、`examples/num`、`examples/benchmarks`、`examples/logging`、`examples/doc`：K 线构建、指标 CSV、实时机器人、快速入门、数值精度对照、性能基准、执行日志和文档工具。

## 实时交易与构建器集成

- `LiveSeries.TradeBarBuilder()` 配置周期后，`IngestTrade` 与 `IngestClassifiedTrade` 在同一持久状态中聚合逐笔成交；`BarBuilder()` 按工厂规则创建普通构建器。
- 同周期成交替换当前末根，跨周期成交先写入上一根再对齐到新周期，缺失周期不补空 K 线；构建器配置与逐笔摄取由序列写锁保护。
- `RealtimeSide`、`RealtimeLiquidity` 分别保存买卖和 maker/taker 的成交量、成交额与笔数；`Bar.Realtime` 和 `Bar.AddClassifiedTrade` 暴露实时分类信息。

## 极端数值与序列工具

- `num.Num` 提供十进制与双精度之间的精确转换和统一字符串格式；极端浮点路径在次正规结果、相反符号极值、溢出和尺度下溢时保持有限/`NaN` 规则。
- 幂运算支持十进制整数幂与小数幂：整数部分使用保护精度，`PowInt` 和 `Pow` 对非有限结果返回 `NaN`。
- `FindMissingBars`、`FindOverlappingBars`、`ConvertBarSeries`、`AggregateBars`、`SortBars`、`AddBars` 与 `BarSeriesDeltaYears` 用于序列检查、类型转换和时间聚合。
- `NewSeries` 与 `ConvertBarSeries` 在转换类型时保持 K 线周期与结束时间，排序按结束时间严格递增。

## 限制与约定

- 不提供 GUI/Swing 式窗口显示层；图形能力为数据模型与 PNG 文件输出。
- 未实现无精度上限的十进制运算；十进制默认精度为 16，`num.ParsePrecision` 可指定有限有效位数，自定义精度使用 `HALF_UP`。
- 指标、规则和序列化组件对无效参数、越界索引或跨序列操作会明确 panic 或返回 `err`；需要预热的指标在预热期返回 `NaN`/不稳定结果。
- 序列化仅支持已注册的组件类型，不支持的类型会返回错误。
- 多线程回测中，策略、仓位和报表回调需支持并发调用；有状态规则每次回测应独立创建。
- 测试使用的输入行情文件位于 `testdata/reference.csv` 与 `testdata/varied.csv`；测试均为自包含的属性/行为验证，不依赖外部运行环境。
