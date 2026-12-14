# Codrax

**CODRAX — Code Of Deterministic Reasoning, Anchored eXplanation.**

Codrax 是一个面向工程现场的 AI 协作工具。它的核心目标不是“聊代码”，而是把代码、日志、trace、外部工具和变更流程放到同一个可审计的工作台里，让复杂问题有证据、有边界、有后续动作。

## 快速开始：问第一个代码问题

Codrax 默认把**启动时所在目录**当作要分析的代码仓库。第一次使用时，先 `cd` 到目标代码仓，再启动 Codrax：

```bash
cd /path/to/your/code-repo
codrax
```

进入 REPL 后直接提问，例如：

```text
这个项目的入口在哪里？请给出关键文件和调用链。
```

也可以用单次命令：

```bash
cd /path/to/your/code-repo
codrax --request "这个项目的入口在哪里？请给出关键文件和调用链。"
```

如果你不想切换当前目录，可以显式指定仓库：

```bash
codrax --repo /path/to/your/code-repo --request "这个配置项在哪里定义和消费？"
```

LLM provider、MCP、trace、operation skills 等详细配置见 [docs/user_guide.md](docs/user_guide.md)。

通过 `--htrace capture.pcap` 附加经典 PCAP 后，可直接询问 DNS 请求、未见回复的包号或 P95 耗时。对应查询为 `trace_query {"source":"attached_trace","view":"packet_dns","limit":4}`，原生表格按毫秒展示，预览上限分别作用于有效配对和未见回复两组。抓包时钟不套用 Trace 时间窗。

UDP DNS 配对也可以完全离线运行，不需要模型或仓库；按指定回复包号复核时使用以下命令：

```bash
codrax trace dns --input capture.pcap --response-records 20,41 --limit 4
```

输出 JSON 用原件中从 1 起的包序号标识请求与响应，不包含域名、地址或端口。分位取全部可唯一配对事务的实测最近秩，`--limit` 仅限制示例和未见响应名册的展示。时差属于同一采集点，不是服务端独占耗时或应用首字节时间；未看到回复不表示业务失败。仅覆盖记录了非零接口编号（Linux SLL2）、可完整解码的非分片、单个未压缩问题的普通 UDP/53 消息，不含无接口标识的配对、TCP、加密 DNS 或 PCAPNG。

同一份带接口编号的经典 PCAP 也能核对 TCP 三包：

```bash
codrax trace tcp-handshakes --input capture.pcap --limit 4
```

输出用包号分别标出初始 SYN、反向 SYN+ACK 和正向第三个 ACK，同时给出前段、后段和首尾的实测时差。只统计能在同一接口和会话内确认双方序号的三包；同键重复发起或证据不足不计作成功或失败。`--limit` 只裁剪展示，不改变全量计数和名册摘要。以下结果都不能从该命令推断：全部连接成功率、应用建立耗时、首字节时间。

要区分重复观察到的数据与可能的 TCP 重传，可对同一份 Linux SLL2 抓包运行：

```bash
codrax trace tcp-overlaps --input capture.pcap --limit 4
```

`overlap_packets` 统计与同一接口、同一条流、同一方向先前数据的序号范围有重叠的包。每个包只对先前范围的并集计一次重叠字节；空 ACK 不算数据，不要求 PSH。`retransmission_candidate_packets` 是其中有唯一三包握手见证、序号空间一致且未跨关闭边界的候选。重复采集也会造成重叠，不能据此认定内容相同、发送方确实重传或链路丢包。

`--limit`（1–64）只限制展示，不改变总计和完整名册摘要。结果只给包号、相对时差和统计，不输出地址、端口或载荷。以上离线命令均不需要模型凭证，也不抓取实时流量。

要比较发起方首次发送数据后看见的第一个反向数据包，与对端数据流的起点，可运行：

```bash
codrax trace tcp-first-byte --input capture.pcap --limit 4
codrax trace tcp-first-byte --input capture.pcap --late-starts --limit 4
```

默认按采集顺序报告 `first_reverse_after_initiator`。首见包可能乱序，`reverse_stream_start` 才是首次见到对端流偏移 0 的包。两包时戳相同时用包号区分；对端先发时，早于发起方数据的流起点没有相对时差。`from_initiator` 的单位见 `time_unit`。默认统计到首个 FIN（含其载荷）或 RST，缺测不等于零或超时。

`--late-starts` 单列在无载荷的反向 FIN 之后才采集到的流起点，要求数据序号范围完整位于 FIN 之前，且随后看到发起方确认到 FIN+1。此名册不改变默认计数。两种视图均需可确认方向的唯一握手，只描述采集点的观察，不能据此判定发送顺序、应用请求响应或服务端耗时。

