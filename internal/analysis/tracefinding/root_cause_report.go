package tracefinding

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/hanchaoqun/codrax/internal/tracefence"
	"github.com/hanchaoqun/codrax/internal/types"
)

// BindRootCauseReportSelection turns a model-owned ordered candidate-id
// selection into the public root-cause sidecar. All semantic fields and
// magnitudes come from the frozen typed contract; model prose is not an
// authority input.
func BindRootCauseReportSelection(in *types.TraceRootCauseReportV2, contract *types.TraceFindingContract) (*types.TraceRootCauseReportV2, error) {
	report, _, err := BindRootCauseReportSelectionWithAdvisories(in, contract)
	return report, err
}

// RootCauseSelectionAdvisoryKind is the closed set of things the binder can
// say about one submitted item WITHOUT rejecting the selection. The kind is
// the precise signal the tool layer switches on (§40.44 G-emit-faces fold-in
// #2): only a part that was NOT honoured may be disclosed as an
// OptionalCarrierOutcome (part_dropped + resend hint); a note describes a
// part that was kept as written and is soft guidance only — it must never be
// minted as a drop, because that status would be false and invite a
// needless patch round.
type RootCauseSelectionAdvisoryKind string

const (
	// RootCauseAdvisoryPartDropped: the item's description was dropped from
	// the bound report (internal reference / over the cap); the typed
	// selection itself stands.
	RootCauseAdvisoryPartDropped RootCauseSelectionAdvisoryKind = "part_dropped"
	// RootCauseAdvisoryNote: nothing was dropped; the description is published
	// as written and the note restates the typed caliber beside it.
	RootCauseAdvisoryNote RootCauseSelectionAdvisoryKind = "note"
)

// RootCauseSelectionAdvisory is one binder advisory: Kind decides the
// disclosure lane, Field names the item (`root_causes[i]`), Reason is the
// binder's own precise wording.
type RootCauseSelectionAdvisory struct {
	Kind   RootCauseSelectionAdvisoryKind
	Field  string
	Reason string
}

// Dropped reports whether the advisory describes a part that was NOT
// honoured (the only kind an OptionalCarrierOutcome may be minted from).
func (a RootCauseSelectionAdvisory) Dropped() bool {
	return a.Kind == RootCauseAdvisoryPartDropped
}

// BindRootCauseReportSelectionWithAdvisories is the binder with the
// SIDECAR-NARR-1 disclosure lane: a description that cites an internal
// reference or exceeds the cap is dropped from its item (the typed selection
// stands) and the reason is returned — typed as RootCauseAdvisoryPartDropped —
// so the tool result can tell the model what to repair instead of silently
// losing the whole selector. A kept description may additionally carry a
// RootCauseAdvisoryNote (caliber restatement); the two kinds never share a
// disclosure lane.
func BindRootCauseReportSelectionWithAdvisories(in *types.TraceRootCauseReportV2, contract *types.TraceFindingContract) (*types.TraceRootCauseReportV2, []RootCauseSelectionAdvisory, error) {
	var advisories []RootCauseSelectionAdvisory
	if in == nil {
		return nil, nil, nil
	}
	if contract == nil || !contract.RootCauseReportEnabled {
		return nil, nil, fmt.Errorf("trace_root_causes is not enabled for this request")
	}
	if in.SchemaVersion != types.TraceRootCauseReportSchemaVersion {
		return nil, nil, fmt.Errorf("trace_root_causes schema_version=%d, want %d", in.SchemaVersion, types.TraceRootCauseReportSchemaVersion)
	}
	byID := make(map[string]types.TraceFindingCandidateV1, len(contract.Candidates))
	rosterIDs := make([]string, 0, len(contract.Candidates))
	for _, candidate := range contract.Candidates {
		rosterIDs = append(rosterIDs, candidate.Decision.CandidateID)
		if _, ok := boundRootCauseItem(candidate); ok {
			byID[candidate.Decision.CandidateID] = candidate
		}
	}
	bound := &types.TraceRootCauseReportV2{
		SchemaVersion: types.TraceRootCauseReportSchemaVersion,
		RootCauses:    make([]*types.TraceRootCauseItemV2, 0, len(in.RootCauses)),
	}
	seen := make(map[string]bool, len(in.RootCauses))
	for index, selection := range in.RootCauses {
		if selection == nil {
			return nil, nil, fmt.Errorf("trace_root_causes.root_causes[%d] is null", index)
		}
		candidateID := strings.TrimSpace(selection.CandidateID)
		if candidateID == "" {
			return nil, nil, fmt.Errorf("trace_root_causes.root_causes[%d].candidate_id is required", index)
		}
		if seen[candidateID] {
			return nil, nil, fmt.Errorf("trace_root_causes.root_causes[%d].candidate_id %q duplicates an earlier selection", index, candidateID)
		}
		candidate, ok := byID[candidateID]
		if !ok {
			return nil, nil, fmt.Errorf("trace_root_causes.root_causes[%d].candidate_id %q is outside the selectable typed on-chain roster", index, candidateID)
		}
		item, ok := boundRootCauseItem(candidate)
		if !ok {
			return nil, nil, fmt.Errorf("trace_root_causes.root_causes[%d].candidate_id %q is not representable in the public report", index, candidateID)
		}
		// SIDECAR-NARR-1: the model's plain-language account rides beside the
		// typed facts. It is advisory, so a description that cites an internal
		// reference (checked against the WHOLE roster's ids) is dropped from
		// this item and disclosed; the typed selection is never lost for it.
		field := fmt.Sprintf("root_causes[%d]", index)
		description, derr := types.ValidateTraceRootCauseDescription(selection.Description, rosterIDs, field)
		if derr != nil {
			advisories = append(advisories, RootCauseSelectionAdvisory{
				Kind: RootCauseAdvisoryPartDropped, Field: field,
				Reason: fmt.Sprintf("description for %s dropped: %v", field, derr),
			})
			description = ""
		}
		// V1-1 (§40.25 / §40.48 fold-in): the caliber discipline on the
		// description is TEACHING (TraceRootCauseDescriptionTeaching) — a
		// ruler word in free prose is a noisy signal (it cannot tell 「不是有效
		// 归因」 from a claim), so it drives at most this non-dropping NOTE:
		// the description is published as written, and the tool layer renders
		// the note as plain guidance, never as a part_dropped outcome.
		if note := rootCauseDescriptionCaliberNote(description, item.ImpactCaliber, field); note != "" {
			advisories = append(advisories, RootCauseSelectionAdvisory{Kind: RootCauseAdvisoryNote, Field: field, Reason: note})
		}
		if item.CausalQualifier == types.TraceCausalQualifierFrameUnproven && tracefence.PositiveFrameCausalAssertion(description) {
			// The public description must agree with the typed causal ceiling.
			// Its measured work and original evidence stay on the same item.
			description = types.TraceCausalQualifierFrameUnprovenSuffixZH
		}
		if item.Category == types.TraceRootCauseLockContention && tracefence.PositiveLockHolderAssertion(description) {
			// A lock contention seat identifies a resource and measures its
			// wait. The sidecar seat carries no lock-holder identity witness.
			description = "锁持有者身份未证实"
		}
		item.Description = description
		seen[candidateID] = true
		bound.RootCauses = append(bound.RootCauses, item)
	}
	report, err := types.NormalizeAndValidateTraceRootCauseReport(bound)
	if err != nil {
		return nil, advisories, err
	}
	// Candidate identity owns selection uniqueness, but remains private to the
	// binding transaction. The public v2 sidecar keeps its existing wire shape.
	for _, item := range report.RootCauses {
		item.CandidateID = ""
	}
	return report, advisories, nil
}

