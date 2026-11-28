package agent

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracefence"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestFinalCallChainEvidenceBoundaryIsLanguageAgnosticAndLast(t *testing.T) {
	ctx := &types.AgentContext{
		Mutable: types.NewMutableState("trace source to sink"),
		AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{
			Intent:        types.IntentTrace,
			Scenario:      types.ScenarioGeneric,
			AnalyzerHints: types.AnalyzerHints{Kind: string(types.ReqCallChain)},
		}},
	}
	prompt := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	for _, want := range []string{
		"## Final Call-Chain Evidence Boundary",
		"A call-site proves that edge, not the callee's body",
		"Keep the requested conceptual destination separate from the current implementation",
		"selected_terminal_body_calls=`unproven`",
		"storage medium",
		"Class names, method names, comments, layer labels, and request wording do not prove what the endpoint currently does",
		"say only that the grounded chain reaches or invokes the endpoint",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("call-chain final boundary missing %q:\n%s", want, prompt)
		}
	}
	if strings.LastIndex(prompt, "## Final Call-Chain Evidence Boundary") < strings.LastIndex(prompt, "## Submission Checklist") {
		t.Fatalf("call-chain evidence boundary must follow generic structure guidance:\n%s", prompt)
	}
}

func TestTraceFinalReaderFacingLanguageHandoffKeepsControlEnumsOutOfVisibleProse(t *testing.T) {
	inWindow := true
	projection := types.TraceCausalProjection{
		WindowStartTs: 1, WindowEndTs: 1.010,
		RankedSeats: []types.TraceCausalProjectionNode{{
			EvidenceID: "principal", Subject: "worker-1", TypeToken: "priority_inversion_candidate",
			Rank: 1, EffectiveImpactMS: 8.3, ChainRelevance: "on_chain", WithinRequestedWindow: &inWindow,
		}},
	}
	contract := &types.TraceCausalClaimContract{
		Allowed: []types.TraceCausalClaimCaliber{
			types.TraceCausalClaimNoConclusion,
			types.TraceCausalClaimBoundedWindow,
		},
		Ceiling: types.TraceCausalClaimBoundedWindow,
	}
	got := renderTraceFinalReaderFacingLanguageHandoff(
		types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}},
		contract,
		"zh-CN",
	)
	for _, want := range []string{
		"reader_facing_control_metadata_policy=`json_only_never_visible`",
		"内部协议、校验、路由或排序控制所用的字段名、枚举值、状态码和机器键值",
		"reader_causal_scope_options=",
		"selection_rule=`choose_exactly_one_matching_summary_caliber_never_combine`",
		"本轮只报告观测，不选择原因或候选方向 或者 结论仅限所选窗口",
		"结论仅限所选窗口：这是优先验证的候选方向，尚未证明为掉帧或截止期原因",
		"permitted_reader_cause_label=\"优先级反转候选\"",
		"raw_parenthetical_forbidden=true",
		"permitted_reader_mechanism_scope=\"只有每条记录的链路位置和依赖凭证确认其在链上时，才陈述证据行实际计入的低优先级依赖方贡献",
		"not_proven_reader_mechanisms=\"候选标签或唤醒先后本身不证明该线程持有 CPU、锁或资源",
		"不证明同步阻塞、等待其工作完成或直接因果",
		"not a system-authored diagnosis",
		"no model-authored prose is scanned, rejected, deleted, translated, or rewritten",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("reader-facing control-metadata boundary missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "permitted_reader_causal_scope=") {
		t.Fatalf("mutually exclusive causal scopes must not be rendered as one conjunctive permission:\n%s", got)
	}
}

func TestTraceFinalReaderMechanismScopeSeparatesCauseFamilies(t *testing.T) {
	tests := []struct {
		token     string
		want      string
		forbidden string
	}{
		{token: "runnable_wait", want: "runnable 不等于正在 CPU 上执行", forbidden: "等待工作完成"},
		{token: "compute_supply", want: "算力供给项不等于 runnable 调度等待", forbidden: "正常协作"},
		{token: "d_state_or_io_wait", want: "保持状态占用与设备延迟口径分离", forbidden: "正常协作"},
		{token: "sleep_wait", want: "sleep 本身不证明等待谁、等待工作完成", forbidden: "持有 CPU"},
		{token: "jit_compile", want: "不自动证明掉帧、截止期或同步阻塞因果", forbidden: "具体设备"},
		{token: "cpu_pressure", want: "其余压力、活动和聚合只作背景", forbidden: "等待工作完成"},
	}
	for _, tc := range tests {
		t.Run(tc.token, func(t *testing.T) {
			permitted, unproved := traceFinalReaderMechanismScope(tc.token, true)
			got := permitted + "；" + unproved
			if !strings.Contains(got, tc.want) {
				t.Fatalf("scope for %s missing %q: %s", tc.token, tc.want, got)
			}
			if strings.Contains(got, tc.forbidden) {
				t.Fatalf("scope for %s borrowed unrelated family language %q: %s", tc.token, tc.forbidden, got)
			}
		})
	}
	if permitted, unproved := traceFinalReaderMechanismScope("future_exact_family", true); permitted != "" || unproved != "" {
		t.Fatalf("unmapped typed family must fail open to the generic relation boundary, got %q / %q", permitted, unproved)
	}
}

func TestTraceFinalReaderFacingLanguageHandoffUsesEnglishDisplayLexicon(t *testing.T) {
	projection := types.TraceCausalProjection{RankedSeats: []types.TraceCausalProjectionNode{{
		EvidenceID: "principal", Subject: "worker-1", TypeToken: "page_cache_churn",
		Rank: 1, EffectiveImpactMS: 4.2, ChainRelevance: "on_chain",
	}}}
	got := renderTraceFinalReaderFacingLanguageHandoff(
		types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}}, nil, "en",
	)
	if !strings.Contains(got, "permitted_reader_cause_label=\"page-cache churn\"") {
		t.Fatalf("English reader lexicon was not reused:\n%s", got)
	}
}

func TestTraceFinalReaderDecisionCardUsesNaturalLanguageAndPreservesBothAxes(t *testing.T) {
	inWindow := true
	principal := types.TraceCausalProjectionNode{
		EvidenceID: "principal", Subject: "worker-200", TypeToken: "priority_inversion_candidate",
		StateKind: "runnable", Rank: 1, ImpactMS: 8.3, CumulativeImpactMS: 9, RunnableMS: 8.3, EffectiveImpactMS: 8.3,
		ChainRelevance: "on_chain", WithinRequestedWindow: &inWindow,
		RankQueryWindowStartTs: 1, RankQueryWindowEndTs: 1.010,
	}
	targetSymptom := types.TraceCausalProjectionNode{
		EvidenceID: "target-sleep", Subject: "app-100", Object: "s_sleep", StateKind: "s_sleep",
		ImpactMS: 10, CumulativeImpactMS: 10, ChainRelevance: "on_chain", WithinRequestedWindow: &inWindow,
		QueryWindowStartTs: 1, QueryWindowEndTs: 1.010,
	}
	projection := types.TraceCausalProjection{
		ArtifactLabel: "customer.systrace", WindowStartTs: 1, WindowEndTs: 1.010,
		TargetStateAccount: &types.TraceCausalProjectionTargetStateAccount{
			Subject: "app-100", RunnableMS: 1, SleepMS: 8, DStateMS: 0.5, IOWaitMS: 0.5, TotalMS: 10,
			WindowStartTs: 1, WindowEndTs: 1.010, EvidenceID: "target-state",
		},
		RankedSeats:   []types.TraceCausalProjectionNode{principal},
		OnChainCauses: []types.TraceCausalProjectionNode{targetSymptom, principal},
		SemanticSpans: []types.TraceCausalProjectionNode{{
			EvidenceID: "off-chain-jit", Subject: "compiler-300", SemanticClass: "jit_compile",
			ImpactMS: 4.5, ChainRelevance: "background", WithinRequestedWindow: &inWindow, Predicate: "trace_semantic_span", Unit: "ms",
			QueryWindowStartTs: 1, QueryWindowEndTs: 1.010,
		}},
		BackgroundCauses: []types.TraceCausalProjectionNode{{
			EvidenceID: "background", Subject: "system-load", TypeToken: "cpu_pressure",
			ImpactMS: 3.5, ChainRelevance: "background", WithinRequestedWindow: &inWindow,
			QueryWindowStartTs: 1, QueryWindowEndTs: 1.010,
		}},
		BusinessSpanMentions: []types.TraceCausalProjectionBusinessSpanMention{{
			Subject: "worker-200", Name: "BuildFeedCards", Count: 3, TotalMS: 4.2, MaxMS: 2.1,
		}},
	}
	contract := &types.TraceCausalClaimContract{
		Allowed: []types.TraceCausalClaimCaliber{types.TraceCausalClaimBoundedWindow},
		Ceiling: types.TraceCausalClaimBoundedWindow,
	}
	got := renderTraceFinalReaderDecisionCards(nil,
		types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}}, contract, "zh-CN", nil,
		types.TraceWakeupTargetCPUIntegrity{}, false,
	)
	for _, want := range []string{
		"## 面向读者的 Trace 成文事实卡（结论由模型给出）",
		"结论仅限所选窗口：这是优先验证的候选方向",
		"所选分析窗口：1.000000–1.010000 秒（10.000 毫秒）",
		// EVOLUTION RECORD (V3-1, §40.20): the card prints the types-level
		// account sentence (byte-equal with the ledger section and the
		// reader handoff); the uninterruptible figure is the D+IO fold with
		// its scheduler-marked IO share disclosed.
		"工件 customer.systrace；目标线程 app-100；窗口 1.000000–1.010000 秒；",
		"不可中断等待 1.000 毫秒（其中调度器标记的 IO 等待 0.500 毫秒）；合计 10.000 毫秒；本查询范围内：覆盖完整；未归账 0.000 毫秒。",
		"窗口结束后的切入运行属于另一区间",
		"不能把本窗口内未测得的醒后调度延迟写成零",
		"真实耗时集中（已测墙钟占用，用于发现新的优化方向）",
		"worker-200：调度延迟，已测 8.300 毫秒",
		"另有链上累计 9.000 毫秒，这是不同的链路累计口径，不能改称为该状态的实测占用",
		"compiler-300：JIT编译，已测 4.500 毫秒；未证位于依赖链上，只能作为耗时与优化线索，不能作为主因",
		"估算优化潜力（用于修复优先级，不等同于实测等待时长）",
		"第 1 位，worker-200：优先级反转候选；估算优化潜力 8.300 毫秒；低优先级依赖方的调度/算力供给候选，未证明反转已发生或存在锁阻塞；另有链上累计 9.000 毫秒",
		"证据允许的表述：只有每条记录的链路位置和依赖凭证确认其在链上时，才陈述证据行实际计入的低优先级依赖方贡献",
		"尚未证明：候选标签或唤醒先后本身不证明该线程持有 CPU、锁或资源",
		"背景与邻近信息（只能支撑额外排查方向，不得升级为链上主因或参与根因序数）",
		"system-load：CPU竞争压力",
		"业务线索（用于解释链上工作并提出业务修向，不凭名称自行补造因果）",
		"worker-200 的 BuildFeedCards：3 次，合计 4.200 毫秒，单次最大 2.100 毫秒",
		"同时回答真实耗时集中与估算优化潜力影响两个维度",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("reader-ready Trace card missing %q:\n%s", want, got)
		}
	}
	for _, forbidden := range []string{
		"bounded_window_candidate", "priority_inversion_candidate", "on_chain",
		"state_occupancy", "effective_attribution", "priority_or_dependency_supply", "complete",
		"app-100：睡眠等待，已测 10.000 毫秒",
	} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("reader-ready Trace card leaked internal control token %q:\n%s", forbidden, got)
		}
	}
}

