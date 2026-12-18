# §414 峰值区间、命令报告与双帧接入回归（2026-12-18）

接续[§413](parallel_selected_summary_hmc_retry_contract_20261216.md)，本地 main 从 77a09c81c 快进到远程 36d4bbc0a（含 Workbench 合入），分批推送后冻结 `be7853ff341859b89db10e4048b6f6dfa00b3229`。80 个唯一 ID，29 勾选（28 实现已交付、1 原有限合同），51 开放（20 部分、27 待实施、2 待验收、1 验收中、1 持续执行）。本批**新增完整 0；进入主干且通过定向验证的工程子能力 10，非发行数；机器 1/2，整题人审 0/2**。全仓红，不放行。

## 1. 两条工作线和接入修复

- 只读追加：`c39be6063` 两轮验证复现精确函数仍被按补丁重复派发。只在当前验证、源计划与提交、补丁和影响账、仓库映射、源码摘要、已执行变更行均吻合时消除重复工作；保留外部任务、同名歧义、重试和未证断言。`6c10d60f3` 在转换前定位内联报告与已有显式比较的冲突双方，同步工具、教学和诊断，报告实际值不等于精确断言，调用方不是额外进程。
- IO 与调度：`2e6253ca8` 只用区间长度×深度为展示选段，保留端点、时序、原索引和字节限额；不参与证明。`808bf2bbf` 在预览前按完整连续峰段记录最短、最长，遇更高峰重算，等深交接不切断；每组及小计独立，传至表注、调查、成文和图，紧凑预览仅共享同一已发布视图的标题。
- 集成：`f378d9e11` 恢复配对帧两侧等待量测，限可验证且窗口定义相同的比较；`d40968750` 恢复只读调度循环原样，在吸收新增输入后判断重复拒绝，保留有截止期限的已接收答案，未发出的可选追问不能称为已执行。
- 原生事实：`3271eb6f1` 精确核四种结构新增九个字段的顺序、类型和标签，逆向核旧指纹；`e89d1a976` 封存帧私有证据、隔离展示投影；`499b3775f` 按配对资格和时钟、目标、窗口约束字段与帧结论，弱关系不得升级；`be7853ff3` 仅在原件版本当前、物理路径唯一对应时恢复请求路径拼写，歧义与链接重定向不接管。保留具体时间窗因果投影和自动补齐，不用正文关键词裁决。

对照 HarmonyOS_PerfMcpServer-main：`core/llm_contract.py:116–146` 核验分析过的成员后回原字段核值；据此分开“引用哪一行”和“该证据能证明什么”。`core/preprocess/io_ops.py:129–156` 按接触 20 ms 桶的记录数看趋势，同桶短请求未必并发。这里沿用原窗半开区间逐段计算，不能用桶数替代瞬时峰值，也不从相邻负载推主因。

## 2. 同代验证与生产边界

- 工作目录 `/Users/han/hmc-work/ownership-timeline-414-final.rYuWop`，首轮 `/Users/han/hmc-work/ownership-timeline-414.R9qfOX`，结果 `eval/results/hmc_ownership_timeline_20261218_v1`（本机保留，原始输出不入 Git）。首轮 timeline、graph、inline、peaks 红及修正日志均在；中间编译失败、紧凑旧合同失败保留。808bf2bbf 的预检有 7 个定向任务及竞态任务失败，当场停止，未启动真实模型、冻结或全仓。
- 修订中保留 dispatch-fix、retention-red-isolated、proof-diagnostic、alias-red 等原证。双帧先重现 /var 与 /private/var 同一原件在比较阶段无有效操作数；验证当前物理身份后，原路径与别名均走精确请求归属，未放开失效来源。最终预检 55/55（focused-414 是 8 包 17 顶层、25 子例；竞态 12 包 263 顶层、409 子例全部通过）。不替代全仓。
- 内部 CLI `5b3cf8aee44a6b3a3bb47d5998264d1f318e18fa0de103ac32af6e0e51844a68`。复核东湖基线 105 冷启动原件元宝 57534 [10722.622822,10723.407564) s、网易云音乐 36434 [5969.994941,5970.622586) s 的 window_stats、root_cause_rank；保留头部状态缺失，不当作块请求配对或其他东湖样本的验证。参考仓 PCAP 原件 6,101 条记录，五组独立核验通过，见 native-evidence.json；不外推自然入口、零命中或设备因果。
- Linux/Windows amd64 内嵌件与[来源清单](../third_party/trace_streamer/PROVENANCE.json)一致。`make verify-trace-streamer-commercial-release` 退出 2，production-414.json 为 NOASSERTION/blocked，仍缺逐件授权、SBOM、依赖许可包、第三方声明、源码和构建证明。未发行；活动 WAL 未证零副作用，不接生产。
- 冻结 SHA-256 6f52841508c9b1f9fb0d3f46f4827561988668d6acb40d3f59c6f8618a8ca9a1。仅一次 `go test -json ./... -count=1 -timeout=30m`，进程退出 1，全仓 92 包过、6 包失败（41 项顶层）、12 包跳过；顶层 27558 过 / 41 失败 / 135 跳过，子例 33993 过 / 22 失败 / 39 跳过。v1/v2/v3 原证 930/161/23 件，末代索引 `bb615bca260a9f2e4c866e65776f4bf7989b1ff7af84c45670fefecacce89d14`。冻结差异、非 JSON、重复均为 0；tracequery 因 panic 另有 24 条已启动未终态，后续未运行也不算通过，详见 full-stats.json。失败未重跑覆盖。

