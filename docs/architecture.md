# 架构设计文档

codrax 是一个**代码分析 + Log/Trace 分析 + 变更提议**工具：

- **读模式**（默认）：用户用自然语言提问，系统经过一条确定性的主流水线 `analyze → explore → extract → finalize`（4 个阶段，每个阶段一个专用 Agent），产出带 citation 的结构化答案；当用户附加运行时日志时再前置 `log_triage`，附加性能 trace（HiTrace / atrace / systrace / perfetto）时再前置 `perf_triage`。**不触碰源文件**。
- **写模式**（CLI 仍需 `--mode=write`,默认进入 Auto Pilot apply；`--write-phase=plan|verify` 是高级 lane;REPL 可由 `/mode write` / `/write` 显式进入，也可由结构化 TurnPolicy `route=write` 自动进入 Auto Pilot；`codrax.yaml :: write_enabled: false` 为组织级 kill switch,默认 true）：复用读模式的 analyzer 做请求分类，再由 controller-first durable DAG 自动探索、拆批、规划、应用到沙箱 git worktree、验证、失败后 replan。低/中风险自动推进，高风险暂停审批，critical 自动拒绝；主仓库 HEAD/merge 字节永不自动变更(两个显式授权例外——显式 ff `/merge` 与经授权的裸目录自动初始化,见 §8.12 / §8.13)。

流水线拓扑硬编码在 `internal/orchestrator/topology.go`，运行时不可覆盖。

**§357 I/O 活动量尺与离线报告闭环（2026-11-05，main）**：源码 `06972da83780a5241bba98817fcb2d2a7a2ff91e`。原生背景指数保留独立正值和未计入标记；同源事实限定贯穿工具、覆盖摘要和成文。离线报告将数值、计数比较方法和解释边界作为同一行的独立预算段，不让 480 字节裁掉限定，不改每步/全报告行帽、数值 wire、Trace 投影与自动补齐。原东湖真实报告测试及唯一冻结全仓 98 包通过，§356 原失败保留。完整新增 0、子能力 1、开放 50。原网易云完整 ftrace 与二进制分段自然题机器 2/2、完整人工 0/2；已核原生事实，不销正文、范围交接及展示预算缺陷。详[汇总和 ROI](../eval/parallel_selected_summary_hmc_io_report_qualification_trace_binary_20261105.md)/[人工审计](../eval/parallel_selected_summary_hmc_io_report_qualification_trace_binary_20261105_manual_audit.md)。WAL 生产 NO-GO。

**§356 I/O 活动量尺候选，冻结失败未发布（2026-11-05）**：复现背景活动指数把未记账的 D/IO 等待写成实测零。候选以一个生产者口径统一原生摘要、工具显示与共享观测覆盖的字段限定；合法正值、独立实测零、原配对和 Trace 因果权限不变。实际成文收到 `not_accounted` 与完整限定，未消除调查解释对配对范围与设备状态的误述。原 IO 机器/人工 FAIL，既有只读登记独立恢复终态有限 PASS。唯一冻结全仓 97 包通过、1 包失败：`tracediag` 离线报告旧断言仍要求缺测为零；候选源码不提交，保留 274 件原始证据。完整新增 0、已交付子能力 0，79 项中 29 完整、50 开放。详[批汇总和 ROI](../eval/parallel_selected_summary_hmc_io_activity_qualification_registration_20261105.md)/[手审](../eval/parallel_selected_summary_hmc_io_activity_qualification_registration_20261105_manual_audit.md)。下一代覆盖同源报告消费者和原有因果合同，具真实材料的 BRBE 子范围先于缺材料格式；WAL 生产 NO-GO。

**§355单次上下文内完整事实行复用（2026-11-05）**：源码d81067e8d8e98318003831db025eaf41ab4a01c0，5Go（4生产/1测试）、248增12删。公开实际query→Finalizer复现IO完整行被专用账户和请求事实段重复发送；仅在同一次受保护ledger渲染中，以完整public typed record及原渲染行精确相等复用。完整定义先写，后续引用仍带源/query-result定位，每段原scope/owner/量尺说明不变；未知窗、不同源/query/payload/值/Notes/生产者不得借用。引用不持久化、不授来源/总体/因果/完成权，不改ledger、模型schema或私有表资格。局部账户17513→16914B、省599B（未扣新增引用说明），不冒全提示/token降幅，不继续局部微调。

唯一冻结全仓98包28780顶层/34627子PASS，零FAIL；完整网易云82.8MB/元宝63.7MB实际query→Finalizer保原数值/因果投影。原IO自然题及sample-only真实30MB原件各n1，机器2/2、整答人工0/2：IO四组24数正确但低深度被升硬件无积压/排除卡顿；采样164/259、独立分母/CPU记录位置/完整单帧正确，未知状态仍被写成执行过。自然新引用均NOT_TRIGGERED，不借公开绿销账，08.3仍验收中；完整新增0、子能力1、29完整/50开放。513件保原，见[§355汇总/全50项ROI](../eval/parallel_selected_summary_hmc_context_row_reuse_io_binary_20261105.md)/[完整手审与配对纠正](../eval/parallel_selected_summary_hmc_context_row_reuse_io_binary_20261105_manual_audit.md)。保留合法算术/重试、Trace投影/自动补齐、原4根因/闭合睡眠及WAL生产NO-GO；旧重复查询、完整输出复用/预算和只读剩余矩阵继续开放。

**§354代表选择有限交付与只读登记验收分账（2026-11-05，历史）**：既有生产实现经原自然题真实验收，线程/窗口/每组预算贯通8计划、2组、4选/4未选及同代索引和名册；正文、进度表和导航一致。按最初HMC-11.2软排序/独立覆盖/未选安全合同完成该项，累计29完整/50开放；不把原生栈深度写成调用箭头的整答FAIL销掉，也不暗加新聚类/回写/WAL义务。只读缺来源终态真实恢复执行PASS，proof成功但整体仍unverified；真实重试分支未触发，旧§352失败保原。

源码f88efa385a753780af7c67f19fc13cf6227ac7c3仅3个Go测试文件、216增2删，无生产改动：新独立retry-audited入口逐次记规划尝试、只准一个最终零变更登记，旧单dispatch入口/断言保留，恢复/原件/新执行/缺来源终态门不变。公开普通/自动补齐复用诊断原本已绿，不伪称新生产修复。相关/race/原因果及完整网易云82.8MB/元宝63.7MBquery→Finalizer通过；冻结后唯一full98包28777顶层/34606子PASS、零FAIL，476件保原。详[§354汇总/全50项ROI](../eval/parallel_selected_summary_hmc_registration_attempts_representatives_20261105.md)/[分轨手审](../eval/parallel_selected_summary_hmc_registration_attempts_representatives_20261105_manual_audit.md)。旧采样/IO、权限/图、自然同源复用与数值限定覆盖仍开放；Trace投影/自动补齐、原4根因/闭合睡眠、合法计算/重试及WAL生产NO-GO保持。

**§353计算限定共享交付（2026-11-04）**：源码061d5c99deee8f34bc35fff658706450e5796924新增producer-owned ObservationValueContext（字段适用域/方法/完整Detail），随ledger、compact、checkpoint、成文整条预算和语义复核保留；Notes/Summary预览不裁掉必要数值限定，超预算整条不选，不留下无条件裸数值。compute_supply_balance把模型方法、逐CPU频率可用性/真实支配频点覆盖和原caveats同源交给消费者；nearest-following或回退权重不是实测覆盖，legacy缺字段仍未知，原数值算法保持。clone与native-core编码明确拥有此字段，不授来源/全集、物理关系/根因或完成权威，不增加模型发射schema或问答关键词门。

§352的含锁拷贝与字段分类FAIL由本代既有ShallowClone及显式native-core所有权闭环；旧原件不回签。19Go（13生产/6测试）及新自然case，共526增3删；相关/race/原因果与整件82.8MB网易云、63.7MB元宝实际query→Finalizer均PASS，冻结后唯一full98包28775顶层/34598子PASS、零FAIL。完整新增0、子能力1共享组，79/28/51不变。真实CPU/原ZIP机器1/2、整答人工0/2：观测并发被外推全系统、采样被升CPU执行时间及坏JSON修补仍FAIL；CPU估算行值/限定均未选，新自然分支NOT_TRIGGERED，不冒context充分或新自然PASS。详[§353汇总](../eval/parallel_selected_summary_hmc_value_context_cpu_binary_20261104.md)/[手审](../eval/parallel_selected_summary_hmc_value_context_cpu_binary_20261104_manual_audit.md)及[§352失败原记录](../eval/parallel_selected_summary_hmc_value_context_resource_registration_20261104.md)。Trace投影/自动补齐、原4根因/闭合睡眠、合法估算/重试和WAL生产NO-GO保持。

## 目录

- [1. 概述与设计哲学](#1-概述与设计哲学)
- [2. 整体流水线](#2-整体流水线)
- [3. 核心组件分层](#3-核心组件分层)
- [4. 用户意图识别](#4-用户意图识别)
- [5. 证据采集与投影](#5-证据采集与投影)
- [6. AnswerDocument 结构化答案](#6-answerdocument-结构化答案)
- [7. 阶段细则](#7-阶段细则)
- [8. 写模式 plan / apply / verify](#8-写模式-plan--apply--verify)
- [9. 数据结构](#9-数据结构)
- [10. 请求生命周期](#10-请求生命周期)
- [11. 关键设计模式](#11-关键设计模式)
- [12. 为什么不走 RAG](#12-为什么不走-rag)
- [13. 运行时子系统](#13-运行时子系统)
- [14. 配置](#14-配置)
- [15. 可扩展性](#15-可扩展性)

---

## 1. 概述与设计哲学

### 1.1 系统目标

codrax 的目标是让一个 LLM 在不出错的前提下回答一个真实代码仓库里的问题，或者按用户描述安全地修改代码。"不出错" 在这里是核心约束：模型说的每一条 file:line 都必须是真实存在的、模型读过的代码，模型给的每一份 plan 都必须能干净地 apply、能跑过测试。

### 1.2 一个核心理念：LLM 只在边界出现，中间数据全是 typed struct

> *打个比方：把 LLM 当作一个会画画的实习生，但只让它在两张工位之间画——一张是"老板交代任务的记事卡"，一张是"实习生回答问题的答题卡"。两张卡之间，所有信息都用打孔的塑料卡片在传送带上传递；不让实习生在塑料卡片上自己写字，因为它一写下游就要靠"猜字"做决定。*

整条流水线只有两个地方让 LLM 自由生成文字：

1. 模型在 prompt 里看到的文字（typed struct → markdown）
2. 模型回写的 tool call 参数（schema 解码 → typed struct）

这两点之外，从一阶段交给下一阶段的所有信息都走 Go struct 通道。**没有"上一个 agent 在最后一行写了 'COMPLETE'，下一个 agent 用 strings.Contains 解析"** 这种隐式协议。新增一份跨阶段数据 = 加一个 typed 字段，加 schema 描述。

这个理念让系统具备两个非常重要的性质：

- **可审计**：调试一个问题时，沿着字段所有 producer / consumer 一路 grep 到底就能看完整路径。
- **可重构**：要换 LLM provider、换 prompt 风格、换 tool 实现，typed 边界是稳定的；任何 prose-heavy 的胶水都集中在 boundary 一处。

### 1.3 Fail-loud 而不是静默兜底

> *像装修验收：水电没过、墙没干就直接停工通知客户，绝不"反正差不多看不见就先贴瓷砖了"。第一次出错就让人看见，比起后面发现一面墙是空的代价低得多。*

如果 LLM 没按约定调 `emit_analysis`，analyzer 就让阶段返回 error，编排器负责按 `pipeline_max_retries_per_stage` 重试。重试耗尽后按错误类型分两条路：**stream 级传输错误**（EOF / 流卡死 / 首字节超时 / 空流 / deadline / 网络抖动，见 `llm.IsStreamLevelRetryable`——HTTP 429/5xx 归 L1，不在此列）硬失败，置 `LastError`、不建 IR、跳过 Phase 2，Run 携错误收尾；**其余失败**（missing-emit / 质量门反复拒绝）不硬杀 Run，而是装一个降级 IR（曾发射过部分 IR 走 `buildDegradedSemanticIR`：保留 RequestModel/hints/predicates，走 probe→evidence→reconcile→finalize；从未发射过则 `buildDegradedFallbackIR` 退化为单 finalize 节点），让下游产出一个诚实的降级答复。这条降级不是"静默生成一个零值 IR 让下游凑合跑"——它带 `SoftAnalyzerError` 用户提示、降级 IR 的 `QualityGate` 诊断项与 operator error 日志三处显式披露。整个系统的所有结构化发射器（`emit_*` 系列）都遵守同一个原则：调用失败，就让本阶段失败。

### 1.4 读取与写入严格分离

读模式工具全部嵌入 `tool.ReadOnly`，写模式工具嵌入 `tool.WriteCapable`。`IsWrite()` 是单一真源，决定一个 tool 在哪种 Mode 下才会出现在 LLM 的 schema 里。读模式 agent 物理上看不到 `apply_patch` / `emit_change_plan`，写模式 agent 物理上看不到读模式专属的 emit 工具。`internal/context/builder.go` 在写阶段（`PipelineStage.IsWrite() == true`）跳过所有读模式 stage artifact 的传播——planner / coder / verifier 永不会看到 explorer 留下的 EvidenceItems 或 analyzer 的 StageReport prose。

### 1.5 精确信号才能用作硬约束

> *像安检：金属探测器（typed enum、精确比较）才能用来"开门 / 不开门"决策；瞳孔识别打分（heuristic）只能用来"给前面安检员一个提醒"。把"瞳孔不像本人 = 不开门"作为硬规则，会让 100 个普通乘客有 1 个被卡。*

系统里有大量"信号"——LLM 自评的 predicate、grep 命中数、相似度打分、子话题数量等。架构里有一条明确的红线：**精确信号（typed enum、数值比较、子串完全匹配、schema 校验过的字段）才能驱动硬性 gate**；嘈声信号（ranker 打分、heuristic 分类）只能驱动软提示（skill prompt 提醒、advisory log）。把硬 gate 架在嘈声信号上，必然导致结构正常的请求偶发被拒。

**义务的对象域也必须精确（§271）**：运行时事件/样本的枚举、表格或当前源码位置属性，不自动成为function/method/type源码全集。合成入口与恢复/导航/完成消费者共用适用域：运行时请求须有独立有效的源码主项声明，缺省、失活和旧合成库存不能复活该全集。required source_location仍保精确源码定位及必读责任；有限事实集仅需定位时，不另加源码生产/传递/消费链证明。明确源码机制、调用链、注册、配置、影响、关系及独立必需维度保原责任；nil仍未知，不将false当作删除独立义务的许可。教学复用原字段和单一说明，不加用户护栏或问答关键词门。

### 1.6 模型 confidence 是 first-class 信号 — 系统侧硬 gate 必须给 typed escape

> *客户的 trace：模型 `<think>` 明确写"the log is external and cannot be grounded"——系统仍硬卡 forced-read，模型被迫读 codrax 自家文件，最终从无关 type 名 confabulate 出错误故事。**模型已经表态、系统理应尊重；硬卡只会换来 hallucination**。*

每一个**系统侧硬 gate**（forced-read / citation-floor / coverage 等）都必须有一条**模型可声明的 typed escape lane**——通过 emit-工具的 typed 字段表态，不靠 `<think>` 自由文本。系统按精确 typed 比较决定是否尊重模型的判断，并对每次 fire 做 audit telemetry 记录，便于事后审计是否被滥用。

**当前已实现的 typed escape**:

| Gate | Escape lane | 典型 reason | 实现 |
|---|---|---|---|
| `emit_investigation_complete` forced-read pending list | `evidence_floor_waiver`（model-declared）或 runtime external disposition（system-derived） | `external_only_log` / `external_only_trace` / `no_repo_intersection` / `informational_runtime_only` | `internal/types/evidence_floor_waiver.go` + `internal/tool/emit_investigation_complete.go` |
| `emit_investigation_complete` citation-floor pre-flight | `evidence_floor_waiver`（model-declared）**或** `LogBundle.IsExternalSource()` / `PerfBundle.IsExternalSource()`（system-derived） | 同上 | 同上 |
| call-chain source→sink span gap | `principal_span_waiver`（model-declared） | `endpoints_directly_adjacent` / `no_intermediate_user_code` / `platform_bridge_intermediates` / `inlined_call` / `runtime_dispatched_call` / `external_module_continuation` | `internal/types/principal_span_waiver.go` + `internal/tool/emit_investigation_complete.go` |
| finalizer runtime citation policy | `RuntimeGroundingDisposition`（stable answer-surface projection） | 同上 | `internal/types/answer_surface_plan.go` + `internal/agent/answer_document_evaluator.go` |
| `emit_investigation_complete` absence-floor | `absence_justification`（model-declared） | 答案就是 zero / not-found | 已有 |
| log / trace frame 自指陷阱 | 不是 gate，是 **typed signal**：`FrameDriftStatus` 渲染到 prompt section（"Frame ↔ current-code drift warning"） | LineDrift / TailRename / FileMoved / Unmappable | `internal/context/builder.go::renderLogTriageFrameDrift` / `renderPerfTriageFrameDrift` |

**红线对未来 gate 的约束**:
- 新增 gate 时，**必须**同步设计 typed escape lane。**不允许**架"系统永远正确"的硬 gate
- escape 通过 typed 字段表达，**不允许**靠 prompt 文本 / `<think>` 启发式触发（违反 R3）
- 每个 escape 必须 audit log，字段为 `reason` enum + `rationale` 一句话
- 系统检测到精确的 typed 反向信号（比如 `LogBundle.IsExternalSource()`）时也可自动 bypass — 但 **model-declared 优先**：模型表态后系统不应再二次审查"我同意不同意"
- model-declared escape 只有在 `emit_investigation_complete` 全部 gate 通过后才 promote 到 stable answer surface；finalizer 只读 stable projection，避免"语法接受但 completion 失败"的 waiver 泄漏到最终答案
- 模型可以通过 `clear_evidence_floor_waiver=true` 显式撤销前一次 waiver；撤销必须是 typed 字段，不能靠 rationale 自由文本推断

**未引入 escape 的 gate（已审计、justified）**:
- 工具参数 schema 校验（`confidence ∈ {high, medium}` / `result_kind ∈ {resolved, absence}`）— 这是 wire-format 边界，LLM 没有可表态空间，nothing to escape
- L0/L0-B/L0-C analyzer pre-emit shape gate（`is_category_enumeration=true` + 单 entity 互斥）— 这些是**模型自己声明的两个字段互相矛盾**的检测，模型自相矛盾不该用 escape 跳过
- write-mode L1 读行为写机械无关性（`Mode=""` 与 `Mode=ModeRead` 产出等价 `BusContext` 输出；`runReadSchedulerLoop` 可为读特性演进，但写机械在场与否不得扰动读行为）— 行为等价是结构性红线，无 escape 余地

**总结架构原则**:
1. 系统的 override 权只能基于精确 typed 信号（R3 红线，1.5 节）
2. 系统的 override 权**必须**给模型 typed escape 渠道（R6 红线，本节）
3. 二者合起来：**精确 vs 精确** — 系统说"这条规则成立" + 模型说"我的情况是例外"。两边都用 typed 信号，heuristic 永远只做软引导

---

## 2. 整体流水线

### 2.1 阶段一览

读模式 4 个核心阶段加 2 条条件前置；写模式的 plan / apply / verify 三个执行阶段不走固定线性管线,而由 controller 按当前 batch 的 typed state 动态分派（调度细则见 §8.2）：

| 阶段 | 默认 Agent | 默认 Skill | 触发条件 | Terminal |
|------|-----------|-----------|---------|:-:|
| `log_triage` | `log_triager` | `log-triage-skill` | `BusContext.AttachedLog` 非空 | |
| `perf_triage` | `perf_triager` | `perf-triage-skill` | `BusContext.AttachedHitrace` 非空 | |
| `analyze` | `analyzer` | `analysis-skill` | 无条件 | |
| `explore` | `explorer` | `explore-skill` | 读模式无条件 | |
| `extract` | `extractor` | `extract-skill` | 读模式：入口就绪且有必需提炼工作；已完成或可复用时跳过 | |
| `finalize` | `finalizer` | `answer-document-skill` | 读模式无条件 | ✅ |
| `plan` | `planner` | `change-plan-skill` | 写模式 | |
| `apply` | `coder` | `code-write-skill` | 写模式 | |
| `verify` | `verifier` | `test-execute-skill` | 写模式 | |

同一个 Run 可以同时附加 panic 日志和性能 trace；命中的前置阶段按 `log_triage → perf_triage` 顺序执行，分别写 `Mutable.LogTriage()` / `Mutable.PerfTrace()`。因此 perf 阶段可以读取此前已接受的 log 产物，随后 analyzer 消费已产生的两路信息。前置阶段失败时记录降级并继续主流水线；已接受的结构化产物保留，缺少有效产物时下游按 nil 处理。执行顺序由 `internal/orchestrator/topology.go` 的 `preStages` 和 `Run` 的同步分派循环共同确定。

上表描述阶段绑定，不保证每轮都调用各个 Agent。读模式的 extract 在已完成、可复用既有提炼结果、入口未就绪或没有必需输出义务时可以跳过；探索也可分多个窗口执行。阶段先后不代表前一 Agent 直接调用后一 Agent。

### 2.2 读模式：DAG-aware 调度

> *像一个总指挥拿着工程图纸（TaskGraph）调度工地：每天早上看哪些工序的前置条件都满足了（"水电过验收了"），就把今天能干的活合并成一份派工单交给现场（explorer）。完工后逐项检查（SuccessCriteria），不合格的让相关人员返工（requeue 上游 evidence 节点），但不重启整个工地。原地打转的工序专门有兜底机制（shape-guard）。*

analyzer 一次性产出整张 `TaskGraph`（DAG），编排器（`internal/orchestrator/scheduler.go::runTaskGraph`）按 DAG 边沿迭代调度。每一轮：

1. **就绪窗口收集**：扫描所有 pending / requeued 节点，对每个节点的 `EntryConditions`（`[]Criterion`）调用 `criterion.Eval` 判断是否满足；满足的非 finalize 节点合并成**一次** explorer dispatch。
2. **窗口分派**：explorer 在一次 ReAct 循环里同时为窗口内所有节点收集证据，结束后系统把节点状态推进。
   并行探索提前收敛会取消不再需要的分支，但不丢弃它们此前已成功发表的确定性工具数据：合并器独立保留producer-owned typed观测/测量/读取覆盖及原生来源收据，沿用现有容量与代次检查。未完成分支的模型结论、聚合、笔记、修复请求和执行信号不随数据合入；取消后也不再为挽救数据重跑推理式解析。
3. **Shape-guard 短路**：编排器记录每次 pure-read 检查的 `envShape`（八维 int 指纹：Evidence / AnswerSymbols / AnswerChains / ToolResults / ReadSet / PendingReads / DecidedHypotheses / PrescanBytes 计数）。新一轮检查时若 shape 未变，直接跳过——避免"同一组输入反复触发同一个 predicate" 的死循环。
4. **success criterion 评估**：分派完成后，每个窗口节点的 `SuccessCriteria` 用 `criterion.Eval` 判定。通过 → done；不通过 → requeued，沿 `EdgeValidationFeedback` 边只 requeue 必要的上游 evidence 节点（精细回溯，不重启整个窗口）。
5. **Stuck 逃生**：validate 节点的 SC 失败时，系统记录 envShape；如果下次失败时 shape 与上次相同（重新调查没带来新证据），系统判定"此路不通"，给所有还是 HypUnknown 的假设注入诚实的 `HypInconclusive` verdict + stuck rationale，标 done 不再 requeue。
6. **finalize 派发**：所有非 finalize 节点都 done 时分派 finalizer。
7. **contract check**：finalizer 写出 AnswerDocument 后，系统跑一遍合同检查（typed validators），通过则结束；不通过且预算未耗尽则把违规诊断写进 retry hint，requeue finalize + 所有 done 的 explorer 节点跑一轮 cross-window retry；预算耗尽则在原答案前面 prepend 一条 fail-loud 警告后返回（让用户看见模型最后想说什么）。**软车道例外(§29.47.1,2026-07-12 用户裁定)**:非致命(soft-for-bus)发现零修复轮——第一稿直接出厂,系统机械发现渲染为答案尾部「系统校验附注」独立确定性块(系统自声版面,零发现不渲染;检测与执行分离);仅 strict 窄类(致命)保留单轮修复,且强制 block 级最小 diff patch+仲裁看门(补丁稿不严格更好→按 FRCAP 恢复第一稿+附注披露残留)。operator 可经 codrax.yaml `pipeline_contract_strict_kinds` 促升软 kind(typed escape)。

### 2.3 写模式：controller 动态 DAG

写模式不走读模式 DAG scheduler，也不再暴露旧线性 plan→apply→verify 主路径。`Run()` 入口先验证 `write_enabled`，跑一次 analyzer 作请求分类器（产出标准 `AnalysisIR`，但下游写控制器消费的是另一份 typed IR）。然后跑 `write_analyzer`（独立 agent + tool `emit_write_analysis`）产出 `WriteAnalysisIR`——任务的 kind / scope / risk / 期望结果，可选的多阶段拆分提议。随后 write controller 通过 typed `emit_write_workflow_decision` 驱动 durable workflow DAG，在 `explore_code / plan_batch / apply_plan / verify_batch / append_batch / split_batch / replan_batch / ask_user / finish / block` 间动态收敛。

写模式的 plan / apply / verify attempt 各自有典型 success criterion（4 种 Criterion Kind 的完整定义见 §8.19）：

| 阶段 | 通过条件（criterion.Kind） | 输入 |
|---|---|---|
| plan | `CritPlanReady` — `Mutable.ChangePlan` 非空、`WriteClosure.PendingApplies > 0` | Mutable.ChangePlan |
| apply | `CritPatchApplies` — `WriteClosure.AppliedSet ⊇ ChangePlan.TargetPaths` | Mutable.WriteClosure |
| verify | `CritTestsPass` AND `CritNoRegression` | Mutable.ChangeReport ± BaselineReport |

读模式 Run 里这 4 个 typed env slot 全是 nil，对应的 evaluator 直接返回 Satisfied=true（保持读模式字节级行为不变的红线）。

### 2.4 系统概览图

```mermaid
graph TB
    User([用户请求])

    subgraph Orchestrator["编排器 internal/orchestrator"]
        Orch["读模式：criterion-aware DAG scheduler<br/>+ contract check + retry budget<br/>+ CGEC enforcers I1-I4<br/>写模式：controller-first 动态 DAG"]
    end

    subgraph Agents["Agent internal/agent"]
        LT["log_triager · 条件前置"]
        PT["perf_triager · 条件前置"]
        WA["write_analyzer · 写模式分类"]
        A1["analyzer"]
        A2["explorer · Turn A"]
        A3["extractor · Turn B"]
        A4["finalizer"]
        P["planner · write"]
        C["coder · write"]
        V["verifier · write"]
    end

    subgraph Skills["Skill · 声明式配置"]
        S["log-triage / log-segmentation<br/>perf-triage / perf-segmentation<br/>analysis / explore / extract<br/>answer-document<br/>change-plan / code-write / test-execute"]
    end

    subgraph Tools["Tool internal/tool"]
        T["只读工具<br/>grep / read_file / list_files<br/>repo_map / exec_command<br/>git_diff / git_log<br/>recall_memory / list_memory"]
        E["结构化发射器 emit_*<br/>analysis · evidence<br/>answer_symbol · hypothesis_verdict<br/>investigation_complete<br/>answer_document · answer_document_patch<br/>log_triage · perf_trace · 两步切片"]
        W["写模式工具 · WriteCapable<br/>emit_write_analysis<br/>emit_change_plan / emit_plan_change<br/>apply_patch · run_tests · emit_test_results"]
        G["internal/tool/ground<br/>citation / evidence 落地验证<br/>T1 / T2 + R1-R5 recovery"]
    end

    subgraph Subsystems["运行时子系统"]
        WT["internal/worktree<br/>git worktree 沙箱会话<br/>活跃集 + PID 回收"]
        PS["internal/repl plan store<br/>ChangePlan 持久化"]
        MEM["internal/memory<br/>REPL 多轮记忆"]
    end

    subgraph Analysis["Analysis · 25 确定性子包"]
        AN["normalizer / amplifier / compiler<br/>budget / sourcemix / risk / hdp<br/>priority / binder / counterfactual<br/>gate / criterion / contract / dataflow<br/>aggregator / declarative / findings_validator<br/>hint / patcher / axis / subject / prescan<br/>stopcond / logtriage / perftriage"]
    end

    User --> Orch
    Orch -->|读模式| LT & PT & A1 & A2 & A3 & A4
    Orch -->|写模式| WA & P & C & V
    LT & PT & A1 & A2 & A3 & A4 & WA & P & C & V -.->|读配置| S
    LT & PT & A1 & A2 & P & C & V -->|调用| T
    LT & PT & A1 & A2 & A3 & A4 -->|调用| E
    P -->|调用| W
    WA -->|调用| W
    C -->|调用| W
    V -->|调用| W
    E -->|同步调用| G
    A1 -->|buildAnalysisIR| AN
    Orch -->|stopcond / criterion / cgec| AN
    Orch -->|provision / discard| WT
    Orch -->|持久化 / 加载| PS & MEM
```

---

## 3. 核心组件分层

| 组件 | 包路径 | 职责 |
|------|--------|------|
| **Orchestrator** | `internal/orchestrator` | DAG 调度、阶段分派、retry / contract check、CGEC enforcer、写模式 controller-first 动态 DAG |
| **Agent** | `internal/agent` | 9 个专业 Agent；每个嵌入 `BaseAgent` 跑 ReAct 循环 |
| **Skill** | `internal/skill` | 声明式配置：每个 skill 写明 workflow / 工具 allowlist / 输出格式 / 禁令 |
| **Tool** | `internal/tool` | 只读工具 + 结构化发射器 + 写模式工具 + grounding 验证 |
| **Analysis** | `internal/analysis/*` | 25 个确定性子包，组装 IR + 运行时求值 criterion |
| **Context builder** | `internal/context` | typed struct → markdown prompt 唯一装配点；canonical section 顺序锁死 |
| **LLM** | `internal/llm` | 可插拔 adapter 接口；per-agent 模型路由；流式回调；fallback 链 |
| **Render** | `internal/render` | 事件流 + CLI 渲染器 + AnswerDocument → markdown |

四条铁律：

1. **所有 tool 调用和 LLM 调用必须经 Agent**——orchestrator 不直接调工具或 LLM。
2. **Analysis 层是纯函数**——不调 LLM、不调工具、不读文件系统。
3. **Skill 是声明式数据**——加载后被 Agent 渲染进 prompt，自己不主动调任何东西。
4. **Tool 收到的 BusContext 是窄视图**——只有 `Mutable` 字段允许写入，其他字段都是 read-only handle。

### 3.1 Agent 与 ReAct 循环

`BaseAgent` 提供统一的 ReAct 循环。每个 agent 通过实现 4 个钩子接入循环：

- `BuildInitialInstruction` — 给本次 dispatch 注入 stage-specific 的动态补充（不重述 skill 已写的内容）
- `ShouldStop` — 决定何时退出循环
- `ParseOutput` — LLM 停下后跑确定性后处理
- `DetermineMissingPiece` — 失败时分类失败原因，驱动 retry hint

可选实现 `LoopController` 接入循环控制：每轮 tool call 后（`PhaseMidLoop`）和 LLM 返回纯文本无 tool call 时（`PhaseSoftStop`）调用 `Observe(ctx, obs)`，返回 `Progress` / `StopRequested` / `HintRequested+Hint+HintKey`。节流（`MinInjectInterval`）、去重（按 `HintKey`）、预算（`MaxContinuations` / `MaxMidLoopInjects`）、idle-streak 强停统一交给 `loopPolicyState.Apply` 执行。

**Terminal-tool-call stop**：每个 agent 的 `Observe` 检测到自己的"终态工具"成功返回后立即 `StopRequested: true`：

| Agent | 终态工具 |
|-------|---------|
| log_triager | `emit_log_triage`（两步升级时为第二轮 emit） |
| perf_triager | `emit_perf_trace`（两步升级时为第二轮 emit） |
| analyzer | `emit_analysis` |
| explorer | `emit_investigation_complete` |
| extractor | 任何成功的 `emit_*` |
| finalizer | `emit_answer_document` 或 `emit_answer_document_patch` |
| write_analyzer | `emit_write_analysis` |
| planner | `emit_change_plan` 或 `emit_plan_change`（多轮流式） |
| coder | `WriteClosure.AppliedSet ⊇ ChangePlan.TargetPaths` |
| verifier | `run_tests` 成功安装 ChangeReport（`emit_test_results` 可选） |

**Context-pressure 监控**：每轮裁剪 tool history、刷新工具与临时尾部之后，`BaseAgent.Execute` 按实际发送的消息和工具目录估算字节数，并加入适配器已知的输出预留，与 `context_window × BytesPerToken` 比较；输出上限为0表示服务端策略未知，不声称预留了0。该值仍是近似token估算，不是服务端精确计费。`agent_context_pressure_soft_ratio`（默认0.7）超过记WARN；hard ratio（默认0.9）通常保留合法工具、追加agent专属终止提示并在当前轮后退出。唯一可提前结束的是当前Finalizer已经受理完整答案且已发出本dispatch的可选post-emit advisory：不再发送超预算可选修补，沿正常ParseOutput保留已受理稿；pending/rejected草稿、其它dispatch或未发advisory不能借此退出。该补充请求先经§377规划（见§376修复请求段），压力与分配都按规划后的请求计算；仍不发送时写typed补充交付回执（已发送/未发送及原因：请求分配或上下文压力），不改已受理稿。硬校验与失败稿状态不改，也不吞掉通用API错误。

工具目录传输可无损共享精确重复的大JSON Schema子树到本地`$defs`，预算、telemetry与Chat使用同一投影；本地参数修复/指纹/执行仍使用完整canonical schema，不能让不支持`$ref`的本地walker消费传输定义。字段/查询enum/说明/约束完整保留，已有作用域或引用（包括`contentSchema`内部）则整份不动；const/default/examples等实例数据不解释为schema。该优化不改变工具可用性、调用身份或事实权限。

### 3.2 Skill 的角色

> *像给每个工种发一本"岗位作业手册"：木工的手册写"先量后切，禁用电锯近水"，水电工的手册写"先标线后开槽，必须装漏电保护"。手册里写好目标、流程、能用什么工具、不能做什么。Agent 上岗就读自己那本手册——同一个工人换岗到木工就读木工手册，行为完全跟着手册走。*

```go
type Config struct {
    Name            string
    Goal            string
    Workflow        []string
    ToolSuggestions []string
    OutputFormat    string
    Prohibitions    []string
}
```

Skill 是**纯配置**。Agent 加载它后，按 `Workflow` 决定 prompt、按 `ToolSuggestions` 决定允许的工具（`buildToolSchemas` 物理裁剪 LLM 看到的工具 schema）、按 `Prohibitions` 决定禁令。analyzer 的 `analysis-skill` 是个例外：它由 `BuildAnalysisSkill()` 程序化构建，字段枚举来自 `analysis_contract.go` 的单一真源表（`emit_analysis` schema 也从这里读枚举）。

源码库存的结果形状不等于源码义务。`SourceInventoryProfile.DeclarationOrigin`由系统在模型参数通过验证后标为`model_provided`，自动补形状标为`synthesized`；不是模型可写的schema字段，旧持久化缺失保持未知，复制/恢复不猜来源。外部观察问题共用当前源码精度与附件上下文判断：仅有表格、枚举、原句引用或合成profile不能强制查源码；声明来源本身也不授精度，仍需独立typed源码范围/常量或底层类型/完整机械清单等结构证明。低精度模型声明可作软导航，源码-only、用户明确文件、精确源码及混合请求保原必查义务。调度、必读清单和完成门共享此适用域，历史恢复/大附件无triage亦然；不扫描问题或答案关键词，也不减少Trace窗口或自动补齐能力。

### 3.3 Tool 的两类签名

| 类别 | 接口标记 | 读取 BusContext 字段 | 在哪些 Mode 下注册到 LLM |
|---|---|---|---|
| `tool.ReadOnly` | `IsWrite()=false` | RepoRoot / Branch / Commit / WorkDir / Mutable | 全部 Mode |
| `tool.WriteCapable` | `IsWrite()=true` | 上述 + MainRepoRoot / WorktreePath / Mode / PlanPath | 仅 ModePlan / ModeApply / ModeVerify |

工具结果超过 `blob_max_inline_bytes`（默认 32 KB）时会落到 WorkDir，只把 head/tail preview 塞进 LLM 上下文；想看全文 LLM 自己 `read_file RawRef`。

### 3.4 Analysis 层 — 25 个确定性子包

> *像公司里 25 个专业小职能科室：词典科、风险评估科、预算科、合同科、假设规划科……每个科室都是纯函数（接到表格、填好表格、不打电话给外面）。analyzer 把请求拆成多份表格，串行交给各科室填，最后汇总成完整的工作单。*
>
> *TermGraph 的"canonical + alias"像汉译书的术语对照表：把"探员 / 探查器 / explorer"统一对到一个 canonical 名 explorer，下游再讲到这三个词都知道指的是同一个东西。*

| 子包 | 职责 |
|---|---|
| `normalizer` | 把请求文本和 LLM 给的实体收编为 TermGraph（canonical 名 + alias 边），用 repomap-backed `SymbolResolver` 验证哪些 surface 真的是 repo 里的 symbol |
| `amplifier` | 用 typed 信号（TermGraph kind / confidence / Intent / AnswerSubject / Entities / question_kind / obligation）填补 LLM 漏掉的 optional predicate，并复用 `IsSingleTopicMechanismExplanation` / `IsArchitectureNarrativeExplanation` / 链路 guard 防止把上下文实体误升成 principal members；纯结构化规则不读 prose |
| `axis` | PredicateAxis × AnchorKind affinity 矩阵（call × call=1.6, call × definition=0.9 等），驱动 evidence ranker 重排 |
| `binder` | 把 hypothesis 按相关性绑定到 TaskNode（Jaccard(hyp terms, node hints) + surface 提及 + kind-family 亲和） |
| `budget` | 计算 EvidencePlan budget：`base × termFactor × hypFactor × probeFactor`，复杂度 / 假设数 / prescan 命中率倍乘 |
| `compiler` | RequestModel → TaskGraph + EvidencePlan + 默认 AnswerContract；按 Scenario 模板分支 |
| `contract` | AnswerContract 的 finalize 后置检查（citation 数、MustInclude、AcceptanceTests） |
| `counterfactual` | 复杂 + 模糊的 explain / root_cause 触发推测分支扩展 |
| `criterion` | 19+ 种 typed Criterion Kind 的运行时 evaluator（CritCitationCountGE、CritEvidenceKindCovered、CritChainTermResolved、写模式 4 种等） |
| `dataflow` | 结构化数据流引擎：source → sink 路径分析 |
| `declarative` | 声明式文件 keyword stem 表（topology/defaults/registry/routes/wire/init/manifest/schema/enum） |
| `findings_validator` | 验证 analyzer 自报的 entity / file 是否在仓库内真存在；不存在的写进 `EvidenceClosure.UnverifiedFindings` 在下游 prompt 里渲染为"未验证"警告 |
| `gate` | 9 项 hard / 1 项 soft 质量门 + 5 条跨信号 coherence 闸（R1.1 / R1.2 / R1.3 / R2.1 / R2.2） |
| `hdp` | 假设规划：从 RequestModel + Risk 派生 falsifiable hypothesis 集 |
| `hint` | 6 段 retry hint composer（What failed / Why / What I did / How to fix / Allowed / Do NOT） |
| `logtriage` | LogBundle 的派生层（路径校验、Java basename 仓内 glob、运行时内部文件过滤、Layer 4 派生）；MergeBundles 合并两步抽取结果 |
| `normalizer` | 上文已述 |
| `patcher` | 写模式补丁的预 / 后处理辅助 |
| `perftriage` | PerfBundle 的派生 + MergePerfBundles |
| `prescan` | exact_target token 在 graph + seen blob 中的分类（primary hit / aux hit / no hit），驱动 UnverifiedFinding 录入 |
| `priority` | hypothesis 4 维优先级打分（IntentMatch 0.35 / RiskElevation 0.30 / TermCardinality 0.20 / AmbiguityResolution 0.15） |
| `risk` | RiskMatrix 六维 0-5 打分（security / data_integrity / compatibility / performance / ops / compliance），从 term graph 推导 |
| `sourcemix` | 把 ratio map 转成 `NodeBudgetHints`（per-tool caps） |
| `stopcond` | OR 语义的停止条件评估（StopConditions、Tier1Floor、ChainResolved 等） |
| `subject` | AnswerSubjectKind taxonomy + per-kind judge（chain terminal token 是否匹配预期 subject） |

整层是**纯函数**：不调 LLM，不调工具，不读文件系统（除了 logtriage / perftriage 的 `os.Stat` 路径校验）。

### 3.5 Context Builder — 唯一的 prompt 装配点

`internal/context/builder.go` 把 typed `BusContext` 裁剪为 agent 视图（`AgentContext`），再装配为 LLM prompt（`PromptContext`）。两个 canonical 顺序常量锁死段落布局：

```
canonicalSystemSectionOrder:
  Agent Identity, Reasoning Hygiene, Think Aloud, Constraints,
  User Preferences, Pipeline State, Skill Goal, Workflow,
  Output Format, Prohibitions

canonicalUserSectionOrder:
  Retry Directive (READ FIRST), User Request,
  Presentation Directive,
  Prior Conversation (reference only),
  Log Triage — Validated Extraction, Attached Runtime Log,
  Perf Triage — Validated Extraction, Attached Runtime Trace,
  Prior Stage Findings, Known Facts,
  Extracted Answer Symbols (deterministic, authoritative),
  Answer Symbols (deterministic floor, may extend with cited evidence),
  Structured Evidence, Unverified Leads (not for citation),
  Dataflow Findings, Hypothesis Verdicts, Relevant Files,
  Required Answer Blocks, Diagram Contract, ...
```

**Presentation Directive 段（typed 当前轮展示权威，V7-4 / §40.54）**：`BusContext.PresentationDirective`（逐字锚定的当前请求片段，只决定展示形式/图种）与 `BusContext.PresentationDiagramRequired`（分类器 typed 硬图布尔，永不从指令词面推断）只通过单一访问器 `PresentationAuthority()`（`internal/types/presentation_authority.go`）被读取：builder 用它渲染该段——指令文本 + 一行类型化 `Hard visual requirement: required|not required` / `硬性图示要求：需要|不需要`（标签单源于 `types` 标签表，按 prompt 语言取值；两载体皆空则整段不渲染），`emit_analysis` 硬图门读同一访问器的 `DiagramRequired`。`diagram_hint.required` 的教学句 `types.PresentationHardVisualTeaching()` 同一字符串进 skill prompt、schema 描述、缺字段 reject 与 true→false 归一化披露（R2'）；模型自铸硬权威的唯一逃逸车道仍是 `requested_answer_dimensions` 中 quote 逐字的 required diagram 行。census `TestPresentationAuthorityCensus_*` 钉死布尔的读者名册与 LLM 面无 `requires_diagram`/"out-of-band" 字面。

**读 → 写隔离**：`PipelineStage.IsWrite()` 为真时，`BuildAgentContext` 跳过所有读模式 stage artifact 的传播（RelevantFacts / EvidenceItems / AnswerChains / AnswerSymbols / PriorReports / UnverifiedAnalyzerFindings 等）；`BuildPromptContext` 在 StageApply / StageVerify 抑制 "User Request" 段（用户原始 plan-shaped 描述会干扰 apply / verify 的机械执行角色，plan 意图已在 `Mutable.ChangePlan` 上）。`StageAnalyze` 即使在写管线下也按读模式处理（分类器需要其读模式输入）。

**Trace可见行解码视图（HMC §188）**：附件、准备材料和受控片段可补充同一query parser/semantic projector产生的JSONL，保可见行坐标、精确ns/秒、查询事件族和业务字段已知状态。原文与完整query材料不替换，未完整行不解码；128KiB/256行扫描、32行/16KiB输出及整项省略独立受限。此视图不是新增事件、人口统计、配对或因果证据；完整范围统计仍来自查询结果，预览/片段坐标不冒充物理来源行。

**只读测试登记的历史身份（HMC §188）**：清空旧plan/report后，当前私有登记授权可携带最多8行/8KiB的来源计划原生assertion身份，供当前planner完整读文件后参考；run/batch/合同上下文、源计划/报告通道、唯一调用及仓库须匹配。展示不可持久化，不恢复旧PASS到当前report，也不给读取、执行或行为证明；授权撤销/替换即失效。已存在plan时仍要求current-plan报告匹配，不从历史context-pack猜身份。

**当前授权的断言选择（HMC §210）**：只读登记的这份有界历史视图可提供 `assertion_ref`；两个计划工具的真实模型 schema 仅在当前授权中列出可选引用。引用只展开为该 producer 的完整 suite/id 对，不能推断测试文件或行为合同；模型仍须完整读取当前测试并选择 test_path/contract_refs。未知、跨代、撤销、跨仓库及冲突的显式身份拒绝，普通计划仍走原精确字符串合同。引用是 wire-only，持久计划只有原 identity pair，读取凭证、版本/源交付核对及新执行要求不变；空 changes 的三条受控入口共用教学，不能凭历史文字开权限。

**普通相关测试的文件执行证明（HMC §211）**：结构化 `test_surface` 的既存 unittest 文件可复用精确文件选择及原生观察器，无需用户另行要求执行、声明行为合同或登记 PTO。当前源码交付、测试字节、唯一 invocation 和物理文件断言执行收据全部匹配才满足该文件的执行义务；目录 discover、间接导入、skip、同名旧报告及重复调用身份不能替代。该证明不覆盖源码、符号或行为合同。累计审计先在实际来源计划验证再投影精确文件，不给合成计划补造收据；仍未满足且可执行的文件义务保留有界 verify-only 续行。普通文件义务进入共享证明账本不自动升级为探针要求，原行为与符号义务不变。

**代码图根坐标（HMC §211）**：`repo_map source_inventory` 的目录视图使用自身Graph.Root相对坐标，调用结束恢复已驻留的仓库根图，子图只保局部缓存；无主根图时共享槽为真正nil，不回扫父目录或将局部索引冒充完整仓库。Apply切换后仅通过controller已安装的MainRepoRoot/WorktreePath映射保留原导航基线，当前完整图优先，不给旧图重标根或授新内容证明。write影响分析三处统一使用有根坐标的adapter；imports、reverse imports、related tests、symbols及line features中涉及文件路径的输入/输出统一为仓库相对坐标，符号ID、行范围与特征值不变。未知/外部/非目录根、图根经软链接逃出授权根和索引外路径不借同名或后缀配对；此处不代替逐文件物理检查，完整测试文件的执行证明仍独立校验当前字节和收据。

`formatStageReports` 额外剥 `<think>…</think>` 段作为防御纵深——读模式下游 agent 不会看到 analyzer 的内部推理。

**Prompt 词面卫生（glossary lint，§40.52）**：`internal/skill/glossary.go` 是模型面禁用词表的唯一来源（`InternalTermsBlocklist` + `ProjectSpecificIdentifierBlocklist`），`internal/skill/glossary_scan.go` 是唯一匹配器（2–4 字母大写缩写整词匹配，其余大小写敏感子串）。`internal/skill/glossarylint`（仅测试引用）在其上提供两条扫描车道与一份名册：`RunPackageScan`（包内非测试字面量静态扫描；结构性排除 = logger 直参 / 写往宿主流（`os.Stdout`/`os.Stderr`/`io.Discard`/logger `Writer()`，含单赋值别名）的 `fmt.Fprint*` 直参 / import 路径 / struct tag——写往 `strings.Builder`、`io.Writer` 参数或字段的 `fmt.Fprint*` 是 prompt 构造位置，照常扫描；`Policy` 可显式跳过 const 右值与 `*Error` 赋值；文件级豁免只允许闭集理由 `data_table` / `operator_facing`，过期行 fail-loud）与 `RunPromptSurfaceScan`（按数据流绑定的形：`…SystemPrompt` 常量、`llm.ToolSchema` 字面量、`llm.Message` 字面量——`Role:"system"` 精确解析文本，同包函数调用作为构造器按文本流绑定（精确文本与构造器 parts 两个不相交集合恒并扫，任一为空不影响另一集合；`ContentParts` 中 `Type:"text"`/`""` 元素的 Text 按同角色车道各成一面 `<Role>Message.ContentParts.Text`，部件列表非 `[]llm.ContentPart{}` 字面量、位置元素、Type 非字面量或越出 text/image_url、文本部件缺 Text、图像部件带 Text 一律 fail-loud）；`Role:"user"/"assistant"/"tool"` 由指令 walker 按文本流绑定：拼接、局部变量的每次赋值（按词法作用域解析）、`strings.Builder` 写入（含传给同包被调函数的写入）、同包函数返回值（参数绑定到该次调用的实参）、标准库文本组合函数的实参、以及本函数参数在同包调用点的实参（每条流仅一次反向跳，纯转发继续）；Role 非字面量 / 越出四种角色 / 缺 Content / 非 `llm.Message` 类型的 Role 字面量 / 整体为他包调用的 system Content / 不可解析标识符一律 fail-loud）。`RendererRoster` 列出所有模型面渲染包，`TestRendererRosterTotality` 在 root/internal/cmd 上做 go/ast 生产者普查（BuildInitialInstruction / Parameters() / 载体类型字面量 / SystemPrompt / system 消息 / user 消息），名册、标记测试、生产者三者任一漂移即失败；`TestNoGlossaryForksInTests` 禁止测试文件再手抄词表（每面额外词只经 `ScanTextWith` 追加）。agent 侧动态孪生 `prompt_snapshot_test.go` 由 `TestPromptRendererCensus` 保证 13 个 evaluator 与 5 个 `ParametersFor` 工具（含两种计划的当前授权选择 schema）全部被捕获且渲染非空。

### 3.6 LLM Adapter

```go
type Adapter interface {
    Chat(ctx context.Context, messages []Message, tools []ToolSchema, opts ChatOptions) (Response, error)
    ModelID() string
    MaxContextTokens() int
    MaxOutputTokens() int
    RequestTimeout() time.Duration
    RetryMaxAttempts() int
}
```

Per-agent 模型路由在 `providers.yaml` 配，不同 agent 可指向不同模型 / 不同 provider。Provider 级降级链（主模型 → fast 模型）也在 provider config 声明，由 `FallbackAdapter` 串起。

**参数归属完整性（B1677/B1681）**：格式修复前分别检查工具根包装及 schema 实际消费的嵌套 object/items 包装，保留重复候选原始 JSON，只有精确等价者才可共用一个对象；未知属性、opaque 对象及普通文本不递归猜意图。根候选与嵌套候选分型，不能把一个 block 当整篇答案。`off`/`audit` 或已匹配 schema 指纹均不豁免完整性；普通工具在调用前拒绝竞争参数。答案的正文与可选根因选择仍由各自 owner 处理：正文冲突保旧稿及重试状态，同次有效选择可沿原暂存流程保留；坏选择单独披露，不连坐有效正文。该边界不新增模型结论、选择候选、修改文本或额外重试预算。

**流式存活与请求预算分开（B1595）**：`ChatWithRequestBudget` 将默认请求时限只交给实际执行的非流式叶子；包装器必须透传 `RequestBudgetAdapter`，不能把混合 fallback 的整体当成非流式调用计时。`directLLMTraceAdapter` 与 telemetry/fallback 同样透明；REPL与单次分类的未配置非流预算统一取`llm.DefaultRequestTimeout()`（600秒），不再保留旧10/120秒短默认。SSE 的首字节/停滞保护看真实字节读取，reasoning、tool 参数和 heartbeat 都可维持存活，不以 4ms／4m 没有可见正文降级；操作者显式总预算、父级取消及真正字节停滞仍生效。首响应600秒/静默300秒不是总流龄上限，两个分类入口的显式配置仍独立。显示包装的预览生命周期只限制 UI 回调，返回后不再发迟到预览，不修改原响应、调用者回调或模型调用时限。

**工具兼容边界**：兼容层分成两段，避免把本地小模型的问题污染 prompt，同时让所有模型受益于安全的结构归一化。Adapter 层默认启用一个严格安全档：当 assistant content 本身就是完整 JSON，且 JSON 是显式工具调用 envelope（`name`/`arguments`、`function_call`、`tool_calls`）时，恢复成协议级 `tool_calls`；它不解析散文/代码块、不做裸参数推断、不修缺失大括号，也不按工具名 keyed map 猜调用。`recover_text_tool_calls` 是更宽的兼容档，默认关闭；打开后还可恢复 fenced / embedded envelope、没有工具名的裸参数 JSON 等本地模型常见形态。`auto` 工具选择下只额外恢复“整段内容完全由一个或多个 `<tool_call>...</tool_call>` 块组成、块外只有空白、且每块都能解析为本轮真实 ToolSchema 已知工具”的形态；带散文包装的 embedded 块仍只在 required/forced-tool 场景恢复。所有恢复都必须由本轮真实 `ToolSchema` 在 required / properties / nested items.required 上唯一匹配，不能唯一匹配就保留为文本。`tool_param_compat` 在 `BaseAgent` 的 agent/tool 边界运行，用本轮真实 `ToolSchema` 对协议级 tool-call 参数做确定性类型归一化（如 string integer → integer、JSON-stringified array → array、schema object array 中丢失 `{` 的 string-carrier 片段 → native object array），默认 `repair` 但关闭 delimited string array split。`tool_param_compat` 还支持 `audit` 只打日志不改 payload，或显式 `off`。代码落点见 `docs/design/local_model_tool_param_compat.md`。

**Provider-native thinking 边界**：`think_aloud` 只控制 Codrax prompt 侧的简短进度旁白，不代表 provider 原生 reasoning/thinking API。`thinking_mode` 控制 provider wire JSON，取值 `auto` / `disabled` / `enabled` / `provider_default`。默认 `auto` 只对官方 DeepSeek endpoint 发送 `thinking: {type: disabled}`；其它 OpenAI-compatible provider 不收到私有 thinking 字段。显式 `enabled` 时，官方 DeepSeek endpoint 会在工具调用历史中保留并回传 `reasoning_content`，并在原生 thinking 开启时省略 `tool_choice`，以满足 DeepSeek thinking+tools 的协议约束；该行为必须保持 provider-scoped，不能影响其它供应商。

**ChatOptions 的回调家族**：
- `OnContentDelta(delta)` — 流式 content chunk
- `OnToolCallDelta(index, name, argsChunk)` — 流式 tool call 参数 chunk（**被动**观察，不影响 adapter 内部累积，让 finalizer 预览这条流不破坏最终 parse）
- `OnRetry(attempt, delay, reason)` — adapter 内 transient retry 触发（429 / 5xx / 首字节超时）
- `OnFallback(from, to, reason)` — provider 级 fallback 触发

**`MaxContextTokens()` 传播链**：`providers.yaml :: context_window` → `LLMProviderConfig.ContextWindow`（非零覆盖 merge）→ `NewOpenAIAdapter` 构造存储 → `MaxContextTokens()` 返回（0 时回落 128000 作为保守默认，下游除数安全）。`config.ResolveByteBudget(fraction, absolute, codeDefault, contextWindow)` 是 fraction-form 旋钮的单一真源：`fraction > 0 && contextWindow > 0` 时返回 `int(contextWindow * fraction * BytesPerToken)`，否则 absolute → codeDefault。

**`BytesPerToken = 4`**：项目级字节-token 换算常数，用于 fraction-form 预算解析和 watchdog 估算。英文文本约 4 B/tok，CJK 约 2 B/tok（估算偏大更安全）。

---

## 4. 用户意图识别

**独立交付义务（HMC §198）**：TurnPolicy与TurnRouteHint携带`required_outcomes`枚举集合（answer/measurement/source_explanation/external_artifact/computer_action/source_change），记录用户要的结果，不记录内部取证步骤、事实或权限。共享短教学明确“统计＋当前源码说明”中的说明不能因被判次要而丢失；没有外部产物/机器动作/明确写入要求时，typed源码义务将请求送入只读分析，普通工作目录访问不因此变源码任务。命令操作的request/plan/重规划/续跑保留原集合，短stdout也不能绕过复合目标的完成评估；确实未能评估时以partial保留未完义务，简单单一操作继续走原低成本路径。不扫描问答原文，不凭source_change位绕过写授权。provider专用计划全链传递及分类假阳性仍为开放验收范围，不宣称所有operation handler均已覆盖。

**分类声明一致性（HMC §274）**：模型显式声明`source_explanation`结果却同时声明`current_source_evidence_mode=optional`时，两者尚未受理，复用分类器既有的一次same-schema结构修复额度。模型可重申required以保留独立源码任务，或撤去并非用户独立要求的source_explanation；系统不替模型选边、不扫描reason/问答原文。每次完整响应都解码到全新对象，校验通过后整体交接，避免修复轮省略字段继承被拒首轮值。重试仍矛盾则返回错误，走既有失败处理；不新增第三调用。legacy缺省及直接guard的兼容行为不变，合法mixed/required不降级。这不保证模型对自然任务的语义分类永远正确，也不放松后续来源、完整性和因果资格。

> **这一章解决一个 LLM 系统里最容易出问题的环节：把自然语言问题翻译成下游可消费的 typed 结构。**

### 4.1 为什么要把"意图识别"做成一整层

> *像医院挂号 + 分诊：病人随口说"我不舒服"，前台不直接把人送进手术室。先填一份完整的"病历 + 主诉"——主诉是什么、有没有过敏史、要做哪些检查、什么指标算正常——交给后面的医生。后面的医生看着这份病历干活，不用反复回头问病人。*

代码仓库的问题千变万化——"这个 bug 怎么发生的"、"这个 config key 在哪生效"、"列出所有 X 的实现"、"对比 A 与 B 的差异"。如果把这些问题直接交给探索阶段，LLM 的探索方式会被问题的字面措辞牵着走："那么共有几个" 可能让模型只 grep 一遍数完了事，"为什么会 panic" 可能让模型一头扎进 stack trace 不看周边。

codrax 的解决思路是：**把问题先翻译成一份完整的 typed 结构（`AnalysisIR`）**，把它当作下游所有阶段的"接到的工作单"。问题归类、需要查什么文件、要列哪些 facet、答案的形状、如何判定完成、citation 要满足什么——全部由这一份 IR 决定。下游就不用再"看着字面意思猜该怎么做"。

> *IR（Intermediate Representation）这个词本身就是"中间表示"——不是用户能读的自然语言、也不是机器能直接执行的代码，而是夹在两者中间的一份 typed 结构，方便程序对它做检查、转换、验证。*

### 4.2 两步法：少量 LLM 决策 + 大量确定性后处理

analyzer 阶段分两个 phase：

- **Phase A — Evidence-lite 预扫**：1-3 轮（`analysis_max_prescan_rounds` 默认 3）。允许的工具只有三个：`repo_map`、`grep`（强制 `files_only=true`）、`list_files`。这一步是为了让 LLM 在做最终分类**之前**先验证用户提到的实体和术语是否在仓库里出现——`SubExplorer` 是个真符号还是用户记错的名字？`internal/agent` 这个目录真的存在吗？`grep` 必须 `files_only=true` 是因为分类阶段不能让 line-level 输出溢出 context 预算（运行时由 `BaseAgent.executeTool::validateAnalyzerPrescanToolCall` 强制；不带这个参数会合成失败 ToolResult，让 LLM 下一轮看到错误自修正）。
- **Phase B — 一次 emit_analysis 调用**：LLM 把整份 typed `RequestModel` 一次性写出。

预扫的 tool result 文本通过 `Mutable.AppendPrescanSummary` 喂给 emit_analysis 工具的运行时校验。校验会做两件事：(1) verified-entity 白名单——实体命中通用词黑名单（"count" / "function" 等）但小写形式出现在预扫文本里时保留并打 `kept_generic_verified_entities` 告警；(2) runtime quality probe——计算 `keyword_hit_ratio` 和 `entity_hit_ratio`，软阈值不命中时写 `[warn:...]` 提示。

### 4.3 RequestModel — 一份完整的"工作单"

**整题形状优先于答案项类别（B1691）**：单个 `required_candidate_role` 只说明答案项类别，不能把已声明的非单值调用链、必答关系/解释/工作流、多项主值，或非单值的显式时间窗/运行时关系与因果等问题改成单个源码字面值。角色定位正规化只在既有已校验请求载荷不要求这些范围时补齐；同一值的来源位置、引用、边界等属性不按维度总数误当多结论。真正单值角色定位继续补齐，原明确 scalar 的时间窗事实查询也不得扩大成因果报告。保护仅保留原 predicates/subject/subtopics，不新增拒绝、不扫描原问或模型散文、不修改模型答案；探索和成文共同消费恢复后的同一 RequestModel。

LLM 通过 `emit_analysis` 一次性写出的 `RequestModel`（`internal/types/analysis_ir.go`）包含以下核心 typed lanes：

| 类别 | 字段 | 含义 |
|---|---|---|
| 分类 enum | `Intent` | explain / root_cause / trace / enumerate / config_query / return_value / unknown |
| | `Scenario` | architecture_explain / root_cause / config_trace / performance_bottleneck / generic |
| | `Complexity` | simple / moderate / complex |
| | `QuestionFamily` | 8 种问答家族（根因追踪、配置优先级、角色查找、调用链、枚举、架构、对比、通用） |
| Predicate | `SemanticPredicates` | 7 个跨语言布尔 predicate：`is_scalar_answer`、`is_role_locate_lookup`、`is_count_question`、`is_cross_component`、`is_relational_lookup`、`is_category_enumeration`、`is_history_lookup` |
| | `PredicateAxis` | 行动动词轴：call / register / define / return / configure / condition / implement / unknown |
| 实体 | `Keywords[]` | 关键词集 |
| | `Entities[]` | 全部实体 |
| | `PrimaryEntities[]` | 用户问题字面提到的实体 |
| | `MentionedEntities[]` | 字面提到子集（明确出现在 RawRequest 文本里） |
| | `DerivedEntities[]` | 推导出的实体（互补于 Mentioned） |
| 答案形状 | `AnswerSubject{Kind, Confidence}` | 答案字面值类型：function_name / type_name / config_key / handler_route / return_value / file_path / struct_field / interface_name / enum_value / numeric / string_literal / generic / unknown |
| | `DiagramHint` | LLM 建议的图形家族：flow / sequence / call_dag / architecture |
| 多话题 | `SubTopics[]` | 每个含 `summary` + `entities[]`，由编译器展开成独立 evidence DAG 节点 |
| 精确目标 | `ExactTargets[]` | 用户字面问的 config key / file path / symbol（验证过出现在 RawRequest） |
| | `ExactContextTerms[]` | 同 scope 上下文窄词（用于优先级类问答） |
| | `ExactContextRoles[]` | 抽象层：default / config / runtime / override（用于 config-trace） |
| 边界声明 | `EnumerationBoundary` | 用户声明的有界集合大小（"the 7 checks"）+ verbatim quote |
| | `CompletenessObligation` | 用户要求穷举（"all the X"） |
| | `Buckets[]` | 用户分组（"X for A, Y for B"） |
| 诊断 / 上下文 | `DiagnosticProfile` | analyzer 的诊断意图安全 lane：current-risk / historical-regression / current-version-check |
| | `ArtifactObservationProfile` | log / trace / 无附件观察问题的 typed 症状 lane，承载 retry loop、line mismatch、completion rewrite 等非异常信号 |
| | `ConversationReferenceProfile` | REPL / follow-up 中由 Prior Conversation 解析出的 subject，不伪装成当前请求字面 mention |
| | `SourceScopeProfile` | 路径 scope 意图：production 默认；test / documentation / auxiliary / all 只有用户显式要求时成为 principal |
| | `ChangeImpactProfile` | migration / affected-site 问题的 typed lane：target、requested output、scope、site roles |
| 附加层 | `LogTriage` / `PerfTrace` | 前置阶段产出的 typed bundle（如适用） |
| 提示 | `AnalyzerHints` | verbatim 给下游的 LLM 原文字段（entities / keywords / 杂项） |

**所有 SemanticPredicates 都是必填**——LLM 必须显式 emit `true` 或 `false`，不允许省略。这是用 schema 强制的"跨语言信号"——把"这个问题是不是要数个数"从中文/英文 prose 提取，变成模型自评 typed 字段。系统据此做硬决策时不再依赖 prose-cue 关键词表。

> *Predicate 像勾选项：与其用关键词表去检查问题里有没有"几个"、"多少"、"how many"、"count"等等不同语言的表达（永远列不全），不如直接让 LLM 自己判断"这个问题要不要数数"，✓ 或 ✗ 二选一。AnswerSubject 像"答案的形状"：用户问"哪个函数处理 X"答案就该是 function_name；问"X 的默认值"答案就该是 string_literal 或 numeric——下游照"形状"渲染答案就不会跑偏。*

### 4.4 buildAnalysisIR — 核心确定性后处理

`emit_analysis` 调用一返回，analyzer 就跑一条确定性管线把 RequestModel 装配成完整 `AnalysisIR`。每一步要么是 reconcile（修正 LLM 的不一致），要么是补全（infer 漏掉的字段），要么是产出（基于已有信号生成下游所需结构）。下表保留当前代码的关键 checkpoints；源码注释是行级真源，新增 typed lane 时必须在这里补 producer / consumer 路径说明。

| 阶段 | 步骤 | 包/函数 | 作用 |
|---|---|---|---|
| RawRequest / language | 1 | analyzer.go inline | 缺 RawRequest 时 strip prior conversation prefix；缺 Language 时按请求和偏好 detect |
| Entity provenance | 2 | MentionedEntitiesFromRawRequest | 在确定性增强前冻结 PrimaryEntities / MentionedEntities，区分当前请求 verbatim 与后续派生 subject |
| Enumeration boundary scope | 3 | reconcileEnumerationBoundaryScope | 用户声明有界且单 owner 时把 breadth 收窄到 owner；不再走 regex 恢复 EnumerationBoundary |
| 附挂 | 4 | analyzer.go inline | 挂上 LogTriage / PerfTrace bundle，merge entity（`logtriage.MergeEntities` 经 SymbolResolver 验证） |
| 子话题归一 | 5 | inline | `SubTopics > 5` 截到 5；`SubTopics > 1` 把 simple → moderate |
| Predicate reconcile | 6 | analyzer_predicate.reconcileSemanticPredicates | 单 exact target 没多话题没多轴信号 → `is_cross_component=true` 降 false |
| Complexity 7 规则 | 7 | analyzer_complexity.reconcileComplexity | sub-topics≥3 锁 complex / cross-component 锁 complex / 单实体单话题 → simple / 多实体多关键词 → complex / sparse-prompt 强制 simple / mechanism 多实体 → complex / enumeration+relational → moderate |
| Intent reconcile | 8 | analyzer_intent.reconcileIntent | count + enumerate 罕见组合 → return_value（防御纵深） |
| AnswerSubject 推断 | 9 | inferAnswerSubject | LLM 给 unknown 时按双语 cue + question_kind fallback；最弱 fallback 是 SubjectGeneric (confidence=0.1)，永不让下游拿到 SubjectUnknown |
| PredicateAxis pass-through | 10 | reconcilePredicateAxis | 当前 no-op，留作未来 axis suppression 钩子 |
| Diagnostic profile reconcile | 11 | reconcileDiagnosticQuestionProfile | `DiagnosticProfile` 是 broad predicate 的第二道 typed safety net；诊断 / current-risk / 历史回归会把 intent/scenario 修正到 root-cause 族。`current_version_check` 只有和诊断信号成对出现时才进入 current-status scaffold，避免普通 config/exact/value lookup 被诊断模板劫持；不扫 RawRequest 关键词 |
| Scenario reconcile | 12 | reconcileScenario | 单话题结构 trace 的 architecture 问题 → generic（避开模板开销） |
| Capability surface | 13 | inline | stage / tool / skill capability 类问题产出 `CapabilitySurfaceHint` |
| Measurement-scalar / history-lookup 检测 | 14 | analyzer_intent | 捕获 isMeasurementScalarRequest（count 动词 + simple + enumerate/return_value）和 isHistoryLookupRequest |
| Sub-topic 实体合并 | 15 | inline | 把 sub-topic 的 entities 并进主 entity 集，保留 PrimaryEntities / MentionedEntities 的来源标 |
| Derived entities | 16 | types.DerivedEntitiesFromMentioned | 从 MentionedEntities 派生稳定别名，供 no-attachment / prior-context 搜索提示使用 |
| Normalize | 17 | normalizer.Normalize | 抽 RawRequest 里的 surface，用 repomap-backed SymbolResolver canonicalize，建 alias 边；产出 TermGraph.Canonical + Aliases |
| Amplifier pre-compile | 18 | amplifier.AmplifyWithPlanningFacts | 用 TermGraph 形 + 已有 typed 字段填补 LLM 漏掉的 optional predicate（R1 多 subject、R2 typed-name parity 等）；经准备器核对的单物理工件有限测量不由名称相似另造必查主题，旧 Amplify 零值入口保守兼容 |
| Implementer 展开 | 19 | inline + Graph.ImplementersOf / FileIndex / SymbolDefs | enumeration intent 的 entity 集合里只要包含 graph 中的 interface/trait/protocol，就把完整实现者并入 Entities；LLM 预先猜出的部分候选不会阻止 typed graph 补齐。单 handle 的 file imports / package exports / child packages 仍要求唯一 entity，避免多轴问题误扩 |
| Multi-repo scope projection | 20 | projectPrimaryScopes / projectSubTopicScopes | 把已匹配子仓投到 PrimaryScopes / SubTopic.Scopes，legacy PrimaryEntities 保持 copy 语义 |
| Cardinality sanity | 21 | inline | `IsCategoryEnumeration=true` 且非 relational lookup、distinct named entities ≤ 1 → 硬失败 retry |
| Auto-keyword boost | 22 | appendDeclarativeKeywords | registration / config_mapping / call_chain / source-literal subject 问题追加 declarative filename stems |
| Derived entities refresh | 23 | types.DerivedEntitiesFromMentioned | 在 entity expansion / keyword boost 后重算，保证下游看到最终 entity 形态 |
| ArtifactObservationProfile | 24 | types.BuildArtifactObservationProfileForRequest | 在所有 reconcile / entity expansion 后构建 typed 观察 profile；log / trace / no-attachment diagnostic 共用，不读 raw prose 做硬判断 |
| Scenario infer | 25 | compiler.InferScenario | 没填 Scenario 时填默认；source-literal lookup / capability surface 有 carve-out |
| Compile pass 1 | 26 | compiler.Compile | RequestModel + BudgetSignals → TaskGraph + AnswerContract |
| Risk evaluate | 27 | risk.Evaluate | 六维 0-5 |
| HDP plan | 28 | hdp.Plan | 派生 hypothesis 集 |
| Budget recompute | 29 | compiler.RecomputeBudget | 用真实 hypothesis 数重算 EvidencePlan |
| Amplifier post-compile | 30 | amplifier.AmplifyPostCompile | enumeration over named entity 时把 typed identifier pin 进 `AnswerContract.MustInclude` |
| Hypothesis 绑定 | 31 | binder.BindByRelevance | hypothesis ↔ TaskNode 相关性绑定 |
| Counterfactual | 32 | counterfactual.Expand | complex + ambiguous explain/root_cause 触发，新分支再 BindByRelevance |
| Measurement-scalar carve-out | 33 | inline | isMeasurementScalar / isHistoryLookup / external-only runtime artifact 时剥 3 层 citation gate（CitationReq.Required / AcceptanceTests / SuccessCriteria 中的 CritCitationCountGE） |
| Diagram contract | 34 | analyzer_intent.reconcileDiagramContract | 综合 intent + predicates + axis + log evidence + scenario，产 DiagramContract.Required + PreferredKinds + ScopeHint |
| Exact resolution contract | 35 | types.BuildExactResolutionContract | 有 exact_targets 或高置信 prior-context exact subject 时建 TargetKind + TargetLabel + provenance + RequireTargetMention + AliasRequiresProof + RelatedContextPolicy |
| IR 装配 / required files | 36 | inline + analyzerRequiredFiles | 组装 final AnalysisIR，并用 repomap graph 查实体定义文件写进 EvidencePlan.RequiredFiles |
| Quality / writeback / observability | 37 | gate.RunWith + Mutable.SetRequestModel + EmitReconcileSummary | 运行质量门、把 reconciled RequestModel 写回 Mutable、输出 `[reconcile-shadow]` 聚合事件 |

**ConversationReferenceProfile** 是 `emit_analysis` 的通用 prior-context lane：普通无附件 follow-up（"刚才那个配置项默认值是什么？"）把上文解析出的 subject 写成 `{surface, kind, source, role, use_as_exact_target, confidence}`。compiler 的搜索 hint 合并它的 `SubjectCandidates()`，`BuildExactResolutionContract` 允许 `source=prior_context|mixed` 且 `use_as_exact_target=true` 的 subject 进入 exact-resolution，但 provenance 保持 prior_context，不伪装成当前请求 verbatim mention。

**SourceScopeProfile + SourcePathRole** 分离"用户意图"和"路径分类"：`types.ClassifySourcePathRole` 只根据 repo-relative path 结构把文件标为 production / test / fixture / example / documentation / prompt_support，复用 repomap 支持语言矩阵识别 Go、Python、JS/TS/ArkTS、Java/Kotlin、Rust、C/C++/CUDA/ObjC、Ruby、Swift、Lua、Proto、Cangjie 等测试文件；`source_scope_profile` 则由 analyzer 表达这些角色是否可作为 principal scope。未明确要求测试/文档/fixture 时，keyword search 和 grep 输出按 production-first 分层，辅助路径保留为 context 但不制造生产闭包义务；当用户显式问测试或 docs，typed scope 允许它们成为主候选。

**可调用声明不等于实现体（B1592）**：repomap `Symbol.BodyPresence` 与 `BodyStartLine/BodyEndLine` 由语法解析器提供，分别表达明确有本地实现、明确无本地实现和未知。完成合同先解析精确实体，再仅对合法 `present` 范围建立实现体检查义务；多行参数不算 body，接口不因无体而被迫绑定任意实现。未知/fallback 只给有界软指导，不证明行为、调用或执行。AST 精确名称与声明范围唯一匹配、Cangjie 配对 token 范围为来源；缓存 schema v7 与受影响语言 epoch 同步失效，旧缓存不可制造此新权限。15 语言含 Proto 的正负矩阵不等于每一种语法构造都能分类，未可靠识别者继续 unknown。

**返回表达式必须有精确归属（B1692）**：`FileInfo.CallableReturnExpressions` 从同一次解析产生，绑定文件版本、唯一函数声明及表达式字节/行范围；共享 `CallableReturnReader` 每文件验证原始源码，闭包或相邻声明不能借外层身份。它只证明源码中的返回表达式归属，不证明已执行、恒定值或唯一返回路径。explorer 的直接返回、桥接字面量、动态选择器返回和 dataflow 统一消费此来源；读范围必须覆盖完整表达式。文本抽取的未知形保留为源码线索，不进入已证值流胶囊，不增加模型 JSON 字段或改写答案。repomap 缓存 schema v8、dataflow v3 使旧猜测结果失效；数据流缓存另绑定实际源码/解析结果/每函数预算，探索缓存校验实际来源快照，取消后的部分结果不落缓存。显式返回基线覆盖14种可执行语言，JS/TS/ArkTS 表达式箭头及 Rust 尾表达式另有支持；缺少记录表示未提供证明，不能解释成函数没有返回，也不宣称已覆盖所有语言的全部隐式语法。

**ArtifactObservationProfile** 是 log / trace / no-attachment diagnostic 共用的观察 lane：字段包括 `observation_kind`、`symptom_summary`、`evidence_snippets`、`subject_candidates`、`has_retry_loop`、`has_line_mismatch`、`has_completion_rewrite`、`diagnostic_confidence`。构建顺序刻意放在 diagnostic reconcile 与 entity expansion 之后，避免无附件问题只记录代词化 RawRequest 而丢掉后处理补齐的诊断类型和 subject。`current_version_check` 不单独创建这个 profile；只有 `is_diagnostic` / `current_risk` / `historical_regression`（或 reconciled `is_diagnostic_question`）确认用户要的是 still-present / fixed / not-enough-evidence 当前状态诊断时，才走观察 lane 和 current-status contract。

### 4.5 跨信号 coherence 闸门

> *像填表自检：表格里既有"我懂英语？✓"又有"英语水平：完全不懂"——这两个字段的内部矛盾不是看字面意思能发现的，必须做字段级比对。coherence 闸门就是把 LLM 自己填的多份字段拿出来交叉验证，发现矛盾就让它重填。*

`internal/analysis/gate/coherence.go` 5 条规则。在 LLM 的 SubTopics / AnswerSubject 与上游 Intent 不一致时硬失败 + 触发 retry —— **全部基于 IR 内部 typed field 比对，绝不引入关键词表**：

| ID | 规则 | 信号来源 |
|----|------|---------|
| R1.1 域分歧 | TermGraph 跨 ≥2 个 repomap-verified 域（c.Kind=TermSymbol ∧ c.Confidence ≥ 0.7）但 SubTopics ≤ 1 | normalizer + repomap.Package |
| R1.2 自相矛盾 | `IsCrossComponent ∧ len(SubTopics) ≤ 1` | LLM 自评 |
| R1.3 子话题 entity orphan | 子话题 entity 与 PrimaryEntities 交集为空 | LLM 两组 entity |
| R2.1 标量 vs 多话题 | `IsScalarAnswer ∧ len(SubTopics) ≥ 2` | LLM 自评 |
| R2.2 explain vs scalar subject | `Intent ∈ {explain, root_cause, trace}` 且 `AnswerSubject.Kind ∈ {Numeric, StringLiteral, ReturnValue}` 且 confidence ≥ 0.6 | LLM 自评 + reconcile 链 |

失败的 detail 写到 `Mutable.AnalyzerRetryHint`（consume-once 通道）；下次 `prependEmitRetryDirective` 取出渲染到 `## Structural contradiction` 段落注入 LLM prompt——让模型看到具体的 IR field-level 矛盾（"R1.1 domain_divergence: TermGraph 跨 3 个 repomap-verified 域 [agent, finalizer, orchestrator] 但只有 1 个 sub-topic"）而不是泛化的"gate rejected"。

### 4.6 Confidence 阈值是 correctness boundary，不是 budget 旋钮

coherence 用到的 `coherenceTermSymbolMinConfidence = 0.7` / `coherenceSubjectConfidenceFloor = 0.6` / `coherenceMinPrimaryEntitiesForOrphan = 2` **不暴露 yaml**。降低这些值会削弱闸门而不解决 LLM 上游的误分类。

### 4.7 Quality Gate

`gate.Run(ir, thresholds, mode)`：

- **Hard**：`nil_ir` / `dag_closure` / `contract_complete` / `coverage` / `budget_sanity` / `hypothesis_coverage` / `subtopic_coherence` 的精确信号分支 / `shape_subject_coherence` / `criterion_resolvable`。`subtopic_coherence` 中依赖多仓分面形态判断的 R1.3/R1.8 只能 advisory，不得因为 sub_topic 未重复仓名而硬拒。Coverage 加权（Symbol=1.0, Config=0.7, Concept=0.4），阈值由 `gate_coverage_*` / `gate_hypothesis_min_priority` 调节。
- **Soft**：`pending_fields_wellformed` → warning，继续跑。
- **Mode-aware**：写模式跳 hypothesis_coverage / contract_complete / subtopic_coherence / shape_subject_coherence——写流水线有自己的 criterion 套件（CritPlanReady / CritPatchApplies / CritTestsPass / CritNoRegression）替代读模式的多 sub-topic / shape 假设。否则"用 python 写一个猜数字游戏"这种从零起步的 plan 请求会因为没有可调查的代码实体导致所有 hypothesis priority 不够 → check fail → retry budget 烧光在凭空捏造假设上。

### 4.8 三份产物 — TaskGraph / EvidencePlan / AnswerContract

> *打个比方：用户问"装修这间房"。analyzer 不直接动手，它产出三份纸——一份**施工流程图**（先拆墙、再走水电、再贴砖、最后验收），一份**预算清单**（材料钱多少、工期多长、什么情况算"够了"），一份**验收单**（哪些项必须做完、要多少张照片为证）。下游 explorer / extractor / finalizer 拿着这三份纸干活，不用再问用户一句话。*

`internal/analysis/compiler` 包负责把 reconcile 后的 `RequestModel` 翻译成三份 typed artifact，再加上 `internal/analysis/hdp` 产的假设集，构成完整 `AnalysisIR`：

| 产物 | 是什么 | 用来做什么 | 通俗类比 |
|---|---|---|---|
| **TaskGraph** | DAG，节点是任务，边是依赖 | scheduler 决定每轮派发哪些 evidence 节点；节点的 EntryConditions / SuccessCriteria 是 typed `[]Criterion` | 施工流程图：先 A 再 B 再 C，每步有"完成标志" |
| **EvidencePlan** | 一份"如何调查"的预算 + 计划 | explorer 据此决定每个工具能用多少次、什么时候停、什么文件必须读 | 预算清单：grep 用 N 次、read_file 用 M 次、必须先打开这几间房 |
| **AnswerContract** | 一份"答案要满足什么"的验收单 | finalizer 据此构造答案，validator 据此判 pass/fail；写模式的 acceptance test 也走这里 | 验收单：每个房间要 3 张照片、必填项 X / Y / Z |
| **HypothesisSet** | falsifiable 假设集 | extractor 给每条假设写 verdict（confirmed / rejected / inconclusive） | 故障假设清单：水管漏 / 防水失败 / 楼上滴水，逐条排查 |

**为什么是三份不是一份**：调度（图遍历）、预算（资源）、验收（合同）是三个正交的 concern，分开后新加 scenario 只需要写一份模板（templates.go 的 `templateXxx` 函数），三份产物自动同时刷新。

#### Compiler 的两阶段流程

`compiler.Compile(rm, sig)` 入口分两阶段：

```
RequestModel + budget.BudgetSignals
        │
        ▼
   pickTemplate(rm)              // 按 Scenario 选模板
        │
        ▼
   templateXxx(rm)               // 模板函数构造 TaskGraph + EvidencePlan + AnswerContract 骨架
        │
        ▼
   applyAdaptiveCitationThresholds  // 按 complexity + 子话题数自适应 citation 上下限
        │
        ▼
   budget.Compute(rm, sig)       // 算 EvidenceBudget（公式见下文）
        │
        ▼
   sourcemix.FromTemplateMix     // 把 ratio map 转 NodeBudgetHints（per-tool caps）
        │
        ▼
        Output{TaskGraph, EvidencePlan, AnswerContract}
```

`Compile` 跑完后 analyzer 调 `hdp.Plan` 算最终 hypothesis 集，然后 `compiler.RecomputeBudget` 用真实 hypothesis count 再算一次预算。两阶段是为了打破"budget 依赖 hypothesis count，hypothesis count 依赖 budget"的循环。

#### 6 个 Scenario 模板

每个模板是 `templateXxx(rm) Output` 函数，按场景手工调过：

| Scenario | 节点骨架（3-5 节点） | 典型 evidence_count / citation_count | RetryBudget |
|---|---|---|---|
| `architecture_explain` | probe → evidence(架构) → reconcile → finalize | 3 / 3（高） | 3 |
| `root_cause` | probe → evidence(原因) → validate(假设) → reconcile → finalize | 3 / 3（高） | 4（最高） |
| `config_trace` | probe → evidence(默认 + config + runtime) → reconcile → finalize | 3 / 2（中） | 3 |
| `performance_bottleneck` | probe → evidence(perf) → validate → finalize | 3 / 2（中） | 3 |
| `trace_walkthrough` | probe → evidence(call chain) → finalize | 2 / 2（中） | 2 |
| `generic` | probe → evidence → finalize | 1 / 1（低） | 2 |

模板内联常量集中在 `templates.go` 顶部（`TmplEvidenceCountHigh = 3` 等）——一次 grep 看全所有节点预算阈值。**没有外部 yaml 模板**——加 scenario 等于加一个 Go 函数。

#### 子话题展开 — `expandEvidenceNodes`

每个非 generic 模板都通过 `expandEvidenceNodes(rm, spec)` 把 evidence 节点 fan out。`len(SubTopics) <= 1` 时产单个节点；多于 1 个时每子话题一个独立 evidence 节点，节点 ID 加 `_tN` 后缀，Objective 取子话题 Summary，SearchHints 取子话题 Entities。原本 3 节点的架构问答，问 4 个独立架构层就变成 6 节点（probe + 4 个 evidence + reconcile + finalize），每层独立调查、独立判完。

#### Budget 公式

`internal/analysis/budget.Compute(rm, sig)`：

```
base       := baseFor(rm, Complexity)                  // {files, iters, tool_calls}
termFactor := clamp(0.6 + 0.05 × TermCount, 0.6, 2.0)
hypFactor  := clamp(0.7 + 0.10 × HypothesisCount, 0.7, 2.0)
probeFactor:= clamp(1.0 + (1 − PrescanHitRatio) × 0.5, 1.0, 1.5)

Final = base × termFactor × hypFactor × probeFactor
```

> *像装修预算：基础按户型档位定（complexity → 基线），但材料越多（TermCount 高）多 60-100% 边际、改造点越多（HypothesisCount 高）再加 70-100%、施工方对环境越生（PrescanHitRatio 低）再加 50%。每个维度都有上限不让乘出天文数字。*

输出字段：`MaxFiles` / `MaxReactIters` / `MaxToolCalls`，分别钳到对应模板的 caps。

#### 自适应 citation 阈值

`applyAdaptiveCitationThresholds` 看 complexity + 子话题数把模板默认的 `MinCitations` 上下浮动：simple + 单话题的 lookup 不会被强制要求 3 个 citation；complex + 多话题的 architecture survey 自动抬到 5+。

#### Source Mix → Per-tool 预算

每个模板还声明一份 `SourceMix`——比如 root_cause 偏向 `read_file: 0.4 / grep: 0.3 / repo_map: 0.2 / exec_command: 0.1`。`sourcemix.FromTemplateMix(mix, totalBudget)` 把比例转每工具硬 cap，挂到 `EvidencePlan.NodeBudgetHints`。explorer 在 `BaseAgent.executeTool` 看这份预算决定还能不能再调某工具。

> *像家装预算细分：总价定了之后再分配——主材占 40%、人工 30%、辅材 20%、其他 10%。每项都有上限，刷漆超 30% 就停，转去贴砖。*

#### 编译失败怎么办

模板不会失败（所有路径都走过手工调）；budget.Compute 永不返回零（所有 factor 都有 floor）。Quality gate 跑在 Compile 之后，gate fail → analyzer ParseOutput 返 hard error → orchestrator 重试或终止。"零节点 TaskGraph" 这种结构性病态被 gate 的 `dag_closure` 检查抓住。

### 4.9 HDP — 假设规划（hypothesis-driven planning）

> *像医生看病：症状报告（用户的问题）+ 病人体征（RequestModel）→ 列出几条可能的病因假设（"A 处理路径短路？"、"B 配置层覆盖了？"），每条配一个"如果体温 < 36 度就排除这条"的可证伪条件。然后调查阶段就按假设去找证据，extractor 阶段对每条假设打"确诊 / 排除 / 不确定"。*

`internal/analysis/hdp.Plan(rm)` 输入 `RequestModel`，输出 `[]Hypothesis`。每条 Hypothesis 含：

- `ID` / `Statement`：要证或证伪的命题
- `RequiredEvidence []Criterion`：构成"成立"必须收集到的证据条件
- `FalsificationCondition Criterion`：满足即直接判 reject（不用等正向证据）
- `Priority`：4 维加权打分（IntentMatch 0.35 / RiskElevation 0.30 / TermCardinality 0.20 / AmbiguityResolution 0.15）

**为什么要假设而不是直接搜证据**：用户问"为什么 panic 了"如果不分假设，模型会一头扎进 stack trace 看完所有帧产出大段 prose。划成"是否传错参数？"、"是否并发修改？"、"是否 nil deref？"几个具体假设后，每个假设可以独立判定，答案 prose 就能写成"假设 1 排除（line 42 已 nil check），假设 2 确诊（在 line 88 看见无锁写）"——精准、可审计。

`binder.BindByRelevance` 把 hypothesis 按 Jaccard(hyp terms, node hints) + surface 提及 + kind-family 亲和绑定到对应 TaskNode，让调度器知道某个证据节点是为哪些假设而做。`counterfactual.Expand` 在 complex + 模糊场景再加推测分支（"如果 X 不是这样，会怎样？"），新分支自动再走一遍 binding。

extractor 阶段 LLM 给每条假设写 `confirmed` / `rejected` / `inconclusive` + citation。系统额外有确定性兜底——`runAutoVerdicts` 跑 `criterion.Eval`：`FalsificationCondition` 满足 → 直接 rejected（不管 LLM 怎么写）；`RequiredEvidence` 全 pass 但 LLM 没给 verdict → inconclusive。

### 4.10 子话题展开如何驱动 DAG / 预算扩张

子话题数（`len(SubTopics)`）是几乎所有预算的乘子：

- **TaskGraph**：每个 sub-topic 一个独立 evidence DAG 节点
- **Prescan rounds**：`agent_subtopic_prescan_extra` × N（默认 1，硬顶 `agent_prescan_rounds_ceil` 默认 4）
- **Explorer iterations**：`agent_subtopic_explorer_extra` × N（默认 3，硬顶 `agent_explorer_scaled_iter_max` 默认 35）
- **Pipeline 总步数**：`agent_subtopic_pipeline_extra` × N（默认 5，硬顶 `pipeline_max_steps_ceil` 默认 100）
- **Retry budget**：每 2 个 sub-topic 加 1（`agent_subtopic_retry_extra`，硬顶 `agent_max_retry_budget_ceil` 默认 5）
- **Extractor / verifier soft cap**：分别由 `agent_subtopic_extractor_extra` / `agent_target_paths_verifier_extra` 控制
- **Planner soft cap**：`agent_subtopic_planner_extra` × N + `agent_planner_complexity_extra` × complexity 等级

每条都是软上限到硬顶之间的渐进扩张。设计假设是：用户问 5 件事就该比问 1 件事多花 5 倍的资源。

---

## 5. 证据采集与投影

> **这一章解决"模型说的每一句话都必须有真实代码作支撑"——也就是 codrax 不出错的核心保证。**

### 5.1 整体思路

> *把整条证据流想象成法庭审判：探员（explorer）满世界跑收集物证，每件物证要附上"什么时间从哪间房间拿的"（grounding）；不能自证的物证（ungrounded）扔进"未确认线索"档案盒，永不出庭。所有合格物证封存进证物柜（TurnAArtifacts），到了陪审阶段（extractor）只看证物柜不再外出取证。最后法官（finalizer）写判决书，每条引用的物证编号要能从证物柜真查到——任何编号不对都判书无效（contract check）。*

读模式从 explorer 出发，证据要走的路径是：

```
1. explorer 调 read_file / grep / repo_map 等工具读真实代码
2. explorer 调 emit_evidence 提交 typed EvidenceItem（同步走 grounder 落地）
3. 每条 EvidenceItem 标 grounded / recovered / ungrounded
4. ungrounded 的进 "Unverified Leads"，永远不入 citation pool
5. explorer 跑确定性后处理：merge / rank / chain identification
6. 把 typed 快照（TurnAArtifacts）冻结，交给 extractor
7. extractor 不再读文件，只从快照里挑 AnswerSymbols + 写 hypothesis verdict
8. finalizer 按 AnswerSemanticView 的 RequiredBlocks 渲染 V2 答案
9. 答案里的 citation 经 ground.GroundCitation 二次落地校验
10. citation 全程跟 ReadSet / ScannedSet 闭包对齐，不一致就触发 CGEC repair
```

### 5.2 EvidenceItem 数据形状

每条 EvidenceItem（`internal/types/evidence.go`）至少携带 6 类信息：

**Kind 11 值**：6 个 LLM-emittable（`direct` / `conditional` / `registration` / `mechanism` / `relationship` / `absent`），5 个 deterministic-only（`concrete_value` / `dataflow_path` / `conflict` / `unresolved` / `analysis_truncated`）。LLM 物理上不能 emit deterministic kind——这些需要 Go 代码实际跑过分析才能签发。

**Anchor 字段**：
- `AnchorKind`：6 值 enum——`definition` / `call` / `condition` / `return` / `assignment` / `import`。告诉 grounder 该行是"什么"。少了 anchor kind，"line 42 是 foo() 的定义还是 foo() 的调用点"就要靠猜。
- `AnchorSymbol`：LLM 声称该行出现的代码标识符
- `LineStart` / `LineEnd`：1-based 行号
- `Snippet`：grounder 验证后填的实际源码行

**Scope 6 值**：
- `ScopeLine`：单行锚点（最常见）
- `ScopeLineRange`：多行块（struct body / function body / 注释块）
- `ScopeSection`：命名结构段（YAML 顶层组、Go const block）；要 `SectionPath`
- `ScopeFile`：file 自身作为某个 layer（codrax.yaml 是 canonical config layer）；要 `FileRoleLabel`，line=0
- `ScopeCrossfile`：跨文件契约（"X 在 file A 注册 + file B 实现"，"任何文件都没有 CLI flag for X"）；要 `CrossfileQuery` + `CrossfileAssertion`
- `ScopeNegative`：确认缺失（"X 不在 codrax.yaml"）；要 `NegativeQuery` + `NegativeScope`，配 `Kind=absent`

**语义字段**：Subject / Predicate / Object / Summary —— 主体 / 关系 / 客体 / prose summary。

**Grounding 输出**（`emit_evidence.Execute` 同步填）：
- `GroundingStatus`：grounded / recovered / ungrounded
- `GroundingTier`：T1 line_text / T2 symbol_table / R1-R5 recovery
- `GroundingNote`：人类可读说明

**Authority 轴**：
- `Origin`：current_repo / log / perf / cross_source（来源出处）
- `Authority`：factual / conditional / historical / illustrative（强度）
- `AuthorityReason`：operator-readable 短提示

**多语言覆盖（15 个 canonical read languages + CUDA/Obj-C remap）**：AnchorKind 6 值 + EvidenceKind 11 值都是 syntactic / semantic 抽象,与具体语言解耦。tree-sitter grammar 由 `internal/tool/repomap` 维护(每语言独立 extractor 投出统一的 Graph 结构),grounder 只读 Graph,不直接处理 source token。权威矩阵是 `internal/tool/repomap/types/lang.go::SupportedReadLanguages()`：Go、Python、JavaScript、TypeScript、Java、Kotlin、Rust、C、C++、Ruby、Swift、Lua、Proto、ArkTS、Cangjie。`extToLang` 还把 CUDA (`.cu` / `.cuh`) 映射到 C++、Obj-C (`.m`) 映射到 C、Obj-C++ (`.mm`) 映射到 C++；ArkTS `.ts` 只在 `oh-package.json5` 项目内 promotion，`.cjo` 编译产物被 scanner 拒绝。

| AnchorKind | Go | Java | Kotlin | Cangjie | ArkTS / TS | Python | JS | Rust | C | C++ | Swift | Ruby | Lua | Proto | Obj-C | CUDA |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| definition | `func`/`type` | `class` | `fun`/`when` | `func`/`class`/`match` | `function`/`class`/`interface` | `def`/`class` | `function`/`class` | `fn`/`struct`/`impl`/`trait`/`enum` | `typedef`/`function` | `class`/`namespace` | `func`/`class`/`protocol` | `class`/`def` | `function` | `message`/`service`/`rpc` | `@interface` | `__global__` |
| call | `f()` | `f()` | `f()` | `f()` | `f()` | `f()` | `f()` | `f()` | `f()` | `f()` | `f()` | `f()` | `f()` | — | `f()` / `[obj msg]` | `f()` / `<<<>>>` |
| condition | `if`/`switch`/`select {` | `if`/`switch` | `if`/`when` | `if`/`match` | `if`/`switch` | `if`/`match` | `if`/`switch` | `if`/`match` | `if`/`switch` | `if`/`switch` | `if`/`switch`/`guard` | `if`/`case`/`unless` | `if` | — | `if`/`switch` | `if`/`switch` |
| return | `return` | `return` | `return` | `return` | `return` | `return`/`yield` | `return`/`yield` | `return` | `return` | `return` | `return` | `return` | `return` | — | `return` | `return` |
| assignment | `=` / `:=` | `=` | `=` | `=` | `=` | `=` | `=` | `=` | `=` | `=` | `=` | `=` | `=` | `=` | `=` | `=` |
| import | `import` | `import` | `import` | `import` | `import` | `import` | `import`/`require` | `use` | `#include` | `#include`/`using` | `import` | `require` | `require` | `import` | `#import` | `#include` |

EvidenceKind 11 值是 semantic(direct / conditional / registration / mechanism / relationship / absent + 5 deterministic-only),与具体语言无关,所有支持语言通用。

**member carrier matrix**：字段 / 属性 / 常量 / 表成员不是 Go 专属能力。repomap 的 member extraction 通过 `Symbol{Name, Kind, Parent}` 统一表达，`extract_member_matrix_test.go` 直接遍历 `SupportedReadLanguages()`，保证每个 canonical language 至少有一条 parent-qualified member carrier。Go struct field、Python class attr、JS/TS class/interface property、Java/Kotlin field、Rust struct field、C struct field、C++ class field、Ruby class const、Swift property、Lua module method、Proto message field、ArkTS state field、Cangjie class field 都走同一 downstream surface；新增语言若没有测试 case 会直接失败。

### 5.3 Grounding 七层 — 怎么验证一条 citation 真在仓库里

> *像查论文引用：作者写"《XX 大学学报》第 42 期 page 88 提到"，编辑要逐层验证——(1) 拿真实期刊翻到 page 88 看那行有没有这个出处（T1 line_text，最强）；(2) 期刊不在馆但符号表里能查到这条（T2 symbol_table，中等强）；(3) 翻不到那行但同一期刊里能查到（R1 fqname_same_file，恢复）；(4) 文字片段近似匹配（R2 snippet_fuzzy）……七层全失败 → 这条引用列入"未核实"，正文不允许引用。*

落地由 `internal/tool/ground` 包负责，`emit_evidence.Execute` 同步调用。每条 item 按从严到宽的顺序试七层：

- **T1 line_text**：LLM cited 的 source 文件 LineStart ±1 行的原文里整 token 出现 `AnchorSymbol`。强信号——证明 LLM 真读过那一行看到了那个 identifier。注释行特例：纯注释里出现 anchor 不算数，配置文件类例外。
- **T2 symbol_table**：repomap.Graph 结构匹配 `AnchorKind`：
  - definition → `sym.Line == LineStart`
  - call → FileIndex.Relations 找 `ToEP.Name == AnchorSymbol && Line == LineStart`
  - import → imports 找 `imp.Path == AnchorSymbol || imp.Alias == AnchorSymbol`
  - condition / return / assignment 没有 repomap 原语 → 退化为关键词扫(语言中性):
    - condition:`if`/`if(` `when`/`when(` `unless` `switch`/`switch(` `case` `guard` `match`/`match(` `select {`/`select{` `try {`/`try:`/`try{` `catch `/`catch(`/`catch {` `except `/`except:` `rescue ` `finally {`/`finally:`/`finally{` `ensure ` `throw ` `raise ` — 覆盖 17 支持语言所有主要 conditional 形态(分支 + Rust/Python 3.10+/Cangjie 的 `match`,Go channel `select {`,Java/JS/TS/Kotlin/Cangjie/Swift/C++/Obj-C/Python/Ruby 的异常分发 try/catch/except/rescue/finally/ensure/throw/raise)
    - return:`return ` `return\t` `return(` `return;` `yield `
    - assignment:`:=`(Go) 或单独 `=`(排除 `==`/`!=`/`<=`/`>=`)— 所有语言 `=` 形式通用
- **R1 fqname_same_file**：同文件内 graph 查 AnchorSymbol 的第一个结构匹配
- **R2 snippet_fuzzy**：需要 Snippet 字段；±15 行内最佳 token 重合（≥60%）；fallback 字节子串匹配支持 Unicode
- **R3 package_symbol**：仅 definition / import；同包同目录内找 AnchorSymbol，返回那个文件的 file:line
- **R4 nearest_call**：仅 call；FileInfo.Relations 找最近的 AnchorSymbol call site，距离封顶 40 行
- **R5 nearest_condition**：仅 condition；±10 行内找以 condition 关键词起头的行

七层全 miss → `GroundingUngrounded`，item 进 "Unverified Leads" 段，永不入 citation pool。

**Path 规范化**：所有 Source / file / citation 路径在落地前都过 `internal/tool/ground/path.go::CanonicalRepoRelative(path, repoRoot)`：empty → empty；绝对且在 repoRoot 内 → `filepath.Rel`；绝对且逃逸 → `filepath.Clean` 后保留绝对形式；相对 → `filepath.Clean`。修一条经典 bug：用 `/abs/repo/README.md:7` 引用，但 LineIndex 是 `read_file path=README.md` 建的,相等比较失败导致整批 citation 被 drop。

**物理行与空文件**：`read_file`、自动预读和附件预览共用 `textfmt.PhysicalLines`；末尾 LF 结束当前行，不额外生成 EOF 行，真实空行、CR 和无尾换行的内容仍保留。0 字节文件读取成功但无正行范围；只有完整且已知零行枚举、同路径/RawRef 和互斥的源码/运行工件回执同时成立，才把零解释为已知空。覆盖总数 map 缺项表示未知、现存零表示已知空；累计正行观察不能被空观察覆盖，空文件只满足文件级读取，不授予第 1 行或任意正行引用。自动预读依据真实 bytes 并核物理仓库身份清文件级展示欠缺，不伪造工具票据。未知的历史零值、运行工件与当前源码权限仍分开；显示 banner 不作覆盖硬门。

### 5.3.1 证据投影 — 4 个 typed 轴的覆盖

Grounding 落地后,`internal/authority::BackfillEvidenceProjector` 把每条 EvidenceItem 投影到 4 个 typed 轴上,补齐 LLM 直接 emit 时填不出的来源 / 强度 / 漂移 / 子类信息。LLM-emit 路径走 `emit_evidence` 内嵌钩子;deterministic 路径(concrete_value extractor / mechanism_scan / bridge_literal merge)走 BackfillEvidenceProjector 的 idempotent fallback。

**Origin** (`internal/types/authority.go::ClaimOrigin`,5 值):
- `unknown`(未投影)
- `current_repo`(frame 文件存在于 SearchGraph)
- `log`(frame 来自 attached LogBundle)
- `perf`(frame 来自 attached PerfBundle)
- `cross_source`(frame 同时出现在 current_repo 和 log)

**Authority** (`AuthorityCeiling`,5 值,claim 强度上限):
- `unknown` / `factual`(current_repo 无 drift) / `conditional`(cross-source 或 log+repo) / `historical`(检测到 drift) / `illustrative`(comment / doc / test only)

**DriftReason** (3 值 + 空,`internal/types/answer_surface_plan.go`):
- `""`(无 drift) / `line_drift`(行号偏移但符号在) / `tail_rename`(symbol 文件内移动) / `file_moved`(文件不在原 path)

**LogPerfSubKind** (`internal/types/log_perf_subkind.go`,9 值,故意 coarse — 细粒度由 `BugClass` 19 类平行通道承担):
- log 6 桶:`panic_frame` / `oom_frame` / `timeout_frame` / `performance_frame`(慢 API / GC pause / 锁竞争 / 帧丢失)/ `error_frame`(generic 结构化错误)/ `noise_frame`(frame 命中但非错误)
- perf 3 桶:`perf_jank` / `perf_stall` / `perf_startup`
- 严重度阶梯:panic > crash > oom > timeout > performance > generic-error > noise

**多语言覆盖**:4 轴均与具体编程语言解耦。Origin / Authority / DriftReason 基于 SearchGraph + LogBundle + PerfBundle 的结构匹配,3 种 bundle 跨 17 支持语言通用;LogPerfSubKind 基于 `LogSignal` enum(11 值,定义于 `internal/types/log_bundle.go`),log_triage stage 跨语言统一抽取到这套 signal 集合后再投影。

### 5.3.2 ClaimForm — 9 种证据语义形态

> *像新闻消息的"句式分类":同一个故事可以是事实直陈("张三是村长" — 定义)、动作链路("张三给李四打电话" — 调用)、条件触发("下雨了才会开伞" — 守卫)、赋值变化("把账户余额设成 100" — 赋值)、结论返回("结案陈词:无罪" — 返回)、否定观察("翻遍档案没找到这个人" — 缺失)、层级标注("用户配置覆盖了默认值" — 优先级角色)、外部观测("监控日志里 14:00 看到崩溃" — 外部观测)、依赖声明("包 A 依赖包 B" — 导入)。落不进这 9 种里的就标 unknown,写答案时不允许作主载荷——靠不住的形态不上头版。*

`internal/types/claim_form.go::ClaimFormOf` 是确定性投影,输入是 evidence 的 4 个 typed 字段(Origin × Scope × DiagramRole × AnchorKind),输出 9 种 ClaimForm 之一。LLM 不直接命名 form——它 emit 4 输入字段,系统投影出 form,再用作 RequiredBlocks(§6.4)的 facet × form gate。

| ClaimForm | 触发条件(优先级递减)| 通俗例子 | 跨 17 语言覆盖 |
|---|---|---|---|
| `external_observation` | Origin∈{log, perf} | "日志显示 14:32:15 panic" / "perf 报告 P99 = 2.3s" | log_triage / perf_triage 抽出后跨语言统一 |
| `absence_fact` | Scope=negative | "在整个仓库 grep 'foobar' 没找到" | 跨语言通用否定信号 |
| `precedence_role` | DiagramRole∈{config,runtime,override} 等非 default | "yaml 是 default 层、env var 是 override 层" | yaml/toml/json/ini/properties + 各语言 default-struct |
| `call_edge` | AnchorKind=call | "Foo() 在第 42 行调用 Bar()" | 所有语言函数/方法调用(Go `f()` / Obj-C `[obj msg]` / CUDA `<<<>>>`)|
| `guard_condition` | AnchorKind=condition | "if err != nil 在第 17 行" / "match arm 在第 30 行" / "catch (NPE) 在第 88 行" | if / when / unless / switch / case / guard / match / select / try / catch / except / rescue / finally / ensure / throw / raise — 跨 17 语言 |
| `return_fact` | AnchorKind=return | "Func 在第 55 行 return ErrNotFound" | return / yield 跨语言 |
| `assignment_fact` | AnchorKind=assignment | "x = 100 在第 12 行" / "x := load() 在第 99 行" | `=` / `:=` 跨语言 |
| `import_edge` | AnchorKind=import | "main.go 第 5 行 import 'fmt'" | import / use / require / #include / @import 跨语言 |
| `definition_fact` | AnchorKind=definition | "func Run() 定义在第 33 行" / "class Foo 定义在第 7 行" | def / class / type / interface / struct / trait / impl / enum / protocol / message / service / rpc 跨语言 |
| `unknown` | 以上都不命中(retroactive 或半成品 evidence)| 没有 anchor 的散文片段 | fallback,不进 STRICT gate |

**为什么是 9 个而不是更多**:细粒度 bug 分类由平行通道 `BugClass`(19 类 × 60+ pattern)承担,ClaimForm 只管"答案里这条 evidence 在语义上担当什么角色"。两通道独立——一个 panic frame 可以是 ClaimForm=external_observation 同时 BugClass=null_dereference。

**为什么这 9 种就够**:用户问题模式(8 个 question family,§4.3)穷举下来,主要句式回路就是上面 9 种。"X 是什么?"问 definition_fact;"什么时候会触发 Y?"问 guard_condition;"是哪几个东西?"问 absence_fact 反演出全集 + definition_fact 列名;"为什么崩了?"问 external_observation + 链回 call_edge + guard_condition;"哪个值生效?"问 precedence_role + assignment_fact;"它依赖谁?"问 import_edge + call_edge;"返回啥?"问 return_fact。decorator / annotation / 宏 / generic constraint / channel send-recv / type-param 都自然归入 definition_fact 或 call_edge——不需要新形态。

**多语言中立**:ClaimFormOf 不读源码字符串、不查语言、不调 LLM。Origin / Scope / DiagramRole / AnchorKind 4 个输入都是 typed enum,17 语言走完前面 7-tier grounding 后留下的 typed 信号是统一的,所以 ClaimForm 投影也跨语言统一。

### 5.4 Explorer 两阶段循环

- **Phase 0 Breadth Scan**：`repo_map`（task_map view）+ `grep files_only=true` + `list_files` 快速定位相关文件，不读全文。LLM 产出 3-6 个文件的优先读取清单。
- **Phase 0 → Phase 1 质量门**：必须同时满足 (1) 用过 grep，(2) 用过 repo_map 或 list_files，(3) 发现 ≥3 个文件。任一未满足返回一次补救 prompt（最多触发一次）。早期证据退出：`ContinuationsUsed == 0` 且 history 中任何 `confidence > 0.5` 的成功 tool 结果存在 → 跳过质量门直接接受停止（覆盖 exec_command / grep-only / read_file-only / list_files-only 等单工具即可回答的场景）。
- **Phase 1 Depth Read + Evidence Collection**：LLM 按清单 `read_file`，每读一个文件调 `emit_evidence(items=[...])`。大文件（>500 行）强制先 grep 后 slice read；行号必须来自 read_file gutter。

**源码与外部观测交接（B1680/B1686）**：上述源码发射流程不适用于原始 Trace、查询结果或其它运行时工件；有行号不等于当前源码凭证。初始显式 Trace 路径与后续探索提示共用 `explorerReadHandoffGuidance`：已读源码的有效锚走 `emit_evidence`，外部观测及模型综合说明走 `emit_investigation_complete.reason` / `aggregate_facts`。不再教学“手读 Trace 行交源码发射器”。这只统一提示，不增减工具权限、提前完成条件或因果/事实查询范围。

### 5.5 ERM — Evidence Requirement Model

> *像家里办喜事的备菜清单：清单上列着"凉菜 4 份、热菜 6 份、汤 2 份、主食够 10 人"。每备好一道菜就打勾，全部打勾 = 可以开席（停止采买）。少一道菜就接着去买。ERM 就是把"够不够答案 = 够不够证据"翻译成 typed 清单，让停的时机不靠 LLM 自我感觉良好。*

`internal/agent/explorer_erm.go` 是"还要读什么 / 什么时候可以停"的规则引擎。它跟踪一组 `EvidenceRequirement{Kind, Entities, Status}`：每条 requirement 绑定一种 evidence kind 到一组实体（用户问的 symbol），每轮检查"我们至少有一条 grounded-or-recovered 的目标 kind 证据 mention 这些实体吗"。全部 satisfied → 信号 STOP；否则继续。

### 5.6 HasEnoughFacts 多维质量门

`ParseOutput` 计算 `HasEnoughFacts` 信号，决定 DAG 中带 `has_enough_facts` 入口条件的节点是否 ready。三子检查 AND：

- **toolDiversity**：`len(sources) >= 2`（仅计 confidence > 0.5 的工具）
- **fileCoverage**：`coverage >= 0.5 || len(readSet) >= 3`
- **evidenceQuality**：`directCount >= 2`（投资笔记里的 `[DIRECT]` / `[REGISTRATION]` 标签）

枚举查询的阈值更严（覆盖率 ≥80%）。**单来源调查旁路**：`len(sources) == 1` 时三个 floor 全 true，覆盖单工具调查场景。`emit_investigation_complete` 显式调用**无条件 override** 所有 heuristic。

### 5.7 Answer Chains — 确定性排序

> *像高考作文阅卷的复评：所有作文（evidence）按一套打分公式（实体重叠 × 类别权重 × 来源加权 × 主题对齐）排队；同分时按一套 tiebreaker（confidence、链长、源行号、字典序）继续比，直到唯一名次。整个过程不靠人感觉好坏——同一份作文 100 次跑出 100 次完全相同的排序。*

`identifyAnswerChains` 是纯 Go 函数（不调 LLM）。从 evidence pool 出发产 `[]AnswerChain{Item, Score, StrictOK, ...}`：

1. **Base set**：resolution chain（`EvidenceDataflowPath` + Predicate=resolution_chain）、registration（`Registration` kind 或 `Concrete` + Predicate=returns/decorates/maps）、concrete return
2. **ERM-opened slot**：conditional / relationship call / mechanism 项——仅当 ERM 当前 requirement 需要时
3. **实体重叠**：剥掉 file path locator，统计问题实体在 Summary+Subject+Object 中的出现数
4. **加成**：base 1.0 / multi-hop chain 2.0；short-literal bonus ×1.5（chain 终止于 returns "x"）；binds-first bonus ×1.3（chain 起头是 binds 动词）；self-ref demote ×0.2（chain terminal 就是问题主实体）
5. **L0-1 predicate**：terminal predicate（registration / call_chain 要求 terminal 是具体 symbol ref，非 Go 关键词）+ origin predicate（registration 要求 chain 左端是 binding 动词）；失败的 ×0.2 / ×0.1 demote 但保留
6. **打分**：`(overlap / len(entities)) * bonus`
7. **稳定多键排序**：score desc → strictOK → confidence desc → chain length asc → SourceLine asc → Summary 字典序
8. **Subject 匹配**：通过 `subject.Score` 给 Object（或 Summary 尾）匹配预期 AnswerSubjectKind 的 chain ×2.0
9. **Axis affinity**：`AxisCall × AnchorCall = 1.6` boost ×2.0；`AxisCall × AnchorDefinition = 0.9` 直接乘
10. **多样性约束**：(source_file, subject, anchor_symbol) 三元组上限 2 条——枚举答案像 "Run calls {checkA, checkB, checkC}" 不会塌成 top-2

### 5.8 TurnAArtifacts — 冻结快照

> *像法庭"封存证物"：证据链一旦封存，公诉方（extractor）只能用证物柜里的东西做指控，不能再回外面取证。这样"作出判决之后才发现还有其他证据"的情形被结构性消除——extractor 看到的就是 explorer 在那个时刻认定的全部事实，retry 也不会带新信息进来。*

Turn A 末尾，explorer 把整份调查结果冻结成 `TurnAArtifacts`：

| 字段 | 内容 |
|---|---|
| `UserQuestion` | 原始任务问题（Turn B 不用从 normalize 后的 IR 反推） |
| `InvestigationNotes` | 每轮 ReAct 的 LLM narrative 块 |
| `AcceptedClosureReason` / `AcceptedResultKind` | 当前模型收尾摘要及工作流结果；完成状态不验证摘要事实 |
| `SupersededClosures` | 在实际合并边界记录被替换的摘要原文/结果类型，仅供审计，不混入普通 narrative；旧快照无此字段仍兼容 |
| `ReadFiles` | Turn A 拉过的 repo-relative file paths（去重）。Turn B 用这个防御 LLM 引用没看过的文件 |
| `ToolResults` | Turn A 的 tool result history（按时序，受 pruneToolHistory 约束）。Turn B 不再调工具——这是它能看到原始数据的唯一窗口 |
| `EvidenceItems` | Turn A 的 ParseOutput 已产出的确定性 evidence（concrete_value / flow finding / mechanism scan / grounded markdown）。Turn B 可以再 emit_evidence 加新的，drain 时合并 |
| `FlowFindings` | dataflow analysis 输出 |
| `TerminalEvidenceCount` | Turn A 标的"terminal evidence"数 β——结构上单 symbol 的 answer 候选数。Turn B 的 emit_answer_symbol cardinality validator 用它做 floor |

`SetTurnAArtifacts` 防御性拷贝 slice header；`TurnAArtifacts()` 每次返回新 copy。Turn A 反复 set 不会污染历史。

日志与量测原生事实展示复用最终所选 Observation ID / 原生测量表的来源、查询和窗口凭证；补充主事实引用不会授予因果、同一时钟或源码权限。来源元数据预算优先覆盖实际所选记录的精确 source_id+generation。既有局部因果投影保留；没有局部投影但父查询已知越窗的行不升级为主引用。原生事实场景的当前摘要若允许展示，仅保单次有界 advisory；已有 runtime-only 安全抑制不变，不通过扫描旧摘要文本猜来源或迁移生命周期。

HMC §240在finalizer当次构建内增加原生展示回执，首接事件库存、采样树和独立flat热点字段：真实投影、冲突检查和所有显示预算之后才登记精确source/query/payload/时间/目标/时钟及事实族；同窗不同查询、同查询不同事实族都不能借证。树可以定位同query原生热点，但不能证明flat字段已显示；后者须独立完整投递并经过32行/32KiB预算。§241将已验证树的选择回执与完整发布回执分开：引用预览有省略不阻止同query精确热点字段进入实际成文上下文，但仍不能满足completeFor或删除调查摘要。库存点镜像还要求完整SourceRef和同一物理行/时刻/事件类型，不能以同query覆盖邻近点或区间。只有已解决的有限事实请求、没有独立源码/关系/因果义务且全部native查询各族已实际发布时，才去掉当前调查摘要及其完全相同副本。独立调查笔记、原始closure、ledger及Trace投影不变；缺字段/节点/查询、冲突、未知不可用或未接入的原生视图保守保留advisory。预览raw的已披露截断不否定完整typed字段，但回执不承诺原文全文完整。回执不持久化、不授事实或完成权限；legacy intent默认源码标签不压过共享hard/soft来源权威。

HMC §245进一步区分“回答所需聚合已完整”和“审计引用预览已完整”：在实际写入完整原生树后，私有聚合回执要求所有cohort、节点和子节点均可见、未选局部根，并通过原4查询/63KiB展示预算；仅允许原始引用预览省略，仍披露其数量。原strict completeFor和事件成员证明不变。只有bounded_fact_set、全部fact_families为count_or_duration、无全量完整性义务，且required维度仅为count/member_set/observed_value/evidence_source/boundary/diagram时，聚合回执才能在原非因果/非源码门内替代重复当前综合。功能、流程、比较、发生时间、关系和诊断保持严格路径；完整树不能替事件预览、flat字段或独立量测签收。该回执仅当次展示有效，不授权原始引用完整或修改独立调查笔记。

HMC §267将采样展示等价与查询凭证分开：只对本轮实际成功且当前物理来源仍有效的原生结果，重走同一ledger编译，核对线程实例、窗口、成员、单位、独立分母和完整树结构。仅展示键可去掉已核实的冗余线程名称及派生ID；原查询、原ID、执行次数和因果投影不合并。树、热点与采样表详情共用96KiB，来源/复用导航另有16KiB整记录预算；树原4查询/63KiB、热点原32行/32KiB仍保留，这不是全prompt或所有事实族的上限。热点按精确查询组稳定轮转、组内排名不变，首次独立字段先于复述；完全相同的原RichNotes以节内目录完整发布，目录与首引用行同时通过预算才登记。每条独立Summary仍原样保留，表格字段完整不能替未显示的Summary签收。未发布、别名超预算或仅部分预览均不签complete；原件和缺口保留，generic镜像仅在自身字段及摘要确实发布后引用，日志/MCP和未知来源不借证。该展示优化不授因果、执行状态或源码义务，不承诺消除模型语义误述。

HMC §268把已校验的三类原始量测（普通、进程所属、无时间定位）及当前采集元数据/逐侧取数状态接入同一个原生摘要、表格、无边事实图选择器。原始量测先在producer校验后私有封存投影，再在既有来源/时钟装饰完成处核投影未变并封最终记录；消费侧仍独立核原件、代次、窗口与本轮权限，JSON或可读文件不能重建凭证。表格内容、字段类型、缺失/invalid、行数与覆盖说明统一复用，不从字段名字推Hz、物理设备或执行状态；真正协议量测的已验证单位不受影响。只读展示seal不授因果、源码或完成权限。纯事实请求不再被教学强制追加业务解释；独立效果判断、关系、源码和根因问题仍保原有责任及Trace投影。摘要不是全量明细/完整性的替代证明，失败/未执行/空结果也不混同。

HMC §277将其余已注册原生量测的完整表接入相同三种显示表面：先核本轮非取消查询、私有原件代次、已知且匹配的窗口，再对完整 publication 去冲突，最后封存完整表字段。缺失或失效的原始量测、采样、资源、事件专属凭证不能借通用路径恢复权限；memo-only、JSON恢复、陈旧来源也不能获新资格。Clone保本轮凭证，JSON解码到新值以清除复用对象上的私有标记。无边事实图仅是可选原生载体，不需要关系图计划，普通图payload仍受原计划限制；不新增必画图、默认表、成员全集、关系或因果义务。正文摘要、表格和事实图共享原生行及其层级、窗口、单位和边界，不计算跨组总数或推硬件状态。

单侧和双侧重组共用该普通原生量测准入：双侧先复核私有报告的本轮代次与逐侧原件，再用其中唯一绑定的producer类型调用同一展示校验，不从表形状或公开状态推权限。双侧命中缓存仍需已有独立重读；纯单侧memo不授新资格。已有专属raw/sampling/resource/event展示沿原通道，不借此额外扩张自动展示资格；自动补齐容器本身不是拒绝理由，仍按真实来源和查询范围判定。

存在独立必需关系图时，原生无边事实图不能抵扣该关系交付。早期emit按当前contract重绑纯选择器，与最终既有事实/关系分离校验一致；原生事实行不变成关系边。只有有实际diagram body的普通图可获得局部加边修复候选；纯事实块收到完整替换/另加关系图的指引，不发布无法执行的局部修改许可。可选图与只需节点的图不增加关系义务。

解释交接的`interpretation_units`与旧`interpretation`是两种表示（§276–277）：非空合法单元可省略旧字段；旧字符串包括显式空串仍有效，两者皆缺或非法表示拒绝且不覆盖既有accepted状态。两者同时存在时单元主导、旧串只留审计；每个单元连同边界及引用整项进入/退出既有预算。静态schema、实际Explorer动态schema与修复教学保持一致。两种表示都仅为模型分析，不给事实或因果权限。§280仅允许本轮私有受理、当前原生引用重新绑定成功、显式独立分析的非空单元进入runtime-only建议性通道；旧自由摘要/reason/notes、事实复述、缺角色、陈旧/JSON恢复仍抑制。no-directed-path与日志未证实关系边界先于该例外。单元与其边界/提议引用按原预算整项投递或省略；受理与投递不验证单元断言，原生事实和类型化因果边界优先，既有Trace投影/自动补齐不变。

HMC §269把当前原件和实际查询来源继续绑定到原生展示标题。只有既有来源凭证、本轮范围与完整表校验通过的选择器才获得私有标题；表、摘要、无边事实图使用同一短标题和精确原件注释。用户已接受的比较角色与工具实际查询角色分层，角色冲突只撤角色、不删合法事实或猜侧别。选择器块省略模型title，schema、emit/patch和renderer统一处理；普通说明、未获此资格的legacy表和关系图标题不改变。不解释标题关键词，不新增JSON权限字段；JSON恢复仍需当前原件重新绑定。当前元数据/逐侧状态沿自身来源展示，不借另一量测的窗口、单位或完成权限。答案schema中这条规则（HMC §378题名梯级，R-378-7a）按类型化子集写成一个块级条件，位于原首个逐选择器分支处、then体不变，只用正形：全部准入选择器来源拥有时为`runtime_measurement`存在；否则按所拥有选择是否含事件库存，取所拥有普通选择器的裸对象enum、有`event_selection`即可、有`event_selection`时所拥有者的`observation_id` enum，或必需`event_selection`；无布尔schema、补集或随字节长度翻转的极性。按含选择部分的精确编码长度与逐选择器形比较，不更小时照写逐选择器分支；事件选择项每次建schema只由`runtimeEventSelectable`求一次，块属性的事件分支与题名条件读同一列表；题名描述、修补提示与严格decoder陈述并执行同一规则。两形等价由toolparam与按规范书写的JSON Schema 2020-12评估器（测试代码，遇未实现关键字即失败）共同判定。

HMC §290统一共享来源标题、双侧查询引用与材料受理状态的原查询端点显示。资源/采样发布在既有私有凭据验证后交接右端点未知/包含/不包含三态，双侧copy-out保留同一私有元数据；其它未声明语义仅显示中性范围并明确端点包含性未知，不从notes、问句或模型文字猜半开。该元数据不序列化、不恢复JSON权限，也不改变来源冲突校验、查询计数/分母或受理状态。请求范围仍使用原半开投影；原查询闭窗与请求投影并存时各保自己的范围，不用展示括号重算原生事实。

HMC §283分离事件查找与连续计量：`event_search`的结果首尾可能只是已返回成员包络或索引默认边界，不授`QueryWindowKnown`；既有`Coverage.ScanScope`保实际包含端点、单侧、行优先及索引限制。私有原生标题向逐表展示导航提供`query_selection`，不冒称半开`query_window`；JSON副本不恢复标题或证据权限。有限请求仍逐事件按半开范围投影，原查询总体/成员不改，事件不因缺统计分母被误标为未验证统计；其它统计、采样、因果查询的真实窗口和自动补齐保持原规则。容差只用于查找，不是统计分母；独立统计须由自己的有效窗口证明。

成文导航将完整原件、查询源、强代次、角色及角色依据精确相同的展示基准写入局部来源字典，逐选择器保留自己的实际计量窗或事件筛选范围及业务标签；先定义再引用，不截字段、不按文件简称或数值去重。该字典只是压缩重复展示信息，不合并查询、成员、分母、执行记录或因果身份；多源状态没有单一物理源时不造来源或窗口。渲染仍从当前私有绑定恢复完整来源说明，不从模型引用或字典JSON取得权限。

HMC §247新增可选的分离交接：`native_fact_handoff`仅引用已有原生量测的`observation_id/view`，独立诊断、负面发现和业务线索放`interpretation`；选择此合同才将`reason`定义为流程结束理由。实际Explorer工具schema提供最多32组当前有效的成对选择，无合同时隐藏字段，不要求模型猜内部ID；解释不授因果资格，旧完成/源码/关系门不变。接受意图绑定本轮私有完成代次和原reason，JSON只保审计意图；Extract保留reason但标明流程角色并携独立解释，沿旧清理/边界。§261将当前叙述所有权与原生事实发布完整性分离：Finalize只有私有接受代次及当前来源重绑定有效时，才以独立interpretation作为该完成决策的唯一语义叙述，不因截断、清理或某张表未完整发布而复活旧reason。两份既有900字节槽合并使用，不增加全局预算；超长内容如实披露部分展示，不声称尾部已消费。原生表全部行/notes是否通过现有32组/128行预算仍由独立发布收据判定，省去流程理由不签收事实完整性。换源/窗、旧JSON及未接受意图保持保守audit/legacy路径；事件inventory未从该表通道完整投递，不借此签收。独立笔记及原typed叙述隔离不变，不扫描问答原文作硬门。

HMC §273补充`interpretation_role`：当前动态schema在选择handoff时要求明确角色；旧wire缺省仍保legacy。`independent_analysis`保独立诊断、推导量、负发现、链上业务/源码线索和混合解释；`native_fact_restatement`仅控制自身纯复述的复制，原文保审计，不向Extract/Finalize及恢复advisory再次投递，其字节完全相同的notes副本亦不重复投递。近似/包含额外内容的笔记不删；角色不校验原文真假、不授因果/来源/完成权限，不恢复私有接受代次。当前私有接受及fresh绑定仍独立控制叙述所有权，预算或角色省略不能复活reason，来源/窗口/原生发布完整性门不变。

同批唤醒角色摘要携带producer原生优先级关系、证明口径和两端工件来源，冲突副本不择优；不从优先级数字重算、不把弱/未知补成平级或反转。`priority_relation`与两端`*_priority_artifact_source`经NKR登记为`soft_consumer`并统一常量/独立wire pin，表示展示读取而非新增因果投影编译权限；三键不变更链、排名、根因席位或量尺，原注册扫描器/golden审计保持。

HMC §255在已接纳的受管命名交付仍有效、且有当前来源绑定的原生量测时，要求上述分离交接；动态schema与执行校验共用同一精确判定和成对选择清单，失败返回结构化修复，不同时教可选绕过。调查解释保留独立业务/源码结论和不确定性，流程理由不重传为最终发布状态；终态组件仍在真实发布后提供计数、状态和链接。取消、失败、撤权、无事实和独立导出不触发此要求；仅有计划或JSON不取得分离权限，原审计理由始终留存但不因原生视图部分展示重复进入有效分离叙述，不扫描或改写自由文字。

HMC §256将同一完成合同用于初始、恢复、就绪及软停止教学。初始消息说明结论载体随当前合同选择，不能因首轮尚无原生事实而给整轮留下无条件reason指令。选择器拒绝仍由原共享绑定器决定；修复返回具体字段/索引、失败类型和最多32组当前成对选择，模型重发1–16组合法选择后才接受，不猜ID、不修补被拒对象。缺字段、空集合、重复、错误视图和过期/未知身份分别说明；取消、撤权和无事实仍保原可选/legacy路径。只避免重复所选原生表已完整承载的值，独立推导量、Trace因果投影、链上业务线索和未证边界继续交接，不将流程终态混入分析解释。

HMC §257将原生查询结果的枚举边界与文件分页的读取边界分型，早期成文上下文、最终决策尾部和确定性附注共用逐来源/查询/窗口的投影。分页行数只说明该次逐字读取范围，不能覆盖已独立发布的原生事件、帧或聚合；完整的兄弟集合也不能抵销真实查询截断。来源定位按完整条目有界展示并披露省略，不截字段，不从页预览造全集。未知总数、未知定位和真实缺项仍保留；仅有分页限制不再自动写成因果缺证。原始工具结果、原生绑定器、完整性凭证及独立解释均不改，不扫描模型正文改结论。

HMC §258在上述交接内增加可选`answer_display`，它是本次`runtime_measurements`中明确要交付的视图子集，不把调查时读过的每张表自动展开。只有既存typed事实展示域和当前真实查询来源才提供选择；本轮接受代次、来源代次、精确查询及完整表（含notes）共同绑定。Finalize与最终发射复核同一选择，完整表/摘要/无边事实图可以定位该视图，缺失视图由系统展示，失效选择披露不可用；不以摘要代替members或靠文字相似度去重。此布局意图不增加请求维度、完整成员、源码或因果权威，不改变独立解释。§261独立分离合同只调整叙述所有权，legacy原生展示分支仍要求全部行/notes实际发布后才省去对应旧摘要。JSON只保意图，不能恢复私有接受身份。

采样质量的`recorded_cpus`在Top-N前按完整已选总体累计：显式CPU0保留、未知另列，最多16个已知CPU，其余汇总并披露被合并的不同CPU数量；各cohort独立守恒。它只是采样记录中的坐标，不是运行CPU/迁核/调度状态或因果证明。原生热点summary同时显示独立的记录占比和权重占比，distribution仍是总体质量而非热点质量；权重单位不是时间时不得换成耗时。未知/溢出权重保持无值，不从记录数补造。

共享采样教学也按记录的代码位置/栈解释：unknown不确立执行状态，off_cpu不证明阻塞区间，on_cpu仅支持记录点，CPU坐标和权重各守原义；已独立确立的running/算力供给不足仍保留同源、同线程、同区间的采样支持及链上业务线索。教学不是新事实授权，状态和因果仍由原生结构证据决定。

### 5.9 Extractor — 看快照写答案 slate

> *像论文作者写"结论"那一节：本节不能再做新实验、不能再引入新数据，只能从前面已经收集好的数据里挑出"实验结论是 A、B、C，每条对应表 3 第 5 行"。挑错或挑漏直接判 lower_bound（"以上至少这些，可能还有更多"）—— 这是诚实的退路，比"不知道但说了 14 个"安全。*

Turn B 没有文件读取工具——它的 skill `extract-skill` 的 `ToolSuggestions` 只开放 `emit_answer_symbol` + `emit_hypothesis_verdict`，`buildToolSchemas` 物理裁剪 schema。Turn B 干两件事：

**1. emit_answer_symbol**：写答案 symbol slate + completeness claim（complete / lower_bound / unknown）。Cardinality validator 防过度声明：
- 自报 count → 验证 `len(items) == count`（防"找到 47 个调用者"但 emit 12 项）
- analyzer 检测到 EnumerationBoundary.DeclaredCount=K → LLM 必须 emit ≥K（floor）
- CompletenessObligation.Required=true → 拒收 `lower_bound`（用户要穷举答 lower_bound 是欺骗）
- Floor grounding：每条 item，cited file 已 read_file 过时，验证 claimed 行 ±2 含 symbol；行幻觉（cite 调用点声称是定义）在这里被抓
- 以 `max(β=TerminalEvidenceCount, γ=len(MustInclude))` 为 baseline——slate 不足就把 complete 自动降级 lower_bound

**2. emit_hypothesis_verdict**：每条 hypothesis 写 status（confirmed / rejected / inconclusive）+ rationale + current-repo file:line。current-repo confirmed / rejected 强制带 citation；external-only log / trace 场景下，精确命中 attached runtime frame 的 file:line 会被工具接收为 artifact context，并从 repo citation 字段移走，避免外部栈帧污染当前仓源码引用。系统额外有确定性兜底——`runAutoVerdicts` 用 `criterion.Eval` 评估 `FalsificationCondition` → rejected、`RequiredEvidence` all-pass → inconclusive，结果通过 `drainHypothesisVerdicts` 写回 IR。

**ShouldStop 设 `iteration >= 2`**——给工具参数校验失败留一次 retry 窗口（LLM 下一轮看到 tool error 修正参数）。`Observe` 在 PhaseMidLoop 检测至少一个成功 emit 后立即 StopRequested。

**Anchor skeleton**：`isMultiTopicExplanation` 判定（SubTopics > 0 且 V2 view 落 explanation 簇）时，把 `emit_answer_symbol` 提为 expected emit。LLM 为每个 sub-topic 产一条 anchor symbol（load-bearing identifier + file:line + rationale），作为 finalizer 多段 prose 的骨架。

### 5.10 AnswerSupportPlan / AnswerSurfacePlan — 渲染前的 typed lane

`internal/types/answer_surface_plan.go` / `answer_support_plan.go` 是连接 compile 与 render 的 typed bridge：

**AnswerSurfacePlan**：
- `DriftBoundedSurfaceItems`：drift-bounded 渲染后的 principal item（root-cause-trace 绑定 runtime artifact 用）
- `LogObservedAnchors` / `LogSourceDriftAnchors`：观察到的 stack frame vs 当前 code anchor 映射
- `ExternalObservationSeeds`：已核实日志标签字面量 / signal / observed frame 种子
- `StepBackbone`：step_list 答案的有序 step anchor
- `TerminalAnchorCount`：达到 answer-grade proof 的 item 数
- `SummarySurfaceMode`：渲染派发提示（如 `AnswerSummarySurfaceDriftBoundedRootCause`）
- `StableAggregateFacts`：explorer 通过 `emit_investigation_complete.aggregate_facts` 成功提交并通过结构校验的聚合事实，finalizer 只读取这份 stable projection

**外部观测充分性的范围（B1699）**：小型、可寻址的外部观测集可满足外部问题部分，不自动解除独立的当前源码义务。`ExternalObservationSufficiency` 携带适用范围与共享请求判据编译的 `CurrentSourceRequirement`；authority snapshot 与 explorer 启动/中途提示消费同源结果。历史 `RuntimeOnlySufficient` 仍表示外部载体可用，不能单独解释为整题完成。源码已满足时可复用已接地证据；soft 未满足时保留聚焦补读及原有 typed waiver/caveat，precise、source-excluded 的既有门不变。不增加模型 JSON 必填字段、不扫描用户原文推断义务、不修改模型答案。

**日志标签字面量与诊断分层（HMC §222）**：`LogError.Type` 保留模型诊断/搜索线索，但消息定位本身不能证明该标签由原日志打印。现有完整来源扫描为唯一定位的消息保存有界、同物理行的私有见证；无消息时用标签自身定位。只有原词与自身消息同一行才可进入原文字面量保留、观测主题及相关支持资格，真正的异常续行不因不是逻辑记录首行而丢失。邻源、邻行或仅栈帧中的同词不能借给本条标签；多行消息不借其中一行铸造标签证明。证明只覆盖历史来源代次中的拼写，不证明异常类别、业务角色或因果关系。JSON不能恢复私有见证，字段/来源坐标改动失权；旧凭证不等于当前文件仍未变化，当前源重验继续由已有catalog边界负责。超长行不保存字面量见证，原消息定位和诊断线索仍保留；没有新增模型JSON必填字段。

缺少已验证标签和消息时，已接受的栈帧仍经共享投影逐项进入ledger与claim binding，取Raw、Func、File/Line中现有的最完整支持。此类观察只表示工件中的栈支持，不继承错误类别、嵌套cause权限、header的路径/坐标/代次，也不自动证明每个结构化帧字段或当前源码。普通有消息/原词的错误仍保持原聚合，不另外重复投递帧事实。

**聚合事实证明资格（B1695）**：观察记录与聚合提示必须复用同一主张的源码准入资格。精确源码定义坐标证明该位置存在，并不证明模型据此提出的关系成员、顺序或跨组件连接；没有对应资格时，保留原聚合、坐标与解释，但不将整份聚合标为独立已证。系统核验的关系/源码库存标记仍优先，真实返回值、赋值及原生 Trace 观测继续走各自证据通道。显式运行时/外部引用可保留既有主答案支持许可，但该许可不等于整份模型聚合及解释获独立证明；不得把两个权限一概合并。

**计算值与解释权限（HMC §281）**：显式命令派生聚合保留原值、单位文本、来源、成员和主答案展示义务，但它的模型标签不继承命令执行的事实权限。共享资格同时作用于所有来源分支、观察账本、成文和语义审查；模型计算标签统一为建议性解释，引用操作数的真实源码位置也不能证明计算后的物理关系。`ValueOnlySupport`/`reported_command_value` 仅区分报告的数值与解释，并不证明命令执行或算术正确；实际工具见证仍需独立核对。原生命令、Trace 因果投影、受信关系、自动补齐不降权；合法条件估算仍可说明前提后使用。仅因计数问题推断出的命令来源，不影响独立已有源码证明。

新模型 `aggregate_facts` 在归一化/合并前剥离四个系统保留的关系、库存、排除/降权来源标记，并以已有软修复说明披露；这不是拒绝答案或扫描正文关键词。原值与引用保留，真正系统核验的标记由后续确定性生产者生成；恢复刷新和无新聚合的重复收尾不得清除已接纳的系统状态。

**物理工件身份与主张证明分离**：模型聚合中的scope/path及producer说明不铸造物理输入或派生文件归属，源码成员已独立证明也不授这种身份。ledger在事实去重前保存直接查询的来源快照；跨工件端点与派生文件归属共用该快照，避免合并后主张权威升级误丢真实来源。空快照表示已知无直接来源，只有旧账本缺字段才沿既有直接观察规则兼容。快照是全运行身份目录，窗口裁剪记录不等于删除工件身份，也不恢复窗外计量、宣称共享时钟或扩张因果资格。该字段由系统产生，无新增模型填写义务。

**成员见证与展示所有权（B1700）**：普通源码成员集合的生产资格同时需要精确身份和已观察坐标；仅有一个真实源码位置，不证明模型在旁边写出的任意成员。资格上下文保留当前作用域内的已接受证据及原生库存的逐成员 observed 见证，在展示裁剪前建立瞬时快照，不为模型聚合或持久 JSON 铸权威票据。外部主项资格不能借给系统源码表或符号补齐；源码不足时仍保模型候选、说明和位置。请求的 files/sites 输出类型与证明资格分开，不能因未证而新增不适用的符号提交债务。正文反引号匹配仅辅助修复模型已有引用，不为未绑定条目创造引用；精确结构化 evidence/row ID 的正常引用绑定独立保留。

**源码注释引用范围（B1698）**：自动配对的职责说明保留既有摘要、发现规则和证据资格；共享提取器额外返回实际注释起止行。只有该区间每行都存在于真实读取记录，才携带完整原文和范围；缺行、未闭合不得根据摘要推造完整引用。已可引用的 `line_range` 在证据到引用转换中保持范围，单行及 section 原有处理不变，不覆盖模型已有引用。点/范围的引用池复用遵守下述 B1694 范围身份，不以同一起始行替代模型选择的范围。

**同位置独立声明与修订（B1694）**：agent 全量/增量、Mutable 及 emit 去重/修订反馈/本轮操作归属查找共用 `EvidenceMatchIndex`。完整 `EvidenceStableMergeKey` 优先；源码坐标及 token 只构成候选桶，跨 ID 必须 typed claim 兼容且唯一才可修订，定义、不同返回值及不同关系不得因同坐标互相覆盖。已知来源/权威、owner、条件、selector 身份冲突分别保留；不从摘要猜身份。合法元数据回填与既有窄范围端点补齐继续成立，等 grounding 的稀疏旧版本重放不得撤销已补齐端点。更新槽位后清理旧索引，歧义不擅自选一个兄弟记录。稳定 ID/修订键格式、答案及引用所有权不变。

**引用范围身份（B1694）**：full/patch 引用池传输共用有效起止范围及 scope/限定字段判据；空 scope、line 和 line_range 仅在有效区间相等时兼容。精确路径优先，已有精确文件但范围不同不得借同名文件补齐；旧别名只有唯一来源才可复用。模型显式选择的 evidence_ids 先绑定并在全部修补后复核，既有池项、quote、scope 和索引不覆盖。模型旧 citation_ref 只有与已接地证据范围一致时才可转换为稳定 ID，重叠或同起始行不够。模型声明的整池替换仍走原严格等价合同；一般坐标对齐、候选推导和源码资格不因本规则放宽。

**AnswerSupportPlan**（按 question family 编译的 support lane 合同）：
- `SupportLaneObservedArtifact`：log/perf 观察到的事实（**不是**当前代码 mechanism）
- `SupportLanePrincipalEvidence`：config / role lookup / enumeration / architecture / comparison / generic 等普通题型的主线证据；由 facet source candidates 筛选，不从 raw evidence pool 随机捞上下文
- `SupportLaneCurrentCodePath`：当前 grounded code 的主调用 / 路径链
- `SupportLaneNearestMechanism`：最近的 guard / assignment / return（解释失败路径）
- `SupportLaneUncertaintyBound`：drift / proof-boundary caveat
- `SupportLaneCurrentVerdict`：仅供 `decision` verdict block 跨 historical observation / current verification / boundary evidence 做综合判定；不会放宽 observation/path lane 对普通 `ordered_list` / `diagram` 的边界

每 lane 是 `[]AnswerSupportEntry{Text, Detail, Location, ClaimForm, MemberSurface}`，并带 `AllowedBlocks[]`。finalizer 的 prompt builder 渲染时带显式指引——"这条 lane 只能描述 X / 只能进入这些 block kind"——强制把"日志观察到的事"、"当前代码 mechanism"、"主线枚举/配置/比较证据"严格分开。`MemberSurface` 是主答案成员的 typed 可见形态：`symbol_like` 继续走符号/定义校验，`display_label` 允许 import path、config role、route/macro/table label 这类非符号标签，`source_location` 明确表示 file/path/line 本身就是主项。它由 `ClaimForm` + peer set 的 source/endpoint 分布推导（例如多个 source 指向同一个 import endpoint → source path 是主项；一个 source 指向多个 endpoint → endpoint label 是主项），不读问题原文关键词。否则会发生"observed frame F 是当前代码里 X 的调用点"这种漂移到当前 code 的假断言（log 是旧 build，源码已经 drift），或把 search hint / helper name 强塞成主答案。

`validateLaneBlockKindCompliance` 把 `AllowedBlocks[]` 从 prompt 提示升级为 hard validator：principal block 如果引用的 citation 全部来自某条 lane，而 block.kind 不在该 lane 的 AllowedBlocks 中，`emit_answer_document` 会被拒收。这样 root-cause / call-chain / config-precedence / role-lookup / enumeration / architecture / comparison / generic 都复用同一套 principal-vs-context 边界，不靠每个 case 在 prompt 里补丁。`architecture` 的 principal lane 同时允许 `section` 与 `ordered_list`：静态层/组件用 section，探索期已经结构化出的 pipeline / dispatch / handoff 步骤可以继续用 ordered_list 下传，不会被 hard gate 压成 prose。

**architecture narrative boundary**：`IsArchitectureNarrativeExplanation` 是架构/逻辑视图/图示题的 typed safety net。当 `Intent=explain`、`Scenario=architecture_explain`，并且有 `DiagramHint` / 多 `SubTopics` / cross-component / complex 等结构信号时，组件名只作为关系叙事的 search hint，不自动变成 enumeration principal members。只有 `EnumerationBoundary` / `CompletenessObligation` / buckets 等显式结构义务存在时，架构题才切回枚举/比较 member slate。这条边界同时被 R1 amplifier、R3 MustInclude pinning、`ResolveQuestionFamily` 复用，避免 "逻辑视图 + 时序图" 这类题被误编译成 bounded enumeration 后反复要求 typed handoff。

**有限工件测量的名称规划边界**：analyzer先核对当前`TraceMaterial`代次/预览与唯一物理来源，再把进程内`PlanningFacts`传给纯amplifier；有界预览不等于多个来源。只有runtime-only、非因果/关系的`bounded_fact_set`、单明确窗或完整工件范围，且没有显式SubTopics/buckets/required比较或因果维度，才不让R2按共同前后缀派生额外调查单元。实体仍是搜索提示，所需答案维度和成员表义务不删。转换/bundle、缺凭据、多来源、多窗、混合源码及独立比较维持原规划；该事实不经模型JSON授权、不授证据或调查完成。真正的查询结果、显式完成声明和未完成主题检查仍走原流程，查询失败/取消/局部结果本身不会自动完成任务。

**typed comparison bucket safety net**：当 analyzer 漏发 `buckets[]`，但它自己已经结构化出 `IsCrossComponent=true`、≥2 个 sub-topic、以及 ≥2 个高置信 `RequiredFileHints`，并且这些文件标签逐字出现在当前 `RawRequest`，`QuestionStructure()` 会把这些文件标签编译成 comparison buckets。这个 safety net 不扫描“compare/对比”等原文关键词，RawRequest 只用于和 `NormalizeBuckets` 一样的精确 provenance 校验。目的不是补答案，而是保住用户的两侧/多侧分区，避免 comparison 问题退化成 enumeration 后把 return/assignment 等支撑证据误当成 principal member。

**principal handoff preflight**：`emit_investigation_complete` 在 `resolved` 收尾前会重新编译 `AnswerSemanticView → AnswerSurfacePlan → AnswerSupportPlan`。对于 config-precedence / role-lookup / enumeration / architecture 这类主答案必须落在 typed principal lane 的 family，如果 facet binding 后 `PrincipalSupportEvidenceItemsForFamily` 仍为 0，就软降级本次 completion，并要求 explorer 留在已读主线锚点上补 `emit_evidence`。这条门只读 typed family、facet source candidate、ClaimForm、MemberSurface、aggregate_facts 等精确信号；不会从 raw `read_file` / `repo_map` / closure prose 自动合成答案。若答案本身是模型通过 `aggregate_facts` 提交的 verified count / scalar / `member_set`，则 aggregate lane 是合法 handoff，不触发 principal lane 门。

**exhaustive member-set preflight**：`RequiresExhaustiveEnumerationMemberSetHandoff` 是闭集主项枚举的 typed predicate。它消费 `Intent`、`Predicates`、`QuestionStructure`、`AnalyzerHints.Kind` 等结构信号，识别 completeness / declared-count / bounded category enumeration，不扫描 raw request 关键词。当该 predicate 为真且 family 是 enumeration，explorer 的 Turn A readiness、S1 soft-stop fallback、`emit_investigation_complete` preflight 都不能绕过模型结构化 handoff：`resolved` completion 必须在 `aggregate_facts` 里提交 `kind=member_set`、`value=len(members)`、`members=[...]` 的完整主项集合。finalizer 的 `emit_answer_document` pre-check 还会确认已接受的 member_set 每个成员都进入可见答案。系统只校验模型 emit 的结构自洽和可见性，不从 raw 工具输出 / thinking / closure prose 补答案。

**relation member-set contract**：`RequiresRelationMemberSetHandoff` 是关系型 set/count/enumerate 问题的 typed contract。它只消费 `Predicates.IsRelationalLookup` 以及 set/count/enumerate 结构信号，显式跳过 scalar role lookup 和机制型 architecture explanation，不扫描 raw request 关键词。当它触发时，explorer 不能用"机制解释已经清楚"直接 `resolved`，必须在 `aggregate_facts.member_set` 中提交 qualifying members；finalizer 再从同一 principal member_set 开始回答，随后解释 relation evidence。若 relation member_set 有多个成员，`emit_answer_document` pre-check 要求 list/table rows 先显式展示成员，避免又退回一段泛泛架构说明。

**enumeration single-member backbone**：普通机制/调用链的 evidence fallback 仍要求 3 个同文件锚点，避免孤立 helper 膨胀成主链；但枚举题的合法集合可以只有 1 个成员。因此 `BuildAnswerSurfacePlan` 会在 `FacetCoverage` 之后，从 facet-bound `FacetEnumerationItem` principal evidence 生成 `StepBackbone`，即使只有一个 model-authored member。这样下游 prompt / finalizer 能复用探索期已经 emit 的主项，而不是退回 raw 工具输出或被 helper 名称填充。

#### Structured Aggregate Facts — 探索期聚合结构的 typed handoff

`AnswerAggregateFact` 是 explorer → finalizer 的结构化聚合通道。它解决的是"探索阶段已经算清楚了唯一文件集合、跨维度分组、bucket 统计，但信息在 closure prose / retry 中被压扁或写错"的问题。

| 字段 | 含义 |
|---|---|
| `kind` | 闭枚举：`total_count` / `unique_count` / `grouped_count` / `bucket_count` / `excluded_count` / `scalar_value` / `member_set` |
| `label` / `value` / `unit` | 用户可读名称、精确保留值、单位；count kind 的 `value` 必须是非负整数字符串，单位放 `unit` |
| `dimensions[]` | typed 轴，如 `scope=production`、`syntax=struct_literal`、`bucket=runtime`、`language=ArkTS` |
| `members[]` | 精确成员集合，例如 enum/type names、`file:line` 位点或 distinct file paths；给了 members 就表示完整集合，不是 sample；`member_set` 必须带完整 members |
| `excluded[]` | 被排除候选集合，供 `excluded_count` 或边界说明使用 |
| `support_refs[]` | 模型声明的支撑来源标签，如 `tool:exec_command:grep_wc_l:4` |

`emit_investigation_complete` 对 `aggregate_facts` 做纯结构校验：kind 闭枚举、role 闭枚举、长度上限、去重、count / member-set value 数字化、`len(members)==value` / `len(excluded)==value` 的自洽校验；当 `total_count` / `grouped_count` / `bucket_count` 的 members 是跨文件 `file:line` 集合时，必须同时提交匹配的 `unique_count` 文件集合 fact。系统不从 raw evidence 合成答案值，只验证模型自己 emit 的 typed facts 自洽，然后把通过的 facts 存进 Mutable stable projection。

finalizer 看到 `## Structured Aggregate Facts` 后只做保真消费：保留 principal `value`，用 role=`principal_answer` 的 `members` 生成用户要求的文件/行号/成员列表；`supporting_coverage` / `audit_ledger` 行只辅助选择证据和诊断，不强迫进入用户可见主答案。如果 principal member 是 `file.ext:line` 并渲染成 list/table item，必须创建或复用匹配 citation 并设置 `citation_ref`。`emit_answer_document` 的 pre-emit hard gate 会检查 model-authored principal `scalar_value` 是否出现在可见答案块 / item 表面，也会把有效 principal `member_set` 视为答案主项：所有成员必须可见，绑定到该 member_set 的显式 count claim 必须等于 `len(members)`。这条 cardinality gate 只在 block title/text 与 fact label/member surface 精确绑定，或唯一 principal set 的 scalar block 上比较整数；源码行号、路径数字、引用编号不会变成集合数量。缺失或冲突会在同一 tool turn 要求 finalizer 重发，而不是由系统从 thinking 或 closure prose 补答案。这条规则把"scalar 数字/字面值"和"源位置列表"分开：count 本身可以来自命令级测量，源位置成员仍必须按普通 repo citation 落地。

### 5.11 EvidenceClosure — 跨阶段状态总线

> *像项目部门的共享白板：白板上写"今天读过哪些文件 / 扫过哪些文件 / 引用的有哪些 / 待读的有哪些 / 哪些 finding 没核实"——每个字段都有谁负责写、谁负责读，写完不读 / 读了没人写都会被结构性测试抓出来。*

`internal/types/evidence_closure.go` 是跨 stage 共享的证据闭环。每字段都至少有一个 production consumer（结构性测试 `TestEvidenceClosureAllFieldsHaveConsumer` 锁死）：

| 字段 | Producer | Consumer |
|---|---|---|
| `readSet` | explorer.SetReadSet | I1/I2/I3/I4 全读 |
| `scannedSet` | explorer Phase 0 SetScannedSet | chain_promotion PendingRead 过滤 + preComplete 分段渲染 + runForcedReads advisory |
| `citedRefs` | `emit_answer_document.RecordCitation` | I4 CitedRefsHash 第 4 维 fingerprint |
| `pendingReads` | chain_promotion + A1 bridge（grounder → PendingReads 镜像） | I3 check + runForcedReads |
| `unverifiedFinds` | analyzer findings_validator.Validate | builder "## Unverified Analyzer Findings" + preComplete check + AddRepair(RepairExpandSearch) |
| `subjectMatches` | rankChainsBySubject.SetSubjectMatch | preComplete SubjectMatch<0.4 check + Subject Match Summary prompt 段 |
| `fingerprints` | detectStallAndAct.Append | detectStallAndAct 4 维比较 |
| `repairs` | 5 种 producer | ConsumeRepairs → renderWindowHint |
| `stats` | 各 enforcer Bump | emitCGECSummary 任务末尾摘要 |

### 5.12 CGEC — 4 条不变量

> *像图书馆的"借书必还"规则：(I1) 任何被引用的页码都必须真在馆藏目录里；(I2) 写论文时引用的页码必须是借过的书的页码（不能引用没借过的）；(I3) 声称"调查完成"前要确保引用集自洽；(I4) 重试若什么都没新读、没新引、没改过，就是死循环——强制读 N 个待读页或者降级"我已尽力但确实不全"。这四条规则配 5 种"修复指令"卡片，每张卡告诉系统下一步该做什么。*

CGEC（Citation-Grounded Evidence Closure）跨阶段的证据闭环契约。4 条不变量配 5 种 RepairKind：

| # | 不变量 | Enforcer | 违反后做什么 |
|---|---|---|---|
| **I1** | 所有 prompt 中 surface 的 `file:line` ⊆ ReadSet | explorer applyChainPromotion / Type Hierarchy filter / findings_validator | chain anchor ∉ ReadSet → 不渲染 prompt + anchor file 进 PendingReads；analyzer 幻觉 path/symbol → UnverifiedFindings 段渲染 `~~text~~ ⚠️[未验证]` |
| **I2** | 所有 emit_*-接受的 citation ⊆ ReadSet | emit_answer_document 白名单 + pre-finalize dry-run（simulateCitationGrounding） | dry-run 在调真 grounder 前预检；全 miss 直接 reject tool call；grounder 本身 drop citation + RepairDirective{RepairReadFile} 进 Repairs + A1 bridge 镜像到 PendingReads |
| **I3** | `emit_investigation_complete` ⇒ 模拟 contract.Check 能过 | preCompleteContractCheck 6 条 a-f | (a) PendingReads 非空 downgrade + 按 ScannedSet 分段渲染 Forced Read List vs Suspicious Anchors；(b) citation 预检；(c) MinCit 短缺 → emit RepairExpandSearch；(d) subject×view mismatch → RepairSwapView；(e) evidence.Source 落 unverifiedFinds.Path → downgrade + RepairExpandSearch；(f) 所有 chain SubjectMatch<0.4 → RepairRebindSubject |
| **I4** | retry 间至少 (ReadSet, Evidence, ChainTerm, CitedRefs) 四维之一单调进步 | detectStallAndAct + runForcedReads（pre/post-dispatch 两处） | soft stall（默认 2）→ runForcedReads 框架代读 ≤N 个 PendingReads（单轮上限 `cgec_forced_reads_per_round=3`）+ emit RepairExpandSearch；hard stall（默认 3）→ SetInvestigationComplete + RepairForceCompleteDowngrade |

5 种 RepairKind 每种都有 ≥1 producer 和 1 consumer（结构性测试锁死）：

| Kind | 触发 | 渲染段 |
|---|---|---|
| `RepairReadFile` | grounder I2 + chain_promotion I1 + pre-finalize dry-run | "## Forced Read List" + Lazy Auto-Read |
| `RepairExpandSearch` | Phase 0 broaden 耗尽 + stall 时 ReadSet 饱和 + preComplete 低 MinCit + findings_validator 未验证 | "## Search Coverage Gap" |
| `RepairSwapView` | emit_answer_document view mismatch + preComplete subject/view mismatch | "## View Reconcile"（跨 explore→extract→finalize 持久） |
| `RepairRebindSubject` | rankChainsBySubject bestMatch<0.4 + preComplete SubjectMatch<0.4 | "## Subject Constraint" |
| `RepairForceCompleteDowngrade` | detectStallAndAct hard stall | "## Force-Complete Downgrade" + SetInvestigationComplete |

所有 enforcer fire log 统一前缀 `[CGEC] ...`，一次 grep 看全。

### 5.13 Citation 反伪三层防御

防止 LLM 伪造 cite 过关：

| # | 位置 | 行为 |
|---|---|---|
| 1 | `emit_investigation_complete.Execute` | Mutable 缓冲已有 ≥1 条 grounded/recovered 证据时，`absence_justification` 参数直接 reject——关掉 finalize citation floor 豁免 |
| 2 | `ground.GroundCitation` Tier 2 | 要求 line 落在某 symbol 的 [Line - docRadius, EndLine] 或 prologue [1, firstSymbolLine - docRadius]。两 symbol 间的 dead zone 被 reject |
| 3 | `emit_answer_document.buildEmitAnswerDocumentCitations` Tier 1 peer 规则 | pool 里全是 Tier 2-only 且至少一条 quote 被清（fabricated）→ 全部 quote-cleared citation 整批 drop |

`Citation.Quote` 是 optional 预览，超过 `citation_quote_max_chars`（默认 500）静默截到 UTF-8 边界，file/line 始终保留。Prose-smuggling 防御由 `ground.GroundCitation` 的 `QuoteMatched` token 匹配兜底（quote token 与源码行 ±2 邻域无重合 → quote 清空，走 quoteCleared）。这条 cap 因此是纯渲染预览宽度，不是正确性门。

### 5.14 emit_evidence 的 graceful-degrade

三条规则降低单条参数错误的整批 reject：

1. **`line_end < line_start` 自动 swap**：保留并附 "AUTO-SWAPPED; double-check" 提示
2. **Sparse per-item reject**（<50% 失败率）：单条 validation error 跳过该 item 保留多数，reject 的 index + 原因写进 Summary
3. **Majority reject**（≥50% 失败率）：整批失败，所有原因列在错误信息里


---

## 6. AnswerDocument 结构化答案

> **这一章解决"答案怎么从 LLM 自由文本变成机器可校验、可渲染、可重试的结构"。**

### 6.1 设计动机

> *像申请专利：发明人不能用一段抒情散文描述发明，必须按"权利要求 1 / 2 / 3"、"附图 1 / 2"、"实施例"这种结构化模板填表。审查员看模板字段就能机械判定"权利要求 1 范围太宽不予授权"，不用解读散文。AnswerDocumentV2 就是答案的"专利申请书"——LLM 必须把内容填进 typed block 槽里，每个槽什么 kind、必填项是什么都被 schema 锁定。*

如果让 LLM 直接产 markdown 答案，contract check 只能读 prose——回退到关键词匹配、prose 解析、heuristic 分类。每次 retry LLM 微改字面就可能让 validator 误判通过或误拒。codrax 的解法是：**LLM 的最终输出是一份 typed `AnswerDocumentV2`**——一组 typed `Block` + 一份 typed `Citation` 池 + 几个文档级元数据字段。validator / renderer 只读 typed enum 和精确字符串匹配，不读 prose 不做 fuzzy 匹配。

### 6.2 三种载体语义：carrier / mutation / patch

> *像编辑长文章：carrier 是"当前定稿"；mutation 是"改动指令"——可以是"整篇推倒重写"（replace_all）也可以是"第 3 段保留、第 5 段替换、末尾加一段、删第 7 段"（partial）。partial 是为了避免 retry 时 LLM 把第 3 段那些精心标注的字段（claim_uses / facet_ids 等）顺手丢了——系统结构性 byte-identical 复制保留段。*

| 角色 | 类型 | 责任 |
|---|---|---|
| 唯一载体 | `AnswerDocumentV2{DocumentModel, Blocks[], Citations[], ExactResolution, MissingRequestedRoles, Caveats, Snippets}` | 答案的内存表示 |
| 唯一写入协议 | `AnswerDocumentMutation{Kind, Replace, Patch}`（Kind=replace_all 或 partial） | 唯一改动语义 |
| 唯一写入闭环 | `tool.ApplyAndPersistMutation` | 唯一写入入口 |
| 唯一 setter | `MutableState.SetAnswerDocumentV2WithMutation` | 唯一 mutation 在 Mutable 上的回响 |

**全量发射（emit_answer_document）**：LLM 一次性写完整文档 → 包成 `NewReplaceAllMutation(doc)` → ApplyAndPersistMutation。

**增量补丁（emit_answer_document_patch）**：LLM 在 retry 时声明：哪些 block 保留 byte-identical、哪些替换、哪些追加、哪些删除 → 包成 `NewPartialMutation(patch)` → 通过 `ApplyAnswerDocumentV2Patch(prev, patch)` 合并。**保留语义是 typed 的**——LLM 用 `UnchangedBlockIDs[]` 列出要保留的 id，系统结构性 byte-identical 复制（包括 claim_uses / facet_ids / surface_role / edge_anchors / diagram payload 等所有 typed 注解）。这样修一次"diagram 节点漏了一条边" retry 不会顺手把其他 block 上费力构造好的 facet 标注弄丢。**事务基线单一**（colleague_merge_audit §40.17/§40.18/§40.45）：确定性 patch 归一化链 `normalizeAnswerDocumentPatchForBase` 按模型原始 JSON 位置对齐，只跑一次且先于任何原子图操作（`diagram_edge_edits` 等追加的系统物化块）；暂存/提交的每个基线都由 `buildAnswerDocumentPatchBase` 一个构造函数产出（回滚 = 不写基线；`NewPartialMutation` / `ApplyAnswerDocumentV2Patch` / `AnswerDocumentMutation` 字面量 / 对 mutation 值调用 `Apply` 四种拼法在 internal/ + cmd/ 全树只允许出现在登记站点）；重试局部代次状态（pending base + 关系修复租约）的写入者是一个封闭登记类——patch 工具经 `MutableState.StageAnswerDocumentPatchGeneration` 暂存一个代次（`stage`）、evaluator 经 `SetAnswerDiagramRelationRepairLease` 铸造/撤铸 typed 租约并在双载体间镜像（`install`/`mirror`）、全量 `emit_answer_document` 以 nil 显式回滚（`rollback`）；两字段的清理只在加锁成功尾声 `commitAcceptedAnswerDocumentLocked` 与任务重置 `ResetAnswerDocumentV2`（其余读者只拿克隆）；上述写入类由 `answer_document_retry_generation_setter_census_test.go` 在 internal/ + cmd/ 全树 census 钉死；租约 scope 校验是纯检查，持久层拒绝时租约保留供同一 failure_ref 重提。**结构拒绝一次报全（colleague_merge_audit §40.51 V2-4）**：`ApplyAnswerDocumentV2Patch` 的结构校验器 `collectPatchStructureViolations` 走完载荷每个独立臂（同一条目的门控违规只终止该条目：未知/空/系统块 id 跳过取值检查、`model_block_order` 与增删同用跳过排列检查、引用模式冲突跳过保留引用扫描），所有违规装进一个 typed 载体 `types.AnswerDocumentPatchStructureError{Violations:[{Op,Kind,BlockID,Field,Message}]}`（Op = 8 个 schema 字段名闭集，Kind = 14 值闭集 `AllAnswerDocumentPatchViolationKinds`），`Error()` 单违规字节等同历史串行文本、多违规经共享编号格式器 `types.NumberedViolationList`（上限 10 + 计数，与 EMITBURN-1 aggregate_facts 同一格式器）；tool 层修复 `answerDocumentPatchStructureRepair` 以 `errors.As` 取 typed Kind 查单源优先级表（三个历史 code 保留拼写，其余 Kind 走 `answer_doc_patch_structure_invalid`，Fields 取并集，Metadata `patch_violation_count`），不再按消息子串键控。同一纪律覆盖执行器内兄弟校验器（field/receipt 分支投影、本地租约整块变更、split 伴生处置、replace/add 块归一化、合并文档不变式、receipt 绑定、eic 装饰器对齐）与全量 emit 的 blocks[] 归一化循环；`emit_validator_list_discipline_census_test.go` 在四个 emit 执行器文件 + 归一化/运行时文件及其按调用数据流触达的 internal/types 校验器上识别「循环内首个违规即返回」的函数，未登记即红、登记为 `serial_with_collector` 者须有 collector[0]==serial 的 parity pin、无法识别的返回形 fail-loud。

`emit_answer_document.Execute` 内：

1. **V1 字段检测**：扫 raw JSON 里的 retired top-level 字段（shape / steps / symbols / value / boolean / summary）；混合 V1+V2 payload 直接 reject
2. **Flat-mode 容错**：嵌套 array 被 LLM 误编码为 JSON string（`"[{...}]"`）时，`repairBlocksAsString` / `repairNestedArraysAsString` 透明再编码并 WARN
3. **Typed 归一**：每个 raw block 过 `NormalizeEmitAnswerBlock`，校验 kind / diagram payload / citations / claim_uses / edge_anchors / facet_ids。**归一化只校验/再安置/拒绝，永不改写模型 typed 锚**（colleague_merge_audit §40.57）：`edge_anchors` 逐字透传，端点/identity/relation_kind 一律不动；类图 UML 方向与 sibling 锚反向（`Base <|.. Impl` 配 `Base -> Impl` 锚）由 diagram 证据门以精确子形 `typed_anchor_reversed_against_visible_edge`（同一无序端点对正文恰好可见一次且方向相反）拒绝并教学"对齐"（交换锚端点或反转箭头，不删图），修复租约对该 issue 只发布 `stale_anchor/[remove]`（replace 的隐藏元组不可变且会追加正文行，无法表达交换）；`answer_block_normalize_anchor_census_test.go` 钉死归一化器对锚的零改写，`diagram_relation_issue_vocabulary_census_test.go` 钉死 producer issue 词表与租约决策的双向闭合。
4. 包成 mutation，调 `ApplyAndPersistMutation`：
   - `mutation.Apply(prev)` 得到 merged doc
   - `runContractCheck(ctx, mutation)` 跑 validator 套件
   - 写到 `Mutable.SetAnswerDocumentV2FromMutation`
   - ToolResult 返回 telemetry（block 数 / violation 数）

### 6.3 Block kinds — 9 种典型答案块

> *像写文章用不同段落工具：summary 是开头综述、section 是带小标题的子节、ordered_list 是步骤列表、scalar 是单值（"答案：42"）、decision 是是非判定（"是 / 否 + 理由"）、diagram 是配图、table 是对比表、caveat 是文末"注意事项"。每种都有自己专门的内容格式，下游渲染器看到 kind 就知道怎么排版。*

每个 block 至少有 `id`（LLM 指定的稳定标识，retry hint 引用它）+ `kind`，外加 kind-specific payload。可选字段：`title` / `facet_ids[]` / `surface_role`（principal 标记主线答案块）/ `claim_uses[]` / `edge_anchors[]`（diagram 边的 typed 锚点）。

| kind | payload | 用途 |
|---|---|---|
| `summary` | `text`（prose） | 开场段或解释体。多为整答的引子 |
| `section` | `title` + `text` + 可选 `items[]` | 子标题分块（per-bucket / per-layer / per-topic） |
| `ordered_list` | `items[]`（每项 `id` + `label` + `text` + 顶层 `citation_ref`） | 序敏感枚举（hop chain / 步骤 / 优先级层 / 有序成员） |
| `bullet_list` | 同上 | 序无关枚举（选项 / 同级成员） |
| `scalar` | `text`（字面值）+ 一元 `items[]`（`citation_ref`） | 单字面答案（count / 路径 / config 值） |
| `decision` | `text`（开头 yes/no/是/否 + rationale）+ 一元 `items[]` | 判决答案 |
| `table` | markdown 表 inside `text`，或 `columns[]` + `items[].cells[]`，或两列 `items[].label/text` 兜底；有原生测量供给时也可选独立的 `runtime_measurement` | 多列对比、原生测量 |
| `diagram` | `diagram{kind, language, body}` | 结构图（`diagram.kind` 是语义家族 flow/sequence/architecture/call_dag，`body` 是 mermaid 源码） |
| `caveat` | `title` + `text` | 范围声明 / 出口外提醒 / 不确定性 |

**核心原则**：scalar / decision 的字面值放在 `text` 里，citation 通过一元 `items=[{id, citation_ref:N}]` 锚——top-level 不存在 `value{}` / `boolean{}`（V2 不接受这些 V1 字段）。

普通结构化表只要使用`items[].cells[]`，必须提供非空`columns[]`，列名不得为空，每行列数必须一致；空单元格保留位置，不通过丢空值把下一列左移。完整Markdown表和旧label/text形态保持兼容，不猜列名或扫描正文内容。Emit/Patch共用同一短教学与精确结构校验。仅列形状错误、完整可寻址且无歧义的拒稿投影可供局部patch恢复，全部原行/其它块保留；继承的未修坏表仍拒绝。缺身份、重复ID、未保留恢复块或其它不完整结构不成为patch基稿。

**原生测量表（可选）**：`runtime_measurement:{observation_id,view}` 仅发布当前已接受原生供给的精确二元选择，不是全局必填。IO在途供给支持 `summary/members/timeline`，独立IO活动支持 `summary/distribution/timeline`，调度并发支持 `summary/members/distribution/timeline`；未注册predicate或交叉借用视图均不接纳。与同块的 text/items/columns/diagram/runtime_work_relation 互斥；模型在相邻块解释，系统提供数值、成员、单位、来源、查询范围、未知和省略说明。IO在途的配对总体用于并发/驻留/成员/时序，窗内发起次数另按有效发起端点统计；独立IO活动则按完整wire接纳的端点统计，不依赖配对成功。调度并发只计同来源已确认闭合状态区间，按同TID并集得到全窗均值、各线程数量持续时间及独立桶内峰值/均值；缺尾不补窗末，零贡献不证明系统空闲。三者不混为同一总体，也不授目标阻塞或根因资格。成文交接保留最多32组精确选择器与来源/范围名册；128行共享预览复用`AllocatePresentationRows`，先覆盖各来源/查询组及其视图，剩余预算优先摘要和可完整展示的小表，再公平补齐，取消独立每表4行上限。名册、预览省略分别披露，预览限制不影响系统绑定后的完整保留行；不重排或删减独立链上因果账。

**原生事件同源展示（HMC §236）**：有效 `event_search_inventory` 可发布 `members` 视图。`runtime_measurement.event_selection` 只选同一查询的 `row_ids`、`field_keys`，或以互斥的 `group_by` 对保留选集计数；不接受替换值、任意表达式、跨查询合并。已验证原生字段、源窗口、精确整数、未知/无效/缺失/省略及覆盖说明共用一次绑定，供可用的 summary/table/无边事实 diagram 渲染和 reviewer 复用。选择变化使旧绑定失效；保存恢复仍须当前供给重绑。分组不是完整查询总数（除非确实完整且未选子集），事件选择不授完整成员、配对、等待或根因权限；事实图不能替代必需关系图，也不能遮蔽后续普通图校验。新事件宽表默认不自动追加，避免与已选字段重复；既有事实自动补齐不变。交接以库存 `row_refs` 共用去重记录，选择器只给逐查询对应行 ID 和字段目录，不重复塞入整个 publication。普通量测仍 table-only，Trace 因果图与链上候选保持原合同。

事件提示中的原始publication与preflight归一化后的ledger使用只读精确桥：先验证原件，再窄重放既有编译器的事件库存，完整记录等值才供selector行ID与去重；保工具顺序、捕获身份、时钟、窗口和全部成员。无效原件对应显式空桥，不能通过撤回来源字段使其重新合格。此桥不修改ledger、不代替答案绑定、不新增因果权限；字段目录/相同范围说明仅显示一次，query仍精确引用所属目录与范围。

HMC §275 将所有受信 `Timeline` 的预览资格与 `DefaultPresentation` 输出意图分离：预算至少两行时保留整表首尾，再按生产顺序补前段，携原始零基行号；零/一行明确标为 `no_rows`/`first_retained_row`，不声称每个独立系列都已覆盖。IO在途和调度并发的紧凑时序共用同样的完整区间选择，仍受90字节主体/160字节整条note限制，不截断端点。128行预算中的重复预览仅在当前私有物理来源代次、完整查询坐标、整个原生publication（含其它视图、成员、单位、notes及省略）精确一致时共享；每个选择器及查询凭证仍独立。别名必须引用已实际写入的代表及导航，截断代表不授完整性；事件库存和采样专用人口规则保持原合同。此优化不改统计、自动展示或因果资格。

HMC §278 对普通原生量测的重复说明另做完整字符串导航：定义先于引用发布，scope/boundary引用仍绑定各自精确选择器。只共享完全相同的说明字节（含空串与空白），不以相同数值合并查询、原件、时间窗或总体；引用不替代实际完整性收据。原表Notes、保留行、最终绑定输出与独立采样/事件通道不变，单条说明亦须投递，避免旧首尾切片漏掉唯一说明。

调度并发的成员展示16条、深度档32条、时间桶32条，与既有16段精确时序上限相互独立；全部统计先于展示截断，完整成员数=展示+上限省略+端点见证不可用。成员保留物理来源行和实际端点，窗口内贡献另列；行选择仍能统计真实成员/线程数，但不推定连续时间分母。`bucket_ms`与IO活动共享精确十进制轴（默认100、正数限1..60000ms），保零贡献桶及短尾实宽。分位数按完整窗口持续时间累计，浮点比较处于舍入不确定范围时用十进制端点精确复核，不用容差抹去1ns差异，也不从展示桶峰值或成员名称反推总体。

CPU状态×频率同样注册`summary/distribution/timeline`，不支持`members`。在工具16项预览截断前，由已经完整校验的原生结果生成数值表：逐核已知/未知、状态码×频率组合、精确起止段/来源行；遵守查询原有64核/组/段上限并披露省略，不把预览页当全集。每核完整窗口、全核CPU-ms、频率kHz和未知分别说明；源idle码释义未核实时不猜状态。模型只选择当前observation_id/view，普通自定义表/解释仍由模型创作。负观察、来源/窗口/载荷冲突或过期供给不授绑定资格；该表不授线程执行或根因权威。

`RuntimeMeasurementPublication`核对成功原生查询、完整SourceRef、query/payload身份及精确ID/view，显式用户窗不能借外窗统计；未知连续窗的行查询独立披露。Emit与Patch绑定同一当前contract，私有`BoundTable`不进入模型/持久JSON。保存后恢复通过`RebindRuntimeAnswerReceipts`对测量和工作关系一起原子重绑：供给消失/换源/换窗不覆盖accepted稿，不回退旧字符串冒充当前证据。选择后渲染全部已保留的producer行，预览容量不成为计算总体；系统不重新计算值、不从正文修数字。当前测量表业务标签仍以producer英文为主，统一中英展示与精确说明去重按HMC-16.4/16.5留账，不冒称已覆盖该新载体。

**原生事实默认展示（HMC §220–221）**：已声明的运行时问题只要含required observed_value/member_set/count维度，生产者可标记唯一`DefaultPresentation`表；混合因果/关系/概览问题中的独立事实维度不因总体scope变化而消失，源码库存问题不适用。Emit/Patch复用同一当前contract补齐该表，精确ID+view去重；同一查询的summary不能替代逐条记录。系统只刷新私有`native_facts`标记块，不扫描或改写模型正文，模型解释、当前源码及因果义务独立保留。通用/进程量测成员表同列原始与选中区间，未知终点不延长；日志通过严格原生记录JSON、query/payload、逐源代次和coverage名册生成独立事实表，保NULL身份、原始时钟、解析失败、筛选/分页/省略。显式用户窗下，没有验证连续窗的表可被显式选择为补充，但不默认代替窗口事实；已知越窗表不进入该窗选择器。提示128行预览不是最终行数上限；成文显示查询已保留的完整行。该机制不是成员全集/时钟对齐/根因证明，也不解除混合问题中的关系和源码义务。

**原生展示归属（HMC §224）**：合格完整原生表可在块上选填`requested_dimension_indices`，显式承接当前已发布的required member_set展示维度；与精确`runtime_measurement`二元selector并列，不修改表中原值。同表可展示事件及逐行记录者等多个维度；自动表由对应模型selector替换，不能重复复制行。schema、交接名册、Emit/Patch、恢复及post-emit提示共用当前资格，源码归属维度、无效scope、部分/失败/截断/错窗或弱表不获得该资格。显式索引块不再同时抵扣旧facet数量，同一表的legacy副本也不抵扣另一维度。此为展示归属，不改变原有`CoversMemberSet`、调查完成或因果权限。日志默认重叠表仅在来源/代次、物理记录身份、完整字段、筛选及健康覆盖精确一致时抑制严格子表；全部选择器和原始结果仍保留，显式选择可显示子表，不合并统计、不按相似文字去重。

运行时源码清单的适用性不能仅由`allow`许可与无原文锚定的通用源码范围互相证明。共享适用性查询在局部策略副本上排除这种循环依据，保留精确源码目标、真实文件、独立声明及锚定范围；不修改原权限、路由义务或证据。源码清单确实适用时，原生事件展示仍不能代替它。

**双侧量测（HMC-10.1子能力）**：`trace_query(comparison:{baseline:{source,path,view,...},current:{...}})`复用各侧原查询和默认二进制准备，只接受已注册原生量测视图且不混外层单侧参数。逐侧保请求、来源代次、实际窗、单位/分母/覆盖和available/failed/cancelled/not_requested/unavailable/stale状态；设备/负载无见证保持未知。成功侧原表及ID不重铸，独立状态表映射角色；不计算差值、不按名称合并、不授共同时间轴/可比性/因果。完整JSON供审计，运行内私有收据由消费方当前轮次及逐侧材料重验；Fork/Merge、memo或持久JSON不能恢复旧轮权威。

HMC §224在`runtime_artifact_scope_profile`增加可选`comparison:{baseline:{path,time_start,time_end,source_quote},current:{...}}`，仅用于原问题已明确两原件各自窗口的独立取数；它替代模型提交的 pooled windows，归一化后仍保旧窗口消费者。真实准备在分类后执行，冻结精确两原路径而不发现父目录；单侧失败保原始错误和健康侧，无独立声明、额外输入、单附件及依赖bundle的旧原子边界不放宽，全局取消仍停止、全坏仍失败。缺失源保状态而不是从候选列表消失。原件匹配复用当前私有材料及代次，支持路径别名但不把派生文件或换代原件当原始来源；单/双侧出版逐源核对当前请求窗，不能借另一侧窗口。入口导航通过绑定当前generation/objective的单次staging跨过读调度器既有初始化，既不携事实/查询凭证，也不改变L1主体；新请求、旧fork、再次reset及Run退出均不能复活未消费的旧状态。非显式窗的独立声明、完整比较分析和其余二进制边界仍按任务清单验收，不因有工具层partial结果就声称全部完成。

合法的逐源comparison本身是精确取数意图，不以`current_source_mode=exclude`或`external_only`为前提；nil/default/allow策略同样执行独立准备，且原源码策略保持原值。没有合法comparison的旧入口仍执行原策略判断；路径形状、文件数或源码许可不能单独授权准备。

无窗comparison保留两侧身份、未知范围和各自执行状态；仅一侧有窗时另一侧不借用。共同修饰的单窗复用外层`time_start/time_end/source_quote`，两侧仅保自己的原件/path quote，不能与侧内端点或`time_windows`混用。`EffectiveComparisonWindow`统一提供按原件投影的展示/查询补窗/量测范围与状态身份；毫秒沿原literal binder归一为秒，不复制成伪造的侧内原文。共同数字窗不授时钟对齐、设备/业务负载可比或因果权限。

单侧与双侧查询交接按完整publication去重（完整来源、全部视图及私有覆盖范围均须一致），任何同ID冲突整份拒选，不保留恰好相同的兄弟表来冒充已解决冲突。双侧私有覆盖在当前来源/轮次验证后复制给消费者，再应用与单侧相同的来源资格；JSON不能恢复权限。若comparison子查询命中未携当前读取凭证的纯结果memo，只在调用局部跳过memo重读该侧一次，不修改共享工具、不给缓存值补造凭证。

进程原始量测注册`summary/members/timeline`，不提供未获协议的分布聚合。summary按来源、真实进程/filter及原始类型整理保留观测序列，members保精确原值/起点/dur，timeline另列窗口交集；三表共同保留完整行、省略与未知说明。源值可能并非字节或内存存量，不计算通用增长/累计，也不把指标名称当协议。工具发布64KiB有界表时只删完整记录，三表保持一致，完整query载荷不变；不附成员全集完成凭证，不代替因果链或线程执行证明。

### 6.4 AnswerSemanticView — 把问题家族编译成"答案合同"

成员集的显示别名与身份去重分离：未知括号限定、大小写、完整来源坐标及opaque来源引用不能仅因同一短名而合并。跨拼写合并要求两侧精确来源坐标与限定信息一致，并保留最具体名称，短别名不能桥接两个不同全名；有inline坐标和独立来源代次时两轴都保留。规范化、fact身份与跨completion成员合并采用同一原则，引用/备注/数量对齐且重复归一化幂等。缺证据不再通过删限定词变成裸符号来放行；已有grounded evidence仍能正常补全显示路径，展示匹配本身不铸实体身份。

运行时工作关系的请求由 `RuntimeWorkRelationRequested` 统一读取 typed profile 或 active required展示维度，Agent/Bus/schema/教学不得各认一套。有精确业务工作行时保留模型自选的 `runtime_work_relation` 回执及原证据上限；无候选时schema不发布回执，模型可用可见principal `caveat`＋`runtime_work_relation/uncertainty_boundary` facets说明缺证。该形只承载展示边界，不生成观测或因果结论，不把调度/IO状态变成业务工作，也不否定已有链上证据。初稿、覆盖提示和维度位置识别共享此供给分支；系统不从正文判断是否确实缺证或替模型编写说明。

> *像考研政治的答题模板：问"分析 X 现象"→ 模板规定"必须有：(1) 现象描述 (2) 原因分析 (3) 对策 (4) 总结"，问"列出 X 的特征"→ 模板规定"必须有：(1) 引言 (2) 5 条特征列表 + 每条引用资料"。view 就是按问题家族（QuestionFamily）匹配出的"该题的答题骨架"，规定哪些 block 必填、各自配多少 facet。*

`AnswerSemanticView`（`internal/types/answer_semantic_view.go`）是连接 analyzer 与下游 prompt / validator / renderer 的 typed bridge。它显式声明**这次 dispatch 的答案必须包含什么、blocks 怎么排**。

字段（节选）：
- `Family`：8 种 `QuestionFamily` enum——`QFRootCauseTrace` / `QFConfigPrecedence` / `QFRoleLookup` / `QFCallChain` / `QFEnumeration` / `QFArchitecture` / `QFComparison` / `QFGeneric`。由 `ResolveQuestionFamily` 从 typed 信号推导（Intent / Scenario / SemanticPredicates / SubTopics / Buckets），不读关键词。
- `RequiredBlocks[] BlockRequirement`：Kind / MinCount / MaxCount(0=不限) / Required / FacetIDs / ClaimForms / Rationale（LLM-natural prose）
- `OptionalBlocks[]`：可选块（增加丰富度）
- `DiagramPlan`：family 期望 diagram 时载明（Required / Kind / RequireStructuralEdge / NodeFacets / EdgeFacets / 显式 EdgeRelations 数组）
- `ExactResolution`：精确解析 status=resolved/absent/unknown 合同
- `MissingRequestedRoles`：config-precedence absent 答案的用户请求层（CLI / config / env / runtime）零 grounded coverage 列表，渲染时显式打"该层未找到"
- `SummaryMode`：风格提示（普通 vs drift-bounded root-cause）
- `UncertaintyRules[]`：(trigger facet) → (expected block kind) → (repair prose) 三元组
- `RichnessCandidates`：optional facet 列表（提升完整度的扩展项）

**编译入口**：`BuildAnswerSemanticView(ir, plan)` 按 Family 分派到 8 个 family-specific compile_<family>.go：

| Family | RequiredBlocks | OptionalBlocks | Diagram |
|---|---|---|---|
| QFRootCauseTrace | 1 summary（结论 + 失败位置）+ ≥1 ordered_list（cause chain，从内层 frame 向外） | sequence diagram（chain ≥3 跳）/ caveat（drift） | optional |
| QFRoleLookup | 1 summary（subject + 角色）+ 1 scalar（字面 + file:line） | section / caveat | — |
| QFConfigPrecedence | 1 summary + ≥1 scalar 或 table（终值或层级网格） | ordered_list / caveat | — |
| QFCallChain | 1 summary + ≥1 ordered_list（已证关系段；另有成员清单要求时保留独立清单） | caveat / 有助理解的 diagram | 仅当前用户明确要求图时 required |
| QFEnumeration | 1 summary + ≥1 ordered_list / table / bullet_list（枚举，MaxCount=0） | section（buckets）/ caveat | — |
| QFArchitecture | 1 summary + ≥1 section（每组件层） | bullet_list / ordered_list（pipeline / handoff）/ diagram（用户要求或证据强支撑）/ caveat | optional |
| QFComparison | 1 summary（命名所有 bucket）+ 恰 N 个 section（N=user buckets） | table / caveat | — |
| QFGeneric | 1 summary（解释直接放这里） | section / list / diagram / caveat | optional |

每个 family compiler 还会标"glaring facet"——确实存在的 facet 但当前答案没覆盖时触发 ViolRichnessGlaringGap（soft，遥测用）。

### 6.5 Diagram relation 与 edge anchor

**JSON恢复的可见字段归属（HMC-16.4）**：full emit、局部patch、agent畸形参数预解析和display-only恢复共用结构所有权检查。`columns/items/text/diagram`等可见字段落在文档根或字符串blocks的块外时，不能仅凭恢复前后块数相同判无损，也不猜它属于最后一个块；保原始载体和可寻址草稿，返回按原schema放回明确owner的局部修复。合法metadata作为完整值跳过，引号内JSON示例不计为块；仅保留既有能证明字段实际保存的邻接注解修复。拒绝出口继续处理合法/非法根因选择旁路，成功局部修复后不把失败原JSON另当答案展示。没有新增模型必填字段或原文关键词硬门。

**恢复图的展示资格（HMC §227）**：重试稿、文本JSON恢复与原文降级统一经`IsolateRecoveredAnswerDiagrams`。逐图按未改动的同稿快照、当前证据及既有关系/参与者/边界校验复核；未检查或失败的模型图转明确范围说明，不剪边伪装通过，不让无typed owner的附件或正文Markdown图绕过。普通序列回复复用原有结构回复规则；其它图或表失败不抹掉局部已证关系。正文围栏只按Markdown载体识别，不扫语义关键词；受信私有系统图及随后物化的原生事实/Trace因果投影保留。隔离后的无损JSON不进入accepted载体，原失败稿原样留证；正常accepted结构正文及L7/L8不变。附件还须在最终last-mile与后置首稿引用出口隔离，不能因后来接受的正文不含图、或恢复稿无accepted载体而复活旧图；附件标题与正文共享载体校验，Source字符串不授关系权限。

**正常Trace图的事实资格（HMC §228）**：`root_cause_trace`族不是模型自画箭头的免检凭据。正常emit、post-check、恢复与原子元数据修复共用关系校验；私有`SystemGeneratedKind`生产者块只从模型claim检查副本排除，实际展示不删除，也不能给模型兄弟块借身份或边。原来的图支持/必需性判定不扩大，不强制无关系证据的问题生成图。唯一原生端点对的缺锚诊断保持关系未定，不能仅因sequence语法误判为源码调用；已有精确候选仍可通过opaque凭证只补元数据，图正文不变。

**局部修图的共享证据寿命（HMC §228）**：一个完整显式身份/关系anchor可支撑同一可见端点对的重复呈现；删除某个失败语句时，唯一anchor若仍为其它语句所用则保留，最后语句删除才退休。不同身份/关系或多个anchor仍按原精确occurrence处理，metadata/stale删除语义不变。替换的最终原子结果不能迁走未选中兄弟语句的共享owner，违规在stage前整体回滚；全批已选择的旧owner可正常退休，同tuple同pair改符号/标签不受影响。只看typed身份和已解析语句，不扫业务标签/问答关键词，不扩大关系权威。

Diagram 的 node / edge 不只是视觉。`DiagramRelationKind` 的当前闭枚举以 `internal/types/diagram_relation.go::AllDiagramRelationKinds` 为准，包括调用、回调交接、注册、回复、时序、类型关系等不同语义。它们不能互相冒充；命名相似、展示标签或消息参数不产生身份与关系证据。调用链的 principal claim-form 清单由 `CallChainPrincipalClaimForms` 统一提供给编译器和发射校验，避免某语言或某关系只更新一侧。

**DiagramEdgeAnchor**（`AnswerBlock.EdgeAnchors[]`）把模型选择的可见端点与 typed 关系证据绑定。发射阶段依据当前 schema/candidate 发布的端点身份、relation_kind 和凭证校验；展示别名必须能唯一对应证据身份。用户未请求图时不能仅因 call-chain 家族强制新增图；断开的证据段应保留断开，不由系统补桥。旧 `claim_form` 兼容元数据不是要求模型为同一关系重复填写的第二份判定依据，具体可写字段以当轮工具 schema 为准。

`DiagramFacetGraph`/`DiagramPlan` 描述请求的节点、边和关系面。`internal/orchestrator/contract_check_block.go` 仍保留旧标签词汇推断，用于关系覆盖和词面偏差的 **SOFT advisory**；它不能替代严格关系证据门，也不能把 `DiagramRelUnknown` 当成已证关系或合法的显式 relation enum。标签与 typed 声明不一致、关系最小数量不足的这类提示不应升级为重写或硬拒。真正的调用、回复、时序或逻辑关系是否合法，仍由结构化载体和对应证据合同决定，不靠扫描用户请求或模型正文定案。

**图形与语义分离（B1705）**：flow/sequence/call_dag 的视觉形式不生成 guard/call 最低数，切换图形也不改写调用方明确给出的 `EdgeRelations`。内部 `RequireStructuralEdge` 单独保留必选源码图的已有非空边义务，手工显式正数关系最低数仍兼容；原 typed 未证出口、runtime Trace 独立权限与 architecture 可无边语义保留，optional 图不增加硬门。reviewer 只读取显式关系合同，不另外复制依赖 runtime 上下文的空图判定。此拆分不放宽任何实际边的来源/方向/身份凭证，也不替模型补边或选择措辞。

**图教学边界（B1683）**：角色名、业务名与引用位置是显示/定位层，不给箭头或整个标签授证；把 file:line 塞进标签、删掉标签或删掉关系元数据，都不能避开当轮 mandatory typed relation ownership。无标签/词汇推断兼容只在原本允许的 presentation-only 车道有效，其关系数量计数不是证据。四种语义图形与各语言统一复用 canonical 关系合同，JSON字段只依当轮schema；Runtime Trace 仍走独立的同capture/目标/时间窗因果权威，模型负责图、标签和结论。

**时序图局部位置**：`diagram_edge_edits`创建新sequence消息时使用当轮schema发布的`placement_ref`，引用当前diagram/block的精确来源间隙；缺失、过期或跨块引用不默认追加到末尾。模型选择位置与同位消息顺序，已有消息改写仍原地；位置不证明关系或时间。临时标记及新增正文槽只存在于原子事务内部，旧消息坐标编辑完成后才物化新增消息，防同端点插入改变旧序号；持久化前消除临时信息。声明JSON/participant box内部不发布消息位置，分支和未编辑字节保留。图的关系资格与原租约范围独立检查，不因位置能力扩大。

**已有调用的源码证明复用**：普通调用边验证与请求参与者覆盖复用相同的限定名调用证明。完整证据池用于检查解析器归属、定义及歧义，证明出的精确调用记录仍必须属于本问题选择的关系子集；全仓的其它同名关系不能补当前义务。验证当前可见消息时沿用既有 occurrence 身份规则，不修改模型锚点、消息、分支或 return；已证明的已有调用不再误报成需要新增。没有锚点、身份冲突或来源歧义的原拒绝/显式绑定路径仍保留，不按文本去重消息，也不自动补写模型 JSON。

**覆盖口径（B1684）**：参与者经已证局部关系与精确身份映射连通，不等于产物生产—消费、端到端数据交接或执行顺序已完整证明。`requested_relation_scope`继续只披露原参与者覆盖范围；不能把它改成新的产物完整性判定。跨技术分量状态只描述当前紧凑端点投影，不否定其它独立证据。默认用group保留业务参与者和技术端点两层；已有typed候选明确允许某侧用参与者节点时，按候选映射显示，anchor里的技术身份不变。提示不得一边发布这种合法映射、一边无条件禁止它。

**源码实参接收端身份（B1685）**：`emit_evidence`在最终行号恢复/grounding之后、owner与receiver绑定之前，保留当前已读源码唯一调用站点解析出的完整接收表达式。只处理已grounded的line/argument证据；同站点同实参的短名与限定名由已有ID/去重链自然归一，不改模型predicate、summary或原参数。不同文件、行、实参、精确接收端仍独立；多调用、部分表达式、不可引用或无当前读取凭证时不猜测，不迁移历史无源码证据，不从图显示消息反推身份。

**实参候选与交接义务分离**：静态类型匹配已声明必要载体的参数继续要求精确交接证据；仅由已验证stage provider绑定的阶段常量只提供可选参数候选，不能据此要求其每一个辅助消费者都进入阶段交接图。repair合并只继承显式阻塞标志，可选提示不覆盖实际grounding/字段修复；模型选择任何参数关系仍须原源码证明。历史无权限来源分类的持久义务不猜测清空，仍由明确的源码证据解除；不新增模型必填字段或扫描散文来裁剪职责。

**图端点恢复权限（B1687）**：纯图形唯一匹配不能选择业务别名的语义身份，模型可能只展示另一组件的局部。拓扑恢复仅补两端已由同图完整、同方向同关系且匹配当前 recipe 的明确身份锚唯一绑定的缺失字段；冲突、局部身份或其它图的锚不授权传播，修复前快照不随本次补齐级联扩权。原 exact-node、明确单侧身份、同代 lease 等安全恢复继续有效；可见节点、边、标签和模型正文不改。recipe 与恢复收据均不是调用证据，普通关系凭证校验仍独立执行。

**非图关系显示合同（B1690）**：列表/表格的 `edge_anchors.from_node/to_node` 是模型撰写的读者标签，不是 Mermaid 节点键；确切技术身份由当前已选关系凭证独立提供。缺整个锚与坏锚的 remove+add 修补都须按唯一目标块的真实显示类型发布同一合同，不能拿旧锚是否为空代替块类型，也不能向非图候选推荐生成的图语法别名。显示分类不授予关系添加权限；claim/item 的同证据选择、当前租约及普通合并后校验继续独立执行。实际 Mermaid 的 ID 与显示名分离能力不变，不扫描标签特征或代模型改写可见文字。

### 6.6 Validator 链 — 三层校验

**运行时唤醒图与显示修复（HMC §200）**：`RuntimeDiagramRelationProvider`从生产者的native链边或解析后的scheduler事件行提供同源/同窗/同发生实例的`wakeup`端点，统一供证、发射、局部修补和后校验。事件行仅证明一次唤醒，不授链上根因、等待归因、算力收益或源码call权限；有限事实不要求business marker，查询扩展包络也不能扩大事件的请求半开窗资格。通用Mermaid归一化将紧邻Note的明确纯文本续行折成`<br/>`，保消息/声明/控制/注释/空行和歧义边界，不生成箭头或修正测量值。Markdown、typed图、HTML与终端共用修复；终端parser所需的participant引号仅在内部shim添加，不能污染浏览器可见标签。真实语法失败仍遵守L7，库子集差异仍遵守L8。

**限定类型字面身份（HMC §279）**：共享Markdown扩展在自动链接前保留以命名空间限定名开始的有限类型参数语法，包括cv限定、指针/引用、数组及逗号参数列表；Unicode标识符按语法处理，不枚举函数、库或协议名。HTML和终端同用原始文本节点，仍由HTML转义，不改原Markdown、代码或Mermaid。普通URL/email/URN和显式Markdown链接保原行为；裸`<custom::opaque>`与限定标识语法重叠时保守显示字面值，显式`[label](custom::opaque)`仍表示链接。该扩展不是完整C++表达式解析器，不把任意路径/query/fragment或自由散文当类型，也不改变事实、根因或源码资格。

多查询的图教学与修补候选先按同索引路径、唯一物理点引用、时域、时间及观察双端身份做展示去重，再使用既有8条预算；优先使用覆盖不同事件较多的同一查询，保输入时序。链查询补充的TGID不作为事件行展示匹配的必要字段。硬权限仍保完整查询/事件/分支凭证，原候选池不变，跨查询借端点继续拒绝；未证物理同一事件不合并。这只是软选取，不铸造来源代次、线程生命周期或传递因果，也不自动清除不明所有权的图声明。

运行时事件的图可用性和边校验共用`types.RuntimeWakeupDiagramEvents`的原始行、查询范围、请求窗口、目标与冲突检查。已要求sequence/flow/call_dag且有合格唤醒事件时，不因缺少源码EvidenceItem把required静默降成optional；无证仍诚实降级，不生成替代图。缺证/修补教学区分运行时事件与源码call，只有patch可用时不要求重开查询，保有证部分与状态Note、不补近邻箭头。`process_profile`/`wakeup_chain`先保既有唯一typed目标自动补齐，再把缺选择器作为调用参数修复，不发布“成功空链”；多目标需分别显式选择，原窗口不改。没有增加模型必填JSON字段或关键词硬门。

`internal/orchestrator/contract_check_block.go` 在 mutation 写入 Mutable 之前跑校验，HARD / Layer 2 / Layer 3 三层：

**HARD correctness**（永远 strict）：
- block id 唯一非空（NormalizeEmitAnswerBlock + executeAnswerDocumentV2）
- block.kind 在 `AllAnswerBlockKinds()` 中
- BlockDiagram 时 `block.diagram` 非 nil 且 body 非空
- DiagramPlan.Required=true 时 diagram 块必存在；NodeFacets/EdgeFacets 设了时解析 mermaid body 校验 nodes/edges 出现

**Layer 2 completeness**（默认 soft，按 `pipeline_contract_strict_kinds` 提到 strict）：
- `validateRequiredBlockCoverage`：每个 Required=true 的 BlockRequirement 都按 MinCount ≤ actual ≤ MaxCount（MaxCount>0 时）出现，否则 `ViolBlockCoverageMissing`
- `validateCurrentStatusVerdict`：`AnswerContract.CurrentStatusDiagnostic.Required=true` 时必须有 `decision` block，且 text 以 `still_present` / `fixed` / `not_enough_evidence` 之一开头，否则 `ViolCurrentStatusVerdictMissing`
- `validatePrincipalClaimUse`：surface_role=principal 且 view 的 AcceptableClaimForms 非空时，block 必须挂 claim_uses[] 且至少一条 entry 覆盖每个声明的 claim form，否则 `ViolClaimCoverageMissing`
- `validateUncertaintyBlockPresence`：UncertaintyRule 的 trigger facet 在文档里被覆盖时，ExpectedBlockKind（通常 BlockCaveat）必须出现，否则 `ViolUncertaintyBlockMissing` 并把 rule 的 MissingMessage 作 repair text
- `validateFacetCoverage`：FacetHardRequired 的 facet 必有至少 1 个 block 在 `block.facet_ids[]` 声明它或带 grounded citation，否则 `ViolFacetUncovered`
- `validateLaneBlockKindCompliance`：principal block 的 citation 若全部来自某条 support lane，则 block.kind 必须在该 lane 的 `AllowedBlocks[]` 中，否则 `ViolLaneBlockKindMismatch`

**块数量修补指导（HMC §191）**：前置发射检查与后置数量合同共用 typed `AnswerBlockCountRepair`，传递实际数量、上下限、可接受类型与维度范围。缺块指导追加，超额指导合并后显式移除，不从违规散文或块 ID 拼写推断方向。后置重试保留该对象；旧持久违规仍兼容原软提示。每次 patch 反馈按当前基底重新计算缺口，并附有界载荷数量名册（最多24块、4个缺口；不重复正文），错误 ID 的短期反馈不会遮蔽仍缺少的内容类型。已有表/列表/图的载荷应继承；数量名册不是事实正确性证明，不禁止模型合法删改，也不增加内容保留硬门、修补租约或 JSON 必填项。精确 ID、原子合并、既有数量和证据校验不变。

**多载体无损元数据修补（HMC §193）**：存在required typed member_set维度时，动态schema可公布多个模型自有、非空且未绑定member_set的表格/有序或无序列表ID，由模型使用既有`add_facet_id`选择目标；不再限定唯一维度、唯一载体或源码item证据。系统生成块、principal_path_edge与显式边锚块仍排除，真正的有向关系claim仍必须有精确item证据；既有图的surface_role等元数据通道不变。操作原子合并并经普通合同校验，列名、单位、行和图正文不需要重新生成。不会按标题、问答原文或ID拼写代选维度，也不自动补facet；合法显式整块替换/删除仍可执行，不强继承模型明确删除的字段。

**Layer 3 richness**（telemetry，不阻塞）：
- `validateRichnessRegression`：optional facet 覆盖率比基线低 → 软违规
- `validateRichnessGlaringGap`：标 glaring 的 facet 完全缺席 → 软违规
- `validateDiagramEdgeSupport`：DiagramEdgeRelationContract 的最少边数 / 对应 ClaimForm 锚检查
- `validatePrincipalProseUnderfilled`：principal block text 太短（默认 50 字符）→ 软违规

violation 集中在 `internal/types/violation.go::ViolationKind` enum 里注册。每个 ViolationKind 还能挂 `ViolKindSpec.SchemaDescriptionFragment`——LLM-facing prose——auto-injected 到 answer-document tool prompt，让 LLM 在第一次 emit 之前就看到约束，而不是 emit 完才知道哪里不合规。

### 6.6.1 Tier 2 答案完整性 hard gate（post-finalize, answer-aware）

> *像出版社的"终审"：编辑（finalize）写完稿子后，主编看的不是用了多少素材（breadth），而是稿子本身有没有把承诺过的维度都讲清楚——许诺给一个数字的稿子里得有数字、许诺一条调用链的稿子得讲到首末两端、许诺三层配置的稿子得三层都到。每条维度的检查只读稿子和素材库的 typed 字段（block.kind / Items / Citations），不去文字里"猜意思"——读得着才说话，读不着就不说话。终审过则发稿；终审不过且预算还有剩，退给编辑改一轮；预算用完则在稿尾贴一段"系统注记"告诉读者哪一维度可能不全。*

`internal/agent/erm_completeness.go` 的 4 个 `CompletenessValidator` 在 finalize 完成 + contract violations 完成 root-cause closure 之后跑（`internal/orchestrator/orchestrator.go:3837` 上面的 post-finalize 钩子）。每个 validator 读 `ValidatorInput`（含 IR / EvidenceItems / AnswerSymbols / ToolResults / **AnswerDocumentV2**），按 3-tier 输入精度选最高可用信号判定，命中失败则向 `contract.Result.Violations` 追加一条 typed Violation，剩余流程（FallbackTarget / RetryBudget / AppendUserCaveatsToAnswer）按既有合约违规一致处理。

**4 个维度 + ViolKind**：

| Dimension | 适用问题 | Tier 1 typed 信号（最高精度）| Tier 2 prose fallback | Tier 3 evidence-pool fallback | ViolKind |
|---|---|---|---|---|---|
| `scalar_count` | `IsCountQuestion=true`(任意 family)| `BlockScalar` block 含整数 + ToolResults 有成功 `exec_command` 整数输出 | 任意 block.Text 含整数 + 同上 | 仅 ToolResults 有 `exec_command` 整数 | `ViolScalarCountUnsourced` |
| `path_depth` | `QFCallChain`(>=2 命名实体) | `BlockOrderedList` Items + `EdgeAnchors.FromNode/ToNode` 函数符号去重 ≥ entities+3 | 全 block 文本扫 identifier-shaped tokens | EvidenceItem.AnchorSymbol 函数符号去重 | `ViolPathDepthInsufficient` |
| `cardinality` | `QFEnumeration` 且 `EnumerationBoundary.DeclaredCount > 0` | `BlockBulletList`/`BlockOrderedList` Items 总数 ≥ DeclaredCount | block 文本 markdown list-item regex 计数 | len(AnswerSymbols) | `ViolCardinalityShort` |
| `entity_parity` | `QFComparison`(≥2 buckets)| 各 bucket Anchor 在 block 文本 substring 计数 min ≥ max/2 | (内置于 Tier 1 prose 扫描)| EvidenceItem.AnchorSymbol per-bucket 计数 | `ViolEntityParityImbalanced` |

**为什么 answer-aware（不是 evidence-only 的 pre-finalize advisory）**:pre-finalize 只能看 evidence 池而看不到答案——LLM 可能在 mid-explore 跑过 `exec_command` 但 ToolResults 投影丢了它，或 LLM 的答案本身已经把缺失的维度自然覆盖（例如把 `MissingRequestedRoles` 信息 inline 进 Summary）。post-finalize answer-aware 直接读 *已组装的答案*：答案里数字真有 + 来源真是工具 → Tier 1 命中 → 不 fire；答案缺失 → fire。**false-positive 安全**——只在答案*确实*缺维度时触发。

**LayerDepth 维度被刻意丢弃**(可移植性考量):原设计的"必须 3 层(default / config-file / CLI override)"是 codrax 自己的 config-precedence 模型,但其它项目场景层数不一(Spring Boot 多 profile + env + cmdline / Kubernetes ConfigMap+Secret+env+volume / 远程配置中心 / 静态前端零配置...)。LLM 已通过 `AnswerDocumentV2.MissingRequestedRoles` typed 槽自然披露缺失层,加 explorer skill 的 `CONFIG PRECEDENCE` 规则给出抽象指引(prompt P2.9),无需 system-side 硬卡。

**双层 ERM 关系**:Tier 1（`internal/agent/explorer_erm.go` 的 breadth heuristic）让 explorer 知道何时停止采证（≥2/3 evidence items per family）；Tier 2（本节）让 finalize 知道答案是否真覆盖了维度。两层正交——explorer 可能 Tier 1 满足后停下而 Tier 2 fail（s7b/s8a 经典形态），retry 把 LLM 拉回 explore/extract 重新采证或重新组答。

**Caveat 模板**:每个 ViolKind 在 `internal/types/violation_registry.go` 挂一个 `CaveatFamilyTier2*` 模板(EN+ZH),Retry 预算耗尽时由 `AppendUserCaveatsToAnswer`(`internal/orchestrator/repair_caveat_materializer.go:110`)写到答案末尾"补充说明"段告知用户系统检测到的覆盖 gap。模板项目可移植——不引用 Unix 工具名(`grep -c` / `wc -l` 这类只在 explorer skill 提示里给 LLM 用作具体例子,user-facing caveat 是抽象的"可靠的计数命令")、不假设固定层数。

**R3 红线合规**:hard gate 全部读 typed 信号（IsCountQuestion bool / DeclaredCount int / Family enum / BlockKind enum / DiagramRole enum / DiagramEdgeAnchor.FromNode/ToNode 字符串字段），不靠关键词匹配；soft 引导（skill prompt 的 `COUNT QUESTIONS` / `CALL-CHAIN COVERAGE` / `CONFIG PRECEDENCE`）走 LLM-natural 散文，二者不混。

### 6.7 ClaimForm / SurfaceRole / AnswerBlockItem

> *ClaimForm 像论文里的"引用类型"：直接引文（definition_fact）、调用关系（call_edge）、条件断言（guard_condition）、外部观察（external_observation）等。每条引用必须声明自己属于哪类，验证时按对应规则核对——直接引文要求引文行真含目标字符串，调用关系要求两端是真实函数。SurfaceRole 像论文段落"主体段 / 引言 / 注脚"标签：principal 是主体段，验证最严；其他是辅助。*

**ClaimForm**：EvidenceItem 的 typed 字段（Origin / Scope / DiagramRole / AnchorKind）确定性投影到基础句形：

```
Log/Perf origin → ClaimExternalObservation
Negative scope → ClaimAbsenceFact
Config/Runtime/Override DiagramRole → ClaimPrecedenceRole
AnchorKind=call → ClaimCallEdge
AnchorKind=condition → ClaimGuardCondition
AnchorKind=return → ClaimReturnFact
AnchorKind=assignment → ClaimAssignmentFact
import 锚 → ClaimImportEdge
否则 → ClaimDefinitionFact
fallback → ClaimUnknown
```

LLM 在 RenderedClaimUse 上声明 claim_form，validator 从 evidence 重派生再对比——不一致 reject。这是纯函数，不读 LLM 也不做 heuristic。

**SurfaceRole**：当前一个值 `SurfacePrincipal`，flag 主线答案块。空（默认）= 支持上下文。validator 只对 principal 块跑 claim_use coverage 和 count 约束，其余按"不是 principal"统一处理。

**AnswerBlockItem**：list/table 的单项——`id` / `label`（主文本/行头）/ `text`（详情/行内容）/ `citation_ref`（zero-based 索引到 Citations[]，-1 = 无 cite）。

### 6.8 Renderer

`internal/render/answerdoc.go` 把 AnswerDocumentV2 渲染成 markdown，`render.RenderAnswerDocument(doc, lang)` 顺序遍历 `doc.Blocks` 派发到 per-kind helper：

- `renderV2BlockSummary`：title 是 `## `；text 作 prose 段
- `renderV2BlockSection`：title 是 `### `；items 转为 `- label: text`
- `renderV2BlockOrderedList`：items 编号 1./2./3.；CitationRef 渲染时解析
- `renderV2BlockBulletList`：items 用 dash
- `renderV2BlockScalar`：`**Value:** \`literal\``，可选 title 作 italic
- `renderV2BlockDecision`：`**Decision:** verdict + rationale`
- `renderV2BlockTable`：已绑定的 runtime_measurement 从私有原生表只读渲染；普通表用 text 的 markdown table，否则从 items 重建
- `renderV2BlockDiagram`：fenced mermaid 块（用 diagram.language 决定围栏）
- `renderV2BlockCaveat`：title 作 `## `，text 作 prose

CitationRef 在 render 时解析；-1 = 无 cite。`MissingRequestedRoles` 渲染为显式 typed 句（"The `CLI` layer has no grounded binding for this key."）而不是模糊 N/A。文档级 `Caveats` 单独段渲染。`Snippets` 在末尾作 fenced code。

renderer **永不 mutate 文档**也永不修复 block id / 缺失字段——按"系统只读"红线，输出是字符串 markdown。语言敏感（中英 preamble + section title）。

成文语言教学与系统答案补充共用 `types.ResolveAnswerDocumentLanguage`：已支持的具体项目/CLI语言优先，其次分析合同、请求模型，最后英文。中英别名沿用既有 finalizer 集合；`auto/follow`、空值及不支持的语言代码走结构化回退，不增加其它语言翻译。项目 `off/none` 不发布回答语言指令，系统文案仍需使用英文兜底。工具侧等待清单、因果投影、补采说明、范围附注及枚举系统标题等消费同一解析结果，不改模型正文或原始语言字段。CLI 默认 `zh` 不变；没有任何语言载体的工具直调原先部分默认中文，现与 finalizer 的英文兜底一致。

### 6.9 证据边界说明 footer — typed degradation ledger（EVALFIX-2E CLASS 5）

设计上的 fail-open 车道（系统确定性软化 / 重写 / 降级了某个承诺面，只发 WARN、用户面零披露）有了统一记账点：`internal/types/degradation_ledger.go`。三件套 = per-Run 收集器（`MutableState.AppendDegradation / DegradationLedger / ResetDegradationLedger`，生命周期边界 = pipeline start，S12/S13 唯一边界裁定）+ 闭集车道注册表（`DegradationLaneRegistry`，**分类的单一事实源**）+ 单一渲染出口（`renderDegradationDisclosureFooter`，仅注入在 `renderAnswerDocumentWithLastMileSupplements` 咽喉内，TRUNC 家族结构测试钉死）。

**三档在案裁定**（凡施修必披露的适用边界）：

1. **answer_semantics 必披露**——`richness_facet_softened`（原定内容因证据不足只能作为建议，从既有 `RichnessTelemetry` 通道单向投影）与 `completeness_downgraded`（清单只能确认下界、尚不能确认完整性，从既有 `AnalyzerDecisions` 通道单向投影）。投影是**单向读侧折算**（`BuildDegradationLedgerView`）——既有 typed 通道保持唯一写点，禁双写（五表手抄教训）、禁通道合并（FileReadCoverageStore 教训）。
2. **plumbing 永不披露**——`citation_quote_rewrite`（current-source 引文确定性对齐）以及 tool_param_compat / structured_payload_compat / llm_json_repair / repl_param_repair / classifier_fallback / multirepo_focus_fallback 登记在册（分类是显式 review 过的决定）但永久 log-only：把管道整形推上用户面就是把披露行变成垃圾桶（噪音红线），诚实分类的另一半是诚实地不披露。负向 pin 钉死。
3. **self_disclosing 不重复入账**——degraded 交付车道（含其上的引文回填,`citation_quote_backfill` 词条）、authority hedging、Tier2 词面、L7 mermaid、runtime citation detach、补充采集披露：已各自拥有用户面出口，入账即双披露；degraded_export 调用点显式注释不入账。F9（预算未尽欠探索）按完成门权属模型零触碰。

**渲染规则（全确定性）**：仅 `Class==answer_semantics` 且 `Count>0` 参与；分组聚合**至多一行**（例如 `证据边界说明：因证据不足改为建议项的原定内容 1 项（具体原因见运行日志）`），绝不逐事件；0 条 → **0 字节**（健康路径字节恒等）；显示词只出自注册表 ZH/EN 对，且必须用客户可理解的证据边界语言，禁止发布 hard/soft、facet、lane 或内部枚举；未注册 lane fail-open 到 generic 词（internal token never rides a user surface，`degradedSectionDisplayNames` 同款纪律）；顺序 = 注册表声明序；账本不携带 detail 散文（明细留 WARN 日志，结构性防渗漏）。配置逃逸 `pipeline_degradation_footer`（默认 true,关 footer 不关账本与 WARN）。运维侧镜像：run 结束 `emitCGECSummary` 邻位一条 `[degrade] ledger: lane=N ...` 聚合 INFO（0 条不打印）。新增第 N+1 条静默降级车道的成本 = 注册表 1 行 +（写者 1 行 Append ｜ 或既有 typed 通道 1 条投影臂）。

---

## 7. 阶段细则

### 7.1 log_triage — 用户附加日志 → 结构化锚点注入下游

> *像医院急诊分诊：病人推进来时先有一个分诊护士看一眼伤情、量个体温、登记基本情况（panic 类型、栈帧、出错文件），把这份"分诊单"贴在病历上。后面医生（analyzer）拿到病历看到分诊单，第一眼就知道"这是个外伤多发病人，先看 X 光"，不用从急救描述里再去猜。LogBundle 就是日志的分诊单。*

当用户通过 `--log <file|->` / `--log-text <inline>` / REPL `/log` 附加运行时日志时，在 analyze 之前先跑独立的 `log_triage` 阶段。条件触发（`BusContext.AttachedLog` 非空）；失败不阻塞主流水线。

**责任分离**：
- LLM（log_triager + log-triage-skill）：读取 AttachedLog，emit 结构化 LogBundle 的 Layer 1-3。**不做路径解析、不做仓内存在性验证、不填派生字段**
- 系统（`internal/analysis/logtriage.ValidateBundle`）：路径归一、`os.Stat` 校验、Java basename 仓内 glob、运行时内部文件过滤、派生 Layer 4

把抽取交给 LLM 而不是写死正则，使支持的日志格式不再是固定列表——Go panic / Java exception（含 `Caused by` 链）/ C/C++ ASAN/UBSAN/gdb / Python traceback（含 `During handling`）/ Node.js V8 / Rust `#[source]` 链 / Ruby backtrace / 结构化 JSON / 编译器错误 全部走同一代码路径。

**原始日志坐标与事实交接**：`emit_log_triage`中`source_id`是可选的真实来源选择，`line_start/end`只作导航提示。系统用完整Catalog批量定位原文，核验代次与原字节后才签发`LogSourceBinding`；重复/失效/仅preview不授唯一原件坐标。收据在当前进程clone中保留，JSON恢复及字段修改失权；不同源同文不合并，新物理行不与旧合并预览行按数值误关联。原生`log_query`展示以完整字段JSON保身份/原时间/空值/解析失败，不按字符裁成无效JSON；来源元数据与查询覆盖独立限额。通用ledger先去精确重复再分预算，保原请求相关性各优先级名额，仅在同级内公平覆盖来源/查询及事实组；低相关背景不得借来源公平挤掉已选目标统计。typed carrier复用已展示ID但保专用富化等待详情。展示资格独立于Trace因果授权，全部原生记录仍留在完整账本与审计载荷。

**LogBundle 四层**：

`LogObservation`分开导航与事实投影（HMC §223）：探索上下文可保明确标记的`advisory_subject`/摘要用于检索，原bundle保完整审计；ledger、claim binding、观察profile的证据及外部观察seed共用`ProjectLogObservationForFacts`，只以`Evidence`为观测文字，不借其来源收据证明模型`Subject`/`Summary`。空Evidence不生成观察事实；此规则不依赖错误数量、问答措辞或特定日志类型。显式cause关系、真实原词和业务栈继续走原权限路径，Trace因果投影不变。

| 层 | 来源 | 字段 |
|---|------|------|
| 1. Meta | LLM | `Lang` / `Signals[]`（10 值 enum：panic/crash/oom/timeout/permission/db/network/validation/logic/other） / `Summary` |
| 2. Errors | LLM | `[]LogError{Type, Message, Frames[], Cause *LogError}`。顶层 slice 是平行快照（goroutine dump 多个同时 panic）；`Cause` 指针是时序因果链（Java `Caused by` / Rust `#[source]` / Python `__cause__`）。系统截深度 5 |
| 3. Residue | LLM | `UnknownChunks[]`（最多 8 段，每段 ≤ 500 字符） |
| 4. Derived | 系统 | `ResolvedFiles[]`（仓内验证过，按 Confidence desc，≤10）/ `Entities[]`（≤32）/ `IntentHint`（有真实栈帧或信号 panic/crash/oom 时 `IntentRootCause`）/ `Coverage`（1 - bytes(Residue)/bytes(raw)） |

每个 `LogFrame` 带 `File` / `Line` / `Func` / `Pkg` / `Raw` / `Confidence`（0-1）。`Confidence < 0.6` 或 file/line 缺的帧保留在 bundle（贡献 Entities）但不晋升 ResolvedFiles。

**两步自适应**：默认单次 emit_log_triage；当 `len(AttachedLog) >= log_triage_two_step_bytes`（默认 32 KB）或 Coverage < `log_triage_two_step_coverage`（默认 0.3）自动升级——先调 emit_log_segmentation 让 LLM 按字节坐标切 stack/caused_by/header/context/trace/noise，再对每个 stack/caused_by/trace 段分别调 emit_log_triage，最后 `MergeBundles` 合并。LLM 调用上限 `log_triage_max_llm_calls`（默认 12）。

**多文件附加**：`--log a.log --log b.log` 或 REPL `/log append` 在多份日志间插入 `# codrax-source: <path>` 边界头；prompt 已教 LLM 把每段视为独立 capture。stdin (`-`) 跨 `--log` / `--htrace` / `--atrace` 整体只允许一次。

**完整日志来源与查询**：这些公开入口先由 `internal/loginput` 准备独立来源，再提供有界 `AttachedLog` 分诊预览；非 JSON 的 `AttachedLogCatalog` 经 Bus/Agent/fork 保留完整查询权限。`log_query` 只在持有此句柄的 explore 阶段可用，不由请求中的路径词或旧预览开启。文件/gzip/完整 stdin/粘贴保留原始与解压 SHA、文件代次、物理行与续行范围、原始字节、PID/TID、错误及未知记录；每次查询重新校验来源。坏成员单列，健康成员仍可读；全部失败不是零事件。`complete` 只表示所选材料读取到 EOF，不表示采集完整性。Hilog 年份/时区缺失不补值；Kmsg boot 纳秒保持精确十进制字符串，不自动对齐 Trace。原生结果进入 runtime-artifact observation 引用通路，不成为源码证明或 Trace 因果链。清空/替换撤销旧权限，导出或持久化的预览需要重新附加原件；无完整来源凭证的旧文本不能通过 `/log append` 升级为完整来源。空代码目录不再阻止实际附带日志或 Trace 的请求进入分析。

**路径解析与过滤**（`internal/analysis/logtriage/resolver.go`）：
- `StripBuildPathPrefix` 按优先级剥 `/build/src/` / `/rpmbuild/BUILD/` / `/home/<user>/src/` 等 CI/build 前缀
- `ResolveJavaFile(pkg, basename, candidates)` 处理 Java frame 只带 basename：用 package 后缀消歧（tier 1 精确后缀 > tier 2 src/main/java/ 布局后匹配 > tier 3 仅 basename）
- `IsRuntimeInternalFile` 过滤 Go runtime / Node `node:` URI / `java.base/*`
- `ResolveFrameFile` 做 `filepath.Rel` + `..` 逃逸检查 + `os.Stat` 硬校验

**Intent 覆盖**：`reconcileIntent(intent, predicates, *LogBundle)` 在 `bundle.IntentHint == IntentRootCause` 且 LLM declared 不是 root_cause 时强制切换。analyzer 看得到 AttachedLog 原文但不一定每次都正确分类——这里做防御纵深。

**下游 prompt 渲染**：`Mutable.LogTriage()` 镜像到 `AgentContext.LogTriage`，`context/builder.go::formatLogTriageStructured` 对非 log_triager agent 渲染 "Log Triage — Validated Extraction" prompt section，结构：
- Meta：Language / Signals / Summary / Coverage / IntentHint
- Errors 树：顶层平行快照编号，递归 Cause 链以 `↳ caused by` 缩进；每帧带 `★ resolved` 或 `(unresolved)`，末附 `confidence 0.XX` + `raw:` 原日志行
- Residue：显式标 "NOT citeable"
- Provenance legend：明确 ★ 含义、不带 ★ 的帧不得 cite

放在 "Attached Runtime Log"（原始日志）**之前**，结构化视图优先，原文备查。

### 7.2 perf_triage — HiTrace / atrace / systrace / perfetto

**按需能力发现（HMC-01.1）**：`trace_capabilities` 是探索阶段的只读、零证据权重目录入口；默认简表，指定 `view` 和 `detail:true` 时读取同一语义目录的指标族、输入前提、单位、口径与缺口。无需文件或附件，不调用查询/转换器，不写Bus、读取覆盖或运行时观察；静态支持不代表当前capture满足条件。目录视图与真实canonical registry、工具入口别名和 `trace_query` 参数面保持一致，复合能力引用子能力。首个原生Trace查询的硬义务允许先查目录，但目录不完成该义务，也不绕过已发生的终止性输入准入失败；不扩大analyzer工具面。完整参数教学继续由原工具schema负责，能力目录不是第二查询内核或因果授权来源。

目录文档每份最多64KiB，跨阶段最多8份/128KiB，按完整文档选择、不剪JSON条件。`detail:true`完整目录超过单份预算时，只在完整metric合同边界分页；每页保所有view、格式条件和总则，`metric_page`给offset/total/has_more及可直接调用的next_call。cursor绑定完整目录内容hash及原view/detail，过期或错页明确失败；非初始末页不能宣称完整目录。cursor随选择进入读凭证、去重和计费，模型摘要不能覆盖typed分页状态。总则或单一合同自身超限时仍诚实失败并建议选view，不通过提高上限或截短限制解决。

并行通道，`AttachedHitrace` 非空触发。perf_triager + emit_perf_trace 写 PerfBundle：

- Layer 1 Meta：`source` (hitrace/atrace/systrace/perfetto/unknown) / `duration_ms` / `app_pid` / `signals[]` (jank/cold-start-slow/main-thread-stall/io-block/gc-pause/render-miss) / `summary`。系统所有的`Meta.Authority`区分模型提取与确定性测量；模型schema不接受该字段。未验证/旧值/未知权威的时长、PID和故障标签只保审计，不投递为上下文/阶段报告中的事实，也不计作证据或故障语义。`AuthoritativeSignals`仍从各自已验证的帧/停顿/启动记录恢复合法信号，不由Meta整体失权而丢掉它们。合并先选确定性元数据分区，再计算代表值，不能把更大的模型估计或多数模型PID混入已验证分区。Source仍是描述性路由提示、Summary仍仅审计，BugClasses保独立注册表来源（HMC §194）。
- Layer 2 Events：`Frames[]`（FrameNo / TsMs / DurationMs / Phase / Janky）/ `Janks[]`（start_ts_ms / duration_ms / trigger_span / reason / tags[]）/ `Stalls[]`（symbol / file / line）/ `Startup`（mode=cold/warm/hot / app_launch_ms / ability_init_ms / first_frame_ms）

  `Startup.Authority`由系统生产者设置，`emit_perf_trace`模型提取固定为`pre_triage_model_extraction`，模型schema不能自行授予权威；旧值/未知值同样不作为事实。仅`deterministic_validator`允许产生启动事实绑定、账本条目、语义义务和派生模式/慢启动信号。多片合并先比较权威、再在同级取代表值，不声称多实例聚合；未验证startup与Meta.Summary保留在审计包，但具体值不投递为阶段报告/最终上下文中的事实。合法源事件与源字段仍通过公开查询交接，未验证摘要不会删除它们（HMC §192）。
- Layer 3 Residue：`residue[]`
- Layer 4 派生（`derivePerfLayer4`）：任一 jank/stall/慢冷启动 → `IntentHint=performance`；Entities (cap 32) 来自 trigger spans + tags + stall symbols + startup mode；ResolvedFiles (cap 10) 来自 stall files；signals 按阈值（PerfFrameBudget60HzMs 16.67ms / PerfStartupSlowColdMs 1.2s / PerfMainThreadStallMs 100ms）自动追加

两步切片同 log（emit_perf_segmentation 切 frame_window/jank_region/startup/thread_run/context/noise；MergePerfBundles 合并：frame/jank/stall 按签名去重，startup 取最大 app_launch_ms）。Step B 派发前对每个 extractable 段复用 stage 入口同一 `min_bytes` 准入地板（EVALFIX-2B 类2：`perf_triage_min_bytes` / `log_triage_min_bytes` 同时管 stage 与 segment 两个粒度，零新 knob）——低于地板的退化段（如 100 字节尾段）确定性跳过不烧 LLM 轮，StageReport 追加 `skipped N degenerate segments (< min_bytes=…)` 披露；log_triage 两步车道同构同修。

CLI flag `--htrace` / `--atrace` 是别名（同存储），每次只接受一个物理 capture。REPL `/htrace <path>` / `/atrace <path>` 同形态；历史 `/htrace append` 入口 fail-close 且不改变 sticky attachment。多个独立 trace 不得拼接成一个时钟/因果宇宙：应在问题中分别点名路径（整组原子准入），或附加/点名一个保留 child provenance 的 tracebundle。

**默认文件准备（HMC-17.1–17.5）**：CLI文件附件先经`internal/traceinput.Prepare`；根据内容识别既有转换器支持的二进制候选，复用`hitraceconv`的auto/provider/归档/取消事务。文本直接校验；自包含SQLite及代次稳定、有有效提交的main/WAL按下述17.7路径接入，未知二进制及库存-only输出不伪装为可查询Trace。派生材料放在运行锚下独立私有目录，不写原件旁；完整输出和转换收据保留，`trace_attach_max_bytes`仅限制模型预览，不截断转换输入或查询文件。REPL新文件加载的独立操作见§13.3；普通Run内命名路径由下述协调器准备。inline仅接受有界文本，不隐式解码二进制/base64。

**完整标准输入（HMC-17.8）**：`--htrace -` / `--atrace -`通过`traceinput.BeginStream/PrepareStream`接收文本或受支持二进制。独占可关闭reader，固定64KiB缓冲写私有目录；独立输入上限64GiB（库调用可指定更低上限），与模型预览无关，无新增等待超时。必须实际读到EOF，保存精确字节数、SHA-256、源代次和上限的`input-stream.json`后才调用既有准备器。源流、EOF收据、转换输出共用一个持有目录的事务；取消关闭输入以解除阻塞，未提交失败只清理自己的目录。收据和完整源均绑定到`TraceMaterial`，缺尾、超限、读取/关闭失败、改代或损坏格式不发布。大于上限使用文件路径；stdin与日志仍只允许一个消费者。已封存的文本流也携带收据，不冒充单文件自包含预览。

**既有SQLite只读接入（HMC-17.7子能力）**：明确选择Trace的CLI/REPL附件、`trace_query`显式文件及已有typed artifact身份，根据内容接纳自包含TraceStreamer SQLite或准备期间代次稳定的main/WAL组合，不依赖扩展名。`PrepareExistingTraceDB`不调用外部转换器、不在原DB创建索引/旁件或执行检查点；持有源代次，复制到私有封存快照，复用只读VFS、语义导出、全表保真及原owner/clock/query-ready合同。rollback-journal头仍须别名/规范路径均无`-wal`、`-shm`、`-journal`。WAL头2/2有有效提交时校验页几何、salt、累积checksum和提交帧，只覆盖到最后已验证提交，未提交尾帧不进入镜像；无/空/仅头/仅未提交WAL走checkpoint-only主库页视图并保留各自状态收据，缺失不伪造零字节文件摘要。仅在私有镜像规范化SQLite头，源main/WAL/SHM均不修改，也不借SHM作为权威。main与WAL各最多4GiB，镜像最多4GiB，页索引最多1<<20项；部分帧、同代校验损坏、缺已提交扩展页、源变化、旁件歧义或journal均失败。原main、存在的WAL及私有镜像分别记摘要/代次，缓存复用和查询前后重验来源及辅助文件存在/缺失状态，WAL单独变化也失效；JSON收据不能恢复进程内权限。普通自然语言/fileHints中的任意`.data`路径不会因此获得Trace身份；非标准后缀补齐仍需typed准入或既有准备收据。持续写入时的在线快照仍未开放，checkpoint-only不证明历史日志从未丢失，不能称支持任意活跃数据库。

**动态库初始化来源准入（HMC-17.7子能力）**：`static_initalize`完整扫描所有物理行，时间/IPID/TID保SQLite存储类，hidden rowid含合法零/负值；按唯一内部进程/公开线程映射和共享生命周期准入，源`call_id`不是callstack行ID、进程展示depth不是线程栈层级。起止端点分别查询同线程Running见证；任一端无可信CPU时使用已有CPU未知载体，保真实区间，不造CPU0。精确同身份/同区间/同原始名称的已准入callstack保留原件并抑制派生副本；同区间冲突只拒派生，非法派生行不反向毒化独立原始业务。其余合法区间仍由共享同步区间仲裁审计，不能据此宣称完整启动调用树、普通viewer全覆盖或实机验收。

**进程观察概览（HMC-04.5子能力）**：`trace_query(view=process_profile,pid=<源TID>,time_start,time_end)`以原生header TGID/已验证scheduler head建立已观测成员，不使用名称或marker PID投票作为成员证明。单完整物理源及确定窗口内，复用owner时间线计算完整成员的状态和睡眠调用者分组；百分比分母为完整窗口，缺状态/caller为未知。同步业务热点按线程及名称汇总完整已配对库存的窗口内包含耗时，不跨线程借代表TID；嵌套热点不能相加。先算总数再展示最多40线程/每线程8组，工具及最终上下文分别披露省略。typed observation绑定来源/查询/窗口并校验状态守恒，最终上下文最多4查询×12线程；不改请求范围。成员→状态→调用者是观察分组，不是调用图或唤醒因果树；根因仍由已有链上证据决定。

**CPU状态×频率（HMC-08.5子能力）**：`trace_query(view=cpu_state_frequency,time_start,time_end)`对完整单源CPU观测求半开区间交集；CPU轨不继承线程目标，也不接受显式pid/thread过滤。原始ftrace保持前继、同刻最后物理更新和idle退出语义，idle编号0仍是idle，active不证明某线程运行。原生SQL的`measure.ts/dur`经独立`codrax_cpu_measure_interval/v1`保有符号ns、源rowid/filter/CPU/原值；负起点可跨入，不平移时标，不伪造ftrace控制。`native_sql_idle`只表示源状态码已知，编码未核实，不猜Running/C状态；无dur的旧载体不获得该区间能力。未知时长、重叠、缺测与坏记录保未知，不能用下一行或采集末尾填满；没有独立采集范围时，measure起点包络不证明全采集覆盖。单子源bundle必须有完整来源身份及显式identity映射，不能按子文件数猜权限；多源/裁剪索引仍不拼接。

逐核组合/区间先完整统计再各展示最多64项、64核；typed handoff为16核×16组/区间，最终最多4查询×8核，均披露省略且不改变分母。全核CPU-ms与单窗口墙钟分开，已知/未知守恒；区间/分组做结构交叉校验，仅显式拓扑给核类型。ParserVersion v53隔离旧缓存。旧window_stats复用完整区间回调供频率驻留和线程运行段测量，不从有界展示反算、不跨核借频率；原生频率不能覆盖完整Running段时，算力供给结果为缺证而非满权重或零损失。显式区间不虚构控制更新数或最近采样标签，不额外取得根因排名权限。旧原始ftrace路径与链上因果投影保持独立。

**量测维度与查询窗口交接（HMC-16.4）**：`observed_value`统一承载数值、分布、时序、占比和缺测说明；`function_or_purpose`用于函数/组件职责。共享operation适用域不会把软mixed/required意图或无关源码读取升级为量测的源码义务；只有同记录、可寻址、`direct_observation`的确定性查询能支持该域判定。独立源码outcome/profile、精确目标和文件绑定仍保原要求，模型自标producer不能借用工具权威。查询范围披露优先用`SourceRef`收据，行选择/无效窗口保持未知，不从事件Span或递归子窗口猜父查询范围；只对无新收据的旧单窗载体保留原显示兼容，不改变准入/根因资格。

**原生资源调用栈（HMC-03.3）**：默认二进制/SQLite准备器从同一封存库的`native_hook`资源事件建立itid/ipid与线程/进程生命周期归属，再关联本库callchain帧。没有Running/CPU见证仍可保资源事实，但CPU未知；不能借裸callchain跨采集关联。`codrax_resource_stack/v1`独立载体保有符号ns、物理rowid、原始id、调用栈深度、IP/地址位型、offset、symbol offset及vaddr；整数以精确十进制字符串交接，缺值有状态，字典重复ID不任取或JOIN倍增。ParserVersion v54隔离此前无栈索引的缓存。

**进程量测（HMC-17.7子能力）**：`trace_query(view=process_measurements,time_start,time_end)`默认查询所有原始owner，可选进程pid，不借线程目标当进程。默认二进制/SQLite准备经`codrax_process_measure_interval/v1`保存物理rowid、filter/ipid、真实进程、原始type、signed ns起点/dur及SQLite值存储类；NULL、真实0、缺列、REAL/TEXT/BLOB及大于2^53整数分开，不补CPU/TID。未知或歧义filter不JOIN倍增、不猜owner。完整冻结单源扫描到EOF后按整数ns裁剪显式区间，允许窗前跨入；缺/负/溢出dur只保窗内时间点，重叠不合并，洞不填，右界遵循显式右开。未知ts不分配到窗口，独立计数；有界保留耗尽不发布残缺总体。合格identity单子源bundle可查，跨源/仿射/过期映射不拼接，ParserVersion v55隔离旧索引。

该载体的非负排序坐标不等于物理来源时间。event_search和附件解码预览复用signed source-time known：未知不显示0，真实0/负值保留；预览仍无观察/关系授权。可选原生载体只有精确格式命中后才构造大对象，普通事件不为探测支付每行堆分配，原分配/发布资源界限继续适用。

**期望帧率观测（HMC-12.3子能力）**：`trace_query(view=preferred_frame_rate,time_start,time_end)`复用完整进程量测载体，仅在精确`H:PreferredFrameRate`协议层解释有限正INTEGER/REAL为Hz（保留119.88等值，不强转TEXT）。物理来源/IPID/filter独立；同值重叠并集，异值冲突、无有效值、无观测覆盖分开，以每条序列完整查询墙钟作分母。未知owner不借名称认定render_service。原始记录、时序、分布和省略数保留，经原`runtime_measurement` summary/distribution/timeline三表送达finalizer。无显式窗/线程选择器/未知多源映射不推断总体；没有匹配不默认60、不回退其它进程，不授权实际FPS、投票因果、帧预算或根因。三表只按完整序列降量，不截原始名称或冒充成员全集证明。

**原值与统计可用性（HMC-01.3/16.4）**：原生`process_measurements`仅对已解析的精确协议给出可选派生视图，不按用户问句或自由标签猜工具。生产者私有非JSON收据区分原值与已计算统计，绑定同run、实际物理文件代次和完整有效选择器；展示limit不改变总体，换源/换窗/换对象不抵扣。当前消费者为进程期望帧率与CPU状态频率。原值可寻址不等于整窗时长/占比已经计算，只撤回自动足量捷径并给一次软导航；原值问答、显式完成或明确不足保持出口，统计到场也不证明问题全部解决。统计状态不改变当前源码是否必读、不授主窗重放或原始读取权限；并行任务仅交接已发布原生数据，不继承另一任务的模型完成声明。通用频率事实族使用领域中性标题，实际CPU证据仍保专属解释。

**通用量测（HMC-17.7子能力）**：默认准备将`measure`与严格唯一的`measure_filter`原始引用导出为`codrax_measure_interval/v1`，`trace_query(view=measurements)`提供原值、成员和时间区间三张同源原生表，沿现有量测选择器进入finalizer、局部修改和渲染。SQLite存储类、大整数、REAL、NULL/缺列、TEXT/BLOB和非法UTF-8原字节分别保留；signed ns源时间不被非负排序坐标替代。按物理rowid隔离记录，按来源与严格filter身份隔离序列，不能仅凭`source_arg_set_id`确认设备/进程/线程身份或跨序列配对。完整冻结单源扫描支持显式右开窗、窗前跨入、限量前总数及独立未知时间数；未知/负/溢出持续不延长，重叠不合并，单位不猜。输入不继承线程目标；不接受owner或事件过滤器时返回结构化修复。记录/字节保留上限触发明确不足，不发布残缺总体；三表64KiB收据按整行缩减并披露省略。ParserVersion v56隔离旧索引。该视图不授完整采集、硬件利用率、GPU频段或因果权限，08.6仍须另证单位、活动状态和资源配对。

**原生区间导航与有限恢复（HMC §216）**：generic/process/CPU区间的已解析事件族、源表和专用视图由同一代码登记；能力目录、完整manifest和可见预览共用有界导航，manifest声明不作事件存在证明。紧凑投影保原始filter引用/状态、值的SQLite类型和编码，不迫使模型解码载体，不以名称授单位。原生查询另有非JSON导航收据，绑定预读query文件代次、当前run及完整准备材料；单成员identity-clock bundle同时复核原DB/manifest/子文件，不扩大原始读取或旧主窗重放权限。既有因果及主窗补齐空闲时，可对有界原值/频率问题、明确无目标、唯一显式窗口以及无冲突筛选执行对应原生视图；精确参数白名单保未支持选择器，显式条件不删除。最多两次总调用、共享时限/跨度及C-lite预留，结果只进入system lane。已完成同源同窗同形状原生视图不重复，合法空结果也是已执行结果；导航不授完整总体、统计完成或因果结论，也不新增用户回答义务。

**有效请求义务（HMC-01.3/16.4）**：既有`current_source_explanation_profile`保留明确false与省略nil的区别，false不是排除源码访问或结果足量。`EffectiveRequestRouteHint`以受理后的RequestModel精化仅由外部问题路由派生的软源码要求，返回副本，原route和执行/写权限不变；省略仍走旧兼容。独立源码角色、精确目标/文件绑定、源码调用链及实现关系等继续保原义务，由既有精度编译器决定硬软，不把软要求升级硬门。策略归一、源码authority、阶段上下文、历史/命令解释消费者使用同一有效投影；分析受理前仍保原路由。工具文档维度禁止精确`observed_value`角色，但合法文档成员/计数和独立运行时/源码要求可共存；既有聚合校验一次报全字段冲突，不扫描问答原文。

HMC §256统一线程角色教学：被问到的有限事实主体仍属runtime_targets，不因没有根因问题而降为lookup；runtime_thread_lookups只定位另一个回答主体，不授因果权。lookup校验分别诊断PID范围、缺身份、冲突选择器、缺引文和非连续逐字引文；quote-only错误反馈要求保留结构合法但尚未受理的兄弟字段，须完整重发，无法证明的整行应撤回而非删ID留空壳。多个显式身份可共享同一连续引文，不从原文数字补目标。采集记录中的调用地址、符号、路径/行号属observed_value；另问当前实现位置才增加source_location，两者可并存，既有源码权威门不变。

HMC §257补齐命名材料的任务域：受理的runtime scope/question与当前运行附件、查询、经代次复核的准备材料共同限定源码义务的适用域，不要求先附加文件或按后缀猜类型。私有上下文域只存在于脱离IR的策略副本，不序列化、不造观测或完成证明；准备检查遵守取消。旧repo软路由可被明确source-explanation=false细化，nil/true及独立源码目标、维度、实现/写入要求保原；直接lane、源码清单和共享authority保持同一规则。规范化exclude与required source_location同时出现是精确结构矛盾：给字段级修复提示，由模型完整重发，不自动改角色/策略。没有既存required因果维度时，通用schema冲突提示保持中性，不要求新增根因维度；已声明真实因果、工作/帧关系及自动补齐能力继续保留。

材料域/authority展示不等于混合源码预算竞争。HMC §257首轮全仓发现纯runtime软性默认源码lane误触发compact，导致原生唤醒和D/IO事实被提示预算截断；agent观察/工具交接与context证据两个消费者改用共享独立竞争判据：明确源码解释、已落地源码记录、精确/已满足的源码责任，或未被明确排除的CurrentVersionCheck。真实runtime/carrier前置仍保留，普通诊断和仅材料域不压缩为mixed；该判据只分配提示预算，不授权源码证明、根因或豁免取证。原纯Trace事实和真正mixed正控原样回归。

HMC §258进一步区分材料地址与用途：合法恢复snapshot的文件坐标不自动成为当前源码证明。普通完整读取须同时属于明确的runtime材料域且无当前源码义务，成功resume则提供独立的恢复用途见证；写模式和真正源码用途保原读取凭证。私有用途登记绑定本轮epoch与读取前后物理代次，贯通源码读取覆盖、确定性enrichment、ledger/aggregate支持和直接引用池；历史字段仍可读，重标为导航而非当前源码/当前量测/完成证据。任务重置撤销旧fork，换文件不能继承用途；文件名、后缀、裸JSON role或预算软提示均不作排除凭据。普通read的legacy soft源码兜底不因该格式自动取消，必须有真实恢复用途或更明确的结构化域。

**请求窗口生产与补查（HMC §213）**：`emit_analysis`只核验模型已声明的explicit短逐字引用，不扫描全文分类；明确单位的唯一字面区间可纠正端点并留审计警告，裸数字仅兼容已精确匹配的秒值，多窗保顺序/间隙/重复。不能唯一解释、未知单位或不支持的拓扑须修复为精确引用或既有bounded_selector，不能静默降全采集。成文前既有system补查空闲分支可重放当前成功同源view的原过滤条件，仅更换用户窗口；最多两次总查询（含C-lite预留），共用时限/跨度门，原目标因果补链优先。已有合格查询争用同一名额时，专用视图先于通用event_search，同档稳定排序；只有通用检索时仍可重放，不新选视图或增加权限。私有非JSON票据绑定物理文件代次及当前run，保attached提示原等级，新旧查询票据交叉核对；历史JSON/换源/过期/memo不能造票。结果只走独立system ledger，原模型探索不改、不把广查结果改名为主窗，不新增因果或原始读取权限。没有成功视图、非时间选择器、多源及预算之外的缺口仍诚实保留。旧inline附件fallback物化仅在逐字节相同才复用，避免无意义重写破坏来源代次，其它blob写策略不变。

**渲染框架/线程角色导航（HMC-12.1）**：`trace_query(view=rendering_candidates,time_start,time_end)`消费默认准备后的真实标记和线程名，按物理来源与已知TGID分组；进程未知时只保发射TID，marker PID不代替归属。ArkUI/Flutter/KMP/RN/Web及游戏、合成服务、GLFunctor线索可并存，无命中仍为未知，不默认ArkUI，不阻止帧查询。参考索引缺少游戏/RS/GLFunctor定义时明确 `unsupported_definition`，具备识别规则也不承诺完整帧解析。名称仅是柔性导航，不产生帧连接、线程关系、量测或根因权限。

候选总体先计数，展示按稳定来源/owner/框架顺序保最多32组合、每组合16种线索×4例；匹配次数是源行次数，不是帧数/线程数或严重性。候选、线索和例子的省略独立保留；裁剪索引仅描述保留范围，未知/歧义来源不跨代拼接。取消不发布半份结果。工具typed交接上限64KiB，finalizer按请求窗口/精确目标过滤完整候选、独立于主因证据池展示，最多4查询/64KiB；完整payload和原查询总体保留，不截名称、不把未显示成员判为不存在。SQLite公开默认准备及文本/单子源bundle路径共用同一引擎，真机原始格式覆盖仍按17.6/17.7单独验收。

**应用事务交接（HMC-12.2子能力）**：`transaction_handoffs`在完整冻结已发布单源中按`MarshRSTransactionData transactionFlag:[tid,seq]`与`RSMainThread::ProcessCommandUni`键列表核对提交和消费；序号保uint64精确文本。窗口、目标和展示限额不缩小重复键检查总体；同次消费的多事务分支分列，事件按端点去重，窗外端点只作交接背景。源物理行、发射TID、记录TGID和已观察生命周期冲突分别保留；状态只称观测内匹配、歧义、缺端或身份/先后未确认，不宣称原数据库全体唯一或永久任务身份。被默认转换拒绝的行不在当前观察总体内，完整来源补齐仍留12.2/17.7。完整EOF扫描最多保65536协议记录/32MiB，超限不发布前缀唯一性；最多展示48键、每端4例，并独立记录省略。结果以支持性协议观察送达finalizer，不加入唤醒链/根因池，不用邻近标记补关系，不把提交到消费解释为整帧完成、线程等待或GPU执行。默认文本/SQLite及identity单子源bundle共用此路径。

运行时图的支持判定复用authoring/emit/repair/post同一原生关系池，types通过工具启动时的一次性resolver接入，不增加模型字段。只恢复已请求且当前已校验关系可支持的图型，不从附件存在或业务名字授边；provider空结果不借旧wakeup兜底。精确源码图义务与纯源码问题不被运行时图替代，软探索建议也不阻断真实运行时关系。`observe`始终只是协议观察，不升级为调用、唤醒或根因。局部显式节点声明在库内规范安全标签换行并精确返回失败原因，终端兼容层负责转义与显示保真，本地依赖限制不向LLM教学泄漏。

`trace_query(view=resource_stack,time_start,time_end,pid/thread)`只展开同源资源事件与源帧；显式time_end右开，默认包络包含最后已观测点，单点可查但不生成持续时间，也不证明完整采集范围。源帧载体齐全、源深度缺口/重复/无效、未知符号、真实展开终点未知和展示省略分开。先全量统计，再展示最多40事件×128帧；typed交接8事件×32帧且JSON/文字各24KiB，最终最多4查询/64KiB。预算删除完整帧、事件或查询并记省略，绝不截断符号为另一个函数名；原始payload保留。跨查询相同身份冲突不选首个；inclusive末点不得借到用户右开边界。栈仅支持资源事件的业务调用位置线索，不固定max_depth-2或最深帧为业务叶子，不把资源生命周期当执行/等待时长，不授泄漏或响应根因资格。

§278同一入口的`event_statistics`在完整选中事件集上按owner、资源族/规范操作、subtype分组，再裁剪事件明细；逐组主体同样满足查询选择器。按事件start时间计入，只计显式释放，不从end_ns合成release，不推净存量。已知非负size（含0）精确十进制求和，NULL/未提供/无效/负数另列；只有heap/mapping声明bytes，扩展族保unspecified。统计group的有界交接另分配整组预算，完整总组数、展示省略组数和对应事件数分开；不截字段、不改完整payload、不拿明细预览当统计分母。旧载体省略process/subtype/statistics仍兼容。当前交付查询统计与有界交接，尚非最终答案的原生统计表；`native_hook_statistic`增量/累计/reset协议未证实，不做推测SUM。

资源导出覆盖分别登记`native_hook`事件和`native_hook_frame`帧表，区分源表总行、被引用帧、实际发布的去重源帧及逐事件重复载体数量；未知/无效/歧义字段按源帧计一次。未引用、所属事件未发布、非法callchain和未转换列显式保留；实际消费过的帧表不再同时列为unsupported，缺表/缺列/隐藏行身份及真正未消费的其它表不被全局隐藏。

所有已登记`trace_query`视图共用请求窗口默认值：来源准备/准入后，若两端均未填、没有行选择或business_span_ref，且当前附件或唯一typed preflight来源精确对应已准备采集，则继承当前请求唯一、已验证的显式时间窗（包括0起点），不添加event_search查找容差。任一显式端点、行范围、业务实例、多个窗口、无法确认来源及系统补证执行均不覆盖；没有适用请求窗则保原默认行为。有效查询与memo记录补齐结果，SUPP-CORE模型调用登记仍只读原始解码参数，不能把系统默认值冒充模型明确选择。此规则不放宽最终范围门，不靠问句关键词选窗，也不改变根因链资格。

**事件条件与展示范围（HMC §237）**：所有已接受`bounded_fact_set`的数值事件条件共用精确当前请求引文出处校验，清单与计数同等处理，不再被独立count/completeness分类旁路；真实因果探索和系统补证保持原入口。失败只返回原typed repair并要求真实重试，不静默删条件、不用预览抵消执行缺口。共享分析教学把Trace观测/上报窗与业务起止条件分开：后者即使带字面数字也可用`bounded_selector`，不继承额外header窗；独立要求两者时显式相交。Jank载荷ns与Trace同轴，但同轴不等于同一筛选属性；引文出处本身仍不证明字段/运算符语义。

事件查找保旧闭区间导航包络，原生查询记录、coverage、条件与行ID不改。已验证原生publication在建立展示合同后按源对应的请求半开窗选成员，正文、表格与无边事实图及分组共用该选集；宽查询不再整包排掉合法点。无命名线程的写作上下文也应用同一时间谓词，不用探索游标筛应用。窗外/时刻未验证与交接省略分开，未知量测仍有独立原生表，不借排序零值进入窗口；持久化JSON不恢复私有权限，选集不获得完整总体、成员完成、配对或因果资格。主体/进程身份仍走已有独立证据边界，不能把业务appid当发射线程。

有限事件清单的旧EvidenceFact点镜像共用上述成员谓词：仅从严格验证的原生publication桥按完整SourceRef（含query、payload、clock及tool-call）和同一物理行、上报点、事件类型匹配。只移出明确被见证为窗外的supporting/artifact-span点镜像；部分清单的缺席、未知时刻、不同源/查询、区间和因果lane不构成删除凭证。共用名册服务finalizer正文事实、native support及typed引用，原始ledger保持完整。混合调查叙述尚无预算后完整承载证明，不按存在原生清单就删除。

请求意图与材料可用性分离：分析阶段的scope、target（含无命名目标）和question声明在目录发现/二进制准备前保留，并继续执行原quote、坐标、目标和必填字段验证；它们不授予读取、来源或因果权限。不因暂缺材料将有限事实问题改成完整因果报告。无附件/preflight时，同turn私有`trace_catalog`中显式声明的成员查询计划可补齐窗口，但必须经正常来源准入、精确原件→派生物绑定、当前源代次校验，且该成员全部已声明计划的完整窗口等于请求唯一窗口。发现本身、普通查询历史、旧JSON、部分/冲突计划和同名异源均不构成窗口绑定；既有附件/preflight选择不由目录兜底。

**逐工件恢复（HMC-11.1）**：`trace_catalog(action=resume)`以显式当前授权root和snapshot_path重新准入历史名册，不遍历增加文件；历史参数按当前`trace_query`契约重验，旧结果/窗口声明/来源绑定不恢复权限。新计划全部待执行，包括旧成功项；历史运行与当前attempt分开保留。`trace_query`单独接收`catalog_query_ref`后展开精确当前计划，复用原准备、查询、事实发布和状态登记路径；自动补齐后的实际参数另存attempt，不改写原计划。当前恢复名册的私有执行标记与declared窗口权限分离；ref通过当前授权/schema/源代次检查后，多成员中单项准备失败可独立留账，不中止健康成员。普通重复查询、旧JSON、未知ref及未通过准入的成员不能取得该资格。取消后只用短截止清理上下文保存导航JSON，不再读源或执行；历史上限8轮及原8MiB上限不足时明确失败，不静默丢历史。保存仍原子、同run fork合并；历史JSON不能免除当前授权/代次验证，不支持零重算缓存授权。

HMC §247补齐自然读取入口：`read_file`成功、全行且实际显示未裁剪时，共用严格snapshot解码提供导航专用`next_call`；根目录及checkpoint分别通过当前host授权后才建议已有resume动作，不安装catalog或查询资格。历史负资格沿typed handoff到达extract/finalize，文件行锚只证明文件内容。长/特殊路径保完整JSON；超过通用refinement参数展示预算时不发截断动作。目录分页明确候选/当前计划角色，计划数、尝试数和工件—对象对数分开，后者不代表成员完成；query_calls只对应本页计划。分页/不完整/取消读取不拼接导航，实际resume仍重新准入；不从名称、旧success或mtime推导当前执行。

HMC §250让完整自动预读复用上述导航发布器，只消费已经实际显示的原字节及同一裁剪判定，不造`read_file`回执、额外读取或持久权限。当前执行视图在同一锁内取名册与私有登记来源：明确计划、重新恢复计划、仅观察到的直接查询分别标记；没有当前计划时预期覆盖未知，不把已查子集当全集。上下文、分页和导出共用该视图，历史attempt不计本轮，执行success不等于原生可用或用户任务完成。

HMC §259在既有24KiB目录上下文内提供紧凑执行导航：完整计划参数、来源、登记用途、当前结果、真实尝试次数/结果分布及最新引用仍在；完整重试正文只留原状态页和保存索引，不重复挤占后续待执行成员。查询按精确规格与登记用途汇总，source/path仅从规格键剥离，独立原件不合并；计数不是事件数或已完成采集数。`query_call`引用仍经普通`trace_query`当前授权、schema及源代次检查，不从JSON恢复执行权限。超大记录整行省略并计数，继续考虑后续记录；固定代表、未选成员、选择之后新计划分列，并为后者预留有限导航预算。不自动选view、执行或重选代表，不改变Trace补窗、因果链和原生事实资格；只在explore/extract/finalize呈现。

HMC §252保持`read_file`生产正文的banner/gutter及已登记字节为原样前缀，恢复导航只作为尾随说明和原typed Refinement交接。这样行证据索引、typed读取覆盖与实际送达凭证消费同一份正文；不通过寻找正文内部的伪banner或放宽grounding修补。历史文件字面行可作为该文件的证据，但不会因此变成本轮查询/测试执行；裁剪、部分读取、JSON回放及runtime-artifact来源边界仍按原合同校验。完整自动预读仍沿原共享导航入口。

**证据包导出（HMC-11.3，部分能力）**：`trace_catalog(action=export,catalog_id,export:{target})`使用显式包名，在当前host输出目录的`evidence-exports/`下发布版本manifest、确定性执行报告和当前查询原始结果副本；不执行遗漏查询、不复制客户采集原件或改写客户报告/源码。真实查询完成时私有登记结果的完整SHA/文件代次及producer输出根；JSON与历史目录不能恢复引用权限。每文件16MiB、总材料64MiB、512文件上限，超限整项标缺失不截字节；缺引用、旧/变代结果、未执行与生产截断均不签材料完整。临时目录完成后以持有目录fd的Darwin/Linux原子no-replace发布，同名外部目录不覆盖；其它平台明确失败。

HMC251在run私有状态登记实际变动的分支，仅在导出时合并当前计划/尝试/选择，原fork的查询权限与Snapshot不扩张。最多64活跃分支、32显式目标；保存用detached clone不占执行分支预算。输出根+明确target共享发布位置：同冻结内容且原输入/结果代次、manifest及全部成员SHA复核通过才复用原收据；新attempt/选择/来源变化返回原冻结收据与不匹配状态，不自动另名。复制期间当前集合变化不发布旧前缀集合；成功rename立即登记私有物理收据，后续取消/验证失败与已落盘状态分开。`ExportDeliveries`只读投影不恢复历史授权，每次消费仍重新授权源root及各成员。最终器上下文按整收据计数/字节预算展示，正常、恢复和raw降级答案共用独立系统交付区；不改模型Primary/Principal，不扫描模型原文判定已交付。执行记录不是诊断报告，材料完整不等于整个用户问题完成。

HMC252将上述host输出根从查询WorkDir分离：每次Run创建仅内存、不可JSON恢复的`ManagedExportRoot`，沿Bus/Agent/Tool/SubAgent共享，实际export才在`runtimeAnchor/deliveries/<随机本轮ID>/evidence-exports/<明确target>/`创建目录。不同Run同名目标隔离，当前fork仍共享原交付槽；无导出不产生目录，无host句柄明确失败，不回退客户目录。已创建根及祖先换件拒绝，查询临时清理与blob session prune不删除用户交付物；它们保留到用户明确清理，但不是备份或跨进程权限凭证。core显式root API、源/结果强代次与冻结包复核不变。

HMC253新增每Run与交付根绑定的私有`PipelineExports`，沿上述宿主投影共享且不序列化。受管pipeline中的合法export先返回原目标的`pending_publication`接受态，不创建文件/完成收据；同目标同活跃目录谱系去重，继续查询仍走原权限。既有`recordTaskFinalize`在全部回探/恢复结束后通过agent一次物化全部接受目标，再以同一最终答案交付屏幕、默认dump和显式报告；不是首次finalizer派发、静默计时或全部查询成功触发。终态逐项复核当前谱系和来源，沿原Catalog.Export取得最终活跃集合，不重查、不自动改名、不覆盖冲突。无接受请求/无答案不生成包；失败/取消有限留账，重复终态只复核已发布物。没有私有能力的standalone调用保持立即导出，stage字符串不能授予该能力。正文归属在追加前精确绑定，局部扩展Answer用于同次输出，不把交付尾部计入Primary/Principal或再次回放原附注；未绑定raw仍不可签正文归属。接受工具参数并非独立人类意图证明，自然遗漏export仍须另验。

该交付集合仅指同谱系已登记计划/尝试，`current_match`不是全工具调用覆盖证明。HMC254将当前私有准备凭证的精确query路径反查为原件登记坐标，完整校验来源/派生/成员代次及宿主原件授权，再匹配当前catalog原件；不改变实际查询路径、补窗、BindSource或Finish。相同计划每次真实调用仍新增attempt，改窗/对象单列observed，失败不伪装empty；任意manifest JSON、复制件或bundle内部成员不能借此继承原计划。未胜出分支独立新建而父侧未持有的catalog仍会在终态明确授权失败，不声称所有新目录均已合并。

HMC254的受管交付专用上下文区仅投递受信接受目标和实际失败/取消原因，不重放中途pending或已发布收据的状态、计数与路径；终态组件独占实际交付说明。原始工具接受收据和日志仍完整保留，无私有能力的standalone仍展示完整物理收据。此为该专区的上下文归属与降噪，不预测发布成功、不篡改模型正文；调查摘要仍可能重传阶段状态，本批自然A已证实此残余缺口，不声称整个最终器上下文已清理。物理交付和完整答案必须分别验收。

**原生结果不可变发布（HMC251）**：仅`trace_query`的完整payload和大raw保存边界使用完整SHA内容寻址、同目录暂存及排他发布；同字节已有普通文件经完整比较和代次复核后只读复用，不重写。真实查询仍各自执行/登记attempt，跨源身份和失败重试不共享权限；外部同字节换件仍使旧引用失效。非trace工具和附加原件修复路径保持旧行为。Darwin/Linux/Windows有平台实现，当前实测macOS；其它平台明确拒绝不可变发布，不降为可覆盖rename。

**显式最终报告安全覆盖（HMC251，有限回写子能力）**：既有CLI `--report-md/--report-html/--root-causes-out`仍授权精确路径，普通已有文件可覆盖、缺父目录可创建，不采用证据包的禁止覆盖规则。`SetExplicitReport`只读冻结旧文件SHA/强代次；写入复用同一最终BuildBody，经完整暂存→Sync→Close→再次核旧版本与父目录→单文件原子替换，失败保旧字节，成功才记录新SHA/bytes/previous。Markdown/HTML/根因文件独立，不宣称多文件事务。symlink保留并更新固定referent；已有多硬链接目标明确拒绝，避免静默破坏旧别名传播。此为发布前乐观版本检查，不是针对外部写入者的文件系统CAS，不提供备份、崩溃全局耐久性、Excel局部合并或manifest/终稿版本联合回写。CLI仍使用既有有限后台发布上下文，内部取消测试不冒称已接线运行取消；无最终答案不写MD/HTML，mandatory不可用根因信封保持原合同。

**代表样本与同规格对照（HMC-11.2）**：当前目录的`representatives`动作按完整规范查询参数、对象种类/标识/作用域及窗口建立精确查询规格组，只剥离物理source/path定位字段。软优先级可选未执行优先、失败重试优先或已知输入大小优先；稳定精确query ID打破平局，不使用模型措辞或相似度硬门。本轮选择冻结，执行后只刷新状态；新增计划另列，显式重新选择才更换名单。`representative_status`分页完整组/成员，选择清单独立保存为不可恢复权限的导航JSON；普通`query_calls`仍进入同一个准备/查询/证据发布路径，未选项仍可正常查询。同规格不证明跨采集同线程、同设备、同钟或同因；候选、计划、代表、未选、未匹配、源不可用/陈旧及超预算分别计数，执行成功/已查空/失败/待执行不互换。对照上下文优先保组和所选成员状态，原生值必须来自各成员的真实查询载荷，不能由代表外推总体正常或共同根因。仅同run clone/merge保留选择；历史恢复不恢复选择或旧成功权限。

HMC §291增加可选`runtime_artifact_work_profile`：当前请求声明`representative`及正整数`per_specification_limit`，或`exhaustive`且预算省略/零；引文仅核当前逐字出处，多语言数字由模型分类，不要求引文含十进制数字。未给代表预算时不推定此profile；它不借用答案基数、代码实现选择或因果义务。类型、schema、单源教学、局部重试/严格解码、Set/Get/Fork复制同步，未新增答案义务或修补owner。超工具容量的原预算保留，不静默截断。

HMC §292将目录页面、代表快照和完整保存索引统一到同一次detached publication union。新`saved_index`为内容寻址不可变原件，`saved_index_sha256`绑定完整字节，代表快照包含同一索引路径/哈希；`latest_index_alias`仅保兼容恢复导航，可随之后真实尝试更新，不是该代身份。同字节重存只读复用，冲突/取消不返回成功交付；多文件发布不宣称文件系统事务。合并发布不回灌执行fork，不从JSON恢复查询/来源/选择权限，后续真实重试和未选执行继续新增各自attempt且不改写旧交付。跨分支新见查询的导航调用仍须走普通源授权、准备和真实执行，不给当前fork不存在的快捷ref。

HMC §293统一普通`status`与代表页的发布字段：已有本轮私有选择时，两者都交同次`selection_snapshot`及其SHA和不可变`saved_index`；普通页保候选/查询分页、真实执行覆盖和query_calls，另交代表覆盖。`representative_status`仅增加详细代表/未选名册分页，不是拿同代材料的强制动作；两种status都不选样、不执行。无当前选择时不制造选择文件，历史恢复不授选择/成功权限，新增字段仍受原64KiB页面预算约束。

显式`trace_catalog(discover,request_plan:{view:...})`在当前目录授权后，消费已接受工作声明、用户明确线程/进程及唯一共同窗，生成完整普通查询规格，再复用既有登记和同次规格选择。view必须显式，进程适用域共用普通查询谓词；缺字段、比较侧/多窗绑定歧义、已检测的不支持process/view组合或容量不足返回导航pending，不安装部分计划。最多16规格、代表每组最多5沿用现有工具容量，当前不自动分批超限任务。plain discover、显式queries及普通额外探索/失败重试/未选执行均不变。上下文在目录产生前呈现任务导航，但完成与名册仅由当前真实执行账提供；计划生成不执行查询，不改原生总体、端点、Trace因果投影或自动补齐，也不从历史JSON恢复权限。

HMC §294将混形调用的失败说明改为结构化可选恢复导航。先复核当前目录授权及取消；仅discover/default与手写queries/representatives冲突、且既有typed compiler完整ready时提供`next_call`，保调用者显式root/recursive/view。候选不是等价改写：其目标/窗/预算来自已受理任务，不继承冲突手写filters或代表预算；若要保手写规格，可去掉request_plan继续原lane。其它动作、catalog/snapshot/export/offset坐标或缺字段/歧义/超容量不猜重试。失败仍无计划、选择、attempt或事实，候选实际执行时重新授权；JSON直接进入实际下轮工具消息，不能从旁路材料恢复权限。schema、工具说明与探索教学统一两入口，不叠加关键词门或禁止合法额外查询。

HMC §295在探索阶段工具历史压缩后的既有12KiB检查点内，优先保留最多3KiB完整`{tool,arguments}`导航行；当前首个生产者只从Mutable私有目录句柄提供普通status和catalog_id。按既有稳定顺序发布，超预算整行省略并计数，不截断JSON/ID、不增加150KiB历史预算；重复压缩仍替换同一检查点。导航不携带结果、选择、计数、发布路径或来源内容，不解析历史JSON、不读取源、不自动选样/查询，也不进入仅成文阶段。它是检查点时的定位，不声称当前测量或权限；普通status沿现有私有目录准入及候选代次检查，不新增物理root授权复验，真实查询仍走原来源/权限/代次门。旧代分支、JSON及reset不能恢复当前句柄，原Trace投影、自动补齐和未选成员合法查询不变。

HMC §296统一共享教学的适用域，不增加答案原文扫描或新的硬门。仅输出阶段的无工具规则区分“观察值/集合须来自上游”与“已发布精确操作数的合法派生计算”；后者必须保来源、主体、范围、单位和分母，且服从更窄阶段/量尺规则。预分析仍只复制原始量测，不自行配对或计算；最终成文的合计只适用于同总体、互斥穷尽且可加的分项，跨层、跨端点、预览外推和算术制造物理关系不获授权。历史任一探查的`CausalUnproven`仅提示该探查局部未证；当前成文上限复用已选观察ID的既有`TraceCausalClaimContract`。只有确有未证探查且上下文具备分析状态时，才额外编译该合同用于提示；硬合同、原生数值、投影和自动补齐不改。系统级答案骨架同步遵循当前合同，缺帧说明只在typed帧问题适用。`FrameEvidenceStatus`/`FrameFlowUnproven`仍有历史汇总适用域待审，不把这次一般因果提示修复视作全部帧教学闭环。

HMC §298补齐上述帧专用适用域：共享只读`TraceFrameEvidenceScope`按成功原生查询保留来源、查询窗、目标及自己的帧状态/边数，只有已选lead的精确`EvidenceID/MergedEvidenceIDs`可绑定当前投影。跨查询不取最大边数、不以任一present/absent或最后一次查询替代当前；冲突ID、无来源、无观察或多子范围无法唯一绑定时仅保查询局部说明，不伪造当前缺帧。混合当前投影逐个判定，只有全部精确状态一致才给共同状态；未提供端点包含性则明示未知，不猜半开/闭合。

实际Finalizer提示、逐投影窗口/综合说明及持久化coverage复用同一范围视图；当前选中查询稳定优先占用有界预览，原result索引及原始事实不改。非因果帧量测仍保留，并带自己的来源/范围；原区间包络、并集与span合计统计器不改。历史零因果行的帧流还可能携通用unproven：仅在typed帧路径且已有帧结果时，复用现行精确`TraceCausalClaimContract`，当前允许typed_chain/frame才不附全局降级句，历史局部限制照常展示；无合同、当前真absent与仅时序关系仍受限。普通非帧路径不增加帧投影编译。此处不选根因、不恢复权限、不改硬合同、Trace投影或自动补齐，也不扫描问答原文；真实自然问题是否触发历史冲突另行记录，确定性回归不倒签旧人工FAIL。

HMC §299候选将唤醒前等待量尺的精确操作数同源交接：producer直接保所选状态段起点、状态/终点、原件起行及匹配唤醒点，已知实际起点单列，缺失不补零、不从舍入时长倒算。独立`wakeup_measured_wait`展示载体绑定原事件与来源/query/payload/窗口/量尺；工具摘要、原生观察、等待摘要和成文事实行复用同一格式。量测区间与状态区间采用半开表示，容差匹配导致两者右端点不同则分别展示，不将尾部染为睡眠。源行号只作定位，不代替时间次序。缺失或无效载体仅撤新增展示，保原事件和值；实现未改单点Span、RuntimeWakeupEvent、图关系身份、因果算法、统计和预算，不将受信结果JSON恢复误当新授权，也不新增私有凭证或问答关键词硬门。**候选未进main**：唯一全仓出现结构pin、carrier分类及既有闭合睡眠实例public回归失败，后者原因未解；不得据定向保护绿声称投影整体无回归，完整状态见§299。

HMC §300在候选分支公开隔离上述睡眠回归：原生结果和ledger均保闭合实例，丢失发生于等值/主体/重叠的跨查询折叠；完整payload哈希变化只暴露ID排序依赖。共享测量域反证仅取已验证原生方法、线程目标、查询窗/过滤及来源与已知时钟，不使用展示文字、PartitionID或整个DTO序列化作为新硬门。通用/R1/V4折叠遇已知域冲突保独立行；R2及展示trunk在原complete-state-cover证明之后，拒绝对实际重叠且域冲突的成员猜测SUM/union。未知不是冲突，也不是新增合并授权；absorb保留全部真实贡献者来源，避免未知生存者桥接冲突。原IO身份、语义/状态凭证、合法不重叠汇总、Trace因果投影及自动补齐不改。公共业务夹具、逆发布顺序与附加展示字段测试保护同一物理睡眠集合，旧HMC232断言不放宽。

同批将`wakeup_measured_wait`按实际typed decoder登记为soft_consumer；独立锁定嵌套DTO，精确删除唯一新增字段可恢复旧外层schema hash，非整体重签。通用渲染仅为该可选DTO复用既有formatter和行裁切，保合法0秒起点、unknown、裁切与容差尾界；无效/缺失只省新增展示，不撤原边，不改变反射器全局零值规则。未直接修改运行时方法、根因资格规则或提示词；但全仓实际暴露保留行到下游候选的组合回归：混宽/精确窗原4项旁路变5/6，不能声称根因集合已被完整保护。统一发射夹具对新soft_consumer覆盖也未齐，原断言不放宽。旧失败封存不倒签；新源码快照位于仓外，封存Go源码加非编译后缀，防止`./...`与独立结构扫描发现影子代码。§300仅候选保存，未进main；模型图身份修补冲突与正文时点误述另留审计，定向绿不自动取得交付资格。

HMC §301候选把量测保真与主窗口根因资格分开：真实公共反例中，同一threadpool IO段分别由精确窗和两个宽窗量测，三份原生行都应保留；不能因物理段落在主窗内就把三个查询榜单都当作主窗根因。候选编译复用现有`TraceCausalProjectionPrincipalWindowAuthoritative`及`TraceCausalProjectionNodeMatchesPrincipalWindow`，与rank roster和修向算术使用同一准入。只有独立目标状态账户或已选唤醒路径确证主窗口时，明确异窗榜单才不进入该主窗候选合同；没有此主权、未知窗、仅展示量尺或合法同窗多board保持兼容，原rank donor窗口优先级及2µs表示容差不变。原projection、RankedSeats、MeasurementOrigins和全部ledger引用保留，不按线程名、等值时长、候选条数或问答关键词去重，也不改CandidateID。原四项公开合同、双源同名、逆查询次序与HMC232闭合睡眠断言不放宽。

同批严格字段普查改用真实公共TraceQuery补发射可选等待载体，原membership/census断言保留。新夹具还暴露已存在但未登记的IO `root_cause_eligibility` note：按实际无人解析的展示用途登记为`display_only`，生产字节仅换同值常量；`wakeup_measured_wait`继续是`soft_consumer`。缺失/非法/错来源的可选等待字段仅撤新增展示，未知实际起点不补零，不撤原唤醒事件。该批没有改投影折叠、统计、预算、提示词或自动补齐；旧图主体重复、正文误述和采样解释债仍须各自验收，候选测试通过不自动取得main交付资格。执行与人工结果以§301批汇总为准。

HMC §302候选在成文量测交接内分离“显示内容”与“查询身份”。原完整publication预览key不变；只有当前私有原件凭证有效、合同表未改，且不同查询身份的完整列/行/Notes、量尺、主体、窗口、物理代次及总体元数据一致时，才共用一次显示内容。每个原始`observation_id/view`仍单独发布完整query receipt、来源标题与成员/总体信息，内容字典ID不能用于答案绑定、合并分母、获得因果或完成权限。JSON恢复、memo、换代、冲突同selector、仅预览相同而尾部不同，以及请求局部投影均不能借此取得复用资格；采样和事件专用通路不变。

共享内容沿用原128行分配及96KiB明细/16KiB导航预算。完整Notes通过已有精确文字字典引用，不删中段；先暂存定义，再同时检查明细与完整导航能否发布，成功后才登记可引用内容。预览保实际源行索引与省略说明，后继selector只能继承实际已发布行数；零行或部分预览不签全集，预算失败不遗留“已登记但未发送”的note/query/body引用。原始ledger、查询结果、候选身份、Trace投影和自动补齐不改。公共同夹具只证该交接31,850→31,157字节、30→10预览行和18→27完整展示凭证，不外推整个INIT或付费token降幅；独立并行度/通用ledger重复与调查解释冲突仍待验收。图角色与原生lane缺精确身份证据时继续未证，不以名称拼接或部分匹配放宽旧门。

HMC §303候选为调查解释单元增加可选`native_refs`，引用当轮已选`observation_id/view`的原始零基行索引。公开完成入口按当前原件凭证和完整表/Notes校验，私有绑定不经JSON恢复；Finalizer重新绑定来源代次与查询范围后才标记地址当前。动态schema只发布有界完整selector分支，引用、解释、限制和状态共用原900/1800字节整单元预算，不复制测量值或扩大原生展示预算。合法引用只证明地址，不验证自由文字、算术、根因或任意图注；旧`support_refs`仍是不授信定位，独立解释与旧兼容路径保留。业务窗/查询窗及31ms解释的实际正确性仍须人工验收，不从问答原文关键词设门。

同批经典PCAP入口按内容magic经共享准备保留原二进制，`trace_query view=packet_inventory`只接source/path和有界limit，不把Trace时间/线程过滤套入epoch抓包。流式扫描保实际只读文件代次，每包最多读取4KiB解析前缀、最多保64条预览；完整记录计数与预览省略分开，重复字节保独立序号/源偏移。原生summary/members/distribution复用既有raw-fact展示凭据，未建立Trace时间窗、线程、会话或因果关系。完整文件扫描不证明捕获无丢包；坏尾保partial原件且不签完整成功，合法空捕获保零记录与未知时间，不支持PCAPNG不得当空捕获。网络会话、流身份、跨源校时和更广材料验收仍开放；活跃WAL生产NO-GO不变。

§303仅保存候选，未获main准入：正式PCAP CLI在共享准备后仍被Orchestrator的旧文本准入以NUL拒绝，局部加载器/工具测试没有跨越该门；全仓另暴露透明转发新增依赖的严格类型检查失败、专用view缺指标合同。后续须以受信材料的查询域分派准入并补实际输出的metric/epoch时钟描述，不能将全部binary免检或借用调度指标。业务Trace正式正文的窗口/31ms表述改善，但新非空native_refs未触发；图精确lane与业务角色绑定/修补失败后安全隔离，不能据数字正确宣称完整交付。原失败与冻结边界见§303批汇总。

HMC §304候选将物理准备选择的读取域保留在`TraceMaterial`私有字段：零值仍为Trace文本/束，经典PCAP头验证后才签packet域。共享`ValidateQueryMaterial`在前后校验完整材料代次、精确预览，并对持有的包文件重新验证实体头；完整包记录、partial/空捕获及实际查询成功仍由原生工具决定。附加Run、typed命名准入和Coordinator复用一致，不用扩展名/正文决定豁免；packet不选Trace sibling universe，自身源代次仍完整绑定。旧Trace完整束与文本门、取消、陈旧失败保留，JSON不能恢复该凭证。

包结果使用`tracequery.Result.packet_inventory`的独立`tracewire.PacketInventoryResult`，原始代际凭证只留在`pcapinput`，删除无必要的跨包透明转发。独立指标目录指向实际持久化字段，分别描述文件大小、捕获长度、原始长度、完整计数、有限成员和原生epoch时钟，不填Trace时间/线程或event_count来通过结构检查。空捕获没有时间字段，坏尾只能保有效前缀且不签完整观察。

图的软展示仍以物理事件覆盖数优先；同覆盖时优先已发表线程/进程身份更完整的整组查询，再用原稳定顺序打破平局。评分只影响提示抽样，不改变完整凭证池、精确实例硬门、关系或根因资格，不逐端点借字段，不把未知进程与同名/TID已知进程合并。依据是参考仓`wakeup_chain_index.py`保留`from_itid`的实例身份设计，而非靠图标签猜主体。孤立主体原子修补和自由文字解释仍按独立验收结果留账。

HMC §305候选补共享结果的精确结构演进见证：只逆转唯一、已审查的可选`PacketInventory`字段后，必须恢复旧完整字段类型/标签/顺序哈希，所有历史expected hashes保持不变；新增六类包DTO另锁结构与真实渲染。包字段复用已有精确原生DTO渲染，必需零值/false、可选nil、精确epoch及原行预算各自保真，不显示未执行的Trace计数为包零值。

附件展示复用当前`TraceMaterial`的私有准备分类和完整文件代次，区分原件、查询材料、预览封装大小；展示快照不能授权查询或经JSON恢复凭证。CLI、REPL及最终MD/HTML共用同一formatter。只有已观测的同代原件可将请求卡与准备卡合并；派生Kind/Carrier权限含义不改，源换代、查询同路径换代、异源和子成员不能借同名合并。真实空成员须由已绑定代次或成功有界只读证明，缺省/声称零但缺文件仍为未知。参考`skill_executor.py`实际文件大小与摘要分离的意图，但这里沿用已有代次而非新stat冒充旧凭证。

代表时间窗表只提供已发表发生记录的定位包络，不另作成员值可加性裁决；小计服从已有明确成员和量尺，不能扩展到其它成员/方向或把聚合量当单窗时长。公开查询→发射→修补回归保留原生两成员2ms合法小计及完整ledger/查询/权限，不扫描或改写模型正文。§305唯一全仓仍FAIL：新增生产tracewire导入违反原诊断边界，且上述候选说明丢了B1688所保的包络重叠/不可直接求和限定；下一批须保两者而非放宽断言。旧8项结构失败本轮PASS，不掩盖这两个新接缝。两例机器2/2，人工仅只读登记限定负向PASS、PCAP完整正文FAIL，候选不进main；详见[批汇总](../eval/parallel_selected_summary_hmc_registration_pcap_metadata_20261028.md)。

HMC §306候选先闭环§305的两处接缝：诊断渲染从`tracequery.Result`的精确字段路径取得已审查包DTO，不新增生产导入、不按包名/类型名或递归形状自动授权未来类型；定位说明同时保“重叠包络时长不可相加”和“明确成员、同量尺的合法小计”。旧导入边界/B1688原断言在唯一全仓通过，历史失败原件不改签。

新增`packet_flows`只表示同一物理来源代次内的双向端点组合，身份包含链路、接口已知性/值、VLAN栈、IP版本、协议及规范端点；A/B不是客户端/服务端，组合不证明连接/会话/请求。共享PCAP扫描每包只读4KiB解码前缀，聚合上限4096组与展示上限64组分离；先聚合再按captured帧字节排序。分片、未知端点及不支持协议逐原因留存，超组预算/坏尾保partial、全局组数未知，不签完整或全局Top N。captured/original帧字节、方向和epoch观察范围独立保真；不继承Trace窗口/线程过滤或因果权限。原生summary/members/distribution复用同一有界受信发表，不重抄长内部ID。`Result.PacketFlows`经唯一精确逆变换恢复§305完整结构哈希，旧字段类型/顺序/tag不放宽。

§306仍不具main准入：唯一全仓97包PASS/1FAIL/12无测试。双视图长导航增加138B，使既有640B附件预览在真实长路径下由621B增至759B，准备硬失败；不得靠增预算、截来源或放宽断言闭环。另一已证适用域缺口是目录可枚举packet视图，但`tracediag collect`仍走文本索引/`tracequery.Run`，只有工具入口有PCAP分派；渲染测试不能代签执行入口。两例普通CLI机器PASS、完整人工均FAIL，原生PCAP方向表和Trace局部图有限通过。真实Trace还暴露`SchedulerLatencyItem`混带片段区间与全窗CPU busy/idle等量测，后续须按来源窗分层，不只修37.5ms单例。原生事实、调查摘要与自由成文解释仍独立验收；无关键词门，Trace投影/自动补齐、WAL生产NO-GO保持。详见[§306批汇总](../eval/parallel_selected_summary_hmc_business_pcap_flow_20261029.md)。

HMC §307候选将共享准备预览拆成不可分的必需包络和按优先级整单元加入的可选教学。完整来源、原件大小、仅验证头/尚未查询的状态、原生时钟与两条合法JSON导航必须同时容纳；预算不足仍以typed错误拒绝，不截路径/JSON/UTF-8、不增加640B既有预算。重复教学增长不能再阻断本来可用的材料；PCAP完整计数、坏尾与查询完成仍须真实原生执行。

共享32个view的容量表显式登记`indexed_trace`、`streaming_trace`或`streaming_packet`执行类别，目录教学和`trace_query`、`tracediag`、indexed Run准入从同一合同派生；新增未声明/未来类别没有默认权限。目录可枚举不等于任意入口都实现：packet当前只有原生工具入口，诊断脚本在读源前明确拒绝，不能落入文本索引后把无结果记成功。四个Trace流式恢复入口也先核源域，保已知Trace重视图→轻查询恢复，不把packet选择静默改成Trace查询。真正PCAP脚本适配仍为06.1开放项，不以拒绝边界冒充完整接入。

`SchedulerLatencyItem`与`RunnableContextSummary`新增可选`ContextScope`，显式保查询窗/行范围、半开等待段、两组字段归属、CPU忙闲可用性及其它CPU空闲的`cpu_ms`单位。原五种整窗标量、JSON键和值不变；局部压力只能消费该等待的真实竞争重叠或原有精确约束，整窗忙闲/其它CPU空闲不再单独铸局部压力或亲和性推断。原生摘要与既有display-only notes分别携带范围，旧无scope载荷保持unknown，克隆不共享可变slice；没有新增文本消费者或关键词门。精确结构逆变换保全部历史哈希，Trace投影、闭合睡眠、优先级重叠及自动补齐不变。

有界成文不是原件替代：完整业务上下文145行中背景记录排名80，被32行预算合法省略；原JSON与查询身份仍保留。单次精确目标公开查询自然入选后，五种背景量尺范围能进入中英真实成文提示。不能把前者误计为事实丢失，也不能以摘要512/180字符上限要求原始JSON损坏；是否回答正确仍按实际自然评测独立验收。§307冻结、全仓、限定只读负向轮换及未触发范围见[批汇总](../eval/parallel_selected_summary_hmc_scheduler_registration_20261029.md)。

HMC §308候选分开IO查询发表身份与根因投影身份：前者保留每次查询的原selector、窗口、原件和数值；后者只在真实rank生产者已解析同一TID/TGID、同物理源代次、同请求端点、同闭合区间/量尺/榜单时复用一个席位。解析目标为进程内私有字段，连同完整观察签入来源快照，修改或JSON恢复均不能重新取得权限；未知/异源/不同请求及RQ/BIO仍隔离。没有改写原始payload，也不按名称、持续时间或文本关键词推身份。原四根因、闭合睡眠、链上优先级关系及自动补齐不变。

同批`tracequery.StreamPacketQuery`成为原生工具与诊断脚本的共享包查询引擎，保旧三字段JSON包络和完整/partial/空结果语义，私有收据绑定payload内容和实际只读源代次。`tracediag`的v1/v2静态packet脚本经宿主注入的共享准备器执行；只接原始经典PCAP，不转换、不给Trace坐标/发现/混域步骤权限，indexed Run及Trace恢复仍拒绝packet。每步前后与最终发布复验同代源，报告先缓冲后发布；哈希按64KiB块响应取消和读错误，不以占位符签来源。64条预览和完整聚合分开，max_lines只限制显示，partial保原始事实但计步骤失败。新模板与零模型公共CLI验收单列，不等于模型自然选择了脚本，更不代签会话、跨源校时、完整06.1或最终解释质量；候选冻结/验收见§308批汇总，WAL生产NO-GO保持。

§308终态为唯一全仓零FAIL、固定两例机器PASS/完整人工FAIL，候选不进main。真实静态脚本仅签已发表字段和完整统计，流报告实际29整组＋1局部，不把原生64预览成员冒充最终全部显示；不同查询摘要的预览数量与本文显示量还需分离。新发现的共享成文接缝为`no_sched_data`统一变成缺唤醒status，以及自由派生的错member时间在Known Facts与原生正确时间并列；两者保原始失败进入下一批，不用词面硬门消除合法计算/已证关系。图修补重复主体和PID/name自然未触发独立留账，详见[§308批汇总](../eval/parallel_selected_summary_hmc_business_pcap_script_20261029.md)与[人工审计](../eval/parallel_selected_summary_hmc_business_pcap_script_20261029_manual_audit.md)。

HMC §309候选把缺测说明按已有生产类型和证据域交接：`missing_wakeup`只限制某睡眠实例的匹配唤醒；`trace_gap/no_sched_data`只说明对齐范围没有调度区间；`no_eligible_wait`说明无区间达到该查询最小时长。缺测对齐范围未发布则保持未知，查询坐标只作导航；未知类型不回退成缺唤醒，独立已证完成身份/唤醒/量测不撤销。此为display-only交接，不改查询/排名/因果权限，按完整真实来源凭证去重，不按同名等值推身份。实际A成文已命中并保31ms闭合睡眠、35ms请求驻留及2ms合法小计，但图主体覆盖校验要求的未证边界仍与已证箭头冲突，完整人工FAIL。

同批read_file候选在最终banner/gutter字节预算之后计算完整可见行，不用blob包装坐标给原件分页；原件可读、原件引用保存、runtime身份和真实总行数独立保留。零完整行目前返回typed预算失败、无源码完成权，合法其它行/结构化取值仍可继续。**这不是已验收的最终兼容方案**：唯一全仓旧`DispatchRepositoryReadVersionPublicPreview/one_truncated_line`要求成功预览且非完成的coverage，本候选失败/无coverage破坏该合同。下批须在不授未见字节权限的前提下分开可读性、展示完整性与版本读取完成，不能放宽旧断言。本批冻结后不改、候选不进main。

§309两例机器PASS/完整人工FAIL；B完整采样事实已进入真实INIT，但正文仍误把簇间隔当持续活动，并以局部事件预览截断否定完整聚合。调查错误单元未实际转交者不得指认为本轮终稿来源。原生已完成、预览可见、自由解释和因果资格各自成账，保合法计算。冻结/唯一全仓失败、独立审计及候选收据见[§309批汇总](../eval/parallel_selected_summary_hmc_business_sample_only_20261029.md)；06.1后续按原有限合同收口整组报告预算，不追加会话/跨源校时或自然选脚本退出门，WAL生产NO-GO。

HMC §310候选恢复read_file的旧可读预览合同：文件IO成功、完整可见行、原件持久化与源码完成权限各自表达。零可见行仍Success=true，源码载体保路径/RawRef/真实总行数及0/0范围，但无行观察、无跳行导航、无完整版本权限；runtime身份仍独立。extractor、观察账及调查成员支持均只接受实际正坐标，不能从RawRef中恢复隐藏字节为证据。完整已知空文件例外保文件级0计数，不虚构第1行；观察账贯通原RepoRoot，使绝对请求路径与相对coverage同域。旧成功预览断言不改，公开旧实现overlay证实隐藏成员错误闭合，修后保visible/empty正向。

同批图区分业务角色映射尚未证明与原生事件关系已证明：原精确参与者门不变，正常发射通过后只对当前图块内可见、精确端点、私有线程凭证合格的关系签display-only收据。收据绑定图、锚、边界及选择的完整快照，内存clone保留、JSON不恢复、变更失效；不借兄弟块旧锚或标签猜身份。共享INIT/修补教学允许既有lane保业务首行与完整线程次行，但未证角色仍需明确披露，不新增因果/完成权限。实际自然例已触发新边界说明，但atomic ensure_visible的前置身份判定与full Emit首行投影不一致，拒绝了所教多行标签；该公开原件留作下一批RED，当前不称完整图交付通过。

PCAP报告复用原完整DTO与原预算：分类/未归组先行，记录或流成员的全部字段路径组成不可分物理行，转义内嵌换行；不增加64条原生预览或450行上限。已有步骤终态行分别登记原生预览、实际写出的完整成员和省略量，计数来自写入位置而非扫描文本，v2不新增预算外行。查询complete/partial与展示省略不混，原件字节、帧字节、epoch、端点方向不升格为会话/业务/Trace因果。固定双例、唯一全仓及候选验收结果以[§310批汇总](../eval/parallel_selected_summary_hmc_business_registration_pcap_budget_20261029.md)为准；旧失败不回签，WAL生产NO-GO。

HMC §311候选统一完整图提交与局部修补的可见身份投影：`diagramParticipantEndpointExplicitlyDisplaysIdentity`复用既有`diagramEvidenceLabelSymbol`／`DiagramPrimaryVisibleIdentity`，允许精确业务首行后保完整原生线程次行；原整标签及代码身份兼容路径不变。不匹配近似前缀、推测限定或藏在次行的业务名，也不扫描问答关键词。该判断只证明显示身份；当前修补引用、同块指纹、唯一声明、精确端点/关系及未证业务映射仍由原独立校验负责，不能靠标签铸造线程对应或关系。局部改标签不动原节点ID、notes、边、锚点及其它块，最终仍经过完整发射校验。

公开工具回归由真实分析/原生查询产生拒绝，再由测试helper按生产类型构造当前修补凭证；它不是实际模型重试循环。自然入口、完整答案及08.3在途统计有限合同由本批原双例独立验收，见[§311批汇总](../eval/parallel_selected_summary_hmc_business_io_identity_20261029.md)。不把原生统计或正确表格代签自由解释，不修改IO扫描算法、Trace因果投影或自动补齐；WAL生产NO-GO保持。

HMC §312候选把独立查询发布身份与原生事实的展示复用身份分开。thread_timeline/CPU频率producer对保留的完整原生结果及完整投影签仅内存凭证，三个不可变私有字符串绑定native/projection/record；后置只允许既有source/clock装饰，不重签改过的事实。当前原件代次/原路径/线程/时间窗和端点/行范围/clock/表字段及注释继续精确绑定；只从比较键排除独立query/observation/payload定位符，原记录与原件不删不合并。JSON、memo、取消或换代不获得此权限，显示相同不等于全集完整、任务完成或链上因果。

共享预算和显式selector映射复用现有RuntimeMeasurementDisplayKey；完整原生表只显示一次，独立引用保留。显式模型简表或diagram不能代替完整原生表，不按手写表格文本做模糊去重。公开8查询、显式2selector路径及窄race通过；自然例仅见至少两个selector→一表，不扩签CPU/所有组合。

**§312当时未过验收（隔离回归已由下文§313修复）：** 唯一全仓旧量测域隔离针失败。直接json.Marshal(TimelineResult)把provenance-only MeasurementDomain也纳入native指纹，使原合同仅允许MeasurementSources变化时ObservationRecord发生额外变化。private字段不入JSON不等于可以违反元数据隔离；四个其它view的JSON往返丢private timeline不能证明活体路径安全。当时的后续方案是在producer值拷贝的显示等价输入里精确分离该元数据，同时保完整原生字段、原JSON/MeasurementSources及所有源/范围/权限绑定；不得放宽旧断言、从JSON恢复凭证或删任意ID字段。

§312两例真实执行、完整人工均失败；原生表的局部正向不替代全答案和11.2完整代表合同。系统附加线程合计6/41.5ms已在前批存在，§312当时尚未定位其上游来源/量尺，具体诊断更新见下文§313。代表选择普通status的同代三元组可作审计输入，不要求特定动作名，但event_search计划不能由后续resource_stack extra改签。该批冻结后未修代码或重跑，当时证据与队列见[§312批汇总](../eval/parallel_selected_summary_hmc_display_representative_20261029.md)。main与WAL生产禁用边界不变。

HMC §313修复上述§312量测域隔离回归：只在producer值拷贝的显示事实哈希输入中分离`MeasurementDomain`，原生JSON与`MeasurementSources`照旧保完整来源元数据，不改变原对象、其它事实字段/精度/私有见证或当前源/窗口约束。旧B1638断言原样RED→GREEN，新增五活体view多元数据正例与真实事实负控，唯一冻结全仓通过；不再以JSON往返丢私有字段的绿色叶子代签活体覆盖。

同批定位原始段合计量尺：`summarizeWakeupCausalImpact`所给6/41.5ms是所选原始状态段的正确总量，不是业务/查询裁剪后的某状态总量。`ActualWindow`是这些原始段的定位包络，不必证明连续执行。共享树/摘要仅在该范围已发布且有限、非负、递增时说明原始段总和/范围/可能混状态；不新增数字字段、不逆算范围、不修改累加器、原值或合法小计。缺失/非法范围维持旧兼容文案，这个窄片不宣称已完成所有未知范围教学。自然恢复稿已命中新说明，整体图/正文仍FAIL。

§313代表规格审计确认当前schema已有view枚举，模型显式选了event_search；没有证据证明编译器丢弃已受理resource_stack。原查询总体、右端规则、选择身份与独立额外查询不可互相代签，普通status的同代index/snapshot可审计但不保证语义规格正确。已有错误runtime binding与只改可见声明的局部修补之间出现可复现候选，下一批应查fresh lease/失败基准/绑定动作，不放宽当前身份验证或猜长ID。事实已足的正文跨源/窗口/关系误述留账；参见[§313批汇总](../eval/parallel_selected_summary_hmc_display_spec_representative_20261029.md)。完整能力新增0、候选子能力2组，53开放不变；该批当时的main及WAL边界不变。

HMC §314按用户后续明确指令在main工作，候选历史已快进合入；不改变产品自身worktree、审批或禁止自动合入保护。图局部修补为原visibility `ensure_visible` 增加有界、显式的可选 `native_participant`：仅对唯一已声明但当前原生绑定缺失/陈旧的selector提供当前native lane枚举。旧display-only操作仍不改绑定；当前block fingerprint、participant_ref、唯一声明、原selector与原生身份共同校验，只替换目标selector及作者显式显示标签，不改变节点ID、其它selector、notes、messages和事件锚。合并后继续走完整发射的端点、关系和未证业务映射校验；不得用相似ID、业务名或隐藏文本猜绑定。孤立主体操作不接受此字段，不能借该分支扩大为全块替换。

代表选择交接通过纯 `ExecutionView.RepresentativeNavigation()` 关联同代完整规格和执行记录。选中与未选成员均携带 `specification`、`query_origin`、`attempt_outcomes`，保view、主体、窗口端点及完整参数；query/catalog/artifact/revision/source/latest-attempt不一致时不拼接。完整有序attempt仍留原saved_index，不无界重放到prompt；24KiB上下文及64KiB/16条页面按整成员保留并披露省略。导航不授事实、选择、完成或因果权；同一路径另一view的成功不能代签代表任务。自然例新8行交接已到场，但模型选择thread_timeline而非原resource_stack合同，完整11.2仍开放。

评测请求关联统一复用字节保真的 `eval/request_intervals.py`：没有request ID的重叠组在已证归零前保持歧义，未知model/非法时钟不替其它请求排空；使用正式spawn记录的时区偏移和整数微秒，不从进程重叠推断模型请求重叠。解析诊断、真实进程终态、机器判据和人工验收分开。

HMC 批次的冻结清单、全仓统计、双例同起点启动、请求重叠与封存复验统一由仓内 `eval/hmc_tools/`（纯标准库 Python，用法与批次顺序见该目录 README）产生；这些工具不调用模型、不读取凭证、不读取问题或答案来作判断，也不写结论。

§314冻结后唯一全仓98包PASS，图公开RED已闭合；自然A保3主体2唤醒/上CPU及50/52、31/35、2ms和47背景，但正文/图完成点与唤醒点混写、调查advisory与原生运行区间冲突仍FAIL，新显式重选未触发。两例完整人工0/2，不以正确表格或本地回归替代整答；详见[§314批汇总](../eval/parallel_selected_summary_hmc_repair_pairing_representative_20261029.md)。Trace因果投影、自动补齐及原查询总体不变，WAL生产NO-GO保留。

HMC §315统一调查单元的原生引用状态：Extract不再因没有成文发布收据而固定传入false，而是与Finalize共用当前受理凭证及精确source/query/table/row重绑。地址当前、行实际发布和解释正确是三件不同的事。共享预览逐单元标明`current_exact_rows`、`unverified_address`或`no_native_row_address`；无引用的业务线索、合法计算及阴性分析原文仍保留，不借同一handoff另一单元的引用取得事实权。状态与原JSON、边界作为一个整体占用原预算，原七单元容量、旧前缀和兼容解释不变；不从support_refs、数字或邻近时间猜原生绑定。

当前地址只证明原生行地址及其源/查询/表未变，不验证自由正文、算术、事件关系或图注。JSON恢复、源变代仍不能恢复私有权限；未绑定的完成/唤醒时点混写和运行区间误述继续人工验收，不把本次接线修复说成自由文本语义校验。原Trace因果投影、自动补齐、量尺及图关系门均未修改。批次收据见[§315批汇总](../eval/parallel_selected_summary_hmc_temporal_registration_20261029.md)。

§315自然Trace的typed交接修正后曾受理，随后legacy完成受理；既有直接完成/fork合入有h=nil退役旧handoff合同，最终INIT未进入新状态显示分支。缺少逐fork私有状态快照，不将这条观察链冒称唯一退役时刻的证明。退役原意是防止旧权限继承，不能为了保说明而无条件恢复全部旧摘要；多生产者的当前事实交接范围需公开对偶复现。图修补的opaque引用与精确主体映射目前分处schema/delta，本例模型猜序错配后未完成图，恢复车道保原生表并隔离未验图。地址状态公开回归、完整自然答案和只读登记有限负控是独立验收轴；A完整FAIL、B负控PASS不关闭父项。

HMC §316将完成决定的累计代次与当前活跃决定的归属分开。公开工具→完成→Reset→fork合并双向复现了新原生交接丢失和旧同名交接未退役；独立复核又补嵌套分支与父后来更新的组合。`investigationLiveCompletionGeneration`是私有精确整数：两个接受完成入口赋值、fork复制、真正自有live决定按父合入前代次加相对增量映射、Reset清零；系统exhaustion只推进累计代次，不制造live。仅有累计增量不能将继承的live标记重写到父状态。

合并运输克隆当前累计代次的私有接受记录，不借消费者因其它live决定而暂不可见的nil推断退役；真正legacy决定仍显式退役。原生交接的接受尾及消费者均检查活跃决定同代，相同reason文本不替代决定身份；正常Reset后才显露合法retained交接。工具说明继续只有活跃同代完成权，不获得原生交接的Reset保留语义。JSON不恢复私有印记、源/查询/表/行仍逐次重绑，原生事实与Trace投影不随说明归属退役而删除。此修复不是正文语义裁判，也未证明§315自然日志必经新复现分支；完整能力、公开生命周期回归及自然分支覆盖分别验收，见[§316批汇总](../eval/parallel_selected_summary_hmc_reference_scope_resource_20261029.md)。

HMC §317在完整非Windowed索引的状态切换汇总收尾处复用既有物理末端保护。只裁没有真实结束事件的开放尾，不改调用者查询窗、真实wake/switch关闭时点及计量分类；五类活动状态一致处理，终止状态不补尾。完整工件的Size、末端与全源顺序资格仍按原helper判断，兼容未设置时间标志/无来源凭证路径不新增权限。共享window_stats/wakeup_chain/root_cause_rank消费同一修正，不能称纯展示且不影响任何排名输入；原4项排名、闭合睡眠31ms与请求驻留35ms、合法小计2ms及47ms背景另有旧针保护。

窗口化索引的LastTs仅为保留事件范围，即使继承完整文件的Size/单调证明也不能作为物理EOF。公开冷/暖反例在草稿中证明直接复用会裁短合法测量，故本批明确不接Windowed；真EOF缺口和旧timeline相同接缝继续留账。后续须使用同代、每源、完整扫描的独立私有覆盖记录，不能把锚缓存前缀最后时间或合并后排序证明升格为EOF；开放尾仍不获得真实关闭/因果权限。

本批自然例使用0.999–1.051窗，没有跨出工件末端，因此不以正确36.5ms睡眠表代签新裁尾分支覆盖。IO完整配对并发与独立发起计数仍由原精确sweep负责；四表已发布正确数值，但raw量测受信端点未传共享标题，出现标题未知与原生半开注释冲突，尚未修复。正文/图的完成时点、跨线程包含关系和设备状态解释继续人工FAIL；不增加自由文本关键词门或代写模型结论。唯一冻结全仓98包通过，收据及未闭环范围见[§317批汇总](../eval/parallel_selected_summary_hmc_tail_io_inflight_20261029.md)。

HMC §318补上§317未接入的窗口化源末边界：每源私有账本与锚缓存按值携带物理路径、完整文件代次、完整扫描资格、有效事件存在标志及其最大时间。仅真实文件从字节0扫到EOF、取消检查与已打开文件/当前路径同代核验通过后发布；普通流、旧前缀锚及仅顺序证明不能签发。合法零时间与无有效事件分开，注释/残缺头不延长边界；混合typed时间域、非法CPU/TID事件头、多源及非identity时钟仍保守未知，不用合并后最大值冒各源覆盖。此私有证明不序列化成模型权限，不授采集完整、真实关闭、因果或查询全集资格。

冷索引、完整索引导出、精确缓存及锚路径共用该记录，保原全局Size/顺序资格及旧无ledger完整索引兼容。timeline不再用局部LastTs二次覆盖测量端；状态汇总、CPU及根因缺口消费相同来源边界。查询窗和已闭合31ms睡眠不改，31ms线程睡眠不混35ms请求驻留，原4候选/合法2ms/47ms背景由旧针保护。解析热路径复用原严格header的submatch与leading-prefix结果，避免逐行重复正则；原分配上限55不放宽。公开对偶、相邻/race与唯一全仓通过。自然两窗四账正确，但实际均非Windowed，新窗口化自然覆盖仍NOT_TRIGGERED；业务树自身计量解释及业务实例到图请求身份的交接继续留账，见[§318批汇总](../eval/parallel_selected_summary_hmc_windowed_business_tree_20261029.md)。

HMC §319为已证业务包含关系补请求主体的精确身份交接。真实trace_query在来源规范化后一次性密封当前predicate的完整行摘要，挂在既有私有TraceQueryWindowReplayRef；JSON不携带，编译器不从编辑后的ToolResult重签。沿原current-source/replay检查来源、查询与消费者同代，4096行是新桥资格上限，不截原事实或已有关系。完整未裁库存先于目标选择；孤立同名根也参加歧义判断。部分/裁剪/源变代、重复重签、JSON恢复、memo与外来运行不能获得此资格。

业务provider将已接受的业务字面身份、唯一user_explicit线程目标和完整原生节点精确对应。跨查询同物理源/实例/线程/实际端点可共用请求身份，但各查询的量测及关系凭证仍独立；无目标、多目标、多个同名实例不凭相似度归并。完整emit与局部patch仍走同一关系provider和后校验；私有businessEndpoints不冒threadEndpoints，不增加调用、唤醒或根因资格，也不阻断原合法部分contain。原Trace投影、自动补采和因果排序未改。

量测表、业务成文上下文及图关系教学统一限定重叠inclusive不能直接相加，已证互斥self及同状态交集仅在同源/线程/查询范围/单位下可作有限小计；未知/省略不补零，采样权重不当毫秒。自然例已发布三个业务身份、两个contain并一次受理，不再强补未证角色。但完整成文仍FAIL：跨查询9条发布被共享摘要称9物理实例、目标外相关实例self字段未交接、正文小计规则仍冲突；当前源地址和身份桥都不是自由解释真实性凭证。只读登记负控保本轮proof verified与来源缺终态overall unverified，错误JSON形状先报身份错的提示债另留。详见[§319批汇总](../eval/parallel_selected_summary_hmc_business_registration_binding_20261029.md)，不以确定性或限定通过倒签父项。

HMC §320把上述两个共享交接缺口分开修复：业务树上下文计数明确是保留各查询身份的“查询发布记录”，不把不同查询中重复出现的物理实例增算，也不删除合法查询。原16条预算、完整记录去重及原4、16+4约束保持。对于本轮已经完整展示的原生业务区间，增加独立16条的同实例字段补全；自身墙钟已知与调度分解未知分别交接，不把后者扩成所有字段未知。

补全复用同一次新鲜量测合同的原始业务注释，不从经过显示别名装饰的账本重造或放宽原生凭证。实际整表的rows/notes均完整、当前来源/查询的tree与span两个完整predicate库存一致、原生owner及起止行/时间唯一精确配对，才可附带该实例的完整账户；没有主目标行时也保留这一窄片。已展示背景仍是背景，不增加分析目标、因果席位或完成权限。缺库存、部分显示、不同表借同selector、跨源/跨查询、重签/JSON恢复、旧代次及模糊同名均不获补全；同名不同闭合实例各自保存。纯正文业务请求只复用producer已有的私有行库存，不伪造图请求或扫描无关查询行。实现、真实成文与剩余验收分别见[§320批汇总](../eval/parallel_selected_summary_hmc_business_representative_20261030.md)。

新增Donghu真实材料清单只登记外部原件的SHA/物理行/闭合marker区间与两个未来用例，不复制大文件、不冒充已运行验收。header发射TID/TGID与marker payload PID分列：同步实例和调度状态归属使用物理来源及header owner，完整span另存SpanPID；不由两者不同猜宿主/容器映射，也不把marker自身墙钟代签CPU时间。详见[材料清单](../eval/fixtures/donghu_real_trace_manifest.json)。

HMC §321–322补齐原生量测的查询端点与共享教学。端点由业务区间、IO在途、线程时序和CPU频率时序的native producer在真实查询范围与完整表校验后签发；不读用户问句、自由notes、标题或成员首末值猜端点。它只服务来源窗口展示，不扩大raw谓词allowlist、根因席位或关系权限；旧无凭证、JSON恢复和其它producer保持端点未知，不能把window_stats事件计数的含右端合同一概改成半开。

§321最初把端点绑在整记录摘要，唯一全仓发现合法缩短可选表说明会误丢端点；本代原件已封存且未单独发布。§322将已知端点的私有projection存为不可变字符串，含原strict projection、非Notes核心摘要和逐表原Notes基线。只允许原说明的保序子序列（重复次数也受限），包括非前缀删除和空集；新增/替换/逆序/跨表、行列/单位/主体/源/查询/窗等变更仍失效。native finalize以原Notes还原原strict projection验证，再按原允许的来源装饰生成新witness，不改共享旧指针；消费者不能修复或重签。旧raw无端点路径仍严格绑定全部语义字段/Notes；新的当前表显示凭证与原生查询端点凭证分开，直接编辑旧表不能继承显示资格。

三处Tier B数值规则与原生selector统一“有证据的有限运算”：操作数各自保来源/代次、主体、时间域/窗/端点、单位和集合；互斥self/同状态交集的小计及已证嵌套同量尺差可用，未知/省略不补零、非穷尽小计不称总体。重叠inclusive、跨线程墙钟、重叠请求层及根因rank席位不求和；request·ms、请求驻留、线程状态、桶计数和采样权重不互换。计算不产生物理对应、执行状态、完成或因果权限。保稳定规则标识，语义资格集中教学，不扫描问答正文设硬门。

§321已实际使用105版元宝63MB ftrace及独立整数μs标尺，暴露完整实例self3.938虽已取到却被固定前缀/展示预算挤出、窄窗self0配完整总量、等待预览包络套完整聚合和IO unknown被公共标签写成非IO。现有严格来源/查询身份没有发生碰撞；不以删查询、松完整性门或提高常数代替整实例账户交接。另有重复同源时序、caller/等待概括欠项，下一批按共享事实预算与三值分类修复，既有已证IO、闭合睡眠及Trace因果投影保持。

§322唯一冻结全仓通过，sample-only原件准备/字段/独立分母/完整包络与自动补采保真，但正文仍把unknown样本类型肯定为CPU执行，完整人工FAIL；关键限制已在实际INIT，未发现完整错误调查reason重传或裁剪丢关键事实。只读登记缺来源终态负控限定PASS，当前proof与来源/整体完成严格分开；不冒自然controller/fullCLI或全部持久化覆盖。新Notes删除自然复发布与模型图分支未触发，不因单测或其它表通过销账。详见[§321失败批](../eval/parallel_selected_summary_hmc_io_donghu_measurement_20261030.md)、[§322批汇总](../eval/parallel_selected_summary_hmc_endpoint_sample_registration_20261030.md)。WAL零副作用前生产NO-GO，write-mode隔离/审批/主仓合并红线不变。

HMC §323–324将业务账户展示预算与状态分类含义分开处理。业务主lane仍只交付16条原子账户，先按精确来源、查询、主体、时钟和窗口分组，再在组间公平取数；组内优先原生明确的observed_root，随后按原始行及稳定键排序。完整记录键去重，不把同名或同ID跨源/跨查询合并。补全lane仅排除主lane真正已发布的账户，而不是排除所有候选；原16+4、128行、strict JSON、完整tree/span库存与物理来源校验不变。预算选择不增加分析目标、因果候选或完成权限。

残余D桶统一表达为“D 状态（未标记为 IO 等待）”/“D-state without an IO-wait mark”：这是已有字段的分类口径，不代表已证排除IO，更不代表设备机制。原始D状态、已知IO/已知非IO/未知三值及数值仍独立保存；保原有IO量测、唤醒链、闭合睡眠和根因席位。公开摘要、成文教学和生成卡片复用共享词汇；已有离线墙钟诊断识别完整限定标签，未重接system_crosscheck_appendix，不新增对问句/回答原文的关键词硬门。测试同时保裸D、混合标签、数值和身份负控；严格事件提升审计接入真实tracefence模块，不忽略类型错误。

这两个有界改动不能被描述为完整业务账户链已修好。§323实际105版元宝回放中，原始查询及两次受理调查均有四个完整self，成文INIT却只保留窄窗业务组；现有原生选择器也未选择完整tree账户，真实目标未必是observed_root。应先公开复现上游来源保留与目标账户导航，不能用放大预算或放宽完整性门补救。对话历史按整工具结果裁剪是代码路径假说，尚不能倒签为本次实际丢失的已证分支。等待总体/明细预览、IO层次和同源解释欠项独立留账；失败代与后续兼容修复分别见[§323原始失败](../eval/parallel_selected_summary_hmc_io_donghu_handoff_20261030.md)、[§324轮换验收](../eval/parallel_selected_summary_hmc_registration_sample_compat_20261030.md)。

§325候选（未独立发布）以公开压力路径证明普通工具历史压缩会丢完整查询，但不倒签§323每个实际删除时点。新增source-epoch内共享原生核心留存，按真实签名/物理代/查询身份登记和恢复Agent、Bus、fork消费视图，局部可见性与共享容量分开；128查询/16MiB仅encoded核心上限，非heap或提示预算。完整业务账户展示在原公平预算内优先唯一精确查询owner和未裁剪端点，不产生新的因果席位。真实元宝四完整self已进INIT，但全请求超限未交付答案。唯一全仓还证明当前`SetTurnAArtifacts`的显式替换/清空会被旧留存复活：撤销证据、删Replay/Stats和更换物理源必须保持旧合同，不能与普通历史裁剪混为一谈。下一代须分开这些生命周期入口、保持旧fork的撤销边界，同时按整请求统一schema/消息预算和同源完整单元复用。详见[§325失败封存](../eval/parallel_selected_summary_hmc_donghu_representative_native_handoff_20261030.md)；此候选不构成完成、完整性、旧失败回签或WAL生产权限。

§326候选（仍未独立发布）区分当前证据集合的显式替换与普通历史压缩：`SetTurnAArtifacts`撤销旧集合，非撤销发布用typed publication kind，公开追加及fork合并检查集合token；它不是物理源epoch，不能凭路径或旧fork重新授予当前导航。整请求预算统一计算静态消息、实际过滤后的工具schema、尾部提示与动态事实，可选原生依赖组原子提交，省略组不冒完整发布、零结果或缺证。Chat前以实际内容字节再核预算；已知输出上限才计输出保留，未知不造限额，安全余量不冒精确token/provider容量。原查询完整数据、独立窗口量尺、16+4/128行和因果权限仍保持。

该代最终定向与有限race通过，真实元宝四完整业务账户及3493时序展示行保真到场，代表选择原自然合同也通过；但唯一全仓仍有8顶层回归（含旧fork导航/普通事实/窗口与修补），不能声称生命周期已全部闭环或交付11.2。成文另将互斥D/IO桶写成包含关系、self墙钟升为纯执行，且受理调查把父实例窄窗self0脱离范围后与广窗self2.375同包冲突。应保合法窄窗事实，在typed来源/查询/实例/窗口层处理解释适用域，不扫描问答关键词、删除合法账户或扩根因权限。§325/326失败各自封存，正式完整/子能力交付均不因本代局部PASS增加；详见[§326失败代与自然通过范围](../eval/parallel_selected_summary_hmc_native_lifecycle_prompt_budget_20261030.md)。WAL仍生产NO-GO。

§327实现776c8683940a777ec99cfac94bc51ff2e5f42afa（34文件，父a8846881aaa1ba6cea42aeaad7dd86988165c553）：最终定向4包152顶层/346子例、race2包25/32及唯一全仓98包28650顶层34095子例均PASS，源前后未变；§325/326原FAIL不回签。代码交付的边界是当前代原生留存/历史只读隔离、已有产出账户的exact-owner交接、整请求预算和整组来源发布/受理答案保留3组，不是3个完整父任务。552原件已封存，代码/文档相邻提交及main远端一致性由[publication](../eval/results/hmc_native_publication_compat_20261030_v1/publication-v1.json)确认，不从本地commit推断。新soft夹具中完整发布并不更省，最终按实际值作两个严格省略负控；roomy完整发布正控保留，lower-cost-full公共入口仍NOT_COVERED，不能为追绿放宽完整性/权限断言。

§327兼容合同明确分层：迟到fork只合并既有查询输出的只读路径注册，不授当前物理源、派生导航、catalog或完成资格。`DefaultAgentSettings`/`ResolvedAgentSettings`默认`FinalizerRequestByteEnforce`；直接组合agent的未解析零值或显式`legacy_advisory`保旧提示行为，但仍用同一完整单元预算计划；此策略无YAML/CLI开关，不可据零值兼容推断生产默认关闭保护。公开`BuildInitialInstruction`仅重置一次dispatch，预算入口委托它并在重置后解析实际schema。原生清单在独立发布凭证上规划，通用记录的span/claim/notes/权限不变，仅已完整展示的同源字典可代来源坐标；比较含别名依赖的两个闭合方案，选择后才提交展示完整性。运行预算数字只入typed审计/诊断日志，不再重复塞给模型；既有完整性、提示上限与原断言未放宽。HMC §376在同一分配内规划修复请求：分配上限、发送前守卫与校验器不变，窗口八分之一余量只承担密度不确定，首发与修复请求都不得占用。dispatch尚未观察到自身答案尝试（且无已受理稿、非受理后advisory轮、retry状态未渲染旧稿）时不发布局部修改工具，预算计划与首发请求共用同一个完整答案目录；计数随dispatch重置，只由请求实际提供过的答案工具结果递增；“答案尝试”只有这一个定义（请求提供过该工具的调用结果），计数、修复历史与局部修改车道信号共用同一工具面判定。请求未提供局部修改工具时对它的调用不开启局部修改车道：不置偏好、不发局部修改纠正，该调用自身的结果已列出当前可用工具，是唯一纠正。修复请求仍超分配时依次：按车道替换内置静态教学、已证明的暂存稿检查点、撤回被取代尝试及未提供工具调用的随附正文、最后撤回最新尝试的随附正文；按调用在会话中的位置配对：同一身份可被多次调用使用（适配层按响应内序号给恢复出的调用编号、或provider复用身份），记录的是该身份的第几次出现，且必须是紧跟其结果的单一答案调用；配对无法证明的调用保留随附正文，其余已证明的调用仍投影，只有最后一次记录的调用已不在请求中时才整体不投影；每次调用及参数、配对结果和纠正都保留，客户自定义工作流不替换，仍超分配照旧拒发。两项已知边界未关闭：其一，只撤回content通道，provider原生reasoning通道随其工具调用原样回传（原生thinking开启的provider可拒收缺少回传的工具调用轮），因此对在该通道返回推理的provider，请求尺寸仍随推理长度增长并照旧拒发，是否按provider合同增设typed适配能力待裁定；其二，同一响应既含答案调用又调用了本阶段未提供的工具时，纠正点名完整答案工具，下一请求仍同时发布两个答案目录，超分配照旧拒发。enforce策略下收据新增修复帧四项（信封、教学差额、预留、缺口），预留只约束可选预览与无损等价形式，不约束必选单元。HMC §377把同一规划用于正文受理后的一次可选补充（post-emit advisory）：每个补充项在单表中声明它提供的局部修改操作（根因选择=`replace_trace_root_causes`+`unchanged_block_ids`，排序=`model_block_order`+`unchanged_block_ids`，其余项需整套局部修改面）；全部已发项都声明时，工具面只保留这些属性（属性节点取自本dispatch已投影的同一schema，不改写、不新增，执行器不变），并换一句补充说明；任一项需整套面则保留整套。仍超分配时同一阶梯：第1级换成“答案已受理、可选补充”的内置教学表示（与必要修补共享图/事实两项；操作项按本次补充请求实际发布的操作集生成——整套面时即修补的同一操作项，投影面只点名已发布操作、各操作规则以其schema字段描述为唯一来源；且不长于修补表示，故原修复帧规划同样覆盖），暂存稿检查点不适用（已受理稿无暂存稿），第3、4级照旧撤回随附正文；已受理稿本身从不参与投影。仍发不出时补充交付回执记为未发送；回执的“已发送”只在收到provider响应后记录，请求本身失败（provider错误、流中断/停滞、超时、取消）记为未发送`request_failed`；含根因选择时两者旁路均为`reason_code=root_cause_selection_follow_up_not_sent`，与“模型从未选择”区分。封存§376 B的707,552 B补充请求按此规划为568,307 B（工具144,176→4,931 B），A的781,288 B（HARD）为672,851 B（换教学，压力84.1%）。

**请求字节的依据：共享流水线组装与记录运行重放（HMC §378，RE-B1 工装）**：`initApp`中流水线设置解析、技能/工具/agent注册与编排器创建逐行移入`cmd/pipeline_composition.go`（`resolvePipelineSettings`、`resolveLogTriageSettings`、`resolvePerfTriageSettings`、`newPipelineSkillRegistry`、`composePipeline`），启动与重放共用这一处组装；`initApp`只保留它独有的provider解析器与参数兼容表、渲染器和进程目录。组装同时携带finalizer的动态上下文时钟（`agent.DynamicContextClock`，由agent持有并交给它的每次dispatch；启动时不设，即读墙钟）。测试专用的记录运行重放（`cmd/replay_harness_test.go`、`cmd/replay_fidelity_test.go`；opt-in `TestReplayReproducesRecordedFirstRequests`，`CODRAX_REPLAY_*`）经同一组装构建流水线：每个agent得到一个声明记录模型与容量、按序返回记录轮次的脚本适配器（从不读providers.yaml），重放持有动态上下文时钟；自墙钟规则（见下）起时钟不决定请求内容，只把慢构建运维日志行放在记录的位置，阈值仍决定内容时录下的状态缺少当时未建的单元，重放不重现该缺失。状态脚本只存运行所得的输入与模型所说（由清单和逐调用摘要钉住），不存代码从采集件派生的任何东西；代码偏离记录时给出点名agent、轮次与期望工具的类型化分歧（记录缺的轮、代码不提供的记录工具、在另一dispatch被要的轮、未用完的记录轮）。保真检查要求每条记录的首请求消息逐字节复现，只豁免按记录长度重建的运行目录、以其计算的摘要、长度按字节核算的`observed_at`，以及查询源版本中采集件的设备号与inode（`capture_file_device_inode`：只对强源版本的这两个十进制字段及其转义JSON写法，同样按字节核算长度差——卷重挂后同一采集件经另一设备号到达；尺寸、修改时间、mode、change time与他处同样的数字照比，可移植版本不豁免任何东西）；拒发字节与首个finalizer请求的字节回执同样比较，回执在封存记录之后新增的字段由工装列名（带点的名为该对象内的字段，对象其余字段照比），要求重放回执带有，记录所有的字段照比。请求字节的论断（首请求门、声明差异表、拒发处置的真实状态效果）以此重放为据，手造上下文与抽取文本上的模拟不作证据（R-378-4 ①）。边界：只比较INIT消息，工具schema只在finalizer回执中计字节；产品自身的run间变体（浮点求和次序、按发布摘要排序的引用）在重放之间同样出现，掩码不吸收。

**首请求观察者与首请求门（HMC §378，RE-B1 工装 c4）**：`Dependencies.FinalizerRequestObserver`（`finalizer_request_observer.go`；由组装设入agent的Dependencies，每次finalizer dispatch调用，生产不设）在字节守卫量过之后收到守卫所量的每个请求（被拒发的在内）：消息与工具、守卫口径、dispatch规划所用的分配与回执、动态上下文及其按所在顺序的构建单元（未建单元标为未建，以两种等价形式中较短者携带的单元旁带较长形）；未设时不保留任何单元、构建与之前相同，等价章节的选择仍由同一函数做并报告所取章节。测试专用的首请求门（`cmd/replay_gate_test.go`，opt-in `TestFinalizerFirstRequestGateRun`）读的就是这个观察到的请求而非第二次估算：记录状态与标明为脚本的探索状态各重放三次、每次在独立进程，报告在用适配器算得的分配、守卫内容字节与产品chat适配器写出的线上body、余量、所需窗口与输出上限、按属主的字节表（各行之和等于守卫口径），以一条具名底线规则判定：自HMC §378 (P)起为R-378-7 ①——分配的3%向上取整，分配约546 KB以下取16 KiB绝对项，真实与脚本状态同一规则，不再有实况/脚本差项（实测差只对run间差另作检查），按请求的最小注册形判（门在planned与expanded旁写minimal dump：每个登记了较短等价形的单元取该形）；门另报告每次运行守卫是否量到计划的请求（I1）与计划计入的schema（I2）及请求对消息与schema的闭合，回执未在守卫所量请求上闭合、未点名适配器尺寸、所写线上body与产品适配器写出者不同或所写底线与门不同时该次运行失败；只在被告知状态目录时运行并计数运行，缺状态即失败。自HMC §391起观察到的请求另带两项检查（只为观察者算，读请求构建时所用的账本输入）：量测表与调用容量印，门据此逐运行报告示而未提供的量测表、被点名的孪生与被点名而截断事实不可见的调用（§13.11）。

**首请求拒发记录、原因与读者通知（HMC §378，RE-B3）**：字节守卫在发送前拒绝答案请求时，调度器不再只凭错误串得知。`types.FinalizerRequestRefusal`按run记录最后一次答案dispatch的拒发：请求与分配字节、该dispatch已发请求数、类别与所据类型化状态的内容摘要；类别`first_request`指被拒的是该dispatch的首个请求且本run此前没有答案dispatch发出过请求（`NothingSent()`：答案阶段无任何请求到达模型），否则为`repair`（修补或补充请求：该dispatch已发过请求，或本run此前有未被拒发的答案dispatch）。摘要（`types.SampleAnswerRequestInputs`，`typed_input_digest.go`）对bus与可变状态按反射默认全采，闭合表逐字段写排除理由，普查测试使既不采也不名的字段失败；服务/索引字段（仓库图与符号索引、多仓索引、记忆服务）不进入，只记其存在并按对象身份比较；读不出的值使样本未知，未知不等于任何样本。读模式两个答案dispatch经同一记录入口（普查钉住）。强制成文路径在派发前重采：仅当拒发为首请求类且摘要相等，才以既有拒发代替派发，并走与已派发同一失败路径（该拒发即尝试循环自身的错误，照常进入无可见输出回退、日志与消息选择）；摘要有变（排空的强制读、并入的extract、换了的仓库索引）照派并在日志点名变化载体；日志按实派次数记。读者侧由`refusedWithNothingSent`（守卫拒发且记录`NothingSent()`）一处推导，步骤行、终止文本与根因旁路原因读同一记录：首请求类的步骤画为失败并带读者通知（这一问的证据量超过了一次答案请求能携带的量、请求没有发给模型、没有写出答案；可缩小问题范围，Trace可缩小时间窗或减少所问线程；不点阶段、限额或机制，不带数字），旁路原因为闭集新增的`final_answer_request_exceeds_capacity`（`outputdump.RootCauseReasonForUnformedAnswer`，默认与前端显式旁路同源）；修补类保留自身错误文本与可恢复的步骤形，旁路仍为`final_answer_transcript_not_available`，run终无答案时给通用终止文本。消息选择中类型化拒发臂先于全部字符串探测（含“429”的字节数不读作限流）。原因码与读者通知都不交给下一次答案dispatch，拼装模型面文本的包不导入原因词表。已知边界：摘要把整数耗时字段当作内容，只在同一run内可比（成文构造按20秒墙钟按位置截断已由下段规则取消）。

**成文动态上下文的单元描述符与墙钟规则（HMC §378，R-378-5 D）**：动态上下文的每个单元以声明的描述符注册（诊断名与是否第二遍单元，`finalizer_dynamic_context_units.go`一张表按构建顺序列出），构建器读声明的属性，不再把单元名与字符串比较。墙钟是嘈声信号、不决定内容：两遍中每个注册单元无论dispatch时钟读数如何都构建，可被时间跳过的单元集为空，20秒阈值只写一条运维日志；取消是唯一停止，在下一单元边界（构建结束亦算边界）停，dispatch在请求量入字节分配与调用适配器之前返回context自身的错误，回执`units_not_executed`按注册序列出未建单元并带类型化原因`cancelled`（列表空时省略该键，发出的请求键集不变）；尚未发过请求的finalizer dispatch在首轮重建工具列表期间被取消也在守卫之前返回，故用户撤回的run不派生“无请求发出”的拒发记录，此后的请求保留适配器自身的取消与salvage。构建期间的本地工作经渲染事件`EventLocalWorkProgress`（预检watchdog既有计时器，5秒后每10秒一跳，读实例时钟）可见：dock每跳更新，持久行只在2的幂跳写出，与模型等待心跳同一通道与持久规则，嵌套阶段不重复，只交`Dependencies.Emit`，不进入请求、答案、存储结果或旁路。

**成文首请求的整份规划与字节回执（HMC §378 RE-B1 (P)，R-378-7 ①③）**：构建末尾按计划阶段排布：第二遍单元按注册序各渲染一次，观测账本在自身渲染内决定唯一可选单元（原生事件预览）是否发布，其后单元只读账本提交的回执；阶段5在动态份额减修补预留之下按节省大小选既有等价短形；`closePlan`记账。是否保留单元由一个谓词定，有字节分配的dispatch与被观察的dispatch同样保留。回执逐键追加（既有键名、含义与顺序不变）：分配所据的在用适配器读数`window_tokens`/`output_tokens`/`bytes_per_token`，`planned_request_bytes`，按所在顺序的`units`（每个携带文本或未建的单元：注册id、类别、所取形式、字节与展开字节）与`bytes_outside_units`，`expanded_request_bytes`，`minimal_request_bytes`（每个登记较短等价形的单元取该形），`floor_bytes`（`finalizerRequestFloorBytes`）与`headroom_bytes`；这些只供报告，计划、守卫与修补阶梯不读，计划目标仍是分配减计划修补预留，底线从不是运行时输入或拒发判据。回执写两行、各一次：`phase=prompt_byte_budget`在计划闭合时写于封存日志工具读它的位置（构建中取消亦写），`phase=first_request_receipt`在首请求字节守卫处闭合于该请求（`guard_request_bytes`、`guard_schema_bytes`、`post_plan_bytes`、`wire_body_bytes`）并交给请求观察者；未到该守卫的dispatch不写第二行，修补请求不再闭合。线上body由dispatch的适配器以自身marshal定尺寸（`llm.RequestBodySizer`/`llm.RequestBodyBytes`；遥测包装按其所观察的适配器、回退链按发出每次首试的链头；不能定尺寸者如实报告），只对守卫放行的首请求多marshal一次，拒发者不写。答案请求是否列出原生事件表的选择器行id是dispatch作用域的类型化决定（`FinalizerEventRowListing`：未定/列出/未列出，每次构建重置，账本在决定预览处记录，已发布时连同预览为每个观测id列出的行id），每个答案面重新编译的测量合同携带它：测量表单元拥有两形、只渲染一次（列出形为原文；未列出形的选择器教学示例不带`row_ids`、不点请求未携带的章节），答案schema（全量与补丁同一写者）对未列出请求给闭合空`row_ids`、对已列出请求每张表只给为它列出的行id（`EventRowListed`）、未定时照旧给全部行；schema随构建中的决定而变，故计划在决定作出后量首请求schema（`planned_schema_bytes`），`schema_bytes`仍是分配据以计算、决定之前的schema。闭合检查`AnswerRequestIdentityClosure`（门与测试代码，无生产调用者）报告答案工具schema以enum或const接受、不在声明闭合词表内而无消息显示的每个字符串；表内局部的`row_ids`按提供它的`observation_id`分支键控（经`$defs`亦然），只在点名该表的消息行上作整token才算显示。边界：schema仍提供无消息显示的观测id（3a头部各门状态21–73个，(clo)随R-378-13 ②入§379）；延迟计划未渲染预览时决定保持未定（评审P N6）。

**答案请求的身份表与以名引用（HMC §378 RE-B1 (cap)(unit)(ingest)(acct)，R-378-7 ③④）**：答案成文dispatch只从类型化账本字段建一张身份表（`types.AnswerRequestIdentity`，携于AgentContext；其他阶段与无计划首请求的dispatch为nil，各生产者照写原文，日志与性能分诊答案请求因此逐字节不变）。采集件只在字段逐字节等于某记录的可寻址Path、其采集身份即该Path或为空、该Path只有一种写法、本dispatch恰一个采集件有此文件名、该名不是保留附件blob名且不指仓库相对或工作目录下的其他文件时写作Trace文件名；代表另一采集件的Path（物化附件、bundle）保留原写法，不用任何字符串形状守卫。查询记录只在一个发布的每条账本记录的工具调用、存储结果、存储摘要与查询范围都相同时陈述；印自身观测id的行把这些字段交给id所指记录，无id的行在恰一个发布携其存储记录时以`query_record`键指名。被容量截断的调用在其`query_record`行带`; capacity_truncated=true`，并另写一句教学说明该注是该查询自身的注而非位置（HMC §391，§13.11）。生产者在写自身类型化字段处、任何截断之前向表取写法；按字节作出的选择（上下文行引用与整行、定位预算、16 KiB导航预算、预览对象与行预算）按展开写法作出，故所选行同未压缩时；工具铸造的路径载体（表来源注、下钻路径值、阻塞原因与trace-mark注、图锚的唤醒范围标签）与静态user消息（Known Facts、看板`capture=`）保留完整写法。计划提交其所留单元的用法（账本提交已发布预览或导航的用法，并为每个闭合备选计入其所需单元），于阶段4组装唯一必选单元「## Trace Files And Query Records」，置于开头说明与回答语言之后、所服务的每一行之前；首请求后表冻结（后续渲染只压缩该单元已陈述者），所陈述文件名登记于MutableState供答案ingest。答案引用的唯一decode`decodeEmitCitations`（全量、补丁追加/替换、恢复文本）带上下文：文件恰等于本请求所述Trace文件名且不指其他已存在文件时，在只供验证器读、从不持久化的`Citation.ResolvedArtifactPath`写该采集件路径，凡按引用文件判断运行时产物、读行、定读路径或证明缺席的规则都读`Citation.ValidationFile`，`File`保留模型写法供显示与回显；继承与恢复的引用在遇到带bus的验证器处幂等解析。同步工作嵌套按（实例id，渲染正文逐字节相等）只写一个账户正文，同一实例后续查询正文逐字节相同时写一条指向先写账户、保留每个逐查询字段的引用行，正文任一差异照写全文；选择先于渲染不变。回执`identity{…}`计陈述数、保留完整路径的采集件、压缩字段、引用行与省下字节。边界：工具铸造载体中的完整路径与orchestrator、types、analysis/contract、reasoninggraph中仍读`Citation.File`的读者已登记（R-378-7 ④，评审C N3）。

**Trace引擎的求和与遍历次序（HMC §378 det，R-378-7 ⑥）**：凡map遍历的结果到达发布值、摘要或行序者都按类型化键定序（`sortedKeys`：升序map键，即生产者的类型化身份——线程/CPU桶键、CPU号、pid、簇标签），float64求和不再随Go map迭代序变，同一查询重复运行存同一载荷、发布同一摘要：CPU占用的top线程/进程与优先级带、进程域普查、时长上限溢出、other-CPU空闲与目标窗已知CPU运行和、RSPA普查、共动下限、线程/进程CPU负载与状态翻转及流式状态簇的等值行、阻塞原因carry-in caveat、计数器问题样本；`top_running`、`window_stats.thread_drifts`、唤醒链聚合与复活的周期D定时器席在稳定排序前按键序入列（同一sched_switch行为两线程开段时可同键）；Trace因果投影渲染器同段镜像折叠的旧成员臂按节点序收集副本，图事务共享正文删除选择器组按编辑序检查。与次序无关的遍历（其后按全序排序、逐键状态、集合与计数）保留并在普查中逐个列理由。边界：发布摘要是存储结果字节（含会话目录下路径）的SHA-256，按摘要序的选择（唤醒边角色F3、两孪生记录引哪一条）只在同一会话目录名下稳定，随§379登记。

本代发现两个应先于措辞调优处理的P0接缝。代表查询的Complete与Save(false)只持久化可变alias和同run执行union，不生成执行后的不可变index/selection/SHA；成文目录从当前Mutable取得正确8计划/4尝试/3success+1empty/4未执行及完整选中/未选名册，却没有fresh publication身份。不能解释为模型拿到终态凭证后遗漏，也不可在审计时读latest补签；后继应在确定性终态交付边界复用受信Publication的同代原子单元，status保留分页而非必需模型记忆动作。真实业务树producer将3718/460/1548节点按起始行只发前32，两个主要child self21.605/83.143确未产出；另一原生span_window已发login总量46.600和完整名，但3实际INIT未带账户。受理调查正确unit[1]未投递（仅[0]/5、省略4531B）不授模型aggregate原生权限；没有Mutable快照就不扩大归因为整ToolResult留存丢失。实收2211时序行/312业务字段0错配不替代目标完整产出，21个有标签的其它线程背景表是噪声、不伪称因果越权。A/B完整人工均FAIL、B终态入口NOT_TRIGGERED；已充分给出的D互斥/自段数/父子时点/self列误述留账，旧父账户窄窗问题本轮已有明确限定，不重挂同错。552件index SHA ba1e205759df90d3ebf9d7124d7e8a3a8901c6f915083ce9cf8fda72e7c8ae7f保原件，79/27/52、closure=none；详见[§327实现与剩余范围](../eval/parallel_selected_summary_hmc_native_publication_compat_20261030.md)。

§328–329补齐上述两个已证接缝，30文件实现81cc27c5f1f51ab6e83f606cbda251c4d126c5d7。业务树始终先完成完整节点/子并集/self/状态交集统计，再使用共享纯比较器：显式正物理TID时owner优先、有效闭合非负有限inclusive降序、稳定身份破同；没有精确TID保持旧行序，未知不补零。原32节点/16自段上限、全体与省略计数/拓扑不变。成文16账户lane仅在原唯一完整实例资格成立后复用排序，不扩大主目标、根因或完成资格。真实105元宝的后部主要child self21.605/83.143已进入原生结果与实际INIT，不用oracle回灌或扩预算。

真实span_window的SpanWindows经与window_stats共用的原生行生成器进入普通事实发布，限CanonicalView=span_window，不把frame合成跨度混入；同步保原名、物理线程、起止行与完整配对区间。查找time_start/time_end独立于完整实例量测范围，查到相交实例不裁成查询窗口，也不凭空签半开端点。发布不造self、调度、CPU或semantic-work机制，不把被分类的marker名自动授根因；单条量测发布JSON的64KiB上限不限制原始Trace大小，原物理源/查询身份及下游严格校验不改。此处记录§328–329范围，复合来源的后续实现见§330；多实例自然发现等未覆盖仍有账。

§330将配对事实的查询入口与物理来源分开：SourceRef.Path仍是本次索引/bundle，SpanWindows.SourcePath和可逆ResolveArtifactSpans给出物理成员。只有唯一未隔离成员、完整虚拟区间覆盖、正本地行与唯一精确SupportRef同时吻合才发布；映射API的部分相交返回不能冒完整配对。表中来源和配对行使用物理坐标，组合查询入口另列，单源旧显示字节不变。名称/线程/时点/行与原生记录仍须一致，重复字节或同名同刻不能跨源合并。该资格限已观测业务量测，不拓展组合window_stats的调度状态身份，更不授self、机制、根因或完成权限。两个组合输入的6独立实例经实际context/finalizer/emit生成6表，部分/歧义/陈旧/隔离负控和Trace旁路不变。

本代实现d82037ac67286f34625f53cc0a6c5dc058d91aa8，唯一全仓98包28679顶层34146子例通过，冻结后输入停写。真实100版抖音主要账户/2783行时序和代表同代交付有限PASS，但两例整答FAIL；代表声明event_search偏离原resource_stack用例，原operator FAIL，完整能力新增0、79/27/52不变。调查解释仍是无原生行地址的advisory；B错误“统一窗口”确实投递，A若干受理错误句未投递，两者不能混称系统污染。16µs同刻wake差异是待验证政策边界，不在此改变闭合睡眠。公开复合修复通过不等于自然复合分支触发，图/patch、WAL等未验收不扩权。完整证据、剩余范围及main交付见[§330汇总](../eval/parallel_selected_summary_hmc_douyin_representative_scoped_delivery_20261031.md)。

§331独立修复上一代保留的同刻边界，不改§330历史结论。状态量测取首次已接纳wake；同刻out→wake不制造零长睡眠，后续冗余wake不延后起点，下一物理周期/线程代次重新分割。量测结束与完成阶段原因属性分开：查询局部carrier仅接同物理源、同目标及发起线程代次、原行和原范围内的first-waking→唯一完成wake；额外原因属性只在完成侧既有5µs包络、下个调度/生命周期边界前。取消、坏字段、多完成/歧义、跨源/代际不得补证明，未测间隙不变睡眠，旧direct-wake范围不扩大。timeline、off-CPU、state-churn共用同一匹配域，无显式窗的公共入口也重建本次域。

链上局部测量窗不能抹掉原查询已证明的同一闭合等待实例属性。私有chain cache按源、PID/TGID、线程代次、原状态、实际完整起止和物理端点索引；只向包含于原实例的正时长局部行投影，重复身份/不完整域不借权，原查询未知/歧义也保留。投影后重新构建局部MeasurementDomain，不从标签重建证明、不增加因果席位。两条chain RED V1有效复现属性丢失；其前提曾被误判，最终恢复独立保护，不称无效夹具。原4根因、闭合睡眠和自动补齐合同保持。

8个Go文件实现fb5332c0fce27c65cc74e6304b4a947d5a2ecacb，唯一全仓98包28693顶层34255子例PASS；三组有界源码能力与完整父任务分账。实采B自然命中6＋10µs的Runnable修正，2783主窗＋90窄窗时序正确；完成新证明/链投影仅公开测试覆盖，不能冒自然链PASS。独立oracle有1430个带状态账户，手审交叉root＋12；1429确为direct children，非产品缺陷。A旧IO九表保真只是复验；A08.3有限及A/B整答FAIL，79/27/52、closure=none。受理解释仍可能与已充分交接的量尺/成员范围冲突；动态IO note的过宽禁算和端点标题不一致保留为后继，不扫问答关键词补门。详见[§331汇总](../eval/parallel_selected_summary_hmc_io_scheduler_boundary_20261031.md)及[手审](../eval/parallel_selected_summary_hmc_io_scheduler_boundary_20261031_manual_audit.md)；503件封存、相邻文档与远端发布独立核验。WAL仍生产NO-GO。

§332实现ddc7447768ce0309fd75282f580940c7856c84af只收口三个精确接缝。IO activity producer在完整receipt后，仅为显式连续半开查询窗发布既有私有端点；line优先和隐式包含末端范围不借权。io_activity只进入端点谓词，不进入raw事实lane；JSON/mutation不重签，可选Notes删除保持合法。typed记录及三张原生表共用限定小计说明：同源/family/阶段/字节口径/查询的互斥device或operation可相加，总计加成员、重叠与异总体不可；合法算术不授唯一请求、物理关系、饱和或因果。此修改不改变原量测值、在途积分或根因池，也不声称完成全局解释/预算重构。

catalog query finish以实际注册view和唯一完整原生typed凭证归empty：resource_stack available且MatchedEvents=0，event_search有效结构、scope/enumeration/rows完整且matched/emitted=0，外层不截断。空预览、复合局部空、未知view或重复/混合凭证不推整体查空；failure/cancel/stale保持优先，真实重试/查询身份/source revision/payload和未执行名册不变。参考io_ops两种“并发”分别是桶内相交数与发起桶聚合，不替代本项目瞬时/时间加权深度；marker节点状态交集亦不允许把self墙钟或嵌套关系升级为CPU/等待因果。

本代7文件含2新公开测试和1自然完整实采case，最终定向/race及唯一全仓98包28699顶层34279子例PASS，冻结7576输入后停写。初始IO夹具缺真实上下文及后续实体/binary binder前提错误全部保留更正，不声称取得纠正夹具的旧码端点RED。sample-only二进制目标事实和网易云16账户均正确进入实际INIT，最终展示的3735时序行也逐源核对正确；不声称全时序曾完整进入模型提示。A仍将unknown采样升CPU执行，B仍混inclusive/self状态并外推区间分布，原18.3有限及两例整答FAIL。调查当前引用仅校验地址，不签文本语义；未转发坏单元不能冒污染，转发供给排除与错主体引用仍为后继。365件原件封存；完整新增0、子能力3组、79/27/52与旧失败不变。IO新分支/图/只读/代表未自然验收，Trace投影/自动补齐不改，WAL生产NO-GO。详见[§332汇总](../eval/parallel_selected_summary_hmc_scope_zero_netease_20261101.md)及[手审](../eval/parallel_selected_summary_hmc_scope_zero_netease_20261101_manual_audit.md)。

§333为当前原生行引用补同源导航描述，而非文字语义认证。Explorer的每个完整schema分支description取自真实私有BoundTable的label/columns/原始来源/查询窗/选择/角色，仍受原整分支容量限制，不增加模型字段。受理单元进入Extract和Finalizer前再次校验私有completion与来源/查询/表绑定，描述和原native_refs并置。JSON恢复、换源、陈旧或另一单元的地址不能造当前描述；current_exact_rows仍只签地址，不验证文字、算术、因果、图注或已展示状态。

共享解释预览保原900/1800预算：先预约全部原本可容纳的完整单元及其边界，再将余量按稳定顺序用于完整描述或保label/columns/reference_index的压缩描述；完整字段不裁切，压缩/省略显式披露。不能为首单元导航挤掉后续业务线索。原HMC315两个回归暴露了该风险并在冻前修复，旧断言未改。结果指针只新增文本报告raw_ref与结构化JSON payload_ref的角色说明，两者均非采集原件；不改reader、路径权限、查询或行坐标合同。参考context_index的自包含路径元数据及marker_ops物理线程实例/状态交集，保本项目未知不补零、子区间并集和精确来源，不照搬松散文本或直子耗时相减。

9个Go文件aafa997e514dd63659424631ea39d4729cb937a9，定向/race及唯一全仓98包28704顶层34287子例PASS；冻后停写。完整网易云82,838,676B原件的公开查询及实际消息回归证明compact Extract/full Finalizer描述，非额外模型eval。真实A原IO正确数表仍有硬件排除和跨窗集合误述，08.3有限及整答FAIL；实际只转3/9单元且可选描述全省略，不能把未传坏解释冒污染或声称自然描述已覆盖。B真实planner/脚本恢复/新进程只读负控限定PASS，source缺验证终态仍令整体unverified，实际final/report同代；不冒自然controller/fullCLI。完整新增0、子能力2组、79/27/52，347件原件保原；详见[§333汇总](../eval/parallel_selected_summary_hmc_reference_context_io_registration_20261101.md)和[手审](../eval/parallel_selected_summary_hmc_reference_context_io_registration_20261101_manual_audit.md)。Trace因果投影/自动补齐及旧失败不变，WAL生产NO-GO。

§334在既有strict decode拒绝后补充有界容器形状诊断：只响应owner的`json.UnmarshalTypeError`且实收为native object/array，沿同一目标类型/既有JSON字段解析器列原始数组索引、预期/实收形状与修复字段。稳定排序最多12条，省略数显式；16384访问/64深度触限说明名册不全，不声称全schema验证。RawMessage/interface/自定义JSON或Text解码器视为opaque，null、json.Number、FlexInt及原unknown-field/string-carrier各保原owner。共用decoder、完整emit与patch复用同一反馈，既不unwrap包装、不猜值/删内容、不改受理或stage状态，也不改变原raw根因selector解析顺序。诊断路径不是语义、来源、因果或完成权限，不扫描问答原文关键词设门。

实现4a402833c77350f8605c2377725d286d928ff9af共7Go文件，公开RED→GREEN、相关/race及冻结后唯一全仓98包28709顶层34289子PASS；源码子能力1组与完整能力分账。完整网易云82838676B原件再过实际query及Extract/Finalize消息回归，627.645/194.581账户不变，0模型不冒第三例。A自然8计划/2组/4选/4未选和同代tuple通过原operator，原生值正确；但已充分提供正确组/状态的上下文同时转发错误unit0，正文重分组/把额外查空称选中并顺链深度，11.2有限及整答FAIL。B原sample-only终稿保unknown、cycles和CPU记录口径、拒绝停顿归因，原有限及整答PASS，结合旧CLI/REPL尾部/窗正例只闭18.3。旧失败不倒签，79/28/51、完整新增1；上游解释错绑和新反馈/引用描述自然未覆盖留账。详见[§334汇总](../eval/parallel_selected_summary_hmc_container_shape_representative_binary_20261102.md)及[手审](../eval/parallel_selected_summary_hmc_container_shape_representative_binary_20261102_manual_audit.md)；553件原件与main/远端发布独立核。Trace投影/自动补齐、合法查询/重试不改，WAL生产NO-GO。


§351在原整发布nativeFactIdentity之外增加私有显示数据身份。完整thread/CPU timeline生产者见证保全部原生精度/端点、当前物理代次、source/target/窗/钟/行及全部公有表字段；仅查询Notes从显示体key分离，仍逐查询完整输出。NativeSourceTitleBasis复核当前原件/代次/已知窗/角色，JSON恢复/变异/成员域或选集不得借权。只有system完整表可引用前一完整体，模型自选表不抑制；受理doc/block/receipt、标题和全部Notes不删，使用短“数据表N”引用而不显示长内部ID。普通relation/claim/scope回调不绕过，renderer不改ledger/原总体/因果/完成权、不重开工件；原整发布身份仍保Notes。未扩其它生产者，不声称通用输出字典、上下文token压缩或新prompt/schema教学。

实现a10e9ea14edbf385aba6ef1eab7ec4ffa7f70b42共11Go/431增11删；公开旧码RED→GREEN、完整网易云82.8MB/元宝63.7MB双query→actual Finalizer→emit/render保3735/836行各一次、两query凭证/Notes及原doc/ledger/投影不变。冻结后唯一full98包28765顶层/34595子PASS，零FAIL。原自然元宝/资源身份机器2/2、完整人工0/2，03.2有限FAIL，79/28/51、完整新增0、源码子能力1共享组。A128业务行独立整件B/E标尺0差异、2211显示时序保真，实际unit0闭合/可能超窗冲突及两份836行重复仍在，自然复用目标FAIL/私有资格触发未证。B字段/差值保真但原始身份与有效性解释仍混；新共享P0是compute_supply_balance的原生frequency_known=false/回退caveat未随Summary和数值Notes进入实际INIT，成文误断零低频损失，后附投影正确未知不代签成文前上下文充分。详[§351汇总](../eval/parallel_selected_summary_hmc_native_display_data_resource_20261104.md)/[手审](../eval/parallel_selected_summary_hmc_native_display_data_resource_20261104_manual_audit.md)；686件原件封存，不在冻结中修新缺口。Trace因果投影/自动补齐/原4根因/闭合睡眠保持，WAL生产NO-GO。

§350在原16完整业务账户预算内分开query公平与内容覆盖。各精确来源/query组先保自己的完整首owner/root，后续公平轮次软优先未显示的完整内容；重复仍可选，不合并原记录、原query、窗口/总体/Notes或发布收据。复用既有RuntimeObservationPresentationSourceKey重验私有当前物理代次，才可将外层payload定位与完整账户体分离；无凭证fallback保payload。JSON恢复、同ID歧义/冲突、陈旧源不能借私有key；纯ledger重放关闭RowSetWriter，不新查源。内容键仅供软排序，保目标/钟/窗/行/完整值及支持/Notes，忽略发布/观测/call/query/text输出坐标不授来源、完整性、关系、因果或完成权。参考context_index的索引/产物分层，不搬path-only代次、覆值或全局must_read；无新prompt/schema负担或关键词硬门。

源码62dbf18204cab2c42f2757a3401de032b30980c3共5Go/400增8删；公开旧码RED及完整82.8MB网易云/63.7MB元宝双query→实际Finalizer保16账户/15物理（旧8），原ledger和因果不变。定向/race/原4根因与闭合睡眠及冻结后唯一full98包28763顶层/34576子PASS、零FAIL。原自然元宝/IO各n1并行，机器2/2、完整人工0/2，08.3有限FAIL保持51开放、完整新增0、子能力1组。A实际三窗不同，新同窗偏好自然未触发；96原生节点与独立整件B/E标尺0差异，2211最终时序行保真，但父/子完整区间误述及两份836行时序重复仍在。B正确四组原生表已到场，硬件无排队/issue与pair混账/槽位解释仍FAIL。未投坏unit/reason不冒污染，JSON真截断拒绝/自然恢复和所有失败保原；621件封存，详[§350汇总](../eval/parallel_selected_summary_hmc_account_novelty_yuanbao_io_20261104.md)/[手审](../eval/parallel_selected_summary_hmc_account_novelty_yuanbao_io_20261104_manual_audit.md)。Trace投影/自动补齐及旧失败不变，WAL生产NO-GO。

§349将业务量测的默认布局与原查询观察集分离：精确已知QueryTargetPID/Scope只指导DefaultPresentation，复用trace引擎现有TraceSpanMatchesTarget成员规则；线程TID、进程TGID与marker声明PID各走原语义。宽查询仍保全部原生span、状态、来源/窗口和Notes，背景可显式选为摘要、表或无边事实图；默认布局不增加因果、完整成员、来源或完成权威。宽/未知/仅命名未解析目标保旧默认，不按业务名、问题/答案或相关性评分推目标，不扩展window_stats支持的scope。公开三surface和整件82.8MB用户ftrace验证8表全留/1目标默认、11成员表与原投影不变。

源码551e94a48d43c8c67999ce2cba0926d39c988ccf共6Go/343增7删；冻结后唯一full98包28760顶层/34562子PASS、零FAIL。原网易云和只读自然controller两例各n1真实并行，机器2/2、有限完整人工1/2：目标默认分支自然命中；只读真实父/恢复子controller、新原生执行、6包持久化及父子各7件同代原件有限PASS，不冒fullCLI/模型写源码。Trace正文全集外推仍FAIL；实际两个query的16账户仅8唯一实例，315022B INIT仍挤出其它已测阶段，完整MD1.2MB重复两份3735行时序。账户内容共享和逐query来源/库存/窗口/权限必须分离，不能把已实现数据字典当完整成文预算完成。完整新增0、子能力1组、79/28/51，517件保原；详[§349汇总](../eval/parallel_selected_summary_hmc_target_business_defaults_registration_20261104.md)/[手审](../eval/parallel_selected_summary_hmc_target_business_defaults_registration_20261104_manual_audit.md)。旧FAIL及未触发不回签，Trace因果投影/自动补齐与链上业务语义不变，WAL生产NO-GO。

§348将量测生产者的注册、允许视图、raw/generic发布族和区间端点opt-in合并为私有单一声明。17个既有生产者逐一选择interval/aggregate/raw/event/sampling/resource族；精确predicate与view枚举决定路由，缺省/未知拒绝，不根据问题、正文、label或数值猜能力。当前native来源/查询/整表/Notes、专用采样/资源/事件验证、JSON复原清权及独立MemberSet/DisplayPopulation资格仍各由原owner检查；声明不是证据、完成或因果权限。公开RED确认§347成员域已能展示却被另一端点名单漏掉，单一声明补齐其半开标题；其它既有路由与端点权限不扩大。

源码c6715c27d6c3192e99cbd838913e8ea07b2c48c7共7Go/434增46删，相关/race及原4根因/闭合睡眠守护PASS，完整82.8MB用户ftrace的11组16成员原始B/E及live32业务节点独立复核无差异；sample-only完整30MB参考解析12000/窗1393/目标164/权重259。冻结后唯一full98包28756顶层/34534子PASS、零FAIL。两原例各n1真实并行，机器2/2、完整人工0/2：新域标题在A自然恢复，但新最终表图未选；A嵌套相加/纯执行误述、B未知采样升执行态继续留账。上游未投坏reason/unit不冒污染，最终跨块重复与整组预算仍开放。完整新增0、子能力1组、79/28/51，521件保原，详[§348汇总](../eval/parallel_selected_summary_hmc_producer_contract_netease_binary_20261104.md)/[手审](../eval/parallel_selected_summary_hmc_producer_contract_netease_binary_20261104_manual_audit.md)；合法计算重试、Trace投影/自动补齐保留，WAL生产NO-GO。

§347新增display-only `trace_span_members_observation/members`，沿既有engine semantic family发布每个保留配对的原生区间，不用family首尾包络替代成员。单物理源/连续已知查询窗，逐行原名、完整线程身份、宿主/打点进程分别保留，量测窗内端点/耗时与原始配对端点/耗时分列；原行序/重叠不改，坏成员整组不发新展示，64KiB不截成伪全集。既有RuntimeMeasurementContract只授当前原生表/摘要/无边事实图展示，不授成员完整性、完成、关系或根因，因果投影与原数值保持。该代新域未接通私有端点见证闭集，标题unknown而列/Notes半开正确；此历史欠项由§348补齐，不回签§347当代验收或其它开放能力。

源码c62f39aeb63ec27028f538a9dafd2f016165c423共6Go/398增2删；公开RED、相关/race/原4根因和闭合睡眠守护PASS，完整235MB用户ftrace的32节点160项及11个目标成员与本轮独立整数B/E标尺一致。冻结后唯一full98包28752顶层/34446子PASS、零FAIL。原抖音/只读缺终态负控各n1真实并行，机器2/2、主审1/2：新5组成员上下文自然触发，最终新表图未选；正文集合/层级/分母/机制误述不销。B限定real planner/脚本恢复，proof passed但source缺终态时final/workflow仍unverified，非完整CLI/自然controller。完整新增0、子能力1组、79/28/51；568件保原，详[§347汇总](../eval/parallel_selected_summary_hmc_span_members_readonly_negative_20261104.md)/[手审](../eval/parallel_selected_summary_hmc_span_members_readonly_negative_20261104_manual_audit.md)。后续统一展示域trait登记和整组预算，不放宽原断言/扫描问答关键词设门；合法计算重试、Trace投影/自动补齐及WAL生产NO-GO保原。

§346在既有严格完整内容字典之下增加数据体复用：只有当前私有原生来源、整表精确匹配、源代次/目标/窗/钟/单位/行序/总体一致，且完整Notes确实不同的组才另用data_ref。数据键不含Notes，但原严格内容键仍含完整Notes；每原observation_id/view保自己的完整SourceRef、覆盖说明、source_title、member_set/总体和展示收据。定义先于引用，导航/细节预算先预约，写不下不提交未见Notes/数据字典、不借另一查询完整性；旧同query/完整内容路线与同次成文保守AND收据保持。共享只是存储和行预算，不是query、分母、权限、物理关系或完成合并，原生发射仍绑定完整原表。一个既有字典教学位置更新JSON形状，不增加问答关键词门或强制view。

参考context_index产物与导航分离、llm_contract逐成员字段职责，不搬覆值/容差/文本/fingerprint门；io_ops桶重叠计数和发起桶聚合都不替代本项目精确配对在途积分。源码8124fec5ba557afdec180caa6da7962872446d30共4Go/419增12删；公开旧码RED、相关8包120/438、race×2四包62/214、原因果四包21/141，完整235MB原件两query/0模型到204745B实际Finalizer均PASS。冻结7615输入/311外部/15快照后停写，唯一full98包28748顶层/34432子PASS、零FAIL。原IO和整件抖音各n1真实并行A11/B19精确请求、0歧义、重叠13.004s，机器1/2、完整人工0/2。新共享数据/独立覆盖在B自然触发，旧runtime搜索来源两正命中自然保runtime；IO设备外推/集合混用、离散区间包络误重叠、D误升IO等失败继续留账，未投legacy解释不冒污染。完整新增0、2子能力/1共享组、79/28/51不变；最终MD仍重复完整表，全局预算未闭。500件保原封存，详[§346汇总](../eval/parallel_selected_summary_hmc_native_data_coverage_io_douyin_20261103.md)/[手审](../eval/parallel_selected_summary_hmc_native_data_coverage_io_douyin_20261103_manual_audit.md)。合法计算/重试、Trace投影/自动补齐及链上事实保留，WAL生产NO-GO。

§345复验§344同字节搜索来源候选：实际成功的显式单文件grep复用read_file输入角色，PathDiscovery.InputOrigin保runtime来源；ledger/Known Facts一致，RepositoryInput供源码专用预读/发现/完成诊断/负范围消费者统一分类，retry保typed runtime信号。搜索不签连续读取、完整成员/完成或因果，原生数值/链/权限不改；普通源码/目录/旧缺字段兼容，异构目录不猜一类来源。参考context_index的产物/导航分离和llm_contract字段适用域，不照搬覆值、容差/文本/fingerprint硬门；内容体与独立凭证/共享预算在该代仍未交付（后续有界增量见§346）。

新代工装先经真实runner参数和10项零模型检查，对实际/预期路径对称canonical并核同物理原件，保raw argv/原题/15步及错文件拒绝；旧§344不追改。相关8包295/526、race×2四包156/248、原因果四包21/141及整件235MB用户ftrace的1query/2grep到204404B实际Finalizer消息PASS，25139/2611/32不改。冻结7613输入/374外部/25仓外快照后停写，唯一full正式98包28745顶层/34422子PASS、零FAIL；源码b58b10b8aefcd6c11d7e46e49907b4189317a7f5共16Go/394增26删，2子能力/1共享组交付。原两例各一次真实并行，精确A9/B10零歧义、重叠25.425s，机器2/2、完整人工1/2：ZIP原生164/259及unknown/cycles正确，但正文错写记录包络相对窗口位置；自然只读controller/独立恢复终态限定PASS，非fullCLI/代码创作。来源新自然分支未触发，完整新增0、79/28/51不变；555件原件封存与main/远端同代独立核，详[§345汇总](../eval/parallel_selected_summary_hmc_runtime_search_alias_zip_registration_20261103.md)与[手审](../eval/parallel_selected_summary_hmc_runtime_search_alias_zip_registration_20261103_manual_audit.md)。旧失败不销、Trace投影/自动补齐保留，WAL生产NO-GO。

§344是当代未获交付的候选代，不冒当代正式能力；新代实施及验证另见§345，不回签旧FAIL。公开真实query→grep反例证明PathDiscovery默认源码使runtime命中/零命中错标source/源码未找到；另有真实零命中借用无关已验证源码负范围的公共反例。候选InputOrigin复用read_file实际输入分类，ledger/Known Facts与源码专用预读/发现/完成/范围消费者共用精确RepositoryInput；搜索仍不是连续读覆盖、量测/枚举/完成/因果证据。普通源码/目录和旧无字段不改，不从问答或匹配内容关键词设门。相关8包295/526、race×2四包156/248、原4根因/闭合睡眠21/141及完整235MB用户ftrace模型外实际查询/成文交接PASS；源码/测试/教学/helper/case/oracle冻结后停写。

本代两次评测尝试未产生真实模型调用：wrapper仅canonical实参、与原始/var路径不对称比较，/private/var同一ZIP被错拒，A产品未exec、原smoke FAIL；B ready后被取消，NOT_RUN。A0/B0请求、无工具/原生查询/INIT/答案，不冒产品或模型语义FAIL，也不拿确定性绿代验收。唯一full正式OS0/源前后true：98包、28745顶层/34422子PASS，零FAIL/非JSON/重复/未终态；554件保原封存，但不生成成功publication。完整新增0、已交付子能力0、候选2/1共享组、79/28/51不变；新代须对两边原件身份归一并保精确文件/字节/错源负控，先零模型验证真实参数形状，再轮换原ZIP与自然只读终态。详[§344失败汇总](../eval/parallel_selected_summary_hmc_runtime_search_zip_registration_20261103.md)与[手审](../eval/parallel_selected_summary_hmc_runtime_search_zip_registration_20261103_manual_audit.md)。独立内容体/查询凭证/预算、旧解释及未触发图/权限仍留账，Trace投影/自动补齐/链上业务不变，WAL生产NO-GO。

§343以9758d3628b7aa27b0687c4bb912985949d2cb4b4交付1组共享修复、2项子能力，不关闭完整任务。同步业务树仍保全线程库存与原32节点展示上限；producer在截断前发布可选`population`，区分全线程、明确物理TID的目标库存及各自已展示/省略数。进程或不能解析出物理线程的名字不猜目标；合法数字目标测得0与旧JSON缺metadata的未知分开。新计数只校验精确整数算式及原SourceRef目标一致性，复用现有线程selector解析器，不扫描用户/答案关键词，不授完整成员、查询完成、线程代次或因果资格。

工具预览与Finalizer共用库存说明formatter，按独立来源/查询先定义`business_population`再由完整账户引用，减少逐行重复而不合并查询。所有旧inclusive/self墙钟、状态、分段、原始物理端点/行号、完整凭证和因果投影保持；新增字段有显式分类，脚本renderer保必需0、不把nil补0。参考context_index的导航/原件分离及llm_contract字段适用域，不复制同step/type覆盖value、固定预算或噪声权限门。两份同值timeline实际索引padding不同，整publication与Notes仍须独立；内容体/凭证分离复用和整组预算尚未交付，不能放宽旧去重门。

13Go/499增21删（8生产/5测试），相关7包236顶层/678子、race×2四包56/110、原4根因/闭合睡眠守护四包21/141及整件235422121B抖音1nativequery/0模型通过。冻结7608输入/441外部/22快照后停写，唯一full98包28739顶层/34414子PASS、零FAIL/非JSON/重复/未终态。恰好两原例各n1、实际请求A14/B2零歧义、重叠3.895秒；完整抖音自然收到全库存25139、目标2611、展示32/目标省2579，但整答仍误排CPU竞争、倒序及直接子集合混用，人工FAIL。只读登记缺来源终态负控限定PASS：真实planner/脚本控制器/公共执行/独立恢复保overall unverified，不冒自然controller/fullCLI。初版手审误称旧reason实际转发，已按三段INIT逐字/转义比对撤回并同时保初稿与更正。完整新增0、79/28/51不变，624原件封存；详[§343汇总](../eval/parallel_selected_summary_hmc_population_readonly_douyin_20261103.md)与[手审](../eval/parallel_selected_summary_hmc_population_readonly_douyin_20261103_manual_audit.md)。Trace投影/自动补齐/链上业务、合法计算重试及旧失败保原，WAL零副作用前生产NO-GO。

§342以949ff3e01eb3557032bfd64ce5746056c3222e68正式交付1组共享修复（3子能力），不关闭完整任务。完整SourceRef/query/owner/raw/payload/窗/行域与lookup键分离，铸造凭证全长SHA-256作bounded opaque ID，不合并同payload的不同查询；两展示消费者兼容精确新旧坐标，保完整publication/Notes/字段/总体/源/窗、私有当前读取和原预算。普通账户与full-artifact覆盖共用factory，在哈希前初始化parent receipt；复制ID而改query/raw/source或软化coverage仍不能授全采集主范围。XLANE3工装改精确SourceRef选步、负控必须实际删notes，保原板/拓扑指纹/数值/关系断言，不为测试payload特判生产。10Go/469增34删，4生产/6测试；工装精度不充第二完整能力，无问答原文关键词硬门。

最终相关7包508/1358、race×2三包156/354、原4候选/闭合睡眠21/141及完整235422121B抖音3nativequery/0模型通过，保原13行/self227.101和6raw/payload；原340/341失败不回签。冻结7603输入/277外部/19快照后停写；唯一full OS0/源前后true：98包PASS、28733顶层/34384子PASS，零FAIL/非JSON/重复/未终态。A原03.2位型/子类/5操作5计数正确却占位/供给排除，有限及整答FAIL；B完整实采32节点256项旧整数账一致、主要阶段/状态正确，仍低比例排除IO/调度、拓扑升等待，整答FAIL。B重复两份2783行timeline、MD963064B及总体25139/目标2611适用域列共享P0，未投坏解释不冒污染。完整新增0、79/28/51不变，519件封存与[§342汇总](../eval/parallel_selected_summary_hmc_parent_scope_coordinate_douyin_20261103.md)、[手审](../eval/parallel_selected_summary_hmc_parent_scope_coordinate_douyin_20261103_manual_audit.md)保原。Trace投影/自动补齐/链上业务及合法计算重试不改，WAL生产NO-GO。

§341在当代为失败候选，不算当代源码交付；新代验收另见§342，旧FAIL不回签。完整SourceRef/query/原件/窗口与lookup键分离：铸造时完整凭证用不截断SHA-256作有界opaque ID；原生展示身份和预览消费者共用新旧精确格式适配，但完整publication/Notes/来源/窗/总体及当前私有读取门不减，不授完成/因果权。原340预算/引用、HMC230整publication去重及HMC275/302预览复用定向恢复；完整抖音235422121B/1696481行3query/0模型核同payload/不同query ID、原13行/self227.101及实际Finalizer。8Go/341增19删，原断言/预算/问题不改，初始前提及遗漏消费者RED均留原。

冻结7602输入/666外部/16快照后唯一full OS1/源前后true：97包PASS/1FAIL，28727顶层PASS/4FAIL、34373子PASS/1FAIL，无非JSON/重复/未终态。三处XLANE3工装依赖旧ID前缀选步，负控未实际删notes、两步误归同组；另原B1631真实全采集D状态账户因覆盖/账户铸造时parent receipt不一致而丢主范围。必须新代修精确来源选步及parent receipt，不削consumer/负控/数值断言，不再full。A自然thread_timeline选择与原resource_stack规格不符，原operator/有限及整答FAIL，补查8JSON/266原字段/10事件28帧正确不能代原计划；Bsample-only原smoke PASS而当前人工FAIL，未知类型升执行、未解析IP升入口、预览截断否定完整聚合。正确原生/当前名册已到实际INIT，不冒全部缺数。完整新增0/已交付子能力0、79/28/51不变；879原件保原，本次只推失败文档，候选留main不补成功publication。详[§341汇总](../eval/parallel_selected_summary_hmc_compact_identity_representative_binary_20261103.md)及[手审](../eval/parallel_selected_summary_hmc_compact_identity_representative_binary_20261103_manual_audit.md)。Trace投影/自动补齐、原4根因/闭合睡眠/链上业务及合法计算重试不变，WAL生产NO-GO。

§340是未获源码准入的失败代，不能作为当前已交付能力。公开旧码证明不同query/同payload的fresh observation ID碰撞使正确冲突门撤掉原生表；候选借已有完整query namespace区分ID和完整原件覆盖，保旧无query路径及精确重复稳定。3Go/165增5删，相关7包388/1171、race×2三包26/64、原因果守护21/141与完整235422121B抖音实际3query/0模型adapter通过。冷/热索引元数据不同的初始测试前提FAIL保留，最终两热查询同字节/不同ID、全部13行账户及actual Finalizer说明通过；6份raw/payload清理前留存。参考context_index/llm_contract的导航与字段归属，不复制值覆盖或噪声权限门。

冻结7600输入/279外部/13仓外快照后唯一full失败：97包PASS/1FAIL、28726顶层PASS/3FAIL、34355子PASS/1FAIL，源前后true，无重复/未终态。重叠库存原9查询14成员/自身46499B不变，但整提示130854→136274B超原门；Extract原生引用上下文与来源导航135574B亦回归。保旧预算/断言，不删除事实、缩查询总体或拿同字节合并查询来求绿；候选不提交、不重跑本代full。A原有限IO数值/12表正确但BIO多数空闲及队列/带宽/线程等待/IRQ因果越权，smoke PASS而有限/整答FAIL；5解释单元只坏unit0实际投递，省9072B，不冒未投文字污染。B只读缺来源负控限定PASS，proof verified/overall unverified与同代父子4原件1链接准确，非自然controller/fullCLI。完整新增0、已交付子能力0、79/28/51不变，419件封存；本次只推送失败文档，下一代修共享坐标/预算。详[§340汇总](../eval/parallel_selected_summary_hmc_query_scope_io_registration_20261103.md)和[手审](../eval/parallel_selected_summary_hmc_query_scope_io_registration_20261103_manual_audit.md)。Trace投影/自动补齐、原4根因/闭合睡眠/链上业务及合法计算/重试不改，WAL生产NO-GO。

§339将同一次当前查询已发布的typed业务tree自身账户复用到原生摘要。一次索引以完整SourceRef、ObservationSpan、主体/对象绑定，另核线程、名称、物理起止行与完整配对端点；负、损坏、未知窗、未闭合、重复或跨查询/源/窗/owner不借值、不补0。复用原traceBusinessTreeAccountText完整producer Notes（自身墙钟/状态/离散区间/省略/未知），保原13行、所有行坐标、ID/view不动，不从展示子项重算self。summary/table/无边事实图共用说明，但不增加采集完整性、查询、因果或完成权限。参考span_analysis的自包含账户与window_utils交集意图；其query_spans选相交行却聚合原c.dur，不作为本项目裁窗总量，保完整直接子区间并集和逐账户状态求交。

同批原生展示拒绝反馈只定位精确可选字段：原binder失败、存在requested_dimension_indices且只读副本仅去该字段后绑定合法，才给该字段修补提示。原selector/kind、event_selection与无关块保持；不自动删字段、换ID/view/窗、复制值或绕过原全发射/patch门。其它原生选择器、文本、字段、因果错误保原诊断。共享教学不再笼统否定显式native状态：generic计数/计时不证执行态，而显式状态只说明自己的owner/区间；self墙钟不等于running，也不证等待机制或根因。

8Go/625增6删（4生产/4测试），源码949632a62f279deac998c8fa8ddf9003f83ce0e7。加行破13坐标合同、测试nil前提/错误Extract全文要求/缺brace及中断尝试均保留；修实现或测试前提，不降旧断言。最终相关7包356/1148、race×2三包26/64、原因果守护3包21/141及完整235422121B抖音2query/0模型实际adapter通过。Extractor只保精确引用，Finalizer保完整全窗/裁窗self说明；模型外临时raw/payload清理缺口明示，不冒字节已归档。冻结7598输入/426外部/17仓外快照后停写，唯一full98包28728顶层/34356子PASS，零FAIL/重复/未终态。

自然两原例各n1、实际精确请求A11/B15重叠24.934秒，smoke PASS但完整人工均FAIL，原03.2有限也FAIL。A五操作/五独立计数和精确位型正确，正文仍将known大数断占位、子类计数/差值式错误并排CPU供给；坏unit1/3及aggregate哨兵note实际未投，不冒污染。B32节点wall对旧独立整源oracle保真，旧makeApplication裁窗错配未再现；仍将attach自身运行填总区间列、S总体套余集、956段累计Ready升一次及CPU/IO越权。旧tree8账户已到场；新native13行摘要未选/新所有权反馈均未自然触发，不冒新展示自然PASS或一概源缺失。本批只读/其它二进制未跑；完整新增0、共享交付2组、79/28/51不变，624件封存。详[§339汇总](../eval/parallel_selected_summary_hmc_business_account_native_repair_20261103.md)及[手审](../eval/parallel_selected_summary_hmc_business_account_native_repair_20261103_manual_audit.md)。Trace投影/自动补齐、原4候选/闭合睡眠/链上业务与合法计算/重试不改，WAL生产NO-GO。

§338补齐可见原生载体到可读字段的共享交接：原render只接scalar TraceEventSemantics，资源/CPU区间及frame map/callstack/GPU、NAPI点、EBPF区间虽已由严格解析器识别，模型却仍可能只见opaque载体。ProjectTraceEventSourceRecordPreview复用已有wire owner/typed PluginFields，fresh marshal为内部JSONL source_record；精确ns/秒与record_time_role区分资源事件、区间起点、点与引用帧锚。源帧数量/深度不授执行顺序/完整展开，GPU锚+duration不授GPU起止区间，source ID不冒query observation ID。旧scalar语义优先，zero/negative/unknown、状态/编码/NULL不改；不是新观测、source admission或查询权限，不新增SQL归档解码/隐藏读取。参考core/llm_contract.py的源字段归属及context_index.py的可发现导航，不移植文本/容差/fingerprint权限门。

共享展示仍扫描128KiB/256行、最多32完整行及整个16KiB；先预约全部教学/尾注/导航，再选择整对象，超长行省略不裁字段/ID，后续小行仍可进入。公开RED十种变体；首轮green教学误入JSONL fence的失败保留，冻结前修正，不改断言。6Go/692增17删（2生产/4测试），源码13c91b982ce67c680cc240610bbd283b06dd4edc；最终相关7包113/198、race×2三包24/40、因果守护3包21/141与完整235422121B抖音实际query/消息回归通过。冻结7594输入/256外部/14仓外快照后停写，唯一full98包28721顶层/34331子PASS，无FAIL/重复/未终态。

两原自然题各n1、实际精确请求A12/B15最大重叠12.552秒，smoke均PASS而完整人工均FAIL。A默认SQLite准备和资源source_record自然到达，旧时间×100/帧数错误未复现，统计768/128/512正确，但正文两次10.055错原边界10.050000及调用角色过断；14.1增量统计协议仍未证。B完整用户抖音首次真实模型执行，独立整源oracle保669.351/self227.101及32已发布成员账户；正文却把完整makeApplication153.066ms/.184269套裁窗144.906ms运行，表保152.955ms/.184158，与尾段重叠0.111ms，并混self与CPU执行。实际上下文明确提供两账户，不能推源缺失；A仅1/3、B2/6调查单元展示，未投坏解释不冒污染，原生复用/整单元预算仍开放。无图/answer patch、新坐标修补未触发，本批不重签旧只读终态。完整新增0/共享子能力1组，79/28/51不变；469件及[§338汇总](../eval/parallel_selected_summary_hmc_native_carrier_preview_douyin_20261102.md)、[手审](../eval/parallel_selected_summary_hmc_native_carrier_preview_douyin_20261102_manual_audit.md)保原失败。Trace因果投影/自动补齐、原4候选/闭合睡眠/链上业务不改，WAL生产NO-GO。

§337将§336候选的原生completion字段定点修补作为1组共享子能力交付：只有原binder已拒绝的unknown_id/wrong_view才沿精确失败索引关联提交坐标；优先完整ID相等，其次完整命名空间边界后缀仅作建议。一个错误对应多个不同ID、没有匹配、其它错误或预算省略时，保原全名册fallback；metadata始终保全部当前坐标。最多4KiB/16完整单元，整对象省略而不截ID或候选列表。提示不得接受别名、恢复失效来源、自动替换ID/view/结论；原重试仍过原source binder，先前已受理状态失败时不变。参考core/llm_contract.py的manifest所有权及精确字段定位、context_index.py的来源导航，不照搬文本子串、±0.5%数值或fingerprint作权限门。无新的问答原文关键词硬门。

§336全仓失败后另代确定性复现了旧测试的适用域错误：整份AnswerDocument JSON查768，会把合法opaque observation ID/host reasoning metadata当成复制，也漏掉其它值的内联复制。§337只在测试层改为精确native块的selector-only JSON形状与完整ID/view校验，10种不同值/内联字段/错ID或view/缺selector或目标块负控仍拒绝；原显示值、无因果边、同源恢复及源不变断言不放宽。使用私有SystemGeneratedKind区分模型块与合法native自动补充，保原模型块人口及独立lead；不是靠ID前缀或数值关键字判权。7Go/448增6删（3生产/4测试）包括上述共享修补，测试精度修复单列工程项，不冒第二个完整能力。旧§336原全仓FAIL/两人工FAIL及仅文档推送a014ec6d59987233f16df26c45b02c70494b7411保留，不创建其成功publication。

最终相关6包126顶层/372子例、race×2三包68/74、完整82838676B网易云实际1nativequery/0模型及消息交接通过。冻结7589输入/337外部/17仓外快照后停写；唯一full实际0，98包PASS/12无测试、28717顶层PASS/45SKIP、34316子PASS/14SKIP，267102 GoJSON，FAIL/非JSON/重复/未终态0。两原例各n1并行，请求A11/B2精确配对、无歧义，最大重叠3.708秒。A原资源身份主列表保5操作/5计数及精确位型，但原机器/有限/完整人工FAIL：大整数误断占位、子类前后矛盾及缺测外推。B真实planner/脚本独立恢复只读负控限定PASS：proof verified而缺来源终态仍overall unverified；不冒自然controller/fullCLI。新定点completion提示两例均NOT_TRIGGERED，不签自然效果。

原生event_selection曾在A完整提交被拒；仅改table→summary后出现两个summary的结构拒绝，不证明selector已通过binder。随后两次patch回落手写明细并补维度受理，形成高ROI的精确原生复用/修补交接待复现项，不能以改kind或放宽断言补救。实际INIT只投8解释单元中的0/1，未投坏解释不冒污染；原始全字段/缺测范围与正文错述分开审计。03.2不销，79/28/51、完整新增0、共享子能力1；489件原件及[批汇总](../eval/parallel_selected_summary_hmc_selector_wire_identity_registration_20261102.md)、[手审](../eval/parallel_selected_summary_hmc_selector_wire_identity_registration_20261102_manual_audit.md)保全部失败。后继优先可信可读预览和精确原生复用，不追同例求绿；Trace因果投影/自动补齐、原4候选/闭合睡眠/链上业务不变，WAL零副作用前生产NO-GO。

§336为共享native completion拒绝增加字段定点坐标修补候选：失败索引、提交ID/view、当前完整候选与匹配方式共同提供；精确ID或命名空间边界后缀仅软导航，不恢复权限、不接受别名、不自动改选择或解释。最多4KiB/16完整提示单元，超预算不裁ID，歧义/缺匹配/其它错误保原全名册；metadata不丢全名册。原binder、已接受状态及因果/计算/自动补齐合同不变，公开RED与相关/race通过。

本代冻结7588输入后唯一full却失败于旧HMC279三展示分支的整JSON搜索768复制断言；当前不得先推定是生产复制或ID误报。候选5Go源码暂未发布，只提交失败审计，后继新代复现且保原禁止复制合同/负控，不改冻结断言求绿。两原自然例机器PASS/人工FAIL：IO四组原生正确但正文越权排除IO；资源4事件/3组/11帧正确，正文512错256及完整展开越权。新坐标提示未自然触发，完整新增0/已交付子能力0/候选1，79/28/51不变。397件与原全仓FAIL保原，不创建成功publication。

不透明转换载体的预检输入可读性升为共享欠项：模型对base64源记录错解时间与帧数，而后续确定性查询正确；错误未投实际finalizer字面，不冒最终错数根因。原手工expected的子类型name状态也与既有NULL-ID协议不一致，不能盲改生产或静默更新冻结预期。完整82838676B网易云1query/0模型回归、Trace投影/原4候选/闭合睡眠/链上业务保留，WAL生产NO-GO。见[§336失败代](../eval/parallel_selected_summary_hmc_coordinate_io_resource_20261102.md)及[手审](../eval/parallel_selected_summary_hmc_coordinate_io_resource_20261102_manual_audit.md)。

§335在共享代表导航生产点增加完整字典名册的有界回退：旧自包含完整行若全部可展示则保持；只有组/选中/未选存在省略且完整字典能放入同一原剩余预算时，复用精确来源元组及组规格。内部JSON仅为成文上下文展示语法，groups/sources零起始索引有明确教学和独立逐项重建测试，不是公共查询结果/工具输入schema，也不能恢复Catalog权限。保每成员queryID、完整来源代次/状态、选择原因、执行结果/次数、原latest attempt及全部尝试结果分布；原顺序稳定，不按名称/相同字节/TID相似度合并身份。复用当前RepresentativeNavigation精确join；缺join/重复ID/规格原始表示不一致/计数不符退旧路径，不授完整性。整份字典过大时仍完整单元预览及显式省略，不裁字段、不改24KiB/extra预约、计划/选择/执行/重试。完整仅指本选择成员人口，未匹配、后续/范围外查询、量测与诊断各自独立。任务规格组与业务内容相似性只作软教学，不扫描问答原文硬门或自动改view。

实现4e8927f4521792197474611e86470e5b12683b02（4Go/352新增），公开7/8 RED到三阶段8/8 GREEN、精确身份/超预算/陈旧负控、race×2及原合同相关通过；冻结7585输入后唯一full98包28712顶层34295子PASS。完整82838676B网易云原件1query/0模型再次保护627.645/194.581账户及实际Extract/Finalize交接。A实际INIT自然使用4源/2组/8成员字典，全部member/group/attempt分布精确还原且4未选0省略；但原选择显式event_search而非resource_stack，9资源extra不代原合同，正文状态错计与表面覆盖仍使11.2有限/整答FAIL。B原自然父/子controller及planner只读登记/恢复、新执行和source/proof/run终态有界人工PASS，不冒完整CLI/其他框架。完整新增0、共享子能力1、79/28/51；508件原件与相邻main/远端另核。[§335汇总](../eval/parallel_selected_summary_hmc_representative_roster_registration_20261102.md)和[手审](../eval/parallel_selected_summary_hmc_representative_roster_registration_20261102_manual_audit.md)保旧FAIL、歧义请求及未触发分支。Trace因果投影/自动补齐、原4候选/闭合睡眠及链上业务保留，WAL生产NO-GO。

代表终态在模型答案已选定、探索分支汇合后确定性调用受信Catalog生产入口。仅当前live selection可交付；同run全部已跟踪分支（含中间保存失败的真实尝试）先合并为独立view，不回灌fork；授权与全部原件Resolve在发布前后复核，执行digest在发布前后相等才签index/selection/SHA。失败/撤权/取消不发有效路径；已写出的不可变文件仅历史导航。run私有成功内容键允许同字节终态复用，不读latest JSON恢复权限、不反复改可变alias。宿主附加独立“抽样检查记录”并留typed INFO回执，不进入模型primary/principal或替诊断结论；选择、保存、交付不等于查询或分析完成。

§328两例完整人工及唯一full失败均保原件；§329用ShallowClone修新夹具copylocks，独立精确逆变换登记业务树教学演进，旧SHA/负控不放宽，canonical golden仅按原入口更新。新代唯一full98包28674顶层34127子例PASS，冻后输入未改；§328旧失败不回签。§329sample-only原件/原生事实/目标自动补齐有限通过，unknown执行状态的正文误述仍FAIL且实际关键事实充分，不能归因丢失或错误reason重传。只读登记缺来源终态原混合负控限定PASS，当前proof不授source/整体完成；不冒fullCLI。3组产品子能力与完整能力0分开，79/27/52不变；旧9组及未覆盖保持，WAL生产NO-GO。详细边界与main交付见[§328失败代](../eval/parallel_selected_summary_hmc_terminal_business_publication_20261030.md)、[§329实现与验收](../eval/parallel_selected_summary_hmc_teaching_compat_binary_registration_20261031.md)。

HMC §249把代表入口的前置计划字段直接投影自实际`TraceQuery.Parameters()`，仅排除逐采集不适用的source/path/business_span_ref/comparison/catalog_query_ref。模型schema要求显式view，保普通字段类型、枚举、边界与兼容元数据，短教学不复制整套查询说明；字段与顶层约束普查要求未来变更明确审查。零计划页只解释缺少的步骤，有计划页提供可选当前代表动作，不自动猜目标、选样或执行。同根补计划保原catalog/query/attempt身份；schema-bypassed直接Execute的旧兼容不因此收紧。

来源域也不由文件所在位置决定：运行时调用位置、栈、路径和检查状态属于原生观测，只有另需当前实现证据时才声明source_location。当前源码仍可用，但不是所有外部观察的默认必需义务；明确源码、mixed、当前版本与显式排除规则保留。完成拒绝可显示已有typed mode/outcome和至多三条required source_location的索引/原句，便于定位错误声明；诊断不改分类、引用门或waiver，不扫描问答原文作硬门。

HMC252将多表面维度语义的schema教学收敛到唯一role描述：按所求信息分类，不按主体名词、存放位置或交付动作推图/源码义务。缺diagram_hint仍拒绝不完整typed声明，但重试不把尚未接受的role说成已确认意图；模型可补真实图载体，或提交完整纠正后的分类。独立明确图/源码义务仍校验，不由此自动重判用户请求或豁免当前源码要求。

**资源成员的成文交接（HMC §248）**：有限命名目标问题中的`resource_stack`聚合不凭通用Subject匹配，也不整包进入通用RichNotes。专用展示通道重新通过既有严格payload、来源、时钟、窗口及当前请求范围校验，再以原生事件owner逐成员选择；线程与进程身份分开。原查询总体/原交接省略、选中成员/另排除成员和展示预算分别表达。只有精确查询选择器能保留该查询已查空的边界，all-query空不推导每个请求线程为空。实际预算内发布的查询才补入展示来源计数，不修改完整ledger、因果池或原Subject；4查询/64KiB不足时整查询省略，保留完整符号和来源。无命名目标及因果诊断仍沿原路径，资源栈仅是事件调用位置，不赋运行/等待时长、泄漏或响应根因。

HMC §255进一步区分目标投影与执行事实集合：有限事实问题中，本轮真实执行、私有来源/代次及原窗口均合格的其它精确线程/进程查询，可作为独立补充事实保留。补充表不默认展示、不抵扣请求维度、不取得成员全集或根因权限；目标内查询优先占用原有4查询/64KiB预算，范围排除与预算省略分别计数。广域查询仍按成员精确投影，旧缓存或复制JSON不能借此进入；不从用户原文或被拒分析对象反推授权。时间、未知单位和原深度顺序复用既有原生格式。已查空保留选择器/窗口及零计数说明，但不制造“无匹配记录”成员行或伪图事件。

HMC §249为精确已执行的资源选择器增加同一`runtime_measurement:{observation_id,view}`事实复用：summary保逐事件/同采集owner及质量，members保物理帧身份、原深度、符号与地址字段；空查询保请求主体与未知观测身份，不借另一原件线程名。源深度不是执行顺序，缺层/同层歧义不拼边，源数量字段没有单位声明时不统一写字节。最终来源装饰之后签发独立私有资源凭证，建立合同时再核当前物理来源、请求目标与窗口；JSON不能恢复授权，源变代或字段篡改失效。复用现有摘要/表/无边事实图与恢复路径，不自动开放请求未允许的图，不满足独立关系图义务，不混用采样总体/完整成员权限；不新增ledger事实或默认重复附表。原专用资源交接与合法因果路径保留。

HMC §250在既有有限事实展示域内将资源事件summary设为唯一原生默认，members源帧继续独立选择；私有publisher同步验证该固定形状。显式summary避免重复，显式members不吞事件summary；当前空结果保请求身份与未知观测身份。默认事实不改模型解释、不补源码/关系/因果义务，不改变通用展示域门或原始观察。是否自然选择完整帧以及正文是否与原生表一致仍需独立验收。

HMC §279把已验证的完整查询事件统计作为可选第三张distribution表复用到原生摘要、表格及允许的无边事实图。按原生owner/线程与进程实例、资源族、操作、子类型和单位保持独立组，NULL/未提供/无效/负值与已知0分开；合计直接取已校验的精确值，不从事件/帧预览重算。统计表独立8KiB并核三表完整publication的64KiB，整组省略且披露原查询总体、上游及本表省略，不改完整payload。极端无空间时精确查询保原两表，并由私有预算状态给成文导航；规范全owner查询没有旧两表资格，三表不可发布时仅保原resource rich事实，不声称原生统计表已交付。heap/mapping源size的bytes协议同步用于旧事件展示，其它族单位仍未知。

规范全owner查询（thread scope、PID0、空线程名）仅在新统计三表路径取得私有展示凭证；消费时须有RequestModel且无非cursor目标。命名线程/进程仍保旧精确投影，不让全owner表或supplementary回流；legacy两表、JSON、过期来源、错误窗口不借新路径获资格。统计表不默认重复附加、不授MemberSet/DisplayPopulation、关系、存量/泄漏或因果权限。源记录的私有预算状态经完整来源与资源payload相等桥接到规范化ledger，仅忽略ToolCallID导航差异，不从展示文字重建私有凭证。

同一次`BaseAgent.Execute`内，动态schema经既有筛选后的精确工具名称集合发生变化时，当前请求附一次临时时效说明；旧不可用回执保留，但只描述其原轮次。首次、未变、重排、跨stage或空集合不额外提示，既有缩小/emit-only说明优先且不重复。提示不写持久历史、不另建allowlist，不修改来源授权、schema或执行准入；同名工具参数变化仍由当前schema自身表达。

资源栈view（`resource_stack`）的公开入口使用完整EOF扫描而非大文件裁剪索引，复用同一解析器与资源汇总；只保资源载体，最多65536记录/32MiB，超限继续扫描验证来源和质量，但不发布前缀资源计数。单子源bundle须通过完整来源身份和identity时钟证明；多源、变换或缺帧不伪称完整栈。扫描及私有汇总后均检查取消，发布前复验来源代次；不影响原CPU或因果查询路径。实机非空栈与大规模重复栈导出的性能另在17.6/17.7验收，构造SQLite入口验证不代替设备收据。

概览入口保留唯一typed目标自动补齐。另以`RequestModel.runtime_thread_lookups`保存用户给出的查询定位线程，与诊断焦点分开：原句必须属于当前请求，身份须由统一整词匹配/完整线程选择器绑定；泛化“有哪些线程”不能授予附件中发现的身份。仅观察型线程输入view可继承唯一lookup，显式调用/真正焦点优先，多输入不猜选，探索游标不能覆盖lookup，不创建根因焦点。补齐后仍缺选择器返回可重试参数错误，不产生缺证统计；原生身份/状态不可计量则显示未知，不补零。

**身份与聚合选择范围（HMC-01.3/04.5/16.4）**：`internal/threadidentity`是查询和typed证据共用的线程选择器语法，完整身份解析要求所有重复ID一致并在PID域内；模糊名称查找不产生精确身份权威。Analyzer线程目标先保原PID范围校验，再规范化`ui-10 (tid=10)`等显示形式；自由文本不进入此解析器。有限命名目标的最终上下文可由`TraceQueryAggregateSelectionSubject`保留其已验证聚合：先校验具体producer的payload、来源、窗口、角色及解析后的选择对象，再检查所选对象与用户目标的关系。目前接入process_profile；后续聚合需各自的typed decoder，不能仅凭query hint放行任意旁邻记录。不改变原ledger的事实主体，不给进程成员或概览分配根因资格。

`named_target`在发布RequestModel前还验证每个规范化目标的已有source_quote：正PID/TID须有精确数字/完整选择器出处，匹配名称不能证明模型附加的ID；name-only按既有标识匹配规则证明名称且不编PID（保原snake/Camel别名语义，不宣称字节级comm身份）。复用lookup的身份出处原语但不借用其角色/路由，不从同名、父子关系或成功探索游标改写用户主体。错误声明保留旧Mutable，返回共享JSON修复教学；正确主体继续供默认工具选择。该门验证数值/名称出处，不证明相同数字下process/thread种类的自然语言语义，亦不修正原query已验证的显式选择。

**完整睡眠统计（HMC-04.5）**：已有目标时间线的`target_window_states.sleep_inventory.state_statistics`在所有明细、链深度、分支和时长筛选前，分别提供S/D/调度器标记IO等待的次数、窗口内逐区间总时长、均值和最大值；复用window_stats/wakeup_chain/root_cause_rank/frame_root_cause_bundle入口，不新建另一套配对或根因引擎。`interval_sum_ms`/mean是逐区间统计，与既有union总量分开；源区间重叠时不得混用分母。工具预览和独立`target_sleep_state_summary`观察同源发布；总体、分状态摘要和区间登记在同一typed事实索引，显式窗的有限状态/次数问题无需额外声明唤醒关系也能保留统计上下文。它只计量已构造状态区间，不证明物理完成、Binder关联或等待机制；未知头部、缺唤醒、链裁剪等边界不因均值/最大值出现而改变。

**gzip内SQLite（HMC-17.7）**：完整运输验证后的内层SQLite复用同一只读导出helper、held view和发布事务，不重开临时路径或启动第二个源事务，也不调用外部转换器。`ExistingTraceDBSource.Path`仍定位压缩原件，其Bytes/SHA256/Generation必须等于gzip的Decoded三元组；外层Result.Input与gzip Source三元组继续绑定压缩原件，准备器同时校验二者。默认Prepare保留实际消费的封存DB，显式Convert保留/不保留/指定DB路径使用原无覆盖发布与回滚规则。仅支持给定自包含rollback-journal表示，不能由此证明压缩前原库的生命周期；gzip头名字/mtime和旁邻文件不作为DB身份、旁件或时钟证据。外层压缩预算、内层解压预算和SQLite原有资源边界不变；失败不借别的输入或旧缓存。

**按引用保留共享字典（HMC-17.7）**：core args键/文本值、AppStartup阶段名和HiSys事件域/名称先按实际SQLite INTEGER引用收集身份，再全量审计字典，仅在Go内保留引用所需值及其失效身份；引用只是驻留计划，不为消费者行或名称授予有效性。所有引用都处理，不按固定数量截断；未引用坏行和重复键仍计入全局诊断，`RowsEmitted`仍是全表有效身份数，另用`dictionary_references/dictionary_entries_retained`披露引用/驻留数。core保留非负ID/严格文本策略，共享扩展字典保留整个int64及TEXT策略，两者不互相套限；重复身份不能被后续合法值救回。游标关闭后才发下一查询，无N+1访问，不建原库索引或写原件。该边界约束Go字典驻留，不宣称整个转换常量内存：全表扫描、core既有排序、SQLite键分组及原256MiB堆预算仍存在。

**gzip统一输入运输（HMC-17.6）**：默认准备经`hitraceconv.PrepareFile`与显式`ConvertFile`共用一次有界完整解压，持有冻结的内层视图，再由原provider解析。单member、CRC/ISIZE、尾部、大小/压缩比、源与解压代次全部验证；坏压缩、取消、源/输出换代及清理失败不作语义fallback。已知RMQ/OHOSPROF/PERFILE2/SIMPLEPERF/OpenHarmony raw及SQLite按内层精确格式选路，嵌套容器及未知二进制不递归猜解。`gzip_input_v1`只记录外层/内层字节摘要和代次，不进入capture_id、时钟映射或因果授权，不能代替嵌入HIPERF的Standalone/PerfTransform凭证。默认DB保留策略在内层分型后决定，显式ConvertFile选项不被重写。

完整UTF-8文本经全量验证，无覆盖发布原文字节，返回独立`gzip_trace_text_v1`运输收据；不铸systrace生产者、事件数或因果凭证，不伪造bundle。CLI/REPL明确显示完整解压及事件尚未统计，附加分析再识别事件；显式DB/trace_streamer选项不静默忽略。行号只属于完整解压材料，预览不替代完整查询。独立`PrepareGzipTraceText`兼容入口复用同一解压原语。无主systrace的inventory、sample-only及retained-DB结果仍保持空systrace字段，物理bundle遵从指定输出目录；ZIP/gzip的外层路径不能伪装成内层raw perf文件，原始容器来源在独立provenance中保留。

**ZIP普通命名二进制成员（HMC-17.6，§262）**：共享选择器先检查整个目录的路径、重复名、加密和文件类型；旧`.sys/.htrace`候选保留，其余普通成员以固定64字节前缀识别已有RMQ/OHOSPROF/PERFILE2/SIMPLEPERF叶子。探测从持有原件的压缩区段读取，单成员1MiB、全包8MiB限制的是实际压缩输入（含解压器预读），且可取消，不只限制解压输出。多候选拒绝自动猜选；显式成员也不绕过全目录安全。无法安全判别的成员失败，不静默跳过后宣布唯一；未知二进制、SQLite、任意protobuf及嵌套容器不因此开放。候选前缀仅选路，选中成员仍须完整CRC/长度/摘要、原件及封存成员代次验证，再经原decoder和发布收据获得查询能力。来源元组允许普通名称但不授查询/时钟/因果权限；sample-only仍没有调度轨迹，CLI/REPL/命名路径继续复用同一准备服务和完整查询材料。

**ZIP普通命名文本成员（§271）**：二进制64B快路未命中时，与gzip复用16KiB物理行前缀识别，实际压缩输入预算不变。候选不是完整文本；选定成员经原ZIP安全解包、CRC/尺寸/代次检查及完整UTF-8/NUL/行长验证后，与gzip复用持有视图的无覆盖文本发布。独立`zip_trace_text_v1`收据保归档、精确成员、完整输出字节/SHA/代次，不借gzip或语义转换收据，不造bundle、事件数或query-ready。共享准备核对完整收据后才给原生查询材料；CLI/REPL复用类型化展示，保成员身份并明确事件尚未统计。错误选择可恢复与真实坏源终止仍走原边界，不新增嵌套容器、任意二进制或SQLite导航。

**命名ZIP候选导航（§264–265）**：只探测已命名原件，复用完整ZIP目录安全审计及共享有界候选选择器，不提取、不准备、不签事实或查询权限。导航最多展示64个完整成员名/16KiB名字字节，同时保完整候选数和预览完整性；失败、取消、超预算或来源换代不发布前缀库存。现有classifier获得该结构化数据；源码义务与可选安全导航正交，typed采集意图另行决定是否必须提前准备。省略/default/allow来源策略不吞掉内容已确认的原生reader候选，源码-only问题命名坏fixture也不会被强制解码。classifier与Explorer分别有32KiB encoded JSON预算，按整记录省略并披露计数，精确成员仍需普通准备完整验证。Explorer通用及运行时分支复用当前实际受限工具面，仅在trace_query可用时展示同一调用导航。外部父目录权限不扩大，不从自由理由或问答关键词修改源码义务。

**成功成员回接补齐（§264）**：当前run的原生成功查询在共享私有来源代次内登记唯一准备材料；固定大小账本记录首个选择，一旦不同原件/成员/代次则本轮保持歧义，不因工具结果裁剪变回唯一。补齐仅在无显式附件/路径且非双侧比较的既有默认分支消费，并独立核对当前typed命名范围和完整材料代次；多候选不回退挑另一原件。准备成功但未查询、失败、取消、历史JSON和新run均不能授予该回接，裸ZIP普通查询仍不自动取已选成员。窗口、业务焦点、链上因果资格与原自动补齐规则不变。

**普通命名gzip候选（§267–268）**：同一受持有原件最多消费1MiB实际压缩输入（含已读外层头、gzip元数据与解压器预读）；先请求64B解压前缀，复用既有二进制叶子内容签名。未命中时最多读取16KiB解压前缀，跳过物理空行/注释后，仅用共享parser的锚定首数据行语法提供文本reader导航，不按事件名、后缀或正文关键词猜格式；空deflate块也计入实际输入预算。候选不解完整文件、不签CRC/尾部/单成员完整性或query-ready；完整共享准备仍是唯一验证和发布者。预算内未识别是unknown，不取消原有显式准备；未知/嵌套容器或SQLite不由此新增导航。取消、输入换代/关闭失败撤销候选，gzip Name/Comment不是身份或格式证据，源码-only问题也不因候选出现而强制解码。真实文本仍复用流式及窗口查询，整索引250k上限不变。

**小而密集Trace的显式窗恢复（§269）**：小于64MiB仍先走原整索引；仅实际单因子事件预算错误、原请求已有合法显式窗时，复用共享窗口索引，继承失败构建的250k预算，不使用大文件重视图的较大预算。关系/填充重试同样只接受单因子预算错误；取消、复合物理失败及完整源集合代次变化不恢复成功。无窗不猜时间范围，既有大文件窗口预算不变。流式线程状态另将物理事件头的最大时间与窗口内选中事件尾分开：冷扫描跳过窗外行后抵达EOF，不能拿选中尾裁短合法窗口；真实物理尾仍明确披露未覆盖，冷暖扫描不改变请求时间窗。Trace因果投影和成功查询自动补齐仍沿原请求与原件凭证执行。

**命名路径准备（HMC-17.5）**：每次Run创建独立`traceinput.Coordinator`，经`types.TraceInputPreparer`句柄贯通BusContext、AgentContext及子agent，不序列化、不写入sticky附件。typed准入、公开`trace_query`、系统补齐共享成功材料和同路径并发准备；选择器仍无转换副作用，底层BuildIndex/流式parser仍只接收准入文本或bundle。cmd/REPL绑定稳定runtime锚，不能用Run结束时删除的WorkDir。原件、派生查询路径只凭有效进程内收据归一，同名/同字节独立采集不合并；准备失败不借其他源。正缓存每次验证原件、派生物及引擎实际选中的完整源集合，查询后再验证，防止同轮成员换代混证。取消等待者不取消持有者；持有者取消先回滚再允许存活等待者重试，失败不跨调用负缓存。完整文本沿原查询路径工作，二进制预览不替代查询材料。自动补齐按query-ready路径计算预算；已准备的`.sys`或无后缀路径只凭完整typed载体与收据识别，不扫描用户/答案原文判定Trace。

**正常查询的精确ZIP选择（§263）**：`trace_query`以原件`path`与可选`archive_member`表达选择，通过可选`TraceInputSelectionPreparer`接口进入同一准备服务；旧path-only接口不变，不支持选择的实现明确拒绝而非忽略。缓存按规范原件路径与请求成员分开，物理原件代次守卫独立；同包工作串行，不同成员不共用成功或失败。显式成员不把裸ZIP变成无选择别名，派生查询路径不能再带运输选择器。原件变化使同包选择失效，单个派生物损坏不污染健康成员；未选多候选仍拒绝。执行目录记录原件代次与实际成员，已有派生窗口重放保留对应来源，双侧工具量测各自绑定。§264已为当前成功唯一成员补回无focus自动补齐（见上）；未成功查询、歧义或失效仍保守跳过，不从第一份缓存猜选；原有单源、显式时间窗和因果投影合同不变。选择不证明跨成员可比性或因果，也不新增解码格式。

已有typed trace命名入口遇到唯一的生产者`multiple_trace_members`错误时，可保留待选择导航让后续查询指定成员；这不是准备成功或可查询凭证。取消、不安全目录、其它错误及错误join不转为待选；比较中pending+fatal且没有ready一侧仍失败。§265拆开可选导航与强制准备，真正mixed/source_explanation义务保留；§263/264因入口耦合失败的历史结果不改签，修后自然验收另记§265，不以预填profile或scripted回归代签。原件命名也不授予任意仓外目录发现权限。

§266把共享准备器的成员选择错误与物理坏源分开：唯一typed歧义、错误成员/成员语法或非ZIP上误带成员参数，经有界单因解包转为既有`trace_source_selection/action_recommended`。失败仍无查询结果或准备权限，正确重试必须重新走完整准备与查询；普通JSON教学不混入转换CLI参数。无候选、CRC、命名空间、代次、预算及混合fatal保留终止边界，取消保原取消通道，不清全局锁或扫描错误文本。命名入口只延后“需选择”而不把错误选择标为ready；成功成员的显式窗自动补齐沿用已有凭证。

模型`negative_observation`是有界缺失声明，不是执行收据。共享schema/探索/成文教学与aggregate、ledger及claim-binding展示统一标注其零结果尚未确立；编译器私有归属不受模型origin/provenance字符串影响，也不与独立原生零观测去重合并。原声明和原权限保留，投影不再给模型零值数值权威，emit/patch不据其生成系统“已验证未命中”补充。真实查询的空结果仍按自身来源、筛选、窗口与完整性展示；日志/MCP原件不必依赖Trace查询，也不因成功响应自动获得全集零的证明。仓库`negative_search`合同不变，不以问答关键词阻止成文。

**来源、执行与事实覆盖分层（§265）**：来源权威快照的共享判定保持不变；成文提示不再把来源车道可组合写成目标分析`combined_ready`。读取记录、确定性查询结果记录、MCP及命令量测分开说明，记录数不冒充调用次数；合法日志/MCP事实不以trace_query为必要条件。有限窗口读者卡只列实际生成的受信事实及其维度，真正零记录结果保留，未展示不当作零或不存在，其他结构化事实仍按原值/来源/区间使用。目录授权拒绝由生产者精确Repair码标明，与工具面执行前拒绝、实际文件读取分开；extract/finalize共用整行JSON历史投影（12行/16KiB、整路径、省略计数、去重不当调用计数）。这些是历史操作，不授当前访问权、准备成功或因果资格。StableAbsent及模型理由仅为工作流/建议性交接，不是原生no-hit或不可读证明；同一理由不重复传递。分类教学区分记录中的栈/调用位置解释与独立当前源码解释，但不按自由文本删除已接受的源码义务。

**准备产物的原生量测归属（§263）**：在完整bundle schema/摘要/准入及前后代次验证后，准备器封存可读systrace/perftrace叶集合。`TraceMaterial.OwnsQueryArtifact`仅供独立受信原生事实的来源交接，整份材料仍须当前有效；原始二进制、数据库、准备回执及其它绑定文件不因此成为查询叶，也不产生原件别名。集合仅存进程内，模型JSON不能恢复此权威。工具和`RuntimeMeasurementPair`共用这一判断，避免manifest与实际叶路径不同造成成功量测被标陈旧；普通文本经引擎提升到sibling bundle的路径另待公开复现，不声称全覆盖。

HMC §259允许Darwin已命名可读原件位于不可列举目录：仅目录Open/ReadDir权限错误触发原生`getattrlist/ATTR_CMN_NAME`名称见证，普通列举路径不改。每层仍核真实名称、父目录物理身份及当前强文件代次，单链接普通文件和目录可用；歧义多硬链接、无法取得见证或其它平台明确拒绝，不按词法大小写或inode猜同源。源文件读取权限独立保留，失败不缓存为成功；外部改写、链接换向、取消、完整输入/预览和输出所有权边界不变。平台编译成功不等于原生文件系统能力验收。

路径共享使用实际目录项拼写与文件对象身份，精确目录项优先；目录分页读取并检查取消，不把全局小写或大小写相似当来源证明。原始选择坐标保留到准备校验，派生坐标只用于去重。祖先目录可搜索但不可列举时，仅上述原生见证成立的路径可继续；其余无法确认的目录项身份明确拒绝，不修改权限、不声称原件格式损坏，也不回退弱别名。剩余权限边界及跨平台原生运行继续列入17.6矩阵；正常可列举只读目录仍可使用。

**准备的提交边界（HMC-17.4前置）**：`traceinput.Begin`持有尚未发布的完整材料及受管理目录权限，调用者必须Commit或Discard；公开`Prepare`复用Begin→Commit。提交再次验证全部源代次，失败/取消沿持有权限撤销，原件不在清理域；提交后Discard不得删除已发布输出，清理失败不能按路径重试夺回权限。交互调用方须串行化自己的操作取消/发布点，不能把这层事务当作REPL输入/确认策略。查询凭证仍不进入JSON，也不增加因果权限。

`attachment.TraceMaterial`是不序列化的进程内载体，绑定原件、完整查询文件、bundle成员及收据的文件代次，贯通CLI→Orchestrator→Agent/子agent→tool。查询前后验证；普通字符串替换/clear撤销旧载体；原件与派生产物只在当前有效载体下归为同一来源，独立文件不合并。提示明确预览行号不是物理证据坐标，优先`source=attached_trace`查询完整材料；纯采样材料不获得调度、唤醒或帧因果权限。CLI启动REPL时保留载体；持久化/导出不序列化查询权限，截断/派生/多成员材料用schema2重附加标记，旧版本也不能把预览当完整采集恢复；经准备器确认自包含的完整普通文本保留schema1恢复。取消保持typed cancellation而不是“文件不可用”，不新增LLM或活跃流超时。

**下游消费**：analyzer 同时读 LogTriage 和 PerfTrace —— `MergeEntities` 把 perf entities (trigger spans / stall symbols) union 进 AnalyzerHints.Entities；`analyzerRequiredFiles` 把 perf 的 ResolvedFiles 与 log 的 ResolvedFiles 取并集（cap 10）。

**支持来源**：HarmonyOS hdc shell hitrace、Android adb shell atrace、Android systrace（旧名）、perfetto 文本 dump。
**暂不支持**：C/C++ glibc 裸 backtrace（只有返回地址）、tail/stream/远端源（Loki / ES / CloudWatch）。

**原生时钟同步记录（HMC §280）**：完整顶层`trace_event_clock_sync`协议记录仍属于unknown事件，以稀疏parser sidecar接入既有事件语义字段、`event_search`、原生库存和成文展示。保原件物理header ns与参考十进制，不用浮点展示时刻反算；非法/超长载荷保事件但不授有效参考值。协议时钟/纪元解释和本原件生产者身份分开，实际参考钟身份、offset/drift/误差/有效区间仍未知。单点不是映射，不变更Trace时钟域、典型业务marker、因果投影或自动补齐，不按文件名推墙钟或窗外关键词救回。当前源换代使重放资格失效，新查询读新代；历史未加作用域的查询收据仍留审计，不宣称其重新验证了当前源。完整跨源校准和同窗日志联查仍未交付。

**无损采样树（HMC-09.4）**：`perf_sampling_tree`与旧`perf_stats/window_stats/trace_perf_bundle/perf_timeline`复用完整准入样本与原生树交接。物理来源代次、producer、event、unit和线程代次分别成cohort；完整分母包含缺栈样本，展开/折叠与展示预算只省略显示，不改变总体。symbol/DSO/IP及字面帧边界保留，不按分号拆合法符号、不删系统栈、不以占比乘窗口生成耗时。原始引用、缺失与省略量明确披露；显示父子只有采样路径含义，不生成直接调用或Trace根因证据。

HMC §297统一`perf_timeline`的分桶参数：正且有限的`bucket_ms`优先，否则兼容正`min_duration_ms`，再缺省1ms；后者在该视图不是样本时长过滤。`requested_bucket_ms`表示容量限制前解析出的宽度，`bucket_width_source`区别显式/遗留/缺省，`bucket_ms`为实际宽度；超过200桶时加宽并披露，不截掉尾样本。0秒起点使用已设置标志，分桶判定与发布区间共用重建格点，不以epsilon扩张样本准入。默认采集末点/直接构建观察末点若实际被纳入，末桶明确`end_inclusive`；显式半开窗仍排除右端，短尾不越窗。仅发布非空采样桶，空白不能解释为无CPU执行；桶宽也不是采样周期、事件权重或执行时长。原生载荷、工具摘要及观察说明复用上述字段，独立采样总体、cohort分母、查询身份、因果权限及其它视图分桶策略不变。

HMC §246在完整筛选后的累积阶段、Top-N及引用预览前，分别保存每个cohort和热点的`recorded_time`：已知/未知时刻记录数及可空first/last，真实零时刻有效，不跨来源/时钟合成包络。原生热点summary使用同一总体与热点包络，并从已记录sample_kind给出状态依据；unknown为未确立，on/off-CPU也只说明记录类型，不生成连续执行或阻塞区间。记录时刻包络不是采集覆盖或持续耗时，不能由间隙推断睡眠/无采样；event_search显示预览仍有自己的完整性/省略量，不能代替完整统计。沿既有summary/table/diagram选择器、来源签名和预算复用，无新增因果权限或原文门。

HMC §240把总体采样质量与热点属性分层：`perf_quality_scope`仅是display-only的原生cohort元数据，完整来源/代次/时间窗/事件/单位参与去重；系统附表和旧finalizer补充复用同一展示。总体分布及CPU/帧质量计数只列一次，热点只展示自身符号解析/样本/权重等字段；混合状态为mixed，不取首个值或按数量摊派。相同热点内状态混合也不依输入顺序。未知不是零，原采集告警先于通用解释；可见标签不打印长内部cohort/generation ID。

HMC §241贯通准备清单与物理采样成员：生产者仅凭原生查询持有的私有文件代次、V2 capture ID及成员bytes/SHA签发display-only来源桥，绑定当前query/payload和完整已发布树摘要。消费端仍先校验树的来源、窗口、目标、角色和所有cohort身份，不以相似路径或独立JSON创建准备权。流式树两次扫描与索引路径共用perf伴件准入；未知线程身份不作已知空样本，未ready成员和伴件中的调度行不能进入选中线程总体。聚合选择保留thread种类，不能因TID与进程号恰好相同跨种类匹配；原始观测和因果投影不变。

HMC §241的唤醒进程展示由同一纯格式化函数供工具摘要、成文上下文和图关系说明复用。每个端点只使用其已验证字段，未知TGID不借另一端或邻近记录补齐；row-local事件保原行发起端进程号，同一行同一正TID才可共用该端点身份。图节点仍按完整ThreadRef区分，已知/未知身份精度不强行合并。动态工具schema也由同一dispatch选择器供模型展示、参数归一化及执行端信封检查复用，patch报错位置与JSON教学只指向当前分支，不能重导向未发布的旧字段；当前关系凭据及写模式权限门不变。

该同源schema不依赖执行端偶然二次归一化。可选根因selector含歧义时，只在现有检查已证明唯一/等价的参数对象内分离、修复正文并按原始字节恢复selector；安全解包装本身记为repair，off/audit不改入参，冲突参数包装不选一份。正文是否可用与selector是否被拒绝仍独立，参数修复不增候选权限。patch严格解码出口通过精确登记的拒绝helper附当前schema教学，仍须先对raw selector完成解析，结构普查的自红/自绿边界保留。

有限目标事件的通用参与者展示复用私有名单：只有独立验证的同一`source/query/payload/scan/line/time`的row-local唤醒凭证能补充发射端之外的目标线程；目前覆盖`sched_wakeup`，不从raw或自由文字猜参与关系。正文库存、原生表/图selector和分组共用该名单，目标排除与窗口排除分别披露；查询总数、原始成员与旧owner判断保持不变。展示参与者不等于业务owner、进程、依赖链或根因资格。

HMC §270将明确的有限`direct_waker`事实显示与通用参与查询分开：完整已验证库存内的同一原生行，其parser-owned接收方TID/名称可以决定是否显示该唤醒记录；显式TID优先、进程目标不当线程目标，idle或未知发起方不抹掉已知接收记录。这里不铸造参与者或因果凭证，普通参与查询及因果请求仍沿旧路径。显式窗和唯一正线程TID可在既有系统补齐通道内追加缺少的`event_search`，每窗仍最多两视图，预算/取消/坏源/私有来源代次检查不变。只有同原件、同目标、同请求窗的当前实际原生库存能免重复查询；链边、census或历史JSON不能替代。查询总数、接收方/请求窗显示子集、40行预览及其省略分别披露，不用保留行数宣称完整接收方总体。摘要、表格、无边事实图与最终上下文复用同一显示选择；完整事件清单不扩大因果链。

旧`top_callchains`与树共享`frames_v1`验证：`callchain_identity.form=exact_frames`按完整Kind/Symbol/DSO/IP序列区分路径，原始行坐标不是路径身份；`opaque_flat_label`保原字符串及未知原因，不与已验证路径合并。`quality.frame_statuses`及`callchain_known/unknown_count`指已验证帧边界（不承诺完整unwind），`callchain_statuses`仍是生产者原始声明。平面`top_symbols/top_dso`仍统计全部记录的对应字段，不能当作前缀节点inclusive/self权重；缺栈记录不从分母或平面热点消失。工具完整/紧凑展示均保这个量尺区别，不靠模型正文关键词纠错。

采样选择在查询引擎与工具来源坐标中共享规范化，保留原始`ThreadInput`供诊断。已支持的数值、名称和带TID写法归一到同一PID/name；显式身份载体相互冲突时返回带来源的unavailable，不能复制结果目标来洗白查询。消费者只接受规范坐标及全部cohort的一致线程/来源代次，不把规范comm末尾数字再解释成第二TID，不让同名多线程借首条身份。严格decoder仍逐项校验来源、窗口、角色及目标；名称搜索、空窗、缺栈和未支持筛选不回退其它线程或全窗口。此规则只影响采样展示选择，不扩大调度、唤醒、因果投影或自动补齐权限。

直接`perf_sampling_tree`仅以时间窗及线程身份选择总体，展开/深度/条数只控制显示；实际携带不支持的内容/事件/行过滤且原生明确返回`requires_time_and_thread_selectors_only`时，流式与索引出口共用`trace_query_sampling_selector_unsupported`修复合同，工具失败但保原始unavailable载荷、原件和范围。修复字段来自同一typed选择器合同，不扫描问题或答案；不得静默删过滤、换窗或将不可用写成零样本。线程选择应显式改用pid/thread后同源同窗重试，用户确需内容过滤则保留兼容查询，不能用其过滤后行集冒充完整树分母。旧四view仍允许各自合法过滤，其伴生树不可用不使主统计失败；取消、预算、未知身份、缺帧及合法空结果保持既有语义。schema和共享提示复用唯一教学源，不新增JSON字段或全局完成门。

完整流式树在可用时复用旧索引查询的双选择器`ThreadSelection`回执，贯通原始JSON、摘要与既有身份冲突观察；编号仍优先且不自动更换，候选仅作查找线索。此流只保采样及采样线程生命周期元数据，不以缺少名称证明主体不存在于全采集；两侧均无观测名称或树不可用时不发布确定选择回执。增加诊断本身不改变采样总体、独立分母或旧view，不新增身份枚举或成功/失败硬门。

共享采样人口进一步区分真实空窗和身份不可判定：当前筛选内、可证明目标所属物理源中出现无法归属的样本时，树与旧统计/时序使用既有`typed_identity_unproven`边界，不把可归属子集称为完整分母；无目标身份来源且有匿名样本时也不能确认零。窗外及已证明独立来源的匿名样本不撤回健康目标cohort，后者显式披露仅已证明物理源范围；全来源原始样本仍可查询，header/name不补身份。普通查询选择与已有因果角色filter保持分离。有限目标写作保留经过原生decoder核验的同selector空值/不可用查询结果，原source/window/outcome仍可见；这不是已观测主体，不改原ledger的Subject或提升根因权限，工具无需因此强迫失败重试。

**共享调度事件端点展示（HMC-01.3/16.4）**：已解析的wakeup/waking/switch经同一事件语义注册表发布`wakee/prev/next`角色的名称、TID及独立TGID状态，工具摘要、原生正文/表/事实图选择器复用相同值。进程字段只可复用同条事件内精确同TID且已知的发射TGID，缺失不借邻居、名称或TID猜测；waking的目标标签不宣称唤醒已完成。Event尚未持久化载荷零TID的presence，零端点仍标不可判定，不编造idle身份。显示字段不授主体所有权/执行区间/配对/因果权限；有限目标事件清单的既有emitter准入未因此扩大，wakee有限主体展示接缝仍单独留账。

**系统事件可逆观察（HMC-05.1/17.7）**：所有SQL HiSys行统一使用版本化观察载体，保原SQL纳秒时间、nullable source TID、名称引用/解析状态、内容存储类（NULL/TEXT/BLOB/INTEGER/REAL），不补执行线程、进程TGID、CPU或因果边；特殊字符、换行及前后空白经有界编码往返。名称已解析且普通单行TEXT也不再造`tid=TGID/CPU0`的print头，字段是否可解析不改变来源角色。既有文本print解析兼容仍保留，不删除输入中已有的物理头。共享时间扫描、流式/索引查询与载体注册识别结构化格式；一源行仅一个语义观察，不额外输出一份print而双计。普通systrace viewer可能忽略这些注释记录，转换覆盖收据明确披露；未声称通用viewer全部兼容。原件只读、输入/输出事务与SQL全表保真不变（HMC §194）。

HiSys观察的可选`source_rowid`以精确signed-int64字符串保原物理行，语义投影为`source.table/source.row_id`；仅在同一源文件代次及表内定位，不替代声明id/seq，不授线程/执行/因果身份。SQL按ts与已证明的hidden rowid稳定展示，同刻同内容不合并；无可证rowid仍保观察并披露未知。共用hidden-rowid探测使用`table_xinfo`检查普通、generated及hidden声明列的全部遮蔽，不能凭样本恰好为INTEGER判身份。三别名全部遮蔽时既有全表保真拒绝门不降；WITHOUT ROWID不造扫描序号。ParserVersion v51淘汰旧索引，旧明确导出文本保兼容及身份未知；准备缓存只在当前Run复用，未引入跨代次或在线一致快照保证。

**启动名称来源（HMC-04.3/17.7）**：源表、源业务名、字典引用及resolved/unresolved/null/非法存储类状态保存在`MarkerNameOrigin`，展示标签与真实名称分开。合法0、已知空名和未知不能混同；名称状态不从兜底标签反推。两端都带同一源行名称信息，结束端窗口不依赖窗外起点重建名称；内存和SQLite暂存、索引和最终语义投影同路。旧`codrax_trace_mark_exact/v1/v2`及普通输入仍可读；新的AppStartup输出采用下述进程源区间载体，不再进入物理B/E栈。特殊分隔符经编码而非替换，普通ftrace查看器仍忽略typed注释，覆盖报告明确披露；完整启动实例/首帧/可交互及普通viewer兼容仍开放。

**事件业务语义交接（HMC-01.3/16.4）**：event_search生产者按固定字段描述符投影已解析的Plugin域/名/内容及marker/counter，连同单位、known/unavailable/invalid/omitted状态交给库存DTO、ledger和最终回答。数值用精确字符串，已知空值与未知、合法0与缺测分开；不从raw预览重建字段，不自动取得根因/调度/配对权限。兼容旧无semantics库存，Jank保原专臂。单值1024字节、32字段、整投影16KiB；超限不截断成另一个合法身份，而保长度/SHA及省略状态。最终仍32查询/32共享行/128KiB预算，优先保类型/单位/未知状态及精确数值，整投影实在放不下时明确披露省略并绑定原始JSON摘要；不改accepted ledger或查询计数/范围。IO/Binder及官方关系字段尚未接入此投影，不能据此宣称全事件语义已齐。

**资源身份原生解析（HMC-03.2）**：NativeHook瞬时标记的既有闭合元数据语法由parser一次解析，操作、资源结束时刻、数量、栈键、signed地址/64位hex位型、子类ID及名称共8个字段进入上述统一语义交接。大整数不经浮点，NULL、空串和未发布分列；两种地址表示矛盾时仅标记地址字段无效，不选择其中一个猜测。重复键/未知键/坏语法不生成伪解析结果，原事件与原文保留。单位未知不是“已证非字节”，地址负值不是“已证无效”，栈键不证明函数执行；不生成生命周期、泄漏或根因权限。稀疏侧表随事件缓存往返，初始ParserVersion=v48；当前v50同时保留下述进程源记录区间，普通调度事件的JSON与core尺寸不变。

**启动源记录区间（HMC-04.3/17.7，§192）**：`# codrax_process_interval/v1`承载源行rowid、原始owner ipid及其缺测状态、可选唯一process表映射的public PID、完整start/end纳秒；精确十进制字符串不经过浮点。所有SQL源行先普查，起止只接纳严格INTEGER且`0 <= start < end`，坏时间计数、不被WHERE静默过滤；无效/NULL/未解析owner不再丢弃合法区间。`source_begin/source_end`只表示进程所属源区间，不是物理线程B/E，不编造发射TID、CPU或生命周期，也不与真实调用栈相互抑制。统一事件语义把所属进程和未知执行主体分列，`trace_mark_actions`schema与引擎支持精确端点筛选；pid/thread仍只选择线程。结束端单窗仍携带完整原区间；两个端点不等于两次启动，源时长不等于窗口累计值，终点不证明显示/可交互。ParserVersion=v50清除旧缓存；旧载体保持可读，Event/EventView JSON全叶240项，普通调度core/JSON不变。名称4096字节及原信封6144 JSON字节准入不变，源记录固定元数据独立预留384编码字节（总8576），新增预算不能借给名称。普通viewer忽略注释，覆盖明确披露；viewer适配、进程代次/完整实例与真实显示终点仍开放。

**任务相关教学（HMC-01.3/16.4）**：Tier B增加`requires_trace_report`与`requires_trace_scheduler`，只投影既有结构化问题范围/事实族，不扫描问答原文、不筛选事实、不限制工具。根因排行教学复用现有`SuppressesRootCauseRankingPrompt`；有限清单中的通用时间/次数不触发调度教学，状态、等待、唤醒、IPC、IO时延、压力和频率维度仍保留；未知/legacy问题保留原教学。七条根因报告、十二条调度教学及动态五条调度说明按此投递，精确重试仍可恢复单条规则。数值归属、未知状态、链上/背景边界和自定义skill既有规则不删除，绘图schema及可选图教学不因本片缩减。

**查询执行范围与观察包络（HMC-01.3/16.4）**：event_search的可选coverage.scan_scope记录实际生效的含端点时间/行选择器、索引受限状态、观察数量及基数（索引为已解析事件，流式为物理时间行）。行窗优先，旧引擎未施加的零时间界限不伪称生效；nil保legacy未知。持久scope_time仍为兼容字段，成文副本改称observed_time；匹配包络独立，二者都不是完整请求窗、速率分母或录制覆盖。query是发布查询，可能含归一化/查找容差，已有producer_notes继续披露精确caller范围。查询数量、过滤、成员、完整度及合法扩窗追依赖不变，未新增完整caller-purpose模型。

**重叠库存展示共享（HMC-01.3/16.4）**：每份查询保留完整来源、条件、范围和coverage，`inventory.row_refs`按原查询成员顺序引用节内`display_rows`。只对未裁剪整行内容及来源/时钟信封计算内容键；移除的仅请求/结果定位信息，完整source仍在每个查询内。相同展示对象只占一次32对象预算，成员引用保留重复次数；轮询选择，不通过用户/模型关键词或评分硬门筛选。共享不是物理事件去重，不推断未提供的generation，不合并查询总数/总体、来源权限或因果资格。先保查询摘要，再有界投影共享内容，省略数按每查询实际可引用成员计算，原ledger不变。

HMC §251保留32查询/32对象/128KiB上限，回收公平行预算中的闲置字节给查询元数据，并提前计入完整成员引用/selector IDs的JSON开销；不截断来源值或删成员以凑预算。通用观察区仅在库存完整元数据实际已发布且完整SourceRef逐字段相同时共享短来源引用，冲突ID、不同来源/窗口或省略的元数据不能借引用。各行span/claim/role/policy/notes及因果权限仍独立，账本、成员计数和Trace投影不变。

**有限目标的事件清单（HMC §210）**：最终成文的 bounded fact 车道按事件实际 emitter 和用户半开窗口投递已解析字段，不依赖顶层空 Subject，也不把 query 的 pid/text 匹配当所有权。已知 TID、明确进程 TGID、精确观测名称分别处理；marker PID、payload ID、邻近线程和探索游标不借身份。逐事件窗口筛选保多窗及查找容差，不以整条扩展查询范围否决健康事件。原 Query/Coverage 不改，`prompt_scope_projection`分别披露 owner/window 排除、保留行和预算省略；零展示不是零总体。原 ledger/因果投影/root-causes、无命名与因果车道、32查询/32对象/128KiB预算不变。行的 CPU/emitter 可知性由 parser typed 来源单独提供；false 对应 -1，真实 CPU0/idle TID0仍已知，legacy nil 不晋升已知；不从 raw 文本补猜或借 CPU 运行、区间、配对与因果权限。

### 7.2.1 trace_query — 深度分层根因下钻引擎

**业务实例原子查询引用（HMC-02.4）**：成功的原生单物理同步B/E查询可发布本轮`business_span_ref`，显式选择后把原文件代次、scheduler TID和完整配对时间窗一起传给既有调度/IO/因果视图，避免分别抄写而错绑。推荐只传引用和view/options；重复的源/目标/时间/行/name仅作同一完整实例的精确断言，不额外过滤或覆盖。逐项相等才消去，来源与path分别核验，prepared路径只接受当前已验证材料；未知/过期/矛盾/不同物理文件一律拒绝，不能凭同字节或名称相似消歧。需要裁窗或依赖线程下钻时沿原显式参数调用，用户明确时间窗不被扩大。发现或查询引用本身仅是导航，不授已接受completion焦点、链上资格或根因选择；不自动挑最长/首个实例。私有收据不可JSON重放，读取前后校验原物理域/代次，异步/track/缺端点/复合坐标不授本片快捷引用；原事实查询不变。每结果最多16、本轮父/兄弟共享最多1024张，未列成员仍可显式查询，不声称完整业务清单。引用查询不复用较弱size/mtime纯工具memo，引擎索引缓存不变。

**已接受业务实例→自动补齐**：模型可在`emit_investigation_complete`顶层可选字段`business_span_ref`明确选择上述本轮原生引用；普通准入全部通过后，仅同锁记录与completion代次绑定的pending选择。只有探索worker成功返回有效output、无错误且未取消，独立dispatch hook才晋升为补齐焦点；工具成功但worker失败时保留既有partial closure/事实，不授新选择。新接受声明省略字段即清旧；系统强制收敛、JSON/TurnA/散文不能授焦点。reset/reopen撤销旧dispatch epoch，传统fork合并不复制权限。并行只允许正常winner/required分支授选择，成功兄弟的不同选择或明确清除形成冲突，失败兄弟不授予也不否决；同物理实例的不同token可等价。失效/冲突不回退任意探索窗。

实例导航从实际返回的`SpanWindows`或`WindowStats.TraceSpans`完整sync对象发现，不以视图名白名单授权：rank/bundle/recipe等真实载体复用同一资格函数，没有实际pair的视图不补造。多窗wrapper逐成功child过滤来源/取消/生命周期，再按完整物理实例tuple去重；父源收据仍须单物理同代次，不选首窗或合并窗。含导航候选的结果沿既有策略重新读取并签发新引用，不复用纯工具memo；无候选的因果结果保原缓存和字节复用，原生索引缓存不变。

焦点消费只发`{view,business_span_ref}`；实例原子范围用于目标、窗口及预算披露。用户明确单窗/多窗/全域或不同目标仍走原显式通道；仅同一明确线程TID可与实例引用兼容。既有家族是否已覆盖，要求原生私有来源代次、TID及完整窗口端点精确相同，邻窗或序列化重放不能抑制补齐。源级census库存独立编译，不冒充实例内因果证据；补齐前后检查选择仍有效。不增加因果意图、不改原视图/预算/链上选举；35ms请求、31ms阻塞等重叠口径仍分开。更广业务清单、异步/复合实例与live答案验收继续按任务账本记录，不能由此小片统一销账。

末尾成文事实卡以当前projection+node只读复用候选编译与`RootCauseValueDescription`同源数值口径，中英文共用相同组件校验；14/17ms睡眠等原状态占用另账保留，不暗示它折算为1ms。有效值的就绪全额/运行供给缺口仅来自该候选已校验的组成，不从同名/同rank的其它窗借值，也不从全局IO请求时长补配。旧中文selector/sidecar词面、候选标识、排名与JSON结构不变；描述只帮助模型理解，不代写最终诊断或增加硬拒绝。

**IO请求耗时分布（HMC-08.1首片）**：`window_stats.storage_latency_by_layer[].request_latency_distribution`从现有block/generic配对的成功闭合分支采样，统计该行来源、层级、设备、操作及既有身份组的完整合格总体，不使用Top8请求明细或均值反算。`sample_count`及`min_ms/mean_ms/max_ms/p50_ms/p90_ms/p95_ms/p99_ms`为毫秒，分位数固定按`p*(n-1)`线性插值；真实0值保留，零合格样本为nil。沿原“与查询域相交的完整请求”口径，含carry-in/out、显式零时间、行窗优先，不能把全请求时长当作裁窗等待。组明细仍Top8，`storage_latency_overflow_groups/storage_latency_overflow_paired_count`另行披露被省略的组/合格请求数；RQ/BIO/文件系统及物理来源分开，不平均各组P99生成全层P99。原配对完整性、线程代次及来源校验不变，新统计只作支持观察，不进入因果选举或可消除量计算。全层跨身份上卷与生产模型答案验收另列，不由组内通过代销。

**独立IO事件活动（HMC-08.2）**：`window_stats.io_activity`从完整wire准入的RQ/BIO/MMC/F2FS发起、完成端点独立统计，不依赖成功配对或Top-N明细。物理source/layer/family/phase/device/byte-caliber分别分组，组内保read/write/other；请求大小与实际完成字节不互补、不跨层相加，已知0/未知/非法/溢出分别披露。次数比例和已知字节比例各有分母；速率用完整查询墙钟，不能用请求耗时之和或非空桶平均。显式正长度窗为半开，默认capture末点单独以EndInclusive披露，不借半开用户窗权限；行优先和点查询保计数、不生造速率。bucket_ms默认100，正输入限1..60000ms，空桶和实际短尾保留；原window_sweep的50..500语义不变。完整统计后限16组/32桶，超预算只披露省略、不影响汇总；未观察到IO不等于全设备零IO。新结果仅作工作量背景，不改变配对、S/D等待、唤醒、优先级/算力候选或因果投影。可选受信summary/distribution/timeline仅引用当前原生供给，不要求模型重抄数值。

**卡顿打点数值查询（B1713及后续同源时钟修订）**：`print`/`tracing_mark_write` 等既有合法 B 标记信封中的 `jank_event_sync: start_ts=..., end_ts=..., jank_frames=..., appid=...` 保留原文，并挂接稀疏 `JankEventFields`（不增加事件类型、不替换 B/E span 时长）。四字段顺序/键值空白可变，额外字段只保留原文；缺项、重复核心键、非整数、越界或反向时间保留原文并披露，不补零。`event_search.event_field_filters` 是至多16项的 AND 列表：`field=start_ts|end_ts|jank_frames|appid`，`op=eq|ne|gt|gte|lt|lte`，`value` 为精确十进制 int64 字符串或 JSON 整数（建议纳秒用字符串，不经 float64）；其它视图拒绝。流式/索引/计数同一谓词，原有 `pattern/patterns` OR 集与数值条件 AND，续查保条件；完整匹配数与展示上限分别披露。parser识别的原生start/end默认属于同一来源Trace时间轴，source_trace_clock仅需ns→秒换算，无需时区/UTC/domain转换；外层时刻是上报时刻，不必等于载荷端点，也不用于反推偏移。复合canonical查询只沿既有显式映射，旧unverified收据不自动升级。`appid`不铸scheduler TID；字段查询跳过隐式目标线程继承，显式pid过滤emitter TID，thread仍是名称/文本筛选，不作为身份凭证。打点只有症状清单权限，因果下钻仍须独立建立目标线程和链上关系，不改显式窗/自动补齐；同源时钟合同不对齐任意外部时间或不同采集。tool schema与explore/finalizer共享TraceJankClockContract，当前解析缓存版本见本节资源身份说明。RMQ4/structured/SQL既有转换路径保留四字段，不臆造额外转换修复。

**事件清单成文交接（B1714及后续共享展示）**：所有`event_search`查询通过producer-owned `ObservationRecord.EventSearchInventory`保留独立查询条件、来源与QueryScopeID、引擎scope/enumeration/count、精确行字段和原样caveat。它不是模型聚合，也没有因果权限；原生纳秒以JSON字符串传递。生产交接最多40行、原文4096字节；当前成文预算为32查询/32共享对象/128KiB，原文预览512字节，采用上文“重叠库存展示共享”而非历史4查询×8行。各层省略数明确，与完整匹配总数分离，零匹配不消失；不依赖general top5，不按新旧查询拼总数，展示顺序不决定作用域。未展示全清单时如实说明，不暗示finalizer可新增查询。Jank原生时间按上文同源时钟合同，复合轴只消费独立已声明映射；不扫描用户/答案关键词，不改显式窗、链上根因或补齐。

**有界数值取数的出处与执行（HMC §234）**：仅当接受合同为bounded fact且要求全部/计数时，`event_field_filters[].source_quote`须逐字来自本次请求；预览appid/条数及待输出列不产生选择条件。quote只证明出处，不证明字段/比较/数值语义，中文数字及合法身份解析不因此被禁。真实source-required拒收后，当前调查私有取数票据统一阻止充分性提示、HasEnoughFacts及resolved/absence完成；同物理来源代次、相同归一化时间/行范围的后续原生完整event census才解除执行修复。轻量有序票据保在现有来源epoch中，explorer fork共用、同请求自动续查不丢失，新调查换epoch不继承；重复交接不构成新调用，成功来源在消费时仍须有效。零匹配可以有效，分页count完整不代表成员全已展示；所有过滤条件仍可修，解除不认证模型aggregate真值。准备成功、预览、旧成功、JSON/memo或换源缩窗不能替代真实重试，已有部分事实继续传递。该票据不是全局统计强制路由或可从磁盘恢复的授权，不授因果、读取及恢复权限；无结构化枚举合同的直接工具调用、非枚举及系统Trace补齐保持原路径。

**源码名称诊断的来源边界（EVAL-B36-SYSAUTH1）**：枚举名称接地、提炼清单对照、名称存在性、图端点名称及行内标识符这五类源码诊断共用块级适用域：有效的 `CurrentSourceLaneExcluded`，或该块仅声明外部观测时，不借当前仓库的符号表质疑运行时指标。没有有效排除凭证、普通源码及混合来源块仍保留原检查。历史 advisory 的补充显示也使用同一边界，记录本身不删除。此规则只控制源码名称诊断，不跳过 Trace 关系凭证、源码调用边、引用、参与者或根因资格检查，不改模型正文和图。

**原始证据有界回读（B1697）**：native查询实际发布单物理capture的硬观测后，本轮explorer可用显式有限页`read_file`核对该原文件；不授予grep、其它文件、bundle虚拟行或派生结果以相同权限。单物理资格与读取凭据仅存于不序列化的ToolResult私有票据，不改变观测/频率事实JSON。票据绑定查询前后的强文件身份和本轮代次，穿过工具门直到持有文件句柄的读取完成；替换、链接改指、跨轮、终止状态及历史JSON/memo均不能重授或降为普通源码读取。dispatch/fork仅在同代次继承，Q5-A已发布结果别名优先保持。新escape要求显式页上限，原生直接ReadFile保原分页/展开策略；二者均保整文件字节上限，原文件回读仍是运行时资料，不生成源码覆盖/机制证明。此能力不更改PID/时间窗继承、不补因果结论；超大capture仍使用同文件有界trace_query，无额外整文件哈希，也不是密码学内容快照。

> perf_triage 是**前置轻量分诊**（§7.2）；`trace_query`（`internal/tracequery/` ~12万行 + `internal/tool/trace_query.go` 工具外壳）是 explore 阶段 explorer agent 在**调查期**用的确定性查询引擎，承载大体量 ftrace/systrace/hitrace 的分层丢帧根因分析。完整方法论、逐条满足度和历次修复见 `docs/design/trace_layered_root_cause_methodology_audit_20260701.md`；此处只给纲要，避免新人重复发明或无意破坏。

**设计定位**：trace_query 不是"返回原始数据、全靠 LLM 分层推理"的工具——"哪个状态优先看 / 要不要递归 / 用哪个 view"这些决策以确定性 Go 代码算好，通过 typed 结构（`StateDrilldownStep` / `RootCauseRankItem.Tier` / `TraceCausalProjection`）+ 可被 `observation_ledger.go` 回解析的文本行喂给 LLM 和下游 finalizer。这与 §1 "精确信号做硬门、噪声信号做软引导"红线一致：状态排序/tier 是精确计算，推荐 view / significant 标记是软引导。

**排序与根因显示资格分离（HMC §228）**：`RootCauseRankDisplayChannel`为证据摘要、完整工具文字和compact预览提供同一显示分级，须本board目标已解析为PID且行具现有typed链资格才称cause；无目标/未解析名称/链外行保原排序与量测但仅作背景，相邻行仅作支撑。旧ordinal分配、JSON rank及投影不重写；本board目标/窗也不证明它等于用户业务完整范围。IO文字复用现有`IOValueCaliber`，请求驻留和完成闭合的线程等待不因completion标记混成同一数值。

**背景排序与状态测量分离（B1717）**：引擎对链外背景项使用的窗口比例封顶只用于排序，不能称为实测等待。对显式 `background` 且具有正值、有限原生状态账本的纯状态行，工具在公开副本统一以对应 Running/Runnable/Sleep/D/IO 分量发布 `ImpactMs/ProjectedImpactMs`，使 JSON、观测值、notes 与投影同源；组合 D/IO 只合并该生产者已分割的互斥分量。原引擎对象、Score、排名及链上量不改，该公开副本有效归因仍为零，不因此获得根因资格。不从累计量、时间包络、dominant state 或文字猜测状态测量；缺测、未知/复合/语义/设备类及旧未归因行保留原发布行为，未宣称这些旧车道的口径问题全部解决。

**累计状态的端点口径（HMC-01.3/16.4）**：旧Running/Runnable/Sleep/D/IO累计值继续保留窗口内合法贡献；新增共享`TraceSchedulerStateAccounting`分别携已观测分段终点、开放尾、闭合未知的数量/计入毫秒，以及起末裁剪和迁核续接数量。来源是原生片段和真实端点索引，不从回填后的公开`LineEnd`、时间包络或摘要推断；真实闭合在窗外只补元数据，不扩大查询范围。ThreadDuration、逐态churn、drilldown、typed观察、检查点及最终展示共用这一口径；多段包络不变成连续区间，迁核分段终点不等于状态终止，旧缺字段记录保持未知。跨查询shard摘要不重新拼出物理闭合总体；并发统计仍只计已确认闭合区间，不把开放尾贡献补进其中。工具摘要以一次解释加逐态短账保开放/未知数量及其计入ms，完整端点时长、裁剪/续接仍在JSON及typed观察，不逐行重复长教学挤掉后续统计；通用120/160字符备注另用累计口径短卡。原容量、测量指纹、累计算术、因果权限和根因选择不变。

**背景原生资源计时发布（HMC-16.5）**：在上述纯状态之外，仅对精确生产者匹配的 IO 请求、IRQ/IPI 配对活动、workqueue 执行及 DMA fence 等待五族，读取其封顶前的原生计时账。单成员不得携带矛盾的折叠口径，多成员只接既有互斥求和、区间并集或最大记录回退；后者保持重叠未消解的下界，不改成包络或成员原始和。工具公开副本恢复计时，原生排序、Score、链上选举及背景有效归因零保持。只读的 `rank_value_caliber=native_duration` 标记随观测→投影→成文上下文/折叠说明传递，解决同值异尺误标，不进入硬门。成文上下文保留原家族记录数、最大值及折叠口径，不把记录数称物理次数；未标定的旧毫秒量只称已发布值，不能仅凭单位说成实测。未知生产者、组合指数、计数、算力供给权重、文件 IO 建议、blocking 包络等不走此恢复车道，原问题留账，不以这一闭集证明所有背景指标都是实测。

**per-view 截断阈值单源**：`internal/tracequery/view_capacity.go` 是全部 20 个 view 的容量表（DefaultLimit/MaxLimit/heavy/relation-scoped/FallbackView；数值由 TestViewCapacityTablePinsCurrentBehavior 字节 pin），engine 截断点同时发布 typed `Result.Compactions` 记录；tool 侧 refinement 据此给出具体收窄建议（limit=min(Total,MaxLimit) 或按 LastEmittedTs 的首段拆窗+next_segment），composite bundle 的 widen-vs-split 判定读截断子 view 行。index 预算（250K/512MiB 阶梯）不入该表，归 C3/Gap3 阶梯所有。改任何 view 阈值先读该文件,不要再挖 query.go。

**四个核心机制**：

- **状态优先 Top-N（`buildStateDrilldownPlan`）**：窗口内各状态（sleep / runnable / running / D-state·IO-wait）按时长排 Top-N，每步带 `WindowProportion`（占窗口比例）+ `Significant`（top 状态恒真；低 rank 需过 5% floor 或 25% top-ratio）软引导 LLM 优先下钻哪些状态。碎片化状态聚类（`state_churn`）是独立第二维度，"单次最长"与"频繁切换聚类累计后最长"都不丢失。
- **on-chain 递归（`expandChain`，MaxDepth=10 + 环检测）**：只对 Sleep→Wakeup 边做多跳图遍历递归；Runnable/Running/D-state/IO 是终止节点，它们的"下一跳"根因（优先级反转 `applyRunnableTopPriorityInversion`、算力供给 `computeSupplyVerdict`、聚类 inode `file_io_hot_inode`）由 `buildRootCauseRankFrom` 的**并行独立候选流 + on-chain 线程集合过滤**承接，不走图遍历。鸿蒙/东湖 vs Android 优先级语义由 `dependencyPriorityRelation` 分流。凭对分析线程的直接唤醒凭证上链的非目标线程，其链上计价以它自己的唤醒所结束的目标等待为上界，不论该等待是否被递归走过；只经链跳上链的线程（唤醒的是另一链上线程）不开依赖窗，其链节点窗仍由重叠/RSPA车道计价（见下「依赖计价上界」）。
- **语义 span 独立通道（`traceSpanSemanticWorkClass` → `traceQueryTypedSemanticTraceSpanObservations`）**：JIT/VerifyClass/shader/runtime 编译 span 走一条独立于 root_cause 排名的 typed observation 通道，`computeTraceMarks` 用 `boundTraceMarkSpans` 给语义 span 单独留名额（不与普通 span 抢时长排名）；名额只决定列出哪些 span：语义族的合计、成员数、份额、排序与运行中确定性工作都由 `SemanticSpanFamiliesForStats` 从窗内完整分类库存折叠（HMC377），行上以类型化的未列出成员数（`member_not_listed`）说明名册截断，不再把列出的样本当总量；发布哪些族另由两条类型化规则决定：分析线程依赖链上的族恒发布（链上原因不因展示上限丢失），链外族至少有一名成员被列出才发布。目标线程自己执行的确定性工作按窗内成员并集计价并附在 CPU 上的部分（`own_work_on_cpu_ms`）；线程自身的运行段从不作为“重叠窗”去压低自身工作的价值，落在其链上等待窗内的时刻由同一 span 的等待行计价，二者按时间切分、合计等于并集。这两部分是同一自身工作账目的两部分（R-377-11 ③）：引擎给自身工作族、同批 span 的等待族及其各自的语义记录打同一类型化账目身份（线程、语义类与子类、账目窗内时刻摘要、部分名；仅随进程内观测传递，不是模型可见的词），观测账本、投影去重与同事实合并按身份把每一部分的排名席和它自己的记录合为一账，账目行不进入 ×N 同类求和；树与 ◎ 上每一部分各占一行、按该部分自己的时刻计值，记录墙钟在行旁以「窗口投影合计」披露，自身部分的口径词为「链上等待以外」，等待部分为「链上计入」（总体、口径与留存见下「自身工作的总体、口径与留存」）。平台原生标记（ArkTS 回收阶段、ART 等待回收完成、管线/着色器编译）由同一分类器的类型化词表 `semantic_platform_vocabulary.go` 补充：内建规则全部落空后才查词表，剥一层 `H:` 与一层链前缀后只在操作首部按边界字节匹配；只有“操作”行铸造既有六类之一，回收周期、嵌套步骤和相关标记只识别不铸造；词表铸造的 span 走独立 8 席（按解析后的查询目标及其类型化链窗内的链成员优先），不占内建 16 席；在排名板、因果投影和有界语义清单上，链外词表行排在所有其他行之后，链上词表行不占用原有席位；席位全失的链上族照常按完整库存入榜并仍进入业务区间提及面；非目标线程上的“等待”类 span 不走宿主唤醒边通道。只识别不铸造的名字仍可由运维配置的模式归类。完整报告的 decision handoff 保留这些线索；有界事实查询另见下述 B1706，不把排名无语义根因误解为窗口没有语义工作。私有 ROM/应用 trace_mark 命名漂移可通过 `codrax.yaml :: trace_semantic_span_patterns` 追加到同一分类器；配置只消费管理员结构化 YAML + typed span 名，不读取用户/模型散文，也不作为 hard gate。
- **投影汇总（`TraceCausalProjection` + `materializeRuntimeTraceCausalProjectionBlock`）**：Turn A 的 trace_query 观测按 chain_relevance 聚合成 primary/on_chain/adjacent/background/semantic 桶；在 typed 请求/证据允许完整报告时，`emit_answer_document(_patch)` 持久化自动附加 `runtime_trace_causal_projection`（不依赖 LLM 主动引用）。有界事实/状态查询不因此自动取得完整因果报告权限。当存在 `frame_target_resolution`（`window_source=query_window`）精确 anchor 时，节点按是否落在用户请求窗口内标注 `WithinRequestedWindow`。上下文桶封顶时，阶段包含（同线程较长行内记录的trace-span行在该行旁展示、不占席）与嵌套同读查询窗谓词`traceCausalProjectionSpanRowsShareQueryWindow`：两行各带查询窗且端点差超出同窗容差才是两次独立读数，无查询窗的行视为可能读自另一行的窗；展示集合从最长行向下决定，已展示阶段的阶段同样展示；包含它的采集在上限处被截时，被包含行仍随其折叠，并在折叠行上以证据id与线程计数（HMC §378 REG-3）。

**有界语义事实交接（B1706）**：完整因果报告权限关闭，不等于模型不需要已测得的窗口成员事实。对请求计数/时长或发生时间、具有明确窗口与用户目标的查询，agent 从未裁剪 ledger 选择当前唯一 Trace 附件、同窗/同查询目标的原生 hard semantic span，仅以 prompt 提供原业务名、宿主线程、耗时及物理成员行范围。物理来源须有当次成功单文件查询的私有票据；bundle 虚拟坐标与历史无票据记录不进入新增车道，原完整报告不受影响。数量/字节有界并披露省略，标签作为不可信数据转义，不声称全窗 complete。另一线程的语义工作只能按已有链凭证说明参与关系，缺证保持背景/关系未知；目标线程本身有工作也不直接证明阻塞因果，时长不等于可消除量。此车道不生成系统答案表、排名、修向或根因选择，不改变 JSON/schema、侧车状态、报告权限或原始回读权限。

**依赖计价上界（HMC377 E2，用户2026-11-18裁定“同意继续”）**：分析线程以外的线程凭对分析线程的类型化唤醒凭证上链时，只就它自己的就绪、D/IO段与确定性语义工作落在“它自己记录的唤醒所结束的那段目标等待”内的部分计价；等待开始前、两次等待之间和唤醒之后的库存是邻近支撑，唤醒时目标并不在等待则不结束任何等待、不计价。此读法取代R3-IMPL（§29.97）、ONCHAIN-3c（§29.139）、§40.28 ①与§40.30残差车道的“[窗口起点, 最晚边]”读法。唯一载体由`attachTargetWaitDependencyWindows`（`target_wait_dependency.go`，与`attachWakeupEdgeCensus`同处、在全部展开pass之后）建立：对目标在链窗内的每个S/D/IO区间，以链自己的唯一边判定`findWakeupForWithSelection`选出结束它的唤醒行，得到按唤醒线程索引的闭合窗[等待起点(裁到链窗), 唤醒]（`ChainResult.directDependencyWindows`）；pid 0行与自唤醒不成窗，自带正TID的每核idle辅助线程有窗但无可计库存，链跳边不开窗（其链节点窗由重叠/RSPA车道计价）。无索引、目标未解析、链窗退化、目标时间线完整性失败或无按PID的唤醒库存时载体缺失，宿主车道不计价，不回退旧读法。`splitFoldIntervalsByDependencyWindows`按真实段（已校验的段库存或span成员，从不用起止包络）把库存精确切成窗内份（⛓链上席）与窗外份（◇邻近余量席），结构不变量三条：宿主边席的每个计价段都在该线程结束的目标等待内；每段等待只有一个结束唤醒且等待两两不交，全部宿主计价之和不超过目标的S+D+IO时间；窗内＋窗外＝库存。宿主状态席（`rank_state_edge_anchor.go`）、宿主语义span（`hostSemanticSpanDependencySplit`）与业务线索面共读此载体。链成员在链展开未走过、但由自己的唤醒结束的目标等待内的时间同样计价：`rank_chain_anchor_unwalked_wait.go`在任何车道运行前把每个(线程, 状态族)的census库存一次划分为walked（链窗内）、unwalked（自身结束的等待内、链窗外）与outside，并对每个census组账核证（不符即失败关闭）；`rspaPlanUnwalkedOwners`为未走份定唯一所有者（有链车道席持walked份时为本线程的未走等待席，无链车道席时由case B裁剪窗口席一体承担，未走任何等待时为残差车道席，或无），各车道只读这一裁定再扣份，build pass的决定类型化随rank结果进入enrich pass；三分量`ChainAnchoredMs/ChainAnchorUnwalkedMs/ChainAnchorOutsideMs`随记录下传，各面不做显示算术。引擎等待从句计该线程唤醒结束的全部等待，时间戳是结束“持有本账一部分的最晚等待”的唤醒；根因报告证据句（`tracefinding/root_cause_report.go`）为「凭证=唤醒锚定：该线程于 T s 以直接唤醒结束了目标线程的等待，只计入落在该等待之内的时间」（计价行的凭证来源按构造均为direct）；读者面宿主余量的同源二分句写「目标此时并未在等待本线程,无链上凭证」，余量在树身份行与◎◇行都不带修复方向。规则句唯一来源`skill.TraceWakeupDependencyCreditTeaching`，工具closed-matrix描述、trace skill与答案边界注记逐字引用；`causal_token_registry.go`语义族注释同步，此后任何basis→零或改变该窗口都是本节车道变更，须引用用户裁定编号。分析线程恒在自身链上（R8，§29.93）：链中只有目标时，scheduler富化的回退成员集无条件含类型化目标身份后再判定是否存在因果链。嵌套未走跳（目标等A、A再等B）不在此规则内，仍不计价。只经链跳上链的成员不开依赖窗，此上界不约束其按链窗计的份。真实评测B的上下文中，清单S6-E2判为不通过的两处链上计价都在从未直接唤醒目标的线程上：一个只经另一线程链跳的唤醒者以链上`priority_inversion_candidate`计价（同一上下文的事实卡又把它列为背景），另一个链上线程按就绪加运行供给折算计价、计价窗止于主等待结束之后（RE-B4，未修，§378按E2范围复核）。

**一线程一对象（R-377-4、R-377-13 ①、R-377-14 ①②）**：同一物理线程在同一段时刻上只发布为一个对象。引擎侧，链上线程的`priority_inversion_runnable_wait`窗口行（全就绪账＋在全账上量得的同核低优先级运行重叠，不可分）不再作为“无链上凭证”的邻近候选与同一时间并列：RSPA反转臂与runnable_wait臂同形，依赖窗内的就绪时间归链上席（case A：该pid唯一的链车道runnable席；case B：裁到锚定份的普通就绪席，`rspaShowClippedReadyAccount`把窗内真实段记为其量测状态库存，价位、排名与`StateAccountKey`不变），窗外是普通◇余量，反转行保留全部数值、经两处证明点铸造的配对键挂到B4吸收载体作无损明细（`reconcileInversionAccountsRepresentedOnChain`：同一数字TID、池中恰一个代表行，值不参与判定）；非链成员宿主的不可分反转行部分落在其唤醒结束的等待内时同理，窗内份（真实就绪段之和）是它自己的链上调度延迟席。窗外◇余量因此仍是同一线程的另一个对象：真实评测A中64176落在依赖窗外的0.500 ms余量另作◇邻近对象发布（对模型称有效归因，读者面印「—」），与merge16受保护的显式窗投影同形；按评分表“一线程一对象”还是按受保护面处理待批主裁定（RE-A2 (a)，未修）。同一线程有多个链上runnable席时由余量孪生承担其余、整账反转行作孪生明细，孪生沿用被替换行的降级◇侧车道（`rspaRemainderKeepsDemotedLane`），不重分榜容量。读者词唯一来源`TraceRunnableInversionAccountWord`：「优先级反转候选·runnable(含同核低优先级运行重叠)」，handoff `值=`行把全账写作runnable、重叠在旁；被吸收行（`root_cause_absorbed`）称合并明细并丢弃其吸收前的车道注记；反转分量子行（`runtimeTraceProjInversionComponents`）的「原始」是该行实测的就绪账、「计入」是计价份，running分量原始不可得时取已证明更低优先级份减计入的runnable份；实测多于计入时口径按行的类型化种类写明其余不计入的原因（`priority_inversion_runnable_wait`：「…其余X未证明同核有更低优先级线程在运行,不计入」；`priority_inversion_candidate`：「…其余X未证明优先级更低,不计入」），从不称“没有更低优先级线程运行”；合并或折叠的显示节点无单行口径，只写计入形。线程创建后未证明为反转的就绪时间目前不由任何席计价，归属待计价裁定。树侧按物理线程与状态族判定：链跳行与展示其量测账的榜席（席的`MeasuredStateFactKey`等于跳行的生产者状态账哈希；哈希已含pid，不再拼显示名）由`runtimeTraceProjFoldRankLaneTwins`在旧同跨度连接之后的类型化连接画成一行；宿主跳行保留树位与账目，席以空槽填充带入排名身份（序号、徽标、[E#]、置信度、修复方向）、账目披露（`types.TraceCausalProjectionAdoptAccountDisclosure`，与R1吸收同一块）、族键、链累计（R1同事实MAX）、原因token、进程归属与`TraceRankSubjects`，主根因位置按席自身计算，◎口径词按席自身窗口投影；表格窗口投影格、图例句与◎“·构成”标记经`runtimeTraceProjRowPublishedSeat`读同一已发布席。trunk头留给trunk构建，已有席的宿主不折；一账两个跳行或两个席、另一查询窗的席都使该连接失败开放。必须同画的两把尺（如case B裁剪census席按census尺计调度供给、其跳行按链尺计反转候选）只在恰好两条已绘树行展示同一量测账（`types.TraceMeasuredStateFactSame`）且所绘状态相交（`runtimeTraceProjMirrorCountedStates`：带门控分解的榜席按其分量的状态，其余按自身状态）时互挂「同段镜像·与[E#]同一物理时间,不可相加」；状态不相交（睡眠或D跳行旁的runnable+running席）是不同时刻，不挂标签、按可加；折叠行内的成员不算一条线；嵌套「└─构成─」子行是父行自身的状态构成（层级: 构成），不是第二条可加行。多次发生反转账的发生段行，其发生组身份（`MeasuredOccurrenceGroup`）恰是同板一个已绘同线程计数席的量测账时，挂「归因已计入[E#](聚合席),本行为构成段,不另计」。语义边锚的◇余量克隆以自身余量发布`ImpactMs`，其树上◇半席按类型化span身份（主体、语义类、精确行）并入该span自己的记录行，不移值；R3跨界形的⛓记录保留其可加◇余量。D状态census席与其跳行之间尚无类型化账目关系（同账/部分/裁剪），这类同线程两行仍各自绘出、不带非可加披露。

**自身工作的总体、口径与留存（HMC377 E1/E6）**：上文语义通道的族量一律从完整分类库存折叠。类校验字面量按词边界匹配（`traceSpanContainsWordBoundedLiteral`），ART打开编译代码时的类加载器上下文校验`VerifyClassLoaderContextMatch`不计为类校验；该边界与平台词表的首部规则刻意分立（前者在名中任意位置按标识符匹配，后者只在名首且把数字视作戳）。`target_window_state_account.go`的运行中确定性工作同样读完整分类库存，并用折叠自身的姿态谓词`semanticSpanRecordsWait`，两车道对工作/等待的判定一致；全部时刻都是链上等待的自身span只发布等待族，分割自身工作族的等待族以成员∩链上等待作支撑库存，按(线程, 方向)守恒审计不重复计费。读者与交接面：四态行「共N类,最大类墙钟」按族身份计类（同一自身工作账的两部分算一类）并读记录墙钟（`runtimeTraceProjSemanticRecordWallMS`）；运行分解给每个数标明其量（运行∩span对最大类墙钟），类墙钟高于运行合计时不读作其一部分；名册截断的族在handoff仍交出最大成员与时长并以类型化`members_omitted`披露；列表上限说明句只把仍由列出span聚合的`trace_mark_category`称为下界；◎语义census恰计板上未显示的语义行（读板自己的准入体）。账目身份（`ObservationRecord.TraceOwnWorkAccount`）与`TraceRankSubjects`、`TracePriorityOverlap`一样随代内原生事实留存线（`nativeFactWireValue`/`retainedNativeFact.result`）传递，留存副本与实时副本作同一判定；只以文本进入账本的rank结果按审计上下文重解析，投影拒绝把它画成行。链成员的链上语义席与同线程链上就绪席仍可能为同一就绪时刻计价（链成员自身工作的时间切分未建）。

**分类标记的立场（HMC §378，R-378-3 ①）**：分类后的标记对记录它的线程只说两件事之一：线程在执行该工作，或停着等另一线程上的工作结束。立场只有一个判定点`traceSpanSemanticStance`（`semantic_platform_vocabulary.go`），它读分类器自身的判定，类的每种拥有者一个闭合类型化来源：词表操作行带立场；内建回收臂的九个复合名成一张表、立场写在名旁（“wait for GC to complete”等待，“suspend all for GC”“collect garbage”执行），该臂读表得类、判定读表得立场；其余内建名取同类且名首与之匹配的词表操作行的立场（他类行不说明该名），使一个标记族不因首部之后的词而有两种立场；运维模式不陈述立场，即执行。`semanticSpanRecordsWait`读此判定，宿主边门槛又读它，故族键、自身工作门槛、确定性运行车道、自身工作CPU上份、席位档与两条宿主边车道同答；同被运维模式归类的词表等待名保留立场（仍按模式移入内建席池）。读者不再按名二次查词表：引擎在`init`把该谓词注册给投影包（`types.RegisterTraceSemanticSpanRecordsWait`；与席位谓词同理，答案是记录span名的纯函数，不上线），`types.TraceCausalProjectionNodeRecordsWait`是每条读者车道的唯一问法（占用表中语义行的分组、运行分解计入的确定性工作类、下述读者词格与旁路证据句）。合并行从不按它继承的span名判定：×N同类合并键把同线程同类的已记录等待与已执行工作分开（与引擎族折叠一致）；每次合并按全体成员决定合并行的立场并写入投影字段`MergedRecordsWait`（`json:"-"`，仅进程内，投影由记录重编译、从不从JSON恢复；在投影字段合同中登记为显示字段），全部成员都记录等待才是等待行；跨线程折叠不带span名，只读该字段；折入行的标记不带时间，行保留原立场。消费者集合由`TestHMC378RowStanceConsumersPinned`列举，导出的词表描述只剩普查一个消费者。模型面同读此判定（L3）：调查面一句`skill.TraceRecordedWaitTeaching`由trace_query根因矩阵描述与`view`参数、trace skill语义span项与探索器工作关系说明各引一次（读span名的软引导；trace_query行与候选卡不带立场值），描述中“每个语义行”义务排除已记录的等待；finalizer交接把一次选出的语义库存按行立场分为`deterministic_semantic_spans`与`recorded_semantic_waits`两车道，同一行文法、只印展开形、各只在有行时写出，无行离开请求、无行双列；有界语义事实中已记录等待行带`span_stance=recorded_wait`，目标自身的取宿主范围`target_thread_recorded_wait`；读者机制范围按行定。读者词格同读此判定（L11，U-378-1 ①）：记录等待的行在树的层/动作/形态/类别芯片（等待行去「候选」，名次与因果位置承载候选身份）、明细因果位置（「已记录的等待(链上参与根因排序)」/「已记录的等待(非根因)」）、证据索引位置词与概览普查行上称「已记录的等待」/“recorded wait”，短语每种语言一处拼写、英文各形由它导出；分类标记的两张同构表由一个构建器生成，执行的标记在「确定性优化点」下、记录的等待在「已记录的等待」下，各有引言与首列表头、保留系统ID、封顶跳过披露与余量槽位，值列与每个值不变（`runtimeTraceCriticalFollowupHeadroom`为每张有行的表各留一槽，混合窗在64块上限附近显式窗投影簇少一槽）；受保护面外五格（提及义务词及注、自身凭证「目标自身·…」、概览限定「确定性优化·候选」、对比视图的已记录等待列、降级交付页脚）同读该判定，唯一剩余的优化词格（优先级词）经测试证明不到达读者。旁路文件交集凭证句与机制句中记录等待的席同用「已记录的等待」（R-378-5 §B），立场来自事实快照的进程内字段`RecordsWait`（`json:"-"`，只在由行构建事实的一处由同一判定设置），类型化类别、值、合同哈希、候选id与事实线上形不变。被运维模式归类而移入内建16席池的词表名（L4）：该池先为每个(线程,类)族保一名代表，选席读`semanticSeatRetentionKey`——词表拥有该名且运维模式给出不同类时取模式的类与子类，否则取已发布族，故模式分成两族的两个等待不因词表先于模式而在池中并为一族；普查、省略族披露与每个已发布类仍读已发布族。

**让席披露行（HMC §378 R1，U-378-1）**：只由平台词表分类的链外工作行在上限处让出看板席位（`rootCauseItemYieldsBoardSeat`，规则不变）后仍留在看板：以rank 0、任何通道无序号、不占候选席发布在有界边车道（`rootCauseRankYieldedSideCap`＝8；超出者计入排名压缩caveat既有的未进入看板计数`rootCauseRankCapDeathValueClause`，读者面「未入榜」行不变），站在全部候选与其他边车道行之后，并经唯一记录序`tracequery.RootCauseRankRecordOrder`（类型化记录、文本摘要、有界证据事实与受限就绪判定同读）占本查询最后的记录位置；候选总数计入披露行（总数即看板行数），build上限处让出的行在同板enrichment上限仍是披露行，既有行、序号、记录位置与证据事实不动。引擎标记（未导出字段`yieldedSeatDisclosure`）在唯一的排名记录生产者处铸成类型化note `rank_seat_yielded=true`，只经`types.TraceObservationRankSeatYielded`读；因账本中后续查询的记录排在披露之后，凡排序或遍历整个账本的有界消费者都把披露放在最后：观测补充块不列它们，`PrioritizeObservationRecords`先按无披露时的选择取记录、披露只填余下槽位，覆盖顶视图与各维样例把它们排在其他记录之后，结果的有界线程身份列表先列无披露时所点名的线程；该key是私有传输，从每个紧凑提示记录过滤，账本无披露时各消费者逐字节不变。语义工作的fail-loud（`semanticSpanRankFailLoudCaveat`）只按带名次的行判定：披露行既不使其沉默也不计入行数，有披露在旁时句子另点其数，无披露时逐字节同前。

**自身工作行的跨方向重叠对（HMC §378 L8，RE-B6(a)，U-378-2，R-378-8）**：看板按设计有两轴（状态行与语义行），两轴的同段重叠由跨方向对表以`overlap_addition=forbidden`的类型化非加性关系携带，从值以外的类型化区间与线程身份判定。自身工作行与原因分区D/IO席共享的时刻也进对表：账本闭合处为每个D/IO原因切片保留一份完整段列表，份额声明读由它派生、锁存同前的截前缀（`dioStateSliceClaimView`，此前不解析的声明仍不解析、值不动）；分区席在未导出字段`dioDirectionInstants`中带成员的完整时刻，全有或全无（每成员列表须在µs容差内重现其账），在未走席铸造处随分区身份清除，只由方向支撑解析器读——它是解析器的最后一臂，仅当并集按µs等于席值时以既有依据`dio_segment_intervals`接纳；由此接纳的席只进跨方向对表（pairOnly），不进同方向守恒审计，静默链上量测读同一解析器而对它仍记“无类型化库存”。计价不变。呈现合并（internal/types）在同事实吸收与语义显示副本上以空槽填充携带排名记录的跨方向名册，引擎准入对表的每个方向都携带；每次×N合并之后对条目折叠一次（同一合并体，读者与模型名册读同一判定）：Σ值合并记录成员条目，互为对端的成员对改指合并行包络并按（对端、方向、依据）求和，不同支撑依据各留其依据而不合成依据串，覆盖、并集、镜像、跨窗最大与状态尺合并不折叠，被两次合并所争或另有行仍发布的成员使合并不折叠；折叠后的对高于较小行值加打印精度容差（`traceCausalProjectionCrossDirectionPairTolerance`＝0.0005）或条目超出对端上限者离开两行，计入节点字段`cross_direction_overlaps_omitted`（上限读自一份快照，与访问序无关）。行对之值只由`types.TraceCausalProjectionCrossDirectionPairOverlap`给出（行向对端条目之和，仅当对端回述同一和；同包络孪生与单边条目按条目读），读者互述句、·∩芯片、◎对行、请求的关系名册与首请求行子句同读它：行子句（`traceDecisionWriteNodeRelations`）在同一投影中把条目解析到唯一对端（精确行包络、同主体、同修复方向，其每份副本回述该对），向该对端的条目合为一条子句、取该值，部分共一依据时保留`overlap_basis`，部分留在类型化投影；无法解析的保留逐条目子句；行的`physical_overlap`子句不截于三条，至多到引擎对端上限。读者在行上计未列重叠，请求印`physical_overlap_omitted`并只在有行携带时加一句说明其义；有界排名摘要预览因预览行变长挤出的整行计入其既有截断计数。XLANE-2子句与对句并存（两者都只说“重叠”，非求和；“一事一述”待用户，R-378-9 ①）。边界：读者含糊包络的fail-closed规则不陈述的对端对尚无类型化读者计数（R-378-9 ⑤，§379）。

**业务线索面（HMC377 E3，R-377-1/2/6）**：`computeBusinessSpanMentions`（`business_span_mention.go`）仍是纯建议面，无席位、序号、条形或守恒成员资格，没有门读它；分两层各按自己的规则选、互不争预算，阅读顺序先自身后依赖。自身阶段（basis `self`）按合计/单次/自身最长各TOP8之并；全部成员都是闭合同步标记树实例且裁窗包含墙钟等于成员窗内时长时，族带`BusinessSpanPhaseAccount`（自身时长＝包含时长减直接子阶段并集、最大单次自身、调度分解），该账由`traceMarkerTreeTargetAccounts`从展示上限前的完整节点集`allNodes`读取，缺失为nil、从不为零；自身时长未知的阶段在自身最长键以及handoff/决策卡的预算选择上排在一切已知者之后。依赖线程（`chain_member`/`host_wakeup_edge`）只计其span落在自身类型化依赖窗内的部分，依赖窗＝链节点窗（`chainAnchorWindowsByPID`）并上经`targetWaitDependencyTimeWindowsByPID`读出的依赖计价载体（一条边规则、一个窗构建器）；跨等待边界的span只计窗内份而不消失（取代SPANVIS P1-1“整段早于最晚凭证边”与过渡期“成员须整段落在一次等待内”两种读法），原始窗内墙钟`SpanWallMs`随行披露，自身阶段二者相等。`types.TraceBusinessSpanMentionDependencyPart`是树行、占用口径、handoff（`in_window_span_wall=`）与决策卡共读的唯一谓词，宿主边行同样适用，读者词为「仅计其唤醒结束的等待区间内部分,窗内span墙钟X」，该墙钟不得改述为链上时间。“已占席”只读排名折叠发布的族集合（`SemanticSpanFamiliesForStats`，与榜铸造同源）。承诺词`runtimeTraceProjBusinessSpanSelectionRuleWord`（「自身阶段: 合计/单次/自身最长 TOP8 · 依赖线程: 单次∪合计最长 TOP8」）是树◈头、◎◈区头和◈图例的唯一词源，图例的凭证词经`runtimeTraceProjBusinessSpanMentionBasisWords`读行同源词（自身/链上节点/唤醒凭证(等待内)）；新增note键`business_span_wall_ms`、`business_span_self_ms`、`business_span_states`。锁护送（多个同伴等待者各列同一段等待）尚不折叠。真实评测B的上下文中，makeApplication与代码/应用镜像打开阶段（zip、AppImage:Loading）只出现在嵌套段、未进入业务线索面（RE-B5，未修）。

**线程显示身份（HMC377 D3/E5）**：一个物理线程只有一个身份：硬键是一个采集代次内的正TID，代次只在代际守卫已拥有的生命周期记录上推进（已出现TID的创建记录、X/Z退出后再现），首次出现TID的创建记录开始它的第一代而不是边界；comm只是显示元数据。`thread_display_identity.go`按物理行序把scheduler payload名（switch prev/next、wakeup/wakeup_new/waking）切成名称run，起于自身创建记录的run是从创建者继承的名，从不作显示名；行首列（落盘时的命令行缓存，无事件时间）只命名没有payload名的线程。显示规则按结果自身时间窗取覆盖窗口最多的自有名，窗内无自有run时取最近自有名（先窗后、再窗前），否则取行首名；多代次、多TGID、跨采集件或run数达私有上限的TID不统一，名称保持生产者原样。`publishThreadDisplayIdentity`是唯一发布点：结果中每个类型化线程字段与系统标签（Summary/Subject/Object）用该名，原始记录字段（Event/EventView、原始行）保持逐字；`publishTraceSpanInventory`在同一点命名完整span库存，span记录与成员观测因此同名；窗口派生索引继承完整索引的账本；线程选择器接受该TID记录过的任何名。`Result.ThreadIdentities`为结果引用的、记录名不一致的每个线程列一次显示名、判定依据与其余记录名（各带行范围；每线程至多8名且显示名必在其中，截断记`names_truncated`），整体至多32，顺序为分析线程、依赖链线程（链节点与边、链上榜行，`threadDisplayChainTIDs`）、其余因果面、其余，同类按TID。census唤醒对键不含名而带各TID的窗内生命期：改名仍是一对，复用TID是两对；内核占位名`<...>`不算改名。身份只用于显示，没有门读它；fork+exec无创建记录时窗口规则可能按exec前的工作线程名命名；线程池按任务改名时每个结果仍只有一个显示名，各名称区间只在结果所列名录中说明。`Result.ThreadIdentities`目前在tracequery之外没有消费者，显示名又按各结果自身的窗口选取（扩窗查询可选中原问窗之后才出现的名），成文事实证据按TID保留最先见到的拼写：真实评测A的读者面与根因旁路从未披露64176记录过的另一名称，64156另被称「re-initialized>-64156」（RE-A2 (b)(c)，未修）。

**阻塞行词面（HMC377 D2）**：`blocking_span`一个token同时覆盖类型化锁/monitor竞争行与无锁载荷的已记录等待（如等待回收完成），词面只由行自身的类型化阻塞种类决定，唯一词源`tool.TraceBlockingRowDisplayLabel`（投影节点经`TraceMeasurementNodeTypeDisplayLabel`，观测记录经kind、value basis与持有者角色三个note）：有解析出的竞争载荷时，主体是持有者称「持锁阻塞」、是等待者称「锁竞争等待」；其余是已记录等待「阻塞等待」，等待段无法推导时退为XERR1「span 包络(含运行)」。锁词从不来自token、span名或唤醒者，token-only标签取中性词；排名车道只接纳带类型化竞争载荷的行（`TestHMC377RankBoardNeverMintsAKindlessBlockingRow`），lock_contention车道与lock_priority修复方向因此保持成立。树行、明细类型词、原因词、prose标题核对、finalizer交接与榜名册读同一词源。无载荷行的对端只是结束该等待的唤醒者：`stampBlockingWakeRelays`（`blocking_wake_relay.go`）在两行都是对端来自唤醒边的无载荷行、唤醒者自己的行逐字记录同一等待、它自己的等待在唤醒本等待者之前开始且其被唤醒的边落在本等待内并不晚于它转发的唤醒、唤醒时它已结束自身记录的等待、其间没有唤醒再指向它（按被唤醒线程一次建索引）时，判其为转发者（`WakeRelay/WakeRelayUpstream`→note `blocking_wake_relay(_upstream)`→节点），读者写「阻塞等待(唤醒由同在等待的X转发;上游Y)」，附录陈述链事实「唤醒链源头」；上游是转发链上第一个非转发等待的唤醒者。该判定只改词，不动值、链相关性、排名与任何门。链外（background/adjacent）的关键阻塞行在交接补充中称支撑观测，不戴「关键阻塞」。既无载荷又无value basis的遗留节点仍按UXR-1 §29.36.1戴锁族字形；这类行由采集端在值收敛后扣下，阻塞视图以类型化原因`blocking_span_without_kind_or_basis`的一条caveat披露扣下数（HMC §378 N6；无种类即无已解析载荷，有value basis的无种类行是已记录等待，照常发布；当前无生产者铸造，根因榜车道不带该计数）。镜像排名行的证据事实带该行的阻塞种类与持有者角色（不上线），其镜像记录以排名记录自己的note键写出，两条记录同词（N7）；持有者推断仍不跟随所有权移交。

**份额声明与唯一解析器（R-377-7～R-377-15）**：凡句子说某行账目的一份由同板另一席持有或代表，都在写句处铸成类型化声明`RootCauseShareClaim`：交出的部分（anchored/unwalked/remainder/chain_account/gated_share/subset）、持有者角色（chain_seat/clipped_seat/unwalked_seat/residual_seat/remainder_seat/gated_share_seat/subset_seat）、线程与状态族（D/IO再带原因分区）、份额值与时刻；持有席在铸造处记录所持（`rspaHeld`）。`resolveRankShareClaims`是唯一解析pass，在最终发布板（enrich pass截断之后）运行：声明按被持段解析（`ResolvedMs`＝板上同线程、同族、同角色席覆盖的时刻量；无时刻的声明按值全有或全无），代表行发布自身账减被持份（`ChainAnchorRepresentedHeldMs`），余份回到声明者，非代表声明的可见判定仍是整份是否被持；D/IO声明只解析到本分区或整线程持有者；句段按声明允许的形式写出，持有者键分配给解析成功的席。RSPA二分、代表卫星、R-377-4反转明细、LEVELMERGE-1构成/残差对（`gated_share`声明，按跨度的第二路判定已删除）与每一种“作无损明细”配对都只在此判定。trace_query发布门（`traceQueryPriorityRankForPublicationInUniverse`）只撤回优先级反转行（关系覆盖不足以授权其有效影响或关系来源件非因果兼容时改为仅上下文发布、rank 0）；`WithdrawRankShareHolders`在发布副本上一次施加其判定并把板行与明细行写回该副本：被撤行不持份、不声明、不吸收、无族键；其所持而无其他已发布席覆盖的每一段按`rspaSuccessorTier`的类型序只交给一个已发布继任者（1 LEVELMERGE-1构成行；2 限制席对自身受限时刻的声明；3 ◇余量的锚定声明；4 残差收回其被切份；5 代表行自身），无时刻的值按声明角色逐一传递，明细行从不作继任者；随后同一解析器重跑。被撤账户的角色同时读其所持与自身声明；无时刻传递的持有只带它为之传递的那条声明的角色；持有者窗内份为零时其持有份读无时刻持有；链账声明的其余在值写入、明细自有时刻判定与安置三处一致跳过。明细只在其吸收者已发布为席且声明不留自有时刻时继续作明细，否则带解析后账目与自身词回板（`rspaReleaseDetail`）；无声明明细（state-churn孪生、调度延迟孪生）随其B4直接所有者（`crossTypeRankSeatOwnerIdentity`），所有者被撤时挂到持有被撤行所持且所声明时刻最大份的已发布行，无一行持有时作带自有值的独立行（`rspaPlaceClaimlessDetails`）；不拥有时刻的释放行作持其账最大份者（等份取板序靠前者）的无损明细（`rspaReleasedDetailHost`），从不成零值第二对象；门撤回的明细保持上下文档位、不宿主任何行；族吸收计数从最终明细行重读（`rspaRecountDetailFamilies`）；仅上下文的榜行不与计价行同事实合并。无撤回的板逐字节不变，引擎结果从不改写；门的类型集与另两条车道族行类型集互斥（`TestHMC377R14GateTypesOwnNoOtherLanesFamily`）。声明经`share_claims` note（`types.EncodeTraceShareClaimsNote`/`ParseTraceShareClaimsNote`：持有者板位→同板记录id，部分解析或经继任规则者带第八字段`r=,t=,s=`）类型化到投影，渲染器只通过它点名持有者、从不在板上搜索。词面：整份只有一种去向（全由已发布行持有、全归一个继任行、全部退回、全被引擎上限截掉）且只有一个持有行时才用特定持有者形，任何混合用「…见明细」/“see the detail index”；读者面只凭正证（持有形，或绘出记录索引证实的[E#]）点名持有者，从不断言持有者不在本榜（「未上本榜」类词已从全部读者面与图例删除，`TestHMC377R7NoFaceAssertsAHolderAbsent`）；只画作其因果影响链视图记录的持有者不算持有（链视图跳行从不是◎载体），保持见明细形。持有者被门撤回的声明，LLM面摘要称所有行仅作上下文发布；引擎上限截断的压缩披露措辞不变。◎只计榜行：代表卫星仅在持有者解析到已绘榜行时离开◎，部分解析时以自身账减去仍解析到已绘持有行的份进入，并按[E#]说明该份计在何处，每份只有一个◎载体；随跳行同事实并入的释放孪生由`types.TraceCausalProjectionCarriedRankSeat`（席位解析、R2 pass与trunk发生折叠共读的唯一谓词）识别并列入◎。

**一瞬一载体：CPU受限就绪子集（R-377-11 ②、R-377-12 ③④、R-377-13 ②、R-377-14 ④、R-377-16/17/19）**：`cpu_affinity_or_cpuset`席发布线程在CPU限制下的就绪时间，是其runnable段的类型化子集（`cpu_constraint_epochs.go`保留受限区间并集，经`CPUConstraintSummary.restrictedRunnableIntervals`到席）。`rank_subset_seat_carve.go`在每个铸就绪席的pass之后运行一载体pass：链对象持有的时刻留在链对象（限制席以part anchored/unwalked的切分声明交出、发布其余）；线程的◇余量把限制席自有时刻留给它（part subset、role subset_seat的切分声明，面上按[E#]指向）；时刻全在一个链对象行内的限制席作该行无损明细，每个时刻都由限制席发布的◇余量作该席无损明细（`reconcileSubsetDetails`，与反转明细同一闭集配对证明）。只有发布影响恰等于其时刻的席参与（背景车道席发布的是封顶影响）；时刻与线程身份决定，从不比值。限制席的拆分只写自有子集字段`RestrictedReadyAccountMs`，解析器在交出切分份的行上写`ShareCountedElsewhereMs/ShareCountedHereMs`（只计已解析声明；被截或被撤持有者的份退回，不称计在别处），线程的同源二分/三分字段保持线程账含义；限制席凭类型化字段留在降级侧车道。面上：限制行以自有账起句（「CPU亲和/cpuset限制下合计X:其中…另行计入[E#]…本行计O」），每个数由引擎给出，显示层不算本行计；⛓行的其余按引擎的类型化持有者种类（含被吸收引擎项的subset声明）以[E#]点名每个载体，只画在折叠行内的载体用见明细形；同源二分对席不再把限制行当◇伙伴。分析线程自身的限制行从不与其自身就绪全账行并列相加：按类型化分析线程身份（同板的`TraceRankSubjects.MemberIsTarget`）在自身段与平板上都画成账块末行之下的非可加「其中」行（`runtimeTraceProjSelfReadySubsetHosts`；同账的wakeup_chain席是另一把尺，不属账块行），保留其[E#]、TOP5徽标与CPU约束描述（允许核、排除的观测核、判定依据，与行形同一渲染函数）；◎与原生板不变。其他线程的受限时刻由其链上行计价、限制席被吸收或只余其余时，`trace_query_restricted_ready.go`的`traceRestrictedReadyDecide`是唯一决策（读者面与finalizer经导出的`tool.TraceRestrictedReadyHolds`读编译后投影的吸收行与完整席名册，摘要经`traceQueryRankRestrictedReadyHolds`以记录自身编码器只读传输发布的榜行）：限制席是引擎吸收的族成员（`AbsorbedInto`与行的`RankFamilyKey`按不透明身份比较），或引擎把其受限账拆分在已发布板的多行间（`RestrictedReadyAccountMS`与`ShareCountedElsewhereMS`）；每个已解析、非代表的anchored/unwalked声明是一个持有，量是该声明的份（从不是行值），`AccountMS`是限制席的类型化账，case A'（链账声明并存、持有者自留分歧账）记`OwnAccount`；不读线程名、行值或标签。读者面（`runtimeTraceProjStampRestrictedHeld`）在限制席未单独成行时于持有行下以「其中」句写受限时长（账被拆分时写「CPU亲和/cpuset限制下合计A ms:其中B ms已含在本行账内,不另计」，A'写「落在…时段内(…另列自账)」），并按线程类型化身份（`TraceRestrictedReadyThread`）每(线程, 面)只附一次描述（`TraceCPUConstraintDescription`）；限制行单独绘出时由它自己描述，持有行不再陈述。finalizer首请求的排名段（`agent/answer_document_rank_restricted_ready.go`）读同一决策：持有者行写其账内受限时长（拆分时并写全账），线程首个持有行附一次描述；拆分臂中限制席自己的行写其账与持有者序号；限制标签在读者标签段放行。多行共同持有的声明不在任何持有行陈述（摘要同此），留在席自己的行与记录；三面的宿主选择规则尚未统一（摘要取首个戴族键的板行、读者取首个绘出行、请求取最后一行；真实板上未见一板两行戴同一键），`TestHMC377R17OneDecisionOnEveryFace`只核对第16、17轮各形态上摘要与投影两个载体给出相同的持有，使各面宿主不一致的形态（无板行戴该族键、未排名行戴该键、两行戴同一键、无序号持有者）尚未加入（R16X-7，§378）。链外线程的限制席仍受原12席候选上限与8行上下文折叠约束，其描述可不在读者面；背景车道限制行发布的是min(受限时长, 窗口35%)，可能是封顶值而非实测。

**两把尺不相加与×N合并（R-377-12 ⑤、R-377-11 ④）**：同一板以两把尺发布分析线程的状态账：window_stats census席划分其窗内全账并可相加，wakeup_chain席在链上量同线程同状态、时刻落在全账内。投影由`traceRankStateRulerOf`读榜行铸造来源note得编译期尺（`WakeupChainStateSeat`），唯一合并体`traceCausalProjectionMergeSameKindMemberValues`（R2合并、显示发生折叠与按板分部共用）把一组拆成账目成员与其census账（同板或`CoPublishedRankBoards`记录的共同发布板、同成员TID与TGID）也在组内的wakeup_chain席：前者照旧合并，后者只作无损证据（id、合并id、量测来源）加入、不作加数（`TestHMC377R12TwoRulersAreNeverSummed`）；行戴账目成员自身最好的序号，被吸收第二尺席的序号暂不上任何树行。一般界：合并节点有效值不超过成员时刻并集，也不超过窗口；自身工作账目行不进入×N求和。合并行的D/IO分项由同一合并体在定值之后按序判定（HMC §378 L7，`traceCausalProjectionMergedStateSplit`）：一名成员是其余成员的完整普查时取其分项（先判）；值不是成员和（跨窗并集、同段镜像、跨窗最大）时无分项，有成员发布分项则记类型化依据`not_derivable`；Σ值而成员无分项时无；Σ值且各成员分项在同值容差内时取ΣD/ΣIO；其余Σ取ΣD/ΣIO并带`member_sum_partial`与给出分项的成员数（节点字段`MergedStateSplitBasis`/`MergedStateSplitMembers`，omitempty，投影字段普查W-11）。嵌套合并行带自身陈述，状态尺合并走同一体；首请求对部分Σ点名`K_of_N_merged_observations`、对不可推导写`not_derivable`/`merged_value_is_not_a_member_sum`，部分纯IO的Σ不再证I/O阻塞类；running/runnable/sleep仍取种子成员值（RE-B6(b′)）。同线程同类原因分区行×N合并时以`BlockedReasonCallerShares`（原因与ms，降序；平凡和行逐因Σ，并集/MAX/镜像行逐因取成员MAX）与`BlockedReasonUnprovenMS`保留原因，经唯一措辞`types.TraceBlockedReasonCauseText`（单一调用者原样；合并列表逐因写ms、降序，三因之后zh「等N类」计全部原因、en“and N more”计未列出者；未证份由`types.TraceBlockedReasonUnprovenText`写「原因未证 Xms」）在「内核调用点」下上树、handoff `blocked_reason_caller`、终读卡与侧车；同一事实的副本把调用者与列表作一个单元携带，◎不点名原因。分析线程已走的D/IO等待是否已由正式席持有，`rootEvidenceStateOwnedByWindowStats`读家族席铸造所用的完整截前census（`rootCauseDIOFamilyMembers`，D与iowait两账按整族作答），已走等待作wakeup_chain视图与树自等待记录的无损明细；runnable臂仍读`RunnableTop`（两尺发布按RULER2-1保持）。被候选上限挤出的分析线程每个有值链上自身席都进自身侧车道（原6席上限退役，其人口只是本线程自身铸造的席）。显式窗投影的分类顺序`traceCausalProjectionClassifiedLess`是严格弱序：同rank不同角色按跳序比较；两行都有记录深度时浅跳在先、同深度按值；无深度行排在全部记录深度之后，生产者链跳折叠按其成员MAX入第一跳层；每个键只取决于一行，不可见行不重排已发布行；等值时语义记录先于其榜行孪生。分析线程就绪时间的`scheduler_latency_stats`来源席与window_stats runnable_wait席仍是同一账的两个排名席（B4吸收在真实数据上不触发），不在本规则内。

**根因榜摘要预览的新增字段**：`writeTraceRootCauseRankPreview`的每个预览行（至多12行）在`member_count=N`之后只在有值时追加`member_not_listed=K`（名册未列成员数）与`own_work_on_cpu=Xms`（自身工作在CPU上的部分）；持有限制席受限就绪时刻的行以`cpu_restricted_ready_inside_this_row=Bms`收尾，账被拆分（账＞B）时再给`restricted_ready_account_ms`，线程在板序上的首个持有行附一次CPU约束键对（kind、cpuset及是否绑定、允许/排除核、档位上限；原样policy串只留在席自己的记录）。两臂一键一义；A'持有、多行声明与一行将持有两席时刻者不写该键，留给席自己的记录；记录传输上限截掉的席或持有者在任何面都不陈述。`traceQuerySummaryUnchargedSpans`只在预览头紧下方的写入方自身预览行上识别受限就绪字段（自`cpu_restricted_ready_inside_this_row=`起至行尾），`StoreBlob`不把其字节计入内联阈值与头预算，头部保持无这些字段时显示的每一行（`member_not_listed`与`own_work_on_cpu`照常计入）；其他工具及不含这些字段的trace_query输出字节不变。

**窗口纪律**：用户显式给出 `time_start`/`time_end` 时严格透传不误缩（三处窗口推导入口都以 `.Set()` typed 布尔为精确开关）；帧信息 + 显式窗口同时给出时用 `unionTimeWindows` 取并集（纯几何 min/max，显式 0 起点也保留）。

**可选窗口统计**：`wakeup_chain.include_window_stats`省略时默认开启，显式false只关闭该查询附带的统计与由统计派生的观察，不移除唤醒边/链影响。工具保持参数存在性，通过`Query.WithWindowStats(bool)`传入引擎；原生旧Query零值保留默认开启行为，presence不序列化、不进入根因板身份。root_cause_rank、frame_root_cause_bundle及recipe所需统计不受此显示开关影响；仅关系裁剪索引仍不能发布全局统计，只有请求该统计时才披露不可用。

**榜项时间范围口径（B1688）**：系统代表窗表当前消费 `TraceCausalProjectionNode.StartTs/EndTs`，它们可为多段发生记录的最早/最晚起止包络，不是某次独立发生凭证。显示须明确不证明连续占用或仅发生一次、不同榜项范围可能重叠且不可相加；全查询窗累计数值不得挪称为这段范围的持续时间。该表继续只展示精确链上项目，既有时间值、排名、两轴及模型选择不变。真正独立代表性片段的载体供给另行建设，不能由包络猜造。

**链路覆盖不是原因闭合**：投影树头沿用原 `TargetImpactMS` / depth cumulative / admitted-self 覆盖量与各自分母，窗口、事件筛选范围、抖动和未覆盖量规则不变；读者文字统一称“链路覆盖/未覆盖”，不得仅凭覆盖100%声称原因已全部查明。自身IO口径的残差互指是有上限的账目对照，不是区间交集凭证。未计价真实占用不消失，但排查方向须绑定typed状态：睡眠沿唤醒/阻塞依赖，执行/语义工作保留自身工作与业务线索，未知态不默认赋机理，混合组分别限定。`TraceQuery`共享closed-matrix教学同时供Description和Parameters，必须与此显示边界一致；不改变根因选举、量化、模型结论所有权或自动补齐。

**逐段测量附注（B1689）**：最终附注对已有 compact 区间逐字段显示主导状态/耗时、总占时、五态及查询窗/原始状态窗的测量，不以总时长代替某个状态，也不把影响时长改称可消除量。缺字段不补零，显式零保留，原数值、顺序和展示数量上限不变；原始状态窗也不保证连续。未限定物理文件的虚拟行范围不公开。该附注不是模型输入；完整已发布区间、每段来源和次数/截断库存仍须另行贯通查询、账本与投影，不能由摘要或外包窗反推。

**逻辑附件 ID 兼容**：`RuntimeArtifactSelectionItem.ID`（`runtime_artifact:<16hex>`）是选择账本里的逻辑身份，不是文件路径。模型误把该 ID 填进 `source=path/path` 时，`trace_query` 先在当前 typed selection 中精确匹配 kind=trace 的唯一 item，再把它的 typed carriers stat-核验为唯一物理 trace；只有零歧义时才确定性改写成 `source="attached_trace"`（无 path）或 item.source 对应的 `source="path"`。未知 ID、log kind、无物理 carrier、一个 item/producer alias 对应多份物理 trace 均 fail-closed，逻辑 ID 永不进入 filesystem resolver。成功结果头会回写 `auto_resolved=true`、解析后的 source 和 `canonical_next_call`，同时上下文/工具 schema 直接教模型使用 item.source，避免把兼容层变成长期心智负担。

**trace correctness 四条硬约束**：(1) `pid` 是 TID 精确身份，已知 TID 后禁止用 comm/TGID/process-id/free-text 补命中；name selector 只有唯一 TID 时才可落地，同名多 TID fail-closed。`sched_wakeup_new` 与 X/Z→再次出现是唯一代际硬信号：creation 参与 Runnable 起点但禁止进入普通 Sleep→Wakeup/holder 因果车道；单目标或 PID-keyed 聚合跨代际时必须按 boundary 拆窗，否则 fail-closed。优先级、CPU-near、派生 TGID/进程名也必须落在查询点所属的唯一代际，新代缺样本返回 unknown，禁止继承旧代 metadata。(2) time-end 提前停止只读 `TraceTimestampOrderMonotonic` 的完整 EOF 证明；同一 CPU/TID lane 回拨使所有 scheduler duration 面 fail-closed，不允许靠 `(ts,line)` 排序伪造时长；不同 lane 的物理交错仍可按各自单调 lane 计算。`sched_switch`、`sched_wakeup(_new|waking)`、`sched_migrate_task` 的身份/状态必需字段按“存在且可解析”验证，显式 PID 0 合法，缺失值禁止默认为 0；坏行保留 bounded typed witness，并让索引、暖缓存派生和 stream_state_cluster 的受影响 duration lane 同因 fail-closed。(3) time window 的首段只能来自完整 scheduler-head checkpoint；缺 subject、未知 prev_state、relation-scoped 子集或未证明单调时发布 typed unknown/partial_unknown，禁止把缺失当 0。`sched_migrate_task` 仅在精确 PID+dest_cpu 且当前为 Runnable 时迁移 carry 的 CPU 归属，不重启状态区间；窗内迁核按迁移点把 Runnable CPU 归因分段。恰在左边界闭合的旧 carry 0ms 行删除，右边界的 0ms clamped 行保留 `actual_*` 审计语义。(4) bundle/sibling composite 的每个 event/evidence line 必须可逆映射到 physical artifact + local line + clock domain；只有同域或声明 artifact 上 calibrated、finite、双向 ULP 可逆的 affine map 可进入 canonical causal timeline。foreign/stale/systrace-targeted alignment 无权改变主时钟；isolated artifact 只保留 inventory，不参与跨件因果。隐式 sibling `.tracebundle.json` 只有明确声明请求 systrace 为成员时才可提升，stale/invalid/unreadable manifest 退回直接 systrace，显式 `.perftrace` 永不反向提升。Clock-compatible perftrace 还需独立 capability admission：只允许 `trace_query_ready=true` 的 `perf_sample`，scheduler/CPU-control 行永不进入共享因果流；thread/cpu identity 仅认 converter 闭集枚举，未证明的坐标清空为匿名性能库存并披露剔除计数。composite 排序不能抹掉 child 内的 scheduler lane rollback poison。

非 scheduler 的 hard elapsed-time 车道同样以物理顺序为准：trace-mark B/E 与 S/F、C counter delta、block/storage start/end、IRQ/softIRQ/IPI、workqueue、DMA fence 分别按其精确 typed lane 审计单调性；CPU frequency/frequency-limit 以 exact per-CPU sample lane 审计，受污染 CPU 的 residency、加权频率、cluster donor/rail、policy ceiling 与 low-frequency 判断一并关闭，健康 CPU 不受牵连。单车道回拨只毒化对应输出 family/CPU，并携带 bounded witness 穿过 composite canonical sort 与 warm-window 派生。跨 CPU 的合法物理交错不得互相 flush/毒化；无 typed 闭合对时允许发布 count/inventory，但禁止用首尾 envelope 冒充 duration。

**current-source 证明收口**：模型显式写 `origin=current_source` 只保留 schema 教学价值，ledger 默认重定级为 `system_inference`。required-current-source 场景也不能凭 SupportRef 的 `file:line` 语法铸证明：每个 source-shaped SupportRef 必须唯一绑定同轮 Grounded/Recovered EvidenceItem，或成功 ToolResult 的 typed read-coverage/source-inventory carrier；Summary 文本、legacy-empty/Ungrounded、错文件/错行、短路径歧义、部分真部分伪均 fail-closed。保留车道发布 canonical path/span + GroundingStatus，`CurrentSourceSatisfied` 才可计数。

**Trace 报告信息层级与 HTML 约束**：报告按“对比/结论摘要 → 全部因果投影根因树 → 确定性优化点、行动项、关键指标与证据质量 → 逐节点完整属性、对比注记、证据索引”稳定排序；系统排序与 PSG 证据面必须同时认精确 reserved block ID + `json:"-"` 的 `SystemGeneratedKind`，模型发出的精确保留 ID 冲突先确定性改名，禁止其压掉系统块、触发硬重排或铸造系统 provenance。64-block 上限先为实际存在的根因 lead/确定性优化/行动/指标面留席，逐节点完整属性、对比注记和证据索引先裁；已满 64 的模型文档仍保持 no-op，不制造 65-block 拒绝。HTML 只对带投影树根/平铺形态且含 scale 信号的系统 `text` fence 加专属 class；正文与树分别使用跨平台 CJK sans/mono fallback，树字号低于正文。HTML renderer 按 `go-runewidth` 把树的每个 rune 固定进 0/1/2ch cell，因此 CJK、框线和图标落到不同 fallback font 时也不能推移后续列；树仍保持原始 textContent、独立横向滚动、窄屏/打印/键盘焦点适配。文档 `lang` 由 Han/Latin 主导比例决定，单个中文实体不会把英文报告误判成中文；普通 text fence 不受投影样式影响。

**辅助显示/对冲幂等性**：跨 type 同物理区间的 rank 双席只允许通过精确裁定表收编；当前 `d_state_or_io_wait@window_stats` 在 TID、窗口端点、物理行区间完全相等时吸收 `io_burst_episode@window_stats.io_burst_episodes`，被吸收项仍以 typed supporting observation 与“链上并入”标记保留，不能再次占 rank。树折叠 roster 若重复已显示且唯一的榜席，只追加“见榜位#N/see rank #N”指路，不删除成员。Authority hedge marker 与私有-tag caveat 采用 upsert/reconcile：重复 finalize 不叠 marker、不复制 caveat，权限收紧时只升级 marker，非系统 caveat 段原样保留。

**run 级纯工具 memo（EVALFIX-2B 类2，2026-07-30）**：trace_query 的纯核心（index 构建 → view 运行 → marshal → blob 落盘，DET-1 pin 证明 identical input ⇒ identical typed output）外包了一层 run-scoped memo（`internal/tool/pure_memo.go` + `MutableState.toolResultMemo`）：同 task 内 (工件 stat 指纹 + 继承/适配完成后的规范化有效参数) 完全相同的重复调用，第二次起返回首次结果的**逐字副本**（refs/Observations/typed authority 字段全同，仅 Summary 尾追加一行披露 + `ToolResult.ReusedFromRunMemo=true` 审计位），既省掉全额索引重建，又让 observation ledger 既有 SourceRef-keyed 去重零新代码吞并重复观测行。纯边界由**工具自己声明**（`traceQueryMemoKey`），钩子位于全部 run-scoped 副作用注册表（exploration cursor、SUPP-CORE call-window 登记）与四条消费注册表的早退分支（auto-window / recipe discovery / heavy-view guard / stream）**之后**——memo 命中与未命中对所有注册表逐字节等效。排除臂（全 typed 精确信号）：kill switch `pipeline_pure_tool_memo_enabled: false`、无 MutableState、`SystemTraceSupplementInProgress`（系统补采车道字节独立）、os.Stat 失败；失败结果（Success=false）不入 memo（重试必真跑）。生命周期与 `traceQueryPublishedBlobRefs` 完全同域：fork clone / merge union（先写者胜）/ `ResetTurnAArtifacts` 清空，跨 task 永不复用。memo 从不拒绝任何新计算——参数一变即新 key 真实执行，命中返回的是真答案（§29.21：命中复用的是同一确定性工具见证，无模型断言被铸成观察）。Registry 层全自动包裹被**有意拒绝**：纯边界必须由懂自己副作用的工具声明，框架代声明等于把噪声信号当硬门。

**因果 token 语义车道红线（RN-16，§7.4/§7.5 用户裁定的机械看护）**：`internal/tracequery/causal_token_registry.go` 是全部因果 type token（root_cause_rank / critical_blocking 行、blocking-kind、runnable_occupancy / compute_supply_balance 观测谓词）语义车道的**单一事实源**——每 token 定 {Lane 需求/交付/链/IO/IRQ/…、Additivity 墙钟 per-thread / 跨线程 cpu·ms / 计数、SubjectKind per-thread / aggregate-only、zh label 归属 helper}。三条硬约束：(1) **需求/供给分离**——runnable 等待族只走 scheduling_demand 车道（措辞 调度压力/需求积压，单源 `runtimeTraceSupplyPressureDisplayLabel`），compute_supply 族只装聚合交付侧且永不带 per-thread subject（RN-15 形态）；"算力"措辞只许出现在 compute-delivery 车道 label 白名单位置（`TestSemanticWordingLaneLint`）。(2) **加和类别**——cross_thread_cpu_ms token 不入投影 bar 尺度锚定与任何跨行 Σ 面；注册表集合与 engine `rootCauseAggregateMetricTypes`、显示端 `runtimeTraceProjCrossThreadAggregateType` 三方相等 pin 互锁（`semantic_ruling_pins_test.go` 双侧）。(3) **构造收编**——rank/blocking 构造 funnel 运行期校验（`assertCausalTokenRow`）：未注册 token 或 aggregate-only 带 pid>0 在测试构建 panic、生产 WARN。全表由 golden snapshot 钉死（仿 69-kind）；改车道先读账本 §7.4/§7.5（`docs/design/customer_dead_session_audit_20260703.md`）。

### 7.3 analyze — 请求理解

|||
|---|---|
| Agent | analyzer |
| Skill | analysis-skill（由 BuildAnalysisSkill 程序化构建，字段 SST 来自 analysis_contract.go） |
| 工具 | emit_analysis + 三个 evidence-lite 预扫工具（repo_map / grep `files_only=true` / list_files） |
| 输入 | 用户原始请求 + 已挂的 LogBundle / PerfBundle |
| 工作 | Phase A 1-2 轮预扫（运行时 gate）→ Phase B 一次 emit_analysis → ParseOutput 跑确定性 IR 构建管线 |
| 输出 | `BusContext.AnalysisIR`（TaskGraph / EvidencePlan / AnswerContract / HypothesisSet / QualityGate） |

**Evidence-lite 边界**：由 `AnalysisHardRules` 的 `EVIDENCE-LITE BOUNDARY:` 规则 + `BaseAgent.executeTool::validateAnalyzerPrescanToolCall` 共同强制——只允 repo_map / grep(files_only=true) / list_files 三个工具；grep 没带 files_only=true 合成失败 ToolResult；预扫硬上限 `analysis_max_prescan_rounds`（默认 3）由 `analyzerEvaluator.Observe` 在 PhaseMidLoop 强制；超限后工具 schema 会收窄到 emit_analysis；若 provider 仍返回过期预扫工具，`analysis_emit_only_correction_retries` 控制额外纠偏次数，预算耗尽后 fail loud。

**emit_analysis 调用次数 gate**：扫本次 dispatch 的 tool-result 流统计 emit_analysis 次数：0 次 → 强告警 + hard error + 重试；1 次 = happy path；>1 次按 `analysis_reject_multiple_emit` 决定 warning/error，IR 以最后一次为准。

详细的 RequestModel 和 buildAnalysisIR 确定性管线见 §4。

### 7.4 explore — Turn A：调查 + 证据收集

|||
|---|---|
| Agent | explorer |
| Skill | explore-skill |
| 工具 | grep / read_file / repo_map / list_files / exec_command / emit_evidence / emit_investigation_complete / propose_sub_agents / recall_memory / list_memory |
| 输出 | StageOutput.{EvidenceItems, AnswerChains, FlowFindings, StageReport} + MutableState.TurnAArtifacts |

工作模式见 §5.4 / §5.5 / §5.6。`ParseOutput` 的确定性管线：`ensureStructuredEvidence` 合并 emit_evidence buffer + markdown fallback → `groundEvidenceItems` → `mergeEvidenceItems` → `rankEvidenceByRelevance` → `scrubSiblingEvidenceBlocks` → `identifyAnswerChains` → `SetTurnAArtifacts`。

**收集就绪不等于完成已验证（B1682）**：来源数、证据载体和ERM广度只支持软性收束建议，不能宣称所有关系/值接收方/覆盖/成文合同通过。首次、升级、后续导航和backlog四面提示共用这个范围说明；最近一次真实完成工具被退回时，提示尊重其typed反馈，已补证可以重试验证，不把历史失败OR成永久未完成。此说明只改变提示文字，不改提示时机、latch、工具权限、修复债或完成状态，不扫描模型/用户原文；真正accepted completion仍立即停止探索。

**证据排名**：`rankEvidenceByRelevance = entity overlap × kindWeight × sourceWeight × bridgeBonus × producerBoost`。LLM 通过 emit_evidence 提交且非 ungrounded 的获 1.5x producerBoost；EvidenceConcrete kindWeight=0.50；axis affinity 通过 `axis::Affinity(PredicateAxis, AnchorKind)` 调节。

**结构化 completion handoff**：`emit_investigation_complete` 除了 `reason` / `result_kind` / waiver / absence 外，还能提交 `aggregate_facts` 和 `principal_span_waiver`。`aggregate_facts` 是模型已验证出的聚合/成员表（总数、唯一集合、分组、bucket、完整 member_set、排除集合、其他 scalar），系统只做结构自洽校验并稳定保存；每条 aggregate fact 可带 typed `role`（`principal_answer` / `supporting_coverage` / `audit_ledger`）和 `provenance`，hard gate 只消费有效角色为 `principal_answer` 的事实，coverage/audit 事实只作为上下文与诊断账本。legacy payload 没有 role 时按 `RequestModel` 结构信号兼容推断，不扫描用户问题或模型散文。`principal_span_waiver` 是 call-chain span gap gate 的 typed escape，必须给合法 reason enum + rationale，可用 `clear_principal_span_waiver=true` 显式撤销。历史 count lookup 是特殊的测量类：即使已有成功 shell/git 计数输出，closing 前仍必须把 verified filtered result 放进 `aggregate_facts`，防止 broad candidate count、commit-message match count 和语义过滤后的答案数在 finalizer 里混淆。`member_set` 里的关系成员走统一的 compact-relation 解析：`left → right` / `left:right` / `left/right` / `left::right` / 安全的单段 `left.right` 都归一到同一个 typed relation，但多段 package/module qualified name、源码路径、配置路径保持 literal。`Member @ path/file.ext:line` / `Member | path/file.ext:line` / `Member (path/file.ext:line)` 这类 support-ref 成员被视为复合主项：答案可见 surface 是 `Member`，citation 必须指向同一个 `path:file`，不要求把整串 support-ref 复述进 prose。Support lane 绑定 relation member 时必须同时验证 left scope（证据端点或 source path segment）和 right endpoint，避免跨语言同名函数/方法只因尾名相同就抢走 citation。

**子 Agent**：explorer 可通过 `propose_sub_agents` 工具向编排器申请派生并行 sub_explorer 实例分摊独立调查子问题。sub_explorer **不共享 Mutable**（`BuildSubAgentContext` 故意把 `ac.Mutable` 留 nil）；`todo_write` / `emit_*` 在 sub-agent 上下文会被拒。

### 7.5 extract — Turn B：答案结构化 + 假设判定

|||
|---|---|
| Agent | extractor |
| Skill | extract-skill |
| 允许工具 | **仅** `emit_answer_symbol` + `emit_hypothesis_verdict` |
| 禁止工具 | 所有读取工具 + emit_evidence |
| ShouldStop | `iteration >= 2` |
| 输入 | TurnAArtifacts digest + AnalysisIR.HypothesisSet + AnswerContract.MustInclude + accepted closure / aggregate facts + (measurement-scalar only) Raw Tool Outputs 段 |
| 输出 | StageOutput.{AnswerSymbols, AnswerSymbolCompleteness} + 回写 HypothesisSet[i].Status |

详见 §5.9。Turn B 看不到新文件——所有信息在 Turn A 快照里冻结，retry 带不来新信息。错了就降级 lower_bound，不是 retry。

### 7.6 finalize — 输出收敛

|||
|---|---|
| Agent | finalizer |
| Skill | answer-document-skill |
| 工具 | `emit_answer_document` 或 `emit_answer_document_patch` |
| 输入 | AnalysisIR.AnswerContract + AnswerSymbols + completeness + HypothesisSet + Turn A 的 StageReport + AnswerSemanticView + AnswerSurfacePlan / AnswerSupportPlan + Structured Aggregate Facts |
| 工作 | 按 view 的 RequiredBlocks 构造 typed AnswerDocumentV2 → emit → renderer 渲染 |
| 输出 | StageOutput.FinalAnswer 写进 task.Result |

详见 §6。

读者字段教学贯穿完整 Finalizer system/user：禁止外露的仅是内部协议、校验、路由和排序控制元信息，相关且有证据的原始业务字段、单位、标识和业务状态可保留并解释。初始/补充提示把用户可见维度标签与内部排序编号分开，保原标签、顺序和空值回退，不扫描或改写用户/模型原文，也不以显示名称增减事实或因果资格。

旁路测量不能隐借报告主窗：事实对照中的每个完整榜域都显示自身来源、目标、查询窗及参数，不以榜位条数决定是否披露。自身运行折算不可量提示保存原查询来源与本条 selected window（可不同于父查询窗），显示原量及自己的范围；缺失/非法范围写未知，不借主窗、不重裁切。去重按已携带的来源、窗口和原量；来源/窗口均缺的旧记录还保留记录身份。这些可选字段只负责描述和展示去重，不增加因果、排名或根因旁路的权限；其它旁栏的范围保真仍按统一账本逐项验收。

**Forbidden 字段是 reject 不 scrub**：shape 不允许的字段（V1 残留、不该有的 boolean/value）会让整个 call 失败而不是静默清洗。`agent_finalizer_max_correction_retries` 默认 3 次。

**后 emit 顾问车道 = 一张表、一个闩、一轮（colleague_merge_audit §40.51 V3-3）**：`emit_answer_document` 被接受后，`answerDocumentEvaluator.Observe` 只跑一个臂 `postEmitAdvisorySignal`——`internal/agent/answer_document_post_emit_advisory.go` 的 `postEmitAdvisoryLanes` 单源表（typed 闭集 `postEmitAdvisoryLaneKind`：requested_dimensions / requested_dimension_order / external_observation_selectors / trace_primary_cause_entity，前三为 precise_repair、G13 实体为 advisory 类，全部只软引导）在同一次观测里逐行探测，命中项合并为一次披露（一个前言 + 编号修订项 + 「一次 patch 覆盖全部项」规则；排序项的「不增删块」约束只限本项，与其他项同出时一次性声明 `model_block_order` 不能与增删同用、其他项优先 replace/局部编辑），单闩 `postEmitAdvisoryDelivered` 按派发重置，每派发至多多付一轮 LLM，且不读写 `retriesUsed` / `rejectHintsUsed` / `emitFullDocFailStreak` / 空块断路器 / patch 偏好等硬拒账目（`BypassBudget` 保留）；顾问 patch 被拒时已接受文档原样出厂（Observe 的 Stop 臂 = typed 逃逸）。`answer_document_post_emit_advisory_census_test.go` 钉死：Observe 已接受文档分支只允许该臂与 Stop 返回（其余语句形 fail-loud）、表行数 == 闭集常量数且每种恰一行、evaluator 无 `*Hinted` 逐车道闩、闩只由 `postEmitAdvisorySignal`/`BuildInitialInstruction` 写。新增后 emit 车道 = 加一行，永不加臂。

**Shrinkage-salvage**：检测到 "iter 0 rich prose → iter 1 压缩 summary" 时，把 `findLastPreToolCallDraft(messages)` 选中的上一轮 draft verbatim 复制进 summary，UTF-8 边界 trim 到 cap，追加双语 caveat，log `[finalizer/shrinkage]`。由 `agent_finalizer_*` 控制（preserve_prior_prose / shrinkage_min_prose_len / shrinkage_ratio）。

**Citation Quote 截断**：`citation_quote_max_chars`（默认 500）UTF-8 边界静默截，file/line 始终保留。

**Current-status diagnostic verdict**：当前版本验证类诊断（历史观察 + 当前代码是否仍存在）必须输出 principal `decision` block，text 以 `still_present` / `fixed` / `not_enough_evidence` 开头。prompt 会给三车道指引，contract check 再用 typed enum 做硬校验；模型不能用"看起来可能已修复"这种非枚举结论绕过。

### 7.7 Summary 长度：block-kind-tiered cap

`emit_answer_document` 的 summary 长度由 `types.SummaryCapConfig` + `types.SummaryCapFor(blockKind, itemCount)` 决定。**默认 disabled**（`SummaryCapConfig.Enabled=false`）。`codrax.yaml :: summary_cap_enabled: true` 激活：

| principal block kind | 上限默认 | 用途 |
|---|---|---|
| summary (explanation) | 2500 | 多段 prose + 可选 Mermaid |
| decision | 800 | 1-3 句 lead-in + rationale |
| scalar | 500 | 单句 lead-in + 字面 |
| ordered_list (hop chain) | 1000 + 120·n（max 2500） | lead-in；随步数扩张 |
| ordered_list (enumeration) | 1000 + 100·n（max 2500） | lead-in；随 symbol 数扩张 |

字段全部 yaml 可调（`summary_cap_*`）。


---

## 8. 写模式 plan / apply / verify

### 8.1 触发条件与用户模式

> *写模式像带自动驾驶和硬边界的工具：REPL auto classifier 可以在结构化 `route=write` 时进入 Auto Pilot,但 apply 仍受 typed risk/approval/fingerprint/worktree gate 约束,merge 永远需要显式动作；`write_enabled: false` 是物理断电开关。*

写模式的入口由两个独立 gate 控制，缺一不可：

1. `codrax.yaml :: write_enabled` 未显式设为 false（默认 true;显式 false 是组织级 kill switch）
2. 写 workflow 入口成立：CLI `--mode=write`（默认 Auto Pilot apply；必要时用 `--write-phase=plan|verify` 选择高级内部阶段）、REPL `/mode write` / `/write <request>`，或 REPL auto mode 中结构化 TurnPolicy 输出 `route=write` 且通过置信度/未结算 plan/workflow gate

`Run()` 入口检查；任一不满足 → fail-loud。REPL auto `route=write` 进入 `ModeApply` Auto Pilot：controller 可自行探索、规划、低/中风险 apply、verify、失败后 replan；低置信 `route=write` 会降级为 repo 分析。分类器输出只能选择写 workflow 入口，不能跳过 risk、approval、fingerprint、worktree 边界或 merge consent。kill switch 留给需要全局禁写的部署。

用户模式是粘滞的：REPL `/mode auto|code|operation|data|write` 会影响后续 turns；`/code`、`/op`、`/data`、`/write` 是单次直达。内部 `PipelineMode` 仍只表示写阶段：`read`、`plan`、`apply`、`verify`。

```go
// internal/types/pipeline_mode.go
const (
    ModeRead   PipelineMode = "read"   // 默认
    ModePlan   PipelineMode = "plan"
    ModeApply  PipelineMode = "apply"
    ModeVerify PipelineMode = "verify"
)
```

`IsWrite()` 区分读 vs 写（空和 ModeRead 都算读）。ModePlan 虽不改主仓字节，但产出 ChangePlan 副作用，仍算写。

### 8.2 Per-mode 调度链

| Mode | 阶段链 | 退出条件 |
|---|---|---|
| ModePlan | analyze → write_analyze → write_controller loop (`explore_code` / `plan_batch` / terminal) | 显式审计/CLI planning lane；允许只读探索并生成当前 bounded batch 的 ChangePlan；不进入 apply mutation |
| ModeApply | analyze → write_analyze → write_controller loop (`explore_code` / `plan_batch` / `apply_plan` / `verify_batch` / `replan_batch` / `split_batch` / `append_batch` / terminal) | REPL write Auto Pilot 默认 lane；低/中风险自动推进，高风险停在 pending approval，critical/策略拒绝 block；成功后 run complete |
| ModeVerify | analyze → write_analyze → write_controller verify path | 验证指定 workflow run、active batch 或导入 plan seed；不绕过 durable run 和 risk/approval 记录 |

读模式（ModeRead）继续走 runTaskGraph，读行为不受写机械影响（`Mode=""` 与 `Mode=ModeRead` 产出等价 `BusContext` 输出，runReadSchedulerLoop 可为读特性演进但写机械在场与否不改变读行为）。写模式不再暴露 legacy/controller 选择面；`write_workflow_engine` 只兼容解析旧本地配置,不会改变调度器。analyzer 仍跑一次作分类器（保持 read mode L1 行为等价——写机械缺席时读行为不变，而非源码字节冻结）,随后 `write_analyzer` 产生 `WriteAnalysisIR` 并种入 durable `WriteWorkflowRun`。

controller 是唯一公开写模式调度器。它通过 typed `emit_write_workflow_decision` 在 `explore_code / plan_batch / apply_plan / verify_batch / append_batch / split_batch / replan_batch / ask_user / finish / block` 间推进；调度器只消费结构化 decision、ChangePlan、ChangeReport、approval record、permission decision 和 context pack,不解析模型散文。`--plan-file` 被导入为单 batch workflow seed,同样经过最终 apply-pre gate。run 持久化到 `.codrax/plans/workflows/`；调度器自动加载安全可继续的 active run 并恢复推进——但自动续跑受 WFID-1 仓库/任务身份门约束:run 信封在 seed 时铸入 `repo_identity`(canonical repo root / repo fingerprint / base HEAD SHA / base branch / goal hash,复用读侧 canonicaliser 与 fingerprint 源;goal hash 只对确定性的用户原始请求文本取哈希——Objective 去会话前缀,绝不哈希 LLM 生成的 Task.Summary,显示串 run.Goal 与身份哈希解耦),`types.MatchWriteWorkflowRepoIdentity` 是唯一判定点(store 侧 `FindActiveRunMatching` 与 `loadOrSeedWriteWorkflowRun` 共用),逐字段精确相等才自动续(fingerprint 匹配臂刻意投影掉 StatusHash:workflow store 本身写在 `<CWD>/.codrax` 下,脏树哈希会被工具自身扰动,硬门押其上会因噪声误拒;commit 移动由 BaseHeadSHA 与 fingerprint Head 臂捕获,完整 StatusHash 仍存档供审计);任一**同仓不匹配**(base HEAD/branch/fingerprint/goal,含无身份字段的 legacy 旧文件——其归属仓不可知)fail closed,提示显式 `/workflow resume <id>`;**canonical repo root 不同的 active run 是域外 run(GAP-EVAL-W1,2026-07-26):其 worktree/计划/refs 全在另一仓库下,与本仓新写天然不竞争,不阻塞——披露后原样保留并照常 fresh seed**(workflow store 锚在 `<CWD>/.codrax` 而 `--repo` 不改锚,一个工作目录合法驱动多仓)——显式 resume 在信封上盖一次性 `resume_authorization` token 并记录铸牌上下文的 canonical repo root(`resume_authorized_repo_root`),下一写轮仅在同一 canonical root 下才消费该 token 越过身份门一次并把身份重铸为当前上下文(显示 goal 同步刷新);跨上下文 token 在消费点判无效、清除持久化并照常 fail closed,且任何一次 write 轮 loadOrSeed 成功返回后(含 `--plan-file` 导入与 fresh seed 车道),本轮未被消费的其它 run 残留 token 一律清除持久化——"一次性"是字面语义:token 最多活到下一个 write 轮。不带 id 的裸 `/workflow resume` 按 ModTime 选中 run 后也先跑同一身份判定(该面投影掉 goal 臂——resume 时并无当前写目标),失配则不铸牌并打印失配判词;带 id 的显式形维持"明名即授权"。REPL 启动 banner/状态卡主动渲染 typed next action。长跑 eval/customer automation 也应从同一 durable workflow JSON 渲染 heartbeat(状态、active batch/slice、latest reason),原始 stdout 只保留为透明日志而不参与控制。terminal `status=complete` 只表示 controller 已收敛；本地验证结论必须读 run/batch 的 typed `completion.verdict`(`verified` / `unverified` / `accepted_failed`)和最近 verify attempt,不能从 result 文案或 progress 文本推断。Reasoning graph 的 replay/projector 层是 write final `reasoning_graph` / `graph_audit` 字段的内部权威生成层；外部 JSON 字段保留兼容,但不要在 orchestrator、REPL 或 eval 里重复手写 graph count/replay 逻辑。`/workflow show/list/clear` 是审计/清理入口,`/workflow resume` 只用于手动选择保存 run,不是正常续跑步骤。

控制器调度的几项结构性机制：

- **恢复预算与原子准入（HMC §292）**：只有通过宿主身份/显式恢复门的历史run，缺省批数上限才沿正常seed同一默认值补齐；已有正限（含1）保留。模型`workflow.max_batches`仅规划建议，不写持久执行上限。展示与准入共用`max(唯一非空批ID名册数, 历史已用下限)`，历史计数较高时单独披露，名册裁剪不退款。新批ID在reducer变更前检查，已有ID的合法重试/重规划不另占槽；typed拒绝不安装candidate、不切active或清旧handoff，不留下未执行verifying批。普通决策与累计审查补证共用准入；调度器只在原run记录诚实blocked，不削弱来源、只读登记或完成证明门。独立无预算reducer调用仍保原无上限兼容，不从模型提案生成限额。
- **Action enum 按 mode 投影**：`EmitWriteWorkflowDecision.ParametersFor(ctx)` 经 `WorkflowActionsForMode` 投影 schema——ModePlan 下 `apply_plan` / `verify_batch` 在模型看到 schema 之前就被移除；emit 时 typed 拒绝（`workflow_action_not_in_mode` repair）与调度器 guard 是第二、三层,三层读同一动作集来源。
- **Canonical attempt state**：controller prompt 的 batch 行经 `DeriveBatchAttemptState` 渲染单一 phase——`ready_to_plan` + 最近 post-apply verify attempt failed 推导为 `needs_replan` + typed cause,状态与事件（`last_event`）不再同时呈现两种解读。
- **Active plan lineage invariant**：`ValidateWorkflowRunState` 把 `batch.PlanID` 解释为当前 active/latest plan。最新 active plan attempt 之前的 apply/verify attempts 是历史审计事件,可以引用旧 plan id；最新 active plan attempt 之后的 plan/apply/verify attempts 仍必须匹配当前 plan id。这样 replan 历史不会污染当前状态,但错谱系的当前执行仍会报警。
- **Finish 硬门 + typed escape（§1.6）**：任一未完成 batch 的最近 post-apply verify attempt 为 failed 时 `finish` 被拒（scheduler 与 `ApplyWorkflowDecisionToRun` 双层评估）；模型可声明 schema 枚举字段 `finish_disposition=accept_unverified` 接受残余失败,run 以 typed caveat 完成。所有完成路径都会写 `WriteWorkflowCompletion`：真实通过为 `verified`,runner/parser/no-tests 等本地环境或测试面不可用为 `unverified`,显式接受失败为 `accepted_failed`。
- **VerifyFailureHandoff**：verify 失败将 typed 载体（失败 assertion / build error / ExecutedCommands / blob+diff 工件引用 / 下一个未执行 surface 候选）写入 Mutable,**有意在 `prepareControllerPlanningState` 重置中存活**；planner 的 replan prompt 以 "Latest verification failure (authoritative)" 开篇。replan 轮未产出 ChangePlan 且 handoff 在场时,授予恰一次带 typed 引用的 re-dispatch（条件只读 typed 状态,不匹配错误文本）。
- **失败证据持久化**：verify 失败分支在任何清理之前落盘 report JSON（`GeneratedAt` 落盘时回填）+ apply checkpoint commit 的补丁 `<stem>.attempt-N.diff`,diff 引用挂到 batch verify attempt 的 `ArtifactRef`；worktree 无条件清理语义（L5）不变。
- **Python 探针的证明粒度**：内联探针的进程通过与目标执行、逐合同断言是三个不同事实。Python 执行器在终态 invocation 内写入版本化 `target_execution` 观测：以当前实际提交及完整源文件、PatchEffect 精确新增行、AST 代码主体和真实运行事件绑定目标；导入不代替改动函数调用，创建协程不代替等待执行。该观测最多授予目标执行能力，不把 `contract_refs` / `placement_refs` 声明升级为行为断言；已有原生项目断言和 `file_layout` 源文本观察通道保持。旧报告及不完整/不支持的观测保留原始进程事实，在共享只读投影中撤回过强标签；项目测试继续、证明账本、控制器覆盖和 no-change 资格消费相同边界，不修改模型结论。逐合同 Python 探针收据及其它语言的同层能力仍为独立待办。
- **累计 PatchReview 完成门**：post-apply PatchReview 仍审每个 apply commit；此外 verify 通过且 batch 即将完成时,controller 会从首个 applied checkpoint 的 parent 到 worktree `HEAD` 捕获累计 actual diff,构造 synthetic cumulative `ChangePlan/PatchEffect/ImpactAnalysis/PatchReview`,再把当前 typed report 的 coverage 投影上去。若 source diff 的 changed-symbol / contract proof 仍未覆盖（例如 `verification_probe_module_not_found`）,不会把后续 test-only followup 的绿色 report 当成 source patch 证明；controller 自动追加一个 bounded proof/impact follow-up batch,并把 cumulative review 作为 P2 context pack 交给 planner。该门只读 git refs、PatchEffect、ImpactAnalysis、PatchReview、ChangeReport/VerificationConfidence typed 字段,不解析用户 prose、模型 rationale、stdout `<think>` 或 issue 关键字。
- **累计证明的处理依赖**：`BuildVerificationProofLedger` 先按 controller 绑定的来源计划与精确路径补齐累计覆盖，再判定当前非权威探针失败是否仅作参考。后者要求同一报告中的精确继续执行凭证、实际通过断言及全部证明义务闭合；只改变该失败命令在账本中的参考地位，不改原报告或抹去失败记录。历史真实失败仍需原有精确重跑凭证，未闭行为要求、项目失败和弱证明状态保持；最终报告与控制器复用这一个账本投影，不重复解释错误文本。
- **义务诊断随状态同步（B1678）**：既有累计证明使缺失的行为合同/变更符号义务转为已覆盖时，该义务的原因和说明同步描述精确引用已获累计证明，不残留“缺少观测”。这只是投影项诊断更新，不改变覆盖判据、来源计划、证据资格、原始观测或终验；不扫描自由文本，也不迁移已持久化的历史报告。
- **未知执行能力的说明边界（B1678）**：controller 初始上下文与已选补证批次的 planner 指引共用中性说明。`source_static/syntax_only` 只证明源码形态，`unknown` 不能确定检查实际触及什么；它们本身均不证明目标执行或行为，但未知也不证明“仅静态”或“从未执行”。这一说明不改变既有补证选择、原因码、成功条件、证明资格或完成状态，不增模型必填字段。
- **Approval 风险分解（§1.5 落地）**：`WriteAnalysisIR` 的三个风险布尔是 LLM 分类（噪声信号）,降级为 advisory Medium（reason code 区分 corroborated / uncorroborated,auto_safe 下可自动执行）；`WriteAnalysisIR.Request.Risk.Overall=high` 是 typed 任务级风险 verdict,必须保持为 hard High 并触发人工审批。硬 High 还来自精确 typed 信号：plan 自身 hunk（unified-diff '-' 行逐行推进解析）与 structured edit 范围对仓库图导出符号**声明行**（`repomap.NewDeclSpanSource`,只取 Symbol.Line,body 不算,parse tier 3/4 报 ok=false）的交集 `public_decl_line_changed`,以及路径策略（build manifest / secrets / CI / hooks / **新增 persistence schema-migration 类**）。REPL `/approve` 对同 fingerprint 的 plan 执行 stricter-wins：plan 时记录的 manual 要求不会因 REPL 侧无图重算而静默降为 auto。
- **Structured edit 加固**：replace/delete 省略 `end_line` 默认 `start_line`；`old_text` 失配错误回显当前字节（有界）+ 重读指引；匹配唯一的字节级容差是末尾换行。`insert_at_eof` 对 Python 缩进内容默认拒绝，但当当前文件最后一个顶层语句是 `class ...:` 且插入首个非空行是 4 空格缩进的类成员（`def` / `async def` / decorator）时允许，用于无行号算术地追加 final-class 方法；随后仍走 `py_compile` 和 PatchReview。validator 与 apply 侧 recompile 共用同一 seam。
- **Micro-scope 短路径**：analyzer 分类 `scope=micro` 且带 typed scope anchors 时,seed batch 直接 `ready_to_plan`（跳过默认探索轮）。同一 controller DAG、同一 action schema——`explore_code` 仍在动作集中,controller 可自行选择回到探索；只有 typed 起始状态不同。

内联探测的包装实现不得占用模型代码的普通名字：JavaScript 将包装变量和其使用的内建引用放在私有闭包，仍以原脚本语义执行；Ruby 将包装变量和结果写入器放在私有闭包，模型代码仍使用 `TOPLEVEL_BINDING`；Python 原有独立 namespace 保持。隔离不改探测源码、cwd、模块加载、argv、真实退出/异常分类或证明规则，也不要求模型避开常用变量名。这不是任意全局对象修改的安全沙箱；TypeScript 加载能力、异步完成协议、原生执行及逐合同断言权限仍是独立能力。

Java 完整探测程序不要求使用内部固定类名。语法预检与运行共用源单元准备：由已有语法树读取顶层类型、包名及唯一直接 `main` 入口，完整源保留工具归一化后的原字节，临时文件名遵守公开类型名，启动类带原包名；语句片段保留原包装入口。注释/字符串中的类名不选择入口，非法或错位 import 不由系统修正，多入口不猜选。语法树只参与源单元搬运，不替代 `javac` 的编译判断，不增加发射阶段语法硬门；运行前仍保编译、执行两份真实收据。嵌套/继承入口与更新语言模式未在本片宣称支持，未找到明确入口时不能把仅编译成功计为探测运行成功。

失败探测的原始输出与验证结论分开保存：每次实际执行按当前计划、探测定义和完整执行收据绑定有界摘录及完整日志引用，短输出也持久化。部分诊断只在报告收尾时产生，输出先留于该次工具调用的临时载体，待既有诊断生成后再附入 `ProbeExecutionObservations`；不提前增发诊断、不改变分类、继续运行决策或 `Passed`/证明权限。四条项目检查回退入口与独立 planner dry-run 共用供给路径；当前报告、原子上下文、失败交接、最终报告及系统验证卡保留这些非权威观察，当前空报告不可复活旧记录。模型收到的摘录有独立字节预算与日志回读入口，原始错误文本只作为数据，不形成指令或模型必填字段；中文验证卡使用可读标签，不改模型正文。日志写入失败明确保留空引用，不能改变检查结果。

可选证明后续的子阶段状态不能覆盖整次交付：controller 的规划调用栈以当前 Mutable、run、batch 精确绑定。在上游有已完成且真实已应用的计划、当前可选后续尚无 apply/失败 verify/失败交接的情况下，规划未产生新方案仍返回原错误，但不写入面向首次规划的全任务通用建议。已有模型正文与验证卡保持，既有终态发布器追加真实的未完全验证状态；作用域退出即恢复，不持久化、不改变工作流判定或源代码，也不靠识别旧正文进行修正。

修复教学同样受当前计划形态约束：full/skeleton 已构造的旧 `proof_probe_only` sentinel 共用专用软指引，保持 `changes: []`，只更正所需的兼容探测，不推荐本计划禁止的文件修改或 `project_test_observations`。普通 source/test 编辑计划仍保留原生项目断言通道；always-on 行为合同教学将编辑建议限定为当前 typed 权限允许的情形。两类计划使用同一个语言兼容性判定，只有修复说明不同；声明、执行与逐合同断言不混同，无法验证时由既有 controller 保留边界，不新增任意空计划通行证或模型 JSON 必填项。另行授权的只读原生登记使用下述专用指引，不复用旧探测 sentinel 的修复建议。

普通 source/test 计划的断言登记与文件修改分开：共享 `NativeProjectTestObservationBindingTeaching` 优先指向已检查的既存原生断言。未改测试可仅作为 `project_test_observations[].test_path` 输入，不必塞进 `changes[]`；只有缺少所需断言且修改已授权时才新增/修改测试。测试路径、suite、assertion 与 contract refs 仍由模型基于实际测试选择，系统不从旧报告补签映射；执行成功且逐断言精确匹配才授予证明，aggregate PASS、skip、错误标识均不升级。旧 `proof_probe_only` 无源码补证形态仍禁止这一登记；控制器授权的 `native_test_registration` 是独立只读形态，不放宽旧合同。

**只读原生测试登记**：当前仅支持唯一仍有效的源码交付、已有完整行为合同及既存 Python unittest。控制器派发前冻结真实仓库、run/batch、原交付及当前分析/合同代次，私有授权只在本次规划派发有效。两个 emit 入口共用原子登记；模型沿用既有 `project_test_observations`，不能填写授权或执行收据，不能新增修改、探测、合同或退休旧合同。登记测试与原要求执行测试的并集必须具有当前字节摘要及真实模型投递凭证：完整同版本读取、裁剪后的实际消息、成功模型请求三者一致才确认；同响应 read+emit、未投递/失败请求、缺页、跨派发/恢复的旧读取不授予登记权限。unittest 的 suite 使用执行结果括号内完整 `module.Class`，不是裸类名；系统不按名字猜断言映射，也不伪造用户执行要求。

持久化登记摘要绑定完整原分析、合同、测试版本和声明，运行账本另存 plan/digest；私有授权不持久化。恢复时从原源码产物重建交付、核对独立账本与当前状态后才进入 verify-only，每次必须新执行，不能跳过、复用旧报告或进入 coder/apply。原生执行前后核对源提交、补丁、测试字节及登记身份；成功、失败相关性、合同有效覆盖和累计消费统一要求本次唯一 invocation 的匹配收据。剥离登记标识、旧 aggregate PASS、旧 satisfied 或同名旧断言均不补签。最终报告保留原源码交付归属，新登记的验证目标不算修改文件；多来源及其他原生框架登记仍未开放。

新进程恢复只在当前没有分析 IR 时采用持久化计划的原分析；新请求已带 IR 时不覆盖，合同变化仍由身份检查拒绝。已保存的 planned 只读补证批次按既有 typed 形态恢复 verify-only/verifying，修复“已保存计划、尚未保存转态”崩溃窗口，不授 coder/apply 权限。已验证形态的 native registration / probe-only 计划，其 retained TargetPaths 是验证目标，不重新承担修改源码的 owner-localization 义务；目标和原交付账目不删，普通/坏摘要/非法状态/带修改的计划不享受此区分。新测试与逐合同凭证仍必须满足；补证 verified 不能补造来源批次缺失的终态验证凭证。

来源批必须由实际 controller verify 产生自己的终态凭证，再由 typed 缺证状态派生只读登记。当前来源报告若有唯一合格的既存 unittest 身份，旧“没有测试声明就不能补证”的规划判断可识别这一登记能力；它只允许进入规划，不补签行为合同或执行权限。workflow 启动时在恢复/审批的延迟路径解析前保存用户实际导入镜像，内部生成的输出路径也不自动成为下一次 Run 的输入；明确 SetPlanPath 仍可重新指定同一路径。两处快照写入口在不同计划替换镜像前保留旧身份：通常为同目录 ID 文件，物理碰撞时使用 retained-plans/ID.json，保留失败拒绝覆盖。恢复及最终证明汇总只加载精确 ID，不把镜像的新计划当作历史原件，也不改变原交付/合同/文件版本验证。

原生测试结果与执行命令通过工具产生的 `invocation_id` 关联：普通原生命令、pytest 文本重跑、Java 编译和各 main 执行各有独立标识，只在本次叶子解析结果绑定，合并及 JSON 往返不重贴。PTO 正负匹配和既有测试执行收据共用唯一同 ID 索引，不能借同候选另一条命令的退出状态或断言摘要；混合报告中缺 ID 或错边不得回退，唯一同 ID 的合格边仍可关联，重复 ID 仅拒该 ID。全旧报告保留兼容，不自动升级历史记录。该标识仅表示执行归属，不代替产物新鲜度、真实断言范围、源文件执行、当前交付指纹或只读补绑定授权；原有测试框架支持边界及逐合同证明门均保持。

验证卡与持久化完成进展共用 `VerificationResultSummary`：统计的是报告结果行，不是独立测试、方法或subtest数量；通过、失败、非断言观察分开，原全部通过卡片字节保持。当前post-apply报告随精确plan/attempt/report绑定展示快照，完成说明只读各批最新匹配快照，缺失或错配为未知，不借历史成功补零。模型的完成理由单独保留为advisory审计，默认REPL恢复展示不将其当验证事实重播。快照及报告摘要仅用于展示与审计，不能授予完成/风险/证明权限；这些门仍读原typed状态与凭证。

普通 planner 的 handoff / structured-emit-repair / verify-failure-repair 读取预算分开计量：成功读取仍逐调用消耗原限额，失败按本轮 `CurrentToolResults` 中是否存在已登记读取工具的失败计一次，连续两次失败观察批耗尽对应失败预算。同一并行批的调用均在收到反馈前选定，不能因两个同批失败而剥夺一次纠正机会。混合批同时记录成功次数与一次失败轮，空批、未知工具名及散文不计数。source-free proof-followup 保持原来的逐 `read_file` 调用成功/失败计费，发射拒绝不重置其预算；所有执行/源码权限、soft/hard cap和三次结构化拒绝rollover不变。

### 8.3 write_analyzer — 写模式专属请求分类

读模式 analyzer 跑完后，写模式额外跑一次独立 `write_analyzer` 阶段，用 `emit_write_analysis` 写 `WriteAnalysisIR`：

- `Kind`：feature / bugfix / refactor / test / docs / config / misc（任务类型）
- `Scope`：micro / package / cross / project
- `RiskFlags`：`affects_public_api` / `changes_persistence` / `changes_build_system` + `overall`
- `ExpectedOutcomes`：自然语言期望，仅作软指导和 fallback contract 来源
- `BehaviorContracts`：typed atoms，字段包括 `kind`、`operator`、`polarity`、`subject`、`expected`、`required`、`evidence_ref`
- `PhaseProposal`（可选）：多阶段拆分提议（split=`single` 或 `sequential` + 阶段列表）

`write_analyzer` 是轻量 enrichment stage，不是重型代码探索 lane。若它成功调用 `emit_write_analysis` 但 schema/validator 拒绝，编排器会带 rejection hint 再给一次修正机会；若整轮没有调用 `emit_write_analysis`，编排器立即从 typed read `AnalysisIR` 投影保守 fallback `WriteAnalysisIR` 并继续 controller，不再盲目重跑同一轮分类。fallback 会保留原始用户请求、read analyzer 的 RequiredFiles/RequiredFileHints 作为 scope anchors，并加入 P0 `preserve_user_request` constraint，避免 planner 继承读模式的诊断叙事而丢掉写任务边界。

契约代次与退役(§40.23/§40.24/§40.46):verify 失败后的 replan 不再"只要有 handoff 就退役全部软契约"。`ProjectWriteBehaviorContractGeneration(base, prior, handoff, acceptance_tests, superseded_contract_refs)`(`internal/types/write_behavior_contract_resolution.go`)是分析快照 → 当前代次的**唯一投影**,types 之外一律经 `MutableState.ProjectBehaviorContractGeneration` 进入(由状态供给 `prior` = 本 run 的退役账本;writeflow 的 IR 播种是唯一的第 0 代纯函数调用):硬契约/带 evidence_ref 的软契约/observed 永远保留;两代 fallback 行由本计划 acceptance_tests 重铸(reason `fallback_generation_rebase`,退役 id 预留不复铸);无 evidence 的软契约只在 `FailureKindReplanActions[kind].ContractRetirement == relevance_subset`(仅 `tests_failed`)且 `VerifyFailureHandoff.ContractRelevance`(调度器在失败计划仍在 Mutable 时用 `BuildVerifyFailureContractRelevance(report, plan)` 计算:失败 `verification_probe/*` 行按 probe.ID 联 contract_refs/placement_refs;失败 assertion 行按 assertion_id + 边界限定 suite 联 project_test_observations)命中该 id 时退役,或由 planner 在 `superseded_contract_refs[]` 显式声明——接受集 == 退役集,同一谓词 `PlannerSupersedableWriteBehaviorContract`(fallback / planning-only / 无 evidence 软行可声明;硬/grounded/observed/未知 → 精确拒),接受即铸 `planner_supersession` tombstone;其余软契约原样保留。**退役在一个 run 内单调**:`MutableState` 持有按 id 键控、只增不减的退役账本(`WriteBehaviorContractTombstoneLedger`),每个代次铸出的 tombstone 并入账本,handoff 被替换、planning 状态重置、handoff 清空(verify 转绿/切 batch)都不会让已退役 id 复活;账本随 `ChangePlan.SupersededBehaviorContracts[]`(每份计划携带其发射时刻的账本)与 `WriteWorkflowRun.behavior_contract_tombstones`(每次持久化)跨进程,安装计划/run 时并回;**唯一复活车道**是新的分析 IR(`emit_write_analysis` 重置账本,即新请求)。退役写入 `ChangePlan.SupersededBehaviorContracts[]`(id/reason/evidence_refs `probe:<id>`|`assertion:<suite>::<id>`|`plan:<id>`/失败计划与尝试序号/failure_kind),`SupersededBehaviorContractIDs` 仅为派生投影;`attachWriteBehaviorContracts` 是唯一写者。所有 contract_refs/placement_refs/project_test_observations 门、planner/controller 框架渲染、累计验证域遮蔽、context pack 视图(`MutableState.WriteContextPack()` 经同一投影把已退役的 `behavior_contract` 项改渲染为 `behavior_contract_retired`,首轮 replan 亦然)都同源解析(三态 active|retired|unknown),退役 id 报"retired after verification attempt N of plan P failed (<kind>): <evidence>"而非 unknown;census `internal/tool/behavior_contract_id_resolution_census_test.go`(go/ast 数据流污点:别名/range/跨包实参传递;internal/ 与 cmd/ 下除 types 外全部包)。

Behavior contracts 是写模式的硬覆盖信号。`operator` 是 schema enum（如 `raises` / `not_raises` / `equals` / `not_equals` / `contains` / `not_contains` / `exists` / `not_exists` / `returns` / `satisfies`），未知值在 `emit_write_analysis` 阶段 fail-loud 并返回可修正 enum 列表，不能静默降级为散文。`polarity=expected|forbidden` 表示修复后必须满足/避免的目标；`polarity=observed` 表示前序现象、traceback 或探索证据，只进入 handoff，不作为 P0 completion target，也不要求 verification probe 覆盖。硬门只读这些 typed enum 和 id 引用，不从用户关键词、SWE-bench id、模型 summary/rationale、日志或 `<think>` 推断语义。

产品主路径不再让用户手工调度线性 plan→apply→verify。`WriteAnalysisIR` 会 seed durable `WriteWorkflowRun`,由 controller 按当前 batch typed state 动态选择探索、规划、应用、验证、replan、split 或 finish。当前实现不再安装 `BuildWriteTaskGraph` 或进入旧线性执行器；`AnalysisIR.TaskGraph` 在写模式只保留 analyzer 分类上下文,不可作为写执行图消费。后续功能应优先扩展 controller action/attempt/context 体系,而不是增加新的用户命令步骤或恢复线性写 DAG。

### 8.4 Planner Agent

|||
|---|---|
| 工具 | read_file / grep / list_files / repo_map / run_tests(dry_run=true) / emit_change_plan / emit_plan_skeleton / emit_plan_change |
| Soft cap | per-dispatch 自适应——`agent_subtopic_planner_extra` × N + `agent_planner_complexity_extra` × complexity，硬顶 `agent_planner_scaled_iter_max=20` |
| Hard cap | soft + recovery slack（默认 3） |
| 冷启动 | 没分析器 IR 时回落 `agent_planner_soft_iter_cap=6` / hard 9 |

planner 在 `BuildInitialInstruction` 消费一次 `Mutable.PlanningHint()`（verify→plan retry loop 注入），并接 6 个可选 prompt section：task framing（IR shape）/ 相关文件清单（top 12 by structural+keyword rank）/ 测试面（manifest / test dir / runner）/ plan-stage probe 结果 / 迭代历史（prior attempts + failures verbatim）/ active pitfalls（来自 failure-taxonomy store）。当 controller/explorer 已经留下 typed `WriteExplorationHandoff` 或 `WriteContextPack` 时,planner 进入 handoff synthesis:按目标文件、evidence refs、context-pack items 的结构化数量获得一个 4-8 次普通读工具预算;预算耗尽后 `ToolSchemaFilter` 将本轮工具面收窄到 `emit_change_plan` / `emit_plan_skeleton` / `emit_plan_change` / `run_tests(dry_run=true)`。如果结构化 emit 工具被 schema 或 patch builder 拒绝,精确读工具重新打开用于修复当前字节。这条收束只读 typed artifacts 和工具调用计数,不解析用户关键词、模型 rationale、summary、日志或 `<think>`。

planner 是单 emit ReAct loop——目标调一次 emit_change_plan / emit_plan_skeleton / emit_plan_change 完成。`emit_plan_change` 是流式多轮路径——大 plan 分多次 patch 进 Mutable.ChangePlan 直到完整。

结构编辑教学的范围约束与重试同源：`types.StructuredEditPythonScopeTeaching` 被 planner skill、两个 plan schema 和 Python EOF 修复提示共同消费。Python 缩进块可用 `kind=patch` 的行范围替换或精确锚定插入，不因缩进建议整文件覆盖；已有文件的 micro 修改保持 patch，较大范围且确实重写大部分文件时才建议 modify。这是教学而非新的准入规则，原 create/delete/rename 及 scope 校验不变。共享提示完整落在既有 480 字节修复预算内；单发与分阶段真实 repair 的归一化/JSON 往返保留完整提示及其它已填槽，不通过增加预算维持关键约束。

### 8.5 emit_change_plan 校验链

emit_change_plan 跑多步 pre-flight gate（任一失败 reject 全部并 re-prime schema reminder）：

1. 路径归一（`./` strip，必须 relative）
2. Kind sanity（create / modify / delete / patch / rename）
3. 一文件一变更（同 path 不能有两个 entry）
4. TargetPaths 去重（保序，第一次出现胜出）
5. DependsOn 校验（每个引用必须命名兄弟 path；DFS 拒环）
6. 文件路径状态（repo-relative `path/new_path` 经 worktree boundary 解析；create 必须指向不存在路径；modify / patch / rename source 必须指向已存在普通文件；delete 缺失幂等但目录删除拒绝；rename destination 必须不存在）
7. Rename 目标（new_path 不能与现有冲突）
8. **Deps-closure**（Go imports vs go.mod；同 plan go.mod modify 也算）
9. **Wiring-closure**（`internal/{mcp,skill,tool,agent}/*.go` 创建必须搭配 wiring 文件 modify）
10. **Summary-fidelity**（summary 提到的路径 / 包名必须实际出现在 changes[] / imports）
11. **Dry-build**（多语言 fan-out：Go `go vet` / Python `py_compile` / Node `node --check` / Ruby `ruby -c`，hardlink overlay 后跑）
12. **单文件静态检查**（kind=create 限定，注册表覆盖 10 语言：Go gofmt / C gcc -Werror / C++ g++ -Werror / Python ruff / JS node --check / TS tsc --noEmit / Ruby ruby -wc / Rust rustc --emit=metadata / Java javac -Xlint / Swift swift -frontend）
13. **项目级静态检查**（kind=create + 项目根 manifest 命中：ArkTS hvigor lint when oh-package.json5 / Cangjie cjpm check when cjpm.toml）
14. **Unified-diff 预检**（kind=patch，跑 `git apply --check --recount`，失败回退 `patch -p1 --dry-run`）
15. **Structured edit old_text 重定位**（kind=patch + edits[]：声明行号不匹配时,仅当 `old_text` 在当前文件按行精确且唯一匹配才自动重定位；找不到或多处匹配继续 reject）
16. **AcceptanceTests** 列举（自然语言准则，verifier prompt 可见）
17. **流式截断检测**（PartialChangePlan 在 loop boundary 还有 missing body → 反馈再 emit）
18. **Fingerprint 稳定**（plan ID 格式 `plan-<unix-nano>-<pid>`）

dry-build / 静态检查在工具链缺失时优雅降级（log + skip），其他验证硬性。静态检查总开关 `pipeline_lint_enabled`（默认 true）。启动期一行 banner 打印单文件 + 项目级覆盖。

### 8.6 Coder Agent

|||
|---|---|
| 工具 | read_file / apply_patch / exec_command |
| ShouldStop | `WriteClosure.AppliedSet ⊇ ChangePlan.TargetPaths` |
| iteration cap | `len(TargetPaths) + agent_coder_soft_iter_slack`（默认 3）+ `agent_coder_hard_iter_recovery`（默认 3） |

coder 是 "dumb marshaller"：每次 apply_patch 工具的 schema 仅 `{path, kind}`，`DisallowUnknownFields` 拒绝任何内容字段。`Execute` 从 `Mutable.ChangePlan().Changes[i]` 直接取 `NewContent` / `Patch`，**LLM 物理上无法转抄错内容**。

四种 kind：
- `create` — `os.Stat` 必须不存在 → `os.WriteFile(unit.NewContent)`
- `modify` — 必须存在 → `os.WriteFile(unit.NewContent)`
- `delete` — 缺失幂等 + warning
- `patch` — pipe `unit.Patch` 到 `runUnifiedDiff`
- `rename` — 移动文件并把新旧两路径都标 applied

每次 Execute 前强 W1 / W1b 检查（详见 §8.8）。

### 8.7 Verifier Agent

|||
|---|---|
| 工具 | read_file / run_tests / emit_test_results（可选） / exec_command |
| 输出 | `Mutable.ChangeReport` |

`BuildInitialInstruction` 总是发射 `## Verify phase` 阶段定向指令（即使 plan 无 AcceptanceTests 也不返回空串，避免 LLM 落到 system prompt 之外的次级信号）。`run_tests` 同步 install ChangeReport；`emit_test_results` 是可选 LLM narrative。**权威 pass/fail verdict 来自 parser**，LLM narrative 不能覆盖 `Passed` 字段。

`emit_test_results` 携带可选的三组 assertion 分类——`regression_assertions` / `preexisting_assertions` / `fixed_assertions`——区分"本 plan 引入的回归"vs"plan 之前就有的失败"，让 `CritNoRegression` 的判定能区分新旧问题。

**LLM-driven runner 选择**（首选）：verifier agent 看 worktree 后调 `run_tests` 时带 `runner=<choice>` + 可选 `working_dir`，系统验证 runner ∈ allowedRunners 白名单 + working_dir 在 worktree 内（`resolveLLMRunnerChoice`）。不传 runner 时回退 manifest 自动探测（`detectRunnerPlans`）；裸目录会失败。

**Scoped reverify inheritance**：StageVerify 下若存在同 batch `VerifyFailureHandoff`,且本次 `run_tests` 调用未显式传 `suite`,executor 会从 typed `ExecutedCommands` 继承 runner/framework/cwd。suite 继承优先使用唯一且可复用的 `FailingTests[].Suite`;当失败用例分散在同一个上一轮命令级 selector 下时,回退继承 `ExecutedCommand.Suite`,避免空 suite 被当成"跑全量"。多个不同执行谱系、显式 suite、非 verify 阶段、planner dry-run probe 都不会触发继承；显式 `runner` / `framework` / `working_dir` 结构化参数可以消歧。该规则不解析命令字符串、runner stdout、模型 prose、issue 文本或 `<think>`。

**Typed TestSurface**：`BuildTestSurface` 复用既有探测器（`detectRunnerPlanCandidates`——同 root 的全清单,不做执行路径的 one-runner-per-root 折叠——加 `runnerHasNoTestWork` / `detectMakeTestTargetFound` / `detectNativeBuildDir`）产出 typed 候选清单,排序规则为"**可运行测试工作支配 manifest 优先级**"：带 check/test 目标的 Makefile 排在零测试工作的 `pom.xml` 之前。verifier prompt 渲染该清单（typed 事实,soft 引导）。`ChangePlan` 中直接触达的测试文件（`TargetPaths` / `AppliedPaths` / `Changes[].Path`,由 `types.LooksLikeTestFilePath` 判定）会先投影为 `direct_plan_test_path` 的 typed `test_surface` target,再复用既有 runner-plan 适配器转成各语言选择器（Django/pytest/unittest、Go package、Node/Ruby path、Java/Kotlin class、Rust integration selector、Swift filter 等）,避免默认空 suite 扩成全量项目测试。`run_tests` 内置 typed 死端逃逸：模型选择执行后落得零测试结果（NoTestsRunners）或 runner 二进制缺失,且 surface 还有未执行的 HasTestSignal 候选时,确定性追加执行最高位候选（每次 Execute 至多一次）。每条 ChangeReport 携带 `ExecutedCommands`（命令/cwd/exit/来源/结局 typed 行）与内嵌 `TestSurface`,dry-run probe 通道同样受益。

**明确要求执行既有测试**：`WriteAnalysisIR.Request.Constraints` 可携带 `kind=run_existing_test`，`target` 为本轮已成功读取的单个仓内普通文件，最多32项。该要求从计划固定保存的IR读取，独立于 `preserve_regression_test` 的字节保护、测试文件命名启发式和行为合同证明；普通probe通过不能替代它。当前强执行凭证仅支持已发现的 Python unittest 候选及精确文件选择器：工具自有观察器保留 unittest 加载、结果与退出语义，独立临时产物记录实际测试方法/模块物理文件、当前文件SHA和断言结果；前后核对执行树HEAD、已应用补丁及已提交文件字节。其他协议、缺候选、转派其它文件、全skip或零断言保持未验证，不把读文件或目录内其它测试通过当成执行证明。

`ChangeReport.existing_test_executions` 是可选工具拥有字段，最多64条、每次最多512条断言摘要，绑定计划、当前交付、补丁指纹、候选、精确选择器、命令索引/摘要与目标文件SHA。消费时重新计算独立执行状态，过期或缺失凭证不能继承历史“已满足”；它不自动生成行为合同证明。部分跳过与真实失败保留原记录，未验证可沿原有透明 `unverified` 交付通道结束，但不能成为 `verified` 或成功测试结果。没有新执行工具或模型可填的结果入口。

**验证报告原件与当前视图**：`internal/reportartifact` 将完整报告以 `<bounded-plan-stem>.<full-payload-sha256>.report.json` 不可变发布；同字节重存不更换文件代次，不同内容保留旧件。已有 workflow attempt 保存确切原件引用及 canonical 报告摘要，batch `VerifyRef` 选择当前版本；旧 `<plan>.report.json` 仍是完整 JSON 兼容视图，不作历史替代。恢复、历史证明和最终说明按引用、完整字节摘要、PlanID 与可用 canonical 摘要核对，缺失或错代明确不可用，不按同 PlanID、mtime 或路径猜最新成功。文件字节摘要、canonical 展示摘要与当前执行授权是三个独立域；留存不产生执行、合同证明或终态。报告原件与 Trace 原生结果共用 `internal/immutablefile` 的 no-replace 发布与稳定全文读取，当前兼容视图只从已验证原件独立原子发布。旧无摘要报告只供显式当前身份导航，不能伪作历史证据；旧件已覆盖时无法凭摘要还原全文。

**补证计划与源码交付分离**：控制器将仍有效应用谱系中的原计划 ID、应用提交和完整补丁记录，深复制到 `CumulativeVerificationScope.applied_sources`，不把原补丁归属改写成当前补证计划，不复制任何旧执行结果。`ResolveVerificationDelivery` 只允许严格持久化的无源码变更补证计划消费唯一且完整的原交付；多来源、冲突、回滚或缺失保持未验证。原生 unittest 与 Python 目标执行共享调用期身份绑定，执行前后重新核对真实提交、差异及文件字节，并分别记录本次 `plan_id` 与原交付 `source_plan_id`；旧无来源字段收据只兼容自身交付，不得用于补证借用。验证流程也会填写 `AppliedAt`，它不是源码应用凭证。快照仅控制器拥有，不扩模型 JSON、应用权限或旧计划指纹；只读原生登记的独立授权与摘要见上文，不由此快照直接授予。原生执行成功不能代替逐合同验证。

验证原因展示消费最终有效报告：`verification_incomplete` 表示必要执行或证明尚未齐全，不等于缺少运行器/依赖；保留已通过的局部检查，并提示在当前授权范围内补证。`run_tests` 摘要的原因取最终 `FailureReasonCode`，为空则省略，不固定写成修改路径未覆盖，也不从说明文字猜原因。真实运行环境失败、无测试和未尝试候选的原分支不变；展示修复不授予执行凭证、不改变验证结论。

**分析提交修复预算**：写分析仍为4次正常轻预读、最多6轮（更低显式配置仍优先）。结构化提交失败后，最多额外开放一个仅 `read_file` 和提交工具的修复回合，沿用既有整批读取语义；失败读取或未使用该回合都不续额度。同批尚不可用的读取不消耗下一回合。schema与skill均要求一次成功提交，拒绝可在预算内修复重发；容量32不是承诺单轮可读取32个文件。不分析错误文案、用户关键词或模型散文，也不允许移除真实要求以绕过拒绝。

**pytest 报告归属**：实际执行时为每个调用/选择器分配独立的 `.codrax/tmp/pytest-invocation-*` 私有目录，纯命令预览不分配产物；旧固定报告不读、不覆盖、不清理。读取前后检查准备时的目录身份与普通文件快照，单次读取上限64MiB，同一字节用于解析和摘要；清理仅针对成功解析且仍未变动的准确文件与空目录。此为稳定路径替换防护，不是对恶意并发子进程的原子文件系统沙箱。当前非零命令不能被绿色JSON覆盖，保留真实断言行并报告验证未完成；精确匹配的零测试2/4/5协议仍通过NoTestsRunners披露而不授断言证明。缺少可用当前JSON仍沿原有真实文本重执行路径恢复，其命令与JSON命令分别留档；摘要仅证明实际解析了本次产物，不生成精确文件执行或行为合同证明，也不增加模型JSON字段。

**Syntax fallback diagnostics**：无测试基础设施时，plan-touched Python / Node / Ruby 文件会走语法预检兜底。Python 产出 `py_compile` / `python_static_name_check` 行；Node `node --check` 与 Ruby `ruby -wc` 的失败输出会被解析为 `BuildErrors[]` 并带稳定 `FailureReasonCode`，因此 P2 verify-failure handoff 消费的是 file/line/message typed rows，而不是 runner stdout 或模型 narrative。

**Verification cancellation authority (B1715)**：probe、源码准备、语法预检、项目 suite/fallback 与 manifestless Java 执行继承 `BusContext.Context()`，保持各自原超时预算。调用方取消不是产品测试失败：中断 probe 不生成断言证明，baseline 不能把取消铸成 expected failure；项目命令在读取部分测试结果前检查父 context，取消后不继续测试队列或借此前 probe 的通过降格为成功。源码检查家族共享执行入口，Python 解释器准备也继承父 context，取消后不继续候选；source_compile 成功凭证还要求该检查命令实际 exit 0。统一收尾保留实际命令、输出和此前已完成的独立观察，但整批报告取消为 verification_incomplete、调用方 deadline 为 timeout。文件变动快照/审计仍可收尾；会新启动程序的 locked reverify/formatter 则服从调用方 context。该边界不改变 LLM 的首响应/静默/非流式 600/300/600 秒默认值，活跃流无正文不因此降级。

**Source-check execution receipts (B1716)**：源码检查每次真实子命令携带系统生产的版本化收据（实际启动、正常完成、退出码是否已知及数值、精确成功输入路径），fallback/preflight 两入口共享发布；不得从 Passed、warning 文本、NoTestsRunners 或模型原文合成执行证明。缺工具/准备失败不授语法证明，未执行/中断与真实非零退出分开；先完成的独立文件检查可保留 syntax-only 观察，但不把兄弟失败或整批取消改成成功。旧持久化报告在有效视图中复核同一收据资格，无凭据的 source_compile / source_check 权限撤回且不改原报告。JS/Ruby/Python/Kotlin 逐文件和无 tsconfig 的 tsc 显式输入可绑定；Go/Java/Swift 项目构建、tsconfig 驱动构建无真实编译输入名册时只保执行事实，不按语言/目录推断全部计划文件已检查。子命令保留真实工作目录，检查语法本身不等于执行目标或验证行为；该收据是工具输出，不增加模型 JSON 必填字段。

**Darwin cancellation cleanup (B1715)**：目标 `Start` 后、唯一 `Wait` 前建立同组 guardian；guardian 未回收期间保留原进程组身份，取消入口只锁存意图，由同一生命周期控制器在既有 10 秒收尾预算内重复清组。释放 guardian 后不得再给旧 PGID 发信号。正常命令不清组，目标输出及退出码不变；`SupervisedExitNormal` 仅表示不归因为资源耗尽，不等于成功。原生 published-member 快照使用 C ABI，截断/不支持（含无 CGO）明确不可用；快照不包含所有正在出生或已离组的子进程，不能把空表当全树清空证明。取消始终携带非空错误和 cleanup-incomplete 诊断；这里只增强尽力清理，不承诺任意后代均已终止。等待收尾预算耗尽亦返回非空错误。其它 Unix 保持单次组信号，Windows 的 JobObject 不在本片重新实现或冒称本机运行验证。

### 8.8 Write Closure — W1 / W1b 不变量

> *像装修白名单：(W1) 工人只能改业主签字"允许动"的房间（TargetPaths），动其他房间立刻拦下；(W1b) 一道工序有前置依赖（"贴砖前必须先做防水"），前置没过验收就开工的话立刻拦下。LLM 连撞 3 次拦截还要改同一个不在白名单的房间——不是工人手抖，是设计图（plan）漏了那个房间，需要回去重画图。*

读模式有 CGEC，写模式对应有 **WriteClosure**（`internal/types/evidence_closure.go`）。两条不变量由 `apply_patch.Execute` 在文件 I/O 之前强制：

- **W1**：`params.Path` 必须在 `ChangePlan.TargetPaths` 里。违规 → 失败 ToolResult，Summary **枚举当前 valid TargetPaths 全集** + 指令"pick one of the listed paths or abandon this target"
- **W1b**：当前 ChangeUnit 的每个 DependsOn 路径都必须已在 `WriteClosure.AppliedSet` 里。违规 → 失败 ToolResult，Summary **枚举当前 AppliedSet 全集** + 指令"apply X first, then retry Y"

成功 apply 后 `WriteClosure.MarkApplied(path)`。**幂等**：二次 apply 同一路径是 no-op success。

**W1 / W1b 同路径连续拒 → plan-defect 升级**：`WriteClosure.RecordRejection(path)` 在拒收时累计；`MarkApplied(any)` 清零所有计数（任意路径前进就视为有进展）。`SaturatedRejectionPath()` 阈值固定 3——LLM 已经在 ToolResult 看过 valid TargetPaths + 改正建议，仍连续 3 次拒同一路径 → 不是 LLM 笔误，**是 planner 的 TargetPaths 没正确包含 LLM 想改的路径**。coderEvaluator.ShouldStop 探测 saturation 即返 true；ParseOutput 把这条信号写进 StageOutput.Error。scheduler 当 SuccessCriteria fail 处理 → 进入 verify→plan retry 分支：planner 下次 dispatch 在 PlanningHint 里看到 plan-defect narrative，要么改写 plan，要么把 stuck 路径加进 TargetPaths。

结构性测试 `internal/tool/write_mode_red_lines_test.go` 用 `go/ast` 扫描断言 `apply_patch` / `emit_change_plan` / `run_tests` **从不** import `internal/tool/ground`——写路径不是 citation 路径，grounding 语义无意义。

### 8.9 统一 diff 应用链

`apply_patch.go::runUnifiedDiff`（落盘） / `CheckUnifiedDiff`（预检）共用：

1. **Pre-processor**：非 `\n` 结尾的 patch 文本补一个 `\n`
2. **Primary**：`git apply --recount [--check]`。`--recount` 让 git 从 body 重算 `@@ -X,Y +X,Y @@` 计数，容忍 LLM 的 off-by-one
3. **Fallback**：失败后试 `patch -p1 --force --no-backup-if-mismatch --silent [--dry-run]`。GNU patch(1) 的 fuzz 匹配挽救 git 严格模式拒绝但语义等价的 LLM-slop（缺尾部 context、context 漂移空格等）
4. **错误透传**：两条都失败时返回 git 的 stderr（更严格 validator，诊断量大）

**Rejection 增强**（`internal/tool/feedback.go`）：把 git stderr 解析成带文件真实内容的诊断：

- `parseGitConflictLocator(gitErr)` 抽 `patch failed: <file>:<N>` 的 `(file, line)`
- `conflictContextSnippet(repoRoot, gitErr)` 读文件 ±5 行，用 `▶` 标记 claim line 产 markdown 片段
- `composePatchRejection` — emit_change_plan 预检失败用
- `composeApplyRejection` — apply_patch 运行时失败用

无 `patch failed: <file>:<N>` 可解析时 fallback 到通用 hint。W1 / W1b 失败 Summary 同样枚举参考集（W1 → valid TargetPaths；W1b → current AppliedSet）。

### 8.10 ChangePlan 数据结构

```go
type ChangePlan struct {
    ID                string         // plan-<unix-nano>-<pid>
    Request           string         // 用户原始请求
    Summary           string         // planner 写的 3-10 句总结
    Changes           []FileChange   // 顺序敏感的文件级变更
    AcceptanceTests   []string       // verifier prompt 可见
    TargetPaths       []string       // W1 门
    Status            string         // pending_approval | applied_pending_verify | applied | applied_failed | verify_failed | unverified | partially_applied | blocked | no_change_required | rejected | merged
    AppliedPaths      []string       // 实际成功 apply 的子集（partial 状态用）
    AppliedCommitSHA  string         // worktree commit SHA
    WorktreePath      string         // 保留的 worktree 路径
    WriteAnalysisIR   *WriteAnalysisIR // pin 在 plan 上，retry / multi-phase 复用
    CreatedAt         time.Time
    AppliedAt         *time.Time
}

type FileChange struct {
    Path       string   // 仓库相对路径
    Kind       string   // create | modify | delete | patch | rename
    NewContent string   // create / modify 完整 body
    Patch      string   // kind=patch 的 unified diff
    NewPath    string   // kind=rename 的目标
    Rationale  string   // 为什么改
    DependsOn  []string // 同 plan 内必须先 apply 的其他路径
}
```

`LoadChangePlanFromFile` 读盘时重算 TargetPaths 为 `Changes[].Path` 去重列表，并拒绝 `len(Changes)==0` / 重复 path 的 plan（兜底手改坏的 JSON）。`UpdatePlanStatusOnDisk(path, status, appliedAt, worktreePath)` 做局部更新；空 worktreePath 语义"不动 WorktreePath"，让生命周期更新（apply→verify_failed）不会抹掉之前 applied 时写入的 worktree 路径。

### 8.11 Worktree 沙箱生命周期

> *像装修拍效果图：不在毛坯房直接砸墙，而是先在电脑里 (worktree) 复制一份户型，所有改动都在副本上做、跑测试也在副本上。客户验收满意了才决定要不要把改动 fast-forward 合并到真房子（merge），不满意就直接整间作废（discard）—— 真房子的墙一砖未动。*

`internal/worktree/session.go`：

1. `runApplyPhase` 入口 `worktree.Create(mainRoot, traceID, baseDir)` → `git worktree add` 生成 `<baseDir>/<trace-id>-<pid>/`，注册进 `activeSessions`
2. `BusContext.RepoRoot` 临时换到 worktree 路径，coder 的所有 apply_patch 都相对这个路径写
3. `runVerifyPhase` 复用 worktree（RepoRoot 仍指向 worktree），run_tests 在 worktree 跑
4. `Run()` 顶层 defer 决定清理：
   - 失败路径 → **无条件** `worktree.DiscardByPath`
   - 成功 + `pipeline_keep_worktree_on_success: true` + ModeApply + `TaskState.LastError == ""` → 跳过清理，busCtx.WorktreePath 暴露给 caller，`persistPlanStatus` 把路径写入 plan.WorktreePath
   - 其他 → 清理（读模式 short-circuit）
5. SIGINT / SIGTERM **不触发 defer**（Go 默认 `os.Exit`），由 `internal/worktree/signal_exit_*.go` 装的进程级 handler 遍历 activeSessions 统一 Discard 再 re-raise
6. SIGKILL / 电源丢失无法在进程内清理 → 下次启动的 `worktree.PruneDeadSessions` 按嵌入 PID 的存活性扫 baseDir 回收孤儿
7. **TTL + quota 回收**：startup 时 `PruneByAgeAndQuota` 按 `worktree_keep_ttl_hours`（默认 168 = 7 天）TTL + `worktree_keep_max_count`（默认 20）quota LRU 删除保留下来的 worktree

REPL `/worktree list` 扫 PlanStore 过滤 `Status=applied && WorktreePath != ""`；`/worktree discard <plan-id>` 调 DiscardByPath + 清 plan.WorktreePath。

### 8.12 合并回主仓

`/merge` 命令和 `/approve --merge-to=<branch>` 共用 `worktree.MergeIntoBranch`（worktree 已 discard 时退化为 `MergeFromRef`，从 `refs/codrax/applied/<plan-id>` 读）。语义：

- **MergeAuto**（默认）：
  - TargetBranch == BaseBranch 且 base 是 worktree HEAD 的 ancestor → fast-forward base
  - 否则 → 在 base 上拉新分支 TargetBranch，cherry-pick base..worktreeHEAD 的 commits
- **MergeFastForwardOnly**：强制 ff，非 ff 状态返 ErrNonFastForward
- **MergeNewBranch**：强制走 cherry-pick 新分支路径；分支已存在返 ErrTargetBranchExists

预检：主仓 `git status --porcelain` 非空 → 拒（避免 ff 越过用户未提交改动；只有 .codrax/ 运行时文件 dirty 时自动 untrack）；worktree HEAD == base tip → ErrNothingToMerge。

冲突回滚（cherry-pick branch 路径）：单步 cherry-pick 失败 → `git cherry-pick --abort` → `git checkout <priorBranch>` → `git branch -D <newBranch>` → 返 wrapped error。fast-forward 路径不会冲突。

REPL 流程：
- `handleApproveCmd` 解析 `--merge-to=<branch>` → 仅在 cleanSuccess（apply + verify 都过、TaskState.LastError 空）后调 runMerge
- `handleMergeCmd` 扫 PlanStore 找最近一条 `Status=applied && WorktreePath != ""` 的 plan
- runMerge 成功后 DiscardByPath 清 worktree + clearWorktreePathOnAppliedPlan 把 plan JSON 的 WorktreePath 字段写空（Status=applied 不变，历史可追）

红线：**永不 push**（远程动作由用户手动）；**永不动主仓 HEAD**（除显式 ff 路径）；**失败 = 完整回滚**（中途 conflict / dirty-tree / 分支冲突 → 主仓状态字节回到调用前）。

### 8.13 裸目录三档授权

`git worktree add --detach HEAD` 在两种状态失败：(1) `.git` 不存在；(2) `.git` 存在但 HEAD 不解析（无 commit）。三档授权让"裸目录脚手架"成为合法用例：

- 档 1：REPL `/approve` 检测 `RepoState.NeedsInit() == true` → 弹 `huh.NewConfirm` 的 y/N
- 档 2：`codrax.yaml :: write_auto_init_repo: true` → 启动期 `cmd/root.go` 写 `app.writeAutoInitRepo` → `orch.SetAutoInitRepo`
- 档 3：CLI `--auto-init-repo` → 同档 2

汇聚到 `applyPreHook`：`worktree.DetectRepoState` 分类 `RepoReady` / `RepoNotInitialized` / `RepoNoCommits` → `NeedsInit()` 时检查授权 → 授权后 `EnsureInitialCommit`（缺 `.git` 跑 `git init`；缺 `user.email` / `user.name` 时本地设 `codrax@local` / `codrax`，不覆盖已存在的；最后 `git commit --allow-empty -m <msg>`）。Idempotent：`RepoReady` 状态下 EnsureInitialCommit 立即 return nil。

### 8.14 verify→plan 重试循环

`pipeline_write_retry_budget`（默认 3，硬上限 5 通过 `pipeline_write_retry_budget_ceil`）控制 ModeApply 里 plan→apply→verify 的最大迭代次数。第一次失败后 `prepareVerifyRetry(attempt)`：

1. 调 `buildRetryHint(ChangeReport, ChangePlan, prevAttempt)` 合成 PlanningHint：失败 summary（≤300 字符）+ top-3 失败测试（AssertionID + Suite + FailureDetail 首行 ≤140 字符）+ plan.TargetPaths（cap 10）作"嫌疑文件清单"。上限 1500 字符
2. `worktree.DiscardByPath` 清掉上一 worktree，busCtx.RepoRoot 回 MainRepoRoot
3. `Mutable.ResetChangePlan` / `ResetChangeReport` / `WriteClosure.Reset` / 清 `o.planPath`（强制重新规划，即使 user 原本供了 plan-file）
4. BaselineReport 保留（规范化的 pre-apply 快照，跨 retry 稳定）
5. `Mutable.SetPlanningHint(hint)`

planner 下次 dispatch 在 BuildInitialInstruction 消费一次 PlanningHint——reset 完取就是空（避免下个 sub-dispatch 重复注入）。

**重试停滞早停**——retry budget 不是无脑用满：

1. **`runner_missing` unverified lane** — `ChangeReport.FailureKind == runner_missing` 时不进入 verify→plan 重试,也不把已应用代码硬标成 `verify_failed`;它落到 `PlanStatusUnverified` / verify attempt `unverified(reason=runner_missing)`,保留安装提示和报告证据（env 类失败 LLM 解决不了）
2. **`verifyStallReason(closure)`** — 比较 WriteClosure.fingerprints 最末两条 ApplyVerifyFingerprint：`AppliedCount` / `VerifyPassed` / `VerifyFailed` / `FailureSummaryHash` 全相等 → 视为"无进展" → 跳本轮 retry

`ApplyVerifyFingerprint.FailureSummaryHash` 是 FailureSummary 的 FNV-32 hex。完全 byte-equal 才算"同信号"——任一维度变（多 apply 一个文件、多过/少过一个测试、failure 文本变样）都算有进展继续 retry。守门**通用**：不分 failure 类型，所有"原地重打"场景都生效。

失败到顶：`verifyErr > applyErr > planErr` 优先级把最深的塞 `TaskState.LastError`。

### 8.15 Baseline 捕获（可选）

`pipeline_baseline_capture_enabled`（默认 false）打开后，runApplyPhase 在 coder dispatch 之前主动跑一次 `tool.RunTests{}.Execute` 作 baseline：

1. run_tests 正常 install 到 Mutable.ChangeReport
2. 立即 `Mutable.SetBaselineReport(report)` + `ResetChangeReport`（腾位置给后续 verify）
3. 可选持久化到 `.codrax/plans/<id>.baseline.json`（磁盘失败只 warning）
4. Baseline **失败非致命**：`evalNoRegression` 见 nil baseline 短路 Satisfied=true

Verifier 的 `BuildInitialInstruction` 在 baseline 非 nil 且有失败测试时渲染 `## Pre-existing baseline failures` 段（cap 15 条），教 LLM 用 REGRESSION / PRE-EXISTING / FIXED 分类写 FailureSummary narrative。

`pipeline_baseline_cache_max`（默认 16）按 HEAD SHA 缓存 baseline——同一 commit 不同 plan 复用同一 baseline，节省一次完整测试跑。

### 8.16 测试 runner 矩阵 — 12 种

| Runner | Manifest | 命令 | 输出协议 |
|---|---|---|---|
| Go | `go.mod` | `go test -json ./...` | JSONL stream，goTestEvent 事件流 |
| Node | `package.json` | `npm test -- --json --silent` | Jest/Vitest 共通的单 JSON 对象 |
| Python | `pyproject.toml` / `pytest.ini` / `setup.py` | `pytest --json-report --json-report-file=<tmp>` | pytest-json-report 写 extraFile |
| Rust | `Cargo.toml` | `cargo test` | 文本：`test ... ok`/`FAILED` |
| Java Maven | `pom.xml` | `mvn -B -q test` | `target/surefire-reports/*.xml` |
| Java Gradle | `build.gradle` / `build.gradle.kts` | `./gradlew --no-daemon --console=plain test` | `build/test-results/test/*.xml` |
| Ruby | `Gemfile` | `bundle exec rspec --format json` | 单 JSON 对象 |
| CMake | `CMakeLists.txt` + 已配置 build dir | `ctest --test-dir <build> --output-junit <tmp>` | 单 JUnit XML |
| Meson | `meson.build` + 已配置 build dir | `meson test -C <build> --xunit-file <tmp>` | 单 JUnit XML |
| Make | `Makefile`/`makefile`/`GNUmakefile` | `make check` / `make test` | 无结构化；exit code + stdout |
| HarmonyOS hvigor | `oh-package.json5` / `build-profile.json5` / `hvigorfile.ts` | `hvigorw --no-daemon test` | JUnit XML（复用 Java parser） |
| HarmonyOS cjpm | `cjpm.toml` | `cjpm test` | 文本（Cargo 风格） |
| Swift | `Package.swift` | `swift test` | 文本 |

CMake / Meson 要求 build dir 已配置（codrax 不跑 configure）；探测目录名：build / Build / builddir / out / cmake-build-debug / cmake-build-release，每个候选必须含 sentinel（CMakeCache.txt / meson-info/）。

manifest 探测优先级排序在 `runnerManifest` 表：HarmonyOS / Cangjie 排在通用语言之前确保混合工程优先走 hvigor / cjpm。verifier 也可绕过自动探测直接传 `runner=<choice>` + 可选 `working_dir`（白名单 12 + worktree 内即接受）。

**共用 build-failure 合成**：Java / CMake / Meson / hvigor 任何 runner 的 XML artifact 没产出（build 阶段就挂）时，`synthesizeBuildFailureReport` 合成一条 `{Passed:false, AssertionID:"<lang>-build", Suite:"build", FailureDetail:extractBuildErrorExcerpt(output)}`，写入 ChangeReport 并在 ToolResult Summary 带上截取的第一条错误行——retry loop 的 PlanningHint 因此总能拿到具体错误文本。

**零测试发现作为一等信号**：pytest exit 5 / jest "no tests found" / `go test ./...` 在没 `_test.go` 的项目上 exit 0 但 passed=0——这些场景**不**进 FailureSummary（`Passed=true`），单独记录到 `ChangeReport.NoTestsRunners []string`，避免 verifier 误判触发 fabricate-tests 重新规划。

### 8.17 进程组隔离 + 资源墙

`run_tests` / `emit_change_plan` 的 dry-build / 静态检查 / patch pre-check 全走 `internal/tool/exec_supervisor.go::SupervisedRun`：

- **Linux**：`cmd.SysProcAttr.Setpgid = true` 创建独立进程组（失控测试 fork 出来的子孙进程能被一并 kill）；启动后挂 prlimit 设内存 (`verify_mem_limit_mb` 默认 2048) + CPU time (`verify_cpu_limit_seconds` 默认 600)，并用 `verify_wall_timeout_seconds`（默认 900）控制 `run_tests` 的套件级墙钟超时
- **Windows**：`golang.org/x/sys/windows` 创建 JobObject + `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` + `JobMemoryLimit`，等价语义
- **退出归类**：`SupervisedExitKind ∈ {Normal, Timeout, OOM, CPULimit}`；run_tests parser 把 OOM / CPULimit / Timeout 直接映射到 `ChangeReport.FailureKind`（7 值 enum：tests_failed / build_failure / timeout / oom / cpu_limit / crash / runner_missing）。retry-hint composer 据此分类——OOM 不会被当"测试逻辑挂了"重写一份巨大 plan，而是触发"显存/内存上限"专属 hint
- **runner_missing 跳 retry + unverified**：`detectRunnerMissing` 在 parser 之前先看：shell exit 127 / `errors.Is(runErr, exec.ErrNotFound)` / 输出含 `<binary>: not found` 等。命中即合成 `makeRunnerMissingReport`，FailureKind=runner_missing + BuildFailed=true + FailureSummary 带 per-runner 安装 hint。调度器见此 FailureKind 不重规划代码、不硬 block 已应用改动,而是把 plan/batch 记为 `unverified(reason=runner_missing)`；重新规划解决不了"工具没装",但交付补丁仍应保留。每个 runner 的安装 hint 由 `runnerInstallHint(runner)` 提供（drift-guard 测试锁定 12 个 runner 全覆盖）

### 8.18 失败学习 — Failure Taxonomy 跨 Run 持久化

> *像项目部的"经验教训本"：每次失败的事故都登记进本子——什么场景触发的、后果是什么。下个项目开工前，项目经理（planner）翻一遍"这个工地之前砸过水管、用 X 钉子拆 Y 面墙时"，意识到风险但不强制怎么改，把判断留给经理。*

`pipeline_failure_taxonomy_enabled`（默认 true）打开后，每次写模式 Run 失败时，系统记录 plan + report 对到 `.codrax/.../taxonomy/<repo-slug>.json`。下次 Run 在 planner 的 `BuildInitialInstruction` 渲染 active pitfall 段：name / description / trigger / consequence。planner LLM 看到"this repo has seen X failure before when Y condition triggered — avoid it"——不强制改写 plan，只展示模式。

参数 `pipeline_failure_taxonomy_max_items`（默认 50）/ `pipeline_failure_taxonomy_decay_days`（默认 90）。读模式有对应 `pipeline_answer_taxonomy_*`（默认 true / 50 / 90）做答案模式累积。

### 8.19 写模式 Criterion

读模式 19 种 Criterion Kind 之外，写模式新增 4 种被 `AnswerContract.AcceptanceTests` / `TaskNode.SuccessCriteria` 消费：

| Kind | 语义 | 输入 |
|---|---|---|
| `CritPlanReady` | ChangePlan 已发射且非空、`WriteClosure.PendingApplies > 0` | Mutable.ChangePlan |
| `CritPatchApplies` | `AppliedSet ∩ TargetPaths == TargetPaths` | Mutable.WriteClosure |
| `CritTestsPass` | `ChangeReport != nil && ChangeReport.Passed` | Mutable.ChangeReport |
| `CritNoRegression` | BaselineReport nil → Satisfied=true；否则比较 baseline 与 current 的 MetricDeltas | Mutable.BaselineReport + Mutable.ChangeReport |

读模式 Run 这 4 个 env slot 都 nil，对应 evaluator 直接 Satisfied=true（保持 read mode 字节级行为）。

### 8.20 多阶段（顺序阶段 = workflow batches）

顺序多阶段语义由 controller batch 体系承载：`WorkflowSeedFromWriteAnalysis` 把 `WriteAnalysisIR.PhaseProposal`（split=sequential/parallel）的每个 phase 转成一个 planned batch,controller 按 batch 推进（每 batch 独立 plan→apply→verify attempt 记录、retry 预算、canonical attempt state、finish 硬门、失败证据落盘）。

有durable run时，planner投递当前唯一ActiveBatchID对应批次及`DeriveBatchAttemptState`派生阶段，不再每轮把初始分析seed当next_batch；缺失/歧义主动批次显式不可用，不挑历史目标替代。context-pack头同样用当前批次目标，并单列历史pack来源；既有条目作用域、历史证据与权限均不变。独立无run规划仍沿原seed入口。补证目标只要求当前授权形态的新执行凭证，不强制探针；只有当次原生测试登记私有授权存在时，教学才允许只读既有测试登记，且必须完整读取并重新执行。持久化恢复/历史文字不重建授权，修复代码仍须独立typed失败或impact路径。

context-pack逻辑`PackID`与存储`ArtifactID`分离。存储引用由run身份及完整规范化包内容（排除ArtifactID自身）生成版本化SHA-256地址，文件名不截断逻辑ID；同内容重复保存不新增文件/引用，内容更新保旧产物并精确迁移batch/slice引用。未知旧引用保留，旧截断碰撞作为不透明歧义记录，不猜剥前缀、不任选一个旧包覆盖。PackID/itemID/SourceID保精确大小写与内部空白，BatchID/SliceID沿既有workflow作用域空白归一化；身份/作用域均不使用正文240字符裁剪，正文预算保持。ArtifactID只定位产物，不能授予来源、执行或因果资格。保存失败不修改调用方快照，先检查已有产物冲突再发布workflow；已经写成但尚未被workflow引用的新版本可保留，不宣称多文件事务回滚，后置events发布失败也不代表已发布workflow回滚。

**遗留 PlanGroup 工件兼容**：早期版本以 `PlanGroup` 调度多阶段,其 per-phase LLM acceptance verdict 曾作为阶段推进硬门——按 §1.5 噪声信号不得驱动硬门,该模型已被 batch 体系取代；acceptance criteria 以 `ChangePlan.AcceptanceTests` 渲染进 verifier prompt 并喂给 reflector。磁盘上的 `.codrax/plans/groups/` 工件保持可读：`/phase show [<group-id>]` 只读展示（带提示横幅）,`/merge group` 与 `/reject group` 可结算/清理；执行队列动词 `next/rollback/resume/skip` 不再可用（输出会指引到 `/workflow`）。`PhaseGroupID`/`PhaseIndex` 字段保留（/history 分组、单 pending 豁免照常）。controller 探索子流程（`runWriteExplorationSubflow` 一族）位于 `write_exploration_subflow.go`。

### 8.21 红线总结

- **L1**：读模式 Run 字节级行为不变；写模式 opt-in 从不影响读模式
- **L2**：写 Auto Pilot 可由显式 `/mode write` / `/write` 或 REPL structured `route=write` 进入；auto 可进入 `ModeApply`,但低置信降级 repo、未结算 plan/workflow 拒绝或恢复；apply 仍必须经过 typed approval/risk/fingerprint/worktree gates,merge 仍必须显式 `/merge`；显式 `write_enabled: false` 为 kill switch,全链路拒启动
- **L3**：写工具（emit_change_plan / apply_patch / run_tests / emit_test_results）**不得** import `internal/tool/ground`；由 `write_mode_red_lines_test.go` 结构性扫描固化
- **L5**：worktree 清理 defer 位于 Run() 顶层，失败路径**无条件**触发；keep-on-success 仅是成功路径的 opt-out
- **L6**：写模式**执行** skill（code-write-skill / test-execute-skill）`ToolSuggestions` 保留 exec_command——worktree 沙箱已限住 blast radius；planner（change-plan-skill）刻意**不**暴露通用 exec_command（typed dry-run 探针 `run_tests dry_run=true` 代替）。两个方向均由 `internal/skill/defaults_test.go` 结构性 pin（正向=执行 skill 保留；负向=planner 禁暴露。勘正 2026-07-11：旧文把 change-plan-skill 列入保留清单，与负向 pin 矛盾）。exec_command 只读面=LLM 失误护栏（非对抗性安全沙箱）；程序体语义验证（awk/sed）+路径 operand 仓内校验使 worktree blast-radius 前提成立（§29.213 SHELLGUARD-1，`exec_command_readonly.go`）。旗舰双复核修补批（SHELLGUARD-1 dual-review）补齐 git 臂缺失的 per-subcommand 选项模型：`git diff|log|show --output`（写文件）、`git grep -O/--open-files-in-pager`（每匹配跑外部 pager）、全局 `-c <exec-key>=<value>`（core.pager/fsmonitor/sshCommand/hooksPath/editor、diff.external、`*.command/textconv/clean/smudge/helper/program` 等 exec-capable config 键，仅 pre-subcommand 全局区——子命令后 `-c` 是 combined-diff 标志）一并拒；同时修正三处 operand 对称性——只读设备节点（/dev/null、/dev/stdin、/dev/fd/*、/dev/tty…）作 operand 豁免、`yq -s/--split-exp` 写向量拒并随之消错槽、`date -f/--file`/`-r/--reference` 值路由进仓内路径校验
- **L7**：合并/退出全程**不 push** 远程；任何 cherry-pick conflict 完整回滚

### 8.22 env_recommend — 测试失败 / 裸目录拒绝时的诊断 + 推荐

`internal/env/`（probe / diag / recommend / cache）+ `internal/env/render.go` + `internal/repl/handle_env.go` 实现 3 层管线：

```
                 (一次性，Run 入口)
   orchestrator.Run ──► env.Probe ──► EnvFacts ──► BusContext.EnvFacts
                                                          │
   ┌──────────────────────────────────────────────────────┤
   │                                                      │
run_tests 失败                                  apply_pre_hook 拒裸仓
   │                                                      │
   ▼                                                      ▼
env.Diagnose(stderr, runner, EnvFacts)        env.Diagnose(state)
   │                                                      │
   ▼                                                      ▼
env.Recommend(d, EnvFacts, settings)           env.Recommend(...)
   │                                                      │
   ▼                                                      ▼
env.RenderRecommendations(d, recs, lang)       env.RenderRecommendations(...)
```

- **L1 Probe**：OS / shell / Python（多解释器）/ Node / Rust / Java / Ruby / 40+ 包管理器 / 项目 manifest / 容器 / 网络 reachability（可选）/ git state（复用 `worktree.DetectRepoState`）
- **L2 Diagnose**：6 检测器顺序 `system_lib > git_state > runner_missing > deps_missing > toolchain_missing > config_missing`，全 miss → DiagUnknown
- **L3 Recommend**：4 段决策——稳定表（git_state / system_lib_missing）→ 磁盘缓存 → LLM 推荐（`agents.env_recommender`）→ DocsLink 兜底

`Diagnosis.Kind` 8 值：runner_missing / deps_missing / toolchain_missing / system_lib_missing / config_missing / git_not_installed / git_not_initialized / git_no_commits。每条 `Recommendation` 带 Strategy / NeedsSudo / NeedsNetwork / EstimatedSec / Why / Caveats[]。命令 `Command` 一律 `!` 前缀（用户复制即用）。策略优先级 `Venv > Project > User > ToolchainBootstrap > Global > Docs`，`recommend_global_install: false` 时 Global 整段过滤。

**红线**：codrax 永不自己执行推荐命令（`!` 前缀只是粘贴提示）；`recommend_global_install: false` 默认下 registry 不产 sudo / `apt install`；`env_recommend_enabled: false` 把整条管线短路；关掉时 `FailureSummary` / `apply_pre_hook` 字节级回到硬编码字符串（结构性测试守护）。


---

## 9. 数据结构

> **BusContext 不是 model context 本身。** 它是构建 Agent 专属 model context 的运行时事实源：
>
> `BusContext`（完整共享状态） → 裁剪 → `AgentContext`（Agent 范围视图） → 组装 → `PromptContext`（模型 prompt 载荷） → 发送 LLM

### 9.1 枚举

```go
// internal/types/enums.go
type PipelineStage string
const (
    StageLogTriage  PipelineStage = "log_triage"  // 条件前置
    StagePerfTriage PipelineStage = "perf_triage" // 条件前置
    StageAnalyze    PipelineStage = "analyze"
    StageExplore    PipelineStage = "explore"
    StageExtract    PipelineStage = "extract"
    StageFinalize   PipelineStage = "finalize"
    // 写模式
    StagePlan   PipelineStage = "plan"
    StageApply  PipelineStage = "apply"
    StageVerify PipelineStage = "verify"
)

// IsWrite 是读→写 context 隔离的单一真源
func (s PipelineStage) IsWrite() bool {
    return s == StagePlan || s == StageApply || s == StageVerify
}

type AgentName string
const (
    AgentLogTriager     AgentName = "log_triager"
    AgentPerfTriager    AgentName = "perf_triager"
    AgentAnalyzer       AgentName = "analyzer"
    AgentExplorer       AgentName = "explorer"   // Turn A
    AgentExtractor      AgentName = "extractor"  // Turn B
    AgentFinalizer      AgentName = "finalizer"
    AgentWriteAnalyzer  AgentName = "write_analyzer"
    AgentPlanner        AgentName = "planner"
    AgentCoder          AgentName = "coder"
    AgentVerifier       AgentName = "verifier"
)

// internal/types/pipeline_mode.go
type PipelineMode string
const (
    ModeRead   PipelineMode = "read"
    ModePlan   PipelineMode = "plan"
    ModeApply  PipelineMode = "apply"
    ModeVerify PipelineMode = "verify"
)

// internal/types/change_plan.go — ChangePlan 生命周期
const (
    PlanStatusPending          = "pending_approval"
    PlanStatusAppliedPendingVerify = "applied_pending_verify"
    PlanStatusApplied          = "applied"
    PlanStatusApplyFailed      = "applied_failed"
    PlanStatusBlocked          = "blocked"
    PlanStatusVerifyFailed     = "verify_failed"
    PlanStatusUnverified       = "unverified"
    PlanStatusPartiallyApplied = "partially_applied"
    PlanStatusRejected         = "rejected"
    PlanStatusNoChangeRequired = "no_change_required"
    PlanStatusMerged           = "merged"
)

type Intent string      // explain / root_cause / trace / enumerate / config_query / return_value / unknown
type Scenario string    // architecture_explain / root_cause / config_trace / performance_bottleneck / generic
type Complexity string  // simple / moderate / complex

type MissingPiece string
const (
    MissingNone          MissingPiece = "none"
    MissingUnderstanding MissingPiece = "understanding"
    MissingFacts         MissingPiece = "facts"
)

type TaskStatus string
const (
    TaskPending    TaskStatus = "pending"
    TaskInProgress TaskStatus = "in_progress"
    TaskDone       TaskStatus = "done"
    TaskBlocked    TaskStatus = "blocked"
    TaskFailed     TaskStatus = "failed"
)

// internal/types/analysis_ir.go — AnswerSubjectKind
// SubjectUnknown / SubjectFunctionName / SubjectTypeName / SubjectHandlerRoute /
// SubjectConfigKey / SubjectReturnValue / SubjectFilePath / SubjectStringLiteral /
// SubjectNumeric / SubjectEnumValue / SubjectStructField / SubjectInterface /
// SubjectGeneric（E1 hard-fallback 保证下游永不拿到 SubjectUnknown）
```

### 9.2 BusContext

> *像项目共享白板：所有 agent / tool 都能看见上面的事实（RepoRoot、attached log、IR、Mutable 区域里的 evidence、ChangePlan 等），但只有 Mutable 区域允许工具拿粉笔写——其他位置都是 read-only。每个 agent 看到的视图（AgentContext）是从这块白板"拍照剪裁"的子集，避免某 agent 看见不该看的字段。*

```go
type BusContext struct {
    Mutable *MutableState  // 工具可写域

    TaskState     TaskState
    PipelineStage PipelineStage
    ActiveAgent   AgentName

    Mode PipelineMode  // read / plan / apply / verify

    RepoRoot     string
    MainRepoRoot string  // 写模式下指向真实主仓；读模式留空
    Branch       string
    Commit       string
    WorkDir      string
    WorktreePath string  // 写模式下 worktree 路径
    PlanPath     string  // 写模式下 --plan-file 路径
    ModuleMap    []string

    // 附加运行时材料
    AttachedLog     string
    AttachedHitrace string

    RepoFacts                []RepoFact
    EvidenceItems            []EvidenceItem
    FlowFindings             []FlowFindingDigest
    AnswerChains             []AnswerChain
    AnswerSymbols            []AnswerSymbol
    AnswerSymbolCompleteness CompletenessClaim
    ToolResults              []ToolResult
    StageReports             []StageReport
    MCPResponses             []MCPResponse

    Signals ExecutionSignals  // 当前只有 HasEnoughFacts

    Constraints []string
    Preferences []string
    Language    string

    LastTransitionReason string
    TraceID              string

    AnalysisIR *AnalysisIR  // analyzer 唯一 writer

    Memory               MemoryReader  // recall_memory tool 用
    EnvFacts             *EnvFacts      // Run 入口探测一次
    EnvRecommendSettings EnvSettings

    Ctx context.Context  // 取消控制
}

type ExecutionSignals struct {
    HasEnoughFacts bool
}
```

### 9.3 AnalysisIR

Analyzer 是**唯一** writer；下游 stage 只能通过 dedicated API（`MarkHypothesis`、per-node 执行状态）做受控修改。

```go
type AnalysisIR struct {
    Version        string          // "v4"
    TraceID        string
    RequestModel   RequestModel    // Intent / Scenario / Complexity / SemanticPredicates /
                                   // PredicateAxis / SubTopics / TermGraph / RiskMatrix /
                                   // AnalyzerHints / AnswerSubject / EnumerationBoundary /
                                   // CompletenessObligation / Buckets / ExactTargets /
                                   // DiagnosticProfile / ArtifactObservationProfile /
                                   // ConversationReferenceProfile / SourceScopeProfile /
                                   // ChangeImpactProfile / ...
    TaskGraph      TaskGraph       // Nodes / Edges / ExecutionPolicy
    EvidencePlan   EvidencePlan    // Budget / SourceMix / StopConditions /
                                   // NodeBudgetHints / RequiredFiles
    AnswerContract AnswerContract  // MustInclude / MustExclude / CitationReq /
                                   // Language / AcceptanceTests ([]Criterion) /
                                   // ExactResolutionContract / DiagramContract
    HypothesisSet  []Hypothesis
    QualityGate    GateReport
}
```

#### TaskNode 类型

```go
type TaskNodeType string
const (
    NodeProbe     TaskNodeType = "probe"
    NodeEvidence  TaskNodeType = "evidence"
    NodeValidate  TaskNodeType = "validate"
    NodeReconcile TaskNodeType = "reconcile"
    NodeFinalize  TaskNodeType = "finalize"
)
```

Scheduler 的 `stageMapping` 把前四种全映射到 `StageExplore`，只有 `NodeFinalize` 映射到 `StageFinalize`。`TaskNode.EntryConditions` / `SuccessCriteria` 是 `[]Criterion`（typed，运行时 `criterion.Eval` 求值，19+ 种 Kind）。

#### RiskMatrix

> *像保险体检表：从安全、数据完整、兼容、性能、运维、合规六个维度各打 0-5 分。问"为什么 panic"涉及"系统稳定性"会在 ops 维高分；问"对比 A vs B 的 API 兼容"会在 compatibility 高分。分数高的维度让 HDP 多准备假设、让 priority 更早调度。*

六维 0-5 打分（`Security` / `DataIntegrity` / `Compatibility` / `Performance` / `Ops` / `Compliance`），`risk.Evaluate` 从 term graph 推导。`hdp.Plan` 据 risk level 决定是否额外 plan hypothesis；`priority.Score` 对每条 hypothesis 做 4 维打分；`binder.BindByRelevance` 基于相关性绑定到 TaskNode。

### 9.4 MutableState

> *像项目部里那块"今天活儿干到哪了"的白板：所有 stage / tool 都能写——但写之前要拿"专属粉笔"（dedicated setter）按格式写，不能乱涂。读的人随时能看最新进度，不用每次去问别人。RWMutex 保证多人同时改不会写花。*

BusContext 中**唯一**允许工具直接 mutate 的区域，通过指针共享。内置 RWMutex。Sub-agent 不共享这个区域（`BuildSubAgentContext` 故意把 `ac.Mutable` 留 nil）。公开 API goroutine-safe：`TaskList()` / `SetTaskList()` / `UpdateTaskStatus()` / `UpdateTaskResult()` / `SetCurrentTask()`，以及 emit_* tool 用的 buffer getter/setter + `Reset*` 家族（跨 task 清零）。

重要字段：

| 字段 | 用途 |
|---|---|
| `requestModel` | analyzer 写回的 reconciled RequestModel；下游工具读这个而非 BusContext.AnalysisIR.RequestModel |
| `emittedEvidence` | explorer / extractor 产出的 EvidenceItem buffer |
| `emittedAnswerSymbols` + `emittedAnswerSymbolCompleteness` | extractor 产 |
| `emittedHypothesisVerdicts` | extractor 产，drainHypothesisVerdicts 写回 IR |
| `turnAArtifacts` | Turn A 冻结快照 |
| `investigationAggregateFacts` / retained aggregate facts | explorer completion 成功后保存 `aggregate_facts`；finalizer 通过 AnswerSurfacePlan.StableAggregateFacts 消费 |
| `principalSpanWaiver` | explorer completion 声明的 call-chain span gap typed escape，可显式 clear |
| `searchGraph` | repomap.Graph handle |
| `phase1Ranking` | explorer Phase 1 排名 |
| `dispatchToolResults` | per-dispatch 内 grounding 用 |
| `evidenceClosure` | CGEC 状态总线 |
| `answerDocumentV2` | finalizer 产的 typed doc |
| `changePlan` | planner 产；coder 读取内容；W1 / W1b 检查输入 |
| `writeClosure` | AppliedSet / PendingApplies / fingerprints / RecordRejection |
| `changeReport` / `baselineReport` | verifier 产；CritTestsPass / CritNoRegression 读 |
| `writeWorkflowRun` / `writeContextPack` / `writeWorkflowDecisionJSON` | controller-engine 外层 DAG 状态、优先级 handoff、typed 下一步 decision |
| `planningHint` | verify→plan retry 注入；planner 读完即清 |
| `analyzerRetryHint` | coherence gate / amplifier 注入；analyzer 下次 dispatch 读完即清 |
| `logTriage` / `perfTrace` | 前置阶段产；下游所有 agent 通过 AgentContext.LogTriage / PerfTrace 镜像读 |
| `unverifiedFindings` | 通过 EvidenceClosure 暴露 |

### 9.5 AgentContext

```go
type AgentContext struct {
    AgentName AgentName
    Stage     PipelineStage
    Mode      PipelineMode

    Objective              string
    CurrentTaskID          string
    CurrentTask            string
    CurrentTaskDescription string

    AnalysisIR *AnalysisIR  // BusContext.AnalysisIR 别名

    // 读模式 stage artifact（写模式跳过）
    RelevantFacts            []string
    RelevantFiles            []string
    EvidenceItems            []EvidenceItem
    FlowFindings             []FlowFindingDigest
    AnswerChains             []AnswerChain
    AnswerSymbols            []AnswerSymbol
    AnswerSymbolCompleteness CompletenessClaim
    RelevantToolSummaries    []string
    RelevantMCPNotes         []string
    PriorReports             []StageReport
    TypedRelationHints       []TypedRelationHint
    UnverifiedAnalyzerFindings []UnverifiedFinding
    SubjectMatches           []SubjectMatch
    ExpectedAnswerSubject    *AnswerSubject

    Constraints []string
    Preferences []string
    Language    string

    MissingPiece    MissingPiece
    RetryHint       string  // 跨 stage 持久化的 retry 诊断
    PriorConvHidden bool    // PriorConvPolicy 门控

    // Per-evaluator soft cap override（per-dispatch scaling 写）
    PlannerSoftIterCapOverride   int
    ExtractorSoftIterCapOverride int
    VerifierSoftIterCapOverride  int
    MaxIterOverride              int  // explorer 用

    // 附加 / 派生
    LogTriage        *LogBundle
    PerfTrace        *PerfBundle
    AttachedLog      string
    AttachedHitrace  string

    RepoRoot     string
    MainRepoRoot string
    Branch       string
    Commit       string
    WorkDir      string

    Mutable *MutableState  // 别名

    Memory               MemoryReader
    EnvFacts             *EnvFacts
    EnvRecommendSettings EnvSettings

    Ctx context.Context
}
```

### 9.6 EvidenceClosure（CGEC 状态总线）

`internal/types/evidence_closure.go`。详见 §5.11。

---

## 10. 请求生命周期

**读模式（Mode == ModeRead）**：

```mermaid
sequenceDiagram
    participant User
    participant Orch as Orchestrator
    participant LT as log_triager
    participant PT as perf_triager
    participant A as analyzer
    participant E as explorer (Turn A)
    participant X as extractor (Turn B)
    participant F as finalizer
    participant Tool
    participant LLM

    User->>Orch: request
    Note over Orch: init BusContext<br/>Mutable=NewMutableState(Objective=request)

    opt AttachedLog 非空
    Orch->>LT: dispatchStage(log_triage)
    LT->>Tool: emit_log_triage（必要时先 emit_log_segmentation 切片）
    Tool->>Tool: ValidateBundle (os.Stat + 派生 Layer 4)
    LT-->>Orch: LogBundle 写到 Mutable.LogTriage
    end

    opt AttachedHitrace 非空
    Orch->>PT: dispatchStage(perf_triage)
    PT->>Tool: emit_perf_trace（必要时先 emit_perf_segmentation 切片）
    PT-->>Orch: PerfBundle 写到 Mutable.PerfTrace
    end

    rect rgb(245,245,245)
    Note over Orch: Phase 1 — analyze
    Orch->>A: dispatchStage(analyze)
    A->>Tool: 1-2 轮预扫（repo_map / grep files_only / list_files）
    A->>LLM: emit_analysis 指令
    LLM->>Tool: emit_analysis(v4 RequestModel)
    A->>A: buildAnalysisIR 确定性管线
    A-->>Orch: StageOutput.AnalysisIR
    end

    rect rgb(240,248,255)
    Note over Orch: Phase 2 — DAG loop
    loop runTaskGraph rounds
        Orch->>Orch: readyExplorerWindow → 收集就绪节点 + CGEC pre-dispatch forced reads
        Orch->>E: dispatchStage(explore) w/ window hint
        E->>Tool: grep / read_file / repo_map / ...
        E->>Tool: emit_evidence per file（同步 grounding）
        E->>Tool: emit_investigation_complete
        E-->>Orch: StageOutput (EvidenceItems / TurnAArtifacts)
        Note over Orch: runAutoVerdicts + drainHypothesisVerdicts
        alt finalize ready
            Orch->>X: dispatchStage(extract)
            X->>Tool: emit_answer_symbol + emit_hypothesis_verdict
            X-->>Orch: StageOutput
            Orch->>Orch: drainHypothesisVerdicts → MarkHypothesis
            Orch->>F: dispatchStage(finalize)
            F->>Tool: emit_answer_document（同步调 GroundCitation）
            F-->>Orch: StageOutput.FinalAnswer
            Orch->>Orch: contract.Check
            alt pass
                Orch->>Orch: Mutable.UpdateTaskResult(DONE)
            else fail & budget left
                Orch->>Orch: requeue finalize + 上游 evidence + RetryHint
            else budget exhausted
                Orch->>Orch: prepend fail-loud warning → DONE
            end
        end
    end
    end

    Orch-->>User: BusContext（每个 task 自带 Result）
```

**写模式（Mode == ModeApply，单次 Auto Pilot 生命周期）**：

```mermaid
sequenceDiagram
    participant User
    participant Orch as Orchestrator
    participant A as analyzer
    participant WA as write_analyzer
    participant P as planner
    participant C as coder
    participant V as verifier
    participant WT as worktree
    participant Tool
    participant LLM

    User->>Orch: REPL typed route=write / /write / /mode write（或 CLI --mode=write）
    Note over Orch: writeGate：write_enabled 显式 false？是则 fail-loud

    rect rgb(245,245,245)
    Note over Orch: analyze（分类器复用；仅读模式字段）
    Orch->>A: dispatchStage(analyze)
    end

    rect rgb(255,250,250)
    Note over Orch: write_analyze
    Orch->>WA: dispatchStage(write_analyze)
    WA->>Tool: emit_write_analysis
    WA-->>Orch: WriteAnalysisIR（kind / scope / risk / phases?）
    end

    opt PlanPath 未设
    rect rgb(255,250,235)
    Note over Orch: runPlanPhase
    Orch->>P: dispatchStage(plan)
    loop soft / hard cap
        P->>Tool: read_file / grep / repo_map / ...
        P->>LLM: 起草 ChangePlan
        P->>Tool: emit_change_plan
        Tool->>Tool: 多步校验 + kind=patch 跑 git apply --check --recount
        alt 通过
            Tool->>Orch: Mutable.SetChangePlan
        else 失败
            Tool-->>P: 失败 Summary（含 conflict snippet 文件片段）
        end
    end
    P-->>Orch: ChangePlan 就位
    end
    end

    rect rgb(235,250,255)
    Note over Orch: runApplyPhase
    Orch->>WT: worktree.Create(MainRepoRoot, traceID, baseDir)
    WT-->>Orch: sess.Path()
    Orch->>Orch: RepoRoot 临时切到 worktree
    opt pipeline_baseline_capture_enabled
        Orch->>Tool: RunTests{}.Execute（pre-apply）
        Tool-->>Orch: BaselineReport → Mutable.SetBaselineReport
    end
    Orch->>C: dispatchStage(apply)
    loop len(TargetPaths) + slack
        C->>Tool: apply_patch({path, kind})
        Tool->>Tool: W1 / W1b / kind 校验
        alt kind=patch
            Tool->>Tool: runUnifiedDiff (git apply --recount，失败回退 patch -p1)
        else create / modify / delete / rename
            Tool->>Tool: os.WriteFile / os.Remove / os.Rename
        end
        Tool-->>C: Success → WriteClosure.MarkApplied；或 Saturation → ShouldStop=true
    end
    C-->>Orch: AppliedSet ⊇ TargetPaths？
    end

    rect rgb(240,255,240)
    Note over Orch: runVerifyPhase
    Orch->>V: dispatchStage(verify)
    V->>Tool: run_tests（runner 自动探测或 LLM 选）
    Tool-->>Orch: Mutable.SetChangeReport
    opt 可选 narrative
        V->>Tool: emit_test_results（FailureSummary；不能覆盖 Passed）
    end
    V-->>Orch: Passed=true ?
    alt Passed=true
        Orch->>Orch: persistPlanStatus(applied)
        alt pipeline_keep_worktree_on_success=true
            Note over Orch,WT: 保留 worktree；plan.WorktreePath 写盘
        else 默认
            Orch->>WT: worktree.DiscardByPath
        end
    else Passed=false
        alt budget > attempts && 非 stall && 非 runner_missing
            Orch->>Orch: prepareVerifyRetry → PlanningHint → reset → runPlanPhase
        else
            Orch->>Orch: persistPlanStatus(verify_failed)
            Orch->>WT: worktree.DiscardByPath（失败路径无条件）
        end
    end
    end

    Orch-->>User: BusContext（PlanStatus + 可选 WorktreePath）
```

---

## 11. 关键设计模式

### 11.1 Turn A / Turn B 双 Agent 分离

> *像调查记者写专题：A 阶段是出去采访（开放工具、消耗预算、累积大量笔记），B 阶段是回办公室关门写稿（不再外出，只能从笔记里挑事实）。两阶段用同一个 LLM 但工具权限差别巨大——记者已经回了办公室就不该再"我去补一个采访"，否则把"今天到此为止的事实"边界模糊掉，不利于审稿。*

调查 explore 阶段混合两种本质不同的活动：**调查**（读文件、收集事实）和**结构化**（组织成机器可消费的答案 slate / hypothesis verdict）。两种活动对 LLM 的上下文预算、工具访问权限和 prompt 压力完全不同。

#### ERM vs Extractor 的职责边界

|  | **ERM**（Turn A 内） | **Extractor**（Turn B） |
|---|---|---|
| **位置** | `internal/agent/explorer_erm.go` | `internal/agent/extractor.go` |
| **关心的问题** | "LLM 还需读哪些文件才能回答？什么时候可以停？" | "Turn A 收集的证据里，哪些是真正的答案？列完了吗？" |
| **输入** | AnalysisIR + 运行中累积的 notes/evidence | Turn A 冻结后的完整 `TurnAArtifacts` 快照 |
| **产出** | 下一步读文件建议 + 停止信号 + β 基线（terminalEvidenceCount） | AnswerSymbols[] + CompletenessClaim + HypothesisVerdicts[] |
| **工具权限** | 完整：read_file / grep / repo_map / emit_evidence | 严格受限：仅 emit_answer_symbol / emit_hypothesis_verdict |
| **LLM 调用次数** | 每轮一次（ReAct loop，可能 3-10 次） | **一次**（ShouldStop iteration >= 2） |
| **运行模式** | 确定性规则（纯 Go，LLM 不参与） | LLM 主导 + 确定性验证兜底（cardinality validator） |

#### 强约束（Invariants）

1. **Turn B 禁止文件 IO**——`extract-skill.ToolSuggestions` 只开放 emit_*，buildToolSchemas 物理裁剪
2. **Turn A 禁止答案面板**——StageOutput.AnswerSymbols 在 Turn A ParseOutput 显式置零
3. **Analyzer 是 AnalysisIR 唯一 writer**——其他 stage 只能 MarkHypothesis；applyStageOutput 只在首次非 nil 时赋值
4. **Turn A 的 StageReport 必须确定性渲染**——renderExplorerStageReport 从 typed slice 产 canonical markdown，不读 LLM 最后一条消息
5. **Completeness claim 必须经 cardinality validator**——基线 max(β=TerminalEvidenceCount, γ=len(MustInclude))，slate 不足降 lower_bound
6. **extract-skill.Prohibitions 禁 emit_evidence**——Turn B 不能侵犯 Turn A 的 evidence 通道

### 11.2 结构化数据贯穿全架构，prose 仅在 LLM 边界

代码层所有层间数据流都是 Go struct，字符串只在两处合法出现 —— LLM 的 prompt 渲染（struct → markdown）和 LLM 回答的重新结构化（tool call → struct）。

| boundary | 数据类型 |
|---|---|
| Orchestrator → Agent | `*AgentContext` + `*skill.Config`（struct） |
| Agent → Tool（请求） | `json.RawMessage` params，受每工具 JSON schema 约束 |
| Agent → LLM（schema） | `[]llm.ToolSchema{Name, Description, Parameters}` |
| LLM → Agent（tool call） | `llm.ToolCall{ID, Name, Arguments json.RawMessage}` → schema decode |
| StageOutput → BusContext | struct 直拷（applyStageOutput） |
| Analyzer → 流水线 | `*AnalysisIR`（深度 typed tree） |
| Turn A → Turn B | `*TurnAArtifacts` + `[]EvidenceItem`（typed） |
| 确定性 chain 排序 | `[]AnswerChain{Item EvidenceItem, Score, StrictOK}` |
| Extractor → Finalizer | `[]AnswerSymbol` + `CompletenessClaim` + `[]HypothesisVerdict` |
| Finalizer → Renderer | `*AnswerDocumentV2` + `Citations[]`（typed Block） |
| Tool → MutableState（emit_* 侧信道） | 每工具有专属 typed setter |

#### 强约束

1. **LLM 的 assistant content 不得 drive 下游代码分支**——任何 `if strings.Contains(lastAssistantMsg, "...")` 都是反模式
2. **跨 stage 数据必须走 StageOutput 的 typed 字段**——不允许 "Agent A 在 assistant content 里埋约定文本，Agent B 解析" 这种 out-of-band channel
3. **新增数据流必须先加 struct 字段**，不许走 `map[string]any` / `json.RawMessage` 逃生舱
4. **Tool schema 是强制的**——新 tool 必须定义 JSON schema，params 必须能 unmarshal 到 struct，失败即拒
5. **确定性渲染优先于 LLM prose**

### 11.3 Merged-window DAG schedule

Analyzer 产出的 TaskGraph 理论上允许 node 级并发调度，但 `runTaskGraph` 把每一轮所有 ready 的非 finalize 节点合并成**一次** explorer dispatch。`readyExplorerWindow` 用 criterion.Eval 求值 EntryConditions 决定节点就绪；contract check fail 时 `requeueValidationTargets` 沿 EdgeValidationFeedback 边只 requeue 特定上游 evidence 节点（非整个 window）。

### 11.4 Shape-guard 保护 pure-read 分支

> *像办公室的水龙头自动停：检测到"上次开了 5 秒没人接水"就自动关——避免空转浪费水。系统这里检测"两次评估输入完全一样、什么都没变"就跳出循环——避免空转浪费 LLM 调用。判断"什么都没变"用一个 8 维指纹（八个数）一秒比对完，不必逐字段细看。*

stopcond.ShouldStop 和 validate 节点的 SuccessCriteria 评估都是 pure functions over `criterion.Env`——相同 env 永远返回相同 verdict。调度器用 `envShape`（八维 int 指纹，O(1) 计算与比较）对每一次 pure-read 检查做 gate：记录上次评估时的 shape，下次 shape 未变就跳过或升级处理。该机制在 runTaskGraph 里解决整类 "predicate 输入是 pure-read + 分支 body 不推进输入 → 热循环" 结构脆弱性，不依赖每个 predicate 自己加 latch。

### 11.5 诚实失败（fail-loud）

> *像考试不及格判卷：阅卷老师不会偷偷给你 60 分让你顺利毕业，而是诚实写"未通过，扣分原因 A、B、C"，把试卷连同评语一起还给你。把决定权留给学生（用户）：要么补考、要么找别的路子、要么承认成绩。*

contract check 反复失败、retry budget 耗尽时，编排器**不会丢弃**最后一次 finalizer 的原始答案 —— 而是在它前面 prepend 一条警告告诉用户答案未通过契约。用户至少能看到模型实际想说什么，再自行判断。

### 11.6 Prior Conversation intent-aware 可见性

> *像医院科室协作：前台分诊看到完整既往病史（包括今天用户问的"那个 panic"指的是上一轮的什么）；但具体科室医生（下游 stage）通常只看分诊单上消歧后的具体名字（"主诉左肩痛"），不必看完整聊天记录——既保护"分诊护士消歧后的事实"作为唯一真源，也避免下游被原始措辞影响。*

REPL `Store.BuildContext` 从 memory 拉上下文，把最近几轮 Q/A 拼进 `Objective` 前缀（`## Prior conversation\n...\n\n## Current request\n...`）。`AgentSettings.PriorConvPolicy` 四值决定 per-stage 可见性：

| 值 | stage 可见性 | 场景 |
|---|---|---|
| `always` | 全部可见 | 历史行为 opt-out |
| `analyzer`（默认） | 仅 analyzer 可见 | analyzer 做实体消歧需 Prior；下游靠 AnalysisIR.entities 拿已消歧的 identifier |
| `continue` | analyzer 始终 + 下游看 IsContinuation 判定 | 连续追问体验：首字符命中 `再/继续/那/more on/elaborate/...` 或首 40 字符是裸代词且不含 CamelCase/snake_case identifier |
| `never` | 全部不可见 | 极端隔离，stress test |

**数据流不变量**：
- Objective 始终携带完整 "Prior + Current" payload —— StripConversationPrefix / SplitConversation 继续工作。policy 只门控渲染，不门控存在
- AgentContext.PriorConvHidden 反义 bool：零值 = 可见
- builder 用 `!ac.PriorConvHidden` 门控 "Prior Conversation (reference only)" 段渲染；"User Request" 永远渲染
- orchestrator.priorConvVisibleForStage 一处 resolve；debug-level trace `[orchestrator] prior_conv: stage=X policy=Y visible=bool`

**关键配套**：analyzer prompt 要求当 Prior 消歧了某个代词时，analyzer 必须把消歧后的具体 identifier verbatim 写进 emit_analysis.entities——这是 `policy=analyzer` 可行的前提。REPL memory store 不受影响（policy 只改可见性，不触碰持久化）。

### 11.7 反过拟合设计原则

- LLM-facing prompt 文本遵循**角色优先、格式无关**原则：用**角色**描述文件（类型定义、核心逻辑、配置/规则声明、入口点），不用文件格式（`*.yaml` / `*.go`）
- 用**通用模式**过滤噪音（VCS 目录、依赖目录、测试文件），不用项目特定路径
- OutputFormat 示例使用**混合语言**（Python / Ruby / TypeScript）的文件路径，强化"只学格式，不学语言"
- 不在 prompt 里硬编码任何特定项目的目录结构、工具名或配置格式

### 11.8 热文件 LOC ratchet（god-file 只降不升）

三个结构测试给热文件钉行数上限，上限=钉定时的实际行数，**只允许单调下降**：

| ratchet | 文件 | 覆盖 |
|---|---|---|
| `TestIRDeliveryHotFileLineRatchet` | `internal/orchestrator/ir_delivery_ratchet_test.go` | `orchestrator.go`、`types/evidence_closure.go`、`scheduler.go` 及每个由 ratchet 链**新建**的 concern 文件（各有自己的行）。既有文件作为搬入目的地时（`retry_state.go` 接收 acceptFinalizeNode、`output_dump.go` 接收 SetOutputDump）**不在表内**、无上限——god-file 释放的预算可在这两处回涨，是记档的意图缺口，不是本表的承诺 |
| `TestActionRunnerLOCRatchet` | `internal/dataquery/loc_ratchet_test.go` | `dataquery/action_runner.go` |
| `TestSourceInventoryConvergence_LOCCeilingRatchet` | `internal/tool/source_inventory_convergence_test.go` | source-inventory 集群（tool / types / sourceinventory 每文件显式上限） |

规则（§40.27 V7-5 / §40.55 裁定）：

1. **唯一合规动作 = 拆 concern**：触限时把一个 concern（一组只被写路径或只被某子系统调用的函数）整体剪切到同包新文件，给新文件加一行自己的预算，并在**同一次改动**里把 god-file 上限降到拆后的实际行数——留下的余量会被下一次提交静默吃掉。
2. **压缩注释 / 删空行 / 剪死代码都不是合规**：这样 god-file 的代码体积不变，只是把 ratchet 想保护的文档面磨掉（4c7a0d0a3 曾以压缩 §29.60 车道注释达标，§40.55 恢复）。三个 ratchet 的失败文案都带同一句话，由 `internal/orchestrator/ratchet_compliance_message_census_test.go` 单源钉死（ratchet 文件名册 `locRatchetTestFiles`，不可读即红；句子必须落在 `.Fatalf`/`.Errorf` 调用的**格式串字面量**里——go/ast 绑定，注释、未用变量、非格式实参都不算；调用的**接收者**须经 parser 对象表解析为 `*testing.T` / `testing.TB` 类型的形参或显式类型局部变量——`fmt.Errorf` 等导入包函数不是 tripwire，字段 / `x := t` 别名 / 其他类型接收者 / 无法解析的名字一律 fail-loud 为未识别接收者；落在 `if false` / `if !true` 常量假守卫体内的 tripwire 是死文本，只在那里带句子是独立红形——守卫之外的可达性不建模，这是按发现即补的具名规避形（§40.50 ①），不是可达性证明）。
3. **不加注释行下限 / 注释密度 ratchet**：行数与注释数是嘈声信号（注释合法地随代码迁移），只作软引导（文案 + 本节），不作硬门。
4. **账本链**：每次收紧在 ratchet 测试的行上追加一条"Tightened A→B after <批次> moved <concern> into <file>"记录；预算**从不上调**（source-inventory 集群保留"DELIBERATE 上调须显式记档"的例外口，因其目标是集群整体收缩而非单文件）。

---

## 12. 为什么不走 RAG

> *本章把"RAG 在代码问答场景下到底差在哪"摊开讲。不是说 RAG 没价值，而是要说明：当目标是"答案锚到字节、可被复核、对错可问责"，RAG 的几个底层假设都不成立。*

### 12.1 先把 RAG 是什么讲清楚

RAG（Retrieval-Augmented Generation）的标准做法有两步：

1. **离线索引**：把代码切块（按文件 / 函数 / 固定 token 数）→ 调 embedding 模型把每块映射成向量 → 存进向量库（pgvector / Chroma / FAISS / Pinecone 等）
2. **在线问答**：把用户问题也 embedding → 在向量库里找余弦相似度 top-K 个块 → 把这些块作为 context 拼进 prompt → LLM 写答案

听起来很自然——召回相关代码 + LLM 写答案。GitHub Copilot Chat / Cursor 的早期版本、几乎所有"chat with your codebase" SaaS 都是这个套路。**但用在"必须可审计的代码问答"场景上，RAG 有一组结构性问题。**

### 12.2 RAG 的 10 条结构性弊端

#### 弊端 1：相似度检索 ≠ 真实关系

> *像图书馆按"封面颜色"找书。两本封面相似的书内容可能完全无关；两本封面差很大的书可能是同一作者的上下卷。embedding 把"看起来像"等同于"语义相关"，但代码里"看起来像"经常误导。*

`class A implements Runnable` 和 `class B uses Runnable` 在 embedding 空间里很近——前者是接口实现关系，后者是依赖关系。问"Runnable 的实现都有哪些"，RAG 召回会混进 B；要把 B 剔出去，要么靠 LLM 二次过滤（耗 token + 不可靠），要么放弃精确性。

代码里这种"字面接近、语义不同"的情况遍地都是：
- `func Foo()` 的**定义** vs `Foo()` 的**调用** vs `// see Foo` 的**注释提及**——三者 embedding 距离接近，关系本质不同
- `Config{Timeout: 5*time.Second}` 的**值** vs `Timeout = c.Timeout` 的**读取** vs `c.Timeout = ...` 的**赋值**——三者文本几乎一样
- 同名 struct 在不同 package（`pkg/a.User` vs `pkg/b.User`）——embedding 不区分 package scope

embedding 训练时是按"自然语言相似性"训的，没把"调用 / 定义 / 实现 / 提及"这种代码 typed 关系作为信号。**做"找最像"它擅长，做"按 typed 关系找"它先天不擅长。**

#### 弊端 2：Top-K 不能表达"完整集合"

> *用户问"项目里所有 HTTP handler 是哪些"，期望答案是 12 个全列。RAG 默认 top-5 给前 5 个像的；K=20 给前 20 个但混进 8 个不是 handler 的；K=∞ 不现实。*

枚举类问题（"列出所有 X" / "几个 Y"）对 RAG 是结构性难题。三个出路都不好：

- **K 太小**：少召回，答案漏掉真实 handler——用户根本不知道少了
- **K 太大**：多召回，混进无关代码——LLM 要么按"prompt 里出现"全报（错），要么按它自己的判断过滤（不可靠）
- **结构化二次过滤**：把召回结果再交给图谱 / AST 验证——但这等于承认 embedding 召回不够用、要换路径

codrax 走的是图遍历：`Graph.ImplementersOf(interface)` 直接确定性返回所有实现者，`FileIndex` 找出所有 HTTP handler 注册——结果带完整性保证，不被 K 截断。

#### 弊端 3：Absence 表达不出来

> *RAG 的本质是"返回 top-K 最像的"——它**永远会返回什么**。这意味着对"不存在"的问题，它会编造存在感。*

用户问 "X 这个 config key 在哪生效？" 如果代码里根本没有 X：
- RAG 召回 top-5 个**最像 X 的** chunk（可能是 X' / Y / Z 等）
- LLM 看到 5 个相似 chunk，倾向于回答"X 在 X' 的 path 生效……"——把"找不到"变成"找到了类似的"

这种"silently fabricated existence"是 RAG 在代码场景下最危险的失败模式之一：**RAG 给不出 'no result' 信号**，永远召回 top-K，LLM 永远会有素材可写。

codrax 的 evidence 系统有 `ScopeNegative` 和 `ScopeCrossfile`（forbidden assertion）专门表达 absence——一个 evidence item 可以 verbatim 记录"我跑了 grep 这个模式，repo 里 0 命中"，answer document 的 `MissingRequestedRoles` 字段把这种 absence 渲染成显式句子。

#### 弊端 4：跨文件多跳推理走不通

> *像问"为什么 Foo() 返回 nil？" —— 答案是"A.go:42 调用 X → B.go:88 X 检查 cache 失败返回 default → C.go:120 default 是 nil"。这是三跳，每跳一个文件，跨文件的关系才是答案本身。*

RAG 召回单 chunk。跨文件推理要么靠：
- **召回 N 个相关 chunk 同时塞 prompt**：LLM 自己拼关系图，概率性正确，长链尤其差
- **多轮 retrieve-then-reason 循环**：每跳召回一次——但召回器没有"我已经走到链的哪个位置" 的状态，每轮都从头算相似度

codrax 的 Answer Chain 是显式 typed 多跳数据结构（`identifyAnswerChains`）：从 evidence pool 出发，按"调用链 / 注册→使用 / 配置层级 / 返回值传递"几种典型模式构造 multi-hop chain，按确定性多键排序后呈现。第几跳、跳之间的关系、每跳的 file:line——全部有 typed 字段，validator 能逐项检查。

#### 弊端 5：embedding 索引必然会 stale

> *仓库每次 push 都得重建一遍索引，否则查的是旧代码。**索引重建成本高 + 时间窗口里答案都是错的**。*

embedding 索引的 staleness 不是小问题：
- **重建成本**：百万行代码切块 + embedding（按 OpenAI text-embedding-3-small $0.02/M tokens 算，几百到几千美元一次）；本地模型要 GPU
- **增量更新难**：embed 整个 repo 容易，找出"哪些文件变了 + 重 embed 哪些块" 需要 diff 跟踪 + 块边界对齐——chunking 策略变了或文件 rename 时，增量更新就失效了
- **多分支**：每个 feature branch 都要独立索引 vs 共享 main 的索引但答 feature 分支的问题——两难

codrax 的 repomap 用 tree-sitter 现解，per-Run 现建（首次几秒到几十秒，后续走 cache_dir）。磁盘加载路径每次调用都做内容 hash 核账，所以从盘上来的图永远反映当下代码；真正的 staleness 窗口只在**内存复用**（LRU 常驻 sub-repo 图、scoped projection 等不重跑核账的路径）——repo_map 输出头部的 `[Repo Map Index: source=…]` banner 把 full_scan/cache_hit/incremental/in_memory_reuse/scoped_projection 状态对模型可见，复用态附带 read_file/grep 复核提示；REPL `/repos refresh` 主动丢弃 LRU 常驻图。代价是首次启动慢一点，但磁盘路径的**所有结果都是当下代码的事实**，内存路径的偏差被显式标注。

#### 弊端 6：黑盒相似度没法审计

> *RAG 召回了一个 chunk，相似度 0.87。这个 0.87 是哪来的？为什么是 0.87 不是 0.91？被它召回意味着什么？—— 没法解释。*

embedding 相似度是单一标量，不告诉你"为什么这个 chunk 比那个相关 0.05"。代码场景下这是真问题：

- 用户答案错了，运维要追责——chunk B 被召回是 LLM 错读了，还是召回错了？说不清
- 同一个问题不同时间答案不同——是 embedding 模型升级了？K 改了？块边界变了？没法定位
- 想"这个 chunk 不该被召回，加 negative example" —— embedding 是 frozen model，加不进去

codrax 的每条 evidence 有结构化标签：`GroundingTier`（T1 line_text / T2 symbol_table / R1-R5 recovery / ungrounded）+ `GroundingNote`（人类可读的"我是怎么落地的"）。运维 / 调试时按 tag 一查就知道哪条是 LLM 自己读的、哪条是 grounder 修复的、哪条根本进不了 citation 池。**每一步可解释 = 出错时可追溯 = 系统可改进**。

#### 弊端 7：Citation 锚不到字节

> *RAG 给 LLM 几页"主题相关的内容"，让 LLM 写答案。LLM 写"参见 Foo.go:42"——这一句话里的 `Foo.go:42` **不一定是召回的内容里真存在的位置**。LLM 是从相关 chunk 里"提炼"出来的，可能 hallucinate。*

RAG 的 chunk 携带 file path 和大致行范围（chunk 的起始行）；LLM 在 chunk 文本里"看到" `func Foo() {`，然后在答案里写"Foo 定义在 Foo.go:42"——但 chunk 是从 line 30-80 切的，"42" 是 LLM 自己 + 估计的。引用错位是常态。

codrax 的 `ground.GroundCitation` 强制每条 citation 走 7 层校验：T1 要求 LLM 真在 read_file 时看过那一行 ±2 邻域（同步从 read_file gutter 数据库查）；T2 要求 repomap 结构匹配；R1-R5 是 fallback 恢复路径。任意一条 citation 在 7 层全 miss → 丢出 citation pool 进 "Unverified Leads" 段——**永远不会出现"模型说在 line 42 但 line 42 实际是别的内容"**。

#### 弊端 8：Chunking 策略两难

> *按行数切？跨函数边界。按函数切？大函数撑爆 chunk size。按文件切？大文件超 token。每种切法都有 pathological case。*

RAG 必须 chunk，因为 embedding model 有 max length，prompt 也有 budget。但代码的语义边界不规则：

- **按行数切**（最常见）：一个 200 行的函数被切成 10 块——同一函数的 import 在第 1 块，定义在第 3 块，关键判断在第 7 块。问"Foo 函数为什么会 nil deref" 时召回了第 7 块，但 import 和签名信息不在召回结果里
- **按函数切**：100 行的函数是一块——超 embedding model 长度，要么截断（丢信息），要么用更大模型（贵）。函数嵌套（lambda / 闭包）边界模糊
- **按文件切**：大文件超长。每个 chunk 一个文件，召回粒度太粗，问"timeout 在哪定义" 把整个 1000 行 config.go 都返回回来，全是噪音
- **重叠切片**：每块和邻块共享 N% 内容，避免切到中段——存储 / embedding 成本翻倍，召回还可能多次返回同段

codrax 不切代码——repomap 是按 typed 实体（symbol / file / package）建的索引，explorer 调 read_file 时按用户行号读真实文件，不需要"块"这个抽象。

#### 弊端 9：问题家族异质性吃亏

> *"为什么 panic"和 "列出所有 handler"和 "默认 timeout 是多少"是三种本质不同的问题。RAG 用同一组 top-K + 同一个 prompt 模板套全部，注定有些类目效果差。*

RAG pipeline 是同构的——任何问题都走"embed → retrieve top-K → stuff prompt → ask LLM"。但代码问题异质性极大：

- **根因类**："Foo panic 怎么发生的" → 答案需要按时序的 cause chain
- **枚举类**："列出所有 X" → 答案需要完整集合 + 每条 file:line
- **配置追溯**："X 这个 key 默认 / 配置 / 运行时各值是多少" → 答案需要 layer-aware 表
- **架构理解**："这个模块是怎么组织的" → 答案需要 component diagram + 各组件的 role
- **路径查找**："消息从 X 怎么到 Y" → 答案需要多跳 call chain

每种问题对答案的 shape、citation 数量、必填 facet 都不一样。codrax 的 8 种 QuestionFamily + 对应的 RequiredBlocks 合同 + family-specific scenario template——每种问题走自己的模板，答案 shape 强制规范。RAG 没有这层 routing，要求 LLM 自己适配——结果是某些类目效果好（像简单查找），某些类目效果差（像枚举 / 多跳 / absence）。

#### 弊端 10：写模式根本用不上

> *embedding 相似度对"该改 line 42 而不是 line 56"这种精确决策完全无能为力。RAG 是给"读问题写答案"设计的，"修改代码"是另一套。*

写模式（plan / apply / verify）需要的是 typed 工程理解：哪个函数定义在哪、签名是什么、调用者是谁、import 关系。RAG 召回若干"内容相似" chunk 给 LLM 让它"自己想清楚怎么改"——结果是：

- LLM 在 chunk 文本里看到的行号可能是 chunk 起始行 + 偏移，不是文件真实行号
- 跨文件改动（A 里改函数签名 + B / C / D 里改调用点）需要图遍历，RAG 只召单点
- patch 怎么 apply、apply 完测试怎么跑——RAG 不管这些

codrax 的写模式有 typed `WriteAnalysisIR` + planner 看 `repomap.Graph` + apply_patch 物理只接受 `{path, kind}` 字段防 LLM 转抄 + worktree 沙箱 + 12 种 runner 自动 verify——这一整套是专为写场景设计，跟 RAG 的"召回相似上下文" 是不同维度的工作。

### 12.3 codrax 借用了 RAG 哪些思路

不是把 RAG 全砍掉。**部分思路 codrax 仍在用，只是定位不同**：

| RAG 做法 | codrax 怎么用 | 区别 |
|---|---|---|
| 离线索引便于在线快查 | repomap 用 tree-sitter 建 typed Graph index（`internal/tool/repomap/`） | typed 索引而不是向量；按 symbol/file 名查比 embedding 准 |
| 召回相关候选 | explorer Phase 0 broadly scan：repo_map + grep + list_files | 召回结果只是"该看哪"，不是"答案在这"——LLM 必须真去 read_file |
| TF-IDF 风格关键词权重 | Required Files 排序、entity ranker | 参与排序但不决定 citation；citation 必须经 grounding |
| chunking 长上下文 | tool-history pruning（`pruneToolHistory`） | 修剪历史只为控 context 预算，不影响下一轮召回逻辑 |

**核心差别**：RAG 把召回结果**直接当 ground truth 喂 LLM**；codrax 把召回结果当 **导航辅助**——LLM 看完导航还要真去读文件，事实必须再读再核才进 citation 池。

### 12.4 RAG 在哪些场景仍然合适

不是说 RAG 一无是处。它在另一类场景下是**最优解**：

| RAG 适合 | 原因 |
|---|---|
| 大语料、用户问句的关键词覆盖差（如客服问答 / 文档问答） | 自然语言相似度恰好是首要信号，"找最像" 等于"找答案" |
| 答案不需要 file:line 锚点（如政策摘要 / 概念解释） | 召回 + summarize 即可，不要求字节级可审计 |
| 知识更新慢（每周 / 每月 reindex 可接受） | 索引 staleness 不构成核心风险 |
| 答案是 prose 不是 facts（如风格建议 / 设计感想） | LLM 的 generative 能力本身就是产出主体 |

代码问答恰好不在上面任一格。对"代码 + 必须可审计 + 必须锚到字节" 这条赛道，RAG 的弊端会逐条暴露。codrax 选 typed pipeline + grounding-first，是直接奔着这条赛道去的。

---

## 13. 运行时子系统

### 13.1 internal/logging — 分级 + 多进程安全的日志

leveled logger（error / warning / info / debug），写到 `logs/codrax-YYYYMMDD-HHMMSS-mmm-<pid>.log`，4 MB rotation + `log_max_files` 文件 retention（默认 7）。每次进程启动开**新的** PID-stamped 文件；retention sweeper 解析文件名里的 PID，owning process 仍存活时跳过删除。PID liveness 检查在 Unix 上用 `syscall.Kill(pid, 0)`，Windows 上用 `OpenProcess` + `GetExitCodeProcess`（`pid_{unix,windows}.go`，`//go:build` 分发）。

Debug-gated `[diag ...]` trace 在 `BaseAgent.Execute` 里 dump 完整的 ReAct 循环（initial prompt、assistant turns、tool results、stop reason），`-log-level debug` 打开。

### 13.2 internal/memory — 多轮 REPL 记忆

> *像随手记笔记本：最近几张活页（recent turns）原话存档；写满了就把最老那张交给秘书（LLM）压成"3 月 5 日讨论了 X 项目，关键词：A/B"这种摘要塞进总目录（MEMORY.md），原话仍存档案室能反查（full_ref）。下次提问时按摘要 + 关键词检索相关历史。*

Recent turns 存内存 + 磁盘上 verbatim 的 `memory/turns/<id>.md`，其中 `<id> = turn-<unix-nano>-<pid>`。Recent buffer 超过 `memory_max_recent_turns`（6）或 `memory_max_recent_bytes`（20KB）时，最老的 turn 被 LLM summarize 成 `{topic, keywords, summary, full_ref}` 条目 append 到 `memory/MEMORY.md`。

**跨进程安全**：

- `MEMORY.md.lock` 是 per-operation flock，shared lock 用于 loadIndex / BuildContext，exclusive lock 用于 appendIndexEntry / Clear / compactOldest。每次操作 acquire lock 后重新 load `s.index` 保证 peer 写入立即可见
- `.instance.lock` 是 lifetime shared lock，做 presence detection：`NewStore` 试一次 non-blocking exclusive —— 成功说明唯一 Store，可安全跑 `loadOrphanRecent` 恢复崩溃 session 的 tail；失败说明有 peer，跳过 orphan recovery
- Turn ID 带 PID 保证两个进程不会在 turn filename 上碰撞
- Windows 的 LockFileEx / UnlockFileEx stdlib `syscall` 不导出，`lock_windows.go` 通过 `syscall.NewLazyDLL("kernel32.dll")` 手动调用

**Per-Kind 检索策略**：5 个 Kind（chitchat / shell / pipeline / plan / default）每个含 5 字段（`session_pin_count` / `recent_body_chars` / `compacted_match_cap` / `entity_score_mul` / `refs_chain_depth`）。`types.DefaultMemoryKindPolicies` 是真值源，`internal/memory.policyFor` 在其上叠 yaml override。共 17 个原 hardcode 数全部暴露成 `memory_policy_*` 嵌套字段。

### 13.3 internal/repl — 交互式 REPL

逐行读取，用 `Store.BuildContext` 把历史对话 prepend 成 `## Prior conversation\n...\n\n## Current request\n...` 注入请求字符串——零修改 BusContext 或 Agent。Slash command 分两组（每条都支持 `\` 前缀别名，如 `\exit` ≡ `/exit`）：

- **通用**：`/exit` `/quit` `/help` `/version` `/history` `/clear` `/compact` `/log` `/htrace` `/atrace` `/paste` `/chat` `/env`
- **写模式**（需 `write_enabled: true`）：`/mode` `/plan` `/approve` `/reject` `/workflow` `/verify` `/worktree` `/merge` `/baseline` `/phase` `/pitfalls`

`slashCommands`（`internal/repl/input.go`）驱动 Tab 补齐面板；`replCommandAliases`（`internal/types/conversation.go`）是 `NormalizeREPLCommandAlias` 唯一来源，`Loop` 先归一再派发给 `handleSlash`。两个列表的漂移由结构性测试 `TestSlashCommandsMatchCanonicalRegistry` + `TestHandleSlashDispatchMatchesRegistry` 固化——任一新 `/xxx` 的 case 没同步到 `replCommandAliases` 都会在 `go test` 时 fail-loud。

`/help` 默认渲染任务优先的精简入口,突出自然语言目标、写模式 Auto Pilot、日志/trace 附加和少量恢复提示；`/help all` 才渲染由 `slashCommands` 自动生成的完整命令/子命令表。这样保留 autocomplete/dispatch 的完整性,同时避免把高级写模式审计命令作为日常心智负担。

**`/chat <message>`**：绕过 analyze→explore→extract→finalize 流水线。memory 已接入时走**有界 2 轮 ReAct 循环**——第 1 轮 LLM 拿到 `recall_memory` / `list_memory` 工具描述，可选调一次查"我们之前聊过 X 吗"；第 2 轮（无工具）综合答复。LLM 不调工具就退化为单次 `adapter.Chat`。两个数值旋钮 `chitchat_recall_default_limit` / `chitchat_recall_max_limit` 夹在用户传给 recall_memory 的 limit 上。配合 `chitchat_classifier_enabled`（默认 true）每轮 REPL 前跑一次廉价 LLM 分类器，判为 chitchat 的轮次自动走此路径。想省成本就把 `chitchat_classifier` 在 `providers.yaml` 路由到小模型；想关就设 false 或启动时加 `--chitchat-classifier=false`。失败路径：responder 错 → print warning + 不写 memory；classifier 错 → 回落流水线（fail-safe）。

**`/log` 子命令**：`/log <path>` 从文件载入 / `/log`（无参）进入粘贴模式以 `/end` 结束 / `/log clear` 丢弃 / `/log show` 预览前 20 行。attached log **跨 turn sticky**（用户通常同一条 panic 分多个问题问），只有显式 `/log clear` 或覆盖式 `/log <path>` 替换。`/clear`（清 conversation 历史）不动 attached log。`/htrace` `/atrace` 是平行通道。

**自动分类前的命名输入导航（HMC §221）**：CLI/REPL自动分类共享当前问题中已有路径的内容/schema探测，原始问题不改、不形成sticky附件，也不覆盖模型的合法typed路由；显式模式不变。已知原生二进制头、通用量测/进程量测/CPU状态频率的最小SQLite schema只提供reader/view候选，不声称已读到记录。探测不写`RuntimeArtifactPreflight`、`TraceMaterial`或`TraceQueryReady`，不建立来源—窗口绑定；真正读取仍需原协调器及`trace_query`准入。现有任意`.data`路径不因软导航获得Trace身份。代码内独立预算最多8源、总2秒、单文件32MiB；活跃WAL、超限、变化、取消或未知内容退为unknown，既不是data lane的`source_oversized`硬拒收，也不是LLM超时/降级。探测子ctx不传入模型调用。

**原生读取与通用数据职责（HMC §222）**：分类system与工具schema共用一份职责说明，当前命名输入user上下文只携带候选JSON，不重复路由规则。读取原生运行时记录、值、区间、计数和统计均走已有分析管线的原生reader，不要求用户同时提出根因诊断或源码问题；普通支持的数据集清洗、join、计算、转换仍走data，已有答案转格式仍走local。SQLite只是容器，表格等输出形式也不单独决定路由。`investigate`/`artifact`/`needs_data_access`的说明保持同一边界；无新路由字段、硬覆盖或准入权限，实际模型决策仍需真实评测验收。

**命名原生输入的分析后交接（HMC §223–224）**：当前analyzer的typed外部观察策略成立后，复用同一有界内容/schema探测及稳定runtime anchor，补识别原问题已有文件（含无Trace后缀的`.data`）。候选先在局部profile等待原`TraceInputPreparer`实际准备、完整查询准入与来源代次复验，通过后才并入现有`RuntimeArtifactPreflight`，由现有真实Explorer动态schema开放原生工具。一般输入保持全部成功的原子边界；§224合法双侧comparison独立于源码许可，按精确两原件/各自窗口保留逐侧结果，失败不冒充健康侧已执行。它不授`TraceQueryReady`、不粘为附件、不扩大父目录权限，也不从普通业务SQLite推定Trace；取消仍传播，探测预算不成为模型或准备超时。非显式逐源窗口及完整双侧答案能力仍另验收。

原生取数到成文的非空调查判定复用当前`ObservationLedgerInput`及原生publication收集规则：实际单/双侧结果须有当前consumer、源代次和已接受窗口内的有效原生表，才能避免旧“零读文件=空调查”回退。普通成功标记、仅取数状态、过期或跨运行凭证不替代事实；合法0值和已执行的空表仍是查询产物。此判定只解决是否有调查材料，不授完整性、缺失证明或因果权限，不把`trace_query`名字直接加入旧源码工具白名单。

准备源的私有凭证与可导航view列表分开：有准备材料的当前查询即使只产缺测表、没有推荐view，也保完整原件/派生物校验；原件换代后不得退回仍有效派生文件的弱物理replay。现有导航resolver仍要求非空view列表，序列化结果不能恢复私有凭证。单侧仍复用原有可重放窗口资格，无窗全Trace的新增当前源凭证不在本接缝范围；双侧沿现有pair材料凭证。

**脚本输入所有权**：非TTY提示、粘贴和运行期输入共用一个终身scanner/pump，按独占消费权交接，停止与队列转移原子化；旧/重复停止不能吞下一轮命令。取消后先等本轮返回，再处理后续输入。普通排队最多32条及`max(8MiB, 配置单行上限)`累计字节，溢出有精确丢弃披露，仍可接收取消；单行上限各入口一致，非EOF读取错误不当成功退出。关闭只撤销交付、不关闭借入reader，唯一阻塞Read可能等调用方输入/EOF。真实Run另提供`PrepareRunCancellation`，串行调用者按预留→Run或放弃→release使用专属句柄，预读取消不落在token初始化空窗，旧句柄不能取消新Run。无预留的CLI/TTY取消路径保持原形。

真实CLI `runREPL` 用现有终端检测区分 stdin：管道及文件重定向将同一借入 `os.Stdin` 传给 `Config.In`，进入上述脚本输入所有权，不增加第二层读取/缓冲或回退打开 `/dev/tty`；TTY保持 `In=nil`，继续原生交互。此接线不改变REPL排队、EOF、取消或写权限策略；关闭/出错的非TTY输入仍保原读取错误，不伪装成交互或成功EOF。

**REPL文件Trace准备（HMC-17.4）**：默认`/htrace <path>`和`/atrace <path>`使用`traceinput.Begin→Commit/Discard`，自动准备受支持二进制并保留完整查询材料；文本和bundle走同一边界。准备前检查runner能携带原始预览、来源和完整材料，不能静默缩成预览。准备期是本地非LLM操作，不预留/取消runner、不收发旧steering、不重置用量，不增加模型墙钟超时。独立ctx的取消与Commit+附件tuple发布同锁，原文setter先撤旧收据，typed setter最后发布新收据。脚本`/cancel`、TTY键入`/cancel`、ESC与SIGINT只取消本次准备；bracketed paste中的同形文字仍是数据。停止/排队转移在操作锁外，防输入锁与取消锁倒序。

失败/取消不改旧附件，也不自动用旧附件回答随后输入（含同步失败后尚未读到的脚本行）。明确失败状态在Loop和dispatch入口暂存问题，最多32条/8MiB，溢出披露；准备成功、`/htrace keep`明确沿用旧附件或`/htrace clear`清空后恢复。等待确认期间只立即接受`/htrace`、`/help`、`/cancel`和退出命令，其余输入保持原命令/数据属性排队；直接Run恢复通道也拒绝绕过。完整文本沿schema1持久化，转换/bundle/截断预览沿schema2要求重新附加原件。SIGTERM或二次Ctrl+C在本地准备期先等拥有权限的撤销/输入交接完成再退出，不以固定短超时跳过回滚；不是无界延长模型响应等待。

**写模式命令**：详见 §8。日常入口是自然语言目标、`/write <目标>`、或 sticky `/mode write` 后继续描述目标；这些都会进入 Auto Pilot。安全可继续的 active workflow 自动续跑,状态卡/启动 banner 用 `WriteWorkflowNextActionView` 回答“是否需要用户动作”。`/plan show` 渲染 unified-diff 预览（per-change 4 KB、总 16 KB 上限），属于高级审计入口；`/approve` 只处理 high-risk `Status == pending_approval` 的 plan/batch，触发第二次 Run 带 `Mode = ModeApply` + SetPlanPath,审批提示携带 run/batch/plan/fingerprint；没有显式 plan id 时会先绑定 active batch 的 typed `PlanID`；`/reject [reason]` 把 plan 标记为 rejected 并记入 memory（`memory.KindPlan`），若命中 active workflow batch 只把该 batch 标为 blocked、run 仍保持 in_progress；`/workflow show/list/clear` 读取 `.codrax/plans/workflows/` 展示或清理 active write workflow，`/workflow resume` 仅用于手动选择保存 run 作为恢复对象，`show` 没有 active write workflow 时回落到 operation workflow；`/verify [plan-id]` 对 `Status ∈ {applied_pending_verify, applied, unverified, verify_failed}` 且有保留 worktree 或 recovery ref 的 plan 重跑 ModeVerify；`/worktree list / discard <plan-id>` 管理保留下来的 worktree；`/merge` 触发 worktree.MergeIntoBranch；`/baseline` 显示当前 baseline；`/phase` 显示活跃 workflow run 的 batch 阶段视图（无活跃 run 时只读回落遗留方案组）；`/pitfalls` 列出 active pitfall。

### 13.4 internal/tool/blob — Tool 输出落盘

per-process blob 存储。Session dir `<CWD>/.codrax/blob/<timestamp>-<pid>/`，assigned 到 `BusContext.WorkDir`。`PruneBlobSessions` 在启动时按 `blob_max_sessions` 保留最近 N 个，存活 PID 的 peer session 永不删。设 `blob_max_sessions: 0` 回退到 per-trace `os.MkdirTemp` + `RemoveAll`。

工具结果超过 `blob_max_inline_bytes`（默认 32 KB）落到 WorkDir，只把 head/tail preview 塞进 LLM 上下文。Agent 想看全文就 `read_file` 指向 `RawRef`。

### 13.5 internal/render — 事件流 + CLI 渲染

| 文件 | 职责 |
|------|------|
| `event.go` | Event struct（Kind, Timestamp, TraceID, Agent, ...) + 事件类型（PipelineStart/End, StageDispatch, AgentReasoning, ToolCall, ToolResult, AnalysisReady, TaskNodeStart/End, ...） |
| `renderer.go` / `renderer_dock.go` | CLI 渲染器（pterm.Area + 实时事件消费）+ docking station（双行状态栏） |
| `answerdoc.go` | AnswerDocumentV2 → markdown 渲染器，block-kind-aware，多语言（zh/en），code block 语法标记，citation pool 渲染 |
| `mermaid_render.go` | Mermaid 内嵌预览与保原文降级：实际解析失败、适配器耗尽等遵循L7，改为text fence并加`# ⚠ <reason>`；未尝试渲染的已知不支持图型保留9ec4bf01的`# ·`兼容说明，两种出口分别测试，不将错误冒充成功。 |
| `apply_authority_hedging.go` | drift-bounded 答案的权威标注渲染（`[hedged]` / `[historical]` / `[illustrative]` 带状） |
| `cjk_adapter.go` / `wrap_by_display_width_test.go` | CJK 字符等宽显示 / 换行宽度计算 |
| `dock.go` / `dock_state.go` / `tty_preview_area.go` | 终端实时预览（finalizer 流式 summary 提取） |
| `status_blocks.go` / `status_classify.go` / `status_messages.go` | 状态消息分类 + 多语言文本 |
| `diff_color.go` | unified diff 着色 |

**响应语言**：`-lang`（默认 `zh`）→ `orchestrator.SetLanguage` → `BusContext.Language`/`AgentContext.Language`。具体语言配置锁定回答语言，不因问题使用另一语言自动切换；`auto/follow` 跟随问题，`off/none` 关闭语言指令。成文中英渲染与系统附注的结构化语言来源见§6.8；原始标识符、路径和引文不翻译。

**Thinking 输出截断**：CLI 单次运行和 REPL 都通过 `EventAgentReasoning` 渲染模型 thinking。`thinking_truncate` 默认 `false`， durable thinking 行完整打印；设为 `true` 时恢复 legacy 的 1-2 句 / 200 字符摘要。这个开关只影响终端持久输出，不影响 live dock 的固定宽度一行预览。

### 13.6 internal/mcp — MCP（Model Context Protocol）外置工具桥

可选 MCP server 接入：在 `codrax.yaml :: mcp_servers` 配置，默认空。空配置时 MCP 不改变 prompt、tool schema、dispatch 或 ObservationLedger 行为。当前实现支持 stdio server：进程启动后通过 JSON-RPC `initialize` / `tools/list` / `tools/call` 交互，调用有超时、进程关闭和大输出 blob 保护。

工具名对模型命名空间化为 `<server>__<tool>`，只在 explorer / sub-explorer 的 `StageExplore` 暴露；analyzer / extractor / finalizer / write pipeline V1 不直接调用 MCP。MCP 调用结果统一写入 `MCPResponse`，再进入 `ObservationLedger{origin=mcp_resource}`。它是外部观测，不会进入当前源码 citation / ground 池。

资源通道只允许读取 server 已通过 `resources/list` 枚举过的精确 URI：`mcp_read_resource(uri=...)` 不拼接、不解析、不猜 URI。`prompts/list` 和 resource metadata 会作为 "External Guidance (MCP)" 追加给探索类 agent，并明确标注为外部不可信建议；模型必须通过 MCP 工具返回的行/资源-backed 结果再把它当证据使用。

MCP typed line support 是可选协议：server 若返回 `version:"codrax.mcp.observation.v1"` 或 `application/vnd.codrax.observation+json` 的 JSON envelope，Codrax 会把其中 `resource_uri` / `line_start` / `line_end` / `row` / `json_pointer` / `selector` 投影成一条或多条 `mcp_resource` observation。普通文本和普通 JSON 不会被正则猜行号，避免把外部散文误当行证据。

### 13.7 internal/tracediag — `--tracediag` 零 LLM 确定性收集模式

**原生抓包与精确端点**：v1/v2 静态步骤 `{label: endpoint, view: packet_flows, packet_target_ip: "192.0.2.1"}` 与 `trace_query`、目录计划共用原生抓包统计。该可选字段只接受单个 IPv4/IPv6 字符串，不接受空值、端口、区域或网段。脚本回显原参数，执行传解析后的地址给 `StreamPacketQueryForTarget`，不经调度 Trace 的窗口或线程继承。目录将规范地址写进查询对象和执行参数，并用抓包版本核对原件。先按源或目的地址匹配（同包最多一次），再分组和限制预览；命中、明确不匹配、地址不可判定是同一总体的互斥分类。省略才表示全件。命中为空时包数及两种字节和为 0，首末时点未知；不能改用全件作目标，也不能把端点当进程、连接、调度因果或跨钟见证。

**B1713 数值条件镜像**：静态 Step 同样接受 `event_field_filters`，经本地闭合 YAML DTO 映射到引擎共享验证/谓词，参数回显使用精确字符串整数。新 Step/DTO 字段和输出叶子逐项渲染处置后重钉，工具→脚本跨面 census 同批更新。示例 `examples/tracediag/collect_jank_events.yaml` 查询 `jank_frames >= 2`；可组合帧数范围、appid、原生纳秒条件及原有外层时间/物理行范围。不支持把原生时钟猜成调度时间，也不从清单自动加冕根因。

**原始事件名镜像**：工具与静态Step均接受`event_names`，仅用于`event_search`，同经引擎验证为最多16个、区分大小写、保留名称字节的精确OR集合；与其它筛选AND。`event_types`继续表示原有归一化类别，历史RQ/BIO等别名不改语义。marker名称是`tracing_mark_write`等载体，不是业务区间标签；业务标签仍用`pattern`/`span_name`。参数、结果和最终事件清单均保留名称合同，不以搜索行数冒充IO请求数或速率分母。

客户回访取证命令簇（裁定=campaign 账本 §28.12/§28.13，自动补采窗演化=§29.30）：

```bash
codrax --tracediag <script.yaml> --trace <trace> \
  [--trace-flavor auto|harmony_hitrace|android_atrace|generic_ftrace] \
  [--trace-window <start_s>..<end_s>] [--trace-tid <tid>] [--out report.txt]
```

- **纯读、零 LLM**：完全旁路 initApp / LLM 管线（无 providers.yaml 需求，不触 L1 读管线字节恒等）；只 import tracequery 引擎消费，报告渲染在本包自建证据面。
- **脚本**：strict YAML（仅 yaml.v3，未知字段 fail-loud）。v1=静态步骤（label/view/pid/thread/window/line 区间/pattern/patterns/event_types/trace_mark_actions/max_lines；`patterns` 为 event_search 专属 typed OR 字面量集，与 LLM 工具 `trace_query.patterns` 同经引擎 `tracequery.NormalizeEventSearchPatterns` 单源校验——去空白、大小写不敏感去重、≤`EventSearchPatternLimit`=16，非 event_search 视图 fail-loud；报告「参数:」行以 `patterns=["a","b"]` 回显）；静态过滤字段与工具 event_search 参数面一一镜像，由 `internal/tool` 跨面 census（`TestTraceQueryEventSearchParamsMirroredInTraceDiagStep`：工具 schema 属性 → 镜像/工具专属双闭集名册，未识别属性 fail-loud）与本包参数面指纹 pin（`stepParamSchemaPins` / `TestStepParamSchemaPinned`：Script 可达的每个 yaml struct 必钉，可达闭包按 yaml.v3 解码器自身规则走查——`tracediag.YAMLFieldKey` 单源：未标注导出字段按小写字段名解码、`yaml:"-"` 跳过、`,inline` 展平，容器 ptr/slice/array/map 键值全部解包；interface 字段与外包 struct 属不可指纹形 fail-loud；`TestYAMLDecodedStructClosureSelfRed` 逐形自红；工具侧跨面 census 的 Step 键集同经 `YAMLFieldKey` 派生）双向钉死（V11-2，colleague_merge_audit §40.58）；v2=受限 typed `discoveries` + `windows_from.discovery` 自动窗发现/fan-out（closed strategy registry，当前 `pairing_integrity`；不开放 JSONPath/模板字符串/prose 解析）。v2 模板以 `inputs.window/tid: required` 声明输入：`--trace-window` 只写 `defaults.window`（显式 step/discovery 窗保持权威），`--trace-tid` 只注入声明 `pid_from: tid` 的目标步骤（raw IO/WQ/DMA/trace-mark/unknown 车道不绑定，保住 IRQ/kworker 对端）；漏传 fail-loud，不产伪报告。
- **预算与诚实披露**：步行数帽默认 800 硬帽 1000 + 总帽，截断两侧如实披露；报告头带版本/flavor/窗口/provenance（basename-only 脱敏 + 主工件字节级 sha256 对账）。
- **失败语义**：冲突 flag fail-loud；discovery/step 失败 → 非零退出码，独立步骤仍继续执行；`--out` 走 temp+rename，失败不碰旧报告。
- **出货模板**：`examples/tracediag/`（collect_format_census / collect_open_gap_witness / collect_io_pairing_witness / collect_berlin_pairing_witness / collect_cap2 / collect_g12 / collect_d10 / collect_acceptance_snapshot）。回访命令与回传规则见 `docs/design/trace_analysis_open_gap_ledger_20260710.md`（统一采集与回访命令节）+ `docs/design/trace_witness_collection_playbook_20260710.md`。

#### 13.7.1 `trace convert --diagnostic-report` — 单次转换有界诊断 sideband

转换本身失败、客户又无法回传原始 trace 时，可让同一次 CLI 转换生成一份有界文本报告：

```bash
codrax trace convert --input capture.sys \
  --output capture.systrace \
  --diagnostic-report codrax-trace-diag.txt
```

- 报告在转换成功或失败时都写入，包含 build identity、实际 options、进度首尾、provider decision、artifact/coverage/caveat 与 typed error；它是诊断清册，不是原始 trace 的替代品。
- 物理行数硬上限为 900，单行也有字节上限，满足客户回传不超过 1000 行的约束。
- 报告文件使用 `O_EXCL`，已有文件绝不覆盖；路径在创建前必须与 input、systrace、tracebundle、perftrace、retained DB 及 `.ohos.ts` companion 的 route-neutral 保留路径全部不 alias。比较沿用转换发布的 canonical/SameFile 规则，包含 symlink parent 与 Windows 大小写等价。
- `--diagnostic-report` 记录一次真实转换，不能与 `--trace-tools-status` / `--perf-tools-status` 这类 status-only 调用组合。客户只需回传该报告；若需零 LLM 的转换后定向取证，再对生成的 systrace 使用上节 `--tracediag`。

### 13.8 internal/dataquery — 账本组键血统四车道（ledger group-key lineage，EVALFIX-2D 类4）

数据任务账本体系（`ContributionRecord` / `ReconcileGroup` / `EntityResolutionRecord` / `RowDecision`）有两个正交命名空间：schema 命名空间（字段名 + 各解码 alias）与数据值命名空间（输入行观测值）。runner 铸造的每条贡献的 GroupKey 恰属一条 typed 血统车道（`internal/dataquery/group_key_lineage.go`）：

| 车道 | 判定 |
|---|---|
| field values | `recordCompositeGroupKey` 从观测行组合（亲手组键=血统保证） |
| declared literal | `group_key_literal`（§15.12 批乙显式常量通道，永不重释为字段名）——**硬门的 typed 逃逸口** |
| plain constant | `group_key` 常量且不与任何字段/schema 名冲突（如 `"all_active"`） |
| synthetic "all" | 隐式缺省 |

**派生行身份随 action 拓扑演化（V9-1，colleague_merge_audit §40.15）**：每个 action kind 在 `internal/dataquery/action_topology.go` 的 `dataActionTopologies` 单源表声明拓扑 ∈ {`1:1`,`1:N`,`N:1`,`none`}（dataworkflow `ActionTopology` 只委托，`TestActionTopologyDeclaredForEveryActionKind` 钉 `actionCapabilities` 双射，`TestOneToManyRunnersStampDerivedRowIdentity` 钉 1:N runner 必经 `stampDerivedRowIdentity`）。行身份 `_row_identity` 与血统 `_source_locator` 两键分职：1:1 继承（filter/qualify/derive/enrich/apply/extract，原始行身份==locator），1:N 每派生行 `<父身份>#<序数>`（expand/join；嵌套链式 `items.csv#1#2#1`），N:1 组行 `<输入>#group#<序数>`（不与输入行碰撞，血统在 `_source_locators`）。`ContributionRecord.RowIdentity` / `RowDecision.RowIdentity`（wire `row_identity`，omitempty，runner 拥有）进 dedupe 键与 `ValidateContributionDecisionConsistency` 键；后者在身份未命中时按 `rowIdentityAncestors`（仅由同一格式规则精确剥离到 locator，不做模糊前缀）查父行排除（B461 类保留），无 `row_identity` 的模型账本行为不变。显式 `item_id_field` 仍主宰 ItemID（B461）但永不折叠兄弟身份。

**不存在第五车道**：组键解释在 compute 时刻（最早诚实点，records 在手）对全 action **全局单次判定**（`resolveContributionGroupKeyInterpretation`），字段名不再按输入逐个静默降级为常量组标签（历史行为曾铸出与 reconcile 自洽的幽灵组，eval gap F11，且同一 action 的组语义可在输入间分叉）。可判定的退化情形——常量组键 ∈ `canonicalLedgerFieldNameSet()`（四账本 struct JSON tag ∪ 解码 alias 注册表的单源闭集，`TestCanonicalLedgerFieldNameSetTripwire` 双向钉死）且无任何输入携带同名字段——硬拒为 typed `DataFieldContractError`（Role=`contribution_group_key_lineage`），修复双臂：enrich/join 物化字段（dataworkflow missing_field_recovery 确定性识别并生成 fallback 计划）或显式声明 `group_key_literal`。两个硬门谓词均精确（逐字字段存在性 + 有限闭集成员）；脚本车道的 GroupKey∈schema/headers 成员性是嘈声信号，只走 `warnLedgerGroupKeyLineage` 软告警（ContractWarnings，模型下轮可见），永不硬拦。

### 13.9 数据车道输出契约单一快照（V9-4，colleague_merge_audit §40.27 / §40.56）

数据工作流的 `OutputContract` 是**一个**标识空间，只有一个解析器：`internal/repl/data_task_workflow.go :: dataTaskCarryDurableOutputContract(candidate, durable)`（= `dataworkflow.ResolveOutputContract(durable, candidate)`，按 specificity 取强；**平局规则全 lane 唯一**：实参按升序优先级/时间顺序给出，同 specificity 时**后者**胜——后来的同等具体声明是显式修订；幂等）。种子折叠 `dataTaskWorkflowOutputContract(records, current)`（CLI/REPL resume 种子、系统构造 continuation 的 `input.Output`、完成判定权威共同读的快照）按记录时间序经**同一个** helper 折叠——只折叠 **Plan 级声明**（每条记录携带的计划、current 最后）；`Result.OutputContract` 是执行回声（无 assemble_answer 的批采纳种子答案连同种子契约，`internal/dataquery/action_runner.go`），从不进入任何声明链：种子折叠、下一阶段投影图 `Output` 与 dataworkflow 三处系统计划构造器一律不读它；唯一例外是候选判定扼流点 `dataTaskCandidateJudgedOutputContract(records, current, result)` = `ResolveOutputContract(result.OutputContract, 折叠)`（候选契约在前、折叠在后：脚本车道的结果载荷带模型**声明**的 `output_contract`——`dataquery.parseRunnerResult`——三处引用接地校验器必须审判该 typed intent 而非任其以省略洗白，折叠仍赢下全部平局；census 规则 (h)/(h2) + `TestResolveOutputContractCallersFoldDeclarationsOnly` 钉住；批六收编复核再收编 #8 之前折叠与权威把回声排在最高位，json_only 回声在显式修订为 plain_single_line 的计划下于 resume/proposal 上回退用户修订），因此对已执行的声明序列「折叠 == 循环 carry 链」（`TestDataTaskOutputContractFoldEqualsCarryChain` 全矩阵含 Result≠Plan 回声钉住；批六合流复核 G6-data-contract #0 之前折叠取首个平局项而 carry 取最新项，等 specificity 的显式格式修订会被系统 continuation / CLI resume 静默回退）。CLI/REPL 循环里的 `protectPlan` 闭包用它把 durable 契约携带进每个待准入计划；同一函数的 `runtimeView` 闭包把**同一个变量** `durableOutputContract` 放进 `WorkflowRuntimeView.ExecutionOutputContract`。planner 的派发前投影门（`planDataTaskWithTool` 的 `parsePlan`）在跑 `dataquery.NormalizeDataActionForOutputContract` 之前先对草稿做同一次 carry（基线来自 `dataTaskExecutionOutputContractBaseline(view)`：循环内=闭包值，循环外=`dataTaskWorkflowOutputContract` 种子折叠），因此门判定的契约与执行契约字节相同；模型在 tool call 仍打开时按精确 `DataActionParamError` 修复，而不是执行失败后再烧修复轮。

从未经过 planner 门的计划（deferred 余量、确定性 fallback、resume）在准入与派发前由 `dataworkflow.ActionOutputContractGuardResult(plan)`（`output_contract_admission.go`，接线在 `dataTaskWorkflowActionStagingGuardResult`）用**同一个** executor normalizer 在携带后的契约下判定；只有契约相关的拒绝（`DataActionParamError.OutputFormat` 非空——投影×格式、仅 json_only 存在的 output_field 缺省）升为 typed guard `action_output_contract_drift`（`RepairNeedsTypedAction`，走既有 repair/fallback 恢复车道；violation 保持 executor 自身的 `action_param_violation` 定位，不向 prompt 引入新 typed 值），契约无关的参数缺陷保持原车道；`ActionRunner.Run` 的 `applyDataActionParamContract` 仍是 fail-closed 后盾。census：`internal/repl/data_task_output_contract_census_test.go`（写者闭集允许表 / 门基线数据流 / 循环绑定 / 准入接线，未识别形一律红，逐形自红）。

---

### 13.10 当前命名材料的跨路由交接（HMC §228）

CLI/REPL数据入口共同调用`discoverCurrentDataInputs`：当前问题明确命名的原件优先进入有界候选表，原生reader探查仅提供导航，不按格式强制路由、不宣称准备或消费成功。初始planner可显式选择`status=needs_native_reader`，只携带当前命名的精确文件，不可混actions/script/continuation；入口以私有typed交接将不变问题送入既有只读分析/准备/原生工具链，清除过期data操作提示，保留展示及源码策略。写/操作权限不随此交接扩大，不生成黏性附件；后继数据批次尚不支持此委派。

HMC254在路由声明中区分`delivery_owner=analysis_pipeline/independent_operation`：分析自产证据包或最终报告不等于独立电脑操作，只有精确分析owner、investigate及分析结果义务，且没有独立操作/源码修改/审批/高风险/其它副作用时，撤销误加的operation属性；缺值保持旧行为。源码义务独立保留，输出路径不能制造或豁免源码解释。命令planner首轮另可结构化选择`needs_native_reader`，原始JSON先按共享schema严验空steps、无确认/风险/继续及精确当前命名文件；私有carrier由CLI/REPL将原问题交回既有只读pipeline。已有记录、重规划、续执行、澄清恢复与审批执行不得借此换lane或重放副作用。两处交接都只是导航，不恢复历史权限，不证明已准备/取数/交付。

普通外部数据仍走原data执行器：`NamedInputs`私有当前文件代次不经JSON复活，不授权父目录或同名其它文件；每次执行独立记录实际选择的原件并前后复验，不因未使用的另一侧改变而拒绝健康侧。Python只打开有界私有副本，结果保留原件名称；未知材料、仅reader可用或未检查候选不计内容消费。探查样本的读取也不等同于完整计算/全覆盖证明，仍须通过既有工作流证据验收。

### 13.11 窗口作用域Trace表的类型化身份与每请求一次孪生决定（HMC §391 T1+T2）

同一窗口上的每次`trace_query`调用都以本调用的发布坐标`trace_query:<scope>#<member>`重新发布窗口作用域表，而答案请求的有界列表按位置取，重复发布占去有界槽位（R-378-13 ①）。架构轨T1给每张窗口作用域表一个生产者处的类型化身份，T2让每个答案请求按该身份只作一次孪生决定、每个有界面都读它。身份只是显示/选择键：每个见证调用的记录、id、回执与查询范围照留账本，任何见证的引用照验，§29.21证明车道不变；不合并记录、不改存储的交接、不由发布行推断。

**引擎面键（`internal/tracequery/window_table_face.go`）**：`Result.WindowTableFaces()`返回`WindowTableFaces{Stats, StatsLane, StatsView, Target}`（未导出字段，不序列化；`FrameRootCauseBundle`携带）。键只由面的计算输入算：`windowFaceQuery`是规范化查询去掉经读点证明面计算不读的字段（View、IncludeWindowStats及其指定标志、MaxDepth/MaxBranches/MaxChainNodes/ViaThread、规范化caveat、取消与探针管道、由(idx, q)重算的调度唤醒完成、按PID的链锚窗——后者作为lane入键），其余字段全部保留；Query新增未归类字段即令`TestWindowFaceQueryClassifiesEveryQueryField`失败；绑定raw perf记录的查询不可键（空键，消费者保留逐调用身份）。`Stats`＝digest("window_stats", fq)；`StatsLane`在其上加计算lane（无锚为`plain`，否则为按PID排序的锚窗，取自本次统计扫描所用的锚）；`StatsView`在`Stats`上加规范视图（在途IO普查只为window_stats收集）；`Target`＝digest("target_window", 准入方式, fq, 解析出的线程, 窗口, 所读统计的`StatsLane`)，准入方式区分窗口、thread_timeline视图自身返回的时间线与bundle。

**生产者标面与封印（`internal/tool/trace_query.go`、`internal/types/trace_window_table_identity.go`）**：生产者按族标面（`types.MarkTraceWindowTableFace`）：窗口统计、IO活动、业务span与业务树→`StatsLane`；在途IO→`StatsView`；调度并发与CPU频率时间线→`Stats`；目标状态账户（含目标CPU运行与等待次数）、睡眠库存、binder等待库存与线程时间线→`Target`（未随账户发布的线程时间线不键）；语义span与span成员折叠本调用的唤醒链，不是窗口作用域，保留调用身份。最后一次来源修饰之后`types.SealTraceWindowTableIdentities`以本调用所读的索引切片封身份`window-table:<sha256>`，摘要输入为版本、面、谓词、成员坐标（发布坐标`#`后部分）、置空RawRef/PayloadRef/QueryScopeID/ToolCallID/RowSetRef/PageRef后的来源与索引切片（是否分窗、时间与行范围）；面为空、id不是发布坐标或谓词为空则不键。身份与容量印位置是`ObservationRecord`的未导出字段，不序列化，原生事实保留随记录复制；量测表从其记录取表身份并带调用的发布坐标与查询范围（未导出），比较两份发布事实是否可合并时清除。

**调用级容量印**：结果被容量截断的调用（逐视图压缩通道非空），生产者向其每条记录追加`capacity_truncated=true`（`types.StampTraceQueryCallCapacityTruncated`）并在进程内记下该注的1起位置；`TraceQueryCallCapacityStamped()`据位置作答，从不读注文本。该注是调用的类型化生产者出处，不是记录内容：内容比较只经`RichNotesWithoutTraceQueryCallCapacityStamp()`在所记位置除去它，该位置不是该注时报告不一致、什么也不除。记录级IO延迟溢出的`capacity_truncated=true`（`traceQueryTypedIOLatencyObservations`）是内容，不带位置，从不除去；反序列化复原的记录不带位置，其印作为内容保留。答案请求身份表（§7.2「答案请求的身份表与以名引用」）在带印调用的`query_record`行后写`; capacity_truncated=true`，并在任一所用查询带印时于首句教学后写一次第二句：该注不是位置而是该查询自身的注，对该查询每一行都成立，行内所示注省略处亦然。

**两守卫与内容键**：记录守卫`traceWindowTableRecordGuard`是记录的序列化形加生产者的进程内类型化载体（完整性caveat形式、IO请求端点、排名主体、优先级重叠、自身工作账户），只去掉见证调用的定位符：id化为成员，除去调用容量印，RawRef/PayloadRef/QueryScopeID/ToolCallID/RowSetRef/PageRef字段置空，采集时刻与系统补充车道清除；查询范围、payload/raw引用与发布scope在其他字段（声明键、测量注）中的整段出现（两侧邻字符都不是字母或数字，长者先换）替换为同一个定位符标记；ToolCallID/RowSetRef/PageRef只作字段置空，从不从文本中删除。id不是发布坐标或容量印位置不一致时守卫为空，空守卫不等于任何守卫。`types.TraceQueryRecordContentKey`即此守卫原样导出；键相等从不使两条记录成为孪生。表守卫`traceWindowTableTableGuard`比较请求所示整张表及其私有展示限定，只去掉调用的发布坐标与查询范围；表自身的封印与事实摘要按「封此表」比较，事实与显示数据身份逐字比较（派生含调用查询范围者因而在两调用间不等，拒为孪生）。生产者若干未导出字段（IO投影目标、聚合种类、IO请求身份、唤醒派发铸记）不在记录守卫内（§391 CRIT2-6，登记T2′）。

**孪生决定**：`decideTraceWindowTableTwins`的全集是成功的`trace_query`结果的记录（本轮结果在前、系统补充结果在后，按id去重），按身份分组。组内首见证（结果序）为代表；后续见证只在其记录守卫非空且等于代表的、且两者发布的量测表数目相同、逐张同视图同表身份且表守卫非空相等时为孪生。随后，一次截断调用的带印记录若全为孪生，其首条带印记录退出孪生集，调用级截断事实每调用仍可见一次。决定在运行时量测契约构建时作出并随契约克隆（表身份取自其记录，memo返回的结果与新结果判法相同）；`TraceWindowTableRecordTwinsFor(input)`在输入不发布量测表时只按记录决定。`DecideTraceWindowTableTwinsOncePerRequest(ctx)`开一个请求作用域：其中`TraceWindowTableRecordTwinsForAgentContext`在首读时决定、此后各读同一决定；作用域外每次调用重新决定。答案文档评估器构建初始指令（finalizer请求）时开此作用域；构建期间不运行工具，账本输入不变。

**读者**：
- `RuntimeMeasurementContract.Offer()`＝`Choices()`去掉孪生表：答案schema（选择器enum、事件分支、来源题名条件、请求维度子集、固定事实对）、运行时量测工具、原生修补所列选择对、32组测量名册及其预算都读Offer。`Choices()`仍是绑定全集，见证自身的选择器照绑定其自身（相同的）表。名册中按位置（Choices）已准入的表保留其预览与内容字典键，128行预览先分给这些表、余下给新入者，已示行不移动。
- `OfferedSelector`把孪生映射到代表，`OfferedReceipt`把探索者所选回执经代表解析后绑定：成员集回显、已接受原生答案显示、分离原生交接的存在/完整性判定与单元打印（`native_refs`/`support_refs`打印为代表，存储的交接不变）、原生事实显示的计划回执都经它；schema校验在副本上把孪生选择器改写为代表（`tool.RuntimeMeasurementOfferedSelectors`，恢复JSON路径与agent修补子树检查`ValidateRepairs`都读）。
- 记录咽喉`answerDocFinalizerObservationRecordsWithRepeats`对finalizer agent与StageFinalize的每个agent去掉孪生记录并计数；账本提示记录、声明绑定、观测账本发布、已展示id集、原生产物事实与用户面回退证据面都读它。finalizer观测视图在有去掉时首行写「- N deterministic query observation(s) repeat a window measurement that another query published first; this answer-writing view and its counts leave them out. They remain in the full ledger.」。排名、唤醒普查、binder、IPC与目标状态权威仍由全账本建，不变。业务账户计划在去掉的孪生中有业务账户时改写计数措辞（另一查询对同一窗口测量的重复发布不另计、只含重复发布的查询不另成组），只重复发布的查询组因而不带业务人口标签；业务账户新颖键经所记位置除去调用印。

**类型化交接（`internal/agent/tool_handoff_render.go`）**：完整与紧凑形读同一选项（紧凑形只设上限4载体/6引用，默认12引用）。预扫先记下各已渲染载体所携的非孪生ref；随后逐ref按序判：①自身id在事实/覆盖章节已展示（`answerDocPresentedNativeObservationIDs`）且无专属明细→计入「already published in the fact/coverage sections」行；②否则内容映射命中，或为孪生且代表已展示，且无专属明细→计入「N observation(s) repeat the content of another observation published in the fact/coverage sections; duplicate identity listings omitted.」；③否则为孪生而代表自身ref由某已渲染载体携带或已由更早的后续见证列出→计入「N observation(s) repeat a window measurement that another observation in this handoff published first; duplicate listings omitted.」；④否则为孪生→首个后续见证以代表id列出；⑤否则照旧列出。三行按①②③次序写，其后是有界预览与不变的「Additional observation identities omitted from this bounded carrier preview: N (not absent facts).」。内容映射由纯函数`toolHandoffPresentedContentElsewhere(records, carriers, presented)`算：只为自身id未展示的载体ref取账本序中首条键相等的已展示记录，值从不渲染；请求包装在无已展示集时为nil，其他调用者不传映射，nil时输出逐字节不变。保留列表是原列表的同序子序列：ref只在其内容已展示时离开预览，不重排。

**仪器（观察者专用，生产不设）**：首请求观察者（§7.2「首请求观察者与首请求门」）存在时，评估器在请求构建时保留构建所用的账本输入；`AnswerRequestMeasurementTables`（表id、被点名者、示而未提供者、被点名孪生）与`AnswerRequestCallCapacityStamps`（带印调用、被点名者、行内陈述者、被点名而事实不可见者）由该输入与所观察请求的消息和工具算出，首请求门逐运行报告（`measurement_tables`、`call_capacity_stamps`）。重放工装把脚本中的见证选择器按位置解析为所提供的原生事实选择器。

**边界**：请求文本与schema读不同的输入（F-P1）：请求文本读Turn A∪尚未复位的dispatch缓冲∪原生保留，答案schema、验证器与修补读复位后的输入；总线侧与agent侧的账本输入在Turn A不携结果时亦不同（CR-7），Turn A携结果时两侧孪生决定相同（已钉）；两者归T3。内容键只用于交接的已展示判定：有界列表本身（32行事实/覆盖列表的回填、12引用预览的次序与选择、唤醒复述）仍按位置选，内容相同的行可占多个槽位，以「(not absent facts)」省略的行中仍有内容在请求别处不展示者（R-391-4 ③，增量1头部315窗35,908行），唤醒别名与复述次序仍随发布摘要；归T2′。

### 13.12 启动实例视图 `launch_instances`（HMC-04.3）

**目的。** 从精确启动协议记录中列出启动实例：应用 ability 启动、extension 启动、容器进程起动与 activity、系统 `launching:` 记录、桌面图标场景。它只陈述协议行与其关系，不排名、不归因、不把最长阶段说成瓶颈；阶段之间的间隔不归属任何一方，启动类型只从系统完成记录原样转述。

**账本（`internal/tracequery/launch_ledger*.go`）。** 整个采集一次 `StreamScan` 建成，不受索引预算约束：

- 进程代次 = 宿主 TGID + 序号。创建（`sched_wakeup_new`）、应用孵化池特化、退出与 TID 复用切分代次；comm 漂移不推进代次。没有宿主 TGID 的协议行不归属任何代次，只计数（`launch_token_rows_without_host_tgid=N`）并令 `complete=false`。
- 实例种类：`native_ability`、`native_extension`、`container_process`、`container_activity`、`container_system_launch`、`desktop_scene`。同代次多次启动各为一个实例（序号），时间上交错的其它进程启动永不并入。
- 端点（7 种）状态：`witnessed`（精确行绑定到本实例）、`candidate`（精确行无法单独绑定到一个实例，列出并带与启动行的顺序）、`not_witnessed`（带原因）、`ambiguous`。渲染服务首帧报告：同一代次多次启动时每份报告都是 `candidate`（时间接近是噪声信号，不得决定端点）；单次启动时只有启动行之后、代次存活期间的第一份报告是 `witnessed`，更早与更晚的报告保留为 `candidate` 并带顺序（`before_launch_anchor` / `after_first_report`），从不丢弃。
- 关系：`same_process_generation`、`self_reported_package`、`exact_package_token` 为精确关系；`time_overlap_only` 只表示时间重叠，从不表示归属或因果。
- 记录完成度（公开枚举，定义只在一处教学源中）：`closed`、`open`、`begin_before_capture`、`end_only_in_capture`、`open_at_lifecycle_boundary`、`pairing_reset_by_malformed_row`、`ambiguous_duplicate_begin`、`instant`；派生阶段另有 `end_precedes_begin`。内部的 `open_at_capture_end` 对外发布为 `open`。
- SQLite `app_startup` 区间是来源表注释行（`typed_comment_only`），不生成实例、阶段或端点，也不与协议记录比较。

**协议表 v1（`launch_token_table.go`，`launch_tokens/v1`）。** 只认精确 token 行（动作 + 匹配方式 + 文本 + 参数）；新增一行需要语料证据与裁定（例：`ArkUIRunPageUrl` 语料 0 命中，不在 v1）。

**NS-COLL-1 进程作用域。** pid 只经 `resolveProcessScopeIdentity` 解析（`host_tgid` / `namespace_pid_unique_emission_pair` / `namespace_pid_ambiguous` / `host_tgid_slice_only`），没有第二条身份规则；容器命名空间 pid 等于某宿主 TGID 时，两者不混合。异步 S/F 记录按"标记 pid + 名称 + cookie，在同一来源、同一宿主进程内"配对，不同宿主进程写下的开始与结束永不配对。

**公开视图（`launch_instances_view.go` / `launch_instances_exec.go`）。** `Run`（索引）与流式入口读同一份按物理源代次 + 协议表版本 + flavor 提示记忆化的账本（LRU 8，单飞），每个窗口只做投影，不重建。窗口只决定列出哪些实例，并在完整时长旁给出窗口内时长（两端都被证明时才给出；缺失即未知，不是 0；窗外为 0）。未设时间时窗口取所有行时间戳的最小/最大值。pid 选中一个宿主进程，并列出与之有精确关系（传递闭包）的实例；不带 pid 时列出窗口内全部实例并给出各进程计数。所有列表有上限（实例 12、记录 16、关系 24、进程 24），每个上限都以类型化计数说明省略，从不静默截断。T1 身份：`WindowTableFaces.Launch` 只由投影读取的输入构成（源代次、协议表版本、flavor、pid、有效窗口、发布路径、解析后的进程作用域），`TestLaunchInstancesReadsOnlyItsFaceInputs` 扰动其余每个查询字段并要求视图与 face 不变。

**工具与交接。** `trace_query view=launch_instances` 只接受时间窗与可选进程 pid（线程、行号、名称选择器以 repair 拒绝）；发布一条窗口记录 + 每个列出实例一条记录，以 launch face 标记并随其它窗口表一起封印。答题阶段的启动实例小节与事务交接、资源栈等专属小节一样直接读观测账本，而不是通用清单的投影行（有界事实问题的目标投影只保留主语点名目标的通用行，启动记录的主语是启动实例，会被整体去掉）；它与定稿咽喉共用 T2 重复判定：同 face 的重复调用只算一次。最多展示 4 次查询并以类型化省略行说明其余；记录不完整的调用整体拒绝并计数；不在所问来源或显式时间窗内的调用不展示并计数；只有调用过该视图时才出现（包括观测视图的两条短路径）；启动记录不占通用事实清单的名额。教学单一来源分两层（U-391-2 ④）：探索阶段每次请求都带的 schema 视图描述、skill 视图行与能力行只携带简短的选择行 `LaunchInstancesTeaching`（列出什么、参数、可选 pid、"传入问题的时间窗；不带 `time_start`/`time_end` 时窗口是整个采集"），与其它视图行同量级，pid 的含义只在这一行陈述一次（共享的 pid 字段不再重复）；字段图例 `LaunchInstancesLegend`（词表每个值的唯一定义与读法限制）随视图结果走：每个 launch_instances 工具结果在视图标题下写一次（连同异步配对规则，`LaunchInstancesResultTeaching`，与实例数无关；它从 schema 移来，故 blob 存储不把它计入内联上限与预览头部预算——按“标题+图例”的精确文本定位，结果是否内联与不带图例时相同，预览头部保留不带图例时的每一行），答题阶段的启动实例小节每节写一次（不随展示的查询重复）；dispatch 描述不变。交接小节另有字节上限（64 KiB − 1 KiB，标题与教学计入），超限的查询不展示并在省略行中单独计数（`其中超出本节长度上限=N`）；每个展示的查询带一行查询记录、来源与查询标识。教学告诉探索阶段：不带 `time_start`/`time_end` 时窗口是整个采集，问题点名时间窗时应传入该时间窗（否则显式时间窗问题的交接不展示该查询，只计数）。

**公开词表。** 视图发布的每个类型化值（`LaunchPublicWordFields`：完成度、实例种类、列出依据、类型转述依据、`vendor_cold_app_start`、`process_phases_at`、代次起止种类、命名空间 pid 依据、可见性、派生阶段名与状态、端点状态与顺序、关系、窗口关系、间隔归属）在教学源中各有一处定义（`TestLaunchInstancesTeachingDefinesEveryPublicWord`），固定样例与 75 份语料的每次公开查询都只发布词表内的值；模型读到的文本（工具结果与交接小节）由 `TraceLaunchInstancesTextProblems` 逐个类型化槽位核对词表与内部名（固定样例，及 75 份语料上经 trace_query 工具的每次公开查询：`TestHMC043X3LaunchInstancesToolTextCorpus`）。`vendor_cold_app_start` 只陈述厂商自己的 `ColdAppStart` 记录（其完成度，或 `absent` / `not_bindable_launch_not_unique` / `ambiguous_multiple_records`），不是启动类型；启动类型只有 `reported_type`。协议表行 id、表版本与进程作用域身份规则名不进入公开文本（`LaunchInstancesInternalNameProblems`）：代次起点依据发布为该协议行的公开文本，呈现端点的未见依据是不带版本的 `no_exact_presentation_record`，目标 pid 的解析依据以文字说明。

**验证。** 公开入口测试覆盖维度 (a)–(j)（两入口字节一致、同一 face）；工具 JSON 与 `Run` 字节一致；75 份语料采集经公开视图与独立普查逐条一致（`TestHMC043X3LaunchInstancesViewCorpusCensus`，需 `CODRAX_HMC043_X3_*` 环境变量）。开放缺口台账 04.3 行在评测门之前保持 `[ ]`。

## 14. 配置

### 14.1 两个文件平铺在二进制同目录

| 文件 | 内容 | 加载器 |
|------|------|--------|
| `providers.yaml` | LLM provider credentials + per-agent model routing。Secrets，不提交 | `internal/config/providers.go` |
| `codrax.yaml` | per-process 运行时 knob：log/memory 路径、语言、repo/branch、blob 尺寸 + session 保留、pipeline 预算等 | `internal/config/runtime.go` |

**路径锚点分两层**：
- 配置锚点 `<exeDir>` —— `providers_config` 在这里解析（安装 = 一份配置树，跟工作目录无关）
- 运行产物锚点 `<CWD>/.codrax/` —— `log_dir` / `memory_dir` / `cache_dir` / blob 会话根 / worktree base / plan dir / trace 转换私有 staging 在这里解析（运行产物跟随用户工作区）。trace 转换只能在该根下创建随机私有子目录；用户选择的输出目录只允许发布最终 `.systrace` / `.tracebundle.json` / retained DB 等显式结果，禁止再创建 `.codrax-<purpose>-<random>` 同级临时目录。直接调用 `internal/hitraceconv` 且未提供 `RuntimeAnchor` 时，为保持库调用隔离，回退到所选输出旁的 `.codrax/`，仍不得在输出目录平铺新的临时命名空间。

### 14.2 providers.yaml schema

`llm.default` block + `llm.agents.<name>` overrides。Merge order：agent-level → default-level → 环境变量。**Non-zero merge 规则**：agent-level 字段为零值时继承 default-level；非零总是胜出。允许一份 providers.yaml 跨异构模型按字段独立 scale。

`llm.default` 字段：`provider` / `api_key` / `model` / `base_url` / `chat_completions_path` / `models_path` / `auth` / `headers` / `request_extra` / `think_aloud` / `thinking_mode` / `recover_text_tool_calls` / `tool_param_compat` / `stream` / `context_window` / `max_output_tokens` / `max_output_fraction` / `tls_ca_file` / `tls_insecure_skip_verify` / `request_timeout_seconds` / `retry_max_attempts` / `stream_stall_timeout_seconds` / `stream_first_byte_timeout_seconds`。

`auth.mode` 目前支持 `api_key`（默认，沿用 `Authorization: Bearer <api_key>`）和 `oauth2_polling`（公司内 OAuth 授权轮询，token 安全缓存，按 `expires_in` 秒级过期时间复用）。OAuth 模式下 `api_key` 可省略；`model` 显式配置时优先，未配置时必须提供 `models_path`，Codrax 获取模型列表并选择第一个模型，同时在 UI/log 中提示。OAuth token cache 默认写入 `~/.codrax/auth/`；显式 `auth.token_cache_file` 若为相对路径，会锚定到配置/二进制目录而不是 CWD，避免 CLI 在不同仓库目录下反复登录。

OAuth auth-failure policy is structured-signal first. `401` with a precise invalid-token signal from `WWW-Authenticate error=...` or JSON code fields such as `error` / `error_code` / `code` deletes the disk cache immediately when the value matches `auth.invalid_token_error_codes`（默认包含 `invalid_token` / `invalid_grant` / `expired_token` / `token_expired` / `access_token_expired` / `access_token_invalid` / `auth_token_invalid`）。Bare `401`, HTML gateway pages, empty bodies, free-form `reason` / `message` text, and unparsable JSON are ambiguous by default: `auth.ambiguous_401_preserve_disk: true` keeps the disk cache, clears memory, and retries once; repeated ambiguous `401`s for the same cached token are counted in `<token_cache_file>.failures.json` and escalate to disk-cache delete after `auth.ambiguous_401_escalation`（默认 3）。Any successful authenticated request clears this sidecar. `403` remains preserve-disk with its own consecutive escalation. These gates consume HTTP status, headers, and structured provider error-code fields only; they do not parse model output, user prose, or provider free-form explanation text.

**Per-agent override**：任一字段都能 per-agent 覆盖。Boolean 字段用 nil-sentinel：nil = 继承，true/false = override。`auth` 也按字段级 non-zero merge：agent 级可以只覆盖 `auth.token_cache_file` / `auth.scope` 等字段，其余 OAuth URL、client、header、401 policy 从 default 继承；不会因为写了局部 `auth` 就整块丢失默认 OAuth 配置。严格显式 envelope 恢复不受 `recover_text_tool_calls` 控制，始终作为 adapter 安全档运行；`recover_text_tool_calls` 只控制更宽的本地模型文本恢复。`tool_param_compat.mode` 接受 `off` / `audit` / `repair`：未配置时 runtime 默认注入 `repair` 且 `split_string_arrays=false`；`off` 不进入 runtime policy map；`audit` 只记录可修复项；`repair` 才会在 tool 执行前改写 schema 可证明的机械类型错误。逗号/换行字符串拆 `[]string` 不是完全等价修复，必须显式 `split_string_arrays: true`。

**Fallback slot**：可选 `<name>_fallback` 给任一 agent。

**支持的 agent 名**（10+）：

读模式：`analyzer` / `explorer` / `extractor` / `finalizer`；
写模式：`write_analyzer` / `planner` / `coder` / `verifier`；
前置：`log_triager` / `perf_triager`；
特殊：`memory_summarizer` / `chitchat_responder` / `chitchat_classifier` / `plan_critic` / `env_recommender`。

未配置的 agent 继承 `llm.default`。

### 14.3 codrax.yaml — 按前缀分组

所有字段指针类型以让 merge 区分 "absent" vs "explicit zero value"：

| 前缀 | 用途 | 关键字段 |
|------|------|---------|
| 裸 key | 进程级 UX | `log_dir` / `log_level` / `log_stdout` / `thinking_truncate`（false，CLI/REPL thinking 默认完整打印）/ `memory_dir` / `cache_dir` / `search_exclude_roots`（客户仓生成/运行/报告 root 的宽扫排除；显式 target 仍可读）/ `lang` / `repo` / `branch` / `providers_config` |
| `log_*` | 日志保留 | `log_max_files`（7） |
| `blob_*` | Tool 输出 offload | `blob_max_inline_bytes`（32 KB）/ `blob_preview_head_bytes` / `blob_preview_tail_bytes` / `blob_max_sessions`（7）/ `blob_max_inline_fraction`（占比形式，优先于 bytes） |
| `readfile_*` | read_file 懒惰 limit 保护 | `readfile_small_limit_threshold`（100） |
| `tool_width_*` | 中央宽度 governor（`internal/tool/width` 单源表；9 个主维度，其余常量 code-only；`SetWidthGovernor` 启动一次性注入，非正=默认，production cap ≤ entry threshold 等交叉校验 clamp 时 WARN） | `tool_width_grep_line_entry_threshold`（80）/ `tool_width_grep_file_entry_threshold`（120，list_files 显式别名同源）/ `tool_width_grep_byte_threshold`（16 KB）/ `tool_width_grep_production_cap`（line 48 / file 80，一个 knob 双模式各自 clamp）/ `tool_width_grep_dirscan_max_file_bytes`（4 MiB）/ `tool_width_path_discovery_candidate_limit`（256）/ `tool_width_read_file_page_window_max`（200）/ `tool_width_trace_query_event_search_limit`（engine 默认 40，tool 侧套用不动 tracequery 容量表）/ `tool_width_repo_map_navigation_max_rows`（96） |
| `analysis_*` | emit_analysis 运行时验证 | `analysis_warn_below_keywords`（8）/ `analysis_reject_below_keywords`（deprecated; positive values become warning-only）/ `analysis_generic_entity_blocklist` / `analysis_reject_multiple_emit` / `analysis_max_prescan_rounds`（3）/ `analysis_emit_only_correction_retries`（3）/ `analysis_warn_below_keyword_hit_ratio` / `analysis_warn_below_entity_hit_ratio` / `analysis_evidence_profile`（permissive/balanced/strict/custom）/ `analysis_grounding_floor` / `analysis_evidence_tier1_floor` |
| `evidence_*` | explorer completion gate | `evidence_grounding_floor` / `evidence_tier1_floor`（legacy numeric overrides; omitted values inherit the active evidence profile） |
| `pipeline_*` | 流水线预算 + 行为开关 | `pipeline_max_steps`（50）/ `pipeline_max_steps_ceil`（100）/ `pipeline_max_retries_per_stage`（3）/ `pipeline_max_stage_visits`（4）/ `pipeline_write_retry_budget`（3）/ `pipeline_write_retry_budget_ceil`（5）/ `pipeline_max_phases_per_run`（5）/ `pipeline_baseline_capture_enabled` / `pipeline_baseline_cache_max`（16）/ `pipeline_keep_worktree_on_success` / `pipeline_lint_enabled`（true）/ `pipeline_richness_softening_warn`（true）/ `pipeline_degradation_footer`（true，§6.9 系统降级披露 footer；关 footer 不关账本与 WARN）/ `pipeline_demotion_storm_threshold`（10）/ `pipeline_forced_read_storm_threshold`（8）/ `pipeline_finalizer_local_retries_before_escalate`（2）/ `pipeline_finalize_repair_hard_cap`（2，FRCAP §29.12 成文修复总轮硬上限；到顶=最优稿回退：硬违规最少者胜、平手取最早稿+残余披露，每答案落 "[orchestrator] finalize repair budget used=N cap=M (cross-stage)" 审计行——grep 该字面回访可审计，const 定义在 `finalize_repair_draft_ledger.go`）/ `pipeline_same_error_class_retry_cap`（1，FRCAP 迁 config）/ `pipeline_max_repair_attempts_per_root`（3，FRCAP 迁 config）/ `pipeline_cluster_stable_budget`（2）/ `pipeline_finalizer_retry_no_think`（true）/ `pipeline_failure_taxonomy_enabled` 系列 / `pipeline_answer_taxonomy_enabled` 系列 / `pipeline_contract_soft_kinds` / `pipeline_contract_strict_kinds` / `pipeline_fallback_policy_overrides` / `pipeline_max_upstream_fallbacks_per_run`（2）/ `pipeline_facet_validators_enabled`（true）/ `pipeline_strict_answer_review_enabled`（true）/ `pipeline_self_consistency_review_enabled`（false，opt-in）系列 / `pipeline_semantic_quality_review_enabled`（false，opt-in）/ `pipeline_transient_retry_budget`（3）/ `pipeline_force_finalize_attempts`（3）/ `pipeline_write_max_seconds`（1800）/ `pipeline_plan_critic_enabled` / `pipeline_mermaid_renderability_gate`（"soft"）/ `pipeline_pure_tool_memo_enabled`（true，run 级纯工具 memo 总开关；false=恢复逢调必算） |
| `write_*` | 写模式 gate | `write_enabled`（true;显式 false=kill switch）/ `write_auto_approval` / `write_plan_dir` / `write_auto_init_repo` / `write_scaffold_enabled` / `write_workflow_engine`（compatibility-only, always controller-first） |
| `gate_*` | analyzer 质量门 | `gate_coverage_min`（0.6）/ `gate_coverage_weight_{symbol,config,concept}`（1.0/0.7/0.4）/ `gate_hypothesis_min_priority` |
| `explore_*` | explorer heuristics | `explore_per_tool_default_cap` + 15 个 ExploreHeuristics 阈值 |
| `agent_*` | Agent 限额 | `agent_max_iterations`（20）/ `agent_max_tool_history_bytes`（150 KB）/ `agent_max_tool_history_fraction`（fraction × ctxwin × 4）/ 4 个 `agent_loop_*` / `agent_finalizer_*`（max_correction_retries / empty_blocks_breaker_max_streak（3，FRCAP 迁 config）/ preserve_prior_prose / shrinkage_min_prose_len / shrinkage_ratio）/ `agent_extractor_max_correction_retries` / per-evaluator 双段 iter cap（planner 6/9 / extractor 3/5 / verifier 5/8 / coder slack=3 recovery=3）/ per-dispatch scaling（subtopic_{prescan,explorer,planner,pipeline,retry,extractor}_extra + planner_complexity_extra / extractor_complexity_extra / target_paths_verifier_extra）/ scaled_iter_max ceiling 系列 / `agent_max_retry_budget_ceil`（5）/ `agent_log_triager_iter_cap`（20）/ `agent_perf_triager_iter_cap`（20）/ `agent_investigation_complete_policy`（"soft"）/ `agent_prior_conversation_policy`（"analyzer"）/ `agent_context_pressure_soft_ratio`（0.7）/ `agent_context_pressure_hard_ratio`（0.9） |
| `memory_*` | REPL 多轮记忆 | 容量 5 字段（recent_turns 6 / recent_bytes 20K / turn_body_bytes 16K / build_context_matches 3 / search_max_limit 20 / list_max_limit 30）+ 检索打分 2 字段（entity_min_runes 3 / session_tie_breaker_bonus 1）+ 5 个嵌套 per-kind policy（chitchat / shell / pipeline / plan / default） |
| `summary_cap_*` | Summary 长度上限 | `summary_cap_enabled`（false 默认禁用）+ 11 个 per-block-kind cap |
| `citation_*` | citation quote 预览 | `citation_quote_max_chars`（500） |
| `cgec_*` | CGEC 调节 | `cgec_forced_reads_per_round`（3）/ `cgec_stall_threshold_soft`（2）/ `cgec_stall_threshold_hard`（3）/ `cgec_phase1_unread_top_k`（5）/ `cgec_phase1_unread_min_unread`（2）/ `cgec_multi_path_*` 系列 / `cgec_external_artifact_decoded_floor`（0.4） |
| `chitchat_*` | /chat 通道 | `chitchat_enabled`（true）/ `chitchat_classifier_enabled`（true）/ recall/list 默认 + max limit |
| `env_*` / `recommend_*` | 环境诊断 | `env_recommend_enabled`（true）/ `env_recommend_llm_enabled`（true）/ `env_recommend_llm_timeout_sec` / `recommend_global_install`（false）/ `env_probe_network` / `env_cache_ttl_days`（90） |
| `memory_soft_limit_*` / `repomap_resume_*` / `repomap_scan_reserve_cpus` / `repomap_parse_timeout_*` | 大仓扫描韧性 | `memory_soft_limit_enabled`（true，启动设 GOMEMLIMIT 软上限）/ `memory_soft_limit_fraction`（0.8，宿主 RAM 占比）/ `memory_soft_limit_bytes`（0=自动，>0 直接用，512 MiB 下限）/ `repomap_resume_interrupted_scan`（true，full scan 复用上次被中断扫描已落盘的 chunk，hash 校验）/ `repomap_scan_reserve_cpus`（0,>0 时扫描期间把 GOMAXPROCS 压到 核数-该值,整个运行时含 GC 留出空闲核心防 SSH 断连;默认 0 按需开启）/ `repomap_parse_timeout_enabled`（true）/ `repomap_parse_timeout_seconds`（120，单文件 tree-sitter 解析安全阈值，0 关闭）/ `repomap_cache_gc_enabled`（true，启动时回收 source root 已消失的孤儿 cache 目录，见 §14.7;flaky 网络挂载场景可关）。环境变量 `GOMEMLIMIT` 优先于内存组;受限宿主应把容器/cgroup/ulimit 硬内存上限和更低的 `GOMEMLIMIT` 配套设置,因为 `GOMEMLIMIT` 是 Go 堆目标而非 RSS 硬天花板。见 `docs/design/large_repo_memory_resilience.md` |
| `log_triage_*` | 日志分诊 | enabled / source_prefix / min_bytes（50）/ max_retries（1）/ two_step_enabled / two_step_bytes（32K）/ two_step_coverage（0.3）/ max_llm_calls（12） |
| `perf_triage_*` | 性能分诊 | 同 log_triage 结构（默认 64K threshold），另有 `perf_triage_llm_max_bytes`（512 KiB）限制旧 LLM 预分诊；更大 trace 交给 `trace_query` |
| `log_attach_*` / `trace_attach_*` | 接入侧字节上限 | `log_attach_max_bytes`（512 MiB，硬顶 1 GiB）/ `trace_attach_max_bytes`（未设时继承 log_attach） |
| `trace_supplement_*` | SUPP-CORE explore 后确定性补采（`internal/tool/trace_query_supplement.go`；缺核心 record family 时以全 typed 参数补跑 ≤2 个引擎 view，fail-open 禁猜，观测走专用系统车道 + 单行披露） | `trace_supplement_enabled`（true；显式 false=kill switch，write_enabled 同风格）/ `trace_supplement_max_cold_mb`（2048，冷车道预算：本轮零成功 trace_query 时超此体量跳过补采）/ `trace_supplement_max_duration_ms`（20000，视图间 deadline：已完成 view 保留、余下跳过并披露）/ `trace_supplement_max_window_span_s`（120，派生窗跨度上限：超限整体跳过 + 答案面诚实披露，禁静默截窗禁猜小窗） |
| `analyzer_*` / `repomap_*` / `concrete_values_*` / `diagram_identifier_whitelist` | 结构化分析微调 | mention sibling suffixes / mention count floor / max grep / reconcile strict mode / repomap min_parse_tier / tier warn/alert ratio / config layer extensions / runtime/default method prefixes / diagram identifier whitelist |
| `verify_*` / `worktree_*` | 写模式资源墙 | `verify_mem_limit_mb`（2048）/ `verify_cpu_limit_seconds`（600）/ `verify_wall_timeout_seconds`（900）/ `worktree_keep_ttl_hours`（168 = 7 天）/ `worktree_keep_max_count`（20） |
| `data_task_*` | 只读数据任务 lane 预算 | `data_task_max_repair_rounds`（6）/ `data_task_max_data_rounds`（18）/ `data_task_max_file_bytes`（32 MiB；data lane 单文件材料读取字节上限——候选探查 / action 记录读取 / 记录抽样 / python runner 输入拷贝 / 图像材料抽取 / workflow checkpoint 恢复全部消费同一 bound（`dataquery.EffectiveMaxFileBytes`：runner 覆写 → 本 knob → 代码默认）；超限=typed fail-loud 拒绝（`source_oversized`，带实际大小与上限，repair hint 指向本 knob 或换更小文件），**绝不静默截断**——截断的 CSV 会算出错误答案；缺省/非正=代码默认。守护 pin：`internal/dataquery/read_bound_pin_test.go`） |
| `repl_*` | REPL UX | `repl_paste_fold_min_chars`（120） |
| `markdown_preview_*` | 最终答案 markdown 的本地浏览器预览（REPL-only，懒启动） | `markdown_preview_server`（auto/on/off，默认 auto）/ `markdown_preview_host`（**默认空 = 仅回环 127.0.0.1**，SEC 加固 2026-07-10：预览页承载客户分析内容且 token 走 URL query string；显式配 `0.0.0.0` 才对全网卡监听，此时打印 URL 用探测到的可达局域网 IP）/ `markdown_preview_port`（0 = OS 自选高位端口） |

### 14.4 优先级（precedence）

| key 组 | 优先级（低 → 高） |
|--------|------------------|
| 裸 key | code default → codrax.yaml → CLI flag |
| `pipeline_*`（部分） | code default → codrax.yaml → CLI flag（`--pipeline-max-steps` / `--pipeline-max-retries` / `--pipeline-max-stage-visits`） |
| `write_enabled` | 仅 yaml（部署时决策）。`--mode` CLI flag 在 `write_enabled: false` 时拒绝；REPL `/mode` 同 gate |
| 其他所有组 | code default → codrax.yaml。**无 CLI override** |

带 CLI override 的 flag：`--repo` / `--branch` / `--request` / `--max-steps` / `--max-retries` / `--max-stage-visits` / `--log-dir` / `--log-level` / `--log-stdout` / `--memory-dir` / `--cache-dir` / `--lang` / `--log <file>` / `--log -` / `--log-text` / `--htrace` / `--atrace` / `--htrace-text` / `--atrace-text` / `--log-source-prefix` / `--chitchat-classifier` / `--mode` / `--data-resume` / `--write-phase` / `--auto-apply`(兼容旧脚本,非安全门) / `--plan-out` / `--plan-file` / `--auto-init-repo` / `--allow-scaffold`。

### 14.5 codrax.yaml 查找顺序

`$CODRAX_SETTINGS` → `<exeDir>/codrax.yaml` → `<exeDir>/codrax/codrax.yaml` → `<exeDir>/config/codrax.yaml`（legacy，warn）→ `<exeDir>/../config/codrax.yaml`（legacy，warn）→ `<CWD>/config/codrax.yaml`（legacy，warn）。两个 anchor 都在 flag 注册前解析成绝对路径。`-repo` 不参与 anchoring——默认 `.` 永远代表 CWD。

### 14.6 Per-target-repo namespacing

> *像合租屋每人一个上锁的储物柜：同一台 codrax 跟着用户跑多个不同的代码仓库，各自的日志、记忆、缓存自动分到独立子目录里（按仓库名 + 哈希）——分析仓 A 时不会误读仓 B 的旧记忆，删掉一个仓的痕迹也不影响别的。*

默认 `log_dir` / `memory_dir` 带 `<basename>-<fnv32>` 后缀，derive 自 absolute + symlink-resolved `-repo` 路径。多个 target repo 共享一份 codrax 安装时各自的 log / memory 落在互不相交的子树（`<CWD>/.codrax/logs/foo-a3f9c2b1/` / `<CWD>/.codrax/memory/foo-a3f9c2b1/`）。Slug 在 flag default 里 baked，`-h` 打印最终路径；用户显式覆盖 `-repo` 同时保留 `-log-dir` / `-memory-dir` 默认时，`cmd/root.go` 在 `flag.Parse` 后 re-slug。显式 `-log-dir` / `-memory-dir` 总是胜出。

Blob session 根**不**做 per-repo 分区——一个进程所有 Run 共用 `<CWD>/.codrax/blob/<timestamp>-<pid>/`，因为 blob 文件 content-addressed（`<tool>-<sha8>.txt`），跨仓库相同输出天然去重。

### 14.7 Multi-instance safety

- 日志文件名带 PID，retention 跳过 live-PID
- Memory：MEMORY.md.lock 每操作 flock + .instance.lock lifetime shared probe
- Turn ID 带 PID
- Blob session 按 PID 存活性回收
- Worktree 按嵌入 PID 存活性 + TTL/quota 回收
- Repomap cache 按记录的 source root 存在性回收（`index.PruneOrphanedCacheDirs`，启动时跑；`repomap_cache_gc_enabled: false` 关闭）：每个 cache 目录的 slug 铸自 source root 绝对路径（`canonicalCacheRepoRoot` 单一 canonicaliser，slug 铸造与 provenance 记录同源），root 消失后该目录即死重——扫描与加载只会指向磁盘上存在的 root。主要生产者是 write-mode per-Run worktree（L5 无条件丢弃后 cache 搁浅）。删除判据全部精确信号：manifest `repo_root`（旧 cache 回退 `chunkdir.meta.json` 哨兵）记录的绝对路径**确证不存在**（仅 `fs.ErrNotExist` 算缺失；EACCES/EIO/ESTALE 等探测错误视为不可知、直接跳过）、其父目录仍存在（区分"仓被删"与"整树消失/未挂载"）、且按双层年龄门控——root 位于 codrax 自身 worktree base（`…/.codrax/worktrees`）下走短 grace window（与 chunk-dir prune 同窗，正在写入的并发进程免疫），其余 dead root 须 cache 闲置超过 7 天 TTL（仓直挂在持久挂载点下时，瞬时 umount 留下空挂载点目录会呈现"父在子亡"，TTL 把误删上限压到一次 rescan）。provenance 不可恢复的目录永不触碰。写侧无跨进程锁：依赖 writeFileAtomic 文件粒度原子性 + last-Close-wins manifest 安装；并发同仓重建（如 eval 并行扫批）可容忍，代价是重复劳动而非损坏。混版本守卫：manifest `SchemaVersion` **新于**当前二进制时拒载且**不覆写**（内存中 full scan、不安装 manifest/chunks，WARN `cache written by a newer codrax`）——旧/新二进制共享 cache 目录时把 full-rescan ping-pong 单向截断；旧于当前则正常重建覆写（标准升级路径）
- Windows 文件锁：`syscall.NewLazyDLL("kernel32.dll")`

### 14.8 BytesPerToken = 4

整个项目的字节-token 换算常数，既用于 fraction-form 预算解析，也用于 watchdog 估算。保守（英文文本实际约 4 B/tok；CJK 约 2 B/tok，估算会过大所以更安全）。配置层 `config.BytesPerToken` 是类型别名，保证单一数值真源。

`config.ResolveByteBudget(fraction, absolute, codeDefault, contextWindow)` 是 fraction-form 旋钮的单一真源：`fraction > 0 && contextWindow > 0` 时返回 `int(contextWindow * fraction * BytesPerToken)`，否则 absolute → codeDefault。

### 14.9 依赖

Go 1.25.0（`go.mod` 真值源）。主要依赖：

- `gopkg.in/yaml.v3` — 配置解析
- `github.com/spf13/cobra` — CLI
- `github.com/charmbracelet/bubbletea` / `bubbles` / `glamour` / `huh` / `lipgloss` — TUI / markdown 渲染
- `github.com/pterm/pterm` — 进度显示
- `github.com/aymanbagabas/go-udiff` — unified diff 解析 / 渲染辅助
- `github.com/pgavlin/mermaid-ascii` — Mermaid 文本预览
- `github.com/mattn/go-runewidth` — CJK 宽度计算
- `github.com/smacker/go-tree-sitter` — 代码解析（多语言）
- `golang.org/x/term` / `golang.org/x/sys` — 终端控制 + 信号

无外部 LLM SDK：codrax 自己实现 `llm.Adapter` 接口以保持 provider 独立。

---

## 15. 可扩展性

### 15.1 添加新工具

1. 实现 `Tool` 接口，嵌入 `tool.ReadOnly`（或 `tool.WriteCapable` 用于写模式）提供 `IsWrite() bool`
2. 在 `cmd/root.go` 的 tool registry 注册
3. 在相关 skill 的 `ToolSuggestions` 里引用
4. 写 JSON schema（`Parameters`），保证 params 能 unmarshal 到 typed struct
5. 在 `Execute` 里调 schema 解码 + 执行 + 返回 `ToolResult`

### 15.2 添加新 Agent

1. 新增 `AgentName` 枚举常量
2. 实现 `Evaluator` 接口（BuildInitialInstruction / ShouldStop / ParseOutput / DetermineMissingPiece），可选实现 `LoopController`
3. 在 agent registry 用 `NewBaseAgent(name, deps, eval)` 包装注册
4. 绑到新阶段时同步更新 `topology.go` 的 `pipelineTopology` map 和 `PipelineStage` 枚举
5. 在 `IsWrite()` 里决定该阶段是读还是写——会影响 context builder 的字段裁剪

### 15.3 添加新 Skill

1. 定义 `skill.Config`（goal / workflow / toolSuggestions / outputFormat / prohibitions）
2. 在 `skill.RegisterDefaults` 注册
3. bind 到 `pipelineTopology` 某阶段作 default skill

### 15.4 添加新 AnalysisIR 节点类型 / Intent / Scenario

1. 新增枚举常量（`internal/types/analysis_ir.go` 等）
2. TaskNodeType → `scheduler.stageMapping` 加映射
3. Scenario → `internal/analysis/compiler/templates.go` 补模板
4. Intent → `internal/analysis/compiler/scenario.go::InferScenario` 可能加分支
5. 同步 `analysis-skill` 的字段枚举（`analysis_contract.go`）

### 15.5 添加新 typed signal — 6 处同步

新增的 typed 字段（如新 Predicate / 新 AnswerSubjectKind / 新 AnchorKind）必须 6 处同步：

1. **Struct 字段定义**（`internal/types/`）
2. **JSON schema 描述**（`emit_*` 工具的 schema）
3. **Skill prompt 文字**（向 LLM 解释字段含义）
4. **Retry hint 文字**（`internal/analysis/hint`，让 LLM 看到新字段相关的失败诊断）
5. **JSON decoder error remap**（兼容 LLM 误填的字段名）
6. **Cooccurrence rule / RepairLocus 映射**（contract check / repair plan 知道新字段对应哪个 owner）

漏一处都会让结构 hint 与 LLM 表现脱节。

### 15.6 添加新 AnswerBlock kind / SurfaceRole

1. 新增 `AnswerBlockKind` 或 `SurfaceRole` 常量并加进 `AllAnswerBlockKinds()` / `IsValidAnswerBlockKind` / `NormalizeSurfaceRole`
2. `internal/tool/emit_answer_document_v2.go` 的 schema 描述补充新 kind 含义 + worked example
3. `internal/render/answerdoc.go` 的 V2 renderer 加分支（block kind switch）
4. `internal/orchestrator/contract_check_block.go` 加 oracle 验证规则（family ↔ block kind 必填关系）
5. `internal/types/answer_semantic_view_compile_<family>.go` 选择性把新 kind 加入对应 family 的 RequiredBlocks / OptionalBlocks

### 15.7 添加新 AnswerSubjectKind

1. 新增 `AnswerSubjectKind` 常量
2. `internal/analysis/subject/taxonomy.go` 加 per-kind judge
3. `analyzer_intent.go::inferAnswerSubject` 的 cue 表加 trigger
4. 新 kind 必须有非 SubjectGeneric 的有效路径——E1 hard-fallback 永不让下游拿到 SubjectUnknown

### 15.8 添加新 CGEC RepairKind

1. 新增 `RepairKind` 常量（`internal/types/repair.go`）
2. 加 producer：某 enforcer 构造 `RepairDirective{Kind: ..., ...}` 调 `AddRepair`
3. 加 consumer：`renderWindowHint` 加对应渲染段
4. 更新 `TestAllRepairKindsHaveProducer` + `TestAllRepairKindsHaveConsumer` 断言

### 15.9 添加新 Criterion Kind

1. 新增 `CriterionKind` 常量
2. 在 `internal/analysis/criterion/eval.go` 加 evaluator
3. 在 typed env（`criterion.Env`）按需新增 slot
4. 写模式新增的 Crit 在读模式 Run 时该 slot 为 nil，evaluator 直接返回 Satisfied=true（保持读模式字节级行为）

### 15.10 添加新 ViolationKind

1. 在 `internal/types/violation.go::RegisterViolKind` 注册（单源真理，5 张派生表自动覆盖）
2. 可选挂 `ViolKindSpec.SchemaDescriptionFragment`——LLM-facing prose——auto-injected 到对应 emit 工具的 prompt
3. 可选挂 `ClusterKey`——告诉 repair plan 这条 violation 归属哪个 cluster（同 cluster 的 violation 共一个 owner）
4. 可选挂 fallback policy（`pipeline_fallback_policy_overrides` yaml 可调）

## 16. Multi-Repo 运行时（discovery + lazy load）

设计源文件：[`docs/design/multi_repo_discovery_and_lazy_load.md`](design/multi_repo_discovery_and_lazy_load.md)（v2,baseline `b558c66`)。

### 16.1 用户面板

用户从父目录运行 `codrax --repo .`,父目录下可能有 N 个独立 git 仓(异构语言)。codrax 自动探测拓扑、按需加载、隔离 typed lane,**单仓用户行为字节级不变**。

当启动 Banner 显示 multi-repo 时,该行必须使用比普通状态行更醒目的颜色,并直接给出 `--multi-repo=false` 建议。原因是 multi-repo 会改变路由范围和 active 图常驻内存;如果当前任务不是跨仓比较、跨仓引用或全 workspace 汇总,用户应优先用 `--multi-repo=false` 走单仓路径,而不是靠调低 cap 模拟单仓。

`codrax.yaml` 5 个开关(全部 pointer-typed、缺省 → code default,clamp helpers 在 internal/config/runtime.go):

```yaml
multi_repo_enabled: true                # 默认 true,false 走 legacy 单图
multi_repo_max_active: 2                # 默认 2,硬上限 5 (yaml > 5 自动 clamp)
multi_repo_inactive_preview_count: 2    # L0 advisory 给 LLM 列几个 out-of-active 仓 (默认 2,硬上限 3)
multi_repo_discovery_depth: 4           # 父目录 BFS 深度
multi_repo_min_files: 1                 # 子仓 file count 下限,过滤空目录
```

无显式 focus 时,系统不会再把“文件最多的几个子仓”当成默认优选。Run 入口会先把 compact topology 交给轻量 `multi_repo_focus` selector,由模型输出 typed `emit_multi_repo_focus` 推荐 active 子仓；系统只接受能解析到 topology 的结构化 root_rel/slug。selector 失败或低置信时,才退回 language/size fallback,并在 prompt 里标注为 fallback preview。

若用户通过 `--focus` 或 `/repos focus` 明确 pin 了子仓,系统严格遵守该 active set,不会自动补其它子仓。显式 focus 超过 cap 会 fail-loud,提示用户减少 focus 或提高 cap(硬上限 5),不静默裁剪。

启动性能约束:拓扑缓存只用“父目录存在 + 子仓 root 存在 + 子仓 manifest 指纹未变”判新鲜,**不再使用父目录 mtime**。原因是默认 `<cwd>/.codrax` 会写 logs/blob/cache,父目录 mtime 会被运行时文件频繁 bump,不能作为 hard stale 信号。冷启动发现多个子仓时,子仓 Tier-1 metadata probe (`git ls-files`) 以有界并行执行(默认 4 路);若 REPL 启动前发现耗时超过 2s,CLI 会先输出“正在发现工作区子仓拓扑(仅元数据,不构建 repo_map 索引)”和完成行,避免 banner 前长时间无反馈。

**CLI flag**:
- `--focus <slug-or-path>`(repeatable / 逗号分隔)— 启动时预 pin 子仓,等价 REPL 启动后立即 `/repos focus`,但适用 scripted / non-REPL 调用。每 token 经 `topology.Resolve` 解 slug-or-RootRel,匹配不到的 token 一行 Warning + 丢弃,不阻断 Run。**单仓 / 无 git workspace 静默忽略**(无 sub-repo 可匹配)。
- `--multi-repo=false` — per-Run 关闭 multigraph routing;当父目录发现多个子仓但本次只要单仓语义时优先使用。该 flag 不靠用户/模型文本意图推断,只读 CLI typed bool 覆盖 `multi_repo_enabled`。

REPL `/repos` 命令族(3 处注册:`replCommandAliases` / `slashCommands` / `handleSlash`):
- `/repos`(默认子命令)— 列出已发现子仓 + active state + cap + focus pin
- `/repos focus <slug>` — 会话级固定子仓到 active set
- `/repos unfocus [slug]` — 释放 (无参数 = 全释放)
- `/repos refresh` — 强制重新探测 + 重建 MultiGraph
- `/repos cap <N>` — 会话级覆盖 yaml `multi_repo_max_active`

### 16.2 包结构

```
internal/tool/repomap/
  topology/      # discover.go / topology.go — RepoTopology + SubRepo + LoadOrDiscover
  multigraph/    # multigraph.go / lru.go / oracle.go / locator.go / telemetry.go
  multigraph_facade.go  # repomap.BuildOrLoadMultiGraph 入口 + GraphFromBus/AgentContextOrLoad
```

`SubRepo.Slug` 与 `index.CacheDirSlug(rootAbs)` 字节同源(`<basename>-<8hex>`)— 单一 slug 命名空间,避免双映射(设计 §9 #7)。

### 16.3 Z+Y 混合 carrier

`*MultiGraph` 同时实现两类访问:
- **Z(接口层 fan-out)**:`Oracle()`、`Locator()` 返回 `types.SymbolOracle/SymbolLocator` 实现,内部对每个 active 子仓调用 `repomap.NewSymbolOracle/Locator(g)` 并聚合(`SymbolExists` ANY 命中即 found,`minTier` 取最小)— 共 23 处消费点经 oracle/locator 经此自动多仓聚合
- **Y(raw 字段 flatten / owner-aware)**:`AllGraphs() map[slug]*Graph`、`GraphFor(rel)`、`Files() []FlattenedFile`、`FileInfoFor(rel)`、`ImportEdges()`、`ScoreFor(rel)`、`QueryScoreFor(rel)`、`Metadata()` 聚合 — 共 58 处 raw 消费点的迁移目标

**单仓退化保障**:`IsSingle()==true` 时 LRU 容量强制 1,所有方法行为字节级等价于直接操作底层 `*Graph`。

**加载并行保障**:`BuildOrLoadMultiGraph` 只构造 lazy carrier,不构建 graph。真正的子仓 graph 加载发生在 `EnsureLoaded/EnsureMany`;`EnsureMany` 在 active-set cap 内并行加载不同子仓,同一 slug 的并发加载通过 in-flight table 合并,避免重复 full scan。

### 16.4 关键不变量(红线)

- **R3 partial_typed_lane**:某 active 子仓集 ⊊ topology 时 `MultiGraph.PartialTypedLane()==true`,LLM-facing 摘要必须 disclose `PendingSubRepoNames()`(只暴露 RootRel,**永不暴露 slug** — R6)
- **EnsureMany 超 cap fail-loud**:`ErrTooManyActive` 是 R3 兜底,正常路径 routing fold 已 pre-trim;cap 内加载可并行,但绝不越过 cap 做后台预热
- **Thrashing 检测 fail-loud**:60s 滑动窗口 > 5 evict 触发 trip,Phase 6 telemetry 在 Run 退出时打 `multigraph: thrashing detected` Warning,提示用户调高 cap
- **跨仓 import edge 不解析**:子仓间 namespace 独立(Go module / Java pom / Cargo crate),`ImportEdges()` flatten 时各子仓内部 path 加 RootRel 前缀避免假阳性
- **写模式跨仓 ChangePlan 禁止**(设计 §4.5.5):`task.scope=micro` 强制 `kind=patch` 锁定单一 sub-repo;`ViolKind=WriteCrossSubRepoForbidden` 在 write_analyzer 收敛失败时 fail-loud

### 16.5 跨语言全覆盖(15 + 2 别名)

| 语言 | 跨仓风险 | 处理 |
|---|---|---|
| Go / Java / Kotlin / Cangjie | LOW | 现有 resolver 单仓内自洽 |
| **ArkTS** | **HIGH** | Phase 0 `IsArkTSProject` 内联 `.git` boundary 检测修通 leak |
| Python / JS/TS / Rust / C/C++ / Swift / Ruby / Lua / Proto | LOW | 单仓内 resolver 行为不变 |
| CUDA(`.cu`/`.cuh`) → Cpp,Obj-C(`.m`/`.mm`) → C/Cpp | LOW | extToLang 别名,继承宿主语言 |

### 16.6 telemetry

每个 Run 退出时(orchestrator.Run 的 deferred snapshot)输出:

```
multigraph: mode=multi discovered=3 active=2 cap=2 evicted_in_60s=0 pending=[repo-c] thrashing=false
```

异常路径加 Warning:
- `multigraph: thrashing detected (>5 evictions/60s) — raise multi_repo_max_active...`
- `multigraph: typed-lane partial — sub-repos NOT consulted: [repo-c]...`

### 16.7 与现有架构的关系

- **L1 read-mode 行为等价**:单仓 `IsSingle()` 路径下 `BuildOrLoadGraph(parent_root, query)` 是底层直通调用,本 multi_repo 改动不触及 `runReadSchedulerLoop`——读行为等价(写/多仓机械在场不扰动读模式,而非源码字节冻结)
- **L2 write_enabled gate**:multi_repo 不引入新写路径,**write 模式跨仓 ChangePlan fail-loud** 在 `planPostHook → ValidateChangePlanScope`(`ViolWriteCrossSubRepoForbidden`,R2' 6 处同步)
- **L5 worktree cleanup**:`worktree.DiscardByPath` 不变 — write-mode 的 worktree 始终来自 `ActiveSubRepo.RootAbs` 而非 parent
- **R4 generalization**:discovery / LRU / routing 都通用化,不绑定 codrax 自身路径假设
- **No backward-compat shim**:`multi_repo_enabled=false` 不引入新 code path 维护成本(MultiGraph 内部退化即可)

### 16.8 路由折叠(channels A/B/C/M/D/E)

每 Run 入口在 `orchestrator.Run` 里调用 `MultiGraph.RouteActiveSet(inputs)`。`RoutingInputs`:

| 通道 | 来源 | 类型 | 备注 |
|---|---|---|---|
| **A** | `mg.FocusSlugs()` REPL `/repos focus` 推送 | precise(必须 active) | 用户显式 pin,UX 兜底 |
| **B** | `MutableState.exactContextRequiredFiles` analyzer 后 emit | precise | log/perf-triage 走这里推 sub-repo |
| **C** | `validateFrame` log frame.File | precise | 栈帧自动 lookup owning sub-repo |
| **M** | `emit_multi_repo_focus` typed 推荐 | typed advisory | 无显式 focus 时的 compact-topology selector 输出;只接受 topology 可解析值 |
| **D** | `inferQueryLanguages(request)` 启发式扫扩展名 | noisy(rank-only) | "rust panic" → bias rust 子仓 |
| **E** | `SubRepo.FileCount` desc 兜底 | noisy(rank-only) | 没有任何上述信号时按大小选 |

`RouteActiveSet` 优先级 A > B > C > M > D > E。A 是用户显式 focus,当 `StrictFocus=true` 时就是完整 active set,不走 fallback 补仓。M 是 selector 的 typed 推荐,通常设置 `DisableFallback=true` 精确遵守推荐。D/E 仍是 noisy fallback,只能做软排序/兜底。`OverflowDrop`(B/C 想要但 cap 排除)+ `Inactive`(完全没选中)输入 `BusContext.PendingSubRepos`(R6:RootRel,不暴露 slug),LLM-facing 摘要由它 disclose `partial_typed_lane`。

### 16.9 Raw consumer 迁移现状

设计 §11 audit 列出 ~80 raw 消费点(`g.SymbolDefs / g.FileIndex / g.ImportGraph / ...`)。P4.F 路由折叠到位后,这些消费点的语义重新审视:

- **5 个 BuildOrLoadGraph caller**(`analyzer.go:342/1672/1771`、`keyword_search.go:667`、`sub_explorer.go:366`)经 `GraphFromBus/AgentContextOrLoad` 走 routing fold,返回的 `*Graph` 是**当前 query 最相关 sub-repo** 的视图(不是"最大子仓")
- 下游 raw 消费点(rank、subgraph、taxonomy、ground、explorer 内 47 处 FileIndex/SymbolDefs 等)在该 `*Graph` 上操作,语义对**已路由的子仓**正确
- **跨子仓 fan-out**(同一 Run 同时查多个 sub-repo)需通过 `mg.Oracle() / mg.Locator() / mg.LookupSymbol() / mg.IterateSymbolDefs() / mg.AllGraphs()` API,这些 API 已 wired 但消费方按需消费(opt-in)

**何时考虑迁移某 raw 消费点到 fan-out**:
1. 用户问题确实跨子仓(如"哪个子仓 implement Run 接口?")
2. 自动 disclosure(`partial_typed_lane=true`)不足以让用户满意
3. 单子仓 routing 的命中率不高(可由 telemetry 观察 `multigraph: pending=...` 出现频率)

**当前不迁移的合理性**:rank.go 的 `RankGraph(g)` 是"对该 sub-repo 评分",跨仓评分尺度不可比;subgraph 的 `ComputeChains/Hubs/Bridges(g)` 是"该 sub-repo 内部结构",跨仓 chain 语义未定义。这些 helper 保持 `*Graph` 签名是**架构正确**而非缺失。

### 16.10 实施分阶段速查

| Phase | 内容 | 状态 |
|---|---|---|
| 0 | ArkTS leak `.git` boundary 修 | ✅ ship |
| 1 | topology pkg + cmd/root wire-in | ✅ ship |
| 2 | yaml schema + REPL `/repos` | ✅ ship |
| 3 | MultiGraph carrier + LRU + Oracle/Locator fan-out | ✅ ship |
| 4.1 | BusContext fields + facade | ✅ ship |
| 4.2 | Orch providers + REPL state propagation | ✅ ship |
| 4.3 | 5 BuildOrLoadGraph caller migration | ✅ ship |
| 4.A | MultiGraph helpers (LookupSymbol / IterateSymbolDefs / IterateFileIndex) | ✅ ship |
| 4.F | Routing fold (channels A/B/C/D/E) | ✅ ship |
| 4.G | Write-mode cross-sub-repo fail-loud + R2' 6-spot sync | ✅ ship |
| 5 | `detectRunnerPlans` walkRoot per-sub-repo isolation | ✅ ship |
| 6 | telemetry + docs | ✅ ship |

**剩余 raw consumer migration**(P4.B/C/D/E 设计原始任务)→ 重新分类为 **cross-sub-repo opt-in 增强**,非半成品。LRU + routing 架构使每个 Run 见到正确路由的子仓,跨仓 fan-out API 全部 wired,消费方按需消费。

### 16.12 e2e eval 覆盖

**Fixture**:`eval/fixtures/multirepo-basic/` — 三子仓种子(repo-greet-go Go interface+impl、repo-tools-py Python `process_request`、repo-stub-rust Rust 哨兵)。**不含** `.git/` —`eval/run.sh::setup_multirepo_scratch` 在每次 run 时 `git init` 每个 immediate child 子目录。父目录(scratch)留作普通 dir(不是 git repo),正是 topology BFS layer 期望的形状。

**Cases**(均为读模式,`MULTIREPO=multirepo-basic`):

| Case | 验证场景 | 关键 EMR |
|---|---|---|
| `mr_implementers` | Sc 4 cross-sub-repo Implementers fan-out | `GreetServiceImpl` + `repo-greet-go` 路径线索 |
| `mr_keyword` | Sc 5 cross-sub-repo keyword search | `process_request` + `repo-tools-py` 子仓定位 + 函数功能词(upper/strip/normalise/规范化) |
| `mr_focus_single` | 反向纪律 — 单子仓焦点不踩跨仓噪音 | `unrelated_constant` + Rust 子仓定位 + **NOT** mention 其他两子仓的核心标识符 |

**Runner 改动**(`eval/run.sh`):新 `MULTIREPO=<seed-name>` env(与 `MODE`/`FIXTURE` 互斥) → `setup_multirepo_scratch` → `run_read_step` 第 4 个位置参数传 scratch 路径,`--repo $repo_arg`。零既存单仓 case 字节级影响(repo_arg default `.`)。

**与单元测试的分工**:`internal/tool/repomap/topology/topology_test.go` 已覆盖 BFS / prune-nested / skip-excluded / cache-fresh 等 deterministic 单元行为;e2e eval cases 覆盖 LLM-面 fan-out:Implementers oracle 跨仓分派、keyword search 跨仓 grep、负向纪律(单焦点不串音)。两层互补,不重复。

## 17. 跨输入源 negative knowledge — TypedDenials + BugClass

R3 红线第二维度落地:**precise typed signals 必须在每个 LLM 接触面都被 hard-enforce**,而不是 prose 引导。否则 LLM 可以从某个面绕过另一个面的 typed gate(例如 log_triage 清空 `frame.File` 但 `frame.Raw` 里的路径字符串保留 → LLM 抠出来 `read_file` 绕过)。

### 17.1 两个互补原语

| 原语 | 类型 | 用途 |
|---|---|---|
| **`TypedDenials`** (`types/typed_denials.go`) | 负向 typed channel | 防止 LLM 顺着不可信的 token 探索 / 引用 |
| **`BugClass` + `DetectBugClasses`** (`types/bug_class.go` + `analysis/logtriage/bug_class_registry.go`) | 正向 typed channel | 给 LLM 跨语言 canonical 术语 anchor,避免 over-explore |

### 17.2 三层 enforcement(同一 `TypedDenialSet` 数据)

```
[输入源] log / trace / 未来 MCP / 用户粘贴
   │
   ▼
[Typed gate]  log_triage frameFileCorroboratesFunc / perftriage CorroborateStallFiles /
              oracle.SymbolExists fail / drift detector / evidence ground miss
   │ (清结构字段 + stamp ctx.TypedDenials.Add)
   ▼
[Three-surface enforcement,数据源 single]
   ├── L1 tool-call: read_file / grep / repo_map IsPathDenied / IsSymbolDenied → 拒绝 + typed error 给 LLM
   ├── L2 prompt builder: ctx.TypedDenials.Sanitise(rawText) → 替换 verbatim 为 <unverified-...> marker
   └── L3 answer validator: prose 仍 verbatim 提到 denied token 且无 caveat → ViolDeniedTokenUndeclared (SOFT,ledger)
```

**Run-level 共享指针 contract(2026-06-12)**:`BusContext.TypedDenials` 是 `*TypedDenialSet` —— orchestrator 在 Run 入口分配 **一个** set(`NewTypedDenialSet()`),所有 narrowing helper(`ToolBusContext` / `SubAgentContext` / `BuildAgentContext` / `BusContext.ShallowClone`)透传 **同一指针**,因此 tool 在 dispatch 中 stamp 的 denial 立即对后续 tool call 的 L1 gate、L2 sanitiser、L3 validator 可见。set 内部用 `sync.RWMutex` 同步(并行 explore worker / 并行 sub-agent 共享同一 set),迭代一律走 `Snapshot()`,refusal 渲染走 `FirstPathDenial` / `FirstSymbolDenial`(与 `IsPathDenied` 同一套 exact/suffix 匹配规则)。`nil` set = channel 禁用(裸 fixture),所有方法 nil-safe。历史教训:2026-05-08 至 2026-06-12 间投影层按值拷贝该 set,tool stamp 落在被丢弃的 per-call 副本上,三层 enforcement 对 tool 来源的 denial 全部失效;回归由 `TestProjection_TypedDenialsSharedPointerWriteThrough` + `TestTypedDenials_ToolStampsReachOrchestratorBus`(走真实投影链的端到端)钉死 —— 任何回退到值拷贝的改动会让这两个测试失败。

### 17.3 BugClass 跨语言数据驱动(19 类 × 60+ pattern × 15 语言)

`internal/analysis/logtriage/bug_class_registry.go`:

| Class | 主要语言/工具签名 |
|---|---|
| `race` | Go runtime / Go -race / TSan / Helgrind / JVM ConcurrentModificationException + generic |
| `deadlock` | Go all-goroutines-asleep / JVM Java-level deadlock / TSan lock-order-inversion / Rust poisoned mutex + generic |
| `nil_deref` | Go nil ptr / JVM NPE / Kotlin / Swift force-unwrap / Rust Option::unwrap / Python AttributeError NoneType / Ruby NilClass / JS undefined property + generic |
| `bounds` | Go index OOR / JVM ArrayIndexOOB / Rust panic OOB / Python IndexError / Ruby + generic |
| `type_assertion` | Go interface conversion / JVM ClassCastException / Python TypeError / Rust downcast |
| `stack_overflow` | Go goroutine stack exceeded / JVM StackOverflowError / Rust / Python RecursionError / Node RangeError + generic |
| `div_by_zero` | Go integer divide / JVM ArithmeticException / Python / Ruby ZeroDivisionError + generic |
| `resource_exhaustion` | Go too-many-open-files / JVM OOM / Linux EMFILE/ENFILE/ENOMEM / Python MemoryError + generic |
| `unhandled_async` | Node UnhandledPromiseRejection / Python coroutine never awaited / Rust task panicked |
| `serialization` | Go proto/JSON / JVM JsonMappingException / Python json.JSONDecodeError + generic |
| `integrity` | Git bad object / generic checksum/hash/signature |
| `auth` | OAuth / LDAP / JWT + generic |
| `tls_cert` | Go x509 / Python SSL / JVM PKIX + generic |
| **`use_after_free`** | ASan / MSan / Valgrind / glibc / Rust unsafe + generic |
| **`buffer_overflow`** | ASan / UBSan / Valgrind / glibc stack-smashing + generic |
| **`uncaught_exception`** | Node Uncaught / Python Traceback / Ruby / Swift Fatal error / Lua / **ArkTS .ets** / **Cangjie .cj** |
| **`filesystem`** | errno (ENOENT/EACCES/...) / Go / Python / JVM + generic |
| **`encoding`** | Go invalid UTF-8 / Python UnicodeDecodeError / JVM CharacterCodingException / Rust Utf8Error + generic |
| **`config`** | env var missing / yaml / json + generic |

**全 15 语言覆盖** + **6 工具(TSan/MSan/ASan/UBSan/Valgrind/Helgrind)**。每 class 至少 1 generic 兜底 → 未列语言也能识别。

### 17.4 未知 / 业务侧 bug 兜底(`renderBugClassesSection` 双轨)

`context/builder.go::renderBugClassesSection(detected, modality)`:

- **detected 非空** → "### Detected Patterns" + canonical 双语 label list + matched signature + **VOCABULARY AID 不约束 user intent**(允许 LLM 答 user 的任何角度,canonical 术语只是用词建议)
- **detected 空** → "### Pattern Classification" + 通用引导 "address user's question using terminology drawn from the input's own content; do NOT invent a generic category, do NOT speculate from unrelated repository symbols just because names look similar; treat unknown identifiers as opaque external names"

modality `"log"` / `"trace"` 各自调整术语(frames vs spans / exception type vs span operation)。**log + trace 完全对称,empty 也渲染兜底。**

不预设用户问 "failure":性能 / 业务审计 / debug breadcrumb 同等支持。

### 17.5 R6 / R4 守则全程

- **R6 内部术语零泄漏**:`BugClass` / `TypedDenials` / class enum string / phase 名 — 永不进 LLM prompt
- **R4 不 over-fit**:无 fixture-specific 例子("race condition / NPE" 等 canonical 术语来自检测结果本身,不在模板里硬编码)
- **多场景泛化**:任意 input modality + 任意 user intent + 任意已知/未知 bug 类
- **跨 OS 路径**:`IsPathDenied` / `Sanitise` 内部 `/` ↔ `\` 双向匹配 + 替换

### 17.6 实施 commits(Phase A → G,11 commits / ~2200 LOC)

| Phase | 内容 |
|---|---|
| A.1-A.3 | TypedDenials 类型 + BusContext 字段 + log_triage 入 stamp |
| B | perf_triage corroborate gate(原本无!)+ stamp |
| C | tool registry L1 hard gate + 跨 OS 路径 + R6 generic refusal prose |
| D | LLM prompt L2 sanitisation(post-format)|
| E.1-E.3 | BugClass 19 类 enum + 跨语言 60+ pattern registry + log/perf 入口接 + skill prompt 渲染(known/unknown 双轨) |
| F | L3 answer validator ViolDeniedTokenUndeclared + R2' 6 处同步 |
| G | 文档 + e2e fixture(本节)|

### 17.7 与现有架构关系

- **R3 红线**:本特性是 R3 的 **second-axis 完整收口** —— 第一维度("precise signals 用作硬约束")已存在,第二维度("typed signals 在每个 LLM 接触面同步生效")由 TypedDenials 三层 enforcement 闭环
- **L1-L8 红线**:无影响,read 模式字节级未变(zero-stamping 路径走 fast no-op)
- **未来扩展**:加新 input 源(MCP / 用户粘贴 / 未来 attached config)只需在 typed gate 命中时 stamp,不动 enforcement 三层;加新 bug class 只需 1 行 enum + N 行 pattern,不动检测引擎

---

### 16.11 Cross-sub-repo fan-out — 6 类场景全启用

为多仓 workflow 核心用户,所有 cross-sub-repo 自动 fan-out 全部启用(不再 opt-in 状态):

| 场景 | 修复点 | Migration |
|---|---|---|
| **Sc 1+2** Hallucination gate false-positive / drift detector miss | `orch.runContractCheck` oracle 构造单点改 `mg.Oracle()` + `authority.LocatorFromBusContext` 优先 mg.Locator() | `ef34a08` |
| **Sc 1** Implementers 跨仓 | `expandImplementersFromGraph` type-switch + 3 调用点优先 mg | `5884f24` |
| **Sc 3** 跨仓 call chain | **架构 inert**(§16.4 已声明跨仓 import edge 不解析) | N/A |
| **Sc 4** Config precedence | `analyzer.buildAnalyzerRepoOverview` 多仓 prepend `renderMultiRepoOverviewHeader` | `a956550` |
| **Sc 5** Keyword search ranking | `repoMapRank` iterate `mg.AllGraphs()` aggregate + sub-repo prefix | `90a96c5` |
| **Sc 6** Token identifier 分类 | ground package `crossRepoOracle` + 3 emit tool 入口 `SetCrossRepoOracle` | `152eb7c` |

**zero 单仓回归** — 每个 fan-out 路径都有 `mg!=nil && !mg.IsSingle()` 守卫;单仓 mg.Oracle()/Locator() 在内部对单 graph forward,与 legacy 单图 oracle/locator 行为字节级一致。

**用户可见症状全部修复**(对照 §16.9 受影响场景):
- 多仓 entity 跨仓存在性查询(false-negative / false-positive)→ ✅ 经 oracle/locator fan-out 修复
- Implementers 跨仓收集 → ✅ analyzer/explorer 自动跨仓
- Config precedence(跨仓 manifest 列表) → ✅ analyzer prompt prepend
- Keyword search ranking 跨仓覆盖 → ✅ repoMapRank aggregate
- Code identifier 分类正确性 → ✅ ground.crossRepoOracle fallback

---

**架构概览速记**：

- **Pipeline**: `[log_triage?] [perf_triage?] → analyze → explore → extract → finalize`（read）；写模式加 `write_analyze → controller Auto Pilot（explore/plan/apply/verify/replan）`
- **Agents**: read = log_triager / perf_triager / analyzer / explorer / extractor / finalizer；write = write_analyzer / planner / coder / verifier
- **12 test runners**: Go / Node / Python / Rust / Swift / Java / Ruby / CMake / Meson / Make / hvigor / cjpm
- **Carrier**: V2 block-only AnswerDocumentV2，9 种 block kind + 8 种 QuestionFamily 对应的 RequiredBlocks 合同
- **CGEC**: EvidenceClosure 4 不变量 I1-I4 + 5 种 RepairKind + 9 个 enforcer 入口
- **Write 模式**: CLI `--mode=write` 与 REPL route/write 默认进入 Auto Pilot apply；`plan` / `verify` 是高级 lane；write_enabled yaml gate；REPL `/approve` `/reject` `/plan` `/merge` 是审批/审计/发布入口；baseline cache + Failure Taxonomy 跨 Run 学习
- **Fail-loud**: analyzer 0-emit → StageOutput.Error → 重试；重试耗尽后仅 stream 级传输错误硬失败（跳过 Phase 2），其余（missing-emit / 质量门拒绝）装降级 IR 续跑并显式披露（`SoftAnalyzerError` + `QualityGate` 诊断 + operator 日志）；citation 全 fail → 在原答案前 prepend warning 不丢答案