func TestTraceFinalReaderActualOccupancyCandidatesOnlyDropsUnpricedTargetStateSymptom(t *testing.T) {
	projection := types.TraceCausalProjection{
		TargetStateAccount: &types.TraceCausalProjectionTargetStateAccount{Subject: "target-100", TotalMS: 10},
		OnChainCauses: []types.TraceCausalProjectionNode{
			{EvidenceID: "symptom", Subject: "target-100", Object: "s_sleep", StateKind: "s_sleep", ImpactMS: 10},
			{EvidenceID: "ranked-target", Subject: "target-100", Object: "runnable", StateKind: "runnable", ImpactMS: 4, EffectiveImpactMS: 3, Rank: 1},
			{EvidenceID: "semantic-target", Subject: "target-100", Object: "jit_compile", SemanticClass: "jit_compile", SpanName: "JitCompile", ImpactMS: 2},
		},
	}
	got := traceFinalReaderActualOccupancyCandidates(projection, 8)
	if len(got) != 2 || got[0].EvidenceID != "ranked-target" || got[1].EvidenceID != "semantic-target" {
		t.Fatalf("reader actual-axis filter must drop only the unpriced target state symptom, got %+v", got)
	}
}

func TestTraceFinalReaderDecisionCardUsesEnglishReaderLabels(t *testing.T) {
	inWindow := true
	node := types.TraceCausalProjectionNode{
		EvidenceID: "io", Subject: "storage-worker", TypeToken: "d_state_or_io_wait",
		StateKind: "io_wait", Rank: 1, ImpactMS: 7, EffectiveImpactMS: 6,
		IOWaitSplitMS:  7, // The state measurement is distinct from the priced impact.
		ChainRelevance: "on_chain", WithinRequestedWindow: &inWindow,
	}
	got := renderTraceFinalReaderDecisionCards(nil, types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{{
		ArtifactLabel: "customer.systrace", RankedSeats: []types.TraceCausalProjectionNode{node},
		OnChainCauses: []types.TraceCausalProjectionNode{node},
	}}}, nil, "en", nil, types.TraceWakeupTargetCPUIntegrity{}, false)
	for _, want := range []string{
		"## Reader-ready Trace facts (the model owns the conclusion)",
		"Measured time concentrations",
		"storage-worker: IO wait, measured 7.000 ms",
		"Modeled potential under existing rules",
		"Rank 1, storage-worker: D-state/iowait; modeled potential 6.000 ms; separate measured state account (IO wait): 7.000 ms",
		"address both measured time concentration and modeled potential under existing rules",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("English reader-ready Trace card missing %q:\n%s", want, got)
		}
	}
	for _, forbidden := range []string{"d_state_or_io_wait", "io_wait", "on_chain", "effective_attribution"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("English reader-ready Trace card leaked internal control token %q:\n%s", forbidden, got)
		}
	}
}

func TestTraceFinalReaderDecisionCardExplainsWaitCallsiteAndWakeupPlacementBoundaries(t *testing.T) {
	inWindow := true
	wait := types.TraceCausalProjectionNode{
		EvidenceID: "io-seat", Subject: "threadpool-400", StateKind: "io_wait",
		ImpactMS: 11, IOWaitSplitMS: 11, EffectiveImpactMS: 11, Rank: 1,
		ChainRelevance: "on_chain", WithinRequestedWindow: &inWindow,
		BlockedReasonCaller: "fscache_page_wait_on_page_bit",
	}
	got := renderTraceFinalReaderDecisionCards(nil, types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{{
		ArtifactLabel: "customer.systrace", RankedSeats: []types.TraceCausalProjectionNode{wait},
		OnChainCauses: []types.TraceCausalProjectionNode{wait},
	}}}, nil, "zh-CN", []types.TraceWakeupCPUTopologyAuthority{{
		Waker: "cookie-200", Wakee: "app-100", WakerCPU: 2, WakeeTargetCPU: 1,
		Relation: types.TraceWakeupCPUTopologyCrossCPU,
	}}, types.TraceWakeupTargetCPUIntegrity{}, false)
	for _, want := range []string{
		"链上等待证据边界",
		"threadpool-400：IO 等待，已测 11.000 毫秒",
		"内核记录的等待调用位置为 `fscache_page_wait_on_page_bit`",
		"没有给出具体等待对象、持有者、文件系统/缓存/存储后端",
		"不证明目标线程的睡眠完全由该线程或该工作传导",
		"不能仅凭符号名称推出预取、缓存穿透等修复方案",
		"cookie-200 在 CPU 2 发出对 app-100 的唤醒，目标 CPU 为 1",
		"不证明 NUMA 开销、迁核成本、直接 CPU 竞争、抢占或醒后延迟原因",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("reader-ready wait/CPU boundary missing %q:\n%s", want, got)
		}
	}
	for _, forbidden := range []string{
		"blocked_reason_caller", "caller_role", "wakeup_cpu_topology_authority", "cpu_relation", "direct_blocking_authority",
	} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("reader-ready wait/CPU boundary leaked control token %q:\n%s", forbidden, got)
		}
	}
}

func TestTraceFinalWakeupCPUAuthorityDowngradesOnlyAffectedPlacement(t *testing.T) {
	ref := types.ObservationSourceRef{Kind: types.ObservationSourceRuntimeArtifact, Path: "/tmp/customer.systrace", ArtifactID: "customer.systrace"}
	integrityRow := types.ObservationRecord{
		ID: "trace_query:t#wakeup_target_cpu_integrity", Origin: types.AnswerEvidenceOriginRuntimeArtifact,
		Producer: "trace_query", GroundingPolicy: types.ClaimGroundingHard, SourceRef: ref,
		Span: types.ObservationSpan{StartTs: 1, EndTs: 2}, Subject: "sched_wakeup.target_cpu",
		Predicate: "wakeup_target_cpu_integrity", Object: "suspected_degraded_all_zero", Value: "1697",
		RichNotes: []string{
			types.TraceNoteKeyWakeupTargetCPUIntegrityStatus + "=suspected_degraded_all_zero",
			types.TraceNoteKeyWakeupTargetCPUObservedCount + "=1697",
			types.TraceNoteKeyWakeupTargetCPUZeroCount + "=1697",
			types.TraceNoteKeyWakeupTargetCPUEmitterCPUCount + "=6",
		},
	}
	edge := types.ObservationRecord{
		ID: "trace_query:t#wakeup_chain_edge:1", Origin: types.AnswerEvidenceOriginRuntimeArtifact,
		Producer: "trace_query", GroundingPolicy: types.ClaimGroundingHard, SourceRef: ref,
		Span: types.ObservationSpan{StartTs: 1.5, EndTs: 1.5}, Subject: "worker-200",
		Predicate: "wakeup_chain_edge", Object: "app-100", RichNotes: []string{
			types.TraceNoteKeyWakeupTs + "=1.500000",
			types.TraceNoteKeyWakeupWakerCPU + "=3",
			types.TraceNoteKeyWakeupWakeeTargetCPU + "=0",
			types.TraceNoteKeyWakeupCPURelation + "=cross_cpu",
		},
	}
	ledger := types.ObservationLedger{Records: []types.ObservationRecord{integrityRow, edge}}
	integrity := types.BuildTraceWakeupTargetCPUIntegrity(ledger)
	got := renderTraceFinalWakeupCPUTopologyAuthority(ledger, integrity)
	for _, want := range []string{"suspected converter degradation", "observed_rows=1697", "raw waker CPU observations remain available", "rank/arithmetic change"} {
		if !strings.Contains(got, want) {
			t.Fatalf("integrity boundary missing %q:\n%s", want, got)
		}
	}
	for _, forbidden := range []string{"wakeup_cpu_topology_authority", "proves cross-CPU wakeup placement"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("affected placement remained strong authority through %q:\n%s", forbidden, got)
		}
	}

	reader := renderTraceFinalReaderDecisionCards(nil, types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{{ArtifactLabel: "customer.systrace"}}}, nil, "zh-CN", nil, integrity, true)
	for _, want := range []string{"疑似转换字段退化", "当前不能据此确认目标投递 CPU", "唤醒依赖关系本身不受影响"} {
		if !strings.Contains(reader, want) {
			t.Fatalf("reader-facing integrity boundary missing %q:\n%s", want, reader)
		}
	}
}

func TestFinalCallChainEvidenceBoundaryAcceptsTypedTerminalBodyOperationWithoutUpgradingItsSemantics(t *testing.T) {
	ctx := &types.AgentContext{
		Mutable: types.NewMutableState("opaque"),
		AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{
			Intent: types.IntentTrace, AnalyzerHints: types.AnalyzerHints{Kind: string(types.ReqCallChain)},
			CallChainEndpointProfile: &types.CallChainEndpointProfile{
				Source: "VisitController.create", Sink: "AuditLog.record", SinkMode: types.CallChainSinkResolutionExact,
			},
		}},
		EvidenceItems: []types.EvidenceItem{{
			ID: "body", Kind: types.EvidenceRelationship, AnchorKind: types.AnchorCall,
			Subject: "AuditLog.record", Object: "System.out.println", OwnerSymbol: "AuditLog.record",
			Source: "src/AuditLog.java", LineStart: 6, Scope: types.ScopeLine,
			GroundingStatus: types.GroundingGrounded, Producer: types.EvidenceProducerRepoMapTerminalBodyCall,
		}},
	}
	prompt := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	for _, want := range []string{
		"body_call_facts=`AuditLog.record -> System.out.println @ src/AuditLog.java:6`",
		"selected_terminal_body_calls=`parser_grounded`",
		"evidence_id=`body`; caller=`AuditLog.record`; exact_operation=`System.out.println`; source=`src/AuditLog.java:6`; effect_scope=`exact_call_only`",
		"keep storage, durability, flushing, synchronization, and completion unproven unless separate typed evidence establishes them",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("terminal-body fact and final authority must agree on %q:\n%s", want, prompt)
		}
	}
}

func TestSelectedTerminalImplementationBoundaryConceptualDestinationKeepsOneOperationPerCandidateLeaf(t *testing.T) {
	ctx := &types.AgentContext{AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{
		CallChainEndpointProfile: &types.CallChainEndpointProfile{SinkMode: types.CallChainSinkResolutionDiscoverPath},
	}}}
	for line := 1; line <= 8; line++ {
		ctx.EvidenceItems = append(ctx.EvidenceItems, types.EvidenceItem{
			ID: "config", Kind: types.EvidenceRelationship, AnchorKind: types.AnchorCall,
			Subject: "Config.resolve", Object: "helper.call", OwnerSymbol: "Config.resolve",
			Source: "src/Config.java", LineStart: line, Scope: types.ScopeLine,
			GroundingStatus: types.GroundingGrounded, Producer: types.EvidenceProducerRepoMapTerminalBodyCall,
		})
	}
	ctx.EvidenceItems = append(ctx.EvidenceItems, types.EvidenceItem{
		ID: "audit", Kind: types.EvidenceRelationship, AnchorKind: types.AnchorCall,
		Subject: "AuditLog.record", Object: "System.out.println", OwnerSymbol: "AuditLog.record",
		Source: "src/AuditLog.java", LineStart: 6, Scope: types.ScopeLine,
		GroundingStatus: types.GroundingGrounded, Producer: types.EvidenceProducerRepoMapTerminalBodyCall,
	})

	got := renderAnswerDocSelectedTerminalImplementationBoundary(ctx)
	for _, want := range []string{
		"terminal_body_candidates=`parser_grounded`; candidate_count=`2`",
		"Each caller below is a candidate endpoint, not automatically the requested business destination",
		"caller=`AuditLog.record`; exact_operation=`System.out.println`",
		"Investigator closure wording, names, comments, and layer labels do not upgrade these exact operations",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("conceptual destination boundary missing %q:\n%s", want, got)
		}
	}
	if strings.Count(got, "caller=`Config.resolve`") != 1 {
		t.Fatalf("conceptual destination candidates should keep one operation per leaf, got:\n%s", got)
	}
}