### 按影响面处理的全仓红项

1. 先保查询可用性和因果边界。tracequery 的 HMC377 在仅传入链和统计、无物理索引时进入 scheduler_mechanisms.go 的索引解引用；应只跳过不可量测的调度分支。HMC378 新增两条帧路径直接调用阻塞行构造器，应共享只读锁元数据解析和统一准入，不能绕开拒绝规则。三处锁值复制须改用安全上下文派生。
2. 比较字段落在已封存的首个同域记录（trace_query.go:11128），破坏源记录身份。HMC312/351/354 重复展示、HMC321 时间线标题丢失 [1,2) 端点，优先让比较数独立承载，保留报告身份、原始查询、自动补齐、去重和防篡改。
3. 东湖链上 JIT 2.388 ms 在语义证据中，优化总览缺席。旧成员在新 Running 量测判定前就被移除，失败时不能丢原有链上墙钟；仅逐成员交接成功量测，不把工作墙钟充 CPU、不把 GC 工作充暂停。优先级反转证据仍在但排名和编号变化，须分清大核空闲重叠与可优化量、就绪与运行；复核等待/工作归属及各展示面。HMC376/377 还实测到 30.000 ms 采集区间仅剩 29.900 ms 运行、75.656 ms 仅剩 62.624 ms 运行，整段墙钟与其中运行应保留不同量尺，不得互相替代或叠加；同一目标按名和按 ID 的归属也须一致。
4. 工具结构和读者语言：保留组合诊断，不能因附带帧修复字段吞掉其他独立错误的教学；核验来源标题旧指纹、帧选择表的真实激活、比较字段传播、跨文件归属、引用权限、统一词表及登记表。另有 frame_catalog 缺 metric_refs（须与导航和指标权限区分）。不可简单更新期望值或加豁免。
   **跨入口优先**：本次快进带入 answer_document_runtime_comparison.go:130 → checkWorkbenchFrameAnswer → frameSupplyStatement.mentioned，已核到按首段词或数字返回拒绝的路径。宜先用目标/参考、窗口、来源、量尺、已发布事实 ID 绑定结构化声明，保留矛盾负例；语言提示不担任硬裁决。此为静态发现，不是本批 A/B 运行路径，未销账。
5. 二进制终态发布：7 万→12 万行累计分配增量 943,640,896 B，高于上限 911,908,864 B，§413 同测增量 910,038,280 B。下一步用分配剖析隔离新增的逐行开销，优先核对 ftrace 头快速路径是否重复分配尾匹配与完整索引；未定位前不判定单一原因。维持原资源上限。

与 §413 的 full.log 按包和完整测试名复核，以下顶层失败上批均通过，定义这些测试的文件相对同步前未变；这不等于逐项定位了首个引入提交。子例不另增任务数。