要按时段比较 TCP 实际采集的载荷与首次观察到的序号字节，可运行：

```bash
codrax trace tcp-throughput --input capture.pcap --limit 4
```

从最早的 TCP 数据时戳起每 5 秒一窗，恰在边界的包计入下一窗。末窗截至最后一个数据时戳（含），按每窗 `observed_duration` 换算十进制 kbit/s，时间单位见 `time_unit`。若所有数据同戳或末包恰在新窗起点，该窗保留字节数，速率为 `null`。中间没有观察到载荷的窗口记 0，不证明链路空闲。无载荷不生成窗口；超过 16,384 窗拒绝出数。

每窗按发起方、对端和方向未确认分列，仅从唯一握手到首个 FIN（含其载荷）或 RST 归属双方。每个包的载荷计入所在窗口；`distinct_sequence_bytes` 只在同一接口、同一代流、同一方向首次看见相应位置时计入，后续窗口的重复部分仍计入 `repeated_sequence_bytes`。这两部分之和为 `data_bytes`。窗口覆盖全部 TCP 数据，不是单个进程的应用吞吐，也不能证明对端收到这些字节。`--limit` 只限制预览。

## 编译

Codrax 是 Go 项目，推荐 Go 1.22.5 或更新版本。因为仓库使用 CGO 和本地解析依赖，编译机器需要可用的 C/C++ 工具链。

```bash
make          # 编译当前平台二进制 ./codrax
make test     # 运行测试
make info     # 查看当前平台、Go、工具链信息
```

常见平台准备：

- macOS：安装 Xcode Command Line Tools。
- Linux：安装 `gcc` / `g++` 等基础编译工具。
- Windows：可用原生 MinGW 工具链；需要 Linux static 包时使用 WSL。

## 跨平台编译

跨平台编译同样受 CGO 目标平台工具链约束。Makefile 已提供常用目标：

| 目标 | 命令 | 说明 |
|---|---|---|
| 当前平台 | `make` | 生成 `./codrax` |
| Linux 标准内嵌构建 | `make cross-linux` | `dist/codrax-linux-amd64` 为 glibc/default-tag 开发构建，默认内嵌 Linux `trace_streamer`；该子工具最低要求 glibc 2.34 |
| Linux 静态内嵌构建 | `make static` | Linux/WSL 生成 fully-static Codrax 父程序 `./codrax`，并内嵌独立执行的 Linux `trace_streamer` 子工具；子工具自身仍要求 glibc ≥ 2.34 及其共享库 |
| Linux 静态精简构建 | `make static-slim` | Linux/WSL 生成 fully-static `./codrax-static-slim`，显式不内嵌 `trace_streamer`，需配置外部兼容工具 |
| Linux arm64 | `make cross-linux-arm64` | 需要 `aarch64-linux-gnu-gcc` 等工具链 |
| macOS amd64 | `make cross-darwin` | 推荐在 macOS 上构建 |
| macOS arm64 | `make cross-darwin-arm64` | 推荐在 macOS 上构建 |
| Windows amd64 | `make cross-windows` | 需要 MinGW 目标工具链 |
| 正式发布矩阵 | `make release` | 先执行 payload-scoped 法务批准、SBOM、依赖许可/NOTICE 与构建证明门；当前 `NOASSERTION/blocked` 状态会在清理或构建前 fail-loud |

## 适合什么场景

### 代码理解与影响分析

当你面对一个不熟悉的仓库、模块或函数时，Codrax 可以帮助你快速回答：

- 入口在哪里，调用链怎么走。
- 某个配置、接口、状态字段在哪里定义和消费。
- 一次改动可能影响哪些模块、测试和运行路径。
- 多仓或大仓里，相关代码散落在哪里。

它适合做带 `file:line` 证据的代码解释，而不是只给一段泛泛总结。

### 运行日志与故障定位

当问题来自线上日志、崩溃栈、告警或客户粘贴的运行片段时，Codrax 可以把外部现象和当前仓库源码放在一起分析：

- 根据日志中的错误、栈帧、关键字定位源码锚点。
- 区分外部观察和当前源码证据，避免把日志内容误当源码引用。
- 在证据不足时保留不确定性，而不是强行编出结论。

### Trace / 性能根因分析

Codrax 支持面向 Android、Harmony / HiTrace、东湖等运行时 trace 的性能调查场景，适合分析：