// rootCauseDescriptionCaliberNote returns an ADVISORY (never a drop) when a
// window-projection item's description mentions the effective-attribution
// ruler word (either Table ③e face). The mention may be a denial (「尚未发布
// 有效归因」) or a claim; a substring cannot tell them apart, so the note only
// restates the typed caliber beside the published description. The
// disclosure suffix the evidence sentence itself wears is not a mention.
func rootCauseDescriptionCaliberNote(description, caliber, field string) string {
	if description == "" || caliber != types.TraceImpactCaliberWindowProjection {
		return ""
	}
	_, suffix, _ := tracefence.SidecarImpactCaliberPhrase(caliber)
	stripped := description
	if suffix != "" {
		stripped = strings.ReplaceAll(stripped, suffix, "")
	}
	for _, zh := range []bool{true, false} {
		word, ok := tracefence.ImpactCaliberWord(types.TraceImpactCaliberEffectiveAttribution, zh)
		if ok && strings.Contains(stripped, word) {
			return fmt.Sprintf("description for %s kept as written; it mentions %q on a %s seat — the number is a raw window projection whose effective attribution was never published, and the typed evidence sentence beside it says so", field, word, caliber)
		}
	}
	return ""
}

// SelectableRootCauseCandidates returns only exact typed on-chain candidates
// whose duration and category can be represented without guessing.
func SelectableRootCauseCandidates(contract *types.TraceFindingContract) []types.TraceFindingCandidateV1 {
	if contract == nil {
		return nil
	}
	out := make([]types.TraceFindingCandidateV1, 0, len(contract.Candidates))
	for _, candidate := range contract.Candidates {
		if _, ok := boundRootCauseItem(candidate); ok {
			out = append(out, candidate)
		}
	}
	return out
}

func boundRootCauseItem(candidate types.TraceFindingCandidateV1) (*types.TraceRootCauseItemV2, bool) {
	decision := candidate.Decision
	if !candidate.PrimaryEligible || strings.TrimSpace(decision.CandidateID) == "" || decision.Magnitude == nil || decision.Magnitude.Value <= 0 {
		return nil, false
	}
	// impact_seconds is wall-clock. Count, score, and cross-thread CPU-ms
	// candidates stay available to the long answer but cannot be re-labeled as
	// elapsed seconds in this sidecar.
	if !strings.EqualFold(strings.TrimSpace(decision.Magnitude.Unit), "ms") ||
		!strings.EqualFold(strings.TrimSpace(decision.Magnitude.Additivity), "wall_clock_per_thread") {
		return nil, false
	}
	category, ok := rootCauseCategory(decision)
	if !ok {
		return nil, false
	}
	impactSeconds := decision.Magnitude.Value / 1000
	// SIDECAR-Q1 (§40.28 ②): both public qualifiers are bound from the frozen
	// typed contract — caliber from the magnitude, causality from the seat-level
	// index — and are ALWAYS explicit on the wire.
	caliber := strings.TrimSpace(decision.Magnitude.Caliber)
	if !types.ValidTraceImpactCaliber(caliber) {
		return nil, false
	}
	// Both fields are closed-set and REQUIRED on the candidate: a candidate
	// that reaches the binder without an explicit qualifier is dropped, never
	// published as an affirmative "proven" claim minted from a missing field
	// (fail-closed, symmetric with the caliber arm above).
	qualifier := strings.TrimSpace(decision.CausalQualifier)
	if !types.ValidTraceCausalQualifier(qualifier) {
		return nil, false
	}
	item := &types.TraceRootCauseItemV2{
		CandidateID:        strings.TrimSpace(decision.CandidateID),
		Category:           category,
		ArtifactLabel:      strings.TrimSpace(decision.ArtifactLabel),
		ImpactSeconds:      &impactSeconds,
		ImpactCaliber:      caliber,
		CausalQualifier:    qualifier,
		MechanismQualifier: decision.MechanismQualifier,
		ImpactBreakdown:    rootCauseImpactBreakdown(decision),
		Evidence:           boundRootCauseEvidence(decision),
	}
	if facts := decision.EvidenceFacts; facts != nil && facts.WindowScope != nil {
		scope := *facts.WindowScope
		item.WindowScope = &scope
	}
	if facts := decision.EvidenceFacts; facts != nil {
		item.SubjectScope = types.CloneTraceRankSubjectScope(facts.SubjectScope)
	}
	switch category {
	case types.TraceRootCauseGCLongPause, types.TraceRootCauseComputeSupplyShortage:
		// These categories permit an unnamed scope, but retain a supplied
		// subject instead of leaving multiple named causes indistinguishable.
		item.ThreadName = strings.TrimSpace(decision.SubjectName)
	case types.TraceRootCauseIOBlocking,
		types.TraceRootCauseSynchronousBinder,
		types.TraceRootCausePriorityInversion,
		types.TraceRootCauseCPUSchedulingDelay,
		types.TraceRootCauseJITCompilation,
		types.TraceRootCauseShaderCompilation,
		types.TraceRootCauseSleepBlocking:
		item.ThreadName = strings.TrimSpace(decision.SubjectName)
		if item.ThreadName == "" {
			return nil, false
		}
	case types.TraceRootCauseLockContention:
		item.ResourceName = strings.TrimSpace(decision.ResourceName)
		if item.ResourceName == "" {
			return nil, false
		}
	case types.TraceRootCausePhaseHighLoad:
		item.PhaseName = firstNonEmpty(decision.PhaseName, decision.ResourceName, decision.Token.Token)
		if item.PhaseName == "" {
			return nil, false
		}
	}
	if types.TraceMeasuredMarkerWaitMechanism(decision.Token.Token) || decision.Token.Token == types.TraceMeasuredJITCompile {
		item.PhaseName = firstNonEmpty(decision.PhaseName, types.TraceSemanticWorkLabel(decision.Token.Token, false))
	}
	return item, true
}