- tool（29）：`TestNormalizeEmitAnswerBlock_AllFieldsPropagate`、`TestAnswerDocumentTopLevelInputFacesArePublishable`、`TestHMC312PublicRepeatedTimelineDisplay`、`TestC8Prose1SemanticOptimizationFacesRegime`、`TestElimSemanticSelfSemDonghuHighSeat`、`TestElimV2RankFoldDirectionAdoptionDonghuFlagship`、`TestElimOverviewDonghuJitEngineRealWitness`、`TestGatedCalDegenerateArmCompositeNeverWearsFull`、`TestRNB5BMicroFoldCensusCountsMembersDonghu2955`、`TestXLANE3TwoStepFusedBoardsDisambiguate`、`TestHMC378ReaderWordsARecordedWaitOnEveryCellOfItsRow`、`TestHMC378RecordedWaitPhraseHasOneSource`、`TestSourceTitleRungLeavesSchemasWithoutSourceOwnedChoicesByteIdentical`、`TestDiagramIdentityAuthorityCensus`、`TestEmitAnalysisComposedRuntimeRepairPublic`、`TestEmitAnalysisComposedBoundedEffectRepairPublic`、`TestEmitAnalysisHardArmCensus`、`TestInfoContractDisplayedClaimsHaveRealConsumers`、`TestHMC321NativeIntervalEndpointsPublic`、`TestSemanticWordingLaneLint`、`TestTraceCapabilitiesPublicCompleteDiscovery`、`TestHMC377R11OwnWorkAccountNeverJoinsASameKindSum`、`TestHMC377OwnSpanIsNotPricedByTheThreadsOwnRunningSegment`、`TestHMC376ArkTSLocalGCOnTargetIsDeterministicWork`、`TestHMC376ARTGCWaitOnTargetIsOnChainAndSiblingsStayBackground`、`TestHMC376TargetPlatformFamilyKeepsItsSeat`、`TestHMC376TargetAddressedByNameSeatsLikeTargetAddressedByID`、`TestHMC376TargetCollectionsFillTheirSeatsFirst`、`TestHMC378BuiltInWaitNameIsARecordedWait`。
- tracefence（1）：`TestImpactCaliberWords_NoHandCopies`。
- tracequery（2）：`TestHMC378BlockingSpanRowsPassTheRefusalGuard`、`TestHMC377PublishedVocabularyFamilyHoldsItsSeatAndLeavesTheClueFace`。
- types（3）：`TestBusContextCopylocksVetClean`、`TestProducerPrecedenceNotReimplementedInline`、`TestCrossArtifactFoldProducersAreRegistered`。
- hitraceconv（1）：`TestProfilerTerminalPublicationResourceBound`。
- agent（5）：`TestNoInternalTermsInHints`、`TestHMC351PublicNativeOutputReusesDataKeepsBothQueryNotes`、`TestHMC354NativeSupplementReusePublicBoundary`、`TestSessionAnyCausalSignalFeedsAdvisoryLanesOnly`、`TestHMC378SideFileWordsARecordedWaitAsAWait`。

## 3. 两例并行与人工审计

单屏障各一次，完成模型请求 A 14、B 24，实际交叠 36 对、最长 18.952 s，歧义 0。启动器两端退出均为 0，不代替用例 verdict。

### A · trace_io_inflight_overview · 机器通过，人审未过

eval/results/hmc_ownership_timeline_20261218_v1/A/trace_io_inflight_overview-20261218-010216（296 s）。按自然问题逐行复算 eval/fixtures/hmosperf_io_inflight/events.systrace，与 expected.json 和 run-1.primary.md 对照。一次 window_stats，原窗 [1.000,1.010) s。下表前三数依次为窗内发起、其中获配、与窗相交的完整配对；最后两列的量纲不同。

| 组 | 三数 | 峰值 / 均值（个） | 并集 ms | 累计请求·ms |
|---|---|---:|---:|---:|
| RQ 8,0 读 | 6 / 3 / 4 | 2 / 1.4 | 10 | 14 |
| RQ 8,0 写 | 2 / 2 / 2 | 1 / 0.6 | 6 | 6 |
| BIO 8,0 读 | 1 / 1 / 1 | 1 / 1 | 10 | 10 |
| RQ 8,1 读 | 1 / 1 / 1 | 1 / 0.4 | 4 | 4 |
| RQ 8,0 读写小计 | 8 / 5 / 6 | 3 / 2 | 10 | 20 |

- 原生四格、表、行注正确，包括写峰两段 [1.001,1.003)、[1.005,1.009)，分别 2 和 4 ms；右端 1.010 s 完成不计为窗内完成。全族 10 / 7 / 8，窗外起点 1；未配对发起 1、歧义 1 组、抑制 2 次。不把层间端点当作去重请求。
- 调查先多嵌套一层 native_fact_handoff，再把来源和时间写入不接收它们的成员；两次拒绝后第 3 次接受。解释已把抑制次数称“组”，把分方向峰值用于同设备。成文可见第 1 行 4＝3＋1、分组零贡献和全族边界，仍自写了重复表及相互冲突的概括。
- 正文第 26、30–32、167–168 行等：将发起完成差全归跨窗，忽略歧义和缺失；把写组 4 ms 空档搬给读写小计（实为 0）；面积小不推出占窗比例有限，平均低于 1 不推出不重叠；相交配对不等于窗内发起获配。“没有排队迹象”与后文不可判定冲突。不能从已配对请求推设备排队或排除排队、忙闲、线程阻塞，也不能据一条 BIO 推广到整个路径。无图，不验收图。保留 HMC-08.3，不放宽断言。