func TestSelectedTerminalImplementationBoundaryDiscoverTerminalMatchesReceiptCandidateIDs(t *testing.T) {
	profile := &types.CallChainEndpointProfile{
		Source: "Controller.run", SinkMode: types.CallChainSinkResolutionDiscoverTerminal,
	}
	ctx := &types.AgentContext{AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{
		CallChainEndpointProfile: profile,
	}}}
	for _, item := range []types.EvidenceItem{
		{
			ID: "ev-terminal", Kind: types.EvidenceRelationship, AnchorKind: types.AnchorCall,
			Subject: "Leaf.run", Predicate: "calls", Object: "sink.write", Source: "src/Leaf.java", LineStart: 8,
			Scope: types.ScopeLine, GroundingStatus: types.GroundingGrounded,
			Producer: types.EvidenceProducerRepoMapTerminalBodyCall,
		},
		{
			ID: "ev-selected", Kind: types.EvidenceRelationship, AnchorKind: types.AnchorCall,
			Subject: "Audit.record", Predicate: "calls", Object: "console.print", Source: "src/Audit.java", LineStart: 9,
			Scope: types.ScopeLine, GroundingStatus: types.GroundingGrounded,
			Producer: types.EvidenceProducerRepoMapSelectedCallableBodyCall,
		},
	} {
		ctx.EvidenceItems = append(ctx.EvidenceItems, item)
	}
	contract := types.BuildConceptualTerminalResolutionContract(profile, ctx.EvidenceItems)
	got := renderAnswerDocSelectedTerminalImplementationBoundary(ctx)
	if contract == nil || len(contract.Rows) != 2 || !strings.Contains(got, "candidate_count=`2`") {
		t.Fatalf("prompt/contract candidate universe drifted: contract=%+v\nprompt=%s", contract, got)
	}
	for _, row := range contract.Rows {
		needle := "evidence_id=`" + row.EvidenceID + "`"
		if strings.Count(got, needle) != 1 {
			t.Fatalf("schema-published candidate %q must appear exactly once in prompt:\n%s", row.EvidenceID, got)
		}
	}
}

func TestSelectedTerminalImplementationBoundaryExactSinkRetainsBoundedBodyDetail(t *testing.T) {
	ctx := &types.AgentContext{AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{
		CallChainEndpointProfile: &types.CallChainEndpointProfile{
			Source: "Source.run", Sink: "Config.resolve", SinkMode: types.CallChainSinkResolutionExact,
		},
	}}}
	for line := 1; line <= 9; line++ {
		ctx.EvidenceItems = append(ctx.EvidenceItems, types.EvidenceItem{
			ID: fmt.Sprintf("config-%d", line), Kind: types.EvidenceRelationship, AnchorKind: types.AnchorCall,
			Subject: "Config.resolve", Object: fmt.Sprintf("helper.call%d", line), OwnerSymbol: "Config.resolve",
			Source: "src/Config.java", LineStart: line, Scope: types.ScopeLine,
			GroundingStatus: types.GroundingGrounded, Producer: types.EvidenceProducerRepoMapTerminalBodyCall,
		})
	}
	got := renderAnswerDocSelectedTerminalImplementationBoundary(ctx)
	if !strings.Contains(got, "selected_terminal_body_calls=`parser_grounded`") ||
		strings.Contains(got, "terminal_body_candidates=") || strings.Count(got, "caller=`Config.resolve`") != 8 {
		t.Fatalf("exact typed sink should retain the bounded selected-body detail:\n%s", got)
	}
}

func TestFinalTraceDecisionBoundaryFollowsGenericGuidanceAndKeepsModelOwnership(t *testing.T) {
	ctx := answerDocCausalCeilingTestContext(true)
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{{
		ToolName: "trace_query",
		Success:  true,
		TraceEvidenceAuthority: &types.TraceEvidenceAuthority{
			View: "frame_root_cause_bundle", FrameEvidenceStatus: "absent", CausalConclusion: "unproven",
		},
		Observations: []types.ObservationRecord{{
			ID:              "typed-seat",
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			SourceRef: types.ObservationSourceRef{
				Kind: types.ObservationSourceRuntimeArtifact, ArtifactID: "customer.systrace", ArtifactKind: "trace",
			},
			Span:      types.ObservationSpan{StartTs: 10, EndTs: 10.020, LineStart: 1, LineEnd: 2},
			ClaimKey:  "root_cause_primary:worker-200",
			Predicate: "root_cause_primary",
			Subject:   "worker-200",
			Object:    "runnable",
			Value:     "7.000",
			Unit:      "ms",
			RichNotes: []string{
				"rank=1", "tier=primary", "chain_relevance=on_chain", "impact_ms=7.000", "effective_impact_ms=6.000", "fix_direction=scheduling_priority", "selected_window=10.000000..10.020000",
				// A local direction leader requires the complete typed query board,
				// independently of whether a target state account was observed.
				types.TraceNoteKeyRankBoardTarget + "=app-100",
				types.TraceNoteKeyRankBoardParams + "=same-board-fixture",
			},
		}, {
			ID:              "typed-wakeup-topology",
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			GroundingPolicy: types.ClaimGroundingHard,
			SourceRef: types.ObservationSourceRef{
				Kind: types.ObservationSourceRuntimeArtifact, ArtifactID: "customer.systrace", ArtifactKind: "trace",
			},
			ClaimKey:  "wakeup_chain_edge:worker-200->app-100",
			Predicate: "wakeup_chain_edge",
			Subject:   "worker-200",
			Object:    "app-100",
			RichNotes: []string{
				types.TraceNoteKeyWakeupWakerCPU + "=2",
				types.TraceNoteKeyWakeupWakeeTargetCPU + "=1",
				types.TraceNoteKeyWakeupCPURelation + "=cross_cpu",
			},
		}, {
			ID:              "semantic-relation-only",
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			SourceRef: types.ObservationSourceRef{
				Kind: types.ObservationSourceRuntimeArtifact, ArtifactID: "customer.systrace", ArtifactKind: "trace",
			},
			Span:      types.ObservationSpan{StartTs: 10.002, EndTs: 10.012, LineStart: 3, LineEnd: 4},
			ClaimKey:  "root_cause_context_only:worker-201",
			Predicate: "root_cause_context_only",
			Subject:   "worker-201",
			Object:    "class_verification",
			Value:     "8.000",
			Unit:      "ms",
			RichNotes: []string{"rank=0", "tier=context_only", "chain_relevance=on_chain", "causality=on_wakeup_chain", "semantic_class=class_verification", "on_chain_basis=semantic_chain_interval_relation", "impact_ms=8.000", "effective_impact_ms=0.000", "selected_window=10.000000..10.020000"},
		}},
	}}})

	// The selected-frame boundary requires the same producer-owned query
	// locator on all rows, not an unbound artifact label from a past probe.
	artifacts := ctx.Mutable.TurnAArtifacts()
	for i := range artifacts.ToolResults[0].Observations {
		ref := &artifacts.ToolResults[0].Observations[i].SourceRef
		ref.Path, ref.QueryScopeID = "customer.systrace", "selected-frame-query"
		ref.QueryWindowKnown, ref.QueryWindowStartTs, ref.QueryWindowEndTs = true, 10, 10.020
	}
	ctx.Mutable.SetTurnAArtifacts(*artifacts)
	prompt := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	for _, want := range []string{
		"## Final Trace Decision Boundary (Typed Facts; Model-Owned Conclusion)",
		tracefence.OptimizationMeaningEN,
		"You own the diagnosis, prioritization, optimization direction, and wording",
		"Principal Trace summary contract",
		"exactly one value allowed by the dispatch-local tool schema",
		"never repeat the field name or its machine value in visible prose",
		"No conclusion is inferred from prose or written for you",
		"Trace JSON field scope: set `trace_causal_claim_caliber` exactly once on that principal summary",
		"omit it from every section, table, diagram, list, decision, and caveat block",
		"`candidate_role` is not a runtime entity type",
		"omit it from thread, process, CPU, frame, and span rows",
		"Causal evidence boundary: the selected evidence supports at most a bounded-window candidate or first validation direction",
		"Frame evidence boundary: the selected evidence produced no frame or deadline observation bound to the target",
		"proves neither that a frame drop occurred nor that no frame drop occurred",
		"selected_window_authority artifact=`customer.systrace`; selected_window=`10.000000..10.020000`",
		"time_role_authority artifact=`customer.systrace`; selected_query_window=`10.000000..10.020000`; selected_query_window_duration=20.000ms",
		"attachment_extent_role=`artifact_navigation_only_not_selected_window_duration`",
		"out_of_window_artifact_preview=`navigation_only_not_selected_window_evidence`",
		"No target-bound frame boundary, completion, or deadline is provided",
		"scheduler_state_interval_authority=`typed_state_segments`",
		"time from wakeup until the next sched-in is runnable_wait",
		"trace_value_caliber_authority=`measured_occupancy_vs_effective_attribution`",
		"never call it an actual wait/state duration",
		"wakeup_cpu_topology_authority waker=`worker-200`; wakee=`app-100`; waker_cpu=`2`; wakee_target_cpu=`1`; cpu_relation=`cross_cpu`",
		"Do not say the waker occupied, preempted, or directly competed on the wakee target CPU",
		"do not attribute the wakee's post-wakeup runnable delay to the waker's later work",
		"wakeup_cpu_topology_unknowns=`remain_unknown`",
		"semantic_credential_authority=`typed_basis_present`",
		"`semantic_chain_interval_relation` and `host_wakeup_edge_pre_span` are priced on-chain credentials",
		// RE-BASED (HMC377 E2, owner ruling 2026-11-18): the boundary note
		// quotes the one wakeup rule instead of the internal pre-edge formula.
		"effective_impact_ms is its exact chain-interval intersection or the share the wakeup rule prices",
		"inside the wait of the analysed thread that this wakeup ended",
		"do not say the target slept waiting for that operation",
		"state the exact wakeup/path relation separately",
		"target_direct_blocking_authority=`unavailable_without_typed_target`",
		"direct_blocking_decision=`not_established`",
		"fix_direction_summary_authority=`exact_typed_subtotal_when_published_else_single_leader`",
		"cross_direction_joint_total_authority=`not_provided`",
		"compact_unknowns: evidence_absence_implication=`unknown_not_false`",
		"cross_direction_physical_relation=`unresolved_unless_an_exact_pair_row_says_otherwise`",
		"target_direct_blocking_not_established_does_not_prove_no_external_blocking=`true`",
		"absent_overlap_record_proves_independence=`false`",
		"cause_decomposition_status=`not_closed_by_state_partition_or_ranked_seat_roster`",
		"exhaustive_cause_wording=`requires_one_exact_typed_additive_cause_partition`",
		"direction_subtotal_authority=`not_provided_without_exact_fold`",
		"leader_subject=`worker-200`",
		"cross_row_addition=`not_authorized_without_exact_typed_relation`",
		"final_synthesis_scope: principal_root_cause_population=`typed_on_chain_only`",
		"adjacent_and_background_role=`supporting_context_and_additional_investigation_only`",
		"actual_occupancy_and_existing_rule_eliminable=`separate_decision_axes`",
		"Frame attribution is limited to selected-window observations",
		"Out-of-window markers are navigation only",
		"does not prove physical independence",
		"does not prove synchronous blocking, lock ownership, post-wakeup preemption, or physical coupling",
		"## Reader-ready Trace facts (the model owns the conclusion)",
		// Preserve the internal-metadata boundary without forbidding the
		// reader-facing field names and statuses of the observed data.
		"Do not expose internal protocol, validation, routing, or ranking-control field names, enum values, status codes",
		"relevant, evidence-supported raw-data field names, units, identifiers, and business statuses",
		"address both measured time concentration and modeled potential under existing rules",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("trace final boundary missing %q:\n%s", want, prompt)
		}
	}
	for _, forbidden := range []string{"causal_conclusion=", "frame_evidence_status=", "frame_evidence_status_semantics="} {
		if strings.Contains(renderAnswerDocTraceFinalDecisionBoundary(ctx), forbidden) {
			t.Fatalf("final decision boundary leaked raw control metadata %q:\n%s", forbidden, renderAnswerDocTraceFinalDecisionBoundary(ctx))
		}
	}
	decisionBoundary := renderAnswerDocTraceFinalDecisionBoundary(ctx)
	if !strings.Contains(decisionBoundary, tracefence.OptimizationMeaningEN) {
		t.Fatal("final synthesis boundary lost the shared estimate-versus-realized-benefit meaning")
	}
	for _, forbidden := range []string{
		"bounded_window_candidate", "no_causal_conclusion", "typed_chain_cause", "typed_frame_cause", "trace_causal_claim_caliber_mapping",
	} {
		if strings.Contains(decisionBoundary, forbidden) {
			t.Fatalf("final Trace synthesis boundary repeated JSON control enum %q:\n%s", forbidden, decisionBoundary)
		}
	}
	if strings.LastIndex(prompt, "## Final Trace Decision Boundary") < strings.LastIndex(prompt, "## Submission Checklist") {
		t.Fatalf("trace decision boundary must follow generic structure guidance:\n%s", prompt)
	}
	if strings.LastIndex(prompt, "## Reader-ready Trace facts") < strings.LastIndex(prompt, "relation_scope=`typed_relations_only`") {
		t.Fatalf("reader-ready Trace facts must be the final synthesis seam after raw control metadata:\n%s", prompt)
	}
	for _, forbidden := range []string{"the root cause is", "the primary cause is", "system-authored conclusion"} {
		if strings.Contains(strings.ToLower(renderAnswerDocTraceFinalDecisionBoundary(ctx)), forbidden) {
			t.Fatalf("typed boundary authored a conclusion phrase %q", forbidden)
		}
	}

	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile = &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeBoundedFactSet}
	bounded := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	if strings.Contains(bounded, "## Final Trace Decision Boundary") {
		t.Fatalf("bounded fact request was widened into trace synthesis:\n%s", bounded)
	}
}