func rootCauseCategory(decision types.TraceCauseDecision) (types.TraceRootCauseCategory, bool) {
	token := strings.ToLower(strings.TrimSpace(decision.Token.Token))
	if rootCauseUsesRunningSupplyDeficit(decision) {
		return types.TraceRootCauseComputeSupplyShortage, true
	}
	if types.TraceRootCauseTypeIsPriorityInversion(token) {
		return types.TraceRootCausePriorityInversion, true
	}
	switch token {
	case "d_state_or_io_wait", "fragmented_d_state_or_io_wait":
		// The combined family does not establish that all its waiting is IO.
		// Keep the existing broad thread-blocking category unless the typed
		// split proves a pure IO amount; never relabel non-IO D as IO. A
		// merged row's split that covers only some of its members proves
		// nothing about the rest of the row.
		if decision.Magnitude != nil && decision.Magnitude.Components != nil {
			parts := decision.Magnitude.Components
			if !parts.DStateRefinedNonIO && parts.DStateMS == 0 && parts.IOWaitMS > 0 && parts.StateSplitBasis == "" {
				return types.TraceRootCauseIOBlocking, true
			}
		}
		return types.TraceRootCauseSleepBlocking, true
	case "binder_wait":
		return types.TraceRootCauseSynchronousBinder, true
	case types.TraceDatabaseCommit:
		return types.TraceRootCausePhaseHighLoad, true
	case "jit_compile", types.TraceMeasuredJITCompile:
		return types.TraceRootCauseJITCompilation, true
	case "shader_compile":
		if decision.SpanSubcategory == "shader_cache_hit" {
			return types.TraceRootCausePhaseHighLoad, true
		}
		return types.TraceRootCauseShaderCompilation, true
	case "gc_pause":
		return types.TraceRootCauseGCLongPause, true
	}
	switch strings.ToLower(strings.TrimSpace(decision.Token.Lane)) {
	case "scheduling_demand":
		return types.TraceRootCauseCPUSchedulingDelay, true
	case "compute_delivery":
		return types.TraceRootCauseComputeSupplyShortage, true
	case "wakeup_chain":
		return types.TraceRootCauseSleepBlocking, true
	case "io_blocking":
		return types.TraceRootCauseIOBlocking, true
	case "lock_contention":
		return types.TraceRootCauseLockContention, true
	case "cpu_work":
		return types.TraceRootCausePhaseHighLoad, true
	default:
		return "", false
	}
}

func rootCauseUsesRunningSupplyDeficit(decision types.TraceCauseDecision) bool {
	// For these exact producer families, published effective attribution is
	// the supply deficit (RootCauseRankItemEffectiveImpactMs), not RunningMs.
	// A fold beside a raw window projection or a semantic JIT/GC row is NOT
	// permission to relabel that row. Do not alter the registry lane or value.
	switch decision.Token.Token {
	case "running", "fragmented_running":
		return decision.Magnitude != nil && decision.Magnitude.Caliber == types.TraceImpactCaliberEffectiveAttribution &&
			decision.Magnitude.Components != nil && decision.Magnitude.Components.SupplyFoldComputed
	default:
		return false
	}
}

// RootCauseValueDescription is shared by the selector context and public
// evidence so the model is told the same precise value meaning we publish.
// It does not select/rank causes or rewrite the answer document.
func RootCauseValueDescription(decision types.TraceCauseDecision) string {
	return RootCauseValueDescriptionForLanguage(decision, "zh")
}