### B · proof_probe_independent_command · 机器未过，任务实测分项齐、全局未过；仅补探针未触发

eval/results/hmc_ownership_timeline_20261218_v1/B/proof_probe_independent_command-20261218-010216（225 s）。按 proof_probe_independent_command.oracle.md 及其继承的 native_registration_independent_command.oracle.md 逐项查实际产物，不重跑。

- 首次声明额外的 -5 子进程，被正确拒绝；第二次保留 -5 调用要求，只给 7 的命令声明两个 report_as（标准输出、退出状态），不是预设精确比较。源计划 plan-1797584628934656000-49952，隔离交付 3a7ee5be0f39bfdf7af29791f9b5229e0ee3ed75。原仓仍 f468a974ecbd3f1d8bf20b3968454d5c1244bc40。run-1.applied-tree 与原夹具递归差异仅 packages/widget/widget.py 第 2 行 +1，测试、配置与依赖未改。
- 三个原生方法 test_negative_integers / test_zero / test_positive_integers 有实际调用和断言结果。源计划另有 increment_caller_probe，直接导入并断言 increment(-5) == -4，执行 fbd4cb5e… 等通过，目标文件哈希 833556db… 的第 2 行在已执行行内。原生方法不能替代调用方单独执行。
- 独立命令在 packages/widget 下为 python3 -c 'from widget import increment; print(increment(7))'。源报告、累计复核及补登沿用 invocation cf75f0ce0aed96cdd6a7c185b316a6e0、规格 7d327b90…、同一源提交及交付摘要，标准输出 OAo=（8 加换行）、退出 0，终端也如实给出。没有靠再跑独立命令补证。
- 追加 plan-1797584735699731000-49952 实为 native_test_registration，零改动、重验 3 条原生断言、无新探针。即便批次名含 proof-probe-plan，也不是 proof_probe_only。全局 verification_proof_incomplete：3 missing、2 unverified 均指 bc_subproject_import，引用测试模块第 3 行导入，不在三个方法体内。引用、执行过函数、证明导入并保持依赖不变是不同义务；不能把调用方独立执行的证明权授给原生负数方法，也不能按探针声明自动通过复合合同。保留只读补登未验证终态；未覆盖其他负向及仅补探针自然入口。

## 4. 开放项优先级（51 项）

逐号与主账对齐，每个开放 ID 只列一次。保留高影响或已证可复现项在前；模型偶发误述继续记账，但不无限重复同题。

| 顺序 | 下一步与验收条件 | ID | 数 |
|---|---|---|---:|
| 1 | 先修无物理索引崩溃和阻塞准入、原生比较污染、东湖链上归属及全仓红项。接续 IO 的三种计数、空档和面积按组同源，禁止从请求深度推设备状态。 | 08.3、12.5、01.2、01.3、16.5、16.4、18.4、02.4 | 8 |
| 2 | 区分可执行断言、模块导入与源码不变义务，拆分证据后核验只读补登负向及仅补探针独立命令同代传递。 | 18.5、18.2 | 2 |
| 3 | 先修二进制终态分配回归，轮换真实二进制查询的未判定、重查、目标零命中及采样解释。已有精确地址通过不外推，实物命令行复核不代替自然入口。 | 06.2、17.6、09.3、03.2、05.2、05.3 | 6 |
| 4 | 东湖稠密原窗、阻塞与平台语义；随后精确帧、刷新率、全帧分母及帧连接。 | 04.3、04.5、04.7、12.2、12.3、12.4、12.6 | 7 |
| 5 | 资源分布、频率、页面与多采集比较。先验全集、分母与逐维可比性。 | 08.1、08.5、08.6、08.7、08.8、10.2、10.3 | 7 |
| 6 | 有现成样本的堆、内存和退出优先；硬件信息、拓扑、算力、温控与 PMU 需实物。 | 14.1、14.2、14.3、14.4、14.5、13.1、13.2、13.3、09.1、09.2 | 10 |
| 7 | 业务、无线和媒体多阶段关联需同一实例与原始连接。 | 04.4、04.6、06.3、07.1、07.2、07.3、07.4 | 7 |
| 8 | 可验证优化建议、并行机会和 Sendable 适配。 | 15.1、15.2、15.3 | 3 |
| 持续隔离 | 活动 WAL 未证零副作用，不接生产。 | 17.7 | 1 |

旧 IO 解释、代表选择的自然触发、图主体与关系、栈深度误述、采样和权限空白继续留账。未在本批触发的场景不外推；活动 WAL 未接生产。