func TestFinalTraceSemanticRelationAuthorityUsesTypedBasisOnly(t *testing.T) {
	relation := types.TraceCausalProjectionNode{
		Subject: "worker-201", SemanticClass: "class_verification",
		OnChainBasis: types.TraceCausalOnChainBasisSemanticChainIntervalRelation,
		ImpactMS:     8, EffectiveImpactMS: 0,
	}
	set := types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{{
		OnChainCauses: []types.TraceCausalProjectionNode{relation},
	}}}
	got := renderTraceFinalSemanticRelationOnlyAuthority(set)
	for _, want := range []string{
		"semantic_credential_authority=`typed_basis_present`",
		// RE-BASED (HMC377 E2): "pre-edge share" → the quoted wakeup rule.
		"the share the wakeup rule prices",
		"semantic completion MECHANISM stays unproven",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("typed relation-only boundary missing %q: %s", want, got)
		}
	}
	for _, forbidden := range []string{"the root cause is", "the primary cause is", "worker-201", "class_verification"} {
		if strings.Contains(strings.ToLower(got), forbidden) {
			t.Fatalf("boundary authored or copied a model conclusion/entity %q: %s", forbidden, got)
		}
	}

	set.Projections[0].OnChainCauses[0].OnChainBasis = types.TraceCausalOnChainBasisSelfDeterministicSpan
	if got := renderTraceFinalSemanticRelationOnlyAuthority(set); got != "" {
		t.Fatalf("target-self positive semantic row must not trigger relation-only guidance: %s", got)
	}
}

func TestFinalLogPeerDecisionBoundarySuppressesNoisyRelationSynthesisButKeepsModelOwnership(t *testing.T) {
	mu := types.NewMutableState("compare the two runtime errors")
	mu.SetLogTriage(&types.LogBundle{Errors: []types.LogError{
		{Type: "cangjie_panic", Message: "native panic"},
		{Type: "arkts_error", Message: "bridge invocation failed"},
	}})
	mu.SetInvestigationComplete("the Cangjie panic propagated through the bridge into ArkTS")
	mu.SetTurnAArtifacts(types.TurnAArtifacts{InvestigationNotes: []string{
		"Cangjie is the caller and ArkTS is the callee",
	}})
	ctx := &types.AgentContext{
		Mutable: mu,
		AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{
			Intent: types.IntentRootCause, Scenario: types.ScenarioRootCause,
			RuntimeQuestionProfile: &types.RuntimeQuestionProfile{
				Scope:        types.RuntimeQuestionScopeBoundedFactSet,
				FactFamilies: []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactOtherObservedValue},
			},
		}},
	}

	prompt := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	for _, want := range []string{
		"## Final Runtime Error Relationship Evidence",
		"No validated explicit artifact marker connects one top-level error",
		"Answer the requested per-error/frame dimensions independently from the observations below",
		"first frame listed for each stack is its first observed",
		"Error occurrence 1: triager label `cangjie_panic` [diagnostic label (unverified)]; message `native panic`",
		"Error occurrence 2: triager label `arkts_error` [diagnostic label (unverified)]; message `bridge invocation failed`",
		"Do not label either peer occurrence as the other's true or underlying trigger",
		"A message may be quoted as that occurrence's literal text without upgrading it into an edge",
		"user requested finite per-occurrence facts, not a cross-stack causal attribution",
		"Do not add a cross-error root-cause or propagation conclusion",
		"The final wording and conclusion remain model-authored",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("peer-log final boundary missing %q:\n%s", want, prompt)
		}
	}
	if strings.LastIndex(prompt, "## Final Runtime Error Relationship Evidence") < strings.LastIndex(prompt, "## Submission Checklist") {
		t.Fatalf("peer-log final boundary must follow generic guidance:\n%s", prompt)
	}
	for _, forbidden := range []string{"cross_error_relation=", "runtime_question_scope="} {
		if strings.Contains(prompt, forbidden) {
			t.Fatalf("final peer-error context leaked internal enum %q:\n%s", forbidden, prompt)
		}
	}
	for _, forbidden := range []string{
		"## Investigation Narrative Handoff",
		"Cangjie is the caller and ArkTS is the callee",
		"the Cangjie panic propagated through the bridge into ArkTS",
	} {
		if strings.Contains(prompt, forbidden) {
			t.Fatalf("untyped peer relation synthesis leaked into finalizer context %q:\n%s", forbidden, prompt)
		}
	}
	if got := mu.StableInvestigationCompleteReason(); got == "" {
		t.Fatal("context projection must not delete the model-authored audit history")
	}
	if turnA := mu.TurnAArtifacts(); turnA == nil || len(turnA.InvestigationNotes) != 1 {
		t.Fatalf("context projection must preserve raw investigation notes for audit: %+v", turnA)
	}
}

func TestFinalTargetCPUIdentityBoundaryKeepsPIDOutOfCPUAuthority(t *testing.T) {
	mu := types.NewMutableState("inspect target CPU placement")
	mu.AppendDispatchToolResult(types.ToolResult{
		ToolName: "trace_query",
		Success:  true,
		Observations: []types.ObservationRecord{{
			ID:        "trace_query:test#target_cpu_running:1",
			Origin:    types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:  "trace_query",
			Subject:   "raw-21",
			Predicate: "target_cpu_running",
			Object:    "cpu=5",
			Value:     "8.000",
			Unit:      "ms",
			RichNotes: []string{"target_cpu_running_roster_status=complete", "target_cpu_running_assignment_status=complete"},
		}},
	})
	ctx := &types.AgentContext{Mutable: mu}

	got := renderAnswerDocTargetCPUIdentityBoundary(ctx)
	for _, want := range []string{
		"## Final Target CPU Identity Boundary (Typed Facts; Model-Owned Conclusion)",
		"target=`raw-21`; scheduler_cpu=`cpu=5`; running=`8.000ms`",
		"roster_status=`complete`; assignment_status=`complete`",
		"parenthesized numeric field is PID/TGID identity, not a CPU number",
		"do not infer CPU migration by comparing PID/TGID with a CPU field",
		"The final explanation remains model-authored",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("target CPU identity boundary missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "CPU20") || strings.Contains(got, "cpu=20") {
		t.Fatalf("PID/TGID must not mint an unobserved CPU identity:\n%s", got)
	}
}

func TestFinalLogPeerDecisionBoundaryDoesNotApplyToOneError(t *testing.T) {
	mu := types.NewMutableState("inspect one runtime error")
	mu.SetLogTriage(&types.LogBundle{Errors: []types.LogError{{Type: "cangjie_panic"}}})
	mu.SetTurnAArtifacts(types.TurnAArtifacts{InvestigationNotes: []string{"single-error context"}})
	ctx := &types.AgentContext{Mutable: mu, AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{
		Intent: types.IntentRootCause, Scenario: types.ScenarioRootCause,
	}}}

	prompt := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	if strings.Contains(prompt, "## Final Runtime Error Relation Boundary") {
		t.Fatalf("single error was misclassified as a peer-relation boundary:\n%s", prompt)
	}
	if !strings.Contains(prompt, "## Investigation Narrative Handoff") || !strings.Contains(prompt, "single-error context") {
		t.Fatalf("single-error advisory handoff was over-suppressed:\n%s", prompt)
	}
}

func TestFinalPerfSampleStatisticalBoundaryUsesTypedCaliberAndStaysLast(t *testing.T) {
	mu := types.NewMutableState("inspect perf samples")
	mu.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{{
		ToolName: "trace_query", Success: true,
		Observations: []types.ObservationRecord{{
			ID: "perf-caliber", Origin: types.AnswerEvidenceOriginRuntimeArtifact, Producer: "trace_query",
			Role: types.AnswerAggregateRoleSupportingCoverage, GroundingPolicy: types.ClaimGroundingHard,
			SourceRef: types.ObservationSourceRef{Kind: types.ObservationSourceRuntimeArtifact, ArtifactID: "attached_trace"},
			ClaimKey:  "perf_sample_statistical_caliber", Subject: "perf_sample_population",
			Predicate: "perf_sample_statistical_caliber", Object: "single_observation_no_comparison",
			Value: "1", Unit: "samples",
			RichNotes: []string{types.TraceNoteKeyPerfStatisticalCaliber + "=observed_sample_count=1,observed_rank_scope=single_observation_no_comparison,weight_share_scope=within_observed_same_event_unit_cohort_only_not_elapsed_time_or_cpu_utilization,workload_hotspot_inference=not_established_by_perf_context_alone,temporal_coverage_fraction=unavailable,sampling_design_receipt=not_carried_by_perf_context"},
		}},
	}}})
	ctx := &types.AgentContext{Mutable: mu, AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{
		Intent: types.IntentExplain, Scenario: types.ScenarioPerformanceBottleneck,
		RuntimeQuestionProfile: &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeBoundedFactSet},
	}}}

	prompt := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	for _, want := range []string{
		"## Final Perf-Sample Statistical Boundary (Typed Facts; Model-Owned Conclusion)",
		"observed_sample_count=`1`",
		"observed_rank_scope=`single_observation_no_comparison`",
		"not CPU utilization",
		"rather than a comparative workload hotspot",
		"workload-hotspot confidence and temporal coverage remain unavailable",
		"The final explanation remains model-authored",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("perf statistical boundary missing %q:\n%s", want, prompt)
		}
	}
	if strings.LastIndex(prompt, "## Final Perf-Sample Statistical Boundary") < strings.LastIndex(prompt, "## Submission Checklist") {
		t.Fatalf("perf statistical boundary must follow generic guidance:\n%s", prompt)
	}
}