- UI 卡顿、丢帧、长时间 sleep、runnable wait。
- 多跳唤醒链、binder 链路、D 状态、IO wait、锁竞争。
- 同时间窗 CPU 压力、频点、IRQ、内存、后台负载等辅助证据。
- trace 缺口、平台优先级语义、时间单位等容易误判的边界。

这类问题不应该只靠模型手写 grep/awk 反复试探，Codrax 会尽量把可确定的 trace 事实结构化为证据包。

### 本地数据清洗与汇总

当任务的核心是读取本地结构化或半结构化材料并计算结果时，Codrax 会尽量走独立的数据处理通道，而不是把数据材料误当源码文件：

- CSV / TSV / JSON / JSONL / 文本化附件索引的清洗、过滤、去重、join、汇总。
- 需要抽取的非文本材料会先作为客观材料进入目录；只有任务确实需要且配置了对应抽取器时，才会转成文本证据后继续计算。
- 条目级判定、数值字段计算、异常记录筛选。
- 严格输出 JSON-only、CSV-only、单行字符串或 Markdown 表格。
- 对需要过滤、归一、汇总和对账的任务，会尽量生成可审计的材料覆盖、贡献记录和对账摘要，减少“脚本跑通但结果漂移”。

纯只读数据计算不需要 command-operation 审批，也不走源码 citation gate；如果用户同时要求检查代码实现，才会进入数据 + 源码的混合分析。

数据处理运行会在 `.codrax/data-audit/` 留下终态审计文件。中断后需要继续时，可以显式指定 checkpoint：

```bash
codrax --mode=data --data-resume .codrax/data-audit/<checkpoint>.json -r "继续完成这个数据任务"
```

它不会自动恢复旧任务；只有提供 `--data-resume` 时才会读取 checkpoint。

### 外部工具与电脑操作工作流

Codrax 可以通过 MCP 或 operation skills 接入外部能力，例如：

- 公司内告警、工单、日志检索系统。
- 本地脚本、二进制工具、PPT / 文档 / 表格生成器。
- 需要先读说明、提炼参数、再调用下游工具的多步骤 workflow。

这些外部结果会进入独立的外部观察 / operation handoff 通道，不会混进当前源码 citation。低/中风险安全动作可按 operation 策略自动推进；高风险动作需要用户批准，特别危险的操作会被直接拒绝。

### 变更方案与沙箱执行

在明确开启写模式后，Codrax 可以辅助完成代码变更闭环：

- 先产出改动方案。
- 在隔离 worktree 中应用修改。
- 执行验证并区分本次改动引入的问题、已有问题和环境缺失。
- 由用户决定是否接受和合并。

它的定位是“带审批和验证的工程助手”，不是自动改主仓的脚本。

**可选：核对独立命令的输出。** 仅在新的单次 `--mode=write` 应用请求中，可另传 `--observe-command '["packages/widget","python3","-c","from widget import increment; print(increment(7))"]'`。第一个字符串是工作树内的相对目录（根目录用 `.`），其余是 PATH 中已安装的程序名和逐个参数。只有计划要求验证相同目录、相同参数的命令时才可执行一次。请求文字、模型填写的命令、登记现有测试或重载报告都不能授予此权限。

只授权你审过且信任的命令和仓库。命令会以当前用户权限运行修改后的代码；独立工作树不是系统沙箱。参数和输出可能写入报告，勿传入或打印秘密。标准输出、标准错误分别记录，任一路超过 64 KiB、中断或交付版本变化都不能用作结果凭证。同一次运行中的补证可能展示原调用，标注“未重跑”；退出成功不代表整项修改已验证。

## 不适合什么场景

- 没有仓库、日志、trace 或外部证据，却要求确定性结论。
- 需要绕过审批执行高风险电脑操作。
- 希望模型凭感觉给出无法复核的性能或代码根因。
- 把外部日志、MCP 输出、trace 行号当成当前源码引用。

## 设计取向

Codrax 的默认取向是：

- 精确信号用于硬门，噪声信号只做软提示。
- 源码证据、运行时证据、外部工具结果分 lane 传递。
- 用户能看到关键过程，最终答案能回到具体证据。
- 普通代码分析、trace/log 分析、外部 skills、写代码流程彼此隔离，按 typed 意图进入对应路径。

## 进一步了解

- 用户使用手册：[docs/user_guide.md](docs/user_guide.md)
- 架构说明：[docs/architecture.md](docs/architecture.md)

## 开源协议

本仓库代码以 [MIT License](LICENSE) 开源。`third_party/` 下的第三方组件保留其各自的原始协议（如 hmtrace 为 Apache-2.0，见 [third_party/hmtrace/LICENSE.hmtrace.txt](third_party/hmtrace/LICENSE.hmtrace.txt)）。