// RootCauseValueDescriptionForLanguage localizes the same typed value ruler.
// The legacy entry point deliberately keeps its original Chinese bytes for
// selector/sidecar consumers. Language changes neither the value nor its
// composition validation; non-Chinese reader cards use the English lexicon.
func RootCauseValueDescriptionForLanguage(decision types.TraceCauseDecision, language string) string {
	if decision.Magnitude == nil {
		return ""
	}
	zh := strings.HasPrefix(strings.ToLower(strings.TrimSpace(language)), "zh")
	if decision.MechanismQualifier == types.TraceMechanismSameCPURunnableOverlapCandidate {
		if zh {
			return "同核就绪与低优先级运行的实测相交量，不是全部就绪时间，不能据此认定锁阻塞"
		}
		return "measured same-CPU overlap of the ready thread and lower-priority running work, not the full ready wait or proof of lock blocking"
	}
	if decision.MechanismQualifier == types.TraceMechanismLowerPriorityDependencyCandidate {
		description := "低优先级依赖方的调度/算力供给候选，未证明反转已发生或存在锁阻塞"
		if !zh {
			description = "lower-priority dependency scheduling/compute-supply candidate; an actual inversion or lock blocking is not proved"
		}
		if split := rootCauseImpactBreakdown(decision); split != nil {
			if zh {
				description += fmt.Sprintf("；组成：就绪等待全额 %.3f ms + 运行供给折算缺口 %.3f ms", split.RunnableSeconds*1000, split.RunningDeficitSeconds*1000)
			} else {
				description += fmt.Sprintf("; composition: runnable wait counted in full %.3f ms + folded running-supply deficit %.3f ms", split.RunnableSeconds*1000, split.RunningDeficitSeconds*1000)
			}
			switch split.CapabilitySource {
			case "default_table":
				if zh {
					description += "（运行缺口按默认算力比估算）"
				} else {
					description += " (running deficit estimated using default capability ratios)"
				}
			case "freq_only":
				if zh {
					description += "（运行缺口仅按频率比折算）"
				} else {
					description += " (running deficit folded using frequency ratios only)"
				}
			case "evidence_table":
				if zh {
					description += "（运行缺口采用证据支持的算力比）"
				} else {
					description += " (running deficit uses evidence-supported capability ratios)"
				}
			}
		} else if amount := rootCauseNonGatedValueDescription(decision, zh); amount != "" {
			// A node may carry the candidacy flag alongside another measured
			// state family. Keep that family's original supply/D-I/O ruler.
			if zh {
				description += "；" + amount
			} else {
				description += "; " + amount
			}
		}
		return description
	}
	return rootCauseNonGatedValueDescription(decision, zh)
}