func TestTraceFinalStateValueAuthoritySeparatesMeasuredOccupancyFromEffectiveAttribution(t *testing.T) {
	projection := types.TraceCausalProjection{
		ArtifactLabel: "customer.systrace",
		BackgroundCauses: []types.TraceCausalProjectionNode{{
			EvidenceID: "logger-bg", Subject: "logger-900", StateKind: "d_sleep",
			ImpactMS: 7, CumulativeImpactMS: 19.5, EffectiveImpactMS: 7,
			DStateSplitMS: 7,
			StartTs:       2.0005, EndTs: 2.020,
		}},
	}
	got := renderTraceFinalStateValueAuthority(types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}})
	for _, want := range []string{
		"subject=`logger-900`",
		"state_kind=`d_sleep`",
		"measured_state_occupancy=7.000ms",
		"effective_attribution=7.000ms",
		"chain_cumulative=19.500ms",
		"chain_cumulative_role=`node_or_subchain_account_not_state_occupancy`",
		"relation=`distinct_do_not_substitute`",
		"locator_range=`2.000500..2.020000`",
		"record range (single occurrence unproven)",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("state-value authority missing %q:\n%s", want, got)
		}
	}

	projection.BackgroundCauses[0].CumulativeImpactMS = 7
	if got := renderTraceFinalStateValueAuthority(types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}}); got != "" {
		t.Fatalf("equal measured/cumulative/effective values need no distinction row: %s", got)
	}
}

func TestTraceFinalTimeRoleAuthorityKeepsSelectedWindowStateSeparateFromAttachmentExtent(t *testing.T) {
	projection := types.TraceCausalProjection{
		ArtifactLabel: "customer.systrace", WindowStartTs: 2, WindowEndTs: 2.020,
		TargetStateAccount: &types.TraceCausalProjectionTargetStateAccount{
			Subject: "app-100", SleepMS: 20, TotalMS: 20, WindowStartTs: 2, WindowEndTs: 2.020,
		},
	}
	got := renderTraceFinalTimeRoleAuthority(types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}})
	for _, want := range []string{
		"selected_query_window=`2.000000..2.020000`",
		"selected_query_window_duration=20.000ms",
		"attachment_extent_role=`artifact_navigation_only_not_selected_window_duration`",
		"out_of_window_switch_in_role=`separate_event_not_selected_window_state_duration`",
		"selected_window_target_state subject=`app-100`",
		"sleep=20.000ms",
		"accounted_total=20.000ms",
		"partition_members=`five_engine_lanes`",
		"sleep_state_semantics=`state_only_mechanism_unproven`",
		"not that it was normal pacing, downstream-response waiting, lock/condition waiting, IPC, timer/event waiting, or the root cause",
		"duration_selection_rule=`use_the_value_whose_typed_role_matches_the_sentence`",
		"A post-wakeup runnable/dispatch duration requires its own typed interval",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("final time-role authority missing %q:\n%s", want, got)
		}
	}
}

func TestTraceFinalBlockedReasonStateRelationKeepsRecordCensusSeparateFromStateIntervals(t *testing.T) {
	count := 12
	record := types.ObservationRecord{
		ID: "blocked-census", Origin: types.AnswerEvidenceOriginRuntimeArtifact,
		Producer: "trace_query", GroundingPolicy: types.ClaimGroundingHard,
		SourceRef: types.ObservationSourceRef{
			Kind: types.ObservationSourceRuntimeArtifact, Path: "/captures/donghu.ftrace",
			PayloadRef: "/results/donghu.json", RawRef: "/results/donghu.txt", QueryScopeID: "producer-query-a",
		},
		Predicate: "blocked_reason_census", Subject: "CompThread_0-2955",
		Value: "12", ResultCount: &count,
		RichNotes: []string{
			types.TraceNoteKeySelectedWindow + "=13762.791708..13763.024898",
			types.TraceNoteKeyBlockedReasonCensus + "=dma_fence_default_w×12(Σ39.157ms)",
		},
	}
	projection := types.TraceCausalProjection{
		ArtifactPath: "/captures/donghu.ftrace", ArtifactLabel: "donghu.ftrace",
		WindowStartTs: 13762.791708, WindowEndTs: 13763.024898,
		TargetStateAccount: &types.TraceCausalProjectionTargetStateAccount{
			Subject: "CompThread_0-2955", EvidenceID: "state-account", DStateMS: 36.757, IOWaitMS: 0,
			TotalMS: 36.757, WindowStartTs: 13762.791708, WindowEndTs: 13763.024898,
		},
	}
	// The companion needs a real same-result state record; the original
	// projection values and all distinct-domain wording assertions stay intact.
	state := b1638StateRecord(*projection.TargetStateAccount, record.SourceRef)
	got := renderTraceFinalBlockedReasonStateRelation(
		types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}},
		types.ObservationLedger{Records: []types.ObservationRecord{state, record}},
	)
	for _, want := range []string{
		"subject=`CompThread_0-2955`",
		"scheduler_state_caliber=`sched_switch_interval_wall_clock`",
		"d_state=36.757ms",
		"io_wait=0.000ms",
		"measured_io_wait_authority=`exact_zero_for_this_state_account`",
		"zero_io_wait_inference_scope=`accounting_bucket_only`",
		"underlying_storage_or_dependency_mechanism_exclusion_permission=`forbidden_without_separate_typed_evidence`",
		"blocked_reason_records=12",
		"blocked_reason_census=`dma_fence_default_w×12(Σ39.157ms)`",
		"blocked_reason_caliber=`kernel_record_count_and_vendor_reported_delay_sum`",
		"blocked_reason_caller_identity_role=`kernel_call_site_symbol_only`",
		"waited_object_identity=`not_provided_by_census_alone`",
		"resource_holder_identity=`not_provided_by_census_alone`",
		"subsystem_mechanism=`not_provided_by_census_alone`",
		"caller_to_wait_cause_relation=`unproven_without_separate_typed_identity_or_dependency`",
		"relation=`unjoined_distinct_observation_domains`",
		"record_to_state_occurrence_mapping=`not_provided`",
		"count_or_delay_difference_interpretation=`forbidden`",
		"fix_direction_caliber=`coarse_validation_family_only`",
		"specific_io_mechanism_authority=`not_provided_by_fix_direction`",
		"identifier_lexical_semantics_authority=`none`",
		"neutral_answer_shape=`measured_state_wall_clock_plus_kernel_call_site_plus_unknown_object_boundary`",
		"A raw fix-direction token is a broad family for prioritizing follow-up validation",
		"it does not prove IO, a waited object, a resource holder, a subsystem, or a mechanism",
		"Do not infer resource semantics from a call-site identifier's spelling",
		"report only that this scheduler accounting bucket is zero",
		"do not say it proves the absence of underlying storage IO, device wait, or another dependency mechanism",
		"Such mechanism exclusion requires separate typed evidence",
		"Do not describe this seat as measured IO wait",
		"the diagnosis and wording remain model-owned",
		"Do not pair records with state segments",
		"Report the caller only as the kernel call site",
		"unless a separate typed interval join provides that mapping",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("blocked-reason/state relation missing %q:\n%s", want, got)
		}
	}

	wrongCapture := record
	wrongCapture.SourceRef.Path = "/captures/other.ftrace"
	wrongWindow := record
	wrongWindow.RichNotes = []string{
		types.TraceNoteKeySelectedWindow + "=13762.000000..13762.100000",
		types.TraceNoteKeyBlockedReasonCensus + "=dma_fence_default_w×12(Σ39.157ms)",
	}
	wrongSubject := record
	wrongSubject.Subject = "another-2956"
	for name, candidate := range map[string]types.ObservationRecord{
		"capture": wrongCapture, "window": wrongWindow, "subject": wrongSubject,
	} {
		if got := renderTraceFinalBlockedReasonStateRelation(
			types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}},
			types.ObservationLedger{Records: []types.ObservationRecord{state, candidate}},
		); got != "" {
			t.Fatalf("cross-%s census must not bind to the selected state account: %s", name, got)
		}
	}
}

func TestTraceFinalTargetWaitEnumerationAuthorityOverridesCandidateDisplayCaps(t *testing.T) {
	const subject = "CompThread_0-2955"
	count := 3
	ref := types.ObservationSourceRef{
		Kind: types.ObservationSourceRuntimeArtifact, Path: "/captures/donghu.ftrace", ArtifactID: "donghu.ftrace",
		PayloadRef: "complete-waits.json", RawRef: "complete-waits.json",
	}
	records := []types.ObservationRecord{{
		ID: "trace_query:window#target_window_wait_occurrences", Origin: types.AnswerEvidenceOriginRuntimeArtifact,
		Producer: "trace_query", GroundingPolicy: types.ClaimGroundingHard, SourceRef: ref,
		Span: types.ObservationSpan{StartTs: 10, EndTs: 10.020}, Predicate: "target_window_wait_occurrences",
		Subject: subject, Object: "complete", Value: "3", ResultCount: &count,
		RichNotes: []string{"selected_window=10.000000..10.020000"},
	}}
	for i := 1; i <= count; i++ {
		start := 10 + float64(i)*0.002
		records = append(records, types.ObservationRecord{
			ID:     fmt.Sprintf("trace_query:window#target_window_wait_occurrence:%d", i),
			Origin: types.AnswerEvidenceOriginRuntimeArtifact, Producer: "trace_query",
			GroundingPolicy: types.ClaimGroundingHard, SourceRef: ref,
			Span:      types.ObservationSpan{StartTs: start, EndTs: start + 0.001},
			Predicate: "target_window_wait_occurrence", Subject: subject,
			Object: "state=d_sleep;iowait=0;caller=dma_fence_default_w", Value: "1.000", Unit: "ms",
			RichNotes: []string{"selected_window=10.000000..10.020000"},
		})
	}
	rm := &types.RequestModel{RuntimeTargets: []types.RuntimeTarget{{
		Kind: types.RuntimeTargetKindThread, PID: 2955, Thread: subject, Source: "user_explicit",
	}}}
	got := renderTraceFinalTargetWaitEnumerationAuthority(types.ObservationLedger{Records: records}, rm)
	for _, want := range []string{
		"rowset_permission=`exact_complete_same_result`",
		"occurrence_count=3",
		"complete_occurrence_ordinals=`1..3`",
		"wall_clock_sum=3.000ms",
		"candidate_view_compaction_role=`does_not_downgrade_this_rowset`",
		"missing_occurrence_inference=`forbidden`",
		"residual_count_or_duration_estimation=`forbidden`",
		"does not prove that any occurrence in this complete target-wait rowset is missing",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("complete wait enumeration authority missing %q:\n%s", want, got)
		}
	}

	records = records[:len(records)-1]
	if got := renderTraceFinalTargetWaitEnumerationAuthority(types.ObservationLedger{Records: records}, rm); got != "" {
		t.Fatalf("incomplete same-result rowset must fail closed: %s", got)
	}
}

func TestTraceFinalSupplyFoldValueAuthorityPublishesTypedEquation(t *testing.T) {
	node := types.TraceCausalProjectionNode{
		EvidenceID: "rank-1", Subject: "CompThread_0-2955", StateKind: "running",
		CumulativeImpactMS: 74.915, EffectiveImpactMS: 65.912,
		SupplyFoldComputed: true, SupplyFoldDeficitMS: 65.912, SupplyFoldIdealMS: 9.003,
		SupplyFoldKnownMS: 74.915,
	}
	set := types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{{
		ArtifactLabel: "donghu.ftrace", RankedSeats: []types.TraceCausalProjectionNode{node},
	}}}
	got := renderTraceFinalSupplyFoldValueAuthority(set)
	for _, want := range []string{
		"folded_running_total=74.915ms",
		"ideal_equivalent_running=9.003ms",
		"low_frequency_supply_deficit=65.912ms",
		"equation=`ideal_equivalent_running + low_frequency_supply_deficit = folded_running_total`",
		"effective_to_deficit_relation=`same_numeric_value_as_supply_deficit_for_this_seat`",
		"occupancy_minus_effective_role=`not_a_supply_deficit_formula`",
		"Do not derive or rename measured occupancy minus effective attribution as another supply deficit",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("supply-fold value authority missing %q:\n%s", want, got)
		}
	}

	conflicted := node
	conflicted.SupplyFoldKnownMS = 70
	set.Projections[0].RankedSeats = []types.TraceCausalProjectionNode{conflicted}
	if got := renderTraceFinalSupplyFoldValueAuthority(set); got != "" {
		t.Fatalf("inconsistent fold coverage must fail closed: %s", got)
	}
}

func TestFinalizerPromptCarriesBlockedReasonStateRelationAtProductionBoundary(t *testing.T) {
	count := 12
	ref := types.ObservationSourceRef{
		Kind: types.ObservationSourceRuntimeArtifact, ArtifactID: "customer.systrace", ArtifactKind: "trace",
		Path: "/captures/customer.systrace", PayloadRef: "/results/customer.json", RawRef: "/results/customer.txt", QueryScopeID: "producer-query-a",
	}
	root := types.ObservationRecord{
		ID: "root", Origin: types.AnswerEvidenceOriginRuntimeArtifact,
		Producer: "trace_query", GroundingPolicy: types.ClaimGroundingHard, SourceRef: ref,
		Predicate: "root_cause_primary", ClaimKey: "root_cause_primary:CompThread_0-2955",
		Subject: "CompThread_0-2955", Object: "d_state_or_io_wait", Value: "36.757", Unit: "ms",
		RichNotes: []string{
			"rank=1", "tier=primary", "chain_relevance=on_chain", "effective_impact_ms=36.757",
			types.TraceNoteKeySelectedWindow + "=13762.791708..13763.024898",
		},
	}
	state := types.ObservationRecord{
		ID: "state", Origin: types.AnswerEvidenceOriginRuntimeArtifact,
		Producer: "trace_query", GroundingPolicy: types.ClaimGroundingHard, SourceRef: ref,
		Predicate: "target_window_states", ClaimKey: "target_window_states:CompThread_0-2955",
		Subject: "CompThread_0-2955", Object: "state_partition", Value: "233.190", Unit: "ms",
		RichNotes: []string{
			types.TraceNoteKeySelectedWindow + "=13762.791708..13763.024898",
			types.TraceNoteKeyRunning + "=74.915", types.TraceNoteKeyRunnable + "=1.536",
			types.TraceNoteKeySleep + "=118.586", types.TraceNoteKeyDState + "=36.757",
			types.TraceNoteKeyIOWait + "=0.000", types.TraceNoteKeyTotal + "=231.794",
		},
	}
	census := types.ObservationRecord{
		ID: "census", Origin: types.AnswerEvidenceOriginRuntimeArtifact,
		Producer: "trace_query", GroundingPolicy: types.ClaimGroundingHard, SourceRef: ref,
		Predicate: "blocked_reason_census", ClaimKey: "blocked_reason_census:CompThread_0-2955",
		Subject: "CompThread_0-2955", Object: "blocked_reason", Value: "12", ResultCount: &count,
		RichNotes: []string{
			types.TraceNoteKeySelectedWindow + "=13762.791708..13763.024898",
			types.TraceNoteKeyBlockedReasonCensus + "=dma_fence_default_w×12(Σ39.157ms)",
		},
	}
	ctx := answerDocCausalCeilingTestContext(false)
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{{
		ToolName: "trace_query", Success: true,
		TraceEvidenceAuthority: &types.TraceEvidenceAuthority{View: "root_cause_rank"},
		Observations:           []types.ObservationRecord{root, state, census},
	}}})
	prompt := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	if !strings.Contains(prompt, "blocked_reason_state_relation subject=`CompThread_0-2955`") ||
		!strings.Contains(prompt, "relation=`unjoined_distinct_observation_domains`") ||
		!strings.Contains(prompt, "count_or_delay_difference_interpretation=`forbidden`") {
		t.Fatalf("production Finalizer prompt lost the typed census/state relation:\n%s", prompt)
	}
	if strings.LastIndex(prompt, "blocked_reason_state_relation") < strings.LastIndex(prompt, "## Submission Checklist") {
		t.Fatalf("census/state relation must stay in the final typed decision boundary:\n%s", prompt)
	}
}

func TestFinalizerPromptCarriesCompleteWaitAndSupplyFoldRelationsAtProductionBoundary(t *testing.T) {
	const (
		subject = "CompThread_0-2955"
		start   = 13762.791708
		end     = 13763.024898
	)
	ref := types.ObservationSourceRef{
		Kind: types.ObservationSourceRuntimeArtifact, ArtifactID: "donghu.ftrace", ArtifactKind: "trace",
		Path: "/captures/donghu.ftrace", PayloadRef: "finalizer-complete-waits.json", RawRef: "finalizer-complete-waits.json",
	}
	root := types.ObservationRecord{
		ID: "root-running", Origin: types.AnswerEvidenceOriginRuntimeArtifact,
		Producer: "trace_query", GroundingPolicy: types.ClaimGroundingHard, SourceRef: ref,
		Span:      types.ObservationSpan{StartTs: start, EndTs: end, LineStart: 140, LineEnd: 26117},
		Predicate: "root_cause_primary", ClaimKey: "root_cause_primary:" + subject,
		Subject: subject, Object: "running", Value: "74.915", Unit: "ms",
		RichNotes: []string{
			"rank=1", "tier=primary", "chain_relevance=on_chain", "dominant_state=running",
			"cumulative_impact_ms=74.915", "effective_impact_ms=65.912",
			types.TraceNoteKeyFoldBasis + "=known=74.915ms,unknown=0.000ms",
			types.TraceNoteKeySupplyFoldDeficitMS + "=65.912",
			types.TraceNoteKeySupplyFoldIdealMS + "=9.003",
			types.TraceNoteKeySelectedWindow + "=13762.791708..13763.024898",
		},
	}
	state := types.ObservationRecord{
		ID: "state", Origin: types.AnswerEvidenceOriginRuntimeArtifact,
		Producer: "trace_query", GroundingPolicy: types.ClaimGroundingHard, SourceRef: ref,
		Predicate: "target_window_states", ClaimKey: "target_window_states:" + subject,
		Subject: subject, Object: "state_partition", Value: "233.190", Unit: "ms",
		RichNotes: []string{
			types.TraceNoteKeySelectedWindow + "=13762.791708..13763.024898",
			types.TraceNoteKeyRunning + "=74.915", types.TraceNoteKeyRunnable + "=1.536",
			types.TraceNoteKeySleep + "=118.586", types.TraceNoteKeyDState + "=36.757",
			types.TraceNoteKeyIOWait + "=0.000", types.TraceNoteKeyTotal + "=231.794",
		},
	}
	count := 3
	waitAggregate := types.ObservationRecord{
		ID: "trace_query:window#target_window_wait_occurrences", Origin: types.AnswerEvidenceOriginRuntimeArtifact,
		Producer: "trace_query", GroundingPolicy: types.ClaimGroundingHard, SourceRef: ref,
		Span: types.ObservationSpan{StartTs: start, EndTs: end}, Predicate: "target_window_wait_occurrences",
		Subject: subject, Object: "complete", Value: "3", ResultCount: &count,
		RichNotes: []string{"selected_window=13762.791708..13763.024898"},
	}
	records := []types.ObservationRecord{root, state, waitAggregate}
	for i := 1; i <= count; i++ {
		rowStart := start + float64(i)*0.002
		records = append(records, types.ObservationRecord{
			ID:     fmt.Sprintf("trace_query:window#target_window_wait_occurrence:%d", i),
			Origin: types.AnswerEvidenceOriginRuntimeArtifact, Producer: "trace_query",
			GroundingPolicy: types.ClaimGroundingHard, SourceRef: ref,
			Span:      types.ObservationSpan{StartTs: rowStart, EndTs: rowStart + 0.001},
			Predicate: "target_window_wait_occurrence", Subject: subject,
			Object: "state=d_sleep;iowait=0;caller=dma_fence_default_w", Value: "1.000", Unit: "ms",
			RichNotes: []string{"selected_window=13762.791708..13763.024898"},
		})
	}
	ctx := answerDocCausalCeilingTestContext(false)
	ctx.AnalysisIR.RequestModel.RuntimeTargets = []types.RuntimeTarget{{
		Kind: types.RuntimeTargetKindThread, PID: 2955, Thread: subject, Source: "user_explicit",
	}}
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{{
		ToolName: "trace_query", Success: true,
		TraceEvidenceAuthority: &types.TraceEvidenceAuthority{View: "root_cause_rank"},
		Observations:           records,
	}}})
	prompt := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	for _, want := range []string{
		"target_wait_enumeration_authority artifact=`donghu.ftrace`",
		"candidate_view_compaction_role=`does_not_downgrade_this_rowset`",
		"missing_occurrence_inference=`forbidden`",
		"supply_fold_value_authority artifact=`donghu.ftrace`",
		"low_frequency_supply_deficit=65.912ms",
		"ideal_equivalent_running=9.003ms",
		"occupancy_minus_effective_role=`not_a_supply_deficit_formula`",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("production Finalizer prompt lost %q:\n%s", want, prompt)
		}
	}
	for _, marker := range []string{"target_wait_enumeration_authority", "supply_fold_value_authority"} {
		if strings.LastIndex(prompt, marker) < strings.LastIndex(prompt, "## Submission Checklist") {
			t.Fatalf("%s must remain in the final typed decision boundary:\n%s", marker, prompt)
		}
	}
}

func TestTraceFinalSelectedWindowAuthorityKeepsPreviewOutsideTypedWindow(t *testing.T) {
	set := types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{
		{ArtifactLabel: "customer.systrace", WindowStartTs: 10, WindowEndTs: 10.1},
		{ArtifactLabel: "unbounded.systrace"},
	}}
	got := renderTraceFinalSelectedWindowAuthority(set, "absent")
	for _, want := range []string{
		"selected_window=`10.000000..10.100000`",
		"out_of_window_artifact_preview=`navigation_only_not_selected_window_evidence`",
		"cannot establish selected-window state, event order, duration, frame boundary, completion, or deadline",
		"unless a separate typed relation explicitly binds it into this projection",
		"No target-bound frame boundary, completion, or deadline is provided",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("selected-window final authority missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "unbounded.systrace") {
		t.Fatalf("a projection without a typed selected window must not mint a window boundary:\n%s", got)
	}
}