func rootCauseNonGatedValueDescription(decision types.TraceCauseDecision, zh bool) string {
	switch decision.Token.Token {
	case types.TraceARTAppImageUpdateCPU:
		if zh {
			return "被分析线程在完整 AppImage:Updating 点位内的实测 Running 并集"
		}
		return "measured union of the analyzed thread's Running intervals inside complete AppImage:Updating spans"
	case types.TraceImageDecode:
		if zh {
			return "完整图片解码点位内的实测 Running 并集"
		}
		return "measured Running union within complete image decoding spans"
	case types.TraceJSONParse:
		if zh {
			return "完整 JSON 解析点位内的实测排他 Running，扣除子调用"
		}
		return "measured exclusive Running within complete JSON parsing spans, excluding child calls"
	case types.TraceStorageSync:
		if zh {
			return "文件持久化区间内同一线程的实测 Sleep、D 和 I/O 等待并集"
		}
		return "measured union of thread Sleep, D-state and I/O wait within confirmed storage synchronization intervals"
	case types.TraceFFRTExecutorCPU:
		if zh {
			return "完整 FFRT 执行点位内的实测 Running 并集；任务就绪、完成及帧依赖需单独取证"
		}
		return "measured Running union within complete FFRT execution spans; task readiness, completion and frame dependency require separate evidence"
	case types.TraceMeasuredJITCompile:
		if zh {
			return "完整 ART 或 Ark JIT 编译点位内的实测排他 Running，扣除子调用"
		}
		return "measured exclusive Running within complete ART or Ark JIT execution markers, excluding child calls"
	case types.TraceMeasuredTextureUpload:
		if zh {
			return "纹理上传点位内的 CPU 侧实测排他 Running，GPU 执行需独立证据"
		}
		return "measured CPU-side exclusive Running within texture upload calls. GPU execution requires separate evidence"
	case types.TraceRuntimePause:
		if zh {
			return "运行时暂停点位内实测 Sleep、D 状态和 I/O 等待并集"
		}
		return "union of measured Sleep, D-state and I/O wait within runtime pause calls"
	case types.TraceGCCompletionWait:
		if zh {
			return "完整 GC 完成等待点位内的实测线程等待并集；GC 执行者和触发原因需单独取证"
		}
		return "union of measured waits within complete GC completion wait calls; collector identity and trigger require separate evidence"
	case types.TraceMemoryPageFaultDuration, types.TraceMemoryDirectReclaim:
		if zh {
			return "完整内存处理点位内的实测排他 Running，扣除子调用"
		}
		return "measured exclusive Running within complete memory handling calls, excluding child calls"
	case types.TraceMediaCodec, types.TraceGraphicsAPIWork, types.TraceGraphicsBufferWork, types.TraceAudioProcessing:
		if zh {
			return "完整 API 调用内的 CPU 侧实测排他 Running，扣除子调用"
		}
		return "measured CPU-side exclusive Running within complete API calls, excluding child calls"
	case types.TraceDataSerialize, types.TraceCompression, types.TraceCrypto, types.TraceDataSort, types.TraceObjectAllocation:
		if zh {
			return "完整阶段点位内的实测排他 Running，扣除子调用"
		}
		return "measured exclusive Running within complete stage markers, excluding child calls"
	case types.TraceDatabaseQuery:
		if zh {
			return "完整数据库查询或执行点位内的实测 Running 并集"
		}
		return "measured Running union within complete database query or execution markers"
	case types.TraceDatabaseLock:
		if zh {
			return "完整数据库连接或锁等待点位内实测 Sleep、D 和 I/O 等待并集；持有者需单独取证"
		}
		return "measured union of Sleep, D-state and I/O wait within complete database connection or lock wait markers; ownership requires separate evidence"
	case types.TraceDatabaseCommit:
		if zh {
			return "事务结束或提交点位内已知调度状态的实测并集；提交结果与持久化需单独取证"
		}
		return "measured union of known scheduler states within transaction-end or commit markers; outcome and durability require separate evidence"
	case types.TraceAOSPRenderWait:
		if zh {
			return "关联同一帧的完整 postAndWait 点位内实测 Sleep 并集"
		}
		return "measured Sleep union within complete postAndWait markers associated with the same frame"
	case types.TraceAOSPRenderState:
		if zh {
			return "关联同一帧的完整 syncFrameState 点位内实测 Running 并集"
		}
		return "measured Running union within complete syncFrameState markers associated with the same frame"
	case types.TraceOHRSSyncWait, types.TraceOHRSCacheWait, types.TraceOHRSHandoffWait, types.TraceOHRSOutputWait:
		if zh {
			return "以鸿蒙阶段内实测 Sleep、D 和 I/O 等待计量，嵌套已分类阶段只计一次"
		}
		return "measured Sleep, D-state and I/O wait in Harmony stages with nested stages attributed once"
	case types.TraceGCExecution:
		if zh {
			return "GC 执行点位内的实测排他 Running"
		}
		return "measured exclusive Running inside GC execution markers"
	case types.TraceResourceFrequencyCap, types.TraceFrequencyRampDelay:
		if zh {
			return "实际 Running 区间内按同调频域线性频率比例估算的缺口"
		}
		return "estimated linear frequency deficit in measured Running within the same frequency domain"
	case types.TraceIRQRunningOverlap:
		if zh {
			return "目标线程调度 Running 与同核完整中断执行的实测重叠"
		}
		return "measured overlap of target scheduled Running and complete interrupts on the same CPU"
	case types.TraceCapacityRestrictedRunning, types.TraceHigherCapacityIdle, types.TraceHigherCapacityOccupied:
		if zh {
			return "目标线程调度 Running 与切入亲和或可用核状态的实测重叠"
		}
		return "measured overlap of target scheduled Running with switch-in affinity or eligible CPU state"
	case types.TraceGraphicsReadbackCPU, types.TraceTextLayout, types.TraceAndroidRVPrefetch, types.TraceComposeLayout,
		types.TraceGraphicsContextCreation, types.TraceGraphicsCapture, types.TraceInputHandler, types.TraceShaderCacheCPU,
		types.TraceAndroidRepeatedTraversal, types.TraceComposeRecomposition, types.TraceAndroidRVBind, types.TraceAndroidRVCreate,
		types.TraceClassLoading, types.TraceImageEncode, types.TraceOHPageLoad, types.TraceOHRSMarshal:
		if zh {
			return "完整点位内的实测排他 Running，扣除嵌套调用"
		}
		return "exclusive Running measured inside complete markers, excluding nested calls"
	case types.TraceBufferQueueWait:
		if zh {
			return "Buffer 提交或请求点位内实测 Sleep、D 和 I/O 等待并集"
		}
		return "measured union of Sleep, D-state and I/O wait inside Buffer submission or request markers"
	case types.TraceHarmonyBufferWait:
		if zh {
			return "鸿蒙 Buffer 或 Fence 调用内实测 Sleep、D 和 I/O 等待并集"
		}
		return "measured union of Sleep, D-state and I/O wait inside Harmony Buffer or Fence calls"
	case types.TraceGraphicsReadbackWait, types.TraceGraphicsReadbackFenceWait, types.TraceGPUCompletionWait, types.TraceOHFFRTWait:
		if zh {
			return "完整点位内的实测 Sleep、D 和 I/O 等待并集"
		}
		return "measured union of Sleep, D-state and I/O wait in complete markers"
	case types.TraceOHDirtyLayout, types.TraceOHActiveAnimation:
		if zh {
			return "按同一线程匹配点位内的实测 Running 并集计量"
		}
		return "measured Running union in qualifying markers on the same thread"
	case types.TraceOHUIUpdate, types.TraceOHUIInput, types.TraceOHUITransaction, types.TraceOHRSTransaction,
		types.TraceOHRSSync, types.TraceOHRSCache, types.TraceOHRSHandoff, types.TraceOHRSOutput,
		types.TraceOHRSDirect, types.TraceOHRSSkip, types.TraceOHCustomBuild, types.TraceOHLazyBuild,
		types.TraceOHTextMeasure,
		types.TraceOHUIBuild, types.TraceOHUIAnimation, types.TraceOHRSAnimation,
		types.TraceOHRSOcclusion, types.TraceOHRSPrepare, types.TraceOHRSDraw:
		if zh {
			return "同一线程完整鸿蒙阶段点位内的实测排他 Running，已扣除嵌套调用"
		}
		return "measured exclusive Running in complete Harmony stage markers on the same thread after subtracting nested calls"
	case types.TraceOHUILayout, types.TraceOHUIRenderTask:
		if zh {
			return "同一线程 UITaskScheduler 范围内完整阶段的实测 Running 并集"
		}
		return "measured Running union within complete stages under UITaskScheduler on the same thread"
	case types.TraceOHRSCommand:
		if zh {
			return "RS 指令阶段点位内实测 Running 并集；应用事务归属需单独取证"
		}
		return "measured Running union within RS command markers; application transaction ownership requires separate evidence"
	case types.TraceOHHardwareCommit:
		if zh {
			return "硬件层提交点位内实测 Running 并集；送显完成需单独取证"
		}
		return "measured Running union within hardware layer commit markers; display completion requires separate evidence"
	case types.TraceNetworkProcessing:
		if zh {
			return "同一线程的 HTTP 回调处理调用内实测 Running 并集"
		}
		return "measured Running union within same-thread network response processing calls"
	case types.TraceNetworkConnect, types.TraceNetworkDNS, types.TraceNetworkResponseWait, types.TraceNetworkTLS:
		if zh {
			return "同一线程的完整网络阶段调用内实测 Sleep、D 和 I/O 等待并集"
		}
		return "measured union of same-thread Sleep, D-state and I/O wait inside complete network phase calls"
	}
	parts := decision.Magnitude.Components
	caliber := ""
	if parts != nil {
		caliber = parts.IOValueCaliber
	}
	if types.TraceUsesIOValueCaliber(decision.Token.Token, caliber) {
		return types.TraceIOValueCaliberLabel(caliber, zh)
	}
	if rootCauseUsesRunningSupplyDeficit(decision) {
		// Table ③c caliber words (折算 / 下界) are read from tracefence, never
		// hand-typed inside the sentence (V1-1 §40.25 单源).
		description := fmt.Sprintf("供给%s缺口（估算%s，非全部运行耗时）；频率已知 %.3f ms，未知 %.3f ms",
			tracefence.CaliberWordFoldedZH, tracefence.CaliberWordLowerBoundZH, parts.SupplyFoldKnownMS, parts.SupplyFoldUnknownMS)
		if !zh {
			description = fmt.Sprintf("folded supply deficit (estimated lower bound, not total running time); frequency known for %.3f ms, unknown for %.3f ms", parts.SupplyFoldKnownMS, parts.SupplyFoldUnknownMS)
		}
		switch parts.SupplyFoldCapabilitySource {
		case "default_table":
			if zh {
				description += "；采用默认算力比"
			} else {
				description += "; uses default capability ratios"
			}
		case "freq_only":
			if zh {
				description += "；仅按频率比" + tracefence.CaliberWordFoldedZH
			} else {
				description += "; folded using frequency ratios only"
			}
		case "evidence_table":
			if zh {
				description += "；采用证据支持的算力比"
			} else {
				description += "; uses evidence-supported capability ratios"
			}
		}
		return description
	}
	switch decision.Token.Token {
	case "d_state_or_io_wait", "fragmented_d_state_or_io_wait":
		if parts != nil {
			if parts.DStateRefinedNonIO && parts.IOWaitMS == 0 {
				if !zh {
					return "D-state wait with non-I/O evidence"
				}
				return "D 状态等待，已有非 I/O 证据"
			}
			if parts.StateSplitBasis == types.TraceMergedStateSplitNotDerivable {
				if !zh {
					return "wait composition: the merged value is not a sum of its members; no breakdown is given"
				}
				return "等待组成：合并行的取值不是成员之和，未给出分项"
			}
			if parts.DStateMS > 0 || parts.IOWaitMS > 0 {
				scope := ""
				if parts.StateSplitBasis == types.TraceMergedStateSplitMemberSumPartial {
					scope = fmt.Sprintf("（合并的 %d 行中 %d 行给出分项）", parts.StateSplitMergedRows, parts.StateSplitMembers)
					if !zh {
						scope = fmt.Sprintf(" (%d of the %d merged rows publish a breakdown)", parts.StateSplitMembers, parts.StateSplitMergedRows)
					}
				}
				if !zh {
					return fmt.Sprintf("wait composition: %s %.3f ms, I/O wait %.3f ms%s; not a promise of directly eliminable time", tracefence.StateNonIODStateWord(false), parts.DStateMS, parts.IOWaitMS, scope)
				}
				return fmt.Sprintf("等待组成：%s %.3f ms，I/O 等待 %.3f ms%s；不是可直接消除的承诺", tracefence.StateNonIODStateWord(true), parts.DStateMS, parts.IOWaitMS, scope)
			}
		}
		if !zh {
			return "combined D-state and I/O-wait caliber; not all of it can be treated as I/O"
		}
		return "D 状态与 I/O 等待的合并口径，不能全部视为 I/O"
	}
	return ""
}