func TestTraceFinalAggregateScaleAuthorityRequiresTypedAbsoluteLevel(t *testing.T) {
	facts := []traceDecisionAggregateFact{
		{Kind: "supply_pressure", Signal: "cpu_pressure", Calibration: [][2]string{{"pressure_density", "5.26"}}},
		{Kind: "io_pressure", Signal: "io_pressure", Calibration: [][2]string{{"absolute_level", "high"}}},
	}
	got := renderTraceFinalAggregateScaleAuthority(facts)
	for _, want := range []string{
		"aggregate_absolute_level_authority=`not_provided`",
		"affected_signals=`cpu_pressure`",
		"does not by itself mean low/medium/high or serious/not-serious",
		"observed value/density; absolute level unavailable without calibration",
		"do not supply an absolute severity adjective",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("aggregate scale authority missing %q: %s", want, got)
		}
	}
	if strings.Contains(got, "io_pressure") {
		t.Fatalf("an aggregate with typed absolute_level must not be reported as uncalibrated: %s", got)
	}
	if got := renderTraceFinalAggregateScaleAuthority([]traceDecisionAggregateFact{{
		Kind: "io_pressure", Signal: "io_pressure", Calibration: [][2]string{{"absolute_level", "low"}},
	}}); got != "" {
		t.Fatalf("fully calibrated aggregate facts need no negative authority: %s", got)
	}
}

func TestTraceFinalCompactAuthorityLedgerSeparatesWakeupFromTypedBlockingAndDirectionFolds(t *testing.T) {
	target := "ui-100"
	inWindow := true
	projection := types.TraceCausalProjection{
		ArtifactLabel:      "customer.systrace",
		TargetStateAccount: &types.TraceCausalProjectionTargetStateAccount{Subject: target, TotalMS: 20},
		WakeupPath:         []string{"worker-200", target},
		RankedSeats: []types.TraceCausalProjectionNode{
			{EvidenceID: "rank-1", Subject: "worker-200", Rank: 1, EffectiveImpactMS: 8, FixDirection: "io_dependency", ChainRelevance: "on_chain", WithinRequestedWindow: &inWindow},
			{EvidenceID: "rank-2", Subject: "worker-201", Rank: 2, EffectiveImpactMS: 4, FixDirection: "io_dependency", ChainRelevance: "on_chain", WithinRequestedWindow: &inWindow},
			{EvidenceID: "rank-3", Subject: target, Rank: 3, EffectiveImpactMS: 3, FixDirection: "scheduling", ChainRelevance: "on_chain", BlockingKind: "lock_contention", BlockingPeer: "holder-300", WithinRequestedWindow: &inWindow},
		},
	}
	finalRankDomainCompleteFixture(&projection, target)
	got := renderTraceFinalCompactAuthorityLedger(types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}})
	for _, want := range []string{
		"target_direct_blocking_authority=`typed_waiter_holder`",
		"direct_blocking_decision=`established_by_typed_relation`",
		"waiter=`ui-100`",
		"holder=`holder-300`",
		"blocking_kind=`lock_contention`",
		"fix_direction=`io_dependency`; leader_rank=#1; leader_subject=`worker-200`; leader_effective_attribution=8.000ms",
		"fix_direction=`scheduling`; leader_rank=#3; leader_subject=`ui-100`; leader_effective_attribution=3.000ms",
		"direction_subtotal_authority=`not_provided_without_exact_fold`",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("compact authority ledger missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "worker-201") {
		t.Fatalf("same-direction non-leading seat must not be presented as a direction subtotal member:\n%s", got)
	}

	projection.RankedSeats[2].BlockingKind = ""
	projection.RankedSeats[2].BlockingPeer = ""
	got = renderTraceFinalCompactAuthorityLedger(types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}})
	if !strings.Contains(got, "target_direct_blocking_authority=`not_provided_by_projection`") ||
		!strings.Contains(got, "direct_blocking_decision=`not_established`") ||
		!strings.Contains(got, "this projection provides no typed waiter/holder relation for this target") ||
		!strings.Contains(got, "do not promote a wakeup peer, IRQ peer, kernel caller, adjacent row, or another thread's blocking interval") ||
		!strings.Contains(got, "wakeup_path_blocking_authority=`not_implied`") {
		t.Fatalf("wakeup path without typed blocking row must stay below blocker authority:\n%s", got)
	}
}

func TestTraceFinalDecisionLedgerPrefersRequestedWindowBoardAndCarriesPreWakeupPhase(t *testing.T) {
	start, end := 10.0, 10.1
	projection := types.TraceCausalProjection{
		ArtifactLabel: "customer.systrace",
		WindowStartTs: 10,
		WindowEndTs:   10.1,
		WindowScope: types.ResolveTraceQueryWindowScope(&types.RuntimeArtifactScopeProfile{
			RequestedScope: types.RuntimeArtifactScopeExplicitWindow,
			TimeStart:      &start, TimeEnd: &end, SourceQuote: "10..10.1",
		}, start, end),
		RankedSeats: []types.TraceCausalProjectionNode{
			{
				EvidenceID: "micro-io", Subject: "micro-worker", Rank: 1,
				EffectiveImpactMS: 2.202, FixDirection: "io_dependency",
				ChainRelevance:         "on_chain",
				RankQueryWindowStartTs: 10.02, RankQueryWindowEndTs: 10.07,
			},
			{
				EvidenceID: "full-io", Subject: "full-worker", Rank: 3,
				EffectiveImpactMS: 10.433, FixDirection: "io_dependency", ChainDepth: 2,
				ChainRelevance:         "on_chain",
				RankQueryWindowStartTs: 10, RankQueryWindowEndTs: 10.1,
			},
		},
	}
	finalRankDomainCompleteFixture(&projection, "target-100")
	got := renderTraceFinalCompactAuthorityLedger(types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}})
	for _, want := range []string{
		"leader_subject=`full-worker`",
		"leader_effective_attribution=10.433ms",
		"query_window=`10.000000..10.100000`",
		"window_role=`requested_scope_principal`",
		"impact_phase=`pre_wakeup_dependency`",
		"mechanism_ceiling=`on_chain_prewakeup_observation_candidate_only`",
		"target_wait_for_work_authority=`not_provided_by_this_seat`",
		"work_completion_dependency_authority=`not_provided_by_this_seat`",
		"direct_blocking_authority=`not_provided_by_this_seat`",
		"post_wakeup_delay_authority=`not_provided_by_this_seat`",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("requested-window compact leader missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "micro-worker") || strings.Contains(got, "2.202") {
		t.Fatalf("interior drilldown seat displaced requested-window direction authority:\n%s", got)
	}
}

func TestTraceFinalDecisionLedgerKeepsBlockedReasonCallerOnExactPartitionSeat(t *testing.T) {
	inWindow := true
	unproven := types.TraceCausalProjectionNode{
		EvidenceID: "unproven-seat", Subject: "worker-60555", Rank: 3,
		StateKind: "d_sleep", EffectiveImpactMS: 10.433, FixDirection: "io_dependency",
		ChainRelevance:               "on_chain",
		DStateCauseUnprovenRemainder: true, BlockedReasonWindowCount: 17,
		WithinRequestedWindow: &inWindow,
	}
	proved := types.TraceCausalProjectionNode{
		EvidenceID: "proved-seat", Subject: "worker-60555", Rank: 5,
		StateKind: "io_wait", EffectiveImpactMS: 7.386, FixDirection: "io_dependency",
		ChainRelevance:      "on_chain",
		BlockedReasonCaller: "fscache_page_wait_o", WithinRequestedWindow: &inWindow,
	}
	projection := types.TraceCausalProjection{
		ArtifactLabel: "customer.systrace", WindowStartTs: 10, WindowEndTs: 10.1,
		RankedSeats:   []types.TraceCausalProjectionNode{unproven, proved},
		OnChainCauses: []types.TraceCausalProjectionNode{unproven, proved},
	}
	finalRankDomainCompleteFixture(&projection, "target-100")
	got := renderTraceFinalCompactAuthorityLedger(types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}})
	for _, want := range []string{
		"leader_subject=`worker-60555`",
		"leader_effective_attribution=10.433ms",
		"row_identity=`unproven-seat`",
		"blocking_reason_authority=`not_provided_by_this_seat`",
		"blocked_reason_caller=`not_provided`",
		"sibling_caller_transfer=`forbidden`",
		"allowed_mechanism_scope=`measured_state_occupancy_with_unknown_blocking_reason`",
		"not_authorized_mechanisms=`sibling_caller,irq_or_storage_cause,resource_or_holder_identity,cross_row_delay`",
		"window_blocked_reason_records=17",
		"window_record_binding_to_this_seat=`not_provided`",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("partition-seat caller boundary missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "fscache_page_wait_o") {
		t.Fatalf("sibling caller leaked into the unproven direction leader:\n%s", got)
	}

	var relation strings.Builder
	traceDecisionWriteNodeBlockingReasonAuthority(&relation, proved)
	for _, want := range []string{
		"blocked_reason_caller=`fscache_page_wait_o`",
		"caller_scope=`this_seat_only`",
		"sibling_caller_transfer=`forbidden`",
		"holder_authority=`not_provided_by_caller`",
		"allowed_mechanism_scope=`kernel_reported_wait_callsite_for_this_seat`",
		"not_authorized_mechanisms=`sibling_or_cross_row_cause,holder_identity,resource_identity`",
	} {
		if !strings.Contains(relation.String(), want) {
			t.Fatalf("proved seat caller scope missing %q: %s", want, relation.String())
		}
	}
}

func TestTraceFinalSynthesisScopeCalibratesCandidateWithoutChangingPopulation(t *testing.T) {
	inWindow := true
	candidate := types.TraceCausalProjectionNode{
		EvidenceID: "candidate", Subject: "CookieMonsterCl-59843",
		TypeToken: "priority_inversion_candidate", StateKind: "runnable",
		Rank: 1, EffectiveImpactMS: 23.994, FixDirection: "lock_priority",
		ChainDepth: 1, ChainRelevance: "on_chain", WithinRequestedWindow: &inWindow,
	}
	projection := types.TraceCausalProjection{
		WindowStartTs: 10, WindowEndTs: 10.1,
		RankedSeats:   []types.TraceCausalProjectionNode{candidate},
		OnChainCauses: []types.TraceCausalProjectionNode{candidate},
		AdjacentCauses: []types.TraceCausalProjectionNode{{
			EvidenceID: "adjacent", Subject: "background-7", Rank: 2,
			EffectiveImpactMS: 99, ChainRelevance: "adjacent", WithinRequestedWindow: &inWindow,
		}},
	}
	got := renderTraceFinalSynthesisScope(types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}}, "absent")
	for _, want := range []string{
		"principal_root_cause_population=`typed_on_chain_only`",
		"adjacent_and_background_role=`supporting_context_and_additional_investigation_only`",
		"candidate_subject=`CookieMonsterCl-59843`; effective_attribution=23.994ms",
		"claim_envelope=`measured_lower_priority_dependency_supply_candidate`",
		"allowed_mechanism_scope=`measured_dependency_scheduler_supply_before_downstream_wakeup`",
		"not_authorized_mechanisms=`priority_inversion_occurrence,post_wakeup_delay,lock_or_holder_waiter,synchronous_blocking`",
		"this seat does not establish a synchronous blocker, a lock or resource holder, or a holder/waiter relation",
		"priority_candidate_scope=`dependency_scheduler_supply_before_downstream_wakeup`",
		"post_wakeup_preemption_authority=`not_provided_by_this_seat`",
		"Frame attribution is limited to selected-window observations",
		"Out-of-window markers are navigation only",
		"no target-bound frame boundary, completion, or deadline is provided",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("final synthesis scope missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "background-7") || strings.Contains(got, "99.000") || strings.Contains(got, "lock_priority") {
		t.Fatalf("adjacent seat or uncalibrated registry direction leaked into final scope:\n%s", got)
	}
	for _, forbidden := range []string{"synchronous_blocker_authority=", "holder_waiter_authority="} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("final synthesis scope leaked retired model-facing authority key %q:\n%s", forbidden, got)
		}
	}
}