// Only a composition of the selected published value may be displayed beside
// it. Raw window occupancy keeps its own ruler; incomplete/legacy gated facts
// retain the candidate qualifier without inventing a numerical breakdown.
func rootCauseImpactBreakdown(decision types.TraceCauseDecision) *types.TraceRootCauseImpactBreakdown {
	if !types.TracePriorityMechanismQualifierValid(decision.MechanismQualifier) || decision.Magnitude == nil ||
		decision.Magnitude.Components == nil || !decision.Magnitude.Components.GatedComponentsPresent {
		return nil
	}
	parts := decision.Magnitude.Components
	breakdown, err := types.NormalizeTraceRootCauseImpactBreakdown(&types.TraceRootCauseImpactBreakdown{
		RunnableSeconds: parts.GatedRunnableMS / 1000, RunningDeficitSeconds: parts.GatedRunningDeficitMS / 1000,
		CapabilitySource: parts.GatedCapabilitySource}, decision.Magnitude.Caliber, decision.Magnitude.Value/1000)
	if err != nil {
		return nil
	}
	return breakdown
}

// boundRootCauseEvidence renders the public sidecar evidence (SIDECAR-EVID-1,
// customer report 2026-09-02 → §40.32): up to four customer-readable
// sentences — 量化 / 链路关系与凭证 / 机理与边界 / trace 定位 — from the
// system-owned typed facts. Internal artifact paths and trace_query result
// ids are NEVER published (the customer cannot open them); the attachment
// line range and timestamps are the locators a reader can follow in their
// own trace. Legacy candidates without facts keep the quantified sentence.
func boundRootCauseEvidence(decision types.TraceCauseDecision) []string {
	subject := strings.TrimSpace(decision.SubjectName)
	if subject == "" {
		subject = "目标链路"
	}
	// SIDECAR-Q1: the sentence speaks the magnitude's own caliber — a raw
	// window projection is never called 有效 (CROWNCAL discipline). V1-1
	// (§40.25 「词面来自 tracefence 单源」): the phrase and its suffix come from
	// tracefence Table ③e, one row per caliber token; the binder admitted the
	// caliber above (ValidTraceImpactCaliber), so !ok is unreachable — kept
	// fail-closed: never a bare number under an unknown ruler.
	phrase, suffix, ok := tracefence.SidecarImpactCaliberPhrase(decision.Magnitude.Caliber)
	if !ok {
		return nil
	}
	windowLabel := "目标窗口"
	if facts := decision.EvidenceFacts; facts != nil && facts.WindowScope != nil {
		switch facts.WindowScope.Role {
		case types.TraceQueryWindowScopeSupportingExploration:
			windowLabel = "补充查询窗口"
		case types.TraceQueryWindowScopeUnknownQueryWindow:
			windowLabel = "范围未明确的查询窗口"
		case types.TraceQueryWindowScopeElectedQueryWindow:
			windowLabel = "本次查询窗口"
		}
	}
	statement := fmt.Sprintf("%s 在%s内的%s为 %.3f ms%s", subject, windowLabel, phrase, decision.Magnitude.Value, suffix)
	if description := RootCauseValueDescription(decision); description != "" {
		statement += "；" + description
	}
	entries := []string{statement}
	if facts := decision.EvidenceFacts; facts != nil {
		if relation := rootCauseEvidenceRelationSentence(subject, facts); relation != "" {
			entries = append(entries, relation)
		}
		if mechanism := rootCauseEvidenceMechanismSentence(decision, facts); mechanism != "" {
			entries = append(entries, mechanism)
		}
		if locator := rootCauseEvidenceLocatorSentence(facts); locator != "" {
			entries = append(entries, locator)
		}
	}
	for i := range entries {
		entries[i] = rootCauseEvidenceFit(entries[i])
	}
	if len(entries) > types.TraceRootCauseEvidenceMaxEntries {
		entries = entries[:types.TraceRootCauseEvidenceMaxEntries]
	}
	return entries
}