func TestTraceFinalPrincipalRankPopulationSeparatesSelectedWindowOrdinalsFromContext(t *testing.T) {
	inWindow := true
	principal := types.TraceCausalProjectionNode{
		EvidenceID: "principal", Subject: "worker-1", TypeToken: "priority_inversion_candidate",
		Rank: 1, EffectiveImpactMS: 8.3, ChainRelevance: "on_chain", WithinRequestedWindow: &inWindow,
		RankQueryWindowStartTs: 1, RankQueryWindowEndTs: 1.010,
	}
	expanded := types.TraceCausalProjectionNode{
		EvidenceID: "expanded", Subject: "app-100", TypeToken: "runnable_wait",
		Rank: 2, EffectiveImpactMS: 0.020, ChainRelevance: "on_chain", WithinRequestedWindow: &inWindow,
		RankQueryWindowStartTs: 1, RankQueryWindowEndTs: 1.011,
	}
	projection := types.TraceCausalProjection{
		ArtifactLabel: "customer.systrace", WindowStartTs: 1, WindowEndTs: 1.010,
		TargetStateAccount: &types.TraceCausalProjectionTargetStateAccount{
			Subject: "app-100", WindowStartTs: 1, WindowEndTs: 1.010, TotalMS: 10,
		},
		RankedSeats: []types.TraceCausalProjectionNode{expanded, principal},
	}

	got := renderTraceFinalPrincipalRankPopulation(types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}}, "zh-CN")
	for _, want := range []string{
		"selected_window_reader_rank_roster artifact=`customer.systrace`; selected_window=`1.000000..1.010000`",
		"ranked_row_count=`1`; emitted_row_count=`1`; ranked_rows_complete=`true`; displayed_ordinals=`#1`",
		"reader_rank=`#1`; subject=`worker-1`; reader_cause_label=\"优先级反转候选\"; effective_attribution=8.300ms",
		"unranked_context_row subject=`app-100`; effective_attribution=0.020ms",
		"selected_window_role=`supporting_context_only`; selected_window_ordinal_permission=`forbidden`",
		"row_query_window=`1.000000..1.011000`",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("selected-window rank population missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "reader_rank=`#2`") || strings.Contains(got, "cause_kind=`") {
		t.Fatalf("different-window rank row leaked into the selected-window ordinal roster:\n%s", got)
	}
}

func TestTraceFinalPrincipalRankPopulationRequiresTypedPrincipalWindowAuthority(t *testing.T) {
	projection := types.TraceCausalProjection{
		ArtifactLabel: "multi-board.systrace", WindowStartTs: 1, WindowEndTs: 1.010,
		RankedSeats: []types.TraceCausalProjectionNode{{
			EvidenceID: "other-window", Subject: "worker", Rank: 1, EffectiveImpactMS: 2,
			ChainRelevance: "on_chain", RankQueryWindowStartTs: 1, RankQueryWindowEndTs: 1.011,
		}},
	}
	if got := renderTraceFinalPrincipalRankPopulation(types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}}, "en"); got != "" {
		t.Fatalf("an uncorroborated multi-board display ruler must not mint selected-window ordinal authority:\n%s", got)
	}
}

func TestTraceFinalLeaderMechanismCeilingIsSalientWithoutTypedTargetBlocker(t *testing.T) {
	inWindow := true
	leader := types.TraceCausalProjectionNode{
		EvidenceID: "pre-wakeup-leader", Subject: "worker-200", Rank: 1,
		EffectiveImpactMS: 4.6, ImpactMS: 4.6, StateKind: "running",
		FixDirection: "self_workload", ChainDepth: 1, ChainRelevance: "on_chain",
		WithinRequestedWindow: &inWindow,
	}
	projection := types.TraceCausalProjection{
		ArtifactLabel:      "customer.systrace",
		TargetStateAccount: &types.TraceCausalProjectionTargetStateAccount{Subject: "app-100", TotalMS: 7},
		RankedSeats:        []types.TraceCausalProjectionNode{leader},
		OnChainCauses:      []types.TraceCausalProjectionNode{leader},
	}
	got := renderTraceFinalSynthesisScope(types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}}, "absent")
	for _, want := range []string{
		"final_answer_mechanism_scope artifact=`customer.systrace`",
		"subject=`worker-200`; target=`app-100`",
		"only as an on-chain dependency observation overlapping the interval before the target wakeup",
		"That surface alone does not establish a target wait, completion dependency, or direct blocking of the target",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("final leader mechanism ceiling missing %q:\n%s", want, got)
		}
	}
}

func TestTraceFinalLeaderMechanismCeilingYieldsToTypedTargetBlocker(t *testing.T) {
	inWindow := true
	leader := types.TraceCausalProjectionNode{
		EvidenceID: "pre-wakeup-leader", Subject: "worker-200", Rank: 1,
		EffectiveImpactMS: 4.6, ImpactMS: 4.6, StateKind: "running",
		FixDirection: "self_workload", ChainDepth: 1, ChainRelevance: "on_chain",
		WithinRequestedWindow: &inWindow,
	}
	blocker := types.TraceCausalProjectionNode{
		EvidenceID: "typed-blocker", Subject: "app-100", BlockingKind: "monitor_contention",
		BlockingPeer: "holder-300", WithinRequestedWindow: &inWindow,
	}
	projection := types.TraceCausalProjection{
		ArtifactLabel:      "customer.systrace",
		TargetStateAccount: &types.TraceCausalProjectionTargetStateAccount{Subject: "app-100", TotalMS: 7},
		RankedSeats:        []types.TraceCausalProjectionNode{leader, blocker},
		OnChainCauses:      []types.TraceCausalProjectionNode{leader, blocker},
	}
	got := renderTraceFinalSynthesisScope(types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}}, "absent")
	if strings.Contains(got, "final_answer_mechanism_scope") {
		t.Fatalf("negative mechanism ceiling must yield to exact typed target blocker:\n%s", got)
	}
}

func TestTraceFinalDecisionLedgerDirectionLeaderPrefersPublishedOnChainMaximumOverAdjacentRank(t *testing.T) {
	chain := types.TraceCausalProjectionNode{
		EvidenceID: "full-chain-io", Subject: "chain-worker", Rank: 3,
		EffectiveImpactMS: 10.433, FixDirection: "io_dependency", ChainRelevance: "on_chain",
		RankQueryWindowStartTs: 10, RankQueryWindowEndTs: 10.1,
	}
	adjacent := types.TraceCausalProjectionNode{
		EvidenceID: "adjacent-io", Subject: "adjacent-worker", Rank: 1,
		EffectiveImpactMS: 0.171, FixDirection: "io_dependency", ChainRelevance: "adjacent",
		RankQueryWindowStartTs: 10, RankQueryWindowEndTs: 10.1,
	}
	projection := types.TraceCausalProjection{
		ArtifactLabel: "customer.systrace", WindowStartTs: 10, WindowEndTs: 10.1,
		RankedSeats:    []types.TraceCausalProjectionNode{adjacent, chain},
		OnChainCauses:  []types.TraceCausalProjectionNode{chain},
		AdjacentCauses: []types.TraceCausalProjectionNode{adjacent},
	}
	finalRankDomainCompleteFixture(&projection, "target-100")
	got := renderTraceFinalCompactAuthorityLedger(types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}})
	for _, want := range []string{
		"leader_rank=#3", "leader_subject=`chain-worker`", "leader_effective_attribution=10.433ms",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("published on-chain direction maximum missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "adjacent-worker") || strings.Contains(got, "0.171") {
		t.Fatalf("adjacent local rank displaced the published on-chain direction leader:\n%s", got)
	}
}

func TestTraceFinalTargetBlockingRelationsRespectsHolderSubjectRole(t *testing.T) {
	target := "ui-100"
	projection := types.TraceCausalProjection{OnChainCauses: []types.TraceCausalProjectionNode{
		{
			EvidenceID:              "holder-row",
			Subject:                 "holder-400",
			BlockingKind:            "monitor_contention",
			BlockingPeer:            target,
			BlockingSubjectIsHolder: true,
		},
		{
			EvidenceID:              "other-holder-row",
			Subject:                 "holder-500",
			BlockingKind:            "monitor_contention",
			BlockingPeer:            "other-waiter",
			BlockingSubjectIsHolder: true,
		},
	}}
	relations := traceFinalTargetBlockingRelations(projection, target)
	if len(relations) != 1 {
		t.Fatalf("target should bind only its exact typed holder row: %+v", relations)
	}
	if relations[0].waiter != target || relations[0].holder != "holder-400" || relations[0].kind != "monitor_contention" {
		t.Fatalf("holder-subject relation reversed or widened: %+v", relations[0])
	}
}

func TestTypedTraceProjectionDoesNotReplayUnboundExplorerAggregateAsFact(t *testing.T) {
	ctx := answerDocCausalCeilingTestContext(true)
	ctx.Mutable.SetInvestigationAggregateFacts([]types.AnswerAggregateFact{{
		Kind:  types.AnswerAggregateGroupedCount,
		Label: "explorer-composed-root-ranking",
		Value: "4",
		Role:  types.AnswerAggregateRolePrincipalAnswer,
		Dimensions: []types.AnswerAggregateDimension{{
			Name: "origin", Value: "runtime_artifact",
		}},
		Members: []string{"model-derived subtotal"},
	}})
	ctx.Mutable.RetainInvestigationAggregateFacts()
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{{
		ToolName: "trace_query",
		Success:  true,
		TraceEvidenceAuthority: &types.TraceEvidenceAuthority{
			View: "frame_root_cause_bundle", FrameEvidenceStatus: "absent", CausalConclusion: "unproven",
		},
		Observations: []types.ObservationRecord{{
			ID:              "typed-seat",
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRolePrincipalAnswer,
			GroundingPolicy: types.ClaimGroundingHard,
			SourceRef: types.ObservationSourceRef{
				Kind: types.ObservationSourceRuntimeArtifact, ArtifactID: "customer.systrace", ArtifactKind: "trace",
			},
			Span:      types.ObservationSpan{StartTs: 10, EndTs: 10.020, LineStart: 1, LineEnd: 2},
			ClaimKey:  "root_cause_primary:worker-200",
			Predicate: "root_cause_primary",
			Subject:   "worker-200",
			Object:    "runnable",
			Value:     "7.000",
			Unit:      "ms",
			RichNotes: []string{"rank=1", "tier=primary", "chain_relevance=on_chain", "impact_ms=7.000", "effective_impact_ms=6.000", "fix_direction=scheduling_priority", "selected_window=10.000000..10.020000"},
		}},
	}}})

	prompt := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	if !strings.Contains(prompt, "## Final Trace Decision Boundary") {
		t.Fatalf("typed trace decision authority disappeared:\n%s", prompt)
	}
	for _, forbidden := range []string{"explorer-composed-root-ranking", "model-derived subtotal", "aggregate_facts[0]#runtime_artifact"} {
		if strings.Contains(prompt, forbidden) {
			t.Fatalf("unbound explorer aggregate leaked into factual finalizer handoff via %q:\n%s", forbidden, prompt)
		}
	}
	if got := ctx.Mutable.StableInvestigationAggregateFacts(); len(got) != 1 {
		t.Fatalf("raw model aggregate must remain available for audit, got %+v", got)
	}
}