// rootCauseEvidenceRelationSentence — 链路关系与凭证.
func rootCauseEvidenceRelationSentence(subject string, facts *types.TraceCauseEvidenceFacts) string {
	var parts []string
	target := strings.TrimSpace(facts.TargetSubject)
	switch {
	case target != "" && strings.EqualFold(subject, target):
		parts = append(parts, "该线程即分析目标自身")
	case facts.ChainDepth > 0 && target != "":
		parts = append(parts, fmt.Sprintf("位于目标 %s 唤醒依赖链第 %d 级（分支 %d）", target, facts.ChainDepth, facts.ChainBranch))
	case facts.ChainDepth > 0:
		parts = append(parts, fmt.Sprintf("位于目标唤醒依赖链第 %d 级（分支 %d）", facts.ChainDepth, facts.ChainBranch))
	case facts.ChainRelevance == "on_chain":
		parts = append(parts, "位于目标唤醒链上")
	case facts.ChainRelevance == "adjacent":
		parts = append(parts, "位于目标唤醒链邻近（无链上凭证）")
	}
	switch facts.OnChainBasis {
	case types.TraceCausalOnChainBasisHostWakeupEdgeSpan, "host_wakeup_edge_pre_state":
		via := "唤醒"
		switch facts.HostWakeupEdgeVia {
		case "direct":
			via = "直接唤醒"
		case "chain_hop":
			via = "经链上线程唤醒"
		case "direct+chain_hop":
			via = "直接唤醒与经链上线程唤醒"
		}
		if facts.HostWakeupEdgeAnchorTs > 0 {
			parts = append(parts, fmt.Sprintf("凭证=唤醒锚定：该线程于 %.6f s 以%s结束了目标线程的等待，只计入落在该等待之内的时间", facts.HostWakeupEdgeAnchorTs, via))
		} else {
			parts = append(parts, "凭证=唤醒锚定：该线程的唤醒结束了目标线程的等待，只计入落在该等待之内的时间")
		}
	case types.TraceCausalOnChainBasisSemanticChainIntervalRelation:
		parts = append(parts, "凭证=交集证明：该"+rootCauseSemanticSeatNoun(facts)+"与目标唤醒链的 typed 区间精确相交，相交份计入")
	case types.TraceCausalOnChainBasisSelfDeterministicSpan, "self_wall_clock_interval":
		parts = append(parts, "凭证=目标自身：目标线程窗内自身的状态/工作")
	default:
		if facts.ChainRelevance == "on_chain" && facts.OnChainBasis == "" {
			parts = append(parts, "凭证=唤醒链成员：其等待/运行段落落在目标的唤醒依赖窗内")
		}
	}
	if len(facts.WakeupPath) > 0 {
		hops := facts.WakeupPath
		const maxHops = 6
		suffix := ""
		if len(hops) > maxHops {
			suffix = fmt.Sprintf(" … 等 %d 级", len(hops))
			hops = hops[:maxHops]
		}
		parts = append(parts, "唤醒链："+strings.Join(hops, " → ")+suffix)
	}
	if len(parts) == 0 {
		return ""
	}
	return "链路关系：" + strings.Join(parts, "；")
}

// rootCauseSemanticSeatNoun names what a classified marker's seat holds. A
// marker whose thread is parked in it until other work ends is a recorded
// wait: the time is waiting, and calling it deterministic semantic work would
// tell the reader the thread executed it. The stance is the seat's own
// decision, snapshotted with its facts; the phrase is the reader faces' one
// spelling.
func rootCauseSemanticSeatNoun(facts *types.TraceCauseEvidenceFacts) string {
	if facts != nil && facts.RecordsWait {
		return tracefence.RecordedWaitZH
	}
	return "确定性语义工作"
}

// rootCauseEvidenceMechanismSentence — 机理与边界.
func rootCauseEvidenceMechanismSentence(decision types.TraceCauseDecision, facts *types.TraceCauseEvidenceFacts) string {
	var parts []string
	if decision.MechanismQualifier == types.TraceMechanismLowerPriorityDependencyCandidate {
		// Put the mechanism boundary before potentially long work/site names.
		parts = append(parts, "低优先级依赖方供给候选：未证明反转已发生或存在锁阻塞")
	}
	if decision.MechanismQualifier == types.TraceMechanismSameCPURunnableOverlapCandidate {
		if witness := facts.PriorityOverlap.ReaderDescription(true); witness != "" {
			parts = append(parts, witness)
		}
	}
	if facts.StateKind != "" {
		parts = append(parts, "状态="+facts.StateKind)
	}
	if facts.SemanticClass != "" && facts.SpanName != "" {
		parts = append(parts, fmt.Sprintf("%s %s（%s）", rootCauseSemanticSeatNoun(facts), facts.SpanName, facts.SemanticClass))
	}
	// HMC377 R-377-11 ④: a ×N merged row names its causes (cause and ms,
	// largest first) and the ms no proven cause holds, through the one
	// wording the tree and the finalizer handoff use.
	if cause := types.TraceBlockedReasonCauseText(facts.BlockedReasonCaller, facts.BlockedReasonCallerShares, true); cause != "" {
		parts = append(parts, "阻塞记录调用者="+cause)
		if unproven := types.TraceBlockedReasonUnprovenText(facts.BlockedReasonUnprovenMS, true); unproven != "" {
			parts = append(parts, unproven)
		}
	}
	if decision.MechanismQualifier == types.TraceMechanismLowerPriorityDependencyCandidate {
		parts = append(parts, "排查方向=优先级与依赖方供给")
	} else if decision.MechanismQualifier == types.TraceMechanismSameCPURunnableOverlapCandidate {
		parts = append(parts, "排查方向=调度竞争与优先级")
	} else if word, ok := tracefence.FixDirectionWord(facts.FixDirection, true); ok {
		parts = append(parts, "修向="+word)
	}
	switch facts.OnChainBasis {
	case types.TraceCausalOnChainBasisHostWakeupEdgeSpan, types.TraceCausalOnChainBasisSemanticChainIntervalRelation:
		parts = append(parts, "语义完成机理未证（仅披露，等待内份/相交份仍按凭证规则计价）")
	}
	if decision.CausalQualifier == types.TraceCausalQualifierFrameUnproven {
		parts = append(parts, "帧因果未证：本席位的证据尚未证明帧因果，该限定不改变有效归因与排序")
	}
	if len(parts) == 0 {
		return ""
	}
	return "机理与边界：" + strings.Join(parts, "；")
}

// rootCauseEvidenceLocatorSentence — trace 定位 (customer-accessible: the
// attachment's line range and timestamps; never an internal path).
func rootCauseEvidenceLocatorSentence(facts *types.TraceCauseEvidenceFacts) string {
	var parts []string
	label := "附件 trace"
	if facts.ArtifactLabel != "" {
		label = facts.ArtifactLabel
	}
	if facts.LineStart > 0 {
		if facts.LineEnd > facts.LineStart {
			parts = append(parts, fmt.Sprintf("%s 第 %d–%d 行", label, facts.LineStart, facts.LineEnd))
		} else {
			parts = append(parts, fmt.Sprintf("%s 第 %d 行", label, facts.LineStart))
		}
	}
	if facts.SeatEndTs > facts.SeatStartTs {
		// The frozen facts currently retain seat coordinates but not the
		// original observation predicate/source. Do not reconstruct occurrence
		// authority from StateKind, a duration, or chain membership. Keep the
		// same locator even for an exact interval, with a neutral scope label.
		parts = append(parts, fmt.Sprintf("定位范围 %.6f–%.6f s（可能为统计域或记录包络，不据此推定连续状态）", facts.SeatStartTs, facts.SeatEndTs))
	}
	if facts.WindowEndTs > facts.WindowStartTs {
		label := "分析窗"
		if facts.WindowScope != nil {
			label = "投影范围"
		}
		parts = append(parts, fmt.Sprintf("%s %.6f–%.6f s", label, facts.WindowStartTs, facts.WindowEndTs))
	}
	if len(parts) == 0 {
		if scope := facts.WindowScope; scope != nil && scope.RequestedWindowKnown {
			return scope.Format("zh")
		}
		return ""
	}
	locator := "trace 定位：" + strings.Join(parts, "，")
	if scope := facts.WindowScope; scope != nil && scope.RequestedWindowKnown {
		// Keep physical locators ahead of the optional prose explanation under
		// the evidence sentence cap. The full typed scope remains on the item.
		locator += "；" + scope.Format("zh")
	}
	return locator
}

// rootCauseEvidenceFit keeps one entry inside the wire cap at a semantic
// boundary (the last "；" part is dropped first; a single oversized atom is
// cut on a rune boundary with an ellipsis so the strict validator never
// rejects a system-rendered sentence).
func rootCauseEvidenceFit(entry string) string {
	for utf8.RuneCountInString(entry) > types.TraceRootCauseEvidenceMaxRunes {
		if cut := strings.LastIndex(entry, "；"); cut > 0 {
			entry = entry[:cut]
			continue
		}
		runes := []rune(entry)
		return string(runes[:types.TraceRootCauseEvidenceMaxRunes-1]) + "…"
	}
	return entry
}
